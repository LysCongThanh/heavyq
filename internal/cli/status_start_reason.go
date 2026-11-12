package cli

import (
	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/queue"
	"github.com/LysCongThanh/heavyq/internal/snapshot"
)

// startReason is what status says about a machine where waiting ticket t
// could start now by status's own decision under cfg: "" (it starts on its
// next poll) only when t's heavyq schedules with the same config, so status,
// why and the waiter agree. Otherwise the waiter decides with another config,
// and status says so instead of promising a start it cannot vouch for.
func startReason(cfg *config.Config, t *queue.Ticket) string {
	switch t.Config {
	case cfg.Identity():
		return ""
	case "":
		return snapshot.ReasonConfigUnknown
	default:
		return snapshot.ReasonOtherConfig
	}
}
