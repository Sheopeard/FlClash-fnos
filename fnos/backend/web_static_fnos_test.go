package core

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"
)

func testStaticFixtureFS() fstest.MapFS {
	mod := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	return fstest.MapFS{
		".build-id":          {Data: []byte("abc123def456\n"), ModTime: mod},
		"index.html":         {Data: []byte("<html>ok</html>"), ModTime: mod},
		"index.html.br":      {Data: []byte("br-html"), ModTime: mod},
		"index.html.gz":      {Data: []byte("gz-html"), ModTime: mod},
		"sqlite3.wasm":       {Data: []byte("raw-sqlite"), ModTime: mod},
		"sqlite3.wasm.br":    {Data: []byte("br-sqlite"), ModTime: mod},
		"sqlite3.wasm.gz":    {Data: []byte("gz-sqlite"), ModTime: mod},
		"main.dart.wasm":     {Data: []byte("raw-wasm"), ModTime: mod},
		"main.dart.wasm.br":  {Data: []byte("br-wasm"), ModTime: mod},
		"main.dart.wasm.gz":  {Data: []byte("gz-wasm"), ModTime: mod},
		"assets/icon.png":    {Data: []byte("png-bytes"), ModTime: mod},
	}
}

func TestStaticHandlerPrecompressionAndImmutableVersionFnOS(t *testing.T) {
	handler := newStaticHandlerFnOS(testStaticFixtureFS())

	t.Run("versioned wasm prefers br with application/wasm and immutable", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/_v/abc123def456/main.dart.wasm", nil)
		req.Header.Set("Accept-Encoding", "gzip, deflate, br, zstd")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "br" {
			t.Fatalf("Content-Encoding = %q, want br", got)
		}
		if got := rec.Header().Get("Content-Type"); got != "application/wasm" {
			t.Fatalf("Content-Type = %q, want application/wasm", got)
		}
		if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
			t.Fatalf("Vary = %q, want Accept-Encoding", got)
		}
		if got := rec.Header().Get("Cache-Control"); got != immutableCacheControlFnOS {
			t.Fatalf("Cache-Control = %q, want %q", got, immutableCacheControlFnOS)
		}
		if rec.Body.String() != "br-wasm" {
			t.Fatalf("body = %q, want br-wasm", rec.Body.String())
		}

		// Conditional 304 on matching ETag
		etag := rec.Header().Get("ETag")
		if etag == "" {
			t.Fatal("expected non-empty ETag")
		}
		req304 := httptest.NewRequest(http.MethodGet, "/_v/abc123def456/main.dart.wasm", nil)
		req304.Header.Set("Accept-Encoding", "gzip, deflate, br")
		req304.Header.Set("If-None-Match", etag)
		rec304 := httptest.NewRecorder()
		handler.ServeHTTP(rec304, req304)
		if rec304.Code != http.StatusNotModified {
			t.Fatalf("304 status = %d, want 304", rec304.Code)
		}
	})

	t.Run("gzip fallback and q=0 rejection", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/_v/abc123def456/main.dart.wasm", nil)
		req.Header.Set("Accept-Encoding", "br;q=0, gzip")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" || rec.Body.String() != "gz-wasm" {
			t.Fatalf("unexpected gzip fallback: code=%d enc=%q body=%q", rec.Code, rec.Header().Get("Content-Encoding"), rec.Body.String())
		}
		if rec.Header().Get("Content-Type") != "application/wasm" {
			t.Fatalf("Content-Type = %q, want application/wasm", rec.Header().Get("Content-Type"))
		}
	})

	t.Run("raw fallback when no Accept-Encoding", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/_v/abc123def456/main.dart.wasm", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != "raw-wasm" {
			t.Fatalf("unexpected raw fallback: code=%d enc=%q body=%q", rec.Code, rec.Header().Get("Content-Encoding"), rec.Body.String())
		}
		if rec.Header().Get("Vary") != "Accept-Encoding" {
			t.Fatalf("Vary = %q, want Accept-Encoding", rec.Header().Get("Vary"))
		}
	})

	t.Run("mismatched version does not get immutable", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/_v/staleversion1/main.dart.wasm", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != dynamicStaticCacheControlFnOS {
			t.Fatalf("Cache-Control = %q, want %q", got, dynamicStaticCacheControlFnOS)
		}
	})

	t.Run("blocks internal files and returns 404 for missing extensions", func(t *testing.T) {
		for _, target := range []string{"/.build-id", "/main.dart.wasm.br", "/main.dart.wasm.gz", "/flutter.js.map", "/canvaskit/skwasm.js.symbols", "/missing.wasm", "/_v/abc123def456/missing"} {
			req := httptest.NewRequest(http.MethodGet, target, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s status = %d, want 404", target, rec.Code)
			}
		}
	})

	t.Run("SPA route without extension falls back to index.html with no-cache", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/dashboard/proxies", nil)
		req.Header.Set("Accept-Encoding", "br")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if rec.Header().Get("Cache-Control") != dynamicStaticCacheControlFnOS {
			t.Fatalf("Cache-Control = %q, want %q", rec.Header().Get("Cache-Control"), dynamicStaticCacheControlFnOS)
		}
		if rec.Header().Get("Content-Encoding") != "br" || rec.Body.String() != "br-html" {
			t.Fatalf("unexpected SPA fallback encoding/body: enc=%q body=%q", rec.Header().Get("Content-Encoding"), rec.Body.String())
		}
	})
}
