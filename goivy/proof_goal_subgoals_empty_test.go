package goivy

import "testing"

func TestGoalSubgoalsComparesSchemaDeclarations(t *testing.T) {
	cfg := NewAstConfig()
	p, q := NewConst("p", Boolean), NewConst("q", Boolean)
	item, other := &UninterpretedSort{Name: "item"}, &UninterpretedSort{Name: "other"}
	a := NewConst("a", item)
	decl := cfg.NewConstantDecl(cfg.NewCompiledNode(a))
	for _, tc := range []struct {
		name                string
		required, available Node
		want                int
	}{
		{"different symbol", decl, cfg.NewConstantDecl(NewConst("b", item)), 1},
		{"different symbol sort", decl, cfg.NewConstantDecl(NewConst("a", other)), 1},
		{"different sort declaration", cfg.NewCompiledNode(item), other, 1},
		{"different declaration kind", decl, item, 1},
		{"fresh declaration", cfg.NewFreshConstantDecl(a), decl, 1},
		{"equivalent symbol", decl, cfg.NewConstantDecl(NewConst("a", &UninterpretedSort{Name: "item"})), 0},
		{"equivalent sort", cfg.NewCompiledNode(item), &UninterpretedSort{Name: "item"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			required := cfg.NewLabeledFormula(cfg.NewAtom("required"), cfg.NewSchemaBody(tc.required, q))
			available := cfg.NewLabeledFormula(cfg.NewAtom("available"), cfg.NewSchemaBody(tc.available, q))
			schema := cfg.NewLabeledFormula(cfg.NewAtom("s"), cfg.NewSchemaBody(required, p))
			goal := cfg.NewLabeledFormula(cfg.NewAtom("g"), cfg.NewSchemaBody(available, p))
			got, err := GoalSubgoals(cfg, schema, goal, Location{})
			if err != nil || len(got) != tc.want {
				t.Fatalf("got %d subgoals, %v; want %d", len(got), err, tc.want)
			}
		})
	}
}

func TestCompiledSchemaDeclarationsReachProofContext(t *testing.T) {
	c := newTestCompiler()
	cfg := c.Module.Cfg.AstCfg
	sig := NewSig()
	sortName := cfg.NewSymbol("item", nil)
	sortPrem, err := c.CompileSchemaPremWithSig(cfg.NewTypeDef(sortName, nil), sig)
	if err != nil {
		t.Fatal(err)
	}
	constPrem, err := c.CompileSchemaPremWithSig(cfg.NewConstantDecl(cfg.NewSymbol("a", sortName)), sig)
	if err != nil {
		t.Fatal(err)
	}
	schema := cfg.NewLabeledFormula(cfg.NewAtom("s"), cfg.NewSchemaBody(sortPrem, constPrem, True))
	goal := cfg.NewLabeledFormula(cfg.NewAtom("g"), True)
	got := GetUnprovidedDefns(schema, goal)
	if len(got) != 2 || got[0] != sortPrem || got[1] != constPrem {
		t.Errorf("missing declarations = %v, want compiled type item and individual a", got)
	}
	if got := GetUnprovidedDefns(schema, schema); len(got) != 0 {
		t.Errorf("already-provided declarations were added again: %v", got)
	}
	local := temporalProofModule(c.Module, schema, nil)
	if len(local.Params) != 1 || !local.Params[0].Equal(NewConst("a", sig.Sorts.Get("item"))) {
		t.Errorf("local proof parameters = %v, want a:item", local.Params)
	}
}

// Python goal_subgoals returns a list ([] when nothing is left to prove),
// and apply_proof tells [] (matched) from None (no match). goivy returned
// a nil slice for no subgoals, which the schema-instantiation step read as
// "goal does not match the given schema" (test/ded3.ivy).
func TestGoalSubgoalsEmptyIsNonNil(t *testing.T) {
	cfg := NewAstConfig()
	schema := mkLF(cfg.NewAtom("s"), True)
	goal := mkLF(cfg.NewAtom("g"), True)
	subs, err := GoalSubgoals(cfg, schema, goal, Location{})
	if err != nil {
		t.Fatal(err)
	}
	if subs == nil || len(subs) != 0 {
		t.Fatalf("subgoals = %#v, want an empty non-nil slice", subs)
	}
}
