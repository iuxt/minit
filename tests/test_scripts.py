"""Exercise the release scripts in an isolated copy of the version files."""

import os
from pathlib import Path
import runpy
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch


class ScriptTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name).resolve()
        scripts = Path(__file__).resolve().parents[1] / "scripts"
        shutil.copytree(scripts, self.root / "scripts")
        self.version = self.root / "VERSION"
        self.app = self.root / "main.go"
        self.version.write_bytes(b"1.2.3\r\n")
        self.app.write_bytes(b'package main\nvar AppVersion = "1.2.3"\n')

    def invoke(self, *args, script="version.py", success=True):
        result = subprocess.run(
            [sys.executable, str(self.root / "scripts" / script), *args],
            cwd=self.root.parent, capture_output=True, text=True,
        )
        self.assertEqual(result.returncode == 0, success, result.stderr)
        return result.stdout.strip()

    def snapshot(self):
        return [(p.read_bytes(), p.stat().st_mtime_ns) for p in (self.version, self.app)]

    def test_bumps_and_endings(self):
        for command, expected in [
            ("bump-patch", "1.2.4"), ("bump-minor", "1.3.0"), ("bump-major", "2.0.0"),
        ]:
            self.invoke(command)
            self.assertEqual(self.version.read_bytes(), f"{expected}\r\n".encode())
            self.assertEqual(self.app.read_bytes(), f'package main\nvar AppVersion = "{expected}"\n'.encode())
            self.invoke("check")

    def test_sync_and_read_only_commands(self):
        self.app.write_bytes(self.app.read_bytes().replace(b"\n", b"\r\n"))
        self.version.write_bytes(b"65534.0.0")
        before = self.snapshot()
        self.assertEqual(self.invoke("get"), "65534.0.0")
        self.invoke("check", success=False)
        self.invoke("bump-minor", success=False)
        self.assertEqual(self.snapshot(), before)
        self.invoke("sync")
        self.assertEqual(self.app.read_bytes(), before[1][0].replace(b"1.2.3", b"65534.0.0"))
        self.invoke("bump-patch")
        self.assertEqual(self.version.read_bytes(), b"65534.0.1")
        before = self.snapshot()
        self.invoke("check")
        self.invoke("bump-major", success=False)
        self.assertEqual(self.snapshot(), before)

    def test_invalid_input_writes_nothing(self):
        for invalid in (b"", b"1.2", b"v1.2.3", b"1.65535.0", b"1.2.3\n\n", b"1.2.3-dev"):
            self.version.write_bytes(invalid)
            before = self.snapshot()
            self.invoke("sync", success=False)
            self.assertEqual(self.snapshot(), before)
        self.version.write_bytes(b"1.2.3\n")
        for code in (b"package main", self.app.read_bytes() * 2, b'var AppVersion = "1.2.65535"'):
            self.app.write_bytes(code)
            before = self.snapshot()
            self.invoke("bump-patch", success=False)
            self.assertEqual(self.snapshot(), before)

    def test_rollback_on_second_replace(self):
        run = runpy.run_path(str(self.root / "scripts/version.py"))["run"]
        replace = os.replace

        def fail_second(source, destination):
            if destination == self.version:
                raise OSError("simulated failure")
            replace(source, destination)

        before = self.snapshot()
        with patch("os.replace", fail_second), self.assertRaisesRegex(OSError, "simulated"):
            run("bump-major")
        self.assertEqual(self.snapshot(), before)

    def test_build_check_and_override(self):
        go = self.root / "go"
        go.write_text('#!/bin/sh\necho "$VERSION $CGO_ENABLED $@" > build.log\n')
        go.chmod(0o755)
        log = self.root / "build.log"
        with patch.dict(os.environ, PATH=str(self.root), VERSION="ignored"):
            self.version.write_bytes(b"3.4.5\n")
            self.invoke(script="build.py", success=False)
            self.assertFalse(log.exists())
            self.invoke("--no-check", script="build.py")
            self.assertIn("3.4.5 0 build -ldflags -X main.AppVersion=3.4.5", log.read_text())
            log.unlink()
            self.version.write_bytes(b"invalid")
            self.invoke("--no-check", script="build.py", success=False)
            self.assertFalse(log.exists())
