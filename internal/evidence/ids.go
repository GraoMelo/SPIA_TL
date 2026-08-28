package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

func DocID(fileSHA256 []byte) string {
	return hex.EncodeToString(fileSHA256)
}

func ContentID(normalizedText string) string {
	sum := sha256.Sum256([]byte(normalizedText))
	return hex.EncodeToString(sum[:])
}

func ChunkID(docID string, page, ordinal int) string {
	return fmt.Sprintf("%s:%d:%04d", docID, page, ordinal)
}

func EventID(chunkID, ruleID, eventType string, start time.Time) string {
	payload := chunkID + "|" + ruleID + "|" + eventType + "|" + start.UTC().Format(time.RFC3339Nano)
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func GapID(kind, subject string) string {
	sum := sha256.Sum256([]byte(kind + "|" + subject))
	return hex.EncodeToString(sum[:])
}

func NormalizeText(s string) string {
	s = norm.NFC.String(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = strings.TrimSpace(collapseHorizontal(line))
	}
	return strings.Trim(strings.Join(out, "\n"), "\n")
}

func collapseHorizontal(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inSpace := false
	for _, r := range s {
		if isHorizontalSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		inSpace = false
		b.WriteRune(r)
	}
	return b.String()
}

func isHorizontalSpace(r rune) bool {
	switch r {
	case '\t', ' ', '\u00A0', '\v', '\f':
		return true
	default:
		return unicode.Is(unicode.Zs, r)
	}
}
