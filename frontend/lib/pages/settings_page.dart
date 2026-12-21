import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import '../api_client.dart';
import '../settings_store.dart';
import '../theme.dart';
import '../ui/collapsible_section.dart';
import '../ui/feedback.dart';
import '../ui/form_page.dart';
import '../ui/page_header.dart';
import 'autostart_section.dart';

class SettingsPage extends StatefulWidget {
  const SettingsPage({
    super.key,
    required this.initial,
    required this.onSaved,
    this.client,
    this.dismissible = true,
    this.embedded = false,
    this.autostartProbe,
    this.autostartApply,
    this.connectionClientFactory,
  });

  final Settings initial;
  final Future<void> Function(Settings) onSaved;
  final ApiClient? client;
  final bool dismissible;
  final bool embedded;
  final Future<bool> Function()? autostartProbe;
  final Future<void> Function(bool)? autostartApply;

  /// 连接探测的 client 工厂,测试替身用;缺省按表单值新建真实 client。
  final ApiClient Function(Settings settings)? connectionClientFactory;

  @override
  State<SettingsPage> createState() => _SettingsPageState();
}

class _SettingsPageState extends State<SettingsPage> {
  late final TextEditingController _baseUrl = TextEditingController(
    text: widget.initial.baseUrl,
  );
  late final TextEditingController _adminKey = TextEditingController(
    text: widget.initial.adminKey,
  );
  final _portMin = TextEditingController();
  final _portMax = TextEditingController();
  String _savedAdvertiseHost = '';
  String _savedTestUrl = '';

  bool _busy = false;
  bool _revealKey = false;
  Object? _error;
  String? _probeResult;
  bool _runtimeLoading = false;
  bool _runtimeSaving = false;
  Object? _runtimeError;

  /// 桌面端始终持久化;Web 登录页默认不记住,已连接会话沿用登录时选择。
  late bool _rememberMe =
      !kIsWeb || (widget.embedded && widget.initial.rememberMe);

  @override
  void initState() {
    super.initState();
    _baseUrl.addListener(_refresh);
    _adminKey.addListener(_refresh);
    if (widget.client != null) _loadRuntime();
  }

  @override
  void didUpdateWidget(SettingsPage oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.client != widget.client && widget.client != null) {
      _loadRuntime();
    }
  }

  @override
  void dispose() {
    _baseUrl.dispose();
    _adminKey.dispose();
    _portMin.dispose();
    _portMax.dispose();
    super.dispose();
  }

  void _refresh() => setState(() {});

  Settings get _draft => Settings(
    baseUrl: _baseUrl.text.trim(),
    adminKey: _adminKey.text.trim(),
    rememberMe: _rememberMe,
  );

  bool get _connected =>
      widget.initial.complete &&
      _draft.baseUrl == widget.initial.baseUrl &&
      _draft.adminKey == widget.initial.adminKey;

  String? _validateBaseUrl(String value) {
    // Web 同源部署留空,请求走相对路径;独立静态站与桌面端须填完整地址。
    if (kIsWeb && value.isEmpty) return null;
    final uri = Uri.tryParse(value);
    if (uri == null ||
        !(uri.scheme == 'http' || uri.scheme == 'https') ||
        uri.host.isEmpty) {
      return '请输入有效的 http:// 或 https:// 服务地址';
    }
    return null;
  }

  Future<void> _saveConnection() async {
    final draft = _draft;
    final urlError = _validateBaseUrl(draft.baseUrl);
    if (urlError != null || draft.adminKey.isEmpty) {
      setState(() {
        _error = ValidationException(
          'invalid_request',
          urlError ?? '管理密钥不能为空',
          400,
        );
      });
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
      _probeResult = null;
    });
    final client =
        widget.connectionClientFactory?.call(draft) ??
        ApiClient(baseUrl: draft.baseUrl, adminKey: draft.adminKey);
    try {
      final status = await client.getKernelStatus();
      await widget.onSaved(draft);
      if (!mounted) return;
      setState(() => _probeResult = '连接成功 · 内核 ${status.state}');
    } catch (error) {
      if (mounted) setState(() => _error = error);
    } finally {
      client.close();
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _loadRuntime() async {
    setState(() {
      _runtimeLoading = true;
      _runtimeError = null;
    });
    try {
      final settings = await widget.client!.getRuntimeSettings();
      if (!mounted) return;
      setState(() {
        _portMin.text = '${settings.portMin}';
        _portMax.text = '${settings.portMax}';
        _savedAdvertiseHost = settings.advertiseHost;
        _savedTestUrl = settings.testUrl;
        _runtimeLoading = false;
      });
    } catch (error) {
      if (mounted) {
        setState(() {
          _runtimeError = error;
          _runtimeLoading = false;
        });
      }
    }
  }

  Future<void> _saveRuntime() async {
    final minPort = int.tryParse(_portMin.text.trim());
    final maxPort = int.tryParse(_portMax.text.trim());
    if (minPort == null ||
        maxPort == null ||
        minPort < 1 ||
        maxPort > 65535 ||
        minPort > maxPort) {
      setState(() {
        _runtimeError = ValidationException(
          'invalid_request',
          '端口范围无效：需 1 ≤ 起始端口 ≤ 结束端口 ≤ 65535',
          400,
        );
      });
      return;
    }
    setState(() {
      _runtimeSaving = true;
      _runtimeError = null;
    });
    try {
      final saved = await widget.client!.updateRuntimeSettings(
        advertiseHost: _savedAdvertiseHost,
        testUrl: _savedTestUrl,
        portMin: minPort,
        portMax: maxPort,
      );
      if (!mounted) return;
      final migrated = await widget.client!.reassignEgressPorts();
      if (!mounted) return;
      setState(() {
        _portMin.text = '${saved.portMin}';
        _portMax.text = '${saved.portMax}';
        _probeResult = migrated > 0 ? '设置已应用，迁移 $migrated 个出口' : '设置已应用';
      });
    } catch (error) {
      if (mounted) setState(() => _runtimeError = error);
    } finally {
      if (mounted) setState(() => _runtimeSaving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    if (widget.embedded) return _configuredBody();
    final onboarding = !widget.initial.complete;
    return Scaffold(
      appBar: AppBar(
        title: const Text('连接设置'),
        automaticallyImplyLeading: widget.dismissible,
      ),
      body: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 560),
          child: SingleChildScrollView(
            padding: const EdgeInsets.all(24),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                if (onboarding) ...[
                  Center(
                    child: ClipRRect(
                      borderRadius: BorderRadius.circular(16),
                      child: Image.asset(
                        'assets/logo.png',
                        width: 64,
                        height: 64,
                      ),
                    ),
                  ),
                  const SizedBox(height: 16),
                  Text(
                    'ModelSurge Proxy 配置中心',
                    textAlign: TextAlign.center,
                    style: TextStyle(
                      fontSize: 20,
                      fontWeight: FontWeight.w700,
                      color: context.tokens.ink,
                    ),
                  ),
                  const SizedBox(height: 8),
                  Text(
                    kIsWeb
                        ? '请输入管理密钥登录。同源部署留空服务地址；独立静态站需填写后端地址。'
                        : '首次使用请先填写服务地址与管理密钥。配置完成前仅显示本页。',
                    textAlign: TextAlign.center,
                    style: TextStyle(color: context.tokens.dim),
                  ),
                  const SizedBox(height: 20),
                ],
                Card(
                  child: Padding(
                    padding: const EdgeInsets.all(22),
                    child: _connectionFields(),
                  ),
                ),
                ..._connectionMessages(),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget _configuredBody() {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const PageHeader(title: '设置', trailing: []),
        Expanded(
          child: SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                CollapsibleSection(
                  icon: Icons.link_outlined,
                  title: '连接',
                  subtitle: widget.initial.baseUrl.isEmpty
                      ? (kIsWeb && widget.initial.complete
                          ? '当前源（同源部署）'
                          : '尚未配置服务地址')
                      : widget.initial.baseUrl,
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      _connectionFields(),
                      ..._connectionMessages(),
                    ],
                  ),
                ),
                const SizedBox(height: 14),
                CollapsibleSection(
                  icon: Icons.tune_outlined,
                  title: '服务',
                  subtitle: '出口监听端口的分配范围',
                  initiallyExpanded: true,
                  child: _runtimeFields(),
                ),
                const SizedBox(height: 14),
                if (!kIsWeb)
                  AutostartSection(
                    probe: widget.autostartProbe,
                    apply: widget.autostartApply,
                  ),
              ],
            ),
          ),
        ),
      ],
    );
  }

  Widget _connectionFields() {
    final t = context.tokens;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        TextField(
          key: const ValueKey('settings-base-url'),
          controller: _baseUrl,
          decoration: InputDecoration(
            labelText: '服务地址',
            // Web 固定浮动标签:点击记住我等控件失焦时不再回落,避免输入框跳动。
            floatingLabelBehavior:
                kIsWeb ? FloatingLabelBehavior.always : FloatingLabelBehavior.auto,
            hintText: kIsWeb ? '同源部署留空；独立静态站填 http(s) 地址' : 'http://127.0.0.1:18080',
            border: const OutlineInputBorder(),
          ),
        ),
        const SizedBox(height: 16),
        TextField(
          key: const ValueKey('settings-admin-key'),
          controller: _adminKey,
          obscureText: !_revealKey,
          obscuringCharacter: '*',
          decoration: InputDecoration(
            labelText: '管理密钥',
            floatingLabelBehavior:
                kIsWeb ? FloatingLabelBehavior.always : FloatingLabelBehavior.auto,
            border: const OutlineInputBorder(),
            suffixIcon: IconButton(
              key: const ValueKey('settings-admin-key-eye'),
              tooltip: _revealKey ? '隐藏' : '显示',
              icon: Icon(
                _revealKey ? Icons.visibility_off : Icons.visibility,
              ),
              onPressed: () => setState(() => _revealKey = !_revealKey),
            ),
          ),
        ),
        const SizedBox(height: 22),
        if (kIsWeb && !widget.embedded)
          Padding(
            padding: const EdgeInsets.only(bottom: 14),
            child: Align(
              alignment: Alignment.centerLeft,
              child: Semantics(
                button: true,
                checked: _rememberMe,
                label: '记住我',
                child: InkWell(
                  key: const ValueKey('settings-remember-me'),
                  borderRadius: BorderRadius.circular(AppConst.radiusCtrl),
                  onTap: () => setState(() => _rememberMe = !_rememberMe),
                  child: AnimatedContainer(
                    duration: const Duration(milliseconds: 160),
                    curve: Curves.easeOut,
                    padding: const EdgeInsets.symmetric(
                      horizontal: 12,
                      vertical: 9,
                    ),
                    decoration: BoxDecoration(
                      color: _rememberMe ? t.primarySoft : t.bg,
                      borderRadius: BorderRadius.circular(AppConst.radiusCtrl),
                      border: Border.all(
                        color: _rememberMe ? t.primary : t.border,
                        width: _rememberMe ? 1.2 : 1,
                      ),
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        AnimatedContainer(
                          duration: const Duration(milliseconds: 160),
                          width: 18,
                          height: 18,
                          decoration: BoxDecoration(
                            color: _rememberMe ? t.primary : t.surface,
                            borderRadius: BorderRadius.circular(5),
                            border: Border.all(
                              color: _rememberMe ? t.primary : t.faint,
                              width: 1.2,
                            ),
                          ),
                          child: _rememberMe
                              ? const Icon(
                                  Icons.check_rounded,
                                  key: ValueKey('settings-remember-me-check'),
                                  size: 14,
                                  color: Colors.white,
                                )
                              : null,
                        ),
                        const SizedBox(width: 8),
                        Text(
                          '记住我',
                          style: TextStyle(
                            fontSize: 13,
                            fontWeight: FontWeight.w600,
                            color: _rememberMe ? t.primaryInk : t.dim,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
        if (_connected)
          FilledButton.icon(
            onPressed: null,
            style: FilledButton.styleFrom(
              disabledBackgroundColor: t.success,
              disabledForegroundColor: Colors.white,
            ),
            icon: const Icon(Icons.check_circle_outline, size: 16),
            label: const Text('已连接'),
          )
        else
          BusyButton(
            key: const ValueKey('settings-connect'),
            busy: _busy,
            onPressed: _saveConnection,
            child: const Text('连接'),
          ),
      ],
    );
  }

  List<Widget> _connectionMessages() {
    final t = context.tokens;
    return [
      if (_probeResult != null)
        Padding(
          padding: const EdgeInsets.only(top: 16),
          child: Text(_probeResult!, style: TextStyle(color: t.success)),
        ),
      if (_error != null)
        Padding(
          padding: const EdgeInsets.only(top: 16),
          child: SelectableText(
            describeError(_error!),
            style: TextStyle(color: t.danger),
          ),
        ),
    ];
  }

  Widget _runtimeFields() {
    if (_runtimeLoading) {
      return const Padding(
        padding: EdgeInsets.symmetric(vertical: 12),
        child: Center(child: CircularProgressIndicator()),
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (_runtimeError != null) ...[
          SelectableText(
            describeError(_runtimeError!),
            key: const ValueKey('settings-runtime-error'),
            style: TextStyle(color: context.tokens.danger),
          ),
          const SizedBox(height: 12),
        ],
        Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Expanded(
              child: LabeledField(
                label: '起始端口',
                child: TextField(
                  key: const ValueKey('settings-port-min'),
                  controller: _portMin,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(
                    border: OutlineInputBorder(),
                    hintText: '17890',
                  ),
                ),
              ),
            ),
            const SizedBox(width: 12),
            Expanded(
              child: LabeledField(
                label: '结束端口',
                child: TextField(
                  key: const ValueKey('settings-port-max'),
                  controller: _portMax,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(
                    border: OutlineInputBorder(),
                    hintText: '17999',
                  ),
                ),
              ),
            ),
          ],
        ),
        const SizedBox(height: 8),
        Text(
          '新建出口在此范围内分配监听端口。应用设置会保存范围并把已有出口迁移到新范围，旧接入地址立即失效。',
          style: TextStyle(fontSize: 12, color: context.tokens.faint),
        ),
        const SizedBox(height: 18),
        Row(
          children: [
            if (_runtimeError != null)
              TextButton(
                key: const ValueKey('settings-runtime-retry'),
                onPressed: _loadRuntime,
                child: const Text('重新加载'),
              ),
            const Spacer(),
            BusyButton(
              key: const ValueKey('settings-runtime-save'),
              busy: _runtimeSaving,
              onPressed: widget.client == null ? null : _saveRuntime,
              child: const Text('应用设置'),
            ),
          ],
        ),
      ],
    );
  }
}
