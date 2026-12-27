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

package model

import (
	"context"
	"lvx-deploy/internal/deploy/deployment"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type fakeModelProvider struct {
	regions []string
	deleted []string
	objects map[string][]byte
	cfg     aws.Config
}

func (f *fakeModelProvider) Config() any    { return f.cfg }
func (f *fakeModelProvider) Region() string { return "us-west-2" }

func (f *fakeModelProvider) DeleteModelArtifacts(_ context.Context, _, modelID string) error {
	f.deleted = append(f.deleted, modelID)
	prefix := defaults.ModelPrefix(modelID)
	for key := range f.objects {
		if strings.HasPrefix(key, prefix) {
			delete(f.objects, key)
		}
	}
	return nil
}

func (f *fakeModelProvider) ModelS3(region string) (S3ListAPI, error) {
	f.regions = append(f.regions, region)
	return f, nil
}
func (f *fakeModelProvider) ListObjectsV2(_ context.Context, in *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	out := &s3.ListObjectsV2Output{}
	for key := range f.objects {
		if strings.HasPrefix(key, aws.ToString(in.Prefix)) {
			out.Contents = append(out.Contents, s3types.Object{Key: aws.String(key)})
			break
		}
	}
	return out, nil
}

type emptyPrefixProvider struct {
	fakeModelProvider
	deleteCalls int
}

func (e *emptyPrefixProvider) DeleteModelArtifacts(context.Context, string, string) error {
	e.deleteCalls++
	return nil
}

func TestDeleteDeployerDeletesS3(t *testing.T) {
	modelID := "mdl-1"
	p := &fakeModelProvider{
		objects: map[string][]byte{
			defaults.ModelPrefix(modelID) + "weights.bin": []byte("x"),
			defaults.ModelManifestKey(modelID):            []byte("{}"),
		},
		cfg: aws.Config{Region: "us-west-2"},
	}
	d := NewDeleteDeployer(p, state.Model{Component: state.ComponentIDName(modelID, "m")}, "bucket")
	var events []deployment.StepEvent
	d.SetDeleteStepObserver(func(event deployment.StepEvent) error {
		events = append(events, event)
		return nil
	})

	if err := d.Delete(context.Background()); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	for _, event := range events {
		if event.Component != "model" || event.ComponentID != modelID || event.Operation != "DELETE" {
			t.Fatalf("incorrect event context: %+v", event)
		}
	}
	if len(p.regions) != 1 || p.regions[0] != "us-west-2" {
		t.Fatalf("regions=%v", p.regions)
	}
	if len(p.deleted) != 1 || p.deleted[0] != modelID {
		t.Fatalf("expected one delete call, got %v", p.deleted)
	}
	sawS3Success := false
	for _, e := range events {
		if e.StepKey == types.StepAWSModelS3Delete && e.Status == state.StatusSuccess {
			sawS3Success = true
		}
	}
	if !sawS3Success {
		t.Fatalf("expected s3.delete success, events=%+v", events)
	}
}

func TestDeleteDeployerSkipsWhenBucketEmpty(t *testing.T) {
	p := &emptyPrefixProvider{}
	d := NewDeleteDeployer(p, state.Model{Component: state.ComponentIDName("mdl-1", "m")}, "")
	var statuses []state.Status
	d.SetDeleteStepObserver(func(event deployment.StepEvent) error {
		if event.StepKey == types.StepAWSModelS3Delete {
			statuses = append(statuses, event.Status)
		}
		return nil
	})
	if err := d.Delete(context.Background()); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if p.deleteCalls != 0 {
		t.Fatalf("expected no delete calls when bucket empty, got %d", p.deleteCalls)
	}
	if len(statuses) != 1 || statuses[0] != state.StatusSkipped {
		t.Fatalf("expected skipped s3.delete, got %v", statuses)
	}
}

func TestDeleteDeployerSkipsWhenPrefixEmpty(t *testing.T) {
	p := &emptyPrefixProvider{}
	d := NewDeleteDeployer(p, state.Model{Component: state.ComponentIDName("mdl-1", "m")}, "bucket")
	var status state.Status
	d.SetDeleteStepObserver(func(event deployment.StepEvent) error {
		if event.StepKey == types.StepAWSModelS3Delete {
			status = event.Status
		}
		return nil
	})
	if err := d.Delete(context.Background()); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if status != state.StatusSkipped {
		t.Fatalf("status = %s, want SKIPPED", status)
	}
	if p.deleteCalls != 0 {
		t.Fatalf("expected no delete calls, got %d", p.deleteCalls)
	}
}
