package repoconfig

import (
	"reflect"
	"strings"
	"testing"
)

func TestGateNeedsToolsAreLoadedAndAggregated(t *testing.T) {
	r, err := Load(newRepo(t, `
[[gate]]
name = "api"
run = ["bash ci/api.sh"]
needs_tools = ["envsubst", "initdb", "envsubst"]
remote = "mac,local"

[[gate]]
name = "web"
run = ["npm test"]
needs_tools = ["node", "initdb"]

[[gate]]
name = "plain"
run = ["true"]
`))
	if err != nil || r == nil {
		t.Fatal(r, err)
	}
	if g, _ := r.Gate("api"); !reflect.DeepEqual(g.NeedsTools, []string{"envsubst", "initdb"}) {
		t.Fatalf("needs_tools = %v (a name given twice counts once)", g.NeedsTools)
	}
	if g, _ := r.Gate("plain"); g.NeedsTools != nil {
		t.Fatalf("no key, no tools: %v", g.NeedsTools)
	}
	if got := r.NeededTools(); !reflect.DeepEqual(got, []string{"envsubst", "initdb", "node"}) {
		t.Fatalf("NeededTools = %v", got)
	}
}

// needs_tools names commands; needs names pools of this machine. Both may be set, and tools do not pin a gate to
// this machine the way pools do.
func TestNeedsToolsLeaveTheGateFreeToGoRemote(t *testing.T) {
	r, err := Load(newRepo(t, `
[[pool]]
name = "pg"
size = 1

[[gate]]
name = "both"
run = ["true"]
needs = ["pg"]
needs_tools = ["psql"]

[[gate]]
name = "remote"
run = ["true"]
needs_tools = ["psql"]
remote = "box"
`))
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := r.Gate("both"); !reflect.DeepEqual(g.Needs, []string{"pg"}) || !reflect.DeepEqual(g.NeedsTools, []string{"psql"}) {
		t.Fatalf("both = %+v", g)
	}
	if g, _ := r.Gate("remote"); g.Remote != "box" {
		t.Fatalf("remote = %+v", g)
	}
}

func TestGateNeedsToolsAreValidated(t *testing.T) {
	many := `"a1","a2","a3","a4","a5","a6","a7","a8","a9","b1","b2","b3","b4","b5","b6","b7","b8"`
	for name, line := range map[string]string{
		"a path":          `needs_tools = ["/usr/bin/psql"]`,
		"a relative path": `needs_tools = ["bin/psql"]`,
		"shell syntax":    `needs_tools = ["psql;id"]`,
		"a substitution":  `needs_tools = ["$(id)"]`,
		"an option":       `needs_tools = ["-x"]`,
		"a space":         `needs_tools = ["a b"]`,
		"empty element":   `needs_tools = [""]`,
		"comma inside":    `needs_tools = ["a,b"]`,
		"not a list":      `needs_tools = "psql"`,
		"above the limit": `needs_tools = [` + many + `]`,
		"upper-case typo": `Needs_Tools = ["psql"]`,
		"a singular typo": `needs_tool = ["psql"]`,
	} {
		_, err := Load(newRepo(t, "[[gate]]\nname = \"g\"\nrun = [\"true\"]\n"+line+"\n"))
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if !strings.Contains(err.Error(), FileName) {
			t.Errorf("%s: error does not name the file: %v", name, err)
		}
	}
	_, err := Load(newRepo(t, "[[gate]]\nname = \"g\"\nrun = [\"true\"]\nneeds_tools = [\"a/b\"]\n"))
	if err == nil || !strings.Contains(err.Error(), "needs_tools") || !strings.Contains(err.Error(), `"a/b"`) {
		t.Fatalf("the error names the key and the value: %v", err)
	}
}
