import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:msp_admin/api_client.dart';
import 'package:msp_admin/settings_store.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'test_support.dart';

void main() {
  test('client sends Bearer auth and uses the specified read/probe routes', () async {
    final requests = <http.Request>[];
    final client = mockClient((request) async {
      requests.add(request);
      switch (request.url.path) {
        case '/admin/kernel/status':
          return jsonResponse(kernelJson());
        case '/admin/subscriptions':
          return jsonResponse({
            'subscriptions': [subscriptionJson()],
          });
        case '/admin/subscriptions/sub_1/nodes':
          return jsonResponse({
            'nodes': [nodeJson()],
          });
        case '/admin/subscriptions/sub_1/delay':
          return jsonResponse({
            'results': {
              '香港 01': {'ok': true, 'latency_ms': 21},
            },
          });
        case '/admin/egresses':
          return jsonResponse({
            'egresses': [egressJson()],
          });
        case '/admin/egresses/egr_1/test':
          return jsonResponse({
            'http': {'ok': true, 'latency_ms': 31},
            'socks5': {'ok': true, 'latency_ms': 33},
          });
        case '/admin/egresses/egr_1/endpoint':
          return jsonResponse({'http_url': 'http://x', 'socks5_url': 'socks5h://x'});
        case '/admin/logs':
          return jsonResponse({'entries': [], 'next': 8});
        case '/admin/settings':
          return jsonResponse({
            'advertise_host': 'proxy.local',
            'test_url': 'https://example.com/204',
          });
        default:
          return jsonResponse(const {}, 404);
      }
    });

    expect((await client.getKernelStatus()).listeningCount, 1);
    expect((await client.listSubscriptions()).single.egressCount, 0);
    expect(
      (await client.listNodes('sub_1', q: '香港', type: 'Shadowsocks')).single.name,
      '香港 01',
    );
    expect((await client.delayNodes('sub_1', ['香港 01']))['香港 01']!.latencyMs, 21);
    expect((await client.listEgresses()).single.listenPort, 18091);
    expect((await client.testEgress('egr_1')).ok, isTrue);
    expect((await client.getEndpoint('egr_1', reveal: true)).httpUrl, 'http://x');
    expect((await client.fetchLogs(after: 3, level: 'warn')).$2, 8);
    expect((await client.getRuntimeSettings()).advertiseHost, 'proxy.local');

    expect(
      requests.every(
        (request) =>
            request.headers['Authorization'] == 'Bearer test-admin-key',
      ),
      isTrue,
    );
    final nodes = requests.firstWhere(
      (request) => request.url.path.endsWith('/nodes'),
    );
    expect(nodes.url.queryParameters, {'q': '香港', 'type': 'Shadowsocks'});
    final delay = requests.firstWhere(
      (request) => request.url.path.endsWith('/delay'),
    );
    expect(jsonDecode(delay.body), {
      'names': ['香港 01'],
    });
    final endpoint = requests.firstWhere(
      (request) => request.url.path.endsWith('/endpoint'),
    );
    expect(endpoint.url.queryParameters['reveal'], 'true');
    final logs = requests.firstWhere(
      (request) => request.url.path == '/admin/logs',
    );
    expect(logs.url.queryParameters, {
      'after': '3',
      'limit': '500',
      'level': 'warn',
    });
    client.close();
  });

  test('401 and in_use error bodies map to dedicated exceptions', () async {
    final unauthorized = mockClient(
      (_) async => jsonResponse(const {}, 401),
    );
    await expectLater(
      unauthorized.getKernelStatus(),
      throwsA(isA<UnauthorizedException>()),
    );
    unauthorized.close();

    final inUse = mockClient(
      (_) async => jsonResponse({
        'error': {
          'code': 'in_use',
          'message': '订阅仍被引用',
          'status': 409,
          'refs': ['办公出口'],
        },
      }, 409),
    );
    await expectLater(
      inUse.deleteSubscription('sub_1'),
      throwsA(
        isA<InUseException>().having(
          (error) => error.refs,
          'refs',
          ['办公出口'],
        ),
      ),
    );
    inUse.close();
  });

  test('transport failures map to unreachable with the configured address', () async {
    final client = mockClient(
      (_) async => throw http.ClientException('offline'),
    );
    await expectLater(
      client.getKernelStatus(),
      throwsA(
        isA<UnreachableException>().having(
          (error) => error.baseUrl,
          'baseUrl',
          'http://proxy.test:18080',
        ),
      ),
    );
    client.close();
  });

  test('local settings use msp keys and secrets mask to pure asterisks', () async {
    SharedPreferences.setMockInitialValues(const {});
    final store = SettingsStore();
    await store.save(
      const Settings(baseUrl: 'http://proxy.local', adminKey: 'top-secret'),
    );
    final preferences = await SharedPreferences.getInstance();
    expect(preferences.getString('msp.base_url'), 'http://proxy.local');
    expect(preferences.getString('msp.admin_key'), 'top-secret');
    expect((await store.load()).complete, isTrue);
    expect(mask('top-secret'), '************');
    expect(mask(''), isEmpty);
  });
}
