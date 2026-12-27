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

	purgecore "lvx-deploy/internal/purge"

	"github.com/aws/aws-sdk-go-v2/aws"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type fakeInventory struct{ value purgecore.Inventory }

type imageInventory struct {
	scope  purgecore.Scope
	images *imageFake
}

func (f imageInventory) Scan(context.Context, purgecore.Scope) (purgecore.Inventory, error) {
	i := purgecore.Inventory{Scope: f.scope, Complete: true}
	if f.images.imageDeletes == 0 {
		i.Resources = []purgecore.Resource{{Type: "ami", ID: "ami-1", Stage: 1, Verified: true}}
	}
	return i, nil
}

func (f fakeInventory) Scan(context.Context, purgecore.Scope) (purgecore.Inventory, error) {
	return f.value, nil
}
func TestBackendMarksUnsupportedInventoryIncomplete(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	inventory := purgecore.Inventory{Scope: scope, Complete: true, Resources: []purgecore.Resource{{Type: "ami", ID: "ami-1", Stage: 1, Verified: true}, {Type: "vpc", ID: "vpc-1", Stage: 2, Verified: true}}}
	images, bucket := &imageFake{}, &bucketFake{}
	backend, err := NewBackend(scope, images, bucket, fakeInventory{inventory})
	if err != nil {
		t.Fatal(err)
	}
	got, err := backend.Scan(context.Background(), scope)
	if err != nil || got.Complete {
		t.Fatalf("expected incomplete, got %+v %v", got, err)
	}
	if _, err = purgecore.Execute(context.Background(), backend, inventory, scope.ProjectID); err == nil || images.imageDeletes != 0 || bucket.bucketDeleted {
		t.Fatalf("expected refusal before deletion: %v", err)
	}
}
func TestBackendRejectsScopeMismatchAndUnsupportedType(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	backend, err := NewBackend(scope, &imageFake{}, &bucketFake{}, fakeInventory{purgecore.Inventory{Scope: scope}})
	if err != nil {
		t.Fatal(err)
	}
	wrong := scope
	wrong.AccountID = "999999999999"
	if _, err = backend.Scan(context.Background(), wrong); err == nil {
		t.Fatal("expected scope mismatch")
	}
	if _, err = backend.Delete(context.Background(), scope, purgecore.Resource{Type: "vpc", ID: "vpc-1", Stage: 1, Verified: true}); err == nil {
		t.Fatal("expected unsupported type")
	}
}

func TestBackendExecutesReviewedImageWithoutDeletingSnapshot(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	images := &imageFake{image: ec2types.Image{ImageId: aws.String("ami-1"), Tags: tags(scope.ProjectID)}}
	scanner := imageInventory{scope: scope, images: images}
	backend, err := NewBackend(scope, images, &bucketFake{}, scanner)
	if err != nil {
		t.Fatal(err)
	}
	reviewed, err := backend.Scan(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	result, err := purgecore.Execute(context.Background(), backend, reviewed, scope.ProjectID)
	if err != nil || len(result.Deleted) != 1 || images.imageDeletes != 1 || images.snapshotDeletes != 0 {
		t.Fatalf("unexpected result %+v, image client %+v, error %v", result, images, err)
	}
}
