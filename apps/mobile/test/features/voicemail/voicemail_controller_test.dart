import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/features/voicemail/voicemail_audio_platform.dart';
import 'package:neopbx/features/voicemail/voicemail_models.dart';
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

  for (final (what, wanted) in [
    ('another mailbox', ['v4']),
    ('another filter', ['v1', 'v2']),
    ('a refresh', ['v1', 'v2']),
  ]) {
    test('a next page that comes after $what is not added to its list', () async {
      final repo = _PagedRepository(await FakeVoicemailRepository.fernhill().listMyBoxes());
      final c = containerWith(repo);
      addTearDown(c.dispose);
      await c.read(voicemailControllerProvider.future);
      final controller = c.read(voicemailControllerProvider.notifier);
      // The refresh began before, the page was asked for while it ran
      final refreshing = what == 'a refresh' ? controller.refresh() : null;
      final loading = controller.loadMore();
      expect(c.read(voicemailControllerProvider).requireValue.loadingMore, isTrue);
      await switch (what) {
        'another mailbox' => controller.selectBox('box-700'),
        'another filter' => controller.setFilter(VoicemailFilter.newOnly),
        _ => refreshing!,
      };
      repo.next.complete();
      await loading;
      final after = c.read(voicemailControllerProvider).requireValue;
      expect([for (final m in after.messages) m.id], wanted);
      expect(after.loadingMore, isFalse);
    });
  }

  test('a next page brings back no message that waits for Undo, nor counts it', () async {
    final repo = _PagedRepository(await FakeVoicemailRepository.fernhill().listMyBoxes())..next.complete();
    final c = containerWith(repo);
    addTearDown(c.dispose);
    final before = await c.read(voicemailControllerProvider.future);
    final controller = c.read(voicemailControllerProvider.notifier);
    final deleted = before.messages.last;
    await controller.deleteWithUndo(deleted);
    await controller.loadMore();
    final after = c.read(voicemailControllerProvider).requireValue;
    expect(after.messages, hasLength(greaterThanOrEqualTo(before.messages.length - 1)));
    expect(after.messages.map((m) => m.id), isNot(contains(deleted.id)));
    expect(after.totalMessages, before.totalMessages - 1);
  });

  test('a refresh leaves a deleted message out of the unread count until Undo', () async {
    final c = containerWith(FakeVoicemailRepository.fernhill());
    addTearDown(c.dispose);
    final before = await c.read(voicemailControllerProvider.future);
    final controller = c.read(voicemailControllerProvider.notifier);
    await controller.deleteWithUndo(before.messages.firstWhere((m) => !m.heard));
    await controller.refresh();
    expect(c.read(voicemailUnreadCountProvider), before.totalNewMessages - 1);
    controller.undoDelete();
    expect(c.read(voicemailUnreadCountProvider), before.totalNewMessages);
  });

  for (final failed in [false, true]) {
    test('a message taken back stays when a refresh from before ${failed ? 'fails' : 'answers'} late', () async {
      final repo = FakeVoicemailRepository.fernhill();
      final c = containerWith(repo);
      addTearDown(c.dispose);
      final before = await c.read(voicemailControllerProvider.future);
      final controller = c.read(voicemailControllerProvider.notifier);
      final message = before.messages.firstWhere((m) => !m.heard);
      await controller.deleteWithUndo(message);
      if (failed) repo.loadMessagesError = const ApiException(ApiFailure.refused);
      final refreshing = controller.refresh();
      controller.undoDelete();
      await refreshing;
      repo.loadMessagesError = null;
      // Another filter deletes a message that still waits for Undo
      await controller.setFilter(VoicemailFilter.newOnly);
      expect(repo.deletedMessageIds, isEmpty);
      expect(c.read(voicemailControllerProvider).requireValue.messages, contains(message));
    });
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

/// Two messages a page, and a next page that waits for [next].
class _PagedRepository extends FakeVoicemailRepository {
  _PagedRepository(List<VoicemailBox> boxes) : super(boxes: boxes);

  final _all = FakeVoicemailRepository.fernhill();
  final next = Completer<void>();

  @override
  Future<VoicemailMessageList> listMessages(
    String boxId, {
    VoicemailFilter filter = VoicemailFilter.all,
    int limit = 50,
    int offset = 0,
  }) async {
    if (offset > 0) await next.future;
    return _all.listMessages(boxId, filter: filter, limit: 2, offset: offset);
  }
}
