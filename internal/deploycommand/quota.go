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

package deploycommand

import (
	"context"
	"strings"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/deploy/inflight"
	awsprovider "lvx-deploy/internal/deploy/providers/aws"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/plan"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func quotaShortfallsForDeploy(
	ctx context.Context,
	o *deploy.Orchestrator,
	statePrj state.Project,
	execPlan *planner.ExecutionPlan,
	note func(string),
) []ec2quota.FamilyResult {
	if execPlan == nil || o == nil || o.Project == nil || !plan.ChecksQuota(execPlan, statePrj) {
		return nil
	}
	cfg, region, ok := deployAWSConfig(o)
	if !ok {
		return nil
	}
	if note != nil {
		clioutput.NoteQuotaFetches(note, region)
	}
	shortfalls, err := ec2quota.EvaluateShortfalls(ctx, cfg, execPlan, o.Project, region)
	if err != nil {
		return nil
	}
	return shortfalls
}

// shouldCheckQuotaForDeploy reports whether this deploy session can add new
// On-Demand capacity. A resume session only reconciles and watches resources
// that are already in flight; re-evaluating the original CREATE diff would add
// that capacity to the same instances now reported by AWS as regional usage.
func shouldCheckQuotaForDeploy(session deploySession, execPlan *planner.ExecutionPlan, statePrj state.Project) bool {
	return session.Kind != inflight.SessionResume && plan.ChecksQuota(execPlan, statePrj)
}

func deployAWSConfig(o *deploy.Orchestrator) (awssdk.Config, string, bool) {
	if o == nil {
		return awssdk.Config{}, "", false
	}
	provider, ok := o.Providers[common.ProviderAWS]
	if !ok {
		return awssdk.Config{}, "", false
	}
	awsProv, ok := provider.(*awsprovider.Provider)
	if !ok {
		return awssdk.Config{}, "", false
	}
	cfg, ok := awsProv.Config().(awssdk.Config)
	if !ok {
		return awssdk.Config{}, "", false
	}
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		return awssdk.Config{}, "", false
	}
	return cfg, region, true
}
