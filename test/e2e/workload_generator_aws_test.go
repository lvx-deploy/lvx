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
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// workloadGenerator owns a single tagged CPU instance. Its unique token is
// allocated and its cleanup registered before any launch can be attempted.
type workloadGenerator struct {
	runner          liveProcessRunner
	scope           liveInventoryScope
	account, token  string
	launchUncertain bool
	instanceID      string
	hfRole          string
}

// A gated tokenizer requires the project's existing Hugging Face secret. This
// narrowly scoped temporary policy is removed after generator termination.
func (g *workloadGenerator) allowGatedTokenizer(ctx context.Context, project state.Project, serviceID string) (string, error) {
	if project.ID != g.scope.ProjectID || project.Provider.AWS == nil || project.Provider.AWS.AccountID != g.account || project.Provider.AWS.Region != g.scope.Region || validateLiveComponentID(common.ComponentKindService, serviceID) != nil {
		return "", fmt.Errorf("invalid gated tokenizer project identity")
	}
	arn := project.Provider.AWS.Secrets.HuggingFace.CredentialsSecretARN
	prefix := "arn:aws:secretsmanager:" + g.scope.Region + ":" + g.account + ":secret:" + defaults.ProjectCredentialSecretName(g.scope.ProjectID, defaults.ProjectSecretHuggingFaceSuffix) + "-"
	if !strings.HasPrefix(arn, prefix) || !regexp.MustCompile(`^[A-Za-z0-9]{6}$`).MatchString(strings.TrimPrefix(arn, prefix)) {
		return "", fmt.Errorf("invalid project Hugging Face secret identity")
	}
	policy, _ := json.Marshal(map[string]any{"Version": "2012-10-17", "Statement": []any{map[string]any{"Effect": "Allow", "Action": "secretsmanager:GetSecretValue", "Resource": arn}}})
	g.hfRole = defaults.ServiceAWSResourceName(g.scope.ProjectID, serviceID)
	if _, err := g.aws(ctx, "iam", "put-role-policy", "--role-name", g.hfRole, "--policy-name", "lvx-qualification-gated-tokenizer", "--policy-document", string(policy)); err != nil {
		return "", fmt.Errorf("grant gated tokenizer secret access")
	}
	return arn, nil
}

func (g *workloadGenerator) revokeGatedTokenizer(ctx context.Context) error {
	if g.hfRole == "" {
		return nil
	}
	if _, err := g.aws(ctx, "iam", "delete-role-policy", "--role-name", g.hfRole, "--policy-name", "lvx-qualification-gated-tokenizer"); err != nil {
		return fmt.Errorf("remove gated tokenizer secret access")
	}
	g.hfRole = ""
	return nil
}

// cleanupAndRevoke never removes secret access while a generator may still run.
func (g *workloadGenerator) cleanupAndRevoke(ctx context.Context) error {
	if err := g.cleanup(ctx); err != nil {
		return err
	}
	return g.revokeGatedTokenizer(ctx)
}

func TestGatedTokenizerPolicyIsScopedAndRevoked(t *testing.T) {
	scope := liveInventoryScope{ProjectID: "prj-test1234", Region: "us-east-1", Profile: "qualification-test"}
	runner := &fakeLiveProcessRunner{}
	g := &workloadGenerator{runner: runner, scope: scope, account: "123456789012"}
	arn := "arn:aws:secretsmanager:us-east-1:123456789012:secret:lvx-deploy/prj-test1234/hugging-face-Ab1234"
	project := state.Project{ID: scope.ProjectID, Provider: state.ProjectProvider{AWS: &state.ProviderAWS{AccountID: g.account, Region: scope.Region, Secrets: state.ProviderSecrets{HuggingFace: state.HuggingFaceSecret{CredentialsSecretARN: arn}}}}}
	if got, err := g.allowGatedTokenizer(context.Background(), project, "srv-test1234"); err != nil || got != arn {
		t.Fatalf("grant failed: %v", err)
	}
	args := strings.Join(runner.args, " ")
	if !strings.Contains(args, "put-role-policy") || !strings.Contains(args, arn) || !strings.Contains(args, "secretsmanager:GetSecretValue") || strings.Contains(args, "secret:*") {
		t.Fatalf("policy was not narrowly scoped: %s", args)
	}
	if err := g.revokeGatedTokenizer(context.Background()); err != nil || !strings.Contains(strings.Join(runner.args, " "), "delete-role-policy") || g.hfRole != "" {
		t.Fatalf("policy revocation failed: %v", err)
	}
	project.Provider.AWS.Secrets.HuggingFace.CredentialsSecretARN = strings.Replace(arn, "prj-test1234", "prj-other123", 1)
	if _, err := g.allowGatedTokenizer(context.Background(), project, "srv-test1234"); err == nil {
		t.Fatal("accepted another project's secret")
	}
}

func newWorkloadGenerator(r liveProcessRunner, scope liveInventoryScope, account string) (*workloadGenerator, error) {
	if r == nil || scope.Profile == "" || !liveAWSAccountIDPattern.MatchString(account) || validateLiveComponentID(common.ComponentKindProject, scope.ProjectID) != nil {
		return nil, fmt.Errorf("generator requires an exact account and project")
	}
	if _, err := liveAWSInventoryBaseArgs(scope); err != nil {
		return nil, err
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, fmt.Errorf("generate instance ownership token")
	}
	return &workloadGenerator{runner: r, scope: scope, account: account, token: hex.EncodeToString(id[:])}, nil
}

func (g *workloadGenerator) aws(ctx context.Context, args ...string) ([]byte, error) {
	base, err := liveAWSInventoryBaseArgs(g.scope)
	if err != nil {
		return nil, err
	}
	args = append(args, "--output", "json")
	args = append(args, base...)
	return g.runner.Run(ctx, "aws", args...)
}

func (g *workloadGenerator) verifyAccount(ctx context.Context) error {
	out, err := g.aws(ctx, "sts", "get-caller-identity")
	var result struct{ Account string }
	if err != nil || json.Unmarshal(out, &result) != nil || result.Account != g.account {
		return fmt.Errorf("generator AWS account verification failed")
	}
	return nil
}

// checkStandardCapacity accounts for all running and pending Standard-family
// EC2 instances before adding the generator's two vCPUs.
func (g *workloadGenerator) checkStandardCapacity(ctx context.Context) error {
	out, err := g.aws(ctx, "service-quotas", "get-service-quota", "--service-code", "ec2", "--quota-code", ec2quota.FamilyStandard.QuotaCode())
	var quota struct{ Quota struct{ Value float64 } }
	if err != nil || json.Unmarshal(out, &quota) != nil || quota.Quota.Value < 2 {
		return fmt.Errorf("standard vCPU quota is unavailable")
	}
	out, err = g.aws(ctx, "ec2", "describe-instances", "--filters", "Name=instance-state-name,Values=pending,running")
	var inventory struct {
		Reservations []struct {
			Instances []struct{ InstanceType string }
		}
	}
	if err != nil || json.Unmarshal(out, &inventory) != nil || inventory.Reservations == nil {
		return fmt.Errorf("standard vCPU inventory is incomplete")
	}
	counts := map[string]int{"c6i.large": 0}
	for _, r := range inventory.Reservations {
		for _, i := range r.Instances {
			if i.InstanceType == "" {
				return fmt.Errorf("instance type missing from quota inventory")
			}
			family, ok := ec2quota.FamilyFromInstanceType(i.InstanceType)
			if ok && family == ec2quota.FamilyStandard {
				counts[i.InstanceType]++
			}
		}
	}
	types := make([]string, 0, len(counts))
	for name := range counts {
		types = append(types, name)
	}
	sort.Strings(types)
	args := append([]string{"ec2", "describe-instance-types", "--instance-types"}, types...)
	out, err = g.aws(ctx, args...)
	var metadata struct {
		InstanceTypes []struct {
			InstanceType string
			VCpuInfo     struct{ DefaultVCpus int }
		}
	}
	if err != nil || json.Unmarshal(out, &metadata) != nil {
		return fmt.Errorf("standard instance metadata unavailable")
	}
	vcpus := map[string]int{}
	for _, item := range metadata.InstanceTypes {
		vcpus[item.InstanceType] = item.VCpuInfo.DefaultVCpus
	}
	used := 0
	for name, count := range counts {
		if vcpus[name] <= 0 {
			return fmt.Errorf("standard vCPU metadata incomplete")
		}
		used += count * vcpus[name]
	}
	if float64(used+vcpus["c6i.large"]) > quota.Quota.Value {
		return fmt.Errorf("standard vCPU quota does not cover the generator")
	}
	return nil
}

func (g *workloadGenerator) instances(ctx context.Context) ([]string, error) {
	out, err := g.aws(ctx, "ec2", "describe-instances", "--filters", "Name=tag:lvx-deploy:project_id,Values="+g.scope.ProjectID, "Name=tag:lvx-qualification:run,Values="+g.token, "Name=instance-state-name,Values=pending,running,stopping,stopped,shutting-down")
	if err != nil {
		return nil, fmt.Errorf("discover qualification generator")
	}
	var result struct {
		Reservations []struct {
			Instances []struct {
				InstanceID string
				State      struct{ Name string }
			}
		}
	}
	if json.Unmarshal(out, &result) != nil || result.Reservations == nil {
		return nil, fmt.Errorf("decode generator inventory")
	}
	ids := []string{}
	for _, reservation := range result.Reservations {
		for _, instance := range reservation.Instances {
			if !liveInstancePattern.MatchString(instance.InstanceID) {
				return nil, fmt.Errorf("invalid generator instance identity")
			}
			ids = append(ids, instance.InstanceID)
		}
	}
	if len(ids) > 1 {
		return nil, fmt.Errorf("multiple instances have the generator run tag")
	}
	return ids, nil
}

// cleanup performs scoped discovery even if RunInstances returned no response.
// A successful return proves no generator instance is active or terminating.
func (g *workloadGenerator) cleanup(ctx context.Context) error {
	if err := g.verifyAccount(ctx); err != nil {
		return err
	}
	for {
		if g.instanceID != "" {
			out, err := g.aws(ctx, "ec2", "describe-instances", "--instance-ids", g.instanceID)
			var result struct {
				Reservations []struct {
					Instances []struct {
						InstanceID string
						State      struct{ Name string }
					}
				}
			}
			if err != nil || json.Unmarshal(out, &result) != nil || len(result.Reservations) != 1 || len(result.Reservations[0].Instances) != 1 || result.Reservations[0].Instances[0].InstanceID != g.instanceID {
				return fmt.Errorf("could not confirm the generator instance state")
			}
			if result.Reservations[0].Instances[0].State.Name == "terminated" {
				g.instanceID = ""
			} else {
				if _, err = g.aws(ctx, "ec2", "terminate-instances", "--instance-ids", g.instanceID); err != nil {
					return fmt.Errorf("terminate qualification generator")
				}
				select {
				case <-ctx.Done():
					return fmt.Errorf("generator termination not confirmed: %w", ctx.Err())
				case <-time.After(10 * time.Second):
				}
				continue
			}
		}
		ids, err := g.instances(ctx)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			if g.launchUncertain {
				return fmt.Errorf("generator launch response was lost; scoped absence requires independent verification")
			}
			return nil
		}
		if _, err = g.aws(ctx, "ec2", "terminate-instances", "--instance-ids", ids[0]); err != nil {
			return fmt.Errorf("terminate qualification generator")
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("generator termination not confirmed: %w", ctx.Err())
		case <-time.After(10 * time.Second):
		}
	}
}

var workloadAWSResourceID = regexp.MustCompile(`^(subnet|sg)-[0-9a-f]{8,17}$`)

func (g *workloadGenerator) launch(ctx context.Context, project state.Project, serviceID string) (string, error) {
	if err := g.verifyAccount(ctx); err != nil {
		return "", err
	}
	if err := g.checkStandardCapacity(ctx); err != nil {
		return "", err
	}
	if project.ID != g.scope.ProjectID || project.Provider.AWS == nil || project.Provider.AWS.AccountID != g.account || project.Provider.AWS.Region != g.scope.Region || project.Network.AWS == nil || project.Network.AWS.Edge.SecurityGroups == nil || validateLiveComponentID(common.ComponentKindService, serviceID) != nil {
		return "", fmt.Errorf("generator project identity or network mismatch")
	}
	subnet := ""
	for _, s := range project.Network.AWS.Foundation.Subnets {
		if s.Public && workloadAWSResourceID.MatchString(s.ID) {
			subnet = s.ID
			break
		}
	}
	sg := project.Network.AWS.Edge.SecurityGroups.BaseSGID
	if subnet == "" || !workloadAWSResourceID.MatchString(sg) {
		return "", fmt.Errorf("generator requires a project public subnet and security group")
	}
	raw, err := g.aws(ctx, "ssm", "get-parameter", "--name", "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64")
	var parameter struct{ Parameter struct{ Value string } }
	if err != nil || json.Unmarshal(raw, &parameter) != nil || !regexp.MustCompile(`^ami-[0-9a-f]{8,17}$`).MatchString(parameter.Parameter.Value) {
		return "", fmt.Errorf("resolve regional generator AMI")
	}
	tags, _ := json.Marshal([]map[string]any{{"ResourceType": "instance", "Tags": []map[string]string{{"Key": "lvx-deploy:managed", "Value": "true"}, {"Key": "lvx-deploy:project_id", "Value": g.scope.ProjectID}, {"Key": "lvx-deploy:component", "Value": "project"}, {"Key": "lvx-deploy:resource", "Value": "qualification-generator"}, {"Key": "lvx-qualification:run", "Value": g.token}}}})
	network, _ := json.Marshal([]map[string]any{{"DeviceIndex": 0, "SubnetId": subnet, "Groups": []string{sg}, "AssociatePublicIpAddress": true, "DeleteOnTermination": true}})
	g.launchUncertain = true
	raw, err = g.aws(ctx, "ec2", "run-instances", "--image-id", parameter.Parameter.Value, "--instance-type", "c6i.large", "--count", "1", "--client-token", g.token, "--network-interfaces", string(network), "--iam-instance-profile", "Name="+defaults.ServiceAWSResourceName(g.scope.ProjectID, serviceID), "--metadata-options", "HttpTokens=required,HttpEndpoint=enabled", "--tag-specifications", string(tags))
	var launched struct{ Instances []struct{ InstanceID string } }
	if err != nil || json.Unmarshal(raw, &launched) != nil || len(launched.Instances) != 1 || !liveInstancePattern.MatchString(launched.Instances[0].InstanceID) {
		return "", fmt.Errorf("generator launch not confirmed; scoped cleanup is required")
	}
	g.launchUncertain = false
	g.instanceID = launched.Instances[0].InstanceID
	return launched.Instances[0].InstanceID, nil
}

func workloadShellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'" }

type generatorPercentiles struct{ P50, P95 *float64 }
type generatorTokenRange struct{ Min, Max int }
type generatorCell struct {
	TargetInputTokens           int                  `json:"target_input_tokens"`
	MaxOutputTokens             int                  `json:"max_output_tokens"`
	Concurrency                 int                  `json:"concurrency"`
	Requests                    int                  `json:"requests"`
	Successes                   int                  `json:"successes"`
	Failures                    map[string]int       `json:"failures"`
	EarlyEOS                    int                  `json:"early_eos"`
	PromptTokens                *generatorTokenRange `json:"prompt_tokens"`
	CompletionTokens            *generatorTokenRange `json:"completion_tokens"`
	TTFT                        generatorPercentiles `json:"ttft_ms"`
	Latency                     generatorPercentiles `json:"latency_ms"`
	InterChunk                  generatorPercentiles `json:"inter_chunk_ms"`
	OutputTokensPerSecond       float64              `json:"output_tokens_per_second"`
	SuccessfulRequestsPerSecond float64              `json:"successful_requests_per_second"`
	MeasurementSeconds          float64              `json:"measurement_seconds"`
}

func validateGeneratorOutput(data []byte, region, tokenizerRepo, revision string, versions ...string) error {
	return validateGeneratorSelection(data, region, tokenizerRepo, revision, -1, versions...)
}

func validateGeneratorSelection(data []byte, region, tokenizerRepo, revision string, index int, versions ...string) error {
	want := benchmarkCases
	if index < -1 || index >= len(want) {
		return fmt.Errorf("invalid measurement index")
	}
	if index >= 0 {
		want = want[index : index+1]
	}
	expectedVersion := "5.22.0"
	expectedBackend := "transformers"
	if len(versions) > 0 {
		expectedVersion = versions[0]
	}
	if len(versions) > 1 {
		expectedBackend = versions[1]
	}
	if len(data) == 0 || len(data) > 24000 {
		return fmt.Errorf("measurement output size invalid")
	}
	var result struct {
		Generator struct {
			Region       string `json:"region"`
			InstanceType string `json:"instance_type"`
		} `json:"generator"`
		TokenizerRepo       string          `json:"tokenizer_repo"`
		TokenizerRevision   string          `json:"tokenizer_revision"`
		TokenizerBackend    string          `json:"tokenizer_backend"`
		TransformersVersion string          `json:"transformers_version"`
		Warmup              int             `json:"warmup_per_cell"`
		Samples             int             `json:"samples_per_cell"`
		Cells               []generatorCell `json:"cells"`
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&result); err != nil || result.Generator.Region != region || result.Generator.InstanceType != "c6i.large" || result.TokenizerRepo != tokenizerRepo || result.TokenizerRevision != revision || result.TokenizerBackend != expectedBackend || result.TransformersVersion != expectedVersion || result.Warmup != 5 || result.Samples != 30 || len(result.Cells) != len(want) {
		return fmt.Errorf("measurement output identity or schema invalid")
	}
	var trailing any
	if err := d.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("measurement output contains trailing data")
	}
	allowed := map[string]bool{"http_error": true, "request_error": true, "response_too_large": true, "invalid_stream": true, "incomplete_stream": true, "missing_usage": true, "tokenizer_mismatch": true, "invalid_usage": true, "missing_finish_reason": true, "cancelled_cell_timeout": true, "warmup_or_tokenizer_failure": true, "prompt_construction_failure": true, "warmup_timeout": true, "warmup_http_error": true, "warmup_request_error": true, "warmup_response_too_large": true, "warmup_invalid_stream": true, "warmup_incomplete_stream": true, "warmup_missing_usage": true, "warmup_tokenizer_mismatch": true, "warmup_invalid_usage": true, "warmup_missing_finish_reason": true}
	for i, cell := range result.Cells {
		if cell.TargetInputTokens != want[i][0] || cell.Concurrency != want[i][1] || cell.MaxOutputTokens != 256 || cell.Requests < 0 || cell.Requests > 30 || cell.Successes < 0 || cell.Successes > cell.Requests || cell.EarlyEOS < 0 || cell.EarlyEOS > cell.Successes {
			return fmt.Errorf("measurement cell counts invalid")
		}
		failed := 0
		warmupReason := false
		for reason, count := range cell.Failures {
			if !allowed[reason] || count < 1 || count > 30 {
				return fmt.Errorf("measurement failure category invalid")
			}
			failed += count
			warmupReason = strings.HasPrefix(reason, "warmup_") || reason == "prompt_construction_failure"
		}
		warmupFailure := cell.Requests == 0 && cell.Successes == 0 && len(cell.Failures) == 1 && failed == 1 && warmupReason
		if !warmupFailure && (cell.Requests != 30 || cell.Successes+failed != cell.Requests || cell.MeasurementSeconds <= 0 || (cell.Successes > 0 && (cell.PromptTokens == nil || cell.CompletionTokens == nil || cell.TTFT.P50 == nil || cell.TTFT.P95 == nil || cell.Latency.P50 == nil || cell.Latency.P95 == nil))) {
			return fmt.Errorf("measurement cell results incomplete")
		}
	}
	return nil
}

// Only validated, fixed package names and version pins are sent to pip.
func workloadGeneratorInstallCommand(backend string, campaign workloadCampaign) string {
	packages := "'transformers==" + campaign.Transformers + "' 'aiohttp==" + campaign.Aiohttp + "' 'jinja2==" + campaign.Jinja2 + "'"
	if backend == "mistral-common" {
		packages += " 'mistral-common==" + campaign.MistralCommon + "'"
	}
	return "/tmp/lvx-qualification/venv/bin/pip install " + packages + " >>/tmp/lvx-qualification/install.log 2>&1"
}

// The only secret is retrieved inside the instance from the service's existing
// scoped role. It is never placed in an SSM command, CLI argument, or evidence.
// Run identifies the generator's random EC2 ownership tag. Command is the
// receipt of the one SSM invocation we may poll. Neither grants AWS access.
type benchmarkProgress struct {
	Run, Instance, Command string
	Submitting             bool
	Cells                  []json.RawMessage
}

func (b benchmarkProgress) Complete() bool { return len(b.Cells) == len(benchmarkCases) }
func (b benchmarkProgress) validate() error {
	if len(b.Cells) > len(benchmarkCases) || (b.Run == "" && (!b.Complete() || b.Instance != "")) || (b.Run != "" && !generatorRunID.MatchString(b.Run)) || (b.Instance != "" && !liveInstancePattern.MatchString(b.Instance)) || ((b.Command != "" || b.Submitting) && (b.Instance == "" || b.Complete())) || (b.Command != "" && (b.Submitting || !liveSSMCommand.MatchString(b.Command))) {
		return fmt.Errorf("invalid benchmark receipt")
	}
	return nil
}

var liveSSMCommand = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")
var benchmarkCases = [][2]int{{512, 1}, {512, 4}, {512, 8}, {4096, 1}, {4096, 4}}

func (b benchmarkProgress) checkCells(region string, spec workloadMatrixSpec) error {
	if err := b.validate(); err != nil {
		return err
	}
	for i, data := range b.Cells {
		if err := validateGeneratorSelection(data, region, spec.Row.Model, spec.Revision, i, spec.Campaign.Transformers, spec.Row.TokenizerBackend); err != nil {
			return err
		}
		var v struct{ Cells []generatorCell }
		if json.Unmarshal(data, &v) != nil || len(v.Cells) != 1 || v.Cells[0].Successes != 30 || len(v.Cells[0].Failures) != 0 {
			return fmt.Errorf("cannot resume an unsuccessful benchmark cell")
		}
	}
	return nil
}

func (b benchmarkProgress) combine(region string, spec workloadMatrixSpec) ([]byte, error) {
	if !b.Complete() {
		return nil, fmt.Errorf("incomplete benchmark")
	}
	if err := b.checkCells(region, spec); err != nil {
		return nil, err
	}
	var doc map[string]json.RawMessage
	var cells []json.RawMessage
	for _, data := range b.Cells {
		var part struct{ Cells []json.RawMessage }
		if json.Unmarshal(data, &part) != nil || json.Unmarshal(data, &doc) != nil {
			return nil, fmt.Errorf("invalid measurement")
		}
		cells = append(cells, part.Cells[0])
	}
	doc["cells"], _ = json.Marshal(cells)
	data, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return data, validateGeneratorOutput(data, region, spec.Row.Model, spec.Revision, spec.Campaign.Transformers, spec.Row.TokenizerBackend)
}

func (c *sharedWorkloadProject) saveBenchmark(b benchmarkProgress) error {
	if c.active == nil {
		return fmt.Errorf("measurement requires a verified service")
	}
	a := *c.active
	a.Benchmark = &b
	return c.saveActive(saveService, &a)
}

func (g *workloadGenerator) measure(ctx context.Context, instance, scriptPath, endpoint, model, secretARN, hfSecretARN string, spec workloadMatrixSpec, shared *sharedWorkloadProject) ([]byte, error) {
	if shared == nil {
		return g.measureCell(ctx, instance, scriptPath, endpoint, model, secretARN, hfSecretARN, spec, nil, nil)
	}
	b := *shared.active.Benchmark
	if err := b.checkCells(g.scope.Region, spec); err != nil {
		return nil, err
	}
	for !b.Complete() {
		data, err := g.measureCell(ctx, instance, scriptPath, endpoint, model, secretARN, hfSecretARN, spec, &b, shared)
		if err != nil {
			return data, err
		}
		b.Cells = append(b.Cells, json.RawMessage(data))
		b.Command = ""
		if err := b.checkCells(g.scope.Region, spec); err != nil {
			return nil, err
		}
		if err := shared.saveBenchmark(b); err != nil {
			return nil, err
		}
		if err := recoveryEvent(shared.dir, fmt.Sprintf("benchmark cell %d", len(b.Cells)), "PASS"); err != nil {
			return nil, err
		}
	}
	return b.combine(g.scope.Region, spec)
}

func (g *workloadGenerator) measureCell(ctx context.Context, instance, scriptPath, endpoint, model, secretARN, hfSecretARN string, spec workloadMatrixSpec, b *benchmarkProgress, shared *sharedWorkloadProject) ([]byte, error) {
	tokenizerRepo, revision, disableThinking, backend, campaign := spec.Row.Model, spec.Revision, spec.Row.DisableThinking, spec.Row.TokenizerBackend, spec.Campaign
	index := -1
	if b != nil {
		index = len(b.Cells)
		if b.Submitting {
			return nil, fmt.Errorf("uncertain SSM submission")
		}
		if b.Command != "" {
			return g.pollCell(ctx, instance, b.Command, spec, index, shared.holdActive)
		}
	}
	if !liveInstancePattern.MatchString(instance) || !workloadRevisionPattern.MatchString(revision) || !strings.HasPrefix(secretARN, "arn:aws:secretsmanager:"+g.scope.Region+":"+g.account+":secret:"+defaults.ProjectKeySecretName(g.scope.ProjectID, "")) {
		return nil, fmt.Errorf("invalid generator measurement identity")
	}
	script, err := os.ReadFile(scriptPath)
	if err != nil || len(script) > 25000 {
		return nil, fmt.Errorf("read bounded measurement program")
	}
	encoded := base64.StdEncoding.EncodeToString(script)
	commands := []string{"set -eu", "umask 077", "mkdir -p /tmp/lvx-qualification", ": > /tmp/lvx-qualification/source.b64"}
	for len(encoded) > 0 {
		n := 2000
		if len(encoded) < n {
			n = len(encoded)
		}
		commands = append(commands, "printf %s "+workloadShellQuote(encoded[:n])+" >> /tmp/lvx-qualification/source.b64")
		encoded = encoded[n:]
	}
	command := "/tmp/lvx-qualification/venv/bin/python /tmp/lvx-qualification/measure.py --endpoint " + workloadShellQuote(strings.TrimRight(endpoint, "/")+"/v1/chat/completions") + " --model " + workloadShellQuote(model) + " --tokenizer-repo " + workloadShellQuote(tokenizerRepo) + " --tokenizer-revision " + workloadShellQuote(revision) + " --region " + workloadShellQuote(g.scope.Region) + " --tokenizer-backend " + workloadShellQuote(backend)
	if !disableThinking {
		command += " --standard-chat"
	}
	commands = append(commands, "base64 -d /tmp/lvx-qualification/source.b64 > /tmp/lvx-qualification/measure.py", "dnf install -y python3.11 python3.11-pip >/tmp/lvx-qualification/install.log 2>&1", "python3.11 -m venv /tmp/lvx-qualification/venv", workloadGeneratorInstallCommand(backend, campaign))
	if index > 0 {
		commands = commands[:2]
	}
	commands = append(commands, "export OPENAI_API_KEY=\"$(aws secretsmanager get-secret-value --region "+workloadShellQuote(g.scope.Region)+" --secret-id "+workloadShellQuote(secretARN)+" --query SecretString --output text)\"")
	if index >= 0 {
		command += fmt.Sprintf(" --cell %d", index)
	}
	if hfSecretARN != "" {
		commands = append(commands, "export HF_TOKEN=\"$(aws secretsmanager get-secret-value --region "+workloadShellQuote(g.scope.Region)+" --secret-id "+workloadShellQuote(hfSecretARN)+" --query SecretString --output text)\"")
	}
	commands = append(commands, command)
	params, _ := json.Marshal(map[string]any{"commands": commands, "executionTimeout": []string{"7200"}})
	for {
		out, err := g.aws(ctx, "ssm", "describe-instance-information", "--filters", "Key=InstanceIds,Values="+instance)
		if shared != nil && shared.holdActive && expiredAWSRead(err) {
			return nil, errActiveExpired
		}
		var info struct {
			InstanceInformationList []struct{ InstanceID, PingStatus string }
		}
		if err == nil && json.Unmarshal(out, &info) == nil && len(info.InstanceInformationList) == 1 && info.InstanceInformationList[0].InstanceID == instance && info.InstanceInformationList[0].PingStatus == "Online" {
			break
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("generator did not become available via SSM")
		case <-time.After(10 * time.Second):
		}
	}
	if b != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		b.Submitting = true
		if err := shared.saveBenchmark(*b); err != nil {
			return nil, err
		}
	}
	out, err := g.aws(ctx, "ssm", "send-command", "--instance-ids", instance, "--document-name", "AWS-RunShellScript", "--parameters", string(params), "--timeout-seconds", "600")
	var sent struct{ Command struct{ CommandID string } }
	if err != nil || json.Unmarshal(out, &sent) != nil || !liveSSMCommand.MatchString(sent.Command.CommandID) {
		return nil, fmt.Errorf("generator command submission not confirmed")
	}
	commandID := sent.Command.CommandID
	if b != nil {
		b.Command, b.Submitting = commandID, false
		if err := shared.saveBenchmark(*b); err != nil {
			return nil, err
		}
	}
	return g.pollCell(ctx, instance, commandID, spec, index, shared != nil && shared.holdActive)
}

func (g *workloadGenerator) pollCell(ctx context.Context, instance, commandID string, spec workloadMatrixSpec, index int, hold bool) ([]byte, error) {
	for {
		out, err := g.aws(ctx, "ssm", "get-command-invocation", "--instance-id", instance, "--command-id", commandID)
		if hold && expiredAWSRead(err) {
			return nil, errActiveExpired
		}
		var result struct{ Status, StandardOutputContent, CommandId, InstanceId string }
		if err == nil && json.Unmarshal(out, &result) == nil {
			if index >= 0 && (result.InstanceId != instance || result.CommandId != commandID) {
				return nil, fmt.Errorf("benchmark invocation identity changed")
			}
			switch result.Status {
			case "Success", "Failed", "TimedOut", "Cancelled":
				data := []byte(result.StandardOutputContent)
				if err := validateGeneratorSelection(data, g.scope.Region, spec.Row.Model, spec.Revision, index, spec.Campaign.Transformers, spec.Row.TokenizerBackend); err != nil {
					return nil, err
				}
				if result.Status != "Success" {
					return data, fmt.Errorf("measurement command %s", result.Status)
				}
				return data, nil
			}
		}
		select {
		case <-ctx.Done():
			return nil, errors.New("measurement command did not finish before deadline")
		case <-time.After(10 * time.Second):
		}
	}
}

func TestWorkloadGeneratorInstallsMistralTokenizerOnlyForMinistral(t *testing.T) {
	campaign, _, _, err := loadWorkloadCampaign("")
	if err != nil {
		t.Fatal(err)
	}
	mistral := workloadGeneratorInstallCommand("mistral-common", campaign)
	if !strings.Contains(mistral, "'mistral-common==1.13.1'") {
		t.Fatal("Ministral generator must install the pinned Mistral tokenizer")
	}
	if strings.Contains(workloadGeneratorInstallCommand("transformers", campaign), "mistral-common") {
		t.Fatal("unrelated generator must not install the Mistral tokenizer")
	}
}

func TestWorkloadGeneratorRejectsWrongAccountBeforeMutation(t *testing.T) {
	var calls []string
	runner := livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		return []byte(`{"Account":"111111111111"}`), nil
	})
	scope := liveInventoryScope{ProjectID: "prj-test1234", Region: "us-west-2", Profile: "qualification-test"}
	g, err := newWorkloadGenerator(runner, scope, "123456789012")
	if err != nil {
		t.Fatal(err)
	}
	if err = g.cleanup(context.Background()); err == nil {
		t.Fatal("unexpected cleanup in wrong account")
	}
	if len(calls) != 1 || !strings.Contains(calls[0], "get-caller-identity") {
		t.Fatalf("unexpected AWS calls: %v", calls)
	}
}

func TestWorkloadGeneratorDiscoveryUsesUniqueProjectAndRunTags(t *testing.T) {
	var call string
	runner := livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		call = strings.Join(args, " ")
		return []byte(`{"Reservations":[{"Instances":[{"InstanceId":"i-1234567890abcdef0"}]}]}`), nil
	})
	scope := liveInventoryScope{ProjectID: "prj-test1234", Region: "us-west-2", Profile: "qualification-test"}
	g, err := newWorkloadGenerator(runner, scope, "123456789012")
	if err != nil {
		t.Fatal(err)
	}
	ids, err := g.instances(context.Background())
	if err != nil || len(ids) != 1 {
		t.Fatalf("discovery: %v %v", ids, err)
	}
	for _, required := range []string{"Name=tag:lvx-deploy:project_id,Values=" + scope.ProjectID, "Name=tag:lvx-qualification:run,Values=" + g.token, "Name=instance-state-name,Values=pending,running,stopping,stopped,shutting-down"} {
		if !strings.Contains(call, required) {
			t.Errorf("missing discovery scope %s", required)
		}
	}
}

func TestWorkloadGeneratorDoesNotClaimUncertainLaunchClean(t *testing.T) {
	runner := livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		switch args[1] {
		case "get-caller-identity":
			return []byte(`{"Account":"123456789012"}`), nil
		case "describe-instances":
			return []byte(`{"Reservations":[]}`), nil
		default:
			return nil, fmt.Errorf("unexpected AWS operation")
		}
	})
	g, err := newWorkloadGenerator(runner, liveInventoryScope{ProjectID: "prj-test1234", Region: "us-west-2", Profile: "qualification-test"}, "123456789012")
	if err != nil {
		t.Fatal(err)
	}
	g.launchUncertain = true
	if err = g.cleanup(context.Background()); err == nil {
		t.Fatal("uncertain launch cannot prove cleanup")
	}
}

func TestWorkloadGeneratorOutputRejectsUnexpectedPrivateFields(t *testing.T) {
	revision := strings.Repeat("a", 40)
	cells := []map[string]any{}
	for _, pair := range [][2]int{{512, 1}, {512, 4}, {512, 8}, {4096, 1}, {4096, 4}} {
		cells = append(cells, map[string]any{"target_input_tokens": pair[0], "max_output_tokens": 256, "concurrency": pair[1], "requests": 30, "successes": 30, "failures": map[string]int{}, "early_eos": 0, "measurement_seconds": 1, "prompt_tokens": map[string]int{"min": pair[0], "max": pair[0]}, "completion_tokens": map[string]int{"min": 1, "max": 2}, "ttft_ms": map[string]int{"p50": 1, "p95": 2}, "latency_ms": map[string]int{"p50": 2, "p95": 3}})
	}
	output := map[string]any{"generator": map[string]string{"region": "us-west-2", "instance_type": "c6i.large"}, "tokenizer_repo": "Qwen/Qwen3.5-4B", "tokenizer_revision": revision, "tokenizer_backend": "transformers", "transformers_version": "5.22.0", "warmup_per_cell": 5, "samples_per_cell": 30, "cells": cells}
	data, _ := json.Marshal(output)
	if err := validateGeneratorOutput(data, "us-west-2", "Qwen/Qwen3.5-4B", revision); err != nil {
		t.Fatal(err)
	}
	if err := validateGeneratorOutput(data, "us-west-2", "Qwen/Qwen3.5-9B", revision); err == nil {
		t.Fatal("measurement tokenizer must match the selected workload")
	}
	output["tokenizer_repo"] = "Qwen/Qwen3.5-9B"
	data, _ = json.Marshal(output)
	if err := validateGeneratorOutput(data, "us-west-2", "Qwen/Qwen3.5-9B", revision); err != nil {
		t.Fatal(err)
	}
	output["tokenizer_repo"] = "Qwen/Qwen3.5-4B"
	cells[0]["requests"], cells[0]["successes"] = 0, 0
	cells[0]["failures"] = map[string]int{"warmup_tokenizer_mismatch": 1}
	data, _ = json.Marshal(output)
	if err := validateGeneratorOutput(data, "us-west-2", "Qwen/Qwen3.5-4B", revision); err != nil {
		t.Fatalf("sanitized warmup failure should be retained: %v", err)
	}
	cells[0]["failures"] = map[string]int{"http_error": 1}
	data, _ = json.Marshal(output)
	if err := validateGeneratorOutput(data, "us-west-2", "Qwen/Qwen3.5-4B", revision); err == nil {
		t.Fatal("measured-request failure cannot represent a zero-request warmup")
	}
	cells[0]["requests"], cells[0]["successes"] = 30, 30
	cells[0]["failures"] = map[string]int{}
	cells[0]["prompt"] = "private"
	data, _ = json.Marshal(output)
	if err := validateGeneratorOutput(data, "us-west-2", "Qwen/Qwen3.5-4B", revision); err == nil {
		t.Fatal("unexpected fields must never be persisted")
	}
	delete(cells[0], "prompt")
	cells[0]["failures"] = map[string]int{"private-data": 1}
	data, _ = json.Marshal(output)
	if err := validateGeneratorOutput(data, "us-west-2", "Qwen/Qwen3.5-4B", revision); err == nil {
		t.Fatal("unexpected failure labels must not be persisted")
	}
}

func TestGeneratorStandardQuotaCountsExistingInstances(t *testing.T) {
	for _, tc := range []struct {
		quota int
		cpu   int
		fail  bool
	}{{8, 4, false}, {4, 4, true}, {8, 0, true}} {
		t.Run(fmt.Sprintf("quota%d_cpu%d", tc.quota, tc.cpu), func(t *testing.T) {
			runner := livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
				switch args[1] {
				case "get-service-quota":
					return json.Marshal(map[string]any{"Quota": map[string]int{"Value": tc.quota}})
				case "describe-instances":
					return []byte(`{"Reservations":[{"Instances":[{"InstanceType":"c6i.xlarge"},{"InstanceType":"g6.xlarge"}]}]}`), nil
				case "describe-instance-types":
					return json.Marshal(map[string]any{"InstanceTypes": []any{map[string]any{"InstanceType": "c6i.xlarge", "VCpuInfo": map[string]int{"DefaultVCpus": tc.cpu}}, map[string]any{"InstanceType": "c6i.large", "VCpuInfo": map[string]int{"DefaultVCpus": 2}}}})
				}
				return nil, fmt.Errorf("unexpected AWS call")
			})
			g, err := newWorkloadGenerator(runner, liveInventoryScope{ProjectID: "prj-test1234", Region: "us-west-2", Profile: "qualification-test"}, "123456789012")
			if err != nil {
				t.Fatal(err)
			}
			if err = g.checkStandardCapacity(context.Background()); (err != nil) != tc.fail {
				t.Fatalf("quota result: %v", err)
			}
		})
	}
}

func TestGatedTokenizerUncertainGrantRetainsCleanupIdentity(t *testing.T) {
	scope := liveInventoryScope{ProjectID: "prj-test1234", Region: "us-east-1", Profile: "qualification-test"}
	var calls []string
	runner := livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, args[1])
		if args[1] == "put-role-policy" {
			return nil, fmt.Errorf("response lost")
		}
		return []byte(`{}`), nil
	})
	g := &workloadGenerator{runner: runner, scope: scope, account: "123456789012"}
	arn := "arn:aws:secretsmanager:us-east-1:123456789012:secret:lvx-deploy/prj-test1234/hugging-face-Ab1234"
	project := state.Project{ID: scope.ProjectID, Provider: state.ProjectProvider{AWS: &state.ProviderAWS{AccountID: g.account, Region: scope.Region, Secrets: state.ProviderSecrets{HuggingFace: state.HuggingFaceSecret{CredentialsSecretARN: arn}}}}}
	if _, err := g.allowGatedTokenizer(context.Background(), project, "srv-test1234"); err == nil || g.hfRole == "" {
		t.Fatal("uncertain grant lost recovery identity")
	}
	if err := g.revokeGatedTokenizer(context.Background()); err != nil || g.hfRole != "" || strings.Join(calls, ",") != "put-role-policy,delete-role-policy" {
		t.Fatalf("revocation: %v %v", calls, err)
	}
}

func TestGatedTokenizerCleanupDoesNotRevokeBeforeTermination(t *testing.T) {
	var calls []string
	runner := livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, args[1])
		if args[1] == "get-caller-identity" {
			return []byte(`{"Account":"123456789012"}`), nil
		}
		return nil, fmt.Errorf("discovery failed")
	})
	g := &workloadGenerator{runner: runner, scope: liveInventoryScope{ProjectID: "prj-test1234", Region: "us-east-1", Profile: "qualification-test"}, account: "123456789012", hfRole: "lvx-prj-test1234-srv-test1234"}
	if err := g.cleanupAndRevoke(context.Background()); err == nil || g.hfRole == "" || strings.Contains(strings.Join(calls, ","), "delete-role-policy") {
		t.Fatalf("cleanup did not fail safely: %v %v", calls, err)
	}
}
