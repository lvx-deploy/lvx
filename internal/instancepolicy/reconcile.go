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

// Package instancepolicy contains snapshot-only GPU reconciliation decisions.
package instancepolicy

import (
	"strings"

	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type Offerings struct {
	Shapes     []ec2offer.GPUShape
	HaveShapes bool
	Region     string
	Types      map[string]struct{}
	LookupErr  error
	ShapesErr  error
	Checked    bool
}

// Offering is a regional NVIDIA GPU offering with CPU architecture attached.
type Offering struct {
	Shape        ec2offer.GPUShape
	Architecture string
}

// Snapshot holds regional NVIDIA shapes for fit suggestion without a second EC2 call.
type Snapshot struct {
	Checked bool
	Shapes  []Offering
}

type Notice struct {
	Kind        string // "image" or "service"
	Name        string
	ID          string
	From        string
	To          string
	FromSummary string
	ToSummary   string
	Region      string
}

type Warning struct {
	Kind           string // "image" or "service"
	Name           string
	ID             string
	Region         string
	Architecture   string
	Closest        string
	ClosestSummary string
	ClosestArch    string
	Far            bool
}

type Result struct {
	Changed  bool
	Notices  []Notice
	Warnings []Warning
}

func Reconcile(
	planProj *plan.Project,
	stateProj *state.Project,
	offerings Offerings,
	shapes []Offering,
) Result {
	if planProj == nil || !offerings.Checked || offerings.ShapesErr != nil {
		return Result{}
	}
	if _, offered := offerings.Types[ec2offer.DefaultGPU.Type]; offered {
		return Result{}
	}

	stateImages := stateImagesByID(stateProj)
	stateServices := stateServicesByID(stateProj)
	planImages := planImagesByID(planProj)

	var result Result
	for i := range planProj.Images {
		img := &planProj.Images[i]
		if !imageReconcileEligible(img, stateImages) {
			continue
		}
		arch := strings.TrimSpace(img.Resolved.Architecture)
		choice, ok, far := closestSameArchDefault(arch, shapes)
		if !ok || far {
			result.Warnings = append(result.Warnings, reconcileWarning("image", img.Name, img.ID, arch, offerings.Region, choice, ok, far, shapes))
			continue
		}
		applyImageSubstitute(img, choice.Shape)
		result.Notices = append(result.Notices, reconcileNotice("image", img.Name, img.ID, choice.Shape, offerings.Region))
		result.Changed = true
	}

	for i := range planProj.Services {
		srv := &planProj.Services[i]
		if !serviceReconcileEligible(srv, stateServices, planImages) {
			continue
		}
		linked := planImages[srv.ImageID]
		arch := strings.TrimSpace(linked.Resolved.Architecture)
		choice, ok, far := closestSameArchDefault(arch, shapes)
		if !ok || far {
			result.Warnings = append(result.Warnings, reconcileWarning("service", srv.Name, srv.ID, arch, offerings.Region, choice, ok, far, shapes))
			continue
		}
		applyServiceSubstitute(srv, choice.Shape)
		result.Notices = append(result.Notices, reconcileNotice("service", srv.Name, srv.ID, choice.Shape, offerings.Region))
		result.Changed = true
	}
	return result
}

func stateImagesByID(stateProj *state.Project) map[string]state.Image {
	out := make(map[string]state.Image)
	if stateProj == nil {
		return out
	}
	for _, img := range stateProj.Images {
		out[img.ID] = img
	}
	return out
}

func stateServicesByID(stateProj *state.Project) map[string]state.Service {
	out := make(map[string]state.Service)
	if stateProj == nil {
		return out
	}
	for _, srv := range stateProj.Services {
		out[srv.ID] = srv
	}
	return out
}

func planImagesByID(planProj *plan.Project) map[string]plan.Image {
	out := make(map[string]plan.Image, len(planProj.Images))
	for _, img := range planProj.Images {
		out[img.ID] = img
	}
	return out
}

func imageReconcileEligible(img *plan.Image, stateImages map[string]state.Image) bool {
	if img == nil || img.OnDeploy == common.ActionDelete {
		return false
	}
	if si, ok := stateImages[img.ID]; ok {
		switch si.Status {
		case state.ImageStatusReady, state.ImageStatusBuilding, state.ImageStatusDeleting:
			return false
		}
	}
	if img.Resolved == nil || strings.TrimSpace(img.Resolved.Architecture) == "" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(img.InstanceType), ec2offer.DefaultGPU.Type)
}

func serviceReconcileEligible(srv *plan.Service, stateServices map[string]state.Service, planImages map[string]plan.Image) bool {
	if srv == nil || srv.OnDeploy == common.ActionDelete {
		return false
	}
	if ss, ok := stateServices[srv.ID]; ok && ss.Status != "" {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(srv.InstanceType), ec2offer.DefaultGPU.Type) {
		return false
	}
	linked, ok := planImages[srv.ImageID]
	if !ok || linked.Resolved == nil || strings.TrimSpace(linked.Resolved.Architecture) == "" {
		return false
	}
	return true
}

func closestSameArchDefault(arch string, shapes []Offering) (Offering, bool, bool) {
	arch = strings.TrimSpace(arch)
	if !strings.EqualFold(arch, inferencepolicy.ArchitectureX8664) {
		return Offering{}, false, false
	}
	var sameArch []ec2offer.GPUShape
	for _, s := range shapes {
		if strings.EqualFold(strings.TrimSpace(s.Architecture), arch) && s.Shape.GPUCount == 1 {
			sameArch = append(sameArch, s.Shape)
		}
	}
	if len(sameArch) == 0 {
		return Offering{}, false, false
	}
	ranked := ec2offer.RankedNVIDIA(sameArch, ec2offer.DefaultGPU)
	if len(ranked) == 0 {
		return Offering{}, false, false
	}
	winner := ranked[0]
	for _, s := range shapes {
		if s.Shape.Type == winner.Type {
			far := winner.FarFrom(ec2offer.DefaultGPU)
			return s, true, far
		}
	}
	return Offering{Shape: winner, Architecture: arch}, true, winner.FarFrom(ec2offer.DefaultGPU)
}

func reconcileNotice(kind, name, id string, shape ec2offer.GPUShape, region string) Notice {
	return Notice{
		Kind:        kind,
		Name:        name,
		ID:          id,
		From:        ec2offer.DefaultGPU.Type,
		To:          shape.Type,
		FromSummary: ec2offer.DefaultGPU.Summary(),
		ToSummary:   shape.Summary(),
		Region:      region,
	}
}

func reconcileWarning(
	kind, name, id, arch, region string,
	choice Offering,
	ok, far bool,
	shapes []Offering,
) Warning {
	w := Warning{
		Kind:         kind,
		Name:         name,
		ID:           id,
		Region:       region,
		Architecture: arch,
		Far:          far,
	}
	if ok {
		w.Closest = choice.Shape.Type
		w.ClosestSummary = choice.Shape.Summary()
		w.ClosestArch = strings.TrimSpace(choice.Architecture)
		if w.ClosestArch == "" {
			w.ClosestArch = arch
		}
		return w
	}
	closest := closestAnyArchitecture(shapes)
	if closest == nil {
		return w
	}
	w.Closest = closest.Shape.Type
	w.ClosestSummary = closest.Shape.Summary()
	w.ClosestArch = strings.TrimSpace(closest.Architecture)
	return w
}

func closestAnyArchitecture(shapes []Offering) *Offering {
	if len(shapes) == 0 {
		return nil
	}
	all := make([]ec2offer.GPUShape, 0, len(shapes))
	for _, s := range shapes {
		if s.Shape.GPUCount == 1 && strings.EqualFold(strings.TrimSpace(s.Architecture), inferencepolicy.ArchitectureX8664) {
			all = append(all, s.Shape)
		}
	}
	ranked := ec2offer.RankedNVIDIA(all, ec2offer.DefaultGPU)
	if len(ranked) == 0 {
		return nil
	}
	for i := range shapes {
		if shapes[i].Shape.Type == ranked[0].Type {
			return &shapes[i]
		}
	}
	return &Offering{Shape: ranked[0]}
}

func applyImageSubstitute(img *plan.Image, shape ec2offer.GPUShape) {
	img.InstanceType = shape.Type
	if img.Resolved != nil {
		img.Resolved.GPU = GPUSnapshot(shape)
	}
}

func applyServiceSubstitute(srv *plan.Service, shape ec2offer.GPUShape) {
	srv.InstanceType = shape.Type
	srv.GPU = GPUSnapshot(shape)
}

func GPUSnapshot(shape ec2offer.GPUShape) *plantypes.ImageGPU {
	if shape.GPUCount < 1 || shape.GPUMemoryMiB < 1 {
		return nil
	}
	return &plantypes.ImageGPU{
		InstanceType: shape.Type,
		Model:        shape.GPUModel,
		Count:        shape.GPUCount,
		MemoryMiB:    shape.GPUMemoryMiB,
		VCPU:         shape.VCPU,
	}
}
