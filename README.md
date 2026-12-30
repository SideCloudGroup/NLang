# NLang · 缩写词典

NLang 可以查一个缩写，也可以把一串连写的缩写拆开。录入 `n（你）`、`sbs（是不是）` 和 `nlk（奶龙king）` 后，搜索 `nsbsnlk` 就能读出 **你 / 是不是 / 奶龙king**。一个缩写可以有多个释义，一段输入也可以有多种完整拆法。

![NLang 查询 nsbsnlk 时展示三段缩写和各自的释义](docs/search.png)

## 用 Docker Compose 启动

克隆仓库，在项目根目录创建 `.env`。用两组独立的随机密码替换下面的占位符。管理员密码接受 12 至 72 个 UTF-8 字节。

```dotenv
POSTGRES_PASSWORD=<数据库密码>
NLANG_ADMIN_PASSWORD=<首次启动的管理员密码>
```

```sh
docker compose up -d --build
docker compose ps
```

打开 [查询页](http://localhost:13792/)，或到 [管理后台](http://localhost:13792/admin/) 用 `admin` 登录。新词库从空库开始，可在后台依次录入上面的三个词条并试查。数据保存在 Compose 的 `nlang-db` 卷中。

## 嵌入其他网站

可将独立检索小组件嵌入其他网站。将下面的 `src` 替换为 NLang 服务可公开访问的地址：

```html
<iframe
  src="https://your-nlang-host/widget/"
  title="NLang 缩写检索"
  width="100%"
  height="420"
  style="border: 0"
  loading="lazy"
></iframe>
```

小组件在 iframe 内向 NLang 自身 API 发起查询，不需要在宿主网站配置跨域请求。部署时请确保 iframe 地址可由访客访问。

首次启动会执行数据库迁移。管理员表为空时，服务用 `NLANG_ADMIN_PASSWORD` 创建 `admin`。建号后可从 `.env` 移除该变量，已有管理员的登录和服务重启均使用数据库中的密码。在 HTTPS 入口后部署时，设置 `NLANG_COOKIE_SECURE=true` 并重新创建应用容器。浏览器会话使用 HttpOnly Cookie，有效期 24 小时。

后台的「管理员管理」对所有管理员开放。每位管理员都可以添加或删除账号，系统至少保留一个管理员。每个人可在后台修改自己的密码。删除账号或修改密码会撤销该账号的浏览器会话和 API 令牌。

忘记密码时，可从维护终端用一次性容器重置已有账号。以下 Bash 命令读取隐藏输入，并把新密码传给本次重置进程。将末尾的 `admin` 换成要重置的用户名。

```bash
read -rsp '新密码: ' NLANG_ADMIN_PASSWORD && echo
export NLANG_ADMIN_PASSWORD
docker compose run --rm --no-deps -e NLANG_ADMIN_PASSWORD nlang reset-password admin
unset NLANG_ADMIN_PASSWORD
```

Go 进程在 `8080` 端口提供静态页面、HTTP API 和 MCP。Compose 默认把它映射到宿主机的 `13792`。`GET /healthz` 检查进程，`GET /readyz` 同时检查数据库连接。数据库不可用时，就绪检查返回 HTTP 503。

## 加词时发现短词

录入 `zzdxl → 这种的想了`，再录入 `zzdmb → 这真得买吧`，服务端会在保存第二条的同一事务中收录 `z → 这`。保存成功就能查到短词。网页、HTTP 新增接口与 MCP 的 `create_entry` 都走同一条写入路径，响应的 `derived` 数组给出本次新增的短词及来源。维护旧词条时可运行 `nlang derive-entry <词条ID>` 补算，重复运行会跳过已收录的短词。

当缩写由英文字母组成、释义全是汉字且两者等长时，服务端会比较不同词条中连续相同的「字母、汉字」组合。已收录的缩写与释义会自动去重。其他格式仍可照常录入。

## 组合查询

```sh
curl -sS http://localhost:13792/api/v1/dictionary/segment \
  -H 'Content-Type: application/json' \
  -d '{"text":"nsbsnlk"}'
```

录入示例词条后，一种完整拆分的 `pairs` 为

```json
[
  {"token": "n",   "values": ["你"]},
  {"token": "sbs", "values": ["是不是"]},
  {"token": "nlk", "values": ["奶龙king"]}
]
```

查询会去掉首尾空白并统一为小写。服务批量用输入的去重子串探测 PostgreSQL 的 `(abbr, value)` 唯一 B-tree 索引，再用动态规划排除无法走到末尾的切分。整串精确命中排在首位，其余候选从左往右优先尝试较长的词。查候选词和读取释义使用同一数据库快照。

单次输入最多 128 个字符，返回最多 32 种切分，每段最多展示 16 个释义。路径、释义或响应文本受到限制时，结果包含 `truncated: true`。精确查询可通过 `GET /api/v1/dictionary/lookup?abbr=n&limit=50&offset=0` 分页读取全部释义。

## MCP

将支持 **Streamable HTTP** 的客户端连接到 `http://localhost:13792/mcp`。公开工具 `lookup` 按缩写查释义，`segment` 接受 `{"text":"nsbsnlk"}` 并返回与网页相同的拆分。

要维护词库，向 `POST /api/v1/auth/token` 发送含 `username` 和 `password` 的 JSON，在客户端请求头设置 `Authorization: Bearer <data.token>`。客户端即可发现 `create_entry`、`update_entry` 和 `delete_entry`。令牌有效期 24 小时。带同一令牌调用 `POST /api/v1/auth/logout` 可以提前撤销。

## 本地开发与测试

使用 Node.js 24、Go 1.25.7 或更高版本，以及 PostgreSQL 17。先准备名为 `nlang` 的数据库和有建表权限的用户，然后在仓库根目录运行以下命令。将环境变量替换为本地实际值。

```sh
cp config.example.yaml config.yaml
export PGHOST=127.0.0.1
export PGPASSWORD='<数据库密码>'
export NLANG_ADMIN_PASSWORD='<首次启动的管理员密码>'

npm --prefix frontend ci
npm --prefix frontend test
export NLANG_TEST_POSTGRES_DSN='host=127.0.0.1 dbname=nlang user=nlang sslmode=disable'
go test -count=1 ./...

npm --prefix frontend run build
go run ./cmd/apiserver
```

本地默认地址为 `http://localhost:8080`。修改前端后重新构建静态资源并重启 Go 程序。独立部署可将最后一行改为 `go build -o nlang ./cmd/apiserver`，把二进制与 `config.yaml` 放在同一工作目录运行。其他数据库地址、用户、库名或数据库 TLS 参数可在 `config.yaml` 的 `dao.database.default.dsn` 中设置。

应用使用 gocraft 的 Gin HTTP 服务、fx 依赖注入和 GORM PostgreSQL 数据源。`app/api` 处理 HTTP 请求，`app/service` 承载词库和认证逻辑，`internal/mcp` 复用同一套词库服务。[gocraft](https://github.com/micoya/gocraft)

## CI 与发布

推送到 `main` 或推送 `v*` 标签后，GitHub Actions 在具备 Docker 的 Linux 自托管 runner 上依次执行以下步骤。

1. 运行前端测试和 Go 测试，使用独立的 PostgreSQL 17 Alpine 服务验证数据库行为与索引计划。
2. 测试全部通过后，在 Node Alpine 中生成静态前端，再由 Go Alpine 编译并嵌入资源，打包为非 root 的 Alpine 运行镜像。
3. 启动镜像和 PostgreSQL，验证健康检查、真实登录、词条录入以及 HTTP 和 MCP 的组合查询。
4. 对通过验收的 `v*` 标签，将 `linux/amd64` 和 `linux/arm64` 镜像发布到 `ghcr.io/sidecloudgroup/nlang`。
