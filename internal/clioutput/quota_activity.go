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

// FetchingEC2AvailabilityLine is the muted line before listing instance types in the project region.
func FetchingEC2AvailabilityLine(region string) string {
	return quotaActivityLine("Fetching EC2 availability", region)
}

// ResolvingAWSCredentialsLine is the muted line before opening a deploy-role AWS session.
func ResolvingAWSCredentialsLine() string {
	return "Resolving AWS credentials" + ProgressEllipsis
}

// QuotaFetchLine is the muted line before loading On-Demand vCPU quotas from Service Quotas.
func QuotaFetchLine(region string) string {
	return quotaActivityLine("Fetching EC2 vCPU quotas", region)
}

// QuotaUsageLine is the muted line before loading running-instance vCPU usage from EC2.
func QuotaUsageLine(region string) string {
	return quotaActivityLine("Fetching running EC2 vCPU usage", region)
}

// NoteQuotaFetches prints both quota activity lines when note is non-nil.
func NoteQuotaFetches(note func(string), region string) {
	if note == nil {
		return
	}
	note(QuotaFetchLine(region))
	note(QuotaUsageLine(region))
}

func quotaActivityLine(action, region string) string {
	region = strings.TrimSpace(region)
	if region == "" {
		return action + ProgressEllipsis
	}
	return fmt.Sprintf("%s for %s%s", action, region, ProgressEllipsis)
}
