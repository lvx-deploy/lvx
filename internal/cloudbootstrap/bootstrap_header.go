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

package cloudbootstrap

import (
	"io"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

const bootstrapCommandTitle = "Cloud Bootstrap"

// WriteBootstrapCommandHeader prints the compact bootstrap command header on the session stdout.
func WriteBootstrapCommandHeader(session clioutput.Session, sty *styles.Styles, ctx SessionFailureContext) {
	if session == nil {
		return
	}
	sw := clioutput.NewStreamWriterFromSession(session)
	writeBootstrapCommandHeaderStream(sw, ctx)
}

// WriteBootstrapCommandHeaderToWriter prints the compact bootstrap header to w (tests).
func WriteBootstrapCommandHeaderToWriter(w io.Writer, sty *styles.Styles, ctx SessionFailureContext) {
	if w == nil {
		return
	}
	sw := clioutput.NewStreamWriter(w, sty)
	writeBootstrapCommandHeaderStream(sw, ctx)
}

func writeBootstrapCommandHeaderStream(sw clioutput.StreamWriter, ctx SessionFailureContext) {
	header := clioutput.RenderCommandHeaderCompact(sw.Sty, bootstrapCommandTitle, ctx.ProjectName, ctx.ProjectID, credentialFailureHeaderEntries(ctx))
	_ = sw.WriteRaw(clioutput.FormatCommandDocumentHeader(header))
}
