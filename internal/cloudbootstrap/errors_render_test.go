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
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

func TestWriteGuardFailure_NotBootstrapped(t *testing.T) {
	t.Parallel()

	p := clioutput.NewMockPresenter()
	sty := styles.New(false)
	err := errors.Join(ErrNotBootstrapped)

	if !WriteGuardFailure(p, sty, SessionFailureContext{}, err) {
		t.Fatal("expected handled")
	}
	out := strings.Join(p.Writes, "")
	for _, want := range []string{
		"Cloud provider account not bootstrapped",
		"lvx project bootstrap",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}

func TestWriteGuardFailure_NotBootstrappedPreflight(t *testing.T) {
	t.Parallel()

	p := clioutput.NewMockPresenter()
	sty := styles.New(false)
	ctx := SessionFailureContext{
		Command:        "Preflight",
		ProjectName:    "demo",
		ProjectID:      "prj-test",
		Region:         "us-west-2",
		PreflightStyle: true,
	}
	if !WriteGuardFailure(p, sty, ctx, ErrNotBootstrapped) {
		t.Fatal("expected handled")
	}
	out := strings.Join(p.Writes, "")
	for _, want := range []string{
		"LVX Deploy Preflight",
		"demo (prj-test) • AWS us-west-2",
		"NOT READY",
		"Cloud bootstrap",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}

func TestWriteGuardFailure_AccountMismatch(t *testing.T) {
	t.Parallel()

	p := clioutput.NewMockPresenter()
	sty := styles.New(false)
	err := &AccountMismatchError{
		ProjectAccount: "111122223333",
		CurrentAccount: "999988887777",
	}

	if !WriteGuardFailure(p, sty, SessionFailureContext{}, err) {
		t.Fatal("expected handled")
	}
	out := strings.Join(p.Writes, "")
	for _, want := range []string{
		"AWS account mismatch",
		"111122223333",
		"999988887777",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}

func TestWriteGuardFailure_RootCredentials(t *testing.T) {
	t.Parallel()

	p := clioutput.NewMockPresenter()
	sty := styles.New(false)

	if !WriteGuardFailure(p, sty, SessionFailureContext{}, ErrRootCredentials) {
		t.Fatal("expected handled")
	}
	msgs := p.GetMessages(clioutput.LevelError)
	if len(msgs) != 1 {
		t.Fatalf("messages = %d, want 1", len(msgs))
	}
	for _, want := range []string{
		"Root Credentials Not Allowed",
		"root user credentials cannot be used",
	} {
		if !strings.Contains(msgs[0].Title+msgs[0].Details, want) {
			t.Fatalf("message missing %q: title=%q details=%q", want, msgs[0].Title, msgs[0].Details)
		}
	}
}

func TestWriteGuardFailure_Unhandled(t *testing.T) {
	t.Parallel()

	p := clioutput.NewMockPresenter()
	sty := styles.New(false)
	if WriteGuardFailure(p, sty, SessionFailureContext{}, errors.New("some other error")) {
		t.Fatal("expected not handled")
	}
	if len(p.Writes) != 0 {
		t.Fatalf("expected empty output, got %q", strings.Join(p.Writes, ""))
	}
}
