package goivy_test

import (
	"strings"
	"testing"

	goivy "github.com/glycerine/ivy/goivy"
)

func TestTacticChoiceIncludesCompiledExport(t *testing.T) {
	for _, value := range []string{"false", "true"} {
		t.Run(value, func(t *testing.T) {
			src := "#lang ivy1.7\nvar p:bool\nafter init { p := true }\nexport action step = { p := " + value + " }\ninvariant p\n"
			mod, err := goivy.IvyFromString(src)
			if err != nil {
				t.Fatal(err)
			}
			bad := &goivy.LogicNot{Body: mod.LabeledConjs[0].Formula.(goivy.Expr)}
			ag := goivy.NewAnalysisGraph(mod)
			initial := ag.AddInitialState(mod.InitCond, nil)
			post, err := ag.Execute(false, goivy.GetBigAction(ag), initial, nil, "")
			if err != nil {
				t.Fatal(err)
			}
			bound := 1
			if reachable := ag.BMC(post, bad, nil, &bound) != nil; reachable != (value == "false") {
				t.Errorf("after exported step assigns %s, reachability of ~p = %t", value, reachable)
			}

			ag.Actions.Delkey("ext:step")
			tactic := &goivy.UPDR{TC: goivy.NewTacticsContext(ag, mod)}
			proved, err := tactic.Apply(&goivy.ProofGoal{Formula: bad, Node: initial})
			if proved || err == nil || !strings.Contains(err.Error(), "unknown exported action: ext:step") {
				t.Errorf("missing export body: proved=%t, error=%v", proved, err)
			}
		})
	}
}

func TestTacticChoiceWithoutExplicitExports(t *testing.T) {
	for _, tc := range []struct {
		name          string
		src           string
		wantSuccessor bool
	}{
		{"private action", "#lang ivy1.7\nvar p:bool\naction hidden = { p := false }\n", false},
		{"implicit public action", "#lang ivy1.6\nrelation p\naction step = { p := false }\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mod, err := goivy.IvyFromString(tc.src)
			if err != nil {
				t.Fatal(err)
			}
			ag := goivy.NewAnalysisGraph(mod)
			action := goivy.GetBigAction(ag)
			post := goivy.NewTacticsContext(ag, mod).ForwardImage(goivy.TrueClauses(nil), action)
			solver := goivy.NewSolver(mod, nil)
			defer solver.Close()
			sat, err := solver.ClausesSat(post)
			if err != nil || sat != tc.wantSuccessor {
				t.Errorf("successor reachable=%t, error=%v, want %t", sat, err, tc.wantSuccessor)
			}
		})
	}
}

func TestTacticChoiceAllowsDifferentArgumentsOnSuccessiveCalls(t *testing.T) {
	src := "#lang ivy1.7\ntype node = {a,b}\nrelation seen(X:node)\nafter init { seen(X) := false }\nexport action touch(n:node) = { seen(n) := true }\ninvariant ~(seen(a) & seen(b))\n"
	mod, err := goivy.IvyFromString(src)
	if err != nil {
		t.Fatal(err)
	}
	ag := goivy.NewAnalysisGraph(mod)
	initial := ag.AddInitialState(mod.InitCond, nil)
	tc := goivy.NewTacticsContext(ag, mod)
	bad := goivy.NegateClauses(tc.GetSafetyProperty())
	step := goivy.GetBigAction(ag)
	post := initial.Clauses
	solver := goivy.NewSolver(mod, nil)
	defer solver.Close()
	for depth := 1; depth <= 2; depth++ {
		post = tc.ForwardImage(post, step)
		sat, err := solver.ClausesSat(goivy.AndClausesTyped(post, bad))
		if err != nil || sat != (depth == 2) {
			t.Errorf("after %d calls both nodes seen=%t, error=%v", depth, sat, err)
		}
	}
	tactic := &goivy.UPDR{TC: tc, MaxFrames: 5, MaxGoalSteps: 25}
	proved, err := tactic.Apply(goivy.GoalAtArgNode(bad.ToFormula(), initial))
	if proved || err == nil || !strings.Contains(err.Error(), "counterexample") {
		t.Fatalf("expected a counterexample through touch(a) and touch(b), got proved=%t, error=%v", proved, err)
	}
}

func TestUPDRProvesPreservedBoolean(t *testing.T) {
	src := "#lang ivy1.7\nvar p:bool\nafter init { p := true }\nexport action step = { p := true }\ninvariant p\n"
	mod, err := goivy.IvyFromString(src)
	if err != nil {
		t.Fatal(err)
	}
	ag := goivy.NewAnalysisGraph(mod)
	initial := ag.AddInitialState(mod.InitCond, nil)
	bad := &goivy.LogicNot{Body: mod.LabeledConjs[0].Formula.(goivy.Expr)}
	tactic := &goivy.UPDR{TC: goivy.NewTacticsContext(ag, mod), MaxFrames: 4, MaxGoalSteps: 12}
	if proved, err := tactic.Apply(&goivy.ProofGoal{Formula: bad, Node: initial}); !proved || err != nil {
		t.Fatalf("proved=%t, error=%v", proved, err)
	}
}

func TestUPDRDischargesImpossibleEnumerationGoal(t *testing.T) {
	src := "#lang ivy1.7\ntype node = {a,b}\nrelation seen(X:node)\nafter init { seen(X) := true }\nexport action idle = {}\ninvariant seen(a)\n"
	mod, err := goivy.IvyFromString(src)
	if err != nil {
		t.Fatal(err)
	}
	ag := goivy.NewAnalysisGraph(mod)
	initial := ag.AddInitialState(mod.InitCond, nil)
	tc := goivy.NewTacticsContext(ag, mod)
	bad := goivy.NegateClauses(tc.GetSafetyProperty()).ToFormula()
	goal := goivy.GoalAtArgNode(bad, initial)
	if !tc.RefutedGoal(goal) {
		t.Error("~seen(a) remains an open goal even though the initializer sets every entry")
	}
	pdr := goivy.UPDR{TC: tc, MaxFrames: 4, MaxGoalSteps: 10}
	if proved, err := pdr.Apply(goal); !proved || err != nil || tc.Goals.Len() != 0 {
		t.Fatalf("proved=%t, error=%v, unresolved proof goals=%d", proved, err, tc.Goals.Len())
	}
}

func TestUPDRChecksIndexedAssignments(t *testing.T) {
	for _, value := range []string{"flag(n)", "false"} {
		t.Run(value, func(t *testing.T) {
			src := "#lang ivy1.7\ntype node\nrelation flag(X:node)\nafter init { flag(X) := true }\nexport action step(n:node) = { flag(n) := " + value + " }\ninvariant flag(X)\n"
			mod, err := goivy.IvyFromString(src)
			if err != nil {
				t.Fatal(err)
			}
			ag := goivy.NewAnalysisGraph(mod)
			initial := ag.AddInitialState(mod.InitCond, nil)
			tc := goivy.NewTacticsContext(ag, mod)
			bad := goivy.NegateClauses(tc.GetSafetyProperty()).ToFormula()
			tactic := &goivy.UPDR{TC: tc, MaxFrames: 5, MaxGoalSteps: 20}
			proved, err := tactic.Apply(goivy.GoalAtArgNode(bad, initial))
			if value == "false" {
				if proved || err == nil || !strings.Contains(err.Error(), "counterexample") {
					t.Fatalf("expected a counterexample, got proved=%t, error=%v", proved, err)
				}
			} else if !proved || err != nil {
				t.Fatalf("expected a proof, got proved=%t, error=%v", proved, err)
			}
		})
	}
}

func TestUPDRDetectsViolationBeforeFirstExport(t *testing.T) {
	src := "#lang ivy1.7\nvar p:bool\nafter init { p := false }\nexport action repair = { p := true }\ninvariant p\n"
	mod, err := goivy.IvyFromString(src)
	if err != nil {
		t.Fatal(err)
	}
	ag := goivy.NewAnalysisGraph(mod)
	initial := ag.AddInitialState(mod.InitCond, nil)
	bad := &goivy.LogicNot{Body: mod.LabeledConjs[0].Formula.(goivy.Expr)}
	tactic := &goivy.UPDR{TC: goivy.NewTacticsContext(ag, mod), MaxFrames: 4, MaxGoalSteps: 12}
	proved, err := tactic.Apply(&goivy.ProofGoal{Formula: bad, Node: initial})
	if proved || err == nil || !strings.Contains(err.Error(), "initial state") || len(ag.States) != 1 {
		t.Fatalf("expected a depth-zero counterexample, got proved=%t, error=%v, frames=%d", proved, err, len(ag.States))
	}
}

func TestUPDRChecksAllActionsAfterGraphExploration(t *testing.T) {
	src := "#lang ivy1.7\nvar p:bool\nafter init { assume p }\nexport action idle = {}\nexport action clear = { p := false }\ninvariant p\n"
	mod, err := goivy.IvyFromString(src)
	if err != nil {
		t.Fatal(err)
	}
	ag := goivy.NewAnalysisGraph(mod)
	initial := ag.AddInitialState(mod.InitCond, nil)
	idle, err := ag.ExecuteAction(false, "ext:idle", initial, nil)
	if err != nil {
		t.Fatal(err)
	}
	bad := &goivy.LogicNot{Body: mod.LabeledConjs[0].Formula.(goivy.Expr)}
	tactic := &goivy.UPDR{TC: goivy.NewTacticsContext(ag, mod), MaxFrames: 4, MaxGoalSteps: 16}
	proved, err := tactic.Apply(&goivy.ProofGoal{Formula: bad, Node: initial})
	if proved || err == nil || !strings.Contains(err.Error(), "counterexample reaches initial state") {
		t.Fatalf("after exploring idle, expected counterexample via clear, got proved=%t, error=%v", proved, err)
	}
	if len(ag.States) < 3 || ag.States[1] != idle || ag.States[2].Pred != initial {
		t.Fatal("expected a new proof frame starting at the initial state alongside the explored edge")
	}
}

func TestUPDRCanCheckAnotherPropertyAfterCounterexample(t *testing.T) {
	src := "#lang ivy1.7\nvar p:bool\nvar q:bool\nafter init { assume p & q }\nexport action clear = { p := false }\ninvariant p\ninvariant q\n"
	mod, err := goivy.IvyFromString(src)
	if err != nil {
		t.Fatal(err)
	}
	ag := goivy.NewAnalysisGraph(mod)
	initial := ag.AddInitialState(mod.InitCond, nil)
	tc := goivy.NewTacticsContext(ag, mod)
	tactic := &goivy.UPDR{TC: tc, MaxFrames: 4, MaxGoalSteps: 16}
	badP := &goivy.LogicNot{Body: mod.LabeledConjs[0].Formula.(goivy.Expr)}
	badQ := &goivy.LogicNot{Body: mod.LabeledConjs[1].Formula.(goivy.Expr)}
	if proved, err := tactic.Apply(goivy.GoalAtArgNode(badP, initial)); proved || err == nil || !strings.Contains(err.Error(), "counterexample") {
		t.Fatalf("expected a counterexample for p, got proved=%t, error=%v", proved, err)
	}
	previous := tc.TopGoal()
	if proved, err := tactic.Apply(goivy.GoalAtArgNode(badQ, initial)); !proved || err != nil {
		t.Fatalf("expected a proof for q, got proved=%t, error=%v", proved, err)
	}
	if tc.TopGoal() != previous {
		t.Fatal("the second proof consumed an obligation from the first")
	}
}

func TestUPDRTracksExportBackToInitialFrame(t *testing.T) {
	src := "#lang ivy1.7\nvar p:bool\nafter init { p := true }\nexport action step = { p := false }\ninvariant p\n"
	mod, err := goivy.IvyFromString(src)
	if err != nil {
		t.Fatal(err)
	}
	ag := goivy.NewAnalysisGraph(mod)
	initial := ag.AddInitialState(mod.InitCond, nil)
	bad := &goivy.LogicNot{Body: mod.LabeledConjs[0].Formula.(goivy.Expr)}
	tactic := &goivy.UPDR{TC: goivy.NewTacticsContext(ag, mod), MaxFrames: 4, MaxGoalSteps: 12}
	proved, err := tactic.Apply(&goivy.ProofGoal{Formula: bad, Node: initial})
	if proved || err == nil || !strings.Contains(err.Error(), "counterexample reaches initial state") {
		t.Fatalf("expected a counterexample, got proved=%t, error=%v", proved, err)
	}
	post := ag.LastState()
	if post.Pred != initial {
		t.Fatal("successor lost its predecessor in the graph")
	}
	witness := ag.BMC(post, bad, nil, nil)
	if witness == nil || len(witness.States) != 3 || witness.States[1].ArgNode != initial {
		t.Fatal("expected the unbounded witness to include initialization and the exported step")
	}
}

// TestUPDR_InductiveWithInitializer compiles a real .ivy spec through
// the full pipeline (parse → compile → tactics.UPDR) and verifies the
// UPDR tactic reports that the conjecture is inductive.
//
// Moved from updr/updr_test.go: the raw-Z3 PDR in updr/ cannot handle
// first-order relations; this tactics-based UPDR (matching Python's
// tactics.py:UPDR) handles them via the analysis graph.
func TestUPDR_InductiveWithInitializer(t *testing.T) {
	src := `#lang ivy1.7

type node

relation flag(X:node)

after init {
    flag(X) := true
}

action step(n:node) = {
    flag(n) := flag(n)
}
export step

conjecture flag(X)
`
	version := goivy.Version{1, 7}
	result, err := goivy.Parse(src, version)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	mod := goivy.New()
	mod.Sig = goivy.NewSig()
	mod.Cfg.ProofCfg = goivy.TacticNewConfig()
	goivy.RegisterTactics(mod.Cfg.ProofCfg, mod)
	err = goivy.IvyCompile(result.Decls, mod, true)
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}

	ag := goivy.NewAnalysisGraph(mod)
	initState := ag.AddInitialState(mod.InitCond, nil)
	if initState == nil {
		t.Fatal("AddInitialState returned nil")
	}

	tc := goivy.NewTacticsContext(ag, mod)

	var conjFmlas []goivy.Expr
	for _, lc := range mod.LabeledConjs {
		if lc.Formula != nil {
			conjFmlas = append(conjFmlas, lc.Formula.(goivy.Expr))
		}
	}
	if len(conjFmlas) == 0 {
		t.Fatal("no conjectures found")
	}
	safetyProp := goivy.NewClauses(conjFmlas, nil, nil)
	badClauses := goivy.NegateClauses(safetyProp)
	badFormula := badClauses.ToFormula()

	goal := &goivy.ProofGoal{
		Formula: badFormula,
		Node:    initState,
	}

	updr := &goivy.UPDR{TC: tc, MaxFrames: 20}
	valid, updrErr := updr.Apply(goal)
	if updrErr != nil {
		t.Fatal(updrErr)
	}
	if !valid {
		t.Errorf("UPDR should report valid for inductive conjecture, got false")
	}
}
