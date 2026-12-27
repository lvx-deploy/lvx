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

package id

import "fmt"

func validateId(idType, id string) error {
	if id == "" {
		return fmt.Errorf("%s ID is required", idType)
	}
	if len(id) != 4+SuffixLength {
		return fmt.Errorf("invalid %s ID", idType)
	}

	isValid := true
	prefix := id[0:3]
	suffix := id[4:]

	if idType == projectType && prefix != ProjectIDPrefix {
		isValid = false
	}
	if idType == modelType && prefix != ModelIDPrefix {
		isValid = false
	}
	if idType == serviceType && prefix != ServiceIDPrefix {
		isValid = false
	}
	if idType == endpointType && prefix != EndpointIDPrefix {
		isValid = false
	}
	if idType == keyType && prefix != KeyIDPrefix {
		isValid = false
	}
	if len(suffix) != SuffixLength {
		isValid = false
	}

	for _, char := range id[len(suffix)+1:] {
		if _, ok := allowedCharMap[char]; !ok {
			isValid = false
		}
	}

	if !isValid {
		return fmt.Errorf("invalid %s ID", idType)
	}
	return nil
}

func ValidateProjectID(id string) error {
	return validateId(projectType, id)
}

// IsImageID reports whether value is a generated image identifier.
func IsImageID(value string) bool {
	if len(value) != len(ImageIDPrefix)+1+SuffixLength || value[:len(ImageIDPrefix)+1] != ImageIDPrefix+"-" {
		return false
	}
	for _, char := range value[len(ImageIDPrefix)+1:] {
		if _, ok := allowedCharMap[char]; !ok {
			return false
		}
	}
	return true
}
