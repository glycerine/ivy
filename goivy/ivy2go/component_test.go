package ivy2go

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the CLI compilation path, including isolate creation. The input
// satisfying require must reach the failing assertion, never be filtered out.
func TestComponentObligations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "probe.ivy")
	if err := os.WriteFile(path, []byte(`#lang ivy1.7
action probe(x:bool) = {
    require x;
    assert false
}
export probe
`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"class", "gen", "test"} {
		t.Run(target, func(t *testing.T) {
			out, err := CompileAndGenerate(path, map[string]string{"target": target}, Config{})
			if err != nil {
				t.Fatal(err)
			}
			actions := out.Files["actions.go"]
			if !strings.Contains(actions, "ivyAssume(x,") || !strings.Contains(actions, "ivyAssert(false,") {
				t.Error("require must remain an input guard and assert must remain a component obligation")
			}
			if target != "class" {
				// The empty disjunction denotes false, so this is x AND NOT false.
				if !strings.Contains(actions, "preFmla := &goivy.LogicAnd{Terms: []goivy.Expr{__in0, &goivy.LogicNot{Body: &goivy.LogicOr{Terms: []goivy.Expr{}}}}}") {
					t.Errorf("expected only the entry guard in the solver query:\n%s", actions)
				}
			}
		})
	}
}

func TestComponentExhaustion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "once.ivy")
	if err := os.WriteFile(path, []byte(`#lang ivy1.7
individual taken : bool
after init {taken := false}
action acquire(x:bool,y:bool) = {
    require ~taken;
    require x ~= y;
    taken := true;
    assert taken
}
export acquire
`), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := CompileAndGenerate(path, map[string]string{"target": "test"}, Config{})
	if err != nil {
		t.Fatal(err)
	}
	main := out.Files["main.go"]
	for _, want := range []string{"disabled[idx] = true", "clear(disabled)", "test_exhausted"} {
		if !strings.Contains(main, want) {
			t.Errorf("missing terminal-state handling %q", want)
		}
	}
	actions := out.Files["actions.go"]
	if !strings.Contains(actions, "goivy.NewConst(\"taken\", goivy.Boolean)") || !strings.Contains(actions, "T1: __in0, T2: __in1") {
		t.Error("missing state or argument guard")
	}
	if strings.Contains(actions, "modelResult, _ =") {
		t.Error("solver errors silently discarded as unsatisfiable")
	}
}

func TestComponentInputConstraints(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gate.ivy")
	if err := os.WriteFile(path, []byte(`#lang ivy1.7
individual full : bool
after init {full := false}
action put(x:bool,y:bool) = {
    require ~full;
    require y = x;
    full := true;
    assert false
}
export put
`), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := CompileAndGenerate(path, map[string]string{"target": "gen", "package": "oracle"}, Config{})
	if err != nil {
		t.Fatal(err)
	}
	_, api, found := strings.Cut(out.Files["actions.go"], "func IvyInputConstraints(")
	if !found {
		t.Fatal("missing generator input constraints")
	}
	for _, part := range []string{`case "ExtPut":`, `goivy.NewConst("full", goivy.Boolean)`, `T1: __in1, T2: __in0`, `[]*goivy.Const{__in0, __in1}`} {
		if !strings.Contains(api, part) {
			t.Errorf("missing %q in %s", part, api)
		}
	}
}
