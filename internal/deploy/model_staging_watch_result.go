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

import "fmt"

// ModelStagingFailureError reports a terminal model-staging outcome after the
// reconciled state has been persisted. Cancellation is terminal failure for the
// active deploy even though a later deploy may retry it.
type ModelStagingFailureError struct {
	Failed int
}

// Error implements error.
func (e *ModelStagingFailureError) Error() string {
	if e == nil || e.Failed <= 1 {
		return "model staging failed"
	}
	return fmt.Sprintf("%d model staging tasks failed", e.Failed)
}

func (o *Orchestrator) persistModelStagingWatchFailure(failed int) error {
	if failed <= 0 {
		return nil
	}
	if o.renderer != nil {
		o.renderer.EndFailedDeployment()
	}
	if err := o.saveProjects(); err != nil {
		return fmt.Errorf("failed to persist model staging state: %w", err)
	}
	return &ModelStagingFailureError{Failed: failed}
}
