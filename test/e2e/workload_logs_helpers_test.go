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

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"
)

var workloadDTypePattern = regexp.MustCompile(`(?i)\bdtype\s*[:=]\s*(?:torch\.)?(bfloat16|float16|float32|bf16|fp16|fp32)\b`)
var workloadFP8Pattern = regexp.MustCompile(`(?i)\bquantization\s*[:=]\s*['"]?(?:mistral_)?fp8\b`)

type workloadLogReview struct {
	Startup modelDiversityLogReview
	DTypes  []string
	FP8     bool
}

// reviewWorkloadOperationalLogs keeps raw logs and known request values in
// memory only. Startup markers must belong to the specified service instance.
func reviewWorkloadOperationalLogs(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, serviceID, instanceID string, since time.Time, privateValues []string) (workloadLogReview, error) {
	if runner == nil || validateLiveComponentID(common.ComponentKindService, serviceID) != nil || !workloadInstanceIDPattern.MatchString(instanceID) || since.IsZero() {
		return workloadLogReview{}, fmt.Errorf("operational review requires exact service and instance identities")
	}
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil {
		return workloadLogReview{}, fmt.Errorf("operational review requires a valid scope")
	}
	for _, value := range privateValues {
		if len(strings.TrimSpace(value)) < 8 {
			return workloadLogReview{}, fmt.Errorf("privacy evidence contains a value too short to review reliably")
		}
	}
	args := []string{"logs", "filter-log-events", "--log-group-name", defaults.CloudWatchServiceLogGroup(scope.ProjectID, serviceID), "--start-time", strconv.FormatInt(since.UnixMilli(), 10), "--max-items", "5000", "--output", "json"}
	args = append(args, base...)
	output, err := runner.Run(ctx, "aws", args...)
	if err != nil || len(output) > maxLiveInventoryOutputBytes {
		return workloadLogReview{}, fmt.Errorf("could not retrieve bounded operational logs")
	}
	var document struct {
		Events    []modelDiversityLogEvent `json:"events"`
		NextToken string                   `json:"nextToken"`
	}
	if json.Unmarshal(output, &document) != nil || document.Events == nil || document.NextToken != "" {
		return workloadLogReview{}, fmt.Errorf("operational log inventory was incomplete")
	}
	var instanceEvents []modelDiversityLogEvent
	dtypes := map[string]bool{}
	fp8 := false
	for _, event := range document.Events {
		if err := validateWorkloadLogPrivacy(event.Message, privateValues); err != nil {
			return workloadLogReview{}, err
		}
		if !strings.HasPrefix(event.LogStreamName, instanceID+"-") {
			continue
		}
		instanceEvents = append(instanceEvents, event)
		lower := strings.ToLower(event.Message)
		if strings.HasSuffix(event.LogStreamName, "-docker") && strings.Contains(lower, "initializ") && strings.Contains(lower, "engine") {
			fp8 = fp8 || workloadFP8Pattern.MatchString(event.Message)
			for _, match := range workloadDTypePattern.FindAllStringSubmatch(event.Message, -1) {
				value := strings.ToLower(match[1])
				switch value {
				case "fp16":
					value = "float16"
				case "bf16":
					value = "bfloat16"
				case "fp32":
					value = "float32"
				}
				dtypes[value] = true
			}
		}
	}
	review := workloadLogReview{Startup: reviewModelDiversityStartupLogEvents(instanceEvents), FP8: fp8}
	for value := range dtypes {
		review.DTypes = append(review.DTypes, value)
	}
	sort.Strings(review.DTypes)
	if !review.Startup.complete() {
		return review, fmt.Errorf("instance startup logs did not establish CUDA and healthy zero-restart startup")
	}
	return review, nil
}
