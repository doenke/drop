package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/doenke/drop/internal/config"
)

// withVersion setzt die Build-Version für einen Test, wie es -ldflags täte.
func withVersion(t *testing.T, v string) {
	t.Helper()
	old := version
	version = v
	t.Cleanup(func() { version = old })
}

func TestHealthzReportsVersion(t *testing.T) {
	withVersion(t, "1.4.17")
	rec := httptest.NewRecorder()
	serveHealth(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("Status = %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, erwartet no-store", cc)
	}
	var body struct{ Status, Version string }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("kein JSON: %v (%s)", err, rec.Body.String())
	}
	if body.Status != "ok" || body.Version != "1.4.17" {
		t.Errorf("Antwort = %+v", body)
	}
}

func TestVersionInFooterAndServiceWorker(t *testing.T) {
	withVersion(t, "1.4.17")
	if err := applyBranding(&config.Config{Title: "drop"}); err != nil {
		t.Fatalf("applyBranding: %v", err)
	}
	if html := string(assets["index.html"].body); !strings.Contains(html, `class="version">Version 1.4.17<`) {
		t.Error("Fußzeile zeigt die Version nicht")
	}
	sw := string(assets["sw.js"].body)
	if !strings.Contains(sw, `const VERSION = 'drop-1.4.17';`) {
		t.Error("Service Worker trägt die Version nicht im Cache-Namen")
	}
	if strings.Contains(sw, "__VERSION__") {
		t.Error("Platzhalter im Service Worker nicht ersetzt")
	}
}

// Ohne CI-Version muss sich der Cache-Name trotzdem mit dem Frontend ändern,
// sonst liefe nach einem lokalen Build altes JS mit neuem HTML zusammen.
func TestDevBuildGetsContentHashedCacheName(t *testing.T) {
	withVersion(t, "dev")
	if err := applyBranding(&config.Config{Title: "drop"}); err != nil {
		t.Fatalf("applyBranding: %v", err)
	}
	sw := string(assets["sw.js"].body)
	start := strings.Index(sw, "'drop-dev-")
	if start < 0 {
		t.Fatalf("dev-Build ohne Hash im Cache-Namen")
	}
	if tag := sw[start+len("'drop-dev-") : start+len("'drop-dev-")+8]; strings.ContainsAny(tag, "'_ ") {
		t.Errorf("Hash unvollständig: %q", tag)
	}
}
