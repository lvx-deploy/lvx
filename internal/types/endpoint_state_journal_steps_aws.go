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

package types

// --------------------
// Canonical Step Keys - Endpoint Deployment
// --------------------
//
// These are stable identifiers for journaling/resume + mapping to UI text.
// They should not change casually; if you rename/replace them, treat as a schema migration.

const (
	// Deploy (high-level)
	StepAWSEndpointDeployStart    = "aws.endpoint.deploy.start"
	StepAWSEndpointDeployComplete = "aws.endpoint.deploy.complete"

	// Deploy steps (shared + HTTP)
	StepAWSEndpointVerifyService        = "aws.endpoint.verify_service"
	StepAWSEndpointListenerRuleCreate   = "aws.endpoint.listener_rule.create"
	StepAWSEndpointListenerRuleRetarget = "aws.endpoint.listener_rule.retarget"
	StepAWSEndpointURLRecord            = "aws.endpoint.url.record"

	// Deploy steps (HTTPS / custom hostname)
	StepAWSEndpointCertificateRequest        = "aws.endpoint.certificate.request"
	StepAWSEndpointCertificateWaitValidation = "aws.endpoint.certificate.wait_validation"
	StepAWSEndpointListenerHTTPSEnsure       = "aws.endpoint.listener.https.ensure"
	StepAWSEndpointDNSVerify                 = "aws.endpoint.dns.verify"

	// Delete (high-level)
	StepAWSEndpointDeleteStart    = "aws.endpoint.delete.start"
	StepAWSEndpointDeleteComplete = "aws.endpoint.delete.complete"

	// Delete steps
	StepAWSEndpointListenerRuleDelete = "aws.endpoint.listener_rule.delete"
	StepAWSEndpointCertificateRelease = "aws.endpoint.certificate.release"
)

// AWSEndpointDeployStepOrder is the full HTTPS deploy order (includes HTTP-only steps).
// HTTP-only endpoints skip certificate / HTTPS / DNS verify steps at runtime.
// EndpointSteps is the canonical owner of journal metadata and operation order.
var EndpointSteps = newStepCatalog([]StepDescriptor{
	{Key: StepAWSEndpointDeployStart, Name: "Start endpoint deployment", UpdateName: "Start endpoint update", Meta: StepMeta{Group: StepGroupLifecycle, Order: 1, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 1}, {Sequence: StepSequenceHTTP, Position: 1}}},
	{Key: StepAWSEndpointVerifyService, Name: "Verify linked service", UpdateName: "Verify linked service", Meta: StepMeta{Group: "routing", Order: 1, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 2}, {Sequence: StepSequenceHTTP, Position: 2}}},
	{Key: StepAWSEndpointCertificateRequest, Name: "Request TLS certificate", Meta: StepMeta{Group: "tls", Order: 1, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 3}}},
	{Key: StepAWSEndpointCertificateWaitValidation, Name: "Wait for certificate DNS validation", Meta: StepMeta{Group: "tls", Order: 2, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 4}}},
	{Key: StepAWSEndpointListenerHTTPSEnsure, Name: "Configure HTTPS listener", Meta: StepMeta{Group: "tls", Order: 3, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 5}}},
	{Key: StepAWSEndpointListenerRuleCreate, Name: "Create ALB listener rule", UpdateName: "Update ALB listener rule", Meta: StepMeta{Group: "routing", Order: 2, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 6}, {Sequence: StepSequenceHTTP, Position: 3}}},
	{Key: StepAWSEndpointListenerRuleRetarget, Name: "Retarget ALB listener rule", UpdateName: "Retarget ALB listener rule", Meta: StepMeta{Group: "routing", Order: 3, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 7}, {Sequence: StepSequenceHTTP, Position: 4}}},
	{Key: StepAWSEndpointDNSVerify, Name: "Verify endpoint DNS", Meta: StepMeta{Group: "dns", Order: 1, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 8}}},
	{Key: StepAWSEndpointURLRecord, Name: "Record endpoint URL", UpdateName: "Record endpoint URL", Meta: StepMeta{Group: "routing", Order: 4, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 9}, {Sequence: StepSequenceHTTP, Position: 5}}},
	{Key: StepAWSEndpointDeployComplete, Name: "Complete endpoint deployment", UpdateName: "Complete endpoint update", Meta: StepMeta{Group: StepGroupLifecycle, Order: 999, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 10}, {Sequence: StepSequenceHTTP, Position: 6}}},
	{Key: StepAWSEndpointDeleteStart, Name: "Start endpoint deletion", Meta: StepMeta{Group: StepGroupLifecycle, Order: 1, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 1}}},
	{Key: StepAWSEndpointListenerRuleDelete, Name: "Delete ALB listener rule", Meta: StepMeta{Group: "routing", Order: 1, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 2}}},
	{Key: StepAWSEndpointCertificateRelease, Name: "Release TLS certificate if unused", Meta: StepMeta{Group: "tls", Order: 1, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 3}}},
	{Key: StepAWSEndpointDeleteComplete, Name: "Complete endpoint deletion", Meta: StepMeta{Group: StepGroupLifecycle, Order: 999, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 4}}},
})

var (
	AWSEndpointDeployStepOrder     = EndpointSteps.Order(StepSequenceDeploy)
	AWSEndpointHTTPDeployStepOrder = EndpointSteps.Order(StepSequenceHTTP)
	AWSEndpointDeleteStepOrder     = EndpointSteps.Order(StepSequenceDelete)
	EndpointStepMetadata           = EndpointSteps.Metadata()
	EndpointStepDisplayName        = EndpointSteps.Labels(false)
	EndpointStepUpdateDisplayName  = EndpointSteps.Labels(true)
)

// Resource keys for endpoint journal breadcrumbs.
const (
	ResourceKeyEndpointListenerRule = "aws.endpoint.listener_rule"
	ResourceKeyEndpointListener     = "aws.endpoint.listener"
	ResourceKeyEndpointTargetGroup  = "aws.endpoint.target_group"
	ResourceKeyEndpointCertificate  = "aws.endpoint.certificate"
)
