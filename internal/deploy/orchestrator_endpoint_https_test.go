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

package deploy

import (
	"lvx-deploy/internal/statejournal"
	"testing"

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// TestHTTPSWaitingStatePersistenceAcrossRetries starts with provider-selected
// outcomes and verifies only the orchestrator's disk-backed resume contract.
// Provider transition and instruction generation are covered by
// TestEnsureCertificate_ReusesPending,
// TestPollCertificateForValidationRecord_WaitsForCNAME, and
// TestVerifyEndpointDNS_SoftStop in internal/deploy/providers/aws/endpoint.
func TestHTTPSWaitingStatePersistenceAcrossRetries(t *testing.T) {
	t.Chdir(t.TempDir())

	const (
		projectID      = "prj-test1234"
		endpointID     = "ept-test1234"
		serviceID      = "srv-test1234"
		hostname       = "lvx-qual-test.lvxdeploy.com"
		albHostname    = "lvx-prj-test1234-edge-alb.us-west-2.elb.amazonaws.com"
		certificateARN = "arn:aws:acm:us-west-2:123456789012:certificate/test"
		listenerARN    = "arn:aws:elasticloadbalancing:us-west-2:123456789012:listener/app/test/1/2"
		ruleARN        = "arn:aws:elasticloadbalancing:us-west-2:123456789012:listener-rule/app/test/1/2/3"
		targetGroupARN = "arn:aws:elasticloadbalancing:us-west-2:123456789012:targetgroup/test/1"
	)

	repo := repository.New()
	if err := repo.WritePlan(plantypes.Project{
		ID:      projectID,
		Name:    "https-waiting-persistence",
		Network: plantypes.DefaultNetwork("", 0),
		Endpoints: []plantypes.Endpoint{{
			Component: plantypes.Component{
				ID:       endpointID,
				Name:     "qualified-https",
				OnDeploy: common.ActionCreate,
			},
			ServiceID:  serviceID,
			Hostname:   hostname,
			PathPrefix: "/https-qual",
		}},
	}); err != nil {
		t.Fatalf("write plan: %v", err)
	}
	if err := repo.WriteState(state.Project{ID: projectID, Name: "https-waiting-persistence"}); err != nil {
		t.Fatalf("write state: %v", err)
	}

	// The first provider outcome soft-stops for ACM validation. Persist the
	// resumable endpoint state without implying DNS instructions are serialized.
	orchestrator := readHTTPSWaitingPersistenceOrchestrator(t, repo)
	orchestrator.updateEndpointStateAfterWaiting(0, orchestrator.Project.Endpoints[0], &EndpointDeployment{
		EndpointID:     endpointID,
		Hostname:       hostname,
		CertificateARN: certificateARN,
		Status:         state.EndpointStatusWaiting,
		WaitingOn:      state.EndpointWaitingOnDNSValidation,
		CreatedAt:      "2026-10-31T10:00:00Z",
		UpdatedAt:      "2026-10-31T10:00:01Z",
	})
	if err := orchestrator.persistStateOnFailure(); err != nil {
		t.Fatalf("persist DNS_VALIDATION attempt: %v", err)
	}
	assertHTTPSWaitingAttemptPersisted(t, repo, state.EndpointWaitingOnDNSValidation, types.StepAWSEndpointCertificateWaitValidation, certificateARN, "", "", "")

	// The second provider outcome is applied after a disk reload and soft-stops
	// for endpoint DNS. Previously created resource identities must survive.
	orchestrator = readHTTPSWaitingPersistenceOrchestrator(t, repo)
	orchestrator.updateEndpointStateAfterWaiting(0, orchestrator.Project.Endpoints[0], &EndpointDeployment{
		EndpointID:      endpointID,
		URL:             "https://" + hostname + "/https-qual",
		Hostname:        hostname,
		TargetHostname:  albHostname,
		PathPrefix:      "/https-qual",
		TargetGroupARN:  targetGroupARN,
		CertificateARN:  certificateARN,
		ListenerARN:     listenerARN,
		ListenerRuleARN: ruleARN,
		Status:          state.EndpointStatusWaiting,
		WaitingOn:       state.EndpointWaitingOnEndpointDNS,
		CreatedAt:       "2026-10-31T10:00:00Z",
		UpdatedAt:       "2026-10-31T10:05:00Z",
	})
	if err := orchestrator.persistStateOnFailure(); err != nil {
		t.Fatalf("persist ENDPOINT_DNS attempt: %v", err)
	}
	assertHTTPSWaitingAttemptPersisted(t, repo, state.EndpointWaitingOnEndpointDNS, types.StepAWSEndpointDNSVerify, certificateARN, targetGroupARN, listenerARN, ruleARN)

	// The ACTIVE provider outcome is applied after another disk reload. The
	// successful save clears CREATE intent but retains the HTTPS routing IDs.
	orchestrator = readHTTPSWaitingPersistenceOrchestrator(t, repo)
	orchestrator.updateEndpointStateAfterDeploy(0, orchestrator.Project.Endpoints[0], &EndpointDeployment{
		EndpointID:      endpointID,
		URL:             "https://" + hostname + "/https-qual",
		Hostname:        hostname,
		TargetHostname:  albHostname,
		PathPrefix:      "/https-qual",
		TargetGroupARN:  targetGroupARN,
		CertificateARN:  certificateARN,
		ListenerARN:     listenerARN,
		ListenerRuleARN: ruleARN,
		Status:          state.EndpointStatusActive,
		CreatedAt:       "2026-10-31T10:00:00Z",
		UpdatedAt:       "2026-10-31T10:10:00Z",
	})
	if err := orchestrator.saveProjects(); err != nil {
		t.Fatalf("persist ACTIVE attempt: %v", err)
	}

	persistedPlan, err := repo.ReadPlan()
	if err != nil {
		t.Fatalf("read active plan: %v", err)
	}
	if got := persistedPlan.Endpoints[0].OnDeploy; got != "" {
		t.Fatalf("active endpoint on_deploy=%q, want cleared", got)
	}
	persistedState, err := repo.ReadState()
	if err != nil {
		t.Fatalf("read active state: %v", err)
	}
	endpoint := persistedState.Endpoints[0]
	if endpoint.Status != state.EndpointStatusActive || endpoint.WaitingOn != "" {
		t.Fatalf("active endpoint status=%q waiting_on=%q", endpoint.Status, endpoint.WaitingOn)
	}
	if endpoint.AWS == nil {
		t.Fatal("active endpoint AWS state is nil")
	}
	if got, want := endpoint.AWS.URL, "https://"+hostname+"/https-qual"; got != want {
		t.Fatalf("active endpoint URL=%q, want %q", got, want)
	}
	if endpoint.AWS.CertificateARN != certificateARN || endpoint.AWS.TargetGroupARN != targetGroupARN || endpoint.AWS.ListenerARN != listenerARN || endpoint.AWS.ListenerRuleARN != ruleARN {
		t.Fatalf("active HTTPS routing identities were not retained: %+v", endpoint.AWS)
	}
	if journal := endpoint.AWS.DeployJournal; journal == nil || journal.Status != state.StatusSuccess || !statejournal.IsCompact(journal) {
		t.Fatalf("active endpoint journal should be compact success: %+v", journal)
	}
}

func readHTTPSWaitingPersistenceOrchestrator(t *testing.T, repo *repository.ProjectRepository) *Orchestrator {
	t.Helper()
	planProject, err := repo.ReadPlan()
	if err != nil {
		t.Fatalf("read plan: %v", err)
	}
	stateProject, err := repo.ReadState()
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	orchestrator, err := NewOrchestrator(&planProject, &stateProject)
	if err != nil {
		t.Fatalf("new orchestrator: %v", err)
	}
	return orchestrator
}

func assertHTTPSWaitingAttemptPersisted(
	t *testing.T,
	repo *repository.ProjectRepository,
	waitingOn state.EndpointWaitingOn,
	waitingStep string,
	certificateARN string,
	targetGroupARN string,
	listenerARN string,
	ruleARN string,
) {
	t.Helper()
	persistedPlan, err := repo.ReadPlan()
	if err != nil {
		t.Fatalf("read waiting plan: %v", err)
	}
	if got := persistedPlan.Endpoints[0].OnDeploy; got != common.ActionCreate {
		t.Fatalf("waiting endpoint on_deploy=%q, want CREATE", got)
	}
	persistedState, err := repo.ReadState()
	if err != nil {
		t.Fatalf("read waiting state: %v", err)
	}
	endpoint := persistedState.Endpoints[0]
	if endpoint.Status != state.EndpointStatusWaiting || endpoint.WaitingOn != waitingOn {
		t.Fatalf("waiting endpoint status=%q waiting_on=%q, want WAITING/%s", endpoint.Status, endpoint.WaitingOn, waitingOn)
	}
	if endpoint.AWS == nil {
		t.Fatal("waiting endpoint AWS state is nil")
	}
	if endpoint.AWS.CertificateARN != certificateARN || endpoint.AWS.TargetGroupARN != targetGroupARN || endpoint.AWS.ListenerARN != listenerARN || endpoint.AWS.ListenerRuleARN != ruleARN {
		t.Fatalf("waiting HTTPS routing identities were not retained: %+v", endpoint.AWS)
	}
	if journal := endpoint.AWS.DeployJournal; journal == nil || journal.Status != state.StatusRunning || journal.CurrentStep != waitingStep {
		t.Fatalf("waiting endpoint journal=%+v, want running at %s", journal, waitingStep)
	}
}
