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

package staging

import (
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/types/common"
)

func TestFormatCancelResultsPartialGolden(t *testing.T) {
	sty := styles.New(false)
	got := FormatCancelResults(sty, &deploy.StagingCancelResult{
		Outcomes: []deploy.StagingCancelOutcome{
			{
				Kind:    common.ComponentKindModel,
				AssetID: "mdl-abc",
				Result:  deploy.StagingCancelOutcomeCancelled,
			},
			{
				Kind:    common.ComponentKindImage,
				AssetID: "img-xyz",
				Result:  deploy.StagingCancelOutcomeSkipped,
				Message: "already complete",
			},
		},
		TerminatedInstances: []string{"i-worker1"},
	}, assetNames{
		models: map[string]string{"mdl-abc": "tiny-llm"},
		images: map[string]string{"img-xyz": "bundle-a"},
	})
	clioutput.AssertGolden(t, "cancel_partial", got)
}
