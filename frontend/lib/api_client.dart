/// The single HTTP boundary between the admin UI and ModelSurge Proxy.
///
/// Request headers never enter UI logs. Transport, authentication, validation,
/// and in-use failures remain distinct so pages can offer useful recovery.
library;

import 'dart:convert';

import 'package:http/http.dart' as http;

import 'models.dart';

sealed class ApiException implements Exception {
  const ApiException(this.message);
  final String message;

  @override
  String toString() => message;
}

class UnreachableException extends ApiException {
  const UnreachableException(this.baseUrl, String message) : super(message);
  final String baseUrl;
}

class UnauthorizedException extends ApiException {
  const UnauthorizedException() : super('管理密钥无效');
}

class ValidationException extends ApiException {
  const ValidationException(this.code, super.message, this.status);
  final String code;
  final int status;
}

class InUseException extends ValidationException {
  const InUseException(String message, this.refs)
    : super('in_use', message, 409);

  final List<String> refs;
}

class ApiClient {
  ApiClient({
    required this.baseUrl,
    required this.adminKey,
    http.Client? httpClient,
  }) : _http = httpClient ?? http.Client();

  final String baseUrl;
  final String adminKey;
  final http.Client _http;

  static const _timeout = Duration(seconds: 15);

  Map<String, String> get _headers => {
    'Authorization': 'Bearer $adminKey',
    'Content-Type': 'application/json',
  };

  Uri _uri(String path, [Map<String, String>? query]) {
    final root = baseUrl.endsWith('/')
        ? baseUrl.substring(0, baseUrl.length - 1)
        : baseUrl;
    return Uri.parse('$root$path').replace(queryParameters: query);
  }

  Future<Map<String, dynamic>> _send(
    String method,
    String path, {
    Map<String, String>? query,
    Map<String, dynamic>? body,
    Duration? timeout,
  }) async {
    final request = http.Request(method, _uri(path, query))
      ..headers.addAll(_headers);
    if (body != null) request.body = jsonEncode(body);

    http.Response response;
    try {
      final streamed = await _http.send(request).timeout(timeout ?? _timeout);
      response = await http.Response.fromStream(streamed);
    } catch (_) {
      throw UnreachableException(baseUrl, '无法连接服务：$baseUrl');
    }

    if (response.statusCode == 401) throw const UnauthorizedException();
    if (response.statusCode == 204) return const {};
    if (response.statusCode >= 200 && response.statusCode < 300) {
      if (response.body.isEmpty) return const {};
      return jsonDecode(response.body) as Map<String, dynamic>;
    }
    throw _validationOf(response);
  }

  ValidationException _validationOf(http.Response response) {
    try {
      final decoded = jsonDecode(response.body) as Map<String, dynamic>;
      final error = decoded['error'] as Map<String, dynamic>;
      final code = error['code'] as String? ?? 'unknown';
      final message = error['message'] as String? ?? '请求失败';
      if (response.statusCode == 409 && code == 'in_use') {
        return InUseException(
          message,
          (error['refs'] as List<dynamic>? ?? const [])
              .map((value) => '$value')
              .toList(growable: false),
        );
      }
      return ValidationException(code, message, response.statusCode);
    } catch (_) {
      return ValidationException(
        'unknown',
        '请求失败（HTTP ${response.statusCode}）',
        response.statusCode,
      );
    }
  }

  Map<String, String>? _usageQuery({
    String egress = '',
    String subscription = '',
    DateTime? start,
    DateTime? end,
  }) {
    final query = <String, String>{};
    if (egress.isNotEmpty) query['egress'] = egress;
    if (subscription.isNotEmpty) query['subscription'] = subscription;
    if (start != null) query['start'] = start.toUtc().toIso8601String();
    if (end != null) query['end'] = end.toUtc().toIso8601String();
    return query.isEmpty ? null : query;
  }

  Future<UsageSummary> usageSummary({
    String egress = '',
    String subscription = '',
    DateTime? start,
    DateTime? end,
  }) async {
    final body = await _send(
      'GET',
      '/admin/usage/summary',
      query: _usageQuery(
        egress: egress,
        subscription: subscription,
        start: start,
        end: end,
      ),
    );
    return UsageSummary.fromJson(body);
  }

  Future<(String, List<UsageBucket>)> usageTrend({
    String egress = '',
    String subscription = '',
    DateTime? start,
    DateTime? end,
    String granularity = '',
  }) async {
    final query =
        _usageQuery(
          egress: egress,
          subscription: subscription,
          start: start,
          end: end,
        ) ??
        {};
    if (granularity.isNotEmpty) query['granularity'] = granularity;
    final body = await _send(
      'GET',
      '/admin/usage/trend',
      query: query.isEmpty ? null : query,
    );
    final buckets = (body['buckets'] as List<dynamic>? ?? const [])
        .map((item) => UsageBucket.fromJson(item as Map<String, dynamic>))
        .toList();
    return (body['granularity'] as String? ?? 'day', buckets);
  }

  Future<List<UsageEgressGroup>> usageEgresses({
    String egress = '',
    String subscription = '',
    DateTime? start,
    DateTime? end,
  }) async {
    final body = await _send(
      'GET',
      '/admin/usage/egresses',
      query: _usageQuery(
        egress: egress,
        subscription: subscription,
        start: start,
        end: end,
      ),
    );
    return (body['egresses'] as List<dynamic>? ?? const [])
        .map((item) => UsageEgressGroup.fromJson(item as Map<String, dynamic>))
        .toList();
  }

  Future<List<UsageEgressGroup>> usageSubscriptions({
    String egress = '',
    String subscription = '',
    DateTime? start,
    DateTime? end,
  }) async {
    final body = await _send(
      'GET',
      '/admin/usage/subscriptions',
      query: _usageQuery(
        egress: egress,
        subscription: subscription,
        start: start,
        end: end,
      ),
    );
    return (body['subscriptions'] as List<dynamic>? ?? const [])
        .map((item) => UsageEgressGroup.fromJson(item as Map<String, dynamic>))
        .toList();
  }

  Future<KernelStatus> getKernelStatus() async {
    final body = await _send('GET', '/admin/kernel/status');
    return KernelStatus.fromJson(body);
  }

  Future<List<Subscription>> listSubscriptions() async {
    final body = await _send('GET', '/admin/subscriptions');
    return (body['subscriptions'] as List<dynamic>? ?? const [])
        .map((value) => Subscription.fromJson(value as Map<String, dynamic>))
        .toList(growable: false);
  }

  Future<Subscription> getSubscription(String id) async {
    final body = await _send(
      'GET',
      '/admin/subscriptions/${Uri.encodeComponent(id)}',
    );
    return Subscription.fromJson(body['subscription'] as Map<String, dynamic>);
  }

  Future<Subscription> createSubscription({
    required String name,
    required String url,
    required bool autoUpdate,
    required int intervalMinutes,
  }) async {
    final body = await _send(
      'POST',
      '/admin/subscriptions',
      body: {
        'name': name,
        'url': url,
        'auto_update': autoUpdate,
        'interval_minutes': intervalMinutes,
      },
      timeout: const Duration(seconds: 60),
    );
    return Subscription.fromJson(body['subscription'] as Map<String, dynamic>);
  }

  /// A null URL preserves the stored secret URL; an empty form field maps here.
  Future<Subscription> updateSubscription(
    String id, {
    required String name,
    String? url,
    required bool autoUpdate,
    required int intervalMinutes,
  }) async {
    final body = await _send(
      'PUT',
      '/admin/subscriptions/${Uri.encodeComponent(id)}',
      body: {
        'name': name,
        'url': ?url,
        'auto_update': autoUpdate,
        'interval_minutes': intervalMinutes,
      },
      timeout: const Duration(seconds: 60),
    );
    return Subscription.fromJson(body['subscription'] as Map<String, dynamic>);
  }

  Future<void> deleteSubscription(String id) => _send(
    'DELETE',
    '/admin/subscriptions/${Uri.encodeComponent(id)}',
    timeout: const Duration(seconds: 60),
  );

  Future<Subscription> refreshSubscription(String id) async {
    final body = await _send(
      'POST',
      '/admin/subscriptions/${Uri.encodeComponent(id)}/refresh',
      timeout: const Duration(seconds: 60),
    );
    return Subscription.fromJson(body['subscription'] as Map<String, dynamic>);
  }

  Future<List<Node>> listNodes(
    String subscriptionId, {
    String q = '',
    String type = '',
  }) async {
    final body = await _send(
      'GET',
      '/admin/subscriptions/${Uri.encodeComponent(subscriptionId)}/nodes',
      query: {
        if (q.isNotEmpty) 'q': q,
        if (type.isNotEmpty) 'type': type,
      },
    );
    return (body['nodes'] as List<dynamic>? ?? const [])
        .map((value) => Node.fromJson(value as Map<String, dynamic>))
        .toList(growable: false);
  }

  Future<Map<String, ProbeResult>> delayNodes(
    String subscriptionId,
    List<String> names,
  ) async {
    final body = await _send(
      'POST',
      '/admin/subscriptions/${Uri.encodeComponent(subscriptionId)}/delay',
      body: {'names': names},
      timeout: const Duration(seconds: 15),
    );
    final results = body['results'];
    if (results is! Map<String, dynamic>) return const {};
    return results.map(
      (name, value) => MapEntry(
        name,
        ProbeResult.fromJson(value as Map<String, dynamic>),
      ),
    );
  }

  Future<List<Egress>> listEgresses() async {
    final body = await _send('GET', '/admin/egresses');
    return (body['egresses'] as List<dynamic>? ?? const [])
        .map((value) => Egress.fromJson(value as Map<String, dynamic>))
        .toList(growable: false);
  }

  Future<Egress> getEgress(String id) async {
    final body = await _send(
      'GET',
      '/admin/egresses/${Uri.encodeComponent(id)}',
    );
    return Egress.fromJson(body['egress'] as Map<String, dynamic>);
  }

  Future<Egress> createEgress({
    required String name,
    required String subscriptionId,
    required String nodeName,
    required String username,
    required String password,
    required bool enabled,
  }) async {
    final body = await _send(
      'POST',
      '/admin/egresses',
      body: {
        'name': name,
        'subscription_id': subscriptionId,
        'node_name': nodeName,
        'username': username,
        'password': password,
        'enabled': enabled,
      },
      timeout: const Duration(seconds: 60),
    );
    return Egress.fromJson(body['egress'] as Map<String, dynamic>);
  }

  /// Null password preserves the current credential on the server.
  Future<Egress> updateEgress(
    String id, {
    required String name,
    required String subscriptionId,
    required String nodeName,
    required String username,
    String? password,
    required bool enabled,
  }) async {
    final body = await _send(
      'PUT',
      '/admin/egresses/${Uri.encodeComponent(id)}',
      body: {
        'name': name,
        'subscription_id': subscriptionId,
        'node_name': nodeName,
        'username': username,
        'password': ?password,
        'enabled': enabled,
      },
      timeout: const Duration(seconds: 60),
    );
    return Egress.fromJson(body['egress'] as Map<String, dynamic>);
  }

  Future<void> deleteEgress(String id) => _send(
    'DELETE',
    '/admin/egresses/${Uri.encodeComponent(id)}',
    timeout: const Duration(seconds: 60),
  );

  Future<EgressTestResult> testEgress(String id) async {
    final body = await _send(
      'POST',
      '/admin/egresses/${Uri.encodeComponent(id)}/test',
      timeout: const Duration(seconds: 20),
    );
    return EgressTestResult.fromJson(body);
  }

  Future<Endpoint> getEndpoint(String id, {bool reveal = false}) async {
    final body = await _send(
      'GET',
      '/admin/egresses/${Uri.encodeComponent(id)}/endpoint',
      query: reveal ? const {'reveal': 'true'} : null,
    );
    return Endpoint.fromJson(body);
  }

  Future<(List<LogEntry>, int)> fetchLogs({
    int after = 0,
    String level = 'all',
    int limit = 500,
  }) async {
    final body = await _send(
      'GET',
      '/admin/logs',
      query: {
        'after': '$after',
        'limit': '$limit',
        if (level != 'all') 'level': level,
      },
    );
    final entries = (body['entries'] as List<dynamic>? ?? const [])
        .map((value) => LogEntry.fromJson(value as Map<String, dynamic>))
        .toList(growable: false);
    return (entries, _readNext(body['next']));
  }

  Future<SiteCheckResult> checkEgressSite(
    String id,
    String url, {
    int? maxBytes,
  }) async {
    final body = await _send(
      'POST',
      '/admin/egresses/${Uri.encodeComponent(id)}/check',
      body: {'kind': 'site', 'url': url, 'max_bytes': ?maxBytes},
      timeout: const Duration(seconds: 40),
    );
    return SiteCheckResult.fromJson(body);
  }

  Future<SiteCheckResult> checkEgressSpeed(String id, String url) async {
    final body = await _send(
      'POST',
      '/admin/egresses/${Uri.encodeComponent(id)}/check',
      body: {'kind': 'speed', 'url': url},
      timeout: const Duration(seconds: 90),
    );
    return SiteCheckResult.fromJson(body);
  }

  Future<GeoInfo> checkEgressGeo(String id) async {
    final body = await _send(
      'POST',
      '/admin/egresses/${Uri.encodeComponent(id)}/check',
      body: {'kind': 'geo'},
      timeout: const Duration(seconds: 40),
    );
    return GeoInfo.fromJson(body);
  }

  Future<int> reassignEgressPorts() async {
    final body = await _send('POST', '/admin/egresses/reassign-ports');
    return _readNext(body['reassigned']);
  }

  Future<RuntimeSettings> getRuntimeSettings() async {
    final body = await _send('GET', '/admin/settings');
    return RuntimeSettings.fromJson(body);
  }

  Future<RuntimeSettings> updateRuntimeSettings({
    required String advertiseHost,
    required String testUrl,
    int? portMin,
    int? portMax,
  }) async {
    final body = await _send(
      'PUT',
      '/admin/settings',
      body: {
        'advertise_host': advertiseHost,
        'test_url': testUrl,
        'egress_port_min': ?portMin,
        'egress_port_max': ?portMax,
      },
    );
    return RuntimeSettings.fromJson(body);
  }

  static int _readNext(Object? value) =>
      value is num ? value.toInt() : int.tryParse('$value') ?? 0;

  void close() => _http.close();
}
