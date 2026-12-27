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

package deploy

import (
	"time"

	"lvx-deploy/internal/authmanifest"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// BuildServiceAuthManifests compiles per-service auth manifests from the merged
// project. Manifests hold metadata only (require_auth, secret ARNs, rate limits);
// plaintext tokens are never included.
//
// UsageLogging carries the service's logging.usage.enabled opt-in, so usage events
// can be toggled on running instances without replacing them.
//
// Returns one map entry per non-DELETE service. Services without endpoints get an
// empty endpoints slice so lvx-auth can start before any endpoint is deployed.
func BuildServiceAuthManifests(project types.Project, now time.Time) map[string]common.ServiceAuthManifest {
	return authmanifest.Build(project, now)
}
