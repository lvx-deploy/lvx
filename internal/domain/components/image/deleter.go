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

package image

import (
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

type deleter struct{}

func (d *deleter) CanDelete(img *plan.Image, proj types.Project) (bool, string, int) {

	usedByServices := command.BlockingDependentCount(proj.Services,
		func(s types.Service) bool { return s.Plan.ImageID == img.ID },
		func(s types.Service) common.Action { return s.OnDeploy },
	)
	if usedByServices > 0 {
		return false, "has dependent components", usedByServices
	}

	return true, "", 0
}
