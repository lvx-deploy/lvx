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

package service

import (
	"context"
	"fmt"
	"time"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	iamtypes "github.com/aws/aws-sdk-go-v2/service/iam/types"
)

const (
	// ec2TrustPolicy is the assume-role policy granting EC2 instances rights to use the role.
	ec2TrustPolicy = `{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Principal": { "Service": "ec2.amazonaws.com" },
      "Action": "sts:AssumeRole"
    }
  ]
}`

	// ssmManagedPolicyARN grants SSM Session Manager access (needed for ssh-less instance access).
	ssmManagedPolicyARN = "arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore"
)

// serviceManagedPolicyARNs are attached to every service instance role.
var serviceManagedPolicyARNs = []string{ssmManagedPolicyARN}

// createIAMRole creates the IAM role and instance profile for the service.
func (d *Deployer) createIAMRole(ctx context.Context) error {
	iamClient, err := d.iamClient()
	if err != nil {
		return err
	}

	roleName := iamRoleName(d.provider.ProjectID(), d.service.ID)
	profileName := iamInstanceProfileName(d.provider.ProjectID(), d.service.ID)

	roleARN, err := d.ensureIAMRole(ctx, iamClient, roleName)
	if err != nil {
		return err
	}

	if err := d.attachManagedPolicies(ctx, iamClient, roleName); err != nil {
		return err
	}

	if err := d.ensureServiceLogsInlinePolicy(ctx, iamClient, roleName); err != nil {
		return err
	}

	if err := d.ensureServiceAuthInlinePolicy(ctx, iamClient, roleName); err != nil {
		return err
	}

	if err := d.ensureInstanceProfile(ctx, iamClient, profileName, roleName); err != nil {
		return err
	}

	d.state.IAMRoleARN = roleARN
	d.state.AuthPolicyPresent = true
	d.state.LogsPolicyUsageOK = true
	return nil
}

func (d *Deployer) ensureIAMRole(ctx context.Context, iamClient IAMMutationAPI, roleName string) (string, error) {
	tagMap := awstags.WithName(d.lvxTagMap("iam_role", nil), roleName)

	// Attempt to create the role. If it already exists, fetch and return its ARN.
	out, err := iamClient.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(roleName),
		AssumeRolePolicyDocument: aws.String(ec2TrustPolicy),
		Description:              aws.String(fmt.Sprintf("LVX Deploy service role for %s", d.service.Label())),
		Tags:                     toIAMRoleTags(tagMap),
	})
	if err != nil {
		if !awsapierr.HasCode(err, "EntityAlreadyExists") {
			return "", fmt.Errorf("failed to create IAM role %q: %w", roleName, err)
		}

		// Role already exists - fetch its ARN.
		existing, getErr := iamClient.GetRole(ctx, &iam.GetRoleInput{
			RoleName: aws.String(roleName),
		})
		if getErr != nil {
			return "", fmt.Errorf("IAM role %q already exists but could not be fetched: %w", roleName, getErr)
		}

		return aws.ToString(existing.Role.Arn), nil
	}

	return aws.ToString(out.Role.Arn), nil
}

func (d *Deployer) attachManagedPolicies(ctx context.Context, iamClient IAMMutationAPI, roleName string) error {
	for _, policyARN := range serviceManagedPolicyARNs {
		_, err := iamClient.AttachRolePolicy(ctx, &iam.AttachRolePolicyInput{
			RoleName:  aws.String(roleName),
			PolicyArn: aws.String(policyARN),
		})
		if err != nil {
			return fmt.Errorf("failed to attach managed policy %q to role %q: %w", policyARN, roleName, err)
		}
	}

	return nil
}

const serviceLogsInlinePolicyName = "lvx-service-cloudwatch-logs"
const serviceAuthInlinePolicyName = "lvx-service-auth-access"

func (d *Deployer) ensureServiceLogsInlinePolicy(ctx context.Context, iamClient IAMMutationAPI, roleName string) error {
	doc := buildServiceCloudWatchLogsPolicy(d.provider.ProjectID(), d.service.ID)
	_, err := iamClient.PutRolePolicy(ctx, &iam.PutRolePolicyInput{
		RoleName:       aws.String(roleName),
		PolicyName:     aws.String(serviceLogsInlinePolicyName),
		PolicyDocument: aws.String(doc),
	})
	if err != nil {
		return fmt.Errorf("failed to put CloudWatch Logs inline policy on role %q: %w", roleName, err)
	}
	return nil
}

func (d *Deployer) ensureServiceAuthInlinePolicy(ctx context.Context, iamClient IAMMutationAPI, roleName string) error {
	bucket := d.provider.StagingBucket()
	if bucket == "" {
		return fmt.Errorf("project staging bucket is not set; ensure project storage is deployed before creating service IAM")
	}
	doc := buildServiceAuthAccessPolicy(bucket, d.provider.ProjectID(), d.service.ID)
	_, err := iamClient.PutRolePolicy(ctx, &iam.PutRolePolicyInput{
		RoleName:       aws.String(roleName),
		PolicyName:     aws.String(serviceAuthInlinePolicyName),
		PolicyDocument: aws.String(doc),
	})
	if err != nil {
		return fmt.Errorf("failed to put auth access inline policy on role %q: %w", roleName, err)
	}
	return nil
}

// buildServiceCloudWatchLogsPolicy grants the instance role permission to ship
// boot and container logs to the per-service CloudWatch log group, and usage events
// to the usage log group. The usage statement deliberately omits logs:CreateLogGroup:
// the deploy step owns that group (tags + retention), so a missing group makes the
// agent fail visibly instead of creating an untagged group that never expires.
func buildServiceCloudWatchLogsPolicy(projectID, serviceID string) string {
	group := defaults.CloudWatchServiceLogGroup(projectID, serviceID)
	usageGroup := defaults.CloudWatchServiceUsageLogGroup(projectID, serviceID)
	return fmt.Sprintf(`{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": [
        "logs:CreateLogGroup",
        "logs:CreateLogStream",
        "logs:PutLogEvents",
        "logs:DescribeLogStreams"
      ],
      "Resource": [
        "arn:aws:logs:*:*:log-group:%s",
        "arn:aws:logs:*:*:log-group:%s:*"
      ]
    },
    {
      "Effect": "Allow",
      "Action": [
        "logs:CreateLogStream",
        "logs:PutLogEvents",
        "logs:DescribeLogStreams"
      ],
      "Resource": [
        "arn:aws:logs:*:*:log-group:%s",
        "arn:aws:logs:*:*:log-group:%s:*"
      ]
    }
  ]
}`, group, group, usageGroup, usageGroup)
}

// buildServiceAuthAccessPolicy grants read access to the service auth manifest in S3
// and GetSecretValue for project API key secrets (plaintext tokens are never in the policy).
func buildServiceAuthAccessPolicy(bucket, projectID, serviceID string) string {
	objectKey := defaults.ServiceAuthManifestKey(serviceID)
	secretPrefix := fmt.Sprintf("%s/%s/keys/*", defaults.ProjectSecretsNamespace, projectID)
	return fmt.Sprintf(`{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": ["s3:GetObject"],
      "Resource": "arn:aws:s3:::%s/%s"
    },
    {
      "Effect": "Allow",
      "Action": ["secretsmanager:GetSecretValue"],
      "Resource": "arn:aws:secretsmanager:*:*:secret:%s"
    },
    {
      "Effect": "Allow",
      "Action": ["s3:GetObject", "s3:PutObject"],
      "Resource": "arn:aws:s3:::%s/.lvx-deploy/scaling/%s/*"
    },
    {
      "Effect": "Allow",
      "Action": ["elasticloadbalancing:DescribeTargetHealth"],
      "Resource": "*"
    },
    {
      "Effect": "Allow",
      "Action": ["cloudwatch:PutMetricData"],
      "Resource": "*",
      "Condition": {"StringEquals": {"cloudwatch:namespace": "LVXDeploy/Service"}}
    }
  ]
}`, bucket, objectKey, secretPrefix, bucket, serviceID)
}

func (d *Deployer) ensureInstanceProfile(ctx context.Context, iamClient IAMMutationAPI, profileName, roleName string) error {
	// Create the instance profile.
	_, err := iamClient.CreateInstanceProfile(ctx, &iam.CreateInstanceProfileInput{
		InstanceProfileName: aws.String(profileName),
		Tags:                toIAMRoleTags(d.lvxTagMap("instance_profile", nil)),
	})
	if err != nil && !awsapierr.HasCode(err, "EntityAlreadyExists") {
		return fmt.Errorf("failed to create instance profile %q: %w", profileName, err)
	}

	// Add the role to the profile (idempotent if the pair already exists).
	_, err = iamClient.AddRoleToInstanceProfile(ctx, &iam.AddRoleToInstanceProfileInput{
		InstanceProfileName: aws.String(profileName),
		RoleName:            aws.String(roleName),
	})
	if err != nil && !awsapierr.HasCode(err, "LimitExceeded") {
		// LimitExceeded is returned when the role is already added to the profile.
		return fmt.Errorf("failed to add role %q to instance profile %q: %w", roleName, profileName, err)
	}

	if err := waitForInstanceProfileReadiness(ctx, iamClient, profileName, roleName); err != nil {
		return err
	}

	return nil
}

func waitForInstanceProfileReadiness(ctx context.Context, iamClient IAMMutationAPI, profileName, roleName string) error {
	const (
		maxWait     = 90 * time.Second
		initialWait = 2 * time.Second
		maxBackoff  = 10 * time.Second
	)

	deadline := time.Now().Add(maxWait)
	backoff := initialWait

	for {
		out, err := iamClient.GetInstanceProfile(ctx, &iam.GetInstanceProfileInput{
			InstanceProfileName: aws.String(profileName),
		})
		if err == nil {
			if instanceProfileHasRole(out.InstanceProfile, roleName) {
				return nil
			}
		} else if !awsapierr.NotFound(err) {
			return fmt.Errorf("failed to verify instance profile %q readiness: %w", profileName, err)
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("instance profile %q is not ready for EC2 after %s", profileName, maxWait)
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("instance profile readiness check canceled for %q: %w", profileName, ctx.Err())
		case <-time.After(backoff):
		}

		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func instanceProfileHasRole(profile *iamtypes.InstanceProfile, roleName string) bool {
	if profile == nil {
		return false
	}

	for _, role := range profile.Roles {
		if aws.ToString(role.RoleName) == roleName {
			return true
		}
	}

	return false
}

// toIAMRoleTags converts a tag map to the IAM SDK Tag slice.
func toIAMRoleTags(tagMap map[string]string) []iamtypes.Tag {
	tags := make([]iamtypes.Tag, 0, len(tagMap))
	for k, v := range tagMap {
		k, v := k, v
		tags = append(tags, iamtypes.Tag{Key: aws.String(k), Value: aws.String(v)})
	}
	return tags
}
