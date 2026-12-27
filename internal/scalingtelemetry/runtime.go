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

package scalingtelemetry

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/ec2/imds"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// RunCloud initializes instance identity and AWS clients asynchronously from
// the request path. Temporary metadata failures retry without stopping auth.
func RunCloud(ctx context.Context, region string, cfg Config, sample func() (float64, time.Time, bool), diagnostics io.Writer) {
	for ctx.Err() == nil {
		initCtx, cancel := context.WithTimeout(ctx, CallTimeout)
		awsCfg, err := config.LoadDefaultConfig(initCtx, config.WithRegion(region))
		if err == nil {
			var result *imds.GetMetadataOutput
			result, err = imds.NewFromConfig(awsCfg).GetMetadata(initCtx, &imds.GetMetadataInput{Path: "instance-id"})
			if err == nil && (result == nil || result.Content == nil) {
				err = fmt.Errorf("instance identity is unavailable")
			}
			if err == nil {
				var body []byte
				body, err = io.ReadAll(io.LimitReader(result.Content, 129))
				_ = result.Content.Close()
				if err == nil && len(body) <= 128 {
					cfg.InstanceID = strings.TrimSpace(string(body))
					err = cfg.Validate()
				} else if err == nil {
					err = fmt.Errorf("instance identity is too long")
				}
			}
		}
		cancel()
		if err == nil {
			adapter := AWS{Config: cfg, S3: s3.NewFromConfig(awsCfg), ELB: elasticloadbalancingv2.NewFromConfig(awsCfg), CW: cloudwatch.NewFromConfig(awsCfg), Now: time.Now}
			Run(ctx, adapter, sample, diagnostics)
			return
		}
		if diagnostics != nil && ctx.Err() == nil {
			fmt.Fprintf(diagnostics, "lvx-auth: scaling telemetry initialization unavailable: %v\n", err)
		}
		timer := time.NewTimer(30 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
