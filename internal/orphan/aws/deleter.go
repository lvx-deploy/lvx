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
	"errors"
	"fmt"

	"strings"
	"time"

	"lvx-deploy/internal/orphan"

	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/ec2"

	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"

	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

// ec2OrphanDeleteAPI lists the EC2 operations needed to delete orphaned resources.
type ec2OrphanDeleteAPI interface {
	DescribeInternetGateways(ctx context.Context, params *ec2.DescribeInternetGatewaysInput, optFns ...func(*ec2.Options)) (*ec2.DescribeInternetGatewaysOutput, error)
	DescribeNetworkInterfaces(ctx context.Context, params *ec2.DescribeNetworkInterfacesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeNetworkInterfacesOutput, error)
	DescribeRouteTables(ctx context.Context, params *ec2.DescribeRouteTablesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeRouteTablesOutput, error)
	DescribeSecurityGroups(ctx context.Context, params *ec2.DescribeSecurityGroupsInput, optFns ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error)
	RevokeSecurityGroupIngress(ctx context.Context, params *ec2.RevokeSecurityGroupIngressInput, optFns ...func(*ec2.Options)) (*ec2.RevokeSecurityGroupIngressOutput, error)
	RevokeSecurityGroupEgress(ctx context.Context, params *ec2.RevokeSecurityGroupEgressInput, optFns ...func(*ec2.Options)) (*ec2.RevokeSecurityGroupEgressOutput, error)
	DeleteSecurityGroup(ctx context.Context, params *ec2.DeleteSecurityGroupInput, optFns ...func(*ec2.Options)) (*ec2.DeleteSecurityGroupOutput, error)
	DisassociateRouteTable(ctx context.Context, params *ec2.DisassociateRouteTableInput, optFns ...func(*ec2.Options)) (*ec2.DisassociateRouteTableOutput, error)
	DeleteRouteTable(ctx context.Context, params *ec2.DeleteRouteTableInput, optFns ...func(*ec2.Options)) (*ec2.DeleteRouteTableOutput, error)
	DeleteSubnet(ctx context.Context, params *ec2.DeleteSubnetInput, optFns ...func(*ec2.Options)) (*ec2.DeleteSubnetOutput, error)
	DetachInternetGateway(ctx context.Context, params *ec2.DetachInternetGatewayInput, optFns ...func(*ec2.Options)) (*ec2.DetachInternetGatewayOutput, error)
	DeleteInternetGateway(ctx context.Context, params *ec2.DeleteInternetGatewayInput, optFns ...func(*ec2.Options)) (*ec2.DeleteInternetGatewayOutput, error)
	DeleteVpc(ctx context.Context, params *ec2.DeleteVpcInput, optFns ...func(*ec2.Options)) (*ec2.DeleteVpcOutput, error)
	DeleteLaunchTemplate(ctx context.Context, params *ec2.DeleteLaunchTemplateInput, optFns ...func(*ec2.Options)) (*ec2.DeleteLaunchTemplateOutput, error)
	TerminateInstances(ctx context.Context, params *ec2.TerminateInstancesInput, optFns ...func(*ec2.Options)) (*ec2.TerminateInstancesOutput, error)
	DeleteNatGateway(ctx context.Context, params *ec2.DeleteNatGatewayInput, optFns ...func(*ec2.Options)) (*ec2.DeleteNatGatewayOutput, error)
	DescribeNatGateways(ctx context.Context, params *ec2.DescribeNatGatewaysInput, optFns ...func(*ec2.Options)) (*ec2.DescribeNatGatewaysOutput, error)
	ReleaseAddress(ctx context.Context, params *ec2.ReleaseAddressInput, optFns ...func(*ec2.Options)) (*ec2.ReleaseAddressOutput, error)
	DescribeImages(ctx context.Context, params *ec2.DescribeImagesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeImagesOutput, error)
	DeregisterImage(ctx context.Context, params *ec2.DeregisterImageInput, optFns ...func(*ec2.Options)) (*ec2.DeregisterImageOutput, error)
	DeleteSnapshot(ctx context.Context, params *ec2.DeleteSnapshotInput, optFns ...func(*ec2.Options)) (*ec2.DeleteSnapshotOutput, error)
}

// elbv2OrphanDeleteAPI lists the ELBv2 operations needed to delete orphaned resources.
type elbv2OrphanDeleteAPI interface {
	DescribeLoadBalancers(ctx context.Context, params *elasticloadbalancingv2.DescribeLoadBalancersInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeLoadBalancersOutput, error)
	DeleteListener(ctx context.Context, params *elasticloadbalancingv2.DeleteListenerInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteListenerOutput, error)
	DeleteRule(ctx context.Context, params *elasticloadbalancingv2.DeleteRuleInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteRuleOutput, error)
	DeleteLoadBalancer(ctx context.Context, params *elasticloadbalancingv2.DeleteLoadBalancerInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteLoadBalancerOutput, error)
	DeleteTargetGroup(ctx context.Context, params *elasticloadbalancingv2.DeleteTargetGroupInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteTargetGroupOutput, error)
	RemoveListenerCertificates(ctx context.Context, params *elasticloadbalancingv2.RemoveListenerCertificatesInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.RemoveListenerCertificatesOutput, error)
}

// acmOrphanDeleteAPI lists the ACM operations needed to delete orphaned certificates.
type acmOrphanDeleteAPI interface {
	DeleteCertificate(ctx context.Context, params *acm.DeleteCertificateInput, optFns ...func(*acm.Options)) (*acm.DeleteCertificateOutput, error)
}

// s3OrphanDeleteAPI lists the S3 operations needed to delete orphaned resources.
type s3OrphanDeleteAPI interface {
	ListObjectsV2(ctx context.Context, params *s3.ListObjectsV2Input, optFns ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
	DeleteObjects(ctx context.Context, params *s3.DeleteObjectsInput, optFns ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error)
	DeleteBucket(ctx context.Context, params *s3.DeleteBucketInput, optFns ...func(*s3.Options)) (*s3.DeleteBucketOutput, error)
}

// asgOrphanDeleteAPI lists the Auto Scaling operations needed to delete orphaned resources.
type asgOrphanDeleteAPI interface {
	DeleteAutoScalingGroup(ctx context.Context, params *autoscaling.DeleteAutoScalingGroupInput, optFns ...func(*autoscaling.Options)) (*autoscaling.DeleteAutoScalingGroupOutput, error)
	DescribeAutoScalingGroups(ctx context.Context, params *autoscaling.DescribeAutoScalingGroupsInput, optFns ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error)
}

// iamOrphanDeleteAPI lists the IAM operations needed to delete orphaned service roles and instance profiles.
type iamOrphanDeleteAPI interface {
	ListAttachedRolePolicies(ctx context.Context, params *iam.ListAttachedRolePoliciesInput, optFns ...func(*iam.Options)) (*iam.ListAttachedRolePoliciesOutput, error)
	DetachRolePolicy(ctx context.Context, params *iam.DetachRolePolicyInput, optFns ...func(*iam.Options)) (*iam.DetachRolePolicyOutput, error)
	ListRolePolicies(ctx context.Context, params *iam.ListRolePoliciesInput, optFns ...func(*iam.Options)) (*iam.ListRolePoliciesOutput, error)
	DeleteRolePolicy(ctx context.Context, params *iam.DeleteRolePolicyInput, optFns ...func(*iam.Options)) (*iam.DeleteRolePolicyOutput, error)
	RemoveRoleFromInstanceProfile(ctx context.Context, params *iam.RemoveRoleFromInstanceProfileInput, optFns ...func(*iam.Options)) (*iam.RemoveRoleFromInstanceProfileOutput, error)
	DeleteInstanceProfile(ctx context.Context, params *iam.DeleteInstanceProfileInput, optFns ...func(*iam.Options)) (*iam.DeleteInstanceProfileOutput, error)
	DeleteRole(ctx context.Context, params *iam.DeleteRoleInput, optFns ...func(*iam.Options)) (*iam.DeleteRoleOutput, error)
}

// vpcBlockerTypes lists the resource types that must be fully deleted before a VPC can be
// removed. If any of these fail during DeleteEach, the vpc record is skipped rather than
// attempted, since AWS will return DependencyViolation anyway.
var vpcBlockerTypes = map[string]bool{
	"nat_gateway":      true,
	"nat_eip":          true,
	"security_group":   true,
	"route_table":      true,
	"subnet":           true,
	"internet_gateway": true,
}

var (
	orphanSGMaxAttempts     = 24 // 24 × 10s = 4 min post-ENI-detach window
	orphanSGRetryDelay      = 10 * time.Second
	orphanSGENITimeout      = 3 * time.Minute
	orphanSGENIPollInterval = 5 * time.Second
	orphanLBMaxAttempts     = 30
	orphanLBPollInterval    = 10 * time.Second
	orphanNATMaxAttempts    = 30
	orphanNATPollInterval   = 10 * time.Second
)

// DeleteResult captures the outcome of deleting one orphaned resource record.
type DeleteResult struct {
	Record  orphan.Record
	Err     error
	Skipped bool // true when deletion was deliberately not attempted (e.g. a VPC blocked by a failed dependency)
	Pending bool // true when AWS accepted deletion but the resource is still deleting asynchronously
	Note    string
}

type pendingDeletionError struct {
	message string
}

func (e *pendingDeletionError) Error() string {
	return e.message
}

// Deleter executes the actual deletion of orphaned AWS resources for a single component.
type Deleter struct {
	projectID              string
	componentID            string
	ec2                    ec2OrphanDeleteAPI
	elbv2                  elbv2OrphanDeleteAPI
	asg                    asgOrphanDeleteAPI
	s3                     s3OrphanDeleteAPI
	iam                    iamOrphanDeleteAPI
	secretsManager         secretsManagerOrphanDeleteAPI
	acm                    acmOrphanDeleteAPI
	httpsListenerARN       string
	deleteBootstrapStackFn func(ctx context.Context, stackName string) error
}

// secretsManagerOrphanDeleteAPI lists the Secrets Manager operations needed to delete orphaned resources.
type secretsManagerOrphanDeleteAPI interface {
	DeleteSecret(ctx context.Context, params *secretsmanager.DeleteSecretInput, optFns ...func(*secretsmanager.Options)) (*secretsmanager.DeleteSecretOutput, error)
}

// NewDeleter creates a Deleter for the given project and component. elbv2, asg, s3, iam, sm,
// may be nil when their resource types are absent from the records.
func NewDeleter(projectID, componentID string, ec2Client ec2OrphanDeleteAPI, elbv2Client elbv2OrphanDeleteAPI, s3Client s3OrphanDeleteAPI, asgClient asgOrphanDeleteAPI, iamClient iamOrphanDeleteAPI, smClient secretsManagerOrphanDeleteAPI) (*Deleter, error) {
	projectID = strings.TrimSpace(projectID)
	componentID = strings.TrimSpace(componentID)
	if projectID == "" {
		return nil, fmt.Errorf("project ID is required")
	}
	if componentID == "" {
		return nil, fmt.Errorf("component ID is required")
	}
	if ec2Client == nil {
		return nil, fmt.Errorf("ec2 client is required")
	}
	return &Deleter{
		projectID:      projectID,
		componentID:    componentID,
		ec2:            ec2Client,
		elbv2:          elbv2Client,
		asg:            asgClient,
		s3:             s3Client,
		iam:            iamClient,
		secretsManager: smClient,
	}, nil
}

// NewAllDeleter creates a Deleter that can delete records across multiple components.
// Unlike NewDeleter, no componentID binding is enforced - any record may be deleted.
func NewAllDeleter(projectID string, ec2Client ec2OrphanDeleteAPI, elbv2Client elbv2OrphanDeleteAPI, s3Client s3OrphanDeleteAPI, asgClient asgOrphanDeleteAPI, iamClient iamOrphanDeleteAPI, smClient secretsManagerOrphanDeleteAPI) (*Deleter, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("project ID is required")
	}
	if ec2Client == nil {
		return nil, fmt.Errorf("ec2 client is required")
	}
	return &Deleter{
		projectID:      projectID,
		componentID:    "",
		ec2:            ec2Client,
		elbv2:          elbv2Client,
		asg:            asgClient,
		s3:             s3Client,
		iam:            iamClient,
		secretsManager: smClient,
	}, nil
}

// WithACM attaches an ACM client used to delete orphaned certificates.
func (d *Deleter) WithACM(client acmOrphanDeleteAPI) *Deleter {
	if d != nil {
		d.acm = client
	}
	return d
}

// WithBootstrapStackDeleter registers an operator-credential deleter for bootstrap stacks.
func (d *Deleter) WithBootstrapStackDeleter(fn func(ctx context.Context, stackName string) error) *Deleter {
	if d != nil {
		d.deleteBootstrapStackFn = fn
	}
	return d
}

// WithHTTPSListenerARN sets the project HTTPS listener used to detach in-use certificates.
func (d *Deleter) WithHTTPSListenerARN(arn string) *Deleter {
	if d != nil {
		d.httpsListenerARN = strings.TrimSpace(arn)
	}
	return d
}

// Delete deletes every record in the provided slice in order. Records must be sorted
// by DeletionOrder ascending so that dependents are removed before their dependencies.
// The records returned by ScanByComponentID are already sorted.
func (d *Deleter) Delete(ctx context.Context, records []orphan.Record) error {
	for _, record := range records {
		if record.ResourceType == ResourceTypeModelS3DeliverableMissing {
			continue
		}
		if err := d.deleteRecord(ctx, record); err != nil {
			var pendingErr *pendingDeletionError
			if errors.As(err, &pendingErr) {
				continue
			}
			return err
		}
	}
	return nil
}

// DeleteEach deletes every record in order. For each record that will be attempted,
// onStart is invoked first (so the caller can display a "in progress" indicator), then
// the deletion runs, then onResult is invoked with the outcome. For skipped records
// (e.g. a VPC blocked by a failed dependency), only onResult is invoked with Skipped: true.
// Deletion continues even on failure.
func (d *Deleter) DeleteEach(ctx context.Context, records []orphan.Record, onStart func(orphan.Record), onResult func(DeleteResult)) {
	failedTypes := make(map[string]bool)
	for _, record := range records {
		if record.ResourceType == ResourceTypeModelS3DeliverableMissing {
			onResult(DeleteResult{Record: record, Skipped: true})
			continue
		}
		if record.ResourceType == "vpc" {
			blocked := false
			for t := range vpcBlockerTypes {
				if failedTypes[t] {
					blocked = true
					break
				}
			}
			if blocked {
				onResult(DeleteResult{Record: record, Skipped: true})
				continue
			}
		}
		onStart(record)
		err := d.deleteRecord(ctx, record)
		var pendingErr *pendingDeletionError
		if errors.As(err, &pendingErr) {
			onResult(DeleteResult{Record: record, Pending: true, Note: pendingErr.message})
			continue
		}
		if err != nil {
			failedTypes[record.ResourceType] = true
		}
		onResult(DeleteResult{Record: record, Err: err})
	}
}

func (d *Deleter) deleteRecord(ctx context.Context, record orphan.Record) error {
	// Safety: reject any record that doesn't belong to this component.
	if d.componentID != "" && record.ComponentID != d.componentID {
		return fmt.Errorf("record %s has component ID %q, expected %q - refusing to delete",
			record.ResourceID, record.ComponentID, d.componentID)
	}

	switch record.ResourceType {
	case "listener":
		return d.deleteListener(ctx, record.ResourceID)
	case "listener_rule":
		return d.deleteListenerRule(ctx, record.ResourceID)
	case "load_balancer":
		return d.deleteLoadBalancer(ctx, record.ResourceID)
	case "target_group":
		return d.deleteTargetGroup(ctx, record.ResourceID)
	case "nat_gateway":
		return d.deleteNatGateway(ctx, record.ResourceID)
	case "nat_eip":
		return d.releaseNatEIP(ctx, record.ResourceID)
	case "security_group":
		return d.deleteSecurityGroup(ctx, record.ResourceID)
	case "launch_template":
		return d.deleteLaunchTemplate(ctx, record.ResourceID)
	case "auto_scaling_group":
		return d.deleteAutoScalingGroup(ctx, record.ResourceID)
	case "route_table":
		return d.deleteRouteTable(ctx, record.ResourceID)
	case "subnet":
		return d.deleteSubnet(ctx, record.ResourceID)
	case "internet_gateway":
		return d.deleteInternetGateway(ctx, record.ResourceID)
	case "vpc":
		return d.deleteVPC(ctx, record.ResourceID)
	case "project_storage_bucket":
		return d.deleteStagingBucket(ctx, record.ResourceID)
	case "iam_role":
		return d.deleteServiceIAMRole(ctx, record.ResourceID)
	case "ephemeral_instance":
		return d.deleteEphemeralInstance(ctx, record.ResourceID)
	case "ami":
		return d.deleteAMI(ctx, record.ResourceID)
	case ResourceTypeModelS3Deliverable,
		ResourceTypeModelS3Task,
		ResourceTypeImageS3Task,
		ResourceTypeServiceAuthManifest:
		return d.deleteS3Prefix(ctx, record.ResourceID)
	case ResourceTypeModelS3DeliverableMissing:
		// Advisory only - nothing to delete.
		return nil
	case "docker_hub_secret":
		return d.deleteDockerHubSecret(ctx, record.ResourceID)
	case "hugging_face_secret":
		return d.deleteHuggingFaceSecret(ctx, record.ResourceID)
	case "key_secret":
		return d.deleteKeySecret(ctx, record.ResourceID)
	case "certificate":
		return d.deleteCertificate(ctx, record.ResourceID)
	case "bootstrap_stack":
		return d.deleteBootstrapStack(ctx, record.Name)
	default:
		return fmt.Errorf("unknown resource type %q for resource %s", record.ResourceType, record.ResourceID)
	}
}

// ─── ELBv2 ───────────────────────────────────────────────────────────────────

// ─── EC2 ─────────────────────────────────────────────────────────────────────

// ─── S3 ──────────────────────────────────────────────────────────────────────

// ─── IAM ─────────────────────────────────────────────────────────────────────

// ─── ACM ─────────────────────────────────────────────────────────────────────

// ─── Secrets Manager ─────────────────────────────────────────────────────────
