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

package awsregion

import (
	"fmt"
	"regexp"
)

// awsRegionRe matches the canonical AWS region format, e.g. us-east-1, eu-west-2, ap-southeast-1.
var awsRegionRe = regexp.MustCompile(`^[a-z]{2,}-[a-z]+-\d+$`)

// Validate checks that region matches the expected AWS region format and is a known region ID.
func Validate(region string) error {
	if !awsRegionRe.MatchString(region) {
		return fmt.Errorf("invalid AWS region %q: must match format like us-east-1, eu-west-2, ap-southeast-1", region)
	}
	if !Recognized(region) {
		return fmt.Errorf("unrecognized AWS region %q: must be a supported AWS region (for example us-west-2)", region)
	}
	return nil
}
