// Package clip shortens text to the length limits of notification APIs. Most
// of them refuse an over-long field outright instead of cutting it, and a
// refused alert fails the same way on every retry.
package clip

import "unicode/utf16"

// Text returns s cut to at most limit characters, the last one an ellipsis when
// something was removed. A character outside the BMP counts as two, the way
// Telegram counts; for an API that counts code points that errs on the short
// side.
func Text(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	n, cut := 0, 0
	for i, r := range s {
		if n < limit {
			cut = i
		}
		if n += max(utf16.RuneLen(r), 1); n > limit {
			return s[:cut] + "…"
		}
	}
	return s
}
