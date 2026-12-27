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

// Package purge contains the fail-closed AWS project cleanup workflow.
package purge

import (
	"context"
	"fmt"
	"sort"
	"time"
)

// Scope identifies the account and project explicitly reviewed by the operator.
type Scope struct{ AccountID, Region, ProjectID string }

// Resource identifies one exact deletion target and its dependency stage.
// Verified is set only when the provider has checked its ownership evidence.
type Resource struct {
	Type, ID string
	Stage    int
	Verified bool
}

// Inventory is one complete point-in-time discovery result. Complete must be
// false if any required resource collector was skipped, failed, or truncated.
type Inventory struct {
	Scope     Scope
	Resources []Resource
	Complete  bool
}

// Backend rediscovers the current inventory and removes one verified target.
// Delete returns pending when AWS accepted an asynchronous deletion but it has
// not yet completed; the workflow waits for it before continuing.
type Backend interface {
	Scan(context.Context, Scope) (Inventory, error)
	Delete(context.Context, Scope, Resource) (pending bool, err error)
}

// Result captures the outcome without claiming completion while work is pending.
type Result struct {
	Deleted   []Resource
	Pending   *Resource
	Remaining []Resource
}

// Execute requires an explicit typed project confirmation, validates the entire
// reviewed inventory again, and rechecks all remaining targets before each
// deletion. It stops on errors, scope drift, uncertain ownership, or changes.
func Execute(ctx context.Context, b Backend, reviewed Inventory, confirmation string) (Result, error) {
	return executeWithWait(ctx, b, reviewed, confirmation, 10*time.Second, 30*time.Minute)
}

func executeWithWait(ctx context.Context, b Backend, reviewed Inventory, confirmation string, interval, timeout time.Duration) (Result, error) {
	var result Result
	if b == nil {
		return result, fmt.Errorf("purge backend is required")
	}
	if err := validate(reviewed); err != nil {
		return result, err
	}
	if confirmation != reviewed.Scope.ProjectID {
		return result, fmt.Errorf("confirmation must exactly match project ID %s", reviewed.Scope.ProjectID)
	}
	expected, err := index(reviewed.Resources)
	if err != nil {
		return result, err
	}
	resources := append([]Resource(nil), reviewed.Resources...)
	sort.Slice(resources, func(i, j int) bool {
		if resources[i].Stage != resources[j].Stage {
			return resources[i].Stage < resources[j].Stage
		}
		if resources[i].Type != resources[j].Type {
			return resources[i].Type < resources[j].Type
		}
		return resources[i].ID < resources[j].ID
	})
	for _, resource := range resources {
		if _, ok := expected[key(resource)]; !ok {
			continue
		}
		current, scanErr := b.Scan(ctx, reviewed.Scope)
		if scanErr != nil {
			return result, fmt.Errorf("purge revalidation failed: %w", scanErr)
		}
		if err := validate(current); err != nil {
			return result, err
		}
		if current.Scope != reviewed.Scope {
			return result, fmt.Errorf("purge scope changed")
		}
		currentSet, err := index(current.Resources)
		if err != nil {
			return result, err
		}
		if !equal(expected, currentSet) {
			return result, fmt.Errorf("purge inventory changed; rerun to review the current inventory")
		}
		pending, err := b.Delete(ctx, reviewed.Scope, resource)
		if err != nil {
			return result, fmt.Errorf("delete %s %s: %w", resource.Type, resource.ID, err)
		}
		if pending {
			result.Pending = &resource
			if observer, ok := b.(interface{ Waiting(Resource) error }); ok {
				if err := observer.Waiting(resource); err != nil {
					return result, err
				}
			}
			waitCtx, cancel := context.WithTimeout(ctx, timeout)
			err := waitForDeletion(waitCtx, b, reviewed.Scope, resource, expected, &result, interval)
			cancel()
			if err != nil {
				return result, fmt.Errorf("waiting for deletion of %s %s: %w; rerun purge to review remaining resources", resource.Type, resource.ID, err)
			}
			result.Pending = nil
		}
		result.Deleted = append(result.Deleted, resource)
		delete(expected, key(resource))
	}
	current, err := b.Scan(ctx, reviewed.Scope)
	if err != nil {
		return result, fmt.Errorf("final purge scan failed: %w", err)
	}
	if err := validate(current); err != nil {
		return result, err
	}
	if current.Scope != reviewed.Scope {
		return result, fmt.Errorf("purge scope changed")
	}
	result.Remaining = current.Resources
	if len(result.Remaining) != 0 {
		return result, fmt.Errorf("resources remain after cleanup; rerun to review the current inventory")
	}
	return result, nil
}

// waitForDeletion accepts only the pending resource and reviewed instances
// disappearing as a consequence of deleting an Auto Scaling group. New or
// changed resources and all other removals require a fresh review.
func waitForDeletion(ctx context.Context, b Backend, scope Scope, resource Resource, expected map[string]Resource, result *Result, interval time.Duration) error {
	for {
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		current, err := b.Scan(ctx, scope)
		if err != nil {
			return fmt.Errorf("purge revalidation failed: %w", err)
		}
		if err := validate(current); err != nil {
			return err
		}
		if current.Scope != scope {
			return fmt.Errorf("purge scope changed")
		}
		actual, err := index(current.Resources)
		if err != nil {
			return err
		}
		for k, r := range actual {
			if prior, ok := expected[k]; !ok || prior != r {
				return fmt.Errorf("purge inventory changed; rerun to review the current inventory")
			}
		}
		for k, r := range expected {
			if _, ok := actual[k]; ok {
				continue
			}
			if k == key(resource) {
				continue
			}
			if resource.Type != "auto_scaling_group" || (r.Type != "service_instance" && r.Type != "ephemeral_instance") {
				return fmt.Errorf("purge inventory changed; rerun to review the current inventory")
			}
			delete(expected, k)
			result.Deleted = append(result.Deleted, r)
		}
		if _, exists := actual[key(resource)]; !exists {
			return nil
		}
	}
}

func validate(i Inventory) error {
	if i.Scope.AccountID == "" || i.Scope.Region == "" || i.Scope.ProjectID == "" {
		return fmt.Errorf("purge scope is incomplete")
	}
	if !i.Complete {
		return fmt.Errorf("purge inventory is incomplete; refusing cleanup")
	}
	_, err := index(i.Resources)
	return err
}
func key(r Resource) string { return r.Type + "\x00" + r.ID }
func index(resources []Resource) (map[string]Resource, error) {
	m := make(map[string]Resource, len(resources))
	for _, r := range resources {
		if r.Type == "" || r.ID == "" || r.Stage <= 0 || !r.Verified {
			return nil, fmt.Errorf("purge resource has uncertain ownership or deletion order")
		}
		k := key(r)
		if _, exists := m[k]; exists {
			return nil, fmt.Errorf("duplicate purge resource %s %s", r.Type, r.ID)
		}
		m[k] = r
	}
	return m, nil
}
func equal(a, b map[string]Resource) bool {
	if len(a) != len(b) {
		return false
	}
	for k, r := range a {
		if other, ok := b[k]; !ok || other != r {
			return false
		}
	}
	return true
}
