import 'package:flutter_test/flutter_test.dart';
import 'package:msp_admin/pages/usage_page.dart';

import 'test_support.dart';

void main() {
  testWidgets('usage page renders summary, groups and empty trend', (
    tester,
  ) async {
    final requests = <String>[];
    final client = mockClient((request) async {
      requests.add(request.url.path);
      if (request.url.path == '/admin/usage/summary') {
        return jsonResponse({
          'upload_bytes': 1024,
          'download_bytes': 2048,
          'total_bytes': 3072,
          'connections': 5,
          'active_egresses': 1,
        });
      }
      if (request.url.path == '/admin/usage/trend') {
        return jsonResponse({'granularity': 'hour', 'buckets': []});
      }
      if (request.url.path == '/admin/usage/egresses') {
        return jsonResponse({
          'egresses': [
            {
              'key': 'egr_1',
              'name': '东京节点',
              'upload_bytes': 1024,
              'download_bytes': 2048,
              'total_bytes': 3072,
              'connections': 5,
            },
          ],
        });
      }
      if (request.url.path == '/admin/usage/subscriptions') {
        return jsonResponse({
          'subscriptions': [
            {
              'key': 'sub_1',
              'name': '主订阅',
              'upload_bytes': 1024,
              'download_bytes': 2048,
              'total_bytes': 3072,
              'connections': 5,
            },
          ],
        });
      }
      if (request.url.path == '/admin/egresses') {
        return jsonResponse({'egresses': [egressJson()]});
      }
      return jsonResponse(const {});
    });
    await pumpPage(tester, UsagePage(client: client, onOpenSettings: () {}));

    expect(find.text('总流量'), findsWidgets);
    expect(find.text('全部订阅'), findsOneWidget);
    expect(find.text('3.0 KB'), findsWidgets);
    expect(find.text('5'), findsWidgets);
    expect(find.text('所选范围暂无流量数据'), findsOneWidget);
    expect(find.text('东京节点'), findsOneWidget);
    expect(find.text('按小时'), findsOneWidget);

    await tester.tap(find.text('订阅统计'));
    await tester.pumpAndSettle();
    expect(find.text('主订阅'), findsOneWidget);
    expect(find.text('东京节点'), findsNothing);
    expect(requests, contains('/admin/usage/summary'));
    expect(requests, contains('/admin/usage/egresses'));
  });

  testWidgets('subscription filter cascades and sends subscription param', (
    tester,
  ) async {
    final queries = <String>[];
    final client = mockClient((request) async {
      if (request.url.path == '/admin/usage/summary') {
        queries.add(request.url.query);
        return jsonResponse(const {});
      }
      if (request.url.path == '/admin/usage/trend') {
        return jsonResponse({'granularity': 'day', 'buckets': []});
      }
      if (request.url.path == '/admin/egresses') {
        return jsonResponse({'egresses': [egressJson()]});
      }
      if (request.url.path == '/admin/subscriptions') {
        return jsonResponse({'subscriptions': [subscriptionJson()]});
      }
      return jsonResponse(const {});
    });
    await pumpPage(tester, UsagePage(client: client, onOpenSettings: () {}));
    expect(find.text('全部订阅'), findsOneWidget);

    await tester.tap(find.text('全部订阅'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('主订阅').last);
    await tester.pumpAndSettle();

    expect(queries.last, contains('subscription=sub_1'));
    expect(find.text('主订阅'), findsWidgets);
    expect(find.text('全部出口'), findsOneWidget);
  });

  testWidgets('usage range change re-queries with time bounds', (tester) async {
    final queries = <String>[];
    final client = mockClient((request) async {
      if (request.url.path == '/admin/usage/summary') {
        queries.add(request.url.query);
        return jsonResponse(const {});
      }
      if (request.url.path == '/admin/usage/trend') {
        return jsonResponse({'granularity': 'day', 'buckets': []});
      }
      if (request.url.path == '/admin/egresses') {
        return jsonResponse({'egresses': [egressJson()]});
      }
      return jsonResponse(const {});
    });
    await pumpPage(tester, UsagePage(client: client, onOpenSettings: () {}));
    expect(queries.single, contains('start='));
    expect(queries.single, contains('end='));

    await tester.tap(find.text('当天'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('全部').last);
    await tester.pumpAndSettle();

    expect(queries.length, 2);
    expect(queries.last, isNot(contains('start=')));
  });
}
