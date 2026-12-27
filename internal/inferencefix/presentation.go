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

package inferencefix

import (
	"os"
	"regexp"

	"lvx-deploy/internal/cli"
	"lvx-deploy/internal/inferencepolicy"
)

func CanPrompt() bool {
	return os.Getenv("CI") == "" && cli.StdinIsTerminal() && cli.StdoutIsTerminal()
}

func (f Fix) symptom() string {
	if f.Unclassified() {
		return "an unrecognized startup failure"
	}
	return failureLabel(f.Failure)
}

func failureLabel(reason string) string {
	switch reason {
	case inferencepolicy.MambaCache:
		return "a Mamba cache allocation failure"
	case inferencepolicy.KVCache:
		return "insufficient KV cache"
	case inferencepolicy.CUDAMemory:
		return "a CUDA out-of-memory error"
	case inferencepolicy.GPUReservation:
		return "a GPU memory reservation failure"
	case inferencepolicy.HostMemory:
		return "an out-of-memory container termination"
	case inferencepolicy.UnsupportedArchitecture:
		return "an unsupported model architecture"
	default:
		return "a startup failure"
	}
}

func (f Fix) Unclassified() bool {
	return startupSymptom(f.Failure) != ""
}

func (f Fix) Mode() string {
	if !f.Automatic {
		return "suggestion"
	}
	return "automatic"
}

// Drafts exclude model identity, raw diagnostics, free-form text and resource IDs.
var publicVersion = regexp.MustCompile(`^v?[0-9]{1,5}[.][0-9]{1,5}[.][0-9]{1,5}$`)
var publicInstance = regexp.MustCompile(`^[a-z][0-9][a-z]{0,5}[.][0-9]{0,3}xlarge$`)

func runtimeLabel(tag string) string {
	if publicVersion.MatchString(tag) {
		return "vLLM " + tag
	}
	return "vLLM (version unknown)"
}

func instanceLabel(instance string) string {
	if publicInstance.MatchString(instance) {
		return instance
	}
	return ""
}

// Arbitrary runtime values can contain private paths, URLs or credentials.
func (f Fix) sharedChange() string {
	if f.Alternative != "" {
		return f.Change()
	}
	flag, value := f.setting()
	if value != "" {
		return flag + "=[add sanitized value]"
	}
	return flag
}
