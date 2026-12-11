import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../api_client.dart';
import '../models.dart';
import '../theme.dart';
import '../ui/feedback.dart';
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
  List<Egress> egresses,
});

class _UsagePageState extends State<UsagePage> {
  late Future<_UsageData> _future = _load();
  _UsageData? _lastData;
  String _range = 'today';
  String _egress = '';

  @override
  void didUpdateWidget(UsagePage oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!oldWidget.active && widget.active) _reload();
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
      start: start,
      end: end,
    );
    final (granularity, buckets) = await widget.client.usageTrend(
      egress: _egress,
      start: start,
      end: end,
    );
    final groups = await widget.client.usageEgresses(start: start, end: end);
    final egresses = await widget.client.listEgresses();
    return (
      summary: summary,
      granularity: granularity,
      buckets: buckets,
      groups: groups,
      egresses: egresses,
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
    final t = context.tokens;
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
        return Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            PageHeader(
              title: '用量',
              trailing: [
                _rangeDropdown(t),
                const SizedBox(width: 8),
                _egressDropdown(data.egresses, t),
              ],
            ),
            Expanded(
              child: ListView(
                padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
                children: [
                  _summaryCards(data.summary, t),
                  const SizedBox(height: 16),
                  _trendCard(data.granularity, data.buckets, t),
                  const SizedBox(height: 16),
                  _egressTable(data.groups, t),
                ],
              ),
            ),
          ],
        );
      },
    );
  }

  Widget _rangeDropdown(AppTokens t) {
    return DropdownButtonHideUnderline(
      child: DropdownButton<String>(
        key: const ValueKey('usage-range'),
        value: _range,
        isDense: true,
        items: const [
          DropdownMenuItem(value: 'today', child: Text('当天')),
          DropdownMenuItem(value: '7d', child: Text('近 7 天')),
          DropdownMenuItem(value: '30d', child: Text('近 30 天')),
          DropdownMenuItem(value: 'all', child: Text('全部')),
        ],
        onChanged: (value) {
          if (value == null) return;
          setState(() => _range = value);
          _reload();
        },
      ),
    );
  }

  Widget _egressDropdown(List<Egress> egresses, AppTokens t) {
    final known = egresses.map((e) => e.id).toSet();
    final value = known.contains(_egress) ? _egress : '';
    return DropdownButtonHideUnderline(
      child: DropdownButton<String>(
        key: const ValueKey('usage-egress-filter'),
        value: value,
        isDense: true,
        items: [
          const DropdownMenuItem(value: '', child: Text('全部出口')),
          for (final egress in egresses)
            DropdownMenuItem(value: egress.id, child: Text(egress.name)),
        ],
        onChanged: (selected) {
          if (selected == null) return;
          setState(() => _egress = selected);
          _reload();
        },
      ),
    );
  }

  Widget _summaryCards(UsageSummary summary, AppTokens t) {
    final cards = [
      ('总流量', formatBytes(summary.totalBytes), t.primaryInk),
      ('上行', formatBytes(summary.uploadBytes), t.violet),
      ('下行', formatBytes(summary.downloadBytes), t.primaryInk),
      ('连接数', '${summary.connections}', t.ink),
    ];
    return Row(
      children: [
        for (var i = 0; i < cards.length; i++) ...[
          if (i > 0) const SizedBox(width: 12),
          Expanded(
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 14),
              decoration: BoxDecoration(
                color: t.surface,
                border: Border.all(color: t.border),
                borderRadius: BorderRadius.circular(AppConst.radiusCard),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    cards[i].$1,
                    style: TextStyle(fontSize: 12, color: t.faint),
                  ),
                  const SizedBox(height: 6),
                  Text(
                    cards[i].$2,
                    style: TextStyle(
                      fontSize: 20,
                      fontWeight: FontWeight.w700,
                      color: cards[i].$3,
                    ),
                  ),
                ],
              ),
            ),
          ),
        ],
      ],
    );
  }

  Widget _trendCard(
    String granularity,
    List<UsageBucket> buckets,
    AppTokens t,
  ) {
    final hasTraffic = buckets.any(
      (b) => b.uploadBytes > 0 || b.downloadBytes > 0,
    );
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: t.surface,
        border: Border.all(color: t.border),
        borderRadius: BorderRadius.circular(AppConst.radiusCard),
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
              const SizedBox(width: 8),
              Text(
                granularity == 'hour' ? '按小时' : '按天',
                style: TextStyle(fontSize: 12, color: t.faint),
              ),
              const Spacer(),
              _legend('上行', t.violet),
              const SizedBox(width: 12),
              _legend('下行', t.primaryInk),
            ],
          ),
          const SizedBox(height: 12),
          SizedBox(
            height: 220,
            child: hasTraffic
                ? CustomPaint(
                    painter: _TrafficPainter(
                      buckets: buckets,
                      granularity: granularity,
                      upColor: t.violet,
                      downColor: t.primaryInk,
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
        ],
      ),
    );
  }

  Widget _legend(String label, Color color) {
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Container(
          width: 10,
          height: 3,
          decoration: BoxDecoration(
            color: color,
            borderRadius: BorderRadius.circular(2),
          ),
        ),
        const SizedBox(width: 5),
        Text(label, style: TextStyle(fontSize: 12, color: context.tokens.dim)),
      ],
    );
  }

  Widget _egressTable(List<UsageEgressGroup> groups, AppTokens t) {
    final maxTotal = groups.fold<int>(
      0,
      (max, group) => math.max(max, group.totalBytes),
    );
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: t.surface,
        border: Border.all(color: t.border),
        borderRadius: BorderRadius.circular(AppConst.radiusCard),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            '出口统计',
            style: TextStyle(
              fontSize: 14,
              fontWeight: FontWeight.w600,
              color: t.ink,
            ),
          ),
          const SizedBox(height: 10),
          _tableHeader(t),
          if (groups.isEmpty)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 18),
              child: Center(
                child: Text('暂无出口流量记录', style: TextStyle(color: t.faint)),
              ),
            )
          else
            for (final group in groups) _groupRow(group, maxTotal, t),
        ],
      ),
    );
  }

  Widget _tableHeader(AppTokens t) {
    final style = TextStyle(fontSize: 12, color: t.faint);
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 6),
      child: Row(
        children: [
          Expanded(flex: 3, child: Text('出口', style: style)),
          Expanded(flex: 2, child: Text('上行', style: style)),
          Expanded(flex: 2, child: Text('下行', style: style)),
          Expanded(flex: 2, child: Text('总流量', style: style)),
          Expanded(flex: 2, child: Text('连接数', style: style)),
          Expanded(flex: 3, child: Text('占比', style: style)),
        ],
      ),
    );
  }

  Widget _groupRow(UsageEgressGroup group, int maxTotal, AppTokens t) {
    final ratio = maxTotal == 0 ? 0.0 : group.totalBytes / maxTotal;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 8),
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
                borderRadius: BorderRadius.circular(4),
                child: LinearProgressIndicator(
                  value: ratio,
                  minHeight: 6,
                  backgroundColor: t.border.withValues(alpha: .4),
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
    const left = 58.0, right = 10.0, top = 10.0, bottom = 26.0;
    final chartWidth = size.width - left - right;
    final chartHeight = size.height - top - bottom;
    if (chartWidth <= 0 || chartHeight <= 0) return;

    var maxValue = 0;
    for (final bucket in buckets) {
      maxValue = math.max(
        maxValue,
        math.max(bucket.uploadBytes, bucket.downloadBytes),
      );
    }
    final ceiling = math.max(1, (maxValue * 1.15).ceil());

    final gridPaint = Paint()
      ..color = gridColor
      ..strokeWidth = 1;
    for (var i = 0; i <= 2; i++) {
      final y = top + chartHeight * i / 2;
      canvas.drawLine(Offset(left, y), Offset(left + chartWidth, y), gridPaint);
      _label(
        canvas,
        formatBytes((ceiling * (2 - i) / 2).round()),
        Offset(0, y - 7),
        maxWidth: left - 8,
      );
    }

    Offset pointAt(int index, int value) {
      final x = buckets.length == 1
          ? left + chartWidth / 2
          : left + chartWidth * index / (buckets.length - 1);
      final y = top + chartHeight * (1 - value / ceiling);
      return Offset(x, y);
    }

    void drawSeries(int Function(UsageBucket) valueOf, Color color) {
      final paint = Paint()
        ..color = color
        ..strokeWidth = 2
        ..style = PaintingStyle.stroke
        ..strokeJoin = StrokeJoin.round
        ..strokeCap = StrokeCap.round;
      final path = Path();
      for (var i = 0; i < buckets.length; i++) {
        final point = pointAt(i, valueOf(buckets[i]));
        if (i == 0) {
          path.moveTo(point.dx, point.dy);
        } else {
          path.lineTo(point.dx, point.dy);
        }
      }
      canvas.drawPath(path, paint);
      final dotPaint = Paint()..color = color;
      for (var i = 0; i < buckets.length; i++) {
        if (buckets.length > 48 && valueOf(buckets[i]) == 0) continue;
        canvas.drawCircle(pointAt(i, valueOf(buckets[i])), 2.2, dotPaint);
      }
    }

    drawSeries((b) => b.uploadBytes, upColor);
    drawSeries((b) => b.downloadBytes, downColor);

    if (buckets.isNotEmpty) {
      final indexes = {
        0,
        if (buckets.length > 2) buckets.length ~/ 2,
        buckets.length - 1,
      }.toList()..sort();
      for (final index in indexes) {
        final bucket = buckets[index].bucket.toLocal();
        final text = granularity == 'hour'
            ? '${bucket.hour.toString().padLeft(2, '0')}:00'
            : '${bucket.month.toString().padLeft(2, '0')}-${bucket.day.toString().padLeft(2, '0')}';
        final anchor = pointAt(index, 0);
        _label(
          canvas,
          text,
          Offset(anchor.dx - 24, size.height - bottom + 8),
          maxWidth: 60,
        );
      }
    }
  }

  void _label(Canvas canvas, String text, Offset offset, {double? maxWidth}) {
    final painter = TextPainter(
      text: TextSpan(
        text: text,
        style: TextStyle(fontSize: 10.5, color: labelColor),
      ),
      textDirection: TextDirection.ltr,
    )..layout(maxWidth: maxWidth ?? double.infinity);
    painter.paint(canvas, offset);
  }

  @override
  bool shouldRepaint(_TrafficPainter oldDelegate) =>
      oldDelegate.buckets != buckets ||
      oldDelegate.granularity != granularity ||
      oldDelegate.upColor != upColor ||
      oldDelegate.downColor != downColor;
}
