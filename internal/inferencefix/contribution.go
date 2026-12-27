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

package inferencefix

import (
	"context"

	"lvx-deploy/internal/clioutput"
)

// Reconstruct a preview only from the Local entry. It remains available
// after the original project or worker diagnostics have been removed.
func (f Fix) draft() string {
	change := f.sharedChange()
	if f.Alternative != "" && !publicInstance.MatchString(f.Alternative) {
		change = "--instance-type <new instance type>"
	}
	symptom := startupSymptom(f.Failure)
	if symptom == "" {
		symptom = "The build reported " + f.symptom() + "."
	} else {
		symptom += " LVX Deploy could not classify the cause."
	}
	return clioutput.FormatImageContribution(clioutput.ImageContributionDraft{
		CLI: currentVersion(), Symptom: symptom, Runtime: runtimeLabel(f.Tag), Instance: instanceLabel(f.InstanceType), Change: change,
	})
}

func Preview(ctx context.Context, f Fix) error {
	return clioutput.FromContext(ctx).Write(f.draft())
}
