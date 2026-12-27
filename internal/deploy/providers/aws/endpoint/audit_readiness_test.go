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

package endpoint

import (
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestBuildEndpointStepReadiness(t *testing.T) {
	ready := buildEndpointStepReadiness(ObservedEndpointState{
		ListenerRule: state.AWSDeployResource{ARN: "arn:rule"},
		URL:          "http://alb.example.com",
	}, types.Endpoint{}, true, false)

	if ready[types.StepAWSEndpointVerifyService] {
		t.Fatal("verify_service should always re-run")
	}
	if !ready[types.StepAWSEndpointListenerRuleCreate] {
		t.Fatal("expected listener rule create skipped when present")
	}
	if !ready[types.StepAWSEndpointURLRecord] {
		t.Fatal("expected url record skipped when present")
	}
	if !ready[types.StepAWSEndpointDeployComplete] {
		t.Fatal("expected deploy complete ready when rule+url present")
	}
}

func TestBuildEndpointStepReadiness_HTTPRuleWithoutPersistedURL(t *testing.T) {
	ready := buildEndpointStepReadiness(ObservedEndpointState{
		ListenerRule: state.AWSDeployResource{ARN: "arn:rule"},
	}, types.Endpoint{}, false, false)

	if ready[types.StepAWSEndpointURLRecord] {
		t.Fatal("url record must run when URL was never persisted")
	}
	if ready[types.StepAWSEndpointDeployComplete] {
		t.Fatal("deploy complete should wait for url record")
	}
}

func TestBuildEndpointStepReadiness_ListenerRuleTargetDriftNeedsCreate(t *testing.T) {
	ready := buildEndpointStepReadiness(ObservedEndpointState{
		ListenerRule: state.AWSDeployResource{ARN: "arn:rule"},
		URL:          "http://alb.example.com",
	}, types.Endpoint{}, true, true)

	if !ready[types.StepAWSEndpointListenerRuleCreate] {
		t.Fatal("listener rule create should skip when rule exists on current edge")
	}
	if ready[types.StepAWSEndpointListenerRuleRetarget] {
		t.Fatal("listener rule target drift must re-run retarget step")
	}
}

func TestBuildEndpointStepReadiness_HTTPSStaleRuleNeedsCreate(t *testing.T) {
	ready := buildEndpointStepReadiness(ObservedEndpointState{
		ListenerRule:      state.AWSDeployResource{ARN: "arn:stale-rule"},
		CertificateARN:    "arn:cert",
		CertificateStatus: "ISSUED",
		HTTPSListenerARN:  "arn:listener-new",
	}, types.Endpoint{Plan: types.EndpointConfig{Hostname: "api.example.com"}}, false, false)

	if ready[types.StepAWSEndpointListenerRuleCreate] {
		t.Fatal("stale HTTPS routing must re-run listener rule create")
	}
}

func TestBuildEndpointStepReadiness_HTTPS(t *testing.T) {
	ready := buildEndpointStepReadiness(ObservedEndpointState{
		CertificateARN:    "arn:cert",
		CertificateStatus: "PENDING_VALIDATION",
	}, types.Endpoint{Plan: types.EndpointConfig{Hostname: "api.example.com"}}, false, false)

	if !ready[types.StepAWSEndpointCertificateRequest] {
		t.Fatal("certificate request should skip when ARN present")
	}
	if ready[types.StepAWSEndpointCertificateWaitValidation] {
		t.Fatal("wait validation must re-run until ISSUED")
	}
	if ready[types.StepAWSEndpointDNSVerify] {
		t.Fatal("dns verify should not skip until DNS matches")
	}
}

func TestEndpointHTTPURL(t *testing.T) {
	if got := endpointHTTPURL("alb.example.com", "/"); got != "http://alb.example.com" {
		t.Fatalf("root url=%q", got)
	}
	if got := endpointHTTPURL("alb.example.com", "/embeddings"); got != "http://alb.example.com/embeddings" {
		t.Fatalf("path url=%q", got)
	}
}

func TestEndpointHTTPSURL(t *testing.T) {
	if got := endpointHTTPSURL("api.example.com", "/"); got != "https://api.example.com" {
		t.Fatalf("root https=%q", got)
	}
	if got := endpointHTTPSURL("api.example.com", "/v1"); got != "https://api.example.com/v1" {
		t.Fatalf("path https=%q", got)
	}
}

func TestVerifyService_AllowsCustomHostname(t *testing.T) {
	d := &Deployer{
		endpoint: types.Endpoint{
			ID: "ept-1",
			Plan: types.EndpointConfig{
				Hostname:  "api.example.com",
				ServiceID: "srv-1",
			},
		},
		service: types.Service{
			ID:    "srv-1",
			State: types.ServiceState{Status: state.ServiceStatusActive},
		},
		state: &EndpointDeploymentState{HTTPListenerARN: "arn:listener", TargetGroupARN: "arn:tg"},
	}
	if err := d.verifyService(nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
