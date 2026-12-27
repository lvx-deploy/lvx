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

package lvxauth

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

type fakeS3 struct {
	body string
	err  error
}

func (f *fakeS3) GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &s3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader([]byte(f.body)))}, nil
}

type fakeSecrets struct {
	tokens map[string]string
	err    error
	calls  int
}

func (f *fakeSecrets) GetSecretValue(_ context.Context, in *secretsmanager.GetSecretValueInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	arn := aws.ToString(in.SecretId)
	tok, ok := f.tokens[arn]
	if !ok {
		return nil, fmt.Errorf("secret %q not found", arn)
	}
	return &secretsmanager.GetSecretValueOutput{SecretString: aws.String(tok)}, nil
}

func TestLoadAllowlistCloud(t *testing.T) {
	manifest := `{
  "service_id": "srv-1",
  "revision": 2,
  "endpoints": [
    {
      "endpoint_id": "ept-1",
      "path_prefix": "/v1",
      "hostname": "",
      "require_auth": true,
      "keys": [
        {"key_id": "key-1", "secret_arn": "arn:aws:secretsmanager:us-west-2:1:secret:k1", "rate_limit_per_min": 30},
        {"key_id": "key-empty", "secret_arn": "", "rate_limit_per_min": 10}
      ]
    }
  ]
}`
	al, err := LoadAllowlistCloud(context.Background(), CloudLoadConfig{
		Region: "us-west-2", Bucket: "b", ServiceID: "srv-1",
	}, &fakeS3{body: manifest}, &fakeSecrets{tokens: map[string]string{
		"arn:aws:secretsmanager:us-west-2:1:secret:k1": "lvx_cloudtoken",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(al.Endpoints) != 1 || len(al.Endpoints[0].Keys) != 1 {
		t.Fatalf("endpoints=%+v", al.Endpoints)
	}
	if al.Endpoints[0].Keys[0].Token != "lvx_cloudtoken" || al.Endpoints[0].Keys[0].RateLimitPerMin != 30 {
		t.Fatalf("key=%+v", al.Endpoints[0].Keys[0])
	}
}

func TestLoadAllowlistCloud_RequireAuthNoKeysOK(t *testing.T) {
	manifest := `{
  "service_id": "srv-1",
  "revision": 2,
  "endpoints": [
    {
      "endpoint_id": "ept-1",
      "path_prefix": "/",
      "require_auth": true,
      "keys": []
    }
  ]
}`
	al, err := LoadAllowlistCloud(context.Background(), CloudLoadConfig{
		Bucket: "b", ServiceID: "srv-1",
	}, &fakeS3{body: manifest}, &fakeSecrets{tokens: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(al.Endpoints) != 1 {
		t.Fatalf("endpoints=%d", len(al.Endpoints))
	}
	if !al.Endpoints[0].RequireAuth || len(al.Endpoints[0].Keys) != 0 {
		t.Fatalf("want require_auth with empty keys, got %+v", al.Endpoints[0])
	}
}

func TestLoadAllowlistCloud_SkipsUnresolvableSecrets(t *testing.T) {
	manifest := `{
  "service_id": "srv-1",
  "revision": 1,
  "endpoints": [
    {
      "endpoint_id": "ept-1",
      "path_prefix": "/",
      "require_auth": true,
      "keys": [
        {"key_id": "key-gone", "secret_arn": "arn:missing", "rate_limit_per_min": 10},
        {"key_id": "key-ok", "secret_arn": "arn:ok", "rate_limit_per_min": 5}
      ]
    }
  ]
}`
	al, err := LoadAllowlistCloud(context.Background(), CloudLoadConfig{
		Bucket: "b", ServiceID: "srv-1",
	}, &fakeS3{body: manifest}, &fakeSecrets{tokens: map[string]string{
		"arn:ok": "lvx_stillvalid",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(al.Endpoints) != 1 || len(al.Endpoints[0].Keys) != 1 {
		t.Fatalf("endpoints=%+v", al.Endpoints)
	}
	if al.Endpoints[0].Keys[0].KeyID != "key-ok" {
		t.Fatalf("key=%+v", al.Endpoints[0].Keys[0])
	}
}

func TestLoadAllowlistCloud_MissingManifestUsesEmptyAllowlist(t *testing.T) {
	al, err := LoadAllowlistCloud(context.Background(), CloudLoadConfig{
		Bucket: "b", ServiceID: "srv-1",
	}, &fakeS3{err: &s3types.NoSuchKey{}}, &fakeSecrets{tokens: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if al.ServiceID != "srv-1" {
		t.Fatalf("service_id = %q", al.ServiceID)
	}
	if len(al.Endpoints) != 0 {
		t.Fatalf("endpoints = %#v, want empty", al.Endpoints)
	}
}
