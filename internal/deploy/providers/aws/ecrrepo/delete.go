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

package ecrrepo

import (
	"context"
	"errors"
	"fmt"
	"lvx-deploy/internal/awsapierr"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	ecrtypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
)

const (
	deleteBatchSize = 100
	deleteMaxPasses = 10
)

// API is the ECR subset required to empty and delete a repository.
type API interface {
	ListImages(ctx context.Context, params *ecr.ListImagesInput, optFns ...func(*ecr.Options)) (*ecr.ListImagesOutput, error)
	BatchDeleteImage(ctx context.Context, params *ecr.BatchDeleteImageInput, optFns ...func(*ecr.Options)) (*ecr.BatchDeleteImageOutput, error)
	DeleteRepository(ctx context.Context, params *ecr.DeleteRepositoryInput, optFns ...func(*ecr.Options)) (*ecr.DeleteRepositoryOutput, error)
}

// RepositoryDeleter is the ECR subset needed for a forced cache deletion.
type RepositoryDeleter interface {
	DeleteRepository(ctx context.Context, params *ecr.DeleteRepositoryInput, optFns ...func(*ecr.Options)) (*ecr.DeleteRepositoryOutput, error)
}

// DeleteForced removes a cache repository and its images. An empty registry ID
// uses the current AWS account. Callers must establish ownership before calling.
func DeleteForced(ctx context.Context, client RepositoryDeleter, registryID, repositoryName string) error {
	input := &ecr.DeleteRepositoryInput{RepositoryName: awssdk.String(repositoryName), Force: true}
	if registryID != "" {
		input.RegistryId = awssdk.String(registryID)
	}
	_, err := client.DeleteRepository(ctx, input)
	if err != nil {
		var notFound *ecrtypes.RepositoryNotFoundException
		if errors.As(err, &notFound) || awsapierr.HasCode(err, "RepositoryNotFoundException") {
			return nil
		}
		return fmt.Errorf("deleting cached ECR repository %q: %w", repositoryName, err)
	}
	return nil
}

// Delete removes all images from an ECR repository and then deletes the repository.
// Pull-through cache repos often retain digest-only ("untagged") images after the
// tagged manifest is removed; multiple list/delete passes are required to empty them.
func Delete(ctx context.Context, ecrClient API, repositoryName string) error {
	return DeleteForRegistry(ctx, ecrClient, "", repositoryName)
}

// DeleteForRegistry empties and deletes a repository in the specified registry.
func DeleteForRegistry(ctx context.Context, ecrClient API, registryID, repositoryName string) error {
	if repositoryName == "" {
		return nil
	}

	for pass := 0; pass < deleteMaxPasses; pass++ {
		imageIDs, err := listAllImages(ctx, ecrClient, registryID, repositoryName)
		if err != nil {
			return err
		}
		if len(imageIDs) == 0 {
			break
		}
		for i := 0; i < len(imageIDs); i += deleteBatchSize {
			end := i + deleteBatchSize
			if end > len(imageIDs) {
				end = len(imageIDs)
			}
			if err := batchDeleteImages(ctx, ecrClient, registryID, repositoryName, imageIDs[i:end]); err != nil {
				return err
			}
		}
	}

	return DeleteForced(ctx, ecrClient, registryID, repositoryName)
}

func listAllImages(ctx context.Context, ecrClient API, registryID, repositoryName string) ([]ecrtypes.ImageIdentifier, error) {
	var imageIDs []ecrtypes.ImageIdentifier
	var nextToken *string
	for {
		input := &ecr.ListImagesInput{
			RepositoryName: awssdk.String(repositoryName),
			MaxResults:     awssdk.Int32(1000),
			NextToken:      nextToken,
		}
		if registryID != "" {
			input.RegistryId = awssdk.String(registryID)
		}
		listOut, err := ecrClient.ListImages(ctx, input)
		if err != nil {
			var notFound *ecrtypes.RepositoryNotFoundException
			if errors.As(err, &notFound) {
				return nil, nil
			}
			return nil, fmt.Errorf("listing images in cached ECR repository %q: %w", repositoryName, err)
		}
		imageIDs = append(imageIDs, listOut.ImageIds...)
		if listOut.NextToken == nil {
			break
		}
		nextToken = listOut.NextToken
	}
	return imageIDs, nil
}

func batchDeleteImages(ctx context.Context, ecrClient API, registryID, repositoryName string, imageIDs []ecrtypes.ImageIdentifier) error {
	if len(imageIDs) == 0 {
		return nil
	}
	input := &ecr.BatchDeleteImageInput{
		RepositoryName: awssdk.String(repositoryName),
		ImageIds:       imageIDs,
	}
	if registryID != "" {
		input.RegistryId = awssdk.String(registryID)
	}
	_, err := ecrClient.BatchDeleteImage(ctx, input)
	if err != nil {
		var notFound *ecrtypes.RepositoryNotFoundException
		if errors.As(err, &notFound) {
			return nil
		}
		return fmt.Errorf("deleting images from cached ECR repository %q: %w", repositoryName, err)
	}
	return nil
}
