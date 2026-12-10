# Fused Mihomo upstream

This tree is a deep source fusion, not an external Go module or subprocess.
The original GPL-3.0 license is preserved in LICENSE.mihomo.

## Baseline

- Tag: `v1.19.34`
- Commit: `0455d0d28c4526937380505153e65a843d8612e8`
- Imported: 2026-12-10T15:04:54Z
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
- `go.mod` — dependencies are merged into backend/go.mod; UPSTREAM.go.mod is the read-only snapshot
- `go.sum` — checksums are regenerated for the fused proxy module
- `hub/hub.go` — controller registration imports hub/route
- `hub/route` — external REST controller is replaced by proxy admin API
- `listener/anytls` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/hysteria2_realm` — only mixed, HTTP and SOCKS inbound listeners are retained
- `listener/inbound/*_test.go` — tests for pruned inbound implementations are not retained
- `listener/inbound/anytls.go` — parser for unused named inbound
- `listener/inbound/hysteria2.go` — parser for unused named inbound
- `listener/inbound/hysteria2_realm.go` — parser for unused named inbound
- `listener/inbound/jls.go` — parser for unused named inbound
- `listener/inbound/kcptun.go` — parser for unused named inbound
- `listener/inbound/mekya.go` — parser for unused named inbound
- `listener/inbound/mieru.go` — parser for unused named inbound
- `listener/inbound/redir.go` — parser for pruned redir inbound
- `listener/inbound/restls.go` — parser for unused named inbound
- `listener/inbound/shadowquic.go` — parser for unused named inbound
- `listener/inbound/shadowsocks.go` — parser for unused named inbound
- `listener/inbound/shadowtls.go` — parser for unused named inbound
- `listener/inbound/snell.go` — parser for unused named inbound
- `listener/inbound/sudoku.go` — parser for unused named inbound
- `listener/inbound/tlsmirror.go` — parser for unused named inbound
- `listener/inbound/tproxy.go` — parser for pruned tproxy inbound
- `listener/inbound/trojan.go` — parser for unused named inbound
- `listener/inbound/trusttunnel.go` — parser for unused named inbound
- `listener/inbound/tuic.go` — parser for unused named inbound
- `listener/inbound/tun.go` — parser for pruned TUN inbound
- `listener/inbound/tunnel.go` — parser for pruned tunnel inbound
- `listener/inbound/vless.go` — parser for unused named inbound
- `listener/inbound/vmess.go` — parser for unused named inbound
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
- `rules` — all complex routing rules and rule providers are forbidden; config retains only a local MATCH,REJECT implementation
- `test` — upstream integration harness is replaced by proxy integration tests

## Local changes

Local fixes are made on main, never hidden in importer overlays. Every changed
fused file must be registered here so the vendor merge exposes upstream/local
conflicts instead of silently replacing either side.

| File | Reason | Upstream candidate |
| --- | --- | --- |
| (none in mechanical vendor output) | Import, pruning and module path rewrite only | N/A |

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
