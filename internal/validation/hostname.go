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
	"net"
	"regexp"
	"strings"
)

var (
	// RFC 1035-ish label:
	//  - 1–63 chars
	//  - alphanumeric + hyphen
	//  - cannot start or end with hyphen
	dnsLabelRegex = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
)

// Hostname validates a user-supplied endpoint hostname.
// An empty hostname is allowed (meaning: use provider-generated hostname).
func Hostname(hostname string) error {
	hostname = strings.TrimSpace(hostname)

	if hostname == "" {
		return nil
	}

	if strings.Contains(hostname, "://") {
		return fmt.Errorf("--%s must not include protocol (e.g. https://)", flags.EndpointHostname)
	}

	if strings.ContainsAny(hostname, "/?#:") {
		return fmt.Errorf("--%s must not include path, port, or query parameters", flags.EndpointHostname)
	}

	if strings.HasSuffix(hostname, ".") {
		return fmt.Errorf("--%s must not have a trailing dot", flags.EndpointHostname)
	}

	if strings.Count(hostname, ".") < 1 {
		return fmt.Errorf("--%s must contain at least one dot (e.g. api.example.com)", flags.EndpointHostname)
	}

	if net.ParseIP(hostname) != nil {
		return fmt.Errorf("--%s must not be an IP address", flags.EndpointHostname)
	}

	if len(hostname) > 253 {
		return fmt.Errorf("--%s must be 253 characters or fewer", flags.EndpointHostname)
	}

	labels := strings.Split(hostname, ".")
	for _, label := range labels {
		if label == "" {
			return fmt.Errorf("--%s must not contain empty labels", flags.EndpointHostname)
		}
		if len(label) > 63 {
			return fmt.Errorf("--%s label %q exceeds 63 characters", flags.EndpointHostname, label)
		}
		if !dnsLabelRegex.MatchString(label) {
			return fmt.Errorf("invalid --%s label %q", flags.EndpointHostname, label)
		}
	}

	// Apex domains (e.g. example.com) are not supported: a normal CNAME cannot sit
	// at the zone apex, and provider-specific aliasing would break portable DNS instructions.
	if len(labels) < 3 {
		return fmt.Errorf(
			"apex domains are not currently supported for LVX Deploy endpoints; use a subdomain such as api.example.com",
		)
	}

	return nil
}
