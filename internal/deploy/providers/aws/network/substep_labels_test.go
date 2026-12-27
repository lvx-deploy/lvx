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

package network

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/types"
)

func TestNetworkCreateSubstepStartLabels_FoundationGolden(t *testing.T) {
	got := foundationSubstepLabelsDocument(types.AWSNetworkFoundationStepOrder)
	clioutput.AssertGolden(t, "network_foundation_substep_labels", got)
}

func TestNetworkCreateSubstepStartLabels_NoTagOrDeployGroupHeaders(t *testing.T) {
	// Synthetic deploy stream group headers (removed from runCreateSteps); not journal substeps.
	forbiddenGroups := []string{
		"Create public networking",
		"Create private networking",
	}
	for stepKey, labels := range allNetworkCreateSubstepLabels() {
		for _, label := range labels {
			if strings.HasPrefix(label, "Tag ") {
				t.Fatalf("%s: unexpected tag substep %q", stepKey, label)
			}
			for _, group := range forbiddenGroups {
				if label == group {
					t.Fatalf("%s: deploy group header must not appear as substep %q", stepKey, label)
				}
			}
		}
	}
}

func foundationSubstepLabelsDocument(stepOrder []string) string {
	var b strings.Builder
	for _, stepKey := range stepOrder {
		labels := networkCreateSubstepStartLabels(stepKey)
		if len(labels) == 0 {
			continue
		}
		b.WriteString(stepKey)
		b.WriteByte('\n')
		for _, label := range labels {
			b.WriteString("  ")
			b.WriteString(label)
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func allNetworkCreateSubstepLabels() map[string][]string {
	out := make(map[string][]string)
	for _, stepKey := range types.AWSDeployStepOrder {
		if labels := networkCreateSubstepStartLabels(stepKey); len(labels) > 0 {
			out[stepKey] = labels
		}
	}
	return out
}
