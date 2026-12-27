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

package inflight

import "fmt"

// InProgressLines returns human-readable lines describing active deploy work.
func (r Report) InProgressLines() []string {
	var lines []string
	for _, item := range r.ImageBuilds {
		lines = append(lines, fmt.Sprintf("Image build: %s", item.Label()))
	}
	for _, item := range r.ModelStaging {
		lines = append(lines, fmt.Sprintf("Model staging: %s", item.Label()))
	}
	if r.ModelStagingWorkers && len(r.ModelStaging) == 0 {
		lines = append(lines, "Model staging worker")
	}
	for _, item := range r.ServicesBootstrapping {
		lines = append(lines, fmt.Sprintf("Service startup: %s", item.Label()))
	}
	for _, item := range r.ServicesDeleting {
		lines = append(lines, fmt.Sprintf("Service deletion: %s", item.Label()))
	}
	return lines
}

// ImageBuildsLackWorkers reports image builds in progress with no live worker,
// and no model staging or service bootstrap alongside them.
func (r Report) ImageBuildsLackWorkers() bool {
	if len(r.ImageBuilds) == 0 || r.ModelStagingWorkers || len(r.ModelStaging) > 0 || len(r.ServicesBootstrapping) > 0 || len(r.ServicesDeleting) > 0 {
		return false
	}
	for _, item := range r.ImageBuilds {
		if item.HasWorker {
			return false
		}
	}
	return true
}

// Label returns a display name with ID fallback.
func (item Item) Label() string {
	if item.Name != "" {
		return fmt.Sprintf("%s (%s)", item.Name, item.ID)
	}
	return item.ID
}
