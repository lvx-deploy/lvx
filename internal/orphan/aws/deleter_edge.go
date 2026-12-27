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

package aws

import (
	"github.com/aws/smithy-go"
	"lvx-deploy/internal/awsapierr"

	"errors"
	elbv2types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"

	"github.com/aws/aws-sdk-go-v2/aws"

	"context"
	"fmt"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"

	"strings"
	"time"
)

func (d *Deleter) deleteListener(ctx context.Context, arn string) error {
	if d.elbv2 == nil {
		return fmt.Errorf("elbv2 client not configured")
	}
	_, err := d.elbv2.DeleteListener(ctx, &elasticloadbalancingv2.DeleteListenerInput{ListenerArn: aws.String(arn)})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete listener %s: %w", arn, err)
	}
	return nil
}

func (d *Deleter) deleteListenerRule(ctx context.Context, arn string) error {
	if d.elbv2 == nil {
		return fmt.Errorf("elbv2 client not configured")
	}
	_, err := d.elbv2.DeleteRule(ctx, &elasticloadbalancingv2.DeleteRuleInput{RuleArn: aws.String(arn)})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete listener rule %s: %w", arn, err)
	}
	return nil
}

func (d *Deleter) deleteLoadBalancer(ctx context.Context, arn string) error {
	if d.elbv2 == nil {
		return fmt.Errorf("elbv2 client not configured")
	}
	_, err := d.elbv2.DeleteLoadBalancer(ctx, &elasticloadbalancingv2.DeleteLoadBalancerInput{LoadBalancerArn: aws.String(arn)})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete load balancer %s: %w", arn, err)
	}
	return d.waitForLBDeleted(ctx, arn)
}

func (d *Deleter) waitForLBDeleted(ctx context.Context, arn string) error {
	for i := 0; i < orphanLBMaxAttempts; i++ {
		_, err := d.elbv2.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{
			LoadBalancerArns: []string{arn},
		})
		if awsapierr.NotFound(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("failed while waiting for load balancer %s deletion: %w", arn, err)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for load balancer %s to be deleted: %w", arn, ctx.Err())
		case <-time.After(orphanLBPollInterval):
		}
	}
	return fmt.Errorf("timeout waiting for load balancer %s to be deleted", arn)
}

func (d *Deleter) deleteTargetGroup(ctx context.Context, arn string) error {
	if d.elbv2 == nil {
		return fmt.Errorf("elbv2 client not configured")
	}
	_, err := d.elbv2.DeleteTargetGroup(ctx, &elasticloadbalancingv2.DeleteTargetGroupInput{TargetGroupArn: aws.String(arn)})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete target group %s: %w", arn, err)
	}
	return nil
}

func (d *Deleter) deleteCertificate(ctx context.Context, arn string) error {
	if d.acm == nil {
		return fmt.Errorf("acm client not configured")
	}
	arn = strings.TrimSpace(arn)
	if arn == "" {
		return fmt.Errorf("certificate ARN is required")
	}

	err := d.tryDeleteCertificate(ctx, arn)
	if err == nil || awsapierr.NotFound(err) {
		return nil
	}
	if !isOrphanResourceInUseError(err) {
		return fmt.Errorf("failed to delete ACM certificate %s: %w", arn, err)
	}
	if d.httpsListenerARN == "" || d.elbv2 == nil {
		return fmt.Errorf("ACM certificate %s is in use and no project HTTPS listener is available to detach it", arn)
	}
	if detachErr := d.detachCertificateFromHTTPSListener(ctx, arn); detachErr != nil {
		return fmt.Errorf("ACM certificate %s is in use; detach from HTTPS listener failed: %w", arn, detachErr)
	}
	err = d.tryDeleteCertificate(ctx, arn)
	if err == nil || awsapierr.NotFound(err) {
		return nil
	}
	return fmt.Errorf("failed to delete ACM certificate %s after detach: %w", arn, err)
}

func (d *Deleter) tryDeleteCertificate(ctx context.Context, arn string) error {
	_, err := d.acm.DeleteCertificate(ctx, &acm.DeleteCertificateInput{
		CertificateArn: aws.String(arn),
	})
	return err
}

func (d *Deleter) detachCertificateFromHTTPSListener(ctx context.Context, certARN string) error {
	_, err := d.elbv2.RemoveListenerCertificates(ctx, &elasticloadbalancingv2.RemoveListenerCertificatesInput{
		ListenerArn: aws.String(d.httpsListenerARN),
		Certificates: []elbv2types.Certificate{
			{CertificateArn: aws.String(certARN)},
		},
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	return err
}

func isOrphanResourceInUseError(err error) bool {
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
