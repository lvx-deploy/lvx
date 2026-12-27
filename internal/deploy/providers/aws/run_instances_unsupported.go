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
	"errors"
	"fmt"
	"sort"
	"strings"

	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	smithy "github.com/aws/smithy-go"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/ec2offer"
)

func isUnsupportedConfigError(err error) bool {
	return awsapierr.HasCode(err, "Unsupported")
}

func explainUnsupported(instanceType, region string, subnetAZ map[string]string, subnetIDs []string, zones map[string]struct{}, regionTypes map[string]struct{}, shapes []ec2offer.GPUShape, apiErr error, withRequestID bool, lookupErr error) error {
	instanceType = strings.TrimSpace(instanceType)
	if instanceType == "" {
		instanceType = "this instance type"
	}
	region = strings.TrimSpace(region)
	if region == "" {
		region = "this region"
	}

	if lookupErr != nil || zones == nil {
		return fmt.Errorf("%s", unsupportedConfigMessage(instanceType, region, "", apiErr, withRequestID))
	}
	if len(zones) == 0 {
		if regionTypes == nil {
			return fmt.Errorf("%s is not offered in %s.", instanceType, region)
		}
		return fmt.Errorf("%s", ec2offer.NotOfferedMessage(instanceType, region, shapes, regionTypes))
	}

	subnetZones := subnetZonesInOrder(subnetIDs, subnetAZ)
	var offeredHere []string
	for _, az := range subnetZones {
		if _, ok := zones[az]; ok {
			offeredHere = append(offeredHere, az)
		}
	}
	if len(subnetZones) > 0 && len(offeredHere) == 0 {
		msg := fmt.Sprintf("%s is not offered in %s, where the project public subnets are.", instanceType, strings.Join(subnetZones, ", "))
		if elsewhere := zonesOutside(zones, subnetZones); len(elsewhere) > 0 {
			msg += " It is offered in " + strings.Join(elsewhere, ", ") + "."
		}
		return fmt.Errorf("%s", msg)
	}
	az := ""
	if len(offeredHere) > 0 {
		az = offeredHere[0]
	} else if len(subnetZones) == 1 {
		az = subnetZones[0]
	}
	return fmt.Errorf("%s", unsupportedConfigMessage(instanceType, region, az, apiErr, withRequestID))
}

func unsupportedConfigMessage(instanceType, region, az string, apiErr error, withRequestID bool) string {
	where := region
	if az != "" {
		where = az
	}
	msg := fmt.Sprintf("EC2 rejected the %s launch configuration in %s", instanceType, where)
	if detail := apiErrorMessage(apiErr); detail != "" {
		msg += ": " + detail
	} else {
		msg += "."
	}
	if withRequestID {
		if id := ec2RequestID(apiErr); id != "" {
			msg += "\nRequest ID: " + id
		}
	}
	return msg
}

func apiErrorMessage(err error) string {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		return strings.TrimSpace(apiErr.ErrorMessage())
	}
	return ""
}

func ec2RequestID(err error) string {
	var resp *awshttp.ResponseError
	if errors.As(err, &resp) {
		return strings.TrimSpace(resp.ServiceRequestID())
	}
	return ""
}

func subnetZonesInOrder(subnetIDs []string, subnetAZ map[string]string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, id := range subnetIDs {
		az := strings.TrimSpace(subnetAZ[id])
		if az == "" {
			continue
		}
		if _, ok := seen[az]; ok {
			continue
		}
		seen[az] = struct{}{}
		out = append(out, az)
	}
	return out
}

func zonesOutside(zones map[string]struct{}, subnetZones []string) []string {
	inSubnet := map[string]struct{}{}
	for _, az := range subnetZones {
		inSubnet[az] = struct{}{}
	}
	var out []string
	for az := range zones {
		if _, ok := inSubnet[az]; ok {
			continue
		}
		out = append(out, az)
	}
	sort.Strings(out)
	return out
}
