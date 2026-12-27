// Copyright 2026 Lucas Verdante
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package repository

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"gopkg.in/yaml.v3"
)

const yamlFileIndent = 2

// MarshalYAML encodes v with the same indentation as lvx-plan.yaml and lvx-state.yaml.
func MarshalYAML(v any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(yamlFileIndent)

	if err := encoder.Encode(v); err != nil {
		return nil, fmt.Errorf("error encoding YAML: %w", err)
	}

	if err := encoder.Close(); err != nil {
		return nil, fmt.Errorf("error closing YAML encoder: %w", err)
	}

	return buf.Bytes(), nil
}

// readYAML reads and parses a YAML file
func readYAML(fileName string, target any) error {
	data, err := os.ReadFile(fileName)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return fmt.Errorf("error reading %s: %w", fileName, err)
	}

	if err := yaml.Unmarshal(data, target); err != nil {
		return fmt.Errorf("error parsing %s: %w", fileName, err)
	}

	return nil
}

// encodeYAML preserves the repository's headers and two-space indentation.
func encodeYAML(header string, content any) ([]byte, error) {
	encoded, err := MarshalYAML(content)
	if err != nil {
		return nil, err
	}
	return append([]byte(header), encoded...), nil
}
