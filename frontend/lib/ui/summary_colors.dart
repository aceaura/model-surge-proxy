import 'package:flutter/material.dart';

/// Stable soft colors for summary labels, without tying this shared widget to
/// the upstream provider catalog.
abstract final class SummaryColors {
  static const _light = [
    (Color(0xFFD5F0F6), Color(0xFF0E7490)),
    (Color(0xFFE0ECFD), Color(0xFF2E49D6)),
    (Color(0xFFF0E9FD), Color(0xFF6D4BD8)),
    (Color(0xFFFCF0DC), Color(0xFFB37209)),
    (Color(0xFFFBE7E7), Color(0xFFC03535)),
    (Color(0xFFDFF2F0), Color(0xFF0F766E)),
  ];

  static const _dark = [
    (Color(0xFF123540), Color(0xFF67E8F9)),
    (Color(0xFF1B2A4A), Color(0xFF9DB4F5)),
    (Color(0xFF2A2145), Color(0xFFC4B0F5)),
    (Color(0xFF3A2E17), Color(0xFFE8C078)),
    (Color(0xFF3D2020), Color(0xFFE8A0A0)),
    (Color(0xFF14322F), Color(0xFF7ED6CC)),
  ];

  static (Color, Color) forKey(String key, {required bool dark}) {
    final palette = dark ? _dark : _light;
    var hash = 0;
    for (final unit in key.codeUnits) {
      hash = (hash * 33 + unit) & 0x7fffffff;
    }
    hash = (hash * 2654435761) & 0x7fffffff;
    return palette[hash % palette.length];
  }
}
