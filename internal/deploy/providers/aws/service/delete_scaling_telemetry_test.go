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

package service

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"lvx-deploy/internal/types"
)

type fakeTelemetryCleanup struct {
	keys []string
	fail bool
}

func (f *fakeTelemetryCleanup) ListObjectsV2(_ context.Context, in *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	out := &s3.ListObjectsV2Output{}
	for _, key := range f.keys {
		if strings.HasPrefix(key, aws.ToString(in.Prefix)) {
			out.Contents = append(out.Contents, s3types.Object{Key: aws.String(key)})
			break
		}
	}
	return out, nil
}
func (f *fakeTelemetryCleanup) DeleteObject(_ context.Context, in *s3.DeleteObjectInput, _ ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	if f.fail {
		return nil, fmt.Errorf("delete failed")
	}
	for i, key := range f.keys {
		if key == aws.ToString(in.Key) {
			f.keys = append(f.keys[:i], f.keys[i+1:]...)
			break
		}
	}
	return &s3.DeleteObjectOutput{}, nil
}

func TestDeleteScalingTelemetryResumesAndScopesPrefix(t *testing.T) {
	client := &fakeTelemetryCleanup{keys: []string{".lvx-deploy/scaling/srv-1/instances/i-1.json", ".lvx-deploy/scaling/srv-1/last-publication.json", ".lvx-deploy/scaling/srv-2/instances/i-2.json"}, fail: true}
	audit := &fakeClients{}
	d := NewDeployer(stubAuthManifestProvider{bucket: "bucket"}, types.Service{ID: "srv-1"}, func(string) (Clients, error) {
		return Clients{EC2: audit, ELBV2: audit, IAM: audit, AutoScaling: audit, Logs: audit, S3: audit, S3Mutation: client}, nil
	})
	if err := d.deleteScalingTelemetry(context.Background()); err == nil {
		t.Fatal("delete failure must be returned")
	}
	client.fail = false
	if err := d.deleteScalingTelemetry(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(client.keys) != 1 || !strings.Contains(client.keys[0], "srv-2/") {
		t.Fatalf("unexpected remaining objects: %v", client.keys)
	}
	if err := d.deleteScalingTelemetry(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteScalingTelemetryRejectsInvalidServiceID(t *testing.T) {
	d := NewDeployer(stubAuthManifestProvider{bucket: "bucket"}, types.Service{ID: ""}, nil)
	if err := d.deleteScalingTelemetry(context.Background()); err == nil {
		t.Fatal("an empty service ID must not permit a broader prefix deletion")
	}
}
