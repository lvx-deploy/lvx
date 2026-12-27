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
	"time"

	"lvx-deploy/internal/types"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

const (
	certificateDeleteRetryAttempts = 30
	certificateDeleteRetryInterval = 2 * time.Second
)

func (d *Deployer) releaseCertificate(ctx context.Context) error {
	if !d.state.ReleaseCertificate {
		return nil
	}

	hostname := strings.TrimSpace(d.state.Hostname)
	certARN := strings.TrimSpace(d.state.CertificateARN)
	if certARN == "" && hostname != "" {
		if c, ok := d.findNetworkCertificate(hostname); ok {
			certARN = c.ARN
			d.state.CertificateARN = certARN
		}
	}
	if certARN == "" {
		// Nothing to release; still drop a stale edge entry if present.
		if hostname != "" {
			d.removeNetworkCertificate(hostname)
		}
		return nil
	}

	d.ensureLoadBalancerARNForRelease()
	if d.state.ListenerHTTPSARN == "" && d.state.Hostname != "" && d.state.ListenerARN != "" {
		d.state.ListenerHTTPSARN = d.state.ListenerARN
	}
	d.hydrateHTTPSListenerFromNetwork()

	client, err := d.newHTTPSListenerClientForRegion()
	if err != nil {
		return err
	}
	if err := d.ensureCertificateReleasedFromHTTPSListeners(ctx, client, certARN); err != nil {
		return err
	}

	acmClient, err := d.newACMClientForRegion()
	if err != nil {
		return err
	}
	if err := d.deleteACMCertificate(ctx, acmClient, certARN); err != nil {
		if !isResourceInUseError(err) {
			return fmt.Errorf("failed to delete ACM certificate %s: %w", certARN, err)
		}
		if err := d.forceReleaseCertificateFromLoadBalancer(ctx, client, certARN); err != nil {
			return fmt.Errorf("failed to delete ACM certificate %s: %w", certARN, err)
		}
		if err := d.retryDeleteACMCertificate(ctx, acmClient, certARN); err != nil {
			return fmt.Errorf("failed to delete ACM certificate %s: %w", certARN, err)
		}
	}

	d.state.CertificateARN = ""
	if hostname != "" {
		d.removeNetworkCertificate(hostname)
	}
	return nil
}

// retryDeleteACMCertificate waits for ELB's listener/certificate association
// to disappear after a listener is changed or deleted. AWS can keep returning
// ResourceInUse briefly after the ELB operation has completed successfully.
func (d *Deployer) retryDeleteACMCertificate(ctx context.Context, acmClient acmAPI, certARN string) error {
	var lastErr error
	for attempt := 0; attempt < certificateDeleteRetryAttempts; attempt++ {
		err := d.deleteACMCertificate(ctx, acmClient, certARN)
		if err == nil {
			return nil
		}
		if !isResourceInUseError(err) {
			return err
		}
		lastErr = err
		if attempt+1 == certificateDeleteRetryAttempts {
			break
		}
		if err := d.waitCertificateDeleteRetry(ctx, certificateDeleteRetryInterval); err != nil {
			return err
		}
	}
	return lastErr
}

func (d *Deployer) waitCertificateDeleteRetry(ctx context.Context, delay time.Duration) error {
	if d.certificateDeleteRetrySleep != nil {
		return d.certificateDeleteRetrySleep(ctx, delay)
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (d *Deployer) deleteACMCertificate(ctx context.Context, acmClient acmAPI, certARN string) error {
	_, err := acmClient.DeleteCertificate(ctx, &acm.DeleteCertificateInput{
		CertificateArn: aws.String(certARN),
	})
	if err != nil && !isNotFoundError(err) {
		return err
	}
	return nil
}

func (d *Deployer) ensureLoadBalancerARNForRelease() {
	d.hydrateNetworkEdge(nil)
	if d.state.LoadBalancerARN != "" {
		return
	}
	if d.networkRef == nil {
		return
	}
	if d.networkRef.State.AWS == nil || d.networkRef.State.AWS.Edge == nil {
		return
	}
	if lb := d.networkRef.State.AWS.Edge.LoadBalancer; lb != nil && lb.ARN != "" {
		d.state.LoadBalancerARN = lb.ARN
		return
	}
	if journal := d.networkRef.State.AWSDeployJournal(); journal != nil && journal.Resources != nil {
		if r, ok := journal.Resources[types.ResourceKeyALB]; ok && r.ARN != "" {
			d.state.LoadBalancerARN = r.ARN
		}
	}
}

func (d *Deployer) ensureCertificateReleasedFromHTTPSListeners(ctx context.Context, client httpsListenerAPI, certARN string) error {
	listenerARNs, err := d.listenersCarryingCertificate(ctx, client, certARN)
	if err != nil {
		return err
	}
	for _, listenerARN := range listenerARNs {
		if err := d.releaseCertificateFromListener(ctx, client, listenerARN, certARN); err != nil {
			return err
		}
	}
	return nil
}

func (d *Deployer) forceReleaseCertificateFromLoadBalancer(ctx context.Context, client httpsListenerAPI, certARN string) error {
	d.ensureLoadBalancerARNForRelease()
	listenerARNs, err := d.listenersCarryingCertificate(ctx, client, certARN)
	if err != nil {
		return err
	}
	for _, listenerARN := range listenerARNs {
		certs, err := d.listenerCertificates(ctx, client, listenerARN)
		if err != nil {
			return err
		}
		if !certificatesInclude(certs, certARN) {
			continue
		}
		if len(otherListenerCertificateARNs(certs, certARN)) == 0 {
			if err := d.deleteHTTPSListener(ctx, client, listenerARN); err != nil {
				return err
			}
			continue
		}
		if err := d.releaseCertificateFromListener(ctx, client, listenerARN, certARN); err != nil {
			return err
		}
	}
	return nil
}

func (d *Deployer) listenersCarryingCertificate(ctx context.Context, client httpsListenerAPI, certARN string) ([]string, error) {
	d.ensureLoadBalancerARNForRelease()

	seen := map[string]struct{}{}
	out := make([]string, 0, 2)
	add := func(arn string) {
		arn = strings.TrimSpace(arn)
		if arn == "" {
			return
		}
		if _, ok := seen[arn]; ok {
			return
		}
		seen[arn] = struct{}{}
		out = append(out, arn)
	}

	add(d.state.ListenerHTTPSARN)
	if d.state.Hostname != "" {
		add(d.state.ListenerARN)
	}
	d.hydrateHTTPSListenerFromNetwork()
	add(d.state.ListenerHTTPSARN)

	if d.state.LoadBalancerARN == "" {
		return out, nil
	}

	lbOut, err := client.DescribeListeners(ctx, &elasticloadbalancingv2.DescribeListenersInput{
		LoadBalancerArn: aws.String(d.state.LoadBalancerARN),
	})
	if err != nil {
		if isNotFoundError(err) {
			return out, nil
		}
		return nil, fmt.Errorf("failed to describe load balancer listeners: %w", err)
	}
	for _, l := range lbOut.Listeners {
		if l.ListenerArn == nil || !isHTTPSListener(l) {
			continue
		}
		listenerARN := *l.ListenerArn
		if certificatesInclude(l.Certificates, certARN) {
			add(listenerARN)
			continue
		}
		certOut, err := client.DescribeListenerCertificates(ctx, &elasticloadbalancingv2.DescribeListenerCertificatesInput{
			ListenerArn: aws.String(listenerARN),
		})
		if err != nil {
			if isNotFoundError(err) {
				continue
			}
			return nil, fmt.Errorf("failed to describe listener certificates: %w", err)
		}
		if certificatesInclude(certOut.Certificates, certARN) {
			add(listenerARN)
		}
	}
	return out, nil
}

func certificatesInclude(certs []elbtypes.Certificate, certARN string) bool {
	for _, c := range certs {
		if c.CertificateArn != nil && strings.EqualFold(*c.CertificateArn, certARN) {
			return true
		}
	}
	return false
}

func isHTTPSListener(l elbtypes.Listener) bool {
	return l.Protocol == elbtypes.ProtocolEnumHttps || aws.ToInt32(l.Port) == 443
}

func (d *Deployer) releaseCertificateFromListener(ctx context.Context, client httpsListenerAPI, listenerARN, certARN string) error {
	certs, err := d.listenerCertificates(ctx, client, listenerARN)
	if err != nil {
		return err
	}

	attached, isDefault := listenerCertificateAttachment(certs, certARN)
	if !attached {
		return nil
	}

	if isDefault {
		others := otherListenerCertificateARNs(certs, certARN)
		if len(others) == 0 {
			return d.deleteHTTPSListener(ctx, client, listenerARN)
		}
		if err := d.promoteListenerDefaultCertificate(ctx, client, listenerARN, others[0]); err != nil {
			return err
		}
	}

	return d.removeListenerCertificate(ctx, client, listenerARN, certARN)
}

func (d *Deployer) listenerCertificates(ctx context.Context, client httpsListenerAPI, listenerARN string) ([]elbtypes.Certificate, error) {
	out, err := client.DescribeListenerCertificates(ctx, &elasticloadbalancingv2.DescribeListenerCertificatesInput{
		ListenerArn: aws.String(listenerARN),
	})
	if err != nil && !isNotFoundError(err) {
		return nil, fmt.Errorf("failed to describe listener certificates: %w", err)
	}

	merged := make([]elbtypes.Certificate, 0)
	if err == nil {
		merged = append(merged, out.Certificates...)
	}

	listener, ok, err := d.describeListener(ctx, client, listenerARN)
	if err != nil {
		return nil, err
	}
	if ok {
		merged = mergeListenerCertificates(merged, listener.Certificates)
	}
	return merged, nil
}

func mergeListenerCertificates(dst, extras []elbtypes.Certificate) []elbtypes.Certificate {
	for _, c := range extras {
		if c.CertificateArn == nil {
			continue
		}
		if certificatesInclude(dst, *c.CertificateArn) {
			continue
		}
		dst = append(dst, c)
	}
	return dst
}

func (d *Deployer) describeListener(ctx context.Context, client httpsListenerAPI, listenerARN string) (elbtypes.Listener, bool, error) {
	out, err := client.DescribeListeners(ctx, &elasticloadbalancingv2.DescribeListenersInput{
		ListenerArns: []string{listenerARN},
	})
	if err != nil {
		if isNotFoundError(err) {
			return elbtypes.Listener{}, false, nil
		}
		return elbtypes.Listener{}, false, fmt.Errorf("failed to describe listener: %w", err)
	}
	if len(out.Listeners) == 0 || out.Listeners[0].ListenerArn == nil {
		return elbtypes.Listener{}, false, nil
	}
	return out.Listeners[0], true, nil
}

func listenerCertificateAttachment(certs []elbtypes.Certificate, certARN string) (attached, isDefault bool) {
	for _, c := range certs {
		if c.CertificateArn == nil || !strings.EqualFold(*c.CertificateArn, certARN) {
			continue
		}
		attached = true
		isDefault = aws.ToBool(c.IsDefault)
		if len(certs) == 1 {
			isDefault = true
		}
		return attached, isDefault
	}
	return false, false
}

func otherListenerCertificateARNs(certs []elbtypes.Certificate, certARN string) []string {
	out := make([]string, 0, len(certs))
	for _, c := range certs {
		if c.CertificateArn == nil || strings.EqualFold(*c.CertificateArn, certARN) {
			continue
		}
		out = append(out, *c.CertificateArn)
	}
	return out
}

func (d *Deployer) promoteListenerDefaultCertificate(ctx context.Context, client httpsListenerAPI, listenerARN, newDefaultARN string) error {
	_, err := client.ModifyListener(ctx, &elasticloadbalancingv2.ModifyListenerInput{
		ListenerArn: aws.String(listenerARN),
		Certificates: []elbtypes.Certificate{
			{CertificateArn: aws.String(newDefaultARN)},
		},
	})
	if err != nil && !isNotFoundError(err) {
		return fmt.Errorf("failed to promote replacement default certificate on HTTPS listener: %w", err)
	}
	return nil
}

func (d *Deployer) deleteHTTPSListener(ctx context.Context, client httpsListenerAPI, listenerARN string) error {
	_, err := client.DeleteListener(ctx, &elasticloadbalancingv2.DeleteListenerInput{
		ListenerArn: aws.String(listenerARN),
	})
	if err != nil && !isNotFoundError(err) {
		return fmt.Errorf("failed to delete HTTPS listener: %w", err)
	}
	d.removeNetworkHTTPSListener(listenerARN)
	return nil
}

func (d *Deployer) removeListenerCertificate(ctx context.Context, client httpsListenerAPI, listenerARN, certARN string) error {
	_, err := client.RemoveListenerCertificates(ctx, &elasticloadbalancingv2.RemoveListenerCertificatesInput{
		ListenerArn: aws.String(listenerARN),
		Certificates: []elbtypes.Certificate{
			{CertificateArn: aws.String(certARN)},
		},
	})
	if err != nil && !isNotFoundError(err) {
		return fmt.Errorf("failed to detach certificate from HTTPS listener: %w", err)
	}
	return nil
}

func (d *Deployer) removeNetworkCertificate(hostname string) {
	hostname = strings.ToLower(strings.TrimSpace(hostname))
	if hostname == "" || d.networkRef == nil || d.networkRef.State.AWS == nil || d.networkRef.State.AWS.Edge == nil {
		return
	}
	certs := d.networkRef.State.AWS.Edge.Certificates
	if len(certs) == 0 {
		return
	}
	out := certs[:0]
	for _, c := range certs {
		if strings.EqualFold(c.Hostname, hostname) {
			continue
		}
		out = append(out, c)
	}
	d.networkRef.State.AWS.Edge.Certificates = out
}

func (d *Deployer) removeNetworkHTTPSListener(deletedListenerARN string) {
	deletedListenerARN = strings.TrimSpace(deletedListenerARN)
	if d.state.ListenerHTTPSARN == deletedListenerARN {
		d.state.ListenerHTTPSARN = ""
	}
	if d.state.ListenerARN == deletedListenerARN {
		d.state.ListenerARN = ""
	}
	if d.networkRef == nil || d.networkRef.State.AWS == nil || d.networkRef.State.AWS.Edge == nil {
		return
	}
	edge := d.networkRef.State.AWS.Edge
	filtered := edge.Listeners[:0]
	for _, l := range edge.Listeners {
		if shouldRemoveNetworkHTTPSListenerEntry(l, deletedListenerARN) {
			continue
		}
		filtered = append(filtered, l)
	}
	edge.Listeners = filtered
	if journal := d.networkRef.State.AWSDeployJournal(); journal != nil && journal.Resources != nil {
		if r, ok := journal.Resources[types.ResourceKeyListenerHTTPS]; ok {
			if deletedListenerARN == "" || strings.EqualFold(r.ARN, deletedListenerARN) {
				delete(journal.Resources, types.ResourceKeyListenerHTTPS)
			}
		}
	}
}

func shouldRemoveNetworkHTTPSListenerEntry(l types.NetworkStateAWSListener, deletedListenerARN string) bool {
	if deletedListenerARN != "" {
		return strings.EqualFold(l.ARN, deletedListenerARN)
	}
	return strings.EqualFold(l.Protocol, "HTTPS") || l.Port == 443
}

func (d *Deployer) hydrateHTTPSListenerFromNetwork() {
	if d.state.ListenerHTTPSARN != "" {
		return
	}
	if d.networkRef == nil {
		return
	}
	if journal := d.networkRef.State.AWSDeployJournal(); journal != nil && journal.Resources != nil {
		if r, ok := journal.Resources[types.ResourceKeyListenerHTTPS]; ok && r.ARN != "" {
			d.state.ListenerHTTPSARN = r.ARN
			return
		}
	}
	if d.networkRef.State.AWS == nil || d.networkRef.State.AWS.Edge == nil {
		return
	}
	for _, l := range d.networkRef.State.AWS.Edge.Listeners {
		if strings.EqualFold(l.Protocol, "HTTPS") || l.Port == 443 {
			d.state.ListenerHTTPSARN = l.ARN
			return
		}
	}
}
