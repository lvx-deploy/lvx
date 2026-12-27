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

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

// WriteGuardFailure renders known cloud guard errors. Returns true when handled.
func WriteGuardFailure(presenter clioutput.Presenter, sty *styles.Styles, ctx SessionFailureContext, err error) bool {
	if err == nil {
		return false
	}

	if ctx.PreflightStyle {
		if writePreflightGuardFailure(presenter, sty, ctx, err) {
			return true
		}
	}

	switch {
	case errors.Is(err, ErrRootCredentials):
		msg := clioutput.DefaultMessageRegistry.Get(clioutput.ErrorBootstrapRootCredentials)
		_ = presenter.Message(msg)
		return true
	case errors.Is(err, ErrNotBootstrapped):
		_ = clioutput.PresentBlock(presenter, FormatNotBootstrappedText(sty))
		return true
	case IsAccountMismatch(err):
		var mismatch *AccountMismatchError
		errors.As(err, &mismatch)
		_ = clioutput.PresentBlock(presenter, FormatAccountMismatchText(sty, mismatch.ProjectAccount, mismatch.CurrentAccount))
		return true
	case errors.Is(err, ErrAutomationRoleAssume):
		msg := clioutput.DefaultMessageRegistry.Get(clioutput.ErrorBootstrapAutomationRoleAssume, err.Error())
		_ = presenter.Message(msg)
		return true
	default:
		return false
	}
}

func writePreflightGuardFailure(presenter clioutput.Presenter, sty *styles.Styles, ctx SessionFailureContext, err error) bool {
	switch {
	case errors.Is(err, ErrRootCredentials):
		msg := clioutput.DefaultMessageRegistry.Get(clioutput.ErrorBootstrapRootCredentials)
		detail, fix := splitCatalogDetailFix(msg.Details)
		_ = clioutput.PresentBlock(presenter, formatPreflightGuardFailure(sty, ctx, "Identity", detail, fix))
		return true
	case errors.Is(err, ErrNotBootstrapped):
		detail := "This project is not bootstrapped to a cloud provider account yet"
		fix := "Run `lvx project bootstrap` to bind it to your cloud provider account before using cloud commands"
		_ = clioutput.PresentBlock(presenter, formatPreflightGuardFailure(sty, ctx, "Cloud bootstrap", detail, fix))
		return true
	case IsAccountMismatch(err):
		var mismatch *AccountMismatchError
		errors.As(err, &mismatch)
		if ctx.Account == "" {
			ctx.Account = mismatch.ProjectAccount
		}
		detail := fmt.Sprintf("Project account: %s; current account: %s", mismatch.ProjectAccount, mismatch.CurrentAccount)
		fix := "Authenticate to the project's AWS account and try again"
		_ = clioutput.PresentBlock(presenter, formatPreflightGuardFailure(sty, ctx, "Project account", detail, fix))
		return true
	case errors.Is(err, ErrAutomationRoleAssume):
		msg := clioutput.DefaultMessageRegistry.Get(clioutput.ErrorBootstrapAutomationRoleAssume, err.Error())
		detail, fix := splitCatalogDetailFix(msg.Details)
		_ = clioutput.PresentBlock(presenter, formatPreflightGuardFailure(sty, ctx, "Automation Role", detail, fix))
		return true
	default:
		return false
	}
}
