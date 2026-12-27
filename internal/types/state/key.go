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

package state

type Key struct {
	Component `yaml:",inline" json:",inline"`

	Status KeyStatus `json:"status,omitempty" yaml:"status,omitempty"`

	AWS *KeyAWS `json:"aws,omitempty" yaml:"aws,omitempty"`
}

type KeyAWS struct {
	SecretARN      string            `json:"secret_arn" yaml:"secret_arn"`
	SecretRevision int64             `json:"secret_revision,omitempty" yaml:"secret_revision,omitempty"`
	DeployJournal  *AWSDeployJournal `json:"deploy_journal,omitempty" yaml:"deploy_journal,omitempty"`
}

type KeyStatus string

const (
	KeyStatusActive  KeyStatus = "ACTIVE"
	KeyStatusRevoked KeyStatus = "REVOKED"
	KeyStatusError   KeyStatus = "ERROR"
)
