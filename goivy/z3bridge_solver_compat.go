// Additional solver utility functions for compatibility checking
// and type system integration.
// Ported from Python's ivy_solver.py.
package goivy

import (
	"fmt"
	"iter"

	"github.com/glycerine/ivy/goivy/smt"
	"github.com/glycerine/ivy/goivy/xtracer"
)

// CheckNativeCompatSym checks if a symbol's sort is compatible with native Z3 types.
// If the symbol has a native interpretation, creates dummy Z3 args and invokes
// LookupNative to verify the returned sort matches.
// Returns an error if there's a compatibility issue.
// Corresponds to Python's check_native_compat_sym.
func (s *Solver) CheckNativeCompatSym(sym *Const) (retErr error) {
	xtracer.Trace("ivy_solver.py:350 check_native_compat_sym() ENTER sym=%s", sym)
	if s.sig == nil {
		return nil
	}
	interp, explicit := s.sig.Interp.Get2(sym.Name)
	if !explicit {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("cannot interpret %s as %v: %v", sym.Name, interp, r)
		}
	}()

	table, kind := s.Functions, "function"
	if IsRelationalSort(sym.CSort) {
		table, kind = s.Relations, "relation"
	}
	fn, ok := s.LookupNative(sym, table, kind).(NativeFunc)
	if !ok || fn == nil {
		return fmt.Errorf("%v is not a supported Z3 %s", interp, kind)
	}

	domain := SortDomain(sym.CSort)
	args := make([]smt.Z3Expr, len(domain))
	ctx := s.tr.Ctx
	for i, d := range domain {
		xtracer.Trace("TranslateSort_call callsite=check_native_compat_dom HASH canon=%s", d.Sexp())
		zs, ok, err := s.tr.lookupNativeSort(IvySortName(d), d)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("cannot interpret %s as %v: domain sort %q is uninterpreted", sym.Name, interp, d)
		}
		// Python casts the numeral "0" to each domain sort before calling
		// the operator. Only arithmetic and bit-vector sorts support it.
		switch zs.Kind() {
		case smt.SortInt, smt.SortReal, smt.SortBV:
			args[i] = ctx.Const(fmt.Sprintf("__compat_check_%d", i), zs)
		default:
			return fmt.Errorf("cannot interpret %s as %v: cannot cast a numeral to domain sort %s", sym.Name, interp, d)
		}
	}
	arityOK := len(args) == 2
	switch interp {
	case "concat", "-":
		arityOK = len(args) >= 1
	case "bvnot":
		arityOK = len(args) == 1
	case "arrupd":
		arityOK = len(args) == 3
	}
	if !arityOK {
		return fmt.Errorf("cannot interpret %s as %v: wrong number of arguments (%d)", sym.Name, interp, len(args))
	}
	actual := fn(args...).ExprSort()
	rng := SortRange(sym.CSort)
	xtracer.Trace("TranslateSort_call callsite=check_native_compat_rng HASH canon=%s", rng.Sexp())
	expected, ok, err := s.tr.lookupNativeSort(IvySortName(rng), rng)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("cannot interpret %s as %v: range sort %q is uninterpreted", sym.Name, interp, rng)
	}
	if !expected.Equal(actual) {
		return fmt.Errorf("cannot interpret %s as %v: range sort %s=%s does not match %s",
			sym.Name, interp, rng, s.tr.z3SortPythonString(expected), s.tr.z3SortPythonString(actual))
	}
	return nil
}

// CheckNativeCompatSymStatic is the old static version for backward compatibility.
func CheckNativeCompatSymStatic(sig *Sig, sym *Const) error {
	xtracer.Trace("ivy_solver.py:350 check_native_compat_sym() ENTER sym=%s", sym)
	if !IsFunctionSort(sym.CSort) {
		return nil
	}
	fs, ok := sym.CSort.(*LogicFunctionSort)
	if !ok {
		return nil
	}
	for _, d := range fs.Domain() {
		if err := checkSortCompat(sig, d); err != nil {
			return fmt.Errorf("symbol %s: domain sort %s: %w", sym.Name, d, err)
		}
	}
	if err := checkSortCompat(sig, fs.Range()); err != nil {
		return fmt.Errorf("symbol %s: range sort %s: %w", sym.Name, fs.Range(), err)
	}
	return nil
}

func checkSortCompat(sig *Sig, s Sort) error {
	// Check that the sort either has no interpretation or a compatible one
	name := IvySortName(s)
	interp, ok := sig.Interp.Get2(name)
	if !ok {
		return nil // no interpretation = OK
	}
	switch v := interp.(type) {
	case string:
		if IsSolverSort(v) || v == "int" || v == "nat" {
			return nil
		}
		_, _, ok := ParseArrayTheory(v)
		if ok {
			return nil
		}
		return fmt.Errorf("unsupported native type: %s", v)
	}
	return nil
}

// interpretedSymbols yields each explicitly interpreted symbol and overload in
// declaration order, skipping entries that interpret a sort.
func interpretedSymbols(sig *Sig) iter.Seq[*Const] {
	return func(yield func(*Const) bool) {
		if sig == nil {
			return
		}
		for name := range sig.Interp.All() {
			entry, ok := sig.Symbols.Get2(name)
			if !ok {
				continue
			}
			if entry.Union == nil {
				if !yield(NewConst(name, entry.Sort)) {
					return
				}
				continue
			}
			for _, sort := range entry.Union.Sorts {
				if !yield(NewConst(name, sort)) {
					return
				}
			}
		}
	}
}

func checkIsolateNativeCompat(mod *Module) error {
	xtracer.Trace("ivy_solver.py:374 check_compat() ENTER")
	var solver *Solver
	for sym := range interpretedSymbols(mod.Sig) {
		if solver == nil {
			solver = NewSolver(mod, mod.Cfg.SolverOpts)
			defer solver.Close()
		}
		if err := solver.CheckNativeCompatSym(sym); err != nil {
			return err
		}
	}
	return nil
}

// CheckCompat checks interpreted symbols in the signature for native compatibility.
func (s *Solver) CheckCompat() []error {
	xtracer.Trace("ivy_solver.py:374 check_compat() ENTER")
	var errs []error
	for sym := range interpretedSymbols(s.sig) {
		if err := s.CheckNativeCompatSym(sym); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// CheckCompatStatic checks sort names without invoking the native operators.
func CheckCompatStatic(sig *Sig) []error {
	xtracer.Trace("ivy_solver.py:374 check_compat() ENTER")
	var errs []error
	for sym := range interpretedSymbols(sig) {
		if err := CheckNativeCompatSymStatic(sig, sym); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// TermsMatch checks if tl2 is an instance of tl1, where variables in tl1
// can be bound to terms in tl2 with consistency checking.
// Corresponds to Python's terms_match (ivy_solver.py:753-766).
func TermsMatch(tl1, tl2 []Expr) bool {
	xtracer.Trace("ivy_solver.py:830 terms_match() ENTER")
	if len(tl1) != len(tl2) {
		return false
	}
	env := make(map[string]string)
	for i := range tl1 {
		x := tl1[i]
		y := tl2[i]
		if v, ok := x.(*LogicVariable); ok {
			yName := exprName(y)
			if prev, exists := env[v.Name]; exists {
				if yName != prev {
					return false
				}
			} else {
				env[v.Name] = yName
			}
		} else {
			if exprName(x) != exprName(y) {
				return false
			}
		}
	}
	return true
}

// exprName extracts the representative name from an expression
// (Symbol.Name, Variable.Name, or string representation).
func exprName(e Expr) string {
	switch v := e.(type) {
	case *Const:
		return v.Name
	case *LogicVariable:
		return v.Name
	default:
		return fmt.Sprint(e)
	}
}

// GetArgRange returns the range of argument values from a model for a function symbol.
func (s *Solver) GetArgRange(model *HerbrandModel, x *Const) []Expr {
	xtracer.Trace("ivy_solver.py:846 get_arg_range() ENTER")
	sort := SortRange(x.CSort)
	universe := model.SortUniverse(sort)
	result := make([]Expr, len(universe))
	for i, c := range universe {
		result[i] = c
	}
	return result
}

// ModelIfNone returns the provided model, or creates one from clauses if nil.
// If model is nil, it performs the incremental sort-size search to find a
// small model. All uninterpreted sorts are searched at the same size N
// simultaneously, matching Python's model_if_none (ivy_solver.py:1135-1161).
// The implied parameter is negated and added to the solver (not conjoined).
func (s *Solver) ModelIfNone(clauses *Clauses, implied *Clauses, model *HerbrandModel) *HerbrandModel {
	h, _ := s.modelIfNone(clauses, implied, model)
	return h
}

func (s *Solver) modelIfNone(clauses *Clauses, implied *Clauses, model *HerbrandModel) (*HerbrandModel, error) {
	xtracer.Trace("ivy_solver.py:1238 model_if_none() ENTER")
	if model != nil {
		return model, nil
	}

	z3solver := s.newZ3Solver()

	// Add main clauses
	zc, err := s.ClausesToZ3(clauses)
	if err != nil {
		return nil, err
	}
	z3solver.Assert(zc)

	// Add negation of implied (if any)
	if implied != nil {
		zi, err := s.NotClausesToZ3(implied)
		if err != nil {
			return nil, err
		}
		z3solver.Assert(zi)
	}

	// Collect uninterpreted sorts from the signature
	var uninterpSorts []Sort
	if s.sig != nil {
		for name, sort := range s.sig.Sorts.All() {
			if _, interp := s.sig.Interp.Get2(name); !interp {
				if _, isUS := sort.(*UninterpretedSort); isUS {
					uninterpSorts = append(uninterpSorts, sort)
				}
			}
		}
	}

	// Simultaneous sort-size search: try all sorts at size N together
	for sortSize := 1; ; sortSize++ {
		z3solver.Push()
		for _, sort := range uninterpSorts {
			sc := SortSizeConstraint(sort, sortSize)
			zsc, err := s.formulaToZ3(sc)
			if err != nil {
				z3solver.Pop()
				return nil, err
			}
			z3solver.Assert(zsc)
		}
		result, err := s.decideZ3(z3solver)
		if err != nil {
			z3solver.Pop()
			return nil, err
		}
		if result == smt.Sat {
			m := z3solver.Model()
			if m == nil {
				z3solver.Pop()
				return nil, fmt.Errorf("solver returned sat but no model")
			}
			// Collect vocabulary
			symSet := clauses.Symbols()
			if implied != nil {
				for sKey, sNode := range implied.Symbols().All() {
					symSet.Set(sKey, sNode)
				}
			}
			vocab := make([]*Const, 0, symSet.Len())
			for _, sym := range symSet.All() {
				if c, ok := sym.(*Const); ok {
					vocab = append(vocab, c)
				}
			}
			h := NewHerbrandModel(s, z3solver, m, vocab)
			z3solver.Pop()
			return h, nil
		}
		z3solver.Pop()

		if len(uninterpSorts) == 0 {
			return nil, nil
		}
		// A singleton bound can fail even when the clauses have a model.
		// Check the unbounded problem once before trying larger domains.
		if sortSize == 1 {
			result, err := s.decideZ3(z3solver)
			if err != nil || result == smt.Unsat {
				return nil, err
			}
		}
	}
}

// CollectModelValues collects all model values for a symbol of a given sort.
func (s *Solver) CollectModelValues(sort Sort, model *HerbrandModel, sym *Const) []*Const {
	xtracer.Trace("ivy_solver.py:884 collect_model_values() ENTER sort=%v", sort)
	if model == nil {
		return nil
	}
	return model.SortUniverse(sort)
}

// NumeralAssign assigns numeral names to universe elements, respecting existing
// numerals in the clause set.
//
// For each sort:
//  1. First assigns existing numerals from the clause set to their model values.
//  2. Then assigns fresh numeral names (0, 1, 2, ...) to remaining elements,
//     skipping names already used by existing numerals.
//
// Returns a map from model element names to numeral names.
//
// Corresponds to Python numeral_assign (lines 1338-1371).
func NumeralAssign(model *HerbrandModel) map[string]string {
	xtracer.Trace("ivy_solver.py:1480 numeral_assign() ENTER")
	return NumeralAssignWithClauses(model, nil)
}

// NumeralAssignWithClauses is the full version that respects existing numerals.
func NumeralAssignWithClauses(model *HerbrandModel, clauses *Clauses) map[string]string {
	result := make(map[string]string)

	// Collect existing numerals from clauses, grouped by sort
	numBySort := make(map[string][]*Const)
	if clauses != nil {
		usedConsts := ConstantsClauses(clauses)
		for _, c := range usedConsts {
			if IsNumeral(c) {
				sortName := IvySortName(SortRange(c.CSort))
				numBySort[sortName] = append(numBySort[sortName], c)
			}
		}
	}

	for _, sort := range model.Sorts() {
		sortName := IvySortName(sort)

		// Skip interpreted sorts
		if IsInterpretedSort(model.sig, sort) {
			continue
		}

		// First pass: assign existing numerals to their model values
		usedNumerals := make(map[string]bool)
		foom := make(map[string]*Const) // model element → numeral

		// Match Python defaultdict auto-vivification
		if _, ok := numBySort[sortName]; !ok {
			numBySort[sortName] = nil
		}
		for _, num := range numBySort[sortName] {
			modelVal := model.EvalConstant(num)
			if modelVal != nil {
				if _, already := foom[modelVal.Name]; already {
					// Two numerals assigned same value — warn but continue
					continue
				}
				foom[modelVal.Name] = num
				usedNumerals[num.Name] = true
			}
		}

		// Second pass: assign fresh numerals to remaining elements
		elems := model.SortedSortUniverse(sort)
		i := 0
		for _, c := range elems {
			if _, assigned := foom[c.Name]; !assigned {
				// Find next unused numeral name
				for {
					name := fmt.Sprintf("%d", i)
					i++
					numConst := NewConst(name, sort)
					if !usedNumerals[numConst.Name] {
						foom[c.Name] = numConst
						break
					}
				}
			}
		}

		// Copy into result
		for elemName, numConst := range foom {
			result[elemName] = numConst.Name
		}
	}

	return result
}

// MineInterpretedConstants extracts interpreted constants from a Z3 model.
// This is called during HerbrandModel construction but also available separately.
func (s *Solver) MineInterpretedConstants(vocab []*Const) map[string][]*Const {
	xtracer.Trace("ivy_solver.py:891 mine_interpreted_constants() ENTER")
	result := make(map[string][]*Const)
	for _, c := range vocab {
		sortName := IvySortName(SortRange(c.CSort))
		if !IsInterpretedSort(s.sig, c.CSort) {
			continue
		}
		result[sortName] = append(result[sortName], c)
	}
	return result
}

// GetPolymacs returns polymorphic macros for an operator.
func GetPolymacs(op string) func([]Expr) Expr {
	xtracer.Trace("ivy_solver.py:513 get_polymacs() ENTER op=%s", op)
	switch op {
	case "<=":
		return func(args []Expr) Expr {
			if len(args) != 2 {
				return nil
			}
			lt := MustApply(NewConst("<", LogicRelationSort([]Sort{args[0].NodeSort(), args[1].NodeSort()})), args...)
			eq := &Eq{T1: args[0], T2: args[1]}
			return &LogicOr{Terms: []Expr{lt, eq}}
		}
	case ">":
		return func(args []Expr) Expr {
			if len(args) != 2 {
				return nil
			}
			return MustApply(NewConst("<", LogicRelationSort([]Sort{args[1].NodeSort(), args[0].NodeSort()})), args[1], args[0])
		}
	case ">=":
		return func(args []Expr) Expr {
			if len(args) != 2 {
				return nil
			}
			lt := MustApply(NewConst("<", LogicRelationSort([]Sort{args[1].NodeSort(), args[0].NodeSort()})), args[1], args[0])
			eq := &Eq{T1: args[0], T2: args[1]}
			return &LogicOr{Terms: []Expr{lt, eq}}
		}
	}
	return nil
}
