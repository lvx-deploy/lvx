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
	"fmt"
	"io"
	"strings"

	"lvx-deploy/internal/clioutput"
)

func (r *Renderer) printEndpointTryIt(p EndpointTryItParams) {
	if strings.TrimSpace(p.BaseURL) == "" {
		return
	}
	r.pauseDeployFooter()
	writeEndpointTryItContent(r.out, p)
	r.resumeDeployFooter()
}

func writeEndpointTryItContent(out io.Writer, p EndpointTryItParams) {
	_ = clioutput.WriteStreamLine(out, "")
	_ = clioutput.WriteStreamLine(out, `Try your endpoint. Change "stream" to true to see the reply as it arrives.`)
	_ = clioutput.WriteStreamLine(out, "")
	_ = clioutput.WriteStreamMultiline(out, formatEndpointTryIt(p))
	_ = clioutput.WriteStreamLine(out, "")
}

func writeEndpointDNSPropagationHint(out io.Writer, baseURL string) {
	hostname := hostnameFromBaseURL(baseURL)
	if hostname == "" {
		return
	}
	_ = clioutput.WriteStreamLine(out, "")
	_ = clioutput.WriteStreamLine(out, "DNS can take a few minutes to propagate on your machine.")
	_ = clioutput.WriteStreamLine(out, fmt.Sprintf("If curl fails locally, run `dig %s` and flush your system DNS cache.", hostname))
}
