import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../theme.dart';

/// 页头过滤器下拉：描边小按钮触发器，菜单用 Overlay 落在触发器正下方、
/// 左右缘与触发器对齐，选中项带 primarySoft 圆角色块 + 主色 check，
/// 点外部或选中后收起。触发器宽按最长选项文案自适应，选中切换不跳宽。
/// 移植自 upstream 用量页 _FilterSelect。
class FilterSelect extends StatefulWidget {
  const FilterSelect({
    super.key,
    required this.label,
    required this.items,
    required this.value,
    required this.onSelected,
    this.icon,
  });

  final String label;
  final List<(String, String)> items;
  final String value;
  final ValueChanged<String> onSelected;
  final IconData? icon;

  @override
  State<FilterSelect> createState() => _FilterSelectState();
}

class _FilterSelectState extends State<FilterSelect> {
  final LayerLink _link = LayerLink();
  final GlobalKey _triggerKey = GlobalKey();
  OverlayEntry? _entry;

  bool get _open => _entry != null;

  double get _triggerWidth {
    var maxText = 0.0;
    for (final (_, text) in widget.items) {
      final tp = TextPainter(
        text: TextSpan(
          text: text,
          style: const TextStyle(
            fontSize: 12.5,
            fontWeight: FontWeight.w600,
            fontFamily: AppConst.fontFamily,
            fontFamilyFallback: AppConst.fontFallback,
          ),
        ),
        maxLines: 1,
        textDirection: TextDirection.ltr,
        textScaler: MediaQuery.textScalerOf(context),
      )..layout();
      maxText = math.max(maxText, tp.width);
      tp.dispose();
    }
    final iconW = widget.icon != null ? 20.0 : 0.0;
    return maxText + iconW + 42;
  }

  void _toggle() => _open ? _close() : _show();

  void _show() {
    final box = _triggerKey.currentContext!.findRenderObject() as RenderBox;
    final t = context.tokens;
    final dark = Theme.of(context).brightness == Brightness.dark;
    _entry = OverlayEntry(
      builder: (_) => Stack(
        children: [
          Positioned.fill(
            child: GestureDetector(
              onTap: _close,
              behavior: HitTestBehavior.translucent,
              child: const SizedBox.expand(),
            ),
          ),
          CompositedTransformFollower(
            link: _link,
            showWhenUnlinked: false,
            offset: Offset(0, box.size.height + 4),
            child: Align(
              alignment: Alignment.topLeft,
              child: Container(
                width: box.size.width,
                constraints: const BoxConstraints(maxHeight: 320),
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(10),
                  border: Border.all(
                    color: dark ? t.border : const Color(0xFFE3E7EE),
                  ),
                  boxShadow: [
                    BoxShadow(
                      color: dark
                          ? Colors.black54
                          : const Color.fromRGBO(20, 30, 60, .16),
                      blurRadius: 24,
                      offset: const Offset(0, 6),
                    ),
                  ],
                ),
                child: Material(
                  color: t.surface,
                  borderRadius: BorderRadius.circular(10),
                  clipBehavior: Clip.antiAlias,
                  child: Padding(
                    padding: const EdgeInsets.all(4),
                    child: SingleChildScrollView(
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          for (final (v, text) in widget.items) _item(t, v, text),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            ),
          ),
        ],
      ),
    );
    Overlay.of(context).insert(_entry!);
    setState(() {});
  }

  Widget _item(AppTokens t, String v, String text) {
    final sel = v == widget.value;
    return SizedBox(
      height: 34,
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 2),
        child: InkResponse(
          borderRadius: BorderRadius.circular(6),
          highlightShape: BoxShape.rectangle,
          hoverColor: t.primarySoft,
          splashColor: Colors.transparent,
          highlightColor: Colors.transparent,
          onTap: () {
            _close();
            widget.onSelected(v);
          },
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: 8),
            decoration: sel
                ? BoxDecoration(
                    color: t.primarySoft,
                    borderRadius: BorderRadius.circular(6),
                  )
                : null,
            child: Row(
              children: [
                Expanded(
                  child: Text(
                    text,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      fontSize: 12.5,
                      fontWeight: sel ? FontWeight.w600 : FontWeight.w400,
                      color: sel ? t.primaryInk : t.ink,
                    ),
                  ),
                ),
                if (sel) Icon(Icons.check, size: 14, color: t.primary),
              ],
            ),
          ),
        ),
      ),
    );
  }

  void _close() {
    if (_entry == null) return;
    _entry!.remove();
    _entry = null;
    setState(() {});
  }

  @override
  void dispose() {
    _entry?.remove();
    _entry = null;
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final t = context.tokens;
    return CompositedTransformTarget(
      link: _link,
      child: MouseRegion(
        cursor: SystemMouseCursors.click,
        child: GestureDetector(
          key: _triggerKey,
          behavior: HitTestBehavior.opaque,
          onTap: _toggle,
          child: Container(
            width: _triggerWidth,
            height: 34,
            padding: const EdgeInsets.symmetric(horizontal: 10),
            decoration: BoxDecoration(
              color: t.surface,
              border: Border.all(color: _open ? t.primary : t.border),
              borderRadius: BorderRadius.circular(8),
            ),
            child: Row(
              children: [
                if (widget.icon != null) ...[
                  Icon(widget.icon, size: 14, color: t.dim),
                  const SizedBox(width: 6),
                ],
                Expanded(
                  child: Text(
                    widget.label,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 12.5, color: t.ink),
                  ),
                ),
                Icon(Icons.expand_more, size: 16, color: t.faint),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
