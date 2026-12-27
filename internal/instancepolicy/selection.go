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

package instancepolicy

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/types/plan"
)

// Selection carries the decision and notices for the resolver, without I/O.
type Selection struct {
	Type                                   string
	GPU                                    *plan.ImageGPU
	Shape                                  ec2offer.GPUShape
	Unchecked, Automatic, Far, NeedsShapes bool
}

func Select(offerings Offerings, explicit string) (Selection, error) {
	fallback := ec2offer.DefaultGPU
	if !offerings.Checked {
		chosen := fallback.Type
		if explicit != "" {
			chosen = explicit
		}
		return Selection{Type: chosen, Unchecked: true}, nil
	}
	if offerings.ShapesErr != nil {
		return Selection{}, fmt.Errorf("could not look up GPU instance types in %s: %w", offerings.Region, offerings.ShapesErr)
	}
	requested := explicit
	if requested == "" {
		requested = fallback.Type
	}
	if _, offered := offerings.Types[requested]; offered {
		chosen := Selection{Type: requested}
		for _, shape := range offerings.Shapes {
			if shape.Type == requested {
				chosen.GPU = GPUSnapshot(shape)
				chosen.Shape = shape
				break
			}
		}
		return chosen, nil
	}
	if !offerings.HaveShapes {
		return Selection{NeedsShapes: true}, nil
	}
	rankedAll := ec2offer.RankedNVIDIA(offerings.Shapes, fallback)
	if explicit != "" {
		return Selection{}, fmt.Errorf("%s", ec2offer.NotOfferedMessage(explicit, offerings.Region, rankedAll, nil))
	}
	ranked := qualifiedAutomaticShapes(rankedAll)
	if len(ranked) == 0 {
		ranked = rankedAll
	}
	if len(ranked) == 0 {
		return Selection{}, fmt.Errorf("%s", ec2offer.NotOfferedMessage(fallback.Type, offerings.Region, nil, nil))
	}
	chosen := ranked[0]
	return Selection{Type: chosen.Type, GPU: GPUSnapshot(chosen), Shape: chosen, Automatic: true, Far: chosen.FarFrom(fallback)}, nil
}

func qualifiedAutomaticShapes(shapes []ec2offer.GPUShape) []ec2offer.GPUShape {
	qualified := make([]ec2offer.GPUShape, 0, len(shapes))
	for _, shape := range shapes {
		if shape.GPUCount != 1 {
			continue
		}
		arch := strings.TrimSpace(shape.Architecture)
		if arch != "" && !strings.EqualFold(arch, inferencepolicy.ArchitectureX8664) {
			continue
		}
		qualified = append(qualified, shape)
	}
	return qualified
}
