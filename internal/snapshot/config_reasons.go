package snapshot

import "strings"

// configReasonPrefix starts the wait reasons of a machine that would admit the
// ticket under the config status reads, while the ticket's own heavyq decides
// with another config. Status then must not promise "starts on the next poll":
// the waiter's decision is the one that counts.
const configReasonPrefix = "free under this config"

const (
	// ReasonOtherConfig: the waiter says it schedules with another config (it
	// has not reread an edited file yet, keeps its last good config because the
	// file does not load, or was started with another --config).
	ReasonOtherConfig = configReasonPrefix + "; its heavyq waits with another one"
	// ReasonConfigUnknown: the waiter does not say which config it uses (a heavyq
	// from before config reload, which reads the file only when it starts).
	ReasonConfigUnknown = configReasonPrefix + "; its heavyq may wait with an older one"
)

// IsConfigReason reports whether a wait reason is one of the above.
func IsConfigReason(reason string) bool { return strings.HasPrefix(reason, configReasonPrefix) }
