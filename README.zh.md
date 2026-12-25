# minit

[English](README.md) · [快速开始](#快速开始) · [版本与构建](#版本与构建) · [配置来源](#配置来源) · [任务配置](#任务配置) · [进程管理](#进程管理) · [日志](#日志) · [系统设置](#系统设置) · [调试与文件传输](#调试与文件传输)

minit 是用 Go 编写的轻量级容器初始化程序。将它设为容器的 `ENTRYPOINT`，就能在一个容器内生成配置、执行初始化命令、管理多个常驻进程并运行定时任务。作为 Linux 容器的 PID 1 运行时，它还会回收僵尸进程。

每项工作称为一个**任务单元**（Unit），用 `kind` 指定类型。

| 类型 | 用途 | 默认行为 |
| --- | --- | --- |
| `render` | 从模板生成配置文件 | 在相同 `order` 下先于 `once` 执行 |
| `once` | 初始化目录、迁移数据库、检查配置 | 执行一次，等待命令结束再继续 |
| `daemon` | 运行 Web 服务、数据库或后台 Worker | 进程退出后等待 5 秒再启动，正常退出也会重启 |
| `cron` | 定时备份、清理文件、采集状态 | 按调度表达式执行，可在启动时额外执行一次 |

## 快速开始

### 在现有 Dockerfile 中接入最新版

在最终运行阶段的 `FROM` 之后加入以下内容。构建镜像时，Docker BuildKit 会根据目标架构（Linux amd64 或 arm64）下载[最新正式版](https://github.com/iuxt/minit/releases/latest)，并赋予文件执行权限。发布新版本后，重新构建镜像即可更新 minit。

```dockerfile
ARG TARGETARCH
ADD --chmod=0755 https://github.com/iuxt/minit/releases/latest/download/minit-linux-${TARGETARCH} /minit
ENTRYPOINT ["/minit"]
```

minit 作为 PID 1 启动，`CMD` 指定前台服务的启动命令。

- 如果已有入口脚本，将 `ENTRYPOINT` 改为由 minit 启动该脚本，例如 `ENTRYPOINT ["/minit", "/docker-entrypoint.sh"]`。
- 设置 `ENTRYPOINT` 会清空从基础镜像继承的 `CMD`。如果仍需使用该命令，请在当前 Dockerfile 中重新声明。
- 如果所有服务都已在 YAML 中定义，将配置文件复制到 `/etc/minit.d/` 即可省略 `CMD`。

### 启动一个 HTTP 服务

在空目录中创建 `Dockerfile`，用 minit 管理 BusyBox 的 HTTP 服务。

```dockerfile
FROM busybox:1.37
ARG TARGETARCH
ADD --chmod=0755 https://github.com/iuxt/minit/releases/latest/download/minit-linux-${TARGETARCH} /minit
RUN mkdir -p /www && echo "hello from minit" > /www/index.html
ENTRYPOINT ["/minit"]
CMD ["httpd", "-f", "-p", "8080", "-h", "/www"]
```

构建并启动容器。日志会显示 minit 的版本，以下 `curl` 命令应返回 `hello from minit`。最后一条命令会停止容器。

```sh
docker build -t minit-demo .
docker run -d --rm --name minit-demo -p 127.0.0.1:8080:8080 minit-demo
docker logs minit-demo
curl -fsS --retry 5 --retry-all-errors http://127.0.0.1:8080/
docker stop minit-demo
```

### 可选：固定 minit 版本

需要重复构建同一版本时，保留 `ARG TARGETARCH`，将上面的 `ADD` 替换为以下两行。标签要保留开头的 `v`。每个 Release 都附有 `SHA256SUMS`，可用于核对两个架构的二进制文件。

```dockerfile
ARG MINIT_TAG=v1.2.0
ADD --chmod=0755 https://github.com/iuxt/minit/releases/download/${MINIT_TAG}/minit-linux-${TARGETARCH} /minit
```

### 进阶示例：从源码构建并管理 Redis

下面的示例用 minit 启动 Redis。它先生成并检查配置，再启动 Redis，每 10 秒执行一次 `PING`。示例只监听容器内的回环地址，无需映射端口。

在仓库根目录创建 `demo/`，将以下三个文件放入其中。

**`demo/redis.conf.tmpl`**

```text
bind 127.0.0.1
port {{.Env.REDIS_PORT}}
dir /tmp
```

**`demo/redis.yml`**

```yaml
kind: render
name: config
critical: true
files:
  - /etc/redis.conf.tmpl:/tmp/redis.conf
---
kind: once
name: check-config
critical: true
command: ["grep", "-Fxq", "port $REDIS_PORT", "/tmp/redis.conf"]
---
kind: daemon
name: redis
command: ["redis-server", "/tmp/redis.conf"]
---
kind: cron
name: ping
cron: "@every 10s"
command: ["redis-cli", "-p", "$REDIS_PORT", "PING"]
```

**`demo/Dockerfile`**

```dockerfile
FROM redis:7-alpine
COPY minit /minit
COPY redis.conf.tmpl /etc/redis.conf.tmpl
COPY redis.yml /etc/minit.d/redis.yml
ENV REDIS_PORT=6379
USER redis
ENTRYPOINT ["/minit"]
```

在仓库根目录执行以下命令。需要 Python 3、Go 1.24 或更高版本和 Docker，默认构建与本机 CPU 架构相同的 Linux 可执行文件。

```sh
GOOS=linux ./scripts/build.py -o demo/minit
docker build -t minit-redis-demo demo
docker run --rm -e REDIS_PORT=6380 minit-redis-demo
```

配置检查通过后，Redis 会在容器内的 6380 端口启动。可以在日志中看到定时任务输出的 `PONG`。按 Ctrl+C 停止容器。

只想验证配置时，可以跳过两类长期任务，并在检查完成后退出。

```sh
docker run --rm -e 'MINIT_DISABLE=&daemon,&cron' -e MINIT_QUICK_EXIT=true minit-redis-demo
```

也可以跳过本地编译。将 `demo/Dockerfile` 中的 `COPY minit /minit` 替换为快速开始中的 `ARG TARGETARCH` 和 `ADD` 两行，再执行上面的 `docker build` 和 `docker run` 命令即可。

## 配置来源

minit 依次从 **YAML 文件、环境变量、命令行参数** 收集单元。三种来源可以混用，重名会导致启动失败。配置在启动时读取，修改后需重启 minit。

### YAML 文件

默认读取 `/etc/minit.d`。用 `MINIT_UNIT_DIR=/etc/minit.d:/opt/minit.d` 按顺序指定多个目录，或用 `MINIT_UNIT_DIR=none` 跳过文件加载。

每个目录先读取 `*.yml`，再读取 `*.yaml`，同一扩展名按文件名排序。只读取目录顶层。配置文件必须是普通文件或指向普通文件的符号链接。默认目录不存在时跳过，显式指定的目录必须存在且可读。单个文件可用 `---` 分隔多个单元。空文档会被跳过，非空文档缺少 `kind` 或包含未知字段时会报错。

单元名称 `name` 至少两个字符，以英文字母开头，以英文字母或数字结尾，中间可包含英文字母、数字、连字符和下划线。`minit` 是保留名称。禁用的单元也参与名称校验。

### 环境变量

使用 `MINIT_UNIT_<标识>_<字段>` 定义一个或多个单元。例如，以下 Dockerfile 片段定义两个后台进程副本。

```dockerfile
ENV MINIT_UNIT_WORKER_COMMAND="/app/worker --queue mail" \
    MINIT_UNIT_WORKER_NAME=worker \
    MINIT_UNIT_WORKER_GROUP=backend \
    MINIT_UNIT_WORKER_COUNT=2 \
    MINIT_UNIT_WORKER_ENV="REGION=cn;LOG_LEVEL=info"
```

带 `_COMMAND` 的变量会触发单元加载，默认类型为 `daemon`，默认名称为 `env-` 加小写标识，如 `env-worker`。定义渲染单元时，同时设置 `_KIND=render` 和 `_FILES`。

| 适用范围 | 字段后缀 | 格式 |
| --- | --- | --- |
| 所有单元 | `KIND`、`NAME`、`GROUP`、`COUNT`、`ORDER`、`CRITICAL` | 对应同名小写 YAML 字段 |
| 命令单元 | `COMMAND`、`DIR`、`SHELL`、`CHARSET` | 未设 `SHELL` 时按引号和空白拆分 `COMMAND`，设置后保留整段脚本 |
| 命令单元 | `ENV`、`SUCCESS_CODES` | 分别使用 `KEY=value;KEY2=value2` 和 `0,1` |
| `render` | `FILES`、`RAW` | 多条文件规则用分号分隔 |
| `once` | `BLOCKING` | 设为 `false` 在后台执行 |
| `cron` | `CRON`、`IMMEDIATE` | 调度表达式、是否立即执行 |

### 命令行参数

传给 minit 的命令会创建名为 `arg-main` 的 `daemon` 单元。例如，镜像中只有一个常驻服务时，可以直接使用 Docker 的 `CMD`。

```dockerfile
ENTRYPOINT ["/minit"]
CMD ["redis-server", "/etc/redis.conf"]
```

要将命令作为 `once` 执行，使用 `--once --`。下面的命令忽略文件配置，假定没有通过环境变量定义其他单元。

```sh
MINIT_UNIT_DIR=none MINIT_QUICK_EXIT=true /minit --once -- echo hello
```

命令行单元默认 `critical: false`。如果初始化失败必须返回非零状态，请用 YAML 或环境变量定义关键单元。

## 任务配置

### 启动顺序

1. minit 完成系统设置，加载、校验并筛选单元，然后展开副本。
2. 按 `order` 从小到大依次处理 `render` 和 `once`，默认值为 `0`。数值相同时先执行 `render`，再执行 `once`。例如，`order: -1` 的 `once` 会先于默认顺序的 `render` 执行。
3. 初始化阶段结束后，并发启动所有 `daemon` 和 `cron`。它们之间没有就绪检查或依赖等待，不能用 `order` 保证某个服务已可用。

同类型、同顺序的初始化任务按加载顺序处理。环境变量单元按标识的字典序加载，有先后依赖时请显式指定不同的 `order`。

### 模板渲染

`render` 必须提供 `files`。模板使用 Go `text/template` 语法，通过 `{{.Env.PORT}}` 读取变量。缺失的环境变量会渲染为空字符串。

```yaml
kind: render
name: app-config
raw: true
files:
  - /opt/app/*.conf
  - /templates/app.ini:/etc/app/app.ini
  - /templates/sites:/etc/app/sites
  - /templates/extra:*.conf:/etc/app/extra
```

| 规则 | 行为 |
| --- | --- |
| `文件或通配符` | 原地覆盖匹配的文件。需要重复渲染时，建议保留独立的源模板 |
| `源文件:目标文件` | 渲染到指定文件，自动创建目标目录 |
| `源目录:目标目录` | 只渲染该目录下的普通文件，跳过子目录 |
| `源目录:匹配模式:目标目录` | 按模式选择源文件，保留匹配文件的相对路径 |

默认会移除空行、行尾空白和末尾换行。需要保留原始排版时设置 `raw: true`。通配符没有匹配项时不会报错，必需的配置文件建议用明确的源文件和目标文件路径。

模板支持字符串处理、类型转换、计算、读取文件、解析域名和提取主机名序号等操作。完整列表见 [模板函数](internal/mtmpl/funcs.go)。

### 命令、Shell 和环境变量

`once`、`daemon` 和 `cron` 都需要非空的 `command` 数组。默认第一个元素是程序名，其余元素是参数。minit 展开 `$VAR` 和 `${VAR}`，管道、重定向和条件语句需要显式指定 Shell。

```yaml
kind: once
name: prepare
dir: /tmp
env:
  APP_NAME: demo
  MINIT_ENV_LABEL: '{{stringsToUpper .Env.APP_NAME}}'
  HTTP_PROXY-: ""
shell: /bin/sh -eu
command:
  - mkdir -p "$APP_NAME"
  - echo "$LABEL" > "$APP_NAME/label"
```

- `dir` 指定已有的工作目录。指定 `shell` 后，minit 将 `command` 各项用换行连接，作为脚本传入 Shell 的标准输入。
- `env` 可新增或覆盖继承的环境变量。程序和 Shell 都按合并后的 `PATH` 查找，请使用绝对目录。键名末尾加 `-` 可以删除变量，例如 `HTTP_PROXY-` 删除 `HTTP_PROXY`。
- 以 `MINIT_ENV_` 开头的变量会在合并环境后进行模板渲染，并去掉前缀。上例中的子进程收到 `LABEL=DEMO`。minit 先渲染通过 `.Env.KEY`、`$.Env.KEY` 或 `index .Env "KEY"` 静态引用的变量，变量引用自身时读取原值，未设置时读为空字符串，因此可用 `{{or .Env.X "fallback"}}` 设置默认值。多个变量之间存在循环依赖时会报错。动态键无法用于声明依赖。

### 一次性任务和常驻进程

`once` 默认阻塞后续启动步骤。设置 `blocking: false` 后，minit 会在后台启动命令并立即继续。后台任务仍受停机流程管理，设置 `critical: true` 后失败会触发整体停机。数据库迁移等必需步骤应保留默认阻塞行为，并设置 `critical: true`。

`daemon` 应以前台模式运行。只要 minit 仍在运行且没有触发关键错误，进程退出后就会在 5 秒后重新启动。只需执行一次的命令请使用 `once`。

### 定时任务

`cron` 支持标准五字段表达式（分、时、日、月、星期）和 `@every 10s`、`@daily` 等写法。启动时会校验表达式。

```yaml
kind: cron
name: backup
cron: "$BACKUP_SCHEDULE"
immediate: true
command: ["/app/backup.sh"]
```

将容器环境变量 `BACKUP_SCHEDULE` 设为 `0 2 * * *`，任务就会每天凌晨两点执行。`cron` 字段在加载时读取 minit 自身的环境变量，不能引用单元的 `env`。

`immediate: true` 会先执行一次命令，等它结束后再启动定时调度。后续定时执行允许重叠，需要互斥时请在任务中加锁。

## 进程管理

### 按名称、分组或类型筛选

用 `group` 给单元分组，默认组名为 `default`。`MINIT_ENABLE` 和 `MINIT_DISABLE` 接受逗号分隔的名称、`@组名` 或 `&类型`。同一列表中命中任一项即可。

| 示例 | 效果 |
| --- | --- |
| `MINIT_ENABLE=web,worker` | 只运行名为 web 和 worker 的单元 |
| `MINIT_ENABLE=@backend,&render` | 运行 backend 组以及所有渲染单元 |
| `MINIT_DISABLE=&cron` | 跳过全部定时任务 |

两者同时设置时，先按启用列表筛选，再剔除禁用列表中的单元。筛选也作用于初始化任务，请保留所需的 `render` 和 `once` 单元。在 Shell 中传递含 `&` 的值时请加引号。

### 多副本

`count` 大于 1 时，minit 为每个副本添加从 1 开始的编号。筛选发生在展开副本之前，应使用原始单元名。

```yaml
kind: daemon
name: worker
group: backend
count: 3
command: ["/app/worker", "--id", "$MINIT_UNIT_SUB_ID"]
```

上例启动 `worker-1`、`worker-2`、`worker-3`。每个单元都会收到 `MINIT_UNIT_NAME`（实际名称）和 `MINIT_UNIT_SUB_ID`（编号）。单副本保留原名，编号为 `1`。显式设置的 `count` 必须在 1 到 65535 之间。生成的副本名与其他单元重名会中止启动。

### 失败处理

默认情况下，任务执行失败会记录错误。初始化流程会继续，常驻进程会重启，定时任务会等待下次调度。配置加载或启动校验失败（例如单元重名、缺少必需的命令、Cron 表达式无效）会直接中止启动。

- 设为 `critical: true` 后，渲染或阻塞式初始化失败会中止启动，后台初始化、常驻进程或定时任务失败会触发整体停机。
- 命令默认只将退出码 `0` 视为成功。`success_codes` 的非空列表会替换默认值。如要保留 `0`，请显式列出。可用值为 0 到 255，另可用 `-1` 表示进程被信号终止。无效的布尔值和数字会导致配置加载失败。

例如，`grep` 没有匹配结果时返回 `1`。如果允许没有匹配结果，但希望读取文件出错时停止启动，可以这样配置。

```yaml
kind: once
name: check-features
critical: true
success_codes: [0, 1]
command: ["grep", "^feature=", "/etc/app.conf"]
```

### 快速退出与停机

- **仅执行初始化**。默认情况下，即使没有 `daemon` 或 `cron`，minit 也会持续运行。设置 `MINIT_QUICK_EXIT=true` 后，如果筛选后没有这两类任务，初始化结束即退出。用于 Kubernetes initContainer 时，应让必需的 `once` 保持阻塞并设置 `critical: true`。快速退出会等待所有后台 `once` 完成，不会为 WebDAV 或 pprof 保持运行。
- **停止容器**。minit 在初始化之前就监听 `SIGINT` 和 `SIGTERM`。如果初始化尚未完成（包括仍在运行的后台 `once`），收到信号后会以状态码 1 退出。收到信号后停止启动新任务，并立即将信号转发到 Linux 受管进程组，包括组长已经退出的进程组。关键任务失败时发送 `SIGTERM`。3 秒后仍未退出的受管进程组会收到 `SIGKILL`，随后最多再等 3 秒收尾。
- **僵尸进程回收**。仅在 Linux 上且 minit 为 PID 1 时启用。minit 监听 `SIGCHLD`，也会定期检查 `/proc`。

## 日志

默认将子进程的标准输出和标准错误分别转发到容器的 stdout 和 stderr。设置 `MINIT_LOG_DIR=/var/log/minit` 后，同时按单元写入文件。例如，`worker-1` 的日志为 `worker-1.out.log` 和 `worker-1.err.log`，minit 自身的日志为 `minit.out.log` 和 `minit.err.log`。

- 每个输出流独立轮转，默认超过 128 MiB 后轮转，保留最近 5 个归档文件，编号 1 最新。首次轮转前会按修改时间整理旧版归档，时间相同的文件保留原顺序。创建日志目录失败会中止启动，运行时文件写入失败仍会尝试输出到控制台。`MINIT_LOG_DIR` 留空或设为 `none` 可关闭文件日志。
- 写入阻塞超过 500 毫秒时，minit 为每个输出目标暂存最多 256 KiB 的后续日志，恢复后按顺序补写。超出容量的日志和进程退出时尚未写完的内容可能丢失。
- 对输出中文旧编码日志的命令，可设置 `charset: gbk` 或 `charset: gb18030`，将标准输出和标准错误转换为 UTF-8。默认不转码。

## 系统设置

以下设置仅在 Linux 生效，按需启用。提高资源上限或写入内核参数可能需要额外权限。部分参数会影响宿主机，请先确认作用范围。读取或写入所需的系统文件失败会中止启动。

| 环境变量 | 示例值 | 作用 |
| --- | --- | --- |
| `MINIT_RLIMIT_NOFILE` | `65535:65535` | 设置打开文件数的软限制和硬限制，子进程继承 |
| `MINIT_SYSCTL` | `vm.max_map_count=262144,vm.swappiness=60` | 按逗号分隔，将各项写入 `/proc/sys` 下的对应文件 |
| `MINIT_THP` | `madvise` | 设置透明大页，可选 `always`、`madvise`、`never`。需要能读写 `/sys/kernel/mm/transparent_hugepage/enabled` |

`MINIT_RLIMIT_<资源名>` 支持单值或 `软限制:硬限制`。单值同时设置两项，`unlimited` 表示无限制，`-` 表示保留原值。例如，`MINIT_RLIMIT_NOFILE=1024:-` 只调整软限制。

支持的资源名有 `AS`、`CORE`、`CPU`、`DATA`、`FSIZE`、`LOCKS`、`MEMLOCK`、`MSGQUEUE`、`NICE`、`NOFILE`、`NPROC`、`RTPRIO`、`SIGPENDING`、`STACK`。

## 调试与文件传输

| 功能 | 配置 | 说明 |
| --- | --- | --- |
| WebDAV 文件服务 | `MINIT_WEBDAV_ROOT=/srv/debug` | 提供对指定目录的读写访问。目录不存在时会尝试创建 |
| WebDAV 端口 | `MINIT_WEBDAV_PORT` | 默认 `7486` |
| WebDAV 认证 | `MINIT_WEBDAV_USERNAME`、`MINIT_WEBDAV_PASSWORD` | 同时设置两项以启用 HTTP Basic 认证。只设置一项会中止启动 |
| Go 性能分析 | `MINIT_PPROF_PORT` | 设置端口后可通过 `/debug/pprof/` 分析 minit 自身的 CPU、内存和 goroutine |
| 启动说明 | `/etc/banner.minit.txt` | 启动时将文件内容逐行写入日志 |

WebDAV 和 pprof 默认关闭。开启后会监听所有网络接口，WebDAV 默认无需认证，pprof 没有内置认证。请限制端口的访问范围，避免直接暴露到公网。

## 版本与构建

根目录的 `VERSION` 是唯一版本源。版本格式为 `major.minor.patch`，每段为 0 到 65534 的十进制整数。请勿手改 `main.go` 的 `AppVersion`。

```sh
./scripts/version.py get         # 打印当前版本
./scripts/version.py check       # 只检查一致性
./scripts/version.py sync        # 手改 VERSION 后同步，不递增
./scripts/version.py bump-patch  # 递增补丁版本
./scripts/version.py bump-minor  # 递增次版本，补丁版本归零
./scripts/version.py bump-major  # 递增主版本，次版本和补丁版本归零
./scripts/build.py               # 检查版本并构建到仓库根目录的 minit
```

构建脚本默认禁用 CGO。用 `-o` 指定输出路径，`--no-check` 可跳过一致性检查，仍会校验并使用 `VERSION`。Docker 构建使用同一脚本。

### 发布新版本

用 `./scripts/version.py bump-patch`、`bump-minor` 或 `bump-major` 更新版本，将 `VERSION` 和 `main.go` 一起提交。当包含 `VERSION` 变更的提交推送或合并到 `main` 后，GitHub Actions 会先运行测试，再构建 `minit-linux-amd64`、`minit-linux-arm64` 并生成 `SHA256SUMS`。工作流会为该提交创建 `v<版本号>` 标签和 [GitHub Release](https://github.com/iuxt/minit/releases)，无需手动打标签。提交拉取请求时不会发布。

## 许可证

Copyright © 2022 GUO YANKE，采用 [MIT 许可证](LICENSE)。
