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
	"strings"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

// ServiceASGName returns the AWS Auto Scaling group name for a service, preferring
// the name recorded in deploy journal resources over the canonical name.
func ServiceASGName(projectID, serviceID string, journal *state.AWSDeployJournal) string {
	serviceID = strings.TrimSpace(serviceID)
	if serviceID == "" {
		return ""
	}
	if journal != nil && journal.Resources != nil {
		if r, ok := journal.Resources[types.ResourceKeyServiceASG]; ok {
			if name := strings.TrimSpace(r.Name); name != "" {
				return name
			}
			if name := strings.TrimSpace(r.ID); name != "" {
				return name
			}
		}
	}
	return defaults.ServiceAWSResourceName(projectID, serviceID)
}
