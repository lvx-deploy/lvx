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

package project

import (
	"fmt"
	"sort"
	"strings"

	"lvx-deploy/internal/cli"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/types/common"
)

func deletePriority(c LiveComponent) int {
	switch c.Kind {
	case common.ComponentKindKey:
		return 10
	case common.ComponentKindEndpoint:
		return 20
	case common.ComponentKindService:
		return 30
	case common.ComponentKindNetwork:
		if c.ID == networkEdgeRef {
			return 40
		}
		return 50
	case common.ComponentKindImage:
		return 60
	case common.ComponentKindModel:
		return 80
	case common.ComponentKindCredentials:
		return 90
	default:
		return 100
	}
}

func sortLiveComponents(blockers []LiveComponent) {
	sort.SliceStable(blockers, func(i, j int) bool {
		pi, pj := deletePriority(blockers[i]), deletePriority(blockers[j])
		if pi != pj {
			return pi < pj
		}
		if blockers[i].Kind != blockers[j].Kind {
			return blockers[i].Kind < blockers[j].Kind
		}
		return blockers[i].ID < blockers[j].ID
	})
}

func liveComponentLabel(c LiveComponent) string {
	switch {
	case c.Kind == common.ComponentKindNetwork:
		return fmt.Sprintf("%s: %s", c.Kind, c.Name)
	case c.Kind == common.ComponentKindCredentials:
		return fmt.Sprintf("%s: %s", c.Kind, c.Name)
	case c.Name != "":
		return fmt.Sprintf("%s: %s (%s)", c.Kind, c.Name, c.ID)
	default:
		return fmt.Sprintf("%s: %s", c.Kind, c.ID)
	}
}

// DeleteCommand returns the CLI command that plans one live component for deletion.
func DeleteCommand(c LiveComponent) string {
	return formatDeleteCommand(c, cli.GetInvocation())
}

func formatDeleteCommand(c LiveComponent, prefix string) string {
	switch {
	case c.Kind == common.ComponentKindNetwork && c.ID == networkEdgeRef:
		return fmt.Sprintf("%s network edge delete", prefix)
	case c.Kind == common.ComponentKindNetwork && c.ID == networkFoundationRef:
		return fmt.Sprintf("%s network foundation delete", prefix)
	case c.Kind == common.ComponentKindCredentials && c.ID == credentialDockerHubID:
		return fmt.Sprintf("%s credentials delete dockerhub", prefix)
	case c.Kind == common.ComponentKindCredentials && c.ID == credentialHuggingFaceID:
		return fmt.Sprintf("%s credentials delete huggingface", prefix)
	default:
		ref := c.ID
		if c.Name != "" {
			ref = c.Name
		}
		return fmt.Sprintf("%s %s delete %s", prefix, c.Kind, ref)
	}
}

// FormatDeleteBlockedMessage renders the project delete block UX with remaining
// components and ordered delete commands.
func FormatDeleteBlockedMessage(projectName, projectID string, blockers []LiveComponent, sty *styles.Styles) string {
	if sty == nil {
		sty = styles.New(styles.DetectEnabled())
	}

	header := fmt.Sprintf("Cannot delete project %s (%s): deployed components remain", projectName, projectID)

	doc := clioutput.NewDocument(sty)
	doc.LeadStatus(clioutput.CheckboxFail, header)

	var remaining []string
	for _, blocker := range blockers {
		remaining = append(remaining, "  "+liveComponentLabel(blocker))
	}
	doc.Section("Remaining components", strings.Join(remaining, "\n"))

	doc.EnsureGap()
	doc.AppendLine("To delete the project, run these commands in order:")
	doc.EnsureGap()
	var deleteCmds []string
	for _, blocker := range blockers {
		deleteCmds = append(deleteCmds, sty.Info(formatDeleteCommand(blocker, cli.GetInvocation())))
	}
	deleteCmds = append(deleteCmds, sty.Info(fmt.Sprintf("%s project delete", cli.GetInvocation())))
	doc.AppendLinesWithGap(deleteCmds...)

	doc.EnsureGap()
	doc.AppendLine("Or plan all deletes automatically:")
	doc.EnsureGap()
	doc.AppendLine(sty.Info(fmt.Sprintf("%s project delete --cascade", cli.GetInvocation())))

	return doc.String()
}
