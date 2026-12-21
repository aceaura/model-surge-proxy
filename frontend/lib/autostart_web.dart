/// Web 无开机自启动能力;界面在 kIsWeb 下隐藏该分栏,此处仅为编译占位。
class Autostart {
  static Future<bool> isEnabled() async => false;

  static Future<void> setEnabled(bool enabled) async {}
}
