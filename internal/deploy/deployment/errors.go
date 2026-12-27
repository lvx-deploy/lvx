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

import "fmt"

// StepError captures a deployment failure with a canonical step key.
type StepError struct {
	StepKey string
	Err     error
}

func (e *StepError) Error() string {
	if e == nil {
		return ""
	}

	if e.StepKey == "" {
		if e.Err == nil {
			return ""
		}
		return e.Err.Error()
	}

	if e.Err == nil {
		return e.StepKey
	}

	return fmt.Sprintf("%s: %v", e.StepKey, e.Err)
}

func (e *StepError) Unwrap() error {
	if e == nil {
		return nil
	}

	return e.Err
}
