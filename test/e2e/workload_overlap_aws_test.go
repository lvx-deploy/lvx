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
	"fmt"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"
)

type workloadOverlapEvidence struct {
	Control string `json:"control"`
	State   string `json:"state"`
}

// runWorkloadOverlap proves two service instances coexist and that the new
// instance has the required CUDA/dtype startup. On failure the caller must
// stop further mutation and perform the project cascade.
func runWorkloadOverlap(ctx context.Context, h *TestHelper, runner liveProcessRunner, scope liveInventoryScope, identity concurrentServiceIdentity, beforeScale func(context.Context) error, review func(context.Context, string) error, api func(context.Context) error, evidence *workloadOverlapEvidence) error {
	if beforeScale == nil || review == nil || api == nil || len(identity.InstanceIDs) != 1 || !liveInstancePattern.MatchString(identity.InstanceIDs[0]) {
		return fmt.Errorf("overlap requires an identified one-instance baseline")
	}
	if evidence == nil || evidence.Control != "suspend-az-rebalance" {
		return fmt.Errorf("invalid overlap control")
	}
	scaleUp := func() error {
		edit := h.RunLiveContext(ctx, "service", "edit", identity.ServiceID, "--min-instances", "2", "--max-instances", "2", "--yes")
		if edit.ExitCode != 0 {
			return fmt.Errorf("plan overlapping service capacity")
		}
		deploy := h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
		if deploy.ExitCode != 0 {
			return fmt.Errorf("deploy overlapping service capacity")
		}
		if err := waitWorkloadCapacity(ctx, runner, scope, identity.ASGName, 2, 10*time.Second); err != nil {
			return err
		}
		instances, err := queryConcurrentServiceASGInstances(ctx, runner, scope, []concurrentServiceIdentity{identity})
		if err != nil || len(instances[identity.ASGName]) != 2 {
			return fmt.Errorf("overlapping instance identities not established")
		}
		previousFound := false
		replacement := ""
		for _, id := range instances[identity.ASGName] {
			if id == identity.InstanceIDs[0] {
				previousFound = true
			} else {
				replacement = id
			}
		}
		if !previousFound || !liveInstancePattern.MatchString(replacement) {
			return fmt.Errorf("overlap did not retain the baseline and add a distinct instance")
		}
		if err := review(ctx, replacement); err != nil {
			return err
		}
		return api(ctx)
	}
	scaleDown := func() error {
		edit := h.RunLiveContext(ctx, "service", "edit", identity.ServiceID, "--min-instances", "1", "--max-instances", "1", "--yes")
		if edit.ExitCode != 0 {
			return fmt.Errorf("plan return to one instance")
		}
		deploy := h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
		if deploy.ExitCode != 0 {
			return fmt.Errorf("restore one-instance capacity")
		}
		if err := waitWorkloadCapacity(ctx, runner, scope, identity.ASGName, 1, 10*time.Second); err != nil {
			return err
		}
		return api(ctx)
	}
	return runBoundedOverlap(evidence, func() error { return beforeScale(ctx) },
		func() (bool, error) { return suspendOverlapAZRebalance(ctx, runner, scope, identity) },
		scaleUp, scaleDown, func() error { return changeOverlapAZRebalance(ctx, runner, scope, identity, "resume-processes") })
}

// Resume only after a confirmed return to one. Errors leave the suspension in
// place so the caller can delete the project without an uncontrolled surge.
func runBoundedOverlap(evidence *workloadOverlapEvidence, preflight func() error, suspend func() (bool, error), scaleUp, scaleDown, resume func() error) error {
	if err := preflight(); err != nil {
		return fmt.Errorf("two-instance overlap preflight failed")
	}
	changed, err := suspend()
	if err != nil {
		return err
	}
	if changed {
		evidence.State = "suspended-not-restored"
	} else {
		evidence.State = "already-suspended"
	}
	if err := scaleUp(); err != nil {
		return err
	}
	if err := scaleDown(); err != nil {
		return err
	}
	if changed {
		if err := resume(); err != nil {
			return err
		}
		evidence.State = "restored"
	}
	return nil

}

func overlapASGArgs(scope liveInventoryScope, identity concurrentServiceIdentity) ([]string, error) {
	if validateLiveComponentID(common.ComponentKindService, identity.ServiceID) != nil || identity.ASGName != defaults.ServiceAWSResourceName(scope.ProjectID, identity.ServiceID) {
		return nil, fmt.Errorf("overlap ASG identity is not project scoped")
	}
	return liveAWSInventoryBaseArgs(scope)
}

func changeOverlapAZRebalance(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, identity concurrentServiceIdentity, operation string) error {
	base, err := overlapASGArgs(scope, identity)
	if err != nil || runner == nil || (operation != "suspend-processes" && operation != "resume-processes") {
		return fmt.Errorf("invalid overlap rebalancing request")
	}
	args := append([]string{"autoscaling", operation, "--auto-scaling-group-name", identity.ASGName, "--scaling-processes", "AZRebalance"}, base...)
	if _, err := runner.Run(ctx, "aws", args...); err != nil {
		return fmt.Errorf("change overlap rebalancing: %w", err)
	}
	return nil
}

func suspendOverlapAZRebalance(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, identity concurrentServiceIdentity) (bool, error) {
	base, err := overlapASGArgs(scope, identity)
	if err != nil || runner == nil {
		return false, fmt.Errorf("invalid overlap ASG")
	}
	args := append([]string{"autoscaling", "describe-auto-scaling-groups", "--auto-scaling-group-names", identity.ASGName, "--output", "json"}, base...)
	data, err := runner.Run(ctx, "aws", args...)
	var result struct {
		Groups []struct {
			Name      string `json:"AutoScalingGroupName"`
			Suspended []struct {
				Name string `json:"ProcessName"`
			} `json:"SuspendedProcesses"`
		} `json:"AutoScalingGroups"`
	}
	if err != nil || len(data) > maxLiveInventoryOutputBytes || json.Unmarshal(data, &result) != nil || len(result.Groups) != 1 || result.Groups[0].Name != identity.ASGName {
		return false, fmt.Errorf("cannot verify overlap ASG rebalancing state")
	}
	for _, process := range result.Groups[0].Suspended {
		if process.Name == "AZRebalance" {
			return false, nil
		}
	}
	if err := changeOverlapAZRebalance(ctx, runner, scope, identity, "suspend-processes"); err != nil {
		return false, err
	}
	return true, nil
}

func TestOverlapRebalanceGuard(t *testing.T) {
	scope := liveInventoryScope{ProjectID: "prj-test1234", Region: "us-east-1", Profile: "qualification-test"}
	id := concurrentServiceIdentity{ServiceID: "srv-test1234", ASGName: defaults.ServiceAWSResourceName(scope.ProjectID, "srv-test1234")}
	var calls []string
	suspended := false
	runner := livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[1] == "describe-auto-scaling-groups" {
			processes := "[]"
			if suspended {
				processes = `[{"ProcessName":"AZRebalance"}]`
			}
			return []byte(`{"AutoScalingGroups":[{"AutoScalingGroupName":"` + id.ASGName + `","SuspendedProcesses":` + processes + `}]}`), nil
		}
		return []byte(`{}`), nil
	})
	changed, err := suspendOverlapAZRebalance(context.Background(), runner, scope, id)
	if err != nil || !changed || len(calls) != 2 || !strings.Contains(calls[1], "suspend-processes") {
		t.Fatalf("expected scoped suspend: changed=%v err=%v calls=%v", changed, err, calls)
	}
	if err := changeOverlapAZRebalance(context.Background(), runner, scope, id, "resume-processes"); err != nil || !strings.Contains(calls[len(calls)-1], "resume-processes") {
		t.Fatalf("expected scoped resume: %v", err)
	}
	suspended, calls = true, nil
	changed, err = suspendOverlapAZRebalance(context.Background(), runner, scope, id)
	if err != nil || changed || len(calls) != 1 {
		t.Fatalf("pre-suspended process changed: %v %v", changed, err)
	}
	id.ASGName = "lvx-prj-another-srv-test1234"
	if _, err := suspendOverlapAZRebalance(context.Background(), runner, scope, id); err == nil {
		t.Fatal("accepted another project's group")
	}
}

func TestOverlapLifecycleKeepsSuspensionOnFailure(t *testing.T) {
	for _, tc := range []struct {
		name, fail         string
		initiallySuspended bool
		want, state        string
	}{
		{"success", "", false, "preflight,suspend,up,down,resume", "restored"},
		{"already suspended", "", true, "preflight,suspend,up,down", "already-suspended"},
		{"scale up failure", "up", false, "preflight,suspend,up", "suspended-not-restored"},
		{"scale down failure", "down", false, "preflight,suspend,up,down", "suspended-not-restored"},
		{"resume failure", "resume", false, "preflight,suspend,up,down,resume", "suspended-not-restored"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			action := func(name string) func() error {
				return func() error {
					calls = append(calls, name)
					if tc.fail == name {
						return fmt.Errorf("failed")
					}
					return nil
				}
			}
			e := workloadOverlapEvidence{Control: "suspend-az-rebalance", State: "not-run"}
			err := runBoundedOverlap(&e, action("preflight"), func() (bool, error) { calls = append(calls, "suspend"); return !tc.initiallySuspended, nil }, action("up"), action("down"), action("resume"))
			if (err != nil) != (tc.fail != "") || strings.Join(calls, ",") != tc.want || e.State != tc.state {
				t.Fatalf("calls=%v state=%s err=%v", calls, e.State, err)
			}
		})
	}
}
