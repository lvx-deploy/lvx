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

package ecrrepo

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	types "github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"testing"
)

type recordingDelete struct {
	lists, batches, deletes int
	registry                string
}

func (f *recordingDelete) ListImages(_ context.Context, in *ecr.ListImagesInput, _ ...func(*ecr.Options)) (*ecr.ListImagesOutput, error) {
	if aws.ToString(in.RegistryId) != f.registry {
		panic("wrong list registry")
	}
	f.lists++
	if f.lists == 1 {
		return &ecr.ListImagesOutput{ImageIds: []types.ImageIdentifier{{ImageDigest: aws.String("sha256:one")}}}, nil
	}
	return &ecr.ListImagesOutput{}, nil
}
func (f *recordingDelete) BatchDeleteImage(_ context.Context, in *ecr.BatchDeleteImageInput, _ ...func(*ecr.Options)) (*ecr.BatchDeleteImageOutput, error) {
	if aws.ToString(in.RegistryId) != f.registry {
		panic("wrong batch registry")
	}
	f.batches++
	return &ecr.BatchDeleteImageOutput{}, nil
}
func (f *recordingDelete) DeleteRepository(_ context.Context, in *ecr.DeleteRepositoryInput, _ ...func(*ecr.Options)) (*ecr.DeleteRepositoryOutput, error) {
	if aws.ToString(in.RegistryId) != f.registry || !in.Force {
		panic("wrong deletion scope")
	}
	f.deletes++
	return &ecr.DeleteRepositoryOutput{}, nil
}
func TestDeleteForRegistryUsesSharedCleanupAndRegistry(t *testing.T) {
	f := &recordingDelete{registry: "123456789012"}
	if err := DeleteForRegistry(context.Background(), f, f.registry, "project/cache"); err != nil {
		t.Fatal(err)
	}
	if f.lists != 2 || f.batches != 1 || f.deletes != 1 {
		t.Fatalf("unexpected calls: %+v", f)
	}
}
