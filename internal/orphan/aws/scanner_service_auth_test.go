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

package aws

import (
	"context"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/orphan"
)

func TestScanServiceAuthManifests(t *testing.T) {
	s3 := &fakePrefixS3Scanner{
		objectKeys: []string{
			defaults.ServiceAuthManifestKey("srv-orphan"),
			defaults.ServiceAuthManifestKey("srv-keep"),
			defaults.AWSControlPrefix + "auth/not-a-service.txt",
		},
	}
	scanner := &Scanner{
		projectID: "prj-1",
		region:    "us-west-2",
		project: ProjectResources{
			StorageBucket: "lvx-bucket",
		},
		serviceIDs: map[string]struct{}{
			"srv-keep": {},
		},
		s3: s3,
	}

	records, scanned, err := scanner.scanServiceAuthManifests(context.Background())
	if err != nil {
		t.Fatalf("scanServiceAuthManifests: %v", err)
	}
	if scanned != 3 {
		t.Fatalf("scanned = %d, want 3", scanned)
	}
	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}
	got := records[0]
	if got.ComponentID != "srv-orphan" {
		t.Fatalf("ComponentID=%q", got.ComponentID)
	}
	if got.ResourceType != ResourceTypeServiceAuthManifest {
		t.Fatalf("ResourceType=%q", got.ResourceType)
	}
	if got.Reason != orphan.ReasonServiceIDNotInState {
		t.Fatalf("Reason=%q", got.Reason)
	}
	wantResourceID := "s3://lvx-bucket/" + defaults.ServiceAuthManifestKey("srv-orphan")
	if got.ResourceID != wantResourceID {
		t.Fatalf("ResourceID=%q", got.ResourceID)
	}
	if !IsPruneableS3Artifact(got.ResourceType) {
		t.Fatal("expected service auth manifest to be pruneable")
	}
}

func TestScanServiceAuthManifests_NoBucket(t *testing.T) {
	scanner := &Scanner{projectID: "prj-1", region: "us-west-2"}
	records, scanned, err := scanner.scanServiceAuthManifests(context.Background())
	if err != nil {
		t.Fatalf("scanServiceAuthManifests: %v", err)
	}
	if scanned != 0 || len(records) != 0 {
		t.Fatalf("scanned=%d records=%d, want 0/0", scanned, len(records))
	}
}

func TestServiceIDFromAuthObjectKey(t *testing.T) {
	if got := serviceIDFromAuthObjectKey(defaults.ServiceAuthManifestKey("srv-abc")); got != "srv-abc" {
		t.Fatalf("got %q", got)
	}
	if got := serviceIDFromAuthObjectKey(defaults.AWSControlPrefix + "auth/bad/path.json"); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}
