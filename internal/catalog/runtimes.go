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

package catalog

import (
	_ "embed"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type RuntimeVersion struct {
	Image string `yaml:"image"`
}

type Runtime struct {
	ID                   string                    `yaml:"id"`
	Description          string                    `yaml:"description"`
	ImageTemplate        string                    `yaml:"image_template"`
	DefaultTag           string                    `yaml:"default_tag"`
	GitHubRepo           string                    `yaml:"github_repo"`
	InstanceCategory     string                    `yaml:"instance_category"`
	AllowedCPUArches     []string                  `yaml:"allowed_cpu_arches"`
	AllowedGPUModels     []string                  `yaml:"allowed_gpu_models"`
	DefaultInstanceTypes map[string]string         `yaml:"default_instance_type"`
	DefaultVersion       string                    `yaml:"default_version"`
	Versions             map[string]RuntimeVersion `yaml:"versions"`
	ContainerPort        int                       `yaml:"container_port"`
	ContainerHealthPath  string                    `yaml:"container_health_path"`
	StartCommand         []string                  `yaml:"start_command"`
}

type runtimesConfig struct {
	Runtimes []Runtime `yaml:"runtimes"`
}

var (
	//go:embed runtimes.yaml
	runtimesYAML []byte

	runtimeNames []string
	runtimeSet   map[string]struct{}
	runtimeByID  map[string]Runtime
)

func init() {
	var cfg runtimesConfig
	if err := yaml.Unmarshal(runtimesYAML, &cfg); err != nil {
		panic(fmt.Sprintf("load runtimes: %v", err))
	}

	runtimeByID = make(map[string]Runtime, len(cfg.Runtimes))
	runtimeNames = make([]string, 0, len(cfg.Runtimes))

	for _, rt := range cfg.Runtimes {
		runtimeByID[rt.ID] = rt
		runtimeNames = append(runtimeNames, rt.ID)
	}

	runtimeSet = make(map[string]struct{}, len(runtimeNames))
	for _, name := range runtimeNames {
		runtimeSet[name] = struct{}{}
	}

}

// RuntimeNames returns all supported runtime identifiers.
func RuntimeNames() []string {
	return slices.Clone(runtimeNames)
}

// IsCatalogRuntime reports whether the provided runtime exists in runtimes.yaml.
func IsCatalogRuntime(runtime string) bool {
	_, ok := runtimeSet[runtime]
	return ok
}

// RuntimePlan returns a copy of the runtime definition for the provided ID.
func RuntimePlan(runtime string) (Runtime, bool) {
	rt, ok := runtimeByID[runtime]
	if !ok {
		return Runtime{}, false
	}

	return cloneRuntime(rt), true
}

// RuntimeGitHubRepo returns the GitHub "owner/repo" slug for the given catalog
// runtime ID, or empty string if none is configured.
func RuntimeGitHubRepo(runtimeID string) string {
	if rt, ok := runtimeByID[runtimeID]; ok {
		return rt.GitHubRepo
	}
	return ""
}

// RuntimeDefaultTag returns the catalog default tag for a runtime.
func RuntimeDefaultTag(runtimeID string) (string, bool) {
	rt, ok := runtimeByID[runtimeID]
	if !ok || strings.TrimSpace(rt.DefaultTag) == "" {
		return "", false
	}
	return strings.TrimSpace(rt.DefaultTag), true
}

// IsCatalogRuntimeVersion reports whether the provided runtime ID has the specified version.
func IsCatalogRuntimeVersion(runtimeID, version string) bool {
	rt, ok := runtimeByID[runtimeID]
	if !ok {
		return false
	}
	if rt.Versions == nil {
		return false
	}
	_, ok = rt.Versions[version]
	return ok
}

// RuntimeVersions returns all available versions for a runtime ID.
func RuntimeVersions(runtimeID string) []string {
	rt, ok := runtimeByID[runtimeID]
	if !ok || rt.Versions == nil {
		return nil
	}
	versions := make([]string, 0, len(rt.Versions))
	for v := range rt.Versions {
		versions = append(versions, v)
	}
	return versions
}

func cloneRuntime(rt Runtime) Runtime {
	cp := rt
	cp.AllowedCPUArches = slices.Clone(rt.AllowedCPUArches)
	cp.AllowedGPUModels = slices.Clone(rt.AllowedGPUModels)
	if rt.DefaultInstanceTypes != nil {
		cp.DefaultInstanceTypes = make(map[string]string, len(rt.DefaultInstanceTypes))
		for provider, instanceType := range rt.DefaultInstanceTypes {
			cp.DefaultInstanceTypes[provider] = instanceType
		}
	}
	if rt.Versions != nil {
		cp.Versions = make(map[string]RuntimeVersion, len(rt.Versions))
		for k, v := range rt.Versions {
			cp.Versions[k] = v
		}
	}
	cp.StartCommand = slices.Clone(rt.StartCommand)
	return cp
}

// ResolveRuntimeTag returns the normalized tag selected for a runtime. An empty
// tag selects the catalog default.
func ResolveRuntimeTag(runtimeID, tag string) (string, error) {
	rt, ok := runtimeByID[runtimeID]
	if !ok {
		return "", fmt.Errorf("runtime %q not found in catalog", runtimeID)
	}
	resolvedTag := strings.TrimSpace(tag)
	if resolvedTag == "latest" {
		return "", fmt.Errorf("runtime version latest must be resolved to a concrete release before constructing an image reference")
	}
	if resolvedTag == "" {
		resolvedTag = strings.TrimSpace(rt.DefaultTag)
		if resolvedTag == "" {
			return "", fmt.Errorf("runtime %q has no default version", runtimeID)
		}
	} else if resolvedTag[0] != 'v' {
		// Normalize bare semver tags (e.g. "0.20.0" → "v0.20.0") so they match Docker Hub tags.
		resolvedTag = "v" + resolvedTag
	}
	return resolvedTag, nil
}

// ResolveRuntimeImage builds the OCI image URI for the given runtime and tag.
// If tag is empty, the runtime's default_tag from the catalog is used.
// Returns an error if the runtime is not found or has no image_template.
func ResolveRuntimeImage(runtimeID, tag string) (string, error) {
	rt, ok := runtimeByID[runtimeID]
	if !ok {
		return "", fmt.Errorf("runtime %q not found in catalog", runtimeID)
	}
	if rt.ImageTemplate == "" {
		return "", fmt.Errorf("runtime %q has no image_template in catalog", runtimeID)
	}
	resolvedTag, err := ResolveRuntimeTag(runtimeID, tag)
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll(rt.ImageTemplate, "{tag}", resolvedTag), nil
}

// RuntimeContainerStartCommand returns docker CMD argv for the runtime image at build time.
// modelPath is the in-container model mount (e.g. /opt/lvx/model). port is the inference listen port.
func RuntimeContainerStartCommand(runtimeID, modelPath string, port int) ([]string, error) {
	rt, ok := runtimeByID[runtimeID]
	if !ok {
		return nil, fmt.Errorf("runtime %q not found in catalog", runtimeID)
	}
	if len(rt.StartCommand) == 0 {
		return nil, fmt.Errorf("runtime %q has no start_command in catalog", runtimeID)
	}
	out := make([]string, len(rt.StartCommand))
	for i, arg := range rt.StartCommand {
		out[i] = expandRuntimeStartArg(arg, modelPath, port)
	}
	return out, nil
}

func expandRuntimeStartArg(arg, modelPath string, port int) string {
	s := strings.ReplaceAll(arg, "{model_path}", modelPath)
	s = strings.ReplaceAll(s, "{port}", strconv.Itoa(port))
	return s
}
