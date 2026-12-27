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
	"errors"

	"lvx-deploy/internal/repository"

	"github.com/spf13/cobra"
)

const mutationAnnotation = "lvx.project-mutation"

// ProtectMutations owns one project mutation session around each runnable
// command, including plan-aware validation and confirmation. Wrap at command
// registration, after assembling the tree. Flag/argument syntax and help remain
// Cobra's responsibility and do not need project ownership.
func ProtectMutations(root *cobra.Command) *cobra.Command {
	for _, child := range root.Commands() {
		ProtectMutations(child)
	}
	if !root.Runnable() || root.Annotations[mutationAnnotation] == "true" {
		return root
	}
	pre, preE := root.PreRun, root.PreRunE
	run, runE := root.Run, root.RunE
	post, postE := root.PostRun, root.PostRunE
	root.PreRun, root.PreRunE, root.Run, root.PostRun, root.PostRunE = nil, nil, nil, nil, nil
	root.RunE = func(cmd *cobra.Command, args []string) (err error) {
		previous := cmd.Context()
		ctx, release, err := repository.BeginMutation(previous, repository.FromContext(previous))
		if err != nil {
			return err
		}
		cmd.SetContext(ctx)
		defer func() { cmd.SetContext(previous); err = errors.Join(err, release()) }()
		if preE != nil {
			if err := preE(cmd, args); err != nil {
				return err
			}
		} else if pre != nil {
			pre(cmd, args)
		}
		if runE != nil {
			if err := runE(cmd, args); err != nil {
				return err
			}
		} else {
			run(cmd, args)
		}
		if postE != nil {
			return postE(cmd, args)
		} else if post != nil {
			post(cmd, args)
		}
		return nil
	}
	if root.Annotations == nil {
		root.Annotations = map[string]string{}
	}
	root.Annotations[mutationAnnotation] = "true"
	return root
}
