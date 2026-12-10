import 'dart:async';

import 'package:flutter/material.dart';

import '../api_client.dart';
import '../models.dart';
import '../theme.dart';
import '../ui/feedback.dart';
import '../ui/page_header.dart';
import '../ui/styled_dropdown.dart';

/// Ring-buffer logs with server-side level filtering and server/kernel source
/// filtering. Polling runs only while this IndexedStack page is active.
class LogsPage extends StatefulWidget {
  const LogsPage({
    super.key,
    required this.client,
    this.active = false,
    this.onOpenSettings,
  });

  final ApiClient client;
  final bool active;
  final VoidCallback? onOpenSettings;

  @override
  State<LogsPage> createState() => _LogsPageState();
}

class _LogsPageState extends State<LogsPage> {
  static const _pollInterval = Duration(milliseconds: 1500);
  static const _levelOptions = ['all', 'info', 'warn', 'error'];
  static const _levelLabels = {
    'all': '全部级别',
    'info': 'info',
    'warn': 'warn',
    'error': 'error',
  };

  final List<LogEntry> _entries = [];
  final ScrollController _scroll = ScrollController();
  Timer? _timer;
  int _after = 0;
  String _level = 'all';
  String _source = 'all';
  bool _follow = true;
  bool _autoPaused = false;
  bool _loading = true;
  Object? _error;

  @override
  void initState() {
    super.initState();
    _scroll.addListener(_onUserScroll);
    _reload();
  }

  @override
  void didUpdateWidget(LogsPage oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.active != widget.active) _syncTimer();
  }

  @override
  void dispose() {
    _timer?.cancel();
    _scroll.dispose();
    super.dispose();
  }

  void _syncTimer() {
    if (widget.active && _timer == null && _error == null) {
      _timer = Timer.periodic(_pollInterval, (_) => _poll());
    } else if (!widget.active && _timer != null) {
      _timer?.cancel();
      _timer = null;
    }
  }

  Future<void> _reload() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final (entries, next) = await widget.client.fetchLogs(
        after: 0,
        level: _level,
      );
      if (!mounted) return;
      setState(() {
        _entries
          ..clear()
          ..addAll(entries);
        _after = next;
        _loading = false;
      });
      _followToEnd();
      _syncTimer();
    } catch (error) {
      if (!mounted) return;
      setState(() {
        _error = error;
        _loading = false;
      });
    }
  }

  Future<void> _poll() async {
    try {
      final (entries, next) = await widget.client.fetchLogs(
        after: _after,
        level: _level,
      );
      if (!mounted) return;
      setState(() {
        _entries.addAll(entries);
        if (_entries.length > 2000) {
          _entries.removeRange(0, _entries.length - 2000);
        }
        _after = next;
      });
      _followToEnd();
    } catch (_) {
      // Keep the last visible buffer; the next poll retries transient failures.
    }
  }

  void _followToEnd() {
    if (!_follow) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || !_scroll.hasClients) return;
      _scroll.jumpTo(_scroll.position.maxScrollExtent);
    });
  }

  void _onUserScroll() {
    if (!_scroll.hasClients) return;
    final position = _scroll.position;
    final atEnd = position.pixels >= position.maxScrollExtent - 40;
    if (_follow && !atEnd) {
      setState(() {
        _follow = false;
        _autoPaused = true;
      });
    } else if (!_follow && _autoPaused && atEnd) {
      setState(() {
        _follow = true;
        _autoPaused = false;
      });
    }
  }

  List<String> get _sources {
    final values = <String>{'server', 'kernel'};
    for (final entry in _entries) {
      if (entry.source.isNotEmpty) values.add(entry.source);
    }
    return values.toList();
  }

  List<LogEntry> get _filtered => _entries
      .where((entry) => _source == 'all' || entry.source == _source)
      .toList(growable: false);

  @override
  Widget build(BuildContext context) {
    final t = context.tokens;
    return Column(
      children: [
        PageHeader(
          title: '日志',
          count: _filtered.length,
          trailing: [
            StyledDropdown(
              key: const ValueKey('logs-source'),
              value: _source,
              options: ['all', ..._sources],
              labelOf: (value) => switch (value) {
                'all' => '全部来源',
                'server' => 'server（服务）',
                'kernel' => 'kernel（内核）',
                _ => value,
              },
              onChanged: (value) => setState(() => _source = value ?? 'all'),
              fitContent: true,
            ),
            const SizedBox(width: 8),
            StyledDropdown(
              key: const ValueKey('logs-level'),
              value: _level,
              options: _levelOptions,
              labelOf: (value) => _levelLabels[value] ?? value,
              onChanged: (value) {
                setState(() => _level = value ?? 'all');
                _reload();
              },
              fitContent: true,
            ),
            const SizedBox(width: 8),
            Tooltip(
              message: _follow ? '自动跟随：开' : '自动跟随：关',
              child: OutlinedButton.icon(
                style: OutlinedButton.styleFrom(
                  foregroundColor: _follow ? t.primaryInk : null,
                ),
                onPressed: () {
                  setState(() {
                    _follow = !_follow;
                    _autoPaused = false;
                  });
                  if (_follow) _followToEnd();
                },
                icon: Icon(
                  _follow
                      ? Icons.vertical_align_bottom_rounded
                      : Icons.pause_circle_outline_rounded,
                  size: 15,
                ),
                label: const Text('跟随'),
              ),
            ),
            const SizedBox(width: 8),
            OutlinedButton.icon(
              key: const ValueKey('logs-reload'),
              onPressed: _reload,
              icon: const Icon(Icons.refresh, size: 15),
              label: const Text('刷新'),
            ),
          ],
        ),
        Expanded(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(24, 0, 24, 20),
            child: _body(t),
          ),
        ),
      ],
    );
  }

  Widget _body(AppTokens t) {
    if (_loading) return const Center(child: CircularProgressIndicator());
    if (_error != null) {
      return ErrorPanel(
        error: _error!,
        onRetry: _reload,
        onOpenSettings: widget.onOpenSettings,
      );
    }
    final rows = _filtered;
    if (rows.isEmpty) {
      return Center(
        child: Text(
          _entries.isEmpty ? '暂无日志条目，服务产生事件后会自动出现' : '当前筛选条件下暂无日志',
          style: TextStyle(fontSize: 13, color: t.faint),
        ),
      );
    }
    return Card(
      clipBehavior: Clip.antiAlias,
      child: Column(
        children: [
          Container(
            padding: const EdgeInsets.fromLTRB(16, 8, 16, 8),
            color: t.bg,
            child: const Row(
              children: [
                SizedBox(
                  width: 64,
                  child: Text(
                    '时间',
                    style: TextStyle(fontSize: 11, fontWeight: FontWeight.w600),
                  ),
                ),
                SizedBox(width: 12),
                SizedBox(
                  width: 52,
                  child: Text(
                    '级别',
                    style: TextStyle(fontSize: 11, fontWeight: FontWeight.w600),
                  ),
                ),
                SizedBox(width: 12),
                SizedBox(
                  width: 68,
                  child: Text(
                    '来源',
                    style: TextStyle(fontSize: 11, fontWeight: FontWeight.w600),
                  ),
                ),
                SizedBox(width: 12),
                Text(
                  '内容',
                  style: TextStyle(fontSize: 11, fontWeight: FontWeight.w600),
                ),
              ],
            ),
          ),
          const Divider(height: 1),
          Expanded(
            child: ListView.separated(
              controller: _scroll,
              padding: const EdgeInsets.symmetric(vertical: 6),
              itemCount: rows.length,
              separatorBuilder: (_, _) =>
                  const Divider(height: 1, indent: 16, endIndent: 16),
              itemBuilder: (_, index) => _row(t, rows[index]),
            ),
          ),
        ],
      ),
    );
  }

  Widget _row(AppTokens t, LogEntry entry) {
    final at = entry.at.toLocal();
    final time =
        '${at.hour.toString().padLeft(2, '0')}:${at.minute.toString().padLeft(2, '0')}:${at.second.toString().padLeft(2, '0')}';
    final (badgeBackground, badgeForeground) = switch (entry.level) {
      'warn' => (t.warn.withValues(alpha: .14), t.warn),
      'error' => (t.dangerSoft, t.danger),
      _ => (t.bg, t.dim),
    };
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 5, 16, 5),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
            width: 64,
            child: Text(
              time,
              style: TextStyle(
                fontSize: 11.5,
                color: t.faint,
                fontFamily: AppConst.fontMono,
              ),
            ),
          ),
          const SizedBox(width: 12),
          SizedBox(
            width: 52,
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
              decoration: BoxDecoration(
                color: badgeBackground,
                borderRadius: BorderRadius.circular(6),
              ),
              child: Text(
                entry.level,
                style: TextStyle(
                  fontSize: 10.5,
                  fontWeight: FontWeight.w600,
                  color: badgeForeground,
                  fontFamily: AppConst.fontMono,
                ),
              ),
            ),
          ),
          const SizedBox(width: 12),
          SizedBox(
            width: 68,
            child: Text(
              entry.source,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                fontSize: 11.5,
                color: t.dim,
                fontFamily: AppConst.fontMono,
              ),
            ),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: SelectableText(
              entry.msg,
              style: TextStyle(fontSize: 12.5, color: t.ink, height: 1.45),
            ),
          ),
        ],
      ),
    );
  }
}
