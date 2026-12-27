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

package planner

import (
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
)

// PartitionImageDeletes splits planned image deletes by whether a service still
// references the image. Referenced images must stay after service teardown
// (launch templates may still point at the AMI). Unreferenced deletes can run
// before unrelated image builds in the same deploy.
func PartitionImageDeletes(services []types.Service, toDestroy []plan.Image) (beforeBuild, afterServices []plan.Image) {
	for _, img := range toDestroy {
		if imageReferencedByAnyService(services, img.ID) {
			afterServices = append(afterServices, img)
			continue
		}
		beforeBuild = append(beforeBuild, img)
	}
	return beforeBuild, afterServices
}

// ImageDeletesForOperationOrder returns image delete ops for the early slot
// (before builds) and the late slot (after services). When no builds are
// planned, every delete stays in the late slot so teardown order is unchanged.
func ImageDeletesForOperationOrder(services []types.Service, diff ImageDiff) (beforeBuild, afterServices []plan.Image) {
	if len(diff.ToBuild) == 0 {
		return nil, diff.ToDestroy
	}
	return PartitionImageDeletes(services, diff.ToDestroy)
}

func imageReferencedByAnyService(services []types.Service, imageID string) bool {
	for _, srv := range services {
		if srv.Plan.ImageID == imageID {
			return true
		}
	}
	return false
}
