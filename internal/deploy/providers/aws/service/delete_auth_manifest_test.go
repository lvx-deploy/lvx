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
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type fakeAuthManifestS3 struct {
	deleted []string
}

func (f *fakeAuthManifestS3) DeleteObject(_ context.Context, params *s3.DeleteObjectInput, _ ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	f.deleted = append(f.deleted, awssdk.ToString(params.Key))
	return &s3.DeleteObjectOutput{}, nil
}

func (f *fakeAuthManifestS3) HeadObject(context.Context, *s3.HeadObjectInput, ...func(*s3.Options)) (*s3.HeadObjectOutput, error) {
	return nil, nil
}

type stubAuthManifestProvider struct {
	bucket string
}

func (stubAuthManifestProvider) EC2() any                { return nil }
func (stubAuthManifestProvider) ELBV2() any              { return nil }
func (stubAuthManifestProvider) IAM() any                { return nil }
func (stubAuthManifestProvider) AutoScaling() any        { return nil }
func (stubAuthManifestProvider) Config() any             { return nil }
func (stubAuthManifestProvider) ProjectID() string       { return "prj-1" }
func (p stubAuthManifestProvider) StagingBucket() string { return p.bucket }

func TestDeleteServiceAuthManifest(t *testing.T) {
	client := &fakeAuthManifestS3{}
	d := NewDeployer(stubAuthManifestProvider{bucket: "lvx-bucket"}, types.Service{ID: "srv-1"}, nil)
	d.state.AuthManifestPresent = true

	audit := &fakeClients{}
	d.clientFactory = func(string) (Clients, error) {
		return Clients{EC2: audit, ELBV2: audit, IAM: audit, AutoScaling: audit, Logs: audit, S3: client, S3Mutation: client}, nil
	}

	if err := d.deleteServiceAuthManifest(context.Background()); err != nil {
		t.Fatalf("deleteServiceAuthManifest: %v", err)
	}
	wantKey := defaults.ServiceAuthManifestKey("srv-1")
	if len(client.deleted) != 1 || client.deleted[0] != wantKey {
		t.Fatalf("deleted = %#v, want [%q]", client.deleted, wantKey)
	}
	if d.state.AuthManifestPresent {
		t.Fatal("expected AuthManifestPresent cleared")
	}
}

func TestDeleteServiceAuthManifest_NoBucket(t *testing.T) {
	d := NewDeployer(stubAuthManifestProvider{}, types.Service{ID: "srv-1"}, nil)
	if err := d.deleteServiceAuthManifest(context.Background()); err != nil {
		t.Fatalf("deleteServiceAuthManifest: %v", err)
	}
}
