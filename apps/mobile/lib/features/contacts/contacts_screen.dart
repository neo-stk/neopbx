import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/api/api_caller.dart';
import '../../core/platform/desktop_platform.dart';
import '../../core/platform/device_contacts.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../dialpad/number_format.dart';
import '../recent/recent_screen.dart';
import '../settings/settings_providers.dart';
import 'contact_detail_screen.dart';
import 'contacts_models.dart';
import 'contacts_providers.dart';

/// Contacts tab: the phone system's company and personal phonebooks with
/// search, plus a second section for the phone's own contacts whose permission
/// is requested only when opened.
class ContactsScreen extends ConsumerStatefulWidget {
  const ContactsScreen({super.key});

  @override
  ConsumerState<ContactsScreen> createState() => _ContactsScreenState();
}

class _ContactsScreenState extends ConsumerState<ContactsScreen> {
  final _searchController = TextEditingController();

  @override
  void dispose() {
    _searchController.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final contactsAsync = ref.watch(contactsProvider);

    return contactsAsync.when(
      loading: () => const Center(child: CircularProgressIndicator(strokeWidth: 2)),
      error: (err, _) {
        final forbidden = err is ApiException && err.status == 403;
        final detail = err is ApiException && err.message.trim().isNotEmpty ? err.message.trim() : null;
        return TabPage(
          child: EmptyState(
            icon: forbidden ? NeoIcons.lock : NeoIcons.problem,
            title: l10n.contactsLoadFailed,
            text: forbidden ? (detail ?? '') : (detail ?? l10n.signInErrorUnknown),
            action: forbidden
                ? null
                : NeoButton(label: l10n.commonRetry, onPressed: () => ref.invalidate(contactsProvider)),
          ),
        );
      },
      data: (state) => LayoutBuilder(
        builder: (context, constraints) {
          final split = constraints.maxWidth >= 600;
          final list = _ContactsListPane(
            state: state,
            searchController: _searchController,
            split: split,
            onSelect: (contact) {
              if (split) {
                ref.read(contactsProvider.notifier).selectContact(contact.id);
              } else {
                unawaited(context.push('/contacts/${Uri.encodeComponent(contact.id)}'));
              }
            },
          );
          if (!split) return list;
          final active = state.activeList;
          final selectedId = state.selectedContactId ?? active.firstOrNull?.id;
          final selected = selectedId == null ? null : state.byId(selectedId);
          return Row(
            children: [
              Expanded(flex: 5, child: list),
              VerticalDivider(width: 1, thickness: 1, color: context.neo.line),
              Expanded(
                flex: 6,
                child: selected == null
                    ? const SizedBox.shrink()
                    : ContactDetailPane(
                        contact: selected,
                        embedded: true,
                        onClose: () => ref.read(contactsProvider.notifier).selectContact(null),
                      ),
              ),
            ],
          );
        },
      ),
    );
  }
}

class _ContactsListPane extends ConsumerWidget {
  const _ContactsListPane({
    required this.state,
    required this.searchController,
    required this.split,
    required this.onSelect,
  });

  final ContactsState state;
  final TextEditingController searchController;
  final bool split;
  final ValueChanged<ContactRecord> onSelect;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.neo;
    final l10n = context.l10n;
    final notifier = ref.read(contactsProvider.notifier);
    final selectedId = split ? (state.selectedContactId ?? state.activeList.firstOrNull?.id) : null;
    final showSearch =
        (state.section == ContactsSection.phonebook && (!state.phonebook.isEmpty || state.query.isNotEmpty)) ||
        (state.section == ContactsSection.phone &&
            state.phonePermission == ContactsPermission.granted &&
            (state.phoneContacts.isNotEmpty || state.query.isNotEmpty));

    final content = <Widget>[
      // A computer has no address book the app reads: the phonebook alone,
      // without a choice of one (#1194).
      if (!isDesktopPlatform)
        FilterChips<ContactsSection>(
          values: ContactsSection.values,
          selected: state.section,
          labelOf: (s) => switch (s) {
            ContactsSection.phonebook => l10n.contactsPhonebook,
            ContactsSection.phone => l10n.contactsOnPhone,
          },
          onChanged: (s) => unawaited(notifier.setSection(s)),
        ),
      // On a computer the column's own field searches the contacts (one
      // search field per screen).
      if (showSearch && !isDesktopPlatform) ...[
        const SizedBox(height: NeoSpace.s2),
        NeoTextField(
          label: l10n.contactsSearch,
          controller: searchController,
          icon: NeoIcons.search,
          onChanged: notifier.setQuery,
        ),
      ],
    ];

    if (state.section == ContactsSection.phonebook) {
      final company = state.filteredCompany;
      final personal = state.filteredPersonal;
      if (state.phonebook.isEmpty && state.query.trim().isEmpty) {
        content.add(EmptyState(icon: NeoIcons.contacts, title: l10n.contactsEmptyTitle, text: l10n.contactsEmptyText));
      } else if (company.isEmpty && personal.isEmpty) {
        content.add(
          Padding(
            padding: const EdgeInsets.symmetric(vertical: NeoSpace.s6),
            child: Text(
              l10n.contactsNoMatch,
              textAlign: TextAlign.center,
              style: NeoText.body.copyWith(color: c.ink2),
            ),
          ),
        );
      } else {
        if (company.isNotEmpty) {
          content.addAll([
            GroupLabel(l10n.contactsCompany),
            const Hairline(),
            for (final contact in company)
              _ContactRow(contact: contact, selected: contact.id == selectedId, onPressed: () => onSelect(contact)),
          ]);
        }
        if (personal.isNotEmpty) {
          content.addAll([
            GroupLabel(l10n.contactsPersonal),
            const Hairline(),
            for (final contact in personal)
              _ContactRow(contact: contact, selected: contact.id == selectedId, onPressed: () => onSelect(contact)),
          ]);
        }
        if (state.phonebook.hasMore) {
          content.add(
            Padding(
              padding: const EdgeInsets.only(top: NeoSpace.s4),
              child: Text(
                l10n.contactsMoreThanShown('${state.phonebook.shownCount}'),
                style: NeoText.caption.copyWith(color: c.ink2),
              ),
            ),
          );
        }
      }
    } else {
      // Second section: the phone's own contacts, with its own permission prompt.
      if (state.phoneLoading || state.phonePermission == null) {
        content.add(
          const Padding(
            padding: EdgeInsets.symmetric(vertical: NeoSpace.s7),
            child: Center(child: CircularProgressIndicator(strokeWidth: 2)),
          ),
        );
      } else if (state.phonePermission != ContactsPermission.granted) {
        final permanent = state.phonePermission == ContactsPermission.permanentlyDenied;
        content.add(
          EmptyState(
            icon: NeoIcons.contacts,
            title: l10n.contactsPermissionTitle,
            text: permanent ? l10n.contactsPermissionDeniedText : l10n.contactsPermissionText,
            action: permanent
                ? NeoButton(
                    label: l10n.callMicOpen,
                    kind: NeoButtonKind.primary,
                    onPressed: () => unawaited(ref.read(permissionsProvider.notifier).openAppSettings()),
                  )
                : NeoButton(
                    label: l10n.contactsPermissionAllow,
                    kind: NeoButtonKind.primary,
                    onPressed: () => unawaited(notifier.requestPhonePermission()),
                  ),
          ),
        );
      } else {
        final phone = state.filteredPhoneContacts;
        if (state.phoneContacts.isEmpty && state.query.trim().isEmpty) {
          content.add(
            EmptyState(icon: NeoIcons.contacts, title: l10n.contactsPhoneEmptyTitle, text: l10n.contactsPhoneEmptyText),
          );
        } else if (phone.isEmpty) {
          content.add(
            Padding(
              padding: const EdgeInsets.symmetric(vertical: NeoSpace.s6),
              child: Text(
                l10n.contactsNoMatch,
                textAlign: TextAlign.center,
                style: NeoText.body.copyWith(color: c.ink2),
              ),
            ),
          );
        } else {
          content.addAll([
            GroupLabel(l10n.contactsOnPhone),
            const Hairline(),
            for (final contact in phone)
              _ContactRow(contact: contact, selected: contact.id == selectedId, onPressed: () => onSelect(contact)),
          ]);
        }
      }
    }

    return RefreshIndicator(
      color: c.ink,
      backgroundColor: c.raised,
      onRefresh: () async {
        try {
          await notifier.refresh();
        } on Object {
          if (!context.mounted) return;
          ScaffoldMessenger.maybeOf(context)?.showSnackBar(SnackBar(content: Text(l10n.contactsLoadFailed)));
        }
      },
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, NeoSpace.s3, NeoSpace.s5, NeoSpace.s7),
        children: content,
      ),
    );
  }
}

class _ContactRow extends StatelessWidget {
  const _ContactRow({required this.contact, required this.selected, required this.onPressed});

  final ContactRecord contact;
  final bool selected;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    final primary = contact.primaryCallableNumber ?? contact.numbers.firstOrNull;
    final formatted = primary == null ? '' : formatNumber(primary.number);
    final company = contact.company.isNotEmpty && contact.company != contact.name ? contact.company : '';
    final subtitle = [company, formatted].where((t) => t.isNotEmpty).join(', ');

    return NeoRow(
      leading: Avatar(name: contact.name),
      title: contact.name,
      // The company may be cut at its end; the number is whole or not there.
      subtitleWidget: subtitle.isEmpty ? null : NumberLine(before: company, number: formatted),
      tooltip: isDesktopPlatform ? contact.name : null,
      trailing: const Icon(NeoIcons.next),
      selected: selected,
      semanticLabel: subtitle.isEmpty ? contact.name : '${contact.name}, $subtitle',
      onPressed: onPressed,
    );
  }
}
