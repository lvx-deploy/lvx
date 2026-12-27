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
	"lvx-deploy/internal/awsapierr"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
)

const sgDeleteRetryDelay = asgDeletePollInterval

// deleteServiceSecurityGroup deletes the service's EC2 security group.
//
// The operation is idempotent: if the group ID is unset or the group is no
// longer found it returns nil. On a DependencyViolation (e.g. an ENI still
// attached while instances finish termination) it retries until asgDeleteTimeout.
func (d *Deployer) deleteServiceSecurityGroup(ctx context.Context) error {
	if d.state.SecurityGroupID == "" {
		return nil
	}

	ec2Client, err := d.ec2Client()
	if err != nil {
		return err
	}

	deadline := time.Now().Add(asgDeleteTimeout)
	var lastErr error

	for {
		_, err = ec2Client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{
			GroupId: aws.String(d.state.SecurityGroupID),
		})
		if err == nil {
			return nil
		}
		if awsapierr.NotFound(err) {
			return nil
		}
		if !awsapierr.DependencyInUse(err) {
			return fmt.Errorf("failed to delete service security group %s: %w", d.state.SecurityGroupID, err)
		}

		lastErr = err
		if time.Now().After(deadline) {
			break
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("cancelled while waiting to delete service security group %s: %w", d.state.SecurityGroupID, ctx.Err())
		case <-time.After(sgDeleteRetryDelay):
		}
	}

	return fmt.Errorf("failed to delete service security group %s after waiting %s: %w", d.state.SecurityGroupID, asgDeleteTimeout, lastErr)
}
