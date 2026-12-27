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
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types/common"
	"strings"
	"testing"
)

func TestEndpointChatCompletionsURL(t *testing.T) {
	tests := []struct {
		base string
		want string
	}{
		{base: "http://alb.example.com", want: "http://alb.example.com/v1/chat/completions"},
		{base: "http://alb.example.com/ee", want: "http://alb.example.com/ee/v1/chat/completions"},
		{base: "https://api.example.com/v1", want: "https://api.example.com/v1/v1/chat/completions"},
		{base: "", want: ""},
	}
	for _, tt := range tests {
		if got := endpointChatCompletionsURL(tt.base); got != tt.want {
			t.Fatalf("endpointChatCompletionsURL(%q)=%q want %q", tt.base, got, tt.want)
		}
	}
}

func TestFormatTryCurlChatCompletions_AuthPlaceholder(t *testing.T) {
	got := formatTryCurlChatCompletions("http://alb.example.com/ee/v1/chat/completions", true, "")
	if !strings.Contains(got, "Bearer $API_KEY") {
		t.Fatalf("missing placeholder: %q", got)
	}
	if !strings.Contains(got, "Tell me a joke") {
		t.Fatalf("missing sample prompt: %q", got)
	}
	if !strings.Contains(got, " \\\n") {
		t.Fatalf("curl example should use line continuations: %q", got)
	}
	if !strings.HasSuffix(got, "\n    \"stream\": false\n  }'") {
		t.Fatalf("missing closed JSON body: %q", got)
	}
}

func TestFormatTryCurlChatCompletions_PublicEndpoint(t *testing.T) {
	got := formatTryCurlChatCompletions("http://alb.example.com/v1/chat/completions", false, "")
	if strings.Contains(got, "Authorization") {
		t.Fatalf("public curl must not include auth header: %q", got)
	}
}

func TestOnEndpointDeploySuccess_ShowsAPIAndCurl(t *testing.T) {
	r, buf := testRenderer(false)
	r.OnEndpointDeploySuccess("tinyedp", deployment.EndpointDeploySuccessInfo{
		BaseURL:      "http://alb.example.com/ee",
		RequiresAuth: true,
	}, common.ActionCreate)
	out := buf.String()
	for _, want := range []string{
		"Endpoint tinyedp deployed",
		"API URL: http://alb.example.com/ee/v1/chat/completions",
		`Try your endpoint. Change "stream" to true to see the reply as it arrives.`,
		"curl -N http://alb.example.com/ee/v1/chat/completions",
		"Bearer $API_KEY",
		"This endpoint uses HTTP. Add a custom hostname to use HTTPS.",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

func TestOnEndpointDeploySuccess_SuppressesTryCurl(t *testing.T) {
	r, buf := testRenderer(false)
	r.OnEndpointDeploySuccess("tinyedp", deployment.EndpointDeploySuccessInfo{
		BaseURL:         "http://alb.example.com/ee",
		RequiresAuth:    true,
		SuppressTryCurl: true,
	}, common.ActionCreate)
	out := buf.String()
	if !strings.Contains(out, "API URL: http://alb.example.com/ee/v1/chat/completions") {
		t.Fatalf("missing API URL:\n%s", out)
	}
	if strings.Contains(out, "Try your endpoint") || strings.Contains(out, "curl -N") {
		t.Fatalf("curl should be suppressed:\n%s", out)
	}
}

func TestOnEndpointDeploySuccess_ShowsDNSPropagationHintForHTTPS(t *testing.T) {
	r, buf := testRenderer(false)
	r.OnEndpointDeploySuccess("secure-api", deployment.EndpointDeploySuccessInfo{
		BaseURL:      "https://api.example.com",
		RequiresAuth: true,
	}, common.ActionCreate)
	out := buf.String()
	if strings.Contains(out, "This endpoint uses HTTP") {
		t.Fatalf("HTTPS endpoint should not show HTTP warning:\n%s", out)
	}
	if !strings.Contains(out, "DNS can take a few minutes to propagate") {
		t.Fatalf("missing propagation hint:\n%s", out)
	}
	if !strings.Contains(out, "dig api.example.com") {
		t.Fatalf("missing dig example:\n%s", out)
	}
}

func TestOnEndpointDeploySuccess_HTTPNoPropagationHint(t *testing.T) {
	r, buf := testRenderer(false)
	r.OnEndpointDeploySuccess("http-api", deployment.EndpointDeploySuccessInfo{
		BaseURL:      "http://alb.example.com",
		RequiresAuth: true,
	}, common.ActionCreate)
	out := buf.String()
	if strings.Contains(out, "DNS can take a few minutes to propagate") {
		t.Fatalf("HTTP endpoint should not show propagation hint:\n%s", out)
	}
}

func TestOnKeyDeploySuccess_ShowsTryCurlWithToken(t *testing.T) {
	r, buf := testRenderer(false)
	r.OnKeyDeploySuccess(deployment.KeyDeploySuccessInfo{
		KeyName:         "tinykey",
		Token:           "lvx_testtoken",
		EndpointBaseURL: "http://alb.example.com/ee",
		RequiresAuth:    true,
	})
	out := buf.String()
	if !strings.Contains(out, "Bearer lvx_testtoken") {
		t.Fatalf("missing token in curl:\n%s", out)
	}
	if strings.Contains(out, "$API_KEY") {
		t.Fatalf("should use real token, got:\n%s", out)
	}
	if !strings.Contains(out, "\n    \"max_tokens\": 64,\n    \"stream\": false\n  }'") {
		t.Fatalf("missing multiline curl body:\n%s", out)
	}
}

func TestOnKeyDeploySuccess_TryCurlCompleteBeforeAuthManifestSync(t *testing.T) {
	r, buf := testRenderer(false)
	r.Header()
	r.OnKeyDeploySuccess(deployment.KeyDeploySuccessInfo{
		KeyName:         "tinykey",
		Token:           "lvx_testtoken",
		EndpointBaseURL: "http://alb.example.com",
		RequiresAuth:    true,
	})
	r.OnAuthManifestSync(1)
	out := buf.String()
	idxCurl := strings.Index(out, "curl -N http")
	idxSync := strings.Index(out, "Syncing")
	if idxCurl < 0 || idxSync < 0 || idxSync <= idxCurl {
		t.Fatalf("expected curl before auth manifest sync in:\n%s", out)
	}
	if !strings.Contains(out, "\n  }'\n\nSyncing") {
		t.Fatalf("expected blank line after curl before auth manifest sync:\n%s", out)
	}
}
