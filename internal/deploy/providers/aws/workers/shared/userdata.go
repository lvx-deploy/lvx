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

package shared

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"fmt"
	"strings"
)

// EC2UserDataMaxBytes is the maximum size of EC2 user data before base64 encoding.
const EC2UserDataMaxBytes = 16 * 1024

// EncodeEC2UserData gzip-compresses script and returns base64-encoded user data for
// RunInstances. EC2 automatically decompresses gzip payloads on boot.
func EncodeEC2UserData(script string) (string, error) {
	var compressed bytes.Buffer
	gw, err := gzip.NewWriterLevel(&compressed, gzip.BestCompression)
	if err != nil {
		return "", fmt.Errorf("initialize gzip user data: %w", err)
	}
	if _, err := gw.Write([]byte(script)); err != nil {
		return "", fmt.Errorf("gzip user data: %w", err)
	}
	if err := gw.Close(); err != nil {
		return "", fmt.Errorf("gzip user data close: %w", err)
	}
	payload := compressed.Bytes()
	if len(payload) > EC2UserDataMaxBytes {
		return "", fmt.Errorf("compressed user data is %d bytes (limit %d)", len(payload), EC2UserDataMaxBytes)
	}
	return base64.StdEncoding.EncodeToString(payload), nil
}

// ShellQuote safely quotes a value for a shell assignment.
func ShellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
