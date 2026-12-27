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

package network

import (
	"context"
	"testing"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type fakeTagProvider struct{}

func (fakeTagProvider) EC2() any          { return nil }
func (fakeTagProvider) ELBV2() any        { return nil }
func (fakeTagProvider) S3() any           { return nil }
func (fakeTagProvider) Config() any       { return nil }
func (fakeTagProvider) ProjectID() string { return "prj-test" }
func (fakeTagProvider) Region() string    { return "us-west-2" }

type fakeTagEC2 struct {
	calls []ec2.CreateTagsInput
}

func (f *fakeTagEC2) CreateTags(_ context.Context, params *ec2.CreateTagsInput, _ ...func(*ec2.Options)) (*ec2.CreateTagsOutput, error) {
	if params != nil {
		f.calls = append(f.calls, *params)
	}
	return &ec2.CreateTagsOutput{}, nil
}

func TestApplyEC2LvxTags_AppliesOwnershipTags(t *testing.T) {
	client := &fakeTagEC2{}
	d := &Deployer{provider: fakeTagProvider{}}

	err := d.applyEC2LvxTags(context.Background(), client, "igw-123", "internet_gateway", nil, networkFoundationIGWName("prj-test"))
	if err != nil {
		t.Fatalf("applyEC2LvxTags: %v", err)
	}
	if len(client.calls) != 1 {
		t.Fatalf("CreateTags calls = %d, want 1", len(client.calls))
	}

	call := client.calls[0]
	if len(call.Resources) != 1 || call.Resources[0] != "igw-123" {
		t.Fatalf("resources = %#v, want [igw-123]", call.Resources)
	}

	got := tagMapFromEC2(call.Tags)
	want := map[string]string{
		"Name":                    networkFoundationIGWName("prj-test"),
		awstags.KeyManaged:        "true",
		awstags.KeyProjectID:      "prj-test",
		awstags.KeyComponent:      "network",
		awstags.Key("network_id"): "prj-test",
		awstags.KeyResource:       "internet_gateway",
	}
	for key, value := range want {
		if got[key] != value {
			t.Fatalf("tag %q = %q, want %q (all=%v)", key, got[key], value, got)
		}
	}
}

func TestApplyEC2LvxTags_EmptyResourceIDIsNoop(t *testing.T) {
	client := &fakeTagEC2{}
	d := &Deployer{provider: fakeTagProvider{}}

	if err := d.applyEC2LvxTags(context.Background(), client, "", "subnet", nil, "name"); err != nil {
		t.Fatalf("applyEC2LvxTags: %v", err)
	}
	if len(client.calls) != 0 {
		t.Fatalf("CreateTags calls = %d, want 0", len(client.calls))
	}
}

func TestApplyEC2LvxTags_IncludesLinkedIDs(t *testing.T) {
	client := &fakeTagEC2{}
	d := &Deployer{provider: fakeTagProvider{}}

	err := d.applyEC2LvxTags(
		context.Background(),
		client,
		"rtb-1",
		"route_table",
		map[string]string{"scope": "private", "index": "0"},
		networkFoundationSubnetName("prj-test", "private", 0),
	)
	if err != nil {
		t.Fatalf("applyEC2LvxTags: %v", err)
	}
	got := tagMapFromEC2(client.calls[0].Tags)
	if got[awstags.Key("scope")] != "private" {
		t.Fatalf("scope tag = %q, want private", got[awstags.Key("scope")])
	}
	if got[awstags.Key("index")] != "0" {
		t.Fatalf("index tag = %q, want 0", got[awstags.Key("index")])
	}
}

func tagMapFromEC2(tags []ec2types.Tag) map[string]string {
	out := make(map[string]string, len(tags))
	for _, tag := range tags {
		out[aws.ToString(tag.Key)] = aws.ToString(tag.Value)
	}
	return out
}
