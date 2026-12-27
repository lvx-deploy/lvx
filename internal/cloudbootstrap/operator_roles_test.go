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

package cloudbootstrap

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	cfntypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
)

func TestOperatorRoleARNsEqual(t *testing.T) {
	t.Parallel()

	roleA := "arn:aws:iam::111:role/A"
	roleB := "arn:aws:iam::111:role/B"

	if !OperatorRoleARNsEqual([]string{roleA, roleB}, []string{roleB, roleA}) {
		t.Fatal("expected order-insensitive equality")
	}
	if OperatorRoleARNsEqual([]string{roleA}, []string{roleA, roleB}) {
		t.Fatal("expected different lengths to differ")
	}
}

func TestFormatAndParseOperatorRoleARNsParam(t *testing.T) {
	t.Parallel()

	roles := []string{
		"arn:aws:iam::111:role/A",
		"arn:aws:iam::111:role/B",
	}
	encoded := FormatOperatorRoleARNsParam(roles)
	got := ParseOperatorRoleARNsParam(encoded)
	if !OperatorRoleARNsEqual(got, roles) {
		t.Fatalf("round-trip = %v, want %v", got, roles)
	}
}

func TestBootstrapStackMatchesDesired(t *testing.T) {
	t.Parallel()

	projectID := "prj-test1234"
	roles := []string{"arn:aws:iam::111:role/Team"}
	desired := bootstrapStackParameters(projectID, "us-west-2", roles)

	current := cfntypes.Stack{
		Parameters: desired,
	}
	if !bootstrapStackMatchesDesired(current, desired) {
		t.Fatal("expected matching stack parameters")
	}

	incomplete := cfntypes.Stack{
		Parameters: []cfntypes.Parameter{
			{ParameterKey: aws.String("ProjectID"), ParameterValue: aws.String(projectID)},
			{ParameterKey: aws.String("AWSRegion"), ParameterValue: aws.String("us-west-2")},
			{ParameterKey: aws.String("BootstrapTemplateVersion"), ParameterValue: aws.String(BootstrapTemplateVersion)},
			{ParameterKey: aws.String("BootstrapPrincipalArn"), ParameterValue: aws.String(roles[0])},
		},
	}
	if bootstrapStackMatchesDesired(incomplete, desired) {
		t.Fatal("expected missing OperatorRoleArns to require an update")
	}
}

func TestOperatorAccessAllowed(t *testing.T) {
	t.Parallel()

	role := "arn:aws:iam::111:role/Team"
	if !OperatorAccessAllowed(role, []string{role}) {
		t.Fatal("expected access allowed")
	}
	if OperatorAccessAllowed("arn:aws:iam::111:role/Other", []string{role}) {
		t.Fatal("expected access denied")
	}
}
