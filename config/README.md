# minit 示例配置

在仓库根目录运行全部示例，按 Ctrl+C 停止。

```sh
MINIT_UNIT_DIR=./config go run .
```

- [init.yml](init.yml) 先将 [app.conf.tmpl](app.conf.tmpl) 渲染到 `config/app.conf`，再用 `grep` 检查端口值是否全为数字。检查失败时停止启动。
- [worker.yml](worker.yml) 启动两个常驻进程，每隔 10 秒打印各自的名称。
- [cron.yml](cron.yml) 启动时打印一次 UTC 时间，之后每 30 秒打印一次。

只运行初始化任务并在完成后退出，可以通过环境变量覆盖模板默认值。

```sh
APP_NAME=api APP_PORT=9000 MINIT_UNIT_DIR=./config MINIT_ENABLE=@init MINIT_QUICK_EXIT=true go run .
cat config/app.conf
```

模板路径相对于 minit 的工作目录。每次初始化都会覆盖 `config/app.conf`，请在模板中修改默认值。
