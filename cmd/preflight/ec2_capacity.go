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

package preflight

import (
	"context"
	"errors"
	"strings"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/ec2quota"

	"github.com/aws/aws-sdk-go-v2/aws"
)

type quotaEvaluator func(context.Context, aws.Config, ec2quota.DemandInput) (ec2quota.Report, error)

func defaultQuotaEvaluator(ctx context.Context, cfg aws.Config, in ec2quota.DemandInput) (ec2quota.Report, error) {
	return ec2quota.Evaluate(ctx, cfg, in)
}

func appendEC2CapacityJobs(jobs []preflightJob, pc preflightContext, report ec2quota.Report, evalErr error) []preflightJob {
	if !pc.NeedsEC2CapacityCheck {
		return jobs
	}
	if evalErr != nil {
		return append(jobs, preflightJob{
			group: preflightGroupEC2Capacity,
			name:  "On-Demand vCPU quota",
			fn: func(context.Context) PreflightResult {
				return quotaEvaluateSkipped(pc, evalErr)
			},
		})
	}
	for _, fam := range report.Families {
		if fam.Needed == 0 && !fam.Incomplete {
			continue
		}
		fam := fam
		jobs = append(jobs, preflightJob{
			group: preflightGroupEC2Capacity,
			name:  ec2quota.PreflightRowName(fam.Family),
			fn: func(context.Context) PreflightResult {
				return preflightResultFromFamily(fam)
			},
		})
	}
	return jobs
}

func preflightResultFromFamily(fam ec2quota.FamilyResult) PreflightResult {
	name := ec2quota.PreflightRowName(fam.Family)
	detail := ec2quota.PreflightRowDetail(fam)
	if fam.Incomplete {
		return warnWithFix(
			name,
			"could not read vCPUs for every instance type in this family",
			"Retry `lvx preflight` or confirm instance types in the plan; check Service Quotas in the AWS console if the issue persists",
		)
	}
	if fam.Short {
		return failWithFix(name, errors.New(detail), ec2quota.PreflightShortfallFix(fam))
	}
	return ok(name, detail)
}

func quotaEvaluateSkipped(pc preflightContext, err error) PreflightResult {
	detail := "On-Demand vCPU quota check was skipped: " + strings.TrimSpace(err.Error())
	fix := ""
	if awsapierr.HasCode(err, "AccessDenied") && !cloudbootstrap.BootstrapTemplateIsCurrent(pc.Binding) {
		fix = "Run `lvx project bootstrap` to update deploy/runtime IAM permissions for this project"
	}
	return warnWithFix("On-Demand vCPU quota", detail, fix)
}

// ec2CapacityPreflightResults formats EC2 capacity rows for tests.
func ec2CapacityPreflightResults(pc preflightContext, report ec2quota.Report, evalErr error) []PreflightResult {
	jobs := appendEC2CapacityJobs(nil, pc, report, evalErr)
	out := make([]PreflightResult, 0, len(jobs))
	for _, job := range jobs {
		r := job.fn(context.Background())
		r.Group = job.group
		out = append(out, r)
	}
	return out
}
