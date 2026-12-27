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

package lvxauth

import "sync/atomic"

// AllowlistStore holds the live allowlist for concurrent request handlers.
// Store swaps are atomic so each request sees a consistent snapshot.
type AllowlistStore struct {
	ptr atomic.Pointer[Allowlist]
}

// NewAllowlistStore returns a store seeded with allowlist (may be nil until first Store).
func NewAllowlistStore(al *Allowlist) *AllowlistStore {
	s := &AllowlistStore{}
	if al != nil {
		s.Store(al)
	}
	return s
}

// Load returns the current allowlist (may be nil).
func (s *AllowlistStore) Load() *Allowlist {
	if s == nil {
		return nil
	}
	return s.ptr.Load()
}

// Store replaces the live allowlist.
func (s *AllowlistStore) Store(al *Allowlist) {
	if s == nil || al == nil {
		return
	}
	s.ptr.Store(al)
}

// Revision returns the loaded allowlist revision, or 0 if empty.
func (s *AllowlistStore) Revision() int64 {
	al := s.Load()
	if al == nil {
		return 0
	}
	return al.Revision
}
