#!/usr/bin/env python3
"""Prepare a private, local vLLM qualification workspace without contacting AWS."""

import argparse
import hashlib
import json
import os
import re
import stat
import subprocess
import sys
import tempfile
from datetime import datetime, timezone
from pathlib import Path


def git(source, *args):
    return subprocess.run(["git", "-C", str(source), *args], check=True,
                          stdout=subprocess.PIPE, text=True).stdout.strip()


def private_directory(path):
    path.mkdir(mode=0o700, exist_ok=True)
    info = path.lstat()
    if not stat.S_ISDIR(info.st_mode) or info.st_mode & 0o077 or info.st_uid != os.getuid():
        raise ValueError(f"Expected a private directory owned by the current user at {path}")


def frozen_manifest(source, commit, runtime):
    paths = [Path(root) / (runtime + ".json") for root in
             ("qualification/campaigns", "test/e2e/testdata/qualification/campaigns")]
    tracked = git(source, "ls-tree", "-r", "--name-only", commit, "--", *map(str, paths)).splitlines()
    copies = [(path, subprocess.check_output(["git", "-C", source, "show", f"{commit}:{path}"]))
              for path in paths if str(path) in tracked]
    if not copies or len({data for _, data in copies}) != 1:
        raise ValueError("Missing or conflicting frozen campaign manifests")
    return copies[0]


def prepare(source, mode, version, rows, revision="HEAD", allocated=None):
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
        raise ValueError("Use a numeric vLLM version such as 0.36.0")
    if not rows or len(set(rows)) != len(rows) or any(
            not re.fullmatch("[a-z0-9]+(?:-[a-z0-9]+)*", row) for row in rows):
        raise ValueError("Use distinct, comma-separated row IDs")
    if mode == "isolated" and len(rows) != 1:
        raise ValueError("Select exactly one isolated row")
    if git(source, "status", "--porcelain"):
        raise ValueError("Freeze a clean checkout before preparing a workspace")
    commit = git(source, "rev-parse", "--verify", "--end-of-options", revision + "^{commit}")
    runtime = f"vllm-{version}"
    manifest, data = frozen_manifest(source, commit, runtime)
    campaign = json.loads(data)
    if campaign["runtime_type"] != "vllm" or campaign["runtime_version"] != "v" + version:
        raise ValueError("Manifest does not match the requested runtime")
    purposes = {row["id"]: row["purpose"] for row in campaign["rows"]}
    for row in rows:
        if row not in purposes or (mode == "campaign" and purposes[row] != "representative-workload"):
            raise ValueError(f"Invalid {mode} row {row}")

    parent = source.parent
    for component in ("qualification-evidence", runtime, "-".join(rows)):
        parent /= component
        private_directory(parent)
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    run = Path(tempfile.mkdtemp(prefix=f"{stamp}-{commit[:8]}-", dir=parent))
    if allocated:
        allocated(run)
    candidate = run / "candidate"
    git(source, "clone", "--local", "--no-hardlinks", "--no-checkout", "--quiet",
        str(source), str(candidate))
    git(candidate, "checkout", "--quiet", "--detach", commit)
    if (candidate / manifest).read_bytes() != data or git(candidate, "status", "--porcelain"):
        raise ValueError(f"Candidate checkout differs from the frozen source in {run}")

    project = Path("candidate/.lvx-deploy/live/qualification")
    (run / project).mkdir(mode=0o700, parents=True)
    (run / "project").symlink_to(project, target_is_directory=True)
    for name in ("logs", "evidence"):
        (run / name).mkdir(mode=0o700)
    result = "campaign.json" if mode == "campaign" else "results.json"
    (run / result).symlink_to(Path("evidence") / result)
    (run / "manifest.json").write_bytes(data)
    record = dict(mode=mode, rows=rows, commit=commit, manifest=manifest.name,
                  manifest_sha256=hashlib.sha256(data).hexdigest(), project=str(project))
    (run / "workspace.json").write_text(json.dumps(record, indent=2) + "\n", encoding="utf-8")
    (run / "workspace.json").chmod(0o600)
    return run


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("campaign", "isolated"))
    parser.add_argument("version", help="Numeric version, for example 0.36.0")
    parser.add_argument("rows", help="Ordered row IDs separated by commas")
    args = parser.parse_args()
    try:
        run = prepare(Path(__file__).resolve().parents[2], args.mode, args.version, args.rows.split(","))
    except (OSError, ValueError, KeyError, subprocess.CalledProcessError) as exc:
        parser.error(str(exc))
    print(f"Prepared {run}\nProject directory {run / 'project'}\nEvidence {run / 'evidence'}",
          file=sys.stderr)
    print(run)


if __name__ == "__main__":
    main()
