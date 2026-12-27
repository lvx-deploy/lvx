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
	"github.com/aws/aws-sdk-go-v2/service/s3"
	types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"testing"
)

type storageFake struct{}

func (storageFake) ListBuckets(_ context.Context, in *s3.ListBucketsInput, _ ...func(*s3.Options)) (*s3.ListBucketsOutput, error) {
	if in.ContinuationToken == nil {
		return &s3.ListBucketsOutput{ContinuationToken: aws.String("next"), Buckets: []types.Bucket{{Name: aws.String("lvx-deploy-123456789012-us-west-2-prj-test1234")}}}, nil
	}
	return &s3.ListBucketsOutput{Buckets: []types.Bucket{{Name: aws.String("other-prj-test1234")}}}, nil
}
func (storageFake) GetBucketLocation(context.Context, *s3.GetBucketLocationInput, ...func(*s3.Options)) (*s3.GetBucketLocationOutput, error) {
	return &s3.GetBucketLocationOutput{LocationConstraint: types.BucketLocationConstraint("us-west-2")}, nil
}
func (storageFake) GetBucketTagging(context.Context, *s3.GetBucketTaggingInput, ...func(*s3.Options)) (*s3.GetBucketTaggingOutput, error) {
	return &s3.GetBucketTaggingOutput{TagSet: []types.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test1234")}}}, nil
}
func TestStorageCandidatesPaginatesAndBlocksUnexpectedName(t *testing.T) {
	o := options{projectID: "prj-test1234", accountID: "123456789012", region: "us-west-2"}
	got, err := storageCandidates(context.Background(), o, storageFake{})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"project_storage_bucket\tlvx-deploy-123456789012-us-west-2-prj-test1234", "unclassified_bucket\tother-prj-test1234"} {
		if _, ok := got[key]; !ok {
			t.Errorf("missing %s", key)
		}
	}
}
