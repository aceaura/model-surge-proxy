import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:msp_admin/main.dart';
import 'package:msp_admin/settings_store.dart';
import 'package:msp_admin/theme.dart';

import 'test_support.dart';

void main() {
  test('proxy theme uses cyan primary with violet and amber accents', () {
    expect(AppTokens.light.primary, const Color(0xFF0891B2));
    expect(AppTokens.light.primaryInk, const Color(0xFF0E7490));
    expect(AppTokens.light.primarySoft, const Color(0xFFD5F0F6));
    expect(AppTokens.light.violet, const Color(0xFF7A5AF8));
    expect(AppTokens.light.warn, const Color(0xFFD97706));
  });

  testWidgets('grouped sidebar switches among all configured pages', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1400, 1000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final client = mockClient((request) async {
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
    await tester.pumpWidget(
      MaterialApp(
        theme: buildAppTheme(),
        home: AdminShell(
          store: MemorySettingsStore(
            const Settings(
              baseUrl: 'http://proxy.test:18080',
              adminKey: 'test-admin-key',
            ),
          ),
          client: client,
          autostartProbe: () async => false,
          autostartApply: (_) async {},
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('运行'), findsOneWidget);
    expect(find.text('网络'), findsOneWidget);
    expect(find.text('系统'), findsOneWidget);
    expect(find.text('Mihomo 内核'), findsOneWidget);
    expect(find.byKey(const ValueKey('nav-nodes')), findsNothing);

    await tester.tap(find.byKey(const ValueKey('nav-subscriptions')));
    await tester.pumpAndSettle();
    expect(find.textContaining('还没有订阅'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('nav-egresses')));
    await tester.pumpAndSettle();
    expect(find.textContaining('还没有出口'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('nav-logs')));
    await tester.pumpAndSettle();
    expect(find.text('暂无日志条目，服务产生事件后会自动出现'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('nav-settings')));
    await tester.pumpAndSettle();
    expect(find.text('运行设置'), findsOneWidget);
    expect(find.text('启动'), findsOneWidget);

    // Dispose the persistent IndexedStack so the overview poll timer is cancelled.
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
  });

  testWidgets('incomplete configuration shows only connection settings', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1180, 760);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    var requests = 0;
    final client = mockClient((request) async {
      requests++;
      return jsonResponse(const {});
    });
    await tester.pumpWidget(
      MaterialApp(
        theme: buildAppTheme(),
        home: AdminShell(
          store: MemorySettingsStore(Settings.empty),
          client: client,
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('连接设置'), findsOneWidget);
    expect(find.textContaining('首次使用请先填写'), findsOneWidget);
    expect(find.byKey(const ValueKey('settings-base-url')), findsOneWidget);
    expect(find.byKey(const ValueKey('nav-overview')), findsNothing);
    expect(find.text('运行'), findsNothing);
    expect(requests, 0);
  });
}
