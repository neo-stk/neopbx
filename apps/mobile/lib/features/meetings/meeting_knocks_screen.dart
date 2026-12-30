import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' hide Provider;
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../chat/chat_providers.dart';
import 'meeting_knocks.dart';

/// Who waits to be let into the person's meetings, with the same answers as
/// the console's notice: let in, turn away, and join, which opens the meeting
/// in the browser.
class MeetingKnocksScreen extends ConsumerStatefulWidget {
  const MeetingKnocksScreen({super.key});

  @override
  ConsumerState<MeetingKnocksScreen> createState() => _MeetingKnocksScreenState();
}

class _MeetingKnocksScreenState extends ConsumerState<MeetingKnocksScreen> {
  /// A browser that broke off says nothing: the list is read again.
  static const _refresh = Duration(seconds: 30);

  late final MeetingKnocks _knocks = ref.read(meetingKnocksProvider.notifier);
  late final String _system = ref.read(activeSystemProvider)?.id ?? '';

  /// The meetings the page showed: they keep Join once nobody waits.
  final _meetings = <String, MeetingKnock>{};
  Timer? _again;
  bool _loaded = false;
  String _busy = '';
  String? _error;

  @override
  void initState() {
    super.initState();
    _knocks.pageOpened(_system);
    unawaited(_load());
    _again = Timer.periodic(_refresh, (_) => unawaited(_load()));
  }

  @override
  void dispose() {
    _again?.cancel();
    _knocks.pageClosed();
    super.dispose();
  }

  Future<void> _load() => _try(() => _knocks.look(_system));

  Future<void> _answer(MeetingKnock meeting, MeetingKnockWaitingItem who, {required bool admit}) async {
    setState(() => _busy = who.id);
    await _try(() => _knocks.answer(_system, meeting, who.id, admit: admit));
    if (mounted) setState(() => _busy = '');
  }

  Future<void> _join(MeetingKnock meeting) async {
    final address = ref.read(activeSystemProvider)?.address;
    final opened =
        address != null &&
        await ref.read(chatPlatformProvider).openUrl(address.resolve('/meet/${Uri.encodeComponent(meeting.link)}'));
    if (!opened && mounted) setState(() => _error = context.l10n.knockFailed);
  }

  Future<void> _try(Future<void> Function() what) async {
    String? error;
    try {
      await what();
    } on ApiException catch (e) {
      if (!mounted) return;
      error = e.message.isNotEmpty
          ? e.message
          : (e.failure == ApiFailure.network ? context.l10n.errorNetwork : context.l10n.knockFailed);
    }
    if (!mounted) return;
    setState(() {
      _loaded = true;
      _error = error;
    });
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final now = ref.watch(meetingKnocksProvider);
    _meetings.addAll(now);
    return Scaffold(
      backgroundColor: c.bg,
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 640),
            child: ListView(
              padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s5, NeoSpace.s6),
              children: [
                PageBar(backLabel: l10n.commonBack, onBack: () => context.canPop() ? context.pop() : context.go('/')),
                PageTitle(l10n.knockTitle),
                const SizedBox(height: NeoSpace.s4),
                if (_error case final error?) ...[
                  NoticeBox(icon: NeoIcons.problem, text: error),
                  const SizedBox(height: NeoSpace.s3),
                ],
                for (final meeting in _meetings.values) ...[
                  Row(
                    children: [
                      Expanded(
                        child: Text(
                          knockMeetingTitle(l10n, meeting),
                          style: NeoText.rowTitle.copyWith(color: c.ink, fontWeight: FontWeight.w600),
                        ),
                      ),
                      const SizedBox(width: NeoSpace.s3),
                      NeoButton(
                        key: ValueKey('knock-join-${meeting.meetingId}'),
                        label: l10n.knockJoin,
                        kind: NeoButtonKind.fill,
                        onPressed: () => unawaited(_join(meeting)),
                      ),
                    ],
                  ),
                  const SizedBox(height: NeoSpace.s2),
                  const Hairline(),
                  for (final who in now[meeting.meetingId]?.waiting ?? const <MeetingKnockWaitingItem>[])
                    _Waiting(
                      who: who,
                      busy: _busy.isNotEmpty,
                      onAnswer: ({required admit}) => unawaited(_answer(meeting, who, admit: admit)),
                    ),
                  if (now[meeting.meetingId] case final m? when m.count > m.waiting.length)
                    _Note(l10n.knockMore('${m.count - m.waiting.length}')),
                  if (!now.containsKey(meeting.meetingId)) _Note(l10n.knockNone),
                  const SizedBox(height: NeoSpace.s5),
                ],
                if (_meetings.isEmpty && _loaded && _error == null) _Note(l10n.knockNone),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _Note extends StatelessWidget {
  const _Note(this.text);

  final String text;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.symmetric(vertical: NeoSpace.s4),
    child: Text(text, style: NeoText.body.copyWith(color: context.neo.ink2)),
  );
}

class _Waiting extends StatelessWidget {
  const _Waiting({required this.who, required this.busy, required this.onAnswer});

  final MeetingKnockWaitingItem who;
  final bool busy;
  final void Function({required bool admit}) onAnswer;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: NeoSpace.s4),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              if (who.via == 'phone') ...[
                Icon(NeoIcons.call, size: 20, color: c.ink2),
                const SizedBox(width: NeoSpace.s2),
              ],
              Expanded(
                child: Text(who.name, style: NeoText.rowTitle.copyWith(color: c.ink)),
              ),
            ],
          ),
          const SizedBox(height: NeoSpace.s3),
          Row(
            children: [
              Expanded(
                child: NeoButton(
                  key: ValueKey('knock-deny-${who.id}'),
                  label: l10n.knockDeny,
                  kind: NeoButtonKind.fill,
                  height: 48,
                  expand: true,
                  onPressed: busy ? null : () => onAnswer(admit: false),
                ),
              ),
              const SizedBox(width: NeoSpace.s3),
              Expanded(
                child: NeoButton(
                  key: ValueKey('knock-admit-${who.id}'),
                  label: l10n.knockAdmit,
                  kind: NeoButtonKind.primary,
                  height: 48,
                  expand: true,
                  onPressed: busy ? null : () => onAnswer(admit: true),
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }
}
