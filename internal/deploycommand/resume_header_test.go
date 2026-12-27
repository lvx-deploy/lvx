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

package deploycommand

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/planner"
)

func TestFormatDeployResumeDocument(t *testing.T) {
	sty := styles.New(false)
	doc := FormatDeployResumeDocument(sty, "demo", "prj-test", []clioutput.HeaderEntry{
		{Key: "Provider", Value: "AWS"},
		{Key: "Region", Value: "us-east-1"},
	}, inflight.Report{
		ImageBuilds:      []inflight.Item{{Kind: inflight.KindImageBuild, ID: "img-1", Name: "tiny"}},
		ServicesDeleting: []inflight.Item{{Kind: inflight.KindServiceDelete, ID: "srv-1", Name: "old-api"}},
	})
	for _, want := range []string{
		"LVX Deploy",
		"demo (prj-test)",
		"Resuming In-flight Deployment Watch",
		"Image build: tiny (img-1)",
		"Service deletion: old-api (srv-1)",
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("missing %q in:\n%s", want, doc)
		}
	}
	if strings.Contains(doc, "LVX Deploy Deploy") {
		t.Fatalf("unexpected duplicate command title:\n%s", doc)
	}
	if !strings.Contains(doc, "Service deletion: old-api (srv-1)\n\n") {
		t.Fatalf("expected blank line after in-flight list:\n%q", doc)
	}
	clioutput.AssertDocumentInvariants(t, "deploy_resume_document", doc)
	clioutput.AssertGolden(t, "deploy_resume_document", doc)
}

func TestResolveDeploySession_ResumeWhenInFlightOnly(t *testing.T) {
	inFlight := inflight.Report{
		ImageBuilds: []inflight.Item{{ID: "img-1"}},
	}
	execPlan := &planner.ExecutionPlan{
		Operations: []planner.Operation{},
	}
	s := resolveDeploySession(execPlan, inFlight, nil)
	if s.Kind != inflight.SessionResume || !s.ShouldDeploy || s.ShowPlan {
		t.Fatalf("session = %+v", s)
	}
}
