import 'dart:convert';
import 'dart:math';

import 'package:crypto/crypto.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/platform/dial_clipboard.dart';
import '../settings/settings_providers.dart';
import 'dial_controller.dart';
import 'number_format.dart';

/// An in-memory offer shown quietly on the dial pad when the clipboard holds
/// (or on iOS probably holds) a phone number. Never logged or stored.
@immutable
class SmartPasteOffer {
  const SmartPasteOffer({this.numbers = const [], this.token});

  /// Cleaned dialable number when already read (Android), several to pick from,
  /// or none when only detected via OS pattern detection (iOS) so the clipboard
  /// is read on tap.
  final List<Pasted> numbers;

  /// Opaque clipboard generation token (`changeCount` / `timestamp`) kept only
  /// in memory to avoid repeating or re-reading the same clipboard item.
  final String? token;

  String? get number => numbers.length == 1 ? numbers.single.number : null;

  bool get hasKnownNumber => number != null;
}

final smartPasteProvider = NotifierProvider<SmartPasteController, SmartPasteOffer?>(SmartPasteController.new);

class SmartPasteController extends Notifier<SmartPasteOffer?> {
  late final List<int> _salt = _makeSalt();
  final Set<String> _handledTokens = <String>{};
  final Set<String> _handledHashes = <String>{};
  String? _lastProbedToken;

  static List<int> _makeSalt() {
    final rng = Random.secure();
    return List<int>.generate(16, (_) => rng.nextInt(256), growable: false);
  }

  String _fingerprint(String number) {
    final canonical = canonicalNumber(number, country: ref.read(systemCountryProvider).value);
    return sha256.convert(<int>[..._salt, ...utf8.encode(canonical)]).toString();
  }

  Future<bool> _resolveEnabled() async {
    final loaded = ref.read(callSettingsProvider);
    if (loaded.hasValue) return loaded.requireValue.smartPaste;
    try {
      final settings = await ref.read(callSettingsProvider.future);
      return settings.smartPaste;
    } on Object {
      return false;
    }
  }

  @override
  SmartPasteOffer? build() {
    ref.listen(callSettingsProvider, (_, next) {
      if (next.hasValue && !next.requireValue.smartPaste) state = null;
    });
    ref.listen(dialProvider.select((s) => s.isEmpty), (_, isEmpty) {
      if (!isEmpty && state != null) dismiss();
    });
    return null;
  }

  /// Checks the system clipboard when the dial pad is visible and empty.
  /// Waits for persisted call settings first so turning Smart paste off prevents
  /// every clipboard probe, including on cold start.
  Future<void> checkClipboard({bool Function()? isStillVisible}) async {
    if (!ref.read(dialProvider).isEmpty) {
      state = null;
      return;
    }
    final enabled = await _resolveEnabled();
    if (!ref.mounted) return;
    if (!enabled || !ref.read(dialProvider).isEmpty || (isStillVisible != null && !isStillVisible())) {
      state = null;
      return;
    }
    final probe = await ref.read(dialClipboardProvider).probe(lastSeenToken: _lastProbedToken);
    if (!ref.mounted) return;
    final stillEnabled = ref.read(callSettingsProvider).value?.smartPaste ?? false;
    if (!stillEnabled || !ref.read(dialProvider).isEmpty || (isStillVisible != null && !isStillVisible())) {
      state = null;
      return;
    }

    final token = probe.token;
    switch (probe.status) {
      case ClipboardProbeStatus.unchanged:
        if (token != null && _handledTokens.contains(token)) state = null;
      case ClipboardProbeStatus.none:
        if (token != null) _lastProbedToken = token;
        state = null;
      case ClipboardProbeStatus.probablePhoneNumber:
        if (token != null) {
          _lastProbedToken = token;
          if (_handledTokens.contains(token)) {
            state = null;
            return;
          }
        }
        state = SmartPasteOffer(token: token);
      case ClipboardProbeStatus.text:
        if (token != null) {
          _lastProbedToken = token;
          if (_handledTokens.contains(token)) {
            state = null;
            return;
          }
        }
        final found = smartPasteNumbers(probe.text ?? '', country: ref.read(systemCountryProvider).value);
        if (found.isEmpty) {
          if (token != null) _handledTokens.add(token);
          state = null;
          return;
        }
        if (found.every((n) => _handledHashes.contains(_fingerprint(n.number)))) {
          if (token != null) _handledTokens.add(token);
          state = null;
          return;
        }
        state = SmartPasteOffer(numbers: found, token: token);
    }
  }

  /// Records explicitly pasted numbers in memory so smart paste does not
  /// offer the same ones right after.
  void markHandled(DialState pasted) {
    _handledHashes.addAll([
      if (pasted.typed.isNotEmpty) _fingerprint(pasted.typed),
      for (final n in pasted.choice) _fingerprint(n.number),
    ]);
    if (_lastProbedToken != null) _handledTokens.add(_lastProbedToken!);
  }

  /// Dismisses the current offer and remembers it in memory so the same clip
  /// or number is not offered again.
  void dismiss() {
    final current = state;
    if (current == null) return;
    if (current.token != null) _handledTokens.add(current.token!);
    _handledHashes.addAll([for (final n in current.numbers) _fingerprint(n.number)]);
    state = null;
  }

  /// Resolves the offered number for calling (reading the clipboard on iOS
  /// only now, after the user tapped) and marks it handled so it is not
  /// offered again.
  Future<String?> takeForCall() async {
    final current = state;
    if (current == null) return null;
    state = null;
    if (current.token != null) _handledTokens.add(current.token!);
    if (current.hasKnownNumber) {
      _handledHashes.add(_fingerprint(current.number!));
      return current.number!;
    }
    final raw = await ref.read(dialClipboardProvider).readText();
    if (!ref.mounted || raw == null) return null;
    // The offer's rules, not Paste's: iOS offered it without the text, and a
    // sign-in code it took for a number goes into the field, never a call.
    // Several are shown to pick from.
    final found = smartPasteNumbers(raw, country: ref.read(systemCountryProvider).value);
    if (found.length != 1) {
      if (ref.read(dialProvider.notifier).tryPasteNumber(raw)) markHandled(ref.read(dialProvider));
      return null;
    }
    _handledHashes.add(_fingerprint(found.single.number));
    return found.single.number;
  }

  /// Resolves the offered number and puts it into the dial pad field (reading
  /// the clipboard on iOS only now, after the user tapped).
  Future<bool> takeForPaste() async {
    final current = state;
    if (current == null) return false;
    state = null;
    if (current.token != null) _handledTokens.add(current.token!);
    if (current.hasKnownNumber) {
      _handledHashes.add(_fingerprint(current.number!));
      return ref.read(dialProvider.notifier).tryPasteNumber(current.number!);
    }
    final raw = await ref.read(dialClipboardProvider).readText();
    if (!ref.mounted || raw == null) return false;
    final ok = ref.read(dialProvider.notifier).tryPasteNumber(raw);
    if (ok) markHandled(ref.read(dialProvider));
    return ok;
  }
}
