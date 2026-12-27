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

package clioutput

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func reportErrorTo(stdout, stderr *bytes.Buffer, err error) {
	ctx := WithPresenter(context.Background(), NewTestConsolePresenter(stdout, stderr))
	ReportError(ctx, err)
}

func TestReportError_PrintsPlainError(t *testing.T) {
	var buf bytes.Buffer
	reportErrorTo(&bytes.Buffer{}, &buf, errors.New("boom"))
	if got, want := buf.String(), "[✗] boom\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestReportError_MatchesCatalogErrorAfterOutput(t *testing.T) {
	var reportOut, reportErr bytes.Buffer
	reportP := NewTestConsolePresenter(&reportOut, &reportErr)
	_ = reportP.Write("done\n")
	ReportError(WithPresenter(context.Background(), reportP), errors.New("boom"))

	var msgOut, msgErr bytes.Buffer
	msgP := NewTestConsolePresenter(&msgOut, &msgErr)
	_ = msgP.Write("done\n")
	_ = msgP.Message(ErrorMessage("E", "T", "boom"))

	if reportErr.String() != msgErr.String() || reportErr.String() != "\n[✗] boom\n" {
		t.Fatalf("ReportError must match catalog error Message:\nreport %q\ncatalog %q", reportErr.String(), msgErr.String())
	}
}

func TestReportError_SkipsDisplayed(t *testing.T) {
	var buf bytes.Buffer
	reportErrorTo(&bytes.Buffer{}, &buf, Displayed(errors.New("already shown")))
	if buf.Len() != 0 {
		t.Fatalf("expected no output for DisplayedError, got %q", buf.String())
	}
}

func TestReportError_NilIsNoOp(t *testing.T) {
	var buf bytes.Buffer
	reportErrorTo(&bytes.Buffer{}, &buf, nil)
	if buf.Len() != 0 {
		t.Fatalf("expected no output for nil, got %q", buf.String())
	}
}

func TestDisplayed_WrapsOnce(t *testing.T) {
	inner := errors.New("x")
	once := Displayed(inner)
	twice := Displayed(once)

	var d1, d2 *DisplayedError
	if !errors.As(once, &d1) {
		t.Fatal("expected DisplayedError")
	}
	if !errors.As(twice, &d2) {
		t.Fatal("expected DisplayedError on second wrap")
	}
	if twice != once {
		t.Fatal("Displayed should not double-wrap")
	}
	if !errors.Is(once, inner) {
		t.Fatal("Displayed should unwrap to inner error")
	}
}

func TestDisplayValidationErrors_ReturnsDisplayed(t *testing.T) {
	err := DisplayValidationErrors(context.Background(), []string{"bad flag"})
	if err == nil {
		t.Fatal("expected error")
	}
	var displayed *DisplayedError
	if !errors.As(err, &displayed) {
		t.Fatalf("expected DisplayedError, got %T: %v", err, err)
	}
	if DisplayValidationErrors(context.Background(), nil) != nil {
		t.Fatal("empty msgs should return nil")
	}
}
