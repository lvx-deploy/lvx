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

package model

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

// WithHFConfig returns a copy enriched from the immutable source revision when
// a previously resolved model predates config metadata capture.
func WithHFConfig(ctx context.Context, source common.ModelSource) common.ModelSource {
	if source.HuggingFace == nil || source.HuggingFace.Config != nil {
		return source
	}
	hf := *source.HuggingFace
	if hf.RepoID == "" || hf.Revision == "" {
		return source
	}
	hf.Config = fetchHFConfig(ctx, hfRevisionAPIURL(hf.RepoID, hf.Revision), hf.RepoID, hf.Revision)
	source.HuggingFace = &hf
	return source
}

// fetchHFConfig is best effort: older models and private repos may not expose a
// Transformers config. Unknown metadata must never be interpreted as support.
func fetchHFConfig(ctx context.Context, apiURL, repoID, revision string) *common.HFModelConfig {
	base, err := url.Parse(apiURL)
	if err != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http") {
		return nil
	}
	base.Path = "/" + repoID + "/resolve/" + revision + "/config.json"
	base.RawPath, base.RawQuery, base.Fragment = "", "", ""
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String(), nil)
	if err != nil {
		return nil
	}
	if token := os.Getenv(plan.EnvVarHuggingFaceToken); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil
	}
	return parseHFConfig(body)
}

func parseHFConfig(body []byte) *common.HFModelConfig {
	type textConfig struct {
		ModelType      string          `json:"model_type"`
		MaxPosition    int             `json:"max_position_embeddings"`
		RopeScaling    json.RawMessage `json:"rope_scaling"`
		RopeParameters json.RawMessage `json:"rope_parameters"`
	}
	var raw struct {
		Architectures  []string        `json:"architectures"`
		ModelType      string          `json:"model_type"`
		MaxPosition    int             `json:"max_position_embeddings"`
		RopeScaling    json.RawMessage `json:"rope_scaling"`
		RopeParameters json.RawMessage `json:"rope_parameters"`
		Text           *textConfig     `json:"text_config"`
	}
	if json.Unmarshal(body, &raw) != nil {
		return nil
	}
	config := &common.HFModelConfig{Architectures: raw.Architectures, ModelType: raw.ModelType}
	max, scaling, parameters := raw.MaxPosition, raw.RopeScaling, raw.RopeParameters
	if raw.Text != nil {
		config.TextModelType = raw.Text.ModelType
		max, scaling, parameters = raw.Text.MaxPosition, raw.Text.RopeScaling, raw.Text.RopeParameters
	}
	if max > 0 && defaultRope(scaling) && defaultRope(parameters) {
		config.MaxModelLen = max
	}
	if len(config.Architectures) == 0 && strings.TrimSpace(config.ModelType) == "" && config.MaxModelLen == 0 {
		return nil
	}
	return config
}

func defaultRope(raw json.RawMessage) bool {
	if len(raw) == 0 || string(raw) == "null" {
		return true
	}
	var value map[string]json.RawMessage
	if json.Unmarshal(raw, &value) != nil {
		return false
	}
	if len(value) == 0 {
		return true
	}
	var typ string
	if json.Unmarshal(value["rope_type"], &typ) != nil {
		return false
	}
	return typ == "default"
}
