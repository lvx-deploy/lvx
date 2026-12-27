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
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"lvx-deploy/internal/assets"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/inferencefix"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/state"
)

func addImageRecoveryCommands(root *cobra.Command) {
	root.AddCommand(&cobra.Command{
		Use: "diagnose <ref>", Short: "Prepare a troubleshooting prompt from a recorded image build failure", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			observed, desired, err := repository.FromContext(ctx).ReadBothProjects()
			if err != nil {
				if errors.Is(err, repository.ErrPlanNotFound) {
					return errors.New("No project files found. Run this command from your LVX Deploy project")
				}
				return err
			}
			if observed.ID == "" {
				return errors.New("No recorded image builds. Run this command from a project with lvx-state.yaml")
			}
			if desired.ID != observed.ID {
				return errors.New("The plan and state project IDs differ. Check which project files you are using")
			}

			names := make(map[string]string, len(desired.Images))
			for _, img := range desired.Images {
				names[img.ID] = img.Name
			}
			img, err := command.ResolveComponentRef(observed.Images, args[0],
				func(img state.Image) string { return img.ID },
				func(img state.Image) string {
					if name := names[img.ID]; name != "" {
						return name
					}
					return img.Name
				}, "image")
			if err != nil {
				return err
			}
			if img == nil {
				return fmt.Errorf("No recorded image build matches %q. Check the image ID or name", args[0])
			}
			return inferencefix.Diagnose(ctx, *img, assets.FindImageByID(desired.Images, img.ID))
		},
	})
}
