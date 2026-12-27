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

package template

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// DeployPermissionStatement is one IAM statement from the bootstrap deploy role policies.
type DeployPermissionStatement struct {
	Policy           string
	Sid              string
	Effect           string
	Action           []string
	ResourceTagGated bool // true when Condition requires aws:ResourceTag/lvx-deploy:*
}

var deployRolePolicyNames = []string{
	"LvxDeployBoundaryPolicy",
	"LvxDeployPolicyCore",
	"LvxDeployPolicyNetwork",
	"LvxDeployPolicyPlatform",
}

// automationIdentityPolicies are managed policies attached to the automation role (boundary excluded).
var automationIdentityPolicies = []string{
	"LvxDeployPolicyCore",
	"LvxDeployPolicyNetwork",
	"LvxDeployPolicyPlatform",
}

// AutomationRolePermissions returns IAM statements for the deploy role boundary and attached policies.
func AutomationRolePermissions(templateYAML string, vars map[string]string) ([]DeployPermissionStatement, error) {
	docs, err := ManagedPolicyDocuments(templateYAML, vars)
	if err != nil {
		return nil, err
	}
	out := make([]DeployPermissionStatement, 0)
	for _, name := range deployRolePolicyNames {
		policyYAML, ok := docs[name]
		if !ok {
			return nil, fmt.Errorf("managed policy %q not found", name)
		}
		stmts, err := parsePolicyStatements(name, policyYAML)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out = append(out, stmts...)
	}
	return out, nil
}

// ManagedPolicyDocuments extracts IAM policy document YAML keyed by CloudFormation resource name.
func ManagedPolicyDocuments(templateYAML string, vars map[string]string) (map[string]string, error) {
	expanded := ExpandCFNTemplateString(templateYAML, vars)
	lines := strings.Split(expanded, "\n")

	docs := make(map[string]string)
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "    ") {
			continue
		}
		resourceName := strings.TrimSuffix(strings.TrimSpace(line), ":")
		if resourceName == "" || i+3 >= len(lines) {
			continue
		}
		if strings.TrimSpace(lines[i+1]) != "Type: AWS::IAM::ManagedPolicy" {
			continue
		}

		blockLines := []string{lines[i+1]}
		for j := i + 2; j < len(lines); j++ {
			next := lines[j]
			if next == "" {
				blockLines = append(blockLines, next)
				continue
			}
			if strings.HasPrefix(next, "  ") && !strings.HasPrefix(next, "    ") && strings.Contains(next, ":") {
				break
			}
			blockLines = append(blockLines, next)
		}

		policyYAML, err := extractPolicyDocumentYAML(strings.Join(blockLines, "\n"))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", resourceName, err)
		}
		docs[resourceName] = policyYAML
	}
	return docs, nil
}

func parsePolicyStatements(policyName, policyYAML string) ([]DeployPermissionStatement, error) {
	var doc struct {
		Statement []map[string]any `yaml:"Statement"`
	}
	if err := yaml.Unmarshal([]byte(policyYAML), &doc); err != nil {
		return nil, fmt.Errorf("parse policy document: %w", err)
	}

	out := make([]DeployPermissionStatement, 0, len(doc.Statement))
	for _, raw := range doc.Statement {
		stmt := DeployPermissionStatement{
			Policy:           policyName,
			Sid:              stringField(raw, "Sid"),
			Effect:           stringField(raw, "Effect"),
			Action:           stringSliceField(raw, "Action"),
			ResourceTagGated: statementRequiresLVXResourceTag(raw),
		}
		if stmt.Effect == "" {
			stmt.Effect = "Allow"
		}
		out = append(out, stmt)
	}
	return out, nil
}

func statementRequiresLVXResourceTag(stmt map[string]any) bool {
	cond, ok := stmt["Condition"].(map[string]any)
	if !ok {
		return false
	}
	for _, block := range cond {
		equals, ok := block.(map[string]any)
		if !ok {
			continue
		}
		for key := range equals {
			if strings.Contains(key, "ResourceTag/lvx-deploy:") {
				return true
			}
		}
	}
	return false
}

func stringField(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func stringSliceField(m map[string]any, key string) []string {
	v, ok := m[key]
	if !ok {
		return nil
	}
	switch typed := v.(type) {
	case string:
		if s := strings.TrimSpace(typed); s != "" {
			return []string{s}
		}
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if s, ok := item.(string); ok {
				s = strings.TrimSpace(s)
				if s != "" {
					out = append(out, s)
				}
			}
		}
		sort.Strings(out)
		return out
	}
	return nil
}

func extractPolicyDocumentYAML(resourceBlock string) (string, error) {
	lines := strings.Split(resourceBlock, "\n")
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "PolicyDocument:" {
			start = i + 1
			break
		}
	}
	if start < 0 || start >= len(lines) {
		return "", fmt.Errorf("PolicyDocument not found")
	}

	var policyLines []string
	baseIndent := len(lines[start]) - len(strings.TrimLeft(lines[start], " "))
	for i := start; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			policyLines = append(policyLines, line)
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if i > start && indent < baseIndent {
			break
		}
		policyLines = append(policyLines, strings.TrimPrefix(line, strings.Repeat(" ", baseIndent)))
	}

	return strings.TrimSpace(strings.Join(policyLines, "\n")), nil
}

// ExpandCFNTemplateString substitutes common CloudFormation intrinsics used in the bootstrap template.
func ExpandCFNTemplateString(input string, vars map[string]string) string {
	out := input
	for key, val := range vars {
		out = strings.ReplaceAll(out, "${"+key+"}", val)
	}
	subRe := regexp.MustCompile(`!Sub "([^"]*)"`)
	out = subRe.ReplaceAllStringFunc(out, func(match string) string {
		inner := subRe.FindStringSubmatch(match)
		if len(inner) != 2 {
			return match
		}
		return inner[1]
	})
	out = strings.ReplaceAll(out, "!Ref ProjectID", vars["ProjectID"])
	return out
}
