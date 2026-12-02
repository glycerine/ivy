package goivy

import (
	"strings"
	"testing"
)

func TestParserRejectsUnterminatedNativeField(t *testing.T) {
	for _, version := range []Version{{1, 6}, {1, 7}, {1, 8}} {
		for _, form := range []struct{ before, after string }{
			{"type t\n", ""},
			{"type t\naction step = { ", " }"},
			{"type t\ninterpret t -> ", ""},
			{"type t\ndefinition value(A:t) = ", ""},
		} {
			for _, closed := range []bool{true, false} {
				block := "<<<\n`first` text\n`second"
				if closed {
					block += "`"
				}
				_, err := Parse(form.before+block+" >>>"+form.after, version, WithFilename("field.ivy"))
				if closed && err != nil {
					t.Fatalf("Ivy %v, %s: %v", version, form.before, err)
				}
				if !closed && (err == nil || !strings.Contains(err.Error(), "field.ivy: line 2: error: unterminated back-quote")) {
					t.Errorf("Ivy %v, %s: got %v", version, form.before, err)
				}
			}
		}
	}
}

func TestNativeTemplateFieldLocations(t *testing.T) {
	const body = "relation p\n<<< impl\n`p`\n\n\"`absent`\"\n>>>\n"
	for _, version := range []Version{{1, 6}, {1, 7}, {1, 8}} {
		result, err := Parse(body, version, WithFilename("native.ivy"))
		if err != nil {
			t.Fatal(err)
		}
		decl := firstDeclOf[*NativeDecl](t, result.Decls)
		args := decl.Args()[0].Args()
		for i, line := range []int{3, 5} {
			if loc := args[2+i].GetLineno(); loc.Line != line || loc.Filename != "native.ivy" {
				t.Errorf("Ivy %v, field %d: location %v, want native.ivy line %d", version, i, loc, line)
			}
		}
	}
	err := StartSourceWithConfig("native.ivy", "#lang ivy1.7\n"+body, NewConfig())
	if err == nil || !strings.Contains(err.Error(), "native.ivy: line 6: error: absent") {
		t.Fatalf("compiler diagnostic: %v", err)
	}
}

func TestParserNativeQuoteTextUsesNativeCode(t *testing.T) {
	typeSrc := "type idx = {0..3}\ntype vec\ninterpret vec -> <<< primitive std::vector<`idx`> >>>"
	typeResult, err := Parse(typeSrc, Version{1, 7})
	if err != nil {
		t.Fatalf("parse native type quote: %v", err)
	}
	nt := findParsedNativeType(t, typeResult)
	assertNativeQuoteHead(t, "NativeType", nt.Args())

	exprSrc := "type t\nindividual x:t\ndefinition value(a:t) = <<< `a` >>>"
	exprResult, err := Parse(exprSrc, Version{1, 7})
	if err != nil {
		t.Fatalf("parse native expr quote: %v", err)
	}
	ne := findParsedNativeExpr(t, exprResult)
	assertNativeQuoteHead(t, "NativeExpr", ne.Args())
}

func findParsedNativeType(t *testing.T, result *ParseResult) *NativeType {
	t.Helper()
	for _, decl := range result.Decls {
		id, ok := decl.(*InterpretDecl)
		if !ok || len(id.DeclArgs) == 0 {
			continue
		}
		lf, ok := id.DeclArgs[0].(*LabeledFormula)
		if !ok {
			continue
		}
		imp, ok := lf.Formula.(*Implies)
		if !ok {
			continue
		}
		if nt, ok := imp.T2.(*NativeType); ok {
			return nt
		}
	}
	t.Fatalf("native type quote not found in decls")
	return nil
}

func findParsedNativeExpr(t *testing.T, result *ParseResult) *NativeExpr {
	t.Helper()
	for _, decl := range result.Decls {
		dd, ok := decl.(*DefinitionDecl)
		if !ok || len(dd.DeclArgs) == 0 {
			continue
		}
		lf, ok := dd.DeclArgs[0].(*LabeledFormula)
		if !ok {
			continue
		}
		def, ok := lf.Formula.(*Definition)
		if !ok {
			continue
		}
		if ne, ok := def.Rhs.(*NativeExpr); ok {
			return ne
		}
	}
	t.Fatalf("native expr quote not found in decls")
	return nil
}

func assertNativeQuoteHead(t *testing.T, label string, args []Node) {
	t.Helper()
	if len(args) == 0 {
		t.Fatalf("%s has no args", label)
	}
	if _, ok := args[0].(*NativeCode); !ok {
		t.Fatalf("%s arg[0] = %T, want *NativeCode", label, args[0])
	}
}
