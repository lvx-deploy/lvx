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
	"strings"
	"testing"

	"lvx-deploy/internal/orphan"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type fakePrefixS3Scanner struct {
	commonPrefixes []string
	objectKeys     []string
}

func (f *fakePrefixS3Scanner) GetBucketTagging(context.Context, *s3.GetBucketTaggingInput, ...func(*s3.Options)) (*s3.GetBucketTaggingOutput, error) {
	return &s3.GetBucketTaggingOutput{}, nil
}

func (f *fakePrefixS3Scanner) ListObjectsV2(_ context.Context, params *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	out := &s3.ListObjectsV2Output{}
	wantPrefix := aws.ToString(params.Prefix)
	if aws.ToString(params.Delimiter) == "/" {
		for _, p := range f.commonPrefixes {
			if strings.HasPrefix(p, wantPrefix) {
				out.CommonPrefixes = append(out.CommonPrefixes, s3types.CommonPrefix{Prefix: aws.String(p)})
			}
		}
		return out, nil
	}
	for _, key := range f.objectKeys {
		if strings.HasPrefix(key, wantPrefix) {
			k := key
			out.Contents = append(out.Contents, s3types.Object{Key: &k})
			if params.MaxKeys != nil && int32(len(out.Contents)) >= *params.MaxKeys {
				break
			}
		}
	}
	return out, nil
}

func TestScanModelPrefixes_OrphanAndClaimed(t *testing.T) {
	s3Client := &fakePrefixS3Scanner{
		commonPrefixes: []string{"models/mdl-orphan/", "models/mdl-keep/"},
	}
	scanner, err := NewScannerWithAll(
		"prj-test", "us-west-2",
		true, NetworkResources{}, ProjectResources{StorageBucket: "lvx-bucket"},
		ClaimSets{ModelIDs: []string{"mdl-keep"}},
		&fakeImageEC2Scanner{}, nil, s3Client, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	records, scanned, err := scanner.scanModelPrefixes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if scanned != 2 {
		t.Fatalf("scanned=%d want 2", scanned)
	}
	if len(records) != 1 {
		t.Fatalf("records=%d want 1: %+v", len(records), records)
	}
	got := records[0]
	if got.ComponentID != "mdl-orphan" {
		t.Fatalf("ComponentID=%q", got.ComponentID)
	}
	if got.ResourceType != ResourceTypeModelS3Deliverable {
		t.Fatalf("ResourceType=%q", got.ResourceType)
	}
	if got.ResourceID != "s3://lvx-bucket/models/mdl-orphan/" {
		t.Fatalf("ResourceID=%q", got.ResourceID)
	}
	if got.Reason != orphan.ReasonModelNotInState {
		t.Fatalf("Reason=%q", got.Reason)
	}
}

func TestScanModelPrefixes_NoBucketSkips(t *testing.T) {
	scanner, err := NewScannerWithAll(
		"prj-test", "us-west-2",
		true, NetworkResources{}, ProjectResources{},
		ClaimSets{},
		&fakeImageEC2Scanner{}, nil, &fakePrefixS3Scanner{commonPrefixes: []string{"models/mdl-x/"}}, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	records, scanned, err := scanner.scanModelPrefixes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if scanned != 0 || len(records) != 0 {
		t.Fatalf("expected skip without bucket, scanned=%d records=%+v", scanned, records)
	}
}

func TestChildIDFromPrefix(t *testing.T) {
	if got := childIDFromPrefix("models/mdl-abc/", "models/"); got != "mdl-abc" {
		t.Fatalf("got %q", got)
	}
	if got := childIDFromPrefix("models/", "models/"); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestScanModelDeliverableIntegrity_Missing(t *testing.T) {
	s3Client := &fakePrefixS3Scanner{
		objectKeys: []string{"models/mdl-ok/weights.bin"},
	}
	scanner, err := NewScannerWithAll(
		"prj-test", "us-west-2",
		true, NetworkResources{}, ProjectResources{StorageBucket: "lvx-bucket"},
		ClaimSets{ReadyModelIDs: []string{"mdl-ok", "mdl-missing"}},
		&fakeImageEC2Scanner{}, nil, s3Client, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	records, scanned, err := scanner.scanModelDeliverableIntegrity(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if scanned != 2 {
		t.Fatalf("scanned=%d want 2", scanned)
	}
	if len(records) != 1 || records[0].ComponentID != "mdl-missing" {
		t.Fatalf("records=%+v", records)
	}
	if records[0].ResourceType != ResourceTypeModelS3DeliverableMissing {
		t.Fatalf("ResourceType=%q", records[0].ResourceType)
	}
	if records[0].Reason != orphan.ReasonExpectedArtifactMissing {
		t.Fatalf("Reason=%q", records[0].Reason)
	}
	if IsPruneableS3Artifact(records[0].ResourceType) {
		t.Fatal("missing deliverable must not be pruneable")
	}
}
