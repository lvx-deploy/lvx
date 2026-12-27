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

package command

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
)

func TestStrictConfirmSkipError(t *testing.T) {
	if err := strictConfirmSkipError(clioutput.ConfirmDialog{WarningSections: []string{"pipeline"}}); err != nil {
		t.Fatal(err)
	}
	err := strictConfirmSkipError(clioutput.ConfirmDialog{
		WarningSections: []string{"g5.xlarge is not offered in us-west-1."},
		Strict:          true,
		StrictSkip:      "Pass --instance-type p5.48xlarge to use it.",
	})
	if err == nil || !strings.Contains(err.Error(), "g5.xlarge is not offered") || !strings.Contains(err.Error(), "--instance-type p5.48xlarge") {
		t.Fatalf("err = %v", err)
	}
}
