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

package cmd

import (
	"context"
	"errors"
	"sort"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/staginginstance"
	"lvx-deploy/internal/types"
)

func checkPlanCapacity(
	ctx context.Context,
	execPlan *planner.ExecutionPlan,
	project *types.Project,
	session *cloudbootstrap.AWSSession,
	sessionErr error,
	note func(string),
	report *instance.ReconcileReport,
) []ec2quota.FamilyResult {
	if !ec2quota.HasLaunchCapacityWork(execPlan) {
		return nil
	}
	if errors.Is(sessionErr, cloudbootstrap.ErrNotBootstrapped) {
		report.Infos = append(report.Infos, "vCPU quota check skipped because the project has not been bootstrapped. Run `lvx project bootstrap`.")
		return nil
	}
	if sessionErr != nil || session == nil {
		report.Warnings = append(report.Warnings, "vCPU quota check skipped because the AWS deploy role session could not be opened. Run `lvx preflight` for details.")
		return nil
	}
	if execPlan.Diff.Models.NeedsWorkerCreate {
		selection, err := staginginstance.Discover(ctx, session.Config, project)
		if err != nil {
			report.Warnings = append(report.Warnings, "vCPU quota check skipped because model staging worker availability could not be resolved: "+err.Error())
			return nil
		}
		project.ModelStagingWorkerType = selection.Candidate.InstanceType
		project.ModelStagingWorkerVCPUs = int(selection.Candidate.VCPUs)
		report.Infos = append(report.Infos, selection.Note())
	}

	in, _ := ec2quota.DemandFromExecutionPlan(execPlan, project, session.Region)
	clioutput.NoteQuotaFetches(note, session.Region)
	quotas, err := ec2quota.Evaluate(ctx, session.Config, in)
	if err != nil {
		report.Warnings = append(report.Warnings, "vCPU quota check skipped because regional quota or EC2 usage data could not be read. Run `lvx preflight` for details.")
		return nil
	}
	var incomplete []string
	for _, result := range quotas.Families {
		if result.Incomplete {
			incomplete = append(incomplete, result.Family.HeadlineName())
		}
	}
	if len(incomplete) > 0 {
		sort.Strings(incomplete)
		report.Warnings = append(report.Warnings, "vCPU quota check incomplete for "+strings.Join(incomplete, ", ")+". Quota or instance sizing data was unavailable.")
	}
	return ec2quota.ShortfallsFromReport(quotas)
}
