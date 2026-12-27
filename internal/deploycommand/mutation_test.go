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

package deploycommand

import (
	"context"
	"errors"
	"strings"
	"testing"

	"lvx-deploy/internal/repository"
)

func TestRunBorrowsMutationAndReleasesErrors(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	ctx, release, err := repository.BeginMutation(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	// Missing project fails before AWS setup, but must not reacquire its owner's lock.
	if err := Run(ctx, RunOptions{DryRun: true, Yes: true}); err == nil || errors.Is(err, repository.ErrProjectLocked) || !strings.Contains(err.Error(), "lvx-plan.yaml not found") {
		t.Fatalf("nested deploy error=%v", err)
	}
	if _, _, err := repository.BeginMutation(context.Background(), repo); !errors.Is(err, repository.ErrProjectLocked) {
		t.Fatalf("nested deploy released outer session: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), RunOptions{DryRun: true, Yes: true}); err == nil || errors.Is(err, repository.ErrProjectLocked) || !strings.Contains(err.Error(), "lvx-plan.yaml not found") {
		t.Fatalf("deploy error=%v", err)
	}
	_, again, err := repository.BeginMutation(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := again(); err != nil {
		t.Fatal(err)
	}
}
