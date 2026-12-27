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

package aws

import (
	"lvx-deploy/internal/types/state"
)

// CloudWatch log stream naming:
//
//   - Image boot/build:   <image-name>-<image-id>-<attempt:03d> (name optional)
//   - Model staging task: <model-id>-<attempt:03d> (see staging/cloudwatch.TaskLogStream)
//   - Model worker boot:  <worker-kind>-worker-<launch-ordinal:03d> (see staging/cloudwatch.WorkerBootLogStream)
//   - Service instance:   <instance-id>-cloud-init | <instance-id>-docker

const (
	WorkerKindModelStaging = "model-staging"
	WorkerKindImageBuild   = "image-build"

	ServiceLogSuffixCloudInit = "cloud-init"
	ServiceLogSuffixDocker    = "docker"
)

// ServiceInstanceLogStream returns a CloudWatch log stream for a service EC2 instance.
func ServiceInstanceLogStream(instanceID, suffix string) string {
	if instanceID == "" || suffix == "" {
		return ""
	}
	return instanceID + "-" + suffix
}

// NextWorkerLaunchOrdinal returns the launch ordinal for a new ephemeral worker.
func NextWorkerLaunchOrdinal(existing *state.WorkerInfra) int {
	if existing != nil && existing.WorkerLaunchCount > 0 {
		return existing.WorkerLaunchCount + 1
	}
	return 1
}
