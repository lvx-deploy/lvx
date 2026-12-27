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

package cloudbootstrap

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

func formatPreflightGuardFailure(sty *styles.Styles, ctx SessionFailureContext, checkName, detail, fix string) string {
	doc := clioutput.NewDocument(sty)
	appendSessionFailureHeader(doc, sty, ctx)
	label := clioutput.StatusBadge(sty, "FAIL") + " "
	doc.AppendBlock(fmt.Sprintf("%s%-26s %s", label, checkName, strings.TrimSpace(detail)))
	if strings.TrimSpace(fix) != "" {
		doc.FixesSection([]clioutput.FixEntry{{
			Name: checkName,
			Fix:  strings.TrimSpace(fix),
			Kind: clioutput.CheckboxFail,
		}})
	}
	doc.ResultTerminal(clioutput.ErrorLine(sty, "NOT READY"), clioutput.PreflightResultCountsDetail(1, 0))
	return doc.String()
}

func splitCatalogDetailFix(details string) (detail, fix string) {
	details = strings.TrimSpace(details)
	if details == "" {
		return "", ""
	}
	const indent = "\n    "
	if idx := strings.Index(details, indent); idx >= 0 {
		detail = strings.TrimSpace(details[:idx])
		fix = strings.TrimSpace(strings.ReplaceAll(details[idx:], indent, "\n"))
		return detail, fix
	}
	return details, ""
}
