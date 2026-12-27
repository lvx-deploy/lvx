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
	"strings"
	"testing"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	smithy "github.com/aws/smithy-go"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/artifacts"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// reclaimFakeS3 supports queue/progress/manifest reads and artifact deletes.
type reclaimFakeS3 struct {
	objects map[string][]byte
	etag    string
}

func newReclaimFakeS3() *reclaimFakeS3 {
	return &reclaimFakeS3{objects: map[string][]byte{}, etag: `"etag-1"`}
}

func (f *reclaimFakeS3) putJSON(key string, v any) {
	body, _ := json.Marshal(v)
	f.objects[key] = body
}

func (f *reclaimFakeS3) GetObject(_ context.Context, params *s3.GetObjectInput, _ ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	key := awssdk.ToString(params.Key)
	body, ok := f.objects[key]
	if !ok {
		return nil, &smithy.GenericAPIError{Code: "NoSuchKey"}
	}
	return &s3.GetObjectOutput{
		Body: io.NopCloser(bytes.NewReader(body)),
		ETag: awssdk.String(f.etag),
	}, nil
}

func (f *reclaimFakeS3) PutObject(_ context.Context, params *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	key := awssdk.ToString(params.Key)
	data, err := io.ReadAll(params.Body)
	if err != nil {
		return nil, err
	}
	f.objects[key] = data
	return &s3.PutObjectOutput{ETag: awssdk.String(f.etag)}, nil
}

func (f *reclaimFakeS3) DeleteObject(_ context.Context, params *s3.DeleteObjectInput, _ ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	delete(f.objects, awssdk.ToString(params.Key))
	return &s3.DeleteObjectOutput{}, nil
}

func (f *reclaimFakeS3) HeadObject(_ context.Context, params *s3.HeadObjectInput, _ ...func(*s3.Options)) (*s3.HeadObjectOutput, error) {
	if _, ok := f.objects[awssdk.ToString(params.Key)]; ok {
		return &s3.HeadObjectOutput{}, nil
	}
	return nil, &smithy.GenericAPIError{Code: "NotFound"}
}

func (f *reclaimFakeS3) ListObjectsV2(_ context.Context, params *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	prefix := awssdk.ToString(params.Prefix)
	var contents []s3types.Object
	for key := range f.objects {
		if strings.HasPrefix(key, prefix) {
			k := key
			contents = append(contents, s3types.Object{Key: &k})
		}
	}
	return &s3.ListObjectsV2Output{Contents: contents}, nil
}

func (f *reclaimFakeS3) DeleteObjects(_ context.Context, params *s3.DeleteObjectsInput, _ ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error) {
	for _, obj := range params.Delete.Objects {
		delete(f.objects, awssdk.ToString(obj.Key))
	}
	return &s3.DeleteObjectsOutput{}, nil
}

func TestReconcileModelStagingReclaimsProgress(t *testing.T) {
	modelID := "mdl-ready"
	manifestKey := defaults.ModelManifestKey(modelID)
	progressKey := defaults.ModelStagingProgressKey(modelID)
	weightKey := defaults.ModelPrefix(modelID) + "weights.bin"

	client := newReclaimFakeS3()
	client.objects[manifestKey] = []byte(`{}`)
	client.objects[progressKey] = []byte(`{"phase":"COMPLETED","percent":100}`)
	client.objects[weightKey] = []byte("weights")

	now := time.Now().UTC()
	queue := &common.StagingQueue{
		ID:   "q-model",
		Type: common.StagingTaskTypeModel,
		Tasks: []common.StagingTask{{
			ID:      "tsk-1",
			ModelID: modelID,
			Status:  common.StagingTaskStatusSucceeded,
			Phase:   common.StagingPhaseCompleted,
			Destination: common.StagingTaskDestination{
				Type: common.StagingDestinationTypeS3,
				S3: &common.StagingDestinationS3{
					BucketName:  "bucket",
					Prefix:      defaults.ModelPrefix(modelID),
					ManifestKey: manifestKey,
					ProgressKey: progressKey,
				},
			},
			CompletedAt: &now,
		}},
	}
	client.putJSON(defaults.S3KeyModelStagingQueue, queue)

	stateProj := &state.Project{
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: "bucket"},
			},
		},
		Models: []state.Model{{
			Component: state.ComponentIDName(modelID, "m"),
			Status:    state.ModelStatusStaging,
		}},
	}

	p := &Provider{}
	artifactMgr := artifacts.New(client, nil)
	if err := p.reconcileModelStaging(context.Background(), stateProj, client, artifactMgr, "bucket", "us-west-2", now); err != nil {
		t.Fatalf("reconcileModelStaging: %v", err)
	}

	if stateProj.Models[0].Status != state.ModelStatusReady {
		t.Fatalf("status = %s, want READY", stateProj.Models[0].Status)
	}
	if _, ok := client.objects[progressKey]; ok {
		t.Fatal("expected progress.json reclaimed after READY")
	}
	if _, ok := client.objects[manifestKey]; !ok {
		t.Fatal("expected manifest retained")
	}
	if _, ok := client.objects[weightKey]; !ok {
		t.Fatal("expected model weights retained")
	}
}
