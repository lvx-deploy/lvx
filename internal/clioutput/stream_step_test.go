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

import "testing"

func TestStepProgressOutcomeLabels(t *testing.T) {
	tests := []struct {
		label    string
		progress string
		outcome  string
	}{
		{"Update auto-scaling group capacity", "Updating auto-scaling group capacity…", "Updated auto-scaling group capacity"},
		{"Create VPC", "Creating VPC…", "Created VPC"},
		{"Attach Internet Gateway to VPC", "Attaching Internet Gateway to VPC…", "Attached Internet Gateway to VPC"},
		{"Associate route tables to subnets", "Associating route tables to subnets…", "Associated route tables to subnets"},
		{"Verify automation role assumption", "Verifying automation role assumption…", "Verified automation role assumption"},
		{"Resolve AWS credentials", "Resolving AWS credentials…", "Resolved AWS credentials"},
		{"Check bootstrap CloudFormation stack", "Checking bootstrap CloudFormation stack…", "Checked bootstrap CloudFormation stack"},
		{"Add tiny (mdl-1) to model staging queue", "Adding tiny (mdl-1) to model staging queue…", "Added tiny (mdl-1) to model staging queue"},
		{"Launch model staging ephemeral worker", "Launching model staging ephemeral worker…", "Launched model staging ephemeral worker"},
		{"Ensure staging worker IAM", "Ensuring staging worker IAM…", "Ensured staging worker IAM"},
	}
	for _, tc := range tests {
		if got := StepProgressLabel(tc.label); got != tc.progress {
			t.Errorf("StepProgressLabel(%q) = %q, want %q", tc.label, got, tc.progress)
		}
		if got := StepOutcomeLabel(tc.label); got != tc.outcome {
			t.Errorf("StepOutcomeLabel(%q) = %q, want %q", tc.label, got, tc.outcome)
		}
	}
}

func TestFormatStepSkippedLine(t *testing.T) {
	got := FormatStepSkippedLine("Delete staged artifacts from S3", "already removed in AWS")
	want := "Deleting staged artifacts from S3 - skipped, already removed in AWS"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
