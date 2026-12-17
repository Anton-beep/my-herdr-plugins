package configfile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// Read reads the JSON config file at path.
func Read(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	return data, nil
}

// Decode decodes data into dst with standard JSON rules.
func Decode(path string, data []byte, dst any) error {
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("parse config %s: %w", path, err)
	}
	return nil
}

// DecodeStrict decodes data into dst, rejecting unknown fields and trailing JSON values.
func DecodeStrict(path string, data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("parse config %s: %w", path, err)
	}

	var trailing json.RawMessage
	switch err := dec.Decode(&trailing); {
	case err == io.EOF:
		return nil
	case err != nil:
		return fmt.Errorf("parse config %s: trailing data: %w", path, err)
	default:
		return fmt.Errorf("parse config %s: unexpected trailing JSON value", path)
	}
}
