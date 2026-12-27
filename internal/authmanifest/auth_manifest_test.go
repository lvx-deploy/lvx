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

package authmanifest

import (
	"testing"
	"time"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestFingerprint_IgnoresWriteTimeAndCanonicalizesOrdering(t *testing.T) {
	left := common.ServiceAuthManifest{
		ServiceID: "srv-1", Revision: 1, UpdatedAt: "first",
		Endpoints: []common.EndpointAuthRule{
			{EndpointID: "ept-b", Keys: []common.KeyAuthEntry{{KeyID: "key-b"}, {KeyID: "key-a"}}},
			{EndpointID: "ept-a", Keys: []common.KeyAuthEntry{}},
		},
	}
	right := common.ServiceAuthManifest{
		ServiceID: "srv-1", Revision: 99, UpdatedAt: "second",
		Endpoints: []common.EndpointAuthRule{
			{EndpointID: "ept-a", Keys: []common.KeyAuthEntry{}},
			{EndpointID: "ept-b", Keys: []common.KeyAuthEntry{{KeyID: "key-a"}, {KeyID: "key-b"}}},
		},
	}
	if Fingerprint(left) != Fingerprint(right) {
		t.Fatalf("equivalent manifests produced different fingerprints")
	}
}

func TestFingerprint_ChangesWithSecretRevision(t *testing.T) {
	project := types.Project{
		Services:  []types.Service{{ID: "srv-1"}},
		Endpoints: []types.Endpoint{{ID: "ept-1", Plan: types.EndpointConfig{ServiceID: "srv-1"}}},
		Keys: []types.Key{{
			ID:   "key-1",
			Plan: types.KeyConfig{EndpointID: "ept-1"},
			State: state.Key{Status: state.KeyStatusActive, AWS: &state.KeyAWS{
				SecretARN: "arn:secret:key-1", SecretRevision: 1,
			}},
		}},
	}
	first := Build(project, time.Unix(1, 0))["srv-1"]
	project.Keys[0].State.AWS.SecretRevision++
	second := Build(project, time.Unix(2, 0))["srv-1"]
	if Fingerprint(first) == Fingerprint(second) {
		t.Fatal("secret rotation must make the desired manifest pending")
	}
}

func TestBuildCutoverKeepsCurrentPolicyAndAppliesRevocations(t *testing.T) {
	project := types.Project{
		Services:  []types.Service{{ID: "old"}, {ID: "new"}},
		Endpoints: []types.Endpoint{{ID: "endpoint", Plan: types.EndpointConfig{ServiceID: "new"}}},
		Keys: []types.Key{{ID: "key", Plan: types.KeyConfig{EndpointID: "endpoint"},
			State: state.Key{Status: state.KeyStatusActive, AWS: &state.KeyAWS{SecretARN: "secret"}}}},
	}
	previous := map[string][]string{"endpoint": {"old", "old", "new"}}
	manifests := BuildCutover(project, time.Unix(1, 0), previous)
	for _, id := range []string{"old", "new"} {
		if len(manifests[id].Endpoints) != 1 || len(manifests[id].Endpoints[0].Keys) != 1 {
			t.Fatalf("service %s policy: %+v", id, manifests[id])
		}
	}
	project.Keys[0].OnDeploy = common.ActionDelete
	manifests = BuildCutover(project, time.Unix(2, 0), previous)
	for _, id := range []string{"old", "new"} {
		if len(manifests[id].Endpoints[0].Keys) != 0 {
			t.Fatalf("revoked key remains on %s", id)
		}
	}
	project.Endpoints[0].OnDeploy = common.ActionDelete
	manifests = BuildCutover(project, time.Unix(3, 0), previous)
	for _, id := range []string{"old", "new"} {
		if len(manifests[id].Endpoints) != 0 {
			t.Fatalf("deleted endpoint remains on %s", id)
		}
	}
}
