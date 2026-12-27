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

package plan

// DefaultTensorParallelSize is the vLLM default persisted on services when the CLI flag is omitted.
const DefaultTensorParallelSize = 1

// EffectiveTensorParallelSize returns n when n >= 1, otherwise DefaultTensorParallelSize.
func EffectiveTensorParallelSize(n int) int {
	if n < 1 {
		return DefaultTensorParallelSize
	}
	return n
}

// DefaultUsageLogRetentionDays is the CloudWatch retention for usage logs when unset.
const DefaultUsageLogRetentionDays = 7

// ServiceLogging groups per-service logging settings.
type ServiceLogging struct {
	Usage UsageLogging `json:"usage,omitempty" yaml:"usage,omitempty"`
}

// UsageLogging configures inference request usage logging for a service.
// Omitted fields resolve to defaults (enabled, 7 days) via EffectiveServiceLogging.
type UsageLogging struct {
	// Enabled is a pointer so an explicit false is distinct from an omitted value.
	Enabled       *bool `json:"enabled,omitempty" yaml:"enabled,omitempty"`
	RetentionDays int   `json:"retention_days,omitempty" yaml:"retention_days,omitempty"`
}

// IsEnabled reports whether usage logging is on; an omitted value means enabled.
func (u UsageLogging) IsEnabled() bool {
	return u.Enabled == nil || *u.Enabled
}

// EffectiveRetentionDays returns RetentionDays when set, otherwise DefaultUsageLogRetentionDays.
func (u UsageLogging) EffectiveRetentionDays() int {
	if u.RetentionDays <= 0 {
		return DefaultUsageLogRetentionDays
	}
	return u.RetentionDays
}

// EffectiveServiceLogging returns l with every omitted usage setting filled with its default.
func EffectiveServiceLogging(l ServiceLogging) ServiceLogging {
	enabled := l.Usage.IsEnabled()
	return ServiceLogging{Usage: UsageLogging{
		Enabled:       &enabled,
		RetentionDays: l.Usage.EffectiveRetentionDays(),
	}}
}

type Service struct {
	Component `yaml:",inline" json:",inline"`

	ImageID      string    `json:"image_id" yaml:"image_id"`
	InstanceType string    `json:"instance_type,omitempty" yaml:"instance_type,omitempty"`
	GPU          *ImageGPU `json:"gpu,omitempty" yaml:"gpu,omitempty"`
	Architecture string    `json:"architecture,omitempty" yaml:"architecture,omitempty"`
	Accelerator  string    `json:"accelerator,omitempty" yaml:"accelerator,omitempty"`
	// TensorParallelSize is the vLLM tensor parallel setting (default 1).
	TensorParallelSize int            `json:"tensor_parallel_size" yaml:"tensor_parallel_size"`
	Scaling            ServiceScaling `json:"scaling" yaml:"scaling"`
	// Logging holds usage logging settings (enabled by default, 7-day retention).
	Logging ServiceLogging `json:"logging,omitempty" yaml:"logging,omitempty"`
}

type ServiceScaling struct {
	MinInstances      int     `json:"min_instances" yaml:"min_instances"`
	MaxInstances      int     `json:"max_instances" yaml:"max_instances"`
	ConcurrencyTarget float64 `json:"concurrency_target,omitempty" yaml:"concurrency_target,omitempty"`
}

// DefaultConcurrencyTarget is the starting average number of in-flight chat requests per healthy instance.
const DefaultConcurrencyTarget = 1.0

// EffectiveConcurrencyTarget applies the default only to elastic services.
// Explicit nonzero values are preserved for validation, including invalid ones.
func (s ServiceScaling) EffectiveConcurrencyTarget() float64 {
	if s.ConcurrencyTarget == 0 && s.MaxInstances > s.MinInstances {
		return DefaultConcurrencyTarget
	}
	return s.ConcurrencyTarget
}
