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

package plan

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestProjectDeleteNote(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Project: planner.ProjectDiff{DeletePending: true, ToDestroyShell: true},
		},
	}
	if got := f.projectDeleteNote(); got != projectDeletePlanNote {
		t.Fatalf("note = %q, want %q", got, projectDeletePlanNote)
	}

	f.diff.Project.ToDestroyShell = false
	if got := f.projectDeleteNote(); got != projectDeletePlanNote {
		t.Fatalf("deferred shell note = %q, want same unified note", got)
	}

	f.diff.Project.DeletePending = false
	if got := f.projectDeleteNote(); got != "" {
		t.Fatalf("note = %q, want empty", got)
	}
}

func TestImageBuildBlockedNotes(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Assets: types.ProjectAssets{
					Models: []plan.Model{{Component: plan.ComponentIDName("mdl-abc12345", "small-model")}},
					Images: []plan.Image{{
						Component: plan.ComponentIDName("img-test1234", "sim1"),
						ModelID:   "mdl-abc12345",
					}},
				},
			},
			State: &types.Project{
				Assets: types.ProjectAssets{
					StateModels: []state.Model{{
						Component: state.ComponentID("mdl-abc12345"),
						Status:    state.ModelStatusStaging,
					}},
				},
			},
			Images: planner.ImageDiff{
				ToBuild: []plan.Image{{
					Component: plan.Component{
						Name:     "sim1",
						ID:       "img-test1234",
						OnDeploy: common.ActionCreate,
					},
					ModelID: "mdl-abc12345",
				}},
			},
		},
	}

	notes := f.imageBuildBlockedNotes()
	if len(notes) != 1 {
		t.Fatalf("notes = %#v, want 1", notes)
	}
	if !strings.Contains(notes[0], "sim1") || !strings.Contains(notes[0], "STAGING") {
		t.Fatalf("note = %q", notes[0])
	}
}

func TestImageBuildFailureNotes(t *testing.T) {
	f := &Formatter{
		sty: stylesForGolden(),
		diff: &planner.DiffResult{
			Images: planner.ImageDiff{
				ToBuild: []plan.Image{
					{Component: plan.ComponentIDName("img-e4jnbp8j", "q-img")},
					{Component: plan.ComponentIDName("img-o2xnp5ik", "q-audio2")},
					{Component: plan.ComponentIDName("img-new", "new-image")},
				},
			},
			State: &types.Project{
				Assets: types.ProjectAssets{
					StateImages: []state.Image{{
						Component: state.ComponentIDName("img-e4jnbp8j", "q-img"),
						Status:    state.ImageStatusError,
						Build: state.ImageBuild{
							Error: &common.StagingError{
								Message:     "health check timed out at http://127.0.0.1:8000/health No launch image was created.",
								Diagnostics: []string{"Recent container logs (last 20 lines):", "detailed startup traceback"},
							},
						},
					}, {
						Component: state.ComponentIDName("img-o2xnp5ik", "q-audio2"),
						Status:    state.ImageStatusError,
						Build: state.ImageBuild{Error: &common.StagingError{
							Message: "health check timed out at http://127.0.0.1:8000/health No launch image was created.",
						}},
					}},
				},
			},
		},
	}

	notes := f.stagingFailureNotes()
	if len(notes) != 1 {
		t.Fatalf("notes = %#v, want one grouped retry note", notes)
	}
	doc := clioutput.NewDocument(stylesForGolden())
	doc.PlanInfoNotes(notes)
	got := doc.String()
	for _, unwanted := range []string{"No launch image", "127.0.0.1", "traceback", "new-image", "never became healthy"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("plan note includes unnecessary detail %q:\n%s", unwanted, got)
		}
	}
	if resume := f.formatResumeState(); resume != "" {
		t.Fatalf("scheduled retries should not repeat in Resume State:\n%s", resume)
	}
	clioutput.AssertDocumentInvariants(t, "image_build_retry_notes", got)
	clioutput.AssertGolden(t, "format_image_build_retry_notes", got)
}

func TestImageBuildFailureNotes_CompactReasons(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Images: planner.ImageDiff{
				ToBuild: []plan.Image{{
					Component: plan.ComponentIDName("img-test1234", "sim1"),
					Resolved: &plan.ImageResolution{
						Model: plan.ImageModelSnapshot{
							Ref: "Wan-AI/Wan2.1-T2V-1.3B-Diffusers",
							Source: common.ModelSource{
								Type: common.ModelSourceTypeHuggingFace,
								HuggingFace: &common.ModelSourceHuggingFace{
									PipelineTag: "text-to-video",
								},
							},
						},
						Runtime: plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM},
					},
				}},
			},
			State: &types.Project{
				Assets: types.ProjectAssets{
					StateImages: []state.Image{{
						Component: state.ComponentIDName("img-test1234", "sim1"),
						Status:    state.ImageStatusError,
						Build: state.ImageBuild{
							Error: &common.StagingError{
								Message: "health check timed out at http://127.0.0.1:8000/health",
							},
						},
					}},
				},
			},
		},
	}

	for _, tc := range []struct {
		name string
		err  *common.StagingError
		want string
	}{
		{"timeout", f.diff.State.Assets.StateImages[0].Build.Error, "health check timed out"},
		{"oom", &common.StagingError{
			Message:   "inference container stopped before becoming healthy",
			Container: &common.StagingContainerFailure{Status: "exited", ExitCode: new(137), OOMKilled: new(true)},
		}, "inference container was OOM-killed (exit code 137)"},
		{"exit", &common.StagingError{
			Message:   "inference container stopped before becoming healthy",
			Container: &common.StagingContainerFailure{Status: "exited", ExitCode: new(1), OOMKilled: new(false)},
		}, "inference container exited with code 1 (OOM-killed: no)"},
		{"other", &common.StagingError{Message: "docker run failed No launch image was created.\nmore detail"}, "docker run failed"},
		{"missing", nil, "build failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.diff.State.Assets.StateImages[0].Build.Error = tc.err
			for _, verbose := range []bool{false, true} {
				f.verbose = verbose
				notes := f.stagingFailureNotes()
				if len(notes) != 1 || !strings.Contains(notes[0], "Deploy will retry 1 failed image build:\n    sim1 (img-test1234) - "+tc.want+"\n") {
					t.Fatalf("unexpected retry note: %#v", notes)
				}
				for _, unwanted := range []string{"--runtime", "Embedding-only", "No launch image", "traceback", "more detail"} {
					if strings.Contains(notes[0], unwanted) {
						t.Fatalf("retry note includes unnecessary detail %q: %#v", unwanted, notes)
					}
				}
			}
		})
	}
}

func TestImagePendingDeps_ReadyAssets(t *testing.T) {
	img := plan.Image{
		ModelID: "mdl-a",
		Resolved: &plan.ImageResolution{
			Runtime: plan.ImageRuntimeSnapshot{Digest: "sha256:runtime"},
		},
	}
	pending := imagePendingDeps(
		img,
		planModelMap([]plan.Model{{Component: plan.ComponentID("mdl-a")}}),
		stateModelMap([]state.Model{{Component: state.ComponentID("mdl-a"), Status: state.ModelStatusReady}}),
	)
	if len(pending) != 0 {
		t.Fatalf("pending = %#v, want none", pending)
	}
}

func TestServiceImageBlockedNotes_Create(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Assets: types.ProjectAssets{
					Images: []plan.Image{{Component: plan.ComponentIDName("img-test1234", "sim1")}},
				},
			},
			State: &types.Project{
				Assets: types.ProjectAssets{
					StateImages: []state.Image{{
						Component: state.ComponentID("img-test1234"),
						Status:    state.ImageStatusPending,
					}},
				},
			},
			Services: planner.ServiceDiff{
				ToCreate: []types.Service{{
					ID:   "srv-new00001",
					Plan: types.ServiceConfig{Name: "api", ImageID: "img-test1234"},
				}},
			},
		},
	}

	notes := f.serviceImageBlockedNotes()
	if len(notes) != 1 {
		t.Fatalf("notes = %#v, want 1", notes)
	}
	if !strings.Contains(notes[0], "api (srv-new00001)") {
		t.Fatalf("note = %q, want service label", notes[0])
	}
	if !strings.Contains(notes[0], "sim1 (img-test1234)") {
		t.Fatalf("note = %q, want image display name", notes[0])
	}
}

func TestServiceImageBlockedNotes_Update(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Assets: types.ProjectAssets{
					Images: []plan.Image{{Component: plan.ComponentIDName("img-test1234", "sim1")}},
				},
			},
			State: &types.Project{
				Assets: types.ProjectAssets{
					StateImages: []state.Image{{
						Component: state.ComponentID("img-test1234"),
						Status:    state.ImageStatusError,
					}},
				},
			},
			Services: planner.ServiceDiff{
				ToUpdate: []types.Service{{
					ID:   "srv-upd00001",
					Plan: types.ServiceConfig{Name: "api", ImageID: "img-test1234"},
				}},
			},
		},
	}

	notes := f.serviceImageBlockedNotes()
	if len(notes) != 1 {
		t.Fatalf("notes = %#v, want 1", notes)
	}
	if !strings.Contains(notes[0], "blocked until image") || !strings.Contains(notes[0], "READY") {
		t.Fatalf("note = %q", notes[0])
	}
}

func TestServiceImageBlockedNotes_ReadyImageSkipped(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			State: &types.Project{
				Assets: types.ProjectAssets{
					StateImages: []state.Image{{
						Component: state.ComponentID("img-test1234"),
						Status:    state.ImageStatusReady,
					}},
				},
			},
			Services: planner.ServiceDiff{
				ToCreate: []types.Service{{
					ID:   "srv-new00001",
					Plan: types.ServiceConfig{ImageID: "img-test1234"},
				}},
			},
		},
	}

	notes := f.serviceImageBlockedNotes()
	if len(notes) != 0 {
		t.Fatalf("notes = %#v, want none when image READY", notes)
	}
}

func TestImmutableImageReleaseNotes(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Assets: types.ProjectAssets{
					Images: []plan.Image{{Component: plan.ComponentIDName("img-test1234", "sim1")}},
				},
				Services: []types.Service{{
					ID:   "srv-live0001",
					Plan: types.ServiceConfig{Name: "api", ImageID: "img-test1234"},
				}},
			},
			State: &types.Project{
				Services: []types.Service{{
					ID:    "srv-live0001",
					State: types.ServiceState{Status: state.ServiceStatusActive},
				}},
			},
			Images: planner.ImageDiff{
				ToBuild: []plan.Image{{Component: plan.ComponentIDName("img-test1234", "sim1")}},
			},
		},
	}

	notes := f.immutableImageReleaseNotes()
	if len(notes) != 1 {
		t.Fatalf("notes = %#v, want 1", notes)
	}
	if !strings.Contains(notes[0], "sim1") || !strings.Contains(notes[0], "img-test1234") {
		t.Fatalf("note = %q", notes[0])
	}
	if !strings.Contains(notes[0], "keep their current launch image") {
		t.Fatalf("note = %q, want immutable-release wording", notes[0])
	}
	if strings.Contains(notes[0], "UPDATE") || strings.Contains(notes[0], "instance refresh") {
		t.Fatalf("note = %q, must not suggest in-place update", notes[0])
	}
}

func TestImmutableImageReleaseNotes_NoActiveService(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Services: []types.Service{{
					ID:   "srv-new00001",
					Plan: types.ServiceConfig{ImageID: "img-test1234"},
				}},
			},
			State: &types.Project{},
			Images: planner.ImageDiff{
				ToBuild: []plan.Image{{Component: plan.ComponentIDName("img-test1234", "sim1")}},
			},
		},
	}

	notes := f.immutableImageReleaseNotes()
	if len(notes) != 0 {
		t.Fatalf("notes = %#v, want none without ACTIVE service", notes)
	}
}

func TestEndpointAuthNotes_RequiresAuthNoKeys(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Endpoints: []types.Endpoint{{
					ID:   "ept-1",
					Plan: types.EndpointConfig{Name: "api"},
				}},
			},
		},
	}

	notes := f.endpointAuthNotes()
	if len(notes) != 1 {
		t.Fatalf("notes = %#v, want 1", notes)
	}
	if !strings.Contains(notes[0], "api (ept-1)") {
		t.Fatalf("note = %q, want endpoint label", notes[0])
	}
	if !strings.Contains(notes[0], "requires API key authentication but has no keys") {
		t.Fatalf("note = %q", notes[0])
	}
	if !strings.Contains(notes[0], "lvx key add api") {
		t.Fatalf("note = %q, want key add hint", notes[0])
	}
}

func TestEndpointAuthNotes_HasKeyNoWarning(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Endpoints: []types.Endpoint{{
					ID:   "ept-1",
					Plan: types.EndpointConfig{Name: "api"},
				}},
				Keys: []types.Key{{
					ID:   "key-1",
					Plan: types.KeyConfig{EndpointID: "ept-1"},
				}},
			},
		},
	}

	notes := f.endpointAuthNotes()
	if len(notes) != 0 {
		t.Fatalf("notes = %#v, want none when key exists", notes)
	}
}

func TestEndpointAuthNotes_PublicWithKeys(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Endpoints: []types.Endpoint{{
					ID:   "ept-1",
					Plan: types.EndpointConfig{Name: "api", RequireAuth: new(false)},
				}},
				Keys: []types.Key{{
					ID:   "key-1",
					Plan: types.KeyConfig{EndpointID: "ept-1"},
				}},
			},
		},
	}

	notes := f.endpointAuthNotes()
	if len(notes) != 1 {
		t.Fatalf("notes = %#v, want 1", notes)
	}
	if !strings.Contains(notes[0], "is public; linked keys will not be enforced") {
		t.Fatalf("note = %q", notes[0])
	}
}

func TestEndpointAuthNotes_SkipsDeletedKey(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Endpoints: []types.Endpoint{{
					ID:   "ept-1",
					Plan: types.EndpointConfig{Name: "api"},
				}},
				Keys: []types.Key{{
					ID:       "key-1",
					OnDeploy: common.ActionDelete,
					Plan:     types.KeyConfig{EndpointID: "ept-1"},
				}},
			},
		},
	}

	notes := f.endpointAuthNotes()
	if len(notes) != 1 {
		t.Fatalf("notes = %#v, want auth-required warning when only DELETE key", notes)
	}
}
