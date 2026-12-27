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
	"fmt"
	"net/http"
	"strings"
	"time"

	"lvx-deploy/internal/types/common"
)

// runWorkloadKeyRotation returns the new key only to the calling process; it
// must never be logged or included in evidence. Project cleanup remains armed.
func runWorkloadKeyRotation(ctx context.Context, h *TestHelper, runner liveProcessRunner, client liveHTTPDoer, scope liveInventoryScope, identity concurrentServiceIdentity, oldToken string) (string, error) {
	if err := validateLiveComponentID(common.ComponentKindKey, identity.KeyID); err != nil || oldToken == "" {
		return "", fmt.Errorf("key rotation requires the approved key and previous token")
	}
	rotate := h.RunLiveContext(ctx, "key", "rotate", identity.KeyID)
	if rotate.ExitCode != 0 {
		return "", fmt.Errorf("could not plan key rotation")
	}
	deploy := h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
	if deploy.ExitCode != 0 {
		return "", fmt.Errorf("could not deploy key rotation")
	}
	newToken, err := readLiveKeySecret(ctx, runner, scope, identity.KeyID, identity.KeySecretARN)
	if err != nil || newToken == "" || newToken == oldToken {
		return "", fmt.Errorf("rotation did not produce a distinct retrievable key")
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(35 * time.Second):
	}
	for _, check := range []struct {
		token  string
		status int
	}{{oldToken, http.StatusUnauthorized}, {newToken, http.StatusOK}} {
		req, err := http.NewRequest(http.MethodGet, strings.TrimRight(identity.EndpointURL, "/")+"/v1/models", nil)
		if err != nil {
			return "", fmt.Errorf("construct rotated-key request")
		}
		req.Header.Set("Authorization", "Bearer "+check.token)
		if _, err := assertLiveHTTPStatus(ctx, client, req, check.status); err != nil {
			return "", fmt.Errorf("rotated key did not pass revocation and access checks")
		}
	}
	return newToken, nil
}
