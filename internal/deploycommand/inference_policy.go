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
	"errors"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/inferencepolicy"
)

// PresentInferencePolicyBlockers writes every policy violation as one visual
// block and returns a DisplayedError so command-level error handling stays quiet.
func PresentInferencePolicyBlockers(presenter *clioutput.ConsolePresenter, err error) error {
	var policyErr *deploy.InferencePolicyError
	if !errors.As(err, &policyErr) {
		return err
	}
	var allMessages []clioutput.Message
	for _, violation := range policyErr.Violations {
		corrections := make(map[inferencepolicy.Reason]string, len(violation.Result.Reasons))
		for _, reason := range violation.Result.Reasons {
			corrections[reason] = violation.CorrectionCommand(reason)
		}
		messages := clioutput.InferencePolicyMessages(
			violation.Result,
			violation.Input,
			clioutput.InferencePolicyMessageContext{
				Component:   violation.ComponentLabel(),
				Corrections: corrections,
			},
		)
		allMessages = append(allMessages, messages...)
	}
	if err := presenter.MessageBlock(allMessages); err != nil {
		return err
	}
	return clioutput.Displayed(err)
}
