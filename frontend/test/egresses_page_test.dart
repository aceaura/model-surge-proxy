import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:msp_admin/pages/egresses_page.dart';
import 'package:msp_admin/theme.dart';

import 'test_support.dart';

void main() {
  testWidgets('copy HTTP and SOCKS5 reveal credentials and set exact clipboard', (
    tester,
  ) async {
    String? clipboard;
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(SystemChannels.platform, (
      call,
    ) async {
      if (call.method == 'Clipboard.setData') {
        clipboard = (call.arguments as Map<Object?, Object?>)['text'] as String?;
      }
      return null;
    });
    addTearDown(
      () => messenger.setMockMethodCallHandler(SystemChannels.platform, null),
    );
    final revealQueries = <String>[];
    final client = mockClient((request) async {
      if (request.url.path == '/admin/egresses') {
        return jsonResponse({
          'egresses': [egressJson()],
        });
      }
      if (request.url.path == '/admin/subscriptions') {
        return jsonResponse({
          'subscriptions': [subscriptionJson()],
        });
      }
      if (request.url.path == '/admin/egresses/egr_1/endpoint') {
        revealQueries.add(request.url.query);
        return jsonResponse({
          'http_url':
              'http://msp_1234abcd:secret_password@proxy.example.com:18091',
          'socks5_url':
              'socks5h://msp_1234abcd:secret_password@proxy.example.com:18091',
        });
      }
      return jsonResponse(const {});
    });
    await pumpPage(
      tester,
      EgressesPage(client: client, onOpenSettings: () {}),
    );

    await tester.tap(find.byKey(const ValueKey('egress-copy-egr_1')));
    await tester.pumpAndSettle();

    final menu = tester.widget<PopupMenuButton<String>>(
      find.byKey(const ValueKey('egress-copy-egr_1')),
    );
    final shape = menu.shape! as RoundedRectangleBorder;
    expect(menu.color, AppTokens.light.surface);
    expect(shape.side.color, AppTokens.light.border);
    expect(shape.borderRadius, BorderRadius.circular(AppConst.radiusCtrl));
    expect(menu.position, PopupMenuPosition.under);
    final httpItem = tester.widget<PopupMenuItem<String>>(
      find.byKey(const ValueKey('egress-copy-http-egr_1')),
    );
    expect(httpItem.height, 42);
    expect(httpItem.textStyle?.fontSize, 13);
    expect(
      find.descendant(
        of: find.byKey(const ValueKey('egress-copy-http-egr_1')),
        matching: find.byIcon(Icons.link_outlined),
      ),
      findsOneWidget,
    );
    expect(
      find.descendant(
        of: find.byKey(const ValueKey('egress-copy-socks5-egr_1')),
        matching: find.byIcon(Icons.lan_outlined),
      ),
      findsOneWidget,
    );

    await tester.tap(find.byKey(const ValueKey('egress-copy-http-egr_1')));
    await tester.pumpAndSettle();
    expect(
      clipboard,
      'http://msp_1234abcd:secret_password@proxy.example.com:18091',
    );

    await tester.tap(find.byKey(const ValueKey('egress-copy-egr_1')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('egress-copy-socks5-egr_1')));
    await tester.pumpAndSettle();
    expect(
      clipboard,
      'socks5h://msp_1234abcd:secret_password@proxy.example.com:18091',
    );
    expect(revealQueries, ['reveal=true', 'reveal=true']);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('test dialog reports HTTP latency and SOCKS5 error separately', (
    tester,
  ) async {
    var tests = 0;
    final client = mockClient((request) async {
      if (request.url.path == '/admin/egresses') {
        return jsonResponse({
          'egresses': [egressJson()],
        });
      }
      if (request.url.path == '/admin/subscriptions') {
        return jsonResponse({
          'subscriptions': [subscriptionJson()],
        });
      }
      if (request.url.path == '/admin/egresses/egr_1/test') {
        tests++;
        expect(request.method, 'POST');
        return jsonResponse({
          'http': {'ok': true, 'latency_ms': 42, 'error': ''},
          'socks5': {
            'ok': false,
            'latency_ms': 0,
            'error': '认证失败',
          },
        });
      }
      return jsonResponse(const {});
    });
    await pumpPage(
      tester,
      EgressesPage(client: client, onOpenSettings: () {}),
    );
    await tester.tap(find.byKey(const ValueKey('egress-test-egr_1')));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 500));

    expect(tests, 1);
    expect(find.byKey(const ValueKey('egress-test-result')), findsOneWidget);
    expect(find.text('HTTP'), findsOneWidget);
    expect(find.text('SOCKS5'), findsOneWidget);
    expect(find.text('42 ms'), findsOneWidget);
    expect(find.text('认证失败'), findsOneWidget);

    await tester.tap(find.text('知道了'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('egress-test-result')), findsNothing);
  });
}
