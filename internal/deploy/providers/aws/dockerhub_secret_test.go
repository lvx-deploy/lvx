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

package aws

import (
	"context"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/state"
	"regexp"
	"testing"

	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
)

func TestDockerHubSecretNameUsesLvxProjectPath(t *testing.T) {
	projectID := "prj-abc123"
	got := dockerHubSecretName(projectID)
	want := defaults.DockerHubPullThroughCacheSecretName(projectID)
	if got != want {
		t.Fatalf("unexpected secret name: got %q want %q", got, want)
	}

	if hf := defaults.ProjectCredentialSecretName(projectID, defaults.ProjectSecretHuggingFaceSuffix); hf != "lvx-deploy/prj-abc123/hugging-face" {
		t.Fatalf("unexpected HF secret name: %q", hf)
	}

	pattern := regexp.MustCompile(`^ecr-pullthroughcache/[a-zA-Z0-9/_+=.@-]+$`)
	if !pattern.MatchString(got) {
		t.Fatalf("secret name %q does not satisfy ECR credentialArn name pattern", got)
	}
}

func TestStoredDockerHubSecretARNRequiresECRPrefix(t *testing.T) {
	ecrARN := "arn:aws:secretsmanager:us-west-1:123:secret:" + defaults.DockerHubPullThroughCacheSecretName("prj-x") + "-abc"
	if storedDockerHubSecretARN(state.DockerHubSecret{CredentialsSecretARN: ecrARN}) != ecrARN {
		t.Fatal("expected ECR-format credentials ARN to be used")
	}
}

func TestStoredDockerHubSecretARNIgnoresNonPullThroughSecret(t *testing.T) {
	arn := "arn:aws:secretsmanager:us-west-1:123:secret:" + defaults.ProjectCredentialSecretName("prj-x", defaults.ProjectSecretDockerHubSuffix) + "-def"
	if storedDockerHubSecretARN(state.DockerHubSecret{CredentialsSecretARN: arn}) != "" {
		t.Fatal("expected empty ARN for non pull-through-cache secret name")
	}
}

func TestSecretARNMatchesName(t *testing.T) {
	name := dockerHubSecretName("prj-x")
	arn := "arn:aws:secretsmanager:us-west-1:123:secret:" + name + "-AbCdEf"
	if !secretARNMatchesName(arn, name) {
		t.Fatal("expected ARN to match canonical secret name")
	}
	shortARN := "arn:aws:secretsmanager:us-west-1:123:secret:ecr-pullthroughcache/prj-x/docker-hub-AbCdEf"
	if secretARNMatchesName(shortARN, name) {
		t.Fatal("expected short-form secret ARN not to match canonical name")
	}
}

func TestEnsureDockerHubSecret_RecoversARNWhenCreateAlreadyExists(t *testing.T) {
	projectID := "prj-retry"
	wantARN := "arn:aws:secretsmanager:us-west-2:123456789012:secret:" + dockerHubSecretName(projectID) + "-abcdef"
	sm := &fakeSecretsManager{
		createErr:   &smtypes.ResourceExistsException{},
		describeARN: wantARN,
	}

	arn, _, err := ensureDockerHubSecret(
		context.Background(), sm, projectID, "qualified-user", "new-token", state.DockerHubSecret{},
	)
	if err != nil {
		t.Fatalf("recover existing secret: %v", err)
	}
	if arn != wantARN {
		t.Fatalf("arn = %q, want %q", arn, wantARN)
	}
	if sm.putCalled != 1 || sm.describeCalled != 1 {
		t.Fatalf("put/describe calls = %d/%d, want 1/1", sm.putCalled, sm.describeCalled)
	}
}
