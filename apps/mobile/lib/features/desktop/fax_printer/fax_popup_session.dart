import 'dart:async';
import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../../core/api/api_caller.dart';
import '../../../design/design.dart';
import '../../../l10n/l10n.dart';
import '../../calls/call_providers.dart';
import '../../contacts/contacts_providers.dart';
import '../../dialpad/number_format.dart';
import '../../fax/fax_models.dart';
import '../../fax/fax_providers.dart';
import '../../fax/fax_sender.dart';
import '../../settings/app_lock_guard.dart';
import '../../settings/settings_providers.dart';
import '../strip/strip_state.dart';
import 'fax_popup.dart';
import 'fax_process.dart';
import 'fax_sent_view.dart';
import 'printer_controller.dart';
import 'printer_link.dart';

/// The fax window's process, started with the app and kept hidden.
final faxWindowProcessProvider = Provider<FaxWindowProcess>((ref) => FaxWindowProcess());

final faxPopupFactoryProvider = Provider<FaxPopupWindow Function()>((ref) {
  final window = ref.watch(desktopWindowProvider);
  return () => FaxProcessWindow(window, ref.read(faxWindowProcessProvider));
});

/// The lines each phone system last let this person send faxes from: the fax
/// window shows them in its first frame and fills in the current ones in place.
final lastFaxBoxesProvider = Provider<Map<String, List<FaxBoxInfo>>>((ref) => {});

/// What the fax window shows before its engine has drawn, after a print started the app (#2401): the
/// runner reads it (windows/runner/fax_process.cpp, ReadLook). Lines: "Receiving the printout" in the app's
/// language, the theme mode's index, then background and text colour as AARRGGBB, light, then dark.
final faxWindowLookProvider = Provider<String>((ref) {
  final locale = resolveAppLocale([
    if (ref.watch(localeProvider).value case final locale?)
      locale
    else
      ...WidgetsBinding.instance.platformDispatcher.locales,
  ], appLocales);
  String argb(Color colour) => colour.toARGB32().toRadixString(16).padLeft(8, '0').toUpperCase();
  return [
    lookupAppLocalizations(locale).desktopFaxPopupReceiving.replaceAll(RegExp(r'[\r\n]'), ' '),
    (ref.watch(themeModeProvider).value ?? ThemeMode.system).index,
    argb(neoLight.bg),
    argb(neoLight.ink2),
    argb(neoDark.bg),
    argb(neoDark.ink2),
  ].join('\n');
});

/// Names Windows and print dialogs give a print job when the program gave none.
const _genericJobNames = {
  'local downlevel document',
  'remote downlevel document',
  'print document',
  'document',
  'untitled',
  'no document name',
  'printing',
  'print job',
};

final _fileName = RegExp(r'\.[A-Za-z0-9]{1,5}$');

/// What the fax window calls a printout: the document's name without the
/// program's (`letter.txt - Notepad` is `letter.txt`), and [printout], the app's
/// own word, for a name Windows made up or none. Never the .tif file the fax
/// printer keeps its pages in.
String printoutTitle(String? raw, String printout) {
  var name = (raw ?? '').trim().replaceFirst(RegExp(r'\.tiff?$', caseSensitive: false), '').trim();
  final parts = name.split(' - ');
  if (parts.length > 1) {
    final file = parts.where((part) => _fileName.hasMatch(part.trim())).firstOrNull;
    if (file != null) name = file.trim();
  }
  if (name.isEmpty || _genericJobNames.contains(name.toLowerCase())) return printout;
  return name;
}

/// The fax window before its printout is there, after a print started the
/// app (#2391): "Receiving the printout", with what it waits for in [error]
/// and the lines to send from as last known for [account].
/// What the fax window says while it waits for its printout (#2391).
enum WaitingNote { none, server, signedOut, notAllowed }

PopupMessage waitingPopupState(Ref ref, {String? account, WaitingNote note = WaitingNote.none}) {
  final locale = resolveAppLocale([
    if (ref.read(localeProvider).value case final locale?)
      locale
    else
      ...WidgetsBinding.instance.platformDispatcher.locales,
  ], appLocales);
  final l10n = lookupAppLocalizations(locale);
  final boxes = account == null
      ? const <FaxBoxInfo>[]
      : ref.read(lastFaxBoxesProvider)[account] ?? const <FaxBoxInfo>[];
  return {
    'locale': localeTag(locale),
    'theme': (ref.read(themeModeProvider).value ?? ThemeMode.system).index,
    'image': null,
    'name': l10n.desktopFaxPopupPrintout,
    'page': 1,
    'pages': 0,
    'ready': false,
    'sending': false,
    'busy': false,
    'another': false,
    'error': switch (note) {
      WaitingNote.none => null,
      WaitingNote.server => l10n.desktopFaxPopupWaitingServer,
      WaitingNote.signedOut => l10n.desktopFaxStateSignedOut,
      WaitingNote.notAllowed => l10n.desktopFaxPopupNotAllowed,
    },
    'recipientError': false,
    'retry': false,
    'refused': note == WaitingNote.signedOut || note == WaitingNote.notAllowed,
    'matches': const <List<String>>[],
    'boxes': [
      for (final box in boxes) [box.id, box.name, if (box.faxNumber.isNotEmpty) formatNumber(box.faxNumber) else ''],
    ],
  };
}

class FaxPopupSession {
  FaxPopupSession(this.ref, this.controller, this.link, this.account, this.id, this.onClosed, {this.queued, this.name});

  /// When the print came into the system's queue: the window's show is logged against it
  final DateTime? queued;

  /// The document's name from the print queue, shown while the pages come in
  final String? name;

  final Ref ref;
  final FaxPrinterController controller;
  final PrinterLink link;
  final String account;
  final void Function() onClosed;
  late final _window = ref.read(faxPopupFactoryProvider)();
  late final _lock = ref.read(appLockGuardProvider);
  late final _locale = resolveAppLocale([
    if (ref.read(localeProvider).value case final locale?)
      locale
    else
      ...WidgetsBinding.instance.platformDispatcher.locales,
  ], appLocales);
  late final _l10n = lookupAppLocalizations(_locale);
  late final _mode = ref.read(themeModeProvider).value ?? ThemeMode.system;
  Printout? _item;
  final String id;
  bool get attached => _item != null;
  bool _refused = false;
  bool get refused => _refused;
  void Function(PrintoutAction)? _done;
  FaxDocument? _document;
  late List<FaxBoxInfo> _boxes = ref.read(lastFaxBoxesProvider)[account] ?? const [];
  bool _boxesFresh = false;
  FaxUploadLimits? _limits;
  List<List<String>> _matches = const [];
  Timer? _searchTimer;
  int _search = 0;
  int _page = 1;
  Uint8List? _image;
  bool _sending = false;
  bool _held = false;
  bool _busy = false;
  bool _closed = false;
  bool _another = false;
  bool _retry = false;
  bool _recipientError = false;
  String? _error;

  void open() {
    _lock.addListener(_locked);
    unawaited(
      _window
          .open(_action)
          .then((_) {
            // How long the person waited from Print to the window, as near as the program can say
            final since = queued;
            if (since != null && !_closed) {
              faxPrinterLog('window', kind: 'shown', ms: DateTime.now().difference(since).inMilliseconds);
            }
          })
          .catchError((Object _) => _failed()),
    );
    // Where to send it from shows with the window, not only once the pages are there
    final repository = ref.read(faxRepositoryProvider);
    if (repository != null) {
      unawaited(
        repository
            .sendableBoxes()
            .then((boxes) {
              if (_closed || _boxesFresh) return;
              _remember(boxes);
              _render();
            })
            .catchError((Object _) {}),
      );
    }
    _render();
  }

  void attach(Printout item, void Function(PrintoutAction) done) {
    _since('listed');
    _item = item;
    _done = done;
    unawaited(_load());
  }

  void refuse(String? reason, int? max) {
    _refused = true;
    _error = switch (reason) {
      'too_many_pages' => _l10n.faxRefuseTooManyPages('${max ?? 200}'),
      // The phone system said no after the window came up on the last known yes (#2391)
      'not_allowed' => _l10n.desktopFaxPopupNotAllowed,
      'signed_out' => _l10n.desktopFaxStateSignedOut,
      'full' => _l10n.desktopFaxRefusedFull,
      _ => _l10n.desktopFaxUnreadable,
    };
    _render();
  }

  /// The phone system answered on the fax permission, or did not: Send may come on, or says what it waits for.
  void accessChanged() => _render();

  /// The connection to the phone system stands again: what it did not answer is asked once more.
  void serverBack() {
    if (!_closed && _item != null && _retry && !_sending) unawaited(_load());
  }

  void _locked() {
    if (_lock.isCovered || _lock.isLocked) close();
  }

  void _failed() {
    if (_closed) return;
    close();
    controller.popupFailed();
  }

  /// The fax is on its way: the window shows how far it is from here on.
  FaxSentView? _sent;

  void _showSent(FaxItem fax) {
    if (_closed) return;
    final view = _sent = FaxSentView(ref, _window, _l10n, _state(), fax, controller.sentViewClosed);
    controller.sentViewOpened(view);
    close(action: PrintoutAction.sent);
  }

  void close({PrintoutAction? action = PrintoutAction.detached}) {
    if (_closed) return;
    _closed = true;
    _searchTimer?.cancel();
    _lock.removeListener(_locked);
    if (_sent == null) _window.close();
    onClosed();
    // A send under way decides: the printout stays held until it ends.
    if (action == PrintoutAction.detached && _sending) {
      _held = true;
    } else if (action != null) {
      _done?.call(action);
    }
  }

  bool _firstAsked = false;

  /// The first page of a printout still on its way, shown until all its pages are there (#2157). Send waits for
  /// them.
  void firstPage() {
    if (_firstAsked || _item != null || _image != null || _closed) return;
    _firstAsked = true;
    _since('first_asked');
    unawaited(
      link
          .preview(id, 1)
          .then((image) {
            if (_closed || _item != null || _image != null) return;
            _since('first_fetched');
            _image = image;
            _render();
          })
          .catchError((Object _) {}),
    );
  }

  /// A step between the print and its first page on screen, logged against the time the print came into the queue.
  void _since(String kind) {
    final since = queued;
    faxPrinterLog('window', kind: kind, ms: since == null ? null : DateTime.now().difference(since).inMilliseconds);
  }

  bool _displayed = false;

  void another(bool value) {
    if (_another == value) return;
    _another = value;
    _render();
  }

  void _remember(List<FaxBoxInfo> boxes) {
    _boxes = boxes;
    _boxesFresh = true;
    ref.read(lastFaxBoxesProvider)[account] = boxes;
  }

  void _render() {
    if (!_closed) _window.update(_state());
  }

  PopupMessage _state() => {
    'locale': localeTag(_locale),
    'theme': _mode.index,
    'image': _image,
    'name': printoutTitle((_item?.name.isNotEmpty ?? false) ? _item!.name : name, _l10n.desktopFaxPopupPrintout),
    'page': _page,
    'pages': _item?.pages ?? 0,
    // Send stays off on the last known yes until the phone system confirms it (#2391)
    'ready':
        _document != null &&
        _image != null &&
        !_retry &&
        !_refused &&
        controller.accessConfirmed &&
        _boxesFresh &&
        _boxes.isNotEmpty,
    'sending': _sending,
    'busy': _busy,
    'another': _another,
    'error': _error ?? (!_refused && controller.accessUnanswered ? _l10n.desktopFaxPopupWaitingServer : null),
    'recipientError': _recipientError,
    'retry': _retry,
    'refused': refused,
    'matches': _matches,
    'boxes': [
      for (final box in _boxes) [box.id, box.name, if (box.faxNumber.isNotEmpty) formatNumber(box.faxNumber) else ''],
    ],
  };

  Future<void> _load() async {
    final item = _item!;
    final repository = ref.read(faxRepositoryProvider);
    if (repository == null) return close();
    _retry = false;
    _recipientError = false;
    _error = null;
    _render();
    try {
      await Future.wait([
        link.preview(item.id, _page).then((image) {
          if (_image == null) _since('pages_fetched');
          _image = image;
          _render();
        }),
        link.pages(item.id).then((bytes) {
          _document = FaxDocument(name: item.name, bytes: bytes, mediaType: 'image/tiff');
        }),
        repository.sendableBoxes().then(_remember),
      ]);
      if (_boxes.isEmpty) {
        _error = _l10n.faxApiNoExtension;
        _retry = true;
      }
    } on Object catch (error) {
      if (_closed) return;
      _error = error is ApiException && error.failure == ApiFailure.network
          ? _l10n.desktopFaxPopupWaitingServer
          : _l10n.faxRefuseFailed;
      _retry = true;
    }
    _render();
  }

  Future<void> _showPage(int page) async {
    final item = _item!;
    if (page < 1 || page > item.pages) return;
    _busy = true;
    _render();
    try {
      _image = await link.preview(item.id, page);
      _page = page;
      _error = null;
    } on Object {
      _recipientError = false;
      _error = _l10n.desktopFaxUnreadable;
    } finally {
      _busy = false;
      _render();
    }
  }

  void _action(PopupMessage message) {
    if (_sent case final sent?) return sent.action(message);
    if (_closed) return;
    final action = message['action'];
    if (action == 'displayed') {
      if (!_displayed) _since('first_displayed');
      _displayed = true;
      return;
    }
    if (action == 'close') return close();
    if (action == 'failed') return _failed();
    if (_busy || _sending) return;
    final number = message['number'] as String? ?? '';
    if (action == 'select' || action == 'search') {
      _searchTimer?.cancel();
      _matches = const [];
      final revision = ++_search;
      if (!_retry) {
        _error = null;
        _recipientError = false;
      }
      if (action == 'search' && number.isNotEmpty) {
        _searchTimer = Timer(const Duration(milliseconds: 180), () => unawaited(_suggest(number, revision)));
      }
      _render();
      return;
    }
    if (action == 'send') {
      final dial = number.replaceAll(RegExp(r'[ ()./\-]'), '');
      if (dial.length < 2 || dial.length > 32 || !RegExp(r'^\+?[0-9*#]+$').hasMatch(dial)) {
        _recipientError = true;
        _error = number.isEmpty ? _l10n.faxPreviewTo : _l10n.faxRefuseNumber;
        _render();
        return;
      }
    }
    if (_item == null) return;
    if (action == 'discard') return close(action: PrintoutAction.closed);
    if (action == 'retry' && _retry) return unawaited(_load());
    if (action == 'page') return unawaited(_showPage(message['page']! as int));
    final document = _document;
    if (document == null || _retry || _image == null) return;
    final draft = FaxDraft(
      number: number,
      recipientName: message['name'] as String? ?? '',
      boxId: message['box'] as String? ?? _boxes.firstOrNull?.id,
      documents: [document],
    );
    switch (action) {
      case 'more':
        if (!ref.read(canPresentPrintoutProvider)()) {
          close();
          return;
        }
        close(action: null);
        ref.read(openPrintoutProvider)(account, id, draft, _done!);
      case 'send':
        // A fax never goes out on an old yes (#2391)
        if (number.isNotEmpty && !_refused && controller.accessConfirmed) unawaited(_send(draft));
      case 'join':
        if (_another) unawaited(_join());
    }
  }

  Future<void> _suggest(String query, int revision) async {
    final matches = <String, List<String>>{};
    final digits = faxNumberKey(query);
    final contacts = ref.read(contactsRepositoryProvider);
    final recent = await ref
        .read(faxControllerProvider.future)
        .then(
          (state) => state.items,
          onError: (Object _) {
            if (!_closed && revision == _search) _error ??= _l10n.faxLoadFailed;
            return const <FaxItem>[];
          },
        );
    if (_closed || revision != _search) return;
    for (final fax in recent) {
      if (fax.incoming || fax.remoteNumber.isEmpty) continue;
      final key = faxNumberKey(fax.remoteNumber);
      if (fax.remoteName.toLowerCase().contains(query.toLowerCase()) ||
          (digits.isNotEmpty && (key.contains(digits) || faxNumberMatches(fax.remoteNumber, query)))) {
        matches.putIfAbsent(key, () => [fax.remoteName, fax.remoteNumber]);
      }
    }
    try {
      final book = await contacts.loadPhonebook(search: query);
      for (final contact in book.all) {
        for (final entry in contact.numbers.where((entry) => entry.isFax)) {
          matches[faxNumberKey(entry.number)] = [contact.name, entry.number];
        }
      }
    } on Object {
      if (!_closed && revision == _search) _error ??= _l10n.contactsLoadFailed;
    }
    if (revision != _search || _closed) return;
    _matches = matches.values.take(4).toList();
    _render();
  }

  Future<void> _join() async {
    _busy = true;
    _recipientError = false;
    _render();
    _limits ??= await ref.read(faxLimitsProvider.future);
    if (_closed) return;
    final joined = await controller.join(id, _limits?.maxPages ?? 200);
    if (_closed) return;
    _busy = false;
    if (joined != null) {
      _document = joined;
      _item = controller.heldPrintout;
      _error = null;
    } else if (_another) {
      // Still there, so the pages were too many; one cancelled meanwhile leaves nothing to say
      _error = _l10n.faxRefuseTooManyPages('${_limits?.maxPages ?? 200}');
    }
    _render();
  }

  Future<void> _send(FaxDraft draft) async {
    final repo = ref.read(faxRepositoryProvider);
    if (repo == null) return close();
    _sending = true;
    _error = null;
    _recipientError = false;
    _matches = const [];
    _search++;
    _searchTimer?.cancel();
    _render();
    var sent = false;
    try {
      if (await faxEmergency(ref.read(emergencyNumberProvider), draft.number)) {
        _recipientError = true;
        _error = _l10n.faxApiRecipientEmergency;
        return;
      }
      if (_closed) return;
      _limits ??= await ref.read(faxLimitsProvider.future);
      if (_closed || ref.read(faxRepositoryProvider) != repo) return;
      final fax = await repo.send(draft);
      sent = true;
      if (ref.mounted && ref.read(faxRepositoryProvider) == repo) {
        ref.read(faxControllerProvider.notifier).put(fax);
        ref.read(faxSendingProvider.notifier).follow(fax);
        _showSent(fax);
      }
      close(action: PrintoutAction.sent);
    } on ApiException catch (error) {
      _recipientError = faxNumberRefusal(error.code);
      _error = faxRefusalText(_l10n, error, _limits);
    } on Object {
      _error = _l10n.faxRefuseFailed;
    } finally {
      _sending = false;
      if (_held) {
        _held = false;
        _done?.call(sent ? PrintoutAction.sent : PrintoutAction.detached);
      }
      _render();
    }
  }
}
