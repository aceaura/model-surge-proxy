# model-surge-proxy

ModelSurge 的独立订阅出口代理服务。

- 导入 Clash YAML、Base64 URI 列表或明文 URI 列表订阅，支持自动更新、节点筛选与并发测速。
- 每个启用的出口提供独立、强制认证的 `mixed` 入站，同一端口接受 HTTP（含 CONNECT）与 SOCKS5（含 socks5h）。
- Mihomo v1.19.34 源码融合在 `backend/kernel/` 并在本进程运行，不下载或启动外部 Mihomo 二进制。
- model-surge-upstream 或其他客户端可通过 `http://` / `socks5h://` 使用出口。

## 运行

后端模块位于 `backend/`，管理端口默认为 `12354`，出口端口默认为 `17890-17999`。启动必须提供 `MSP_PG_DSN` 与 `MSP_ADMIN_KEY`。完整配置、路由和示例见 [docs/api.md](docs/api.md)。

```sh
cd backend
CGO_ENABLED=0 go build -o model-surge-proxy-backend ./cmd/server
```

也可在仓库根使用 `docker compose up --build`；compose 要求显式设置 `MSP_PG_DSN` 和 `MSP_ADMIN_KEY`，并加入已存在的外部网络 `model-surge`。

## Web 管理端

`frontend/` 的 Flutter 管理客户端同时支持 Windows 桌面与 Web。后端镜像构建时自动编译 Web 产物并内嵌，启动后浏览器访问 `http://<主机>:12354/` 即可使用，与 `/admin` API 同域、无需跨域配置。

- **同域登录**：`MSP_ADMIN_KEY` 即启动时写死的密钥，地址又同源已知，按"两者齐备跳过登录"规则，浏览器打开页面**直接进入主界面，无登录页**。注意 `/env.js` 会向任何能打开页面的人返回管理密钥——能访问页面即获得管理权限，仅限内网受信环境。
- **独立静态站**：在 `frontend/` 执行 `flutter build web --release --pwa-strategy=none`，将 `build/web/` 整目录发布到任意静态服务器（配置 SPA 回退到 `index.html`，并给 `env.js` 配 `Cache-Control: no-store` 防止密钥被缓存）；后端需设置 `MSP_CORS_ORIGINS=https://管理端域名`（逗号分隔白名单，默认关闭），详见 [docs/api.md](docs/api.md)。
- **启动 env 预置**：静态服务器启动时可由环境变量生成 `env.js`（`window.MSP_CONFIG = { serverUrl: "http://后端地址", adminKey: "管理密钥" }`）。地址未写死则登录页需填地址（同源可留空），密钥未写死则需填密钥，两者都写死则跳过登录界面；写死的字段不在登录页显示。
- **手填登录**：默认密钥仅内存保存，关闭或刷新页面需重新输入；勾选"记住我"才会写入浏览器 localStorage（明文，公共设备勿用）。Windows 桌面端行为不变：首次填写服务地址与密钥后始终本机持久化。
- **安全**：公网发布请使用 HTTPS；同域部署下管理面与 API 同端口暴露，建议仅内网使用或前置反代加访问控制。

Windows 桌面端构建：`cd frontend && flutter build windows --release`。

桌面端同样支持启动 env 预置：进程环境变量 `MSP_SERVER_URL` / `MSP_ADMIN_KEY` 与 Web 的 `env.js` 遵循同一矩阵（写死字段免填隐藏、两者齐备跳过登录、覆盖持久化对应字段）。未设置时行为不变。Windows 下可用启动脚本预置：

```bat
set MSP_SERVER_URL=http://127.0.0.1:12354
set MSP_ADMIN_KEY=sk-...
start "" msp_admin.exe
```

## 许可与来源

本仓库采用 GPL-3.0，见 [LICENSE](LICENSE)。Mihomo 的原始许可保存在 `backend/kernel/LICENSE.mihomo`，基线版本、commit、裁剪与本地改动记录见 `backend/kernel/UPSTREAM.md`。升级通过 `backend/tools/mihomo-import` 和供应商分支流程完成。
