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

// Package inferencefix manages exact, user-local image build recoveries.
// Maintainer-reviewed model rules live in internal/catalog.
package inferencefix

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/validation"
)

type Fix catalog.InferenceConfig

type localCatalog struct {
	Version    int   `yaml:"schema_version"`
	BuildFixes []Fix `yaml:"build_fixes"`
}

func (f Fix) setting() (string, string) {
	for name, value := range f.Inference.RuntimeArgs {
		return "--runtime-arg " + name, value
	}
	return "--instance-type", f.Alternative
}

func (f Fix) Change() string {
	flag, value := f.setting()
	if f.Alternative != "" {
		return flag + " " + value
	}
	if value == "" {
		return flag
	}
	// Keep the suggested flag copyable in a POSIX shell, including JSON values.
	if !identifier.MatchString(value) {
		value = "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
	}
	return flag + "=" + value
}

func (f Fix) ID() string {
	flag, _ := f.setting()
	sum := sha256.Sum256([]byte(fmt.Sprintf("%q/%s", f.InferenceTarget, flag)))
	return fmt.Sprintf("%x", sum[:6])
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9_./:+-]+$`)

func validTarget(t catalog.InferenceTarget) bool {
	for _, s := range []string{t.RepoID, t.Revision, string(t.Runtime), t.Tag, t.Digest, t.InstanceType} {
		if !identifier.MatchString(s) {
			return false
		}
	}
	return t.Runtime == plan.RuntimeTypeVLLM
}

func (f Fix) valid() bool {
	if !validTarget(f.InferenceTarget) || validation.Inference(f.Inference) != nil {
		return false
	}
	if f.Alternative != "" {
		if len(f.Inference.RuntimeArgs) != 0 || !identifier.MatchString(f.Alternative) || f.Alternative == f.InstanceType || f.Automatic {
			return false
		}
	} else if len(f.Inference.RuntimeArgs) != 1 {
		return false
	}
	switch f.Failure {
	case unclassifiedExit, unclassifiedStartup, unclassifiedHealth, inferencepolicy.MambaCache, inferencepolicy.KVCache, inferencepolicy.CUDAMemory, inferencepolicy.GPUReservation, inferencepolicy.HostMemory:
	default:
		return false
	}
	return true
}

func decode(data []byte) (localCatalog, error) {
	var c localCatalog
	if data == nil {
		return localCatalog{Version: 1}, nil
	}
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	if d.Decode(&c) != nil || c.Version != 1 || d.Decode(new(any)) != io.EOF {
		return localCatalog{}, fmt.Errorf("invalid or unsupported inference-configs.yaml (expected schema_version 1)")
	}
	if err := validate(c.BuildFixes); err != nil {
		return localCatalog{}, err
	}
	return c, nil
}

func validate(fixes []Fix) error {
	seen := map[string]bool{}
	for i, f := range fixes {
		if !f.valid() || seen[f.ID()] {
			return fmt.Errorf("invalid or duplicate build fix %d in inference-configs.yaml", i+1)
		}
		seen[f.ID()] = true
	}
	return nil
}

func List() ([]Fix, error) {
	data, err := repository.ReadInferenceConfigs()
	if err != nil {
		return nil, err
	}
	c, err := decode(data)
	return c.BuildFixes, err
}

func save(f Fix) (bool, error) {
	if !f.valid() {
		return false, fmt.Errorf("invalid inference recovery")
	}
	changed := false
	err := repository.UpdateInferenceConfigs(func(data []byte) ([]byte, error) {
		c, err := decode(data)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(c.BuildFixes, func(old Fix) bool { return old.ID() == f.ID() })
		if i >= 0 {
			old := c.BuildFixes[i]
			if maps.Equal(old.Inference.RuntimeArgs, f.Inference.RuntimeArgs) && old.Alternative == f.Alternative {
				return nil, nil
			}
			c.BuildFixes[i] = f
		} else {
			c.BuildFixes = append(c.BuildFixes, f)
		}
		changed = true
		return yaml.Marshal(c)
	})
	return changed && err == nil, err
}

func Remove(id string) error {
	return repository.UpdateInferenceConfigs(func(data []byte) ([]byte, error) {
		c, err := decode(data)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(c.BuildFixes, func(f Fix) bool { return f.ID() == id })
		if i < 0 {
			return nil, fmt.Errorf("local configuration %q not found", id)
		}
		c.BuildFixes = slices.Delete(c.BuildFixes, i, i+1)
		return yaml.Marshal(c)
	})
}

// BuiltIn returns reviewed exact-target entries. They use the same restricted
// schema as local fixes and cannot override the model rules.
func BuiltIn() []Fix {
	var fixes []Fix
	for _, cfg := range catalog.BuildFixes() {
		fixes = append(fixes, Fix(cfg.InferenceConfig))
	}
	if err := validate(fixes); err != nil {
		panic(err)
	}
	return fixes
}
