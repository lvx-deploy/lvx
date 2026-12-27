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

package instance

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/instancepolicy"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// FitInput describes the machine being judged and regional offerings.
type FitInput struct {
	Size              int64
	Signal            common.ModelAdvisorySignal
	InstanceType      string
	GPUCount          int
	GPUMemoryMiB      int
	ImageArchitecture string
	Offerings         instancepolicy.Snapshot
	InstanceTypeFlag  string
}

// FitSuggestion returns plain-language fit guidance, or empty when none applies.
func FitSuggestion(in FitInput) string {
	if in.Size <= 0 || !in.Offerings.Checked || len(in.Offerings.Shapes) == 0 {
		return ""
	}
	arch := strings.TrimSpace(in.ImageArchitecture)
	if arch == "" {
		return ""
	}
	candidates := filterOfferedShapes(in.Offerings.Shapes, arch)
	if len(candidates) == 0 {
		return ""
	}
	if fitsOnMachine(in.Size, in.GPUCount, in.GPUMemoryMiB) {
		return ""
	}
	if winner, ok := rankFittingShapes(in.Size, candidates); ok {
		return formatFitSuggestion(winner, in.Size, in.InstanceTypeFlag)
	}
	largest := largestOfferedShape(candidates)
	if largest == nil {
		return ""
	}
	totalGiB := shapeTotalGiB(largest.Shape)
	return fmt.Sprintf(
		"The largest NVIDIA type offered for this architecture in the region is %s (~%d GiB total GPU memory), but the model still does not fit there.",
		largest.Shape.Type,
		totalGiB,
	)
}

func offeredNVIDIAShapesForRegion(ctx context.Context, project *types.Project, offerings instancepolicy.Offerings) []instancepolicy.Offering {
	if offerings.ShapesErr != nil || len(offerings.Shapes) == 0 {
		return nil
	}
	out := make([]instancepolicy.Offering, 0, len(offerings.Shapes))
	for _, shape := range offerings.Shapes {
		arch := strings.TrimSpace(shape.Architecture)
		if arch == "" {
			var err error
			arch, err = lookupProcessorArchitecture(ctx, project, shape.Type)
			if err != nil || strings.TrimSpace(arch) == "" {
				continue
			}
		}
		out = append(out, instancepolicy.Offering{Shape: shape, Architecture: arch})
	}
	return out
}

func filterOfferedShapes(shapes []instancepolicy.Offering, arch string) []instancepolicy.Offering {
	var out []instancepolicy.Offering
	for _, s := range shapes {
		if strings.TrimSpace(s.Architecture) == arch && s.Shape.GPUCount == 1 {
			out = append(out, s)
		}
	}
	return out
}

func fitsOnMachine(size int64, gpuCount, memoryMiB int) bool {
	if gpuCount < 1 || memoryMiB < 1 {
		return false
	}
	each := mibToGiB(memoryMiB)
	if each < 1 {
		each = 1
	}
	total := int64(each*gpuCount) * gibibyte
	return size <= total
}

type rankedShape struct {
	instancepolicy.Offering
	totalGiB int
}

func rankFittingShapes(size int64, candidates []instancepolicy.Offering) (rankedShape, bool) {
	var fits []rankedShape
	for _, c := range candidates {
		totalGiB := shapeTotalGiB(c.Shape)
		if totalGiB < 1 {
			continue
		}
		if size <= int64(totalGiB)*gibibyte {
			fits = append(fits, rankedShape{Offering: c, totalGiB: totalGiB})
		}
	}
	if len(fits) == 0 {
		return rankedShape{}, false
	}
	sort.Slice(fits, func(i, j int) bool {
		a, b := fits[i], fits[j]
		if a.Shape.GPUCount != b.Shape.GPUCount {
			return a.Shape.GPUCount < b.Shape.GPUCount
		}
		if a.totalGiB != b.totalGiB {
			return a.totalGiB < b.totalGiB
		}
		da := abs(a.Shape.VCPU - ec2offer.DefaultGPU.VCPU)
		db := abs(b.Shape.VCPU - ec2offer.DefaultGPU.VCPU)
		if da != db {
			return da < db
		}
		return a.Shape.Type < b.Shape.Type
	})
	return fits[0], true
}

func largestOfferedShape(candidates []instancepolicy.Offering) *instancepolicy.Offering {
	if len(candidates) == 0 {
		return nil
	}
	best := candidates[0]
	bestTotal := shapeTotalGiB(best.Shape)
	for i := 1; i < len(candidates); i++ {
		c := candidates[i]
		total := shapeTotalGiB(c.Shape)
		if total > bestTotal || (total == bestTotal && c.Shape.Type < best.Shape.Type) {
			best = c
			bestTotal = total
		}
	}
	return &best
}

func shapeTotalGiB(shape ec2offer.GPUShape) int {
	each := mibToGiB(shape.GPUMemoryMiB)
	if each < 1 {
		each = 1
	}
	return each * shape.GPUCount
}

func formatFitSuggestion(winner rankedShape, _ int64, instanceFlag string) string {
	return fmt.Sprintf("Try --%s %s.", instanceFlag, winner.Shape.Type)
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
