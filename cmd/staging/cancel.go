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
	"context"
	"errors"
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/inferencefix"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"

	"github.com/spf13/cobra"
)

type cancelOptions struct {
	models []string
	images []string
	all    bool
	yes    bool
}

var cancelOpts = &cancelOptions{}

var cancelCmd = &cobra.Command{
	Use:   "cancel",
	Short: "Cancel in-progress model staging or image build jobs",
	Long: `Stop active staging or image build work immediately.

Marks matching tasks CANCELLED in cloud storage and terminates ephemeral EC2
workers when needed. Saves reconciled state and clears satisfied staging/build
intent in lvx-plan.yaml. Cancelled work keeps its intent; run lvx deploy to retry.

Examples:
   lvx staging cancel --model mdl-abc123
   lvx staging cancel --model tiny-llm --image bundle-a
   lvx staging cancel --all --yes`,
	PreRunE: func(cmd *cobra.Command, _ []string) error {
		var errs []string
		if err := validateCancelOptions(cancelOpts); err != nil {
			errs = append(errs, err.Error())
		}
		if len(errs) > 0 {
			return clioutput.DisplayValidationErrors(cmd.Context(), errs)
		}
		return nil
	},
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runStagingCancel(cmd.Context(), cancelOpts)
	},
	SilenceUsage: true,
}

func init() {
	cancelCmd.Flags().StringArrayVar(&cancelOpts.models, "model", nil, "Cancel staging for a model (ID, name, or unique prefix; repeatable)")
	cancelCmd.Flags().StringArrayVar(&cancelOpts.images, "image", nil, "Cancel an image build (ID, name, or unique prefix; repeatable)")
	cancelCmd.Flags().BoolVar(&cancelOpts.all, "all", false, "Cancel all in-progress staging and image build jobs")
	cancelCmd.Flags().BoolVarP(&cancelOpts.yes, flags.Yes, flags.YesShort, false, flags.YesDesc)
	Cmd.AddCommand(cancelCmd)
}

func validateCancelOptions(opts *cancelOptions) error {
	if opts == nil {
		return errors.New("cancel options are required")
	}
	specific := len(opts.models) + len(opts.images)
	if opts.all && specific > 0 {
		return errors.New("use --all or specific --model/--image flags, not both")
	}
	if !opts.all && specific == 0 {
		return errors.New("at least one of --model, --image, or --all is required")
	}
	return nil
}

func runStagingCancel(ctx context.Context, opts *cancelOptions) (err error) {
	ctx, release, err := repository.BeginMutation(ctx, repository.FromContext(ctx))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()

	session, err := newAWSStagingSession(ctx)
	if err != nil {
		presenter := clioutput.ConsoleFromContext(ctx)
		sty := presenter.Styles()
		failCtx := cloudbootstrap.SessionFailureContextFromRepo(repository.FromContext(ctx), "Staging")
		if cloudbootstrap.WriteSessionFailure(presenter, sty, failCtx, err) {
			return clioutput.Displayed(err)
		}
		return err
	}

	presenter := clioutput.ConsoleFromContext(ctx)
	sty := presenter.Styles()

	if opts.all {
		if !opts.yes {
			prompt := "Cancel all in-progress staging and image build jobs?"
			if !presenter.Confirm(prompt) {
				_ = clioutput.PresentOperationCancelled(presenter)
				return nil
			}
		}
	}

	selection, resolveErrs := buildCancelSelection(session.plan, opts)
	warnings := make([]string, 0, len(resolveErrs))
	for _, msg := range resolveErrs {
		warnings = append(warnings, clioutput.WarnLine(sty, msg))
	}
	_ = presenter.Block(strings.Join(warnings, "\n"))
	if !opts.all && len(selection.ModelIDs)+len(selection.ImageIDs) == 0 {
		if len(resolveErrs) > 0 {
			return clioutput.Displayed(errors.New("failed to resolve staging jobs to cancel"))
		}
		return clioutput.Displayed(errors.New("no staging jobs resolved to cancel"))
	}

	defer inferencefix.Observe(ctx, session.repo, session.state.Images, false)()
	result, err := session.provider.CancelStaging(ctx, &session.state, selection)
	if err != nil {
		return err
	}

	if err := session.reconcileAndSave(ctx); err != nil {
		return err
	}

	names := assetNameLookup(session.plan)
	_ = presenter.Block(FormatCancelResults(sty, result, names))

	if result.HasErrors() {
		return clioutput.Displayed(errors.New("one or more staging jobs failed to cancel"))
	}
	return nil
}

func buildCancelSelection(plan plantypes.Project, opts *cancelOptions) (deploy.StagingCancelSelection, []string) {
	if opts.all {
		return deploy.StagingCancelSelection{All: true}, nil
	}

	var errs []string
	selection := deploy.StagingCancelSelection{
		ModelIDs: resolveModelRefs(plan.Models, opts.models, &errs),
		ImageIDs: resolveImageRefs(plan.Images, opts.images, &errs),
	}
	return selection, errs
}

func resolveModelRefs(models []plantypes.Model, refs []string, errs *[]string) []string {
	return resolveComponentRefs(models, refs, common.ComponentKindModel, func(m plantypes.Model) string { return m.ID }, func(m plantypes.Model) string { return m.Name }, errs)
}

func resolveImageRefs(images []plantypes.Image, refs []string, errs *[]string) []string {
	return resolveComponentRefs(images, refs, common.ComponentKindImage, func(i plantypes.Image) string { return i.ID }, func(i plantypes.Image) string { return i.Name }, errs)
}

func resolveComponentRefs[T any](
	items []T,
	refs []string,
	kind common.ComponentKind,
	idFn func(T) string,
	nameFn func(T) string,
	errs *[]string,
) []string {
	seen := make(map[string]struct{}, len(refs))
	var ids []string
	for _, ref := range refs {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			continue
		}
		found, err := command.ResolveComponentRef(items, ref, idFn, nameFn, string(kind))
		if err != nil {
			*errs = append(*errs, err.Error())
			continue
		}
		if found == nil {
			*errs = append(*errs, fmt.Sprintf("%s with ID, name, or prefix %q not found", kind, ref))
			continue
		}
		id := idFn(*found)
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

type assetNames struct {
	models map[string]string
	images map[string]string
}

func assetNameLookup(plan plantypes.Project) assetNames {
	names := assetNames{
		models: make(map[string]string, len(plan.Models)),
		images: make(map[string]string, len(plan.Images)),
	}
	for _, m := range plan.Models {
		names.models[m.ID] = displayName(m.Name, m.ID)
	}
	for _, img := range plan.Images {
		names.images[img.ID] = displayName(img.Name, img.ID)
	}
	return names
}

func displayName(name, id string) string {
	if strings.TrimSpace(name) != "" {
		return name
	}
	return id
}
