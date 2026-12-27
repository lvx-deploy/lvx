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
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/defaults"
	"testing"
)

func scalingDefaults() (min, max int) {
	return defaults.ServiceMinInstances, defaults.ServiceMaxInstances
}

func TestValidateAddFlags_RequiresImageArgument(t *testing.T) {
	v := &flagValidator{}
	min, max := scalingDefaults()
	errs := v.ValidateAddFlags(context.Background(), &ServiceAddOptions{
		ScalingOptions: command.ScalingOptions{
			MinInstances: &min,
			MaxInstances: &max,
		},
	})
	if len(errs) != 1 || errs[0] != "image argument is required" {
		t.Fatalf("expected image argument error, got %v", errs)
	}
}

func TestValidateAddFlags_NameOptional(t *testing.T) {
	v := &flagValidator{}
	min, max := scalingDefaults()
	errs := v.ValidateAddFlags(context.Background(), &ServiceAddOptions{
		Image: "sim-8q74rdva",
		ScalingOptions: command.ScalingOptions{
			MinInstances: &min,
			MaxInstances: &max,
		},
	})
	if len(errs) != 0 {
		t.Fatalf("expected no errors when name omitted, got %v", errs)
	}
}

func TestValidateAddFlags_ValidatesNameWhenProvided(t *testing.T) {
	v := &flagValidator{}
	min, max := scalingDefaults()
	errs := v.ValidateAddFlags(context.Background(), &ServiceAddOptions{
		BaseAddOptions: command.BaseAddOptions{Name: "ab"},
		Image:          "sim-8q74rdva",
		ScalingOptions: command.ScalingOptions{
			MinInstances: &min,
			MaxInstances: &max,
		},
	})
	if len(errs) == 0 {
		t.Fatal("expected name format error")
	}
}

func TestValidateEditFlags_AllowsImage(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateEditFlags(context.Background(), &ServiceEditOptions{
		ImageSet: true,
		Image:    "sim-8q74rdva",
	})
	if len(errs) != 0 {
		t.Fatalf("expected no errors for image edit, got %v", errs)
	}
}

func TestValidateEditFlags_RejectsEmptyImage(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateEditFlags(context.Background(), &ServiceEditOptions{
		ImageSet: true,
		Image:    "",
	})
	if len(errs) != 1 {
		t.Fatalf("expected one error for empty image, got %v", errs)
	}
}
