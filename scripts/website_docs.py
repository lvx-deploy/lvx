"""Propose the latest public CLI guides as a single website pin change."""

import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

CLI = "https://github.com/lvx-deploy/lvx"
SITE = "lvx-deploy/lvxdeploy.com"
BRANCH = "automation/cli-docs"
PIN = "docs-source.json"
SUBJECT = "Update website guides to LVX Deploy "
GUIDES = ("docs/index.md", "docs/README.md", ":(glob)docs/[0-9]*-*/**")


def git(root, *args):
    return subprocess.check_output(["git", "-C", root, *args], text=True).strip()


def propose(old, target):
    """Use the same PR even if an earlier run stopped immediately after pushing."""
    endpoint = f"repos/{SITE}/pulls"
    opened = subprocess.check_output([
        "gh", "api", f"{endpoint}?state=open&base=main&head=lvx-deploy:{BRANCH}",
        "--jq", ".[].number",
    ], text=True).strip()
    body = (
        f"Update the [CLI guides]({CLI}/tree/{target}/docs) in `docs-source.json`.\n\n"
        f"[Compare the CLI revisions]({CLI}/compare/{old}...{target}). "
        "Review the guide changes and the website build before merging."
    )
    if opened:
        endpoint += f"/{int(opened)}"
        fields = ["--method", "PATCH"]
    else:
        fields = ["--method", "POST", "-f", f"head={BRANCH}", "-f", "base=main"]
    subprocess.run(["gh", "api", endpoint, *fields, "-f", f"title={SUBJECT}{target[:7]}",
                    "-f", f"body={body}", "--jq", ".html_url"], check=True)


def check_branch(cli, site, prior, target):
    """Only replace our own pin commit on top of a previous website main."""
    parents = git(site, "log", "-1", "--format=%P", prior).split()
    if len(parents) != 1:
        raise ValueError(f"Unexpected history on {BRANCH}")
    base = parents[0]
    original = json.loads(git(site, "show", f"{base}:{PIN}"))
    proposed = json.loads(git(site, "show", f"{prior}:{PIN}"))
    pending = proposed["ref"]
    if (not re.fullmatch("[0-9a-f]{40}", pending)
            or proposed != dict(original, ref=pending)
            or git(site, "log", "-1", "--format=%s", prior) != SUBJECT + pending[:7]
            or git(site, "diff", "--name-only", base, prior) != PIN):
        raise ValueError(f"Unexpected changes on {BRANCH}. Review the branch manually.")
    git(site, "merge-base", "--is-ancestor", base, "HEAD")
    git(cli, "merge-base", "--is-ancestor", pending, target)
    return pending == target and base == git(site, "rev-parse", "HEAD")


def sync(cli, site, publish):
    """The website checkout is disposable. Never run its scripts with the write token."""
    path = site / PIN
    if path.is_symlink():
        raise ValueError(f"Unexpected symlink for {PIN}")
    source = json.loads(path.read_text())
    old = source["ref"]
    if source["repository"] != CLI + ".git" or not re.fullmatch("[0-9a-f]{40}", old):
        raise ValueError(f"Unexpected CLI repository or revision in {PIN}")
    git(cli, "merge-base", "--is-ancestor", old, "HEAD")
    target = git(cli, "log", "--first-parent", "-1", "--format=%H", f"{old}..HEAD", "--", *GUIDES)
    if not target:
        print("The website already includes the latest guide changes.")
        return

    remote = f"refs/remotes/origin/{BRANCH}"
    prior = git(site, "for-each-ref", "--format=%(objectname)", remote)
    current = prior and check_branch(cli, site, prior, target)
    print(f"{SITE} {PIN} {old} -> {target}", flush=True)
    if not publish:
        return
    if not current:
        source["ref"] = target
        path.write_text(json.dumps(source, indent=2) + "\n")
        git(site, "-c", "user.name=github-actions[bot]",
            "-c", "user.email=41898282+github-actions[bot]@users.noreply.github.com",
            "commit", "-m", SUBJECT + target[:7], "--", PIN)
        ref = f"refs/heads/{BRANCH}"
        git(site, "-c", "credential.helper=", "-c", "credential.helper=!gh auth git-credential",
            "push", f"--force-with-lease={ref}:{prior}", "origin", f"HEAD:{ref}")
    propose(old, target)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--publish", action="store_true", help="Push the website branch and open or update its PR")
    args = parser.parse_args()
    if args.publish and not os.environ.get("GH_TOKEN"):
        parser.error("Configure the WEBSITE_DOCS_TOKEN Actions secret before publishing.")
    with tempfile.TemporaryDirectory() as folder:
        checkout = Path(folder) / "website"
        git(folder, "clone", "--no-tags", "--branch", "main", f"https://github.com/{SITE}.git", str(checkout))
        sync(Path.cwd(), checkout, args.publish)
