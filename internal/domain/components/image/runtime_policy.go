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

package image

import (
	"strings"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/types/plan"
)

func runtimeVersionPolicyNotices(img plan.Image, requestedRuntime string, action inferencepolicy.Action) []clioutput.Message {
	if img.Resolved == nil {
		return nil
	}
	runtimeID := strings.TrimSpace(string(img.Resolved.Runtime.Type))
	defaultVersion, ok := catalog.RuntimeDefaultTag(runtimeID)
	if !ok {
		return nil
	}
	version := strings.TrimSpace(img.Resolved.Runtime.Tag)
	versionExplicit := runtimeVersionExplicit(requestedRuntime) || !sameRuntimeVersion(version, defaultVersion)
	input := inferencepolicy.Input{
		Runtime: inferencepolicy.Runtime{
			ID:              runtimeID,
			Version:         version,
			DefaultVersion:  defaultVersion,
			Explicit:        strings.TrimSpace(requestedRuntime) != "",
			VersionExplicit: versionExplicit,
		},
		Model: inferencepolicy.Model{
			PipelineMetadataAvailable: true,
			PipelineTag:               inferencepolicy.PipelineTextGeneration,
		},
		Action: action,
	}
	result := inferencepolicy.Classify(input)
	if result.Classification != inferencepolicy.Unverified {
		return nil
	}
	var notices []clioutput.Message
	for _, message := range clioutput.InferencePolicyMessages(
		result,
		input,
		clioutput.InferencePolicyMessageContext{Component: imagePolicyComponent(img)},
	) {
		if message.Code == clioutput.WarnInferenceRuntimeVersionUnverified {
			notices = append(notices, message)
		}
	}
	return notices
}

func runtimeVersionExplicit(ref string) bool {
	ref = strings.TrimSpace(ref)
	return strings.Contains(ref, "@") || strings.Contains(ref, ":")
}

func sameRuntimeVersion(left, right string) bool {
	normalize := func(value string) string {
		return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(value)), "v")
	}
	return normalize(left) == normalize(right)
}

func imagePolicyComponent(img plan.Image) string {
	component := "Image"
	if name := strings.TrimSpace(img.Name); name != "" {
		component += " " + name
	}
	if id := strings.TrimSpace(img.ID); id != "" {
		component += " (" + id + ")"
	}
	return component
}
