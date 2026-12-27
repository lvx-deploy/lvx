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

package main

import (
	"fmt"
	"os"

	"lvx-deploy/internal/lvxauth"
)

func main() {
	if err := lvxauth.Run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "lvx-auth: %v\n", err)
		os.Exit(1)
	}
}
