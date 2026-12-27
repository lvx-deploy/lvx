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

// Package purge provides explicit AWS project cleanup commands.
package purge

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/pullthrough"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/runtimecache"

	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/wafv2"
	"github.com/spf13/cobra"
)

type options struct{ projectID, region, accountID, profile string }

var projectIDPattern = regexp.MustCompile(`^prj-[a-z0-9]{8}$`)
var accountIDPattern = regexp.MustCompile(`^[0-9]{12}$`)

func (o options) validate() error {
	if !projectIDPattern.MatchString(o.projectID) {
		return fmt.Errorf("invalid project ID %q", o.projectID)
	}
	if !accountIDPattern.MatchString(o.accountID) {
		return fmt.Errorf("--account-id must be a 12-digit AWS account ID")
	}
	if strings.TrimSpace(o.region) == "" {
		return fmt.Errorf("--region is required")
	}
	return nil
}

// NewCommand creates the AWS project purge command.
func NewCommand() *cobra.Command {
	return newCommand(auditProject, runPurge)
}

func newCommand(preview func(context.Context, io.Writer, options) error, execute func(context.Context, io.Reader, io.Writer, purgeOptions) error) *cobra.Command {
	o := &purgeOptions{}
	var dryRun bool
	cmd := &cobra.Command{Use: "purge", Short: "Permanently delete discoverable AWS resources belonging to a project", Args: cobra.NoArgs, SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if dryRun && o.yes {
				return fmt.Errorf("--dry-run cannot be combined with --yes")
			}
			if err := o.options.validate(); err != nil {
				return err
			}
			if dryRun {
				return preview(cmd.Context(), cmd.OutOrStdout(), o.options)
			}
			return execute(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), *o)
		},
	}
	cmd.Flags().StringVar(&o.projectID, "project-id", "", "Project ID to purge")
	cmd.Flags().StringVar(&o.accountID, "account-id", "", "Expected 12-digit AWS account ID")
	cmd.Flags().StringVar(&o.region, "region", "", "AWS region to inspect")
	cmd.Flags().StringVar(&o.profile, "aws-profile", "", "AWS operator profile (optional)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Inspect resources without deleting them")
	cmd.Flags().BoolVarP(&o.yes, flags.Yes, flags.YesShort, false, flags.YesDesc)
	return cmd
}

func auditProject(ctx context.Context, out io.Writer, o options) error {
	if err := o.validate(); err != nil {
		return err
	}
	sty := clioutput.ConsoleFromContext(ctx).Styles()
	if err := writePurgeHeader(out, sty, "AWS Purge Preview", o); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out, clioutput.ActivityLine(sty, clioutput.ScanningManagedResourcesLine(o.region))); err != nil {
		return err
	}
	found, err := collectProject(ctx, o)
	if err != nil {
		return err
	}
	return writeCandidatePlan(out, sty, o, found)
}

// collectProject returns only after all configured discovery checks succeed.
// It can be called again to compare a reviewed plan with current AWS state.
func collectProject(ctx context.Context, o options) (map[string]struct{}, error) {
	if err := o.validate(); err != nil {
		return nil, err
	}
	cfg, err := cloudbootstrap.LoadOperatorAWSConfig(ctx, o.profile, o.region)
	if err != nil {
		return nil, err
	}
	identity, err := cloudbootstrap.ResolveAWSIdentityFromConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if identity.AccountID != o.accountID {
		return nil, fmt.Errorf("AWS account mismatch: expected %s, credentials resolve to %s", o.accountID, identity.AccountID)
	}
	ecrClient := ecr.NewFromConfig(cfg)
	// Purge includes every project runtime cache, regardless of age.
	repos, err := runtimecache.ListRepositories(ctx, ecrClient, o.projectID)
	if err != nil {
		return nil, fmt.Errorf("purge scan incomplete: %w", err)
	}
	found := make(map[string]struct{})
	template, err := pullthrough.FindOwnedTemplate(ctx, ecrClient, o.accountID, o.projectID)
	if err != nil {
		return nil, fmt.Errorf("purge scan incomplete: %w", err)
	}
	if template != nil {
		found["ecr_repository_creation_template\t"+defaults.RuntimePullThroughCacheRulePrefix(o.projectID)] = struct{}{}
	}
	for _, name := range repos {
		found["ecr_repository\t"+name] = struct{}{}
	}
	additional, err := additionalCandidates(ctx, o.projectID, ec2.NewFromConfig(cfg), cloudwatchlogs.NewFromConfig(cfg), ecrClient)
	if err != nil {
		return nil, fmt.Errorf("purge scan incomplete: %w", err)
	}
	for candidate := range additional {
		found[candidate] = struct{}{}
	}
	stacks, err := bootstrapCandidate(ctx, o, cloudformation.NewFromConfig(cfg))
	if err != nil {
		return nil, fmt.Errorf("purge scan incomplete: %w", err)
	}
	bootstrapPresent := false
	for candidate := range stacks {
		found[candidate] = struct{}{}
		if strings.HasPrefix(candidate, "bootstrap_stack\t") {
			bootstrapPresent = true
		}
	}
	identities, err := identityCandidates(ctx, o.projectID, iam.NewFromConfig(cfg), secretsmanager.NewFromConfig(cfg), ec2.NewFromConfig(cfg), bootstrapPresent)
	if err != nil {
		return nil, fmt.Errorf("purge scan incomplete: %w", err)
	}
	for candidate := range identities {
		found[candidate] = struct{}{}
	}
	profiles, err := profileCandidates(ctx, o.projectID, iam.NewFromConfig(cfg), identities, bootstrapPresent)
	if err != nil {
		return nil, fmt.Errorf("purge scan incomplete: %w", err)
	}
	for candidate := range profiles {
		found[candidate] = struct{}{}
	}
	policies, err := policyCandidates(ctx, o.projectID, iam.NewFromConfig(cfg), bootstrapPresent)
	if err != nil {
		return nil, fmt.Errorf("purge scan incomplete: %w", err)
	}
	for candidate := range policies {
		found[candidate] = struct{}{}
	}
	wafs, err := wafCandidates(ctx, o.projectID, wafv2.NewFromConfig(cfg))
	if err != nil {
		return nil, fmt.Errorf("purge scan incomplete: %w", err)
	}
	for candidate := range wafs {
		found[candidate] = struct{}{}
	}
	ec2Resources, err := ec2TagCandidates(ctx, o.projectID, ec2.NewFromConfig(cfg))
	if err != nil {
		return nil, fmt.Errorf("purge scan incomplete: %w", err)
	}
	for candidate := range ec2Resources {
		found[candidate] = struct{}{}
	}
	edgeResources, err := edgeCandidates(ctx, o.projectID, elasticloadbalancingv2.NewFromConfig(cfg), wafv2.NewFromConfig(cfg), wafs)
	if err != nil {
		return nil, fmt.Errorf("purge scan incomplete: %w", err)
	}
	for candidate := range edgeResources {
		found[candidate] = struct{}{}
	}
	groups, err := asgCandidates(ctx, o.projectID, autoscaling.NewFromConfig(cfg), ec2Resources)
	if err != nil {
		return nil, fmt.Errorf("purge scan incomplete: %w", err)
	}
	for candidate := range groups {
		found[candidate] = struct{}{}
	}
	certificates, err := certificateCandidates(ctx, o.projectID, acm.NewFromConfig(cfg))
	if err != nil {
		return nil, fmt.Errorf("purge scan incomplete: %w", err)
	}
	for candidate := range certificates {
		found[candidate] = struct{}{}
	}
	storage, err := storageCandidates(ctx, o, s3.NewFromConfig(cfg))
	if err != nil {
		return nil, fmt.Errorf("purge scan incomplete: %w", err)
	}
	for candidate := range storage {
		found[candidate] = struct{}{}
	}
	return found, nil
}
