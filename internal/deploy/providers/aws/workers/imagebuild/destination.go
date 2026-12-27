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

package imagebuild

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/pullthrough"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
	"lvx-deploy/internal/validation"
)

type ImageBuildDestinationParams struct {
	ProjectID     string
	Image         plan.Image
	Bucket        string
	Region        string
	RegistryURI   string
	StateModel    state.Model
	HasStateModel bool
}

func BuildImageAMIDestination(params ImageBuildDestinationParams) (common.StagingDestinationAMI, error) {
	img := params.Image
	if img.Resolved == nil {
		return common.StagingDestinationAMI{}, fmt.Errorf("image %s has no resolved metadata", img.ID)
	}
	if err := validation.ImageInference(img); err != nil {
		return common.StagingDestinationAMI{}, fmt.Errorf("image %s: %w", img.ID, err)
	}

	cachedImage, err := cachedImageURIFromImage(params)
	if err != nil {
		return common.StagingDestinationAMI{}, err
	}

	modelID := strings.TrimSpace(img.ModelID)
	if modelID == "" {
		return common.StagingDestinationAMI{}, fmt.Errorf("image %s has no model_id", img.ID)
	}

	acquisition := common.ImageModelAcquisitionS3Cached
	var modelSource *common.ModelSource
	if !params.HasStateModel || params.StateModel.Status != state.ModelStatusReady {
		contentKey := img.Resolved.Model.Source.BuildContentKey()
		if contentKey == "" {
			return common.StagingDestinationAMI{}, fmt.Errorf("image %s model is not ready and has no HF metadata for integrated acquisition", img.ID)
		}
		acquisition = common.ImageModelAcquisitionHuggingFace
		src := img.Resolved.Model.Source
		modelSource = &src
	}

	port := 8000
	healthPath := "/health"
	runtimeType := string(img.Resolved.Runtime.Type)
	if runtimeType == "" {
		runtimeType = "vllm"
	}
	if rtPlan, ok := catalog.RuntimePlan(runtimeType); ok {
		if rtPlan.ContainerPort > 0 {
			port = rtPlan.ContainerPort
		}
		if rtPlan.ContainerHealthPath != "" {
			healthPath = rtPlan.ContainerHealthPath
		}
	}

	const modelInstallDir = "/opt/lvx/model"
	containerStart, err := catalog.RuntimeContainerStartCommand(runtimeType, modelInstallDir, port)
	if err != nil {
		return common.StagingDestinationAMI{}, fmt.Errorf("image %s runtime %q: %w", img.ID, runtimeType, err)
	}
	containerStart = append(containerStart, img.Inference.RuntimeArgs.Argv()...)
	if img.Resolved.TextOnly {
		containerStart = append(containerStart, "--language-model-only", "--disable-mm-embeds")
	}
	if img.Resolved.ReasoningParser != "" {
		containerStart = append(containerStart, "--reasoning-parser", img.Resolved.ReasoningParser)
	}

	prefix := strings.TrimPrefix(defaults.ModelPrefix(modelID), "/")
	manifestKey := defaults.ModelManifestKey(modelID)

	return common.StagingDestinationAMI{
		Provider:              "aws",
		Fingerprint:           img.Resolved.Fingerprint,
		InstanceType:          img.InstanceType,
		Architecture:          img.Resolved.Architecture,
		Accelerator:           img.Resolved.Accelerator,
		Region:                params.Region,
		ModelS3Prefix:         prefix,
		ModelAcquisition:      acquisition,
		ModelSource:           modelSource,
		ModelManifestKey:      manifestKey,
		StagingModelID:        modelID,
		CachedImageURI:        cachedImage,
		RuntimeType:           runtimeType,
		RuntimeDigest:         img.Resolved.Runtime.Digest,
		RuntimeTag:            img.Resolved.Runtime.Tag,
		RuntimeUpstreamRef:    img.Resolved.Runtime.UpstreamImageRef,
		RuntimeFullSizeBytes:  img.Resolved.Runtime.FullSizeBytes,
		ContainerPort:         port,
		ListenPort:            defaults.ServiceAuthListenPort,
		ContainerHealthPath:   healthPath,
		ContainerStartCommand: containerStart,
		LaunchCommand:         "docker start lvx-srv",
		BundleName:            img.Resolved.BundleName,
	}, nil
}

func cachedImageURIFromImage(params ImageBuildDestinationParams) (string, error) {
	img := params.Image
	if params.RegistryURI == "" {
		return "", fmt.Errorf("ECR registry URI is required to resolve runtime pull-through cache URI")
	}
	if img.Resolved != nil && img.Resolved.Runtime.Digest != "" && img.Resolved.Runtime.UpstreamImageRef != "" {
		return pullthrough.CachedImageURIFromResolution(params.RegistryURI, params.ProjectID, img.Resolved.Runtime)
	}
	if img.Resolved == nil || img.Resolved.Runtime.UpstreamImageRef == "" {
		return "", fmt.Errorf("image %s has no cached runtime URI", img.ID)
	}
	return pullthrough.CachedImageURIFromUpstream(params.RegistryURI, params.ProjectID, img.Resolved.Runtime.UpstreamImageRef, img.Resolved.Runtime.Tag), nil
}

func ImageBuildTaskNeedsHFToken(task *common.StagingTask) bool {
	if task == nil || task.Destination.AMI == nil {
		return false
	}
	return task.Destination.AMI.ModelAcquisition == common.ImageModelAcquisitionHuggingFace
}
