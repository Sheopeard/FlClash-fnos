package main

import (
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strconv"
	"strings"
)

const gatewayPrefix = "/app/flclash-web"

func newGatewayHandler(upstream *url.URL, transport http.RoundTripper) http.Handler {
	proxy := &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(upstream)
			r.Out.Host = r.In.Host
			for _, name := range []string{
				"Authorization", "Cookie", "X-Trim-Userid", "X-Trim-Isadmin", "X-Trim-Username",
			} {
				r.Out.Header.Del(name)
			}
		},
		ModifyResponse: func(r *http.Response) error {
			for name := range r.Header {
				if strings.HasPrefix(strings.ToLower(name), "access-control-") {
					r.Header.Del(name)
				}
			}
			r.Header.Del("Set-Cookie")
			if location := r.Header.Get("Location"); strings.HasPrefix(location, "/") && !strings.HasPrefix(location, "//") {
				r.Header.Set("Location", gatewayPrefix+location)
			}
			r.Header.Set("Cache-Control", gatewayCacheControl(r.Request, r.StatusCode, r.Header.Get("Cache-Control")))
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "FlClash 服务暂不可用。", http.StatusBadGateway)
		},
	}
	forward := http.StripPrefix(gatewayPrefix, proxy)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'; base-uri 'self'; object-src 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if !adminRequest(r) {
			http.Error(w, "此应用仅限飞牛管理员访问。", http.StatusForbidden)
			return
		}

		requestPath := r.URL.Path
		if requestPath != gatewayPrefix && !strings.HasPrefix(requestPath, gatewayPrefix+"/") {
			http.NotFound(w, r)
			return
		}
		if path.Clean(requestPath) != strings.TrimSuffix(requestPath, "/") || strings.Contains(requestPath, `\`) {
			http.Error(w, "请求路径无效。", http.StatusBadRequest)
			return
		}
		if !sameOrigin(r) {
			http.Error(w, "请从飞牛桌面打开 FlClash。", http.StatusForbidden)
			return
		}
		if requestPath == gatewayPrefix {
			http.Redirect(w, r, gatewayPrefix+"/", http.StatusTemporaryRedirect)
			return
		}
		w.Header().Del("Cache-Control")
		forward.ServeHTTP(w, r)
	})
}

func gatewayCacheControl(r *http.Request, statusCode int, upstreamCC string) string {
	if r == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return "no-store"
	}
	if statusCode != http.StatusOK && statusCode != http.StatusNotModified {
		return "no-store"
	}
	reqPath := r.URL.Path
	if reqPath == "/api" || strings.HasPrefix(reqPath, "/api/") || reqPath == "/ws" || strings.HasPrefix(reqPath, "/ws/") {
		return "no-store"
	}
	if strings.HasPrefix(reqPath, "/_v/") && strings.Contains(upstreamCC, "immutable") {
		return "private, max-age=31536000, immutable"
	}
	return "private, no-cache"
}

func adminRequest(r *http.Request) bool {
	users := r.Header.Values("X-Trim-Userid")
	admins := r.Header.Values("X-Trim-Isadmin")
	if len(users) != 1 || len(admins) != 1 || admins[0] != "true" {
		return false
	}
	_, err := strconv.ParseUint(users[0], 10, 32)
	return err == nil
}

func sameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "cross-site", "same-site":
		return false
	}
	origins := r.Header.Values("Origin")
	if len(origins) == 0 {
		return (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.Header.Get("Upgrade") == ""
	}
	if len(origins) != 1 {
		return false
	}
	origin, err := url.Parse(origins[0])
	if err != nil || (origin.Scheme != "http" && origin.Scheme != "https") || origin.User != nil ||
		origin.Path != "" || origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" {
		return false
	}
	// Forwarded host and scheme values from the incoming request are not used.
	authority, err := url.Parse(origin.Scheme + "://" + r.Host)
	if err != nil || origin.Hostname() == "" || !strings.EqualFold(origin.Hostname(), authority.Hostname()) {
		return false
	}
	if originPort(origin) == originPort(authority) {
		return true
	}
	// fnOS can omit its management port from Host when forwarding through the gateway.
	return authority.Port() == "" &&
		((origin.Scheme == "http" && origin.Port() == "5666") || (origin.Scheme == "https" && origin.Port() == "5667"))
}

func originPort(origin *url.URL) string {
	if port := origin.Port(); port != "" {
		return port
	}
	if origin.Scheme == "https" {
		return "443"
	}
	return "80"
}

func loopbackURL(raw string) (*url.URL, bool) {
	upstream, err := url.Parse(raw)
	if err != nil || upstream.Scheme != "http" || upstream.User != nil || upstream.RawQuery != "" ||
		upstream.ForceQuery || upstream.Fragment != "" || (upstream.Path != "" && upstream.Path != "/") {
		return nil, false
	}
	ip := net.ParseIP(upstream.Hostname())
	port, err := strconv.ParseUint(upstream.Port(), 10, 16)
	return upstream, ip.IsLoopback() && err == nil && port != 0
}
