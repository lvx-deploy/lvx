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

package ec2quota

import (
	"sort"
	"strings"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// InstanceVCPULookup resolves vCPUs for an instance type when plan snapshots omit them.
type InstanceVCPULookup func(instanceType string) (vcpus int, ok bool)

// ModelStagingInput carries model-staging worker demand for one deploy.
type ModelStagingInput struct {
	NeedsWorkerCreate bool
	InstanceType      string
	VCPUs             int
	RunningWorker     *common.StagingWorkerSnapshot
}

// DemandInput is the pure demand side of an On-Demand vCPU quota check.
type DemandInput struct {
	Region string

	ImagesToBuild    []plantypes.Image
	StateImagesByID  map[string]state.Image
	PlanImagesByID   map[string]plantypes.Image
	ModelStaging     ModelStagingInput
	ServicesToCreate []types.Service
	ServicesToUpdate []types.Service
	UsageByFamily    map[Family]int
	AppliedByFamily  map[Family]int
	Lookup           InstanceVCPULookup
}

// FamilyResult is demand and quota comparison for one EC2 On-Demand vCPU family.
type FamilyResult struct {
	Family      Family
	Region      string
	Applied     int
	Needed      int
	Usage       int
	Short       bool
	Incomplete  bool
	DetailLines []string
}

type familyDemand struct {
	buildAdd     int
	buildLines   []string
	incomplete   bool
	stagingAdd   int
	serviceAdd   int
	serviceLines []string
}

// EvaluateDemand instances per-family demand and compares it to applied quotas.
// Callers supply UsageByFamily, AppliedByFamily, and Lookup; use Evaluate for AWS-backed reads.
func EvaluateDemand(in DemandInput) []FamilyResult {
	region := strings.TrimSpace(in.Region)
	byFamily := map[Family]*familyDemand{}

	ensure := func(f Family) *familyDemand {
		if byFamily[f] == nil {
			byFamily[f] = &familyDemand{}
		}
		return byFamily[f]
	}

	type buildStat struct {
		count int
		vcpu  int
	}
	buildCounts := map[Family]map[string]buildStat{}
	for _, img := range in.ImagesToBuild {
		instanceType := imageInstanceType(img)
		family, ok := FamilyFromInstanceType(instanceType)
		if !ok {
			continue
		}
		if imageBuildWorkerRunning(img, in.StateImagesByID) {
			ensure(family)
			continue
		}
		vcpu, ok := imageVCPU(img, in.Lookup)
		if !ok {
			ensure(family).incomplete = true
			continue
		}
		if buildCounts[family] == nil {
			buildCounts[family] = map[string]buildStat{}
		}
		stat := buildCounts[family][instanceType]
		stat.count++
		stat.vcpu = vcpu
		buildCounts[family][instanceType] = stat
		ensure(family).buildAdd += vcpu
	}

	for family, counts := range buildCounts {
		fd := ensure(family)
		types := make([]string, 0, len(counts))
		for instanceType := range counts {
			types = append(types, instanceType)
		}
		sort.Strings(types)
		for _, instanceType := range types {
			stat := counts[instanceType]
			fd.buildLines = append(fd.buildLines, formatBuildDetailLine(stat.count, instanceType, stat.vcpu))
		}
	}

	if in.ModelStaging.NeedsWorkerCreate && !modelStagingWorkerRunning(in.ModelStaging) {
		stagingType := strings.TrimSpace(in.ModelStaging.InstanceType)
		if stagingType == "" {
			stagingType = defaults.EC2TempWorkerInstanceTypeModelStaging
		}
		if family, ok := FamilyFromInstanceType(stagingType); ok {
			vcpu, ok := in.ModelStaging.VCPUs, in.ModelStaging.VCPUs > 0
			if !ok {
				vcpu, ok = stagingWorkerVCPU(stagingType, in.Lookup)
			}
			if !ok {
				ensure(family).incomplete = true
			} else {
				fd := ensure(family)
				fd.stagingAdd = vcpu
			}
		}
	}

	for _, svc := range in.ServicesToCreate {
		addServiceDemand(ensure, in, svc, true)
	}
	for _, svc := range in.ServicesToUpdate {
		addServiceDemand(ensure, in, svc, false)
	}

	var out []FamilyResult
	for family, fd := range byFamily {
		usage := familyUsage(in.UsageByFamily, family)
		needed := max(
			usage+fd.stagingAdd,
			usage+fd.buildAdd,
			usage+fd.serviceAdd,
		)
		if needed == 0 && !fd.incomplete {
			continue
		}

		detail := append([]string{}, fd.buildLines...)
		if fd.stagingAdd > 0 {
			detail = append(detail, formatStagingDetailLine(stagingTypeForDemand(in.ModelStaging), fd.stagingAdd))
		}
		detail = append(detail, fd.serviceLines...)

		applied := familyUsage(in.AppliedByFamily, family)
		short := !fd.incomplete && needed > applied

		out = append(out, FamilyResult{
			Family:      family,
			Region:      region,
			Applied:     applied,
			Needed:      needed,
			Usage:       usage,
			Short:       short,
			Incomplete:  fd.incomplete,
			DetailLines: detail,
		})
	}
	return out
}

func addServiceDemand(ensure func(Family) *familyDemand, in DemandInput, svc types.Service, create bool) {
	norm := servicescaling.Norm(svc.Plan.Scaling)
	if norm.Max == 0 {
		return
	}
	instanceType, vcpu, ok := serviceInstanceVCPU(svc, in.PlanImagesByID, in.Lookup)
	if !ok {
		if family, mapped := FamilyFromInstanceType(instanceType); mapped {
			ensure(family).incomplete = true
		}
		return
	}
	family, ok := FamilyFromInstanceType(instanceType)
	if !ok {
		return
	}
	instances := int(norm.Max)
	if !create {
		oldMax := 0
		if svc.State.ReconciledScaling != nil {
			oldMax = svc.State.ReconciledScaling.MaxInstances
		}
		instances = max(0, int(norm.Max)-oldMax)
	}
	if instances == 0 {
		return
	}
	add := instances * vcpu
	fd := ensure(family)
	fd.serviceAdd += add
	fd.serviceLines = append(fd.serviceLines, formatServiceDetailLine(svc.DisplayName(), instances, instanceType, vcpu))
}

func serviceInstanceVCPU(svc types.Service, _ map[string]plantypes.Image, lookup InstanceVCPULookup) (instanceType string, vcpu int, ok bool) {
	instanceType = strings.TrimSpace(svc.Plan.InstanceType)
	if instanceType == "" {
		return "", 0, false
	}
	if svc.Plan.GPU != nil && svc.Plan.GPU.VCPU > 0 {
		return instanceType, svc.Plan.GPU.VCPU, true
	}
	if lookup != nil {
		if v, ok := lookup(instanceType); ok {
			return instanceType, v, true
		}
	}
	return instanceType, 0, false
}

func imageInstanceType(img plantypes.Image) string {
	if img.Resolved != nil && img.Resolved.GPU != nil {
		if t := strings.TrimSpace(img.Resolved.GPU.InstanceType); t != "" {
			return t
		}
	}
	return strings.TrimSpace(img.InstanceType)
}

func imageVCPU(img plantypes.Image, lookup InstanceVCPULookup) (int, bool) {
	if img.Resolved != nil && img.Resolved.GPU != nil && img.Resolved.GPU.VCPU > 0 {
		return img.Resolved.GPU.VCPU, true
	}
	instanceType := imageInstanceType(img)
	if instanceType == "" || lookup == nil {
		return 0, false
	}
	return lookup(instanceType)
}

func stagingWorkerVCPU(instanceType string, lookup InstanceVCPULookup) (int, bool) {
	if lookup != nil {
		if v, ok := lookup(instanceType); ok {
			return v, true
		}
	}
	if instanceType == defaults.EC2TempWorkerInstanceTypeModelStaging || instanceType == "c7i.4xlarge" {
		return 16, true
	}
	return 0, false
}

func imageBuildWorkerRunning(img plantypes.Image, stateByID map[string]state.Image) bool {
	if stateByID == nil {
		return false
	}
	si, ok := stateByID[img.ID]
	if !ok {
		return false
	}
	return si.Build.Worker != nil && strings.TrimSpace(si.Build.Worker.InstanceID) != ""
}

func modelStagingWorkerRunning(in ModelStagingInput) bool {
	return in.RunningWorker != nil && strings.TrimSpace(in.RunningWorker.InstanceID) != ""
}

func familyUsage(m map[Family]int, f Family) int {
	if m == nil {
		return 0
	}
	return m[f]
}

func formatBuildDetailLine(count int, instanceType string, vcpu int) string {
	return formatCountUnitLine(count, "image builds", instanceType, vcpu, "launched together")
}

func formatStagingDetailLine(instanceType string, vcpu int) string {
	return "model staging worker " + instanceType + " (" + itoa(vcpu) + " vCPUs)"
}

func formatServiceDetailLine(name string, instances int, instanceType string, vcpu int) string {
	return name + " × " + itoa(instances) + " " + instanceType + " (" + itoa(vcpu) + " vCPUs)"
}

func formatCountUnitLine(count int, unit, instanceType string, vcpu int, suffix string) string {
	return itoa(count) + " " + unit + " × " + instanceType + " (" + itoa(vcpu) + " vCPUs), " + suffix
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func stagingTypeForDemand(in ModelStagingInput) string {
	if strings.TrimSpace(in.InstanceType) != "" {
		return strings.TrimSpace(in.InstanceType)
	}
	return defaults.EC2TempWorkerInstanceTypeModelStaging
}
