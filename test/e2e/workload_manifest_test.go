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
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestWorkloadCampaignValidation(t *testing.T) {
	data, err := os.ReadFile(workloadCampaignDir + "/vllm-0.34.0.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := parseWorkloadCampaign(data)
	if err != nil || len(c.Rows) != 8 {
		t.Fatalf("campaign: %v", err)
	}
	cases := map[string][]byte{
		"duplicate key": []byte(strings.Replace(string(data), `"schema_version": 1,`, `"schema_version": 1, "schema_version": 1,`, 1)),
		"missing field": []byte(strings.Replace(string(data), `"gated": false,`, "", 1)),
		"unknown field": []byte(strings.Replace(string(data), `"schema_version": 1,`, `"schema_version": 1, "unknown": true,`, 1)),
		"trailing JSON": append(append([]byte{}, data...), []byte(` {}`)...),
		"oversize":      make([]byte, (1<<20)+1),
	}
	for name, mutate := range map[string]func(*workloadCampaign){
		"version":                  func(c *workloadCampaign) { c.SchemaVersion = 2 },
		"duplicate row":            func(c *workloadCampaign) { c.Rows[1].ID = c.Rows[0].ID },
		"bad revision":             func(c *workloadCampaign) { c.Rows[0].Revision = "main" },
		"bad dependency":           func(c *workloadCampaign) { c.Transformers = "5.22.0; echo x" },
		"invalid backend":          func(c *workloadCampaign) { c.Rows[0].TokenizerBackend = "shell" },
		"contradictory capability": func(c *workloadCampaign) { c.Rows[0].MediaProbe = true },
		"unsafe overlap":           func(c *workloadCampaign) { c.Rows[1].MaxGPUInstances = 3 },
	} {
		cp := c
		cp.Rows = append([]workloadMatrixRow(nil), c.Rows...)
		mutate(&cp)
		cases[name], _ = json.Marshal(cp)
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := parseWorkloadCampaign(input); err == nil {
				t.Fatal("invalid campaign accepted")
			}
		})
	}
	for _, path := range []string{"../vllm-0.34.0.json", "/tmp/evil.json"} {
		if _, _, _, err := loadWorkloadCampaign(path); err == nil {
			t.Fatal("escaped campaign directory")
		}
	}
}

func TestWorkloadCampaignScenarioRoster(t *testing.T) {
	campaign, _, _, err := loadWorkloadCampaign("")
	if err != nil {
		t.Fatal(err)
	}
	common := []string{"authenticated API and streaming", "usage and privacy schema", "initial CUDA startup", "context boundary", "initial operational privacy and execution dtype", "settled no-op", "key rate limit and restoration", "key rotation", "scale to zero and restore", "replacement operational privacy and execution dtype", "model worker failure and retry"}
	optional := []string{"text-only media rejection and no fetch", "regional workload measurement", "two-instance overlap", "reasoning API"}
	toSteps := func(names []string) []workloadStep {
		var steps []workloadStep
		for _, name := range names {
			steps = append(steps, workloadStep{Name: name, Run: func(context.Context) error { return nil }})
		}
		return steps
	}
	expected := map[string]int{"compact": 18, "general-g5": 18, "general-g6": 18, "large": 18, "mistral": 17, "llama": 16, "gemma": 17}
	probes := map[string][2]bool{
		"compact": {true, true}, "general-g5": {true, true}, "general-g6": {true, true}, "large": {true, true},
		"mistral": {false, true}, "llama": {false, false}, "gemma": {false, true},
	}

	for _, row := range campaign.Rows {
		t.Run(row.ID, func(t *testing.T) {
			if row.Purpose == "internal-regression" {
				if row.ReasoningProbe || row.MediaProbe {
					t.Fatal("unexpected regression probes")
				}
				return
			}
			if got := [2]bool{row.ReasoningProbe, row.MediaProbe}; got != probes[row.ID] {
				t.Fatalf("unexpected probe capabilities: %v", got)
			}
			steps := assembleWorkloadChecks(row, toSteps(common), toSteps(optional))
			got := make([]string, 0, len(steps))
			for _, step := range steps {
				got = append(got, step.Name)
			}
			want := append([]string{}, common[:6]...)
			if row.ReasoningProbe {
				want = append(want, "reasoning API")
			}
			if row.MediaProbe {
				want = append(want, "text-only media rejection and no fetch")
			}
			want = append(want, "regional workload measurement", "two-instance overlap")
			want = append(want, common[6:10]...)
			if !reflect.DeepEqual(got, want) || len(steps)+4 != expected[row.ID] {
				t.Fatalf("unexpected roster: %v", got)
			}
		})
	}
	// A new row with an already supported capability combination needs no branch.
	synthetic := campaign.Rows[1]
	synthetic.ID = "synthetic"
	if len(assembleWorkloadChecks(synthetic, toSteps(common), toSteps(optional))) != 14 {
		t.Fatal("synthetic row not scheduled")
	}
}
