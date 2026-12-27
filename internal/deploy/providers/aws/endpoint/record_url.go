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

package endpoint

import (
	"context"
	"fmt"
	"strings"

	"lvx-deploy/internal/httprouting"
)

func (d *Deployer) recordURL(_ context.Context) error {
	prefix := httprouting.NormalizePathPrefix(d.state.PathPrefix)
	d.state.PathPrefix = prefix

	if hostname := strings.TrimSpace(d.state.Hostname); hostname != "" {
		d.state.URL = endpointHTTPSURL(hostname, prefix)
		return nil
	}

	dns := strings.TrimSpace(d.state.LoadBalancerDNS)
	if dns == "" {
		return fmt.Errorf("load balancer DNS name is required to record endpoint URL")
	}
	d.state.URL = endpointHTTPURL(dns, prefix)
	return nil
}

func endpointHTTPURL(albDNS, pathPrefix string) string {
	dns := strings.TrimSpace(albDNS)
	prefix := httprouting.NormalizePathPrefix(pathPrefix)
	if prefix == "/" {
		return "http://" + dns
	}
	return "http://" + dns + prefix
}

func endpointHTTPSURL(hostname, pathPrefix string) string {
	host := strings.TrimSpace(hostname)
	prefix := httprouting.NormalizePathPrefix(pathPrefix)
	if prefix == "/" {
		return "https://" + host
	}
	return "https://" + host + prefix
}
