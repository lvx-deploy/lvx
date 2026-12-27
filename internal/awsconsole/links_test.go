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

package awsconsole

import "testing"

func TestAMI(t *testing.T) {
	for _, tc := range []struct{ region, id, want string }{
		{"us-west-2", "ami-0123456789abcdef0", "https://us-west-2.console.aws.amazon.com/ec2/home?region=us-west-2#ImageDetails:imageId=ami-0123456789abcdef0"},
		{" eu-west-1 ", " ami-123 ", "https://eu-west-1.console.aws.amazon.com/ec2/home?region=eu-west-1#ImageDetails:imageId=ami-123"},
		{"us-west-2", "ami-x;other=a/b#c&d", "https://us-west-2.console.aws.amazon.com/ec2/home?region=us-west-2#ImageDetails:imageId=ami-x%3Bother%3Da%2Fb%23c%26d"},
		{"us-west-2&other=x", "ami-123", ""},
		{"", "ami-123", ""},
		{"us-west-2", " \t", ""},
	} {
		if got := AMI(tc.region, tc.id); got != tc.want {
			t.Errorf("AMI(%q, %q) = %q, want %q", tc.region, tc.id, got, tc.want)
		}
	}
}

func TestAutoScalingGroup(t *testing.T) {
	for _, tc := range []struct{ region, name, want string }{
		{"us-east-1", "example-fleet", "https://us-east-1.console.aws.amazon.com/ec2/home?region=us-east-1#AutoScalingGroupDetails:id=example-fleet;view=details"},
		{"us-west-2", "lvx-prj-srv", "https://us-west-2.console.aws.amazon.com/ec2/home?region=us-west-2#AutoScalingGroupDetails:id=lvx-prj-srv;view=details"},
		{" eu-west-1 ", " old fleet/name?view=x#y;+& ", "https://eu-west-1.console.aws.amazon.com/ec2/home?region=eu-west-1#AutoScalingGroupDetails:id=old%20fleet%2Fname%3Fview%3Dx%23y%3B%2B%26;view=details"},
		{"us-west-2&other=x", "fleet", ""},
		{"", "fleet", ""},
		{"us-west-2", " \t", ""},
	} {
		if got := AutoScalingGroup(tc.region, tc.name); got != tc.want {
			t.Errorf("AutoScalingGroup(%q, %q) = %q, want %q", tc.region, tc.name, got, tc.want)
		}
	}
}

func TestOrigin(t *testing.T) {
	for _, tc := range []struct{ region, want string }{
		{" us-east-1 ", "https://us-east-1.console.aws.amazon.com"},
		{"cn-north-1", "https://cn-north-1.console.amazonaws.cn"},
		{"us-gov-west-1", "https://us-gov-west-1.console.amazonaws-us-gov.com"},
		{"eusc-de-east-1", "https://eusc-de-east-1.console.amazonaws-eusc.eu"},
		{"us-iso-east-1", ""},
		{"example.com/path", ""},
	} {
		if got := Origin(tc.region); got != tc.want {
			t.Errorf("Origin(%q) = %q, want %q", tc.region, got, tc.want)
		}
	}
}
