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

package tags

import (
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	acmtypes "github.com/aws/aws-sdk-go-v2/service/acm/types"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	elbv2types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	wafv2types "github.com/aws/aws-sdk-go-v2/service/wafv2/types"
)

// Context contains LVX Deploy metadata used to build standardized cloud tags.
type Context struct {
	ProjectID   string
	Component   string
	ComponentID string
	LinkedIDs   map[string]string
	Resource    string
}

// BuildLvxTagMap returns standardized lvx-deploy:* tags for a resource.
func BuildLvxTagMap(ctx Context) map[string]string {
	tagMap := map[string]string{
		KeyManaged: "true",
	}

	if ctx.ProjectID != "" {
		tagMap[KeyProjectID] = ctx.ProjectID
	}

	if ctx.Component != "" {
		tagMap[KeyComponent] = ctx.Component

		if ctx.ComponentID != "" {
			tagMap[componentIDTagKey(ctx.Component)] = ctx.ComponentID
		}
	}

	if ctx.Resource != "" {
		tagMap[KeyResource] = ctx.Resource
	}

	for key, value := range ctx.LinkedIDs {
		if value == "" {
			continue
		}
		tagMap[NormalizeTagKey(key)] = value
	}

	return tagMap
}

// WithName returns a copy of tagMap with the Name tag included.
func WithName(tagMap map[string]string, name string) map[string]string {
	result := cloneMap(tagMap)
	if name != "" {
		result["Name"] = name
	}
	return result
}

// ToEC2Tags converts a key/value map to EC2 tag types.
func ToEC2Tags(tagMap map[string]string) []ec2types.Tag {
	keys := sortedKeys(tagMap)
	tags := make([]ec2types.Tag, 0, len(keys))

	for _, key := range keys {
		tags = append(tags, ec2types.Tag{
			Key:   aws.String(key),
			Value: aws.String(tagMap[key]),
		})
	}

	return tags
}

// ToWAFv2Tags converts a key/value map to WAFv2 tag types.
func ToWAFv2Tags(tagMap map[string]string) []wafv2types.Tag {
	keys := sortedKeys(tagMap)
	tags := make([]wafv2types.Tag, 0, len(keys))

	for _, key := range keys {
		tags = append(tags, wafv2types.Tag{
			Key:   aws.String(key),
			Value: aws.String(tagMap[key]),
		})
	}

	return tags
}

// ToELBV2Tags converts a key/value map to ELBv2 tag types.
func ToELBV2Tags(tagMap map[string]string) []elbv2types.Tag {
	keys := sortedKeys(tagMap)
	tags := make([]elbv2types.Tag, 0, len(keys))

	for _, key := range keys {
		tags = append(tags, elbv2types.Tag{
			Key:   aws.String(key),
			Value: aws.String(tagMap[key]),
		})
	}

	return tags
}

// ToACMTags converts a key/value map to ACM tag types.
func ToACMTags(tagMap map[string]string) []acmtypes.Tag {
	keys := sortedKeys(tagMap)
	tags := make([]acmtypes.Tag, 0, len(keys))

	for _, key := range keys {
		tags = append(tags, acmtypes.Tag{
			Key:   aws.String(key),
			Value: aws.String(tagMap[key]),
		})
	}

	return tags
}

// ToS3Tags converts a key/value map to S3 tag types.
func ToS3Tags(tagMap map[string]string) []s3types.Tag {
	keys := sortedKeys(tagMap)
	tags := make([]s3types.Tag, 0, len(keys))

	for _, key := range keys {
		tags = append(tags, s3types.Tag{
			Key:   aws.String(key),
			Value: aws.String(tagMap[key]),
		})
	}

	return tags
}

// EC2TagSpecifications builds EC2 TagSpecifications from a key/value map.
func EC2TagSpecifications(resourceType ec2types.ResourceType, tagMap map[string]string) []ec2types.TagSpecification {
	return []ec2types.TagSpecification{
		{
			ResourceType: resourceType,
			Tags:         ToEC2Tags(tagMap),
		},
	}
}

func componentIDTagKey(component string) string {
	component = strings.TrimSpace(component)
	if component == "" {
		return Key("component_id")
	}

	if strings.HasSuffix(component, "_id") {
		return Key(component)
	}

	return Key(component + "_id")
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func cloneMap(m map[string]string) map[string]string {
	cloned := make(map[string]string, len(m))
	for key, value := range m {
		cloned[key] = value
	}
	return cloned
}
