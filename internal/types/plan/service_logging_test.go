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

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func boolPtr(v bool) *bool { return &v }

func TestEffectiveServiceLogging_Defaults(t *testing.T) {
	got := EffectiveServiceLogging(ServiceLogging{})
	if got.Usage.Enabled == nil || !*got.Usage.Enabled {
		t.Fatalf("omitted enabled should resolve to true, got %v", got.Usage.Enabled)
	}
	if got.Usage.RetentionDays != DefaultUsageLogRetentionDays {
		t.Fatalf("retention = %d, want %d", got.Usage.RetentionDays, DefaultUsageLogRetentionDays)
	}
}

func TestEffectiveServiceLogging_ExplicitFalseIsNotOmitted(t *testing.T) {
	got := EffectiveServiceLogging(ServiceLogging{Usage: UsageLogging{Enabled: boolPtr(false), RetentionDays: 30}})
	if got.Usage.Enabled == nil || *got.Usage.Enabled {
		t.Fatalf("explicit false must stay false, got %v", got.Usage.Enabled)
	}
	if got.Usage.RetentionDays != 30 {
		t.Fatalf("retention = %d, want 30", got.Usage.RetentionDays)
	}
	if got.Usage.IsEnabled() {
		t.Fatal("IsEnabled should be false")
	}
}

func TestEffectiveServiceLogging_PartialConfig(t *testing.T) {
	onlyRetention := EffectiveServiceLogging(ServiceLogging{Usage: UsageLogging{RetentionDays: 14}})
	if !onlyRetention.Usage.IsEnabled() || onlyRetention.Usage.RetentionDays != 14 {
		t.Fatalf("retention-only config = %+v", onlyRetention.Usage)
	}
	onlyDisabled := EffectiveServiceLogging(ServiceLogging{Usage: UsageLogging{Enabled: boolPtr(false)}})
	if onlyDisabled.Usage.IsEnabled() || onlyDisabled.Usage.RetentionDays != DefaultUsageLogRetentionDays {
		t.Fatalf("disabled-only config = %+v", onlyDisabled.Usage)
	}
}

func TestServiceLogging_YAMLOmittedWhenUnset(t *testing.T) {
	data, err := yaml.Marshal(Service{ImageID: "img-1"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "logging") {
		t.Fatalf("unset logging should not serialize:\n%s", data)
	}
}

func TestServiceLogging_YAMLRoundTripKeepsExplicitFalse(t *testing.T) {
	in := Service{
		ImageID: "img-1",
		Logging: ServiceLogging{Usage: UsageLogging{Enabled: boolPtr(false), RetentionDays: 14}},
	}
	data, err := yaml.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"logging:", "usage:", "enabled: false", "retention_days: 14"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("missing %q in:\n%s", want, data)
		}
	}
	var out Service
	if err := yaml.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if out.Logging.Usage.Enabled == nil || *out.Logging.Usage.Enabled {
		t.Fatalf("round-trip lost explicit false: %+v", out.Logging.Usage)
	}
	if out.Logging.Usage.RetentionDays != 14 {
		t.Fatalf("retention = %d", out.Logging.Usage.RetentionDays)
	}
}

func TestServiceLogging_YAMLMissingBlockResolvesToDefaults(t *testing.T) {
	var svc Service
	if err := yaml.Unmarshal([]byte("image_id: img-1\ntensor_parallel_size: 1\n"), &svc); err != nil {
		t.Fatal(err)
	}
	got := EffectiveServiceLogging(svc.Logging)
	if !got.Usage.IsEnabled() || got.Usage.RetentionDays != DefaultUsageLogRetentionDays {
		t.Fatalf("missing block should resolve to defaults, got %+v", got.Usage)
	}
}
