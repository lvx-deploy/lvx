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
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/plan"
)

func writeDeployPlanPreview(
	presenter *clioutput.ConsolePresenter,
	formatter *plan.Formatter,
	withQuotaActivity bool,
	prefixNotes []string,
	load func(note func(string)) []ec2quota.FamilyResult,
) error {
	if withQuotaActivity || len(prefixNotes) > 0 {
		return plan.WriteWithQuotaFetch(clioutput.AsSession(presenter), formatter, func(note func(string)) []ec2quota.FamilyResult {
			for _, line := range prefixNotes {
				note(line)
			}
			if load == nil {
				return nil
			}
			return load(note)
		})
	}
	return presenter.Block(formatter.Format())
}
