package core

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRewriteVirtualPathsInArgumentsFnOS(t *testing.T) {
	origDataDir := webDataDir
	t.Cleanup(func() {
		webDataDir = origDataDir
	})
	webDataDir = "/vol1/@appdata/flclash-web/data"

	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "tmp file path does not double expand data dir",
			in:   `{"path":"/tmp/temp1796300432155000fxlwgbsw"}`,
			want: `{"path":"/vol1/@appdata/flclash-web/data/.tmp/temp1796300432155000fxlwgbsw"}`,
		},
		{
			name: "exact tmp dir",
			in:   `{"path":"/tmp"}`,
			want: `{"path":"/vol1/@appdata/flclash-web/data/.tmp"}`,
		},
		{
			name: "exact data dir",
			in:   `{"home-dir":"/data","version":0}`,
			want: `{"home-dir":"/vol1/@appdata/flclash-web/data","version":0}`,
		},
		{
			name: "data profile path",
			in:   `{"path":"/data/profiles/1.yaml"}`,
			want: `{"path":"/vol1/@appdata/flclash-web/data/profiles/1.yaml"}`,
		},
		{
			name: "urls with /data/ or /tmp/ remain unchanged",
			in:   `{"tmpUrl":"https://example.com/tmp/a.yaml","url":"https://example.com/data/sub.yaml"}`,
			want: `{"tmpUrl":"https://example.com/tmp/a.yaml","url":"https://example.com/data/sub.yaml"}`,
		},
		{
			name: "already expanded path remains unchanged",
			in:   `{"path":"/vol1/@appdata/flclash-web/data/.tmp/already.yaml"}`,
			want: `{"path":"/vol1/@appdata/flclash-web/data/.tmp/already.yaml"}`,
		},
		{
			name: "large integer preserved without scientific notation",
			in:   `{"profile-id":1796300432155000}`,
			want: `{"profile-id":1796300432155000}`,
		},
		{
			name: "embedded yaml overlay rewrites data path but not url",
			in:   `{"base":{"overlay":"rule-providers:\n  ads:\n    path: /data/providers/ads.yaml\n    url: https://cdn.example.com/data/ads.yaml\n","path":"/data/profiles/1.yaml"}}`,
			want: `{"base":{"overlay":"rule-providers:\n  ads:\n    path: /vol1/@appdata/flclash-web/data/providers/ads.yaml\n    url: https://cdn.example.com/data/ads.yaml\n","path":"/vol1/@appdata/flclash-web/data/profiles/1.yaml"}}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := string(rewriteVirtualPathsInArgumentsFnOS(json.RawMessage(tc.in)))
			if got != tc.want {
				t.Fatalf("rewriteVirtualPathsInArgumentsFnOS(%s)\n got: %s\nwant: %s", tc.in, got, tc.want)
			}
			if strings.Contains(got, "/vol1/@appdata/flclash-web/vol1/") {
				t.Fatalf("detected double expansion in %s", got)
			}
		})
	}

	t.Run("round trip with rewriteRealPathsInResponse", func(t *testing.T) {
		tmpResp := `{"error":"open /vol1/@appdata/flclash-web/data/.tmp/foo: no such file or directory"}`
		gotTmp := string(rewriteRealPathsInResponse([]byte(tmpResp)))
		wantTmp := `{"error":"open /tmp/foo: no such file or directory"}`
		if gotTmp != wantTmp {
			t.Fatalf("tmp round trip got %s, want %s", gotTmp, wantTmp)
		}

		dataResp := `{"path":"/vol1/@appdata/flclash-web/data/profiles/1.yaml"}`
		gotData := string(rewriteRealPathsInResponse([]byte(dataResp)))
		wantData := `{"path":"/data/profiles/1.yaml"}`
		if gotData != wantData {
			t.Fatalf("data round trip got %s, want %s", gotData, wantData)
		}
	})
}

func TestRewriteConfigYAMLDataDirFnOS(t *testing.T) {
	origDataDir := webDataDir
	t.Cleanup(func() {
		webDataDir = origDataDir
	})
	webDataDir = "/vol1/@appdata/flclash-web/data"

	input := strings.Join([]string{
		"rule-providers:",
		"  a:",
		"    path: /data/providers/a.yaml",
		"    url: https://example.com/data/a.yaml",
		"  b:",
		"    path: \"/data/providers/b.yaml\"",
		"  c:",
		"    path: /vol1/@appdata/flclash-web/data/providers/c.yaml",
	}, "\n")

	want := strings.Join([]string{
		"rule-providers:",
		"  a:",
		"    path: /vol1/@appdata/flclash-web/data/providers/a.yaml",
		"    url: https://example.com/data/a.yaml",
		"  b:",
		"    path: \"/vol1/@appdata/flclash-web/data/providers/b.yaml\"",
		"  c:",
		"    path: /vol1/@appdata/flclash-web/data/providers/c.yaml",
	}, "\n")

	got := string(rewriteConfigYAMLDataDirFnOS([]byte(input)))
	if got != want {
		t.Fatalf("rewriteConfigYAMLDataDirFnOS() mismatch:\n got:\n%s\nwant:\n%s", got, want)
	}
}
