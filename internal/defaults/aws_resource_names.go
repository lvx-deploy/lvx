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

import "strings"

// ProjectModelStagingWorkerName is the EC2 Name tag and IAM role / instance profile /
// security group name for the project-scoped model staging worker.
func ProjectModelStagingWorkerName(projectID string) string {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return ""
	}
	return AWSNamePrefix + "-" + projectID + "-model-staging"
}

// ProjectImageBuildWorkerName is the EC2 Name tag for a per-image build worker instance.
func ProjectImageBuildWorkerName(projectID, imageID string) string {
	projectID = strings.TrimSpace(projectID)
	imageID = strings.TrimSpace(imageID)
	if projectID == "" || imageID == "" {
		return ""
	}
	return AWSNamePrefix + "-" + projectID + "-" + imageID + "-build"
}

// ProjectImageBuildSharedWorkerName is the shared IAM role, instance profile, and security
// group name for image build workers (one set per project; EC2 instances use ProjectImageBuildWorkerName).
func ProjectImageBuildSharedWorkerName(projectID string) string {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return ""
	}
	return AWSNamePrefix + "-" + projectID + "-shared-build"
}

// ImageAMIName is the EC2 registered name for a built launch AMI.
// Must stay in sync with ami_name() in internal/deploy/providers/aws/workers/imagebuild/image_build_worker.py.
func ImageAMIName(projectID, imageID string) string {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		projectID = "project"
	}
	imageID = strings.TrimSpace(imageID)
	if imageID == "" {
		imageID = "image"
	}
	name := ProductSlug + "/" + projectID + "/" + imageID
	if len(name) > 128 {
		return name[:128]
	}
	return name
}

// ImageAMINameTag is the bundle name shown in the EC2 console, limited to 256 characters.
// Must stay in sync with ami_name_tag() in internal/deploy/providers/aws/workers/imagebuild/image_build_worker.py.
func ImageAMINameTag(projectID, imageID, bundleName string) string {
	name := strings.TrimSpace(bundleName)
	if name == "" {
		return ImageAMIName(projectID, imageID)
	}
	chars := []rune(name)
	return string(chars[:min(len(chars), 256)])
}

// ImageRootSnapshotName is the EBS snapshot Name tag for a built image root volume.
// Must stay in sync with snapshot_name() in internal/deploy/providers/aws/workers/imagebuild/image_build_worker.py.
func ImageRootSnapshotName(imageID string) string {
	imageID = strings.TrimSpace(imageID)
	if imageID == "" {
		imageID = "image"
	}
	return AWSNamePrefix + "-" + imageID + "-snapshot"
}
