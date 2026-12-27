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
	"strings"

	"lvx-deploy/internal/planentry"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

// EntryDiffContext supplies plan/state merge data for operation entry diffs.
type EntryDiffContext struct {
	Diff *planner.DiffResult
}

// EntryDiffForOperation builds before/after plan entry values for YAML diff rendering.
func EntryDiffForOperation(op planner.Operation, ctx EntryDiffContext) (before, after any, ok bool) {
	if ctx.Diff == nil {
		return nil, nil, false
	}
	if skipOperationEntryDiff(op) {
		return nil, nil, false
	}

	switch op.ComponentType {
	case common.ComponentKindService:
		svc, okSvc := op.Component.(types.Service)
		if !okSvc {
			return nil, nil, false
		}
		return entryDiffForService(op.Action, svc)
	case common.ComponentKindEndpoint:
		ept, okEpt := op.Component.(types.Endpoint)
		if !okEpt {
			return nil, nil, false
		}
		return entryDiffForEndpoint(op, ept)
	case common.ComponentKindKey:
		key, okKey := op.Component.(types.Key)
		if !okKey {
			return nil, nil, false
		}
		return entryDiffForKey(op.Action, key)
	case common.ComponentKindModel:
		mdl, okMdl := op.Component.(plantypes.Model)
		if !okMdl {
			return nil, nil, false
		}
		return entryDiffForModel(op.Action, mdl)
	case common.ComponentKindImage:
		img, okImg := op.Component.(plantypes.Image)
		if !okImg {
			return nil, nil, false
		}
		return entryDiffForImage(op.Action, img, ctx)
	case common.ComponentKindCredentials:
		return entryDiffForCredentials(op, ctx)
	case common.ComponentKindNetwork:
		return entryDiffForNetwork(op)
	case common.ComponentKindProject:
		return entryDiffForProject(op, ctx)
	default:
		return nil, nil, false
	}
}

func skipOperationEntryDiff(op planner.Operation) bool {
	if op.ComponentType == common.ComponentKindCredentials ||
		op.ComponentType == common.ComponentKindNetwork {
		return false
	}
	switch op.Action {
	case common.ActionRotate:
		return true
	}
	switch op.ComponentType {
	case common.ComponentKindProjectStorage,
		common.ComponentKindStagingWorker,
		common.ComponentKindAuthManifest:
		return true
	case common.ComponentKindProject:
		return op.ComponentID != planner.ProjectComponentID
	}
	if op.ComponentID != "" && planner.IsSyntheticComponentID(op.ComponentID) {
		return true
	}
	return false
}

func entryDiffForService(action common.Action, svc types.Service) (before, after any, ok bool) {
	entry := planentry.ServiceFromRuntime(svc)
	switch action {
	case common.ActionCreate:
		return nil, entry, true
	case common.ActionDelete:
		return entry, nil, true
	case common.ActionUpdate:
		asgPending, policyPending := servicescaling.ReconcilePending(
			svc.State.ReconciledScaling,
			svc.Plan.Scaling,
			true,
		)
		loggingPending := !svc.State.ReconciledLogging.Matches(svc.Plan.Logging)
		if !asgPending && !policyPending && !loggingPending {
			return nil, nil, false
		}
		before := serviceEntryBeforeUpdate(svc)
		after := serviceEntryAfterUpdate(svc)
		return before, after, true
	default:
		return nil, nil, false
	}
}

func serviceEntryBeforeUpdate(svc types.Service) plantypes.Service {
	entry := planentry.ServiceFromRuntime(svc)
	if rec := svc.State.ReconciledScaling; rec != nil {
		entry.Scaling = plantypes.ServiceScaling{
			MinInstances:      rec.MinInstances,
			MaxInstances:      rec.MaxInstances,
			ConcurrencyTarget: rec.ConcurrencyTarget,
		}
	}
	// No record means the service predates usage logging: nothing is deployed yet.
	entry.Logging = plantypes.ServiceLogging{Usage: plantypes.UsageLogging{Enabled: new(bool), RetentionDays: plantypes.DefaultUsageLogRetentionDays}}
	if rec := svc.State.ReconciledLogging; rec != nil {
		enabled := rec.UsageEnabled
		entry.Logging = plantypes.ServiceLogging{Usage: plantypes.UsageLogging{Enabled: &enabled, RetentionDays: rec.UsageRetentionDays}}
	}
	entry.OnDeploy = ""
	return entry
}

func serviceEntryAfterUpdate(svc types.Service) plantypes.Service {
	entry := planentry.ServiceFromRuntime(svc)
	entry.OnDeploy = ""
	return entry
}

func entryDiffForEndpoint(op planner.Operation, ept types.Endpoint) (before, after any, ok bool) {
	if op.Rewire {
		return nil, nil, false
	}
	entry := planentry.EndpointFromRuntime(ept)
	switch op.Action {
	case common.ActionCreate:
		return nil, entry, true
	case common.ActionDelete:
		return entry, nil, true
	default:
		return nil, nil, false
	}
}

func entryDiffForKey(action common.Action, key types.Key) (before, after any, ok bool) {
	entry := planentry.KeyFromRuntime(key)
	switch action {
	case common.ActionCreate:
		return nil, entry, true
	case common.ActionDelete:
		return entry, nil, true
	default:
		return nil, nil, false
	}
}

func entryDiffForModel(action common.Action, mdl plantypes.Model) (before, after any, ok bool) {
	switch action {
	case common.ActionDelete:
		return mdl, nil, true
	case common.ActionStaging:
		return nil, mdl, true
	default:
		return nil, nil, false
	}
}

func entryDiffForImage(action common.Action, img plantypes.Image, ctx EntryDiffContext) (before, after any, ok bool) {
	switch action {
	case common.ActionDelete:
		return img, nil, true
	case common.ActionStaging:
		if ctx.Diff != nil && ctx.Diff.Plan != nil {
			if si, found := findStateImage(ctx.Diff.Plan, img.ID); found && imageFingerprintRebuildPending(img, si) {
				before := imageEntryBeforeRebuild(img, si)
				after := img
				return before, after, true
			}
		}
		return nil, img, true
	default:
		return nil, nil, false
	}
}

func indentPlanEntryDiffBlock(indent, formatted string) string {
	formatted = strings.TrimSuffix(formatted, "\n")
	if formatted == "" {
		return ""
	}
	lines := strings.Split(formatted, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = indent + line
		}
	}
	return strings.Join(lines, "\n")
}
