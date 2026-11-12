package fleet

// Class says why a run ended.
type Class int

const (
	// ClassOK: exit 0.
	ClassOK Class = iota
	// ClassInfra: red, and the cause is the infrastructure, not the code.
	ClassInfra
	// ClassCode: red, and the command itself failed.
	ClassCode
)

func (c Class) String() string {
	switch c {
	case ClassOK:
		return "ok"
	case ClassInfra:
		return "infra"
	}
	return "code"
}

// builtinInfra are exit codes that never say anything about the code under
// test: the connection dropped (ssh 255), the process was killed (137, the
// out-of-memory killer or an operator) and the command was not found (127, the
// machine lacks the tool).
var builtinInfra = []int{127, 137, 255}

// HeavyqInfra are the exits of heavyq's own queue that blame infrastructure: the
// remotes were unreachable (76) and remote preparation failed (77), on top of
// the built-in ones (docs/exit-codes.md).
var HeavyqInfra = []int{76, 77}

// Classify sorts an exit code. extra are the queue's own infrastructure codes
// (infra_exits); zero is always ok.
func Classify(exit int, extra []int) Class {
	if exit == 0 {
		return ClassOK
	}
	for _, c := range builtinInfra {
		if c == exit {
			return ClassInfra
		}
	}
	for _, c := range extra {
		if c == exit {
			return ClassInfra
		}
	}
	return ClassCode
}
