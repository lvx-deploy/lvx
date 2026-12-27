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

import "fmt"

// PreflightResultCountsDetail formats preflight Result detail (failures / warnings).
func PreflightResultCountsDetail(failures, warnings int) string {
	return fmt.Sprintf("failures = %d, warnings = %d", failures, warnings)
}

// PruneResultCountsDetail formats prune Result detail after deletion progress.
func PruneResultCountsDetail(deleted, failed, pending, skipped int) string {
	return fmt.Sprintf("deleted = %d, failed = %d, pending = %d, skipped = %d",
		deleted, failed, pending, skipped)
}
