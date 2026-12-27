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
	"context"
	"errors"
	"reflect"
	"testing"

	"lvx-deploy/internal/repository"

	"github.com/spf13/cobra"
)

func TestProtectMutationsOwnsHooksAndReleasesOnErrors(t *testing.T) {
	for _, failure := range []string{"", "pre", "run", "post"} {
		t.Run(failure, func(t *testing.T) {
			t.Chdir(t.TempDir())
			repo := repository.New()
			cause := errors.New("injected command failure")
			var calls []string
			hook := func(stage string) func(*cobra.Command, []string) error {
				return func(cmd *cobra.Command, _ []string) error {
					calls = append(calls, stage)
					if _, _, err := repository.BeginMutation(context.Background(), repo); !errors.Is(err, repository.ErrProjectLocked) {
						t.Fatalf("%s ran without ownership: %v", stage, err)
					}
					_, borrowed, err := repository.BeginMutation(cmd.Context(), repo)
					if err != nil {
						t.Fatal(err)
					}
					if err := borrowed(); err != nil {
						t.Fatal(err)
					}
					if stage == failure {
						return cause
					}
					return nil
				}
			}
			cmd := ProtectMutations(&cobra.Command{Use: "mutate", SilenceErrors: true, SilenceUsage: true, PreRunE: hook("pre"), RunE: hook("run"), PostRunE: hook("post")})
			cmd.SetArgs(nil)
			err := cmd.Execute()
			if (err != nil) != (failure != "") || (err != nil && !errors.Is(err, cause)) {
				t.Fatalf("command error=%v", err)
			}
			want := []string{"pre", "run", "post"}
			if failure == "pre" {
				want = want[:1]
			}
			if failure == "run" {
				want = want[:2]
			}
			if !reflect.DeepEqual(calls, want) {
				t.Fatalf("hooks=%v, want %v", calls, want)
			}
			_, release, err := repository.BeginMutation(context.Background(), repo)
			if err != nil {
				t.Fatalf("command leaked lock: %v", err)
			}
			if err := release(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
