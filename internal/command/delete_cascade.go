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
	"fmt"
	"strings"

	"lvx-deploy/internal/assets"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/planentry"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

type cascadePlannedComponent struct {
	Kind        common.ComponentKind
	ID          string
	Name        string
	Removed     bool
	BeforeEntry any
}

func (cs *CommandSet[T, A, E]) supportsCascadeDelete() bool {
	switch cs.handler.ComponentKind() {
	case common.ComponentKindImage, common.ComponentKindService, common.ComponentKindEndpoint:
		return true
	default:
		return false
	}
}

func dependencyNodesPostOrder(node *DependencyNode) []*DependencyNode {
	if node == nil {
		return nil
	}
	out := make([]*DependencyNode, 0, 8)
	for _, child := range node.Children {
		out = append(out, dependencyNodesPostOrder(child)...)
	}
	out = append(out, node)
	return out
}

func planCascadeDeletes(plan *types.Project, root *DependencyNode, adapters map[common.ComponentKind]DeleteAdapter) ([]cascadePlannedComponent, error) {
	nodes := dependencyNodesPostOrder(root)
	planned := make([]cascadePlannedComponent, 0, len(nodes))
	for _, node := range nodes {
		beforeComponent := planentry.FindComponentByKindAndID(*plan, node.ComponentKind, node.ComponentID)
		beforeEntry := planentry.ToPlanEntry(node.ComponentKind, beforeComponent)
		adapter, ok := adapters[node.ComponentKind]
		if !ok {
			return nil, fmt.Errorf("no plan adapter for cascading %s deletion", node.ComponentKind)
		}
		removed, err := adapter.Delete(plan, node.ComponentID)
		if err != nil {
			return nil, err
		}
		planned = append(planned, cascadePlannedComponent{
			Kind:        node.ComponentKind,
			ID:          node.ComponentID,
			Name:        node.ComponentName,
			Removed:     removed,
			BeforeEntry: beforeEntry,
		})
	}
	return planned, nil
}

func cascadeHasDependents(root *DependencyNode) bool {
	return root != nil && len(dependencyNodesPostOrder(root)) > 1
}

func formatCascadeConfirmPrompt(kind common.ComponentKind, name, id string, totalCount int) string {
	if totalCount <= 1 {
		if name != "" {
			return fmt.Sprintf("Are you sure you want to delete %s %s (%s)?", kind, name, id)
		}
		return fmt.Sprintf("Are you sure you want to delete %s with ID %s?", kind, id)
	}
	if name != "" {
		return fmt.Sprintf("Plan %d components for deletion (including %s %s (%s) and dependents)?", totalCount, kind, name, id)
	}
	return fmt.Sprintf("Plan %d components for deletion (including %s %s and dependents)?", totalCount, kind, id)
}

func cascadePlannedSuccessMessage(item cascadePlannedComponent) clioutput.Message {
	kind := strings.ToUpper(string(item.Kind))
	code := "OK_" + kind + "_DELETED"
	if item.Removed {
		code = "OK_" + kind + "_REMOVED"
	}
	return clioutput.DefaultMessageRegistry.Get(code, assets.ComponentLabel(item.ID, item.Name))
}

func formatCascadePlannedSummary(planned []cascadePlannedComponent, targetID string) string {
	var extras []string
	for _, item := range planned {
		if item.ID == targetID {
			continue
		}
		label := componentRefLabel(item.ID, item.Name)
		extras = append(extras, fmt.Sprintf("%s %s", item.Kind, label))
	}
	if len(extras) == 0 {
		return ""
	}
	return "Also planned for deletion: " + strings.Join(extras, ", ")
}
