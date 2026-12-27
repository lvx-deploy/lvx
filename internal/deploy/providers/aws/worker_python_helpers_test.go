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

package aws

import (
	"lvx-deploy/internal/deploy/providers/aws/workers/imagebuild"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"os/exec"
	"strings"
	"testing"
)

func TestEmbeddedWorkerPythonHelpersCompile(t *testing.T) {
	t.Parallel()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is required to compile embedded worker helpers")
	}

	helpers := map[string]string{
		"worker_cloudwatch_log.py":     shared.CloudWatchLogPython,
		"image_build_heartbeat.py":     imagebuild.HeartbeatPython,
		"image_build_boot_progress.py": imagebuild.BootProgressPython,
	}
	for name, source := range helpers {
		name, source := name, source
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			command := exec.Command(python, "-c", "import sys; compile(sys.stdin.read(), sys.argv[1], 'exec')", name)
			command.Stdin = strings.NewReader(source)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("compile embedded helper: %v\n%s", err, output)
			}
		})
	}
}
