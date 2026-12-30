import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/painting.dart' show Rect, Size;
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../app/providers.dart';
import '../../../core/logging/app_log.dart';
import '../../../core/platform/desktop_platform.dart';
import '../../../core/platform/desktop_window.dart';
import '../../calls/call_providers.dart';
import '../../calls/call_state.dart';
import '../desktop_providers.dart';
import '../window/window_place.dart';

/// The sizes of concept C (lead/neopbx desktop concept "Strip").
abstract final class StripSize {
  /// The strip on the screen edge.
  static const strip = 76;

  /// The open column beside it.
  static const column = 340;

  /// Wider than this, the column splits into a list and a detail.
  static const split = 640;
}

/// The narrowest the column is drawn; a window narrower than the strip and
/// this is still growing.
const stripColumnMinimum = 240;

/// What the open column shows.
enum StripSection { recent, team, contacts, chat, voicemail, fax, settings, call }

@immutable
class StripState {
  const StripState({
    this.expanded = false,
    this.section = StripSection.recent,
    this.query = '',
    this.pasted = false,
    this.popup = false,
  });

  /// The column is open beside the strip.
  final bool expanded;
  final StripSection section;

  /// What the person types in the column's field.
  final String query;

  /// [query] came from the clipboard, at least in part: a number in it is
  /// read out of the text, where a typed one is called as typed.
  final bool pasted;

  /// The window is the small incoming-call window: a call rings while the
  /// app was in the tray.
  final bool popup;

  StripState copyWith({bool? expanded, StripSection? section, String? query, bool? pasted, bool? popup}) => StripState(
    expanded: expanded ?? this.expanded,
    section: section ?? this.section,
    query: query ?? this.query,
    pasted: (query ?? this.query).isNotEmpty && (pasted ?? this.pasted),
    popup: popup ?? this.popup,
  );

  @override
  bool operator ==(Object other) =>
      other is StripState &&
      other.expanded == expanded &&
      other.section == section &&
      other.query == query &&
      other.pasted == pasted &&
      other.popup == popup;

  @override
  int get hashCode => Object.hash(expanded, section, query, pasted, popup);
}

/// How long the column stays open after the last call ended.
const stripFoldAfter = Duration(milliseconds: 2500);

final stripProvider = NotifierProvider<StripController, StripState>(StripController.new);

/// Opens the column on a call, when the person types or picks a section,
/// and folds it after the call and on Esc.
class StripController extends Notifier<StripState> {
  Timer? _fold;

  @override
  StripState build() {
    ref.onDispose(() => _fold?.cancel());
    ref.listen<CallViewState?>(currentCallProvider.select((c) => c.value), (prev, next) {
      if (next != null && prev == null) {
        _fold?.cancel();
        state = state.copyWith(expanded: true, section: StripSection.call, query: '');
      } else if (next == null && prev != null) {
        state = state.copyWith(section: StripSection.recent);
        _fold?.cancel();
        _fold = Timer(stripFoldAfter, () {
          if (ref.read(currentCallProvider).value == null && state.query.isEmpty) {
            state = state.copyWith(expanded: false);
          }
        });
      }
    });
    return const StripState();
  }

  bool get _inCall => ref.read(currentCallProvider).value != null;

  /// A call that runs (not one that only rings).
  bool get _inLiveCall {
    final call = ref.read(currentCallProvider).value;
    return call != null && call.phase != CallPhase.incoming;
  }

  /// The mark at the top of the strip: open or fold, also during a call
  /// (the strip then shows it with Hang up).
  void toggle() {
    if (state.expanded) {
      _fold?.cancel();
      state = state.copyWith(expanded: false, query: '');
    } else {
      state = state.copyWith(expanded: true, query: '', section: _inCall ? StripSection.call : state.section);
    }
  }

  /// The section an address opened, as a click on a notification does: it never folds.
  void open(StripSection section) {
    _fold?.cancel();
    state = StripState(expanded: true, section: section, popup: state.popup);
  }

  /// A section of the strip: open it, or fold when it is open already.
  void show(StripSection section) {
    _fold?.cancel();
    if (state.expanded && state.section == section && section != StripSection.call && state.query.isEmpty) {
      fold();
      return;
    }
    state = StripState(expanded: true, section: section, popup: state.popup);
  }

  /// Call (search and dial): the column opens with the field ready.
  void dial() {
    _fold?.cancel();
    state = StripState(expanded: true, section: _inCall ? StripSection.call : StripSection.recent, popup: state.popup);
  }

  /// Typing opens the column and searches. More than one new character at
  /// once was pasted.
  void type(String query) {
    final added = _added(state.query, query);
    final pasted = added > 1 || (state.pasted && added < query.length);
    _fold?.cancel();
    final section = state.section == StripSection.settings ? StripSection.recent : state.section;
    state = state.copyWith(expanded: true, query: query, pasted: pasted, section: section);
  }

  /// How many characters of [now] are new against [before], in one piece.
  static int _added(String before, String now) {
    final most = before.length < now.length ? before.length : now.length;
    var start = 0;
    while (start < most && before[start] == now[start]) {
      start++;
    }
    var end = 0;
    while (end < most - start && before[before.length - 1 - end] == now[now.length - 1 - end]) {
      end++;
    }
    return now.length - start - end;
  }

  /// The small incoming-call window, and back.
  // ignore: avoid_positional_boolean_parameters
  void setPopup(bool on) => state = state.copyWith(popup: on);

  /// Esc and the fold button: back to the strip, unless a call runs.
  void fold() {
    if (_inLiveCall) {
      state = state.copyWith(query: '');
      return;
    }
    state = state.copyWith(expanded: false, query: '');
  }
}

/// What the system lets the window do; a normal window until the runner
/// answers.
final dockCapabilitiesProvider = FutureProvider<DockCapabilities>(
  (ref) => ref.watch(desktopWindowProvider).capabilities(),
);

final desktopWindowProvider = Provider<DesktopWindow>((ref) => PlatformDesktopWindow());

/// The strip docks to a screen edge: the system can, and the person turned
/// it on (P87: a window by default).
final stripDockedProvider = Provider<bool>((ref) {
  final caps = ref.watch(dockCapabilitiesProvider).value;
  final settings = ref.watch(desktopSettingsProvider).value;
  return (caps?.docks ?? false) && (settings?.dockToEdge ?? false);
});

/// Keeps the docked window at its edge as wide as the strip says, on the
/// screen the person picked. A window that does not dock is left to the
/// person.
final stripWindowProvider = Provider<void>((ref) {
  final dockLog = ref.read(_dockLogProvider);
  if (!ref.watch(stripDockedProvider)) {
    // Once when it stops docking, as once when it docks.
    if (dockLog.logged) appLog?.log('dock', {'on': false});
    dockLog.logged = false;
    return;
  }
  final strip = ref.watch(stripProvider);
  // The incoming-call window places itself (incomingPopupProvider).
  if (strip.popup) return;
  final settings = ref.watch(desktopSettingsProvider).value ?? const DesktopSettings();
  final window = ref.read(desktopWindowProvider);
  final width = strip.expanded ? StripSize.strip + settings.columnWidth : StripSize.strip;
  unawaited(() async {
    final target = settings.dockScreen;
    if (target != null) {
      // The runner docks on the window's screen: move it there first.
      final screens = await window.screens();
      final frame = await window.frame();
      final on = screens.where((s) => s.bounds == target).firstOrNull;
      if (on != null && frame != null && !on.bounds.contains(frame.center)) {
        await window.setFrame(Rect.fromCenter(center: on.work.center, width: frame.width, height: frame.height));
      }
    }
    await window.dock(edge: settings.edge, width: width, reserve: StripSize.strip, focus: strip.expanded);
    // Once each time it docks, the saved dock at the start too.
    if (!dockLog.logged) {
      dockLog.logged = true;
      appLog?.log('dock', {'on': true, 'edge': settings.edge.name, if (target != null) 'screen': rectText(target)});
    }
  }());
});

/// Whether the log has the dock that holds now.
class _DockLog {
  bool logged = false;
}

final _dockLogProvider = Provider<_DockLog>((ref) => _DockLog());

/// The incoming-call window's size, as concept C draws it.
const popupSize = Size(360, 104);

/// While the app is in the tray, a ringing call brings up the small
/// incoming-call window over other programs, without taking the keyboard.
/// Answer brings the strip back with the call; Decline, or the call ending,
/// puts the app back in the tray.
final incomingPopupProvider = Provider<void>((ref) {
  if (!isDesktopPlatform) return;
  ref.listen<CallViewState?>(currentCallProvider.select((c) => c.value), (prev, next) {
    unawaited(_followCall(ref, prev, next));
  });
});

Future<void> _followCall(Ref ref, CallViewState? prev, CallViewState? next) async {
  final window = ref.read(desktopWindowProvider);
  final strip = ref.read(stripProvider.notifier);
  final ringing = next?.phase == CallPhase.incoming;
  final popped = ref.read(stripProvider).popup;
  if (ringing && !popped && prev?.phase != CallPhase.incoming) {
    if (await window.visible() || !ref.mounted) return;
    // Over by now, or the window is up for a call that rang meanwhile
    if (ref.read(currentCallProvider).value == null || ref.read(stripProvider).popup) return;
    strip.setPopup(true);
    await window.popup(width: popupSize.width.round(), height: popupSize.height.round());
  } else if (!ringing && popped) {
    // Read first: from here on the window's place is written down again
    final place = await windowPlace(window, ref.read(preferencesProvider));
    if (!ref.mounted || !ref.read(stripProvider).popup) return;
    // Another call rings by now: the window stays for it
    if (ref.read(currentCallProvider).value?.phase == CallPhase.incoming) return;
    strip.setPopup(false);
    // A window that does not dock gets its frame and place back; a docked
    // one takes its edge again when it shows.
    if (!ref.read(stripDockedProvider)) {
      await window.undock();
      if (place != null) await window.setFrame(place);
    }
    if (!ref.mounted) return;
    if (ref.read(currentCallProvider).value != null) {
      await window.show();
      strip.show(StripSection.call);
    } else {
      await window.hide();
    }
  }
}
