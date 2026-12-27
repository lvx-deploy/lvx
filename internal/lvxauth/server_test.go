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

import (
	"net/http"
	"testing"
)

func TestNewAuthHTTPServerTimeouts(t *testing.T) {
	srv := newAuthHTTPServer(":8080", http.HandlerFunc(nil))
	if srv.ReadHeaderTimeout != AuthReadHeaderTimeout {
		t.Fatalf("ReadHeaderTimeout=%v", srv.ReadHeaderTimeout)
	}
	if srv.ReadTimeout != 0 || srv.WriteTimeout != 0 {
		t.Fatalf("Read/Write timeout should be 0 for streaming; read=%v write=%v", srv.ReadTimeout, srv.WriteTimeout)
	}
	if srv.IdleTimeout != AuthIdleTimeout {
		t.Fatalf("IdleTimeout=%v", srv.IdleTimeout)
	}
	if srv.MaxHeaderBytes != AuthMaxHeaderBytes {
		t.Fatalf("MaxHeaderBytes=%d", srv.MaxHeaderBytes)
	}
}
