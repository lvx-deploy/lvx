"""Regression checks for the documentation link gate."""

import importlib.util
from pathlib import Path
import tempfile
import unittest


spec = importlib.util.spec_from_file_location('check_doc_links', Path(__file__).with_name('check-doc-links.py'))
checker = importlib.util.module_from_spec(spec)
spec.loader.exec_module(checker)


class LinkTests(unittest.TestCase):
    def test_local_links_and_code_examples(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / 'existing file.md').write_text('# Existing\n')
            source = root / 'README.md'
            source.write_text('''# Links

[encoded](existing%20file.md#heading)
[angle](<existing file.md>)
[reference][local]
[local]: existing%20file.md "Title"
[missing](removed.md)
[broken reference][broken]
[broken]: gone.md
[external](https://example.com/missing.md)
[anchor](#missing-anchor)
`[example](inline.md)`
<!-- [example](comment.md) -->
```markdown
[example](fenced.md)
```

    [example](indented.md)
''')
            self.assertEqual(checker.missing_links(source, root), [(7, 'removed.md'), (9, 'gone.md')])

    def test_parent_paths_parentheses_and_outside_root(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            docs = root / 'docs'
            docs.mkdir()
            (root / 'asset(1).md').write_text('# Asset\n')
            source = docs / 'README.md'
            source.write_text('[ok](../asset(1).md)\n[escape](../../outside.md)\n')
            self.assertEqual(checker.missing_links(source, root), [(2, '../../outside.md')])

    def test_root_and_nested_docs_are_included(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            files = [root / 'README.md', root / 'TODO.md', root / 'docs/internal/model-notes.md']
            for path in files:
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text('# Notes\n')
            self.assertEqual(checker.documentation_files(root), sorted(files))

    def test_qualification_evidence_keeps_link_coverage(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            record = root / 'test/qualification/results/feature-coverage.md'
            record.parent.mkdir(parents=True)
            record.write_text('[moved guide](../policy.md)\n')
            guide = root / 'test/qualification/policy.md'
            guide.write_text('# Qualification\n')
            fixture = root / 'test/e2e/testdata/example.md'
            fixture.parent.mkdir(parents=True)
            fixture.write_text('[intentional fixture](missing.md)\n')

            self.assertEqual(checker.documentation_files(root), [guide, record])
            self.assertEqual(checker.missing_links(record, root), [])
            guide.unlink()
            self.assertEqual(checker.missing_links(record, root),
                             [(1, '../policy.md')])


if __name__ == '__main__':
    unittest.main()
