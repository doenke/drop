package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Kommt ein Teilen ohne aktiven Service Worker beim Server an, soll die App
// öffnen statt einer 405-Fehlerseite — gespeichert wird dabei nichts.
func TestShareTargetFallbackRedirects(t *testing.T) {
	mux := http.NewServeMux()
	mountStatic(mux)

	req := httptest.NewRequest(http.MethodPost, "/share", strings.NewReader("text=hallo"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("Status = %d, erwartet %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/" {
		t.Errorf("Location = %q, erwartet \"/\"", loc)
	}
}
