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

package purge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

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
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/cloudbootstrap"
	purgecore "lvx-deploy/internal/purge"
	purgeaws "lvx-deploy/internal/purge/aws"
)

type purgeOptions struct {
	options
	yes bool
}

type projectScanner struct {
	options options
	scope   purgecore.Scope
}

type reportingBackend struct {
	backend purgecore.Backend
	out     io.Writer
	report  *os.File
	encoder *json.Encoder
}

func (b reportingBackend) Waiting(resource purgecore.Resource) error {
	if err := b.encoder.Encode(map[string]any{"event": "waiting", "time": time.Now().UTC(), "resource": resource}); err != nil {
		return fmt.Errorf("write purge wait progress: %w", err)
	}
	if err := b.report.Sync(); err != nil {
		return fmt.Errorf("sync purge wait progress: %w", err)
	}
	_, err := fmt.Fprintf(b.out, "Waiting for AWS to finish deleting %s %s...\n", resource.Type, resource.ID)
	return err
}

func (b reportingBackend) Scan(ctx context.Context, scope purgecore.Scope) (purgecore.Inventory, error) {
	if _, err := fmt.Fprintln(b.out, "Rechecking project resources..."); err != nil {
		return purgecore.Inventory{}, err
	}
	return b.backend.Scan(ctx, scope)
}

func (b reportingBackend) Delete(ctx context.Context, scope purgecore.Scope, resource purgecore.Resource) (bool, error) {
	if err := b.encoder.Encode(map[string]any{"event": "starting", "time": time.Now().UTC(), "resource": resource}); err != nil {
		return false, fmt.Errorf("write purge progress: %w", err)
	}
	if err := b.report.Sync(); err != nil {
		return false, fmt.Errorf("sync purge progress: %w", err)
	}
	if _, err := fmt.Fprintf(b.out, "Deleting %s %s...\n", resource.Type, resource.ID); err != nil {
		return false, err
	}
	pending, err := b.backend.Delete(ctx, scope, resource)
	errText := ""
	if err != nil {
		errText = err.Error()
	}
	if reportErr := b.encoder.Encode(map[string]any{"event": "action_result", "time": time.Now().UTC(), "resource": resource, "pending": pending, "error": errText}); reportErr != nil {
		return false, fmt.Errorf("write purge progress after action; AWS may have changed, so rescan before retrying: %w", reportErr)
	}
	if reportErr := b.report.Sync(); reportErr != nil {
		return false, fmt.Errorf("sync purge progress after action; AWS may have changed, so rescan before retrying: %w", reportErr)
	}
	return pending, err
}

func (s projectScanner) Scan(ctx context.Context, scope purgecore.Scope) (purgecore.Inventory, error) {
	if scope != s.scope {
		return purgecore.Inventory{}, fmt.Errorf("purge scan scope changed")
	}
	found, err := collectProject(ctx, s.options)
	if err != nil {
		return purgecore.Inventory{}, err
	}
	candidates, err := orderedCandidates(found)
	if err != nil {
		return purgecore.Inventory{}, err
	}
	inventory := purgecore.Inventory{Scope: scope, Complete: true}
	for _, c := range candidates {
		verified := c.stage != 999
		if !verified {
			inventory.Complete = false
		}
		inventory.Resources = append(inventory.Resources, purgecore.Resource{Type: c.resourceType, ID: c.id, Stage: c.stage, Verified: verified})
	}
	return inventory, nil
}

func runPurge(ctx context.Context, in io.Reader, out io.Writer, o purgeOptions) error {
	if err := o.options.validate(); err != nil {
		return err
	}
	cfg, err := cloudbootstrap.LoadOperatorAWSConfig(ctx, o.profile, o.region)
	if err != nil {
		return err
	}
	identity, err := cloudbootstrap.ResolveAWSIdentityFromConfig(ctx, cfg)
	if err != nil {
		return err
	}
	if cloudbootstrap.IsRootCallerARN(identity.CallerARN) {
		return cloudbootstrap.ErrRootCredentials
	}
	if identity.AccountID != o.accountID {
		return fmt.Errorf("AWS account mismatch: expected %s, credentials resolve to %s", o.accountID, identity.AccountID)
	}
	scope := purgecore.Scope{AccountID: o.accountID, Region: o.region, ProjectID: o.projectID}
	ec2Client := ec2.NewFromConfig(cfg)
	iamClient := iam.NewFromConfig(cfg)
	backend, err := purgeaws.NewBackend(scope, ec2Client, s3.NewFromConfig(cfg), projectScanner{options: o.options, scope: scope})
	if err != nil {
		return err
	}
	backend = backend.WithNetwork(ec2Client).WithIAM(iamClient).WithProfiles(iamClient).
		WithECR(ecr.NewFromConfig(cfg)).WithSecrets(secretsmanager.NewFromConfig(cfg)).WithLogs(cloudwatchlogs.NewFromConfig(cfg)).
		WithWAF(wafv2.NewFromConfig(cfg)).WithEdge(elasticloadbalancingv2.NewFromConfig(cfg)).
		WithAutoScaling(autoscaling.NewFromConfig(cfg)).WithCertificate(acm.NewFromConfig(cfg)).WithStack(cloudformation.NewFromConfig(cfg))
	return executePurge(ctx, in, out, o, scope, backend)
}

func executePurge(ctx context.Context, in io.Reader, out io.Writer, o purgeOptions, scope purgecore.Scope, backend purgecore.Backend) error {
	return executePurgeWithReport(ctx, in, out, o, scope, backend, createPurgeReport)
}

func executePurgeWithReport(ctx context.Context, in io.Reader, out io.Writer, o purgeOptions, scope purgecore.Scope, backend purgecore.Backend, createReport func(string) (*os.File, string, error)) error {
	sty := clioutput.ConsoleFromContext(ctx).Styles()
	if err := writePurgeHeader(out, sty, "AWS Purge", o.options); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out, clioutput.ActivityLine(sty, clioutput.ScanningManagedResourcesLine(o.region))); err != nil {
		return err
	}
	reviewed, err := backend.Scan(ctx, scope)
	if err != nil {
		return err
	}
	if err := writePurgeReview(out, sty, reviewed); err != nil {
		return err
	}
	if !reviewed.Complete {
		return fmt.Errorf("purge inventory contains unclassified or unsupported resources; no deletion was attempted")
	}
	if len(reviewed.Resources) == 0 {
		return nil
	}
	confirmation := o.projectID
	if !o.yes {
		question := fmt.Sprintf("Type %s to permanently retire this project", o.projectID)
		if _, err = fmt.Fprintf(out, "\n%s: ", sty.Warning(question)); err != nil {
			return err
		}
		line, readErr := bufio.NewReader(in).ReadString('\n')
		if readErr != nil && readErr != io.EOF {
			return readErr
		}
		confirmation = strings.TrimSpace(line)
	}
	if confirmation != o.projectID {
		return fmt.Errorf("project ID confirmation did not match; no deletion was attempted")
	}
	if binder, ok := backend.(interface {
		SetApprovedInventory(purgecore.Inventory) error
	}); ok {
		if err := binder.SetApprovedInventory(reviewed); err != nil {
			return err
		}
	}
	report, path, err := createReport(o.projectID)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(report)
	if err = enc.Encode(map[string]any{"event": "reviewed", "time": time.Now().UTC(), "inventory": reviewed}); err != nil {
		_ = report.Close()
		return fmt.Errorf("write purge report %s: %w", path, err)
	}
	if err = report.Sync(); err != nil {
		_ = report.Close()
		return fmt.Errorf("sync purge report %s: %w", path, err)
	}
	if _, err := fmt.Fprintln(out, sty.Muted("Purge report: "+path)); err != nil {
		_ = report.Close()
		return fmt.Errorf("display purge report %s: %w", path, err)
	}
	result, runErr := purgecore.Execute(ctx, reportingBackend{backend: backend, out: out, report: report, encoder: enc}, reviewed, confirmation)
	errText := ""
	if runErr != nil {
		errText = runErr.Error()
	}
	reportErr := enc.Encode(map[string]any{"event": "result", "time": time.Now().UTC(), "result": result, "error": errText})
	if reportErr == nil {
		reportErr = report.Sync()
	}
	if closeErr := report.Close(); reportErr == nil {
		reportErr = closeErr
	}
	for _, r := range result.Deleted {
		_, _ = fmt.Fprintf(out, "Deleted %s %s\n", r.Type, r.ID)
	}
	if result.Pending != nil {
		_, _ = fmt.Fprintf(out, "Deletion pending for %s %s; rerun purge after AWS finishes.\n", result.Pending.Type, result.Pending.ID)
	}
	if reportErr != nil {
		return fmt.Errorf("write purge result report %s; AWS may have changed, so rescan before retrying: %w", path, errors.Join(runErr, reportErr))
	}
	if runErr != nil {
		return fmt.Errorf("purge report %s: %w", path, runErr)
	}
	if result.Pending == nil {
		_, _ = fmt.Fprintln(out, "No supported project resources remain in the final scan. Check AWS for resources that lack project ownership evidence.")
	}
	return nil
}

func writePurgeReview(out io.Writer, sty *styles.Styles, i purgecore.Inventory) error {
	if _, err := fmt.Fprintf(out, "\n%s\n\n", clioutput.BoldHeading(sty, "Resources proposed for deletion")); err != nil {
		return err
	}
	rows := make([][]string, 0, len(i.Resources))
	for _, r := range i.Resources {
		rows = append(rows, []string{purgeStageLabel(r.Stage), r.Type, r.ID})
	}
	if len(rows) != 0 {
		if _, err := fmt.Fprintln(out, clioutput.FormatTable(sty, []string{"ORDER", "RESOURCE TYPE", "RESOURCE ID"}, rows)); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintln(out, "No resources found by the checks performed."); err != nil {
			return err
		}
	}
	details := []string{
		"Deleting the project permanently removes its model data (including S3 object versions), secrets, logs, images, snapshots, and volumes.",
		"Auto Scaling groups and service instances are terminated.",
		"Load balancer deletion removes associated default listeners.",
		"IAM role deletion detaches policies and deletes its project-owned instance profile and inline policies.",
		"Project security group references may be revoked.",
		"Bootstrap stack deletion removes its IAM roles, profile, and policies.",
		"Review ownership and dependencies; missing local state does not establish that the project is retired.",
		"Resources without project ownership evidence may not be discovered.",
	}
	_, err := fmt.Fprintln(out, "\n"+strings.Join(details, "\n"))
	return err
}
