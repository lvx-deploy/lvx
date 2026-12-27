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

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

const awsRegionCheckName = "AWS Region"

// IsAWSRegionConfigurationError reports plan region or regional endpoint problems (not credentials).
func IsAWSRegionConfigurationError(err error) bool {
	if err == nil {
		return false
	}
	if isPlanRegionFormatError(err) || isMissingPlanRegionError(err) {
		return true
	}
	return isUnknownAWSRegionEndpointError(err)
}

func isPlanRegionFormatError(err error) bool {
	for err != nil {
		msg := err.Error()
		if strings.Contains(msg, "invalid AWS region") || strings.Contains(msg, "unrecognized AWS region") {
			return true
		}
		err = errors.Unwrap(err)
	}
	return false
}

func isMissingPlanRegionError(err error) bool {
	for err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "no aws region configured in plan") ||
			strings.Contains(lower, "no aws region resolved") {
			return true
		}
		err = errors.Unwrap(err)
	}
	return false
}

func isUnknownAWSRegionEndpointError(err error) bool {
	for err != nil {
		if isRegionalEndpointReachabilityError(err.Error()) {
			return true
		}
		err = errors.Unwrap(err)
	}
	return false
}

func isRegionalEndpointReachabilityError(msg string) bool {
	lower := strings.ToLower(msg)
	if strings.Contains(lower, "could not connect to the endpoint") ||
		strings.Contains(lower, "unable to resolve endpoint") ||
		strings.Contains(lower, "unknown endpoint") ||
		strings.Contains(lower, "not a valid region") {
		return true
	}
	if !strings.Contains(lower, "amazonaws.com") {
		return false
	}
	return strings.Contains(lower, "no such host") ||
		strings.Contains(lower, "nodename nor servname provided") ||
		strings.Contains(lower, "name or service not known") ||
		strings.Contains(lower, "request send failed")
}

// AWSRegionFailureDetail returns a short headline for region configuration errors.
func AWSRegionFailureDetail(ctx SessionFailureContext, err error) string {
	for _, msg := range unwrapErrorMessages(err) {
		if strings.Contains(msg, "invalid AWS region") || strings.Contains(msg, "unrecognized AWS region") {
			return strings.TrimSpace(msg)
		}
	}
	region := strings.TrimSpace(ctx.Region)
	if region != "" && isUnknownAWSRegionEndpointError(err) {
		return fmt.Sprintf("region %q is not a recognized AWS region", region)
	}
	for _, msg := range unwrapErrorMessages(err) {
		lower := strings.ToLower(msg)
		if strings.Contains(lower, "no aws region") {
			return strings.TrimSpace(msg)
		}
	}
	if region != "" {
		return fmt.Sprintf("region %q is not valid for AWS API calls", region)
	}
	return "AWS region is not configured or is invalid"
}

// FormatAWSRegionFailure renders the compact document-style region failure.
func FormatAWSRegionFailure(sty *styles.Styles, ctx SessionFailureContext, err error) string {
	detail := AWSRegionFailureDetail(ctx, err)
	fix := formatAWSRegionFix(ctx)

	doc := clioutput.NewDocument(sty)
	appendSessionFailureHeader(doc, sty, ctx)
	doc.AppendBlock(formatAWSRegionCheckLine(sty, detail))
	if strings.TrimSpace(fix) != "" {
		doc.FixesSection([]clioutput.FixEntry{{
			Name: awsRegionCheckName,
			Fix:  fix,
			Kind: clioutput.CheckboxFail,
		}})
	}
	if ctx.PreflightStyle {
		doc.ResultTerminal(clioutput.ErrorLine(sty, "NOT READY"), clioutput.PreflightResultCountsDetail(1, 0))
	} else {
		doc.ResultTerminal(clioutput.ErrorLine(sty, "FAILED"), "")
	}
	return doc.String()
}

func formatAWSRegionCheckLine(sty *styles.Styles, detail string) string {
	label := clioutput.StatusBadge(sty, "FAIL") + " "
	return fmt.Sprintf("%s%-26s %s", label, awsRegionCheckName, detail)
}

func formatAWSRegionFix(ctx SessionFailureContext) string {
	example := "us-west-2"
	editCmd := "`lvx project edit --region " + example + "`"
	if strings.EqualFold(ctx.Command, "Bootstrap") {
		editCmd = "`lvx project bootstrap` (region comes from lvx-plan.yaml)"
	}
	return fmt.Sprintf(
		"provider.aws.region must be a real AWS region (for example %s, eu-west-1).\n\n"+
			"Recommended fix:\n"+
			"  Set provider.aws.region in lvx-plan.yaml  →  %s\n\n"+
			"If this project is already bootstrapped, use the same region recorded in lvx-state.yaml,\n"+
			"or update the plan and run `lvx project bootstrap` again.",
		example, editCmd,
	)
}
