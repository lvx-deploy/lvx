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

package artifacts

import (
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"
)

// EphemeralKeys returns discrete S3 object keys that are safe to reclaim after a
// successful staging/build, in addition to any EphemeralPrefix. Empty when
// reclaim is prefix-only.
func EphemeralKeys(kind common.ComponentKind, id string) []string {
	if id == "" {
		return nil
	}
	switch kind {
	case common.ComponentKindImage:
		// Heartbeat lives under .lvx-deploy/workers/ (outside the task prefix).
		return []string{defaults.ImageBuildWorkerHeartbeatKey(id)}
	default:
		return nil
	}
}

// EphemeralPrefix returns an S3 prefix to delete on success reclaim, or "" when
// reclaim uses only discrete keys (see EphemeralKeys).
func EphemeralPrefix(kind common.ComponentKind, id string) string {
	if id == "" {
		return ""
	}
	switch kind {
	case common.ComponentKindModel:
		return defaults.ModelTaskPrefix(id)
	case common.ComponentKindImage:
		return defaults.ImageTaskPrefix(id)
	default:
		return ""
	}
}

// DeleteAllPrefixes returns S3 prefixes wiped on component delete.
func DeleteAllPrefixes(kind common.ComponentKind, id string) []string {
	if id == "" {
		return nil
	}
	switch kind {
	case common.ComponentKindModel:
		return []string{
			defaults.ModelPrefix(id),
			defaults.ModelTaskPrefix(id),
		}
	case common.ComponentKindImage:
		return []string{defaults.ImageTaskPrefix(id)}
	default:
		return nil
	}
}

// DeleteAllPrefix returns the first delete-all prefix, or "" when none.
// Prefer DeleteAllPrefixes for multi-prefix kinds (model).
func DeleteAllPrefix(kind common.ComponentKind, id string) string {
	prefixes := DeleteAllPrefixes(kind, id)
	if len(prefixes) == 0 {
		return ""
	}
	return prefixes[0]
}

// TaskPrefix returns the ephemeral task scratch prefix for the component.
func TaskPrefix(kind common.ComponentKind, id string) string {
	return EphemeralPrefix(kind, id)
}

// DeliverablePrefix returns the durable S3 deliverable prefix, or "" when the
// deliverable is not stored in the project bucket (runtime ECR / image AMI).
func DeliverablePrefix(kind common.ComponentKind, id string) string {
	if id == "" {
		return ""
	}
	switch kind {
	case common.ComponentKindModel:
		return defaults.ModelPrefix(id)
	default:
		return ""
	}
}

// ownedPatterns returns known S3 key/prefix patterns owned by a component.
func ownedPatterns(kind common.ComponentKind, id string) []string {
	if id == "" {
		return nil
	}
	switch kind {
	case common.ComponentKindModel:
		return []string{
			defaults.ModelPrefix(id),
			defaults.ModelTaskPrefix(id),
			defaults.ModelStagingProgressKey(id),
			defaults.ModelManifestKey(id),
		}
	case common.ComponentKindImage:
		return []string{
			defaults.ImageTaskPrefix(id),
			defaults.ImageBuildTaskKey(id),
			defaults.ImageBuildWorkerHeartbeatKey(id),
		}
	default:
		return nil
	}
}
