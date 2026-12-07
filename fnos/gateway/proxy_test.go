package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestGatewayForwardsApplicationPaths(t *testing.T) {
	for _, endpoint := range []string{"/api/fs/snapshot?path=%2Fdata", "/ws/core", "/flutter_bootstrap.js"} {
		t.Run(endpoint, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.RequestURI() != endpoint || r.Host != "nas.local:5667" {
					t.Errorf("unexpected upstream target %s%s", r.Host, r.URL.RequestURI())
				}
				for _, header := range []string{"Authorization", "Cookie", "X-Trim-Isadmin", "X-Trim-Userid", "X-Forwarded-Host"} {
					if r.Header.Get(header) != "" {
						t.Errorf("unexpected upstream header %s", header)
					}
				}
				if endpoint == "/ws/core" && r.Header.Get("Upgrade") != "websocket" {
					t.Error("WebSocket upgrade was removed")
				}
				w.Header().Set("Access-Control-Allow-Origin", "*")
				w.Header().Set("Set-Cookie", "test=1")
				w.WriteHeader(http.StatusNoContent)
			}))
			defer upstream.Close()
			target, err := url.Parse(upstream.URL)
			if err != nil {
				t.Fatal(err)
			}
			r := adminTestRequest(http.MethodGet, gatewayPrefix+endpoint)
			r.Header.Set("Authorization", "Bearer example")
			r.Header.Set("Cookie", "session=example")
			r.Header.Set("X-Forwarded-Host", "other.example")
			if endpoint == "/ws/core" {
				r.Header.Set("Connection", "Upgrade")
				r.Header.Set("Upgrade", "websocket")
				r.Header.Set("Origin", "https://nas.local:5667")
			}
			w := httptest.NewRecorder()
			newGatewayHandler(target, upstream.Client().Transport).ServeHTTP(w, r)
			if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != "" || w.Header().Get("Set-Cookie") != "" {
				t.Errorf("unexpected relay response %d %v", w.Code, w.Header())
			}
		})
	}
}

func TestGatewayRejectsMissingAuthorizationAndCrossOrigin(t *testing.T) {
	target := &url.URL{Scheme: "http", Host: "127.0.0.1:1"}
	handler := newGatewayHandler(target, nil)
	for _, test := range []struct {
		name, method, path string
		edit               func(*http.Request)
		status             int
	}{
		{"missing identity", "GET", "/", func(r *http.Request) { r.Header.Del("X-Trim-Userid") }, http.StatusForbidden},
		{"nonadmin", "GET", "/", func(r *http.Request) { r.Header.Set("X-Trim-Isadmin", "false") }, http.StatusForbidden},
		{"duplicate identity", "GET", "/", func(r *http.Request) { r.Header.Add("X-Trim-Isadmin", "true") }, http.StatusForbidden},
		{"missing POST origin", "POST", "/api/fs/write", func(_ *http.Request) {}, http.StatusForbidden},
		{"spoofed forwarded host", "POST", "/api/fs/write", func(r *http.Request) {
			r.Header.Set("Origin", "https://other.example")
			r.Header.Set("X-Forwarded-Host", "other.example")
		}, http.StatusForbidden},
		{"same-site other origin", "POST", "/api/fs/write", func(r *http.Request) {
			r.Header.Set("Origin", "https://nas.local:5667")
			r.Header.Set("Sec-Fetch-Site", "same-site")
		}, http.StatusForbidden},
		{"missing WebSocket origin", "GET", "/ws/core", func(r *http.Request) {
			r.Header.Set("Upgrade", "websocket")
		}, http.StatusForbidden},
		{"path escape", "GET", "/../other/", func(_ *http.Request) {}, http.StatusBadRequest},
		{"sibling app path", "GET", "-other/", func(_ *http.Request) {}, http.StatusNotFound},
		{"add trailing slash", "GET", "", func(_ *http.Request) {}, http.StatusTemporaryRedirect},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := adminTestRequest(test.method, gatewayPrefix+test.path)
			test.edit(r)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != test.status {
				t.Errorf("HTTP %d, want %d, body: %s", w.Code, test.status, w.Body.String())
			}
		})
	}
}

func TestSameOriginWithFnOSManagementPorts(t *testing.T) {
	for _, test := range []struct {
		name, host, origin, fetchSite string
		want                          bool
	}{
		{"bare HTTP host", "nas.local", "http://nas.local:5666", "", true},
		{"bare HTTPS host", "nas.local", "https://nas.local:5667", "", true},
		{"explicit management port", "nas.local:5666", "http://nas.local:5666", "same-origin", true},
		{"explicit custom port", "nas.local:8443", "https://nas.local:8443", "same-origin", true},
		{"different hostname", "nas.local", "http://other.local:5666", "", false},
		{"wrong scheme for management port", "nas.local", "https://nas.local:5666", "", false},
		{"explicit different port", "nas.local:5667", "http://nas.local:5666", "", false},
		{"bare host with arbitrary port", "nas.local", "https://nas.local:8443", "same-origin", false},
		{"bare host with cross-site fetch", "nas.local", "http://nas.local:5666", "cross-site", false},
		{"bare host with same-site fetch", "nas.local", "http://nas.local:5666", "same-site", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "http://"+test.host+gatewayPrefix+"/canvaskit/canvaskit.js", nil)
			r.Header.Set("Origin", test.origin)
			r.Header.Set("X-Forwarded-Host", "other.local:5666")
			if test.fetchSite != "" {
				r.Header.Set("Sec-Fetch-Site", test.fetchSite)
			}
			if got := sameOrigin(r); got != test.want {
				t.Fatalf("sameOrigin = %t, want %t", got, test.want)
			}
		})
	}
}

func TestGatewayCacheControlAndCompressionRelay(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/fs/snapshot":
			w.Header().Set("Cache-Control", "public, max-age=60")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		case "/_v/abc123def456/main.dart.wasm":
			w.Header().Set("Content-Type", "application/wasm")
			w.Header().Set("Content-Encoding", "br")
			w.Header().Set("Vary", "Accept-Encoding")
			w.Header().Set("ETag", `"abc123def456-br"`)
			w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("br-stream"))
		case "/index.html":
			if r.Header.Get("If-None-Match") == `"idx-1"` {
				w.Header().Set("Cache-Control", "private, no-cache")
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("ETag", `"idx-1"`)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html></html>"))
		case "/sqlite3.wasm":
			w.Header().Set("Content-Type", "application/wasm")
			w.Header().Set("Cache-Control", "public, max-age=999")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("raw-sqlite"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableCompression = true
	handler := newGatewayHandler(target, transport)

	checkCC := func(method, reqPath string, headers map[string]string, wantCode int, wantCC string) *httptest.ResponseRecorder {
		t.Helper()
		r := adminTestRequest(method, gatewayPrefix+reqPath)
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		if method == http.MethodPost {
			r.Header.Set("Origin", "https://nas.local:5667")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != wantCode {
			t.Fatalf("%s %s status = %d, want %d", method, reqPath, w.Code, wantCode)
		}
		ccs := w.Header().Values("Cache-Control")
		if len(ccs) != 1 || ccs[0] != wantCC {
			t.Fatalf("%s %s Cache-Control = %v, want [%q]", method, reqPath, ccs, wantCC)
		}
		return w
	}

	checkCC(http.MethodGet, "/api/fs/snapshot?path=%2Fdata", nil, http.StatusOK, "no-store")
	wWasm := checkCC(http.MethodGet, "/_v/abc123def456/main.dart.wasm", map[string]string{"Accept-Encoding": "br"}, http.StatusOK, "private, max-age=31536000, immutable")
	if wWasm.Header().Get("Content-Encoding") != "br" || wWasm.Header().Get("Vary") != "Accept-Encoding" || wWasm.Header().Get("ETag") != `"abc123def456-br"` || wWasm.Body.String() != "br-stream" {
		t.Fatalf("immutable wasm compression relay broken: headers=%v body=%q", wWasm.Header(), wWasm.Body.String())
	}
	checkCC(http.MethodGet, "/index.html", nil, http.StatusOK, "private, no-cache")
	checkCC(http.MethodGet, "/index.html", map[string]string{"If-None-Match": `"idx-1"`}, http.StatusNotModified, "private, no-cache")
	checkCC(http.MethodGet, "/sqlite3.wasm", nil, http.StatusOK, "private, no-cache")
	checkCC(http.MethodPost, "/api/fs/write", nil, http.StatusNotFound, "no-store")

	// Reject / 403 must keep no-store
	unauth := httptest.NewRequest(http.MethodGet, "https://nas.local:5667"+gatewayPrefix+"/", nil)
	w403 := httptest.NewRecorder()
	handler.ServeHTTP(w403, unauth)
	if w403.Code != http.StatusForbidden || w403.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("403 Cache-Control = %q, want no-store", w403.Header().Get("Cache-Control"))
	}
}

func adminTestRequest(method, path string) *http.Request {
	r := httptest.NewRequest(method, "https://nas.local:5667"+path, nil)
	r.Header.Set("X-Trim-Userid", "1000")
	r.Header.Set("X-Trim-Isadmin", "true")
	return r
}
