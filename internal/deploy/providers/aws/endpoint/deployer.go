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

package endpoint

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/steprunner"
	"lvx-deploy/internal/httprouting"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// Provider allows access to AWS SDK clients without circular imports.
type Provider interface {
	EndpointClients(region string) (Clients, error)
	ProjectID() string
}

// Deployer orchestrates AWS endpoint deployment (ALB listener rules + URL).
type Deployer struct {
	clientSet    *Clients
	clientRegion string
	operation    string
	provider     Provider
	endpoint     types.Endpoint
	service      types.Service
	networkRef   *types.Network
	state        *EndpointDeploymentState
	stepObserver deploymeta.EndpointDeployStepObserver
	deployMode   deploymeta.EndpointDeployMode

	auditEndpointFn func(context.Context) (*EndpointAuditResult, error)
	deployStepsFn   func(*deploymeta.NetworkDeployment) []deployStep
	deleteStepsFn   func() []deployStep
	lookupHostFn    func(ctx context.Context, host string) ([]string, error)
	lookupCNAMEFn   func(ctx context.Context, host string) (string, error)

	// validationRecordPollSleep overrides ACM validation-record polling (tests).
	validationRecordPollSleep func(context.Context, time.Duration) error

	// certificateDeleteRetrySleep overrides the wait between ACM certificate
	// deletion retries while ELB releases an HTTPS listener association (tests).
	certificateDeleteRetrySleep func(context.Context, time.Duration) error
}

type deployStep struct {
	key  string
	name string
	fn   func(context.Context) error
}

// EndpointDeploymentState tracks AWS resources created during endpoint deployment.
type EndpointDeploymentState struct {
	Region                     string
	HTTPListenerARN            string
	ListenerARN                string
	ListenerHTTPSARN           string
	ListenerRuleARN            string
	TargetGroupARN             string
	ObservedRuleTargetGroupARN string // ObservedRuleTargetGroupARN is the forward target read from AWS during audit (not persisted).
	LoadBalancerARN            string
	LoadBalancerDNS            string
	PathPrefix                 string
	Hostname                   string
	CertificateARN             string
	CertificateStatus          string
	URL                        string
	WaitingOn                  state.EndpointWaitingOn
	DNSInstructions            *deploymeta.EndpointDNSInstructions
	ReleaseCertificate         bool
}

// NewDeployer creates a new AWS endpoint deployer.
func NewDeployer(provider Provider, endpoint types.Endpoint, service types.Service) *Deployer {
	return &Deployer{
		provider: provider,
		endpoint: endpoint,
		service:  service,
		state:    &EndpointDeploymentState{},
	}
}

// BindNetwork attaches the project network so shared edge certs / HTTPS listener
// state can be persisted during endpoint deploymeta.
func (d *Deployer) BindNetwork(network *types.Network) {
	d.networkRef = network
}

// SetDeployStepObserver satisfies StepObservableEndpointDeployer.
func (d *Deployer) SetDeployStepObserver(observer deploymeta.EndpointDeployStepObserver) {
	d.stepObserver = observer
}

// SetDeployMode satisfies ConfigurableEndpointDeployer.
func (d *Deployer) SetDeployMode(mode deploymeta.EndpointDeployMode) {
	d.deployMode = mode
}

// Deploy creates ALB routing for the endpoint.
func (d *Deployer) Deploy(ctx context.Context, network *deploymeta.NetworkDeployment) (*deploymeta.EndpointDeployment, error) {
	d.operation = string(d.endpoint.OnDeploy)
	if d.operation == "" {
		d.operation = "DEPLOY"
	}
	if network == nil {
		return nil, fmt.Errorf("network deployment is required")
	}

	d.state.Region = network.Region
	d.state.HTTPListenerARN = network.ListenerARN
	d.state.ListenerARN = network.ListenerARN
	d.state.ListenerHTTPSARN = network.ListenerHTTPSARN
	d.state.LoadBalancerDNS = network.LoadBalancerURL
	d.state.LoadBalancerARN = network.Resources["load_balancer_arn"]
	d.state.PathPrefix = httprouting.NormalizePathPrefix(d.endpoint.Plan.PathPrefix)
	d.state.Hostname = strings.TrimSpace(strings.ToLower(d.endpoint.Plan.Hostname))
	d.state.TargetGroupARN = serviceTargetGroupARN(d.service)
	d.hydrateNetworkEdge(network)

	if d.state.Region == "" {
		return nil, fmt.Errorf("network deployment must specify a region")
	}

	auditResult, err := d.auditEndpoint(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to audit endpoint state before deploy: %w", err)
	}

	steps := d.deploySteps(network)
	if err := validateEndpointSteps(steps, auditResult, true); err != nil {
		return nil, err
	}
	if d.deployMode == deploymeta.EndpointDeployModeBootstrapRouting && len(steps) == 0 {
		return nil, fmt.Errorf("endpoint %s cannot configure routing before service startup (HTTPS endpoints require certificate steps first)", d.endpoint.DisplayName())
	}

	hasWork := d.stepsHaveDeployWork(auditResult, steps)
	if d.shouldEmitEndpointLifecycleStart(hasWork) {
		startKey := types.StepAWSEndpointDeployStart
		if err := d.emitStepEvent(ctx, startKey, d.endpointStepDisplayName(startKey), state.StatusRunning, "", ""); err != nil {
			return nil, err
		}
	}

	for _, step := range steps {
		stepName := step.name
		if stepName == "" {
			stepName = d.endpointStepDisplayName(step.key)
		}
		var partial *deploymeta.EndpointDeployment
		result, err := steprunner.Run(ctx, steprunner.Step{Key: step.key, Name: stepName, Execute: step.fn}, steprunner.Options{
			Ready: stepSatisfiedByAudit(auditResult, step.key), SkipReason: deploymeta.StepSkipReasonAlreadyExists, Observe: d.emitStepEvent,
			Deferred:  func(err error) bool { var waiting *deploymeta.EndpointWaiting; return errors.As(err, &waiting) },
			OnFailure: func() { partial = d.buildDeploymentSnapshot(time.Now().UTC().Format(time.RFC3339)) },
		})
		if result.Deferred {
			var waiting *deploymeta.EndpointWaiting
			errors.As(err, &waiting)
			deployment := d.buildDeploymentSnapshot(time.Now().UTC().Format(time.RFC3339))
			deployment.Status = state.EndpointStatusWaiting
			deployment.WaitingOn = waiting.WaitingOn
			deployment.DNSInstructions = d.state.DNSInstructions
			return deployment, nil
		}
		if err != nil {
			if result.OperationFailed {
				return partial, err
			}
			return nil, err
		}
	}

	if d.deployMode == deploymeta.EndpointDeployModeBootstrapRouting ||
		d.deployMode == deploymeta.EndpointDeployModePreServiceRewire {
		return d.buildDeploymentSnapshot(time.Now().UTC().Format(time.RFC3339)), nil
	}

	now := time.Now().UTC().Format(time.RFC3339)
	deployment := d.buildDeploymentSnapshot(now)
	deployment.Status = state.EndpointStatusActive
	deployment.WaitingOn = ""
	deployment.DNSInstructions = nil

	if d.shouldEmitEndpointLifecycleComplete(hasWork) {
		completeKey := types.StepAWSEndpointDeployComplete
		if err := d.emitStepEvent(ctx, completeKey, d.endpointStepDisplayName(completeKey), state.StatusSuccess, "", ""); err != nil {
			return nil, err
		}
	}

	return deployment, nil
}

// Delete removes the endpoint's ALB listener rule and optionally releases a shared cert.
func (d *Deployer) Delete(ctx context.Context, deployment *deploymeta.EndpointDeployment) error {
	d.operation = "DELETE"
	if deployment != nil {
		if deployment.Region != "" {
			d.state.Region = deployment.Region
		}
		if deployment.ListenerARN != "" {
			d.state.ListenerARN = deployment.ListenerARN
		}
		if deployment.ListenerRuleARN != "" {
			d.state.ListenerRuleARN = deployment.ListenerRuleARN
		}
		if deployment.CertificateARN != "" {
			d.state.CertificateARN = deployment.CertificateARN
		}
		if deployment.Hostname != "" {
			d.state.Hostname = strings.TrimSpace(strings.ToLower(deployment.Hostname))
		}
		d.state.ReleaseCertificate = deployment.ReleaseCertificate
		if arn, ok := deployment.Resources[types.ResourceKeyListenerHTTPS]; ok && arn != "" {
			d.state.ListenerHTTPSARN = arn
		}
		if arn, ok := deployment.Resources["load_balancer_arn"]; ok && arn != "" {
			d.state.LoadBalancerARN = arn
		}
		if deployment.TargetHostname != "" {
			d.state.LoadBalancerDNS = deployment.TargetHostname
		}
	}
	if d.state.Hostname == "" {
		d.state.Hostname = strings.TrimSpace(strings.ToLower(d.endpoint.Plan.Hostname))
	}
	if d.state.CertificateARN == "" && d.endpoint.State.AWS != nil {
		d.state.CertificateARN = d.endpoint.State.AWS.CertificateARN
	}
	d.hydrateNetworkEdge(nil)
	if d.state.ListenerHTTPSARN == "" && d.state.Hostname != "" && d.state.ListenerARN != "" {
		d.state.ListenerHTTPSARN = d.state.ListenerARN
	}
	d.hydrateHTTPSListenerFromNetwork()

	if err := d.emitStepEvent(ctx, types.StepAWSEndpointDeleteStart, types.EndpointStepDisplayName[types.StepAWSEndpointDeleteStart], state.StatusRunning, "", ""); err != nil {
		return err
	}

	// Delete retries deliberately re-enter every step. Both steps are idempotent:
	// listener-rule deletion accepts an already-absent rule, while certificate
	// release reconciles current listener/ACM state. This makes a persisted
	// partial delete safe to resume even when the prior process exited between
	// the AWS mutation and its journal update.
	steps := d.deleteSteps()
	if err := validateEndpointSteps(steps, nil, false); err != nil {
		return err
	}
	for _, step := range steps {
		_, err := steprunner.Run(ctx, steprunner.Step{Key: step.key, Name: step.name, Execute: step.fn}, steprunner.Options{Observe: d.emitStepEvent})
		if err != nil {
			return err
		}
	}

	return d.emitStepEvent(ctx, types.StepAWSEndpointDeleteComplete, types.EndpointStepDisplayName[types.StepAWSEndpointDeleteComplete], state.StatusSuccess, "", "")
}

func (d *Deployer) deleteSteps() []deployStep {
	if d.deleteStepsFn != nil {
		return d.deleteStepsFn()
	}
	return d.bindSteps(types.StepSequenceDelete)
}

func (d *Deployer) deploySteps(_ *deploymeta.NetworkDeployment) []deployStep {
	if d.deployStepsFn != nil {
		return d.deployStepsFn(nil)
	}
	switch d.deployMode {
	case deploymeta.EndpointDeployModeBootstrapRouting:
		return d.bootstrapRoutingSteps()
	case deploymeta.EndpointDeployModePreServiceRewire:
		return d.fullDeploySteps()
	default:
		return d.fullDeploySteps()
	}
}

func (d *Deployer) fullDeploySteps() []deployStep {
	sequence := types.StepSequenceDeploy
	if d.state.Hostname == "" {
		sequence = types.StepSequenceHTTP
	}
	return d.bindSteps(sequence)
}

func (d *Deployer) bootstrapRoutingSteps() []deployStep {
	if d.state.Hostname != "" {
		return nil
	}
	return d.bindSteps(types.StepSequenceHTTP)
}

func (d *Deployer) bindSteps(sequence types.StepSequence) []deployStep {
	bindings := map[string]func(context.Context) error{
		types.StepAWSEndpointVerifyService:             d.verifyService,
		types.StepAWSEndpointCertificateRequest:        d.requestCertificate,
		types.StepAWSEndpointCertificateWaitValidation: d.waitCertificateValidation,
		types.StepAWSEndpointListenerHTTPSEnsure:       d.ensureHTTPSListener,
		types.StepAWSEndpointListenerRuleCreate:        d.createListenerRule,
		types.StepAWSEndpointListenerRuleRetarget:      d.retargetListenerRule,
		types.StepAWSEndpointDNSVerify:                 d.verifyEndpointDNS,
		types.StepAWSEndpointURLRecord:                 d.recordURL,
		types.StepAWSEndpointListenerRuleDelete:        d.deleteListenerRule,
		types.StepAWSEndpointCertificateRelease:        d.releaseCertificate,
	}
	var steps []deployStep
	for _, descriptor := range types.EndpointSteps.Steps(sequence) {
		if descriptor.Phase == types.StepPhaseLifecycle {
			continue
		}
		name := descriptor.Name
		if descriptor.Key == types.StepAWSEndpointListenerRuleRetarget {
			name = d.listenerRuleRetargetStepName()
		}
		steps = append(steps, deployStep{key: descriptor.Key, name: name, fn: bindings[descriptor.Key]})
	}
	return steps
}

func validateEndpointSteps(steps []deployStep, audit *EndpointAuditResult, requireReadiness bool) error {
	for _, step := range steps {
		if step.fn == nil {
			return fmt.Errorf("missing execute binding for endpoint step %s", step.key)
		}
		if requireReadiness {
			if audit == nil {
				return fmt.Errorf("missing readiness binding for endpoint step %s", step.key)
			}
			if _, ok := audit.StepReadiness[step.key]; !ok {
				return fmt.Errorf("missing readiness binding for endpoint step %s", step.key)
			}
		}
	}
	return nil
}

func (d *Deployer) listenerRuleRetargetStepName() string {
	base := types.EndpointStepDisplayName[types.StepAWSEndpointListenerRuleRetarget]
	if d.endpoint.OnDeploy == common.ActionUpdate {
		if label, ok := types.EndpointStepUpdateDisplayName[types.StepAWSEndpointListenerRuleRetarget]; ok && label != "" {
			base = label
		}
	}
	if name := strings.TrimSpace(d.service.DisplayName()); name != "" {
		return fmt.Sprintf("%s to %s", base, name)
	}
	return base
}

// SnapshotDeployment returns the deployer's current in-memory AWS-validated resource snapshot.
func (d *Deployer) SnapshotDeployment() *deploymeta.EndpointDeployment {
	return d.buildDeploymentSnapshot(time.Now().UTC().Format(time.RFC3339))
}

func (d *Deployer) buildDeploymentSnapshot(now string) *deploymeta.EndpointDeployment {
	listenerARN := d.state.ListenerARN
	if d.state.Hostname != "" && d.state.ListenerHTTPSARN != "" {
		listenerARN = d.state.ListenerHTTPSARN
	}
	return &deploymeta.EndpointDeployment{
		Provider:        "aws",
		EndpointID:      d.endpoint.ID,
		EndpointName:    d.endpoint.DisplayName(),
		Region:          d.state.Region,
		URL:             d.state.URL,
		Hostname:        d.state.Hostname,
		ListenerARN:     listenerARN,
		ListenerRuleARN: d.state.ListenerRuleARN,
		TargetGroupARN:  d.state.TargetGroupARN,
		CertificateARN:  d.state.CertificateARN,
		TargetHostname:  d.state.LoadBalancerDNS,
		PathPrefix:      d.state.PathPrefix,
		Status:          "",
		WaitingOn:       d.state.WaitingOn,
		DNSInstructions: d.state.DNSInstructions,
		Resources: map[string]string{
			types.ResourceKeyEndpointListenerRule: d.state.ListenerRuleARN,
			types.ResourceKeyEndpointListener:     listenerARN,
			types.ResourceKeyEndpointTargetGroup:  d.state.TargetGroupARN,
			types.ResourceKeyEndpointCertificate:  d.state.CertificateARN,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
}

func (d *Deployer) lvxTagMap(resource string) map[string]string {
	return awstags.BuildLvxTagMap(awstags.Context{
		ProjectID:   d.provider.ProjectID(),
		Component:   "endpoint",
		ComponentID: d.endpoint.ID,
		LinkedIDs: map[string]string{
			"service_id": d.service.ID,
		},
		Resource: resource,
	})
}

func (d *Deployer) networkTagMap(resource string) map[string]string {
	return awstags.BuildLvxTagMap(awstags.Context{
		ProjectID: d.provider.ProjectID(),
		Component: "network",
		Resource:  resource,
	})
}

func (d *Deployer) stepsHaveDeployWork(audit *EndpointAuditResult, steps []deployStep) bool {
	for _, step := range steps {
		if !stepSatisfiedByAudit(audit, step.key) {
			return true
		}
	}
	return false
}

func (d *Deployer) shouldEmitEndpointLifecycleStart(hasWork bool) bool {
	if d.endpoint.OnDeploy == common.ActionUpdate && !hasWork {
		return false
	}
	return true
}

func (d *Deployer) shouldEmitEndpointLifecycleComplete(hasWork bool) bool {
	if d.deployMode == deploymeta.EndpointDeployModeBootstrapRouting ||
		d.deployMode == deploymeta.EndpointDeployModePreServiceRewire {
		return false
	}
	if d.endpoint.OnDeploy == common.ActionUpdate && !hasWork {
		return false
	}
	return true
}

func (d *Deployer) endpointStepDisplayName(key string) string {
	if d.endpoint.OnDeploy == common.ActionUpdate {
		if label, ok := types.EndpointStepUpdateDisplayName[key]; ok && label != "" {
			return label
		}
	}
	if label, ok := types.EndpointStepDisplayName[key]; ok && label != "" {
		return label
	}
	return key
}

func (d *Deployer) emitStepEvent(_ context.Context, stepKey, stepName string, status state.Status, message, errMsg string) error {
	if d.stepObserver == nil {
		return nil
	}
	return d.stepObserver(deploymeta.StepEvent{
		Component: "endpoint", ComponentID: d.endpoint.ID, Operation: d.operation,
		StepKey:   stepKey,
		StepName:  stepName,
		Status:    status,
		Message:   message,
		Error:     errMsg,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	})
}

func stepSatisfiedByAudit(audit *EndpointAuditResult, stepKey string) bool {
	if audit == nil || audit.StepReadiness == nil {
		return false
	}
	return audit.StepReadiness[stepKey]
}

func serviceTargetGroupARN(service types.Service) string {
	if service.State.DeployJournal == nil || service.State.DeployJournal.Resources == nil {
		return ""
	}
	if r, ok := service.State.DeployJournal.Resources[types.ResourceKeyServiceTG]; ok {
		return r.ARN
	}
	return ""
}

func (d *Deployer) hydrateNetworkEdge(network *deploymeta.NetworkDeployment) {
	if d.networkRef != nil && d.networkRef.State.AWS != nil && d.networkRef.State.AWS.Edge != nil {
		edge := d.networkRef.State.AWS.Edge
		if d.state.LoadBalancerARN == "" && edge.LoadBalancer != nil {
			d.state.LoadBalancerARN = edge.LoadBalancer.ARN
		}
		if d.state.LoadBalancerDNS == "" && edge.LoadBalancer != nil {
			d.state.LoadBalancerDNS = edge.LoadBalancer.DNSName
		}
		for _, l := range edge.Listeners {
			if l.ARN == "" {
				continue
			}
			proto := strings.ToUpper(l.Protocol)
			switch {
			case proto == "HTTPS" || l.Port == 443:
				if d.state.ListenerHTTPSARN == "" {
					d.state.ListenerHTTPSARN = l.ARN
				}
			default:
				if d.state.HTTPListenerARN == "" {
					d.state.HTTPListenerARN = l.ARN
				}
				if d.state.ListenerARN == "" {
					d.state.ListenerARN = l.ARN
				}
			}
		}
	}
	d.syncHTTPEdgeFromNetwork(network)
	if network != nil && network.ListenerHTTPSARN == "" && d.state.ListenerHTTPSARN != "" {
		network.ListenerHTTPSARN = d.state.ListenerHTTPSARN
	}
}

func (d *Deployer) ensureNetworkEdge() *types.NetworkStateAWSEdge {
	if d.networkRef == nil {
		return nil
	}
	if d.networkRef.State.AWS == nil {
		d.networkRef.State.AWS = &types.NetworkStateAWS{}
	}
	if d.networkRef.State.AWS.Edge == nil {
		d.networkRef.State.AWS.Edge = &types.NetworkStateAWSEdge{}
	}
	return d.networkRef.State.AWS.Edge
}

func (d *Deployer) upsertNetworkCertificate(cert types.NetworkStateAWSCertificate) {
	edge := d.ensureNetworkEdge()
	if edge == nil {
		return
	}
	hostname := strings.ToLower(strings.TrimSpace(cert.Hostname))
	cert.Hostname = hostname
	for i := range edge.Certificates {
		if strings.EqualFold(edge.Certificates[i].Hostname, hostname) {
			edge.Certificates[i] = cert
			return
		}
	}
	edge.Certificates = append(edge.Certificates, cert)
}

func (d *Deployer) findNetworkCertificate(hostname string) (types.NetworkStateAWSCertificate, bool) {
	hostname = strings.ToLower(strings.TrimSpace(hostname))
	if d.networkRef == nil || d.networkRef.State.AWS == nil || d.networkRef.State.AWS.Edge == nil {
		return types.NetworkStateAWSCertificate{}, false
	}
	for _, c := range d.networkRef.State.AWS.Edge.Certificates {
		if strings.EqualFold(c.Hostname, hostname) {
			return c, true
		}
	}
	return types.NetworkStateAWSCertificate{}, false
}

func (d *Deployer) persistHTTPSListenerARN(arn string) {
	if arn == "" {
		return
	}
	d.state.ListenerHTTPSARN = arn
	d.state.ListenerARN = arn
	edge := d.ensureNetworkEdge()
	if edge != nil {
		found := false
		for i := range edge.Listeners {
			if edge.Listeners[i].ARN == arn || strings.EqualFold(edge.Listeners[i].Protocol, "HTTPS") || edge.Listeners[i].Port == 443 {
				edge.Listeners[i].ARN = arn
				edge.Listeners[i].Port = 443
				edge.Listeners[i].Protocol = "HTTPS"
				found = true
				break
			}
		}
		if !found {
			edge.Listeners = append(edge.Listeners, types.NetworkStateAWSListener{
				ARN:      arn,
				Port:     443,
				Protocol: "HTTPS",
			})
		}
	}
	if d.networkRef == nil {
		return
	}
	if d.networkRef.State.AWSDeployJournal() == nil {
		d.networkRef.State.SetAWSDeployJournal(&state.AWSDeployJournal{
			Version:   1,
			Resources: map[string]state.AWSDeployResource{},
		})
	}
	journal := d.networkRef.State.AWSDeployJournal()
	if journal.Resources == nil {
		journal.Resources = map[string]state.AWSDeployResource{}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	journal.Resources[types.ResourceKeyListenerHTTPS] = state.AWSDeployResource{
		Kind:      "listener",
		ARN:       arn,
		Status:    state.ResourceStatusPresent,
		LastStep:  types.StepAWSEndpointListenerHTTPSEnsure,
		UpdatedAt: now,
	}
}
