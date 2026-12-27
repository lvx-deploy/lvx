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

package cloudbootstrap

import "lvx-deploy/internal/types/state"

type bootstrapStateProviderSnippet struct {
	Provider struct {
		AWS bootstrapBindingAWS `yaml:"aws"`
	} `yaml:"provider"`
}

type bootstrapBindingAWS struct {
	Region                    string   `yaml:"region,omitempty"`
	AccountID                 string   `yaml:"account_id,omitempty"`
	BootstrapStackName        string   `yaml:"bootstrap_stack_name,omitempty"`
	BootstrapTemplateVersion  string   `yaml:"bootstrap_template_version,omitempty"`
	AutomationRoleARN         string   `yaml:"automation_role_arn,omitempty"`
	OperatorRoleARNs          []string `yaml:"operator_role_arns,omitempty"`
	SessionRoleARN            string   `yaml:"session_role_arn,omitempty"`
	SessionInstanceProfileARN string   `yaml:"session_instance_profile_arn,omitempty"`
}

// BootstrapStateProviderSnippet returns a lvx-state.yaml provider fragment for CLI diffs.
func BootstrapStateProviderSnippet(aws *state.ProviderAWS) bootstrapStateProviderSnippet {
	var snip bootstrapStateProviderSnippet
	if aws == nil {
		return snip
	}
	snip.Provider.AWS = bootstrapBindingAWS{
		Region:                    aws.Region,
		AccountID:                 aws.AccountID,
		BootstrapStackName:        aws.BootstrapStackName,
		BootstrapTemplateVersion:  aws.BootstrapTemplateVersion,
		AutomationRoleARN:         aws.AutomationRoleARN,
		OperatorRoleARNs:          append([]string(nil), aws.OperatorRoleARNs...),
		SessionRoleARN:            aws.SessionRoleARN,
		SessionInstanceProfileARN: aws.SessionInstanceProfileARN,
	}
	return snip
}
