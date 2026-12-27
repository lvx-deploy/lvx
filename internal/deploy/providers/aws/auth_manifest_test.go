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
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type recordingAuthS3 struct {
	puts []struct {
		Bucket string
		Key    string
		Body   []byte
	}
	deleted []string
}

func (f *recordingAuthS3) GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	return nil, nil
}

func (f *recordingAuthS3) PutObject(_ context.Context, params *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	body, err := io.ReadAll(params.Body)
	if err != nil {
		return nil, err
	}
	f.puts = append(f.puts, struct {
		Bucket string
		Key    string
		Body   []byte
	}{
		Bucket: awssdk.ToString(params.Bucket),
		Key:    awssdk.ToString(params.Key),
		Body:   body,
	})
	return &s3.PutObjectOutput{}, nil
}

func (f *recordingAuthS3) DeleteObject(_ context.Context, params *s3.DeleteObjectInput, _ ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	f.deleted = append(f.deleted, awssdk.ToString(params.Key))
	return &s3.DeleteObjectOutput{}, nil
}

func TestPutServiceAuthManifest(t *testing.T) {
	client := &recordingAuthS3{}
	manifest := common.ServiceAuthManifest{
		ServiceID: "srv-1",
		Revision:  123,
		UpdatedAt: "2026-08-15T05:00:00Z",
		Endpoints: []common.EndpointAuthRule{{
			EndpointID:  "ept-1",
			PathPrefix:  "/v1",
			RequireAuth: true,
			Keys: []common.KeyAuthEntry{{
				KeyID:           "key-1",
				SecretARN:       "arn:secret:1",
				RateLimitPerMin: 60,
			}},
		}},
	}

	if err := PutServiceAuthManifest(context.Background(), client, "lvx-bucket", manifest); err != nil {
		t.Fatalf("PutServiceAuthManifest: %v", err)
	}
	if len(client.puts) != 1 {
		t.Fatalf("puts = %d", len(client.puts))
	}
	put := client.puts[0]
	if put.Bucket != "lvx-bucket" {
		t.Fatalf("bucket = %q", put.Bucket)
	}
	wantKey := defaults.ServiceAuthManifestKey("srv-1")
	if put.Key != wantKey {
		t.Fatalf("key = %q, want %q", put.Key, wantKey)
	}
	var decoded common.ServiceAuthManifest
	if err := json.Unmarshal(put.Body, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.ServiceID != "srv-1" || len(decoded.Endpoints) != 1 {
		t.Fatalf("decoded = %#v", decoded)
	}
	if decoded.Endpoints[0].Keys[0].SecretARN != "arn:secret:1" {
		t.Fatalf("secret_arn missing in JSON")
	}
	if bytes.Contains(put.Body, []byte("lvx_")) {
		t.Fatal("plaintext token must not appear in manifest JSON")
	}
}

func TestDeleteServiceAuthManifest(t *testing.T) {
	client := &recordingAuthS3{}
	if err := DeleteServiceAuthManifest(context.Background(), client, "lvx-bucket", "srv-1"); err != nil {
		t.Fatalf("DeleteServiceAuthManifest: %v", err)
	}
	wantKey := defaults.ServiceAuthManifestKey("srv-1")
	if len(client.deleted) != 1 || client.deleted[0] != wantKey {
		t.Fatalf("deleted = %#v, want [%q]", client.deleted, wantKey)
	}
}
