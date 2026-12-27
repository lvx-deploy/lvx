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
	"strings"

	"lvx-deploy/internal/defaults"
	plantypes "lvx-deploy/internal/types/plan"

	"github.com/aws/aws-sdk-go-v2/aws"
)

func e2eStubDeployConfig(plan plantypes.Project) (aws.Config, bool) {
	if !defaults.E2EStubAWSEnabled() {
		return aws.Config{}, false
	}
	region := "us-east-1"
	if plan.Provider.AWS != nil {
		if r := strings.TrimSpace(plan.Provider.AWS.Region); r != "" {
			region = r
		}
	}
	return aws.Config{Region: region}, true
}
