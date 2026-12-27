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
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func ResolvedModelAdvisory(img plan.Image) (bytes int64, signal common.ModelAdvisorySignal) {
	if img.Resolved == nil {
		return 0, common.ModelAdvisorySignalNone
	}
	return img.Resolved.Model.Source.AdvisorySizingBytes()
}
