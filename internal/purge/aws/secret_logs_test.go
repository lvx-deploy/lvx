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
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	logtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	purgecore "lvx-deploy/internal/purge"
	"testing"
)

type secretFake struct {
	out     *secretsmanager.DescribeSecretOutput
	deleted bool
}

func (f *secretFake) DescribeSecret(context.Context, *secretsmanager.DescribeSecretInput, ...func(*secretsmanager.Options)) (*secretsmanager.DescribeSecretOutput, error) {
	return f.out, nil
}
func (f *secretFake) DeleteSecret(_ context.Context, in *secretsmanager.DeleteSecretInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.DeleteSecretOutput, error) {
	if !aws.ToBool(in.ForceDeleteWithoutRecovery) {
		panic("expected confirmed permanent deletion")
	}
	f.deleted = true
	return &secretsmanager.DeleteSecretOutput{}, nil
}

type logsFake struct {
	groups  []logtypes.LogGroup
	tags    map[string]string
	deleted bool
}

func (f *logsFake) DescribeLogGroups(context.Context, *cloudwatchlogs.DescribeLogGroupsInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error) {
	return &cloudwatchlogs.DescribeLogGroupsOutput{LogGroups: f.groups}, nil
}
func (f *logsFake) ListTagsForResource(context.Context, *cloudwatchlogs.ListTagsForResourceInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.ListTagsForResourceOutput, error) {
	return &cloudwatchlogs.ListTagsForResourceOutput{Tags: f.tags}, nil
}
func (f *logsFake) DeleteLogGroup(context.Context, *cloudwatchlogs.DeleteLogGroupInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DeleteLogGroupOutput, error) {
	f.deleted = true
	return &cloudwatchlogs.DeleteLogGroupOutput{}, nil
}
func TestDeleteProjectSecretVerifiesAccountAndTags(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	secretARN := "arn:aws:secretsmanager:us-west-2:123456789012:secret:lvx-deploy/prj-test1234/keys/key-abcd"
	f := &secretFake{out: &secretsmanager.DescribeSecretOutput{ARN: aws.String(secretARN), Name: aws.String("lvx-deploy/prj-test1234/keys/key-abcd"), Tags: []smtypes.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-other123")}}}}
	if err := DeleteProjectSecret(context.Background(), f, scope, secretARN); err == nil || f.deleted {
		t.Fatal("expected wrong project rejection")
	}
	f.out.Tags[1].Value = aws.String(scope.ProjectID)
	if err := DeleteProjectSecret(context.Background(), f, scope, secretARN); err != nil || !f.deleted {
		t.Fatalf("expected delete: %v", err)
	}
}
func TestDeleteProjectLogGroupChecksScopeAndTags(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	name := "/lvx-deploy/prj-test1234/image-build"
	f := &logsFake{groups: []logtypes.LogGroup{{LogGroupName: aws.String(name), LogGroupArn: aws.String("arn:aws:logs:us-west-2:123456789012:log-group:" + name)}}, tags: map[string]string{"lvx-deploy:managed": "true", "lvx-deploy:project_id": "prj-other123"}}
	if err := DeleteProjectLogGroup(context.Background(), f, scope, name); err == nil || f.deleted {
		t.Fatal("expected wrong project rejection")
	}
	delete(f.tags, "lvx-deploy:project_id")
	if err := DeleteProjectLogGroup(context.Background(), f, scope, name); err != nil || !f.deleted {
		t.Fatalf("expected managed worker log delete: %v", err)
	}
}

func TestDeleteProjectLogGroupRefusesMissingOrForeignARN(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	name := "/lvx-deploy/prj-test1234/image-build"
	f := &logsFake{groups: []logtypes.LogGroup{{LogGroupName: aws.String(name)}}, tags: map[string]string{"lvx-deploy:managed": "true"}}
	if err := DeleteProjectLogGroup(context.Background(), f, scope, name); err == nil || f.deleted {
		t.Fatal("expected missing ARN rejection")
	}
	f.groups[0].LogGroupArn = aws.String("arn:aws:logs:us-west-2:999999999999:log-group:" + name)
	if err := DeleteProjectLogGroup(context.Background(), f, scope, name); err == nil || f.deleted {
		t.Fatal("expected foreign account rejection")
	}
}
