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
	"fmt"
	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	acmtypes "github.com/aws/aws-sdk-go-v2/service/acm/types"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
)

type certificateReader interface {
	ListCertificates(context.Context, *acm.ListCertificatesInput, ...func(*acm.Options)) (*acm.ListCertificatesOutput, error)
	ListTagsForCertificate(context.Context, *acm.ListTagsForCertificateInput, ...func(*acm.Options)) (*acm.ListTagsForCertificateOutput, error)
}

func certificateCandidates(ctx context.Context, projectID string, c certificateReader) (map[string]struct{}, error) {
	found := map[string]struct{}{}
	var token *string
	for {
		page, err := c.ListCertificates(ctx, &acm.ListCertificatesInput{NextToken: token, Includes: &acmtypes.Filters{KeyTypes: acmtypes.KeyAlgorithm("").Values()}})
		if err != nil {
			return nil, fmt.Errorf("list certificates: %w", err)
		}
		if page == nil {
			return nil, fmt.Errorf("empty certificate listing")
		}
		for _, cert := range page.CertificateSummaryList {
			id := sdk.ToString(cert.CertificateArn)
			if id == "" {
				return nil, fmt.Errorf("certificate missing ARN")
			}
			out, err := c.ListTagsForCertificate(ctx, &acm.ListTagsForCertificateInput{CertificateArn: sdk.String(id)})
			if err != nil {
				return nil, fmt.Errorf("read certificate tags: %w", err)
			}
			if out == nil {
				return nil, fmt.Errorf("empty certificate tag response")
			}
			tags := map[string]string{}
			for _, tag := range out.Tags {
				tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
			}
			if awstags.BelongsToDeployProject(tags, projectID) {
				found["certificate\t"+id] = struct{}{}
			}
		}
		if page.NextToken == nil || sdk.ToString(page.NextToken) == "" {
			break
		}
		if sdk.ToString(page.NextToken) == sdk.ToString(token) {
			return nil, fmt.Errorf("invalid certificate pagination")
		}
		token = page.NextToken
	}
	return found, nil
}
