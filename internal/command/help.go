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
	"unicode"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"
)

// CommandHelpProvider optionally supplies root command Short and Long help for a component.
type CommandHelpProvider interface {
	CommandShort() string
	CommandLong() string
}

// ComponentPlanLabel returns a lowercase phrase for add/edit/delete help text.
func ComponentPlanLabel(kind common.ComponentKind) string {
	switch kind {
	case common.ComponentKindModel:
		return "model asset"
	case common.ComponentKindImage:
		return "image"
	case common.ComponentKindService:
		return "service"
	case common.ComponentKindEndpoint:
		return "endpoint"
	case common.ComponentKindKey:
		return "API key"
	default:
		return strings.ToLower(kind.Display())
	}
}

// IndefiniteArticle returns "a" or "an" for English prose before the given phrase.
func IndefiniteArticle(phrase string) string {
	phrase = strings.TrimSpace(phrase)
	if phrase == "" {
		return "a"
	}
	r := []rune(phrase)
	for i, ch := range r {
		if !unicode.IsLetter(ch) {
			continue
		}
		switch unicode.ToLower(ch) {
		case 'a', 'e', 'i', 'o', 'u':
			return "an"
		default:
			_ = i
			return "a"
		}
	}
	return "a"
}

func (cs *CommandSet[T, A, E]) componentLabel() string {
	return ComponentPlanLabel(cs.handler.ComponentKind())
}

func addSubcommandShort(label string) string {
	return fmt.Sprintf("Add %s %s to the project plan", IndefiniteArticle(label), label)
}

func editSubcommandShort(label string) string {
	return fmt.Sprintf("Edit %s %s in the project plan", IndefiniteArticle(label), label)
}

func deleteSubcommandShort(label string) string {
	return fmt.Sprintf("Plan %s %s for deletion", IndefiniteArticle(label), label)
}

func restoreSubcommandShort(label string) string {
	return fmt.Sprintf("Restore %s %s planned for deletion", IndefiniteArticle(label), label)
}

// PlanMutateLong explains that add/edit update the plan file and require deploy.
func PlanMutateLong() string {
	return fmt.Sprintf(`Updates %s. Run `+"`lvx plan`"+` to preview, then `+"`lvx deploy` to apply changes to your cloud provider.",
		defaults.PlanFileName)
}

// PlanDeleteLong explains on_deploy DELETE semantics.
func PlanDeleteLong() string {
	return fmt.Sprintf(`Marks the component for deletion in %s (on_deploy: DELETE). Deployed cloud resources remain until you run `+"`lvx plan`"+` and `+"`lvx deploy`"+`.`,
		defaults.PlanFileName)
}

// PlanRestoreLong explains clearing a planned deletion.
func PlanRestoreLong() string {
	return fmt.Sprintf(`Clears on_deploy: DELETE in %s for a component that was planned for removal.`,
		defaults.PlanFileName)
}

const rotateSubcommandLong = `Generate a new secret in your cloud provider and update auth manifests. Run ` + "`lvx deploy`" + ` to apply; existing tokens stop working after rotation completes.`
