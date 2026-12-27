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
	"strings"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

// EndpointAuditResult is the AWS reality snapshot used to decide which endpoint
// deployment steps to run vs skip.
type EndpointAuditResult struct {
	Observed      ObservedEndpointState
	StepReadiness map[string]bool
}

// ObservedEndpointState represents the live AWS state of an endpoint's resources.
type ObservedEndpointState struct {
	ListenerRule      state.AWSDeployResource
	URL               string
	CertificateARN    string
	CertificateStatus string
	HTTPSListenerARN  string
	DNSMatches        bool
}

func (d *Deployer) auditEndpoint(ctx context.Context) (*EndpointAuditResult, error) {
	if d.auditEndpointFn != nil {
		return d.auditEndpointFn(ctx)
	}

	d.hydrateEndpointStateFromJournal(d.endpoint.State)
	d.reconcileEndpointRoutingAgainstNetwork()
	if err := d.discoverEndpointListenerRule(ctx); err != nil {
		return nil, err
	}
	if err := d.reconcileEndpointStateAgainstAWS(ctx); err != nil {
		return nil, err
	}

	hostname := strings.TrimSpace(d.state.Hostname)
	if hostname == "" {
		hostname = strings.TrimSpace(d.endpoint.Plan.Hostname)
	}

	observed := ObservedEndpointState{
		ListenerRule:      state.AWSDeployResource{ARN: d.state.ListenerRuleARN},
		URL:               d.state.URL,
		CertificateARN:    d.state.CertificateARN,
		CertificateStatus: d.state.CertificateStatus,
		HTTPSListenerARN:  d.state.ListenerHTTPSARN,
	}

	if hostname != "" {
		if c, ok := d.findNetworkCertificate(hostname); ok {
			if observed.CertificateARN == "" {
				observed.CertificateARN = c.ARN
				d.state.CertificateARN = c.ARN
			}
			if observed.CertificateStatus == "" {
				observed.CertificateStatus = c.Status
				d.state.CertificateStatus = c.Status
			}
		}
		if observed.HTTPSListenerARN == "" && d.networkRef != nil && d.networkRef.State.AWSDeployJournal() != nil {
			if r, ok := d.networkRef.State.AWSDeployJournal().Resources[types.ResourceKeyListenerHTTPS]; ok {
				observed.HTTPSListenerARN = r.ARN
				d.state.ListenerHTTPSARN = r.ARN
			}
		}
		if d.state.LoadBalancerDNS != "" {
			ok, _ := hostnameResolvesToALB(ctx, hostname, d.state.LoadBalancerDNS, d.lookupCNAMEFn, d.lookupHostFn)
			observed.DNSMatches = ok
		}
		if observed.URL == "" && hostname != "" && observed.DNSMatches {
			observed.URL = endpointHTTPSURL(hostname, d.state.PathPrefix)
			d.state.URL = observed.URL
		}
	}

	edgeRoutingCurrent := d.edgeRoutingCurrentAfterReconcile()
	httpRoutingCurrent := d.httpRoutingCurrentAfterReconcile()
	listenerRuleTargetDrift := edgeRoutingCurrent &&
		strings.TrimSpace(observed.ListenerRule.ARN) != "" &&
		!httpRoutingCurrent

	return &EndpointAuditResult{
		Observed:      observed,
		StepReadiness: buildEndpointStepReadiness(observed, d.endpoint, edgeRoutingCurrent, listenerRuleTargetDrift),
	}, nil
}

func (d *Deployer) hydrateEndpointStateFromJournal(endpointState state.Endpoint) {
	if endpointState.AWS == nil {
		return
	}
	aws := endpointState.AWS
	if aws.ListenerRuleARN != "" {
		d.state.ListenerRuleARN = aws.ListenerRuleARN
	}
	if aws.ListenerARN != "" && d.state.ListenerARN == "" {
		d.state.ListenerARN = aws.ListenerARN
	}
	if aws.TargetGroupARN != "" && d.state.TargetGroupARN == "" {
		d.state.TargetGroupARN = aws.TargetGroupARN
	}
	if aws.CertificateARN != "" {
		d.state.CertificateARN = aws.CertificateARN
	}
	if aws.Hostname != "" && d.state.Hostname == "" {
		d.state.Hostname = aws.Hostname
	}
	if aws.URL != "" {
		d.state.URL = aws.URL
	}
	if aws.PathPrefix != "" {
		d.state.PathPrefix = aws.PathPrefix
	}
	if aws.TargetHostname != "" && d.state.LoadBalancerDNS == "" {
		d.state.LoadBalancerDNS = aws.TargetHostname
	}

	if aws.DeployJournal == nil || aws.DeployJournal.Resources == nil {
		return
	}
	res := aws.DeployJournal.Resources
	if r, ok := res[types.ResourceKeyEndpointListenerRule]; ok && d.state.ListenerRuleARN == "" {
		d.state.ListenerRuleARN = r.ARN
	}
	if r, ok := res[types.ResourceKeyEndpointListener]; ok && d.state.ListenerARN == "" {
		d.state.ListenerARN = r.ARN
	}
	if r, ok := res[types.ResourceKeyEndpointTargetGroup]; ok && d.state.TargetGroupARN == "" {
		d.state.TargetGroupARN = r.ARN
	}
	if r, ok := res[types.ResourceKeyEndpointCertificate]; ok && d.state.CertificateARN == "" {
		d.state.CertificateARN = r.ARN
	}
}
