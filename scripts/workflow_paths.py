"""Private-path detection and normalization for workflow evidence."""

from __future__ import annotations

import json
import os
import re
import subprocess
import sys
from pathlib import Path
from typing import Iterable


_COMMON_HOME_PATTERNS = (
    re.compile(re.escape("/") + "Users" + re.escape("/") + r"[^/\\\s]+"),
    re.compile(re.escape("/") + "home" + re.escape("/") + r"[^/\\\s]+"),
    re.compile(re.escape("/") + "root"),
    re.compile(r"[A-Za-z]:[\\/](?:Users|Documents and Settings)[\\/][^/\\\s]+", re.IGNORECASE),
    re.compile(r"[A-Za-z]:\\\\(?:Users|Documents and Settings)\\\\[^/\\\s]+", re.IGNORECASE),
)
_RIGHT_BOUNDARIES = frozenset(" \t\r\n\"'`),;!?]}=:")
_LEFT_BOUNDARIES = frozenset(" \t\r\n\"'`([{,:;!?=$")


def _valid_paths(text: object, root: object, home: object) -> bool:
    return (
        isinstance(text, str)
        and isinstance(root, str)
        and isinstance(home, str)
        and bool(root)
        and bool(home)
        and (os.path.isabs(root) or _is_windows_absolute(root))
        and (os.path.isabs(home) or _is_windows_absolute(home))
    )


def _is_windows_absolute(path: object) -> bool:
    return isinstance(path, str) and bool(re.match(r"^[A-Za-z]:[\\/]", path))


def _path_variants(path: str) -> set[str]:
    variants = {path}
    if _is_windows_absolute(path):
        variants.add(path.replace("/", "\\"))
        variants.add(path.replace("\\", "/"))
        variants.add(path.replace("\\", "\\\\"))
    else:
        # Tools may print the physical checkout while the caller used an alias
        # (notably macOS /var versus /private/var, or a symlinked worktree).
        for candidate in {path, os.path.realpath(path)}:
            variants.add(candidate)
            variants.add(candidate.replace(" ", "\\ "))
            variants.add(candidate.replace("/", "\\/"))
    return {variant.rstrip("/\\") or variant for variant in variants}


def _at_path_boundary(text: str, start: int, end: int) -> bool:
    if start and text[start - 1] not in _LEFT_BOUNDARIES:
        return False
    return end == len(text) or text[end] in _RIGHT_BOUNDARIES or text[end] in "/\\"


def _literal_matches(text: str, paths: Iterable[str]) -> list[tuple[int, int]]:
    matches = []
    for path in sorted(set(paths), key=len, reverse=True):
        if not path:
            continue
        start = 0
        while True:
            start = text.find(path, start)
            if start < 0:
                break
            end = start + len(path)
            if _at_path_boundary(text, start, end):
                matches.append((start, end))
            start += max(1, len(path))
    return matches


def _common_home_matches(text: str) -> list[tuple[int, int]]:
    matches = []
    for pattern in _COMMON_HOME_PATTERNS:
        for match in pattern.finditer(text):
            if _at_path_boundary(text, match.start(), match.end()):
                matches.append((match.start(), match.end()))
    return matches


def _has_match(text: str, matches: list[tuple[int, int]]) -> bool:
    return bool(matches)


def contains_private_path(text: str, root: str, home: str) -> bool:
    """Return whether text contains the checkout or a common personal home path.

    Invalid arguments are treated as unsafe rather than as clean evidence.
    """
    if not _valid_paths(text, root, home):
        return True
    variants = _path_variants(root) | _path_variants(home)
    return _has_match(text, _literal_matches(text, variants)) or _has_match(
        text, _common_home_matches(text)
    )


def _replace_matches(text: str, matches: list[tuple[int, int, str]]) -> str:
    if not matches:
        return text
    # Prefer the longest match if roots overlap, and retain the first match at
    # each position. Callers order checkout matches ahead of home matches.
    selected = []
    occupied_until = -1
    for start, end, replacement in sorted(matches, key=lambda item: (item[0], -(item[1] - item[0]))):
        if start < occupied_until:
            continue
        selected.append((start, end, replacement))
        occupied_until = end
    pieces = []
    cursor = 0
    for start, end, replacement in selected:
        pieces.extend((text[cursor:start], replacement))
        cursor = end
    pieces.append(text[cursor:])
    return "".join(pieces)


def _replace_paths(text: str, paths: Iterable[str], replacement: str) -> str:
    matches = [
        (start, end, replacement)
        for start, end in _literal_matches(text, paths)
    ]
    return _replace_matches(text, matches)


def normalize_paths(text: str, root: str, home: str) -> str:
    """Replace checkout paths with ``.`` and personal homes with ``<HOME>``."""
    if not _valid_paths(text, root, home):
        raise ValueError("text, checkout root, and home must be safe absolute-path strings")

    normalized = _replace_paths(text, _path_variants(root), ".")
    normalized = _replace_paths(normalized, _path_variants(home), "<HOME>")

    common_matches = [
        (start, end, "<HOME>")
        for start, end in _common_home_matches(normalized)
    ]
    normalized = _replace_matches(normalized, common_matches)
    if contains_private_path(normalized, root, home):
        raise ValueError("path normalization did not remove all private paths")
    return normalized


def _is_scan_candidate(path: str) -> bool:
    if path.startswith("openspec/"):
        return not path.startswith("openspec/changes/archive/")
    if path.startswith("scripts/"):
        return True
    if path.startswith(".github/workflows/"):
        return True
    if path in {"AGENTS.md", "CLAUDE.md", "Makefile", "opencode.json", "opencode.jsonc"}:
        return True
    if path.startswith(".opencode/"):
        return True
    if path.startswith(".agents/skills/openspec"):
        return True
    return False


def _git_paths(root: Path) -> list[str]:
    result = subprocess.run(
        ["git", "-C", str(root), "ls-files", "--cached", "--others", "--exclude-standard", "-z"],
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
        check=False,
    )
    if result.returncode:
        raise RuntimeError("unable to list repository files")
    paths = [os.fsdecode(item) for item in result.stdout.split(b"\0") if item]
    # --exclude-standard filters ignored untracked files, while --cached keeps
    # tracked files even if a later ignore rule matches them.
    return paths


def scan_repository(root: str | os.PathLike[str], home: str | os.PathLike[str]) -> list[str]:
    """Return relative filenames containing private paths; unreadable files fail closed."""
    repository = Path(root)
    home_path = os.fspath(home)
    offending = []
    for relative in _git_paths(repository):
        if not _is_scan_candidate(relative):
            continue
        candidate = repository / relative
        try:
            if candidate.is_symlink() or not candidate.is_file():
                offending.append(relative)
                continue
            content = candidate.read_bytes().decode("utf-8")
        except (OSError, UnicodeError):
            offending.append(relative)
            continue
        def private(value):
            if isinstance(value, str):
                return contains_private_path(value, str(repository), home_path)
            if isinstance(value, dict):
                return any(private(key) or private(item) for key, item in value.items())
            if isinstance(value, list):
                return any(private(item) for item in value)
            return False

        leaked = contains_private_path(content, str(repository), home_path)
        if not leaked and candidate.suffix == ".json":
            try:
                leaked = private(json.loads(content))
            except (ValueError, RecursionError):
                leaked = True
        if leaked:
            offending.append(relative)
    return sorted(set(offending))


def main(root: str | os.PathLike[str] | None = None) -> int:
    repository = Path(root) if root is not None else Path.cwd()
    try:
        offending = scan_repository(repository, str(Path.home()))
    except RuntimeError as error:
        print(str(error), file=sys.stderr)
        return 2
    if offending:
        for filename in offending:
            # JSON escaping prevents unusual repository filenames from emitting
            # extra lines or looking like path contents.
            print(json.dumps(filename, ensure_ascii=True))
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
