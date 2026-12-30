"""Read-only project checks after the campaign's own cascade and inventory."""

import hashlib
import json
import os
import re
import zipfile

from .freeze import sha
from .lifecycle import atomic
from .qualification_queue import read_private, complete

# Service-specific list APIs supplement the resource tag index. Names only
# identify candidates for inspection. This module cannot delete resources.
NAMED = (
    ("autoscaling", "describe-auto-scaling-groups", "AutoScalingGroups", "AutoScalingGroupName"),
    ("elbv2", "describe-load-balancers", "LoadBalancers", "LoadBalancerName"),
    ("elbv2", "describe-target-groups", "TargetGroups", "TargetGroupName"),
    ("iam", "list-roles", "Roles", "RoleName"),
    ("iam", "list-instance-profiles", "InstanceProfiles", "InstanceProfileName"),
    ("iam", "list-policies", "Policies", "PolicyName"),
    ("s3api", "list-buckets", "Buckets", "Name"),
    ("logs", "describe-log-groups", "logGroups", "logGroupName"),
    ("secretsmanager", "list-secrets", "SecretList", "Name"),
    ("ecr", "describe-repositories", "repositories", "repositoryName"),
    ("ecr", "describe-pull-through-cache-rules", "pullThroughCacheRules", "ecrRepositoryPrefix"),
    ("ecr", "describe-repository-creation-templates", "repositoryCreationTemplates", "prefix"),
)

REGIONAL = {
    "instances": "Reservations[].Instances[?State.Name!='terminated'].InstanceId[]",
    "images": "Images[].ImageId", "snapshots": "Snapshots[].SnapshotId", "volumes": "Volumes[].VolumeId",
    "vpcs": "Vpcs[].VpcId", "subnets": "Subnets[].SubnetId", "route-tables": "RouteTables[].RouteTableId",
    "security-groups": "SecurityGroups[].GroupId", "internet-gateways": "InternetGateways[].InternetGatewayId",
    "network-interfaces": "NetworkInterfaces[].NetworkInterfaceId", "vpc-endpoints": "VpcEndpoints[].VpcEndpointId",
    "addresses": "Addresses[].AllocationId", "nat-gateways": "NatGateways[?State!='deleted'].NatGatewayId",
    "launch-templates": "LaunchTemplates[].LaunchTemplateId",
}


def inventory(aws, project, destination):
    if not re.fullmatch("prj-[a-zA-Z0-9]+", project):
        raise ValueError("Unsafe project scope")
    tag = "lvx-deploy:project_id,Values=" + project
    queries = {}
    for resource, query in REGIONAL.items():
        options = {"images": ["--owners", "self"], "snapshots": ["--owner-ids", "self"]}.get(resource, [])
        flag = "--filter" if resource == "nat-gateways" else "--filters"
        queries[resource] = ["ec2", "describe-" + resource, *options, flag, "Name=tag:" + tag, "--query", query]
    for service, action, field, key in NAMED:
        options = {"iam": ["--scope", "Local"] if action == "list-policies" else [],
                   "secretsmanager": ["--include-planned-deletion"]}.get(service, [])
        queries[action] = [service, action, *options, "--query", f"{field}[?contains({key}, '{project}')].{key}"]
    queries["stack"] = ["cloudformation", "list-stacks", "--query",
        f"StackSummaries[?StackStatus!='DELETE_COMPLETE' && StackName=='lvx-{project}-bootstrap'].StackStatus"]
    queries["tags"] = ["resourcegroupstaggingapi", "get-resources", "--tag-filters", "Key=" + tag,
                       "--query", "ResourceTagMappingList[].ResourceARN"]
    # Query exact observed IDs as well. A tag can disappear before a
    # worker or its disk is gone. Restrict values to EC2 ID syntax.
    patterns = {"instances": ("i", "instance-id"), "volumes": ("vol", "volume-id"),
                "images": ("ami", "image-id"), "snapshots": ("snap", "snapshot-id"),
                "vpcs": ("vpc", "vpc-id"), "nat-gateways": ("nat", "nat-gateway-id"),
                "addresses": ("eipalloc", "allocation-id")}
    snapshots = list((destination.parent / "evidence").rglob("lvx-state.yaml"))
    observed = set()
    for snapshot in snapshots:
        if snapshot.is_symlink() or not snapshot.is_file():
            raise ValueError("Unsafe state capture")
        observed.update(re.findall(r"\b(?:i|vol|ami|snap|vpc|nat|eipalloc)-[a-f0-9]{8,17}\b", snapshot.read_text()))
    for name, (prefix, field) in patterns.items():
        ids = sorted(item for item in observed if item.startswith(prefix + "-"))
        if ids:
            # Base AMIs can belong to a different owner. Retain the
            # caller-owned filter for AMIs and snapshots.
            query = list(queries[name])
            query[query.index("Name=tag:" + tag)] = "Name=" + field + ",Values=" + ",".join(ids)
            queries["observed-" + name] = query
    counts = {}
    for name, args in queries.items():
        try:
            found = aws(*args)
            counts[name] = len(found) if isinstance(found, list) else None
        except (OSError, ValueError, RuntimeError):
            counts[name] = None
    atomic(destination, counts)
    if any(value != 0 for value in counts.values()):
        raise ValueError("Inventory is nonempty or incomplete. Review private counts before further action")


def verify_results(run, identity, rows):
    root = run / "evidence"
    campaign = read_private(root / "campaign.json")
    manifest = read_private(run / "manifest.json")
    if (campaign["Commit"] != identity["candidate"] or campaign["RunnerCommit"] != identity["runner"]
            or campaign["RunnerHash"] != identity["binaries"]["workload.test"]
            or campaign["CLIHash"] != identity["binaries"]["lvx"]
            or campaign["SidecarHash"] != identity["binaries"]["lvx-auth-linux-amd64"]
            or [r["ID"] for r in campaign["Rows"]] != rows):
        raise ValueError("Result identity changed")
    for row in rows:
        spec = next(r for r in manifest["rows"] if r["id"] == row)
        paths = [d / row / "results.json" for d in (root, *root.glob("continuation-*"))]
        if not any(p.exists() and complete(read_private(p), spec, manifest, identity["manifest"], campaign)
                   for p in paths):
            raise ValueError("Missing mandatory workload checks")


def archive(run, invocation, secrets):
    # Archive evidence only. Exclude project YAML, binaries, credentials and
    # raw supervisor output. Never promote an archive to public documentation.
    path = run / ("evidence-" + invocation + ".zip")
    inputs = [run / name for name in ("identity.json", "workspace.json", "manifest.json")]
    inputs.extend(run.glob("inventory-*.json"))
    inputs.extend((run / "evidence").rglob("*"))
    checks = {}
    pattern = re.compile(rb"(?i)(?:bearer\s+\S{10}|(?:AKIA|ASIA)[A-Z0-9]{16}|hf_[\w-]{16}|"
                         rb"x-amz-signature=|dckr_pat_|\"(?:prompt|response_body|request_body|client_ip|"
                         rb"authorization|api_key|query_string|host_header)\"\s*:)")
    for item in inputs:
        if item.is_symlink() or not (item.is_file() or item.is_dir()):
            raise ValueError("Unsafe evidence entry")
        if item.is_dir():
            continue
        if item.stat().st_mode & 0o077 or item.stat().st_uid != os.getuid():
            raise ValueError("Nonprivate evidence")
        data = item.read_bytes()
        if pattern.search(data) or any(secret and secret.encode() in data for secret in secrets):
            raise ValueError("Private evidence requires a privacy review")
        checks[str(item.relative_to(run))] = hashlib.sha256(data).hexdigest()
    with zipfile.ZipFile(path, "x", zipfile.ZIP_DEFLATED) as bundle:
        for name in checks:
            bundle.write(run / name, name)
    with zipfile.ZipFile(path) as bundle:
        if {name: hashlib.sha256(bundle.read(name)).hexdigest() for name in bundle.namelist()} != checks:
            raise ValueError("Archive readback failed")
    atomic(path.with_suffix(".json"), dict(files=checks, sha256=sha(path)))
