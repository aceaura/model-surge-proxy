import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:msp_admin/api_client.dart';
import 'package:msp_admin/pages/probe_page.dart';

import 'test_support.dart';

ApiClient _client() {
  return mockClient((request) async {
    if (request.url.path == '/admin/egresses') {
      return jsonResponse({'egresses': [egressJson()]});
    }
    if (request.url.path == '/admin/egresses/egr_1/check') {
      final body = jsonDecode(request.body) as Map<String, dynamic>;
      if (body['kind'] == 'geo') {
        return jsonResponse({
          'ok': true,
          'ip': '203.0.113.9',
          'country': 'United States',
          'country_code': 'US',
          'isp': 'Zenlayer Inc',
          'org': 'Zenlayer Inc',
          'as': 'AS21859',
          'location': 'Los Angeles, California',
          'timezone': 'America/Los_Angeles',
          'lat': 34.05,
          'lon': -118.24,
        });
      }
      if (body['kind'] == 'speed') {
        return jsonResponse({
          'ok': true,
          'status_code': 200,
          'latency_ms': 200,
          'bytes': 10485760,
          'duration_ms': 2000,
          'speed_bps': 5242880,
        });
      }
      return jsonResponse({
        'ok': true,
        'status_code': 200,
        'latency_ms': 123,
        'bytes': 2048,
        'duration_ms': 150,
        'speed_bps': 13653,
      });
    }
    return jsonResponse(const {});
  });
}

void main() {
  testWidgets('preset site check shows latency per tile', (tester) async {
    await pumpPage(tester, ProbePage(client: _client(), onOpenSettings: () {}));
    expect(find.text('Apple'), findsOneWidget);
    expect(find.text('GitHub'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('probe-site-Apple')));
    await tester.pumpAndSettle();
    expect(find.text('123 ms'), findsOneWidget);
  });

  testWidgets('custom site check posts url and shows status line', (
    tester,
  ) async {
    await pumpPage(tester, ProbePage(client: _client(), onOpenSettings: () {}));
    await tester.enterText(
      find.byKey(const ValueKey('probe-custom-url')),
      'https://example.com',
    );
    await tester.tap(find.byKey(const ValueKey('probe-custom-check')));
    await tester.pumpAndSettle();
    expect(find.text('HTTP 200 · 123 ms · 2.0 KB'), findsOneWidget);
  });

  testWidgets('geo check reveals masked IP on demand', (tester) async {
    await pumpPage(tester, ProbePage(client: _client(), onOpenSettings: () {}));
    await tester.tap(find.byKey(const ValueKey('probe-geo-check')));
    await tester.pumpAndSettle();

    expect(find.textContaining('United States', findRichText: true), findsWidgets);
    expect(find.text('••••••••'), findsOneWidget);
    expect(find.text('203.0.113.9'), findsNothing);
    await tester.tap(find.byKey(const ValueKey('probe-ip-eye')));
    await tester.pumpAndSettle();
    expect(find.text('203.0.113.9'), findsOneWidget);
  });

  testWidgets('speed check reports average throughput', (tester) async {
    await pumpPage(tester, ProbePage(client: _client(), onOpenSettings: () {}));
    await tester.tap(find.byKey(const ValueKey('probe-speed-check')));
    await tester.pumpAndSettle();
    expect(find.textContaining('平均 5.00 MB/s'), findsOneWidget);
  });
}
