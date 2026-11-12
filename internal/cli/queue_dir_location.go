package cli

import (
	"os"
	"path/filepath"
	"strconv"
)

// queueDirFrom is $HEAVYQ_DIR, else $XDG_RUNTIME_DIR/heavyq, else
// <tmp>/heavyq-<uid>, with getenv for the environment, runUser the per-user
// runtime directory and tmp the per-user temporary directory.
func queueDirFrom(getenv func(string) string, runUser, tmp string) string {
	if d := getenv("HEAVYQ_DIR"); d != "" {
		return d
	}
	if d := getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, "heavyq")
	}
	return filepath.Join(tmp, "heavyq-"+strconv.Itoa(os.Getuid()))
}

// userRuntimeDir is /run/user/<uid>.
func userRuntimeDir() string { return filepath.Join("/run/user", strconv.Itoa(os.Getuid())) }

// userTempDir is the temporary directory.
func userTempDir() string { return os.TempDir() }
