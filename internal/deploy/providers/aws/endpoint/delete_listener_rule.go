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
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
)

func (d *Deployer) deleteListenerRule(ctx context.Context) error {
	if d.state.ListenerRuleARN == "" {
		if err := d.discoverEndpointListenerRule(ctx); err != nil {
			return err
		}
	}
	if d.state.ListenerRuleARN == "" {
		return nil
	}

	elbv2Client, err := d.newELBV2ClientForRegion()
	if err != nil {
		return err
	}

	_, err = elbv2Client.DeleteRule(ctx, &elasticloadbalancingv2.DeleteRuleInput{
		RuleArn: aws.String(d.state.ListenerRuleARN),
	})
	if err != nil {
		if isNotFoundError(err) {
			d.state.ListenerRuleARN = ""
			return nil
		}
		return fmt.Errorf("failed to delete listener rule: %w", err)
	}

	d.state.ListenerRuleARN = ""
	return nil
}
