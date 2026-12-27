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

package awsapierr

import (
	"errors"
	"strings"

	"github.com/aws/smithy-go"
)

// NotFound reports whether err is an AWS "not found" error by API code or message heuristic.
func NotFound(err error) bool {
	if err == nil {
		return false
	}

	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		code := strings.ToLower(apiErr.ErrorCode())
		if strings.Contains(code, "notfound") || strings.Contains(code, "not_found") {
			return true
		}
	}

	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not found") || strings.Contains(msg, "notfound") || strings.Contains(msg, "notfoundexception")
}

// DependencyInUse reports dependency / in-use style errors (broad EC2 delete semantics).
func DependencyInUse(err error) bool {
	if err == nil {
		return false
	}

	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		code := strings.ToLower(apiErr.ErrorCode())
		if strings.Contains(code, "dependencyviolation") ||
			strings.Contains(code, "invalidgroup.inuse") ||
			strings.Contains(code, "resourceinuse") {
			return true
		}
	}

	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "dependencyviolation") ||
		strings.Contains(msg, "dependent object") ||
		strings.Contains(msg, "in use")
}

// PermissionNotFound reports invalid permission / group not found revoke errors.
func PermissionNotFound(err error) bool {
	if err == nil {
		return false
	}

	if NotFound(err) {
		return true
	}

	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		code := strings.ToLower(apiErr.ErrorCode())
		if strings.Contains(code, "invalidpermission.notfound") || strings.Contains(code, "invalidgroup.notfound") {
			return true
		}
	}

	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "invalidpermission.notfound") || strings.Contains(msg, "invalidgroup.notfound")
}

// HasCode reports whether err carries the given AWS API error code (case-insensitive).
func HasCode(err error, code string) bool {
	if err == nil {
		return false
	}

	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		return strings.EqualFold(apiErr.ErrorCode(), code)
	}

	return strings.Contains(strings.ToLower(err.Error()), strings.ToLower(code))
}
