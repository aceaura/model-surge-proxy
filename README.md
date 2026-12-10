# model-surge-proxy

ModelSurge 的订阅出口代理服务。

- 管理订阅：导入、自动更新、节点列表与测速。
- 以子进程运行 Mihomo，每个启用的节点开一个带认证的 `mixed` 入站，同一端口同时接受 HTTP 代理（含 CONNECT）和 SOCKS5。
- model-surge-upstream 的账号出口可任选 `http://` 或 `socks5h://` 接入。

Mihomo 以独立二进制运行，不编入本服务（Mihomo 为 GPL-3.0）。
