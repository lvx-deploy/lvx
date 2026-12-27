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
	"lvx-deploy/internal/flags"

	"github.com/spf13/cobra"
)

func deleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete",
		Short: "Remove a credential from the project plan",
	}
	cmd.AddCommand(deleteDockerHubCmd())
	cmd.AddCommand(deleteHuggingFaceCmd())
	return cmd
}

func deleteDockerHubCmd() *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:          "dockerhub",
		Short:        "Remove Docker Hub auth credentials from the project plan",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := runCredentialDelete(cmd.Context(), dockerHubCredential, yes); err != nil {
				return err
			}
			return nil
		},
	}

	cmd.Flags().BoolVarP(&yes, flags.Yes, flags.YesShort, false, flags.YesDesc)
	return cmd
}

func deleteHuggingFaceCmd() *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:          "huggingface",
		Short:        "Remove Hugging Face auth credentials from the project plan",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := runCredentialDelete(cmd.Context(), huggingFaceCredential, yes); err != nil {
				return err
			}
			return nil
		},
	}

	cmd.Flags().BoolVarP(&yes, flags.Yes, flags.YesShort, false, flags.YesDesc)
	return cmd
}
