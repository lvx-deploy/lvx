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

const MaxRateLimitPerMin = 100_000 // sanity cap

func RateLimitPerMin(value int) error {
	if value == 0 {
		return nil // uses default or "not set"
	}

	if value < 1 {
		return fmt.Errorf("--%s must be at least 1", flags.KeyRateLimitPerMin)
	}

	if value > MaxRateLimitPerMin {
		return fmt.Errorf(
			"--%s exceeds maximum allowed value (%d)",
			flags.KeyRateLimitPerMin,
			MaxRateLimitPerMin,
		)
	}

	return nil
}
