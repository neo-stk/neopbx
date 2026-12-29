import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' hide Provider;
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../status/status_repository.dart';
import '../status/status_view.dart';
import 'forwarding_repository.dart';
import 'setting_target.dart';

/// Mutable editing state of one [StatusProfile].
class _EditableProfile {
  _EditableProfile({
    required this.status,
    required this.noAnswerSecondsText,
    required this.ringDevices,
    required this.ringMobile,
    required this.acceptMultipleCalls,
    required this.push,
    required this.ignoreRingGroupCalls,
    required this.queues,
    required this.noAnswerSame,
    required this.noAnswerInternal,
    required this.noAnswerExternal,
    required this.busySame,
    required this.busyInternal,
    required this.busyExternal,
    required this.unregisteredSame,
    required this.unregisteredInternal,
    required this.unregisteredExternal,
  });

  factory _EditableProfile.fromApi(StatusProfile p) => _EditableProfile(
    status: p.status,
    noAnswerSecondsText: '${p.noAnswerSeconds}',
    ringDevices: p.ringDevices,
    ringMobile: p.ringMobile,
    acceptMultipleCalls: p.acceptMultipleCalls,
    push: p.push,
    ignoreRingGroupCalls: p.ignoreRingGroupCalls,
    queues: p.queues,
    noAnswerSame: _sameTarget(p.forward.noAnswer.internal, p.forward.noAnswer.externalValue),
    noAnswerInternal: p.forward.noAnswer.internal,
    noAnswerExternal: p.forward.noAnswer.externalValue,
    busySame: _sameTarget(p.forward.busy.internal, p.forward.busy.externalValue),
    busyInternal: p.forward.busy.internal,
    busyExternal: p.forward.busy.externalValue,
    unregisteredSame: _sameTarget(p.forward.unregistered.internal, p.forward.unregistered.externalValue),
    unregisteredInternal: p.forward.unregistered.internal,
    unregisteredExternal: p.forward.unregistered.externalValue,
  );

  final String status;
  String noAnswerSecondsText;
  bool ringDevices;
  bool ringMobile;
  bool acceptMultipleCalls;
  bool push;
  bool ignoreRingGroupCalls;
  String queues;
  bool noAnswerSame;
  ForwardTarget? noAnswerInternal;
  ForwardTarget? noAnswerExternal;
  bool busySame;
  ForwardTarget? busyInternal;
  ForwardTarget? busyExternal;
  bool unregisteredSame;
  ForwardTarget? unregisteredInternal;
  ForwardTarget? unregisteredExternal;

  int? parsedRingSeconds() {
    final trimmed = noAnswerSecondsText.trim();
    if (trimmed.isEmpty) return 0;
    return int.tryParse(trimmed);
  }

  StatusProfile toApi() => StatusProfile(
    status: status,
    noAnswerSeconds: parsedRingSeconds() ?? 0,
    ringDevices: status == 'dnd' ? false : ringDevices,
    ringMobile: ringMobile,
    acceptMultipleCalls: acceptMultipleCalls,
    push: push,
    ignoreRingGroupCalls: ignoreRingGroupCalls,
    queues: queues,
    forward: ForwardRules(
      noAnswer: ForwardRule(
        internal: noAnswerInternal,
        externalValue: noAnswerSame ? noAnswerInternal : noAnswerExternal,
      ),
      busy: ForwardRule(internal: busyInternal, externalValue: busySame ? busyInternal : busyExternal),
      unregistered: ForwardRule(
        internal: unregisteredInternal,
        externalValue: unregisteredSame ? unregisteredInternal : unregisteredExternal,
      ),
    ),
  );
}

bool _sameTarget(ForwardTarget? a, ForwardTarget? b) => a?.kind == b?.kind && a?.id == b?.id;

/// The person's own forwarding rules, ring time, mobile number, custom status
/// names and exceptions.
class ForwardingScreen extends ConsumerStatefulWidget {
  const ForwardingScreen({super.key, this.reveal});

  final String? reveal;

  @override
  ConsumerState<ForwardingScreen> createState() => _ForwardingScreenState();
}

class _ForwardingScreenState extends ConsumerState<ForwardingScreen> {
  late final _target = SettingTarget(widget.reveal);
  final _mobileController = TextEditingController();
  final _custom1Controller = TextEditingController();
  final _custom2Controller = TextEditingController();
  final _ringSecondsController = TextEditingController();

  String? _seededKey;

  /// The settings' updated_at the form was filled from, sent with the save
  /// so a change someone made since is not overwritten
  String? _version;
  String _selectedStatus = 'available';
  bool _mobileConfirm = false;

  /// The status by office hours; null without office hours to follow
  HoursStatuses? _officeHours;
  Map<String, _EditableProfile> _profiles = {};

  bool _saving = false;
  bool _saved = false;
  String? _mobileError;
  String? _ringSecondsError;
  String? _targetError;
  String? _namesError;
  String? _custom2Error;
  String? _formError;

  @override
  void dispose() {
    _mobileController.dispose();
    _custom1Controller.dispose();
    _custom2Controller.dispose();
    _ringSecondsController.dispose();
    super.dispose();
  }

  void _seedFrom(ForwardingSnapshot snapshot, {bool force = false}) {
    final fwd = snapshot.forwarding;
    if (fwd == null) return;
    final key = '${snapshot.extensionId}:${fwd.mobileNumber}:${fwd.custom1Name}:${fwd.custom2Name}';
    if (!force && _seededKey == key && _profiles.isNotEmpty) return;
    _seededKey = key;
    _version = fwd.updatedAt;
    _mobileController.text = fwd.mobileNumber;
    _mobileConfirm = fwd.mobileConfirm;
    _officeHours = fwd.hasOfficeHours || (fwd.officeHours?.enabled ?? false) ? fwd.officeHours : null;
    _custom1Controller.text = fwd.custom1Name;
    _custom2Controller.text = fwd.custom2Name;
    _profiles = {for (final p in fwd.profiles) p.status: _EditableProfile.fromApi(p)};
    if (!_profiles.containsKey(_selectedStatus) && _profiles.isNotEmpty) {
      _selectedStatus = _profiles.keys.first;
    }
    _ringSecondsController.text = _profiles[_selectedStatus]?.noAnswerSecondsText ?? '0';
  }

  void _selectStatus(String status) {
    final current = _profiles[_selectedStatus];
    if (current != null) current.noAnswerSecondsText = _ringSecondsController.text;
    setState(() {
      _selectedStatus = status;
      _ringSecondsController.text = _profiles[status]?.noAnswerSecondsText ?? '0';
      _ringSecondsError = null;
      _targetError = null;
      _saved = false;
    });
  }

  Future<void> _saveForwarding(ForwardingSnapshot snapshot) async {
    final l10n = context.l10n;
    final current = _profiles[_selectedStatus];
    if (current != null) current.noAnswerSecondsText = _ringSecondsController.text;

    for (final id in statusIds) {
      final profile = _profiles[id];
      if (profile == null || id == 'dnd') continue;
      final secs = profile.parsedRingSeconds();
      if (secs == null || (secs != 0 && (secs < 5 || secs > 600))) {
        setState(() {
          _selectedStatus = id;
          _ringSecondsController.text = profile.noAnswerSecondsText;
          _ringSecondsError = l10n.forwardingRingSecondsInvalid;
          _saved = false;
        });
        return;
      }
    }

    setState(() {
      _saving = true;
      _saved = false;
      _mobileError = null;
      _ringSecondsError = null;
      _targetError = null;
      _namesError = null;
      _custom2Error = null;
      _formError = null;
    });

    final body = UpdateForwardingBody(
      mobileNumber: _mobileController.text.trim(),
      mobileConfirm: _mobileConfirm,
      custom1Name: _custom1Controller.text.trim(),
      custom2Name: _custom2Controller.text.trim(),
      profiles: [for (final id in statusIds) ?_profiles[id]?.toApi()],
      officeHours: _officeHours,
    );

    try {
      final saved = await ref.read(forwardingProvider.notifier).saveForwarding(body, version: _version);
      if (!mounted) return;
      setState(() {
        _version = saved.updatedAt;
        _saving = false;
        _saved = true;
      });
    } on ApiException catch (e) {
      if (e.code == 'changed_meanwhile') {
        await _reloadChanged(l10n);
        return;
      }
      if (!mounted) return;
      final msg = _errorText(e, l10n);
      setState(() {
        _saving = false;
        _saved = false;
        switch (e.code) {
          case 'phone_number_invalid':
            _mobileError = msg;
          case 'status_profile_invalid':
            if (_invalidStatusName(body.custom1Name ?? '')) {
              _namesError = msg;
            } else if (_invalidStatusName(body.custom2Name ?? '')) {
              _custom2Error = msg;
            } else if (_selectedStatus == 'dnd') {
              _formError = msg;
            } else {
              _ringSecondsError = msg;
            }
          case 'forward_target_invalid':
            _targetError = msg;
          case 'name_invalid':
            _namesError = msg;
          default:
            _formError = msg;
        }
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _saving = false;
        _saved = false;
        _formError = l10n.forwardingSaveFailed;
      });
    }
  }

  /// Someone saved the forwarding after this screen loaded it: shows what
  /// holds now instead of the person's edits, which would overwrite it.
  Future<void> _reloadChanged(AppLocalizations l10n) async {
    await ref.read(forwardingProvider.notifier).refresh();
    if (!mounted) return;
    final fresh = ref.read(forwardingProvider).value;
    setState(() {
      if (fresh != null) _seedFrom(fresh, force: true);
      _saving = false;
      _saved = false;
      _formError = l10n.forwardingChangedMeanwhile;
    });
  }

  Future<void> _pickTarget({
    required BuildContext anchor,
    required ForwardingSnapshot snapshot,
    required String title,
    required ForwardTarget? initial,
    required ValueChanged<ForwardTarget?> onPicked,
  }) async {
    final result = await showNeoSheet<_TargetSelection>(
      context: context,
      anchor: anchor,
      builder: (context, bottom) => _TargetPickerSheet(
        title: title,
        bottom: bottom,
        initial: initial,
        colleagues: snapshot.colleagues,
        voicemailBoxes: snapshot.voicemailBoxes,
        places: snapshot.places,
        allowNone: true,
        allowBusy: true,
      ),
    );
    if (result == null || !mounted) return;
    setState(() {
      onPicked(result.target);
      _targetError = null;
      _saved = false;
    });
  }

  Future<void> _openExceptionSheet(ForwardingSnapshot snapshot, ForwardException? existing) async {
    await showNeoSheet<void>(
      context: context,
      builder: (context, bottom) => _ExceptionSheet(bottom: bottom, snapshot: snapshot, existing: existing),
    );
  }

  Future<void> _confirmDeleteException(ForwardException ex) async {
    final l10n = context.l10n;
    final yes = await showNeoSheet<bool>(
      context: context,
      builder: (context, bottom) => NeoSheet(
        title: l10n.forwardingExceptionDeleteTitle,
        bottom: bottom,
        body: Text(
          l10n.forwardingExceptionDeleteConfirm(ex.name.isEmpty ? l10n.forwardingExceptionUnnamed : ex.name),
          style: NeoText.body.copyWith(color: context.neo.ink),
        ),
        actions: [
          NeoButton(label: l10n.cancel, height: bottom ? 48 : 44, onPressed: () => Navigator.of(context).pop(false)),
          NeoButton(
            label: l10n.forwardingExceptionDelete,
            kind: NeoButtonKind.primary,
            height: bottom ? 48 : 44,
            onPressed: () => Navigator.of(context).pop(true),
          ),
        ],
      ),
    );
    if (!(yes ?? false) || !mounted) return;
    try {
      await ref.read(forwardingProvider.notifier).deleteException(ex.id);
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() => _formError = _errorText(e, l10n));
    } on Object {
      if (!mounted) return;
      setState(() => _formError = l10n.errorTryAgain);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final asyncData = ref.watch(forwardingProvider);

    return Scaffold(
      backgroundColor: c.bg,
      body: SafeArea(
        child: asyncData.when(
          loading: () => _CenteredBody(
            header: _Header(title: l10n.settingsForwarding),
            child: Padding(
              padding: const EdgeInsets.symmetric(vertical: NeoSpace.s7),
              child: Center(
                child: Semantics(
                  label: l10n.commonLoading,
                  child: CircularProgressIndicator(color: c.ink, strokeWidth: 2),
                ),
              ),
            ),
          ),
          error: (err, _) => _CenteredBody(
            header: _Header(title: l10n.settingsForwarding),
            child: EmptyState(
              icon: NeoIcons.problem,
              title: l10n.forwardingLoadFailed,
              text: err is ApiException ? _errorText(err, l10n) : l10n.errorNetwork,
              action: NeoButton(
                label: l10n.commonRetry,
                kind: NeoButtonKind.primary,
                onPressed: () => ref.read(forwardingProvider.notifier).refresh(),
              ),
            ),
          ),
          data: (snapshot) {
            if (!snapshot.hasExtension) {
              return _CenteredBody(
                header: _Header(title: l10n.settingsForwarding),
                child: EmptyState(
                  icon: NeoIcons.about,
                  title: l10n.settingsForwarding,
                  text: l10n.forwardingNoExtension,
                ),
              );
            }
            if (snapshot.permissionDenied || snapshot.forwarding == null) {
              return _CenteredBody(
                header: _Header(title: l10n.settingsForwarding),
                child: EmptyState(icon: NeoIcons.lock, title: l10n.settingsForwarding, text: l10n.errorNoPermission),
              );
            }
            _seedFrom(snapshot);
            return _buildForm(context, snapshot);
          },
        ),
      ),
    );
  }

  Widget _buildForm(BuildContext context, ForwardingSnapshot snapshot) {
    final l10n = context.l10n;
    final isTablet = NeoLayout.of(context).isTablet;
    final names = snapshot.effectiveNames(custom1: _custom1Controller.text, custom2: _custom2Controller.text);
    final profile = _profiles[_selectedStatus];

    final rulesColumn = Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        GroupLabel(l10n.forwardingRulesTitle),
        Text(l10n.forwardingRulesNote, style: NeoText.body.copyWith(color: context.neo.ink2)),
        FilterChips<String>(
          values: [
            for (final id in statusIds)
              if (_profiles.containsKey(id)) id,
          ],
          selected: _selectedStatus,
          labelOf: (id) => statusLabel(l10n, id, names: names),
          onChanged: _selectStatus,
        ),
        if (profile != null) ..._buildProfileSection(context, snapshot, profile),
        if (_targetError != null)
          Padding(
            padding: const EdgeInsets.only(top: NeoSpace.s2),
            child: Semantics(
              liveRegion: true,
              child: Text(_targetError!, style: NeoText.body.copyWith(color: context.neo.red)),
            ),
          ),
        ..._buildOfficeHours(l10n, names),
      ],
    );

    final detailsColumn = Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        GroupLabel(l10n.forwardingMobileTitle),
        NeoTextField(
          fieldKey: const Key('forwarding-mobile-field'),
          key: _target.keyFor(l10n.forwardingMobileNumber),
          label: l10n.forwardingMobileNumber,
          hint: l10n.forwardingMobileNumberHint,
          controller: _mobileController,
          keyboardType: TextInputType.phone,
          textDirection: TextDirection.ltr,
          enabled: !_saving,
          errorText: _mobileError,
          onChanged: (_) {
            if (_mobileError != null || _saved) {
              setState(() {
                _mobileError = null;
                _saved = false;
              });
            }
          },
        ),
        const SizedBox(height: NeoSpace.s2),
        LineRow(
          icon: NeoIcons.mobile,
          key: _target.keyFor(l10n.forwardingMobileConfirm),
          label: l10n.forwardingMobileConfirm,
          switchValue: _mobileConfirm,
          onPressed: _saving
              ? null
              : () => setState(() {
                  _mobileConfirm = !_mobileConfirm;
                  _saved = false;
                }),
        ),
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s1),
          child: Text(l10n.forwardingMobileConfirmHint, style: NeoText.caption.copyWith(color: context.neo.ink2)),
        ),
        GroupLabel(l10n.forwardingNamesTitle, key: _target.keyFor(l10n.forwardingNamesTitle)),
        Text(l10n.forwardingNamesNote, style: NeoText.body.copyWith(color: context.neo.ink2)),
        const SizedBox(height: NeoSpace.s2),
        NeoTextField(
          fieldKey: const Key('forwarding-custom1-field'),
          key: _target.keyFor(l10n.forwardingNameCustom1),
          label: l10n.forwardingNameCustom1,
          hint: snapshot.serverNames.custom1.isNotEmpty ? snapshot.serverNames.custom1 : l10n.forwardingStatusCustom1,
          controller: _custom1Controller,
          enabled: !_saving,
          errorText: _namesError,
          onChanged: (_) => setState(() {
            _namesError = null;
            _saved = false;
          }),
        ),
        const SizedBox(height: NeoSpace.s3),
        NeoTextField(
          fieldKey: const Key('forwarding-custom2-field'),
          key: _target.keyFor(l10n.forwardingNameCustom2),
          label: l10n.forwardingNameCustom2,
          hint: snapshot.serverNames.custom2.isNotEmpty ? snapshot.serverNames.custom2 : l10n.forwardingStatusCustom2,
          controller: _custom2Controller,
          enabled: !_saving,
          errorText: _custom2Error,
          onChanged: (_) => setState(() {
            _namesError = null;
            _custom2Error = null;
            _saved = false;
          }),
        ),
        const SizedBox(height: NeoSpace.s4),
        if (_formError != null) ...[
          NoticeBox(icon: NeoIcons.problem, text: _formError!),
          const SizedBox(height: NeoSpace.s3),
        ],
        if (_saved) ...[
          NoticeBox(icon: NeoIcons.check, text: l10n.forwardingSaved),
          const SizedBox(height: NeoSpace.s3),
        ],
        NeoButton(
          label: l10n.forwardingSave,
          kind: NeoButtonKind.primary,
          expand: true,
          onPressed: _saving ? null : () => _saveForwarding(snapshot),
        ),
        GroupLabel(l10n.forwardingExceptionsTitle, key: _target.keyFor(l10n.forwardingExceptionsTitle)),
        Text(l10n.forwardingExceptionsNote, style: NeoText.body.copyWith(color: context.neo.ink2)),
        const SizedBox(height: NeoSpace.s2),
        if (snapshot.exceptions.isEmpty)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: NeoSpace.s3),
            child: Text(l10n.forwardingExceptionsEmpty, style: NeoText.body.copyWith(color: context.neo.ink2)),
          )
        else ...[
          const Hairline(),
          for (final ex in snapshot.exceptions)
            NeoRow(
              wrap: true,
              title: ex.name.isEmpty ? l10n.forwardingExceptionUnnamed : ex.name,
              subtitle: _exceptionSummary(l10n, snapshot, ex),
              onPressed: () => _openExceptionSheet(snapshot, ex),
              trailing: NeoIconButton(
                icon: NeoIcons.remove,
                label: l10n.forwardingExceptionDelete,
                onPressed: () => _confirmDeleteException(ex),
              ),
            ),
        ],
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s3),
          child: Align(
            alignment: AlignmentDirectional.centerStart,
            child: NeoButton(
              label: l10n.forwardingExceptionAdd,
              icon: NeoIcons.plus,
              onPressed: () => _openExceptionSheet(snapshot, null),
            ),
          ),
        ),
      ],
    );

    return RefreshIndicator(
      color: context.neo.ink,
      onRefresh: () async {
        await ref.read(forwardingProvider.notifier).refresh();
        final fresh = ref.read(forwardingProvider).value;
        if (fresh != null && mounted) setState(() => _seedFrom(fresh, force: true));
      },
      child: SingleChildScrollView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s5, NeoSpace.s7),
        child: Center(
          child: ConstrainedBox(
            constraints: BoxConstraints(maxWidth: isTablet ? 980 : 640),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                _Header(title: l10n.settingsForwarding),
                const SizedBox(height: NeoSpace.s2),
                if (isTablet)
                  Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Expanded(child: rulesColumn),
                      const SizedBox(width: NeoSpace.s6),
                      Expanded(child: detailsColumn),
                    ],
                  )
                else ...[
                  rulesColumn,
                  const SizedBox(height: NeoSpace.s4),
                  detailsColumn,
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }

  List<Widget> _buildOfficeHours(AppLocalizations l10n, StatusNames names) {
    final hours = _officeHours;
    if (hours == null) return const [];
    void change({bool? enabled, String? open, String? closed, String? breakValue}) {
      if (_saving) return;
      setState(() {
        _officeHours = HoursStatuses(
          enabled: enabled ?? hours.enabled,
          open: open ?? hours.open,
          closed: closed ?? hours.closed,
          breakValue: breakValue ?? hours.breakValue,
        );
        _saved = false;
      });
    }

    Iterable<Widget> choice(String label, String selected, ValueChanged<String> onChanged) => [
      GroupLabel(label),
      FilterChips<String>(
        key: ValueKey('office-hours-$label'),
        values: statusIds,
        selected: selected,
        labelOf: (id) => statusLabel(l10n, id, names: names),
        onChanged: onChanged,
      ),
    ];
    return [
      GroupLabel(l10n.forwardingOfficeHoursTitle),
      const Hairline(),
      LineRow(
        icon: NeoIcons.clock,
        key: _target.keyFor(l10n.forwardingFollowHours),
        label: l10n.forwardingFollowHours,
        switchValue: hours.enabled,
        onPressed: _saving ? null : () => change(enabled: !hours.enabled),
      ),
      Padding(
        padding: const EdgeInsets.only(top: NeoSpace.s1),
        child: Text(l10n.forwardingFollowHoursHint, style: NeoText.caption.copyWith(color: context.neo.ink2)),
      ),
      if (hours.enabled) ...[
        ...choice(l10n.forwardingWhenOpen, hours.open, (id) => change(open: id)),
        ...choice(l10n.forwardingWhenBreak, hours.breakValue, (id) => change(breakValue: id)),
        ...choice(l10n.forwardingWhenClosed, hours.closed, (id) => change(closed: id)),
      ],
    ];
  }

  List<Widget> _buildProfileSection(BuildContext context, ForwardingSnapshot snapshot, _EditableProfile profile) {
    final l10n = context.l10n;
    final c = context.neo;
    return [
      const SizedBox(height: NeoSpace.s2),
      if (profile.status == 'dnd')
        NoticeBox(icon: NeoIcons.about, text: l10n.forwardingDndNote)
      else ...[
        const Hairline(),
        LineRow(
          icon: NeoIcons.deskPhone,
          key: _target.keyFor(l10n.forwardingRingDevices),
          label: l10n.forwardingRingDevices,
          switchValue: profile.ringDevices,
          onPressed: _saving
              ? null
              : () => setState(() {
                  profile.ringDevices = !profile.ringDevices;
                  _saved = false;
                }),
        ),
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s1, bottom: NeoSpace.s3),
          child: Text(l10n.forwardingRingDevicesHint, style: NeoText.caption.copyWith(color: c.ink2)),
        ),
        NeoTextField(
          fieldKey: const Key('forwarding-ring-seconds-field'),
          key: _target.keyFor(l10n.forwardingRingSeconds),
          label: l10n.forwardingRingSeconds,
          hint: l10n.forwardingRingSecondsHint,
          controller: _ringSecondsController,
          keyboardType: TextInputType.number,
          textDirection: TextDirection.ltr,
          enabled: !_saving,
          errorText: _ringSecondsError,
          onChanged: (value) {
            profile.noAnswerSecondsText = value;
            if (_ringSecondsError != null || _saved) {
              setState(() {
                _ringSecondsError = null;
                _saved = false;
              });
            }
          },
        ),
        const SizedBox(height: NeoSpace.s2),
        const Hairline(),
        LineRow(
          icon: NeoIcons.mobile,
          key: _target.keyFor(l10n.forwardingRingMobile),
          label: l10n.forwardingRingMobile,
          switchValue: profile.ringMobile,
          onPressed: _saving
              ? null
              : () => setState(() {
                  profile.ringMobile = !profile.ringMobile;
                  _saved = false;
                }),
        ),
        LineRow(
          icon: NeoIcons.call,
          key: _target.keyFor(l10n.forwardingMultipleCalls),
          label: l10n.forwardingMultipleCalls,
          switchValue: profile.acceptMultipleCalls,
          onPressed: _saving
              ? null
              : () => setState(() {
                  profile.acceptMultipleCalls = !profile.acceptMultipleCalls;
                  _saved = false;
                }),
        ),
        LineRow(
          icon: NeoIcons.notifications,
          key: _target.keyFor(l10n.forwardingPush),
          label: l10n.forwardingPush,
          switchValue: profile.push,
          onPressed: _saving
              ? null
              : () => setState(() {
                  profile.push = !profile.push;
                  _saved = false;
                }),
        ),
        LineRow(
          icon: NeoIcons.team,
          key: _target.keyFor(l10n.forwardingIgnoreRingGroups),
          label: l10n.forwardingIgnoreRingGroups,
          switchValue: profile.ignoreRingGroupCalls,
          onPressed: _saving
              ? null
              : () => setState(() {
                  profile.ignoreRingGroupCalls = !profile.ignoreRingGroupCalls;
                  _saved = false;
                }),
        ),
        GroupLabel(l10n.forwardingQueues, key: _target.keyFor(l10n.forwardingQueues)),
        Text(l10n.forwardingQueuesHint, style: NeoText.caption.copyWith(color: context.neo.ink2)),
        const SizedBox(height: NeoSpace.s2),
        FilterChips<String>(
          values: const ['keep', 'log_in', 'log_out'],
          selected: profile.queues,
          labelOf: (q) => switch (q) {
            'log_in' => l10n.forwardingQueuesLogIn,
            'log_out' => l10n.forwardingQueuesLogOut,
            _ => l10n.forwardingQueuesKeep,
          },
          onChanged: (q) {
            if (_saving) return;
            setState(() {
              profile.queues = q;
              _saved = false;
            });
          },
        ),
      ],
      ..._buildConditionRows(
        context: context,
        snapshot: snapshot,
        heading: l10n.forwardingWhenNoAnswer,
        hint: l10n.forwardingWhenNoAnswerHint,
        same: profile.noAnswerSame,
        onSameChanged: (v) => setState(() {
          profile.noAnswerSame = v;
          if (v) profile.noAnswerExternal = profile.noAnswerInternal;
          _saved = false;
        }),
        internal: profile.noAnswerInternal,
        externalTarget: profile.noAnswerExternal,
        onInternalPicked: (t) => profile.noAnswerInternal = t,
        onExternalPicked: (t) => profile.noAnswerExternal = t,
      ),
      ..._buildConditionRows(
        context: context,
        snapshot: snapshot,
        heading: l10n.forwardingWhenBusy,
        hint: l10n.forwardingWhenBusyHint,
        same: profile.busySame,
        onSameChanged: (v) => setState(() {
          profile.busySame = v;
          if (v) profile.busyExternal = profile.busyInternal;
          _saved = false;
        }),
        internal: profile.busyInternal,
        externalTarget: profile.busyExternal,
        onInternalPicked: (t) => profile.busyInternal = t,
        onExternalPicked: (t) => profile.busyExternal = t,
      ),
      ..._buildConditionRows(
        context: context,
        snapshot: snapshot,
        heading: l10n.forwardingWhenUnregistered,
        hint: l10n.forwardingWhenUnregisteredHint,
        same: profile.unregisteredSame,
        onSameChanged: (v) => setState(() {
          profile.unregisteredSame = v;
          if (v) profile.unregisteredExternal = profile.unregisteredInternal;
          _saved = false;
        }),
        internal: profile.unregisteredInternal,
        externalTarget: profile.unregisteredExternal,
        onInternalPicked: (t) => profile.unregisteredInternal = t,
        onExternalPicked: (t) => profile.unregisteredExternal = t,
      ),
    ];
  }

  List<Widget> _buildConditionRows({
    required BuildContext context,
    required ForwardingSnapshot snapshot,
    required String heading,
    required String hint,
    required bool same,
    required ValueChanged<bool> onSameChanged,
    required ForwardTarget? internal,
    required ForwardTarget? externalTarget,
    required ValueChanged<ForwardTarget?> onInternalPicked,
    required ValueChanged<ForwardTarget?> onExternalPicked,
  }) {
    final l10n = context.l10n;
    return [
      GroupLabel(heading, key: _target.keyFor(heading)),
      Text(hint, style: NeoText.caption.copyWith(color: context.neo.ink2)),
      const SizedBox(height: NeoSpace.s1),
      const Hairline(),
      LineRow(
        icon: NeoIcons.transfer,
        label: l10n.forwardingSameForAll,
        switchValue: same,
        onPressed: _saving ? null : () => onSameChanged(!same),
      ),
      if (same)
        Builder(
          builder: (anchor) => NeoRow(
            wrap: true,
            title: l10n.forwardingSendTo,
            subtitle: _targetLabel(l10n, snapshot, internal),
            trailing: const Icon(NeoIcons.next),
            onPressed: _saving
                ? null
                : () => _pickTarget(
                    anchor: anchor,
                    snapshot: snapshot,
                    title: heading,
                    initial: internal,
                    onPicked: (t) {
                      onInternalPicked(t);
                      onExternalPicked(t);
                    },
                  ),
          ),
        )
      else ...[
        Builder(
          builder: (anchor) => NeoRow(
            wrap: true,
            title: l10n.forwardingInternalCallers(heading),
            subtitle: _targetLabel(l10n, snapshot, internal),
            trailing: const Icon(NeoIcons.next),
            onPressed: _saving
                ? null
                : () => _pickTarget(
                    anchor: anchor,
                    snapshot: snapshot,
                    title: l10n.forwardingInternalCallers(heading),
                    initial: internal,
                    onPicked: onInternalPicked,
                  ),
          ),
        ),
        Builder(
          builder: (anchor) => NeoRow(
            wrap: true,
            title: l10n.forwardingExternalCallers(heading),
            subtitle: _targetLabel(l10n, snapshot, externalTarget),
            trailing: const Icon(NeoIcons.next),
            onPressed: _saving
                ? null
                : () => _pickTarget(
                    anchor: anchor,
                    snapshot: snapshot,
                    title: l10n.forwardingExternalCallers(heading),
                    initial: externalTarget,
                    onPicked: onExternalPicked,
                  ),
          ),
        ),
      ],
    ];
  }
}

class _Header extends StatelessWidget {
  const _Header({required this.title});

  final String title;

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      PageBar(backLabel: context.l10n.commonBack, onBack: () => context.pop()),
      PageTitle(title),
    ],
  );
}

class _CenteredBody extends StatelessWidget {
  const _CenteredBody({required this.header, required this.child});

  final Widget header;
  final Widget child;

  @override
  Widget build(BuildContext context) => Center(
    child: ConstrainedBox(
      constraints: const BoxConstraints(maxWidth: 640),
      child: ListView(
        padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s5, NeoSpace.s6),
        children: [header, child],
      ),
    ),
  );
}

@immutable
class _TargetSelection {
  const _TargetSelection(this.target);

  final ForwardTarget? target;
}

class _TargetPickerSheet extends StatefulWidget {
  const _TargetPickerSheet({
    required this.title,
    required this.bottom,
    required this.initial,
    required this.colleagues,
    required this.voicemailBoxes,
    required this.places,
    required this.allowNone,
    required this.allowBusy,
  });

  final String title;
  final bool bottom;
  final ForwardTarget? initial;
  final List<ColleagueChoice> colleagues;
  final List<VoicemailBoxChoice> voicemailBoxes;
  final List<PlaceChoice> places;
  final bool allowNone;
  final bool allowBusy;

  @override
  State<_TargetPickerSheet> createState() => _TargetPickerSheetState();
}

class _TargetPickerSheetState extends State<_TargetPickerSheet> {
  late String _kind;
  late String _extensionId;
  late String _boxId;
  String _placeId = '';
  late final TextEditingController _numberController;
  String? _error;

  @override
  void initState() {
    super.initState();
    final t = widget.initial;
    _kind = t?.kind ?? (widget.allowNone ? '' : 'extension');
    _extensionId = t?.kind == 'extension' ? t!.id : '';
    _boxId = t?.kind == 'voicemail' ? t!.id : '';
    if (t != null && _isPlace(t.kind)) _placeId = t.id;
    _numberController = TextEditingController(text: t?.kind == 'external_number' ? t!.id : '');
  }

  @override
  void dispose() {
    _numberController.dispose();
    super.dispose();
  }

  void _confirm() {
    final l10n = context.l10n;
    final ForwardTarget? target;
    switch (_kind) {
      case '':
        target = null;
      case 'extension':
        if (_extensionId.isEmpty) {
          setState(() => _error = l10n.forwardingTargetMissing);
          return;
        }
        target = ForwardTarget(kind: 'extension', id: _extensionId);
      case 'voicemail':
        if (_boxId.isEmpty) {
          setState(() => _error = l10n.forwardingTargetMissing);
          return;
        }
        target = ForwardTarget(kind: 'voicemail', id: _boxId);
      case 'external_number':
        final number = _numberController.text.trim();
        if (number.isEmpty) {
          setState(() => _error = l10n.forwardingTargetMissing);
          return;
        }
        target = ForwardTarget(kind: 'external_number', id: number);
      case 'my_mobile':
        target = const ForwardTarget(kind: 'my_mobile', id: '');
      case 'busy':
        target = const ForwardTarget(kind: 'busy', id: '');
      default:
        if (_placeId.isEmpty) {
          setState(() => _error = l10n.forwardingPickPlace);
          return;
        }
        target = ForwardTarget(kind: _kind, id: _placeId);
    }
    Navigator.of(context).pop(_TargetSelection(target));
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final initialKind = widget.initial?.kind;
    final places = [
      for (final p in widget.places)
        if (p.kind == _kind) p,
    ];
    final kinds = <String>[
      if (widget.allowNone) '',
      'extension',
      'voicemail',
      for (final kind in _placeKinds)
        if (kind == initialKind || widget.places.any((p) => p.kind == kind)) kind,
      // A kind this app does not offer stays as it is
      if (initialKind != null && _isPlace(initialKind) && !_placeKinds.contains(initialKind)) initialKind,
      'my_mobile',
      'external_number',
      if (widget.allowBusy) 'busy',
    ];
    return NeoSheet(
      title: widget.title,
      bottom: widget.bottom,
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const Hairline(),
          for (final kind in kinds)
            OptionRow(
              title: _kindLabel(l10n, kind),
              selected: _kind == kind,
              onPressed: () => setState(() {
                // A new kind starts without the place of the one before
                if (_kind != kind) _placeId = kind == initialKind && _isPlace(kind) ? widget.initial!.id : '';
                _kind = kind;
                _error = null;
              }),
            ),
          if (_kind == 'extension') ...[
            GroupLabel(l10n.forwardingChooseExtension),
            if (widget.colleagues.isEmpty)
              Text(l10n.commonNobodyMatches, style: NeoText.body.copyWith(color: context.neo.ink2))
            else ...[
              const Hairline(),
              for (final colleague in widget.colleagues)
                OptionRow(
                  title: colleague.name,
                  end: colleague.number,
                  selected: _extensionId == colleague.id,
                  onPressed: () => setState(() {
                    _extensionId = colleague.id;
                    _error = null;
                  }),
                ),
            ],
          ],
          if (_kind == 'voicemail') ...[
            GroupLabel(l10n.forwardingChooseBox),
            if (widget.voicemailBoxes.isEmpty)
              Text(l10n.commonNone, style: NeoText.body.copyWith(color: context.neo.ink2))
            else ...[
              const Hairline(),
              for (final box in widget.voicemailBoxes)
                OptionRow(
                  title: box.name,
                  end: box.number,
                  selected: _boxId == box.id,
                  onPressed: () => setState(() {
                    _boxId = box.id;
                    _error = null;
                  }),
                ),
            ],
          ],
          if (_isPlace(_kind)) ...[
            GroupLabel(_kindLabel(l10n, _kind)),
            const Hairline(),
            for (final place in places)
              OptionRow(
                title: place.name,
                end: place.number,
                selected: _placeId == place.id,
                onPressed: () => setState(() {
                  _placeId = place.id;
                  _error = null;
                }),
              ),
            if (_kind == initialKind && !places.any((p) => p.id == widget.initial!.id))
              OptionRow(
                title: l10n.forwardingTargetUnknown,
                selected: _placeId == widget.initial!.id,
                onPressed: () => setState(() {
                  _placeId = widget.initial!.id;
                  _error = null;
                }),
              ),
          ],
          if (_kind == 'external_number') ...[
            const SizedBox(height: NeoSpace.s3),
            NeoTextField(
              fieldKey: const Key('forwarding-external-number-field'),
              label: l10n.forwardingTargetExternal,
              hint: l10n.forwardingMobileNumberHint,
              controller: _numberController,
              keyboardType: TextInputType.phone,
              textDirection: TextDirection.ltr,
              errorText: _error,
              onChanged: (_) {
                if (_error != null) setState(() => _error = null);
              },
            ),
          ],
          if (_error != null && _kind != 'external_number')
            Padding(
              padding: const EdgeInsets.only(top: NeoSpace.s2),
              child: Semantics(
                liveRegion: true,
                child: Text(_error!, style: NeoText.body.copyWith(color: context.neo.red)),
              ),
            ),
        ],
      ),
      actions: [
        NeoButton(
          label: l10n.cancel,
          height: widget.bottom ? 48 : 44,
          onPressed: () => Navigator.of(context).maybePop(),
        ),
        NeoButton(
          label: l10n.commonDone,
          kind: NeoButtonKind.primary,
          height: widget.bottom ? 48 : 44,
          onPressed: _confirm,
        ),
      ],
    );
  }
}

class _ExceptionSheet extends ConsumerStatefulWidget {
  const _ExceptionSheet({required this.bottom, required this.snapshot, required this.existing});

  final bool bottom;
  final ForwardingSnapshot snapshot;
  final ForwardException? existing;

  @override
  ConsumerState<_ExceptionSheet> createState() => _ExceptionSheetState();
}

class _ExceptionSheetState extends ConsumerState<_ExceptionSheet> {
  late final TextEditingController _nameController;
  late final TextEditingController _patternController;
  late final TextEditingController _didController;
  late final TextEditingController _fromController;
  late final TextEditingController _toController;
  late Set<int> _days;
  late String _when;
  late bool _skipHolidays;
  late bool _rebound;
  ForwardTarget? _destination;

  bool _saving = false;
  String? _nameError;
  String? _patternError;
  String? _didError;
  String? _hoursError;
  String? _targetError;
  String? _formError;

  @override
  void initState() {
    super.initState();
    final ex = widget.existing;
    _nameController = TextEditingController(text: ex?.name ?? '');
    _patternController = TextEditingController(text: ex?.callerPattern ?? '');
    _didController = TextEditingController(text: ex?.did ?? '');
    _fromController = TextEditingController(text: ex?.hours.from ?? '');
    _toController = TextEditingController(text: ex?.hours.to ?? '');
    _days = {...?ex?.hours.days};
    _when = ex?.hours.when ?? '';
    _skipHolidays = ex?.hours.skipHolidays ?? false;
    _rebound = ex?.rebound ?? false;
    _destination = ex?.destination ?? const ForwardTarget(kind: 'my_mobile', id: '');
  }

  @override
  void dispose() {
    _nameController.dispose();
    _patternController.dispose();
    _didController.dispose();
    _fromController.dispose();
    _toController.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    final l10n = context.l10n;
    final from = _fromController.text.trim();
    final to = _toController.text.trim();
    if (_when.isEmpty && _hoursInvalid(from, to)) {
      setState(() => _hoursError = l10n.forwardingHoursInvalid);
      return;
    }
    if (_destination == null) {
      setState(() => _targetError = l10n.forwardingTargetMissing);
      return;
    }

    setState(() {
      _saving = true;
      _nameError = null;
      _patternError = null;
      _didError = null;
      _hoursError = null;
      _targetError = null;
      _formError = null;
    });

    final sortedDays = _days.toList()..sort();
    final ex = widget.existing;
    // The office hours, the holidays and the ringing here again are sent only where they are set or
    // were: an older server refuses members it does not know
    final hours = _when.isNotEmpty
        ? ForwardHoursInput(days: const [], from: '', to: '', when: _when)
        : ForwardHoursInput(
            days: sortedDays,
            from: from,
            to: to,
            when: (ex?.hours.when ?? '').isNotEmpty ? '' : null,
            skipHolidays: _skipHolidays || (ex?.hours.skipHolidays ?? false) ? _skipHolidays : null,
          );
    final rebound = _rebound || (ex?.rebound ?? false) ? _rebound : null;
    try {
      if (ex == null) {
        await ref
            .read(forwardingProvider.notifier)
            .createException(
              CreateForwardExceptionBody(
                name: _nameController.text.trim(),
                callerPattern: _patternController.text.trim(),
                did: _didController.text.trim(),
                hours: hours,
                destination: _destination,
                rebound: rebound,
              ),
            );
      } else {
        await ref
            .read(forwardingProvider.notifier)
            .updateException(
              ex.id,
              UpdateForwardExceptionBody(
                position: ex.position,
                name: _nameController.text.trim(),
                callerPattern: _patternController.text.trim(),
                did: _didController.text.trim(),
                hours: hours,
                destination: _destination,
                rebound: rebound,
              ),
            );
      }
      if (mounted) Navigator.of(context).pop();
    } on ApiException catch (e) {
      if (!mounted) return;
      final msg = _errorText(e, l10n);
      setState(() {
        _saving = false;
        switch (e.code) {
          case 'name_invalid':
            _nameError = msg;
          case 'pattern_invalid':
            _patternError = msg;
          case 'phone_number_invalid':
            _didError = msg;
          case 'hours_invalid' || 'department_hours_missing':
            _hoursError = msg;
          case 'forward_target_invalid' || 'forward_target_emergency' || 'forward_target_help_line':
            _targetError = msg;
          default:
            _formError = msg;
        }
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _saving = false;
        _formError = l10n.forwardingSaveFailed;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final buttonHeight = widget.bottom ? 48.0 : 44.0;
    final hasOfficeHours = widget.snapshot.forwarding?.hasOfficeHours ?? false;

    return NeoSheet(
      title: widget.existing == null ? l10n.forwardingExceptionAddTitle : l10n.forwardingExceptionEditTitle,
      bottom: widget.bottom,
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (_formError != null) ...[
            NoticeBox(icon: NeoIcons.problem, text: _formError!),
            const SizedBox(height: NeoSpace.s3),
          ],
          NeoTextField(
            fieldKey: const Key('exception-name-field'),
            label: l10n.forwardingExceptionName,
            hint: l10n.forwardingExceptionNameHint,
            controller: _nameController,
            enabled: !_saving,
            errorText: _nameError,
            onChanged: (_) => setState(() => _nameError = null),
          ),
          const SizedBox(height: NeoSpace.s3),
          NeoTextField(
            fieldKey: const Key('exception-pattern-field'),
            label: l10n.forwardingCallerPattern,
            hint: l10n.forwardingCallerPatternHint,
            controller: _patternController,
            textDirection: TextDirection.ltr,
            enabled: !_saving,
            errorText: _patternError,
            onChanged: (_) => setState(() => _patternError = null),
          ),
          const SizedBox(height: NeoSpace.s3),
          NeoTextField(
            fieldKey: const Key('exception-did-field'),
            label: l10n.forwardingDid,
            hint: l10n.forwardingDidHint,
            controller: _didController,
            keyboardType: TextInputType.phone,
            textDirection: TextDirection.ltr,
            enabled: !_saving,
            errorText: _didError,
            onChanged: (_) => setState(() => _didError = null),
          ),
          GroupLabel(l10n.forwardingHoursTitle),
          if (hasOfficeHours || _when.isNotEmpty) ...[
            const Hairline(),
            for (final when in _hoursWhen)
              OptionRow(
                title: _whenLabel(l10n, when),
                selected: _when == when,
                disabled: _saving,
                onPressed: () => setState(() {
                  _when = when;
                  _hoursError = null;
                }),
              ),
            const SizedBox(height: NeoSpace.s3),
          ],
          if (_when.isEmpty) ...[
            Text(l10n.forwardingHoursNote, style: NeoText.caption.copyWith(color: c.ink2)),
            const SizedBox(height: NeoSpace.s2),
            Wrap(
              spacing: NeoSpace.s1,
              runSpacing: NeoSpace.s1,
              children: [
                for (var day = 1; day <= 7; day++)
                  _DayChip(
                    label: _dayName(l10n, day),
                    selected: _days.contains(day),
                    onPressed: _saving
                        ? null
                        : () => setState(() {
                            if (_days.contains(day)) {
                              _days.remove(day);
                            } else {
                              _days.add(day);
                            }
                            _hoursError = null;
                          }),
                  ),
              ],
            ),
            const SizedBox(height: NeoSpace.s3),
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Expanded(
                  child: NeoTextField(
                    fieldKey: const Key('exception-from-field'),
                    label: l10n.forwardingFrom,
                    hint: '08:00',
                    controller: _fromController,
                    textDirection: TextDirection.ltr,
                    enabled: !_saving,
                    onChanged: (_) => setState(() => _hoursError = null),
                  ),
                ),
                const SizedBox(width: NeoSpace.s3),
                Expanded(
                  child: NeoTextField(
                    fieldKey: const Key('exception-to-field'),
                    label: l10n.forwardingTo,
                    hint: '18:00',
                    controller: _toController,
                    textDirection: TextDirection.ltr,
                    enabled: !_saving,
                    onChanged: (_) => setState(() => _hoursError = null),
                  ),
                ),
              ],
            ),
            if (hasOfficeHours || _skipHolidays)
              LineRow(
                icon: NeoIcons.clock,
                key: const Key('exception-skip-holidays'),
                label: l10n.forwardingSkipHolidays,
                switchValue: _skipHolidays,
                onPressed: _saving ? null : () => setState(() => _skipHolidays = !_skipHolidays),
              ),
          ],
          if (_hoursError != null)
            Padding(
              padding: const EdgeInsets.only(top: NeoSpace.s1),
              child: Semantics(
                liveRegion: true,
                child: Text(_hoursError!, style: NeoText.body.copyWith(color: c.red)),
              ),
            ),
          GroupLabel(l10n.forwardingExceptionDestination),
          const Hairline(),
          Builder(
            builder: (anchor) => NeoRow(
              wrap: true,
              title: l10n.forwardingSendTo,
              subtitle: _targetLabel(l10n, widget.snapshot, _destination),
              trailing: const Icon(NeoIcons.next),
              onPressed: _saving
                  ? null
                  : () async {
                      final picked = await showNeoSheet<_TargetSelection>(
                        context: context,
                        anchor: anchor,
                        builder: (context, bottom) => _TargetPickerSheet(
                          title: l10n.forwardingExceptionDestination,
                          bottom: bottom,
                          initial: _destination,
                          colleagues: widget.snapshot.colleagues,
                          voicemailBoxes: widget.snapshot.voicemailBoxes,
                          places: widget.snapshot.places,
                          allowNone: false,
                          allowBusy: false,
                        ),
                      );
                      if (picked != null && mounted) {
                        setState(() {
                          _destination = picked.target;
                          _targetError = null;
                        });
                      }
                    },
            ),
          ),
          LineRow(
            icon: NeoIcons.redial,
            key: const Key('exception-rebound'),
            label: l10n.forwardingRebound,
            switchValue: _rebound,
            onPressed: _saving ? null : () => setState(() => _rebound = !_rebound),
          ),
          if (_targetError != null)
            Padding(
              padding: const EdgeInsets.only(top: NeoSpace.s1),
              child: Semantics(
                liveRegion: true,
                child: Text(_targetError!, style: NeoText.body.copyWith(color: c.red)),
              ),
            ),
        ],
      ),
      actions: [
        NeoButton(
          label: l10n.cancel,
          height: buttonHeight,
          onPressed: _saving ? null : () => Navigator.of(context).maybePop(),
        ),
        NeoButton(
          label: l10n.forwardingExceptionSave,
          kind: NeoButtonKind.primary,
          height: buttonHeight,
          onPressed: _saving ? null : _save,
        ),
      ],
    );
  }
}

class _DayChip extends StatelessWidget {
  const _DayChip({required this.label, required this.selected, required this.onPressed});

  final String label;
  final bool selected;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return NeoPressable(
      onPressed: onPressed,
      selected: selected,
      builder: (context, state) => Container(
        constraints: const BoxConstraints(minHeight: NeoSize.touch),
        // As wide as its word: the days stand side by side
        child: Center(
          widthFactor: 1,
          heightFactor: 1,
          child: Container(
            constraints: const BoxConstraints(minHeight: 36),
            padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s3),
            decoration: BoxDecoration(
              color: selected ? c.ink : (state.pressed ? c.pressed : null),
              borderRadius: BorderRadius.circular(NeoRadius.round),
              border: state.focused
                  ? Border.all(color: c.focus, width: 2)
                  : Border.all(color: selected ? c.ink : c.lineStrong),
            ),
            child: Center(
              widthFactor: 1,
              heightFactor: 1,
              child: Text(label, style: NeoText.bodyStrong.copyWith(color: selected ? c.inverse : c.ink2)),
            ),
          ),
        ),
      ),
    );
  }
}

String _kindLabel(AppLocalizations l10n, String kind) => switch (kind) {
  'extension' => l10n.forwardingTargetExtension,
  'voicemail' => l10n.forwardingTargetVoicemail,
  'my_mobile' => l10n.forwardingTargetMyMobile,
  'external_number' => l10n.forwardingTargetExternal,
  'busy' => l10n.forwardingTargetBusy,
  'queue' => l10n.forwardingTargetQueue,
  'ring_group' => l10n.forwardingTargetRingGroup,
  'ivr_menu' => l10n.forwardingTargetMenu,
  'call_flow' => l10n.forwardingTargetCallFlow,
  'fax' => l10n.forwardingTargetFax,
  '' => l10n.forwardingTargetNone,
  _ => l10n.forwardingTargetUnknown,
};

/// The places of the phone system offered as a target, in the console's order.
const _placeKinds = ['queue', 'ring_group', 'ivr_menu', 'call_flow', 'fax'];

/// Whether a target of [kind] names a place from the server's list.
bool _isPlace(String kind) =>
    !const ['', 'extension', 'voicemail', 'my_mobile', 'external_number', 'busy'].contains(kind);

/// The office hours an exception can follow instead of days and times.
const _hoursWhen = ['', 'office_hours', 'out_of_office', 'break', 'holiday'];

String _whenLabel(AppLocalizations l10n, String when) => switch (when) {
  'office_hours' => l10n.forwardingWhenOpen,
  'out_of_office' => l10n.forwardingWhenClosed,
  'break' => l10n.forwardingWhenBreak,
  'holiday' => l10n.forwardingWhenHoliday,
  _ => l10n.forwardingWhenTimes,
};

String _targetLabel(AppLocalizations l10n, ForwardingSnapshot snapshot, ForwardTarget? target) {
  if (target == null) return l10n.forwardingTargetNone;
  return switch (target.kind) {
    'extension' => _colleagueText(l10n, snapshot.colleagues, target.id),
    'voicemail' => _boxText(l10n, snapshot.voicemailBoxes, target.id),
    'external_number' => target.id,
    'my_mobile' => l10n.forwardingTargetMyMobile,
    'busy' => l10n.forwardingTargetBusy,
    _ => _placeText(l10n, snapshot.places, target),
  };
}

String _placeText(AppLocalizations l10n, List<PlaceChoice> places, ForwardTarget target) {
  final kind = _kindLabel(l10n, target.kind);
  final found = places.where((p) => p.kind == target.kind && p.id == target.id).firstOrNull;
  if (found == null) return kind;
  final name = found.number.isEmpty ? found.name : l10n.forwardingExtensionOption(found.name, found.number);
  return _placeKinds.contains(target.kind) ? '$kind $name' : name;
}

String _colleagueText(AppLocalizations l10n, List<ColleagueChoice> colleagues, String id) {
  final found = colleagues.where((c) => c.id == id).firstOrNull;
  if (found == null) return id;
  return l10n.forwardingExtensionOption(found.name, found.number);
}

String _boxText(AppLocalizations l10n, List<VoicemailBoxChoice> boxes, String id) {
  final found = boxes.where((b) => b.id == id).firstOrNull;
  if (found == null) return l10n.forwardingBoxUnknown;
  return l10n.forwardingExtensionOption(found.name, found.number);
}

String _dayName(AppLocalizations l10n, int iso) => switch (iso) {
  1 => l10n.dayMonday,
  2 => l10n.dayTuesday,
  3 => l10n.dayWednesday,
  4 => l10n.dayThursday,
  5 => l10n.dayFriday,
  6 => l10n.daySaturday,
  7 => l10n.daySunday,
  _ => '$iso',
};

String _daysSummary(AppLocalizations l10n, List<int> days) {
  final sorted = days.toSet().toList()..sort();
  if (sorted.isEmpty || sorted.length == 7) return l10n.forwardingDaysEvery;
  if (sorted.join(',') == '1,2,3,4,5') return l10n.forwardingDaysWeekdays;
  if (sorted.join(',') == '6,7') return l10n.forwardingDaysWeekend;
  return [for (final d in sorted) _dayName(l10n, d)].join(', ');
}

String _exceptionSummary(AppLocalizations l10n, ForwardingSnapshot snapshot, ForwardException ex) {
  final parts = <String>[
    if (ex.callerPattern.isNotEmpty) l10n.forwardingCallersLine(ex.callerPattern) else l10n.forwardingAllCallersShort,
    if (ex.did.isNotEmpty) l10n.forwardingDidLine(ex.did),
    if (ex.hours.when.isNotEmpty)
      _whenLabel(l10n, ex.hours.when)
    else if (ex.hours.from.isNotEmpty && ex.hours.to.isNotEmpty)
      l10n.forwardingDaysHours(_daysSummary(l10n, ex.hours.days), ex.hours.from, ex.hours.to)
    else if (ex.hours.days.isNotEmpty)
      _daysSummary(l10n, ex.hours.days),
    if (ex.hours.skipHolidays) l10n.forwardingSkipHolidays,
    _targetLabel(l10n, snapshot, ex.destination),
    if (ex.rebound) l10n.forwardingRebound,
  ];
  return parts.join(', ');
}

bool _invalidStatusName(String value) => value.runes.length > 40 || value.runes.any((r) => r < 0x20 || r == 0x7f);

bool _hoursInvalid(String from, String to) {
  if (from.isEmpty && to.isEmpty) return false;
  if (from.isEmpty || to.isEmpty || from == to) return true;
  return !_validClock(from) || !_validClock(to);
}

bool _validClock(String value) {
  final match = RegExp(r'^(\d{2}):(\d{2})$').firstMatch(value);
  if (match == null) return false;
  final hour = int.parse(match.group(1)!);
  final minute = int.parse(match.group(2)!);
  return hour < 24 && minute < 60;
}

String _errorText(ApiException e, AppLocalizations l10n) {
  if (e.message.trim().isNotEmpty) return e.message.trim();
  if (e.status == 403 || e.code == 'permission_denied') return l10n.errorNoPermission;
  if (e.code == 'no_extension') return l10n.forwardingNoExtension;
  if (e.failure == ApiFailure.network) return l10n.errorNetwork;
  return l10n.errorTryAgain;
}
