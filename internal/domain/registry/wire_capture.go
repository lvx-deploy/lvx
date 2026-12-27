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

package registry

// WireExchange is one resolve HTTP hop (request line + optional response body).
type WireExchange struct {
	RequestLine string
	Body        []byte
}

// WireCapture accumulates WireExchange entries during runtime resolve (--debug).
type WireCapture struct {
	exchanges []WireExchange
}

// NewWireCapture returns a capture buffer for resolve wire dumps.
func NewWireCapture() *WireCapture {
	return &WireCapture{}
}

// Record appends a request line and response body when cap is non-nil.
func (c *WireCapture) Record(requestLine string, body []byte) {
	if c == nil {
		return
	}
	var copied []byte
	if len(body) > 0 {
		copied = append([]byte(nil), body...)
	}
	c.exchanges = append(c.exchanges, WireExchange{
		RequestLine: requestLine,
		Body:        copied,
	})
}

// Exchanges returns captured hops in call order.
func (c *WireCapture) Exchanges() []WireExchange {
	if c == nil {
		return nil
	}
	return c.exchanges
}
