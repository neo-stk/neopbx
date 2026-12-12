import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/api/api_caller.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../calls/call_providers.dart';
import '../dialpad/number_format.dart';
import '../fax/fax_providers.dart';
import '../fax/fax_sender.dart';
import '../fax/fax_widgets.dart';
import '../shell/home_shell.dart';
import 'contacts_models.dart';
import 'contacts_providers.dart';

/// Detail page for one contact (`/contacts/:id`), shown inside the shell's
/// Contacts branch.
class ContactDetailScreen extends ConsumerWidget {
  const ContactDetailScreen({required this.contactId, super.key});

  final String contactId;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final detailAsync = ref.watch(contactDetailProvider(contactId));
    return ColoredBox(
      color: context.neo.bg,
      child: detailAsync.when(
        loading: () => Column(
          children: [
            Padding(
              padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s5),
              child: PageBar(backLabel: l10n.commonBack, onBack: () => context.pop()),
            ),
            const Expanded(child: Center(child: CircularProgressIndicator(strokeWidth: 2))),
          ],
        ),
        error: (err, _) {
          final forbidden = err is ApiException && err.status == 403;
          final detail = err is ApiException && err.message.trim().isNotEmpty ? err.message.trim() : null;
          return ListView(
            padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s5),
            children: [
              PageBar(backLabel: l10n.commonBack, onBack: () => context.pop()),
              EmptyState(
                icon: forbidden ? NeoIcons.lock : NeoIcons.problem,
                title: l10n.contactsLoadFailed,
                text: forbidden ? (detail ?? '') : (detail ?? l10n.signInErrorUnknown),
                action: forbidden
                    ? null
                    : NeoButton(
                        label: l10n.commonRetry,
                        onPressed: () => ref.invalidate(contactDetailProvider(contactId)),
                      ),
              ),
            ],
          );
        },
        data: (contact) {
          if (contact == null) {
            return ListView(
              padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s5),
              children: [
                PageBar(backLabel: l10n.commonBack, onBack: () => context.pop()),
                EmptyState(icon: NeoIcons.contacts, title: l10n.contactsNotFound, text: l10n.contactsEmptyText),
              ],
            );
          }
          return ContactDetailPane(contact: contact, embedded: false, onBack: () => context.pop());
        },
      ),
    );
  }
}

/// Scrollable contact detail view used both on `/contacts/:id` and in the
/// tablet split-view end pane.
class ContactDetailPane extends ConsumerStatefulWidget {
  const ContactDetailPane({required this.contact, required this.embedded, super.key, this.onBack, this.onClose});

  final ContactRecord contact;
  final bool embedded;
  final VoidCallback? onBack;
  final VoidCallback? onClose;

  @override
  ConsumerState<ContactDetailPane> createState() => _ContactDetailPaneState();
}

class _ContactDetailPaneState extends ConsumerState<ContactDetailPane> {
  String? _notice;

  @override
  void didUpdateWidget(covariant ContactDetailPane oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.contact.id != widget.contact.id) {
      _notice = null;
    }
  }

  Future<void> _copy(String value) async {
    await Clipboard.setData(ClipboardData(text: value));
    if (!mounted) return;
    setState(() => _notice = context.l10n.commonCopied);
  }

  Future<void> _startCall(String number) async {
    await ref.read(callStarterProvider).call(number);
  }

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final l10n = context.l10n;
    final tablet = NeoLayout.of(context).isTablet;
    final contact = widget.contact;
    final primary = contact.primaryCallableNumber;
    final sourceLabel = switch (contact.origin) {
      ContactOrigin.company => l10n.contactsSourceCompany,
      ContactOrigin.personal => l10n.contactsSourcePersonal,
      ContactOrigin.phone => l10n.contactsOnPhone,
    };
    final subtitleParts = [
      if (contact.company.isNotEmpty && contact.company != contact.name) contact.company,
      sourceLabel,
    ].join(', ');

    return ListView(
      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s5, NeoSpace.s7),
      children: [
        if (!widget.embedded)
          PageBar(backLabel: l10n.commonBack, onBack: widget.onBack)
        else
          SizedBox(
            height: 48,
            child: Align(
              alignment: AlignmentDirectional.centerEnd,
              child: widget.onClose == null
                  ? const SizedBox.shrink()
                  : NeoIconButton(icon: NeoIcons.close, label: l10n.close, color: c.ink2, onPressed: widget.onClose),
            ),
          ),
        Row(
          children: [
            Avatar(name: contact.name, size: AvatarSize.medium),
            const SizedBox(width: NeoSpace.s3),
            Expanded(child: PageTitle(contact.name, subtitle: Text(subtitleParts))),
          ],
        ),
        const SizedBox(height: NeoSpace.s4),
        Wrap(
          spacing: NeoSpace.s2,
          runSpacing: NeoSpace.s2,
          children: [
            NeoButton(
              label: l10n.call,
              icon: NeoIcons.call,
              // On a tablet the dial pad already holds the one lime fill.
              kind: tablet ? NeoButtonKind.text : NeoButtonKind.lime,
              onPressed: primary != null ? () => unawaited(_startCall(primary.number)) : null,
            ),
            NeoButton(label: l10n.teamChatAction, icon: NeoIcons.chat, onPressed: () => context.go(HomeTab.chat.path)),
          ],
        ),
        const SizedBox(height: NeoSpace.s4),
        GroupLabel(l10n.teamNumbers),
        const Hairline(),
        for (final entry in contact.numbers)
          _ContactNumberRow(
            displayNumber: formatNumber(entry.number),
            subtitle: _numberKindLabel(l10n, entry.kind),
            callLabel: l10n.dialCallTarget(formatNumber(entry.number)),
            copyLabel: l10n.recentCopyNumber,
            onCall: entry.isFax ? null : () => unawaited(_startCall(entry.number)),
            onCopy: () => unawaited(_copy(formatNumber(entry.number))),
            // A fax number sends a fax, where the account has fax (P81).
            onFax: entry.isFax && ref.watch(faxAvailableProvider)
                ? () => openFaxSender(context, number: entry.number, name: contact.name)
                : null,
            faxLabel: l10n.faxSend,
          ),
        if (_notice != null) ...[const SizedBox(height: NeoSpace.s2), NoticeBox(text: _notice!)],
        if (contact.email.isNotEmpty) ...[
          const SizedBox(height: NeoSpace.s3),
          Container(
            constraints: const BoxConstraints(minHeight: NeoSize.row),
            decoration: BoxDecoration(
              border: Border(bottom: BorderSide(color: c.line)),
            ),
            child: Row(
              children: [
                Expanded(
                  child: Padding(
                    padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s1, vertical: NeoSpace.s2),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      mainAxisAlignment: MainAxisAlignment.center,
                      children: [
                        Text(
                          contact.email,
                          textDirection: TextDirection.ltr,
                          style: NeoText.rowTitle.copyWith(color: c.ink),
                        ),
                        Text(l10n.contactsEmail, style: NeoText.caption.copyWith(color: c.ink2)),
                      ],
                    ),
                  ),
                ),
                NeoIconButton(
                  icon: NeoIcons.copy,
                  label: l10n.contactsEmail,
                  color: c.ink2,
                  onPressed: () => unawaited(_copy(contact.email)),
                ),
              ],
            ),
          ),
        ],
      ],
    );
  }

  static String _numberKindLabel(AppLocalizations l10n, String kind) => switch (kind.trim().toLowerCase()) {
    'mobile' => l10n.contactKindMobile,
    'work' => l10n.contactKindWork,
    'home' => l10n.contactKindHome,
    'fax' => l10n.contactKindFax,
    'other' => l10n.contactKindOther,
    _ => kind.trim(),
  };
}

class _ContactNumberRow extends StatelessWidget {
  const _ContactNumberRow({
    required this.displayNumber,
    required this.subtitle,
    required this.callLabel,
    required this.copyLabel,
    required this.onCall,
    required this.onCopy,
    this.onFax,
    this.faxLabel = '',
  });

  final VoidCallback? onFax;
  final String faxLabel;
  final String displayNumber;
  final String subtitle;
  final String callLabel;
  final String copyLabel;
  final VoidCallback? onCall;
  final VoidCallback onCopy;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final content = Container(
      constraints: const BoxConstraints(minHeight: NeoSize.row),
      padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s1, vertical: NeoSpace.s2),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisAlignment: MainAxisAlignment.center,
        children: [
          Text(
            displayNumber,
            textDirection: TextDirection.ltr,
            style: NeoText.rowTitle.copyWith(color: onCall == null && onFax == null ? c.ink2 : c.ink),
          ),
          if (subtitle.isNotEmpty)
            Text(
              subtitle,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: NeoText.caption.copyWith(color: c.ink2),
            ),
        ],
      ),
    );
    return Container(
      constraints: const BoxConstraints(minHeight: NeoSize.row),
      decoration: BoxDecoration(
        border: Border(bottom: BorderSide(color: c.line)),
      ),
      child: Row(
        children: [
          Expanded(
            child: (onCall ?? onFax) == null
                ? content
                : NeoPressable(
                    onPressed: onCall ?? onFax,
                    semanticLabel: onCall != null ? callLabel : '$faxLabel, $displayNumber',
                    builder: (context, state) =>
                        ColoredBox(color: state.pressed ? c.pressed : Colors.transparent, child: content),
                  ),
          ),
          if (onFax != null)
            NeoIconButton(
              key: ValueKey('contact-fax-$displayNumber'),
              icon: FaxIcons.fax,
              label: faxLabel,
              color: c.ink2,
              onPressed: onFax,
            ),
          NeoIconButton(icon: NeoIcons.copy, label: copyLabel, color: c.ink2, onPressed: onCopy),
        ],
      ),
    );
  }
}
