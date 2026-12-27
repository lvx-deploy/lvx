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
	"encoding/json"
	"fmt"
	"testing"

	"gopkg.in/yaml.v3"
)

const iamManagedPolicyMaxBytes = 6144

func TestIAMStackManagedPolicySizesWithinQuota(t *testing.T) {
	t.Parallel()

	vars := map[string]string{
		"AWS::AccountId": "123456789012",
		"ProjectID":      "prj-test1234",
		"AWSRegion":      "us-west-2",
	}

	docs, err := managedPolicyDocumentSizes(IAMStackYAML, vars)
	if err != nil {
		t.Fatalf("managedPolicyDocumentSizes: %v", err)
	}
	if len(docs) == 0 {
		t.Fatal("expected managed policy documents in bootstrap template")
	}

	for name, size := range docs {
		if size > iamManagedPolicyMaxBytes {
			t.Errorf("managed policy %q document is %d bytes; IAM quota is %d", name, size, iamManagedPolicyMaxBytes)
		}
	}
}

func managedPolicyDocumentSizes(templateYAML string, vars map[string]string) (map[string]int, error) {
	docs, err := ManagedPolicyDocuments(templateYAML, vars)
	if err != nil {
		return nil, err
	}
	sizes := make(map[string]int, len(docs))
	for name, policyYAML := range docs {
		size, err := iamPolicyDocumentJSONSize(policyYAML)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		sizes[name] = size
	}
	return sizes, nil
}

func iamPolicyDocumentJSONSize(policyYAML string) (int, error) {
	var doc any
	if err := yaml.Unmarshal([]byte(policyYAML), &doc); err != nil {
		return 0, fmt.Errorf("parse policy yaml: %w", err)
	}
	normalized, err := normalizeYAMLValue(doc)
	if err != nil {
		return 0, err
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return 0, fmt.Errorf("marshal policy json: %w", err)
	}
	// IAM counts URL-encoded policy document bytes; compact JSON is the standard check used in AWS docs/examples.
	return len(raw), nil
}

func normalizeYAMLValue(v any) (any, error) {
	switch typed := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, val := range typed {
			normalized, err := normalizeYAMLValue(val)
			if err != nil {
				return nil, err
			}
			out[key] = normalized
		}
		return out, nil
	case map[any]any:
		out := make(map[string]any, len(typed))
		for key, val := range typed {
			keyStr, ok := key.(string)
			if !ok {
				return nil, fmt.Errorf("unexpected non-string map key %T", key)
			}
			normalized, err := normalizeYAMLValue(val)
			if err != nil {
				return nil, err
			}
			out[keyStr] = normalized
		}
		return out, nil
	case []any:
		out := make([]any, len(typed))
		for i, val := range typed {
			normalized, err := normalizeYAMLValue(val)
			if err != nil {
				return nil, err
			}
			out[i] = normalized
		}
		return out, nil
	default:
		return typed, nil
	}
}
