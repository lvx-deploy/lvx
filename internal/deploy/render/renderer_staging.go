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

package render

import (
	"fmt"
	"lvx-deploy/internal/deploy/deployment"
	"strings"
	"time"

	"lvx-deploy/internal/awsconsole"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type stagingProgressSnapshot struct {
	status                common.StagingTaskStatus
	phase                 common.StagingPhase
	percent               int
	message               string
	step                  int
	lastMilestone         int
	lastPrintedStep       int
	lastSeenProgress      common.StagingProgress
	modelAcquisition      string
	workerInstanceID      string
	catchUpCaptionPrinted bool
	checklist             map[int]common.ImageBuildStepProgress
	activity              string
}

type watchTaskLabels struct {
	running        string
	success        string
	fail           string
	progressPrefix string // optional; prepended to … milestone lines only
}

func firstLineError(msg string) string {
	return strings.Split(strings.TrimSpace(msg), "\n")[0]
}

// suppressImageBuildMilestone hides redundant worker warmup copy (step 1/12 already printed at launch).
func suppressImageBuildMilestone(p common.StagingProgress, _ stagingProgressSnapshot) bool {
	if isImageBuildChecklistProgress(p) {
		return false
	}
	msg := strings.TrimSpace(strings.ToLower(p.Message))
	return msg == "booting build worker environment"
}

func (r *Renderer) emitWatchTaskEvent(
	taskID string,
	componentKey string,
	status common.StagingTaskStatus,
	progress common.StagingProgress,
	labels watchTaskLabels,
	measuredDuration time.Duration,
	skipEmptyProgress bool,
) {
	if r.stagingTaskProgress == nil {
		r.stagingTaskProgress = make(map[string]stagingProgressSnapshot)
	}
	prev, hadPrev := r.stagingTaskProgress[taskID]
	ts := r.formatTimestamp()
	progressTask := common.StagingTask{Status: status, Progress: progress}

	if hadPrev && prev.status == common.StagingTaskStatusRunning && status != common.StagingTaskStatusRunning {
		if len(progress.Checklist) > 0 {
			r.emitImageBuildChecklistProgress(ts, progressTask, &prev, labels, skipEmptyProgress)
		} else {
			r.maybeFlushStagingProgress(ts, &prev, labels, skipEmptyProgress)
		}
	}

	if !hadPrev || prev.status != status {
		switch status {
		case common.StagingTaskStatusRunning:
			if !hadPrev || prev.status != common.StagingTaskStatusRunning {
				deferStarting := r.imageBuildWatchReconnect &&
					isImageBuildChecklistProgress(progress) &&
					progress.Step > 1
				if !deferStarting {
					r.printTimestampLog(ts, labels.running)
				}
				r.beginComponent(componentKey)
			}
		case common.StagingTaskStatusSucceeded:
			dur := measuredDuration
			if dur == 0 {
				dur = r.componentElapsed(componentKey)
			}
			body := fmt.Sprintf("%s  %s", labels.success, formatWatchElapsed(dur))
			r.printTimestampLog(ts, clioutput.StatusLine(r.sty, clioutput.CheckboxSuccess, body))
			r.clearComponent(componentKey)
		case common.StagingTaskStatusFailed, common.StagingTaskStatusCancelled:
			r.printTimestampLog(ts, clioutput.StatusLine(r.sty, clioutput.CheckboxFail, labels.fail))
		}
	}

	if status == common.StagingTaskStatusRunning {
		if isImageBuildChecklistProgress(progress) {
			r.emitImageBuildChecklistProgress(ts, progressTask, &prev, labels, skipEmptyProgress)
		} else if hadPrev && prev.status == status && r.shouldPrintStagingProgress(progressTask, prev) {
			if !skipEmptyProgress || !suppressImageBuildMilestone(progress, prev) {
				r.printStagingProgressLine(ts, progressTask, labels, skipEmptyProgress, &prev, stagingProgressLive)
			}
		}
	}

	if status == common.StagingTaskStatusRunning {
		prev.lastSeenProgress = progress
	}

	prev.status = status
	prev.phase = progress.Phase
	prev.percent = progress.Percent
	prev.message = progress.Message
	prev.step = progress.Step
	r.stagingTaskProgress[taskID] = prev
}

type stagingProgressRender int

const (
	stagingProgressLive stagingProgressRender = iota
	stagingProgressCurrentTask
)

func (r *Renderer) printStagingProgressLine(
	ts string,
	task common.StagingTask,
	labels watchTaskLabels,
	skipEmptyProgress bool,
	prev *stagingProgressSnapshot,
	render stagingProgressRender,
) {
	msg := formatStagingProgressMessage(task)
	if labels.progressPrefix != "" && msg != "" {
		msg = labels.progressPrefix + msg
	}
	if skipEmptyProgress && msg == "" {
		return
	}
	switch render {
	case stagingProgressCurrentTask:
		r.printImageBuildStepLine(clioutput.CheckboxPending, msg)
	default:
		r.printTimestampLog(ts, fmt.Sprintf("… %s", msg))
	}
	prev.lastMilestone = task.Progress.Percent
	prev.message = task.Progress.Message
	prev.step = task.Progress.Step
	if task.Progress.Step > 0 {
		prev.lastPrintedStep = task.Progress.Step
	}
}

func (r *Renderer) printImageBuildStepLine(kind clioutput.CheckboxKind, msg string) {
	r.pauseDeployFooter()
	r.printIndentedStreamStatus(kind, msg)
	r.resumeDeployFooter()
}

func (r *Renderer) printImageBuildCatchUpCaption() {
	r.pauseDeployFooter()
	_ = r.stream.Block(r.sty.Muted("Catching up on completed build steps from the worker"))
	r.resumeDeployFooter()
}

func (r *Renderer) printImageBuildRunningLine(text string) {
	r.pauseDeployFooter()
	r.printStreamLine(text)
	r.resumeDeployFooter()
}

func (r *Renderer) emitImageBuildChecklistProgress(
	ts string,
	task common.StagingTask,
	prev *stagingProgressSnapshot,
	labels watchTaskLabels,
	skipEmptyProgress bool,
) {
	if len(task.Progress.Checklist) > 0 {
		r.emitObservedImageBuildProgress(ts, task.Progress, prev, labels)
		return
	}
	step := task.Progress.Step
	if step <= prev.lastPrintedStep {
		if task.Progress.Message != prev.message && task.Progress.Message != "" &&
			!suppressImageBuildMilestone(task.Progress, *prev) {
			r.printStagingProgressLine(ts, task, labels, skipEmptyProgress, prev, stagingProgressLive)
		}
		return
	}
	startGap := prev.lastPrintedStep + 1
	if prev.lastPrintedStep == 0 && step > 1 {
		startGap = 1
	}
	catchUpBatch := startGap < step
	useCatchUpStyle := catchUpBatch && r.imageBuildWatchReconnect
	if useCatchUpStyle && !prev.catchUpCaptionPrinted {
		r.printImageBuildRunningLine(labels.running)
		prev.catchUpCaptionPrinted = true
	}
	for s := startGap; s < step; s++ {
		msg, ok := imageBuildChecklistGapFillForCatchUp(s, prev.modelAcquisition, prev.workerInstanceID)
		if !ok || msg == "" {
			continue
		}
		gapRender := stagingProgressLive
		if useCatchUpStyle {
			// Without recorded step states, an earlier index is not evidence of
			// completion: runtime pulling and model acquisition run in parallel.
			gapRender = stagingProgressCurrentTask
		}
		r.printStagingProgressLine(ts, common.StagingTask{
			Status: common.StagingTaskStatusRunning,
			Progress: common.StagingProgress{
				Step:    s,
				Steps:   imageBuildChecklistTotal,
				Message: msg,
			},
		}, labels, skipEmptyProgress, prev, gapRender)
	}
	finalRender := stagingProgressLive
	if useCatchUpStyle {
		finalRender = stagingProgressCurrentTask
	}
	r.printStagingProgressLine(ts, task, labels, skipEmptyProgress, prev, finalRender)
}

func (r *Renderer) emitObservedImageBuildProgress(ts string, progress common.StagingProgress, prev *stagingProgressSnapshot, labels watchTaskLabels) {
	if prev.checklist == nil {
		prev.checklist = make(map[int]common.ImageBuildStepProgress)
		if r.imageBuildWatchReconnect {
			r.printImageBuildCatchUpCaption()
			r.printImageBuildRunningLine(labels.running)
		}
	}
	for _, step := range progress.Checklist {
		if step.Step < 1 || step.Step > imageBuildChecklistTotal || step.Message == "" {
			continue
		}
		if printed, ok := prev.checklist[step.Step]; ok && printed == step {
			continue
		}
		message := fmt.Sprintf("%s%d/%d %s", labels.progressPrefix, step.Step, imageBuildChecklistTotal, step.Message)
		switch step.Status {
		case "completed":
			r.printImageBuildStepLine(clioutput.CheckboxSuccess, message)
		case "skipped":
			r.printImageBuildStepLine(clioutput.CheckboxSkip, r.sty.Muted(message))
		case "running":
			if step.Step == imageBuildStepStageUpload {
				message += " (in background)"
			}
			r.printImageBuildStepLine(clioutput.CheckboxPending, message)
		default:
			continue
		}
		prev.checklist[step.Step] = step
	}
	if progress.Activity != "" && progress.Activity != prev.activity {
		r.printTimestampLog(ts, labels.progressPrefix+progress.Activity)
	}
	prev.activity = progress.Activity
	prev.lastPrintedStep = progress.Step
}

func (r *Renderer) maybeFlushStagingProgress(
	ts string,
	prev *stagingProgressSnapshot,
	labels watchTaskLabels,
	skipEmptyProgress bool,
) {
	if prev.lastSeenProgress.Step <= prev.lastPrintedStep {
		return
	}
	r.printStagingProgressLine(ts, common.StagingTask{
		Status:   common.StagingTaskStatusRunning,
		Progress: prev.lastSeenProgress,
	}, labels, skipEmptyProgress, prev, stagingProgressLive)
}

// EndStagingWatch clears the live footer after staging or image build watches.
func (r *Renderer) EndStagingWatch() {
	r.endWatch()
}

// EndStagingWatchFailed ends a model or image staging watch without printing
// the successful phase-complete line.
func (r *Renderer) EndStagingWatchFailed() {
	r.watchPhaseFailed = true
	r.endWatch()
}

// EndImageBuildWatchFailed preserves the image-build-specific call site name.
func (r *Renderer) EndImageBuildWatchFailed() {
	r.EndStagingWatchFailed()
}

func (r *Renderer) StartModelStagingWatch() {
	r.printPhaseHeadingForWatch("Staging Models")
	r.resetStagingWatchState()
	r.startWatch(
		watchFooterModelStaging,
		WatchDetachHintModelStaging,
	)
}

func (r *Renderer) StartImageBuildWatch(reconnect bool) {
	r.printPhaseHeadingForWatch("Building Images")
	r.resetStagingWatchState()
	r.imageBuildWatchReconnect = reconnect
	r.startWatch(
		watchFooterImageBuild,
		WatchDetachHintImageBuild,
	)
}

func (r *Renderer) resetStagingWatchState() {
	r.modelStagingSnapshotKey = ""
	r.resetStagingCloudWatchPrinted()
	if r.stagingTaskProgress == nil {
		r.stagingTaskProgress = make(map[string]stagingProgressSnapshot)
	} else {
		clear(r.stagingTaskProgress)
	}
	if r.imageBuildFailureRendered == nil {
		r.imageBuildFailureRendered = make(map[string]struct{})
	} else {
		clear(r.imageBuildFailureRendered)
	}
}

func (r *Renderer) UpdateModelStagingWatch(queue *common.StagingQueue, names map[string]string) {
	r.pauseDeployFooter()
	r.emitModelStagingQueueBoard(queue, names)
	r.flushWatchFooterAfterContent()
}

func (r *Renderer) UpdateImageBuildWatch(stateImages []state.Image, building []plan.Image, names map[string]string) {
	r.pauseDeployFooter()
	r.emitImageBuildEvents(stateImages, building, names)
	r.flushWatchFooterAfterContent()
}

// flushWatchFooterAfterContent ends the heading hold and redraws the live footer below new log lines.
func (r *Renderer) flushWatchFooterAfterContent() {
	r.deferWatchFooterRedraw = false
	r.resumeDeployFooter()
	for r.watchHeadingFooterHold > 0 {
		r.watchHeadingFooterHold--
		r.resumeDeployFooter()
	}
}

func (r *Renderer) emitModelStagingQueueBoard(queue *common.StagingQueue, names map[string]string) {
	if queue == nil {
		return
	}
	key := modelStagingQueueSnapshotKey(queue)
	if key == r.modelStagingSnapshotKey {
		return
	}
	r.modelStagingSnapshotKey = key

	// UpdateModelStagingWatch has already cleared the footer, so the cursor sits
	// at the end of the previous board. Erase that overlay before permanent lines
	// (CloudWatch links) so a redraw does not wipe them.
	if r.liveFooter {
		r.clearModelStagingBoardOverlay()
	}
	for _, task := range queue.Tasks {
		r.trackModelStagingTaskSideEffects(task, queue.Worker)
	}
	if r.liveFooter {
		r.drawModelStagingBoardOverlay(queue, names)
		return
	}
	r.printModelStagingQueueBoard(queue, names)
}

// commitModelStagingBoard replaces the live overlay with one tracked copy of the last snapshot.
func (r *Renderer) commitModelStagingBoard() {
	if !r.liveFooter || r.modelStagingBoardQueue == nil {
		return
	}
	queue := r.modelStagingBoardQueue
	names := r.modelStagingBoardNames
	r.clearModelStagingBoardOverlay()
	r.modelStagingBoardQueue = nil
	r.modelStagingBoardNames = nil
	r.printModelStagingQueueBoard(queue, names)
}

func (r *Renderer) clearModelStagingBoardOverlay() {
	if r.modelStagingBoardLines <= 0 {
		return
	}
	n := r.modelStagingBoardLines
	r.modelStagingBoardLines = 0
	r.ClearLines(n)
}

func (r *Renderer) drawModelStagingBoardOverlay(queue *common.StagingQueue, names map[string]string) {
	header, rows := r.stagingBoardContent(queue, names)
	text, n := formatModelStagingBoardOverlay(header, rows)
	_ = r.stream.Overlay().WriteRaw(text)
	r.modelStagingBoardLines = n
	r.modelStagingBoardQueue = cloneStagingQueue(queue)
	r.modelStagingBoardNames = cloneNameMap(names)
}

// formatModelStagingBoardOverlay builds the transient board, including the blank row above
// the worker and between the worker and the model rows. The returned count is the number
// of terminal lines to erase on the next redraw.
func formatModelStagingBoardOverlay(header string, rows []string) (string, int) {
	lines := make([]string, 0, 3+len(rows))
	lines = append(lines, "", header)
	if len(rows) > 0 {
		lines = append(lines, "")
		lines = append(lines, rows...)
	}
	lines = append(lines, "")
	return strings.Join(lines, "\n"), len(lines) - 1
}

func modelStagingQueueSnapshotKey(queue *common.StagingQueue) string {
	if queue == nil {
		return ""
	}
	parts := make([]string, 0, 1+len(queue.Tasks))
	if queue.Worker != nil {
		w := queue.Worker
		parts = append(parts, w.InstanceID+"|"+string(w.Status))
	}
	for _, t := range queue.Tasks {
		parts = append(parts, fmt.Sprintf("%s|%s|%s|%s|%d", t.ID, t.Status, t.Progress.Phase, t.Progress.Message, t.Progress.Percent))
	}
	return strings.Join(parts, ";")
}

func (r *Renderer) trackModelStagingTaskSideEffects(task common.StagingTask, worker *common.StagingWorkerSnapshot) {
	if r.stagingTaskProgress == nil {
		r.stagingTaskProgress = make(map[string]stagingProgressSnapshot)
	}
	prev := r.stagingTaskProgress[task.ID]
	componentKey := stagingTaskComponentKey(task.ID)
	taskPtr := task

	if prev.status != task.Status {
		switch task.Status {
		case common.StagingTaskStatusRunning:
			r.beginComponent(componentKey)
			if r.verbose {
				r.printStagingCloudWatchLink("verbose:task:"+task.ID, &taskPtr, worker, true)
			}
		case common.StagingTaskStatusSucceeded:
			r.clearComponent(componentKey)
		case common.StagingTaskStatusFailed, common.StagingTaskStatusCancelled:
			r.printStagingCloudWatchLink("fail:task:"+task.ID, &taskPtr, worker, false)
		}
	}

	prev.status = task.Status
	prev.phase = task.Progress.Phase
	prev.percent = task.Progress.Percent
	prev.message = task.Progress.Message
	prev.step = task.Progress.Step
	prev.lastSeenProgress = task.Progress
	r.stagingTaskProgress[task.ID] = prev
}

func (r *Renderer) printModelStagingQueueBoard(queue *common.StagingQueue, names map[string]string) {
	header, rows := r.stagingBoardContent(queue, names)
	// Worker header is its own block so the output layer inserts the blank row before the queue.
	_ = r.stream.Block(header)
	if len(rows) == 0 {
		return
	}
	for _, row := range rows {
		r.printStreamLine(row)
	}
	// The queue is one block; the next snapshot or phase line gets the blank row after the last model.
	r.endStreamBlock()
}

func (r *Renderer) stagingBoardContent(queue *common.StagingQueue, names map[string]string) (string, []string) {
	header := clioutput.FormatStagingBodyLine("Worker:  none")
	if queue != nil && queue.Worker != nil && queue.Worker.InstanceID != "" {
		w := queue.Worker
		header = clioutput.FormatStagingWorkerHeader(
			w.InstanceID,
			clioutput.StyleWorkerStatus(r.sty, w.Status),
			"",
		)
	}
	if queue == nil || len(queue.Tasks) == 0 {
		return header, nil
	}
	rows := make([]string, 0, len(queue.Tasks))
	for _, task := range queue.Tasks {
		name := stagingDisplayName(task, names)
		detail := modelStagingWatchTaskDetail(task)
		rows = append(rows, clioutput.FormatStagingAssetRow(
			name,
			clioutput.FormatStagingTaskStatusDetail(r.sty, task.Status, detail),
		))
	}
	return header, rows
}

func cloneStagingQueue(queue *common.StagingQueue) *common.StagingQueue {
	if queue == nil {
		return nil
	}
	cp := deployment.CloneStagingQueue(*queue)
	return &cp
}

func cloneNameMap(names map[string]string) map[string]string {
	if len(names) == 0 {
		return nil
	}
	cp := make(map[string]string, len(names))
	for id, name := range names {
		cp[id] = name
	}
	return cp
}

func modelStagingWatchTaskDetail(task common.StagingTask) string {
	switch task.Status {
	case common.StagingTaskStatusQueued:
		return "queued"
	case common.StagingTaskStatusRunning:
		return modelStagingRunningDetail(task.Progress)
	case common.StagingTaskStatusSucceeded:
		if d := stagingTaskDuration(task); d > 0 {
			return formatWatchElapsed(d)
		}
		return "completed"
	case common.StagingTaskStatusFailed, common.StagingTaskStatusCancelled:
		if task.Error != nil && task.Error.Message != "" {
			return firstLineError(task.Error.Message)
		}
		return strings.ToLower(string(task.Status))
	default:
		return strings.ToLower(string(task.Status))
	}
}

func modelStagingRunningDetail(prog common.StagingProgress) string {
	parts := make([]string, 0, 3)
	if prog.Percent > 0 {
		parts = append(parts, fmt.Sprintf("%3d%%", prog.Percent))
	}
	if prog.Phase != "" {
		parts = append(parts, strings.ToLower(string(prog.Phase)))
	}
	if prog.Total.Files > 0 {
		parts = append(parts, fmt.Sprintf("(%d/%d files)", prog.Downloaded.Files, prog.Total.Files))
	} else if prog.Message != "" {
		parts = append(parts, prog.Message)
	}
	if len(parts) == 0 {
		return "in progress"
	}
	return strings.Join(parts, "  ")
}

func stagingDisplayName(task common.StagingTask, names map[string]string) string {
	id := task.ModelID
	if id == "" {
		id = task.ImageID
	}
	name := id
	if n, ok := names[id]; ok && n != "" {
		name = n
	}
	if id == "" || name == id {
		return name
	}
	return fmt.Sprintf("%s (%s)", name, id)
}

func stagingTaskDuration(task common.StagingTask) time.Duration {
	if task.StartedAt != nil && task.CompletedAt != nil {
		return task.CompletedAt.Sub(*task.StartedAt)
	}
	return 0
}

func formatStagingProgressMessage(task common.StagingTask) string {
	msg := strings.TrimSpace(task.Progress.Message)
	if msg == "" {
		return ""
	}
	if task.Progress.Step > 0 && task.Progress.Steps > 0 {
		return fmt.Sprintf("%d/%d %s", task.Progress.Step, task.Progress.Steps, msg)
	}
	return msg
}

func (r *Renderer) shouldPrintStagingProgress(task common.StagingTask, prev stagingProgressSnapshot) bool {
	if task.Status != common.StagingTaskStatusRunning {
		return false
	}
	if prev.phase != task.Progress.Phase && task.Progress.Phase != "" {
		return true
	}
	if task.Progress.Percent >= prev.lastMilestone+25 {
		return true
	}
	if task.Progress.Message != "" && task.Progress.Message != prev.message {
		return true
	}
	if task.Progress.Step > 0 && task.Progress.Step != prev.step {
		return true
	}
	if r.verbose && prev.percent != task.Progress.Percent {
		return true
	}
	return false
}

func (r *Renderer) markImageBuildChecklistStepPrinted(imageID string, step int, message string) {
	if r.stagingTaskProgress == nil {
		r.stagingTaskProgress = make(map[string]stagingProgressSnapshot)
	}
	prev := r.stagingTaskProgress[imageID]
	prev.lastPrintedStep = step
	prev.step = step
	prev.message = message
	prev.lastSeenProgress = common.StagingProgress{
		Step:    step,
		Steps:   imageBuildChecklistTotal,
		Message: message,
	}
	r.stagingTaskProgress[imageID] = prev
}

func (r *Renderer) emitImageBuildEvents(stateImages []state.Image, building []plan.Image, names map[string]string) {
	stateByID := make(map[string]state.Image, len(stateImages))
	for _, si := range stateImages {
		stateByID[si.ID] = si
	}
	for _, img := range building {
		if worker := stateByID[img.ID].Build.Worker; worker != nil {
			r.printImageBuildLogs(worker.LogGroupName)
		}
	}
	multiBuild := len(building) > 1
	for _, img := range building {
		si, ok := stateByID[img.ID]
		name := img.Name
		if name == "" {
			name = img.ID
		}
		if n, ok := names[img.ID]; ok && n != "" {
			name = n
		}
		r.trackImageBuildWorkerInstance(img.ID, si, ok)
		r.emitImageBuildTaskEvent(img.ID, name, si, ok, multiBuild)
		if ok && si.Build.Worker != nil && si.Build.Worker.InstanceID != "" {
			midBuildReconnect := r.imageBuildWatchReconnect &&
				isImageBuildChecklistProgress(si.Build.Progress) &&
				si.Build.Progress.Step > 1
			if midBuildReconnect {
				continue
			}
			workerKey := "worker:" + img.ID
			sig := fmt.Sprintf("%s|%s", si.Build.Worker.InstanceID, si.Build.Worker.Status)
			if r.transitionLast == nil {
				r.transitionLast = make(map[string]string)
			}
			if prevSig, seen := r.transitionLast[workerKey]; !seen || prevSig != sig {
				r.transitionLast[workerKey] = sig
				ts := r.formatTimestamp()
				msg := formatImageBuildWorkerBootLine(si.Build.Worker.InstanceID)
				if multiBuild {
					msg = componentProgressPrefix(name, img.ID) + msg
				}
				r.printTimestampLog(ts, fmt.Sprintf("… %s", msg))
				r.markImageBuildChecklistStepPrinted(img.ID, 1, msg)
			}
		}
	}
}

func (r *Renderer) emitImageBuildTaskEvent(imageID, name string, si state.Image, hasState bool, multiBuild bool) {
	r.trackImageBuildModelAcquisition(imageID, si, hasState)

	status := common.StagingTaskStatusQueued
	progress := common.StagingProgress{}
	var buildErr *common.StagingError
	if hasState {
		status = si.Build.Status
		progress = si.Build.Progress
		buildErr = si.Build.Error
		switch si.Status {
		case state.ImageStatusReady:
			status = common.StagingTaskStatusSucceeded
		case state.ImageStatusError:
			status = common.StagingTaskStatusFailed
		}
	}

	errDetail := string(status)
	if buildErr != nil {
		errDetail = common.ImageBuildFailureLine(buildErr)
	}

	label := imageBuildAssetLabel(name, imageID)
	var progressPrefix string
	if multiBuild {
		progressPrefix = componentProgressPrefix(name, imageID)
	}
	runningLead := "Starting image build"
	if r.imageBuildWatchReconnect {
		runningLead = "In-progress image build"
	}

	prevSnap := stagingProgressSnapshot{}
	if r.stagingTaskProgress != nil {
		prevSnap = r.stagingTaskProgress[imageID]
	}
	r.emitWatchTaskEvent(
		imageID,
		imageBuildComponentKey(imageID),
		status,
		progress,
		watchTaskLabels{
			running:        fmt.Sprintf("%s: %s…", runningLead, label),
			success:        fmt.Sprintf("Completed image build: %s", label),
			fail:           fmt.Sprintf("Image build failed for %s: %s", label, errDetail),
			progressPrefix: progressPrefix,
		},
		imageBuildDuration(si, r.componentElapsed(imageBuildComponentKey(imageID))),
		true,
	)
	var worker *common.StagingWorkerSnapshot
	if hasState && si.Build.Worker != nil {
		worker = si.Build.Worker
	}
	buildTask := common.StagingTask{
		Type:    common.StagingTaskTypeImageBuild,
		ImageID: imageID,
	}
	switch status {
	case common.StagingTaskStatusSucceeded:
		if line := r.consoleLink(imageID, clioutput.InfoImageConsoleLink, awsconsole.AMI(r.awsRegion, si.Build.Destination.AMIID)); line != "" {
			r.printIndentedStreamLine(line)
		}
	case common.StagingTaskStatusFailed, common.StagingTaskStatusCancelled:
		if prevSnap.status != status {
			if r.imageBuildFailureRendered == nil {
				r.imageBuildFailureRendered = make(map[string]struct{})
			}
			r.imageBuildFailureRendered[imageID] = struct{}{}
			if link := common.ImageBuildFailureLogLine(buildErr); link != "" {
				r.pauseDeployFooter()
				r.printIndentedStreamLine(link)
				r.resumeDeployFooter()
			} else {
				r.printStagingCloudWatchLink("fail:task:"+imageID, &buildTask, worker, false)
			}
		}
	}
}

// OnImageBuildsAlreadyComplete renders successful builds discovered before a watch
// starts. Only current build operations are included, even in a mixed failure result.
func (r *Renderer) OnImageBuildsAlreadyComplete(images []state.Image, building []plan.Image, names map[string]string) {
	if !r.verbose || r.dryRun {
		return
	}
	r.pauseDeployFooter()
	defer r.resumeDeployFooter()
	stateByID := deployment.IndexStateImages(images)
	headingPrinted := false
	for _, img := range building {
		si, ok := stateByID[img.ID]
		if !ok || si.Status != state.ImageStatusReady {
			continue
		}
		if !headingPrinted {
			r.printSectionHeading("Building Images")
			headingPrinted = true
		}
		name := img.Name
		if n := names[img.ID]; n != "" {
			name = n
		}
		r.emitImageBuildTaskEvent(img.ID, name, si, true, len(building) > 1)
	}
}

func (r *Renderer) trackImageBuildWorkerInstance(imageID string, si state.Image, hasState bool) {
	if !hasState || si.Build.Worker == nil {
		return
	}
	instanceID := strings.TrimSpace(si.Build.Worker.InstanceID)
	if instanceID == "" {
		return
	}
	if r.stagingTaskProgress == nil {
		r.stagingTaskProgress = make(map[string]stagingProgressSnapshot)
	}
	prev := r.stagingTaskProgress[imageID]
	prev.workerInstanceID = instanceID
	r.stagingTaskProgress[imageID] = prev
}

func (r *Renderer) trackImageBuildModelAcquisition(imageID string, si state.Image, hasState bool) {
	if !hasState {
		return
	}
	acquisition := strings.TrimSpace(si.Build.Destination.ModelAcquisition)
	if acquisition == "" {
		return
	}
	if r.stagingTaskProgress == nil {
		r.stagingTaskProgress = make(map[string]stagingProgressSnapshot)
	}
	prev := r.stagingTaskProgress[imageID]
	prev.modelAcquisition = acquisition
	r.stagingTaskProgress[imageID] = prev
}

// imageBuildAssetLabel formats a user-facing image reference for build watch lines.
// ImageBuildWatchIsReconnect reports whether the watch starts mid-checklist (resume or re-attach).
func (r *Renderer) ImageBuildWatchIsReconnect(stateImages []state.Image, building []plan.Image) bool {
	stateByID := make(map[string]state.Image, len(stateImages))
	for _, si := range stateImages {
		stateByID[si.ID] = si
	}
	for _, img := range building {
		si, ok := stateByID[img.ID]
		if !ok {
			continue
		}
		if isImageBuildChecklistProgress(si.Build.Progress) && si.Build.Progress.Step > 1 {
			return true
		}
	}
	return false
}

func imageBuildAssetLabel(name, imageID string) string {
	name = strings.TrimSpace(name)
	imageID = strings.TrimSpace(imageID)
	if name != "" && imageID != "" && name != imageID {
		return fmt.Sprintf("%s (%s)", name, imageID)
	}
	if imageID != "" {
		return imageID
	}
	return name
}

// componentProgressPrefix labels in-progress milestone lines for parallel workstreams.
func componentProgressPrefix(name, id string) string {
	label := imageBuildAssetLabel(name, id)
	if label == "" {
		return ""
	}
	return label + ": "
}
