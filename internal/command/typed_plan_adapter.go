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

package command

import (
	"fmt"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// DeleteAdapter is the cross-component operation needed by cascade deletion.
type DeleteAdapter interface {
	Delete(project *types.Project, id string) (bool, error)
}

// TypedPlanAdapter supplies typed collection, selection, and intent operations
// to the shared component command workflows.
type TypedPlanAdapter[T any] struct {
	Kind           string
	Collection     func(*types.Project) *[]T
	ID             func(T) string
	Name           func(T) string
	Action         func(T) common.Action
	SetAction      func(*T, common.Action)
	Deployed       func(*types.Project, string) bool
	Resolve        func([]T, string) (*T, error)
	RequiresDeploy func(T, T) bool
}

// Find resolves a component without erasing its type.
func (a TypedPlanAdapter[T]) Find(project *types.Project, ref string) (*T, error) {
	items := *a.Collection(project)
	var found *T
	var err error
	if a.Resolve != nil {
		found, err = a.Resolve(items, ref)
	} else {
		found, err = ResolveComponentRef(items, ref, a.ID, a.Name, a.Kind)
	}
	if err != nil || found == nil {
		return nil, err
	}
	return found, nil
}

// Add appends a newly created component to its plan collection.
func (a TypedPlanAdapter[T]) Add(project *types.Project, item T) {
	a.SetAction(&item, common.ActionCreate)
	items := a.Collection(project)
	*items = append(*items, item)
}

// Update replaces an existing component while preserving its deployment intent.
func (a TypedPlanAdapter[T]) Update(project *types.Project, item *T, requiresDeploy bool) error {
	id := a.ID(*item)
	items := a.Collection(project)
	for i := range *items {
		if a.ID((*items)[i]) != id {
			continue
		}
		a.SetAction(item, editOnDeployAfterEdit(a.Deployed(project, id), a.Action((*items)[i]), requiresDeploy))
		(*items)[i] = *item
		return nil
	}
	return fmt.Errorf("%s %s not found in plan", a.Kind, id)
}

func (a TypedPlanAdapter[T]) Delete(project *types.Project, id string) (bool, error) {
	items := a.Collection(project)
	for i := range *items {
		if a.ID((*items)[i]) != id {
			continue
		}
		if !a.Deployed(project, id) {
			*items = removeAt(*items, i)
			return true, nil
		}
		a.SetAction(&(*items)[i], common.ActionDelete)
		return false, nil
	}
	return false, fmt.Errorf("%s %s not found in plan", a.Kind, id)
}

// SetIntent updates a component's explicit deployment action.
func (a TypedPlanAdapter[T]) SetIntent(project *types.Project, id string, action common.Action) error {
	items := a.Collection(project)
	for i := range *items {
		if a.ID((*items)[i]) == id {
			a.SetAction(&(*items)[i], action)
			return nil
		}
	}
	return fmt.Errorf("%s %s not found in plan", a.Kind, id)
}

func (a TypedPlanAdapter[T]) Restore(project *types.Project, id string) (bool, error) {
	items := a.Collection(project)
	for i := range *items {
		if a.ID((*items)[i]) != id {
			continue
		}
		if a.Action((*items)[i]) != common.ActionDelete {
			return false, nil
		}
		a.SetAction(&(*items)[i], "")
		return true, nil
	}
	return false, fmt.Errorf("%s %s not found in plan", a.Kind, id)
}
