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

package state

import "gopkg.in/yaml.v3"

type Operation string

const (
	OperationCreate Operation = "create"
	OperationDelete Operation = "delete"
	OperationRepair Operation = "repair"
	OperationRotate Operation = "rotate"
)

type Status string

const (
	StatusPending     Status = "pending"
	StatusRunning     Status = "running"
	StatusSuccess     Status = "success"
	StatusFailed      Status = "failed"
	StatusRollingBack Status = "rolling_back"
	StatusPartial     Status = "partial"
	StatusSkipped     Status = "skipped"
	StatusProgress    Status = "progress"
)

type Step struct {
	Status Status `json:"status" yaml:"status"`

	StartedAt   string `json:"started_at,omitempty" yaml:"started_at,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty" yaml:"updated_at,omitempty"`
	CompletedAt string `json:"completed_at,omitempty" yaml:"completed_at,omitempty"`

	Error string `json:"error,omitempty" yaml:"error,omitempty"`

	Ops []StepOp `json:"ops,omitempty" yaml:"ops,omitempty"`
}

type StepOp struct {
	Key   string `json:"key" yaml:"key"`
	Label string `json:"label" yaml:"label"`

	Status Status `json:"status" yaml:"status"`

	StartedAt   string `json:"started_at,omitempty" yaml:"started_at,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty" yaml:"updated_at,omitempty"`
	CompletedAt string `json:"completed_at,omitempty" yaml:"completed_at,omitempty"`

	Error string `json:"error,omitempty" yaml:"error,omitempty"`
}

type ResourceStatus string

const (
	ResourceStatusUnknown ResourceStatus = "unknown"
	ResourceStatusPresent ResourceStatus = "present"
	ResourceStatusAbsent  ResourceStatus = "absent"
	ResourceStatusError   ResourceStatus = "error"
)

// AWSDeployJournal records deploy/delete step progress and resource breadcrumbs for AWS.
type AWSDeployJournal struct {
	Version int `json:"version" yaml:"version"`

	Operation Operation `json:"operation" yaml:"operation"`
	Attempt   int       `json:"attempt" yaml:"attempt"`

	Status Status `json:"status" yaml:"status"`

	CurrentStep   string `json:"current_step,omitempty" yaml:"current_step,omitempty"`
	CurrentStepOp string `json:"current_step_op,omitempty" yaml:"current_step_op,omitempty"`

	StartedAt   string `json:"started_at,omitempty" yaml:"started_at,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty" yaml:"updated_at,omitempty"`
	CompletedAt string `json:"completed_at,omitempty" yaml:"completed_at,omitempty"`

	Error string `json:"error,omitempty" yaml:"error,omitempty"`

	StepOrder []string                     `json:"step_order,omitempty" yaml:"step_order,omitempty"`
	Steps     map[string]Step              `json:"steps,omitempty" yaml:"steps,omitempty"`
	Resources map[string]AWSDeployResource `json:"resources,omitempty" yaml:"resources,omitempty"`
}

func (j AWSDeployJournal) MarshalYAML() (interface{}, error) {
	stepsNode := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	order := j.StepOrder
	if len(order) == 0 {
		for k := range j.Steps {
			order = append(order, k)
		}
	}
	for _, key := range order {
		step, ok := j.Steps[key]
		if !ok {
			continue
		}
		keyNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
		var valNode yaml.Node
		if err := valNode.Encode(step); err != nil {
			return nil, err
		}
		if valNode.Kind == yaml.DocumentNode && len(valNode.Content) == 1 {
			valNode = *valNode.Content[0]
		}
		stepsNode.Content = append(stepsNode.Content, keyNode, &valNode)
	}

	shadow := struct {
		Version       int                          `yaml:"version"`
		Operation     Operation                    `yaml:"operation"`
		Attempt       int                          `yaml:"attempt"`
		Status        Status                       `yaml:"status"`
		CurrentStep   string                       `yaml:"current_step,omitempty"`
		CurrentStepOp string                       `yaml:"current_step_op,omitempty"`
		StartedAt     string                       `yaml:"started_at,omitempty"`
		UpdatedAt     string                       `yaml:"updated_at,omitempty"`
		CompletedAt   string                       `yaml:"completed_at,omitempty"`
		Error         string                       `yaml:"error,omitempty"`
		StepOrder     []string                     `yaml:"step_order,omitempty"`
		Resources     map[string]AWSDeployResource `yaml:"resources,omitempty"`
	}{
		Version:       j.Version,
		Operation:     j.Operation,
		Attempt:       j.Attempt,
		Status:        j.Status,
		CurrentStep:   j.CurrentStep,
		CurrentStepOp: j.CurrentStepOp,
		StartedAt:     j.StartedAt,
		UpdatedAt:     j.UpdatedAt,
		CompletedAt:   j.CompletedAt,
		Error:         j.Error,
		StepOrder:     j.StepOrder,
		Resources:     j.Resources,
	}

	if len(j.Steps) == 0 {
		return shadow, nil
	}

	var root yaml.Node
	if err := root.Encode(shadow); err != nil {
		return nil, err
	}
	doc := &root
	if doc.Kind == yaml.DocumentNode && len(doc.Content) == 1 {
		doc = doc.Content[0]
	}
	doc.Content = append(doc.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "steps"},
		stepsNode,
	)
	return doc, nil
}

// AWSDeployResource is a persisted AWS resource handle recorded in a deploy journal.
type AWSDeployResource struct {
	Kind   string         `json:"kind" yaml:"kind"`
	Name   string         `json:"name,omitempty" yaml:"name,omitempty"`
	ID     string         `json:"id,omitempty" yaml:"id,omitempty"`
	ARN    string         `json:"arn,omitempty" yaml:"arn,omitempty"`
	Status ResourceStatus `json:"status" yaml:"status"`

	DNS string `json:"dns,omitempty" yaml:"dns,omitempty"`

	LastStep   string `json:"last_step,omitempty" yaml:"last_step,omitempty"`
	LastStepOp string `json:"last_step_op,omitempty" yaml:"last_step_op,omitempty"`

	Error     string `json:"error,omitempty" yaml:"error,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty" yaml:"updated_at,omitempty"`
}
