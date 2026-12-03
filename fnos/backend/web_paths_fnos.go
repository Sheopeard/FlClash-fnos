package core

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
)

func rewriteVirtualPathsInArgumentsFnOS(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return raw
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return raw
	}

	dataDir := filepath.ToSlash(webDataDir)
	tmpDir := filepath.ToSlash(filepath.Join(webDataDir, ".tmp"))
	rewritten := rewriteVirtualPathJSONValue(value, dataDir, tmpDir)

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(rewritten); err != nil {
		return raw
	}
	return json.RawMessage(bytes.TrimRight(buf.Bytes(), "\n"))
}

func rewriteVirtualPathJSONValue(value any, dataDir, tmpDir string) any {
	switch v := value.(type) {
	case map[string]any:
		for k, item := range v {
			v[k] = rewriteVirtualPathJSONValue(item, dataDir, tmpDir)
		}
		return v
	case []any:
		for i, item := range v {
			v[i] = rewriteVirtualPathJSONValue(item, dataDir, tmpDir)
		}
		return v
	case string:
		if v == "/tmp" {
			return tmpDir
		}
		if strings.HasPrefix(v, "/tmp/") {
			return tmpDir + v[len("/tmp"):]
		}
		if dataDir != "/data" {
			if v == "/data" {
				return dataDir
			}
			if strings.HasPrefix(v, "/data/") {
				return dataDir + v[len("/data"):]
			}
		}
		return rewriteVirtualPathsInYAML(v, dataDir, tmpDir)
	default:
		return value
	}
}

func rewriteConfigYAMLDataDirFnOS(body []byte) []byte {
	if len(body) == 0 || webDataDir == "/data" {
		return body
	}
	dataDir := filepath.ToSlash(webDataDir)
	tmpDir := filepath.ToSlash(filepath.Join(webDataDir, ".tmp"))
	return []byte(rewriteVirtualPathsInYAML(string(body), dataDir, tmpDir))
}

func rewriteVirtualPathsInYAML(s, dataDir, tmpDir string) string {
	if !strings.Contains(s, "/tmp/") && (dataDir == "/data" || !strings.Contains(s, "/data/")) {
		return s
	}

	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if i == 0 || isVirtualPathBoundary(s[i-1]) {
			if strings.HasPrefix(s[i:], "/tmp/") {
				b.WriteString(tmpDir)
				b.WriteByte('/')
				i += len("/tmp/")
				continue
			}
			if dataDir != "/data" && strings.HasPrefix(s[i:], "/data/") {
				b.WriteString(dataDir)
				b.WriteByte('/')
				i += len("/data/")
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func isVirtualPathBoundary(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '"' || b == '\''
}
