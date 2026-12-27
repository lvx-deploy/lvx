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

package types

import (
	"fmt"
	"sort"
)

// StepSequence selects an operation's ordered view of a catalog.
type StepSequence uint64

const (
	StepSequenceDeploy StepSequence = 1 << iota
	StepSequenceDelete
	StepSequenceRotate
	StepSequenceFoundation
	StepSequenceEdge
	StepSequenceEdgeDelete
	StepSequenceFoundationApply
	StepSequenceEdgeApply
	StepSequenceDeleteApply
	StepSequenceReserved
	StepSequenceHTTP
)

// StepPhase identifies lifecycle boundaries without interpreting stable key strings.
type StepPhase string

const (
	StepPhaseReserved  StepPhase = "reserved"
	StepPhaseLifecycle StepPhase = "lifecycle"
	StepPhaseProvision StepPhase = "provision"
	StepPhaseRouting   StepPhase = "routing"
	StepPhaseBootstrap StepPhase = "bootstrap"
	StepPhaseDelete    StepPhase = "delete"
)

// StepDescriptor is presentation and scheduling metadata, never an AWS function.
// Slice position defines execution order unless a sequence has explicit placements.
// Meta.Order defines order within a UI group.
type StepPlacement struct {
	Sequence StepSequence
	Position int
}

type StepDescriptor struct {
	Key        string
	Name       string
	UpdateName string
	Meta       StepMeta
	Phase      StepPhase
	Placements []StepPlacement
	Ops        []StepOpTemplate
	Sequences  StepSequence
}

// StepCatalog keeps its canonical collection private. All projections return copies.
type StepCatalog struct{ steps []StepDescriptor }

func newStepCatalog(steps []StepDescriptor) StepCatalog {
	seen := make(map[string]bool, len(steps))
	positions := make(map[StepSequence]map[int]bool)
	for i := range steps {
		step := &steps[i]
		placed := make(map[StepSequence]bool)
		for _, placement := range step.Placements {
			if placement.Sequence == 0 || placement.Sequence&(placement.Sequence-1) != 0 || placement.Position <= 0 {
				panic("invalid step placement: " + step.Key)
			}
			if placed[placement.Sequence] {
				panic("duplicate sequence placement: " + step.Key)
			}
			placed[placement.Sequence] = true
			if positions[placement.Sequence] == nil {
				positions[placement.Sequence] = make(map[int]bool)
			}
			if positions[placement.Sequence][placement.Position] {
				panic("duplicate sequence position: " + step.Key)
			}
			positions[placement.Sequence][placement.Position] = true
			step.Sequences |= placement.Sequence
		}
		if step.Key == "" || (step.Name == "" && step.Phase != StepPhaseReserved) || step.Meta.Group == "" || step.Meta.Order <= 0 || step.Phase == "" || step.Sequences == 0 {
			panic(fmt.Sprintf("incomplete step descriptor: %q", step.Key))
		}
		if seen[step.Key] {
			panic("duplicate step descriptor: " + step.Key)
		}
		seen[step.Key] = true
	}
	c := StepCatalog{steps: steps}
	return StepCatalog{steps: c.Steps(0)}
}

// Steps returns descriptors in execution order, optionally selecting a sequence.
func (c StepCatalog) Steps(sequence StepSequence) []StepDescriptor {
	out := make([]StepDescriptor, 0, len(c.steps))
	for _, step := range c.steps {
		if sequence == 0 || step.Sequences&sequence != 0 {
			step.Placements = append([]StepPlacement(nil), step.Placements...)
			step.Ops = append([]StepOpTemplate(nil), step.Ops...)
			out = append(out, step)
		}
	}
	if sequence != 0 {
		sort.SliceStable(out, func(i, j int) bool { return placementPosition(out[i], sequence) < placementPosition(out[j], sequence) })
	}
	return out
}

func placementPosition(step StepDescriptor, sequence StepSequence) int {
	for _, placement := range step.Placements {
		if placement.Sequence == sequence {
			return placement.Position
		}
	}
	return 0
}

func (c StepCatalog) Order(sequence StepSequence) []string {
	var out []string
	for _, step := range c.Steps(sequence) {
		out = append(out, step.Key)
	}
	return out
}

// ExecutableKeys excludes lifecycle markers, which are emitted at component boundaries.
func (c StepCatalog) ExecutableKeys(sequence StepSequence) []string {
	var out []string
	for _, step := range c.Steps(sequence) {
		if step.Phase != StepPhaseLifecycle {
			out = append(out, step.Key)
		}
	}
	return out
}

func (c StepCatalog) Metadata() map[string]StepMeta {
	out := make(map[string]StepMeta, len(c.steps))
	for _, step := range c.steps {
		out[step.Key] = step.Meta
	}
	return out
}

func (c StepCatalog) Labels(update bool) map[string]string {
	out := make(map[string]string)
	for _, step := range c.steps {
		if update {
			if step.UpdateName != "" {
				out[step.Key] = step.UpdateName
			}
		} else if step.Name != "" {
			out[step.Key] = step.Name
		}
	}
	return out
}

func (c StepCatalog) OpTemplates() map[string][]StepOpTemplate {
	out := make(map[string][]StepOpTemplate)
	for _, step := range c.steps {
		if len(step.Ops) > 0 {
			out[step.Key] = append([]StepOpTemplate(nil), step.Ops...)
		}
	}
	return out
}
