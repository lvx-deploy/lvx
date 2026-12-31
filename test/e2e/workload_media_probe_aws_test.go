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
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"testing"
	"time"
)

//go:embed testdata/workload_media_probe_start.sh
var workloadMediaProbeStart string

//go:embed testdata/workload_media_probe_stop.sh
var workloadMediaProbeStop string

//go:embed testdata/workload_media_probe_inspect.sh
var workloadMediaProbeInspect string

// workloadSSMCommand never retries a submission because a lost response does
// not prove the command was not accepted. Its output is returned privately.
func workloadSSMCommand(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, instance string, commands []string) (string, error) {
	return probeCommand(ctx, runner, scope, instance, commands, nil)
}

func probeCommand(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, instance string, commands []string, submitted func(string) error) (string, error) {
	if runner == nil || !liveInstancePattern.MatchString(instance) || len(commands) == 0 {
		return "", fmt.Errorf("SSM probe requires an exact instance")
	}
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil {
		return "", err
	}
	params, err := json.Marshal(map[string]any{"commands": commands, "executionTimeout": []string{"120"}})
	if err != nil {
		return "", fmt.Errorf("encode probe command")
	}
	args := append([]string{"ssm", "send-command", "--instance-ids", instance, "--document-name", "AWS-RunShellScript", "--parameters", string(params), "--timeout-seconds", "120", "--output", "json"}, base...)
	data, err := runner.Run(ctx, "aws", args...)
	var sent struct{ Command struct{ CommandID string } }
	if expiredAWSRead(err) {
		return "", errReadExpired
	}
	if err != nil || json.Unmarshal(data, &sent) != nil || sent.Command.CommandID == "" {
		return "", fmt.Errorf("SSM probe submission not confirmed")
	}
	if submitted != nil {
		if err := submitted(sent.Command.CommandID); err != nil {
			return "", err
		}
	}
	return pollProbeCommand(ctx, runner, scope, instance, sent.Command.CommandID, submitted != nil)
}

func pollProbeCommand(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, instance, command string, strict bool) (string, error) {
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil {
		return "", err
	}
	for {
		args := append([]string{"ssm", "get-command-invocation", "--instance-id", instance, "--command-id", command, "--output", "json"}, base...)
		data, err := runner.Run(ctx, "aws", args...)
		if expiredAWSRead(err) {
			return "", errReadExpired
		}
		var result struct{ Status, StandardOutputContent, CommandId, InstanceId string }
		if err == nil && json.Unmarshal(data, &result) == nil {
			if strict && (result.CommandId != command || result.InstanceId != instance) {
				return "", fmt.Errorf("media command identity changed")
			}
			switch result.Status {
			case "Success":
				if len(result.StandardOutputContent) > 1024 {
					return "", fmt.Errorf("probe response too large")
				}
				return strings.TrimSpace(result.StandardOutputContent), nil
			case "Failed", "TimedOut", "Cancelled":
				return "", fmt.Errorf("SSM probe did not complete successfully")
			}
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("SSM probe timed out")
		case <-time.After(5 * time.Second):
		}
	}
}

// The listener runs on the service host. A Docker-exec GET first proves that
// the runtime container can reach the selected bridge gateway and listener.
// The cleanup command removes the listener even when the API probes fail.
func startWorkloadMediaProbe(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, instance, token string) (string, func(context.Context) (bool, error), error) {
	if len(token) != 32 || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(token) {
		return "", nil, fmt.Errorf("invalid media probe identity")
	}
	dir := "/tmp/lvx-media-probe-" + token
	start := []string{"PROBE_DIR=" + workloadShellQuote(dir) + "\nPROBE_TOKEN=" + workloadShellQuote(token) + "\n" + workloadMediaProbeStart}
	out, err := workloadSSMCommand(ctx, runner, scope, instance, start)
	stop := func(cleanup context.Context) (bool, error) {
		commands := []string{"PROBE_DIR=" + workloadShellQuote(dir) + "\nPROBE_TOKEN=" + workloadShellQuote(token) + "\n" + workloadMediaProbeStop}
		output, e := workloadSSMCommand(cleanup, runner, scope, instance, commands)
		if e != nil || (output != "CLEAN" && output != "HIT") {
			return false, fmt.Errorf("media probe cleanup or fetch review failed")
		}
		return output == "HIT", nil
	}
	parts := strings.Fields(out)
	if err != nil || len(parts) != 2 || parts[0] != "READY" || net.ParseIP(parts[1]).To4() == nil {
		return "", stop, fmt.Errorf("controlled media receiver was not verified")
	}
	return "http://" + parts[1] + ":19387", stop, nil
}

func TestMediaProbeRequiresContainerReachabilityAndRecognizesFetch(t *testing.T) {
	var submitted []string
	status := "READY 172.17.0.1"
	runner := livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if args[1] == "send-command" {
			submitted = append(submitted, strings.Join(args, " "))
			return []byte(`{"Command":{"CommandId":"fake-command"}}`), nil
		}
		if args[1] == "get-command-invocation" {
			return json.Marshal(map[string]string{"Status": "Success", "StandardOutputContent": status})
		}
		return nil, fmt.Errorf("unexpected AWS call")
	})
	scope := liveInventoryScope{ProjectID: "prj-test1234", Region: "us-west-2", Profile: "qualification-test"}
	url, stop, err := startWorkloadMediaProbe(context.Background(), runner, scope, "i-1234567890abcdef0", strings.Repeat("a", 32))
	if err != nil || url != "http://172.17.0.1:19387" || stop == nil {
		t.Fatalf("probe start failed: %v", err)
	}
	if !strings.Contains(submitted[0], "docker exec lvx-srv") || !strings.Contains(submitted[0], "/ready-") {
		t.Fatal("probe must verify reachability from the model container")
	}
	status = "HIT"
	hit, err := stop(context.Background())
	if err != nil || !hit {
		t.Fatalf("probe did not detect a fetch: %v", err)
	}
}

// A receiver is scoped to one random directory on the verified service host.
// No prompt, key, client IP or receiver URL is stored.
type mediaProgress struct {
	Run, Phase, Command string
}

func (m mediaProgress) valid() bool {
	if !generatorRunID.MatchString(m.Run) {
		return false
	}
	switch m.Phase {
	case "starting", "stopping":
		return m.Command == "" || liveSSMCommand.MatchString(m.Command)
	case "ready", "checked", "clean":
		return m.Command == ""
	}
	return false
}

func (c *sharedWorkloadProject) runMedia(ctx context.Context, instance, run string, probe func(string) error) error {
	m := mediaProgress{Run: run, Phase: "starting"}
	save := func(phase, id string) error {
		m.Phase, m.Command = phase, id
		if !m.valid() {
			return fmt.Errorf("invalid media checkpoint")
		}
		a := *c.active
		point := m
		a.Media = &point
		return c.saveActive(saveService, &a)
	}
	fresh := c.active.Media == nil
	if fresh {
		if err := save("starting", ""); err != nil {
			return err
		}
	} else {
		m = *c.active.Media
	}
	if !m.valid() || !liveInstancePattern.MatchString(instance) {
		return fmt.Errorf("invalid media recovery identity")
	}
	if m.Phase == "clean" {
		return nil
	}
	prefix := "PROBE_DIR=" + workloadShellQuote("/tmp/lvx-media-probe-"+m.Run) + "\nPROBE_TOKEN=" + workloadShellQuote(m.Run) + "\n"
	issue := func(script string, record bool) (string, error) {
		var submitted func(string) error
		if record {
			submitted = func(id string) error { return save(m.Phase, id) }
		}
		return probeCommand(ctx, c.runner, c.scope, instance, []string{prefix + script}, submitted)
	}
	var out string
	var err error
	if m.Command != "" {
		out, err = pollProbeCommand(ctx, c.runner, c.scope, instance, m.Command, true)
		if err != nil {
			return c.mediaError(err)
		}
		if m.Phase == "starting" {
			m.Phase = "ready"
			m.Command = ""
		}
	}
	if m.Phase == "stopping" {
		if m.Command == "" {
			out, err = issue(workloadMediaProbeStop, true)
		}
	} else {
		if m.Phase != "checked" {
			if fresh {
				out, err = issue(workloadMediaProbeStart, true)
			} else {
				// An unknown start can only be reconciled by proving that the
				// original listener is running. Never launch a second receiver.
				out, err = issue(workloadMediaProbeInspect, false)
			}
			if err != nil {
				return c.mediaError(err)
			}
			parts := strings.Fields(out)
			if len(parts) != 2 || parts[0] != "READY" || net.ParseIP(parts[1]).To4() == nil {
				return fmt.Errorf("original media receiver not verified or previously fetched")
			}
			if err := save("ready", ""); err != nil {
				return err
			}
			if err := probe("http://" + parts[1] + ":19387"); err != nil {
				// Never turn a failed assertion into a resumable check.
				invalid := c.invalidateActive()
				cleanup, cancel := context.WithTimeout(ctx, 3*time.Minute)
				defer cancel()
				_, stopErr := workloadSSMCommand(cleanup, c.runner, c.scope, instance, []string{prefix + workloadMediaProbeStop})
				return errors.Join(err, invalid, stopErr)
			}
			if err := save("checked", ""); err != nil {
				return err
			}
		}
		if err := save("stopping", ""); err != nil {
			return err
		}
		out, err = issue(workloadMediaProbeStop, true)
	}
	if err != nil {
		return c.mediaError(err)
	}
	if out != "CLEAN" {
		return fmt.Errorf("media receiver reported a fetch or missing cleanup evidence")
	}
	return save("clean", "")
}

func (c *sharedWorkloadProject) mediaError(err error) error {
	if c.holdActive && errors.Is(err, errReadExpired) {
		return errActiveExpired
	}
	return err
}
