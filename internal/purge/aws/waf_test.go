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
	"github.com/aws/aws-sdk-go-v2/service/wafv2"
	waftypes "github.com/aws/aws-sdk-go-v2/service/wafv2/types"
	purgecore "lvx-deploy/internal/purge"
	"testing"
)

type wafFake struct {
	project, acl string
	deleted      bool
}

func (f *wafFake) ListTagsForResource(context.Context, *wafv2.ListTagsForResourceInput, ...func(*wafv2.Options)) (*wafv2.ListTagsForResourceOutput, error) {
	return &wafv2.ListTagsForResourceOutput{TagInfoForResource: &waftypes.TagInfoForResource{TagList: []waftypes.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String(f.project)}}}}, nil
}
func (f *wafFake) GetWebACL(context.Context, *wafv2.GetWebACLInput, ...func(*wafv2.Options)) (*wafv2.GetWebACLOutput, error) {
	return &wafv2.GetWebACLOutput{WebACL: &waftypes.WebACL{ARN: aws.String(f.acl)}, LockToken: aws.String("lock")}, nil
}
func (f *wafFake) DeleteWebACL(context.Context, *wafv2.DeleteWebACLInput, ...func(*wafv2.Options)) (*wafv2.DeleteWebACLOutput, error) {
	f.deleted = true
	return &wafv2.DeleteWebACLOutput{}, nil
}
func TestDeleteWebACLRejectsOtherProjectAndAccount(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	name := "arn:aws:wafv2:us-west-2:123456789012:regional/webacl/test/id"
	f := &wafFake{project: "prj-other123", acl: name}
	if err := DeleteProjectWebACL(context.Background(), f, scope, name); err == nil || f.deleted {
		t.Fatal("expected wrong project refusal")
	}
	f.project = scope.ProjectID
	if err := DeleteProjectWebACL(context.Background(), f, scope, "arn:aws:wafv2:us-west-2:999999999999:regional/webacl/test/id"); err == nil || f.deleted {
		t.Fatal("expected wrong account refusal")
	}
	if err := DeleteProjectWebACL(context.Background(), f, scope, name); err != nil || !f.deleted {
		t.Fatalf("expected delete: %v", err)
	}
}
