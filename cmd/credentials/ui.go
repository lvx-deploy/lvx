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

package credentials

import (
	"os"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/types/plan"
)

func finishCredentialPlanChange(presenter *clioutput.ConsolePresenter, successCode, tokenEnv string, before, after any, successArgs ...any) {
	var continued []clioutput.Message
	if msg, ok := credentialEnvHintMessage(tokenEnv); ok {
		continued = append(continued, msg)
	}
	clioutput.PresentPlanMutationOutcome(presenter, clioutput.PlanMutationOutcome{
		Success:   clioutput.DefaultMessageRegistry.Get(successCode, successArgs...),
		Before:    before,
		After:     after,
		Messages:  continued,
		NextSteps: true,
	})
}

func credentialEnvHintMessage(tokenEnv string) (clioutput.Message, bool) {
	if tokenEnv == "" {
		return clioutput.Message{}, false
	}
	if strings.TrimSpace(os.Getenv(tokenEnv)) != "" {
		return clioutput.Message{}, false
	}
	placeholder := credentialExportPlaceholder(tokenEnv)
	return clioutput.DefaultMessageRegistry.Get(clioutput.InfoCredentialEnvHint, tokenEnv, tokenEnv, placeholder), true
}

func printEnvHint(presenter *clioutput.ConsolePresenter, tokenEnv string) {
	if msg, ok := credentialEnvHintMessage(tokenEnv); ok {
		_ = presenter.Message(msg)
	}
}

func credentialExportPlaceholder(tokenEnv string) string {
	switch tokenEnv {
	case plan.EnvVarDockerHubToken:
		return "<your-dockerhub-pat>"
	case plan.EnvVarHuggingFaceToken:
		return "<your-hf-token>"
	default:
		return "<your-token>"
	}
}
