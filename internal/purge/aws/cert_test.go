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
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	acmtypes "github.com/aws/aws-sdk-go-v2/service/acm/types"
	purgecore "lvx-deploy/internal/purge"
	"testing"
)

type certFake struct {
	project string
	deleted bool
}

func (f *certFake) ListTagsForCertificate(context.Context, *acm.ListTagsForCertificateInput, ...func(*acm.Options)) (*acm.ListTagsForCertificateOutput, error) {
	return &acm.ListTagsForCertificateOutput{Tags: []acmtypes.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String(f.project)}}}, nil
}
func (f *certFake) DeleteCertificate(context.Context, *acm.DeleteCertificateInput, ...func(*acm.Options)) (*acm.DeleteCertificateOutput, error) {
	f.deleted = true
	return &acm.DeleteCertificateOutput{}, nil
}
func TestDeleteCertificateRequiresMatchingOwnership(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	id := "arn:aws:acm:us-west-2:123456789012:certificate/id"
	f := &certFake{project: "prj-other123"}
	if err := DeleteProjectCertificate(context.Background(), f, scope, id); err == nil || f.deleted {
		t.Fatal("expected ownership refusal")
	}
	f.project = scope.ProjectID
	if err := DeleteProjectCertificate(context.Background(), f, scope, id); err != nil || !f.deleted {
		t.Fatalf("expected deletion: %v", err)
	}
}
