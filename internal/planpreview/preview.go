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

package planpreview

import (
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

// ProjectSettings is the lvx-plan.yaml project root slice shown after project edit.
type ProjectSettings struct {
	Name        string        `yaml:"name"`
	Description string        `yaml:"description,omitempty"`
	Provider    plan.Provider `yaml:"provider"`
}

// ProjectSettingsFrom extracts editable project root fields for CLI diff output.
func ProjectSettingsFrom(p plan.Project) ProjectSettings {
	return ProjectSettings{
		Name:        p.Name,
		Description: p.Desc,
		Provider:    p.Provider,
	}
}

// ProjectShellEntry is the project root slice shown after plan-for-deletion mutations.
type ProjectShellEntry struct {
	Name     string        `yaml:"name"`
	ID       string        `yaml:"id"`
	OnDeploy common.Action `yaml:"on_deploy,omitempty"`
}

// ProjectShellEntryFrom extracts project root fields including on_deploy for CLI diffs.
func ProjectShellEntryFrom(p plan.Project) ProjectShellEntry {
	return ProjectShellEntry{
		Name:     p.Name,
		ID:       p.ID,
		OnDeploy: p.OnDeploy,
	}
}

// CredentialsPlanSnippet is the credentials block as it appears under the root of lvx-plan.yaml.
type CredentialsPlanSnippet struct {
	Credentials plan.Credentials `yaml:"credentials"`
}

// CredentialsEntry returns the full credentials block for diff marshaling, including
// the top-level `credentials:` key.
func CredentialsEntry(c plan.Credentials) CredentialsPlanSnippet {
	return CredentialsPlanSnippet{Credentials: c}
}

// NetworkPlanSnippet is the network block as it appears under the root of lvx-plan.yaml.
type NetworkPlanSnippet struct {
	Network plan.Network `yaml:"network"`
}

// NetworkEntry returns the network block for diff marshaling, or nil when foundation
// is not configured. The snippet includes the top-level `network:` key.
func NetworkEntry(n plan.Network) any {
	if !n.Configured() {
		return nil
	}
	n.Edge = plan.NormalizeNetworkEdge(n.Edge)
	return NetworkPlanSnippet{Network: n}
}
