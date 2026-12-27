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

package service

import (
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/types/plan"

	"github.com/spf13/cobra"
)

type flagRegistrar struct{}

func (f *flagRegistrar) RegisterAddFlags(cmd *cobra.Command, opts *ServiceAddOptions) {
	addOpts := opts

	if addOpts.MinInstances == nil {
		val := defaults.ServiceMinInstances
		addOpts.MinInstances = &val
	}
	if addOpts.MaxInstances == nil {
		val := defaults.ServiceMaxInstances
		addOpts.MaxInstances = &val
	}

	cmd.Flags().StringVarP(&addOpts.Name, flags.Name, flags.NameShort, "", flags.NameDesc)
	cmd.Flags().StringVarP(&addOpts.Desc, flags.Desc, flags.DescShort, "", flags.DescDesc)
	cmd.Flags().StringVar(&addOpts.InstanceType, flags.ServiceInstanceType, "", flags.ServiceInstanceTypeDesc)
	cmd.Flags().IntVarP(addOpts.MinInstances, flags.ServiceMinInstances, flags.ServiceMinInstancesShort, *addOpts.MinInstances, flags.ServiceMinInstancesDesc)
	cmd.Flags().IntVarP(addOpts.MaxInstances, flags.ServiceMaxInstances, flags.ServiceMaxInstancesShort, *addOpts.MaxInstances, flags.ServiceMaxInstancesDesc)
	cmd.Flags().Float64(flags.ServiceConcurrencyTarget, 0, flags.ServiceConcurrencyTargetDesc)
	// Defaults here only drive --help; BindAddFlags records values only when the flag is set.
	var usageLogging bool
	var usageLogRetention int
	cmd.Flags().BoolVar(&usageLogging, flags.ServiceUsageLogging, true, flags.ServiceUsageLoggingDesc)
	cmd.Flags().IntVar(&usageLogRetention, flags.ServiceUsageLogRetention, plan.DefaultUsageLogRetentionDays, flags.ServiceUsageLogRetentionDesc)
}

func (f *flagRegistrar) RegisterEditFlags(cmd *cobra.Command, _ *ServiceEditOptions) {
	var tempName, tempDesc, tempImage, tempInstanceType string
	var tempMinInstances, tempMaxInstances, tempUsageLogRetention int
	var tempUsageLogging bool

	cmd.Flags().StringVarP(&tempName, flags.Name, flags.NameShort, "", flags.NameDesc)
	cmd.Flags().StringVarP(&tempDesc, flags.Desc, flags.DescShort, "", flags.DescDesc)
	cmd.Flags().StringVar(&tempImage, flags.ServiceImage, "", flags.ServiceImageDesc)
	cmd.Flags().StringVar(&tempInstanceType, flags.ServiceInstanceType, "", flags.ServiceInstanceTypeDesc)
	cmd.Flags().IntVarP(&tempMinInstances, flags.ServiceMinInstances, flags.ServiceMinInstancesShort, 0, flags.ServiceMinInstancesDesc)
	cmd.Flags().IntVarP(&tempMaxInstances, flags.ServiceMaxInstances, flags.ServiceMaxInstancesShort, 0, flags.ServiceMaxInstancesDesc)
	cmd.Flags().Float64(flags.ServiceConcurrencyTarget, 0, flags.ServiceConcurrencyTargetDesc)
	cmd.Flags().BoolVar(&tempUsageLogging, flags.ServiceUsageLogging, false, flags.ServiceUsageLoggingDesc)
	cmd.Flags().IntVar(&tempUsageLogRetention, flags.ServiceUsageLogRetention, 0, flags.ServiceUsageLogRetentionDesc)
}
