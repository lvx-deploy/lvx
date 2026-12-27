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
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/smithy-go"
)

type acmAPI interface {
	RequestCertificate(ctx context.Context, params *acm.RequestCertificateInput, optFns ...func(*acm.Options)) (*acm.RequestCertificateOutput, error)
	DescribeCertificate(ctx context.Context, params *acm.DescribeCertificateInput, optFns ...func(*acm.Options)) (*acm.DescribeCertificateOutput, error)
	DeleteCertificate(ctx context.Context, params *acm.DeleteCertificateInput, optFns ...func(*acm.Options)) (*acm.DeleteCertificateOutput, error)
}

type httpsListenerAPI interface {
	listenerRuleAPI
	CreateListener(ctx context.Context, params *elasticloadbalancingv2.CreateListenerInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.CreateListenerOutput, error)
	DescribeListeners(ctx context.Context, params *elasticloadbalancingv2.DescribeListenersInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeListenersOutput, error)
	DescribeListenerCertificates(ctx context.Context, params *elasticloadbalancingv2.DescribeListenerCertificatesInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeListenerCertificatesOutput, error)
	AddListenerCertificates(ctx context.Context, params *elasticloadbalancingv2.AddListenerCertificatesInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.AddListenerCertificatesOutput, error)
	RemoveListenerCertificates(ctx context.Context, params *elasticloadbalancingv2.RemoveListenerCertificatesInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.RemoveListenerCertificatesOutput, error)
	ModifyListener(ctx context.Context, params *elasticloadbalancingv2.ModifyListenerInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.ModifyListenerOutput, error)
	DeleteListener(ctx context.Context, params *elasticloadbalancingv2.DeleteListenerInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteListenerOutput, error)
}

// Clients contains the narrow endpoint routing and certificate capabilities.
type Clients struct {
	Rules listenerRuleAPI
	HTTPS httpsListenerAPI
	ACM   acmAPI
}

func (d *Deployer) clientsForRegion() (Clients, error) {
	if d.provider == nil {
		return Clients{}, fmt.Errorf("endpoint provider is not configured")
	}
	region := d.state.Region
	if d.clientSet != nil && d.clientRegion == region {
		return *d.clientSet, nil
	}
	clients, err := d.provider.EndpointClients(region)
	if err != nil {
		return Clients{}, err
	}
	d.clientSet = &clients
	d.clientRegion = region
	return clients, nil
}

func (d *Deployer) newELBV2ClientForRegion() (listenerRuleAPI, error) {
	clients, err := d.clientsForRegion()
	if err != nil {
		return nil, err
	}
	if clients.Rules == nil {
		return nil, fmt.Errorf("endpoint ELBv2 rule client is not configured")
	}
	return clients.Rules, nil
}

func (d *Deployer) newHTTPSListenerClientForRegion() (httpsListenerAPI, error) {
	clients, err := d.clientsForRegion()
	if err != nil {
		return nil, err
	}
	if clients.HTTPS == nil {
		return nil, fmt.Errorf("endpoint HTTPS listener client is not configured")
	}
	return clients.HTTPS, nil
}

func (d *Deployer) newACMClientForRegion() (acmAPI, error) {
	clients, err := d.clientsForRegion()
	if err != nil {
		return nil, err
	}
	if clients.ACM == nil {
		return nil, fmt.Errorf("endpoint ACM client is not configured")
	}
	return clients.ACM, nil
}

func isNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		code := strings.ToLower(apiErr.ErrorCode())
		if strings.Contains(code, "notfound") || strings.Contains(code, "not_found") {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not found") || strings.Contains(msg, "notfound")
}

func isResourceInUseError(err error) bool {
	if err == nil {
		return false
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		code := strings.ToLower(apiErr.ErrorCode())
		if strings.Contains(code, "resourceinuse") {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "resourceinuse") || strings.Contains(msg, "in use")
}
