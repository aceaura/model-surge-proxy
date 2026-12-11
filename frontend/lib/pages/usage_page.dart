import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../api_client.dart';
import '../models.dart';
import '../theme.dart';
import '../ui/feedback.dart';
import '../ui/filter_select.dart';
import '../ui/page_header.dart';

String formatBytes(int bytes) {
  if (bytes >= 1 << 30) return '${(bytes / (1 << 30)).toStringAsFixed(2)} GB';
  if (bytes >= 1 << 20) return '${(bytes / (1 << 20)).toStringAsFixed(1)} MB';
  if (bytes >= 1 << 10) return '${(bytes / (1 << 10)).toStringAsFixed(1)} KB';
  return '$bytes B';
}

class UsagePage extends StatefulWidget {
  const UsagePage({
    super.key,
    required this.client,
    required this.onOpenSettings,
    this.active = false,
  });

  final ApiClient client;
  final VoidCallback onOpenSettings;
  final bool active;

  @override
  State<UsagePage> createState() => _UsagePageState();
}

typedef _UsageData = ({
  UsageSummary summary,
  String granularity,
  List<UsageBucket> buckets,
  List<UsageEgressGroup> groups,
  List<UsageEgressGroup> subGroups,
  List<Egress> egresses,
  List<Subscription> subscriptions,
});

class _UsagePageState extends State<UsagePage> {
  late Future<_UsageData> _future = _load();
  _UsageData? _lastData;
  String _range = 'today';
  String _egress = '';
  String _subscription = '';
  String _granularity = 'auto';
  int _tab = 0;
  int _refreshSec = 30;
  Timer? _refreshTimer;

  static const _rangeLabels = {
    'today': '当天',
    '7d': '近 7 天',
    '30d': '近 30 天',
    'all': '全部',
  };
  static const _refreshOptions = [0, 5, 10, 30, 60];

  @override
  void initState() {
    super.initState();
    _syncTimer();
  }

  @override
  void didUpdateWidget(UsagePage oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!oldWidget.active && widget.active) _reload();
    _syncTimer();
  }

  @override
  void dispose() {
    _refreshTimer?.cancel();
    super.dispose();
  }

  void _syncTimer() {
    _refreshTimer?.cancel();
    _refreshTimer = null;
    if (_refreshSec <= 0 || !widget.active) return;
    _refreshTimer = Timer.periodic(Duration(seconds: _refreshSec), (_) {
      if (mounted && widget.active) _reload();
    });
  }

  (DateTime?, DateTime?) _bounds() {
    final now = DateTime.now();
    return switch (_range) {
      'today' => (DateTime(now.year, now.month, now.day), now),
      '7d' => (now.subtract(const Duration(days: 7)), now),
      '30d' => (now.subtract(const Duration(days: 30)), now),
      _ => (null, null),
    };
  }

  Future<_UsageData> _load() async {
    final (start, end) = _bounds();
    final summary = await widget.client.usageSummary(
      egress: _egress,
      subscription: _subscription,
      start: start,
      end: end,
    );
    final (granularity, buckets) = await widget.client.usageTrend(
      egress: _egress,
      subscription: _subscription,
      start: start,
      end: end,
      granularity: _granularity == 'auto' ? '' : _granularity,
    );
    final groups = await widget.client.usageEgresses(
      subscription: _subscription,
      start: start,
      end: end,
    );
    final subGroups = await widget.client.usageSubscriptions(
      subscription: _subscription,
      start: start,
      end: end,
    );
    final egresses = await widget.client.listEgresses();
    final subscriptions = await widget.client.listSubscriptions();
    return (
      summary: summary,
      granularity: granularity,
      buckets: buckets,
      groups: groups,
      subGroups: subGroups,
      egresses: egresses,
      subscriptions: subscriptions,
    );
  }

  void _reload() {
    if (!mounted) return;
    setState(() {
      _future = _load();
    });
  }

  @override
  Widget build(BuildContext context) {
    return FutureBuilder<_UsageData>(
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
        final scopedEgresses = data.egresses
            .where(
              (e) =>
                  _subscription.isEmpty ||
                  e.subscriptionId == _subscription,
            )
            .toList();
        return Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            PageHeader(
              title: '用量',
              trailing: [
                FilterSelect(
                  key: const ValueKey('usage-subscription-filter'),
                  label: _subscriptionLabel(data.subscriptions),
                  items: [
                    const ('', '全部订阅'),
                    for (final s in data.subscriptions) (s.id, s.name),
                  ],
                  value: data.subscriptions.any((s) => s.id == _subscription)
                      ? _subscription
                      : '',
                  onSelected: (v) {
                    if (v == _subscription) return;
                    setState(() {
                      _subscription = v;
                      // 级联:出口不属于新订阅时重置出口过滤。
                      final keep = data.egresses.any(
                        (e) =>
                            e.id == _egress &&
                            (v.isEmpty || e.subscriptionId == v),
                      );
                      if (!keep) _egress = '';
                    });
                    _reload();
                  },
                ),
                const SizedBox(width: 8),
                FilterSelect(
                  label: _egressLabel(scopedEgresses),
                  items: [
                    const ('', '全部出口'),
                    for (final e in scopedEgresses) (e.id, e.name),
                  ],
                  value: scopedEgresses.any((e) => e.id == _egress)
                      ? _egress
                      : '',
                  onSelected: (v) {
                    if (v == _egress) return;
                    setState(() => _egress = v);
                    _reload();
                  },
                ),
                const SizedBox(width: 8),
                FilterSelect(
                  icon: Icons.refresh,
                  label: _refreshSec <= 0 ? '关闭' : '${_refreshSec}s',
                  items: [
                    for (final s in _refreshOptions)
                      (s.toString(), s <= 0 ? '关闭' : '${s}s'),
                  ],
                  value: '$_refreshSec',
                  onSelected: (v) {
                    setState(() => _refreshSec = int.parse(v));
                    _syncTimer();
                  },
                ),
                const SizedBox(width: 8),
                FilterSelect(
                  key: const ValueKey('usage-range'),
                  icon: Icons.calendar_month_outlined,
                  label: _rangeLabels[_range]!,
                  items: [
                    for (final e in _rangeLabels.entries) (e.key, e.value),
                  ],
                  value: _range,
                  onSelected: (v) {
                    if (v == _range) return;
                    setState(() => _range = v);
                    _reload();
                  },
                ),
              ],
            ),
            Expanded(
              child: ListView(
                padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
                children: [
                  _hero(data.summary),
                  const SizedBox(height: 14),
                  _statCards(data.summary),
                  const SizedBox(height: 14),
                  _trendCard(data.granularity, data.buckets),
                  const SizedBox(height: 14),
                  _tabBar(),
                  const SizedBox(height: 14),
                  _groupTable(
                    _tab == 0 ? data.groups : data.subGroups,
                    _tab == 0 ? '出口' : '订阅',
                  ),
                ],
              ),
            ),
          ],
        );
      },
    );
  }

  String _egressLabel(List<Egress> egresses) {
    if (_egress.isEmpty) return '全部出口';
    for (final e in egresses) {
      if (e.id == _egress) return e.name;
    }
    return '全部出口';
  }

  String _subscriptionLabel(List<Subscription> subscriptions) {
    if (_subscription.isEmpty) return '全部订阅';
    for (final s in subscriptions) {
      if (s.id == _subscription) return s.name;
    }
    return '全部订阅';
  }

  Widget _hero(UsageSummary summary) {
    final t = context.tokens;
    return Container(
      padding: const EdgeInsets.all(20),
      decoration: BoxDecoration(
        color: t.surface,
        border: Border.all(color: t.border),
        borderRadius: BorderRadius.circular(12),
      ),
      child: Row(
        children: [
          Container(
            width: 40,
            height: 40,
            decoration: BoxDecoration(
              color: t.primarySoft,
              borderRadius: BorderRadius.circular(20),
            ),
            child: Icon(Icons.bolt_outlined, size: 20, color: t.primaryInk),
          ),
          const SizedBox(width: 14),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text('总流量', style: TextStyle(fontSize: 12.5, color: t.faint)),
                const SizedBox(height: 2),
                Text(
                  formatBytes(summary.totalBytes),
                  style: TextStyle(
                    fontSize: 26,
                    fontWeight: FontWeight.w700,
                    color: t.ink,
                  ),
                ),
              ],
            ),
          ),
          _heroMetric('连接数', '${summary.connections}'),
          const SizedBox(width: 28),
          _heroMetric('活跃出口', '${summary.activeEgresses}'),
        ],
      ),
    );
  }

  Widget _heroMetric(String label, String value) {
    final t = context.tokens;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.end,
      children: [
        Text(label, style: TextStyle(fontSize: 11.5, color: t.faint)),
        const SizedBox(height: 2),
        Text(
          value,
          style: TextStyle(
            fontSize: 16,
            fontWeight: FontWeight.w600,
            color: t.ink,
          ),
        ),
      ],
    );
  }

  Widget _statCards(UsageSummary summary) {
    final t = context.tokens;
    final cards = [
      _statCard(
        '上行',
        Icons.arrow_upward,
        t.violet,
        formatBytes(summary.uploadBytes),
      ),
      _statCard(
        '下行',
        Icons.arrow_downward,
        t.primary,
        formatBytes(summary.downloadBytes),
      ),
      _statCard(
        '每连接均流量',
        Icons.swap_vert,
        t.primaryInk,
        summary.connections == 0
            ? '—'
            : formatBytes(summary.totalBytes ~/ summary.connections),
      ),
    ];
    return Row(
      children: [
        for (var i = 0; i < cards.length; i++) ...[
          if (i > 0) const SizedBox(width: 14),
          Expanded(child: cards[i]),
        ],
      ],
    );
  }

  Widget _statCard(String label, IconData icon, Color color, String value) {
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
          SizedBox(
            height: 18,
            child: Row(
              children: [
                Icon(icon, size: 14, color: color),
                const SizedBox(width: 6),
                Expanded(
                  child: Text(
                    label,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 12, color: t.faint),
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 8),
          SizedBox(
            height: 26,
            child: Align(
              alignment: Alignment.centerLeft,
              child: Text(
                value,
                style: TextStyle(
                  fontSize: 18,
                  fontWeight: FontWeight.w600,
                  color: t.ink,
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _chip(String label, bool on, VoidCallback onTap) {
    final t = context.tokens;
    return InkWell(
      borderRadius: BorderRadius.circular(8),
      onTap: onTap,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
        decoration: BoxDecoration(
          color: on ? t.primarySoft : Colors.transparent,
          border: Border.all(color: on ? t.primary : t.border),
          borderRadius: BorderRadius.circular(8),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 12.5,
            fontWeight: on ? FontWeight.w600 : FontWeight.w500,
            color: on ? t.primaryInk : t.dim,
          ),
        ),
      ),
    );
  }

  Widget _trendCard(String granularity, List<UsageBucket> buckets) {
    final t = context.tokens;
    final hasTraffic = buckets.any(
      (b) => b.uploadBytes > 0 || b.downloadBytes > 0,
    );
    return Container(
      padding: const EdgeInsets.all(20),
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
              Text(
                '流量趋势',
                style: TextStyle(
                  fontSize: 14,
                  fontWeight: FontWeight.w600,
                  color: t.ink,
                ),
              ),
              const Spacer(),
              for (final g in const [
                ['auto', '自动'],
                ['hour', '按小时'],
                ['day', '按天'],
              ])
                Padding(
                  padding: const EdgeInsets.only(left: 6),
                  child: _chip(g[1], _granularity == g[0], () {
                    setState(() => _granularity = g[0]);
                    _reload();
                  }),
                ),
            ],
          ),
          const SizedBox(height: 18),
          SizedBox(
            height: 220,
            child: hasTraffic
                ? CustomPaint(
                    painter: _TrafficPainter(
                      buckets: buckets,
                      granularity: granularity,
                      upColor: t.violet,
                      downColor: t.primary,
                      gridColor: t.border,
                      labelColor: t.faint,
                    ),
                    child: const SizedBox.expand(),
                  )
                : Center(
                    child: Text(
                      '所选范围暂无流量数据',
                      style: TextStyle(color: t.faint),
                    ),
                  ),
          ),
          const SizedBox(height: 10),
          Row(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              _legend('上行', t.violet),
              _legend('下行', t.primary),
            ],
          ),
        ],
      ),
    );
  }

  Widget _legend(String label, Color color) {
    final t = context.tokens;
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 10),
      child: Row(
        children: [
          Container(
            width: 8,
            height: 8,
            decoration: BoxDecoration(color: color, shape: BoxShape.circle),
          ),
          const SizedBox(width: 5),
          Text(label, style: TextStyle(fontSize: 11.5, color: t.dim)),
        ],
      ),
    );
  }

  Widget _tabBar() {
    return Row(
      children: [
        _chip('出口统计', _tab == 0, () {
          if (_tab != 0) setState(() => _tab = 0);
        }),
        const SizedBox(width: 8),
        _chip('订阅统计', _tab == 1, () {
          if (_tab != 1) setState(() => _tab = 1);
        }),
      ],
    );
  }

  Widget _groupTable(List<UsageEgressGroup> groups, String dimension) {
    final t = context.tokens;
    final maxTotal = groups.fold<int>(
      0,
      (max, group) => math.max(max, group.totalBytes),
    );
    return Container(
      decoration: BoxDecoration(
        color: t.surface,
        border: Border.all(color: t.border),
        borderRadius: BorderRadius.circular(12),
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(
        children: [
          Container(
            color: t.bg,
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 10),
            child: Row(
              children: [
                for (final c in [
                  (dimension, 3),
                  ('上行', 2),
                  ('下行', 2),
                  ('总流量', 2),
                  ('连接数', 2),
                  ('占比', 3),
                ])
                  Expanded(
                    flex: c.$2,
                    child: Text(
                      c.$1,
                      style: TextStyle(
                        fontSize: 12,
                        fontWeight: FontWeight.w600,
                        color: t.faint,
                      ),
                    ),
                  ),
              ],
            ),
          ),
          if (groups.isEmpty)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 28),
              child: Center(
                child: Text(
                  '暂无$dimension流量记录',
                  style: TextStyle(fontSize: 12.5, color: t.faint),
                ),
              ),
            )
          else
            for (final group in groups) _groupRow(group, maxTotal),
        ],
      ),
    );
  }

  Widget _groupRow(UsageEgressGroup group, int maxTotal) {
    final t = context.tokens;
    final ratio = maxTotal == 0 ? 0.0 : group.totalBytes / maxTotal;
    return Container(
      decoration: BoxDecoration(
        border: Border(top: BorderSide(color: t.border)),
      ),
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 11),
      child: Row(
        children: [
          Expanded(
            flex: 3,
            child: Tooltip(
              message: group.key,
              child: Text(
                group.label,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  fontSize: 13,
                  fontWeight: FontWeight.w500,
                  color: t.ink,
                ),
              ),
            ),
          ),
          Expanded(flex: 2, child: Text(formatBytes(group.uploadBytes))),
          Expanded(flex: 2, child: Text(formatBytes(group.downloadBytes))),
          Expanded(
            flex: 2,
            child: Text(
              formatBytes(group.totalBytes),
              style: TextStyle(fontWeight: FontWeight.w600, color: t.primaryInk),
            ),
          ),
          Expanded(flex: 2, child: Text('${group.connections}')),
          Expanded(
            flex: 3,
            child: Padding(
              padding: const EdgeInsets.only(right: 12),
              child: ClipRRect(
                borderRadius: BorderRadius.circular(3),
                child: LinearProgressIndicator(
                  value: ratio,
                  minHeight: 6,
                  backgroundColor: t.border,
                  valueColor: AlwaysStoppedAnimation(t.primaryInk),
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _TrafficPainter extends CustomPainter {
  _TrafficPainter({
    required this.buckets,
    required this.granularity,
    required this.upColor,
    required this.downColor,
    required this.gridColor,
    required this.labelColor,
  });

  final List<UsageBucket> buckets;
  final String granularity;
  final Color upColor;
  final Color downColor;
  final Color gridColor;
  final Color labelColor;

  @override
  void paint(Canvas canvas, Size size) {
    final plot = Rect.fromLTRB(52, 8, size.width - 8, size.height - 26);
    if (plot.width <= 0 || plot.height <= 0) return;

    var maxValue = 1;
    for (final bucket in buckets) {
      maxValue = math.max(
        maxValue,
        math.max(bucket.uploadBytes, bucket.downloadBytes),
      );
    }

    final grid = TextPainter(
      textDirection: TextDirection.ltr,
      textAlign: TextAlign.right,
    );
    for (var i = 0; i <= 4; i++) {
      final y = plot.bottom - plot.height * i / 4;
      canvas.drawLine(
        Offset(plot.left, y),
        Offset(plot.right, y),
        Paint()
          ..color = gridColor
          ..strokeWidth = 1,
      );
      grid.text = TextSpan(
        text: formatBytes((maxValue * i / 4).round()),
        style: TextStyle(fontSize: 10, color: labelColor),
      );
      grid.layout();
      grid.paint(
        canvas,
        Offset(plot.left - 8 - grid.width, y - grid.height / 2),
      );
    }

    final n = buckets.length;
    Offset point(int i, int v) => Offset(
      plot.left + plot.width * (n == 1 ? 0.5 : i / (n - 1)),
      plot.bottom - plot.height * (v / maxValue),
    );

    void drawSeries(int Function(UsageBucket) valueOf, Color color) {
      final paint = Paint()
        ..color = color
        ..strokeWidth = 1.6
        ..style = PaintingStyle.stroke;
      final path = Path();
      for (var i = 0; i < n; i++) {
        final p = point(i, valueOf(buckets[i]));
        if (i == 0) {
          path.moveTo(p.dx, p.dy);
        } else {
          path.lineTo(p.dx, p.dy);
        }
      }
      canvas.drawPath(path, paint);
      final dot = Paint()..color = color;
      for (var i = 0; i < n; i++) {
        canvas.drawCircle(point(i, valueOf(buckets[i])), 2, dot);
      }
    }

    drawSeries((b) => b.uploadBytes, upColor);
    drawSeries((b) => b.downloadBytes, downColor);

    // 横轴标签抽稀：最多 8 个。
    final step = (n / 8).ceil();
    for (var i = 0; i < n; i += step) {
      final label = TextPainter(
        text: TextSpan(
          text: _bucketLabel(buckets[i].bucket),
          style: TextStyle(fontSize: 10, color: labelColor),
        ),
        textDirection: TextDirection.ltr,
      )..layout();
      final x = point(i, 0).dx;
      label.paint(
        canvas,
        Offset(
          (x - label.width / 2).clamp(plot.left - 20, plot.right - label.width),
          plot.bottom + 8,
        ),
      );
    }
  }

  String _bucketLabel(DateTime b) {
    final l = b.toLocal();
    String two(int v) => v.toString().padLeft(2, '0');
    if (granularity == 'day') return '${two(l.month)}/${two(l.day)}';
    return '${two(l.month)}/${two(l.day)} ${two(l.hour)}:00';
  }

  @override
  bool shouldRepaint(_TrafficPainter old) =>
      old.buckets != buckets ||
      old.granularity != granularity ||
      old.upColor != upColor ||
      old.downColor != downColor;
}
