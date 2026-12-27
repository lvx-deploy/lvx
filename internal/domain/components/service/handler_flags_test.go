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
	"testing"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/defaults"

	"github.com/spf13/cobra"
)

func TestAddFlags_OmitTensorParallelSize(t *testing.T) {
	h := &Handler{}
	opts := &ServiceAddOptions{
		ScalingOptions: command.ScalingOptions{
			MinInstances: intPtr(defaults.ServiceMinInstances),
			MaxInstances: intPtr(defaults.ServiceMaxInstances),
		},
	}
	cmd := &cobra.Command{}
	h.RegisterAddFlags(cmd, opts)
	if cmd.Flags().Lookup("tensor-parallel-size") != nil {
		t.Fatal("tensor-parallel-size must not be exposed in v0.1")
	}
	if cmd.Flags().ShorthandLookup("t") != nil {
		t.Fatal("the retired -t shorthand must not be exposed in v0.1")
	}
	if err := cmd.ParseFlags([]string{"--tensor-parallel-size", "4"}); err == nil {
		t.Fatal("expected removed tensor-parallel-size flag to be rejected")
	}
}

func TestEditFlags_OmitTensorParallelSize(t *testing.T) {
	h := &Handler{}
	cmd := &cobra.Command{}
	h.RegisterEditFlags(cmd, &ServiceEditOptions{})
	if cmd.Flags().Lookup("tensor-parallel-size") != nil {
		t.Fatal("tensor-parallel-size must not be exposed in v0.1")
	}
}

func intPtr(v int) *int {
	return &v
}
