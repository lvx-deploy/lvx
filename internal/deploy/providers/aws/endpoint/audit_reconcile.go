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

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
)

// reconcileEndpointStateAgainstAWS clears journal hints that no longer exist in AWS.
func (d *Deployer) reconcileEndpointStateAgainstAWS(ctx context.Context) error {
	if d.state.ListenerRuleARN != "" {
		elbv2Client, err := d.newELBV2ClientForRegion()
		if err != nil {
			return err
		}
		out, err := elbv2Client.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{
			RuleArns: []string{d.state.ListenerRuleARN},
		})
		if err != nil {
			if isNotFoundError(err) {
				d.state.ListenerRuleARN = ""
				d.state.ObservedRuleTargetGroupARN = ""
			} else {
				return fmt.Errorf("failed to describe listener rule %s for endpoint reconcile: %w", d.state.ListenerRuleARN, err)
			}
		} else if len(out.Rules) == 0 {
			d.state.ListenerRuleARN = ""
			d.state.ObservedRuleTargetGroupARN = ""
		} else {
			d.state.ObservedRuleTargetGroupARN = forwardTargetGroupARN(out.Rules[0])
			tags, err := d.readELBV2Tags(ctx, elbv2Client, d.state.ListenerRuleARN)
			if err != nil {
				return err
			}
			if !hasRequiredEndpointTags(tags, d.provider.ProjectID(), d.endpoint.ID) {
				d.state.ListenerRuleARN = ""
				d.state.ObservedRuleTargetGroupARN = ""
			}
		}
	}

	if d.state.CertificateARN != "" {
		acmClient, err := d.newACMClientForRegion()
		if err != nil {
			return err
		}
		_, err = acmClient.DescribeCertificate(ctx, &acm.DescribeCertificateInput{
			CertificateArn: aws.String(d.state.CertificateARN),
		})
		if isNotFoundError(err) {
			d.state.CertificateARN = ""
			d.state.CertificateStatus = ""
		} else if err != nil {
			return fmt.Errorf("failed to describe certificate %s for endpoint reconcile: %w", d.state.CertificateARN, err)
		}
	}

	return nil
}
