package goivy

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// Encoder wraps an Aiger circuit with multi-bit encoding for finite sorts.
// Non-boolean sorts are represented as multiple AIGER bits (binary encoding).
// Python: ivy_mc.py Encoder class — inputs/latches/outputs are [Symbol],
// encoding maps Symbol → [Symbol].
type Encoder struct {
	Inputs             []*Const                // original multi-bit input symbols
	Latches            []*Const                // original multi-bit latch symbols
	Outputs            []*Const                // original multi-bit output symbols
	Encoding           map[NodeKey][]string    // lg.Key(sym) -> list of sub-bit names
	Sub                *Aiger                  // underlying AIGER circuit
	Ops                map[string]ArithOp      // arithmetic operations
	IsConstructor      func(*Const) bool       // checks if symbol is a constructor
	ConstructorIndexFn func(*Const) (int, int) // returns (index, total) for constructor
	Interp             map[string]interface{}  // sort interpretations for DecodeVal
}

// ArithOp is a function type for multi-bit arithmetic operations.
type ArithOp func(nbits int, x, y []int) []int

// NewEncoder creates a new Encoder with the given inputs, latches, and outputs.
// Each symbol is expanded into multiple bits based on its sort.
// Python: Encoder.__init__(inputs, latches, outputs) — all [Symbol].
func NewEncoder(inputs, latches, outputs []*Const, interp ...map[string]interface{}) *Encoder {
	var sortInterp map[string]interface{}
	if len(interp) > 0 {
		sortInterp = interp[0]
	}
	enc := &Encoder{
		Inputs:   inputs,
		Latches:  latches,
		Outputs:  outputs,
		Encoding: make(map[NodeKey][]string),
		Interp:   sortInterp,
	}

	subInputs := encodeVars(inputs, enc.Encoding, enc.Interp)
	subLatches := encodeVars(latches, enc.Encoding, enc.Interp)
	subOutputs := encodeVars(outputs, enc.Encoding, enc.Interp)
	enc.Sub = NewAiger(subInputs, subLatches, subOutputs)

	return enc
}

// encodeVars expands typed symbols into bit-level names using sort for bit width.
// Python: encode_vars(syms, encoding) — uses get_encoding_bits(sym.sort).
func encodeVars(syms []*Const, encoding map[NodeKey][]string, interp map[string]interface{}) []string {
	var res []string
	for _, sym := range syms {
		n := getEncodingBitsWithInterp(sym.CSort, interp)
		vs := make([]string, n)
		for i := 0; i < n; i++ {
			vs[i] = fmt.Sprintf("%s[%d]", sym.Name, i)
		}
		encoding[Key(sym)] = vs
		res = append(res, vs...)
	}
	return res
}

func getEncodingBitsWithInterp(s Sort, interp map[string]interface{}) int {
	if interp != nil {
		if n, err := GetEncodingBits(s, interp); err == nil {
			return n
		}
	}
	return getEncodingBits(s)
}

// True returns [1] (multi-bit true).
func (e *Encoder) True() []int {
	return []int{e.Sub.True()}
}

// False returns [0] (multi-bit false).
func (e *Encoder) False() []int {
	return []int{e.Sub.False()}
}

// Lit returns the multi-bit literal for a typed symbol.
// Python: Encoder.lit(sym) — sym is a Symbol, looks up self.encoding[sym].
func (e *Encoder) Lit(sym *Const) ([]int, bool) {
	enc, ok := e.Encoding[Key(sym)]
	if !ok {
		return nil, false
	}
	res := make([]int, len(enc))
	for i, s := range enc {
		v, ok := e.Sub.Lit(s)
		if !ok {
			return nil, false
		}
		res[i] = v
	}
	return res, true
}

// MustLit returns the multi-bit literal, panicking if not found.
func (e *Encoder) MustLit(sym *Const) []int {
	res, ok := e.Lit(sym)
	if !ok {
		panic(fmt.Sprintf("no encoding for symbol: %s", sym.Name))
	}
	return res
}

// DefineSym maps a typed symbol to multi-bit values by adding encoding entries.
// Python: Encoder.define(sym, val) — sym is a Symbol.
func (e *Encoder) DefineSym(sym *Const, val []int) {
	key := Key(sym)
	if _, ok := e.Encoding[key]; !ok {
		vs := make([]string, len(val))
		for i := range val {
			vs[i] = fmt.Sprintf("%s[%d]", sym.Name, i)
		}
		e.Encoding[key] = vs
	}
	enc := e.Encoding[key]
	for i, v := range val {
		if i < len(enc) {
			e.Sub.Define(enc[i], v)
		}
	}
}

// AndlMulti returns the bit-wise AND of multi-bit arguments.
func (e *Encoder) AndlMulti(args ...[]int) []int {
	if len(args) == 0 {
		return e.True()
	}
	width := len(args[0])
	res := make([]int, width)
	for i := 0; i < width; i++ {
		bits := make([]int, len(args))
		for j, a := range args {
			if i < len(a) {
				bits[j] = a[i]
			}
		}
		res[i] = e.Sub.Andl(bits...)
	}
	return res
}

// OrlMulti returns the bit-wise OR of multi-bit arguments.
func (e *Encoder) OrlMulti(args ...[]int) []int {
	if len(args) == 0 {
		return e.False()
	}
	width := len(args[0])
	res := make([]int, width)
	for i := 0; i < width; i++ {
		bits := make([]int, len(args))
		for j, a := range args {
			if i < len(a) {
				bits[j] = a[i]
			}
		}
		res[i] = e.Sub.Orl(bits...)
	}
	return res
}

// NotlMulti returns the bit-wise NOT of a multi-bit value.
func (e *Encoder) NotlMulti(arg []int) []int {
	res := make([]int, len(arg))
	for i, x := range arg {
		res[i] = e.Sub.Notl(x)
	}
	return res
}

// ImpliesMulti returns bit-wise implies.
func (e *Encoder) ImpliesMulti(x, y []int) []int {
	res := make([]int, len(x))
	for i := range x {
		res[i] = e.Sub.ImpliesL(x[i], y[i])
	}
	return res
}

// IffMulti returns bit-wise iff.
func (e *Encoder) IffMulti(x, y []int) []int {
	res := make([]int, len(x))
	for i := range x {
		res[i] = e.Sub.Iff(x[i], y[i])
	}
	return res
}

// SetSym sets the next-state values for a multi-bit typed symbol.
// Python: Encoder.set(sym, val) — sym is a Symbol, looks up self.encoding[sym].
func (e *Encoder) SetSym(sym *Const, val []int) {
	enc := e.Encoding[Key(sym)]
	for i, v := range val {
		if i < len(enc) {
			e.Sub.Set(enc[i], v)
		}
	}
}

// String returns the underlying AIGER string.
func (e *Encoder) String() string {
	return e.Sub.String()
}

// BinEnc encodes an integer m as an n-bit binary literal.
// The MSB is first (big-endian).
func (e *Encoder) BinEnc(m, n int) []int {
	res := make([]int, n)
	for i := 0; i < n; i++ {
		if m&(1<<(n-1-i)) != 0 {
			res[i] = e.Sub.True()
		} else {
			res[i] = e.Sub.False()
		}
	}
	return res
}

// BinDec decodes a multi-bit literal to an integer,
// treating True (1) as 1 and anything else as 0.
func (e *Encoder) BinDec(bits []int) int {
	res := 0
	n := len(bits)
	for i, v := range bits {
		if v == e.Sub.True() {
			res += 1 << (n - 1 - i)
		}
	}
	return res
}

// GeBin returns the AIGER literal representing "bits >= n" (big-endian).
func (e *Encoder) GeBin(bits []int, n int) int {
	return e.geBin(bits, big.NewInt(int64(n)))
}

func (e *Encoder) geBin(bits []int, threshold *big.Int) int {
	if threshold.Sign() <= 0 {
		return e.Sub.True()
	}
	if threshold.BitLen() > len(bits) {
		return e.Sub.False()
	}
	res := e.Sub.True()
	for i := int(threshold.TrailingZeroBits()); i < len(bits); i++ {
		bit := bits[len(bits)-1-i]
		if threshold.Bit(i) == 1 {
			res = e.Sub.Andl(bit, res)
		} else {
			res = e.Sub.Orl(bit, res)
		}
	}
	return res
}

// EncodeEquality returns a 1-bit result representing equality of two multi-bit values.
// nvals is the number of valid values in the domain.
func (e *Encoder) EncodeEquality(nvals int, eterms ...[]int) []int {
	return e.encodeEqualityAtMax(big.NewInt(int64(nvals)-1), eterms...)
}

func (e *Encoder) encodeEqualityAtMax(upper *big.Int, eterms ...[]int) []int {
	if len(eterms) < 2 {
		return e.True()
	}
	x, y := eterms[0], eterms[1]
	eqs := e.Sub.Andl(e.IffMulti(x, y)...)

	geBits := make([]int, len(eterms))
	for i, et := range eterms {
		geBits[i] = e.geBin(et, upper)
	}
	alt := e.Sub.Andl(geBits...)
	return []int{e.Sub.Orl(eqs, alt)}
}

// EncodePlusInt performs binary addition of x and y with carry-in cy.
// Returns (result, carry-out).
func (e *Encoder) EncodePlusInt(x, y []int, cy int) ([]int, int) {
	res := make([]int, len(x))
	for i := len(x) - 1; i >= 0; i-- {
		res[i] = e.Sub.Xor(e.Sub.Xor(x[i], y[i]), cy)
		cy = e.Sub.Orl(
			e.Sub.Andl(x[i], y[i]),
			e.Sub.Andl(x[i], cy),
			e.Sub.Andl(y[i], cy),
		)
	}
	return res, cy
}

// EncodePlus adds two multi-bit values.
func (e *Encoder) EncodePlus(x, y []int) []int {
	res, _ := e.EncodePlusInt(x, y, e.Sub.False())
	return res
}

// EncodeMinus subtracts y from x using two's complement.
func (e *Encoder) EncodeMinus(x, y []int) []int {
	ycom := e.NotlMulti(y)
	res, _ := e.EncodePlusInt(x, ycom, e.Sub.True())
	return res
}

// EncodeLt returns a 1-bit result: x < y.
func (e *Encoder) EncodeLt(x, y []int, cy int) []int {
	for i := len(x) - 1; i >= 0; i-- {
		cy = e.Sub.Orl(
			e.Sub.Andl(e.Sub.Notl(x[i]), y[i]),
			e.Sub.Andl(e.Sub.Iff(x[i], y[i]), cy),
		)
	}
	return []int{cy}
}

// EncodeLe returns a 1-bit result: x <= y.
func (e *Encoder) EncodeLe(x, y []int) []int {
	return e.EncodeLt(x, y, e.Sub.True())
}

// EncodeTimes multiplies two multi-bit values using shift-and-add.
func (e *Encoder) EncodeTimes(x, y []int) []int {
	n := len(x)
	res := make([]int, n)
	for i := range res {
		res[i] = e.Sub.False()
	}
	for i := 0; i < n; i++ {
		// shift result left by 1
		shifted := make([]int, n)
		copy(shifted, res[1:])
		shifted[n-1] = e.Sub.False()
		res = shifted
		// conditionally add y
		sum := e.EncodePlus(res, y)
		// ite on bit x[i]
		chosen := make([]int, n)
		for j := 0; j < n; j++ {
			chosen[j] = e.Sub.Ite(x[i], sum[j], res[j])
		}
		res = chosen
	}
	return res
}

// EncodeIte returns a multi-bit if-then-else.
func (e *Encoder) EncodeIte(cond int, thenBits, elseBits []int) []int {
	res := make([]int, len(thenBits))
	for i := range thenBits {
		res[i] = e.Sub.Ite(cond, thenBits[i], elseBits[i])
	}
	return res
}

// GetDefFunc is a callback for resolving undefined symbols during Eval.
type GetDefFunc func(sym *Const) ([]int, error)

// Eval evaluates an Ivy logic expression to AIGER multi-bit literal(s).
// This is the core expression-to-circuit conversion.
//
// Handles: And, Or, Not, Implies, Iff, Eq, Ite, Apply (with constructors,
// numerals, arithmetic ops, and plain symbol lookup).
//
// Python: ivy_mc.py:313-359 Encoder.eval()
func (e *Encoder) Eval(expr Expr, getdef GetDefFunc) ([]int, error) {
	res, err := e.evalRec(expr, getdef)
	if err != nil {
		return nil, err
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("eval produced empty result for: %v", expr)
	}
	return res, nil
}

func (e *Encoder) evalRec(expr Expr, getdef GetDefFunc) ([]int, error) {
	switch t := expr.(type) {
	case *LogicIte:
		cond, err := e.evalRec(t.Cond, getdef)
		if err != nil {
			return nil, err
		}
		thenTerm, err := e.evalRec(t.Then, getdef)
		if err != nil {
			return nil, err
		}
		elseTerm, err := e.evalRec(t.Else, getdef)
		if err != nil {
			return nil, err
		}
		return e.EncodeIte(cond[0], thenTerm, elseTerm), nil

	case *Apply:
		sym, ok := t.Func.(*Const)
		if !ok {
			return nil, fmt.Errorf("eval: non-const application: %v", expr)
		}

		// Constructor: encode as its index in the sort's constructors
		if e.IsConstructor != nil && e.IsConstructor(sym) {
			idx, total := e.ConstructorIndex(sym)
			bits := ceilLog2(total)
			return e.BinEnc(idx, bits), nil
		}

		// Numeral with interpreted sort
		if IsNumeral(sym) && len(t.Terms) == 0 {
			return e.encodeNumeral(sym.Name, SortRange(sym.CSort))
		}

		// Arithmetic operation on interpreted sort
		if opFn, ok := e.Ops[sym.Name]; ok {
			args := make([][]int, len(t.Terms))
			for i, arg := range t.Terms {
				v, err := e.evalRec(arg, getdef)
				if err != nil {
					return nil, err
				}
				args[i] = v
			}
			if len(args) >= 2 {
				nbits := len(args[0])
				return opFn(nbits, args[0], args[1]), nil
			}
			return nil, fmt.Errorf("eval: op %s requires at least 2 args", sym.Name)
		}

		// Plain symbol lookup (nullary)
		if len(t.Terms) == 0 {
			if lit, ok := e.Lit(sym); ok {
				return lit, nil
			}
			if getdef != nil {
				return getdef(sym)
			}
			return nil, fmt.Errorf("eval: no definition for %s in aiger output", sym.Name)
		}
		return nil, fmt.Errorf("eval: non-nullary application: %v", expr)

	case *Const:
		if e.IsConstructor != nil && e.IsConstructor(t) {
			idx, total := e.ConstructorIndex(t)
			bits := ceilLog2(total)
			return e.BinEnc(idx, bits), nil
		}
		if IsNumeral(t) {
			return e.encodeNumeral(t.Name, t.CSort)
		}
		// Plain symbol
		if lit, ok := e.Lit(t); ok {
			return lit, nil
		}
		if getdef != nil {
			return getdef(t)
		}
		return nil, fmt.Errorf("eval: no definition for %s", t.Name)

	case *LogicAnd:
		args := make([][]int, len(t.Terms))
		for i, term := range t.Terms {
			v, err := e.evalRec(term, getdef)
			if err != nil {
				return nil, err
			}
			args[i] = v
		}
		return e.AndlMulti(args...), nil

	case *LogicOr:
		args := make([][]int, len(t.Terms))
		for i, term := range t.Terms {
			v, err := e.evalRec(term, getdef)
			if err != nil {
				return nil, err
			}
			args[i] = v
		}
		return e.OrlMulti(args...), nil

	case *LogicNot:
		v, err := e.evalRec(t.Body, getdef)
		if err != nil {
			return nil, err
		}
		return e.NotlMulti(v), nil

	case *LogicImplies:
		lhs, err := e.evalRec(t.T1, getdef)
		if err != nil {
			return nil, err
		}
		rhs, err := e.evalRec(t.T2, getdef)
		if err != nil {
			return nil, err
		}
		return e.ImpliesMulti(lhs, rhs), nil

	case *LogicIff:
		lhs, err := e.evalRec(t.T1, getdef)
		if err != nil {
			return nil, err
		}
		rhs, err := e.evalRec(t.T2, getdef)
		if err != nil {
			return nil, err
		}
		return e.IffMulti(lhs, rhs), nil

	case *Eq:
		lhs, err := e.evalRec(t.T1, getdef)
		if err != nil {
			return nil, err
		}
		rhs, err := e.evalRec(t.T2, getdef)
		if err != nil {
			return nil, err
		}
		switch domain := GetSortTheory(t.T1.NodeSort(), e.Interp).(type) {
		case *LogicEnumeratedSort:
			return e.EncodeEquality(len(domain.Extension), lhs, rhs), nil
		case *RangeSort:
			upper, err := mcRangeUpper(domain)
			if err != nil {
				return nil, err
			}
			return e.encodeEqualityAtMax(upper, lhs, rhs), nil
		default:
			// Python encode_equality: n = 2**len(eterms[0]) for every sort that
			// is neither enumerated nor a range (Booleans and bit-vectors), and
			// the gebin(e, n-1) saturation gates are emitted for those too.
			// They are logically redundant there, but they are part of the
			// AIGER text, so they must be emitted to match Python gate for gate.
			upper := new(big.Int).Lsh(big.NewInt(1), uint(len(lhs)))
			upper.Sub(upper, big.NewInt(1))
			return e.encodeEqualityAtMax(upper, lhs, rhs), nil
		}

	default:
		return nil, fmt.Errorf("eval: unimplemented op in aiger output: %T", expr)
	}
}

// DefList processes a list of definitions, evaluating each and defining the symbol.
// Python: ivy_mc.py:361-371
func (e *Encoder) DefList(defs []Expr) error {
	dmap := make(map[NodeKey]Expr)
	for _, df := range defs {
		switch d := df.(type) {
		case *LogicDefinition:
			if c, ok := d.Defines().(*Const); ok {
				dmap[Key(c)] = d.Rhs
			}
		case *Eq:
			if c, ok := d.T1.(*Const); ok {
				dmap[Key(c)] = d.T2
			} else if app, ok := d.T1.(*Apply); ok {
				if c, ok := app.Func.(*Const); ok {
					dmap[Key(c)] = d.T2
				}
			}
		}
	}

	var getdef GetDefFunc
	getdef = func(sym *Const) ([]int, error) {
		body, ok := dmap[Key(sym)]
		if !ok {
			return nil, fmt.Errorf("no definition for %s", sym.Name)
		}
		val, err := e.Eval(body, getdef)
		if err != nil {
			return nil, err
		}
		e.DefineSym(sym, val)
		return val, nil
	}

	for _, df := range defs {
		var sym *Const
		var rhs Expr
		switch d := df.(type) {
		case *LogicDefinition:
			if c, ok := d.Defines().(*Const); ok {
				sym = c
				rhs = d.Rhs
			}
		case *Eq:
			if c, ok := d.T1.(*Const); ok {
				sym = c
				rhs = d.T2
			} else if app, ok := d.T1.(*Apply); ok {
				if c, ok := app.Func.(*Const); ok {
					sym = c
					rhs = d.T2
				}
			}
		}
		if sym != nil && rhs != nil {
			val, err := e.Eval(rhs, getdef)
			if err != nil {
				return err
			}
			e.DefineSym(sym, val)
		}
	}
	return nil
}

// --- Encoder fields for constructor/sort integration ---

// IsConstructor checks if a symbol is a constructor. Set by caller.
var _ = (*Encoder)(nil) // ensure Encoder is used

// ConstructorIndex returns the index and total count for a constructor symbol.
func (e *Encoder) ConstructorIndex(sym *Const) (int, int) {
	if e.ConstructorIndexFn != nil {
		return e.ConstructorIndexFn(sym)
	}
	return 0, 1
}

// ceilLog2 returns ceil(log2(n)), minimum 1.
func ceilLog2(n int) int {
	return max(1, MCCeilLog2(n))
}

// getEncodingBits returns the number of bits needed to encode a sort's values.
func getEncodingBits(s Sort) int {
	if es, ok := s.(*LogicEnumeratedSort); ok {
		return ceilLog2(len(es.Extension))
	}
	// Default: 1 bit for boolean, more for numeric types
	return 1
}

var mcDecimalLiteral = regexp.MustCompile(`^[+-]?[0-9]+(_[0-9]+)*$`)

func mcDecimalInt(name string) (*big.Int, bool) {
	digits := name
	if strings.Contains(name, "_") && mcDecimalLiteral.MatchString(name) {
		digits = strings.ReplaceAll(name, "_", "")
	}
	return new(big.Int).SetString(digits, 10)
}

func (e *Encoder) encodeNumeral(name string, s Sort) ([]int, error) {
	width, err := GetEncodingBits(s, e.Interp)
	if err != nil {
		return nil, err
	}
	if small, err := strconv.Atoi(name); err == nil && (small >= 0 || width <= strconv.IntSize) {
		return e.BinEnc(small, width), nil
	}
	// Python's AIG encoder uses int(name), then takes the low width bits.
	wide, ok := mcDecimalInt(name)
	if !ok {
		return nil, fmt.Errorf("invalid decimal numeral %q in AIG encoding", name)
	}
	bits := make([]int, width)
	for i := range bits {
		bits[width-1-i] = int(wide.Bit(i))
	}
	return bits, nil
}

// bitsToBoolExprs converts a string of '0'/'1' chars into a slice of
// lg.Expr where '1' → &lg.And{} (true) and '0' → &lg.Or{} (false).
// Python: [il.And() if b == '1' else il.Or() for b in abits]
func bitsToBoolExprs(s string) []Expr {
	bits := make([]Expr, len(s))
	for i, b := range s {
		if b == '1' {
			bits[i] = &LogicAnd{Terms: nil}
		} else {
			bits[i] = &LogicOr{Terms: nil}
		}
	}
	return bits
}

// binDecBool converts boolean expression bits to an integer.
// Each bit is &lg.And{} (true=1) or &lg.Or{} (false=0), MSB first.
// Python: Encoder.bindec(bits) in ivy_mc.py.
func binDecBool(bits []Expr) int {
	res := 0
	n := len(bits)
	for i, bit := range bits {
		if isTrueNode(bit) {
			res += 1 << (n - 1 - i)
		}
	}
	return res
}

func decodeWideBits(bits []Expr) *big.Int {
	num := new(big.Int)
	for i, bit := range bits {
		if isTrueNode(bit) {
			num.SetBit(num, len(bits)-1-i, 1)
		}
	}
	return num
}

// DecodeVal converts multi-bit simulation values to an Ivy expression
// based on the sort's theory.
// Python: ivy_mc.py:490-508 Encoder.decode_val(bits, v)
func (e *Encoder) DecodeVal(bits []Expr, v *Const) Expr {
	interp := GetSortTheory(v.CSort, e.Interp)
	switch s := interp.(type) {
	case *LogicEnumeratedSort:
		num := binDecBool(bits)
		vals := s.Extension
		if num >= len(vals) {
			num = len(vals) - 1
		}
		return NewConst(vals[num], v.CSort)
	case *RangeSort:
		if upper, err := strconv.Atoi(s.UbString()); err == nil && len(bits) < strconv.IntSize {
			return NewConst(strconv.Itoa(min(binDecBool(bits), upper)), v.CSort)
		}
		upper, err := mcRangeUpper(s)
		if err != nil {
			panic(err)
		}
		num := decodeWideBits(bits)
		if num.Cmp(upper) > 0 {
			num = upper
		}
		return NewConst(num.String(), v.CSort)
	case *Theory:
		if s.Kind == BitVectorKind {
			if len(bits) < strconv.IntSize {
				return NewConst(strconv.Itoa(binDecBool(bits)), v.CSort)
			}
			return NewConst(decodeWideBits(bits).String(), v.CSort)
		}
	}
	if IsBooleanSort(v.CSort) {
		return bits[0]
	}
	panic(fmt.Sprintf("variable has unexpected sort: %s %v", v.Name, v.CSort))
}

// GetSym reads the current simulation value for a typed symbol.
// Returns nil if the symbol is not encoded in the circuit.
// Python: ivy_mc.py:520-524 Encoder.get_sym(v)
func (e *Encoder) GetSym(v *Const) Expr {
	enc, ok := e.Encoding[Key(v)]
	if !ok || len(enc) == 0 {
		return nil
	}
	abits := e.Sub.SymVals(enc)
	bits := bitsToBoolExprs(abits)
	return e.DecodeVal(bits, v)
}

// GetNextSym reads the next-state simulation value for a typed symbol.
// Returns nil if the symbol is not encoded in the circuit.
// Python: ivy_mc.py:526-530 Encoder.get_next_sym(v)
func (e *Encoder) GetNextSym(v *Const) Expr {
	enc, ok := e.Encoding[Key(v)]
	if !ok || len(enc) == 0 {
		return nil
	}
	abits := e.Sub.SymNextVals(enc)
	bits := bitsToBoolExprs(abits)
	return e.DecodeVal(bits, v)
}

// GetEncoderState returns a map from typed latch symbol to its decoded
// Ivy value, given a post-state string.
// Python: ivy_mc.py:511-518 Encoder.get_state(post)
func (e *Encoder) GetEncoderState(post string) map[NodeKey]Expr {
	subres := e.Sub.GetState(post)
	res := make(map[NodeKey]Expr)
	for _, v := range e.Latches {
		enc := e.Encoding[Key(v)]
		bits := make([]Expr, len(enc))
		for i, s := range enc {
			b := subres[s]
			if b == '1' {
				bits[i] = &LogicAnd{Terms: nil}
			} else if b == '0' {
				bits[i] = &LogicOr{Terms: nil}
			} else {
				bits[i] = nil
			}
		}
		val := e.DecodeVal(bits, v)
		res[Key(v)] = val
	}
	return res
}
