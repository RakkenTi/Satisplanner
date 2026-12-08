package main

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

const maxPlanBodyBytes = 10 << 20 // 10 MiB

var extraMimeTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "application/javascript; charset=utf-8",
	".mjs":   "application/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".svg":   "image/svg+xml",
	".webp":  "image/webp",
	".png":   "image/png",
	".ico":   "image/x-icon",
	".json":  "application/json; charset=utf-8",
	".woff2": "font/woff2",
}

type Server struct {
	assets  fs.FS
	store   *PlanStore
	version string
	mux     *http.ServeMux
}

func NewServer(assets fs.FS, store *PlanStore, version string) *Server {
	s := &Server{
		assets:  assets,
		store:   store,
		version: version,
		mux:     http.NewServeMux(),
	}
	s.mux.HandleFunc("/api/health", s.handleHealth)
	s.mux.HandleFunc("/api/plan", s.handlePlan)
	s.mux.HandleFunc("/", s.handleStatic)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(struct {
		App     string `json:"app"`
		Mode    string `json:"mode"`
		Version string `json:"version"`
	}{
		App:     "satisplanner",
		Mode:    "standalone",
		Version: s.version,
	})
}

func isSameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(parsed.Host, r.Host) {
			return false
		}
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		return false
	}
	return true
}

func (s *Server) handlePlan(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		data, exists, err := s.store.Load()
		if err != nil {
			http.Error(w, "failed to load saved plan", http.StatusInternalServerError)
			return
		}
		if !exists {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)

	case http.MethodPut:
		if !isSameOrigin(r) {
			http.Error(w, "cross-origin write rejected", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxPlanBodyBytes)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "request body too large or unreadable", http.StatusBadRequest)
			return
		}
		if err := s.store.Save(body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func contentTypeForPath(filePath string) string {
	ext := strings.ToLower(path.Ext(filePath))
	if ct, ok := extraMimeTypes[ext]; ok {
		return ct
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

func (s *Server) injectRuntimeHTML(raw []byte) []byte {
	payload, _ := json.Marshal(struct {
		Mode    string `json:"mode"`
		Version string `json:"version"`
	}{
		Mode:    "standalone",
		Version: s.version,
	})
	snippet := "<script>window.__SATISPLANNER_RUNTIME__=" + string(payload) + ";</script>"
	html := string(raw)
	if strings.Contains(html, "</head>") {
		return []byte(strings.Replace(html, "</head>", "    "+snippet+"\n  </head>", 1))
	}
	if strings.Contains(html, "</body>") {
		return []byte(strings.Replace(html, "</body>", "    "+snippet+"\n  </body>", 1))
	}
	return append([]byte(snippet+"\n"), raw...)
}

func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request) {
	raw, err := fs.ReadFile(s.assets, "index.html")
	if err != nil {
		http.Error(w, "embedded index.html missing; run npm run standalone:build", http.StatusInternalServerError)
		return
	}
	injected := s.injectRuntimeHTML(raw)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(injected))
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	cleaned := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if cleaned == "" || cleaned == "index.html" {
		s.serveIndex(w, r)
		return
	}

	info, err := fs.Stat(s.assets, cleaned)
	if err == nil && !info.IsDir() {
		data, readErr := fs.ReadFile(s.assets, cleaned)
		if readErr != nil {
			http.Error(w, "failed to read asset", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", contentTypeForPath(cleaned))
		if strings.HasPrefix(cleaned, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else if strings.HasSuffix(strings.ToLower(cleaned), ".html") {
			w.Header().Set("Cache-Control", "no-cache")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		http.ServeContent(w, r, path.Base(cleaned), info.ModTime(), bytes.NewReader(data))
		return
	}

	// Return 404 for missing static assets with file extensions; fall back to SPA index for routes
	if path.Ext(cleaned) != "" {
		http.NotFound(w, r)
		return
	}
	s.serveIndex(w, r)
}
