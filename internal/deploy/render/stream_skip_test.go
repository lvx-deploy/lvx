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

package render

import (
	"bytes"
	"testing"

	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types/state"
)

func TestPrintStepEvent_SuppressesAuditSkip(t *testing.T) {
	r, buf := testRenderer(false)
	r.printStepEvent("", "aws.service.iam.create", "Create IAM role", state.StatusSkipped, deploymeta.StepSkipReasonAlreadyExists, "")
	if buf.Len() != 0 {
		t.Fatalf("expected no output for audit skip, got %q", buf.String())
	}
}

func TestPrintStepEvent_ShowsNonAuditSkip(t *testing.T) {
	r, buf := testRenderer(false)
	r.printStepEvent("", "custom", "Custom step", state.StatusSkipped, "waiting on dependency", "")
	if !bytes.Contains(buf.Bytes(), []byte("skipped")) {
		t.Fatalf("expected skip line, got %q", buf.String())
	}
}
