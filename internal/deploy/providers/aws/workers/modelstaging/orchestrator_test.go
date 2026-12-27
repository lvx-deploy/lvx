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

package modelstaging

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

type queueStore struct{ written []byte }

func (*queueStore) GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	return nil, &smithy.GenericAPIError{Code: "NoSuchKey"}
}
func (s *queueStore) PutObject(_ context.Context, in *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	b, err := io.ReadAll(in.Body)
	s.written = b
	return &s3.PutObjectOutput{}, err
}
func (*queueStore) DeleteObject(context.Context, *s3.DeleteObjectInput, ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	return &s3.DeleteObjectOutput{}, nil
}
func (*queueStore) HeadObject(context.Context, *s3.HeadObjectInput, ...func(*s3.Options)) (*s3.HeadObjectOutput, error) {
	return nil, &smithy.GenericAPIError{Code: "NotFound"}
}

func TestModelStagerLaunchAndFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "launch", true: "launch failure"}[fail], func(t *testing.T) {
			store := &queueStore{}
			launched := 0
			d := Dependencies{Project: &types.Project{ID: "prj-test", ModelStagingWorkerType: "c7i.4xlarge"}, Region: func() string { return "us-west-2" }, S3Client: func(string) shared.S3API { return store },
				FilterModels: func(_ context.Context, _ shared.S3API, _ string, models []plan.Model, _ []state.Model) ([]plan.Model, error) {
					return models, nil
				},
				ResetUnready: func(context.Context, shared.S3API, string, *common.StagingQueue) error { return nil }, PromoteReady: func(context.Context, shared.S3API, string, *common.StagingQueue) error { return nil },
				FindLiveWorker: func(context.Context, string, string) (string, error) { return "", nil }, WorkerGraceActive: func(time.Time, *common.StagingWorkerSnapshot) bool { return false },
				FailDeadWorker: func(*common.StagingQueue) {}, NormalizeQueue: func(*common.StagingQueue) {}, OverlayProgress: func(context.Context, shared.S3API, string, *common.StagingQueue) {},
				HuggingFaceSecretARN: func() string { return "" }, LaunchWorker: func(context.Context, string, string, string, string, *state.WorkerInfra, *deployment.ModelStagingWorkerLaunchHooks) (string, string, string, *state.WorkerInfra, error) {
					launched++
					if fail {
						return "", "", "", nil, errors.New("launch failed")
					}
					return "i-test", "log", "stream", &state.WorkerInfra{}, nil
				},
			}
			models := []plan.Model{{Component: plan.ComponentID("mdl-test"), Resolved: &plan.ModelResolution{}}}
			queue, _, err := New(d).EnsureModelStagingQueue(t.Context(), "bucket", "subnet-test", models, nil, nil, &deploy.StagingQueueOptions{LaunchWorker: true})
			if launched != 1 {
				t.Fatalf("launch calls = %d", launched)
			}
			if fail {
				if err == nil || !strings.Contains(err.Error(), "launch failed") || len(store.written) != 0 {
					t.Fatalf("error %v, written %q", err, store.written)
				}
				return
			}
			if err != nil || queue == nil || queue.Worker == nil || queue.Worker.InstanceID != "i-test" {
				t.Fatalf("queue %#v, error %v", queue, err)
			}
			var persisted common.StagingQueue
			if err := json.Unmarshal(store.written, &persisted); err != nil || len(persisted.Tasks) != 1 || persisted.Worker == nil || persisted.Worker.InstanceType != "c7i.4xlarge" {
				t.Fatalf("persisted queue %#v, error %v", persisted, err)
			}
		})
	}
}
