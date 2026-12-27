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

	"lvx-deploy/internal/cli"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"

	"charm.land/lipgloss/v2/tree"
)

// DependencyNode represents a component and its dependencies in the deletion tree
type DependencyNode struct {
	ComponentKind common.ComponentKind
	ComponentID   string
	ComponentName string
	Children      []*DependencyNode
}

// buildDependencyTree recursively builds a tree of all components that depend on the given component
func buildDependencyTree(project types.Project, kind common.ComponentKind, id, name string) *DependencyNode {
	node := &DependencyNode{ComponentKind: kind, ComponentID: id, ComponentName: name, Children: []*DependencyNode{}}
	switch kind {
	case common.ComponentKindImage:
		for _, service := range project.Services {
			if service.Plan.ImageID == id {
				node.Children = append(node.Children, buildDependencyTree(project, common.ComponentKindService, service.ID, service.Plan.Name))
			}
		}
	case common.ComponentKindService:
		for _, endpoint := range project.Endpoints {
			if endpoint.Plan.ServiceID == id {
				node.Children = append(node.Children, buildDependencyTree(project, common.ComponentKindEndpoint, endpoint.ID, endpoint.Plan.Name))
			}
		}
	case common.ComponentKindEndpoint:
		for _, key := range project.Keys {
			if key.Plan.EndpointID == id {
				node.Children = append(node.Children, buildDependencyTree(project, common.ComponentKindKey, key.ID, key.Plan.Name))
			}
		}
	}
	return node
}

func nodeLabel(node *DependencyNode) string {
	return fmt.Sprintf("%s: %s", node.ComponentKind, componentRefLabel(node.ComponentID, node.ComponentName))
}

func componentRefLabel(id, name string) string {
	if name != "" {
		return fmt.Sprintf("%s (%s)", name, id)
	}
	return id
}

func dependencyTreeNode(node *DependencyNode) *tree.Tree {
	t := tree.Root(nodeLabel(node))
	for _, child := range node.Children {
		t = t.Child(dependencyTreeNode(child))
	}
	return t
}

// formatDependencyTree formats the tree for display using lipgloss/tree.
// When sty is enabled, enumerator glyphs (├── / └──) are muted; labels stay plain.
func formatDependencyTree(node *DependencyNode, sty *styles.Styles) string {
	if node == nil {
		return ""
	}
	t := dependencyTreeNode(node)
	if sty != nil && sty.Enabled() {
		t = t.EnumeratorStyle(sty.MutedStyle())
	}
	return t.String()
}

// buildDeleteCommands traverses the tree in post-order (children first) to generate delete commands
func buildDeleteCommands(node *DependencyNode, commands *[]string, depth int) {
	// Recursively process children first (post-order traversal)
	for i, child := range node.Children {
		buildDeleteCommands(child, commands, depth+1)

		// Add a blank line only between top-level branches that have their own children
		// This groups all commands for each major branch (e.g., service1 and its endpoints/keys)
		// and separates them from the next major branch (e.g., service2)
		// But doesn't add blank lines between leaf nodes (e.g., multiple keys)
		if depth == 0 && i < len(node.Children)-1 && len(child.Children) > 0 {
			*commands = append(*commands, "")
		}
	}

	ref := node.ComponentID
	if node.ComponentName != "" {
		ref = node.ComponentName
	}

	cliCmd := cli.GetInvocation()
	cmd := fmt.Sprintf("%s %s delete %s", cliCmd, node.ComponentKind, ref)
	*commands = append(*commands, cmd)
}

// formatDeleteBlockedMessageWithTree formats an enhanced error message showing the dependency tree
// and the sequence of delete commands needed
func (cs *CommandSet[T, A, E]) formatDeleteBlockedMessageWithTree(
	componentID, componentName string,
	reason string,
	project types.Project,
	sty *styles.Styles,
) string {
	if sty == nil {
		sty = styles.New(styles.DetectEnabled())
	}

	header := fmt.Sprintf("Cannot delete %s", cs.handler.ComponentKind())
	if componentName != "" {
		header = fmt.Sprintf("Cannot delete %s %s (%s)", cs.handler.ComponentKind(), componentName, componentID)
	} else {
		header = fmt.Sprintf("Cannot delete %s %s", cs.handler.ComponentKind(), componentID)
	}

	doc := clioutput.NewDocument(sty)
	doc.LeadStatus(clioutput.CheckboxFail, header+": "+reason)

	depTree := buildDependencyTree(project, cs.handler.ComponentKind(), componentID, componentName)
	doc.Section("Dependency Tree", strings.TrimRight(formatDependencyTree(depTree, sty), "\n"))

	var deleteCommands []string
	buildDeleteCommands(depTree, &deleteCommands, 0)

	if len(deleteCommands) > 1 {
		doc.EnsureGap()
		doc.AppendLine(fmt.Sprintf("To delete this %s, run these commands in order:", cs.handler.ComponentKind()))
		doc.EnsureGap()
		var prelude []string
		for i := 0; i < len(deleteCommands)-1; i++ {
			if deleteCommands[i] == "" {
				continue
			}
			prelude = append(prelude, sty.Info(deleteCommands[i]))
		}
		doc.AppendLinesWithGap(prelude...)
		doc.EnsureGap()
		doc.AppendLine(fmt.Sprintf("Then you can delete the %s:", cs.handler.ComponentKind()))
		doc.EnsureGap()
		doc.AppendLine(sty.Info(deleteCommands[len(deleteCommands)-1]))
	}

	if cs.supportsCascadeDelete() {
		ref := componentID
		if componentName != "" {
			ref = componentName
		}
		doc.EnsureGap()
		doc.AppendLine("Or delete dependencies automatically:")
		doc.EnsureGap()
		doc.AppendLine(sty.Info(fmt.Sprintf(
			"%s %s delete %s --cascade",
			cli.GetInvocation(),
			cs.handler.ComponentKind(),
			ref,
		)))
	}

	return doc.String()
}
