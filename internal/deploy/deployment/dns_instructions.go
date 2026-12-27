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

package deployment

import "strings"

// DNSInstructionsComplete reports whether operator-facing DNS instructions include
// both a record name and value.
func DNSInstructionsComplete(ins *EndpointDNSInstructions) bool {
	if ins == nil {
		return false
	}
	return strings.TrimSpace(ins.RecordName) != "" && strings.TrimSpace(ins.RecordValue) != ""
}

// NormalizeDNSRecordField formats a DNS record field for operator copy-paste.
// ACM returns FQDNs with a trailing dot; most DNS provider UIs expect the value without it.
func NormalizeDNSRecordField(s string) string {
	s = strings.TrimSpace(s)
	return strings.TrimSuffix(s, ".")
}
