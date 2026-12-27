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
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/types/common"
)

func TestStyleTaskStatus(t *testing.T) {
	plain := styles.New(false)
	if got := StyleTaskStatus(plain, common.StagingTaskStatusRunning); got != "RUNNING" {
		t.Fatalf("disabled: got %q", got)
	}
	if got := StyleTaskStatus(nil, common.StagingTaskStatusFailed); got != "FAILED" {
		t.Fatalf("nil styles: got %q", got)
	}

	colored := styles.New(true)
	got := StyleTaskStatus(colored, common.StagingTaskStatusSucceeded)
	if got == "SUCCEEDED" || !strings.Contains(got, "SUCCEEDED") {
		t.Fatalf("enabled should style SUCCEEDED, got %q", got)
	}
}

func TestStyleWorkerStatus(t *testing.T) {
	plain := styles.New(false)
	if got := StyleWorkerStatus(plain, common.StagingWorkerStatusRunning); got != "RUNNING" {
		t.Fatalf("disabled: got %q", got)
	}
	colored := styles.New(true)
	got := StyleWorkerStatus(colored, common.StagingWorkerStatusError)
	if got == "ERROR" || !strings.Contains(got, "ERROR") {
		t.Fatalf("enabled should style ERROR, got %q", got)
	}
}

func TestBoldHeadingAndWarnLine(t *testing.T) {
	plain := styles.New(false)
	if got := BoldHeading(plain, "  Model Staging"); got != "  Model Staging" {
		t.Fatalf("BoldHeading plain: %q", got)
	}
	if got := DeploySubphaseHeading(plain, "Starting service"); got != "Starting service" {
		t.Fatalf("DeploySubphaseHeading plain: %q", got)
	}
	if got := DeployPhaseHeading(plain, "Deploying network edge"); got != "Deploying network edge" {
		t.Fatalf("DeployPhaseHeading plain: %q", got)
	}
	if got := WarnLine(plain, "[!] warn"); got != "[!] warn" {
		t.Fatalf("WarnLine plain: %q", got)
	}
	if got := ErrorLine(plain, "boom"); got != "boom" {
		t.Fatalf("ErrorLine plain: %q", got)
	}
	if got := SuccessLine(plain, "ok"); got != "ok" {
		t.Fatalf("SuccessLine plain: %q", got)
	}
	if got := InfoLine(plain, "info"); got != "info" {
		t.Fatalf("InfoLine plain: %q", got)
	}
	if got := ActivityLine(plain, "Resolving model x"+ProgressEllipsis); got != "Resolving model x"+ProgressEllipsis {
		t.Fatalf("ActivityLine plain: %q", got)
	}

	colored := styles.New(true)
	if got := SuccessLine(colored, "ok"); got == "ok" || !strings.Contains(got, "ok") {
		t.Fatalf("SuccessLine enabled: %q", got)
	}
	if got := InfoLine(colored, "info"); got == "info" || !strings.Contains(got, "info") {
		t.Fatalf("InfoLine enabled: %q", got)
	}
	resolving := "Resolving" + ProgressEllipsis
	if got := ActivityLine(colored, resolving); got == resolving || !strings.Contains(got, "Resolving") {
		t.Fatalf("ActivityLine enabled: %q", got)
	}
	if got := ActivityLine(colored, resolving); got == InfoLine(colored, resolving) {
		t.Fatalf("ActivityLine should differ from InfoLine when styled")
	}
	if got := BoldInfoLine(plain, "Deploying service: api"); got != "Deploying service: api" {
		t.Fatalf("BoldInfoLine plain: %q", got)
	}
	info := InfoLine(colored, "Waiting")
	bi := BoldInfoLine(colored, "Deploying")
	if info == bi || info == "Waiting" || bi == "Deploying" {
		t.Fatalf("InfoLine and BoldInfoLine should differ when styled: info=%q bi=%q", info, bi)
	}
}
