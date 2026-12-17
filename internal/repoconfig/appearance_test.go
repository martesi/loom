package repoconfig

import "testing"

func TestAppearancePersistsPreviewCacheBudget(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)
	t.Setenv("HOME", dir)
	if got, err := LoadAppearance(); err != nil || got.PreviewCacheBytes != 0 {
		t.Fatalf("empty config: %+v, %v", got, err)
	}
	want := Appearance{Theme: "dark", PreviewCacheBytes: 1_250_000_000}
	if err := want.Save(); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadAppearance(); err != nil || got != want {
		t.Fatalf("reopened app settings: %+v, %v", got, err)
	}
}
