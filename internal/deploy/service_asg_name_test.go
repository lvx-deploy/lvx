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

package deploy

import (
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestServiceASGName_JournalPreferred(t *testing.T) {
	t.Parallel()
	journal := &state.AWSDeployJournal{
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyServiceASG: {Name: "lvx-recorded-srv-1"},
		},
	}
	if got := ServiceASGName("prj-test", "srv-1", journal); got != "lvx-recorded-srv-1" {
		t.Fatalf("got %q", got)
	}
}

func TestServiceASGName_CanonicalWhenJournalEmpty(t *testing.T) {
	t.Parallel()
	if got := ServiceASGName("prj-test", "srv-1", nil); got != "lvx-prj-test-srv-1" {
		t.Fatalf("got %q", got)
	}
}
