package goivy

import (
	"encoding/json"
	"strings"
	"testing"
)

type pythonARGSetupActionErrorResult struct {
	Errored bool     `json:"errored"`
	Type    string   `json:"type"`
	Message string   `json:"message"`
	Actions []string `json:"actions"`
}

func TestCheckerReportsInvalidStateAssertion(t *testing.T) {
	const header = "#lang ivy1.6\nrelation p\nassert checkpoint -> "
	const file = "state_assertion.ivy"
	if err := StartSourceWithConfig(file, header+"missing\n", NewConfig()); err == nil ||
		!strings.Contains(err.Error(), file+": line 3: error: unknown symbol: missing") {
		t.Fatalf("invalid state assertion: %v", err)
	}
	if err := StartSourceWithConfig(file, header+"p\n", NewConfig()); err != nil {
		t.Fatal(err)
	}
}

func TestCheckerValidatesAttributeDeclarations(t *testing.T) {
	for _, version := range []string{"1.6", "1.7", "1.8"} {
		header := "#lang ivy" + version + "\n"
		for _, tc := range []struct{ declaration, message string }{
			{"attribute chek = true", `"chek" does not name a defined attribute`},
			{"attribute absent.check = true", `"absent" does not name an action, object or type`},
			{"attribute complete = bogus", `"bogus" is not a known logic`},
		} {
			t.Run(version+"/"+tc.declaration, func(t *testing.T) {
				err := StartSourceWithConfig("attribute.ivy", header+tc.declaration+"\n", NewConfig())
				if err == nil || !strings.Contains(err.Error(), "line 2: error: "+tc.message) {
					t.Fatalf("got %v", err)
				}
			})
		}
		source := header + "type t\nrelation p\naction step = {}\nattribute t.radix = \"16\"\n" +
			"attribute p.test = true\nattribute step.weight = \"3.0\"\nattribute complete = qf\n"
		mod, err := IvyFromString(source)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"t.radix", "p.test", "step.weight", "complete"} {
			if _, ok := mod.Attributes.Get2(name); !ok {
				t.Errorf("Ivy %s: missing attribute %q", version, name)
			}
		}
	}
}

func TestARGSetupActionCompileErrorsDoNotRegisterFallbackLikePython(t *testing.T) {
	cmd := pythonIvyCommandForTest(t, "-O", "-c", `
import json
from ivy import ivy_actions as act
from ivy import ivy_ast as ia
from ivy import ivy_compiler as ic
from ivy import ivy_module as im
from ivy import ivy_utils as iu

m = im.Module()
loc = iu.LocationTuple(('test.ivy', 1))
body = act.CallAction(ia.Atom('missing'))
body.lineno = loc
adef = ia.ActionDef(ia.Atom('bad'), body)
adef.lineno = loc

try:
    with m:
        with ic.TopContext({}):
            ic.IvyARGSetup(m).action(adef)
    res = {"errored": False, "type": "", "message": "", "actions": sorted(m.actions.keys())}
except Exception as err:
    res = {"errored": True, "type": type(err).__name__, "message": str(err), "actions": sorted(m.actions.keys())}

print(json.dumps(res, sort_keys=True))
`)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python ARGSetup action-error oracle failed: %v\n%s", err, out)
	}
	var want pythonARGSetupActionErrorResult
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatalf("decode python ARGSetup action-error oracle %q: %v", out, err)
	}
	if !want.Errored || want.Type != "IvyError" || !strings.Contains(want.Message, "unknown symbol: missing") || len(want.Actions) != 0 {
		t.Fatalf("python ARGSetup action-error oracle changed: %+v", want)
	}

	cfg := NewAstConfig()
	c := newTestCompiler()
	body := cfg.NewCallAction(cfg.NewAtom("missing"))
	body.SetLineno(Location{Filename: "test.ivy", Line: 1})
	adef := cfg.NewActionDef(cfg.NewAtom("bad"), body, nil, nil)
	adef.SetLineno(Location{Filename: "test.ivy", Line: 1})
	decl := cfg.NewActionDecl(adef)

	c.TopCtx = &TopContext{Actions: map[string]*ActionInfo{}}
	err = NewARGSetup(c).ProcessDecls([]Node{decl})
	if err == nil {
		t.Fatal("ARGSetup.ProcessDecls swallowed action compile error; Python raised IvyError")
	}
	if !strings.Contains(err.Error(), "unknown symbol: missing") {
		t.Fatalf("ARGSetup.ProcessDecls propagated wrong error\nwant substring %q\ngot: %v", "unknown symbol: missing", err)
	}
	if _, ok := c.Module.Actions.Get2("bad"); ok {
		t.Fatal("ARGSetup registered fallback action bad after compile failure; Python leaves module.actions empty")
	}
}
