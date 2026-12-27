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

package clioutput

import (
	"bytes"
	"strconv"
	"strings"

	"lvx-deploy/internal/repository"

	"gopkg.in/yaml.v3"
)

const (
	planDiffEqual  byte = '='
	planDiffAdd    byte = '+'
	planDiffDel    byte = '-'
	planDiffChange byte = '~'
)

type planLineDiff struct {
	kind          byte
	before        string
	after         string
	key           string
	beforeValueAt int
	afterValueAt  int
}

func marshalPlanEntry(entry any) ([]byte, error) {
	if entry == nil {
		return nil, nil
	}
	return repository.MarshalYAML(entry)
}
func splitYAMLLines(data []byte) []string {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil
	}
	return strings.Split(string(trimmed), "\n")
}

// yamlDiffLine identifies a line within its YAML subtree. Only single-line
// mapping values can be paired when their text changes. Sequence contents and
// multiline scalar contents still use exact text matching within their field.
type yamlDiffLine struct {
	text    string
	path    string
	key     string
	valueAt int
	scalar  bool
}

func yamlDiffLines(lines []string) []yamlDiffLine {
	out := make([]yamlDiffLine, len(lines))
	for i, line := range lines {
		out[i].text = line
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(strings.Join(lines, "\n")), &doc); err == nil && len(doc.Content) == 1 {
		annotateYAMLFields(out, doc.Content[0], "", len(out))
	}
	return out
}

func annotateYAMLFields(lines []yamlDiffLine, node *yaml.Node, parent string, end int) {
	if node.Kind != yaml.MappingNode || node.Style&yaml.FlowStyle != 0 {
		return
	}
	for i := 0; i < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		start := key.Line - 1
		stop := end
		if i+2 < len(node.Content) {
			stop = node.Content[i+2].Line - 1
		}
		path := parent + "/" + strconv.Quote(key.Value)
		for j := start; j < stop; j++ {
			lines[j].path = path
		}
		if key.Line == value.Line && value.Kind == yaml.ScalarNode && value.Style&(yaml.LiteralStyle|yaml.FoldedStyle) == 0 && stop == start+1 {
			// Convert the parser's one-based character column to a byte offset.
			line := &lines[start]
			prefix := []rune(line.text)
			line.valueAt = len(string(prefix[:min(value.Column-1, len(prefix))]))
			line.key = key.Value
			line.scalar = true
		}
		annotateYAMLFields(lines, value, path, stop)
	}
}

func (line yamlDiffLine) matches(other yamlDiffLine) bool {
	return line.path == other.path && (line.text == other.text || line.scalar && other.scalar)
}

func diffYAMLLines(beforeLines, afterLines []string) []planLineDiff {
	before, after := yamlDiffLines(beforeLines), yamlDiffLines(afterLines)
	n, m := len(before), len(after)

	// Align unchanged lines and changed scalar fields in a single pass. A field
	// can match only within the same YAML path, even when keys repeat.
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if before[i].matches(after[j]) {
				dp[i][j] = dp[i+1][j+1] + 1
			} else {
				dp[i][j] = max(dp[i+1][j], dp[i][j+1])
			}
		}
	}

	var out []planLineDiff
	for i, j := 0, 0; i < n || j < m; {
		switch {
		case i < n && j < m && before[i].matches(after[j]):
			kind := planDiffEqual
			if before[i].text != after[j].text {
				kind = planDiffChange
			}
			out = append(out, planLineDiff{kind: kind, before: before[i].text, after: after[j].text, key: before[i].key, beforeValueAt: before[i].valueAt, afterValueAt: after[j].valueAt})
			i++
			j++
		case i < n && (j == m || dp[i+1][j] >= dp[i][j+1]):
			out = append(out, planLineDiff{kind: planDiffDel, before: before[i].text})
			i++
		default:
			out = append(out, planLineDiff{kind: planDiffAdd, after: after[j].text})
			j++
		}
	}
	return out
}
