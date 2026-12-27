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

package plan

// StagingModelSeed holds primitive fields for seeding a state model during deploy.
type StagingModelSeed struct {
	ID, Name   string
	SourceType string
	HFRepoID   string
	HFRevision string
}

// StagingModelSeed returns seed data for a STAGING state model entry.
func (m Model) StagingModelSeed() (StagingModelSeed, bool) {
	if m.Resolved == nil {
		return StagingModelSeed{}, false
	}
	seed := StagingModelSeed{
		ID:         m.ID,
		Name:       m.Name,
		SourceType: string(m.Resolved.Source.Type),
	}
	if hf := m.Resolved.Source.HuggingFace; hf != nil {
		seed.HFRepoID = hf.RepoID
		seed.HFRevision = hf.Revision
	}
	return seed, true
}

// StagingImageSeed holds primitive fields for seeding a state image during deploy.
type StagingImageSeed struct {
	ID, Name, ModelID, InstanceType, BundleName string
}

// StagingImageSeed returns seed data for a BUILDING state image entry.
func (img Image) StagingImageSeed() (StagingImageSeed, bool) {
	if img.Resolved == nil {
		return StagingImageSeed{}, false
	}
	return StagingImageSeed{
		ID:           img.ID,
		Name:         img.Name,
		ModelID:      img.ModelID,
		InstanceType: img.InstanceType,
		BundleName:   img.Resolved.BundleName,
	}, true
}
