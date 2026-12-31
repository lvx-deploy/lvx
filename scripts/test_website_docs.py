"""Exercise the website sync using local Git repositories and a fake PR API."""

import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import website_docs as docs
from website_docs import git


def commit(root, name, text):
    path = root / name
    path.parent.mkdir(exist_ok=True, parents=True)
    path.write_text(text)
    git(root, "add", name)
    git(root, "commit", "-qm", "Test change")
    return git(root, "rev-parse", "HEAD")


class WebsiteDocsTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.cli, self.site = self.root / "cli", self.root / "site"
        for repo in (self.cli, self.site):
            git(self.root, "init", "-q", "-b", "main", str(repo))
            git(repo, "config", "user.name", "Test")
            git(repo, "config", "user.email", "test@example.org")
        self.old = commit(self.cli, "docs/index.md", "First version")
        self.source = {"repository": docs.CLI + ".git", "ref": self.old, "homePage": "index.md"}
        commit(self.site, docs.PIN, json.dumps(self.source))

    def sync(self, publish=True):
        with tempfile.TemporaryDirectory() as tmp:
            git(self.root, "clone", "-q", str(self.site), tmp)
            docs.sync(self.cli, Path(tmp), publish)

    @patch("website_docs.propose")
    def test_create_retry_and_update_one_pin(self, propose):
        commit(self.cli, "docs/internal/plan.md", "Internal")
        self.sync()
        propose.assert_not_called()
        first = commit(self.cli, "docs/03-guides/start.md", "Guide")
        commit(self.cli, "MAINTAINING.md", "Unpublished")
        self.sync(publish=False)
        propose.assert_not_called()
        self.assertFalse(git(self.site, "branch", "--list", docs.BRANCH))
        propose.side_effect = RuntimeError("PR API unavailable")
        with self.assertRaises(RuntimeError):
            self.sync()
        pushed = git(self.site, "rev-parse", docs.BRANCH)
        propose.side_effect = None
        self.sync()
        propose.assert_called_with(self.old, first)
        self.assertEqual(git(self.site, "rev-parse", docs.BRANCH), pushed)

        commit(self.site, "README.md", "Website change")
        second = commit(self.cli, "docs/index.md", "Second version")
        self.sync()
        propose.assert_called_with(self.old, second)
        self.assertEqual(git(self.site, "diff", "--name-only", "main", docs.BRANCH), docs.PIN)
        self.assertEqual(git(self.site, "rev-parse", docs.BRANCH + "^"), git(self.site, "rev-parse", "main"))
        pin = json.loads(git(self.site, "show", f"{docs.BRANCH}:{docs.PIN}"))
        self.assertEqual(pin, dict(self.source, ref=second))
        git(self.site, "merge", "--ff-only", docs.BRANCH)
        propose.reset_mock()
        self.sync()
        propose.assert_not_called()

    @patch("website_docs.propose")
    def test_refuses_stale_candidate_and_unrelated_branch_edits(self, propose):
        first = commit(self.cli, "docs/index.md", "Update")
        commit(self.cli, "docs/README.md", "New guide")
        self.sync()
        git(self.cli, "switch", "--detach", first)
        with self.assertRaises(subprocess.CalledProcessError):
            self.sync()
        git(self.cli, "switch", "main")
        git(self.site, "switch", docs.BRANCH)
        manual = commit(self.site, "README.md", "Keep this")
        git(self.site, "switch", "main")
        with self.assertRaisesRegex(ValueError, "Unexpected changes"):
            self.sync()
        self.assertEqual(git(self.site, "rev-parse", docs.BRANCH), manual)
        propose.assert_called_once()

    @patch("website_docs.subprocess.run")
    @patch("website_docs.subprocess.check_output")
    def test_open_or_update_pr(self, lookup, request):
        lookup.side_effect = ["", "42\n"]
        docs.propose("a" * 40, "b" * 40)
        docs.propose("a" * 40, "c" * 40)
        create, update = [call.args[0] for call in request.call_args_list]
        self.assertIn("POST", create)
        self.assertIn("head=" + docs.BRANCH, create)
        self.assertIn("PATCH", update)
        self.assertIn(f"repos/{docs.SITE}/pulls/42", update)
