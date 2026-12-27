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
	"errors"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/deploy"
)

func TestDeploymentRunError_ImageBuildFailureIsAlreadyDisplayed(t *testing.T) {
	buildErr := &deploy.ImageBuildFailureError{Succeeded: 1, Failed: 1}
	err := deploymentRunError(buildErr)

	var displayed *clioutput.DisplayedError
	if !errors.As(err, &displayed) {
		t.Fatalf("error = %T, want DisplayedError", err)
	}
	var gotBuildErr *deploy.ImageBuildFailureError
	if !errors.As(err, &gotBuildErr) || gotBuildErr != buildErr {
		t.Fatalf("wrapped error does not preserve image build failure: %v", err)
	}
	if got := err.Error(); got != "deployment failed: 1 of 2 image builds failed" {
		t.Fatalf("Error() = %q", got)
	}
}

func TestDeploymentRunError_GenericFailureRemainsReportable(t *testing.T) {
	err := deploymentRunError(errors.New("network failed"))

	var displayed *clioutput.DisplayedError
	if errors.As(err, &displayed) {
		t.Fatalf("generic failure must not be marked displayed: %v", err)
	}
	if got := err.Error(); got != "deployment failed: network failed" {
		t.Fatalf("Error() = %q", got)
	}
}
