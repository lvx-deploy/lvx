#!/usr/bin/env python3
"""Check local Markdown file links without network or optional dependencies."""

import html
from pathlib import Path
import re
import sys
from urllib.parse import unquote, urlsplit


ROOT = Path(__file__).resolve().parent.parent
INLINE_LINK = re.compile(
    r'!?\[[^\]\n]*\]\(\s*(?:<([^>\n]*)>|((?:\\.|[^\s()]|\([^()\n]*\))+))'
)
REFERENCE = re.compile(r'^ {0,3}\[[^\]\n]+\]:\s*(?:<([^>\n]*)>|(\S+))', re.M)


def prose(text):
    """Blank code and comments while retaining offsets for line diagnostics."""
    lines = text.splitlines(keepends=True)
    fence = None
    for index, line in enumerate(lines):
        marker = re.match(r'^ {0,3}(`{3,}|~{3,})(.*)', line)
        if fence:
            lines[index] = re.sub(r'[^\n]', ' ', line)
            if marker and marker[1][0] == fence[0] and len(marker[1]) >= len(fence) and not marker[2].strip():
                fence = None
        elif marker:
            fence = marker[1]
            lines[index] = re.sub(r'[^\n]', ' ', line)
        elif line.startswith(('    ', '\t')):
            lines[index] = re.sub(r'[^\n]', ' ', line)
    text = ''.join(lines)
    text = re.sub(r'<!--.*?-->', lambda m: re.sub(r'[^\n]', ' ', m[0]), text, flags=re.S)
    return re.sub(r'(`+).*?\1', lambda m: ' ' * len(m[0]), text)


def missing_links(source, root=ROOT):
    text = prose(source.read_text(encoding='utf-8'))
    missing = []
    for pattern in (INLINE_LINK, REFERENCE):
        for match in pattern.finditer(text):
            target = html.unescape(match[1] if match[1] is not None else match[2])
            target = re.sub(r'\\([() ])', r'\1', target)
            parsed = urlsplit(target)
            if parsed.scheme or parsed.netloc or not parsed.path:
                continue
            path = unquote(parsed.path)
            destination = (root / path.lstrip('/') if path.startswith('/') else source.parent / path).resolve()
            if not destination.is_relative_to(root.resolve()) or not destination.exists():
                line = text.count('\n', 0, match.start()) + 1
                missing.append((line, target))
    return missing


def documentation_files(root=ROOT):
    files = set(root.glob('*.md'))
    for directory in ('docs', '.github', 'test/qualification'):
        files.update((root / directory).rglob('*.md'))
    return sorted(files)


def main():
    files = documentation_files()
    errors = []
    for source in files:
        for line, target in missing_links(source):
            errors.append(f'{source.relative_to(ROOT)}:{line}: missing local destination: {target}')
    if errors:
        print('\n'.join(errors), file=sys.stderr)
        return 1
    print(f'Local file links pass ({len(files)} Markdown files; anchors and external URLs not checked).')
    return 0


if __name__ == '__main__':
    sys.exit(main())
