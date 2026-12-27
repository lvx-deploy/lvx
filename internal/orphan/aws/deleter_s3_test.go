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
	"errors"
	"sort"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/orphan"

	awsdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type unusedEC2OrphanDeleteClient struct {
	ec2OrphanDeleteAPI
}

type s3ListCall struct {
	bucket string
	prefix string
}

type s3DeleteCall struct {
	bucket string
	keys   []string
}

type fakeOrphanS3DeleteClient struct {
	objects        map[string]map[string]struct{}
	listCalls      []s3ListCall
	deleteCalls    []s3DeleteCall
	deleteFailures int
	objectFailures int
}

func (f *fakeOrphanS3DeleteClient) ListObjectsV2(_ context.Context, params *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	bucket := awsdk.ToString(params.Bucket)
	prefix := awsdk.ToString(params.Prefix)
	f.listCalls = append(f.listCalls, s3ListCall{bucket: bucket, prefix: prefix})

	keys := make([]string, 0)
	for key := range f.objects[bucket] {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	out := &s3.ListObjectsV2Output{}
	for _, key := range keys {
		out.Contents = append(out.Contents, s3types.Object{Key: awsdk.String(key)})
	}
	return out, nil
}

func (f *fakeOrphanS3DeleteClient) DeleteObjects(_ context.Context, params *s3.DeleteObjectsInput, _ ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error) {
	bucket := awsdk.ToString(params.Bucket)
	keys := make([]string, 0, len(params.Delete.Objects))
	for _, object := range params.Delete.Objects {
		keys = append(keys, awsdk.ToString(object.Key))
	}
	f.deleteCalls = append(f.deleteCalls, s3DeleteCall{bucket: bucket, keys: keys})
	if f.deleteFailures > 0 {
		f.deleteFailures--
		return nil, errors.New("injected delete failure")
	}
	if f.objectFailures > 0 {
		f.objectFailures--
		return &s3.DeleteObjectsOutput{Errors: []s3types.Error{{
			Code:    awsdk.String("AccessDenied"),
			Key:     awsdk.String(keys[0]),
			Message: awsdk.String("injected per-object failure"),
		}}}, nil
	}
	for _, key := range keys {
		delete(f.objects[bucket], key)
	}
	return &s3.DeleteObjectsOutput{}, nil
}

func (f *fakeOrphanS3DeleteClient) DeleteBucket(context.Context, *s3.DeleteBucketInput, ...func(*s3.Options)) (*s3.DeleteBucketOutput, error) {
	return &s3.DeleteBucketOutput{}, nil
}

func (f *fakeOrphanS3DeleteClient) keys(bucket string) []string {
	keys := make([]string, 0, len(f.objects[bucket]))
	for key := range f.objects[bucket] {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func imageTaskRecord(bucket, imageID string) orphan.Record {
	return orphan.Record{
		Provider:      "aws",
		Region:        "us-west-2",
		Service:       "s3",
		ResourceType:  ResourceTypeImageS3Task,
		ResourceID:    "s3://" + bucket + "/" + defaults.ImageTaskPrefix(imageID),
		ComponentID:   imageID,
		Reason:        orphan.ReasonImageIDNotInState,
		DeletionOrder: deletionOrderImageS3Task,
	}
}

func TestDeleteImageTaskPrefix_ComponentBindingRejectsMismatchBeforeS3(t *testing.T) {
	const bucket = "lvx-prj-test-us-west-2"
	s3Client := &fakeOrphanS3DeleteClient{
		objects: map[string]map[string]struct{}{
			bucket: {defaults.ImageTaskPrefix("img-other") + "qualification-marker.json": {}},
		},
	}
	deleter, err := NewDeleter(
		"prj-test", "img-approved", &unusedEC2OrphanDeleteClient{}, nil, s3Client, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	err = deleter.Delete(context.Background(), []orphan.Record{imageTaskRecord(bucket, "img-other")})
	if err == nil || !strings.Contains(err.Error(), `expected "img-approved"`) {
		t.Fatalf("Delete error=%v, want component-binding refusal", err)
	}
	if len(s3Client.listCalls) != 0 || len(s3Client.deleteCalls) != 0 {
		t.Fatalf("mismatched component reached S3: list=%+v delete=%+v", s3Client.listCalls, s3Client.deleteCalls)
	}
}

func TestDeleteImageTaskPrefix_DeletesExactPrefixAndPreservesSiblings(t *testing.T) {
	const (
		bucket  = "lvx-prj-test-us-west-2"
		imageID = "img-approved"
	)
	targetPrefix := defaults.ImageTaskPrefix(imageID)
	siblingPrefix := defaults.ImageTaskPrefix("img-approved-extra")
	s3Client := &fakeOrphanS3DeleteClient{
		objects: map[string]map[string]struct{}{
			bucket: {
				targetPrefix + "qualification-marker.json": {},
				targetPrefix + "nested/heartbeat.json":     {},
				siblingPrefix + "keep.json":                {},
				"sentinel/keep.json":                       {},
			},
		},
	}
	deleter, err := NewDeleter(
		"prj-test", imageID, &unusedEC2OrphanDeleteClient{}, nil, s3Client, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := deleter.Delete(context.Background(), []orphan.Record{imageTaskRecord(bucket, imageID)}); err != nil {
		t.Fatal(err)
	}
	if len(s3Client.listCalls) != 1 || s3Client.listCalls[0] != (s3ListCall{bucket: bucket, prefix: targetPrefix}) {
		t.Fatalf("ListObjectsV2 calls=%+v want exact bucket/prefix", s3Client.listCalls)
	}
	if len(s3Client.deleteCalls) != 1 {
		t.Fatalf("DeleteObjects calls=%d want 1: %+v", len(s3Client.deleteCalls), s3Client.deleteCalls)
	}
	wantDeleted := []string{
		targetPrefix + "nested/heartbeat.json",
		targetPrefix + "qualification-marker.json",
	}
	if got := s3Client.deleteCalls[0]; got.bucket != bucket || strings.Join(got.keys, "\n") != strings.Join(wantDeleted, "\n") {
		t.Fatalf("DeleteObjects call=%+v want bucket=%q keys=%v", got, bucket, wantDeleted)
	}
	wantRemaining := []string{siblingPrefix + "keep.json", "sentinel/keep.json"}
	sort.Strings(wantRemaining)
	if got := s3Client.keys(bucket); strings.Join(got, "\n") != strings.Join(wantRemaining, "\n") {
		t.Fatalf("remaining keys=%v want %v", got, wantRemaining)
	}
}

func TestDeleteEach_ImageTaskFailureContinuesAndRetrySucceeds(t *testing.T) {
	const bucket = "lvx-prj-test-us-west-2"
	failed := imageTaskRecord(bucket, "img-failed")
	next := imageTaskRecord(bucket, "img-next")
	s3Client := &fakeOrphanS3DeleteClient{
		objects: map[string]map[string]struct{}{
			bucket: {
				defaults.ImageTaskPrefix("img-failed") + "qualification-marker.json": {},
				defaults.ImageTaskPrefix("img-next") + "qualification-marker.json":   {},
			},
		},
		deleteFailures: 1,
	}
	deleter, err := NewAllDeleter(
		"prj-test", &unusedEC2OrphanDeleteClient{}, nil, s3Client, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	var starts []string
	var results []DeleteResult
	deleter.DeleteEach(context.Background(), []orphan.Record{failed, next},
		func(record orphan.Record) { starts = append(starts, record.ComponentID) },
		func(result DeleteResult) { results = append(results, result) },
	)
	if got := strings.Join(starts, ","); got != "img-failed,img-next" {
		t.Fatalf("started=%q want both records in order", got)
	}
	if len(results) != 2 || results[0].Err == nil || results[1].Err != nil {
		t.Fatalf("results=%+v want first failed and second successful", results)
	}
	if got := s3Client.keys(bucket); len(got) != 1 || !strings.Contains(got[0], "img-failed") {
		t.Fatalf("keys after partial failure=%v want only failed prefix", got)
	}

	results = nil
	deleter.DeleteEach(context.Background(), []orphan.Record{failed}, func(orphan.Record) {}, func(result DeleteResult) {
		results = append(results, result)
	})
	if len(results) != 1 || results[0].Err != nil {
		t.Fatalf("retry result=%+v want success", results)
	}
	if got := s3Client.keys(bucket); len(got) != 0 {
		t.Fatalf("keys after retry=%v want none", got)
	}
}

func TestDeleteEach_ImageTaskPerObjectFailureRetrySucceeds(t *testing.T) {
	const (
		bucket  = "lvx-prj-test-us-west-2"
		imageID = "img-per-object"
	)
	marker := defaults.ImageTaskPrefix(imageID) + "qualification-marker.json"
	s3Client := &fakeOrphanS3DeleteClient{
		objects: map[string]map[string]struct{}{
			bucket: {marker: {}},
		},
		objectFailures: 1,
	}
	deleter, err := NewDeleter(
		"prj-test", imageID, &unusedEC2OrphanDeleteClient{}, nil, s3Client, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	record := imageTaskRecord(bucket, imageID)

	var results []DeleteResult
	deleter.DeleteEach(context.Background(), []orphan.Record{record}, func(orphan.Record) {}, func(result DeleteResult) {
		results = append(results, result)
	})
	if len(results) != 1 || results[0].Err == nil || !strings.Contains(results[0].Err.Error(), "per-object errors") {
		t.Fatalf("first result=%+v want reported per-object failure", results)
	}
	if _, ok := s3Client.objects[bucket][marker]; !ok {
		t.Fatal("per-object failure must leave marker for retry")
	}

	results = nil
	deleter.DeleteEach(context.Background(), []orphan.Record{record}, func(orphan.Record) {}, func(result DeleteResult) {
		results = append(results, result)
	})
	if len(results) != 1 || results[0].Err != nil {
		t.Fatalf("retry result=%+v want success", results)
	}
	if _, ok := s3Client.objects[bucket][marker]; ok {
		t.Fatal("retry did not delete marker")
	}
}
