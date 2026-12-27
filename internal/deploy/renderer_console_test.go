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
	"context"
	"lvx-deploy/internal/deploy/deployment"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestImageConsoleLink_Watch(t *testing.T) {
	for _, tc := range []struct {
		name, region, ami                string
		verbose, dryRun, live, reconnect bool
		status                           state.ImageStatus
		buildStatus                      common.StagingTaskStatus
		want                             int
	}{
		{name: "success", verbose: true, region: "us-west-2", ami: "ami-123", status: state.ImageStatusReady, want: 1},
		{name: "live", verbose: true, live: true, region: "us-west-2", ami: "ami-123", status: state.ImageStatusReady, want: 1},
		{name: "resume", verbose: true, reconnect: true, region: "us-west-2", ami: "ami-123", status: state.ImageStatusReady, want: 1},
		{name: "normal", region: "us-west-2", ami: "ami-123", status: state.ImageStatusReady},
		{name: "dry-run", verbose: true, dryRun: true, region: "us-west-2", ami: "ami-123", status: state.ImageStatusReady},
		{name: "no-region", verbose: true, ami: "ami-123", status: state.ImageStatusReady},
		{name: "no-ami", verbose: true, region: "us-west-2", status: state.ImageStatusReady},
		{name: "failed-with-old-ami", verbose: true, region: "us-west-2", ami: "ami-old", status: state.ImageStatusError},
		{name: "running-with-old-ami", verbose: true, region: "us-west-2", ami: "ami-old", status: state.ImageStatusBuilding, buildStatus: common.StagingTaskStatusRunning},
		{name: "cancelled-with-old-ami", verbose: true, region: "us-west-2", ami: "ami-old", status: state.ImageStatusBuilding, buildStatus: common.StagingTaskStatusCancelled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, buf := testRenderer(false)
			r.WithVerbose(tc.verbose).WithAWSRegion(tc.region).WithLiveFooter(tc.live)
			r.SetDryRun(tc.dryRun)
			building := []plan.Image{{Component: plan.ComponentIDName("img-1", "tiny")}}
			images := []state.Image{{Component: state.ComponentIDName("img-1", "tiny"), Status: tc.status,
				Build: state.ImageBuild{Status: tc.buildStatus, Destination: state.ImageDestination{AMIID: tc.ami}},
			}}
			r.StartImageBuildWatch(tc.reconnect)
			if tc.status == state.ImageStatusReady && !tc.reconnect {
				initial := append([]state.Image(nil), images...)
				initial[0].Status = state.ImageStatusBuilding
				initial[0].Build.Status = common.StagingTaskStatusRunning
				r.UpdateImageBuildWatch(initial, building, nil)
			}
			r.UpdateImageBuildWatch(images, building, nil)
			r.UpdateImageBuildWatch(images, building, nil)
			r.EndStagingWatch()
			out := buf.String()
			if got := strings.Count(out, "Image in AWS:"); got != tc.want {
				t.Fatalf("got %d image links, want %d:\n%s", got, tc.want, out)
			}
			if tc.want > 0 {
				lines := strings.Split(out, "\n")
				for i, line := range lines {
					if strings.Contains(line, "Image in AWS:") && (i == 0 || !strings.Contains(lines[i-1], "Completed image build: tiny (img-1)")) {
						t.Fatalf("link must immediately follow image success:\n%s", out)
					}
				}
			}
		})
	}
}

func TestImageConsoleLink_LateMetadataAndWatchRestart(t *testing.T) {
	r, buf := testRenderer(false)
	r.WithVerbose(true).WithAWSRegion("us-west-2").WithLiveFooter(false)
	building := []plan.Image{{Component: plan.ComponentIDName("img-1", "tiny")}}
	images := []state.Image{{Component: state.ComponentIDName("img-1", "tiny"), Status: state.ImageStatusReady}}
	r.StartImageBuildWatch(false)
	r.UpdateImageBuildWatch(images, building, nil)
	images[0].Build.Destination.AMIID = "ami-123"
	r.UpdateImageBuildWatch(images, building, nil)
	r.EndStagingWatch()
	r.StartImageBuildWatch(true)
	r.UpdateImageBuildWatch(images, building, nil)
	r.EndStagingWatch()
	if got := strings.Count(buf.String(), "Image in AWS:"); got != 1 {
		t.Fatalf("late metadata and watch restart must emit one link, got %d:\n%s", got, buf.String())
	}
	images[0].Build.Destination.AMIID = "ami-rebuilt"
	r.UpdateImageBuildWatch(images, building, nil)
	if !strings.Contains(buf.String(), "imageId=ami-rebuilt") {
		t.Fatal("a rebuilt image must link to its new AMI")
	}
}

func TestWatchImageBuilds_AlreadyTerminalConsoleLinks(t *testing.T) {
	for _, tc := range []struct{ verbose, mixed bool }{{false, true}, {true, true}, {true, false}} {
		r, buf := testRenderer(false)
		r.WithVerbose(tc.verbose).WithAWSRegion("us-west-2").WithLiveFooter(false)
		r.WithClock(func() time.Time { return time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC) })
		building := []plan.Image{
			{Component: plan.ComponentIDName("img-1", "tiny")},
			{Component: plan.ComponentIDName("img-2", "other")},
			{Component: plan.ComponentIDName("img-failed", "failed")},
		}
		o := &Orchestrator{renderer: r, ResumeMode: true,
			ExecutionPlan: &planner.ExecutionPlan{Diff: &planner.DiffResult{Images: planner.ImageDiff{ToBuild: building}}},
			StateProject: testObserved(&types.Project{Assets: types.ProjectAssets{StateImages: []state.Image{
				{Component: state.ComponentIDName("img-1", "tiny"), Status: state.ImageStatusReady, Build: state.ImageBuild{Destination: state.ImageDestination{AMIID: "ami-123"}}},
				{Component: state.ComponentIDName("img-2", "other"), Status: state.ImageStatusReady, Build: state.ImageBuild{Destination: state.ImageDestination{AMIID: "ami-456"}}},
				{Component: state.ComponentIDName("img-failed", "failed"), Status: state.ImageStatusError, Build: state.ImageBuild{Destination: state.ImageDestination{AMIID: "ami-old"}}},
				{Component: state.ComponentIDName("img-unrelated", "unrelated"), Status: state.ImageStatusReady, Build: state.ImageBuild{Destination: state.ImageDestination{AMIID: "ami-unrelated"}}},
			}}})}
		attachTestWorkspace(o, nil)
		// No provider is needed: all builds finished before entering the watch.
		// Ready images have left the pending list; the confirmed plan still
		// identifies them as builds completed during this invocation.
		pending := building[2:]
		if !tc.mixed {
			o.ExecutionPlan.Diff.Images.ToBuild = building[:2]
			pending = nil
		}
		result, err := o.watchImageBuilds(context.Background(), nil, "", "", "", pending)
		if err != nil {
			t.Fatal(err)
		}
		if tc.mixed && result.Outcome != imageBuildWatchPartiallyFailed {
			t.Fatalf("outcome=%q want %q", result.Outcome, imageBuildWatchPartiallyFailed)
		}
		want := 0
		if tc.verbose {
			want = 2
		}
		if got := strings.Count(buf.String(), "Image in AWS:"); got != want {
			t.Fatalf("got %d terminal image links, want %d:\n%s", got, want, buf.String())
		}
		if strings.Contains(buf.String(), "imageId=ami-old") || strings.Contains(buf.String(), "ami-unrelated") {
			t.Fatalf("failed/unrelated images must not get console links:\n%s", buf.String())
		}
		if tc.verbose && tc.mixed {
			clioutput.AssertGolden(t, "deploy_image_console_terminal", buf.String())
		}
	}
}

func TestImageConsoleLink_NoOp(t *testing.T) {
	r, buf := testRenderer(false)
	r.WithVerbose(true).WithAWSRegion("us-west-2")
	images := []state.Image{{Component: state.ComponentID("img-existing"), Status: state.ImageStatusReady,
		Build: state.ImageBuild{Destination: state.ImageDestination{AMIID: "ami-existing"}},
	}}
	r.OnImageBuildsAlreadyComplete(images, nil, nil)
	if buf.Len() != 0 {
		t.Fatalf("no current build operations must not produce completion output:\n%s", buf.String())
	}
}

func TestDeployImageBuildWatch_CompletedBeforeCollection(t *testing.T) {
	r, buf := testRenderer(false)
	r.WithVerbose(true).WithAWSRegion("us-west-2").WithLiveFooter(false)
	img := plan.Image{Component: plan.ComponentIDName("img-1", "tiny"), ModelID: "mdl-1",
		Resolved: &plan.ImageResolution{Fingerprint: "fp", Runtime: plan.ImageRuntimeSnapshot{Digest: "sha256:runtime"}},
	}
	rec := &inflightPollRecorder{}
	o := &Orchestrator{
		renderer: r, Providers: map[common.Provider]CloudProvider{common.ProviderAWS: rec},
		Project: &types.Project{Assets: types.ProjectAssets{Images: []plan.Image{img}},
			Network: &types.Network{Plan: types.NetworkConfig{Foundation: types.NetworkFoundationConfig{Enabled: true, CIDR: "10.0.0.0/16"}}}},
		StateProject: testObserved(&types.Project{StateProvider: state.ProjectProvider{AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "bucket"}}},
			Assets: types.ProjectAssets{StateModels: []state.Model{{Component: state.ComponentID("mdl-1"), Status: state.ModelStatusReady}}, StateImages: []state.Image{{Component: state.ComponentID("img-1"), Status: state.ImageStatusReady,
				Build: state.ImageBuild{Destination: state.ImageDestination{AMIID: "ami-123", Fingerprint: "fp"}}}}}}),
		ExecutionPlan: &planner.ExecutionPlan{Diff: &planner.DiffResult{Images: planner.ImageDiff{ToBuild: []plan.Image{img}}}},
	}
	attachTestWorkspace(o, nil)
	result, err := o.deployImageBuildWatch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != imageBuildWatchSucceeded {
		t.Fatalf("outcome=%q want %q", result.Outcome, imageBuildWatchSucceeded)
	}
	if rec.imageBuildCalls != 0 || strings.Count(buf.String(), "Image in AWS:") != 1 {
		t.Fatalf("completed build must get one link without polling (calls=%d):\n%s", rec.imageBuildCalls, buf.String())
	}
}

func TestVerboseConsoleLinks_CombinedOutput(t *testing.T) {
	for _, live := range []bool{false, true} {
		r, buf := testRenderer(live)
		r.WithVerbose(true).WithAWSRegion("us-west-2").WithInteractive(false).WithLiveFooter(live)
		fixed := time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC)
		r.WithClock(func() time.Time { return fixed })
		building := []plan.Image{
			{Component: plan.ComponentIDName("img-1", "tiny")},
			{Component: plan.ComponentIDName("img-2", "other")},
		}
		images := []state.Image{
			{Component: state.ComponentID("img-1"), Status: state.ImageStatusBuilding, Build: state.ImageBuild{
				Status: common.StagingTaskStatusRunning,
				Worker: &common.StagingWorkerSnapshot{InstanceID: "i-first", Status: common.StagingWorkerStatusRunning, LogGroupName: defaults.CloudWatchImageBuildLogGroup("prj-1")},
			}},
			{Component: state.ComponentID("img-2"), Status: state.ImageStatusBuilding, Build: state.ImageBuild{
				Status: common.StagingTaskStatusRunning,
				Worker: &common.StagingWorkerSnapshot{InstanceID: "i-second", Status: common.StagingWorkerStatusRunning, LogGroupName: defaults.CloudWatchImageBuildLogGroup("prj-1")},
			}},
		}
		r.Header()
		r.StartImageBuildWatch(false)
		r.UpdateImageBuildWatch(images, building, nil)
		fixed = fixed.Add(time.Minute)
		for i, ami := range []string{"ami-first", "ami-second"} {
			images[i].Status = state.ImageStatusReady
			images[i].Build.Status = common.StagingTaskStatusSucceeded
			images[i].Build.Destination.AMIID = ami
		}
		r.UpdateImageBuildWatch(images, building, nil)
		r.UpdateImageBuildWatch(images, building, nil)
		r.EndStagingWatch()
		r.OnServiceDeployStart("api", "srv-1", common.ActionCreate)
		r.OnServiceDeploySuccess("api", deployment.ServiceDeploySuccessInfo{ServiceID: "srv-1", ASGName: "first-fleet"}, common.ActionCreate)
		r.OnServiceDeployStart("other", "srv-2", common.ActionUpdate)
		r.OnServiceDeploySuccess("other", deployment.ServiceDeploySuccessInfo{ServiceID: "srv-2", ASGName: "second-fleet"}, common.ActionUpdate)
		r.Footer(false)
		out := buf.String()
		for label, want := range map[string]int{"Build logs in AWS CloudWatch:": 1, "Image in AWS:": 2, "Service in AWS:": 2} {
			if got := strings.Count(out, label); got != want {
				t.Fatalf("got %d %q links, want %d:\n%s", got, label, want, out)
			}
		}
		lines := strings.Split(out, "\n")
		for i, line := range lines {
			if strings.Contains(line, "in AWS:") {
				if i == 0 || (!strings.Contains(lines[i-1], "Completed image build") && !strings.Contains(lines[i-1], "Service ")) {
					t.Fatalf("resource link separated from completion (live=%v):\n%s", live, out)
				}
			}
		}
		if !live {
			clioutput.AssertGolden(t, "deploy_console_links", out)
		}
	}
}
