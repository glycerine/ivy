package goivy

import (
	"fmt"
	"math/big"
	"math/bits"
	"strconv"
	"strings"
)

// CeilLog2 returns the ceiling of log2(n), i.e., the minimum number
// of bits needed to represent n distinct values.
// CeilLog2(0) = 0, CeilLog2(1) = 0, CeilLog2(2) = 1, CeilLog2(3) = 2, etc.
func MCCeilLog2(n int) int {
	if n <= 1 {
		return 0
	}
	return bits.Len(uint(n - 1))
}

// A range stores the unsigned value itself, including when its bound exceeds int.
func mcRangeWidth(s *RangeSort) (int, error) {
	if upper, err := strconv.Atoi(s.UbString()); err == nil && upper >= 0 {
		return bits.Len(uint(upper)), nil
	}
	upper, err := mcRangeUpper(s)
	if err != nil {
		return 0, err
	}
	return upper.BitLen(), nil
}

func mcRangeUpper(s *RangeSort) (*big.Int, error) {
	upper, ok := mcDecimalInt(s.UbString())
	if !ok || upper.Sign() < 0 {
		return nil, fmt.Errorf("invalid range sort upper bound: %s", s.UbString())
	}
	return upper, nil
}

// GetEncodingBits returns the number of bits needed to binary-encode values
// of the given sort, using the provided interpretation map.
func GetEncodingBits(sort Sort, interp map[string]interface{}) (int, error) {
	th := GetSortTheory(sort, interp)
	switch t := th.(type) {
	case *LogicEnumeratedSort:
		return MCCeilLog2(len(t.Extension)), nil
	case *RangeSort:
		return mcRangeWidth(t)
	case *BooleanSort:
		return 1, nil
	case *Theory:
		if t.Kind == BitVectorKind {
			return t.Bits(), nil
		}
		return 0, fmt.Errorf("model checking cannot handle theory %s", t.Name)
	default:
		msg := fmt.Sprintf("model checking cannot handle sort %s", sort)
		return 0, fmt.Errorf("%s", msg)
	}
}

// GetEncodingBitsSimple returns the number of bits for a sort using
// simplified lookup, working with concrete sort types only.
func GetEncodingBitsSimple(sort Sort) (int, error) {
	switch t := sort.(type) {
	case *LogicEnumeratedSort:
		return MCCeilLog2(len(t.Extension)), nil
	case *RangeSort:
		return mcRangeWidth(t)
	case *BooleanSort:
		return 1, nil
	default:
		return 0, fmt.Errorf("model checking cannot handle sort %s", sort)
	}
}

// IsFiniteSort returns true if the sort is finite (enumerated, range,
// bit-vector, or boolean).
func IsFiniteSort(sort Sort) bool {
	if _, ok := sort.(*LogicFunctionSort); ok {
		return false
	}
	switch sort.(type) {
	case *LogicEnumeratedSort:
		return true
	case *RangeSort:
		return true
	case *BooleanSort:
		return true
	}
	return false
}

// IsFiniteSortWithInterp checks whether a sort is finite, considering
// theory interpretation.
func IsFiniteSortWithInterp(sort Sort, interp map[string]interface{}) bool {
	if sort == nil {
		return false
	}
	if _, ok := sort.(*LogicFunctionSort); ok {
		return false
	}
	switch sort.(type) {
	case *LogicEnumeratedSort:
		return true
	case *RangeSort:
		return true
	case *BooleanSort:
		return true
	}
	th := GetSortTheory(sort, interp)
	switch th.(type) {
	case *LogicEnumeratedSort:
		return true
	case *RangeSort:
		return true
	case *BooleanSort:
		return true
	}
	if t, ok := th.(*Theory); ok {
		return t.Kind == BitVectorKind
	}
	return false
}

// sortValuesAsExprs mirrors Python sort_values at ivy_mc.py:541-553. For any
// finite sort it returns the canonical list of ground-level Expr values with
// the caller's sort attached (NOT the interpretation sort — Python passes the
// original sort as the second arg to il.Symbol).
//
// Cases (matching Python branches):
//   - enumerated:  one Const per Extension element
//   - range:       one Const per integer in [lb .. ub]
//   - bitvector:   one Const per integer in [0 .. 2^bits-1] (cowardly
//     refusing > 8 bits, matching Python ivy_mc.py:548-549)
//   - boolean:     [Or(), And()] — empty-Terms Or = false, And = true
//     (Python ivy_mc.py:551-552). Returned as Expr so Qelim
//     can substitute them uniformly with Const symbols.
//
// Returns nil for non-finite sorts; callers should gate via
// IsFiniteSortWithInterp before calling.
func sortValuesAsExprs(sort Sort, interp map[string]interface{}) []Expr {
	th := GetSortTheory(sort, interp)
	switch t := th.(type) {
	case *LogicEnumeratedSort:
		out := make([]Expr, len(t.Extension))
		for i, s := range t.Extension {
			out[i] = NewConst(s, sort)
		}
		return out
	case *RangeSort:
		lb, err := strconv.Atoi(t.LbString())
		if err != nil {
			return nil
		}
		ub, err := strconv.Atoi(t.UbString())
		if err != nil {
			return nil
		}
		out := make([]Expr, 0, ub-lb+1)
		for n := lb; n <= ub; n++ {
			out = append(out, NewConst(strconv.Itoa(n), sort))
		}
		return out
	case *BooleanSort:
		// Python: [il.Or(), il.And()] — empty disjunction (false) and
		// empty conjunction (true). Both at Boolean sort.
		return []Expr{&LogicOr{}, &LogicAnd{}}
	case *Theory:
		if t.Kind == BitVectorKind {
			bits := t.Bits()
			if bits > 8 {
				panic(fmt.Sprintf("Cowardly refusing to enumerate the type bv[%d]", bits))
			}
			n := 1 << bits
			out := make([]Expr, n)
			for i := 0; i < n; i++ {
				out[i] = NewConst(strconv.Itoa(i), sort)
			}
			return out
		}
	}
	return nil
}

// SortValues returns a list of string values for a finite sort.
// For enumerated sorts, the extension. For range sorts, the values from lb to ub.
// For boolean sorts, ["false", "true"].
func SortValues(sort Sort) ([]string, error) {
	switch t := sort.(type) {
	case *LogicEnumeratedSort:
		return t.Extension, nil
	case *RangeSort:
		lb, err := strconv.Atoi(t.LbString())
		if err != nil {
			return nil, fmt.Errorf("invalid range sort lower bound: %s", t.LbString())
		}
		ub, err := strconv.Atoi(t.UbString())
		if err != nil {
			return nil, fmt.Errorf("invalid range sort upper bound: %s", t.UbString())
		}
		vals := make([]string, 0, ub-lb+1)
		for n := lb; n <= ub; n++ {
			vals = append(vals, strconv.Itoa(n))
		}
		return vals, nil
	case *BooleanSort:
		return []string{"false", "true"}, nil
	default:
		return nil, fmt.Errorf("cannot enumerate values of sort %s", sort)
	}
}

// TermOrd compares two string-represented terms for ordering.
// Returns -1, 0, or 1.
func TermOrd(x, y string) int {
	if x < y {
		return -1
	}
	if x > y {
		return 1
	}
	return 0
}

// Normalize normalizes an expression string by ordering equality operands.
// If the expression is of the form "X = Y" and X > Y, swap them.
// If X = X, return "true".
func Normalize(expr string) string {
	if idx := strings.Index(expr, " = "); idx >= 0 {
		lhs := expr[:idx]
		rhs := expr[idx+3:]
		if lhs == rhs {
			return "true"
		}
		if TermOrd(lhs, rhs) > 0 {
			return rhs + " = " + lhs
		}
	}
	return expr
}

// GetTruth extracts a truth value from a digit string.
// '0' -> false, '1' -> true, 'x' -> unknown (empty string).
func GetTruth(digits string, idx int) (string, error) {
	if idx >= len(digits) {
		return "", fmt.Errorf("index %d out of range for digit string of length %d", idx, len(digits))
	}
	d := digits[idx]
	switch d {
	case '0':
		return "false", nil
	case '1':
		return "true", nil
	case 'x':
		return "", nil
	default:
		return "", fmt.Errorf("bad witness digit: %c", d)
	}
}
