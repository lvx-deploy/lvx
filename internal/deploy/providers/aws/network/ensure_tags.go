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
	"fmt"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/service/ec2"
)

// ec2TagAPI is the CreateTags surface used when adopting or healing EC2 resources.
type ec2TagAPI interface {
	CreateTags(ctx context.Context, params *ec2.CreateTagsInput, optFns ...func(*ec2.Options)) (*ec2.CreateTagsOutput, error)
}

// applyEC2LvxTags ensures an EC2 resource carries LVX ownership tags.
// Call this on adopt/reuse paths where Create* TagSpecifications were not applied.
func (d *Deployer) applyEC2LvxTags(ctx context.Context, client ec2TagAPI, resourceID, resource string, linkedIDs map[string]string, name string) error {
	if resourceID == "" {
		return nil
	}
	if client == nil {
		return fmt.Errorf("ec2 client is required to apply lvx tags to %s", resource)
	}

	tagMap := d.lvxTagMap(resource, linkedIDs)
	if name != "" {
		tagMap = awstags.WithName(tagMap, name)
	}

	_, err := client.CreateTags(ctx, &ec2.CreateTagsInput{
		Resources: []string{resourceID},
		Tags:      awstags.ToEC2Tags(tagMap),
	})
	if err != nil {
		return fmt.Errorf("failed to apply lvx tags to %s %s: %w", resource, resourceID, err)
	}
	return nil
}
