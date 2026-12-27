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
	"github.com/aws/aws-sdk-go-v2/service/ec2"
)

// deleteLaunchTemplate deletes the service's EC2 Launch Template.
//
// The operation is idempotent: if the template ID is unset or the template is
// no longer found it returns nil without error.
func (d *Deployer) deleteLaunchTemplate(ctx context.Context) error {
	if d.state.LaunchTemplateID == "" {
		return nil
	}

	ec2Client, err := d.ec2Client()
	if err != nil {
		return err
	}

	_, err = ec2Client.DeleteLaunchTemplate(ctx, &ec2.DeleteLaunchTemplateInput{
		LaunchTemplateId: aws.String(d.state.LaunchTemplateID),
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete launch template %s: %w", d.state.LaunchTemplateID, err)
	}

	return nil
}
