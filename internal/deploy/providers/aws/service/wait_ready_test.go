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

package service

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

func TestFormatTargetHealthEntry(t *testing.T) {
	tests := []struct {
		name    string
		desc    elbtypes.TargetHealthDescription
		want    string
		wantRaw string
	}{
		{
			name: "initial registration",
			desc: elbtypes.TargetHealthDescription{
				Target: &elbtypes.TargetDescription{Id: aws.String("i-abc123")},
				TargetHealth: &elbtypes.TargetHealth{
					State:  elbtypes.TargetHealthStateEnumInitial,
					Reason: elbtypes.TargetHealthReasonEnumRegistrationInProgress,
				},
			},
			want:    "instance i-abc123: registering with load balancer",
			wantRaw: "i-abc123=initial (Elb.RegistrationInProgress)",
		},
		{
			name: "timeout while booting",
			desc: elbtypes.TargetHealthDescription{
				Target: &elbtypes.TargetDescription{Id: aws.String("i-boot01")},
				TargetHealth: &elbtypes.TargetHealth{
					State:  elbtypes.TargetHealthStateEnumUnhealthy,
					Reason: elbtypes.TargetHealthReasonEnumTimeout,
				},
			},
			want:    "instance i-boot01: health check timed out (still booting?)",
			wantRaw: "i-boot01=unhealthy (Target.Timeout)",
		},
		{
			name: "response code mismatch",
			desc: elbtypes.TargetHealthDescription{
				Target: &elbtypes.TargetDescription{Id: aws.String("i-boot01")},
				TargetHealth: &elbtypes.TargetHealth{
					State:  elbtypes.TargetHealthStateEnumUnhealthy,
					Reason: elbtypes.TargetHealthReasonEnumResponseCodeMismatch,
				},
			},
			want:    "instance i-boot01: health check returned non-2xx (inference not ready?)",
			wantRaw: "i-boot01=unhealthy (Target.ResponseCodeMismatch)",
		},
		{
			name: "failed health checks",
			desc: elbtypes.TargetHealthDescription{
				Target: &elbtypes.TargetDescription{Id: aws.String("i-boot01")},
				TargetHealth: &elbtypes.TargetHealth{
					State:  elbtypes.TargetHealthStateEnumUnhealthy,
					Reason: elbtypes.TargetHealthReasonEnumFailedHealthChecks,
				},
			},
			want:    "instance i-boot01: health checks pending",
			wantRaw: "i-boot01=unhealthy (Target.FailedHealthChecks)",
		},
		{
			name: "healthy",
			desc: elbtypes.TargetHealthDescription{
				Target: &elbtypes.TargetDescription{Id: aws.String("i-live01")},
				TargetHealth: &elbtypes.TargetHealth{
					State: elbtypes.TargetHealthStateEnumHealthy,
				},
			},
			want:    "instance i-live01: passing health checks",
			wantRaw: "i-live01=healthy",
		},
		{
			name: "unused not in use",
			desc: elbtypes.TargetHealthDescription{
				Target: &elbtypes.TargetDescription{Id: aws.String("i-orphan")},
				TargetHealth: &elbtypes.TargetHealth{
					State:  elbtypes.TargetHealthStateEnumUnused,
					Reason: elbtypes.TargetHealthReasonEnumNotInUse,
				},
			},
			want:    "instance i-orphan: not routed by load balancer",
			wantRaw: "i-orphan=unused (Target.NotInUse)",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, gotRaw := formatTargetHealthEntry(tc.desc)
			if got != tc.want {
				t.Fatalf("friendly=%q want %q", got, tc.want)
			}
			if gotRaw != tc.wantRaw {
				t.Fatalf("raw=%q want %q", gotRaw, tc.wantRaw)
			}
		})
	}
}

func TestFormatTargetHealthSummaries_Empty(t *testing.T) {
	friendly, raw := formatTargetHealthSummaries(nil)
	if friendly != "no instances registered yet" || raw != "no instances registered yet" {
		t.Fatalf("got friendly=%q raw=%q", friendly, raw)
	}
}

func TestSummarizeTargetHealthDescriptions_ExcludesDrainingPredecessor(t *testing.T) {
	descriptions := []elbtypes.TargetHealthDescription{
		{
			Target: &elbtypes.TargetDescription{Id: aws.String("i-old")},
			TargetHealth: &elbtypes.TargetHealth{
				State: elbtypes.TargetHealthStateEnumDraining,
			},
		},
		{
			Target: &elbtypes.TargetDescription{Id: aws.String("i-new")},
			TargetHealth: &elbtypes.TargetHealth{
				State:  elbtypes.TargetHealthStateEnumUnhealthy,
				Reason: elbtypes.TargetHealthReasonEnumFailedHealthChecks,
			},
		},
	}

	got := summarizeTargetHealthDescriptions(descriptions)
	if got.total != 1 || got.healthy != 0 || got.unhealthyFailedChecks != 1 {
		t.Fatalf("counts=%+v", got)
	}
	if len(got.instanceIDs) != 1 || got.instanceIDs[0] != "i-new" {
		t.Fatalf("instanceIDs=%v want [i-new]", got.instanceIDs)
	}
	if strings.Contains(got.summary, "i-old") || strings.Contains(got.rawSummary, "i-old") {
		t.Fatalf("draining predecessor leaked into active summary: friendly=%q raw=%q", got.summary, got.rawSummary)
	}
}

func TestSummarizeTargetHealthDescriptions_OnlyDraining(t *testing.T) {
	descriptions := []elbtypes.TargetHealthDescription{{
		Target: &elbtypes.TargetDescription{Id: aws.String("i-old")},
		TargetHealth: &elbtypes.TargetHealth{
			State: elbtypes.TargetHealthStateEnumDraining,
		},
	}}

	got := summarizeTargetHealthDescriptions(descriptions)
	if got.total != 0 || got.healthy != 0 || len(got.instanceIDs) != 0 {
		t.Fatalf("counts=%+v", got)
	}
	if got.summary != "previous target draining; waiting for replacement" {
		t.Fatalf("summary=%q", got.summary)
	}
	if got.rawSummary != "i-old=draining" {
		t.Fatalf("rawSummary=%q", got.rawSummary)
	}
}
