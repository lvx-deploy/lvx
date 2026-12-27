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
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

// LoadOperatorAWSConfig loads AWS credentials for operator-level actions (bootstrap, stack delete).
func LoadOperatorAWSConfig(ctx context.Context, profile, region string) (aws.Config, error) {
	return loadBootstrapAWSConfig(ctx, profile, region)
}

func loadBootstrapAWSConfig(ctx context.Context, profile, region string) (aws.Config, error) {
	loadOpts := []func(*config.LoadOptions) error{}
	if profile != "" {
		loadOpts = append(loadOpts, config.WithSharedConfigProfile(profile))
	}
	if region != "" {
		loadOpts = append(loadOpts, config.WithRegion(region))
	}
	cfg, err := config.LoadDefaultConfig(ctx, loadOpts...)
	if err != nil {
		return aws.Config{}, fmt.Errorf("failed to load AWS configuration: %w", err)
	}
	if strings.TrimSpace(cfg.Region) == "" {
		return aws.Config{}, fmt.Errorf("no AWS region resolved; set provider.aws.region in lvx-plan.yaml")
	}
	return cfg, nil
}

// ResolveAWSIdentity loads AWS credentials and resolves the caller via STS.
func ResolveAWSIdentity(ctx context.Context, profile, region string) (AWSIdentity, string, error) {
	cfg, err := loadBootstrapAWSConfig(ctx, profile, region)
	if err != nil {
		return AWSIdentity{}, "", err
	}

	creds, err := cfg.Credentials.Retrieve(ctx)
	if err != nil {
		return AWSIdentity{}, "", fmt.Errorf("no AWS credentials resolved: %w", err)
	}

	idOut, err := sts.NewFromConfig(cfg).GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return AWSIdentity{}, "", fmt.Errorf("sts:GetCallerIdentity failed: %w", err)
	}

	identity := AWSIdentity{
		AccountID: strings.TrimSpace(aws.ToString(idOut.Account)),
		CallerARN: strings.TrimSpace(aws.ToString(idOut.Arn)),
	}
	if identity.AccountID == "" {
		return AWSIdentity{}, "", errors.New("sts:GetCallerIdentity returned an empty account ID")
	}
	return identity, creds.Source, nil
}
