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

package purge

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	types "github.com/aws/aws-sdk-go-v2/service/iam/types"
	"testing"
)

type profileFake struct{}

func (profileFake) ListInstanceProfiles(context.Context, *iam.ListInstanceProfilesInput, ...func(*iam.Options)) (*iam.ListInstanceProfilesOutput, error) {
	return &iam.ListInstanceProfilesOutput{InstanceProfiles: []types.InstanceProfile{{InstanceProfileName: aws.String("lvx-prj-test1234-empty")}, {InstanceProfileName: aws.String("lvx-prj-test1234-other"), Roles: []types.Role{{RoleName: aws.String("foreign")}}}, {InstanceProfileName: aws.String("lvx-prj-test1234-owned"), Roles: []types.Role{{RoleName: aws.String("lvx-prj-test1234-owned")}}}}}, nil
}
func (profileFake) ListInstanceProfileTags(context.Context, *iam.ListInstanceProfileTagsInput, ...func(*iam.Options)) (*iam.ListInstanceProfileTagsOutput, error) {
	return &iam.ListInstanceProfileTagsOutput{Tags: []types.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test1234")}}}, nil
}
func TestProfileCandidatesPreservesForeignAttachmentAsBlocker(t *testing.T) {
	roles := map[string]struct{}{"iam_role\tlvx-prj-test1234-owned": {}}
	got, err := profileCandidates(context.Background(), "prj-test1234", profileFake{}, roles, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"instance_profile\tlvx-prj-test1234-empty", "unclassified_iam\tlvx-prj-test1234-other"} {
		if _, ok := got[key]; !ok {
			t.Errorf("missing %s", key)
		}
	}
	if len(got) != 2 {
		t.Fatalf("unexpected %v", got)
	}
}
