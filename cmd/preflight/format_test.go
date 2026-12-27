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

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/cloudbootstrap"
)

func TestRenderGroupedChecksOmitsSkipAndPrintsGroupHeaders(t *testing.T) {
	t.Parallel()

	sty := styles.New(false)
	out := renderGroupedChecks(sty, []PreflightResult{
		{Group: preflightGroupAuthentication, Name: "Identity", Status: "OK", Detail: "sts:GetCallerIdentity"},
		{Group: preflightGroupAuthentication, Name: "Project Account", Status: "SKIP", Detail: "project not deployed yet"},
		{Group: preflightGroupCloudBootstrap, Name: "Automation Role", Status: "OK", Detail: "LvxDeployAutomationRole assumed for preflight checks"},
	})

	if strings.Contains(out, "Project Account") {
		t.Fatalf("expected SKIP check to be omitted, got:\n%s", out)
	}
	if !strings.Contains(out, preflightGroupAuthentication) {
		t.Fatalf("expected authentication group header, got:\n%s", out)
	}
	if !strings.Contains(out, preflightGroupCloudBootstrap) {
		t.Fatalf("expected bootstrap group header, got:\n%s", out)
	}
	if strings.Contains(out, strings.Repeat("─", 10)) {
		t.Fatalf("expected plain group labels without rule lines, got:\n%s", out)
	}
	if !strings.Contains(out, "Identity") || !strings.Contains(out, "Automation Role") {
		t.Fatalf("expected visible checks in output, got:\n%s", out)
	}
	if !strings.Contains(out, clioutput.StatusBadge(sty, "OK")) {
		t.Fatalf("expected StatusBadge OK glyph, got:\n%s", out)
	}
}

func TestRenderCheckLineBadges(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)

	ok := renderCheckLine(sty, PreflightResult{Name: "Identity", Status: "OK", Detail: "ok"})
	if !strings.HasPrefix(ok, "[✓] OK   ") {
		t.Fatalf("OK badge: %q", ok)
	}
	fail := renderCheckLine(sty, PreflightResult{Name: "Identity", Status: "FAIL", Detail: "nope"})
	if !strings.HasPrefix(fail, "[✗] FAIL ") {
		t.Fatalf("FAIL badge: %q", fail)
	}
}

func TestFormatPreflightSuccessGolden(t *testing.T) {
	sty := styles.New(false)
	entries := []clioutput.HeaderEntry{
		{Key: "Provider", Value: "aws"},
		{Key: "Region", Value: "us-west-2"},
		{Key: "Account", Value: "123"},
	}
	sum := &summary{
		Overall:     "READY",
		FailedCount: 0,
		WarnCount:   0,
		Checks: []PreflightResult{
			{Group: preflightGroupAuthentication, Name: "Identity", Status: "OK", Detail: "sts:GetCallerIdentity"},
			{Group: preflightGroupCloudBootstrap, Name: "Automation Role", Status: "OK", Detail: "LvxDeployAutomationRole assumed for preflight checks"},
		},
	}
	got := formatPreflightSuccessText(sty, "demo", "prj-test", entries, sum, false)
	clioutput.AssertDocumentInvariants(t, "ready", got)
	clioutput.AssertGolden(t, "ready", got)
}

func TestFormatPreflightFailureGolden(t *testing.T) {
	sty := styles.New(false)
	entries := []clioutput.HeaderEntry{
		{Key: "Provider", Value: "aws"},
	}
	cred := PreflightResult{
		Group:  preflightGroupAuthentication,
		Name:   "Credential Resolution",
		Status: "FAIL",
		Detail: "no credentials",
		Fix: cloudbootstrap.CredentialResolutionFix(sty, cloudbootstrap.SessionFailureContext{
			Command: "Preflight",
		}, errors.New("no credentials")),
	}
	got := formatPreflightFailureText(sty, "demo", "prj-test", entries, cred, false)
	clioutput.AssertDocumentInvariants(t, "not_ready", got)
	clioutput.AssertGolden(t, "not_ready", got)
}

func TestFormatPreflightIssuesWithFixesGolden(t *testing.T) {
	sty := styles.New(false)
	entries := []clioutput.HeaderEntry{
		{Key: "Provider", Value: "aws"},
		{Key: "Region", Value: "us-west-2"},
	}
	sum := &summary{
		Overall:     "ISSUES",
		FailedCount: 0,
		WarnCount:   2,
		Checks: []PreflightResult{
			{Group: preflightGroupAuthentication, Name: "Identity", Status: "OK", Detail: "sts:GetCallerIdentity"},
			{
				Group:  preflightGroupCloudBootstrap,
				Name:   "Operator Role Config",
				Status: "WARN",
				Detail: "plan lists roles not in bootstrap state",
				Fix:    "Run `lvx project bootstrap` with --operator-role or edit provider.aws.operator_roles.",
			},
			{
				Group:  preflightGroupCloudBootstrap,
				Name:   "Deploy Permissions",
				Status: "WARN",
				Detail: "missing s3:ListBucket on project bucket",
				Fix:    "Check the automation role permissions for the project bucket.",
			},
		},
	}
	got := formatPreflightSuccessText(sty, "demo", "prj-test", entries, sum, false)
	clioutput.AssertDocumentInvariants(t, "issues_with_fixes", got)
	clioutput.AssertGolden(t, "issues_with_fixes", got)
}

func TestFormatPreflightGroupedFailureGolden(t *testing.T) {
	sty := styles.New(false)
	entries := []clioutput.HeaderEntry{
		{Key: "Provider", Value: "aws"},
		{Key: "Region", Value: "us-west-2"},
		{Key: "Account", Value: "123"},
	}
	sum := &summary{
		Overall:     "ISSUES",
		FailedCount: 1,
		WarnCount:   0,
		Checks: []PreflightResult{
			{Group: preflightGroupAuthentication, Name: "Identity", Status: "OK", Detail: "sts:GetCallerIdentity"},
			{
				Group:  preflightGroupCloudBootstrap,
				Name:   "Deploy Permissions",
				Status: "FAIL",
				Detail: "missing s3:PutObject on project bucket",
				Fix:    "Check the automation role permissions for the project bucket.",
			},
		},
	}
	got := formatPreflightSuccessText(sty, "demo", "prj-test", entries, sum, false)
	clioutput.AssertDocumentInvariants(t, "grouped_failure", got)
	clioutput.AssertGolden(t, "grouped_failure", got)
}

func TestFormatPreflightSuccessOmitHeaderMatchesBodySplit(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)
	entries := []clioutput.HeaderEntry{
		{Key: "Provider", Value: "aws"},
		{Key: "Region", Value: "us-west-2"},
	}
	sum := &summary{
		Overall:     "READY",
		FailedCount: 0,
		WarnCount:   0,
		Checks: []PreflightResult{
			{Group: preflightGroupAuthentication, Name: "Identity", Status: "OK", Detail: "sts:GetCallerIdentity"},
		},
	}
	full := formatPreflightSuccessText(sty, "demo", "prj-test", entries, sum, false)
	header := preflightCommandHeader(sty, "demo", "prj-test", entries)
	body := formatPreflightSuccessText(sty, "demo", "prj-test", entries, sum, true)
	if strings.HasPrefix(body, "LVX Deploy Preflight") {
		t.Fatalf("body repeats header:\n%s", body)
	}
	if got, want := full, header+"\n\n"+body; got != want {
		t.Fatalf("full =\n%q\nwant\n%q", got, want)
	}
}
