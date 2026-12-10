import 'dart:async';

import 'package:flutter/material.dart';

import '../api_client.dart';
import '../models.dart';
import '../theme.dart';
import '../ui/feedback.dart';
import '../ui/hover_card.dart';
import '../ui/page_header.dart';

class OverviewPage extends StatefulWidget {
  const OverviewPage({
    super.key,
    required this.client,
    required this.onOpenSettings,
  });

  final ApiClient client;
  final VoidCallback onOpenSettings;

  @override
  State<OverviewPage> createState() => _OverviewPageState();
}

class _OverviewData {
  const _OverviewData(this.status, this.subscriptions, this.egresses);
  final KernelStatus status;
  final List<Subscription> subscriptions;
  final List<Egress> egresses;
}

class _OverviewPageState extends State<OverviewPage> {
  late Future<_OverviewData> _future = _load();
  _OverviewData? _lastData;
  Timer? _timer;
  bool _refreshing = false;

  @override
  void initState() {
    super.initState();
    _timer = Timer.periodic(const Duration(seconds: 30), (_) => _reload());
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  Future<_OverviewData> _load() async {
    final results = await Future.wait<dynamic>([
      widget.client.getKernelStatus(),
      widget.client.listSubscriptions(),
      widget.client.listEgresses(),
    ]);
    return _OverviewData(
      results[0] as KernelStatus,
      results[1] as List<Subscription>,
      results[2] as List<Egress>,
    );
  }

  Future<void> _reload() async {
    if (_refreshing || !mounted) return;
    setState(() {
      _refreshing = true;
      _future = _load();
    });
    try {
      await _future;
    } catch (_) {
      // FutureBuilder renders the error and its retry action.
    } finally {
      if (mounted) setState(() => _refreshing = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return FutureBuilder<_OverviewData>(
      future: _future,
      builder: (context, snapshot) {
        if (snapshot.connectionState == ConnectionState.done &&
            !snapshot.hasError &&
            snapshot.data != null) {
          _lastData = snapshot.data;
        }
        if (snapshot.hasError) {
          return ErrorPanel(
            error: snapshot.error!,
            onRetry: _reload,
            onOpenSettings: widget.onOpenSettings,
          );
        }
        final data = _lastData;
        if (data == null) {
          return const Center(child: CircularProgressIndicator());
        }
        return Column(
          children: [
            PageHeader(
              title: '总览',
              trailing: [
                BusyButton(
                  key: const ValueKey('overview-refresh'),
                  busy: _refreshing,
                  onPressed: _reload,
                  child: const Text('刷新'),
                ),
              ],
            ),
            Expanded(
              child: RefreshIndicator(
                onRefresh: _reload,
                child: ListView(
                  physics: const AlwaysScrollableScrollPhysics(),
                  padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
                  children: [
                    _KernelCard(status: data.status),
                    const SizedBox(height: 16),
                    LayoutBuilder(
                      builder: (context, constraints) {
                        final width = constraints.maxWidth >= 700
                            ? (constraints.maxWidth - 24) / 3
                            : constraints.maxWidth;
                        final abnormal = data.egresses.where((egress) {
                          return egress.status == 'node_missing' ||
                              egress.status == 'test_failed' ||
                              egress.status == 'kernel_unavailable';
                        }).length;
                        final failedSubscriptions = data.subscriptions
                            .where((item) => item.lastError.isNotEmpty)
                            .length;
                        return Wrap(
                          spacing: 12,
                          runSpacing: 12,
                          children: [
                            SizedBox(
                              width: width,
                              child: _SummaryCard(
                                title: '出口',
                                icon: Icons.alt_route_outlined,
                                color: context.tokens.primary,
                                stats: [
                                  ('总数', '${data.egresses.length}'),
                                  ('监听中', '${data.status.listeningCount}'),
                                  ('异常', '$abnormal'),
                                ],
                              ),
                            ),
                            SizedBox(
                              width: width,
                              child: _SummaryCard(
                                title: '订阅',
                                icon: Icons.cloud_sync_outlined,
                                color: context.tokens.violet,
                                stats: [
                                  ('总数', '${data.subscriptions.length}'),
                                  (
                                    '节点',
                                    '${data.subscriptions.fold<int>(0, (sum, item) => sum + item.nodeCount)}',
                                  ),
                                  ('更新异常', '$failedSubscriptions'),
                                ],
                              ),
                            ),
                            SizedBox(
                              width: width,
                              child: _SummaryCard(
                                title: '出口状态',
                                icon: Icons.monitor_heart_outlined,
                                color: context.tokens.warn,
                                stats: [
                                  (
                                    '启用',
                                    '${data.egresses.where((item) => item.enabled).length}',
                                  ),
                                  (
                                    '就绪',
                                    '${data.egresses.where((item) => item.status == 'ready').length}',
                                  ),
                                  (
                                    '未测试',
                                    '${data.egresses.where((item) => item.status == 'untested').length}',
                                  ),
                                ],
                              ),
                            ),
                          ],
                        );
                      },
                    ),
                    const SizedBox(height: 12),
                    Text(
                      '每 30 秒自动刷新 · 所有出口只路由到绑定节点，不会回落直连',
                      style: TextStyle(fontSize: 12, color: context.tokens.faint),
                    ),
                  ],
                ),
              ),
            ),
          ],
        );
      },
    );
  }
}

class _KernelCard extends StatelessWidget {
  const _KernelCard({required this.status});
  final KernelStatus status;

  @override
  Widget build(BuildContext context) {
    final t = context.tokens;
    final (label, color) = switch (status.state) {
      'ready' => ('运行正常', t.success),
      'starting' => ('启动中', t.warn),
      'error' => ('运行错误', t.danger),
      _ => (status.state, t.faint),
    };
    return HoverCard(
      child: Padding(
        padding: const EdgeInsets.all(20),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Container(
              width: 44,
              height: 44,
              decoration: BoxDecoration(
                color: t.primarySoft,
                borderRadius: BorderRadius.circular(12),
              ),
              child: Icon(Icons.hub_outlined, color: t.primaryInk),
            ),
            const SizedBox(width: 16),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Wrap(
                    spacing: 10,
                    runSpacing: 5,
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: [
                      Text(
                        'Mihomo 内核',
                        style: TextStyle(
                          fontSize: 16,
                          fontWeight: FontWeight.w700,
                          color: t.ink,
                        ),
                      ),
                      _StateBadge(label: label, color: color),
                      if (status.version.isNotEmpty)
                        Text(
                          status.version,
                          style: TextStyle(fontSize: 12, color: t.faint),
                        ),
                    ],
                  ),
                  const SizedBox(height: 9),
                  Wrap(
                    spacing: 22,
                    runSpacing: 5,
                    children: [
                      Text(
                        '启动时间 ${_formatTime(status.startedAt)}',
                        style: TextStyle(fontSize: 12.5, color: t.dim),
                      ),
                      Text(
                        '出口 ${status.egressCount} · 监听 ${status.listeningCount}',
                        style: TextStyle(fontSize: 12.5, color: t.dim),
                      ),
                    ],
                  ),
                  if (status.lastError.isNotEmpty) ...[
                    const SizedBox(height: 10),
                    SelectableText(
                      status.lastError,
                      style: TextStyle(fontSize: 12.5, color: t.danger),
                    ),
                  ],
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _SummaryCard extends StatelessWidget {
  const _SummaryCard({
    required this.title,
    required this.icon,
    required this.color,
    required this.stats,
  });

  final String title;
  final IconData icon;
  final Color color;
  final List<(String, String)> stats;

  @override
  Widget build(BuildContext context) {
    final t = context.tokens;
    return HoverCard(
      child: Padding(
        padding: const EdgeInsets.all(18),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(icon, size: 18, color: color),
                const SizedBox(width: 8),
                Text(
                  title,
                  style: TextStyle(
                    fontSize: 14,
                    fontWeight: FontWeight.w600,
                    color: t.ink,
                  ),
                ),
              ],
            ),
            const SizedBox(height: 16),
            Row(
              children: [
                for (var i = 0; i < stats.length; i++) ...[
                  if (i > 0) const SizedBox(width: 18),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          stats[i].$2,
                          style: TextStyle(
                            fontSize: 23,
                            fontWeight: FontWeight.w700,
                            color: i == 2 && stats[i].$2 != '0'
                                ? t.warn
                                : t.ink,
                          ),
                        ),
                        Text(
                          stats[i].$1,
                          style: TextStyle(fontSize: 11.5, color: t.faint),
                        ),
                      ],
                    ),
                  ),
                ],
              ],
            ),
          ],
        ),
      ),
    );
  }
}

class _StateBadge extends StatelessWidget {
  const _StateBadge({required this.label, required this.color});
  final String label;
  final Color color;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: color.withValues(alpha: .1),
        borderRadius: BorderRadius.circular(7),
      ),
      child: Text(label, style: TextStyle(fontSize: 11.5, color: color)),
    );
  }
}

String _formatTime(DateTime? value) {
  if (value == null) return '未知';
  final at = value.toLocal();
  String two(int number) => number.toString().padLeft(2, '0');
  return '${at.year}-${two(at.month)}-${two(at.day)} ${two(at.hour)}:${two(at.minute)}';
}
