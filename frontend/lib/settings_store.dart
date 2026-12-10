/// 服务地址与管理密钥的本机持久化。
library;

import 'package:shared_preferences/shared_preferences.dart';

class Settings {
  const Settings({required this.baseUrl, required this.adminKey});

  final String baseUrl;
  final String adminKey;

  bool get complete => baseUrl.isNotEmpty && adminKey.isNotEmpty;

  static const empty = Settings(baseUrl: '', adminKey: '');
}

class SettingsStore {
  static const _baseUrlKey = 'msp.base_url';
  static const _adminKeyKey = 'msp.admin_key';

  Future<Settings> load() async {
    final prefs = await SharedPreferences.getInstance();
    return Settings(
      baseUrl: prefs.getString(_baseUrlKey) ?? '',
      adminKey: prefs.getString(_adminKeyKey) ?? '',
    );
  }

  Future<void> save(Settings settings) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_baseUrlKey, settings.baseUrl);
    await prefs.setString(_adminKeyKey, settings.adminKey);
  }
}

/// mask 用于界面显示密钥：管理密钥与密码一律只显示固定长度星号，
/// 不泄露原文长度或前后字符；完整值只在用户显式揭示时进入输入框。
String mask(String value) => value.isEmpty ? '' : '************';
