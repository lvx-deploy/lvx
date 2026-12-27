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

package preflight

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

// PreflightResult is one preflight check outcome.
type PreflightResult struct {
	Group   string `json:"group,omitempty"`
	Name    string `json:"name"`
	Status  string `json:"status"` // OK | WARN | FAIL | SKIP
	Detail  string `json:"detail,omitempty"`
	Fix     string `json:"fix,omitempty"`
	ErrCode string `json:"errCode,omitempty"`
}

type summary struct {
	Profile     string            `json:"profile,omitempty"`
	CredSource  string            `json:"credSource,omitempty"`
	Region      string            `json:"region"`
	Account     string            `json:"account"`
	CallerARN   string            `json:"callerArn"`
	Checks      []PreflightResult `json:"checks"`
	Overall     string            `json:"overall"` // READY | ISSUES
	FailedCount int               `json:"failedCount"`
	WarnCount   int               `json:"warnCount"`
}

// preflightContext carries deploy-aligned readiness context.
type preflightContext struct {
	ProjectID                   string
	AccountID                   string
	HasPendingDeployWork        bool
	NeedsModelStaging           bool
	ImagesToBuild               []plan.Image
	HasServiceDeployWork        bool
	StagingSubnetID             string
	DockerHubSecretARN          string
	DockerHubUsername           string
	DockerHubCredentialAction   common.Action
	HuggingFaceConfigured       bool
	HuggingFaceSecretARN        string
	HuggingFaceCredentialAction common.Action
	Binding                     cloudbootstrap.BootstrapBinding
	OperatorPrincipalARN        string
	PlanOperatorRoles           []string
	Region                      string
	NeedsEC2CapacityCheck       bool
	QuotaDemand                 ec2quota.DemandInput
	StagingProject              *types.Project
}

func awsPreflightRunner(
	ctx context.Context,
	cfg aws.Config,
	credSource, profile, region string,
	strict bool,
	pc preflightContext,
	deployIdentity cloudbootstrap.AWSIdentity,
	quotaReport ec2quota.Report,
	quotaErr error,
) (*summary, error) {
	if strings.TrimSpace(cfg.Region) == "" {
		return nil, errors.New("no AWS region resolved; set provider.aws.region in lvx-plan.yaml")
	}

	pc.AccountID = strings.TrimSpace(deployIdentity.AccountID)
	if pc.AccountID == "" {
		return nil, errors.New("deploy identity returned an empty account ID")
	}

	ec2c := ec2.NewFromConfig(cfg)
	ecrc := ecr.NewFromConfig(cfg)
	smC := secretsmanager.NewFromConfig(cfg)

	smVerify := func(ctx context.Context, arn string) error {
		_, err := smC.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{
			SecretId: aws.String(arn),
		})
		return err
	}

	deps := awsPreflightDeps{
		accountID: pc.AccountID,
		ec2c:      ec2c,
		ecrc:      ecrc,
		cfg:       cfg,
	}

	jobs := buildAWSPreflightJobs(pc, deps, smVerify)
	jobs = appendEC2CapacityJobs(jobs, pc, quotaReport, quotaErr)

	results := make([]PreflightResult, len(jobs))
	var wg sync.WaitGroup
	for i := range jobs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()

			result := jobs[i].fn(c)
			result.Group = jobs[i].group
			results[i] = result
		}(i)
	}
	wg.Wait()

	failCount := 0
	warnCount := 0
	for _, r := range results {
		switch r.Status {
		case "FAIL":
			failCount++
		case "WARN":
			warnCount++
		}
	}

	out := &summary{
		Profile:     profile,
		CredSource:  credSource,
		Region:      cfg.Region,
		Account:     pc.AccountID,
		CallerARN:   strings.TrimSpace(deployIdentity.CallerARN),
		Checks:      results,
		FailedCount: failCount,
		WarnCount:   warnCount,
		Overall:     "READY",
	}
	if failCount > 0 || (strict && warnCount > 0) {
		out.Overall = "ISSUES"
	}
	return out, nil
}
