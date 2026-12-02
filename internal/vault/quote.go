package vault

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// NormalizeWithOffsets is s with every run of whitespace collapsed to one space and
// leading and trailing whitespace dropped (strings.Fields joined by
// spaces), with the byte offset in the body (s starts at base) of every
// byte of the result.
func NormalizeWithOffsets(s string, base int) (string, []int) {
	var b strings.Builder
	at := make([]int, 0, len(s))
	space := false
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		if unicode.IsSpace(r) {
			space = b.Len() > 0
			i += w
			continue
		}
		if space {
			b.WriteByte(' ')
			at = append(at, base+i)
			space = false
		}
		b.WriteString(s[i : i+w])
		for k := 0; k < w; k++ {
			at = append(at, base+i+k)
		}
		i += w
	}
	return b.String(), at
}
