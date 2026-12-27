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

package command

import "lvx-deploy/internal/types/common"

// BlockingDependentCount returns plan items that refer to the delete target and are
// not already marked for deletion.
func BlockingDependentCount[T any](items []T, refers func(T) bool, onDeploy func(T) common.Action) int {
	blocked := 0
	for _, item := range items {
		if !refers(item) {
			continue
		}
		if onDeploy(item) == common.ActionDelete {
			continue
		}
		blocked++
	}
	return blocked
}
