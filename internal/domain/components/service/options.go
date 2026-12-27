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
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/instancepolicy"
)

type ServiceAddOptions struct {
	command.BaseAddOptions

	Image        string
	InstanceType string

	instanceJumpSection string
	instanceJumpSkip    string

	instanceOfferings instancepolicy.Snapshot

	// UsageLogging and UsageLogRetention are nil unless the flag was provided.
	UsageLogging      *bool
	UsageLogRetention *int

	command.ScalingOptions
}

type ServiceEditOptions struct {
	command.BaseEditOptions

	Image    string
	ImageSet bool

	InstanceType    string
	InstanceTypeSet bool

	instanceJumpSection string
	instanceJumpSkip    string

	instanceOfferings instancepolicy.Snapshot

	UsageLogging      *bool
	UsageLogRetention *int

	command.ScalingOptions
}
