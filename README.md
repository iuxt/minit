# minit

![MIT License](https://img.shields.io/github/license/iuxt/minit)
[![release](https://github.com/iuxt/minit/actions/workflows/release.yml/badge.svg)](https://github.com/iuxt/minit/actions/workflows/release.yml)
[![Latest release](https://img.shields.io/github/v/release/iuxt/minit)](https://github.com/iuxt/minit/releases/latest)

The missing `init` daemon for container

[中文文档](README.zh.md)

## 1. Installation

### Add the latest release to an existing Dockerfile

Add these lines after `FROM` in the final stage. At build time, Docker BuildKit downloads the [latest release](https://github.com/iuxt/minit/releases/latest) for the target platform (Linux amd64 or arm64) and makes the binary executable. Rebuild the image to pick up a new release.

```dockerfile
ARG TARGETARCH
ADD --chmod=0755 https://github.com/iuxt/minit/releases/latest/download/minit-linux-${TARGETARCH} /minit
ENTRYPOINT ["/minit"]
```

minit runs as PID 1. Use `CMD` for your foreground command.

- If you already have an entrypoint script, replace the `ENTRYPOINT` line with one that runs the script through minit, for example `ENTRYPOINT ["/minit", "/docker-entrypoint.sh"]`.
- Setting `ENTRYPOINT` clears any `CMD` inherited from the base image. Declare that command again if you need it.
- If YAML files define all services, copy them to `/etc/minit.d/` and omit `CMD`.

### Run a web server with minit

In an empty directory, save this as `Dockerfile` to run the BusyBox HTTP server under minit.

```dockerfile
FROM busybox:1.37
ARG TARGETARCH
ADD --chmod=0755 https://github.com/iuxt/minit/releases/latest/download/minit-linux-${TARGETARCH} /minit
RUN mkdir -p /www && echo "hello from minit" > /www/index.html
ENTRYPOINT ["/minit"]
CMD ["httpd", "-f", "-p", "8080", "-h", "/www"]
```

Build and start the container. The logs show the minit version, and `curl` should return `hello from minit`. The last command stops the container.

```sh
docker build -t minit-demo .
docker run -d --rm --name minit-demo -p 127.0.0.1:8080:8080 minit-demo
docker logs minit-demo
curl -fsS --retry 5 --retry-all-errors http://127.0.0.1:8080/
docker stop minit-demo
```

### Pin a minit version (optional)

To reuse the same version across builds, keep `ARG TARGETARCH` and replace the `ADD` instruction with these two lines. Include the leading `v` in the tag. Each release includes `SHA256SUMS` for both binaries.

```dockerfile
ARG MINIT_TAG=v1.2.0
ADD --chmod=0755 https://github.com/iuxt/minit/releases/download/${MINIT_TAG}/minit-linux-${TARGETARCH} /minit
```

### Building from source

Run `./scripts/build.py` with Python 3 and Go 1.24 or newer to build `./minit` with CGO disabled. Use `-o` to choose an output path. Docker uses the same script.

The root `VERSION` file is the sole version source. Each component of `major.minor.patch` must be between 0 and 65534. Run `./scripts/version.py` with `get`, `check`, `bump-patch`, `bump-minor` or `bump-major`. After editing `VERSION` manually, run `./scripts/version.py sync` to update `AppVersion` in `main.go`. Builds check consistency unless you pass `--no-check`.

### Publishing a release

Run `./scripts/version.py bump-patch` (or `bump-minor` or `bump-major`) and commit `VERSION` and `main.go` together. When the change reaches `main`, GitHub Actions runs the tests, builds both Linux binaries and publishes them with `SHA256SUMS` under `v<VERSION>` for that commit. No manual tag is needed. Pull requests do not publish releases.

## 2. Unit Loading

### 2.1 From Files

Add Unit `YAML` files to `/etc/minit.d`

Override default directory by environment variable `MINIT_UNIT_DIR`, multiple directories are supported by separating with `:`

Unit files must be regular files or symlinks to regular files. Use `---` to separate units in a YAML file. Empty documents are skipped. Unknown fields and nonempty documents without `kind` cause startup to fail. The default directory is optional. Explicitly configured directories must exist and be readable.

### 2.2 From Environment Variable

#### Prefix with `MINIT_UNIT_XXXX_`

**Example:**

```dockerfile
ENV MINIT_UNIT_MAIN_COMMAND="redis-server /etc/redis.conf"
ENV MINIT_UNIT_MAIN_DIR="/work"
ENV MINIT_UNIT_MAIN_NAME="main-program"
ENV MINIT_UNIT_MAIN_GROUP="super-main"
ENV MINIT_UNIT_MAIN_KIND="cron"
ENV MINIT_UNIT_MAIN_IMMEDIATE=true
ENV MINIT_UNIT_MAIN_CRON="* * * * *"
ENV MINIT_UNIT_MAIN_CHARSET=gb18030
```

With `MINIT_UNIT_MAIN_SHELL=/bin/sh`, the entire `MINIT_UNIT_MAIN_COMMAND` value is passed to the shell as a script. Without a shell, minit splits it into arguments. Invalid boolean and numeric settings fail validation.

### 2.3 From Command Arguments

**Example:**

```dockerfile
ENTRYPOINT ["/minit"]
CMD ["redis-server", "/etc/redis.conf"]
```

Use `/minit --once -- command args...` to run a one-shot command. After the command name, minit preserves `--` as a command argument.

### 2.4 Unit Order

For `render` and `once` units, `minit` will load them in a specific order

**Source Order**

- Units loaded from files
- Units loaded from environment variables
- Units loaded from command arguments

**Type Order**

- `render`
- `once`

**Order in Same Type**

- Order in files
- Environment units sorted by identifier

**Override**

Set field `order` to override default order.

`order` is an integer, lower value will be loaded first.

`order` with minus value will be loaded before default order.

`order` with positive value will be loaded after default order.

## 3. Unit Types

### 3.1 Type: `render`

`render` units execute at the very first stage. It renders template files. Directory and glob rules process regular files and skip directories.

See [internal/mtmpl/funcs.go](internal/mtmpl/funcs.go) for available functions.

**Example:**

- `/etc/minit.d/render-demo.yaml`

```yaml
kind: render
name: render-demo
files:
  - /opt/*.txt # inline rendering
  - /opt/source.txt:/opt/target.txt # file-to-file or dir-to-dir
  - /opt/source/dir:*.txt:/opt/target/dir # source dir to target dir (three parts)
```

- `/opt/demo.txt`

```text
Hello, {{stringsToUpper .Env.HOME}}
```

Upon startup, `minit` will render file `/opt/demo.txt`

Since default user for container is `root`, the content of file `/opt/demo.txt` will become:

```text
Hello, ROOT
```

### 3.2 Type: `once`

`once` units execute after `render` units. It runs command once.

**Example:**

```yaml
kind: once
name: once-demo
command:
  - echo
  - once
```

**Non-blocking**

By default, `once` units will block other `minit` units until finished.

Set `blocking: false` to overlap a one-shot command with later units. Critical failures still stop minit, and quick exit waits for background commands.

**Critical**

If `critical` field is set to `true`, `minit` will stop if this unit failed.

### 3.3 Type: `daemon`

`daemon` units execute after `render` and `once`. It runs long-running command.

**Example:**

```yaml
kind: daemon
name: daemon-demo
command:
  - sleep
  - 9999
```

### 3.4 Type: `cron`

`cron` units execute after `render` and `once`. It runs command at cron basis.

**Example:**

```yaml
kind: cron
name: cron-demo
cron: "* * * * *" # cron expression, support extended syntax by https://github.com/robfig/cron
immediate: true # execute once on started
command:
  - echo
  - cron
```

environment variable substitution is supported in `cron` field, for example:

```yaml
cron: $MY_SCHEDULE
```

## 4. Unit Features

### 4.1 Replicas

Set `count` to a value from 1 to 65535. With more than one replica, minit appends a sequence number to each name. A collision with another unit name stops startup.

**Example:**

```yaml
kind: once
name: once-demo-replicas
count: 2
command:
  - echo
  - $MINIT_UNIT_SUB_ID
```

Is equal to:

```yaml
kind: once
name: once-demo-replicas-1
command:
  - echo
  - 1
---
kind: once
name: once-demo-replicas-2
command:
  - echo
  - 2
```

### 4.2 Logging

**Log Files**

By default `minit` only streams console logs of every command unit into it's own stdout/stderr.

Set `MINIT_LOG_DIR=/var/log/minit` to enable file logging. Each stream keeps the five most recent archives, with `.1.log` the newest. If minit cannot create the directory, startup fails. A file write error does not disable console output.

Before the first rotation, minit sorts old archives by modification time, keeping the existing order for equal timestamps. If a write stalls for 500 ms, minit buffers up to 256 KiB of subsequent output per destination and resumes writing when it recovers. Excess output and data still pending at process exit may be lost.

**Console Encoding**

If `charset` field is set, `minit` will transcode command console output from other encodings to `utf8`

**Example:**

```yaml
kind: once
name: once-demo-transcode
charset: gbk # supports gbk, gb18030 only
command:
  - command-that-produces-gbk-logs
```

### 4.3 Extra Environment Variables

If `env` field is set, `minit` will append extra environment variables while launching command.

**Example:**

```yaml
kind: daemon
name: daemon-demo-env
env:
  AAA: BBB
command:
  - echo
  - $AAA
```

### 4.4 Render Environment Variables

Variables prefixed with `MINIT_ENV_` are rendered before launching the command. Static references such as `.Env.KEY`, `$.Env.KEY` and `index .Env "KEY"` are resolved in dependency order. A self-reference reads the inherited value or an empty string if unset. For example, `MINIT_ENV_X={{or .Env.X "fallback"}}` supplies a default. Cycles between variables are rejected. Dynamic keys do not establish dependencies.

**Example:**

```yaml
kind: daemon
name: daemon-demo-render-env
env:
  MINIT_ENV_MY_IP: '{{netResolveIP "google.com"}}'
command:
  - echo
  - $MY_IP
```

### 4.5 Using `shell` in command units

By default minit expands environment variables in each argument and runs the command directly. Executables and shell interpreters are resolved using the unit’s merged `PATH`. Use absolute search directories.

If `shell` field is set, `command` field will act as a simple script file.

**Example:**

```yaml
kind: once
name: once-demo-shell
shell: "/bin/bash -eu"
command: # this is merely a script file
  - if [ -n "${HELLO}" ]; then
  - echo "world"
  - fi
```

### 4.6 Unit Enabling / Disabling

**Grouping**

Use `group` field to set a group name to units.

Default unit group name is `default`

**Allowlist Mode**

If environment `MINIT_ENABLE` is set, `minit` will run in **Allowlist Mode**, only units with name existed
in `MINIT_ENABLE` will be loaded.

Use format `@group-name` to enable a group of units

Use format `&daemon` to enable a kind of units

Example:

```text
MINIT_ENABLE=once-demo,@demo
```

**Denylist Mode**

If environment `MINIT_DISABLE` is set, `minit` will run in **Denylist Mode**, units with name existed in `MINIT_DISABLE`
will NOT be loaded.

Use format `@group-name` to disable a group of units

Example:

```text
MINIT_DISABLE=once-demo,@demo
```

## 4.7 Critical Units

If `critical` field is set to `true`, `minit` will stop if this unit failed.

By specifying the `success_codes` field for `once`, `daemon` and `cron` units, `minit` will interpret exit codes within the provided list as indicative of success.

An explicit list replaces the default `[0]`. Use codes from 0 to 255, or `-1` for signal termination. This check accepts both a match and no match, while treating a read error as critical.

```yaml
kind: once
name: check-features
critical: true
success_codes: [0, 1]
command: ["grep", "^feature=", "/etc/app.conf"]
```

## 5. Extra Features

### 5.1 Zombie Processes Cleaning

When running as `PID 1`, `minit` will do zombie process cleaning

This is the responsibility of `PID 1`

### 5.2 Quick Exit

By default, `minit` will keep running even without `daemon` or `cron` units defined.

Set `MINIT_QUICK_EXIT=true` to exit after initialization, including background `once` jobs, when no daemon or cron units remain.

minit listens for SIGINT and SIGTERM before initialization. An interruption before initialization completes, including any background `once` jobs, returns exit code 1. On shutdown it stops launching commands and immediately forwards the signal to managed Linux process groups, including groups whose leader has exited. A critical failure triggers SIGTERM. After three seconds minit sends SIGKILL to remaining groups and allows up to three more seconds for cleanup.

### 5.3 Resource limits (ulimit)

**Warning: this feature need container running at Privileged mode**

Use environment variable `MINIT_RLIMIT_XXX` to set resource limits

- `unlimited` means no limitation
- `-` means unchanged

**Supported:**

```text
MINIT_RLIMIT_AS
MINIT_RLIMIT_CORE
MINIT_RLIMIT_CPU
MINIT_RLIMIT_DATA
MINIT_RLIMIT_FSIZE
MINIT_RLIMIT_LOCKS
MINIT_RLIMIT_MEMLOCK
MINIT_RLIMIT_MSGQUEUE
MINIT_RLIMIT_NICE
MINIT_RLIMIT_NOFILE
MINIT_RLIMIT_NPROC
MINIT_RLIMIT_RTPRIO
MINIT_RLIMIT_SIGPENDING
MINIT_RLIMIT_STACK
```

**Example:**

```text
MINIT_RLIMIT_NOFILE=unlimited       # set soft limit and hard limit to 'unlimited'
MINIT_RLIMIT_NOFILE=128:unlimited   # set soft limit to 128，set hard limit to 'unlimited'
MINIT_RLIMIT_NOFILE=128:-           # set soft limit to 128，dont change hard limit
MINIT_RLIMIT_NOFILE=-:unlimited     # don't change soft limit，set hard limit to 'unlimited'
```

### 5.4 Kernel Parameters (sysctl)

**Warning: this feature need container running at Privileged mode**

Use environment variable `MINIT_SYSCTL` to set kernel parameters

Separate multiple entries with `,`

**Example:**

```
MINIT_SYSCTL=vm.max_map_count=262144,vm.swappiness=60
```

### 5.5 Transparent Huge Page (THP)

**Warning: this feature need container running at Privileged mode and host `/sys` mounted**

Use environment variable `MINIT_THP` to set THP configuration.

**Example:**

```
# available values: never, madvise, always
MINIT_THP=madvise
```

### 5.6 Built-in WebDAV server

By setting environment variable `MINIT_WEBDAV_ROOT`, `minit` will start a built-in WebDAV server at port `7486`

Environment Variables:

- `MINIT_WEBDAV_ROOT`, path to serve, `/srv` for example
- `MINIT_WEBDAV_PORT`, port of WebDAV server, default to `7486`
- `MINIT_WEBDAV_USERNAME` and `MINIT_WEBDAV_PASSWORD`, set both to enable HTTP Basic authentication or leave both empty for anonymous access. Supplying only one stops startup

### 5.7 Banner file

By putting a file at `/etc/banner.minit.txt`, `minit` will print it's content at startup

## 6. Credits

GUO YANKE, MIT License
