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
	"strings"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/domain/components/model"
	runtimecomponent "lvx-deploy/internal/domain/components/runtime"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/id"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
	"lvx-deploy/internal/validation"
)

const defaultRuntimeRef = "vllm"

var (
	resolveModelForEnsure   modelRefResolver   = model.ResolveFromRefDetail
	resolveRuntimeForEnsure runtimeRefResolver = runtimecomponent.ResolveFromRefDetail
)

type modelRefResolver func(context.Context, string) (model.RefResolveDetail, error)
type runtimeRefResolver func(string, bool) (plan.RuntimeResolution, runtimecomponent.ResolveTrace, error)

func hydrateModelConfig(ctx context.Context, entry *plan.Model, includeMetadata bool) *plan.Model {
	if entry == nil || entry.Resolved == nil {
		return entry
	}
	hf := entry.Resolved.Source.HuggingFace
	if hf == nil || (!includeMetadata && hf.PipelineTag != "image-text-to-text" && hf.PipelineTag != "any-to-any") {
		return entry
	}
	copyEntry, resolution := *entry, *entry.Resolved
	resolution.Source = model.WithHFConfig(ctx, resolution.Source)
	copyEntry.Resolved = &resolution
	return &copyEntry
}

func ensureModel(ctx context.Context, project *types.Project, selector string) (*plan.Model, bool, error) {
	if selector == "" {
		return nil, false, fmt.Errorf("model reference is required")
	}

	if parsed, err := validation.ParseModelSource(selector); err == nil && parsed.IsLvxModelID {
		if found := findModelByID(project, selector); found != nil {
			return found, false, nil
		}
		return nil, false, fmt.Errorf("model %q not found in project", selector)
	}

	if found, err := command.ResolveModelPlanRef(project.Assets.Models, selector); err != nil {
		return nil, false, err
	} else if found != nil {
		if command.ModelMatchedByStoredRef(found, selector) && found.Resolved != nil {
			printUsingExistingModel(ctx, found)
		}
		return found, false, nil
	}

	if _, err := validation.ParseModelSource(selector); err == nil {
		return ensureModelFromHFSelector(ctx, project, selector)
	}

	return nil, false, fmt.Errorf("model %q not found in project", selector)
}

func ensureModelFromHFSelector(ctx context.Context, project *types.Project, selector string) (*plan.Model, bool, error) {
	if err := validation.HFModelRef(selector); err != nil {
		return nil, false, err
	}

	clioutput.PrintResolvingModel(ctx, selector)
	detail, err := resolveModelForEnsure(ctx, selector)
	if err != nil {
		return nil, false, fmt.Errorf("resolving HuggingFace model: %w", err)
	}
	resolved := detail.Resolution
	clioutput.PrintResolvedModelDetail(ctx, detail.RequestURL, detail.RawBody)
	clioutput.PrintResolvedModelSummary(ctx, detail.Resolution)

	if found := pickPreferredModel(findModelsByHFResolution(project, resolved), project.Assets.StateModels); found != nil {
		printUsingExistingModel(ctx, found)
		return found, false, nil
	}

	contentKey := resolved.Source.BuildContentKey()
	if sm := findReadyStateModelByContentKey(project.Assets.StateModels, contentKey); sm != nil {
		ephemeral := planModelFromReadyState(*sm, selector, resolved)
		printUsingExistingModel(ctx, &ephemeral)
		return &ephemeral, false, nil
	}

	ephemeral := newEphemeralHFModel(selector, resolved)
	return &ephemeral, false, nil
}

func findReadyStateModelByContentKey(stateModels []state.Model, contentKey string) *state.Model {
	if contentKey == "" {
		return nil
	}
	for i := range stateModels {
		sm := &stateModels[i]
		if sm.Status == state.ModelStatusReady && sm.Source.BuildContentKey() == contentKey {
			return sm
		}
	}
	return nil
}

func planModelFromReadyState(sm state.Model, ref string, resolved plan.ModelResolution) plan.Model {
	return plan.Model{
		Component: plan.Component{ID: sm.ID},
		Ref:       ref,
		Resolved:  &resolved,
	}
}

func newEphemeralHFModel(ref string, resolved plan.ModelResolution) plan.Model {
	return plan.Model{
		Component: plan.Component{
			ID: id.NewModelID(),
			Meta: common.ComponentMeta{
				CreatedAt: time.Now().UTC(),
			},
		},
		Ref:      ref,
		Resolved: &resolved,
	}
}

func ensureRuntime(ctx context.Context, _ *types.Project, selector string) (plan.RuntimeResolution, bool, error) {
	ref := strings.TrimSpace(selector)
	if ref == "" {
		ref = defaultRuntimeRef
	}
	return ensureRuntimeFromCatalogRef(ctx, ref)
}

func ensureRuntimeFromCatalogRef(ctx context.Context, ref string) (plan.RuntimeResolution, bool, error) {
	catalogRef, err := runtimeCatalogRef(ref)
	if err != nil {
		return plan.RuntimeResolution{}, false, err
	}

	clioutput.PrintResolvingRuntime(ctx, catalogRef)
	resolved, trace, err := resolveRuntimeCatalog(ctx, catalogRef)
	if err != nil {
		clioutput.PrintResolvedRuntimeDetail(ctx, trace.RequestURLs, trace.WireExchanges)
		return plan.RuntimeResolution{}, false, err
	}
	printResolvedRuntime(ctx, resolved, trace)
	return resolved, true, nil
}

func runtimeCatalogRef(ref string) (string, error) {
	catalogRef := validation.NormalizeRuntimeCatalogRef(ref)
	if err := validation.RuntimeRef(catalogRef); err != nil {
		return "", err
	}
	return catalogRef, nil
}

func resolveRuntimeCatalog(ctx context.Context, catalogRef string) (plan.RuntimeResolution, runtimecomponent.ResolveTrace, error) {
	return resolveRuntimeForEnsure(catalogRef, clioutput.ResolveDebug(ctx))
}

func printResolvedRuntime(ctx context.Context, resolved plan.RuntimeResolution, trace runtimecomponent.ResolveTrace) {
	if trace.GitHubLatestTag != "" {
		clioutput.PrintLatestRuntimeSelection(ctx, string(resolved.Runtime), resolved.Tag)
	}
	clioutput.PrintResolvedRuntimeDetail(ctx, trace.RequestURLs, trace.WireExchanges)
	clioutput.PrintResolvedRuntimeSummary(ctx, resolved, clioutput.RuntimeResolveSummaryInput{
		CatalogRef:       trace.CatalogRef,
		CatalogTaggedURI: trace.CatalogTaggedURI,
		RegistryTag:      trace.RegistryTag,
		GitHubLatestTag:  trace.GitHubLatestTag,
	})
}

// resolveRuntimeAndInstance resolves the runtime and the region GPU offerings together.
// The model is already known. Progress lines print before either network call, and the
// runtime summary and instance notice print after both calls return.
func resolveRuntimeAndInstance(ctx context.Context, project *types.Project, selector, explicitInstance string) (plan.RuntimeResolution, bool, instance.Choice, error) {
	ref := strings.TrimSpace(selector)
	if ref == "" {
		ref = defaultRuntimeRef
	}
	catalogRef, err := runtimeCatalogRef(ref)
	if err != nil {
		return plan.RuntimeResolution{}, false, instance.Choice{}, err
	}
	if strings.TrimSpace(explicitInstance) != "" {
		explicitInstance, err = instance.NormalizeType(flags.ImageInstanceType, explicitInstance)
		if err != nil {
			return plan.RuntimeResolution{}, false, instance.Choice{}, err
		}
	}

	clioutput.PrintResolvingRuntime(ctx, catalogRef)
	type runtimeResult struct {
		resolved plan.RuntimeResolution
		trace    runtimecomponent.ResolveTrace
		err      error
	}
	runtimeCh := make(chan runtimeResult, 1)
	go func() {
		resolved, trace, err := resolveRuntimeCatalog(ctx, catalogRef)
		runtimeCh <- runtimeResult{resolved: resolved, trace: trace, err: err}
	}()

	offerings := lookupRegionOfferings(ctx, project)
	runtime := <-runtimeCh
	if runtime.err != nil {
		clioutput.PrintResolvedRuntimeDetail(ctx, runtime.trace.RequestURLs, runtime.trace.WireExchanges)
		return plan.RuntimeResolution{}, false, instance.Choice{}, runtime.err
	}
	printResolvedRuntime(ctx, runtime.resolved, runtime.trace)

	choice, err := instance.ResolveImageOfferings(ctx, project, explicitInstance, offerings)
	if err != nil {
		return plan.RuntimeResolution{}, false, instance.Choice{}, err
	}
	return runtime.resolved, true, choice, nil
}

func findModelsByHFResolution(project *types.Project, resolved plan.ModelResolution) []*plan.Model {
	repoID := resolved.Source.HFRepoID()
	revision := resolved.Source.HFRevision()
	if repoID == "" || revision == "" {
		return nil
	}

	var matches []*plan.Model
	for i := range project.Assets.Models {
		m := &project.Assets.Models[i]
		if m.Resolved == nil {
			continue
		}
		if m.Resolved.Source.HFRepoID() == repoID && m.Resolved.Source.HFRevision() == revision {
			matches = append(matches, m)
		}
	}
	return matches
}

func pickPreferredModel(candidates []*plan.Model, stateModels []state.Model) *plan.Model {
	if len(candidates) == 0 {
		return nil
	}
	stateMap := make(map[string]state.Model, len(stateModels))
	for _, sm := range stateModels {
		stateMap[sm.ID] = sm
	}
	for _, candidate := range candidates {
		sm, ok := stateMap[candidate.ID]
		if ok && sm.Status == state.ModelStatusReady {
			return candidate
		}
	}
	return candidates[0]
}

func printUsingExistingModel(ctx context.Context, m *plan.Model) {
	label := m.ID
	if m.Name != "" {
		label = fmt.Sprintf("%s (%s)", m.Name, m.ID)
	}
	if m.Resolved != nil {
		if repoID := m.Resolved.Source.HFRepoID(); repoID != "" {
			if revision := m.Resolved.Source.HFRevision(); revision != "" {
				clioutput.PrintUsingExistingModel(ctx, fmt.Sprintf("%s [%s@%s]", label, repoID, revision))
				return
			}
			clioutput.PrintUsingExistingModel(ctx, fmt.Sprintf("%s [%s]", label, repoID))
			return
		}
	}
	clioutput.PrintUsingExistingModel(ctx, label)
}

func findModelByID(project *types.Project, id string) *plan.Model {
	for i := range project.Assets.Models {
		if project.Assets.Models[i].ID == id {
			return &project.Assets.Models[i]
		}
	}
	return nil
}

func findModelByName(project *types.Project, name string) *plan.Model {
	for i := range project.Assets.Models {
		if project.Assets.Models[i].Name == name {
			return &project.Assets.Models[i]
		}
	}
	return nil
}

func findModelByRef(project *types.Project, ref string) *plan.Model {
	for i := range project.Assets.Models {
		if project.Assets.Models[i].Ref == ref {
			return &project.Assets.Models[i]
		}
	}
	return nil
}

func modelReadyByContentKey(project *types.Project, contentKey string) bool {
	if contentKey == "" {
		return false
	}
	stateMap := make(map[string]state.Model, len(project.Assets.StateModels))
	for _, sm := range project.Assets.StateModels {
		stateMap[sm.ID] = sm
	}
	for i := range project.Assets.Models {
		pm := &project.Assets.Models[i]
		if pm.Resolved == nil || pm.Resolved.Source.BuildContentKey() != contentKey {
			continue
		}
		sm, ok := stateMap[pm.ID]
		if ok && sm.Status == state.ModelStatusReady {
			return true
		}
	}
	for _, sm := range project.Assets.StateModels {
		if sm.Status == state.ModelStatusReady && sm.Source.BuildContentKey() == contentKey {
			return true
		}
	}
	return false
}

var lookupRegionOfferings = instance.LoadOfferings
