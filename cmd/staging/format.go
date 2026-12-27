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

package staging

import (
	"fmt"
	"strings"
	"time"

	"lvx-deploy/internal/assets"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	imagecomponent "lvx-deploy/internal/domain/components/image"
	"lvx-deploy/internal/staging/cloudwatch"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// FormatStagingStatus renders the lvx staging status document.
// When omitHeader is true, the header was already printed via CompactPage.Start.
func FormatStagingStatus(sty *styles.Styles, stateProject state.Project, planImages []plan.Image, omitHeader, verbose bool) string {
	region := ""
	var workers state.StagingWorkers
	if stateProject.Provider.AWS != nil {
		region = stateProject.Provider.AWS.Region
		workers = stateProject.Provider.AWS.TempEC2Workers
	}

	doc := clioutput.NewDocument(sty)
	if !omitHeader {
		doc.CommandHeader(clioutput.CommandHeaderFromProjects(sty, "Staging", stagingPlanView(stateProject), stateProject))
	}

	doc.Section("Model Staging", strings.Join(modelStagingSectionLines(stateProject.Models, workers, region, sty), "\n"))
	doc.Section("Image Build", imageBuildSection(stateProject.Images, planImages, sty, verbose))

	return doc.String()
}

// stagingPlanView projects state identity onto a plan so the shared header helper can render
// a staging document that only has reconciled state (name, region, and account live there).
func stagingPlanView(stateProject state.Project) plan.Project {
	view := plan.Project{Name: stateProject.Name, ID: stateProject.ID}
	if aws := stateProject.Provider.AWS; aws != nil {
		view.Provider.AWS = &plan.ProviderAWS{Region: aws.Region}
	}
	return view
}

func modelStagingSectionLines(models []state.Model, workers state.StagingWorkers, region string, sty *styles.Styles) []string {
	queue := workers.ModelStaging
	taskByModel, nextQueuedTaskID := indexStagingTasks(&queue)

	var lines []string
	if len(models) == 0 {
		lines = append(lines, clioutput.FormatStagingEmptyList("models"))
	} else {
		for _, m := range models {
			lines = append(lines, modelRowLines(m, taskByModel[m.ID], nextQueuedTaskID, sty)...)
		}
	}
	lines = append(lines, modelWorkerBlockLines(&queue, region, sty)...)
	return lines
}

func imageBuildSection(images []state.Image, planImages []plan.Image, sty *styles.Styles, verbose bool) string {
	if len(images) == 0 {
		return clioutput.FormatStagingEmptyList("images")
	}
	doc := clioutput.NewDocument(sty)
	for _, img := range images {
		name := img.Name
		if name == "" {
			name = img.ID
		}
		status, detail := imageBuildDetail(img)
		if status == common.StagingTaskStatusFailed {
			doc.EnsureGap()
			if name == img.ID {
				detail = ""
			}
		}
		doc.AppendLine(clioutput.FormatStagingAssetRow(name, formatStatusLine(sty, status, detail)))
		doc.AppendLines(imageBuildWorkerLines(img.Build.Worker, sty)...)
		if img.Status == state.ImageStatusReady || (img.Build.Error == nil && status != common.StagingTaskStatusFailed) {
			continue
		}
		view := clioutput.ImageBuildFailureView{State: img, Image: assets.FindImageByID(planImages, img.ID), Verbose: verbose}
		if verbose && view.Image != nil {
			view.Hint = imagecomponent.BuildFailureHint(*view.Image)
		}
		doc.AppendBlock(clioutput.FormatImageBuildFailure(sty, view))
		doc.EnsureGap()
	}
	return strings.TrimRight(doc.String(), "\n")
}

func modelRowLines(m state.Model, task *common.StagingTask, nextQueuedTaskID string, sty *styles.Styles) []string {
	name := m.Name
	if name == "" {
		name = m.ID
	}
	statusLabel, detail := modelStagingDetail(m, task, nextQueuedTaskID)
	lines := []string{clioutput.FormatStagingAssetRow(name, formatStatusLine(sty, statusLabel, detail))}
	showError := m.Status != state.ModelStatusReady
	if task != nil && (task.Status == common.StagingTaskStatusFailed || task.Status == common.StagingTaskStatusCancelled) {
		showError = true
	}
	if showError {
		if errDetail := stagingErrorDetail(m.Staging.Error, task); errDetail != "" {
			lines = append(lines, clioutput.FormatStagingBodyLine(clioutput.ErrorLine(sty, errDetail)))
		}
	}
	return lines
}

func imageBuildWorkerLines(worker *common.StagingWorkerSnapshot, sty *styles.Styles) []string {
	if worker == nil || worker.InstanceID == "" {
		return nil
	}
	launchDetail := workerLaunchDetail(worker.LaunchedAt)
	line := clioutput.FormatStagingSubRow(fmt.Sprintf(
		"worker: %s   %s%s",
		worker.InstanceID,
		clioutput.StyleWorkerStatus(sty, worker.Status),
		launchDetail,
	))
	return append([]string{line}, workerBootAndHeartbeatLines(worker)...)
}

func imageBuildDetail(img state.Image) (common.StagingTaskStatus, string) {
	switch img.Status {
	case state.ImageStatusReady:
		if img.Build.CompletedAt != nil {
			return common.StagingTaskStatusSucceeded, "completed " + formatDurationAgo(*img.Build.CompletedAt)
		}
		if img.Build.Destination.AMIID != "" {
			return common.StagingTaskStatusSucceeded, "ready  " + img.Build.Destination.AMIID
		}
		return common.StagingTaskStatusSucceeded, "ready"
	case state.ImageStatusError:
		return common.StagingTaskStatusFailed, img.ID
	case state.ImageStatusStale:
		return common.StagingTaskStatusQueued, "stale  rebuild required"
	case state.ImageStatusBuilding:
		switch img.Build.Status {
		case common.StagingTaskStatusQueued:
			return common.StagingTaskStatusQueued, formatBuildProgressDetail(img.Build.Progress, "queued")
		case common.StagingTaskStatusRunning:
			return common.StagingTaskStatusRunning, formatProgressDetail(img.Build.Progress)
		case common.StagingTaskStatusFailed:
			return common.StagingTaskStatusFailed, img.ID
		case common.StagingTaskStatusSucceeded:
			return common.StagingTaskStatusSucceeded, "verifying"
		default:
			return common.StagingTaskStatusRunning, formatProgressDetail(img.Build.Progress)
		}
	default:
		return common.StagingTaskStatusQueued, ""
	}
}

func formatBuildProgressDetail(progress common.StagingProgress, prefix string) string {
	detail := prefix
	if progDetail := formatProgressDetail(progress); progDetail != "" && progDetail != "in progress" {
		detail += "   " + progDetail
	}
	return detail
}

func indexStagingTasks(queue *common.StagingQueue) (map[string]*common.StagingTask, string) {
	taskByID := make(map[string]*common.StagingTask)
	var nextQueuedTaskID string
	if queue == nil {
		return taskByID, ""
	}
	for i := range queue.Tasks {
		task := &queue.Tasks[i]
		if task.ModelID != "" {
			taskByID[task.ModelID] = task
		}
		if nextQueuedTaskID == "" && task.Status == common.StagingTaskStatusQueued {
			nextQueuedTaskID = task.ID
		}
	}
	return taskByID, nextQueuedTaskID
}

func modelStagingDetail(m state.Model, task *common.StagingTask, nextQueuedTaskID string) (common.StagingTaskStatus, string) {
	if task != nil {
		switch task.Status {
		case common.StagingTaskStatusQueued,
			common.StagingTaskStatusRunning,
			common.StagingTaskStatusFailed,
			common.StagingTaskStatusCancelled:
			return task.Status, queueTaskDetail(task, nextQueuedTaskID)
		}
	}
	switch m.Status {
	case state.ModelStatusReady:
		if m.Staging.CompletedAt != nil {
			return common.StagingTaskStatusSucceeded, "completed " + formatDurationAgo(*m.Staging.CompletedAt)
		}
		return common.StagingTaskStatusSucceeded, "ready"
	case state.ModelStatusError:
		return common.StagingTaskStatusFailed, "failed"
	case state.ModelStatusStaging:
		if task != nil {
			switch task.Status {
			case common.StagingTaskStatusQueued:
				detail := "queued"
				if task.ID == nextQueuedTaskID {
					detail += "  next"
				}
				return common.StagingTaskStatusQueued, detail
			case common.StagingTaskStatusRunning:
				return common.StagingTaskStatusRunning, formatProgressDetail(m.Staging.Progress) + stagingAttemptSuffix(task)
			case common.StagingTaskStatusFailed:
				return common.StagingTaskStatusFailed, "failed" + stagingAttemptSuffix(task)
			case common.StagingTaskStatusSucceeded:
				return common.StagingTaskStatusSucceeded, "verifying"
			}
		}
		return common.StagingTaskStatusRunning, formatProgressDetail(m.Staging.Progress)
	default:
		if task != nil {
			return task.Status, queueTaskDetail(task, nextQueuedTaskID)
		}
		return common.StagingTaskStatusQueued, ""
	}
}

func queueTaskDetail(task *common.StagingTask, nextQueuedTaskID string) string {
	attemptSuffix := stagingAttemptSuffix(task)
	switch task.Status {
	case common.StagingTaskStatusQueued:
		if task.ID == nextQueuedTaskID {
			return "queued  next" + attemptSuffix
		}
		return "queued" + attemptSuffix
	case common.StagingTaskStatusRunning:
		return formatProgressDetail(task.Progress) + attemptSuffix
	case common.StagingTaskStatusFailed:
		return "failed" + attemptSuffix
	default:
		return strings.ToLower(string(task.Status)) + attemptSuffix
	}
}

func stagingAttemptSuffix(task *common.StagingTask) string {
	if task == nil || task.Attempt <= 0 {
		return ""
	}
	return fmt.Sprintf("  attempt %d", task.Attempt)
}

func formatProgressDetail(prog common.StagingProgress) string {
	parts := make([]string, 0, 3)
	if prog.Percent > 0 {
		parts = append(parts, fmt.Sprintf("%3d%%", prog.Percent))
	}
	if prog.Phase != "" {
		parts = append(parts, strings.ToLower(string(prog.Phase)))
	}
	if prog.Total.Files > 0 {
		downloaded := prog.Downloaded.Files
		parts = append(parts, fmt.Sprintf("(%d/%d files)", downloaded, prog.Total.Files))
	} else if prog.Message != "" {
		parts = append(parts, prog.Message)
	}
	if len(parts) == 0 {
		return "in progress"
	}
	return strings.Join(parts, "  ")
}

func formatStatusLine(sty *styles.Styles, status common.StagingTaskStatus, detail string) string {
	return clioutput.FormatStagingTaskStatusDetail(sty, status, detail)
}

func stagingErrorDetail(stateErr *common.StagingError, task *common.StagingTask) string {
	msg := ""
	if stateErr != nil {
		msg = stateErr.Message
	}
	if msg == "" && task != nil && task.Error != nil {
		msg = task.Error.Message
	}
	if msg == "" {
		return ""
	}
	lines := strings.Split(msg, "\n")
	if len(lines) > 0 {
		return strings.TrimSpace(lines[0])
	}
	return ""
}

func modelWorkerBlockLines(queue *common.StagingQueue, region string, sty *styles.Styles) []string {
	if queue == nil || queue.Worker == nil || queue.Worker.InstanceID == "" {
		return []string{clioutput.FormatStagingBodyLine("Worker:  none")}
	}

	worker := queue.Worker
	lines := []string{
		clioutput.FormatStagingWorkerHeader(
			worker.InstanceID,
			clioutput.StyleWorkerStatus(sty, worker.Status),
			workerLaunchDetail(worker.LaunchedAt),
		),
	}
	lines = append(lines, workerBootAndHeartbeatLines(worker)...)

	if worker.LastHeartbeatAt == nil && worker.LaunchedAt != nil && time.Since(*worker.LaunchedAt) > 3*time.Minute {
		lines = append(lines, clioutput.FormatStagingBodyLine(clioutput.StatusLine(sty, clioutput.CheckboxWarn, "No worker heartbeat yet (local log: /var/log/lvx-image-build.log)")))
	}
	if worker.LaunchedAt != nil && workerUnresponsiveWarning(*worker.LaunchedAt, worker.LastHeartbeatAt) {
		lines = append(lines, clioutput.FormatStagingBodyLine(clioutput.StatusLine(sty, clioutput.CheckboxWarn, "Worker appears unresponsive; run `lvx deploy` to reconcile or terminate the instance")))
	}

	if worker.LogGroupName != "" && region != "" {
		var runningTask *common.StagingTask
		for i := range queue.Tasks {
			if queue.Tasks[i].Status == common.StagingTaskStatusRunning {
				runningTask = &queue.Tasks[i]
				break
			}
		}
		group, stream := cloudwatch.ResolveLogLink(runningTask, worker)
		if line := cloudwatch.FormatLinkLabel(runningTask, region, group, stream); line != "" {
			lines = append(lines, clioutput.FormatStagingSubRow(line))
		}
	}
	return lines
}

func workerLaunchDetail(launchedAt *time.Time) string {
	if launchedAt == nil {
		return ""
	}
	return fmt.Sprintf("  (launched %s)", formatDurationAgo(*launchedAt))
}

func workerBootAndHeartbeatLines(worker *common.StagingWorkerSnapshot) []string {
	if worker == nil {
		return nil
	}
	var lines []string
	if worker.Phase != "" || worker.BootMessage != "" {
		phaseDetail := strings.ToLower(string(worker.Phase))
		if worker.BootMessage != "" {
			if phaseDetail != "" {
				phaseDetail += "   "
			}
			phaseDetail += worker.BootMessage
		}
		if phaseDetail != "" {
			lines = append(lines, clioutput.FormatStagingSubRow("boot: "+phaseDetail))
		}
	}
	if worker.LastHeartbeatAt != nil {
		lines = append(lines, clioutput.FormatStagingSubRow("heartbeat: "+formatDurationAgo(*worker.LastHeartbeatAt)))
	}
	return lines
}

func formatDurationAgo(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		m := int(d.Minutes())
		if m == 1 {
			return "1m ago"
		}
		return fmt.Sprintf("%dm ago", m)
	case d < 24*time.Hour:
		h := int(d.Hours())
		if h == 1 {
			return "1h ago"
		}
		return fmt.Sprintf("%dh ago", h)
	default:
		days := int(d.Hours() / 24)
		if days == 1 {
			return "1d ago"
		}
		return fmt.Sprintf("%dd ago", days)
	}
}

func workerUnresponsiveWarning(launchedAt time.Time, lastHeartbeat *time.Time) bool {
	if time.Since(launchedAt) < 10*time.Minute {
		return false
	}
	if lastHeartbeat == nil {
		return true
	}
	return time.Since(*lastHeartbeat) > 10*time.Minute
}
