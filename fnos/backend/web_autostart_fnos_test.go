package core

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadSavedSelectedMapFnOS(t *testing.T) {
	t.Run("missing file returns nil and allows autostart", func(t *testing.T) {
		dir := t.TempDir()
		got, allow := loadSavedSelectedMapFnOS(dir)
		if got != nil || !allow {
			t.Fatalf("got (%v, %v), want (nil, true)", got, allow)
		}
	})

	t.Run("extracts selectedMap for currentProfileId", func(t *testing.T) {
		dir := t.TempDir()
		payload := `{
  "currentProfileId": "p2",
  "profiles": [
    {"id": "p1", "selectedMap": {"节点选择": "REJECT"}},
    {"id": "p2", "selectedMap": {"节点选择": "ProxyA", "媒体服务": "ProxyB"}}
  ]
}`
		if err := os.WriteFile(filepath.Join(dir, "native_profiles.json"), []byte(payload), 0o644); err != nil {
			t.Fatal(err)
		}
		got, allow := loadSavedSelectedMapFnOS(dir)
		want := map[string]string{"节点选择": "ProxyA", "媒体服务": "ProxyB"}
		if !allow || !reflect.DeepEqual(got, want) {
			t.Fatalf("got (%v, %v), want (%v, true)", got, allow, want)
		}
	})

	t.Run("respects explicit autoStart false", func(t *testing.T) {
		dir := t.TempDir()
		payload := `{"currentProfileId":"p1","autoStart":false,"profiles":[{"id":"p1","selectedMap":{"A":"B"}}]}`
		if err := os.WriteFile(filepath.Join(dir, "native_profiles.json"), []byte(payload), 0o644); err != nil {
			t.Fatal(err)
		}
		got, allow := loadSavedSelectedMapFnOS(dir)
		if allow {
			t.Fatalf("expected allow=false")
		}
		if got["A"] != "B" {
			t.Fatalf("expected selectedMap preserved, got %v", got)
		}
	})

	t.Run("invalid json falls back gracefully", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "native_profiles.json"), []byte(`{bad json`), 0o644); err != nil {
			t.Fatal(err)
		}
		got, allow := loadSavedSelectedMapFnOS(dir)
		if got != nil || !allow {
			t.Fatalf("got (%v, %v), want (nil, true)", got, allow)
		}
	})
}
