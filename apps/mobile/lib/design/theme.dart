import 'package:material_ui/material_ui.dart';

import 'tokens.g.dart';

export 'tokens.g.dart';

/// The two font families of the design.
abstract final class NeoFonts {
  /// The typed number, names on call screens and page titles.
  static const display = 'Funnel Display';

  /// Everything else, with tabular figures.
  static const text = 'IBM Plex Sans';

  /// Numbers line up in columns and timers do not jump.
  static const figures = [FontFeature.tabularFigures(), FontFeature.liningFigures()];
}

/// The text styles of the design. Sizes come from [NeoType] and nothing else.
abstract final class NeoText {
  static TextStyle _text(double size, double line, FontWeight weight) => TextStyle(
    fontFamily: NeoFonts.text,
    fontSize: size,
    height: line / size,
    fontWeight: weight,
    fontFeatures: NeoFonts.figures,
    letterSpacing: 0,
  );

  static TextStyle _display(double size, double line, FontWeight weight, double tracking) => TextStyle(
    fontFamily: NeoFonts.display,
    fontFamilyFallback: const [NeoFonts.text],
    fontSize: size,
    height: line / size,
    fontWeight: weight,
    fontVariations: [FontVariation.weight(weight.value.toDouble())],
    fontFeatures: NeoFonts.figures,
    letterSpacing: size * tracking,
  );

  /// Labels under controls, captions, tab labels.
  static final caption = _text(NeoType.size1, NeoType.line1, FontWeight.w400);

  /// Body and secondary row text.
  static final body = _text(NeoType.size2, NeoType.line2, FontWeight.w400);

  /// Buttons in sheets and other medium-weight body text.
  static final bodyStrong = _text(NeoType.size2, NeoType.line2, FontWeight.w500);

  /// Row titles.
  static final rowTitle = _text(NeoType.size3, NeoType.line3, FontWeight.w500);

  /// Primary buttons such as Call and Hang up.
  static final primaryButton = _text(NeoType.size3, NeoType.line3, FontWeight.w600);

  /// The call timer.
  static final timer = _text(NeoType.size4, NeoType.line4, FontWeight.w400);

  /// Page titles.
  static final pageTitle = _display(NeoType.size4, NeoType.line4, FontWeight.w500, -0.015);

  /// Names on call screens.
  static final callName = _display(NeoType.size5, NeoType.line5, FontWeight.w500, -0.02);

  /// The digits on the dial pad keys.
  static final keyDigit = _display(NeoType.size5, NeoType.size5, FontWeight.w400, 0);

  /// The typed number at one of its three sizes.
  static TextStyle typedNumber(double size) => _display(
    size,
    switch (size) {
      NeoType.size6 => NeoType.line6,
      NeoType.size5 => NeoType.line5,
      _ => NeoType.line4,
    },
    FontWeight.w500,
    -0.02,
  );
}

/// The colours of the current theme.
extension NeoThemeContext on BuildContext {
  NeoColors get neo => Theme.of(this).extension<NeoColors>()!;

  /// Whether motion should be left out (the system's reduced motion setting).
  bool get reduceMotion => MediaQuery.maybeDisableAnimationsOf(this) ?? false;
}

/// The app's theme for [colors] (light or dark).
ThemeData neoTheme(NeoColors colors) {
  final scheme = ColorScheme(
    brightness: colors.brightness,
    primary: colors.ink,
    onPrimary: colors.inverse,
    secondary: colors.ink2,
    onSecondary: colors.inverse,
    error: colors.red,
    onError: colors.onRed,
    surface: colors.bg,
    onSurface: colors.ink,
    surfaceContainerHighest: colors.fill,
    outline: colors.lineStrong,
    outlineVariant: colors.line,
    scrim: colors.scrim,
  );
  final base = NeoText.body.copyWith(color: colors.ink);
  return ThemeData(
    useMaterial3: true,
    brightness: colors.brightness,
    colorScheme: scheme,
    scaffoldBackgroundColor: colors.bg,
    canvasColor: colors.bg,
    dividerColor: colors.line,
    fontFamily: NeoFonts.text,
    splashFactory: NoSplash.splashFactory,
    // Android's page change draws the pages into pictures by default. Without a visible screen, such as a
    // page opened while the phone sleeps, that can end the app where Flutter draws with OpenGL (#3282).
    pageTransitionsTheme: PageTransitionsTheme(
      builders: {
        ...const PageTransitionsTheme().builders,
        TargetPlatform.android: const PredictiveBackPageTransitionsBuilder(allowSnapshotting: false),
      },
    ),
    highlightColor: Colors.transparent,
    hoverColor: colors.hover,
    focusColor: colors.focus.withValues(alpha: 0.2),
    textTheme: TextTheme(
      bodyLarge: NeoText.rowTitle.copyWith(color: colors.ink),
      bodyMedium: base,
      bodySmall: NeoText.caption.copyWith(color: colors.ink2),
      labelLarge: NeoText.bodyStrong.copyWith(color: colors.ink),
      titleMedium: NeoText.rowTitle.copyWith(color: colors.ink),
      titleLarge: NeoText.pageTitle.copyWith(color: colors.ink),
    ),
    textSelectionTheme: TextSelectionThemeData(
      cursorColor: colors.ink,
      selectionColor: colors.focus.withValues(alpha: 0.3),
      selectionHandleColor: colors.ink,
    ),
    iconTheme: IconThemeData(color: colors.ink, size: 24),
    extensions: [colors],
  );
}
