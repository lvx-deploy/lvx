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

package service

import (
	"context"
	"math"
	"testing"

	"github.com/spf13/cobra"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
)

func TestConcurrencyFlagsAndValidation(t *testing.T) {
	h := &Handler{}
	opts := &ServiceAddOptions{Image: "image"}
	cmd := &cobra.Command{}
	h.RegisterAddFlags(cmd, opts)
	if err := cmd.ParseFlags([]string{"--min-instances", "1", "--max-instances", "3", "--concurrency-target", "1.5"}); err != nil {
		t.Fatal(err)
	}
	if err := h.BindAddFlags(cmd, opts); err != nil {
		t.Fatal(err)
	}
	if opts.ConcurrencyTarget == nil || *opts.ConcurrencyTarget != 1.5 {
		t.Fatalf("options: %+v", opts)
	}
	if errs := (&flagValidator{}).ValidateAddFlags(context.Background(), opts); len(errs) != 0 {
		t.Fatalf("validation: %v", errs)
	}
	for _, value := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		if validateConcurrencyTarget(value) == nil {
			t.Fatalf("accepted %v", value)
		}
	}
}

func TestElasticServiceAllowsDefaultTarget(t *testing.T) {
	min, max := 1, 3
	opts := &ServiceAddOptions{Image: "image"}
	opts.MinInstances, opts.MaxInstances = &min, &max
	if errs := (&flagValidator{}).ValidateAddFlags(context.Background(), opts); len(errs) != 0 {
		t.Fatalf("elastic service should accept the default target: %v", errs)
	}
	max = 1
	if errs := (&flagValidator{}).ValidateAddFlags(context.Background(), opts); len(errs) != 0 {
		t.Fatalf("fixed capacity must not require a target: %v", errs)
	}
}

func TestEditToElasticDefaultsTarget(t *testing.T) {
	service := types.Service{Plan: types.ServiceConfig{Scaling: plan.ServiceScaling{MinInstances: 1, MaxInstances: 1}}}
	max := 3
	opts := &ServiceEditOptions{}
	opts.MaxInstances = &max
	updated, err := (&updater{}).UpdateComponent(context.Background(), &service, opts)
	if err != nil || updated.Plan.Scaling.ConcurrencyTarget != 1 {
		t.Fatalf("default target: updated=%+v err=%v", updated, err)
	}
	target := 1.5
	opts.ConcurrencyTarget = &target
	updated, err = (&updater{}).UpdateComponent(context.Background(), &service, opts)
	if err != nil || updated.Plan.Scaling.ConcurrencyTarget != target {
		t.Fatalf("override: updated=%+v err=%v", updated, err)
	}
}

func TestEditConcurrencyAndRejectsZeroMinimum(t *testing.T) {
	target := 2.5
	svc := types.Service{Plan: types.ServiceConfig{Scaling: plan.ServiceScaling{MinInstances: 1, MaxInstances: 3, ConcurrencyTarget: 1.8}}}
	opts := &ServiceEditOptions{}
	opts.ConcurrencyTarget = &target
	updated, err := (&updater{}).UpdateComponent(context.Background(), &svc, opts)
	if err != nil || updated.Plan.Scaling.ConcurrencyTarget != target {
		t.Fatalf("update=%+v err=%v", updated, err)
	}
	zero := 0
	svc.Plan.Scaling.ConcurrencyTarget = target
	opts = &ServiceEditOptions{}
	opts.MinInstances = &zero
	if _, err := (&updater{}).UpdateComponent(context.Background(), &svc, opts); err == nil {
		t.Fatal("elastic concurrency policy cannot wake from zero")
	}
}

func TestEditRetainsExplicitTargetWhenSwitchingCapacity(t *testing.T) {
	service := types.Service{Plan: types.ServiceConfig{Scaling: plan.ServiceScaling{MinInstances: 1, MaxInstances: 1, ConcurrencyTarget: 2.5}}}
	max := 3
	opts := &ServiceEditOptions{}
	opts.MaxInstances = &max
	updated, err := (&updater{}).UpdateComponent(context.Background(), &service, opts)
	if err != nil || updated.Plan.Scaling.ConcurrencyTarget != 2.5 {
		t.Fatalf("existing target changed: updated=%+v err=%v", updated, err)
	}
}

func TestMetadataEditDoesNotRewriteOmittedTarget(t *testing.T) {
	service := types.Service{Plan: types.ServiceConfig{Scaling: plan.ServiceScaling{MinInstances: 1, MaxInstances: 3}}}
	name := "renamed"
	updated, err := (&updater{}).UpdateComponent(context.Background(), &service, &ServiceEditOptions{BaseEditOptions: command.BaseEditOptions{Name: &name}})
	if err != nil || updated.Plan.Scaling.ConcurrencyTarget != 0 {
		t.Fatalf("metadata edit changed target: updated=%+v err=%v", updated, err)
	}
}
