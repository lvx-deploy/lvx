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

package common

// ModelAdvisorySignal identifies which resolved metric drives GPU sizing advisories.
type ModelAdvisorySignal int

const (
	ModelAdvisorySignalNone ModelAdvisorySignal = iota
	ModelAdvisorySignalWeight
	ModelAdvisorySignalRepository
)

// AdvisorySizingBytes returns the byte size and signal used for GPU capacity advisories.
// Estimated tensor weight size is preferred over Hugging Face repository storage size.
func (s ModelSource) AdvisorySizingBytes() (bytes int64, signal ModelAdvisorySignal) {
	if s.HFEstimatedWeightBytes() > 0 {
		return s.HFEstimatedWeightBytes(), ModelAdvisorySignalWeight
	}
	if s.HFUsedStorageBytes() > 0 {
		return s.HFUsedStorageBytes(), ModelAdvisorySignalRepository
	}
	return 0, ModelAdvisorySignalNone
}
