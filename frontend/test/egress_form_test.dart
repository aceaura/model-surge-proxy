import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:msp_admin/models.dart';
import 'package:msp_admin/pages/egress_form.dart';
import 'package:msp_admin/ui/unsaved_changes.dart';

import 'test_support.dart';

Future<List<Map<String, dynamic>>> pumpEgressForm(
  WidgetTester tester, {
  Egress? editing,
  String initialNodeName = '',
  UnsavedChangesController? unsaved,
  ValueChanged<bool>? onDone,
}) async {
  final writes = <Map<String, dynamic>>[];
  final client = mockClient((request) async {
    if (request.url.path.endsWith('/nodes')) {
      return jsonResponse({
        'nodes': [nodeJson()],
      });
    }
    if (request.url.path.endsWith('/endpoint')) {
      expect(request.url.queryParameters['reveal'], 'true');
      return jsonResponse({
        'http_url':
            'http://msp_1234abcd:stored_password@proxy.example.com:18091',
        'socks5_url':
            'socks5h://msp_1234abcd:stored_password@proxy.example.com:18091',
      });
    }
    if (request.method == 'POST' || request.method == 'PUT') {
      writes.add(jsonDecode(request.body) as Map<String, dynamic>);
    }
    return jsonResponse({
      'egress': editing == null
          ? egressJson(name: initialNodeName.isEmpty ? '新出口' : initialNodeName)
          : egressJson(id: editing.id, name: editing.name),
    }, editing == null ? 201 : 200);
  });
  await pumpPage(
    tester,
    UnsavedChangesScope(
      controller: unsaved ?? UnsavedChangesController(),
      child: EgressForm(
        client: client,
        subscriptions: [Subscription.fromJson(subscriptionJson())],
        editing: editing,
        initialNodeName: initialNodeName,
        onDone: onDone ?? (_) {},
      ),
    ),
  );
  return writes;
}

void main() {
  testWidgets('generated password is masked, explicitly revealed, regenerated', (
    tester,
  ) async {
    await pumpEgressForm(tester);
    TextField passwordField() => tester.widget<TextField>(
      find.descendant(
        of: find.byKey(const ValueKey('egress-password')),
        matching: find.byType(TextField),
      ),
    );
    String password() => tester
        .widget<TextFormField>(find.byKey(const ValueKey('egress-password')))
        .controller!
        .text;

    expect(passwordField().obscureText, isTrue);
    expect(passwordField().obscuringCharacter, '*');
    expect(password(), isNotEmpty);
    expect(password(), hasLength(43));
    expect(password(), matches(RegExp(r'^[A-Za-z0-9_-]+$')));

    final original = password();
    await tapVisible(
      tester,
      find.byKey(const ValueKey('egress-password-eye')),
    );
    expect(passwordField().obscureText, isFalse);
    expect(password(), original);

    await tapVisible(
      tester,
      find.byKey(const ValueKey('egress-password-regenerate')),
    );
    expect(password(), isNot(original));
    expect(password(), hasLength(43));
    expect(passwordField().obscureText, isTrue);
  });

  testWidgets('dirty form cancel stays and discard leaves through shared guard', (
    tester,
  ) async {
    bool? done;
    await pumpEgressForm(
      tester,
      unsaved: UnsavedChangesController(),
      onDone: (saved) => done = saved,
    );
    await tester.enterText(
      find.byKey(const ValueKey('egress-name')),
      '尚未保存',
    );
    await tapVisible(tester, find.widgetWithText(TextButton, '取消'));
    expect(find.text('有未保存的修改'), findsOneWidget);

    await tester.tap(find.text('取消').last);
    await tester.pumpAndSettle();
    expect(done, isNull);
    expect(find.byKey(const ValueKey('egress-name')), findsOneWidget);

    await tapVisible(tester, find.widgetWithText(TextButton, '取消'));
    await tester.tap(find.text('放弃修改'));
    await tester.pumpAndSettle();
    expect(done, isFalse);
  });

  testWidgets('edit eye reveals stored password only through reveal endpoint', (
    tester,
  ) async {
    final editing = Egress.fromJson(egressJson());
    await pumpEgressForm(tester, editing: editing);
    final formField = tester.widget<TextFormField>(
      find.byKey(const ValueKey('egress-password')),
    );
    final inputBefore = tester.widget<TextField>(
      find.descendant(
        of: find.byKey(const ValueKey('egress-password')),
        matching: find.byType(TextField),
      ),
    );
    expect(formField.controller!.text, isEmpty);
    expect(inputBefore.decoration!.hintText, '************');

    await tapVisible(
      tester,
      find.byKey(const ValueKey('egress-password-eye')),
    );
    expect(formField.controller!.text, 'stored_password');
    final input = tester.widget<TextField>(
      find.descendant(
        of: find.byKey(const ValueKey('egress-password')),
        matching: find.byType(TextField),
      ),
    );
    expect(input.obscureText, isFalse);
  });

  testWidgets('create submits the selected node, generated credentials, enabled', (
    tester,
  ) async {
    final writes = await pumpEgressForm(tester, initialNodeName: '香港 01');
    await tapVisible(tester, find.widgetWithText(FilledButton, '创建'));
    expect(writes, hasLength(1));
    final body = writes.single;
    expect(body['name'], '香港 01');
    expect(body['subscription_id'], 'sub_1');
    expect(body['node_name'], '香港 01');
    expect(body['username'], matches(RegExp(r'^msp_[0-9a-f]{8}$')));
    expect(body['password'], hasLength(43));
    expect(body['enabled'], isTrue);
    expect(body.containsKey('listen_port'), isFalse);
    await tester.pump(const Duration(seconds: 4));
  });
}
