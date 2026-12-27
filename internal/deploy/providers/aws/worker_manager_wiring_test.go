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
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type workerWiringS3 struct {
	fakeManifestS3
	writes int
}

func (f *workerWiringS3) PutObject(context.Context, *s3.PutObjectInput, ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	f.writes++
	return &s3.PutObjectOutput{}, nil
}

func TestProviderModelStagerUsesConfiguredDependencies(t *testing.T) {
	project := &types.Project{ID: "prj-test", Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-2"}}}
	provider, err := NewProvider(project)
	if err != nil {
		t.Fatal(err)
	}
	store := &workerWiringS3{}
	provider.modelQueueS3ClientFn = func(region string) shared.S3API {
		if region != "us-west-2" {
			t.Fatalf("region = %q", region)
		}
		return store
	}
	launched := 0
	provider.launchModelWorkerFn = func(_ context.Context, bucket, region, subnet, secret string) (string, string, string, *state.WorkerInfra, error) {
		launched++
		return "i-test", "logs", "stream", &state.WorkerInfra{}, nil
	}
	models := []plan.Model{{Component: plan.ComponentID("mdl-test"), Resolved: &plan.ModelResolution{}}}
	queue, _, err := provider.EnsureModelStagingQueue(t.Context(), "bucket", "subnet", models, nil, nil, &deploy.StagingQueueOptions{LaunchWorker: true})
	if err != nil || queue == nil || queue.Worker == nil || queue.Worker.InstanceID != "i-test" || launched != 1 || store.writes != 1 {
		t.Fatalf("queue %#v, error %v, launches %d, writes %d", queue, err, launched, store.writes)
	}
}
