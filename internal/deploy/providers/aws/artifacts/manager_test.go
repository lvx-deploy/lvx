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

package artifacts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type fakeS3 struct {
	objects   map[string][]byte
	deleteOut *s3.DeleteObjectsOutput
}

func newFakeS3(keys ...string) *fakeS3 {
	f := &fakeS3{objects: map[string][]byte{}}
	for _, k := range keys {
		f.objects[k] = []byte("{}")
	}
	return f
}

func (f *fakeS3) ListObjectsV2(_ context.Context, params *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	prefix := aws.ToString(params.Prefix)
	var contents []s3types.Object
	for key := range f.objects {
		if strings.HasPrefix(key, prefix) {
			k := key
			contents = append(contents, s3types.Object{Key: &k})
		}
	}
	return &s3.ListObjectsV2Output{Contents: contents}, nil
}

func (f *fakeS3) DeleteObjects(_ context.Context, params *s3.DeleteObjectsInput, _ ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error) {
	if f.deleteOut != nil && len(f.deleteOut.Errors) > 0 {
		return f.deleteOut, nil
	}
	for _, obj := range params.Delete.Objects {
		delete(f.objects, aws.ToString(obj.Key))
	}
	if f.deleteOut != nil {
		return f.deleteOut, nil
	}
	return &s3.DeleteObjectsOutput{}, nil
}

func (f *fakeS3) DeleteObject(_ context.Context, params *s3.DeleteObjectInput, _ ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	delete(f.objects, aws.ToString(params.Key))
	return &s3.DeleteObjectOutput{}, nil
}

type recordingQueues struct {
	models []string
}

func (q *recordingQueues) RemoveModelTasks(_ context.Context, _, modelID string) error {
	q.models = append(q.models, modelID)
	return nil
}

func TestReclaimEphemeralModelKeepsManifest(t *testing.T) {
	modelID := "mdl-1"
	progress := defaults.ModelStagingProgressKey(modelID)
	manifest := defaults.ModelManifestKey(modelID)
	weight := defaults.ModelPrefix(modelID) + "weights.bin"
	client := newFakeS3(progress, manifest, weight)
	mgr := New(client, nil)

	if err := mgr.ReclaimEphemeral(context.Background(), "bucket", common.ComponentKindModel, modelID); err != nil {
		t.Fatalf("ReclaimEphemeral: %v", err)
	}
	if _, ok := client.objects[progress]; ok {
		t.Fatal("expected progress.json reclaimed")
	}
	if _, ok := client.objects[manifest]; !ok {
		t.Fatal("expected manifest retained")
	}
	if _, ok := client.objects[weight]; !ok {
		t.Fatal("expected model weight retained")
	}
}

func TestReclaimEphemeralImageDeletesTaskAndHeartbeat(t *testing.T) {
	imageID := "img-1"
	task := defaults.ImageBuildTaskKey(imageID)
	hb := defaults.ImageBuildWorkerHeartbeatKey(imageID)
	client := newFakeS3(task, hb)
	mgr := New(client, nil)

	if err := mgr.ReclaimEphemeral(context.Background(), "bucket", common.ComponentKindImage, imageID); err != nil {
		t.Fatalf("ReclaimEphemeral: %v", err)
	}
	if len(client.objects) != 0 {
		t.Fatalf("expected image ephemeral keys deleted, got %v", client.objects)
	}
}

func TestDeleteComponentS3Model(t *testing.T) {
	modelID := "mdl-1"
	progress := defaults.ModelStagingProgressKey(modelID)
	manifest := defaults.ModelManifestKey(modelID)
	weight := defaults.ModelPrefix(modelID) + "weights.bin"
	client := newFakeS3(progress, manifest, weight)
	queues := &recordingQueues{}
	mgr := New(client, queues)

	if err := mgr.DeleteComponentS3(context.Background(), "bucket", common.ComponentKindModel, modelID); err != nil {
		t.Fatalf("DeleteComponentS3: %v", err)
	}
	if len(client.objects) != 0 {
		t.Fatalf("expected model prefix empty, got %v", client.objects)
	}
	if len(queues.models) != 1 || queues.models[0] != modelID {
		t.Fatalf("expected model queue purge, got %v", queues.models)
	}
}

func TestPaginatedDeleteObjects_PerObjectErrorsAreBoundedAndRetryable(t *testing.T) {
	const marker = ".lvx-deploy/tasks/image/img-test/qualification-marker.json"
	client := newFakeS3(marker)
	client.deleteOut = &s3.DeleteObjectsOutput{Errors: []s3types.Error{
		{Code: aws.String("AccessDenied"), Key: aws.String("secret/model.bin"), Message: aws.String("token=do-not-print")},
		{Code: aws.String("Bad\n" + strings.Repeat("X", 100))},
		{},
		{Code: aws.String("InternalError")},
	}}

	err := PaginatedDeleteObjects(context.Background(), client, "bucket", ".lvx-deploy/tasks/image/img-test/", PaginatedDeleteOpts{
		WrapDeleteErr: func(err error) error { return fmt.Errorf("wrapped delete: %w", err) },
	})
	if err == nil {
		t.Fatal("expected per-object errors to fail the delete")
	}
	got := err.Error()
	if !strings.Contains(got, "wrapped delete: s3 DeleteObjects reported 4 per-object errors") {
		t.Fatalf("error=%q missing count/wrapper", got)
	}
	boundedCode := "Bad_" + strings.Repeat("X", 44)
	if !strings.Contains(got, "codes: AccessDenied, "+boundedCode+", unknown, +1 more") {
		t.Fatalf("error=%q missing bounded sanitized codes", got)
	}
	if strings.Contains(got, "secret/model.bin") || strings.Contains(got, "token=do-not-print") || strings.Contains(got, strings.Repeat("X", 45)) || len(got) > 200 {
		t.Fatalf("error leaked object details or was unbounded: %q", got)
	}
	if _, ok := client.objects[marker]; !ok {
		t.Fatal("failed object must remain retryable")
	}

	client.deleteOut = nil
	if err := PaginatedDeleteObjects(context.Background(), client, "bucket", ".lvx-deploy/tasks/image/img-test/", PaginatedDeleteOpts{}); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if _, ok := client.objects[marker]; ok {
		t.Fatal("retry did not delete marker")
	}
}

func TestListOwned(t *testing.T) {
	mgr := New(newFakeS3(), nil)
	got := mgr.ListOwned(common.ComponentKindModel, "mdl-1")
	want := []string{
		defaults.ModelPrefix("mdl-1"),
		defaults.ModelTaskPrefix("mdl-1"),
		defaults.ModelStagingProgressKey("mdl-1"),
		defaults.ModelManifestKey("mdl-1"),
	}
	if len(got) != len(want) {
		t.Fatalf("ListOwned = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ListOwned[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// Ensure fakeS3 can round-trip JSON bodies used by queue tests if extended later.
func TestFakeS3StoresBodies(t *testing.T) {
	client := newFakeS3()
	body, _ := json.Marshal(map[string]string{"k": "v"})
	client.objects["k"] = body
	if !bytes.Equal(client.objects["k"], body) {
		t.Fatal("body mismatch")
	}
	_ = io.NopCloser(bytes.NewReader(body))
}
