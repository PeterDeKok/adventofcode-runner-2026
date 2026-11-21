// Package tomlx is the only place that imports a TOML library, so the choice
// stays swappable.
package tomlx

import (
	"bytes"
	"fmt"

	"github.com/BurntSushi/toml"
)

// Unmarshal decodes TOML into v. Unknown keys are ignored (additive schema
// changes must not break older readers).
func Unmarshal(data []byte, v any) error {
	if _, err := toml.Decode(string(data), v); err != nil {
		return fmt.Errorf("toml: %w", err)
	}
	return nil
}

// Marshal encodes v as TOML.
func Marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := toml.NewEncoder(&buf)
	enc.Indent = ""
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("toml: %w", err)
	}
	return buf.Bytes(), nil
}
