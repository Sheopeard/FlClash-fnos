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

func adminTestRequest(method, path string) *http.Request {
	r := httptest.NewRequest(method, "https://nas.local:5667"+path, nil)
	r.Header.Set("X-Trim-Userid", "1000")
	r.Header.Set("X-Trim-Isadmin", "true")
	return r
}
