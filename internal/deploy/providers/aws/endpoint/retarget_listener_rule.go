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

	"lvx-deploy/internal/httprouting"
)

func (d *Deployer) retargetListenerRule(ctx context.Context) error {
	elbv2Client, err := d.newELBV2ClientForRegion()
	if err != nil {
		return err
	}
	return d.retargetListenerRuleWithClient(ctx, elbv2Client)
}

func (d *Deployer) retargetListenerRuleWithClient(ctx context.Context, elbv2Client listenerRuleAPI) error {
	ruleARN := strings.TrimSpace(d.state.ListenerRuleARN)
	desiredTG := strings.TrimSpace(d.state.TargetGroupARN)
	if ruleARN == "" {
		return fmt.Errorf("listener rule ARN is required before retargeting")
	}
	if desiredTG == "" {
		return fmt.Errorf("service target group ARN is required before retargeting")
	}
	if d.networkRef == nil || !httprouting.EndpointEdgeRoutingCurrent(d.networkRef, d.endpoint) {
		return fmt.Errorf("endpoint edge routing is not current; listener rule must be recreated")
	}

	observedTG, err := d.describeListenerRuleForwardTarget(ctx, elbv2Client, ruleARN)
	if err != nil {
		return fmt.Errorf("failed to describe listener rule %s: %w", ruleARN, err)
	}
	d.state.ObservedRuleTargetGroupARN = observedTG
	if observedTG != "" && observedTG == desiredTG {
		return nil
	}
	if err := modifyListenerRuleForwardTarget(ctx, elbv2Client, ruleARN, desiredTG); err != nil {
		return err
	}
	d.state.ObservedRuleTargetGroupARN = desiredTG
	return nil
}
