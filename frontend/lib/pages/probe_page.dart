import 'package:flutter/material.dart';

import '../api_client.dart';
import '../models.dart';
import '../theme.dart';
import '../ui/feedback.dart';
import '../ui/filter_select.dart';
import '../ui/page_header.dart';
import 'usage_page.dart' show formatBytes;

class ProbePage extends StatefulWidget {
  const ProbePage({
    super.key,
    required this.client,
    required this.onOpenSettings,
    this.active = false,
  });

  final ApiClient client;
  final VoidCallback onOpenSettings;
  final bool active;

  @override
  State<ProbePage> createState() => _ProbePageState();
}

class _ProbePageState extends State<ProbePage> {
  List<Egress>? _egresses;
  Object? _loadError;
  String _egressId = '';

  static const _sites = [
    (name: 'Apple', icon: Icons.apple, url: 'https://www.apple.com'),
    (name: 'GitHub', icon: Icons.code, url: 'https://github.com'),
    (name: 'Google', icon: Icons.search, url: 'https://www.google.com'),
    (name: 'YouTube', icon: Icons.play_arrow_outlined, url: 'https://www.youtube.com'),
  ];
  static const _speedUrlDefault =
      'https://speed.cloudflare.com/__down?bytes=10000000';

  final _siteResults = <String, SiteCheckResult>{};
  final _siteBusy = <String>{};
  final _customUrl = TextEditingController();
  final _speedUrl = TextEditingController(text: _speedUrlDefault);
  SiteCheckResult? _customResult;
  bool _customBusy = false;
  GeoInfo? _geo;
  bool _geoBusy = false;
  bool _revealIp = false;
  SiteCheckResult? _speed;
  bool _speedBusy = false;

  @override
  void initState() {
    super.initState();
    _loadEgresses();
  }

  @override
  void didUpdateWidget(ProbePage oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!oldWidget.active && widget.active) _loadEgresses();
  }

  @override
  void dispose() {
    _customUrl.dispose();
    _speedUrl.dispose();
    super.dispose();
  }

  Future<void> _loadEgresses() async {
    try {
      final egresses = await widget.client.listEgresses();
      if (!mounted) return;
      setState(() {
        _egresses = egresses;
        _loadError = null;
        if (_egressId.isEmpty && egresses.isNotEmpty) {
          _egressId = egresses.first.id;
        }
      });
    } catch (error) {
      if (mounted) setState(() => _loadError = error);
    }
  }

  void _selectEgress(String id) {
    if (id == _egressId) return;
    setState(() {
      _egressId = id;
      _siteResults.clear();
      _customResult = null;
      _geo = null;
      _speed = null;
    });
  }

  Future<void> _checkSite(String key, String url, {bool custom = false}) async {
    if (_egressId.isEmpty) return;
    setState(() {
      if (custom) {
        _customBusy = true;
      } else {
        _siteBusy.add(key);
      }
    });
    try {
      final result = await widget.client.checkEgressSite(_egressId, url);
      if (!mounted) return;
      setState(() {
        if (custom) {
          _customResult = result;
        } else {
          _siteResults[key] = result;
        }
      });
    } catch (error) {
      if (!mounted) return;
      final failure = SiteCheckResult(error: describeError(error));
      setState(() {
        if (custom) {
          _customResult = failure;
        } else {
          _siteResults[key] = failure;
        }
      });
    } finally {
      if (mounted) {
        setState(() {
          if (custom) {
            _customBusy = false;
          } else {
            _siteBusy.remove(key);
          }
        });
      }
    }
  }

  Future<void> _checkAll() async {
    await Future.wait([
      for (final site in _sites) _checkSite(site.name, site.url),
    ]);
  }

  Future<void> _checkGeo() async {
    if (_egressId.isEmpty) return;
    setState(() => _geoBusy = true);
    try {
      final info = await widget.client.checkEgressGeo(_egressId);
      if (mounted) setState(() => _geo = info);
    } catch (error) {
      if (mounted) {
        setState(() => _geo = GeoInfo(error: describeError(error)));
      }
    } finally {
      if (mounted) setState(() => _geoBusy = false);
    }
  }

  Future<void> _checkSpeed() async {
    if (_egressId.isEmpty) return;
    final url = _speedUrl.text.trim();
    if (url.isEmpty) return;
    setState(() {
      _speedBusy = true;
      _speed = null;
    });
    try {
      final result = await widget.client.checkEgressSpeed(_egressId, url);
      if (mounted) setState(() => _speed = result);
    } catch (error) {
      if (mounted) {
        setState(() => _speed = SiteCheckResult(error: describeError(error)));
      }
    } finally {
      if (mounted) setState(() => _speedBusy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final t = context.tokens;
    final loadError = _loadError;
    if (loadError != null) {
      return ErrorPanel(
        error: loadError,
        onRetry: _loadEgresses,
        onOpenSettings: widget.onOpenSettings,
      );
    }
    final egresses = _egresses;
    if (egresses == null) {
      return const Center(child: CircularProgressIndicator());
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        PageHeader(
          title: '测试',
          trailing: [
            if (egresses.isNotEmpty)
              FilterSelect(
                key: const ValueKey('probe-egress'),
                label: _egressLabel(egresses),
                items: [for (final e in egresses) (e.id, e.name)],
                value: _egressId,
                onSelected: _selectEgress,
              ),
          ],
        ),
        Expanded(
          child: egresses.isEmpty
              ? Center(
                  child: Text(
                    '还没有出口。先在“出口”页创建出口，再测试其网站可达性、IP 与网速。',
                    style: TextStyle(color: t.faint),
                  ),
                )
              : ListView(
                  padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
                  children: [
                    _siteCard(t),
                    const SizedBox(height: 14),
                    _geoCard(t),
                    const SizedBox(height: 14),
                    _speedCard(t),
                  ],
                ),
        ),
      ],
    );
  }

  String _egressLabel(List<Egress> egresses) {
    for (final e in egresses) {
      if (e.id == _egressId) return e.name;
    }
    return '选择出口';
  }

  Widget _cardShell({required IconData icon, required String title, required List<Widget> trailing, required Widget child}) {
    final t = context.tokens;
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: t.surface,
        border: Border.all(color: t.border),
        borderRadius: BorderRadius.circular(12),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(icon, size: 17, color: t.primaryInk),
              const SizedBox(width: 8),
              Text(title, style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600, color: t.ink)),
              const Spacer(),
              ...trailing,
            ],
          ),
          const SizedBox(height: 14),
          child,
        ],
      ),
    );
  }

  Widget _siteCard(AppTokens t) {
    return _cardShell(
      icon: Icons.public,
      title: '网站测试',
      trailing: [
        OutlinedButton.icon(
          key: const ValueKey('probe-check-all'),
          onPressed: _siteBusy.isNotEmpty ? null : _checkAll,
          icon: const Icon(Icons.bolt_outlined, size: 15),
          label: const Text('全部测试'),
        ),
      ],
      child: Column(
        children: [
          Row(
            children: [
              for (var i = 0; i < _sites.length; i++) ...[
                if (i > 0) const SizedBox(width: 12),
                Expanded(child: _siteTile(_sites[i], t)),
              ],
            ],
          ),
          const SizedBox(height: 16),
          Row(
            children: [
              Expanded(
                child: TextField(
                  key: const ValueKey('probe-custom-url'),
                  controller: _customUrl,
                  decoration: const InputDecoration(
                    border: OutlineInputBorder(),
                    isDense: true,
                    hintText: '自定义网站 URL，如 https://example.com',
                  ),
                ),
              ),
              const SizedBox(width: 10),
              FilledButton(
                key: const ValueKey('probe-custom-check'),
                onPressed: _customBusy
                    ? null
                    : () {
                        final url = _customUrl.text.trim();
                        if (url.isNotEmpty) _checkSite('custom', url, custom: true);
                      },
                child: const Text('测试'),
              ),
            ],
          ),
          if (_customBusy || _customResult != null)
            Padding(
              padding: const EdgeInsets.only(top: 10),
              child: _resultLine(_customBusy, _customResult, t),
            ),
        ],
      ),
    );
  }

  Widget _siteTile(({String name, IconData icon, String url}) site, AppTokens t) {
    final busy = _siteBusy.contains(site.name);
    final result = _siteResults[site.name];
    return Container(
      padding: const EdgeInsets.symmetric(vertical: 12, horizontal: 10),
      decoration: BoxDecoration(
        color: t.primarySoft.withValues(alpha: .45),
        borderRadius: BorderRadius.circular(10),
      ),
      child: Column(
        children: [
          Icon(site.icon, size: 26, color: t.ink),
          const SizedBox(height: 6),
          Text(site.name, style: TextStyle(fontSize: 12.5, color: t.dim)),
          const SizedBox(height: 6),
          TextButton(
            key: ValueKey('probe-site-${site.name}'),
            onPressed: busy ? null : () => _checkSite(site.name, site.url),
            child: const Text('测试', style: TextStyle(fontSize: 12.5)),
          ),
          SizedBox(
            height: 20,
            child: _resultLine(busy, result, t, compact: true),
          ),
        ],
      ),
    );
  }

  Widget _resultLine(bool busy, SiteCheckResult? result, AppTokens t, {bool compact = false}) {
    if (busy) {
      return const SizedBox(
        width: 14,
        height: 14,
        child: CircularProgressIndicator(strokeWidth: 2),
      );
    }
    if (result == null) return const SizedBox.shrink();
    if (result.ok) {
      return AnimatedSwitcher(
        duration: const Duration(milliseconds: 250),
        child: Row(
          key: ValueKey('ok-${result.latencyMs}-${result.bytes}'),
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(Icons.check_circle, size: 14, color: t.success),
            const SizedBox(width: 4),
            Flexible(
              child: Text(
                compact
                    ? '${result.latencyMs} ms'
                    : 'HTTP ${result.statusCode} · ${result.latencyMs} ms · ${formatBytes(result.bytes)}',
                overflow: TextOverflow.ellipsis,
                style: TextStyle(fontSize: 11.5, color: t.success),
              ),
            ),
          ],
        ),
      );
    }
    return Tooltip(
      message: result.error,
      child: Text(
        result.error.isEmpty ? '测试失败' : result.error,
        maxLines: compact ? 1 : 2,
        overflow: TextOverflow.ellipsis,
        style: TextStyle(fontSize: 11.5, color: t.warnInk),
      ),
    );
  }

  Widget _geoCard(AppTokens t) {
    final info = _geo;
    return _cardShell(
      icon: Icons.location_on_outlined,
      title: 'IP 信息',
      trailing: [
        IconButton(
          key: const ValueKey('probe-geo-check'),
          tooltip: '检测出口 IP 地理位置',
          onPressed: _geoBusy ? null : _checkGeo,
          icon: _geoBusy
              ? const SizedBox(width: 16, height: 16, child: CircularProgressIndicator(strokeWidth: 2))
              : Icon(Icons.refresh, size: 18, color: t.faint),
        ),
      ],
      child: info == null
          ? Text('点击右上角刷新，经当前出口查询公网 IP 与地理位置。', style: TextStyle(fontSize: 12.5, color: t.faint))
          : !info.ok
          ? Text(info.error.isEmpty ? '检测失败' : info.error, style: TextStyle(color: t.warnInk))
          : Column(
              children: [
                _geoRow('国家 / 地区', '${info.country} ${info.countryCode}', '服务商', info.isp),
                _geoRow(null, null, '组织', info.org),
                Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Expanded(
                      child: Row(
                        children: [
                          Text('IP: ', style: TextStyle(fontSize: 12.5, color: t.faint)),
                          Text(
                            _revealIp ? info.ip : '••••••••',
                            style: TextStyle(fontSize: 13, color: t.ink),
                          ),
                          IconButton(
                            key: const ValueKey('probe-ip-eye'),
                            visualDensity: VisualDensity.compact,
                            splashRadius: 14,
                            icon: Icon(_revealIp ? Icons.visibility_off : Icons.visibility, size: 15, color: t.faint),
                            onPressed: () => setState(() => _revealIp = !_revealIp),
                          ),
                        ],
                      ),
                    ),
                    Expanded(child: _geoValue('位置', info.location)),
                  ],
                ),
                _geoRow('自治域', info.as, '时区', info.timezone),
                _geoRow('经纬度', '${info.lon}, ${info.lat}', null, null),
              ],
            ),
    );
  }

  Widget _geoRow(String? leftLabel, String? leftValue, String? rightLabel, String? rightValue) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 5),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Expanded(
            child: leftLabel == null ? const SizedBox.shrink() : _geoValue(leftLabel, leftValue ?? ''),
          ),
          Expanded(
            child: rightLabel == null ? const SizedBox.shrink() : _geoValue(rightLabel, rightValue ?? ''),
          ),
        ],
      ),
    );
  }

  Widget _geoValue(String label, String value) {
    final t = context.tokens;
    return RichText(
      text: TextSpan(
        style: TextStyle(fontSize: 12.5, color: t.ink),
        children: [
          TextSpan(text: '$label: ', style: TextStyle(color: t.faint)),
          TextSpan(text: value.isEmpty ? '—' : value),
        ],
      ),
    );
  }

  Widget _speedCard(AppTokens t) {
    return _cardShell(
      icon: Icons.speed_outlined,
      title: '网速测试',
      trailing: [
        FilledButton.icon(
          key: const ValueKey('probe-speed-check'),
          onPressed: _speedBusy ? null : _checkSpeed,
          icon: const Icon(Icons.download_outlined, size: 15),
          label: Text(_speedBusy ? '测速中…' : '开始测速'),
        ),
      ],
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          TextField(
            key: const ValueKey('probe-speed-url'),
            controller: _speedUrl,
            decoration: const InputDecoration(
              border: OutlineInputBorder(),
              isDense: true,
              labelText: '测速文件 URL',
              hintText: '大文件下载地址，按下载 10 MB 上限计算平均速率',
            ),
          ),
          const SizedBox(height: 12),
          _speedResult(t),
        ],
      ),
    );
  }

  Widget _speedResult(AppTokens t) {
    final result = _speed;
    return _speedBusy
          ? Row(
              children: [
                const SizedBox(width: 16, height: 16, child: CircularProgressIndicator(strokeWidth: 2)),
                const SizedBox(width: 10),
                Text('经当前出口下载 10 MB 测试文件…', style: TextStyle(fontSize: 12.5, color: t.dim)),
              ],
            )
          : result == null
          ? Text('通过 Cloudflare 测速端点下载 10 MB，计算平均下行速率。', style: TextStyle(fontSize: 12.5, color: t.faint))
          : result.ok
          ? Row(
              children: [
                Icon(Icons.check_circle, size: 16, color: t.success),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    '下载 ${formatBytes(result.bytes)} · 耗时 ${(result.durationMs / 1000).toStringAsFixed(1)} s · 平均 ${(result.speedBps / (1 << 20)).toStringAsFixed(2)} MB/s',
                    style: TextStyle(fontSize: 13, color: t.ink),
                  ),
                ),
              ],
            )
          : Text(result.error.isEmpty ? '测速失败' : result.error, style: TextStyle(color: t.warnInk));
  }
}
