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

// Package awsconsole builds links to deployed resources in the AWS console.
package awsconsole

import (
	"net/url"
	"strings"

	"lvx-deploy/internal/awsregion"
)

// Origin returns the regional console origin, or empty for unknown console domains.
func Origin(region string) string {
	region = strings.TrimSpace(region)
	if !awsregion.Recognized(region) {
		return ""
	}
	switch {
	case strings.HasPrefix(region, "cn-"):
		return "https://" + region + ".console.amazonaws.cn"
	case strings.HasPrefix(region, "us-gov-"):
		return "https://" + region + ".console.amazonaws-us-gov.com"
	case strings.HasPrefix(region, "eusc-"):
		return "https://" + region + ".console.amazonaws-eusc.eu"
	case strings.Contains(region, "-iso"):
		return ""
	default:
		return "https://" + region + ".console.aws.amazon.com"
	}
}

// EC2 uses semicolon-separated parameters in the fragment. Escape delimiters
// within resource names and encode spaces as %20, since this isn't a form.
func ec2Details(region, route, id string) string {
	region, id = strings.TrimSpace(region), strings.TrimSpace(id)
	origin := Origin(region)
	if origin == "" || id == "" {
		return ""
	}
	return origin + "/ec2/home?region=" + region + "#" + route + strings.ReplaceAll(url.QueryEscape(id), "+", "%20")
}

// AMI returns the regional EC2 image details URL, or empty when metadata is missing.
func AMI(region, imageID string) string {
	return ec2Details(region, "ImageDetails:imageId=", imageID)
}

// AutoScalingGroup returns the regional group details URL, or empty when metadata is missing.
func AutoScalingGroup(region, name string) string {
	link := ec2Details(region, "AutoScalingGroupDetails:id=", name)
	if link == "" {
		return ""
	}
	return link + ";view=details"
}
