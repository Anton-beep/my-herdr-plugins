// Package transcript extracts the latest task and assistant message from a
// pi session JSONL transcript.
package transcript

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

const maxReadBytes = 1 << 20

// Messages holds the latest user task and assistant text found in a transcript.
type Messages struct {
	Task        string
	LastMessage string
}

type sessionLine struct {
	Type    string `json:"type"`
	Message struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// Read returns the latest user task and assistant text from the tail of path.
func Read(path string) (Messages, error) {
	file, err := os.Open(path)
	if err != nil {
		return Messages{}, fmt.Errorf("open transcript %s: %w", path, err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return Messages{}, fmt.Errorf("stat transcript %s: %w", path, err)
	}

	offset := int64(0)
	if info.Size() > maxReadBytes {
		offset = info.Size() - maxReadBytes
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return Messages{}, fmt.Errorf("seek transcript %s: %w", path, err)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxReadBytes))
	if err != nil {
		return Messages{}, fmt.Errorf("read transcript %s: %w", path, err)
	}
	if offset > 0 {
		var prev [1]byte
		if _, err := file.ReadAt(prev[:], offset-1); err != nil {
			return Messages{}, fmt.Errorf("read transcript %s: %w", path, err)
		}
		if prev[0] != '\n' {
			if index := bytes.IndexByte(data, '\n'); index >= 0 {
				data = data[index+1:]
			} else {
				data = nil
			}
		}
	}
	return parseTail(data), nil
}

func parseTail(data []byte) Messages {
	lines := strings.Split(string(data), "\n")
	var messages Messages
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		var entry sessionLine
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue
		}
		if entry.Type != "message" {
			continue
		}

		text := contentText(entry.Message.Content)
		switch entry.Message.Role {
		case "user":
			messages.Task = text
			return messages
		case "assistant":
			if messages.LastMessage == "" && text != "" {
				messages.LastMessage = text
			}
		}
	}
	return messages
}

func contentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return strings.TrimSpace(text)
	}

	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return ""
	}
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.Type != "text" {
			continue
		}
		if trimmed := strings.TrimSpace(block.Text); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, "\n\n")
}
