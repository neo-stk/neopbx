import 'dart:async';
import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/voicemail/voicemail_audio_platform.dart';
import 'package:neopbx/features/voicemail/voicemail_box_settings_screen.dart';
import 'package:neopbx/features/voicemail/voicemail_greetings_screen.dart';
import 'package:neopbx/features/voicemail/voicemail_models.dart';
import 'package:neopbx/features/voicemail/voicemail_player.dart';
import 'package:neopbx/features/voicemail/voicemail_player_bar.dart';
import 'package:neopbx/features/voicemail/voicemail_providers.dart';
import 'package:neopbx/features/voicemail/voicemail_recorder.dart';
import 'package:neopbx/features/voicemail/voicemail_repository.dart';
import 'package:neopbx/l10n/l10n.dart';
import 'package:record/record.dart';

import '../../support/harness.dart';

class _RecordingCallStarter implements CallStarter {
  final dialed = <String>[];

  @override
  Future<void> call(String target) async => dialed.add(target);
}

class _DelayedVoicemailRepository extends FakeVoicemailRepository {
  _DelayedVoicemailRepository(this.completer);

  final Completer<List<VoicemailBox>> completer;

  @override
  Future<List<VoicemailBox>> listMyBoxes() => completer.future;
}

class _TrackingAudioRepository extends FakeVoicemailRepository {
  _TrackingAudioRepository({required super.boxes, super.messagesByBox});

  Uint8List? lastDownloadedBuffer;

  @override
  Future<Uint8List> downloadMessageAudio(String messageId) async {
    final buf = await super.downloadMessageAudio(messageId);
    lastDownloadedBuffer = buf;
    return buf;
  }
}

/// The phone's microphone, which opens when the test lets it.
class _SlowMicrophone implements AudioRecorder {
  final opening = <Completer<void>>[];
  StreamController<Uint8List>? open;

  @override
  Future<bool> hasPermission({bool request = true}) async => true;

  @override
  Future<Stream<Uint8List>> startStream(RecordConfig config) async {
    final gate = Completer<void>();
    opening.add(gate);
    await gate.future;
    return (open = StreamController<Uint8List>()).stream;
  }

  @override
  Future<String?> stop() async => _close();

  @override
  Future<void> cancel() async => _close();

  @override
  Future<void> dispose() async => _close();

  String? _close() {
    unawaited(open?.close());
    open = null;
    return null;
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

final _fixedNow = DateTime(2026, 12, 7, 10, 0);

List<Override> _vmOverrides({
  required VoicemailRepository repo,
  FakeVoicemailAudioPlatform? platform,
  FakeVoicemailAudioPlayer? player,
  VoicemailGreetingRecorder? recorder,
  CallStarter? callStarter,
  Duration undoDuration = const Duration(milliseconds: 250),
}) {
  final audioPlatform = platform ?? FakeVoicemailAudioPlatform();
  final audioPlayer = player ?? FakeVoicemailAudioPlayer(audioPlatform);
  final greetingRecorder = recorder ?? FakeVoicemailGreetingRecorder();
  return [
    voicemailClockProvider.overrideWithValue(() => _fixedNow),
    voicemailDeleteUndoDurationProvider.overrideWithValue(undoDuration),
    voicemailRepositoryProvider.overrideWithValue(repo),
    voicemailAudioPlatformProvider.overrideWithValue(audioPlatform),
    voicemailPlayerProvider.overrideWithValue(audioPlayer),
    voicemailRecorderProvider.overrideWithValue(greetingRecorder),
    if (callStarter != null) callStarterProvider.overrideWithValue(callStarter),
  ];
}

Future<void> _openVoicemailTab(WidgetTester tester) async {
  await tester.tap(find.text('Voicemail').first);
  await tester.pumpAndSettle();
}

void main() {
  group('Voicemail states', () {
    testWidgets('shows loading state while mailboxes load and settles to empty', (tester) async {
      final completer = Completer<List<VoicemailBox>>();
      final repo = _DelayedVoicemailRepository(completer);
      final platform = FakeVoicemailAudioPlatform();
      final player = FakeVoicemailAudioPlayer(platform);
      final recorder = FakeVoicemailGreetingRecorder();
      addTearDown(() async {
        await player.dispose();
        await platform.dispose();
        await recorder.dispose();
        await repo.dispose();
      });

      await pumpApp(
        tester,
        includeVoicemailDefaults: false,
        overrides: _vmOverrides(repo: repo, platform: platform, player: player, recorder: recorder),
      );
      await tester.tap(find.text('Voicemail'));
      await tester.pump();
      expect(find.byType(CircularProgressIndicator), findsOneWidget);

      completer.complete(const []);
      await tester.pumpAndSettle();
      expect(find.text('No messages'), findsOneWidget);
      expect(find.byKey(const Key('voicemail_tab_badge')), findsNothing);
    });

    testWidgets('shows error state with one sentence and retries into loaded data', (tester) async {
      final repo = FakeVoicemailRepository.fernhill(now: _fixedNow)
        ..loadBoxesError = const ApiException(ApiFailure.network);
      await pumpApp(tester, includeVoicemailDefaults: false, overrides: _vmOverrides(repo: repo));
      await _openVoicemailTab(tester);

      expect(find.text('Your mailboxes could not be loaded.'), findsOneWidget);
      expect(find.text('Retry'), findsOneWidget);

      repo.loadBoxesError = null;
      await tester.tap(find.text('Retry'));
      await tester.pumpAndSettle();

      expect(find.text('Praxis Dr. Albrecht'), findsOneWidget);
      expect(find.byKey(const Key('voicemail_tab_badge')), findsOneWidget);
    });

    testWidgets('shows permission refusal state on 403', (tester) async {
      final repo = FakeVoicemailRepository.fernhill(now: _fixedNow)
        ..loadBoxesError = const ApiException(ApiFailure.refused, status: 403, code: 'forbidden');
      await pumpApp(tester, includeVoicemailDefaults: false, overrides: _vmOverrides(repo: repo));
      await _openVoicemailTab(tester);

      expect(find.text('You do not have permission to view or change this mailbox.'), findsOneWidget);
      expect(find.byIcon(NeoIcons.lock), findsOneWidget);
    });

    testWidgets('clears previous system voicemails and unread badge when refresh hits 403', (tester) async {
      final repo = FakeVoicemailRepository.fernhill(now: _fixedNow);
      final container = await pumpApp(tester, includeVoicemailDefaults: false, overrides: _vmOverrides(repo: repo));
      await _openVoicemailTab(tester);

      expect(find.text('Praxis Dr. Albrecht'), findsOneWidget);
      expect(find.byKey(const Key('voicemail_tab_badge')), findsOneWidget);

      // Simulate switching/rebuilding into a phone system that refuses voicemail access with 403.
      repo.loadBoxesError = const ApiException(ApiFailure.refused, status: 403, code: 'forbidden');
      container.invalidate(voicemailControllerProvider);
      await tester.pumpAndSettle();

      expect(find.text('Praxis Dr. Albrecht'), findsNothing);
      expect(find.byKey(const Key('voicemail_tab_badge')), findsNothing);
      expect(find.text('You do not have permission to view or change this mailbox.'), findsOneWidget);
    });
  });

  group('Mailboxes, live counts and filters', () {
    testWidgets('shows switcher for multiple mailboxes, hides it for one, and updates counts live', (tester) async {
      final singleRepo = FakeVoicemailRepository.fernhill(now: _fixedNow, singleBox: true);
      await pumpApp(tester, includeVoicemailDefaults: false, overrides: _vmOverrides(repo: singleRepo));
      await _openVoicemailTab(tester);
      expect(find.byKey(const Key('voicemail_box_switcher')), findsNothing);
      expect(find.text('2 new'), findsOneWidget);

      final multiRepo = FakeVoicemailRepository.fernhill(now: _fixedNow);
      await pumpApp(tester, includeVoicemailDefaults: false, overrides: _vmOverrides(repo: multiRepo));
      await _openVoicemailTab(tester);

      expect(find.byKey(const Key('voicemail_box_switcher')), findsOneWidget);
      // 2 new in own box + 1 new in shared Support box = 3 on tab badge.
      expect(
        find.descendant(of: find.byKey(const Key('voicemail_tab_badge')), matching: find.text('3')),
        findsOneWidget,
      );

      // Live arrival increments the tab badge and inserts the message into the list.
      multiRepo.receiveMessage(
        VoicemailEntry(
          id: 'v-live',
          boxId: 'box-200',
          callId: 'c-live',
          callerNumber: '+493023125999',
          callerName: 'Sora Lind',
          receivedAt: _fixedNow,
          duration: const Duration(seconds: 15),
          sizeBytes: 240044,
          heard: false,
          transcript: 'Quick update before noon.',
          transcriptStatus: 'done',
        ),
      );
      await tester.pumpAndSettle();
      expect(
        find.descendant(of: find.byKey(const Key('voicemail_tab_badge')), matching: find.text('4')),
        findsOneWidget,
      );
      expect(find.text('Sora Lind'), findsOneWidget);

      // Switch to shared Support mailbox; caller without name formats phone number per README.
      await tester.tap(find.byKey(const Key('voicemail_box_switcher')));
      await tester.pumpAndSettle();
      expect(find.text('1 new'), findsOneWidget);
      await tester.tap(find.byKey(const Key('voicemail_box_option_box-700')));
      await tester.pumpAndSettle();

      expect(find.text('+49 30 23125 682'), findsOneWidget);
      // Shared mailbox without voicemail.edit hides Settings button.
      expect(find.byKey(const Key('voicemail_settings_button')), findsNothing);
    });

    testWidgets('filters All, New and Heard messages', (tester) async {
      final repo = FakeVoicemailRepository.fernhill(now: _fixedNow);
      await pumpApp(tester, includeVoicemailDefaults: false, overrides: _vmOverrides(repo: repo));
      await _openVoicemailTab(tester);

      expect(find.text('Praxis Dr. Albrecht'), findsOneWidget);
      expect(find.text('Nordlicht Bäckerei'), findsOneWidget);

      await tester.tap(find.text('New'));
      await tester.pumpAndSettle();
      expect(find.text('Praxis Dr. Albrecht'), findsOneWidget);
      expect(find.text('Nordlicht Bäckerei'), findsNothing);

      await tester.tap(find.text('Heard'));
      await tester.pumpAndSettle();
      expect(find.text('Praxis Dr. Albrecht'), findsNothing);
      expect(find.text('Nordlicht Bäckerei'), findsOneWidget);
    });
  });

  group('Player, transcript and message actions', () {
    testWidgets('a computer offers the speed, and no earpiece or speaker', (tester) async {
      await tester.pumpWidget(
        ProviderScope(
          overrides: _vmOverrides(
            repo: FakeVoicemailRepository.fernhill(now: _fixedNow),
            platform: FakeVoicemailAudioPlatform(),
            player: FakeVoicemailAudioPlayer(FakeVoicemailAudioPlatform()),
          ),
          child: MaterialApp(
            theme: neoTheme(neoLight),
            localizationsDelegates: AppLocalizations.localizationsDelegates,
            supportedLocales: AppLocalizations.supportedLocales,
            home: Material(
              child: VoicemailPlayerBar(
                sourceKey: 'v1',
                fallbackDuration: const Duration(seconds: 9),
                onTogglePlay: () async {},
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('voicemail_speed_v1')), findsOneWidget);
      expect(find.byKey(const Key('voicemail_route_v1')), findsNothing);
    }, variant: TargetPlatformVariant.desktop());

    testWidgets(
      'plays message on earpiece, marks heard, toggles new, cycles speed and switches speaker and Bluetooth',
      (tester) async {
        final repo = FakeVoicemailRepository.fernhill(now: _fixedNow);
        final platform = FakeVoicemailAudioPlatform();
        final player = FakeVoicemailAudioPlayer(platform);
        final calls = _RecordingCallStarter();
        await pumpApp(
          tester,
          includeVoicemailDefaults: false,
          overrides: _vmOverrides(repo: repo, platform: platform, player: player, callStarter: calls),
        );
        await _openVoicemailTab(tester);

        // Expand first message (Praxis Dr. Albrecht, new, external).
        await tester.tap(find.byKey(const Key('voicemail_row_v1')));
        await tester.pumpAndSettle();

        // Transcript is full and selectable.
        expect(find.byKey(const Key('voicemail_transcript_v1')), findsOneWidget);
        expect(find.byType(SelectableText), findsOneWidget);
        // External caller has Call back (lime on phone) and no Chat button.
        final callBackBtn = tester.widget<NeoButton>(find.byKey(const Key('voicemail_callback_v1')));
        expect(callBackBtn.kind, NeoButtonKind.lime);
        expect(find.byKey(const Key('voicemail_chat_v1')), findsNothing);

        // Play marks message heard, updates tab badge 3 -> 2, and activates earpiece + proximity.
        await tester.tap(find.byKey(const Key('voicemail_play_msg:v1')));
        await tester.pumpAndSettle();
        expect(player.current.isPlaying, isTrue);
        expect(platform.activeRoute.kind, VoicemailAudioRouteKind.earpiece);
        expect(platform.proximityEnabled, isTrue);
        expect(
          find.descendant(of: find.byKey(const Key('voicemail_tab_badge')), matching: find.text('2')),
          findsOneWidget,
        );

        // Speed cycles 1x -> 1.5x -> 2x -> 1x.
        await tester.tap(find.byKey(const Key('voicemail_speed_msg:v1')));
        await tester.pumpAndSettle();
        expect(find.text('1.5×'), findsOneWidget);
        await tester.tap(find.byKey(const Key('voicemail_speed_msg:v1')));
        await tester.pumpAndSettle();
        expect(find.text('2×'), findsOneWidget);

        // Route toggles Earpiece -> Speaker (disabling proximity).
        await tester.tap(find.byKey(const Key('voicemail_route_msg:v1')));
        await tester.pumpAndSettle();
        expect(platform.activeRoute.kind, VoicemailAudioRouteKind.speaker);
        expect(platform.proximityEnabled, isFalse);

        // When Bluetooth connects, route button opens sheet and switches to Bluetooth.
        platform.setBluetoothConnected(true, name: 'Office headset');
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const Key('voicemail_route_msg:v1')));
        await tester.pumpAndSettle();
        expect(find.text('Audio output'), findsOneWidget);
        expect(find.text('Office headset'), findsOneWidget);
        await tester.tap(find.text('Office headset'));
        await tester.pumpAndSettle();
        expect(platform.activeRoute.kind, VoicemailAudioRouteKind.bluetooth);

        // Mark as new restores unread count 2 -> 3.
        await tester.tap(find.byKey(const Key('voicemail_toggle_heard_v1')));
        await tester.pumpAndSettle();
        expect(
          find.descendant(of: find.byKey(const Key('voicemail_tab_badge')), matching: find.text('3')),
          findsOneWidget,
        );

        // Call back starts a call through callStarterProvider.
        await tester.tap(find.byKey(const Key('voicemail_callback_v1')));
        await tester.pumpAndSettle();
        expect(calls.dialed, ['03023125234']);
      },
    );

    testWidgets('swipe actions call back and delete with undo before server commit', (tester) async {
      final repo = FakeVoicemailRepository.fernhill(now: _fixedNow);
      final calls = _RecordingCallStarter();
      await pumpApp(
        tester,
        includeVoicemailDefaults: false,
        overrides: _vmOverrides(repo: repo, callStarter: calls, undoDuration: const Duration(milliseconds: 300)),
      );
      await _openVoicemailTab(tester);

      // Swipe start-to-end triggers Call back without deleting row.
      await tester.drag(find.byKey(const Key('voicemail_row_v1')), const Offset(300, 0));
      await tester.pumpAndSettle();
      expect(calls.dialed, ['03023125234']);
      expect(find.byKey(const Key('voicemail_row_v1')), findsOneWidget);

      // Swipe end-to-start hides row and shows Undo bar; tapping Undo restores it cleanly.
      await tester.drag(find.byKey(const Key('voicemail_row_v1')), const Offset(-320, 0));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('voicemail_row_v1')), findsNothing);
      expect(find.byKey(const Key('voicemail_undo_delete')), findsOneWidget);
      expect(repo.deletedMessageIds, isEmpty);

      await tester.tap(find.byKey(const Key('voicemail_undo_delete')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('voicemail_row_v1')), findsOneWidget);
      expect(repo.deletedMessageIds, isEmpty);

      // Deleting again and waiting past the undo window commits DELETE to the server.
      await tester.drag(find.byKey(const Key('voicemail_row_v1')), const Offset(-320, 0));
      await tester.pumpAndSettle();
      await tester.pump(const Duration(milliseconds: 400));
      await tester.pumpAndSettle();
      expect(repo.deletedMessageIds, ['v1']);
    });

    testWidgets('commits pending delete once on second swipe or mailbox switch and stops playback on collapse', (
      tester,
    ) async {
      final seed = FakeVoicemailRepository.fernhill(now: _fixedNow);
      final boxes = await seed.listMyBoxes();
      final msg200 = (await seed.listMessages('box-200')).items;
      final msg700 = (await seed.listMessages('box-700')).items;
      final repo = _TrackingAudioRepository(boxes: boxes, messagesByBox: {'box-200': msg200, 'box-700': msg700});
      final platform = FakeVoicemailAudioPlatform();
      final player = FakeVoicemailAudioPlayer(platform);
      await pumpApp(
        tester,
        includeVoicemailDefaults: false,
        overrides: _vmOverrides(
          repo: repo,
          platform: platform,
          player: player,
          undoDuration: const Duration(seconds: 5),
        ),
      );
      await _openVoicemailTab(tester);

      // Expand v1, play it, verify caller download buffer was zeroed after loadBytes, then collapse row.
      await tester.tap(find.byKey(const Key('voicemail_row_v1')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('voicemail_play_msg:v1')));
      await tester.pumpAndSettle();
      expect(player.current.isPlaying, isTrue);
      expect(repo.lastDownloadedBuffer, isNotNull);
      expect(repo.lastDownloadedBuffer!.every((b) => b == 0), isTrue);

      await tester.tap(find.byKey(const Key('voicemail_row_v1')));
      await tester.pumpAndSettle();
      expect(player.current.isPlaying, isFalse);
      expect(platform.proximityEnabled, isFalse);

      // Swipe v1, then immediately swipe v2 within the 5-second undo window.
      await tester.drag(find.byKey(const Key('voicemail_row_v1')), const Offset(-320, 0));
      await tester.pumpAndSettle();
      expect(repo.deletedMessageIds, isEmpty);

      await tester.drag(find.byKey(const Key('voicemail_row_v2')), const Offset(-320, 0));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(repo.deletedMessageIds, ['v1']);
      expect(find.byKey(const Key('voicemail_undo_delete')), findsOneWidget);

      // Switching mailbox while v2's undo timer is active commits v2 once and clears the Undo bar.
      await tester.tap(find.byKey(const Key('voicemail_box_switcher')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('voicemail_box_option_box-700')));
      await tester.pumpAndSettle();
      expect(repo.deletedMessageIds, ['v1', 'v2']);
      expect(find.byKey(const Key('voicemail_undo_delete')), findsNothing);
    });

    testWidgets('forwards a message to another mailbox and opens chat with a colleague', (tester) async {
      final repo = FakeVoicemailRepository.fernhill(now: _fixedNow);
      await pumpApp(tester, includeVoicemailDefaults: false, overrides: _vmOverrides(repo: repo));
      await _openVoicemailTab(tester);

      // Expand colleague message (Jonas Weber, ext 201).
      await tester.tap(find.byKey(const Key('voicemail_row_v2')));
      await tester.pumpAndSettle();

      // Forward to Lea Brandt (box-202).
      await tester.tap(find.byKey(const Key('voicemail_forward_v2')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('voicemail_forward_target_box-202')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('voicemail_forward_confirm')));
      await tester.pumpAndSettle();
      expect(repo.forwardedMessages, [('v2', 'box-202')]);

      // Open chat with colleague Jonas Weber -> navigates to Chat tab.
      await tester.tap(find.byKey(const Key('voicemail_chat_v2')));
      await tester.pumpAndSettle();
      expect(repo.openedChats, ['chat-201']);
      expect(find.text('No conversations yet'), findsOneWidget);
    });
  });

  group('Greetings and mailbox settings', () {
    testWidgets('a greeting left before the microphone is open leaves it closed, and the next holds only its own', (
      tester,
    ) async {
      final repo = FakeVoicemailRepository.fernhill(now: _fixedNow);
      final mic = _SlowMicrophone();
      await pumpApp(
        tester,
        includeVoicemailDefaults: false,
        overrides: _vmOverrides(repo: repo, recorder: RecordVoicemailGreetingRecorder(mic)),
      );
      await _openVoicemailTab(tester);
      await tester.tap(find.byKey(const Key('voicemail_greetings_button')));
      await tester.pumpAndSettle();
      final record = find.byKey(const Key('voicemail_greeting_record_temporary'));
      await tester.ensureVisible(record);
      await tester.pumpAndSettle();

      Future<void> pressRecord() async {
        await tester.tap(record);
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const Key('voicemail_record_start')));
        await tester.pump();
      }

      await pressRecord();
      expect(mic.opening, hasLength(1));
      await tester.tap(find.text('Cancel'));
      await tester.pumpAndSettle();
      mic.opening.single.complete();
      await tester.pump();
      mic.open?.add(Uint8List(3200));
      // A subscription's cancel ends outside the test's own clock
      await tester.runAsync(pumpEventQueue);
      await tester.pumpAndSettle();
      expect(mic.open, isNull, reason: 'the microphone is open with no sheet');

      await pressRecord();
      expect(mic.opening, hasLength(2));
      mic.opening.last.complete();
      await tester.pump();
      mic.open!.add(Uint8List(640));
      await tester.pump(const Duration(milliseconds: 500));
      await tester.tap(find.byKey(const Key('voicemail_record_stop')));
      await tester.runAsync(pumpEventQueue);
      await tester.pumpAndSettle();
      expect(mic.open, isNull);
      await tester.tap(find.byKey(const Key('voicemail_record_save')));
      await tester.pumpAndSettle();
      expect(repo.uploadedGreetings.single.$3, 44 + 640);
    });

    testWidgets(
      'shows active greeting, handles mic denial, records with level meter, previews, uploads and switches temporary greeting on',
      (tester) async {
        final repo = FakeVoicemailRepository.fernhill(now: _fixedNow);
        final recorder = FakeVoicemailGreetingRecorder(permission: GreetingMicPermission.denied);
        await pumpApp(
          tester,
          includeVoicemailDefaults: false,
          overrides: _vmOverrides(repo: repo, recorder: recorder),
        );
        await _openVoicemailTab(tester);

        await tester.tap(find.byKey(const Key('voicemail_greetings_button')));
        await tester.pumpAndSettle();

        // Active greeting starts as Not available.
        expect(
          find.descendant(
            of: find.byKey(const Key('voicemail_active_greeting_summary')),
            matching: find.text('Not available'),
          ),
          findsOneWidget,
        );

        // Open recorder for Temporary greeting ("For a while") while mic is denied.
        await tester.ensureVisible(find.byKey(const Key('voicemail_greeting_record_temporary')));
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const Key('voicemail_greeting_record_temporary')));
        await tester.pumpAndSettle();
        expect(find.byKey(const Key('voicemail_mic_denied')), findsOneWidget);
        expect(find.text('Allow the microphone'), findsOneWidget);

        // Grant permission and retry -> Ready -> Record -> live level meter -> Stop -> Preview -> Save.
        recorder.permission = GreetingMicPermission.granted;
        await tester.tap(find.byKey(const Key('voicemail_mic_retry')));
        await tester.pumpAndSettle();

        await tester.tap(find.byKey(const Key('voicemail_record_start')));
        await tester.pumpAndSettle();
        expect(find.byKey(const Key('voicemail_recording_active')), findsOneWidget);
        expect(find.byKey(const Key('voicemail_level_meter')), findsOneWidget);
        recorder.emitLevel(0.85);
        await tester.pump(const Duration(milliseconds: 120));

        await tester.tap(find.byKey(const Key('voicemail_record_stop')));
        await tester.pumpAndSettle();
        expect(recorder.stopCount, 1);
        expect(find.byKey(const Key('voicemail_recording_preview')), findsOneWidget);

        // Listen before saving.
        await tester.tap(find.byKey(const Key('voicemail_play_voicemail_greeting_preview')));
        await tester.pumpAndSettle();

        // Upload WAV greeting.
        await tester.tap(find.byKey(const Key('voicemail_record_save')));
        await tester.pumpAndSettle();
        expect(repo.uploadedGreetings, hasLength(1));
        expect(repo.uploadedGreetings.single.$2, VoicemailGreetingKind.temporary);
        expect(repo.uploadedGreetings.single.$3, greaterThan(44));
        expect(
          find.descendant(
            of: find.byKey(const Key('voicemail_greeting_slot_temporary')),
            matching: find.textContaining('Recorded, '),
          ),
          findsOneWidget,
        );

        // Switch temporary greeting ON and confirm active greeting updates to "For a while".
        final greetingsScroll = find
            .descendant(of: find.byType(VoicemailGreetingsScreen), matching: find.byType(Scrollable))
            .first;
        await tester.scrollUntilVisible(
          find.byKey(const Key('voicemail_temporary_toggle')),
          -250,
          scrollable: greetingsScroll,
        );
        await tester.ensureVisible(find.byKey(const Key('voicemail_temporary_toggle')));
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const Key('voicemail_temporary_toggle')));
        await tester.pumpAndSettle();
        await tester.scrollUntilVisible(
          find.byKey(const Key('voicemail_active_greeting_summary')),
          -250,
          scrollable: greetingsScroll,
        );
        expect(
          find.descendant(
            of: find.byKey(const Key('voicemail_active_greeting_summary')),
            matching: find.text('For a while'),
          ),
          findsOneWidget,
        );

        // Delete the temporary greeting and verify it switches back to Not available.
        await tester.scrollUntilVisible(
          find.byKey(const Key('voicemail_greeting_delete_temporary')),
          250,
          scrollable: greetingsScroll,
        );
        await tester.ensureVisible(find.byKey(const Key('voicemail_greeting_delete_temporary')));
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const Key('voicemail_greeting_delete_temporary')));
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const Key('voicemail_confirm_delete_greeting_temporary')));
        await tester.pumpAndSettle();
        await tester.scrollUntilVisible(
          find.byKey(const Key('voicemail_active_greeting_summary')),
          -250,
          scrollable: greetingsScroll,
        );
        expect(
          find.descendant(
            of: find.byKey(const Key('voicemail_active_greeting_summary')),
            matching: find.text('Not available'),
          ),
          findsOneWidget,
        );
      },
    );

    testWidgets('shared mailbox without edit permission shows read-only greetings', (tester) async {
      final repo = FakeVoicemailRepository.fernhill(now: _fixedNow);
      await pumpApp(tester, includeVoicemailDefaults: false, overrides: _vmOverrides(repo: repo));
      await _openVoicemailTab(tester);

      await tester.tap(find.byKey(const Key('voicemail_box_switcher')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('voicemail_box_option_box-700')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('voicemail_settings_button')), findsNothing);

      await tester.tap(find.byKey(const Key('voicemail_greetings_button')));
      await tester.pumpAndSettle();
      expect(find.text('You can view this page but not change it.'), findsOneWidget);
      expect(find.byKey(const Key('voicemail_greeting_record_unavailable')), findsNothing);
      expect(find.byKey(const Key('voicemail_greeting_delete_unavailable')), findsNothing);
      expect(find.byKey(const Key('voicemail_greeting_listen_unavailable')), findsOneWidget);
    });

    testWidgets('validates and saves mailbox settings, PIN and lockout unlock', (tester) async {
      final baseRepo = FakeVoicemailRepository.fernhill(now: _fixedNow, singleBox: true);
      final lockedBox = (await baseRepo.listMyBoxes()).single.copyWith(
        lockedUntil: _fixedNow.add(const Duration(minutes: 20)),
      );
      final repo = FakeVoicemailRepository(boxes: [lockedBox]);
      await pumpApp(tester, includeVoicemailDefaults: false, overrides: _vmOverrides(repo: repo));
      await _openVoicemailTab(tester);

      await tester.tap(find.byKey(const Key('voicemail_settings_button')));
      await tester.pumpAndSettle();

      // Unlock lockout.
      await tester.ensureVisible(find.byKey(const Key('voicemail_unlock_button')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('voicemail_unlock_button')));
      await tester.pumpAndSettle();
      expect(find.text('The lockout ended.'), findsOneWidget);

      // PIN sheet validation + save.
      await tester.ensureVisible(find.byKey(const Key('voicemail_setting_pin')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('voicemail_setting_pin')));
      await tester.pumpAndSettle();
      await tester.enterText(find.byKey(const Key('voicemail_pin_new_field')), '12');
      await tester.tap(find.byKey(const Key('voicemail_pin_save_button')));
      await tester.pumpAndSettle();
      expect(find.text('Enter 4 to 12 digits.'), findsOneWidget);

      await tester.enterText(find.byKey(const Key('voicemail_pin_new_field')), '7391');
      await tester.enterText(find.byKey(const Key('voicemail_pin_again_field')), '7392');
      await tester.tap(find.byKey(const Key('voicemail_pin_save_button')));
      await tester.pumpAndSettle();
      expect(find.text('The two PINs are not the same.'), findsOneWidget);

      await tester.enterText(find.byKey(const Key('voicemail_pin_again_field')), '7391');
      await tester.tap(find.byKey(const Key('voicemail_pin_save_button')));
      await tester.pumpAndSettle();
      expect(repo.savedPins, [('box-200', '7391')]);

      final settingsScroll = find
          .descendant(of: find.byType(VoicemailBoxSettingsScreen), matching: find.byType(Scrollable))
          .first;

      // Mail delivery + address validation + save.
      await tester.scrollUntilVisible(
        find.byKey(const Key('voicemail_setting_delivery')),
        -250,
        scrollable: settingsScroll,
      );
      await tester.tap(find.byKey(const Key('voicemail_setting_delivery')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('voicemail_delivery_attach')));
      await tester.pumpAndSettle();

      await tester.scrollUntilVisible(
        find.byKey(const Key('voicemail_setting_mail')),
        -200,
        scrollable: settingsScroll,
      );
      await tester.enterText(find.byKey(const Key('voicemail_setting_mail')), 'not-an-email');
      await tester.scrollUntilVisible(
        find.byKey(const Key('voicemail_settings_save')),
        250,
        scrollable: settingsScroll,
      );
      await tester.ensureVisible(find.byKey(const Key('voicemail_settings_save')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('voicemail_settings_save')));
      await tester.pumpAndSettle();
      expect(find.text('Enter a valid mail address or leave it empty.'), findsOneWidget);

      await tester.scrollUntilVisible(
        find.byKey(const Key('voicemail_setting_mail')),
        -250,
        scrollable: settingsScroll,
      );
      await tester.ensureVisible(find.byKey(const Key('voicemail_setting_mail')));
      await tester.pumpAndSettle();
      await tester.enterText(find.byKey(const Key('voicemail_setting_mail')), 'clara@fernhill.example');
      await tester.scrollUntilVisible(
        find.byKey(const Key('voicemail_settings_save')),
        250,
        scrollable: settingsScroll,
      );
      await tester.ensureVisible(find.byKey(const Key('voicemail_settings_save')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('voicemail_settings_save')));
      await tester.pumpAndSettle();
      expect(find.text('Mailbox settings saved.'), findsOneWidget);
      final updatedBox = (await repo.listMyBoxes()).single;
      expect(updatedBox.delivery, VoicemailDelivery.attach);
      expect(updatedBox.mailAddress, 'clara@fernhill.example');
    });

    testWidgets('a save on settings someone changed meanwhile shows what holds and does not overwrite it (#2440)', (
      tester,
    ) async {
      final repo = FakeVoicemailRepository.fernhill(now: _fixedNow, singleBox: true);
      await pumpApp(tester, includeVoicemailDefaults: false, overrides: _vmOverrides(repo: repo));
      await _openVoicemailTab(tester);
      await tester.tap(find.byKey(const Key('voicemail_settings_button')));
      await tester.pumpAndSettle();
      final boxId = (await repo.listMyBoxes()).single.id;
      // An admin turns off the caller's number on the box meanwhile
      await repo.updateBox(boxId, const VoicemailBoxPatch(playCallerId: false));

      final settingsScroll = find
          .descendant(of: find.byType(VoicemailBoxSettingsScreen), matching: find.byType(Scrollable))
          .first;
      Future<void> tapSetting(String key) async {
        await tester.scrollUntilVisible(find.byKey(Key(key)), 200, scrollable: settingsScroll);
        await tester.ensureVisible(find.byKey(Key(key)));
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(Key(key)));
        await tester.pumpAndSettle();
      }

      await tapSetting('voicemail_setting_play_time');
      await tapSetting('voicemail_settings_save');
      expect(
        find.text(
          'The mailbox settings were changed meanwhile. The screen now shows what holds; make your change again.',
        ),
        findsOneWidget,
      );
      var box = (await repo.listMyBoxes()).single;
      expect(box.playCallerId, isFalse);
      expect(box.playReceivedAt, isTrue);

      // Made again on what holds now, the change goes through and keeps theirs
      await tapSetting('voicemail_setting_play_time');
      await tapSetting('voicemail_settings_save');
      expect(find.text('Mailbox settings saved.'), findsOneWidget);
      box = (await repo.listMyBoxes()).single;
      expect(box.playCallerId, isFalse);
      expect(box.playReceivedAt, isFalse);
    });
  });

  group('Tablet, large text, RTL and semantics', () {
    testWidgets('tablet landscape shows two columns, tab unread count, and a filled Call back button', (tester) async {
      final repo = FakeVoicemailRepository.fernhill(now: _fixedNow);
      await pumpApp(
        tester,
        size: const Size(1180, 820),
        pixelRatio: 1,
        includeVoicemailDefaults: false,
        overrides: _vmOverrides(repo: repo),
      );
      expect(
        find.descendant(of: find.byKey(const Key('voicemail_tab_badge')), matching: find.text('3')),
        findsOneWidget,
      );
      await tester.tap(find.text('Voicemail'));
      await tester.pumpAndSettle();

      // List and detail pane are visible at the same time.
      expect(find.byKey(const Key('voicemail_row_v1')), findsOneWidget);
      expect(find.byKey(const Key('voicemail_transcript_v1')), findsOneWidget);
      // On tablet the dial pad already holds the one lime fill; Call back is filled without a frame.
      final callBack = tester.widget<NeoButton>(find.byKey(const Key('voicemail_callback_v1')));
      expect(callBack.kind, NeoButtonKind.fill);
      expect(tester.takeException(), isNull);
    });

    testWidgets('fits small phone, landscape, tablet portrait, 200 % text and Arabic RTL without overflow', (
      tester,
    ) async {
      final cases = [
        (const Size(320, 568), 1.0, const Locale('en')),
        (const Size(844, 390), 1.0, const Locale('en')),
        (const Size(820, 1180), 1.0, const Locale('en')),
        (const Size(390, 844), 2.0, const Locale('en')),
        (const Size(390, 844), 1.0, const Locale('ar')),
      ];

      for (final (size, scale, locale) in cases) {
        final repo = FakeVoicemailRepository.fernhill(now: _fixedNow);
        await pumpApp(
          tester,
          size: size,
          pixelRatio: 1,
          textScale: scale,
          locale: locale,
          includeVoicemailDefaults: false,
          overrides: _vmOverrides(repo: repo),
        );
        final tabText = locale.languageCode == 'ar' ? 'البريد الصوتي' : 'Voicemail';
        await tester.tap(find.text(tabText).first);
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const Key('voicemail_row_v1')));
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull, reason: 'list failed at $size scale=$scale locale=$locale');

        await tester.tap(find.byKey(const Key('voicemail_greetings_button')));
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull, reason: 'greetings failed at $size scale=$scale locale=$locale');

        final backIcon = locale.languageCode == 'ar' ? Icons.arrow_forward : NeoIcons.back;
        await tester.tap(find.byIcon(backIcon));
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const Key('voicemail_settings_button')));
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull, reason: 'settings failed at $size scale=$scale locale=$locale');
      }
    });

    testWidgets('exposes screen reader labels for player controls and unread badge', (tester) async {
      final semantics = tester.ensureSemantics();
      try {
        final repo = FakeVoicemailRepository.fernhill(now: _fixedNow);
        await pumpApp(tester, includeVoicemailDefaults: false, overrides: _vmOverrides(repo: repo));
        await _openVoicemailTab(tester);
        await tester.tap(find.byKey(const Key('voicemail_row_v1')));
        await tester.pumpAndSettle();

        expect(find.bySemanticsLabel('Voicemail, 3 new'), findsOneWidget);
        expect(find.bySemanticsLabel('Play'), findsOneWidget);
        expect(find.bySemanticsLabel('Playback speed: 1×'), findsOneWidget);
        expect(find.bySemanticsLabel('Audio output: Earpiece'), findsOneWidget);
        expect(find.bySemanticsLabel('Greetings'), findsOneWidget);
        expect(find.bySemanticsLabel('Settings'), findsWidgets);
      } finally {
        semantics.dispose();
      }
    });
  });
}
