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
	"lvx-deploy/internal/deploy/deployment"
	"strings"
	"testing"

	"lvx-deploy/internal/types/common"
)

func TestRenderer_ConsecutivePhaseHeadings_SingleBlankBetween(t *testing.T) {
	r, buf := testRenderer(false)
	r.OnDeploymentStart()
	r.OnNetworkEdgeStart(common.ActionCreate)
	r.OnAuthManifestSync(1)
	r.OnAuthManifestSyncComplete()
	r.OnServiceDeployStart("tiny-s", "srv-test", common.ActionCreate)

	out := buf.String()
	if idx := strings.Index(out, "Syncing 1 Service Auth Manifest"); idx < 0 {
		t.Fatalf("missing auth sync heading:\n%s", out)
	} else {
		after := out[idx+len("Syncing 1 Service Auth Manifest"):]
		if strings.HasPrefix(after, "\n\n\n") {
			t.Fatalf("expected at most one blank line after auth sync heading, got extra newlines:\n%q", after[:min(8, len(after))])
		}
	}
	if strings.Contains(out, "Syncing 1 Service Auth Manifest\n\n\nDeploying Service") {
		t.Fatalf("double blank between auth sync and service heading:\n%s", out)
	}
}

func TestRenderer_WatchFooterLayoutSpacing(t *testing.T) {
	r, buf := testRenderer(false)
	defer r.endDeployFooter()
	r.deployStartedAt = r.now()
	r.deployFooterActive = true
	r.startWatch(watchFooterBootstrap, "Press [enter] to detach", "extra hint")
	r.deferWatchFooterRedraw = false
	r.redrawDeployFooter()

	out := buf.String()
	if !strings.Contains(out, "\n0s elapsed\n\n(ℹ) Press [enter] to detach") {
		t.Fatalf("expected blank line before timer and before hints:\n%s", out)
	}
}

func TestRenderer_EndpointSuccess_HTTPHintBeforeFooter(t *testing.T) {
	r, buf := testRenderer(false)
	r.Header()
	r.OnEndpointDeployStart("tiny_e", "ept-test", common.ActionCreate)
	r.OnEndpointDeploySuccess("tiny_e", deployment.EndpointDeploySuccessInfo{BaseURL: "http://example.com"}, common.ActionCreate)

	out := buf.String()
	successIdx := strings.Index(out, "Endpoint tiny_e deployed")
	hintIdx := strings.Index(out, "This endpoint uses HTTP")
	if successIdx < 0 || hintIdx < 0 || hintIdx <= successIdx {
		t.Fatalf("missing success or hint:\n%s", out)
	}
	between := out[successIdx:hintIdx]
	if strings.Contains(between, "elapsed") {
		t.Fatalf("footer should not appear between endpoint success and follow-up hints:\n%s", out)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
