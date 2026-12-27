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

package clioutput

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/instancepolicy"
)

func InstanceReconcileInfoLines(notices []instancepolicy.Notice) []string {
	if len(notices) == 0 {
		return nil
	}
	lines := make([]string, len(notices))
	for i, n := range notices {
		lines[i] = fmt.Sprintf("Updated %s %s from %s (%s) to %s (%s) because %s is not offered in %s.",
			n.Kind, instanceComponentLabel(n.Name, n.ID), n.From, n.FromSummary, n.To, n.ToSummary, n.From, n.Region)
	}
	return lines
}

func InstanceReconcileWarningLines(warnings []instancepolicy.Warning) []string {
	if len(warnings) == 0 {
		return nil
	}
	lines := make([]string, len(warnings))
	for i, w := range warnings {
		lines[i] = reconcileWarningMessage(w)
	}
	return lines
}

func instanceComponentLabel(name, id string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return id
	}
	return fmt.Sprintf("%s (%s)", name, id)
}

func reconcileWarningMessage(w instancepolicy.Warning) string {
	defaultType := ec2offer.DefaultGPU.Type
	label := instanceComponentLabel(w.Name, w.ID)
	edit := reconcileEditHint(w.Kind, w.Name, w.ID, w.Closest)
	if w.Closest == "" {
		return fmt.Sprintf("%s kept %s because it is not offered in %s and no eligible single-NVIDIA-GPU x86_64 instance type was found there.",
			label, defaultType, w.Region)
	}
	if w.Far {
		return fmt.Sprintf("%s kept %s because it is not offered in %s and the closest %s GPU is %s (%s). %s",
			label, defaultType, w.Region, w.Architecture, w.Closest, w.ClosestSummary, edit)
	}
	return fmt.Sprintf("%s kept %s because it is not offered in %s for %s. Closest NVIDIA GPU there is %s (%s). %s",
		label, defaultType, w.Region, w.Architecture, w.Closest, w.ClosestArch, edit)
}

func reconcileEditHint(kind, name, id, instanceType string) string {
	if instanceType == "" {
		return ""
	}
	target := strings.TrimSpace(name)
	if target == "" {
		target = id
	}
	switch kind {
	case "service":
		return fmt.Sprintf("Run lvx service edit %s --instance-type %s.", target, instanceType)
	default:
		return fmt.Sprintf("Run lvx image edit %s --instance-type %s.", target, instanceType)
	}
}
