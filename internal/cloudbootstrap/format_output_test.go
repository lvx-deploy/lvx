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
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/types/state"
)

func testBootstrapProviderAWS() *state.ProviderAWS {
	return &state.ProviderAWS{
		Region:                    "us-west-2",
		AccountID:                 "123456789012",
		BootstrapStackName:        "LvxDeployBootstrap-prj-test",
		BootstrapTemplateVersion:  "21",
		AutomationRoleARN:         "arn:aws:iam::123456789012:role/LvxDeployAutomationRole-prj-test",
		OperatorRoleARNs:          []string{"arn:aws:iam::123456789012:role/TeamOperator"},
		SessionRoleARN:            "arn:aws:iam::123456789012:role/LvxDeploySessionRole-prj-test",
		SessionInstanceProfileARN: "arn:aws:iam::123456789012:instance-profile/LvxDeploySessionProfile-prj-test",
	}
}

func TestFormatBootstrapSuccessResult_IdempotentNoStateDiff(t *testing.T) {
	sty := styles.New(false)
	aws := testBootstrapProviderAWS()
	got := FormatBootstrapSuccessResult(sty, Result{
		AccountID: aws.AccountID,
		Outcome:   OutcomeAlreadyBound,
	})
	if strings.Contains(got, "+ provider:") || strings.Contains(got, "- provider:") || strings.Contains(got, "~ ") {
		t.Fatalf("idempotent bootstrap should omit state diff, got:\n%s", got)
	}
	if strings.Contains(got, "lvx-state.yaml") {
		t.Fatalf("idempotent bootstrap should omit state file line, got:\n%s", got)
	}
}

func TestFormatBootstrapSuccessResult_StateUpdateDiff(t *testing.T) {
	sty := styles.New(false)
	beforeAWS := testBootstrapProviderAWS()
	beforeAWS.BootstrapTemplateVersion = "20"
	afterAWS := testBootstrapProviderAWS()
	got := FormatBootstrapSuccessResult(sty, Result{
		AccountID:           afterAWS.AccountID,
		Outcome:             OutcomeAlreadyBound,
		StateWritten:        true,
		StateProviderBefore: BootstrapStateProviderSnippet(beforeAWS),
		StateProviderAfter:  BootstrapStateProviderSnippet(afterAWS),
	})
	if !strings.Contains(got, "lvx-state.yaml updated") {
		t.Fatalf("expected updated line, got:\n%s", got)
	}
	if !strings.Contains(got, "bootstrap_template_version:") {
		t.Fatalf("expected template version change in diff, got:\n%s", got)
	}
}

func TestFormatBootstrapSuccessResultGolden(t *testing.T) {
	sty := styles.New(false)
	aws := testBootstrapProviderAWS()
	got := FormatBootstrapSuccessResult(sty, Result{
		AccountID:          "123456789012",
		BootstrapStackName: "LvxDeployBootstrap-prj-test",
		AutomationRoleARN:  aws.AutomationRoleARN,
		SessionRoleARN:     aws.SessionRoleARN,
		OperatorRoleARNs:   aws.OperatorRoleARNs,
		Outcome:            OutcomeNewlyBound,
		StateWritten:       true,
		StateCreated:       true,
		StateProviderAfter: BootstrapStateProviderSnippet(aws),
	})
	clioutput.AssertDocumentInvariants(t, "bootstrap_success_result", got)
	clioutput.AssertGolden(t, "bootstrap_success_result", got)
}

func TestFormatCredentialResolutionFailureGolden(t *testing.T) {
	sty := styles.New(false)
	err := fmt.Errorf("no AWS credentials resolved: %w", errors.New("no credentials"))
	ctx := SessionFailureContext{
		Command:     "Audit",
		ProjectName: "demo",
		ProjectID:   "prj-test",
		Region:      "us-west-2",
		Profile:     "my-profile",
	}
	got := FormatCredentialResolutionFailure(sty, ctx, err)
	clioutput.AssertDocumentInvariants(t, "credential_resolution_failure", got)
	clioutput.AssertGolden(t, "credential_resolution_failure", got)
}

func TestFormatNotBootstrappedTextGolden(t *testing.T) {
	sty := styles.New(false)
	got := FormatNotBootstrappedText(sty)
	clioutput.AssertDocumentInvariants(t, "guard_not_bootstrapped", got)
	clioutput.AssertGolden(t, "guard_not_bootstrapped", got)
}

func TestFormatAccountMismatchTextGolden(t *testing.T) {
	sty := styles.New(false)
	got := FormatAccountMismatchText(sty, "111122223333", "999988887777")
	clioutput.AssertDocumentInvariants(t, "guard_account_mismatch", got)
	clioutput.AssertGolden(t, "guard_account_mismatch", got)
}

func TestBootstrapProgressStreamTailGolden(t *testing.T) {
	t.Parallel()

	var progress bytes.Buffer
	fixed := time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)
	sty := styles.New(false)
	p := NewProgressWithWriter(&progress, sty)
	p.clock = func() time.Time { return fixed }
	WriteBootstrapCommandHeaderToWriter(&progress, sty, SessionFailureContext{
		ProjectName: "demo",
		ProjectID:   "prj-test1234",
		Region:      "us-west-2",
		Account:     "111122223333",
	})
	p.Begin("demo", "prj-test1234", "us-west-2", "111122223333")
	p.Section("Provisioning bootstrap IAM")
	p.StepRunning("Create bootstrap IAM stack")
	p.clock = func() time.Time { return fixed.Add(1500 * time.Millisecond) }
	p.StepSuccess("Create bootstrap IAM stack")

	aws := testBootstrapProviderAWS()
	aws.Region = "us-west-2"
	aws.AccountID = "111122223333"
	aws.BootstrapStackName = "LvxDeployBootstrap-prj-test1234"
	aws.AutomationRoleARN = "arn:aws:iam::111122223333:role/LvxDeployAutomationRole-prj-test1234"
	aws.SessionRoleARN = "arn:aws:iam::111122223333:role/LvxDeploySessionRole-prj-test1234"
	aws.OperatorRoleARNs = []string{"arn:aws:iam::111122223333:role/TeamOperator"}
	aws.SessionInstanceProfileARN = "arn:aws:iam::111122223333:instance-profile/LvxDeploySessionProfile-prj-test1234"
	footer := FormatBootstrapSuccessResult(sty, Result{
		AccountID:          "111122223333",
		BootstrapStackName: aws.BootstrapStackName,
		AutomationRoleARN:  aws.AutomationRoleARN,
		SessionRoleARN:     aws.SessionRoleARN,
		OperatorRoleARNs:   aws.OperatorRoleARNs,
		Outcome:            OutcomeNewlyBound,
		StateWritten:       true,
		StateCreated:       true,
		StateProviderAfter: BootstrapStateProviderSnippet(aws),
	})
	_ = p.stream.Block(footer)
	got := progress.String()
	clioutput.AssertDocumentInvariants(t, "bootstrap_progress_stream_tail", got)
	clioutput.AssertGolden(t, "bootstrap_progress_stream_tail", got)
}

func TestFormatBootstrapOperatorRoleFailureGolden(t *testing.T) {
	sty := styles.New(false)
	err := fmt.Errorf("operator role %w", ErrInvalidBootstrapPrincipal)
	fix := "Set shared team IAM roles with --operator-role (repeatable) or provider.aws.operator_roles in lvx-plan.yaml\n" +
		"(IAM role ARNs, not assumed-role session ARNs)."
	got := FormatBootstrapOperatorRoleFailure(sty, err, fix)
	clioutput.AssertDocumentInvariants(t, "bootstrap_operator_role_failure", got)
	clioutput.AssertGolden(t, "bootstrap_operator_role_failure", got)
}
