package main

import (
	"encoding/json"
	"net/http"
)

// version ist die App-Version x.yy.zzz aus versions.json. Die CI setzt sie
// beim Bauen per -ldflags "-X main.version=…"; ein Build ohne das (lokal oder
// direkt aus dem Repo) zeigt "dev".
var version = "dev"

// serveHealth beantwortet /healthz für den Container-Healthcheck und für
// Uptime-Monitore. Ohne Datenbank gibt es nichts weiter zu prüfen: läuft der
// Prozess, ist er gesund.
func serveHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}{"ok", version})
}
