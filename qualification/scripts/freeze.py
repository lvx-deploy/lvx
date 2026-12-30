"""Create and verify immutable inputs in a private qualification workspace."""

import hashlib
import json
import os
from pathlib import Path
import subprocess

from .qualification_workspace import frozen_manifest, git
from .qualification_queue import read_private

BINARIES = ("lvx", "lvx-auth-linux-amd64", "workload.test")


def sha(path):
    if not path.is_file() or path.is_symlink():
        raise ValueError("Missing or unsafe frozen input")
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for data in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(data)
    return digest.hexdigest()


def compile_tools(run):
    env = {k: v for k, v in os.environ.items() if not k.startswith(("LVX_", "AWS_", "DOCKER_HUB_",
           "HUGGING_FACE_", "GOFLAGS", "GOOS", "GOARCH", "CGO_ENABLED"))}
    env.update(GOWORK="off", GOPROXY="off", GOTOOLCHAIN="local")
    for name, tree, args in (
        ("lvx", "candidate", ["build", "-trimpath", "-o", run / "lvx", "."]),
        ("lvx-auth-linux-amd64", "candidate", ["build", "-trimpath", "-ldflags=-s -w",
                                               "-o", run / "lvx-auth-linux-amd64", "./cmd/lvx-auth"]),
        ("workload.test", "runner", ["test", "-c", "-o", run / "workload.test", "./test/e2e"]),
    ):
        build_env = env.copy()
        if name == "lvx-auth-linux-amd64":
            build_env.update(GOOS="linux", GOARCH="amd64", CGO_ENABLED="0")
        subprocess.run(["go", *args], cwd=run / tree, env=build_env, check=True, timeout=600)


def freeze(run, source, build=compile_tools):
    record = read_private(run / "workspace.json")
    revision = git(source, "rev-parse", "HEAD")
    tree = run / "runner"
    git(source, "clone", "--local", "--no-hardlinks", "--no-checkout", "--quiet", str(source), str(tree))
    git(tree, "checkout", "--quiet", "--detach", revision)
    manifest = run / "manifest.json"
    data = json.loads(manifest.read_bytes())
    pins = {r["id"]: [r["model"], r["revision"]] for r in data["rows"] if r["id"] in record["rows"]}
    if sha(tree / "qualification/campaigns" / record["manifest"]) != record["manifest_sha256"]:
        raise ValueError("Runner and candidate campaigns differ")
    build(run)
    identity = dict(schema=1, runner=revision, candidate=record["commit"], workspace=sha(run / "workspace.json"),
                    digest=data["runtime_digest"], pins=pins, manifest=sha(manifest),
                    binaries={name: sha(run / name) for name in BINARIES})
    with (run / "identity.json").open("x") as f:
        os.fchmod(f.fileno(), 0o600)
        json.dump(identity, f, sort_keys=True)
    return verify(run)


def verify(run):
    identity = read_private(run / "identity.json")
    record = read_private(run / "workspace.json")
    project = "candidate/.lvx-deploy/live/qualification"
    if (identity["schema"] != 1 or identity["workspace"] != sha(run / "workspace.json")
            or identity["candidate"] != record["commit"] or record["project"] != project
            or os.readlink(run / "project") != project or (run / "project").resolve() != run / project
            or identity["manifest"] != sha(run / "manifest.json") or identity["manifest"] != record["manifest_sha256"]
            or identity["binaries"] != {name: sha(run / name) for name in BINARIES}):
        raise ValueError("Frozen workspace or binary changed")
    for name in ("runner", "candidate"):
        tree = run / name
        if (tree.is_symlink() or git(tree, "rev-parse", "HEAD") != identity[name]
                or git(tree, "status", "--porcelain")):
            raise ValueError("Frozen source changed")
        path, data = frozen_manifest(tree, identity[name], Path(record["manifest"]).stem)
        if data != (run / "manifest.json").read_bytes() or sha(tree / path) != identity["manifest"]:
            raise ValueError("Frozen manifest changed")
    return identity
