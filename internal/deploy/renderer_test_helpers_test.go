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

package deploy

import (
	"lvx-deploy/internal/deploy/deployment"
	"strings"
	"testing"
	"time"
)

func fixedWatchTime() time.Time {
	return time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
}

func requireContainsAll(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n---\n%s", want, out)
		}
	}
}

func requireContainsNone(t *testing.T, out string, banned ...string) {
	t.Helper()
	for _, b := range banned {
		if strings.Contains(out, b) {
			t.Errorf("unexpected %q\n---\n%s", b, out)
		}
	}
}

func sampleBootstrapStatuses() []deployment.ServiceBootstrapStatus {
	return []deployment.ServiceBootstrapStatus{
		{ServiceID: "a", ServiceName: "srv-a", Ready: false, Healthy: 0, Total: 1, Summary: "waiting"},
		{ServiceID: "b", ServiceName: "srv-b", Ready: true, Healthy: 1, Total: 1},
	}
}

func sampleASGDeleteStatuses() []deployment.ServiceASGDeletionStatus {
	return []deployment.ServiceASGDeletionStatus{
		{ServiceID: "a", ServiceName: "srv-a", Gone: false, Instances: 1, Summary: "1 instance(s) terminating"},
		{ServiceID: "b", ServiceName: "srv-b", Gone: true, Summary: "deleted"},
	}
}

func withBootstrapThresholds(t *testing.T, unused, failed, repl time.Duration, fn func()) {
	t.Helper()
	origUnused := serviceBootstrapUnusedFailAfter
	origFailed := serviceBootstrapFailedHealthFailAfter
	origRepl := serviceBootstrapReplacementFailedHealthFailAfter
	serviceBootstrapUnusedFailAfter = unused
	serviceBootstrapFailedHealthFailAfter = failed
	serviceBootstrapReplacementFailedHealthFailAfter = repl
	t.Cleanup(func() {
		serviceBootstrapUnusedFailAfter = origUnused
		serviceBootstrapFailedHealthFailAfter = origFailed
		serviceBootstrapReplacementFailedHealthFailAfter = origRepl
	})
	fn()
}
