import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../api_client.dart';
import '../models.dart';
import '../theme.dart';
import '../ui/confirm_dialog.dart';
import '../ui/feedback.dart';
import '../ui/hover_card.dart';
import '../ui/page_header.dart';
import '../ui/top_toast.dart';
import 'egress_form.dart';

class EgressesPage extends StatefulWidget {
  const EgressesPage({
    super.key,
    required this.client,
    required this.onOpenSettings,
    this.onOpenSubscriptions,
    this.active = false,
  });

  final ApiClient client;
  final VoidCallback onOpenSettings;
  final VoidCallback? onOpenSubscriptions;
  final bool active;

  @override
  State<EgressesPage> createState() => _EgressesPageState();
}

class _EgressesPageState extends State<EgressesPage> {
  late Future<(List<Egress>, List<Subscription>)> _future = _load();
  (List<Egress>, List<Subscription>)? _lastData;
  final _testing = <String>{};
  final _copying = <String>{};
  EgressForm? _form;

  @override
  void didUpdateWidget(EgressesPage oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!oldWidget.active && widget.active) _reload();
  }

  Future<(List<Egress>, List<Subscription>)> _load() async {
    final egresses = await widget.client.listEgresses();
    final subscriptions = await widget.client.listSubscriptions();
    return (egresses, subscriptions);
  }

  void _reload() {
    if (!mounted) return;
    setState(() {
      _future = _load();
    });
  }

  void _closeForm(bool saved) {
    setState(() => _form = null);
    if (saved) _reload();
  }

  Future<void> _add() async {
    final subscriptions = _lastData?.$2 ?? const <Subscription>[];
    if (subscriptions.isEmpty) {
      final go = await showDialog<bool>(
        context: context,
        builder: (context) => AlertDialog(
          title: const Text('先添加订阅'),
          content: const Text('创建出口前，需要先在“订阅”页添加并解析一个订阅。'),
          actions: [
            TextButton(
              onPressed: () => Navigator.of(context).pop(false),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: () => Navigator.of(context).pop(true),
              child: const Text('前往订阅'),
            ),
          ],
        ),
      );
      if (go == true && mounted) widget.onOpenSubscriptions?.call();
      return;
    }
    setState(() {
      _form = EgressForm(
        client: widget.client,
        subscriptions: subscriptions,
        initialSubscriptionId: subscriptions.length == 1
            ? subscriptions.single.id
            : '',
        onDone: _closeForm,
      );
    });
  }

  void _edit(Egress egress) {
    final subscriptions = _lastData?.$2 ?? const <Subscription>[];
    final allSubscriptions = <Subscription>[
      ...subscriptions,
      if (!subscriptions.any((item) => item.id == egress.subscriptionId))
        Subscription(
          id: egress.subscriptionId,
          name: egress.subscriptionName.isEmpty
              ? egress.subscriptionId
              : egress.subscriptionName,
        ),
    ];
    setState(() {
      _form = EgressForm(
        client: widget.client,
        subscriptions: allSubscriptions,
        editing: egress,
        onDone: _closeForm,
      );
    });
  }

  Future<void> _test(Egress egress) async {
    setState(() => _testing.add(egress.id));
    try {
      final result = await widget.client.testEgress(egress.id);
      if (!mounted) return;
      _reload();
      await showDialog<void>(
        context: context,
        builder: (context) => AlertDialog(
          key: const ValueKey('egress-test-result'),
          title: Text('出口测试 · ${egress.name}'),
          content: SizedBox(
            width: 520,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                _ProbeRow(label: 'HTTP', result: result.http),
                const SizedBox(height: 12),
                _ProbeRow(label: 'SOCKS5', result: result.socks5),
              ],
            ),
          ),
          actions: [
            FilledButton(
              onPressed: () => Navigator.of(context).pop(),
              child: const Text('知道了'),
            ),
          ],
        ),
      );
    } catch (error) {
      if (mounted) showError(context, error);
    } finally {
      if (mounted) setState(() => _testing.remove(egress.id));
    }
  }

  Future<void> _copy(Egress egress, {required bool socks5}) async {
    final operation = '${egress.id}:${socks5 ? 'socks5' : 'http'}';
    if (_copying.contains(operation)) return;
    setState(() => _copying.add(operation));
    try {
      final endpoint = await widget.client.getEndpoint(
        egress.id,
        reveal: true,
      );
      final address = socks5 ? endpoint.socks5Url : endpoint.httpUrl;
      if (address.isEmpty) throw const FormatException('服务端未返回接入地址');
      await Clipboard.setData(ClipboardData(text: address));
      if (mounted) {
        TopToast.show(context, '${socks5 ? 'SOCKS5' : 'HTTP'} 地址已复制');
      }
    } catch (error) {
      if (mounted) showError(context, error);
    } finally {
      if (mounted) setState(() => _copying.remove(operation));
    }
  }

  Future<void> _delete(Egress egress) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (_) => ConfirmDialog(
        title: '删除出口 ${egress.name}？',
        message: '监听端口与凭据将立即失效，删除后不可恢复。',
      ),
    );
    if (confirmed != true) return;
    try {
      await widget.client.deleteEgress(egress.id);
      if (!mounted) return;
      TopToast.show(context, '已删除出口 ${egress.name}');
      _reload();
    } catch (error) {
      if (mounted) showError(context, error);
    }
  }

  @override
  Widget build(BuildContext context) {
    final form = _form;
    if (form != null) return form;
    return FutureBuilder<(List<Egress>, List<Subscription>)>(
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
        final egresses = data.$1;
        return Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            PageHeader(
              title: '出口',
              count: egresses.length,
              trailing: [
                OutlinedButton.icon(
                  key: const ValueKey('egresses-reload'),
                  onPressed: _reload,
                  icon: const Icon(Icons.refresh, size: 16),
                  label: const Text('刷新'),
                ),
                const SizedBox(width: 8),
                FilledButton.icon(
                  key: const ValueKey('egress-add'),
                  onPressed: _add,
                  icon: const Icon(Icons.add, size: 16),
                  label: const Text('创建出口'),
                ),
              ],
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(24, 0, 24, 16),
              child: Text(
                '每个 mixed 入站仅路由到绑定节点；复制地址时才会请求完整凭据',
                style: TextStyle(fontSize: 12.5, color: context.tokens.faint),
              ),
            ),
            Expanded(
              child: egresses.isEmpty
                  ? _empty()
                  : ListView.separated(
                      padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
                      itemCount: egresses.length,
                      separatorBuilder: (_, _) => const SizedBox(height: 12),
                      itemBuilder: (context, index) => _card(egresses[index]),
                    ),
            ),
          ],
        );
      },
    );
  }

  Widget _empty() {
    return Center(
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(Icons.alt_route_outlined, size: 38, color: context.tokens.faint),
          const SizedBox(height: 12),
          Text(
            '还没有出口。从订阅选择节点并生成独立代理凭据。',
            style: TextStyle(color: context.tokens.faint),
          ),
          const SizedBox(height: 18),
          FilledButton.icon(
            onPressed: _add,
            icon: const Icon(Icons.add, size: 16),
            label: const Text('创建出口'),
          ),
        ],
      ),
    );
  }

  Widget _card(Egress egress) {
    final t = context.tokens;
    return HoverCard(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Container(
                  width: 36,
                  height: 36,
                  decoration: BoxDecoration(
                    color: t.primarySoft,
                    borderRadius: BorderRadius.circular(10),
                  ),
                  child: Icon(
                    Icons.alt_route_outlined,
                    size: 19,
                    color: t.primaryInk,
                  ),
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: Tooltip(
                    message: egress.name,
                    child: Text(
                      egress.name,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        fontSize: 15,
                        fontWeight: FontWeight.w600,
                        color: t.ink,
                      ),
                    ),
                  ),
                ),
                _StatusBadge(egress: egress),
              ],
            ),
            const SizedBox(height: 9),
            Wrap(
              spacing: 18,
              runSpacing: 5,
              children: [
                Text(
                  '端口 ${egress.listenPort}',
                  style: TextStyle(fontSize: 12.5, color: t.dim),
                ),
                Text(
                  '${egress.subscriptionName} · ${egress.nodeName}',
                  style: TextStyle(fontSize: 12.5, color: t.dim),
                ),
                Text(
                  egress.nodeType,
                  style: TextStyle(fontSize: 12, color: t.violet),
                ),
                Text(
                  '用户 ${egress.username}',
                  style: TextStyle(fontSize: 12, color: t.faint),
                ),
              ],
            ),
            const SizedBox(height: 12),
            Wrap(
              spacing: 7,
              runSpacing: 7,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                BusyButton(
                  key: ValueKey('egress-test-${egress.id}'),
                  busy: _testing.contains(egress.id),
                  onPressed: () => _test(egress),
                  style: FilledButton.styleFrom(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 12,
                      vertical: 9,
                    ),
                  ),
                  child: const Text('测试'),
                ),
                OutlinedButton.icon(
                  key: ValueKey('egress-copy-http-${egress.id}'),
                  onPressed: _copying.contains('${egress.id}:http')
                      ? null
                      : () => _copy(egress, socks5: false),
                  icon: const Icon(Icons.copy_outlined, size: 15),
                  label: const Text('复制 HTTP'),
                ),
                OutlinedButton.icon(
                  key: ValueKey('egress-copy-socks5-${egress.id}'),
                  onPressed: _copying.contains('${egress.id}:socks5')
                      ? null
                      : () => _copy(egress, socks5: true),
                  icon: const Icon(Icons.copy_outlined, size: 15),
                  label: const Text('复制 SOCKS5'),
                ),
                IconButton(
                  key: ValueKey('egress-edit-${egress.id}'),
                  tooltip: '编辑',
                  onPressed: () => _edit(egress),
                  icon: Icon(Icons.edit_outlined, size: 18, color: t.faint),
                ),
                IconButton(
                  key: ValueKey('egress-delete-${egress.id}'),
                  tooltip: '删除',
                  onPressed: () => _delete(egress),
                  icon: Icon(Icons.delete_outline, size: 18, color: t.faint),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

class _StatusBadge extends StatelessWidget {
  const _StatusBadge({required this.egress});
  final Egress egress;

  @override
  Widget build(BuildContext context) {
    final t = context.tokens;
    final (label, color) = switch (egress.status) {
      'ready' => ('就绪', t.success),
      'disabled' => ('已停用', t.faint),
      'node_missing' => ('节点失效', t.danger),
      'kernel_unavailable' => ('内核不可用', t.danger),
      'test_failed' => ('测试失败', t.warnInk),
      _ => ('未测试', t.faint),
    };
    return Container(
      key: ValueKey('egress-status-${egress.id}'),
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
      decoration: BoxDecoration(
        color: color.withValues(alpha: .09),
        borderRadius: BorderRadius.circular(7),
      ),
      child: Text(label, style: TextStyle(fontSize: 11.5, color: color)),
    );
  }
}

class _ProbeRow extends StatelessWidget {
  const _ProbeRow({required this.label, required this.result});
  final String label;
  final ProbeResult result;

  @override
  Widget build(BuildContext context) {
    final t = context.tokens;
    final color = result.ok ? t.success : t.danger;
    return Container(
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: color.withValues(alpha: .07),
        borderRadius: BorderRadius.circular(9),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(
            result.ok ? Icons.check_circle_outline : Icons.error_outline,
            size: 18,
            color: color,
          ),
          const SizedBox(width: 10),
          SizedBox(
            width: 62,
            child: Text(
              label,
              style: TextStyle(fontWeight: FontWeight.w600, color: t.ink),
            ),
          ),
          Expanded(
            child: SelectableText(
              result.ok
                  ? '${result.latencyMs} ms'
                  : result.error.isEmpty
                  ? '测试失败'
                  : result.error,
              style: TextStyle(fontSize: 12.5, color: color),
            ),
          ),
        ],
      ),
    );
  }
}
