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

package network

import (
	"github.com/spf13/cobra"
)

func foundationCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "foundation",
		Short: "Manage network foundation (VPC, subnets, routing)",
		Long:  "Configure the project VPC, availability zones, and public routing. Use `lvx network edge` for the load balancer.",
	}
	cmd.AddCommand(addCmd())
	cmd.AddCommand(editCmd())
	cmd.AddCommand(deleteCmd())
	cmd.AddCommand(restoreCmd())
	return cmd
}
