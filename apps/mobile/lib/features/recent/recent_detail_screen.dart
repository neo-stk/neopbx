import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart' as intl;
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/platform/desktop_platform.dart';
import '../../core/platform/device_contacts.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../calls/call_providers.dart';
import '../dialpad/dial_controller.dart';
import '../dialpad/number_format.dart';
import '../shell/home_shell.dart';
import 'recent_models.dart';
import 'recent_providers.dart';
import 'widgets/recording_player.dart';

/// Detail route for one recent call (`/recent/:id`), shown inside the shell's
/// Recent branch so the phone tab bar and tablet dial pad stay in place.
class RecentDetailScreen extends ConsumerWidget {
  const RecentDetailScreen({required this.callId, super.key});

  final String callId;

  @override
  Widget build(BuildContext context, WidgetRef ref) => ColoredBox(
    color: context.neo.bg,
    child: RecentDetailView(callId: callId, embedded: false, onBack: () => context.pop()),
  );
}

/// Detail body for one recent call, used both on its own route (phone and
/// narrow panes) and beside the list on wide tablet panes.
class RecentDetailView extends ConsumerStatefulWidget {
  const RecentDetailView({required this.callId, required this.embedded, super.key, this.onBack, this.onClose});

  final String callId;
  final bool embedded;
  final VoidCallback? onBack;
  final VoidCallback? onClose;

  @override
  ConsumerState<RecentDetailView> createState() => _RecentDetailViewState();
}

class _RecentDetailViewState extends ConsumerState<RecentDetailView> {
  final Map<String, RecordingTranscript> _transcriptOverrides = {};
  final Map<String, String> _forbiddenTranscriptMessages = {};
  final Set<String> _transcribingIds = {};
  String? _notice;

  @override
  void didUpdateWidget(covariant RecentDetailView oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.callId != widget.callId) {
      _notice = null;
      _transcriptOverrides.clear();
      _forbiddenTranscriptMessages.clear();
      _transcribingIds.clear();
    }
  }

  Future<void> _seekRecording(CallRecordingItem rec, Duration position) async {
    final player = ref.read(recordingAudioPlayerProvider);
    if (player.state.recordingId != rec.id) {
      try {
        final data = await ref.read(recentRepositoryProvider).fetchRecordingAudio(rec.id);
        await player.load(rec.id, data.bytes, knownDuration: rec.duration);
      } on ApiException catch (e) {
        if (mounted && e.status == 403) {
          setState(
            () => _notice = e.message.trim().isNotEmpty ? e.message.trim() : context.l10n.recentRecordingForbidden,
          );
        }
        return;
      } on Object {
        return;
      }
    }
    await player.seek(position);
    await player.play();
  }

  Future<void> _copyNumber(String number) async {
    final formatted = formatNumber(number);
    await Clipboard.setData(ClipboardData(text: formatted));
    if (!mounted) return;
    setState(() => _notice = context.l10n.commonCopied);
  }

  Future<void> _addToContacts(RecentCallItem call) async {
    final l10n = context.l10n;
    final contacts = ref.read(deviceContactsProvider);
    final displayName = call.name.isNotEmpty ? call.name : formatNumber(call.callbackNumber);
    final outcome = await contacts.addContact(name: displayName, number: call.callbackNumber);
    if (!mounted) return;
    switch (outcome) {
      case AddContactResult.saved:
        invalidateDialContacts(ref);
        setState(() => _notice = l10n.recentSavedContact);
      case AddContactResult.denied:
        setState(() => _notice = l10n.recentContactsDenied);
      case AddContactResult.cancelled:
      case AddContactResult.unavailable:
        break;
    }
  }

  Future<void> _transcribe(String recordingId) async {
    if (_transcribingIds.contains(recordingId)) return;
    setState(() => _transcribingIds.add(recordingId));
    try {
      final result = await ref.read(recentRepositoryProvider).requestTranscription(recordingId);
      if (!mounted) return;
      setState(() {
        _transcriptOverrides[recordingId] = result;
        _transcribingIds.remove(recordingId);
      });
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
        _transcribingIds.remove(recordingId);
        if (e.status == 403) {
          _forbiddenTranscriptMessages[recordingId] = e.message.trim();
        } else {
          _transcriptOverrides[recordingId] = const RecordingTranscript(state: 'failed');
        }
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _transcriptOverrides[recordingId] = const RecordingTranscript(state: 'failed');
        _transcribingIds.remove(recordingId);
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final detailAsync = ref.watch(recentDetailProvider(widget.callId));
    final now = ref.watch(recentNowProvider)();

    return detailAsync.when(
      loading: () => Column(
        children: [
          _HeaderBar(embedded: widget.embedded, onBack: widget.onBack, onClose: widget.onClose),
          const Expanded(child: Center(child: CircularProgressIndicator(strokeWidth: 2))),
        ],
      ),
      error: (err, _) {
        final forbidden = err is ApiException && err.status == 403;
        final detail = err is ApiException && err.message.trim().isNotEmpty ? err.message.trim() : null;
        return Column(
          children: [
            _HeaderBar(embedded: widget.embedded, onBack: widget.onBack, onClose: widget.onClose),
            Expanded(
              child: SingleChildScrollView(
                padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s5),
                child: EmptyState(
                  icon: forbidden ? NeoIcons.lock : NeoIcons.problem,
                  title: l10n.recentDetailFailed,
                  text: forbidden ? (detail ?? '') : (detail ?? l10n.signInErrorUnknown),
                  action: forbidden
                      ? null
                      : NeoButton(
                          label: l10n.commonRetry,
                          onPressed: () => ref.invalidate(recentDetailProvider(widget.callId)),
                        ),
                ),
              ),
            ),
          ],
        );
      },
      data: (detail) => _buildContent(context, detail, now),
    );
  }

  Widget _buildContent(BuildContext context, RecentCallDetail detail, DateTime now) {
    final c = context.neo;
    final l10n = context.l10n;
    final tablet = NeoLayout.of(context).isTablet;
    final call = detail.call;
    final formattedNumber = call.number.isEmpty ? '' : formatNumber(call.number);
    final title = call.helpLine
        ? l10n.recentHelpLine
        : call.name.isNotEmpty
        ? call.name
        : (formattedNumber.isNotEmpty ? formattedNumber : l10n.recentHiddenNumber);
    final subtitle = call.name.isNotEmpty && formattedNumber.isNotEmpty
        ? Text(formattedNumber, textDirection: TextDirection.ltr)
        : (call.anonymous ? Text(l10n.recentHiddenNumber) : null);

    return ListView(
      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s5, NeoSpace.s7),
      children: [
        _HeaderBar(embedded: widget.embedded, onBack: widget.onBack, onClose: widget.onClose),
        PageTitle(title, subtitle: subtitle),
        const SizedBox(height: NeoSpace.s4),
        Wrap(
          spacing: NeoSpace.s2,
          runSpacing: NeoSpace.s2,
          children: [
            NeoButton(
              label: l10n.recentCallBack,
              icon: NeoIcons.call,
              // On a tablet the dial pad beside this column already holds the one lime button.
              kind: tablet ? NeoButtonKind.text : NeoButtonKind.lime,
              onPressed: call.canCallBack
                  ? () => unawaited(ref.read(callStarterProvider).call(call.callbackNumber))
                  : null,
            ),
            NeoButton(label: l10n.teamChatAction, icon: NeoIcons.chat, onPressed: () => context.go(HomeTab.chat.path)),
          ],
        ),
        const SizedBox(height: NeoSpace.s5),
        const Hairline(),
        _FactRow(label: l10n.recentFactCall, value: Text(_kindText(l10n, call))),
        if (call.queueName.isNotEmpty) _FactRow(label: l10n.recentFactQueue, value: Text(call.queueName)),
        if (call.lineName.isNotEmpty && call.lineName != call.queueName)
          _FactRow(
            label: l10n.recentFactLine,
            value: Text(call.lineName, textDirection: TextDirection.ltr),
          ),
        _FactRow(label: l10n.recentFactWhen, value: Text(_formatWhen(context, call.startedAt, now))),
        if (call.talkDuration > Duration.zero)
          _FactRow(
            label: l10n.recentFactLength,
            value: Text(_formatDuration(call.talkDuration), textDirection: TextDirection.ltr),
          ),
        if (call.deviceName.isNotEmpty) _FactRow(label: l10n.recentFactDevice, value: Text(call.deviceName)),
        if (detail.quality != null && detail.quality!.isWeak)
          _FactRow(
            label: l10n.recentFactQuality,
            value: _QualityValue(quality: detail.quality!),
          ),
        const SizedBox(height: NeoSpace.s4),
        const Hairline(),
        if (call.canCallBack) ...[
          LineRow(
            icon: NeoIcons.copy,
            label: l10n.recentCopyNumber,
            opens: false,
            onPressed: () => unawaited(_copyNumber(call.callbackNumber)),
          ),
          // A computer has no address book the app writes to (#1194).
          if (!isDesktopPlatform)
            LineRow(
              icon: NeoIcons.addPerson,
              label: l10n.recentAddContact,
              onPressed: () => unawaited(_addToContacts(call)),
            ),
        ],
        if (_notice != null) ...[const SizedBox(height: NeoSpace.s3), NoticeBox(text: _notice!)],
        if (detail.recordingsForbidden) ...[
          GroupLabel(l10n.recentRecordingTitle),
          NoticeBox(icon: NeoIcons.lock, text: l10n.recentRecordingForbidden),
        ],
        for (final rec in detail.recordings) ...[
          GroupLabel(l10n.recentRecordingTitle),
          if (rec.state == 'recording' || rec.state == 'processing')
            NoticeBox(text: l10n.recentRecordingProcessing)
          else if (rec.state == 'failed')
            NoticeBox(icon: NeoIcons.problem, text: l10n.recentPlayerFailed)
          else ...[
            RecordingPlayerCard(recording: rec),
            if (!rec.transcriptForbidden) _buildTranscript(context, rec, c),
          ],
        ],
      ],
    );
  }

  Widget _buildTranscript(BuildContext context, CallRecordingItem rec, NeoColors c) {
    final l10n = context.l10n;
    final forbiddenMsg = _forbiddenTranscriptMessages[rec.id];
    if (forbiddenMsg != null) {
      return Padding(
        padding: const EdgeInsets.only(top: NeoSpace.s3),
        child: NoticeBox(
          icon: NeoIcons.lock,
          text: forbiddenMsg.isNotEmpty ? forbiddenMsg : l10n.recentRecordingForbidden,
        ),
      );
    }
    final transcript = _transcriptOverrides[rec.id] ?? rec.transcript;
    if (transcript == null) return const SizedBox.shrink();

    final busy = _transcribingIds.contains(rec.id);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (transcript.summaryState == 'done' && transcript.summary.trim().isNotEmpty) ...[
          GroupLabel(l10n.recentSummaryTitle),
          Padding(
            padding: const EdgeInsets.only(bottom: NeoSpace.s2),
            child: Text(transcript.summary.trim(), style: NeoText.body.copyWith(color: c.ink)),
          ),
        ],
        GroupLabel(l10n.recentTranscriptTitle),
        const Hairline(),
        const SizedBox(height: NeoSpace.s2),
        if (transcript.state == 'pending' || busy)
          Text(l10n.recentTranscriptPending, style: NeoText.body.copyWith(color: c.ink2))
        else if (transcript.state == 'silent')
          Text(l10n.recentTranscriptSilent, style: NeoText.body.copyWith(color: c.ink2))
        else if (transcript.state == 'done' && transcript.turns.isNotEmpty)
          Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              for (final turn in transcript.turns)
                NeoPressable(
                  onPressed: () => unawaited(_seekRecording(rec, Duration(milliseconds: turn.startMs))),
                  semanticLabel:
                      '${turn.speakerName.isNotEmpty ? turn.speakerName : l10n.recentSpeakerChannel('${turn.channel + 1}')}, '
                      '${_formatDuration(Duration(milliseconds: turn.startMs))}, ${turn.text}',
                  builder: (context, state) => Container(
                    constraints: const BoxConstraints(minHeight: NeoSize.touch),
                    padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2, horizontal: NeoSpace.s1),
                    decoration: BoxDecoration(
                      color: state.pressed ? c.pressed : null,
                      border: Border(bottom: BorderSide(color: c.line)),
                    ),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Row(
                          children: [
                            Expanded(
                              child: Text(
                                turn.speakerName.isNotEmpty
                                    ? turn.speakerName
                                    : l10n.recentSpeakerChannel('${turn.channel + 1}'),
                                style: NeoText.caption.copyWith(color: c.ink2, fontWeight: FontWeight.w500),
                              ),
                            ),
                            const SizedBox(width: NeoSpace.s2),
                            Text(
                              _formatDuration(Duration(milliseconds: turn.startMs)),
                              textDirection: TextDirection.ltr,
                              style: NeoText.caption.copyWith(color: c.ink2),
                            ),
                          ],
                        ),
                        const SizedBox(height: 2),
                        Text(turn.text, style: NeoText.body.copyWith(color: c.ink)),
                      ],
                    ),
                  ),
                ),
            ],
          )
        else if (transcript.state == 'done' && transcript.text.trim().isNotEmpty)
          Text(transcript.text.trim(), style: NeoText.body.copyWith(color: c.ink))
        else
          Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                transcript.state == 'failed' ? l10n.recentTranscriptLoadFailed : l10n.recentTranscriptNone,
                style: NeoText.body.copyWith(color: c.ink2),
              ),
              const SizedBox(height: NeoSpace.s2),
              NeoButton(label: l10n.recentTranscribe, onPressed: () => unawaited(_transcribe(rec.id))),
            ],
          ),
      ],
    );
  }

  static String _kindText(AppLocalizations l10n, RecentCallItem call) {
    if (call.missedAsFax) return l10n.recentMissedAsFax;
    if (call.fax) return l10n.tabsFax;
    final base = switch (call.kind) {
      RecentCallKind.missed => l10n.recentMissed,
      RecentCallKind.incoming => l10n.recentIncoming,
      RecentCallKind.outgoing => l10n.recentOutgoing,
    };
    return call.elsewhere ? '$base, ${l10n.recentElsewhere}' : base;
  }

  static String _formatWhen(BuildContext context, DateTime at, DateTime now) {
    final l10n = context.l10n;
    final tag = Localizations.localeOf(context).toLanguageTag();
    final time = intl.DateFormat.Hm(tag).format(at);
    final day = DateTime(at.year, at.month, at.day);
    final today = DateTime(now.year, now.month, now.day);
    final yesterday = DateTime(now.year, now.month, now.day - 1);
    if (day == today) return '${l10n.commonToday}, $time';
    if (day == yesterday) return '${l10n.commonYesterday}, $time';
    final date = intl.DateFormat.yMMMd(tag).format(at);
    return '$date, $time';
  }

  static String _formatDuration(Duration d) {
    final total = d.inSeconds.clamp(0, 86400);
    final h = total ~/ 3600;
    final m = (total % 3600) ~/ 60;
    final s = total % 60;
    final mm = m.toString().padLeft(2, '0');
    final ss = s.toString().padLeft(2, '0');
    return h > 0 ? '$h:$mm:$ss' : '$mm:$ss';
  }
}

class _HeaderBar extends StatelessWidget {
  const _HeaderBar({required this.embedded, this.onBack, this.onClose});

  final bool embedded;
  final VoidCallback? onBack;
  final VoidCallback? onClose;

  @override
  Widget build(BuildContext context) {
    if (!embedded) {
      return PageBar(backLabel: context.l10n.commonBack, onBack: onBack);
    }
    return SizedBox(
      height: 48,
      child: Align(
        alignment: AlignmentDirectional.centerEnd,
        child: onClose == null
            ? const SizedBox.shrink()
            : NeoIconButton(
                icon: NeoIcons.close,
                label: context.l10n.close,
                color: context.neo.ink2,
                onPressed: onClose,
              ),
      ),
    );
  }
}

class _FactRow extends StatelessWidget {
  const _FactRow({required this.label, required this.value});

  final String label;
  final Widget value;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Container(
      constraints: const BoxConstraints(minHeight: 44),
      padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
      decoration: BoxDecoration(
        border: Border(bottom: BorderSide(color: c.line)),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Expanded(
            flex: 2,
            child: Text(label, style: NeoText.body.copyWith(color: c.ink2)),
          ),
          const SizedBox(width: NeoSpace.s3),
          Expanded(
            flex: 3,
            child: DefaultTextStyle.merge(
              style: NeoText.body.copyWith(color: c.ink),
              textAlign: TextAlign.end,
              child: Align(alignment: AlignmentDirectional.centerEnd, child: value),
            ),
          ),
        ],
      ),
    );
  }
}

class _QualityValue extends StatelessWidget {
  const _QualityValue({required this.quality});

  final CallQualityInfo quality;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final l10n = context.l10n;
    final sentence = switch (quality.reason) {
      'packet_loss' || 'no_audio' => l10n.callWeakNote,
      'latency' || 'jitter' => l10n.callWeakDelay,
      _ => l10n.callWeak,
    };
    return Row(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Padding(
          padding: const EdgeInsets.only(top: 2),
          child: QualityBars(weak: true, semanticLabel: l10n.callWeak),
        ),
        const SizedBox(width: NeoSpace.s2),
        Flexible(
          child: Text(
            sentence,
            textAlign: TextAlign.end,
            style: NeoText.body.copyWith(color: c.amber),
          ),
        ),
      ],
    );
  }
}
