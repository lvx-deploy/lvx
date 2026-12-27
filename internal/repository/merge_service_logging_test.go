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

package repository

import (
	"testing"

	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func mergeServiceLogging(t *testing.T, logging plantypes.ServiceLogging) plantypes.Service {
	t.Helper()
	planProj := plantypes.Project{
		ID: "prj-test1234",
		Services: []plantypes.Service{{
			Component:    plantypes.ComponentIDName("srv-test1234", "api"),
			ImageID:      "img-test1234",
			InstanceType: "g5.xlarge",
			Scaling:      plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1},
			Logging:      logging,
		}},
		Images: []plantypes.Image{{
			Component:    plantypes.ComponentIDName("img-test1234", "test-image"),
			InstanceType: "g5.xlarge",
			Resolved:     &plantypes.ImageResolution{},
		}},
	}
	merged, err := MergeProjects(planProj, state.Project{ID: "prj-test1234"})
	if err != nil {
		t.Fatalf("MergeProjects: %v", err)
	}
	if len(merged.Services) != 1 {
		t.Fatalf("services = %d", len(merged.Services))
	}
	got := PlanFromRuntime(merged).Services
	if len(got) != 1 {
		t.Fatalf("PlanFromRuntime services = %d", len(got))
	}
	return got[0]
}

func TestMergeProjects_ServiceLoggingMissingResolvesToDefaults(t *testing.T) {
	got := mergeServiceLogging(t, plantypes.ServiceLogging{})
	if !got.Logging.Usage.IsEnabled() || got.Logging.Usage.RetentionDays != plantypes.DefaultUsageLogRetentionDays {
		t.Fatalf("logging = %+v, want defaults", got.Logging.Usage)
	}
	if got.Logging.Usage.Enabled == nil {
		t.Fatal("defaults should be persisted explicitly on write")
	}
}

func TestMergeProjects_ServiceLoggingExplicitFalseSurvivesRoundTrip(t *testing.T) {
	off := false
	got := mergeServiceLogging(t, plantypes.ServiceLogging{
		Usage: plantypes.UsageLogging{Enabled: &off, RetentionDays: 30},
	})
	if got.Logging.Usage.Enabled == nil || *got.Logging.Usage.Enabled {
		t.Fatalf("explicit false lost: %+v", got.Logging.Usage)
	}
	if got.Logging.Usage.RetentionDays != 30 {
		t.Fatalf("retention = %d, want 30", got.Logging.Usage.RetentionDays)
	}
}

func TestServiceReconciledLoggingSurvivesStateRoundTrip(t *testing.T) {
	planProj := plantypes.Project{
		ID: "prj-test1234",
		Services: []plantypes.Service{{
			Component:    plantypes.ComponentIDName("srv-test1234", "api"),
			ImageID:      "img-test1234",
			InstanceType: "g5.xlarge",
			Scaling:      plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1},
		}},
		Images: []plantypes.Image{{
			Component:    plantypes.ComponentIDName("img-test1234", "test-image"),
			InstanceType: "g5.xlarge",
			Resolved:     &plantypes.ImageResolution{},
		}},
	}
	stateProj := state.Project{
		ID: "prj-test1234",
		Services: []state.Service{{
			Component: state.Component{ID: "srv-test1234", Name: "api"},
			Status:    state.ServiceStatusActive,
			AWS: &state.ServiceAWS{
				ReconciledLogging: &state.ServiceReconciledLogging{UsageEnabled: false, UsageRetentionDays: 30},
			},
		}},
	}
	merged, err := MergeProjects(planProj, stateProj)
	if err != nil {
		t.Fatalf("MergeProjects: %v", err)
	}
	rec := merged.Services[0].State.ReconciledLogging
	if rec == nil || rec.UsageEnabled || rec.UsageRetentionDays != 30 {
		t.Fatalf("merged record = %+v", rec)
	}

	out := StateProjectFromProject(merged)
	if len(out.Services) != 1 || out.Services[0].AWS == nil || out.Services[0].AWS.ReconciledLogging == nil {
		t.Fatalf("record lost writing state: %+v", out.Services)
	}
	if got := *out.Services[0].AWS.ReconciledLogging; got != *rec {
		t.Fatalf("round trip = %+v, want %+v", got, *rec)
	}
}

func TestServiceReconciledAuthManifestSurvivesStateRoundTrip(t *testing.T) {
	planProj := plantypes.Project{
		ID: "prj-test1234",
		Services: []plantypes.Service{{
			Component:    plantypes.ComponentIDName("srv-test1234", "api"),
			ImageID:      "img-test1234",
			InstanceType: "g5.xlarge",
		}},
		Images: []plantypes.Image{{
			Component: plantypes.ComponentIDName("img-test1234", "image"),
			Resolved:  &plantypes.ImageResolution{},
		}},
	}
	want := &state.ServiceReconciledAuthManifest{Fingerprint: "sha256:test", Revision: 42}
	stateProj := state.Project{
		ID: "prj-test1234",
		Services: []state.Service{{
			Component: state.ComponentIDName("srv-test1234", "api"),
			Status:    state.ServiceStatusActive,
			AWS:       &state.ServiceAWS{ReconciledAuthManifest: want},
		}},
	}
	merged, err := MergeProjects(planProj, stateProj)
	if err != nil {
		t.Fatal(err)
	}
	if got := merged.Services[0].State.ReconciledAuthManifest; got == nil || *got != *want {
		t.Fatalf("merged record = %+v, want %+v", got, want)
	}
	out := StateProjectFromProject(merged)
	if got := out.Services[0].AWS.ReconciledAuthManifest; got == nil || *got != *want {
		t.Fatalf("state round trip = %+v, want %+v", got, want)
	}
}
