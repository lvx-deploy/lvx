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

package deploy

import (
	"bytes"
	"context"
	"io"
	"lvx-deploy/internal/deploy/render"
	"testing"
	"time"

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestWatchModelStagingQueue_UserCancelDetaches(t *testing.T) {
	origTTY := StdinIsTerminal
	StdinIsTerminal = func() bool { return false }
	defer func() { StdinIsTerminal = origTTY }()

	var buf bytes.Buffer
	r := render.NewRendererWithStyles(&buf, styles.New(false)).
		WithInteractive(false).
		WithLiveFooter(false)

	o := &Orchestrator{renderer: r}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	queue := &common.StagingQueue{
		Tasks: []common.StagingTask{{
			ModelID: "mdl-test1234",
			Status:  common.StagingTaskStatusRunning,
		}},
	}
	models := []plan.Model{{Component: plan.ComponentIDName("mdl-test1234", "test-model")}}

	failed, err := o.watchModelStagingQueue(ctx, stubCloudProvider{}, "bucket", "subnet-1", models, queue)
	if err != nil {
		t.Fatalf("detach via cancel: %v", err)
	}
	if failed != 0 {
		t.Fatalf("failed tasks = %d, want 0 after detach", failed)
	}
	if !r.DeployWatchDetached() {
		t.Fatal("expected deploy watch detached after user cancel")
	}
	if o.deployCtx(ctx).Err() != nil {
		t.Fatal("expected deploy context to continue after detach cancel")
	}
	out := buf.String()
	if !bytes.Contains([]byte(out), []byte("resume in-flight deployment watch")) {
		t.Fatalf("missing detach notice:\n%s", out)
	}
}

func TestWatchModelStagingQueue_NonUserCancelFails(t *testing.T) {
	origTTY := StdinIsTerminal
	StdinIsTerminal = func() bool { return false }
	defer func() { StdinIsTerminal = origTTY }()

	o := &Orchestrator{
		renderer: render.NewRendererWithStyles(io.Discard, styles.New(false)),
	}

	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()

	queue := &common.StagingQueue{
		Tasks: []common.StagingTask{{
			ModelID: "mdl-test1234",
			Status:  common.StagingTaskStatusRunning,
		}},
	}
	models := []plan.Model{{Component: plan.ComponentIDName("mdl-test1234", "test-model")}}

	_, err := o.watchModelStagingQueue(ctx, stubCloudProvider{}, "bucket", "subnet-1", models, queue)
	if err == nil {
		t.Fatal("expected error for expired context")
	}
}

func TestFinishAfterWatchDetachStopsLaterDeployPhases(t *testing.T) {
	var buf bytes.Buffer
	r := render.NewRendererWithStyles(&buf, styles.New(false)).WithLiveFooter(false)
	r.Header()
	o := &Orchestrator{renderer: r}

	if o.finishAfterWatchDetach() {
		t.Fatal("deploy without a detached watch must continue")
	}
	if !r.FooterActive() {
		t.Fatal("continuing deploy must keep the footer active")
	}

	r.EndStagingWatchAfterUserDetach()
	if !o.finishAfterWatchDetach() {
		t.Fatal("detached watch must stop later deploy phases")
	}
	if r.FooterActive() {
		t.Fatal("detached deploy must end the footer")
	}
	if bytes.Contains(buf.Bytes(), []byte("Deployment complete!")) {
		t.Fatalf("detached deploy must not claim completion:\n%s", buf.String())
	}
}
