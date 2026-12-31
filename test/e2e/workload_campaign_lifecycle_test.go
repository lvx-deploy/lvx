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

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

const (
	saveSetup   = "network provisioning"
	saveRemoval = "row removal"
	saveCleanup = "project teardown"
)

// Persist intent before local plan edits and before AWS mutations. The only
// allowed continuation of a destructive operation is forward to absence.
type campaignChange struct {
	Phase                       string
	Project, Bootstrap          string
	Scope                       string
	Components                  []string
	Plans                       map[string]string
	Row                         string
	Service                     concurrentServiceIdentity
	Image                       concurrentImageIdentity
	Passed                      []workloadResult
	Overlap                     workloadOverlapEvidence
	GeneratorRun, GeneratorRole string
}

func changeProject(project liveAWSProject, dir string) string {
	return activeDigest([]string{project.Dir, dir, project.ProjectID, project.Name, project.AccountID, project.Region, project.Profile})
}

func changeComponents(p plan.Project, s state.Project) []string {
	var ids []string
	for _, v := range p.Models {
		ids = append(ids, v.ID)
	}
	for _, v := range p.Images {
		ids = append(ids, v.ID)
	}
	for _, v := range p.Services {
		ids = append(ids, v.ID)
	}
	for _, v := range p.Endpoints {
		ids = append(ids, v.ID)
	}
	for _, v := range p.Keys {
		ids = append(ids, v.ID)
	}
	for _, v := range s.Models {
		ids = append(ids, v.ID)
	}
	for _, v := range s.Images {
		ids = append(ids, v.ID)
	}
	for _, v := range s.Services {
		ids = append(ids, v.ID)
	}
	for _, v := range s.Endpoints {
		ids = append(ids, v.ID)
	}
	for _, v := range s.Keys {
		ids = append(ids, v.ID)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// Only deletion intent and its update timestamp may change before a
// component disappears. Never copy credentials or raw plans into evidence.
func componentBindings(p plan.Project) map[string]string {
	out := map[string]string{}
	normalize := func(v *plan.Component) { v.OnDeploy = ""; v.Meta.UpdatedAt = nil }
	for _, v := range p.Images {
		normalize(&v.Component)
		out[v.ID] = activeDigest(v)
	}
	for _, v := range p.Models {
		normalize(&v.Component)
		out[v.ID] = activeDigest(v)
	}
	for _, v := range p.Services {
		normalize(&v.Component)
		out[v.ID] = activeDigest(v)
	}
	for _, v := range p.Endpoints {
		normalize(&v.Component)
		out[v.ID] = activeDigest(v)
	}
	for _, v := range p.Keys {
		normalize(&v.Component)
		out[v.ID] = activeDigest(v)
	}
	return out
}

func bootstrapIdentity(s state.Project) string {
	if s.Provider.AWS == nil || terminalShell(s) {
		return ""
	}
	a := s.Provider.AWS
	return activeDigest([]any{a.AutomationRoleARN, a.BootstrapStackName, a.BootstrapTemplateVersion, a.OperatorRoleARNs, a.SessionRoleARN, a.SessionInstanceProfileARN})
}

func changeScope(p plan.Project, s state.Project, kind string, x *campaignChange) string {
	if s.Provider.AWS == nil {
		return ""
	}
	if kind == saveCleanup {
		return activeDigest([]any{p.ID, p.Name, p.Provider, s.ID, s.Name, s.Provider.AWS.AccountID, s.Provider.AWS.Region})
	}
	// Ignore only the intents and components this operation can settle.
	p.Meta.UpdatedAt, p.Meta.FirstDeployedAt, p.Meta.LastDeployedAt = nil, nil, nil
	if kind == saveSetup {
		p.Network.Foundation.OnDeploy = ""
		p.Network.Edge.OnDeploy = ""
		if x.Phase == "network edit" {
			p.Network.Edge.Enabled = false
			p.Network.Edge.Egress.NAT.Mode = ""
		}
	} else {
		p.Services, p.Endpoints, p.Keys = nil, nil, nil
		p.Images = slices.DeleteFunc(slices.Clone(p.Images), func(i plan.Image) bool { return i.ID == x.Image.ImageID })
	}
	return activeDigest([]any{p, s.Provider.AWS.AutomationRoleARN, s.Provider.AWS.BootstrapStackName})
}

func (c *sharedWorkloadProject) newChange(kind, phase string) (*campaignPause, error) {
	p, err := c.repo.ReadPlan()
	if err != nil {
		return nil, err
	}
	s, err := c.repo.ReadState()
	if err != nil {
		return nil, err
	}
	x := &campaignChange{Phase: phase, Bootstrap: bootstrapIdentity(s), Project: changeProject(c.project, c.campaignDir), Components: changeComponents(p, s), Plans: componentBindings(p)}
	cp := &campaignPause{Reason: kind, Change: x, Built: len(c.ready), NAT: c.baseline.nat, CacheRepository: c.cacheRepository}
	if kind == saveRemoval {
		if c.active == nil {
			return nil, fmt.Errorf("missing service evidence before deletion")
		}
		x.Row, x.Passed, x.Overlap = c.active.Row, slices.Clone(c.active.Passed), c.active.Overlap
	}
	if kind == saveCleanup && c.generator != nil {
		x.GeneratorRun, x.GeneratorRole = c.generator.token, c.generator.hfRole
	}
	x.Scope = changeScope(p, s, kind, x)
	return cp, nil
}

func (c *sharedWorkloadProject) recordChange(cp *campaignPause, phase string) error {
	next := *cp
	x := *cp.Change
	x.Phase = phase
	next.Change = &x
	next.At = time.Now().UTC()
	next.Binding = activeDigest(x)
	if err := c.publish(&next); err != nil {
		return err
	}
	c.change = &next
	c.active = nil
	return recoveryEvent(c.dir, phase, "RECORDED")
}

func validateChangeHistory(r campaignResult, specs []workloadMatrixSpec) error {
	cp := r.Pause
	x := cp.Change
	if cp.Served < 0 || cp.Served > len(specs) || cp.Built < 0 || cp.Built > len(specs) || cp.Active != nil || x == nil || x.Project == "" || x.Scope == "" || cp.Binding != activeDigest(x) {
		return fmt.Errorf("invalid transition identity")
	}
	if len(r.Rows) != len(specs) {
		return fmt.Errorf("changed campaign size")
	}
	for i, s := range specs {
		if r.Rows[i].ID != s.Row.ID {
			return fmt.Errorf("changed campaign order")
		}
	}
	switch cp.Reason {
	case saveCleanup:
		if !slices.Contains([]string{"cleanup requested", "generator removed", "cascade requested", "cascade complete", "inventory pending"}, x.Phase) || (r.Teardown != "IN PROGRESS" && r.Teardown != "FAIL") {
			return fmt.Errorf("invalid cleanup checkpoint")
		}
		return nil
	case saveSetup:
		if !slices.Contains([]string{"network edit", "network planned", "network submitted", "network settled"}, x.Phase) || r.Setup != "IN PROGRESS" || cp.Built != 0 || cp.Served != 0 || r.Builds != "NOT RUN" {
			return fmt.Errorf("invalid network checkpoint")
		}
	case saveRemoval:
		if !slices.Contains([]string{"reset requested", "reset planned", "reset deployed", "row absent"}, x.Phase) || cp.Served < 0 || cp.Served >= len(specs) || !r.serviceReady(cp, len(specs)) || r.Setup != "PASS" || x.Row != specs[cp.Served].Row.ID || cp.NAT == "" {
			return fmt.Errorf("invalid reset checkpoint")
		}
		names := append([]string{"service and resume"}, compatibilityNames(specs[cp.Served].Row)...)
		if x.Service.EndpointURL != "" || x.Image.ImageID == "" || x.Service.ServiceID == "" || x.Service.EndpointID == "" || x.Service.KeyID == "" || x.Overlap.Control != specs[cp.Served].Row.OverlapControl || (x.Overlap.State != "already-suspended" && x.Overlap.State != "restored") || len(x.Passed) != len(names) || x.Image.AMI == "" || len(x.Image.SnapshotIDs) == 0 || x.Service.KeySecretARN == "" || x.Service.TargetGroupARN == "" || x.Service.ASGName == "" {
			return fmt.Errorf("missing reset evidence")
		}
		for i, v := range x.Passed {
			if v.Name != names[i] || v.ID != workloadStepID(v.Name) || v.Status != "PASS" {
				return fmt.Errorf("cannot resume failed checks")
			}
		}
	default:
		return fmt.Errorf("unknown campaign transition")
	}
	if r.Teardown != "NOT RUN" {
		return fmt.Errorf("teardown already started")
	}
	for i, row := range r.Rows {
		want := "NOT RUN"
		if i < cp.Served {
			want = "PASS"
		} else if i == cp.Served && cp.Reason == saveRemoval {
			want = "IN PROGRESS"
		}
		if row.Status != want {
			return fmt.Errorf("inconsistent row status")
		}
	}
	return nil
}

func (c *sharedWorkloadProject) checkChange(cp *campaignPause, p plan.Project, s state.Project) error {
	x := cp.Change
	if x.Project != changeProject(c.project, c.campaignDir) || x.Scope != changeScope(p, s, cp.Reason, x) {
		return fmt.Errorf("transition project or plan changed")
	}
	for _, id := range changeComponents(p, s) {
		if id == "" || !slices.Contains(x.Components, id) {
			return fmt.Errorf("unexpected component during recovery")
		}
	}
	for id, digest := range componentBindings(p) {
		if digest == "" || x.Plans[id] != digest {
			return fmt.Errorf("component configuration changed during recovery")
		}
	}
	if !(cp.Reason == saveCleanup && terminalShell(s)) && (x.Bootstrap == "" || x.Bootstrap != bootstrapIdentity(s)) {
		return fmt.Errorf("bootstrap identity changed")
	}
	if cp.Reason == saveCleanup {
		if p.OnDeploy != "" && p.OnDeploy != common.ActionDelete {
			return fmt.Errorf("conflicting project intent")
		}
		if terminalShell(s) && (x.GeneratorRun != "" || x.GeneratorRole != "") {
			return fmt.Errorf("generator cleanup unverified after bootstrap removal")
		}
		return nil
	}
	if p.OnDeploy != "" {
		return fmt.Errorf("project deletion already planned")
	}
	if cp.Reason == saveSetup {
		if (!p.Network.Edge.Enabled && x.Phase != "network edit") || !emptyWorkloads(p, s) || len(p.Models)+len(s.Models) > 0 || p.Network.Foundation.OnDeploy == common.ActionDelete || p.Network.Edge.OnDeploy == common.ActionDelete || p.Network.Edge.WAF.Enabled || !p.Network.FoundationDesired() || (p.Network.Edge.Enabled && p.Network.Edge.Egress.NAT.Mode != "single") {
			return fmt.Errorf("unexpected network recovery scope")
		}
		if s.ActiveDeployment != nil {
			for _, op := range s.ActiveDeployment.Scope {
				if op.Kind != common.ComponentKindNetwork || strings.EqualFold(op.Action, "delete") {
					return fmt.Errorf("unrelated deployment during setup")
				}
			}
		}
		return nil
	}
	return validateRemovalScope(x, p, s)
}

// deploymentScope adds a project-wide auth reconciliation to changes
// involving services, endpoints or keys. Accept that exact companion only
// alongside a matching operation on this row, never as independent work.
func validateServingDeployment(d *state.ActiveDeployment, owners map[common.ComponentKind]string, action string) error {
	if d == nil {
		return nil
	}
	seen := make(map[common.ComponentKind]bool)
	serving := false
	for _, op := range d.Scope {
		if seen[op.Kind] {
			return fmt.Errorf("duplicate component in serving deployment")
		}
		seen[op.Kind] = true
		if op.Kind == common.ComponentKindAuthManifest && op.ID == planner.AuthManifestsComponentID && op.Action == "apply" {
			continue
		}
		if op.ID == "" || owners[op.Kind] != op.ID || op.Action != action {
			return fmt.Errorf("unrelated operation in serving deployment")
		}
		switch op.Kind {
		case common.ComponentKindService, common.ComponentKindEndpoint, common.ComponentKindKey:
			serving = true
		}
	}
	if len(d.Scope) == 0 || (seen[common.ComponentKindAuthManifest] && !serving) {
		return fmt.Errorf("missing serving operation in deployment")
	}
	return nil
}

func validateRemovalScope(x *campaignChange, p plan.Project, s state.Project) error {
	v := x.Service
	if len(p.Services) > 1 || len(p.Endpoints) > 1 || len(p.Keys) > 1 || len(s.Services) > 1 || len(s.Endpoints) > 1 || len(s.Keys) > 1 {
		return fmt.Errorf("unexpected serving branch")
	}
	valid := func(id, want string, intent common.Action) bool {
		return id == want && (intent == "" || intent == common.ActionDelete)
	}
	if len(p.Services) > 0 && (!valid(p.Services[0].ID, v.ServiceID, p.Services[0].OnDeploy) || p.Services[0].ImageID != x.Image.ImageID) ||
		len(p.Endpoints) > 0 && (!valid(p.Endpoints[0].ID, v.EndpointID, p.Endpoints[0].OnDeploy) || p.Endpoints[0].ServiceID != v.ServiceID) ||
		len(p.Keys) > 0 && (!valid(p.Keys[0].ID, v.KeyID, p.Keys[0].OnDeploy) || p.Keys[0].EndpointID != v.EndpointID) ||
		len(s.Services) > 0 && s.Services[0].ID != v.ServiceID || len(s.Endpoints) > 0 && s.Endpoints[0].ID != v.EndpointID || len(s.Keys) > 0 && s.Keys[0].ID != v.KeyID {
		return fmt.Errorf("row identity or deletion intent changed")
	}
	if len(s.Services) == 1 && s.Services[0].AWS != nil && s.Services[0].AWS.DeployJournal != nil {
		r := s.Services[0].AWS.DeployJournal.Resources
		group := r[types.ResourceKeyServiceASG]
		if name := firstNonEmpty(group.Name, group.ID); name != "" && name != v.ASGName {
			return fmt.Errorf("scaling group changed")
		}
		if arn := r[types.ResourceKeyServiceTG].ARN; arn != "" && arn != v.TargetGroupARN {
			return fmt.Errorf("target group changed")
		}
	}
	if len(s.Keys) == 1 && s.Keys[0].AWS != nil && s.Keys[0].AWS.SecretARN != "" && s.Keys[0].AWS.SecretARN != v.KeySecretARN {
		return fmt.Errorf("key changed")
	}
	if len(s.Endpoints) == 1 && s.Endpoints[0].AWS != nil && s.Endpoints[0].AWS.TargetGroupARN != "" && s.Endpoints[0].AWS.TargetGroupARN != v.TargetGroupARN {
		return fmt.Errorf("endpoint changed")
	}
	imgState := observeLiveImage(s, x.Image.ImageID)
	if imgState.AMI != "" && imgState.AMI != x.Image.AMI {
		return fmt.Errorf("image changed")
	}
	for _, snap := range imgState.SnapshotIDs {
		if !slices.Contains(x.Image.SnapshotIDs, snap) {
			return fmt.Errorf("unexpected snapshot")
		}
	}
	for _, img := range p.Images {
		if img.ID == x.Image.ImageID && !valid(img.ID, x.Image.ImageID, img.OnDeploy) {
			return fmt.Errorf("image intent changed")
		}
	}
	owners := map[common.ComponentKind]string{
		common.ComponentKindImage:    x.Image.ImageID,
		common.ComponentKindService:  v.ServiceID,
		common.ComponentKindKey:      v.KeyID,
		common.ComponentKindEndpoint: v.EndpointID,
	}
	return validateServingDeployment(s.ActiveDeployment, owners, "delete")
}

// A retained shell after cascade is only valid for final read-only checks.
func terminalShell(s state.Project) bool {
	a := s.Provider.AWS
	return a != nil && a.AccountID != "" && a.Region != "" && a.AutomationRoleARN == "" && a.BootstrapStackName == "" && a.BootstrapTemplateVersion == "" && len(a.OperatorRoleARNs) == 0 && a.SessionRoleARN == "" && a.SessionInstanceProfileARN == ""
}

func campaignProjectForCleanup(dir, id string) (liveAWSProject, error) {
	project, err := loadLiveAWSProject(dir, id)
	if err == nil {
		return project, nil
	}
	if dir == "" || id == "" {
		return project, err
	}
	dir, e := filepath.Abs(dir)
	if e != nil {
		return project, err
	}
	repo := repository.NewWithPaths(filepath.Join(dir, defaults.PlanFileName), filepath.Join(dir, defaults.StateFileName))
	p, e := repo.ReadPlan()
	if e != nil || p.ID != id || p.Provider.AWS == nil {
		return project, err
	}
	s, e := repo.ReadState()
	if e != nil || s.ID != id || s.Name != p.Name || !terminalShell(s) || p.Provider.AWS.Region != s.Provider.AWS.Region {
		return project, err
	}
	profile, e := resolveLiveAWSProfile(dir, p, os.Getenv)
	if e != nil {
		return project, e
	}
	return liveAWSProject{Dir: dir, ProjectID: id, Name: p.Name, AccountID: s.Provider.AWS.AccountID, Region: s.Provider.AWS.Region, Profile: profile}, nil
}

func (c *sharedWorkloadProject) restoreChange(ctx context.Context, p plan.Project, s state.Project, cp *campaignPause, cleanup bool) error {
	if err := c.checkChange(cp, p, s); err != nil {
		return err
	}
	if err := c.checkReadAccess(ctx); err != nil {
		return err
	}
	x := cp.Change
	c.change = cp
	c.baseline.nat = cp.NAT
	if cp.Reason == saveCleanup {
		if !cleanup {
			return fmt.Errorf("teardown can only continue with cleanup")
		}
		if x.GeneratorRun != "" {
			if !generatorRunID.MatchString(x.GeneratorRun) {
				return fmt.Errorf("invalid original generator")
			}
			if x.GeneratorRole != "" && !slices.ContainsFunc(x.Components, func(id string) bool {
				return strings.HasPrefix(id, "srv-") && x.GeneratorRole == defaults.ServiceAWSResourceName(c.project.ProjectID, id)
			}) {
				return fmt.Errorf("unverified generator role")
			}
			c.generator = &workloadGenerator{scope: c.scope, runner: c.runner, account: c.project.AccountID, token: x.GeneratorRun, hfRole: x.GeneratorRole}
		}
		return nil
	}
	if cleanup {
		return nil
	}
	if cp.Reason == saveSetup {
		if err := c.verifyProvisioning(ctx, p, s); err != nil {
			return err
		}
		return c.preflight(ctx, c.base)
	}
	return nil
}

func (c *sharedWorkloadProject) verifyProvisioning(ctx context.Context, p plan.Project, s state.Project) error {
	if err := c.verifyIdleInventory(ctx); err != nil {
		return err
	}
	tag := "Name=tag:lvx-deploy:project_id,Values=" + c.project.ProjectID
	vpcs, err := c.query(ctx, "ec2", "describe-vpcs", "--filters", tag, "--query", "Vpcs[].VpcId")
	if err != nil {
		return err
	}
	var vpc string
	if s.Network.AWS != nil {
		vpc = s.Network.AWS.Foundation.VPC.ID
	}
	if (vpc == "" && len(vpcs) != 0) || (vpc != "" && !slices.Equal(vpcs, []string{vpc})) {
		return fmt.Errorf("VPC inventory disagrees with the network journal")
	}
	var subnets, gateways []string
	if s.Network.AWS != nil {
		f := s.Network.AWS.Foundation
		if f.IGW.ID != "" {
			gateways = append(gateways, f.IGW.ID)
		}
		for _, sub := range f.Subnets {
			if sub.ID != "" {
				subnets = append(subnets, sub.ID)
			}
		}
	}
	for _, check := range []struct {
		operation, query string
		want             []string
	}{
		{"describe-subnets", "Subnets[].SubnetId", subnets},
		{"describe-internet-gateways", "InternetGateways[].InternetGatewayId", gateways},
	} {
		got, e := c.query(ctx, "ec2", check.operation, "--filters", tag, "--query", check.query)
		slices.Sort(got)
		slices.Sort(check.want)
		if e != nil || !slices.Equal(got, check.want) {
			return fmt.Errorf("network inventory disagrees with journal during %s", check.operation)
		}
	}
	if !p.Network.Edge.Enabled && validateCampaignStart(p, s) != nil {
		return fmt.Errorf("unsettled network without edge intent")
	}
	return checkWorkloadAudit("network-recovery", c.h.RunLiveContext(ctx, "project", "audit"))
}

func (c *sharedWorkloadProject) deployRemoval(ctx context.Context) error {
	result := c.h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
	if result.ExitCode == 0 {
		return nil
	}
	if c.holdActive && c.change != nil && c.change.Reason == saveRemoval && campaignSSOFailure(result) {
		return errActiveExpired
	}
	return fmt.Errorf("remove original workload")
}

// Continue a previously approved row deletion without running any service tests.
// The original capture and passed checks remain in the prior invocation.
func (c *sharedWorkloadProject) finishRemoval(ctx context.Context, spec workloadMatrixSpec, dir string) error {
	cp := c.change
	x := cp.Change
	start := time.Now()
	p, s, err := c.read()
	if err != nil {
		return err
	}
	if err = c.checkChange(cp, p, s); err != nil {
		return err
	}
	planned, found := false, false
	for _, img := range p.Images {
		if img.ID == x.Image.ImageID {
			found = true
			planned = img.OnDeploy == common.ActionDelete
		}
	}
	if found && !planned {
		if x.Phase != "reset requested" || s.ActiveDeployment != nil || len(s.Services) != 1 || len(p.Services) != 1 {
			return fmt.Errorf("missing deletion intent for interrupted reset")
		}
		if c.h.RunLiveContext(ctx, "image", "delete", x.Image.ImageID, "--cascade", "--yes").ExitCode != 0 {
			return fmt.Errorf("resume row deletion planning")
		}
		planned = true
	}
	if planned {
		detached := hasDeletingService(s)
		if x.Phase == "reset deployed" || x.Phase == "row absent" {
			return fmt.Errorf("deletion intent reappeared")
		}
		if err := c.recordChange(cp, "reset planned"); err != nil {
			return err
		}
		if err := c.deployRemoval(ctx); err != nil {
			return err
		}
		if detached {
			after, st, e := c.read()
			if e != nil || c.checkChange(cp, after, st) != nil {
				return fmt.Errorf("cannot verify remaining deletion scope")
			}
			if slices.ContainsFunc(after.Images, func(img plan.Image) bool { return img.ID == x.Image.ImageID && img.OnDeploy == common.ActionDelete }) {
				if len(st.Services) != 0 || st.ActiveDeployment != nil {
					return fmt.Errorf("service removal did not settle")
				}
				if err := c.deployRemoval(ctx); err != nil {
					return err
				}
			}
		}
	}
	p, s, err = c.read()
	if err != nil {
		return err
	}
	if err = c.checkChange(cp, p, s); err != nil {
		return err
	}
	if err = c.recordChange(cp, "reset deployed"); err != nil {
		return err
	}
	remaining := campaignPause{Reason: saveReset, Served: cp.Served + 1, Built: cp.Built - 1, NAT: cp.NAT, CacheRepository: cp.CacheRepository}
	if err = c.restoreImages(p, s, c.specs, remaining); err != nil {
		return err
	}
	if err = c.verifyRowRemoval(ctx, x.Image, x.Service); err != nil {
		return err
	}
	if err = c.verifyResume(ctx, &remaining); err != nil {
		return err
	}
	checks := append(slices.Clone(x.Passed), workloadResult{ID: workloadStepID("row cleanup and shared project verification"), Name: "row cleanup and shared project verification", Status: "PASS", ElapsedMS: time.Since(start).Milliseconds()})
	data, err := json.MarshalIndent(map[string]any{"schema_version": 1, "shared_project": true, "resumed_reset": true, "source_commit": strings.TrimSpace(string(c.commit)), "cli_sha256": c.cliHash, "sidecar_sha256": c.sidecarHash, "row": spec.Row.ID, "manifest_sha256": spec.ManifestSHA256, "model": spec.Row.Model, "model_revision": spec.Revision, "runtime_digest": spec.RuntimeDigest, "overlap_control": x.Overlap, "results": checks}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "results.json"), data, 0600)
}

func hasDeletingService(s state.Project) bool {
	return slices.ContainsFunc(s.Services, func(v state.Service) bool { return v.Status == state.ServiceStatusDeleting })
}

func (c *sharedWorkloadProject) finishTeardown(ctx context.Context) error {
	p, err := c.repo.ReadPlan()
	if err != nil {
		return err
	}
	s, err := c.repo.ReadState()
	if err != nil {
		return err
	}
	if c.change != nil && c.change.Reason == saveCleanup {
		if err := c.checkChange(c.change, p, s); err != nil {
			return err
		}
	}
	record := func(phase string) error {
		if c.change == nil || c.change.Reason != saveCleanup {
			return nil
		}
		return c.recordChange(c.change, phase)
	}
	var problems error
	if c.generator != nil {
		if err := c.generator.cleanupAndRevoke(ctx); err != nil {
			problems = err
		} else {
			c.generator = nil
			if c.change != nil {
				updated := *c.change.Change
				updated.GeneratorRole, updated.GeneratorRun = "", ""
				copyPoint := *c.change
				copyPoint.Change = &updated
				c.change = &copyPoint
				problems = errors.Join(problems, record("generator removed"))
			}
		}
	}
	// Never ask the CLI to re-create a previously deleted bootstrap stack.
	if !terminalShell(s) {
		if c.change != nil && (c.change.Change.Phase == "inventory pending" || c.change.Change.Phase == "cascade complete") {
			return fmt.Errorf("bootstrap identity reappeared after deletion")
		}
		problems = errors.Join(problems, record("cascade requested"))
		pre, cancel := context.WithTimeout(ctx, 2*time.Minute)
		auditErr := checkWorkloadAudit("pre-teardown", c.h.RunLiveContext(pre, "project", "audit"))
		problems = errors.Join(problems, auditErr, recordDisposition(c.dir, "pre-deletion audit", auditErr))
		cancel()
		if p.OnDeploy == common.ActionDelete {
			if c.h.RunLiveContextAttached(ctx, "deploy", "--yes", "--keep-local-files", "--wait-services").ExitCode != 0 {
				return errors.Join(problems, fmt.Errorf("continue pending project deletion"))
			}
			if hasDeletingService(s) {
				after, e := c.repo.ReadPlan()
				st, se := c.repo.ReadState()
				if e != nil || se != nil || c.change == nil || c.checkChange(c.change, after, st) != nil {
					return errors.Join(problems, fmt.Errorf("cannot verify queued cascade"))
				}
				if !terminalShell(st) {
					if after.OnDeploy != common.ActionDelete || len(st.Services) != 0 || st.ActiveDeployment != nil {
						return errors.Join(problems, fmt.Errorf("queued cascade did not settle"))
					}
					if c.h.RunLiveContextAttached(ctx, "deploy", "--yes", "--keep-local-files", "--wait-services").ExitCode != 0 {
						return errors.Join(problems, fmt.Errorf("finish queued project deletion"))
					}
				}
			}
		} else {
			target := liveCleanupTarget{ProjectID: c.project.ProjectID, Kind: common.ComponentKindProject, ComponentID: c.project.ProjectID}
			if err := modelDiversityCleanupAction(c.h, c.repo)(ctx, target); err != nil {
				return errors.Join(problems, err)
			}
		}
		current, err := c.repo.ReadState()
		if err != nil || !terminalShell(current) {
			return errors.Join(problems, fmt.Errorf("bootstrap deletion unverified"))
		}
		problems = errors.Join(problems, record("cascade complete"))
	}
	problems = errors.Join(problems, record("inventory pending"))
	return errors.Join(problems, verifyWorkloadCleanup(ctx, c.h, c.runner, c.scope, c.project.AccountID, concurrentImageIdentity{}, concurrentServiceIdentity{}))
}
