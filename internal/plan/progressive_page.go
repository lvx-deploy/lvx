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

package plan

import (
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types/state"
)

// ChecksQuota reports whether plan output will call AWS for On-Demand vCPU quotas.
// Local plans with nothing to launch, and projects that are not bootstrapped, skip the round trip.
func ChecksQuota(exec *planner.ExecutionPlan, statePrj state.Project) bool {
	if exec == nil || !ec2quota.HasLaunchCapacityWork(exec) {
		return false
	}
	_, err := cloudbootstrap.EnsureBootstrapped(statePrj)
	return err == nil
}

// WriteWithQuotaFetch prints the compact header, optional muted quota activity, then the plan body.
// load may attach shortfalls via formatter.WithQuotaShortfalls before Format runs inside Finish.
func WriteWithQuotaFetch(session clioutput.Session, formatter *Formatter, load func(note func(string)) []ec2quota.FamilyResult) error {
	page := clioutput.NewCompactPage(session)
	if err := page.Start(formatter.Header()); err != nil {
		return err
	}
	formatter.WithOmitHeader()
	var shorts []ec2quota.FamilyResult
	if load != nil {
		shorts = load(page.Note)
	}
	if len(shorts) > 0 {
		formatter.WithQuotaShortfalls(shorts)
	}
	return page.Finish(formatter.Format())
}
