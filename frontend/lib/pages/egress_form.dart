import 'dart:convert';
import 'dart:math';

import 'package:flutter/material.dart';

import '../api_client.dart';
import '../models.dart';
import '../theme.dart';
import '../ui/feedback.dart';
import '../ui/form_page.dart';
import '../ui/styled_dropdown.dart';
import '../ui/top_toast.dart';
import '../ui/unsaved_changes.dart';

class EgressForm extends StatefulWidget {
  const EgressForm({
    super.key,
    required this.client,
    required this.subscriptions,
    required this.onDone,
    this.editing,
    this.initialSubscriptionId = '',
    this.initialNodeName = '',
  });

  final ApiClient client;
  final List<Subscription> subscriptions;
  final ValueChanged<bool> onDone;
  final Egress? editing;
  final String initialSubscriptionId;
  final String initialNodeName;

  @override
  State<EgressForm> createState() => _EgressFormState();
}

class _EgressFormState extends State<EgressForm> {
  final _formKey = GlobalKey<FormState>();
  late final TextEditingController _name = TextEditingController(
    text: widget.editing?.name ?? widget.initialNodeName,
  );
  late final TextEditingController _username = TextEditingController(
    text: widget.editing?.username ?? _newUsername(),
  );
  late final TextEditingController _password = TextEditingController(
    text: widget.editing == null ? _newPassword() : '',
  );

  late String? _subscriptionId =
      widget.editing?.subscriptionId.isNotEmpty == true
      ? widget.editing!.subscriptionId
      : widget.initialSubscriptionId.isNotEmpty
      ? widget.initialSubscriptionId
      : widget.subscriptions.length == 1
      ? widget.subscriptions.single.id
      : null;
  late String _nodeName = widget.editing?.nodeName ?? widget.initialNodeName;
  late bool _enabled = widget.editing?.enabled ?? true;
  late bool _nameAutomatic =
      widget.editing == null && widget.initialNodeName.isEmpty;
  List<Node> _nodes = const [];
  bool _loadingNodes = false;
  Object? _nodesError;
  int _nodesGeneration = 0;
  bool _showPassword = false;
  bool _revealingPassword = false;
  bool _busy = false;
  bool _dirty = false;
  bool _suppressDirty = false;
  String? _error;
  UnsavedChangesController? _unsavedChanges;

  bool get _isEdit => widget.editing != null;

  @override
  void initState() {
    super.initState();
    for (final controller in [_name, _username, _password]) {
      controller.addListener(_markDirty);
    }
    _loadNodes();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _unsavedChanges ??= UnsavedChangesScope.maybeOf(context)?..register(_leave);
  }

  @override
  void dispose() {
    ++_nodesGeneration;
    _unsavedChanges?.unregister(_leave);
    _name.dispose();
    _username.dispose();
    _password.dispose();
    super.dispose();
  }

  void _markDirty() {
    if (!_suppressDirty) _dirty = true;
  }

  Future<void> _loadNodes() async {
    final id = _subscriptionId;
    final generation = ++_nodesGeneration;
    if (id == null || id.isEmpty) {
      setState(() {
        _nodes = const [];
        _nodesError = null;
        _loadingNodes = false;
      });
      return;
    }
    setState(() {
      _loadingNodes = true;
      _nodesError = null;
    });
    try {
      final nodes = await widget.client.listNodes(id);
      if (!mounted || generation != _nodesGeneration) return;
      setState(() {
        _nodes = nodes;
        _loadingNodes = false;
      });
    } catch (error) {
      if (!mounted || generation != _nodesGeneration) return;
      setState(() {
        _nodesError = error;
        _loadingNodes = false;
      });
    }
  }

  String? _validateName(String? value) {
    final name = value?.trim() ?? '';
    if (name.isEmpty) return '名称不能为空';
    if (name.length > 64) return '名称不能超过 64 个字符';
    return null;
  }

  String? _validateCredential(String? value, {required bool password}) {
    final text = value ?? '';
    if (text.isEmpty) return password && _isEdit ? null : '凭据不能为空';
    if (text.length < 8 || text.length > 128) return '长度须为 8–128 个字符';
    if (!RegExp(r'^[A-Za-z0-9._~-]+$').hasMatch(text)) {
      return '只能使用 URL 安全字符（字母、数字、点、下划线、波浪线、连字符）';
    }
    return null;
  }

  Future<void> _togglePassword() async {
    if (_revealingPassword) return;
    if (_showPassword) {
      setState(() => _showPassword = false);
      return;
    }
    if (_isEdit && _password.text.isEmpty && widget.editing!.hasPassword) {
      setState(() => _revealingPassword = true);
      try {
        final endpoint = await widget.client.getEndpoint(
          widget.editing!.id,
          reveal: true,
        );
        final uri = Uri.parse(endpoint.httpUrl);
        final separator = uri.userInfo.indexOf(':');
        if (separator < 0) throw const FormatException('端点未包含密码');
        final password = uri.userInfo.substring(separator + 1);
        if (!mounted) return;
        _suppressDirty = true;
        _password.text = password;
        _suppressDirty = false;
      } catch (error) {
        if (mounted) showError(context, error);
        return;
      } finally {
        if (mounted) setState(() => _revealingPassword = false);
      }
    }
    if (mounted) setState(() => _showPassword = true);
  }

  void _regeneratePassword() {
    _password.text = _newPassword();
    setState(() {
      _showPassword = false;
      _markDirty();
    });
  }

  void _selectSubscription(String? value) {
    if (value == null || value == _subscriptionId) return;
    setState(() {
      _subscriptionId = value;
      _nodeName = '';
      if (_nameAutomatic) {
        _suppressDirty = true;
        _name.clear();
        _suppressDirty = false;
      }
      _markDirty();
    });
    _loadNodes();
  }

  void _selectNode(String? value) {
    if (value == null) return;
    final node = _nodes.where((item) => item.name == value).firstOrNull;
    setState(() {
      _nodeName = value;
      if (_nameAutomatic) {
        _suppressDirty = true;
        _name.text = value;
        _suppressDirty = false;
      }
      _markDirty();
    });
    if (node != null) _error = null;
  }

  Future<void> _submit() async {
    if (_busy) return;
    if (!(_formKey.currentState?.validate() ?? false)) return;
    if (_subscriptionId == null || _nodeName.isEmpty) return;
    FocusManager.instance.primaryFocus?.unfocus();
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      if (_isEdit) {
        await widget.client.updateEgress(
          widget.editing!.id,
          name: _name.text.trim(),
          subscriptionId: _subscriptionId!,
          nodeName: _nodeName,
          username: _username.text.trim(),
          password: _password.text.isEmpty ? null : _password.text,
          enabled: _enabled,
        );
      } else {
        await widget.client.createEgress(
          name: _name.text.trim(),
          subscriptionId: _subscriptionId!,
          nodeName: _nodeName,
          username: _username.text.trim(),
          password: _password.text,
          enabled: _enabled,
        );
      }
      if (!mounted) return;
      _dirty = false;
      TopToast.show(context, _isEdit ? '出口已保存' : '出口已创建');
      widget.onDone(true);
    } catch (error) {
      if (mounted) setState(() => _error = describeError(error));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<bool> _leave() async {
    if (_busy || _revealingPassword) return false;
    if (!_dirty) {
      widget.onDone(false);
      return true;
    }
    final save = await showUnsavedChangesDialog(context);
    if (!mounted || save == null) return false;
    if (!save) {
      _dirty = false;
      widget.onDone(false);
      return true;
    }
    await _submit();
    return !_dirty;
  }

  @override
  Widget build(BuildContext context) {
    final t = context.tokens;
    final nodeOptions = <String>[
      for (final node in _nodes) node.name,
      if (_nodeName.isNotEmpty && !_nodes.any((node) => node.name == _nodeName))
        _nodeName,
    ];
    return FormPage(
      breadcrumbs: [
        CrumbLevel('出口', onTap: _leave),
        CrumbLevel(_isEdit ? '编辑 ${widget.editing!.name}' : '创建出口'),
      ],
      avatar: CircleAvatar(
        radius: 28,
        backgroundColor: t.primarySoft,
        child: Icon(Icons.alt_route_outlined, color: t.primaryInk),
      ),
      onCancel: _leave,
      onSubmit: _submit,
      submitLabel: _isEdit ? '保存' : '创建',
      submitEnabled: !_loadingNodes && !_revealingPassword,
      busy: _busy,
      child: AbsorbPointer(
        absorbing: _busy,
        child: Focus(
          descendantsAreFocusable: !_busy,
          child: Form(
            key: _formKey,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                if (_error != null) ...[
                  Container(
                    key: const ValueKey('egress-form-error'),
                    padding: const EdgeInsets.all(12),
                    decoration: BoxDecoration(
                      color: t.dangerSoft,
                      borderRadius: BorderRadius.circular(AppConst.radiusCtrl),
                    ),
                    child: SelectableText(
                      _error!,
                      style: TextStyle(fontSize: 12.5, color: t.dangerInk),
                    ),
                  ),
                  const SizedBox(height: 18),
                ],
                FormSection(
                  title: '节点绑定',
                  desc: '同一节点可创建多个出口，每个出口使用独立凭据与端口',
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      LabeledField(
                        label: '订阅',
                        child: StyledDropdownFormField(
                          key: const ValueKey('egress-subscription'),
                          value: _subscriptionId,
                          options: widget.subscriptions
                              .map((item) => item.id)
                              .toList(),
                          labelOf: (id) =>
                              widget.subscriptions
                                  .where((item) => item.id == id)
                                  .firstOrNull
                                  ?.name ??
                              id,
                          decoration: const InputDecoration(
                            border: OutlineInputBorder(),
                          ),
                          validator: (value) =>
                              value == null || value.isEmpty ? '请选择订阅' : null,
                          onChanged: _selectSubscription,
                        ),
                      ),
                      const SizedBox(height: 20),
                      LabeledField(
                        label: '节点',
                        hint: '下拉同时显示节点类型与最近延迟',
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: [
                            StyledDropdownFormField(
                              key: ValueKey('egress-node-$_nodeName'),
                              value: _nodeName.isEmpty ? null : _nodeName,
                              enabled:
                                  !_loadingNodes &&
                                  _subscriptionId != null &&
                                  nodeOptions.isNotEmpty,
                              options: nodeOptions,
                              labelOf: _nodeLabel,
                              decoration: InputDecoration(
                                border: const OutlineInputBorder(),
                                hintText: _loadingNodes
                                    ? '正在加载节点…'
                                    : '请选择节点',
                              ),
                              validator: (value) =>
                                  value == null || value.isEmpty ? '请选择节点' : null,
                              onChanged: _selectNode,
                            ),
                            if (_loadingNodes)
                              const Padding(
                                padding: EdgeInsets.only(top: 10),
                                child: LinearProgressIndicator(),
                              ),
                            if (_nodesError != null)
                              Padding(
                                padding: const EdgeInsets.only(top: 8),
                                child: Row(
                                  children: [
                                    Expanded(
                                      child: Text(
                                        describeError(_nodesError!),
                                        style: TextStyle(
                                          fontSize: 12,
                                          color: t.danger,
                                        ),
                                      ),
                                    ),
                                    TextButton(
                                      key: const ValueKey('egress-nodes-retry'),
                                      onPressed: _loadNodes,
                                      child: const Text('重试'),
                                    ),
                                  ],
                                ),
                              ),
                          ],
                        ),
                      ),
                    ],
                  ),
                ),
                const SizedBox(height: 26),
                FormSection(
                  title: '出口配置',
                  desc: '监听端口由服务端在可用范围内自动分配',
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      LabeledField(
                        label: '名称',
                        child: TextFormField(
                          key: const ValueKey('egress-name'),
                          controller: _name,
                          maxLength: 64,
                          onChanged: (_) => _nameAutomatic = false,
                          decoration: const InputDecoration(
                            border: OutlineInputBorder(),
                            counterText: '',
                          ),
                          validator: _validateName,
                        ),
                      ),
                      const SizedBox(height: 20),
                      FormRow2(
                        LabeledField(
                          label: '用户名',
                          child: TextFormField(
                            key: const ValueKey('egress-username'),
                            controller: _username,
                            decoration: const InputDecoration(
                              border: OutlineInputBorder(),
                            ),
                            validator: (value) =>
                                _validateCredential(value, password: false),
                          ),
                        ),
                        LabeledField(
                          label: '密码',
                          hint: _isEdit ? '留空保留原密码；眼睛按钮可显式揭示' : '已生成 32 字节随机密码，可改写',
                          child: TextFormField(
                            key: const ValueKey('egress-password'),
                            controller: _password,
                            obscureText: !_showPassword,
                            obscuringCharacter: '*',
                            decoration: InputDecoration(
                              border: const OutlineInputBorder(),
                              hintText: _isEdit && widget.editing!.hasPassword
                                  ? '************'
                                  : null,
                              suffixIcon: Row(
                                mainAxisSize: MainAxisSize.min,
                                children: [
                                  IconButton(
                                    key: const ValueKey('egress-password-eye'),
                                    tooltip: _showPassword ? '隐藏' : '显示',
                                    onPressed: _revealingPassword
                                        ? null
                                        : _togglePassword,
                                    icon: _revealingPassword
                                        ? const SizedBox(
                                            width: 16,
                                            height: 16,
                                            child: CircularProgressIndicator(
                                              strokeWidth: 2,
                                            ),
                                          )
                                        : Icon(
                                            _showPassword
                                                ? Icons.visibility_off_outlined
                                                : Icons.visibility_outlined,
                                          ),
                                  ),
                                  IconButton(
                                    key: const ValueKey(
                                      'egress-password-regenerate',
                                    ),
                                    tooltip: '重新生成密码',
                                    onPressed: _regeneratePassword,
                                    icon: const Icon(
                                      Icons.autorenew_outlined,
                                      size: 20,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                            validator: (value) =>
                                _validateCredential(value, password: true),
                          ),
                        ),
                      ),
                      const SizedBox(height: 8),
                      Material(
                        type: MaterialType.transparency,
                        child: SwitchListTile(
                          key: const ValueKey('egress-enabled'),
                          value: _enabled,
                          contentPadding: EdgeInsets.zero,
                          title: const Text('启用出口'),
                          subtitle: Text(_enabled ? '保存后开放 mixed 入站' : '保存后关闭监听端口'),
                          onChanged: (value) => setState(() {
                            _enabled = value;
                            _markDirty();
                          }),
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  String _nodeLabel(String name) {
    final node = _nodes.where((item) => item.name == name).firstOrNull;
    if (node == null) return '$name · 当前订阅中缺失';
    final latency = node.timedOut
        ? '超时'
        : node.latencyMs == null
        ? '未测速'
        : '${node.latencyMs} ms';
    return '${node.name} · ${node.type} · $latency';
  }
}

String _newUsername() {
  final random = Random.secure();
  final value = List<int>.generate(4, (_) => random.nextInt(256));
  return 'msp_${value.map((byte) => byte.toRadixString(16).padLeft(2, '0')).join()}';
}

String _newPassword() {
  final random = Random.secure();
  final bytes = List<int>.generate(32, (_) => random.nextInt(256));
  return base64Url.encode(bytes).replaceAll('=', '');
}
