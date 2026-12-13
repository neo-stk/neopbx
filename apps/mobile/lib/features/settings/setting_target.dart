import 'package:material_ui/material_ui.dart';

import '../../design/design.dart';

class SettingTarget {
  SettingTarget(this.label);

  final String? label;
  final _key = GlobalKey();
  bool _shown = false;

  Key? keyFor(String title) {
    if (title != label) return null;
    if (!_shown) {
      _shown = true;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        final context = _key.currentContext;
        if (context != null) Scrollable.ensureVisible(context, alignment: 0.35);
      });
    }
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
        if (!_shown) {
          _shown = true;
          WidgetsBinding.instance.addPostFrameCallback((_) {
            if (context.mounted) Scrollable.ensureVisible(context, alignment: 0.35);
          });
        }
        return row;
      },
    );
  }
}
