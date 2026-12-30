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
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/crane"
	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/cloudbootstrap"
	"os"
	"strconv"
	"testing"
	"time"
)

// The supervisor runs one read-only probe at a time before bootstrap. The
// campaign repeats live checks after handoff and at each admission boundary.
func TestQualificationProbeAWS(t *testing.T) {
	skipUnlessLiveAWS(t)
	requireLiveAWSScenario(t, "LVX_QUALIFICATION_PROBE")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	region, profile := os.Getenv(EnvE2EAWSExpectedRegion), os.Getenv(EnvE2EAWSExpectedProfile)
	if !liveAWSProfilePattern.MatchString(profile) || !liveAWSAccountIDPattern.MatchString(os.Getenv(EnvE2EAWSExpectedAccountID)) {
		t.Fatal("invalid operator scope")
	}
	phase := os.Getenv("LVX_QUALIFICATION_PHASE")
	if phase == "identity" {
		id, _, err := cloudbootstrap.ResolveAWSIdentity(ctx, profile, region)
		if err != nil || id.AccountID != os.Getenv(EnvE2EAWSExpectedAccountID) || id.CallerARN == "" || id.CallerARN != os.Getenv("LVX_QUALIFICATION_ARN") {
			t.Fatal("operator identity mismatch")
		}
		return
	}
	specs, budget, err := loadSharedRows(os.Getenv)
	if err != nil || budget.check(time.Now()) != nil {
		t.Fatal("invalid qualification scope")
	}
	runner := execLiveProcessRunner{}
	switch phase {
	case "offerings":
		n, err := strconv.Atoi(os.Getenv("LVX_QUALIFICATION_ZONES"))
		if err != nil || checkQualificationZones(ctx, runner, profile, region, n, nil, qualificationTypes(specs, 1)) != nil {
			t.Fatal("zone offering check failed")
		}
	case "usage":
		limit, err := strconv.Atoi(os.Getenv(EnvE2EAWSMaxGVTvCPUs))
		if err != nil {
			t.Fatal(err)
		}
		project := liveAWSProject{Profile: profile, Region: region}
		for _, s := range specs {
			if err := checkLiveGVTvCPUCeiling(ctx, runner, project, s.Row.InstanceType, s.MaxGPUInstances, limit); err != nil {
				t.Fatal(err)
			}
		}
	case "digest":
		image, err := catalog.ResolveRuntimeImage("vllm", specs[0].Campaign.RuntimeVersion)
		if err != nil {
			t.Fatal(err)
		}
		digest, err := crane.Digest(image, crane.WithAuth(authn.Anonymous), crane.WithContext(ctx))
		if err != nil || digest != specs[0].RuntimeDigest {
			t.Fatal("runtime pin could not be confirmed")
		}
	default:
		t.Fatal("unknown probe")
	}
}
