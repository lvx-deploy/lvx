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

import (
	"crypto/rand"
	"fmt"
	"math/big"
)

const (
	projectType  = "project"
	modelType    = "model"
	serviceType  = "service"
	imageType    = "image"
	endpointType = "endpoint"
	keyType      = "key"

	ProjectIDPrefix  = "prj"
	ModelIDPrefix    = "mdl"
	ServiceIDPrefix  = "srv"
	ImageIDPrefix    = "img"
	EndpointIDPrefix = "ept"
	KeyIDPrefix      = "key"
	TaskIDPrefix     = "tsk"

	SuffixLength = 8
)

var allowedChars = []rune("abcdefghijklmnopqrstuvwxyz0123456789")
var allowedCharMap = func() map[rune]struct{} {
	m := make(map[rune]struct{}, len(allowedChars))
	for _, char := range allowedChars {
		m[char] = struct{}{}
	}
	return m
}()

// NewProjectID generates a new unique project ID
func NewProjectID() string {
	return newID(ProjectIDPrefix)
}

// NewModelID generates a new unique model ID
func NewModelID() string {
	return newID(ModelIDPrefix)
}

// NewImageID generates a new unique image ID.
func NewImageID() string {
	return newID(ImageIDPrefix)
}

// NewServiceID generates a new unique service ID
func NewServiceID() string {
	return newID(ServiceIDPrefix)
}

// NewEndpointID generates a new unique endpoint ID
func NewEndpointID() string {
	return newID(EndpointIDPrefix)
}

// NewKeyID generates a new unique key ID
func NewKeyID() string {
	return newID(KeyIDPrefix)
}

// NewTaskID generates a new unique staging task ID.
func NewTaskID() string {
	return newID(TaskIDPrefix)
}

func newID(prefix string) string {
	return fmt.Sprintf("%s-%s", prefix, newSuffix(SuffixLength))
}

// newKeySuffix generates a secure random alphanumeric string of the given length.
func newSuffix(length int) string {
	result := make([]rune, length)
	for i := range result {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(allowedChars))))
		if err != nil {
			panic(fmt.Errorf("failed to generate random string: %w", err))
		}
		result[i] = allowedChars[n.Int64()]
	}
	return string(result)
}
