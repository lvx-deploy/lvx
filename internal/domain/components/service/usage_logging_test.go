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

package service

import (
	"context"
	"strings"
	"testing"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"

	"github.com/spf13/cobra"
)

func boolPtr(v bool) *bool { return &v }

func newAddOptsWithFlags(t *testing.T, args ...string) (*Handler, *ServiceAddOptions, *cobra.Command) {
	t.Helper()
	h := &Handler{}
	opts := &ServiceAddOptions{
		ScalingOptions: command.ScalingOptions{
			MinInstances: intPtr(defaults.ServiceMinInstances),
			MaxInstances: intPtr(defaults.ServiceMaxInstances),
		},
	}
	cmd := &cobra.Command{}
	h.RegisterAddFlags(cmd, opts)
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	if err := h.BindAddFlags(cmd, opts); err != nil {
		t.Fatal(err)
	}
	return h, opts, cmd
}

func TestAddFlags_UsageLoggingDefaultsWhenOmitted(t *testing.T) {
	_, opts, _ := newAddOptsWithFlags(t)
	if opts.UsageLogging != nil || opts.UsageLogRetention != nil {
		t.Fatalf("omitted flags must stay nil, got %+v", opts)
	}
	got := usageLoggingForPlan(opts)
	if !got.Usage.IsEnabled() || got.Usage.Enabled == nil {
		t.Fatalf("default should persist explicit enabled=true, got %+v", got.Usage)
	}
	if got.Usage.RetentionDays != plan.DefaultUsageLogRetentionDays {
		t.Fatalf("retention = %d", got.Usage.RetentionDays)
	}
}

func TestAddFlags_UsageLoggingFalse(t *testing.T) {
	_, opts, _ := newAddOptsWithFlags(t, "--"+flags.ServiceUsageLogging+"=false")
	if opts.UsageLogging == nil || *opts.UsageLogging {
		t.Fatalf("UsageLogging = %v, want false", opts.UsageLogging)
	}
	got := usageLoggingForPlan(opts)
	if got.Usage.Enabled == nil || *got.Usage.Enabled {
		t.Fatalf("explicit false must be persisted, got %+v", got.Usage)
	}
	if got.Usage.RetentionDays != plan.DefaultUsageLogRetentionDays {
		t.Fatalf("retention = %d", got.Usage.RetentionDays)
	}
}

func TestAddFlags_UsageLogRetention(t *testing.T) {
	_, opts, _ := newAddOptsWithFlags(t, "--"+flags.ServiceUsageLogRetention, "14")
	if opts.UsageLogRetention == nil || *opts.UsageLogRetention != 14 {
		t.Fatalf("UsageLogRetention = %v", opts.UsageLogRetention)
	}
	got := usageLoggingForPlan(opts)
	if !got.Usage.IsEnabled() || got.Usage.RetentionDays != 14 {
		t.Fatalf("logging = %+v", got.Usage)
	}
}

func TestAddFlags_UsageLoggingHelpDocumentsDefaults(t *testing.T) {
	cmd := &cobra.Command{}
	(&Handler{}).RegisterAddFlags(cmd, &ServiceAddOptions{})
	enabled := cmd.Flags().Lookup(flags.ServiceUsageLogging)
	retention := cmd.Flags().Lookup(flags.ServiceUsageLogRetention)
	if enabled == nil || retention == nil {
		t.Fatal("usage logging flags not registered on add")
	}
	if enabled.DefValue != "true" || !strings.Contains(enabled.Usage, "Enabled by default") {
		t.Fatalf("usage-logging help = default %q usage %q", enabled.DefValue, enabled.Usage)
	}
	if retention.DefValue != "7" || !strings.Contains(retention.Usage, "7 days") {
		t.Fatalf("usage-log-retention help = default %q usage %q", retention.DefValue, retention.Usage)
	}
}

func TestEditFlags_UsageLoggingOnlySetWhenProvided(t *testing.T) {
	h := &Handler{}
	cmd := &cobra.Command{}
	h.RegisterEditFlags(cmd, &ServiceEditOptions{})

	opts := &ServiceEditOptions{}
	if err := cmd.ParseFlags(nil); err != nil {
		t.Fatal(err)
	}
	if err := h.BindEditFlags(cmd, opts); err != nil {
		t.Fatal(err)
	}
	if opts.UsageLogging != nil || opts.UsageLogRetention != nil {
		t.Fatalf("unset edit flags must stay nil, got %+v", opts)
	}

	cmd = &cobra.Command{}
	h.RegisterEditFlags(cmd, &ServiceEditOptions{})
	opts = &ServiceEditOptions{}
	if err := cmd.ParseFlags([]string{"--" + flags.ServiceUsageLogging + "=false", "--" + flags.ServiceUsageLogRetention, "30"}); err != nil {
		t.Fatal(err)
	}
	if err := h.BindEditFlags(cmd, opts); err != nil {
		t.Fatal(err)
	}
	if opts.UsageLogging == nil || *opts.UsageLogging {
		t.Fatalf("UsageLogging = %v, want false", opts.UsageLogging)
	}
	if opts.UsageLogRetention == nil || *opts.UsageLogRetention != 30 {
		t.Fatalf("UsageLogRetention = %v, want 30", opts.UsageLogRetention)
	}
}

func TestValidateAddFlags_UsageLogRetention(t *testing.T) {
	v := &flagValidator{}
	min, max := scalingDefaults()
	base := func(retention *int) *ServiceAddOptions {
		return &ServiceAddOptions{
			Image:             "img-1",
			UsageLogRetention: retention,
			ScalingOptions:    command.ScalingOptions{MinInstances: &min, MaxInstances: &max},
		}
	}
	if errs := v.ValidateAddFlags(context.Background(), base(intPtr(14))); len(errs) != 0 {
		t.Fatalf("valid retention rejected: %v", errs)
	}
	if errs := v.ValidateAddFlags(context.Background(), base(nil)); len(errs) != 0 {
		t.Fatalf("omitted retention rejected: %v", errs)
	}
	errs := v.ValidateAddFlags(context.Background(), base(intPtr(10)))
	if len(errs) != 1 || !strings.Contains(errs[0], flags.ServiceUsageLogRetention) {
		t.Fatalf("invalid retention errs = %v", errs)
	}
}

func TestValidateEditFlags_UsageLoggingCountsAsField(t *testing.T) {
	v := &flagValidator{}
	if errs := v.ValidateEditFlags(context.Background(), &ServiceEditOptions{UsageLogging: boolPtr(false)}); len(errs) != 0 {
		t.Fatalf("--usage-logging alone should be a valid edit, got %v", errs)
	}
	if errs := v.ValidateEditFlags(context.Background(), &ServiceEditOptions{UsageLogRetention: intPtr(30)}); len(errs) != 0 {
		t.Fatalf("--usage-log-retention alone should be a valid edit, got %v", errs)
	}
	errs := v.ValidateEditFlags(context.Background(), &ServiceEditOptions{UsageLogRetention: intPtr(0)})
	if len(errs) != 1 || !strings.Contains(errs[0], flags.ServiceUsageLogRetention) {
		t.Fatalf("retention 0 errs = %v", errs)
	}
	errs = v.ValidateEditFlags(context.Background(), &ServiceEditOptions{})
	if len(errs) != 1 || !strings.Contains(errs[0], flags.ServiceUsageLogging) {
		t.Fatalf("empty edit should list usage logging flags, got %v", errs)
	}
}

func serviceWithLogging(logging plan.ServiceLogging) types.Service {
	return types.Service{
		ID: "srv-1",
		Plan: types.ServiceConfig{
			Name:               "api",
			ImageID:            "img-1",
			TensorParallelSize: 2,
			Scaling:            plan.ServiceScaling{MinInstances: 1, MaxInstances: 3, ConcurrencyTarget: 1.8},
			Logging:            logging,
		},
	}
}

func TestUpdateComponent_UsageLoggingEdits(t *testing.T) {
	u := &updater{}
	srv := serviceWithLogging(plan.EffectiveServiceLogging(plan.ServiceLogging{}))

	updated, err := u.UpdateComponent(context.Background(), &srv, &ServiceEditOptions{UsageLogging: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	got := updated.Plan.Logging.Usage
	if got.Enabled == nil || *got.Enabled {
		t.Fatalf("enabled = %v, want false", got.Enabled)
	}
	if got.RetentionDays != plan.DefaultUsageLogRetentionDays {
		t.Fatalf("retention changed unexpectedly: %d", got.RetentionDays)
	}
	if srv.Plan.Logging.Usage.IsEnabled() != true {
		t.Fatal("edit must not mutate the original service")
	}

	updated, err = u.UpdateComponent(context.Background(), updated, &ServiceEditOptions{UsageLogRetention: intPtr(30)})
	if err != nil {
		t.Fatal(err)
	}
	got = updated.Plan.Logging.Usage
	if got.RetentionDays != 30 || got.IsEnabled() {
		t.Fatalf("retention edit should keep enabled=false, got %+v", got)
	}
}

func TestUpdateComponent_UnrelatedEditPreservesLogging(t *testing.T) {
	u := &updater{}
	off := false
	srv := serviceWithLogging(plan.ServiceLogging{Usage: plan.UsageLogging{Enabled: &off, RetentionDays: 14}})

	updated, err := u.UpdateComponent(context.Background(), &srv, &ServiceEditOptions{
		BaseEditOptions: command.BaseEditOptions{Name: strPtr("renamed")},
		ScalingOptions:  command.ScalingOptions{MaxInstances: intPtr(5)},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := updated.Plan.Logging.Usage
	if got.Enabled == nil || *got.Enabled || got.RetentionDays != 14 {
		t.Fatalf("logging not preserved: %+v", got)
	}
}
