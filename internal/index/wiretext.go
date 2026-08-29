package index

import (
	"strings"
	"unicode/utf8"
)

func WireText(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return strings.ToValidUTF8(s, "\uFFFD")
}
