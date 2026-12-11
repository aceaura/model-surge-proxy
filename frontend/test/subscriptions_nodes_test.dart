import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:msp_admin/models.dart';
import 'package:msp_admin/pages/nodes_page.dart';
import 'package:msp_admin/pages/subscriptions_page.dart';

import 'test_support.dart';

void main() {
  testWidgets('subscription empty state reloads on demand', (tester) async {
    var reads = 0;
    final client = mockClient((request) async {
      expect(request.url.path, '/admin/subscriptions');
      reads++;
      return jsonResponse({'subscriptions': []});
    });
    await pumpPage(
      tester,
      SubscriptionsPage(client: client, onOpenSettings: () {}),
    );
    expect(find.textContaining('还没有订阅'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('subscriptions-reload')));
    await tester.pumpAndSettle();
    expect(reads, 2);
  });

  testWidgets('subscription error panel retries into a valid empty state', (
    tester,
  ) async {
    var fail = true;
    final client = mockClient((request) async {
      if (fail) {
        return jsonResponse({
          'error': {
            'code': 'invalid_request',
            'message': '订阅读取失败',
            'status': 500,
          },
        }, 500);
      }
      return jsonResponse({'subscriptions': []});
    });
    await pumpPage(
      tester,
      SubscriptionsPage(client: client, onOpenSettings: () {}),
    );
    expect(find.text('订阅读取失败'), findsOneWidget);
    fail = false;
    await tester.tap(find.text('重试'));
    await tester.pumpAndSettle();
    expect(find.textContaining('还没有订阅'), findsOneWidget);
  });

  testWidgets('subscription refresh sends refresh route and redraws counts', (
    tester,
  ) async {
    var refreshes = 0;
    final client = mockClient((request) async {
      if (request.method == 'POST' &&
          request.url.path == '/admin/subscriptions/sub_1/refresh') {
        refreshes++;
        return jsonResponse({
          'subscription': subscriptionJson(nodeCount: 4),
        });
      }
      return jsonResponse({
        'subscriptions': [subscriptionJson(nodeCount: refreshes == 0 ? 2 : 4)],
      });
    });
    await pumpPage(
      tester,
      SubscriptionsPage(client: client, onOpenSettings: () {}),
    );
    await tester.tap(find.byKey(const ValueKey('subscription-refresh-sub_1')));
    await tester.pumpAndSettle();
    expect(refreshes, 1);
    expect(find.textContaining('节点 4 个'), findsOneWidget);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('node page retries its error panel into an empty state', (
    tester,
  ) async {
    var fail = true;
    final client = mockClient((request) async {
      if (fail) {
        return jsonResponse({
          'error': {'code': 'kernel_unavailable', 'message': '内核不可用'},
        }, 503);
      }
      return jsonResponse({'nodes': []});
    });
    final subscription = Subscription.fromJson(subscriptionJson());
    await pumpPage(
      tester,
      NodesPage(
        client: client,
        subscription: subscription,
        onBack: () {},
        onCreateEgress: (_) {},
      ),
    );
    expect(find.text('请求失败'), findsOneWidget);
    expect(find.text('内核不可用'), findsOneWidget);

    fail = false;
    await tester.tap(find.text('重试'));
    await tester.pumpAndSettle();
    expect(find.text('订阅中暂无节点'), findsOneWidget);
  });

  testWidgets('node refresh and visible delay use their exact API routes', (
    tester,
  ) async {
    var refreshCalls = 0;
    final delayBodies = <Map<String, dynamic>>[];
    final client = mockClient((request) async {
      if (request.url.path.endsWith('/refresh')) {
        refreshCalls++;
        return jsonResponse({'subscription': subscriptionJson(nodeCount: 1)});
      }
      if (request.url.path.endsWith('/delay')) {
        delayBodies.add(jsonDecode(request.body) as Map<String, dynamic>);
        return jsonResponse({
          'results': {
            '香港 01': {'ok': true, 'latency_ms': 38, 'error': ''},
          },
        });
      }
      return jsonResponse({
        'nodes': [nodeJson()],
      });
    });
    await pumpPage(
      tester,
      NodesPage(
        client: client,
        subscription: Subscription.fromJson(subscriptionJson()),
        onBack: () {},
        onCreateEgress: (_) {},
      ),
    );
    await tester.tap(find.byKey(const ValueKey('nodes-delay-visible')));
    await tester.pumpAndSettle();
    expect(delayBodies.single['names'], ['香港 01']);
    expect(find.text('38 ms'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('nodes-refresh')));
    await tester.pumpAndSettle();
    expect(refreshCalls, 1);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('node create action opens a prefilled egress form', (
    tester,
  ) async {
    final client = mockClient((request) async {
      if (request.url.path.endsWith('/nodes')) {
        return jsonResponse({
          'nodes': [nodeJson()],
        });
      }
      return jsonResponse({
        'subscriptions': [subscriptionJson()],
      });
    });
    await pumpPage(
      tester,
      SubscriptionsPage(client: client, onOpenSettings: () {}),
    );
    await tester.tap(find.byKey(const ValueKey('subscription-nodes-sub_1')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('node-create-egress-香港 01')));
    await tester.pumpAndSettle();

    expect(find.text('创建出口'), findsOneWidget);
    expect(
      tester
          .widget<TextFormField>(find.byKey(const ValueKey('egress-name')))
          .controller!
          .text,
      '香港 01',
    );
    expect(find.textContaining('香港 01 · Shadowsocks'), findsOneWidget);
  });
}
