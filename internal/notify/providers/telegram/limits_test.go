package telegram

import (
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/Ariazonaa/statwarden/internal/domain"
)

// Telegram refuses a longer text with "message is too long" and sends nothing.
func TestTextStaysWithinTheAPILimit(t *testing.T) {
	text := buildText(domain.NotificationEvent{Kind: domain.EventKindDown, Title: "API is DOWN", Body: strings.Repeat("🔥", 3000)})
	if n := len(utf16.Encode([]rune(text))); n > 4096 {
		t.Fatalf("text has %d UTF-16 units, limit 4096", n)
	}
	if !strings.Contains(text, "API is DOWN") {
		t.Fatal("the title was cut away")
	}
}
