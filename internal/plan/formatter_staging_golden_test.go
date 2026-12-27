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

package plan

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/staginginstance"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

func TestFormatOrderOfOpsStagingWorkerGolden(t *testing.T) {
	mdl := plantypes.Model{
		Component: plantypes.Component{ID: "mdl-bp9pptd3", Name: "weights", OnDeploy: common.ActionStaging},
		Ref:       "org/demo-model",
	}
	f := stagingQueueFormatter(mdl)
	got := f.Format()
	clioutput.AssertDocumentInvariants(t, "format_order_of_ops_staging_worker", got)
	clioutput.AssertGolden(t, "format_order_of_ops_staging_worker", got)
}

func TestFormatOrderOfOpsStagingWorkerVerboseGolden(t *testing.T) {
	mdl := plantypes.Model{
		Component: plantypes.Component{ID: "mdl-bp9pptd3", Name: "weights", OnDeploy: common.ActionStaging},
		Ref:       "org/demo-model",
	}
	f := stagingQueueFormatter(mdl)
	f.verbose = true
	got := f.Format()
	clioutput.AssertDocumentInvariants(t, "format_order_of_ops_staging_worker_verbose", got)
	clioutput.AssertGolden(t, "format_order_of_ops_staging_worker_verbose", got)
}

func stagingQueueFormatter(mdl plantypes.Model) *Formatter {
	return &Formatter{
		diff: stagingQueueDiff(mdl),
		operations: []planner.Operation{
			{
				Number:        1,
				Total:         2,
				Action:        common.ActionStaging,
				ComponentType: common.ComponentKindModel,
				ComponentID:   mdl.ID,
				ComponentName: mdl.Name,
				Component:     mdl,
			},
			{
				Number:        2,
				Total:         2,
				Action:        common.ActionStaging,
				ComponentType: common.ComponentKindStagingWorker,
				ComponentID:   planner.ModelStagingWorkerComponentID,
				ComponentName: "Model staging worker",
			},
		},
		sty: stylesForGolden(),
	}
}

func TestStagingPreviewShowsDiscoveredTypeAndAcceptance(t *testing.T) {
	mdl := plantypes.Model{Component: plantypes.Component{ID: "mdl-test", Name: "weights", OnDeploy: common.ActionStaging}, Ref: "org/demo"}
	f := stagingQueueFormatter(mdl)
	selection := staginginstance.Discovery{Candidate: staginginstance.Candidate{InstanceType: "c6i.2xlarge", VCPUs: 8, MemoryMiB: 16384, NetworkBaselineGbps: 2, EBSBaselineMbps: 1000}, ZonesChecked: true}
	f.WithReconcileNotes([]string{selection.Note()}, nil)
	got := f.Format()
	for _, want := range []string{"c6i.2xlarge", "8 vCPUs", "pricing is not checked", "--accept-staging-type c6i.2xlarge"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in preview:\n%s", want, got)
		}
	}
}
