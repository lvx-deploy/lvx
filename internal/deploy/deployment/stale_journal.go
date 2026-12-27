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

package deployment

import (
	"fmt"
	"sort"
	"time"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

// StaleJournalEntry reports a journal resource handle in state that no longer
// exists in AWS (after the same reconcile logic used during deploy).
type StaleJournalEntry struct {
	ComponentKind string
	ComponentID   string
	ComponentName string
	ResourceKey   string
	ResourceRef   string
}

// CopyJournalResources returns a shallow copy of journal resource breadcrumbs.
func CopyJournalResources(journal *state.AWSDeployJournal) map[string]state.AWSDeployResource {
	if journal == nil || len(journal.Resources) == 0 {
		return map[string]state.AWSDeployResource{}
	}
	out := make(map[string]state.AWSDeployResource, len(journal.Resources))
	for key, res := range journal.Resources {
		out[key] = res
	}
	return out
}

// ResourceRefDisplay returns the primary handle from a journal resource entry.
func ResourceRefDisplay(res state.AWSDeployResource) string {
	if res.ARN != "" {
		return res.ARN
	}
	if res.ID != "" {
		return res.ID
	}
	return res.Name
}

// DiffStaleJournal compares journal breadcrumbs before and after AWS reconcile.
func DiffStaleJournal(
	before map[string]state.AWSDeployResource,
	after map[string]state.AWSDeployResource,
	componentKind string,
	componentID string,
	componentName string,
) []StaleJournalEntry {
	if len(before) == 0 {
		return nil
	}
	if after == nil {
		after = map[string]state.AWSDeployResource{}
	}

	var entries []StaleJournalEntry
	for key, res := range before {
		ref := ResourceRefDisplay(res)
		if ref == "" {
			continue
		}
		afterRes, ok := after[key]
		if ok && ResourceRefDisplay(afterRes) != "" {
			continue
		}
		entries = append(entries, StaleJournalEntry{
			ComponentKind: componentKind,
			ComponentID:   componentID,
			ComponentName: componentName,
			ResourceKey:   key,
			ResourceRef:   ref,
		})
	}
	SortStaleJournalEntries(entries)
	return entries
}

// SortStaleJournalEntries orders stale journal entries for stable display.
func SortStaleJournalEntries(entries []StaleJournalEntry) {
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].ComponentKind != entries[j].ComponentKind {
			return entries[i].ComponentKind < entries[j].ComponentKind
		}
		if entries[i].ComponentID != entries[j].ComponentID {
			return entries[i].ComponentID < entries[j].ComponentID
		}
		return entries[i].ResourceKey < entries[j].ResourceKey
	})
}

// MapNetworkJournalResources builds journal resource entries from a network deployment snapshot.
func MapNetworkJournalResources(deployment *NetworkDeployment) map[string]state.AWSDeployResource {
	return MapNetworkJournalResourcesFromDeployment(deployment, types.StepAWSDeployComplete, state.ResourceStatusPresent, "")
}

// MapNetworkJournalResourcesFromDeployment builds journal resource entries with explicit step metadata.
func MapNetworkJournalResourcesFromDeployment(deployment *NetworkDeployment, lastStep string, status state.ResourceStatus, errMsg string) map[string]state.AWSDeployResource {
	if deployment == nil {
		return map[string]state.AWSDeployResource{}
	}

	now := time.Now().UTC().Format(time.RFC3339)
	resources := make(map[string]state.AWSDeployResource)

	set := func(key, kind, id, arn, name string) {
		if id == "" && arn == "" && name == "" {
			return
		}
		r := state.AWSDeployResource{
			Kind:      kind,
			ID:        id,
			ARN:       arn,
			Name:      name,
			Status:    status,
			LastStep:  lastStep,
			UpdatedAt: now,
		}
		if errMsg != "" {
			r.Error = errMsg
		}
		resources[key] = r
	}

	res := deployment.Resources
	set(types.ResourceKeyVPC, "vpc", res["vpc_id"], "", "")
	set(types.ResourceKeyIGW, "igw", res["internet_gateway_id"], "", "")
	set(types.ResourceKeyALB, "alb", "", res["load_balancer_arn"], res["load_balancer_name"])
	if deployment.LoadBalancerURL != "" {
		r := resources[types.ResourceKeyALB]
		r.DNS = deployment.LoadBalancerURL
		resources[types.ResourceKeyALB] = r
	}
	set(types.ResourceKeyTargetGroup, "target_group", "", res["target_group_arn"], "")
	set(types.ResourceKeySecGroupALB, "security_group", res["alb_sg_id"], "", "")
	set(types.ResourceKeySecGroupBase, "security_group", res["base_sg_id"], "", "")
	set(types.ResourceKeyListenerHTTP, "listener", "", deployment.ListenerARN, "")
	set(types.ResourceKeyListenerHTTPS, "listener", "", deployment.ListenerHTTPSARN, "")
	set(types.ResourceKeyEdgeWAF, "waf_web_acl", "", res["web_acl_arn"], "")
	set(types.ResourceKeyStagingBucket, "s3_bucket", "", "", res["staging_bucket_name"])

	for i, subnetID := range deployment.PublicSubnetIDs {
		key := fmt.Sprintf("%s.%d", types.ResourceKeySubnetPublic, i)
		set(key, "subnet", subnetID, "", "")
	}
	for i, subnetID := range deployment.PrivateSubnetIDs {
		key := fmt.Sprintf("%s.%d", types.ResourceKeySubnetPrivate, i)
		set(key, "subnet", subnetID, "", "")
	}
	set(types.ResourceKeyRouteTable, "route_table", deployment.PublicRouteTableID, "", "")
	for i := 0; ; i++ {
		id, ok := res[fmt.Sprintf("private_route_table_id.%d", i)]
		if !ok {
			break
		}
		set(types.ResourceKeyRouteTablePrivateAt(i), "route_table", id, "", "")
	}
	for i := 0; ; i++ {
		id, ok := res[fmt.Sprintf("nat_eip_allocation_id.%d", i)]
		if !ok {
			break
		}
		set(types.ResourceKeyNATEIPAt(i), "elastic_ip", id, "", "")
	}
	for i := 0; ; i++ {
		id, ok := res[fmt.Sprintf("nat_gateway_id.%d", i)]
		if !ok {
			break
		}
		set(types.ResourceKeyNATGatewayAt(i), "nat_gateway", id, "", "")
	}

	return resources
}

// MapServiceJournalResources builds journal resource entries from a service deployment snapshot.
func MapServiceJournalResources(dep *ServiceDeployment) map[string]state.AWSDeployResource {
	return MapServiceJournalResourcesFromDeployment(dep, types.StepAWSServiceDeployComplete, state.ResourceStatusPresent, "")
}

// MapServiceJournalResourcesFromDeployment builds journal resource entries with explicit step metadata.
func MapServiceJournalResourcesFromDeployment(dep *ServiceDeployment, lastStep string, status state.ResourceStatus, errMsg string) map[string]state.AWSDeployResource {
	if dep == nil {
		return map[string]state.AWSDeployResource{}
	}

	now := time.Now().UTC().Format(time.RFC3339)
	resources := make(map[string]state.AWSDeployResource)

	set := func(key, kind, id, arn, name string) {
		if id == "" && arn == "" && name == "" {
			return
		}
		r := state.AWSDeployResource{
			Kind:      kind,
			ID:        id,
			ARN:       arn,
			Name:      name,
			Status:    status,
			LastStep:  lastStep,
			UpdatedAt: now,
		}
		if errMsg != "" {
			r.Error = errMsg
		}
		resources[key] = r
	}

	res := dep.Resources
	set(types.ResourceKeyServiceIAMRole, "iam_role", "", res[types.ResourceKeyServiceIAMRole], "")
	set(types.ResourceKeyServiceLogGroup, "log_group", "", "", res[types.ResourceKeyServiceLogGroup])
	set(types.ResourceKeyServiceUsageLogGroup, "log_group", "", "", res[types.ResourceKeyServiceUsageLogGroup])
	set(types.ResourceKeyServiceSG, "security_group", res[types.ResourceKeyServiceSG], "", "")
	set(types.ResourceKeyServiceTG, "target_group", "", res[types.ResourceKeyServiceTG], "")
	set(types.ResourceKeyServiceLT, "launch_template", res[types.ResourceKeyServiceLT], "", "")
	set(types.ResourceKeyServiceASG, "asg", "", "", res[types.ResourceKeyServiceASG])
	set(types.ResourceKeyServiceBootstrapListenerRule, "listener_rule", "", res[types.ResourceKeyServiceBootstrapListenerRule], "")

	return resources
}

// MapEndpointJournalResources builds journal resource entries from an endpoint deployment snapshot.
func MapEndpointJournalResources(dep *EndpointDeployment) map[string]state.AWSDeployResource {
	return MapEndpointJournalResourcesFromDeployment(dep, types.StepAWSEndpointDeployComplete, state.ResourceStatusPresent, "")
}

// MapEndpointJournalResourcesFromDeployment builds journal resource entries with explicit step metadata.
func MapEndpointJournalResourcesFromDeployment(dep *EndpointDeployment, lastStep string, status state.ResourceStatus, errMsg string) map[string]state.AWSDeployResource {
	if dep == nil {
		return nil
	}
	now := dep.UpdatedAt
	resources := map[string]state.AWSDeployResource{}
	set := func(key, kind, id, arn, name string) {
		if id == "" && arn == "" && name == "" {
			return
		}
		r := state.AWSDeployResource{
			Kind:      kind,
			ID:        id,
			ARN:       arn,
			Name:      name,
			Status:    status,
			LastStep:  lastStep,
			UpdatedAt: now,
		}
		if errMsg != "" {
			r.Error = errMsg
		}
		resources[key] = r
	}

	set(types.ResourceKeyEndpointListenerRule, "listener_rule", "", dep.ListenerRuleARN, "")
	set(types.ResourceKeyEndpointListener, "listener", "", dep.ListenerARN, "")
	set(types.ResourceKeyEndpointTargetGroup, "target_group", "", dep.TargetGroupARN, "")
	set(types.ResourceKeyEndpointCertificate, "certificate", "", dep.CertificateARN, "")
	return resources
}
