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
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func i64(v int64) *int64 { return &v }

func assertTokens(t *testing.T, ev map[string]any, in, out, total *int64) {
	t.Helper()
	for name, want := range map[string]*int64{"input_tokens": in, "output_tokens": out, "total_tokens": total} {
		got, has := ev[name]
		switch {
		case want == nil && has:
			t.Errorf("%s must be omitted when unreported, got %v (event %v)", name, got, ev)
		case want != nil && !has:
			t.Errorf("%s missing, want %d (event %v)", name, *want, ev)
		case want != nil && got != float64(*want):
			t.Errorf("%s = %v, want %d", name, got, *want)
		}
	}
}

// ---- extractUsage ----

func TestExtractUsage(t *testing.T) {
	tests := []struct {
		name          string
		in            string
		ok            bool
		inT, outT, tT *int64
	}{
		{
			name: "chat completion",
			in:   `{"id":"c","choices":[{"message":{"content":"hi"}}],"usage":{"prompt_tokens":420,"total_tokens":605,"completion_tokens":185}}`,
			ok:   true, inT: i64(420), outT: i64(185), tT: i64(605),
		},
		{
			name: "embeddings have no completion tokens",
			in:   `{"object":"list","data":[{"embedding":[0.1]}],"usage":{"prompt_tokens":8,"total_tokens":8}}`,
			ok:   true, inT: i64(8), tT: i64(8),
		},
		{
			name: "responses-style names",
			in:   `{"type":"response.completed","response":{"usage":{"input_tokens":5,"output_tokens":7,"total_tokens":12}}}`,
			ok:   true, inT: i64(5), outT: i64(7), tT: i64(12),
		},
		{
			name: "whitespace around key",
			in:   "{\"usage\" :\n {\"prompt_tokens\": 1, \"completion_tokens\": 2, \"total_tokens\": 3}}",
			ok:   true, inT: i64(1), outT: i64(2), tT: i64(3),
		},
		{
			name: "nested details ignored",
			in:   `{"usage":{"prompt_tokens":3,"prompt_tokens_details":{"cached_tokens":1},"completion_tokens":4,"total_tokens":7}}`,
			ok:   true, inT: i64(3), outT: i64(4), tT: i64(7),
		},
		{name: "total only", in: `{"usage":{"total_tokens":9}}`, ok: true, tT: i64(9)},
		{name: "null usage", in: `{"choices":[],"usage":null}`},
		{name: "no usage", in: `{"choices":[{"delta":{"content":"x"}}]}`},
		{name: "empty usage object", in: `{"usage":{}}`},
		{name: "non-numeric values rejected", in: `{"usage":{"prompt_tokens":"many"}}`},
		{name: "fractional values rejected", in: `{"usage":{"prompt_tokens":1.5,"total_tokens":2.5}}`},
		{name: "negative rejected", in: `{"usage":{"prompt_tokens":-1,"total_tokens":-1}}`},
		{name: "truncated object", in: `{"usage":{"prompt_tokens":1,"total_to`},
		{
			name: "escaped key inside generated text is not usage",
			in:   `{"choices":[{"message":{"content":"{\"usage\":{\"prompt_tokens\":999,\"total_tokens\":999}}"}}]}`,
		},
		{
			name: "last usage wins",
			in:   `{"usage":{"prompt_tokens":1,"total_tokens":1}} {"usage":{"prompt_tokens":2,"total_tokens":3}}`,
			ok:   true, inT: i64(2), tT: i64(3),
		},
		{
			name: "braces inside strings do not end the object",
			in:   `{"usage":{"note":"}{","prompt_tokens":4,"total_tokens":4}}`,
			ok:   true, inT: i64(4), tT: i64(4),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := extractUsage([]byte(tc.in))
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if !ok {
				return
			}
			for label, pair := range map[string][2]*int64{
				"input": {got.input, tc.inT}, "output": {got.output, tc.outT}, "total": {got.total, tc.tT},
			} {
				g, w := pair[0], pair[1]
				if (g == nil) != (w == nil) || (g != nil && *g != *w) {
					t.Errorf("%s = %v, want %v", label, deref(g), deref(w))
				}
			}
		})
	}
}

func deref(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

// ---- tailBuffer ----

func TestTailBuffer_BoundedAndFindsTrailingUsage(t *testing.T) {
	var tb tailBuffer
	filler := bytes.Repeat([]byte("x"), 100_000)
	for i := 0; i < 20; i++ {
		tb.write(filler)
		if len(tb.buf) > usageTailWindow+len(filler) {
			t.Fatalf("buffer grew to %d", len(tb.buf))
		}
	}
	tb.write([]byte(`,"usage":{"prompt_tokens":10,"completion_tokens":20,"total_tokens":30}}`))
	if len(tb.buf) > 2*usageTailWindow {
		t.Fatalf("buffer not bounded: %d", len(tb.buf))
	}
	got, ok := tb.tokens()
	if !ok || *got.total != 30 || *got.input != 10 || *got.output != 20 {
		t.Fatalf("tokens = %+v ok=%v", got, ok)
	}
}

func TestTailBuffer_UsageBeyondWindowIsUnknown(t *testing.T) {
	var tb tailBuffer
	tb.write([]byte(`{"usage":{"prompt_tokens":1,"total_tokens":1}}`))
	tb.write(bytes.Repeat([]byte(" "), usageTailWindow+10))
	if _, ok := tb.tokens(); ok {
		t.Fatal("usage outside the bounded window must be reported as unknown, never guessed")
	}
}

func TestTailBuffer_SmallWritesAcrossBoundaries(t *testing.T) {
	var tb tailBuffer
	body := `{"choices":[],"usage":{"prompt_tokens":6,"completion_tokens":7,"total_tokens":13}}`
	for i := 0; i < len(body); i += 5 {
		end := i + 5
		if end > len(body) {
			end = len(body)
		}
		tb.write([]byte(body[i:end]))
	}
	got, ok := tb.tokens()
	if !ok || *got.total != 13 {
		t.Fatalf("tokens = %+v ok=%v", got, ok)
	}
}

// ---- sseFilter ----

func chatChunk(content string, usageNull bool) string {
	u := ""
	if usageNull {
		u = `,"usage":null`
	}
	return `data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"content":` +
		strconv.Quote(content) + `},"finish_reason":null}]` + u + "}\n\n"
}

const usageOnlyChunk = `data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[],"usage":{"prompt_tokens":42,"total_tokens":50,"completion_tokens":8}}` + "\n\n"
const doneEvent = "data: [DONE]\n\n"

func splitRandom(s string, rng *rand.Rand) []string {
	var parts []string
	for len(s) > 0 {
		n := 1 + rng.Intn(40)
		if n > len(s) {
			n = len(s)
		}
		parts = append(parts, s[:n])
		s = s[n:]
	}
	return parts
}

func runFilter(f *sseFilter, parts []string) string {
	var out strings.Builder
	for _, p := range parts {
		if f.strip {
			out.Write(f.feed([]byte(p)))
		} else {
			f.feed([]byte(p))
			out.WriteString(p)
		}
	}
	out.Write(f.flush())
	return out.String()
}

func TestSSEFilter_StripsOnlyUsageOnlyChunkAcrossAnyChunking(t *testing.T) {
	stream := chatChunk("Hel", true) + chatChunk("lo \n", true) + chatChunk("{\"usage\":{\"prompt_tokens\":9}}", true) +
		usageOnlyChunk + doneEvent
	want := chatChunk("Hel", true) + chatChunk("lo \n", true) + chatChunk("{\"usage\":{\"prompt_tokens\":9}}", true) + doneEvent

	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 200; i++ {
		f := &sseFilter{strip: true}
		got := runFilter(f, splitRandom(stream, rng))
		if got != want {
			t.Fatalf("iteration %d: stripped stream differs\n got: %q\nwant: %q", i, got, want)
		}
		if !f.have || *f.tokens.input != 42 || *f.tokens.output != 8 || *f.tokens.total != 50 {
			t.Fatalf("tokens = %+v have=%v", f.tokens, f.have)
		}
	}
}

func TestSSEFilter_ObserveModeNeverAltersStream(t *testing.T) {
	stream := chatChunk("a", true) + usageOnlyChunk + doneEvent
	rng := rand.New(rand.NewSource(2))
	for i := 0; i < 100; i++ {
		f := &sseFilter{}
		if got := runFilter(f, splitRandom(stream, rng)); got != stream {
			t.Fatalf("observe mode altered the stream: %q", got)
		}
		if !f.have || *f.tokens.total != 50 {
			t.Fatalf("tokens = %+v have=%v", f.tokens, f.have)
		}
	}
}

func TestSSEFilter_ChunkWithChoicesAndUsageIsKept(t *testing.T) {
	// continuous usage stats: usage object on a content chunk must not be dropped.
	ev := `data: {"choices":[{"delta":{"content":"x"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}` + "\n\n"
	f := &sseFilter{strip: true}
	if got := runFilter(f, []string{ev, doneEvent}); got != ev+doneEvent {
		t.Fatalf("content chunk with usage was dropped: %q", got)
	}
	if !f.have || *f.tokens.total != 2 {
		t.Fatalf("tokens = %+v", f.tokens)
	}
}

func TestSSEFilter_NoUsageChunkLeavesTokensUnknown(t *testing.T) {
	stream := chatChunk("a", false) + chatChunk("b", false) + doneEvent
	f := &sseFilter{strip: true}
	if got := runFilter(f, []string{stream}); got != stream {
		t.Fatalf("stream altered: %q", got)
	}
	if f.have {
		t.Fatal("tokens must be unknown when the runtime sent no usage")
	}
}

func TestSSEFilter_CRLFDelimiters(t *testing.T) {
	crlf := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
	stream := crlf(chatChunk("a", true) + usageOnlyChunk + doneEvent)
	f := &sseFilter{strip: true}
	got := runFilter(f, splitRandom(stream, rand.New(rand.NewSource(3))))
	if want := crlf(chatChunk("a", true) + doneEvent); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if !f.have {
		t.Fatal("usage not captured from CRLF stream")
	}
}

func TestSSEFilter_IncompleteTrailingEventIsFlushed(t *testing.T) {
	f := &sseFilter{strip: true}
	got := runFilter(f, []string{chatChunk("a", true), `data: {"partial`})
	if want := chatChunk("a", true) + `data: {"partial`; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSSEFilter_OversizedEventFallsBackToPassThrough(t *testing.T) {
	huge := "data: " + strings.Repeat("a", sseMaxPending+10)
	f := &sseFilter{strip: true}
	var out strings.Builder
	out.Write(f.feed([]byte(huge)))
	out.Write(f.feed([]byte("\n\n" + usageOnlyChunk)))
	out.Write(f.flush())
	if want := huge + "\n\n" + usageOnlyChunk; out.String() != want {
		t.Fatal("overflow must forward every byte unchanged")
	}
	if len(f.pending) != 0 {
		t.Fatalf("pending not released: %d", len(f.pending))
	}
}

// ---- request injection ----

func TestWithIncludeUsage(t *testing.T) {
	tests := []struct {
		name string
		in   string
		ok   bool
	}{
		{"stream true", `{"model":"m","messages":[],"stream":true}`, true},
		{"stream true first", `{"stream":true,"model":"m"}`, true},
		{"only stream", `{"stream":true}`, true},
		{"spaced and trailing whitespace", "{ \"stream\" : true }\n\n", true},
		{"stream false", `{"stream":false}`, false},
		{"stream missing", `{"model":"m"}`, false},
		{"stream not bool", `{"stream":"true"}`, false},
		{"client stream_options respected", `{"stream":true,"stream_options":{"include_usage":false}}`, false},
		{"client include_usage respected", `{"stream":true,"stream_options":{"include_usage":true}}`, false},
		{"null stream_options respected", `{"stream":true,"stream_options":null}`, false},
		{"array body", `[{"stream":true}]`, false},
		{"not json", `stream=true`, false},
		{"empty", ``, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, ok := withIncludeUsage([]byte(tc.in))
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if !ok {
				return
			}
			var orig, got map[string]json.RawMessage
			if err := json.Unmarshal([]byte(tc.in), &orig); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("rewritten body is not valid JSON: %v\n%s", err, out)
			}
			for k, v := range orig {
				if string(got[k]) != string(v) {
					t.Errorf("field %q changed: %s -> %s", k, v, got[k])
				}
			}
			if string(got["stream_options"]) != `{"include_usage":true}` || len(got) != len(orig)+1 {
				t.Fatalf("unexpected rewrite: %s", out)
			}
		})
	}
}

func jsonRequest(method, target, body string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("Content-Type", "application/json")
	return req
}

func TestInjectStreamUsage_Eligibility(t *testing.T) {
	const streamBody = `{"model":"m","stream":true}`
	chat := "/v1/chat/completions"
	tests := []struct {
		name   string
		mutate func(*http.Request)
		route  string
		method string
		inject bool
	}{
		{name: "chat", route: chat, method: http.MethodPost, inject: true},
		{name: "completions", route: "/v1/completions", method: http.MethodPost, inject: true},
		{name: "embeddings route", route: "/v1/embeddings", method: http.MethodPost},
		{name: "other route", route: "other", method: http.MethodPost},
		{name: "GET", route: chat, method: http.MethodGet},
		{name: "charset content type", route: chat, method: http.MethodPost, inject: true,
			mutate: func(r *http.Request) { r.Header.Set("Content-Type", "application/json; charset=utf-8") }},
		{name: "non-json content type", route: chat, method: http.MethodPost,
			mutate: func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }},
		{name: "missing content type", route: chat, method: http.MethodPost,
			mutate: func(r *http.Request) { r.Header.Del("Content-Type") }},
		{name: "compressed request", route: chat, method: http.MethodPost,
			mutate: func(r *http.Request) { r.Header.Set("Content-Encoding", "gzip") }},
		{name: "unknown length", route: chat, method: http.MethodPost,
			mutate: func(r *http.Request) { r.ContentLength = -1 }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := jsonRequest(tc.method, "/x", streamBody)
			if tc.mutate != nil {
				tc.mutate(req)
			}
			orig := req.ContentLength
			got := injectStreamUsage(req, tc.route)
			if got != tc.inject {
				t.Fatalf("inject = %v, want %v", got, tc.inject)
			}
			body, _ := io.ReadAll(req.Body)
			if tc.inject {
				if !strings.Contains(string(body), includeUsageOption) || req.ContentLength != int64(len(body)) {
					t.Fatalf("body = %s ContentLength = %d", body, req.ContentLength)
				}
			} else if string(body) != streamBody || req.ContentLength != orig {
				t.Fatalf("ineligible request was modified: %q len=%d", body, req.ContentLength)
			}
		})
	}
}

func TestInjectStreamUsage_OversizedBodyUntouched(t *testing.T) {
	big := `{"stream":true,"prompt":"` + strings.Repeat("a", maxUsageInjectBody) + `"}`
	req := jsonRequest(http.MethodPost, "/x", big)
	if injectStreamUsage(req, "/v1/chat/completions") {
		t.Fatal("oversized body must not be buffered or rewritten")
	}
	body, _ := io.ReadAll(req.Body)
	if string(body) != big {
		t.Fatal("oversized body altered")
	}
}

func TestInjectStreamUsage_ShortBodyRestoresBytes(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/x", io.MultiReader(strings.NewReader(`{"stream":`), failingReader{}))
	req.Header.Set("Content-Type", "application/json")
	req.ContentLength = 40
	if injectStreamUsage(req, "/v1/chat/completions") {
		t.Fatal("must not inject when the body cannot be read in full")
	}
	got, err := io.ReadAll(req.Body)
	if string(got) != `{"stream":` || err == nil {
		t.Fatalf("forwarded %q err=%v; want bytes read so far then the original error", got, err)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

// ---- end-to-end through the handler ----

type upstreamCapture struct {
	mu            sync.Mutex
	body          string
	contentLength int64
	header        string
}

func (c *upstreamCapture) set(r *http.Request) []byte {
	b, _ := io.ReadAll(r.Body)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.body, c.contentLength, c.header = string(b), r.ContentLength, r.Header.Get("Content-Length")
	return b
}

func (c *upstreamCapture) snapshot() (string, int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.body, c.contentLength
}

// vllmUpstream mimics vLLM: chunks carry "usage":null and a final usage-only
// chunk is sent only when the request carried stream_options.include_usage.
func vllmUpstream(t *testing.T, capture *upstreamCapture, honorUsage bool) (*httptest.Server, func(includeUsage bool) []string) {
	t.Helper()
	events := func(includeUsage bool) []string {
		ev := []string{chatChunk("Hel", includeUsage), chatChunk("lo", includeUsage)}
		if includeUsage {
			ev = append(ev, usageOnlyChunk)
		}
		return append(ev, doneEvent)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := capture.set(r)
		var req struct {
			StreamOptions struct {
				IncludeUsage bool `json:"include_usage"`
			} `json:"stream_options"`
		}
		_ = json.Unmarshal(body, &req)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		for _, ev := range events(honorUsage && req.StreamOptions.IncludeUsage) {
			_, _ = io.WriteString(w, ev)
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(s.Close)
	return s, events
}

func doStream(t *testing.T, frontURL, body string) string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, frontURL+"/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUsageTokens_StreamInjectedAndHiddenFromClient(t *testing.T) {
	var cap upstreamCapture
	up, events := vllmUpstream(t, &cap, true)
	h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)
	front := httptest.NewServer(h.handler)
	t.Cleanup(front.Close)

	reqBody := `{"model":"m","messages":[{"role":"user","content":"hi"}],"stream":true}`
	got := doStream(t, front.URL, reqBody)

	// The client did not ask for usage: it receives the stream as if
	// include_usage had never been set, minus the extra chunk. Chunks keep the
	// runtime's "usage":null field, which is part of the OpenAI chunk schema.
	want := strings.Join(append(events(true)[:2], doneEvent), "")
	if got != want {
		t.Fatalf("client stream\n got: %q\nwant: %q", got, want)
	}
	if strings.Contains(got, `"choices":[]`) || strings.Contains(got, "prompt_tokens") {
		t.Fatal("usage-only chunk leaked to a client that did not request it")
	}

	upBody, upLen := cap.snapshot()
	if !strings.Contains(upBody, includeUsageOption) || upLen != int64(len(upBody)) {
		t.Fatalf("upstream body = %q (ContentLength %d)", upBody, upLen)
	}

	waitForLines(t, h.out, 1)
	ev := h.one(t)
	assertEvent(t, ev, map[string]any{"stream": true, "status": float64(200), "route": "/v1/chat/completions"})
	assertTokens(t, ev, i64(42), i64(8), i64(50))
}

func TestUsageTokens_ReasoningAndFinishMarkersSurviveProxy(t *testing.T) {
	for _, finish := range []string{"stop", "length"} {
		t.Run(finish, func(t *testing.T) {
			reasoning := `data: {"object":"chat.completion.chunk","choices":[{"delta":{"reasoning":"fixture-private-reasoning"},"finish_reason":null}],"usage":null}` + "\n\n"
			answer := ""
			if finish == "stop" {
				answer = chatChunk("fixture-private-answer", true)
			}
			terminal := `data: {"object":"chat.completion.chunk","choices":[{"delta":{},"finish_reason":` + strconv.Quote(finish) + `}],"usage":null}` + "\n\n"
			usage := `data: {"object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":23,"completion_tokens":512,"total_tokens":535}}` + "\n\n"
			want := reasoning + answer + terminal + doneEvent
			var capture upstreamCapture
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				capture.set(r)
				w.Header().Set("Content-Type", "text/event-stream")
				// Force transport fragments within JSON values and SSE delimiters.
				stream := reasoning + answer + terminal + usage + doneEvent
				for len(stream) > 0 {
					n := min(7, len(stream))
					_, _ = io.WriteString(w, stream[:n])
					w.(http.Flusher).Flush()
					stream = stream[n:]
				}
			}))
			t.Cleanup(up.Close)
			h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)
			front := httptest.NewServer(h.handler)
			t.Cleanup(front.Close)
			request := `{"model":"m","messages":[],"stream":true,"max_tokens":512,"chat_template_kwargs":{"enable_thinking":true}}`
			if got := doStream(t, front.URL, request); got != want {
				t.Fatal("proxy changed reasoning, answer, finish reason, or DONE while stripping usage")
			}
			upstream, _ := capture.snapshot()
			if !strings.Contains(upstream, `"enable_thinking":true`) || !strings.Contains(upstream, `"max_tokens":512`) {
				t.Fatal("proxy changed reasoning request settings")
			}
			waitForLines(t, h.out, 1)
			event := h.one(t)
			assertTokens(t, event, i64(23), i64(512), i64(535))
			serialized, _ := json.Marshal(event)
			if strings.Contains(string(serialized), "fixture-private") {
				t.Fatal("usage event retained generated content")
			}
		})
	}
}

func TestUsageTokens_ClientRequestedUsageIsPassedThroughUntouched(t *testing.T) {
	var cap upstreamCapture
	up, events := vllmUpstream(t, &cap, true)
	h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)
	front := httptest.NewServer(h.handler)
	t.Cleanup(front.Close)

	reqBody := `{"stream":true,"stream_options":{"include_usage":true}}`
	got := doStream(t, front.URL, reqBody)
	if got != strings.Join(events(true), "") {
		t.Fatalf("client that asked for usage must get the full stream, got %q", got)
	}
	if upBody, _ := cap.snapshot(); upBody != reqBody {
		t.Fatalf("client-set stream_options must not be rewritten: %q", upBody)
	}
	waitForLines(t, h.out, 1)
	assertTokens(t, h.one(t), i64(42), i64(8), i64(50))
}

func TestUsageTokens_RuntimeWithoutStreamUsageLeavesTokensUnknown(t *testing.T) {
	var cap upstreamCapture
	up, events := vllmUpstream(t, &cap, false)
	h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)
	front := httptest.NewServer(h.handler)
	t.Cleanup(front.Close)

	got := doStream(t, front.URL, `{"stream":true}`)
	if got != strings.Join(events(false), "") {
		t.Fatalf("stream altered: %q", got)
	}
	waitForLines(t, h.out, 1)
	ev := h.one(t)
	assertEvent(t, ev, map[string]any{"stream": true})
	assertTokens(t, ev, nil, nil, nil)
}

func TestUsageTokens_DisabledLoggingNeverRewritesRequestOrResponse(t *testing.T) {
	var cap upstreamCapture
	up, events := vllmUpstream(t, &cap, true)
	h := newUsageHarness(t, up.URL, usageAllowlist(false), nil, nil)
	front := httptest.NewServer(h.handler)
	t.Cleanup(front.Close)

	reqBody := `{"stream":true}`
	got := doStream(t, front.URL, reqBody)
	if upBody, _ := cap.snapshot(); upBody != reqBody {
		t.Fatalf("request rewritten with usage logging disabled: %q", upBody)
	}
	if got != strings.Join(events(false), "") {
		t.Fatalf("response altered with usage logging disabled: %q", got)
	}
	if evs := h.events(t); len(evs) != 0 {
		t.Fatalf("events emitted while disabled: %v", evs)
	}
}

func TestUsageTokens_StripModeStillFlushesIncrementally(t *testing.T) {
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, chatChunk("one", true))
		w.(http.Flusher).Flush()
		<-release
		_, _ = io.WriteString(w, chatChunk("two", true)+usageOnlyChunk+doneEvent)
	}))
	t.Cleanup(up.Close)
	h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)
	front := httptest.NewServer(h.handler)
	t.Cleanup(front.Close)

	req, _ := http.NewRequest(http.MethodPost, front.URL+"/v1/chat/completions", strings.NewReader(`{"stream":true}`))
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	br := bufio.NewReader(resp.Body)
	first := make(chan string, 1)
	go func() {
		line, _ := br.ReadString('\n')
		first <- line
	}()
	select {
	case line := <-first:
		if line != chatChunk("one", true)[:len(line)] {
			t.Fatalf("first line = %q", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stripping filter buffered a complete event")
	}
	close(release)
	rest, _ := io.ReadAll(br)
	if strings.Contains(string(rest), "prompt_tokens") || !strings.Contains(string(rest), "[DONE]") {
		t.Fatalf("rest = %q", rest)
	}
}

func TestUsageTokens_NonStreaming(t *testing.T) {
	const body = `{"id":"c","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"hi"}}],"usage":{"prompt_tokens":420,"total_tokens":605,"completion_tokens":185}}`
	var cap upstreamCapture
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cap.set(r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(up.Close)
	h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)

	reqBody := `{"model":"m","stream":false}`
	rr := httptest.NewRecorder()
	h.handler.ServeHTTP(rr, jsonRequest(http.MethodPost, "/v1/chat/completions", reqBody))
	if rr.Body.String() != body {
		t.Fatalf("response altered: %q", rr.Body.String())
	}
	if upBody, _ := cap.snapshot(); upBody != reqBody {
		t.Fatalf("non-streaming request rewritten: %q", upBody)
	}
	ev := h.one(t)
	assertEvent(t, ev, map[string]any{"stream": false})
	assertTokens(t, ev, i64(420), i64(185), i64(605))
}

func TestUsageTokens_Embeddings(t *testing.T) {
	up := okUpstream(t, http.StatusOK, `{"object":"list","data":[{"embedding":[0.1,0.2]}],"model":"m","usage":{"prompt_tokens":8,"total_tokens":8}}`)
	h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)
	h.handler.ServeHTTP(httptest.NewRecorder(), jsonRequest(http.MethodPost, "/v1/embeddings", `{"input":"x"}`))
	assertTokens(t, h.one(t), i64(8), nil, i64(8))
}

func TestUsageTokens_UnavailableCases(t *testing.T) {
	tests := []struct {
		name        string
		status      int
		contentType string
		body        string
	}{
		{"no usage object", 200, "application/json", `{"choices":[]}`},
		{"null usage", 200, "application/json", `{"usage":null}`},
		{"error response", 400, "application/json", `{"error":"bad","usage":{"prompt_tokens":5,"total_tokens":5}}`},
		{"non-json body", 200, "text/plain", `usage {"usage":{"prompt_tokens":5}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(up.Close)
			h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)
			rr := httptest.NewRecorder()
			h.handler.ServeHTTP(rr, jsonRequest(http.MethodPost, "/v1/chat/completions", `{}`))
			if rr.Body.String() != tc.body {
				t.Fatalf("response altered: %q", rr.Body.String())
			}
			ev := h.one(t)
			assertEvent(t, ev, map[string]any{"status": float64(tc.status)})
			assertTokens(t, ev, nil, nil, nil)
		})
	}
}

func TestUsageTokens_CompressedResponseLeavesTokensUnknown(t *testing.T) {
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte(`{"usage":{"prompt_tokens":5,"total_tokens":5}}`))
	_ = zw.Close()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(gz.Bytes())
	}))
	t.Cleanup(up.Close)
	h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)

	req := jsonRequest(http.MethodPost, "/v1/chat/completions", `{}`)
	req.Header.Set("Accept-Encoding", "gzip")
	rr := httptest.NewRecorder()
	h.handler.ServeHTTP(rr, req)
	if !bytes.Equal(rr.Body.Bytes(), gz.Bytes()) {
		t.Fatal("compressed body must be forwarded unchanged")
	}
	assertTokens(t, h.one(t), nil, nil, nil)
}

func TestUsageTokens_StreamDisconnectBeforeUsageLeavesTokensUnknown(t *testing.T) {
	var cap upstreamCapture
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cap.set(r)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, chatChunk("one", true))
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(up.Close)
	h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)
	front := httptest.NewServer(h.handler)
	t.Cleanup(front.Close)

	req, _ := http.NewRequest(http.MethodPost, front.URL+"/v1/chat/completions", strings.NewReader(`{"stream":true}`))
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bufio.NewReader(resp.Body).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	waitForLines(t, h.out, 1)
	ev := h.one(t)
	assertEvent(t, ev, map[string]any{"error": "client_disconnected", "stream": true})
	assertTokens(t, ev, nil, nil, nil)
}

func TestUsageTokens_NeverLogsGeneratedText(t *testing.T) {
	up := okUpstream(t, http.StatusOK, `{"choices":[{"message":{"content":"TOP_SECRET_ANSWER"}}],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}`)
	h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)
	h.handler.ServeHTTP(httptest.NewRecorder(), jsonRequest(http.MethodPost, "/v1/chat/completions", `{"messages":[{"content":"TOP_SECRET_PROMPT"}]}`))
	h.log.Close()
	raw := strings.Join(h.out.lines(), "\n")
	if strings.Contains(raw, "TOP_SECRET") {
		t.Fatalf("content leaked into usage event: %s", raw)
	}
}
