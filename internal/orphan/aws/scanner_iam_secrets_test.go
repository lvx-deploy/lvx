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

package aws

import (
	"context"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

type fakeSecretDescribeClient struct {
	out *secretsmanager.DescribeSecretOutput
	err error
}

func (f fakeSecretDescribeClient) DescribeSecret(
	context.Context,
	*secretsmanager.DescribeSecretInput,
	...func(*secretsmanager.Options),
) (*secretsmanager.DescribeSecretOutput, error) {
	return f.out, f.err
}

func TestDescribeManagedSecret_IgnoresPendingDeletion(t *testing.T) {
	t.Parallel()

	deletedAt := time.Now().UTC()
	scanner := &Scanner{secretsManager: fakeSecretDescribeClient{
		out: &secretsmanager.DescribeSecretOutput{
			ARN:         aws.String("arn:pending-delete"),
			DeletedDate: &deletedAt,
		},
	}}

	out, err := scanner.describeManagedSecret(context.Background(), "secret-name")
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	if out != nil {
		t.Fatalf("pending-deletion secret = %+v, want absent", out)
	}
}

func TestDescribeManagedSecret_ReturnsActiveSecret(t *testing.T) {
	t.Parallel()

	want := &secretsmanager.DescribeSecretOutput{ARN: aws.String("arn:active")}
	scanner := &Scanner{secretsManager: fakeSecretDescribeClient{out: want}}
	out, err := scanner.describeManagedSecret(context.Background(), "secret-name")
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	if out != want {
		t.Fatalf("active secret = %+v, want %+v", out, want)
	}
}
