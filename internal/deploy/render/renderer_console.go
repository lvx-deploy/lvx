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

package render

import "lvx-deploy/internal/clioutput"

// consoleLink formats a resource link once per component/resource per deploy session.
func (r *Renderer) consoleLink(componentID, code, link string) string {
	if !r.verbose || r.dryRun || link == "" {
		return ""
	}
	key := componentID + "|" + link
	if _, seen := r.consoleLinksPrinted[key]; seen {
		return ""
	}
	if r.consoleLinksPrinted == nil {
		r.consoleLinksPrinted = make(map[string]struct{})
	}
	r.consoleLinksPrinted[key] = struct{}{}
	msg := clioutput.DefaultMessageRegistry.Get(code, link)
	return r.sty.Muted(msg.Details)
}
