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

package project

import (
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/id"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/version"
	"time"
)

// Creator handles project creation
type Creator struct{}

// CreateNew creates a new plan project with the given name, description, region, and optional AWS profile.
// If cidr or zoneCount are provided, a network config is included.
func (c *Creator) CreateNew(name, desc, region, awsProfile string, operatorRoles []string, cidr string, zoneCount int) plan.Project {
	project := plan.Project{
		ID:   id.NewProjectID(),
		Name: name,
		Desc: desc,

		Provider: plan.Provider{
			AWS: &plan.ProviderAWS{
				Region:        region,
				Profile:       awsProfile,
				OperatorRoles: cloudbootstrap.NormalizeOperatorRoleARNs(operatorRoles),
			},
		},

		Credentials: plan.DefaultCredentials(),

		Meta: common.ProjectMeta{
			CreatedAt: time.Now().UTC(),
			CLIVer:    version.CurrentCLIVer,
		},
	}

	project.Network = plan.DefaultNetwork(cidr, zoneCount)

	return project
}
