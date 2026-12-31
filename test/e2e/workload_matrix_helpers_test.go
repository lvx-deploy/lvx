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
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

var workloadMatrixRows = defaultWorkloadRows()

var workloadRevisionPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
var workloadDigestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

const (
	EnvE2EAWSRunWorkloadMatrix       = "LVX_E2E_AWS_RUN_WORKLOAD_MATRIX"
	EnvE2EAWSWorkloadRow             = "LVX_E2E_AWS_WORKLOAD_ROW"
	EnvE2EAWSWorkloadRevision        = "LVX_E2E_AWS_WORKLOAD_REVISION"
	EnvE2EAWSWorkloadDigest          = "LVX_E2E_AWS_WORKLOAD_RUNTIME_DIGEST"
	EnvE2EAWSWorkloadUncapped        = "LVX_E2E_AWS_WORKLOAD_UNCAPPED"
	EnvE2EAWSWorkloadCeiling         = "LVX_E2E_AWS_WORKLOAD_CEILING_USD"
	EnvE2EAWSWorkloadHourly          = "LVX_E2E_AWS_WORKLOAD_HOURLY_CENTS"
	EnvE2EAWSWorkloadFixed           = "LVX_E2E_AWS_WORKLOAD_FIXED_CENTS"
	EnvE2EAWSWorkloadReserve         = "LVX_E2E_AWS_WORKLOAD_RESERVE_CENTS"
	EnvE2EAWSWorkloadApprovedMinutes = "LVX_E2E_AWS_WORKLOAD_APPROVED_MINUTES"
	EnvE2EAWSWorkloadStarted         = "LVX_E2E_AWS_WORKLOAD_STARTED_UTC"
	EnvE2EAWSWorkloadDeadline        = "LVX_E2E_AWS_WORKLOAD_DEADLINE_UTC"
	EnvE2EAWSWorkloadCleanupMinutes  = "LVX_E2E_AWS_WORKLOAD_CLEANUP_MINUTES"
)

type workloadMatrixSpec struct {
	Row                                       workloadMatrixRow
	ApprovedRow                               *workloadMatrixRow
	Campaign                                  workloadCampaign
	ManifestPath, ManifestSHA256              string
	Revision, RuntimeDigest                   string
	MaxModelLen, MaxGVTvCPUs, MaxGPUInstances int
	SpendCeilingUSD                           int
	Uncapped                                  bool
	Deadline, CleanupTimeout                  time.Duration
}

// loadWorkloadRunConfig fails closed on missing identity, price or time bounds.
// It never reads credential values or includes environment contents in errors.
func loadWorkloadRunConfig(getenv func(string) string) (workloadMatrixSpec, workloadBudget, error) {
	campaign, manifestPath, manifestHash, err := loadWorkloadCampaign(strings.TrimSpace(getenv(EnvE2EAWSWorkloadManifest)))
	if err != nil {
		return workloadMatrixSpec{}, workloadBudget{}, err
	}
	var row workloadMatrixRow
	for _, candidate := range campaign.Rows {
		if candidate.ID == strings.TrimSpace(getenv(EnvE2EAWSWorkloadRow)) {
			row = candidate
			break
		}
	}
	if row.ID == "" {
		return workloadMatrixSpec{}, workloadBudget{}, fmt.Errorf("select a recognized workload row")
	}
	parseInt := func(name string) (int64, error) {
		value, err := strconv.ParseInt(strings.TrimSpace(getenv(name)), 10, 32)
		if err != nil || value <= 0 {
			return 0, fmt.Errorf("set %s to a positive integer", name)
		}
		return value, nil
	}
	var ceiling int64
	mode := getenv(EnvE2EAWSWorkloadUncapped)
	switch mode {
	case "":
		ceiling, err = parseInt(EnvE2EAWSWorkloadCeiling)
		if err != nil {
			return workloadMatrixSpec{}, workloadBudget{}, err
		}
	case "1":
		if getenv(EnvE2EAWSWorkloadCeiling) != "" {
			return workloadMatrixSpec{}, workloadBudget{}, fmt.Errorf("choose either a spending ceiling or uncapped approval")
		}
	default:
		return workloadMatrixSpec{}, workloadBudget{}, fmt.Errorf("uncapped spending requires explicit approval with %s=1", EnvE2EAWSWorkloadUncapped)
	}
	hourly, err := parseInt(EnvE2EAWSWorkloadHourly)
	if err != nil {
		return workloadMatrixSpec{}, workloadBudget{}, err
	}
	fixed, err := parseInt(EnvE2EAWSWorkloadFixed)
	if err != nil {
		return workloadMatrixSpec{}, workloadBudget{}, err
	}
	reserve, err := parseInt(EnvE2EAWSWorkloadReserve)
	if err != nil {
		return workloadMatrixSpec{}, workloadBudget{}, err
	}
	cleanup, err := parseInt(EnvE2EAWSWorkloadCleanupMinutes)
	if err != nil || cleanup > 720 {
		return workloadMatrixSpec{}, workloadBudget{}, fmt.Errorf("set a bounded cleanup reserve in minutes")
	}
	gvt, err := parseInt(EnvE2EAWSMaxGVTvCPUs)
	if err != nil {
		return workloadMatrixSpec{}, workloadBudget{}, err
	}
	gpu, err := parseInt(EnvE2EAWSMaxGPUInstances)
	if err != nil {
		return workloadMatrixSpec{}, workloadBudget{}, err
	}
	started, err := time.Parse(time.RFC3339, strings.TrimSpace(getenv(EnvE2EAWSWorkloadStarted)))
	if err != nil {
		return workloadMatrixSpec{}, workloadBudget{}, fmt.Errorf("set the UTC workload start timestamp")
	}
	if started.Nanosecond() != 0 {
		return workloadMatrixSpec{}, workloadBudget{}, fmt.Errorf("use a whole-second start timestamp")
	}
	budget := workloadBudget{Uncapped: mode == "1", CeilingCents: ceiling * 100, HourlyEnvelopeCents: hourly, FixedEnvelopeCents: fixed, CleanupReserveCents: reserve, Started: started.UTC()}
	rawDeadline := strings.TrimSpace(getenv(EnvE2EAWSWorkloadDeadline))
	if rawDeadline == "" && strings.TrimSpace(getenv(EnvE2EAWSWorkloadApprovedMinutes)) == "" {
		budget.Completion = true
		budget.WorkDeadline, err = budget.spendingLimit()
		if err != nil {
			return workloadMatrixSpec{}, workloadBudget{}, err
		}
	} else {
		deadline, parseErr := time.Parse(time.RFC3339, rawDeadline)
		approved, err := parseInt(EnvE2EAWSWorkloadApprovedMinutes)
		if parseErr != nil || err != nil || approved > 1440 || deadline.Sub(started) != time.Duration(approved)*time.Minute {
			return workloadMatrixSpec{}, workloadBudget{}, fmt.Errorf("set both the deadline and matching approved minutes (1 to 1440), or omit both for completion")
		}
		budget.WorkDeadline = deadline.UTC()
	}
	cleanupTime := time.Duration(cleanup) * time.Minute
	if pin := strings.TrimSpace(getenv(EnvE2EAWSWorkloadRevision)); pin != "" && pin != row.Revision {
		return workloadMatrixSpec{}, workloadBudget{}, fmt.Errorf("model revision differs from campaign")
	}
	if pin := strings.TrimSpace(getenv(EnvE2EAWSWorkloadDigest)); pin != "" && pin != campaign.RuntimeDigest {
		return workloadMatrixSpec{}, workloadBudget{}, fmt.Errorf("runtime digest differs from campaign")
	}
	approvedRow := row
	spec := workloadMatrixSpec{Row: row, ApprovedRow: &approvedRow, Campaign: campaign, ManifestPath: manifestPath, ManifestSHA256: manifestHash, Revision: row.Revision, RuntimeDigest: campaign.RuntimeDigest, MaxModelLen: row.MaxModelLen, MaxGVTvCPUs: int(gvt), MaxGPUInstances: int(gpu), SpendCeilingUSD: int(ceiling), Uncapped: budget.Uncapped, CleanupTimeout: cleanupTime}
	if !budget.WorkDeadline.IsZero() {
		spec.Deadline = budget.WorkDeadline.Sub(started) + cleanupTime
	}
	if err := spec.validate(); err != nil {
		return spec, budget, err
	}
	if err := budget.validate(); err != nil {
		return spec, budget, err
	}
	return spec, budget, nil
}

func (s workloadMatrixSpec) validate() error {
	row, ok := workloadMatrixRows[s.Row.ID]
	if s.ApprovedRow != nil {
		row, ok = *s.ApprovedRow, true
	}
	if !ok || row != s.Row {
		return fmt.Errorf("unknown or altered workload row")
	}
	if !workloadRevisionPattern.MatchString(s.Revision) || !workloadDigestPattern.MatchString(s.RuntimeDigest) {
		return fmt.Errorf("workload requires an immutable model revision and runtime digest")
	}
	if s.MaxModelLen != 8192 || s.MaxGVTvCPUs <= 0 || s.MaxGPUInstances < 1 || s.MaxGPUInstances > 2 || s.SpendCeilingUSD < 0 || (s.SpendCeilingUSD == 0) != s.Uncapped {
		return fmt.Errorf("workload limits are missing or outside the reviewed matrix")
	}
	if s.CleanupTimeout <= 0 || (!(s.Uncapped && s.Deadline == 0) && s.CleanupTimeout >= s.Deadline) {
		return fmt.Errorf("workload requires a deadline and a separate cleanup reserve")
	}
	return nil
}

func workloadRuntimeArgs(context, sequences int) common.RuntimeArgs {
	args := common.RuntimeArgs{"max-model-len": strconv.Itoa(context)}
	if sequences != 0 {
		args["max-num-seqs"] = strconv.Itoa(sequences)
	}
	return args
}

func validateWorkloadImage(s workloadMatrixSpec, image plan.Image) error {
	if err := s.validate(); err != nil {
		return err
	}
	if image.OnDeploy != common.ActionCreate || image.InstanceType != s.Row.InstanceType || image.Resolved == nil || image.Resolved.GPU == nil || image.Resolved.GPU.Count != 1 || image.Resolved.GPU.InstanceType != s.Row.InstanceType {
		return fmt.Errorf("workload image must be a new single-GPU build on the reviewed instance type")
	}
	resolved := image.Resolved
	runtimeVersion := s.Campaign.RuntimeVersion
	if runtimeVersion == "" {
		runtimeVersion = "v0.34.0"
	} // synthetic unit fixtures
	if resolved.Runtime.Type != plan.RuntimeTypeVLLM || resolved.Runtime.Tag != runtimeVersion || resolved.Runtime.Digest != s.RuntimeDigest {
		return fmt.Errorf("workload runtime does not match the pinned vLLM candidate")
	}
	hf := resolved.Model.Source.HuggingFace
	if resolved.Model.Source.Type != common.ModelSourceTypeHuggingFace || hf == nil || hf.RepoID != s.Row.Model || hf.Revision != s.Revision {
		return fmt.Errorf("workload model does not match the approved pinned repository and revision")
	}
	if hf.Config == nil {
		return fmt.Errorf("workload requires pinned model configuration metadata")
	}
	if (s.Row.ModelType != "" && hf.Config.ModelType != s.Row.ModelType) || (s.Row.TextModelType != "" && hf.Config.TextModelType != s.Row.TextModelType) || (s.Row.Architecture != "" && !slices.Contains(hf.Config.Architectures, s.Row.Architecture)) || (s.Row.CheckpointDType != "" && hf.SafetensorsParametersByDtype[s.Row.CheckpointDType] == 0) {
		return fmt.Errorf("workload checkpoint metadata differs from campaign")
	}
	if !maps.Equal(image.Inference.RuntimeArgs, workloadRuntimeArgs(s.MaxModelLen, s.Row.MaxNumSeqs)) || !maps.Equal(resolved.Inference.RuntimeArgs, image.Inference.RuntimeArgs) {
		return fmt.Errorf("workload inference overrides do not match the reviewed serving settings")
	}
	if resolved.TextOnly != inferencepolicy.TextOnlyIntegration(resolved.Model.Source, string(resolved.Runtime.Type), resolved.Runtime.Tag) || inferencepolicy.ValidateContext(resolved.Model.Source, s.MaxModelLen) != nil {
		return fmt.Errorf("workload resolved model settings are inconsistent")
	}
	if resolved.ReasoningParser != inferencepolicy.ReasoningParser(resolved.Model.Source, string(resolved.Runtime.Type), resolved.Runtime.Tag) {
		return fmt.Errorf("workload reasoning settings are inconsistent")
	}
	if resolved.TextOnly != s.Row.TextOnly || resolved.ReasoningParser != s.Row.ReasoningParser {
		return fmt.Errorf("workload does not have the expected text-serving integration")
	}
	if resolved.Architecture != "x86_64" || resolved.Accelerator != "nvidia" || resolved.Fingerprint == "" {
		return fmt.Errorf("workload image architecture or identity is missing")
	}
	return nil
}

type workloadStep struct {
	Name string
	Run  func(context.Context) error
	// AbortOnFailure marks checks whose failure makes later work unsafe.
	AbortOnFailure bool
}
type workloadResult struct {
	ID, Name, Status string
	ElapsedMS        int64
}

func workloadStepID(name string) string {
	return strings.ReplaceAll(strings.ReplaceAll(strings.ToLower(name), " ", "-"), "/", "-")
}

// executeBoundedWorkload enforces the reviewed estimate and work deadline
// before each step, leaving a separate cleanup context and reserve. It does
// not replace current price verification or real AWS billing monitoring.
// A caller that already created a project must independently register cleanup
// before calling this function, including when input validation fails.
func executeBoundedWorkload(ctx context.Context, spec workloadMatrixSpec, budget workloadBudget, provision, checks []workloadStep, cleanup workloadStep) ([]workloadResult, error) {
	if err := spec.validate(); err != nil {
		return nil, err
	}
	if err := budget.validate(); err != nil {
		return nil, err
	}
	if spec.Uncapped != budget.Uncapped || int64(spec.SpendCeilingUSD)*100 != budget.CeilingCents || budget.WorkDeadline.IsZero() != (spec.Deadline == 0) || (!budget.WorkDeadline.IsZero() && budget.WorkDeadline.Sub(budget.Started) > spec.Deadline-spec.CleanupTimeout) {
		return nil, fmt.Errorf("budget and cleanup deadlines do not match the approved workload")
	}
	if err := budget.check(time.Now()); err != nil {
		return nil, err
	}
	wrap := func(steps []workloadStep) []workloadStep {
		out := make([]workloadStep, len(steps))
		for i, step := range steps {
			out[i] = step
			if step.Run != nil {
				fn := step.Run
				out[i].Run = func(ctx context.Context) error {
					if err := budget.check(time.Now()); err != nil {
						return err
					}
					// Bound individual operations even when the campaign has no cutoff.
					stepCtx, stop := context.WithTimeout(ctx, 6*time.Hour)
					defer stop()
					return fn(stepCtx)
				}
			}
		}
		return out
	}
	workCtx, cancel := budget.workContext(ctx)
	defer cancel()
	return executeWorkloadSteps(workCtx, wrap(provision), wrap(checks), cleanup, spec.CleanupTimeout)
}

// executeWorkloadSteps keeps independent checks running after a failed check,
// but never runs later phases after a provisioning failure. Cleanup has its
// own context, so an expired workload deadline cannot cancel teardown.
func executeWorkloadSteps(ctx context.Context, provision, checks []workloadStep, cleanup workloadStep, cleanupTimeout time.Duration) (results []workloadResult, resultErr error) {
	if cleanup.Run == nil || cleanupTimeout <= 0 {
		return nil, fmt.Errorf("cleanup must be configured before work begins")
	}
	for _, step := range append(append([]workloadStep(nil), provision...), checks...) {
		if step.Name == "" || step.Run == nil {
			return nil, fmt.Errorf("every workload step needs a name and implementation")
		}
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
		defer cancel()
		start := time.Now()
		err := cleanup.Run(cleanupCtx)
		status := "PASS"
		if err != nil {
			if err == errResetSSO && resultErr == nil {
				status = "BLOCKED"
				resultErr = errResetSSO
			} else {
				status = "FAIL"
				resultErr = errors.Join(resultErr, fmt.Errorf("cleanup failed"))
			}
		}
		results = append(results, workloadResult{ID: workloadStepID(cleanup.Name), Name: cleanup.Name, Status: status, ElapsedMS: time.Since(start).Milliseconds()})
	}()
	for i, step := range provision {
		if err := ctx.Err(); err != nil {
			for _, skipped := range append(append([]workloadStep(nil), provision[i:]...), checks...) {
				results = append(results, workloadResult{ID: workloadStepID(skipped.Name), Name: skipped.Name, Status: "NOT RUN"})
			}
			return results, err
		}
		start := time.Now()
		if err := step.Run(ctx); err != nil {
			results = append(results, workloadResult{ID: workloadStepID(step.Name), Name: step.Name, Status: "FAIL", ElapsedMS: time.Since(start).Milliseconds()})
			for _, skipped := range append(append([]workloadStep(nil), provision[i+1:]...), checks...) {
				results = append(results, workloadResult{ID: workloadStepID(skipped.Name), Name: skipped.Name, Status: "NOT RUN"})
			}
			return results, fmt.Errorf("%s failed", step.Name)
		}
		results = append(results, workloadResult{ID: workloadStepID(step.Name), Name: step.Name, Status: "PASS", ElapsedMS: time.Since(start).Milliseconds()})
	}
	for index, step := range checks {
		if ctx.Err() != nil {
			results = append(results, workloadResult{ID: workloadStepID(step.Name), Name: step.Name, Status: "NOT RUN"})
			continue
		}
		start := time.Now()
		if err := step.Run(ctx); err != nil {
			results = append(results, workloadResult{ID: workloadStepID(step.Name), Name: step.Name, Status: "FAIL", ElapsedMS: time.Since(start).Milliseconds()})
			resultErr = errors.Join(resultErr, fmt.Errorf("%s failed", step.Name))
			if step.AbortOnFailure {
				for _, skipped := range checks[index+1:] {
					results = append(results, workloadResult{ID: workloadStepID(skipped.Name), Name: skipped.Name, Status: "NOT RUN"})
				}
				return results, resultErr
			}
			continue
		}
		results = append(results, workloadResult{ID: workloadStepID(step.Name), Name: step.Name, Status: "PASS", ElapsedMS: time.Since(start).Milliseconds()})
	}
	if ctx.Err() != nil {
		resultErr = errors.Join(resultErr, ctx.Err())
	}
	return results, resultErr
}
