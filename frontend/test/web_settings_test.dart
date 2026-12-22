import 'package:flutter/material.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:msp_admin/api_client.dart';
import 'package:msp_admin/main.dart';
import 'package:msp_admin/pages/settings_page.dart';
import 'package:msp_admin/runtime_config.dart';
import 'package:msp_admin/settings_store.dart';
import 'package:msp_admin/theme.dart';

import 'test_support.dart';

ApiClient Function(Settings) get _connectionFactory =>
    (settings) => mockClient((request) async => jsonResponse(kernelJson()));

ApiClient get _shellClient => mockClient((request) async {
  switch (request.url.path) {
    case '/admin/kernel/status':
      return jsonResponse(kernelJson());
    case '/admin/subscriptions':
      return jsonResponse({'subscriptions': []});
    case '/admin/egresses':
      return jsonResponse({'egresses': []});
    case '/admin/logs':
      return jsonResponse({'entries': [], 'next': 0});
    case '/admin/settings':
      return jsonResponse({
        'advertise_host': 'proxy.example.com',
        'test_url': 'https://example.com/generate_204',
      });
    default:
      return jsonResponse(const {});
  }
});

Future<void> _pumpShell(
  WidgetTester tester,
  MemorySettingsStore store, {
  MspRuntimeConfig? runtimeConfig,
}) async {
  tester.view.physicalSize = const Size(1400, 1000);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(
    MaterialApp(
      theme: buildAppTheme(),
      home: AdminShell(
        store: store,
        client: _shellClient,
        connectionClientFactory: _connectionFactory,
        autostartProbe: () async => false,
        autostartApply: (_) async {},
        runtimeConfig: runtimeConfig,
      ),
    ),
  );
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('onboarding omits connection instructions', (tester) async {
    await _pumpShell(tester, MemorySettingsStore(Settings.empty));

    final removedText = kIsWeb
        ? '请输入管理密钥登录。同源部署留空服务地址；独立静态站需填写后端地址。'
        : '首次使用请先填写服务地址与管理密钥。配置完成前仅显示本页。';
    expect(find.text(removedText), findsNothing);
    expect(find.text('ModelSurge Proxy 配置中心'), findsOneWidget);
    expect(find.byKey(const ValueKey('settings-admin-key')), findsOneWidget);
  });

  group('startup-pinned config', () {
    testWidgets('url and key both pinned skip the sign-in form', (tester) async {
      final store = MemorySettingsStore(Settings.empty);
      await _pumpShell(
        tester,
        store,
        runtimeConfig: const MspRuntimeConfig(
          serverUrl: 'http://proxy.test:18080',
          adminKey: 'secret',
        ),
      );

      expect(find.byKey(const ValueKey('nav-subscriptions')), findsOneWidget);
      expect(find.byKey(const ValueKey('settings-admin-key')), findsNothing);
      expect(find.byKey(const ValueKey('settings-connect')), findsNothing);
    });

    testWidgets('pinned url hides the address field and requires the key', (
      tester,
    ) async {
      final store = MemorySettingsStore(Settings.empty);
      await _pumpShell(
        tester,
        store,
        runtimeConfig: const MspRuntimeConfig(
          serverUrl: 'http://proxy.test:18080',
        ),
      );

      expect(find.byKey(const ValueKey('settings-base-url')), findsNothing);
      expect(find.byKey(const ValueKey('settings-admin-key')), findsOneWidget);

      await tester.enterText(
        find.byKey(const ValueKey('settings-admin-key')),
        'secret',
      );
      await tester.tap(find.byKey(const ValueKey('settings-connect')));
      await tester.pumpAndSettle();

      expect(find.byKey(const ValueKey('nav-subscriptions')), findsOneWidget);
    });

    testWidgets('pinned key hides the key field and keeps the address field', (
      tester,
    ) async {
      final store = MemorySettingsStore(Settings.empty);
      await _pumpShell(
        tester,
        store,
        runtimeConfig: const MspRuntimeConfig(adminKey: 'secret'),
      );

      expect(find.byKey(const ValueKey('settings-admin-key')), findsNothing);
      expect(find.byKey(const ValueKey('settings-base-url')), findsOneWidget);
    }, skip: kIsWeb);
  });

  group('web sign-in', () {
    testWidgets('pinned key with same-origin skips the sign-in form', (
      tester,
    ) async {
      final store = MemorySettingsStore(Settings.empty);
      await _pumpShell(
        tester,
        store,
        runtimeConfig: const MspRuntimeConfig(adminKey: 'secret'),
      );

      expect(find.byKey(const ValueKey('nav-subscriptions')), findsOneWidget);
      expect(find.byKey(const ValueKey('settings-connect')), findsNothing);
    });

    testWidgets('empty base URL signs in same-origin without persisting by default', (
      tester,
    ) async {
      final store = MemorySettingsStore(Settings.empty);
      await _pumpShell(tester, store);

      expect(find.byKey(const ValueKey('settings-remember-me')), findsOneWidget);
      expect(
        find.byKey(const ValueKey('settings-remember-me-check')),
        findsNothing,
      );

      await tester.enterText(
        find.byKey(const ValueKey('settings-admin-key')),
        'secret',
      );
      await tester.tap(find.byKey(const ValueKey('settings-connect')));
      await tester.pumpAndSettle();

      expect(store.value.adminKey, isEmpty);
      expect(find.byKey(const ValueKey('nav-subscriptions')), findsOneWidget);
    });

    testWidgets('pinned slash signs in same-origin without an address field', (
      tester,
    ) async {
      final store = MemorySettingsStore(Settings.empty);
      await _pumpShell(
        tester,
        store,
        runtimeConfig: const MspRuntimeConfig(serverUrl: '/'),
      );

      expect(find.byKey(const ValueKey('settings-base-url')), findsNothing);
      await tester.enterText(
        find.byKey(const ValueKey('settings-admin-key')),
        'secret',
      );
      await tester.tap(find.byKey(const ValueKey('settings-connect')));
      await tester.pumpAndSettle();

      expect(find.text('请输入有效的 http:// 或 https:// 服务地址'), findsNothing);
      expect(find.byKey(const ValueKey('nav-subscriptions')), findsOneWidget);
    });

    testWidgets('remember me persists the admin key', (tester) async {
      final store = MemorySettingsStore(Settings.empty);
      await _pumpShell(tester, store);

      await tester.tap(find.byKey(const ValueKey('settings-remember-me')));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('settings-remember-me-check')),
        findsOneWidget,
      );
      await tester.enterText(
        find.byKey(const ValueKey('settings-admin-key')),
        'secret',
      );
      await tester.tap(find.byKey(const ValueKey('settings-connect')));
      await tester.pumpAndSettle();

      expect(store.value.adminKey, 'secret');
      expect(find.byKey(const ValueKey('nav-subscriptions')), findsOneWidget);
    });

    testWidgets('embedded settings hide the autostart section', (tester) async {
      await pumpPage(
        tester,
        SettingsPage(
          embedded: true,
          initial: const Settings(baseUrl: '', adminKey: 'secret'),
          onSaved: (_) async {},
          client: _shellClient,
        ),
      );
      expect(find.text('开机自启动'), findsNothing);
    });
  }, skip: !kIsWeb);

  group('desktop sign-in', () {
    testWidgets('no remember-me checkbox and empty base URL is rejected', (
      tester,
    ) async {
      final store = MemorySettingsStore(Settings.empty);
      await _pumpShell(tester, store);

      expect(find.byKey(const ValueKey('settings-remember-me')), findsNothing);

      await tester.enterText(
        find.byKey(const ValueKey('settings-admin-key')),
        'secret',
      );
      await tester.tap(find.byKey(const ValueKey('settings-connect')));
      await tester.pumpAndSettle();

      expect(find.textContaining('服务地址'), findsWidgets);
      expect(store.value.adminKey, isEmpty);
      expect(find.byKey(const ValueKey('nav-subscriptions')), findsNothing);
    });

    testWidgets('embedded settings keep the autostart section', (tester) async {
      await pumpPage(
        tester,
        SettingsPage(
          embedded: true,
          initial: const Settings(
            baseUrl: 'http://proxy.test:18080',
            adminKey: 'secret',
          ),
          onSaved: (_) async {},
          client: _shellClient,
          autostartProbe: () async => false,
          autostartApply: (_) async {},
        ),
      );
      expect(find.text('开机自启动'), findsOneWidget);
    });
  }, skip: kIsWeb);
}
