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
	"fmt"
	"io"
	"sort"
	"strings"

	"lvx-deploy/internal/cli"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

// Stages are a proposed dependency order, not a statement that a resource is
// safe to delete. Unknown types remain visible but are never ordered for deletion.
var purgeStages = map[string]int{
	"listener_rule": 1, "listener": 2,
	"auto_scaling_group": 2, "ephemeral_instance": 2, "service_instance": 2,
	"load_balancer": 3, "target_group": 4, "waf_web_acl": 4,
	"nat_gateway": 5, "nat_eip": 6,
	"launch_template": 7, "volume": 7, "network_interface": 7, "security_group": 8,
	"route_table": 9, "subnet": 10, "internet_gateway": 11, "vpc": 12,
	"iam_role": 13, "instance_profile": 13, "ami": 14, "snapshot": 15,
	"ecr_repository": 16, "ecr_pull_through_rule": 17, "ecr_repository_creation_template": 18,
	"certificate": 18, "secret": 19, "key_secret": 19, "docker_hub_secret": 19, "hugging_face_secret": 19,
	"project_storage_bucket": 20, "log_group": 21, "bootstrap_stack": 22,
}

type candidate struct {
	resourceType, id string
	stage            int
}

func orderedCandidates(found map[string]struct{}) ([]candidate, error) {
	candidates := make([]candidate, 0, len(found))
	for line := range found {
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return nil, fmt.Errorf("invalid candidate record")
		}
		stage := purgeStages[parts[0]]
		if stage == 0 {
			stage = 999
		}
		candidates = append(candidates, candidate{resourceType: parts[0], id: parts[1], stage: stage})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].stage != candidates[j].stage {
			return candidates[i].stage < candidates[j].stage
		}
		if candidates[i].resourceType != candidates[j].resourceType {
			return candidates[i].resourceType < candidates[j].resourceType
		}
		return candidates[i].id < candidates[j].id
	})
	return candidates, nil
}

func writePurgeHeader(out io.Writer, sty *styles.Styles, title string, o options) error {
	header := clioutput.RenderCommandHeaderCompact(sty, title, "", o.projectID, []clioutput.HeaderEntry{
		{Key: "Provider", Value: "AWS"}, {Key: "Region", Value: o.region}, {Key: "Account", Value: o.accountID},
	})
	_, err := fmt.Fprintln(out, header)
	return err
}

func writeCandidatePlan(out io.Writer, sty *styles.Styles, o options, found map[string]struct{}) error {
	candidates, err := orderedCandidates(found)
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(out, "\n%s\n\n", clioutput.BoldHeading(sty, "Purge inventory (read-only)")); err != nil {
		return err
	}
	rows := make([][]string, 0, len(candidates))
	for _, c := range candidates {
		rows = append(rows, []string{purgeStageLabel(c.stage), c.resourceType, c.id})
	}
	if len(rows) != 0 {
		if _, err = fmt.Fprintln(out, clioutput.FormatTable(sty, []string{"ORDER", "RESOURCE TYPE", "RESOURCE ID"}, rows)); err != nil {
			return err
		}
	} else {
		if _, err = fmt.Fprintln(out, "No candidates found by the checks performed."); err != nil {
			return err
		}
	}
	if _, err = fmt.Fprintln(out, "\nThis scan cannot find every resource without recognizable project tags or names. Unclassified resources block cleanup. Verify ownership and dependencies in AWS; missing local state does not mean the project is abandoned. Deleting an Auto Scaling group terminates its instances. Deletion can permanently remove model data, secrets, images, snapshots, volumes, and logs. No resources were deleted."); err != nil {
		return err
	}
	command := fmt.Sprintf("%s aws purge --project-id %s --account-id %s --region %s", cli.GetInvocation(), shellArgument(o.projectID), shellArgument(o.accountID), shellArgument(o.region))
	if o.profile != "" {
		command += " --aws-profile " + shellArgument(o.profile)
	}
	_, err = fmt.Fprintln(out, "\n"+clioutput.InfoLine(sty, "Run `"+command+"` to review and confirm deletion."))
	return err
}

func purgeStageLabel(stage int) string {
	if stage == 999 {
		return "unclassified"
	}
	return fmt.Sprintf("%02d", stage)
}

func shellArgument(value string) string {
	if value != "" && strings.IndexFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_./:@%+=,-", r))
	}) == -1 {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}
