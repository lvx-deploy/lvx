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

	purgecore "lvx-deploy/internal/purge"
)

// InventoryScanner returns an independently discovered and verified inventory.
// It must identify incomplete or unsupported discovery with Complete=false.
type InventoryScanner interface {
	Scan(context.Context, purgecore.Scope) (purgecore.Inventory, error)
}

// Backend binds a verified AWS session and scanner to purge operations.
// The caller must resolve the session identity and region before construction.
// Unimplemented resource types are rejected rather than silently skipped.
type Backend struct {
	scope             purgecore.Scope
	images            ImageAPI
	buckets           BucketAPI
	ecr               ECRAPI
	secrets           SecretAPI
	logs              LogsAPI
	iam               IAMAPI
	waf               WAFAPI
	edge              EdgeAPI
	asg               AutoScalingAPI
	network           NetworkAPI
	cert              CertificateAPI
	stack             StackAPI
	profiles          ProfileAPI
	approvedResources map[string]struct{}
	approvedInstances map[string]string
	scanner           InventoryScanner
}

// SetApprovedInventory binds indirect EC2 changes to reviewed targets.
func (b *Backend) SetApprovedInventory(inventory purgecore.Inventory) error {
	if b == nil || inventory.Scope != b.scope || !inventory.Complete {
		return fmt.Errorf("cannot bind incomplete or mismatched purge inventory")
	}
	approved := make(map[string]struct{})
	instances := make(map[string]string)
	for _, resource := range inventory.Resources {
		if !resource.Verified || resource.Stage <= 0 || !b.supportsDeletion(resource.Type) {
			return fmt.Errorf("cannot bind unverified or unsupported purge target")
		}
		approved[resource.ID] = struct{}{}
		if resource.Type == "service_instance" || resource.Type == "ephemeral_instance" {
			instances[resource.ID] = resource.Type
		}
	}
	b.approvedResources = approved
	b.approvedInstances = instances
	return nil
}

// WithProfiles enables deletion of verified, empty project instance profiles.
func (b *Backend) WithProfiles(client ProfileAPI) *Backend {
	if b != nil {
		b.profiles = client
	}
	return b
}

// WithCertificate enables independently verified ACM certificate cleanup.
func (b *Backend) WithCertificate(client CertificateAPI) *Backend {
	if b != nil {
		b.cert = client
	}
	return b
}

// WithStack enables independently verified bootstrap stack cleanup.
func (b *Backend) WithStack(client StackAPI) *Backend {
	if b != nil {
		b.stack = client
	}
	return b
}

// WithNetwork enables independently verified EC2 cleanup.
func (b *Backend) WithNetwork(client NetworkAPI) *Backend {
	if b != nil {
		b.network = client
	}
	return b
}

// WithAutoScaling enables verified service group cleanup.
func (b *Backend) WithAutoScaling(client AutoScalingAPI) *Backend {
	if b != nil {
		b.asg = client
	}
	return b
}

// WithEdge enables independently verified load balancer resource cleanup.
func (b *Backend) WithEdge(client EdgeAPI) *Backend {
	if b != nil {
		b.edge = client
	}
	return b
}

// WithWAF enables independently verified regional web ACL cleanup.
func (b *Backend) WithWAF(client WAFAPI) *Backend {
	if b != nil {
		b.waf = client
	}
	return b
}

// WithIAM enables independently verified project role and profile cleanup.
func (b *Backend) WithIAM(client IAMAPI) *Backend {
	if b != nil {
		b.iam = client
	}
	return b
}

// WithSecrets enables independently verified project secret cleanup.
func (b *Backend) WithSecrets(client SecretAPI) *Backend {
	if b != nil {
		b.secrets = client
	}
	return b
}

// WithLogs enables independently verified project log group cleanup.
func (b *Backend) WithLogs(client LogsAPI) *Backend {
	if b != nil {
		b.logs = client
	}
	return b
}

// WithECR enables purge of project runtime cache repositories and rules.
func (b *Backend) WithECR(client ECRAPI) *Backend {
	if b != nil {
		b.ecr = client
	}
	return b
}

func NewBackend(scope purgecore.Scope, images ImageAPI, buckets BucketAPI, scanner InventoryScanner) (*Backend, error) {
	if scope.AccountID == "" || scope.Region == "" || scope.ProjectID == "" || images == nil || buckets == nil || scanner == nil {
		return nil, fmt.Errorf("verified purge scope, AWS clients, and scanner are required")
	}
	return &Backend{scope: scope, images: images, buckets: buckets, scanner: scanner}, nil
}

func (b *Backend) Scan(ctx context.Context, scope purgecore.Scope) (purgecore.Inventory, error) {
	if b == nil || scope != b.scope {
		return purgecore.Inventory{}, fmt.Errorf("purge AWS scope does not match the bound session")
	}
	result, err := b.scanner.Scan(ctx, scope)
	if err != nil {
		return purgecore.Inventory{}, err
	}
	if result.Scope != scope {
		return purgecore.Inventory{}, fmt.Errorf("purge inventory does not match the bound AWS scope")
	}
	for _, resource := range result.Resources {
		if !b.supportsDeletion(resource.Type) {
			result.Complete = false
		}
	}
	return result, nil
}

func (b *Backend) supportsDeletion(kind string) bool {
	return kind == "ami" || kind == "snapshot" || kind == "project_storage_bucket" ||
		(b.ecr != nil && (kind == "ecr_repository" || kind == "ecr_pull_through_rule" || kind == "ecr_repository_creation_template")) ||
		(b.secrets != nil && kind == "secret") || (b.logs != nil && kind == "log_group") ||
		(b.iam != nil && kind == "iam_role") || (b.waf != nil && kind == "waf_web_acl") ||
		(b.edge != nil && (kind == "listener_rule" || kind == "listener" || kind == "load_balancer" || kind == "target_group")) ||
		(b.asg != nil && b.network != nil && kind == "auto_scaling_group") ||
		(b.network != nil && supportsNetwork(kind)) || (b.cert != nil && kind == "certificate") ||
		(b.stack != nil && kind == "bootstrap_stack") || (b.profiles != nil && kind == "instance_profile")
}

func supportsNetwork(kind string) bool {
	switch kind {
	case "launch_template", "volume", "network_interface", "ephemeral_instance", "service_instance", "nat_gateway", "nat_eip", "security_group", "route_table", "subnet", "internet_gateway", "vpc":
		return true
	default:
		return false
	}
}

func (b *Backend) Delete(ctx context.Context, scope purgecore.Scope, resource purgecore.Resource) (bool, error) {
	if b == nil || scope != b.scope {
		return false, fmt.Errorf("purge AWS scope does not match the bound session")
	}
	if !resource.Verified || resource.Stage <= 0 || resource.ID == "" {
		return false, fmt.Errorf("resource ownership or deletion order is not verified")
	}
	switch resource.Type {
	case "ami":
		return false, DeleteAMI(ctx, b.images, scope.ProjectID, resource.ID)
	case "snapshot":
		return false, DeleteSnapshot(ctx, b.images, scope.ProjectID, resource.ID)
	case "project_storage_bucket":
		return false, DeleteProjectBucket(ctx, b.buckets, scope.AccountID, scope.Region, scope.ProjectID, resource.ID)
	case "ecr_repository":
		return false, DeleteRuntimeRepository(ctx, b.ecr, scope, resource.ID)
	case "ecr_repository_creation_template":
		return false, DeleteRuntimeTemplate(ctx, b.ecr, scope, resource.ID)
	case "ecr_pull_through_rule":
		return false, DeleteRuntimeRule(ctx, b.ecr, scope, resource.ID)
	case "secret":
		return false, DeleteProjectSecret(ctx, b.secrets, scope, resource.ID)
	case "log_group":
		return false, DeleteProjectLogGroup(ctx, b.logs, scope, resource.ID)
	case "iam_role":
		return false, DeleteProjectRole(ctx, b.iam, scope, resource.ID)
	case "waf_web_acl":
		return false, DeleteProjectWebACL(ctx, b.waf, scope, resource.ID)
	case "listener_rule", "listener", "load_balancer", "target_group":
		return DeleteProjectEdge(ctx, b.edge, scope, resource.Type, resource.ID)
	case "auto_scaling_group":
		return DeleteProjectASG(ctx, b.asg, b.network, scope, resource.ID, b.approvedResources, b.approvedInstances)
	case "certificate":
		return false, DeleteProjectCertificate(ctx, b.cert, scope, resource.ID)
	case "bootstrap_stack":
		return DeleteBootstrapStack(ctx, b.stack, scope, resource.ID)
	case "instance_profile":
		return false, DeleteEmptyProjectProfile(ctx, b.profiles, scope, resource.ID)
	case "launch_template", "volume", "network_interface", "ephemeral_instance", "service_instance", "nat_gateway", "nat_eip", "security_group", "route_table", "subnet", "internet_gateway", "vpc":
		return DeleteProjectEC2(ctx, b.network, scope, resource.Type, resource.ID, b.approvedResources)
	default:
		return false, fmt.Errorf("purge deletion is not implemented for resource type %q", resource.Type)
	}
}

var _ purgecore.Backend = (*Backend)(nil)
