# Change: Use VERSION for minit builds

## Why

The tracked VERSION file is empty. Local binaries can report "unknown" and release builds use a Git ref and SHA. This makes it hard to tell which version is running.

## What Changes

- Initialize VERSION to 1.2.0 and synchronize the existing AppVersion in main.go.
- Add executable Python scripts for reading, validating, synchronizing, incrementing and building minit.
- Read VERSION in Docker builds and validate release tags against it in CI.

## Impact

- Affected specs: release-tooling
- Affected files: VERSION, scripts/, main.go, Dockerfile, release workflow and build documentation.
- Existing startup logs will show the numeric project version. No new runtime dependencies are required.
