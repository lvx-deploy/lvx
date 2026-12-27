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
	"strings"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/orphan"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	acmtypes "github.com/aws/aws-sdk-go-v2/service/acm/types"
)

// scanCertificates lists ACM certificates and reports project-managed certs whose
// ARN is not claimed by network.aws.edge.certificates in state.
func (s *Scanner) scanCertificates(ctx context.Context) ([]orphan.Record, int, error) {
	if s.acm == nil {
		return nil, 0, nil
	}

	summaries, err := s.listCertificateSummaries(ctx)
	if err != nil {
		return nil, 0, err
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, summary := range summaries {
		arn := aws.ToString(summary.CertificateArn)
		if arn == "" {
			continue
		}
		scanned++

		tagMap, err := s.certificateTagMap(ctx, arn)
		if err != nil {
			return nil, scanned, err
		}
		if !s.isProjectManagedCertificate(tagMap) {
			continue
		}
		if certificateARNClaimed(s.certificateARNs, arn) {
			continue
		}

		records = append(records, orphan.Record{
			Provider:      "aws",
			Region:        s.region,
			Service:       "acm",
			ResourceType:  "certificate",
			ResourceID:    arn,
			Name:          strings.TrimSpace(awstags.TagValue(tagMap, "hostname")),
			ComponentID:   "network",
			Reason:        orphan.ReasonCertificateNotInState,
			DeletionOrder: deletionOrderCertificate,
			Tags:          tagMap,
		})
	}
	return records, scanned, nil
}

func (s *Scanner) listCertificateSummaries(ctx context.Context) ([]acmtypes.CertificateSummary, error) {
	var (
		out       []acmtypes.CertificateSummary
		nextToken *string
	)
	for {
		resp, err := s.acm.ListCertificates(ctx, &acm.ListCertificatesInput{
			NextToken: nextToken,
		})
		if err != nil {
			return nil, fmt.Errorf("listing ACM certificates: %w", err)
		}
		out = append(out, resp.CertificateSummaryList...)
		if resp.NextToken == nil || aws.ToString(resp.NextToken) == "" {
			break
		}
		nextToken = resp.NextToken
	}
	return out, nil
}

func (s *Scanner) certificateTagMap(ctx context.Context, arn string) (map[string]string, error) {
	out, err := s.acm.ListTagsForCertificate(ctx, &acm.ListTagsForCertificateInput{
		CertificateArn: aws.String(arn),
	})
	if err != nil {
		return nil, fmt.Errorf("listing tags for ACM certificate %s: %w", arn, err)
	}
	tagMap := make(map[string]string, len(out.Tags))
	for _, tag := range out.Tags {
		key := aws.ToString(tag.Key)
		if key == "" {
			continue
		}
		tagMap[key] = aws.ToString(tag.Value)
	}
	return tagMap, nil
}

func (s *Scanner) isProjectManagedCertificate(tagMap map[string]string) bool {
	if !awstags.BelongsToDeployProject(tagMap, s.projectID) {
		return false
	}
	// Certificates are tagged as network resources (shared across endpoints).
	if component := strings.TrimSpace(awstags.TagValue(tagMap, "component")); component != "" && component != "network" {
		return false
	}
	return true
}

func certificateARNClaimed(claimed map[string]struct{}, arn string) bool {
	if _, ok := claimed[arn]; ok {
		return true
	}
	for c := range claimed {
		if strings.EqualFold(c, arn) {
			return true
		}
	}
	return false
}
