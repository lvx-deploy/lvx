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
	"fmt"
	"io"
	"strings"

	"lvx-deploy/internal/clioutput/styles"
)

type stepLabelVerb struct {
	imperative string
	progress   string
	outcome    string
}

// Longest prefixes first so "Wait for" wins over "Wait".
var stepLabelVerbs = []stepLabelVerb{
	{imperative: "Wait for ", progress: "Waiting for ", outcome: "Waited for "},
	{imperative: "Check ", progress: "Checking ", outcome: "Checked "},
	{imperative: "Bind ", progress: "Binding ", outcome: "Bound "},
	{imperative: "Resolve ", progress: "Resolving ", outcome: "Resolved "},
	{imperative: "Write ", progress: "Writing ", outcome: "Wrote "},
	{imperative: "Deleting ", progress: "Deleting ", outcome: "Deleted "},
	{imperative: "Update ", progress: "Updating ", outcome: "Updated "},
	{imperative: "Reconcile ", progress: "Reconciling ", outcome: "Reconciled "},
	{imperative: "Create ", progress: "Creating ", outcome: "Created "},
	{imperative: "Delete ", progress: "Deleting ", outcome: "Deleted "},
	{imperative: "Launch ", progress: "Launching ", outcome: "Launched "},
	{imperative: "Ensure ", progress: "Ensuring ", outcome: "Ensured "},
	{imperative: "Start ", progress: "Starting ", outcome: "Started "},
	{imperative: "Add ", progress: "Adding ", outcome: "Added "},
	{imperative: "Complete ", progress: "Completing ", outcome: "Completed "},
	{imperative: "Verify ", progress: "Verifying ", outcome: "Verified "},
	{imperative: "Request ", progress: "Requesting ", outcome: "Requested "},
	{imperative: "Upload ", progress: "Uploading ", outcome: "Uploaded "},
	{imperative: "Configure ", progress: "Configuring ", outcome: "Configured "},
	{imperative: "Record ", progress: "Recording ", outcome: "Recorded "},
	{imperative: "Release ", progress: "Releasing ", outcome: "Released "},
	{imperative: "Deregister ", progress: "Deregistering ", outcome: "Deregistered "},
	{imperative: "Purge ", progress: "Purging ", outcome: "Purged "},
	{imperative: "Drain ", progress: "Draining ", outcome: "Drained "},
	{imperative: "Empty ", progress: "Emptying ", outcome: "Emptied "},
	{imperative: "Wire ", progress: "Wiring ", outcome: "Wired "},
	{imperative: "Allocate ", progress: "Allocating ", outcome: "Allocated "},
	{imperative: "Associate ", progress: "Associating ", outcome: "Associated "},
	{imperative: "Attach ", progress: "Attaching ", outcome: "Attached "},
	{imperative: "Disassociate ", progress: "Disassociating ", outcome: "Disassociated "},
	{imperative: "Detaching/Deleting ", progress: "Detaching/deleting ", outcome: "Detached/deleted "},
}

// StepProgressLabel turns a journal step title (imperative) into an in-flight progress label.
func StepProgressLabel(label string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return ""
	}
	for _, v := range stepLabelVerbs {
		if strings.HasPrefix(label, v.imperative) {
			return v.progress + strings.TrimPrefix(label, v.imperative) + ProgressEllipsis
		}
	}
	if strings.HasSuffix(label, ProgressEllipsis) {
		return label
	}
	return label + ProgressEllipsis
}

// StepOutcomeLabel turns a journal step title (imperative) into a completed-step outcome phrase.
func StepOutcomeLabel(label string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return ""
	}
	for _, v := range stepLabelVerbs {
		if strings.HasPrefix(label, v.imperative) {
			return v.outcome + strings.TrimPrefix(label, v.imperative)
		}
	}
	return label
}

// FormatStepSkippedLine formats a skipped deploy/bootstrap step (progress phrase + reason).
func FormatStepSkippedLine(imperative, reason string) string {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "already satisfied"
	}
	progress := strings.TrimSuffix(StepProgressLabel(imperative), ProgressEllipsis)
	if progress == "" {
		progress = strings.TrimSpace(imperative)
	}
	return fmt.Sprintf("%s - skipped, %s", progress, reason)
}

// FormatStreamTimestampLine formats deploy/bootstrap journal lines: "HH:MM:SS  body".
func FormatStreamTimestampLine(timestamp, body string) string {
	return fmt.Sprintf("%s  %s", timestamp, body)
}

// WriteStreamStepRunning writes an in-flight journal step (same shape as lvx deploy).
func WriteStreamStepRunning(w io.Writer, timestamp, imperativeLabel string) error {
	return WriteStreamLine(w, FormatStreamTimestampLine(timestamp, StepProgressLabel(imperativeLabel)))
}

// WriteStreamStepSuccess writes a completed journal step with a success StatusLine body.
func WriteStreamStepSuccess(w io.Writer, sty *styles.Styles, timestamp, body string) error {
	return WriteStreamLine(w, FormatStreamTimestampLine(timestamp, StatusLine(sty, CheckboxSuccess, body)))
}
