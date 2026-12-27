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
	"context"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

// AssumeAutomationRole assumes the project automation role and returns the assumed identity.
func AssumeAutomationRole(ctx context.Context, profile, region, automationRoleARN, sessionName string) (AWSIdentity, error) {
	automationRoleARN = strings.TrimSpace(automationRoleARN)
	if automationRoleARN == "" {
		return AWSIdentity{}, fmt.Errorf("%w: automation role ARN is empty", ErrAutomationRoleAssume)
	}
	if sessionName == "" {
		sessionName = "lvx-bootstrap"
	}

	cfg, err := loadBootstrapAWSConfig(ctx, profile, region)
	if err != nil {
		return AWSIdentity{}, err
	}

	assumedCfg, err := ConfigWithAutomationRole(ctx, cfg, automationRoleARN, sessionName)
	if err != nil {
		return AWSIdentity{}, err
	}

	identity, err := sts.NewFromConfig(assumedCfg).GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return AWSIdentity{}, fmt.Errorf("%w: sts:GetCallerIdentity after assume failed: %v", ErrAutomationRoleAssume, err)
	}

	accountID := strings.TrimSpace(aws.ToString(identity.Account))
	callerARN := strings.TrimSpace(aws.ToString(identity.Arn))
	if accountID == "" || callerARN == "" {
		return AWSIdentity{}, fmt.Errorf("%w: empty identity after assume", ErrAutomationRoleAssume)
	}
	return AWSIdentity{AccountID: accountID, CallerARN: callerARN}, nil
}

// ConfigWithAutomationRole returns a copy of baseCfg with credentials for automationRoleARN.
func ConfigWithAutomationRole(ctx context.Context, baseCfg aws.Config, automationRoleARN, sessionName string) (aws.Config, error) {
	automationRoleARN = strings.TrimSpace(automationRoleARN)
	if automationRoleARN == "" {
		return aws.Config{}, fmt.Errorf("%w: automation role ARN is empty", ErrAutomationRoleAssume)
	}
	if sessionName == "" {
		sessionName = "lvx-deploy"
	}

	stsClient := sts.NewFromConfig(baseCfg)
	provider := stscreds.NewAssumeRoleProvider(stsClient, automationRoleARN, func(o *stscreds.AssumeRoleOptions) {
		o.RoleSessionName = sessionName
	})
	if _, err := provider.Retrieve(ctx); err != nil {
		return aws.Config{}, fmt.Errorf("%w: %v", ErrAutomationRoleAssume, err)
	}

	cfg := baseCfg.Copy()
	cfg.Credentials = aws.NewCredentialsCache(provider)
	return cfg, nil
}

// AssumeAutomationRoleVerifier verifies deploy role assumption; injectable in tests.
type AssumeAutomationRoleVerifier func(ctx context.Context, profile, region, automationRoleARN string) (AWSIdentity, error)

// DefaultAssumeAutomationRoleVerifier is the production assume-role verifier.
func DefaultAssumeAutomationRoleVerifier(ctx context.Context, profile, region, automationRoleARN string) (AWSIdentity, error) {
	return AssumeAutomationRole(ctx, profile, region, automationRoleARN, "lvx-bootstrap-verify")
}
