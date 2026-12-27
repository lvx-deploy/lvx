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

package network

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"lvx-deploy/internal/defaults"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/wafv2"
	wafv2types "github.com/aws/aws-sdk-go-v2/service/wafv2/types"
)

const (
	edgeWAFRateRuleName           = "lvx-rate-limit"
	edgeWAFManagedRuleName        = "lvx-aws-common"
	edgeWAFAssociateAttempts      = 60
	edgeWAFAssociateRetryInterval = 3 * time.Second
)

type EdgeWAFAPI interface {
	GetWebACLForResource(ctx context.Context, params *wafv2.GetWebACLForResourceInput, optFns ...func(*wafv2.Options)) (*wafv2.GetWebACLForResourceOutput, error)
	GetWebACL(ctx context.Context, params *wafv2.GetWebACLInput, optFns ...func(*wafv2.Options)) (*wafv2.GetWebACLOutput, error)
	ListWebACLs(ctx context.Context, params *wafv2.ListWebACLsInput, optFns ...func(*wafv2.Options)) (*wafv2.ListWebACLsOutput, error)
	CreateWebACL(ctx context.Context, params *wafv2.CreateWebACLInput, optFns ...func(*wafv2.Options)) (*wafv2.CreateWebACLOutput, error)
	UpdateWebACL(ctx context.Context, params *wafv2.UpdateWebACLInput, optFns ...func(*wafv2.Options)) (*wafv2.UpdateWebACLOutput, error)
	DeleteWebACL(ctx context.Context, params *wafv2.DeleteWebACLInput, optFns ...func(*wafv2.Options)) (*wafv2.DeleteWebACLOutput, error)
	AssociateWebACL(ctx context.Context, params *wafv2.AssociateWebACLInput, optFns ...func(*wafv2.Options)) (*wafv2.AssociateWebACLOutput, error)
	DisassociateWebACL(ctx context.Context, params *wafv2.DisassociateWebACLInput, optFns ...func(*wafv2.Options)) (*wafv2.DisassociateWebACLOutput, error)
	ListTagsForResource(ctx context.Context, params *wafv2.ListTagsForResourceInput, optFns ...func(*wafv2.Options)) (*wafv2.ListTagsForResourceOutput, error)
	TagResource(ctx context.Context, params *wafv2.TagResourceInput, optFns ...func(*wafv2.Options)) (*wafv2.TagResourceOutput, error)
}

func (d *Deployer) wafClient() (EdgeWAFAPI, error) {
	clients, err := d.clientsForRegion()
	if err != nil {
		return nil, err
	}
	if clients.WAF == nil {
		return nil, fmt.Errorf("network WAF client is not configured")
	}
	return clients.WAF, nil
}

func (d *Deployer) edgeWAFRateLimitPerFiveMin() int {
	limit := d.network.Plan.Edge.WAF.RateLimitPerFiveMin
	if limit < 1 {
		return defaults.DefaultEdgeWAFRateLimitPerFiveMin
	}
	return limit
}

func (d *Deployer) edgeWAFTagMap() map[string]string {
	return d.lvxTagMap("edge_waf", nil)
}

func edgeWAFVisibilityConfig(metricName string) *wafv2types.VisibilityConfig {
	return &wafv2types.VisibilityConfig{
		CloudWatchMetricsEnabled: true,
		SampledRequestsEnabled:   true,
		MetricName:               aws.String(metricName),
	}
}

func edgeWAFRuleSet(rateLimit int64, policy ...string) []wafv2types.Rule {
	rules := []wafv2types.Rule{
		{
			Name:     aws.String(edgeWAFRateRuleName),
			Priority: 0,
			Statement: &wafv2types.Statement{
				RateBasedStatement: &wafv2types.RateBasedStatement{
					Limit:               aws.Int64(rateLimit),
					AggregateKeyType:    wafv2types.RateBasedStatementAggregateKeyTypeIp,
					EvaluationWindowSec: 300,
				},
			},
			Action: &wafv2types.RuleAction{
				Block: &wafv2types.BlockAction{},
			},
			VisibilityConfig: edgeWAFVisibilityConfig(edgeWAFRateRuleName),
		},
		{
			Name:     aws.String(edgeWAFManagedRuleName),
			Priority: 1,
			Statement: &wafv2types.Statement{
				ManagedRuleGroupStatement: &wafv2types.ManagedRuleGroupStatement{
					VendorName: aws.String("AWS"),
					Name:       aws.String("AWSManagedRulesCommonRuleSet"),
				},
			},
			OverrideAction: &wafv2types.OverrideAction{
				None: &wafv2types.NoneAction{},
			},
			VisibilityConfig: edgeWAFVisibilityConfig(edgeWAFManagedRuleName),
		},
	}
	if len(policy) == 0 || policy[0] != "count" {
		return rules
	}
	rules[1].Statement.ManagedRuleGroupStatement.RuleActionOverrides = []wafv2types.RuleActionOverride{
		{
			Name:        aws.String("SizeRestrictions_BODY"),
			ActionToUse: &wafv2types.RuleAction{Count: &wafv2types.CountAction{}},
		},
	}
	exact := func(field *wafv2types.FieldToMatch, value string) wafv2types.Statement {
		return wafv2types.Statement{ByteMatchStatement: &wafv2types.ByteMatchStatement{
			FieldToMatch:         field,
			SearchString:         []byte(value),
			PositionalConstraint: wafv2types.PositionalConstraintExactly,
			TextTransformations:  []wafv2types.TextTransformation{{Priority: 0, Type: wafv2types.TextTransformationTypeNone}},
		}}
	}
	chat := []wafv2types.Statement{
		exact(&wafv2types.FieldToMatch{Method: &wafv2types.Method{}}, "POST"),
		exact(&wafv2types.FieldToMatch{UriPath: &wafv2types.UriPath{}}, "/v1/chat/completions"),
	}
	rules = append(rules, wafv2types.Rule{
		Name:             aws.String("lvx-block-oversize-non-chat"),
		Priority:         2,
		Action:           &wafv2types.RuleAction{Block: &wafv2types.BlockAction{}},
		VisibilityConfig: edgeWAFVisibilityConfig("lvx-block-oversize-non-chat"),
		Statement: &wafv2types.Statement{AndStatement: &wafv2types.AndStatement{Statements: []wafv2types.Statement{
			{LabelMatchStatement: &wafv2types.LabelMatchStatement{
				Key:   aws.String("awswaf:managed:aws:core-rule-set:SizeRestrictions_Body"),
				Scope: wafv2types.LabelMatchScopeLabel,
			}},
			{NotStatement: &wafv2types.NotStatement{Statement: &wafv2types.Statement{
				AndStatement: &wafv2types.AndStatement{Statements: chat},
			}}},
		}}},
	})
	return rules
}

// observedWAFPolicy only accepts a complete known rule shape.
func observedWAFPolicy(rules []wafv2types.Rule) string {
	var common, guard *wafv2types.Rule
	for i := range rules {
		switch aws.ToString(rules[i].Name) {
		case edgeWAFManagedRuleName:
			common = &rules[i]
		case "lvx-block-oversize-non-chat":
			guard = &rules[i]
		}
	}
	if common == nil || common.Priority != 1 || common.Statement == nil || common.Statement.ManagedRuleGroupStatement == nil || common.OverrideAction == nil || common.OverrideAction.None == nil {
		return "unknown"
	}
	group := common.Statement.ManagedRuleGroupStatement
	if aws.ToString(group.VendorName) != "AWS" || aws.ToString(group.Name) != "AWSManagedRulesCommonRuleSet" || group.ScopeDownStatement != nil || len(group.ExcludedRules) != 0 {
		return "unknown"
	}
	if len(group.RuleActionOverrides) == 0 && guard == nil {
		return "strict"
	}
	expected := edgeWAFRuleSet(2000, "count")
	if len(group.RuleActionOverrides) != 1 || !reflect.DeepEqual(group.RuleActionOverrides, expected[1].Statement.ManagedRuleGroupStatement.RuleActionOverrides) || guard == nil || guard.Priority != 2 || guard.Action == nil || guard.Action.Block == nil || !reflect.DeepEqual(guard.Statement, expected[2].Statement) {
		return "unknown"
	}
	return "count"
}

func webACLRateLimitFromRules(rules []wafv2types.Rule) int64 {
	for _, rule := range rules {
		if rule.Statement == nil || rule.Statement.RateBasedStatement == nil {
			continue
		}
		if rule.Name != nil && *rule.Name == edgeWAFRateRuleName {
			return aws.ToInt64(rule.Statement.RateBasedStatement.Limit)
		}
	}
	for _, rule := range rules {
		if rule.Statement != nil && rule.Statement.RateBasedStatement != nil {
			return aws.ToInt64(rule.Statement.RateBasedStatement.Limit)
		}
	}
	return 0
}

func (d *Deployer) reconcileEdgeWAF(ctx context.Context) error {
	if !d.network.Plan.Edge.WAFEnabled() {
		return d.teardownLvxEdgeWAF(ctx)
	}
	if d.state.LoadBalancerArn == "" {
		return fmt.Errorf("load balancer ARN is required before configuring WAF")
	}

	client, err := d.wafClient()
	if err != nil {
		return err
	}

	rateLimit := int64(d.edgeWAFRateLimitPerFiveMin())
	rules := edgeWAFRuleSet(rateLimit, d.network.Plan.Edge.WAF.ChatBodySizePolicy)
	visibility := edgeWAFVisibilityConfig(networkEdgeWAFName(d.provider.ProjectID()))

	aclARN, lockToken, err := d.resolveLvxEdgeWebACL(ctx, client)
	if err != nil {
		return err
	}

	if aclARN == "" {
		created, err := client.CreateWebACL(ctx, &wafv2.CreateWebACLInput{
			Name:  aws.String(networkEdgeWAFName(d.provider.ProjectID())),
			Scope: wafv2types.ScopeRegional,
			DefaultAction: &wafv2types.DefaultAction{
				Allow: &wafv2types.AllowAction{},
			},
			Rules:            rules,
			VisibilityConfig: visibility,
			Tags:             awstags.ToWAFv2Tags(d.edgeWAFTagMap()),
		})
		if err != nil {
			return fmt.Errorf("failed to create edge Web ACL: %w", err)
		}
		aclARN = aws.ToString(created.Summary.ARN)
		lockToken = aws.ToString(created.Summary.LockToken)
	} else {
		_, err = client.UpdateWebACL(ctx, &wafv2.UpdateWebACLInput{
			Name:  aws.String(networkEdgeWAFName(d.provider.ProjectID())),
			Scope: wafv2types.ScopeRegional,
			Id:    aws.String(webACLIDFromARN(aclARN)),
			DefaultAction: &wafv2types.DefaultAction{
				Allow: &wafv2types.AllowAction{},
			},
			Rules:            rules,
			VisibilityConfig: visibility,
			LockToken:        aws.String(lockToken),
		})
		if err != nil {
			return fmt.Errorf("failed to update edge Web ACL: %w", err)
		}
	}

	associatedARN, err := d.webACLARNForResource(ctx, client, d.state.LoadBalancerArn)
	if err != nil {
		return err
	}
	if associatedARN != aclARN {
		if associatedARN != "" && d.isLvxManagedWebACLARN(ctx, client, associatedARN) {
			if err := d.disassociateWebACL(ctx, client, d.state.LoadBalancerArn); err != nil {
				return err
			}
		}
		err = associateWebACLWithRetry(ctx, client, &wafv2.AssociateWebACLInput{
			WebACLArn:   aws.String(aclARN),
			ResourceArn: aws.String(d.state.LoadBalancerArn),
		}, waitEdgeWAFAssociateRetry)
		if err != nil {
			return fmt.Errorf("failed to associate Web ACL with load balancer: %w", err)
		}
	}

	d.state.WebACLArn = aclARN
	d.state.EdgeWAFAssociated = true
	d.state.EdgeWAFRateLimitPerFiveMin = int(rateLimit)
	d.state.EdgeWAFChatBodySizePolicy = "strict"
	if d.network.Plan.Edge.WAF.ChatBodySizePolicy == "count" {
		d.state.EdgeWAFChatBodySizePolicy = "count"
	}
	return nil
}

// A newly created or updated ACL can take time to propagate before WAF can
// associate it with an ALB. Retry only that specific transient response.
func associateWebACLWithRetry(ctx context.Context, client EdgeWAFAPI, input *wafv2.AssociateWebACLInput, wait func(context.Context, time.Duration) error) error {
	for attempt := 0; attempt < edgeWAFAssociateAttempts; attempt++ {
		_, err := client.AssociateWebACL(ctx, input)
		if err == nil {
			return nil
		}
		var unavailable *wafv2types.WAFUnavailableEntityException
		if !errors.As(err, &unavailable) || attempt == edgeWAFAssociateAttempts-1 {
			return err
		}
		if err := wait(ctx, edgeWAFAssociateRetryInterval); err != nil {
			return err
		}
	}
	return nil
}

func waitEdgeWAFAssociateRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (d *Deployer) deleteEdgeWAF(ctx context.Context) error {
	return d.teardownLvxEdgeWAF(ctx)
}

func (d *Deployer) teardownLvxEdgeWAF(ctx context.Context) error {
	if d.state.LoadBalancerArn == "" && d.state.WebACLArn == "" {
		d.clearEdgeWAFState()
		return nil
	}

	client, err := d.wafClient()
	if err != nil {
		return err
	}

	if d.state.LoadBalancerArn != "" {
		associatedARN, err := d.webACLARNForResource(ctx, client, d.state.LoadBalancerArn)
		if err != nil {
			return err
		}
		if associatedARN != "" && d.isLvxManagedWebACLARN(ctx, client, associatedARN) {
			if err := d.disassociateWebACL(ctx, client, d.state.LoadBalancerArn); err != nil {
				return err
			}
		}
	}

	aclARN := d.state.WebACLArn
	if aclARN == "" {
		resolved, _, err := d.resolveLvxEdgeWebACL(ctx, client)
		if err != nil {
			return err
		}
		aclARN = resolved
	}
	if aclARN != "" && d.isLvxManagedWebACLARN(ctx, client, aclARN) {
		if err := d.deleteWebACLByARN(ctx, client, aclARN); err != nil {
			return err
		}
	}

	d.clearEdgeWAFState()
	return nil
}

func (d *Deployer) clearEdgeWAFState() {
	d.state.WebACLArn = ""
	d.state.EdgeWAFAssociated = false
	d.state.EdgeWAFRateLimitPerFiveMin = 0
	d.state.EdgeWAFChatBodySizePolicy = ""
}

func (d *Deployer) deleteWebACLByARN(ctx context.Context, client EdgeWAFAPI, aclARN string) error {
	out, err := client.GetWebACL(ctx, &wafv2.GetWebACLInput{
		Name:  aws.String(networkEdgeWAFName(d.provider.ProjectID())),
		Scope: wafv2types.ScopeRegional,
		Id:    aws.String(webACLIDFromARN(aclARN)),
	})
	if err != nil {
		var notFound *wafv2types.WAFNonexistentItemException
		if errors.As(err, &notFound) {
			return nil
		}
		return fmt.Errorf("failed to load Web ACL for delete: %w", err)
	}

	_, err = client.DeleteWebACL(ctx, &wafv2.DeleteWebACLInput{
		Name:      aws.String(networkEdgeWAFName(d.provider.ProjectID())),
		Scope:     wafv2types.ScopeRegional,
		Id:        aws.String(webACLIDFromARN(aclARN)),
		LockToken: out.LockToken,
	})
	if err != nil {
		return fmt.Errorf("failed to delete edge Web ACL: %w", err)
	}
	return nil
}

func (d *Deployer) disassociateWebACL(ctx context.Context, client EdgeWAFAPI, resourceARN string) error {
	_, err := client.DisassociateWebACL(ctx, &wafv2.DisassociateWebACLInput{
		ResourceArn: aws.String(resourceARN),
	})
	if err != nil {
		return fmt.Errorf("failed to disassociate Web ACL from load balancer: %w", err)
	}
	return nil
}

func (d *Deployer) webACLARNForResource(ctx context.Context, client EdgeWAFAPI, resourceARN string) (string, error) {
	if resourceARN == "" {
		return "", nil
	}
	out, err := client.GetWebACLForResource(ctx, &wafv2.GetWebACLForResourceInput{
		ResourceArn: aws.String(resourceARN),
	})
	if err != nil {
		var notFound *wafv2types.WAFNonexistentItemException
		if errors.As(err, &notFound) {
			return "", nil
		}
		return "", fmt.Errorf("failed to describe Web ACL association: %w", err)
	}
	if out.WebACL == nil {
		return "", nil
	}
	return aws.ToString(out.WebACL.ARN), nil
}

func (d *Deployer) resolveLvxEdgeWebACL(ctx context.Context, client EdgeWAFAPI) (arn, lockToken string, err error) {
	if d.state.WebACLArn != "" {
		out, getErr := client.GetWebACL(ctx, &wafv2.GetWebACLInput{
			Name:  aws.String(networkEdgeWAFName(d.provider.ProjectID())),
			Scope: wafv2types.ScopeRegional,
			Id:    aws.String(webACLIDFromARN(d.state.WebACLArn)),
		})
		if getErr == nil && out.WebACL != nil {
			return aws.ToString(out.WebACL.ARN), aws.ToString(out.LockToken), nil
		}
	}

	nextMarker := (*string)(nil)
	for {
		listOut, listErr := client.ListWebACLs(ctx, &wafv2.ListWebACLsInput{
			Scope:      wafv2types.ScopeRegional,
			Limit:      aws.Int32(100),
			NextMarker: nextMarker,
		})
		if listErr != nil {
			return "", "", fmt.Errorf("failed to list Web ACLs: %w", listErr)
		}
		for _, summary := range listOut.WebACLs {
			if summary.Name == nil || *summary.Name != networkEdgeWAFName(d.provider.ProjectID()) {
				continue
			}
			arn := aws.ToString(summary.ARN)
			if !d.isLvxManagedWebACLARN(ctx, client, arn) {
				continue
			}
			out, getErr := client.GetWebACL(ctx, &wafv2.GetWebACLInput{
				Name:  summary.Name,
				Scope: wafv2types.ScopeRegional,
				Id:    summary.Id,
			})
			if getErr != nil {
				return "", "", fmt.Errorf("failed to load Web ACL %q: %w", arn, getErr)
			}
			return aws.ToString(out.WebACL.ARN), aws.ToString(out.LockToken), nil
		}
		if listOut.NextMarker == nil || *listOut.NextMarker == "" {
			break
		}
		nextMarker = listOut.NextMarker
	}
	return "", "", nil
}

func webACLIDFromARN(arn string) string {
	if arn == "" {
		return ""
	}
	if idx := strings.LastIndex(arn, "/"); idx >= 0 && idx+1 < len(arn) {
		return arn[idx+1:]
	}
	return ""
}

func (d *Deployer) isLvxManagedWebACLARN(ctx context.Context, client EdgeWAFAPI, aclARN string) bool {
	if aclARN == "" {
		return false
	}
	out, err := client.ListTagsForResource(ctx, &wafv2.ListTagsForResourceInput{
		ResourceARN: aws.String(aclARN),
	})
	if err != nil {
		return false
	}
	tagMap := map[string]string{}
	if out.TagInfoForResource != nil {
		for _, tag := range out.TagInfoForResource.TagList {
			if tag.Key != nil && tag.Value != nil {
				tagMap[*tag.Key] = *tag.Value
			}
		}
	}
	return awstags.BelongsToDeployProject(tagMap, d.provider.ProjectID())
}

func (d *Deployer) observeEdgeWAF(ctx context.Context) error {
	if d.state.LoadBalancerArn == "" {
		d.clearEdgeWAFState()
		return nil
	}

	client, err := d.wafClient()
	if err != nil {
		return err
	}

	associatedARN, err := d.webACLARNForResource(ctx, client, d.state.LoadBalancerArn)
	if err != nil {
		return err
	}
	if associatedARN == "" || !d.isLvxManagedWebACLARN(ctx, client, associatedARN) {
		if d.state.WebACLArn != "" && d.isLvxManagedWebACLARN(ctx, client, d.state.WebACLArn) {
			// ACL exists but is not associated with the ALB.
			d.state.EdgeWAFAssociated = false
			return nil
		}
		d.clearEdgeWAFState()
		return nil
	}

	out, err := client.GetWebACL(ctx, &wafv2.GetWebACLInput{
		Name:  aws.String(networkEdgeWAFName(d.provider.ProjectID())),
		Scope: wafv2types.ScopeRegional,
		Id:    aws.String(webACLIDFromARN(associatedARN)),
	})
	if err != nil {
		return fmt.Errorf("failed to load associated Web ACL: %w", err)
	}

	d.state.WebACLArn = associatedARN
	d.state.EdgeWAFAssociated = true
	d.state.EdgeWAFChatBodySizePolicy = "unknown"
	if out.WebACL != nil {
		d.state.EdgeWAFChatBodySizePolicy = observedWAFPolicy(out.WebACL.Rules)
		d.state.EdgeWAFRateLimitPerFiveMin = int(webACLRateLimitFromRules(out.WebACL.Rules))
	}
	return nil
}
