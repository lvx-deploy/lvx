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

package prune

import (
	"errors"
	"testing"

	"lvx-deploy/internal/clioutput"
)

func TestPruneDeletionFailureError(t *testing.T) {
	if err := pruneDeletionFailureError(0); err != nil {
		t.Fatalf("zero failures returned error: %v", err)
	}

	tests := []struct {
		name         string
		failureCount int
		want         string
	}{
		{name: "one", failureCount: 1, want: "failed to delete 1 orphaned resource"},
		{name: "multiple", failureCount: 2, want: "failed to delete 2 orphaned resources"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := pruneDeletionFailureError(tt.failureCount)
			if err == nil {
				t.Fatal("expected deletion failures to return an error")
			}
			if err.Error() != tt.want {
				t.Fatalf("error=%q want %q", err.Error(), tt.want)
			}
			var displayed *clioutput.DisplayedError
			if !errors.As(err, &displayed) {
				t.Fatalf("error type=%T want *clioutput.DisplayedError", err)
			}
		})
	}
}
