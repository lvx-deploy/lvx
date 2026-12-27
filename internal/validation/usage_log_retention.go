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
	"slices"
	"strconv"
	"strings"

	"lvx-deploy/internal/flags"
)

// usageLogRetentionDays are the CloudWatch Logs retention values accepted for
// usage logs. 0 ("never expire") is intentionally excluded.
var usageLogRetentionDays = []int{
	1, 3, 5, 7, 14, 30, 60, 90, 120, 150, 180,
	365, 400, 545, 731, 1096, 1827, 2192, 2557, 2922, 3288, 3653,
}

// UsageLogRetention validates the --usage-log-retention flag value.
func UsageLogRetention(days int) error {
	if slices.Contains(usageLogRetentionDays, days) {
		return nil
	}
	allowed := make([]string, len(usageLogRetentionDays))
	for i, d := range usageLogRetentionDays {
		allowed[i] = strconv.Itoa(d)
	}
	return fmt.Errorf("--%s %d is not a supported CloudWatch retention (allowed days: %s)",
		flags.ServiceUsageLogRetention, days, strings.Join(allowed, ", "))
}
