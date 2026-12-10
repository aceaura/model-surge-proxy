import 'dart:async';

import 'package:flutter/material.dart';

import '../api_client.dart';
import '../models.dart';
import '../theme.dart';
import '../ui/feedback.dart';
import '../ui/page_header.dart';
import '../ui/styled_dropdown.dart';
import '../ui/top_toast.dart';

class NodesPage extends StatefulWidget {
  const NodesPage({
    super.key,
    required this.client,
    required this.subscription,
    required this.onBack,
    required this.onCreateEgress,
  });

  final ApiClient client;
  final Subscription subscription;
  final VoidCallback onBack;
  final ValueChanged<Node> onCreateEgress;

  @override
  State<NodesPage> createState() => _NodesPageState();
}

class _NodesPageState extends State<NodesPage> {
  final _search = TextEditingController();
  Timer? _debounce;
  late Subscription _subscription = widget.subscription;
  List<Node> _nodes = const [];
  final _types = <String>{};
  String _type = '';
  Object? _error;
  bool _loading = true;
  bool _refreshing = false;
  int _searchGeneration = 0;
  int _delayGeneration = 0;
  final _delaying = <String>{};

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void didUpdateWidget(NodesPage oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.subscription.id != widget.subscription.id) {
      _subscription = widget.subscription;
      _search.clear();
      _type = '';
      _types.clear();
      _load();
    }
  }

  @override
  void dispose() {
    _debounce?.cancel();
    ++_searchGeneration;
    ++_delayGeneration;
    _search.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    final generation = ++_searchGeneration;
    ++_delayGeneration;
    setState(() {
      _loading = true;
      _error = null;
      _delaying.clear();
    });
    try {
      final nodes = await widget.client.listNodes(
        _subscription.id,
        q: _search.text.trim(),
        type: _type,
      );
      if (!mounted || generation != _searchGeneration) return;
      setState(() {
        _nodes = nodes;
        _types.addAll(
          nodes.map((node) => node.type).where((type) => type.isNotEmpty),
        );
        _loading = false;
      });
    } catch (error) {
      if (!mounted || generation != _searchGeneration) return;
      if (_nodes.isNotEmpty) {
        setState(() => _loading = false);
        showError(context, error);
      } else {
        setState(() {
          _error = error;
          _loading = false;
        });
      }
    }
  }

  void _onSearch(String _) {
    _debounce?.cancel();
    _debounce = Timer(const Duration(milliseconds: 300), _load);
  }

  Future<void> _refresh() async {
    if (_refreshing) return;
    setState(() => _refreshing = true);
    try {
      final saved = await widget.client.refreshSubscription(_subscription.id);
      if (!mounted) return;
      setState(() => _subscription = saved);
      TopToast.show(context, '订阅已更新 · ${saved.nodeCount} 个节点');
      await _load();
    } catch (error) {
      if (mounted) showError(context, error);
    } finally {
      if (mounted) setState(() => _refreshing = false);
    }
  }

  Future<void> _delay(List<String> names) async {
    if (names.isEmpty) return;
    final generation = ++_delayGeneration;
    setState(() {
      _delaying
        ..clear()
        ..addAll(names);
    });
    try {
      final results = await widget.client.delayNodes(_subscription.id, names);
      if (!mounted || generation != _delayGeneration) return;
      setState(() {
        _nodes = [
          for (final node in _nodes)
            if (results[node.name] case final result?)
              node.copyWith(
                latencyMs: result.ok ? result.latencyMs : null,
                clearLatency: !result.ok,
                timedOut:
                    !result.ok &&
                    RegExp(
                      'timeout|timed out|超时',
                      caseSensitive: false,
                    ).hasMatch(result.error),
                error: result.error,
              )
            else
              node,
        ];
      });
    } catch (error) {
      if (mounted && generation == _delayGeneration) showError(context, error);
    } finally {
      if (mounted && generation == _delayGeneration) {
        setState(() => _delaying.removeAll(names));
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final t = context.tokens;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        PageHeader(
          crumb: '订阅',
          onCrumbTap: widget.onBack,
          title: _subscription.name,
          count: _loading ? null : _nodes.length,
          trailing: [
            SizedBox(
              width: 240,
              child: TextField(
                key: const ValueKey('nodes-search'),
                controller: _search,
                onChanged: _onSearch,
                decoration: const InputDecoration(
                  border: OutlineInputBorder(),
                  prefixIcon: Icon(Icons.search, size: 18),
                  hintText: '搜索节点名称',
                ),
              ),
            ),
            const SizedBox(width: 8),
            BusyButton(
              key: const ValueKey('nodes-refresh'),
              busy: _refreshing,
              onPressed: _refresh,
              child: const Text('立即更新'),
            ),
          ],
        ),
        Padding(
          padding: const EdgeInsets.fromLTRB(24, 0, 24, 12),
          child: Row(
            children: [
              StyledDropdown(
                key: const ValueKey('nodes-type'),
                value: _type,
                options: ['', ..._types],
                fitContent: true,
                labelOf: (type) => type.isEmpty ? '全部类型' : type,
                decoration: const InputDecoration(border: OutlineInputBorder()),
                onChanged: (value) {
                  if (value == null) return;
                  setState(() => _type = value);
                  _load();
                },
              ),
              const Spacer(),
              BusyButton(
                key: const ValueKey('nodes-delay-visible'),
                busy: _delaying.isNotEmpty,
                onPressed: () =>
                    _delay(_nodes.map((node) => node.name).toList()),
                style: FilledButton.styleFrom(
                  backgroundColor: t.primarySoft,
                  foregroundColor: t.primaryInk,
                ),
                child: const Text('测速可见节点'),
              ),
            ],
          ),
        ),
        _tableHeader(),
        Expanded(child: _body()),
      ],
    );
  }

  Widget _tableHeader() {
    final style = TextStyle(
      fontSize: 12,
      fontWeight: FontWeight.w600,
      color: context.tokens.faint,
    );
    return Container(
      height: 38,
      margin: const EdgeInsets.symmetric(horizontal: 24),
      padding: const EdgeInsets.symmetric(horizontal: 14),
      decoration: BoxDecoration(
        color: context.tokens.bg,
        border: Border.all(color: context.tokens.border),
        borderRadius: const BorderRadius.vertical(top: Radius.circular(10)),
      ),
      child: Row(
        children: [
          Expanded(flex: 5, child: Text('名称', style: style)),
          Expanded(flex: 2, child: Text('类型', style: style)),
          Expanded(flex: 2, child: Text('延迟', style: style)),
          SizedBox(width: 238, child: Text('操作', style: style)),
        ],
      ),
    );
  }

  Widget _body() {
    if (_loading && _nodes.isEmpty) {
      return const Center(child: CircularProgressIndicator());
    }
    if (_error != null && _nodes.isEmpty) {
      return ErrorPanel(error: _error!, onRetry: _load);
    }
    if (_nodes.isEmpty) {
      return Center(
        child: Text(
          _search.text.isEmpty && _type.isEmpty ? '订阅中暂无节点' : '没有匹配的节点',
          style: TextStyle(color: context.tokens.faint),
        ),
      );
    }
    return Padding(
      padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
      child: Container(
        decoration: BoxDecoration(
          border: Border(
            left: BorderSide(color: context.tokens.border),
            right: BorderSide(color: context.tokens.border),
            bottom: BorderSide(color: context.tokens.border),
          ),
          borderRadius: const BorderRadius.vertical(bottom: Radius.circular(10)),
        ),
        clipBehavior: Clip.antiAlias,
        child: ListView.builder(
          key: const ValueKey('nodes-list'),
          itemCount: _nodes.length,
          itemBuilder: (context, index) => _row(_nodes[index], index),
        ),
      ),
    );
  }

  Widget _row(Node node, int index) {
    final t = context.tokens;
    final latency = node.timedOut
        ? '超时'
        : node.latencyMs != null
        ? '${node.latencyMs} ms'
        : node.error.isNotEmpty
        ? '失败'
        : '未测速';
    final latencyColor = node.timedOut || node.error.isNotEmpty
        ? t.warnInk
        : node.latencyMs != null
        ? t.success
        : t.faint;
    return Container(
      key: ValueKey('node-row-${node.name}'),
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      decoration: BoxDecoration(
        color: index.isEven ? Colors.transparent : t.bg.withValues(alpha: .45),
        border: Border(bottom: BorderSide(color: t.border)),
      ),
      child: Row(
        children: [
          Expanded(
            flex: 5,
            child: Tooltip(
              message: node.name,
              child: Text(
                node.name,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(fontSize: 13, color: t.ink),
              ),
            ),
          ),
          Expanded(
            flex: 2,
            child: Text(
              node.type,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(fontSize: 12, color: t.violet),
            ),
          ),
          Expanded(
            flex: 2,
            child: _delaying.contains(node.name)
                ? const SizedBox(
                    width: 16,
                    height: 16,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  )
                : Tooltip(
                    message: node.error,
                    child: Text(
                      latency,
                      style: TextStyle(fontSize: 12, color: latencyColor),
                    ),
                  ),
          ),
          SizedBox(
            width: 238,
            child: Wrap(
              spacing: 2,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                TextButton(
                  key: ValueKey('node-delay-${node.name}'),
                  onPressed: _delaying.contains(node.name)
                      ? null
                      : () => _delay([node.name]),
                  child: Text(node.timedOut ? '重试' : '测速'),
                ),
                TextButton(
                  key: ValueKey('node-create-egress-${node.name}'),
                  onPressed: () => widget.onCreateEgress(node),
                  child: const Text('建出口'),
                ),
                if (node.hasEgress)
                  Tooltip(
                    message: '出口 ID：${node.egressIds.join('、')}',
                    child: Text(
                      '已建 ${node.egressIds.length}',
                      style: TextStyle(fontSize: 11.5, color: t.success),
                    ),
                  ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
