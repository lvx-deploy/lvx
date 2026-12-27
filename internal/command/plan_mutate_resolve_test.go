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

package command

import (
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/defaults"
)

type resolveMutateOpts struct {
	Verbose      bool
	ResolveDebug bool
}

func (o *resolveMutateOpts) ResolveVerboseFlag() *bool { return &o.Verbose }
func (o *resolveMutateOpts) ResolveDebugFlag() *bool   { return &o.ResolveDebug }
func (o *resolveMutateOpts) ResolveDebugEnabled() bool { return o.ResolveDebug }

func TestWithPlanMutateResolveContext_IndependentFlags(t *testing.T) {
	t.Parallel()

	base := t.Context()

	t.Run("default off", func(t *testing.T) {
		t.Parallel()
		ctx := withPlanMutateResolveContext(base, &resolveMutateOpts{})
		if clioutput.ResolveVerbose(ctx) || clioutput.ResolveDebug(ctx) {
			t.Fatal("expected both resolve flags off")
		}
	})

	t.Run("verbose only", func(t *testing.T) {
		t.Parallel()
		ctx := withPlanMutateResolveContext(base, &resolveMutateOpts{Verbose: true})
		if !clioutput.ResolveVerbose(ctx) {
			t.Fatal("expected verbose on")
		}
		if clioutput.ResolveDebug(ctx) {
			t.Fatal("expected debug off")
		}
	})

	t.Run("debug only", func(t *testing.T) {
		t.Parallel()
		ctx := withPlanMutateResolveContext(base, &resolveMutateOpts{ResolveDebug: true})
		if clioutput.ResolveVerbose(ctx) {
			t.Fatal("expected verbose off")
		}
		if !clioutput.ResolveDebug(ctx) {
			t.Fatal("expected debug on")
		}
	})

	t.Run("both", func(t *testing.T) {
		t.Parallel()
		ctx := withPlanMutateResolveContext(base, &resolveMutateOpts{Verbose: true, ResolveDebug: true})
		if !clioutput.ResolveVerbose(ctx) || !clioutput.ResolveDebug(ctx) {
			t.Fatal("expected verbose and debug on")
		}
	})

}

func TestWithPlanMutateResolveContext_ResolveDebugEnv(t *testing.T) {
	t.Setenv(defaults.ResolveDebugEnv, "1")
	ctx := withPlanMutateResolveContext(t.Context(), &resolveMutateOpts{})
	if !clioutput.ResolveDebug(ctx) {
		t.Fatal("expected debug from env")
	}
	if clioutput.ResolveVerbose(ctx) {
		t.Fatal("env debug must not enable verbose")
	}
}

func TestWithPlanMutateResolveContext_ResolveVerboseEnv(t *testing.T) {
	t.Setenv(defaults.ResolveVerboseEnv, "1")
	ctx := withPlanMutateResolveContext(t.Context(), &resolveMutateOpts{})
	if !clioutput.ResolveVerbose(ctx) {
		t.Fatal("expected verbose from env")
	}
	if clioutput.ResolveDebug(ctx) {
		t.Fatal("env verbose must not enable debug")
	}
}
