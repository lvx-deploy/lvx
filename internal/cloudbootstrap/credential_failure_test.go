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

package cloudbootstrap

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

func TestCredentialResolutionDetail_SSOExpired(t *testing.T) {
	t.Parallel()
	inner := errors.New("unable to refresh SSO token, operation error SSO OIDC: CreateToken, InvalidGrantException")
	err := fmt.Errorf("no AWS credentials resolved: failed to refresh cached credentials, refresh cached SSO token failed, %w", inner)
	got := CredentialResolutionDetail(err)
	if got != "AWS SSO session expired or not logged in" {
		t.Fatalf("detail = %q", got)
	}
}

func TestIsCredentialResolutionError_OrphanScanMessage(t *testing.T) {
	t.Parallel()
	err := fmt.Errorf("no AWS credentials resolved (region=us-west-2): run `aws sso login`: %w", errors.New("ExpiredToken"))
	if !IsCredentialResolutionError(err) {
		t.Fatal("expected credential resolution error")
	}
}

func TestWriteSessionFailure_AuditSSO(t *testing.T) {
	t.Parallel()
	p := clioutput.NewMockPresenter()
	sty := styles.New(false)
	inner := errors.New("unable to refresh SSO token, InvalidGrantException")
	err := fmt.Errorf("no AWS credentials resolved: %w", inner)

	ctx := SessionFailureContext{
		Command:     "Audit",
		ProjectName: "demo",
		ProjectID:   "prj-test",
		Region:      "us-west-2",
		Profile:     "my-sso",
	}
	if !WriteSessionFailure(p, sty, ctx, err) {
		t.Fatal("expected handled")
	}
	out := strings.Join(p.Writes, "")
	for _, want := range []string{
		"LVX Deploy Audit",
		"demo (prj-test)",
		"Credential Resolution",
		"AWS SSO session expired or not logged in",
		"aws sso login --profile my-sso",
		"To use a different profile, set .lvx-deploy/local.yaml or AWS_PROFILE.",
		"Result: FAILED",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
	for _, omit := range []string{"RequestID:", "InvalidGrantException", "CreateToken", "bound to AWS account"} {
		if strings.Contains(out, omit) {
			t.Fatalf("output should not contain %q:\n%s", omit, out)
		}
	}
}

func TestWriteSessionFailure_PreflightResultLabel(t *testing.T) {
	t.Parallel()
	p := clioutput.NewMockPresenter()
	sty := styles.New(false)
	err := fmt.Errorf("no AWS credentials resolved: %w", errors.New("no credentials"))

	ctx := SessionFailureContext{Command: "Preflight", PreflightStyle: true}
	if !WriteSessionFailure(p, sty, ctx, err) {
		t.Fatal("expected handled")
	}
	out := strings.Join(p.Writes, "")
	if !strings.Contains(out, "NOT READY") {
		t.Fatalf("expected preflight result label, got:\n%s", out)
	}
	for _, want := range []string{
		"LVX Deploy resolves AWS profiles",
		"Then log in:",
		"<profile-name>",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing fix %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "bound to AWS account") {
		t.Fatalf("preflight credential fix should not mention bound account without state, got:\n%s", out)
	}
}

func TestCredentialResolutionFix_SSOProfile(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)
	inner := errors.New("unable to refresh SSO token, operation error SSO OIDC: CreateToken, InvalidGrantException")
	err := fmt.Errorf("no AWS credentials resolved: failed to refresh cached credentials, refresh cached SSO token failed, %w", inner)
	ctx := SessionFailureContext{Profile: "qualification-test"}
	got := CredentialResolutionFix(sty, ctx, err)
	for _, want := range []string{
		"aws sso login --profile qualification-test",
		"To use a different profile, set .lvx-deploy/local.yaml or AWS_PROFILE.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	for _, omit := range []string{"resolves AWS profiles", "Or run", "bound to AWS account"} {
		if strings.Contains(got, omit) {
			t.Fatalf("should not contain %q in:\n%s", omit, got)
		}
	}
}

func TestCredentialResolutionFix_SSOProfileBoundAccount(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)
	inner := errors.New("unable to refresh SSO token, InvalidGrantException")
	err := fmt.Errorf("no AWS credentials resolved: %w", inner)
	ctx := SessionFailureContext{Profile: "qualification-test", Account: "111122223333"}
	got := CredentialResolutionFix(sty, ctx, err)
	for _, want := range []string{
		"aws sso login --profile qualification-test",
		"This project is bound to AWS account 111122223333.",
		"This project uses profile qualification-test. To use a different profile it must also belong to the same account.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	for _, omit := range []string{"To use a different profile, set .lvx-deploy", "resolves AWS profiles"} {
		if strings.Contains(got, omit) {
			t.Fatalf("should not contain %q in:\n%s", omit, got)
		}
	}
}

func TestCredentialResolutionFix_NoProfile(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)
	got := CredentialResolutionFix(sty, SessionFailureContext{}, errors.New("no credentials"))
	for _, want := range []string{
		"resolves AWS profiles",
		"Then log in:",
		"<profile-name>",
		"`lvx project edit --aws-profile <profile-name>`",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	for _, omit := range []string{"already using", "bound to AWS account"} {
		if strings.Contains(got, omit) {
			t.Fatalf("should not contain %q in:\n%s", omit, got)
		}
	}
}

func TestCredentialResolutionFix_NoProfileBoundAccount(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)
	ctx := SessionFailureContext{Account: "111122223333"}
	got := CredentialResolutionFix(sty, ctx, errors.New("no credentials"))
	for _, want := range []string{
		"Then log in:",
		"This project is bound to AWS account 111122223333. The profile must reach that account.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestCredentialResolutionFix_BootstrapCommand(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)
	ctx := SessionFailureContext{Command: "Bootstrap", Profile: "my-profile"}
	got := CredentialResolutionFix(sty, ctx, errors.New("no credentials"))
	if !strings.Contains(got, "`lvx project bootstrap --aws-profile my-profile`") {
		t.Fatalf("expected bootstrap edit hint, got:\n%s", got)
	}
	if strings.Contains(got, "lvx project edit") {
		t.Fatalf("should not suggest project edit, got:\n%s", got)
	}
}

func TestCredentialResolutionFix_ExpiredTokenProfile(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)
	err := fmt.Errorf("no AWS credentials resolved: %w", errors.New("ExpiredToken: The security token included in the request is expired"))
	ctx := SessionFailureContext{Profile: "qualification-test"}
	got := CredentialResolutionFix(sty, ctx, err)
	for _, want := range []string{"Refresh the credentials for profile qualification-test."} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	for _, omit := range []string{"resolves AWS profiles", "Then log in", "bound to AWS account"} {
		if strings.Contains(got, omit) {
			t.Fatalf("should not contain %q in:\n%s", omit, got)
		}
	}
}

func TestCredentialResolutionFix_ExpiredTokenProfileBoundAccount(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)
	err := fmt.Errorf("no AWS credentials resolved: %w", errors.New("ExpiredToken: The security token included in the request is expired"))
	ctx := SessionFailureContext{Profile: "qualification-test", Account: "111122223333"}
	got := CredentialResolutionFix(sty, ctx, err)
	for _, want := range []string{
		"Refresh the credentials for profile qualification-test.",
		"The profile must reach that account.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestCredentialResolutionFix_ExpiredTokenNoProfile(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)
	err := fmt.Errorf("no AWS credentials resolved: %w", errors.New("ExpiredToken: The security token included in the request is expired"))
	got := CredentialResolutionFix(sty, SessionFailureContext{}, err)
	for _, want := range []string{
		"Refresh the AWS credentials in your environment.",
		"<profile-name>",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	for _, omit := range []string{"bound to AWS account"} {
		if strings.Contains(got, omit) {
			t.Fatalf("should not contain %q in:\n%s", omit, got)
		}
	}
}

func TestFormatCredentialResolutionFailure_HeaderAlreadyShown(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)
	err := errors.New("no AWS credentials resolved")
	withHeader := SessionFailureContext{Command: "Plan", ProjectName: "demo", ProjectID: "prj-test"}
	withoutHeader := withHeader
	withoutHeader.HeaderAlreadyShown = true

	full := FormatCredentialResolutionFailure(sty, withHeader, err)
	trimmed := FormatCredentialResolutionFailure(sty, withoutHeader, err)

	if !strings.HasPrefix(full, "LVX Deploy Plan") {
		t.Fatalf("expected command header in full doc:\n%s", full)
	}
	if strings.Contains(trimmed, "LVX Deploy Plan") {
		t.Fatalf("header must be omitted when already shown:\n%s", trimmed)
	}
	if !strings.Contains(trimmed, "Credential Resolution") {
		t.Fatalf("expected check body in trimmed doc:\n%s", trimmed)
	}
}
