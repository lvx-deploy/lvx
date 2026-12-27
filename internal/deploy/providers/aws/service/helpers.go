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

package service

import (
	"context"
	"errors"
	"net"
	"strings"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"

	"github.com/aws/smithy-go"
)

// iamRoleName returns the canonical IAM role name for a service.
func iamRoleName(projectID, serviceID string) string {
	return defaults.ServiceAWSResourceName(projectID, serviceID)
}

// iamInstanceProfileName returns the canonical instance profile name for a service.
// IAM requires the instance profile to be a separate resource from the role.
func iamInstanceProfileName(projectID, serviceID string) string {
	return defaults.ServiceAWSResourceName(projectID, serviceID)
}

// isNotFoundError reports whether err is an AWS "not found" error,
// either by API error code or error message heuristic.
func isNotFoundError(err error) bool {
	if err == nil {
		return false
	}

	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		code := strings.ToLower(apiErr.ErrorCode())
		if strings.Contains(code, "notfound") || strings.Contains(code, "not_found") || strings.Contains(code, "nosuchentity") {
			return true
		}
	}

	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not found") ||
		strings.Contains(msg, "notfound") ||
		strings.Contains(msg, "notfoundexception") ||
		strings.Contains(msg, "nosuchentity")
}

// isDuplicateSecurityGroupError reports whether err is an AWS duplicate SG error.
func isDuplicateSecurityGroupError(err error) bool {
	if err == nil {
		return false
	}

	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		return strings.EqualFold(apiErr.ErrorCode(), "InvalidGroup.Duplicate")
	}

	return strings.Contains(strings.ToLower(err.Error()), "invalidgroup.duplicate")
}

// isDuplicatePermissionError reports whether err indicates a duplicate ingress/egress rule.
func isDuplicatePermissionError(err error) bool {
	if err == nil {
		return false
	}

	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		return strings.EqualFold(apiErr.ErrorCode(), "InvalidPermission.Duplicate")
	}

	return strings.Contains(strings.ToLower(err.Error()), "invalidpermission.duplicate")
}

// isInstanceProfilePropagationError reports whether an ASG create failure is
// likely caused by IAM eventual consistency for instance profiles.
func isInstanceProfilePropagationError(err error) bool {
	if err == nil {
		return false
	}

	if !awsapierr.HasCode(err, "ValidationError") {
		return false
	}

	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "iaminstanceprofile.name") ||
		(strings.Contains(msg, "launch template") && strings.Contains(msg, "instance profile") && strings.Contains(msg, "invalid"))
}

// isIAMProfilePropagationError reports whether a RunInstances failure is caused by
// EC2's IAM propagation cache not yet reflecting a newly created instance profile.
// EC2 returns InvalidParameterValue with a message containing "Invalid IAM Instance
// Profile name" during the propagation window (~5–30 s after profile creation).
func isIAMProfilePropagationError(err error) bool {
	if err == nil {
		return false
	}
	if !awsapierr.HasCode(err, "InvalidParameterValue") {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "invalid iam instance profile name") ||
		strings.Contains(msg, "iaminstanceprofile")
}

// isTransientAPIError reports whether err is likely a retryable network/client failure
// (timeouts, connection resets) rather than an AWS authorization or validation error.
func isTransientAPIError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "i/o timeout") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "tls handshake timeout") ||
		strings.Contains(msg, "exceeded maximum number of attempts") ||
		strings.Contains(msg, "request send failed") ||
		strings.Contains(msg, "statuscode: 0")
}

// isDependencyViolationError reports whether err is a DependencyViolation (resources still in use).
func isDependencyViolationError(err error) bool {
	if err == nil {
		return false
	}

	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		return strings.EqualFold(apiErr.ErrorCode(), "DependencyViolation")
	}

	return strings.Contains(strings.ToLower(err.Error()), "dependencyviolation")
}
