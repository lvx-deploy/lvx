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
	"testing"

	"lvx-deploy/internal/types/state"
)

func TestProjectResourcesFromState(t *testing.T) {
	t.Parallel()
	sp := state.Project{
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				AccountID: "123456789012",
				Storage:   state.Storage{BucketName: "lvx-bucket"},
				Secrets: state.ProviderSecrets{
					DockerHub:   state.DockerHubSecret{CredentialsSecretARN: "arn:docker"},
					HuggingFace: state.HuggingFaceSecret{CredentialsSecretARN: "arn:hf"},
				},
			},
		},
	}
	got := ProjectResourcesFromState(sp)
	if got.StorageBucket != "lvx-bucket" {
		t.Fatalf("bucket = %q", got.StorageBucket)
	}
	if got.AccountID != "123456789012" {
		t.Fatalf("account ID = %q", got.AccountID)
	}
	if got.DockerHubSecretARN != "arn:docker" {
		t.Fatalf("Docker Hub ARN = %q", got.DockerHubSecretARN)
	}
}

func TestOrphanProjectStorageBucket_KnownBucketNotOrphaned(t *testing.T) {
	t.Parallel()
	s := &Scanner{
		projectID: "prj-test1234",
		region:    "us-west-2",
		project:   ProjectResources{StorageBucket: "lvx-bucket"},
	}
	_, ok := s.orphanProjectStorageBucket("lvx-bucket", map[string]string{"Name": "lvx-bucket"})
	if ok {
		t.Fatal("expected known storage bucket to not be orphaned")
	}
}

func TestOrphanProjectStorageBucket_UnknownBucketOrphaned(t *testing.T) {
	t.Parallel()
	s := &Scanner{
		projectID: "prj-test1234",
		region:    "us-west-2",
		project:   ProjectResources{StorageBucket: "lvx-bucket"},
	}
	record, ok := s.orphanProjectStorageBucket("lvx-other", map[string]string{})
	if !ok {
		t.Fatal("expected unknown storage bucket to be orphaned")
	}
	if record.Reason != "project_storage_not_in_state" {
		t.Fatalf("reason = %q", record.Reason)
	}
}
