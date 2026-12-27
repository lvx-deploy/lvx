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

import (
	"encoding/json"
	"fmt"
	"reflect"
)

// LifecyclePolicy returns the ECR policy used for project runtime caches.
func LifecyclePolicy() string {
	return fmt.Sprintf(`{"rules":[{"rulePriority":1,"description":"LVX Deploy runtime cache expiration","selection":{"tagStatus":"any","countType":"sinceImagePushed","countUnit":"days","countNumber":%d},"action":{"type":"expire"}}]}`, CacheRetentionDays)
}

// LifecyclePolicyMatches compares policy behavior while ignoring rule descriptions.
// Unknown fields and additional rules remain part of the comparison.
func LifecyclePolicyMatches(policy string) (bool, error) {
	var actual, expected map[string]any
	if err := json.Unmarshal([]byte(policy), &actual); err != nil {
		return false, fmt.Errorf("parse lifecycle policy: %w", err)
	}
	if err := json.Unmarshal([]byte(LifecyclePolicy()), &expected); err != nil {
		return false, err
	}
	stripDescriptions := func(doc map[string]any) {
		rules, _ := doc["rules"].([]any)
		for _, item := range rules {
			if rule, ok := item.(map[string]any); ok {
				delete(rule, "description")
			}
		}
	}
	stripDescriptions(actual)
	stripDescriptions(expected)
	return reflect.DeepEqual(actual, expected), nil
}
