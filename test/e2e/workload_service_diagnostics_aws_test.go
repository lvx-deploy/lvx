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
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"
)

//go:embed testdata/workload_service_diagnostics.py
var workloadServiceDiagnosticsPython string

// captureWorkloadServiceBootDiagnostic obtains only bounded counters and
// predefined state labels, never raw container logs or request data. It is
// called before teardown on a failed service deployment while SSM is online.
func captureWorkloadServiceBootDiagnostic(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, serviceID, evidenceDir string) error {
	if validateLiveComponentID(common.ComponentKindService, serviceID) != nil {
		return fmt.Errorf("diagnostic requires a valid service")
	}
	identity := concurrentServiceIdentity{ASGName: defaults.ServiceAWSResourceName(scope.ProjectID, serviceID)}
	instances, err := queryConcurrentServiceASGInstances(ctx, runner, scope, []concurrentServiceIdentity{identity})
	if err != nil || len(instances[identity.ASGName]) != 1 {
		return fmt.Errorf("diagnostic requires one observed service instance")
	}
	program := workloadServiceDiagnosticsPython
	commands := []string{"python3 -c " + workloadShellQuote(program)}
	output, err := workloadSSMCommand(ctx, runner, scope, instances[identity.ASGName][0], commands)
	if err != nil {
		return fmt.Errorf("service boot diagnostic unavailable")
	}
	var result struct {
		LogBytes        int            `json:"log_bytes"`
		Markers         map[string]int `json:"markers"`
		Percentages     []int          `json:"percentages"`
		ContainerState  string         `json:"container_state"`
		ExitCode        int            `json:"exit_code"`
		RestartCount    int            `json:"restart_count"`
		MemAvailableKiB int            `json:"mem_available_kib"`
	}
	decoder := json.NewDecoder(strings.NewReader(output))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&result) != nil || result.LogBytes < 0 || result.LogBytes > 10000000 || result.MemAvailableKiB < 0 || result.RestartCount < -1 || result.ExitCode < -1 || len(result.Percentages) > 10 {
		return fmt.Errorf("invalid service diagnostic schema")
	}
	allowed := map[string]bool{"outofmemoryerror": true, "cuda out of memory": true, "traceback": true, "loading safetensors": true, "application startup complete": true, "bfloat16": true}
	if len(result.Markers) != len(allowed) {
		return fmt.Errorf("invalid service diagnostic markers")
	}
	for key, value := range result.Markers {
		if !allowed[key] || value < 0 {
			return fmt.Errorf("invalid service diagnostic markers")
		}
	}
	switch result.ContainerState {
	case "created", "running", "restarting", "exited", "dead", "paused", "unknown":
	default:
		return fmt.Errorf("invalid service diagnostic state")
	}
	for _, value := range result.Percentages {
		if value < 0 || value > 100 {
			return fmt.Errorf("invalid service diagnostic percentage")
		}
	}
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil || os.WriteFile(filepath.Join(evidenceDir, "service-boot-diagnostic.json"), data, 0600) != nil {
		return fmt.Errorf("save service boot diagnostic")
	}
	return nil
}

func TestServiceBootDiagnosticPersistsOnlyValidatedCounters(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		fail        bool
	}{{"safe", "", false}, {"unexpected content", `,"prompt":"private"`, true}} {
		t.Run(tc.name, func(t *testing.T) {
			scope := liveInventoryScope{ProjectID: "prj-test1234", Region: "us-west-2", Profile: "qualification-test"}
			serviceID := "srv-test1234"
			name := defaults.ServiceAWSResourceName(scope.ProjectID, serviceID)
			output := `{"log_bytes":10,"markers":{"outofmemoryerror":0,"cuda out of memory":0,"traceback":0,"loading safetensors":1,"application startup complete":0,"bfloat16":1},"percentages":[50],"container_state":"running","exit_code":0,"restart_count":0,"mem_available_kib":1000` + tc.extra + `}`
			runner := livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
				switch args[1] {
				case "describe-auto-scaling-groups":
					return json.Marshal(map[string]any{"AutoScalingGroups": []any{map[string]any{"AutoScalingGroupName": name, "Instances": []any{map[string]string{"InstanceId": "i-1234567890abcdef0"}}}}})
				case "send-command":
					return []byte(`{"Command":{"CommandId":"fake"}}`), nil
				case "get-command-invocation":
					return json.Marshal(map[string]string{"Status": "Success", "StandardOutputContent": output})
				default:
					return nil, fmt.Errorf("unexpected call")
				}
			})
			dir := t.TempDir()
			err := captureWorkloadServiceBootDiagnostic(context.Background(), runner, scope, serviceID, dir)
			if (err != nil) != tc.fail {
				t.Fatalf("diagnostic result: %v", err)
			}
			_, statErr := os.Stat(filepath.Join(dir, "service-boot-diagnostic.json"))
			if (statErr != nil) != tc.fail {
				t.Fatalf("unexpected saved diagnostic: %v", statErr)
			}
		})
	}
}
