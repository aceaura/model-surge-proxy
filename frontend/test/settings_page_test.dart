import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:msp_admin/pages/settings_page.dart';
import 'package:msp_admin/settings_store.dart';

import 'test_support.dart';

void main() {
  testWidgets('proxy settings save posts port range and preserves other fields', (
    tester,
  ) async {
    Map<String, dynamic>? putBody;
    final client = mockClient((request) async {
      if (request.url.path == '/admin/settings' && request.method == 'GET') {
        return jsonResponse({
          'advertise_host': 'proxy.example.com',
          'test_url': 'http://test.local/204',
          'egress_port_min': 17890,
          'egress_port_max': 17999,
        });
      }
      if (request.url.path == '/admin/settings' && request.method == 'PUT') {
        putBody = jsonDecode(request.body) as Map<String, dynamic>;
        return jsonResponse({
          'advertise_host': 'proxy.example.com',
          'test_url': 'http://test.local/204',
          'egress_port_min': 18000,
          'egress_port_max': 18010,
        });
      }
      return jsonResponse(const {});
    });
    await pumpPage(
      tester,
      SettingsPage(
        client: client,
        initial: const Settings(baseUrl: 'http://x', adminKey: 'k'),
        onSaved: (_) async {},
        embedded: true,
      ),
    );
    expect(find.text('服务'), findsOneWidget);
    expect(find.text('起始端口'), findsOneWidget);

    await tester.enterText(
      find.byKey(const ValueKey('settings-port-min')),
      '18000',
    );
    await tester.enterText(
      find.byKey(const ValueKey('settings-port-max')),
      '18010',
    );
    await tester.tap(find.byKey(const ValueKey('settings-runtime-save')));
    await tester.pumpAndSettle();

    expect(putBody, isNotNull);
    expect(putBody!['egress_port_min'], 18000);
    expect(putBody!['egress_port_max'], 18010);
    expect(putBody!['advertise_host'], 'proxy.example.com');
    expect(putBody!['test_url'], 'http://test.local/204');
    expect(find.text('服务设置已保存'), findsOneWidget);
  });

  testWidgets('reassign ports asks for confirmation and calls the route', (
    tester,
  ) async {
    var reassigns = 0;
    final client = mockClient((request) async {
      if (request.url.path == '/admin/settings') {
        return jsonResponse({
          'advertise_host': '',
          'test_url': 'http://test.local/204',
          'egress_port_min': 17890,
          'egress_port_max': 17999,
        });
      }
      if (request.url.path == '/admin/egresses/reassign-ports') {
        reassigns++;
        expect(request.method, 'POST');
        return jsonResponse({'reassigned': 2});
      }
      return jsonResponse(const {});
    });
    await pumpPage(
      tester,
      SettingsPage(
        client: client,
        initial: const Settings(baseUrl: 'http://x', adminKey: 'k'),
        onSaved: (_) async {},
        embedded: true,
      ),
    );

    await tester.tap(find.byKey(const ValueKey('settings-reassign-ports')));
    await tester.pumpAndSettle();
    expect(find.text('迁移所有出口到新范围？'), findsOneWidget);
    await tester.tap(find.text('确认迁移'));
    await tester.pumpAndSettle();

    expect(reassigns, 1);
    expect(find.text('已迁移 2 个出口到新范围'), findsOneWidget);
  });
}
