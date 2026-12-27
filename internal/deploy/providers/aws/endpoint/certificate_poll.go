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
	"strings"
	"time"

	deploymeta "lvx-deploy/internal/deploy/deployment"

	acmtypes "github.com/aws/aws-sdk-go-v2/service/acm/types"
)

const (
	validationRecordPollAttempts = 12
	validationRecordPollInterval = 5 * time.Second
)

func (d *Deployer) pollCertificateForValidationRecord(ctx context.Context, client acmAPI, arn, hostname string) error {
	sleep := d.validationRecordPollSleep
	if sleep == nil {
		sleep = validationRecordPollSleep
	}

	for attempt := 0; attempt < validationRecordPollAttempts; attempt++ {
		if err := d.refreshCertificate(ctx, client, arn, hostname); err != nil {
			return err
		}
		switch strings.ToUpper(d.state.CertificateStatus) {
		case string(acmtypes.CertificateStatusIssued):
			return nil
		case string(acmtypes.CertificateStatusFailed),
			string(acmtypes.CertificateStatusValidationTimedOut),
			string(acmtypes.CertificateStatusRevoked):
			return nil
		}
		if deploymeta.DNSInstructionsComplete(d.state.DNSInstructions) {
			return nil
		}
		if attempt+1 >= validationRecordPollAttempts {
			break
		}
		if err := sleep(ctx, validationRecordPollInterval); err != nil {
			return err
		}
	}
	return nil
}

func validationRecordPollSleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
