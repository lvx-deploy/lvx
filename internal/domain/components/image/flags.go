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

package image

import (
	"fmt"

	"github.com/spf13/cobra"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/flags"
)

var runtimeFlagHelp = fmt.Sprintf(flags.ServiceRuntimeDesc, clioutput.FormatRuntimeResolveLabel("vllm"))

type flagRegistrar struct{}

func (f *flagRegistrar) RegisterAddFlags(cmd *cobra.Command, opts *ImageAddOptions) {
	addOpts := opts

	cmd.Flags().StringVar(&addOpts.Runtime, flags.ServiceRuntime, "", runtimeFlagHelp)
	cmd.Flags().StringVar(&addOpts.InstanceType, flags.ImageInstanceType, "", flags.ImageInstanceTypeDesc)
	cmd.Flags().StringVarP(&addOpts.Name, flags.Name, flags.NameShort, "", flags.NameDesc)
	cmd.Flags().StringVarP(&addOpts.Desc, flags.Desc, flags.DescShort, "", flags.DescDesc)
	registerRuntimeArgs(cmd, &opts.RuntimeArgs, &opts.RemoveRuntimeArgs)
	command.BindResolveVerboseFlag(cmd, addOpts)
	command.BindResolveDebugFlag(cmd, addOpts)
}

func (f *flagRegistrar) RegisterEditFlags(cmd *cobra.Command, opts *ImageEditOptions) {
	editOpts := opts

	var tempName, tempDesc, tempModel, tempRuntime, tempInstanceType string
	cmd.Flags().StringVarP(&tempName, flags.Name, flags.NameShort, "", flags.NameDesc)
	cmd.Flags().StringVarP(&tempDesc, flags.Desc, flags.DescShort, "", flags.DescDesc)
	cmd.Flags().StringVarP(&tempModel, flags.ServiceModel, flags.ServiceModelShort, "", flags.ServiceModelDesc)
	cmd.Flags().StringVar(&tempRuntime, flags.ServiceRuntime, "", runtimeFlagHelp)
	cmd.Flags().StringVar(&tempInstanceType, flags.ImageInstanceType, "", flags.ImageInstanceTypeDesc)
	registerRuntimeArgs(cmd, &opts.RuntimeArgs, &opts.RemoveRuntimeArgs)
	command.BindResolveVerboseFlag(cmd, editOpts)
	command.BindResolveDebugFlag(cmd, editOpts)
}

func registerRuntimeArgs(cmd *cobra.Command, set, remove *[]string) {
	cmd.Flags().StringArrayVar(set, "runtime-arg", nil, "Pass `name[=value]` to the runtime, e.g. max-num-seqs=128 (repeatable, no secrets)")
	cmd.Flags().StringArrayVar(remove, "remove-runtime-arg", nil, "Remove a runtime option by `name` or skip its catalog recommendation (repeatable)")
}
