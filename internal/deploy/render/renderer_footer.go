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
	"strings"
	"time"

	"lvx-deploy/internal/clioutput"
)

const deployFooterHeartbeatInterval = time.Second

// watchFooterKind selects which live-watch footer to redraw.
type watchFooterKind int

const (
	watchFooterNone watchFooterKind = iota
	watchFooterBootstrap
	watchFooterASGDelete
	watchFooterModelStaging
	watchFooterImageBuild
)

func (r *Renderer) startDeployFooter() {
	if r.deployStartedAt.IsZero() {
		r.deployStartedAt = r.now()
	}
	r.deployFooterActive = true
	r.watchFooterLines = 0
}

func (r *Renderer) ensureDeployFooterHeartbeat() {
	if !r.deployFooterActive {
		return
	}
	r.startDeployFooterHeartbeat()
}

func (r *Renderer) endDeployFooter() {
	r.stopDeployFooterHeartbeat()
	r.footerMu.Lock()
	r.footerPauseDepth = 0
	r.footerMu.Unlock()
	r.clearDeployFooter()
	r.deployFooterActive = false
	r.watchKind = watchFooterNone
	r.watchEnterHint = ""
	r.watchExtraHints = nil
	r.deferWatchFooterRedraw = false
	r.watchHeadingFooterHold = 0
}

func (r *Renderer) startWatch(kind watchFooterKind, enterHint string, extraHints ...string) {
	if r.transitionLast == nil {
		r.transitionLast = make(map[string]string)
	}
	if r.deployStartedAt.IsZero() {
		r.deployStartedAt = r.now()
	}
	if !r.deployFooterActive {
		r.deployFooterActive = true
	}
	r.startDeployFooterHeartbeat()
	r.watchKind = kind
	r.watchEnterHint = enterHint
	r.watchExtraHints = extraHints
	r.watchPhaseStartedAt = r.now()
	r.watchPhaseReported = false
	r.watchPhaseDetached = false
	r.watchPhaseFailed = false
	r.watchFooterLines = 0
	r.deferWatchFooterRedraw = true
	if r.deployFooterActive {
		r.clearDeployFooter()
	}
}

func (r *Renderer) endWatch() {
	kind := r.watchKind
	detached := r.watchPhaseDetached
	failed := r.watchPhaseFailed
	r.pauseDeployFooter()
	if kind == watchFooterModelStaging {
		r.commitModelStagingBoard()
	}
	if kind != watchFooterNone && !detached && !failed {
		r.printWatchPhaseComplete(kind)
	}
	r.watchPhaseFailed = false
	r.watchKind = watchFooterNone
	r.watchEnterHint = ""
	r.watchExtraHints = nil
	r.transitionLast = nil
	r.modelStagingSnapshotKey = ""
	r.stagingTaskProgress = nil
	if detached {
		r.footerMu.Lock()
		r.footerPauseDepth = 0
		r.footerMu.Unlock()
		r.clearDeployFooter()
		return
	}
	r.resumeDeployFooter()
	r.clearDeployFooter()
}

func (r *Renderer) pauseDeployFooter() {
	r.footerMu.Lock()
	defer r.footerMu.Unlock()
	r.footerPauseDepth++
	if r.footerPauseDepth == 1 {
		r.clearDeployFooterLocked()
	}
}

func (r *Renderer) resumeDeployFooter() {
	r.footerMu.Lock()
	if r.footerPauseDepth == 0 {
		r.footerMu.Unlock()
		return
	}
	r.footerPauseDepth--
	shouldRedraw := r.footerPauseDepth == 0 && r.deployFooterActive
	r.footerMu.Unlock()
	if shouldRedraw {
		r.redrawDeployFooter()
	}
}

func (r *Renderer) clearDeployFooter() {
	r.footerMu.Lock()
	defer r.footerMu.Unlock()
	r.clearDeployFooterLocked()
}

func (r *Renderer) clearDeployFooterLocked() {
	if r.liveFooter && r.watchFooterLines > 0 {
		n := r.watchFooterLines
		r.watchFooterLines = 0
		r.footerMu.Unlock()
		r.ClearLines(n)
		r.footerMu.Lock()
	}
}

func (r *Renderer) shouldShowDeployFooter() bool {
	if r.watchKind != watchFooterNone || r.watchHeadingFooterHold > 0 {
		return true
	}
	return r.activeComponentKey != ""
}

func (r *Renderer) redrawDeployFooter() {
	r.footerMu.Lock()
	defer r.footerMu.Unlock()
	if r.deferWatchFooterRedraw || !r.deployFooterActive || r.footerPauseDepth > 0 {
		return
	}
	if !r.shouldShowDeployFooter() {
		if r.liveFooter && r.watchFooterLines > 0 {
			r.clearDeployFooterLocked()
		}
		return
	}
	if r.liveFooter {
		r.clearDeployFooterLocked()
		r.watchFooterLines = r.printDeployFooterLocked()
		return
	}
	if r.watchFooterLines == 0 {
		r.watchFooterLines = r.printDeployFooterLocked()
	}
}

// printDeployFooterLocked draws the footer below stream content and returns how many terminal
// lines it occupies, including the blank row above it. The live footer is an untracked overlay
// (erased by clearDeployFooter); otherwise the footer is a normal block left in scrollback.
func (r *Renderer) printDeployFooterLocked() int {
	if !r.deployFooterActive {
		return 0
	}
	lines := []string{r.formatWatchFooterStatusLine()}
	hasHints := r.watchKind != watchFooterNone &&
		((r.interactive && r.watchEnterHint != "") || len(r.watchExtraHints) > 0)
	if hasHints {
		lines = append(lines, "")
		if r.interactive && r.watchEnterHint != "" {
			lines = append(lines, clioutput.StatusLine(r.sty, clioutput.CheckboxInfo, r.watchEnterHint))
		}
		for _, hint := range r.watchExtraHints {
			lines = append(lines, clioutput.StatusLine(r.sty, clioutput.CheckboxWarn, hint))
		}
	}
	body := strings.Join(lines, "\n")
	if r.liveFooter {
		_ = r.stream.Overlay().WriteRaw("\n" + body + "\n")
	} else {
		_ = r.stream.Block(body)
	}
	return len(lines) + 1
}

func (r *Renderer) startDeployFooterHeartbeat() {
	if !r.liveFooter || r.footerHeartbeatStop != nil {
		return
	}
	stop := make(chan struct{})
	r.footerHeartbeatStop = stop
	go func() {
		ticker := time.NewTicker(deployFooterHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				r.TickWatchHeartbeat()
			}
		}
	}()
}

func (r *Renderer) stopDeployFooterHeartbeat() {
	if r.footerHeartbeatStop == nil {
		return
	}
	close(r.footerHeartbeatStop)
	r.footerHeartbeatStop = nil
}

func (r *Renderer) formatWatchFooterStatusLine() string {
	return formatWatchElapsed(r.deployElapsed()) + " elapsed" + r.elapsedQualifierSuffix()
}

func (r *Renderer) elapsedQualifierSuffix() string {
	if r.elapsedQualifier == "" {
		return ""
	}
	return " " + r.sty.Muted(r.elapsedQualifier)
}

func formatWatchElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	d = d.Truncate(time.Second)
	totalSec := int(d.Seconds())
	if totalSec < 60 {
		return fmt.Sprintf("%ds", totalSec)
	}
	min := totalSec / 60
	sec := totalSec % 60
	if min < 60 {
		return fmt.Sprintf("%dm %02ds", min, sec)
	}
	hr := min / 60
	min %= 60
	return fmt.Sprintf("%dh %02dm %02ds", hr, min, sec)
}

// redrawWatchFooter keeps the staging/bootstrap watch call sites readable.
func (r *Renderer) redrawWatchFooter() {
	r.redrawDeployFooter()
}

// clearWatchFooter keeps the staging/bootstrap watch call sites readable.
func (r *Renderer) clearWatchFooter() {
	r.clearDeployFooter()
}
