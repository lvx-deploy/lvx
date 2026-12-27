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
	"github.com/aws/aws-sdk-go-v2/service/iam"
)

var (
	// ErrInvalidBootstrapPrincipal indicates the operator principal cannot trust the deploy role.
	ErrInvalidBootstrapPrincipal = errors.New("invalid bootstrap operator principal")
)

type iamGetRoleAPI interface {
	GetRole(ctx context.Context, params *iam.GetRoleInput, optFns ...func(*iam.Options)) (*iam.GetRoleOutput, error)
}

// BootstrapPrincipalResolver resolves IAM principals for the deploy role trust policy.
type BootstrapPrincipalResolver func(ctx context.Context, profile, region string, identity AWSIdentity, explicit []string) ([]string, error)

// ResolveBootstrapPrincipalARN returns a single stable IAM principal ARN (first entry).
func ResolveBootstrapPrincipalARN(ctx context.Context, cfg aws.Config, callerARN, explicit string) (string, error) {
	explicitList := []string{}
	if strings.TrimSpace(explicit) != "" {
		explicitList = []string{explicit}
	}
	roles, err := ResolveOperatorRoleARNs(ctx, cfg, callerARN, explicitList)
	if err != nil {
		return "", err
	}
	if len(roles) == 0 {
		return "", fmt.Errorf("%w: no operator role resolved", ErrInvalidBootstrapPrincipal)
	}
	return roles[0], nil
}

func normalizeBootstrapPrincipalARN(ctx context.Context, iamc iamGetRoleAPI, callerARN string) (string, error) {
	if callerARN == "" {
		return "", fmt.Errorf("%w: empty caller ARN", ErrInvalidBootstrapPrincipal)
	}
	if IsRootCallerARN(callerARN) {
		return "", ErrRootCredentials
	}
	if isIAMPrincipalARN(callerARN) {
		return callerARN, nil
	}
	roleName, ok := assumedRoleNameFromCallerARN(callerARN)
	if !ok {
		return "", fmt.Errorf("%w: unsupported caller ARN %q (expected IAM role, IAM user, or assumed-role session)", ErrInvalidBootstrapPrincipal, callerARN)
	}
	out, err := iamc.GetRole(ctx, &iam.GetRoleInput{RoleName: aws.String(roleName)})
	if err != nil {
		return "", fmt.Errorf("iam:GetRole(%s): %w", roleName, err)
	}
	roleARN := strings.TrimSpace(aws.ToString(out.Role.Arn))
	if roleARN == "" {
		return "", fmt.Errorf("%w: iam:GetRole(%s) returned an empty role ARN", ErrInvalidBootstrapPrincipal, roleName)
	}
	return roleARN, nil
}

// ValidateBootstrapPrincipalARN reports whether arn is a valid deploy-role trust principal.
func ValidateBootstrapPrincipalARN(arn string) error {
	return validateBootstrapPrincipalARN(arn)
}

func validateBootstrapPrincipalARN(arn string) error {
	arn = strings.TrimSpace(arn)
	if arn == "" {
		return fmt.Errorf("%w: operator role ARN is empty", ErrInvalidBootstrapPrincipal)
	}
	if IsRootCallerARN(arn) {
		return ErrRootCredentials
	}
	if strings.HasPrefix(arn, "arn:aws:sts:") {
		return fmt.Errorf("%w: use an IAM role ARN (arn:aws:iam::...:role/...), not an assumed-role session ARN", ErrInvalidBootstrapPrincipal)
	}
	if !isIAMPrincipalARN(arn) {
		return fmt.Errorf("%w: %q must be an IAM role or user ARN", ErrInvalidBootstrapPrincipal, arn)
	}
	return nil
}

func isIAMPrincipalARN(arn string) bool {
	if !strings.HasPrefix(arn, "arn:aws:iam::") {
		return false
	}
	if strings.HasSuffix(arn, ":root") {
		return false
	}
	return strings.Contains(arn, ":role/") || strings.Contains(arn, ":user/")
}

func assumedRoleNameFromCallerARN(arn string) (string, bool) {
	const marker = ":assumed-role/"
	idx := strings.Index(arn, marker)
	if idx < 0 {
		return "", false
	}
	rest := arn[idx+len(marker):]
	roleName, sessionName, ok := strings.Cut(rest, "/")
	if !ok || roleName == "" || sessionName == "" {
		return "", false
	}
	return roleName, true
}
