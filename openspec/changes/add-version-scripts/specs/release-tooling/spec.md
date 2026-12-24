## ADDED Requirements

### Requirement: Version management
The project SHALL use the root VERSION as its sole version source. Each of the three decimal components MUST be in the range 0 through 65534.

#### Scenario: Read and check
- **WHEN** the user runs get or check
- **THEN** get prints VERSION and check fails on any mismatch with main.AppVersion, without writing files

#### Scenario: Update versions
- **WHEN** the user runs sync, bump-patch, bump-minor or bump-major
- **THEN** sync copies the version unchanged and bump increments the selected component and zeros lower components
- **AND** all changes preserve original line endings

#### Scenario: Reject invalid updates
- **WHEN** a file fails validation or the requested bump overflows
- **THEN** the command fails without changing any files

### Requirement: Build version
Builds SHALL use the version from VERSION.

#### Scenario: Local build
- **WHEN** the user runs scripts/build.py
- **THEN** it obtains the version via get, runs check unless --no-check was given, and builds a CGO-disabled minit with that version

#### Scenario: Release build
- **WHEN** a release tag is pushed
- **THEN** CI checks the tag against VERSION before publishing and the Docker build uses VERSION for the startup log
