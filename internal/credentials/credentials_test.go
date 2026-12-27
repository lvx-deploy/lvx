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

package credentials

import (
	"testing"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestDeleteDockerHub(t *testing.T) {
	planProj := plan.Project{
		Credentials: plan.Credentials{
			DockerHub: plan.DockerHubCredentials{
				Username: "user",
				OnDeploy: common.ActionCreate,
			},
		},
	}

	t.Run("plans delete when secret deployed", func(t *testing.T) {
		stateProj := state.Project{
			Provider: state.ProjectProvider{
				AWS: &state.ProviderAWS{
					Secrets: state.ProviderSecrets{
						DockerHub: state.DockerHubSecret{CredentialsSecretARN: "arn:secret"},
					},
				},
			},
		}
		updated, result := DeleteDockerHub(planProj, stateProj)
		if result.Outcome != DeleteOutcomePlannedDelete {
			t.Fatalf("result = %+v, want planned delete", result)
		}
		if updated.Credentials.DockerHub.OnDeploy != common.ActionDelete {
			t.Fatalf("on_deploy = %q, want DELETE", updated.Credentials.DockerHub.OnDeploy)
		}
	})

	t.Run("removes from plan when not deployed", func(t *testing.T) {
		updated, result := DeleteDockerHub(planProj, state.Project{})
		if result.Outcome != DeleteOutcomeRemovedFromPlan {
			t.Fatalf("result = %+v, want removed from plan", result)
		}
		if updated.Credentials.DockerHub.Configured() {
			t.Fatal("expected docker hub credentials cleared from plan")
		}
	})
}

func TestRestoreDockerHub(t *testing.T) {
	planProj := plan.Project{
		Credentials: plan.Credentials{
			DockerHub: plan.DockerHubCredentials{
				Username: "user",
				OnDeploy: common.ActionDelete,
			},
		},
	}
	updated, ok := RestoreDockerHub(planProj)
	if !ok {
		t.Fatal("expected restore to succeed")
	}
	if updated.Credentials.DockerHub.OnDeploy != "" {
		t.Fatalf("on_deploy = %q, want empty", updated.Credentials.DockerHub.OnDeploy)
	}
}

func TestRefreshDockerHub(t *testing.T) {
	withSecret := state.Project{
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Secrets: state.ProviderSecrets{
					DockerHub: state.DockerHubSecret{CredentialsSecretARN: "arn:docker"},
				},
			},
		},
	}

	t.Run("plans update when secret is deployed", func(t *testing.T) {
		planProj := plan.Project{
			Credentials: plan.Credentials{
				DockerHub: plan.DockerHubCredentials{Username: "user"},
			},
		}
		updated, result := RefreshDockerHub(planProj, withSecret)
		if result.Outcome != RefreshOutcomePlanned {
			t.Fatalf("result = %+v, want planned", result)
		}
		if updated.Credentials.DockerHub.Username != "user" {
			t.Fatalf("username = %q, want user", updated.Credentials.DockerHub.Username)
		}
		if updated.Credentials.DockerHub.OnDeploy != common.ActionUpdate {
			t.Fatalf("on_deploy = %q, want UPDATE", updated.Credentials.DockerHub.OnDeploy)
		}
	})

	t.Run("leaves pending create unchanged", func(t *testing.T) {
		planProj := plan.Project{
			Credentials: plan.Credentials{
				DockerHub: plan.DockerHubCredentials{
					Username: "user",
					OnDeploy: common.ActionCreate,
				},
			},
		}
		updated, result := RefreshDockerHub(planProj, state.Project{})
		if result.Outcome != RefreshOutcomePendingCreate {
			t.Fatalf("result = %+v, want pending create", result)
		}
		if updated.Credentials.DockerHub.OnDeploy != common.ActionCreate {
			t.Fatalf("on_deploy = %q, want CREATE", updated.Credentials.DockerHub.OnDeploy)
		}
	})

	t.Run("reports already planned", func(t *testing.T) {
		planProj := plan.Project{
			Credentials: plan.Credentials{
				DockerHub: plan.DockerHubCredentials{
					Username: "user",
					OnDeploy: common.ActionUpdate,
				},
			},
		}
		_, result := RefreshDockerHub(planProj, withSecret)
		if result.Outcome != RefreshOutcomeAlreadyPlanned {
			t.Fatalf("result = %+v, want already planned", result)
		}
	})

	t.Run("blocks planned delete", func(t *testing.T) {
		planProj := plan.Project{
			Credentials: plan.Credentials{
				DockerHub: plan.DockerHubCredentials{
					Username: "user",
					OnDeploy: common.ActionDelete,
				},
			},
		}
		_, result := RefreshDockerHub(planProj, withSecret)
		if result.Outcome != RefreshOutcomePlannedDelete {
			t.Fatalf("result = %+v, want planned delete", result)
		}
	})

	t.Run("not configured", func(t *testing.T) {
		_, result := RefreshDockerHub(plan.Project{}, state.Project{})
		if result.Outcome != RefreshOutcomeNotConfigured {
			t.Fatalf("result = %+v, want not configured", result)
		}
	})
}

func TestRefreshHuggingFace(t *testing.T) {
	withSecret := state.Project{
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Secrets: state.ProviderSecrets{
					HuggingFace: state.HuggingFaceSecret{CredentialsSecretARN: "arn:hf"},
				},
			},
		},
	}

	t.Run("plans update after deploy cleared on_deploy", func(t *testing.T) {
		updated, result := RefreshHuggingFace(plan.Project{}, withSecret)
		if result.Outcome != RefreshOutcomePlanned {
			t.Fatalf("result = %+v, want planned", result)
		}
		if updated.Credentials.HuggingFace.OnDeploy != common.ActionUpdate {
			t.Fatalf("on_deploy = %q, want UPDATE", updated.Credentials.HuggingFace.OnDeploy)
		}
		if !updated.Credentials.HuggingFace.Enabled {
			t.Fatal("refresh must retain durable enabled intent")
		}
	})

	t.Run("leaves pending create unchanged", func(t *testing.T) {
		planProj := plan.Project{
			Credentials: plan.Credentials{
				HuggingFace: plan.HuggingFaceCredentials{Enabled: true, OnDeploy: common.ActionCreate},
			},
		}
		_, result := RefreshHuggingFace(planProj, state.Project{})
		if result.Outcome != RefreshOutcomePendingCreate {
			t.Fatalf("result = %+v, want pending create", result)
		}
	})

	t.Run("not configured", func(t *testing.T) {
		_, result := RefreshHuggingFace(plan.Project{}, state.Project{})
		if result.Outcome != RefreshOutcomeNotConfigured {
			t.Fatalf("result = %+v, want not configured", result)
		}
	})
}

func TestAddHuggingFaceRetainsDurableEnabledIntent(t *testing.T) {
	updated, result := AddHuggingFace(plan.Project{})
	if result.Outcome != AddOutcomeCreated {
		t.Fatalf("result = %+v, want created", result)
	}
	if !updated.Credentials.HuggingFace.Enabled || updated.Credentials.HuggingFace.OnDeploy != common.ActionCreate {
		t.Fatalf("hugging_face = %+v, want enabled CREATE", updated.Credentials.HuggingFace)
	}
}

func TestDeleteHuggingFace(t *testing.T) {
	planProj := plan.Project{
		Credentials: plan.Credentials{
			HuggingFace: plan.HuggingFaceCredentials{Enabled: true, OnDeploy: common.ActionCreate},
		},
	}

	stateProj := state.Project{
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Secrets: state.ProviderSecrets{
					HuggingFace: state.HuggingFaceSecret{CredentialsSecretARN: "arn:hf"},
				},
			},
		},
	}
	updated, result := DeleteHuggingFace(planProj, stateProj)
	if result.Outcome != DeleteOutcomePlannedDelete {
		t.Fatalf("result = %+v, want planned delete", result)
	}
	if updated.Credentials.HuggingFace.OnDeploy != common.ActionDelete {
		t.Fatalf("on_deploy = %q, want DELETE", updated.Credentials.HuggingFace.OnDeploy)
	}
}

func TestDeleteHuggingFacePlansStateOnlyCredentialDeletion(t *testing.T) {
	stateProj := state.Project{
		Provider: state.ProjectProvider{AWS: &state.ProviderAWS{Secrets: state.ProviderSecrets{
			HuggingFace: state.HuggingFaceSecret{CredentialsSecretARN: "arn:hf"},
		}}},
	}
	updated, result := DeleteHuggingFace(plan.Project{}, stateProj)
	if result.Outcome != DeleteOutcomePlannedDelete {
		t.Fatalf("result = %+v, want planned delete", result)
	}
	if !updated.Credentials.HuggingFace.Enabled || updated.Credentials.HuggingFace.OnDeploy != common.ActionDelete {
		t.Fatalf("hugging_face = %+v, want enabled DELETE", updated.Credentials.HuggingFace)
	}
}
