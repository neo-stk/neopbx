import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../core/api/api_caller.dart';
import '../../../l10n/l10n.dart';
import '../../fax/fax_models.dart';
import '../../fax/fax_providers.dart';
import '../../fax/fax_sender.dart';
import '../../settings/app_lock_guard.dart';
import 'fax_popup.dart';

/// The fax window after Send (docs/fax.md, "Printing to fax from the
/// desktop"): where the fax stands, with Stop, until it is out; a fax that
/// failed or was stopped says so and offers to go again. Closing the window
/// leaves the fax alone. The next printout takes the window over.
class FaxSentView {
  FaxSentView(this.ref, this._window, this._l10n, this._state, this._fax, this.onClosed) {
    _changes = ref.read(faxSendingProvider.notifier).changes.listen(_changed);
    _lock.addListener(_locked);
    _render();
  }

  /// How long "The fax went out" stays before the window goes.
  static const saidFor = Duration(seconds: 4);

  final Ref ref;
  final FaxPopupWindow _window;
  final AppLocalizations _l10n;

  /// What the window showed when the fax was sent: its first page, the
  /// language and the theme.
  final PopupMessage _state;
  final void Function() onClosed;
  FaxItem _fax;
  late final StreamSubscription<FaxItem> _changes;
  late final AppLockGuard _lock = ref.read(appLockGuardProvider);
  Timer? _end;
  bool _busy = false;
  bool _closed = false;
  String? _error;

  void _locked() {
    if (_lock.isCovered || _lock.isLocked) close();
  }

  void _changed(FaxItem fax) {
    if (_closed || fax.id != _fax.id) return;
    _fax = fax;
    _error = null;
    _end?.cancel();
    _end = fax.stage == FaxStage.done ? Timer(saidFor, close) : null;
    _render();
  }

  void _render() {
    if (_closed) return;
    _window.update({..._state, 'sent': _fax.progressJson(), 'busy': _busy, 'error': _error});
  }

  /// What the person did in the window.
  void action(PopupMessage message) {
    if (_closed) return;
    switch (message['action']) {
      case 'close' || 'failed':
        close();
      case 'stop' when !_busy && _fax.cancellable:
        unawaited(_do(() => ref.read(faxControllerProvider.notifier).cancel(_fax)));
      case 'again' when !_busy && _fax.retryable:
        unawaited(_do(() => ref.read(faxControllerProvider.notifier).retry(_fax)));
    }
  }

  Future<void> _do(Future<Object?> Function() what) async {
    _busy = true;
    _error = null;
    _render();
    try {
      await what();
    } on ApiException catch (e) {
      _error = faxRefusalText(_l10n, e, null);
    } on Object {
      _error = _l10n.faxRefuseFailed;
    } finally {
      _busy = false;
      _render();
    }
  }

  void close() {
    if (_closed) return;
    _drop();
    _window.close();
    onClosed();
  }

  /// A printout's session takes the window over.
  void handOver() {
    if (_closed) return;
    _drop();
    _window.handOver();
  }

  void _drop() {
    _closed = true;
    _end?.cancel();
    unawaited(_changes.cancel());
    _lock.removeListener(_locked);
  }
}
