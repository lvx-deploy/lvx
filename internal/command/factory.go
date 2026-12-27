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
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"

	"github.com/spf13/cobra"
)

// CommandSet generates cobra commands for a component type using a ComponentHandler.
type CommandSet[T any, A AddOptions, E EditOptions] struct {
	handler  ComponentHandler[T, A, E]
	adapters map[common.ComponentKind]DeleteAdapter
	addKey   func(*types.Project, types.Key)
}

// AdapterRegistry supplies the cross-component operations needed by cascade
// deletion and endpoint companion-key creation.
type AdapterRegistry struct {
	Deleters map[common.ComponentKind]DeleteAdapter
	AddKey   func(*types.Project, types.Key)
}

// NewCommandSet creates a new command set for the given component handler.
func NewCommandSet[T any, A AddOptions, E EditOptions](handler ComponentHandler[T, A, E], peers ...AdapterRegistry) *CommandSet[T, A, E] {
	adapters := map[common.ComponentKind]DeleteAdapter{handler.ComponentKind(): handler.PlanAdapter()}
	var addKey func(*types.Project, types.Key)
	for _, peer := range peers {
		for kind, adapter := range peer.Deleters {
			adapters[kind] = adapter
		}
		addKey = peer.AddKey
	}
	return &CommandSet[T, A, E]{handler: handler, adapters: adapters, addKey: addKey}
}

func (cs *CommandSet[T, A, E]) commandName() string {
	if provider, ok := cs.handler.(CommandNameProvider); ok {
		return provider.CommandName()
	}
	return string(cs.handler.ComponentKind())
}

// CreateCommands returns the root command. All components expose add, edit,
// delete, and restore; handlers that support rotation expose it as well.
func (cs *CommandSet[T, A, E]) CreateCommands() *cobra.Command {
	commandName := cs.commandName()
	short := commandName + " commands"
	long := ""
	if help, ok := cs.handler.(CommandHelpProvider); ok {
		short = help.CommandShort()
		long = help.CommandLong()
	}

	root := &cobra.Command{
		Use:   commandName,
		Short: short,
		Long:  long,
	}

	root.AddCommand(cs.addCommand(), cs.editCommand(), cs.deleteCommand(), cs.restoreCommand())
	if _, ok := cs.handler.(RotatorProvider[T]); ok {
		root.AddCommand(cs.rotateCommand())
	}
	return ProtectMutations(root)
}
