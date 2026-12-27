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
	"strings"
	"testing"

	plantypes "lvx-deploy/internal/types/plan"
)

func TestShortfallQuotaSummary_withUsage(t *testing.T) {
	t.Parallel()
	got := ShortfallQuotaSummary(FamilyResult{
		Applied: 8,
		Needed:  16,
		Usage:   4,
	})
	if !strings.Contains(got, "4 vCPUs in use in this region") {
		t.Fatalf("got %q", got)
	}
}

func TestShortfallPlanWarningLeadLine_g4dnBuilds(t *testing.T) {
	t.Parallel()
	in := DemandInput{
		Region: "us-west-1",
		ImagesToBuild: []plantypes.Image{
			g4dnImage("img-a"),
			g4dnImage("img-b"),
			g4dnImage("img-c"),
		},
		AppliedByFamily: map[Family]int{FamilyGVT: 0},
	}
	gvt := resultForFamily(t, EvaluateDemand(in), FamilyGVT)
	if gvt == nil {
		t.Fatal("missing G and VT result")
	}
	got := ShortfallPlanWarningLeadLine(*gvt)
	want := "Running On-Demand G and VT instances (us-west-1) - Regional quota 0 vCPUs, this deploy needs 12 vCPUs: 3 image builds × g4dn.xlarge (4 vCPUs), launched together."
	if got != want {
		t.Fatalf("lead = %q, want %q", got, want)
	}
}

func TestFormatShortfall_g4dnBuilds(t *testing.T) {
	t.Parallel()

	in := DemandInput{
		Region: "us-west-1",
		ImagesToBuild: []plantypes.Image{
			g4dnImage("img-a"),
			g4dnImage("img-b"),
			g4dnImage("img-c"),
		},
		AppliedByFamily: map[Family]int{FamilyGVT: 0},
	}
	gvt := resultForFamily(t, EvaluateDemand(in), FamilyGVT)
	if gvt == nil {
		t.Fatal("missing G and VT result")
	}
	got := FormatShortfall(*gvt)
	wantParts := []string{
		"Running On-Demand G and VT instances (us-west-1) - Regional quota 0 vCPUs, this deploy needs 12 vCPUs: 3 image builds × g4dn.xlarge (4 vCPUs), launched together.",
		"Request at least 12 on-demand vCPUs for Running On-Demand G and VT instances in us-west-1. Request more if you expect overlapping image builds.",
		"Submit a request or view the status of your requests here:",
		"https://us-west-1.console.aws.amazon.com/servicequotas/home/services/ec2/quotas/L-DB2E81BA",
		"Then run `lvx deploy` again after the increase is approved.",
	}
	for _, part := range wantParts {
		if !strings.Contains(got, part) {
			t.Fatalf("FormatShortfall missing %q\n--- got ---\n%s", part, got)
		}
	}
}
