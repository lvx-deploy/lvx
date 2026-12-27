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

package plan

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/staging/readiness"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func imageBuildSubsteps(img plan.Image, stateModels []state.Model) []OperationSubstep {
	steps := []OperationSubstep{
		{Display: "Launch ephemeral build worker"},
	}

	modelKind := imageModelInput(img, stateModels)
	parallelAcquisition := modelKind != imageModelInputNeedsStaging

	switch modelKind {
	case imageModelInputReadyInS3:
		steps = append(steps, OperationSubstep{
			Display: imageModelSyncLabel("Sync model artifacts from project storage", parallelAcquisition),
		})
	case imageModelInputHuggingFace:
		ref := strings.TrimSpace(img.Resolved.Model.Ref)
		if ref == "" {
			ref = img.Resolved.Model.Source.HFRepoID()
		}
		label := "Downloading model from Hugging Face"
		if ref != "" {
			label = fmt.Sprintf("Downloading model from Hugging Face (%s)", ref)
		}
		steps = append(steps, OperationSubstep{
			Display: imageModelSyncLabel(label, parallelAcquisition),
		})
	case imageModelInputNeedsStaging:
		steps = append(steps, OperationSubstep{
			Display: "Sync model artifacts from project storage (requires staged model)",
		})
	}

	steps = append(steps, OperationSubstep{
		Display: imageRuntimePullLabel(img, parallelAcquisition),
	})

	if modelKind == imageModelInputHuggingFace {
		steps = append(steps, OperationSubstep{
			Display: "Stage model artifacts to project storage (parallel with container warm and verify)",
		})
	}

	steps = append(steps,
		OperationSubstep{Display: "Warm inference container and verify health"},
		OperationSubstep{Display: "Install lvx-auth sidecar and create launch image snapshot"},
	)
	return steps
}

func imageModelSyncLabel(base string, parallel bool) string {
	if !parallel {
		return base
	}
	return base + " (parallel with runtime pull)"
}

type imageModelInputKind int

const (
	imageModelInputReadyInS3 imageModelInputKind = iota
	imageModelInputHuggingFace
	imageModelInputNeedsStaging
)

func imageModelInput(img plan.Image, stateModels []state.Model) imageModelInputKind {
	if readiness.ImageBuildModelReady(img, stateModels) {
		for _, sm := range stateModels {
			if sm.ID == img.ModelID && sm.Status == state.ModelStatusReady {
				return imageModelInputReadyInS3
			}
		}
		if img.Resolved != nil && img.Resolved.Model.Source.BuildContentKey() != "" {
			return imageModelInputHuggingFace
		}
	}
	if img.Resolved != nil && img.Resolved.Model.Source.BuildContentKey() != "" && img.ModelID != "" {
		return imageModelInputHuggingFace
	}
	return imageModelInputNeedsStaging
}

func imageRuntimePullLabel(img plan.Image, parallel bool) string {
	var base string
	if img.Resolved == nil {
		base = "Pulling runtime image via ECR pull-through cache"
	} else {
		rt := img.Resolved.Runtime
		name := strings.TrimSpace(string(rt.Type))
		if name == "" {
			name = "runtime"
		}
		if tag := strings.TrimSpace(rt.Tag); tag != "" {
			base = fmt.Sprintf("Pull %s@%s runtime via ECR pull-through cache", name, tag)
		} else {
			base = fmt.Sprintf("Pull %s runtime via ECR pull-through cache", name)
		}
	}
	if !parallel {
		return base
	}
	return base + " (parallel with model acquisition)"
}
