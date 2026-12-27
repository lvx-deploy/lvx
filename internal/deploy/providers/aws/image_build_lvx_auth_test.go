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
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/version"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

type fakeLvxAuthObj struct {
	meta   map[string]string
	length int64
	body   []byte
}

type fakeLvxAuthS3 struct {
	objects map[string]fakeLvxAuthObj
	puts    []string
}

func (f *fakeLvxAuthS3) HeadObject(_ context.Context, params *s3.HeadObjectInput, _ ...func(*s3.Options)) (*s3.HeadObjectOutput, error) {
	key := awssdk.ToString(params.Key)
	obj, ok := f.objects[key]
	if !ok {
		return nil, &smithyhttp.ResponseError{
			Response: &smithyhttp.Response{Response: &http.Response{StatusCode: http.StatusNotFound}},
		}
	}
	return &s3.HeadObjectOutput{
		Metadata:      obj.meta,
		ContentLength: awssdk.Int64(obj.length),
	}, nil
}

func (f *fakeLvxAuthS3) PutObject(_ context.Context, params *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	key := awssdk.ToString(params.Key)
	if f.objects == nil {
		f.objects = map[string]fakeLvxAuthObj{}
	}
	var body []byte
	if params.Body != nil {
		var err error
		body, err = io.ReadAll(params.Body)
		if err != nil {
			return nil, err
		}
	}
	length := int64(len(body))
	if params.ContentLength != nil {
		length = awssdk.ToInt64(params.ContentLength)
	}
	f.objects[key] = fakeLvxAuthObj{
		meta:   params.Metadata,
		length: length,
		body:   body,
	}
	f.puts = append(f.puts, key)
	return &s3.PutObjectOutput{}, nil
}

func TestLvxAuthObjectMatches(t *testing.T) {
	t.Parallel()

	bucket := "lvx-test"
	key := defaults.LvxAuthBinaryKey("amd64")
	hash := "abc123"
	size := int64(lvxAuthMinObjectBytes + 100)

	t.Run("missing object", func(t *testing.T) {
		client := &fakeLvxAuthS3{}
		ok, err := lvxAuthObjectMatches(context.Background(), client, bucket, key, hash, size)
		if err != nil || ok {
			t.Fatalf("match=%v err=%v, want false nil", ok, err)
		}
	})

	t.Run("too small", func(t *testing.T) {
		client := &fakeLvxAuthS3{objects: map[string]fakeLvxAuthObj{
			key: {meta: map[string]string{lvxAuthSHA256MetadataKey: hash}, length: 10},
		}}
		ok, err := lvxAuthObjectMatches(context.Background(), client, bucket, key, hash, size)
		if err != nil || ok {
			t.Fatalf("match=%v err=%v, want false nil", ok, err)
		}
	})

	t.Run("hash mismatch", func(t *testing.T) {
		client := &fakeLvxAuthS3{objects: map[string]fakeLvxAuthObj{
			key: {meta: map[string]string{lvxAuthSHA256MetadataKey: "other"}, length: size},
		}}
		ok, err := lvxAuthObjectMatches(context.Background(), client, bucket, key, hash, size)
		if err != nil || ok {
			t.Fatalf("match=%v err=%v, want false nil", ok, err)
		}
	})

	t.Run("match", func(t *testing.T) {
		client := &fakeLvxAuthS3{objects: map[string]fakeLvxAuthObj{
			key: {
				meta:   map[string]string{lvxAuthSHA256MetadataKey: hash},
				length: size,
			},
		}}
		ok, err := lvxAuthObjectMatches(context.Background(), client, bucket, key, hash, size)
		if err != nil || !ok {
			t.Fatalf("match=%v err=%v, want true nil", ok, err)
		}
	})
}

func TestLvxAuthObjectMatches_SizeMismatchForcesReupload(t *testing.T) {
	t.Parallel()
	key := defaults.LvxAuthBinaryKey("amd64")
	hash := "abc123"
	client := &fakeLvxAuthS3{objects: map[string]fakeLvxAuthObj{
		key: {meta: map[string]string{lvxAuthSHA256MetadataKey: hash}, length: lvxAuthMinObjectBytes + 50},
	}}
	ok, err := lvxAuthObjectMatches(context.Background(), client, "b", key, hash, lvxAuthMinObjectBytes+999)
	if err != nil || ok {
		t.Fatalf("match=%v err=%v, want false when ContentLength differs", ok, err)
	}
}

func TestUploadLvxAuth(t *testing.T) {
	t.Parallel()
	client := &fakeLvxAuthS3{}
	key := defaults.LvxAuthBinaryKey("amd64")
	data := bytes.Repeat([]byte("x"), lvxAuthMinObjectBytes+1)
	var starts, completions int
	hooks := &deploy.LvxAuthUploadHooks{
		OnArchUploadStart:    func(arch string) { starts++ },
		OnArchUploadComplete: func(arch string) { completions++ },
	}
	check := func(want lvxAuthArchAction, puts int) {
		t.Helper()
		action, err := uploadLvxAuth(t.Context(), client, "b", "amd64", data, hooks)
		if err != nil || action != want {
			t.Fatalf("action=%v err=%v, want %v", action, err, want)
		}
		if len(client.puts) != puts || starts != puts || completions != puts {
			t.Fatalf("puts=%v starts=%d completions=%d, want %d", client.puts, starts, completions, puts)
		}
		obj := client.objects[key]
		sum := sha256.Sum256(data)
		if obj.meta[lvxAuthSHA256MetadataKey] != hex.EncodeToString(sum[:]) || obj.meta[lvxAuthCLIVerMetadataKey] != version.CurrentCLIVer ||
			obj.length != int64(len(data)) || !bytes.Equal(data, obj.body) {
			t.Fatalf("wrong sidecar object: length=%d metadata=%v", obj.length, obj.meta)
		}
	}
	check(lvxAuthArchCreated, 1)
	check(lvxAuthArchSkipped, 1)
	data[0] ^= 1
	check(lvxAuthArchUpdated, 2)
	check(lvxAuthArchSkipped, 2)
	if _, err := uploadLvxAuth(t.Context(), client, "b", "amd64", data[:10], hooks); err == nil || len(client.puts) != 2 {
		t.Fatal("expected truncated binary to be rejected before upload")
	}
}
