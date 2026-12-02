//go:build web

package webui

import (
	"encoding/json"
	"fmt"
	goivy "github.com/glycerine/ivy/goivy"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --- AnalysisGraphUI tests ---

func TestNewAnalysisGraphUI(t *testing.T) {
	ui := NewAnalysisGraphUI()
	if ui == nil {
		t.Fatal("NewAnalysisGraphUI returned nil")
	}
	if ui.Mode != DefaultMode {
		t.Errorf("expected default mode %s, got %s", DefaultMode, ui.Mode)
	}
	if ui.G == nil {
		t.Error("G is nil")
	}
}

func TestAnalysisGraphUISetMode(t *testing.T) {
	ui := NewAnalysisGraphUI()
	for _, mode := range AllModes {
		ui.SetMode(mode)
		if ui.GetMode() != mode {
			t.Errorf("expected mode %s, got %s", mode, ui.GetMode())
		}
	}
}

func TestARGTransitionDisplayLabelTreatsGoPointerTypeLabelAsGeneric(t *testing.T) {
	mod := goivy.New()
	action := goivy.NewSequence()
	action.SetLabel("*goivy.LogicSequence@0xdb35e0")
	mod.Actions.Set("ext:connect", action)

	ag := goivy.NewAnalysisGraph(mod)
	pre := goivy.NewState(mod, goivy.TrueClauses(nil))
	post := goivy.NewState(mod, goivy.TrueClauses(nil))
	ag.Add(pre, nil)
	ag.Add(post, goivy.NewActionApp(action, pre))
	tr := ag.Transitions[0]
	if tr.ActionName != "ext:connect" {
		t.Fatalf("transition ActionName = %q, want ext:connect", tr.ActionName)
	}
	if got := argTransitionDisplayLabel(tr); got != "connect" {
		t.Fatalf("argTransitionDisplayLabel() = %q, want %q", got, "connect")
	}
}

func TestARGTransitionDisplayLabelNeverReturnsGoPointerTypeLabel(t *testing.T) {
	tr := goivy.Transition{ActionName: "*goivy.LogicSequence@0xdb35e0", Label: "*goivy.LogicSequence@0xdb35e0"}
	requireARGTransitionLabelPanic(t, "Go implementation", tr)
}

func TestARGTransitionDisplayLabelPanicsOnEmptyEdgeLabel(t *testing.T) {
	requireARGTransitionLabelPanic(t, "missing canonical action name", goivy.Transition{})
}

func TestARGTransitionDisplayLabelPanicsOnSequenceEdgeLabel(t *testing.T) {
	requireARGTransitionLabelPanic(t, "internal action name", goivy.Transition{ActionName: "sequence", Label: "sequence"})
}

func requireARGTransitionLabelPanic(t *testing.T, want string, tr goivy.Transition) {
	t.Helper()
	defer func() {
		got := recover()
		if got == nil {
			t.Fatalf("argTransitionDisplayLabel(%#v) did not panic", tr)
		}
		if msg := fmt.Sprint(got); !strings.Contains(msg, want) {
			t.Fatalf("argTransitionDisplayLabel panic = %q, want substring %q", msg, want)
		}
	}()
	_ = argTransitionDisplayLabel(tr)
}

func TestARGTransitionDisplayLabelNeverReturnsEmptyForActionEdge(t *testing.T) {
	mod := goivy.New()
	action := goivy.NewSequence()
	action.SetLabel("*goivy.LogicSequence@0xdb35e0")
	mod.Actions.Set("ext:connect", action)

	ag := goivy.NewAnalysisGraph(mod)
	pre := goivy.NewState(mod, goivy.TrueClauses(nil))
	post := goivy.NewState(mod, goivy.TrueClauses(nil))
	ag.Add(pre, nil)
	ag.Add(post, goivy.NewActionApp(action, pre))

	gs := ArtToGraphState(ag)
	if len(gs.Transitions) != 1 {
		t.Fatalf("expected 1 transition, got %d", len(gs.Transitions))
	}
	got := gs.Transitions[0].Label
	if got != "connect" {
		t.Fatalf("reachability graph edge label = %q, want %q", got, "connect")
	}
	if strings.Contains(got, "goivy.") || strings.Contains(got, "@0x") {
		t.Fatalf("argTransitionDisplayLabel() leaked Go implementation label %q", got)
	}
}

func TestArtToGraphStateCanonicalizesPointerActionNameFromOp(t *testing.T) {
	mod := goivy.New()
	action := goivy.NewSequence()
	action.SetLabel("*goivy.LogicSequence@0xdb35e0")
	mod.Actions.Set("ext:connect", action)

	ag := goivy.NewAnalysisGraph(mod)
	pre := goivy.NewState(mod, goivy.TrueClauses(nil))
	post := goivy.NewState(mod, goivy.TrueClauses(nil))
	ag.Add(pre, nil)
	ag.Add(post, nil)
	ag.Transitions = append(ag.Transitions, goivy.Transition{
		Pre:        pre,
		Op:         action,
		ActionName: "*goivy.LogicSequence@0xdb35e0",
		Label:      "*goivy.LogicSequence@0xdb35e0",
		Post:       post,
	})

	gs := ArtToGraphState(ag)
	if len(gs.Transitions) != 1 {
		t.Fatalf("expected 1 transition, got %d", len(gs.Transitions))
	}
	if got := gs.Transitions[0].Label; got != "connect" {
		t.Fatalf("reachability graph edge label = %q, want connect", got)
	}
	if got := ag.Transitions[0].ActionName; got != "ext:connect" {
		t.Fatalf("canonical transition ActionName = %q, want ext:connect", got)
	}
}

func TestArtToGraphStateCanonicalizesPointerNamedWrappedSequenceTransition(t *testing.T) {
	mod := goivy.New()
	action := goivy.NewAssumeAction(goivy.True)
	mod.Actions.Set("ext:connect", action)
	wrapper := goivy.NewSequence(action, goivy.NewReturnAction())
	wrapper.SetLabel("*goivy.LogicSequence@0xdeb400")

	ag := goivy.NewAnalysisGraph(mod)
	pre := goivy.NewState(mod, goivy.TrueClauses(nil))
	post := goivy.NewState(mod, goivy.TrueClauses(nil))
	ag.Add(pre, nil)
	ag.Add(post, nil)
	ag.Transitions = append(ag.Transitions, goivy.Transition{
		Pre:        pre,
		Op:         wrapper,
		ActionName: "*goivy.LogicSequence@0xdeb400",
		Label:      "*goivy.LogicSequence@0xdeb400",
		Post:       post,
	})

	gs := ArtToGraphState(ag)
	if len(gs.Transitions) != 1 {
		t.Fatalf("expected 1 transition, got %d", len(gs.Transitions))
	}
	if got := gs.Transitions[0].Label; got != "connect" {
		t.Fatalf("reachability graph edge label = %q, want connect", got)
	}
	if got := ag.Transitions[0].ActionName; got != "ext:connect" {
		t.Fatalf("canonical transition ActionName = %q, want ext:connect", got)
	}
}

func TestPDRCheckClientServerARGTransitionsHaveModelActionLabels(t *testing.T) {
	s := NewSession(goivy.NewConfig(), "test-pdr-client-server-action-labels")
	if err := s.LoadFileContent("client_server_example.ivy", readClientServerExample(t)); err != nil {
		t.Fatalf("LoadFileContent: %v", err)
	}
	result := s.RunCheck("pdr")
	if result.Result != "pass" {
		t.Fatalf("client/server PDR result=%q message=%q", result.Result, result.Message)
	}
	if s.AGUI == nil || s.AGUI.AG == nil {
		t.Fatal("RunCheck pdr did not leave an ARG graph")
	}
	state := ArtToGraphState(s.AGUI.AG)
	if len(state.Transitions) == 0 {
		t.Fatal("PDR ARG has no transitions")
	}
	assertARGTransitionLabelsDrawnFromModel(t, state.Transitions, s.CompiledModule)
}

func TestPDRCheckReportsViolatedInvariant(t *testing.T) {
	for _, test := range []struct{ init, step, want string }{
		{"false", "true", "counterexample in initial state"},
		{"true", "false", "counterexample reaches initial state"},
	} {
		t.Run(test.want, func(t *testing.T) {
			s := NewSession(goivy.NewConfig(), "pdr-violation")
			src := fmt.Sprintf("#lang ivy1.7\nvar p:bool\nafter init { p := %s }\nexport action step = { p := %s }\ninvariant p\n", test.init, test.step)
			if err := s.LoadFileContent("pdr.ivy", []byte(src)); err != nil {
				t.Fatal(err)
			}
			got := s.RunCheck("pdr")
			if got.Result != "fail" || !strings.Contains(got.Message, test.want) {
				t.Errorf("PDR result=%q message=%q", got.Result, got.Message)
			}
		})
	}
}

func TestARGTransitionDisplayLabelIsDrawnFromModelActionNames(t *testing.T) {
	mod := goivy.New()
	action := goivy.NewSequence()
	action.SetLabel("sequence")
	mod.Actions.Set("ext:connect", action)

	ag := goivy.NewAnalysisGraph(mod)
	pre := goivy.NewState(mod, goivy.TrueClauses(nil))
	post := goivy.NewState(mod, goivy.TrueClauses(nil))
	ag.Add(pre, nil)
	ag.Add(post, goivy.NewActionApp(action, pre))

	gs := ArtToGraphState(ag)
	if len(gs.Transitions) != 1 {
		t.Fatalf("expected 1 transition, got %d", len(gs.Transitions))
	}
	assertARGTransitionLabelsDrawnFromModel(t, gs.Transitions, mod)
}

func assertARGTransitionLabelsDrawnFromModel(t *testing.T, transitions []WebUIARGTransition, mod *goivy.Module) {
	t.Helper()
	modelLabels := modelActionDisplayLabels(mod)
	if len(modelLabels) == 0 {
		t.Fatal("model has no action labels to compare against")
	}
	for _, tr := range transitions {
		assertARGTransitionLabelDrawnFromModel(t, tr.Label, modelLabels)
	}
}

func assertARGPayloadTransitionEdgeLabelsDrawnFromModel(t *testing.T, payload map[string]interface{}, mod *goivy.Module) {
	t.Helper()
	modelLabels := modelActionDisplayLabels(mod)
	if len(modelLabels) == 0 {
		t.Fatal("model has no action labels to compare against")
	}
	edges := transitionEdgeDataFromPayload(t, payload)
	if len(edges) == 0 {
		t.Fatalf("ARG payload has no transition edges: %#v", payload["elements"])
	}
	for _, edge := range edges {
		label, _ := edge["label"].(string)
		assertARGTransitionLabelDrawnFromModel(t, label, modelLabels)
		if got, _ := edge["short_info"].(string); got != label {
			t.Fatalf("ARG edge short_info = %q, want %q; edge=%#v", got, label, edge)
		}
		if got, _ := edge["long_info"].(string); got != label {
			t.Fatalf("ARG edge long_info = %q, want %q; edge=%#v", got, label, edge)
		}
	}
}

func assertARGTransitionLabelDrawnFromModel(t *testing.T, label string, modelLabels map[string]bool) {
	t.Helper()
	baseLabel := argTransitionLabelBaseForTest(label)
	if baseLabel == "sequence" {
		t.Fatalf("reachability graph edge label %q is an internal action node name, not a model action label; model labels=%#v", label, modelLabels)
	}
	if strings.Contains(label, "goivy.") || strings.Contains(label, "@0x") {
		t.Fatalf("reachability graph edge label %q leaked a Go implementation detail; model labels=%#v", label, modelLabels)
	}
	if strings.Contains(label, "call ext") || strings.Contains(label, "call:ext") {
		t.Fatalf("reachability graph edge label %q kept a generic external-call label; model labels=%#v", label, modelLabels)
	}
	if !modelLabels[baseLabel] {
		t.Fatalf("reachability graph edge label = %q, want one of the model action labels %#v", label, modelLabels)
	}
}

func argTransitionLabelBaseForTest(label string) string {
	label = strings.TrimSpace(label)
	if idx := strings.Index(label, "("); idx >= 0 {
		return strings.TrimSpace(label[:idx])
	}
	return label
}

func modelActionDisplayLabels(mod *goivy.Module) map[string]bool {
	labels := make(map[string]bool)
	for name := range mod.Actions.All() {
		if display := cleanARGActionDisplayName(name); display != "" {
			labels[display] = true
		}
	}
	return labels
}

func TestAnalysisGraphUIMenus(t *testing.T) {
	ui := NewAnalysisGraphUI()
	menus := ui.Menus()
	if len(menus) != 3 {
		t.Fatalf("expected 3 menus, got %d", len(menus))
	}
	labels := []string{"File", "Mode", "Action"}
	for i, m := range menus {
		if m.Label != labels[i] {
			t.Errorf("menu %d: expected %q, got %q", i, labels[i], m.Label)
		}
	}
}

func TestAnalysisGraphUIStart(t *testing.T) {
	ui := NewAnalysisGraphUI()
	ui.Start()
	if len(ui.G.States) == 0 {
		t.Error("Start should create initial state")
	}
}

func TestAnalysisGraphUINodeColor(t *testing.T) {
	ui := NewAnalysisGraphUI()
	ref := &ARGStateRef{IsSafe: true}
	if ui.NodeColor(ref) != "green" {
		t.Error("safe node should be green")
	}
	ref.IsSafe = false
	if ui.NodeColor(ref) != "black" {
		t.Error("unsafe node should be black")
	}
	if ui.NodeColor(nil) != "black" {
		t.Error("nil node should be black")
	}
}

func TestAnalysisGraphUIGetNodeActions(t *testing.T) {
	ui := NewAnalysisGraphUI()
	actions := ui.GetNodeActions(0, "left")
	if len(actions) != 1 || actions[0].Action != "view_state" {
		t.Error("left click should return view_state action")
	}
	actions = ui.GetNodeActions(0, "right")
	if len(actions) == 0 {
		t.Error("right click should return actions")
	}
}

func TestAnalysisGraphUIGetEdgeActions(t *testing.T) {
	ui := NewAnalysisGraphUI()
	actions := ui.GetEdgeActions("left")
	if actions != nil {
		t.Error("left click on edge should return nil")
	}
	actions = ui.GetEdgeActions("right")
	if len(actions) != 4 {
		t.Errorf("right click should return 4 actions, got %d", len(actions))
	}
}

func TestAnalysisGraphUINodeCommands(t *testing.T) {
	ui := NewAnalysisGraphUI()
	cmds := ui.NodeCommands()
	if len(cmds) != 9 {
		t.Errorf("expected 9 node commands, got %d", len(cmds))
	}
	// Check that expected commands are present.
	foundSafety := false
	foundBMC := false
	for _, c := range cmds {
		if c.Action == "check_safety" {
			foundSafety = true
		}
		if c.Action == "bmc" {
			foundBMC = true
		}
	}
	if !foundSafety {
		t.Error("check_safety action not found")
	}
	if !foundBMC {
		t.Error("bmc action not found")
	}
}

func TestAnalysisGraphUIMarkNode(t *testing.T) {
	ui := NewAnalysisGraphUI()
	ref := &ARGStateRef{ID: 42}
	ui.MarkNode(ref)
	mark := ui.GetMark()
	if mark == nil || mark.ID != 42 {
		t.Error("MarkNode/GetMark failed")
	}
}

func TestAnalysisGraphUIRememberGraph(t *testing.T) {
	ui := NewAnalysisGraphUI()
	g := NewGraph([]string{"s"}, nil)
	ui.RememberGraph("test_goal", g)
	names := ui.RememberedGraphNames()
	if len(names) != 1 || names[0] != "test_goal" {
		t.Errorf("expected [test_goal], got %v", names)
	}
}

func TestAnalysisGraphUIDeleteNode(t *testing.T) {
	_, ui := loadARGTestSession(t)
	// Execute an action to get a second state (ID 1).
	err := ui.ExecuteAction(0, "ext:connect")
	if err != nil {
		t.Fatalf("ExecuteAction: %v", err)
	}
	before := len(ui.AG.States)
	if before < 2 {
		t.Fatalf("expected at least 2 states, got %d", before)
	}
	ui.DeleteNode(before - 1)
	after := len(ui.AG.States)
	if after >= before {
		t.Errorf("expected fewer states after delete, got %d → %d", before, after)
	}
}

func TestAnalysisGraphUICheckSafety(t *testing.T) {
	_, ui := loadARGTestSession(t)
	safe, msg := ui.CheckSafetyNode(0)
	if !safe {
		t.Errorf("initial state should be safe, got msg: %s", msg)
	}
}

func TestStateEquationLabel(t *testing.T) {
	if StateEquationLabel("act", "trans") != "trans -> act" {
		t.Error("unexpected label format")
	}
	if StateEquationLabel("", "trans") != "trans" {
		t.Error("empty action should return just transLabel")
	}
}

// --- GraphWidget tests ---

func TestGraphWidgetMenus(t *testing.T) {
	gs := StandardGraph([]string{"s"}, nil)
	w := NewGraphWidget(gs)
	menus := w.Menus()
	if len(menus) != 2 {
		t.Fatalf("expected 2 menus, got %d", len(menus))
	}
	if menus[0].Label != "Action" {
		t.Errorf("expected Action menu, got %q", menus[0].Label)
	}
}

func TestGraphWidgetUndoRedo(t *testing.T) {
	gs := StandardGraph([]string{"s"}, nil)
	w := NewGraphWidget(gs)
	w.Checkpoint(false)
	w.G().State = "changed"
	w.Undo()
	if w.G().State == "changed" {
		t.Error("undo should revert state")
	}
	w.Redo()
	if w.G().State != "changed" {
		t.Error("redo should restore state")
	}
}

func TestGraphWidgetBacktrack(t *testing.T) {
	gs := StandardGraph([]string{"s"}, nil)
	w := NewGraphWidget(gs)
	w.Checkpoint(true) // backtrack point
	w.G().State = "s1"
	w.Checkpoint(false)
	w.G().State = "s2"
	w.Backtrack()
	if w.G().State == "s2" {
		t.Error("backtrack should revert past s2")
	}
}

func TestGraphWidgetGetNodeActions(t *testing.T) {
	gs := StandardGraph([]string{"s"}, nil)
	w := NewGraphWidget(gs)
	actions := w.GetNodeActions("n1", "left")
	if len(actions) == 0 {
		t.Error("expected node actions for left click")
	}
	actions = w.GetNodeActions("n1", "right")
	if actions != nil {
		t.Error("expected nil for right click")
	}
}

func TestGraphWidgetGetEdgeActions(t *testing.T) {
	gs := StandardGraph([]string{"s"}, nil)
	w := NewGraphWidget(gs)
	actions := w.GetEdgeActions("left")
	if len(actions) != 3 {
		t.Errorf("expected 3 edge actions, got %d", len(actions))
	}
}

func TestGraphWidgetSelectNode(t *testing.T) {
	gs := StandardGraph([]string{"s"}, nil)
	w := NewGraphWidget(gs)
	w.SelectNode("n1", true)
	if !w.NodeSelection["n1"] {
		t.Error("n1 should be selected")
	}
	w.SelectNode("n1", false)
	if w.NodeSelection["n1"] {
		t.Error("n1 should be deselected")
	}
}

func TestGraphWidgetClearSelection(t *testing.T) {
	gs := StandardGraph([]string{"s"}, nil)
	w := NewGraphWidget(gs)
	w.SelectNode("n1", true)
	w.SelectEdge("e1", true)
	w.ClearElemSelection()
	if len(w.NodeSelection) != 0 || len(w.EdgeSelection) != 0 {
		t.Error("selections should be cleared")
	}
}

func TestGraphWidgetShowRelation(t *testing.T) {
	gs := StandardGraph([]string{"s"}, nil)
	w := NewGraphWidget(gs)
	c := &Concept{Name: "rel1"}
	w.ShowRelation(c, "+", true, false)
	if !w.G().Checks.EdgeVisible("rel1", EdgeDisplayAllToAll) {
		t.Error("rel1 all_to_all should be visible after ShowRelation '+'")
	}
	w.ShowRelation(c, "-", true, false)
	if !w.G().Checks.EdgeVisible("rel1", EdgeDisplayNoneToNone) {
		t.Error("rel1 none_to_none should be visible after ShowRelation '-'")
	}
	w.ShowRelation(c, "T", true, false)
	if !w.G().Checks.EdgeVisible("rel1", EdgeDisplayTransitive) {
		t.Error("rel1 transitive should be visible after ShowRelation 'T'")
	}
}

func TestGraphWidgetClearEdges(t *testing.T) {
	gs := StandardGraph([]string{"s"}, nil)
	w := NewGraphWidget(gs)
	w.G().Checks.SetEdgeCheckbox("r1", EdgeDisplayAllToAll, true)
	w.ClearEdges()
	if w.G().Checks.EdgeVisible("r1", EdgeDisplayAllToAll) {
		t.Error("r1 should not be visible after ClearEdges")
	}
}

func TestGraphWidgetApplyStructureRenaming(t *testing.T) {
	gs := StandardGraph([]string{"s"}, nil)
	w := NewGraphWidget(gs)
	w.StructureRenaming["old_name"] = "new_name"
	result := w.ApplyStructureRenaming("the old_name is here")
	if result != "the new_name is here" {
		t.Errorf("expected renaming, got %q", result)
	}
}

// --- ExtensionPoint tests ---

func TestExtensionPointRegisterAndInvoke(t *testing.T) {
	ep := NewExtensionPoint("test")
	called := false
	ep.Register(func(ctx interface{}, args ...interface{}) ([]ExtensionAction, error) {
		called = true
		return []ExtensionAction{{Label: "test_action"}}, nil
	})
	if ep.Len() != 1 {
		t.Errorf("expected 1 callback, got %d", ep.Len())
	}
	actions, errs := ep.Invoke(nil)
	if !called {
		t.Error("callback was not called")
	}
	if len(errs) != 0 {
		t.Errorf("expected no errors, got %d", len(errs))
	}
	if len(actions) != 1 || actions[0].Label != "test_action" {
		t.Error("unexpected action result")
	}
}

func TestExtensionPointAction(t *testing.T) {
	ep := NewExtensionPoint("test")
	actionCalled := false
	ep.Action("my action", func(args ...interface{}) error {
		actionCalled = true
		return nil
	})
	actions, _ := ep.Invoke(nil)
	if len(actions) != 1 || actions[0].Label != "my action" {
		t.Error("Action registration failed")
	}
	if actions[0].Callback != nil {
		_ = actions[0].Callback()
		if !actionCalled {
			t.Error("action callback not invoked")
		}
	}
}

func TestExtensionPointUnregister(t *testing.T) {
	ep := NewExtensionPoint("test")
	ep.Register(func(ctx interface{}, args ...interface{}) ([]ExtensionAction, error) {
		return nil, nil
	})
	if ep.Len() != 1 {
		t.Fatal("expected 1 callback")
	}
	err := ep.Unregister(0)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if ep.Len() != 0 {
		t.Error("expected 0 callbacks after unregister")
	}
}

func TestExtensionPointUnregisterOutOfRange(t *testing.T) {
	ep := NewExtensionPoint("test")
	if err := ep.Unregister(5); err == nil {
		t.Error("expected error for out of range index")
	}
}

func TestArgNodeActionsInitRegistered(t *testing.T) {
	// The init() function should have registered 2 default callbacks.
	cfg := NewExtConfig()
	if cfg.ArgNodeActions.Len() < 2 {
		t.Errorf("expected at least 2 default arg_node_actions callbacks, got %d", cfg.ArgNodeActions.Len())
	}
}

func TestGoalNodeActionsEmpty(t *testing.T) {
	cfg := NewExtConfig()
	if cfg.GoalNodeActions.Len() != 0 {
		t.Errorf("expected 0 goal_node_actions callbacks, got %d", cfg.GoalNodeActions.Len())
	}
}

// --- CTI UI tests ---

func TestNewCTIAnalysisGraphUI(t *testing.T) {
	ui := NewCTIAnalysisGraphUI(nil)
	if ui == nil {
		t.Fatal("NewCTIAnalysisGraphUI returned nil")
	}
	if ui.HaveCTI {
		t.Error("should not have CTI initially")
	}
}

func TestCTIMenus(t *testing.T) {
	ui := NewCTIAnalysisGraphUI(nil)
	menus := ui.CTIMenus()
	if len(menus) != 2 {
		t.Fatalf("expected 2 CTI menus, got %d", len(menus))
	}
	if menus[1].Label != "Invariant" {
		t.Errorf("expected Invariant menu, got %q", menus[1].Label)
	}
}

func TestCTIWeaken(t *testing.T) {
	ui := NewCTIAnalysisGraphUI(nil)
	c1 := goivy.NewClauses([]goivy.Expr{goivy.True}, nil, nil)
	c2 := goivy.NewClauses([]goivy.Expr{goivy.False}, nil, nil)
	c3 := goivy.NewClauses([]goivy.Expr{goivy.True}, nil, nil)
	ui.Conjectures = []*goivy.Clauses{c1, c2, c3}
	removed, err := ui.Weaken([]int{1})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(removed) != 1 || removed[0] != c2 {
		t.Errorf("expected c2 removed, got %v", removed)
	}
	if len(ui.Conjectures) != 2 {
		t.Errorf("expected 2 conjectures remaining, got %d", len(ui.Conjectures))
	}
}

func TestCTIWeakenEmpty(t *testing.T) {
	ui := NewCTIAnalysisGraphUI(nil)
	_, err := ui.Weaken(nil)
	if err == nil {
		t.Error("expected error for empty indices")
	}
}

func TestCTISaveConjectures(t *testing.T) {
	ui := NewCTIAnalysisGraphUI(nil)
	c1 := goivy.NewClauses([]goivy.Expr{goivy.True}, nil, nil)
	c2 := goivy.NewClauses([]goivy.Expr{goivy.False}, nil, nil)
	ui.Conjectures = []*goivy.Clauses{c1, c2}
	result := ui.SaveConjectures()
	if !strings.Contains(result, "invariant") {
		t.Error("save should contain 'invariant'")
	}
	if !strings.Contains(result, "# conjectures") {
		t.Error("save should contain '# conjectures' header")
	}
}

func TestWriteConjecture(t *testing.T) {
	s := WriteConjecture("mylab", "p(X)")
	if s != "invariant [mylab] p(X)\n" {
		t.Errorf("unexpected: %q", s)
	}
	s = WriteConjecture("", "p(X)")
	if s != "invariant p(X)\n" {
		t.Errorf("unexpected: %q", s)
	}
}

func TestConceptGraphUIMenus(t *testing.T) {
	menus := ConceptGraphUIMenus()
	if len(menus) != 2 {
		t.Fatalf("expected 2 menus, got %d", len(menus))
	}
	if menus[0].Label != "Conjecture" {
		t.Errorf("expected Conjecture menu, got %q", menus[0].Label)
	}
}

// --- EventTraceViewer tests ---

func TestEventTraceViewerNewSheet(t *testing.T) {
	v := NewEventTraceViewer()
	evs := []*TraceEvent{
		NewTraceEvent("event1"),
		NewTraceEvent("event2"),
	}
	name := v.NewSheet(evs)
	if name == "" {
		t.Error("NewSheet returned empty name")
	}
	sheet := v.GetSheet(name)
	if sheet == nil {
		t.Fatal("sheet not found")
	}
	if len(sheet.Events) != 2 {
		t.Errorf("expected 2 events, got %d", len(sheet.Events))
	}
}

func TestEventTraceViewerLookup(t *testing.T) {
	evs := []*TraceEvent{
		NewTraceEvent("top"),
	}
	sub := NewTraceEvent("sub")
	evs[0].AddSub(sub)
	subsub := NewTraceEvent("subsub")
	sub.AddSub(subsub)

	found := LookupEvent(evs, "0")
	if found == nil || found.Text != "top" {
		t.Error("lookup 0 failed")
	}
	found = LookupEvent(evs, "0/0")
	if found == nil || found.Text != "sub" {
		t.Error("lookup 0/0 failed")
	}
	found = LookupEvent(evs, "0/0/0")
	if found == nil || found.Text != "subsub" {
		t.Error("lookup 0/0/0 failed")
	}
	found = LookupEvent(evs, "99")
	if found != nil {
		t.Error("lookup 99 should return nil")
	}
}

func TestFilterEvents(t *testing.T) {
	evs := []*TraceEvent{
		NewTraceEvent("hello(world)"),
		NewTraceEvent("foo(bar)"),
	}
	evs[0].AddSub(NewTraceEvent("hello(nested)"))
	result := FilterEvents(evs, "hello")
	if len(result) != 2 {
		t.Errorf("expected 2 matching events, got %d", len(result))
	}
}

func TestFilterEventsUsesPythonEventPatternSemantics(t *testing.T) {
	evs := []*TraceEvent{
		NewTraceEvent("execute_action(foo,foo)"),
		NewTraceEvent("execute_action(foo,bar)"),
		NewTraceEvent("preexecute_action(foo,foo)"),
	}
	result := FilterEvents(evs, "execute_action($x,$x)")
	if len(result) != 1 || result[0].Text != "execute_action(foo,foo)" {
		t.Fatalf("repeated variable pattern matched %v, want only execute_action(foo,foo)", traceEventTexts(result))
	}

	result = FilterEvents(evs, "execute")
	if len(result) != 2 {
		t.Fatalf("prefix pattern matched %v, want the two execute_action events", traceEventTexts(result))
	}

	result = FilterEvents(evs, "cute")
	if len(result) != 0 {
		t.Fatalf("substring pattern matched %v, want none", traceEventTexts(result))
	}
}

func TestEventAppPatternRequiresActualApp(t *testing.T) {
	evs := []*TraceEvent{
		NewTraceEvent("call(a)"),
		NewTraceEvent("call(f(b))"),
	}

	result := FilterEvents(evs, "call(*(b))")
	if len(result) != 1 || result[0].Text != "call(f(b))" {
		t.Fatalf("app wildcard pattern matched %v, want only call(f(b))", traceEventTexts(result))
	}

	result = FilterEvents(evs, "call(*)")
	if len(result) != 2 {
		t.Fatalf("symbol wildcard pattern matched %v, want both events", traceEventTexts(result))
	}
}

func TestFindEvent(t *testing.T) {
	evs := []*TraceEvent{
		NewTraceEvent("first"),
		NewTraceEvent("target"),
		NewTraceEvent("last"),
	}
	ev, addr := FindEvent(evs, "target", false)
	if ev == nil || ev.Text != "target" {
		t.Error("FindEvent forward failed")
	}
	if addr != "1" {
		t.Errorf("expected addr '1', got %q", addr)
	}

	ev, addr = FindEvent(evs, "target", true)
	if ev == nil || ev.Text != "target" {
		t.Error("FindEvent reverse failed")
	}
}

func TestFindEventFromRespectsPythonAnchorTraversal(t *testing.T) {
	evs := []*TraceEvent{
		NewTraceEvent("a"),
		NewTraceEvent("b"),
		NewTraceEvent("c"),
	}

	ev, addr := FindEventFrom(evs, "*", false, "1")
	if ev == nil || ev.Text != "c" || addr != "2" {
		t.Fatalf("forward from anchor 1 = (%v,%q), want (c,2)", ev, addr)
	}

	ev, addr = FindEventFrom(evs, "*", true, "1")
	if ev == nil || ev.Text != "a" || addr != "0" {
		t.Fatalf("reverse from anchor 1 = (%v,%q), want (a,0)", ev, addr)
	}
}

func TestSessionEventTraceActions(t *testing.T) {
	s := NewSession(goivy.NewConfig(), "events")
	s.EventViewer = NewEventTraceViewer()
	sheetID := s.EventViewer.NewSheet([]*TraceEvent{
		NewTraceEvent("call(a,a)"),
		NewTraceEvent("call(a,b)"),
		NewTraceEvent("done"),
	})

	filtered, err := s.ExecuteAction("events_filter", map[string]interface{}{
		"sheet_id": sheetID,
		"pattern":  "call($x,$x)",
	})
	if err != nil {
		t.Fatalf("events_filter: %v", err)
	}
	events, ok := filtered["events"].([]*TraceEvent)
	if !ok || len(events) != 1 || events[0].Text != "call(a,a)" {
		t.Fatalf("filtered events = %#v, want only call(a,a)", filtered["events"])
	}

	found, err := s.ExecuteAction("events_find", map[string]interface{}{
		"sheet_id": sheetID,
		"pattern":  "*",
		"reverse":  true,
		"anchor":   "1",
	})
	if err != nil {
		t.Fatalf("events_find: %v", err)
	}
	if found["address"] != "0" {
		t.Fatalf("reverse find address = %v, want 0", found["address"])
	}
}

func TestSessionEventTraceActionsRejectMalformedPatterns(t *testing.T) {
	s := NewSession(goivy.NewConfig(), "events")
	s.EventViewer = NewEventTraceViewer()
	sheetID := s.EventViewer.NewSheet([]*TraceEvent{
		NewTraceEvent("call(a)"),
	})

	if _, err := s.ExecuteAction("events_filter", map[string]interface{}{
		"sheet_id": sheetID,
		"pattern":  "call(",
	}); err == nil {
		t.Fatalf("events_filter malformed pattern returned nil error")
	}

	if _, err := s.ExecuteAction("events_find", map[string]interface{}{
		"sheet_id": sheetID,
		"pattern":  "call(",
	}); err == nil {
		t.Fatalf("events_find malformed pattern returned nil error")
	}
}

func TestSessionEventPatternListRejectsMalformedPatterns(t *testing.T) {
	s := NewSession(goivy.NewConfig(), "events")
	s.EventViewer = NewEventTraceViewer()

	if _, err := s.ExecuteAction("events_add_pattern", map[string]interface{}{
		"pattern": "call(",
	}); err == nil {
		t.Fatalf("events_add_pattern malformed pattern returned nil error")
	}
	if len(s.EventViewer.Patterns) != 0 {
		t.Fatalf("malformed add changed patterns to %#v", s.EventViewer.Patterns)
	}

	if _, err := s.ExecuteAction("events_load_patterns", map[string]interface{}{
		"patterns": "call(a)\ncall(\n",
	}); err == nil {
		t.Fatalf("events_load_patterns malformed pattern returned nil error")
	}
	if len(s.EventViewer.Patterns) != 0 {
		t.Fatalf("malformed load changed patterns to %#v", s.EventViewer.Patterns)
	}

	result, err := s.ExecuteAction("events_add_pattern", map[string]interface{}{
		"pattern": "call(a)",
	})
	if err != nil {
		t.Fatalf("events_add_pattern valid pattern: %v", err)
	}
	patterns, ok := result["patterns"].([]string)
	if !ok || len(patterns) != 1 || patterns[0] != "call(a)" {
		t.Fatalf("patterns = %#v, want [call(a)]", result["patterns"])
	}
}

func TestParseTraceEventsPreservesChildren(t *testing.T) {
	evs, err := ParseTraceEvents("root(a){child(b); other(c)}; done")
	if err != nil {
		t.Fatalf("ParseTraceEvents: %v", err)
	}
	if len(evs) != 2 || evs[0].Text != "root(a)" || evs[1].Text != "done" {
		t.Fatalf("events = %#v, want root(a) and done", traceEventTexts(evs))
	}
	if len(evs[0].Subs) != 2 || evs[0].Subs[0].Text != "child(b)" || evs[0].Subs[0].Address != "0/0" {
		t.Fatalf("children = %#v", evs[0].Subs)
	}
}

func TestTraceEventTextMustBeSingleEventForMatching(t *testing.T) {
	if matchesPattern(NewTraceEvent("call(a) other(b)"), "call(a)") {
		t.Fatalf("multi-event TraceEvent.Text matched as if only the first event existed")
	}
	if !matchesPattern(NewTraceEvent("call(a)"), "call(a)") {
		t.Fatalf("single-event TraceEvent.Text did not match")
	}
}

func TestSessionSaveStateIncludesAnalysisStateShape(t *testing.T) {
	s := NewSession(goivy.NewConfig(), "save-state")
	s.FilePath = "client.ivy"
	s.FileContent = "ivy source"
	s.EventViewer = NewEventTraceViewer()
	s.EventViewer.AddPattern("root(a)")
	s.EventViewer.NewSheet([]*TraceEvent{NewTraceEvent("root(a)")})
	by := s.SaveState()
	var state map[string]interface{}
	if err := json.Unmarshal(by, &state); err != nil {
		t.Fatalf("SaveState JSON: %v", err)
	}
	if state["analysis_state_format"] != "ivyweb-json" {
		t.Fatalf("analysis_state_format = %v", state["analysis_state_format"])
	}
	if state["python_a2g_equivalent"] != false {
		t.Fatalf("python_a2g_equivalent = %v, want false", state["python_a2g_equivalent"])
	}
	if state["fileName"] != "client.ivy" || state["filePath"] != "client.ivy" || state["fileContent"] != "ivy source" {
		t.Fatalf("file fields = (%#v,%#v,%#v), want browser canonical names", state["fileName"], state["filePath"], state["fileContent"])
	}
	if _, ok := state["event_viewer"]; ok {
		t.Fatalf("SaveState should embed event sheets in canonical sheets, not event_viewer: %#v", state["event_viewer"])
	}
	sheets, ok := state["sheets"].([]interface{})
	if !ok || len(sheets) != 2 {
		t.Fatalf("sheets missing: %#v", state["sheets"])
	}
	eventSheet, ok := sheets[1].(map[string]interface{})
	if !ok || eventSheet["type"] != "events" {
		t.Fatalf("event sheet missing from canonical sheets: %#v", sheets)
	}
	if got := eventSheet["patterns"].([]interface{}); len(got) != 1 || got[0] != "root(a)" {
		t.Fatalf("event sheet patterns = %#v, want [root(a)]", eventSheet["patterns"])
	}
}

func traceEventTexts(evs []*TraceEvent) []string {
	var texts []string
	for _, ev := range evs {
		texts = append(texts, ev.Text)
	}
	return texts
}

func TestFormatEvent(t *testing.T) {
	if FormatEvent(nil) != "" {
		t.Error("FormatEvent(nil) should be empty")
	}
	ev := NewTraceEvent("hello")
	if FormatEvent(ev) != "hello" {
		t.Error("FormatEvent returned wrong text")
	}
}

func TestFormatTrace(t *testing.T) {
	evs := []*TraceEvent{
		NewTraceEvent("top"),
	}
	evs[0].AddSub(NewTraceEvent("sub"))
	result := FormatTrace(evs)
	if !strings.Contains(result, "top") || !strings.Contains(result, "  sub") {
		t.Errorf("FormatTrace unexpected output: %q", result)
	}
}

func TestFormatTraceDisplayShowsPythonStyleDetailsAndCompactCalls(t *testing.T) {
	root := NewTraceEvent("connect(c0)")
	root.Kind = "env_call"
	root.Line = "model.ivy:12"
	root.StateKey = "s0"
	root.State = map[string]string{"pc": "idle", "owner": "none"}
	child := NewTraceEvent("helper(c0)")
	child.Kind = "call"
	child.Line = "model.ivy:8"
	child.State = map[string]string{"owner": "c0"}
	root.AddSub(child)
	repeated := NewTraceEvent("connect(c0)")
	repeated.Kind = "env_call"
	repeated.StateKey = "s0"
	repeated.State = map[string]string{"pc": "idle", "owner": "none"}

	detailed := FormatTraceDisplay([]*TraceEvent{root, repeated}, TraceFormatOptions{Detailed: true})
	for _, want := range []string{
		"model.ivy:12\n",
		"connect(c0)",
		"{\n",
		"model.ivy:8\n",
		"helper(c0)",
		"[\n",
		"owner = none",
		"pc = idle",
		"--- the following repeats infinitely ---",
	} {
		if !strings.Contains(detailed, want) {
			t.Fatalf("detailed trace missing %q:\n%s", want, detailed)
		}
	}

	compact := FormatTraceDisplay([]*TraceEvent{root}, TraceFormatOptions{Detailed: false})
	if !strings.Contains(compact, "> connect(c0)") || !strings.Contains(compact, "  < helper(c0)") {
		t.Fatalf("compact trace did not format calls like Python:\n%s", compact)
	}
	if strings.Contains(compact, "model.ivy:12") || strings.Contains(compact, "[") {
		t.Fatalf("compact trace should omit detailed line/state blocks:\n%s", compact)
	}
}

func TestEventSheetResultCarriesSerializedTraceDisplay(t *testing.T) {
	s := NewSession(goivy.NewConfig(), "events-trace-display")
	result, err := s.ExecuteAction("events_new_sheet", map[string]interface{}{
		"events": []interface{}{
			map[string]interface{}{
				"text":      "step",
				"kind":      "env_call",
				"line":      "model.ivy:7",
				"state_key": "s0",
				"state": map[string]interface{}{
					"x": "0",
				},
			},
			map[string]interface{}{
				"text":      "step",
				"kind":      "env_call",
				"state_key": "s0",
			},
		},
	})
	if err != nil {
		t.Fatalf("events_new_sheet: %v", err)
	}
	if text, _ := result["trace_text"].(string); !strings.Contains(text, "> step") {
		t.Fatalf("trace_text = %q, want compact call text", text)
	}
	detailed, _ := result["trace_text_detailed"].(string)
	if !strings.Contains(detailed, "model.ivy:7") || !strings.Contains(detailed, "x = 0") || !strings.Contains(detailed, "repeats infinitely") {
		t.Fatalf("trace_text_detailed missing line/state/loop detail:\n%s", detailed)
	}
}

func TestEventTraceViewerPatterns(t *testing.T) {
	v := NewEventTraceViewer()
	v.AddPattern("pat1")
	v.AddPattern("pat2")
	if len(v.Patterns) != 2 {
		t.Errorf("expected 2 patterns, got %d", len(v.Patterns))
	}
	saved := v.SavePatterns()
	if !strings.Contains(saved, "pat1") {
		t.Error("saved patterns should contain pat1")
	}

	v2 := NewEventTraceViewer()
	v2.LoadPatterns(saved)
	if len(v2.Patterns) != 2 {
		t.Errorf("loaded %d patterns, expected 2", len(v2.Patterns))
	}

	v.RemovePattern(0)
	if len(v.Patterns) != 1 || v.Patterns[0] != "pat2" {
		t.Error("RemovePattern failed")
	}

	v.ClearPatterns()
	if len(v.Patterns) != 0 {
		t.Error("ClearPatterns failed")
	}
}

// --- UI Util tests ---

func TestCenterWindow(t *testing.T) {
	x, y := CenterWindow(1920, 1080, 800, 600)
	if x != 560 || y != 240 {
		t.Errorf("expected (560, 240), got (%d, %d)", x, y)
	}
}

func TestCenterWindowOnWindow(t *testing.T) {
	x, y := CenterWindowOnWindow(100, 100, 800, 600, 400, 300)
	if x != 300 || y != 250 {
		t.Errorf("expected (300, 250), got (%d, %d)", x, y)
	}
}

func TestConvertToInt(t *testing.T) {
	v, err := ConvertToInt("42", nil, nil)
	if err != nil || v != 42 {
		t.Errorf("expected 42, got %d, err %v", v, err)
	}

	_, err = ConvertToInt("abc", nil, nil)
	if err == nil {
		t.Error("expected error for non-integer")
	}

	min := 10
	_, err = ConvertToInt("5", &min, nil)
	if err == nil {
		t.Error("expected error for below minimum")
	}

	max := 100
	_, err = ConvertToInt("200", nil, &max)
	if err == nil {
		t.Error("expected error for above maximum")
	}
}

func TestFileBrowserState(t *testing.T) {
	fb := NewFileBrowserState()
	fb.SetFile("test.ivy", "line1\nline2\nline3", 2)
	if fb.LineCount() != 3 {
		t.Errorf("expected 3 lines, got %d", fb.LineCount())
	}
	if fb.GetLine(2) != "line2" {
		t.Errorf("expected 'line2', got %q", fb.GetLine(2))
	}
	if fb.GetLine(0) != "" {
		t.Error("GetLine(0) should return empty")
	}
	if fb.GetLine(99) != "" {
		t.Error("GetLine(99) should return empty")
	}
	if fb.HighlightLine != 2 {
		t.Error("HighlightLine should be 2")
	}
}

func TestRunContext(t *testing.T) {
	var capturedErr error
	rc := NewRunContext(func(err error) {
		capturedErr = err
	})

	err := rc.Run(func() error {
		return nil
	})
	if err != nil || capturedErr != nil {
		t.Error("no error expected")
	}

	err = rc.Run(func() error {
		panic("test panic")
	})
	if err == nil {
		t.Error("expected error from panic")
	}
	if capturedErr == nil {
		t.Error("OnError should have been called")
	}
}

func TestBuildMenuBar(t *testing.T) {
	menus := []MenuDef{{Type: "menu", Label: "Test"}}
	mb := BuildMenuBar(menus)
	if len(mb.Menus) != 1 {
		t.Error("BuildMenuBar failed")
	}
}

func TestBrowserMenuDescriptors(t *testing.T) {
	menus := BuildBrowserMenuDescriptors()
	if len(menus.Arg) == 0 {
		t.Fatal("missing ARG menu descriptors")
	}
	if len(menus.Concept) == 0 {
		t.Fatal("missing concept menu descriptors")
	}
	var foundUndo bool
	for _, menu := range menus.Concept {
		if menu.Label != "Conjecture" {
			continue
		}
		for _, item := range menu.Items {
			if item.Action == "undo" {
				foundUndo = true
				if item.Dispatch != "action" {
					t.Fatalf("undo dispatch = %q, want action", item.Dispatch)
				}
				if !item.Enabled {
					t.Fatal("undo descriptor should be enabled")
				}
			}
		}
	}
	if !foundUndo {
		t.Fatal("concept Conjecture menu missing undo descriptor")
	}
}

func TestBrowserFileMenuDescriptorCommandsAreExplicit(t *testing.T) {
	menus := BuildBrowserMenuDescriptors()
	var fileMenu *MenuDef
	for i := range menus.Arg {
		if menus.Arg[i].Label == "File" {
			fileMenu = &menus.Arg[i]
			break
		}
	}
	if fileMenu == nil {
		t.Fatal("missing ARG File menu descriptor")
	}

	want := map[string]string{
		"save_model":          "Save",
		"save_analysis_state": "Save analysis state",
		"save_abstraction":    "Save abstraction",
		"remove_tab":          "Remove tab",
		"exit":                "Exit",
	}
	seen := make(map[string]string)
	for _, item := range fileMenu.Items {
		if item.Type == "separator" {
			continue
		}
		seen[item.Action] = item.Label
		if !item.Enabled {
			t.Fatalf("File menu action %q should be enabled", item.Action)
		}
		if item.Dispatch != "action" {
			t.Fatalf("File menu action %q dispatch = %q, want action", item.Action, item.Dispatch)
		}
	}
	for action, label := range want {
		if seen[action] != label {
			t.Fatalf("File menu action %q label = %q, want %q; all actions: %#v", action, seen[action], label, seen)
		}
	}
	if _, ok := seen["save"]; ok {
		t.Fatalf("File menu should not expose ambiguous legacy save action; actions: %#v", seen)
	}
}

// --- Show tests ---

func TestShowVerificationEmptyPath(t *testing.T) {
	cfg := goivy.NewConfig()
	_, err := ShowVerification(cfg, "")
	if err == nil {
		t.Error("expected error for empty path")
	}
}

func TestShowVerificationNonexistentFile(t *testing.T) {
	cfg := goivy.NewConfig()
	_, err := ShowVerification(cfg, "nonexistent_file_9999.ivy")
	if err == nil {
		t.Fatal("expected error for nonexistent file")
	}
	if !strings.Contains(err.Error(), "failed to read file") {
		t.Errorf("error should mention file read failure, got: %v", err)
	}
}

func TestShowVerificationInvalidContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.ivy")
	if err := os.WriteFile(path, []byte("@@@ not valid ivy @@@"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := goivy.NewConfig()
	_, err := ShowVerification(cfg, path)
	if err == nil {
		t.Error("expected error for invalid ivy content")
	}
	if !strings.Contains(err.Error(), "failed to compile file") {
		t.Errorf("error should mention compile failure, got: %v", err)
	}
}

func TestShowVerificationSuccess(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "client_server.ivy")
	if err := os.WriteFile(path, []byte(ivySample), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := goivy.NewConfig()
	sess, err := ShowVerification(cfg, path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sess == nil {
		t.Fatal("session is nil")
	}
	if sess.CompiledModule == nil {
		t.Error("CompiledModule should be non-nil")
	}
	if sess.CompiledSig == nil {
		t.Error("CompiledSig should be non-nil")
	}
	if sess.AG == nil {
		t.Error("AnalysisGraph should be non-nil")
	}
	if sess.AGUI == nil {
		t.Error("AGUI should be non-nil")
	}
	if sess.ConceptSess == nil {
		t.Error("ConceptSess should be non-nil")
	}
	if sess.SimpleSess == nil {
		t.Error("SimpleSess should be non-nil")
	}
	if sess.FileContent != string(ivySample) {
		t.Error("FileContent should match input")
	}
	if !cfg.IsolateCfg.ShowCompiled {
		t.Error("ShowCompiled should be true after ShowVerification")
	}
}

func TestLoadFileContentInvalidatesCachedModelStateBeforeCompile(t *testing.T) {
	sess := NewSession(goivy.NewConfig(), "test-invalidate-on-edit")
	if err := sess.LoadFileContent("valid.ivy", []byte(ivySample)); err != nil {
		t.Fatalf("initial LoadFileContent: %v", err)
	}
	if sess.CompiledModule == nil || sess.AG == nil || sess.AGUI == nil || sess.CTIUI == nil {
		t.Fatalf("expected valid load to populate cached model state")
	}

	err := sess.LoadFileContent("broken.ivy", []byte("type client\nthis is not ivy syntax @@@\n"))
	if err == nil {
		t.Fatal("expected compile error for broken source")
	}
	if sess.FileContent != "type client\nthis is not ivy syntax @@@\n" {
		t.Fatalf("FileContent should track the edited source, got %q", sess.FileContent)
	}
	if sess.CompiledModule != nil || sess.CompiledSig != nil || sess.AG != nil || sess.AGUI != nil || sess.CTIUI != nil {
		t.Fatalf("cached model state survived failed reload: module=%v sig=%v ag=%v agui=%v cti=%v",
			sess.CompiledModule, sess.CompiledSig, sess.AG, sess.AGUI, sess.CTIUI)
	}
	if sess.SimpleSess == nil || sess.SimpleSess.Domain == nil {
		t.Fatal("SimpleSess should be reset to an empty session")
	}
	if len(sess.SimpleSess.Domain.Concepts) != 0 {
		t.Fatalf("SimpleSess domain should be empty after invalidation, got %d concepts", len(sess.SimpleSess.Domain.Concepts))
	}
}

func TestLoadFileContentResolvesIncludesRelativeToNamedSourceFile(t *testing.T) {
	dir := t.TempDir()
	includedPath := filepath.Join(dir, "sibling.ivy")
	if err := os.WriteFile(includedPath, []byte("#lang ivy1.7\ntype included\n"), 0644); err != nil {
		t.Fatalf("write included module: %v", err)
	}
	mainPath := filepath.Join(dir, "main.ivy")
	mainSource := "#lang ivy1.7\ninclude sibling\nrelation seen(X:included)\nafter init { seen(X) := false }\n"

	sess := NewSession(goivy.NewConfig(), "test-include-relative-to-named-source")
	if err := sess.LoadFileContent(mainPath, []byte(mainSource)); err != nil {
		t.Fatalf("LoadFileContent should resolve sibling include beside %s: %v", mainPath, err)
	}
	if sess.CompiledModule == nil {
		t.Fatal("CompiledModule should be non-nil")
	}
}

func TestShowVerificationFromTestVectors(t *testing.T) {
	path := filepath.Join("..", "test_vectors", "bmc_minimal.ivy")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("test vector not available: %v", err)
	}
	cfg := goivy.NewConfig()
	sess, err := ShowVerification(cfg, path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sess.CompiledModule == nil {
		t.Error("CompiledModule should be non-nil")
	}
	if sess.AG == nil {
		t.Error("AG should be non-nil")
	}
}

func TestShowVerificationNoHeader(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "noheader.ivy")
	src := "type t\nrelation r(X:t)\nafter init { r(X) := false }\n"
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := goivy.NewConfig()
	sess, err := ShowVerification(cfg, path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sess.CompiledModule == nil {
		t.Error("CompiledModule should be non-nil")
	}
}

func TestCheckModuleAndShowComponents(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.ivy")
	if err := os.WriteFile(path, []byte(ivySample), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := goivy.NewConfig()
	sess, err := ShowVerification(cfg, path)
	if err != nil {
		t.Fatalf("ShowVerification: %v", err)
	}

	srv, err := LaunchUI(cfg, sess, ":0")
	if err != nil {
		t.Fatalf("LaunchUI: %v", err)
	}
	if srv == nil {
		t.Fatal("server is nil")
	}
}

func TestLaunchUI(t *testing.T) {
	cfg := goivy.NewConfig()
	_, err := LaunchUI(cfg, nil, ":0")
	if err == nil {
		t.Error("expected error for nil session")
	}

	sess := NewSession(cfg, "test")
	srv, err := LaunchUI(cfg, sess, ":0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if srv == nil {
		t.Fatal("server is nil")
	}
}

// --- Proof stack tests ---

func loadProofTestSession(t *testing.T) *Session {
	t.Helper()
	cfg := goivy.NewConfig()
	s := NewSession(cfg, "test-proof")
	if err := s.LoadFileContent("test.ivy", []byte(ivySample)); err != nil {
		t.Fatalf("LoadFileContent: %v", err)
	}
	return s
}

func TestProofManagerCreatedAfterLoad(t *testing.T) {
	s := loadProofTestSession(t)
	if s.ProofMgr == nil {
		t.Fatal("ProofMgr should be non-nil after LoadFileContent")
	}
	if s.ProofMgr.Goals == nil {
		t.Fatal("ProofMgr.Goals should be non-nil")
	}
}

func TestProofStackPopulatedFromConjectures(t *testing.T) {
	s := loadProofTestSession(t)
	// ivySample has 1 conjecture: "conjecture link(X,Y) -> ~semaphore(Y)"
	ps := s.ProofStackData()
	if ps == nil {
		t.Fatal("ProofStackData() returned nil")
	}
	if len(ps.Goals) != 1 {
		t.Fatalf("expected 1 proof goal from 1 conjecture, got %d", len(ps.Goals))
	}
}

func TestProofStackDataNonNilAfterLoad(t *testing.T) {
	s := loadProofTestSession(t)
	ps := s.ProofStackData()
	if ps == nil {
		t.Fatal("ProofStackData() should not be nil")
	}
}

func TestProofStackRenderFromSync(t *testing.T) {
	s := loadProofTestSession(t)
	ps := s.ProofStackData()
	cy := RenderProofStack(ps)
	if cy == nil {
		t.Fatal("RenderProofStack returned nil")
	}
	// 1 conjecture → 1 goal node, no parent edges
	if len(cy.Elements) < 1 {
		t.Fatalf("expected at least 1 element, got %d", len(cy.Elements))
	}
}

func TestProofGoalActionView(t *testing.T) {
	s := loadProofTestSession(t)
	result, err := s.ProofGoalAction("goal_0", "view")
	if err != nil {
		t.Fatalf("view error: %v", err)
	}
	info, ok := result["info"]
	if !ok {
		t.Fatal("result should contain 'info' key")
	}
	infoStr, ok := info.(string)
	if !ok || infoStr == "" {
		t.Error("info should be a non-empty string with formula text")
	}
}

func TestProofGoalActionRefute(t *testing.T) {
	s := loadProofTestSession(t)
	ps := s.ProofStackData()
	initialCount := len(ps.Goals)
	if initialCount == 0 {
		t.Skip("no goals to refute")
	}

	result, err := s.ProofGoalAction("goal_0", "refute")
	if err != nil {
		t.Fatalf("refute error: %v", err)
	}
	if result["refuted"] != true {
		t.Error("expected refuted=true")
	}
	ps = s.ProofStackData()
	if len(ps.Goals) != initialCount-1 {
		t.Errorf("expected %d goals after refute, got %d", initialCount-1, len(ps.Goals))
	}
}

func TestProofGoalActionPushPop(t *testing.T) {
	s := loadProofTestSession(t)
	ps := s.ProofStackData()
	initialCount := len(ps.Goals)

	// Push a sub-goal from goal_0
	result, err := s.ProofGoalAction("goal_0", "push")
	if err != nil {
		t.Fatalf("push error: %v", err)
	}
	if _, ok := result["new_goal_id"]; !ok {
		t.Error("push result should contain new_goal_id")
	}
	ps = s.ProofStackData()
	if len(ps.Goals) != initialCount+1 {
		t.Errorf("expected %d goals after push, got %d", initialCount+1, len(ps.Goals))
	}

	// Pop the top goal
	result, err = s.ProofGoalAction("", "pop")
	if err != nil {
		t.Fatalf("pop error: %v", err)
	}
	if _, ok := result["popped_id"]; !ok {
		t.Error("pop result should contain popped_id")
	}
	ps = s.ProofStackData()
	if len(ps.Goals) != initialCount {
		t.Errorf("expected %d goals after pop, got %d", initialCount, len(ps.Goals))
	}
}

func TestEmptyModuleEmptyProofStack(t *testing.T) {
	cfg := goivy.NewConfig()
	s := NewSession(cfg, "test-empty")
	src := "type t\nrelation r(X:t)\nafter init { r(X) := false }\n"
	if err := s.LoadFileContent("empty.ivy", []byte(src)); err != nil {
		t.Fatalf("LoadFileContent: %v", err)
	}
	ps := s.ProofStackData()
	if ps == nil {
		t.Fatal("ProofStackData() should not be nil even with no conjectures")
	}
	if len(ps.Goals) != 0 {
		t.Errorf("expected 0 goals for module with no conjectures, got %d", len(ps.Goals))
	}
}

func TestProofGoalParentRelationships(t *testing.T) {
	s := loadProofTestSession(t)
	// Push a second goal to create a parent relationship
	s.ProofGoalAction("goal_0", "push")
	ps := s.ProofStackData()
	if len(ps.Goals) < 2 {
		t.Fatalf("expected at least 2 goals, got %d", len(ps.Goals))
	}
	// The pushed goal should have the previous top as parent
	lastGoal := ps.Goals[len(ps.Goals)-1]
	if lastGoal.ParentID < 0 {
		t.Errorf("pushed goal should have a parent, got ParentID=%d", lastGoal.ParentID)
	}
}

func TestGetProofNonEmptyJSON(t *testing.T) {
	cfg := goivy.NewConfig()
	be := NewGoBackend(cfg)
	defer be.Close()

	byNew, err := be.NewSession(cfg)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	// Extract session ID
	var resp map[string]string
	if err := json.Unmarshal(byNew, &resp); err != nil {
		t.Fatalf("unmarshal session: %v", err)
	}
	sid := resp["session_id"]

	_, err = be.Load(sid, "test.ivy", []byte(ivySample), "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	data, err := be.GetProof(sid)
	if err != nil {
		t.Fatalf("GetProof: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("GetProof returned empty data")
	}
	// Should contain at least 1 element (the conjecture goal)
	if !strings.Contains(string(data), "elements") {
		t.Error("GetProof JSON should contain 'elements' key")
	}
}

// --- Fuzz tests ---

func FuzzConvertToInt(f *testing.F) {
	f.Add("42")
	f.Add("0")
	f.Add("-1")
	f.Add("abc")
	f.Add("")
	f.Add("99999999999999999999")
	f.Fuzz(func(t *testing.T, s string) {
		v, err := ConvertToInt(s, nil, nil)
		if err == nil {
			// If no error, should be a valid int.
			if s == "" {
				t.Error("empty string should fail")
			}
			_ = v
		}
	})
}

func FuzzFilterEvents(f *testing.F) {
	f.Add("hello")
	f.Add("")
	f.Add(".*")
	f.Add("a very long pattern that probably matches nothing")
	f.Fuzz(func(t *testing.T, pattern string) {
		evs := []*TraceEvent{
			NewTraceEvent("hello world"),
			NewTraceEvent("test event"),
		}
		// Should not panic.
		_ = FilterEvents(evs, pattern)
	})
}
