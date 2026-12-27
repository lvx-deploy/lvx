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

package defaults

import "fmt"

// ModelPrefix returns the S3 prefix for staged model deliverables.
func ModelPrefix(modelID string) string {
	return fmt.Sprintf(S3KeyModelPrefix, modelID)
}

// ModelTaskPrefix returns the ephemeral task scratch prefix for a model.
func ModelTaskPrefix(modelID string) string {
	return fmt.Sprintf(S3KeyTaskModelPrefix, modelID)
}

// ImageTaskPrefix returns the ephemeral task scratch prefix for an image build.
func ImageTaskPrefix(imageID string) string {
	return fmt.Sprintf(S3KeyTaskImagePrefix, imageID)
}

// ModelStagingProgressKey returns the per-model staging progress object key.
func ModelStagingProgressKey(modelID string) string {
	return fmt.Sprintf(S3KeyModelStagingProgress, modelID)
}

// ModelManifestKey returns the model staging completion-manifest object key.
func ModelManifestKey(modelID string) string {
	return fmt.Sprintf(S3KeyModelManifest, modelID)
}

// ModelWorkerHeartbeatKey returns the S3 key for the heartbeat file written by
// the model-staging worker with the given worker ID.
func ModelWorkerHeartbeatKey(workerID string) string {
	return fmt.Sprintf(S3KeyModelWorkerHeartbeat, workerID)
}

// ImageBuildTaskKey returns the S3 key for the one-shot build task file.
func ImageBuildTaskKey(imageID string) string {
	return fmt.Sprintf(S3KeyImageBuildTask, imageID)
}

// ImageBuildWorkerHeartbeatKey returns the S3 key for the heartbeat file
// written by the image-build worker for the given image ID.
func ImageBuildWorkerHeartbeatKey(imageID string) string {
	return fmt.Sprintf(S3KeyImageBuildHeartbeat, imageID)
}

// ServiceAuthManifestKey returns the S3 key for the per-service auth allowlist
// (metadata only - secret ARNs, not plaintext tokens).
func ServiceAuthManifestKey(serviceID string) string {
	return fmt.Sprintf(S3KeyServiceAuthManifest, serviceID)
}

// LvxAuthBinaryKey returns the project-bucket key for a prebuilt lvx-auth binary.
func LvxAuthBinaryKey(arch string) string {
	return fmt.Sprintf(S3KeyLvxAuthBinary, arch)
}
