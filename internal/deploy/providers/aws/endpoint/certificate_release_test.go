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
	"testing"
	"time"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

func TestReleaseCertificate_NoopWhenNotFlagged(t *testing.T) {
	acmClient := &fakeACMClient{}
	d := &Deployer{
		provider: fakeEndpointProvider{acm: acmClient},
		state: &EndpointDeploymentState{
			ReleaseCertificate: false,
			CertificateARN:     "arn:cert",
			Hostname:           "api.example.com",
		},
	}
	if err := d.releaseCertificate(context.Background()); err != nil {
		t.Fatalf("release: %v", err)
	}
	if acmClient.deleteN != 0 {
		t.Fatalf("deleteN=%d", acmClient.deleteN)
	}
}

func TestReleaseCertificate_LastUserDeletesListenerAndClearsEdge(t *testing.T) {
	acmClient := &fakeACMClient{}
	elb := &fakeHTTPSListenerClient{
		certEntries: []fakeListenerCert{{ARN: "arn:cert", IsDefault: true}},
	}
	network := &types.Network{
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				Edge: &types.NetworkStateAWSEdge{
					Certificates: []types.NetworkStateAWSCertificate{{
						Hostname: "api.example.com",
						ARN:      "arn:cert",
						Status:   "ISSUED",
					}},
					Listeners: []types.NetworkStateAWSListener{{
						ARN: "arn:https", Port: 443, Protocol: "HTTPS",
					}},
				},
			},
		},
	}
	network.State.SetAWSDeployJournal(&state.AWSDeployJournal{
		Version: 1,
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyListenerHTTPS: {Kind: "listener", ARN: "arn:https"},
		},
	})
	d := &Deployer{
		provider:   fakeEndpointProvider{acm: acmClient, elbv2: elb},
		networkRef: network,
		state: &EndpointDeploymentState{
			ReleaseCertificate: true,
			CertificateARN:     "arn:cert",
			Hostname:           "api.example.com",
			ListenerHTTPSARN:   "arn:https",
			Region:             "us-east-1",
		},
	}
	if err := d.releaseCertificate(context.Background()); err != nil {
		t.Fatalf("release: %v", err)
	}
	if elb.deleteListenerN != 1 {
		t.Fatalf("deleteListenerN=%d", elb.deleteListenerN)
	}
	if elb.removeCertN != 0 {
		t.Fatalf("removeCertN=%d", elb.removeCertN)
	}
	if acmClient.deleteN != 1 {
		t.Fatalf("deleteN=%d", acmClient.deleteN)
	}
	if len(network.State.AWS.Edge.Certificates) != 0 {
		t.Fatalf("certs remaining=%+v", network.State.AWS.Edge.Certificates)
	}
	if len(network.State.AWS.Edge.Listeners) != 0 {
		t.Fatalf("listeners remaining=%+v", network.State.AWS.Edge.Listeners)
	}
	if _, ok := network.State.AWSDeployJournal().Resources[types.ResourceKeyListenerHTTPS]; ok {
		t.Fatal("expected HTTPS listener journal entry removed")
	}
	if d.state.ListenerHTTPSARN != "" {
		t.Fatalf("listenerHTTPSARN=%q", d.state.ListenerHTTPSARN)
	}
}

func TestReleaseCertificate_SNICertRemovesWithoutDeletingListener(t *testing.T) {
	acmClient := &fakeACMClient{}
	elb := &fakeHTTPSListenerClient{
		certEntries: []fakeListenerCert{
			{ARN: "arn:default", IsDefault: true},
			{ARN: "arn:cert", IsDefault: false},
		},
	}
	d := &Deployer{
		provider: fakeEndpointProvider{acm: acmClient, elbv2: elb},
		state: &EndpointDeploymentState{
			ReleaseCertificate: true,
			CertificateARN:     "arn:cert",
			Hostname:           "api.example.com",
			ListenerHTTPSARN:   "arn:https",
			Region:             "us-east-1",
		},
	}
	if err := d.releaseCertificate(context.Background()); err != nil {
		t.Fatalf("release: %v", err)
	}
	if elb.removeCertN != 1 {
		t.Fatalf("removeCertN=%d", elb.removeCertN)
	}
	if elb.deleteListenerN != 0 {
		t.Fatalf("deleteListenerN=%d", elb.deleteListenerN)
	}
	if elb.modifyListenerN != 0 {
		t.Fatalf("modifyListenerN=%d", elb.modifyListenerN)
	}
}

func TestReleaseCertificate_DefaultCertPromotesReplacement(t *testing.T) {
	acmClient := &fakeACMClient{}
	elb := &fakeHTTPSListenerClient{
		certEntries: []fakeListenerCert{
			{ARN: "arn:cert", IsDefault: true},
			{ARN: "arn:other", IsDefault: false},
		},
	}
	d := &Deployer{
		provider: fakeEndpointProvider{acm: acmClient, elbv2: elb},
		state: &EndpointDeploymentState{
			ReleaseCertificate: true,
			CertificateARN:     "arn:cert",
			Hostname:           "api.example.com",
			ListenerHTTPSARN:   "arn:https",
			Region:             "us-east-1",
		},
	}
	if err := d.releaseCertificate(context.Background()); err != nil {
		t.Fatalf("release: %v", err)
	}
	if elb.modifyListenerN != 1 {
		t.Fatalf("modifyListenerN=%d", elb.modifyListenerN)
	}
	if elb.removeCertN != 1 {
		t.Fatalf("removeCertN=%d", elb.removeCertN)
	}
	if elb.deleteListenerN != 0 {
		t.Fatalf("deleteListenerN=%d", elb.deleteListenerN)
	}
}

func TestReleaseCertificate_SharedKeepsCert(t *testing.T) {
	network := &types.Network{
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				Edge: &types.NetworkStateAWSEdge{
					Certificates: []types.NetworkStateAWSCertificate{{
						Hostname: "api.example.com",
						ARN:      "arn:cert",
					}},
				},
			},
		},
	}
	acmClient := &fakeACMClient{}
	d := &Deployer{
		provider:   fakeEndpointProvider{acm: acmClient},
		networkRef: network,
		state: &EndpointDeploymentState{
			ReleaseCertificate: false,
			CertificateARN:     "arn:cert",
			Hostname:           "api.example.com",
		},
	}
	if err := d.releaseCertificate(context.Background()); err != nil {
		t.Fatalf("release: %v", err)
	}
	if acmClient.deleteN != 0 {
		t.Fatal("shared hostname must not delete cert")
	}
	if len(network.State.AWS.Edge.Certificates) != 1 {
		t.Fatal("edge cert should remain")
	}
}

func TestReleaseCertificate_ListenerARNFallbackWhenHTTPSStateMissing(t *testing.T) {
	acmClient := &fakeACMClient{}
	elb := &fakeHTTPSListenerClient{
		certEntries: []fakeListenerCert{{ARN: "arn:cert", IsDefault: true}},
		listeners: []elbtypes.Listener{{
			ListenerArn: aws.String("arn:https"),
			Protocol:    elbtypes.ProtocolEnumHttps,
			Port:        aws.Int32(443),
		}},
	}
	d := &Deployer{
		provider: fakeEndpointProvider{acm: acmClient, elbv2: elb},
		state: &EndpointDeploymentState{
			ReleaseCertificate: true,
			CertificateARN:     "arn:cert",
			Hostname:           "api.example.com",
			ListenerARN:        "arn:https",
			LoadBalancerARN:    "arn:alb",
			Region:             "us-east-1",
		},
	}
	if err := d.releaseCertificate(context.Background()); err != nil {
		t.Fatalf("release: %v", err)
	}
	if elb.deleteListenerN != 1 {
		t.Fatalf("deleteListenerN=%d", elb.deleteListenerN)
	}
	if acmClient.deleteN != 1 {
		t.Fatalf("deleteN=%d", acmClient.deleteN)
	}
}

func TestReleaseCertificate_RetriesAfterResourceInUse(t *testing.T) {
	acmClient := &fakeACMClient{
		deleteFailRemaining: 1,
		deleteErr:           resourceInUseACMError{},
	}
	elb := &fakeHTTPSListenerClient{
		certEntries: []fakeListenerCert{{ARN: "arn:cert", IsDefault: true}},
		listeners: []elbtypes.Listener{{
			ListenerArn: aws.String("arn:https"),
			Protocol:    elbtypes.ProtocolEnumHttps,
			Port:        aws.Int32(443),
		}},
	}
	d := &Deployer{
		provider: fakeEndpointProvider{acm: acmClient, elbv2: elb},
		state: &EndpointDeploymentState{
			ReleaseCertificate: true,
			CertificateARN:     "arn:cert",
			Hostname:           "api.example.com",
			ListenerHTTPSARN:   "arn:https",
			LoadBalancerARN:    "arn:alb",
			Region:             "us-east-1",
		},
	}
	if err := d.releaseCertificate(context.Background()); err != nil {
		t.Fatalf("release: %v", err)
	}
	if elb.deleteListenerN != 1 {
		t.Fatalf("deleteListenerN=%d", elb.deleteListenerN)
	}
	if acmClient.deleteN != 2 {
		t.Fatalf("deleteN=%d", acmClient.deleteN)
	}
}

func TestReleaseCertificate_RetriesWhileDeletedListenerAssociationPropagates(t *testing.T) {
	acmClient := &fakeACMClient{
		deleteFailRemaining: 3,
		deleteErr:           resourceInUseACMError{},
	}
	elb := &fakeHTTPSListenerClient{
		certEntries: []fakeListenerCert{{ARN: "arn:cert", IsDefault: true}},
		listeners: []elbtypes.Listener{{
			ListenerArn: aws.String("arn:https"),
			Protocol:    elbtypes.ProtocolEnumHttps,
			Port:        aws.Int32(443),
		}},
	}
	var waits []time.Duration
	d := &Deployer{
		provider: fakeEndpointProvider{acm: acmClient, elbv2: elb},
		state: &EndpointDeploymentState{
			ReleaseCertificate: true,
			CertificateARN:     "arn:cert",
			Hostname:           "api.example.com",
			ListenerHTTPSARN:   "arn:https",
			LoadBalancerARN:    "arn:alb",
			Region:             "us-east-1",
		},
		certificateDeleteRetrySleep: func(_ context.Context, delay time.Duration) error {
			waits = append(waits, delay)
			return nil
		},
	}
	if err := d.releaseCertificate(context.Background()); err != nil {
		t.Fatalf("release: %v", err)
	}
	if elb.deleteListenerN != 1 {
		t.Fatalf("deleteListenerN=%d", elb.deleteListenerN)
	}
	if acmClient.deleteN != 4 {
		t.Fatalf("deleteN=%d want 4", acmClient.deleteN)
	}
	if len(waits) != 2 {
		t.Fatalf("waits=%v want two retry waits", waits)
	}
	for _, delay := range waits {
		if delay != certificateDeleteRetryInterval {
			t.Fatalf("retry delay=%s want %s", delay, certificateDeleteRetryInterval)
		}
	}
}

func TestReleaseCertificate_DefaultCertOnListenerObjectOnly(t *testing.T) {
	acmClient := &fakeACMClient{}
	elb := &fakeHTTPSListenerClient{
		listeners: []elbtypes.Listener{{
			ListenerArn: aws.String("arn:https"),
			Protocol:    elbtypes.ProtocolEnumHttps,
			Port:        aws.Int32(443),
			Certificates: []elbtypes.Certificate{{
				CertificateArn: aws.String("arn:cert"),
				IsDefault:      aws.Bool(true),
			}},
		}},
	}
	d := &Deployer{
		provider: fakeEndpointProvider{acm: acmClient, elbv2: elb},
		state: &EndpointDeploymentState{
			ReleaseCertificate: true,
			CertificateARN:     "arn:cert",
			Hostname:           "api.example.com",
			ListenerHTTPSARN:   "arn:https",
			Region:             "us-east-1",
		},
	}
	if err := d.releaseCertificate(context.Background()); err != nil {
		t.Fatalf("release: %v", err)
	}
	if elb.deleteListenerN != 1 {
		t.Fatalf("deleteListenerN=%d", elb.deleteListenerN)
	}
	if elb.removeCertN != 0 {
		t.Fatalf("removeCertN=%d", elb.removeCertN)
	}
	if acmClient.deleteN != 1 {
		t.Fatalf("deleteN=%d", acmClient.deleteN)
	}
}

func TestReleaseCertificate_DiscoverListenerFromALBWithStaleStateARN(t *testing.T) {
	acmClient := &fakeACMClient{}
	elb := &fakeHTTPSListenerClient{
		certEntries: []fakeListenerCert{{ARN: "arn:cert", IsDefault: true}},
		listeners: []elbtypes.Listener{{
			ListenerArn: aws.String("arn:https-live"),
			Protocol:    elbtypes.ProtocolEnumHttps,
			Port:        aws.Int32(443),
		}},
	}
	d := &Deployer{
		provider: fakeEndpointProvider{acm: acmClient, elbv2: elb},
		state: &EndpointDeploymentState{
			ReleaseCertificate: true,
			CertificateARN:     "arn:cert",
			Hostname:           "api.example.com",
			ListenerHTTPSARN:   "arn:https-stale",
			ListenerARN:        "arn:https-stale",
			LoadBalancerARN:    "arn:alb",
			Region:             "us-east-1",
		},
	}
	if err := d.releaseCertificate(context.Background()); err != nil {
		t.Fatalf("release: %v", err)
	}
	if elb.deleteListenerN != 1 {
		t.Fatalf("deleteListenerN=%d", elb.deleteListenerN)
	}
	if acmClient.deleteN != 1 {
		t.Fatalf("deleteN=%d", acmClient.deleteN)
	}
}

func TestReleaseCertificate_RetriesResourceInUseDetachesSNICertWithoutDeletingListener(t *testing.T) {
	acmClient := &fakeACMClient{
		deleteFailRemaining: 1,
		deleteErr:           resourceInUseACMError{},
	}
	elb := &fakeHTTPSListenerClient{
		certEntries: []fakeListenerCert{
			{ARN: "arn:default", IsDefault: true},
			{ARN: "arn:cert", IsDefault: false},
		},
		listeners: []elbtypes.Listener{{
			ListenerArn: aws.String("arn:https"),
			Protocol:    elbtypes.ProtocolEnumHttps,
			Port:        aws.Int32(443),
		}},
	}
	d := &Deployer{
		provider: fakeEndpointProvider{acm: acmClient, elbv2: elb},
		state: &EndpointDeploymentState{
			ReleaseCertificate: true,
			CertificateARN:     "arn:cert",
			Hostname:           "api.example.com",
			ListenerHTTPSARN:   "arn:https",
			LoadBalancerARN:    "arn:alb",
			Region:             "us-east-1",
		},
	}
	if err := d.releaseCertificate(context.Background()); err != nil {
		t.Fatalf("release: %v", err)
	}
	if elb.removeCertN != 1 {
		t.Fatalf("removeCertN=%d", elb.removeCertN)
	}
	if elb.deleteListenerN != 0 {
		t.Fatalf("deleteListenerN=%d", elb.deleteListenerN)
	}
	if acmClient.deleteN != 2 {
		t.Fatalf("deleteN=%d", acmClient.deleteN)
	}
}

func TestRemoveNetworkHTTPSListener_KeepsOtherListeners(t *testing.T) {
	network := &types.Network{
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				Edge: &types.NetworkStateAWSEdge{
					Listeners: []types.NetworkStateAWSListener{
						{ARN: "arn:http", Port: 80, Protocol: "HTTP"},
						{ARN: "arn:https", Port: 443, Protocol: "HTTPS"},
					},
				},
			},
		},
	}
	d := &Deployer{
		networkRef: network,
		state: &EndpointDeploymentState{
			ListenerHTTPSARN: "arn:https",
			ListenerARN:      "arn:https",
		},
	}
	d.removeNetworkHTTPSListener("arn:https")
	if len(network.State.AWS.Edge.Listeners) != 1 {
		t.Fatalf("listeners=%+v", network.State.AWS.Edge.Listeners)
	}
	if network.State.AWS.Edge.Listeners[0].ARN != "arn:http" {
		t.Fatalf("listener=%+v", network.State.AWS.Edge.Listeners[0])
	}
	if d.state.ListenerHTTPSARN != "" {
		t.Fatalf("listenerHTTPSARN=%q", d.state.ListenerHTTPSARN)
	}
}

type resourceInUseACMError struct{}

func (resourceInUseACMError) Error() string     { return "ResourceInUseException: Certificate is in use" }
func (resourceInUseACMError) ErrorCode() string { return "ResourceInUseException" }
