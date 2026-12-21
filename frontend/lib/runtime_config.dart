import 'runtime_config_stub.dart'
    if (dart.library.js_interop) 'runtime_config_web.dart';

/// 静态服务器启动时注入的应用服务器配置(window.MSP_CONFIG)。
/// 字段非空即视为"启动 env 强制写死":登录页免填该字段;
/// 地址(同源可空)与密钥均已知时跳过登录界面。桌面端恒为空。
class MspRuntimeConfig {
  const MspRuntimeConfig({this.serverUrl = '', this.adminKey = ''});

  final String serverUrl;
  final String adminKey;

  bool get lockedUrl => serverUrl.isNotEmpty;
  bool get lockedKey => adminKey.isNotEmpty;

  static const empty = MspRuntimeConfig();

  static MspRuntimeConfig platform() => readPlatformConfig();
}
