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
	"fmt"
	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"lvx-deploy/internal/awsapierr"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	purgecore "lvx-deploy/internal/purge"
	"strings"
)

type CertificateAPI interface {
	ListTagsForCertificate(context.Context, *acm.ListTagsForCertificateInput, ...func(*acm.Options)) (*acm.ListTagsForCertificateOutput, error)
	DeleteCertificate(context.Context, *acm.DeleteCertificateInput, ...func(*acm.Options)) (*acm.DeleteCertificateOutput, error)
}

// DeleteProjectCertificate deletes only an owned certificate; it never detaches
// the certificate from another resource. AWS refuses while it remains in use.
func DeleteProjectCertificate(ctx context.Context, c CertificateAPI, scope purgecore.Scope, certificateARN string) error {
	if c == nil || scope.AccountID == "" || scope.Region == "" || scope.ProjectID == "" {
		return fmt.Errorf("verified certificate scope and client are required")
	}
	parsed, err := arn.Parse(certificateARN)
	if err != nil || parsed.Service != "acm" || parsed.Region != scope.Region || parsed.AccountID != scope.AccountID || !strings.HasPrefix(parsed.Resource, "certificate/") {
		return fmt.Errorf("certificate is outside the reviewed AWS scope")
	}
	out, err := c.ListTagsForCertificate(ctx, &acm.ListTagsForCertificateInput{CertificateArn: sdk.String(certificateARN)})
	if awsapierr.HasCode(err, "ResourceNotFoundException") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read certificate tags: %w", err)
	}
	if out == nil {
		return fmt.Errorf("cannot verify certificate tags")
	}
	tags := map[string]string{}
	for _, tag := range out.Tags {
		tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
	}
	if !awstags.BelongsToDeployProject(tags, scope.ProjectID) {
		return fmt.Errorf("certificate is not tagged as managed by this project")
	}
	_, err = c.DeleteCertificate(ctx, &acm.DeleteCertificateInput{CertificateArn: sdk.String(certificateARN)})
	if awsapierr.HasCode(err, "ResourceNotFoundException") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete project certificate: %w", err)
	}
	return nil
}
