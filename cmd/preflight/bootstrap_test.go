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
	"context"
	"strings"
	"testing"

	"lvx-deploy/internal/cloudbootstrap"
)

func TestBootstrapPreflightJobs_OutdatedTemplate(t *testing.T) {
	t.Parallel()

	pc := preflightContext{
		Binding: cloudbootstrap.BootstrapBinding{
			AccountID:                 "111122223333",
			AutomationRoleARN:         "arn:aws:iam::111122223333:role/LvxDeployAutomationRole-prj-test1234",
			SessionRoleARN:            "arn:aws:iam::111122223333:role/LvxDeploySessionRole-prj-test1234",
			SessionInstanceProfileARN: "arn:aws:iam::111122223333:instance-profile/LvxDeploySessionProfile-prj-test1234",
			BootstrapStackName:        "lvx-prj-test1234-bootstrap",
			TemplateVersion:           "0",
		},
	}
	jobs := buildAWSPreflightJobs(pc, awsPreflightDeps{accountID: "111122223333"}, nil)

	var templateResult PreflightResult
	for _, job := range jobs {
		if job.name == "Cloud bootstrap template" {
			templateResult = job.fn(context.Background())
			break
		}
	}
	if templateResult.Status != "WARN" {
		t.Fatalf("status = %q, want WARN", templateResult.Status)
	}
	if !strings.Contains(templateResult.Fix, "lvx project bootstrap") {
		t.Fatalf("fix = %q", templateResult.Fix)
	}
}

func TestBootstrapPreflightJobs_OutdatedTemplateFailsWhenDeployPending(t *testing.T) {
	t.Parallel()

	pc := preflightContext{
		HasPendingDeployWork: true,
		Binding: cloudbootstrap.BootstrapBinding{
			AccountID:         "111122223333",
			AutomationRoleARN: "arn:aws:iam::111122223333:role/LvxDeployAutomationRole-prj-test1234",
			TemplateVersion:   "0",
		},
	}
	jobs := buildAWSPreflightJobs(pc, awsPreflightDeps{accountID: "111122223333"}, nil)

	var templateResult PreflightResult
	for _, job := range jobs {
		if job.name == "Cloud bootstrap template" {
			templateResult = job.fn(context.Background())
			break
		}
	}
	if templateResult.Status != "FAIL" {
		t.Fatalf("status = %q, want FAIL", templateResult.Status)
	}
	if !strings.Contains(templateResult.Fix, "lvx project bootstrap") {
		t.Fatalf("fix = %q, want bootstrap hint", templateResult.Fix)
	}
}

func TestBootstrapPreflightJobs_IncompleteBinding(t *testing.T) {
	t.Parallel()

	pc := preflightContext{
		Binding: cloudbootstrap.BootstrapBinding{
			AccountID:         "111122223333",
			AutomationRoleARN: "arn:aws:iam::111122223333:role/LvxDeployAutomationRole-prj-test1234",
		},
	}
	jobs := buildAWSPreflightJobs(pc, awsPreflightDeps{accountID: "111122223333"}, nil)

	var bootstrappingResult PreflightResult
	for _, job := range jobs {
		if job.name == "Cloud provider account bootstrapping" {
			bootstrappingResult = job.fn(context.Background())
			break
		}
	}
	if bootstrappingResult.Status != "WARN" {
		t.Fatalf("status = %q, want WARN", bootstrappingResult.Status)
	}
}
