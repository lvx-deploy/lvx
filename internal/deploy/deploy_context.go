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

import "context"

// noteWatchUserDetach records that the operator detached from a live watch while the
// deploy context may already be canceled (Ctrl+C). Later phases use deployCtx to finish
// reconcile and persistence without treating detach as deploy failure.
func (o *Orchestrator) noteWatchUserDetach(ctx context.Context) {
	if o == nil || o.renderer == nil || !o.renderer.DeployWatchDetached() {
		return
	}
	if ctx.Err() != nil {
		o.deployCtxOverride = context.WithoutCancel(ctx)
	}
}

func (o *Orchestrator) deployCtx(ctx context.Context) context.Context {
	if o != nil && o.deployCtxOverride != nil {
		return o.deployCtxOverride
	}
	return ctx
}
