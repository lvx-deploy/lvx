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
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/wafv2"
	waftypes "github.com/aws/aws-sdk-go-v2/service/wafv2/types"
)

type fakeWAF struct{}

func (fakeWAF) ListWebACLs(_ context.Context, in *wafv2.ListWebACLsInput, _ ...func(*wafv2.Options)) (*wafv2.ListWebACLsOutput, error) {
	if in.NextMarker != nil {
		return &wafv2.ListWebACLsOutput{WebACLs: []waftypes.WebACLSummary{{ARN: aws.String("arn:foreign")}}}, nil
	}
	return &wafv2.ListWebACLsOutput{NextMarker: aws.String("next"), WebACLs: []waftypes.WebACLSummary{{ARN: aws.String("arn:project")}}}, nil
}

type brokenWAF struct{ fakeWAF }

func (brokenWAF) ListTagsForResource(context.Context, *wafv2.ListTagsForResourceInput, ...func(*wafv2.Options)) (*wafv2.ListTagsForResourceOutput, error) {
	return nil, errors.New("access denied")
}

func TestWAFCandidatesRejectsIncompleteTagScan(t *testing.T) {
	got, err := wafCandidates(context.Background(), "prj-htd6bevg", brokenWAF{})
	if err == nil || !strings.Contains(err.Error(), "access denied") || got != nil {
		t.Fatalf("expected incomplete scan error, got %v and %v", err, got)
	}
}
func (fakeWAF) ListTagsForResource(_ context.Context, in *wafv2.ListTagsForResourceInput, _ ...func(*wafv2.Options)) (*wafv2.ListTagsForResourceOutput, error) {
	project := "prj-htd6bevg"
	if aws.ToString(in.ResourceARN) == "arn:foreign" {
		project = "prj-other123"
	}
	return &wafv2.ListTagsForResourceOutput{TagInfoForResource: &waftypes.TagInfoForResource{TagList: []waftypes.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String(project)}}}}, nil
}
func TestWAFCandidatesOnlyMatchingProject(t *testing.T) {
	got, err := wafCandidates(context.Background(), "prj-htd6bevg", fakeWAF{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("unexpected candidates %v", got)
	}
	if _, ok := got["waf_web_acl\tarn:project"]; !ok {
		t.Fatal("missing project ACL")
	}
}
