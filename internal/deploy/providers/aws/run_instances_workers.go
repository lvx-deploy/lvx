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
	"lvx-deploy/internal/deploy/deployment"
	"strings"
	"time"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/ec2quota"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
)

const maxIAMProfileRunRetries = 6

type runInstancesAPI interface {
	RunInstances(ctx context.Context, params *ec2.RunInstancesInput, optFns ...func(*ec2.Options)) (*ec2.RunInstancesOutput, error)
}

func isInsufficientInstanceCapacityError(err error) bool {
	return awsapierr.HasCode(err, "InsufficientInstanceCapacity")
}

func orderSubnetCandidatesPrimaryFirst(primary string, subnets []string) []string {
	seen := make(map[string]struct{}, len(subnets)+1)
	var out []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	add(primary)
	for _, id := range subnets {
		add(id)
	}
	return out
}

// stagingWorkerSubnetCandidates returns public subnet IDs to try for ephemeral worker
// launch, with primarySubnetID first when set.
func (p *Provider) stagingWorkerSubnetCandidates(primarySubnetID string) []string {
	primarySubnetID = strings.TrimSpace(primarySubnetID)
	if p.project == nil || p.project.Network == nil {
		if primarySubnetID != "" {
			return []string{primarySubnetID}
		}
		return nil
	}
	all, err := deploy.StagingPublicSubnetIDsFromNetwork(p.project.Network)
	if err != nil || len(all) == 0 {
		if primarySubnetID != "" {
			return []string{primarySubnetID}
		}
		return nil
	}
	return orderSubnetCandidatesPrimaryFirst(primarySubnetID, all)
}

// workerOfferingCheck compares a failed RunInstances call with instance types
// offered in the project region and in each public subnet's availability zone.
type workerOfferingCheck struct {
	Region          string
	SubnetAZ        map[string]string
	Lookup          func(ctx context.Context, instanceType string) (zones []string, regionTypes map[string]struct{}, shapes []ec2offer.GPUShape, err error)
	ResolveSubnetAZ func(ctx context.Context, subnetIDs []string) (map[string]string, error)
	WithRequestID   bool
	ModelStaging    bool
}

// runWorkerInstances launches one EC2 instance, retrying IAM profile propagation on the
// same subnet and failing over to the next subnet on InsufficientInstanceCapacity.
// Unsupported fails over only when another public subnet is in an availability zone
// that offers the instance type.
func runWorkerInstances(
	ctx context.Context,
	client runInstancesAPI,
	input *ec2.RunInstancesInput,
	subnetCandidates []string,
	offer workerOfferingCheck,
) (instanceID, subnetID, failover string, err error) {
	if input == nil {
		return "", "", "", fmt.Errorf("RunInstances input is nil")
	}
	if len(subnetCandidates) == 0 {
		return "", "", "", fmt.Errorf("no subnets available for worker launch")
	}

	var lastErr error
	triedCapacity := 0
	primaryFailover := ""
	var unsupportedErr error
	var zonesKnown bool
	var zoneSet map[string]struct{}
	var regionTypes map[string]struct{}
	var gpuShapes []ec2offer.GPUShape
	var lookupErr error
	subnetAZ := offer.SubnetAZ

	instanceType := string(input.InstanceType)
	stagingUnsupported := func(err error) error {
		if offer.ModelStaging {
			if lookupErr == nil && zoneSet != nil && len(zoneSet) == 0 {
				return fmt.Errorf("%s is no longer offered in %s; rerun `lvx deploy` to re-evaluate the model staging worker", instanceType, offer.Region)
			}
			detail := explainUnsupported(instanceType, offer.Region, subnetAZ, subnetCandidates, zoneSet, regionTypes, gpuShapes, err, offer.WithRequestID, lookupErr)
			return fmt.Errorf("%w; rerun `lvx deploy` to re-evaluate the model staging worker", detail)
		}
		return explainUnsupported(instanceType, offer.Region, subnetAZ, subnetCandidates, zoneSet, regionTypes, gpuShapes, err, offer.WithRequestID, lookupErr)
	}
	ensureLookup := func() {
		if zonesKnown {
			return
		}
		zonesKnown = true
		if missing := missingSubnetAZ(subnetCandidates, subnetAZ); len(missing) > 0 && offer.ResolveSubnetAZ != nil {
			if filled, err := offer.ResolveSubnetAZ(ctx, missing); err == nil {
				subnetAZ = mergeSubnetAZ(subnetAZ, filled)
			}
		}
		if offer.Lookup == nil {
			return
		}
		zones, types, shapes, err := offer.Lookup(ctx, instanceType)
		if err != nil && len(zones) == 0 {
			lookupErr = err
			return
		}
		zoneSet = stringSet(zones)
		regionTypes = types
		gpuShapes = shapes
	}

	for _, candidate := range subnetCandidates {
		if zonesKnown && lookupErr == nil && zoneSet != nil {
			if az := strings.TrimSpace(subnetAZ[candidate]); az != "" {
				if _, ok := zoneSet[az]; !ok {
					continue
				}
			}
		}
		input.SubnetId = awssdk.String(candidate)
		for attempt := 0; attempt < maxIAMProfileRunRetries; attempt++ {
			out, runErr := client.RunInstances(ctx, input)
			if runErr == nil {
				if out == nil || len(out.Instances) == 0 {
					return "", "", "", fmt.Errorf("RunInstances returned no instances")
				}
				reason := ""
				if candidate != subnetCandidates[0] {
					reason = primaryFailover
					if reason == "" {
						reason = deployment.WorkerLaunchFailoverCapacity
					}
				}
				return awssdk.ToString(out.Instances[0].InstanceId), candidate, reason, nil
			}
			lastErr = runErr
			if isIAMProfilePropagationError(runErr) && attempt < maxIAMProfileRunRetries-1 {
				time.Sleep(10 * time.Second)
				continue
			}
			if isInsufficientInstanceCapacityError(runErr) {
				triedCapacity++
				if candidate == subnetCandidates[0] && primaryFailover == "" {
					primaryFailover = deployment.WorkerLaunchFailoverCapacity
				}
				break
			}
			if isUnsupportedConfigError(runErr) {
				unsupportedErr = runErr
				ensureLookup()
				az := strings.TrimSpace(subnetAZ[candidate])
				if lookupErr != nil || offer.Lookup == nil || azOffered(az, zoneSet) || len(zoneSet) == 0 {
					return "", "", "", stagingUnsupported(runErr)
				}
				if candidate == subnetCandidates[0] {
					primaryFailover = deployment.WorkerLaunchFailoverAvailability
				}
				break
			}
			return "", "", "", ec2quota.RunInstancesFailureError(offer.Region, instanceType, runErr)
		}
	}

	if unsupportedErr != nil {
		return "", "", "", stagingUnsupported(unsupportedErr)
	}
	if triedCapacity > 0 {
		return "", "", "", fmt.Errorf(
			"RunInstances failed: insufficient instance capacity in all %d public subnet(s) tried: %w",
			triedCapacity, lastErr,
		)
	}
	if lastErr != nil {
		return "", "", "", ec2quota.RunInstancesFailureError(offer.Region, instanceType, lastErr)
	}
	return "", "", "", fmt.Errorf("RunInstances failed after trying %d subnet(s)", len(subnetCandidates))
}

func azOffered(az string, zones map[string]struct{}) bool {
	if az == "" || zones == nil {
		return false
	}
	_, ok := zones[az]
	return ok
}

func missingSubnetAZ(ids []string, known map[string]string) []string {
	var missing []string
	for _, id := range ids {
		if strings.TrimSpace(known[id]) == "" {
			missing = append(missing, id)
		}
	}
	return missing
}

func mergeSubnetAZ(base, extra map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(extra))
	for id, az := range base {
		if strings.TrimSpace(az) != "" {
			out[id] = az
		}
	}
	for id, az := range extra {
		if strings.TrimSpace(az) == "" {
			continue
		}
		if _, ok := out[id]; ok {
			continue
		}
		out[id] = az
	}
	return out
}

func stringSet(ids []string) map[string]struct{} {
	if ids == nil {
		return nil
	}
	out := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		out[id] = struct{}{}
	}
	return out
}
