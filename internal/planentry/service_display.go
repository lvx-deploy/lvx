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

package planentry

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/types"
)

// ServiceIDLabelFunc returns a labeler for plan-entry diffs: "name (id)" when the
// service is known, otherwise the raw ID.
func ServiceIDLabelFunc(services []types.Service) func(string) string {
	byID := make(map[string]types.Service, len(services))
	for _, srv := range services {
		if srv.ID != "" {
			byID[srv.ID] = srv
		}
	}
	return func(serviceID string) string {
		serviceID = strings.TrimSpace(serviceID)
		if serviceID == "" {
			return ""
		}
		srv, ok := byID[serviceID]
		if !ok {
			return serviceID
		}
		return formatServiceDisplayRef(srv.DisplayName(), srv.ID)
	}
}

func formatServiceDisplayRef(name, id string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return id
	}
	if id == "" {
		return name
	}
	return fmt.Sprintf("%s (%s)", name, id)
}
