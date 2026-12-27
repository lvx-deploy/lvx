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
	"net/url"
	"strings"
)

const (
	vllmChatCompletionsPath          = "/v1/chat/completions"
	endpointTryCurlAPIKeyPlaceholder = "$API_KEY"
)

// EndpointTryItParams configures the post-deploy vLLM chat smoke test.
type EndpointTryItParams struct {
	BaseURL      string
	RequiresAuth bool
	APIKeyToken  string
}

// endpointChatCompletionsURL appends the OpenAI-compatible vLLM chat path to an endpoint base URL.
func endpointChatCompletionsURL(baseURL string) string {
	base := strings.TrimSpace(baseURL)
	if base == "" {
		return ""
	}
	return strings.TrimSuffix(base, "/") + vllmChatCompletionsPath
}

func formatTryCurlChatCompletions(chatURL string, requiresAuth bool, apiKeyToken string) string {
	var b strings.Builder
	b.WriteString("curl -N ")
	b.WriteString(chatURL)
	if requiresAuth {
		b.WriteString(" \\\n")
		writeTryCurlAuthHeader(&b, apiKeyToken)
	}
	b.WriteString(" \\\n")
	b.WriteString("  -H \"Content-Type: application/json\" \\\n")
	b.WriteString(`  -d '{
    "messages": [{"role": "user", "content": "Tell me a joke"}],
    "max_tokens": 64,
    "stream": false
  }'`)
	return b.String()
}

func writeTryCurlAuthHeader(b *strings.Builder, apiKeyToken string) {
	token := strings.TrimSpace(apiKeyToken)
	if token == "" {
		token = endpointTryCurlAPIKeyPlaceholder
	}
	b.WriteString("  -H \"Authorization: Bearer ")
	b.WriteString(token)
	b.WriteString("\"")
}

func formatEndpointTryIt(p EndpointTryItParams) string {
	return formatTryCurlChatCompletions(endpointChatCompletionsURL(p.BaseURL), p.RequiresAuth, p.APIKeyToken)
}

func hostnameFromBaseURL(baseURL string) string {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(u.Hostname())
}
