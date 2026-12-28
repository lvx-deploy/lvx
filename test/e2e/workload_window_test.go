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
	"sync"
	"testing"
	"time"
)

var errOperatorAbort = errors.New("operator requested abort and full teardown")

// Only this invocation can accept a request. Never reload the run sheet,
// credentials, resource limits or prices from the operator's request.
type windowRequest struct {
	RunID           string
	Previous, Until time.Time
	Approve         bool
	Action          string
	RetainIdle      bool
}

type windowChange struct {
	At, Previous, Until time.Time
	EstimateCents       int64
}

type windowRecord struct {
	RunID            string
	Active           bool
	CanPause         bool
	Requested        string
	RequestedAt      time.Time
	Initial          workloadBudget
	Deadline, Latest time.Time
	CleanupMinutes   int
	Changes          []windowChange
}

// The context has an immutable upper bound. The earlier approved cutoff has
// its own timer, so extending it also works for already-running child contexts.
type workWindow struct {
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
		return time.Time{}, fmt.Errorf("extensions require a cleanup reserve and finite spending ceiling")
	}
	// Round down to whole seconds, just as the cost check rounds charges up.
	seconds := (b.CeilingCents - b.FixedEnvelopeCents - b.CleanupReserveCents) * 3600 / b.HourlyEnvelopeCents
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
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(w.path), ".window-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), w.path)
}

func (w *workWindow) arm() {
	// The caller holds mu. An old callback racing an extension checks the current
	// approval before cancelling, and expired approvals can never be revived.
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
	if !r.Active || w.ctx.Err() != nil || !now.Before(r.Deadline) {
		return fmt.Errorf("work window is closed")
	}
	if r.Requested == "abort" || (r.Requested == "pause" && req.Action != "abort") {
		return fmt.Errorf("a stop has already been requested")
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
	case "extend":
		if r.Initial.Completion || req.RetainIdle {
			return fmt.Errorf("only explicit work deadlines can be extended")
		}
	default:
		return fmt.Errorf("unknown operator action")
	}
	b := r.Initial
	b.WorkDeadline = r.Deadline
	if err := b.check(now); err != nil {
		return err
	}
	if !req.Until.After(r.Deadline) || req.Until.After(r.Latest) || req.Until.Nanosecond() != 0 {
		return fmt.Errorf("choose a later whole-second deadline within the spending, runner and cleanup limits")
	}
	b.WorkDeadline = req.Until.UTC()
	if err := b.validate(); err != nil {
		return err
	}
	cost, err := b.estimatedCents(b.WorkDeadline)
	if err != nil {
		return err
	}
	r.Changes = append(r.Changes, windowChange{now, r.Deadline, b.WorkDeadline, cost + b.CleanupReserveCents})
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
		w.mu.Unlock()
		b.window = nil
	}
	return b
}

func (b workloadBudget) workContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if b.window == nil {
		return context.WithDeadline(ctx, b.WorkDeadline)
	}
	// Do not reinstall the launch deadline inside the row. Propagate both
	// cancellation sources even when a caller supplies a different parent.
	limit, _ := b.window.ctx.Deadline()
	work, cancel := context.WithDeadline(ctx, limit)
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
	ctx, cancel := context.WithDeadline(parent, limit)
	w := &workWindow{
		ctx: ctx, cancel: cancel, logf: logf, path: filepath.Join(dir, "work-window.json"),
		record: windowRecord{RunID: runID, Active: true, CanPause: shared, Initial: b, Deadline: b.WorkDeadline, Latest: limit, CleanupMinutes: int(cleanup / time.Minute)},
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
	logf("Work window %s, run %s, cutoff %s, completion mode %t", w.path, runID, b.WorkDeadline.Format(time.RFC3339), b.Completion)
	closeWindow := func() {
		cancel()
		listener.Close()
		<-done
		w.mu.Lock()
		w.timer.Stop()
		if w.reminder != nil {
			w.reminder.Stop()
		}
		w.mu.Unlock()
		os.Remove(socketDir)
	}
	return w, closeWindow, nil
}

func startWorkWindow(t *testing.T, dir string, b *workloadBudget, cleanup time.Duration, shared bool) context.Context {
	t.Helper()
	outer, _ := t.Deadline()
	w, closeWindow, err := openWorkWindow(t.Context(), dir, *b, cleanup, outer, shared, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	b.window = w
	t.Cleanup(func() {
		if err := b.sealWindow(); err != nil {
			t.Error("cannot close work window record")
		}
		closeWindow()
	})
	return w.ctx
}
