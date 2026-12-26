import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx_car/neopbx_car.dart';

void main() {
  test('texts become one line with commas and end with an ellipsis', () {
    expect(sanitizeCarText('Jonas\nWeber · Support'), 'Jonas Weber, Support');
    final long = sanitizeCarText('x' * 200);
    expect(long.length, CarLimits.maxTextLength);
    expect(long.endsWith('…'), isTrue);
    expect(sanitizeCarText('${'x' * 78}😀 Support'), '${'x' * 78}…');
  });

  test('list limits are clamped to one to twelve', () {
    expect(CarLimits.clampListItems(0), 1);
    expect(CarLimits.clampListItems(6), 6);
    expect(CarLimits.clampListItems(100), 12);
  });

  test('rows over the limit, lines over two and buttons over two are cut', () {
    final model = CarModel(
      tabs: [for (var i = 0; i < 6; i++) CarTab(title: 'T$i', icon: CarIcon.more, screenId: 'a')],
      rootScreenId: 'a',
      screens: [
        CarScreen(
          id: 'a',
          title: 'A',
          sections: [
            CarSection(
              title: 'one',
              items: [
                for (var i = 0; i < 5; i++) CarItem(id: 'a$i', title: 'Row $i', texts: const ['1', '2', '3', '']),
              ],
            ),
            CarSection(
              title: 'two',
              items: [for (var i = 0; i < 5; i++) CarItem(id: 'b$i', title: 'Row $i')],
            ),
            const CarSection(
              title: 'three',
              items: [CarItem(id: 'c', title: 'cut')],
            ),
          ],
        ),
        const CarScreen(
          id: 'p',
          kind: CarScreenKind.pane,
          title: 'P',
          message: 'M',
          buttons: [
            CarButton(actionId: 'call.answer', title: 'A'),
            CarButton(actionId: 'call.decline', title: 'B'),
            CarButton(actionId: 'call.hangup', title: 'C'),
          ],
        ),
      ],
    );
    final out = sanitizeCarModel(model, maxListItems: 7);
    final a = out.screen('a')!;
    expect(a.items, hasLength(7));
    expect(a.sections.map((s) => s.title), ['one', 'two']);
    expect(a.items.first.texts, ['1', '2']);
    expect(out.screen('p')!.buttons, hasLength(2));
    expect(out.tabs, hasLength(4));
  });

  test('a blocked model keeps only its message', () {
    const model = CarModel(
      rootScreenId: 'notice',
      blocked: true,
      screens: [
        CarScreen(id: 'notice', kind: CarScreenKind.message, title: 'Locked', message: 'Later.'),
        CarScreen(
          id: 'favourites',
          title: 'F',
          sections: [
            CarSection(
              items: [CarItem(id: 'x', title: 'Jonas')],
            ),
          ],
        ),
      ],
    );
    final out = sanitizeCarModel(model);
    expect(out.screens.map((s) => s.id), ['notice']);
    expect(out.tabs, isEmpty);
  });
}
