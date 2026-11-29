package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func testWebFS() fstest.MapFS {
	return fstest.MapFS{
		"index.html":                              {Data: []byte("<!doctype html><html><body>GTT</body></html>")},
		".gitkeep":                                {Data: []byte("")},
		"assets/alphatab/alphaTab.worklet.mjs":    {Data: []byte("export {};")},
		"assets/alphatab/soundfont/sonivox.sf2":   {Data: []byte("RIFFsfbk")},
		"assets/alphatab/font/Bravura.woff2":      {Data: []byte("wOF2")},
		"assets/i18n/en.json":                     {Data: []byte(`{"app":{"name":"Guitar Tab Trainer"}}`)},
	}
}

func TestHealthEndpoint(t *testing.T) {
	h := newHandler(testWebFS(), "0.1.0")
	req := httptest.NewRequest(http.MethodGet, healthPath, nil)
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("expected application/json, got %q", ct)
	}
	var payload healthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if payload.App != appID || payload.Version != "0.1.0" {
		t.Fatalf("unexpected payload: %+v", payload)
	}
}

func TestMimeTypesAndSecurityHeaders(t *testing.T) {
	h := newHandler(testWebFS(), "0.1.0")
	cases := []struct {
		path        string
		wantPrefix  string
		wantNoCache bool
	}{
		{"/", "text/html", true},
		{"/assets/alphatab/alphaTab.worklet.mjs", "text/javascript", false},
		{"/assets/alphatab/soundfont/sonivox.sf2", "application/octet-stream", false},
		{"/assets/alphatab/font/Bravura.woff2", "font/woff2", false},
		{"/assets/i18n/en.json", "application/json", false},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("%s: expected 200, got %d", tc.path, rec.Code)
			continue
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: expected nosniff header, got %q", tc.path, got)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, tc.wantPrefix) {
			t.Errorf("%s: expected Content-Type prefix %q, got %q", tc.path, tc.wantPrefix, ct)
		}
		cc := rec.Header().Get("Cache-Control")
		if tc.wantNoCache && cc != "no-cache" {
			t.Errorf("%s: expected Cache-Control no-cache, got %q", tc.path, cc)
		}
	}
}

func TestSpaFallbackAndNotFound(t *testing.T) {
	h := newHandler(testWebFS(), "0.1.0")

	// Extensionless route falls back to index.html.
	req := httptest.NewRequest(http.MethodGet, "/practice/session", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "GTT") {
		t.Fatalf("expected SPA fallback to index.html, got %d %q", rec.Code, rec.Body.String())
	}

	// Missing asset with extension returns 404.
	req = httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing asset, got %d", rec.Code)
	}

	// .gitkeep is never served.
	req = httptest.NewRequest(http.MethodGet, "/.gitkeep", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for .gitkeep, got %d", rec.Code)
	}

	// Path traversal cannot escape webFS.
	req = httptest.NewRequest(http.MethodGet, "/../../etc/passwd", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "root:") {
		t.Fatalf("path traversal leaked content")
	}

	// Non-GET/HEAD methods are rejected.
	req = httptest.NewRequest(http.MethodPost, "/", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for POST, got %d", rec.Code)
	}
}
