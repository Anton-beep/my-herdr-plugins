package telegram

import (
	"strings"
	"unicode/utf8"
)

// MaxMessageLength is Telegram's sendMessage text limit in UTF-16 code units.
const MaxMessageLength = 4096

// SplitMessage splits text into chunks of at most MaxMessageLength UTF-16 code
// units, preferring newline boundaries and never splitting a UTF-8 rune.
func SplitMessage(text string) []string {
	return splitMessage(text, MaxMessageLength)
}

func splitMessage(text string, limit int) []string {
	if limit <= 0 || utf16Length(text) <= limit {
		return []string{text}
	}

	chunks := make([]string, 0, 2)
	remaining := text
	for len(remaining) > 0 {
		if utf16Length(remaining) <= limit {
			chunks = append(chunks, remaining)
			break
		}

		units := 0
		offset := 0
		for offset < len(remaining) {
			r, size := utf8.DecodeRuneInString(remaining[offset:])
			width := 1
			if r > 0xFFFF {
				width = 2
			}
			if units+width > limit {
				break
			}
			units += width
			offset += size
		}

		cut := offset
		if idx := strings.LastIndexByte(remaining[:cut], '\n'); idx >= 0 {
			cut = idx + 1
		}
		if cut <= 0 {
			_, size := utf8.DecodeRuneInString(remaining)
			cut = size
		}
		chunks = append(chunks, remaining[:cut])
		remaining = remaining[cut:]
	}
	return chunks
}

func utf16Length(text string) int {
	units := 0
	for _, r := range text {
		if r > 0xFFFF {
			units += 2
		} else {
			units++
		}
	}
	return units
}
