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

package service

import (
	"context"
	"fmt"
	"strings"
)

// bindImageAssets validates that the linked image build snapshot is deploy-ready.
func (d *Deployer) bindImageAssets(_ context.Context) error {
	img := d.service.BoundImage
	if strings.TrimSpace(img.AMIID) == "" {
		return fmt.Errorf("image %q has no launch image; ensure build completed before deploy", d.service.Plan.ImageID)
	}
	if strings.TrimSpace(d.service.BoundImage.InstanceType) == "" {
		return fmt.Errorf("service %q has no instance type", d.service.DisplayName())
	}
	return nil
}

// usesBuiltImage reports whether the service should use the thin deploy path
// backed by a pre-built AMI.
func (d *Deployer) usesBuiltImage() bool {
	return strings.TrimSpace(d.service.BoundImage.AMIID) != ""
}
