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

package endpoint

import (
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/flags"

	"github.com/spf13/cobra"
)

type flagRegistrar struct{}

func (f *flagRegistrar) RegisterAddFlags(cmd *cobra.Command, opts *EndpointAddOptions) {
	addOpts := opts

	cmd.Flags().StringVarP(&addOpts.Name, flags.Name, flags.NameShort, "", flags.NameDesc)
	cmd.Flags().StringVarP(&addOpts.Desc, flags.Desc, flags.DescShort, "", flags.DescDesc)

	cmd.Flags().StringVar(&addOpts.Hostname, flags.EndpointHostname, "", flags.EndpointHostnameDesc)
	cmd.Flags().StringVar(&addOpts.PathPrefix, flags.EndpointPathPrefix, defaults.EndpointPathPrefix, flags.EndpointPathPrefixDesc)
	cmd.Flags().BoolVar(&addOpts.RequireAuth, flags.EndpointRequireAuth, true, flags.EndpointRequireAuthDesc)
	var tempPublicRateLimit int
	cmd.Flags().IntVar(&tempPublicRateLimit, flags.EndpointPublicRateLimit, 0, flags.EndpointPublicRateLimitDesc)
	withKeyFlag := &withKeyFlagValue{option: &addOpts.WithKey}
	cmd.Flags().VarP(withKeyFlag, flags.EndpointWithKey, flags.EndpointWithKeyShort, flags.EndpointWithKeyDesc)
	cmd.Flags().Lookup(flags.EndpointWithKey).NoOptDefVal = "true"

	defaultRateLimit := defaults.DefaultRateLimitPerMin
	addOpts.WithKeyRateLimitPerMin = &defaultRateLimit
	cmd.Flags().IntVar(addOpts.WithKeyRateLimitPerMin, flags.KeyRateLimitPerMin, defaults.DefaultRateLimitPerMin, flags.KeyRateLimitPerMinDesc)
}

func (f *flagRegistrar) RegisterEditFlags(cmd *cobra.Command, opts *EndpointEditOptions) {
	var tempName, tempDesc, tempHostname, tempPathPrefix, tempService string
	var tempRequireAuth bool
	var tempPublicRateLimit int

	cmd.Flags().StringVarP(&tempName, flags.Name, flags.NameShort, "", flags.NameDesc)
	cmd.Flags().StringVarP(&tempDesc, flags.Desc, flags.DescShort, "", flags.DescDesc)

	cmd.Flags().StringVar(&tempService, flags.EndpointService, "", flags.EndpointServiceDesc)
	cmd.Flags().StringVar(&tempHostname, flags.EndpointHostname, "", flags.EndpointHostnameDesc)
	cmd.Flags().StringVar(&tempPathPrefix, flags.EndpointPathPrefix, "", flags.EndpointPathPrefixDesc)
	cmd.Flags().BoolVar(&tempRequireAuth, flags.EndpointRequireAuth, true, flags.EndpointRequireAuthDesc)
	cmd.Flags().IntVar(&tempPublicRateLimit, flags.EndpointPublicRateLimit, 0, flags.EndpointPublicRateLimitDesc)
}
