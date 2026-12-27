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
)

// ScanningManagedResourcesLine is the muted line before the orphan resource scan.
func ScanningManagedResourcesLine(region string) string {
	region = strings.TrimSpace(region)
	if region == "" {
		return "Scanning managed resources" + ProgressEllipsis
	}
	return fmt.Sprintf("Scanning managed resources in %s%s", region, ProgressEllipsis)
}

// CheckingDeployJournalsLine is the muted line before stale journal reconciliation (lvx project audit).
func CheckingDeployJournalsLine() string {
	return "Checking deploy journals" + ProgressEllipsis
}

// PostTeardownOperatorCredentialsLine explains the narrowly scoped credential
// fallback used after project shell deletion removes the automation role.
func PostTeardownOperatorCredentialsLine() string {
	return "Automation role removed; using operator credentials for the teardown scan" + ProgressEllipsis
}
