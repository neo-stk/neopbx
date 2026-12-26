import 'models.dart';

/// The driver distraction bounds the car screens keep on both platforms.
///
/// The car itself reports its list limit (CarPlay's
/// `CPListTemplate.maximumItemCount`, Android Auto's `ConstraintManager`
/// `CONTENT_LIMIT_TYPE_LIST`); the screens never show more than 12 rows, the
/// number some cars cut every list to.
abstract final class CarLimits {
  static const int defaultListItems = 12;
  static const int maxListItems = 12;
  static const int minListItems = 1;

  /// A person's numbers besides the first one.
  static const int maxOtherNumbers = 3;

  /// Android Auto's TabTemplate takes two to four tabs; CarPlay five.
  static const int maxTabs = 4;

  /// Lines under a row's title.
  static const int maxTexts = 2;

  /// Buttons of a pane (PaneTemplate takes two).
  static const int maxButtons = 2;

  /// One line of text; longer ones end with an ellipsis.
  static const int maxTextLength = 80;

  /// People donated to the voice assistant.
  static const int maxVoiceContacts = 50;

  static int clampListItems(int requested) => requested < minListItems
      ? minListItems
      : requested > maxListItems
      ? maxListItems
      : requested;
}

final RegExp _controlChars = RegExp(r'[\r\n\t\x00-\x1F\x7F]+');
final RegExp _dotSeparators = RegExp(r'\s*[·•]\s*');
final RegExp _multiSpace = RegExp(r' {2,}');

/// One line for the car: no control characters, commas instead of dot
/// separators, at most [maxLength] characters.
String sanitizeCarText(String input, {int maxLength = CarLimits.maxTextLength}) {
  var value = input.replaceAll(_controlChars, ' ').replaceAll(_dotSeparators, ', ');
  value = value.replaceAll(_multiSpace, ' ').trim();
  if (value.length <= maxLength) return value;
  var end = maxLength - 1;
  // Never between the two halves of an emoji.
  if (value.codeUnitAt(end - 1) & 0xFC00 == 0xD800) end--;
  return '${value.substring(0, end).trimRight()}…';
}

/// Joins attributes with commas, leaving out empty ones.
String formatAttributeLine(Iterable<String?> parts) =>
    parts.whereType<String>().map((p) => p.trim()).where((p) => p.isNotEmpty).join(', ');

/// Keeps [model] inside the limits whatever built it: rows per screen, lines
/// per row, buttons, tabs, one-line texts. A locked or signed-out model
/// keeps only its message.
CarModel sanitizeCarModel(CarModel model, {int maxListItems = CarLimits.defaultListItems}) {
  final limit = CarLimits.clampListItems(maxListItems);
  CarItem item(CarItem i) => CarItem(
    id: i.id,
    title: sanitizeCarText(i.title),
    texts: i.texts.map(sanitizeCarText).where((t) => t.isNotEmpty).take(CarLimits.maxTexts).toList(),
    icon: i.icon,
    actionId: i.actionId,
    screenId: i.screenId,
    selected: i.selected,
    picture: i.picture,
  );
  CarScreen screen(CarScreen s) {
    var left = limit;
    final sections = <CarSection>[];
    for (final section in s.sections) {
      if (left <= 0) break;
      final items = section.items.take(left).map(item).toList();
      left -= items.length;
      if (items.isNotEmpty) {
        final title = section.title == null ? null : sanitizeCarText(section.title!);
        sections.add(CarSection(title: title, items: items));
      }
    }
    return CarScreen(
      id: s.id,
      kind: s.kind,
      title: sanitizeCarText(s.title),
      sections: s.kind == CarScreenKind.list ? sections : const <CarSection>[],
      buttons: s.kind == CarScreenKind.pane
          ? s.buttons
                .take(CarLimits.maxButtons)
                .map(
                  (b) => CarButton(
                    actionId: b.actionId,
                    title: sanitizeCarText(b.title),
                    icon: b.icon,
                    primary: b.primary,
                  ),
                )
                .toList()
          : const <CarButton>[],
      message: s.message == null ? null : sanitizeCarText(s.message!, maxLength: 160),
      emptyText: sanitizeCarText(s.emptyText),
    );
  }

  if (model.blocked) {
    final root = model.screen(model.rootScreenId);
    return CarModel(
      rootScreenId: model.rootScreenId,
      screens: [if (root != null && root.kind == CarScreenKind.message) screen(root)],
      blocked: true,
      languageCode: model.languageCode,
    );
  }
  return CarModel(
    tabs: model.tabs
        .take(CarLimits.maxTabs)
        .map((t) => CarTab(title: sanitizeCarText(t.title), icon: t.icon, screenId: t.screenId, badge: t.badge))
        .toList(),
    rootScreenId: model.rootScreenId,
    screens: model.screens.map(screen).toList(),
    languageCode: model.languageCode,
  );
}
