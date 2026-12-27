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

import (
	"testing"

	plantypes "lvx-deploy/internal/types/plan"
)

func TestServiceReconciledLogging_Matches(t *testing.T) {
	off := false
	enabled7 := &ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7}

	tests := []struct {
		name string
		rec  *ServiceReconciledLogging
		plan plantypes.ServiceLogging
		want bool
	}{
		{"nil record never matches", nil, plantypes.ServiceLogging{}, false},
		{"defaults match enabled/7", enabled7, plantypes.ServiceLogging{}, true},
		{"retention differs", enabled7, plantypes.ServiceLogging{Usage: plantypes.UsageLogging{RetentionDays: 30}}, false},
		{"disabled differs", enabled7, plantypes.ServiceLogging{Usage: plantypes.UsageLogging{Enabled: &off}}, false},
		{"disabled matches disabled", &ServiceReconciledLogging{UsageEnabled: false, UsageRetentionDays: 7},
			plantypes.ServiceLogging{Usage: plantypes.UsageLogging{Enabled: &off}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.rec.Matches(tt.plan); got != tt.want {
				t.Fatalf("Matches = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestServiceReconciledLogging_UsageEnabledMatches(t *testing.T) {
	off := false
	disabled := plantypes.ServiceLogging{Usage: plantypes.UsageLogging{Enabled: &off}}
	enabled := plantypes.ServiceLogging{}

	var nilRec *ServiceReconciledLogging
	if nilRec.UsageEnabledMatches(enabled) {
		t.Fatal("nil record (manifest never opted in) must not match enabled")
	}
	if !nilRec.UsageEnabledMatches(disabled) {
		t.Fatal("nil record already matches disabled: nothing to write")
	}
	rec := &ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7}
	if !rec.UsageEnabledMatches(plantypes.ServiceLogging{Usage: plantypes.UsageLogging{RetentionDays: 90}}) {
		t.Fatal("retention changes must not require a manifest write")
	}
	if rec.UsageEnabledMatches(disabled) {
		t.Fatal("disable must require a manifest write")
	}
}
