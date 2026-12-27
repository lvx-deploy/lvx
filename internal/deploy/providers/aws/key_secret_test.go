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
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/types/state"
	"strings"
	"testing"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
)

func TestProjectKeySecretName(t *testing.T) {
	got := defaults.ProjectKeySecretName("prj-1", "key-abc")
	want := defaults.ProjectKeySecretName("prj-1", "key-abc")
	if got != want {
		t.Fatalf("ProjectKeySecretName() = %q, want %q", got, want)
	}
}

func TestGenerateAPIKeyToken(t *testing.T) {
	token, err := generateAPIKeyToken()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(token, "lvx_") {
		t.Fatalf("token = %q, want lvx_ prefix", token)
	}
	if len(token) < 20 {
		t.Fatalf("token too short: %q", token)
	}
}

func TestEnsureKeySecret_NoExisting(t *testing.T) {
	sm := &fakeSecretsManager{createARN: "arn:aws:secretsmanager:us-east-1:123456789012:secret:" + defaults.ProjectKeySecretName("prj-1", "key-1")}

	arn, created, err := ensureKeySecret(
		context.Background(),
		sm,
		"prj-1",
		"key-1",
		"ept-1",
		"lvx_testtoken",
		"",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sm.createCalled != 1 {
		t.Errorf("expected CreateSecret called once, got %d", sm.createCalled)
	}
	if !created {
		t.Error("expected created=true for new secret")
	}
	if arn != sm.createARN {
		t.Errorf("expected arn=%q, got %q", sm.createARN, arn)
	}
}

func TestEnsureKeySecret_Existing(t *testing.T) {
	existingARN := "arn:aws:secretsmanager:us-east-1:123456789012:secret:" + defaults.ProjectKeySecretName("prj-2", "key-2")
	sm := &fakeSecretsManager{}

	arn, created, err := ensureKeySecret(
		context.Background(),
		sm,
		"prj-2",
		"key-2",
		"ept-2",
		"lvx_newtoken",
		existingARN,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sm.putCalled != 1 {
		t.Errorf("expected PutSecretValue called once, got %d", sm.putCalled)
	}
	if created {
		t.Error("expected created=false for update-only operation")
	}
	if arn != existingARN {
		t.Errorf("expected arn=%q (unchanged), got %q", existingARN, arn)
	}
}

func TestDeleteKeySecret_Idempotent(t *testing.T) {
	sm := &fakeSecretsManager{}
	if err := deleteKeySecret(context.Background(), sm, ""); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sm.deleteCalled != 0 {
		t.Fatalf("expected no delete for empty arn, got %d", sm.deleteCalled)
	}

	if err := deleteKeySecret(context.Background(), sm, "arn:aws:secretsmanager:us-east-1:123:secret:x"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sm.deleteCalled != 1 {
		t.Fatalf("expected delete called once, got %d", sm.deleteCalled)
	}
}

func TestKeySecretARNFromState(t *testing.T) {
	if got := keySecretARNFromState(state.Key{}); got != "" {
		t.Fatalf("empty state arn = %q", got)
	}
	const arn = "arn:secret"
	if got := keySecretARNFromState(state.Key{AWS: &state.KeyAWS{SecretARN: arn}}); got != arn {
		t.Fatalf("arn = %q, want %q", got, arn)
	}
}

func TestBuildKeySecretTags(t *testing.T) {
	tags := buildKeySecretTags("prj-1", "key-1", "ept-1")
	tagMap := map[string]string{}
	for _, tag := range tags {
		tagMap[awssdk.ToString(tag.Key)] = awssdk.ToString(tag.Value)
	}
	if awstags.TagValue(tagMap, "secret_type") != "api_key" {
		t.Fatalf("secret_type = %q", awstags.TagValue(tagMap, "secret_type"))
	}
	if awstags.TagValue(tagMap, "key_id") != "key-1" {
		t.Fatalf("key_id = %q", awstags.TagValue(tagMap, "key_id"))
	}
	if awstags.TagValue(tagMap, "endpoint_id") != "ept-1" {
		t.Fatalf("endpoint_id = %q", awstags.TagValue(tagMap, "endpoint_id"))
	}
}

// Ensure fakeSecretsManager satisfies secretsManagerAPI at compile time.
var _ secretsManagerAPI = (*fakeSecretsManager)(nil)
