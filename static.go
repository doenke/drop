package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/doenke/drop/internal/config"
)

// asset ist eine eingebettete Datei mitsamt vorberechnetem ETag. Die Dateien
// sind klein und ändern sich zur Laufzeit nie, deshalb liegen sie komplett im
// Speicher und werden per Revalidierung ausgeliefert.
type asset struct {
	body        []byte
	etag        string
	contentType string
}

var assets = map[string]asset{}

func init() {
	err := fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(webFS, p)
		if err != nil {
			return err
		}
		ct := mime.TypeByExtension(path.Ext(p))
		if ct == "" {
			ct = "application/octet-stream"
		}
		assets[strings.TrimPrefix(p, "web/")] = newAsset(body, ct)
		return nil
	})
	if err != nil {
		panic("eingebettete Assets nicht lesbar: " + err.Error())
	}
}

func newAsset(body []byte, contentType string) asset {
	sum := sha256.Sum256(body)
	return asset{
		body:        body,
		etag:        `"` + hex.EncodeToString(sum[:8]) + `"`,
		contentType: contentType,
	}
}

// brandingData sind die Werte, die index.html als Go-Template einsetzt.
type brandingData struct {
	Title         string
	HeaderLogoURL string
	Version       string
}

// applyBranding rendert index.html und manifest.json mit dem konfigurierten
// Titel und optionalen Kopfzeilen-Logo und stempelt die App-Version in
// index.html und sw.js. Muss einmal nach dem Laden der
// Konfiguration laufen, bevor der Server Verbindungen annimmt — danach liest
// niemand mehr aus assets, während hier geschrieben wird.
//
// Die Quelle kommt bei jedem Aufruf frisch aus dem unveränderlichen webFS,
// nie aus der assets-Map: die enthält nach dem ersten Lauf schon das fertig
// gerenderte HTML ohne Platzhalter, ein zweiter Durchlauf daraus hätte also
// nichts mehr zum Ersetzen.
func applyBranding(cfg *config.Config) error {
	idxSource, err := fs.ReadFile(webFS, "web/index.html")
	if err != nil {
		return fmt.Errorf("index.html lesen: %w", err)
	}
	tmpl, err := template.New("index.html").Parse(string(idxSource))
	if err != nil {
		return fmt.Errorf("index.html als Template lesen: %w", err)
	}
	var buf bytes.Buffer
	data := brandingData{Title: cfg.Title, HeaderLogoURL: cfg.HeaderLogoURL, Version: version}
	if err := tmpl.Execute(&buf, data); err != nil {
		return fmt.Errorf("index.html rendern: %w", err)
	}
	assets["index.html"] = newAsset(buf.Bytes(), assets["index.html"].contentType)

	manSource, err := fs.ReadFile(webFS, "web/manifest.json")
	if err != nil {
		return fmt.Errorf("manifest.json lesen: %w", err)
	}
	// Eine generische Map statt eines festen Structs: so wandern alle übrigen
	// Felder (etwa share_target) unverändert durch, auch künftige.
	var manifest map[string]json.RawMessage
	if err := json.Unmarshal(manSource, &manifest); err != nil {
		return fmt.Errorf("manifest.json lesen: %w", err)
	}
	title, err := json.Marshal(cfg.Title)
	if err != nil {
		return fmt.Errorf("Titel kodieren: %w", err)
	}
	manifest["name"] = title
	manifest["short_name"] = title
	out, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("manifest.json rendern: %w", err)
	}
	assets["manifest.json"] = newAsset(out, assets["manifest.json"].contentType)

	// Der Cache-Name des Service Workers folgt der App-Version. Weil jeder
	// CI-Lauf eine neue Version hat, ändert sich sw.js bei jedem Deploy, der
	// Browser installiert den neuen Worker und lädt die Shell frisch.
	swSource, err := fs.ReadFile(webFS, "web/sw.js")
	if err != nil {
		return fmt.Errorf("sw.js lesen: %w", err)
	}
	sw := bytes.ReplaceAll(swSource, []byte("__VERSION__"), []byte(cacheTag()))
	assets["sw.js"] = newAsset(sw, assets["sw.js"].contentType)
	return nil
}

// cacheTag ist der Teil des Service-Worker-Cache-Namens, der sich bei jedem
// Deploy ändern muss. Builds ohne CI heißen alle "dev"; dort hängt ein Hash
// über die eingebetteten Web-Dateien dran, damit auch ein lokaler Build mit
// geändertem Frontend einen neuen Worker bekommt.
func cacheTag() string {
	if version != "dev" {
		return version
	}
	h := sha256.New()
	_ = fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(webFS, p)
		if err != nil {
			return err
		}
		h.Write([]byte(p))
		h.Write(body)
		return nil
	})
	return "dev-" + hex.EncodeToString(h.Sum(nil))[:8]
}

// mountStatic registriert die App-Shell und alle statischen Dateien. Die Shell
// hängt an "/" und an "/r/{token}", damit ein gescannter QR-Link direkt im
// Raum landet, ohne dass es dafür eine zweite HTML-Datei braucht.
func mountStatic(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", serveShell)
	mux.HandleFunc("GET /r/{token}", serveShell)
	// Ziel des Teilen-Menüs auf Android. Normalerweise fängt der Service
	// Worker den POST ab und hält die Inhalte im Browser; kommt er doch hier
	// an (Service Worker noch nicht aktiv), öffnet wenigstens die App statt
	// einer Fehlerseite. Der Body wird bewusst nicht gelesen.
	mux.HandleFunc("POST /share", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	mux.HandleFunc("GET /static/{file...}", func(w http.ResponseWriter, r *http.Request) {
		serveAsset(w, r, r.PathValue("file"))
	})
	mux.HandleFunc("GET /icons/{file...}", func(w http.ResponseWriter, r *http.Request) {
		serveAsset(w, r, "icons/"+r.PathValue("file"))
	})
	mux.HandleFunc("GET /manifest.json", func(w http.ResponseWriter, r *http.Request) {
		serveAsset(w, r, "manifest.json")
	})
	// Der Service Worker muss vom Scope "/" aus ausgeliefert werden, sonst
	// darf er die ganze App nicht kontrollieren.
	mux.HandleFunc("GET /sw.js", func(w http.ResponseWriter, r *http.Request) {
		serveAsset(w, r, "sw.js")
	})
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		serveAsset(w, r, "icons/favicon.ico")
	})
}

func serveShell(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	serveAsset(w, r, "index.html")
}

func serveAsset(w http.ResponseWriter, r *http.Request, name string) {
	a, ok := assets[path.Clean(name)]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", a.contentType)
	w.Header().Set("ETag", a.etag)
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(a.body))
}
