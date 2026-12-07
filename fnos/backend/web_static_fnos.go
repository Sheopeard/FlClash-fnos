package core

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

const immutableCacheControlFnOS = "private, max-age=31536000, immutable"
const dynamicStaticCacheControlFnOS = "private, no-cache"

var staticContentTypesFnOS = map[string]string{
	".html":  "text/html; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".wasm":  "application/wasm",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".ico":   "image/x-icon",
	".woff2": "font/woff2",
	".woff":  "font/woff",
	".ttf":   "font/ttf",
	".frag":  "text/plain; charset=utf-8",
	".txt":   "text/plain; charset=utf-8",
	".md":    "text/markdown; charset=utf-8",
}

func newStaticHandlerFnOS(staticFS fs.FS) http.Handler {
	buildID := ""
	if staticFS != nil {
		if raw, err := fs.ReadFile(staticFS, ".build-id"); err == nil {
			buildID = strings.TrimSpace(string(raw))
		}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if staticFS == nil {
			http.Error(w, "FlClash-web static assets not found", http.StatusNotFound)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "." {
			cleanPath = "index.html"
		}

		isVersioned := false
		isImmutable := false
		if cleanPath == "_v" || strings.HasPrefix(cleanPath, "_v/") {
			trimmed := strings.TrimPrefix(cleanPath, "_v/")
			slash := strings.IndexByte(trimmed, '/')
			if slash <= 0 || slash >= len(trimmed)-1 {
				w.Header().Set("Cache-Control", "no-store")
				http.NotFound(w, r)
				return
			}
			version := trimmed[:slash]
			rest := trimmed[slash+1:]
			isVersioned = true
			cleanPath = rest
			if buildID != "" && version == buildID {
				isImmutable = true
			}
		}

		if isForbiddenStaticPathFnOS(cleanPath) {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}

		info, err := statRegularFileFnOS(staticFS, cleanPath)
		if err != nil {
			if !isVersioned && path.Ext(cleanPath) == "" {
				cleanPath = "index.html"
				isImmutable = false
				info, err = statRegularFileFnOS(staticFS, cleanPath)
			}
			if err != nil {
				w.Header().Set("Cache-Control", "no-store")
				http.NotFound(w, r)
				return
			}
		}

		if strings.EqualFold(cleanPath, "index.html") {
			isImmutable = false
		}

		servePath := cleanPath
		encoding := ""
		hasPrecompressed := false

		_, hasBrErr := statRegularFileFnOS(staticFS, cleanPath+".br")
		_, hasGzErr := statRegularFileFnOS(staticFS, cleanPath+".gz")
		hasBr := hasBrErr == nil
		hasGz := hasGzErr == nil
		if hasBr || hasGz {
			hasPrecompressed = true
			ae := r.Header.Get("Accept-Encoding")
			if hasBr && acceptsEncodingFnOS(ae, "br") {
				servePath = cleanPath + ".br"
				encoding = "br"
				info, _ = statRegularFileFnOS(staticFS, servePath)
			} else if hasGz && acceptsEncodingFnOS(ae, "gzip") {
				servePath = cleanPath + ".gz"
				encoding = "gzip"
				info, _ = statRegularFileFnOS(staticFS, servePath)
			}
		}

		file, err := staticFS.Open(servePath)
		if err != nil {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		defer file.Close()

		var seeker io.ReadSeeker
		if rs, ok := file.(io.ReadSeeker); ok {
			seeker = rs
		} else {
			data, readErr := io.ReadAll(file)
			if readErr != nil {
				http.Error(w, "Failed to read asset", http.StatusInternalServerError)
				return
			}
			seeker = bytes.NewReader(data)
		}

		if ct := contentTypeForStaticFnOS(cleanPath); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		if hasPrecompressed {
			w.Header().Add("Vary", "Accept-Encoding")
		}
		if encoding != "" {
			w.Header().Set("Content-Encoding", encoding)
		}
		if isImmutable {
			w.Header().Set("Cache-Control", immutableCacheControlFnOS)
		} else {
			w.Header().Set("Cache-Control", dynamicStaticCacheControlFnOS)
		}

		etag := buildStaticETagFnOS(buildID, info, encoding)
		w.Header().Set("ETag", etag)

		modTime := info.ModTime()
		if modTime.IsZero() {
			modTime = time.Unix(0, 0)
		}
		http.ServeContent(w, r, path.Base(cleanPath), modTime, seeker)
	})
}

func isForbiddenStaticPathFnOS(cleanPath string) bool {
	if cleanPath == "" || cleanPath == ".build-id" || strings.HasSuffix(cleanPath, "/.build-id") {
		return true
	}
	lower := strings.ToLower(cleanPath)
	return strings.HasSuffix(lower, ".br") ||
		strings.HasSuffix(lower, ".gz") ||
		strings.HasSuffix(lower, ".symbols") ||
		strings.HasSuffix(lower, ".map")
}

func statRegularFileFnOS(staticFS fs.FS, name string) (fs.FileInfo, error) {
	info, err := fs.Stat(staticFS, name)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fs.ErrNotExist
	}
	return info, nil
}

func contentTypeForStaticFnOS(cleanPath string) string {
	ext := strings.ToLower(path.Ext(cleanPath))
	if ct, ok := staticContentTypesFnOS[ext]; ok {
		return ct
	}
	if ext != "" {
		if ct := mime.TypeByExtension(ext); ct != "" {
			return ct
		}
	}
	return "application/octet-stream"
}

func buildStaticETagFnOS(buildID string, info fs.FileInfo, encoding string) string {
	encTag := encoding
	if encTag == "" {
		encTag = "raw"
	}
	ver := buildID
	if ver == "" {
		ver = "dev"
	}
	return fmt.Sprintf(`"%s-%x-%x-%s"`, ver, info.ModTime().UnixNano(), info.Size(), encTag)
}

func acceptsEncodingFnOS(headerValue, target string) bool {
	if headerValue == "" {
		return false
	}
	for _, part := range strings.Split(headerValue, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		segments := strings.Split(part, ";")
		coding := strings.ToLower(strings.TrimSpace(segments[0]))
		if coding != target {
			continue
		}
		q := 1.0
		for _, param := range segments[1:] {
			param = strings.TrimSpace(param)
			if strings.HasPrefix(strings.ToLower(param), "q=") {
				if parsed, err := strconv.ParseFloat(strings.TrimSpace(param[2:]), 64); err == nil {
					q = parsed
				}
			}
		}
		return q > 0
	}
	return false
}
