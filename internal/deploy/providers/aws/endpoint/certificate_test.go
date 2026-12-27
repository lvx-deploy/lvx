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
	"strings"
	"testing"
	"time"

	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	acmtypes "github.com/aws/aws-sdk-go-v2/service/acm/types"
)

type fakeACMClient struct {
	describeOut         *acm.DescribeCertificateOutput
	describeErr         error
	requestOut          *acm.RequestCertificateOutput
	requestErr          error
	requestN            int
	deleteN             int
	deleteErr           error
	deleteFailRemaining int
}

func (f *fakeACMClient) RequestCertificate(context.Context, *acm.RequestCertificateInput, ...func(*acm.Options)) (*acm.RequestCertificateOutput, error) {
	f.requestN++
	return f.requestOut, f.requestErr
}

func (f *fakeACMClient) DescribeCertificate(context.Context, *acm.DescribeCertificateInput, ...func(*acm.Options)) (*acm.DescribeCertificateOutput, error) {
	return f.describeOut, f.describeErr
}

func (f *fakeACMClient) DeleteCertificate(context.Context, *acm.DeleteCertificateInput, ...func(*acm.Options)) (*acm.DeleteCertificateOutput, error) {
	f.deleteN++
	if f.deleteErr != nil && f.deleteFailRemaining > 0 {
		f.deleteFailRemaining--
		return nil, f.deleteErr
	}
	return &acm.DeleteCertificateOutput{}, nil
}

func TestEnsureCertificate_ReusesPending(t *testing.T) {
	network := &types.Network{
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				Edge: &types.NetworkStateAWSEdge{
					Certificates: []types.NetworkStateAWSCertificate{{
						Hostname: "api.example.com",
						ARN:      "arn:cert:pending",
						Status:   "PENDING_VALIDATION",
					}},
				},
			},
		},
	}
	client := &fakeACMClient{
		describeOut: &acm.DescribeCertificateOutput{
			Certificate: &acmtypes.CertificateDetail{
				CertificateArn: aws.String("arn:cert:pending"),
				Status:         acmtypes.CertificateStatusPendingValidation,
				DomainValidationOptions: []acmtypes.DomainValidation{{
					ResourceRecord: &acmtypes.ResourceRecord{
						Name:  aws.String("_acm.api.example.com."),
						Value: aws.String("_validate.acm-validations.aws."),
						Type:  acmtypes.RecordTypeCname,
					},
				}},
			},
		},
	}
	d := &Deployer{
		provider:   fakeEndpointProvider{},
		networkRef: network,
		state:      &EndpointDeploymentState{Hostname: "api.example.com"},
	}
	if err := d.ensureCertificateWithClient(context.Background(), client, "api.example.com"); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if client.requestN != 0 {
		t.Fatalf("expected reuse, got RequestCertificate calls=%d", client.requestN)
	}
	if d.state.CertificateARN != "arn:cert:pending" {
		t.Fatalf("arn=%q", d.state.CertificateARN)
	}
	if d.state.DNSInstructions == nil || d.state.DNSInstructions.RecordName == "" {
		t.Fatal("expected validation CNAME instructions")
	}
	if strings.HasSuffix(d.state.DNSInstructions.RecordName, ".") {
		t.Fatalf("record name should omit trailing dot for display: %q", d.state.DNSInstructions.RecordName)
	}
}

func TestWaitCertificateValidation_SoftStop(t *testing.T) {
	network := &types.Network{
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				Edge: &types.NetworkStateAWSEdge{
					Certificates: []types.NetworkStateAWSCertificate{{
						Hostname: "api.example.com",
						ARN:      "arn:cert:pending",
					}},
				},
			},
		},
	}
	d := &Deployer{
		provider: fakeEndpointProvider{acm: &fakeACMClient{
			describeOut: &acm.DescribeCertificateOutput{
				Certificate: &acmtypes.CertificateDetail{
					CertificateArn: aws.String("arn:cert:pending"),
					Status:         acmtypes.CertificateStatusPendingValidation,
					DomainValidationOptions: []acmtypes.DomainValidation{{
						ResourceRecord: &acmtypes.ResourceRecord{
							Name:  aws.String("_acm.api.example.com."),
							Value: aws.String("_validate.acm-validations.aws."),
							Type:  acmtypes.RecordTypeCname,
						},
					}},
				},
			},
		}},
		networkRef: network,
		state: &EndpointDeploymentState{
			Hostname:       "api.example.com",
			CertificateARN: "arn:cert:pending",
		},
	}
	err := d.waitCertificateValidation(context.Background())
	var waiting *deploymeta.EndpointWaiting
	if !errors.As(err, &waiting) {
		t.Fatalf("expected EndpointWaiting, got %v", err)
	}
	if waiting.WaitingOn != state.EndpointWaitingOnDNSValidation {
		t.Fatalf("waiting_on=%q", waiting.WaitingOn)
	}
}

func TestWaitCertificateValidation_FailedHardError(t *testing.T) {
	network := &types.Network{
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{Edge: &types.NetworkStateAWSEdge{}},
		},
	}
	d := &Deployer{
		provider: fakeEndpointProvider{acm: &fakeACMClient{
			describeOut: &acm.DescribeCertificateOutput{
				Certificate: &acmtypes.CertificateDetail{
					CertificateArn: aws.String("arn:cert:failed"),
					Status:         acmtypes.CertificateStatusFailed,
				},
			},
		}},
		networkRef: network,
		state: &EndpointDeploymentState{
			Hostname:       "api.example.com",
			CertificateARN: "arn:cert:failed",
		},
	}
	err := d.waitCertificateValidation(context.Background())
	if err == nil {
		t.Fatal("expected hard error for FAILED cert")
	}
	var waiting *deploymeta.EndpointWaiting
	if errors.As(err, &waiting) {
		t.Fatal("FAILED must not soft-stop as WAITING")
	}
}

type pollingACMClient struct {
	fakeACMClient
	calls int
}

func (f *pollingACMClient) DescribeCertificate(context.Context, *acm.DescribeCertificateInput, ...func(*acm.Options)) (*acm.DescribeCertificateOutput, error) {
	f.calls++
	cert := &acmtypes.CertificateDetail{
		CertificateArn: aws.String("arn:cert:pending"),
		Status:         acmtypes.CertificateStatusPendingValidation,
	}
	if f.calls >= 2 {
		cert.DomainValidationOptions = []acmtypes.DomainValidation{{
			ResourceRecord: &acmtypes.ResourceRecord{
				Name:  aws.String("_acm.api.example.com."),
				Value: aws.String("_validate.acm-validations.aws."),
				Type:  acmtypes.RecordTypeCname,
			},
		}}
	}
	return &acm.DescribeCertificateOutput{Certificate: cert}, nil
}

func TestPollCertificateForValidationRecord_WaitsForCNAME(t *testing.T) {
	client := &pollingACMClient{}
	d := &Deployer{
		provider:                  fakeEndpointProvider{},
		state:                     &EndpointDeploymentState{Hostname: "api.example.com", CertificateARN: "arn:cert:pending"},
		validationRecordPollSleep: func(context.Context, time.Duration) error { return nil },
	}
	if err := d.pollCertificateForValidationRecord(context.Background(), client, "arn:cert:pending", "api.example.com"); err != nil {
		t.Fatalf("poll: %v", err)
	}
	if client.calls < 2 {
		t.Fatalf("expected poll retries, calls=%d", client.calls)
	}
	if !deploymeta.DNSInstructionsComplete(d.state.DNSInstructions) {
		t.Fatalf("instructions=%+v", d.state.DNSInstructions)
	}
	if d.state.DNSInstructions.RecordName != "_acm.api.example.com" {
		t.Fatalf("name=%q", d.state.DNSInstructions.RecordName)
	}
}
