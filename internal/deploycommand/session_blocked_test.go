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
)

func TestFormatDeploySessionBlockedDocumentGolden(t *testing.T) {
	sty := styles.New(false)
	got := FormatDeploySessionBlockedDocument(sty, inflight.Report{
		ImageBuilds: []inflight.Item{{Kind: inflight.KindImageBuild, ID: "img-1", Name: "tiny", HasWorker: true}},
	})
	for _, want := range []string{
		"Deployment already in progress",
		"Image build: tiny (img-1)",
		"lvx staging cancel",
		"`--yes` does not bypass",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	clioutput.AssertDocumentInvariants(t, "deploy_session_blocked", got)
	clioutput.AssertGolden(t, "deploy_session_blocked", got)
}

func TestFormatDeploySessionBlockedDocument_NoWorker(t *testing.T) {
	sty := styles.New(false)
	got := FormatDeploySessionBlockedDocument(sty, inflight.Report{
		ImageBuilds: []inflight.Item{{Kind: inflight.KindImageBuild, ID: "img-1", Name: "tiny"}},
	})
	for _, want := range []string{
		"No worker is running for these image builds.",
		"lvx staging cancel --image",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "stop workers") {
		t.Fatalf("no-worker block should not mention stopping workers:\n%s", got)
	}
}
