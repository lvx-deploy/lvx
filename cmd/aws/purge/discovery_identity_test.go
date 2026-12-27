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
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	iamtypes "github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
)

type fakeIdentity struct{}

func (fakeIdentity) ListRoles(_ context.Context, in *iam.ListRolesInput, _ ...func(*iam.Options)) (*iam.ListRolesOutput, error) {
	if in.Marker == nil {
		return &iam.ListRolesOutput{IsTruncated: true, Marker: aws.String("next"), Roles: []iamtypes.Role{{RoleName: aws.String("lvx-prj-other123-service")}}}, nil
	}
	return &iam.ListRolesOutput{Roles: []iamtypes.Role{{RoleName: aws.String("lvx-prj-htd6bevg-shared-build")}, {RoleName: aws.String("lvx-prj-htd6bevg-foreign")}}}, nil
}
func (fakeIdentity) ListRoleTags(_ context.Context, in *iam.ListRoleTagsInput, _ ...func(*iam.Options)) (*iam.ListRoleTagsOutput, error) {
	project := "prj-htd6bevg"
	if aws.ToString(in.RoleName) == "lvx-prj-htd6bevg-foreign" || aws.ToString(in.RoleName) == "lvx-prj-other123-service" {
		project = "prj-other123"
	}
	return &iam.ListRoleTagsOutput{Tags: []iamtypes.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String(project)}}}, nil
}
func (fakeIdentity) ListSecrets(_ context.Context, in *secretsmanager.ListSecretsInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.ListSecretsOutput, error) {
	if in.NextToken == nil {
		return &secretsmanager.ListSecretsOutput{NextToken: aws.String("next")}, nil
	}
	tags := []smtypes.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-htd6bevg")}}
	return &secretsmanager.ListSecretsOutput{SecretList: []smtypes.SecretListEntry{{Name: aws.String("lvx-deploy/prj-htd6bevg/keys/key-one"), ARN: aws.String("arn:secret:good"), Tags: tags}, {Name: aws.String("lvx-deploy/prj-htd6bevg2/keys/key-two"), ARN: aws.String("arn:secret:wrong"), Tags: tags}}}, nil
}
func (fakeIdentity) DescribeSecurityGroups(_ context.Context, in *ec2.DescribeSecurityGroupsInput, _ ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error) {

	return &ec2.DescribeSecurityGroupsOutput{SecurityGroups: []ec2types.SecurityGroup{{GroupId: aws.String("sg-good"), Tags: []ec2types.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-htd6bevg")}, {Key: aws.String("lvx-deploy:component"), Value: aws.String("project")}}}}}, nil
}
func TestIdentityCandidatesRequiresProjectOwnership(t *testing.T) {
	f := fakeIdentity{}
	got, err := identityCandidates(context.Background(), "prj-htd6bevg", f, f, f, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"iam_role\tlvx-prj-htd6bevg-shared-build", "unclassified_iam\tlvx-prj-htd6bevg-foreign", "secret\tarn:secret:good", "security_group\tsg-good"} {
		if _, ok := got[key]; !ok {
			t.Errorf("missing %q", key)
		}
	}
	if len(got) != 4 {
		t.Fatalf("unexpected findings: %v", got)
	}
}
