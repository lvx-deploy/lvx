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

package service

import (
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

type deleter struct{}

func (d *deleter) CanDelete(service *types.Service, proj types.Project) (bool, string, int) {

	usedByEndpoints := command.BlockingDependentCount(proj.Endpoints,
		func(e types.Endpoint) bool { return e.Plan.ServiceID == service.ID },
		func(e types.Endpoint) common.Action { return e.OnDeploy },
	)
	if usedByEndpoints > 0 {
		return false, "has dependent components", usedByEndpoints
	}

	return true, "", 0
}
