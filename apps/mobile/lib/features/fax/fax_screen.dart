import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/api/api_caller.dart';
import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../desktop/fax_printer/printout_widgets.dart';
import 'fax_models.dart';
import 'fax_providers.dart';
import 'fax_reader.dart';
import 'fax_widgets.dart';

/// Where the list and the opened fax sit side by side.
const faxSplitWidth = 720.0;

/// The Fax view: received and sent faxes of the person's boxes in one list,
/// newest first, with a search and, for someone who reads more than one
/// box, a box filter. A fax opens with its pages large; on a wide screen
/// beside the list.
class FaxScreen extends ConsumerStatefulWidget {
  const FaxScreen({super.key});

  @override
  ConsumerState<FaxScreen> createState() => _FaxScreenState();
}

class _FaxScreenState extends ConsumerState<FaxScreen> {
  final _search = TextEditingController();
  String? _openId;

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  void _open(FaxItem f, {required bool wide}) {
    if (wide) {
      setState(() => _openId = f.id);
    } else {
      unawaited(context.push('/fax/${Uri.encodeComponent(f.id)}'));
    }
  }

  Future<void> _selectBox(String? id) async {
    final loaded = await ref.read(faxControllerProvider.notifier).selectBox(id);
    if (loaded || !mounted) return;
    ScaffoldMessenger.maybeOf(context)?.showSnackBar(SnackBar(content: Text(context.l10n.faxLoadFailed)));
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final async = ref.watch(faxListProvider);
    final controller = ref.read(faxControllerProvider.notifier);

    if (async.isLoading && !async.hasValue) {
      return Center(
        child: Semantics(
          label: l10n.tabsFax,
          child: SizedBox(width: 24, height: 24, child: CircularProgressIndicator(strokeWidth: 2, color: c.ink2)),
        ),
      );
    }
    if (async.hasError && !async.hasValue) {
      final e = async.error;
      return _Centered(
        child: EmptyState(
          icon: e is ApiException && e.status == 403 ? NeoIcons.lock : NeoIcons.problem,
          title: l10n.faxLoadFailed,
          text: '',
          action: NeoButton(label: l10n.commonRetry, onPressed: controller.retryLoad),
        ),
      );
    }
    final data = async.value!;
    if (data.boxes.isEmpty) {
      return _Centered(
        child: EmptyState(
          key: const ValueKey('fax-no-box'),
          icon: FaxIcons.fax,
          title: l10n.faxNoBoxTitle,
          text: l10n.faxNoBoxText,
        ),
      );
    }

    return LayoutBuilder(
      builder: (context, box) {
        final scale = MediaQuery.textScalerOf(context).scale(1);
        final wide = box.maxWidth >= faxSplitWidth && box.maxWidth / scale >= 600;
        final visible = data.visible;
        final open = wide ? (data.items.where((f) => f.id == _openId).firstOrNull ?? visible.firstOrNull) : null;
        final list = _FaxList(
          data: data,
          visible: visible,
          search: _search,
          selectedId: open?.id,
          onOpen: (f) => _open(f, wide: wide),
          onSearch: controller.setQuery,
          onBox: (id) => unawaited(_selectBox(id)),
          onRefresh: controller.refresh,
          onMore: controller.loadMore,
          clock: ref.watch(faxClockProvider),
        );
        if (!wide) return list;
        return Row(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            SizedBox(width: (box.maxWidth * 0.4).clamp(300, 420), child: list),
            VerticalDivider(width: 1, thickness: 1, color: c.line),
            Expanded(
              child: open == null
                  ? const SizedBox.shrink()
                  : FaxReader(key: ValueKey('reader-${open.id}'), faxId: open.id, embedded: true),
            ),
          ],
        );
      },
    );
  }
}

class _Centered extends StatelessWidget {
  const _Centered({required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, box) => SingleChildScrollView(
      child: ConstrainedBox(
        constraints: BoxConstraints(minHeight: box.maxHeight, minWidth: box.maxWidth),
        child: Align(alignment: Alignment.topCenter, child: child),
      ),
    ),
  );
}

class _FaxList extends StatelessWidget {
  const _FaxList({
    required this.data,
    required this.visible,
    required this.search,
    required this.onOpen,
    required this.onSearch,
    required this.onBox,
    required this.onRefresh,
    required this.onMore,
    required this.clock,
    this.selectedId,
  });

  final DateTime Function() clock;

  final FaxState data;
  final List<FaxItem> visible;
  final TextEditingController search;
  final String? selectedId;
  final ValueChanged<FaxItem> onOpen;
  final ValueChanged<String> onSearch;
  final ValueChanged<String?> onBox;
  final Future<void> Function() onRefresh;
  final Future<void> Function() onMore;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final now = clock();
    final compact = MediaQuery.sizeOf(context).width / MediaQuery.textScalerOf(context).scale(1) < 340;
    final head = Padding(
      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, NeoSpace.s2, NeoSpace.s3, NeoSpace.s2),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          Row(
            children: [
              Expanded(
                child: NeoTextField(
                  key: const ValueKey('fax-search'),
                  label: l10n.faxSearch,
                  // Short enough beside New fax on the smallest phone
                  hint: l10n.faxSearch,
                  icon: NeoIcons.search,
                  controller: search,
                  onChanged: onSearch,
                  textInputAction: TextInputAction.search,
                ),
              ),
              const SizedBox(width: NeoSpace.s2),
              // Where the words do not fit beside the search, the plus alone.
              if (compact)
                NeoIconButton(
                  key: const ValueKey('fax-new'),
                  icon: NeoIcons.plus,
                  label: l10n.faxNew,
                  disc: true,
                  onPressed: () => unawaited(context.push('/fax/new')),
                )
              else
                NeoButton(
                  key: const ValueKey('fax-new'),
                  label: l10n.faxNew,
                  icon: NeoIcons.plus,
                  kind: NeoButtonKind.fill,
                  onPressed: () => unawaited(context.push('/fax/new')),
                ),
            ],
          ),
          if (isDesktopPlatform) const WaitingPrintouts(),
          if (data.filterBoxes)
            FilterChips<String?>(
              key: const ValueKey('fax-box-filter'),
              values: [null, for (final b in data.boxes) b.id],
              selected: data.boxId,
              labelOf: (id) => id == null
                  ? l10n.faxAllBoxes
                  : (() {
                      final b = data.boxes.firstWhere((b) => b.id == id);
                      return b.personal ? l10n.faxMyBox : b.name;
                    })(),
              onChanged: onBox,
            ),
        ],
      ),
    );

    final Widget body;
    if (visible.isEmpty) {
      body = ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        children: [
          EmptyState(
            key: const ValueKey('fax-empty'),
            icon: FaxIcons.fax,
            title: data.query.trim().isEmpty ? l10n.faxNone : l10n.faxNoneFound,
            text: '',
          ),
        ],
      );
    } else {
      body = NotificationListener<ScrollNotification>(
        onNotification: (n) {
          if (n.metrics.extentAfter < 400) unawaited(onMore());
          return false;
        },
        child: ListView.builder(
          key: const ValueKey('fax-list'),
          physics: const AlwaysScrollableScrollPhysics(),
          itemCount: visible.length + (data.loadingMore ? 1 : 0),
          itemBuilder: (context, i) {
            if (i >= visible.length) {
              return Padding(
                padding: const EdgeInsets.all(NeoSpace.s4),
                child: Center(
                  child: SizedBox(
                    width: 20,
                    height: 20,
                    child: CircularProgressIndicator(strokeWidth: 2, color: c.ink2),
                  ),
                ),
              );
            }
            final f = visible[i];
            return FaxRow(fax: f, now: now, selected: f.id == selectedId, onPressed: () => onOpen(f));
          },
        ),
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        head,
        Expanded(
          child: RefreshIndicator(color: c.ink, backgroundColor: c.raised, onRefresh: onRefresh, child: body),
        ),
      ],
    );
  }
}
