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

package e2e

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"lvx-deploy/internal/types/common"
)

// runWorkloadRateLimit temporarily lowers the key's limit, verifies the
// key-specific 429, and restores the original setting even if the probe fails.
// The caller must mark this disruptive step abort-on-failure and own cleanup.
func runWorkloadRateLimit(ctx context.Context, h *TestHelper, client liveHTTPDoer, identity concurrentServiceIdentity, token string, originalRate int, restoreTimeout time.Duration) (resultErr error) {
	if err := validateLiveComponentID(common.ComponentKindKey, identity.KeyID); err != nil || originalRate < 2 || token == "" || restoreTimeout <= 0 {
		return fmt.Errorf("rate-limit probe requires a known key, original limit and restoration timeout")
	}
	changed := h.RunLiveContext(ctx, "key", "edit", identity.KeyID, "--rate-limit", "1", "--yes")
	if changed.ExitCode != 0 {
		return fmt.Errorf("could not plan the bounded key rate limit")
	}
	defer func() {
		restoreCtx, cancel := context.WithTimeout(context.Background(), restoreTimeout)
		defer cancel()
		restore := h.RunLiveContext(restoreCtx, "key", "edit", identity.KeyID, "--rate-limit", strconv.Itoa(originalRate), "--yes")
		if restore.ExitCode != 0 {
			resultErr = errors.Join(resultErr, fmt.Errorf("could not restore key rate limit"))
			return
		}
		deploy := h.RunLiveContextAttached(restoreCtx, "deploy", "--yes", "--wait-services")
		if deploy.ExitCode != 0 {
			resultErr = errors.Join(resultErr, fmt.Errorf("could not deploy restored key rate limit"))
			return
		}
		select {
		case <-restoreCtx.Done():
			resultErr = errors.Join(resultErr, fmt.Errorf("key rate-limit restoration did not propagate in time"))
		case <-time.After(35 * time.Second):
		}
	}()
	deployed := h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
	if deployed.ExitCode != 0 {
		return fmt.Errorf("could not deploy the bounded key rate limit")
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(35 * time.Second):
	}
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(identity.EndpointURL, "/")+"/v1/models", nil)
	if err != nil {
		return fmt.Errorf("construct bounded rate-limit request")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	_, err = assertLiveKeyRateLimit(ctx, client, req, 3)
	return err
}
