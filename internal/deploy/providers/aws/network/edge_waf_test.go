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

package network

import (
	"testing"

	"lvx-deploy/internal/types/state"
)

func TestWebACLRateLimitFromRules(t *testing.T) {
	t.Parallel()

	rules := edgeWAFRuleSet(2000)
	if got := webACLRateLimitFromRules(rules); got != 2000 {
		t.Fatalf("rate = %d, want 2000", got)
	}
}

func TestEdgeWAFReconcileReady(t *testing.T) {
	t.Parallel()

	expected := ExpectedTopology{}
	expected.WAF.Required = true
	expected.WAF.RateLimitPerFiveMin = 2000

	observed := ObservedNetworkState{
		EdgeWAF:                    state.AWSDeployResource{ARN: "arn:waf"},
		EdgeWAFManagedAssociated:   true,
		EdgeWAFRateLimitPerFiveMin: 2000,
	}
	if !edgeWAFReconcileReady(expected, observed) {
		t.Fatal("expected reconcile ready")
	}

	observed.EdgeWAFRateLimitPerFiveMin = 1000
	if edgeWAFReconcileReady(expected, observed) {
		t.Fatal("expected not ready when rate mismatches")
	}

	expected.WAF.Required = false
	observed = ObservedNetworkState{}
	if !edgeWAFReconcileReady(expected, observed) {
		t.Fatal("expected ready when WAF not required and none present")
	}
}

func TestWebACLIDFromARN(t *testing.T) {
	t.Parallel()
	arn := "arn:aws:wafv2:us-east-1:123456789012:regional/webacl/lvx-prj-test-edge-waf/abcd-1234"
	if got := webACLIDFromARN(arn); got != "abcd-1234" {
		t.Fatalf("id = %q", got)
	}
	if webACLIDFromARN("") != "" {
		t.Fatal("expected empty id for empty arn")
	}
}

func TestObservedWAFChatBodyPolicy(t *testing.T) {
	strict := edgeWAFRuleSet(2000)
	if got := observedWAFPolicy(strict); got != "strict" {
		t.Fatalf("strict policy = %q", got)
	}
	count := edgeWAFRuleSet(2000, "count")
	if got := observedWAFPolicy(count); got != "count" {
		t.Fatalf("count policy = %q", got)
	}
	count[2].Statement.AndStatement.Statements[1].NotStatement.Statement.AndStatement.Statements[0].ByteMatchStatement.SearchString = []byte("GET")
	if got := observedWAFPolicy(count); got != "unknown" {
		t.Fatalf("changed method policy = %q", got)
	}
	count = edgeWAFRuleSet(2000, "count")
	count[2].Statement.AndStatement.Statements[1].NotStatement.Statement.AndStatement.Statements[1].ByteMatchStatement.SearchString = []byte("/other/v1/chat/completions")
	if got := observedWAFPolicy(count); got != "unknown" {
		t.Fatalf("changed route policy = %q", got)
	}
	if got := observedWAFPolicy(count[:2]); got != "unknown" {
		t.Fatalf("missing guard policy = %q", got)
	}
}

func TestWAFPolicyReadinessRequiresObservedPolicy(t *testing.T) {
	expected := ExpectedTopology{}
	expected.WAF.Required = true
	expected.WAF.RateLimitPerFiveMin = 2000
	expected.WAF.ChatBodySizePolicy = "count"
	observed := ObservedNetworkState{EdgeWAF: state.AWSDeployResource{ARN: "arn:waf"}, EdgeWAFManagedAssociated: true, EdgeWAFRateLimitPerFiveMin: 2000, EdgeWAFChatBodySizePolicy: "strict"}
	if edgeWAFReconcileReady(expected, observed) {
		t.Fatal("strict ACL must not satisfy count intent")
	}
	observed.EdgeWAFChatBodySizePolicy = "count"
	if !edgeWAFReconcileReady(expected, observed) {
		t.Fatal("matching ACL should be ready")
	}
	observed.EdgeWAFChatBodySizePolicy = "unknown"
	if edgeWAFReconcileReady(expected, observed) {
		t.Fatal("unknown ACL must not be ready")
	}
}
