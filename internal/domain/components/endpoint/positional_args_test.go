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

package endpoint

import (
	"testing"

	"lvx-deploy/internal/flags"

	"github.com/spf13/cobra"
)

func TestCapturePositionalArgs_WithKeySpaceForm(t *testing.T) {
	opts := &EndpointAddOptions{}
	withKey := &withKeyFlagValue{option: &opts.WithKey}
	cmd := &cobra.Command{}
	cmd.Flags().Var(withKey, flags.EndpointWithKey, "")
	cmd.Flags().Lookup(flags.EndpointWithKey).NoOptDefVal = "true"
	_ = cmd.Flags().Set(flags.EndpointWithKey, "true")

	h := &Handler{}
	h.CapturePositionalArgs([]string{"tinysrv", "the-key"}, opts)

	if opts.Service != "tinysrv" {
		t.Fatalf("service = %q", opts.Service)
	}
	if !opts.WithKey.ExplicitlyNamed() || opts.WithKey.ExplicitName() != "the-key" {
		t.Fatalf("with-key = %#v", opts.WithKey)
	}
}

func TestEndpointAddArgs_WithKeyExtraPositional(t *testing.T) {
	opts := &EndpointAddOptions{}
	withKey := &withKeyFlagValue{option: &opts.WithKey}
	cmd := &cobra.Command{}
	cmd.Flags().Var(withKey, flags.EndpointWithKey, "")
	cmd.Flags().Lookup(flags.EndpointWithKey).NoOptDefVal = "true"
	_ = cmd.Flags().Set(flags.EndpointWithKey, "true")

	if err := endpointAddArgs(cmd, []string{"srv", "my-key"}); err != nil {
		t.Fatalf("expected two args allowed with --with-key: %v", err)
	}
}

func TestEndpointAddArgs_RejectExtraWithoutWithKey(t *testing.T) {
	cmd := &cobra.Command{}
	if err := endpointAddArgs(cmd, []string{"srv", "extra"}); err == nil {
		t.Fatal("expected error for second positional without --with-key")
	}
}
