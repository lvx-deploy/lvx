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

package types

// NetworkEdgeResourcesPresent reports whether edge load-balancer state is recorded.
func NetworkEdgeResourcesPresent(n *Network) bool {
	if n == nil || n.State.AWS == nil || n.State.AWS.Edge == nil {
		return false
	}
	lb := n.State.AWS.Edge.LoadBalancer
	return lb != nil && lb.ARN != ""
}

// NetworkEdgeComplete reports whether edge is deployed: status READY, or edge
// resources are present (so a foundation repair cannot “un-complete” edge).
func NetworkEdgeComplete(n *Network) bool {
	if n == nil {
		return false
	}
	if n.State.Status == NetworkStatusReady {
		return true
	}
	return NetworkEdgeResourcesPresent(n)
}
