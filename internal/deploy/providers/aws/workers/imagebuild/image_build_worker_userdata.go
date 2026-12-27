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

package imagebuild

import (
	_ "embed"
	"strings"
	"text/template"

	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
)

//go:embed image_build_worker.sh.tmpl
var imageBuildWorkerShellTemplate string

//go:embed image_build_worker.py
var WorkerPython string

//go:embed image_build_heartbeat.py
var HeartbeatPython string

//go:embed image_build_boot_progress.py
var BootProgressPython string

type imageBuildWorkerVars struct {
	Bucket              string
	TaskKey             string
	Region              string
	ProjectID           string
	ImageID             string
	LogGroupName        string
	LogStreamName       string
	HFSecretARN         string
	PythonScript        string
	CloudWatchLogPython string
	HeartbeatPython     string
	BootProgressPython  string
}

func BuildUserData(bucket, taskKey, region, projectID, imageID, logGroupName, logStreamName, hfSecretARN string) string {
	encoded, err := BuildUserDataEncoded(bucket, taskKey, region, projectID, imageID, logGroupName, logStreamName, hfSecretARN)
	if err != nil {
		panic("image build worker userdata: " + err.Error())
	}
	return encoded
}

func BuildUserDataEncoded(bucket, taskKey, region, projectID, imageID, logGroupName, logStreamName, hfSecretARN string) (string, error) {
	vars := imageBuildWorkerVars{
		Bucket:              bucket,
		TaskKey:             taskKey,
		Region:              region,
		ProjectID:           projectID,
		ImageID:             imageID,
		LogGroupName:        logGroupName,
		LogStreamName:       logStreamName,
		HFSecretARN:         strings.TrimSpace(hfSecretARN),
		PythonScript:        WorkerPython,
		CloudWatchLogPython: shared.CloudWatchLogPython,
		HeartbeatPython:     HeartbeatPython,
		BootProgressPython:  BootProgressPython,
	}
	tmpl := template.Must(
		template.New("image_build_worker").
			Funcs(template.FuncMap{"shellQuote": shared.ShellQuote}).
			Parse(imageBuildWorkerShellTemplate),
	)
	var sb strings.Builder
	if err := tmpl.Execute(&sb, vars); err != nil {
		return "", err
	}
	return shared.EncodeEC2UserData(sb.String())
}
