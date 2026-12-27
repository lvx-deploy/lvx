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
	"context"
	"errors"
	"io"
	"lvx-deploy/internal/deploy/render"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// recordingAuthSyncProvider is a minimal CloudProvider that records auth manifest syncs.
type recordingAuthSyncProvider struct {
	stubCloudProvider
	reloadErr   error
	reloadCalls int
	calls       []struct {
		Bucket    string
		Manifests map[string]common.ServiceAuthManifest
	}
}

func (p *recordingAuthSyncProvider) ReloadServiceAuthSidecars(_ context.Context, _ []string) error {
	p.reloadCalls++
	return p.reloadErr
}

func (p *recordingAuthSyncProvider) SyncServiceAuthManifests(_ context.Context, bucket string, manifests map[string]common.ServiceAuthManifest) error {
	copied := make(map[string]common.ServiceAuthManifest, len(manifests))
	for k, v := range manifests {
		copied[k] = v
	}
	p.calls = append(p.calls, struct {
		Bucket    string
		Manifests map[string]common.ServiceAuthManifest
	}{Bucket: bucket, Manifests: copied})
	return nil
}

// stubCloudProvider satisfies CloudProvider with no-op methods for unit tests.
type stubCloudProvider struct{}

func (stubCloudProvider) Name() string { return "aws" }
func (stubCloudProvider) Initialize(context.Context) error {
	return nil
}
func (stubCloudProvider) NetworkDeployer(types.Network) NetworkDeployer { return nil }
func (stubCloudProvider) ServiceDeployer(types.Service) ServiceDeployer { return nil }
func (stubCloudProvider) EndpointDeployer(types.Endpoint, types.Service) EndpointDeployer {
	return nil
}
func (stubCloudProvider) Validate(context.Context) error { return nil }
func (stubCloudProvider) EnsureProjectStagingBucket(context.Context) (string, string, error) {
	return "", "", nil
}
func (stubCloudProvider) EnsureDockerHubSecret(context.Context) (string, error) { return "", nil }
func (stubCloudProvider) EnsureRuntimePullThroughCacheRule(context.Context, string, bool) error {
	return nil
}
func (stubCloudProvider) DeleteDockerHubSecret(context.Context) error { return nil }
func (stubCloudProvider) EnsureHuggingFaceSecret(context.Context) (string, error) {
	return "", nil
}
func (stubCloudProvider) DeleteHuggingFaceSecret(context.Context) error { return nil }
func (stubCloudProvider) DeployKey(context.Context, types.Key, KeyDeployStepObserver) (*KeyDeployment, error) {
	return nil, nil
}
func (stubCloudProvider) DeleteKey(context.Context, types.Key, KeyDeployStepObserver) error {
	return nil
}
func (stubCloudProvider) RotateKey(context.Context, types.Key, KeyDeployStepObserver) (*KeyDeployment, error) {
	return nil, nil
}
func (stubCloudProvider) SyncServiceAuthManifests(context.Context, string, map[string]common.ServiceAuthManifest) error {
	return nil
}
func (stubCloudProvider) EnsureModelStagingQueue(context.Context, string, string, []plan.Model, []state.Model, *state.WorkerInfra, *StagingQueueOptions) (*common.StagingQueue, *state.WorkerInfra, error) {
	return nil, nil, nil
}
func (stubCloudProvider) EnsureImageBuilds(context.Context, string, string, string, []plan.Image, []state.Image, []state.Model, *state.WorkerInfra, *ImageBuildOptions) ([]state.Image, *state.WorkerInfra, error) {
	return nil, nil, nil
}
func (stubCloudProvider) ReconcileProjectStaging(context.Context, *state.Project) error {
	return nil
}
func (stubCloudProvider) DrainStagingWorkers(context.Context, *state.Project) error { return nil }
func (stubCloudProvider) CancelStaging(context.Context, *state.Project, StagingCancelSelection) (*StagingCancelResult, error) {
	return &StagingCancelResult{}, nil
}
func (stubCloudProvider) DeleteModelArtifacts(context.Context, string, string) error {
	return nil
}
func (stubCloudProvider) DeleteModel(context.Context, state.Model, string, ModelDeleteStepObserver) error {
	return nil
}
func (stubCloudProvider) DeleteImage(context.Context, state.Image, string, string, ImageDeleteStepObserver) error {
	return nil
}
func (stubCloudProvider) PurgeImageBuildArtifacts(context.Context, string, string) error {
	return nil
}
func (stubCloudProvider) DeleteProjectShell(context.Context, *state.Project, ProjectShellDeleteStepObserver) error {
	return nil
}

func TestSyncAuthManifests_InvokesProvider(t *testing.T) {
	t.Chdir(t.TempDir())
	provider := &recordingAuthSyncProvider{}
	o := &Orchestrator{
		Project: &types.Project{
			Services: []types.Service{{
				ID: "srv-1",
			}},
			Endpoints: []types.Endpoint{{
				ID: "ept-1",
				Plan: types.EndpointConfig{
					Name:      "api",
					ServiceID: "srv-1",
				},
			}},
			Keys: []types.Key{{
				ID: "key-1",
				Plan: types.KeyConfig{
					EndpointID:      "ept-1",
					RateLimitPerMin: 60,
				},
				State: state.Key{
					Status: state.KeyStatusActive,
					AWS:    &state.KeyAWS{SecretARN: "arn:secret:key-1"},
				},
			}},
		},
		StateProject: testObserved(&types.Project{
			StateProvider: state.ProjectProvider{
				AWS: &state.ProviderAWS{
					Storage: state.Storage{BucketName: "lvx-test-bucket"},
				},
			},
		}),
		Providers: map[common.Provider]CloudProvider{
			common.ProviderAWS: provider,
		},
		renderer: render.NewRendererWithWriter(io.Discard),
	}
	attachTestWorkspace(o, nil)

	if err := o.syncAuthManifests(context.Background()); err != nil {
		t.Fatalf("syncAuthManifests: %v", err)
	}
	if len(provider.calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(provider.calls))
	}
	if provider.calls[0].Bucket != "lvx-test-bucket" {
		t.Fatalf("bucket = %q", provider.calls[0].Bucket)
	}
	m, ok := provider.calls[0].Manifests["srv-1"]
	if !ok {
		t.Fatal("expected srv-1 manifest")
	}
	if len(m.Endpoints) != 1 || len(m.Endpoints[0].Keys) != 1 {
		t.Fatalf("manifest = %#v", m)
	}
	if m.Endpoints[0].Keys[0].SecretARN != "arn:secret:key-1" {
		t.Fatalf("secret_arn = %q", m.Endpoints[0].Keys[0].SecretARN)
	}
}

func TestSyncAuthManifests_EndpointRetargetIncludesBothServices(t *testing.T) {
	t.Chdir(t.TempDir())
	provider := &recordingAuthSyncProvider{}
	o := &Orchestrator{
		Project: &types.Project{
			Services: []types.Service{
				{ID: "srv-old"},
				{ID: "srv-new"},
			},
			Endpoints: []types.Endpoint{{
				ID: "ept-1",
				Plan: types.EndpointConfig{
					ServiceID:  "srv-new",
					PathPrefix: "/",
				},
			}},
			Keys: []types.Key{{
				ID: "key-1",
				Plan: types.KeyConfig{
					EndpointID:      "ept-1",
					RateLimitPerMin: 60,
				},
				State: state.Key{
					Status: state.KeyStatusActive,
					AWS:    &state.KeyAWS{SecretARN: "arn:secret:key-1"},
				},
			}},
		},
		StateProject: testObserved(&types.Project{
			StateProvider: state.ProjectProvider{
				AWS: &state.ProviderAWS{
					Storage: state.Storage{BucketName: "lvx-test-bucket"},
				},
			},
		}),
		Providers: map[common.Provider]CloudProvider{
			common.ProviderAWS: provider,
		},
		renderer: render.NewRendererWithWriter(io.Discard),
	}
	attachTestWorkspace(o, nil)

	if err := o.syncAuthManifests(context.Background()); err != nil {
		t.Fatalf("syncAuthManifests: %v", err)
	}
	if len(provider.calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(provider.calls))
	}
	manifests := provider.calls[0].Manifests
	if len(manifests["srv-old"].Endpoints) != 0 {
		t.Fatalf("srv-old manifest = %#v, want no endpoints", manifests["srv-old"].Endpoints)
	}
	if len(manifests["srv-new"].Endpoints) != 1 {
		t.Fatalf("srv-new manifest = %#v", manifests["srv-new"].Endpoints)
	}
}

func TestSyncAuthManifests_ServiceWithoutEndpoint(t *testing.T) {
	t.Chdir(t.TempDir())
	provider := &recordingAuthSyncProvider{}
	o := &Orchestrator{
		Project: &types.Project{
			Services: []types.Service{{
				ID: "srv-1",
			}},
		},
		StateProject: testObserved(&types.Project{
			StateProvider: state.ProjectProvider{
				AWS: &state.ProviderAWS{
					Storage: state.Storage{BucketName: "lvx-test-bucket"},
				},
			},
		}),
		Providers: map[common.Provider]CloudProvider{
			common.ProviderAWS: provider,
		},
		renderer: render.NewRendererWithWriter(io.Discard),
	}
	attachTestWorkspace(o, nil)

	if err := o.syncAuthManifests(context.Background()); err != nil {
		t.Fatalf("syncAuthManifests: %v", err)
	}
	if len(provider.calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(provider.calls))
	}
	m, ok := provider.calls[0].Manifests["srv-1"]
	if !ok {
		t.Fatal("expected srv-1 manifest")
	}
	if len(m.Endpoints) != 0 {
		t.Fatalf("endpoints = %#v, want empty", m.Endpoints)
	}
}

func TestSyncAuthManifests_NoBucketNoOp(t *testing.T) {
	t.Chdir(t.TempDir())
	provider := &recordingAuthSyncProvider{}
	o := &Orchestrator{
		Project: &types.Project{
			Endpoints: []types.Endpoint{{
				ID:   "ept-1",
				Plan: types.EndpointConfig{ServiceID: "srv-1"},
			}},
		},
		StateProject: testObserved(&types.Project{
			StateProvider: state.ProjectProvider{
				AWS: &state.ProviderAWS{},
			},
		}),
		Providers: map[common.Provider]CloudProvider{
			common.ProviderAWS: provider,
		},
		renderer: render.NewRendererWithWriter(io.Discard),
	}
	attachTestWorkspace(o, nil)
	if err := o.syncAuthManifests(context.Background()); err != nil {
		t.Fatalf("syncAuthManifests: %v", err)
	}
	if len(provider.calls) != 0 {
		t.Fatalf("expected no sync without bucket, got %d", len(provider.calls))
	}
}

func TestSyncAuthManifests_ReloadFailureIsNonfatalAndReconciled(t *testing.T) {
	t.Chdir(t.TempDir())
	provider := &recordingAuthSyncProvider{reloadErr: errors.New("SSM unavailable")}
	o := &Orchestrator{
		Project: &types.Project{
			ID:       "prj-1",
			Services: []types.Service{{ID: "srv-1"}},
		},
		StateProject: testObserved(&types.Project{
			ID: "prj-1",
			StateProvider: state.ProjectProvider{AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: "lvx-test-bucket"},
			}},
		}),
		Providers: map[common.Provider]CloudProvider{common.ProviderAWS: provider},
		renderer:  render.NewRendererWithWriter(io.Discard),
	}
	attachTestWorkspace(o, nil)

	if err := o.syncAuthManifests(context.Background()); err != nil {
		t.Fatalf("reload signal must remain nonfatal: %v", err)
	}
	if provider.reloadCalls != 1 {
		t.Fatalf("reload calls = %d, want 1", provider.reloadCalls)
	}
	if len(o.StateProject.Services) != 1 || o.StateProject.Services[0].AWS.ReconciledAuthManifest == nil {
		t.Fatalf("manifest reconciliation was not retained: %+v", o.StateProject.Services)
	}
}

func TestSyncAuthManifests_RevisionAdvancesMonotonically(t *testing.T) {
	t.Chdir(t.TempDir())
	const priorRevision int64 = 9_999_999_999_999
	provider := &recordingAuthSyncProvider{}
	o := &Orchestrator{
		Project: &types.Project{ID: "prj-1", Services: []types.Service{{
			ID: "srv-1",
			State: types.ServiceState{ReconciledAuthManifest: &state.ServiceReconciledAuthManifest{
				Fingerprint: "sha256:old", Revision: priorRevision,
			}},
		}}},
		StateProject: testObserved(&types.Project{
			ID: "prj-1",
			StateProvider: state.ProjectProvider{AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: "lvx-test-bucket"},
			}},
			Services: []types.Service{{
				ID: "srv-1",
				State: types.ServiceState{ReconciledAuthManifest: &state.ServiceReconciledAuthManifest{
					Fingerprint: "sha256:old", Revision: priorRevision,
				}},
			}},
		}),
		Providers: map[common.Provider]CloudProvider{common.ProviderAWS: provider},
		renderer:  render.NewRendererWithWriter(io.Discard),
	}
	attachTestWorkspace(o, nil)

	if err := o.syncAuthManifests(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := provider.calls[0].Manifests["srv-1"].Revision
	if got != priorRevision+1 {
		t.Fatalf("revision = %d, want %d", got, priorRevision+1)
	}
}
