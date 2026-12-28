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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"lvx-deploy/internal/defaults"
)

const EnvE2EAWSWorkloadEvidence = "LVX_E2E_AWS_WORKLOAD_EVIDENCE_DIR"

func validateWorkloadEvidenceDirectory(dir string) error {
	return validatePrivateEvidence(dir, true)
}

func validatePrivateEvidence(dir string, empty bool) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("workload evidence directory must be an absolute private directory")
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("workload evidence directory must be private and not a symlink")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Getuid() {
		return fmt.Errorf("workload evidence directory must be owned by the current user")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || (empty && len(entries) != 0) {
		return fmt.Errorf("workload evidence directory must start empty")
	}
	return nil
}

// captureWorkloadEvidence writes private, bounded diagnostics before teardown.
// Known keys, prompts and generated responses are redacted. These files are
// private evidence and must still be reviewed before anything is published.
func captureWorkloadEvidence(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, projectDir, evidenceDir string, index int, label string, serviceID string, since time.Time, privateValues []string, cause error) error {
	if index < 1 || index > 999 || runner == nil {
		return fmt.Errorf("invalid evidence capture request")
	}
	path := filepath.Join(evidenceDir, fmt.Sprintf("%03d", index))
	if err := os.Mkdir(path, 0700); err != nil {
		return fmt.Errorf("create private evidence checkpoint")
	}
	redact := func(value string) string {
		value = redactLiveAPIKeys(value)
		for _, secret := range privateValues {
			if secret == "" {
				continue
			}
			value = strings.ReplaceAll(value, secret, "<redacted>")
			if encoded, err := json.Marshal(secret); err == nil && len(encoded) >= 2 {
				value = strings.ReplaceAll(value, string(encoded[1:len(encoded)-1]), "<redacted>")
			}
		}
		return value
	}
	write := func(name, value string) error {
		return os.WriteFile(filepath.Join(path, name), []byte(redact(value)), 0600)
	}
	if err := write("step.txt", label+"\n"); err != nil {
		return fmt.Errorf("write private evidence checkpoint")
	}
	if cause != nil {
		if err := write("failure.txt", cause.Error()+"\n"); err != nil {
			return fmt.Errorf("write private failure evidence")
		}
	}
	for _, name := range []string{defaults.PlanFileName, defaults.StateFileName} {
		data, err := os.ReadFile(filepath.Join(projectDir, name))
		if err == nil {
			if err := write(name, string(data)); err != nil {
				return fmt.Errorf("write private plan or state evidence")
			}
		}
	}
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil {
		return fmt.Errorf("invalid evidence scope")
	}
	groups := map[string]string{"image-build.json": defaults.CloudWatchImageBuildLogGroup(scope.ProjectID), "model-staging.json": defaults.CloudWatchModelStagingLogGroup(scope.ProjectID)}
	if serviceID != "" {
		groups["service.json"] = defaults.CloudWatchServiceLogGroup(scope.ProjectID, serviceID)
		groups["usage.json"] = defaults.CloudWatchServiceUsageLogGroup(scope.ProjectID, serviceID)
	}
	prefix := strings.TrimSuffix(defaults.CloudWatchModelStagingLogGroup(scope.ProjectID), "model-staging")
	listArgs := []string{"logs", "describe-log-groups", "--log-group-name-prefix", prefix, "--query", "logGroups[].logGroupName", "--output", "json"}
	listArgs = append(listArgs, base...)
	listing, err := runner.Run(ctx, "aws", listArgs...)
	if expiredAWSRead(err) {
		return fmt.Errorf("list evidence logs: %w", errReadExpired)
	}
	var existing []string
	if err != nil || json.Unmarshal(listing, &existing) != nil || existing == nil {
		return fmt.Errorf("could not establish available private evidence log groups")
	}
	available := make(map[string]bool, len(existing))
	for _, group := range existing {
		available[group] = true
	}
	for filename, group := range groups {
		if !available[group] {
			continue
		}
		args := []string{"logs", "filter-log-events", "--log-group-name", group, "--start-time", strconv.FormatInt(since.UnixMilli(), 10), "--max-items", "5000", "--output", "json"}
		args = append(args, base...)
		data, err := runner.Run(ctx, "aws", args...)
		if expiredAWSRead(err) {
			return fmt.Errorf("capture evidence logs: %w", errReadExpired)
		}
		if err != nil {
			return fmt.Errorf("could not capture an existing private evidence log group")
		}
		if len(data) > maxLiveInventoryOutputBytes {
			return fmt.Errorf("private log evidence exceeded the size bound")
		}
		if err := write(filename, string(data)); err != nil {
			return fmt.Errorf("write private log evidence")
		}
	}
	return nil
}

// Preserve the audit before teardown changes the inventory. The private
// diagnostic may name cloud resources. Never include that output in test errors.
func checkWorkloadAudit(phase string, result *CmdResult) error {
	if result.ExitCode == 0 && result.Err == nil && strings.Contains(result.Output, "No orphaned resources found") {
		return nil
	}
	reason := "missing clean result"
	if result.ExitCode != 0 || result.Err != nil {
		reason = "command failed"
	} else if strings.Contains(result.Output, "orphaned resources found") || strings.Contains(result.Output, "orphaned resource found") {
		reason = "orphan findings"
	}
	err := fmt.Errorf("%s audit: %s (exit %d)", phase, reason, result.ExitCode)
	if !writeWorkloadCommandDiagnostic(phase+"-audit.txt", fmt.Sprintf("exit=%d\n%s", result.ExitCode, result.Output)) {
		return fmt.Errorf("%w, private diagnostic unavailable", err)
	}
	if phase == "shared" {
		return errors.Join(errRecordedAudit, err)
	}
	return err
}

func writeWorkloadCommandDiagnostic(name, output string) bool {
	switch name {
	case "image-detach-output.txt", "cleanup-deploy-output.txt", "shared-audit.txt", "pre-teardown-audit.txt", "post-teardown-audit.txt":
	default:
		return false
	}
	dir := os.Getenv(EnvE2EAWSWorkloadEvidence)
	if !filepath.IsAbs(dir) {
		return false
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Getuid() {
		return false
	}
	output = redactLiveAPIKeys(output)
	for _, name := range []string{"DOCKER_HUB_TOKEN", "HUGGING_FACE_TOKEN", EnvE2EAWSExpectedAccountID} {
		if token := os.Getenv(name); token != "" {
			output = strings.ReplaceAll(output, token, "[redacted]")
		}
	}
	if len(output) > 256*1024 {
		output = output[len(output)-256*1024:]
	}
	file, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return false
	}
	_, err = file.WriteString(output)
	return file.Close() == nil && err == nil
}
