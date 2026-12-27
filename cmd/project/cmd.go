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

package project

import (
	"fmt"

	"github.com/spf13/cobra"
)

var Cmd = &cobra.Command{
	Use:   "project",
	Short: "Manage the local project (lvx-plan.yaml / lvx-state.yaml)",
	Long: `Manage your LVX Deploy project. A project directory holds lvx-plan.yaml (desired state)
and lvx-state.yaml (deployed cloud resource IDs and status).

Typical setup:
  lvx project init        Create the local project (no cloud API calls)
  lvx project bootstrap   Bind the project to your AWS account and IAM roles`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 {
			return fmt.Errorf("unknown command %q for %q", args[0], cmd.CommandPath())
		}
		return cmd.Help()
	},
	SilenceUsage: true,
}
