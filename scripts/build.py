#!/usr/bin/env python3
"""Build a CGO-disabled minit binary using the repository version."""

import argparse
import os
from pathlib import Path
import subprocess
import sys


ROOT = Path(__file__).resolve().parents[1]


def build(args):
    script = [sys.executable, str(ROOT / "scripts/version.py")]
    version = subprocess.check_output([*script, "get"], text=True).strip()
    if not args.no_check:
        subprocess.run([*script, "check"], check=True, stdout=subprocess.DEVNULL)

    subprocess.run(
        ["go", "build", "-ldflags", f"-X main.AppVersion={version}", "-o", str(args.output), "."],
        cwd=ROOT,
        env=dict(os.environ, CGO_ENABLED="0", VERSION=version),
        check=True,
    )
    print(f"Built minit {version} at {args.output}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--no-check", action="store_true", help="skip the AppVersion consistency check")
    parser.add_argument("-o", "--output", type=Path, default=ROOT / "minit", help="output binary path")
    args = parser.parse_args()
    args.output = args.output.absolute()
    try:
        build(args)
    except subprocess.CalledProcessError as error:
        sys.exit(error.returncode)
    except OSError as error:
        parser.exit(1, f"build.py: {error}\n")
