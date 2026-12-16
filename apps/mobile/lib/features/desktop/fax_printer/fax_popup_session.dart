import 'dart:async';
import 'dart:io' show Platform;
import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../../core/api/api_caller.dart';
import '../../../core/logging/app_log.dart';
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
import 'printer_controller.dart';
import 'printer_link.dart';

/// Where a printout opens: on Windows in the fax window's own process (one
/// Flutter engine per process, #1969); elsewhere in the main window's New fax
/// until those systems have the window's process too.
final faxPrintoutInMainWindowProvider = Provider<bool>((ref) => !Platform.isWindows);

/// The fax window's process on Windows, started with the app and kept hidden.
final faxWindowProcessProvider = Provider<FaxWindowProcess>((ref) => FaxWindowProcess());

final faxPopupFactoryProvider = Provider<FaxPopupWindow Function()>((ref) {
  final window = ref.watch(desktopWindowProvider);
  return () =>
      Platform.isWindows ? FaxProcessWindow(window, ref.read(faxWindowProcessProvider)) : FaxPopupWindow(window);
});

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
  late final _inMainWindow = ref.read(faxPrintoutInMainWindowProvider);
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
  List<FaxBoxInfo> _boxes = const [];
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
    if (_inMainWindow) return;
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
    _render();
  }

  void attach(Printout item, void Function(PrintoutAction) done) {
    _item = item;
    _done = done;
    unawaited(_inMainWindow ? _openInMainWindow() : _load());
  }

  /// The printout's pages go to the main window's New fax, as "More" in the
  /// fax window hands them over.
  Future<void> _openInMainWindow() async {
    final item = _item!;
    final Uint8List bytes;
    try {
      bytes = await link.pages(item.id);
    } on Object catch (error) {
      // Not shown: the printout stays in Fax, waiting
      faxPrinterLog('given_up', kind: 'pages', state: errorFields(error)['code'] as String?);
      return _failed();
    }
    faxPrinterLog('pages', count: item.pages);
    if (_closed) {
      faxPrinterLog('given_up', kind: 'closed');
      return;
    }
    if (!ref.read(canPresentPrintoutProvider)()) {
      faxPrinterLog('given_up', kind: 'cannot_present');
      return close();
    }
    final draft = FaxDraft(
      number: '',
      recipientName: '',
      documents: [FaxDocument(name: item.name, bytes: bytes, mediaType: 'image/tiff')],
    );
    close(action: null);
    faxPrinterLog('open', kind: 'new_fax', count: item.pages);
    ref.read(openPrintoutProvider)(account, id, draft, _done!);
  }

  void refuse(String? reason, int? max) {
    _refused = true;
    if (_inMainWindow) {
      close();
      controller.refusedOutsideTheWindow(reason, max);
      return;
    }
    _error = switch (reason) {
      'too_many_pages' => _l10n.faxRefuseTooManyPages('${max ?? 200}'),
      'full' => _l10n.desktopFaxRefusedFull,
      _ => _l10n.desktopFaxUnreadable,
    };
    _render();
  }

  void _locked() {
    if (_lock.isCovered || _lock.isLocked) close();
  }

  void _failed() {
    if (_closed) return;
    close();
    controller.popupFailed();
  }

  void close({PrintoutAction? action = PrintoutAction.detached}) {
    if (_closed) return;
    _closed = true;
    _searchTimer?.cancel();
    _lock.removeListener(_locked);
    if (!_inMainWindow) _window.close();
    onClosed();
    // A send under way decides: the printout stays held until it ends.
    if (action == PrintoutAction.detached && _sending) {
      _held = true;
    } else if (action != null) {
      _done?.call(action);
    }
  }

  void another(bool value) {
    if (_another == value) return;
    _another = value;
    _render();
  }

  void _render() {
    if (_closed || _inMainWindow) return;
    _window.update({
      'locale': localeTag(_locale),
      'theme': _mode.index,
      'image': _image,
      'name': (_item?.name.isNotEmpty ?? false) ? _item!.name : (name ?? ''),
      'page': _page,
      'pages': _item?.pages ?? 0,
      'ready': _document != null && _image != null && !_retry && _boxes.isNotEmpty,
      'sending': _sending,
      'busy': _busy,
      'another': _another,
      'error': _error,
      'recipientError': _recipientError,
      'retry': _retry,
      'refused': refused,
      'matches': _matches,
      'boxes': [
        for (final box in _boxes) [box.id, box.name, if (box.faxNumber.isNotEmpty) formatNumber(box.faxNumber) else ''],
      ],
    });
  }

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
          _image = image;
          _render();
        }),
        link.pages(item.id).then((bytes) {
          _document = FaxDocument(name: item.name, bytes: bytes, mediaType: 'image/tiff');
        }),
        repository.sendableBoxes().then((boxes) {
          _boxes = boxes;
        }),
      ]);
      if (_boxes.isEmpty) {
        _error = _l10n.faxApiNoExtension;
        _retry = true;
      }
    } on Object {
      if (_closed) return;
      _error = _l10n.faxRefuseFailed;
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
    if (_closed) return;
    final action = message['action'];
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
        if (number.isNotEmpty) unawaited(_send(draft));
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
      if (fax.remoteName.toLowerCase().contains(query.toLowerCase()) || (digits.isNotEmpty && key.contains(digits))) {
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
    } else {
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
