import 'dart:async';

import 'package:flutter/gestures.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../app/providers.dart';
import '../../../app/router.dart';
import '../../calls/call_providers.dart';
import '../../fax/fax_providers.dart';
import '../../fax/fax_sender.dart';
import '../fax_printer/printer_controller.dart';
import '../tray/tray_providers.dart';

/// How long since the app started, without the time the computer slept.
/// Tests move it.
final quietClockProvider = Provider<Duration Function()>((ref) {
  final watch = Stopwatch()..start();
  return () => watch.elapsed;
});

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
  QuietMoment(this._ref) : _usedAt = _ref.read(quietClockProvider)();

  final Ref _ref;
  Duration _usedAt;

  /// How long nobody has used the app: no key, no pointer in its window, no
  /// call and no fax. It counts from the start too.
  static const idle = Duration(minutes: 10);

  /// How long the emergency service may call back, as the server counts it
  /// (engine.EmergencyCallBackWindow).
  static const callBack = Duration(hours: 1);

  /// Somebody or something uses the app.
  void used() => _usedAt = _ref.read(quietClockProvider)();

  /// Why it is not quiet, for the log; null when it is.
  String? get noise {
    if (_ref.read(callStateSourceProvider).current != null ||
        _ref.read(systemsInCallProvider).isNotEmpty ||
        _ref.read(waitingHangupsProvider).hasPendingHangups) {
      return 'call';
    }
    final emergency = _ref.read(lastEmergencyCallProvider);
    if (emergency != null && DateTime.now().difference(emergency).abs() < callBack) return 'emergency_call';
    if (_ref.read(faxUploadsProvider) > 0 || _ref.read(faxSendingProvider) != null) return 'fax';
    final printer = _ref.read(faxPrinterProvider);
    if (printer.mayHavePrintouts || printer.held != null || printer.outstanding > 0) return 'printout';
    if (_unfinished()) return 'draft';
    if (_ref.read(quietClockProvider)() - _usedAt < idle) return 'in_use';
    return null;
  }

  /// Something a restart would lose: a fax being written, an open sheet, or
  /// words in the field that has the keyboard.
  bool _unfinished() {
    if (_ref.read(openFaxDraftsProvider).isNotEmpty) return true;
    Route<Object?>? top;
    _ref.read(routerProvider).routerDelegate.navigatorKey.currentState?.popUntil((route) {
      top = route;
      return true;
    });
    if (top is PopupRoute) return true;
    final field = FocusManager.instance.primaryFocus?.context?.findAncestorStateOfType<EditableTextState>();
    return field?.textEditingValue.text.trim().isNotEmpty ?? false;
  }
}
