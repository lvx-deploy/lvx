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

package modelstaging

import (
	_ "embed"
	"strings"
	"text/template"

	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
)

//go:embed model_staging_worker.sh.tmpl
var modelWorkerShellTemplate string

//go:embed model_staging_worker.py
var modelWorkerPython string

type modelWorkerVars struct {
	Bucket              string
	QueueKey            string
	Region              string
	ProjectID           string
	WorkerID            string
	HFSecretARN         string
	LogGroupName        string
	LogStreamName       string
	PythonScript        string
	CloudWatchLogPython string
}

// BuildUserData constructs the base64-encoded EC2 UserData
// script for the project-scoped model staging worker.
//
// The worker reads the staging queue JSON from S3, claims QUEUED tasks one by one,
// downloads each model from its upstream source (HuggingFace only for v1), syncs
// the files to the project staging bucket, writes a manifest JSON, and marks each
// task SUCCEEDED or FAILED before picking up the next one.  When no QUEUED tasks
// remain the instance terminates itself.
//
// The instance is expected to run Amazon Linux 2023 (x86_64). The AWS CLI ships
// pre-installed on AL2023; Python 3.9+ is also pre-installed and only stdlib is used.
func BuildUserData(bucket, queueKey, region, projectID, workerID, hfSecretARN, logGroupName, logStreamName string) string {
	encoded, err := BuildUserDataEncoded(bucket, queueKey, region, projectID, workerID, hfSecretARN, logGroupName, logStreamName)
	if err != nil {
		panic("model staging worker userdata: " + err.Error())
	}
	return encoded
}

func BuildUserDataEncoded(bucket, queueKey, region, projectID, workerID, hfSecretARN, logGroupName, logStreamName string) (string, error) {
	vars := modelWorkerVars{
		Bucket:              bucket,
		QueueKey:            queueKey,
		Region:              region,
		ProjectID:           projectID,
		WorkerID:            workerID,
		HFSecretARN:         hfSecretARN,
		LogGroupName:        logGroupName,
		LogStreamName:       logStreamName,
		PythonScript:        modelWorkerPython,
		CloudWatchLogPython: shared.CloudWatchLogPython,
	}
	tmpl := template.Must(
		template.New("model_staging_worker").
			Funcs(template.FuncMap{"shellQuote": shared.ShellQuote}).
			Parse(modelWorkerShellTemplate),
	)
	var sb strings.Builder
	if err := tmpl.Execute(&sb, vars); err != nil {
		return "", err
	}
	return shared.EncodeEC2UserData(sb.String())
}
