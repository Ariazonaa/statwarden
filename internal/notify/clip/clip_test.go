package clip

import (
	"testing"
	"unicode/utf16"
	"unicode/utf8"
)

func TestText(t *testing.T) {
	for _, tc := range []struct {
		in    string
		limit int
		want  string
	}{
		{"", 3, ""},
		{"abc", 3, "abc"},
		{"abcd", 3, "ab…"},
		{"äöü", 3, "äöü"},
		{"äöüß", 3, "äö…"},
		{"🔥🔥", 4, "🔥🔥"},
		{"🔥🔥🔥", 4, "🔥…"},
		{"a🔥🔥", 4, "a🔥…"},
		{"\xff\xff\xff\xff", 3, "\xff\xff…"},
	} {
		got := Text(tc.in, tc.limit)
		if got != tc.want {
			t.Errorf("Text(%q, %d) = %q, want %q", tc.in, tc.limit, got, tc.want)
		}
		if n := len(utf16.Encode([]rune(got))); n > tc.limit {
			t.Errorf("Text(%q, %d) has %d units", tc.in, tc.limit, n)
		}
		if utf8.ValidString(tc.in) && !utf8.ValidString(got) {
			t.Errorf("Text(%q, %d) cut a character in half", tc.in, tc.limit)
		}
	}
}
