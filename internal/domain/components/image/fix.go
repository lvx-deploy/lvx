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
	"context"
	"fmt"
	"maps"
	"slices"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/inferencefix"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/validation"
)

// Edits and retries use the pinned plan and never consult the catalog.
func (o *ImageAddOptions) settingsForAdd(ctx context.Context, target catalog.InferenceTarget) (plan.ImageInference, error) {
	local, err := inferencefix.List()
	if err != nil {
		clioutput.WarnNotice(ctx, "Skipping local inference fixes. %v", err)
	}
	matches := inferencefix.Matches(target, local, inferencefix.CommunityForAdd(ctx))
	return o.selectSettings(ctx, target, matches, inferencefix.CanPrompt())
}

func (o *ImageAddOptions) selectSettings(ctx context.Context, target catalog.InferenceTarget, matches []inferencefix.Match, interactive bool) (plan.ImageInference, error) {
	o.appliedFixes = nil
	args, removed, err := validation.RuntimeArgEdits(o.RuntimeArgs, o.RemoveRuntimeArgs)
	if err != nil {
		return plan.ImageInference{}, err
	}
	settings := plan.ImageInference{RuntimeArgs: args}
	prompt := interactive && !o.SkipConfirm()
nextMatch:
	for _, m := range matches {
		for name := range m.Inference.RuntimeArgs {
			if _, specified := args[name]; specified || slices.Contains(removed, name) {
				continue nextMatch
			}
		}
		if !confirmFix(ctx, target, m, prompt) {
			continue
		}

		maps.Copy(args, m.Inference.RuntimeArgs)
		detail := m.Source + " • " + m.Change()
		if m.Kind == inferencefix.DifferentVersion {
			detail += fmt.Sprintf(" (confirmed from %s@%s)", m.Runtime, m.Tag)
		}
		o.appliedFixes = append(o.appliedFixes, detail)
	}
	return settings, nil
}

func confirmFix(ctx context.Context, target catalog.InferenceTarget, m inferencefix.Match, prompt bool) bool {
	source := m.Source
	if m.Unclassified() {
		source += " • The original startup failure was unrecognized. The cause is unconfirmed."
	}
	if m.Alternative != "" {
		clioutput.InfoNotice(ctx, "%s • A build of %s with %s@%s recovered after switching from %s to %s. Hardware and cost can differ. Keeping %s.", source, target.RepoID, m.Runtime, m.Tag, m.InstanceType, m.Alternative, target.InstanceType)
		return false
	}
	if m.Kind == inferencefix.DifferentInstance {
		clioutput.InfoNotice(ctx, "%s • Related fix for %s with %s@%s on %s. The build succeeded with %s. Your build uses %s, so this fix was skipped.", source, target.RepoID, m.Runtime, m.Tag, m.InstanceType, m.Change(), target.InstanceType)
		return false
	}
	if m.Kind == inferencefix.Exact && m.Automatic {
		return true
	}

	var notice string
	if m.Kind == inferencefix.DifferentVersion {
		notice = fmt.Sprintf("%s • Related fix for %s on %s. A build with %s@%s succeeded with %s. This fix is unverified with %s@%s.", source, target.RepoID, target.InstanceType, m.Runtime, m.Tag, m.Change(), target.Runtime, target.Tag)
	} else {
		notice = fmt.Sprintf("%s • A previous build on %s recovered with %s.", source, target.InstanceType, m.Change())
	}
	if !prompt {
		notice += " To try it, pass the flag explicitly."
	}
	clioutput.InfoNotice(ctx, "%s", notice)
	return prompt && clioutput.FromContext(ctx).Confirm(fmt.Sprintf("Apply %s to this image?", m.Change()))
}
