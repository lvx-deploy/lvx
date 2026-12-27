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

package types

import "testing"

func TestImageStepContract(t *testing.T) {
	assertStepContract(t, "testdata/image_steps.golden", map[string]any{
		"orders": map[string][]string{"AWSImageDeleteStepOrder": AWSImageDeleteStepOrder},
		"labels": ImageStepDisplayName, "metadata": ImageStepMetadata,
		"update_labels": map[string]string{},
	})
}
