package remote

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/LysCongThanh/heavyq/internal/config"
)

func machineNamed(name, envPath string) config.MachineConfig {
	return config.MachineConfig{Name: name, Transport: []string{"ssh", name}, EnvPath: envPath}
}

func TestToolAnswerFreshness(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		name string
		a    ToolAnswer
		want bool
	}{
		{"found just now", ToolAnswer{Found: true, At: now}, true},
		{"found inside the TTL", ToolAnswer{Found: true, At: now.Add(-FoundTTL + time.Second)}, true},
		{"found past the TTL", ToolAnswer{Found: true, At: now.Add(-FoundTTL - time.Second)}, false},
		{"missing inside its shorter TTL", ToolAnswer{Found: false, At: now.Add(-MissingTTL + time.Second)}, true},
		{"missing past its TTL, though a found one would still hold", ToolAnswer{Found: false, At: now.Add(-MissingTTL - time.Second)}, false},
		{"from the future", ToolAnswer{Found: true, At: now.Add(time.Hour)}, false},
		{"zero time", ToolAnswer{Found: true}, false},
	} {
		if got := c.a.Fresh(now); got != c.want {
			t.Errorf("%s: Fresh = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestToolCacheRoundTripsPerRemoteAndMerges(t *testing.T) {
	c := ToolCache{Dir: filepath.Join(t.TempDir(), "remote-tools")} // the directory is made on first save
	box, mac := machineNamed("box", ""), machineNamed("mac", "")
	now := time.Now()
	if got := c.Load(box); len(got) != 0 {
		t.Fatalf("nothing stored yet: %v", got)
	}
	if err := c.Save(box, map[string]ToolAnswer{"go": {Found: true, At: now}, "node": {Found: false, At: now}}); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(box, map[string]ToolAnswer{"npx": {Found: true, At: now}}); err != nil {
		t.Fatal(err)
	}
	got := c.Load(box)
	if len(got) != 3 || !got["go"].Found || got["node"].Found || !got["npx"].Found {
		t.Fatalf("a second save keeps the first answers: %v", got)
	}
	if other := c.Load(mac); len(other) != 0 {
		t.Fatalf("answers are per remote: %v", other)
	}
	if ents, _ := os.ReadDir(c.Dir); len(ents) != 1 || ents[0].Name() != "box.json" {
		t.Fatalf("one file per remote and no temp files left: %v", ents)
	}
}

func TestToolCacheDropsStaleAnswersWhenItSaves(t *testing.T) {
	c := ToolCache{Dir: t.TempDir()}
	m := machineNamed("box", "")
	old := time.Now().Add(-2 * FoundTTL)
	if err := c.Save(m, map[string]ToolAnswer{"old": {Found: true, At: old}}); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(m, map[string]ToolAnswer{"new": {Found: true, At: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	if got := c.Load(m); len(got) != 1 || !got["new"].Found {
		t.Fatalf("the file stays small: %v", got)
	}
}

func TestToolCacheAnswersAreAboutTheEnvPathAndTheTransport(t *testing.T) {
	c := ToolCache{Dir: t.TempDir()}
	m := machineNamed("box", "~/.local/bin")
	if err := c.Save(m, map[string]ToolAnswer{"node": {Found: true, At: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	if got := c.Load(m); !got["node"].Found {
		t.Fatalf("same config: %v", got)
	}
	changed := m
	changed.EnvPath = "~/other/bin"
	if got := c.Load(changed); len(got) != 0 {
		t.Fatalf("another env_path is another question: %v", got)
	}
	moved := m
	moved.Transport = []string{"ssh", "elsewhere"}
	if got := c.Load(moved); len(got) != 0 {
		t.Fatalf("another way to reach it is another machine: %v", got)
	}
	// Saving under the new fingerprint replaces the old answers instead of mixing them.
	if err := c.Save(changed, map[string]ToolAnswer{"go": {Found: true, At: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	if got := c.Load(changed); len(got) != 1 || !got["go"].Found {
		t.Fatalf("got %v", got)
	}
}

func TestToolCacheToleratesDamageAndUnsafeNames(t *testing.T) {
	dir := t.TempDir()
	c := ToolCache{Dir: dir}
	m := machineNamed("box", "")
	if err := os.WriteFile(filepath.Join(dir, "box.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := c.Load(m); len(got) != 0 {
		t.Fatalf("a damaged file is no answer: %v", got)
	}
	if err := c.Save(m, map[string]ToolAnswer{"go": {Found: true, At: time.Now()}}); err != nil || !c.Load(m)["go"].Found {
		t.Fatalf("a damaged file is replaced: %v", err)
	}
	cache := filepath.Join(dir, "cache")
	nested := ToolCache{Dir: cache}
	for _, name := range []string{"../escape", "a/b", "", "..", ".hidden"} {
		bad := machineNamed(name, "")
		if err := nested.Save(bad, map[string]ToolAnswer{"go": {Found: true, At: time.Now()}}); err != nil || len(nested.Load(bad)) != 0 {
			t.Errorf("remote name %q: nothing may be written for it (err %v)", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "escape.json")); err == nil {
		t.Fatal("a remote name escaped the cache directory")
	}
	if _, err := os.Stat(cache); err == nil {
		t.Fatal("the directory is only made for a name that is safe to use as a file name")
	}
	// No directory configured: nothing is kept, and nothing fails.
	none := ToolCache{}
	if err := none.Save(m, map[string]ToolAnswer{"go": {Found: true, At: time.Now()}}); err != nil || len(none.Load(m)) != 0 {
		t.Fatalf("Dir \"\" keeps nothing: %v", err)
	}
}
