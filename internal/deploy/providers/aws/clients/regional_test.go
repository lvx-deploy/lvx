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

package clients

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"testing"
)

type markerCredentials struct{}

func (*markerCredentials) Retrieve(context.Context) (aws.Credentials, error) {
	return aws.Credentials{AccessKeyID: "test", SecretAccessKey: "test"}, nil
}

func TestNewUsesExplicitRegionAndPreparedCredentials(t *testing.T) {
	credentials := &markerCredentials{}
	cfg := aws.Config{Region: "us-east-1", Credentials: credentials}
	scoped, err := New(cfg, "us-west-2")
	if err != nil {
		t.Fatal(err)
	}
	regions := []string{scoped.EC2.Options().Region, scoped.ELBV2.Options().Region, scoped.ACM.Options().Region, scoped.S3.Options().Region, scoped.IAM.Options().Region, scoped.ECR.Options().Region, scoped.AutoScaling.Options().Region, scoped.CloudWatchLogs.Options().Region, scoped.WAF.Options().Region}
	for _, region := range regions {
		if region != "us-west-2" {
			t.Fatalf("client region=%q", region)
		}
	}
	if scoped.EC2.Options().Credentials != credentials || scoped.IAM.Options().Credentials != credentials || scoped.S3.Options().Credentials != credentials {
		t.Fatal("prepared credentials were replaced")
	}
	if cfg.Region != "us-east-1" {
		t.Fatalf("input config mutated: %q", cfg.Region)
	}
}

func TestNewRejectsMissingOrMalformedScope(t *testing.T) {
	cfg := aws.Config{Credentials: &markerCredentials{}}
	for _, region := range []string{"", " us-west-2", "us west 2", "incorrect"} {
		if _, err := New(cfg, region); err == nil {
			t.Errorf("accepted %q", region)
		}
	}
}
