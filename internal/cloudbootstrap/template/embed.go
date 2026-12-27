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

package template

import (
	_ "embed"
	"fmt"
	"strconv"

	"gopkg.in/yaml.v3"
)

// IAMStackYAML is the CloudFormation template for LVX Deploy AWS IAM bootstrap.
//
//go:embed aws-iam-bootstrap.yaml
var IAMStackYAML string

// IAMStackVersion is the version declared by the embedded template. Bump its
// BootstrapTemplateVersion default when existing stacks need a policy update.
var IAMStackVersion = mustIAMStackVersion(IAMStackYAML)

func mustIAMStackVersion(body string) string {
	var doc struct {
		Parameters struct {
			Version struct {
				Default string `yaml:"Default"`
			} `yaml:"BootstrapTemplateVersion"`
		} `yaml:"Parameters"`
	}
	if err := yaml.Unmarshal([]byte(body), &doc); err != nil {
		panic(fmt.Sprintf("invalid embedded bootstrap template: %v", err))
	}
	version := doc.Parameters.Version.Default
	n, err := strconv.Atoi(version)
	if err != nil || n < 1 || strconv.Itoa(n) != version {
		panic("embedded bootstrap template must declare a positive integer BootstrapTemplateVersion default")
	}
	return version
}
