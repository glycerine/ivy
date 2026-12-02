package webui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	goivy "github.com/glycerine/ivy/goivy"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	//iu "github.com/glycerine/ivy/goivy/ivyutils"
)

// Event is a server-sent event delivered to the browser over SSE.
type Event struct {
	Type string      `json:"type"`
	Data interface{} `json:"data"`
}

// Session holds the state for one interactive verification session.
type Session struct {
	Cfg *goivy.Config

	ID                  string
	Graph               *WebUIAnalysisGraphState   // ARG state
	ConceptSess         *ConceptInteractiveSession // concept graph state (uses Z3 via WebUIAlpha)
	SimpleSess          *ConceptSession            // legacy simple session (for API compat)
	SavedConceptDomains map[string]*ConceptDomain  // browser-visible saved concept domains
	Events              chan Event                 // buffered SSE channel
	EventSink           func(Event)                // optional in-process event mirror for js/wasm
	mu                  sync.Mutex
	FilePath            string // last loaded file path
	FileContent         string // file content (when uploaded via browser)
	ActiveIsolate       string
	AvailableIsolates   []string
	toggles             *Toggles
	WebUIProofStack     *WebUIProofStack
	ProofMgr            *goivy.ProofManager // live proof state (goals + reachability graph)
	CompiledModule      *goivy.Module       // populated by full compiler pipeline
	CompiledSig         *goivy.Sig          // populated by full compiler pipeline
	InductionModule     *goivy.Module       // proof-checking module; may differ from concrete test wrappers
	InductionSig        *goivy.Sig          // signature for InductionModule
	SourceModule        *goivy.Module       // pre-isolate compile used for source-level UI operations
	SourceSig           *goivy.Sig          // pre-isolate signature used by Diagram Domain
	OriginalConjs       []*goivy.LabeledFormula
	AG                  *goivy.AnalysisGraph // persistent analysis graph for interactive verification
	AGUI                *AnalysisGraphUI     // ARG navigation UI (delegates to AG)
	CTIUI               *CTIAnalysisGraphUI  // CTI/invariant workflow UI
	SheetUIs            map[string]*AnalysisGraphUI
	sheetCounter        int
	SelectedAbstractor  string
	TransitionLogFile   string
	ReachableUI         *AnalysisGraphUI
	EventViewer         *EventTraceViewer

	pendingInterpolants       map[string]pendingInterpolant
	pendingInterpolantCounter int
}

const rootSheetID = "sheet-1"

type pendingInterpolant struct {
	Expr    goivy.Expr
	Display string
}

// NoIsolatesFoundChoice is a Web UI/API sentinel, not an Ivy isolate name.
// Ivy 1.7 creates an implicit internal "this" isolate even when the source
// declares no isolates. The UI shows this sentinel so users do not have to pick
// a synthetic isolate name, while the compiler still follows Ivy's normal
// implicit-isolate path for checking semantics.
const NoIsolatesFoundChoice = "no_isolates_found"

// NewSession creates a new verification session with the given id.
func NewSession(cfg *goivy.Config, id string) *Session {
	return &Session{
		Cfg:                 cfg,
		ID:                  id,
		Events:              make(chan Event, 64),
		Graph:               NewWebUIAnalysisGraphState(),
		SimpleSess:          NewConceptSession(),
		SavedConceptDomains: make(map[string]*ConceptDomain),
		SheetUIs:            make(map[string]*AnalysisGraphUI),
		sheetCounter:        1,
		EventViewer:         NewEventTraceViewer(),
		pendingInterpolants: make(map[string]pendingInterpolant),
	}
}

func (s *Session) SetEventSink(sink func(Event)) {
	s.EventSink = sink
}

func cloneWebUIConfigForLoad(base *goivy.Config, isolate string) *goivy.Config {
	cfg := goivy.NewConfig()
	if base != nil {
		copied := *base
		cfg = &copied
		if base.SolverOpts != nil {
			solver := *base.SolverOpts
			cfg.SolverOpts = &solver
		} else {
			cfg.SolverOpts = goivy.DefaultSolverOptions()
		}
		if base.IsolateCfg != nil {
			isolateCfg := *base.IsolateCfg
			isolateCfg.StripAddedSymbols = append([]*goivy.Const{}, base.IsolateCfg.StripAddedSymbols...)
			isolateCfg.VPrivates = make(map[string]bool, len(base.IsolateCfg.VPrivates))
			for k, v := range base.IsolateCfg.VPrivates {
				isolateCfg.VPrivates[k] = v
			}
			cfg.IsolateCfg = &isolateCfg
		} else {
			cfg.IsolateCfg = goivy.NewIsolateConfig()
		}
	}

	iuCfg := goivy.NewIvyUtilsConfig()
	astCfg := goivy.NewAstConfig()
	astCfg.IuCfg = iuCfg
	actCfg := goivy.NewActionsConfig()
	actCfg.IuCfg = iuCfg
	cfg.IuCfg = iuCfg
	cfg.AstCfg = astCfg
	cfg.ActCfg = actCfg
	cfg.ProofCfg = goivy.TacticNewConfig()
	cfg.GlobalIncluded = make(map[string]bool)
	cfg.Isolate = strings.TrimSpace(isolate)
	if base != nil {
		cfg.StandardLibrary = base.StandardLibrary
	}
	return cfg
}

func (s *Session) compileIvySource(filename string, content []byte, isolate string) (*goivy.Module, *goivy.Sig, error) {
	return s.compileIvySourceWithCreateIsolate(filename, content, isolate, true)
}

func (s *Session) compileIvySourceWithCreateIsolate(filename string, content []byte, isolate string, createIsolate bool) (*goivy.Module, *goivy.Sig, error) {
	if s.Cfg != nil && s.Cfg.StandardLibrary == nil {
		_ = goivy.PreloadStandardLibrary(s.Cfg)
	}
	sig := goivy.NewSig()
	mod := goivy.New()
	cfg := cloneWebUIConfigForLoad(s.Cfg, isolate)
	if cfg.ExtAction == "" {
		cfg.ExtAction = CompileKwargs["ext"]
	}
	mod.Cfg = cfg
	mod.Sig = sig

	goivy.RegisterTactics(mod.Cfg.ProofCfg, mod)
	if err := goivy.SourceString(filename, webUIIvySource(content), mod, sig, map[string]interface{}{
		"create_isolate": createIsolate,
	}); err != nil {
		return nil, nil, err
	}
	return mod, sig, nil
}

func (s *Session) compileAbstractInductionWrapperSource(filename string, content []byte, isolate string) (*goivy.Module, *goivy.Sig, int, error) {
	if s.Cfg != nil && s.Cfg.StandardLibrary == nil {
		_ = goivy.PreloadStandardLibrary(s.Cfg)
	}
	sig := goivy.NewSig()
	mod := goivy.New()
	cfg := cloneWebUIConfigForLoad(s.Cfg, isolate)
	if cfg.ExtAction == "" {
		cfg.ExtAction = CompileKwargs["ext"]
	}
	mod.Cfg = cfg
	mod.Sig = sig

	goivy.RegisterTactics(mod.Cfg.ProofCfg, mod)
	var result *goivy.ParseResult
	var parseErr error
	cfg.IuCfg.WithSourceFile(filename, func() {
		result, parseErr = goivy.ReadModuleFromNamedString(filename, webUIIvySource(content), false, cfg)
	})
	if parseErr != nil {
		return nil, nil, 0, parseErr
	}
	decls, stripped := webUIStripLocalInterpretOnlyWrapperDecls(filename, result.Decls)
	if stripped == 0 {
		return nil, nil, 0, nil
	}
	if err := goivy.IvyCompileWithDefined(decls, result.DefinedNames(), mod, true); err != nil {
		return nil, nil, 0, err
	}
	return mod, sig, stripped, nil
}

func webUIStripLocalInterpretOnlyWrapperDecls(filename string, decls []goivy.Node) ([]goivy.Node, int) {
	if filename == "" || len(decls) == 0 {
		return decls, 0
	}
	kept := make([]goivy.Node, 0, len(decls))
	localDecls := 0
	localInterprets := 0
	includedDecls := 0
	for _, decl := range decls {
		if webUINodeIsFromFile(decl, filename) {
			localDecls++
			if _, ok := decl.(*goivy.InterpretDecl); ok {
				localInterprets++
				continue
			}
			return decls, 0
		}
		includedDecls++
		kept = append(kept, decl)
	}
	if localInterprets == 0 || localDecls != localInterprets || includedDecls == 0 {
		return decls, 0
	}
	return kept, localInterprets
}

func webUINodeIsFromFile(node goivy.Node, filename string) bool {
	if node == nil {
		return false
	}
	return webUISameFilename(node.GetLineno().Filename, filename)
}

func webUISameFilename(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	return errA == nil && errB == nil && filepath.Clean(aa) == filepath.Clean(bb)
}

func (s *Session) inductionCheckModule() *goivy.Module {
	if s != nil && s.InductionModule != nil {
		return s.InductionModule
	}
	if s == nil {
		return nil
	}
	return s.CompiledModule
}

func webUIIvySource(content []byte) string {
	source := string(content)
	source = strings.TrimPrefix(source, "\ufeff")
	if strings.HasPrefix(source, "#lang ivy") {
		return source
	}
	return "#lang ivy1.7\n" + source
}

func webUIIsolateNames(mod *goivy.Module) []string {
	if mod == nil || mod.Isolates.Len() == 0 {
		return nil
	}
	names := make([]string, 0, mod.Isolates.Len())
	for name, iso := range mod.Isolates.All() {
		if name == "this" && webUIImplicitThisIsolate(iso) {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return append([]string{}, names...)
}

func stringInSlice(xs []string, needle string) bool {
	for _, x := range xs {
		if x == needle {
			return true
		}
	}
	return false
}

func webUIImplicitThisIsolate(iso *goivy.IsolateDef) bool {
	if iso == nil || iso.WithArgs != 0 || iso.Trusted || iso.IsObject || len(iso.Elems) != 2 {
		return false
	}
	return goivy.NodeRep(iso.Elems[0]) == "this" && goivy.NodeRep(iso.Elems[1]) == "this"
}

func (s *Session) compileIvyDecls(decls []goivy.Node, isolate string) (*goivy.Module, *goivy.Sig, error) {
	sig := goivy.NewSig()
	mod := goivy.New()
	cfg := cloneWebUIConfigForLoad(s.Cfg, isolate)
	if cfg.ExtAction == "" {
		cfg.ExtAction = CompileKwargs["ext"]
	}
	mod.Cfg = cfg
	mod.Sig = sig

	goivy.RegisterTactics(mod.Cfg.ProofCfg, mod)
	if err := goivy.IvyCompile(decls, mod, true); err != nil {
		return nil, nil, err
	}
	return mod, sig, nil
}

// LoadFile loads an Ivy source file by path into this session.
// LoadFile records the file path for display purposes only.
// The actual file content comes from the browser via LoadFileContent.
func (s *Session) LoadFile(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if path == "" {
		return fmt.Errorf("empty file path")
	}
	s.FilePath = path
	s.emit(Event{Type: "file_loaded", Data: map[string]string{"path": path}})
	return nil
}

// LoadFileContent loads an Ivy source file from in-memory content
// (used when the browser uploads a file via multipart form).
// It parses the file to extract types, relations, and actions
// to populate the concept domain and ARG.
func (s *Session) LoadFileContent(filename string, content []byte) error {
	return s.LoadFileContentWithIsolate(filename, content, "")
}

func (s *Session) invalidateCachedModelStateLocked() {
	s.Graph = NewWebUIAnalysisGraphState()
	s.ConceptSess = nil
	s.SimpleSess = NewConceptSession()
	s.ActiveIsolate = ""
	s.AvailableIsolates = nil
	s.toggles = nil
	s.WebUIProofStack = nil
	s.ProofMgr = nil
	s.CompiledModule = nil
	s.CompiledSig = nil
	s.InductionModule = nil
	s.InductionSig = nil
	s.SourceModule = nil
	s.SourceSig = nil
	s.OriginalConjs = nil
	s.AG = nil
	s.AGUI = nil
	s.CTIUI = nil
	s.SheetUIs = make(map[string]*AnalysisGraphUI)
	s.sheetCounter = 1
	s.ReachableUI = nil
}

// LoadFileContentWithIsolate is LoadFileContent plus the Web UI isolate choice.
// In addition to real Ivy isolate names, the UI may pass NoIsolatesFoundChoice
// for files that declare no user isolates. That sentinel remains a UI/API
// label; internally the compiler still creates Ivy's implicit "this" isolate.
func (s *Session) LoadFileContentWithIsolate(filename string, content []byte, isolate string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if filename == "" {
		return fmt.Errorf("empty filename")
	}
	s.FilePath = filename
	s.FileContent = string(content)
	s.invalidateCachedModelStateLocked()

	// ======================================================================
	// FULL COMPILER PIPELINE: parse → compile → module → concept domain.
	// The discovery pass below compiles without applying CreateIsolate so the
	// web UI can distinguish real user isolates from Ivy's implicit "this".
	// ======================================================================

	// First compile without applying CreateIsolate. Ivy still records the
	// implicit compiler-created "this" isolate in the module, which lets the
	// web UI distinguish "the source declared no isolates" from real isolate
	// declarations before choosing the final load mode.
	requestedIsolate := strings.TrimSpace(isolate)
	if requestedIsolate == "" && s.Cfg != nil {
		requestedIsolate = strings.TrimSpace(s.Cfg.Isolate)
	}

	mod, sig, compileErr := s.compileIvySourceWithCreateIsolate(filename, content, "", false)
	if compileErr != nil {
		s.emit(Event{Type: "compiler_error", Data: map[string]string{
			"phase": "compile", "error": compileErr.Error(),
		}})
		return fmt.Errorf("compile: %w", compileErr)
	}
	sourceMod, sourceSig := mod, sig
	availableIsolates := webUIIsolateNames(mod)
	activeIsolate := requestedIsolate
	if activeIsolate != "" && activeIsolate != "this" && activeIsolate != NoIsolatesFoundChoice && !stringInSlice(availableIsolates, activeIsolate) {
		activeIsolate = ""
	}
	if len(availableIsolates) == 0 && (activeIsolate == "" || activeIsolate == "this" || activeIsolate == NoIsolatesFoundChoice) {
		activeIsolate = NoIsolatesFoundChoice
		availableIsolates = []string{NoIsolatesFoundChoice}
		mod, sig, compileErr = s.compileIvySource(filename, content, "")
		if compileErr != nil {
			s.emit(Event{Type: "compiler_error", Data: map[string]string{
				"phase": "compile", "error": compileErr.Error(),
			}})
			return fmt.Errorf("compile: %w", compileErr)
		}
	} else if activeIsolate == NoIsolatesFoundChoice {
		if len(availableIsolates) != 0 {
			err := fmt.Errorf("%s is only valid when the source declares no isolates", NoIsolatesFoundChoice)
			s.emit(Event{Type: "compiler_error", Data: map[string]string{
				"phase": "compile", "error": err.Error(),
			}})
			return err
		}
		availableIsolates = []string{NoIsolatesFoundChoice}
		mod, sig, compileErr = s.compileIvySource(filename, content, "")
		if compileErr != nil {
			s.emit(Event{Type: "compiler_error", Data: map[string]string{
				"phase": "compile", "error": compileErr.Error(),
			}})
			return fmt.Errorf("compile: %w", compileErr)
		}
	} else {
		if activeIsolate == "" && len(availableIsolates) > 0 {
			activeIsolate = availableIsolates[0]
		}
		if activeIsolate != "" {
			mod, sig, compileErr = s.compileIvySource(filename, content, activeIsolate)
			if compileErr != nil {
				s.emit(Event{Type: "compiler_error", Data: map[string]string{
					"phase": "compile", "error": compileErr.Error(),
				}})
				return fmt.Errorf("compile: %w", compileErr)
			}
			availableIsolates = webUIIsolateNames(mod)
		}
	}
	if activeIsolate != "" && activeIsolate != NoIsolatesFoundChoice {
		if _, ok := mod.Isolates.Get2(activeIsolate); !ok {
			err := fmt.Errorf("undefined isolate: %s", activeIsolate)
			s.emit(Event{Type: "compiler_error", Data: map[string]string{
				"phase": "compile", "error": err.Error(),
			}})
			return err
		}
	}

	// Step 3: Extract sort and symbol info from the compiled signature.
	sortMap := make(map[string]goivy.Sort)
	for name, sort := range sig.Sorts.All() {
		sortMap[name] = sort
	}
	symbolMap := make(map[string]*goivy.Const)
	var relations []RelationInfo
	var actionNames []string
	for name, entry := range sig.Symbols.All() {
		if entry == nil || entry.Sort == nil {
			continue
		}
		if c, ok := entry.Sort.(goivy.Sort); ok {
			symbolMap[name] = goivy.NewConst(name, c)
		}
		// Collect relation info for the simple session
		if fs, ok := entry.Sort.(*goivy.LogicFunctionSort); ok {
			ri := RelationInfo{Name: name}
			dom := fs.Domain()
			for i, d := range dom {
				vname := string(rune('X' + i))
				ri.Params = append(ri.Params, ParamInfo{Name: vname, Sort: d.String()})
			}
			relations = append(relations, ri)
		}
	}
	for name := range mod.Actions.All() {
		actionNames = append(actionNames, name)
	}

	// Step 4: Build the simple concept session (for API JSON responses).
	s.SimpleSess = NewConceptSession()
	for name := range sortMap {
		// Skip builtin sorts (like "bool") — Python's initial_concept_domain
		// only includes user-declared sorts as concept graph nodes.
		if name == "bool" {
			continue
		}
		s.SimpleSess.Domain.Concepts[name] = &Concept{
			Name: name, Variables: []string{"X"},
			Formula: "X = X", Sorts: []string{name}, Arity: 1,
		}
		s.SimpleSess.Domain.Nodes = append(s.SimpleSess.Domain.Nodes, name)
	}
	for _, rel := range relations {
		var vars, sortList []string
		for _, p := range rel.Params {
			vars = append(vars, p.Name)
			sortList = append(sortList, p.Sort)
		}
		s.SimpleSess.Domain.Concepts[rel.Name] = &Concept{
			Name: rel.Name, Variables: vars, Arity: len(vars),
			Formula: rel.Name + "(" + strings.Join(vars, ", ") + ")",
			Sorts:   sortList,
		}
		if len(vars) == 1 {
			s.SimpleSess.Domain.NodeLabels = append(s.SimpleSess.Domain.NodeLabels, rel.Name)
		} else if len(vars) == 2 {
			s.SimpleSess.Domain.Edges = append(s.SimpleSess.Domain.Edges, rel.Name)
		}
	}

	// Step 5: Build the real ConceptInteractiveSession with logic.Expr formulas (for Z3).
	var err error
	cdDomain, err := GetInitialConceptDomainE(sortMap, symbolMap)
	if err != nil {
		return err
	}
	s.ConceptSess, err = NewConceptInteractiveSessionE(
		cdDomain, nil, nil, nil, nil, nil, nil, nil, false,
	)
	if err != nil {
		return err
	}

	// Step 6: Store the compiled module for verification operations.
	inductionMod := mod
	inductionSig := sig
	inductionIsolate := activeIsolate
	if inductionIsolate == NoIsolatesFoundChoice {
		inductionIsolate = ""
	}
	if abstractMod, abstractSig, stripped, err := s.compileAbstractInductionWrapperSource(filename, content, inductionIsolate); err != nil {
		s.emit(Event{Type: "status", Data: map[string]string{
			"message": "Could not prepare abstract induction wrapper model: " + err.Error(),
			"level":   "warning",
		}})
	} else if stripped > 0 {
		inductionMod = abstractMod
		inductionSig = abstractSig
	}
	s.CompiledModule = mod
	s.CompiledSig = sig
	s.InductionModule = inductionMod
	s.InductionSig = inductionSig
	s.SourceModule = mod
	s.SourceSig = sig
	if sourceMod != nil && sourceSig != nil {
		s.SourceModule = sourceMod
		s.SourceSig = sourceSig
	}
	s.OriginalConjs = append([]*goivy.LabeledFormula{}, mod.LabeledConjs...)
	s.ActiveIsolate = activeIsolate
	s.AvailableIsolates = availableIsolates

	// Step 6.5: Initialize ProofManager from module conjectures.
	// Python: AnalysisState.__init__ creates self.goal_stack = ProofGoalStack()
	// then push_goal is called for each conjecture during interactive verification.
	// Here we pre-populate with the module's conjectures as initial proof goals.
	s.ProofMgr = goivy.NewProofManager()
	for _, conj := range mod.LabeledConjs {
		if conj.Formula != nil {
			if fmla, ok := conj.Formula.(goivy.Expr); ok {
				s.ProofMgr.Goals.Push(&goivy.ProofGoal{Formula: fmla})
			}
		}
	}
	s.syncProofStack()

	// Step 7: Build the persistent AnalysisGraph.
	// Matches Python: self.g = AnalysisGraph() in ivy_compiler.ivy_new().
	s.AG = goivy.NewAnalysisGraph(s.CompiledModule)
	s.AGUI = NewAnalysisGraphUI()
	s.AGUI.AG = s.AG
	s.AGUI.Mod = s.CompiledModule
	s.AGUI.ConceptDomainFn = s.analysisConceptDomainFactoryLocked()
	s.AGUI.SyncCallback = func() { s.syncARGToGraph() }
	s.SheetUIs = map[string]*AnalysisGraphUI{rootSheetID: s.AGUI}
	s.sheetCounter = 1

	s.CTIUI = NewCTIAnalysisGraphUI(s.CompiledModule)
	s.CTIUI.AnalysisGraphUI.AG = goivy.NewAnalysisGraph(s.CompiledModule)
	s.CTIUI.AnalysisGraphUI.Mod = s.CompiledModule
	s.CTIUI.AnalysisGraphUI.ConceptDomainFn = s.analysisConceptDomainFactoryLocked()
	s.CTIUI.AnalysisGraphUI.SyncCallback = func() {
		if s.CTIUI != nil && s.CTIUI.AnalysisGraphUI != nil {
			s.CTIUI.AnalysisGraphUI.G = AnalysisUIARGState(s.CTIUI.AnalysisGraphUI)
		}
	}
	s.CTIUI.AnalysisGraphUI.AG.AddInitialState(nil, nil)
	s.CTIUI.AnalysisGraphUI.G = AnalysisUIARGState(s.CTIUI.AnalysisGraphUI)
	if err := s.CTIUI.StartCTI(ctiClausesFromModule(s.CompiledModule)); err != nil {
		return err
	}

	// Python's ivy_new() creates an empty ARG — initial state is added
	// lazily by each operation that needs it (e.g., runUPDR, RunCheck).
	s.syncARGToGraph()

	s.emit(Event{Type: "file_loaded", Data: map[string]interface{}{
		"filename":  filename,
		"size":      len(content),
		"sorts":     sortNames(sortMap),
		"relations": relationNames(relations),
		"actions":   actionNames,
		"isolate":   s.ActiveIsolate,
		"isolates":  append([]string{}, s.AvailableIsolates...),
	}})
	return nil
}

// syncARGToGraph converts the persistent AnalysisGraph (s.AG) into the
// lightweight WebUIAnalysisGraphState (s.Graph) for frontend rendering.
func (s *Session) syncARGToGraph() {
	if s.AG == nil {
		return
	}
	if s.AGUI != nil && s.AGUI.AG == s.AG {
		s.Graph = AnalysisUIARGState(s.AGUI)
		return
	}
	s.Graph = ArtToGraphState(s.AG)
}

func (s *Session) ensureRootAnalysisUIRegisteredLocked() {
	if s.SheetUIs == nil {
		s.SheetUIs = make(map[string]*AnalysisGraphUI)
	}
	if s.sheetCounter < 1 {
		s.sheetCounter = 1
	}
	if s.AGUI != nil && s.SheetUIs[rootSheetID] == nil {
		s.SheetUIs[rootSheetID] = s.AGUI
	}
}

func (s *Session) analysisUIForSheetLocked(sheetID string) *AnalysisGraphUI {
	if sheetID == "" {
		sheetID = rootSheetID
	}
	s.ensureRootAnalysisUIRegisteredLocked()
	if ui := s.SheetUIs[sheetID]; ui != nil {
		return ui
	}
	if sheetID == rootSheetID {
		return s.AGUI
	}
	return nil
}

func (s *Session) requireAnalysisUIForSheetLocked(sheetID string) (*AnalysisGraphUI, string, error) {
	if sheetID == "" {
		sheetID = rootSheetID
	}
	ui := s.analysisUIForSheetLocked(sheetID)
	if ui == nil {
		return nil, sheetID, fmt.Errorf("analysis sheet %q is not initialized", sheetID)
	}
	return ui, sheetID, nil
}

func (s *Session) nextAnalysisSheetIDLocked() string {
	s.ensureRootAnalysisUIRegisteredLocked()
	s.sheetCounter++
	return fmt.Sprintf("sheet-%d", s.sheetCounter)
}

func (s *Session) registerAnalysisSheetLocked(ui *AnalysisGraphUI) string {
	sheetID := s.nextAnalysisSheetIDLocked()
	s.SheetUIs[sheetID] = ui
	return sheetID
}

func (s *Session) registerAnalysisSheetAsLocked(sheetID string, ui *AnalysisGraphUI) string {
	if sheetID == "" {
		return s.registerAnalysisSheetLocked(ui)
	}
	s.ensureRootAnalysisUIRegisteredLocked()
	if strings.HasPrefix(sheetID, "sheet-") {
		if n, err := strconv.Atoi(strings.TrimPrefix(sheetID, "sheet-")); err == nil && n > s.sheetCounter {
			s.sheetCounter = n
		}
	}
	s.SheetUIs[sheetID] = ui
	return sheetID
}

func analysisSheetLabel(sheetID string) string {
	if strings.HasPrefix(sheetID, "sheet-") {
		return "Sheet " + strings.TrimPrefix(sheetID, "sheet-")
	}
	return sheetID
}

func (s *Session) analysisConceptDomainFactoryLocked() func() (*CDConceptDomain, error) {
	return func() (*CDConceptDomain, error) {
		return GetInitialConceptDomainE(s.compiledSortMapLocked(), s.compiledSymbolMapLocked())
	}
}

func (s *Session) newAnalysisGraphUIForGraphLocked(ag *goivy.AnalysisGraph) *AnalysisGraphUI {
	ui := NewAnalysisGraphUI()
	ui.AG = ag
	ui.Mod = s.CompiledModule
	if ui.Mod == nil {
		ui.Mod = s.CompiledModule
	}
	ui.ConceptDomainFn = s.analysisConceptDomainFactoryLocked()
	ui.G = AnalysisUIARGState(ui)
	ui.SyncCallback = func() {
		ui.G = AnalysisUIARGState(ui)
	}
	return ui
}

func (s *Session) ensureEventViewerLocked() *EventTraceViewer {
	if s.EventViewer == nil {
		s.EventViewer = NewEventTraceViewer()
	}
	return s.EventViewer
}

func eventSheetResult(result map[string]interface{}, viewer *EventTraceViewer, sheetID string) {
	sheet := viewer.GetSheet(sheetID)
	if sheet == nil {
		return
	}
	result["sheet_id"] = sheet.Name
	result["label"] = sheet.Label
	result["events"] = sheet.Events
	result["patterns"] = append([]string{}, viewer.Patterns...)
	result["trace_text"] = sheet.TraceText
	result["trace_text_detailed"] = sheet.TraceTextDetailed
}

func traceEventsFromActionArg(raw interface{}) ([]*TraceEvent, error) {
	switch v := raw.(type) {
	case []*TraceEvent:
		return v, nil
	case []TraceEvent:
		events := make([]*TraceEvent, 0, len(v))
		for i := range v {
			ev := v[i]
			events = append(events, &ev)
		}
		return events, nil
	case []interface{}:
		events := make([]*TraceEvent, 0, len(v))
		for _, item := range v {
			ev, err := traceEventFromActionArg(item)
			if err != nil {
				return nil, err
			}
			events = append(events, ev)
		}
		return events, nil
	case nil:
		return nil, nil
	default:
		return nil, fmt.Errorf("events_new_sheet: unsupported events payload %T", raw)
	}
}

func traceEventFromActionArg(raw interface{}) (*TraceEvent, error) {
	switch v := raw.(type) {
	case *TraceEvent:
		return v, nil
	case TraceEvent:
		ev := v
		return &ev, nil
	case map[string]interface{}:
		text, _ := v["text"].(string)
		if text == "" {
			return nil, fmt.Errorf("event is missing text")
		}
		ev := NewTraceEvent(text)
		if addr, ok := v["address"].(string); ok {
			ev.Address = addr
		}
		if line, ok := traceEventStringField(v, "line"); ok {
			ev.Line = line
		}
		if kind, ok := v["kind"].(string); ok {
			ev.Kind = kind
		}
		if stateKey, ok := v["state_key"].(string); ok {
			ev.StateKey = stateKey
		}
		if loopStart, ok := v["loop_start"].(bool); ok {
			ev.LoopStart = loopStart
		}
		if rawState, ok := v["state"].(map[string]interface{}); ok {
			ev.State = traceEventStringMap(rawState)
		}
		if rawSubs, ok := v["subs"].([]interface{}); ok {
			subs, err := traceEventsFromActionArg(rawSubs)
			if err != nil {
				return nil, err
			}
			ev.Subs = subs
		}
		if rawChildren, ok := v["children"].([]interface{}); ok && len(ev.Subs) == 0 {
			subs, err := traceEventsFromActionArg(rawChildren)
			if err != nil {
				return nil, err
			}
			ev.Subs = subs
		}
		return ev, nil
	default:
		return nil, fmt.Errorf("unsupported event payload %T", raw)
	}
}

func traceEventStringField(v map[string]interface{}, key string) (string, bool) {
	raw, ok := v[key]
	if !ok {
		return "", false
	}
	switch x := raw.(type) {
	case string:
		return x, true
	case fmt.Stringer:
		return x.String(), true
	case float64:
		if x == float64(int(x)) {
			return fmt.Sprintf("%d", int(x)), true
		}
		return fmt.Sprint(x), true
	default:
		return fmt.Sprint(x), true
	}
}

func traceEventStringMap(raw map[string]interface{}) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]string, len(raw))
	for key, value := range raw {
		out[key] = fmt.Sprint(value)
	}
	return out
}

func actionStringArg(args map[string]interface{}, key string) string {
	if args == nil {
		return ""
	}
	if v, ok := args[key].(string); ok {
		return v
	}
	return ""
}

func (s *Session) applyAnalysisControllerArgs(args map[string]interface{}) {
	if s == nil || args == nil {
		return
	}
	if abstractor := strings.TrimSpace(actionStringArg(args, "abstractor")); abstractor != "" {
		s.SelectedAbstractor = abstractor
	}
	if transitionLogFile := strings.TrimSpace(actionStringArg(args, "transition_log_file")); transitionLogFile != "" {
		s.TransitionLogFile = transitionLogFile
	}
	if s.CTIUI != nil {
		if rels := strings.TrimSpace(actionStringArg(args, "relations_to_minimize")); rels != "" {
			s.CTIUI.RelationsToMinimize = rels
		}
		if bound, ok := actionIntArg(args, "bound"); ok && bound >= 0 {
			s.CTIUI.CurrentBound = bound
		}
	}
}

func (s *Session) applyAnalysisControllerOptions(options CheckOptions) {
	if s == nil {
		return
	}
	if strings.TrimSpace(options.Abstractor) != "" {
		s.SelectedAbstractor = strings.TrimSpace(options.Abstractor)
	}
	if strings.TrimSpace(options.TransitionLogFile) != "" {
		s.TransitionLogFile = strings.TrimSpace(options.TransitionLogFile)
	}
	if s.CTIUI != nil {
		if options.RelationsToMinimize != "" {
			s.CTIUI.RelationsToMinimize = options.RelationsToMinimize
		}
		if options.Bound > 0 {
			s.CTIUI.CurrentBound = options.Bound
		}
	}
}

func parseARGStateNodeID(nodeID string) (int, bool, error) {
	if nodeID == "" {
		return 0, false, nil
	}
	raw := strings.TrimSpace(nodeID)
	for _, prefix := range []string{"state_", "n"} {
		if strings.HasPrefix(raw, prefix) {
			raw = strings.TrimPrefix(raw, prefix)
			break
		}
	}
	idx, err := strconv.Atoi(raw)
	if err != nil {
		return 0, true, fmt.Errorf("invalid ARG node id %q", nodeID)
	}
	return idx, true, nil
}

func (s *Session) selectConceptARGNode(sheetID, nodeID string) (selectedNode, stateLabel string, err error) {
	idx, ok, err := parseARGStateNodeID(nodeID)
	if err != nil || !ok {
		return "", "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	ui, _, err := s.requireAnalysisUIForSheetLocked(sheetID)
	if err != nil {
		return "", "", err
	}
	state, err := ui.stateByID(idx)
	if err != nil {
		return "", "", err
	}

	if ui.CurrentConceptGraph == nil ||
		ui.CurrentConceptGraph.G() == nil ||
		ui.CurrentConceptGraph.G().ParentState != state {
		if _, err := ui.ViewState(idx, "", false); err != nil {
			return "", "", err
		}
	}
	if s.ConceptSess != nil {
		if state.Clauses != nil {
			s.ConceptSess.State = state.Clauses.ToFormula()
		} else {
			s.ConceptSess.State = goivy.True
		}
		s.ConceptSess.GoalConstraints = nil
		s.ConceptSess.Cache = make(map[string]bool)
		if err := s.ConceptSess.Recompute(nil); err != nil {
			return "", "", err
		}
		s.syncAbstractValue()
	}
	if _, err := s.installStructureConceptGraphForSheetLocked(sheetID, state); err != nil {
		return "", "", err
	}
	return fmt.Sprintf("state_%d", idx), ui.StateLabel(idx), nil
}

func (s *Session) ensureConceptGraphWidgetLocked() *GraphWidget {
	return s.ensureConceptGraphWidgetForSheetLocked(rootSheetID)
}

func (s *Session) ensureConceptGraphWidgetForSheetLocked(sheetID string) *GraphWidget {
	ui := s.analysisUIForSheetLocked(sheetID)
	if ui == nil {
		return nil
	}
	if ui.CurrentConceptGraph != nil {
		return ui.CurrentConceptGraph
	}
	sorts := ui.conceptSortNames()
	gs := StandardGraph(sorts, nil)
	w := NewGraphWidget(gs)
	w.Parent = ui
	ui.CurrentConceptGraph = w
	return w
}

func (s *Session) ensureConceptChecksLocked() *DisplayCheckboxes {
	return s.ensureConceptChecksForSheetLocked(rootSheetID)
}

func (s *Session) ensureConceptChecksForSheetLocked(sheetID string) *DisplayCheckboxes {
	w := s.ensureConceptGraphWidgetForSheetLocked(sheetID)
	if w == nil || w.G() == nil {
		return NewDisplayCheckboxes()
	}
	checks := w.G().Checks
	var domain *ConceptDomain
	if conceptSessionHasRenderableDomain(w.G().ConceptSess) {
		domain = conceptSessionDomain(w.G().ConceptSess)
	}
	if domain == nil {
		domain = conceptSessionDomain(s.SimpleSess)
	}
	if domain != nil {
		for _, rel := range domain.RelationIDs() {
			checks.EnsureEdge(rel)
			checks.EnsureNodeLabel(rel)
		}
		for _, label := range domain.DefaultLabelIDs() {
			checks.SetNodeLabelCheckbox(label, NodeLabelNecessarily, true)
		}
	}
	s.toggles = checks.Snapshot()
	return checks
}

func conceptGraphActionPayload(w *GraphWidget) map[string]interface{} {
	if w == nil || w.G() == nil {
		return map[string]interface{}{
			"concept_domain":  NewConceptDomain(),
			"concept_session": NewConceptSession(),
			"elements":        []WebUICyElement{},
			"facts":           []FactSelection{},
			"graph":           conceptGraphPayload(nil, nil),
			"graph_stack":     conceptGraphStackPayload(nil),
			"relation_colors": map[string]string{},
			"toggles":         NewDisplayCheckboxes().Snapshot(),
		}
	}
	cy := RenderConceptGraph(w.G().ConceptSess, w.G().Checks)
	if cy.Elements == nil {
		cy.Elements = []WebUICyElement{}
	}
	applyGraphWidgetSelections(cy, w)
	return map[string]interface{}{
		"concept_domain":  w.G().ConceptSess.Domain,
		"concept_session": w.G().ConceptSess,
		"context_label":   graphWidgetContextLabel(w),
		"elements":        cy.Elements,
		"facts":           w.ConstraintFacts(),
		"graph":           conceptGraphPayload(w.G(), w.GraphStack),
		"graph_stack":     conceptGraphStackPayload(w.GraphStack),
		"relation_colors": ConceptRelationColors(w.G().ConceptSess),
		"toggles":         w.G().Checks.Snapshot(),
	}
}

func graphWidgetContextLabel(w *GraphWidget) string {
	if w == nil || w.G() == nil {
		return ""
	}
	state, _ := w.G().ParentState.(*goivy.State)
	if state == nil {
		return ""
	}
	ui, _ := w.Parent.(*AnalysisGraphUI)
	if ui == nil || ui.AG == nil {
		return ""
	}
	var fallback string
	for _, tr := range ui.AG.Transitions {
		if tr.Post == nil {
			continue
		}
		if tr.Post == state || tr.Post.ID == state.ID {
			label := argTransitionDisplayLabel(tr)
			if tr.Pre != nil && state.Pred != nil && tr.Pre.ID == state.Pred.ID {
				return label
			}
			if fallback == "" {
				fallback = label
			}
		}
	}
	return fallback
}

func ctiPreStateLabel(ui *CTIAnalysisGraphUI) string {
	if ui != nil && ui.AG != nil && len(ui.AG.States) > 0 && ui.AG.States[0] != nil && ui.AG.States[0].ID >= 0 {
		return fmt.Sprintf("CTI pre-state %d", ui.AG.States[0].ID)
	}
	return "CTI pre-state"
}

func applyCTIStateLabelToDiagramResult(result map[string]interface{}, label string) {
	if result == nil || label == "" {
		return
	}
	result["cti_state_label"] = label
	if concept, ok := result["concept"].(map[string]interface{}); ok {
		concept["state_label"] = label
		concept["cti_state_label"] = label
	}
}

func applyGraphWidgetSelections(cy *WebUICyElements, w *GraphWidget) {
	if cy == nil || w == nil {
		return
	}
	w.mu.Lock()
	nodeSelection := make(map[string]bool, len(w.NodeSelection))
	for k, v := range w.NodeSelection {
		nodeSelection[k] = v
	}
	edgeSelection := make(map[string]bool, len(w.EdgeSelection))
	for k, v := range w.EdgeSelection {
		edgeSelection[k] = v
	}
	w.mu.Unlock()
	for i := range cy.Elements {
		el := &cy.Elements[i]
		obj, _ := el.Data["obj"].(string)
		switch el.Group {
		case "nodes":
			if nodeSelection[obj] {
				el.Classes = appendCyClass(el.Classes, "selected_node")
			}
		case "edges":
			sourceObj, _ := el.Data["source_obj"].(string)
			targetObj, _ := el.Data["target_obj"].(string)
			if edgeSelection[strings.Join([]string{obj, sourceObj, targetObj}, "|")] {
				el.Classes = appendCyClass(el.Classes, "selected_edge")
			}
		}
	}
}

func conceptGraphPayload(g *Graph, stack *GraphStack) map[string]interface{} {
	if g == nil {
		return map[string]interface{}{
			"sorts":              []string{},
			"concept_session":    NewConceptSession(),
			"display_checkboxes": NewDisplayCheckboxes().Snapshot(),
			"graph_stack":        conceptGraphStackPayload(stack),
		}
	}
	return map[string]interface{}{
		"attributes":         append([]string{}, g.Attributes...),
		"concept_session":    g.ConceptSess,
		"concrete":           g.Concrete,
		"display_checkboxes": g.Checks.Snapshot(),
		"graph_stack":        conceptGraphStackPayload(stack),
		"new_relations":      append([]string{}, g.NewRelations...),
		"reverse_result":     append([]string{}, g.ReverseResult...),
		"sorts":              append([]string{}, g.Sorts...),
		"state":              g.State,
	}
}

func conceptGraphStackPayload(stack *GraphStack) map[string]interface{} {
	if stack == nil {
		return map[string]interface{}{
			"can_redo":   false,
			"can_undo":   false,
			"redo_depth": 0,
			"undo_depth": 0,
		}
	}
	return map[string]interface{}{
		"can_redo":   stack.CanRedo(),
		"can_undo":   stack.CanUndo(),
		"redo_depth": len(stack.RedoStack),
		"undo_depth": len(stack.UndoStack),
	}
}

func conceptInteractiveSessionPayload(s *ConceptInteractiveSession) map[string]interface{} {
	if s == nil {
		return map[string]interface{}{
			"abstract_value":      []TagValue{},
			"goal_constraints":    []string{},
			"redo_depth":          0,
			"suppose_constraints": []string{},
			"undo_depth":          0,
		}
	}
	return map[string]interface{}{
		"abstract_value":      append([]TagValue{}, s.AbstractValue...),
		"axioms":              fmt.Sprint(s.Axioms),
		"cache":               s.Cache,
		"goal_constraints":    exprStrings(s.GoalConstraints),
		"info":                s.Info,
		"redo_depth":          len(s.RedoStack),
		"state":               fmt.Sprint(s.State),
		"suppose_constraints": exprStrings(s.SupposeConstraints),
		"undo_depth":          len(s.UndoStack),
	}
}

func exprStrings(exprs []goivy.Expr) []string {
	out := make([]string, 0, len(exprs))
	for _, expr := range exprs {
		out = append(out, fmt.Sprint(expr))
	}
	return out
}

func stringSliceDifference(all, kept []string) []string {
	keptCounts := make(map[string]int, len(kept))
	for _, item := range kept {
		keptCounts[item]++
	}
	var removed []string
	for _, item := range all {
		if keptCounts[item] > 0 {
			keptCounts[item]--
			continue
		}
		removed = append(removed, item)
	}
	return removed
}

func clausesFormulaString(clauses *goivy.Clauses) string {
	if clauses == nil {
		return ""
	}
	return fmt.Sprint(clauses.ToFormula())
}

func ctiCheckResultKind(check string, ok bool) string {
	switch check {
	case "sufficient":
		if ok {
			return "sufficient"
		}
		return "insufficient"
	case "relative_induction":
		if ok {
			return "inductive"
		}
		return "non_inductive"
	default:
		if ok {
			return "pass"
		}
		return "fail"
	}
}

func ctiCheckDialogTitle(check string) string {
	if check == "relative_induction" {
		return "CTI relative induction"
	}
	return "CTI check sufficient"
}

func ctiCheckDialogText(resultKind, selected, target string) string {
	lines := []string{
		fmt.Sprintf("Result: %s", resultKind),
		"",
		"Selected conjecture:",
		selected,
		"",
		"Target conjecture:",
		target,
	}
	return strings.Join(lines, "\n")
}

func populateCTICheckResult(result map[string]interface{}, check string, ok bool, message string, selected, target *goivy.Clauses) {
	resultKind := ctiCheckResultKind(check, ok)
	selectedStr := clausesFormulaString(selected)
	targetStr := clausesFormulaString(target)
	result["check"] = check
	result["ok"] = ok
	result["result"] = resultKind
	result["message"] = message
	result["selected_conjecture"] = selectedStr
	result["target_conjecture"] = targetStr
	result["dialog_title"] = ctiCheckDialogTitle(check)
	result["dialog_message"] = message
	result["dialog_text"] = ctiCheckDialogText(resultKind, selectedStr, targetStr)
}

func eliminatedConjectureStrings(state *goivy.InterpState, model *goivy.Clauses) []string {
	if state == nil || model == nil {
		return nil
	}
	eliminated := goivy.FilterConjectures(state, model)
	out := make([]string, 0, len(eliminated))
	for _, conj := range eliminated {
		if conj == nil {
			continue
		}
		out = append(out, goivy.PrettyFmla(conj.ToFormula()))
	}
	return out
}

func conceptGraphGoalClauses(w *GraphWidget, parentState *goivy.State) (*goivy.Clauses, error) {
	if w != nil {
		exprs := w.GetActiveFactExprs()
		if len(exprs) == 1 {
			return goivy.FormulaToClauses(exprs[0], nil), nil
		}
		if len(exprs) > 1 {
			and, err := goivy.NewAnd(exprs...)
			if err != nil {
				return nil, err
			}
			return goivy.FormulaToClauses(and, nil), nil
		}
		if g := w.G(); g != nil && strings.TrimSpace(g.State) != "" {
			fmla, err := goivy.ToFormula(g.State)
			if err == nil {
				if expr, ok := fmla.(goivy.Expr); ok {
					return goivy.FormulaToClauses(expr, nil), nil
				}
			}
		}
	}
	if parentState != nil && parentState.Clauses != nil {
		return parentState.Clauses, nil
	}
	return goivy.TrueClauses(nil), nil
}

const conjectureGeneratedMessage = "Based on this goal and the known reached states, we can conjecture the following invariant:"
const conjectureConstraintsMessage = "Constraints:"

func conjectureDisplayString(clauses *goivy.Clauses) string {
	if clauses == nil {
		return ""
	}
	return goivy.PrettyFmla(goivy.ClausesToFormula(clauses))
}

func conjectureConstraintsDisplayString(clauses *goivy.Clauses) string {
	if clauses == nil {
		return ""
	}
	var parts []string
	for _, f := range clauses.Fmlas {
		parts = appendConjectureConstraintPart(parts, f)
	}
	return strings.Join(parts, "; ")
}

func appendConjectureConstraintPart(parts []string, f goivy.Expr) []string {
	if f == nil || goivy.IvyIsTrue(f) {
		return parts
	}
	if and, ok := f.(*goivy.LogicAnd); ok {
		for _, term := range and.Terms {
			parts = appendConjectureConstraintPart(parts, term)
		}
		return parts
	}
	return append(parts, goivy.PrettyFmla(f))
}

func conceptGraphConjectureClauses(w *GraphWidget, parentState *goivy.State) (*goivy.Clauses, error) {
	if w != nil {
		exprs := w.GetActiveFactExprs()
		if len(exprs) == 1 {
			return goivy.FormulaToClauses(exprs[0], nil), nil
		}
		if len(exprs) > 1 {
			and, err := goivy.NewAnd(exprs...)
			if err != nil {
				return nil, err
			}
			return goivy.FormulaToClauses(and, nil), nil
		}
		if g := w.G(); g != nil && g.InteractiveSess != nil && g.InteractiveSess.State != nil {
			return goivy.FormulaToClauses(g.InteractiveSess.State, nil), nil
		}
	}
	if parentState != nil && parentState.Clauses != nil {
		return parentState.Clauses, nil
	}
	return goivy.TrueClauses(nil), nil
}

func (s *Session) conjectureCurrentConceptGraphLocked(sheetID string) (map[string]interface{}, error) {
	_, resolvedSheetID, w, err := s.activeConceptGraphForActionLocked("conjecture", sheetID)
	if err != nil {
		return nil, err
	}
	g := w.G()
	parentState, _ := g.ParentState.(*goivy.State)
	if parentState == nil {
		return nil, fmt.Errorf("conjecture: current concept graph has no parent ARG state")
	}
	goalClauses, err := conceptGraphConjectureClauses(w, parentState)
	if err != nil {
		return nil, fmt.Errorf("conjecture: %w", err)
	}
	ri := goivy.CaseConjecture(goivy.ArtToInterpState(parentState), goalClauses)
	result := map[string]interface{}{
		"sheet_id": resolvedSheetID,
	}
	if ri == nil || ri.Itp == nil {
		result["status"] = "warning"
		result["message"] = "Cannot form a conjecture based on the known reached states and this goal."
		result["concept"] = conceptGraphActionPayload(w)
		return result, nil
	}
	if ri.Itp.IsFalse() {
		core, coreErr := goivy.CaseConjectureGoalCore(goivy.ArtToInterpState(parentState), goalClauses)
		if coreErr != nil {
			return nil, fmt.Errorf("conjecture constraints: %w", coreErr)
		}
		if core == nil || core.IsFalse() || core.IsTrue() {
			core = goalClauses
		}
		if core != nil && !core.IsFalse() && !core.IsTrue() {
			w.Checkpoint(false)
			g.SetFactsExpr(core.Fmlas)
			if err := g.SetState(clausesDisplayString(core), true, false, false); err != nil {
				return nil, err
			}
			if err := w.Update(); err != nil {
				return nil, err
			}
			s.SimpleSess = conceptSessionCopy(g.ConceptSess)
			s.toggles = g.Checks.Snapshot()
		}
		constraints := conjectureConstraintsDisplayString(core)
		if constraints == "" {
			constraints = conjectureDisplayString(core)
		}
		result["status"] = "constraints"
		result["message"] = conjectureConstraintsMessage
		result["constraints"] = constraints
		result["details_text"] = constraints
		result["concept"] = conceptGraphActionPayload(w)
		s.emit(Event{Type: "conjecture_constraints", Data: map[string]interface{}{
			"sheet_id":    resolvedSheetID,
			"constraints": constraints,
		}})
		return result, nil
	}

	result["message"] = conjectureGeneratedMessage
	result["conjecture"] = conjectureDisplayString(ri.Itp)

	if ri.Core != nil {
		w.Checkpoint(false)
		core := ri.Core
		if parentState.Domain != nil {
			skolemizer := goivy.ModuleSkolemizer(parentState.Domain)
			core = goivy.ReskolemizeClauses(core, func(v *goivy.LogicVariable) goivy.Expr {
				return skolemizer(v)
			})
		}
		g.SetFactsExpr(core.Fmlas)
		if err := g.SetState(clausesDisplayString(core), true, false, false); err != nil {
			return nil, err
		}
		if err := w.Update(); err != nil {
			return nil, err
		}
		s.SimpleSess = conceptSessionCopy(g.ConceptSess)
		s.toggles = g.Checks.Snapshot()
	}
	result["concept"] = conceptGraphActionPayload(w)
	s.emit(Event{Type: "conjecture_generated", Data: map[string]interface{}{
		"sheet_id":   resolvedSheetID,
		"conjecture": result["conjecture"],
	}})
	return result, nil
}

func (s *Session) diagramDomainEmptyMessage() string {
	filename := strings.TrimSpace(s.FilePath)
	if filename == "" {
		filename = "current model"
	} else {
		filename = filepath.Base(filename)
	}
	return fmt.Sprintf("no first-order constants in '%s' found. Diagram Domain would give an empty graph. Leaving existing graph alone.", filename)
}

func conceptSessionCopy(src *ConceptSession) *ConceptSession {
	if src == nil {
		return NewConceptSession()
	}
	dst := NewConceptSession()
	if src.Domain != nil {
		dst.Domain = src.Domain.Copy()
	}
	dst.AbstractValue = make(map[string]bool, len(src.AbstractValue))
	for k, v := range src.AbstractValue {
		dst.AbstractValue[k] = v
	}
	return dst
}

func conceptSessionDomain(cs *ConceptSession) *ConceptDomain {
	if cs == nil || cs.Domain == nil {
		return nil
	}
	return cs.Domain
}

func conceptSessionHasRenderableDomain(cs *ConceptSession) bool {
	domain := conceptSessionDomain(cs)
	return domain != nil && (len(domain.Nodes) > 0 || len(domain.Edges) > 0 || len(domain.NodeLabels) > 0)
}

func (s *Session) compiledSortMapLocked() map[string]goivy.Sort {
	sorts := make(map[string]goivy.Sort)
	if s == nil || s.CompiledSig == nil || s.CompiledSig.Sorts == nil {
		return sorts
	}
	for name, sortVal := range s.CompiledSig.Sorts.All() {
		if sortVal != nil {
			sorts[name] = sortVal
		}
	}
	return sorts
}

func (s *Session) compiledSymbolMapLocked() map[string]*goivy.Const {
	symbols := make(map[string]*goivy.Const)
	if s == nil || s.CompiledSig == nil || s.CompiledSig.Symbols == nil {
		return symbols
	}
	for name, entry := range s.CompiledSig.Symbols.All() {
		if entry == nil || entry.Sort == nil {
			continue
		}
		if sortVal, ok := entry.Sort.(goivy.Sort); ok {
			symbols[name] = goivy.NewConst(name, sortVal)
		}
	}
	return symbols
}

func (s *Session) compiledSymbolListLocked() []*goivy.Const {
	symbolMap := s.compiledSymbolMapLocked()
	names := make([]string, 0, len(symbolMap))
	for name := range symbolMap {
		names = append(names, name)
	}
	sort.Strings(names)
	symbols := make([]*goivy.Const, 0, len(names))
	for _, name := range names {
		symbols = append(symbols, symbolMap[name])
	}
	return symbols
}

func (s *Session) compiledConstantNamesForSortLocked(sortName string) []string {
	if sortName == "" || s == nil {
		return nil
	}
	seen := make(map[string]bool)
	var constants []string
	collect := func(sig *goivy.Sig) {
		if sig == nil || sig.Symbols == nil {
			return
		}
		for symName, entry := range sig.Symbols.All() {
			if seen[symName] || entry == nil || entry.Sort == nil {
				continue
			}
			if fs, ok := entry.Sort.(*goivy.LogicFunctionSort); ok {
				if len(fs.Domain()) == 0 && conceptSortNamesMatch(fs.Range().String(), sortName) {
					seen[symName] = true
					constants = append(constants, symName)
				}
				continue
			}
			if sortVal, ok := entry.Sort.(goivy.Sort); ok && conceptSortNamesMatch(sortVal.String(), sortName) {
				seen[symName] = true
				constants = append(constants, symName)
			}
		}
	}
	collect(s.CompiledSig)
	collect(s.SourceSig)
	sort.Strings(constants)
	return constants
}

func conceptSortNamesMatch(a, b string) bool {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	if strings.TrimPrefix(a, "this.") == b || a == strings.TrimPrefix(b, "this.") {
		return true
	}
	if idx := strings.LastIndex(a, "."); idx >= 0 {
		a = a[idx+1:]
	}
	if idx := strings.LastIndex(b, "."); idx >= 0 {
		b = b[idx+1:]
	}
	return a == b
}

func (s *Session) seedSimpleConceptSessionIntoGraphLocked(w *GraphWidget) {
	if s == nil || s.SimpleSess == nil || w == nil || w.G() == nil || w.G().InteractiveSess != nil {
		return
	}
	w.G().ConceptSess = conceptSessionCopy(s.SimpleSess)
}

func (s *Session) seedInteractiveConceptSessionIntoGraphLocked(w *GraphWidget) error {
	if s == nil || s.ConceptSess == nil || w == nil || w.G() == nil || w.G().InteractiveSess != nil {
		return nil
	}
	clone, err := s.ConceptSess.CloneE(false)
	if err != nil {
		return err
	}
	w.G().InteractiveSess = clone
	return nil
}

func (s *Session) syncSimpleSessionFromGraphLocked(w *GraphWidget) {
	if s == nil || w == nil || w.G() == nil || w.G().ConceptSess == nil {
		return
	}
	s.SimpleSess = conceptSessionCopy(w.G().ConceptSess)
	s.toggles = w.G().Checks.Snapshot()
}

func (s *Session) syncInteractiveConceptSessionFromGraphLocked(w *GraphWidget) error {
	if s == nil || w == nil || w.G() == nil || w.G().InteractiveSess == nil {
		return nil
	}
	clone, err := w.G().InteractiveSess.CloneE(false)
	if err != nil {
		return err
	}
	s.ConceptSess = clone
	return nil
}

func (s *Session) sourceSortMapLocked() map[string]goivy.Sort {
	if s == nil || s.SourceSig == nil || s.SourceSig.Sorts == nil {
		return s.compiledSortMapLocked()
	}
	sorts := make(map[string]goivy.Sort)
	for name, sortVal := range s.SourceSig.Sorts.All() {
		if sortVal != nil {
			sorts[name] = sortVal
		}
	}
	return sorts
}

func (s *Session) sourceSymbolMapLocked() map[string]*goivy.Const {
	if s == nil || s.SourceSig == nil || s.SourceSig.Symbols == nil {
		return s.compiledSymbolMapLocked()
	}
	symbols := make(map[string]*goivy.Const)
	for name, entry := range s.SourceSig.Symbols.All() {
		if entry == nil || entry.Sort == nil {
			continue
		}
		if sortVal, ok := entry.Sort.(goivy.Sort); ok {
			symbols[name] = goivy.NewConst(name, sortVal)
		}
	}
	return symbols
}

func (s *Session) sourceSymbolListLocked() []*goivy.Const {
	symbolMap := s.sourceSymbolMapLocked()
	names := make([]string, 0, len(symbolMap))
	for name := range symbolMap {
		names = append(names, name)
	}
	sort.Strings(names)
	symbols := make([]*goivy.Const, 0, len(names))
	for _, name := range names {
		symbols = append(symbols, symbolMap[name])
	}
	return symbols
}

func (s *Session) activeConceptGraphForActionLocked(actionName, sheetID string) (*AnalysisGraphUI, string, *GraphWidget, error) {
	ui, resolvedSheetID, err := s.requireAnalysisUIForSheetLocked(sheetID)
	if err != nil {
		return nil, resolvedSheetID, nil, err
	}
	w := ui.CurrentConceptGraph
	if (w == nil || w.G() == nil || w.G().ParentState == nil) && ui.AG != nil && len(ui.AG.States) > 0 {
		if viewed, viewErr := ui.ViewState(0, "", false); viewErr == nil {
			w = viewed
		} else if w == nil || w.G() == nil {
			return nil, resolvedSheetID, nil, fmt.Errorf("%s: %w", actionName, viewErr)
		}
	}
	if w == nil || w.G() == nil {
		w = s.ensureConceptGraphWidgetForSheetLocked(resolvedSheetID)
	}
	if w == nil || w.G() == nil {
		return nil, resolvedSheetID, nil, fmt.Errorf("%s: no concept graph for sheet %q", actionName, resolvedSheetID)
	}
	return ui, resolvedSheetID, w, nil
}

func (s *Session) replaceConceptGraphDomainLocked(w *GraphWidget, cd *CDConceptDomain) error {
	if w == nil || w.G() == nil {
		return fmt.Errorf("replace concept domain: no concept graph")
	}
	if cd == nil {
		return fmt.Errorf("replace concept domain: nil domain")
	}
	if w.G().InteractiveSess != nil {
		if err := w.G().InteractiveSess.ReplaceDomain(cd, nil); err != nil {
			return err
		}
	}
	return s.replaceConceptGraphSimpleDomainLocked(w, simpleConceptDomainFromCD(cd))
}

func (s *Session) replaceConceptGraphSimpleDomainLocked(w *GraphWidget, domain *ConceptDomain) error {
	if w == nil || w.G() == nil {
		return fmt.Errorf("replace concept domain: no concept graph")
	}
	if domain == nil {
		return fmt.Errorf("replace concept domain: nil domain")
	}
	w.Checkpoint(false)
	g := w.G()
	g.ConceptSess = NewConceptSession()
	g.ConceptSess.Domain = domain.Copy()
	g.ConceptSess.AbstractValue = make(map[string]bool)
	g.Checks = NewDisplayCheckboxes()
	g.NewRelations = nil
	if err := g.Recompute(); err != nil {
		return err
	}
	w.UpdateRelations()
	if err := w.Update(); err != nil {
		return err
	}
	s.SimpleSess = conceptSessionCopy(g.ConceptSess)
	s.toggles = g.Checks.Snapshot()
	return nil
}

func (s *Session) savedConceptDomainNamesLocked() []string {
	seen := make(map[string]bool)
	var names []string
	for name := range s.SavedConceptDomains {
		seen[name] = true
		names = append(names, name)
	}
	for _, ui := range s.SheetUIs {
		if ui == nil || ui.CurrentConceptGraph == nil || ui.CurrentConceptGraph.G() == nil {
			continue
		}
		if cis := ui.CurrentConceptGraph.G().InteractiveSess; cis != nil {
			for name := range cis.AnalysisSession {
				if !seen[name] {
					seen[name] = true
					names = append(names, name)
				}
			}
		}
	}
	sort.Strings(names)
	return names
}

func clausesFromFormulaText(text string) (*goivy.Clauses, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return goivy.TrueClauses(nil), nil
	}
	fmla, err := goivy.ToFormula(text)
	if err != nil {
		return nil, fmt.Errorf("parse clauses %q: %w", text, err)
	}
	expr, ok := fmla.(goivy.Expr)
	if !ok {
		return nil, fmt.Errorf("parse clauses %q: parsed to %T, not logic.Expr", text, fmla)
	}
	return goivy.FormulaToClauses(expr, nil), nil
}

func (s *Session) diagramClausesForGraphLocked(w *GraphWidget, parentState *goivy.State) (*goivy.Clauses, bool, error) {
	if w == nil || w.G() == nil {
		return nil, false, fmt.Errorf("diagram: no concept graph")
	}
	g := w.G()
	if parentState == nil {
		return nil, false, fmt.Errorf("diagram: current concept graph has no parent ARG state")
	}
	if len(g.ReverseResult) >= 2 {
		parentClauses, err := clausesFromFormulaText(g.ReverseResult[0])
		if err != nil {
			return nil, true, err
		}
		reverseClauses, err := clausesFromFormulaText(g.ReverseResult[1])
		if err != nil {
			return nil, true, err
		}
		if reverseClauses.IsFalse() || strings.EqualFold(strings.TrimSpace(g.ReverseResult[1]), "false") {
			return nil, true, nil
		}
		return goivy.Diagram(
			goivy.ArtToInterpState(parentState),
			reverseClauses,
			nil,
			parentClauses,
			false,
			false,
		), true, nil
	}
	goalClauses, err := conceptGraphGoalClauses(w, parentState)
	if err != nil {
		return nil, false, err
	}
	if goalClauses.IsFalse() || strings.EqualFold(strings.TrimSpace(g.State), "false") {
		return nil, false, nil
	}
	return goivy.Diagram(
		goivy.ArtToInterpState(parentState),
		goalClauses,
		nil,
		nil,
		false,
		false,
	), false, nil
}

func (s *Session) applyDiagramClausesToConceptGraphLocked(w *GraphWidget, dgm *goivy.Clauses) error {
	if s == nil || s.CompiledModule == nil {
		return fmt.Errorf("diagram: no compiled module")
	}
	if w == nil || w.G() == nil {
		return fmt.Errorf("diagram: no concept graph")
	}
	skolemizer := goivy.ModuleSkolemizer(s.CompiledModule)
	goal := goivy.ReskolemizeClauses(dgm, func(v *goivy.LogicVariable) goivy.Expr {
		return skolemizer(v)
	})
	g := w.G()
	g.SetFactsExpr(goal.Fmlas)
	if err := g.SetState(clausesDisplayString(goal), true, false, false); err != nil {
		return err
	}
	if err := w.Update(); err != nil {
		return err
	}
	s.SimpleSess = conceptSessionCopy(g.ConceptSess)
	s.toggles = g.Checks.Snapshot()
	return nil
}

func (s *Session) diagramCurrentConceptGraphLocked(sheetID string) (map[string]interface{}, error) {
	_, resolvedSheetID, w, err := s.activeConceptGraphForActionLocked("diagram", sheetID)
	if err != nil {
		return nil, err
	}
	parentState, _ := w.G().ParentState.(*goivy.State)
	if parentState == nil {
		return map[string]interface{}{
			"sheet_id": resolvedSheetID,
			"status":   "cannot_diagram",
			"message":  "Select a Reachability Graph state before diagramming.",
			"concept":  conceptGraphActionPayload(w),
		}, nil
	}

	w.Checkpoint(false)
	dgm, fromReverse, err := s.diagramClausesForGraphLocked(w, parentState)
	if err != nil {
		return nil, err
	}
	if dgm == nil {
		message := "The current state is vacuous."
		retried := false
		if fromReverse {
			message = "The current state is vacuous. Backtracking."
			if backErr := w.Backtrack(); backErr != nil {
				return nil, backErr
			}
			retried = true
			if retryParent, _ := w.G().ParentState.(*goivy.State); retryParent != nil {
				if retryDgm, _, retryErr := s.diagramClausesForGraphLocked(w, retryParent); retryErr != nil {
					return nil, retryErr
				} else if retryDgm != nil {
					if applyErr := s.applyDiagramClausesToConceptGraphLocked(w, retryDgm); applyErr != nil {
						return nil, applyErr
					}
				}
			}
		}
		return map[string]interface{}{
			"sheet_id": resolvedSheetID,
			"status":   "vacuous",
			"type":     "vacuous",
			"message":  message,
			"retried":  retried,
			"concept":  conceptGraphActionPayload(w),
		}, nil
	}

	if err := s.applyDiagramClausesToConceptGraphLocked(w, dgm); err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"sheet_id": resolvedSheetID,
		"status":   "diagrammed",
		"type":     "diagram",
		"message":  "Diagram complete.",
		"concept":  conceptGraphActionPayload(w),
	}, nil
}

type pdrReverseOutcome struct {
	status          string
	message         string
	interpolant     string
	interpolantExpr goivy.Expr
	reverseFalse    bool
	parentState     *goivy.State
	clauses         *goivy.Clauses
}

func interpolantRefinementMessage(kind string) string {
	if kind == "predicate" {
		return "The pre-state is vacuous. The following predicate can be used to prove your goal in the post-state:"
	}
	return "The pre-state is vacuous. The following concept can be used to prove your goal in the post-state:"
}

func (s *Session) parseInterpolantExprLocked(text string) (goivy.Expr, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("refine_with_interpolant: missing interpolant")
	}
	switch strings.ToLower(text) {
	case "true":
		return goivy.True, nil
	case "false":
		return goivy.False, nil
	}
	if s != nil && s.CompiledModule != nil {
		compiler := goivy.NewCompiler(s.CompiledSig, s.CompiledModule)
		if expr, err := compiler.ToFormula(text); err == nil {
			return expr, nil
		}
	}
	fmla, err := goivy.ToFormula(text)
	if err != nil {
		return nil, fmt.Errorf("parse interpolant: %w", err)
	}
	expr, ok := fmla.(goivy.Expr)
	if !ok {
		return nil, fmt.Errorf("interpolant is not a logic expression")
	}
	return expr, nil
}

func (s *Session) rememberPendingInterpolantLocked(expr goivy.Expr, display string) string {
	if expr == nil {
		return ""
	}
	if s.pendingInterpolants == nil {
		s.pendingInterpolants = make(map[string]pendingInterpolant)
	}
	s.pendingInterpolantCounter++
	id := fmt.Sprintf("itp-%d", s.pendingInterpolantCounter)
	s.pendingInterpolants[id] = pendingInterpolant{Expr: expr, Display: display}
	return id
}

func (s *Session) takePendingInterpolantLocked(id string) (goivy.Expr, bool) {
	if id == "" || s.pendingInterpolants == nil {
		return nil, false
	}
	itp, ok := s.pendingInterpolants[id]
	if !ok {
		return nil, false
	}
	delete(s.pendingInterpolants, id)
	return itp.Expr, true
}

func unusedConceptSpaceName(mod *goivy.Module, base string) string {
	used := make(map[string]bool)
	if mod != nil {
		for _, cs := range mod.ConceptSpaces {
			used[fmt.Sprint(cs.Label)] = true
		}
	}
	if !used[base] {
		return base
	}
	for i := 0; ; i++ {
		name := fmt.Sprintf("%s%d", base, i)
		if !used[name] {
			return name
		}
	}
}

func conceptFromInterpolant(name string, expr goivy.Expr) *Concept {
	vars := goivy.VariablesAST(expr)
	sorts := make([]string, 0, len(vars))
	for _, v := range vars {
		if v == nil || v.VSort == nil {
			continue
		}
		sorts = append(sorts, v.VSort.String())
	}
	return &Concept{
		Name:      name,
		Variables: variableNames(vars),
		Formula:   goivy.PrettyFmla(expr),
		Sorts:     sorts,
		Arity:     len(vars),
	}
}

func variableNames(vars []*goivy.LogicVariable) []string {
	names := make([]string, 0, len(vars))
	for _, v := range vars {
		if v == nil {
			continue
		}
		names = append(names, v.Name)
	}
	return names
}

func conceptSpaceFromInterpolant(name string, expr goivy.Expr) goivy.ConceptSpace {
	vars := goivy.VariablesAST(expr)
	sorts := make([]goivy.Sort, len(vars))
	varExprs := make([]goivy.Expr, len(vars))
	for i, v := range vars {
		sorts[i] = v.VSort
		varExprs[i] = v
	}
	sym := goivy.NewConst(name, goivy.LogicRelationSort(sorts))
	var label goivy.Expr = sym
	if len(varExprs) > 0 {
		label = goivy.MustApply(sym, varExprs...)
	}
	return goivy.ConceptSpace{
		Label: label,
		Body:  &goivy.LogicLiteral{Polarity: 0, Atom: expr},
	}
}

func abstractionPredicateDisplay(pred interface{}) string {
	if pred == nil {
		return ""
	}
	switch p := pred.(type) {
	case *goivy.Clauses:
		if p == nil {
			return ""
		}
		return goivy.PrettyFmla(goivy.DropUniversals(p.ToFormula()))
	case goivy.Expr:
		return goivy.PrettyFmla(goivy.DropUniversals(p))
	default:
		return fmt.Sprint(p)
	}
}

func (s *Session) refineWithInterpolantLocked(sheetID, interpolant, interpolantID string) (map[string]interface{}, error) {
	if s.CompiledModule == nil {
		return nil, fmt.Errorf("refine_with_interpolant: no compiled module")
	}
	var expr goivy.Expr
	if interpolantID != "" {
		var ok bool
		expr, ok = s.takePendingInterpolantLocked(interpolantID)
		if !ok {
			return nil, fmt.Errorf("refine_with_interpolant: unknown interpolant id %q", interpolantID)
		}
	} else {
		var err error
		expr, err = s.parseInterpolantExprLocked(interpolant)
		if err != nil {
			return nil, err
		}
	}
	ui, resolvedSheetID, uiErr := s.requireAnalysisUIForSheetLocked(sheetID)
	if uiErr != nil {
		ui = s.AGUI
		resolvedSheetID = rootSheetID
	}
	mode := ModePDR
	if ui != nil {
		mode = ui.GetMode()
	}
	result := map[string]interface{}{
		"sheet_id":    resolvedSheetID,
		"interpolant": goivy.PrettyFmla(expr),
		"status":      "refined",
	}
	if mode == ModePDR {
		clauses := goivy.FormulaToClauses(expr, nil)
		s.CompiledModule.AbstractionPredicates = append(s.CompiledModule.AbstractionPredicates, clauses)
		if ui != nil && ui.AG != nil && ui.AG.Domain != nil && ui.AG.Domain != s.CompiledModule {
			ui.AG.Domain.AbstractionPredicates = append(ui.AG.Domain.AbstractionPredicates, clauses)
		}
		result["details_text"] = "PDR abstraction predicate added:\n" + abstractionPredicateDisplay(clauses)
		result["refinement_kind"] = "predicate"
		result["predicate_count"] = len(s.CompiledModule.AbstractionPredicates)
		result["message"] = "Predicate refinement applied."
		return result, nil
	}

	name := unusedConceptSpaceName(s.CompiledModule, "itp")
	s.CompiledModule.ConceptSpaces = append(s.CompiledModule.ConceptSpaces, conceptSpaceFromInterpolant(name, expr))
	result["refinement_kind"] = "concept"
	result["concept_name"] = name
	result["message"] = "Concept refinement applied."
	if ui != nil && ui.CurrentConceptGraph != nil {
		ui.CurrentConceptGraph.AddConcept(conceptFromInterpolant(name, expr))
		result["concept"] = conceptGraphActionPayload(ui.CurrentConceptGraph)
	}
	return result, nil
}

func (s *Session) pdrStepConceptGraphLocked(sheetID string) (map[string]interface{}, error) {
	ui, resolvedSheetID, err := s.requireAnalysisUIForSheetLocked(sheetID)
	if err != nil {
		return nil, err
	}
	w := ui.CurrentConceptGraph
	if w == nil || w.G() == nil {
		w = s.ensureConceptGraphWidgetForSheetLocked(resolvedSheetID)
	}
	if w == nil || w.G() == nil {
		return nil, fmt.Errorf("pdr_step: no concept graph for sheet %q", resolvedSheetID)
	}
	parentState, _ := w.G().ParentState.(*goivy.State)
	if parentState == nil {
		return map[string]interface{}{
			"sheet_id": resolvedSheetID,
			"status":   "cannot_reverse",
			"message":  "Select a Reachability Graph state before running PDR step.",
			"concept":  conceptGraphActionPayload(w),
		}, nil
	}

	outcome, err := s.reverseConceptGraphGoalLocked(w, parentState)
	if err != nil {
		return nil, err
	}
	if outcome == nil {
		return nil, fmt.Errorf("pdr_step: reverse produced no result")
	}

	status := outcome.status
	message := outcome.message
	if outcome.reverseFalse {
		if err := w.Backtrack(); err != nil {
			return nil, err
		}
		if err := w.Recalculate(); err != nil {
			return nil, err
		}
		if w.GraphStack != nil && w.GraphStack.CanUndo() && w.G() != nil && len(w.G().ReverseResult) > 0 {
			if err := w.Backtrack(); err != nil {
				return nil, err
			}
			status = "backtracked"
			message = "PDR step backtracked to the previous goal."
		} else {
			status = "terminated"
			message = "PDR terminated."
		}
	} else if status == "reversed" {
		status, message = s.diagramReversedConceptGoalLocked(w, outcome)
	}

	result := map[string]interface{}{
		"sheet_id": resolvedSheetID,
		"status":   status,
		"message":  message,
		"concept":  conceptGraphActionPayload(w),
	}
	if outcome.interpolant != "" {
		result["interpolant"] = outcome.interpolant
		if interpolantID := s.rememberPendingInterpolantLocked(outcome.interpolantExpr, outcome.interpolant); interpolantID != "" {
			result["interpolant_id"] = interpolantID
		}
		result["refinement_action"] = "refine_with_interpolant"
		refinementKind := "concept"
		if ui.GetMode() == ModePDR {
			refinementKind = "predicate"
		}
		result["refinement_kind"] = refinementKind
		result["refinement_message"] = interpolantRefinementMessage(refinementKind)
		if status == "refinement_suggested" {
			result["message"] = interpolantRefinementMessage(refinementKind)
		}
	}
	if status == "vacuous" {
		result["type"] = "vacuous"
	}
	if w.G() != nil {
		s.toggles = w.G().Checks.Snapshot()
	}
	s.emit(Event{Type: "pdr_step", Data: map[string]string{"message": message, "status": status}})
	return result, nil
}

func (s *Session) reverseConceptGraphGoalLocked(w *GraphWidget, parentState *goivy.State) (*pdrReverseOutcome, error) {
	if w == nil || w.G() == nil {
		return nil, fmt.Errorf("pdr_step: no concept graph")
	}
	goalClauses, err := conceptGraphGoalClauses(w, parentState)
	if err != nil {
		return nil, err
	}

	var (
		nextParent      *goivy.State
		reverseClauses  *goivy.Clauses
		interpolant     string
		interpolantExpr goivy.Expr
	)

	if parentState.Pred != nil {
		var revErr error
		reverseClauses, revErr = goivy.ReverseUpdateConcreteClauses(goivy.ArtToInterpState(parentState), goalClauses)
		nextParent = parentState.Pred
		if revErr != nil {
			uc, ok := revErr.(*goivy.UnsatCoreWithInterpolant)
			if !ok {
				return nil, revErr
			}
			reverseClauses = goivy.FalseClauses(nil)
			if uc.Itp != nil {
				interpolantExpr = uc.Itp.ToFormula()
				interpolant = goivy.PrettyFmla(interpolantExpr)
			}
		}
	} else if len(parentState.JoinOf) > 0 {
		reverseClauses, nextParent, err = reverseJoinConcreteClausesArt(parentState, goalClauses)
		if err != nil {
			uc, ok := err.(*goivy.UnsatCoreWithInterpolant)
			if !ok {
				return nil, err
			}
			reverseClauses = goivy.FalseClauses(nil)
			nextParent = parentState.JoinOf[0]
			if uc.Itp != nil {
				interpolantExpr = uc.Itp.ToFormula()
				interpolant = goivy.PrettyFmla(interpolantExpr)
			}
		}
	} else {
		return &pdrReverseOutcome{
			status:  "cannot_reverse",
			message: "Cannot reverse.",
		}, nil
	}

	if nextParent == nil || reverseClauses == nil {
		return &pdrReverseOutcome{
			status:  "cannot_reverse",
			message: "Cannot reverse.",
		}, nil
	}

	w.Checkpoint(true)
	g := w.G()
	g.ParentState = nextParent
	combined := goivy.AndClausesTyped(nextParent.Clauses, reverseClauses)
	if err := g.SetState(clausesDisplayString(combined), true, true, false); err != nil {
		return nil, err
	}
	g.ReverseResult = []string{
		clausesDisplayString(nextParent.Clauses),
		clausesDisplayString(reverseClauses),
	}
	if err := w.Update(); err != nil {
		return nil, err
	}

	status := "reversed"
	message := "PDR step reversed the goal."
	if reverseClauses.IsFalse() {
		status = "refinement_suggested"
		message = "The pre-state is vacuous."
	}
	return &pdrReverseOutcome{
		status:          status,
		message:         message,
		interpolant:     interpolant,
		interpolantExpr: interpolantExpr,
		reverseFalse:    reverseClauses.IsFalse(),
		parentState:     nextParent,
		clauses:         reverseClauses,
	}, nil
}

func reverseJoinConcreteClausesArt(state *goivy.State, clauses *goivy.Clauses) (*goivy.Clauses, *goivy.State, error) {
	if state == nil {
		return nil, nil, fmt.Errorf("reverse join: no state")
	}
	if clauses == nil {
		clauses = state.Clauses
	}
	for _, joined := range state.JoinOf {
		if joined == nil {
			continue
		}
		combined := goivy.AndClausesTyped(joined.Clauses, clauses)
		if !combined.IsFalse() {
			return combined, joined, nil
		}
	}
	return nil, nil, fmt.Errorf("reverse join: no compatible predecessor")
}

func (s *Session) diagramReversedConceptGoalLocked(w *GraphWidget, outcome *pdrReverseOutcome) (string, string) {
	if w == nil || w.G() == nil || outcome == nil || outcome.parentState == nil || outcome.clauses == nil {
		return "cannot_diagram", "Cannot diagram the current PDR goal."
	}
	dgm := goivy.Diagram(
		goivy.ArtToInterpState(outcome.parentState),
		outcome.clauses,
		nil,
		outcome.parentState.Clauses,
		false,
		false,
	)
	if dgm == nil {
		_ = w.Backtrack()
		if retryParent, _ := w.G().ParentState.(*goivy.State); retryParent != nil {
			if retryDgm, _, retryErr := s.diagramClausesForGraphLocked(w, retryParent); retryErr == nil && retryDgm != nil {
				if applyErr := s.applyDiagramClausesToConceptGraphLocked(w, retryDgm); applyErr != nil {
					return "error", applyErr.Error()
				}
			}
		}
		return "vacuous", "The current state is vacuous. Backtracking."
	}

	w.Checkpoint(false)
	skolemizer := goivy.ModuleSkolemizer(s.CompiledModule)
	goal := goivy.ReskolemizeClauses(dgm, func(v *goivy.LogicVariable) goivy.Expr {
		return skolemizer(v)
	})
	g := w.G()
	g.SetFactsExpr(goal.Fmlas)
	if err := g.SetState(clausesDisplayString(goal), true, false, false); err != nil {
		return "error", err.Error()
	}
	if err := w.Update(); err != nil {
		return "error", err.Error()
	}
	return "diagrammed", "PDR step diagrammed the predecessor goal."
}

func clausesDisplayString(clauses *goivy.Clauses) string {
	if clauses == nil {
		return ""
	}
	return goivy.PrettyFmla(clauses.ToFormula())
}

func (s *Session) ctiConceptWidgetForSheetLocked(sheetID string) (*CTIConceptGraphWidget, error) {
	if s.CTIUI == nil {
		return nil, fmt.Errorf("cti action: CTI UI is not initialized")
	}
	var w *GraphWidget
	if (sheetID == "" || sheetID == rootSheetID) && s.CTIUI.CurrentConceptGraph != nil {
		w = s.CTIUI.CurrentConceptGraph
	} else {
		w = s.ensureConceptGraphWidgetForSheetLocked(sheetID)
	}
	if w == nil || w.G() == nil {
		return nil, fmt.Errorf("cti action: no concept graph")
	}
	return &CTIConceptGraphWidget{
		GraphWidget:     w,
		ParentCTI:       s.CTIUI,
		CISess:          s.ConceptSess,
		ActiveFactExprs: w.GetActiveFactExprs(),
	}, nil
}

func ctiClausesFromModule(mod *goivy.Module) []*goivy.Clauses {
	if mod == nil {
		return nil
	}
	conjs := make([]*goivy.Clauses, 0, len(mod.LabeledConjs))
	for _, lc := range mod.LabeledConjs {
		if lc == nil || lc.Formula == nil {
			continue
		}
		if expr, ok := lc.Formula.(goivy.Expr); ok {
			conjs = append(conjs, goivy.FormulaToClauses(expr, nil))
		}
	}
	return conjs
}

func relationNamesUsedByClauses(mod *goivy.Module, clauses *goivy.Clauses) []string {
	if mod == nil || mod.Sig == nil || clauses == nil {
		return nil
	}
	used := map[string]bool{}
	if syms := goivy.UsedSymbolsAST(clauses.ToFormula()); syms != nil {
		for _, sym := range syms.All() {
			if c, ok := sym.(*goivy.Const); ok {
				used[c.Name] = true
			}
		}
	}
	var rels []string
	for symName, entry := range mod.Sig.Symbols.All() {
		if !used[symName] || entry == nil || entry.Sort == nil {
			continue
		}
		if fs, ok := entry.Sort.(*goivy.LogicFunctionSort); ok && goivy.SortEqual(fs.Range(), goivy.Boolean) {
			rels = append(rels, symName)
		}
	}
	sort.Strings(rels)
	return rels
}

func (s *Session) installCounterexampleFeedback(cexTrace *goivy.TraceBase, finalCond, currentConj *goivy.Clauses) (traceText, details string, err error) {
	if cexTrace == nil {
		return "", "", nil
	}
	ag := cexTrace.AnalysisGraph
	if ag != nil {
		applyCounterexampleTraceTransitionLabels(cexTrace)
		s.AG = ag
		if s.AGUI != nil {
			s.AGUI.AG = ag
			s.AGUI.G = ArtToGraphState(ag)
			if len(ag.States) > 0 {
				// Python's CTI path immediately views the predecessor state so the
				// concept graph explains the bad transition, not the stale load state.
				if _, err := s.AGUI.ViewState(0, "", true); err != nil {
					return "", "", fmt.Errorf("view initial state: %w", err)
				}
			}
		}
		s.syncARGToGraph()

		if s.CTIUI != nil {
			s.CTIUI.AG = ag
			s.CTIUI.HaveCTI = true
			s.CTIUI.CurrentConjecture = currentConj
			if s.CTIUI.AnalysisGraphUI != nil {
				s.CTIUI.AnalysisGraphUI.AG = ag
				s.CTIUI.AnalysisGraphUI.G = ArtToGraphState(ag)
				if len(ag.States) > 0 {
					if _, err := s.CTIUI.ViewState(0, "", true); err != nil {
						return "", "", fmt.Errorf("view initial CTI state: %w", err)
					}
				}
			}
			if finalCond != nil {
				if err := s.CTIUI.ShowUsedRelations(finalCond, false); err != nil {
					return "", "", err
				}
			}
		}

		if len(ag.States) > 0 {
			if err := s.setConceptSessionState(ag.States[0]); err != nil {
				return "", "", err
			}
			if _, err := s.installStructureConceptGraph(ag.States[0]); err != nil {
				return "", "", err
			}
		}
	}
	if finalCond != nil {
		if err := s.showUsedRelationsInRoot(finalCond, false); err != nil {
			return "", "", err
		}
	}

	traceText = strings.TrimSpace(cexTrace.String())
	if traceText == "" {
		traceText = counterexampleFallbackText(ag)
	}
	if traceText != "" {
		details = "Counterexample trace:\n" + traceText
	}
	return traceText, details, nil
}

func (s *Session) setConceptSessionState(state *goivy.State) error {
	if s.ConceptSess == nil || state == nil {
		return nil
	}
	if state.Clauses != nil {
		s.ConceptSess.State = state.Clauses.ToFormula()
	} else {
		s.ConceptSess.State = goivy.True
	}
	s.ConceptSess.GoalConstraints = nil
	s.ConceptSess.Cache = make(map[string]bool)
	if err := s.ConceptSess.Recompute(nil); err != nil {
		return err
	}
	s.syncAbstractValue()
	return nil
}

func (s *Session) structureConceptSessionForStateLocked(state *goivy.State) (*ConceptSession, bool, error) {
	universe := structureUniverseConsts(state)
	if len(universe) == 0 {
		return nil, false, nil
	}
	stateFormula := goivy.True
	if state != nil && state.Clauses != nil {
		stateFormula = state.Clauses.ToFormula()
	}
	cd, err := GetStructureConceptDomainE(stateFormula, universe, s.structureSignatureSymbols())
	if err != nil {
		return nil, false, err
	}
	simple := NewConceptSession()
	simple.Domain = simpleConceptDomainFromCD(cd)
	simple.AbstractValue = GetStructureConceptAbstractValue(stateFormula, universe)
	if simple.Domain == nil || len(simple.Domain.Nodes) == 0 {
		return nil, false, nil
	}
	return simple, true, nil
}

func (s *Session) installStructureConceptGraphForSheetLocked(sheetID string, state *goivy.State) (bool, error) {
	simple, ok, err := s.structureConceptSessionForStateLocked(state)
	if err != nil || !ok {
		return ok, err
	}
	s.SimpleSess = conceptSessionCopy(simple)
	w := s.ensureConceptGraphWidgetForSheetLocked(sheetID)
	if w != nil && w.G() != nil {
		g := w.G()
		g.ParentState = state
		if state != nil && state.Clauses != nil {
			g.State = state.Clauses.String()
		} else {
			g.State = ""
		}
		g.ConceptSess = conceptSessionCopy(simple)
		s.ensureConceptChecksForSheetLocked(sheetID)
		g.CyElems = RenderConceptGraph(g.ConceptSess, g.Checks)
	} else {
		s.ensureConceptChecksForSheetLocked(sheetID)
	}
	return true, nil
}

func (s *Session) installStructureConceptGraph(state *goivy.State) (bool, error) {
	return s.installStructureConceptGraphForSheetLocked(rootSheetID, state)
}

func (s *Session) structureSignatureSymbols() map[string]*goivy.Const {
	if s == nil || s.CompiledSig == nil {
		return nil
	}
	symbols := make(map[string]*goivy.Const)
	for name, entry := range s.CompiledSig.Symbols.All() {
		if entry == nil || entry.Sort == nil {
			continue
		}
		if sortVal, ok := entry.Sort.(goivy.Sort); ok {
			symbols[name] = goivy.NewConst(name, sortVal)
		}
	}
	return symbols
}

func structureUniverseConsts(state *goivy.State) map[string][]*goivy.Const {
	result := make(map[string][]*goivy.Const)
	if state == nil || state.Universe == nil {
		return result
	}
	seen := make(map[string]bool)
	addExpr := func(sortName string, expr goivy.Expr) {
		c, ok := expr.(*goivy.Const)
		if !ok || c == nil {
			return
		}
		if sortName == "" && c.CSort != nil {
			sortName = c.CSort.String()
		}
		if sortName == "" {
			return
		}
		key := sortName + "\x00" + c.Name
		if seen[key] {
			return
		}
		seen[key] = true
		result[sortName] = append(result[sortName], c)
	}
	addConst := func(sortName string, c *goivy.Const) {
		if c == nil {
			return
		}
		addExpr(sortName, c)
	}
	switch universe := state.Universe.(type) {
	case map[string][]goivy.Expr:
		for sortName, values := range universe {
			for _, value := range values {
				addExpr(sortName, value)
			}
		}
	case map[string][]*goivy.Const:
		for sortName, values := range universe {
			for _, value := range values {
				addConst(sortName, value)
			}
		}
	case []goivy.SortUniverse:
		for _, entry := range universe {
			sortName := ""
			if entry.Sort != nil {
				sortName = entry.Sort.String()
			}
			for _, value := range entry.Values {
				addExpr(sortName, value)
			}
		}
	case map[goivy.Sort][]goivy.Expr:
		for sortVal, values := range universe {
			sortName := ""
			if sortVal != nil {
				sortName = sortVal.String()
			}
			for _, value := range values {
				addExpr(sortName, value)
			}
		}
	}
	for sortName := range result {
		sort.Slice(result[sortName], func(i, j int) bool {
			return result[sortName][i].Name < result[sortName][j].Name
		})
	}
	return result
}

func simpleConceptDomainFromCD(cd *CDConceptDomain) *ConceptDomain {
	d := NewConceptDomain()
	if cd == nil || cd.Concepts == nil {
		return d
	}
	cd.Concepts.ForEachConcept(func(name string, c *CDConcept) {
		if c == nil {
			return
		}
		d.Concepts[name] = simpleConceptFromCDConcept(name, c)
	})
	d.Nodes = append([]string{}, cd.Concepts.GetList("nodes")...)
	d.Edges = append([]string{}, cd.Concepts.GetList("edges")...)
	d.NodeLabels = append([]string{}, cd.Concepts.GetList("node_labels")...)
	return d
}

func simpleConceptFromCDConcept(name string, c *CDConcept) *Concept {
	if c == nil {
		return nil
	}
	var vars []string
	var sorts []string
	for _, v := range c.Variables {
		if v == nil {
			continue
		}
		vars = append(vars, v.Name)
		if v.VSort != nil {
			sorts = append(sorts, v.VSort.String())
		} else {
			sorts = append(sorts, "")
		}
	}
	formula := ""
	if c.Formula != nil {
		formula = c.Formula.String()
	}
	return &Concept{
		Name:      name,
		Variables: vars,
		Formula:   formula,
		Sorts:     sorts,
		Arity:     c.Arity(),
	}
}

func (s *Session) showUsedRelationsInRoot(clauses *goivy.Clauses, both bool) error {
	if clauses == nil || s.AGUI == nil {
		return nil
	}
	w := s.ensureConceptGraphWidgetLocked()
	if w == nil || w.G() == nil {
		return nil
	}
	w.ClearEdges()
	for _, rel := range relationNamesUsedByClauses(s.CompiledModule, clauses) {
		boxes := "+"
		if both {
			boxes += "-"
		}
		w.ShowRelation(&Concept{Name: rel}, boxes, true, false)
	}
	if err := w.Update(); err != nil {
		return err
	}
	s.toggles = w.G().Checks.Snapshot()
	return nil
}

func counterexampleFallbackText(ag *goivy.AnalysisGraph) string {
	if ag == nil {
		return ""
	}
	var lines []string
	for _, st := range ag.States {
		if st == nil {
			continue
		}
		lines = append(lines, fmt.Sprintf("state %d:", st.ID))
		if st.Clauses == nil {
			lines = append(lines, "  true")
			continue
		}
		open := st.Clauses.ToOpenFormula()
		if and, ok := open.(*goivy.LogicAnd); ok && len(and.Terms) > 0 {
			for _, term := range and.Terms {
				lines = append(lines, "  "+term.String())
			}
		} else {
			lines = append(lines, "  "+open.String())
		}
	}
	for _, tr := range ag.Transitions {
		if tr.Pre == nil || tr.Post == nil {
			continue
		}
		label := strings.TrimSpace(tr.Label)
		if label == "" {
			label = "transition"
		}
		lines = append(lines, fmt.Sprintf("%s: state %d -> state %d", label, tr.Pre.ID, tr.Post.ID))
	}
	return strings.Join(lines, "\n")
}

func (s *Session) saveInvariantContent() string {
	current := ctiClausesFromModule(s.CompiledModule)
	if s.CTIUI != nil && s.CTIUI.Conjectures != nil {
		current = s.CTIUI.Conjectures
	}
	original := s.OriginalConjs
	if len(original) == 0 && s.CompiledModule != nil {
		original = s.CompiledModule.LabeledConjs
	}
	oldSet := make(map[string]bool)
	for _, lc := range original {
		oldSet[labeledConjKey(lc)] = true
	}
	newSet := make(map[string]bool)
	for _, conj := range current {
		newSet[clausesConjKey(conj)] = true
	}

	var oldKept []*goivy.LabeledFormula
	var oldDropped []*goivy.LabeledFormula
	for _, lc := range original {
		if newSet[labeledConjKey(lc)] {
			oldKept = append(oldKept, lc)
		} else {
			oldDropped = append(oldDropped, lc)
		}
	}
	var newConjs []*goivy.Clauses
	for _, conj := range current {
		if !oldSet[clausesConjKey(conj)] {
			newConjs = append(newConjs, conj)
		}
	}

	var sb strings.Builder
	sb.WriteString("# This file was generated by ivy.\n\n")
	if len(oldKept) > 0 {
		sb.WriteString("\n# original conjectures kept\n\n")
		for _, lc := range oldKept {
			writeInvariantConj(&sb, labeledConjLabel(lc), labeledConjFormula(lc), false)
		}
	}
	if len(oldDropped) > 0 {
		sb.WriteString("\n# original conjectures dropped\n\n")
		for _, lc := range oldDropped {
			writeInvariantConj(&sb, labeledConjLabel(lc), labeledConjFormula(lc), true)
		}
	}
	if len(newConjs) > 0 {
		sb.WriteString("\n# new conjectures\n\n")
		for _, conj := range newConjs {
			writeInvariantConj(&sb, "", clausesConjFormula(conj), false)
		}
	}
	return sb.String()
}

func labeledConjKey(lc *goivy.LabeledFormula) string {
	return labeledConjFormula(lc)
}

func clausesConjKey(conj *goivy.Clauses) string {
	return clausesConjFormula(conj)
}

func labeledConjLabel(lc *goivy.LabeledFormula) string {
	if lc == nil || lc.Label == nil {
		return ""
	}
	return fmt.Sprint(lc.Label)
}

func labeledConjFormula(lc *goivy.LabeledFormula) string {
	if lc == nil || lc.Formula == nil {
		return ""
	}
	if expr, ok := lc.Formula.(goivy.Expr); ok {
		return fmt.Sprint(goivy.DropUniversals(expr))
	}
	return fmt.Sprint(lc.Formula)
}

func clausesConjFormula(conj *goivy.Clauses) string {
	if conj == nil {
		return ""
	}
	return fmt.Sprint(goivy.DropUniversals(conj.ToFormula()))
}

func writeInvariantConj(sb *strings.Builder, label, formula string, commented bool) {
	if commented {
		sb.WriteString("# ")
	}
	if label != "" {
		sb.WriteString(fmt.Sprintf("invariant [%s] %s\n", label, formula))
	} else {
		sb.WriteString(fmt.Sprintf("invariant %s\n", formula))
	}
}

func graphWidgetDOT(w *GraphWidget) string {
	var elements []WebUICyElement
	if w != nil && w.G() != nil {
		cy := RenderConceptGraph(w.G().ConceptSess, w.G().Checks)
		if cy != nil {
			elements = cy.Elements
		}
	}
	var nodes []string
	var edges []string
	for _, ele := range elements {
		switch ele.Group {
		case "nodes":
			id := dotDataString(ele.Data, "id")
			if id == "" {
				id = dotDataString(ele.Data, "obj")
			}
			if id == "" {
				continue
			}
			label := dotDataString(ele.Data, "label")
			if label == "" {
				label = id
			}
			nodes = append(nodes, fmt.Sprintf("  %q [label=%q];", dotEscape(id), dotEscape(label)))
		case "edges":
			src := dotDataString(ele.Data, "source")
			tgt := dotDataString(ele.Data, "target")
			if src == "" || tgt == "" {
				continue
			}
			label := dotDataString(ele.Data, "label")
			if label == "" {
				label = dotDataString(ele.Data, "obj")
			}
			if label == "" {
				edges = append(edges, fmt.Sprintf("  %q -> %q;", dotEscape(src), dotEscape(tgt)))
			} else {
				edges = append(edges, fmt.Sprintf("  %q -> %q [label=%q];", dotEscape(src), dotEscape(tgt), dotEscape(label)))
			}
		}
	}
	sort.Strings(nodes)
	sort.Strings(edges)
	var sb strings.Builder
	sb.WriteString("digraph concept_graph {\n")
	for _, line := range nodes {
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	for _, line := range edges {
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	sb.WriteString("}\n")
	return sb.String()
}

func dotDataString(data map[string]interface{}, key string) string {
	if data == nil {
		return ""
	}
	if v, ok := data[key]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

func dotEscape(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\n", "\\n")
	return s
}

// syncProofStack converts the live proof.ProofGoalStack (s.ProofMgr)
// into the lightweight webui.ProofStack for frontend rendering.
func (s *Session) syncProofStack() {
	if s.ProofMgr == nil || s.ProofMgr.Goals == nil {
		s.WebUIProofStack = &WebUIProofStack{}
		return
	}
	ps := &WebUIProofStack{}
	for _, g := range s.ProofMgr.Goals.Stack {
		parentID := -1
		if g.Parent != nil {
			parentID = g.Parent.ID
		}
		label := fmt.Sprintf("goal_%d", g.ID)
		info := ""
		if g.Formula != nil {
			info = goivy.PrettyFmla(g.Formula)
		}
		ps.Goals = append(ps.Goals, WebUIProofGoal{
			ID:       g.ID,
			Label:    label,
			Refuted:  false,
			Info:     info,
			ParentID: parentID,
		})
	}
	s.WebUIProofStack = ps
}

func sortNames(m map[string]goivy.Sort) []string {
	var names []string
	for k := range m {
		names = append(names, k)
	}
	return names
}

// RelationInfo describes a relation declaration.
type RelationInfo struct {
	Name   string
	Params []ParamInfo
}

// ParamInfo describes a parameter of a relation.
type ParamInfo struct {
	Name string
	Sort string
}

func relationNames(rels []RelationInfo) []string {
	names := make([]string, len(rels))
	for i, r := range rels {
		names[i] = r.Name
	}
	return names
}

// ExecuteAction runs a named verification action with the given arguments.
// Dispatches to the appropriate verification package based on action name.
func (s *Session) ExecuteAction(actionName string, args map[string]interface{}) (map[string]interface{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := map[string]interface{}{"status": "ok"}
	if actionName == "" {
		return nil, fmt.Errorf("empty action name")
	}
	s.emit(Event{Type: "action_started", Data: map[string]interface{}{"action": actionName, "args": args}})
	s.applyAnalysisControllerArgs(args)

	var err error
	switch actionName {
	// --- Event trace viewer operations (ivy_ev_viewer.py) ---
	case "events_new_sheet":
		events, evErr := traceEventsFromActionArg(args["events"])
		if evErr != nil {
			err = evErr
			break
		}
		viewer := s.ensureEventViewerLocked()
		sheetID := viewer.NewSheet(events)
		eventSheetResult(result, viewer, sheetID)
	case "events_parse":
		content := actionStringArg(args, "content")
		if content == "" {
			err = fmt.Errorf("events_parse: missing content")
			break
		}
		events, parseErr := ParseTraceEvents(content)
		if parseErr != nil {
			err = fmt.Errorf("events_parse: %w", parseErr)
			break
		}
		viewer := s.ensureEventViewerLocked()
		sheetID := viewer.NewSheet(events)
		eventSheetResult(result, viewer, sheetID)
	case "events_filter":
		viewer := s.ensureEventViewerLocked()
		sheetID := actionStringArg(args, "sheet_id")
		sheet := viewer.GetSheet(sheetID)
		if sheet == nil {
			err = fmt.Errorf("events_filter: unknown sheet %q", sheetID)
			break
		}
		pattern := actionStringArg(args, "pattern")
		filtered, parseErr := FilterEventsE(sheet.Events, pattern)
		if parseErr != nil {
			err = fmt.Errorf("events_filter: %w", parseErr)
			break
		}
		newSheetID := viewer.NewSheet(filtered)
		eventSheetResult(result, viewer, newSheetID)
	case "events_find":
		viewer := s.ensureEventViewerLocked()
		sheetID := actionStringArg(args, "sheet_id")
		sheet := viewer.GetSheet(sheetID)
		if sheet == nil {
			err = fmt.Errorf("events_find: unknown sheet %q", sheetID)
			break
		}
		pattern := actionStringArg(args, "pattern")
		reverse, _ := actionBoolArg(args, "reverse")
		anchor := actionStringArg(args, "anchor")
		ev, addr, parseErr := FindEventFromE(sheet.Events, pattern, reverse, anchor)
		if parseErr != nil {
			err = fmt.Errorf("events_find: %w", parseErr)
			break
		}
		if ev == nil {
			result["found"] = false
			result["message"] = "Pattern not found"
			break
		}
		result["found"] = true
		result["address"] = addr
		result["event"] = ev
	case "events_add_pattern":
		viewer := s.ensureEventViewerLocked()
		pattern := actionStringArg(args, "pattern")
		if pattern == "" {
			err = fmt.Errorf("events_add_pattern: missing pattern")
			break
		}
		if parseErr := viewer.AddPatternE(pattern); parseErr != nil {
			err = fmt.Errorf("events_add_pattern: %w", parseErr)
			break
		}
		result["patterns"] = append([]string{}, viewer.Patterns...)
	case "events_remove_pattern":
		viewer := s.ensureEventViewerLocked()
		idx, ok := actionIntArg(args, "index")
		if !ok {
			err = fmt.Errorf("events_remove_pattern: missing index")
			break
		}
		err = viewer.RemovePattern(idx)
		result["patterns"] = append([]string{}, viewer.Patterns...)
	case "events_clear_patterns":
		viewer := s.ensureEventViewerLocked()
		viewer.ClearPatterns()
		result["patterns"] = []string{}
	case "events_load_patterns":
		viewer := s.ensureEventViewerLocked()
		if parseErr := viewer.LoadPatternsE(actionStringArg(args, "patterns")); parseErr != nil {
			err = fmt.Errorf("events_load_patterns: %w", parseErr)
			break
		}
		result["patterns"] = append([]string{}, viewer.Patterns...)
	case "events_save_patterns":
		viewer := s.ensureEventViewerLocked()
		result["content"] = viewer.SavePatterns()

	// --- Concept graph operations (ConceptInteractiveSession) ---
	case "undo":
		if s.AGUI != nil && s.AGUI.CurrentConceptGraph != nil && s.AGUI.CurrentConceptGraph.GraphStack.CanUndo() {
			if err = s.AGUI.CurrentConceptGraph.Undo(); err != nil {
				break
			}
			s.syncSimpleSessionFromGraphLocked(s.AGUI.CurrentConceptGraph)
			result["concept"] = conceptGraphActionPayload(s.AGUI.CurrentConceptGraph)
			break
		}
		if s.ConceptSess != nil {
			err = s.ConceptSess.Undo()
		}
	case "redo":
		if s.AGUI != nil && s.AGUI.CurrentConceptGraph != nil && s.AGUI.CurrentConceptGraph.GraphStack.CanRedo() {
			if err = s.AGUI.CurrentConceptGraph.Redo(); err != nil {
				break
			}
			s.syncSimpleSessionFromGraphLocked(s.AGUI.CurrentConceptGraph)
			result["concept"] = conceptGraphActionPayload(s.AGUI.CurrentConceptGraph)
			break
		}
		if s.ConceptSess != nil {
			err = s.ConceptSess.Redo()
		}
	case "empty", "suppose_empty":
		conceptName, _ := args["concept"].(string)
		if conceptName == "" {
			err = fmt.Errorf("%s requires a concept name", actionName)
			break
		}
		_, resolvedSheetID, w, uiErr := s.activeConceptGraphForActionLocked(actionName, actionStringArg(args, "sheet_id"))
		if uiErr != nil {
			err = uiErr
			break
		}
		s.seedSimpleConceptSessionIntoGraphLocked(w)
		err = w.SupposeEmpty(conceptName)
		if err == nil {
			s.syncSimpleSessionFromGraphLocked(w)
			result["sheet_id"] = resolvedSheetID
			result["concept"] = conceptGraphActionPayload(w)
			s.emit(Event{Type: "concept_updated", Data: result["concept"]})
		}
	case "materialize", "materialize_node":
		conceptName, _ := args["concept"].(string)
		if conceptName == "" {
			err = fmt.Errorf("%s requires a concept name", actionName)
			break
		}
		_, resolvedSheetID, w, uiErr := s.activeConceptGraphForActionLocked(actionName, actionStringArg(args, "sheet_id"))
		if uiErr != nil {
			err = uiErr
			break
		}
		s.seedSimpleConceptSessionIntoGraphLocked(w)
		var witness string
		witness, err = w.MaterializeNode(conceptName)
		if err == nil {
			s.syncSimpleSessionFromGraphLocked(w)
			result["sheet_id"] = resolvedSheetID
			result["witness"] = witness
			result["concept"] = conceptGraphActionPayload(w)
			s.emit(Event{Type: "concept_updated", Data: result["concept"]})
		}
	case "save_domain":
		name := strings.TrimSpace(actionStringArg(args, "name"))
		if name == "" {
			err = fmt.Errorf("save_domain: missing name")
			break
		}
		_, resolvedSheetID, w, uiErr := s.activeConceptGraphForActionLocked(actionName, actionStringArg(args, "sheet_id"))
		if uiErr != nil {
			err = uiErr
			break
		}
		if s.SavedConceptDomains == nil {
			s.SavedConceptDomains = make(map[string]*ConceptDomain)
		}
		s.SavedConceptDomains[name] = w.G().ConceptSess.Domain.Copy()
		if cis := w.G().InteractiveSess; cis != nil {
			cis.SaveDomain(name)
		}
		result["sheet_id"] = resolvedSheetID
		result["type"] = "save_domain"
		result["name"] = name
		result["saved_domains"] = s.savedConceptDomainNamesLocked()
		result["message"] = "Domain saved."
	case "load_domain", "replace_domain":
		name := strings.TrimSpace(actionStringArg(args, "name"))
		if name == "" {
			err = fmt.Errorf("%s: missing name", actionName)
			break
		}
		_, resolvedSheetID, w, uiErr := s.activeConceptGraphForActionLocked(actionName, actionStringArg(args, "sheet_id"))
		if uiErr != nil {
			err = uiErr
			break
		}
		restored := false
		if cis := w.G().InteractiveSess; cis != nil {
			if cd, ok := cis.AnalysisSession[name]; ok {
				if err = s.replaceConceptGraphDomainLocked(w, cd); err != nil {
					break
				}
				restored = true
			}
		}
		if !restored {
			domain, ok := s.SavedConceptDomains[name]
			if !ok {
				err = fmt.Errorf("%s: domain %q not found", actionName, name)
				break
			}
			if w.G().InteractiveSess != nil {
				w.G().InteractiveSess = nil
			}
			if err = s.replaceConceptGraphSimpleDomainLocked(w, domain); err != nil {
				break
			}
		}
		result["sheet_id"] = resolvedSheetID
		result["type"] = actionName
		result["name"] = name
		result["saved_domains"] = s.savedConceptDomainNamesLocked()
		result["message"] = "Domain restored."
		result["concept"] = conceptGraphActionPayload(w)
	case "reset_domain":
		_, resolvedSheetID, w, uiErr := s.activeConceptGraphForActionLocked(actionName, actionStringArg(args, "sheet_id"))
		if uiErr != nil {
			err = uiErr
			break
		}
		cd, domainErr := GetInitialConceptDomainE(s.compiledSortMapLocked(), s.compiledSymbolMapLocked())
		if domainErr != nil {
			err = domainErr
			break
		}
		if err = s.replaceConceptGraphDomainLocked(w, cd); err != nil {
			break
		}
		result["sheet_id"] = resolvedSheetID
		result["type"] = "reset_domain"
		result["message"] = "Domain reset."
		result["concept"] = conceptGraphActionPayload(w)
	case "diagram_domain":
		_, resolvedSheetID, w, uiErr := s.activeConceptGraphForActionLocked(actionName, actionStringArg(args, "sheet_id"))
		if uiErr != nil {
			err = uiErr
			break
		}
		parentState, _ := w.G().ParentState.(*goivy.State)
		goalClauses, goalErr := conceptGraphGoalClauses(w, parentState)
		if goalErr != nil {
			err = goalErr
			break
		}
		cd, domainErr := GetDiagramConceptDomainE(
			s.sourceSortMapLocked(),
			s.sourceSymbolListLocked(),
			goalClauses.ToFormula(),
		)
		if domainErr != nil {
			err = domainErr
			break
		}
		if len(cd.Concepts.GetList("nodes")) == 0 {
			result["sheet_id"] = resolvedSheetID
			result["type"] = "diagram_domain_empty"
			result["status"] = "warning"
			result["message"] = s.diagramDomainEmptyMessage()
			break
		}
		if err = s.replaceConceptGraphDomainLocked(w, cd); err != nil {
			break
		}
		result["sheet_id"] = resolvedSheetID
		result["type"] = "diagram_domain"
		result["message"] = "Diagram domain active."
		result["concept"] = conceptGraphActionPayload(w)
	case "diagram":
		diagramResult, diagramErr := s.diagramCurrentConceptGraphLocked(actionStringArg(args, "sheet_id"))
		if diagramErr != nil {
			err = diagramErr
			break
		}
		for k, v := range diagramResult {
			result[k] = v
		}
		if strings.EqualFold(actionStringArg(args, "ui_mode"), "cti") && s.CTIUI != nil {
			applyCTIStateLabelToDiagramResult(result, ctiPreStateLabel(s.CTIUI))
		}
	case "recalculate":
		_, resolvedSheetID, w, uiErr := s.activeConceptGraphForActionLocked(actionName, actionStringArg(args, "sheet_id"))
		if uiErr == nil {
			if err = w.Recalculate(); err != nil {
				break
			}
			result["sheet_id"] = resolvedSheetID
			result["concept"] = conceptGraphActionPayload(w)
			if w.G() != nil {
				s.toggles = w.G().Checks.Snapshot()
			}
			break
		}
		if s.ConceptSess != nil {
			if err = s.ConceptSess.Recompute(nil); err != nil {
				break
			}
			// Propagate abstract value to SimpleSess for rendering.
			s.syncAbstractValue()
			break
		}
		err = uiErr
	case "gather":
		sheetID := actionStringArg(args, "sheet_id")
		if sheetID != "" {
			w := s.ensureConceptGraphWidgetForSheetLocked(sheetID)
			if w == nil {
				err = fmt.Errorf("gather: no concept graph for sheet %q", sheetID)
				break
			}
			facts, gatherErr := w.Gather()
			if gatherErr != nil {
				err = gatherErr
				break
			}
			active := w.GetActiveFacts()
			if len(active) > 0 {
				facts = active
			}
			result["facts"] = facts
			result["concept"] = conceptGraphActionPayload(w)
			if w.G() != nil {
				s.toggles = w.G().Checks.Snapshot()
			}
		} else if s.ConceptSess != nil {
			facts, factsErr := s.ConceptSess.GetFacts(nil)
			if factsErr != nil {
				err = factsErr
				break
			}
			s.ConceptSess.SupposeConstraints = append([]goivy.Expr{}, facts...)
			strs := make([]string, 0, len(facts))
			for _, fact := range facts {
				strs = append(strs, fact.String())
			}
			result["facts"] = strs
		}
	case "set_fact_selection":
		idx, ok := actionIntArg(args, "index")
		if !ok {
			err = fmt.Errorf("set_fact_selection: missing integer index")
			break
		}
		selected, ok := actionBoolArg(args, "selected")
		if !ok {
			err = fmt.Errorf("set_fact_selection: missing boolean selected")
			break
		}
		w := s.ensureConceptGraphWidgetLocked()
		if w == nil {
			err = fmt.Errorf("set_fact_selection: no concept graph")
			break
		}
		err = w.SetFactSelected(idx, selected)
		if err != nil {
			break
		}
		w.HighlightSelectedFacts()
		result["concept"] = conceptGraphActionPayload(w)
	case "get_active_facts":
		w := s.ensureConceptGraphWidgetLocked()
		if w == nil {
			result["facts"] = []string{}
			break
		}
		result["facts"] = w.GetActiveFacts()
	case "backtrack":
		w := s.ensureConceptGraphWidgetForSheetLocked(actionStringArg(args, "sheet_id"))
		if w != nil {
			err = w.Backtrack()
			if err != nil {
				break
			}
			if w.G() != nil {
				s.toggles = w.G().Checks.Snapshot()
			}
		} else if s.ConceptSess != nil {
			err = s.ConceptSess.Undo()
		}
	case "conjecture":
		var conjResult map[string]interface{}
		conjResult, err = s.conjectureCurrentConceptGraphLocked(actionStringArg(args, "sheet_id"))
		if err != nil {
			break
		}
		for k, v := range conjResult {
			result[k] = v
		}
	case "remember":
		name := actionStringArg(args, "name")
		if name == "" {
			err = fmt.Errorf("remember: missing name")
			break
		}
		ui, _, uiErr := s.requireAnalysisUIForSheetLocked(actionStringArg(args, "sheet_id"))
		if uiErr != nil {
			err = uiErr
			break
		}
		w := ui.CurrentConceptGraph
		if w == nil {
			w = s.ensureConceptGraphWidgetForSheetLocked(actionStringArg(args, "sheet_id"))
		}
		if w == nil || w.G() == nil {
			err = fmt.Errorf("remember: no concept graph")
			break
		}
		ui.RememberGraph(name, w.G().Copy())
		result["remembered"] = name
		result["remembered_graphs"] = ui.RememberedGraphNames()
	case "recalculate_all":
		ui, resolvedSheetID, uiErr := s.requireAnalysisUIForSheetLocked(actionStringArg(args, "sheet_id"))
		if uiErr != nil {
			err = uiErr
			break
		}
		ui.RecalculateAll()
		result["sheet_id"] = resolvedSheetID
		result["arg"] = AnalysisUIARGPayload(ui)
	case "show_reachable", "show_reachable_states":
		if s.CompiledModule == nil {
			err = fmt.Errorf("show_reachable: no compiled module")
			break
		}
		if s.ReachableUI == nil {
			ag := goivy.NewAnalysisGraph(s.CompiledModule)
			ag.AddInitialState(nil, nil)
			s.ReachableUI = s.newAnalysisGraphUIForGraphLocked(ag)
		}
		sheetID := s.registerAnalysisSheetAsLocked(actionStringArg(args, "sheet_id"), s.ReachableUI)
		result["sheet_id"] = sheetID
		result["arg"] = AnalysisUIARGPayload(s.ReachableUI)

	// --- Verification operations (check/art packages) ---
	case "pdr_step":
		if s.CompiledModule == nil {
			err = fmt.Errorf("pdr_step: no compiled module")
			break
		}
		pdrResult, pdrErr := s.pdrStepConceptGraphLocked(actionStringArg(args, "sheet_id"))
		if pdrErr != nil {
			err = pdrErr
			break
		}
		for k, v := range pdrResult {
			result[k] = v
		}

	case "refine_with_interpolant":
		refineResult, refineErr := s.refineWithInterpolantLocked(
			actionStringArg(args, "sheet_id"),
			actionStringArg(args, "interpolant"),
			actionStringArg(args, "interpolant_id"),
		)
		if refineErr != nil {
			err = refineErr
			break
		}
		for k, v := range refineResult {
			result[k] = v
		}

	case "concrete":
		if sheetID := actionStringArg(args, "sheet_id"); sheetID != "" {
			w := s.ensureConceptGraphWidgetForSheetLocked(sheetID)
			if w == nil {
				err = fmt.Errorf("concrete: no concept graph for sheet %q", sheetID)
				break
			}
			if err = w.MakeConcrete(); err != nil {
				break
			}
			result["state"] = w.G().State
			result["concept"] = conceptGraphActionPayload(w)
			if w.G() != nil {
				s.toggles = w.G().Checks.Snapshot()
			}
			break
		}
		// Compute concrete model via Z3.
		// Matches Python ivy_solver.py get_model_clauses().
		if s.CompiledModule == nil || s.AG == nil {
			err = fmt.Errorf("concrete: no compiled module")
			break
		}
		state := s.AG.LastState()
		if stateID, ok := args["state_id"].(float64); ok && int(stateID) < len(s.AG.States) {
			state = s.AG.States[int(stateID)]
		}
		if state == nil {
			s.AG.AddInitialState(nil, nil)
			s.syncARGToGraph()
			state = s.AG.LastState()
		}
		if state == nil || state.Clauses == nil {
			err = fmt.Errorf("concrete: no state available")
			break
		}
		axioms := s.CompiledModule.BackgroundTheory(state.InScope)
		concrClauses := goivy.AndClausesTyped(state.Clauses, axioms)
		solver := goivy.NewSolver(s.CompiledModule, nil)
		defer solver.Close()
		mr, solverErr := solver.GetModelClauses(concrClauses)
		if solverErr != nil {
			err = solverErr
			break
		}
		if mr == nil {
			result["sat"] = false
			s.emit(Event{Type: "concrete_result", Data: map[string]string{"sat": "false"}})
		} else {
			result["sat"] = true
			valMap := make(map[string]string)
			if modelVals, mErr := solver.ModelValues(mr.Model, mr.Vocab); mErr == nil {
				for name, val := range modelVals {
					valMap[name] = val.String()
				}
			}
			result["model"] = valMap
			s.emit(Event{Type: "concrete_result", Data: map[string]interface{}{
				"sat": "true", "model": valMap,
			}})
		}

	case "reverse":
		// Compute reverse image (weakest precondition).
		// Matches Python ivy_transrel.py reverse_image().
		if s.CompiledModule == nil || s.AG == nil {
			err = fmt.Errorf("reverse: no compiled module")
			break
		}
		state := s.AG.LastState()
		if stateID, ok := args["state_id"].(float64); ok && int(stateID) < len(s.AG.States) {
			state = s.AG.States[int(stateID)]
		}
		if state == nil {
			s.AG.AddInitialState(nil, nil)
			s.syncARGToGraph()
			state = s.AG.LastState()
		}
		if state == nil {
			err = fmt.Errorf("reverse: no state available")
			break
		}
		if state.Update == nil {
			err = fmt.Errorf("reverse: state has no transition (execute an action first)")
			break
		}
		axioms := s.CompiledModule.BackgroundTheory(state.InScope)
		preClauses := goivy.ReverseImage(state.Clauses, axioms, state.Update)
		if preClauses == nil {
			err = fmt.Errorf("reverse: reverse image returned nil")
			break
		}
		preStr := goivy.PrettyFmla(preClauses.ToFormula())
		result["pre_state"] = preStr
		s.emit(Event{Type: "reverse_result", Data: map[string]string{"pre_state": preStr}})

	case "path_reach", "reach":
		if sheetID := actionStringArg(args, "sheet_id"); sheetID != "" {
			ui, _, uiErr := s.requireAnalysisUIForSheetLocked(sheetID)
			if uiErr != nil {
				err = uiErr
				break
			}
			w := ui.CurrentConceptGraph
			if w == nil {
				err = fmt.Errorf("%s: no concept graph for sheet %q", actionName, sheetID)
				break
			}
			parentState, _ := w.G().ParentState.(*goivy.State)
			if parentState == nil {
				err = fmt.Errorf("%s: current concept graph has no parent ARG state", actionName)
				break
			}
			goalClauses, goalErr := conceptGraphGoalClauses(w, parentState)
			if goalErr != nil {
				err = fmt.Errorf("%s: %w", actionName, goalErr)
				break
			}
			if actionName == "path_reach" {
				var boundPtr *int
				if bound, ok := actionIntArg(args, "bound"); ok {
					boundPtr = &bound
				}
				if ui.AG == nil {
					err = fmt.Errorf("path_reach: no analysis graph")
					break
				}
				resultAG := ui.AG.BMC(parentState, goalClauses.ToFormula(), nil, boundPtr)
				if resultAG == nil {
					result["reachable"] = false
					result["message"] = "The condition is unreachable along the given path"
					break
				}
				subUI := s.newAnalysisGraphUIForGraphLocked(resultAG)
				subSheetID := s.registerAnalysisSheetLocked(subUI)
				result["reachable"] = true
				result["sheet_id"] = subSheetID
				result["arg"] = AnalysisUIARGPayload(subUI)
				break
			}

			interpParentState := goivy.ArtToInterpState(parentState)
			reached := goivy.ReachState(interpParentState, goalClauses)
			if reached == nil {
				result["reachable"] = false
				result["message"] = `Cannot reach this state in one step from any known reachable state. Try "reverse".`
				break
			}
			artReached := goivy.InterpToArtState(reached)
			parentState.Unders = append(parentState.Unders, artReached)
			result["reachable"] = true
			if artReached.Clauses != nil {
				result["reached_state"] = goivy.PrettyFmla(artReached.Clauses.ToFormula())
			}
			if eliminated := eliminatedConjectureStrings(interpParentState, reached.Clauses); len(eliminated) > 0 {
				result["eliminated_conjectures"] = eliminated
				result["eliminated_conjectures_message"] = "The following conjectures have been eliminated:"
			}
			break
		}
		// Reachability: forward image from predecessor, SAT check, extract model.
		// Matches Python ivy_interp.py reach_state().
		if s.CompiledModule == nil || s.AG == nil {
			err = fmt.Errorf("reach: no compiled module")
			break
		}
		state := s.AG.LastState()
		if stateID, ok := args["state_id"].(float64); ok && int(stateID) < len(s.AG.States) {
			state = s.AG.States[int(stateID)]
		}
		if state == nil {
			s.AG.AddInitialState(nil, nil)
			s.syncARGToGraph()
			state = s.AG.LastState()
		}
		if state == nil {
			err = fmt.Errorf("reach: no state available")
			break
		}
		interpState := goivy.ArtToInterpState(state)
		reached := goivy.ReachState(interpState, nil)
		if reached == nil {
			result["reachable"] = false
			s.emit(Event{Type: "reach_result", Data: map[string]string{"reachable": "false"}})
		} else {
			result["reachable"] = true
			artReached := goivy.InterpToArtState(reached)
			if artReached.Clauses != nil {
				result["reached_state"] = goivy.PrettyFmla(artReached.Clauses.ToFormula())
			}
			if eliminated := eliminatedConjectureStrings(interpState, reached.Clauses); len(eliminated) > 0 {
				result["eliminated_conjectures"] = eliminated
				result["eliminated_conjectures_message"] = "The following conjectures have been eliminated:"
			}
			state.Unders = append(state.Unders, artReached)
			s.syncARGToGraph()
			s.emit(Event{Type: "reach_result", Data: map[string]string{"reachable": "true"}})
		}

	case "weaken":
		// Remove selected conjectures from the invariant.
		// Matches Python ivy_ui_cti.py weaken().
		if s.CompiledModule == nil {
			err = fmt.Errorf("weaken: no compiled module")
			break
		}
		indices, ok := args["indices"].([]interface{})
		if !ok || len(indices) == 0 {
			err = fmt.Errorf("weaken: no conjecture indices specified")
			break
		}
		toRemove := make(map[int]bool, len(indices))
		var intIndices []int
		for _, idx := range indices {
			if fi, ok := idx.(float64); ok {
				i := int(fi)
				toRemove[i] = true
				intIndices = append(intIndices, i)
			} else if ii, ok := idx.(int); ok {
				toRemove[ii] = true
				intIndices = append(intIndices, ii)
			}
		}
		var kept []*goivy.LabeledFormula
		var removed []string
		for i, lc := range s.CompiledModule.LabeledConjs {
			if toRemove[i] {
				formula := ""
				if lc.Formula != nil {
					if fExpr, ok := lc.Formula.(goivy.Expr); ok {
						formula = goivy.PrettyFmla(goivy.DropUniversals(fExpr))
					}
				}
				removed = append(removed, formula)
			} else {
				kept = append(kept, lc)
			}
		}
		s.CompiledModule.LabeledConjs = kept
		if s.CTIUI != nil {
			_, _ = s.CTIUI.Weaken(append([]int{}, intIndices...))
		}
		result["removed_count"] = len(removed)
		result["removed"] = removed
		result["remaining_count"] = len(kept)
		s.emit(Event{Type: "weaken_result", Data: map[string]interface{}{"removed": removed}})

	case "cti_gather", "cti_bounded_check", "cti_minimize", "cti_check_sufficient", "cti_check_inductive", "cti_strengthen_preview", "cti_strengthen":
		w, widgetErr := s.ctiConceptWidgetForSheetLocked(actionStringArg(args, "sheet_id"))
		if widgetErr != nil {
			err = widgetErr
			break
		}
		if s.CTIUI != nil && args != nil {
			if raw, ok := args["relations_to_minimize"]; ok {
				s.CTIUI.RelationsToMinimize = strings.TrimSpace(fmt.Sprint(raw))
			}
		}
		switch actionName {
		case "cti_gather":
			if err = w.GatherFacts(); err != nil {
				break
			}
			result["message"] = "CTI facts gathered"
		case "cti_bounded_check":
			bound := 0
			if parsed, ok := actionIntArg(args, "bound"); ok {
				bound = parsed
			} else if s.CTIUI != nil && s.CTIUI.CurrentBound >= 0 {
				bound = s.CTIUI.CurrentBound
			}
			if bound < 0 {
				err = fmt.Errorf("cti_bounded_check: bound must be non-negative")
				break
			}
			conj, conjErr := w.GetSelectedConjecture()
			if conjErr != nil {
				err = conjErr
				break
			}
			if conj == nil {
				err = fmt.Errorf("cti_bounded_check: no conjecture selected")
				break
			}
			found, msg, trace, checkErr := w.ParentCTI.boundedCheckTrace(bound, conj)
			if checkErr != nil {
				err = checkErr
				break
			}
			result["bound"] = bound
			result["found"] = found
			if found {
				result["result"] = "fail"
			} else {
				result["result"] = "pass"
			}
			result["message"] = msg
			result["conjecture"] = fmt.Sprint(conj.ToFormula())
			if found && trace != nil && trace.AnalysisGraph != nil {
				traceUI := s.newAnalysisGraphUIForGraphLocked(trace.AnalysisGraph)
				traceSheetID := s.registerAnalysisSheetLocked(traceUI)
				result["view"] = "trace"
				result["trace_sheet_id"] = traceSheetID
				result["trace_label"] = analysisSheetLabel(traceSheetID)
				result["trace_arg"] = AnalysisUIARGPayload(traceUI)
			}
		case "cti_minimize":
			bound := 10
			if s.CTIUI != nil && s.CTIUI.CurrentBound > 0 {
				bound = s.CTIUI.CurrentBound
			}
			inputFacts := exprStrings(w.ActiveFactExprs)
			conj, minErr := w.MinimizeConjecture(bound)
			if minErr != nil {
				err = minErr
				break
			}
			coreFacts := exprStrings(w.ActiveFactExprs)
			removedFacts := stringSliceDifference(inputFacts, coreFacts)
			result["bound"] = bound
			result["input_facts"] = inputFacts
			result["core_facts"] = coreFacts
			result["minimized_facts"] = coreFacts
			result["removed_facts"] = removedFacts
			if conj != nil {
				result["conjecture"] = fmt.Sprint(conj.ToFormula())
			}
			result["message"] = fmt.Sprintf("Conjecture minimized using BMC bound %d; kept %d of %d selected facts.", bound, len(coreFacts), len(inputFacts))
		case "cti_check_sufficient":
			selected, _ := w.GetSelectedConjecture()
			var target *goivy.Clauses
			if s.CTIUI != nil {
				target = s.CTIUI.CurrentConjecture
			}
			ok, msg := w.IsSufficient()
			populateCTICheckResult(result, "sufficient", ok, msg, selected, target)
		case "cti_check_inductive":
			selected, _ := w.GetSelectedConjecture()
			ok, msg := w.IsInductive()
			populateCTICheckResult(result, "relative_induction", ok, msg, selected, selected)
		case "cti_strengthen_preview":
			conj, conjErr := w.GetSelectedConjecture()
			if conjErr != nil {
				err = conjErr
				break
			}
			if conj == nil {
				err = fmt.Errorf("cti_strengthen_preview: no conjecture selected")
				break
			}
			result["preview"] = true
			result["conjecture"] = fmt.Sprint(conj.ToFormula())
			result["message"] = "Add this conjecture as an invariant?"
		case "cti_strengthen":
			conj, strErr := w.Strengthen()
			if strErr != nil {
				err = strErr
				break
			}
			if conj != nil {
				result["conjecture"] = fmt.Sprint(conj.ToFormula())
				if s.CompiledModule != nil && s.CompiledModule.Cfg != nil && s.CompiledModule.Cfg.AstCfg != nil {
					s.CompiledModule.LabeledConjs = append(
						s.CompiledModule.LabeledConjs,
						s.CompiledModule.Cfg.AstCfg.NewLabeledFormula(nil, conj.ToFormula()),
					)
				}
			}
			result["message"] = "Invariant strengthened"
		}
		result["concept"] = conceptGraphActionPayload(w.GraphWidget)

	case "save_invariant":
		if s.CompiledModule == nil {
			err = fmt.Errorf("save_invariant: no compiled module")
			break
		}
		content := s.saveInvariantContent()
		result["content"] = content
		result["filename"] = "invariant.ivy"
		s.emit(Event{Type: "export", Data: map[string]string{"content": content}})

	case "save_abstraction":
		// Save abstraction: export concept spaces and conjectures.
		// Matches Python ivy_ui.py save_abstraction() + ivy_ui_cti.py save_conjectures().
		if s.CompiledModule == nil {
			err = fmt.Errorf("save_abstraction: no compiled module")
			break
		}
		var sb strings.Builder
		sb.WriteString("# This file was generated by ivy.\n\n")
		for _, cs := range s.CompiledModule.ConceptSpaces {
			sb.WriteString(fmt.Sprintf("concept %v = %v\n", cs.Label, cs.Body))
		}
		if len(s.CompiledModule.AbstractionPredicates) > 0 {
			sb.WriteString("\n# abstraction predicates\n\n")
			sb.WriteString("# PDR predicate refinements are internal abstraction hints.\n")
			sb.WriteString("# They are shown here for review/debugging and may need manual rewriting before use as source invariants.\n")
			for idx, pred := range s.CompiledModule.AbstractionPredicates {
				formula := abstractionPredicateDisplay(pred)
				if formula == "" {
					continue
				}
				sb.WriteString(fmt.Sprintf("# predicate %d: %s\n", idx+1, formula))
			}
		}
		if len(s.CompiledModule.LabeledConjs) > 0 {
			sb.WriteString("\n# conjectures\n\n")
			for _, lc := range s.CompiledModule.LabeledConjs {
				label := ""
				if lc.Label != nil {
					label = fmt.Sprint(lc.Label)
				}
				formula := ""
				if lc.Formula != nil {
					if fExpr, ok := lc.Formula.(goivy.Expr); ok {
						formula = goivy.PrettyFmla(goivy.DropUniversals(fExpr))
					} else {
						formula = fmt.Sprint(lc.Formula)
					}
				}
				if label != "" {
					sb.WriteString(fmt.Sprintf("invariant [%s] %s\n", label, formula))
				} else {
					sb.WriteString(fmt.Sprintf("invariant %s\n", formula))
				}
			}
		}
		result["content"] = sb.String()
		s.emit(Event{Type: "export", Data: map[string]string{"content": sb.String()}})
	case "export":
		if sheetID := actionStringArg(args, "sheet_id"); sheetID != "" {
			w := s.ensureConceptGraphWidgetForSheetLocked(sheetID)
			if w == nil {
				err = fmt.Errorf("export: no concept graph for sheet %q", sheetID)
				break
			}
			content := graphWidgetDOT(w)
			result["content"] = content
			result["filename"] = "concept_graph.dot"
			result["mime_type"] = "text/vnd.graphviz"
			s.emit(Event{Type: "export", Data: map[string]interface{}{"filename": "concept_graph.dot", "bytes": len(content)}})
		} else if s.ConceptSess != nil {
			facts, factsErr := s.ConceptSess.GetFacts(nil)
			if factsErr != nil {
				err = factsErr
				break
			}
			s.emit(Event{Type: "export", Data: map[string]interface{}{"facts": len(facts)}})
		}
	case "get_conjectures":
		// Return conjectures/invariants from the compiled module.
		// Matches Python ivy_ui_cti.py save_conjectures.
		type conjJSON struct {
			Label   string `json:"label"`
			Formula string `json:"formula"`
		}
		var conjs []conjJSON
		if s.CompiledModule != nil {
			for _, lc := range s.CompiledModule.LabeledConjs {
				label := ""
				formula := ""
				if lc.Label != nil {
					label = fmt.Sprint(lc.Label)
				}
				if lc.Formula != nil {
					formula = fmt.Sprint(lc.Formula)
				}
				conjs = append(conjs, conjJSON{Label: label, Formula: formula})
			}
		}
		result["conjectures"] = conjs
	case "add_relation":
		// Parse a user-entered formula string and add as a concept relation.
		// Matches Python ivy_graph.py string_to_concept() + ivy_graph_ui.py add_concept_from_string().
		if formula, ok := args["formula"].(string); ok && formula != "" {
			_, parseErr := goivy.ToFormula(formula)
			if parseErr != nil {
				err = fmt.Errorf("add_relation: parse error: %w", parseErr)
				break
			}
			c := s.conceptFromFormulaString(formula)
			if s.SimpleSess != nil {
				s.SimpleSess.Domain.Concepts[formula] = c
				if c.Arity == 1 && !stringSliceContains(s.SimpleSess.Domain.NodeLabels, formula) {
					s.SimpleSess.Domain.NodeLabels = append(s.SimpleSess.Domain.NodeLabels, formula)
				}
				if c.Arity == 2 && !stringSliceContains(s.SimpleSess.Domain.Edges, formula) {
					s.SimpleSess.Domain.Edges = append(s.SimpleSess.Domain.Edges, formula)
				}
			}
			if s.AGUI != nil && s.AGUI.CurrentConceptGraph != nil {
				s.AGUI.CurrentConceptGraph.AddConcept(c)
			}
			result["concept_name"] = formula
			result["arity"] = c.Arity
			result["sorts"] = c.Sorts
			s.emit(Event{Type: "concept_updated", Data: map[string]interface{}{
				"name": formula, "formula": formula,
			}})
		} else {
			err = fmt.Errorf("add_relation: missing formula argument")
		}
	case "splatter":
		// Splatter: split a concept node into one sub-node per constant of its sort.
		// Matches Python ivy_graph.py Graph.splatter.
		conceptName, _ := args["concept"].(string)
		if conceptName == "" {
			err = fmt.Errorf("splatter requires a concept name")
			break
		}
		_, resolvedSheetID, w, uiErr := s.activeConceptGraphForActionLocked(actionName, actionStringArg(args, "sheet_id"))
		if uiErr != nil {
			err = uiErr
			break
		}
		s.seedSimpleConceptSessionIntoGraphLocked(w)
		var targetSort string
		if w != nil && w.G() != nil && w.G().ConceptSess != nil && w.G().ConceptSess.Domain != nil {
			if concept := w.G().ConceptSess.Domain.Concepts[conceptName]; concept != nil && len(concept.Sorts) > 0 {
				targetSort = concept.Sorts[0]
			}
		}
		if targetSort == "" && s.SimpleSess != nil && s.SimpleSess.Domain != nil {
			if concept := s.SimpleSess.Domain.Concepts[conceptName]; concept != nil && len(concept.Sorts) > 0 {
				targetSort = concept.Sorts[0]
			}
		}
		constants := s.compiledConstantNamesForSortLocked(targetSort)
		err = w.Splatter(conceptName, constants...)
		if err == nil {
			s.syncSimpleSessionFromGraphLocked(w)
			result["sheet_id"] = resolvedSheetID
			result["concept"] = conceptGraphActionPayload(w)
			s.emit(Event{Type: "concept_updated", Data: result["concept"]})
		}

	default:
		// Check if actionName is a known module action — execute it on the ARG.
		// Matches Python ivy_art.py execute_action() → execute() → post_state() → concrete_post().
		// Try exact match first, then with "ext:" prefix (exported actions are
		// stored as "ext:name" in the module's action map).
		if s.CompiledModule != nil && s.AG != nil {
			resolvedName := actionName
			if _, ok := s.CompiledModule.Actions.Get2(resolvedName); !ok {
				resolvedName = "ext:" + actionName
			}
			if _, ok := s.CompiledModule.Actions.Get2(resolvedName); ok {
				prestate := s.AG.LastState()
				if stateID, ok := args["state_id"].(float64); ok && int(stateID) < len(s.AG.States) {
					prestate = s.AG.States[int(stateID)]
				}
				if prestate == nil {
					s.AG.AddInitialState(nil, nil)
					s.syncARGToGraph()
					prestate = s.AG.LastState()
				}
				if prestate != nil {
					poststate, execErr := s.AG.ExecuteAction(false, resolvedName, prestate, nil)
					if execErr != nil {
						err = execErr
						break
					}
					if poststate != nil {
						s.syncARGToGraph()
						result["post_state_id"] = poststate.ID
						if poststate.Clauses != nil {
							result["post_state"] = goivy.PrettyFmla(poststate.Clauses.ToFormula())
						}
						s.emit(Event{Type: "action_executed", Data: map[string]interface{}{
							"action": resolvedName, "post_id": poststate.ID,
						}})
					}
					break
				}
			}
		}
		err = fmt.Errorf("unknown action: %s", actionName)
	}

	status := "ok"
	if err != nil {
		status = err.Error()
	}
	s.emit(Event{Type: "action_completed", Data: map[string]interface{}{"action": actionName, "status": status}})
	return result, err
}

func actionIntArg(args map[string]interface{}, key string) (int, bool) {
	if args == nil {
		return 0, false
	}
	switch v := args[key].(type) {
	case int:
		return v, true
	case float64:
		return int(v), float64(int(v)) == v
	case json.Number:
		i, err := v.Int64()
		return int(i), err == nil
	default:
		return 0, false
	}
}

func actionBoolArg(args map[string]interface{}, key string) (bool, bool) {
	if args == nil {
		return false, false
	}
	v, ok := args[key].(bool)
	return v, ok
}

func (s *Session) conceptFromFormulaString(formula string) *Concept {
	c := &Concept{Name: formula, Formula: formula}
	open := strings.Index(formula, "(")
	close := strings.LastIndex(formula, ")")
	if open <= 0 || close <= open {
		return c
	}
	baseName := strings.TrimSpace(formula[:open])
	rawArgs := strings.Split(formula[open+1:close], ",")
	var vars []string
	for _, raw := range rawArgs {
		arg := strings.TrimSpace(raw)
		if arg != "" {
			vars = append(vars, arg)
		}
	}
	c.Variables = vars
	c.Arity = len(vars)
	if s.SimpleSess != nil && s.SimpleSess.Domain != nil {
		if base := s.SimpleSess.Domain.Concepts[baseName]; base != nil && len(base.Sorts) >= c.Arity {
			c.Sorts = append([]string{}, base.Sorts[:c.Arity]...)
		}
	}
	return c
}

func stringSliceContains(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

// WebUIProofStack holds proof goal state for rendering.
// Stub: will be wired to the proof/ package.
func (s *Session) ProofStackData() *WebUIProofStack {
	s.syncProofStack()
	return s.WebUIProofStack
}

// AddProjection adds a projection concept to the domain.
// Matches Python ConceptInteractiveSession.add_edge().
func (s *Session) AddProjection(name, concept string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w := s.currentConceptGraphForProjectionLocked(); w != nil && w.G() != nil {
		if err := s.addProjectionToGraphLocked(w, name, concept); err != nil {
			return err
		}
		s.emit(Event{Type: "concept_updated", Data: conceptGraphActionPayload(w)})
		return nil
	}
	if s.ConceptSess != nil {
		// AddCustomEdge creates a projection in the concept domain
		if err := s.ConceptSess.AddCustomEdge(name, concept, concept); err != nil {
			return err
		}
	}
	s.emit(Event{Type: "concept_updated", Data: nil})
	return nil
}

func (s *Session) currentConceptGraphForProjectionLocked() *GraphWidget {
	if s.AGUI != nil && s.AGUI.CurrentConceptGraph != nil {
		return s.AGUI.CurrentConceptGraph
	}
	for _, ui := range s.SheetUIs {
		if ui != nil && ui.CurrentConceptGraph != nil {
			return ui.CurrentConceptGraph
		}
	}
	return nil
}

func (s *Session) addProjectionToGraphLocked(w *GraphWidget, name, formula string) error {
	g := w.G()
	if g == nil {
		return fmt.Errorf("add projection: no concept graph")
	}
	var cdConcept *CDConcept
	if g.InteractiveSess != nil {
		var err error
		cdConcept, err = findProjectedConcept(g.InteractiveSess, name, formula)
		if err != nil {
			return err
		}
		if cdConcept != nil && !g.InteractiveSess.Domain.Concepts.Has(name) {
			if err := g.InteractiveSess.AddEdge(name, cdConcept); err != nil {
				return err
			}
		}
	}
	simpleConcept := simpleConceptFromCDConcept(name, cdConcept)
	if simpleConcept == nil {
		simpleConcept = s.conceptFromFormulaString(name)
		if strings.TrimSpace(formula) != "" {
			simpleConcept.Formula = formula
		}
		if simpleConcept.Arity == 0 {
			simpleConcept.Arity = 2
		}
	}
	g.ConceptSess.Domain.Concepts[name] = simpleConcept
	if simpleConcept.Arity == 1 {
		if !stringSliceContains(g.ConceptSess.Domain.NodeLabels, name) {
			g.ConceptSess.Domain.NodeLabels = append(g.ConceptSess.Domain.NodeLabels, name)
		}
	} else {
		if !stringSliceContains(g.ConceptSess.Domain.Edges, name) {
			g.ConceptSess.Domain.Edges = append(g.ConceptSess.Domain.Edges, name)
		}
		g.Checks.EnsureEdge(name)
	}
	w.UpdateRelations()
	if err := w.Update(); err != nil {
		return err
	}
	s.SimpleSess = conceptSessionCopy(g.ConceptSess)
	s.toggles = g.Checks.Snapshot()
	return nil
}

func findProjectedConcept(cis *ConceptInteractiveSession, name, formula string) (*CDConcept, error) {
	if cis == nil || cis.Domain == nil || cis.Domain.Concepts == nil {
		return nil, nil
	}
	nodes := cis.Domain.Concepts.GetList("nodes")
	if len(nodes) == 0 {
		nodes = cis.Domain.ConceptsByArity(1)
	}
	for _, node := range nodes {
		projections, err := cis.GetProjections(node)
		if err != nil {
			return nil, err
		}
		for _, projection := range projections {
			if projection.Concept == nil {
				continue
			}
			projectionFormula := ""
			if projection.Concept.Formula != nil {
				projectionFormula = projection.Concept.Formula.String()
			}
			if projection.Name == name || projectionFormula == formula || projectionFormula == name {
				return projection.Concept, nil
			}
		}
	}
	return nil, nil
}

// ArgNodeAction executes an action on an ARG node.
// Dispatches to art/check/interp packages based on action name.
func (s *Session) ArgNodeAction(nodeID, action string, args map[string]interface{}) (map[string]interface{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	result := map[string]interface{}{
		"status": "ok",
		"node":   nodeID,
		"action": action,
	}

	var err error
	emitCompletion := true
	sheetID := actionStringArg(args, "sheet_id")
	ui, resolvedSheetID, uiErr := s.requireAnalysisUIForSheetLocked(sheetID)
	if uiErr == nil {
		result["sheet_id"] = resolvedSheetID
	}
	s.applyAnalysisControllerArgs(args)

	switch action {
	case "view_state":
		if uiErr != nil {
			err = uiErr
			break
		}
		stateIdx := -1
		fmt.Sscanf(nodeID, "state_%d", &stateIdx)
		if stateIdx >= 0 {
			if _, err = ui.ViewState(stateIdx, "", false); err != nil {
				break
			}
		}
		if s.ConceptSess != nil {
			if err = s.ConceptSess.Recompute(nil); err != nil {
				break
			}
			s.syncAbstractValue()
		}
	case "extension_arg_node":
		if uiErr != nil {
			err = uiErr
			break
		}
		stateIdx, ok, parseErr := parseARGStateNodeID(nodeID)
		if parseErr != nil {
			err = parseErr
			break
		}
		if !ok {
			err = fmt.Errorf("extension_arg_node: invalid ARG node %q", nodeID)
			break
		}
		label := actionStringArg(args, "extension_label")
		err = ui.RunArgNodeExtension(stateIdx, label, args)
		if err == nil {
			if ui.SyncCallback != nil {
				ui.SyncCallback()
			}
			result["extension"] = label
			result["arg"] = AnalysisUIARGPayload(ui)
			s.emit(Event{Type: "status", Data: map[string]string{"message": "Extension action " + label}})
		}
	case "check_safety":
		stateIdx := -1
		fmt.Sscanf(nodeID, "state_%d", &stateIdx)
		if uiErr == nil && stateIdx >= 0 {
			mode := ui.GetMode()
			if modeArg := actionStringArg(args, "mode"); modeArg != "" {
				mode = VerificationMode(modeArg)
			}
			safety := ui.CheckSafetyNodeResult(stateIdx, mode)
			result["safe"] = safety.Safe
			result["message"] = safety.Message
			if !safety.Safe {
				result["result"] = "fail"
			}
			result["arg"] = AnalysisUIARGPayload(ui)
			if safety.Trace != nil {
				traceUI := s.newAnalysisGraphUIForGraphLocked(safety.Trace)
				traceUI.markFinalTraceState()
				traceSheetID := s.registerAnalysisSheetLocked(traceUI)
				result["trace_arg"] = AnalysisUIARGPayload(traceUI)
				result["trace_sheet_id"] = traceSheetID
				result["trace_label"] = analysisSheetLabel(traceSheetID)
			}
		}
		s.emit(Event{Type: "status", Data: map[string]string{"message": "Safety check at node " + nodeID}})
	case "bmc":
		if uiErr != nil {
			err = uiErr
			break
		}
		stateIdx := -1
		fmt.Sscanf(nodeID, "state_%d", &stateIdx)
		if stateIdx < 0 {
			err = fmt.Errorf("bmc: invalid ARG node %q", nodeID)
			break
		}
		bound := 0
		if parsed, ok := actionIntArg(args, "bound"); ok {
			bound = parsed
		}
		if bound < 0 {
			err = fmt.Errorf("bmc: bound must be non-negative")
			break
		}
		errCond := strings.TrimSpace(actionStringArg(args, "err_cond"))
		if errCond == "" {
			errCond = strings.TrimSpace(actionStringArg(args, "error_condition"))
		}
		if errCond == "" {
			errCond = "true"
		}
		state, stateErr := ui.stateByID(stateIdx)
		if stateErr != nil {
			err = stateErr
			break
		}
		fExpr, parseErr := parseBMCErrorConditionString(errCond)
		if parseErr != nil {
			err = parseErr
			break
		}
		result["bound"] = bound
		result["err_cond"] = errCond
		boundPtr := &bound
		traceAG := ui.AG.BMC(state, fExpr, nil, boundPtr)
		if traceAG == nil {
			result["reachable"] = false
			result["found"] = false
			result["result"] = "pass"
			result["message"] = fmt.Sprintf("BMC with bound %d did not find a counterexample to:\n%s", bound, errCond)
			break
		}
		traceUI := s.newAnalysisGraphUIForGraphLocked(traceAG)
		traceUI.markFinalTraceState()
		traceSheetID := s.registerAnalysisSheetLocked(traceUI)
		result["reachable"] = true
		result["found"] = true
		result["result"] = "fail"
		result["message"] = fmt.Sprintf("BMC with bound %d found a counterexample to:\n%s", bound, errCond)
		result["trace_arg"] = AnalysisUIARGPayload(traceUI)
		result["trace_sheet_id"] = traceSheetID
		result["trace_label"] = analysisSheetLabel(traceSheetID)
		s.emit(Event{Type: "status", Data: map[string]string{"message": "BMC at node " + nodeID}})
	case "extend", "find_extension":
		stateIdx := -1
		fmt.Sscanf(nodeID, "state_%d", &stateIdx)
		if uiErr == nil && stateIdx >= 0 {
			label, extErr := ui.FindExtension(stateIdx)
			if extErr != nil {
				var closedErr *ClosedStateError
				if errors.As(extErr, &closedErr) {
					result["closed"] = true
					result["result"] = "closed"
					result["message"] = closedErr.DialogMessage()
					result["arg"] = AnalysisUIARGPayload(ui)
				} else {
					err = extErr
				}
			} else {
				result["extension"] = label
				result["arg"] = AnalysisUIARGPayload(ui)
				if ui.CurrentConceptGraph != nil {
					result["concept"] = conceptGraphActionPayload(ui.CurrentConceptGraph)
				}
			}
		}
		s.emit(Event{Type: "status", Data: map[string]string{"message": "Extended from node " + nodeID}})
	case "execute_action":
		if uiErr != nil {
			err = uiErr
			break
		}
		stateIdx := -1
		fmt.Sscanf(nodeID, "state_%d", &stateIdx)
		actionName := actionStringArg(args, "action_name")
		if stateIdx < 0 {
			err = fmt.Errorf("execute_action: invalid ARG node %q", nodeID)
			break
		}
		if actionName == "" {
			err = fmt.Errorf("execute_action: missing action_name")
			break
		}
		if execErr := ui.ExecuteAction(stateIdx, actionName); execErr != nil {
			var exhausted *ExhaustedARGActionError
			if errors.As(execErr, &exhausted) {
				result["executed_action"] = actionName
				result["exhausted"] = true
				result["message"] = exhausted.DialogMessage()
				result["arg"] = AnalysisUIARGPayload(ui)
				s.emit(Event{Type: "status", Data: map[string]string{"message": exhausted.DialogMessage(), "level": "warning"}})
				emitCompletion = false
				break
			}
			err = execErr
			break
		}
		result["executed_action"] = actionName
		result["arg"] = AnalysisUIARGPayload(ui)
		s.emit(Event{Type: "status", Data: map[string]string{"message": "Executed " + actionName + " at node " + nodeID}})
	case "mark", "mark_node":
		stateIdx := -1
		fmt.Sscanf(nodeID, "state_%d", &stateIdx)
		if uiErr == nil && stateIdx >= 0 {
			ui.MarkNode(&ARGStateRef{ID: stateIdx})
			result["arg"] = AnalysisUIARGPayload(ui)
		}
		result["marked"] = true
	case "cover", "cover_node":
		stateIdx := -1
		fmt.Sscanf(nodeID, "state_%d", &stateIdx)
		if uiErr == nil && stateIdx >= 0 {
			ok, coverErr := ui.CoverNode(stateIdx)
			result["covered"] = ok
			if coverErr != nil {
				err = coverErr
			} else {
				result["arg"] = AnalysisUIARGPayload(ui)
			}
		}
		s.emit(Event{Type: "status", Data: map[string]string{"message": "Cover node " + nodeID}})
	case "join", "join_node":
		stateIdx := -1
		fmt.Sscanf(nodeID, "state_%d", &stateIdx)
		if uiErr == nil && stateIdx >= 0 {
			err = ui.JoinNode(stateIdx)
			if err == nil {
				result["arg"] = AnalysisUIARGPayload(ui)
			}
		}
		s.emit(Event{Type: "status", Data: map[string]string{"message": "Join at node " + nodeID}})
	case "try_conjecture":
		stateIdx := -1
		fmt.Sscanf(nodeID, "state_%d", &stateIdx)
		conjStr, _ := args["conjecture"].(string)
		if uiErr == nil && stateIdx >= 0 {
			tryResult, tryErr := ui.TryConjectureResult(stateIdx, conjStr)
			if tryErr != nil {
				err = tryErr
				break
			}
			result["mode"] = string(tryResult.Mode)
			result["view"] = tryResult.View
			result["conjecture"] = tryResult.Conjecture
			result["message"] = tryResult.Message
			if tryResult.Mode == ModeBounded || tryResult.Mode == ModeInduction {
				result["reachable"] = tryResult.Reachable
			}
			if tryResult.SourceLoc.Line > 0 {
				result["lineno"] = tryResult.SourceLoc.Line
				if tryResult.SourceLoc.Filename != "" {
					result["file"] = tryResult.SourceLoc.Filename
				} else if s.FilePath != "" {
					result["file"] = s.FilePath
				}
				if s.FileContent != "" {
					result["source"] = s.FileContent
				}
			}
			if tryResult.Concept != nil {
				result["concept"] = conceptGraphActionPayload(tryResult.Concept)
			}
			if tryResult.Trace != nil {
				traceUI := s.newAnalysisGraphUIForGraphLocked(tryResult.Trace)
				traceUI.markFinalTraceState()
				traceSheetID := s.registerAnalysisSheetLocked(traceUI)
				result["trace_arg"] = AnalysisUIARGPayload(traceUI)
				result["trace_sheet_id"] = traceSheetID
				result["trace_label"] = analysisSheetLabel(traceSheetID)
			}
		}
		s.emit(Event{Type: "status", Data: map[string]string{"message": "Try conjecture at node " + nodeID}})
	case "try_conjecture_choices":
		if uiErr != nil {
			err = uiErr
			break
		}
		stateIdx := -1
		fmt.Sscanf(nodeID, "state_%d", &stateIdx)
		if stateIdx < 0 {
			err = fmt.Errorf("try_conjecture_choices: invalid ARG node %q", nodeID)
			break
		}
		choices, choiceErr := ui.TryConjectureChoices(stateIdx)
		if choiceErr != nil {
			err = choiceErr
			break
		}
		result["choices"] = choices
	case "try_remembered":
		stateIdx := -1
		fmt.Sscanf(nodeID, "state_%d", &stateIdx)
		goalName, _ := args["goal"].(string)
		if uiErr == nil && stateIdx >= 0 {
			err = ui.TryRememberedGraph(stateIdx, goalName)
			if err == nil && ui.CurrentConceptGraph != nil {
				result["concept"] = map[string]interface{}{
					"elements": RenderConceptGraph(s.SimpleSess, ui.CurrentConceptGraph.G().Checks).Elements,
				}
			}
		}
		s.emit(Event{Type: "status", Data: map[string]string{"message": "Try remembered at node " + nodeID}})
	case "try_remembered_choices":
		if uiErr != nil {
			err = uiErr
			break
		}
		names := ui.RememberedGraphNames()
		choices := make([]ChoiceItem, 0, len(names))
		for _, name := range names {
			choices = append(choices, ChoiceItem{Label: name, Value: name})
		}
		result["choices"] = choices
	case "delete", "delete_node":
		stateIdx := -1
		fmt.Sscanf(nodeID, "state_%d", &stateIdx)
		if uiErr == nil && stateIdx >= 0 {
			ui.DeleteNode(stateIdx)
			result["arg"] = AnalysisUIARGPayload(ui)
		}
		s.emit(Event{Type: "status", Data: map[string]string{"message": "Delete node " + nodeID}})
	case "recalculate", "recalculate_edge":
		srcIdx := -1
		tgtIdx := -1
		fmt.Sscanf(nodeID, "state_%d", &srcIdx)
		if args != nil {
			if t, ok := args["target"].(string); ok {
				fmt.Sscanf(t, "state_%d", &tgtIdx)
			}
		}
		if uiErr == nil && srcIdx >= 0 && tgtIdx >= 0 {
			ui.RecalculateEdge(srcIdx, tgtIdx)
		} else if uiErr == nil {
			ui.RecalculateAll()
		}
		if uiErr != nil {
			err = uiErr
		} else {
			result["arg"] = AnalysisUIARGPayload(ui)
		}
		s.emit(Event{Type: "status", Data: map[string]string{"message": "Recalculated at " + nodeID}})
	case "decompose", "decompose_edge":
		srcIdx := -1
		tgtIdx := -1
		fmt.Sscanf(nodeID, "state_%d", &srcIdx)
		if args != nil {
			if t, ok := args["target"].(string); ok {
				fmt.Sscanf(t, "state_%d", &tgtIdx)
			}
		}
		if uiErr != nil {
			err = uiErr
		} else if srcIdx >= 0 && tgtIdx >= 0 {
			subArt, decompErr := ui.DecomposeEdgeGraph(srcIdx, tgtIdx)
			if decompErr != nil {
				err = decompErr
			} else if subArt != nil {
				subUI := s.newAnalysisGraphUIForGraphLocked(subArt)
				subSheetID := s.registerAnalysisSheetLocked(subUI)
				result["decomposed"] = true
				result["sheet_id"] = subSheetID
				result["sub_arg"] = AnalysisUIARGPayload(subUI)
			}
		}
		s.emit(Event{Type: "status", Data: map[string]string{"message": "Decomposed at " + nodeID}})
	case "view_source", "view_source_edge":
		srcIdx := -1
		tgtIdx := -1
		fmt.Sscanf(nodeID, "state_%d", &srcIdx)
		if args != nil {
			if t, ok := args["target"].(string); ok {
				fmt.Sscanf(t, "state_%d", &tgtIdx)
			}
		}
		if uiErr == nil && srcIdx >= 0 && tgtIdx >= 0 {
			filename, lineno, vsErr := ui.ViewSourceEdge(srcIdx, tgtIdx)
			if vsErr == nil {
				result["file"] = filename
				result["lineno"] = lineno
				if source, srcErr := s.sourceText(filename); srcErr == nil {
					result["source"] = source
				}
			} else {
				result["file"] = s.FilePath
				if source, srcErr := s.sourceText(s.FilePath); srcErr == nil {
					result["source"] = source
				}
			}
		} else {
			result["file"] = s.FilePath
			if source, srcErr := s.sourceText(s.FilePath); srcErr == nil {
				result["source"] = source
			}
		}
	default:
		err = fmt.Errorf("unknown ARG action: %s", action)
	}

	if err != nil {
		return result, err
	}
	if emitCompletion {
		s.emit(Event{Type: "action_completed", Data: map[string]string{"action": action}})
	}
	return result, nil
}

func (s *Session) sourceText(filename string) (string, error) {
	if s.FileContent != "" {
		if filename == "" || filename == s.FilePath || filepath.Base(filename) == filepath.Base(s.FilePath) {
			return s.FileContent, nil
		}
	}
	if filename != "" {
		if by, err := os.ReadFile(filename); err == nil {
			return string(by), nil
		}
	}
	if s.FileContent != "" {
		return s.FileContent, nil
	}
	return "", fmt.Errorf("no source text available")
}

// ProofGoalAction executes an action on a proof goal node.
// Dispatches to the proof/ package based on action name.
func (s *Session) ProofGoalAction(goalID, action string) (map[string]interface{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	result := map[string]interface{}{
		"status": "ok",
		"goal":   goalID,
		"action": action,
	}

	// Find the goal by ID.
	var goal *goivy.ProofGoal
	if s.ProofMgr != nil {
		id := -1
		fmt.Sscanf(goalID, "goal_%d", &id)
		if id < 0 {
			fmt.Sscanf(goalID, "%d", &id)
		}
		for _, g := range s.ProofMgr.Goals.Stack {
			if g.ID == id {
				goal = g
				break
			}
		}
	}

	switch action {
	case "view":
		if goal != nil && goal.Formula != nil {
			result["info"] = goivy.PrettyFmla(goal.Formula)
			result["id"] = goal.ID
			if goal.Parent != nil {
				result["parent_id"] = goal.Parent.ID
			}
		} else {
			result["info"] = "Proof goal " + goalID + " (no formula)"
		}

	case "apply_tactic":
		s.emit(Event{Type: "status", Data: map[string]string{
			"message": "Tactic application at goal " + goalID + ": proof infrastructure wired, Z3 required",
		}})

	case "refute":
		if goal != nil {
			s.ProofMgr.Goals.Remove(goal)
			result["refuted"] = true
			s.syncProofStack()
			s.emit(Event{Type: "proof_updated", Data: nil})
		} else {
			result["refuted"] = false
		}

	case "push":
		if goal != nil {
			sub := &goivy.ProofGoal{Formula: goal.Formula}
			s.ProofMgr.Goals.Push(sub)
			s.syncProofStack()
			s.emit(Event{Type: "proof_updated", Data: nil})
			result["new_goal_id"] = sub.ID
		}

	case "pop":
		popped := s.ProofMgr.Goals.Pop()
		if popped != nil {
			result["popped_id"] = popped.ID
			s.syncProofStack()
			s.emit(Event{Type: "proof_updated", Data: nil})
		}

	default:
		return result, fmt.Errorf("unknown proof action: %s", action)
	}

	return result, nil
}

// SaveState serializes the current session state as JSON.
func (s *Session) SaveState() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	checks := s.ensureConceptChecksLocked()
	s.toggles = checks.Snapshot()
	sheets := []map[string]interface{}{s.analysisSheetStateLocked(rootSheetID, "Sheet 1", s.AGUI)}
	for _, sheetID := range s.sortedAnalysisSheetIDsLocked() {
		if sheetID == rootSheetID {
			continue
		}
		sheets = append(sheets, s.analysisSheetStateLocked(sheetID, sheetID, s.SheetUIs[sheetID]))
	}
	if s.EventViewer != nil {
		for _, sheetID := range s.EventViewer.SheetNames() {
			if sheet := s.EventViewer.GetSheet(sheetID); sheet != nil {
				sheets = append(sheets, eventSheetState(s.EventViewer, sheet))
			}
		}
	}
	fileName := ""
	if s.FilePath != "" {
		fileName = filepath.Base(s.FilePath)
	}
	mode := string(DefaultMode)
	if s.AGUI != nil && s.AGUI.Mode != "" {
		mode = string(s.AGUI.Mode)
	}
	data, _ := json.Marshal(map[string]interface{}{
		"analysis_state_format":  "ivyweb-json",
		"analysis_state_version": 1,
		"python_a2g_equivalent":  false,
		"session_id":             s.ID,
		"fileName":               fileName,
		"filePath":               s.FilePath,
		"fileContent":            s.FileContent,
		"mode":                   mode,
		"activeSheetId":          rootSheetID,
		"selectedArgNode":        nil,
		"edgeVisibility":         map[string]interface{}{},
		"labelVisibility":        map[string]interface{}{},
		"toggles":                s.toggles,
		"sheets":                 sheets,
	})
	return data
}

func (s *Session) sortedAnalysisSheetIDsLocked() []string {
	ids := make([]string, 0, len(s.SheetUIs))
	for id := range s.SheetUIs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (s *Session) analysisSheetStateLocked(sheetID, label string, ui *AnalysisGraphUI) map[string]interface{} {
	argElements := []WebUICyElement{}
	argState := NewWebUIAnalysisGraphState()
	if ui != nil && ui.AG != nil {
		argState = AnalysisUIARGState(ui)
		if cy := RenderAnalysisUIARG(ui); cy != nil {
			argElements = cy.Elements
		}
	} else if sheetID == rootSheetID && s.Graph != nil {
		argState = s.Graph
		if cy := RenderWebUIARG(s.Graph); cy != nil {
			argElements = cy.Elements
		}
	}
	conceptElements := []WebUICyElement{}
	if ui != nil && ui.CurrentConceptGraph != nil && ui.CurrentConceptGraph.G() != nil {
		g := ui.CurrentConceptGraph.G()
		if g.ConceptSess != nil {
			if cy := RenderConceptGraph(g.ConceptSess, g.Checks); cy != nil {
				conceptElements = cy.Elements
			}
		}
	} else if sheetID == rootSheetID && s.SimpleSess != nil {
		if cy := RenderConceptGraph(s.SimpleSess, s.ensureConceptChecksLocked()); cy != nil {
			conceptElements = cy.Elements
		}
	}
	return map[string]interface{}{
		"id":              sheetID,
		"type":            "analysis",
		"label":           label,
		"selectedArgNode": nil,
		"arg": map[string]interface{}{
			"analysis_graph_state": argState,
			"elements":             argElements,
			"positions":            nil,
		},
		"concept": map[string]interface{}{
			"elements":  conceptElements,
			"positions": nil,
		},
	}
}

func eventSheetState(viewer *EventTraceViewer, sheet *EventSheet) map[string]interface{} {
	return map[string]interface{}{
		"id":                   sheet.Name,
		"type":                 "events",
		"label":                sheet.Label,
		"events":               sheet.Events,
		"patterns":             append([]string{}, viewer.Patterns...),
		"trace_text":           sheet.TraceText,
		"trace_text_detailed":  sheet.TraceTextDetailed,
		"selectedEventAddress": nil,
	}
}

// CheckResult holds the result of a verification check.
type WebUICheckResult struct {
	Result                string   `json:"result"` // "pass", "fail", "error"
	Message               string   `json:"message"`
	Z3Contacted           bool     `json:"z3_contacted"`                // true if Z3 was actually called
	FailedConjecture      string   `json:"failed_conjecture,omitempty"` // formula text if fail
	FailedLabel           string   `json:"failed_label,omitempty"`      // label if fail
	UsedRelations         []string `json:"used_relations,omitempty"`    // relations to auto-check "+"
	CounterexampleTrace   string   `json:"counterexample_trace,omitempty"`
	CounterexampleDetails string   `json:"counterexample_details,omitempty"`
}

type webUIConjChecker struct {
	session        *Session
	mod            *goivy.Module
	lf             *goivy.LabeledFormula
	conj           *goivy.Clauses
	cond           *goivy.Clauses
	index          int
	total          int
	label          string
	displayFormula string
	failed         bool
	onStart        func(*webUIConjChecker)
}

func newWebUIConjChecker(session *Session, mod *goivy.Module, lf *goivy.LabeledFormula, index, total int) (*webUIConjChecker, error) {
	if lf == nil || lf.Formula == nil {
		return nil, fmt.Errorf("nil conjecture")
	}
	fmla, ok := lf.Formula.(goivy.Expr)
	if !ok {
		return nil, fmt.Errorf("conjecture formula has type %T, want goivy.Expr", lf.Formula)
	}
	conj := goivy.FormulaToClauses(fmla, nil)
	witness := func(v *goivy.LogicVariable) goivy.Expr {
		return goivy.VarToSkolem("@", v)
	}
	cond := goivy.DualClauses(conj, witness, mod.Instantiator)
	displayFormula := goivy.PrettyFmla(goivy.DropUniversals(conj.ToFormula()))
	for fi, f := range cond.Fmlas {
		cf, err := goivy.ConcretizeSorts(f, nil)
		if err != nil {
			return nil, fmt.Errorf("sort inference failed for conjecture %q: %w", displayFormula, err)
		}
		cond.Fmlas[fi] = cf
	}
	label := ""
	if lf.Label != nil {
		label = fmt.Sprint(lf.Label)
	}
	return &webUIConjChecker{
		session:        session,
		mod:            mod,
		lf:             lf,
		conj:           conj,
		cond:           cond,
		index:          index,
		total:          total,
		label:          label,
		displayFormula: displayFormula,
	}, nil
}

func (c *webUIConjChecker) Cond() *goivy.Clauses { return c.cond }
func (c *webUIConjChecker) Start() {
	if c.onStart != nil {
		c.onStart(c)
	}
	conjName := c.displayFormula
	if c.label != "" {
		conjName = c.label
	}
	if c.session != nil {
		c.session.checkProgress("induction", fmt.Sprintf("Checking conjecture %d of %d: %s", c.index+1, c.total, conjName), map[string]interface{}{
			"current":      c.index + 1,
			"total":        c.total,
			"conjecture":   c.displayFormula,
			"label":        c.label,
			"z3_contacted": true,
		})
	}
}
func (c *webUIConjChecker) Sat() bool {
	if c.mod != nil && c.mod.Cfg != nil && c.mod.Cfg.OnlyCheckUnprovable {
		return true
	}
	c.failed = true
	return false
}
func (c *webUIConjChecker) Unsat() bool {
	if c.mod != nil && c.mod.Cfg != nil && c.mod.Cfg.OnlyCheckUnprovable {
		c.failed = true
		return false
	}
	return true
}
func (c *webUIConjChecker) Assume() bool { return false }
func (c *webUIConjChecker) Fail() bool {
	c.failed = true
	return false
}
func (c *webUIConjChecker) Pass() bool                        { return true }
func (c *webUIConjChecker) GetAnnot() *goivy.ActionAnnotation { return c.lf.Annot }
func (c *webUIConjChecker) Failed() bool                      { return c.failed }
func (c *webUIConjChecker) GetLF() *goivy.LabeledFormula      { return c.lf }

type webUIInductionHeartbeat struct {
	session *Session
	mode    string
	done    chan struct{}
	once    sync.Once
	mu      sync.Mutex
	active  *webUIConjChecker
	started time.Time
}

func startWebUIInductionHeartbeat(session *Session, mode string) *webUIInductionHeartbeat {
	h := &webUIInductionHeartbeat{
		session: session,
		mode:    mode,
		done:    make(chan struct{}),
	}
	go h.run()
	return h
}

func (h *webUIInductionHeartbeat) Stop() {
	h.once.Do(func() {
		close(h.done)
	})
}

func (h *webUIInductionHeartbeat) SetActive(checker *webUIConjChecker) {
	h.mu.Lock()
	h.active = checker
	h.started = time.Now()
	h.mu.Unlock()
}

func (h *webUIInductionHeartbeat) Active() *webUIConjChecker {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.active
}

func (h *webUIInductionHeartbeat) run() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-h.done:
			return
		case <-ticker.C:
			h.emit()
		}
	}
}

func (h *webUIInductionHeartbeat) emit() {
	h.mu.Lock()
	checker := h.active
	started := h.started
	h.mu.Unlock()
	if checker == nil || started.IsZero() {
		return
	}
	elapsed := time.Since(started)
	if elapsed < time.Second {
		return
	}
	conjName := checker.displayFormula
	if checker.label != "" {
		conjName = checker.label
	}
	h.session.checkProgress(h.mode, fmt.Sprintf("Still checking conjecture %d of %d: %s (%ds)", checker.index+1, checker.total, conjName, int(elapsed.Seconds())), map[string]interface{}{
		"current":      checker.index + 1,
		"total":        checker.total,
		"conjecture":   checker.displayFormula,
		"label":        checker.label,
		"elapsed_ms":   elapsed.Milliseconds(),
		"z3_contacted": true,
	})
}

func (s *Session) recheckCounterexampleWithShrink(ag *goivy.AnalysisGraph, postState *goivy.State, checker *webUIConjChecker, relsToMin []string) *goivy.TraceBase {
	var trace *goivy.TraceBase
	func() {
		defer func() {
			if r := recover(); r != nil {
				dispName := checker.label
				if dispName == "" {
					dispName = checker.displayFormula
				}
				fmt.Printf("checkInduction: Z3 error minimizing counterexample for conjecture %q: %v\n", dispName, r)
			}
		}()
		trace = goivy.CheckFinalCond(ag, postState, checker.cond, relsToMin, true)
	}()
	return trace
}

// RunCheck runs verification in the specified mode using the compiled module and Z3.
func (s *Session) RunCheck(mode string) *WebUICheckResult {
	return s.RunCheckWithOptions(mode, CheckOptions{})
}

func (s *Session) RunCheckWithOptions(mode string, options CheckOptions) *WebUICheckResult {
	ctx := options.Context
	if ctx == nil {
		ctx = context.Background()
	}
	stopCancelWatcher := s.watchCheckCancellation(ctx)
	defer stopCancelWatcher()
	return s.runCheckWithContext(ctx, mode, options)
}

func (s *Session) watchCheckCancellation(ctx context.Context) func() {
	done := make(chan struct{})
	var z3ctxs []interface{ Interrupt() }
	if s.CompiledModule != nil {
		z3ctxs = append(z3ctxs, goivy.Z3ContextForModule(s.CompiledModule))
	}
	if s.InductionModule != nil && s.InductionModule != s.CompiledModule {
		z3ctxs = append(z3ctxs, goivy.Z3ContextForModule(s.InductionModule))
	}
	go func() {
		select {
		case <-ctx.Done():
			for _, z3ctx := range z3ctxs {
				if z3ctx != nil {
					z3ctx.Interrupt()
				}
			}
		case <-done:
		}
	}()
	return func() { close(done) }
}

func (s *Session) checkCancelled(ctx context.Context, mode string) *WebUICheckResult {
	if ctx == nil || ctx.Err() == nil {
		return nil
	}
	msg := fmt.Sprintf("%s check cancelled", mode)
	s.emit(Event{Type: "check_progress", Data: map[string]interface{}{
		"mode":    mode,
		"message": msg,
		"level":   "warning",
	}})
	return &WebUICheckResult{Result: "cancelled", Message: msg}
}

func (s *Session) checkProgress(mode, message string, fields map[string]interface{}) {
	data := map[string]interface{}{
		"mode":    mode,
		"message": message,
		"level":   "info",
	}
	for k, v := range fields {
		data[k] = v
	}
	s.emit(Event{Type: "check_progress", Data: data})
	s.emit(Event{Type: "status", Data: map[string]string{"message": message, "level": "info"}})
}

func (s *Session) runCheckWithContext(ctx context.Context, mode string, options CheckOptions) *WebUICheckResult {
	if cancelled := s.checkCancelled(ctx, mode); cancelled != nil {
		return cancelled
	}
	s.applyAnalysisControllerOptions(options)
	if s.CompiledModule == nil {
		return &WebUICheckResult{Result: "error", Message: "No module loaded — load an .ivy file first"}
	}

	switch mode {
	case "induction":
		checkMod := s.inductionCheckModule()
		if checkMod == nil {
			return &WebUICheckResult{Result: "error", Message: "No module loaded — load an .ivy file first"}
		}
		// Check inductiveness of conjectures using Z3.
		// Matches Python ivy_ui_cti.py check_inductiveness():
		// tests each conjecture against init + all conjectures as background.
		if s.ConceptSess != nil {
			s.checkProgress(mode, "Preparing concept graph for induction check...", nil)
			if err := s.ConceptSess.Recompute(nil); err != nil {
				return &WebUICheckResult{Result: "error", Message: err.Error()}
			}
			if cancelled := s.checkCancelled(ctx, mode); cancelled != nil {
				return cancelled
			}
			s.syncAbstractValue()
		}

		// Check inductiveness of conjectures using Z3.
		// Matches Python ivy_ui_cti.py check_inductiveness():
		//   1. make_check_art(precond=conjectures) — build pre-state with conjectures
		//   2. Convert each conjecture to its negated final condition
		//   3. Check final conditions against the post-state without shrinking
		//   4. If SAT → conjecture not inductive, reconstruct and show its trace
		conjs := checkMod.LabeledConjs
		if len(conjs) == 0 {
			return &WebUICheckResult{Result: "pass", Message: "No conjectures to check"}
		}
		s.checkProgress(mode, fmt.Sprintf("Preparing %d conjecture(s) for induction check...", len(conjs)), map[string]interface{}{
			"current": 0,
			"total":   len(conjs),
		})

		// Convert conjectures to Clauses, matching Python module.conjs property:
		//   formula_to_clauses(lc.formula) → strips ForAll, stores open formula.
		// Sort inference is now done at compile time (SortInfer → ConcretizeSorts),
		// matching Python's sortify_with_inference in LabeledFormula.cmpl.
		var conjClauses []*goivy.Clauses
		for _, lc := range conjs {
			if lc.Formula != nil {
				conjClauses = append(conjClauses, goivy.FormulaToClauses(lc.Formula.(goivy.Expr), nil))
			}
		}
		if cancelled := s.checkCancelled(ctx, mode); cancelled != nil {
			return cancelled
		}

		// make_check_art: build analysis graph, execute env_action to get post-state
		// Matches Python: ag,post,fail = make_check_art(precond=self.conjectures)
		s.checkProgress(mode, "Building induction transition relation...", map[string]interface{}{
			"current": 0,
			"total":   len(conjs),
		})
		ag, postState, _, err := goivy.MakeCheckArt(checkMod, "", conjClauses)
		if err != nil {
			return &WebUICheckResult{Result: "error", Message: fmt.Sprintf("MakeCheckArt: %v", err)}
		}
		if cancelled := s.checkCancelled(ctx, mode); cancelled != nil {
			return cancelled
		}
		var relsToMin []string
		if s.CTIUI != nil && s.CTIUI.RelationsToMinimize != "" && s.CTIUI.RelationsToMinimize != "relations to minimize" {
			relsToMin = strings.Fields(s.CTIUI.RelationsToMinimize)
		}

		var webCheckers []*webUIConjChecker
		for i, lc := range conjs {
			if lc.Formula == nil {
				continue
			}
			checker, err := newWebUIConjChecker(s, checkMod, lc, i, len(conjs))
			if err != nil {
				return &WebUICheckResult{Result: "error", Message: err.Error()}
			}
			webCheckers = append(webCheckers, checker)
		}

		useDirectFallback := false
		heartbeat := startWebUIInductionHeartbeat(s, mode)
		defer heartbeat.Stop()
		for _, checker := range webCheckers {
			checker.onStart = heartbeat.SetActive
		}
		var z3err error
		checksPassed := true
		func() {
			defer func() {
				if r := recover(); r != nil {
					dispName := ""
					if activeChecker := heartbeat.Active(); activeChecker != nil {
						dispName = activeChecker.label
						if dispName == "" {
							dispName = activeChecker.displayFormula
						}
					}
					if dispName == "" {
						z3err = fmt.Errorf("Z3 error checking conjectures: %v", r)
					} else {
						z3err = fmt.Errorf("Z3 error checking conjecture %q: %v", dispName, r)
					}
				}
			}()
			checkers := make([]goivy.Checker, 0, len(webCheckers))
			for _, checker := range webCheckers {
				checkers = append(checkers, checker)
			}
			checksPassed = goivy.CheckFcsInStateWithAG(checkMod, ag, postState, checkers)
		}()
		if cancelled := s.checkCancelled(ctx, mode); cancelled != nil {
			cancelled.Z3Contacted = true
			return cancelled
		}
		if z3err != nil {
			useDirectFallback = true
			for _, checker := range webCheckers {
				checker.failed = false
				checker.onStart = heartbeat.SetActive
			}
		} else if !checksPassed {
			var failed *webUIConjChecker
			for _, checker := range webCheckers {
				if checker.Failed() {
					failed = checker
					break
				}
			}
			if failed == nil {
				return &WebUICheckResult{
					Z3Contacted: true,
					Result:      "fail",
					Message:     "Induction check failed, but no failing conjecture was reported.",
				}
			}
			var cexTrace *goivy.TraceBase
			z3err = nil
			func() {
				defer func() {
					if r := recover(); r != nil {
						dispName := failed.label
						if dispName == "" {
							dispName = failed.displayFormula
						}
						z3err = fmt.Errorf("Z3 error reconstructing counterexample for conjecture %q: %v", dispName, r)
						fmt.Printf("checkInduction: %v\n", z3err)
					}
				}()
				cexTrace = goivy.CheckFinalCond(ag, postState, failed.cond, relsToMin, true)
			}()
			if cancelled := s.checkCancelled(ctx, mode); cancelled != nil {
				cancelled.Z3Contacted = true
				return cancelled
			}
			if z3err != nil {
				return &WebUICheckResult{
					Z3Contacted:      true,
					Result:           "fail",
					Message:          fmt.Sprintf("Could not reconstruct counterexample (solver error): %v", z3err),
					FailedConjecture: failed.displayFormula,
					FailedLabel:      failed.label,
				}
			}
			traceText := ""
			cexDetails := ""
			if cexTrace != nil {
				var feedbackErr error
				traceText, cexDetails, feedbackErr = s.installCounterexampleFeedback(cexTrace, failed.cond, failed.conj)
				if feedbackErr != nil {
					return &WebUICheckResult{Z3Contacted: true, Result: "error", Message: feedbackErr.Error()}
				}
			}
			return &WebUICheckResult{
				Z3Contacted:           true,
				Result:                "fail",
				Message:               "The following conjecture is not relatively inductive:",
				FailedConjecture:      failed.displayFormula,
				FailedLabel:           failed.label,
				UsedRelations:         relationNamesUsedByClauses(checkMod, failed.cond),
				CounterexampleTrace:   traceText,
				CounterexampleDetails: cexDetails,
			}
		}

		if useDirectFallback {
			for _, checker := range webCheckers {
				if cancelled := s.checkCancelled(ctx, mode); cancelled != nil {
					return cancelled
				}
				checker.Start()
				var cexTrace *goivy.TraceBase
				var z3err error
				func() {
					defer func() {
						if r := recover(); r != nil {
							dispName := checker.label
							if dispName == "" {
								dispName = checker.displayFormula
							}
							z3err = fmt.Errorf("Z3 error checking conjecture %q: %v", dispName, r)
							fmt.Printf("checkInduction: %v\n", z3err)
						}
					}()
					cexTrace = goivy.CheckFinalCond(ag, postState, checker.cond, relsToMin, false)
				}()
				if cancelled := s.checkCancelled(ctx, mode); cancelled != nil {
					cancelled.Z3Contacted = true
					return cancelled
				}
				if z3err != nil {
					return &WebUICheckResult{
						Z3Contacted:      true,
						Result:           "fail",
						Message:          fmt.Sprintf("Could not check conjecture (solver error): %v", z3err),
						FailedConjecture: checker.displayFormula,
						FailedLabel:      checker.label,
					}
				}
				if cexTrace != nil {
					checker.failed = true
					if len(relsToMin) > 0 {
						if minimizedTrace := s.recheckCounterexampleWithShrink(ag, postState, checker, relsToMin); minimizedTrace != nil {
							cexTrace = minimizedTrace
						}
					}
					traceText := ""
					cexDetails := ""
					var feedbackErr error
					traceText, cexDetails, feedbackErr = s.installCounterexampleFeedback(cexTrace, checker.cond, checker.conj)
					if feedbackErr != nil {
						return &WebUICheckResult{Z3Contacted: true, Result: "error", Message: feedbackErr.Error()}
					}
					return &WebUICheckResult{
						Z3Contacted:           true,
						Result:                "fail",
						Message:               "The following conjecture is not relatively inductive:",
						FailedConjecture:      checker.displayFormula,
						FailedLabel:           checker.label,
						UsedRelations:         relationNamesUsedByClauses(checkMod, checker.cond),
						CounterexampleTrace:   traceText,
						CounterexampleDetails: cexDetails,
					}
				}
			}
		}

		// All passed — build success message.
		s.checkProgress(mode, "Induction check complete: invariant is inductive.", map[string]interface{}{
			"current": len(conjs),
			"total":   len(conjs),
		})
		// Python: lines = [str(c) for c in conjs]
		// str(Clauses) → repr(Let(And(*fmlas))) → str(And(*fmlas))
		// → pretty_fmla(And(*fmlas)) → ugly(And(*fmlas), 0)
		// For a single formula, And(fmla) through nary_paren produces "(fmla_str)".
		var lines []string
		for _, checker := range webCheckers {
			if checker.conj != nil {
				// ToOpenFormula returns And(*fmlas) — matching Python's to_let path.
				// PrettyFmla on And(fmla) produces "(fmla_str)" via nary_paren.
				openFmla := checker.conj.ToOpenFormula()
				lines = append(lines, goivy.PrettyFmla(openFmla))
			}
		}
		return &WebUICheckResult{
			Z3Contacted: true,
			Result:      "pass",
			Message:     "Inductive invariant found:\n" + strings.Join(lines, "\n"),
		}

	case "bounded":
		// Bounded model checking via bmc.CheckIsolate + Z3.
		// Matches Python ivy_ui_cti.py bmc_conjecture / ivy_bmc.py check_isolate.
		mod := s.CompiledModule
		if !hasBoundedChecks(mod) {
			return &WebUICheckResult{Result: "pass", Message: "No conjectures or actions to check (BMC)"}
		}
		nSteps := 10
		if options.Bound > 0 {
			nSteps = options.Bound
		}
		if s.CTIUI != nil {
			s.CTIUI.CurrentBound = nSteps
		}
		bmcCfg := goivy.DefaultConfig(mod, nSteps)
		var bmcResult *goivy.BMCResult
		var bmcErr error
		func() {
			defer func() {
				if r := recover(); r != nil {
					bmcErr = fmt.Errorf("BMC panic: %v", r)
				}
			}()
			bmcResult = goivy.BMCCheckIsolate(bmcCfg)
			bmcErr = bmcResult.Error
		}()
		if bmcErr != nil {
			return &WebUICheckResult{Z3Contacted: true, Result: "error", Message: bmcErr.Error()}
		}
		if bmcResult.Found {
			if bmcResult.Trace != nil {
				s.AG = bmcResult.Trace.AnalysisGraph
				s.AGUI.AG = s.AG
				s.syncARGToGraph()
			}
			return &WebUICheckResult{
				Z3Contacted: true,
				Result:      "fail",
				Message:     bmcResult.Message,
			}
		}
		return &WebUICheckResult{
			Z3Contacted: true,
			Result:      "pass",
			Message:     bmcResult.Message,
		}

	case "pdr":
		// PDR/IC3 via tactics.UPDR (matches Python tactics.py UPDR class).
		if s.ConceptSess != nil {
			if err := s.ConceptSess.Recompute(nil); err != nil {
				return &WebUICheckResult{Result: "error", Message: err.Error()}
			}
			s.syncAbstractValue()
		}
		if s.CompiledModule == nil {
			return &WebUICheckResult{Result: "error", Message: "PDR: no compiled module"}
		}
		valid, pdrErr := s.runUPDR()
		if pdrErr != nil {
			return &WebUICheckResult{Z3Contacted: true, Result: "error", Message: fmt.Sprintf("PDR error: %v", pdrErr)}
		}
		if valid {
			numFrames := 0
			if s.AG != nil {
				numFrames = len(s.AG.States)
			}
			return &WebUICheckResult{
				Z3Contacted: true,
				Result:      "pass",
				Message:     fmt.Sprintf("Invariant found (%d frames)", numFrames),
			}
		}
		return &WebUICheckResult{Z3Contacted: true, Result: "fail", Message: "Counterexample found"}

	case "concrete":
		// Concrete checking: checks conjectures hold in the initial state.
		// Matches Python check_conjs_in_state + check_safety_in_state.
		// Uses MakeCheckArt to build pre/post states, then checks each
		// conjecture via CheckFinalCond against the post-state.
		conjs := s.CompiledModule.LabeledConjs
		if len(conjs) == 0 {
			return &WebUICheckResult{Result: "pass", Message: "No conjectures to check (concrete)"}
		}
		var conjClauses []*goivy.Clauses
		for _, lc := range conjs {
			if lc.Formula != nil {
				conjClauses = append(conjClauses, goivy.FormulaToClauses(lc.Formula.(goivy.Expr), nil))
			}
		}
		ag, postState, _, err := goivy.MakeCheckArt(s.CompiledModule, "", conjClauses)
		if err != nil {
			return &WebUICheckResult{Z3Contacted: true, Result: "error", Message: fmt.Sprintf("concrete: %v", err)}
		}
		for i, lc := range conjs {
			if lc.Formula == nil || i >= len(conjClauses) {
				continue
			}
			conj := conjClauses[i]
			displayFormula := goivy.PrettyFmla(goivy.DropUniversals(conj.ToFormula()))
			label := ""
			if lc.Label != nil {
				label = fmt.Sprint(lc.Label)
			}
			witness := func(v *goivy.LogicVariable) goivy.Expr {
				return goivy.VarToSkolem("@", v)
			}
			finalCond := goivy.DualClauses(conj, witness, s.CompiledModule.Instantiator)
			for fi, f := range finalCond.Fmlas {
				if cf, cerr := goivy.ConcretizeSorts(f, nil); cerr == nil {
					finalCond.Fmlas[fi] = cf
				}
			}
			var cexTrace *goivy.TraceBase
			var z3err error
			func() {
				defer func() {
					if r := recover(); r != nil {
						z3err = fmt.Errorf("Z3 error: %v", r)
					}
				}()
				cexTrace = goivy.CheckFinalCond(ag, postState, finalCond, nil, true)
			}()
			if z3err != nil {
				return &WebUICheckResult{Z3Contacted: true, Result: "error", Message: z3err.Error()}
			}
			if cexTrace != nil {
				s.AG = cexTrace.AnalysisGraph
				s.AGUI.AG = cexTrace.AnalysisGraph
				s.syncARGToGraph()
				return &WebUICheckResult{
					Z3Contacted:      true,
					Result:           "fail",
					Message:          "Conjecture does not hold concretely:",
					FailedConjecture: displayFormula,
					FailedLabel:      label,
				}
			}
		}
		return &WebUICheckResult{
			Z3Contacted: true,
			Result:      "pass",
			Message:     "All conjectures hold concretely.",
		}

	case "abstract":
		// Abstract checking: runs alpha abstraction via Z3 to compute
		// concept graph abstract values (cardinality, edge info), then
		// checks conjectures hold in the abstract state.
		// Matches Python: recompute via alpha, then check.
		if s.ConceptSess != nil {
			var abstractErr error
			func() {
				defer func() {
					if r := recover(); r != nil {
						abstractErr = fmt.Errorf("alpha abstraction panic: %v", r)
					}
				}()
				abstractErr = s.ConceptSess.Recompute(nil)
				if abstractErr != nil {
					return
				}
				s.syncAbstractValue()
			}()
			if abstractErr != nil {
				return &WebUICheckResult{Z3Contacted: true, Result: "error", Message: abstractErr.Error()}
			}
		}
		// After alpha abstraction, check conjectures via the same path as concrete.
		conjs := s.CompiledModule.LabeledConjs
		if len(conjs) == 0 {
			return &WebUICheckResult{Z3Contacted: true, Result: "pass", Message: "Abstract check completed, no conjectures to verify."}
		}
		var conjClauses []*goivy.Clauses
		for _, lc := range conjs {
			if lc.Formula != nil {
				conjClauses = append(conjClauses, goivy.FormulaToClauses(lc.Formula.(goivy.Expr), nil))
			}
		}
		ag, postState, _, err := goivy.MakeCheckArt(s.CompiledModule, "", conjClauses)
		if err != nil {
			return &WebUICheckResult{Z3Contacted: true, Result: "error", Message: fmt.Sprintf("abstract: %v", err)}
		}
		for i, lc := range conjs {
			if lc.Formula == nil || i >= len(conjClauses) {
				continue
			}
			conj := conjClauses[i]
			displayFormula := goivy.PrettyFmla(goivy.DropUniversals(conj.ToFormula()))
			label := ""
			if lc.Label != nil {
				label = fmt.Sprint(lc.Label)
			}
			witness := func(v *goivy.LogicVariable) goivy.Expr {
				return goivy.VarToSkolem("@", v)
			}
			finalCond := goivy.DualClauses(conj, witness, s.CompiledModule.Instantiator)
			for fi, f := range finalCond.Fmlas {
				if cf, cerr := goivy.ConcretizeSorts(f, nil); cerr == nil {
					finalCond.Fmlas[fi] = cf
				}
			}
			var cexTrace *goivy.TraceBase
			var z3err error
			func() {
				defer func() {
					if r := recover(); r != nil {
						z3err = fmt.Errorf("Z3 error: %v", r)
					}
				}()
				cexTrace = goivy.CheckFinalCond(ag, postState, finalCond, nil, true)
			}()
			if z3err != nil {
				return &WebUICheckResult{Z3Contacted: true, Result: "error", Message: z3err.Error()}
			}
			if cexTrace != nil {
				s.AG = cexTrace.AnalysisGraph
				s.AGUI.AG = cexTrace.AnalysisGraph
				s.syncARGToGraph()
				return &WebUICheckResult{
					Z3Contacted:      true,
					Result:           "fail",
					Message:          "Conjecture does not hold after abstraction:",
					FailedConjecture: displayFormula,
					FailedLabel:      label,
				}
			}
		}
		return &WebUICheckResult{
			Z3Contacted: true,
			Result:      "pass",
			Message:     "All conjectures hold after abstract check via Z3 alpha abstraction.",
		}

	default:
		return &WebUICheckResult{Result: "error", Message: "Unknown mode: " + mode}
	}
}

func hasBoundedChecks(mod *goivy.Module) bool {
	if len(mod.LabeledConjs) > 0 || len(mod.Initializers) > 0 || mod.Actions.Get("initialize") != nil {
		return true
	}
	for name := range mod.PublicActions.All() {
		// The browser compiler exports an environment choice even in an empty program.
		env, ok := mod.Actions.Get(name).(*goivy.LogicEnvAction)
		if !ok || len(env.Branches) > 0 {
			return true
		}
	}
	return false
}

// syncAbstractValue propagates the ConceptInteractiveSession's abstract value
// (computed by Z3 via WebUIAlpha) to the SimpleSess so the concept graph renderer
// can display cardinality classes (exactly_one, at_least_one, etc.) and edge info.
func (s *Session) syncAbstractValue() {
	if s.ConceptSess == nil || s.SimpleSess == nil {
		return
	}
	av := s.ConceptSess.abstractValueMap()
	s.SimpleSess.AbstractValue = make(map[string]bool, len(av))
	for k, v := range av {
		s.SimpleSess.AbstractValue[k] = v
	}
}

// Toggles stores edge/label visibility checkbox state.
type Toggles struct {
	Edges  map[string]map[string]bool `json:"edges"`  // edge_name → {display_class → checked}
	Labels map[string]map[string]bool `json:"labels"` // label_name → {display_class → checked}
}

// GetToggles returns the current toggle state.
func (s *Session) GetToggles() *Toggles {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.toggles = s.ensureConceptChecksLocked().Snapshot()
	return s.toggles
}

// SetToggle updates a single toggle value.
func (s *Session) SetToggle(edge, displayClass string, value bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	checks := s.ensureConceptChecksLocked()
	checks.SetCheckboxClass(edge, displayClass, value)
	s.toggles = checks.Snapshot()
}

// runUPDR runs the tactics-based UPDR algorithm on the session's compiled
// module for whole-model PDR checks. Interactive Concept Graph "PDR step"
// is handled by pdrStepConceptGraphLocked instead.
func (s *Session) runUPDR() (bool, error) {
	mod := s.CompiledModule
	if mod == nil {
		return false, fmt.Errorf("runUPDR: no compiled module")
	}

	if s.AG == nil {
		s.AG = goivy.NewAnalysisGraph(mod)
	}
	if len(s.AG.States) == 0 {
		s.AG.AddInitialState(mod.InitCond, nil)
	}
	if len(s.AG.States) == 0 {
		return false, fmt.Errorf("runUPDR: could not establish initial state")
	}

	tc := goivy.NewTacticsContext(s.AG, mod)

	// Build bad states from negated conjectures
	var conjFmlas []goivy.Expr
	for _, lc := range mod.LabeledConjs {
		if lc.Formula != nil {
			conjFmlas = append(conjFmlas, lc.Formula.(goivy.Expr))
		}
	}
	if len(conjFmlas) == 0 {
		return true, nil // no conjectures = trivially safe
	}
	safetyProp := goivy.NewClauses(conjFmlas, nil, nil)
	badClauses := goivy.NegateClauses(safetyProp)
	badFormula := badClauses.ToFormula()

	goal := &goivy.ProofGoal{
		Formula: badFormula,
		Node:    s.AG.States[0],
	}

	u := &goivy.UPDR{TC: tc, MaxFrames: 100, MaxGoalSteps: 1000}
	return u.Apply(goal)
}

// emit sends an event on the SSE channel (non-blocking drop if full).
func (s *Session) emit(e Event) {
	if s.EventSink != nil {
		func() {
			defer func() {
				_ = recover()
			}()
			s.EventSink(e)
		}()
	}
	select {
	case s.Events <- e:
	default:
		// drop if buffer full
	}
}
