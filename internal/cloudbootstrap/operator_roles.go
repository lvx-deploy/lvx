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
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
)

// ResolveOperatorRoleARNs returns IAM principal ARNs for the deploy role trust policy.
// Explicit entries are validated and deduplicated. When explicit is empty the caller
// session is normalized to a stable IAM role or user ARN.
func ResolveOperatorRoleARNs(ctx context.Context, cfg aws.Config, callerARN string, explicit []string) ([]string, error) {
	if roles := NormalizeOperatorRoleARNs(explicit); len(roles) > 0 {
		for _, arn := range roles {
			if err := ValidateBootstrapPrincipalARN(arn); err != nil {
				return nil, err
			}
		}
		return roles, nil
	}
	one, err := normalizeBootstrapPrincipalARN(ctx, iam.NewFromConfig(cfg), strings.TrimSpace(callerARN))
	if err != nil {
		return nil, err
	}
	return []string{one}, nil
}

// NormalizeOperatorRoleARNs deduplicates and trims operator role ARNs while preserving order.
func NormalizeOperatorRoleARNs(roles []string) []string {
	seen := make(map[string]struct{}, len(roles))
	out := make([]string, 0, len(roles))
	for _, role := range roles {
		role = strings.TrimSpace(role)
		if role == "" {
			continue
		}
		if _, ok := seen[role]; ok {
			continue
		}
		seen[role] = struct{}{}
		out = append(out, role)
	}
	return out
}

// OperatorRoleARNsEqual reports whether two operator role lists match ignoring order.
func OperatorRoleARNsEqual(a, b []string) bool {
	a = append([]string(nil), NormalizeOperatorRoleARNs(a)...)
	b = append([]string(nil), NormalizeOperatorRoleARNs(b)...)
	sort.Strings(a)
	sort.Strings(b)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// FormatOperatorRoleARNsParam joins role ARNs for a CloudFormation CommaDelimitedList parameter.
func FormatOperatorRoleARNsParam(roles []string) string {
	return strings.Join(NormalizeOperatorRoleARNs(roles), ",")
}

// ParseOperatorRoleARNsParam splits a CloudFormation CommaDelimitedList parameter value.
func ParseOperatorRoleARNsParam(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	return NormalizeOperatorRoleARNs(parts)
}

// OperatorAccessAllowed reports whether principalARN is trusted by any operator role.
func OperatorAccessAllowed(principalARN string, trusted []string) bool {
	principalARN = strings.TrimSpace(principalARN)
	if principalARN == "" {
		return false
	}
	for _, role := range NormalizeOperatorRoleARNs(trusted) {
		if principalARN == role {
			return true
		}
	}
	return false
}
