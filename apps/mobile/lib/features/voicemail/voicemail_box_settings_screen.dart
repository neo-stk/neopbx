import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/api/api_caller.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import 'voicemail_models.dart';
import 'voicemail_providers.dart';

/// Self-service mailbox settings screen: enabled, unanswered calls, mail about
/// new messages (delivery mode and address), dial-in PIN and lockout unlock,
/// and dial-in menu preferences.
class VoicemailBoxSettingsScreen extends ConsumerStatefulWidget {
  const VoicemailBoxSettingsScreen({required this.boxId, super.key});

  final String boxId;

  @override
  ConsumerState<VoicemailBoxSettingsScreen> createState() => _VoicemailBoxSettingsScreenState();
}

class _VoicemailBoxSettingsScreenState extends ConsumerState<VoicemailBoxSettingsScreen> {
  final _mailController = TextEditingController();
  bool _initialized = false;
  bool _enabled = true;
  bool _takeUnanswered = true;
  VoicemailDelivery _delivery = VoicemailDelivery.notify;
  bool _skipPinOwnDevice = false;
  bool _playCallerId = true;
  bool _playReceivedAt = true;
  String _language = '';
  // The settings' updated_at as loaded: the save goes on it (#2440)
  String _version = '';

  bool _saving = false;
  bool _unlocking = false;
  String? _mailError;
  String? _notice;

  @override
  void didUpdateWidget(covariant VoicemailBoxSettingsScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.boxId != widget.boxId) {
      _initialized = false;
      _mailError = null;
      _notice = null;
    }
  }

  void _syncFromBox(VoicemailBox box) {
    if (_initialized) return;
    _initialized = true;
    _enabled = box.enabled;
    _takeUnanswered = box.takeUnanswered;
    _delivery = box.delivery;
    _mailController.text = box.mailAddress;
    _skipPinOwnDevice = box.skipPinOwnDevice;
    _playCallerId = box.playCallerId;
    _playReceivedAt = box.playReceivedAt;
    _language = box.language;
    _version = box.updatedAt;
  }

  @override
  void dispose() {
    _mailController.dispose();
    super.dispose();
  }

  String _deliveryLabel(AppLocalizations l10n, VoicemailDelivery delivery) => switch (delivery) {
    VoicemailDelivery.none => l10n.voicemailDeliveryNone,
    VoicemailDelivery.notify => l10n.voicemailDeliveryNotify,
    VoicemailDelivery.attach => l10n.voicemailDeliveryAttach,
    VoicemailDelivery.attachDelete => l10n.voicemailDeliveryAttachDelete,
  };

  String _languageLabel(AppLocalizations l10n, String code) => switch (code) {
    'en' => l10n.voicemailLanguageEn,
    'de' => l10n.voicemailLanguageDe,
    _ => l10n.voicemailLanguageDefault,
  };

  bool _isValidOptionalMail(String value) {
    final trimmed = value.trim();
    if (trimmed.isEmpty) return true;
    return RegExp(r'^[^@\s]+@[^@\s]+\.[^@\s]+$').hasMatch(trimmed);
  }

  Future<void> _pickDelivery(BuildContext anchor) async {
    await showNeoSheet<void>(
      context: context,
      anchor: anchor,
      builder: (sheetContext, bottom) {
        final l10n = sheetContext.l10n;
        return NeoSheet(
          title: l10n.voicemailSetDelivery,
          bottom: bottom,
          body: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              for (final option in VoicemailDelivery.values)
                OptionRow(
                  key: Key('voicemail_delivery_${option.wire}'),
                  title: _deliveryLabel(l10n, option),
                  selected: _delivery == option,
                  onPressed: () {
                    setState(() => _delivery = option);
                    Navigator.of(sheetContext).pop();
                  },
                ),
            ],
          ),
        );
      },
    );
  }

  Future<void> _pickLanguage(BuildContext anchor) async {
    const options = ['', 'en', 'de'];
    await showNeoSheet<void>(
      context: context,
      anchor: anchor,
      builder: (sheetContext, bottom) {
        final l10n = sheetContext.l10n;
        return NeoSheet(
          title: l10n.voicemailSetLanguage,
          bottom: bottom,
          body: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              for (final code in options)
                OptionRow(
                  key: Key('voicemail_language_${code.isEmpty ? 'default' : code}'),
                  title: _languageLabel(l10n, code),
                  selected: _language == code,
                  onPressed: () {
                    setState(() => _language = code);
                    Navigator.of(sheetContext).pop();
                  },
                ),
            ],
          ),
        );
      },
    );
  }

  Future<void> _openPinSheet(VoicemailBox box) async {
    final l10n = context.l10n;
    final saved = await showNeoSheet<bool>(
      context: context,
      builder: (sheetContext, bottom) => _PinSheet(boxId: box.id, bottom: bottom),
    );
    if (saved == true && mounted) {
      setState(() => _notice = l10n.voicemailPinSaved);
    }
  }

  Future<void> _unlock(VoicemailBox box) async {
    if (_unlocking) return;
    setState(() {
      _unlocking = true;
      _notice = null;
    });
    try {
      await ref.read(voicemailControllerProvider.notifier).unlockBox(box.id);
      if (mounted) setState(() => _notice = context.l10n.voicemailUnlocked);
    } on ApiException catch (e) {
      if (mounted) setState(() => _notice = e.message.isNotEmpty ? e.message : context.l10n.voicemailActionFailed);
    } on Object {
      if (mounted) setState(() => _notice = context.l10n.voicemailActionFailed);
    } finally {
      if (mounted) setState(() => _unlocking = false);
    }
  }

  Future<void> _save(VoicemailBox box) async {
    final mail = _mailController.text.trim();
    if (!_isValidOptionalMail(mail)) {
      setState(() => _mailError = context.l10n.voicemailMailAddressInvalid);
      return;
    }
    setState(() {
      _saving = true;
      _mailError = null;
      _notice = null;
    });
    try {
      final saved = await ref
          .read(voicemailControllerProvider.notifier)
          .saveBoxSettings(
            version: _version.isEmpty ? null : _version,
            box.id,
            VoicemailBoxPatch(
              enabled: _enabled,
              takeUnanswered: box.isShared ? null : _takeUnanswered,
              delivery: _delivery,
              mailAddress: mail,
              skipPinOwnDevice: box.isShared ? null : _skipPinOwnDevice,
              playCallerId: _playCallerId,
              playReceivedAt: _playReceivedAt,
              language: _language,
            ),
          );
      _version = saved.updatedAt;
      if (mounted) setState(() => _notice = context.l10n.voicemailSettingsSaved);
    } on ApiException catch (e) {
      if (e.code == 'changed_meanwhile') {
        // Someone saved the settings since this screen loaded them: show what
        // holds now instead of the person's edits, which would overwrite it
        await ref.read(voicemailControllerProvider.notifier).refresh();
        if (mounted) {
          setState(() {
            _initialized = false;
            _notice = context.l10n.voicemailSettingsChangedMeanwhile;
          });
        }
        return;
      }
      if (mounted) {
        final msg = e.status == 403
            ? context.l10n.voicemailAccessDenied
            : (e.message.isNotEmpty ? e.message : context.l10n.voicemailActionFailed);
        setState(() => _notice = msg);
      }
    } on Object {
      if (mounted) setState(() => _notice = context.l10n.voicemailActionFailed);
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final l10n = context.l10n;
    final now = ref.watch(voicemailClockProvider)();
    final locale = Localizations.localeOf(context).toLanguageTag();
    final vmAsync = ref.watch(voicemailControllerProvider);
    final vmState = vmAsync.isLoading || vmAsync.hasError ? null : vmAsync.value;
    final box = vmState?.boxes.where((b) => b.id == widget.boxId).firstOrNull;
    final canEdit = box != null && (vmState?.access.canChangeBox(box) ?? false);
    if (box != null) _syncFromBox(box);

    return Material(
      color: c.bg,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s5),
            child: PageBar(backLabel: l10n.commonBack),
          ),
          if (_notice != null)
            Padding(
              padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s5, NeoSpace.s2),
              child: NoticeBox(text: _notice!),
            ),
          Expanded(
            child: vmAsync.isLoading
                ? Center(
                    child: SizedBox(
                      width: 24,
                      height: 24,
                      child: CircularProgressIndicator(strokeWidth: 2, color: c.ink2),
                    ),
                  )
                : vmAsync.hasError
                ? Center(
                    child: EmptyState(
                      icon: vmAsync.error is ApiException && (vmAsync.error! as ApiException).status == 403
                          ? NeoIcons.lock
                          : NeoIcons.problem,
                      title: l10n.voicemailTabSettings,
                      text: vmAsync.error is ApiException && (vmAsync.error! as ApiException).status == 403
                          ? l10n.voicemailAccessDenied
                          : l10n.voicemailLoadFailed,
                      action: NeoButton(
                        label: l10n.retry,
                        onPressed: () => ref.invalidate(voicemailControllerProvider),
                      ),
                    ),
                  )
                : box == null
                ? Center(
                    child: EmptyState(
                      icon: NeoIcons.voicemail,
                      title: l10n.voicemailTabSettings,
                      text: l10n.voicemailNoBox,
                    ),
                  )
                : ListView(
                    padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, NeoSpace.s2, NeoSpace.s5, NeoSpace.s6),
                    children: [
                      PageTitle(l10n.voicemailTabSettings, subtitle: Text(box.displayLabel)),
                      const SizedBox(height: NeoSpace.s4),
                      if (!canEdit) ...[
                        NoticeBox(icon: NeoIcons.lock, text: l10n.readOnlyPage),
                        const SizedBox(height: NeoSpace.s3),
                      ],
                      GroupLabel(l10n.voicemailGroupAdmin),
                      LineRow(
                        key: const Key('voicemail_setting_enabled'),
                        icon: NeoIcons.voicemail,
                        label: l10n.voicemailSetEnabled,
                        switchValue: _enabled,
                        onPressed: canEdit ? () => setState(() => _enabled = !_enabled) : null,
                      ),
                      Padding(
                        padding: const EdgeInsets.only(top: NeoSpace.s1, bottom: NeoSpace.s2),
                        child: Text(l10n.voicemailSetEnabledHelp, style: NeoText.caption.copyWith(color: c.ink2)),
                      ),
                      if (!box.isShared) ...[
                        LineRow(
                          key: const Key('voicemail_setting_unanswered'),
                          icon: NeoIcons.call,
                          label: l10n.voicemailSetTakeUnanswered,
                          switchValue: _takeUnanswered,
                          onPressed: canEdit ? () => setState(() => _takeUnanswered = !_takeUnanswered) : null,
                        ),
                        Padding(
                          padding: const EdgeInsets.only(top: NeoSpace.s1, bottom: NeoSpace.s2),
                          child: Text(
                            l10n.voicemailSetTakeUnansweredHelp,
                            style: NeoText.caption.copyWith(color: c.ink2),
                          ),
                        ),
                      ],
                      Builder(
                        builder: (anchor) => NeoRow(
                          key: const Key('voicemail_setting_delivery'),
                          leading: const Icon(NeoIcons.notifications),
                          title: l10n.voicemailSetDelivery,
                          subtitle: _deliveryLabel(l10n, _delivery),
                          trailing: Icon(
                            Directionality.of(context) == TextDirection.rtl ? Icons.chevron_left : NeoIcons.next,
                            color: c.ink2,
                          ),
                          onPressed: canEdit ? () => unawaited(_pickDelivery(anchor)) : null,
                        ),
                      ),
                      Padding(
                        padding: const EdgeInsets.only(top: NeoSpace.s1, bottom: NeoSpace.s3),
                        child: Text(l10n.voicemailSetDeliveryHelp, style: NeoText.caption.copyWith(color: c.ink2)),
                      ),
                      NeoTextField(
                        fieldKey: const Key('voicemail_setting_mail'),
                        label: l10n.voicemailSetMailAddress,
                        hint: l10n.voicemailSetMailAddressHelp,
                        controller: _mailController,
                        keyboardType: TextInputType.emailAddress,
                        textDirection: TextDirection.ltr,
                        enabled: canEdit,
                        errorText: _mailError,
                        onChanged: (_) {
                          if (_mailError != null) setState(() => _mailError = null);
                        },
                      ),
                      const SizedBox(height: NeoSpace.s4),
                      GroupLabel(l10n.voicemailSetPin),
                      if (box.isLocked(now)) ...[
                        NoticeBox(
                          icon: NeoIcons.lock,
                          text:
                              '${l10n.voicemailLockedUntil} ${formatVoicemailWhen(box.lockedUntil!, now: now, todayLabel: l10n.today, yesterdayLabel: l10n.yesterday, locale: locale)}',
                        ),
                        const SizedBox(height: NeoSpace.s2),
                        Align(
                          alignment: AlignmentDirectional.centerStart,
                          child: NeoButton(
                            key: const Key('voicemail_unlock_button'),
                            label: l10n.voicemailUnlock,
                            onPressed: canEdit && !_unlocking ? () => unawaited(_unlock(box)) : null,
                          ),
                        ),
                        const SizedBox(height: NeoSpace.s3),
                      ],
                      NeoRow(
                        key: const Key('voicemail_setting_pin'),
                        leading: const Icon(NeoIcons.lock),
                        title: l10n.voicemailSetPin,
                        subtitle: box.pinSet ? l10n.voicemailPinSetHelp : l10n.voicemailPinUnsetHelp,
                        trailing: Text(
                          box.pinSet ? l10n.voicemailPinChange : l10n.voicemailPinChoose,
                          style: NeoText.bodyStrong.copyWith(color: c.ink2),
                        ),
                        onPressed: canEdit ? () => unawaited(_openPinSheet(box)) : null,
                      ),
                      const SizedBox(height: NeoSpace.s4),
                      GroupLabel(l10n.voicemailGroupMenu),
                      Padding(
                        padding: const EdgeInsets.only(bottom: NeoSpace.s2),
                        child: Text(l10n.voicemailGroupMenuDesc, style: NeoText.body.copyWith(color: c.ink2)),
                      ),
                      if (!box.isShared) ...[
                        LineRow(
                          key: const Key('voicemail_setting_skip_pin'),
                          icon: NeoIcons.deskPhone,
                          label: l10n.voicemailSetSkipPin,
                          switchValue: _skipPinOwnDevice,
                          onPressed: canEdit ? () => setState(() => _skipPinOwnDevice = !_skipPinOwnDevice) : null,
                        ),
                        Padding(
                          padding: const EdgeInsets.only(top: NeoSpace.s1, bottom: NeoSpace.s2),
                          child: Text(l10n.voicemailSetSkipPinHelp, style: NeoText.caption.copyWith(color: c.ink2)),
                        ),
                      ],
                      LineRow(
                        key: const Key('voicemail_setting_play_caller'),
                        icon: NeoIcons.person,
                        label: l10n.voicemailSetPlayCallerId,
                        switchValue: _playCallerId,
                        onPressed: canEdit ? () => setState(() => _playCallerId = !_playCallerId) : null,
                      ),
                      LineRow(
                        key: const Key('voicemail_setting_play_time'),
                        icon: NeoIcons.recent,
                        label: l10n.voicemailSetPlayReceivedAt,
                        switchValue: _playReceivedAt,
                        onPressed: canEdit ? () => setState(() => _playReceivedAt = !_playReceivedAt) : null,
                      ),
                      Builder(
                        builder: (anchor) => NeoRow(
                          key: const Key('voicemail_setting_language'),
                          leading: const Icon(NeoIcons.language),
                          title: l10n.voicemailSetLanguage,
                          subtitle: _languageLabel(l10n, _language),
                          trailing: Icon(
                            Directionality.of(context) == TextDirection.rtl ? Icons.chevron_left : NeoIcons.next,
                            color: c.ink2,
                          ),
                          onPressed: canEdit ? () => unawaited(_pickLanguage(anchor)) : null,
                        ),
                      ),
                      Padding(
                        padding: const EdgeInsets.only(top: NeoSpace.s1, bottom: NeoSpace.s5),
                        child: Text(l10n.voicemailSetLanguageHelp, style: NeoText.caption.copyWith(color: c.ink2)),
                      ),
                      if (canEdit)
                        NeoButton(
                          key: const Key('voicemail_settings_save'),
                          label: l10n.save,
                          kind: NeoButtonKind.primary,
                          expand: true,
                          onPressed: _saving ? null : () => unawaited(_save(box)),
                        ),
                    ],
                  ),
          ),
        ],
      ),
    );
  }
}

class _PinSheet extends ConsumerStatefulWidget {
  const _PinSheet({required this.boxId, required this.bottom});

  final String boxId;
  final bool bottom;

  @override
  ConsumerState<_PinSheet> createState() => _PinSheetState();
}

class _PinSheetState extends ConsumerState<_PinSheet> {
  final _pinController = TextEditingController();
  final _againController = TextEditingController();
  bool _saving = false;
  String? _pinError;
  String? _againError;
  String? _serverError;

  @override
  void dispose() {
    _pinController.dispose();
    _againController.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    final l10n = context.l10n;
    final pin = _pinController.text.trim();
    final again = _againController.text.trim();
    String? pinErr;
    String? againErr;
    if (!isValidPinShape(pin)) {
      pinErr = l10n.voicemailPinInvalid;
    } else if (pin != again) {
      againErr = l10n.voicemailPinMismatch;
    }
    if (pinErr != null || againErr != null) {
      setState(() {
        _pinError = pinErr;
        _againError = againErr;
        _serverError = null;
      });
      return;
    }

    setState(() {
      _saving = true;
      _pinError = null;
      _againError = null;
      _serverError = null;
    });
    try {
      await ref.read(voicemailControllerProvider.notifier).setPin(widget.boxId, pin);
      if (mounted) Navigator.of(context).pop(true);
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
        _saving = false;
        _serverError = e.message.isNotEmpty ? e.message : l10n.voicemailActionFailed;
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _saving = false;
        _serverError = l10n.voicemailActionFailed;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    return NeoSheet(
      title: l10n.voicemailSetPin,
      bottom: widget.bottom,
      actions: [
        NeoButton(label: l10n.cancel, onPressed: _saving ? null : () => Navigator.of(context).pop(false)),
        NeoButton(
          key: const Key('voicemail_pin_save_button'),
          label: l10n.voicemailPinSave,
          kind: NeoButtonKind.primary,
          onPressed: _saving ? null : () => unawaited(_submit()),
        ),
      ],
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(l10n.voicemailPinRules, style: NeoText.body.copyWith(color: c.ink2)),
          const SizedBox(height: NeoSpace.s3),
          if (_serverError != null) ...[NoticeBox(text: _serverError!), const SizedBox(height: NeoSpace.s3)],
          NeoTextField(
            fieldKey: const Key('voicemail_pin_new_field'),
            label: l10n.voicemailPinNew,
            controller: _pinController,
            obscure: true,
            keyboardType: TextInputType.number,
            textDirection: TextDirection.ltr,
            textInputAction: TextInputAction.next,
            enabled: !_saving,
            errorText: _pinError,
            onChanged: (_) {
              if (_pinError != null) setState(() => _pinError = null);
            },
          ),
          const SizedBox(height: NeoSpace.s3),
          NeoTextField(
            fieldKey: const Key('voicemail_pin_again_field'),
            label: l10n.voicemailPinAgain,
            controller: _againController,
            obscure: true,
            keyboardType: TextInputType.number,
            textDirection: TextDirection.ltr,
            textInputAction: TextInputAction.done,
            enabled: !_saving,
            errorText: _againError,
            onChanged: (_) {
              if (_againError != null) setState(() => _againError = null);
            },
            onSubmitted: (_) => unawaited(_submit()),
          ),
        ],
      ),
    );
  }
}
