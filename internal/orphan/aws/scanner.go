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
	"fmt"
	"sort"
	"strings"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/orphan"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	asgtypes "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbv2types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	iamtypes "github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
)

// Deletion order constants. Lower values must be deleted before higher values.
const (
	deletionOrderListener      = 1
	deletionOrderLoadBalancer  = 2
	deletionOrderTargetGroup   = 3
	deletionOrderNATGateway    = 4
	deletionOrderNATEIP        = 5
	deletionOrderSecurityGroup = 6
	deletionOrderRouteTable    = 7
	deletionOrderSubnet        = 8
	deletionOrderInternetGW    = 9
	deletionOrderVPC           = 10
	deletionOrderStagingBucket = 11

	// Service resource deletion order follows ELB-attached resources.
	// Services must be torn down before their underlying network infrastructure.
	// ASG must be deleted before the Launch Template it references.
	// Listener rules must be deleted before the target group they forward to.
	// IAM roles are deleted last - after the ASG that uses the instance profile is gone.
	//
	// Ephemeral staging worker instances are terminated alongside ASGs - both must be
	// gone before their shared security groups can be deleted.
	deletionOrderEphemeralInstance       = 12
	deletionOrderServiceAutoScalingGroup = 12
	deletionOrderServiceLaunchTemplate   = 13
	deletionOrderServiceListenerRule     = 14
	deletionOrderEndpointListenerRule    = 14
	// Orphan ACM certs delete after listener rules; ACM fails if still attached
	// to the shared HTTPS listener (deleter detaches once then retries).
	deletionOrderCertificate          = 15
	deletionOrderServiceTargetGroup   = 15
	deletionOrderServiceSecurityGroup = 16
	deletionOrderServiceIAMRole       = 17

	// Image AMIs are deleted after services; orphaned AMIs have no dependents
	// once all services referencing them are gone.
	deletionOrderImageAMI = 18
	// Model/runtime/image S3 artifact cleanup (class-aware).
	deletionOrderModelS3Task         = 18
	deletionOrderImageS3Task         = 18
	deletionOrderServiceAuthManifest = 18
	deletionOrderModelS3Deliverable  = 19
	// Advisory missing-deliverable records sort last; prune skips them.
	deletionOrderModelS3Missing = 99
)

// EC2ScannerAPI captures the read-only EC2 operations needed for orphan scans.
type EC2ScannerAPI interface {
	DescribeVpcs(ctx context.Context, params *ec2.DescribeVpcsInput, optFns ...func(*ec2.Options)) (*ec2.DescribeVpcsOutput, error)
	DescribeInternetGateways(ctx context.Context, params *ec2.DescribeInternetGatewaysInput, optFns ...func(*ec2.Options)) (*ec2.DescribeInternetGatewaysOutput, error)
	DescribeSubnets(ctx context.Context, params *ec2.DescribeSubnetsInput, optFns ...func(*ec2.Options)) (*ec2.DescribeSubnetsOutput, error)
	DescribeRouteTables(ctx context.Context, params *ec2.DescribeRouteTablesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeRouteTablesOutput, error)
	DescribeSecurityGroups(ctx context.Context, params *ec2.DescribeSecurityGroupsInput, optFns ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error)
	DescribeLaunchTemplates(ctx context.Context, params *ec2.DescribeLaunchTemplatesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeLaunchTemplatesOutput, error)
	DescribeImages(ctx context.Context, params *ec2.DescribeImagesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeImagesOutput, error)
	DescribeInstances(ctx context.Context, params *ec2.DescribeInstancesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error)
	DescribeAddresses(ctx context.Context, params *ec2.DescribeAddressesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeAddressesOutput, error)
	DescribeNatGateways(ctx context.Context, params *ec2.DescribeNatGatewaysInput, optFns ...func(*ec2.Options)) (*ec2.DescribeNatGatewaysOutput, error)
}

// ELBv2ScannerAPI captures the read-only ELBv2 operations needed for orphan scans.
type ELBv2ScannerAPI interface {
	DescribeLoadBalancers(ctx context.Context, params *elasticloadbalancingv2.DescribeLoadBalancersInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeLoadBalancersOutput, error)
	DescribeListeners(ctx context.Context, params *elasticloadbalancingv2.DescribeListenersInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeListenersOutput, error)
	DescribeRules(ctx context.Context, params *elasticloadbalancingv2.DescribeRulesInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeRulesOutput, error)
	DescribeTargetGroups(ctx context.Context, params *elasticloadbalancingv2.DescribeTargetGroupsInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTargetGroupsOutput, error)
	DescribeTags(ctx context.Context, params *elasticloadbalancingv2.DescribeTagsInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTagsOutput, error)
}

// ASGScannerAPI captures the read-only Auto Scaling operations needed for orphan scans.
type ASGScannerAPI interface {
	DescribeAutoScalingGroups(ctx context.Context, params *autoscaling.DescribeAutoScalingGroupsInput, optFns ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error)
}

// S3ScannerAPI captures the read-only S3 operations needed for orphan scans.
type S3ScannerAPI interface {
	GetBucketTagging(ctx context.Context, params *s3.GetBucketTaggingInput, optFns ...func(*s3.Options)) (*s3.GetBucketTaggingOutput, error)
	ListObjectsV2(ctx context.Context, params *s3.ListObjectsV2Input, optFns ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
}

// IAMScannerAPI captures the read-only IAM operations needed for orphan scans.
type IAMScannerAPI interface {
	ListRoleTags(ctx context.Context, params *iam.ListRoleTagsInput, optFns ...func(*iam.Options)) (*iam.ListRoleTagsOutput, error)
}

// SecretsManagerScannerAPI captures the read-only Secrets Manager operations needed for orphan scans.
type SecretsManagerScannerAPI interface {
	DescribeSecret(ctx context.Context, params *secretsmanager.DescribeSecretInput, optFns ...func(*secretsmanager.Options)) (*secretsmanager.DescribeSecretOutput, error)
}

// ACMScannerAPI captures the read-only ACM operations needed for orphan certificate scans.
type ACMScannerAPI interface {
	ListCertificates(ctx context.Context, params *acm.ListCertificatesInput, optFns ...func(*acm.Options)) (*acm.ListCertificatesOutput, error)
	ListTagsForCertificate(ctx context.Context, params *acm.ListTagsForCertificateInput, optFns ...func(*acm.Options)) (*acm.ListTagsForCertificateOutput, error)
}

// Scanner finds orphaned AWS resources for a single project and region.
type Scanner struct {
	projectID             string
	region                string
	networkPresent        bool
	networkResources      NetworkResources
	project               ProjectResources
	serviceIDs            map[string]struct{}
	endpointIDs           map[string]struct{}
	imageIDs              map[string]struct{}
	imageTaskIDs          map[string]struct{}
	modelIDs              map[string]struct{}
	modelTaskIDs          map[string]struct{}
	readyModelIDs         map[string]struct{}
	certificateARNs       map[string]struct{}
	keySecretARNs         map[string]struct{}
	keyIDs                map[string]struct{}
	serviceRoleCandidates map[string]struct{}
	ec2                   EC2ScannerAPI
	elbv2                 ELBv2ScannerAPI
	asg                   ASGScannerAPI
	s3                    S3ScannerAPI
	iam                   IAMScannerAPI
	secretsManager        SecretsManagerScannerAPI
	acm                   ACMScannerAPI
	cfn                   CFNScannerAPI
}

func NewScanner(projectID string, region string, networkPresent bool, networkResources NetworkResources, project ProjectResources, ec2Client EC2ScannerAPI) (*Scanner, error) {
	return NewScannerWithAll(projectID, region, networkPresent, networkResources, project, ClaimSets{}, ec2Client, nil, nil, nil, nil, nil)
}

// NewScannerWithAll creates a Scanner with all service clients. elbv2Client, asgClient,
// s3Client, iamClient, and smClient may be nil; those resource types are simply
// skipped when absent.
func NewScannerWithAll(projectID string, region string, networkPresent bool, networkResources NetworkResources, project ProjectResources, claims ClaimSets, ec2Client EC2ScannerAPI, elbv2Client ELBv2ScannerAPI, s3Client S3ScannerAPI, asgClient ASGScannerAPI, iamClient IAMScannerAPI, smClient SecretsManagerScannerAPI) (*Scanner, error) {
	projectID = strings.TrimSpace(projectID)
	region = strings.TrimSpace(region)
	if projectID == "" {
		return nil, fmt.Errorf("project ID is required")
	}
	if region == "" {
		return nil, fmt.Errorf("region is required")
	}
	if ec2Client == nil {
		return nil, fmt.Errorf("ec2 client is required")
	}

	return &Scanner{
		projectID:             projectID,
		region:                region,
		networkPresent:        networkPresent,
		networkResources:      networkResources,
		project:               project,
		serviceIDs:            toClaimSet(claims.ServiceIDs),
		endpointIDs:           toClaimSet(claims.EndpointIDs),
		imageIDs:              toClaimSet(claims.ImageIDs),
		imageTaskIDs:          toClaimSet(claims.ImageTaskIDs),
		modelIDs:              toClaimSet(claims.ModelIDs),
		modelTaskIDs:          toClaimSet(claims.ModelTaskIDs),
		readyModelIDs:         toClaimSet(claims.ReadyModelIDs),
		certificateARNs:       toClaimSet(claims.CertificateARNs),
		keySecretARNs:         toClaimSet(claims.KeySecretARNs),
		keyIDs:                toClaimSet(claims.KeyIDs),
		serviceRoleCandidates: make(map[string]struct{}),
		ec2:                   ec2Client,
		elbv2:                 elbv2Client,
		asg:                   asgClient,
		s3:                    s3Client,
		iam:                   iamClient,
		secretsManager:        smClient,
	}, nil
}

// WithACM attaches an ACM client used to scan for orphaned certificates.
func (s *Scanner) WithACM(client ACMScannerAPI) *Scanner {
	if s != nil {
		s.acm = client
	}
	return s
}

func (s *Scanner) Scan(ctx context.Context) (*orphan.ScanResult, error) {
	result := &orphan.ScanResult{
		Provider:  "aws",
		Region:    s.region,
		ProjectID: s.projectID,
		Records:   []orphan.Record{},
	}

	if err := s.prepareServiceRoleCandidates(ctx); err != nil {
		return nil, err
	}

	collectors := []scanCollector{
		s.scanVPCs,
		s.scanInternetGateways,
		s.scanSubnets,
		s.scanRouteTables,
		s.scanNatGateways,
		s.scanNatElasticIPs,
		s.scanSecurityGroups,
		s.scanServiceSecurityGroups,
		s.scanServiceLaunchTemplates,
		s.scanImages,
		s.scanEphemeralInstances,
	}

	if s.asg != nil {
		collectors = append(collectors, s.scanServiceAutoScalingGroups)
	}

	if s.elbv2 != nil {
		collectors = append(collectors,
			s.scanLoadBalancers,
			s.scanListeners,
			s.scanServiceListenerRules,
			s.scanTargetGroups,
		)
	}

	if s.s3 != nil {
		collectors = append(collectors, s.scanStagingBuckets)
		collectors = append(collectors, s.scanModelPrefixes)
		collectors = append(collectors, s.scanModelTaskPrefixes)
		collectors = append(collectors, s.scanModelDeliverableIntegrity)
		collectors = append(collectors, s.scanImageTaskPrefixes)
		collectors = append(collectors, s.scanServiceAuthManifests)
	}

	if s.iam != nil {
		collectors = append(collectors, s.scanServiceIAMRoles)
	}

	if s.secretsManager != nil {
		collectors = append(collectors, s.scanDockerHubSecrets)
		collectors = append(collectors, s.scanHuggingFaceSecrets)
		collectors = append(collectors, s.scanKeySecrets)
	}

	if s.acm != nil {
		collectors = append(collectors, s.scanCertificates)
	}

	if s.cfn != nil {
		collectors = append(collectors, s.scanBootstrapStack)
	}

	records, scanned, err := runScanCollectors(ctx, collectors)
	if err != nil {
		return nil, err
	}
	result.Scanned += scanned
	result.Records = append(result.Records, records...)

	sort.Slice(result.Records, func(i int, j int) bool {
		if result.Records[i].DeletionOrder != result.Records[j].DeletionOrder {
			return result.Records[i].DeletionOrder < result.Records[j].DeletionOrder
		}
		return result.Records[i].ResourceID < result.Records[j].ResourceID
	})

	result.OrphanCount = len(result.Records)
	return result, nil
}

// ScanByComponentID returns orphan records for the single component with the given ID.
// It scans all resource types and returns only those tagged with componentID.
func (s *Scanner) ScanByComponentID(ctx context.Context, componentID string) (*orphan.ScanResult, error) {
	componentID = strings.TrimSpace(componentID)
	if componentID == "" {
		return nil, fmt.Errorf("component ID is required")
	}

	full, err := s.Scan(ctx)
	if err != nil {
		return nil, err
	}

	filtered := make([]orphan.Record, 0)
	for _, r := range full.Records {
		if r.ComponentID == componentID {
			filtered = append(filtered, r)
		}
	}

	return &orphan.ScanResult{
		Provider:    full.Provider,
		Region:      full.Region,
		ProjectID:   full.ProjectID,
		Scanned:     full.Scanned,
		OrphanCount: len(filtered),
		Records:     filtered,
	}, nil
}

func (s *Scanner) orphanRecord(resourceType string, resourceID string, tagMap map[string]string, deletionOrder int) (orphan.Record, bool) {
	// Network is a singleton. A resource is orphaned when no network is present in state.
	if s.networkPresent {
		return orphan.Record{}, false
	}

	return orphan.Record{
		Provider:      "aws",
		Region:        s.region,
		Service:       "ec2",
		ResourceType:  resourceType,
		ResourceID:    resourceID,
		Name:          strings.TrimSpace(tagMap["Name"]),
		ComponentID:   "network",
		Reason:        orphan.ReasonNetworkNotInState,
		DeletionOrder: deletionOrder,
		Tags:          tagMap,
	}, true
}

func (s *Scanner) hasManagedTags(tagMap map[string]string) bool {
	return awstags.BelongsToDeployProject(tagMap, s.projectID)
}

func (s *Scanner) baseFilters() []ec2types.Filter {
	return []ec2types.Filter{
		{Name: aws.String(awstags.TagFilterName("managed")), Values: []string{"true"}},
		{Name: aws.String(awstags.TagFilterName("project_id")), Values: []string{s.projectID}},
		{Name: aws.String(awstags.TagFilterName("component")), Values: []string{"network"}},
	}
}

func toASGTagMap(tags []asgtypes.TagDescription) map[string]string {
	m := make(map[string]string, len(tags))
	for _, tag := range tags {
		if tag.Key == nil || tag.Value == nil {
			continue
		}
		m[*tag.Key] = *tag.Value
	}
	return m
}

func toTagMap(tags []ec2types.Tag) map[string]string {
	m := make(map[string]string, len(tags))
	for _, tag := range tags {
		if tag.Key == nil || tag.Value == nil {
			continue
		}
		m[*tag.Key] = *tag.Value
	}
	return m
}

func toELBv2TagMap(tags []elbv2types.Tag) map[string]string {
	m := make(map[string]string, len(tags))
	for _, tag := range tags {
		if tag.Key == nil || tag.Value == nil {
			continue
		}
		m[*tag.Key] = *tag.Value
	}
	return m
}

func toS3TagMap(tags []s3types.Tag) map[string]string {
	m := make(map[string]string, len(tags))
	for _, tag := range tags {
		if tag.Key == nil || tag.Value == nil {
			continue
		}
		m[*tag.Key] = *tag.Value
	}
	return m
}

func isS3NoSuchTagSetError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "NoSuchTagSet")
}

func isS3PermanentRedirectError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "PermanentRedirect") || strings.Contains(err.Error(), "StatusCode: 301")
}

func isS3BucketNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "NoSuchBucket") || strings.Contains(msg, "NotFound")
}

func hasAWSErrorCode(err error, code string) bool {
	if err == nil || code == "" {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), strings.ToLower(code))
}

func toIAMTagMap(tags []iamtypes.Tag) map[string]string {
	m := make(map[string]string, len(tags))
	for _, tag := range tags {
		if tag.Key == nil || tag.Value == nil {
			continue
		}
		m[*tag.Key] = *tag.Value
	}
	return m
}

func toSMTagMap(tags []smtypes.Tag) map[string]string {
	result := make(map[string]string, len(tags))
	for _, tag := range tags {
		if tag.Key != nil && tag.Value != nil {
			result[*tag.Key] = *tag.Value
		}
	}
	return result
}
