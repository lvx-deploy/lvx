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

package endpoint

import (
	"fmt"

	"lvx-deploy/internal/httprouting"
	"lvx-deploy/internal/types"
)

func validateUniqueRoute(project types.Project, hostname, pathPrefix, excludeID string) error {
	wantHost := NormalizeHostname(hostname)
	wantPath := httprouting.NormalizePathPrefix(pathPrefix)

	for _, existing := range project.Endpoints {
		if existing.ID == excludeID {
			continue
		}

		gotHost := NormalizeHostname(existing.Plan.Hostname)
		gotPath := httprouting.NormalizePathPrefix(existing.Plan.PathPrefix)
		if gotHost != wantHost || gotPath != wantPath {
			continue
		}

		if existing.Plan.Name != "" {
			return fmt.Errorf(
				"an endpoint with hostname %q and path prefix %q already exists (%s)",
				displayHostname(wantHost),
				wantPath,
				existing.Plan.Name,
			)
		}
		return fmt.Errorf(
			"an endpoint with hostname %q and path prefix %q already exists (%s)",
			displayHostname(wantHost),
			wantPath,
			existing.ID,
		)
	}

	return nil
}

func displayHostname(hostname string) string {
	if hostname == "" {
		return "(default)"
	}
	return hostname
}
