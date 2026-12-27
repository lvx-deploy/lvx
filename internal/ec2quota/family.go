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

package ec2quota

import (
	"strings"

	"lvx-deploy/internal/awsconsole"
)

// Family is an On-Demand vCPU quota bucket for EC2 instance types.
type Family int

const (
	FamilyGVT Family = iota + 1
	FamilyP
	FamilyStandard
)

const (
	quotaCodeGVT      = "L-DB2E81BA"
	quotaCodeP        = "L-417A185B"
	quotaCodeStandard = "L-1216C47A"
)

// FamilyFromInstanceType maps an EC2 instance type to a quota family.
// The second return is false for types outside G/VT, P, and Standard buckets.
func FamilyFromInstanceType(instanceType string) (Family, bool) {
	prefix := instanceTypePrefix(instanceType)
	if prefix == "" {
		return 0, false
	}
	switch {
	case prefix == "g" || prefix == "vt":
		return FamilyGVT, true
	case prefix == "p":
		return FamilyP, true
	case isStandardPrefix(prefix):
		return FamilyStandard, true
	default:
		return 0, false
	}
}

func instanceTypePrefix(instanceType string) string {
	s := strings.ToLower(strings.TrimSpace(instanceType))
	var i int
	for i < len(s) && s[i] >= 'a' && s[i] <= 'z' {
		i++
	}
	return s[:i]
}

func isStandardPrefix(prefix string) bool {
	if len(prefix) != 1 {
		return false
	}
	switch prefix[0] {
	case 'a', 'c', 'd', 'h', 'i', 'm', 'r', 't', 'z':
		return true
	default:
		return false
	}
}

// HeadlineName is the short label used in the first line of a shortfall message.
func (f Family) HeadlineName() string {
	switch f {
	case FamilyGVT:
		return "G and VT"
	case FamilyP:
		return "P"
	case FamilyStandard:
		return "Standard"
	default:
		return ""
	}
}

// QuotaName is the Service Quotas display name for the family.
func (f Family) QuotaName() string {
	switch f {
	case FamilyGVT:
		return "Running On-Demand G and VT instances"
	case FamilyP:
		return "Running On-Demand P instances"
	case FamilyStandard:
		return "Running On-Demand Standard (A, C, D, H, I, M, R, T, Z) instances"
	default:
		return ""
	}
}

// QuotaCode is the stable Service Quotas code for the family.
func (f Family) QuotaCode() string {
	switch f {
	case FamilyGVT:
		return quotaCodeGVT
	case FamilyP:
		return quotaCodeP
	case FamilyStandard:
		return quotaCodeStandard
	default:
		return ""
	}
}

// EC2ServiceQuotasHomeURL is the regional EC2 quotas list when the instance type is unmapped.
func EC2ServiceQuotasHomeURL(region string) string {
	origin := awsconsole.Origin(region)
	if origin == "" {
		return ""
	}
	return origin + "/servicequotas/home/services/ec2/quotas"
}

// ConsoleURL returns the regional Service Quotas console page for this family's quota.
func ConsoleURL(region string, f Family) string {
	home := EC2ServiceQuotasHomeURL(region)
	code := f.QuotaCode()
	if home == "" || code == "" {
		return ""
	}
	return home + "/" + code
}
