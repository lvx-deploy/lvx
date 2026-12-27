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
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/flags"

	"github.com/spf13/cobra"
)

type flagRegistrar struct{}

func (f *flagRegistrar) RegisterAddFlags(cmd *cobra.Command, opts *ModelAddOptions) {
	addOpts := opts

	cmd.Flags().StringVarP(&addOpts.Name, flags.Name, flags.NameShort, "", flags.NameDesc)
	cmd.Flags().StringVarP(&addOpts.Desc, flags.Desc, flags.DescShort, "", flags.DescDesc)
	command.BindResolveVerboseFlag(cmd, addOpts)
	command.BindResolveDebugFlag(cmd, addOpts)
}

func (f *flagRegistrar) RegisterEditFlags(cmd *cobra.Command, opts *ModelEditOptions) {
	var tempName, tempDesc string
	editOpts := opts

	cmd.Flags().StringVarP(&tempName, flags.Name, flags.NameShort, "", flags.NameDesc)
	cmd.Flags().StringVarP(&tempDesc, flags.Desc, flags.DescShort, "", flags.DescDesc)
	cmd.Flags().StringVarP(&editOpts.SourceRef, flags.ModelRef, flags.ModelRefShort, "", flags.ModelRefDesc)
	command.BindResolveVerboseFlag(cmd, editOpts)
	command.BindResolveDebugFlag(cmd, editOpts)
}
