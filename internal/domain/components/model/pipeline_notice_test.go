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

package model

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/types/plan"
)

func TestModelSourcePipelineNotice(t *testing.T) {
	for _, tc := range []struct {
		name, tag string
		warn      bool
	}{
		{"unsupported", "text-to-video", true},
		{"supported", "text-generation", false},
		{"normalized supported", " Text-Generation ", false},
		{"missing", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprintf(w, `{"sha":"deadbeef","pipeline_tag":%q}`, tc.tag)
			}))
			defer srv.Close()
			oldURL := hfRevisionAPIURL
			hfRevisionAPIURL = func(_, _ string) string { return srv.URL }
			defer func() { hfRevisionAPIURL = oldURL }()

			for _, action := range []string{"add", "source edit", "metadata edit"} {
				t.Run(action, func(t *testing.T) {
					ctx := t.Context()
					var err error
					var messages []clioutput.Message
					switch action {
					case "add":
						m, addErr := (&adder{}).AddNew(ctx, &ModelAddOptions{Ref: "org/model"}, nil)
						err = addErr
						messages = (&Handler{}).AddPostMessages(ctx, nil, m, nil)
					case "source edit":
						opts := &ModelEditOptions{SourceRef: "org/model", SourceRefSet: true}
						m, editErr := (&updater{}).UpdateComponent(ctx, &plan.Model{}, opts)
						err = editErr
						if m != nil {
							messages = (&Handler{}).EditPostMessages(nil, *m, opts)
						}
					case "metadata edit":
						m, editErr := (&updater{}).UpdateComponent(ctx, &plan.Model{}, &ModelEditOptions{})
						err = editErr
						if m != nil {
							messages = (&Handler{}).EditPostMessages(nil, *m, &ModelEditOptions{})
						}
					}
					if err != nil {
						t.Fatal(err)
					}
					wantWarn := tc.warn && action != "metadata edit"
					if got := len(messages) > 0; got != wantWarn {
						t.Fatalf("warnings = %v, want warning %v", messages, wantWarn)
					}
					if wantWarn && !strings.Contains(messages[0].Details, "This model uses a non-text-generation pipeline") {
						t.Fatalf("warning lacks guidance: %q", messages[0].Details)
					}
				})
			}
		})
	}
}
