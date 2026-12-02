//go:build web

package webui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	goivy "github.com/glycerine/ivy/goivy"
)

func TestWebUILoadOrdLiveUsesPreloadedStandardLibrary(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Dir(filepath.Dir(filepath.Dir(thisFile)))
	specPath := filepath.Join(repoRoot, "ivy-lang-examples", "doc", "examples", "apple", "ord_live.ivy")
	content, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("read ord_live.ivy: %v", err)
	}

	cfg := goivy.NewConfig()
	be := NewGoBackend(cfg)
	if be.stdlibErr != nil {
		t.Fatalf("preload standard library: %v", be.stdlibErr)
	}
	if cfg.StandardLibrary == nil {
		t.Fatalf("standard library was not attached to web backend config")
	}

	sessionBytes, err := be.NewSession(cfg)
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	var sessionData map[string]string
	if err := json.Unmarshal(sessionBytes, &sessionData); err != nil {
		t.Fatalf("decode session response: %v", err)
	}
	sessionID := sessionData["session_id"]
	if sessionID == "" {
		t.Fatalf("session response missing session_id: %s", string(sessionBytes))
	}

	// index.iso is supplied by the standard library. The cf_live isolate in
	// this example fails the same interference check in upstream Ivy.
	loadBytes, err := be.Load(sessionID, filepath.Base(specPath), content, "index.iso")
	if err != nil {
		t.Fatalf("load ord_live.ivy: %v", err)
	}
	var loadData map[string]interface{}
	if err := json.Unmarshal(loadBytes, &loadData); err != nil {
		t.Fatalf("decode load response: %v", err)
	}
	if got := loadData["isolate"]; got != "index.iso" {
		t.Fatalf("active isolate = %v, want index.iso", got)
	}
	if _, err := be.Load(sessionID, filepath.Base(specPath), content, "cf_live"); err == nil ||
		!strings.Contains(err.Error(), "may have visible effect on rfn.abs.lastq") {
		t.Fatalf("load cf_live: got %v, want its interference error", err)
	}
}
