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
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

func TestIsTaggedResourceType_ScopedSubnetClassification(t *testing.T) {
	bareSubnet := []ec2types.Tag{
		{Key: aws.String("lvx-deploy:resource"), Value: aws.String("subnet")},
	}
	if isTaggedResourceType(bareSubnet, "subnet", "public") {
		t.Fatal("bare lvx-deploy:resource=subnet must not match scoped public query")
	}
	if isTaggedResourceType(bareSubnet, "subnet", "private") {
		t.Fatal("bare lvx-deploy:resource=subnet must not match scoped private query")
	}
	if !isTaggedResourceType(bareSubnet, "subnet", "") {
		t.Fatal("bare lvx-deploy:resource=subnet should match unscoped query")
	}

	scopedPrivate := []ec2types.Tag{
		{Key: aws.String("lvx-deploy:resource"), Value: aws.String("subnet")},
		{Key: aws.String("lvx-deploy:scope"), Value: aws.String("private")},
	}
	if !isTaggedResourceType(scopedPrivate, "subnet", "private") {
		t.Fatal("expected scope=private to match private query")
	}
	if isTaggedResourceType(scopedPrivate, "subnet", "public") {
		t.Fatal("scope=private must not match public query")
	}

	namedPrivate := []ec2types.Tag{
		{Key: aws.String("lvx-deploy:resource"), Value: aws.String("subnet")},
		{Key: aws.String("Name"), Value: aws.String(networkFoundationSubnetName("prj-test", "private", 1))},
	}
	if !isTaggedResourceType(namedPrivate, "subnet", "private") {
		t.Fatal("expected Name ...-private-N to match private query")
	}
	if isTaggedResourceType(namedPrivate, "subnet", "public") {
		t.Fatal("Name ...-private-N must not match public query")
	}

	namedPublic := []ec2types.Tag{
		{Key: aws.String("lvx-deploy:resource"), Value: aws.String("subnet")},
		{Key: aws.String("Name"), Value: aws.String(networkFoundationSubnetName("prj-test", "public", 0))},
	}
	if !isTaggedResourceType(namedPublic, "subnet", "public") {
		t.Fatal("expected Name ...-public-N to match public query")
	}
}

func TestSanitizeSubnetIDLists_PrivateWins(t *testing.T) {
	d := &Deployer{state: &NetworkDeploymentState{
		PublicSubnetIds:  []string{"subnet-public", "subnet-private", "subnet-public-2"},
		PrivateSubnetIds: []string{"subnet-private", "subnet-private-2"},
	}}
	d.sanitizeSubnetIDLists()
	if len(d.state.PublicSubnetIds) != 2 {
		t.Fatalf("public = %#v, want 2 entries", d.state.PublicSubnetIds)
	}
	for _, id := range d.state.PublicSubnetIds {
		if id == "subnet-private" {
			t.Fatal("private subnet ID must be removed from public list")
		}
	}
}
