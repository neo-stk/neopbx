import 'dart:async';

import 'package:flutter/gestures.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../app/providers.dart';
import '../../../app/router.dart';
import '../../calls/call_providers.dart';
import '../../chat/chat_models.dart';
import '../../chat/chat_providers.dart';
import '../../fax/fax_providers.dart';
import '../../fax/fax_sender.dart';
import '../../voicemail/voicemail_providers.dart';
import '../fax_printer/printer_controller.dart';
import '../tray/tray_providers.dart';

/// The computer's own clock, which goes on while it sleeps. Tests move it.
final wallClockProvider = Provider<DateTime Function()>((ref) => DateTime.now);

/// Whether an update may install by itself now (#3228).
final quietMomentProvider = Provider<QuietMoment>((ref) {
  final quiet = QuietMoment(ref);
  ref
    ..listen(systemsInCallProvider, (_, _) => quiet.used())
    ..listen(currentCallProvider.select((call) => call.value == null), (_, _) => quiet.used())
    ..listen(faxUploadsProvider, (_, _) => quiet.used());
  final clicks = ref.watch(systemTrayProvider).clicks.listen((_) => quiet.used());
  void pointer(PointerEvent _) => quiet.used();
  bool key(KeyEvent _) {
    quiet.used();
    return false;
  }

  final listener = AppLifecycleListener(onResume: quiet.used);
  GestureBinding.instance.pointerRouter.addGlobalRoute(pointer);
  HardwareKeyboard.instance.addHandler(key);
  ref.onDispose(() {
    unawaited(clicks.cancel());
    listener.dispose();
    GestureBinding.instance.pointerRouter.removeGlobalRoute(pointer);
    HardwareKeyboard.instance.removeHandler(key);
  });
  return quiet;
});

class QuietMoment {
  QuietMoment(this._ref) : _usedAt = _ref.read(steadyClockProvider)();

  final Ref _ref;
  Duration _usedAt;
  DateTime? _lookedAt;

  /// How long nobody has used the app: no key, no pointer in its window, no
  /// call and no fax. It counts from the start and from a wake too.
  static const idle = Duration(minutes: 10);

  /// How long the emergency service may call back, as the server counts it
  /// (engine.EmergencyCallBackWindow).
  static const callBack = Duration(hours: 1);

  /// Somebody or something uses the app.
  void used() => _usedAt = _ref.read(steadyClockProvider)();

  /// Looked at once a minute. A minute that took much longer was the
  /// computer asleep: whoever woke it may be about to use the app.
  void minute() {
    final now = _ref.read(wallClockProvider)();
    final last = _lookedAt;
    _lookedAt = now;
    if (last != null && now.difference(last).abs() > const Duration(seconds: 75)) used();
    if (_listening) used();
  }

  /// A voicemail, a greeting or a recording plays, or a greeting is spoken.
  bool get _listening =>
      _ref.read(voicemailPlayerProvider.exists) && _ref.read(voicemailPlayerProvider).current.isPlaying ||
      _ref.read(recordingAudioPlayerProvider.exists) && _ref.read(recordingAudioPlayerProvider).state.isPlaying ||
      _ref.read(voicemailRecorderProvider.exists) && _ref.read(voicemailRecorderProvider).recording;

  /// A file on its way to a chat, or one that waits there to be sent. A
  /// message without a file is kept on the computer and goes out later.
  bool get _chatFile =>
      _ref.read(openChatFilesProvider).any((waiting) => waiting()) ||
      _ref.read(chatControllerProvider.exists) &&
          _ref
              .read(chatControllerProvider)
              .outbox
              .any(
                (m) => m.status == OutboxStatus.sending || m.status == OutboxStatus.queued && m.attachments.isNotEmpty,
              );

  /// Why it is not quiet, for the log; null when it is.
  String? get noise {
    if (_ref.read(callStateSourceProvider).current != null ||
        _ref.read(systemsInCallProvider).isNotEmpty ||
        _ref.read(waitingHangupsProvider).hasPendingHangups) {
      return 'call';
    }
    if (_ref.read(lastEmergencyCallProvider.notifier).within(callBack)) return 'emergency_call';
    if (_ref.read(faxUploadsProvider) > 0 || _ref.read(faxSendingProvider) != null) return 'fax';
    final printer = _ref.read(faxPrinterProvider);
    if (printer.mayHavePrintouts || printer.held != null || printer.outstanding > 0) return 'printout';
    if (_listening) return 'sound';
    if (_chatFile) return 'chat_file';
    if (_unfinished()) return 'draft';
    if (_ref.read(steadyClockProvider)() - _usedAt < idle) return 'in_use';
    return null;
  }

  /// Something a restart would lose: a fax being written, an open sheet, or
  /// words in the field that has the keyboard.
  bool _unfinished() {
    if (_ref.read(openFaxDraftsProvider).isNotEmpty) return true;
    if (_ref.read(routerProvider).routerDelegate.navigatorKey.currentContext case final root? when _sheetIn(root)) {
      return true;
    }
    final field = FocusManager.instance.primaryFocus?.context?.findAncestorStateOfType<EditableTextState>();
    return field?.textEditingValue.text.trim().isNotEmpty ?? false;
  }

  /// An open sheet, dialog or menu in any of the app's navigators.
  static bool _sheetIn(BuildContext context) {
    var found = false;
    void look(Element element) {
      if (found) return;
      if (element is StatefulElement && element.state is NavigatorState) {
        (element.state as NavigatorState).popUntil((route) {
          found = found || route is PopupRoute;
          return true;
        });
      }
      element.visitChildren(look);
    }

    look(context as Element);
    return found;
  }
}
