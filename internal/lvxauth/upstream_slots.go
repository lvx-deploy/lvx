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

// UpstreamSlots limits concurrent in-flight reverse-proxy requests to inference.
type UpstreamSlots struct {
	ch chan struct{}
}

// NewUpstreamSlots returns a limiter that allows at most n concurrent upstream
// requests. Values below 1 use DefaultUpstreamConcurrency.
func NewUpstreamSlots(n int) *UpstreamSlots {
	if n < 1 {
		n = DefaultUpstreamConcurrency
	}
	return &UpstreamSlots{ch: make(chan struct{}, n)}
}

// TryAcquire reports whether a slot was reserved (non-blocking).
func (s *UpstreamSlots) TryAcquire() bool {
	if s == nil {
		return true
	}
	select {
	case s.ch <- struct{}{}:
		return true
	default:
		return false
	}
}

// Release frees a slot acquired with TryAcquire.
func (s *UpstreamSlots) Release() {
	if s == nil {
		return
	}
	<-s.ch
}
