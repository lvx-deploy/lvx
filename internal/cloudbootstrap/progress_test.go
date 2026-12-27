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
	"bytes"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

func TestProgress_StepLines(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	fixed := time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)
	sty := styles.New(false)
	p := NewProgressWithWriter(&buf, sty)
	p.clock = func() time.Time { return fixed }

	WriteBootstrapCommandHeaderToWriter(&buf, sty, SessionFailureContext{
		ProjectName: "demo",
		ProjectID:   "prj-test1234",
		Region:      "us-west-2",
		Account:     "111122223333",
	})
	p.Begin("demo", "prj-test1234", "us-west-2", "111122223333")
	p.Section("Account access")
	p.Section("Provisioning bootstrap IAM")
	p.StepRunning("Resolve AWS credentials")
	p.clock = func() time.Time { return fixed.Add(2 * time.Second) }
	p.StepSuccess("Resolve AWS credentials")

	out := buf.String()
	if !strings.Contains(out, "Cloud Bootstrap") {
		t.Fatalf("expected header, got:\n%s", out)
	}
	if !strings.Contains(out, "AWS us-west-2 (111122223333)") {
		t.Fatalf("expected account in header, got:\n%s", out)
	}
	if !strings.Contains(out, "Account access") {
		t.Fatalf("expected account access section, got:\n%s", out)
	}
	if !strings.Contains(out, "Resolving AWS credentials"+clioutput.ProgressEllipsis) {
		t.Fatalf("expected running line, got:\n%s", out)
	}
	if strings.Contains(out, "[✓] Resolving AWS credentials") {
		t.Fatalf("fast step should omit success line, got:\n%s", out)
	}
}

func TestProgress_StepLinesGolden(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	fixed := time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)
	sty := styles.New(false)
	p := NewProgressWithWriter(&buf, sty)
	p.clock = func() time.Time { return fixed }

	WriteBootstrapCommandHeaderToWriter(&buf, sty, SessionFailureContext{
		ProjectName: "demo",
		ProjectID:   "prj-test1234",
		Region:      "us-west-2",
		Account:     "111122223333",
	})
	p.Begin("demo", "prj-test1234", "us-west-2", "111122223333")
	p.Section("Account access")
	p.StepRunning("Resolve AWS credentials")
	p.clock = func() time.Time { return fixed.Add(2 * time.Second) }
	p.StepSuccess("Resolve AWS credentials")

	clioutput.AssertGolden(t, "bootstrap_progress_steps", buf.String())
}

func TestProgress_NilSafe(t *testing.T) {
	t.Parallel()

	var p *Progress
	p.Begin("demo", "prj-test1234", "us-west-2", "111")
	p.StepRunning("test")
	p.StepSuccess("test")
	p.StepDetail("detail")
}
