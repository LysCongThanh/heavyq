package config

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ForeignQueueName is the name `heavyq fleet` gives heavyq's own queue; a
// [[foreign]] table cannot take it.
const ForeignQueueName = "heavyq"

// ForeignMachinePlaceholder is replaced by the machine name in slot_dir.
const ForeignMachinePlaceholder = "{machine}"

// ForeignColumns are the column names a [[foreign]] history may use. "_"
// ignores a column.
var ForeignColumns = []string{"end_epoch", "machine", "lane", "prio", "light", "wait_s", "run_s", "exit", "_"}

// DefaultForeignColumns is the layout of the first supported format: one TSV
// line per finished run, in this order.
var DefaultForeignColumns = []string{"end_epoch", "machine", "lane", "prio", "light", "wait_s", "run_s", "exit"}

const maxForeign = 8

var slotDirPattern = regexp.MustCompile(`^/[A-Za-z0-9_./{}-]+$`)

// ForeignConfig describes another queue that runs work on the same machines
// and that `heavyq fleet` only reads: its history file, its live tickets and
// its slot lock files. heavyq never writes to any of it.
type ForeignConfig struct {
	// Name labels the queue in reports: unique, not "heavyq", a safe name.
	Name string `toml:"name"`
	// History is the absolute path of the file with one line per finished run.
	History string `toml:"history"`
	// Format of the history. Only "tsv" (tab separated, no header) exists.
	Format string `toml:"format"`
	// Columns names the history columns in order (default
	// end_epoch, machine, lane, prio, light, wait_s, run_s, exit). end_epoch,
	// run_s and exit are required; "_" skips a column; any other name is refused.
	Columns []string `toml:"columns"`
	// TicketsDir is the absolute path of the directory of live tickets, files named
	// "<prio>-<20-digit unix nanoseconds>-<pid>-<lane>", with the suffix ".run"
	// while the ticket runs. Empty: the queue's live tickets are not shown.
	TicketsDir string `toml:"tickets_dir"`
	// InfraExits are exit codes that mean infrastructure, not a code failure
	// (1-255). 127, 137 and 255 always do.
	InfraExits []int `toml:"infra_exits"`
	// SlotDir is the absolute path of the directory of the queue's slot lock
	// files (*.lock) on a machine; "{machine}" stands for the machine name. A
	// held lock is a busy slot. Empty: the queue's slots are not shown.
	SlotDir string `toml:"slot_dir"`
}

// normalizeForeign validates the [[foreign]] tables and fills their defaults.
func (c *Config) normalizeForeign() error {
	if len(c.Foreign) > maxForeign {
		return fmt.Errorf("at most %d [[foreign]] queues", maxForeign)
	}
	seen := map[string]bool{ForeignQueueName: true}
	for i := range c.Foreign {
		f := &c.Foreign[i]
		if !SafeName.MatchString(f.Name) || seen[f.Name] {
			return fmt.Errorf("[[foreign]] #%d: name %q must be unique, not %q, and match %s", i+1, f.Name, ForeignQueueName, SafeName)
		}
		seen[f.Name] = true
		if err := f.normalize(); err != nil {
			return fmt.Errorf("foreign %q: %w", f.Name, err)
		}
	}
	return nil
}

func (f *ForeignConfig) normalize() error {
	if f.Format == "" {
		f.Format = "tsv"
	}
	if f.Format != "tsv" {
		return fmt.Errorf("format %q is not supported (only \"tsv\")", f.Format)
	}
	if len(f.Columns) == 0 {
		f.Columns = append([]string(nil), DefaultForeignColumns...)
	}
	if err := checkForeignColumns(f.Columns); err != nil {
		return err
	}
	if err := checkAbsPath("history", f.History); err != nil {
		return err
	}
	if f.TicketsDir != "" {
		if err := checkAbsPath("tickets_dir", f.TicketsDir); err != nil {
			return err
		}
	}
	for _, code := range f.InfraExits {
		if code < 1 || code > 255 {
			return fmt.Errorf("infra_exits has %d: an exit code is 1-255", code)
		}
	}
	if f.SlotDir != "" {
		rest := strings.ReplaceAll(f.SlotDir, ForeignMachinePlaceholder, "")
		if !slotDirPattern.MatchString(f.SlotDir) || strings.ContainsAny(rest, "{}") || hasDotDot(f.SlotDir) {
			return fmt.Errorf("slot_dir %q must be an absolute path of plain characters; the only placeholder is %s", f.SlotDir, ForeignMachinePlaceholder)
		}
	}
	return nil
}

func checkForeignColumns(cols []string) error {
	have := map[string]bool{}
	for _, c := range cols {
		known := false
		for _, k := range ForeignColumns {
			known = known || k == c
		}
		if !known {
			return fmt.Errorf("unknown column %q (known: %s)", c, strings.Join(ForeignColumns, ", "))
		}
		if have[c] && c != "_" {
			return fmt.Errorf("column %q appears twice", c)
		}
		have[c] = true
	}
	for _, need := range []string{"end_epoch", "run_s", "exit"} {
		if !have[need] {
			return fmt.Errorf("columns must include %s", need)
		}
	}
	return nil
}

func checkAbsPath(key, p string) error {
	if p == "" {
		return fmt.Errorf("%s is required", key)
	}
	if !strings.HasPrefix(p, "/") || hasDotDot(p) || strings.ContainsAny(p, "\x00\n") {
		return fmt.Errorf("%s %q must be an absolute path with no .. element", key, p)
	}
	return nil
}

func hasDotDot(p string) bool {
	for _, el := range strings.Split(p, "/") {
		if el == ".." {
			return true
		}
	}
	return false
}

// normalizeObserved validates a [[remote]] with observe_only = true: heavyq
// probes it for `heavyq fleet` and never runs anything there, so it has no
// slots, no work_dir and no git_url.
func (m *MachineConfig) normalizeObserved() error {
	if m.HeavySlots != 0 || m.LightSlots != 0 || len(m.LegacyLockFiles) > 0 {
		return errors.New("observe_only: heavyq never runs there, so it has no slots")
	}
	if m.WorkDir == "" {
		m.WorkDir = defaultRemoteWorkDir
	}
	if err := m.checkWorkDir(); err != nil {
		return err
	}
	return m.fillTransport()
}
