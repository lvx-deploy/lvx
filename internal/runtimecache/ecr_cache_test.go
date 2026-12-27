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

package runtimecache

import (
	"context"
	"testing"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	ecrtypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
)

type fakeECRCacheClient struct {
	repos []string
}

func (f *fakeECRCacheClient) DescribeRepositories(_ context.Context, _ *ecr.DescribeRepositoriesInput, _ ...func(*ecr.Options)) (*ecr.DescribeRepositoriesOutput, error) {
	out := &ecr.DescribeRepositoriesOutput{}
	for _, name := range f.repos {
		out.Repositories = append(out.Repositories, ecrtypes.Repository{RepositoryName: awssdk.String(name)})
	}
	return out, nil
}

func TestListRepositoriesRequiresProjectAndMatchesPrefixBoundary(t *testing.T) {
	client := &fakeECRCacheClient{repos: []string{
		"lvx-deploy/prj-test1234/rt/image",
		"lvx-deploy/prj-test1234/rt/",
		"lvx-deploy/prj-test1234/rt-other/image",
		"lvx-deploy/prj-other123/rt/image",
	}}
	if _, err := ListRepositories(context.Background(), client, ""); err == nil {
		t.Fatal("expected an error for an empty project ID")
	}
	got, err := ListRepositories(context.Background(), client, "prj-test1234")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "lvx-deploy/prj-test1234/rt/image" {
		t.Fatalf("unexpected repositories: %v", got)
	}
}
