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
	"fmt"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/orphan"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type taskPrefixListCall struct {
	bucket    string
	prefix    string
	delimiter string
}

type recordingTaskPrefixS3Scanner struct {
	*fakePrefixS3Scanner
	listCalls []taskPrefixListCall
}

func (f *recordingTaskPrefixS3Scanner) ListObjectsV2(ctx context.Context, params *s3.ListObjectsV2Input, optFns ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	f.listCalls = append(f.listCalls, taskPrefixListCall{
		bucket:    aws.ToString(params.Bucket),
		prefix:    aws.ToString(params.Prefix),
		delimiter: aws.ToString(params.Delimiter),
	})
	return f.fakePrefixS3Scanner.ListObjectsV2(ctx, params, optFns...)
}

func TestScanModelTaskPrefixes_OrphanAndStale(t *testing.T) {
	s3Client := &fakePrefixS3Scanner{
		commonPrefixes: []string{
			defaults.AWSControlPrefix + "tasks/model/mdl-orphan/",
			defaults.AWSControlPrefix + "tasks/model/mdl-staging/",
			defaults.AWSControlPrefix + "tasks/model/mdl-ready/",
		},
	}
	scanner, err := NewScannerWithAll(
		"prj-test", "us-west-2",
		true, NetworkResources{}, ProjectResources{StorageBucket: "lvx-bucket"},
		ClaimSets{
			ModelIDs:     []string{"mdl-staging", "mdl-ready"},
			ModelTaskIDs: []string{"mdl-staging"},
		},
		&fakeImageEC2Scanner{}, nil, s3Client, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	records, scanned, err := scanner.scanModelTaskPrefixes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if scanned != 3 {
		t.Fatalf("scanned=%d want 3", scanned)
	}
	if len(records) != 2 {
		t.Fatalf("records=%d want 2: %+v", len(records), records)
	}
	byID := map[string]orphan.Record{}
	for _, r := range records {
		byID[r.ComponentID] = r
	}
	if byID["mdl-orphan"].ResourceType != ResourceTypeModelS3Task {
		t.Fatalf("orphan type=%q", byID["mdl-orphan"].ResourceType)
	}
	if byID["mdl-orphan"].Reason != orphan.ReasonModelNotInState {
		t.Fatalf("orphan reason=%q", byID["mdl-orphan"].Reason)
	}
	if byID["mdl-ready"].Reason != orphan.ReasonStaleStagingTask {
		t.Fatalf("ready reason=%q", byID["mdl-ready"].Reason)
	}
	wantReadyID := fmt.Sprintf("s3://lvx-bucket/%s", defaults.ModelTaskPrefix("mdl-ready"))
	if byID["mdl-ready"].ResourceID != wantReadyID {
		t.Fatalf("ready ResourceID=%q", byID["mdl-ready"].ResourceID)
	}
}

func TestScanImageTaskPrefixes_Orphan(t *testing.T) {
	const projectBucket = "lvx-prj-test-us-west-2"
	parentPrefix := defaults.AWSControlPrefix + "tasks/image/"
	s3Client := &recordingTaskPrefixS3Scanner{
		fakePrefixS3Scanner: &fakePrefixS3Scanner{
			commonPrefixes: []string{
				defaults.ImageTaskPrefix("img-orphan"),
				defaults.ImageTaskPrefix("img-keep"),
			},
		},
	}
	scanner, err := NewScannerWithAll(
		"prj-test", "us-west-2",
		true, NetworkResources{}, ProjectResources{StorageBucket: projectBucket},
		ClaimSets{
			ImageIDs:     []string{"img-keep"},
			ImageTaskIDs: []string{"img-keep"},
		},
		&fakeImageEC2Scanner{}, nil, s3Client, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	records, scanned, err := scanner.scanImageTaskPrefixes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if scanned != 2 {
		t.Fatalf("scanned=%d want 2", scanned)
	}
	if len(records) != 1 || records[0].ComponentID != "img-orphan" {
		t.Fatalf("records=%+v", records)
	}
	if records[0].ResourceType != ResourceTypeImageS3Task {
		t.Fatalf("ResourceType=%q", records[0].ResourceType)
	}
	want := orphan.Record{
		Provider:      "aws",
		Region:        "us-west-2",
		Service:       "s3",
		ResourceType:  ResourceTypeImageS3Task,
		ResourceID:    fmt.Sprintf("s3://%s/%s", projectBucket, defaults.ImageTaskPrefix("img-orphan")),
		Name:          defaults.ImageTaskPrefix("img-orphan"),
		ComponentID:   "img-orphan",
		Reason:        orphan.ReasonImageIDNotInState,
		DeletionOrder: deletionOrderImageS3Task,
	}
	if got := records[0]; got.Provider != want.Provider ||
		got.Region != want.Region ||
		got.Service != want.Service ||
		got.ResourceType != want.ResourceType ||
		got.ResourceID != want.ResourceID ||
		got.Name != want.Name ||
		got.ComponentID != want.ComponentID ||
		got.Reason != want.Reason ||
		got.DeletionOrder != want.DeletionOrder {
		t.Fatalf("record=%+v want %+v", got, want)
	}
	if len(s3Client.listCalls) != 1 {
		t.Fatalf("ListObjectsV2 calls=%d want 1: %+v", len(s3Client.listCalls), s3Client.listCalls)
	}
	call := s3Client.listCalls[0]
	if call.bucket != projectBucket || call.prefix != parentPrefix || call.delimiter != "/" {
		t.Fatalf("ListObjectsV2 call=%+v want bucket=%q prefix=%q delimiter=/", call, projectBucket, parentPrefix)
	}
}
