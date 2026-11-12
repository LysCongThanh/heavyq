package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// next calls w.Next and fails the test on an unexpected error.
func next(t *testing.T, w *Reloader) *Config {
	t.Helper()
	cfg, err := w.Next()
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	return cfg
}

func rewrite(t *testing.T, p, body string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestIdentityIsTheContent(t *testing.T) {
	p := writeConfig(t, "[local]\nheavy_slots = 1\n")
	a, err := Load(p, true)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Load(writeConfig(t, "[local]\nheavy_slots = 1\n"), true)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Load(writeConfig(t, "[local]\nheavy_slots = 2\n"), true)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Load(filepath.Join(t.TempDir(), "missing.toml"), false)
	if err != nil {
		t.Fatal(err)
	}
	if a.Identity() != b.Identity() || a.Identity() == c.Identity() || d.Identity() != "defaults" || a.Identity() == "defaults" {
		t.Fatalf("identities: same=%q/%q other=%q defaults=%q", a.Identity(), b.Identity(), c.Identity(), d.Identity())
	}
}

func TestReloaderFollowsTheFile(t *testing.T) {
	p := writeConfig(t, "[local]\nheavy_slots = 1\n")
	cfg, err := Load(p, false)
	if err != nil {
		t.Fatal(err)
	}
	w := NewReloader(cfg)
	if got := next(t, w); got != nil {
		t.Fatal("an unchanged file is no new config")
	}
	rewrite(t, p, "[local]\nheavy_slots = 1\n") // same bytes, new modification time
	if got := next(t, w); got != nil {
		t.Fatal("the same content is no new config")
	}
	rewrite(t, p, "[local]\nheavy_slots = 2\n")
	got := next(t, w)
	if got == nil || got.Local.HeavySlots != 2 || got.Path != p || got.Identity() == cfg.Identity() {
		t.Fatalf("the edit must load: %+v", got)
	}
	if again := NewReloader(got); next(t, again) != nil {
		t.Fatal("a reloaded config watches the same file")
	}
	if next(t, w) != nil {
		t.Fatal("an edit is returned once")
	}
}

// A file that does not load or disappears is an error once, and the caller
// keeps its config: never a fall back to the defaults, which may admit more.
func TestReloaderKeepsTheLastGoodConfig(t *testing.T) {
	p := writeConfig(t, "[local]\nheavy_slots = 1\n")
	cfg, err := Load(p, false)
	if err != nil {
		t.Fatal(err)
	}
	w := NewReloader(cfg)
	rewrite(t, p, "[local]\nmax_load_ratio = -1\n")
	if got, err := w.Next(); got != nil || err == nil || !strings.Contains(err.Error(), "max_load_ratio") {
		t.Fatalf("an invalid file must be an error: %+v %v", got, err)
	}
	if got, err := w.Next(); got != nil || err != nil {
		t.Fatalf("the same invalid file is reported once: %+v %v", got, err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if got, err := w.Next(); got != nil || err == nil || !strings.Contains(err.Error(), "is gone") {
		t.Fatalf("a removed file must be an error, not the defaults: %+v %v", got, err)
	}
	if got, err := w.Next(); got != nil || err != nil {
		t.Fatalf("a removed file is reported once: %+v %v", got, err)
	}
	rewrite(t, p, "[local]\nheavy_slots = 3\n")
	if got := next(t, w); got == nil || got.Local.HeavySlots != 3 {
		t.Fatalf("a file that comes back loads: %+v", got)
	}
}

func TestReloaderWithoutFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	cfg, err := Load(p, false)
	if err != nil {
		t.Fatal(err)
	}
	w := NewReloader(cfg)
	if got := next(t, w); got != nil {
		t.Fatal("no file then and now: nothing changed")
	}
	rewrite(t, p, "[local]\nheavy_slots = 1\n")
	if got := next(t, w); got == nil || got.Local.HeavySlots != 1 {
		t.Fatalf("a file created while waiting loads: %+v", got)
	}
	if got := next(t, NewReloader(&Config{})); got != nil {
		t.Fatal("a config not loaded from a path has nothing to watch")
	}
}
