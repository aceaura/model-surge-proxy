# Fused Mihomo upstream

This tree is a deep source fusion, not an external Go module or subprocess.
The original GPL-3.0 license is preserved in LICENSE.mihomo.

## Baseline

- Tag: `v1.19.34`
- Commit: `0455d0d28c4526937380505153e65a843d8612e8`
- Imported: 2026-12-10T13:21:06Z
- Original module: `github.com/metacubex/mihomo`
- Fused module: `github.com/aceaura/model-surge-proxy/backend/kernel`
- Dependency snapshot: `UPSTREAM.go.mod` (read-only)

## Mechanical import

Run from the proxy repository root:

```sh
go run ./backend/tools/mihomo-import --tag v1.19.34 --commit 0455d0d28c4526937380505153e65a843d8612e8 --dest backend/kernel
```

The command shallow-clones the tag, verifies the exact commit, applies prune.txt,
rewrites imports with go/ast (including build-tagged and test files), merges all
requirements and replacements, computes the local package dependency closure,
and builds the result. An offline archive can be supplied with --source; that
mode deliberately bypasses git verification and must only use a pinned archive.

## Pruned paths

- `**/*_android.go` — Android-specific runtime support is unused
- `**/*_ios.go` — iOS-specific runtime support is unused
- `.github` — upstream CI and issue metadata are not runtime source
- `.gitignore` — proxy repository owns ignore rules
- `.golangci.yaml` — upstream lint configuration is unused
- `Dockerfile` — proxy has its own container build
- `Makefile` — upstream executable build is unused
- `Meta.png` — upstream branding is unused
- `README.md` — proxy documents provenance in kernel/UPSTREAM.md
- `rules` — all complex routing rules and rule providers are forbidden; config retains only a local MATCH,REJECT implementation
- `android_tz.go` — Android-only time zone support
- `check_amd64.sh` — upstream release helper is unused
- `component/ebpf` — eBPF integration is forbidden
- `component/process` — process rules and platform process lookup are unused
- `component/updater` — external UI and core self-update are unused
- `dns/server.go` — built-in DNS server is forbidden; resolver code remains
- `docker` — proxy has its own container build
- `docs` — upstream documentation is not part of the fused runtime
- `flake.lock` — Nix packaging is unused
- `flake.nix` — Nix packaging is unused
- `hub/hub.go` — controller registration imports hub/route
- `hub/route` — external REST controller is replaced by proxy admin API
- `listener/anytls` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/hysteria2_realm` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/inbound/redir.go` — parser for pruned redir inbound
- `listener/inbound/tproxy.go` — parser for pruned tproxy inbound
- `listener/inbound/tun.go` — parser for pruned TUN inbound
- `listener/inbound/tunnel.go` — parser for pruned tunnel inbound
- `listener/jls` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/mieru` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/redir` — transparent redirect inbound is forbidden
- `listener/shadowquic` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/shadowsocks` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/shadowtls` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/sing_hysteria2` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/sing_shadowsocks` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/sing_tun` — TUN and gVisor stack are forbidden
- `listener/sing_vless` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/sing_vmess` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/snell` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/sudoku` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/tlsmirror` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/tproxy` — transparent proxy inbound and iptables integration are forbidden
- `listener/trojan` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/trusttunnel` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/tuic` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/tun` — legacy TUN inbound is forbidden
- `listener/tunnel` — generic port tunnel inbound is forbidden
- `main.go` — proxy embeds packages and must not import Mihomo's executable entry point
- `test` — upstream integration harness is replaced by proxy integration tests

## Local changes

Local fixes are made on main, never hidden in importer overlays. Every changed
fused file must be registered here so the vendor merge exposes upstream/local
conflicts instead of silently replacing either side.

| File | Reason | Upstream candidate |
| --- | --- | --- |
| `adapter/outbound/http.go` | Preserve response bytes buffered during the outbound HTTP handshake | Contribute upstream |
| `adapter/outbound/socks5.go` | Honor cancellation and preserve buffered bytes during outbound setup | Contribute upstream |
| `adapter/outboundgroup/groupbase.go`, `parser.go`, `selector.go` | Provider version refresh and REJECT-first/empty-fallback fail-closed selection | Proxy-specific safety policy |
| `adapter/provider/override_expr.go` | Go 1.25 printf-vet compatibility | Contribute upstream |
| `common/structure/structure.go` | Go 1.25 printf-vet compatibility | Contribute upstream |
| `component/profile/cachefile/cache.go` | Nil-safe, repeatable embedded cache close/reopen lifecycle | Contribute upstream |
| `component/resource/fetcher.go` | Suppress provider callbacks after cancellation during shutdown | Contribute upstream |
| `component/trie/ipcidr_trie.go` | Go 1.25 printf-vet compatibility | Contribute upstream |
| `config/config.go` | Reject pruned rules, rule providers, GeoIP/GeoSite, fake-IP rules, global inbound, TUN, controller/UI and DNS listener configuration explicitly | Proxy-specific pruning boundary |
| `config/match_rule.go` | Minimal local MATCH rule used only by the mandatory MATCH,REJECT route | Proxy-specific replacement for pruned `rules` tree |
| `hub/executor/executor.go` | External-controller-free apply path; close stale providers and process cache on replacement/shutdown | Embedded lifecycle changes; provider cleanup may be upstreamed |
| `listener/http/proxy.go` | Return 407 plus Proxy-Authenticate for all HTTP proxy authentication failures | Contribute upstream |
| `listener/listener.go`, `listener/parse.go` | Retain unchanged named listeners and restrict/reconcile embedded listener lifecycle safely | Proxy-specific embedded lifecycle |
| `log/log.go`, `log/sing.go` | Process-wide redaction and Go 1.25 printf-vet compatibility | Redaction is proxy-specific; formatting may be upstreamed |
| `transport/vless/vision/conn.go` | Go 1.25 printf-vet compatibility | Contribute upstream |
| `tunnel/statistic/tracker.go`, `tunnel/statistic/egress_usage.go` (new) | Per-egress traffic/connection counters keyed by inbound name, drained by the usage sampler | Proxy-specific metering |

## Vendor-branch upgrade workflow

1. Start from the clean vendor/mihomo branch and run the importer with the new
   tag and full expected commit. Commit only this mechanical output there.
2. Return to main and merge vendor/mihomo with the normal three-way git merge.
   Do not delete and recreate kernel on main.
3. Resolve every conflict deliberately. Keep proxy safety patches, update their
   entries in this table, and never silence a conflict by taking a whole side.
4. Run CGO_ENABLED=0 go build ./kernel/... and go test ./kernel/... from backend.
   Compare every replace in UPSTREAM.go.mod with backend/go.mod.
5. For an upgrade drill, use an adjacent tag on a disposable branch, repeat the
   merge, confirm each local-change file conflicts when upstream touched it,
   then run the same build and tests. Do not commit hand edits to vendor/mihomo.

The maintainer performing the upgrade runs the git commands; the importer never
creates branches, commits, merges, or pushes.

## Upgrade drill evidence

On 2026-12-10 the adjacent-version drill used v1.19.33 as the older baseline and
v1.19.34 as the upgrade. Commit `2cde65a` recorded the v1.19.33 mechanical
import, `a949233` replayed the local implementation on that ancestry, and
`87b0f5b` recorded the v1.19.34 mechanical vendor upgrade. The normal three-way
merge was committed as `3b8b513` on the disposable
`drill/main-mihomo-adjacent-upgrade` branch.

The normal three-way merge produced three real conflicts: `backend/go.mod`,
`kernel/UPSTREAM.md`, and `kernel/constant/version.go`. Resolution accepted the
new dependency and build metadata while preserving the complete local-change
registry and proxy safety policy. The upstream v1.19.34 outbound HTTP file already
contained the buffered-handshake fix, so it merged cleanly without overwriting
that local change. After resolution, `CGO_ENABLED=0 go build ./...` and
`CGO_ENABLED=0 go test -p=1 ./kernel/...` both passed from `backend` with the
host HTTP proxy variables cleared. Without that environment cleanup, the Sudoku
local HTTPMask test was incorrectly routed through the host proxy and returned
502; the isolated package and then the full kernel suite passed after correction.
The initial v1.19.34 vendor import is commit `abed4e7` on `vendor/mihomo`. Drill
branches are evidence only and are not release branches.
