package goivy

import (
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/glycerine/ivy/goivy/smt"
	"github.com/glycerine/ivy/goivy/xtracer"
)

// EnableInterpretedEnums gates the enumerated_to_numeral feature: converting
// enum constants to integer ordinals when the enum sort has a numeric
// interpretation (e.g., "interpret color -> int"). This is OFF during
// xtrace conformance testing against Python (which also has this stubbed).
// Flip to true once the Go port is verified faithful.
const EnableInterpretedEnums = false

/*
// LookupNativeFunc is a callback matching Python lookup_native(thing, table, kind)
// (ivy_solver.py:311). Returns any: z3bridge.Sort for sort lookups,
// func(args ...Expr) Expr for function/relation lookups, or nil.
type LookupNativeFunc func(name string, sort lg.Sort, kind string) any

// SolverNameFunc maps an Ivy symbol to its Z3 name. Returns "" if the
// symbol should be handled natively (not declared as an uninterpreted function).
type SolverNameFunc func(name string, sort lg.Sort) string

// EqFuncFn is a callback for custom equality (e.g., MyEq with True/False optimization).
// Corresponds to Python's my_eq (ivy_solver.py:88-95).
type EqFuncFn func(x, y Expr) Expr

// EnumEqFuncFn is a callback for custom enumerated sort equality (binary encoding).
// Returns non-nil Expr to override default equality; nil to use default.
// Corresponds to Python's encode_equality dispatch in atom_to_z3 (ivy_solver.py:484).
type EnumEqFuncFn func(t1, t2 lg.Expr, sort *lg.EnumeratedSort) (*Expr, error)

// NumeralFuncFn is a callback for custom numeral handling (range sort clamping).
// Returns non-nil Expr to override default; nil to use default.
// Corresponds to Python's numeral_to_z3 (ivy_solver.py:388-404).
type NumeralFuncFn func(name string, sort lg.Sort) (*Expr, error)
*/

// Translator converts Ivy logic nodes to Z3 expressions.
type Translator struct {
	s *Solver

	// cache holds the shared Z3 translation state (sorts, predicates,
	// constants, functions, sortsInv) plus the Z3 context. Translators
	// constructed via NewTranslatorWithCache share the same cache —
	// matching Python's module-level z3_sorts/z3_predicates/etc. that
	// all z3.Solver() instances within a Module context share.
	// Translators constructed via NewTranslator get their own fresh cache
	// (legacy/test behavior).
	cache *Z3SessionCache

	// Ctx is an alias for cache.Ctx, kept as a field for backward
	// compatibility with all existing t.Ctx / tr.Ctx call sites.
	Ctx             *smt.Z3Context
	TranslateMerkle MerkleState // rolling Merkle hash for Formula_to_z3_int() input conformance
	translateDepth  int         // nesting depth; only hash at top level (depth 0)
	interpolating   bool        // preserve enum sorts when converting proofs back to Ivy
}

func (t *Translator) LookupNative(name string, sort Sort, kind string) any {
	sym := NewConst(name, sort)
	var table func(string) any
	switch kind {
	case "sort":
		table = t.s.Sorts
	case "relation":
		table = t.s.Relations
	case "function":
		table = t.s.Functions
	}
	result := t.s.LookupNative(sym, table, kind)
	// A pre-merge of solver/ and z3bridge/ packages comment:
	// Convert NativeFunc (named type in solver package) to the anonymous
	// function type that z3bridge low-level code can type-assert against.
	if nf, ok := result.(NativeFunc); ok {
		return func(args ...smt.Z3Expr) smt.Z3Expr {
			return nf(args...)
		}
	}
	return result
}

// lookupNativeSort distinguishes an abstract sort from an interpretation
// whose component sorts or width could not be resolved.
func (t *Translator) lookupNativeSort(name string, sort Sort) (smt.Z3Sort, bool, error) {
	switch v := t.LookupNative(name, sort, "sort").(type) {
	case smt.Z3Sort:
		return v, true, nil
	case error:
		return smt.Z3Sort{}, false, v
	default:
		return smt.Z3Sort{}, false, nil
	}
}

// SolverName maps an Ivy symbol to its Z3 name. Returns "" if the
// symbol should be handled natively (not declared as an uninterpreted function).
func (t *Translator) SolverName(name string, sort Sort) string {
	sym := NewConst(name, sort)
	return t.s.SolverName(sym)
}

// quantConstraints generates Z3 constraints for quantifier-bound variables
// based on their sort (nat non-negativity, range sort bounds).
// Matches Python quant_constraints (ivy_solver.py:557-568).
func (t *Translator) quantConstraints(vars []*LogicVariable, z3Vars []smt.Z3Expr) ([]smt.Z3Expr, error) {
	xtracer.Trace("ivy_solver.py:545 quant_constraints() ENTER nvars=%d", len(vars))
	if t.s == nil || t.s.sig == nil {
		return nil, nil
	}
	var cnstrs []smt.Z3Expr
	for i, v := range vars {
		sortName := IvySortName(v.VSort)
		itp, ok := t.s.sig.Interp.Get2(sortName)
		if !ok {
			continue
		}
		switch itpVal := itp.(type) {
		case string:
			if itpVal == "nat" {
				cnstrs = append(cnstrs, t.Ctx.Le(t.Ctx.IntVal(0), z3Vars[i]))
			}
		case *RangeSort:
			if t.s.HandleRangeSorts {
				lb, ub, err := t.s.RangeSortBoundsToZ3(itpVal)
				if err != nil {
					return nil, err
				}
				cnstrs = append(cnstrs, t.Ctx.Le(lb, z3Vars[i]), t.Ctx.Le(z3Vars[i], ub))
			}
		}
	}
	return cnstrs, nil
}

// forall wraps a Z3 body in ForAll with quant constraints (nat/range bounds).
// Matches Python's forall (ivy_solver.py:572-577).
func (t *Translator) forall(vars []*LogicVariable, z3Vars []smt.Z3Expr, z3Body smt.Z3Expr) (smt.Z3Expr, error) {
	xtracer.Trace("ivy_solver.py:560 forall() ENTER nvars=%d", len(vars))
	cnstrs, err := t.quantConstraints(vars, z3Vars)
	if err != nil {
		return smt.Z3Expr{}, err
	}
	if len(cnstrs) > 0 {
		z3Body = t.Ctx.Implies(t.Ctx.And(cnstrs...), z3Body)
	}
	return t.Ctx.ForAll(z3Vars, z3Body), nil
}

// exists wraps a Z3 body in Exists with quant constraints (nat/range bounds).
// Matches Python's exists (ivy_solver.py:579-584).
func (t *Translator) exists(vars []*LogicVariable, z3Vars []smt.Z3Expr, z3Body smt.Z3Expr) (smt.Z3Expr, error) {
	xtracer.Trace("ivy_solver.py:567 exists() ENTER nvars=%d", len(vars))
	cnstrs, err := t.quantConstraints(vars, z3Vars)
	if err != nil {
		return smt.Z3Expr{}, err
	}
	if len(cnstrs) > 0 {
		z3Body = t.Ctx.And(append(cnstrs, z3Body)...)
	}
	return t.Ctx.Exists(z3Vars, z3Body), nil
}

// Eq is for custom equality (e.g., MyEq with True/False optimization).
// Corresponds to Python's my_eq (ivy_solver.py:88-95).
func (t *Translator) Eq(x, y smt.Z3Expr) smt.Z3Expr {
	return MyEq(t.Ctx, x, y)
}

// EnumEq is for custom enumerated sort equality (binary encoding).
// Returns non-nil Expr to override default equality; nil to use default.
// Corresponds to Python's encode_equality dispatch in atom_to_z3 (ivy_solver.py:484).
func (t *Translator) EnumEq(t1, t2 Expr, sort *LogicEnumeratedSort) (*smt.Z3Expr, error) {
	if !t.s.opts.UseZ3Enums {
		result, err := t.s.EncodeEqualityZ3(t1, t2, sort)
		if err != nil {
			return nil, err
		}
		return &result, nil
	}
	return nil, nil // use default Z3 enum equality
}

// Numeral translates a numeral in its Ivy sort, including range clamping.
// Corresponds to Python's numeral_to_z3 (ivy_solver.py:388-404).
//
// This method must use t.Ctx (the translator's own Z3Context) for all
// Z3 object creation. It CANNOT delegate to t.s.NumeralToZ3() because
// that uses s.tr.Ctx (the solver's default Z3Context), which is wrong
// when this translator operates in an interpolation context.
func (t *Translator) Numeral(name string, sort Sort) (*smt.Z3Expr, error) {
	xtracer.Trace("ivy_solver.py:417 numeral_to_z3() ENTER num=%s:%s", name, IvySortName(sort))
	val, err := t.numeralValue(name, sort)
	if err != nil {
		return nil, err
	}
	return &val, nil
}

func (t *Translator) numeralValue(name string, sort Sort) (smt.Z3Expr, error) {
	sortName := IvySortName(sort)

	z3sort, isSort, err := t.lookupNativeSort(sortName, sort)
	if err != nil {
		return smt.Z3Expr{}, err
	}
	if !isSort {
		xtracer.Trace("TranslateSort_call callsite=numeral_to_z3 HASH canon=%s", sort.Sexp())
		translated, err := t.TranslateSort(sort)
		if err != nil {
			return smt.Z3Expr{}, fmt.Errorf("cannot translate sort for numeral %q: %w", name, err)
		}
		result := t.Ctx.Const(name+":"+sortName, translated)
		return result, nil
	}

	switch z3sort.Kind() {
	case smt.SortSeq:
		return t.Ctx.StringVal(numeralText(name)), nil
	case smt.SortInt, smt.SortBV, smt.SortReal:
	default:
		return smt.Z3Expr{}, fmt.Errorf("cannot cast numeral %q to sort %s", name, sortName)
	}

	val, err := nativeIntegerNumeral(t.Ctx, name, z3sort)
	if err != nil {
		return smt.Z3Expr{}, err
	}

	if t.s != nil && t.s.sig != nil && t.s.HandleRangeSorts {
		if itp, ok := t.s.sig.Interp.Get2(sortName); ok {
			if rs, isRS := itp.(*RangeSort); isRS {
				lb, ub, err := t.s.RangeSortBoundsToZ3(rs)
				if err != nil {
					return smt.Z3Expr{}, err
				}
				val = t.Ctx.Ite(t.Ctx.Lt(val, lb), lb, t.Ctx.Ite(t.Ctx.Lt(ub, val), ub, val))
			}
		}
	}
	return val, nil
}

func numeralText(name string) string {
	if len(name) >= 2 && name[0] == '"' && name[len(name)-1] == '"' {
		return name[1 : len(name)-1]
	}
	return name
}

func nativeIntegerNumeral(ctx *smt.Z3Context, name string, sort smt.Z3Sort) (smt.Z3Expr, error) {
	digits := numeralText(name)
	if digits != name {
		// Python int(text, 0) accepts whitespace and Unicode decimal
		// digits in quoted Ivy literals. Leave string values untouched.
		digits = strings.Map(asciiDecimalDigit, strings.TrimSpace(digits))
	}
	unsigned := digits
	if len(unsigned) > 0 && (unsigned[0] == '+' || unsigned[0] == '-') {
		unsigned = unsigned[1:]
	}
	if len(unsigned) > 1 && unsigned[0] == '0' {
		switch unsigned[1] {
		case 'b', 'B', 'o', 'O', 'x', 'X':
		default:
			// Go infers octal here. Ivy permits only zero without a
			// base prefix, including spellings such as 00 and 0_0.
			if strings.Trim(unsigned, "0_") != "" {
				return smt.Z3Expr{}, fmt.Errorf("cannot parse numeral %q: %w", name, strconv.ErrSyntax)
			}
		}
	}
	value, err := strconv.ParseInt(digits, 0, 64)
	if err == nil {
		return ctx.IntValOfSort(value, sort), nil
	}
	if errors.Is(err, strconv.ErrRange) {
		if wide, ok := new(big.Int).SetString(digits, 0); ok {
			return ctx.NumeralOfSort(wide.String(), sort), nil
		}
	}
	return smt.Z3Expr{}, fmt.Errorf("cannot parse numeral %q: %w", name, err)
}

func asciiDecimalDigit(r rune) rune {
	if r < utf8.RuneSelf || !unicode.IsDigit(r) {
		return r
	}
	// Unicode encodes decimal digits in consecutive groups of ten.
	first := r
	for unicode.IsDigit(first - 1) {
		first--
	}
	return '0' + (r-first)%10
}

// NewTranslator creates a Translator that owns its own private cache
// (and therefore its own Z3 context). Used by tests, ad-hoc Solver
// instances without a module, and the legacy NewSolver(nil, ...) path.
func (s *Solver) NewTranslator() *Translator {
	return s.NewTranslatorWithCache(NewZ3SessionCache())
}

// NewTranslatorWithCache creates a Translator that shares the given
// Z3SessionCache (and the cache's Z3 context). Multiple Translators built
// from the same cache will see each other's cached sorts/predicates/
// constants/functions — this is the Go equivalent of Python's
// "z3.Solver() instances within a Module context share z3_sorts".
func (s *Solver) NewTranslatorWithCache(cache *Z3SessionCache) *Translator {
	// Native operations use the solver's translator. Give this translator
	// its own binding so every native handle comes from its cache's context.
	local := &Solver{
		mod: s.mod, sig: s.sig, opts: s.opts, z3u: s.z3u,
		HandleRangeSorts: s.HandleRangeSorts,
	}
	return local.bindTranslator(cache)
}

func (s *Solver) bindTranslator(cache *Z3SessionCache) *Translator {
	s.tr = &Translator{s: s, cache: cache, Ctx: cache.Ctx}
	return s.tr
}

func (t *Translator) Close() error {
	// Do not close t.Ctx here: the Z3Context lives on the cache and may
	// be shared with other Translators (and indeed with other Solvers
	// belonging to the same module session). Let GC dispose of the
	// Z3Context when the cache itself becomes unreachable.
	return nil
}

func (t *Translator) newZ3Solver() *smt.Z3Solver {
	zs := t.Ctx.NewZ3Solver()
	if t.s != nil {
		t.s.applyZ3SolverOptions(zs)
	}
	return zs
}

// Clear resets all Z3 caches to initial state.
// Corresponds to Python ivy_solver.clear() (line 228).
func (t *Translator) Clear() {
	t.cache.Clear()
}

// SortFromZ3 looks up the original Ivy sort for a Z3 sort using the reverse map.
// Corresponds to Python's sort_from_z3() (ivy_solver.py:905).
func (t *Translator) SortFromZ3(z3sort smt.Z3Sort) (Sort, bool) {
	ivySort, ok := t.cache.sortsInv[z3sort.GetId()]
	return ivySort, ok
}

// z3Name returns the Z3 name for a symbol. If SolverName is set, uses it;
// otherwise returns the plain name.
func (t *Translator) z3Name(name string, sort Sort) string {
	return t.SolverName(name, sort)
	//return name
}

// xtracer / dump helper for viewing the session-cache sorts in
// deterministic (sorted) order.
func (t *Translator) dumpSortsCanon() (r string) {
	var slc []string
	for _, srt := range t.cache.sorts {
		slc = append(slc, t.z3SortPythonString(srt))
	}
	sort.Strings(slc)
	return "[" + strings.Join(slc, ", ") + "]"
}

func (t *Translator) z3SortPythonString(srt smt.Z3Sort) string {
	if srt.Kind() == smt.SortBV {
		return fmt.Sprintf("BitVec(%d)", t.Ctx.BvSortSize(srt))
	}
	return srt.String()
}

// TranslateSort converts an Ivy sort to a Z3 sort.
// Emits type-specific traces matching Python's per-sort-type functions:
// uninterpretedsort() (line 258), enumeratedsort() (line 276), etc.
//
// What is the equivalent of TranslateSort in python?
// It is the polymorphic .to_z3() method, monkey-patched
// onto each sort class at ivy_solver.py:286-295:
//
// ivy_logic.UninterpretedSort.to_z3 = uninterpretedsort    # line 286
// ivy_logic.FunctionSort.to_z3 = functionsort              # line 293
// ivy_logic.EnumeratedSort.to_z3 = enumeratedsort          # line 294
// ivy_logic.RangeSort.to_z3 = lambda self: z3.IntSort()    # line 290
// ivy_logic.BooleanSort.to_z3 = lambda self: z3.BoolSort() # line 289
//
// Our TranslateSort is a structural equivalent. It dispatches on sort type
// via a switch, doing the same thing as Python's polymorphic dispatch.
func (t *Translator) TranslateSort(s Sort) (smt.Z3Sort, error) {
	switch st := s.(type) {
	case *BooleanSort:
		// Python z3.BoolSort() has no custom trace
		return t.Ctx.BoolSort(), nil

	case *UninterpretedSort:
		// Python: uninterpretedsort(us) at ivy_solver.py:257
		if xtracer.Enabled {
			xtracer.Trace("ivy_solver.py:263 uninterpretedsort() ENTER name=%s", st.Name)
			xtracer.Trace("ivy_solver.py:263 uninterpretedsort top HASH canon= sorts=%v", t.dumpSortsCanon())
		}
		key := NodeKey(st.Name) // Python: z3_sorts[us.rep] where rep = name
		if cached, ok := t.cache.sorts[key]; ok {
			xtracer.Trace("ivy_solver.py:266 uninterpretedsort() EXIT 1: cache hit")
			return cached, nil
		}
		// Python: s = lookup_native(us, sorts, "sort")

		zs, native, err := t.lookupNativeSort(st.Name, s)
		if err != nil {
			return smt.Z3Sort{}, err
		}
		if native {
			xtracer.Trace("ivy_solver.py:273 uninterpretedsort() not-None from lookup_native")
			t.cache.sorts[key] = zs
			t.cache.sortsInv[zs.GetId()] = s
			return zs, nil
		}

		xtracer.Trace("ivy_solver.py:270 uninterpretedsort() None from lookup_native")
		// Python: if s == None: s = z3.DeclareSort(us.rep)
		zs = t.Ctx.UninterpretedSort(st.Name)
		t.cache.sorts[key] = zs
		// Python: z3_sorts_inv[get_id(s)] = us
		t.cache.sortsInv[zs.GetId()] = s
		return zs, nil

	case *TopSort:
		// Python has no TopSort.to_z3 — calling it would raise AttributeError.
		// Panic here to match Python's behavior and expose bugs.
		panic(fmt.Sprintf("TranslateSort: TopSort %q has no to_z3() equivalent in Python", st.Name))

	case *LogicFunctionSort:
		// FunctionSort.to_z3 in Python is functionsort(), which returns a
		// list of Z3 sorts — not a single Z3 Sort. Callers that need this
		// should call (*Translator).functionSort directly. Reaching this
		// branch means a caller wrongly handed a FunctionSort to a code
		// path that expects a single sort; surface that as an error.
		return smt.Z3Sort{}, fmt.Errorf("FunctionSorts are not directly converted to Z3 sorts")

	case *LogicEnumeratedSort:
		// Python: enumeratedsort(es) at ivy_solver.py:280
		xtracer.Trace("ivy_solver.py:281 enumeratedsort() ENTER name=%s", st.Name)
		key := NodeKey(st.Name) // Python: z3_sorts[es.rep] where rep = name
		if cached, ok := t.cache.sorts[key]; ok {
			xtracer.Trace("ivy_solver.py:284 enumeratedsort() EXIT 1: cache hit.")
			return cached, nil
		}
		// Use native Z3 EnumSort, matching Python's z3.EnumSort(name, extension).
		zs, constExprs := t.Ctx.EnumSort(st.Name, st.Extension)
		t.cache.sorts[key] = zs
		// The model's reverse map follows Python and excludes direct enums.
		// The separate interpolation context needs their Ivy constructors.
		if t.interpolating {
			t.cache.sortsInv[zs.GetId()] = st
		}
		// Register the constructor constants so they can be looked up by name.
		for i, name := range st.Extension {
			constKey := NodeKey(name + ":" + string(s.Sexp()))
			t.cache.consts[constKey] = constExprs[i]
		}
		xtracer.Trace("ivy_solver.py:291 enumeratedsort() EXIT 2: cache miss.")
		return zs, nil

	case *RangeSort:
		// Python: lambda self: z3.IntSort() — no trace, no caching, no sortsInv
		return t.Ctx.IntSort(), nil

	default:
		return smt.Z3Sort{}, fmt.Errorf("unsupported sort type: %T", s)
	}
}

// Translate converts an Ivy logic node to a Z3 expression.
// Called recursively for subexpressions; translateDepth tracks nesting.
// TranslateNoHash translates without emitting the top-level HASH trace.
// Matches Python's formula_to_z3_int/formula_to_z3_closed which do not
// emit HASH — only formula_to_z3 does.
func (t *Translator) TranslateNoHash(n Expr) (smt.Z3Expr, error) {
	t.translateDepth++
	defer func() { t.translateDepth-- }()
	return t.Formula_to_z3_int(n, "term_to_z3_closed")
}

// Translate converts an Ivy logic node to a Z3 expression.
// Corresponds to Python formula_to_z3_int (ivy_solver.py:637).
// Dispatches Boolean-sorted Apply nodes to atomToZ3 (Python atom_to_z3).
// This is a thin wrapper around Translator.Formula_to_z3_int(),
// which does more diagnostic logging (of the caller).
func (t *Translator) Translate(n Expr) (smt.Z3Expr, error) {
	return t.Formula_to_z3_int(n, "")
}

// Formula_to_z3_int converts an Ivy logic node to a Z3 expression.
// Corresponds to Python formula_to_z3_int (ivy_solver.py:637).
// Dispatches Boolean-sorted Apply nodes to atomToZ3 (Python atom_to_z3).
func (t *Translator) Formula_to_z3_int(n Expr, caller string) (smt.Z3Expr, error) {
	//xtracer.Trace("ivy_solver.py:651 formula_to_z3_int() ENTER type=%v\ncaller=%v", iu.ShortTypeName(n), caller)
	if xtracer.Enabled && t.translateDepth == 0 {
		canon := Canonical(n.Sexp())
		leaf, root := t.TranslateMerkle.AddLeaf(canon)
		_, _ = leaf, root
		//xtracer.Trace("z3bridge.Translate HASH leaf=%s root=%s canon=%s", leaf, root, canon)
		//xtracer.Trace("ivy_solver.py:718 formula_to_z3 HASH leaf=%s root=%s canon=%s", leaf, root, canon) // 2 of 2
	}
	t.translateDepth++
	defer func() { t.translateDepth-- }()

	// Python lines 655-659 (formula_to_z3_int): early return if a Definition's
	// rhs is True or False. NOTE: the Python source has a bug — it writes
	//   isinstance(fmla, ivy_logic.Definition or ivy_logic.is_eq(fmla) or ...)
	// which evaluates as `isinstance(fmla, ivy_logic.Definition)` because
	// `Definition` is truthy and short-circuits the `or`. So this fast path
	// only fires for Definitions, not for Eq or Iff. We mirror that bug
	// exactly.
	if def, ok := n.(*LogicDefinition); ok {
		if IsTrue(def.Rhs) {
			return t.Formula_to_z3_int(def.Lhs, "term_to_z3_int:is_true")
		}
		if IsFalse(def.Rhs) {
			body, err := t.Formula_to_z3_int(def.Lhs, "term_to_z3_int:is_false")
			if err != nil {
				return smt.Z3Expr{}, err
			}
			return t.Ctx.Not(body), nil
		}
	}

	// Python line 645: if ivy_logic.is_atom(fmla): return atom_to_z3(fmla)
	// is_atom: (Apply or Symbol) with Boolean sort, or Eq -- an Apply
	// with no terms (a stripped nullary relation) included.
	if app, ok := n.(*Apply); ok {
		if _, isBool := n.NodeSort().(*BooleanSort); isBool {
			return t.atomToZ3(app)
		}
	}

	// Python's is_atom also returns True for a BARE Boolean Symbol (Const
	// with BooleanSort and no args). Such a Const is routed through
	// atom_to_z3, which builds a 0-ary z3 const and caches it in
	// z3_predicates. We mirror that here so traces match Python.
	if c, ok := n.(*Const); ok {
		if _, isBool := n.NodeSort().(*BooleanSort); isBool {
			return t.boolConstToZ3(c)
		}
	}

	// Python: isinstance(term, lg.Eq) in is_atom → atom_to_z3(fmla)
	// Eq has duck-typed .rep/.args/.relname in Python; we construct a
	// pseudo-Apply to pass through the same atomToZ3 code path.
	if eq, ok := n.(*Eq); ok {
		return t.eqToAtomZ3(eq)
	}

	// Python ivy_solver.py:664-700 has a wasteful pattern in
	// formula_to_z3_int: for nodes that fall through to the
	// `is_individual` case (non-Boolean Apply, non-Boolean Const,
	// non-Boolean Variable), it FIRST evaluates
	//     args = [formula_to_z3_int(arg) for arg in fmla.args]
	// (line 664) which recursively translates every child, AND THEN
	// the dispatch ignores `args` and calls term_to_z3(fmla) at line
	// 698, which translates everything from scratch a second time.
	// This causes leaf constants to be translated multiple times along
	// the same path. We mirror that bug here so trace counts match.
	// (See log.red divergence at step 253964 where Python translates
	// __new_loc:tt three times via this pattern but Go only once.)
	if app, ok := n.(*Apply); ok && len(app.Terms) > 0 {
		if _, isBool := n.NodeSort().(*BooleanSort); !isBool {
			// Wasted recursive args translation matching Python's line 664.
			for _, arg := range app.Terms {
				if _, err := t.Formula_to_z3_int(arg, "term_to_z3_int:fmla.args"); err != nil {
					return smt.Z3Expr{}, err
				}
			}
			// Real translation via term_to_z3 (Python's line 698).
			return t.TermToZ3(app)
		}
	}

	return t.translateCore(n, caller)
}

// boolConstToZ3 translates a bare Boolean Const through the atom_to_z3
// path, matching Python where is_atom returns True for bare Boolean Symbols
// (ivy_solver.py:561 atom_to_z3 entry handles Symbols with empty .args via
// Symbol.relname = self property at ivy_logic.py:130). Python's atom_to_z3
// builds z3.Const(solver_name(atom.rep), sig) when sig is not a list (i.e.,
// the sort is non-FunctionSort like BooleanSort), then caches it in
// z3_predicates.
func (t *Translator) boolConstToZ3(c *Const) (smt.Z3Expr, error) {
	predKey := NodeKey(c.Name + ":" + string(c.CSort.Sexp()))

	// Diagnostic atom_to_z3 ENTER trace, same as Apply path.
	{
		_, hit := t.cache.z3_predicates[predKey]
		hitStr := "False"
		if hit {
			hitStr = "True"
		}
		xtracer.Trace("atom_to_z3 ENTER HASH canon=%s cacheHit=%s", c.Sexp(), hitStr)
	}

	if cached, ok := t.cache.z3_predicates[predKey]; ok {
		return cached(), nil
	}

	// Python (ivy_solver.py:572-574):
	//     sig = atom.rep.sort.to_z3()
	//     rel = z3.Function(...) if isinstance(sig,list) else z3.Const(...)
	xtracer.Trace("TranslateSort_call callsite=atom_to_z3_relation HASH canon=%s", c.Sexp())
	z3sort, err := t.TranslateSort(c.CSort)
	if err != nil {
		return smt.Z3Expr{}, err
	}
	z3name := t.z3Name(c.Name, c.CSort)
	constExpr := t.Ctx.Const(z3name, z3sort)
	constFn := func(args ...smt.Z3Expr) smt.Z3Expr {
		return constExpr
	}
	t.cache.z3_predicates[predKey] = constFn
	return constExpr, nil
}

// translateCore is the inner dispatch for Translate. It handles all node
// types except Boolean-sorted Apply (which is routed to atomToZ3 by
// Translate). No XTRACE, no Merkle hash, no depth tracking — those are
// done by the caller (Translate or TermToZ3).
func (t *Translator) translateCore(n Expr, caller string) (smt.Z3Expr, error) {
	switch node := n.(type) {
	case *LogicVariable:
		// Python: sksym = term.rep + ':' + term.sort.name
		// Variables use "name:sortName" as their Z3 const name.
		return t.translateVariable(node)

	case *Const:
		return t.translateVarOrConst(node.Name, node.CSort)

	case *Apply:
		if len(node.Terms) == 0 {
			// Nullary application: convert func directly
			return t.Formula_to_z3_int(node.Func, caller)
		}

		// Non-Boolean Apply: corresponds to Python term_to_z3 "else"
		// branch (line 483–497) for function applications.
		//
		// Python checks z3_functions.get(term.rep) BEFORE calling
		// lookup_native. The z3_functions cache stores both native
		// functions (from lookup_native) and z3.Function objects.
		// On cache hit, lookup_native is skipped entirely — no
		// functions() trace fires. We mirror this with two caches:
		// nativeFuncs for lookup_native results, z3_functions for
		// FuncDecls created by makeFuncDecl.
		if c, ok := node.Func.(*Const); ok {
			key := NodeKey(c.Name + ":" + string(c.CSort.Sexp()))

			// Python: fun = z3_functions.get(term.rep) — check cache first.
			if cachedNative, ok := t.cache.nativeFuncs[key]; ok {
				args := make([]smt.Z3Expr, len(node.Terms))
				for i, term := range node.Terms {
					a, err := t.TermToZ3(term)
					if err != nil {
						return smt.Z3Expr{}, err
					}
					args[i] = a
				}
				return cachedNative(args...), nil
			}
			if cachedFD, ok := t.cache.z3_functions[key]; ok {
				args := make([]smt.Z3Expr, len(node.Terms))
				for i, term := range node.Terms {
					a, err := t.TermToZ3(term)
					if err != nil {
						return smt.Z3Expr{}, err
					}
					args[i] = a
				}
				return cachedFD.Apply(args...), nil
			}

			// Cache miss: try lookup_native (Python lines 500-508)
			if result := t.LookupNative(c.Name, c.CSort, "function"); result != nil {
				if err, ok := result.(error); ok {
					return smt.Z3Expr{}, err
				}
				if nativeFn, ok := result.(func(args ...smt.Z3Expr) smt.Z3Expr); ok {
					t.cache.nativeFuncs[key] = nativeFn
					args := make([]smt.Z3Expr, len(node.Terms))
					for i, term := range node.Terms {
						a, err := t.TermToZ3(term)
						if err != nil {
							return smt.Z3Expr{}, err
						}
						args[i] = a
					}
					return nativeFn(args...), nil
				}
			}
		}

		// Python: fun = z3.Function(sn, *sig); args = [term_to_z3(arg) for arg in term.args]
		fd, err := t.getFuncDecl(node.Func)
		if err != nil {
			return smt.Z3Expr{}, err
		}
		args := make([]smt.Z3Expr, len(node.Terms))
		for i, term := range node.Terms {
			a, err := t.TermToZ3(term)
			if err != nil {
				return smt.Z3Expr{}, err
			}
			args[i] = a
		}
		return fd.Apply(args...), nil

	case *Eq:
		// Eq is now routed through atomToZ3 by Formula_to_z3_int() (matching Python's
		// is_atom dispatch). This case should be unreachable.
		return smt.Z3Expr{}, fmt.Errorf("translateCore: unexpected Eq (should be routed through atomToZ3 by Translate)")

	case *LogicNot:
		b, err := t.Formula_to_z3_int(node.Body, "lg.Not Body/args[0]")
		if err != nil {
			return smt.Z3Expr{}, err
		}
		return t.Ctx.Not(b), nil

	case *LogicAnd:
		if len(node.Terms) == 0 {
			return t.Ctx.BoolVal(true), nil
		}
		args := make([]smt.Z3Expr, len(node.Terms))
		for i, term := range node.Terms {
			a, err := t.Formula_to_z3_int(term, fmt.Sprintf("lg.And args[i=%v]", i))
			if err != nil {
				return smt.Z3Expr{}, err
			}
			args[i] = a
		}
		return t.Ctx.And(args...), nil

	case *LogicOr:
		if len(node.Terms) == 0 {
			return t.Ctx.BoolVal(false), nil
		}
		args := make([]smt.Z3Expr, len(node.Terms))
		for i, term := range node.Terms {
			a, err := t.Formula_to_z3_int(term, fmt.Sprintf("lg.Or args[i=%v]", i))
			if err != nil {
				return smt.Z3Expr{}, err
			}
			args[i] = a
		}
		return t.Ctx.Or(args...), nil

	case *LogicImplies:
		t1, err := t.Formula_to_z3_int(node.T1, "lg.Implies args[0]")
		if err != nil {
			return smt.Z3Expr{}, err
		}
		t2, err := t.Formula_to_z3_int(node.T2, "lg.Implies args[1]")
		if err != nil {
			return smt.Z3Expr{}, err
		}
		return t.Ctx.Implies(t1, t2), nil

	case *LogicIff:
		t1, err := t.Formula_to_z3_int(node.T1, "lg.Iff args[0]")
		if err != nil {
			return smt.Z3Expr{}, err
		}
		t2, err := t.Formula_to_z3_int(node.T2, "lg.Iff args[1]")
		if err != nil {
			return smt.Z3Expr{}, err
		}
		// Python uses my_eq for Iff (formula_to_z3_int line 620)
		//if t.EqFunc != nil {
		//  return t.EqFunc(t1, t2), nil
		return t.Eq(t1, t2), nil
		//}
		//return t.Ctx.Iff(t1, t2), nil

	case *LogicIte:
		c, err := t.Formula_to_z3_int(node.Cond, "lg.Ite node.Cond")
		if err != nil {
			return smt.Z3Expr{}, err
		}
		th, err := t.Formula_to_z3_int(node.Then, "lg.Ite node.Then")
		if err != nil {
			return smt.Z3Expr{}, err
		}
		el, err := t.Formula_to_z3_int(node.Else, "lg.Ite node.Else")
		if err != nil {
			return smt.Z3Expr{}, err
		}
		return t.Ctx.Ite(c, th, el), nil

	case *LogicDefinition:
		// Python formula_to_z3_int lines 589-615, 596-597, 609-614
		// Check for enumerated encoding (when !UseZ3Enums)
		if es, ok := node.Lhs.NodeSort().(*LogicEnumeratedSort); ok {
			if result, err := t.EnumEq(node.Lhs, node.Rhs, es); result != nil {
				return *result, err
			}
		}
		t1, err := t.Formula_to_z3_int(node.Lhs, "lg.Definition Lhs")
		if err != nil {
			return smt.Z3Expr{}, err
		}
		t2, err := t.Formula_to_z3_int(node.Rhs, "lg.Definition Rhs")
		if err != nil {
			return smt.Z3Expr{}, err
		}
		return t.Eq(t1, t2), nil
		//return t.Ctx.Eq(t1, t2), nil

	case *ForAll:
		return t.translateQuantifier(true, node.Variables, node.Body)

	case *RawForAll:
		return t.translateRawForAll(node.Variables, node.Body, node.RawNames)

	case *LogicExists:
		return t.translateQuantifier(false, node.Variables, node.Body)

	default:
		return smt.Z3Expr{}, fmt.Errorf("unsupported node type for Z3 translation: %T", n)
	}
}

const eqCanonPredKey = NodeKey("=:eq")

// atomToZ3 translates a Boolean-sorted Apply (atom) to Z3.
// Corresponds to Python atom_to_z3 (ivy_solver.py:516).
func (t *Translator) atomToZ3(app *Apply) (smt.Z3Expr, error) {
	c, ok := app.Func.(*Const)
	if !ok {
		// Fallback for non-Const func (rare)
		return t.translateCore(app, "atom_to_z3")
	}

	// Diagnostic: report atom + cache state on entry. Mirror Python's
	// atom_to_z3 entry trace so divergences in cache state are visible.
	{
		var probeKey NodeKey
		if c.Name == "=" {
			probeKey = eqCanonPredKey
		} else {
			probeKey = NodeKey(c.Name + ":" + string(c.CSort.Sexp()))
		}
		_, hit := t.cache.z3_predicates[probeKey]
		hitStr := "False"
		if hit {
			hitStr = "True"
		}
		xtracer.Trace("atom_to_z3 ENTER HASH canon=%s cacheHit=%s", c.Sexp(), hitStr)
	}

	//xtracer.Trace("ivy_solver.py:517 atom_to_z3() ENTER rep=%s nargs=%d", c.Name, len(app.Terms))

	// Python line 518: if ivy_logic.is_equals(atom.rep) and
	//   ivy_logic.is_enumerated(atom.args[0]) and not use_z3_enums
	//
	//
	if c.Name == "=" && len(app.Terms) == 2 {
		if es, ok2 := app.Terms[0].NodeSort().(*LogicEnumeratedSort); ok2 {
			if result, err := t.EnumEq(app.Terms[0], app.Terms[1], es); result != nil {
				return *result, err
			}
		}
	}

	// Check z3_predicates cache (Python z3_predicates)
	// Python: atom.relname for Eq is always equals = Symbol('=', LogicRelationSort([TopSort(), TopSort()]))
	// regardless of concrete sorts. Use a canonical key to match Python's caching.
	// (all equalities need to share one cache entry, matching
	// Python's z3_predicates[atom.relname] behavior)
	var predKey NodeKey
	if c.Name == "=" {
		predKey = eqCanonPredKey
	} else {
		predKey = NodeKey(c.Name + ":" + string(c.CSort.Sexp()))
	}
	if cached, ok := t.cache.z3_predicates[predKey]; ok {
		return t.applyZ3Func(cached, app.Terms) // in atomToZ3() here.
	}

	// Python line 521: rel = lookup_native(atom.relname, relations, "relation")
	if result := t.LookupNative(c.Name, c.CSort, "relation"); result != nil {
		if err, ok := result.(error); ok {
			return smt.Z3Expr{}, err
		}
		if nativeFn, ok := result.(func(args ...smt.Z3Expr) smt.Z3Expr); ok {
			t.cache.z3_predicates[predKey] = nativeFn
			return t.applyZ3Func(nativeFn, app.Terms) // in atomToZ3 here.
		}
	}

	// Python lines 536-538: polymorphic macro check.
	// For <=, >, >= on uninterpreted sorts where lookup_native returned nil,
	// expand into combinations of < and = at the Z3 level.
	// Matches Python polymacs dict (ivy_solver.py:519-523).
	//if isPolymac(c.Name) {
	//vv("DEBUG polymacs: op=%s usePolymorphicMacros=%v s=%v sig=%v iuCfg=%v\n",
	//	c.Name, t.usePolymorphicMacros(), t.s != nil, t.s != nil && t.s.sig != nil,
	//	t.s != nil && t.s.sig != nil && t.s.sig.IuCfg != nil)
	//}
	if isPolymac(c.Name) && t.usePolymorphicMacros() {
		xtracer.Trace("ivy_solver.py:513 get_polymacs() ENTER op=%s", c.Name)
		predFn, err := t.polymacPred(c.Name, c.CSort)
		if err != nil {
			return smt.Z3Expr{}, err
		}
		t.cache.z3_predicates[predKey] = predFn
		return t.applyZ3Func(predFn, app.Terms)
	}

	// Python's z3.Function("=", ...) returns Z3's built-in equality.
	// Go's makeFuncDecl would create an uninterpreted function instead.
	// Use Ctx.Eq (or EqFunc) for "=" to match Python/Z3 semantics.
	if c.Name == "=" {
		eqFn := func(args ...smt.Z3Expr) smt.Z3Expr {
			return t.Eq(args[0], args[1])
			//return t.Ctx.Eq(args[0], args[1])
		}
		t.cache.z3_predicates[predKey] = eqFn
		return t.applyZ3Func(eqFn, app.Terms) // in atomToZ3 here.
	}

	// Python ivy_solver.py:540-541:
	//     sig = atom.rep.sort.to_z3()
	//     rel = z3.Function(solver_name(atom.rep), *sig) if isinstance(sig,list)
	//           else z3.Const(solver_name(atom.rep),sig)
	//
	// Python's atom_to_z3 populates the z3_predicates cache (mirrored
	// here by t.cache.z3_predicates); it NEVER touches z3_functions. We
	// must not go through makeFuncDecl (which caches in
	// t.cache.z3_functions) — sharing that cache causes a hit from a prior
	// term_to_z3 or symbol_to_z3 path to suppress the functionsort()
	// ENTER xtrace, diverging from Python. Same reasoning and
	// precedent as ltPred (see its comment referencing log.red step
	// 236451).
	fs, ok := c.CSort.(*LogicFunctionSort)
	if !ok {
		return smt.Z3Expr{}, fmt.Errorf("atomToZ3: expected FunctionSort for %s, got %T", c.Name, c.CSort)
	}
	// Python: sig = atom.rep.sort.to_z3() (ivy_solver.py:572). This dispatches
	// to functionsort via the monkey-patched FunctionSort.to_z3, so Python emits
	// the atom_to_z3_relation callsite trace before functionsort. We mirror that.
	xtracer.Trace("TranslateSort_call callsite=atom_to_z3_relation HASH canon=%s", c.Sexp())
	sig, err := t.functionSort(fs) // emits "ivy_solver.py:279 functionsort() ENTER"
	if err != nil {
		return smt.Z3Expr{}, err
	}
	zDomain := sig[:len(sig)-1]
	zRange := sig[len(sig)-1]
	z3name := t.z3Name(c.Name, fs)
	fd := t.Ctx.Function(z3name, zDomain, zRange)
	predFn := fd.Apply
	t.cache.z3_predicates[predKey] = predFn
	return t.applyZ3Func(predFn, app.Terms) // end of atomToZ3 here.
}

// isPolymac returns true if name is a polymorphic macro operator.
// Matches Python polymacs dict keys (ivy_solver.py:519-523): <=, >, >=.
// Distinct from isPolymorphicOp which also includes +, -, *, /, <.
func isPolymac(name string) bool {
	switch name {
	case "<=", ">", ">=":
		return true
	}
	return false
}

// usePolymorphicMacros checks if polymorphic macros are enabled (version > 1.5).
// Matches Python iu.ivy_use_polymorphic_macros.
func (t *Translator) usePolymorphicMacros() bool {
	if t.s == nil || t.s.sig == nil || t.s.sig.IuCfg == nil {
		return false
	}
	return t.s.sig.IuCfg.UsePolymorphicMacros
}

// polymacPred returns a Z3-level predicate for a polymorphic macro operator.
// Matches Python polymacs dict (ivy_solver.py:519-523).
// Uses t.Ctx.Eq (plain Z3 equality, not MyEq) to match Python's x == y.
func (t *Translator) polymacPred(name string, sort Sort) (func(args ...smt.Z3Expr) smt.Z3Expr, error) {
	fs, ok := sort.(*LogicFunctionSort)
	if !ok {
		return nil, fmt.Errorf("polymacPred: expected FunctionSort for %s, got %T", name, sort)
	}
	switch name {
	case "<=":
		// Python: lambda s,x,y: z3.Or(x == y, lt_pred(s)(x,y))
		return func(args ...smt.Z3Expr) smt.Z3Expr {
			ltFd := t.ltPred(fs)
			return t.Ctx.Or(t.Ctx.Eq(args[0], args[1]), ltFd.Apply(args...))
		}, nil
	case ">":
		// Python: lambda s,x,y: lt_pred(s)(y,x)
		return func(args ...smt.Z3Expr) smt.Z3Expr {
			ltFd := t.ltPred(fs)
			return ltFd.Apply(args[1], args[0])
		}, nil
	case ">=":
		// Python: lambda s,x,y: z3.Or(x == y, lt_pred(s)(y,x))
		return func(args ...smt.Z3Expr) smt.Z3Expr {
			ltFd := t.ltPred(fs)
			return t.Ctx.Or(t.Ctx.Eq(args[0], args[1]), ltFd.Apply(args[1], args[0]))
		}, nil
	}
	return nil, fmt.Errorf("polymacPred: unknown operator %s", name)
}

// ltPred creates a Z3 function declaration for "<" on the given sort.
// Mirrors Python lt_pred (ivy_solver.py:513-517):
//
//	def lt_pred(sort):
//	    sym = ivy_logic.Symbol('<', sort)
//	    sig = sym.sort.to_z3()                  # functionsort() ENTER
//	    return z3.Function(solver_name(sym), *sig)
//
// Python does NOT cache the result. Each invocation re-emits the
// functionsort() trace and rebuilds the Z3 Function. Z3 dedups
// internally by (name, signature), so multiple calls return
// equivalent FuncDecls. We mirror that exactly here — going through
// makeFuncDecl's cache would suppress the functionsort() ENTER trace
// on hits and break xtrace alignment with Python (this was the cause
// of the log.red divergence at step 236451).
func (t *Translator) ltPred(fs *LogicFunctionSort) smt.FuncDecl {
	xtracer.Trace("ivy_solver.py:501 lt_pred() ENTER sort=%s", fs)
	// Python lt_pred (ivy_solver.py:546): sig = sym.sort.to_z3() dispatches
	// to functionsort, so Python emits the lt_pred callsite trace before.
	if xtracer.Enabled && !xtracer.Suppressed {
		xtracer.Trace("TranslateSort_call callsite=lt_pred HASH canon=(Symbol name:< sort:%s)", fs.Sexp())
	}
	sig, err := t.functionSort(fs)
	if err != nil {
		panic(fmt.Sprintf("ltPred: functionSort failed: %v", err))
	}
	zDomain := sig[:len(sig)-1]
	zRange := sig[len(sig)-1]
	z3name := t.z3Name("<", fs)
	return t.Ctx.Function(z3name, zDomain, zRange)
}

// eqToAtomZ3 routes Eq through atomToZ3, matching Python where
// is_atom() returns True for Eq and atom_to_z3 accesses Eq via
// duck-typed properties:
//
//	atom.rep = Symbol('=', LogicRelationSort([x.sort for x in self.args]))
//	atom.args = [t1, t2]
//	atom.relname = equals (ivy_logic.py:1145-1147)
func (t *Translator) eqToAtomZ3(eq *Eq) (smt.Z3Expr, error) {
	s1, s2 := eq.T1.NodeSort(), eq.T2.NodeSort()
	repSort, err := NewFunctionSort(s1, s2, Boolean)
	if err != nil {
		return smt.Z3Expr{}, fmt.Errorf("eqToAtomZ3: %w", err)
	}
	eqConst := NewConst("=", repSort)
	pseudoApp, err := NewApply(eqConst, eq.T1, eq.T2)
	if err != nil {
		return smt.Z3Expr{}, fmt.Errorf("eqToAtomZ3: %w", err)
	}
	return t.atomToZ3(pseudoApp)
}

// applyZ3Func translates args via TermToZ3 and applies the predicate function.
// Corresponds to Python apply_z3_func (ivy_solver.py:403).
func (t *Translator) applyZ3Func(pred func(args ...smt.Z3Expr) smt.Z3Expr, terms []Expr) (smt.Z3Expr, error) {
	//xtracer.Trace("ivy_solver.py:404 apply_z3_func() ENTER nargs=%d", len(args))

	// the original python is very polymorphic:
	// Here are the three call sites and what pred can be:
	//
	// Call site 1 — line 497 (term_to_z3): fun is always
	// a z3.FuncDeclRef (from z3.Function()).
	//
	// Call site 2 — line 534 (atom_to_z3):  (translate.go:463)
	// pred comes
	// from z3_predicates[atom.relname], which is
	// populated from three sources:
	// - lookup_native() — returns Python lambdas/callables
	//   (e.g., lambda x,y: z3.If(x < y, ...),
	// lambda x: z3.K(...)) or a z3.FuncDeclRef
	// - get_polymacs() — returns a functools.partial (a callable)
	// - z3.Function() → z3.FuncDeclRef
	// - z3.Const() → z3.BoolRef (or other ExprRef) when the sort
	// is non-functional (a 0-ary predicate/constant)
	//
	// Call site 3 — line 1767 (encode_term): z3_function()
	// returns either z3.Function() →
	// z3.FuncDeclRef, or z3.Const() → z3.ExprRef/z3.BoolRef.
	//
	// So pred has three possible types:
	//
	// ┌────────────────────────┬─────────────────────┬─────────────────────┐
	// │            Type        │            When     │        Branch taken │
	// ├────────────────────────┼─────────────────────┼─────────────────────┤
	// │ z3.BoolRef (or ExprRef)│ 0-ary constant from │ line 405: return it │
	// │                        │ z3.Const()          │ directly            │
	// ├────────────────────────┼─────────────────────┼─────────────────────┤
	// │ Python callable        │ native interp or    │ line 409: pred(*tup)│
	// │ (lambda/partial)       │ polymorphic macro   │                     │
	// ├────────────────────────┼─────────────────────┼─────────────────────┤
	// │ z3.FuncDeclRef         │ z3.Function() result│ line 410-411:       │
	// │                        │                     │ low-level Z3_mk_app │
	// └────────────────────────┴─────────────────────┴─────────────────────┘
	//
	// For the Go port, this naturally maps to an interface{} (or a
	// small sum type) since Go's Expr
	// and FuncDecl are distinct types, and you'd also need to
	// handle Go function values:
	//
	// func ApplyZ3Func(pred interface{}, tup []z3bridge.Expr) z3bridge.Expr {
	//     switch p := pred.(type) {
	//     case z3bridge.Expr:
	//         if p.ExprSort().Kind() == z3bridge.SortBool {
	//             // was isinstance(pred, z3.BoolRef)
	//             assert(len(tup) == 0)
	//             return p
	//         }
	//         // non-boolean Expr — falls through to "not FuncDeclRef" in Python,
	//         // which would try pred(*tup). This likely shouldn't happen in
	//         // practice, but faithfully it's an error here.
	//         panic("ApplyZ3Func: non-boolean Expr passed as pred")
	//         // was isinstance(pred, z3.BoolRef) — 0-ary constant
	//     case func([]z3bridge.Expr) z3bridge.Expr:
	//         // was "not isinstance(pred, z3.FuncDeclRef)" — native callable
	//         return p(tup)
	//     case z3bridge.FuncDecl:
	//         // low-level Z3_mk_app
	//         return p.Apply(tup...)
	//     }
	// }

	args := make([]smt.Z3Expr, len(terms))
	for i, term := range terms {
		a, err := t.TermToZ3(term)
		if err != nil {
			return smt.Z3Expr{}, err
		}
		args[i] = a
	}
	return pred(args...), nil
}

// TermToZ3 translates a term to Z3.
// Corresponds to Python term_to_z3 (ivy_solver.py:444).
func (t *Translator) TermToZ3(term Expr) (smt.Z3Expr, error) {
	//xtracer.Trace("ivy_solver.py:445 term_to_z3() ENTER type=%s name=%s",
	//	iu.ShortTypeName(term), termName(term))

	// Python line 446: if is_boolean(term) and not is_variable(term):
	//     return formula_to_z3_int(term)
	if _, isBool := term.NodeSort().(*BooleanSort); isBool {
		if _, isVar := term.(*LogicVariable); !isVar {
			return t.Formula_to_z3_int(term, "term_to_z3")
		}
	}

	// Python line 481-482: Ite in term context — cond through formula,
	// then/else through term path.
	if ite, ok := term.(*LogicIte); ok {
		cond, err := t.Formula_to_z3_int(ite.Cond, "term_to_z3:ivy_logic.Ite")
		if err != nil {
			return smt.Z3Expr{}, err
		}
		th, err := t.TermToZ3(ite.Then)
		if err != nil {
			return smt.Z3Expr{}, err
		}
		el, err := t.TermToZ3(ite.Else)
		if err != nil {
			return smt.Z3Expr{}, err
		}
		return t.Ctx.Ite(cond, th, el), nil
	}

	// All other non-boolean terms: Variable, Const, non-boolean Apply
	return t.translateCore(term, "term_to_z3")
}

// termName extracts a name from a node for the term_to_z3 XTRACE.
// Python: getattr(term, 'name', getattr(term, 'rep', '?'))
func termName(n Expr) string {
	switch e := n.(type) {
	case *LogicVariable:
		return e.Name
	case *Const:
		return e.Name
	case *Apply:
		if c, ok := e.Func.(*Const); ok {
			return c.Name
		}
		return "?"
	default:
		return "?"
	}
}

// translateVariable translates an Ivy variable to a Z3 const named "name:sortName".
// Corresponds to Python term_to_z3 variable case (ivy_solver.py:418-433).
func (t *Translator) translateVariable(v *LogicVariable) (smt.Z3Expr, error) {
	sort := v.VSort
	sortName := sortDisplayName(sort)
	sksym := v.Name + ":" + sortName
	// Cache key uses structural identity
	key := NodeKey(v.Name + ":" + string(sort.Sexp()))

	// Python: res = z3_constants.get(sksym)
	if cached, ok := t.cache.consts[key]; ok {
		return cached, nil
	}

	// Python line 454: sig = lookup_native(term.sort, sorts, "sort") if sorted else S
	zs, native, err := t.lookupNativeSort(sortName, sort)
	if err != nil {
		return smt.Z3Expr{}, err
	}

	// Python line 455-456: if sig == None: sig = term.sort.to_z3()
	if !native {
		xtracer.Trace("TranslateSort_call callsite=term_to_z3_variable HASH canon=%s", v.Sexp())
		zs, err = t.TranslateSort(sort)
		if err != nil {
			return smt.Z3Expr{}, err
		}
	}

	// Python: res = z3.Const(sksym, sig); z3_constants[sksym] = res
	c := t.Ctx.Const(sksym, zs)
	t.cache.consts[key] = c
	return c, nil
}

// sortDisplayName extracts the display name from a sort for use in Z3 constant
// naming (e.g., "T0:lclock"). Matches Python's term.sort.name.
func sortDisplayName(sort Sort) string {
	switch s := sort.(type) {
	case *UninterpretedSort:
		return s.Name
	case *LogicEnumeratedSort:
		return s.Name
	case *RangeSort:
		return s.Name
	case *BooleanSort:
		return "bool"
	default:
		return string(sort.Sexp())
	}
}

// TranslateVar translates a Variable to a Z3 const without emitting a
// HASH trace. Matches Python's term_to_z3(v).
func (t *Translator) TranslateVar(v *LogicVariable) (smt.Z3Expr, error) {
	return t.translateVariable(v)
}

func (t *Translator) translateVarOrConst(name string, sort Sort) (smt.Z3Expr, error) {
	//xtracer.Trace("ivy_solver.py:287 symbol_to_z3() ENTER name=%s sort=%s", name, sort)
	// Check for numeral with special handling (range sort clamping).
	// Python term_to_z3 lines 439-440: if term.is_numeral(): res = numeral_to_z3(term.rep)
	if IsNumeralName(name) {
		result, err := t.Numeral(name, sort)
		if err != nil {
			return smt.Z3Expr{}, err
		}
		return *result, nil
	} else if es, ok := sort.(*LogicEnumeratedSort); ok && t.s != nil && t.s.sig != nil {
		// Python ivy_solver.py:511:
		//   elif ivy_logic.is_enumerated(term) and ivy_logic.is_interpreted_sort(term.sort):
		//       res = enumerated_to_numeral(term)
		if _, interped := t.s.sig.Interp.Get2(es.Name); interped {
			xtracer.Trace("ivy_solver.py:441 enumerated_to_numeral() ENTER")
			if !EnableInterpretedEnums {
				return smt.Z3Expr{}, fmt.Errorf("cannot interpret enumerated type %q as a native sort (not yet supported)", es.Name)
			}
			ordinal := -1
			for i, eName := range es.Extension {
				if eName == name {
					ordinal = i
					break
				}
			}
			if ordinal < 0 {
				return smt.Z3Expr{}, fmt.Errorf("enum constant %q not found in sort %q extension", name, es.Name)
			}
			return t.enumeratedToNumeralZ3(ordinal, es)
		}
	}

	// Python term_to_z3() at ivy_solver.py:479 does:
	//     z3_constants.get(str(term.rep)).
	//
	// For enum constants pre-registered by enumeratedsort(), this cache
	// hit returns immediately without calling solver_name or to_z3.
	// Only enum constants get this early check because Python's z3_constants
	// cache only effectively works for enum constants (string-to-string key
	// match). Non-enum constants use Symbol object keys for storage but
	// string keys for lookup, so the cache never hits for them — solver_name
	// is always called. We must match that behavior.
	if es := t.cachedEnumConstSort(sort); es != nil {
		key := NodeKey(name + ":" + string(es.Sexp()))
		if cached, ok := t.cache.consts[key]; ok {
			return cached, nil
		}
	}

	// Python term_to_z3 evaluates `sig = iso.to_z3()` BEFORE
	// `z3.Const(solver_name(term.rep), sig)`, so the to_z3 trace
	// (functionsort/uninterpretedsort) fires before the solver_name trace.
	// We must mirror that order.
	//
	// IMPORTANT: do NOT cache-hit here for non-enum constants. Python's
	// z3_constants cache (ivy_solver.py:479) writes with `term.rep` as key
	// but reads with `str(term.rep)` as key — for non-enum constants the
	// cache never hits, so Python re-runs iso.to_z3() and solver_name on
	// every encounter. Go must mirror this so the trace counts match.
	// (See the comment above about Python's broken cache behavior, and
	// the divergence at log.red step 247865 that surfaced when Go's
	// shared session cache started hitting these constants.)
	if FirstOrderSort(sort) {
		if xtracer.Enabled && !xtracer.Suppressed {
			xtracer.Trace("TranslateSort_call callsite=term_to_z3_const HASH canon=(Symbol name:%s sort:%s)", name, sort.Sexp())
		}
		zs, err := t.TranslateSort(sort)
		if err != nil {
			return smt.Z3Expr{}, err
		}
		z3name := t.z3Name(name, sort)
		c := t.Ctx.Const(z3name, zs)
		// IMPORTANT: do NOT write to t.cache.consts here. Python's z3_constants
		// cache (ivy_solver.py:479) is broken for non-enum constants — it
		// writes with `term.rep` (Symbol object) but reads with `str(term.rep)`
		// (string), so subsequent encounters of the same const always re-run
		// iso.to_z3() and solver_name. We must mirror that, otherwise Go's
		// shared session cache silently hits these entries and emits fewer
		// traces than Python (see divergence at log.red step 253692, where
		// __fml:ph was cached on first encounter and missed Python's
		// term_to_z3_const trace on the second encounter).
		// Enum CONSTRUCTORS are still cached, but that happens in
		// TranslateSort's EnumeratedSort case, not here.
		return c, nil
	}

	// Function sort with single element (0-ary function) → treat as first-order
	if fs, ok := sort.(*LogicFunctionSort); ok && fs.Arity() == 0 {
		xtracer.Trace("TranslateSort_call callsite=symbol_to_z3_const HASH canon=(Symbol name:%s sort:%s)", name, sort.Sexp())
		zs, err := t.TranslateSort(fs.Range())
		if err != nil {
			return smt.Z3Expr{}, err
		}
		key := NodeKey(name + ":" + string(fs.Range().Sexp()))
		if cached, ok := t.cache.consts[key]; ok {
			return cached, nil
		}
		z3name := t.z3Name(name, sort)
		c := t.Ctx.Const(z3name, zs)
		t.cache.consts[key] = c
		return c, nil
	}

	// Higher-order bare Const: mirror Python symbol_to_z3
	// (ivy_solver.py:299-301), which creates a z3.Function inline and
	// does NOT cache anywhere. We call functionSort directly so the
	// "functionsort() ENTER" xtrace fires every time (matching Python,
	// where symbol_to_z3 has no cache). Going through makeFuncDecl
	// would write t.cache.z3_functions (Python's z3_functions cache), which
	// symbol_to_z3 does not populate in Python, and would also
	// suppress the trace on subsequent visits.
	if fs, ok := sort.(*LogicFunctionSort); ok {
		// Python symbol_to_z3 (ivy_solver.py:300-305): emits callsite trace
		// before s.sort.to_z3(), which dispatches to functionsort. Mirror order.
		xtracer.Trace("TranslateSort_call callsite=symbol_to_z3_func HASH canon=(Symbol name:%s sort:%s)", name, sort.Sexp())
		if _, err := t.functionSort(fs); err != nil { // emits functionsort() ENTER
			return smt.Z3Expr{}, err
		}
		zs, err := t.TranslateSort(fs.Range())
		if err != nil {
			return smt.Z3Expr{}, err
		}
		z3name := t.z3Name(name, sort)
		return t.Ctx.Const(z3name, zs), nil
	}

	return smt.Z3Expr{}, fmt.Errorf("cannot translate %s with sort %s to Z3", name, sort)
}

// cachedEnumConstSort returns the concrete enum sort whose constructors
// enumeratedsort() registers in z3_constants. Python looks up enum
// constructors by text before any term_to_z3_const trace; for interpreted
// sorts the term still carries the outer UninterpretedSort, so Go must look
// through sig.interp to find the cached constructor key.
func (t *Translator) cachedEnumConstSort(sort Sort) *LogicEnumeratedSort {
	if es, ok := sort.(*LogicEnumeratedSort); ok {
		return es
	}
	if t == nil || t.s == nil || t.s.sig == nil {
		return nil
	}
	if interp, ok := t.s.sig.Interp.Get2(sortDisplayName(sort)); ok {
		if es, ok := interp.(*LogicEnumeratedSort); ok {
			return es
		}
	}
	return nil
}

// enumeratedToNumeralZ3 converts an enum ordinal to a Z3 expression in the
// sort that the enum is interpreted as. Called when EnableInterpretedEnums
// is true and the enum sort has a numeric interpretation in sig.Interp.
func (t *Translator) enumeratedToNumeralZ3(ordinal int, es *LogicEnumeratedSort) (smt.Z3Expr, error) {
	itp := t.s.sig.Interp.Get(es.Name)
	switch v := itp.(type) {
	case string:
		switch v {
		case "int", "nat":
			return t.Ctx.IntVal(int64(ordinal)), nil
		default:
			if strings.HasPrefix(v, "bv[") && strings.HasSuffix(v, "]") {
				widthStr := v[3 : len(v)-1]
				width, err := strconv.Atoi(widthStr)
				if err != nil {
					return smt.Z3Expr{}, fmt.Errorf("bad bv width in interpretation of %q: %v", es.Name, err)
				}
				if ordinal >= (1 << width) {
					return smt.Z3Expr{}, fmt.Errorf("enum ordinal %d exceeds bv[%d] capacity", ordinal, width)
				}
				return t.Ctx.BvVal(int64(ordinal), width), nil
			}
			return smt.Z3Expr{}, fmt.Errorf("cannot interpret enum %q as native sort %q", es.Name, v)
		}
	case *RangeSort:
		return t.Ctx.IntVal(int64(ordinal)), nil
	default:
		return smt.Z3Expr{}, fmt.Errorf("cannot interpret enum %q: unsupported interpretation type %T", es.Name, itp)
	}
}

func (t *Translator) getFuncDecl(fn Expr) (smt.FuncDecl, error) {
	switch f := fn.(type) {
	case *Const:
		fs, ok := f.CSort.(*LogicFunctionSort)
		if !ok {
			return smt.FuncDecl{}, fmt.Errorf("expected FunctionSort for Apply func, got %T", f.CSort)
		}
		return t.makeFuncDecl(f.Name, fs)

	case *LogicVariable:
		fs, ok := f.VSort.(*LogicFunctionSort)
		if !ok {
			return smt.FuncDecl{}, fmt.Errorf("expected FunctionSort for Apply func, got %T", f.VSort)
		}
		return t.makeFuncDecl(f.Name, fs)

	default:
		return smt.FuncDecl{}, fmt.Errorf("unsupported Apply func type: %T", fn)
	}
}

// functionSort mirrors Python's functionsort (ivy_solver.py:278-283).
// Translates a FunctionSort to its list of Z3 sorts: [domain..., range].
// ALWAYS emits the functionsort() ENTER trace — there is no caching
// here, matching Python's monkey-patched FunctionSort.to_z3 = functionsort
// (ivy_solver.py:304). Callers that want caching must wrap this themselves
// (e.g. makeFuncDecl). Callers that need to mirror Python's uncached
// callsites (e.g. lt_pred) must call this helper directly so the trace
// fires every time.
func (t *Translator) functionSort(fs *LogicFunctionSort) ([]smt.Z3Sort, error) {
	xtracer.Trace("ivy_solver.py:279 functionsort() ENTER")

	domain := fs.Domain()
	sig := make([]smt.Z3Sort, 0, len(domain)+1)
	for _, d := range domain {
		xtracer.Trace("TranslateSort_call callsite=functionsort_dom HASH canon=%s", d.Sexp())
		zs, err := t.TranslateSort(d)
		if err != nil {
			return nil, err
		}
		sig = append(sig, zs)
	}

	// Python:
	//   if fs.is_relational(): return [s.to_z3() for s in fs.dom] + [z3.BoolSort()]
	//   else:                  return [s.to_z3() for s in fs.dom] + [fs.rng.to_z3()]
	// Note: Python short-circuits the rng.to_z3() call when relational,
	// so no extra trace fires for the Boolean range. We mirror that.
	var rng smt.Z3Sort
	if IsRelationalSort(fs) {
		rng = t.Ctx.BoolSort()
	} else {
		xtracer.Trace("TranslateSort_call callsite=functionsort_rng HASH canon=%s", fs.Range().Sexp())
		var err error
		rng, err = t.TranslateSort(fs.Range())
		if err != nil {
			return nil, err
		}
	}
	sig = append(sig, rng)
	return sig, nil
}

// makeFuncDecl returns a Z3 FuncDecl for (name, fs), caching the
// result in t.cache.z3_functions.
//
// This is the TERM-PATH helper only — the Go analog of Python's
// z3_functions cache (ivy_solver.py:500-508). Callers on the atom
// path (atomToZ3) and the symbol-bare path (translateVarOrConst
// higher-order branch) MUST NOT call this helper; they must build
// the FuncDecl inline via t.functionSort + t.Ctx.Function so that
// Python's independent z3_predicates / symbol_to_z3 xtrace semantics
// are preserved. Sharing this cache across paths suppresses the
// functionsort() ENTER trace on downstream misses and diverges from
// Python. See atomToZ3, translateVarOrConst, and ltPred for the
// inline-creation precedent.
func (t *Translator) makeFuncDecl(name string, fs *LogicFunctionSort) (smt.FuncDecl, error) {
	key := NodeKey(name + ":" + string(fs.Sexp()))
	if cached, ok := t.cache.z3_functions[key]; ok {
		return cached, nil
	}

	// Python: term_to_z3 line 534 does `sig = term.rep.sort.to_z3()`. The
	// .to_z3() dispatches to functionsort, so Python emits the term_to_z3_func
	// callsite trace just before functionsort. Mirror that here.
	xtracer.Trace("TranslateSort_call callsite=term_to_z3_func HASH canon=(Symbol name:%s sort:%s)", name, fs.Sexp())
	sig, err := t.functionSort(fs)
	if err != nil {
		return smt.FuncDecl{}, err
	}
	zDomain := sig[:len(sig)-1]
	zRange := sig[len(sig)-1]

	z3name := t.z3Name(name, fs)

	fd := t.Ctx.Function(z3name, zDomain, zRange)
	t.cache.z3_functions[key] = fd
	return fd, nil
}

func (t *Translator) translateQuantifier(isForall bool, variables []*LogicVariable, body Expr) (smt.Z3Expr, error) {
	return t.translateQuantifierWithConstraints(isForall, variables, body, true)
}

func (t *Translator) translateRawForAll(variables []*LogicVariable, body Expr, rawNames bool) (smt.Z3Expr, error) {
	if rawNames {
		return t.translateRawForAllRawNames(variables, body)
	}
	return t.translateQuantifierWithConstraints(true, variables, body, false)
}

func (t *Translator) translateRawForAllRawNames(variables []*LogicVariable, body Expr) (smt.Z3Expr, error) {
	if len(variables) == 0 {
		return t.Formula_to_z3_int(body, "translateRawForAllRawNames() no variables")
	}
	type savedConst struct {
		key NodeKey
		old smt.Z3Expr
		had bool
	}
	saved := make([]savedConst, 0, len(variables))
	defer func() {
		for i := len(saved) - 1; i >= 0; i-- {
			item := saved[i]
			if item.had {
				t.cache.consts[item.key] = item.old
			} else {
				delete(t.cache.consts, item.key)
			}
		}
	}()
	bound := make([]smt.Z3Expr, len(variables))
	for i, v := range variables {
		sort := v.VSort
		sortName := sortDisplayName(sort)
		zs, native, err := t.lookupNativeSort(sortName, sort)
		if err != nil {
			return smt.Z3Expr{}, err
		}
		if !native {
			zs, err = t.TranslateSort(sort)
			if err != nil {
				return smt.Z3Expr{}, err
			}
		}
		z3Var := t.Ctx.Const(v.Name, zs)
		key := NodeKey(v.Name + ":" + string(v.VSort.Sexp()))
		old, had := t.cache.consts[key]
		saved = append(saved, savedConst{key: key, old: old, had: had})
		t.cache.consts[key] = z3Var
		bound[i] = z3Var
	}
	zBody, err := t.Formula_to_z3_int(body, "translateRawForAllRawNames() body")
	if err != nil {
		return smt.Z3Expr{}, err
	}
	bodySort := zBody.ExprSort()
	if bodySort.Kind() != smt.SortBool {
		return smt.Z3Expr{}, fmt.Errorf("quantifier body must be Bool, got sort %s", bodySort.String())
	}
	return t.Ctx.ForAll(bound, zBody), nil
}

func (t *Translator) translateQuantifierWithConstraints(isForall bool, variables []*LogicVariable, body Expr, addConstraints bool) (smt.Z3Expr, error) {
	if len(variables) == 0 {
		return t.Formula_to_z3_int(body, "translateQuantifier() no variables")
	}

	// Python (ivy_solver.py:691-694) translates the BODY FIRST via the args
	// list comprehension, THEN translates the bound variables via term_to_z3.
	// We must mirror that order so that:
	//   (a) variables encountered as free in the body get cached during body
	//       translation,
	//   (b) the subsequent term_to_z3(v) for each bound variable hits the
	//       cache and emits no extra trace.
	// Reversing this order (bound vars first, then body) was the cause of
	// the log.red divergence at step 248831 — Go was emitting term_to_z3
	// traces for bound vars while Python was already inside the body
	// translating an atom.
	zBody, err := t.Formula_to_z3_int(body, "translateQuantifier() len(variables) > 0")
	if err != nil {
		return smt.Z3Expr{}, err
	}

	// Now translate the bound variables. Each translateVariable call should
	// be a cache hit (since the body already translated and cached them).
	// translateVariable already calls TranslateSort internally on cache miss
	// (matching Python's term_to_z3 variable case at line 494).
	bound := make([]smt.Z3Expr, len(variables))
	for i, v := range variables {
		z3Var, err := t.translateVariable(v)
		if err != nil {
			return smt.Z3Expr{}, err
		}
		key := NodeKey(v.Name + ":" + string(v.VSort.Sexp()))
		bound[i] = z3Var
		// Defensive: ensure the cache has this exact const (no-op on hit).
		t.cache.consts[key] = bound[i]
	}

	// Validate that the body is a Bool expression before wrapping with
	// constraints or passing to Z3, which would otherwise panic with a
	// type error.
	bodySort := zBody.ExprSort()
	if bodySort.Kind() != smt.SortBool {
		return smt.Z3Expr{}, fmt.Errorf("quantifier body must be Bool, got sort %s", bodySort.String())
	}

	// Delegate to forall/exists which call quantConstraints.
	// Matches Python: formula_to_z3_int calls forall()/exists() after
	// translating body and variables.
	if isForall {
		if !addConstraints {
			return t.Ctx.ForAll(bound, zBody), nil
		}
		return t.forall(variables, bound, zBody)
	}
	if !addConstraints {
		return t.Ctx.Exists(bound, zBody), nil
	}
	return t.exists(variables, bound, zBody)
}

// --- Convenience functions ---

// Direct queries leave free variables as shared solver constants. Apply Ivy's
// bounds to these witnesses and to the ranges of all symbols in the query.
func (t *Translator) addQuerySortBounds(solver *smt.Z3Solver, formulas ...Expr) error {
	bounded := false
	for _, interpretation := range t.s.sig.Interp.All() {
		if _, ok := interpretation.(*RangeSort); ok || interpretation == "nat" {
			bounded = true
			break
		}
	}
	if !bounded {
		return nil
	}
	query := &LogicAnd{Terms: formulas}
	symbolBounds, err := t.s.typeConstraints(UsedSymbolsInOrderAst(query))
	if err != nil {
		return err
	}
	for _, bound := range symbolBounds {
		solver.Assert(bound)
	}
	vars := FreeVariablesList(query)
	zvars := make([]smt.Z3Expr, len(vars))
	for i, v := range vars {
		zvars[i], err = t.TranslateVar(v)
		if err != nil {
			return err
		}
	}
	varBounds, err := t.quantConstraints(vars, zvars)
	if err != nil {
		return err
	}
	for _, bound := range varBounds {
		solver.Assert(bound)
	}
	return nil
}

// Implies checks if f1 implies f2 using Z3.
// Returns true if f1 => f2 is valid (i.e., f1 && !f2 is unsatisfiable).
func (t *Translator) Implies(f1, f2 Expr) (bool, error) {
	zf1, err := t.Formula_to_z3_int(f1, "zf1 translate.go:921 Implies")
	if err != nil {
		return false, err
	}
	zf2, err := t.Formula_to_z3_int(f2, "zf2 translate.go:925 Implies")
	if err != nil {
		return false, err
	}

	s := t.newZ3Solver()
	s.Assert(zf1)
	s.Assert(t.Ctx.Not(zf2))
	if err := t.addQuerySortBounds(s, f1, f2); err != nil {
		return false, err
	}

	result := s.Check()
	switch result {
	case smt.Unsat:
		return true, nil // f1 => f2 is valid
	case smt.Sat:
		return false, nil // f1 does not imply f2
	default:
		return false, fmt.Errorf("z3 returned unknown")
	}
}

// translateBuiltinOp — REMOVED.
// Python has no equivalent; all function applications go through
// lookup_native → functions()/relations() dispatch. Go must do the same
// via LookupNative → Functions()/Relations(). See ivy_solver.py lines
// 530-541 (term_to_z3 "else" branch) and lines 519-523 (atom_to_z3).

// parseBfeParams parses "bfe[lo:hi]", "bfe[lo,hi]", or "bfe[lo][hi]" and returns (lo, hi, ok).
// Python uses bfe[lo][hi] format via parse_int_params.
func parseBfeParams(name string) (int, int, bool) {
	// Expected format: bfe[lo:hi] or bfe[lo,hi] or bfe[lo][hi]
	inner := name[4:] // skip "bfe["
	if len(inner) < 2 || inner[len(inner)-1] != ']' {
		return 0, 0, false
	}
	inner = inner[:len(inner)-1] // strip trailing "]"
	sep := -1
	for i, c := range inner {
		if c == ':' || c == ',' {
			sep = i
			break
		}
	}
	if sep < 0 {
		// Try bfe[lo][hi] format: inner is "lo][hi" after stripping last ']'
		bracket := strings.Index(inner, "][")
		if bracket >= 0 {
			var lo, hi int
			_, err1 := fmt.Sscanf(inner[:bracket], "%d", &lo)
			_, err2 := fmt.Sscanf(inner[bracket+2:], "%d", &hi)
			if err1 != nil || err2 != nil {
				return 0, 0, false
			}
			return lo, hi, true
		}
		return 0, 0, false
	}
	var lo, hi int
	_, err1 := fmt.Sscanf(inner[:sep], "%d", &lo)
	_, err2 := fmt.Sscanf(inner[sep+1:], "%d", &hi)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return lo, hi, true
}

// IsSat checks if the formula is satisfiable.
func (t *Translator) IsSat(f Expr) (smt.Z3CheckResult, error) {
	zf, err := t.Formula_to_z3_int(f, "IsSat")
	if err != nil {
		return smt.Unknown, err
	}
	s := t.newZ3Solver()
	s.Assert(zf)
	if err := t.addQuerySortBounds(s, f); err != nil {
		return smt.Unknown, err
	}
	return s.Check(), nil
}

// ParseArraySortName parses an array sort name like "arr[dom][rng]" into
// the domain and range sort names.
// Corresponds to Python ivy_solver.py:115 check for arr[ prefix and
// parse_array_theory call.
func ParseArraySortName(name string) (dom, rng string, ok bool) {
	if !strings.HasPrefix(name, "arr[") {
		return "", "", false
	}
	// Format: arr[dom][rng]
	rest := name[4:] // skip "arr["
	// Find matching ']' for domain
	depth := 1
	i := 0
	for i < len(rest) && depth > 0 {
		if rest[i] == '[' {
			depth++
		} else if rest[i] == ']' {
			depth--
		}
		if depth > 0 {
			i++
		}
	}
	if depth != 0 || i >= len(rest) {
		return "", "", false
	}
	dom = rest[:i]
	rest = rest[i+1:] // skip ']'
	// Now expect [rng]
	if len(rest) < 3 || rest[0] != '[' || rest[len(rest)-1] != ']' {
		return "", "", false
	}
	rng = rest[1 : len(rest)-1]
	return dom, rng, true
}
