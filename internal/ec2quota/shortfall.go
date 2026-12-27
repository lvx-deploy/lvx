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

package ec2quota

import (
	"context"
	"strings"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"

	"github.com/aws/aws-sdk-go-v2/aws"
)

// EvaluateShortfalls loads quotas and returns families where applied capacity is below deploy demand.
func EvaluateShortfalls(ctx context.Context, cfg aws.Config, exec *planner.ExecutionPlan, project *types.Project, region string) ([]FamilyResult, error) {
	in, ok := DemandFromExecutionPlan(exec, project, region)
	if !ok {
		return nil, nil
	}
	report, err := Evaluate(ctx, cfg, in)
	if err != nil {
		return nil, err
	}
	return ShortfallsFromReport(report), nil
}

// ShortfallsFromReport returns only families that are short on applied On-Demand vCPU quota.
func ShortfallsFromReport(report Report) []FamilyResult {
	var out []FamilyResult
	for _, fam := range report.Families {
		if fam.Short {
			out = append(out, fam)
		}
	}
	return out
}

// DeployBlockerMessage is a concise deploy-stop line (headline + console URL).
func DeployBlockerMessage(fam FamilyResult) string {
	msg := ShortfallHeadline(fam)
	if url := ConsoleURL(strings.TrimSpace(fam.Region), fam.Family); url != "" {
		msg = msg + "\n" + url
	}
	return msg
}
