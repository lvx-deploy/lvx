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

package state

import plantypes "lvx-deploy/internal/types/plan"

// ServiceReconciledLogging records the usage logging settings last applied
// successfully at deploy time. A nil record means the service predates usage logging
// (no usage log group, auth manifest without the opt-in flag).
type ServiceReconciledLogging struct {
	UsageEnabled       bool `json:"usage_enabled" yaml:"usage_enabled"`
	UsageRetentionDays int  `json:"usage_retention_days" yaml:"usage_retention_days"`
}

// NewServiceReconciledLogging snapshots the effective usage settings of l.
func NewServiceReconciledLogging(l plantypes.ServiceLogging) ServiceReconciledLogging {
	return ServiceReconciledLogging{
		UsageEnabled:       l.Usage.IsEnabled(),
		UsageRetentionDays: l.Usage.EffectiveRetentionDays(),
	}
}

// Matches reports whether the snapshot equals the effective usage settings of l.
func (r *ServiceReconciledLogging) Matches(l plantypes.ServiceLogging) bool {
	return r != nil && *r == NewServiceReconciledLogging(l)
}

// UsageEnabledMatches reports whether the deployed auth manifest already carries the
// enabled flag l asks for; a nil record means the flag was never written (disabled).
func (r *ServiceReconciledLogging) UsageEnabledMatches(l plantypes.ServiceLogging) bool {
	return (r != nil && r.UsageEnabled) == l.Usage.IsEnabled()
}
