import 'package:material_ui/material_ui.dart';

import '../../design/design.dart';

class SettingTarget {
  SettingTarget(this.label);

  final String? label;
  final _key = GlobalKey();
  bool _shown = false;

  void _reveal(BuildContext? Function() find) {
    if (_shown) return;
    _shown = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      final context = find();
      if (context != null && context.mounted) Scrollable.ensureVisible(context, alignment: 0.35);
    });
  }

  Key? keyFor(String title) {
    if (title != label) return null;
    _reveal(() => _key.currentContext);
    return _key;
  }

  Widget mark(Widget row) {
    if (label == null) return row;
    final title = switch (row) {
      LineRow() => row.label,
      NeoRow() => row.title,
      OptionRow() => row.title,
      Builder(key: ValueKey<String>(:final value)) => value,
      _ => null,
    };
    if (title != label) return row;
    return Builder(
      builder: (context) {
        _reveal(() => context);
        return row;
      },
    );
  }
}
