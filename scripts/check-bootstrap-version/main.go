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

// Compare the working tree's IAM template with a Git revision, without contacting AWS.
package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const templatePath = "internal/cloudbootstrap/template/aws-iam-bootstrap.yaml"

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 || os.Args[1] == "" || strings.HasPrefix(os.Args[1], "-") {
		log.Fatal("Usage: go run ./scripts/check-bootstrap-version <base-ref>")
	}
	base := os.Args[1]
	before, err := exec.Command("git", "cat-file", "blob", base+":"+templatePath).Output()
	if err != nil {
		log.Fatalf("Cannot read %s at %q. Check that the base revision is available locally. %v", templatePath, base, err)
	}
	after, err := os.ReadFile(templatePath)
	if err != nil {
		log.Fatal(err)
	}
	if err := checkVersion(before, after); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Bootstrap template version check passed against %s.\n", base)
}

// Keep CloudFormation tags such as !Ref and !Sub, which decoding into any
// would discard. Ignore comments, quoting style, layout and mapping order.
type value struct {
	tag, text string
	fields    map[string]value
	items     []value
}

func (v *value) UnmarshalYAML(n *yaml.Node) error {
	v.tag = n.Tag
	switch n.Kind {
	case yaml.MappingNode:
		return n.Decode(&v.fields)
	case yaml.SequenceNode:
		return n.Decode(&v.items)
	default:
		v.text = n.Value
		return nil
	}
}

func parse(data []byte) (value, int, error) {
	var root value
	if err := yaml.Unmarshal(data, &root); err != nil {
		return value{}, 0, err
	}
	params := root.fields["Parameters"].fields
	raw := params["BootstrapTemplateVersion"].fields["Default"].text
	version, err := strconv.Atoi(raw)
	if err != nil || version < 1 || strconv.Itoa(version) != raw {
		return value{}, 0, fmt.Errorf("expected a positive integer BootstrapTemplateVersion default, got %q", raw)
	}

	// Resource properties, including their descriptions, still affect the stack.
	delete(root.fields, "Description")
	for _, param := range params {
		delete(param.fields, "Description")
	}
	return root, version, nil
}

func checkVersion(before, after []byte) error {
	base, previous, err := parse(before)
	if err != nil {
		return fmt.Errorf("base template: %w", err)
	}
	current, revision, err := parse(after)
	if err != nil {
		return fmt.Errorf("working template: %w", err)
	}
	if revision < previous {
		return fmt.Errorf("BootstrapTemplateVersion decreased from %d to %d", previous, revision)
	}
	if revision == previous && !reflect.DeepEqual(base, current) {
		return fmt.Errorf("bootstrap template changed. Increase BootstrapTemplateVersion above %d in %s", previous, templatePath)
	}
	return nil
}
