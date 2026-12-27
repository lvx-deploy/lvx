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

package purge

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	types "github.com/aws/aws-sdk-go-v2/service/acm/types"
	"testing"
)

type certDiscoveryFake struct{}

func (certDiscoveryFake) ListCertificates(_ context.Context, in *acm.ListCertificatesInput, _ ...func(*acm.Options)) (*acm.ListCertificatesOutput, error) {
	if in.Includes == nil || len(in.Includes.KeyTypes) < 2 {
		panic("expected all key algorithms")
	}
	if in.NextToken == nil {
		return &acm.ListCertificatesOutput{NextToken: aws.String("next")}, nil
	}
	return &acm.ListCertificatesOutput{CertificateSummaryList: []types.CertificateSummary{{CertificateArn: aws.String("cert")}}}, nil
}
func (certDiscoveryFake) ListTagsForCertificate(context.Context, *acm.ListTagsForCertificateInput, ...func(*acm.Options)) (*acm.ListTagsForCertificateOutput, error) {
	return &acm.ListTagsForCertificateOutput{Tags: []types.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test1234")}}}, nil
}
func TestCertificateCandidatesPaginates(t *testing.T) {
	got, err := certificateCandidates(context.Background(), "prj-test1234", certDiscoveryFake{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["certificate\tcert"]; !ok {
		t.Fatalf("missing cert: %v", got)
	}
}
