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

package types_test

import (
	"testing"

	"lvx-deploy/internal/types"
)

func TestModelDeleteJournalMapsComplete(t *testing.T) {
	for _, key := range types.AWSModelDeleteStepOrder {
		if _, ok := types.ModelStepMetadata[key]; !ok {
			t.Fatalf("ModelStepMetadata missing %s", key)
		}
		if _, ok := types.ModelStepDisplayName[key]; !ok {
			t.Fatalf("ModelStepDisplayName missing %s", key)
		}
	}
	if types.AWSModelDeleteStepOrder[1] != types.StepAWSModelS3Delete {
		t.Fatalf("expected s3.delete as second step, got %s", types.AWSModelDeleteStepOrder[1])
	}
}

func TestImageDeleteJournalIncludesS3Purge(t *testing.T) {
	found := false
	for _, key := range types.AWSImageDeleteStepOrder {
		if key == types.StepAWSImageS3Purge {
			found = true
		}
		if _, ok := types.ImageStepMetadata[key]; !ok {
			t.Fatalf("ImageStepMetadata missing %s", key)
		}
		if _, ok := types.ImageStepDisplayName[key]; !ok {
			t.Fatalf("ImageStepDisplayName missing %s", key)
		}
	}
	if !found {
		t.Fatal("expected aws.image.s3.purge in delete step order")
	}
}

func TestProjectShellDeleteJournalMapsComplete(t *testing.T) {
	for _, key := range types.AWSProjectShellDeleteStepOrder {
		if _, ok := types.ProjectStepMetadata[key]; !ok {
			t.Fatalf("ProjectStepMetadata missing %s", key)
		}
		if _, ok := types.ProjectStepDisplayName[key]; !ok {
			t.Fatalf("ProjectStepDisplayName missing %s", key)
		}
	}
}
