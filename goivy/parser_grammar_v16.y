// parser_grammar_v16.y — goyacc LALR(1) grammar for FULL Ivy file parsing, version <=1.6.
//
// This is intentionally a thin syntax adapter. It mirrors the existing
// v16_logicgrammar_v16.y term/formula split, then hands declarations to the
// shared parser accumulator and builders.

%{
package goivy

import "github.com/glycerine/ivy/goivy/xtracer"

%}

%union {
	node     Node
	nodes    []Node
	str      string
	tok      TokenInfo
	bval     bool
	accum    *ivyAccum
}

%token <tok>  PARSER16_TOK_PRESYMBOL PARSER16_TOK_VARIABLE
%token <tok>  PARSER16_TOK_LPAREN PARSER16_TOK_RPAREN PARSER16_TOK_LB PARSER16_TOK_RB PARSER16_TOK_LCB PARSER16_TOK_RCB
%token <tok>  PARSER16_TOK_COMMA PARSER16_TOK_SEMI PARSER16_TOK_COLON PARSER16_TOK_DOT PARSER16_TOK_DOTS
%token <tok>  PARSER16_TOK_PLUS PARSER16_TOK_MINUS PARSER16_TOK_TIMES PARSER16_TOK_DIV
%token <tok>  PARSER16_TOK_NATIVEQUOTE
%token <tok>  PARSER16_TOK_EQ PARSER16_TOK_TILDAEQ PARSER16_TOK_TILDA PARSER16_TOK_LE PARSER16_TOK_LT PARSER16_TOK_GE PARSER16_TOK_GT
%token <tok>  PARSER16_TOK_AND PARSER16_TOK_OR PARSER16_TOK_ARROW PARSER16_TOK_IFF
%token <tok>  PARSER16_TOK_PTO PARSER16_TOK_DOLLAR PARSER16_TOK_ASSIGN
%token <tok>  PARSER16_TOK_FORALL PARSER16_TOK_EXISTS
%token <tok>  PARSER16_TOK_TRUE PARSER16_TOK_FALSE
%token <tok>  PARSER16_TOK_OLD PARSER16_TOK_THIS
%token <tok>  PARSER16_TOK_IF PARSER16_TOK_ELSE PARSER16_TOK_WHILE PARSER16_TOK_INVARIANT
%token <tok>  PARSER16_TOK_GLOBALLY PARSER16_TOK_EVENTUALLY
%token <tok>  PARSER16_TOK_DOTDOTDOT
%token <tok>  PARSER16_TOK_TYPE PARSER16_TOK_INDIV PARSER16_TOK_VAR PARSER16_TOK_FUNCTION PARSER16_TOK_RELATION PARSER16_TOK_DERIVED PARSER16_TOK_STRUCT
%token <tok>  PARSER16_TOK_GHOST PARSER16_TOK_FINITE
%token <tok>  PARSER16_TOK_FRESH PARSER16_TOK_DESTRUCTOR
%token <tok>  PARSER16_TOK_AXIOM PARSER16_TOK_PROPERTY PARSER16_TOK_CONJECTURE PARSER16_TOK_SCHEMA PARSER16_TOK_ASSERT PARSER16_TOK_DEFINITION PARSER16_TOK_PROOF PARSER16_TOK_WITH PARSER16_TOK_INIT
%token <tok>  PARSER16_TOK_MODULE PARSER16_TOK_CLASS PARSER16_TOK_OBJECT
%token <tok>  PARSER16_TOK_INCLUDE PARSER16_TOK_USING PARSER16_TOK_ACTION PARSER16_TOK_METHOD PARSER16_TOK_CALL PARSER16_TOK_RETURNS
%token <tok>  PARSER16_TOK_IMPORT PARSER16_TOK_EXPORT PARSER16_TOK_PRIVATE PARSER16_TOK_DELEGATE
%token <tok>  PARSER16_TOK_MACRO PARSER16_TOK_ALIAS PARSER16_TOK_PROGRESS PARSER16_TOK_RELY PARSER16_TOK_MIXORD PARSER16_TOK_INTERPRET
%token <tok>  PARSER16_TOK_CONCEPT PARSER16_TOK_STATE PARSER16_TOK_UPDATE PARSER16_TOK_FROM PARSER16_TOK_PARAMS
%token <tok>  PARSER16_TOK_MIXIN PARSER16_TOK_BEFORE PARSER16_TOK_AFTER PARSER16_TOK_IMPLEMENT
%token <tok>  PARSER16_TOK_TRUSTED PARSER16_TOK_ISOLATE PARSER16_TOK_EXTRACT
%token <tok>  PARSER16_TOK_ATTRIBUTE PARSER16_TOK_VARIANT PARSER16_TOK_OF
%token <tok>  PARSER16_TOK_SCENARIO
%token <tok>  PARSER16_TOK_REQUIRES PARSER16_TOK_MODIFIES
%token <tok>  PARSER16_TOK_NAMED PARSER16_TOK_TEMPORAL PARSER16_TOK_EXPLICIT
%token <tok>  PARSER16_TOK_ASSUME PARSER16_TOK_ENSURES PARSER16_TOK_ENTRY PARSER16_TOK_SET PARSER16_TOK_INSTANTIATE
%token <tok>  PARSER16_TOK_LOCAL PARSER16_TOK_LET PARSER16_TOK_IN
%token <tok>  PARSER16_TOK_SOME PARSER16_TOK_MINIMIZING PARSER16_TOK_MAXIMIZING PARSER16_TOK_DECREASES

%type <accum> top
%type <node>  labeledfmla fmla term aterm var simplevar atype tapp tterm typesymbol symdecl constantdecl rel sort
%type <node>  fun defn defnrhs optproof optsemi proofstep proofseq proofgroup match optexplicit opttemporal optactiondef sequence action simpleact complexact callatom atom optimpex assert_rhs state_expr
%type <node>  lparam param optinit termtuple somefmla eqn lit topseq optdelegee oper attributeval requires ensures
%type <node>  optskolem schdefn schdefnrhs schconc objsym objectend
%type <node>  inst modinst pname app upax expr exprterm cdefn sceninit scenariomixin
%type <node>  modulestart moduleend modcat defnlhs typeddefn defarg somevarfmla optin optelse
%type <nodes> terms vars simplevars tterms targs tsyms rels funs defns matches optargs optreturns optactualreturns names actseq actseqrev callatoms schdecl schdecls objectargs
%type <nodes> lparams params bounds invariants decreases eqns moresymbols atoms modifies insts pnames apps upaxes cdefns prod sum places scentranss optwith defargs
%type <bval>  optdotdotdot opttrusted optfinite optghost
%type <str>   infix SYMsubscr
%type <tok>   dotsym
%type <tok>   SYMBOLx
%type <tok>   labelname relop actmeth

%left         PARSER16_TOK_SEMI
%left         PARSER16_TOK_GLOBALLY PARSER16_TOK_EVENTUALLY
%right        PARSER16_TOK_ARROW PARSER16_TOK_IFF
%left         PARSER16_TOK_IF
%left         PARSER16_TOK_ELSE
%left         PARSER16_TOK_OR
%left         PARSER16_TOK_AND
%left         PARSER16_TOK_TILDA
%left         PARSER16_TOK_EQ PARSER16_TOK_LE PARSER16_TOK_LT PARSER16_TOK_GE PARSER16_TOK_GT PARSER16_TOK_PTO
%left         PARSER16_TOK_TILDAEQ
%left         PARSER16_TOK_COLON
%left         PARSER16_TOK_PLUS
%left         PARSER16_TOK_MINUS
%left         PARSER16_TOK_TIMES
%left         PARSER16_TOK_DIV
%left         PARSER16_TOK_DOLLAR

%start        top

%%

top:
    /* empty */
    {
        xtracer.Trace("parser.p_top ENTER (top)")
        lex := parser16lex.(*parser16LexAdapter)
        parent := lex.accum
        $$ = newIvyAccum(parent, lex.parentObjName)
        $$.filename = lex.filename
        lex.parentObjName = ""
        $$.parent = parent
        if $$.astCfg == nil {
            $$.astCfg = lex.astCfg
        }
        lex.accum = $$
    }
    | top PARSER16_TOK_INCLUDE SYMBOLx
    {
        xtracer.Trace("parser.p_top_include_symbol ENTER (top)")
        $$ = $1
        lex := parser16lex.(*parser16LexAdapter)
        parserDeclareInclude(parser16Acfg(parser16lex), $$, lex.accum, lex.importer, $3.Val, tok16Lineno(lex, $2))
    }
    | top PARSER16_TOK_USING SYMBOLx
    {
        xtracer.Trace("parser.p_top_using_symbol ENTER (top)")
        $$ = $1
        lex := parser16lex.(*parser16LexAdapter)
        parserDeclareUsing(parser16Acfg(parser16lex), $$, lex.importer, $3.Val, tok16Lineno(lex, $2))
    }
    | top optfinite optghost PARSER16_TOK_TYPE typesymbol
    {
        xtracer.Trace("parser.p_top_type_symbol ENTER (top)")
        $$ = $1
        lex := parser16lex.(*parser16LexAdapter)
        scnst := parser16Acfg(parser16lex).NewAtom($5.(*Atom).Rep)
        scnst.SetLineno(nodeLineno($5))
        tdfn := parser16Acfg(parser16lex).NewTypeDef(scnst, parser16Acfg(parser16lex).NewUninterpretedSortAST())
        if $2 {
            tdfn.Finite = true
        }
        tdfn.SetLineno(tok16Lineno(lex, $4))
        var tdfnNode Node = tdfn
        if $3 {
            gt := parser16Acfg(parser16lex).NewGhostTypeDef(*tdfn)
            gt.SetLineno(tok16Lineno(lex, $4))
            tdfnNode = gt
        }
        $$.declare(parser16Acfg(parser16lex).NewTypeDecl(tdfnNode))
    }
    | top optfinite optghost PARSER16_TOK_TYPE typesymbol PARSER16_TOK_EQ sort
    {
        xtracer.Trace("parser.p_top_type_symbol_eq_sort ENTER (top)")
        $$ = $1
        lex := parser16lex.(*parser16LexAdapter)
        scnst := parser16Acfg(parser16lex).NewAtom($5.(*Atom).Rep)
        scnst.SetLineno(nodeLineno($5))
        sortNode := $7
        _, isRange := sortNode.(*Range)
        if isRange {
            sortNode = parser16Acfg(parser16lex).NewUninterpretedSortAST()
        }
        tdfn := parser16Acfg(parser16lex).NewTypeDef(scnst, sortNode)
        if $2 {
            tdfn.Finite = true
        }
        tdfn.SetLineno(tok16Lineno(lex, $6))
        var tdfnNode Node = tdfn
        if $3 {
            gt := parser16Acfg(parser16lex).NewGhostTypeDef(*tdfn)
            gt.SetLineno(tok16Lineno(lex, $6))
            tdfnNode = gt
        }
        $$.declare(parser16Acfg(parser16lex).NewTypeDecl(tdfnNode))
        if isRange {
            imp := parser16Acfg(parser16lex).NewImplies(scnst, $7)
            imp.SetLineno(tok16Lineno(lex, $4))
            lf := parser16AddLabel(parser17MkLF(parser16Acfg(parser16lex), imp), "interp")
            thing := parser16Acfg(parser16lex).NewInterpretDecl(lf)
            thing.SetLineno(tok16Lineno(lex, $4))
            $$.declare(thing)
        }
    }
    | top symdecl
    {
        xtracer.Trace("parser.p_top_symdecl ENTER (top)")
        $$ = $1
        $$.declare($2)
    }
    | top PARSER16_TOK_RELATION rels
    {
        xtracer.Trace("parser.p_top_relation_rels ENTER (top)")
        $$ = $1
        for _, d := range $3 {
            $$.declare(d)
        }
    }
    | top PARSER16_TOK_FUNCTION funs
    {
        xtracer.Trace("parser.p_top_function_tapp_colon_atype ENTER (top)")
        $$ = $1
        for _, d := range $3 {
            $$.declare(d)
        }
    }
    | top PARSER16_TOK_DERIVED defns
    {
        xtracer.Trace("parser.p_top_derived_defns ENTER (top)")
        $$ = $1
        args := make([]Node, len($3))
        for i, x := range $3 {
            args[i] = parser16AddLabel(parser17MkLF(parser16Acfg(parser16lex), x), "def")
        }
        dd := parser16Acfg(parser16lex).NewDerivedDecl(args...)
        $$.declare(dd)
    }
    | top PARSER16_TOK_PROGRESS defns
    {
        xtracer.Trace("parser.p_top_progress_defns ENTER (top)")
        $$ = $1
        pd := parser16Acfg(parser16lex).NewProgressDecl($3...)
        $$.declare(pd)
    }
    | top PARSER16_TOK_RELY atom PARSER16_TOK_ARROW atom
    {
        xtracer.Trace("parser.p_top_rely_atom_arrow_atom ENTER (top)")
        $$ = $1
        imp := parser16Acfg(parser16lex).NewImplies($3, $5)
        rd := parser16Acfg(parser16lex).NewRelyDecl(imp)
        $$.declare(rd)
    }
    | top PARSER16_TOK_RELY atom
    {
        xtracer.Trace("parser.p_top_rely_atom ENTER (top)")
        $$ = $1
        rd := parser16Acfg(parser16lex).NewRelyDecl($3)
        $$.declare(rd)
    }
    | top PARSER16_TOK_MIXORD callatom PARSER16_TOK_ARROW callatom
    {
        xtracer.Trace("parser.p_top_mixord_callatom_arrow_callatom ENTER (top)")
        $$ = $1
        imp := parser16Acfg(parser16lex).NewImplies($3, $5)
        md := parser16Acfg(parser16lex).NewMixOrdDecl(imp)
        $$.declare(md)
    }
    | top PARSER16_TOK_CONCEPT cdefns
    {
        xtracer.Trace("parser.p_top_concept_cdefns ENTER (top)")
        $$ = $1
        $$.declare(parser16Acfg(parser16lex).NewConceptDecl($3...))
    }
    | top PARSER16_TOK_STATE SYMBOLx PARSER16_TOK_EQ state_expr
    {
        xtracer.Trace("parser.p_top_state_symbol_eq_state_expr ENTER (top)")
        $$ = $1
        sd := parser16Acfg(parser16lex).NewStateDef($3.Val, $5)
        sd.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        d := parser16Acfg(parser16lex).NewStateDecl(sd)
        d.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$.declare(d)
    }
    | top PARSER16_TOK_UPDATE apps PARSER16_TOK_FROM apps upaxes
    {
        xtracer.Trace("parser.p_top_update_terms_from_terms_upaxes ENTER (top)")
        $$ = $1
        cfg := parser16Acfg(parser16lex)
        dfns := cfg.NewSymbolList($3...)
        deps := cfg.NewSymbolList($5...)
        pats := cfg.NewUpdatePatternList($6...)
        pbu := cfg.NewPatternBasedUpdate(dfns, deps, pats)
        $$.declare(cfg.NewUpdateDecl(pbu))
    }
    | top PARSER16_TOK_MACRO atom PARSER16_TOK_EQ sequence
    {
        xtracer.Trace("parser.p_top_macro_atom_eq_lcb_action_rcb ENTER (top)")
        $$ = $1
        d := parser16Acfg(parser16lex).NewDefinition(AppToAtom($3), $5)
        md := parser16Acfg(parser16lex).NewMacroDecl(d)
        $$.declare(md)
    }
    | top PARSER16_TOK_SCHEMA schdefn
    {
        xtracer.Trace("parser.p_top_schema_defn ENTER (top)")
        $$ = $1
        sch := parser16Acfg(parser16lex).NewSchema($3)
        sd := parser16Acfg(parser16lex).NewSchemaDecl(sch)
        $$.declare(sd)
    }
    | top PARSER16_TOK_INSTANTIATE insts
    {
        xtracer.Trace("parser.p_top_instantiate_insts ENTER (top)")
        $$ = $1
        doInsts($$, $3)
    }
    | top PARSER16_TOK_PROOF labelname proofstep
    {
        xtracer.Trace("parser.p_top_proof_label_label_proofstep ENTER (top)")
        $$ = $1
        label := parser16Acfg(parser16lex).NewAtom($3.Val)
        label.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $3))
        lf := parser16Acfg(parser16lex).NewLabeledFormula(label, $4)
        $$.declare(parser16Acfg(parser16lex).NewProofDecl(lf))
    }
    | top PARSER16_TOK_MODULE modulestart modcat atom optwith PARSER16_TOK_EQ PARSER16_TOK_LCB top PARSER16_TOK_RCB moduleend
    {
        xtracer.Trace("parser.p_top_module_atom_eq_lcb_top_rcb ENTER (top)")
        $$ = $1
        lex := parser16lex.(*parser16LexAdapter)
        modAccum := $9
        d := parser16Acfg(parser16lex).NewDefinition(AppToAtom($5), modAccum)
        $$.declare(parser16Acfg(parser16lex).NewModuleDecl(d))
        if catAtom, ok := $4.(*Atom); ok && catAtom.Rep == "isolate" {
            thisAtom := parser16Acfg(parser16lex).NewAtom("this")
            thisAtom.SetLineno(tok16Lineno(lex, $2))
            iso := parser16Acfg(parser16lex).NewAtom("iso")
            iso.SetLineno(tok16Lineno(lex, $2))
            elems := append([]Node{iso, thisAtom}, $6...)
            idef := parser16Acfg(parser16lex).NewIsolateDef(elems, len($6))
            idef.SetLineno(tok16Lineno(lex, $2))
            isoDecl := parser16Acfg(parser16lex).NewIsolateDecl(idef)
            isoDecl.Attributes = []Node{parser16Acfg(parser16lex).NewAtom("common")}
            isoDecl.SetLineno(tok16Lineno(lex, $2))
            modAccum.declare(isoDecl)
        }
        lex.accum = $$
        $$.isModule = false
    }
    | top PARSER16_TOK_OBJECT objsym objectargs PARSER16_TOK_EQ PARSER16_TOK_LCB optdotdotdot top PARSER16_TOK_RCB objectend
    {
        xtracer.Trace("parser.p_top_object_symbol_eq_lcb_top_rcb ENTER (top)")
        $$ = $1
        objAccum := $8
        pref := $3.(*Atom)
        createObject(parser16Acfg(parser16lex), $$, pref, $4, objAccum, nodeLineno($3), $7)
        parser16lex.(*parser16LexAdapter).accum = $$
    }
    | top PARSER16_TOK_CLASS objsym objectargs PARSER16_TOK_EQ PARSER16_TOK_LCB optdotdotdot top PARSER16_TOK_RCB objectend
    {
        xtracer.Trace("parser.p_top_class_symbol_eq_lcb_top_rcb ENTER (top)")
        $$ = $1
        lex := parser16lex.(*parser16LexAdapter)
        objAccum := $8
        scnst := parser16Acfg(parser16lex).NewAtom("this")
        scnst.SetLineno(tok16Lineno(lex, $2))
        tdfn := parser16Acfg(parser16lex).NewTypeDef(scnst, parser16Acfg(parser16lex).NewUninterpretedSortAST())
        tdfn.SetLineno(tok16Lineno(lex, $2))
        objAccum.declare(parser16Acfg(parser16lex).NewTypeDecl(tdfn))
        if n := len(objAccum.decls); n > 1 {
            last := objAccum.decls[n-1]
            copy(objAccum.decls[1:], objAccum.decls[:n-1])
            objAccum.decls[0] = last
        }
        createObject(parser16Acfg(parser16lex), $$, $3.(*Atom), $4, objAccum, nodeLineno($3), $7)
        lex.accum = $$
    }
    | top opttemporal PARSER16_TOK_AXIOM labeledfmla
    {
        xtracer.Trace("parser.p_top_axiom_labeledfmla ENTER (top)")
        $$ = $1
        parser16DeclareAxiom(parser16Acfg(parser16lex), $$, $4.(*LabeledFormula), $2 != nil, tok16Lineno(parser16lex.(*parser16LexAdapter), $3))
    }
    | top optexplicit opttemporal PARSER16_TOK_PROPERTY labeledfmla optskolem optproof
    {
        xtracer.Trace("parser.p_top_property_labeledfmla ENTER (top)")
        $$ = $1
        parser16DeclareProperty(parser16Acfg(parser16lex), $$, $5.(*LabeledFormula), $3 != nil, $2 != nil, tok16Lineno(parser16lex.(*parser16LexAdapter), $4))
        if $6 != nil {
            $$.declare(parser16Acfg(parser16lex).NewNamedDecl($6))
        }
        if $7 != nil {
            $$.declare(parser16Acfg(parser16lex).NewProofDecl($7))
        }
    }
    | top PARSER16_TOK_CONJECTURE labeledfmla
    {
        xtracer.Trace("parser.p_top_conjecture_labeledfmla ENTER (top)")
        $$ = $1
        parser16DeclareConjecture(parser16Acfg(parser16lex), $$, $3.(*LabeledFormula), tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | top PARSER16_TOK_ASSERT SYMBOLx PARSER16_TOK_ARROW assert_rhs
    {
        xtracer.Trace("parser.p_top_assert_symbol_arrow_assert_rhs ENTER (top)")
        $$ = $1
        thing := parser16Acfg(parser16lex).NewImplies(parser16Acfg(parser16lex).NewAtom($3.Val), $5)
        thing.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $4))
        d := parser16Acfg(parser16lex).NewAssertDecl(thing)
        d.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$.declare(d)
    }
    | top PARSER16_TOK_INIT labeledfmla
    {
        xtracer.Trace("parser.p_top_init_fmla ENTER (top)")
        $$ = $1
        parser16DeclareInit(parser16Acfg(parser16lex), $$, $3.(*LabeledFormula), tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | top optimpex actmeth SYMBOLx optargs optreturns optactiondef
    {
        xtracer.Trace("parser.p_top_optimpex_action_symbol_optargs_optreturns_eq_action ENTER (top)")
        $$ = $1
        // Python: get_lineno(p,4), the SYMBOL's line.
        parser17DeclareAction(parser16Acfg(parser16lex), $$, $2, $3.Val == "method", $4.Val, $5, $6, $7, tok16Lineno(parser16lex.(*parser16LexAdapter), $4))
    }
    | top PARSER16_TOK_MIXIN callatom PARSER16_TOK_BEFORE callatom
    {
        xtracer.Trace("parser.p_top_mixin_callatom_before_callatom ENTER (top)")
        $$ = $1
        m := parser16Acfg(parser16lex).NewMixinBeforeDef($3, $5)
        $$.declare(parser16Acfg(parser16lex).NewMixinDecl(m))
    }
    | top PARSER16_TOK_MIXIN callatom PARSER16_TOK_AFTER callatom
    {
        xtracer.Trace("parser.p_top_mixin_callatom_after_callatom ENTER (top)")
        $$ = $1
        m := parser16Acfg(parser16lex).NewMixinAfterDef($3, $5)
        $$.declare(parser16Acfg(parser16lex).NewMixinDecl(m))
    }
    | top PARSER16_TOK_BEFORE atype optargs optreturns sequence
    {
        xtracer.Trace("parser.p_top_before_callatom_lcb_action_rcb ENTER (top)")
        $$ = $1
        atom := atypeToAtom(parser16Acfg(parser16lex), $3)
        atom.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        handleBeforeAfterV16(parser16Acfg(parser16lex), "before", atom, $6, $$, $4, $5)
    }
    | top PARSER16_TOK_AFTER atype optargs optreturns topseq
    {
        xtracer.Trace("parser.p_top_after_callatom_lcb_action_rcb ENTER (top)")
        $$ = $1
        atom := atypeToAtom(parser16Acfg(parser16lex), $3)
        atom.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        handleBeforeAfterV16(parser16Acfg(parser16lex), "after", atom, $6, $$, $4, $5)
    }
    | top PARSER16_TOK_AFTER PARSER16_TOK_INIT optargs topseq
    {
        xtracer.Trace("parser.p_top_after_init_optargs_lcb_action_rcb ENTER (top)")
        $$ = $1
        atom := parser16Acfg(parser16lex).NewAtom("init")
        atom.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        handleBeforeAfterV16(parser16Acfg(parser16lex), "after", atom, $5, $$, $4, nil)
    }
    | top PARSER16_TOK_IMPLEMENT atype optargs optreturns topseq
    {
        xtracer.Trace("parser.p_top_implement_callatom_lcb_action_rcb ENTER (top)")
        $$ = $1
        atom := atypeToAtom(parser16Acfg(parser16lex), $3)
        atom.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        handleBeforeAfterV16(parser16Acfg(parser16lex), "implement", atom, $6, $$, $4, $5)
    }
    | top PARSER16_TOK_IMPLEMENT PARSER16_TOK_TYPE SYMBOLx PARSER16_TOK_WITH SYMBOLx
    {
        xtracer.Trace("parser.p_top_implement_type_symbol_with_symbol ENTER (top)")
        $$ = $1
        lex := parser16lex.(*parser16LexAdapter)
        a1 := parser16Acfg(parser16lex).NewAtom($4.Val)
        a1.SetLineno(tok16Lineno(lex, $3))
        a2 := parser16Acfg(parser16lex).NewAtom($6.Val)
        a2.SetLineno(tok16Lineno(lex, $5))
        impl := parser16Acfg(parser16lex).NewImplementTypeDef([]Node{a1, a2})
        impl.SetLineno(tok16Lineno(lex, $5))
        d := parser16Acfg(parser16lex).NewImplementTypeDecl(parser17MkLF(parser16Acfg(parser16lex), impl))
        d.SetLineno(tok16Lineno(lex, $2))
        $$.declare(d)
    }
    | top opttrusted PARSER16_TOK_ISOLATE SYMBOLx optargs PARSER16_TOK_EQ callatoms
    {
        xtracer.Trace("parser.p_top_opttrusted_isolate_callatom_eq_callatoms ENTER (top)")
        $$ = $1
        lex := parser16lex.(*parser16LexAdapter)
        nameAtom := parser16Acfg(parser16lex).NewAtom($4.Val, $5...)
        elems := append([]Node{nameAtom}, $7...)
        idef := parser16Acfg(parser16lex).NewIsolateDef(elems, 0)
        idef.Trusted = $2
        idef.Elems[0].SetLineno(tok16Lineno(lex, $3))
        idef.SetLineno(tok16Lineno(lex, $3))
        $$.declare(parser16Acfg(parser16lex).NewIsolateDecl(idef))
    }
    | top opttrusted PARSER16_TOK_ISOLATE SYMBOLx optargs PARSER16_TOK_EQ callatoms PARSER16_TOK_WITH callatoms
    {
        xtracer.Trace("parser.p_top_opttrusted_isolate_callatom_eq_callatoms_with_callatoms ENTER (top)")
        $$ = $1
        lex := parser16lex.(*parser16LexAdapter)
        nameAtom := parser16Acfg(parser16lex).NewAtom($4.Val, $5...)
        elems := append(append([]Node{nameAtom}, $7...), $9...)
        idef := parser16Acfg(parser16lex).NewIsolateDef(elems, len($9))
        idef.Trusted = $2
        idef.Elems[0].SetLineno(tok16Lineno(lex, $3))
        idef.SetLineno(tok16Lineno(lex, $3))
        $$.declare(parser16Acfg(parser16lex).NewIsolateDecl(idef))
    }
    | top opttrusted PARSER16_TOK_ISOLATE SYMBOLx optargs PARSER16_TOK_EQ PARSER16_TOK_LCB top PARSER16_TOK_RCB optwith
    {
        xtracer.Trace("parser.p_top_opttrusted_isolate_callatom_eq_lcb_top_rcb_optwith ENTER (top)")
        $$ = $1
        lex := parser16lex.(*parser16LexAdapter)
        objAccum := $8
        nameAtom := parser16Acfg(parser16lex).NewAtom($4.Val)
        createObject(parser16Acfg(parser16lex), $$, nameAtom, $5, objAccum, tok16Lineno(lex, $3), false)
        a1 := parser16Acfg(parser16lex).NewAtom($4.Val, $5...)
        a2 := parser16Acfg(parser16lex).NewAtom($4.Val, $5...)
        elems := append([]Node{a1, a2}, $10...)
        idef := parser16Acfg(parser16lex).NewIsolateDef(elems, len($10))
        idef.Trusted = $2
        idef.IsObject = true
        idef.Elems[0].SetLineno(tok16Lineno(lex, $3))
        idef.SetLineno(tok16Lineno(lex, $3))
        $$.declare(parser16Acfg(parser16lex).NewIsolateObjectDecl(*parser16Acfg(parser16lex).NewIsolateDecl(idef)))
        lex.accum = $$
    }
    | top PARSER16_TOK_EXTRACT objsym objectargs PARSER16_TOK_EQ PARSER16_TOK_LCB top PARSER16_TOK_RCB optwith
    {
        xtracer.Trace("parser.p_top_opttrusted_extract_callatom_eq_lcb_top_rcb_optwith ENTER (top)")
        $$ = $1
        lex := parser16lex.(*parser16LexAdapter)
        objAccum := $7
        pref := $3.(*Atom)
        createObject(parser16Acfg(parser16lex), $$, pref, $4, objAccum, nodeLineno($3), false)
        a1 := parser16Acfg(parser16lex).NewAtom(pref.Rep, $4...)
        a2 := parser16Acfg(parser16lex).NewAtom(pref.Rep, $4...)
        elems := append([]Node{a1, a2}, $9...)
        idefInner := parser16Acfg(parser16lex).NewIsolateDef(elems, len($9)+1)
        idefInner.IsObject = true
        edef := parser16Acfg(parser16lex).NewExtractDef(*idefInner)
        pdef := parser16Acfg(parser16lex).NewProcessDef(*edef)
        pdef.Elems[0].SetLineno(tok16Lineno(lex, $2))
        pdef.SetLineno(tok16Lineno(lex, $2))
        $$.declare(parser16Acfg(parser16lex).NewIsolateObjectDecl(*parser16Acfg(parser16lex).NewIsolateDecl(pdef)))
        lex.accum = $$
    }
    | top PARSER16_TOK_EXTRACT objsym objectargs PARSER16_TOK_EQ callatoms
    {
        xtracer.Trace("parser.p_top_extract_callatom_eq_callatoms ENTER (top)")
        $$ = $1
        lex := parser16lex.(*parser16LexAdapter)
        lex.accum.params = nil
        lex.parentObjName = ""
        pref := $3.(*Atom)
        nameAtom := parser16Acfg(parser16lex).NewAtom(pref.Rep, $4...)
        elems := append([]Node{nameAtom}, $6...)
        edef := parser16Acfg(parser16lex).NewExtractDef(*parser16Acfg(parser16lex).NewIsolateDef(elems, len($6)))
        edef.Elems[0].SetLineno(tok16Lineno(lex, $2))
        edef.SetLineno(tok16Lineno(lex, $2))
        $$.declare(parser16Acfg(parser16lex).NewIsolateDecl(edef))
    }
    | top PARSER16_TOK_DELEGATE callatoms optdelegee
    {
        xtracer.Trace("parser.p_top_delegate_callatom_opt ENTER (top)")
        $$ = $1
        args := make([]Node, len($3))
        for i, s := range $3 {
            if $4 != nil {
                args[i] = parser16Acfg(parser16lex).NewDelegateDef([]Node{s, $4})
            } else {
                args[i] = parser16Acfg(parser16lex).NewDelegateDef([]Node{s})
            }
        }
        $$.declare(parser16Acfg(parser16lex).NewDelegateDecl(args...))
    }
    | top PARSER16_TOK_INTERPRET oper PARSER16_TOK_ARROW oper
    {
        xtracer.Trace("parser.p_top_interpret_symbol_arrow_symbol ENTER (top)")
        $$ = $1
        lex := parser16lex.(*parser16LexAdapter)
        imp := parser16Acfg(parser16lex).NewImplies($3, $5)
        imp.SetLineno(tok16Lineno(lex, $4))
        lf := parser16AddLabel(parser17MkLF(parser16Acfg(parser16lex), imp), "interp")
        d := parser16Acfg(parser16lex).NewInterpretDecl(lf)
        d.SetLineno(tok16Lineno(lex, $4))
        $$.declare(d)
    }
    | top PARSER16_TOK_INTERPRET oper PARSER16_TOK_ARROW PARSER16_TOK_LCB term PARSER16_TOK_DOTS term PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_top_interpret_symbol_arrow_lcb_symbol_dots_symbol_rcb ENTER (top)")
        $$ = $1
        lex := parser16lex.(*parser16LexAdapter)
        rng := parser16Acfg(parser16lex).NewRange($6, $8)
        imp := parser16Acfg(parser16lex).NewImplies($3, rng)
        imp.SetLineno(tok16Lineno(lex, $4))
        lf := parser16AddLabel(parser17MkLF(parser16Acfg(parser16lex), imp), "interp")
        d := parser16Acfg(parser16lex).NewInterpretDecl(lf)
        d.SetLineno(tok16Lineno(lex, $4))
        $$.declare(d)
    }
    | top PARSER16_TOK_INTERPRET oper PARSER16_TOK_ARROW PARSER16_TOK_LCB SYMBOLx moresymbols PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_top_interpret_symbol_arrow_lcb_symbol_moresymbols_rcb ENTER (top)")
        $$ = $1
        vals := append([]Node{parser16Acfg(parser16lex).NewAtom($6.Val)}, $7...)
        es := parser16Acfg(parser16lex).NewEnumeratedSort(vals...)
        imp := parser16Acfg(parser16lex).NewImplies($3, es)
        imp.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $4))
        lf := parser16AddLabel(parser17MkLF(parser16Acfg(parser16lex), imp), "interp")
        d := parser16Acfg(parser16lex).NewInterpretDecl(lf)
        d.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $4))
        $$.declare(d)
    }
    | top PARSER16_TOK_ATTRIBUTE callatom PARSER16_TOK_EQ attributeval
    {
        xtracer.Trace("parser.p_top_attribute_callatom_eq_attributeval ENTER (top)")
        $$ = $1
        lex := parser16lex.(*parser16LexAdapter)
        adef := parser16Acfg(parser16lex).NewAttributeDef($3, $5)
        adef.SetLineno(tok16Lineno(lex, $2))
        d := parser16Acfg(parser16lex).NewAttributeDecl(adef)
        d.SetLineno(tok16Lineno(lex, $2))
        $$.declare(d)
    }
    | top PARSER16_TOK_VARIANT typesymbol PARSER16_TOK_OF atype
    {
        xtracer.Trace("parser.p_top_variant_symbol_of_atype ENTER (top)")
        $$ = $1
        scnst := parser16Acfg(parser16lex).NewAtom($3.(*Atom).Rep)
        scnst.SetLineno(nodeLineno($3))
        tdfn := parser16Acfg(parser16lex).NewTypeDef(scnst, parser16Acfg(parser16lex).NewUninterpretedSortAST())
        tdfn.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $4))
        $$.declare(parser16Acfg(parser16lex).NewTypeDecl(tdfn))
        vdfn := parser16Acfg(parser16lex).NewVariantDef(scnst, parser16Acfg(parser16lex).NewAtom(NodeRep($5)))
        $$.declare(parser16Acfg(parser16lex).NewVariantDecl(vdfn))
    }
    | top PARSER16_TOK_VARIANT typesymbol PARSER16_TOK_OF atype PARSER16_TOK_EQ sort
    {
        xtracer.Trace("parser.p_top_variant_symbol_of_symbol_eq_sort ENTER (top)")
        $$ = $1
        scnst := parser16Acfg(parser16lex).NewAtom($3.(*Atom).Rep)
        scnst.SetLineno(nodeLineno($3))
        tdfn := parser16Acfg(parser16lex).NewTypeDef(scnst, $7)
        tdfn.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $4))
        $$.declare(parser16Acfg(parser16lex).NewTypeDecl(tdfn))
        vdfn := parser16Acfg(parser16lex).NewVariantDef(scnst, parser16Acfg(parser16lex).NewAtom(NodeRep($5)))
        $$.declare(parser16Acfg(parser16lex).NewVariantDecl(vdfn))
    }
    | top PARSER16_TOK_NATIVEQUOTE
    {
        xtracer.Trace("parser.p_top_nativequote ENTER (top)")
        $$ = $1
        text, bqs := parseNativequote(parser16Acfg(parser16lex), $2.Val, tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        label := newLabel(parser16Acfg(parser16lex), "native")
        defnArgs := append([]Node{label, parser16Acfg(parser16lex).NewNativeCode(text)}, bqs...)
        defn := parser16Acfg(parser16lex).NewNativeDef(defnArgs)
        defn.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        thing := parser16Acfg(parser16lex).NewNativeDecl(defn)
        thing.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$.declare(thing)
    }
    | top PARSER16_TOK_SCENARIO PARSER16_TOK_LCB sceninit PARSER16_TOK_SEMI scentranss PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_top_scenario_lcb_sceninit_semi_scentranss_rcb ENTER (top)")
        $$ = $1
        elems := append([]Node{$4}, $6...)
        sdef := parser16Acfg(parser16lex).NewScenarioDef(elems)
        sdef.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$.declare(parser16Acfg(parser16lex).NewScenarioDecl(sdef))
    }
    | top PARSER16_TOK_EXPORT callatom
    {
        xtracer.Trace("parser.p_top_export_callatom ENTER (top)")
        $$ = $1
        d := parser16Acfg(parser16lex).NewExportDecl(parser16Acfg(parser16lex).NewExportDef($3, parser16Acfg(parser16lex).NewAtom("")))
        d.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$.declare(d)
    }
    | top PARSER16_TOK_IMPORT callatom
    {
        xtracer.Trace("parser.p_top_import_callatom ENTER (top)")
        $$ = $1
        d := parser16Acfg(parser16lex).NewImportDecl(parser16Acfg(parser16lex).NewImportDef($3, parser16Acfg(parser16lex).NewAtom("")))
        d.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$.declare(d)
    }
    | top PARSER16_TOK_PRIVATE callatom
    {
        xtracer.Trace("parser.p_top_private_callatom ENTER (top)")
        $$ = $1
        d := parser16Acfg(parser16lex).NewPrivateDecl(parser16Acfg(parser16lex).NewPrivateDef($3))
        d.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$.declare(d)
    }
    | top PARSER16_TOK_ALIAS SYMBOLx PARSER16_TOK_EQ callatom
    {
        xtracer.Trace("parser.p_top_aliase_symbol_eq_callatom ENTER (top)")
        $$ = $1
        d := parser16Acfg(parser16lex).NewAliasDecl(parser16Acfg(parser16lex).NewDefinition(parser16Acfg(parser16lex).NewAtom($3.Val), $5))
        d.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$.declare(d)
    }
    | top PARSER16_TOK_DEFINITION defns optproof
    {
        xtracer.Trace("parser.p_top_definition_defns ENTER (top)")
        $$ = $1
        lfs := make([]Node, 0, len($3))
        for _, def := range $3 {
            lfs = append(lfs, parser16AddLabel(parser17MkLF(parser16Acfg(parser16lex), def), "def"))
        }
        d := parser16Acfg(parser16lex).NewDefinitionDecl(lfs...)
        d.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$.declare(d)
        if $4 != nil {
            $$.declare(parser16Acfg(parser16lex).NewProofDecl($4))
        }
    }
    ;

optproof:
    /* empty */
    {
        xtracer.Trace("parser.p_optproof ENTER (optproof)")
        $$ = nil
    }
    | PARSER16_TOK_PROOF proofstep
    {
        xtracer.Trace("parser.p_optproof_symbol ENTER (optproof)")
        $$ = $2
    }
    | PARSER16_TOK_PROOF labelname proofstep
    {
        xtracer.Trace("parser.p_optproof_label_proofstep ENTER (optproof)")
        label := parser16Acfg(parser16lex).NewAtom($2.Val)
        label.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        lf := parser16Acfg(parser16lex).NewLabeledFormula(label, $3)
        lf.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = lf
    }
    ;

optsemi:
    /* empty */
    {
        xtracer.Trace("parser.p_optsemi ENTER (optsemi)")
        $$ = nil
    }
    | PARSER16_TOK_SEMI
    {
        xtracer.Trace("parser.p_optsemi_semi ENTER (optsemi)")
        $$ = nil
    }
    ;

proofgroup:
    PARSER16_TOK_LCB proofseq PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_proofgroup_lcb_proofseq_rcb ENTER (proofgroup)")
        $$ = $2
    }
    | PARSER16_TOK_LCB PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_proofgroup_lcb_rcb ENTER (proofgroup)")
        $$ = parser16Acfg(parser16lex).NewNullTactic()
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    ;

proofseq:
    proofstep
    {
        xtracer.Trace("parser.p_proofseq_proofstep ENTER (proofseq)")
        $$ = $1
    }
    | proofseq optsemi proofstep
    {
        xtracer.Trace("parser.p_proofseq_proofseq_semi_proofstep ENTER (proofseq)")
        $$ = parser16Acfg(parser16lex).NewComposeTactics([]Node{$1, $3})
        $$.SetLineno(nodeLineno($2))
    }
    ;

proofstep:
    SYMBOLx
    {
        xtracer.Trace("parser.p_proofstep_symbol ENTER (proofstep)")
        a := parser16Acfg(parser16lex).NewAtom($1.Val)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1)) // Python: a.lineno = get_lineno(p,1)
        si := parser16Acfg(parser16lex).NewSchemaInstantiation(a, parser16Acfg(parser16lex).NewRenaming(nil))
        si.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1)) // Python: p[0].lineno = get_lineno(p,1)
        $$ = si
    }
    | SYMBOLx PARSER16_TOK_WITH matches
    {
        xtracer.Trace("parser.p_proofstep_symbol_with_defns ENTER (proofstep)")
        a := parser16Acfg(parser16lex).NewAtom($1.Val)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1)) // Python: a.lineno = get_lineno(p,1)
        si := parser16Acfg(parser16lex).NewSchemaInstantiationWithMatches(a, parser16Acfg(parser16lex).NewRenaming(nil), $3)
        si.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1)) // Python: p[0].lineno = get_lineno(p,1)
        $$ = si
    }
    | proofgroup
    {
        xtracer.Trace("parser.p_proofstep_proofgroup ENTER (proofstep)")
        $$ = $1
    }
    ;

match:
    defn
    {
        xtracer.Trace("parser.p_match_defn ENTER (match)")
        $$ = $1
    }
    | var PARSER16_TOK_EQ fmla
    {
        xtracer.Trace("parser.p_match_var_eq_fmla ENTER (match)")
        $$ = parser16Acfg(parser16lex).NewDefinition($1, checkNonTemporal($3))
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    ;

matches:
    match
    {
        xtracer.Trace("parser.p_matches ENTER (matches)")
        $$ = []Node{$1}
    }
    | matches PARSER16_TOK_COMMA match
    {
        xtracer.Trace("parser.p_matches_matches_comma_match ENTER (matches)")
        $$ = append($1, $3)
    }
    ;

optskolem:
    /* empty */
    {
        xtracer.Trace("parser.p_optskolem ENTER (optskolem)")
        $$ = nil
    }
    | PARSER16_TOK_NAMED defnlhs
    {
        xtracer.Trace("parser.p_optskolem_symbol ENTER (optskolem)")
        $$ = $2
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    ;

opttemporal:
    /* empty */
    {
        xtracer.Trace("parser.p_opttemporal ENTER (opttemporal)")
        $$ = nil
    }
    | PARSER16_TOK_TEMPORAL
    {
        xtracer.Trace("parser.p_opttemporal_symbol ENTER (opttemporal)")
        $$ = parser16Acfg(parser16lex).NewAtom("temporal")
    }
    ;

optexplicit:
    /* empty */
    {
        xtracer.Trace("parser.p_optexplicit ENTER (optexplicit)")
        $$ = nil
    }
    | PARSER16_TOK_EXPLICIT
    {
        xtracer.Trace("parser.p_optexplicit_explicit ENTER (optexplicit)")
        $$ = parser16Acfg(parser16lex).NewAnd()
    }
    ;

optimpex:
    /* empty */
    {
        xtracer.Trace("parser.p_optimpex ENTER (optimpex)")
        $$ = nil
    }
    | PARSER16_TOK_EXPORT
    {
        xtracer.Trace("parser.p_optimpex_export ENTER (optimpex)")
        $$ = parser16Acfg(parser16lex).NewExportDecl()
    }
    | PARSER16_TOK_IMPORT
    {
        xtracer.Trace("parser.p_optimpex_import ENTER (optimpex)")
        $$ = parser16Acfg(parser16lex).NewImportDecl()
    }
    ;

actmeth:
    PARSER16_TOK_ACTION
    {
        xtracer.Trace("parser.p_actmeth_action ENTER (actmeth)")
        $$ = TokenInfo{Val: "action", Line: $1.Line}
    }
    | PARSER16_TOK_METHOD
    {
        xtracer.Trace("parser.p_actmeth_method ENTER (actmeth)")
        $$ = TokenInfo{Val: "method", Line: $1.Line}
    }
    ;

topseq:
    sequence
    {
        xtracer.Trace("parser.p_topseq_sequence ENTER (topseq)")
        $$ = $1
    }
    | PARSER16_TOK_LCB PARSER16_TOK_NATIVEQUOTE PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_topseq_lcb_nativequote_rcb ENTER (topseq)")
        text, bqs := parseNativequote(parser16Acfg(parser16lex), $2.Val, tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        args := append([]Node{parser16Acfg(parser16lex).NewNativeCode(text)}, bqs...)
        na := parser16Acfg(parser16lex).NewNativeAction(args...)
        na.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$ = na
    }
    ;

opttrusted:
    /* empty */
    {
        xtracer.Trace("parser.p_opttrusted ENTER (opttrusted)")
        $$ = false
    }
    | PARSER16_TOK_TRUSTED
    {
        xtracer.Trace("parser.p_opttrusted_trusted ENTER (opttrusted)")
        $$ = true
    }
    ;

optdelegee:
    /* empty */
    {
        xtracer.Trace("parser.p_optdelegee ENTER (optdelegee)")
        $$ = nil
    }
    | PARSER16_TOK_ARROW callatom
    {
        xtracer.Trace("parser.p_optdelegee_callatom ENTER (optdelegee)")
        $$ = $2
    }
    ;

insts:
    inst
    {
        xtracer.Trace("parser.p_insts_inst ENTER (insts)")
        $$ = []Node{$1}
    }
    | insts PARSER16_TOK_COMMA inst
    {
        xtracer.Trace("parser.p_insts_insts_comma_inst ENTER (insts)")
        $$ = append($1, $3)
    }
    ;

inst:
    modinst
    {
        xtracer.Trace("parser.p_inst_modinst ENTER (inst)")
        n := parser16Acfg(parser16lex).NewInstantiation(nil, AppToAtom($1))
        n.SetLineno(nodeLineno($1))
        $$ = n
    }
    | modinst PARSER16_TOK_COLON modinst
    {
        xtracer.Trace("parser.p_inst_atom_colon_modinst ENTER (inst)")
        inst := parser16Acfg(parser16lex).NewInstantiation(AppToAtom($1), AppToAtom($3))
        inst.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$ = inst
    }
    ;

modinst:
    dotsym
    {
        xtracer.Trace("parser.p_modinst_symbol ENTER (modinst)")
        a := parser16Acfg(parser16lex).NewAtom($1.Val)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1)) // Python: p[0] = p[1] (dotsym's Atom)
        $$ = a
    }
    | dotsym PARSER16_TOK_LPAREN pnames PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_modinst_symbol_lp_pnames_rp ENTER (modinst)")
        a := parser16Acfg(parser16lex).NewAtom($1.Val)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1)) // Python: p[0] = p[1] (dotsym's Atom)
        a.Terms = $3
        $$ = a
    }
    ;

pname:
    atype
    {
        xtracer.Trace("parser.p_pname_symbol ENTER (pname)")
        var rep string
        switch v := $1.(type) {
        case *Symbol:
            rep = v.Rep
        case *This:
            rep = "this"
        default:
            rep = NodeRep($1)
        }
        n := parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol(rep, nil))
        n.SetLineno(nodeLineno($1))
        $$ = n
    }
    | var
    {
        xtracer.Trace("parser.p_pname_var ENTER (pname)")
        $$ = $1
    }
    | infix
    {
        xtracer.Trace("parser.p_pname_infix ENTER (pname)")
        $$ = parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol($1, nil))
    }
    | relop
    {
        xtracer.Trace("parser.p_pname_relop ENTER (pname)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol($1.Val, nil)), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_TRUE
    {
        xtracer.Trace("parser.p_pname_true ENTER (pname)")
        $$ = parser16Acfg(parser16lex).NewAtom("true")
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_FALSE
    {
        xtracer.Trace("parser.p_pname_false ENTER (pname)")
        $$ = parser16Acfg(parser16lex).NewAtom("false")
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    ;

pnames:
    /* empty */
    {
        xtracer.Trace("parser.p_pnames ENTER (pnames)")
        $$ = nil
    }
    | pname
    {
        xtracer.Trace("parser.p_pnames_pname ENTER (pnames)")
        $$ = []Node{$1}
    }
    | pnames PARSER16_TOK_COMMA pname
    {
        xtracer.Trace("parser.p_pnames_pnames_pname ENTER (pnames)")
        $$ = append($1, $3)
    }
    ;

oper:
    atype
    {
        xtracer.Trace("parser.p_oper_symbol ENTER (oper)")
        $$ = atypeToAtom(parser16Acfg(parser16lex), $1)
    }
    | relop
    {
        xtracer.Trace("parser.p_oper_relop ENTER (oper)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewAtom($1.Val), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | infix
    {
        xtracer.Trace("parser.p_oper_infix ENTER (oper)")
        $$ = parser16Acfg(parser16lex).NewAtom($1)
    }
    | PARSER16_TOK_NATIVEQUOTE
    {
        xtracer.Trace("parser.p_oper_nativequote ENTER (oper)")
        text, bqs := parseNativequote(parser16Acfg(parser16lex), $1.Val, tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        elems := append([]Node{parser16Acfg(parser16lex).NewNativeCode(text)}, bqs...)
        nt := parser16Acfg(parser16lex).NewNativeType(elems...)
        nt.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = nt
    }
    ;

attributeval:
    callatom
    {
        xtracer.Trace("parser.p_top_attributeval_callatom ENTER (attributeval)")
        $$ = $1
    }
    | PARSER16_TOK_TRUE
    {
        xtracer.Trace("parser.p_top_attributeval_true ENTER (attributeval)")
        $$ = parser16Acfg(parser16lex).NewAtom("true")
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_FALSE
    {
        xtracer.Trace("parser.p_top_attributeval_false ENTER (attributeval)")
        $$ = parser16Acfg(parser16lex).NewAtom("false")
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    ;

moresymbols:
    /* empty */
    {
        xtracer.Trace("parser.p_moresymbols ENTER (moresymbols)")
        $$ = nil
    }
    | moresymbols PARSER16_TOK_COMMA SYMBOLx
    {
        xtracer.Trace("parser.p_moresymbols_more_symbols_comma_symbol ENTER (moresymbols)")
        $$ = append($1, parser16Acfg(parser16lex).NewAtom($3.Val))
    }
    ;

objectend:
    /* empty */
    {
        xtracer.Trace("parser.p_objectend ENTER (objectend)")
        parser16lex.(*parser16LexAdapter).accum.isObject = false
        $$ = nil
    }
    ;

modulestart:
    /* empty */
    {
        xtracer.Trace("parser.p_modulestart ENTER (modulestart)")
        parser16lex.(*parser16LexAdapter).accum.isModule = true
        $$ = nil
    }
    ;

moduleend:
    /* empty */
    {
        xtracer.Trace("parser.p_moduleend ENTER (moduleend)")
        $$ = nil
    }
    ;

modcat:
    /* empty */
    {
        xtracer.Trace("parser.p_modcat ENTER (modcat)")
        $$ = nil
    }
    | PARSER16_TOK_OBJECT
    {
        xtracer.Trace("parser.p_modcat_object ENTER (modcat)")
        $$ = parser16Acfg(parser16lex).NewAtom("object")
    }
    | PARSER16_TOK_ISOLATE
    {
        xtracer.Trace("parser.p_modcat_isolate ENTER (modcat)")
        $$ = parser16Acfg(parser16lex).NewAtom("isolate")
    }
    ;

optwith:
    /* empty */
    {
        xtracer.Trace("parser.p_optwith ENTER (optwith)")
        $$ = nil
    }
    | PARSER16_TOK_WITH callatoms
    {
        xtracer.Trace("parser.p_optwith_with_callatoms ENTER (optwith)")
        $$ = $2
    }
    ;

optdotdotdot:
    /* empty */
    {
        xtracer.Trace("parser.p_optdotdotdot ENTER (optdotdotdot)")
        parser16lex.(*parser16LexAdapter).parentObjName = ""
        $$ = false
    }
    | PARSER16_TOK_DOTDOTDOT
    {
        xtracer.Trace("parser.p_optdotdotdot_dotdotdot ENTER (optdotdotdot)")
        $$ = true
    }
    ;

objectargs:
    optargs
    {
        xtracer.Trace("parser.p_objectargs_optargs ENTER (objectargs)")
        $$ = $1
        parser16lex.(*parser16LexAdapter).accum.params = $1
    }
    ;

objsym:
    SYMBOLx
    {
        xtracer.Trace("parser.p_objsym ENTER (objsym)")
        lex := parser16lex.(*parser16LexAdapter)
        $$ = parser16Acfg(parser16lex).NewAtom($1.Val)
        lex.parentObjName = $1.Val
    }
    ;

optactiondef:
    /* empty */
    {
        xtracer.Trace("parser.p_optactiondef ENTER (optactiondef)")
        $$ = parser16Acfg(parser16lex).NewSequence()
    }
    | PARSER16_TOK_EQ topseq
    {
        xtracer.Trace("parser.p_optactiondef_eq_topseq ENTER (optactiondef)")
        $$ = $2
    }
    | PARSER16_TOK_EQ PARSER16_TOK_TIMES
    {
        xtracer.Trace("parser.p_optactiondef_eq_symbol ENTER (optactiondef)")
        ca := parser16Acfg(parser16lex).NewCrashAction()
        ca.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$ = ca
    }
    ;

sequence:
    PARSER16_TOK_LCB PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_sequence_lcb_rcb ENTER (sequence)")
        $$ = parser16Acfg(parser16lex).NewSequence()
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_LCB actseq PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_sequence_lcb_actseq_rcb ENTER (sequence)")
        stmts := lowerVarStmts($2)
        seq := parser17MakeSequence(parser16Acfg(parser16lex), stmts)
        if s, ok := seq.(*Sequence); ok {
            s.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        }
        $$ = seq
    }
    | PARSER16_TOK_LCB actseq PARSER16_TOK_SEMI PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_sequence_lcb_actseq_semi_rcb ENTER (sequence)")
        stmts := lowerVarStmts($2)
        seq := parser16Acfg(parser16lex).NewSequence(stmts...)
        seq.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = seq
    }
    ;

actseq:
    actseqrev
    {
        xtracer.Trace("parser.p_actseq_actseqrev ENTER (actseq)")
        for i, j := 0, len($1)-1; i < j; i, j = i+1, j-1 {
            $1[i], $1[j] = $1[j], $1[i]
        }
        $$ = $1
    }
    ;

actseqrev:
    simpleact
    {
        xtracer.Trace("parser.p_actseqrev_simpleact ENTER (actseqrev)")
        $$ = []Node{$1}
    }
    | complexact
    {
        xtracer.Trace("parser.p_actseqrev_complexact ENTER (actseqrev)")
        $$ = []Node{$1}
    }
    | simpleact PARSER16_TOK_SEMI actseqrev
    {
        xtracer.Trace("parser.p_actseqrev_simpact_semi_actseqrev ENTER (actseqrev)")
        $$ = append($3, $1)
    }
    | simpleact PARSER16_TOK_SEMI
    {
        xtracer.Trace("parser.p_actseqrev_simpact_semi ENTER (actseqrev)")
        $$ = []Node{$1}
    }
    | complexact actseqrev
    {
        xtracer.Trace("parser.p_actseqrev_complexact_actseqrev ENTER (actseqrev)")
        $$ = append($2, $1)
    }
    | complexact PARSER16_TOK_SEMI actseqrev
    {
        xtracer.Trace("parser.p_actseqrev_complexact_semi_actseqrev ENTER (actseqrev)")
        $$ = append($3, $1)
    }
    | complexact PARSER16_TOK_SEMI
    {
        xtracer.Trace("parser.p_actseqrev_complexact_semi ENTER (actseqrev)")
        $$ = []Node{$1}
    }
    ;

action:
    simpleact
    {
        xtracer.Trace("parser.p_action_simpleact ENTER (action)")
        $$ = $1
    }
    | complexact
    {
        xtracer.Trace("parser.p_action_complexact ENTER (action)")
        $$ = $1
    }
    ;

simpleact:
    PARSER16_TOK_ASSUME labeledfmla
    {
        xtracer.Trace("parser.p_action_assume ENTER (simpleact)")
        cfg := parser16Acfg(parser16lex)
        a := cfg.NewAssumeAction(parser16ActionFormula(cfg, $2))
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = a
    }
    | PARSER16_TOK_ASSERT labeledfmla
    {
        xtracer.Trace("parser.p_action_assert ENTER (simpleact)")
        cfg := parser16Acfg(parser16lex)
        a := cfg.NewAssertAction(parser16ActionFormula(cfg, $2))
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = a
    }
    | PARSER16_TOK_ENSURES labeledfmla
    {
        xtracer.Trace("parser.p_action_ensures ENTER (simpleact)")
        cfg := parser16Acfg(parser16lex)
        a := cfg.NewEnsuresAction(parser16ActionFormula(cfg, $2))
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = a
    }
    | PARSER16_TOK_CALL optactualreturns callatom
    {
        xtracer.Trace("parser.p_action_call_optreturns_callatom ENTER (simpleact)")
        callArgs := append([]Node{$3}, $2...)
        $$ = parser16Acfg(parser16lex).NewCallAction(callArgs...)
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_CALL callatom
    {
        xtracer.Trace("parser.p_action_call_callatom ENTER (simpleact)")
        $$ = parser16Acfg(parser16lex).NewCallAction($2)
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_SET lit
    {
        xtracer.Trace("parser.p_action_set_lit ENTER (simpleact)")
        a := parser16Acfg(parser16lex).NewSetAction($2)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = a
    }
    | PARSER16_TOK_INSTANTIATE callatom
    {
        xtracer.Trace("parser.p_action_instantiate_atom ENTER (simpleact)")
        a := parser16Acfg(parser16lex).NewInstantiateAction($2)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = a
    }
    | PARSER16_TOK_VAR tterm optinit
    {
        xtracer.Trace("parser.p_action_var_opttypedsym_assign_fmla ENTER (simpleact)")
        if $3 != nil {
            $$ = parser16Acfg(parser16lex).NewVarAction($2, $3)
        } else {
            $$ = parser16Acfg(parser16lex).NewVarAction($2)
        }
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | term PARSER16_TOK_ASSIGN fmla
    {
        xtracer.Trace("parser.p_action_term_assign_fmla ENTER (simpleact)")
        $$ = parser16Acfg(parser16lex).NewAssignAction($1, checkNonTemporal($3))
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | termtuple PARSER16_TOK_ASSIGN callatom
    {
        xtracer.Trace("parser.p_action_termtuple_assign_fmla ENTER (simpleact)")
        callArgs := append([]Node{$3}, $1.Args()...)
        $$ = parser16Acfg(parser16lex).NewCallAction(callArgs...)
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | term PARSER16_TOK_ASSIGN PARSER16_TOK_TIMES
    {
        xtracer.Trace("parser.p_action_term_assign_times ENTER (simpleact)")
        $$ = parser16Acfg(parser16lex).NewHavocAction($1)
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | term     %prec PARSER16_TOK_SEMI
    {
        xtracer.Trace("parser.p_action_term ENTER (simpleact)")
        $$ = parser16Acfg(parser16lex).NewCallAction($1)
        $$.SetLineno($1.GetLineno())
    }
    ;

complexact:
    sequence
    {
        xtracer.Trace("parser.p_action_sequence ENTER (complexact)")
        $$ = $1
    }
    | PARSER16_TOK_IF somefmla sequence
    {
        var cond, body Node
        if parser16Pre15(parser16lex) {
            xtracer.Trace("parser.p_action_if_fmla_lcb_action_rcb ENTER (complexact)")
            cond = checkNonTemporal($2)
            body = $3
        } else {
            xtracer.Trace("parser.p_action_if_somefmla_lcb_action_rcb ENTER (complexact)")
            cond = checkNonTemporal($2)
            body = fixIfPart(cond, $3)
        }
        a := parser16Acfg(parser16lex).NewIfAction(cond, body, nil)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = a
    }
    | PARSER16_TOK_IF somefmla sequence PARSER16_TOK_ELSE action
    {
        var cond, body Node
        if parser16Pre15(parser16lex) {
            xtracer.Trace("parser.p_action_if_fmla_lcb_action_rcb_else_LCB_action_RCB ENTER (complexact)")
            cond = checkNonTemporal($2)
            body = $3
        } else {
            xtracer.Trace("parser.p_action_if_somefmla_lcb_action_rcb_else_LCB_action_RCB ENTER (complexact)")
            cond = checkNonTemporal($2)
            body = fixIfPart(cond, $3)
        }
        a := parser16Acfg(parser16lex).NewIfAction(cond, body, $5)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = a
    }
    | PARSER16_TOK_IF PARSER16_TOK_TIMES sequence PARSER16_TOK_ELSE action
    {
        xtracer.Trace("parser.p_action_if_times_lcb_action_rcb_else_LCB_action_RCB ENTER (complexact)")
        choice := parser16Acfg(parser16lex).NewChoiceAction($3, $5)
        choice.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = choice
    }
    | PARSER16_TOK_WHILE somefmla invariants decreases sequence
    {
        xtracer.Trace("parser.p_action_while_somefmla_invariants_decreases_lcb_action_rcb ENTER (complexact)")
        cond := checkNonTemporal($2)
        body := fixIfPart($2, $5)
        args := []Node{cond, body}
        args = append(args, $3...)
        args = append(args, $4...)
        w := parser16Acfg(parser16lex).NewWhileAction(args...)
        w.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = w
    }
    | PARSER16_TOK_LOCAL lparams sequence
    {
        xtracer.Trace("parser.p_action_local_params_lcb_action_rcb ENTER (complexact)")
        bounds := $2
        lsyms := make([]Node, len(bounds))
        subst := make(map[string]string)
        for i, s := range bounds {
            lsyms[i] = PrefixNode(s, "loc:")
            subst[NodeRep(s)] = NodeRep(lsyms[i])
        }
        action := SubstPrefixAtomsAst($3, subst, nil, nil, nil)
        args := append(lsyms, action)
        la := parser16Acfg(parser16lex).NewLocalAction("parser.local_action_rule", args...)
        la.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = la
    }
    | PARSER16_TOK_LET eqns sequence
    {
        xtracer.Trace("parser.p_action_let_eqns_lcb_action_rcb ENTER (complexact)")
        args := append($2, $3)
        la := parser16Acfg(parser16lex).NewLetAction(args...)
        la.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = la
    }
    ;

somefmla:
    fmla
    {
        if !parser16Pre15(parser16lex) {
            xtracer.Trace("parser.p_somefmla_fmla ENTER (somefmla)")
        }
        $$ = $1
    }
    | fmla PARSER16_TOK_ASSIGN fmla
    {
        xtracer.Trace("parser.p_somefmla_fmla_assign_fmla ENTER (somefmla)")
        lhs := $1
        lsym := PrefixNode(lhs, "loc:")
        if a, ok := lsym.(*Atom); ok {
            if orig, ok2 := lhs.(*Atom); ok2 {
                a.ASort = orig.ASort
            }
        }
        subst := map[string]string{NodeRep(lhs): NodeRep(lsym)}
        fmla := parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol("*>", nil), $3, lhs)
        fmla.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        fmla2 := SubstPrefixAtomsAst(fmla, subst, nil, nil, nil)
        some := parser16Acfg(parser16lex).NewSome([]Node{lsym}, fmla2)
        some.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$ = some
    }
    | PARSER16_TOK_SOME bounds fmla
    {
        xtracer.Trace("parser.p_somefmla_some_bounds_fmla ENTER (somefmla)")
        bounds := $2
        lsyms := make([]Node, len(bounds))
        subst := make(map[string]string)
        for i, s := range bounds {
            lsyms[i] = PrefixNode(s, "loc:")
            subst[NodeRep(s)] = NodeRep(lsyms[i])
        }
        fmla := SubstPrefixAtomsAst($3, subst, nil, nil, nil)
        some := parser16Acfg(parser16lex).NewSome(lsyms, fmla)
        some.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = some
    }
    | PARSER16_TOK_SOME bounds fmla PARSER16_TOK_MINIMIZING term
    {
        xtracer.Trace("parser.p_somefmla_some_bounds_fmla_minimizing_term ENTER (somefmla)")
        bounds := $2
        lsyms := make([]Node, len(bounds))
        subst := make(map[string]string)
        for i, s := range bounds {
            lsyms[i] = PrefixNode(s, "loc:")
            subst[NodeRep(s)] = NodeRep(lsyms[i])
        }
        fmla := SubstPrefixAtomsAst($3, subst, nil, nil, nil)
        index := SubstPrefixAtomsAst($5, subst, nil, nil, nil)
        smin := parser16Acfg(parser16lex).NewSomeMin(lsyms, fmla, index)
        smin.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = smin
    }
    | PARSER16_TOK_SOME bounds fmla PARSER16_TOK_MAXIMIZING term
    {
        xtracer.Trace("parser.p_somefmla_some_bounds_fmla_maximizing_term ENTER (somefmla)")
        bounds := $2
        lsyms := make([]Node, len(bounds))
        subst := make(map[string]string)
        for i, s := range bounds {
            lsyms[i] = PrefixNode(s, "loc:")
            subst[NodeRep(s)] = NodeRep(lsyms[i])
        }
        fmla := SubstPrefixAtomsAst($3, subst, nil, nil, nil)
        index := SubstPrefixAtomsAst($5, subst, nil, nil, nil)
        smax := parser16Acfg(parser16lex).NewSomeMax(lsyms, fmla, index)
        smax.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = smax
    }
    ;

bounds:
    params PARSER16_TOK_DOT
    {
        xtracer.Trace("parser.p_bounds_params_dot ENTER (bounds)")
        $$ = $1
    }
    | PARSER16_TOK_LPAREN lparams PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_bounds_lparen_lparams_rparen ENTER (bounds)")
        $$ = $2
    }
    ;

invariants:
    /* empty */
    {
        xtracer.Trace("parser.p_invariants ENTER (invariants)")
        $$ = nil
    }
    | invariants PARSER16_TOK_INVARIANT labeledfmla
    {
        xtracer.Trace("parser.p_invariant_invariant_fmla ENTER (invariants)")
        cfg := parser16Acfg(parser16lex)
        inv := parser16ActionFormula(cfg, $3)
        a := cfg.NewAssertAction(inv)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$ = append($1, a)
    }
    | invariants PARSER16_TOK_INVARIANT labeledfmla PARSER16_TOK_PROOF proofstep
    {
        xtracer.Trace("parser.p_invariant_invariant_fmla_proof ENTER (invariants)")
        cfg := parser16Acfg(parser16lex)
        inv := parser16ActionFormula(cfg, $3)
        a := cfg.NewAssertAction(inv, $5)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$ = append($1, a)
    }
    ;

decreases:
    /* empty */
    {
        xtracer.Trace("parser.p_decreases ENTER (decreases)")
        $$ = nil
    }
    | PARSER16_TOK_DECREASES fmla
    {
        xtracer.Trace("parser.p_decreases_decreases_fmla ENTER (decreases)")
        fmla := checkNonTemporal($2)
        rank := parser16Acfg(parser16lex).NewRanking(fmla)
        rank.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = []Node{rank}
    }
    ;

sceninit:
    PARSER16_TOK_ARROW places
    {
        xtracer.Trace("parser.p_sceninit_arrow_places ENTER (sceninit)")
        pl := parser16Acfg(parser16lex).NewPlaceList($2)
        pl.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = pl
    }
    ;

places:
    SYMBOLx
    {
        xtracer.Trace("parser.p_places_symbol ENTER (places)")
        a := parser16Acfg(parser16lex).NewAtom($1.Val)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1)) // Python: get_lineno(p,1)
        $$ = []Node{a}
    }
    | places PARSER16_TOK_COMMA SYMBOLx
    {
        xtracer.Trace("parser.p_places_places_comma_symbol ENTER (places)")
        a := parser16Acfg(parser16lex).NewAtom($3.Val)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $3)) // Python: get_lineno(p,3)
        $$ = append($1, a)
    }
    ;

scentranss:
    /* empty */
    {
        xtracer.Trace("parser.p_scentranss ENTER (scentranss)")
        $$ = nil
    }
    | scentranss places PARSER16_TOK_ARROW places PARSER16_TOK_COLON scenariomixin
    {
        xtracer.Trace("parser.p_scentranss_scentranss_places_arrow_places_colon_scenariomixin ENTER (scentranss)")
        from := parser16Acfg(parser16lex).NewPlaceList($2)
        to := parser16Acfg(parser16lex).NewPlaceList($4)
        tr := parser16Acfg(parser16lex).NewScenarioTransition(from, to, $6)
        tr.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $5))
        $$ = append($1, tr)
    }
    | scentranss places PARSER16_TOK_COLON scenariomixin
    {
        xtracer.Trace("parser.p_scentranss_scentranss_places_colon_scenariomixin ENTER (scentranss)")
        tr := parser16Acfg(parser16lex).NewScenarioTransition(parser16Acfg(parser16lex).NewPlaceList($2), parser16Acfg(parser16lex).NewPlaceList(nil), $4)
        tr.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $3))
        $$ = append($1, tr)
    }
    ;

scenariomixin:
    PARSER16_TOK_BEFORE atype optargs optreturns sequence
    {
        xtracer.Trace("parser.p_scenariomixin_before_callatom_lcb_action_rcb ENTER (scenariomixin)")
        atom := atypeToAtom(parser16Acfg(parser16lex), $2)
        atom.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        mixer := makeMixinNameV16(parser16Acfg(parser16lex), atom, "before")
        formals, returns := inferActionParams(parser16lex.(*parser16LexAdapter).accum, atom.Rep, $3, $4)
        adef := parser16Acfg(parser16lex).NewActionDef(atom, $5, formals, returns)
        sbm := parser16Acfg(parser16lex).NewScenarioBeforeMixin(mixer, adef)
        sbm.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = sbm
    }
    | PARSER16_TOK_AFTER atype optargs optreturns sequence
    {
        xtracer.Trace("parser.p_scenariomixin_after_callatom_lcb_action_rcb ENTER (scenariomixin)")
        atom := atypeToAtom(parser16Acfg(parser16lex), $2)
        atom.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        mixer := makeMixinNameV16(parser16Acfg(parser16lex), atom, "after")
        formals, returns := inferActionParams(parser16lex.(*parser16LexAdapter).accum, atom.Rep, $3, $4)
        formals, returns = inferActionParams(parser16lex.(*parser16LexAdapter).accum, atom.Rep, formals, returns)
        adef := parser16Acfg(parser16lex).NewActionDef(atom, $5, formals, returns)
        sam := parser16Acfg(parser16lex).NewScenarioAfterMixin(mixer, adef)
        sam.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = sam
    }
    ;

eqn:
    SYMBOLx PARSER16_TOK_EQ SYMBOLx
    {
        xtracer.Trace("parser.p_eqn_SYMBOL_EQ_SYMBOL ENTER (eqn)")
        $$ = parser16Acfg(parser16lex).NewAtom("=", parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol($1.Val, nil)), parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol($3.Val, nil)))
    }
    ;

eqns:
    eqn
    {
        xtracer.Trace("parser.p_eqns_eqn ENTER (eqns)")
        $$ = []Node{$1}
    }
    | eqns PARSER16_TOK_COMMA eqn
    {
        xtracer.Trace("parser.p_eqns_eqns_comma_eqn ENTER (eqns)")
        $$ = append($1, $3)
    }
    ;

lit:
    atom
    {
        xtracer.Trace("parser.p_lit_atom ENTER (lit)")
        $$ = parser16Acfg(parser16lex).NewLiteral(1, $1)
        $$.SetLineno(nodeLineno($1))
    }
    | SYMBOLx PARSER16_TOK_EQ SYMBOLx
    {
        xtracer.Trace("parser.p_lit_term_eq_term ENTER (lit)")
        a := parser16Acfg(parser16lex).NewAtom("=", parser16Acfg(parser16lex).NewAtom($1.Val), parser16Acfg(parser16lex).NewAtom($3.Val))
        $$ = parser16Acfg(parser16lex).NewLiteral(1, a)
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | SYMBOLx PARSER16_TOK_TILDAEQ SYMBOLx
    {
        xtracer.Trace("parser.p_lit_term_tildaeq_term ENTER (lit)")
        a := parser16Acfg(parser16lex).NewAtom("=", parser16Acfg(parser16lex).NewAtom($1.Val), parser16Acfg(parser16lex).NewAtom($3.Val))
        $$ = parser16Acfg(parser16lex).NewLiteral(0, a)
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | PARSER16_TOK_TILDA lit
    {
        xtracer.Trace("parser.p_lit_tilda_atom ENTER (lit)")
        if lit, ok := $2.(*Literal); ok {
            $$ = parser16Acfg(parser16lex).NewLiteral(1 - lit.Polarity, lit.Atom)
        } else {
            $$ = parser16Acfg(parser16lex).NewLiteral(0, $2)
        }
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    ;

optargs:
    /* empty */
    {
        xtracer.Trace("parser.p_optargs ENTER (optargs)")
        $$ = nil
    }
    | PARSER16_TOK_LPAREN lparams PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_optargs_params ENTER (optargs)")
        $$ = $2
    }
    ;

optreturns:
    /* empty */
    {
        xtracer.Trace("parser.p_optreturns ENTER (optreturns)")
        $$ = nil
    }
    | PARSER16_TOK_RETURNS PARSER16_TOK_LPAREN lparams PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_optreturns_tsyms ENTER (optreturns)")
        $$ = $3
    }
    ;

optactualreturns:
    /* empty */
    {
        xtracer.Trace("parser.p_optactualreturns ENTER (optactualreturns)")
        $$ = nil
    }
    | callatoms PARSER16_TOK_ASSIGN
    {
        xtracer.Trace("parser.p_optactualreturns_callatoms_assign ENTER (optactualreturns)")
        $$ = $1
    }
    ;

lparam:
    SYMBOLx PARSER16_TOK_COLON atype
    {
        xtracer.Trace("parser.p_lparam_variable_colon_symbol ENTER (lparam)")
        a := parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol($1.Val, nil))
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        a.ASort = $3
        $$ = a
    }
    ;

lparams:
    lparam
    {
        xtracer.Trace("parser.p_lparams_lparam ENTER (lparams)")
        $$ = []Node{$1}
    }
    | lparams PARSER16_TOK_COMMA lparam
    {
        xtracer.Trace("parser.p_lparams_lparams_comma_lparam ENTER (lparams)")
        $$ = append($1, $3)
    }
    ;

param:
    SYMBOLx PARSER16_TOK_COLON SYMBOLx
    {
        xtracer.Trace("parser.p_param_term_colon_symbol ENTER (param)")
        a := parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol($1.Val, nil))
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        a.ASort = parser16Acfg(parser16lex).NewSymbol($3.Val, nil)
        $$ = a
    }
    ;

params:
    param
    {
        xtracer.Trace("parser.p_params_param ENTER (params)")
        $$ = []Node{$1}
    }
    | params PARSER16_TOK_COMMA param
    {
        xtracer.Trace("parser.p_params_params_comma_param ENTER (params)")
        $$ = append($1, $3)
    }
    ;

optinit:
    /* empty */
    {
        xtracer.Trace("parser.p_optinit ENTER (optinit)")
        $$ = nil
    }
    | PARSER16_TOK_ASSIGN fmla
    {
        xtracer.Trace("parser.p_optinit_assign_fmla ENTER (optinit)")
        $$ = checkNonTemporal($2)
    }
    ;

termtuple:
    PARSER16_TOK_LPAREN term PARSER16_TOK_COMMA terms PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_termtuple_lp_term_comma_terms_rp ENTER (termtuple)")
        args := append([]Node{$2}, $4...)
        t := parser16Acfg(parser16lex).NewTuple(args...)
        t.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = t
    }
    ;

labeledfmla:
    fmla
    {
        xtracer.Trace("parser.p_labeledfmla_fmla ENTER (labeledfmla)")
        lf := parser16Acfg(parser16lex).NewLabeledFormula(nil, $1)
        if $1 != nil && $1.GetLineno().Line > 0 {
            lf.SetLineno($1.GetLineno())
        }
        $$ = lf
    }
    | labelname fmla
    {
        xtracer.Trace("parser.p_labeledfmla_label_fmla ENTER (labeledfmla)")
        lf := parser16Acfg(parser16lex).NewLabeledFormula(parser16Acfg(parser16lex).NewAtom($1.Val), $2)
        lf.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = lf
    }
    ;

labelname:
    PARSER16_TOK_LB SYMBOLx PARSER16_TOK_RB
    {
        xtracer.Trace("parser.p_LABEL_LB_SYMBOL_RB ENTER (LABEL)")
        $$ = TokenInfo{Val: $2.Val, Line: $1.Line}
    }
    | PARSER16_TOK_LB PARSER16_TOK_THIS PARSER16_TOK_RB
    {
        xtracer.Trace("parser.p_LABEL_LB_THIS_RB ENTER (LABEL)")
        $$ = TokenInfo{Val: $2.Val, Line: $1.Line}
    }
    ;

symdecl:
    constantdecl
    {
        xtracer.Trace("parser.p_symdecl_constantdecl ENTER (symdecl)")
        $$ = $1
    }
    | PARSER16_TOK_DESTRUCTOR tterms
    {
        xtracer.Trace("parser.p_symdecl_destructor_tterms ENTER (symdecl)")
        d := parser16Acfg(parser16lex).NewDestructorDecl($2...)
        d.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = d
    }
    ;

constantdecl:
    PARSER16_TOK_INDIV tterms
    {
        xtracer.Trace("parser.p_constantdecl_constant_tterms ENTER (constantdecl)")
        d := parser16Acfg(parser16lex).NewConstantDecl($2...)
        d.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = d
    }
    | PARSER16_TOK_VAR tterms
    {
        xtracer.Trace("parser.p_constantdecl_var_tterms ENTER (constantdecl)")
        d := parser16Acfg(parser16lex).NewConstantDecl($2...)
        d.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = d
    }
    ;

rel:
    defnlhs
    {
        xtracer.Trace("parser.p_rel_defnlhs ENTER (rel)")
        if a, ok := $1.(*Atom); ok {
            a.ASort = parser16Acfg(parser16lex).NewSymbol("bool", nil)
        } else if app, ok := $1.(*App); ok {
            app.ASort = parser16Acfg(parser16lex).NewSymbol("bool", nil)
        }
        $$ = parser16Acfg(parser16lex).NewConstantDecl($1)
    }
    | defn
    {
        xtracer.Trace("parser.p_rel_defn ENTER (rel)")
        lf := parser16AddLabel(parser17MkLF(parser16Acfg(parser16lex), $1), "def")
        d := parser16Acfg(parser16lex).NewDerivedDecl(lf)
        $$ = d
    }
    ;

rels:
    rel
    {
        xtracer.Trace("parser.p_rels_rel ENTER (rels)")
        $$ = []Node{$1}
    }
    | rels PARSER16_TOK_COMMA rel
    {
        xtracer.Trace("parser.p_rels_rels_comma_rel ENTER (rels)")
        $$ = append($1, $3)
    }
    ;

fun:
    typeddefn
    {
        xtracer.Trace("parser.p_fun_defnlhs_colon_atype ENTER (fun)")
        d := parser16Acfg(parser16lex).NewConstantDecl($1)
        $$ = d
    }
    | typeddefn PARSER16_TOK_EQ defnrhs
    {
        xtracer.Trace("parser.p_fun_defn ENTER (fun)")
        df := parser16Acfg(parser16lex).NewDefinition(AppToAtom($1), $3)
        df.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        lf := parser16AddLabel(parser17MkLF(parser16Acfg(parser16lex), df), "def")
        d := parser16Acfg(parser16lex).NewDerivedDecl(lf)
        $$ = d
    }
    ;

funs:
    fun
    {
        xtracer.Trace("parser.p_funs_fun ENTER (funs)")
        $$ = []Node{$1}
    }
    | funs PARSER16_TOK_COMMA fun
    {
        xtracer.Trace("parser.p_funs_funs_comma_fun ENTER (funs)")
        $$ = append($1, $3)
    }
    ;

defnrhs:
    fmla
    {
        xtracer.Trace("parser.p_defnrhs_fmla ENTER (defnrhs)")
        $$ = checkNonTemporal($1)
    }
    | somevarfmla
    {
        xtracer.Trace("parser.p_defnrhs_somevarfmla ENTER (defnrhs)")
        $$ = checkNonTemporal($1)
    }
    | PARSER16_TOK_NATIVEQUOTE
    {
        xtracer.Trace("parser.p_defnrhs_nativequote ENTER (defnrhs)")
        text, bqs := parseNativequote(parser16Acfg(parser16lex), $1.Val, tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        elems := append([]Node{parser16Acfg(parser16lex).NewNativeCode(text)}, bqs...)
        ne := parser16Acfg(parser16lex).NewNativeExpr(elems)
        ne.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = ne
    }
    ;

defn:
    typeddefn PARSER16_TOK_EQ defnrhs
    {
        xtracer.Trace("parser.p_defn_atom_fmla ENTER (defn)")
        d := parser16Acfg(parser16lex).NewDefinition(AppToAtom($1), $3)
        d.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$ = d
    }
    ;

defns:
    defn
    {
        xtracer.Trace("parser.p_defns_defn ENTER (defns)")
        $$ = []Node{$1}
    }
    | defns PARSER16_TOK_COMMA defn
    {
        xtracer.Trace("parser.p_defns_defns_comma_defn ENTER (defns)")
        $$ = append($1, $3)
    }
    ;

defnlhs:
    dotsym
    {
        xtracer.Trace("parser.p_defnlhs_symbol ENTER (defnlhs)")
        a := parser16Acfg(parser16lex).NewAtom($1.Val)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1)) // Python: p[0] = p[1] (dotsym's Atom)
        $$ = a
    }
    | dotsym PARSER16_TOK_LPAREN defargs PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_defnlhs_symbol_lparen_defargs_rparen ENTER (defnlhs)")
        a := parser16Acfg(parser16lex).NewAtom($1.Val)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1)) // Python: p[0] = p[1] (dotsym's Atom)
        a.Terms = $3
        $$ = a
    }
    | PARSER16_TOK_LPAREN defarg relop defarg PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_defnlhs_lp_term_relop_term_rp ENTER (defnlhs)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewAtom($3.Val, $2, $4), tok16Lineno(parser16lex.(*parser16LexAdapter), $3))
    }
    | PARSER16_TOK_LPAREN defarg infix defarg PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_defnlhs_lp_term_infix_term_rp ENTER (defnlhs)")
        $$ = parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol($3, nil), $2, $4)
    }
    ;

defarg:
    lparam
    {
        xtracer.Trace("parser.p_defarg_lparam ENTER (defarg)")
        $$ = $1
    }
    | var
    {
        xtracer.Trace("parser.p_defarg_var ENTER (defarg)")
        $$ = $1
    }
    ;

defargs:
    defarg
    {
        xtracer.Trace("parser.p_defargs_defarg ENTER (defargs)")
        $$ = []Node{$1}
    }
    | defargs PARSER16_TOK_COMMA defarg
    {
        xtracer.Trace("parser.p_defargs_defargs_comma_defarg ENTER (defargs)")
        $$ = append($1, $3)
    }
    ;

typeddefn:
    defnlhs
    {
        xtracer.Trace("parser.p_typeddefn_defnlhs ENTER (typeddefn)")
        $$ = $1
    }
    | defnlhs PARSER16_TOK_COLON atype
    {
        xtracer.Trace("parser.p_typeddefn_defnlhs_colon_atype ENTER (typeddefn)")
        if a, ok := $1.(*Atom); ok {
            a.ASort = $3
        } else if app, ok := $1.(*App); ok {
            app.ASort = $3
        }
        $$ = $1
    }
    ;

somevarfmla:
    PARSER16_TOK_SOME simplevar PARSER16_TOK_DOT fmla optin optelse
    {
        xtracer.Trace("parser.p_somevarfmla_some_simplevar_dot_fmla ENTER (somevarfmla)")
        se := parser16Acfg(parser16lex).NewSomeExpr($2, $4)
        if $5 != nil { se.IfValue = $5 }
        if $6 != nil { se.ElseVal = $6 }
        se.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = se
    }
    ;

optin:
    /* empty */
    {
        xtracer.Trace("parser.p_optin ENTER (optin)")
        $$ = nil
    }
    | PARSER16_TOK_IN fmla
    {
        xtracer.Trace("parser.p_optin_in_fmla ENTER (optin)")
        $$ = $2
    }
    ;

optelse:
    /* empty */
    {
        xtracer.Trace("parser.p_optelse ENTER (optelse)")
        $$ = nil
    }
    | PARSER16_TOK_ELSE fmla
    {
        xtracer.Trace("parser.p_optelse_else_fmla ENTER (optelse)")
        $$ = $2
    }
    ;

schdefnrhs:
    fmla
    {
        xtracer.Trace("parser.p_schdefnrhs_fmla ENTER (schdefnrhs)")
        $$ = checkNonTemporal($1)
    }
    | PARSER16_TOK_LCB schdecls schconc PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_schdefnrhs_lcb_schdecls_rcb ENTER (schdefnrhs)")
        args := append($2, $3)
        $$ = parser16Acfg(parser16lex).NewSchemaBody(args...)
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    ;

schdecl:
    PARSER16_TOK_FUNCTION funs
    {
        xtracer.Trace("parser.p_schdecl_funcdecl ENTER (schdecl)")
        $$ = make([]Node, len($2))
        copy($$, $2)
    }
    | PARSER16_TOK_FRESH PARSER16_TOK_FUNCTION funs
    {
        xtracer.Trace("parser.p_schdecl_fresh_funcdecl ENTER (schdecl)")
        $$ = parserFreshDecls(parser16Acfg(parser16lex), $3)
    }
    | PARSER16_TOK_INDIV funs
    {
        xtracer.Trace("parser.p_schdecl_indivdecl ENTER (schdecl)")
        $$ = make([]Node, len($2))
        copy($$, $2)
    }
    | PARSER16_TOK_FRESH PARSER16_TOK_INDIV funs
    {
        xtracer.Trace("parser.p_schdecl_fresh_indivdecl ENTER (schdecl)")
        $$ = parserFreshDecls(parser16Acfg(parser16lex), $3)
    }
    | PARSER16_TOK_RELATION rels
    {
        xtracer.Trace("parser.p_schdecl_relation_rel ENTER (schdecl)")
        $$ = make([]Node, len($2))
        copy($$, $2)
    }
    | PARSER16_TOK_FRESH PARSER16_TOK_RELATION rels
    {
        xtracer.Trace("parser.p_schdecl_fresh_relation_rel ENTER (schdecl)")
        $$ = parserFreshDecls(parser16Acfg(parser16lex), $3)
    }
    | PARSER16_TOK_TYPE SYMBOLx
    {
        xtracer.Trace("parser.p_schdecl_typedecl ENTER (schdecl)")
        scnst := parser16Acfg(parser16lex).NewAtom($2.Val)
        tdfn := parser16Acfg(parser16lex).NewTypeDef(scnst, parser16Acfg(parser16lex).NewUninterpretedSortAST())
        tdfn.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = []Node{tdfn}
    }
    | PARSER16_TOK_PROPERTY labeledfmla
    {
        xtracer.Trace("parser.p_schdecl_propdecl ENTER (schdecl)")
        $$ = []Node{checkNonTemporal(parser16AddLabel($2.(*LabeledFormula), "prop"))}
    }
    | schdefnrhs
    {
        xtracer.Trace("parser.p_schdecl_theorem ENTER (schdecl)")
        lf := parser16Acfg(parser16lex).NewLabeledFormula(nil, $1)
        if $1 != nil && $1.GetLineno().Line > 0 {
            lf.SetLineno($1.GetLineno())
        }
        $$ = []Node{parser16AddLabel(lf, "sch")}
    }
    ;

schdecls:
    /* empty */
    {
        xtracer.Trace("parser.p_schdecls ENTER (schdecls)")
        $$ = nil
    }
    | schdecls schdecl
    {
        xtracer.Trace("parser.p_schdecls_schdecls_schdecl ENTER (schdecls)")
        $$ = append($1, $2...)
    }
    ;

schconc:
    PARSER16_TOK_DEFINITION defn
    {
        xtracer.Trace("parser.p_schconc_defdecl ENTER (schconc)")
        $$ = $2
    }
    | PARSER16_TOK_PROPERTY fmla
    {
        xtracer.Trace("parser.p_schconc_propdecl ENTER (schconc)")
        $$ = checkNonTemporal($2)
    }
    ;

schdefn:
    defnlhs PARSER16_TOK_EQ schdefnrhs
    {
        xtracer.Trace("parser.p_schdefn_atom_eq_fmla ENTER (schdefn)")
        $$ = parser16Acfg(parser16lex).NewDefinition(AppToAtom($1), $3)
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    ;

optfinite:
    /* empty */
    {
        xtracer.Trace("parser.p_optfinite ENTER (optfinite)")
        $$ = false
    }
    | PARSER16_TOK_FINITE
    {
        xtracer.Trace("parser.p_optfinite_finite ENTER (optfinite)")
        $$ = true
    }
    ;

optghost:
    /* empty */
    {
        xtracer.Trace("parser.p_optghost ENTER (optghost)")
        $$ = false
    }
    | PARSER16_TOK_GHOST
    {
        xtracer.Trace("parser.p_optghost_ghost ENTER (optghost)")
        $$ = true
    }
    ;

sort:
    PARSER16_TOK_LCB SYMBOLx PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_sort_lcb_symbol_rcb ENTER (sort)")
        $$ = parser16Acfg(parser16lex).NewEnumeratedSort(parser16Acfg(parser16lex).NewAtom($2.Val))
    }
    | PARSER16_TOK_LCB SYMBOLx PARSER16_TOK_COMMA names PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_sort_lcb_names_rcb ENTER (sort)")
        elems := append([]Node{parser16Acfg(parser16lex).NewAtom($2.Val)}, $4...)
        $$ = parser16Acfg(parser16lex).NewEnumeratedSort(elems...)
    }
    | PARSER16_TOK_LCB SYMBOLx PARSER16_TOK_DOTS SYMBOLx PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_sort_lcb_symbol_dots_symbol_rcb ENTER (sort)")
        r := parser16Acfg(parser16lex).NewRange(parser16Acfg(parser16lex).NewAtom($2.Val), parser16Acfg(parser16lex).NewAtom($4.Val))
        r.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = r
    }
    | PARSER16_TOK_STRUCT PARSER16_TOK_LCB tterms PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_sort_struct_lcb_names_rcb ENTER (sort)")
        $$ = parser16Acfg(parser16lex).NewStructSort($3...)
    }
    | PARSER16_TOK_STRUCT PARSER16_TOK_LCB PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_sort_struct_lcb_rcb ENTER (sort)")
        $$ = parser16Acfg(parser16lex).NewStructSort()
    }
    ;

names:
    SYMBOLx
    {
        xtracer.Trace("parser.p_names_symbol ENTER (names)")
        $$ = []Node{parser16Acfg(parser16lex).NewAtom($1.Val)}
    }
    | names PARSER16_TOK_COMMA SYMBOLx
    {
        xtracer.Trace("parser.p_names_names_comma_symbol ENTER (names)")
        $$ = append($1, parser16Acfg(parser16lex).NewAtom($3.Val))
    }
    ;

typesymbol:
    SYMBOLx
    {
        xtracer.Trace("parser.p_typesymbol_symbol ENTER (typesymbol)")
        $$ = parser16Acfg(parser16lex).NewAtom($1.Val)
    }
    | PARSER16_TOK_THIS
    {
        xtracer.Trace("parser.p_typesymbol_this ENTER (typesymbol)")
        a := parser16Acfg(parser16lex).NewAtom("this")
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = a
    }
    ;

SYMBOLx:
    PARSER16_TOK_PRESYMBOL
    {
        xtracer.Trace("parser.p_SYMBOL_PRESYMBOL ENTER (SYMBOL) val=%s", $1.Val)
        $$ = $1
    }
    | SYMBOLx PARSER16_TOK_LB SYMsubscr PARSER16_TOK_RB
    {
        xtracer.Trace("parser.p_SYMBOL_SYMBOL_LB_SYMsubscr_RB ENTER (SYMBOL)")
        $$ = TokenInfo{Val: $1.Val + "[" + $3 + "]", Line: $1.Line}
    }
    ;

SYMsubscr:
    SYMBOLx
    {
        xtracer.Trace("parser.p_SYMsubscr_SYMBOL ENTER (SYMsubscr)")
        $$ = $1.Val
    }
    | PARSER16_TOK_THIS
    {
        xtracer.Trace("parser.p_SYMsubscr_THIS ENTER (SYMsubscr)")
        $$ = "this"
    }
    | SYMsubscr PARSER16_TOK_DOT SYMBOLx
    {
        xtracer.Trace("parser.p_SYMsubscr_SYMsubscr_dot_symbol ENTER (SYMsubscr)")
        $$ = $1 + "." + $3.Val
    }
    ;

dotsym:
    SYMBOLx
    {
        xtracer.Trace("parser.p_dotsym_symbol ENTER (dotsym) val=%s", $1.Val)
        // Python: Atom(p[1]) with lineno = get_lineno(p,1)
        $$ = $1
    }
    | dotsym PARSER16_TOK_DOT SYMBOLx
    {
        xtracer.Trace("parser.p_dotsym_dotsym_dot_symbol ENTER (dotsym)")
        $$ = TokenInfo{Val: $1.Val + "." + $3.Val, Line: $1.Line} // Python: p[0].lineno = p[1].lineno
    }
    ;

atype:
    SYMBOLx
    {
        xtracer.Trace("parser.p_atype_symbol ENTER (atype) val=%s", $1.Val)
        $$ = parser16Acfg(parser16lex).NewSymbol($1.Val, nil)
    }
    | atype PARSER16_TOK_DOT SYMBOLx
    {
        xtracer.Trace("parser.p_atype_atype_dot_symbol ENTER (atype)")
        if _, ok := $1.(*This); ok {
            $$ = parser16Acfg(parser16lex).NewSymbol($3.Val, nil)
        } else if sym, ok := $1.(*Symbol); ok {
            $$ = parser16Acfg(parser16lex).NewSymbol(sym.Rep + "." + $3.Val, nil)
        } else {
            $$ = parser16Acfg(parser16lex).NewSymbol($3.Val, nil)
        }
    }
    | PARSER16_TOK_THIS
    {
        xtracer.Trace("parser.p_atype_this ENTER (atype)")
        t := parser16Acfg(parser16lex).NewThis()
        t.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = t
    }
    ;

aterm:
    SYMBOLx
    {
        xtracer.Trace("parser.p_aterm_symbol ENTER (aterm)")
        // Python: p[0].lineno = get_lineno(p,1)
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol($1.Val, nil)), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | aterm PARSER16_TOK_LPAREN terms PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_aterm_aterm_terms ENTER (aterm)")
        switch a := $1.(type) {
        case *App:
            a.Terms = append(a.Terms, $3...)
            $$ = a
        case *Atom:
            a.Terms = append(a.Terms, $3...)
            $$ = a
        case *MethodCall:
            if method, ok := a.Method.(*App); ok {
                method.Terms = append(method.Terms, $3...)
            }
            $$ = a
        default:
            $$ = $1
        }
    }
    | aterm PARSER16_TOK_DOT SYMBOLx
    {
        xtracer.Trace("parser.p_term_term_dot_term ENTER (aterm)")
        rhs := parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol($3.Val, nil))
        $$ = ComposeAtomsGeneric($1, rhs)
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    ;

callatom:
    atom
    {
        xtracer.Trace("parser.p_callatom_atom ENTER (callatom)")
        $$ = $1
    }
    | PARSER16_TOK_THIS
    {
        xtracer.Trace("parser.p_callatom_this ENTER (callatom)")
        a := parser16Acfg(parser16lex).NewAtom("this")
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1)) // Python: get_lineno(p,1)
        $$ = a
    }
    | PARSER16_TOK_METHOD
    {
        xtracer.Trace("parser.p_callatom_method ENTER (callatom)")
        a := parser16Acfg(parser16lex).NewAtom("method")
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = a
    }
    | callatom PARSER16_TOK_DOT callatom
    {
        xtracer.Trace("parser.p_callatom_callatom_dot_callatom ENTER (callatom)")
        $$ = ComposeAtoms($1.(*Atom), $3.(*Atom))
    }
    ;

callatoms:
    callatom
    {
        xtracer.Trace("parser.p_callatoms_callatom ENTER (callatoms)")
        $$ = []Node{$1}
    }
    | callatoms PARSER16_TOK_COMMA callatom
    {
        xtracer.Trace("parser.p_callatoms_callatoms_callatom ENTER (callatoms)")
        $$ = append($1, $3)
    }
    ;

atom:
    SYMBOLx
    {
        xtracer.Trace("parser.p_atom_symbol ENTER (atom)")
        // Python: p[0].lineno = get_lineno(p,1)
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewAtom($1.Val), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | SYMBOLx PARSER16_TOK_LPAREN terms PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_atom_symbol_lp_terms_rp ENTER (atom)")
        // Python: p[0].lineno = get_lineno(p,1)
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewAtom($1.Val, $3...), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    ;

var:
    PARSER16_TOK_VARIABLE
    {
        xtracer.Trace("parser.p_var_variable ENTER (var)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewVariable($1.Val, "S"), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_VARIABLE PARSER16_TOK_COLON atype
    {
        xtracer.Trace("parser.p_var_variable_colon_symbol ENTER (var)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewVariable($1.Val, parser17AtypeToString($3)), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    ;

simplevar:
    PARSER16_TOK_VARIABLE
    {
        xtracer.Trace("parser.p_simplevar_variable ENTER (simplevar)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewVariable($1.Val, "S"), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_VARIABLE PARSER16_TOK_COLON SYMBOLx
    {
        xtracer.Trace("parser.p_simplevar_variable_colon_symbol ENTER (simplevar)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewVariable($1.Val, $3.Val), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    ;

vars:
    var
    {
        xtracer.Trace("parser.p_vars_var ENTER (vars)")
        $$ = []Node{$1}
    }
    | vars PARSER16_TOK_COMMA var
    {
        xtracer.Trace("parser.p_vars_vars_comma_var ENTER (vars)")
        $$ = append($1, $3)
    }
    ;

simplevars:
    simplevar
    {
        xtracer.Trace("parser.p_simplevars_simplevar ENTER (simplevars)")
        $$ = []Node{$1}
    }
    | simplevars PARSER16_TOK_COMMA simplevar
    {
        xtracer.Trace("parser.p_simplevars_simplevars_comma_simplevar ENTER (simplevars)")
        $$ = append($1, $3)
    }
    ;

terms:
    /* empty */
    {
        xtracer.Trace("parser.p_terms ENTER (terms)")
        $$ = nil
    }
    | term
    {
        xtracer.Trace("parser.p_terms_term ENTER (terms)")
        $$ = []Node{$1}
    }
    | terms PARSER16_TOK_COMMA term
    {
        xtracer.Trace("parser.p_terms_terms_term ENTER (terms)")
        $$ = append($1, $3)
    }
    ;

tapp:
    SYMBOLx
    {
        xtracer.Trace("parser.p_tapp_symbol ENTER (tapp)")
        a := parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol($1.Val, nil))
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1)) // Python: get_lineno(p,1)
        $$ = a
    }
    | SYMBOLx targs
    {
        xtracer.Trace("parser.p_tapp_symbol_targs ENTER (tapp)")
        args := make([]Node, len($2))
        copy(args, $2)
        a := parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol($1.Val, nil), args...)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1)) // Python: get_lineno(p,1)
        $$ = a
    }
    | PARSER16_TOK_LPAREN var infix var PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_tapp_lp_symbol_infix_symbol_rp ENTER (tapp)")
        a := parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol($3, nil), $2, $4)
        a.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
        $$ = a
    }
    ;

tterm:
    tapp
    {
        xtracer.Trace("parser.p_tterm_term ENTER (tterm)")
        $$ = $1
    }
    | tapp PARSER16_TOK_COLON atype
    {
        xtracer.Trace("parser.p_tterm_term_colon_symbol ENTER (tterm)")
        if app, ok := $1.(*App); ok {
            app.ASort = $3
        }
        $$ = $1
    }
    ;

tterms:
    tterm
    {
        xtracer.Trace("parser.p_tterms_tterm ENTER (tterms)")
        $$ = []Node{$1}
    }
    | tterms PARSER16_TOK_COMMA tterm
    {
        xtracer.Trace("parser.p_tterms_tterms_comma_tterm ENTER (tterms)")
        $$ = append($1, $3)
    }
    ;

targs:
    PARSER16_TOK_LPAREN PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_targs_lparen_rparen ENTER (targs)")
        $$ = nil
    }
    | PARSER16_TOK_LPAREN tsyms PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_targs_lparen_tsyms_rparen ENTER (targs)")
        $$ = $2
    }
    ;

tsyms:
    var
    {
        xtracer.Trace("parser.p_tsyms_tsym ENTER (tsyms)")
        $$ = []Node{$1}
    }
    | tsyms PARSER16_TOK_COMMA var
    {
        xtracer.Trace("parser.p_tsyms_tsyms_comma_tsym ENTER (tsyms)")
        $$ = append($1, $3)
    }
    ;

term:
    aterm
    {
        xtracer.Trace("parser.p_term_aterm ENTER (term)")
        $$ = $1
    }
    | var
    {
        xtracer.Trace("parser.p_term_var ENTER (term)")
        $$ = $1
    }
    | PARSER16_TOK_OLD aterm
    {
        xtracer.Trace("parser.p_aterm_old_symbol ENTER (term)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewOld($2), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_LPAREN PARSER16_TOK_DOLLAR SYMBOLx simplevars PARSER16_TOK_DOT fmla PARSER16_TOK_RPAREN PARSER16_TOK_LPAREN terms PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_term_namedbinder_vars_dot_term ENTER (term)")
        binder := parser16Acfg(parser16lex).NewNamedBinder($3.Val, $4, $6)
        binder.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        $$ = parser16Acfg(parser16lex).NewApp(binder, $9...)
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | PARSER16_TOK_DOLLAR SYMBOLx PARSER16_TOK_DOT fmla     %prec PARSER16_TOK_SEMI
    {
        xtracer.Trace("parser.p_term_namedbinder_dot_fmla ENTER (term)")
        $$ = parser16Acfg(parser16lex).NewNamedBinder($2.Val, nil, $4)
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_DOLLAR SYMBOLx PARSER16_TOK_DOLLAR fmla   %prec PARSER16_TOK_SEMI
    {
        xtracer.Trace("parser.p_term_namedbinder_dollar_fmla ENTER (term)")
        $$ = parser16Acfg(parser16lex).NewNamedBinder($2.Val, nil, $4)
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_LPAREN term PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_term_lp_term_lp ENTER (term)")
        $$ = $2
    }
    | term PARSER16_TOK_PLUS term
    {
        xtracer.Trace("parser.p_term_term_PLUS_term ENTER (term)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol("+", nil), $1, $3), tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | term PARSER16_TOK_MINUS term
    {
        xtracer.Trace("parser.p_term_term_MINUS_term ENTER (term)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol("-", nil), $1, $3), tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | term PARSER16_TOK_TIMES term
    {
        xtracer.Trace("parser.p_term_term_TIMES_term ENTER (term)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol("*", nil), $1, $3), tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | term PARSER16_TOK_DIV term
    {
        xtracer.Trace("parser.p_term_term_DIV_term ENTER (term)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol("/", nil), $1, $3), tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | term PARSER16_TOK_IF fmla PARSER16_TOK_ELSE term
    {
        xtracer.Trace("parser.p_term_if_fmla_else_term ENTER (term)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewIte($3, $1, $5), tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    ;

relop:
    PARSER16_TOK_EQ
    {
        xtracer.Trace("parser.p_relop_eq ENTER (relop)")
        $$ = TokenInfo{Val: "=", Line: $1.Line}
    }
    | PARSER16_TOK_LE
    {
        xtracer.Trace("parser.p_relop_le ENTER (relop)")
        $$ = TokenInfo{Val: "<=", Line: $1.Line}
    }
    | PARSER16_TOK_LT
    {
        xtracer.Trace("parser.p_relop_lt ENTER (relop)")
        $$ = TokenInfo{Val: "<", Line: $1.Line}
    }
    | PARSER16_TOK_GE
    {
        xtracer.Trace("parser.p_relop_ge ENTER (relop)")
        $$ = TokenInfo{Val: ">=", Line: $1.Line}
    }
    | PARSER16_TOK_GT
    {
        xtracer.Trace("parser.p_relop_gt ENTER (relop)")
        $$ = TokenInfo{Val: ">", Line: $1.Line}
    }
    | PARSER16_TOK_PTO
    {
        xtracer.Trace("parser.p_relop_pto ENTER (relop)")
        $$ = TokenInfo{Val: "*>", Line: $1.Line}
    }
    ;

infix:
    PARSER16_TOK_PLUS   { xtracer.Trace("parser.p_infix_plus ENTER (infix)"); $$ = "+" }
    | PARSER16_TOK_MINUS { xtracer.Trace("parser.p_infix_minus ENTER (infix)"); $$ = "-" }
    | PARSER16_TOK_TIMES { xtracer.Trace("parser.p_infix_times ENTER (infix)"); $$ = "*" }
    | PARSER16_TOK_DIV   { xtracer.Trace("parser.p_infix_div ENTER (infix)"); $$ = "/" }
    ;

assert_rhs:
    PARSER16_TOK_LCB requires modifies ensures PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_assert_rhs_lcb_requires_modifies_ensures_rcb ENTER (assert_rhs)")
        $$ = parser16Acfg(parser16lex).NewRME($2, $3, $4)
    }
    |
    fmla
    {
        xtracer.Trace("parser.p_assert_rhs_fmla ENTER (assert_rhs)")
        $$ = checkNonTemporal($1)
    }
    ;

state_expr:
    PARSER16_TOK_TRUE
    {
        xtracer.Trace("parser.p_state_expr_true ENTER (state_expr)")
        $$ = parser16Acfg(parser16lex).NewAnd()
    }
    | PARSER16_TOK_FALSE
    {
        xtracer.Trace("parser.p_state_expr_false ENTER (state_expr)")
        $$ = parser16Acfg(parser16lex).NewOr()
    }
    | SYMBOLx
    {
        xtracer.Trace("parser.p_state_expr_symbol ENTER (state_expr)")
        $$ = parser16Acfg(parser16lex).NewAtom($1.Val)
    }
    | SYMBOLx PARSER16_TOK_LPAREN state_expr PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_state_expr_symbol_lparen_state_expr_rparen ENTER (state_expr)")
        $$ = parser16Acfg(parser16lex).NewAtom($1.Val, $3)
    }
    | state_expr PARSER16_TOK_OR state_expr
    {
        xtracer.Trace("parser.p_state_expr_state_expr_or_state_expr ENTER (state_expr)")
        if orNode, ok := $1.(*Or); ok {
            orNode.Terms = append(orNode.Terms, $3)
            $$ = orNode
        } else {
            $$ = parser16Acfg(parser16lex).NewOr($1, $3)
        }
    }
    | PARSER16_TOK_LCB requires modifies ensures PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_state_expr_lcb_requires_modifies_ensures_rcb ENTER (state_expr)")
        $$ = parser16Acfg(parser16lex).NewRME($2, $3, $4)
    }
    | PARSER16_TOK_ENTRY
    {
        xtracer.Trace("parser.p_state_expr_entry ENTER (state_expr)")
        $$ = parser16Acfg(parser16lex).NewRME(parser16Acfg(parser16lex).NewAnd(), nil, parser16Acfg(parser16lex).NewAnd())
    }
    ;

upaxes:
    /* empty */
    {
        xtracer.Trace("parser.p_upaxes ENTER (upaxes)")
        $$ = nil
    }
    | upaxes upax
    {
        xtracer.Trace("parser.p_upaxes_upaxes_upax ENTER (upaxes)")
        $$ = append($1, $2)
    }
    ;

upax:
    PARSER16_TOK_PARAMS tterms PARSER16_TOK_IN action PARSER16_TOK_ARROW requires ensures
    {
        xtracer.Trace("parser.p_upax_params_apps_in_action_arrow_ensures_fmla ENTER (upax)")
        cfg := parser16Acfg(parser16lex)
        params := cfg.NewConstantDecl($2...)
        $$ = cfg.NewUpdatePattern(params, $4, $6, $7)
    }
    ;

requires:
    /* empty */
    {
        xtracer.Trace("parser.p_requires ENTER (requires)")
        $$ = parser16Acfg(parser16lex).NewAnd()
    }
    | PARSER16_TOK_REQUIRES fmla
    {
        xtracer.Trace("parser.p_requires_requires_fmla ENTER (requires)")
        $$ = checkNonTemporal($2)
    }
    ;

modifies:
    /* empty */
    {
        xtracer.Trace("parser.p_modifies ENTER (modifies)")
        $$ = nil
    }
    | PARSER16_TOK_MODIFIES PARSER16_TOK_LCB PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_modifies_modifies_lcb_rcb ENTER (modifies)")
        $$ = []Node{}
    }
    | PARSER16_TOK_MODIFIES PARSER16_TOK_TIMES
    {
        xtracer.Trace("parser.p_modifies_modifies_times ENTER (modifies)")
        $$ = nil
    }
    | PARSER16_TOK_MODIFIES atoms
    {
        xtracer.Trace("parser.p_modifies_modifies_atoms ENTER (modifies)")
        $$ = $2
    }
    ;

ensures:
    PARSER16_TOK_ENSURES fmla
    {
        xtracer.Trace("parser.p_ensures_ensures_fmla ENTER (ensures)")
        $$ = checkNonTemporal($2)
    }
    ;

atoms:
    atom
    {
        xtracer.Trace("parser.p_atoms_atom ENTER (atoms)")
        $$ = []Node{$1}
    }
    | atoms PARSER16_TOK_COMMA atom
    {
        xtracer.Trace("parser.p_atoms_atoms_atom ENTER (atoms)")
        $$ = append($1, $3)
    }
    ;

app:
    SYMBOLx
    {
        xtracer.Trace("parser.p_app_symbol ENTER (app)")
        // Python: p[0].lineno = get_lineno(p,1)
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol($1.Val, nil)), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | SYMBOLx PARSER16_TOK_LPAREN terms PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_app_symbol_lp_terms_rp ENTER (app)")
        // Python: p[0].lineno = get_lineno(p,1)
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol($1.Val, nil), $3...), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | term infix term
    {
        xtracer.Trace("parser.p_app_term_infix_term ENTER (app)")
        $$ = parser16Acfg(parser16lex).NewApp(parser16Acfg(parser16lex).NewSymbol($2, nil), $1, $3)
    }
    ;

apps:
    app
    {
        xtracer.Trace("parser.p_apps_app ENTER (apps)")
        $$ = []Node{$1}
    }
    | apps PARSER16_TOK_COMMA app
    {
        xtracer.Trace("parser.p_apps_apps_app ENTER (apps)")
        $$ = append($1, $3)
    }
    ;

fmla:
    term
    {
        xtracer.Trace("parser.p_fmla_term ENTER (fmla)")
        $$ = AppToAtom($1)
    }
    | term relop term
    {
        xtracer.Trace("parser.p_fmla_term_relop_term ENTER (fmla)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewAtom($2.Val, $1, $3), tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | term PARSER16_TOK_TILDAEQ term
    {
        xtracer.Trace("parser.p_fmla_term_tildaeq_term ENTER (fmla)")
        eq := parser16NodeAt(parser16Acfg(parser16lex).NewAtom("=", $1, $3), nodeLineno($1))
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewNot(eq), nodeLineno($1))
    }
    | PARSER16_TOK_LPAREN fmla PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_fmla_lparen_fmla_rparen ENTER (fmla)")
        $$ = $2
    }
    | PARSER16_TOK_TRUE
    {
        xtracer.Trace("parser.p_fmla_true ENTER (fmla)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewAnd(), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_FALSE
    {
        xtracer.Trace("parser.p_fmla_false ENTER (fmla)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewOr(), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_TILDA fmla
    {
        xtracer.Trace("parser.p_fmla_not_fmla ENTER (fmla)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewNot($2), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | fmla PARSER16_TOK_AND fmla
    {
        xtracer.Trace("parser.p_fmla_fmla_and_fmla ENTER (fmla)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewAnd($1, $3), tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | fmla PARSER16_TOK_OR fmla
    {
        xtracer.Trace("parser.p_fmla_fmla_or_fmla ENTER (fmla)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewOr($1, $3), tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | fmla PARSER16_TOK_ARROW fmla
    {
        xtracer.Trace("parser.p_fmla_fmla_arrow_fmla ENTER (fmla)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewImplies($1, $3), tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | fmla PARSER16_TOK_IFF fmla
    {
        xtracer.Trace("parser.p_fmla_fmla_iff_fmla ENTER (fmla)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewIff($1, $3), tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    | PARSER16_TOK_FORALL simplevars PARSER16_TOK_DOT fmla
    {
        xtracer.Trace("parser.p_fmla_forall_vars_dot_fmla ENTER (fmla)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewForall($2, $4), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_EXISTS simplevars PARSER16_TOK_DOT fmla
    {
        xtracer.Trace("parser.p_fmla_exists_vars_dot_fmla ENTER (fmla)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewExists($2, $4), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_GLOBALLY fmla
    {
        xtracer.Trace("parser.p_fmla_globally_fmla ENTER (fmla)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewGlobally($2), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    | PARSER16_TOK_EVENTUALLY fmla
    {
        xtracer.Trace("parser.p_fmla_eventually_fmla ENTER (fmla)")
        $$ = parser16NodeAt(parser16Acfg(parser16lex).NewEventually($2), tok16Lineno(parser16lex.(*parser16LexAdapter), $1))
    }
    ;

cdefn:
    atom PARSER16_TOK_EQ expr
    {
        xtracer.Trace("parser.p_cdefn_atom_expr ENTER (cdefn)")
        $$ = parser16Acfg(parser16lex).NewDefinition(AppToAtom($1), $3)
        $$.SetLineno(tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
    }
    ;

cdefns:
    cdefn
    {
        xtracer.Trace("parser.p_cdefns_cdefn ENTER (cdefns)")
        $$ = []Node{$1}
    }
    | cdefns PARSER16_TOK_COMMA cdefn
    {
        xtracer.Trace("parser.p_cdefns_cdefns_comma_cdefn ENTER (cdefns)")
        $$ = append($1, $3)
    }
    ;

expr:
    PARSER16_TOK_LCB fmla PARSER16_TOK_RCB
    {
        xtracer.Trace("parser.p_expr_fmla ENTER (expr)")
        lit := parser16Acfg(parser16lex).NewLiteral(1, checkNonTemporal($2))
        $$ = parser16Acfg(parser16lex).NewNamedSpace(lit)
    }
    | exprterm
    {
        xtracer.Trace("parser.p_expr_exprterm ENTER (expr)")
        lit := parser16Acfg(parser16lex).NewLiteral(1, AppToAtom($1))
        $$ = parser16Acfg(parser16lex).NewNamedSpace(lit)
    }
    | exprterm relop exprterm
    {
        xtracer.Trace("parser.p_expr_exprterm_relop_exprterm ENTER (expr)")
        atom := parser16NodeAt(parser16Acfg(parser16lex).NewAtom($2.Val, $1, $3), tok16Lineno(parser16lex.(*parser16LexAdapter), $2))
        lit := parser16Acfg(parser16lex).NewLiteral(1, atom)
        $$ = parser16Acfg(parser16lex).NewNamedSpace(lit)
    }
    | exprterm PARSER16_TOK_TILDAEQ exprterm
    {
        xtracer.Trace("parser.p_expr_exprterm_tildaeq_exprterm ENTER (expr)")
        atom := parser16Acfg(parser16lex).NewAtom("=", $1, $3)
        lit := parser16Acfg(parser16lex).NewLiteral(0, atom)
        $$ = parser16Acfg(parser16lex).NewNamedSpace(lit)
    }
    | PARSER16_TOK_TILDA expr
    {
        xtracer.Trace("parser.p_expr_tilda_atom ENTER (expr)")
        if ns, ok := $2.(*NamedSpace); ok {
            if lit, ok := ns.Lit.(*Literal); ok {
                $$ = parser16Acfg(parser16lex).NewNamedSpace(parser16Acfg(parser16lex).NewLiteral(1-lit.Polarity, lit.Atom))
            } else {
                $$ = $2
            }
        } else {
            $$ = $2
        }
    }
    | PARSER16_TOK_LPAREN expr PARSER16_TOK_RPAREN
    {
        xtracer.Trace("parser.p_expr_lparen_expr_rparen ENTER (expr)")
        $$ = $2
    }
    | prod
    {
        xtracer.Trace("parser.p_expr_prod ENTER (expr)")
        $$ = parser16Acfg(parser16lex).NewProductSpace($1...)
    }
    | sum
    {
        xtracer.Trace("parser.p_expr_sum ENTER (expr)")
        $$ = parser16Acfg(parser16lex).NewSumSpace($1...)
    }
    ;

exprterm:
    aterm
    {
        xtracer.Trace("parser.p_exprterm_aterm ENTER (exprterm)")
        $$ = $1
    }
    | var
    {
        xtracer.Trace("parser.p_exprterm_var ENTER (exprterm)")
        $$ = $1
    }
    ;

prod:
    expr PARSER16_TOK_TIMES expr
    {
        xtracer.Trace("parser.p_prod_expr_expr ENTER (prod)")
        $$ = []Node{$1, $3}
    }
    | prod PARSER16_TOK_TIMES expr
    {
        xtracer.Trace("parser.p_prod_prod_expr ENTER (prod)")
        $$ = append($1, $3)
    }
    ;

sum:
    expr PARSER16_TOK_PLUS expr
    {
        xtracer.Trace("parser.p_sum_expr_expr ENTER (sum)")
        $$ = []Node{$1, $3}
    }
    | sum PARSER16_TOK_PLUS expr
    {
        xtracer.Trace("parser.p_sum_sum_expr ENTER (sum)")
        $$ = append($1, $3)
    }
    ;

%%
