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

package runtimecache

import "strings"

// RepositoryFromImageURI extracts the ECR repository name from a cached pull-through image URI.
// Example: 123.dkr.ecr.us-west-2.amazonaws.com/lvx-deploy/prj-abc/rt/vllm/vllm-openai:tag
// → lvx-deploy/prj-abc/rt/vllm/vllm-openai
func RepositoryFromImageURI(uri string) string {
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return ""
	}
	const marker = ".amazonaws.com/"
	idx := strings.Index(uri, marker)
	if idx == -1 {
		return ""
	}
	path := uri[idx+len(marker):]
	if at := strings.Index(path, "@"); at != -1 {
		return path[:at]
	}
	if colon := strings.LastIndex(path, ":"); colon != -1 {
		return path[:colon]
	}
	return path
}
