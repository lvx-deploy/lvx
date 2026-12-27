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

package plan

import (
	"lvx-deploy/internal/types"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func findStateImage(project *types.Project, imageID string) (state.Image, bool) {
	if project == nil {
		return state.Image{}, false
	}
	for _, si := range project.Assets.StateImages {
		if si.ID == imageID {
			return si, true
		}
	}
	return state.Image{}, false
}

func imageEntryBeforeRebuild(planImg plantypes.Image, si state.Image) plantypes.Image {
	before := planImg
	if before.Resolved == nil {
		before.Resolved = &plantypes.ImageResolution{}
	} else {
		resolved := *before.Resolved
		before.Resolved = &resolved
	}
	before.Resolved.Fingerprint = si.Build.Destination.Fingerprint
	before.OnDeploy = ""
	return before
}

func imageFingerprintRebuildPending(planImg plantypes.Image, si state.Image) bool {
	return si.Status == state.ImageStatusReady &&
		planImg.Resolved != nil &&
		si.Build.Destination.Fingerprint != "" &&
		planImg.Resolved.Fingerprint != si.Build.Destination.Fingerprint
}
