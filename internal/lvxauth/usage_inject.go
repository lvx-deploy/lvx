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

package lvxauth

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

// maxUsageInjectBody caps the request body lvx-auth will read into memory to
// add stream_options. Larger or length-unknown bodies are forwarded untouched
// and their streaming token counts stay unknown.
const maxUsageInjectBody = 2 << 20

const includeUsageOption = `"stream_options":{"include_usage":true}`

// mediaType returns the lower-cased media type of a Content-Type value.
func mediaType(contentType string) string {
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ""
	}
	return mt
}

// injectStreamUsage asks the runtime to report usage on streamed chat and
// text completions by adding stream_options.include_usage=true to the
// forwarded request body. Runtimes only emit stream usage when asked.
//
// It rewrites the body only for POST requests on those two routes with a
// bounded JSON body that sets "stream": true and has no stream_options of its
// own, so a client's explicit choice is always respected. It reports whether
// the body was rewritten; the caller must then hide the extra usage chunk the
// client did not request.
func injectStreamUsage(req *http.Request, route string) bool {
	if req.Method != http.MethodPost || (route != "/v1/chat/completions" && route != "/v1/completions") {
		return false
	}
	if req.Body == nil || req.Body == http.NoBody || req.ContentLength <= 0 || req.ContentLength > maxUsageInjectBody {
		return false
	}
	if enc := req.Header.Get("Content-Encoding"); enc != "" && !strings.EqualFold(enc, "identity") {
		return false
	}
	if mediaType(req.Header.Get("Content-Type")) != "application/json" {
		return false
	}

	orig := req.Body
	body, err := io.ReadAll(io.LimitReader(orig, req.ContentLength))
	if err != nil || int64(len(body)) != req.ContentLength {
		// Forward exactly what was read plus whatever remains.
		req.Body = readCloser{Reader: io.MultiReader(bytes.NewReader(body), orig), Closer: orig}
		return false
	}
	rewritten, ok := withIncludeUsage(body)
	if !ok {
		req.Body = readCloser{Reader: bytes.NewReader(body), Closer: orig}
		return false
	}
	req.Body = readCloser{Reader: bytes.NewReader(rewritten), Closer: orig}
	req.ContentLength = int64(len(rewritten))
	req.Header.Set("Content-Length", strconv.Itoa(len(rewritten)))
	return true
}

type readCloser struct {
	io.Reader
	io.Closer
}

// withIncludeUsage appends stream_options.include_usage to a JSON object body
// that sets "stream": true and has no stream_options key. Original bytes are
// otherwise preserved.
func withIncludeUsage(body []byte) ([]byte, bool) {
	var top map[string]json.RawMessage
	if json.Unmarshal(body, &top) != nil {
		return nil, false
	}
	rawStream, ok := top["stream"]
	if !ok {
		return nil, false
	}
	var stream bool
	if json.Unmarshal(rawStream, &stream) != nil || !stream {
		return nil, false
	}
	if _, has := top["stream_options"]; has {
		return nil, false
	}

	trimmed := bytes.TrimRight(body, " \t\r\n")
	if len(trimmed) == 0 || trimmed[len(trimmed)-1] != '}' {
		return nil, false
	}
	head := bytes.TrimRight(trimmed[:len(trimmed)-1], " \t\r\n")
	sep := ","
	if len(head) > 0 && head[len(head)-1] == '{' {
		sep = ""
	}
	out := make([]byte, 0, len(head)+len(sep)+len(includeUsageOption)+1)
	out = append(out, head...)
	out = append(out, sep...)
	out = append(out, includeUsageOption...)
	out = append(out, '}')
	return out, true
}
