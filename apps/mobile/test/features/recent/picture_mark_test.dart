import 'dart:math' as math;

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/design/design.dart';

double _contrast(Color a, Color b) {
  final x = a.computeLuminance(), y = b.computeLuminance();
  return (math.max(x, y) + 0.05) / (math.min(x, y) + 0.05);
}

void main() {
  // The arrow on a picture's corner (#1102): ink on a disc of the page's
  // colour, readable in both themes whatever the picture under it.
  test('the mark reads in both themes', () {
    for (final colors in [neoLight, neoDark]) {
      expect(_contrast(colors.ink, colors.bg), greaterThanOrEqualTo(4.5));
    }
  });

  test('missed, incoming and outgoing differ by shape, not by colour alone', () {
    expect({NeoIcons.missed, NeoIcons.incoming, NeoIcons.outgoing}, hasLength(3));
  });
}
