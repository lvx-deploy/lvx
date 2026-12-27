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

package validation

import (
	"testing"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestRuntimeArgEdits(t *testing.T) {
	args, _, err := RuntimeArgEdits([]string{"new_option.nested_key=a=b", "switch", "no-switch"}, nil)
	if err != nil || args["new-option.nested_key"] != "a=b" || len(args) != 3 {
		t.Fatalf("opaque runtime arguments changed: %v, %v", args, err)
	}
	for _, name := range []string{"host", "port", "model", "revision", "tokenizer", "tokenizer_revision", "served-model-name", "root_path", "api_key", "ssl-keyfile", "language_model_only", "no-language-model-only", "enable-mm-embeds", "disable-mm-embeds", "reasoning_parser", "config", "uds", "port.extra", "PORT"} {
		if _, _, err := RuntimeArgEdits([]string{name + "=value"}, nil); err == nil {
			t.Errorf("accepted managed argument %s", name)
		}
	}
	for _, set := range [][]string{{""}, {"--foo"}, {"a="}, {"=b"}, {"a b=1"}, {"x=1\n2"}, {"x=\x00"}, {"a-b", "a_b"}} {
		if _, _, err := RuntimeArgEdits(set, nil); err == nil {
			t.Errorf("accepted %q", set)
		}
	}
	if _, _, err := RuntimeArgEdits([]string{"a_b=0"}, []string{"a-b"}); err == nil {
		t.Fatal("set and remove accepted")
	}
	if _, _, err := RuntimeArgEdits(nil, []string{"a", "a"}); err == nil {
		t.Fatal("duplicate removal accepted")
	}
	for _, name := range []string{"port", "api_key", "--host", "config", "no-language-model-only", "a b"} {
		if Inference(plan.ImageInference{RuntimeArgs: common.RuntimeArgs{name: "x"}}) == nil {
			t.Errorf("plan accepted %q", name)
		}
	}
}
