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

package key

import (
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/flags"

	"github.com/spf13/cobra"
)

type flagRegistrar struct{}

func (f *flagRegistrar) RegisterAddFlags(cmd *cobra.Command, opts *KeyAddOptions) {
	defaultRateLimit := defaults.DefaultRateLimitPerMin
	addOpts := opts
	addOpts.RateLimitPerMin = &defaultRateLimit

	cmd.Flags().StringVarP(&addOpts.Name, flags.Name, flags.NameShort, "", flags.NameDesc)
	cmd.Flags().StringVarP(&addOpts.Desc, flags.Desc, flags.DescShort, "", flags.DescDesc)

	cmd.Flags().IntVar(addOpts.RateLimitPerMin, flags.KeyRateLimitPerMin, defaults.DefaultRateLimitPerMin, flags.KeyRateLimitPerMinDesc)

}

func (f *flagRegistrar) RegisterEditFlags(cmd *cobra.Command, opts *KeyEditOptions) {
	var tempName, tempDesc string
	var tempRateLimitPerMin int

	cmd.Flags().StringVarP(&tempName, flags.Name, flags.NameShort, "", flags.NameDesc)
	cmd.Flags().StringVarP(&tempDesc, flags.Desc, flags.DescShort, "", flags.DescDesc)

	cmd.Flags().IntVar(&tempRateLimitPerMin, flags.KeyRateLimitPerMin, 0, flags.KeyRateLimitPerMinDesc)

}
