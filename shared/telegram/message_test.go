package telegram

import (
	"strings"
	"testing"
	"unicode/utf16"
)

func utf16LengthForTest(s string) int {
	return len(utf16.Encode([]rune(s)))
}

func TestSplitMessageShortAndExactLimit(t *testing.T) {
	cases := []string{"", "short", strings.Repeat("a", MaxMessageLength)}
	for _, input := range cases {
		chunks := SplitMessage(input)
		if len(chunks) != 1 {
			t.Errorf("SplitMessage(len=%d) returned %d chunks, want 1", len(input), len(chunks))
			continue
		}
		if chunks[0] != input {
			t.Errorf("SplitMessage(len=%d) changed content", len(input))
		}
	}
}

func TestSplitMessageLongASCIIPreservesContentAndLimit(t *testing.T) {
	input := strings.Repeat("a", MaxMessageLength+1)
	chunks := SplitMessage(input)
	want := []string{strings.Repeat("a", MaxMessageLength), "a"}
	if len(chunks) != len(want) {
		t.Fatalf("SplitMessage() returned %d chunks, want %d", len(chunks), len(want))
	}
	for i := range want {
		if chunks[i] != want[i] {
			t.Errorf("chunk %d = %q, want %q", i, chunks[i], want[i])
		}
	}
	if strings.Join(chunks, "") != input {
		t.Errorf("joined chunks do not equal input")
	}
}

func TestSplitMessagePrefersNewlineBoundary(t *testing.T) {
	first := strings.Repeat("a", 3000)
	second := strings.Repeat("b", 3000)
	input := first + "\n" + second
	chunks := splitMessage(input, 4096)
	want := []string{first + "\n", second}
	if len(chunks) != len(want) {
		t.Fatalf("splitMessage() returned %d chunks, want %d", len(chunks), len(want))
	}
	for i := range want {
		if chunks[i] != want[i] {
			t.Errorf("chunk %d = %q, want %q", i, chunks[i], want[i])
		}
	}
}

func TestSplitMessageCountsUTF16CodeUnitsWithoutSplittingRunes(t *testing.T) {
	emoji := "😀"
	input := strings.Repeat(emoji, 2049)
	chunks := SplitMessage(input)
	want := []string{strings.Repeat(emoji, 2048), emoji}
	if len(chunks) != len(want) {
		t.Fatalf("SplitMessage(emoji) returned %d chunks, want %d", len(chunks), len(want))
	}
	for i := range want {
		if chunks[i] != want[i] {
			t.Errorf("chunk %d length = %d runes, want %d runes", i, len([]rune(chunks[i])), len([]rune(want[i])))
		}
		if got := utf16LengthForTest(chunks[i]); got > MaxMessageLength {
			t.Errorf("chunk %d UTF-16 length = %d, want <= %d", i, got, MaxMessageLength)
		}
	}
	if strings.Join(chunks, "") != input {
		t.Errorf("joined chunks do not equal input")
	}
}

func TestSplitMessageSmallLimit(t *testing.T) {
	input := "abcdefghij"
	chunks := splitMessage(input, 4)
	want := []string{"abcd", "efgh", "ij"}
	if len(chunks) != len(want) {
		t.Fatalf("splitMessage() returned %d chunks, want %d", len(chunks), len(want))
	}
	for i := range want {
		if chunks[i] != want[i] {
			t.Errorf("chunk %d = %q, want %q", i, chunks[i], want[i])
		}
	}
	if strings.Join(chunks, "") != input {
		t.Errorf("joined chunks do not equal input")
	}
}
