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

package common

import (
	"encoding/json"
	"testing"
)

func TestStagingTaskDecodesWorkerErrorCodes(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`401`, "401"},
		{`"image_build.failed"`, "image_build.failed"},
		{`null`, ""},
	} {
		var task StagingTask
		data := `{"status":"FAILED","error":{"code":` + tc.input + `,"message":"download failed","retryable":true}}`
		if err := json.Unmarshal([]byte(data), &task); err != nil {
			t.Fatalf("code %s: %v", tc.input, err)
		}
		if task.Error == nil || task.Error.Code != tc.want || task.Error.Message != "download failed" || !task.Error.Retryable {
			t.Fatalf("code %s: unexpected error %+v", tc.input, task.Error)
		}
	}
	var task StagingTask
	if err := json.Unmarshal([]byte(`{"error":{"code":true}}`), &task); err == nil {
		t.Fatal("boolean error code must be rejected")
	}
}
