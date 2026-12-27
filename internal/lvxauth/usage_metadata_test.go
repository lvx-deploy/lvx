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
	"strings"
	"testing"
	"time"
)

func TestUsageMetadataStream(t *testing.T) {
	f := &sseFilter{start: time.Now()}
	input := "data: {\"choices\":[{\"index\":0,\"delta\":{\"reasoning\":\"private\"}}]}\n\n" +
		"data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"answer\"}}]}\n\n" +
		"data: {\"choices\":[{\"index\":0,\"finish_reason\":\"stop\"}]}\n\n" +
		"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":50,\"completion_tokens\":9,\"total_tokens\":59,\"prompt_tokens_details\":{\"cached_tokens\":32},\"completion_tokens_details\":{\"reasoning_tokens\":4}}}\n\n"
	var out strings.Builder
	for _, b := range []byte(input) {
		out.Write(f.feed([]byte{b}))
	}
	if out.String() != input || f.ttft == nil || f.finish != "stop" || f.tokens.cached == nil || *f.tokens.cached != 32 || f.tokens.reasoning == nil || *f.tokens.reasoning != 4 {
		t.Fatalf("unexpected stream metadata: %+v", f)
	}
}

func TestChatChoicePrivacy(t *testing.T) {
	for _, tc := range []struct {
		input, finish string
		visible       bool
	}{
		{`{"choices":[{"index":0,"delta":{"reasoning":"secret"},"finish_reason":"length"}]}`, "length", false},
		{`{"choices":[{"index":0,"finish_reason":"private-secret"}]}`, "other", false},
		{`{"choices":[{"index":1,"delta":{"content":"secret"}}]}`, "", false},
	} {
		visible, finish := chatChoice([]byte(tc.input))
		if visible != tc.visible || finish != tc.finish {
			t.Fatalf("unexpected metadata %v %q", visible, finish)
		}
	}
}
