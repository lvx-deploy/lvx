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
	"os"
	"path/filepath"
	"testing"
)

// registeredGoldenDocuments lists command-output fixtures that must obey AssertDocumentInvariants.
var registeredGoldenDocuments = []string{
	"cmd/preflight/testdata/ready.golden",
	"cmd/preflight/testdata/not_ready.golden",
	"cmd/preflight/testdata/issues_with_fixes.golden",
	"cmd/preflight/testdata/grouped_failure.golden",
	"cmd/staging/testdata/staging_empty.golden",
	"cmd/staging/testdata/staging_active.golden",
	"cmd/staging/testdata/image_build_failed.golden",
	"cmd/staging/testdata/image_build_failed_verbose.golden",
	"internal/deploy/render/testdata/image_build_failed.golden",
	"cmd/staging/testdata/cancel_partial.golden",
	"internal/deploy/render/testdata/deploy_session_start.golden",
	"internal/deploy/render/testdata/deploy_network_edge_phase.golden",
	"internal/deploycommand/testdata/deploy_resume_document.golden",
	"internal/deploycommand/testdata/deploy_session_blocked.golden",
	"cmd/project/audit/testdata/clean.golden",
	"cmd/project/audit/testdata/next_steps_multi.golden",
	"internal/orphan/report/testdata/prune_clean.golden",
	"internal/orphan/report/testdata/prune_orphans_preview.golden",
	"internal/plan/testdata/format_empty.golden",
	"internal/plan/testdata/format_pending_deploy_hint.golden",
	"internal/plan/testdata/format_order_of_ops_default.golden",
	"internal/plan/testdata/format_order_of_ops_verbose.golden",
	"internal/plan/testdata/format_warnings.golden",
	"internal/plan/testdata/format_resume_state.golden",
	"internal/plan/testdata/format_notes_pending.golden",
	"internal/plan/testdata/format_deploy_preview_header.golden",
	"internal/cloudbootstrap/testdata/bootstrap_success_result.golden",
	"internal/cloudbootstrap/testdata/credential_resolution_failure.golden",
	"internal/cloudbootstrap/testdata/bootstrap_operator_role_failure.golden",
	"internal/cloudbootstrap/testdata/aws_region_failure.golden",
	"internal/project/testdata/delete_blocked.golden",
	"internal/project/testdata/cascade_preview.golden",
	"internal/cloudbootstrap/testdata/guard_not_bootstrapped.golden",
	"internal/cloudbootstrap/testdata/guard_account_mismatch.golden",
	"internal/cloudbootstrap/testdata/bootstrap_progress_steps.golden",
	"internal/cloudbootstrap/testdata/bootstrap_progress_stream_tail.golden",
	"internal/orphan/report/testdata/prune_deletion_stream.golden",
	"cmd/project/prune/testdata/prune_next_steps.golden",
	"internal/orphan/report/testdata/audit_orphans_found.golden",
	"internal/orphan/report/testdata/audit_orphans_stale_journal.golden",
	"internal/plan/testdata/format_resume_state_image_build_failed.golden",
	"internal/plan/testdata/format_resume_state_image_build_in_progress.golden",
	"internal/plan/testdata/format_resume_state_service_create_failed.golden",
	"internal/plan/testdata/format_resume_state_network_edge_delete_failed.golden",
	"internal/plan/testdata/format_resume_state_endpoint_waiting_endpoint_dns.golden",
	"internal/plan/testdata/format_resume_state_endpoint_failed.golden",
	"internal/plan/testdata/format_order_of_ops_staging_worker.golden",
	"internal/plan/testdata/format_order_of_ops_staging_worker_verbose.golden",
	"internal/clioutput/testdata/plan_mutation_add_model.golden",
	"internal/clioutput/testdata/plan_mutation_edit_service_scaling.golden",
	"internal/clioutput/testdata/plan_mutation_soft_delete.golden",
	"internal/clioutput/testdata/plan_mutation_key_rotate.golden",
}

func TestRegisteredGoldenDocuments_Invariants(t *testing.T) {
	root := moduleRoot(t)
	for _, rel := range registeredGoldenDocuments {
		t.Run(rel, func(t *testing.T) {
			path := filepath.Join(root, rel)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}
			AssertDocumentInvariants(t, rel, string(data))
		})
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}
