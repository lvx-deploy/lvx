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

package state

import (
	"lvx-deploy/internal/types/common"
	"testing"
)

func TestImageCanRetune(t *testing.T) {
	failed := Image{Status: ImageStatusError, Build: ImageBuild{Status: common.StagingTaskStatusFailed}}
	if !failed.CanRetune() {
		t.Fatal("stopped failed build must allow tuning")
	}
	for _, change := range []func(*Image){
		func(i *Image) { i.Status = ImageStatusReady },
		func(i *Image) { i.Build.Status = common.StagingTaskStatusRunning },
		func(i *Image) {
			i.Build.Worker = &common.StagingWorkerSnapshot{InstanceID: "i-active", Status: common.StagingWorkerStatusRunning}
		},
		func(i *Image) { i.Build.Destination.AMIID = "ami-test" },
		func(i *Image) { i.Build.Destination.RootSnapshotIDs = []string{"snap-1"} },
		func(i *Image) { i.AWS = &ImageAWS{DeployJournal: &AWSDeployJournal{Operation: OperationDelete}} },
	} {
		si := failed
		change(&si)
		if si.CanRetune() {
			t.Fatalf("unsafe retry allowed: %+v", si)
		}
	}
}
