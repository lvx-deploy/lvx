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

	"lvx-deploy/internal/types/plan"
)

// AvailableTokens records presence only; policy and output never receive values.
type AvailableTokens struct{ DockerHub, HuggingFace bool }

func TokensInEnvironment() AvailableTokens {
	return AvailableTokens{
		DockerHub:   strings.TrimSpace(os.Getenv(plan.EnvVarDockerHubToken)) != "",
		HuggingFace: strings.TrimSpace(os.Getenv(plan.EnvVarHuggingFaceToken)) != "",
	}
}
