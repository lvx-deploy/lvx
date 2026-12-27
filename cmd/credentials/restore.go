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

package credentials

import (
	"github.com/spf13/cobra"
)

func restoreCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "restore",
		Short: "Restore auth credentials planned for deletion",
	}
	cmd.AddCommand(restoreDockerHubCmd())
	cmd.AddCommand(restoreHuggingFaceCmd())
	return cmd
}

func restoreDockerHubCmd() *cobra.Command {
	return &cobra.Command{
		Use:          "dockerhub",
		Short:        "Restore Docker Hub auth credentials planned for deletion",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := runCredentialRestore(cmd.Context(), dockerHubCredential); err != nil {
				return err
			}
			return nil
		},
	}
}

func restoreHuggingFaceCmd() *cobra.Command {
	return &cobra.Command{
		Use:          "huggingface",
		Short:        "Restore Hugging Face auth credentials planned for deletion",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := runCredentialRestore(cmd.Context(), huggingFaceCredential); err != nil {
				return err
			}
			return nil
		},
	}
}
