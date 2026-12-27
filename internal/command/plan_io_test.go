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

package command

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type planIOFaultRepository struct {
	repository.Repository
	readErr, writeErr error
}

func (r planIOFaultRepository) ReadPlan() (plan.Project, error) { return plan.Project{}, r.readErr }
func (r planIOFaultRepository) ReadBothProjects() (state.Project, plan.Project, error) {
	return state.Project{}, plan.Project{}, r.readErr
}
func (r planIOFaultRepository) WritePlan(plan.Project) error { return r.writeErr }
func TestPlanIOPreservesErrorsWithoutPresenting(t *testing.T) {
	for _, readErr := range []error{repository.ErrPlanNotFound, errors.New("malformed YAML"), errors.New("permission denied")} {
		t.Run(readErr.Error(), func(t *testing.T) {
			dir := t.TempDir()
			cause := errors.New("replacement failed")
			repo := planIOFaultRepository{Repository: repository.NewWithPaths(filepath.Join(dir, "lvx-plan.yaml"), filepath.Join(dir, "lvx-state.yaml")), readErr: readErr, writeErr: cause}
			var buf bytes.Buffer
			ctx := clioutput.WithPresenter(context.Background(), clioutput.NewTestConsolePresenter(&buf, &buf))
			ctx, release, err := repository.BeginMutation(ctx, repo)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			if _, err := ReadPlanForMutation(ctx); !errors.Is(err, readErr) {
				t.Fatalf("read error lost: %v", err)
			}
			_, exists, err := ReadPlanIfExists(ctx)
			if errors.Is(readErr, repository.ErrPlanNotFound) {
				if exists || err != nil {
					t.Fatalf("missing plan: exists=%v err=%v", exists, err)
				}
			} else if !errors.Is(err, readErr) {
				t.Fatalf("invalid plan treated as absent: %v", err)
			}
			if err := SavePlan(ctx, plan.Project{}); !errors.Is(err, cause) {
				t.Fatalf("write error lost: %v", err)
			}
			if buf.Len() != 0 {
				t.Fatalf("repository coordination printed instead of propagating: %s", buf.String())
			}
		})
	}
}
