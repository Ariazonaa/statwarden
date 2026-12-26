package opsgenie

import (
	"strings"
	"testing"

	"github.com/Ariazonaa/statwarden/internal/domain"
)

// The Alert API documents 130 characters for message; a monitor name alone may
// have 200.
func TestMessageStaysWithinTheAPILimit(t *testing.T) {
	msg := message(domain.NotificationEvent{Title: "[Statwarden] " + strings.Repeat("n", 200) + " is DOWN"})
	if n := len([]rune(msg)); n > 130 {
		t.Fatalf("message has %d characters, limit 130", n)
	}
}
