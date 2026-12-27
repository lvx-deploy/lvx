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

package ec2quota

import (
	"fmt"
	"strings"
)

// ShortfallHeadline is a compact first line (deploy blockers and quota notices).
func ShortfallHeadline(r FamilyResult) string {
	return fmt.Sprintf("%s (%s) - %s",
		r.Family.HeadlineName(), strings.TrimSpace(r.Region), ShortfallQuotaSummary(r))
}

// ShortfallPlanWarningLeadLine is the first line of an lvx plan vCPU shortfall warning.
func ShortfallPlanWarningLeadLine(r FamilyResult) string {
	lead := fmt.Sprintf("%s (%s) - %s",
		r.Family.QuotaName(), strings.TrimSpace(r.Region), ShortfallQuotaSummary(r))
	if len(r.DetailLines) == 0 {
		return lead + "."
	}
	detail := strings.Join(r.DetailLines, "; ")
	if !strings.HasSuffix(detail, ".") {
		detail += "."
	}
	return lead + ": " + detail
}

// ShortfallPlanWarningBody is the full lvx plan warning text (lead line plus remediation).
func ShortfallPlanWarningBody(r FamilyResult) string {
	return ShortfallPlanWarningLeadLine(r) + "\n" + ShortfallRemediationBlock(r)
}

// ShortfallQuotaSummary compares Service Quotas applied value to this deploy's peak need.
func ShortfallQuotaSummary(r FamilyResult) string {
	if r.Usage > 0 {
		return fmt.Sprintf(
			"Regional quota %d vCPUs, %d vCPUs in use in this region, this deploy needs %d vCPUs",
			r.Applied, r.Usage, r.Needed,
		)
	}
	return fmt.Sprintf("Regional quota %d vCPUs, this deploy needs %d vCPUs", r.Applied, r.Needed)
}

// PreflightRowName is the check label in lvx preflight (matches Service Quotas quota name).
func PreflightRowName(f Family) string {
	return f.QuotaName()
}

// PreflightRowDetail is the trailing detail on a preflight EC2 capacity row.
func PreflightRowDetail(r FamilyResult) string {
	return ShortfallQuotaSummary(r)
}

// ShortfallRemediationBlock is request guidance shared by preflight Fixes and lvx plan warnings.
func ShortfallRemediationBlock(r FamilyResult) string {
	region := strings.TrimSpace(r.Region)
	var lines []string
	lines = append(lines, fmt.Sprintf(
		"Request at least %d on-demand vCPUs for %s in %s. %s",
		r.Needed,
		r.Family.QuotaName(),
		region,
		QuotaHeadroomHint(),
	))
	if url := ConsoleURL(region, r.Family); url != "" {
		lines = append(lines, "Submit a request or view the status of your requests here: "+url)
	}
	lines = append(lines, "Then run `lvx deploy` again after the increase is approved.")
	return strings.Join(lines, "\n")
}

// PreflightShortfallFix is the Fixes section body for a preflight EC2 capacity failure.
func PreflightShortfallFix(r FamilyResult) string {
	return ShortfallRemediationBlock(r)
}

// QuotaHeadroomHint suggests requesting above the calculated peak when workloads overlap.
func QuotaHeadroomHint() string {
	return "Request more if you expect overlapping image builds."
}

// FormatShortfall renders the full plain-text shortfall block for one family.
func FormatShortfall(r FamilyResult) string {
	return ShortfallPlanWarningBody(r)
}
