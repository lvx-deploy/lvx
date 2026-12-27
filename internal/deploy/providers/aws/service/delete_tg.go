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

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
)

// deleteServiceTargetGroup deletes the ALB target group for the service.
//
// The operation is idempotent: if the ARN is unset or the group is no longer
// found it returns nil without error.
func (d *Deployer) deleteServiceTargetGroup(ctx context.Context) error {
	if d.state.TargetGroupARN == "" {
		return nil
	}

	elbv2Client, err := d.elbClient()
	if err != nil {
		return err
	}

	_, err = elbv2Client.DeleteTargetGroup(ctx, &elasticloadbalancingv2.DeleteTargetGroupInput{
		TargetGroupArn: aws.String(d.state.TargetGroupARN),
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete service target group: %w", err)
	}

	return nil
}
