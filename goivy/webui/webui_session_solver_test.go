//go:build web

package webui

import (
	"context"
	goivy "github.com/glycerine/ivy/goivy"
	"strings"
	"testing"
)

func TestPDRDiagramReportsInvalidGoal(t *testing.T) {
	mod := goivy.New()
	sort := &goivy.UninterpretedSort{Name: "word"}
	mod.Sig.Interp.Set("word", "int")
	bad := goivy.FormulaToClauses(&goivy.Eq{T1: goivy.NewConst("0xfz", sort), T2: goivy.NewConst("0", sort)}, nil)
	parent := goivy.NewState(mod, goivy.TrueClauses(nil))
	w := NewGraphWidget(StandardGraph(nil, parent))
	s := &Session{CompiledModule: mod}
	status, message := s.diagramReversedConceptGoalLocked(w, &pdrReverseOutcome{parentState: parent, clauses: bad})
	if status != "error" || !strings.Contains(message, "cannot parse numeral") {
		t.Fatalf("diagram returned %q, %q", status, message)
	}
}

func TestReverseJoinSelectsReachablePDRBranch(t *testing.T) {
	mod := goivy.New()
	p := goivy.NewConst("p", goivy.Boolean)
	negP := goivy.FormulaToClauses(&goivy.LogicNot{Body: p}, nil)
	bad := &goivy.State{Domain: mod, Clauses: goivy.FormulaToClauses(p, nil)}
	good := &goivy.State{Domain: mod, Clauses: negP}
	join := &goivy.State{Domain: mod, JoinOf: []*goivy.State{bad, good}, Clauses: negP}
	cls, pred, err := reverseJoinConcreteClausesArt(join, nil)
	if err != nil || pred != good || cls == nil {
		t.Fatalf("selected reachable predecessor = %v, clauses %v, error %v", pred == good, cls, err)
	}
}

// loadTestSession creates a session loaded with ivySample (from backend_conform_test.go).
func loadTestSession(t *testing.T) *Session {
	t.Helper()
	cfg := goivy.NewConfig()
	s := NewSession(cfg, "test-solver")
	if err := s.LoadFileContent("test.ivy", []byte(ivySample)); err != nil {
		t.Fatalf("LoadFileContent: %v", err)
	}
	return s
}

// drainEvents reads and discards all pending events from a session.
func drainEvents(s *Session) {
	for {
		select {
		case <-s.Events:
		default:
			return
		}
	}
}

func TestRunCheckWithOptionsHonorsCancelledContext(t *testing.T) {
	s := NewSession(goivy.NewConfig(), "cancelled-check")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	result := s.RunCheckWithOptions("induction", CheckOptions{Context: ctx})

	if result.Result != "cancelled" {
		t.Fatalf("result = %q, want cancelled (%s)", result.Result, result.Message)
	}
}

func TestBoundedRunCheckReportsInitializeError(t *testing.T) {
	s := NewSession(goivy.NewConfig(), "bounded-init")
	mod := goivy.New()
	mod.Actions.Set("initialize", goivy.NewAssertAction(goivy.False))
	mod.LabeledConjs = []*goivy.LabeledFormula{{Formula: goivy.True}}
	s.CompiledModule = mod
	result := s.RunCheckWithOptions("bounded", CheckOptions{Bound: 1})
	if result.Result != "error" || !strings.Contains(result.Message, "initialize action failed") {
		t.Fatalf("BMC with a failing initializer returned %q: %s", result.Result, result.Message)
	}
}

func TestRunCheckReportsUntranslatableInvariant(t *testing.T) {
	s := NewSession(goivy.NewConfig(), "temporal-invariant")
	const source = "#lang ivy1.7\nvar p : bool\nexport action step = { p := false }\ninvariant globally p\n"
	if err := s.LoadFileContent("temporal.ivy", []byte(source)); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"bounded", "concrete"} {
		result := s.RunCheckWithOptions(mode, CheckOptions{Bound: 1})
		if result.Result != "error" || !strings.Contains(result.Message, "LogicGlobally") {
			t.Errorf("%s returned %q for an untranslatable invariant: %s", mode, result.Result, result.Message)
		}
	}
}

func TestConcreteRunCheckUsesInitializedState(t *testing.T) {
	for _, tc := range []struct{ initial, next, verdict string }{
		{"false", "true", "fail"},
		{"true", "false", "pass"},
	} {
		t.Run(tc.initial, func(t *testing.T) {
			s := NewSession(goivy.NewConfig(), "concrete-init")
			source := "#lang ivy1.7\nvar p : bool\nafter init { p := " + tc.initial + " }\n" +
				"export action step = { p := " + tc.next + " }\ninvariant [holds] p\n"
			if err := s.LoadFileContent("initial.ivy", []byte(source)); err != nil {
				t.Fatal(err)
			}
			result := s.RunCheck("concrete")
			if result.Result != tc.verdict || !result.Z3Contacted {
				t.Fatalf("initial p = %s, step sets p to %s: got %q (%s), want %q", tc.initial, tc.next, result.Result, result.Message, tc.verdict)
			}
			if tc.verdict == "fail" && (result.FailedLabel != "holds" || result.FailedConjecture != "p") {
				t.Errorf("counterexample identified %q %q, want holds and p", result.FailedLabel, result.FailedConjecture)
			}
		})
	}
}

func TestBoundedRunCheckChecksAssertionsWithoutInvariants(t *testing.T) {
	for _, tc := range []struct{ assertion, verdict string }{{"false", "fail"}, {"true", "pass"}} {
		s := NewSession(goivy.NewConfig(), "assertion-only")
		source := "#lang ivy1.7\nexport action step = { assert " + tc.assertion + " }\n"
		if err := s.LoadFileContent("assertion.ivy", []byte(source)); err != nil {
			t.Fatal(err)
		}
		result := s.RunCheckWithOptions("bounded", CheckOptions{Bound: 1})
		if result.Result != tc.verdict || !result.Z3Contacted {
			t.Errorf("assert %s: verdict %q, solver contacted %t: %s", tc.assertion, result.Result, result.Z3Contacted, result.Message)
		}
	}
	s := NewSession(goivy.NewConfig(), "no-obligations")
	if err := s.LoadFileContent("empty.ivy", []byte("#lang ivy1.7\nrelation p\n")); err != nil {
		t.Fatal(err)
	}
	if result := s.RunCheck("bounded"); result.Result != "pass" || result.Z3Contacted {
		t.Errorf("empty check: verdict %q, solver contacted %t, exports %d, initializers %v, conjectures %d", result.Result, result.Z3Contacted, s.CompiledModule.PublicActions.Len(), s.CompiledModule.Initializers, len(s.CompiledModule.LabeledConjs))
	}
}

// --- Step 0: AG initialization ---

func TestSolverARGInitialized(t *testing.T) {
	s := loadTestSession(t)
	if s.AG == nil {
		t.Fatal("AG should be non-nil after LoadFileContent")
	}
	// Python's ivy_new() creates an empty ARG — initial state is added
	// lazily by each operation that needs it (matching Python behavior).
	if len(s.AG.States) != 0 {
		t.Fatalf("AG should have 0 states after load (Python conformance), got %d", len(s.AG.States))
	}
	if s.Graph == nil {
		t.Fatal("Graph should be non-nil")
	}
	if len(s.Graph.States) != len(s.AG.States) {
		t.Errorf("Graph.States=%d, AG.States=%d — should match",
			len(s.Graph.States), len(s.AG.States))
	}
}

// --- Step 1: PDR Step ---

func TestSolverPDRStep(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	result, err := s.ExecuteAction("pdr_step", nil)
	if err != nil {
		t.Fatalf("pdr_step error: %v", err)
	}
	if status, _ := result["status"].(string); status != "cannot_reverse" {
		t.Fatalf("status = %q, want cannot_reverse before a graph state is selected", status)
	}
	if _, ok := result["concept"]; !ok {
		t.Fatalf("result should contain concept graph snapshot: %#v", result)
	}
}

func TestSolverPDRStepNoModule(t *testing.T) {
	cfg := goivy.NewConfig()
	s := NewSession(cfg, "test-no-mod")
	drainEvents(s)
	_, err := s.ExecuteAction("pdr_step", nil)
	if err == nil {
		t.Error("pdr_step should fail without compiled module")
	}
}

func TestRefineWithInterpolantPDRAddsPredicate(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	s.AGUI.SetMode(ModePDR)
	before := len(s.CompiledModule.AbstractionPredicates)

	result, err := s.ExecuteAction("refine_with_interpolant", map[string]interface{}{
		"sheet_id":    "sheet-1",
		"interpolant": "link(X,Y) -> ~semaphore(Y)",
	})
	if err != nil {
		t.Fatalf("refine_with_interpolant: %v", err)
	}
	if got := len(s.CompiledModule.AbstractionPredicates); got != before+1 {
		t.Fatalf("abstraction predicates = %d, want %d", got, before+1)
	}
	if result["refinement_kind"] != "predicate" {
		t.Fatalf("refinement_kind = %#v, want predicate", result["refinement_kind"])
	}
	if result["message"] == "" {
		t.Fatalf("result missing message: %#v", result)
	}
}

func TestRefineWithInterpolantUsesIdBeforeParsingDisplayedText(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	s.AGUI.SetMode(ModePDR)
	displayedInterpolant := "(((~semaphore(@Y) & (semaphore(0) <-> semaphore(@Y))) | (~(forall X. X:server = @Y) & ((forall X. X = 0) <-> (forall X. X = @Y)))))"

	_, err := s.ExecuteAction("refine_with_interpolant", map[string]interface{}{
		"sheet_id":       "sheet-1",
		"interpolant_id": "missing-itp",
		"interpolant":    displayedInterpolant,
	})
	if err == nil {
		t.Fatalf("refine_with_interpolant unexpectedly succeeded with a missing interpolant id")
	}
	if strings.Contains(err.Error(), "parse interpolant") || strings.Contains(err.Error(), "LALR parse error") {
		t.Fatalf("refine_with_interpolant parsed display text before honoring interpolant_id: %v", err)
	}
}

func TestRefineWithInterpolantIDAcceptsParserHostileDisplayedText(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	s.AGUI.SetMode(ModePDR)
	displayedInterpolant := "(((~semaphore(@Y) & (semaphore(0) <-> semaphore(@Y))) | (~(forall X. X:server = @Y) & ((forall X. X = 0) <-> (forall X. X = @Y)))))"
	expr, err := s.parseInterpolantExprLocked("link(X,Y) -> ~semaphore(Y)")
	if err != nil {
		t.Fatalf("parse seed interpolant: %v", err)
	}
	interpolantID := s.rememberPendingInterpolantLocked(expr, displayedInterpolant)
	before := len(s.CompiledModule.AbstractionPredicates)

	result, err := s.ExecuteAction("refine_with_interpolant", map[string]interface{}{
		"sheet_id":       "sheet-1",
		"interpolant_id": interpolantID,
		"interpolant":    displayedInterpolant,
	})
	if err != nil {
		t.Fatalf("refine_with_interpolant: %v", err)
	}
	if got := len(s.CompiledModule.AbstractionPredicates); got != before+1 {
		t.Fatalf("abstraction predicates = %d, want %d", got, before+1)
	}
	if result["refinement_kind"] != "predicate" {
		t.Fatalf("refinement_kind = %#v, want predicate", result["refinement_kind"])
	}
	if _, ok := s.pendingInterpolants[interpolantID]; ok {
		t.Fatalf("interpolant id %q was not consumed", interpolantID)
	}
}

func TestRefineWithInterpolantNonPDRAddsConceptSpaceAndGraphConcept(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	s.AG.AddInitialState(nil, nil)
	s.syncARGToGraph()
	if _, err := s.AGUI.ViewState(0, "", false); err != nil {
		t.Fatalf("ViewState: %v", err)
	}
	s.AGUI.SetMode(ModeInduction)
	before := len(s.CompiledModule.ConceptSpaces)

	result, err := s.ExecuteAction("refine_with_interpolant", map[string]interface{}{
		"sheet_id":    "sheet-1",
		"interpolant": "link(X,Y) -> ~semaphore(Y)",
	})
	if err != nil {
		t.Fatalf("refine_with_interpolant: %v", err)
	}
	if got := len(s.CompiledModule.ConceptSpaces); got != before+1 {
		t.Fatalf("concept spaces = %d, want %d", got, before+1)
	}
	if result["refinement_kind"] != "concept" {
		t.Fatalf("refinement_kind = %#v, want concept", result["refinement_kind"])
	}
	conceptName, _ := result["concept_name"].(string)
	if conceptName == "" {
		t.Fatalf("missing concept_name in result: %#v", result)
	}
	if _, ok := result["concept"].(map[string]interface{}); !ok {
		t.Fatalf("missing concept payload: %#v", result["concept"])
	}
	if _, ok := s.AGUI.CurrentConceptGraph.G().ConceptSess.Domain.Concepts[conceptName]; !ok {
		t.Fatalf("new concept %q not present in current concept graph domain", conceptName)
	}
}

// --- Step 2: Concrete ---

func TestSolverConcrete(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	result, err := s.ExecuteAction("concrete", nil)
	if err != nil {
		t.Fatalf("concrete error: %v", err)
	}
	if _, ok := result["sat"]; !ok {
		t.Error("result should contain 'sat' key")
	}
}

func TestSolverConcreteNoModule(t *testing.T) {
	cfg := goivy.NewConfig()
	s := NewSession(cfg, "test-no-mod")
	drainEvents(s)
	_, err := s.ExecuteAction("concrete", nil)
	if err == nil {
		t.Error("concrete should fail without compiled module")
	}
}

// --- Step 3: Reverse ---

func TestSolverReverse(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	// Execute "connect" action first to create a post-state with Update.
	_, err := s.ExecuteAction("connect", nil)
	if err != nil {
		t.Fatalf("connect action error: %v", err)
	}
	drainEvents(s)
	result, err := s.ExecuteAction("reverse", nil)
	if err != nil {
		t.Fatalf("reverse error: %v", err)
	}
	if ps, ok := result["pre_state"]; !ok || ps == "" {
		t.Error("result should contain non-empty 'pre_state'")
	}
}

func TestSolverReverseNoModule(t *testing.T) {
	cfg := goivy.NewConfig()
	s := NewSession(cfg, "test-no-mod")
	drainEvents(s)
	_, err := s.ExecuteAction("reverse", nil)
	if err == nil {
		t.Error("reverse should fail without compiled module")
	}
}

// --- Step 4: Reach ---

func TestSolverReach(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	// Execute "connect" to create a post-state with predecessor.
	_, err := s.ExecuteAction("connect", nil)
	if err != nil {
		t.Fatalf("connect action error: %v", err)
	}
	drainEvents(s)
	result, err := s.ExecuteAction("reach", nil)
	if err != nil {
		t.Fatalf("reach error: %v", err)
	}
	if _, ok := result["reachable"]; !ok {
		t.Error("result should contain 'reachable' key")
	}
}

// --- Step 5: Weaken ---

func TestSolverWeaken(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	nBefore := len(s.CompiledModule.LabeledConjs)
	if nBefore == 0 {
		t.Skip("no conjectures in sample — cannot test weaken")
	}
	args := map[string]interface{}{
		"indices": []interface{}{float64(0)},
	}
	result, err := s.ExecuteAction("weaken", args)
	if err != nil {
		t.Fatalf("weaken error: %v", err)
	}
	if rc, ok := result["removed_count"].(int); !ok || rc != 1 {
		t.Errorf("removed_count = %v, want 1", result["removed_count"])
	}
	if len(s.CompiledModule.LabeledConjs) != nBefore-1 {
		t.Errorf("LabeledConjs len = %d, want %d",
			len(s.CompiledModule.LabeledConjs), nBefore-1)
	}
}

func TestSolverWeakenNoIndices(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	_, err := s.ExecuteAction("weaken", nil)
	if err == nil {
		t.Error("weaken should fail without indices")
	}
}

func TestSolverWeakenOutOfRange(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	nBefore := len(s.CompiledModule.LabeledConjs)
	args := map[string]interface{}{
		"indices": []interface{}{float64(99)},
	}
	result, err := s.ExecuteAction("weaken", args)
	if err != nil {
		t.Fatalf("weaken error: %v", err)
	}
	// Index 99 is out of range — nothing removed.
	if rc, ok := result["removed_count"].(int); !ok || rc != 0 {
		t.Errorf("removed_count = %v, want 0", result["removed_count"])
	}
	if len(s.CompiledModule.LabeledConjs) != nBefore {
		t.Errorf("LabeledConjs should be unchanged: got %d, want %d",
			len(s.CompiledModule.LabeledConjs), nBefore)
	}
}

// --- Step 6: Save Abstraction ---

func TestSolverSaveAbstraction(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	result, err := s.ExecuteAction("save_abstraction", nil)
	if err != nil {
		t.Fatalf("save_abstraction error: %v", err)
	}
	content, ok := result["content"].(string)
	if !ok || content == "" {
		t.Error("result should contain non-empty 'content'")
	}
	if len(s.CompiledModule.LabeledConjs) > 0 {
		// The sample has a conjecture — content should mention "invariant".
		if !contains(content, "invariant") {
			t.Errorf("content should contain 'invariant', got: %s", content)
		}
	}
}

func TestSolverSaveAbstractionExportsPredicateRefinements(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	if _, err := s.ExecuteAction("refine_with_interpolant", map[string]interface{}{
		"sheet_id":    "sheet-1",
		"interpolant": "link(X,Y) -> ~semaphore(Y)",
	}); err != nil {
		t.Fatalf("refine_with_interpolant: %v", err)
	}

	result, err := s.ExecuteAction("save_abstraction", nil)
	if err != nil {
		t.Fatalf("save_abstraction error: %v", err)
	}
	content, ok := result["content"].(string)
	if !ok || content == "" {
		t.Fatalf("result should contain non-empty 'content': %#v", result)
	}
	if !strings.Contains(content, "# abstraction predicates") {
		t.Fatalf("saved abstraction missing predicate refinement section:\n%s", content)
	}
	if !strings.Contains(content, "link(X,Y)") || !strings.Contains(content, "semaphore(Y)") {
		t.Fatalf("saved abstraction missing refined predicate formula:\n%s", content)
	}
}

func TestSolverSaveAbstractionNoModule(t *testing.T) {
	cfg := goivy.NewConfig()
	s := NewSession(cfg, "test-no-mod")
	drainEvents(s)
	_, err := s.ExecuteAction("save_abstraction", nil)
	if err == nil {
		t.Error("save_abstraction should fail without compiled module")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(s) > 0 && containsSubstr(s, sub))
}

func containsSubstr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// --- Step 7: Add Relation ---

func TestSolverAddRelation(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	args := map[string]interface{}{
		"formula": "link(X,Y)",
	}
	result, err := s.ExecuteAction("add_relation", args)
	if err != nil {
		t.Fatalf("add_relation error: %v", err)
	}
	name, ok := result["concept_name"].(string)
	if !ok || name == "" {
		t.Error("result should contain non-empty 'concept_name'")
	}
	// Verify concept was added to domain.
	if s.SimpleSess != nil {
		concept, exists := s.SimpleSess.Domain.Concepts[name]
		if !exists {
			t.Error("concept should be in SimpleSess domain")
		}
		if concept.Arity != 2 {
			t.Errorf("concept arity = %d, want 2", concept.Arity)
		}
		if len(concept.Sorts) != 2 || concept.Sorts[0] != "client" || concept.Sorts[1] != "server" {
			t.Errorf("concept sorts = %#v, want [client server]", concept.Sorts)
		}
		if !stringSliceContains(s.SimpleSess.Domain.Edges, name) {
			t.Errorf("binary added relation %q not registered as an edge", name)
		}
	}
}

func TestSolverAddRelationParseError(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	args := map[string]interface{}{
		"formula": "(((",
	}
	_, err := s.ExecuteAction("add_relation", args)
	if err == nil {
		t.Error("add_relation should fail on unparseable formula")
	}
}

func TestSolverAddRelationEmpty(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	_, err := s.ExecuteAction("add_relation", map[string]interface{}{
		"formula": "",
	})
	if err == nil {
		t.Error("add_relation should fail with empty formula")
	}
}

func TestSolverAddRelationNoArgs(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	_, err := s.ExecuteAction("add_relation", nil)
	if err == nil {
		t.Error("add_relation should fail with nil args")
	}
}

// --- Step 8: Action Execution ---

func TestSolverActionExecute(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	nStatesBefore := len(s.AG.States)
	result, err := s.ExecuteAction("connect", nil)
	if err != nil {
		t.Fatalf("connect action error: %v", err)
	}
	if _, ok := result["post_state_id"]; !ok {
		t.Error("result should contain 'post_state_id'")
	}
	if len(s.AG.States) <= nStatesBefore {
		t.Errorf("AG should have more states after action: before=%d, after=%d",
			nStatesBefore, len(s.AG.States))
	}
	// Graph should be synced.
	if len(s.Graph.States) != len(s.AG.States) {
		t.Errorf("Graph.States=%d != AG.States=%d",
			len(s.Graph.States), len(s.AG.States))
	}
}

func TestSolverActionExecuteNotFound(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)
	// "nonexistent" is not in module.Actions and should be reported.
	_, err := s.ExecuteAction("nonexistent", nil)
	if err == nil {
		t.Fatal("unknown action should fail")
	}
	if !strings.Contains(err.Error(), "unknown action") {
		t.Fatalf("unknown action error = %v", err)
	}
}

func TestSolverActionExecuteNoModule(t *testing.T) {
	cfg := goivy.NewConfig()
	s := NewSession(cfg, "test-no-mod")
	drainEvents(s)
	// Without a compiled module, module actions cannot be resolved.
	_, err := s.ExecuteAction("connect", nil)
	if err == nil {
		t.Fatal("action without module should fail")
	}
	if !strings.Contains(err.Error(), "unknown action") {
		t.Fatalf("no-module action error = %v", err)
	}
}

// --- Multi-step workflow ---

func TestSolverMultiStepWorkflow(t *testing.T) {
	s := loadTestSession(t)
	drainEvents(s)

	// Step 1: Execute "connect" to create a post-state.
	result1, err := s.ExecuteAction("connect", nil)
	if err != nil {
		t.Fatalf("step 1 connect: %v", err)
	}
	if _, ok := result1["post_state_id"]; !ok {
		t.Fatal("step 1: no post_state_id")
	}
	drainEvents(s)

	// Step 2: Try reachability on the post-state.
	result2, err := s.ExecuteAction("reach", nil)
	if err != nil {
		t.Fatalf("step 2 reach: %v", err)
	}
	if _, ok := result2["reachable"]; !ok {
		t.Error("step 2: no reachable key")
	}
	drainEvents(s)

	// Step 3: Get a concrete model.
	result3, err := s.ExecuteAction("concrete", nil)
	if err != nil {
		t.Fatalf("step 3 concrete: %v", err)
	}
	if _, ok := result3["sat"]; !ok {
		t.Error("step 3: no sat key")
	}
}
