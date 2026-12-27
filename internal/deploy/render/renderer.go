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

package render

import (
	"fmt"
	"io"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
	"os"
	"strings"
	"sync"
	"time"

	"lvx-deploy/internal/awsconsole"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/staging/cloudwatch"
)

// Renderer handles all user-facing output during lvx deploy / lvx delete.
// It is driven by step events from the deployer and lifecycle calls from the orchestrator.
// All output goes through a single io.Writer so tests can capture it cleanly.
type Renderer struct {
	out    io.Writer
	stream clioutput.StreamWriter
	sty    *styles.Styles

	verbose     bool
	dryRun      bool
	interactive bool
	liveFooter  bool

	footerMu            sync.Mutex
	footerPauseDepth    int
	footerHeartbeatStop chan struct{}

	// Step timing for duration on success lines.
	stepStartTimes map[string]time.Time

	// Live watch: image-build lines append; the footer and model-staging queue redraw in place.
	transitionLast   map[string]string
	watchFooterLines int
	clock            func() time.Time

	// Live deploy footer with elapsed time and detach hints during watches.
	deployFooterActive     bool
	watchKind              watchFooterKind
	deployStartedAt        time.Time
	elapsedQualifier       string
	watchPhaseStartedAt    time.Time
	watchEnterHint         string
	watchExtraHints        []string
	watchPhaseReported     bool
	watchPhaseDetached     bool
	watchPhaseFailed       bool
	deployWatchDetached    bool
	deferWatchFooterRedraw bool
	watchHeadingFooterHold int

	// Per-component elapsed times (network phases, services, staging tasks, …).
	componentStartTimes map[string]time.Time
	activeComponentKey  string

	// Staging/image build event tracking.
	modelStagingSnapshotKey   string
	modelStagingBoardLines    int
	modelStagingBoardQueue    *common.StagingQueue
	modelStagingBoardNames    map[string]string
	stagingTaskProgress       map[string]stagingProgressSnapshot
	stagingCloudWatchPrinted  map[string]struct{}
	imageBuildFailureRendered map[string]struct{}
	awsRegion                 string
	imageBuildWatchReconnect  bool // resume / mid-build reconnect: catch-up caption + compact step lines

	// Resource console links persist across watch restarts within one deploy.
	consoleLinksPrinted map[string]struct{}

	pendingEndpoints    []deployment.PendingEndpointAction
	pendingDeferredKeys []deployment.DeferredKeyAction
	endpointsDeployed   int

	lvxAuthUploadPhaseOpen       bool
	modelStagingWorkerLaunchOpen bool

	// firstPhaseAfterSession: next printSectionHeading should not lead with a blank line
	// (session h1 already ends with one blank after the rule).
	firstPhaseAfterSession bool
}

// DryRun reports whether simulation rendering is active.
func (r *Renderer) DryRun() bool { return r.dryRun }

// SetDryRun controls simulation rendering.
func (r *Renderer) SetDryRun(enabled bool) { r.dryRun = enabled }

// WithClock supplies the clock used for renderer timing.
func (r *Renderer) WithClock(clock func() time.Time) *Renderer {
	if clock != nil {
		r.clock = clock
	}
	return r
}

// FooterActive reports whether the deployment footer is currently active.
func (r *Renderer) FooterActive() bool { return r.deployFooterActive }

// NewRenderer returns a Renderer writing to stdout.
func NewRenderer() *Renderer {
	return NewRendererWithWriter(os.Stdout)
}

// NewRendererWithWriter returns a Renderer writing to w (useful for tests).
func NewRendererWithWriter(w io.Writer) *Renderer {
	return NewRendererWithStyles(w, styles.New(styles.DetectEnabled()))
}

// NewRendererWithStyles returns a Renderer writing to w using the given style kit.
func NewRendererWithStyles(w io.Writer, sty *styles.Styles) *Renderer {
	if sty == nil {
		sty = styles.New(styles.DetectEnabled())
	}
	stream := clioutput.NewStreamWriter(w, sty)
	return &Renderer{
		out:            stream.W,
		stream:         stream,
		sty:            stream.Sty,
		clock:          time.Now,
		interactive:    true,
		liveFooter:     true,
		stepStartTimes: make(map[string]time.Time),
	}
}

// WithVerbose enables extra deploy progress (staging worker detail, finer progress updates).
func (r *Renderer) WithVerbose(v bool) *Renderer {
	r.verbose = v
	return r
}

// WithInteractive enables Enter-to-detach during long-running deploy watches (TTY stdin).
func (r *Renderer) WithInteractive(v bool) *Renderer {
	r.interactive = v
	return r
}

// WithLiveFooter enables in-place elapsed timer redraw during deploy (TTY stdout).
func (r *Renderer) WithLiveFooter(v bool) *Renderer {
	r.liveFooter = v
	return r
}

// Header starts a local timer for deploy simulation.
func (r *Renderer) Header() {
	r.StartDeployment(r.now(), "")
}

// StartDeployment starts the footer with the original deployment start time.
func (r *Renderer) StartDeployment(startedAt time.Time, elapsedQualifier string) {
	r.deployStartedAt = startedAt
	r.elapsedQualifier = elapsedQualifier
	clear(r.consoleLinksPrinted)
	r.lvxAuthUploadPhaseOpen = false
	r.startDeployFooter()
}

// Verbose reports whether detailed step output is enabled.
func (r *Renderer) Verbose() bool {
	return r.verbose
}

// DeployWatchDetached reports whether the user detached from a deploy watch phase.
func (r *Renderer) DeployWatchDetached() bool {
	return r != nil && r.deployWatchDetached
}

// Footer prints the overall deployment complete banner (or pending-actions summary).
// When workStillInFlight is true, suppresses the success banner (work continues in AWS).
func (r *Renderer) Footer(workStillInFlight bool) {
	r.endDeployFooter()
	if r.deployWatchDetached || workStillInFlight {
		return
	}
	total := formatWatchElapsed(r.deployElapsed()) + r.elapsedQualifierSuffix()
	if len(r.pendingEndpoints) > 0 || len(r.pendingDeferredKeys) > 0 {
		r.printStreamStatus(clioutput.CheckboxWarn, fmt.Sprintf("Deployment complete with pending actions (%s)", total))
		for _, p := range r.pendingEndpoints {
			line := fmt.Sprintf("Endpoint %s waiting on %s", p.Name, p.WaitingOn)
			r.printHintLine(line)
		}
		for _, k := range r.pendingDeferredKeys {
			line := fmt.Sprintf("Key %s deferred (%s)", k.KeyName, k.Reason)
			r.printHintLine(line)
		}
		if len(r.pendingEndpoints) > 0 {
			r.printHintLine(r.endpointOutcomeSummary())
		}
		r.endStreamBlock()
		return
	}
	r.printStreamStatusEnd(clioutput.CheckboxSuccess, fmt.Sprintf("Deployment complete! (%s)", total))
}

// EndFailedDeployment clears the live deploy footer without printing a
// completion banner. The watch renderer has already printed the build failure.
func (r *Renderer) EndFailedDeployment() {
	if r == nil {
		return
	}
	r.endDeployFooter()
}

// OnImageInstanceSizingHint prints a non-blocking soft sizing hint before image build watch.
// Hard total-GPU oversize is not repeated here (image add confirm).
func (r *Renderer) OnImageInstanceSizingHint(msg clioutput.Message) {
	r.printStreamStatusEnd(clioutput.CheckboxForLevel(msg.Level), msg.Details)
}

// TrackPendingEndpoint records an endpoint soft-stopped in WAITING for the deploy footer.
func (r *Renderer) TrackPendingEndpoint(action deployment.PendingEndpointAction) {
	r.pendingEndpoints = append(r.pendingEndpoints, action)
}

// OnKeyDeployDeferred prints a non-fatal skip when a key must wait for its endpoint.
func (r *Renderer) OnKeyDeployDeferred(keyName, reason string) {
	r.printStreamStatusLine(clioutput.CheckboxInfo, fmt.Sprintf("Key %s deferred - %s", keyName, reason))
}

// TrackDeferredKey records a key intentionally skipped for the deploy footer.
func (r *Renderer) TrackDeferredKey(action deployment.DeferredKeyAction) {
	r.pendingDeferredKeys = append(r.pendingDeferredKeys, action)
}

func (r *Renderer) endpointOutcomeSummary() string {
	return fmt.Sprintf("Endpoints: %d active, %d waiting", r.endpointsDeployed, len(r.pendingEndpoints))
}

// OnDeploymentStart prints the top-level deploy phase heading before reconcile/staging work.
func (r *Renderer) OnDeploymentStart() {
	title := types.StepDisplayName[types.StepAWSDeployStart]
	if title == "" {
		title = "Starting Deployment"
	}
	r.printDeploySessionHeading(title)
	r.firstPhaseAfterSession = true
}

// SetFirstPhaseAfterSession marks that the session h1 was already emitted (for example resume deploy).
func (r *Renderer) SetFirstPhaseAfterSession(v bool) {
	r.firstPhaseAfterSession = v
}

// OnDeployStart prints the network foundation deploy header.
func (r *Renderer) OnDeployStart(action common.Action) {
	r.printSectionHeading(componentDeployHeading("Network Foundation", action))
	r.beginComponent("network-foundation")
}

// OnNetworkFoundationComplete prints when VPC/subnet foundation deploy finishes.
func (r *Renderer) OnNetworkFoundationComplete(action common.Action) {
	r.printTimedSuccess(componentDeploySuccessLine("Network foundation", action), r.componentElapsed("network-foundation"))
	r.clearComponent("network-foundation")
}

// OnNetworkEdgeStart prints the network edge deploy header.
func (r *Renderer) OnNetworkEdgeStart(action common.Action) {
	r.printSectionHeading(componentDeployHeading("Network Edge", action))
	r.beginComponent("network-edge")
}

// OnNetworkEdgeDeleteStart prints the network edge delete header.
func (r *Renderer) OnNetworkEdgeDeleteStart(_ string) {
	r.printSectionHeading("Deleting Network Edge")
	r.beginComponent("network-edge")
}

// OnDeploySuccess prints when network edge deploy finishes.
func (r *Renderer) OnDeploySuccess(action common.Action) {
	r.printTimedSuccess(componentDeploySuccessLine("Network edge", action), r.componentElapsed("network-edge"))
	r.clearComponent("network-edge")
}

// OnNetworkEdgeDeleteComplete prints when network edge delete finishes.
func (r *Renderer) OnNetworkEdgeDeleteComplete() {
	r.printTimedSuccess("Network edge deleted successfully", r.componentElapsed("network-edge"))
	r.clearComponent("network-edge")
}

// OnProjectStorageDeployStart prints when the project staging bucket is being created.
func (r *Renderer) OnProjectStorageDeployStart() {
	r.printSectionHeading("Ensuring Project Storage")
	r.beginComponent("project-storage")
}

// OnProjectStorageDeployComplete prints when project storage is ready.
func (r *Renderer) OnProjectStorageDeployComplete() {
	r.printTimedSuccess("Project storage ready", r.componentElapsed("project-storage"))
	r.clearComponent("project-storage")
}

// OnProjectShellDeleteStart prints the project shell delete header.
func (r *Renderer) OnProjectShellDeleteStart() {
	r.printSectionHeading("Deleting Project Shell")
}

// OnProjectShellDeleteSuccess prints the project shell delete success line.
func (r *Renderer) OnProjectShellDeleteSuccess() {
	r.printTimedSuccess("Project shell deleted successfully", 0)
}

// OnProjectShellStepEvent prints a project shell delete step transition.
func (r *Renderer) OnProjectShellStepEvent(event deployment.StepEvent) {
	r.printStepEvent("", event.StepKey, event.StepName, event.Status, event.Message, event.Error)
}

// OnProjectLocalPurged prints when local plan/state files were removed after project delete.
func (r *Renderer) OnProjectLocalPurged() {
	r.printTimedSuccess("Removed local lvx-plan.yaml and lvx-state.yaml", 0)
}

func (r *Renderer) onCredentialComponentStart(heading, key string) {
	r.printSectionHeading(heading)
	r.beginComponent(key)
}

func (r *Renderer) onCredentialComponentComplete(label, key string) {
	r.printTimedSuccess(label, r.componentElapsed(key))
	r.clearComponent(key)
}

// OnDockerHubCredentialsDeployStart prints when Docker Hub credentials are being reconciled.
func (r *Renderer) OnDockerHubCredentialsDeployStart() {
	r.onCredentialComponentStart("Deploying Docker Hub Credentials", dockerHubCredentialsComponentKey())
}

// OnDockerHubCredentialsDeployComplete prints when Docker Hub credentials are ready.
func (r *Renderer) OnDockerHubCredentialsDeployComplete() {
	r.onCredentialComponentComplete("Docker Hub credentials deployed", dockerHubCredentialsComponentKey())
}

// OnDockerHubCredentialsDeleteStart prints when Docker Hub credentials are being removed.
func (r *Renderer) OnDockerHubCredentialsDeleteStart() {
	r.onCredentialComponentStart("Deleting Docker Hub Credentials", dockerHubCredentialsComponentKey())
}

// OnDockerHubCredentialsDeleteComplete prints when Docker Hub credentials are removed.
func (r *Renderer) OnDockerHubCredentialsDeleteComplete() {
	r.onCredentialComponentComplete("Docker Hub credentials deleted", dockerHubCredentialsComponentKey())
}

// OnHuggingFaceCredentialsDeployStart prints when Hugging Face credentials are being reconciled.
func (r *Renderer) OnHuggingFaceCredentialsDeployStart() {
	r.onCredentialComponentStart("Deploying Hugging Face Credentials", huggingFaceCredentialsComponentKey())
}

// OnHuggingFaceCredentialsDeployComplete prints when Hugging Face credentials are ready.
func (r *Renderer) OnHuggingFaceCredentialsDeployComplete() {
	r.onCredentialComponentComplete("Hugging Face credentials deployed", huggingFaceCredentialsComponentKey())
}

// OnHuggingFaceCredentialsDeleteStart prints when Hugging Face credentials are being removed.
func (r *Renderer) OnHuggingFaceCredentialsDeleteStart() {
	r.onCredentialComponentStart("Deleting Hugging Face Credentials", huggingFaceCredentialsComponentKey())
}

// OnHuggingFaceCredentialsDeleteComplete prints when Hugging Face credentials are removed.
func (r *Renderer) OnHuggingFaceCredentialsDeleteComplete() {
	r.onCredentialComponentComplete("Hugging Face credentials deleted", huggingFaceCredentialsComponentKey())
}

// OnDeleteStart prints the per-network delete header.
func (r *Renderer) OnDeleteStart(name string) {
	r.printSectionHeading(networkDeleteHeading(name))
	r.beginComponent(networkDeleteComponentKey(name))
}

// OnDeleteSuccess prints the per-network delete success line.
func (r *Renderer) OnDeleteSuccess(name string) {
	key := networkDeleteComponentKey(name)
	r.printTimedSuccess(networkDeleteSuccess(name), r.componentElapsed(key))
	r.clearComponent(key)
}

// OnStepEvent prints output for a single step transition.
func (r *Renderer) OnStepEvent(event deployment.StepEvent) {
	r.printStepEvent("", event.StepKey, event.StepName, event.Status, event.Message, event.Error)
}

// OnServiceDeployStart prints the per-service deploy header.
func (r *Renderer) OnServiceDeployStart(serviceName, serviceID string, action common.Action) {
	label := componentDisplayLabel(serviceName, serviceID)
	heading := fmt.Sprintf("Deploying Service: %s", label)
	if action == common.ActionUpdate {
		heading = fmt.Sprintf("Updating Service: %s", label)
	}
	r.printSectionHeading(heading)
	r.beginComponent(serviceComponentKey(serviceName))
}

// OnServiceDeploySuccess prints the per-service deploy success line.
func (r *Renderer) OnServiceDeploySuccess(serviceName string, info deployment.ServiceDeploySuccessInfo, action common.Action) {
	r.pauseDeployFooter()
	defer r.resumeDeployFooter()
	key := serviceComponentKey(serviceName)
	line := fmt.Sprintf("Service %s deployed", serviceName)
	if action == common.ActionUpdate {
		line = fmt.Sprintf("Service %s updated", serviceName)
	}
	link := r.consoleLink(info.ServiceID, clioutput.InfoServiceConsoleLink, awsconsole.AutoScalingGroup(r.awsRegion, info.ASGName))
	r.printTimedSuccess(line, r.componentElapsed(key), link)
	r.clearComponent(key)
}

// OnEndpointDeployStart prints the per-endpoint deploy header.
func (r *Renderer) OnEndpointDeployStart(endpointName, endpointID string, action common.Action) {
	label := componentDisplayLabel(endpointName, endpointID)
	heading := fmt.Sprintf("Deploying Endpoint: %s", label)
	if action == common.ActionUpdate || action == common.ActionRepair {
		heading = fmt.Sprintf("Updating Endpoint: %s", label)
	}
	r.printSectionHeading(heading)
	r.beginComponent(endpointComponentKey(endpointName))
}

// OnEndpointDeleteStart prints the per-endpoint delete header.
func (r *Renderer) OnEndpointDeleteStart(endpointName, endpointID string) {
	r.printSectionHeading(deleteComponentHeading("Endpoint", endpointName, endpointID))
	r.beginComponent(endpointComponentKey(endpointName))
}

// OnEndpointDeleteSuccess prints the per-endpoint delete success line.
func (r *Renderer) OnEndpointDeleteSuccess(endpointName string) {
	key := endpointComponentKey(endpointName)
	r.printTimedSuccess(fmt.Sprintf("Endpoint %s deleted successfully", endpointName), r.componentElapsed(key))
	r.clearComponent(key)
}

// OnEndpointDeploySuccess prints the per-endpoint success line, API URL, try curl, and HTTP notice.
func (r *Renderer) OnEndpointDeploySuccess(endpointName string, info deployment.EndpointDeploySuccessInfo, action common.Action) {
	r.pauseDeployFooter()
	defer r.resumeDeployFooter()

	r.endpointsDeployed++
	key := endpointComponentKey(endpointName)
	line := fmt.Sprintf("Endpoint %s deployed", endpointName)
	if action == common.ActionUpdate || action == common.ActionRepair {
		line = fmt.Sprintf("Endpoint %s updated", endpointName)
	}
	r.printTimedSuccess(line, r.componentElapsed(key))
	r.clearComponent(key)
	chatURL := endpointChatCompletionsURL(info.BaseURL)
	if chatURL != "" {
		r.printStreamInfoLine(fmt.Sprintf("API URL: %s", chatURL))
		if !info.SuppressTryCurl {
			r.printEndpointTryIt(EndpointTryItParams{
				BaseURL:      info.BaseURL,
				RequiresAuth: info.RequiresAuth,
				APIKeyToken:  info.APIKeyToken,
			})
		}
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(info.BaseURL)), "https://") {
		writeEndpointDNSPropagationHint(r.out, info.BaseURL)
		return
	}
	r.endStreamBlock()
	r.printStreamStatus(clioutput.CheckboxWarn, "This endpoint uses HTTP. Add a custom hostname to use HTTPS.")
}

// OnEndpointWaiting prints DNS instructions for a soft-stopped endpoint deploy.
func (r *Renderer) OnEndpointWaiting(endpointName string, dep *deployment.EndpointDeployment) {
	key := endpointComponentKey(endpointName)
	defer r.clearComponent(key)

	r.printStreamStatusLine(clioutput.CheckboxWarn, fmt.Sprintf("Endpoint %s is waiting on external DNS", endpointName))
	if dep == nil || dep.DNSInstructions == nil {
		r.printHintLine("Run `lvx deploy` again after configuring DNS")
		return
	}
	ins := dep.DNSInstructions
	switch dep.WaitingOn {
	case state.EndpointWaitingOnDNSValidation:
		if !deployment.DNSInstructionsComplete(ins) {
			r.writeEndpointDNSFallback(ins, "ACM is still generating the DNS validation record. Wait about 30 seconds and run `lvx deploy` again.")
			break
		}
		r.printGuidanceLeadIn("Create this DNS record so ACM can validate domain ownership:")
		r.printStreamLine(fmt.Sprintf("Type:  %s", valueOrDefault(ins.RecordType, "CNAME")))
		r.printStreamLine(fmt.Sprintf("Name:  %s", ins.RecordName))
		r.printStreamDoubleBreakLine(fmt.Sprintf("Value: %s", ins.RecordValue))
	case state.EndpointWaitingOnEndpointDNS:
		if !deployment.DNSInstructionsComplete(ins) {
			r.writeEndpointDNSFallback(ins, "Configure DNS for your hostname, then run `lvx deploy` again.")
			break
		}
		r.printGuidanceLeadIn("Point your hostname at the load balancer:")
		r.printStreamLine(fmt.Sprintf("Type:  %s", valueOrDefault(ins.RecordType, "CNAME")))
		r.printStreamLine(fmt.Sprintf("Name:  %s", valueOrDefault(ins.RecordName, ins.Hostname)))
		r.printStreamDoubleBreakLine(fmt.Sprintf("Value: %s", ins.RecordValue))
		r.printHintLine("Replace any conflicting exact record for this hostname; the exact CNAME takes precedence over wildcards")
	default:
		if ins.Message != "" {
			r.printHintLine(ins.Message)
		}
	}
	r.printHintLine("Then run `lvx deploy` again")
}

func (r *Renderer) writeEndpointDNSFallback(ins *deployment.EndpointDNSInstructions, defaultMsg string) {
	msg := defaultMsg
	if ins != nil && strings.TrimSpace(ins.Message) != "" {
		msg = ins.Message
	}
	r.printGuidanceLeadIn(msg)
}

func valueOrDefault(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

// OnKeyDeployStart prints the per-key deploy header.
func (r *Renderer) OnKeyDeployStart(keyName, keyID string) {
	r.printSectionHeading(fmt.Sprintf("Deploying Key: %s", componentDisplayLabel(keyName, keyID)))
	r.beginComponent(keyComponentKey(keyName))
}

// OnKeyRotateStart prints the per-key rotate header.
func (r *Renderer) OnKeyRotateStart(keyName, keyID string) {
	r.printSectionHeading(fmt.Sprintf("Rotating Key: %s", componentDisplayLabel(keyName, keyID)))
	r.beginComponent(keyComponentKey(keyName))
}

// OnKeyDeleteStart prints the per-key delete header.
func (r *Renderer) OnKeyDeleteStart(keyName, keyID string) {
	r.printSectionHeading(deleteComponentHeading("Key", keyName, keyID))
	r.beginComponent(keyComponentKey(keyName))
}

// OnKeyDeleteSuccess prints the per-key delete success line.
func (r *Renderer) OnKeyDeleteSuccess(keyName string) {
	key := keyComponentKey(keyName)
	r.printTimedSuccess(fmt.Sprintf("Key %s deleted successfully", keyName), r.componentElapsed(key))
	r.clearComponent(key)
}

// OnKeyDeploySuccess prints the per-key success line, one-time token, and try curl when provided.
func (r *Renderer) OnKeyDeploySuccess(info deployment.KeyDeploySuccessInfo) {
	r.pauseDeployFooter()
	defer r.resumeDeployFooter()

	key := keyComponentKey(info.KeyName)
	r.printTimedSuccess(fmt.Sprintf("Key %s deployed", info.KeyName), r.componentElapsed(key))
	r.clearComponent(key)
	if info.Token == "" {
		return
	}
	r.printStreamStatus(clioutput.CheckboxWarn, "Save this API key now - it will not be shown again:")
	r.endStreamBlock()
	r.printStreamLine(info.Token)
	if info.EndpointBaseURL != "" {
		r.printEndpointTryIt(EndpointTryItParams{
			BaseURL:      info.EndpointBaseURL,
			RequiresAuth: info.RequiresAuth,
			APIKeyToken:  info.Token,
		})
	}
}

// OnKeyStepEvent prints a key deploy/delete step transition.
func (r *Renderer) OnKeyStepEvent(event deployment.StepEvent) {
	r.printStepEvent("", event.StepKey, event.StepName, event.Status, "", event.Error)
}

// OnAuthManifestSync prints when service auth manifests are written to S3.
func (r *Renderer) OnAuthManifestSync(serviceCount int) {
	if serviceCount <= 0 {
		return
	}
	noun := "Manifest"
	if serviceCount != 1 {
		noun = "Manifests"
	}
	r.printSectionHeading(fmt.Sprintf("Syncing %d Service Auth %s", serviceCount, noun))
	r.beginComponent("auth-manifest-sync")
}

// OnAuthManifestSyncComplete clears the auth manifest sync component timer.
func (r *Renderer) OnAuthManifestSyncComplete() {
	r.clearComponent("auth-manifest-sync")
}

// OnEndpointStepEvent prints output for a single endpoint step transition.
func (r *Renderer) OnEndpointStepEvent(event deployment.StepEvent) {
	r.printStepEvent("", event.StepKey, event.StepName, event.Status, event.Message, event.Error)
}

// OnEndpointDeleteStepEvent prints endpoint teardown progress with retry guidance
// that reflects a partially completed deletion rather than resource creation.
func (r *Renderer) OnEndpointDeleteStepEvent(event deployment.StepEvent) {
	r.printDeleteStepEvent("", event.StepKey, event.StepName, event.Status, event.Message, event.Error)
}

// OnServiceDeleteStart prints the per-service delete header.
func (r *Renderer) OnServiceDeleteStart(serviceName, serviceID string) {
	r.printSectionHeading(deleteComponentHeading("Service", serviceName, serviceID))
	r.beginComponent(serviceComponentKey(serviceName))
}

// OnServiceDeleteFinalize prints when dependent teardown resumes after ASGs are gone.
func (r *Renderer) OnServiceDeleteFinalize(serviceName string) {
	_ = serviceName
	r.printDeploySubphaseTitle("Removing dependent resources" + clioutput.ProgressEllipsis)
}

// OnServiceDeleteSuccess prints the per-service delete success line.
func (r *Renderer) OnServiceDeleteSuccess(serviceName string) {
	key := serviceComponentKey(serviceName)
	r.printTimedSuccess(fmt.Sprintf("Service %s deleted successfully", serviceName), r.componentElapsed(key))
	r.clearComponent(key)
}

// StartServiceASGDeleteWatch prints the ASG teardown header and detach footer.
func (r *Renderer) StartServiceASGDeleteWatch() {
	r.printDeploySubphaseTitle("Waiting for service ASG deletion" + clioutput.ProgressEllipsis)
	r.startWatch(
		watchFooterASGDelete,
		WatchDetachHintASGDelete,
		"ASG delete can take several minutes (ALB drain + instance terminate)",
	)
}

// UpdateServiceASGDeleteWatch appends a timestamped line when ASG status changes.
func (r *Renderer) UpdateServiceASGDeleteWatch(statuses []deployment.ServiceASGDeletionStatus) {
	updateWatchTransitions(
		r,
		r.StartServiceASGDeleteWatch,
		statuses,
		func(st deployment.ServiceASGDeletionStatus) string { return watchItemKey(st.ServiceID, st.ServiceName) },
		asgDeletionStatusSignature,
		func(at time.Time, st deployment.ServiceASGDeletionStatus) string {
			return formatASGDeletionTransitionLine(r.sty, at, st)
		},
	)
}

// EndServiceASGDeleteWatch clears the detach footer, leaving transition history on screen.
func (r *Renderer) EndServiceASGDeleteWatch() {
	r.endWatch()
}

func asgDeletionStatusSignature(st deployment.ServiceASGDeletionStatus) string {
	return fmt.Sprintf("%t|%d|%s", st.Gone, st.Instances, st.Summary)
}

// OnASGDeleteComplete prints success after all service ASGs are gone.
func (r *Renderer) OnASGDeleteComplete() {
	r.printStreamStatusEnd(clioutput.CheckboxSuccess, "All service ASGs deleted")
}

func (r *Renderer) emitASGDeleteWatchDetachNotice() {
	r.clearActiveComponentWithPrefix("service:")
	r.printWatchBlockAfterStream(clioutput.CheckboxWarn, "Continuing without waiting for ASG deletion",
		"ASG teardown continues in AWS",
		"Run `lvx deploy` again to finish dependent resources",
	)
}

// OnASGDeleteSkipped prints when the user detaches from the ASG delete watch.
func (r *Renderer) OnASGDeleteSkipped() {
	r.markDeployWatchDetached()
	r.emitASGDeleteWatchDetachNotice()
}

func (r *Renderer) EndASGDeleteWatchAfterUserDetach() {
	r.markDeployWatchDetached()
	r.EndServiceASGDeleteWatch()
	r.emitASGDeleteWatchDetachNotice()
}

// OnASGDeleteDetached prints when ASG watch is skipped by --no-wait-services.
func (r *Renderer) OnASGDeleteDetached(count int) {
	r.markDeployWatchDetached()
	r.clearActiveComponentWithPrefix("service:")
	r.printWatchNotice(clioutput.CheckboxWarn, fmt.Sprintf("%d service ASG delete(s) initiated in AWS (not waiting)", count),
		"Run `lvx deploy` again to finish teardown when ASGs are gone",
	)
}

// OnASGDeleteFailed prints when the ASG delete watch hits a poll error or timeout.
func (r *Renderer) OnASGDeleteFailed(message string) {
	r.printWatchNotice(clioutput.CheckboxFail, message,
		"Run `lvx deploy` again to continue teardown",
	)
}

// OnModelDeleteStart prints the per-model artifact delete header.
func (r *Renderer) OnModelDeleteStart(modelName, modelID string) {
	r.printSectionHeading(deleteComponentHeading("Model", modelName, modelID))
	r.beginComponent(modelComponentKey(modelName))
}

// OnModelDeleteSuccess prints the per-model artifact delete success line.
func (r *Renderer) OnModelDeleteSuccess(modelName, modelID string) {
	key := modelComponentKey(modelName)
	label := strings.TrimSpace(modelName)
	if label == "" {
		label = strings.TrimSpace(modelID)
	}
	r.printTimedSuccess(fmt.Sprintf("Model %s deleted successfully", label), r.componentElapsed(key))
	r.clearComponent(key)
}

// OnModelStepEvent prints a model delete step transition.
func (r *Renderer) OnModelStepEvent(event deployment.StepEvent) {
	r.printStepEvent("", event.StepKey, event.StepName, event.Status, event.Message, event.Error)
}

// OnImageDeleteStart prints the per-image delete header.
func (r *Renderer) OnImageDeleteStart(imageName, imageID string) {
	r.printSectionHeading(deleteComponentHeading("Image", imageName, imageID))
	r.beginComponent(imageComponentKey(imageName))
}

// OnImageDeleteSuccess prints the per-image delete success line.
func (r *Renderer) OnImageDeleteSuccess(imageName string) {
	key := imageComponentKey(imageName)
	r.printTimedSuccess(fmt.Sprintf("Image %s deleted successfully", imageName), r.componentElapsed(key))
	r.clearComponent(key)
}

// OnImageStepEvent prints a image delete step transition.
func (r *Renderer) OnImageStepEvent(event deployment.StepEvent) {
	r.printStepEvent("", event.StepKey, event.StepName, event.Status, event.Message, event.Error)
}

// OnServiceProvisioned prints after provision when bootstrap (instance + inference waits) still runs.
func (r *Renderer) OnServiceProvisioned(serviceName string, action common.Action, scalingChange servicescaling.UpdateChangeKind) {
	var line string
	switch action {
	case common.ActionUpdate:
		line = servicescaling.ProvisionStreamLine(serviceName, scalingChange)
	default:
		line = fmt.Sprintf("Service %s provisioned - starting inference server (usually 10-20 min)", serviceName)
	}
	r.printStreamStatusEnd(clioutput.CheckboxSuccess, line)
}

// OnServicesProvisionParallel prints when multiple services provision concurrently.
func (r *Renderer) OnServicesProvisionParallel(count int) {
	r.printSectionHeading(fmt.Sprintf("Provisioning %d Services in Parallel", count))
}

// StartServiceBootstrapWatch prints the bootstrap watch subheading and detach footer.
func (r *Renderer) StartServiceBootstrapWatch() {
	r.printDeploySubphaseTitle("Starting service" + clioutput.ProgressEllipsis)
	r.startWatch(
		watchFooterBootstrap,
		WatchDetachHintBootstrap,
	)
}

// UpdateServiceBootstrapWatch appends a timestamped line for each service whose
// health signature changed since the last update, then redraws the detach footer.
func (r *Renderer) UpdateServiceBootstrapWatch(statuses []deployment.ServiceBootstrapStatus) {
	updateWatchTransitions(
		r,
		r.StartServiceBootstrapWatch,
		statuses,
		func(st deployment.ServiceBootstrapStatus) string { return watchItemKey(st.ServiceID, st.ServiceName) },
		bootstrapStatusSignature,
		func(at time.Time, st deployment.ServiceBootstrapStatus) string {
			return r.formatBootstrapTransitionLine(at, st)
		},
	)
}

// EndServiceBootstrapWatch clears the detach footer, leaving transition history on screen.
func (r *Renderer) EndServiceBootstrapWatch() {
	r.endWatch()
}

// EndServiceBootstrapWatchFailed ends the bootstrap watch without printing a success phase line.
func (r *Renderer) EndServiceBootstrapWatchFailed() {
	r.watchPhaseFailed = true
	r.endWatch()
}

// TickWatchHeartbeat redraws the live elapsed timer.
func (r *Renderer) TickWatchHeartbeat() {
	if !r.deployFooterActive {
		return
	}
	if !r.liveFooter {
		if !r.shouldShowDeployFooter() {
			return
		}
		r.printStreamLine(r.formatWatchFooterStatusLine())
		return
	}
	r.redrawDeployFooter()
}

func (r *Renderer) now() time.Time {
	if r.clock != nil {
		return r.clock()
	}
	return time.Now()
}

func bootstrapStatusSignature(st deployment.ServiceBootstrapStatus) string {
	return fmt.Sprintf("%t|%d|%d|%d|%s", st.Ready, st.Healthy, st.Total, st.Required, st.Summary)
}

func (r *Renderer) bootstrapHealthDetail(st deployment.ServiceBootstrapStatus) string {
	if st.Summary == "" {
		return ""
	}
	if r.verbose && st.RawSummary != "" && st.RawSummary != st.Summary {
		return st.Summary + " · ALB: " + st.RawSummary
	}
	return st.Summary
}

// OnBootstrapComplete prints a collective success line when multiple services finished bootstrap.
func (r *Renderer) OnBootstrapComplete() {
	r.printStreamStatusLine(clioutput.CheckboxSuccess, "All services are healthy")
}

func (r *Renderer) emitBootstrapWatchDetachNotice() {
	r.printWatchBlockAfterStream(clioutput.CheckboxWarn, "Continuing without waiting for service startup",
		"Service startup continues in AWS",
		"Run `lvx deploy` again to reconcile when ready",
	)
}

// OnBootstrapSkipped prints when the user detaches from the bootstrap watch.
func (r *Renderer) OnBootstrapSkipped() {
	r.markDeployWatchDetached()
	r.emitBootstrapWatchDetachNotice()
}

func (r *Renderer) EndBootstrapWatchAfterUserDetach() {
	r.markDeployWatchDetached()
	r.EndServiceBootstrapWatch()
	r.emitBootstrapWatchDetachNotice()
}

// OnBootstrapDetached prints when bootstrap watch is skipped by policy (multi-service or non-TTY).
func (r *Renderer) OnBootstrapDetached(count int) {
	r.printWatchNotice(clioutput.CheckboxWarn, fmt.Sprintf("%d service(s) starting in AWS (not waiting)", count),
		"Run `lvx deploy` again to reconcile when ready",
	)
}

// OnBootstrapFailed prints when the bootstrap watch hits a poll error or timeout.
func (r *Renderer) OnBootstrapFailed(message string) {
	r.printWatchNotice(clioutput.CheckboxFail, message,
		"Run `lvx deploy` again after fixing the issue",
	)
}

// OnServiceWaiting prints a message when a service is blocked waiting for staging to complete.
func (r *Renderer) OnServiceWaiting(serviceName, reason string) {
	r.printStreamLine(fmt.Sprintf("Service %s is waiting: %s", serviceName, reason))
}

// ClearLines moves the cursor up n lines and clears from the cursor to the end of the screen.
func (r *Renderer) ClearLines(n int) {
	if n <= 0 || !r.liveFooter {
		return
	}
	r.printTerminalClearUp(n)
}

// OnStagingComplete prints when staging tasks finish without a live watch (instant/no-op path).
func (r *Renderer) OnStagingComplete() {
	if r.watchPhaseReported {
		return
	}
	r.printStreamStatusEnd(clioutput.CheckboxSuccess, "All staging tasks complete")
}

func (r *Renderer) markDeployWatchDetached() {
	if r == nil {
		return
	}
	r.watchPhaseDetached = true
	r.deployWatchDetached = true
}

func (r *Renderer) printStagingWatchDetachResumeHint() {
	r.printStagingWatchDetachedNotice(
		"Run `lvx deploy` again to resume in-flight deployment watch or reconcile completed deployment",
	)
}

// OnStagingSkipped marks staging/image build watch detached and prints the resume hint.
// Call EndStagingWatch before printStagingWatchDetachResumeHint during live deploy so the
// footer does not redraw over the hint.
func (r *Renderer) OnStagingSkipped() {
	r.markDeployWatchDetached()
	r.printStagingWatchDetachResumeHint()
}

func (r *Renderer) EndStagingWatchAfterUserDetach() {
	r.markDeployWatchDetached()
	r.EndStagingWatch()
	r.printStagingWatchDetachResumeHint()
}

// OnStagingPartialFailure prints a warning when one or more staging tasks failed.
func (r *Renderer) OnStagingPartialFailure(
	modelQueue *common.StagingQueue,
	modelNames map[string]string,
) {
	r.printStreamStatus(clioutput.CheckboxWarn, "Some staging tasks failed\nServices requiring those components will be skipped")
	r.appendFailedStagingTasks(modelQueue, modelNames)
	r.printStreamDoubleBreakLine("Run `lvx staging` for details")
}

const lvxAuthUploadPhaseTitle = "Staging Auth Sidecar Binaries"

func lvxAuthArchStepKey(arch string) string {
	return "lvx-auth.upload." + arch
}

func lvxAuthArchStepLabel(arch string) string {
	return fmt.Sprintf("Upload lvx-auth-%s", arch)
}

func (r *Renderer) beginLvxAuthUploadPhase() {
	if r.lvxAuthUploadPhaseOpen {
		return
	}
	r.printSectionHeading(lvxAuthUploadPhaseTitle)
	r.lvxAuthUploadPhaseOpen = true
	r.beginComponent(lvxAuthUploadComponentKey())
}

// OnLvxAuthArchUploadStart prints the running line for one architecture upload.
func (r *Renderer) OnLvxAuthArchUploadStart(arch string) {
	r.beginLvxAuthUploadPhase()
	label := lvxAuthArchStepLabel(arch)
	r.printStepEvent("", lvxAuthArchStepKey(arch), label, state.StatusRunning, "", "")
}

// OnLvxAuthArchUploadComplete prints the success line for one architecture upload.
func (r *Renderer) OnLvxAuthArchUploadComplete(arch string) {
	trackKey := stepTrackKey("", lvxAuthArchStepKey(arch))
	dur := r.stepDuration(trackKey)
	if !clioutput.LogProgressStepSuccess(dur) {
		return
	}
	ts := r.formatTimestamp()
	body := fmt.Sprintf("Upload complete  %s", formatWatchElapsed(dur))
	r.printStepLogLine(ts, clioutput.StatusLine(r.sty, clioutput.CheckboxSuccess, body))
}

// SimulateLvxAuthUpload prints dry-run progress for the required sidecar binary uploads.
func (r *Renderer) SimulateLvxAuthUpload(architectures []string) {
	for _, arch := range architectures {
		r.OnLvxAuthArchUploadStart(arch)
		r.OnLvxAuthArchUploadComplete(arch)
	}
}

// OnImageBuildPartialFailure reports failed tasks and the next steps for each image.
func (r *Renderer) OnImageBuildPartialFailure(
	stateImages []state.Image,
	building []plan.Image,
	imageNames map[string]string,
) {
	r.endStreamBlock()
	r.printStreamStatus(clioutput.CheckboxFail, imageBuildFailureHeading(stateImages, building))
	r.printIndentedStreamLine("Deployment stopped before creating services that require the failed images.")
	r.endStreamBlock()
	hasDiagnostics := r.appendFailedImageBuildTasks(stateImages, building, imageNames)
	r.endStreamBlock()
	if hasDiagnostics {
		r.printStreamDoubleBreakLine("Run `lvx staging -v` for captured diagnostics")
		return
	}
	r.printStreamDoubleBreakLine("Run `lvx staging` for details")
}

func imageBuildFailureHeading(stateImages []state.Image, building []plan.Image) string {
	stateByID := deployment.IndexStateImages(stateImages)
	failed := 0
	for _, image := range building {
		if stateByID[image.ID].Status == state.ImageStatusError {
			failed++
		}
	}
	if failed == 1 && len(building) == 1 {
		return "Image build failed"
	}
	if failed > 0 && failed == len(building) {
		return "All image build tasks failed"
	}
	return "Some image build tasks failed"
}

func (r *Renderer) appendFailedImageBuildTasks(stateImages []state.Image, building []plan.Image, names map[string]string) bool {
	w := r.out
	sty := r.sty
	hasDiagnostics := false
	buildingIDs := make(map[string]plan.Image, len(building))
	for _, img := range building {
		buildingIDs[img.ID] = img
	}
	for _, si := range stateImages {
		img, ok := buildingIDs[si.ID]
		if !ok {
			continue
		}
		if si.Status != state.ImageStatusError {
			continue
		}
		if common.ImageBuildFailureHasDiagnostics(si.Build.Error) {
			hasDiagnostics = true
		}
		name := names[si.ID]
		if name == "" {
			name = si.Name
		}
		name = imageBuildAssetLabel(name, si.ID)
		advice := clioutput.FormatImageBuildFailure(sty, clioutput.ImageBuildFailureView{State: si, Image: &img, Deploy: true})
		if _, rendered := r.imageBuildFailureRendered[si.ID]; !rendered {
			r.endStreamBlock()
			detail := "FAILED"
			if si.Build.Error != nil {
				detail = common.ImageBuildFailureSummary(si.Build.Error)
			}
			writeStreamErrorNameDetail(w, sty, name, detail)
			if link := common.ImageBuildFailureLogLine(si.Build.Error); link != "" {
				writeStreamIndentedLine(w, link)
			} else {
				task := common.StagingTask{Type: common.StagingTaskTypeImageBuild, ImageID: si.ID}
				r.printStagingCloudWatchLink("fail:task:"+si.ID, &task, si.Build.Worker, false)
			}
		} else if advice != "" {
			r.endStreamBlock()
			r.printStreamLine(clioutput.BoldHeading(sty, name))
		}
		if advice != "" {
			_ = r.stream.Block(advice)
		}
	}
	return hasDiagnostics
}

func (r *Renderer) appendFailedStagingTasks(queue *common.StagingQueue, names map[string]string) {
	w := r.out
	sty := r.sty
	if queue == nil {
		return
	}
	for _, task := range queue.Tasks {
		if task.Status != common.StagingTaskStatusFailed && task.Status != common.StagingTaskStatusCancelled {
			continue
		}
		id := task.ModelID
		if id == "" {
			id = task.ImageID
		}
		name := id
		if n, ok := names[id]; ok && n != "" {
			name = n
		}
		fullMsg := ""
		detail := string(task.Status)
		if task.Error != nil && task.Error.Message != "" {
			fullMsg = task.Error.Message
			detail = strings.Split(strings.TrimSpace(fullMsg), "\n")[0]
		}
		writeStreamErrorNameDetail(w, sty, name, detail)
		taskCopy := task
		var worker *common.StagingWorkerSnapshot
		if queue != nil {
			worker = queue.Worker
		}
		if !cloudwatch.MessageHasLogLink(fullMsg) {
			r.printStagingCloudWatchLink("fail:task:"+task.ID, &taskCopy, worker, false)
		}
	}
}

// OnServiceStepEvent prints output for a single service step transition.
func (r *Renderer) OnServiceStepEvent(event deployment.StepEvent) {
	r.OnServiceStepEventLabeled("", event)
}

// OnServiceDeleteStepEvent prints service teardown progress with retry guidance
// that reflects a partially completed deletion rather than resource creation.
func (r *Renderer) OnServiceDeleteStepEvent(event deployment.StepEvent) {
	r.printDeleteStepEvent("", event.StepKey, event.StepName, event.Status, event.Message, event.Error)
}

// OnServiceStepEventLabeled prints a service step transition, optionally prefixed
// with the service name (used when multiple services provision in parallel).
func (r *Renderer) OnServiceStepEventLabeled(serviceName string, event deployment.StepEvent) {
	prefix := ""
	if serviceName != "" {
		prefix = serviceName + ": "
	}
	r.printStepEvent(prefix, event.StepKey, event.StepName, event.Status, event.Message, event.Error)
}

func networkDeleteHeading(name string) string {
	if name == "edge" {
		return "Deleting Network Edge"
	}
	return "Deleting Network"
}

func networkDeleteSuccess(name string) string {
	if name == "edge" {
		return "Network edge deleted successfully"
	}
	return "Network deleted successfully"
}
