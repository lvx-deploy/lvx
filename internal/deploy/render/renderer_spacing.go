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

import (
	"lvx-deploy/internal/clioutput"
)

// Live deploy footer spacing (see printDeployFooterLocked):
//
//   - When the footer redraws live, it (including its leading gap row) and the ANSI clear are
//     written through an untracked Overlay, so erasing it leaves the block tracker's view of the
//     screen unchanged. Without a live footer it is an ordinary Block.
//   - The model-staging queue board uses the same overlay while the watch is running
//     (renderer_staging.go). endWatch erases it and writes the last snapshot as a normal block.
//
// Follow-up output rules:
//
//   - After endWatch detach: printWatchBlockAfterStream or printWatchStreamFollowUp - flush with
//     prior clioutput.
//   - After a normal block: printWatchBlockWithSectionEnd ends the block (endStreamBlock) after
//     the status/hint lines.
//
// Never write "\n" for spacing: titles are Blocks, line-by-line blocks finish with endStreamBlock.

func (r *Renderer) printWatchStreamFollowUp(kind clioutput.CheckboxKind, body string) {
	_ = r.stream.WriteStatus(kind, body)
}

func (r *Renderer) printWatchBlockAfterStream(kind clioutput.CheckboxKind, headline string, hints ...string) {
	_ = r.stream.WriteStatus(kind, headline)
	for _, hint := range hints {
		r.printHintLine(hint)
	}
}

func (r *Renderer) printWatchBlockWithSectionEnd(kind clioutput.CheckboxKind, headline string, hints ...string) {
	r.printWatchBlockAfterStream(kind, headline, hints...)
	r.endStreamBlock()
}
