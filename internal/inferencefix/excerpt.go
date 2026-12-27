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

package inferencefix

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"lvx-deploy/internal/types/common"
)

// These checks affect the optional AI preview only, never which options the
// runtime accepts. Leave free-form values, paths and possible secrets blank.
var (
	revisionHash   = regexp.MustCompile(`^(?:[a-fA-F0-9]{40}|[a-fA-F0-9]{64})$`)
	sensitiveText  = regexp.MustCompile(`(?i)(?:secret|password|passwd|credential|bearer|authorization|auth[_ -]?token|cookie|ssh[_ -]?key|client[_ -]?key|private[_ -]?key|access[_ -]?key|api[_ -]?key|session[_ -]?id|\btoken\b|hf_|gh[pousr]_|github_pat_|sk-|AKIA|ASIA[A-Z0-9]{16}|eyJ[A-Za-z0-9_-]{10,}|(?:^|[^0-9])[0-9]{12}(?:$|[^0-9])|[a-zA-Z0-9_+-]{32,})`)
	simpleValue    = regexp.MustCompile(`^[A-Za-z0-9.+-][A-Za-z0-9_.+-]{0,29}$`)
	errorLine      = regexp.MustCompile(`(?i)\b(?:[[:alnum:]_.]*(?:error|exception)|fatal|failed|invalid|unsupported|cannot|could not|not enough|insufficient|out of memory|timed out)\b`)
	resourceText   = regexp.MustCompile(`(?i)(?:[/\\@]|arn:|\b(?:i|ami|snap|img|prj|mdl|sg|vpc|subnet|vol)-[a-z0-9]+|\b[0-9]{1,3}(?:\.[0-9]{1,3}){3}\b|[a-z0-9.-]+\.amazonaws\.com|\b(?:prompt|response|request|payload|headers?|cookie|body|query)\s*[:=])`)
	escapeSequence = regexp.MustCompile("\x1b" + `\[[0-9;]*m`)
)

func safeOptionValue(name, value string) bool {
	return simpleValue.MatchString(value) && !strings.HasPrefix(value, "--") && !sensitiveText.MatchString(name) && !sensitiveText.MatchString(value) && !resourceText.MatchString(value)
}

func shareableModel(repo, revision string) bool {
	return len(repo) <= 160 && len(revision) <= 128 && identifier.MatchString(repo) && identifier.MatchString(revision) &&
		strings.Count(repo, "/") == 1 && !sensitiveText.MatchString(repo) && (revisionHash.MatchString(revision) || simpleValue.MatchString(revision) && !sensitiveText.MatchString(revision))
}

// Prefer a concrete exception over a later generic shutdown message. Never
// splice a partial secret out of a line or concatenate a traceback into a prompt.
func errorExcerpt(e *common.StagingError) string {
	if e == nil {
		return ""
	}
	var fallback string
	for _, block := range append(slices.Clip(e.Diagnostics), e.Message, e.Summary) {
		for raw := range strings.SplitSeq(block, "\n") {
			if len(raw) > 512 {
				continue
			}
			line := strings.TrimSpace(escapeSequence.ReplaceAllString(raw, ""))
			if len(line) > 320 || !utf8.ValidString(line) || strings.IndexFunc(line, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 ||
				!errorLine.MatchString(line) || sensitiveText.MatchString(line) || resourceText.MatchString(line) {
				continue
			}
			if strings.HasPrefix(line, "Container startup errors") || strings.HasPrefix(line, "CloudWatch") {
				continue
			}
			if strings.Contains(line, "Error:") || strings.Contains(line, "Exception:") {
				return line
			}
			if fallback == "" {
				fallback = line
			}
		}
	}
	return fallback
}
