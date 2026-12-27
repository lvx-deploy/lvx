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

package clioutput

import (
	"strings"
)

// ensureTrailingSectionGap returns text ending with "\n\n" after the last visible line. Only for
// writers without block tracking; everything else uses Block.
func ensureTrailingSectionGap(text string) string {
	if text == "" {
		return ""
	}
	if strings.HasSuffix(text, "\n\n") {
		return text
	}
	if strings.HasSuffix(text, "\n") {
		return text + "\n"
	}
	return text + "\n\n"
}
