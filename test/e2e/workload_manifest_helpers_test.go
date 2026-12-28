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

package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
)

const workloadCampaignDir = "testdata/qualification/campaigns"
const EnvE2EAWSWorkloadManifest = "LVX_E2E_AWS_WORKLOAD_MANIFEST"

type workloadMatrixRow struct {
	ID                  string `json:"id"`
	Model               string `json:"model"`
	InstanceType        string `json:"instance_type"`
	ServiceInstanceType string `json:"service_instance_type"`
	Revision            string `json:"revision"`
	Gated               bool   `json:"gated"`
	Purpose             string `json:"purpose"`
	MaxGVTvCPUs         int    `json:"max_gvt_vcpus"`
	MaxGPUInstances     int    `json:"max_gpu_instances"`
	MaxModelLen         int    `json:"max_model_len"`
	ModelType           string `json:"model_type"`
	TextModelType       string `json:"text_model_type"`
	Architecture        string `json:"architecture"`
	CheckpointDType     string `json:"checkpoint_dtype"`
	TextOnly            bool   `json:"text_only"`
	ReasoningParser     string `json:"reasoning_parser"`
	MaxNumSeqs          int    `json:"max_num_seqs"`
	ExecutionDType      string `json:"execution_dtype"`
	NativeFP8           bool   `json:"native_fp8"`
	DisableThinking     bool   `json:"disable_thinking"`
	ReasoningProbe      bool   `json:"reasoning_probe"`
	MediaProbe          bool   `json:"media_probe"`
	TokenizerBackend    string `json:"tokenizer_backend"`
	OverlapControl      string `json:"overlap_control"`
	ServiceMinutes      int    `json:"service_minutes"`
	RecoveryMinutes     int    `json:"recovery_minutes"`
}
type workloadCampaign struct {
	SchemaVersion  int                 `json:"schema_version"`
	CampaignID     string              `json:"campaign_id"`
	RuntimeType    string              `json:"runtime_type"`
	RuntimeVersion string              `json:"runtime_version"`
	RuntimeDigest  string              `json:"runtime_digest"`
	Architecture   string              `json:"architecture"`
	Accelerator    string              `json:"accelerator"`
	GPUCount       int                 `json:"gpu_count"`
	Transformers   string              `json:"transformers"`
	Aiohttp        string              `json:"aiohttp"`
	Jinja2         string              `json:"jinja2"`
	MistralCommon  string              `json:"mistral_common"`
	Rows           []workloadMatrixRow `json:"rows"`
}

var workloadVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
var workloadIDPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// rejectDuplicateJSONKeys walks all objects, including nested objects, before
// decoding into structs. The standard decoder otherwise silently accepts them.
func rejectDuplicateJSONKeys(d *json.Decoder) error {
	tok, err := d.Token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return err
			}
			s, ok := key.(string)
			if !ok || seen[s] {
				return fmt.Errorf("duplicate or invalid JSON key")
			}
			seen[s] = true
			if err := rejectDuplicateJSONKeys(d); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	case '[':
		for d.More() {
			if err := rejectDuplicateJSONKeys(d); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	default:
		return fmt.Errorf("unexpected JSON delimiter")
	}
}

// Every schema field must be explicit, including false and empty values.
func requireCampaignFields(data []byte) error {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return err
	}
	require := func(fields map[string]json.RawMessage, typ reflect.Type) error {
		for i := 0; i < typ.NumField(); i++ {
			key := typ.Field(i).Tag.Get("json")
			raw, ok := fields[key]
			if !ok || string(raw) == "null" {
				return fmt.Errorf("missing campaign field")
			}
		}
		return nil
	}
	if err := require(root, reflect.TypeOf(workloadCampaign{})); err != nil {
		return err
	}
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(root["rows"], &rows); err != nil {
		return err
	}
	for _, row := range rows {
		if err := require(row, reflect.TypeOf(workloadMatrixRow{})); err != nil {
			return err
		}
	}
	return nil
}

func parseWorkloadCampaign(data []byte) (workloadCampaign, error) {
	var c workloadCampaign
	if len(data) == 0 || len(data) > 1<<20 {
		return c, fmt.Errorf("campaign size invalid")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if err := rejectDuplicateJSONKeys(d); err != nil {
		return c, fmt.Errorf("invalid campaign JSON")
	}
	if _, err := d.Token(); err != io.EOF {
		return c, fmt.Errorf("campaign has trailing data")
	}
	if err := requireCampaignFields(data); err != nil {
		return c, fmt.Errorf("missing campaign field")
	}
	d = json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return c, fmt.Errorf("invalid campaign schema")
	}
	if c.SchemaVersion != 1 || !workloadIDPattern.MatchString(c.CampaignID) || c.RuntimeType != "vllm" || !strings.HasPrefix(c.RuntimeVersion, "v") || !workloadVersionPattern.MatchString(strings.TrimPrefix(c.RuntimeVersion, "v")) || !workloadDigestPattern.MatchString(c.RuntimeDigest) || c.Architecture != "x86_64" || c.Accelerator != "nvidia" || c.GPUCount != 1 || len(c.Rows) == 0 {
		return c, fmt.Errorf("unsupported campaign")
	}
	for _, v := range []string{c.Transformers, c.Aiohttp, c.Jinja2, c.MistralCommon} {
		if !workloadVersionPattern.MatchString(v) {
			return c, fmt.Errorf("invalid dependency pin")
		}
	}
	seen := map[string]bool{}
	for _, r := range c.Rows {
		if !workloadIDPattern.MatchString(r.ID) || seen[r.ID] || strings.Count(r.Model, "/") != 1 || !workloadRevisionPattern.MatchString(r.Revision) || r.InstanceType == "" || r.ServiceInstanceType != r.InstanceType || r.MaxModelLen != 8192 || r.ServiceMinutes <= 0 || r.ServiceMinutes > 180 || r.RecoveryMinutes <= 0 || r.RecoveryMinutes > 180 || (r.TokenizerBackend != "transformers" && r.TokenizerBackend != "mistral-common") || (r.ExecutionDType != "float16" && r.ExecutionDType != "bfloat16") || (r.ReasoningParser != "" && r.ReasoningParser != "qwen3" && r.ReasoningParser != "gemma4") || r.MaxNumSeqs < 0 || (r.MediaProbe && !r.TextOnly) || (r.ReasoningProbe && r.ReasoningParser == "") || (r.NativeFP8 && r.CheckpointDType != "F8_E4M3") {
			return c, fmt.Errorf("invalid campaign row")
		}
		if r.Purpose == "representative-workload" {
			if r.MaxGPUInstances != 2 || r.MaxGVTvCPUs <= 0 || r.OverlapControl != "suspend-az-rebalance" || r.ModelType == "" || r.Architecture == "" || r.MediaProbe != r.TextOnly {
				return c, fmt.Errorf("invalid representative workload bounds")
			}
		} else if r.Purpose != "internal-regression" || r.MaxGPUInstances != 1 || r.OverlapControl != "none" || r.ReasoningProbe || r.MediaProbe {
			return c, fmt.Errorf("invalid regression workload")
		}
		seen[r.ID] = true
	}
	return c, nil
}
func loadWorkloadCampaign(path string) (workloadCampaign, string, string, error) {
	var empty workloadCampaign
	if path == "" {
		path = "vllm-0.34.0.json"
	}
	// Only a filename is accepted, not a path. EvalSymlinks protects against a
	// tracked symlink escaping the campaign directory.
	if filepath.Base(path) != path || path == "." || path == ".." {
		return empty, "", "", fmt.Errorf("campaign must be a filename")
	}
	dir, err := filepath.Abs(workloadCampaignDir)
	if err != nil {
		return empty, "", "", err
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return empty, "", "", err
	}
	entry, err := os.Lstat(filepath.Join(dir, path))
	if err != nil || !entry.Mode().IsRegular() {
		return empty, "", "", fmt.Errorf("campaign must be a regular tracked file")
	}
	full, err := filepath.EvalSymlinks(filepath.Join(dir, path))
	if err != nil || filepath.Dir(full) != dir {
		return empty, "", "", fmt.Errorf("campaign path invalid")
	}
	f, err := os.Open(full)
	if err != nil {
		return empty, "", "", fmt.Errorf("open campaign")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil {
		return empty, "", "", fmt.Errorf("read campaign")
	}
	c, err := parseWorkloadCampaign(data)
	if err != nil {
		return empty, "", "", err
	}
	sum := sha256.Sum256(data)
	return c, filepath.Join(workloadCampaignDir, path), fmt.Sprintf("%x", sum), nil
}
func defaultWorkloadRows() map[string]workloadMatrixRow {
	c, _, _, err := loadWorkloadCampaign("")
	if err != nil {
		panic(err)
	}
	rows := map[string]workloadMatrixRow{}
	for _, r := range c.Rows {
		rows[r.ID] = r
	}
	return rows
}

// assembleWorkloadChecks preserves the reviewed order without positional slices.
func assembleWorkloadChecks(row workloadMatrixRow, base, extra []workloadStep) []workloadStep {
	byName := make(map[string]workloadStep, len(base)+len(extra))
	for _, step := range append(append([]workloadStep{}, base...), extra...) {
		byName[step.Name] = step
	}
	names := append(compatibilityNames(row), "key rate limit and restoration", "key rotation", "scale to zero and restore", "replacement operational privacy and execution dtype")
	out := make([]workloadStep, 0, len(names))
	for _, name := range names {
		step, ok := byName[name]
		if !ok {
			panic("missing required workload step: " + name)
		}
		out = append(out, step)
	}
	return out
}

func compatibilityNames(row workloadMatrixRow) []string {
	names := []string{"authenticated API and streaming", "usage and privacy schema", "initial CUDA startup", "context boundary", "initial operational privacy and execution dtype", "settled no-op"}
	if row.ReasoningProbe {
		names = append(names, "reasoning API")
	}
	if row.MediaProbe {
		names = append(names, "text-only media rejection and no fetch")
	}
	return append(names, "regional workload measurement", "two-instance overlap")
}
