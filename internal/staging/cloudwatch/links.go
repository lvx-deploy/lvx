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

package cloudwatch

import (
	"fmt"
	"net/url"
	"strings"

	"lvx-deploy/internal/awsconsole"
	"lvx-deploy/internal/types/common"
)

// WorkerBootLogStream returns the CloudWatch log stream for ephemeral worker boot logs.
func WorkerBootLogStream(workerKind string, launchOrdinal int) string {
	if workerKind == "" || launchOrdinal < 1 {
		return ""
	}
	return fmt.Sprintf("%s-worker-%03d", workerKind, launchOrdinal)
}

// TaskLogStream returns the CloudWatch log stream for a staging task attempt.
func TaskLogStream(assetID string, attempt int) string {
	if assetID == "" || attempt < 1 {
		return ""
	}
	return fmt.Sprintf("%s-%03d", assetID, attempt)
}

// ImageBuildLogStream names one image attempt, shared by boot and build events.
// The ID/attempt suffix is retained if the optional display name needs truncation.
func ImageBuildLogStream(name, imageID string, attempt int) string {
	const maxLen = 512
	suffix := TaskLogStream(imageID, attempt)
	if suffix == "" || len(suffix) > maxLen {
		return ""
	}
	name = strings.Trim(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, name), "-")
	if limit := maxLen - len(suffix) - 1; len(name) > limit {
		if limit <= 0 {
			return suffix
		}
		name = strings.TrimRight(name[:limit], "-")
	}
	if name == "" {
		return suffix
	}
	return name + "-" + suffix
}

// ResolveLogLink returns the log group and stream to link for a staging task.
func ResolveLogLink(task *common.StagingTask, worker *common.StagingWorkerSnapshot) (group, stream string) {
	if worker != nil {
		group = worker.LogGroupName
	}
	if task != nil && task.LogStreamName != "" {
		return group, task.LogStreamName
	}
	// Model streams have deterministic names. Image streams may include the
	// image name captured at launch, so use the recorded worker stream.
	if task != nil && task.Type == common.StagingTaskTypeModel {
		if synthesized := TaskLogStream(task.ModelID, task.Attempt); synthesized != "" {
			return group, synthesized
		}
	}
	if worker != nil && worker.LogStreamName != "" {
		return group, worker.LogStreamName
	}
	return group, stream
}

// CloudWatch double-escapes path segments and replaces percent signs with dollar signs.
func encodeLogSegment(value string) string {
	escaped := strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
	return strings.ReplaceAll(escaped, "%", "$25")
}

// LogGroupDeepLink returns a deep-link URL to a CloudWatch log group.
func LogGroupDeepLink(region, group string) string {
	region = strings.TrimSpace(region)
	origin := awsconsole.Origin(region)
	if origin == "" || group == "" {
		return ""
	}
	return origin + "/cloudwatch/home?region=" + region + "#logsV2:log-groups/log-group/" + encodeLogSegment(group)
}

// logLink opens the group when the stream name isn't available.
func logLink(region, group, stream string) string {
	link := LogGroupDeepLink(region, group)
	if link == "" || stream == "" {
		return link
	}
	return link + "/log-events/" + encodeLogSegment(stream)
}

// FormatLinkLabel formats a user-facing "CloudWatch: URL" line (task stream when known).
func FormatLinkLabel(task *common.StagingTask, region, group, stream string) string {
	link := logLink(region, group, stream)
	if link == "" {
		return ""
	}
	label := "CloudWatch"
	if task != nil && task.LogStreamName != "" {
		label = "CloudWatch (task)"
	}
	return fmt.Sprintf("%s: %s", label, link)
}

// MessageHasLogLink reports whether msg already embeds a CloudWatch console URL or link suffix.
func MessageHasLogLink(msg string) bool {
	return strings.Contains(msg, "/cloudwatch/home") || strings.Contains(msg, "CloudWatch logs:")
}

// AppendLogLinkSuffix appends a CloudWatch deep link to msg when a log group is known.
func AppendLogLinkSuffix(msg, region string, task *common.StagingTask, worker *common.StagingWorkerSnapshot) string {
	group, stream := ResolveLogLink(task, worker)
	link := logLink(region, group, stream)
	if link == "" {
		return msg
	}
	return msg + "\nCloudWatch logs: " + link
}
