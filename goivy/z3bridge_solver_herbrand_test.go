package goivy

import (
	"strings"
	"testing"

	"github.com/glycerine/ivy/goivy/smt"
)

func TestModelDiagramTerminatesOnInconsistentAbstractSort(t *testing.T) {
	node := &UninterpretedSort{Name: "node"}
	sig := NewSig()
	sig.Sorts.Set(node.Name, node)
	s := NewSolverFromSig(sig, nil)
	defer s.Close()
	equal := &Eq{T1: NewConst("a", node), T2: NewConst("b", node)}
	different := FormulaToClauses(&LogicNot{Body: equal}, nil)
	contradiction := AndClausesTyped(different, FormulaToClauses(equal, nil))
	got, err := s.ClausesModelToDiagram(contradiction, nil, nil)
	if err != nil || got != nil {
		t.Fatalf("diagram of a=b and a~=b = %v, error=%v", got, err)
	}
	model, err := s.modelIfNone(different, nil, nil)
	if err != nil || model == nil || len(model.SortUniverse(node)) != 2 {
		t.Fatalf("expected two distinct nodes, model=%v, error=%v", model, err)
	}
}

func TestModelDiagramEntailsBooleanValues(t *testing.T) {
	s := NewSolver(nil, nil)
	defer s.Close()
	p := BoolConst("p")
	r := NewConst("r", LogicRelationSort([]Sort{Boolean}))
	for _, f := range []Expr{p, &LogicNot{Body: p}, &LogicAnd{Terms: []Expr{
		MustApply(r, True), &LogicNot{Body: MustApply(r, False)},
	}}} {
		diagram, err := s.ClausesModelToDiagramFull(FormulaToClauses(f, nil), nil, nil, nil, nil, false, true, true)
		if err != nil || diagram == nil {
			t.Fatalf("diagram for %v: %v, %v", f, diagram, err)
		}
		implies, err := s.Implies(diagram.ToFormula(), f)
		if err != nil || !implies {
			t.Errorf("diagram %v does not imply %v: %v", diagram, f, err)
		}
	}
}

func TestModelExtractionReportsTranslationErrors(t *testing.T) {
	sig := NewSig()
	sort := &UninterpretedSort{Name: "t"}
	sig.Interp.Set("t", "int")
	s := NewSolverFromSig(sig, nil)
	defer s.Close()
	bad := FormulaToClauses(&Eq{T1: NewConst("0xfz", sort), T2: NewConst("0", sort)}, nil)
	for _, tc := range []struct {
		name string
		get  func() (*Clauses, error)
	}{
		{"model facts", func() (*Clauses, error) { return s.ClausesModelToClauses(bad, nil) }},
		{"diagram", func() (*Clauses, error) { return s.ClausesModelToDiagram(bad, nil, nil) }},
		{"implied diagram clauses", func() (*Clauses, error) {
			return s.ClausesModelToDiagramFull(TrueClauses(nil), nil, bad, nil, nil, false, true, false)
		}},
		{"negative model fact", func() (*Clauses, error) {
			return s.FilterRedundantFacts(FormulaToClauses(&LogicNot{Body: bad.ToFormula()}, nil), TrueClauses(nil))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.get()
			if got != nil || err == nil || !strings.Contains(err.Error(), "cannot parse numeral") {
				t.Fatalf("model clauses = %v, error = %v", got, err)
			}
		})
	}
	if got, err := s.ClausesModelToClauses(FalseClauses(nil), nil); got != nil || err != nil {
		t.Fatalf("unsatisfiable constraints: model clauses = %v, error = %v", got, err)
	}
	mod := NewWithSig(sig)
	tc := NewTacticsContext(nil, mod)
	push := &PushDiagram{TC: tc}
	applied, err := push.Apply(GoalAtArgNode(bad.ToFormula(), NewState(mod, TrueClauses(nil))))
	if applied || err == nil || !strings.Contains(err.Error(), "cannot parse numeral") || tc.TopGoal() != nil {
		t.Fatalf("push invalid diagram: applied = %v, error = %v, top goal = %v", applied, err, tc.TopGoal())
	}
}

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
