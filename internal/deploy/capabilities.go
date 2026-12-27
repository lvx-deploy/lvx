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
	"fmt"
	"reflect"
)

// requireCapability reports missing provider support before an operation starts.
func requireCapability[T any](provider any, capability string) (T, error) {
	var zero T
	if provider == nil {
		return zero, fmt.Errorf("provider is not configured for %s", capability)
	}
	reflected := reflect.ValueOf(provider)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		if reflected.IsNil() {
			return zero, fmt.Errorf("provider is not configured for %s", capability)
		}
	}
	value, ok := provider.(T)
	if !ok {
		return zero, fmt.Errorf("provider %T does not support %s", provider, capability)
	}
	return value, nil
}
