package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LysCongThanh/heavyq/internal/config"
)

// writeAt writes content and stamps a distinct mtime, so the test never
// depends on the clock granularity of the file system.
func writeAt(t *testing.T, path, content string, sec int) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1_700_000_000+int64(sec), 0)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestConfigWatchSeesEachStateOfTheFileOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	writeAt(t, path, "[local]\nheavy_slots = 1\n", 1)
	cfg, err := config.Load(path, true)
	if err != nil {
		t.Fatal(err)
	}
	w := newConfigWatch(cfg)
	if next, err := w.poll(); next != nil || err != nil {
		t.Fatalf("an untouched file is no news: %v %v", next, err)
	}

	writeAt(t, path, "[local]\nheavy_slots = 3\n", 2)
	next, err := w.poll()
	if err != nil || next == nil || next.Local.HeavySlots != 3 {
		t.Fatalf("the edit must load: %+v %v", next, err)
	}
	if next, err := w.poll(); next != nil || err != nil {
		t.Fatalf("the same edit twice: %v %v", next, err)
	}

	writeAt(t, path, "[local\nheavy_slots = \n", 3) // does not parse
	if next, err := w.poll(); next != nil || err == nil {
		t.Fatalf("a broken edit must be an error: %v %v", next, err)
	}
	if next, err := w.poll(); next != nil || err != nil {
		t.Fatalf("a broken edit is reported once, not at every poll: %v %v", next, err)
	}

	writeAt(t, path, "[local]\nmax_load_ratio = 1000\n", 4) // parses, unsafe: refused by validation
	if next, err := w.poll(); next != nil || err == nil || !strings.Contains(err.Error(), "max_load_ratio") {
		t.Fatalf("an unsafe value must fail closed: %v %v", next, err)
	}

	writeAt(t, path, "[local]\nheavy_slots = 2\n", 5)
	if next, err := w.poll(); err != nil || next == nil || next.Local.HeavySlots != 2 {
		t.Fatalf("a fixed file loads again: %+v %v", next, err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if next, err := w.poll(); next != nil || err == nil {
		t.Fatalf("a deleted file is an error, never the defaults: %v %v", next, err)
	}
	if next, err := w.poll(); next != nil || err != nil {
		t.Fatalf("a deleted file is reported once: %v %v", next, err)
	}
}

func TestConfigWatchOnDefaultsFindsAFileThatAppears(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("HEAVYQ_CONFIG", path)
	cfg, err := config.Load(path, false) // not there yet: defaults
	if err != nil || cfg.Path != "" {
		t.Fatalf("defaults expected: %+v %v", cfg, err)
	}
	w := newConfigWatch(cfg)
	writeAt(t, path, "[local]\nheavy_slots = 4\n", 1)
	if next, err := w.poll(); err != nil || next == nil || next.Local.HeavySlots != 4 {
		t.Fatalf("the new file must load: %+v %v", next, err)
	}
}
