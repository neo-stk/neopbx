import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../core/events/live_events.dart';
import 'dial_contacts.dart';
import 'matching.dart';
import 'number_format.dart';
import 'real_dial_contacts.dart';

class _ContactsLifecycleObserver with WidgetsBindingObserver {
  _ContactsLifecycleObserver(this._onResume);

  final VoidCallback _onResume;

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) _onResume();
  }
}

class _DialContactsRevision extends Notifier<int> {
  @override
  int build() => 0;

  void bump() => state++;
}

final _dialContactsRevisionProvider = NotifierProvider<_DialContactsRevision, int>(_DialContactsRevision.new);

/// The people the dial pad matches against: colleagues, server phonebooks,
/// recent calls and on-device contacts (when granted).
final Provider<DialContactsRepository> dialContactsProvider = Provider<DialContactsRepository>((ref) {
  final system = ref.watch(activeSystemProvider);
  final connection = (system == null || !system.signedIn) ? null : ref.watch(connectionProvider(system.id)).value;
  final deviceContacts = ref.watch(deviceContactsProvider);
  final repo = RealDialContactsRepository(
    connection: connection,
    deviceContacts: deviceContacts,
    ownExtensionNumber: system?.extension,
    country: () => ref.read(systemCountryProvider.future),
  );
  try {
    final binding = WidgetsBinding.instance;
    final observer = _ContactsLifecycleObserver(() {
      unawaited(
        repo.refreshOnPermissionChange().then((changed) {
          if (changed && ref.mounted) {
            ref.read(_dialContactsRevisionProvider.notifier).bump();
          }
        }),
      );
    });
    binding.addObserver(observer);
    ref.onDispose(() => binding.removeObserver(observer));
  } on FlutterError {
    // Pure Dart unit tests run without a WidgetsBinding.
  }
  // Read late, after a first try that failed: the numbers are compared by its rules now
  ref.listen(systemCountryProvider, (prev, next) {
    if (prev == null || !prev.hasValue || prev.value == next.value) return;
    repo.invalidate();
    ref.read(_dialContactsRevisionProvider.notifier).bump();
  });
  ref.listen(liveEventMessagesProvider, (prev, next) {
    final msg = next.value;
    if (msg == null) return;
    if (msg.type == 'extension.presence') {
      final ext = msg.member('extension');
      final id = ext?['id'];
      final state = ext?['state'];
      if (id is String && state is String) {
        final status = ext?['status'];
        repo.applyPresenceUpdate(
          extensionId: id,
          line: state,
          ringing: state == 'ringing',
          status: status is String && status.isNotEmpty ? status : null,
        );
        ref.read(_dialContactsRevisionProvider.notifier).bump();
      }
      return;
    }
    if (msg.type == 'call.ended' || msg.type == LiveMessage.resync || msg.type == LiveMessage.emergencyChanged) {
      repo.invalidate();
      ref.read(_dialContactsRevisionProvider.notifier).bump();
    }
  });
  return repo;
});

/// Reloads cached dial pad contacts (for example after contacts permission is
/// granted or a new contact is saved).
void invalidateDialContacts(WidgetRef ref) {
  final repo = ref.read(dialContactsProvider);
  if (repo is RealDialContactsRepository) repo.invalidate();
  ref.read(_dialContactsRevisionProvider.notifier).bump();
}

/// What is typed on the dial pad.
@immutable
class DialState {
  const DialState({this.typed = '', this.pasteRejected = false, this.choice = const []});

  final String typed;

  /// True after an explicit paste whose clipboard text held no phone number.
  final bool pasteRejected;

  /// The numbers of a pasted text that holds several, to pick one from.
  final List<Pasted> choice;

  bool get isEmpty => typed.isEmpty;

  /// Letters were typed (a name), not a number.
  bool get hasLetters => RegExp(r'[^\d+*#]').hasMatch(typed);

  /// The typed number as it is shown: grouped, or as typed when it holds
  /// letters, star or hash.
  String get shown => hasLetters || typed.contains(RegExp(r'[*#]')) ? typed : formatNumber(typed);
}

final dialProvider = NotifierProvider<DialController, DialState>(DialController.new);

class DialController extends Notifier<DialState> {
  /// The longest dial string: E.164 has 15 digits, plus prefixes and codes.
  static const maxLength = 32;

  @override
  DialState build() => const DialState();

  /// A key: a digit, "*", "#", or "+" (only at the start).
  void key(String key) {
    if (key == '+' && state.typed.isNotEmpty) {
      if (state.pasteRejected) state = DialState(typed: state.typed);
      return;
    }
    if (state.typed.length >= maxLength) return;
    state = DialState(typed: state.typed + key);
  }

  void erase() {
    if (state.typed.isEmpty) {
      if (state.pasteRejected) state = const DialState();
      return;
    }
    final chars = state.typed.characters;
    state = DialState(typed: chars.take(chars.length - 1).toString());
  }

  void clear() => state = const DialState();

  /// A pasted, shared or linked number ("tel:" links) replaces what is typed.
  void paste(String text) {
    final normalized = normalizePastedNumber(text);
    state = DialState(typed: normalized.characters.take(maxLength).toString());
  }

  /// Extracts a phone number from clipboard text, or shows several to pick
  /// from. Already-typed digits stay untouched and [DialState.pasteRejected]
  /// is marked when none is found.
  bool tryPasteNumber(String raw) {
    final found = pastedNumbers(raw, country: ref.read(systemCountryProvider).value);
    if (found.isEmpty) {
      state = DialState(typed: state.typed, pasteRejected: true);
      return false;
    }
    state = found.length > 1
        ? DialState(choice: found)
        : DialState(typed: found.single.number.characters.take(maxLength).toString());
    return true;
  }

  /// Clears a paste-refusal notice without changing what is typed.
  void dismissPasteNotice() {
    if (state.pasteRejected) state = DialState(typed: state.typed);
  }

  /// Letters from a hardware keyboard, for searching a name.
  void type(String text) {
    if (state.typed.length + text.length > maxLength) return;
    state = DialState(typed: state.typed + text);
  }
}

/// Up to three matches for what is typed.
final FutureProvider<List<DialContact>> dialMatchesProvider = FutureProvider<List<DialContact>>((ref) async {
  ref.watch(_dialContactsRevisionProvider);
  final typed = ref.watch(dialProvider.select((s) => s.typed));
  if (typed.isEmpty) return const [];
  final repo = ref.watch(dialContactsProvider);
  final country = ref.watch(systemCountryProvider).value;
  return rankMatches(typed, await repo.candidates(typed), country: country);
});

/// The last number dialled, for the redial row.
final FutureProvider<DialContact?> lastDialledProvider = FutureProvider<DialContact?>((ref) {
  ref.watch(_dialContactsRevisionProvider);
  return ref.watch(dialContactsProvider).lastDialled();
});
