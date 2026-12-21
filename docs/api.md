# ModelSurge Proxy 管理 API

默认管理地址为 `http://127.0.0.1:12354`。除 `/healthz` 外，所有路由都要求：

```http
Authorization: Bearer <MSP_ADMIN_KEY>
```

`Bearer` 前缀大小写不敏感。请求与响应均为 UTF-8 JSON；写请求体最大 1MB，未知字段、非法 JSON 和多个 JSON 值均返回 400。订阅完整 URL、节点凭据、出口密码和管理密钥不会出现在普通视图或日志中。

## 配置

| 环境变量 | 必填 | 默认值 |
|---|---:|---|
| `MSP_PG_DSN` | 是 | 无 |
| `MSP_ADMIN_KEY` | 是 | 无 |
| `MSP_REDIS_ADDR` | 否 | 空（禁用缓存）；Compose 未设置时默认为 `model-surge-upstream-redis:6379`，显式设空可禁用 |
| `MSP_CACHE_TTL` | 否 | `5m`（正 Go duration） |
| `MSP_LISTEN` | 否 | `:12354` |
| `MSP_DATA_DIR` | 否 | `/var/lib/msp` |
| `MSP_LOG_FILE` | 否 | 空（仅 stderr/内存环）；Compose 默认 `/var/log/msp/backend.log`，显式设空可关闭落盘 |
| `MSP_EGRESS_BIND` | 否 | `0.0.0.0`（必须为 IP） |
| `MSP_EGRESS_PORT_MIN` / `MAX` | 否 | `17890` / `17999` |
| `MSP_TEST_URL` | 否 | `https://www.gstatic.com/generate_204` |
| `MSP_CORS_ORIGINS` | 否 | 空（关闭跨域）；逗号分隔的 http(s) origin 白名单，如 `https://admin.example.com` |

配置 Redis 后，订阅、出口和服务设置的单条读取使用 `msp:` 前缀缓存，PostgreSQL 仍是数据源；写入会更新或失效对应 key，Redis 不可用时自动回源。列表与用量查询直读 PostgreSQL。

## Web 管理端与跨域

后端同端口托管 Flutter Web 管理端（`GET /` 及静态资源，未命中路径回退 `index.html`），与 `/admin` API 同域，无需跨域配置。`/admin/` 未命中路由仍返回鉴权 401 或 JSON 404，不受 SPA 回退影响。

`GET /env.js` 返回启动时写死的连接配置（`window.MSP_CONFIG`）：同域部署注入真实 `MSP_ADMIN_KEY`（地址留空表示同源），浏览器打开页面即跳过登录直接进入主界面——任何能访问该路径的人都能读到管理密钥，仅限受信网络。独立静态站自行生成该文件：地址（`serverUrl`）或密钥（`adminKey`）未写死时登录页要求手填对应字段，两者都写死则跳过登录界面。

仅当管理端部署在**独立静态站**（不同源）时才需要 `MSP_CORS_ORIGINS`：命中白名单的 `Origin` 才返回 `Access-Control-Allow-Origin` 与 `Vary: Origin`；预检 `OPTIONS` 直接 204 且不要求鉴权，放行 `Authorization, Content-Type` 头与 GET/POST/PUT/DELETE 方法。白名单外的来源不返回任何 CORS 头，浏览器会自行拦截。origin 必须精确匹配 `scheme://host[:port]`，不允许路径、查询或用户信息。

收到 SIGINT/SIGTERM 后立即停止调度新的订阅同步，管理 HTTP 服务停止接收新请求，并在总计 10 秒的退出宽限内等待进行中的管理请求与同步结束，随后关闭出口监听、内核和数据库连接。

## 健康与内核

### `GET /healthz`

无需鉴权。内核 `ready` 时返回 200；`disabled`、`starting` 或 `error` 返回 503。没有启用出口时 `disabled` 是正常状态。

```json
{"state":"ready","version":"1.19.34","started_at":"2026-12-10T12:00:00Z","egress_count":2,"listening_count":2}
```

### `GET /admin/kernel/status`

返回同一状态结构；`last_error` 已脱敏。

## 订阅

订阅字段：`name`（唯一，最多 64 字符）、`url`（HTTP/HTTPS）、`auto_update`、`interval_minutes`（30–10080，创建时 0 表示 1440）。创建会立即拉取；即使拉取失败，记录也保留并带 `last_error`。拉取直连、不使用环境代理，30 秒超时、10MB 上限，UA 为 `mihomo/1.19.34`。支持 Clash YAML、Base64（标准/URL 安全，可有或无填充）URI 列表和明文 URI 列表。

| 方法 | 路径 | 成功响应 |
|---|---|---|
| GET | `/admin/subscriptions` | 200 `{"subscriptions":[...]}` |
| POST | `/admin/subscriptions` | 201 `{"subscription":{...}}` |
| GET | `/admin/subscriptions/{id}` | 200 `{"subscription":{...}}` |
| PUT | `/admin/subscriptions/{id}` | 200；`url: null` 或省略保留原 URL |
| DELETE | `/admin/subscriptions/{id}` | 204；仍被出口引用时 409 `in_use` |
| POST | `/admin/subscriptions/{id}/refresh` | 200；立即刷新 |

创建/更新示例：

```json
{"name":"primary","url":"https://subscriptions.example/path?token=secret","auto_update":true,"interval_minutes":1440}
```

视图只含 `has_url` 与 `url_host`，不含 `url`：

```json
{"subscription":{"id":"sub_0123456789abcdef","name":"primary","has_url":true,"url_host":"subscriptions.example","auto_update":true,"interval_minutes":1440,"node_count":3,"created_at":"2026-12-10T12:00:00Z","updated_at":"2026-12-10T12:00:00Z"}}
```

刷新失败保留上一次成功的 provider 文件和节点列表。删除时的 `refs` 是引用它的出口名称列表。

## 节点

### `GET /admin/subscriptions/{id}/nodes?q=hk&type=ss`

`q` 为不区分大小写的名称子串，`type` 为不区分大小写的精确类型。返回：

```json
{"nodes":[{"name":"香港 01","type":"ss","alive":true,"latency_ms":85,"timeout":false,"added":true,"egress_id":"egr_0123456789abcdef","egress_ids":["egr_0123456789abcdef"]}]}
```

### `POST /admin/subscriptions/{id}/delay`

```json
{"names":["香港 01","香港 02"]}
```

空 `names` 测全部节点。最多 16 个并发，单节点 5 秒超时。结果为按节点名索引的映射：

```json
{"results":{"香港 01":{"latency_ms":85,"timeout":false},"香港 02":{"timeout":true,"error":"probe timeout"}}}
```

最近结果仅缓存于内存；刷新订阅会清除已消失节点的结果。

## 出口

出口字段：`name`（唯一）、`subscription_id`、`node_name`、`username`、`password`、`enabled`。用户名和密码均为 8–128 个 URL 安全字符（`A-Z a-z 0-9 . _ ~ -`）。创建时两者都省略会生成 `msp_<8hex>` 用户名和 32 字节随机数的 base64url 密码。监听端口在配置区间内事务性分配最小空闲端口，不可修改。同一节点可建立多个出口。

| 方法 | 路径 | 成功响应 |
|---|---|---|
| GET | `/admin/egresses` | 200 `{"egresses":[...]}` |
| POST | `/admin/egresses` | 201 `{"egress":{...}}` |
| GET | `/admin/egresses/{id}` | 200 `{"egress":{...}}` |
| PUT | `/admin/egresses/{id}` | 200；`password: null` 或省略保留原密码 |
| DELETE | `/admin/egresses/{id}` | 204 |
| POST | `/admin/egresses/{id}/test` | 200，HTTP 与 socks5h 分别探测 |
| GET | `/admin/egresses/{id}/endpoint?reveal=true` | 200，显式揭示凭据 |

创建示例：

```json
{"name":"upstream-a","subscription_id":"sub_0123456789abcdef","node_name":"香港 01","enabled":true}
```

普通视图不含 `password`，只有 `has_password`。`status` 为 `disabled`、`kernel_unavailable`、`node_missing`、`untested`、`test_failed` 或 `ready`。仅切换节点不会重建监听；凭据修改和停用会立即全量应用，使旧凭据或端口失效。每个入站都强制认证并只路由到所选节点，兜底规则为 `MATCH,REJECT`，不会直连。

测试响应：

```json
{"at":"2026-12-10T12:01:00Z","http":{"ok":true,"latency_ms":90},"socks5":{"ok":false,"latency_ms":5000,"error":"probe timeout"}}
```

接入地址：

```json
{"http_url":"http://msp_01234567:********@proxy.example:17890","socks5_url":"socks5h://msp_01234567:********@proxy.example:17890"}
```

只有 `reveal=true` 会返回真实密码。`advertise_host` 为空时使用 `127.0.0.1`；供其他机器或容器使用前应设置该值。

### `POST /admin/egresses/reassign-ports`

把全部现存出口按已保存的端口范围重新分配并重建监听，旧接入地址立即失效；内核应用失败时数据库与内存态一并回滚。候选端口排除所有现存占用，因此同段重排可能报空闲不足，迁移到新区间为预期用法。

```json
{"reassigned":3}
```

### `POST /admin/egresses/{id}/check`

测试页按需探测，经该出口发出请求。`kind=site|speed` 时 `url` 必填（绝对 http/https，任意目的地属管理员经自有出口测试的预期用途），`max_bytes` 可选（默认 site 256 KB / speed 10 MB，上限 64 MB），返回 `{ok,status_code,latency_ms,bytes,duration_ms,speed_bps,error}`；`kind=geo` 经出口查询 ip-api.com，返回 `{ok,ip,country,country_code,isp,org,as,location,timezone,lat,lon,error}`。

## 日志

### `GET /admin/logs?after=0&level=warn&source=kernel&limit=200`

- `after`：只返回更大 `seq`；兼容旧参数名 `since`。
- `level`：`info` / `warn` / `error`，省略表示全部。
- `source`：通常为 `server`、`kernel`、`http`、`subscription`。
- `limit`：1–1000，默认 200。
- `next`：本页最后一条的游标；空页保留传入游标。

```json
{"entries":[{"seq":8,"at":"2026-12-10T12:02:00Z","level":"warn","source":"kernel","msg":"provider reload failed"}],"next":8}
```

日志容量为 2000 条，重启即清空，写入前统一脱敏。`/healthz` 和 `/admin/logs` 自身不写请求日志。

## 用量

按出口统计代理流量。内核在连接读写路径按入站名（即出口 ID）累计上下行字节与连接数，采样器每 30 秒将差量 UPSERT 到 `egress_usage_buckets` 分钟桶表，进程退出时最终落库。已删除出口的历史数据保留，`name` 为空。

三个路由共享查询参数：`start` / `end`（RFC3339，省略表示该侧不限；趋势仅在两者齐备时补零空桶）、`egress`（出口 ID 过滤，仅 summary 与 trend）、`subscription`（订阅 ID 过滤，限定该订阅当前名下的出口；已删除出口的历史仅出现在未过滤视图）。

### `GET /admin/usage/summary`

```json
{"upload_bytes":231,"download_bytes":2178515,"total_bytes":2178746,"connections":3,"active_egresses":1}
```

### `GET /admin/usage/trend?granularity=hour`

`granularity` 为 `hour` 或 `day`；省略时按跨度自动（≤24 小时用 `hour`，否则 `day`）。

```json
{"granularity":"hour","buckets":[{"bucket":"2026-12-11T13:00:00Z","upload_bytes":231,"download_bytes":2178515,"connections":3}]}
```

### `GET /admin/usage/egresses`

按总流量降序。

```json
{"egresses":[{"key":"egr_666b6ffe48f249a8","name":"e2e-egress","upload_bytes":231,"download_bytes":2178515,"total_bytes":2178746,"connections":3}]}
```

### `GET /admin/usage/subscriptions`

按订阅分组（经出口外键关联），供用量页「订阅统计」页签。仅现存出口可归属订阅，已删除出口的流量不计入任何分组。

```json
{"subscriptions":[{"key":"sub_ba9e8d60bd44dd7f","name":"demo","upload_bytes":231,"download_bytes":2178515,"total_bytes":2178746,"connections":3}]}
```

## 设置

### `GET /admin/settings`

```json
{"advertise_host":"proxy.example","test_url":"https://www.gstatic.com/generate_204","egress_port_min":17890,"egress_port_max":17999}
```

### `PUT /admin/settings`

接受相同字段。`advertise_host` 是不带 scheme、端口或路径的主机名/IP；`test_url` 必须为绝对 HTTP/HTTPS URL。`egress_port_min` / `egress_port_max` 是新建出口的端口分配范围（1 ≤ min ≤ max ≤ 65535），只影响后续分配，不改动已有出口监听；省略（双零）时保留已存范围。`MSP_EGRESS_PORT_MIN/MAX` 环境变量提供初始默认值。

## 错误

```json
{"error":{"code":"in_use","message":"subscription is in use","status":409,"refs":["upstream-a"]}}
```

| code | HTTP | 含义 |
|---|---:|---|
| `unauthorized` | 401 | 管理密钥缺失或错误 |
| `not_found` | 404 | 资源或路由不存在 |
| `already_exists` | 409 | 名称或端口冲突 |
| `in_use` | 409 | 订阅仍被出口引用 |
| `invalid_json` | 400 | 非法、超限、含未知字段的 JSON |
| `invalid_request` | 400 | 字段非法、节点不存在或端口耗尽 |
| `invalid_config` | 400 | 内核候选配置无效，旧配置继续运行 |
| `subscription_fetch_failed` | 502 | 拉取失败；订阅记录仍保留 |
| `kernel_unavailable` | 503 | 内核未就绪或应用失败 |
| `storage_error` | 500 | 存储错误；非领域内部错误统一为 `internal error` |
