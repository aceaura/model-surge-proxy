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

## 许可与来源

本仓库采用 GPL-3.0，见 [LICENSE](LICENSE)。Mihomo 的原始许可保存在 `backend/kernel/LICENSE.mihomo`，基线版本、commit、裁剪与本地改动记录见 `backend/kernel/UPSTREAM.md`。升级通过 `backend/tools/mihomo-import` 和供应商分支流程完成。
