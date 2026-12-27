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
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"lvx-deploy/internal/id"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

var liveComponentIDPattern = regexp.MustCompile(`^[a-z]{3}-[a-z0-9]{8}$`)

var liveComponentPrefixes = map[common.ComponentKind]string{
	common.ComponentKindProject:  id.ProjectIDPrefix,
	common.ComponentKindModel:    id.ModelIDPrefix,
	common.ComponentKindImage:    id.ImageIDPrefix,
	common.ComponentKindService:  id.ServiceIDPrefix,
	common.ComponentKindEndpoint: id.EndpointIDPrefix,
	common.ComponentKindKey:      id.KeyIDPrefix,
}

// liveComponentEvidence contains only a component kind and LVX ID. It cannot
// retain names, tokens, request data, or secret values.
type liveComponentEvidence struct {
	Kind common.ComponentKind
	ID   string
}

type liveComponentRecorder struct {
	mu      sync.Mutex
	records map[string]liveComponentEvidence
}

func newLiveComponentRecorder() *liveComponentRecorder {
	return &liveComponentRecorder{records: make(map[string]liveComponentEvidence)}
}

func (r *liveComponentRecorder) Record(kind common.ComponentKind, componentID string) error {
	componentID = strings.TrimSpace(componentID)
	if err := validateLiveComponentID(kind, componentID); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records[string(kind)+":"+componentID] = liveComponentEvidence{Kind: kind, ID: componentID}
	return nil
}

func (r *liveComponentRecorder) Snapshot() []liveComponentEvidence {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := make([]liveComponentEvidence, 0, len(r.records))
	for _, record := range r.records {
		result = append(result, record)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Kind == result[j].Kind {
			return result[i].ID < result[j].ID
		}
		return result[i].Kind < result[j].Kind
	})
	return result
}

func validateLiveComponentID(kind common.ComponentKind, componentID string) error {
	prefix, ok := liveComponentPrefixes[kind]
	if !ok {
		return fmt.Errorf("component kind %q is not recordable", kind)
	}
	if !liveComponentIDPattern.MatchString(componentID) || !strings.HasPrefix(componentID, prefix+"-") {
		return fmt.Errorf("invalid %s component ID", kind)
	}
	return nil
}

type liveStateReader interface {
	ReadState() (state.Project, error)
}

type livePollOptions struct {
	Interval time.Duration
	Timeout  time.Duration
}

func (o livePollOptions) validate() error {
	if o.Interval <= 0 {
		return fmt.Errorf("poll interval must be positive")
	}
	if o.Timeout <= 0 {
		return fmt.Errorf("poll timeout must be positive")
	}
	return nil
}

type liveImageObservation struct {
	ImageID         string
	Status          state.ImageStatus
	BuildStatus     common.StagingTaskStatus
	Phase           string
	TaskID          string
	WorkerInstance  string
	LogGroup        string
	LogStream       string
	AMI             string
	SnapshotIDs     []string
	ComponentExists bool
}

func (o liveImageObservation) Terminal() bool {
	if !o.ComponentExists {
		return false
	}
	switch o.Status {
	case state.ImageStatusReady, state.ImageStatusError:
		return true
	}
	switch o.BuildStatus {
	case common.StagingTaskStatusSucceeded, common.StagingTaskStatusFailed, common.StagingTaskStatusCancelled:
		return true
	default:
		return false
	}
}

func (o liveImageObservation) Succeeded() bool {
	return o.ComponentExists && o.Status == state.ImageStatusReady
}

func (o liveImageObservation) Diagnostic() string {
	if !o.ComponentExists {
		return "component not present in state"
	}
	return boundedLiveDiagnostic(fmt.Sprintf(
		"status=%s build=%s phase=%s task=%s worker=%s log_group=%s log_stream=%s ami=%s snapshots=%s",
		o.Status,
		o.BuildStatus,
		o.Phase,
		o.TaskID,
		o.WorkerInstance,
		o.LogGroup,
		o.LogStream,
		o.AMI,
		strings.Join(o.SnapshotIDs, ","),
	))
}

func waitForLiveImageTerminal(ctx context.Context, reader liveStateReader, imageID string, options livePollOptions) (liveImageObservation, error) {
	if err := validateLiveComponentID(common.ComponentKindImage, imageID); err != nil {
		return liveImageObservation{}, err
	}
	if err := options.validate(); err != nil {
		return liveImageObservation{}, err
	}
	pollCtx, cancel := context.WithTimeout(ctx, options.Timeout)
	defer cancel()

	last := liveImageObservation{ImageID: imageID}
	for {
		project, err := reader.ReadState()
		if err != nil {
			return last, fmt.Errorf("read state while polling image %s: %w", imageID, err)
		}
		last = observeLiveImage(project, imageID)
		if last.Terminal() {
			return last, nil
		}
		if err := waitForLivePoll(pollCtx, options.Interval); err != nil {
			return last, fmt.Errorf("image %s did not reach terminal state within %s (last: %s)", imageID, options.Timeout, last.Diagnostic())
		}
	}
}

func observeLiveImage(project state.Project, imageID string) liveImageObservation {
	observation := liveImageObservation{ImageID: imageID}
	for _, image := range project.Images {
		if image.ID != imageID {
			continue
		}
		observation.ComponentExists = true
		observation.Status = image.Status
		observation.BuildStatus = image.Build.Status
		observation.Phase = image.Build.PhaseLabel()
		observation.TaskID = image.Build.TaskID
		observation.AMI = image.Build.Destination.AMIID
		observation.SnapshotIDs = append([]string(nil), image.Build.Destination.RootSnapshotIDs...)
		if image.Build.Worker != nil {
			observation.WorkerInstance = image.Build.Worker.InstanceID
			observation.LogGroup = image.Build.Worker.LogGroupName
			observation.LogStream = image.Build.Worker.LogStreamName
		}
		break
	}
	return observation
}

type liveServiceObservation struct {
	ServiceID       string
	Status          state.ServiceStatus
	JournalStatus   state.Status
	CurrentStep     string
	ComponentExists bool
}

func (o liveServiceObservation) Terminal() bool {
	return o.ComponentExists && (o.Status == state.ServiceStatusActive || o.Status == state.ServiceStatusError)
}

func (o liveServiceObservation) Succeeded() bool {
	return o.ComponentExists && o.Status == state.ServiceStatusActive
}

func (o liveServiceObservation) Diagnostic() string {
	if !o.ComponentExists {
		return "component not present in state"
	}
	return boundedLiveDiagnostic(fmt.Sprintf(
		"status=%s journal=%s step=%s",
		o.Status,
		o.JournalStatus,
		o.CurrentStep,
	))
}

func waitForLiveServiceTerminal(ctx context.Context, reader liveStateReader, serviceID string, options livePollOptions) (liveServiceObservation, error) {
	if err := validateLiveComponentID(common.ComponentKindService, serviceID); err != nil {
		return liveServiceObservation{}, err
	}
	if err := options.validate(); err != nil {
		return liveServiceObservation{}, err
	}
	pollCtx, cancel := context.WithTimeout(ctx, options.Timeout)
	defer cancel()

	last := liveServiceObservation{ServiceID: serviceID}
	for {
		project, err := reader.ReadState()
		if err != nil {
			return last, fmt.Errorf("read state while polling service %s: %w", serviceID, err)
		}
		last = observeLiveService(project, serviceID)
		if last.Terminal() {
			return last, nil
		}
		if err := waitForLivePoll(pollCtx, options.Interval); err != nil {
			return last, fmt.Errorf("service %s did not reach terminal state within %s (last: %s)", serviceID, options.Timeout, last.Diagnostic())
		}
	}
}

func observeLiveService(project state.Project, serviceID string) liveServiceObservation {
	observation := liveServiceObservation{ServiceID: serviceID}
	for _, service := range project.Services {
		if service.ID != serviceID {
			continue
		}
		observation.ComponentExists = true
		observation.Status = service.Status
		if service.AWS != nil && service.AWS.DeployJournal != nil {
			observation.JournalStatus = service.AWS.DeployJournal.Status
			observation.CurrentStep = service.AWS.DeployJournal.CurrentStep
		}
		break
	}
	return observation
}

func waitForLivePoll(ctx context.Context, interval time.Duration) error {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func boundedLiveDiagnostic(value string) string {
	const maxDiagnosticBytes = 512
	value = strings.Join(strings.Fields(value), " ")
	if len(value) <= maxDiagnosticBytes {
		return value
	}
	return value[:maxDiagnosticBytes] + "…"
}

type liveCleanupTarget struct {
	ProjectID   string
	Kind        common.ComponentKind
	ComponentID string
}

func (t liveCleanupTarget) validate() error {
	if err := validateLiveComponentID(common.ComponentKindProject, strings.TrimSpace(t.ProjectID)); err != nil {
		return fmt.Errorf("cleanup project: %w", err)
	}
	if err := validateLiveComponentID(t.Kind, strings.TrimSpace(t.ComponentID)); err != nil {
		return fmt.Errorf("cleanup component: %w", err)
	}
	if t.Kind == common.ComponentKindProject && t.ComponentID != t.ProjectID {
		return fmt.Errorf("project cleanup component must match project ID")
	}
	return nil
}

type liveCleanupAction func(context.Context, liveCleanupTarget) error

type liveFailureCleanup struct {
	Target  liveCleanupTarget
	Timeout time.Duration
	Action  liveCleanupAction
}

func (c liveFailureCleanup) run(failed bool) error {
	if !failed {
		return nil
	}
	if err := c.Target.validate(); err != nil {
		return err
	}
	if c.Timeout <= 0 {
		return fmt.Errorf("cleanup timeout must be positive")
	}
	if c.Action == nil {
		return fmt.Errorf("cleanup action is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), c.Timeout)
	defer cancel()
	return c.Action(ctx, c.Target)
}

type liveFailureCleanupRegistration struct {
	cleanup liveFailureCleanup
	armed   bool
}

func (r *liveFailureCleanupRegistration) run(failed bool) error {
	return r.cleanup.run(failed && r.armed)
}

func (r *liveFailureCleanupRegistration) disarm() {
	r.armed = false
}

// registerLiveFailureCleanup registers a best-effort failure cleanup for one
// already-resolved project/component pair. The scenario still owns resource
// creation, the cleanup command, and final absence proof.
func registerLiveFailureCleanup(t testing.TB, cleanup liveFailureCleanup) func() {
	t.Helper()
	if err := cleanup.Target.validate(); err != nil {
		t.Fatalf("register live cleanup: %v", err)
	}
	if cleanup.Timeout <= 0 || cleanup.Action == nil {
		t.Fatal("register live cleanup: positive timeout and action are required")
	}
	registration := &liveFailureCleanupRegistration{cleanup: cleanup, armed: true}
	t.Cleanup(func() {
		if err := registration.run(t.Failed()); err != nil {
			t.Errorf("live failure cleanup for %s: %v", cleanup.Target.ComponentID, err)
		}
	})
	return registration.disarm
}
