package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func newTestAssets() fstest.MapFS {
	return fstest.MapFS{
		"index.html": &fstest.MapFile{
			Data: []byte("<!doctype html><html><head><title>Satisplanner</title></head><body><div id=\"root\"></div></body></html>"),
		},
		"favicon.svg": &fstest.MapFile{
			Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`),
		},
		"icons.webp": &fstest.MapFile{
			Data: []byte("RIFF\x00\x00\x00\x00WEBP"),
		},
		"assets/app.js": &fstest.MapFile{
			Data: []byte("console.log('ok');"),
		},
		"assets/app.css": &fstest.MapFile{
			Data: []byte("body { margin: 0; }"),
		},
	}
}

func TestStaticServingAndRuntimeInjection(t *testing.T) {
	store := NewPlanStore(t.TempDir())
	srv := NewServer(newTestAssets(), store, "0.1.0")

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("GET / Content-Type = %q, want text/html", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `window.__SATISPLANNER_RUNTIME__={"mode":"standalone","version":"0.1.0"}`) {
		t.Fatalf("GET / body missing runtime injection: %s", body)
	}

	checks := []struct {
		path     string
		wantMime string
	}{
		{"/icons.webp", "image/webp"},
		{"/favicon.svg", "image/svg+xml"},
		{"/assets/app.js", "application/javascript"},
		{"/assets/app.css", "text/css"},
	}
	for _, tc := range checks {
		r := httptest.NewRequest(http.MethodGet, tc.path, nil)
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", tc.path, w.Code)
		}
		if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, tc.wantMime) {
			t.Fatalf("GET %s Content-Type = %q, want substring %q", tc.path, ct, tc.wantMime)
		}
	}

	// Missing asset with extension returns 404
	r404 := httptest.NewRequest(http.MethodGet, "/missing.webp", nil)
	w404 := httptest.NewRecorder()
	srv.ServeHTTP(w404, r404)
	if w404.Code != http.StatusNotFound {
		t.Fatalf("GET /missing.webp status = %d, want 404", w404.Code)
	}
}

func TestHealthAndPlanAPI(t *testing.T) {
	store := NewPlanStore(t.TempDir())
	srv := NewServer(newTestAssets(), store, "0.1.0")

	// Health check
	hReq := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	hRec := httptest.NewRecorder()
	srv.ServeHTTP(hRec, hReq)
	if hRec.Code != http.StatusOK {
		t.Fatalf("GET /api/health status = %d, want 200", hRec.Code)
	}
	var health map[string]string
	if err := json.Unmarshal(hRec.Body.Bytes(), &health); err != nil {
		t.Fatalf("invalid health JSON: %v", err)
	}
	if health["app"] != "satisplanner" || health["mode"] != "standalone" {
		t.Fatalf("unexpected health payload: %+v", health)
	}

	// Empty plan initially returns 204
	gReq := httptest.NewRequest(http.MethodGet, "/api/plan", nil)
	gRec := httptest.NewRecorder()
	srv.ServeHTTP(gRec, gReq)
	if gRec.Code != http.StatusNoContent {
		t.Fatalf("initial GET /api/plan status = %d, want 204", gRec.Code)
	}

	// Cross-origin PUT must be rejected with 403
	validPlan := []byte(`{"version":1,"activeOutpostId":"o1","outposts":[{"id":"o1","name":"Main","nodes":[],"edges":[]}]}`)
	xoReq := httptest.NewRequest(http.MethodPut, "/api/plan", bytes.NewReader(validPlan))
	xoReq.Host = "127.0.0.1:41731"
	xoReq.Header.Set("Origin", "https://evil.example")
	xoRec := httptest.NewRecorder()
	srv.ServeHTTP(xoRec, xoReq)
	if xoRec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin PUT /api/plan status = %d, want 403", xoRec.Code)
	}

	// Invalid JSON rejected with 400
	badReq := httptest.NewRequest(http.MethodPut, "/api/plan", strings.NewReader(`{"outposts":[]}`))
	badReq.Host = "127.0.0.1:41731"
	badRec := httptest.NewRecorder()
	srv.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid PUT /api/plan status = %d, want 400", badRec.Code)
	}

	// Valid same-origin PUT succeeds and persists
	putReq := httptest.NewRequest(http.MethodPut, "/api/plan", bytes.NewReader(validPlan))
	putReq.Host = "127.0.0.1:41731"
	putReq.Header.Set("Origin", "http://127.0.0.1:41731")
	putRec := httptest.NewRecorder()
	srv.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusNoContent {
		t.Fatalf("valid PUT /api/plan status = %d, want 204: %s", putRec.Code, putRec.Body.String())
	}

	// Reload from new server backed by same store dir
	srv2 := NewServer(newTestAssets(), NewPlanStore(store.Dir()), "0.1.0")
	g2Req := httptest.NewRequest(http.MethodGet, "/api/plan", nil)
	g2Rec := httptest.NewRecorder()
	srv2.ServeHTTP(g2Rec, g2Req)
	if g2Rec.Code != http.StatusOK {
		t.Fatalf("reloaded GET /api/plan status = %d, want 200", g2Rec.Code)
	}
	if !bytes.Equal(bytes.TrimSpace(g2Rec.Body.Bytes()), validPlan) {
		t.Fatalf("reloaded plan mismatch: got %s, want %s", g2Rec.Body.String(), string(validPlan))
	}
}
