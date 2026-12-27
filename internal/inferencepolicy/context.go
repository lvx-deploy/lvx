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

package inferencepolicy

import (
	"fmt"
	"lvx-deploy/internal/types/common"
)

// ValidateContext checks the explicit limit against a safely known model limit.
// Unknown limits are left to the runtime; a context limit does not guarantee fit.
func ValidateContext(source common.ModelSource, requested int) error {
	if requested < 0 {
		return fmt.Errorf("max model length must be zero or positive")
	}
	if source.HuggingFace != nil && source.HuggingFace.Config != nil {
		maximum := source.HuggingFace.Config.MaxModelLen
		if maximum < 0 {
			return fmt.Errorf("model metadata has an invalid context limit")
		}
		if maximum > 0 && requested > maximum {
			return fmt.Errorf("max model length %d exceeds the model's known context limit %d", requested, maximum)
		}
	}
	return nil
}
