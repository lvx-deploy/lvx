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

package defaults

import "testing"

func TestTaskLayoutKeys(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"ModelTaskPrefix", ModelTaskPrefix("mdl-1"), AWSControlPrefix + "tasks/model/mdl-1/"},
		{"ImageTaskPrefix", ImageTaskPrefix("img-1"), AWSControlPrefix + "tasks/image/img-1/"},
		{"ModelStagingProgressKey", ModelStagingProgressKey("mdl-1"), AWSControlPrefix + "tasks/model/mdl-1/progress.json"},
		{"ImageBuildTaskKey", ImageBuildTaskKey("img-1"), AWSControlPrefix + "tasks/image/img-1/build-task.json"},
		{"ModelManifestKey", ModelManifestKey("mdl-1"), "models/mdl-1/" + AWSControlPathPrefix + "/manifest.json"},
		{"ModelPrefix", ModelPrefix("mdl-1"), "models/mdl-1/"},
		{"ServiceAuthManifestKey", ServiceAuthManifestKey("srv-1"), AWSControlPrefix + "auth/srv-1.json"},
		{"LvxAuthBinaryKey", LvxAuthBinaryKey("amd64"), AWSControlPrefix + "binaries/lvx-auth-amd64"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Fatalf("got %q, want %q", tt.got, tt.want)
			}
		})
	}
}

func TestCloudWatchLogGroupsUseProductSlug(t *testing.T) {
	const projectID = "prj-test1234"
	if got := CloudWatchModelStagingLogGroup(projectID); got != "/lvx-deploy/prj-test1234/model-staging" {
		t.Fatalf("model staging log group = %q", got)
	}
	if got := CloudWatchImageBuildLogGroup(projectID); got != "/lvx-deploy/prj-test1234/image-build" {
		t.Fatalf("image build log group = %q", got)
	}
	if got := CloudWatchServiceLogGroup(projectID, "srv-1"); got != "/lvx-deploy/prj-test1234/service/srv-1" {
		t.Fatalf("service log group = %q", got)
	}
}
