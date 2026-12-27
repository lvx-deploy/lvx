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

// S3 artifact orphan resource types (class-aware after Phase 5).
const (
	ResourceTypeModelS3Deliverable        = "model_s3_deliverable"
	ResourceTypeModelS3Task               = "model_s3_task"
	ResourceTypeModelS3DeliverableMissing = "model_s3_deliverable_missing"
	ResourceTypeImageS3Task               = "image_s3_task"
	ResourceTypeServiceAuthManifest       = "service_auth_manifest"
)

// IsPruneableS3Artifact reports whether prune should attempt to delete the
// resource. Advisory missing-deliverable records are not pruneable.
func IsPruneableS3Artifact(resourceType string) bool {
	switch resourceType {
	case ResourceTypeModelS3Deliverable,
		ResourceTypeModelS3Task,
		ResourceTypeImageS3Task,
		ResourceTypeServiceAuthManifest:
		return true
	case ResourceTypeModelS3DeliverableMissing:
		return false
	default:
		return false
	}
}
