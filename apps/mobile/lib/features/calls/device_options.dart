import 'package:material_ui/material_ui.dart';

import '../../design/design.dart';
import '../../l10n/l10n.dart';
import 'call_devices.dart';

/// The microphones or the speakers in a sheet, the system's default first.
class DeviceOptions extends StatelessWidget {
  const DeviceOptions({
    required this.devices,
    required this.selected,
    required this.onPicked,
    super.key,
    this.label,
    this.compact = false,
    this.opening,
  });

  /// Above the list where microphones and speakers stand together.
  final String? label;
  final List<CallDevice> devices;

  /// The id in use; null, or one that is gone, is the system's default.
  final String? selected;
  final void Function(CallDevice? device) onPicked;

  /// During a call: lower rows, so that both groups are in sight.
  final bool compact;

  /// The id the calls are being moved to, '' the default; [selected] is in
  /// use until then.
  final String? opening;

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      if (label case final label?)
        Padding(
          padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s1, NeoSpace.s3, NeoSpace.s1, NeoSpace.s1),
          child: Semantics(
            header: true,
            child: Text(
              label,
              style: NeoText.caption.copyWith(color: context.neo.ink2, fontWeight: FontWeight.w500),
            ),
          ),
        ),
      const Hairline(),
      OptionRow(
        title: context.l10n.deviceDefault,
        selected: !devices.any((d) => d.id == selected),
        compact: compact,
        opening: opening == '',
        onPressed: () => onPicked(null),
      ),
      for (final d in devices)
        OptionRow(
          title: d.name,
          selected: d.id == selected,
          compact: compact,
          opening: d.id == opening,
          onPressed: () => onPicked(d),
        ),
    ],
  );
}
