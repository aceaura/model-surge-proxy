import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:msp_admin/api_client.dart';
import 'package:msp_admin/settings_store.dart';
import 'package:msp_admin/theme.dart';

ApiClient mockClient(Future<http.Response> Function(http.Request) handler) {
  return ApiClient(
    baseUrl: 'http://proxy.test:18080',
    adminKey: 'test-admin-key',
    httpClient: MockClient(handler),
  );
}

http.Response jsonResponse(Object? body, [int status = 200]) => http.Response(
  jsonEncode(body),
  status,
  headers: {'content-type': 'application/json; charset=utf-8'},
);

Map<String, dynamic> kernelJson() => {
  'state': 'ready',
  'version': '1.19.34',
  'last_error': '',
  'started_at': '2026-12-10T01:20:00Z',
  'egress_count': 1,
  'listening_count': 1,
};

Map<String, dynamic> subscriptionJson({
  String id = 'sub_1',
  String name = '主订阅',
  int nodeCount = 2,
  int egressCount = 0,
  String lastError = '',
}) => {
  'id': id,
  'name': name,
  'has_url': true,
  'url_host': 'sub.example.com',
  'auto_update': true,
  'interval_minutes': 1440,
  'node_count': nodeCount,
  'egress_count': egressCount,
  'updated_ok_at': '2026-12-10T01:20:00Z',
  'last_error': lastError,
};

Map<String, dynamic> nodeJson({
  String name = '香港 01',
  String type = 'Shadowsocks',
  int? latencyMs,
  List<String> egressIds = const [],
}) => {
  'name': name,
  'type': type,
  'latency_ms': latencyMs,
  'timed_out': false,
  'error': '',
  'egress_ids': egressIds,
};

Map<String, dynamic> egressJson({
  String id = 'egr_1',
  String name = '办公出口',
  String status = 'ready',
}) => {
  'id': id,
  'name': name,
  'subscription_id': 'sub_1',
  'subscription_name': '主订阅',
  'node_name': '香港 01',
  'node_type': 'Shadowsocks',
  'listen_port': 18091,
  'username': 'msp_1234abcd',
  'has_password': true,
  'enabled': true,
  'status': status,
  'last_test': null,
  'created_at': '2026-12-10T01:20:00Z',
  'updated_at': '2026-12-10T01:20:00Z',
};

Future<void> pumpPage(
  WidgetTester tester,
  Widget page, {
  Size size = const Size(1400, 1000),
}) async {
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(
    MaterialApp(theme: buildAppTheme(), home: Scaffold(body: page)),
  );
  await tester.pumpAndSettle();
}

Future<void> tapVisible(WidgetTester tester, Finder finder) async {
  await tester.ensureVisible(finder);
  await tester.pumpAndSettle();
  await tester.tap(finder);
  await tester.pumpAndSettle();
}

class MemorySettingsStore extends SettingsStore {
  MemorySettingsStore(this.value);
  Settings value;

  @override
  Future<Settings> load() async => value;

  @override
  Future<void> save(Settings settings) async {
    value = settings;
  }

  @override
  Future<void> clear() async {
    value = Settings.empty;
  }
}
