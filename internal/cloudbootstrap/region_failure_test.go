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

package cloudbootstrap

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

func TestIsCredentialResolutionError_UnknownRegionEndpoint(t *testing.T) {
	t.Parallel()
	inner := errors.New(`operation error STS: GetCallerIdentity, request send failed, Post "https://sts.us-west-2222.amazonaws.com/": dial tcp: lookup sts.us-west-2222.amazonaws.com: no such host`)
	err := fmt.Errorf("sts:GetCallerIdentity failed: %w", inner)
	if IsCredentialResolutionError(err) {
		t.Fatal("unknown region endpoint should not be classified as credential resolution")
	}
	if !IsAWSRegionConfigurationError(err) {
		t.Fatal("expected AWS region configuration error")
	}
}

func TestWriteSessionFailure_UnknownRegionPreflight(t *testing.T) {
	t.Parallel()
	p := clioutput.NewMockPresenter()
	sty := styles.New(false)
	inner := errors.New(`operation error STS: GetCallerIdentity, request send failed, Post "https://sts.us-west-2222.amazonaws.com/": dial tcp: lookup sts.us-west-2222.amazonaws.com: no such host`)
	err := fmt.Errorf("sts:GetCallerIdentity failed: %w", inner)

	ctx := SessionFailureContext{
		Command:        "Preflight",
		PreflightStyle: true,
		ProjectName:    "lvx-test2",
		ProjectID:      "prj-vzfwgjd7",
		Region:         "us-west-2222",
		Profile:        "qualification-test",
	}
	if !WriteSessionFailure(p, sty, ctx, err) {
		t.Fatal("expected handled")
	}
	out := strings.Join(p.Writes, "")
	for _, want := range []string{
		"AWS Region",
		`region "us-west-2222" is not a recognized AWS region`,
		"lvx project edit --region us-west-2",
		"NOT READY",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
	for _, omit := range []string{"Credential Resolution", "aws sso login"} {
		if strings.Contains(out, omit) {
			t.Fatalf("output should not contain %q:\n%s", omit, out)
		}
	}
}

func TestWriteSessionFailure_InvalidRegionFormat(t *testing.T) {
	t.Parallel()
	p := clioutput.NewMockPresenter()
	sty := styles.New(false)
	err := fmt.Errorf(`invalid AWS region "not-a-region": must match format like us-east-1, eu-west-2, ap-southeast-1`)

	ctx := SessionFailureContext{
		Command:        "Preflight",
		PreflightStyle: true,
		ProjectName:    "demo",
		ProjectID:      "prj-test",
		Region:         "not-a-region",
	}
	if !WriteSessionFailure(p, sty, ctx, err) {
		t.Fatal("expected handled")
	}
	out := strings.Join(p.Writes, "")
	if !strings.Contains(out, "invalid AWS region") {
		t.Fatalf("expected format validation detail, got:\n%s", out)
	}
}

func TestFormatAWSRegionFailureGolden(t *testing.T) {
	sty := styles.New(false)
	inner := errors.New(`operation error STS: GetCallerIdentity, request send failed, Post "https://sts.us-west-2222.amazonaws.com/": dial tcp: lookup sts.us-west-2222.amazonaws.com: no such host`)
	err := fmt.Errorf("sts:GetCallerIdentity failed: %w", inner)
	ctx := SessionFailureContext{
		Command:        "Preflight",
		PreflightStyle: true,
		ProjectName:    "lvx-test2",
		ProjectID:      "prj-vzfwgjd7",
		Region:         "us-west-2222",
		Profile:        "qualification-test",
	}
	got := FormatAWSRegionFailure(sty, ctx, err)
	clioutput.AssertDocumentInvariants(t, "aws_region_failure", got)
	clioutput.AssertGolden(t, "aws_region_failure", got)
}
