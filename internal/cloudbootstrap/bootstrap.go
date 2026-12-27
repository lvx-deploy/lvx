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

import (
	"errors"
	"fmt"
	"strings"

	"lvx-deploy/internal/cloudbootstrap/template"
	"lvx-deploy/internal/defaults"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

const (
	outputAutomationRoleARN         = "AutomationRoleArn"
	outputSessionRoleARN            = "SessionRoleArn"
	outputSessionInstanceProfileARN = "SessionInstanceProfileArn"
)

var (
	// BootstrapTemplateVersion identifies the embedded CloudFormation template.
	BootstrapTemplateVersion = template.IAMStackVersion

	// ErrBootstrapPrivileges indicates the bootstrap principal lacks CFN/IAM permissions.
	ErrBootstrapPrivileges = errors.New("insufficient AWS privileges for bootstrap")
	// ErrBootstrapDeletePrivileges indicates the operator principal lacks CFN delete permissions.
	ErrBootstrapDeletePrivileges = errors.New("insufficient AWS privileges for bootstrap stack deletion")
	// ErrAutomationRoleAssume indicates the automation role could not be assumed after bootstrap.
	ErrAutomationRoleAssume = errors.New("failed to assume LVX Deploy automation role")
)

// StackOutputs are CloudFormation outputs from the bootstrap IAM stack.
type StackOutputs struct {
	StackName                 string
	StackID                   string
	AutomationRoleARN         string
	SessionRoleARN            string
	SessionInstanceProfileARN string
}

// ApplyBootstrapMetadata writes bootstrap stack outputs into state provider.aws fields.
func ApplyBootstrapMetadata(stateProj state.Project, outputs StackOutputs, operatorRoleARNs []string) (state.Project, bool) {
	if stateProj.Provider.AWS == nil {
		stateProj.Provider.AWS = &state.ProviderAWS{}
	}
	awsProvider := stateProj.Provider.AWS
	operatorRoleARNs = NormalizeOperatorRoleARNs(operatorRoleARNs)

	before := bootstrapMetadataFromState(stateProj)
	awsProvider.BootstrapStackName = strings.TrimSpace(outputs.StackName)
	awsProvider.BootstrapTemplateVersion = BootstrapTemplateVersion
	awsProvider.AutomationRoleARN = strings.TrimSpace(outputs.AutomationRoleARN)
	awsProvider.OperatorRoleARNs = operatorRoleARNs
	awsProvider.SessionRoleARN = strings.TrimSpace(outputs.SessionRoleARN)
	awsProvider.SessionInstanceProfileARN = strings.TrimSpace(outputs.SessionInstanceProfileARN)

	after := bootstrapMetadataFromState(stateProj)
	return stateProj, before != after
}

func bootstrapMetadataFromState(stateProj state.Project) string {
	if stateProj.Provider.AWS == nil {
		return ""
	}
	p := stateProj.Provider.AWS
	roles := NormalizeOperatorRoleARNs(p.OperatorRoleARNs)
	return strings.Join([]string{
		p.BootstrapStackName,
		p.BootstrapTemplateVersion,
		p.AutomationRoleARN,
		strings.Join(roles, "|"),
		p.SessionRoleARN,
		p.SessionInstanceProfileARN,
	}, "\x1e")
}

// BootstrapStackName returns the deterministic CloudFormation stack name for a project.
func BootstrapStackName(projectID string) string {
	return "lvx-" + strings.TrimSpace(projectID) + "-bootstrap"
}

const (
	iamAutomationRoleNamePrefix = "LvxDeployAutomationRole-"
	iamSessionRoleNamePrefix    = "LvxDeploySessionRole-"
	iamSessionProfileNamePrefix = "LvxDeploySessionProfile-"
)

// AutomationRoleName returns the deterministic IAM role name operators assume for deploy/preflight.
func AutomationRoleName(projectID string) string {
	return iamAutomationRoleNamePrefix + strings.TrimSpace(projectID)
}

// SessionRoleName returns the deterministic EC2 session role name from bootstrap (SSM access).
func SessionRoleName(projectID string) string {
	return iamSessionRoleNamePrefix + strings.TrimSpace(projectID)
}

// SessionInstanceProfileName returns the deterministic session instance profile for SessionRoleName.
func SessionInstanceProfileName(projectID string) string {
	return iamSessionProfileNamePrefix + strings.TrimSpace(projectID)
}

// ParseStackOutputs extracts bootstrap outputs from a CloudFormation output map.
func ParseStackOutputs(stackName, stackID string, outputs map[string]string) (StackOutputs, error) {
	result := StackOutputs{
		StackName:                 strings.TrimSpace(stackName),
		StackID:                   strings.TrimSpace(stackID),
		AutomationRoleARN:         strings.TrimSpace(outputs[outputAutomationRoleARN]),
		SessionRoleARN:            strings.TrimSpace(outputs[outputSessionRoleARN]),
		SessionInstanceProfileARN: strings.TrimSpace(outputs[outputSessionInstanceProfileARN]),
	}
	if result.AutomationRoleARN == "" {
		return StackOutputs{}, fmt.Errorf("bootstrap stack missing %s output", outputAutomationRoleARN)
	}
	if result.SessionRoleARN == "" {
		return StackOutputs{}, fmt.Errorf("bootstrap stack missing %s output", outputSessionRoleARN)
	}
	if result.SessionInstanceProfileARN == "" {
		return StackOutputs{}, fmt.Errorf("bootstrap stack missing %s output", outputSessionInstanceProfileARN)
	}
	return result, nil
}

// AutomationSessionRolesDistinct reports whether automation and session role ARNs differ.
func AutomationSessionRolesDistinct(automationRoleARN, sessionRoleARN string) bool {
	automationRoleARN = strings.TrimSpace(automationRoleARN)
	sessionRoleARN = strings.TrimSpace(sessionRoleARN)
	return automationRoleARN != "" && sessionRoleARN != "" && automationRoleARN != sessionRoleARN
}

// ProjectBucketARN returns the expected project storage bucket ARN for IAM guardrail tests.
func ProjectBucketARN(accountID, region, projectID string) string {
	region = strings.ToLower(strings.TrimSpace(region))
	projectID = strings.ToLower(strings.TrimSpace(projectID))
	return fmt.Sprintf("arn:aws:s3:::"+defaults.AWSStorageBucketNameFmt, strings.TrimSpace(accountID), region, projectID)
}

// ValidateBootstrapPlan ensures plan fields required for stack deployment are present.
func ValidateBootstrapPlan(plan plantypes.Project) error {
	if plan.Provider.AWS == nil {
		return fmt.Errorf("no AWS provider configured in plan")
	}
	if strings.TrimSpace(plan.ID) == "" {
		return fmt.Errorf("project is not initialized")
	}
	if strings.TrimSpace(plan.Provider.AWS.Region) == "" {
		return fmt.Errorf("no AWS region configured in plan")
	}
	return nil
}
