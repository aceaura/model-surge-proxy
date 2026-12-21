import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import 'api_client.dart';
import 'pages/egresses_page.dart';
import 'pages/logs_page.dart';
import 'pages/probe_page.dart';
import 'pages/settings_page.dart';
import 'pages/subscriptions_page.dart';
import 'pages/usage_page.dart';
import 'runtime_config.dart';
import 'settings_store.dart';
import 'theme.dart';
import 'ui/page_entrance.dart';
import 'ui/unsaved_changes.dart';
import 'window_bootstrap_io.dart'
    if (dart.library.js_interop) 'window_bootstrap_web.dart';

const kAppVersion = '1.0.0';
const kWindowTitle = 'ModelSurge Proxy 配置中心';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await bootstrapWindow(kWindowTitle);
  runApp(const AdminApp());
}

class AdminApp extends StatelessWidget {
  const AdminApp({super.key});

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: kWindowTitle,
      debugShowCheckedModeBanner: false,
      theme: buildAppTheme(),
      darkTheme: buildAppDarkTheme(),
      themeMode: ThemeMode.system,
      home: const AdminShell(),
    );
  }
}

/// Fixed 236px navigation plus an IndexedStack that preserves every page's
/// loaded data, scroll position, and inline form state.
class AdminShell extends StatefulWidget {
  const AdminShell({
    super.key,
    this.store,
    ApiClient? client,
    this.autostartProbe,
    this.autostartApply,
    this.connectionClientFactory,
    this.runtimeConfig,
  }) : _injectedClient = client;

  final SettingsStore? store;
  final ApiClient? _injectedClient;
  final Future<bool> Function()? autostartProbe;
  final Future<void> Function(bool)? autostartApply;
  final ApiClient Function(Settings settings)? connectionClientFactory;
  final MspRuntimeConfig? runtimeConfig;

  @override
  State<AdminShell> createState() => _AdminShellState();
}

class _AdminShellState extends State<AdminShell> {
  late final SettingsStore _store = widget.store ?? SettingsStore();
  late final MspRuntimeConfig _runtimeConfig =
      widget.runtimeConfig ?? MspRuntimeConfig.platform();
  Settings? _settings;
  ApiClient? _client;
  String _page = 'subscriptions';
  final _unsavedChanges = UnsavedChangesController();

  @override
  void initState() {
    super.initState();
    _restore();
  }

  Future<void> _restore() async {
    final stored = await _store.load();
    final rc = _runtimeConfig;
    // 启动 env 写死的字段强制覆盖持久化值;两者齐备则 complete 自动进入。
    final settings = Settings(
      baseUrl: rc.lockedUrl ? rc.serverUrl : stored.baseUrl,
      adminKey: rc.lockedKey ? rc.adminKey : stored.adminKey,
      rememberMe: stored.rememberMe,
    );
    if (!mounted) return;
    setState(() {
      _settings = settings;
      _client = settings.complete ? _clientFor(settings) : null;
    });
  }

  ApiClient _clientFor(Settings settings) =>
      widget._injectedClient ??
      ApiClient(baseUrl: settings.baseUrl, adminKey: settings.adminKey);

  Future<void> _apply(Settings settings) async {
    // Web 未选「记住我」时仅内存持有,清除历史落盘值;桌面端始终持久化。
    if (kIsWeb && !settings.rememberMe) {
      await _store.clear();
    } else {
      await _store.save(settings);
    }
    if (!mounted) return;
    final previous = _client;
    final next = settings.complete ? _clientFor(settings) : null;
    if (previous != null && !identical(previous, next)) previous.close();
    setState(() {
      _settings = settings;
      _client = next;
      if (next == null) _page = 'subscriptions';
    });
  }

  Future<void> _openSettings() => _onNav('settings');

  Future<void> _onNav(String id) async {
    if (id == _page || !await _unsavedChanges.allowLeave() || !mounted) return;
    setState(() => _page = id);
  }

  @override
  void dispose() {
    _client?.close();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final settings = _settings;
    if (settings == null) {
      return const Scaffold(body: Center(child: CircularProgressIndicator()));
    }
    if (!settings.complete || _client == null) {
      return SettingsPage(
        initial: settings,
        onSaved: _apply,
        dismissible: false,
        connectionClientFactory: widget.connectionClientFactory,
        runtimeConfig: _runtimeConfig,
      );
    }

    final client = _client!;
    final items = <_NavItem>[
      _NavItem(
        'subscriptions',
        Icons.cloud_sync_outlined,
        '订阅',
        () => SubscriptionsPage(
          client: client,
          onOpenSettings: _openSettings,
          active: _page == 'subscriptions',
        ),
      ),
      _NavItem(
        'egresses',
        Icons.alt_route_outlined,
        '出口',
        () => EgressesPage(
          client: client,
          onOpenSettings: _openSettings,
          onOpenSubscriptions: () => _onNav('subscriptions'),
          active: _page == 'egresses',
        ),
      ),
      _NavItem(
        'probe',
        Icons.speed_outlined,
        '测试',
        () => ProbePage(
          client: client,
          onOpenSettings: _openSettings,
          active: _page == 'probe',
        ),
      ),
      _NavItem(
        'usage',
        Icons.bar_chart_outlined,
        '用量',
        () => UsagePage(
          client: client,
          onOpenSettings: _openSettings,
          active: _page == 'usage',
        ),
      ),
      _NavItem(
        'logs',
        Icons.terminal_outlined,
        '日志',
        () => LogsPage(
          client: client,
          onOpenSettings: _openSettings,
          active: _page == 'logs',
        ),
      ),
      _NavItem(
        'settings',
        Icons.settings_outlined,
        '设置',
        () => SettingsPage(
          client: client,
          initial: settings,
          onSaved: _apply,
          embedded: true,
          autostartProbe: widget.autostartProbe,
          autostartApply: widget.autostartApply,
          connectionClientFactory: widget.connectionClientFactory,
          runtimeConfig: _runtimeConfig,
        ),
      ),
    ];
    final groups = [
      _NavGroup('管理', items.sublist(0, 2)),
      _NavGroup('系统', items.sublist(2)),
    ];
    final current = items.firstWhere(
      (item) => item.id == _page,
      orElse: () => items.first,
    );
    final contentBackground = Theme.of(context).brightness == Brightness.light
        ? Colors.white
        : context.tokens.bg;

    return UnsavedChangesScope(
      controller: _unsavedChanges,
      child: Scaffold(
        body: Row(
          children: [
            _sidebar(context.tokens, groups, current.id, settings),
            Expanded(
              child: Container(
                color: contentBackground,
                child: SafeArea(
                  child: KeyedSubtree(
                    key: ObjectKey(client),
                    child: PageEntrance(
                      trigger: _page,
                      child: IndexedStack(
                        index: items.indexOf(current),
                        children: [for (final item in items) item.build()],
                      ),
                    ),
                  ),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _sidebar(
    AppTokens tokens,
    List<_NavGroup> groups,
    String currentId,
    Settings settings,
  ) {
    return Container(
      width: 236,
      decoration: BoxDecoration(
        color: tokens.surface,
        border: Border(right: BorderSide(color: tokens.border)),
      ),
      padding: const EdgeInsets.fromLTRB(14, 20, 14, 14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(10, 2, 10, 16),
            child: Row(
              children: [
                ClipRRect(
                  borderRadius: BorderRadius.circular(10),
                  child: Image.asset(
                    'assets/logo.png',
                    width: 36,
                    height: 36,
                    fit: BoxFit.cover,
                  ),
                ),
                const SizedBox(width: 11),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        'ModelSurge',
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          fontSize: 15,
                          fontWeight: FontWeight.w700,
                          color: tokens.ink,
                        ),
                      ),
                      Text(
                        'Proxy 配置中心 v$kAppVersion',
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(fontSize: 11, color: tokens.faint),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
          Expanded(
            child: ListView(
              padding: EdgeInsets.zero,
              children: [
                for (final group in groups) ...[
                  _SectionLabel(group.section),
                  for (final item in group.items)
                    _navItem(tokens, item, currentId == item.id),
                  const SizedBox(height: 10),
                ],
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _navItem(AppTokens tokens, _NavItem item, bool selected) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 1),
      child: InkWell(
        key: ValueKey('nav-${item.id}'),
        borderRadius: BorderRadius.circular(10),
        onTap: () => _onNav(item.id),
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
          decoration: BoxDecoration(
            color: selected ? tokens.primarySoft : Colors.transparent,
            borderRadius: BorderRadius.circular(10),
          ),
          child: Row(
            children: [
              Icon(
                item.icon,
                size: 17,
                color: selected ? tokens.primaryInk : tokens.faint,
              ),
              const SizedBox(width: 11),
              Text(
                item.label,
                style: TextStyle(
                  fontSize: 13.5,
                  fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
                  color: selected ? tokens.primaryInk : tokens.dim,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _NavGroup {
  const _NavGroup(this.section, this.items);
  final String section;
  final List<_NavItem> items;
}

class _NavItem {
  const _NavItem(this.id, this.icon, this.label, this.build);
  final String id;
  final IconData icon;
  final String label;
  final Widget Function() build;
}

class _SectionLabel extends StatelessWidget {
  const _SectionLabel(this.text);
  final String text;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    return Padding(
      padding: const EdgeInsets.fromLTRB(12, 14, 12, 8),
      child: Row(
        children: [
          Container(
            width: 3,
            height: 13,
            decoration: BoxDecoration(
              color: tokens.primary,
              borderRadius: BorderRadius.circular(2),
            ),
          ),
          const SizedBox(width: 7),
          Text(
            text,
            style: TextStyle(
              fontSize: 12.5,
              fontWeight: FontWeight.w700,
              letterSpacing: 1.5,
              color: tokens.ink,
            ),
          ),
          const SizedBox(width: 10),
          Expanded(child: Container(height: 1, color: tokens.border)),
        ],
      ),
    );
  }
}
