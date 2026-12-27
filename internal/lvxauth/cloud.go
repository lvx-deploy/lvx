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

package lvxauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

// CloudLoadConfig identifies the S3 auth manifest and AWS region.
type CloudLoadConfig struct {
	Region    string
	Bucket    string
	ServiceID string
}

// S3API is the S3 surface used to fetch auth manifests.
type S3API interface {
	GetObject(ctx context.Context, params *s3.GetObjectInput, optFns ...func(*s3.Options)) (*s3.GetObjectOutput, error)
}

// SecretsAPI is the Secrets Manager surface used to resolve key tokens.
type SecretsAPI interface {
	GetSecretValue(ctx context.Context, params *secretsmanager.GetSecretValueInput, optFns ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error)
}

// LoadAllowlistCloud fetches the service auth manifest from S3 and resolves
// secret_arn values via Secrets Manager into an in-memory Allowlist.
//
// Endpoints with require_auth and zero usable keys are allowed: the proxy
// rejects all requests for those endpoints (401). Failing the load instead
// would leave a stale allowlist in place after the last key is deleted.
func LoadAllowlistCloud(ctx context.Context, cfg CloudLoadConfig, s3Client S3API, secrets SecretsAPI) (*Allowlist, error) {
	manifest, err := fetchServiceAuthManifest(ctx, cfg, s3Client)
	if err != nil {
		return nil, err
	}
	return allowlistFromManifest(ctx, manifest, secrets)
}

// fetchServiceAuthManifest loads the ARN-only auth.json from S3 (no SM calls).
func fetchServiceAuthManifest(ctx context.Context, cfg CloudLoadConfig, s3Client S3API) (common.ServiceAuthManifest, error) {
	if cfg.Bucket == "" || cfg.ServiceID == "" {
		return common.ServiceAuthManifest{}, fmt.Errorf("cloud auth load requires bucket and service_id")
	}
	if s3Client == nil {
		return common.ServiceAuthManifest{}, fmt.Errorf("cloud auth load requires an S3 client")
	}

	key := defaults.ServiceAuthManifestKey(cfg.ServiceID)
	out, err := s3Client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(cfg.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isAuthManifestObjectMissing(err) {
			return common.ServiceAuthManifest{
				ServiceID: cfg.ServiceID,
				Endpoints: []common.EndpointAuthRule{},
			}, nil
		}
		return common.ServiceAuthManifest{}, fmt.Errorf("get auth manifest s3://%s/%s: %w", cfg.Bucket, key, err)
	}
	defer out.Body.Close()
	body, err := io.ReadAll(out.Body)
	if err != nil {
		return common.ServiceAuthManifest{}, fmt.Errorf("read auth manifest: %w", err)
	}

	var manifest common.ServiceAuthManifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		return common.ServiceAuthManifest{}, fmt.Errorf("decode auth manifest: %w", err)
	}
	return manifest, nil
}

// allowlistFromManifest resolves secret_arn values into plaintext tokens.
func allowlistFromManifest(ctx context.Context, manifest common.ServiceAuthManifest, secrets SecretsAPI) (*Allowlist, error) {
	if secrets == nil {
		return nil, fmt.Errorf("cloud auth load requires a Secrets Manager client")
	}

	al := &Allowlist{
		ServiceID:    manifest.ServiceID,
		Revision:     manifest.Revision,
		UsageLogging: manifest.UsageLogging,
		Endpoints:    make([]EndpointRule, 0, len(manifest.Endpoints)),
	}

	for _, ep := range manifest.Endpoints {
		rule := EndpointRule{
			EndpointID:            ep.EndpointID,
			PathPrefix:            normalizePathPrefix(ep.PathPrefix),
			Hostname:              strings.TrimSpace(strings.ToLower(ep.Hostname)),
			RequireAuth:           ep.RequireAuth,
			PublicRateLimitPerMin: ep.PublicRateLimitPerMin,
			Keys:                  []KeyRule{},
		}
		for _, k := range ep.Keys {
			arn := strings.TrimSpace(k.SecretARN)
			if arn == "" {
				al.Incomplete = true
				continue
			}
			token, err := resolveSecretToken(ctx, secrets, arn)
			if err != nil {
				// Skip deleted/unreadable secrets so a reload can drop revoked
				// keys instead of aborting and keeping a stale allowlist.
				fmt.Fprintf(os.Stderr, "lvx-auth: skip key %q: %v\n", k.KeyID, err)
				al.Incomplete = true
				continue
			}
			if token == "" {
				al.Incomplete = true
				continue
			}
			rate := k.RateLimitPerMin
			if rate < 1 {
				rate = 1
			}
			rule.Keys = append(rule.Keys, KeyRule{
				KeyID:           k.KeyID,
				Token:           token,
				RateLimitPerMin: rate,
			})
		}
		al.Endpoints = append(al.Endpoints, rule)
	}
	return al, nil
}

func isAuthManifestObjectMissing(err error) bool {
	var noKey *s3types.NoSuchKey
	var notFound *s3types.NotFound
	return errors.As(err, &noKey) || errors.As(err, &notFound)
}

func resolveSecretToken(ctx context.Context, secrets SecretsAPI, arn string) (string, error) {
	out, err := secrets.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
		SecretId: aws.String(arn),
	})
	if err != nil {
		return "", err
	}
	if out.SecretString != nil {
		return strings.TrimSpace(*out.SecretString), nil
	}
	if len(out.SecretBinary) > 0 {
		return strings.TrimSpace(string(out.SecretBinary)), nil
	}
	return "", nil
}

// NewDefaultCloudClients builds S3 and Secrets Manager clients for region.
func NewDefaultCloudClients(ctx context.Context, region string) (S3API, SecretsAPI, error) {
	if region == "" {
		return nil, nil, fmt.Errorf("AWS region is required for cloud auth load")
	}
	awsCfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return nil, nil, fmt.Errorf("load AWS config: %w", err)
	}
	return s3.NewFromConfig(awsCfg), secretsmanager.NewFromConfig(awsCfg), nil
}
