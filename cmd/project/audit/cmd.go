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

package audit

import (
	"github.com/spf13/cobra"
)

func NewCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "audit",
		Short: "Inspect cloud resources no longer linked to project state",
		Long:  "Discover LVX Deploy-managed cloud resources that no longer map to components in lvx-state.yaml.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAudit(cmd.Context())
		},
		SilenceUsage: true,
	}
}
