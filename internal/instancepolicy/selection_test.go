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

package instancepolicy

import (
	"errors"
	"testing"

	"lvx-deploy/internal/ec2offer"
)

func TestSelectionConsumesOnlyOfferingFacts(t *testing.T) {
	unchecked, err := Select(Offerings{}, "")
	if err != nil || !unchecked.Unchecked || unchecked.Type != ec2offer.DefaultGPU.Type {
		t.Fatalf("unchecked choice=%+v err=%v", unchecked, err)
	}
	unavailable := Offerings{Region: "us-west-2", Checked: true, Types: map[string]struct{}{}}
	pending, err := Select(unavailable, "")
	if err != nil || !pending.NeedsShapes {
		t.Fatalf("missing lookup facts=%+v err=%v", pending, err)
	}
	cause := errors.New("shape lookup failed")
	unavailable.HaveShapes = true
	unavailable.ShapesErr = cause
	if _, err := Select(unavailable, ""); !errors.Is(err, cause) {
		t.Fatalf("lookup error lost: %v", err)
	}
	offered := Offerings{Checked: true, Types: map[string]struct{}{ec2offer.DefaultGPU.Type: {}}, Shapes: []ec2offer.GPUShape{ec2offer.DefaultGPU}, HaveShapes: true}
	choice, err := Select(offered, ec2offer.DefaultGPU.Type)
	if err != nil || choice.Unchecked || choice.Automatic || choice.GPU == nil || choice.Type != ec2offer.DefaultGPU.Type {
		t.Fatalf("explicit choice=%+v err=%v", choice, err)
	}
	offered.ShapesErr = cause
	if _, err := Select(offered, ec2offer.DefaultGPU.Type); !errors.Is(err, cause) {
		t.Fatalf("offered instance hid GPU lookup failure: %v", err)
	}
}
