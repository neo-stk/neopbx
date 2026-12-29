import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/platform/app_permissions.dart';
import 'package:neopbx/core/platform/device_contacts.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/contacts/contacts_models.dart';
import 'package:neopbx/features/contacts/contacts_providers.dart';
import 'package:neopbx/features/contacts/contacts_repository.dart';

import '../../support/harness.dart';

class _Calls implements CallStarter {
  final placed = <String>[];

  @override
  Future<void> call(String target) async => placed.add(target);
}

class _LostRepository implements ContactsRepository {
  final _inner = FakeContactsRepository.sample();
  bool lost = false;

  @override
  Future<PhonebookSnapshot> loadPhonebook({String? search}) =>
      lost ? Future.error(const ApiException(ApiFailure.network)) : _inner.loadPhonebook(search: search);

  @override
  Future<ContactRecord?> getPhonebookEntry(String id) => _inner.getPhonebookEntry(id);
}

void main() {
  testWidgets('Contacts tab shows company and personal phonebooks, searches and opens detail with call and chat', (
    tester,
  ) async {
    final calls = _Calls();
    final deviceContacts = FakeDeviceContacts(
      permission: ContactsPermission.unknown,
      contacts: const [
        DeviceContact(
          id: 'd1',
          name: 'Lotta Berg',
          numbers: [DeviceContactNumber(number: '+493023125777', label: 'mobile')],
        ),
      ],
    );
    await pumpApp(
      tester,
      overrides: [
        contactsRepositoryProvider.overrideWithValue(FakeContactsRepository.sample()),
        deviceContactsProvider.overrideWithValue(deviceContacts),
        callStarterProvider.overrideWithValue(calls),
      ],
    );

    await tester.tap(find.text('Contacts'));
    await tester.pumpAndSettle();

    // Opening Contacts must NOT check or ask for device contacts permission.
    expect(deviceContacts.requestPermissionCalls, 0);
    expect(deviceContacts.readCalls, 0);

    // Company and personal sections are both visible.
    expect(find.text('Company'), findsOneWidget);
    expect(find.text('Personal'), findsOneWidget);
    expect(find.text('Nordlicht Bäckerei'), findsOneWidget);
    expect(find.text('Greta Hansen'), findsOneWidget);

    // Search filters contacts.
    await tester.enterText(find.byType(TextField), 'Greta');
    await tester.pump(const Duration(milliseconds: 300));
    await tester.pumpAndSettle();
    expect(find.text('Greta Hansen'), findsOneWidget);
    expect(find.text('Kanzlei Voss & Partner'), findsNothing);

    // Open contact detail page: call button calls primary number, chat button goes to Chat.
    await tester.tap(find.text('Greta Hansen'));
    await tester.pumpAndSettle();
    expect(find.text('+49 30 23125 420'), findsOneWidget);
    expect(find.text('+49 30 23125 421'), findsOneWidget);
    expect(find.text('greta@nordlicht.example'), findsOneWidget);

    await tester.tap(find.widgetWithText(NeoButton, 'Call'));
    await tester.pumpAndSettle();
    expect(calls.placed, ['+493023125420']);

    await tester.tap(find.widgetWithText(NeoButton, 'Chat'));
    await tester.pumpAndSettle();
    expect(find.text('No conversations yet'), findsOneWidget);
  });

  testWidgets('On this phone section asks contacts permission only when opened and loads local contacts after grant', (
    tester,
  ) async {
    final calls = _Calls();
    final deviceContacts = FakeDeviceContacts(
      permission: ContactsPermission.unknown,
      grantOnRequest: true,
      contacts: const [
        DeviceContact(
          id: 'd1',
          name: 'Lotta Berg',
          numbers: [DeviceContactNumber(number: '+493023125777', label: 'mobile')],
        ),
      ],
    );
    await pumpApp(
      tester,
      overrides: [
        contactsRepositoryProvider.overrideWithValue(FakeContactsRepository.sample()),
        deviceContactsProvider.overrideWithValue(deviceContacts),
        callStarterProvider.overrideWithValue(calls),
      ],
    );

    await tester.tap(find.text('Contacts'));
    await tester.pumpAndSettle();
    expect(deviceContacts.requestPermissionCalls, 0);
    expect(deviceContacts.readCalls, 0);

    // Opening the second section shows the privacy prompt before requesting OS permission.
    await tester.tap(find.text('On this phone'));
    await tester.pumpAndSettle();
    expect(find.text('Contacts on this phone'), findsOneWidget);
    expect(find.text('Allow contacts'), findsOneWidget);
    expect(deviceContacts.requestPermissionCalls, 0);

    // Tapping Allow contacts requests permission and renders the phone's contacts.
    await tester.tap(find.text('Allow contacts'));
    await tester.pumpAndSettle();
    expect(deviceContacts.requestPermissionCalls, 1);
    expect(deviceContacts.readCalls, 1);
    expect(find.text('Lotta Berg'), findsOneWidget);

    await tester.tap(find.text('Lotta Berg'));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(NeoButton, 'Call'));
    await tester.pumpAndSettle();
    expect(calls.placed, ['+493023125777']);
  });

  testWidgets('On this phone offers Open phone settings when permanently denied', (tester) async {
    final perms = FakeAppPermissions();
    final deviceContacts = FakeDeviceContacts(permission: ContactsPermission.permanentlyDenied);
    await pumpApp(
      tester,
      appPermissions: perms,
      overrides: [
        contactsRepositoryProvider.overrideWithValue(FakeContactsRepository.empty()),
        deviceContactsProvider.overrideWithValue(deviceContacts),
      ],
    );

    await tester.tap(find.text('Contacts'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('On this phone'));
    await tester.pumpAndSettle();

    expect(find.text('Open phone settings'), findsOneWidget);
    await tester.tap(find.text('Open phone settings'));
    await tester.pumpAndSettle();
    expect(perms.openedSettingsCount, 1);
  });

  testWidgets('a pull to refresh without the server says that the phonebook was not loaded', (tester) async {
    final repo = _LostRepository();
    await pumpApp(tester, overrides: [contactsRepositoryProvider.overrideWithValue(repo)]);
    await tester.tap(find.text('Contacts'));
    await tester.pumpAndSettle();
    repo.lost = true;
    await tester.drag(find.text('Nordlicht Bäckerei'), const Offset(0, 400));
    await tester.pumpAndSettle();
    expect(find.text('The phonebook could not be loaded.'), findsOneWidget);
    expect(find.text('Nordlicht Bäckerei'), findsOneWidget);
  });

  testWidgets('Contacts shows split list and detail on a tablet', (tester) async {
    await pumpApp(
      tester,
      size: const Size(1180, 820),
      pixelRatio: 1,
      overrides: [contactsRepositoryProvider.overrideWithValue(FakeContactsRepository.sample())],
    );
    await tester.tap(find.text('Contacts'));
    await tester.pumpAndSettle();
    expect(find.text('Kanzlei Voss & Partner'), findsWidgets);
    expect(find.text('post@voss-partner.example'), findsOneWidget);
    // On tablet, Call button in detail pane must be outline (the dial pad holds the one lime fill).
    final callBtn = tester.widget<NeoButton>(find.widgetWithText(NeoButton, 'Call'));
    expect(callBtn.kind, NeoButtonKind.text);
  });

  testWidgets('changing search while viewing On this phone never queries server until returning to Phonebook', (
    tester,
  ) async {
    final repo = FakeContactsRepository.sample();
    final deviceContacts = FakeDeviceContacts(
      permission: ContactsPermission.granted,
      contacts: const [
        DeviceContact(
          id: 'd1',
          name: 'Lotta Berg',
          numbers: [DeviceContactNumber(number: '+493023125777', label: 'mobile')],
        ),
      ],
    );
    await pumpApp(
      tester,
      overrides: [
        contactsRepositoryProvider.overrideWithValue(repo),
        deviceContactsProvider.overrideWithValue(deviceContacts),
      ],
    );

    await tester.tap(find.text('Contacts'));
    await tester.pumpAndSettle();
    expect(repo.searchQueries, [null]);

    // Filter phonebook to Greta.
    await tester.enterText(find.byType(TextField), 'Greta');
    await tester.pump(const Duration(milliseconds: 300));
    await tester.pumpAndSettle();
    expect(repo.searchQueries, [null, 'Greta']);
    expect(find.text('Greta Hansen'), findsOneWidget);
    expect(find.text('Kanzlei Voss & Partner'), findsNothing);

    // Switch to On this phone and clear the search field: no server request while viewing phone contacts.
    await tester.tap(find.text('On this phone'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), '');
    await tester.pump(const Duration(milliseconds: 300));
    await tester.pumpAndSettle();
    expect(find.text('Lotta Berg'), findsOneWidget);
    expect(repo.searchQueries, [null, 'Greta']);

    // Returning to Phonebook reloads the full list instead of staying stuck on Greta.
    await tester.tap(find.text('Phonebook'));
    await tester.pumpAndSettle();
    expect(repo.searchQueries, [null, 'Greta', null]);
    expect(find.text('Kanzlei Voss & Partner'), findsOneWidget);
    expect(find.text('Greta Hansen'), findsOneWidget);
  });
}
