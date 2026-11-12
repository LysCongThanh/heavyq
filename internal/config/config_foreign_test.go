package config

import (
	"strings"
	"testing"
)

const foreignOK = `
[[foreign]]
name = "batch"
history = "/var/lib/batch/history.tsv"
tickets_dir = "/var/lib/batch/queue"
infra_exits = [75, 76]
slot_dir = "/var/lib/batch/slots/{machine}"
`

func TestForeignLoadsWithDefaults(t *testing.T) {
	c, err := Load(writeConfig(t, foreignOK), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Foreign) != 1 {
		t.Fatalf("foreign = %+v", c.Foreign)
	}
	f := c.Foreign[0]
	if f.Format != "tsv" || strings.Join(f.Columns, ",") != strings.Join(DefaultForeignColumns, ",") {
		t.Fatalf("format/columns defaults not filled: %+v", f)
	}
	if f.Name != "batch" || len(f.InfraExits) != 2 || !strings.Contains(f.SlotDir, "{machine}") {
		t.Fatalf("fields lost: %+v", f)
	}
}

func TestForeignCustomColumnsAndSkip(t *testing.T) {
	c, err := Load(writeConfig(t, `
[[foreign]]
name = "batch"
history = "/h.tsv"
columns = ["end_epoch", "_", "lane", "run_s", "exit"]
`), true)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.Foreign[0].Columns, ","); got != "end_epoch,_,lane,run_s,exit" {
		t.Fatalf("columns = %s", got)
	}
}

func TestForeignRefusesUnsafeOrUnknown(t *testing.T) {
	const head = "[[foreign]]\nname = \"x\"\nhistory = \"/h.tsv\"\n"
	for name, body := range map[string]string{
		"no name":            "[[foreign]]\nhistory = \"/h.tsv\"\n",
		"reserved name":      "[[foreign]]\nname = \"heavyq\"\nhistory = \"/h.tsv\"\n",
		"bad name":           "[[foreign]]\nname = \"a b\"\nhistory = \"/h.tsv\"\n",
		"duplicate":          head + head,
		"no history":         "[[foreign]]\nname = \"x\"\n",
		"relative history":   "[[foreign]]\nname = \"x\"\nhistory = \"h.tsv\"\n",
		"dotdot history":     "[[foreign]]\nname = \"x\"\nhistory = \"/a/../h.tsv\"\n",
		"relative tickets":   head + "tickets_dir = \"q\"\n",
		"unknown format":     head + "format = \"csv\"\n",
		"unknown column":     head + "columns = [\"end_epoch\", \"run_s\", \"exit\", \"colour\"]\n",
		"missing exit col":   head + "columns = [\"end_epoch\", \"run_s\"]\n",
		"duplicate column":   head + "columns = [\"end_epoch\", \"run_s\", \"exit\", \"exit\"]\n",
		"infra zero":         head + "infra_exits = [0]\n",
		"infra too big":      head + "infra_exits = [256]\n",
		"slot dir shell":     head + "slot_dir = \"/s/$(id)\"\n",
		"slot dir relative":  head + "slot_dir = \"slots\"\n",
		"slot dir bad brace": head + "slot_dir = \"/s/{host}\"\n",
		"upper-case table":   "[[FOREIGN]]\nname = \"x\"\nhistory = \"/h.tsv\"\n",
	} {
		if _, err := Load(writeConfig(t, body), true); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestObserveOnlyRemoteIsNeverAPlacementTarget(t *testing.T) {
	c, err := Load(writeConfig(t, `
[[remote]]
name = "runner"
ssh = "runner"
[[remote]]
name = "watched"
ssh = "watched"
observe_only = true
`), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Remotes) != 1 || c.Remotes[0].Name != "runner" {
		t.Fatalf("Remotes = %+v: an observe_only machine must not be a run target", c.Remotes)
	}
	if len(c.Observed) != 1 || c.Observed[0].Name != "watched" || !c.Observed[0].ObserveOnly {
		t.Fatalf("Observed = %+v", c.Observed)
	}
	if _, ok := c.Machine("watched"); ok {
		t.Fatal("--remote watched must be refused: heavyq only observes it")
	}
	if len(c.Observed[0].Transport) == 0 {
		t.Fatal("an observed machine still needs a transport to be probed")
	}
}

func TestObserveOnlyRefusesSlotsAndDuplicates(t *testing.T) {
	for name, body := range map[string]string{
		"slots":     "[[remote]]\nname = \"w\"\nssh = \"w\"\nobserve_only = true\nheavy_slots = 2\n",
		"duplicate": "[[remote]]\nname = \"w\"\nssh = \"w\"\n[[remote]]\nname = \"w\"\nssh = \"w2\"\nobserve_only = true\n",
		"no ssh":    "[[remote]]\nname = \"w\"\nobserve_only = true\n",
		"local":     "[local]\nobserve_only = true\n",
	} {
		if _, err := Load(writeConfig(t, body), true); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
