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
	"fmt"
	"strings"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	acmtypes "github.com/aws/aws-sdk-go-v2/service/acm/types"
)

func (d *Deployer) requestCertificate(ctx context.Context) error {
	hostname := d.state.Hostname
	if hostname == "" {
		return fmt.Errorf("hostname is required to request a certificate")
	}

	client, err := d.newACMClientForRegion()
	if err != nil {
		return err
	}
	return d.ensureCertificateWithClient(ctx, client, hostname)
}

func (d *Deployer) ensureCertificateWithClient(ctx context.Context, client acmAPI, hostname string) error {
	if existing, ok := d.findNetworkCertificate(hostname); ok && existing.ARN != "" {
		return d.refreshCertificate(ctx, client, existing.ARN, hostname)
	}
	if d.state.CertificateARN != "" {
		return d.refreshCertificate(ctx, client, d.state.CertificateARN, hostname)
	}

	tags := d.networkTagMap("certificate")
	tags[awstags.Key("hostname")] = hostname

	out, err := client.RequestCertificate(ctx, &acm.RequestCertificateInput{
		DomainName:       aws.String(hostname),
		ValidationMethod: acmtypes.ValidationMethodDns,
		Tags:             awstags.ToACMTags(tags),
	})
	if err != nil {
		return fmt.Errorf("failed to request ACM certificate for %s: %w", hostname, err)
	}
	if out.CertificateArn == nil || *out.CertificateArn == "" {
		return fmt.Errorf("ACM RequestCertificate returned empty ARN for %s", hostname)
	}

	return d.refreshCertificate(ctx, client, *out.CertificateArn, hostname)
}

func (d *Deployer) waitCertificateValidation(ctx context.Context) error {
	hostname := d.state.Hostname
	if hostname == "" {
		return fmt.Errorf("hostname is required to wait for certificate validation")
	}
	client, err := d.newACMClientForRegion()
	if err != nil {
		return err
	}

	arn := d.state.CertificateARN
	if arn == "" {
		if existing, ok := d.findNetworkCertificate(hostname); ok {
			arn = existing.ARN
		}
	}
	if arn == "" {
		return fmt.Errorf("certificate ARN is required before waiting for validation")
	}

	if err := d.pollCertificateForValidationRecord(ctx, client, arn, hostname); err != nil {
		return err
	}

	switch strings.ToUpper(d.state.CertificateStatus) {
	case string(acmtypes.CertificateStatusIssued):
		d.state.WaitingOn = ""
		d.state.DNSInstructions = nil
		return nil
	case string(acmtypes.CertificateStatusFailed), string(acmtypes.CertificateStatusValidationTimedOut), string(acmtypes.CertificateStatusRevoked):
		return fmt.Errorf("ACM certificate for %s is %s", hostname, d.state.CertificateStatus)
	default:
		d.state.WaitingOn = state.EndpointWaitingOnDNSValidation
		d.state.DNSInstructions = d.dnsValidationInstructions()
		return &deploymeta.EndpointWaiting{
			WaitingOn: state.EndpointWaitingOnDNSValidation,
			Message:   "waiting for ACM DNS validation",
		}
	}
}

func (d *Deployer) refreshCertificate(ctx context.Context, client acmAPI, arn, hostname string) error {
	out, err := client.DescribeCertificate(ctx, &acm.DescribeCertificateInput{
		CertificateArn: aws.String(arn),
	})
	if err != nil {
		return fmt.Errorf("failed to describe ACM certificate %s: %w", arn, err)
	}
	if out.Certificate == nil {
		return fmt.Errorf("ACM DescribeCertificate returned empty certificate for %s", arn)
	}

	cert := out.Certificate
	status := string(cert.Status)
	d.state.CertificateARN = arn
	d.state.CertificateStatus = status

	recordName, recordValue, recordType := validationCNAME(cert)
	recordName = deploymeta.NormalizeDNSRecordField(recordName)
	recordValue = deploymeta.NormalizeDNSRecordField(recordValue)
	stored := types.NetworkStateAWSCertificate{
		Hostname:              hostname,
		ARN:                   arn,
		Status:                status,
		ValidationRecordName:  recordName,
		ValidationRecordValue: recordValue,
		ValidationRecordType:  recordType,
	}
	d.upsertNetworkCertificate(stored)

	if status != string(acmtypes.CertificateStatusIssued) {
		if recordName != "" && recordValue != "" {
			d.state.DNSInstructions = &deploymeta.EndpointDNSInstructions{
				Kind:        string(state.EndpointWaitingOnDNSValidation),
				Hostname:    hostname,
				RecordType:  recordType,
				RecordName:  recordName,
				RecordValue: recordValue,
				Message:     "Create this CNAME record so ACM can validate domain ownership",
			}
		} else {
			d.state.DNSInstructions = nil
		}
	}
	return nil
}

func validationCNAME(cert *acmtypes.CertificateDetail) (name, value, typ string) {
	if cert == nil {
		return "", "", "CNAME"
	}
	for _, opt := range cert.DomainValidationOptions {
		if opt.ResourceRecord == nil {
			continue
		}
		rr := opt.ResourceRecord
		n := aws.ToString(rr.Name)
		v := aws.ToString(rr.Value)
		t := string(rr.Type)
		if t == "" {
			t = "CNAME"
		}
		if n != "" && v != "" {
			return n, v, t
		}
	}
	return "", "", "CNAME"
}

func (d *Deployer) dnsValidationInstructions() *deploymeta.EndpointDNSInstructions {
	if deploymeta.DNSInstructionsComplete(d.state.DNSInstructions) {
		return d.state.DNSInstructions
	}
	if c, ok := d.findNetworkCertificate(d.state.Hostname); ok {
		name := deploymeta.NormalizeDNSRecordField(c.ValidationRecordName)
		value := deploymeta.NormalizeDNSRecordField(c.ValidationRecordValue)
		recordType := c.ValidationRecordType
		if recordType == "" {
			recordType = "CNAME"
		}
		if name != "" && value != "" {
			return &deploymeta.EndpointDNSInstructions{
				Kind:        string(state.EndpointWaitingOnDNSValidation),
				Hostname:    d.state.Hostname,
				RecordType:  recordType,
				RecordName:  name,
				RecordValue: value,
				Message:     "Create this CNAME record so ACM can validate domain ownership",
			}
		}
	}
	return &deploymeta.EndpointDNSInstructions{
		Kind:     string(state.EndpointWaitingOnDNSValidation),
		Hostname: d.state.Hostname,
		Message:  "ACM is still generating the DNS validation record. Wait about 30 seconds and run `lvx deploy` again.",
	}
}
