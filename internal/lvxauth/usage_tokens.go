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
	"time"
)

const (
	// usageTailWindow bounds how much of a non-streaming JSON response is kept
	// to find its trailing `usage` object. Runtimes emit usage last.
	usageTailWindow = 8 << 10

	// sseMaxPending bounds one buffered, incomplete SSE event. Beyond it the
	// filter stops inspecting the stream and passes bytes through untouched.
	sseMaxPending = 64 << 10
)

var usageKey = []byte(`"usage"`)

// usageTokens are the token counts a runtime reported. Nil means not reported;
// values are never derived or estimated.
type usageTokens struct {
	input, output, total, cached, reasoning *int64
}

// usageFields accepts both naming schemes seen across OpenAI-compatible
// routes: prompt/completion_tokens (chat, completions, embeddings) and
// input/output_tokens (responses, messages, audio).
type usageFields struct {
	PromptTokens      *json.Number    `json:"prompt_tokens"`
	CompletionTokens  *json.Number    `json:"completion_tokens"`
	InputTokens       *json.Number    `json:"input_tokens"`
	OutputTokens      *json.Number    `json:"output_tokens"`
	TotalTokens       *json.Number    `json:"total_tokens"`
	PromptDetails     json.RawMessage `json:"prompt_tokens_details"`
	InputDetails      json.RawMessage `json:"input_tokens_details"`
	CompletionDetails json.RawMessage `json:"completion_tokens_details"`
	OutputDetails     json.RawMessage `json:"output_tokens_details"`
}

func tokenCount(vals ...*json.Number) *int64 {
	for _, v := range vals {
		if v == nil {
			continue
		}
		n, err := v.Int64()
		if err != nil || n < 0 {
			return nil
		}
		return &n
	}
	return nil
}

func parseUsageFields(obj []byte) (usageTokens, bool) {
	var f usageFields
	if err := json.Unmarshal(obj, &f); err != nil {
		return usageTokens{}, false
	}
	t := usageTokens{
		input:  tokenCount(f.PromptTokens, f.InputTokens),
		output: tokenCount(f.CompletionTokens, f.OutputTokens),
		total:  tokenCount(f.TotalTokens),
	}
	t.cached = detailCount("cached_tokens", f.PromptDetails, f.InputDetails)
	t.reasoning = detailCount("reasoning_tokens", f.CompletionDetails, f.OutputDetails)
	if t.input == nil && t.output == nil && t.total == nil && t.cached == nil && t.reasoning == nil {
		return usageTokens{}, false
	}
	return t, true
}

func detailCount(key string, values ...json.RawMessage) *int64 {
	for _, raw := range values {
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		var n int64
		v := m[key]
		if len(v) > 0 && v[0] != '"' && json.Unmarshal(v, &n) == nil && n >= 0 && string(v) != "null" {
			return &n
		}
	}
	return nil
}
func chatChoice(data []byte) (bool, string) {
	var p struct {
		Choices []struct {
			Index *int `json:"index"`
			Delta struct {
				Content string `json:"content"`
			} `json:"delta"`
			Finish string `json:"finish_reason"`
		} `json:"choices"`
	}
	if json.Unmarshal(data, &p) != nil {
		return false, ""
	}
	for _, c := range p.Choices {
		if c.Index != nil && *c.Index != 0 {
			continue
		}
		if c.Index == nil && len(p.Choices) != 1 {
			continue
		}
		reason := c.Finish
		switch reason {
		case "", "stop", "length", "tool_calls", "content_filter", "function_call":
		default:
			reason = "other"
		}
		return c.Delta.Content != "", reason
	}
	return false, ""
}

// extractUsage finds the last `"usage": {...}` object in b and reads its token
// counts. b may be a truncated tail; keys inside JSON strings are escaped, so
// generated text cannot be mistaken for the key.
func extractUsage(b []byte) (usageTokens, bool) {
	end := len(b)
	for end > 0 {
		i := bytes.LastIndex(b[:end], usageKey)
		if i < 0 {
			break
		}
		if obj, ok := objectAfterKey(b[i+len(usageKey):]); ok {
			if t, ok := parseUsageFields(obj); ok {
				return t, true
			}
		}
		end = i
	}
	return usageTokens{}, false
}

func skipSpace(b []byte) []byte {
	for len(b) > 0 && (b[0] == ' ' || b[0] == '\t' || b[0] == '\r' || b[0] == '\n') {
		b = b[1:]
	}
	return b
}

// objectAfterKey returns the complete JSON object following `: ` in rest.
func objectAfterKey(rest []byte) ([]byte, bool) {
	rest = skipSpace(rest)
	if len(rest) == 0 || rest[0] != ':' {
		return nil, false
	}
	rest = skipSpace(rest[1:])
	if len(rest) == 0 || rest[0] != '{' {
		return nil, false
	}
	depth, inString, escaped := 0, false, false
	for i, c := range rest {
		switch {
		case inString:
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
		case c == '"':
			inString = true
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return rest[:i+1], true
			}
		}
	}
	return nil, false
}

// tailBuffer keeps only the last usageTailWindow bytes written to it.
type tailBuffer struct {
	buf   []byte
	total int64
}

func (t *tailBuffer) write(b []byte) {
	t.total += int64(len(b))
	if len(b) >= usageTailWindow {
		t.buf = append(t.buf[:0], b[len(b)-usageTailWindow:]...)
		return
	}
	t.buf = append(t.buf, b...)
	if len(t.buf) > 2*usageTailWindow {
		n := copy(t.buf, t.buf[len(t.buf)-usageTailWindow:])
		t.buf = t.buf[:n]
	}
}

func (t *tailBuffer) tokens() (usageTokens, bool) {
	b := t.buf
	if len(b) > usageTailWindow {
		b = b[len(b)-usageTailWindow:]
	}
	return extractUsage(b)
}

// sseFilter watches a server-sent event stream for the runtime's usage object.
// Only the current incomplete event is retained; generated content is never
// accumulated.
//
// With strip set it also removes the usage-only chunk (empty `choices`) that
// was requested by lvx-auth on the client's behalf, holding back only partial
// events until they complete. Without strip, bytes are forwarded unchanged.
type sseFilter struct {
	strip  bool
	start  time.Time
	ttft   *int64
	finish string

	pending  []byte
	overflow bool

	tokens usageTokens
	have   bool
}

// feed inspects b and returns the bytes to forward when strip is set.
func (f *sseFilter) feed(b []byte) []byte {
	if f.overflow {
		return b
	}
	f.pending = append(f.pending, b...)

	var out []byte
	pos := 0
	for {
		n := nextEventEnd(f.pending[pos:])
		if n < 0 {
			break
		}
		ev := f.pending[pos : pos+n]
		if !f.handle(ev) && f.strip {
			out = append(out, ev...)
		}
		pos += n
	}
	rest := copy(f.pending, f.pending[pos:])
	f.pending = f.pending[:rest]

	if len(f.pending) > sseMaxPending {
		if f.strip {
			out = append(out, f.pending...)
		}
		f.pending = nil
		f.overflow = true
	}
	if f.strip {
		return out
	}
	return b
}

// flush returns held-back bytes of an event that never completed.
func (f *sseFilter) flush() []byte {
	if !f.strip {
		return nil
	}
	out := f.pending
	f.pending = nil
	return out
}

// handle records usage from ev and reports whether ev is a usage-only chunk to drop.
func (f *sseFilter) handle(ev []byte) (drop bool) {
	if !f.start.IsZero() && len(ev) <= sseMaxPending && (f.ttft == nil || f.finish == "") {
		visible, finish := chatChoice(sseData(ev))
		if visible && f.ttft == nil {
			ms := time.Since(f.start).Milliseconds()
			f.ttft = &ms
		}
		if f.finish == "" {
			f.finish = finish
		}
	}
	if !bytes.Contains(ev, usageKey) {
		return false
	}
	data := sseData(ev)
	tok, ok := extractUsage(data)
	if !ok {
		return false
	}
	f.tokens, f.have = tok, true
	if !f.strip {
		return false
	}
	var p struct {
		Choices []json.RawMessage `json:"choices"`
		Usage   json.RawMessage   `json:"usage"`
	}
	if json.Unmarshal(data, &p) != nil {
		return false
	}
	usage := bytes.TrimSpace(p.Usage)
	return p.Choices != nil && len(p.Choices) == 0 && len(usage) > 0 && usage[0] == '{'
}

// nextEventEnd returns the length of the first complete event in b (including
// its blank-line terminator), or -1.
func nextEventEnd(b []byte) int {
	lf := bytes.Index(b, []byte("\n\n"))
	crlf := bytes.Index(b, []byte("\r\n\r\n"))
	switch {
	case lf < 0 && crlf < 0:
		return -1
	case crlf < 0 || (lf >= 0 && lf < crlf):
		return lf + 2
	default:
		return crlf + 4
	}
}

// sseData joins the data: lines of one event.
func sseData(ev []byte) []byte {
	var out []byte
	first := true
	for _, line := range bytes.Split(ev, []byte("\n")) {
		line = bytes.TrimRight(line, "\r")
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		line = bytes.TrimPrefix(line, []byte("data:"))
		line = bytes.TrimPrefix(line, []byte(" "))
		if !first {
			out = append(out, '\n')
		}
		first = false
		out = append(out, line...)
	}
	return out
}
