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

package project

import (
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/types/common"
)

func TestFormatDeleteBlockedMessageGolden(t *testing.T) {
	sty := styles.New(false)
	got := FormatDeleteBlockedMessage("demo", "prj-test1234", []LiveComponent{{
		Kind: common.ComponentKindService,
		ID:   "srv-test1234",
		Name: "api",
	}}, sty)
	clioutput.AssertDocumentInvariants(t, "delete_blocked", got)
	clioutput.AssertGolden(t, "delete_blocked", got)
}

func TestFormatCascadePreviewGolden(t *testing.T) {
	sty := styles.New(false)
	got := FormatCascadePreview(
		[]LiveComponent{{
			Kind: common.ComponentKindService,
			ID:   "srv-1",
			Name: "api",
		}},
		[]LiveComponent{{
			Kind: common.ComponentKindModel,
			ID:   "mdl-1",
			Name: "tiny",
		}},
		"demo",
		"prj-test",
		sty,
	)
	clioutput.AssertDocumentInvariants(t, "cascade_preview", got)
	clioutput.AssertGolden(t, "cascade_preview", got)
}
