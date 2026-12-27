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

package cmd

import (
	"fmt"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/version"

	"github.com/spf13/cobra"
)

var updateCmd = &cobra.Command{
	Use:   "update",
	Short: "Show the installed version and source upgrade instructions",
	RunE:  runUpdate,
}

func runUpdate(cmd *cobra.Command, args []string) error {
	info := version.GetInfo()
	return clioutput.FromContext(cmd.Context()).Message(clioutput.InfoMessage("", "", fmt.Sprintf(
		"%s v%s\nAutomatic update checks are unavailable.\nTo update a source build, check out a reviewed revision, rebuild, and replace the binary.\n%s",
		info.Name, info.Version, defaults.GitHubURL,
	)))
}
