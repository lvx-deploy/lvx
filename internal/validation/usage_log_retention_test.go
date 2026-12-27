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
	"strings"
	"testing"
)

func TestUsageLogRetention(t *testing.T) {
	for _, days := range []int{1, 7, 14, 30, 365, 3653} {
		if err := UsageLogRetention(days); err != nil {
			t.Errorf("UsageLogRetention(%d) = %v, want nil", days, err)
		}
	}
	for _, days := range []int{-1, 0, 2, 8, 15, 366, 5000} {
		err := UsageLogRetention(days)
		if err == nil {
			t.Errorf("UsageLogRetention(%d) = nil, want error", days)
			continue
		}
		if !strings.Contains(err.Error(), "usage-log-retention") || !strings.Contains(err.Error(), "allowed days") {
			t.Errorf("UsageLogRetention(%d) error lacks flag name or allowed values: %v", days, err)
		}
	}
}
