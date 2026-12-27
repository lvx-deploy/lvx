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
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

// FormatComponentCascadeDeletePreview renders the dependency tree preview before component cascade delete confirm.
func FormatComponentCascadeDeletePreview(sty *styles.Styles, depTree *DependencyNode) string {
	doc := clioutput.NewDocument(sty)
	var lines []string
	lines = append(lines, clioutput.BoldHeading(sty, "Cascade delete:"))
	lines = append(lines, "")
	lines = append(lines, strings.Split(strings.TrimRight(formatDependencyTree(depTree, sty), "\n"), "\n")...)
	doc.AppendBlock(strings.Join(lines, "\n"))
	doc.AppendLine("")
	return doc.String()
}
