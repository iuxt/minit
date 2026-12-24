#!/usr/bin/env python3
"""Manage minit's version. Only VERSION should be edited by hand."""

import argparse
import os
from pathlib import Path
import re
import shutil
import tempfile


ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / "VERSION"
APP = ROOT / "main.go"
BUMPS = {"bump-major": 0, "bump-minor": 1, "bump-patch": 2}
LIMIT = 65534


def validate(value, name):
    parts = value.split(".")
    if len(parts) != 3 or any(
        not re.fullmatch(r"0|[1-9][0-9]{0,4}", part) or int(part) > LIMIT
        for part in parts
    ):
        raise ValueError(f"{name}: expected major.minor.patch (0 to {LIMIT}), got {value!r}")


def bump(value, index):
    parts = value.split(".")
    parts[index] = str(int(parts[index]) + 1)
    parts[index + 1:] = ["0"] * (2 - index)
    result = ".".join(parts)
    validate(result, "new version")
    return result


def commit(changes):
    """Stage all replacements and backups before touching either original."""
    if not changes:
        return
    with tempfile.TemporaryDirectory(dir=ROOT) as directory:
        stage = Path(directory)
        for path, (original, content) in changes.items():
            if path.is_symlink() or not os.access(path, os.W_OK):
                raise ValueError(f"{path.name}: expected a writable regular file")
            new = stage / path.name
            new.write_bytes(content.encode("utf-8"))
            shutil.copymode(path, new)
            backup = stage / (path.name + ".bak")
            shutil.copy2(path, backup)
            if backup.read_bytes() != original.encode("utf-8"):
                raise ValueError(f"{path.name} changed during validation, please retry")

        replaced = []
        try:
            for path in changes:
                os.replace(stage / path.name, path)
                replaced.append(path)
        except BaseException:
            for path in reversed(replaced):
                os.replace(stage / (path.name + ".bak"), path)
            raise


def run(command):
    # Read bytes to avoid universal newline translation, including in Go source.
    source = SOURCE.read_bytes().decode("utf-8")
    current = re.sub(r"\r?\n\Z", "", source)
    validate(current, SOURCE.name)
    if command == "get":
        return current

    code = APP.read_bytes().decode("utf-8")
    declarations = re.findall(r"(?m)^[ \t]*var[ \t]+AppVersion\b", code)
    match = re.search(r'(?m)^[ \t]*var[ \t]+AppVersion[ \t]*=[ \t]*"([^"\r\n]*)"[ \t]*\r?$', code)
    if len(declarations) != 1 or not match:
        raise ValueError('main.go: expected exactly one var AppVersion = "..."')
    actual = match.group(1)
    validate(actual, "main.go AppVersion")
    if command != "sync" and actual != current:
        raise ValueError(f"main.go AppVersion is {actual}, expected {current}. Run scripts/version.py sync")
    if command == "check":
        return current

    target = current if command == "sync" else bump(current, BUMPS[command])
    changes = {}
    if actual != target:
        changes[APP] = (code, code[:match.start(1)] + target + code[match.end(1):])
    if current != target:
        changes[SOURCE] = (source, target + source[len(current):])
    commit(changes)
    return target


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=["get", "check", "sync", *BUMPS])
    try:
        print(run(parser.parse_args().command))
    except (OSError, ValueError) as error:
        parser.exit(1, f"version.py: {error}\n")
