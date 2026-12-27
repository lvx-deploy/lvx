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

package purge

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeBackend struct {
	inventory             Inventory
	calls                 []string
	pending, fail         bool
	mutateOnScan          int
	scans                 int
	completePendingOnScan int
}

type wrongScopeBackend struct{ fakeBackend }

func (f *wrongScopeBackend) Scan(ctx context.Context, scope Scope) (Inventory, error) {
	inventory, err := f.fakeBackend.Scan(ctx, scope)
	inventory.Scope.AccountID = "000000000000"
	return inventory, err
}

type changedOwnershipBackend struct{ fakeBackend }

func (f *changedOwnershipBackend) Scan(ctx context.Context, scope Scope) (Inventory, error) {
	inventory, err := f.fakeBackend.Scan(ctx, scope)
	inventory.Resources[0].Verified = false
	return inventory, err
}

func (f *fakeBackend) Scan(_ context.Context, _ Scope) (Inventory, error) {
	f.scans++
	if f.completePendingOnScan == f.scans {
		for i, r := range f.inventory.Resources {
			if r.Type == "asg" {
				f.inventory.Resources = append(f.inventory.Resources[:i], f.inventory.Resources[i+1:]...)
				f.pending = false
				break
			}
		}
	}
	if f.scans == f.mutateOnScan {
		f.inventory.Resources = append(f.inventory.Resources, Resource{Type: "vpc", ID: "unexpected", Stage: 3, Verified: true})
	}
	out := f.inventory
	out.Resources = append([]Resource(nil), f.inventory.Resources...)
	return out, nil
}
func (f *fakeBackend) Delete(_ context.Context, _ Scope, r Resource) (bool, error) {
	f.calls = append(f.calls, r.Type+":"+r.ID)
	if f.fail {
		return false, errors.New("denied")
	}
	if f.pending {
		return true, nil
	}
	for i, item := range f.inventory.Resources {
		if item.Type == r.Type && item.ID == r.ID {
			f.inventory.Resources = append(f.inventory.Resources[:i], f.inventory.Resources[i+1:]...)
			break
		}
	}
	return false, nil
}
func fixture() Inventory {
	return Inventory{Scope: Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-abcdefgh"}, Complete: true, Resources: []Resource{
		{Type: "vpc", ID: "vpc-1", Stage: 3, Verified: true}, {Type: "asg", ID: "asg-1", Stage: 1, Verified: true},
	}}
}
func TestExecuteDeletesInOrderAndRescans(t *testing.T) {
	initial := fixture()
	f := &fakeBackend{inventory: initial}
	got, err := Execute(context.Background(), f, initial, initial.Scope.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.calls, ",") != "asg:asg-1,vpc:vpc-1" || f.scans != 3 || len(got.Deleted) != 2 || len(got.Remaining) != 0 {
		t.Fatalf("unexpected result: %+v, calls %v, scans %d", got, f.calls, f.scans)
	}
}
func TestExecuteRefusesIncompleteOrUnverified(t *testing.T) {
	for _, change := range []func(*Inventory){func(i *Inventory) { i.Complete = false }, func(i *Inventory) { i.Resources[0].Verified = false }, func(i *Inventory) { i.Resources[0].Stage = 0 }} {
		initial := fixture()
		change(&initial)
		f := &fakeBackend{inventory: initial}
		if _, err := Execute(context.Background(), f, initial, initial.Scope.ProjectID); err == nil || len(f.calls) != 0 {
			t.Fatalf("expected refusal, err %v, calls %v", err, f.calls)
		}
	}
}
func TestExecuteRequiresExactConfirmation(t *testing.T) {
	initial := fixture()
	f := &fakeBackend{inventory: initial}
	if _, err := Execute(context.Background(), f, initial, "yes"); err == nil || len(f.calls) != 0 || f.scans != 0 {
		t.Fatalf("expected refusal: %v", err)
	}
}

func TestExecuteRejectsWrongAccountBeforeDeletion(t *testing.T) {
	initial := fixture()
	f := &wrongScopeBackend{fakeBackend{inventory: initial}}
	if _, err := Execute(context.Background(), f, initial, initial.Scope.ProjectID); err == nil || len(f.calls) != 0 {
		t.Fatalf("expected account mismatch refusal, got %v and calls %v", err, f.calls)
	}
}

func TestExecuteRejectsChangedOwnershipBeforeDeletion(t *testing.T) {
	initial := fixture()
	f := &changedOwnershipBackend{fakeBackend{inventory: initial}}
	if _, err := Execute(context.Background(), f, initial, initial.Scope.ProjectID); err == nil || len(f.calls) != 0 {
		t.Fatalf("expected ownership refusal, got %v and calls %v", err, f.calls)
	}
}
func TestExecuteStopsOnChangedInventory(t *testing.T) {
	initial := fixture()
	f := &fakeBackend{inventory: initial, mutateOnScan: 2}
	result, err := Execute(context.Background(), f, initial, initial.Scope.ProjectID)
	if err == nil || !strings.Contains(err.Error(), "changed") || len(f.calls) != 1 || len(result.Deleted) != 1 {
		t.Fatalf("expected stop: result=%+v err=%v calls=%v", result, err, f.calls)
	}
}
func TestExecuteStopsForPendingAndFailure(t *testing.T) {
	for _, f := range []*fakeBackend{{inventory: fixture(), pending: true}, {inventory: fixture(), fail: true}} {
		initial := fixture()
		result, err := executeWithWait(context.Background(), f, initial, initial.Scope.ProjectID, time.Millisecond, 5*time.Millisecond)
		if len(f.calls) != 1 || len(result.Deleted) != 0 {
			t.Fatalf("unexpected result %+v calls %v", result, f.calls)
		}
		if f.pending && (err == nil || result.Pending == nil || !errors.Is(err, context.DeadlineExceeded)) {
			t.Fatalf("expected pending: %+v %v", result, err)
		}
		if f.fail && err == nil {
			t.Fatal("expected deletion failure")
		}
	}
}

func TestExecuteWaitsForPendingDeletionAndContinues(t *testing.T) {
	initial := fixture()
	f := &fakeBackend{inventory: initial, pending: true, completePendingOnScan: 3}
	result, err := executeWithWait(context.Background(), f, initial, initial.Scope.ProjectID, time.Millisecond, time.Second)
	if err != nil || result.Pending != nil || len(result.Deleted) != 2 || strings.Join(f.calls, ",") != "asg:asg-1,vpc:vpc-1" {
		t.Fatalf("expected continuation after AWS finishes: result=%+v calls=%v err=%v", result, f.calls, err)
	}
}

func TestExecuteStopsOnInventoryChangeWhileWaiting(t *testing.T) {
	initial := fixture()
	f := &fakeBackend{inventory: initial, pending: true, mutateOnScan: 2}
	result, err := executeWithWait(context.Background(), f, initial, initial.Scope.ProjectID, time.Millisecond, time.Second)
	if err == nil || !strings.Contains(err.Error(), "inventory changed") || result.Pending == nil || len(f.calls) != 1 {
		t.Fatalf("expected fail-closed wait: result=%+v calls=%v err=%v", result, f.calls, err)
	}
}

func TestWaitAcceptsReviewedInstancesTerminatedWithGroup(t *testing.T) {
	scope := fixture().Scope
	group := Resource{Type: "auto_scaling_group", ID: "asg-1", Stage: 1, Verified: true}
	instance := Resource{Type: "service_instance", ID: "i-1", Stage: 2, Verified: true}
	other := Resource{Type: "vpc", ID: "vpc-1", Stage: 3, Verified: true}
	expected, _ := index([]Resource{group, instance, other})
	f := &fakeBackend{inventory: Inventory{Scope: scope, Complete: true, Resources: []Resource{other}}}
	var result Result
	if err := waitForDeletion(context.Background(), f, scope, group, expected, &result, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if len(result.Deleted) != 1 || result.Deleted[0] != instance {
		t.Fatalf("missing instance terminated with group: %+v", result)
	}
}

func TestWaitRejectsUnrelatedRemoval(t *testing.T) {
	scope := fixture().Scope
	group := Resource{Type: "auto_scaling_group", ID: "asg-1", Stage: 1, Verified: true}
	vpc := Resource{Type: "vpc", ID: "vpc-1", Stage: 2, Verified: true}
	expected, _ := index([]Resource{group, vpc})
	f := &fakeBackend{inventory: Inventory{Scope: scope, Complete: true}}
	if err := waitForDeletion(context.Background(), f, scope, group, expected, &Result{}, time.Millisecond); err == nil || !strings.Contains(err.Error(), "inventory changed") {
		t.Fatalf("expected unexpected removal to block continuation: %v", err)
	}
}
