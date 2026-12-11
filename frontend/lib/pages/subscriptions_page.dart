import 'package:flutter/material.dart';

import '../api_client.dart';
import '../models.dart';
import '../theme.dart';
import '../ui/confirm_dialog.dart';
import '../ui/feedback.dart';
import '../ui/hover_card.dart';
import '../ui/page_header.dart';
import '../ui/summary_band.dart';
import '../ui/top_toast.dart';
import 'egress_form.dart';
import 'nodes_page.dart';
import 'subscription_form.dart';

class SubscriptionsPage extends StatefulWidget {
  const SubscriptionsPage({
    super.key,
    required this.client,
    required this.onOpenSettings,
    this.active = false,
  });

  final ApiClient client;
  final VoidCallback onOpenSettings;
  final bool active;

  @override
  State<SubscriptionsPage> createState() => _SubscriptionsPageState();
}

class _SubscriptionsPageState extends State<SubscriptionsPage> {
  late Future<List<Subscription>> _future = _load();
  List<Subscription>? _lastData;
  final _refreshing = <String>{};
  final _searchController = TextEditingController();
  String _query = '';
  SubscriptionForm? _form;
  EgressForm? _egressForm;
  Subscription? _nodesFor;

  @override
  void dispose() {
    _searchController.dispose();
    super.dispose();
  }

  @override
  void didUpdateWidget(SubscriptionsPage oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!oldWidget.active && widget.active) _reload();
  }

  Future<List<Subscription>> _load() => widget.client.listSubscriptions();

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

  void _add() {
    setState(() {
      _form = SubscriptionForm(client: widget.client, onDone: _closeForm);
    });
  }

  void _edit(Subscription subscription) {
    setState(() {
      _form = SubscriptionForm(
        client: widget.client,
        editing: subscription,
        onDone: _closeForm,
      );
    });
  }

  Future<void> _refresh(Subscription subscription) async {
    setState(() => _refreshing.add(subscription.id));
    try {
      final saved = await widget.client.refreshSubscription(subscription.id);
      if (!mounted) return;
      TopToast.show(context, '${subscription.name} 已更新 · ${saved.nodeCount} 个节点');
      _reload();
    } catch (error) {
      if (mounted) {
        showError(context, error);
        _reload();
      }
    } finally {
      if (mounted) setState(() => _refreshing.remove(subscription.id));
    }
  }

  Future<void> _delete(Subscription subscription) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (_) => ConfirmDialog(
        title: '删除订阅 ${subscription.name}？',
        message: subscription.egressCount == 0
            ? '删除后不可恢复。'
            : '当前有 ${subscription.egressCount} 个出口引用；若仍被引用，服务端会拒绝删除。',
      ),
    );
    if (confirmed != true) return;
    try {
      await widget.client.deleteSubscription(subscription.id);
      if (!mounted) return;
      TopToast.show(context, '已删除订阅 ${subscription.name}');
      _reload();
    } on InUseException catch (error) {
      if (!mounted) return;
      await showDialog<void>(
        context: context,
        builder: (context) => AlertDialog(
          title: Text('无法删除 ${subscription.name}'),
          content: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(error.message),
              const SizedBox(height: 12),
              const Text('引用出口：', style: TextStyle(fontWeight: FontWeight.w600)),
              for (final ref in error.refs) Text('• $ref'),
            ],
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
    }
  }

  @override
  Widget build(BuildContext context) {
    final egressForm = _egressForm;
    if (egressForm != null) return egressForm;
    final nodesFor = _nodesFor;
    if (nodesFor != null) {
      return NodesPage(
        client: widget.client,
        subscription: nodesFor,
        onBack: () {
          setState(() => _nodesFor = null);
          _reload();
        },
        onCreateEgress: (node) {
          setState(() {
            _egressForm = EgressForm(
              client: widget.client,
              subscriptions: [nodesFor],
              initialSubscriptionId: nodesFor.id,
              initialNodeName: node.name,
              onDone: (saved) {
                setState(() => _egressForm = null);
                if (saved) TopToast.show(context, '出口已创建，可在“出口”页测试或复制地址');
              },
            );
          });
        },
      );
    }
    final form = _form;
    if (form != null) return form;
    return FutureBuilder<List<Subscription>>(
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
        final subscriptions = _lastData;
        if (subscriptions == null) {
          return const Center(child: CircularProgressIndicator());
        }
        final keywords = _query
            .toLowerCase()
            .split(RegExp(r'\s+'))
            .where((k) => k.isNotEmpty)
            .toList();
        bool hit(Subscription s) {
          final fields = [
            s.name.toLowerCase(),
            s.urlHost.toLowerCase(),
            s.autoUpdate ? '自动更新' : '手动更新',
            if (s.lastError.isNotEmpty) '更新异常',
          ];
          return keywords.every((k) => fields.any((f) => f.contains(k)));
        }

        final visible =
            subscriptions.where((s) => keywords.isEmpty || hit(s)).toList();
        final autoCount = subscriptions.where((s) => s.autoUpdate).length;
        final errorCount =
            subscriptions.where((s) => s.lastError.isNotEmpty).length;
        final header = PageHeader(
          title: '订阅',
          trailing: [
            FilledButton.icon(
              key: const ValueKey('subscription-add'),
              onPressed: _add,
              icon: const Icon(Icons.add, size: 16),
              label: const Text('添加订阅'),
            ),
          ],
        );
        final band = SummaryBand(
          summary: '已配置 ${subscriptions.length} 个订阅',
          stats: [
            BandStat(
              label: '自动更新',
              count: autoCount,
              colorKey: '自动更新',
            ),
            BandStat(
              label: '手动更新',
              count: subscriptions.length - autoCount,
              colorKey: '手动更新',
            ),
            if (errorCount > 0)
              BandStat(
                label: '更新异常',
                count: errorCount,
                colorKey: '更新异常',
              ),
          ],
          searchHint: '搜索订阅名称或域名，空格分隔多关键字取交集',
          controller: _searchController,
          clickableStats: true,
          onSearch: (v) => setState(() => _query = v),
        );
        // 空态相对整个页面区域居中(含页头与摘要带占位),
        // 只在剩余列表区居中会明显偏下。
        if (subscriptions.isEmpty) {
          return Stack(
            fit: StackFit.expand,
            children: [
              Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [header, band],
              ),
              Positioned.fill(
                child: Center(
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.center,
                    children: [
                      Icon(
                        Icons.cloud_sync_outlined,
                        size: 38,
                        color: context.tokens.faint,
                      ),
                      const SizedBox(height: 12),
                      Text(
                        '还没有订阅。添加后即可浏览节点并创建独立出口。',
                        style: TextStyle(color: context.tokens.faint),
                      ),
                      const SizedBox(height: 16),
                      Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          FilledButton.icon(
                            onPressed: _add,
                            icon: const Icon(Icons.add, size: 16),
                            label: const Text('添加订阅'),
                          ),
                          const SizedBox(width: 8),
                          OutlinedButton.icon(
                            key: const ValueKey('subscriptions-reload'),
                            onPressed: _reload,
                            icon: const Icon(Icons.refresh, size: 16),
                            label: const Text('刷新列表'),
                          ),
                        ],
                      ),
                    ],
                  ),
                ),
              ),
            ],
          );
        }
        return Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            header,
            band,
            Expanded(
              child: visible.isEmpty
                  ? Center(
                      child: Text(
                        '没有匹配的订阅。',
                        style: TextStyle(color: context.tokens.faint),
                      ),
                    )
                  : ListView.separated(
                      padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
                      itemCount: visible.length,
                      separatorBuilder: (_, _) => const SizedBox(height: 12),
                      itemBuilder: (context, index) =>
                          _subscriptionCard(visible[index]),
                    ),
            ),
          ],
        );
      },
    );
  }

  Widget _action(
    IconData icon,
    String tooltip,
    VoidCallback onPressed,
    AppTokens t, {
    Key? key,
  }) {
    return IconButton(
      key: key,
      tooltip: tooltip,
      icon: Icon(icon, size: 18, color: t.faint),
      splashRadius: 18,
      visualDensity: VisualDensity.compact,
      onPressed: onPressed,
    );
  }

  Widget _badge(String label, Color color) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
      decoration: BoxDecoration(
        color: color.withValues(alpha: .09),
        borderRadius: BorderRadius.circular(7),
      ),
      child: Text(
        label,
        style: TextStyle(fontSize: 11.5, fontWeight: FontWeight.w500, color: color),
      ),
    );
  }

  Widget _subscriptionCard(Subscription subscription) {
    final t = context.tokens;
    return HoverCard(
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Container(
                  width: 36,
                  height: 36,
                  decoration: BoxDecoration(
                    color: t.violet.withValues(alpha: .10),
                    borderRadius: BorderRadius.circular(10),
                  ),
                  child: Icon(
                    Icons.cloud_sync_outlined,
                    size: 19,
                    color: t.violet,
                  ),
                ),
                const SizedBox(width: 13),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          Flexible(
                            child: Tooltip(
                              message: subscription.name,
                              child: Text(
                                subscription.name,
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
                          const SizedBox(width: 8),
                          _badge(
                            subscription.autoUpdate ? '自动更新' : '手动更新',
                            subscription.autoUpdate ? t.primaryInk : t.faint,
                          ),
                          if (subscription.lastError.isNotEmpty) ...[
                            const SizedBox(width: 6),
                            _badge('更新异常', t.warnInk),
                          ],
                        ],
                      ),
                      const SizedBox(height: 4),
                      Text(
                        [
                          '节点 ${subscription.nodeCount} 个',
                          '出口 ${subscription.egressCount} 个',
                          '最近更新 ${_formatTime(subscription.updatedOkAt)}',
                          '每 ${subscription.intervalMinutes} 分钟',
                          if (subscription.urlHost.isNotEmpty)
                            subscription.urlHost,
                        ].join('   '),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(fontSize: 12, color: t.faint),
                      ),
                    ],
                  ),
                ),
                const SizedBox(width: 8),
                if (_refreshing.contains(subscription.id))
                  IconButton(
                    key: ValueKey('subscription-refresh-${subscription.id}'),
                    tooltip: '更新订阅',
                    visualDensity: VisualDensity.compact,
                    onPressed: null,
                    icon: const SizedBox(
                      width: 18,
                      height: 18,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    ),
                  )
                else
                  _action(
                    Icons.refresh,
                    '更新订阅',
                    () => _refresh(subscription),
                    t,
                    key: ValueKey('subscription-refresh-${subscription.id}'),
                  ),
                _action(
                  Icons.hub_outlined,
                  '浏览节点',
                  () => setState(() => _nodesFor = subscription),
                  t,
                  key: ValueKey('subscription-nodes-${subscription.id}'),
                ),
                _action(
                  Icons.edit_outlined,
                  '编辑',
                  () => _edit(subscription),
                  t,
                  key: ValueKey('subscription-edit-${subscription.id}'),
                ),
                _action(
                  Icons.delete_outline,
                  '删除',
                  () => _delete(subscription),
                  t,
                  key: ValueKey('subscription-delete-${subscription.id}'),
                ),
              ],
            ),
            if (subscription.lastError.isNotEmpty) ...[
              const SizedBox(height: 10),
              Container(
                key: ValueKey('subscription-last-error-${subscription.id}'),
                width: double.infinity,
                padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
                decoration: BoxDecoration(
                  color: t.warnSoft,
                  borderRadius: BorderRadius.circular(8),
                ),
                child: Text(
                  '${subscription.lastError}\n保留上次节点',
                  style: TextStyle(fontSize: 12, color: t.warnInk, height: 1.5),
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}

String _formatTime(DateTime? value) {
  if (value == null) return '尚未更新';
  final local = value.toLocal();
  String two(int number) => number.toString().padLeft(2, '0');
  return '${local.year}-${two(local.month)}-${two(local.day)} '
      '${two(local.hour)}:${two(local.minute)}';
}
