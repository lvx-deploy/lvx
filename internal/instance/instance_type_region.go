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
	"regexp"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/instancepolicy"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	plantypes "lvx-deploy/internal/types/plan"
)

var instanceTypePattern = regexp.MustCompile(`^[a-z0-9]+([.-][a-z0-9]+)+$`)

// lookupRegionOfferings reports instance types offered in the project region.
// checked is false when the region is missing or EC2 could not be asked.
var lookupRegionOfferings = LoadOfferings

// lookupGPUShapes loads NVIDIA GPU shapes for the offered g* and p* types.
var lookupGPUShapes = queryGPUShapes

// lookupProcessorArchitecture resolves EC2 CPU architecture for an instance type.
var lookupProcessorArchitecture = defaultLookupProcessorArchitecture

func LoadOfferings(ctx context.Context, project *types.Project) instancepolicy.Offerings {
	region, ok := projectRegion(project)
	if !ok {
		return instancepolicy.Offerings{}
	}
	if stub, ok := e2eStubRegionOfferings(region); ok {
		return stub
	}
	clioutput.PrintFetchingRegionAvailability(ctx, region)
	profile := repository.ResolveAWSProfile(plantypes.Project{Provider: project.Provider})
	cfg, err := cloudbootstrap.LoadOperatorAWSConfig(ctx, profile, region)
	if err != nil {
		return instancepolicy.Offerings{Region: region, LookupErr: err}
	}
	offered, err := ec2offer.InstanceTypes(ctx, cfg)
	if err != nil {
		return instancepolicy.Offerings{Region: region, LookupErr: err}
	}
	shapes, shapeErr := ec2offer.NVIDIAShapes(ctx, cfg, offered)
	if shapeErr != nil {
		return instancepolicy.Offerings{Region: region, Types: offered, Checked: true, HaveShapes: true, ShapesErr: shapeErr}
	}
	return instancepolicy.Offerings{Region: region, Types: offered, Shapes: shapes, HaveShapes: true, Checked: true}
}

func queryGPUShapes(ctx context.Context, project *types.Project, offered map[string]struct{}) ([]ec2offer.GPUShape, error) {
	region, ok := projectRegion(project)
	if !ok {
		return nil, fmt.Errorf("project region is required")
	}
	profile := repository.ResolveAWSProfile(plantypes.Project{Provider: project.Provider})
	cfg, err := cloudbootstrap.LoadOperatorAWSConfig(ctx, profile, region)
	if err != nil {
		return nil, err
	}
	return ec2offer.NVIDIAShapes(ctx, cfg, offered)
}

func shapesFor(o instancepolicy.Offerings, ctx context.Context, project *types.Project) ([]ec2offer.GPUShape, error) {
	if o.HaveShapes {
		return o.Shapes, o.ShapesErr
	}
	return lookupGPUShapes(ctx, project, o.Types)
}

func projectRegion(project *types.Project) (string, bool) {
	if project == nil || project.Provider.AWS == nil {
		return "", false
	}
	region := strings.TrimSpace(project.Provider.AWS.Region)
	if region == "" {
		return "", false
	}
	return region, true
}

type instanceChoiceFinalizer func(ctx context.Context, project *types.Project, offerings instancepolicy.Offerings, explicit string, choice Choice) (Choice, error)

// ResolveImage chooses the image instance type and checks it against
// instance types offered in the project region. An empty explicit value selects
// g5.xlarge when that type is offered, otherwise the closest NVIDIA GPU.
// Only the implicit default has a fallback snapshot if the lookup fails.
// A large jump from g5.xlarge requires confirmation even with --yes.
func ResolveImage(ctx context.Context, project *types.Project, explicit string) (Choice, error) {
	explicit = strings.TrimSpace(explicit)
	if explicit != "" {
		normalized, err := NormalizeType(flags.ImageInstanceType, explicit)
		if err != nil {
			return Choice{}, err
		}
		explicit = normalized
	}
	return instanceChoiceFromOfferings(ctx, project, explicit, lookupRegionOfferings(ctx, project), finalizeChoice, false)
}

func attachOfferingsMetadata(ctx context.Context, project *types.Project, offerings instancepolicy.Offerings, choice Choice) Choice {
	if offerings.Checked {
		choice.Offerings.Checked = true
		choice.Offerings.Shapes = offeredNVIDIAShapesForRegion(ctx, project, offerings)
	}
	return choice
}

func instanceChoiceFromOfferings(ctx context.Context, project *types.Project, explicit string, offerings instancepolicy.Offerings, finalize instanceChoiceFinalizer, serviceFleet bool) (Choice, error) {
	selected, err := instancepolicy.Select(offerings, explicit)
	if selected.NeedsShapes {
		loaded, loadErr := shapesFor(offerings, ctx, project)
		offerings.Shapes, offerings.ShapesErr, offerings.HaveShapes = loaded, loadErr, true
		selected, err = instancepolicy.Select(offerings, explicit)
	}
	if err != nil {
		return Choice{}, err
	}
	choice := Choice{Type: selected.Type, GPU: selected.GPU}
	if selected.Automatic {
		chosen := selected.Shape
		fallback := ec2offer.DefaultGPU
		if selected.Far {
			jumpFlag := flags.ImageInstanceType
			if serviceFleet {
				jumpFlag = flags.ServiceInstanceType
			}
			choice.Jump = instanceJumpSection(offerings.Region, chosen, fallback)
			choice.JumpSkip = instanceJumpSkip(jumpFlag, chosen)
		} else {
			clioutput.PrintUsingRegionInstanceType(ctx, chosen.Type, chosen.Summary(), fallback.Type, fallback.Summary(), offerings.Region)
		}
	}
	out, err := finalize(ctx, project, offerings, explicit, choice)
	if err != nil {
		return Choice{}, err
	}
	if selected.Unchecked {
		clioutput.PrintRegionAvailabilityUnchecked(ctx, offerings.Region, choice.Type)
	}
	return attachOfferingsMetadata(ctx, project, offerings, out), nil
}

func finalizeChoice(ctx context.Context, project *types.Project, offerings instancepolicy.Offerings, explicit string, choice Choice) (Choice, error) {
	explicit = strings.TrimSpace(explicit)
	if !offerings.Checked {
		if explicit != "" || choice.Type != ec2offer.DefaultGPU.Type {
			if offerings.LookupErr != nil {
				return Choice{}, fmt.Errorf("could not check EC2 availability for %q in %s: %w", choice.Type, offerings.Region, offerings.LookupErr)
			}
			if offerings.Region == "" {
				return Choice{}, fmt.Errorf("project region is required to check EC2 availability for %q", choice.Type)
			}
			return Choice{}, fmt.Errorf("could not determine CPU architecture for %q", choice.Type)
		}
		choice.Architecture = "x86_64"
		choice.Accelerator = plantypes.ImageAcceleratorNVIDIA
		if choice.GPU == nil {
			choice.GPU = instancepolicy.GPUSnapshot(ec2offer.DefaultGPU)
		}
		return choice, nil
	}

	choice = choice.withShape(offerings)
	arch, err := lookupProcessorArchitecture(ctx, project, choice.Type)
	if err != nil {
		return Choice{}, err
	}
	choice.Architecture = arch
	if choice.GPU != nil {
		choice.Accelerator = plantypes.ImageAcceleratorNVIDIA
	}
	return choice, nil
}

func defaultLookupProcessorArchitecture(ctx context.Context, project *types.Project, instanceType string) (string, error) {
	if defaults.E2EStubEC2OfferingsEnabled() {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(instanceType)), "g5g.") {
			return "arm64", nil
		}
		return "x86_64", nil
	}
	region, ok := projectRegion(project)
	if !ok {
		return "", fmt.Errorf("project region is required")
	}
	profile := repository.ResolveAWSProfile(plantypes.Project{Provider: project.Provider})
	cfg, err := cloudbootstrap.LoadOperatorAWSConfig(ctx, profile, region)
	if err != nil {
		return "", fmt.Errorf("could not determine CPU architecture for %q in %s: %w", instanceType, region, err)
	}
	arch, err := ec2offer.ProcessorArchitecture(ctx, cfg, instanceType)
	if err != nil {
		return "", fmt.Errorf("could not determine CPU architecture for %q in %s: %w", instanceType, region, err)
	}
	return arch, nil
}

func (c Choice) withShape(offerings instancepolicy.Offerings) Choice {
	if offerings.ShapesErr != nil {
		return c
	}
	for _, shape := range offerings.Shapes {
		if shape.Type == c.Type {
			c.GPU = instancepolicy.GPUSnapshot(shape)
			return c
		}
	}
	return c
}

func instanceJumpSection(region string, chosen, fallback ec2offer.GPUShape) string {
	return fmt.Sprintf("%s is not offered in %s.\nThe closest GPU offered there is %s (%s).\n%s is %s.",
		fallback.Type, region, chosen.Type, chosen.Summary(), fallback.Type, fallback.Summary())
}

func instanceJumpSkip(flagName string, chosen ec2offer.GPUShape) string {
	return fmt.Sprintf("Pass --%s %s to use it.", flagName, chosen.Type)
}
