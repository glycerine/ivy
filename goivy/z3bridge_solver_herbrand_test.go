package goivy

import (
	"testing"

	"github.com/glycerine/ivy/goivy/smt"
)

func TestHerbrandNumericValuesRoundTrip(t *testing.T) {
	for _, tc := range []struct{ native, value string }{
		{"int", "-7"},
		{"bv[8]", "255"},
		{"bv[128]", "340282366920938463463374607431768211455"},
	} {
		t.Run(tc.native, func(t *testing.T) {
			sort := &UninterpretedSort{Name: "t"}
			sig := NewSig()
			sig.Sorts.Set("t", sort)
			sig.Interp.Set("t", tc.native)
			s := NewSolverFromSig(sig, nil)
			defer s.Close()
			x := NewConst("x", sort)
			want := NewConst(tc.value, sort)
			m, err := s.GetModelClauses(NewClauses([]Expr{&Eq{T1: x, T2: want}}, nil, nil))
			if err != nil || m == nil {
				t.Fatalf("get model: %v, %v", m, err)
			}
			h := NewHerbrandModel(s, m.Solver, m.Model, []*Const{x})
			for _, got := range []Expr{h.EvalConstant(x), h.EvalToConstant(x)} {
				ok, err := s.tr.Implies(True, &Eq{T1: got, T2: want})
				if err != nil || !ok {
					t.Errorf("extracted %v for %s: implied = %v, error = %v", got, tc.value, ok, err)
				}
			}
			if universe := h.SortUniverse(sort); len(universe) != 1 || universe[0].Name != tc.value {
				t.Errorf("universe = %v, want [%s]", universe, tc.value)
			}
			if vals := s.CollectModelValuesZ3(sort, m.Model, x); vals[tc.value] == nil {
				t.Errorf("collected %v, want %s", vals, tc.value)
			}
		})
	}
}

func TestHerbrandCheckSkipsWrongSortAssignments(t *testing.T) {
	sortA := &UninterpretedSort{Name: "A"}
	sortB := &UninterpretedSort{Name: "B"}
	sig := NewSig()
	sig.Sorts.Set("A", sortA)
	sig.Sorts.Set("B", sortB)
	slv := NewSolverFromSig(sig, nil)
	x, _ := NewVariable("X", sortA)
	p := NewConst("p", LogicRelationSort([]Sort{sortA}))
	zWrong, err := slv.Translator().Translate(NewConst("b0", sortB))
	if err != nil {
		t.Fatalf("translate wrong-sort constant: %v", err)
	}

	h := &HerbrandModel{
		constants: map[string][]smt.Z3Expr{
			"A": []smt.Z3Expr{zWrong},
		},
		tr: slv.Translator(),
	}
	lit := NewLiteral(1, MustApply(p, x))

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("HerbrandModel.Check panicked on wrong-sort assignment: %v", r)
		}
	}()
	_, rows := h.Check(lit)
	if len(rows) != 0 {
		t.Fatalf("rows = %v, want no rows for skipped wrong-sort assignment", rows)
	}
}

func TestHerbrandCheckSkipsForeignContextAssignments(t *testing.T) {
	sortA := &UninterpretedSort{Name: "A"}
	sig := NewSig()
	sig.Sorts.Set("A", sortA)
	slv := NewSolverFromSig(sig, nil)
	x, _ := NewVariable("X", sortA)
	p := NewConst("p", LogicRelationSort([]Sort{sortA}))

	foreignSortA := &UninterpretedSort{Name: "A"}
	foreignSig := NewSig()
	foreignSig.Sorts.Set("A", foreignSortA)
	foreignSlv := NewSolverFromSig(foreignSig, nil)
	zForeign, err := foreignSlv.Translator().Translate(NewConst("a0", foreignSortA))
	if err != nil {
		t.Fatalf("translate foreign-context constant: %v", err)
	}

	h := &HerbrandModel{
		constants: map[string][]smt.Z3Expr{
			"A": []smt.Z3Expr{zForeign},
		},
		tr: slv.Translator(),
	}
	lit := NewLiteral(1, MustApply(p, x))

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("HerbrandModel.Check panicked on foreign-context assignment: %v", r)
		}
	}()
	_, rows := h.Check(lit)
	if len(rows) != 0 {
		t.Fatalf("rows = %v, want no rows for skipped foreign-context assignment", rows)
	}
}
