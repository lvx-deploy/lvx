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

import "testing"

func TestStagingBucketCandidatesFromStateAndConvention(t *testing.T) {
	t.Parallel()

	s := &Scanner{
		projectID: "prj-test1234",
		region:    "us-west-2",
		project: ProjectResources{
			StorageBucket: "lvx-bucket-from-state",
			AccountID:     "123456789012",
		},
	}
	got := s.stagingBucketCandidates()
	if len(got) != 2 {
		t.Fatalf("candidates = %v, want 2 entries", got)
	}
	if got[0] != "lvx-bucket-from-state" {
		t.Fatalf("first candidate = %q", got[0])
	}
	if got[1] != "lvx-deploy-123456789012-us-west-2-prj-test1234" {
		t.Fatalf("second candidate = %q", got[1])
	}
}

func TestStagingBucketCandidatesDedupesStateAndConvention(t *testing.T) {
	t.Parallel()

	name := "lvx-deploy-123456789012-us-west-2-prj-test1234"
	s := &Scanner{
		projectID: "prj-test1234",
		region:    "us-west-2",
		project: ProjectResources{
			StorageBucket: name,
			AccountID:     "123456789012",
		},
	}
	got := s.stagingBucketCandidates()
	if len(got) != 1 || got[0] != name {
		t.Fatalf("candidates = %v, want [%q]", got, name)
	}
}
