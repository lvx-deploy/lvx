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
	"context"
	"testing"

	"lvx-deploy/internal/orphan"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	acmtypes "github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/smithy-go"
)

type fakeACMScanner struct {
	summaries []acmtypes.CertificateSummary
	tags      map[string][]acmtypes.Tag
}

func (f *fakeACMScanner) ListCertificates(context.Context, *acm.ListCertificatesInput, ...func(*acm.Options)) (*acm.ListCertificatesOutput, error) {
	return &acm.ListCertificatesOutput{CertificateSummaryList: f.summaries}, nil
}

func (f *fakeACMScanner) ListTagsForCertificate(_ context.Context, in *acm.ListTagsForCertificateInput, _ ...func(*acm.Options)) (*acm.ListTagsForCertificateOutput, error) {
	arn := aws.ToString(in.CertificateArn)
	return &acm.ListTagsForCertificateOutput{Tags: f.tags[arn]}, nil
}

type fakeACMDeleter struct {
	deleted []string
	err     error
	errOnce error
	calls   int
}

func (f *fakeACMDeleter) DeleteCertificate(_ context.Context, in *acm.DeleteCertificateInput, _ ...func(*acm.Options)) (*acm.DeleteCertificateOutput, error) {
	f.calls++
	f.deleted = append(f.deleted, aws.ToString(in.CertificateArn))
	if f.errOnce != nil && f.calls == 1 {
		err := f.errOnce
		f.errOnce = nil
		return nil, err
	}
	return &acm.DeleteCertificateOutput{}, f.err
}

type fakeELBv2Detach struct {
	removed []string
}

func (f *fakeELBv2Detach) DescribeLoadBalancers(context.Context, *elasticloadbalancingv2.DescribeLoadBalancersInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeLoadBalancersOutput, error) {
	return &elasticloadbalancingv2.DescribeLoadBalancersOutput{}, nil
}
func (f *fakeELBv2Detach) DeleteListener(context.Context, *elasticloadbalancingv2.DeleteListenerInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteListenerOutput, error) {
	return &elasticloadbalancingv2.DeleteListenerOutput{}, nil
}
func (f *fakeELBv2Detach) DeleteRule(context.Context, *elasticloadbalancingv2.DeleteRuleInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteRuleOutput, error) {
	return &elasticloadbalancingv2.DeleteRuleOutput{}, nil
}
func (f *fakeELBv2Detach) DeleteLoadBalancer(context.Context, *elasticloadbalancingv2.DeleteLoadBalancerInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteLoadBalancerOutput, error) {
	return &elasticloadbalancingv2.DeleteLoadBalancerOutput{}, nil
}
func (f *fakeELBv2Detach) DeleteTargetGroup(context.Context, *elasticloadbalancingv2.DeleteTargetGroupInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteTargetGroupOutput, error) {
	return &elasticloadbalancingv2.DeleteTargetGroupOutput{}, nil
}
func (f *fakeELBv2Detach) RemoveListenerCertificates(_ context.Context, in *elasticloadbalancingv2.RemoveListenerCertificatesInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.RemoveListenerCertificatesOutput, error) {
	for _, c := range in.Certificates {
		f.removed = append(f.removed, aws.ToString(c.CertificateArn))
	}
	return &elasticloadbalancingv2.RemoveListenerCertificatesOutput{}, nil
}

type resourceInUseError struct{}

func (resourceInUseError) Error() string                 { return "ResourceInUseException" }
func (resourceInUseError) ErrorCode() string             { return "ResourceInUseException" }
func (resourceInUseError) ErrorMessage() string          { return "Certificate is in use" }
func (resourceInUseError) ErrorFault() smithy.ErrorFault { return smithy.FaultClient }

func TestScanCertificates_ReportsUnclaimedProjectCert(t *testing.T) {
	claimed := "arn:aws:acm:us-west-2:1:certificate/claimed"
	orphanARN := "arn:aws:acm:us-west-2:1:certificate/orphan"
	acmClient := &fakeACMScanner{
		summaries: []acmtypes.CertificateSummary{
			{CertificateArn: aws.String(claimed)},
			{CertificateArn: aws.String(orphanARN)},
			{CertificateArn: aws.String("arn:aws:acm:us-west-2:1:certificate/other-project")},
		},
		tags: map[string][]acmtypes.Tag{
			claimed: {
				{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")},
				{Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test")},
				{Key: aws.String("lvx-deploy:component"), Value: aws.String("network")},
				{Key: aws.String("lvx-deploy:hostname"), Value: aws.String("api.example.com")},
			},
			orphanARN: {
				{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")},
				{Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test")},
				{Key: aws.String("lvx-deploy:component"), Value: aws.String("network")},
				{Key: aws.String("lvx-deploy:hostname"), Value: aws.String("old.example.com")},
			},
			"arn:aws:acm:us-west-2:1:certificate/other-project": {
				{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")},
				{Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-other")},
				{Key: aws.String("lvx-deploy:component"), Value: aws.String("network")},
			},
		},
	}

	scanner := &Scanner{
		projectID:       "prj-test",
		region:          "us-west-2",
		certificateARNs: toClaimSet([]string{claimed}),
		acm:             acmClient,
	}

	records, scanned, err := scanner.scanCertificates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if scanned != 3 {
		t.Fatalf("scanned=%d want 3", scanned)
	}
	if len(records) != 1 {
		t.Fatalf("records=%d want 1: %+v", len(records), records)
	}
	got := records[0]
	if got.ResourceID != orphanARN {
		t.Fatalf("ResourceID=%q", got.ResourceID)
	}
	if got.ResourceType != "certificate" {
		t.Fatalf("ResourceType=%q", got.ResourceType)
	}
	if got.ComponentID != "network" {
		t.Fatalf("ComponentID=%q", got.ComponentID)
	}
	if got.Reason != orphan.ReasonCertificateNotInState {
		t.Fatalf("Reason=%q", got.Reason)
	}
	if got.DeletionOrder != deletionOrderCertificate {
		t.Fatalf("DeletionOrder=%d", got.DeletionOrder)
	}
	if got.Name != "old.example.com" {
		t.Fatalf("Name=%q", got.Name)
	}
}

func TestDeleteCertificate_DetachesThenRetries(t *testing.T) {
	acmClient := &fakeACMDeleter{errOnce: resourceInUseError{}}
	elb := &fakeELBv2Detach{}
	deleter := &Deleter{
		acm:              acmClient,
		elbv2:            elb,
		httpsListenerARN: "arn:listener:https",
	}

	if err := deleter.deleteCertificate(context.Background(), "arn:cert:orphan"); err != nil {
		t.Fatalf("deleteCertificate: %v", err)
	}
	if acmClient.calls != 2 {
		t.Fatalf("DeleteCertificate calls=%d want 2", acmClient.calls)
	}
	if len(elb.removed) != 1 || elb.removed[0] != "arn:cert:orphan" {
		t.Fatalf("removed=%v", elb.removed)
	}
}

func TestDeleteCertificate_IgnoresNotFound(t *testing.T) {
	acmClient := &fakeACMDeleter{err: &acmtypes.ResourceNotFoundException{Message: aws.String("gone")}}
	deleter := &Deleter{acm: acmClient}
	if err := deleter.deleteCertificate(context.Background(), "arn:cert:missing"); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}
