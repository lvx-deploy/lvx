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

package clioutput

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/projectstatus"
)

// FormatInFlightBlockedMessage renders the cascade/deploy block UX for in-flight work.
func FormatInFlightBlockedMessage(blockers []projectstatus.DeleteBlocker, contextLabel string) string {
	if len(blockers) == 0 {
		return ""
	}
	var reasons []string
	for _, b := range blockers {
		reasons = append(reasons, b.Reason)
	}
	return fmt.Sprintf(
		"Cannot %s while work is still in progress:\n  %s\nWait for staging or service startup to finish, or cancel staging with `lvx staging cancel`.",
		contextLabel,
		strings.Join(reasons, "\n  "),
	)
}
