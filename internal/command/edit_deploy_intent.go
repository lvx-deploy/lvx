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

package command

import (
	"reflect"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
)

func ModelEditRequiresDeploy(before, after plan.Model) bool {
	return before.Ref != after.Ref || !reflect.DeepEqual(before.Resolved, after.Resolved)
}

func ImageEditRequiresDeploy(before, after plan.Image) bool {
	return before.ModelID != after.ModelID || before.InstanceType != after.InstanceType || !reflect.DeepEqual(before.Resolved, after.Resolved)
}

func ServiceEditRequiresDeploy(before, after types.Service) bool {
	bu, au := before.Plan.Logging.Usage, after.Plan.Logging.Usage
	return before.Plan.ImageID != after.Plan.ImageID ||
		before.Plan.InstanceType != after.Plan.InstanceType ||
		!reflect.DeepEqual(before.Plan.GPU, after.Plan.GPU) ||
		before.Plan.TensorParallelSize != after.Plan.TensorParallelSize ||
		!reflect.DeepEqual(before.Plan.Scaling, after.Plan.Scaling) ||
		bu.IsEnabled() != au.IsEnabled() ||
		bu.EffectiveRetentionDays() != au.EffectiveRetentionDays()
}

func EndpointEditRequiresDeploy(before, after types.Endpoint) bool {
	return before.Plan.ServiceID != after.Plan.ServiceID || before.Plan.Hostname != after.Plan.Hostname ||
		before.Plan.PathPrefix != after.Plan.PathPrefix || before.RequiresAuth() != after.RequiresAuth()
}

func KeyEditRequiresDeploy(before, after types.Key) bool {
	return before.Plan.EndpointID != after.Plan.EndpointID || before.Plan.RateLimitPerMin != after.Plan.RateLimitPerMin
}
