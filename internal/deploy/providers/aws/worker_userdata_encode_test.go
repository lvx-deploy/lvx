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
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"io"
	"lvx-deploy/internal/deploy/providers/aws/workers/imagebuild"
	"lvx-deploy/internal/deploy/providers/aws/workers/modelstaging"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"os/exec"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
)

func TestModelStagingWorkerUserDataWithinEC2Limit(t *testing.T) {
	projectID := "prj-test"
	encoded, err := modelstaging.BuildUserDataEncoded(
		"test-bucket",
		defaults.S3KeyModelStagingQueue,
		"us-west-1",
		projectID,
		"wkr-prj-test",
		"",
		defaults.CloudWatchModelStagingLogGroup(projectID),
		"",
	)
	if err != nil {
		t.Fatalf("build userdata: %v", err)
	}
	assertGzipUserDataWithinLimit(t, encoded)
}

func TestImageBuildWorkerUserDataWithinEC2Limit(t *testing.T) {
	projectID := "prj-test"
	imageID := "img-test"
	encoded, err := imagebuild.BuildUserDataEncoded(
		"test-bucket",
		defaults.ImageBuildTaskKey(imageID),
		"us-west-1",
		projectID,
		imageID,
		defaults.CloudWatchImageBuildLogGroup(projectID),
		"build-stream",
		"",
	)
	if err != nil {
		t.Fatalf("build userdata: %v", err)
	}
	assertGzipUserDataWithinLimit(t, encoded)
}

func TestImageBuildWorkerUserDataWithProjectSizedNames(t *testing.T) {
	projectID := "prj-hemeq5et"
	imageID := "img-jexbbi6g"
	encoded, err := imagebuild.BuildUserDataEncoded(
		"lvx-deploy-111122223333-us-east-1-"+projectID,
		defaults.ImageBuildTaskKey(imageID), "us-east-1", projectID, imageID,
		defaults.CloudWatchImageBuildLogGroup(projectID),
		"image-build-worker-001", "",
	)
	if err != nil {
		t.Fatalf("build user data with project-sized names: %v", err)
	}
	assertGzipUserDataWithinLimit(t, encoded)
}

func assertGzipUserDataWithinLimit(t *testing.T, encoded string) {
	t.Helper()

	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode base64: %v", err)
	}
	if len(raw) > shared.EC2UserDataMaxBytes {
		t.Fatalf("compressed user data is %d bytes (limit %d)", len(raw), shared.EC2UserDataMaxBytes)
	}
	if !bytes.HasPrefix(raw, []byte{0x1f, 0x8b}) {
		t.Fatal("expected gzip magic header")
	}

	gr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	script, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("read gzip: %v", err)
	}
	if err := gr.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	if !strings.HasPrefix(string(script), "#!/bin/bash") {
		t.Fatalf("expected bash shebang, got: %q", string(script[:min(40, len(script))]))
	}
	if bash, err := exec.LookPath("bash"); err == nil {
		command := exec.Command(bash, "-n")
		command.Stdin = bytes.NewReader(script)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("rendered user data is not valid bash: %v\n%s", err, output)
		}
	}
}
