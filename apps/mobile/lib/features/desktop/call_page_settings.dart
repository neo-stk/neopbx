import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../design/design.dart';
import '../../l10n/l10n.dart';
import 'call_page.dart';
import 'policy.dart';

/// Settings' page for incoming calls: the address, and whether it opens
/// when a call rings or once it is answered.
class CallPageSettingsView extends ConsumerStatefulWidget {
  const CallPageSettingsView({super.key});

  @override
  ConsumerState<CallPageSettingsView> createState() => _CallPageSettingsViewState();
}

class _CallPageSettingsViewState extends ConsumerState<CallPageSettingsView> {
  final _field = TextEditingController();
  bool _filled = false;
  bool _invalid = false;

  @override
  void dispose() {
    _field.dispose();
    super.dispose();
  }

  void _changed(String text) {
    final ok = readCallPage(text) != null;
    setState(() => _invalid = !ok);
    if (ok) unawaited(ref.read(callPageSettingsProvider.notifier).setTemplate(text));
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final settings = ref.watch(callPageSettingsProvider).value;
    if (settings == null) return const SizedBox.shrink();
    if (!_filled) {
      _filled = true;
      _field.text = settings.template;
    }
    final fixed = (ref.watch(desktopPolicyProvider).value ?? DesktopPolicy.none).callPage != null;
    final controller = ref.read(callPageSettingsProvider.notifier);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        // The field's own label is the heading: no second one above it.
        const SizedBox(height: NeoSpace.s5),
        NeoTextField(
          fieldKey: const ValueKey('desktop-call-page'),
          label: l10n.desktopCallPageTitle,
          hint: 'https://crm.example.com/search?number={number}',
          controller: _field,
          keyboardType: TextInputType.url,
          textDirection: TextDirection.ltr,
          enabled: !fixed,
          errorText: _invalid ? l10n.desktopCallPageInvalid('{number}') : null,
          onChanged: _changed,
          onSubmitted: _changed,
        ),
        Padding(
          padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
          child: Text(
            fixed ? l10n.desktopPolicySet : l10n.desktopCallPageHint('{number}'),
            style: NeoText.caption.copyWith(color: context.neo.ink2),
          ),
        ),
        if (settings.template.isNotEmpty)
          for (final when in CallPageWhen.values)
            OptionRow(
              key: ValueKey('desktop-call-page-${when.name}'),
              title: when == CallPageWhen.ringing ? l10n.desktopCallPageRinging : l10n.desktopCallPageAnswered,
              selected: settings.when == when,
              onPressed: fixed ? null : () => unawaited(controller.setWhen(when)),
            ),
      ],
    );
  }
}
