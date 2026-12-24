import 'package:material_ui/material_ui.dart';

import '../icons.dart';
import '../theme.dart';
import 'avatar.dart';
import 'buttons.dart';
import 'pressable.dart';

/// The NeoPBX logo from the branding repository, unchanged, for the theme.
class NeoLogo extends StatelessWidget {
  const NeoLogo({required this.semanticLabel, super.key, this.height = 30});

  final String semanticLabel;
  final double height;

  @override
  Widget build(BuildContext context) {
    final dark = context.neo.brightness == Brightness.dark;
    return Semantics(
      label: semanticLabel,
      image: true,
      child: Image.asset(
        dark ? 'assets/logo/logo-on-dark-128h.png' : 'assets/logo/logo-on-light-128h.png',
        height: height,
        excludeFromSemantics: true,
        filterQuality: FilterQuality.medium,
      ),
    );
  }
}

/// A button that names a choice and opens its sheet: the phone system in the
/// top bar, the status on the dial pad.
class PickerButton extends StatelessWidget {
  const PickerButton({
    required this.label,
    required this.semanticLabel,
    super.key,
    this.leading,
    this.onPressed,
    this.maxLabelWidth = 190,
  });

  final String label;

  /// "Phone system: Fernhill IT. Switch".
  final String semanticLabel;
  final Widget? leading;
  final VoidCallback? onPressed;
  final double maxLabelWidth;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return NeoPressable(
      onPressed: onPressed,
      semanticLabel: semanticLabel,
      builder: (context, state) => Container(
        constraints: const BoxConstraints(minHeight: NeoSize.touch),
        padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s2),
        decoration: BoxDecoration(
          color: state.pressed ? c.pressed : null,
          borderRadius: BorderRadius.circular(NeoRadius.m),
          border: focusRing(context, state),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (leading != null) ...[leading!, const SizedBox(width: NeoSpace.s2)],
            Flexible(
              child: ConstrainedBox(
                constraints: BoxConstraints(maxWidth: maxLabelWidth),
                child: Text(
                  label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: NeoText.bodyStrong.copyWith(color: c.ink),
                ),
              ),
            ),
            const SizedBox(width: NeoSpace.s2),
            Icon(NeoIcons.down, size: 18, color: c.ink2),
          ],
        ),
      ),
    );
  }
}

/// The status button on the dial pad: the presence mark, the status and a
/// chevron.
class StatusButton extends StatelessWidget {
  const StatusButton({required this.kind, required this.label, required this.semanticLabel, super.key, this.onPressed});

  final PresenceKind kind;
  final String label;
  final String semanticLabel;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) => PickerButton(
    label: label,
    semanticLabel: semanticLabel,
    leading: PresenceMark(kind: kind),
    onPressed: onPressed,
    maxLabelWidth: 160,
  );
}

/// The top bar: the logo, the phone system switcher and the gear. 56 high
/// with a hairline under it.
class NeoTopBar extends StatelessWidget implements PreferredSizeWidget {
  const NeoTopBar({required this.logoLabel, super.key, this.system, this.settings});

  final String logoLabel;

  /// The phone system switcher; left out on the first run.
  final Widget? system;

  /// The gear; left out on the first run.
  final Widget? settings;

  @override
  Size get preferredSize => const Size.fromHeight(56);

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Container(
      height: 56,
      decoration: BoxDecoration(
        color: c.bg,
        border: Border(bottom: BorderSide(color: c.line)),
      ),
      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s3, 0),
      child: Row(
        children: [
          NeoLogo(semanticLabel: logoLabel, height: 25),
          if (system != null) ...[
            const SizedBox(width: NeoSpace.s2),
            Expanded(
              child: Align(alignment: AlignmentDirectional.centerEnd, child: system),
            ),
          ] else
            const Spacer(),
          if (settings != null) ...[const SizedBox(width: NeoSpace.s2), settings!],
        ],
      ),
    );
  }
}

/// Numeric unread or missed count pill styled in Quiet's ink on inverse.
class NeoCountPill extends StatelessWidget {
  const NeoCountPill({required this.count, super.key, this.semanticLabel});

  final int count;
  final String? semanticLabel;

  static String formatCount(int count) => count > 99 ? '99+' : '$count';

  @override
  Widget build(BuildContext context) {
    if (count <= 0) return const SizedBox.shrink();
    final c = context.neo;
    final text = formatCount(count);
    return Semantics(
      label: semanticLabel,
      excludeSemantics: semanticLabel != null,
      child: DecoratedBox(
        decoration: BoxDecoration(color: c.ink, borderRadius: BorderRadius.circular(NeoRadius.round)),
        child: ConstrainedBox(
          constraints: const BoxConstraints(minWidth: 18, minHeight: 18),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
            child: Center(
              widthFactor: 1,
              heightFactor: 1,
              child: Text(
                text,
                maxLines: 1,
                textScaler: MediaQuery.textScalerOf(context).clamp(maxScaleFactor: 1.25),
                style: NeoText.caption.copyWith(color: c.inverse, fontWeight: FontWeight.w600, height: 1.2),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// One place of the tab bar.
@immutable
class NeoTab {
  const NeoTab({required this.icon, required this.label, this.badgeCount = 0, this.badgeKey, this.semanticLabel});

  final IconData icon;
  final String label;

  /// Count drawn as a compact pill on the icon when greater than zero.
  final int badgeCount;

  /// Optional key placed on the rendered [NeoCountPill] when [badgeCount] > 0.
  final Key? badgeKey;

  /// Screen reader label for the tab button; defaults to [label].
  final String? semanticLabel;
}

/// The tab bar at the bottom of the phone: the current tab is in ink and 600
/// with a 24 by 2 px mark on its top edge. Fits up to six tabs on a 320 px
/// wide phone while keeping each touch target at least 48 by 48 px.
class NeoTabBar extends StatelessWidget {
  const NeoTabBar({required this.tabs, required this.current, required this.onSelected, super.key});

  final List<NeoTab> tabs;

  /// The current tab, or null while a call or settings cover the tabs.
  final int? current;
  final ValueChanged<int> onSelected;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Container(
      decoration: BoxDecoration(
        color: c.bg,
        border: Border(top: BorderSide(color: c.line)),
      ),
      padding: EdgeInsets.only(
        left: NeoSpace.s1,
        right: NeoSpace.s1,
        bottom: NeoSpace.s1 + MediaQuery.viewPaddingOf(context).bottom,
      ),
      child: Semantics(
        container: true,
        explicitChildNodes: true,
        child: Row(
          children: [
            for (var i = 0; i < tabs.length; i++)
              Expanded(
                child: NeoPressable(
                  onPressed: () => onSelected(i),
                  selected: i == current,
                  semanticLabel: tabs[i].semanticLabel ?? tabs[i].label,
                  builder: (context, state) {
                    final on = i == current;
                    final tab = tabs[i];
                    return Container(
                      constraints: const BoxConstraints(minHeight: 59),
                      decoration: BoxDecoration(border: focusRing(context, state)),
                      child: Stack(
                        alignment: Alignment.topCenter,
                        children: [
                          if (on) Positioned(top: -1, child: Container(width: 24, height: 2, color: c.ink)),
                          Padding(
                            padding: const EdgeInsets.symmetric(horizontal: 2, vertical: NeoSpace.s2),
                            child: Column(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                Stack(
                                  clipBehavior: Clip.none,
                                  children: [
                                    Icon(tab.icon, size: 24, color: on ? c.ink : c.ink2),
                                    if (tab.badgeCount > 0)
                                      PositionedDirectional(
                                        top: -4,
                                        end: -10,
                                        child: NeoCountPill(key: tab.badgeKey, count: tab.badgeCount),
                                      ),
                                  ],
                                ),
                                const SizedBox(height: 2),
                                // Tab labels grow to 150 %; more would push the
                                // icons off the bar. A word wider than its tab
                                // ("Contacts" on a 320 px phone) is drawn
                                // smaller rather than cut.
                                FittedBox(
                                  fit: BoxFit.scaleDown,
                                  child: Text(
                                    tab.label,
                                    maxLines: 1,
                                    softWrap: false,
                                    textAlign: TextAlign.center,
                                    textScaler: MediaQuery.textScalerOf(context).clamp(maxScaleFactor: 1.5),
                                    style: NeoText.caption.copyWith(
                                      color: on ? c.ink : c.ink2,
                                      fontWeight: on ? FontWeight.w600 : FontWeight.w400,
                                    ),
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ],
                      ),
                    );
                  },
                ),
              ),
          ],
        ),
      ),
    );
  }
}

/// The tabs over the list column on a tablet: Team, Contacts, Recent, Chat, Voicemail.
class NeoListTabs extends StatelessWidget {
  const NeoListTabs({
    required this.tabs,
    required this.current,
    required this.onSelected,
    super.key,
    this.badges = const [],
    this.badgeKeys = const [],
    this.semanticLabels = const [],
  });

  final List<String> tabs;
  final int current;
  final ValueChanged<int> onSelected;
  final List<int> badges;
  final List<Key?> badgeKeys;
  final List<String?> semanticLabels;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Container(
      width: double.infinity,
      decoration: BoxDecoration(
        border: Border(bottom: BorderSide(color: c.line)),
      ),
      padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s3),
      child: SingleChildScrollView(
        scrollDirection: Axis.horizontal,
        child: Row(
          children: [
            for (var i = 0; i < tabs.length; i++)
              Builder(
                builder: (context) {
                  final badge = i < badges.length ? badges[i] : 0;
                  final badgeKey = i < badgeKeys.length ? badgeKeys[i] : null;
                  final sem = (i < semanticLabels.length ? semanticLabels[i] : null) ?? tabs[i];
                  return NeoPressable(
                    onPressed: () => onSelected(i),
                    selected: i == current,
                    semanticLabel: sem,
                    builder: (context, state) => Container(
                      constraints: const BoxConstraints(minHeight: 48),
                      padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s3),
                      alignment: Alignment.center,
                      decoration: BoxDecoration(
                        border: state.focused
                            ? Border.all(color: c.focus, width: 2)
                            : Border(bottom: BorderSide(color: i == current ? c.ink : Colors.transparent, width: 2)),
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Text(
                            tabs[i],
                            style: NeoText.bodyStrong.copyWith(
                              color: i == current ? c.ink : c.ink2,
                              fontWeight: i == current ? FontWeight.w600 : FontWeight.w500,
                            ),
                          ),
                          if (badge > 0) ...[
                            const SizedBox(width: NeoSpace.s2),
                            NeoCountPill(key: badgeKey, count: badge),
                          ],
                        ],
                      ),
                    ),
                  );
                },
              ),
          ],
        ),
      ),
    );
  }
}

/// The page bar of a detail page: Back on the phone.
class PageBar extends StatelessWidget {
  const PageBar({required this.backLabel, super.key, this.onBack});

  final String backLabel;
  final VoidCallback? onBack;

  @override
  Widget build(BuildContext context) => SizedBox(
    height: 48,
    child: Align(
      alignment: AlignmentDirectional.centerStart,
      child: Transform.translate(
        offset: Offset((Directionality.of(context) == TextDirection.rtl ? 1 : -1) * NeoSpace.s3, 0),
        child: NeoIconButton(
          icon: Directionality.of(context) == TextDirection.rtl ? Icons.arrow_forward : NeoIcons.back,
          label: backLabel,
          onPressed: onBack ?? () => Navigator.of(context).maybePop(),
        ),
      ),
    ),
  );
}

/// The "Back to the call" strip on top of a tab while a call is up: tint
/// background, a 2 px lime rule on its top edge.
class ReturnToCallStrip extends StatelessWidget {
  const ReturnToCallStrip({required this.name, required this.time, required this.label, super.key, this.onPressed});

  final String name;
  final String time;
  final String label;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return NeoPressable(
      onPressed: onPressed,
      builder: (context, state) => Container(
        constraints: const BoxConstraints(minHeight: 48),
        padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s3, 0),
        // A plain row with a hairline under it: no tint, no coloured edge.
        decoration: BoxDecoration(
          color: state.pressed ? c.pressed : null,
          border: Border(bottom: BorderSide(color: c.line)),
        ),
        child: Row(
          children: [
            Expanded(
              child: Text(
                name,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: NeoText.bodyStrong.copyWith(color: c.ink),
              ),
            ),
            const SizedBox(width: NeoSpace.s2),
            Text(time, style: NeoText.bodyStrong.copyWith(color: c.ink2)),
            const SizedBox(width: NeoSpace.s2),
            Flexible(
              child: Text(
                label,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: NeoText.body.copyWith(color: c.ink2),
              ),
            ),
            Icon(NeoIcons.next, color: c.ink2),
          ],
        ),
      ),
    );
  }
}
