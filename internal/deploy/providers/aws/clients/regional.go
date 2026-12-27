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

// Package clients constructs typed AWS SDK clients from an authenticated session.
package clients

import (
	"fmt"
	"regexp"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/wafv2"
)

// Regional is a single set of reusable clients for one explicit AWS region.
// IAM is global within a partition; it uses the region to select that partition.
// S3 is regional, including bucket operations.
type Regional struct {
	Region         string
	EC2            *ec2.Client
	ELBV2          *elasticloadbalancingv2.Client
	ACM            *acm.Client
	S3             *s3.Client
	IAM            *iam.Client
	ECR            *ecr.Client
	AutoScaling    *autoscaling.Client
	CloudWatchLogs *cloudwatchlogs.Client
	WAF            *wafv2.Client
}

var regionPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)+-[0-9]+$`)

// New uses the caller's prepared config without resolving credentials again.
// The requested region controls every client's SDK options; cfg is not mutated.
func New(cfg aws.Config, region string) (*Regional, error) {
	if !regionPattern.MatchString(region) {
		return nil, fmt.Errorf("a valid explicit AWS region is required")
	}
	cfg.Region = region
	return &Regional{
		Region: region,
		EC2:    ec2.NewFromConfig(cfg), ELBV2: elasticloadbalancingv2.NewFromConfig(cfg),
		ACM: acm.NewFromConfig(cfg), S3: s3.NewFromConfig(cfg), IAM: iam.NewFromConfig(cfg),
		ECR: ecr.NewFromConfig(cfg), AutoScaling: autoscaling.NewFromConfig(cfg), CloudWatchLogs: cloudwatchlogs.NewFromConfig(cfg), WAF: wafv2.NewFromConfig(cfg),
	}, nil
}
