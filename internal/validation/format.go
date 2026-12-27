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
	"strings"
)

// TruncateList formats a list of strings for display in error messages.
// If the list has more than maxItems, it shows the first maxItems followed by "...".
// If maxItems is not provided, defaults to 3.
func TruncateList(items []string, maxItems ...int) string {
	max := 3

	if len(maxItems) > 0 {
		max = maxItems[0]
	}

	if len(items) == 0 {
		return "none available"
	}

	if len(items) <= max {
		return strings.Join(items, " | ")
	}

	return fmt.Sprintf("%s, ...", strings.Join(items[:max], " | "))
}
