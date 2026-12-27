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

package repository

import (
	"lvx-deploy/internal/defaults"
	plantypes "lvx-deploy/internal/types/plan"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

type localAWSConfig struct {
	Profile string `yaml:"profile"`
}

// ReadLocalAWSProfile returns the profile from .lvx-deploy/local.yaml when present.
// A missing or invalid file returns "" (not an error).
func ReadLocalAWSProfile() string {
	return readLocalAWSProfileFile(defaults.LocalConfigRelPath)
}

func readLocalAWSProfileFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var cfg localAWSConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return ""
	}
	return strings.TrimSpace(cfg.Profile)
}

// ResolveAWSProfile returns the AWS profile name for SDK calls.
// Precedence: .lvx-deploy/local.yaml profile > lvx-plan.yaml profile > AWS_PROFILE env.
func ResolveAWSProfile(plan plantypes.Project) string {
	if p := ReadLocalAWSProfile(); p != "" {
		return p
	}
	if p := AWSProfileFromPlan(plan); p != "" {
		return p
	}
	return strings.TrimSpace(os.Getenv("AWS_PROFILE"))
}
