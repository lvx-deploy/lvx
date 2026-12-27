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

package snapshot

import (
	"strings"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// serviceHasHTTPListenerRouting reports whether a plain HTTP endpoint already routes to the service.
func serviceHasHTTPListenerRouting(project *types.Project, serviceID string) bool {
	if project == nil || serviceID == "" {
		return false
	}
	for _, ept := range project.Endpoints {
		if ept.OnDeploy == common.ActionDelete {
			continue
		}
		if ept.Plan.ServiceID != serviceID {
			continue
		}
		if strings.TrimSpace(ept.Plan.Hostname) != "" {
			continue
		}
		if ept.State.AWS != nil && ept.State.AWS.ListenerRuleARN != "" {
			return true
		}
	}
	return false
}
