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

package cmd

import (
	"strings"
	"testing"
)

func TestCommandHelpGuideLinks(t *testing.T) {
	for _, tc := range []struct{ command, guide string }{
		{"preflight", "03-guides/aws-access-and-team-setup/#if-preflight-fails-operator-access"},
		{"project bootstrap", "03-guides/aws-access-and-team-setup/#team-setup"},
		{"network edge waf", "03-guides/aws-waf-edge/"},
		{"endpoint", "03-guides/abuse-protection/"},
		{"service", "02-deployment/10-scaling-services/#scaling-down"},
	} {
		command, _, err := rootCmd.Find(strings.Fields(tc.command))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(command.Long, "https://lvxdeploy.com/docs/"+tc.guide) {
			t.Errorf("lvx %s help missing link to %s", tc.command, tc.guide)
		}
	}
}

func TestComponentCommandTreeAndFlags(t *testing.T) {
	for _, kind := range []string{"model", "image", "service", "endpoint", "key"} {
		for _, verb := range []string{"add", "edit", "delete", "restore"} {
			command, _, err := rootCmd.Find([]string{kind, verb})
			if err != nil || command.Name() != verb {
				t.Fatalf("%s %s unavailable: %v", kind, verb, err)
			}
			if verb != "restore" && command.Flags().Lookup("yes") == nil {
				t.Errorf("%s %s missing --yes", kind, verb)
			}
		}
	}
	for _, tc := range []struct{ kind, verb, flag string }{
		{"endpoint", "add", "with-key"}, {"service", "add", "instance-type"},
		{"image", "add", "debug"}, {"model", "edit", "debug"},
		{"image", "delete", "cascade"}, {"service", "delete", "cascade"}, {"endpoint", "delete", "cascade"},
	} {
		command, _, err := rootCmd.Find([]string{tc.kind, tc.verb})
		if err != nil || command.Flags().Lookup(tc.flag) == nil {
			t.Errorf("%s %s missing --%s", tc.kind, tc.verb, tc.flag)
		}
	}
	rotate, _, err := rootCmd.Find([]string{"key", "rotate"})
	if err != nil || rotate.Name() != "rotate" {
		t.Fatalf("key rotate unavailable: %v", err)
	}
	for _, kind := range []string{"model", "image", "service", "endpoint"} {
		command, _, _ := rootCmd.Find([]string{kind, "rotate"})
		if command.Name() == "rotate" {
			t.Errorf("%s unexpectedly exposes rotate", kind)
		}
	}
}

func TestInstanceFlagShorthands(t *testing.T) {
	for _, kind := range []string{"image", "service"} {
		for _, verb := range []string{"add", "edit"} {
			command, _, err := rootCmd.Find([]string{kind, verb})
			if err != nil {
				t.Fatal(err)
			}
			if flag := command.Flags().Lookup("instance-type"); flag == nil || flag.Shorthand != "" {
				t.Errorf("%s %s instance-type must have no shorthand", kind, verb)
			}
			if kind == "service" {
				for name, shorthand := range map[string]string{"min-instances": "i", "max-instances": "I"} {
					if flag := command.Flags().Lookup(name); flag == nil || flag.Shorthand != shorthand {
						t.Errorf("%s %s --%s must use -%s", kind, verb, name, shorthand)
					}
				}
			}
		}
	}
}

func TestImageRecoveryCommands(t *testing.T) {
	for _, verb := range []string{"diagnose", "contribute"} {
		for _, group := range []string{"model", "image", "service", "endpoint", "key"} {
			cmd, _, err := rootCmd.Find([]string{group, verb})
			if (err == nil && cmd.Name() == verb) != (group == "image" && verb == "diagnose") {
				t.Fatalf("unexpected command lookup for %s %s: %v, %v", group, verb, cmd, err)
			}
		}
	}
}
