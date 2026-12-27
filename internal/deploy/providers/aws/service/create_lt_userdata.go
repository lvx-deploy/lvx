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

package service

import (
	_ "embed"
	"strings"
	"text/template"
)

//go:embed create_lt.sh.tmpl
var createLTShellTemplate string

//go:embed warm_model_storage.py
var warmModelStorageScript string

// serviceContainerLauncher is baked into every launch image.
const serviceContainerLauncher = "/opt/lvx/bin/run-inference-container"

// serviceBootMarker is embedded in user-data so audit can detect boot-script revisions.
const serviceBootMarker = "lvx:boot=controlled-startup-v15"

type createLTUserDataVars struct {
	BootMarker        string
	Region            string
	ServiceID         string
	Bucket            string
	ProjectID         string
	TargetGroupARN    string
	LogGroup          string
	UsageLogGroup     string
	Listen            string
	Upstream          string
	ContainerLauncher string
	ModelDirectory    string
	ModelWarmScript   string
	RetentionDays     int32
}

func renderCreateLTUserData(vars createLTUserDataVars) (string, error) {
	// These are owned launch-image assets, not runtime or user-supplied flags.
	vars.ModelDirectory = "/opt/lvx/model"
	vars.ModelWarmScript = warmModelStorageScript
	tmpl := template.Must(
		template.New("create_lt").
			Funcs(template.FuncMap{"shellQuote": shellQuoteCreateLT}).
			Parse(createLTShellTemplate),
	)
	var sb strings.Builder
	if err := tmpl.Execute(&sb, vars); err != nil {
		return "", err
	}
	return sb.String(), nil
}

func shellQuoteCreateLT(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}
