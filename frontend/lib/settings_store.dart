/// 服务地址与管理密钥的本机持久化。
library;

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

class Settings {
  const Settings({
    required this.baseUrl,
    required this.adminKey,
    this.rememberMe = true,
  });

  final String baseUrl;
  final String adminKey;

  /// Web 登录页「记住我」选择:仅内存持有还是写 localStorage。
  /// 桌面端不涉及,恒为 true(始终持久化)。该字段本身不入库。
  final bool rememberMe;

  /// Web 允许 baseUrl 留空表示同源部署;桌面端仍要求完整地址。
  bool get complete =>
      adminKey.isNotEmpty && (kIsWeb || baseUrl.isNotEmpty);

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

  /// Web 未勾选「记住我」时调用,清除已持久化的连接配置。
  Future<void> clear() async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.remove(_baseUrlKey);
    await prefs.remove(_adminKeyKey);
  }
}

/// mask 用于界面显示密钥：管理密钥与密码一律只显示固定长度星号，
/// 不泄露原文长度或前后字符；完整值只在用户显式揭示时进入输入框。
String mask(String value) => value.isEmpty ? '' : '************';
