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

package preflight

import (
	"errors"
	"strings"
	"testing"

	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/ec2quota"

	"github.com/aws/smithy-go"
)

func TestEC2CapacityPreflight_shortfallFailsWithConsoleURL(t *testing.T) {
	t.Parallel()

	pc := preflightContext{NeedsEC2CapacityCheck: true}
	report := ec2quota.Report{Families: []ec2quota.FamilyResult{{
		Family:  ec2quota.FamilyGVT,
		Region:  "us-west-1",
		Applied: 0,
		Needed:  12,
		Short:   true,
	}}}
	results := ec2CapacityPreflightResults(pc, report, nil)
	if len(results) != 1 {
		t.Fatalf("results = %d, want 1", len(results))
	}
	r := results[0]
	wantName := ec2quota.PreflightRowName(ec2quota.FamilyGVT)
	if r.Status != "FAIL" || r.Name != wantName {
		t.Fatalf("result = %+v", r)
	}
	if !strings.Contains(r.Detail, "Regional quota 0 vCPUs") {
		t.Fatalf("detail = %q", r.Detail)
	}
	if !strings.Contains(r.Fix, "L-DB2E81BA") || !strings.Contains(r.Fix, "Running On-Demand G and VT instances in us-west-1.") {
		t.Fatalf("fix missing request line: %q", r.Fix)
	}
	if !strings.Contains(r.Fix, "Submit a request or view the status of your requests here:") {
		t.Fatalf("fix missing Service Quotas link line: %q", r.Fix)
	}
	if !strings.Contains(r.Fix, "Then run `lvx deploy` again after the increase is approved.") {
		t.Fatalf("fix missing redeploy hint: %q", r.Fix)
	}
	if !strings.Contains(r.Fix, ec2quota.QuotaHeadroomHint()) {
		t.Fatalf("fix missing headroom hint: %q", r.Fix)
	}
}

func TestEC2CapacityPreflight_rowShowsRegionalUsage(t *testing.T) {
	t.Parallel()

	pc := preflightContext{NeedsEC2CapacityCheck: true}
	report := ec2quota.Report{Families: []ec2quota.FamilyResult{{
		Family:  ec2quota.FamilyGVT,
		Region:  "us-west-1",
		Applied: 8,
		Needed:  16,
		Usage:   4,
		Short:   true,
	}}}
	results := ec2CapacityPreflightResults(pc, report, nil)
	if len(results) != 1 {
		t.Fatalf("results = %+v", results)
	}
	if !strings.Contains(results[0].Detail, "4 vCPUs in use in this region") {
		t.Fatalf("detail = %q", results[0].Detail)
	}
}

func TestEC2CapacityPreflight_enoughQuotaOK(t *testing.T) {
	t.Parallel()

	pc := preflightContext{NeedsEC2CapacityCheck: true}
	report := ec2quota.Report{Families: []ec2quota.FamilyResult{{
		Family:  ec2quota.FamilyGVT,
		Region:  "us-west-1",
		Applied: 64,
		Needed:  12,
		Short:   false,
	}}}
	results := ec2CapacityPreflightResults(pc, report, nil)
	if len(results) != 1 || results[0].Status != "OK" {
		t.Fatalf("results = %+v", results)
	}
}

func TestEC2CapacityPreflight_evaluatorErrorWarns(t *testing.T) {
	t.Parallel()

	pc := preflightContext{
		NeedsEC2CapacityCheck: true,
		Binding:               cloudbootstrap.BootstrapBinding{TemplateVersion: cloudbootstrap.BootstrapTemplateVersion},
	}
	err := &smithy.GenericAPIError{Code: "AccessDenied", Message: "denied"}
	results := ec2CapacityPreflightResults(pc, ec2quota.Report{}, err)
	if len(results) != 1 || results[0].Status != "WARN" {
		t.Fatalf("results = %+v", results)
	}
	if results[0].Fix != "" {
		t.Fatalf("expected no bootstrap fix when template current, fix=%q", results[0].Fix)
	}
}

func TestEC2CapacityPreflight_noLaunchWorkNoRows(t *testing.T) {
	t.Parallel()

	results := ec2CapacityPreflightResults(preflightContext{NeedsEC2CapacityCheck: false}, ec2quota.Report{}, nil)
	if len(results) != 0 {
		t.Fatalf("results = %+v", results)
	}
}

func TestEC2CapacityPreflight_evaluatorErrorDoesNotFailSummary(t *testing.T) {
	t.Parallel()

	pc := preflightContext{NeedsEC2CapacityCheck: true}
	results := ec2CapacityPreflightResults(pc, ec2quota.Report{}, errors.New("throttled"))
	if len(results) != 1 || results[0].Status != "WARN" {
		t.Fatalf("results = %+v", results)
	}
}
