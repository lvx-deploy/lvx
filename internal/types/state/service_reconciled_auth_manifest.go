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

package state

// ServiceReconciledAuthManifest records the semantic manifest last written to
// project storage. Revision is the manifest revision observed by lvx-auth;
// Fingerprint excludes write-time fields and changes only with desired policy.
type ServiceReconciledAuthManifest struct {
	Fingerprint string `json:"fingerprint" yaml:"fingerprint"`
	Revision    int64  `json:"revision" yaml:"revision"`
}

// Matches reports whether the last successful write carries the desired policy.
func (r *ServiceReconciledAuthManifest) Matches(fingerprint string) bool {
	return r != nil && fingerprint != "" && r.Fingerprint == fingerprint
}
