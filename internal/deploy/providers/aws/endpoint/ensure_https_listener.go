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

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

func (d *Deployer) ensureHTTPSListener(ctx context.Context) error {
	if d.state.CertificateARN == "" {
		return fmt.Errorf("certificate ARN is required before ensuring HTTPS listener")
	}
	if d.state.LoadBalancerARN == "" {
		return fmt.Errorf("load balancer ARN is required before ensuring HTTPS listener")
	}

	client, err := d.newHTTPSListenerClientForRegion()
	if err != nil {
		return err
	}
	return d.ensureHTTPSListenerWithClient(ctx, client)
}

func (d *Deployer) ensureHTTPSListenerWithClient(ctx context.Context, client httpsListenerAPI) error {
	listenerARN := d.state.ListenerHTTPSARN
	if listenerARN == "" {
		created, err := d.createHTTPSListener(ctx, client)
		if err != nil {
			return err
		}
		listenerARN = created
	} else {
		if err := d.attachCertificateIfNeeded(ctx, client, listenerARN, d.state.CertificateARN); err != nil {
			return err
		}
	}

	d.persistHTTPSListenerARN(listenerARN)
	return nil
}

func (d *Deployer) createHTTPSListener(ctx context.Context, client httpsListenerAPI) (string, error) {
	result, err := client.CreateListener(ctx, &elasticloadbalancingv2.CreateListenerInput{
		LoadBalancerArn: aws.String(d.state.LoadBalancerARN),
		Protocol:        elbtypes.ProtocolEnumHttps,
		Port:            aws.Int32(443),
		Certificates: []elbtypes.Certificate{
			{CertificateArn: aws.String(d.state.CertificateARN)},
		},
		DefaultActions: []elbtypes.Action{
			{
				Type: elbtypes.ActionTypeEnumFixedResponse,
				FixedResponseConfig: &elbtypes.FixedResponseActionConfig{
					StatusCode:  aws.String("404"),
					ContentType: aws.String("text/plain"),
					MessageBody: aws.String("Not Found"),
				},
			},
		},
		Tags: awstags.ToELBV2Tags(d.networkTagMap("listener")),
	})
	if err != nil {
		// Another endpoint may have created the listener concurrently.
		if existing, findErr := d.findHTTPSListenerARN(ctx, client); findErr == nil && existing != "" {
			if attachErr := d.attachCertificateIfNeeded(ctx, client, existing, d.state.CertificateARN); attachErr != nil {
				return "", attachErr
			}
			return existing, nil
		}
		return "", fmt.Errorf("failed to create HTTPS listener: %w", err)
	}
	if len(result.Listeners) == 0 || result.Listeners[0].ListenerArn == nil {
		return "", fmt.Errorf("no HTTPS listener ARN returned")
	}
	return *result.Listeners[0].ListenerArn, nil
}

func (d *Deployer) findHTTPSListenerARN(ctx context.Context, client httpsListenerAPI) (string, error) {
	out, err := client.DescribeListeners(ctx, &elasticloadbalancingv2.DescribeListenersInput{
		LoadBalancerArn: aws.String(d.state.LoadBalancerARN),
	})
	if err != nil {
		return "", err
	}
	for _, l := range out.Listeners {
		if l.ListenerArn == nil {
			continue
		}
		if l.Protocol == elbtypes.ProtocolEnumHttps || aws.ToInt32(l.Port) == 443 {
			return *l.ListenerArn, nil
		}
	}
	return "", nil
}

func (d *Deployer) attachCertificateIfNeeded(ctx context.Context, client httpsListenerAPI, listenerARN, certARN string) error {
	out, err := client.DescribeListenerCertificates(ctx, &elasticloadbalancingv2.DescribeListenerCertificatesInput{
		ListenerArn: aws.String(listenerARN),
	})
	if err != nil {
		return fmt.Errorf("failed to describe listener certificates: %w", err)
	}
	for _, c := range out.Certificates {
		if c.CertificateArn != nil && strings.EqualFold(*c.CertificateArn, certARN) {
			return nil
		}
	}
	_, err = client.AddListenerCertificates(ctx, &elasticloadbalancingv2.AddListenerCertificatesInput{
		ListenerArn: aws.String(listenerARN),
		Certificates: []elbtypes.Certificate{
			{CertificateArn: aws.String(certARN)},
		},
	})
	if err != nil {
		return fmt.Errorf("failed to attach certificate to HTTPS listener: %w", err)
	}
	return nil
}
