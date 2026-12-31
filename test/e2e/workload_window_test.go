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

package e2e

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var errOperatorAbort = errors.New("operator requested abort and full teardown")

// Only this invocation can accept a request. Never reload the run sheet,
// credentials, resource limits or prices from the operator's request.
type windowRequest struct {
	RunID                       string
	Previous, Until             time.Time
	Approve                     bool
	Action                      string
	RetainIdle                  bool
	PreviousCents, CeilingCents int64
}

type windowChange struct {
	At, Previous, Until time.Time
	EstimateCents       int64
	CeilingCents        int64
}

type windowRecord struct {
	RunID            string
	Active           bool
	CanPause         bool
	Requested        string
	RequestedAt      time.Time
	Initial          workloadBudget
	CeilingCents     int64
	Outer            time.Time
	Deadline, Latest time.Time
	CleanupMinutes   int
	Changes          []windowChange
}

// An outer test timeout is immutable. The approval uses a separate timer
// so extensions reach already-running child contexts.
type workWindow struct {
	observer *runnerMonitor
	mu       sync.Mutex
	record   windowRecord
	ctx      context.Context
	cancel   context.CancelFunc
	timer    *time.Timer
	reminder *time.Timer
	logf     func(string, ...any)
	path     string
}

func windowLimit(b workloadBudget, cleanup time.Duration, outer time.Time) (time.Time, error) {
	if err := b.validate(); err != nil {
		return time.Time{}, err
	}
	if cleanup <= 0 {
		return time.Time{}, fmt.Errorf("a cleanup reserve is required")
	}
	if b.WorkDeadline.IsZero() {
		if !outer.IsZero() {
			return time.Time{}, fmt.Errorf("uncapped completion requires go test -timeout 0 to preserve cleanup")
		}
		return time.Time{}, nil
	}
	// Round down to whole seconds, just as the cost check rounds charges up.
	seconds := (b.CeilingCents - b.FixedEnvelopeCents - b.CleanupReserveCents) * 3600 / b.HourlyEnvelopeCents
	if b.Uncapped {
		seconds = 86400
	}
	limit := b.Started.Add(time.Duration(min(seconds, 86400)) * time.Second)
	if b.Completion {
		limit = b.WorkDeadline // Only the budget determines the cutoff in completion mode.
	}
	if !outer.IsZero() && outer.Add(-cleanup).Before(limit) {
		limit = outer.Add(-cleanup)
	}
	limit = limit.UTC().Truncate(time.Second)
	if limit.Before(b.WorkDeadline) {
		return time.Time{}, fmt.Errorf("test timeout must cover the full approved work and cleanup windows")
	}
	return limit, nil
}

func (w *workWindow) save(record windowRecord) error {
	return writeWindowFile(w.path, record, true)
}

func writeWindowFile(path string, record any, durable bool) error {
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".window-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil && durable {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (w *workWindow) arm() {
	// The caller holds mu. An old callback racing an extension checks the current
	// approval before cancelling, and expired approvals can never be revived.
	if w.record.Deadline.IsZero() {
		return
	}
	if w.logf != nil {
		deadline := w.record.Deadline
		w.reminder = time.AfterFunc(time.Until(deadline)-30*time.Minute, func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.record.Active && w.ctx.Err() == nil && w.record.Deadline.Equal(deadline) && time.Now().Before(deadline) {
				if w.record.Initial.Completion {
					w.logf("At most 30 minutes remain before the estimated spending reserve at %s. Monitor cleanup access.", deadline.Format(time.RFC3339))
					return
				}
				w.logf("At most 30 minutes of approved work remain. Deadline %s, latest possible extension %s. Work continues unless a limit is reached.", deadline.Format(time.RFC3339), w.record.Latest.Format(time.RFC3339))
			}
		})
	}
	w.timer = time.AfterFunc(time.Until(w.record.Deadline), func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		if !time.Now().Before(w.record.Deadline) {
			w.cancel()
		}
	})
}

func (w *workWindow) request(req windowRequest) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.record
	if !req.Approve || req.RunID != r.RunID || !req.Previous.Equal(r.Deadline) {
		return fmt.Errorf("explicit approval for this run and current deadline is required")
	}
	now := time.Now().UTC()
	if !r.Active || w.ctx.Err() != nil || (!r.Deadline.IsZero() && !now.Before(r.Deadline)) {
		return fmt.Errorf("work window is closed")
	}
	if r.Requested == "abort" || (r.Requested == "pause" && req.Action != "abort") {
		return fmt.Errorf("a stop has already been requested")
	}
	if req.Action != "raise" && (req.CeilingCents != 0 || req.PreviousCents != 0) {
		return fmt.Errorf("unexpected spending change")
	}
	switch req.Action {
	case "abort", "pause":
		if !req.Until.IsZero() || req.RetainIdle != (req.Action == "pause") || (req.Action == "pause" && !r.CanPause) {
			return fmt.Errorf("pause requires a shared checkpoint opportunity and approval for continuing idle charges")
		}
		r.Requested, r.RequestedAt = req.Action, now
		r.CanPause = false
		if req.Action == "abort" {
			// Even a failed evidence write must stop work and forbid retention.
			w.record = r
			w.cancel()
		}
		if err := w.save(r); err != nil {
			return fmt.Errorf("cannot record operator request, check runner and teardown")
		}
		w.record = r
		return nil
	case "raise":
		if r.Initial.Uncapped || req.RetainIdle || !req.Until.IsZero() || req.PreviousCents != r.CeilingCents || req.CeilingCents <= r.CeilingCents || req.CeilingCents%100 != 0 {
			return fmt.Errorf("approve an increase from the current finite ceiling in whole dollars")
		}
	case "extend":
		if r.Initial.Completion || req.RetainIdle {
			return fmt.Errorf("only explicit work deadlines can be extended")
		}
	default:
		return fmt.Errorf("unknown operator action")
	}
	b := r.Initial
	if r.CeilingCents > 0 {
		b.CeilingCents = r.CeilingCents
	}
	b.WorkDeadline = r.Deadline
	if err := b.check(now); err != nil {
		return err
	}
	if req.Action == "raise" {
		b.CeilingCents = req.CeilingCents
		if b.Completion {
			var err error
			b.WorkDeadline, err = b.spendingLimit()
			if err != nil {
				return err
			}
		}
		latest, err := windowLimit(b, time.Duration(r.CleanupMinutes)*time.Minute, r.Outer)
		if err != nil {
			return err
		}
		r.Latest = latest
		r.CeilingCents = b.CeilingCents
	} else {
		if !req.Until.After(r.Deadline) || req.Until.After(r.Latest) || req.Until.Nanosecond() != 0 {
			return fmt.Errorf("choose a later whole-second deadline within the spending, runner and cleanup limits")
		}
		b.WorkDeadline = req.Until.UTC()
	}
	if err := b.validate(); err != nil {
		return err
	}
	cost, err := b.estimatedCents(b.WorkDeadline)
	if err != nil {
		return err
	}
	r.Changes = append(r.Changes, windowChange{now, r.Deadline, b.WorkDeadline, cost + b.CleanupReserveCents, b.CeilingCents})
	r.Deadline = b.WorkDeadline
	if err := w.save(r); err != nil {
		return fmt.Errorf("cannot record approval")
	}
	w.timer.Stop()
	if w.reminder != nil {
		w.reminder.Stop()
	}
	w.record = r
	w.arm()
	return nil
}

// A pause drains the current batch or service. Close admission atomically
// before the last row, since its reset removes the final reusable image.
func (b workloadBudget) pauseRequested(lastRow bool) (bool, error) {
	w := b.window
	if w == nil {
		return false, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.record.Requested == "abort" {
		return false, errOperatorAbort
	}
	if w.record.Requested == "pause" {
		return true, nil
	}
	if lastRow && w.record.CanPause {
		w.record.CanPause = false
		return false, w.save(w.record)
	}
	return false, nil
}

func (b workloadBudget) current() workloadBudget {
	if w := b.window; w != nil {
		w.mu.Lock()
		b.WorkDeadline = w.record.Deadline
		if w.record.CeilingCents > 0 {
			b.CeilingCents = w.record.CeilingCents
		}
		w.mu.Unlock()
		b.window = nil
	}
	return b
}

func optionalDeadline(ctx context.Context, limit time.Time) (context.Context, context.CancelFunc) {
	if limit.IsZero() {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, limit)
}

func (b workloadBudget) workContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if b.window == nil {
		return optionalDeadline(ctx, b.WorkDeadline)
	}
	// Do not reinstall the launch deadline inside the row. Propagate both
	// cancellation sources even when a caller supplies a different parent.
	limit, _ := b.window.ctx.Deadline()
	work, cancel := optionalDeadline(ctx, limit)
	stop := context.AfterFunc(b.window.ctx, cancel)
	return work, func() { stop(); cancel() }
}

// Stop accepting approvals before a pause or final cleanup. Keep the work
// timer in force until the owner unwinds, independently of cleanup's context.
func (b workloadBudget) sealWindow() error {
	w := b.window
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.record.Active {
		return nil
	}
	w.record.Active, w.record.CanPause = false, false
	if w.reminder != nil {
		w.reminder.Stop()
	}
	err := w.save(w.record)
	if w.record.Requested == "abort" {
		return errors.Join(errOperatorAbort, err)
	}
	return err
}

func (w *workWindow) handle(conn net.Conn) error {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	line, err := bufio.NewReaderSize(conn, 1024).ReadSlice('\n')
	var req windowRequest
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	if err != nil || dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
		err = fmt.Errorf("invalid work window request")
	} else {
		err = w.request(req)
	}
	if err != nil {
		fmt.Fprintln(conn, err)
	} else {
		fmt.Fprintln(conn, "accepted")
		w.logf("Accepted operator request %s for run %s", req.Action, req.RunID)
	}
	return err
}

// Long builds and cold starts can legitimately go quiet. Report the age of
// the last durable progress record without cancelling healthy work.
func (w *workWindow) monitor(ctx context.Context, campaign string) {
	tick := time.NewTicker(15 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			w.mu.Lock()
			r := w.record
			w.mu.Unlock()
			if !r.Active {
				return
			}
			if cost, err := r.Initial.estimatedCents(now); err == nil {
				w.logf("Elapsed estimate at peak rates including fixed costs and cleanup $%.2f", float64(cost+r.Initial.CleanupReserveCents)/100)
			}
			if campaign != "" {
				if info, err := os.Stat(campaign); err == nil && now.Sub(info.ModTime()) >= 30*time.Minute {
					w.logf("No campaign checkpoint for %v. Check the current operation, access and inventory.", now.Sub(info.ModTime()).Truncate(time.Minute))
				}
			}
		}
	}
}

// A short, owner-only local Unix socket avoids a network listener and stale
// request files. The evidence record remains after the socket is removed.
func openWorkWindow(parent context.Context, dir string, b workloadBudget, cleanup time.Duration, outer time.Time, shared bool, logf func(string, ...any)) (*workWindow, func(), error) {
	limit, err := windowLimit(b, cleanup, outer)
	if err != nil {
		return nil, nil, err
	}
	if err = b.check(time.Now()); err != nil {
		return nil, nil, err
	}
	if err = validatePrivateEvidence(dir, false); err != nil {
		return nil, nil, err
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return nil, nil, err
	}
	runID := hex.EncodeToString(id[:])
	socketDir := filepath.Join("/tmp", "lvx-window-"+runID)
	if err = os.Mkdir(socketDir, 0700); err != nil {
		return nil, nil, err
	}
	listener, err := net.Listen("unix", filepath.Join(socketDir, "control"))
	if err != nil {
		os.Remove(socketDir)
		return nil, nil, err
	}
	// The replaceable timer enforces the approval. Only the outer test
	// timeout is immutable, so an approved increase reaches running steps.
	var hardStop time.Time
	if !outer.IsZero() {
		hardStop = outer.Add(-cleanup)
	}
	ctx, cancel := optionalDeadline(parent, hardStop)
	w := &workWindow{
		ctx: ctx, cancel: cancel, logf: logf, path: filepath.Join(dir, "work-window.json"),
		record: windowRecord{RunID: runID, Active: true, CanPause: shared, Initial: b, Outer: outer, CeilingCents: b.CeilingCents, Deadline: b.WorkDeadline, Latest: limit, CleanupMinutes: int(cleanup / time.Minute)},
	}
	if err = w.save(w.record); err != nil {
		cancel()
		listener.Close()
		os.Remove(socketDir)
		return nil, nil, err
	}
	w.mu.Lock()
	w.arm()
	w.mu.Unlock()
	done := make(chan struct{})
	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		file := ""
		if shared {
			root := dir
			if strings.HasPrefix(filepath.Base(root), "continuation-") {
				root = filepath.Dir(root)
			}
			file = filepath.Join(root, "campaign.json")
		}
		w.monitor(ctx, file)
	}()
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			if err = w.handle(conn); err != nil {
				logf("Operator request refused: %v", err)
			}
		}
	}()
	cutoff := "none"
	if !b.WorkDeadline.IsZero() {
		cutoff = b.WorkDeadline.Format(time.RFC3339)
	}
	logf("Work window %s, run %s, cutoff %s, completion mode %t, uncapped spending %t", w.path, runID, cutoff, b.Completion, b.Uncapped)
	closeWindow := func() {
		cancel()
		listener.Close()
		<-done
		<-monitorDone
		w.mu.Lock()
		if w.timer != nil {
			w.timer.Stop()
		}
		if w.reminder != nil {
			w.reminder.Stop()
		}
		w.mu.Unlock()
		os.Remove(socketDir)
	}
	return w, closeWindow, nil
}

func startWorkWindow(t *testing.T, dir string, b *workloadBudget, cleanup time.Duration, shared bool, project liveAWSProject) context.Context {
	t.Helper()
	outer, _ := t.Deadline()
	w, closeWindow, err := openWorkWindow(t.Context(), dir, *b, cleanup, outer, shared, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	b.window = w
	t.Cleanup(w.startMonitor(project))
	t.Cleanup(func() {
		if err := b.sealWindow(); err != nil {
			t.Error("cannot close work window record")
		}
		closeWindow()
	})
	return w.ctx
}
