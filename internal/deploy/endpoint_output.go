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

package deploy

import (
	"strings"

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/httprouting"
	"lvx-deploy/internal/types"
)

func serviceDeploySuccessInfo(service types.Service) deployment.ServiceDeploySuccessInfo {
	info := deployment.ServiceDeploySuccessInfo{ServiceID: service.ID}
	if journal := service.State.DeployJournal; journal != nil {
		resource := journal.Resources[types.ResourceKeyServiceASG]
		info.ASGName = strings.TrimSpace(resource.Name)
		if info.ASGName == "" {
			info.ASGName = strings.TrimSpace(resource.ID)
		}
	}
	return info
}

// DeriveEndpointBaseURL reconstructs the API base URL from endpoint plan/state when url was not persisted.
func DeriveEndpointBaseURL(endpoint types.Endpoint) string {
	hostname := strings.TrimSpace(endpoint.Plan.Hostname)
	prefix := endpoint.Plan.PathPrefix
	albDNS := ""
	if endpoint.State.AWS != nil {
		if u := strings.TrimSpace(endpoint.State.AWS.URL); u != "" {
			return u
		}
		if h := strings.TrimSpace(endpoint.State.AWS.Hostname); h != "" {
			hostname = h
		}
		if p := strings.TrimSpace(endpoint.State.AWS.PathPrefix); p != "" {
			prefix = p
		}
		albDNS = strings.TrimSpace(endpoint.State.AWS.TargetHostname)
	}
	if hostname != "" {
		return deriveHTTPSBaseURL(hostname, prefix)
	}
	if albDNS != "" {
		return deriveHTTPBaseURL(albDNS, prefix)
	}
	return ""
}

func deriveHTTPSBaseURL(hostname, pathPrefix string) string {
	host := strings.TrimSpace(hostname)
	prefix := httprouting.NormalizePathPrefix(pathPrefix)
	if prefix == "/" {
		return "https://" + host
	}
	return "https://" + host + prefix
}

func deriveHTTPBaseURL(albDNS, pathPrefix string) string {
	dns := strings.TrimSpace(albDNS)
	prefix := httprouting.NormalizePathPrefix(pathPrefix)
	if prefix == "/" {
		return "http://" + dns
	}
	return "http://" + dns + prefix
}
