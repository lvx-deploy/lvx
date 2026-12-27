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

package cmd

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploycommand"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"

	"github.com/spf13/cobra"
)

func TestInstancePreparationPersistsDuringPreview(t *testing.T) {
	for _, command := range []string{"plan", "deploy dry-run"} {
		for _, offering := range []struct {
			instanceType, gpu string
			memoryMiB         int
		}{
			{instanceType: "g4dn.xlarge", gpu: "T4", memoryMiB: 16384},
			{instanceType: "g5.xlarge", gpu: "A10G", memoryMiB: 22888},
		} {
			offeredType := offering.instanceType
			t.Run(command+"/"+offeredType, func(t *testing.T) {
				t.Chdir(t.TempDir())
				var offerings, shapes atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if err := r.ParseForm(); err != nil {
						t.Errorf("parse EC2 query: %v", err)
						http.Error(w, "invalid query", http.StatusBadRequest)
						return
					}
					w.Header().Set("Content-Type", "text/xml")
					switch action := r.Form.Get("Action"); action {
					case "DescribeInstanceTypeOfferings":
						offerings.Add(1)
						fmt.Fprintf(w, `<DescribeInstanceTypeOfferingsResponse><instanceTypeOfferingSet><item><instanceType>%s</instanceType><locationType>region</locationType><location>us-west-2</location></item></instanceTypeOfferingSet></DescribeInstanceTypeOfferingsResponse>`, offeredType)
					case "DescribeInstanceTypes":
						shapes.Add(1)
						fmt.Fprintf(w, `<DescribeInstanceTypesResponse><instanceTypeSet><item><instanceType>%s</instanceType><vCpuInfo><defaultVCpus>4</defaultVCpus></vCpuInfo><processorInfo><supportedArchitectures><item>x86_64</item></supportedArchitectures></processorInfo><gpuInfo><gpus><item><manufacturer>NVIDIA</manufacturer><name>%s</name><count>1</count><memoryInfo><sizeInMiB>%d</sizeInMiB></memoryInfo></item></gpus></gpuInfo></item></instanceTypeSet></DescribeInstanceTypesResponse>`, offeredType, offering.gpu, offering.memoryMiB)
					default:
						t.Errorf("unexpected AWS operation during preview: %q", action)
						http.Error(w, "unexpected operation", http.StatusBadRequest)
					}
				}))
				t.Cleanup(server.Close)
				configureInstancePreparationAWS(t, server.URL)
				repo := repository.New()
				desired := instancePreparationPlan()
				if err := repo.WritePlan(desired); err != nil {
					t.Fatal(err)
				}
				if err := repo.WriteState(state.Project{ID: desired.ID}); err != nil {
					t.Fatal(err)
				}
				beforePlan := readInstancePreparationFile(t, repo.GetPlanPath())
				beforeState := readInstancePreparationFile(t, repo.GetStatePath())
				var prepared []byte
				for pass := 0; pass < 2; pass++ {
					var stdout, stderr bytes.Buffer
					ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
					ctx = clioutput.WithPresenter(ctx, clioutput.NewTestConsolePresenter(&stdout, &stderr))
					var err error
					if command == "plan" {
						cmd := &cobra.Command{}
						cmd.SetContext(ctx)
						err = runPlan(cmd, nil)
					} else {
						err = deploycommand.Run(ctx, deploycommand.RunOptions{DryRun: true, Yes: true})
					}
					cancel()
					if err != nil {
						t.Fatalf("preview pass %d: %v\nstdout: %s\nstderr: %s", pass, err, &stdout, &stderr)
					}
					if command == "plan" && strings.Count(stdout.String(), "vCPU quota check skipped because the project has not been bootstrapped") != 1 {
						t.Fatalf("expected one skipped quota check in plan output: %s", &stdout)
					}
					if command == "deploy dry-run" && !strings.Contains(stdout.String(), "DRY RUN") {
						t.Fatalf("did not reach dry-run simulation: %s", &stdout)
					}
					got, err := repo.ReadPlan()
					if err != nil {
						t.Fatal(err)
					}
					if got.Images[0].InstanceType != offeredType || got.Services[0].InstanceType != offeredType {
						t.Fatalf("persisted instance: image=%q service=%q, want %q", got.Images[0].InstanceType, got.Services[0].InstanceType, offeredType)
					}
					for _, gpu := range []*plan.ImageGPU{got.Images[0].Resolved.GPU, got.Services[0].GPU} {
						if gpu == nil || gpu.InstanceType != offeredType || gpu.Count != 1 || gpu.Model != offering.gpu || gpu.MemoryMiB != offering.memoryMiB || gpu.VCPU != 4 {
							t.Fatalf("instance/GPU snapshot mismatch: %+v", gpu)
						}
					}
					if got.Images[0].Resolved.Fingerprint != desired.Images[0].Resolved.Fingerprint || got.Images[0].Resolved.BundleName != desired.Images[0].Resolved.BundleName || got.Images[0].OnDeploy != common.ActionCreate || got.Services[0].OnDeploy != common.ActionCreate {
						t.Fatalf("preview changed image identity or consumed deploy intent: %+v", got)
					}
					after := readInstancePreparationFile(t, repo.GetPlanPath())
					if pass == 0 {
						if changed := !bytes.Equal(beforePlan, after); changed != (offeredType != "g5.xlarge") {
							t.Fatalf("plan content changed=%v for offered type %s", changed, offeredType)
						}
						prepared = after
					} else if !bytes.Equal(prepared, after) {
						t.Fatal("repeated instance preparation changed the normalized plan")
					}
					if !bytes.Equal(beforeState, readInstancePreparationFile(t, repo.GetStatePath())) {
						t.Fatal("preview changed the state file")
					}
				}
				if offerings.Load() == 0 || shapes.Load() == 0 {
					t.Fatalf("preview did not use the local offering/shape APIs: got %d/%d reads", offerings.Load(), shapes.Load())
				}
			})
		}
	}
}

func configureInstancePreparationAWS(t *testing.T, endpoint string) {
	t.Helper()
	if err := os.WriteFile("empty-aws-config", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		defaults.E2EStubAWSEnv: "1", defaults.E2EStubEC2OfferingsEnv: "",
		"AWS_ACCESS_KEY_ID": "unit-test", "AWS_SECRET_ACCESS_KEY": "unit-test",
		"AWS_SESSION_TOKEN": "", "AWS_PROFILE": "", "AWS_DEFAULT_PROFILE": "",
		"AWS_CONFIG_FILE": "empty-aws-config", "AWS_SHARED_CREDENTIALS_FILE": "empty-aws-config",
		"AWS_ENDPOINT_URL": endpoint, "AWS_ENDPOINT_URL_EC2": endpoint,
		"AWS_IGNORE_CONFIGURED_ENDPOINT_URLS": "false", "AWS_EC2_METADATA_DISABLED": "true",
		"AWS_MAX_ATTEMPTS": "1",
	} {
		t.Setenv(key, value)
	}
}

func instancePreparationPlan() plan.Project {
	imageGPU := &plan.ImageGPU{InstanceType: "g5.xlarge", Model: "A10G", Count: 1, MemoryMiB: 22888, VCPU: 4}
	fleetGPU := *imageGPU
	network := plan.DefaultNetwork("", 0)
	network.Edge.Enabled = true
	network.Edge.OnDeploy = common.ActionCreate
	return plan.Project{
		ID: "prj-test1234", Name: "instance-preparation", Network: network,
		Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-2"}},
		Images: []plan.Image{{
			Component: plan.Component{ID: "img-prep", OnDeploy: common.ActionCreate}, InstanceType: "g5.xlarge",
			Resolved: &plan.ImageResolution{
				Architecture: "x86_64", Accelerator: plan.ImageAcceleratorNVIDIA, GPU: imageGPU,
				Fingerprint: "sha256:pinned", BundleName: "org/model/vllm/x86_64",
				Runtime: plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM, Digest: "sha256:runtime"},
			},
		}},
		Services: []plan.Service{{
			Component: plan.Component{ID: "srv-prep", OnDeploy: common.ActionCreate}, ImageID: "img-prep",
			InstanceType: "g5.xlarge", GPU: &fleetGPU, Architecture: "x86_64", Accelerator: plan.ImageAcceleratorNVIDIA,
			TensorParallelSize: 1, Scaling: plan.ServiceScaling{MinInstances: 1, MaxInstances: 1},
		}},
	}
}

func readInstancePreparationFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
