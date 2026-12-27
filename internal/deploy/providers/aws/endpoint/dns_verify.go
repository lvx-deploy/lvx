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
	"fmt"
	"net"
	"strings"

	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types/state"
)

func (d *Deployer) verifyEndpointDNS(ctx context.Context) error {
	hostname := d.state.Hostname
	albDNS := strings.TrimSpace(d.state.LoadBalancerDNS)
	if hostname == "" {
		return fmt.Errorf("hostname is required for endpoint DNS verification")
	}
	if albDNS == "" {
		return fmt.Errorf("load balancer DNS name is required for endpoint DNS verification")
	}

	ok, err := hostnameResolvesToALB(ctx, hostname, albDNS, d.lookupCNAMEFn, d.lookupHostFn)
	if err != nil {
		// Transient resolver errors should not hard-fail; treat as still waiting.
		ok = false
	}
	if ok {
		d.state.WaitingOn = ""
		d.state.DNSInstructions = nil
		return nil
	}

	d.state.WaitingOn = state.EndpointWaitingOnEndpointDNS
	d.state.DNSInstructions = &deploymeta.EndpointDNSInstructions{
		Kind:        string(state.EndpointWaitingOnEndpointDNS),
		Hostname:    hostname,
		RecordType:  "CNAME",
		RecordName:  deploymeta.NormalizeDNSRecordField(hostname),
		RecordValue: deploymeta.NormalizeDNSRecordField(canonicalizeDNSName(albDNS)),
		Message:     "Point your hostname at the load balancer DNS name, then re-run lvx deploy",
	}
	return &deploymeta.EndpointWaiting{
		WaitingOn: state.EndpointWaitingOnEndpointDNS,
		Message:   "waiting for endpoint DNS to resolve to the load balancer",
	}
}

func hostnameResolvesToALB(
	ctx context.Context,
	hostname, albDNS string,
	lookupCNAME func(context.Context, string) (string, error),
	lookupHost func(context.Context, string) ([]string, error),
) (bool, error) {
	want := canonicalizeDNSName(albDNS)
	host := canonicalizeDNSName(hostname)

	if lookupCNAME == nil {
		lookupCNAME = defaultLookupCNAME
	}
	if lookupHost == nil {
		lookupHost = defaultLookupHost
	}

	if cname, err := lookupCNAME(ctx, host); err == nil {
		if dnsNamesEqual(cname, want) {
			return true, nil
		}
		// Follow one more hop when the CNAME points elsewhere.
		if next, err2 := lookupCNAME(ctx, canonicalizeDNSName(cname)); err2 == nil && dnsNamesEqual(next, want) {
			return true, nil
		}
	}

	hosts, err := lookupHost(ctx, host)
	if err != nil {
		return false, err
	}
	albHosts, albErr := lookupHost(ctx, want)
	if albErr != nil {
		// Fall back to string compare of returned names only.
		for _, h := range hosts {
			if dnsNamesEqual(h, want) {
				return true, nil
			}
		}
		return false, nil
	}

	albSet := make(map[string]struct{}, len(albHosts))
	for _, ip := range albHosts {
		albSet[ip] = struct{}{}
	}
	for _, ip := range hosts {
		if _, ok := albSet[ip]; ok {
			return true, nil
		}
		if dnsNamesEqual(ip, want) {
			return true, nil
		}
	}
	return false, nil
}

func defaultLookupCNAME(ctx context.Context, host string) (string, error) {
	resolver := net.DefaultResolver
	return resolver.LookupCNAME(ctx, host)
}

func defaultLookupHost(ctx context.Context, host string) ([]string, error) {
	resolver := net.DefaultResolver
	return resolver.LookupHost(ctx, host)
}

func canonicalizeDNSName(name string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
}

func dnsNamesEqual(a, b string) bool {
	return canonicalizeDNSName(a) == canonicalizeDNSName(b)
}
