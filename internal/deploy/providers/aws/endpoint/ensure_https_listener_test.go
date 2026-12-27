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
	"strings"
	"testing"

	"lvx-deploy/internal/types"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

type fakeListenerCert struct {
	ARN       string
	IsDefault bool
}

type fakeHTTPSListenerClient struct {
	fakeListenerRuleClient
	createN          int
	addCertN         int
	removeCertN      int
	modifyListenerN  int
	deleteListenerN  int
	certs            []string
	certEntries      []fakeListenerCert
	listeners        []elbtypes.Listener
	deletedListeners map[string]struct{}
	createARN        string
}

func (f *fakeHTTPSListenerClient) listenerCertsForDescribe() []fakeListenerCert {
	if len(f.certEntries) > 0 {
		return f.certEntries
	}
	out := make([]fakeListenerCert, 0, len(f.certs))
	for _, c := range f.certs {
		out = append(out, fakeListenerCert{ARN: c, IsDefault: len(f.certs) == 1})
	}
	return out
}

func (f *fakeHTTPSListenerClient) CreateListener(context.Context, *elasticloadbalancingv2.CreateListenerInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.CreateListenerOutput, error) {
	f.createN++
	arn := f.createARN
	if arn == "" {
		arn = "arn:listener:https"
	}
	return &elasticloadbalancingv2.CreateListenerOutput{
		Listeners: []elbtypes.Listener{{ListenerArn: aws.String(arn)}},
	}, nil
}

func (f *fakeHTTPSListenerClient) DescribeListeners(_ context.Context, in *elasticloadbalancingv2.DescribeListenersInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeListenersOutput, error) {
	listeners := f.listeners
	if len(in.ListenerArns) > 0 {
		wanted := map[string]struct{}{}
		for _, arn := range in.ListenerArns {
			wanted[arn] = struct{}{}
		}
		filtered := make([]elbtypes.Listener, 0, len(listeners))
		for _, l := range listeners {
			if l.ListenerArn == nil {
				continue
			}
			if _, ok := wanted[*l.ListenerArn]; ok {
				filtered = append(filtered, l)
			}
		}
		listeners = filtered
	}
	if in.LoadBalancerArn != nil && aws.ToString(in.LoadBalancerArn) != "" {
		filtered := make([]elbtypes.Listener, 0, len(listeners))
		for _, l := range listeners {
			if l.ListenerArn == nil {
				continue
			}
			if f.deletedListeners != nil {
				if _, ok := f.deletedListeners[*l.ListenerArn]; ok {
					continue
				}
			}
			filtered = append(filtered, l)
		}
		listeners = filtered
	}
	return &elasticloadbalancingv2.DescribeListenersOutput{Listeners: listeners}, nil
}

func (f *fakeHTTPSListenerClient) listenerExists(listenerARN string) bool {
	listenerARN = strings.TrimSpace(listenerARN)
	if listenerARN == "" {
		return false
	}
	if f.deletedListeners != nil {
		if _, ok := f.deletedListeners[listenerARN]; ok {
			return false
		}
	}
	for _, l := range f.listeners {
		if l.ListenerArn != nil && *l.ListenerArn == listenerARN {
			return true
		}
	}
	if len(f.listeners) == 0 && (len(f.certEntries) > 0 || len(f.certs) > 0) {
		return true
	}
	return false
}

func (f *fakeHTTPSListenerClient) DescribeListenerCertificates(_ context.Context, in *elasticloadbalancingv2.DescribeListenerCertificatesInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeListenerCertificatesOutput, error) {
	listenerARN := aws.ToString(in.ListenerArn)
	if !f.listenerExists(listenerARN) {
		return nil, fmt.Errorf("ListenerNotFound: not found")
	}
	out := make([]elbtypes.Certificate, 0, len(f.certEntries)+len(f.certs))
	for _, c := range f.listenerCertsForDescribe() {
		cert := elbtypes.Certificate{CertificateArn: aws.String(c.ARN)}
		if c.IsDefault {
			cert.IsDefault = aws.Bool(true)
		}
		out = append(out, cert)
	}
	return &elasticloadbalancingv2.DescribeListenerCertificatesOutput{Certificates: out}, nil
}

func (f *fakeHTTPSListenerClient) AddListenerCertificates(context.Context, *elasticloadbalancingv2.AddListenerCertificatesInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.AddListenerCertificatesOutput, error) {
	f.addCertN++
	return &elasticloadbalancingv2.AddListenerCertificatesOutput{}, nil
}

func (f *fakeHTTPSListenerClient) RemoveListenerCertificates(_ context.Context, in *elasticloadbalancingv2.RemoveListenerCertificatesInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.RemoveListenerCertificatesOutput, error) {
	f.removeCertN++
	remove := map[string]struct{}{}
	for _, c := range in.Certificates {
		if c.CertificateArn != nil {
			remove[*c.CertificateArn] = struct{}{}
		}
	}
	if len(remove) == 0 {
		return &elasticloadbalancingv2.RemoveListenerCertificatesOutput{}, nil
	}
	filtered := f.certEntries[:0]
	for _, c := range f.certEntries {
		if _, ok := remove[c.ARN]; ok {
			continue
		}
		filtered = append(filtered, c)
	}
	f.certEntries = filtered
	filteredCerts := f.certs[:0]
	for _, c := range f.certs {
		if _, ok := remove[c]; ok {
			continue
		}
		filteredCerts = append(filteredCerts, c)
	}
	f.certs = filteredCerts
	return &elasticloadbalancingv2.RemoveListenerCertificatesOutput{}, nil
}

func (f *fakeHTTPSListenerClient) ModifyListener(context.Context, *elasticloadbalancingv2.ModifyListenerInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.ModifyListenerOutput, error) {
	f.modifyListenerN++
	return &elasticloadbalancingv2.ModifyListenerOutput{}, nil
}

func (f *fakeHTTPSListenerClient) DeleteListener(_ context.Context, in *elasticloadbalancingv2.DeleteListenerInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteListenerOutput, error) {
	f.deleteListenerN++
	if f.deletedListeners == nil {
		f.deletedListeners = map[string]struct{}{}
	}
	f.deletedListeners[aws.ToString(in.ListenerArn)] = struct{}{}
	return &elasticloadbalancingv2.DeleteListenerOutput{}, nil
}

func TestEnsureHTTPSListener_CreatesOnce(t *testing.T) {
	client := &fakeHTTPSListenerClient{createARN: "arn:https:1"}
	network := &types.Network{State: types.NetworkState{AWS: &types.NetworkStateAWS{Edge: &types.NetworkStateAWSEdge{}}}}
	d := &Deployer{
		provider:   fakeEndpointProvider{},
		networkRef: network,
		state: &EndpointDeploymentState{
			CertificateARN:  "arn:cert:1",
			LoadBalancerARN: "arn:alb",
		},
	}
	if err := d.ensureHTTPSListenerWithClient(context.Background(), client); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if client.createN != 1 {
		t.Fatalf("createN=%d", client.createN)
	}
	if d.state.ListenerHTTPSARN != "arn:https:1" {
		t.Fatalf("https arn=%q", d.state.ListenerHTTPSARN)
	}
}

func TestEnsureHTTPSListener_AddsSNICert(t *testing.T) {
	client := &fakeHTTPSListenerClient{
		certs: []string{"arn:cert:1"},
	}
	network := &types.Network{State: types.NetworkState{AWS: &types.NetworkStateAWS{Edge: &types.NetworkStateAWSEdge{}}}}
	d := &Deployer{
		provider:   fakeEndpointProvider{},
		networkRef: network,
		state: &EndpointDeploymentState{
			CertificateARN:   "arn:cert:2",
			LoadBalancerARN:  "arn:alb",
			ListenerHTTPSARN: "arn:https:existing",
		},
	}
	if err := d.ensureHTTPSListenerWithClient(context.Background(), client); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if client.createN != 0 {
		t.Fatalf("createN=%d", client.createN)
	}
	if client.addCertN != 1 {
		t.Fatalf("addCertN=%d", client.addCertN)
	}
}
