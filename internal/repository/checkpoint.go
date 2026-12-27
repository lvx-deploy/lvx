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

package repository

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"

	"gopkg.in/yaml.v3"
)

const checkpointFile = "pending-save.yaml"

type saveReceipt struct {
	Version         int          `yaml:"version"`
	PlanBefore      string       `yaml:"plan_before"`
	StateBefore     string       `yaml:"state_before"`
	StateAfter      string       `yaml:"state_after"`
	PlanPayloadHash string       `yaml:"plan_payload_hash"`
	PlanAfterHash   string       `yaml:"plan_after_hash"`
	PlanAfter       plan.Project `yaml:"plan_after"`
}

// Checkpoint records observed state before publishing desired intent cleanup.
// Atomic file writes alone could replay a completed key rotation if the state
// write succeeds but the plan still requests rotation. The mutation owner
// prepares a receipt before writing state to bridge interruption between
// files without changing their schemas. publishPlan=false leaves publication to
// the next checkpoint/session; completed state-only operations are recoverable.
func Checkpoint(repo Repository, observed state.Project, desired *plan.Project, publishPlan bool) error {
	if err := RecoverCheckpoint(repo); err != nil {
		return err
	}
	if desired == nil || !repo.PlanExists() {
		return repo.WriteState(observed)
	}
	planData, err := planYAML(*desired)
	if err != nil {
		return err
	}
	beforePlan, err := fileHash(repo.GetPlanPath())
	if err != nil {
		return err
	}
	afterPlan := dataHash(planData)
	if beforePlan == afterPlan {
		return repo.WriteState(observed)
	}
	stateData, err := stateYAML(observed)
	if err != nil {
		return err
	}
	beforeState, err := fileHash(repo.GetStatePath())
	if err != nil {
		return err
	}
	path, err := receiptPath(repo)
	if err != nil {
		return err
	}
	payload, err := MarshalYAML(*desired)
	if err != nil {
		return err
	}
	receipt := saveReceipt{PlanPayloadHash: dataHash(payload), Version: 1, PlanBefore: beforePlan, StateBefore: beforeState, StateAfter: dataHash(stateData), PlanAfterHash: afterPlan, PlanAfter: *desired}
	data, err := MarshalYAML(receipt)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err := syncDirectory(filepath.Dir(filepath.Dir(path))); err != nil {
		return fmt.Errorf("sync project save directory entry: %w", err)
	}
	if err := writeAtomic(path, data, nativeFileOps); err != nil {
		return fmt.Errorf("prepare project save receipt: %w", err)
	}
	if err := repo.WriteState(observed); err != nil {
		return fmt.Errorf("checkpoint state: %w", err)
	}
	if !publishPlan {
		return nil
	}
	if err := repo.WritePlan(*desired); err != nil {
		return fmt.Errorf("publish checkpointed plan: %w", err)
	}
	return removeReceipt(path)
}

// RecoverCheckpoint completes a prepared plan publication only when both files
// still match the recorded boundary. It must run under mutation ownership,
// before reading a snapshot for new work. Preserve both files and the receipt
// on conflicts. Dropping it can lose evidence of an already completed action.
func RecoverCheckpoint(repo Repository) error {
	path, err := receiptPath(repo)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read project save receipt: %w", err)
	}
	var receipt saveReceipt
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&receipt); err != nil {
		return fmt.Errorf("invalid project save receipt %s: %w", path, err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("invalid trailing data in project save receipt: %s", path)
	}
	payload, err := MarshalYAML(receipt.PlanAfter)
	if err != nil {
		return err
	}
	if dataHash(payload) != receipt.PlanPayloadHash {
		return fmt.Errorf("prepared plan checksum mismatch in %s", path)
	}
	prepared, err := planYAML(receipt.PlanAfter)
	if err != nil {
		return fmt.Errorf("invalid prepared plan in %s: %w", path, err)
	}
	if receipt.Version != 1 || receipt.PlanBefore == "" || receipt.StateBefore == "" || receipt.StateAfter == "" || receipt.PlanAfterHash == "" {
		return fmt.Errorf("incomplete project save receipt: %s", path)
	}
	planHash, err := fileHash(repo.GetPlanPath())
	if err != nil {
		return err
	}
	stateHash, err := fileHash(repo.GetStatePath())
	if err != nil {
		return err
	}
	switch {
	case stateHash == receipt.StateAfter:
		if planHash == receipt.PlanBefore {
			if err := repo.WritePlan(receipt.PlanAfter); err != nil {
				return fmt.Errorf("recover checkpointed plan: %w", err)
			}
		} else if planHash != receipt.PlanAfterHash && planHash != dataHash(prepared) {
			return fmt.Errorf("interrupted project save conflicts with current plan; inspect %s before continuing", path)
		}
	case stateHash == receipt.StateBefore && planHash == receipt.PlanBefore:
		// State was not replaced. Keep the old plan so normal provider recovery runs.
	default:
		return fmt.Errorf("interrupted project save conflicts with current plan/state; inspect %s before continuing", path)
	}
	return removeReceipt(path)
}

func receiptPath(repo Repository) (string, error) {
	paths, err := projectPaths(repo)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(paths[0]), defaults.LocalConfigDir, checkpointFile), nil
}

func dataHash(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }
func fileHash(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "absent", nil
	}
	if err != nil {
		return "", err
	}
	return dataHash(data), nil
}
func removeReceipt(path string) error {
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove project save receipt: %w", err)
	}
	if err := syncDirectory(filepath.Dir(path)); err != nil {
		return fmt.Errorf("project save completed but receipt cleanup durability could not be confirmed: %w", err)
	}
	return nil
}
