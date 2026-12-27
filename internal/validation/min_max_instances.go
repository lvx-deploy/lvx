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

package validation

import (
	"fmt"
	"lvx-deploy/internal/flags"
)

// MinMaxInstances validates the values of --min-instances and --max-instances.
//
// Rules:
//   - min must be >= 0
//   - min must be <= max
func MinMaxInstances(min, max int) error {
	if min < 0 {
		return fmt.Errorf("--%s must be non-negative", flags.ServiceMinInstances)
	}
	if min > max {
		return fmt.Errorf("--%s cannot exceed --%s", flags.ServiceMinInstances, flags.ServiceMaxInstances)
	}

	return nil
}
