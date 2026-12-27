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

package render

import (
	"strings"

	deploymeta "lvx-deploy/internal/deploy/deployment"
)

// streamSuppressesAuditSkip reports whether a skipped deploy step should omit CLI stream
// output. Audit/journal still record the skip; only the live log line is hidden.
func streamSuppressesAuditSkip(message string) bool {
	switch strings.TrimSpace(message) {
	case deploymeta.StepSkipReasonAlreadyExists,
		deploymeta.StepSkipReasonAlreadyRemoved,
		"already completed in a previous deploy",
		"already marked skipped in the journal":
		return true
	default:
		return false
	}
}
