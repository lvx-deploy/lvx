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

package model

import (
	"testing"

	"lvx-deploy/internal/flags"

	"github.com/spf13/cobra"
)

func TestRegisterAddFlags_ResolveDetailFlags(t *testing.T) {
	opts := &ModelAddOptions{}
	cmd := &cobra.Command{}
	(&flagRegistrar{}).RegisterAddFlags(cmd, opts)

	if err := cmd.ParseFlags([]string{"-" + flags.VerboseShort}); err != nil {
		t.Fatal(err)
	}
	if !opts.Verbose {
		t.Fatal("expected Verbose true")
	}

	cmd2 := &cobra.Command{}
	opts2 := &ModelAddOptions{}
	(&flagRegistrar{}).RegisterAddFlags(cmd2, opts2)
	if err := cmd2.ParseFlags([]string{"-" + flags.DebugShort}); err != nil {
		t.Fatal(err)
	}
	if !opts2.ResolveDebug {
		t.Fatal("expected ResolveDebug true")
	}
}
