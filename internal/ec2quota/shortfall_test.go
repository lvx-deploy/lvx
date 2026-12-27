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

package ec2quota

import (
	"testing"

	"lvx-deploy/internal/planner"

	"github.com/aws/aws-sdk-go-v2/aws"
)

func TestShortfallsFromReport(t *testing.T) {
	t.Parallel()
	report := Report{
		Families: []FamilyResult{
			{Family: FamilyGVT, Short: true, Needed: 4},
			{Family: FamilyStandard, Short: false, Needed: 0},
		},
	}
	shorts := ShortfallsFromReport(report)
	if len(shorts) != 1 || !shorts[0].Short {
		t.Fatalf("shorts = %#v", shorts)
	}
}

func TestEvaluateShortfallsNoLaunchWork(t *testing.T) {
	t.Parallel()
	exec := &planner.ExecutionPlan{Diff: &planner.DiffResult{}}
	shorts, err := EvaluateShortfalls(t.Context(), testAWSConfig(), exec, nil, "us-west-1")
	if err != nil || len(shorts) != 0 {
		t.Fatalf("EvaluateShortfalls() = %v, %v", shorts, err)
	}
}

func testAWSConfig() aws.Config {
	// EvaluateShortfalls returns before AWS calls when there is no launch work.
	return aws.Config{Region: "us-west-1"}
}
