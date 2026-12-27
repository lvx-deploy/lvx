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

package command

import (
	"context"

	"lvx-deploy/internal/clioutput"
)

// ApplyPreparedName normalizes and validates a component name for plan storage.
// When normalization changes the input, an info line is printed.
func ApplyPreparedName(ctx context.Context, kindLabel, name string, prepare func(string) (string, error)) (string, error) {
	if name == "" {
		return "", nil
	}
	before := name
	after, err := prepare(name)
	if err != nil {
		return "", err
	}
	if after != before {
		clioutput.InfoNotice(ctx, "Normalized %s name %q to %q.", kindLabel, before, after)
	}
	return after, nil
}

// ApplyPreparedNamePtr is ApplyPreparedName for optional edit flags.
func ApplyPreparedNamePtr(ctx context.Context, kindLabel string, name *string, prepare func(string) (string, error)) error {
	if name == nil || *name == "" {
		return nil
	}
	applied, err := ApplyPreparedName(ctx, kindLabel, *name, prepare)
	if err != nil {
		return err
	}
	*name = applied
	return nil
}
