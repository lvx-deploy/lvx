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
	"slices"
	"strings"
	"time"

	"lvx-deploy/internal/defaults"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// Stable cloud identities, not timestamps, journals or mutable component counts.
type campaignBaseline struct {
	vpc, lb, nat, bucket, role string
	subnets                    []string
}

func inspectCampaignBaseline(p plan.Project, s state.Project, models map[string]string, previous campaignBaseline) (campaignBaseline, error) {
	var b campaignBaseline
	net := s.Network.AWS
	if !emptyWorkloads(p, s) || p.OnDeploy != "" || s.ActiveDeployment != nil || s.Network.Status != state.NetworkStatusReady ||
		net == nil || !s.Network.EdgeResourcesPresent() || !p.Network.FoundationDesired() || p.Network.Foundation.OnDeploy != "" ||
		!p.Network.Edge.Enabled || p.Network.Edge.OnDeploy != "" || p.Network.Edge.WAF.Enabled || p.Network.Edge.Egress.NAT.Mode != "single" ||
		s.Provider.AWS == nil || s.Provider.AWS.TempEC2Workers.HasActiveStagingWorkers() {
		return b, fmt.Errorf("shared project has unsettled network or residual workload")
	}
	b.vpc, b.lb = net.Foundation.VPC.ID, net.Edge.LoadBalancer.ARN
	b.bucket, b.role = s.Provider.AWS.Storage.BucketName, s.Provider.AWS.AutomationRoleARN
	for _, subnet := range net.Foundation.Subnets {
		if subnet.ID == "" {
			return b, fmt.Errorf("missing campaign subnet")
		}
		b.subnets = append(b.subnets, subnet.ID)
	}
	slices.Sort(b.subnets)
	if b.vpc == "" || b.role == "" || len(b.subnets) == 0 || (len(models) > 0 && b.bucket == "") {
		return b, fmt.Errorf("incomplete shared resources")
	}
	if previous.vpc != "" && (b.vpc != previous.vpc || b.lb != previous.lb || b.role != previous.role || !slices.Equal(b.subnets, previous.subnets) || (previous.bucket != "" && previous.bucket != b.bucket)) {
		return b, fmt.Errorf("shared project identity drift")
	}
	// Allow only ready weights produced by this campaign. Never accept a
	// different checkpoint just because it has the same display name.
	if len(s.Models) != len(models) || len(p.Models) != len(models) {
		return b, fmt.Errorf("unexpected retained model count")
	}
	ready := map[string]bool{}
	for _, m := range s.Models {
		pin := m.Source.HFRepoID() + ":" + m.Source.HFRevision()
		if m.Status != state.ModelStatusReady || m.ID == "" || models[pin] != m.ID || ready[m.ID] {
			return b, fmt.Errorf("unapproved or unready retained model")
		}
		ready[m.ID] = true
	}
	for _, m := range p.Models {
		if !ready[m.ID] || m.Resolved == nil || m.OnDeploy != "" || models[m.Resolved.Source.HFRepoID()+":"+m.Resolved.Source.HFRevision()] != m.ID {
			return b, fmt.Errorf("retained model plan does not match state")
		}
		delete(ready, m.ID)
	}
	return b, nil
}

func (c *sharedWorkloadProject) verifyBaseline(ctx context.Context) error {
	p, s, err := c.read()
	if err != nil {
		return err
	}
	b, err := c.idleBaseline(p, s)
	if err != nil {
		return err
	}
	return c.verifySharedResources(ctx, b, c.base)
}

func (c *sharedWorkloadProject) verifySharedResources(ctx context.Context, b campaignBaseline, cfg liveScenarioPreflightConfig) error {
	if err := c.preflight(ctx, cfg); err != nil {
		return err
	}
	if result := c.h.RunLiveContext(ctx, "plan"); result.ExitCode != 0 || !strings.Contains(result.Output, "Result: NO CHANGES (0 operations)") {
		return fmt.Errorf("shared project has pending operations")
	}
	audit := c.h.RunLiveContext(ctx, "project", "audit")
	auditErr := checkWorkloadAudit("shared", audit)
	if errors.Is(auditErr, errRecordedAudit) && campaignSSOFailure(audit) {
		auditErr = errors.Join(errCampaignSSO, auditErr)
	}
	return errors.Join(auditErr, c.verifySharedInventory(ctx, b))
}

func (c *sharedWorkloadProject) verifySharedInventory(ctx context.Context, b campaignBaseline) error {
	// An unchanged local plan does not establish live ALB or NAT readiness.
	vpc := "Name=vpc-id,Values=" + b.vpc
	ids, err := c.query(ctx, "ec2", "describe-nat-gateways", "--filter", vpc, "Name=state,Values=available", "--query", "NatGateways[].NatGatewayId")
	if err != nil || len(ids) != 1 || ids[0] == "" || (c.baseline.nat != "" && ids[0] != c.baseline.nat) {
		return fmt.Errorf("shared NAT gateway unavailable or changed")
	}
	b.nat = ids[0]
	states, err := c.query(ctx, "elbv2", "describe-load-balancers", "--load-balancer-arns", b.lb, "--query", "LoadBalancers[].State.Code")
	if err != nil || !slices.Equal(states, []string{"active"}) {
		return fmt.Errorf("shared load balancer unavailable")
	}
	if b.bucket != "" {
		base, err := liveAWSInventoryBaseArgs(c.scope)
		if err != nil {
			return err
		}
		if _, err = c.runner.Run(ctx, "aws", append([]string{"s3api", "head-bucket", "--bucket", b.bucket, "--expected-bucket-owner", c.project.AccountID}, base...)...); err != nil {
			return fmt.Errorf("shared storage unavailable")
		}
	}
	if c.cacheRepository != "" {
		digests, err := c.query(ctx, "ecr", "describe-images", "--repository-name", c.cacheRepository, "--image-ids", "imageDigest="+c.runtimeDigest, "--query", "imageDetails[].imageDigest")
		if err != nil || !slices.Equal(digests, []string{c.runtimeDigest}) {
			return fmt.Errorf("project runtime cache did not retain the approved digest")
		}
	}
	c.baseline = b
	return nil
}

func (c *sharedWorkloadProject) query(ctx context.Context, args ...string) ([]string, error) {
	base, err := liveAWSInventoryBaseArgs(c.scope)
	if err != nil {
		return nil, err
	}
	data, err := c.runner.Run(ctx, "aws", append(append(args, "--output", "json"), base...)...)
	if expiredAWSRead(err) {
		return nil, errReadExpired
	}
	var values []string
	if err != nil || len(data) > maxLiveInventoryOutputBytes || json.Unmarshal(data, &values) != nil || values == nil {
		return nil, fmt.Errorf("campaign inventory unavailable")
	}
	return values, nil
}

func (c *sharedWorkloadProject) reset(ctx context.Context, imageID string, image concurrentImageIdentity, service concurrentServiceIdentity) error {
	ctx, stop := context.WithTimeout(ctx, time.Hour)
	defer stop()
	// Never spend the final project cleanup reserve preparing another row.
	if err := c.budget.check(time.Now()); err != nil {
		return err
	}
	p, s, err := c.read()
	if err != nil {
		return err
	}
	if c.verifyImages(p, s) != nil || c.ready[imageID].identity.ImageID != imageID || len(s.Services) != 1 || s.Services[0].ID != service.ServiceID || len(s.Endpoints) != 1 || s.Endpoints[0].ID != service.EndpointID || len(s.Keys) != 1 || s.Keys[0].ID != service.KeyID {
		return fmt.Errorf("deployed workload identity changed")
	}
	if image.ImageID != imageID || image.AMI == "" || len(image.SnapshotIDs) == 0 || service.ASGName == "" || service.TargetGroupARN == "" || s.ActiveDeployment != nil ||
		len(p.Services) != 1 || p.Services[0].ID != service.ServiceID || p.Services[0].ImageID != imageID ||
		len(p.Endpoints) != 1 || p.Endpoints[0].ID != service.EndpointID || len(p.Keys) != 1 || p.Keys[0].ID != service.KeyID || validateLiveComponentID(common.ComponentKindImage, imageID) != nil {
		return fmt.Errorf("row identity incomplete, require final project cleanup")
	}
	var cp *campaignPause
	if c.active != nil {
		cp, err = c.newChange(saveRemoval, "reset requested")
		if err != nil {
			return err
		}
		service.EndpointURL = ""
		cp.Change.Image, cp.Change.Service = image, service
		cp.Change.Scope = changeScope(p, s, saveRemoval, cp.Change)
		if err := c.recordChange(cp, "reset requested"); err != nil {
			return err
		}
	}
	if c.h.RunLiveContext(ctx, "image", "delete", imageID, "--cascade", "--yes").ExitCode != 0 {
		return fmt.Errorf("plan workload deletion")
	}
	if cp != nil {
		if err := c.recordChange(cp, "reset planned"); err != nil {
			return err
		}
	}
	if err := c.deployRemoval(ctx); err != nil {
		return err
	}
	delete(c.ready, imageID)
	if cp != nil {
		if err := c.recordChange(cp, "reset deployed"); err != nil {
			return err
		}
	}
	err = c.verifyRowRemoval(ctx, image, service)
	if cp != nil && c.holdActive && errors.Is(err, errReadExpired) {
		return errActiveExpired
	}
	if err == nil {
		c.change = nil
	}
	return err
}

func (c *sharedWorkloadProject) verifyRowRemoval(ctx context.Context, image concurrentImageIdentity, service concurrentServiceIdentity) error {
	wait, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	for {
		absent, err := c.rowAbsent(wait, image, service)
		if err != nil {
			return err
		}
		if absent {
			break
		}
		select {
		case <-wait.Done():
			return fmt.Errorf("workload resources still present")
		case <-time.After(15 * time.Second):
		}
	}
	// Only the final read-only check can be deferred. Never retain after
	// an interrupted delete or without proving the row resources are gone.
	if c.change != nil && c.change.Reason == saveRemoval {
		if err := c.recordChange(c.change, "row absent"); err != nil {
			return err
		}
	}
	err := c.verifyBaseline(ctx)
	if errors.Is(err, errCampaignSSO) {
		return errResetSSO
	}
	return err
}

func (c *sharedWorkloadProject) rowAbsent(ctx context.Context, image concurrentImageIdentity, service concurrentServiceIdentity) (bool, error) {
	services := []concurrentServiceIdentity{service}
	asgs, err := queryConcurrentServiceASGInstances(ctx, c.runner, c.scope, services)
	if err != nil || len(asgs) != 0 {
		return false, err
	}
	targets, err := queryConcurrentServiceTargetGroups(ctx, c.runner, c.scope, services)
	if err != nil || targets != 0 {
		return false, err
	}
	inv, err := queryConcurrentImageCloudInventory(ctx, c.runner, c.scope, image.SnapshotIDs)
	if err != nil || len(inv.ActiveWorkers)+len(inv.Snapshots) > 0 || !c.matchArtifacts(inv.AMIs, false) {
		return false, err
	}
	tag := "Name=tag:" + awstags.KeyProjectID + ",Values=" + c.scope.ProjectID
	for _, args := range [][]string{
		{"ec2", "describe-images", "--owners", "self", "--filters", "Name=image-id,Values=" + image.AMI, "--query", "Images[].ImageId"},
		{"ec2", "describe-volumes", "--filters", tag, "--query", "Volumes[].VolumeId"},
		{"ec2", "describe-launch-templates", "--filters", tag, "--query", "LaunchTemplates[].LaunchTemplateId"},
		{"ec2", "describe-snapshots", "--owner-ids", "self", "--filters", tag, "--query", "Snapshots[].SnapshotId"},
		{"secretsmanager", "list-secrets", "--include-planned-deletion", "--filters", "Key=name,Values=" + defaults.ProjectKeySecretName(c.scope.ProjectID, service.KeyID), "--query", "SecretList[].ARN"},
	} {
		items, err := c.query(ctx, args...)
		if err != nil {
			return false, err
		}
		if args[1] == "describe-snapshots" {
			if !c.matchArtifacts(items, true) {
				return false, nil
			}
		} else if args[0] == "secretsmanager" {
			if service.KeySecretARN == "" || slices.Contains(items, service.KeySecretARN) {
				return false, nil
			}
		} else if len(items) > 0 {
			return false, nil
		}
	}
	tagged, err := queryLiveProjectTagInventory(ctx, c.runner, c.scope)
	if err != nil {
		return false, err
	}
	for _, r := range tagged {
		if concurrentImageTagCoveredByDirectInventory(r.ARN) {
			continue
		}
		if r.Component == "service" || r.Component == "endpoint" || r.Component == "key" || strings.Contains(r.ARN, service.ServiceID) || strings.Contains(r.ARN, service.KeyID) {
			return false, nil
		}
	}
	return true, nil
}

// Check project-wide inventory even when setup failed before any image or
// service IDs were available. The independent operator review is still required.
func (c *sharedWorkloadProject) verifyFinalInventory(ctx context.Context) error {
	instances, err := queryConcurrentServiceActiveProjectInstances(ctx, c.runner, c.scope)
	if err != nil || instances != 0 {
		return fmt.Errorf("final project instance absence not established")
	}
	nats, err := queryConcurrentServiceProjectNATGateways(ctx, c.runner, c.scope)
	if err != nil || nats != 0 {
		return fmt.Errorf("final project NAT gateway absence not established")
	}
	tag := "Name=tag:" + awstags.KeyProjectID + ",Values=" + c.scope.ProjectID
	for _, args := range [][]string{
		{"ec2", "describe-images", "--owners", "self", "--filters", tag, "--query", "Images[].ImageId"},
		{"ec2", "describe-volumes", "--filters", tag, "--query", "Volumes[].VolumeId"},
		{"ec2", "describe-snapshots", "--owner-ids", "self", "--filters", tag, "--query", "Snapshots[].SnapshotId"},
		{"ec2", "describe-launch-templates", "--filters", tag, "--query", "LaunchTemplates[].LaunchTemplateId"},
	} {
		items, err := c.query(ctx, args...)
		if err != nil || len(items) != 0 {
			return fmt.Errorf("final project inventory failed at %s", args[1])
		}
	}
	return nil
}

// Require exact sets. A second approved image may remain after the first
// service is removed, but an unknown or missing artifact blocks the next row.
func (c *sharedWorkloadProject) matchArtifacts(actual []string, snapshots bool) bool {
	var want []string
	for _, b := range c.ready {
		if snapshots {
			want = append(want, b.identity.SnapshotIDs...)
		} else {
			want = append(want, b.identity.AMI)
		}
	}
	slices.Sort(want)
	actual = slices.Clone(actual)
	slices.Sort(actual)
	return slices.Equal(want, actual) && len(slices.Compact(want)) == len(actual)
}
