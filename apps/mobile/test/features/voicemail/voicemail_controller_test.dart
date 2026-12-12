import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/features/voicemail/voicemail_audio_platform.dart';
import 'package:neopbx/features/voicemail/voicemail_player.dart';
import 'package:neopbx/features/voicemail/voicemail_providers.dart';
import 'package:neopbx/features/voicemail/voicemail_repository.dart';

void main() {
  ProviderContainer containerWith(FakeVoicemailRepository repo) {
    final platform = FakeVoicemailAudioPlatform();
    final c = ProviderContainer(
      overrides: [
        voicemailRepositoryProvider.overrideWithValue(repo),
        voicemailAudioPlatformProvider.overrideWithValue(platform),
        voicemailPlayerProvider.overrideWithValue(FakeVoicemailAudioPlayer(platform)),
      ],
    );
    addTearDown(platform.dispose);
    return c;
  }

  for (final refused in [false, true]) {
    test('a message marked heard whose answer comes after the voicemail went away changes nothing '
        '(${refused ? 'refused' : 'saved'})', () async {
      final repo = FakeVoicemailRepository.fernhill();
      final c = containerWith(repo);
      final state = await c.read(voicemailControllerProvider.future);
      final message = state.messages.firstWhere((m) => !m.heard);
      repo.heardHold = Completer<void>();
      if (refused) repo.writeError = const ApiException(ApiFailure.refused);

      final marking = c.read(voicemailControllerProvider.notifier).markHeard(message.id, heard: true);
      // Signed out or closed while the server answers.
      c.dispose();
      repo.heardHold!.complete();
      await marking;
    });
  }
}
