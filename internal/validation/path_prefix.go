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

package validation

import (
	"fmt"
	"lvx-deploy/internal/flags"
	"strings"
	"unicode"
)

// EnsurePathPrefixLeadingSlash prepends "/" when the prefix is non-empty and lacks a leading slash.
func EnsurePathPrefixLeadingSlash(prefix string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return prefix
	}
	if !strings.HasPrefix(prefix, "/") {
		return "/" + prefix
	}
	return prefix
}

// PathPrefix validates an endpoint path prefix.
// Empty string is allowed and means root (/).
// A missing leading "/" is accepted (callers should persist EnsurePathPrefixLeadingSlash).
func PathPrefix(prefix string) error {
	prefix = EnsurePathPrefixLeadingSlash(prefix)

	if prefix == "" {
		return nil
	}

	if prefix != "/" && strings.HasSuffix(prefix, "/") {
		return fmt.Errorf("--%s cannot end with '/'", flags.EndpointPathPrefix)
	}

	if strings.ContainsAny(prefix, "?#") {
		return fmt.Errorf("--%s cannot contain '?' or '#'", flags.EndpointPathPrefix)
	}

	if strings.Contains(prefix, "//") {
		return fmt.Errorf("--%s cannot contain consecutive slashes ('//')", flags.EndpointPathPrefix)
	}

	for _, r := range prefix {
		if unicode.IsSpace(r) {
			return fmt.Errorf("--%s cannot contain whitespace", flags.EndpointPathPrefix)
		}
	}

	// Allow only URL-safe path characters
	for _, r := range prefix {
		if !(r == '/' ||
			r == '-' ||
			r == '_' ||
			r == '.' ||
			(r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9')) {
			return fmt.Errorf("--%s contains invalid character %q", flags.EndpointPathPrefix, r)
		}
	}

	return nil
}
