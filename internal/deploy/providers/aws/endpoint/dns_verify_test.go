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
	"context"
	"errors"
	"testing"

	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types/state"
)

func TestHostnameResolvesToALB_CNAMEMatch(t *testing.T) {
	ok, err := hostnameResolvesToALB(
		context.Background(),
		"api.example.com",
		"alb.example.com",
		func(context.Context, string) (string, error) { return "alb.example.com.", nil },
		func(context.Context, string) ([]string, error) { return nil, errors.New("unused") },
	)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestHostnameResolvesToALB_Mismatch(t *testing.T) {
	ok, err := hostnameResolvesToALB(
		context.Background(),
		"api.example.com",
		"alb.example.com",
		func(context.Context, string) (string, error) { return "other.example.com.", nil },
		func(_ context.Context, host string) ([]string, error) {
			switch canonicalizeDNSName(host) {
			case "api.example.com", "other.example.com":
				return []string{"1.2.3.4"}, nil
			case "alb.example.com":
				return []string{"9.9.9.9"}, nil
			default:
				return nil, errors.New("nxdomain")
			}
		},
	)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if ok {
		t.Fatal("expected mismatch")
	}
}

func TestVerifyEndpointDNS_SoftStop(t *testing.T) {
	d := &Deployer{
		state: &EndpointDeploymentState{
			Hostname:        "api.example.com",
			LoadBalancerDNS: "alb.example.com",
		},
		lookupCNAMEFn: func(context.Context, string) (string, error) {
			return "", errors.New("nxdomain")
		},
		lookupHostFn: func(context.Context, string) ([]string, error) {
			return nil, errors.New("nxdomain")
		},
	}
	err := d.verifyEndpointDNS(context.Background())
	var waiting *deploymeta.EndpointWaiting
	if !errors.As(err, &waiting) {
		t.Fatalf("expected waiting, got %v", err)
	}
	if waiting.WaitingOn != state.EndpointWaitingOnEndpointDNS {
		t.Fatalf("waiting_on=%q", waiting.WaitingOn)
	}
	if d.state.DNSInstructions == nil || d.state.DNSInstructions.RecordValue != "alb.example.com" {
		t.Fatalf("instructions=%+v", d.state.DNSInstructions)
	}
}
