import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:shared_preferences/shared_preferences.dart';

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
  final _toggling = <String>{};
  final _searchController = TextEditingController();
  String _query = '';
  bool _hideDisabled = false;
  static const _hideDisabledStoreKey = 'msp.egresses.hide_disabled';
  EgressForm? _form;

  @override
  void initState() {
    super.initState();
    _restoreHideDisabled();
  }

  @override
  void dispose() {
    _searchController.dispose();
    super.dispose();
  }

  Future<void> _restoreHideDisabled() async {
    try {
      final prefs = await SharedPreferences.getInstance();
      final saved = prefs.getBool(_hideDisabledStoreKey);
      if (!mounted || saved == null || saved == _hideDisabled) return;
      setState(() => _hideDisabled = saved);
    } catch (_) {}
  }

  void _toggleHideDisabled() {
    final hideDisabled = !_hideDisabled;
    setState(() => _hideDisabled = hideDisabled);
    SharedPreferences.getInstance().then(
      (prefs) => prefs.setBool(_hideDisabledStoreKey, hideDisabled),
    );
  }

  Future<void> _toggle(Egress egress) async {
    setState(() => _toggling.add(egress.id));
    try {
      await widget.client.updateEgress(
        egress.id,
        name: egress.name,
        subscriptionId: egress.subscriptionId,
        nodeName: egress.nodeName,
        username: egress.username,
        enabled: !egress.enabled,
      );
      _reload();
    } catch (error) {
      if (mounted) showError(context, error);
    } finally {
      if (mounted) setState(() => _toggling.remove(egress.id));
    }
  }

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
        final keywords = _query
            .toLowerCase()
            .split(RegExp(r'\s+'))
            .where((k) => k.isNotEmpty)
            .toList();
        bool hit(Egress e) {
          final fields = [
            e.name.toLowerCase(),
            e.subscriptionName.toLowerCase(),
            e.nodeName.toLowerCase(),
            e.nodeType.toLowerCase(),
            e.username.toLowerCase(),
            '${e.listenPort}',
            _statusLabel(e),
          ];
          return keywords.every((k) => fields.any((f) => f.contains(k)));
        }

        final visible = egresses
            .where(
              (e) =>
                  (!_hideDisabled || e.enabled) &&
                  (keywords.isEmpty || hit(e)),
            )
            .toList();
        final counts = <String, int>{};
        for (final e in egresses) {
          final label = _statusLabel(e);
          counts[label] = (counts[label] ?? 0) + 1;
        }
        final header = PageHeader(
          title: '出口',
          trailing: [
            FilledButton.icon(
              key: const ValueKey('egress-add'),
              onPressed: _add,
              icon: const Icon(Icons.add, size: 16),
              label: const Text('创建出口'),
            ),
          ],
        );
        final band = SummaryBand(
          summary: '已配置 ${egresses.length} 个出口',
          stats: [
            for (final e in counts.entries)
              BandStat(label: e.key, count: e.value, colorKey: e.key),
          ],
          searchHint: '搜索出口、订阅、节点或端口，空格分隔多关键字取交集',
          controller: _searchController,
          clickableStats: true,
          onSearch: (v) => setState(() => _query = v),
          trailing: IconButton(
            key: const Key('toggle-disabled-egresses'),
            tooltip: _hideDisabled ? '显示已停用出口' : '隐藏已停用出口',
            icon: Icon(
              _hideDisabled
                  ? Icons.visibility_outlined
                  : Icons.visibility_off_outlined,
              size: 18,
              color: context.tokens.faint,
            ),
            splashRadius: 18,
            visualDensity: VisualDensity.compact,
            onPressed: _toggleHideDisabled,
          ),
        );
        // 空态相对整个页面区域居中(含页头与摘要带占位),
        // 只在剩余列表区居中会明显偏下。
        if (egresses.isEmpty) {
          return Stack(
            fit: StackFit.expand,
            children: [
              Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [header, band],
              ),
              Positioned.fill(child: _empty()),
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
                        '没有匹配的出口。',
                        style: TextStyle(color: context.tokens.faint),
                      ),
                    )
                  : ListView.separated(
                      padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
                      itemCount: visible.length,
                      separatorBuilder: (_, _) => const SizedBox(height: 12),
                      itemBuilder: (context, index) => _card(visible[index]),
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

  Widget _card(Egress egress) {
    final t = context.tokens;
    return HoverCard(
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 14),
        child: Row(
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
            const SizedBox(width: 13),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Flexible(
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
                      if (egress.nodeType.isNotEmpty) ...[
                        const SizedBox(width: 8),
                        Container(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 8,
                            vertical: 2,
                          ),
                          decoration: BoxDecoration(
                            color: t.violet.withValues(alpha: .09),
                            borderRadius: BorderRadius.circular(7),
                          ),
                          child: Text(
                            egress.nodeType,
                            style: TextStyle(
                              fontSize: 11.5,
                              fontWeight: FontWeight.w500,
                              color: t.violet,
                            ),
                          ),
                        ),
                      ],
                      const SizedBox(width: 6),
                      _StatusBadge(egress: egress),
                    ],
                  ),
                  const SizedBox(height: 4),
                  Text(
                    [
                      '端口 ${egress.listenPort}',
                      '${egress.subscriptionName} · ${egress.nodeName}',
                      '用户 ${egress.username}',
                    ].join('   '),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 12, color: t.faint),
                  ),
                ],
              ),
            ),
            const SizedBox(width: 8),
            if (_toggling.contains(egress.id))
              const SizedBox(
                width: 24,
                height: 24,
                child: CircularProgressIndicator(strokeWidth: 2),
              )
            else
              Switch(
                key: ValueKey('egress-enabled-${egress.id}'),
                value: egress.enabled,
                onChanged: (_) => _toggle(egress),
              ),
            if (_testing.contains(egress.id))
              IconButton(
                key: ValueKey('egress-test-${egress.id}'),
                tooltip: '测试出口',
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
                Icons.network_check,
                '测试出口',
                () => _test(egress),
                t,
                key: ValueKey('egress-test-${egress.id}'),
              ),
            Theme(
              data: Theme.of(context).copyWith(
                hoverColor: t.primarySoft.withValues(alpha: .55),
                highlightColor: t.primarySoft.withValues(alpha: .35),
                splashColor: t.primarySoft.withValues(alpha: .45),
              ),
              child: PopupMenuButton<String>(
                key: ValueKey('egress-copy-${egress.id}'),
                tooltip: '复制接入地址',
                icon: Icon(Icons.copy_outlined, size: 18, color: t.faint),
                splashRadius: 18,
                color: t.surface,
                elevation: 2,
                shadowColor: t.ink.withValues(alpha: .12),
                surfaceTintColor: Colors.transparent,
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(AppConst.radiusCtrl),
                  side: BorderSide(color: t.border),
                ),
                menuPadding: const EdgeInsets.symmetric(vertical: 6),
                position: PopupMenuPosition.under,
                offset: const Offset(0, 4),
                constraints: const BoxConstraints(minWidth: 188),
                onSelected: (value) => _copy(egress, socks5: value == 'socks5'),
                itemBuilder: (context) => [
                  PopupMenuItem(
                    key: ValueKey('egress-copy-http-${egress.id}'),
                    value: 'http',
                    enabled: !_copying.contains('${egress.id}:http'),
                    height: 42,
                    padding: const EdgeInsets.symmetric(horizontal: 12),
                    textStyle: TextStyle(
                      fontSize: 13,
                      fontWeight: FontWeight.w500,
                      color: t.ink,
                    ),
                    child: Row(
                      children: [
                        Icon(
                          Icons.link_outlined,
                          size: 17,
                          color: t.primaryInk,
                        ),
                        const SizedBox(width: 10),
                        const Text('复制 HTTP 地址'),
                      ],
                    ),
                  ),
                  PopupMenuItem(
                    key: ValueKey('egress-copy-socks5-${egress.id}'),
                    value: 'socks5',
                    enabled: !_copying.contains('${egress.id}:socks5'),
                    height: 42,
                    padding: const EdgeInsets.symmetric(horizontal: 12),
                    textStyle: TextStyle(
                      fontSize: 13,
                      fontWeight: FontWeight.w500,
                      color: t.ink,
                    ),
                    child: Row(
                      children: [
                        Icon(Icons.lan_outlined, size: 17, color: t.primaryInk),
                        const SizedBox(width: 10),
                        const Text('复制 SOCKS5 地址'),
                      ],
                    ),
                  ),
                ],
              ),
            ),
            _action(
              Icons.edit_outlined,
              '编辑',
              () => _edit(egress),
              t,
              key: ValueKey('egress-edit-${egress.id}'),
            ),
            _action(
              Icons.delete_outline,
              '删除',
              () => _delete(egress),
              t,
              key: ValueKey('egress-delete-${egress.id}'),
            ),
          ],
        ),
      ),
    );
  }
}

String _statusLabel(Egress egress) => switch (egress.status) {
  'ready' => '就绪',
  'disabled' => '已停用',
  'node_missing' => '节点失效',
  'kernel_unavailable' => '内核不可用',
  'test_failed' => '测试失败',
  _ => '未测试',
};

class _StatusBadge extends StatelessWidget {
  const _StatusBadge({required this.egress});
  final Egress egress;

  @override
  Widget build(BuildContext context) {
    final t = context.tokens;
    final label = _statusLabel(egress);
    final color = switch (egress.status) {
      'ready' => t.success,
      'disabled' => t.faint,
      'node_missing' || 'kernel_unavailable' => t.danger,
      'test_failed' => t.warnInk,
      _ => t.faint,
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
