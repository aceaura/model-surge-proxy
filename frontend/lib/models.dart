/// Typed views returned by the ModelSurge Proxy management API.
///
/// Secret-bearing subscription URLs and egress passwords deliberately have no
/// fields here. They are only accepted as form input or returned by the
/// explicit endpoint reveal operation.
library;

DateTime? _date(Object? value) => DateTime.tryParse(value as String? ?? '');
int _int(Object? value, [int fallback = 0]) =>
    value is num ? value.toInt() : int.tryParse('$value') ?? fallback;

class KernelStatus {
  const KernelStatus({
    required this.state,
    this.version = '',
    this.lastError = '',
    this.startedAt,
    this.egressCount = 0,
    this.listeningCount = 0,
  });

  final String state;
  final String version;
  final String lastError;
  final DateTime? startedAt;
  final int egressCount;
  final int listeningCount;

  factory KernelStatus.fromJson(Map<String, dynamic> json) => KernelStatus(
    state: json['state'] as String? ?? 'unknown',
    version: json['version'] as String? ?? '',
    lastError: json['last_error'] as String? ?? '',
    startedAt: _date(json['started_at']),
    egressCount: _int(json['egress_count']),
    listeningCount: _int(json['listening_count']),
  );
}

class Subscription {
  const Subscription({
    required this.id,
    required this.name,
    this.hasUrl = false,
    this.urlHost = '',
    this.autoUpdate = true,
    this.intervalMinutes = 1440,
    this.nodeCount = 0,
    this.egressCount = 0,
    this.updatedOkAt,
    this.lastError = '',
    this.lastErrorAt,
  });

  final String id;
  final String name;
  final bool hasUrl;
  final String urlHost;
  final bool autoUpdate;
  final int intervalMinutes;
  final int nodeCount;
  final int egressCount;
  final DateTime? updatedOkAt;
  final String lastError;
  final DateTime? lastErrorAt;

  factory Subscription.fromJson(Map<String, dynamic> json) => Subscription(
    id: json['id'] as String? ?? '',
    name: json['name'] as String? ?? '',
    hasUrl: json['has_url'] as bool? ?? false,
    urlHost: json['url_host'] as String? ?? '',
    autoUpdate: json['auto_update'] as bool? ?? true,
    intervalMinutes: _int(json['interval_minutes'], 1440),
    nodeCount: _int(json['node_count']),
    egressCount: _int(json['egress_count'] ?? json['egress_refs']),
    updatedOkAt: _date(json['updated_ok_at']),
    lastError: json['last_error'] as String? ?? '',
    lastErrorAt: _date(json['last_error_at']),
  );
}

class Node {
  const Node({
    required this.name,
    required this.type,
    this.latencyMs,
    this.timedOut = false,
    this.error = '',
    this.egressIds = const [],
  });

  final String name;
  final String type;
  final int? latencyMs;
  final bool timedOut;
  final String error;
  final List<String> egressIds;

  bool get hasEgress => egressIds.isNotEmpty;
  String get egressId => egressIds.isEmpty ? '' : egressIds.first;

  Node copyWith({
    int? latencyMs,
    bool clearLatency = false,
    bool? timedOut,
    String? error,
    List<String>? egressIds,
  }) => Node(
    name: name,
    type: type,
    latencyMs: clearLatency ? null : latencyMs ?? this.latencyMs,
    timedOut: timedOut ?? this.timedOut,
    error: error ?? this.error,
    egressIds: egressIds ?? this.egressIds,
  );

  factory Node.fromJson(Map<String, dynamic> json) {
    final ids = <String>[
      ...?((json['egress_ids'] ?? json['egresses']) as List<dynamic>?)
          ?.map((value) => '$value'),
    ];
    for (final key in ['egress_id', 'proxy_id', 'profile_id']) {
      final value = json[key] as String? ?? '';
      if (value.isNotEmpty && !ids.contains(value)) ids.add(value);
    }
    return Node(
      name: json['name'] as String? ?? '',
      type: json['type'] as String? ?? json['node_type'] as String? ?? '',
      latencyMs: (json['latency_ms'] as num?)?.toInt(),
      timedOut: json['timeout'] as bool? ?? json['timed_out'] as bool? ?? false,
      error: json['error'] as String? ?? '',
      egressIds: List.unmodifiable(ids),
    );
  }
}

class ProbeResult {
  const ProbeResult({
    required this.ok,
    this.latencyMs = 0,
    this.error = '',
  });

  final bool ok;
  final int latencyMs;
  final String error;

  factory ProbeResult.fromJson(Map<String, dynamic>? json) => ProbeResult(
    ok: json?['ok'] as bool? ?? false,
    latencyMs: _int(json?['latency_ms']),
    error: json?['error'] as String? ?? '',
  );
}

class EgressTestResult {
  const EgressTestResult({required this.http, required this.socks5});

  final ProbeResult http;
  final ProbeResult socks5;

  bool get ok => http.ok && socks5.ok;

  factory EgressTestResult.fromJson(Map<String, dynamic> json) =>
      EgressTestResult(
        http: ProbeResult.fromJson(json['http'] as Map<String, dynamic>?),
        socks5: ProbeResult.fromJson(json['socks5'] as Map<String, dynamic>?),
      );
}

class Egress {
  const Egress({
    required this.id,
    required this.name,
    required this.subscriptionId,
    this.subscriptionName = '',
    required this.nodeName,
    this.nodeType = '',
    this.listenPort = 0,
    this.username = '',
    this.hasPassword = false,
    this.enabled = true,
    this.status = 'untested',
    this.lastTest,
    this.createdAt,
    this.updatedAt,
  });

  final String id;
  final String name;
  final String subscriptionId;
  final String subscriptionName;
  final String nodeName;
  final String nodeType;
  final int listenPort;
  final String username;
  final bool hasPassword;
  final bool enabled;
  final String status;
  final EgressTestResult? lastTest;
  final DateTime? createdAt;
  final DateTime? updatedAt;

  factory Egress.fromJson(Map<String, dynamic> json) => Egress(
    id: json['id'] as String? ?? '',
    name: json['name'] as String? ?? '',
    subscriptionId: json['subscription_id'] as String? ?? '',
    subscriptionName: json['subscription_name'] as String? ?? '',
    nodeName: json['node_name'] as String? ?? '',
    nodeType: json['node_type'] as String? ?? '',
    listenPort: _int(json['listen_port']),
    username: json['username'] as String? ?? '',
    hasPassword: json['has_password'] as bool? ?? false,
    enabled: json['enabled'] as bool? ?? true,
    status: json['status'] as String? ?? 'untested',
    lastTest: json['last_test'] is Map<String, dynamic>
        ? EgressTestResult.fromJson(json['last_test'] as Map<String, dynamic>)
        : null,
    createdAt: _date(json['created_at']),
    updatedAt: _date(json['updated_at']),
  );
}

class Endpoint {
  const Endpoint({required this.httpUrl, required this.socks5Url});

  final String httpUrl;
  final String socks5Url;

  factory Endpoint.fromJson(Map<String, dynamic> json) => Endpoint(
    httpUrl: json['http_url'] as String? ?? '',
    socks5Url: json['socks5_url'] as String? ?? '',
  );
}

class RuntimeSettings {
  const RuntimeSettings({
    this.advertiseHost = '',
    this.testUrl = '',
    this.portMin = 0,
    this.portMax = 0,
  });

  final String advertiseHost;
  final String testUrl;
  final int portMin;
  final int portMax;

  factory RuntimeSettings.fromJson(Map<String, dynamic> json) {
    final settings = json['settings'];
    final source = settings is Map<String, dynamic> ? settings : json;
    return RuntimeSettings(
      advertiseHost: source['advertise_host'] as String? ?? '',
      testUrl: source['test_url'] as String? ?? '',
      portMin: _int(source['egress_port_min']),
      portMax: _int(source['egress_port_max']),
    );
  }
}

class UsageSummary {
  const UsageSummary({
    this.uploadBytes = 0,
    this.downloadBytes = 0,
    this.totalBytes = 0,
    this.connections = 0,
    this.activeEgresses = 0,
  });

  final int uploadBytes;
  final int downloadBytes;
  final int totalBytes;
  final int connections;
  final int activeEgresses;

  factory UsageSummary.fromJson(Map<String, dynamic> json) => UsageSummary(
    uploadBytes: _int(json['upload_bytes']),
    downloadBytes: _int(json['download_bytes']),
    totalBytes: _int(json['total_bytes']),
    connections: _int(json['connections']),
    activeEgresses: _int(json['active_egresses']),
  );
}

class UsageBucket {
  const UsageBucket({
    required this.bucket,
    this.uploadBytes = 0,
    this.downloadBytes = 0,
    this.connections = 0,
  });

  final DateTime bucket;
  final int uploadBytes;
  final int downloadBytes;
  final int connections;

  factory UsageBucket.fromJson(Map<String, dynamic> json) => UsageBucket(
    bucket: _date(json['bucket']) ?? DateTime.fromMillisecondsSinceEpoch(0),
    uploadBytes: _int(json['upload_bytes']),
    downloadBytes: _int(json['download_bytes']),
    connections: _int(json['connections']),
  );
}

class UsageEgressGroup {
  const UsageEgressGroup({
    required this.key,
    this.name = '',
    this.uploadBytes = 0,
    this.downloadBytes = 0,
    this.totalBytes = 0,
    this.connections = 0,
  });

  final String key;
  final String name;
  final int uploadBytes;
  final int downloadBytes;
  final int totalBytes;
  final int connections;

  String get label => name.isEmpty ? key : name;

  factory UsageEgressGroup.fromJson(Map<String, dynamic> json) =>
      UsageEgressGroup(
        key: json['key'] as String? ?? '',
        name: json['name'] as String? ?? '',
        uploadBytes: _int(json['upload_bytes']),
        downloadBytes: _int(json['download_bytes']),
        totalBytes: _int(json['total_bytes']),
        connections: _int(json['connections']),
      );
}

class SiteCheckResult {
  const SiteCheckResult({
    this.ok = false,
    this.statusCode = 0,
    this.latencyMs = 0,
    this.bytes = 0,
    this.durationMs = 0,
    this.speedBps = 0,
    this.error = '',
  });

  final bool ok;
  final int statusCode;
  final int latencyMs;
  final int bytes;
  final int durationMs;
  final int speedBps;
  final String error;

  factory SiteCheckResult.fromJson(Map<String, dynamic> json) =>
      SiteCheckResult(
        ok: json['ok'] as bool? ?? false,
        statusCode: _int(json['status_code']),
        latencyMs: _int(json['latency_ms']),
        bytes: _int(json['bytes']),
        durationMs: _int(json['duration_ms']),
        speedBps: _int(json['speed_bps']),
        error: json['error'] as String? ?? '',
      );
}

class GeoInfo {
  const GeoInfo({
    this.ok = false,
    this.ip = '',
    this.country = '',
    this.countryCode = '',
    this.isp = '',
    this.org = '',
    this.as = '',
    this.location = '',
    this.timezone = '',
    this.lat = 0,
    this.lon = 0,
    this.error = '',
  });

  final bool ok;
  final String ip;
  final String country;
  final String countryCode;
  final String isp;
  final String org;
  final String as;
  final String location;
  final String timezone;
  final double lat;
  final double lon;
  final String error;

  factory GeoInfo.fromJson(Map<String, dynamic> json) => GeoInfo(
    ok: json['ok'] as bool? ?? false,
    ip: json['ip'] as String? ?? '',
    country: json['country'] as String? ?? '',
    countryCode: json['country_code'] as String? ?? '',
    isp: json['isp'] as String? ?? '',
    org: json['org'] as String? ?? '',
    as: json['as'] as String? ?? '',
    location: json['location'] as String? ?? '',
    timezone: json['timezone'] as String? ?? '',
    lat: (json['lat'] as num?)?.toDouble() ?? 0,
    lon: (json['lon'] as num?)?.toDouble() ?? 0,
    error: json['error'] as String? ?? '',
  );
}

class LogEntry {
  const LogEntry({
    required this.seq,
    required this.at,
    required this.level,
    required this.source,
    required this.msg,
  });

  final int seq;
  final DateTime at;
  final String level;
  final String source;
  final String msg;

  factory LogEntry.fromJson(Map<String, dynamic> json) => LogEntry(
    seq: _int(json['seq']),
    at: _date(json['at']) ?? DateTime.fromMillisecondsSinceEpoch(0),
    level: json['level'] as String? ?? 'info',
    source: json['source'] as String? ?? 'server',
    msg: json['msg'] as String? ?? '',
  );
}
