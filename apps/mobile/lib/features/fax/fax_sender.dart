import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show ProviderListenable;
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../app/router.dart';
import '../../core/api/api_caller.dart';
import '../../core/phone_systems/phone_system.dart';
import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../calls/call_providers.dart';
import '../contacts/contacts_providers.dart';
import '../desktop/fax_printer/printer_controller.dart';
import '../desktop/strip/strip_state.dart';
import '../dialpad/number_format.dart';
import '../settings/settings_providers.dart';
import 'fax_files.dart';
import 'fax_models.dart';
import 'fax_progress.dart';
import 'fax_providers.dart';
import 'fax_scan.dart';
import 'fax_widgets.dart';

/// Documents handed to the next sender that opens: a printout of the
/// desktop's fax printer, a file shared to the app. Taken once.
final faxSenderSeedProvider = NotifierProvider<FaxSenderSeed, FaxSenderSeedValue?>(FaxSenderSeed.new);
final openFaxDraftsProvider = Provider((ref) => <Object>{});

class FaxSenderSeedValue {
  const FaxSenderSeedValue({
    required this.documents,
    this.onDone,
    this.onDetached,
    this.printoutId,
    this.systemId,
    this.recipient,
    this.boxId,
  });

  final List<FaxDocument> documents;
  final String? printoutId;
  final String? systemId;
  final FaxContact? recipient;
  final String? boxId;
  final void Function(bool sent)? onDetached;

  /// Called once the sender sent them (true) or was closed (false), so the
  /// printer can let the printout go.
  final void Function(bool sent)? onDone;
}

class FaxSenderSeed extends Notifier<FaxSenderSeedValue?> {
  @override
  FaxSenderSeedValue? build() => null;

  void set(FaxSenderSeedValue value) {
    state = value;
    if (value.printoutId != null) unawaited(_returnUnclaimed(value));
  }

  Future<void> _returnUnclaimed(FaxSenderSeedValue value) async {
    await WidgetsBinding.instance.endOfFrame;
    if (ref.mounted && identical(state, value)) take()?.onDetached?.call(false);
  }

  FaxSenderSeedValue? take() {
    final v = state;
    state = null;
    return v;
  }
}

/// The boxes the person may send from; empty when they may not send (no
/// extension), which the sender then says once.
final faxSendableBoxesProvider = FutureProvider.autoDispose<List<FaxBoxInfo>>((ref) async {
  final repo = await faxRepositoryOnceConnected(ref);
  if (repo == null) return const [];
  return repo.sendableBoxes();
});

/// The server's limits, null while they are not known: then the app names
/// no limit of its own and shows the server's refusal as it comes.
final faxLimitsProvider = FutureProvider.autoDispose<FaxUploadLimits?>((ref) async {
  final repo = ref.watch(faxRepositoryProvider);
  if (repo == null) return null;
  try {
    return await repo.limits();
  } on Object {
    return null;
  }
});

/// A contact of the phonebook with a fax number.
class FaxContact {
  const FaxContact(this.name, this.number);

  final String name;
  final String number;
}

Future<bool> faxEmergency(Future<String?> Function(String) check, String number) async {
  if (number.isEmpty) return false;
  try {
    return await check(number).timeout(const Duration(seconds: 2)) != null;
  } on Object {
    return false;
  }
}

/// "Send fax": the number or a contact, the box, the documents in an order
/// the person can change (PDFs, pictures and scans become one fax), an
/// optional cover page with a note, and the pages as the recipient gets
/// them, from the server's preview, which also says every refusal before
/// anything is dialled.
class FaxSenderScreen extends ConsumerStatefulWidget {
  const FaxSenderScreen({super.key, this.number = '', this.name = ''});

  final String number;
  final String name;

  @override
  ConsumerState<FaxSenderScreen> createState() => _FaxSenderScreenState();
}

class _FaxSenderScreenState extends ConsumerState<FaxSenderScreen> {
  late final _to = TextEditingController(text: widget.name.isEmpty ? formatNumber(widget.number) : '');
  final _note = TextEditingController();
  FaxContact? _contact;
  String? _boxId;
  final _docs = <FaxDocument>[];
  bool _cover = false;
  FaxPreview? _preview;
  bool _previewing = false;
  bool _sending = false;
  String _problem = '';
  List<FaxContact> _matches = const [];
  Timer? _debounce;
  int _gen = 0;
  int _searchGen = 0;
  int _scans = 0;
  FaxSenderSeedValue? _seed;
  bool _sent = false;
  late final _drafts = ref.read(openFaxDraftsProvider);
  FaxDocument? _printed;
  bool _joining = false;

  @override
  void initState() {
    super.initState();
    _drafts.add(this);
    if (widget.name.isNotEmpty && widget.number.isNotEmpty) _contact = FaxContact(widget.name, widget.number);
    _seed = ref.read(faxSenderSeedProvider);
    _boxId = _seed?.boxId;
    final recipient = _seed?.recipient;
    if (recipient != null) {
      if (recipient.name.isEmpty) {
        _to.text = recipient.number;
      } else {
        _contact = recipient;
      }
    }
    if (_seed != null) _docs.addAll(_seed!.documents);
    if (_seed?.printoutId != null) _printed = _docs.first;
    // Taken once, after the first frame (no provider changes while building).
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && _seed != null && identical(_seed, ref.read(faxSenderSeedProvider))) {
        ref.read(faxSenderSeedProvider.notifier).take();
      }
    });
    _schedule(Duration.zero);
  }

  @override
  void dispose() {
    _debounce?.cancel();
    _to.dispose();
    _note.dispose();
    _drafts.remove(this);
    // Closing keeps a printout waiting in Fax: only Discard or a sent fax
    // removes it.
    if (!_sent && _seed?.printoutId == null) {
      _seed?.onDone?.call(false);
    } else {
      _seed?.onDetached?.call(_sent);
    }
    super.dispose();
  }

  String get _number => _contact?.number ?? _to.text.trim();

  bool _canUseSeed(PhoneSystem? system) =>
      _seed?.systemId == null || (system?.signedIn == true && system?.id == _seed?.systemId);

  FaxDraft get _draft => FaxDraft(
    number: _number,
    recipientName: _contact?.name ?? '',
    boxId: _boxId,
    documents: List.unmodifiable(_docs),
    cover: _cover,
    note: _note.text,
  );

  void _schedule([Duration delay = const Duration(milliseconds: 400)]) {
    _debounce?.cancel();
    _debounce = Timer(delay, () => unawaited(_runPreview()));
  }

  void _retryBoxes() {
    if (ref.read(faxRepositoryProvider) == null) {
      // The listener schedules the preview once the connection is back.
      ref.read(faxControllerProvider.notifier).retryLoad();
    } else {
      _schedule(Duration.zero);
    }
    ref.invalidate(faxSendableBoxesProvider);
  }

  /// The person's emergency numbers stay calls: refused here, before the
  /// server is asked and never handed to the dialer (as in the web caller).
  Future<bool> _emergency(String number) => faxEmergency(ref.read(emergencyNumberProvider), number);

  Future<void> _runPreview() async {
    if (!_canUseSeed(ref.read(activeSystemProvider))) return;
    final gen = ++_gen;
    final repo = ref.read(faxRepositoryProvider);
    final draft = _draft;
    if (repo == null) return;
    if (await _emergency(draft.number)) {
      if (!mounted || gen != _gen) return;
      setState(() {
        _preview = null;
        _previewing = false;
        _problem = context.l10n.faxApiRecipientEmergency;
      });
      return;
    }
    final local = _localProblem(draft);
    if (local != null || !draft.hasContent) {
      if (!mounted) return;
      setState(() {
        _preview = null;
        _previewing = false;
        _problem = local ?? '';
      });
      return;
    }
    setState(() => _previewing = true);
    try {
      final p = await repo.preview(draft);
      if (!mounted || gen != _gen) return;
      setState(() {
        _preview = p;
        _problem = '';
        _previewing = false;
      });
    } on ApiException catch (e) {
      if (!mounted || gen != _gen) return;
      setState(() {
        _previewing = false;
        // Refusals of the number keep the pages: the documents are fine.
        if (!faxNumberRefusal(e.code)) _preview = null;
        _problem = faxRefusalText(context.l10n, e, ref.read(faxLimitsProvider).value);
      });
    } on Object {
      if (!mounted || gen != _gen) return;
      setState(() {
        _previewing = false;
        _problem = context.l10n.faxRefuseFailed;
      });
    }
  }

  /// What the app knows before asking: the files' size against the limit.
  String? _localProblem(FaxDraft d) {
    final limits = ref.read(faxLimitsProvider).value;
    if (limits == null) return null;
    final bytes = d.documents.fold<int>(0, (s, f) => s + f.bytes.length);
    if (bytes > limits.maxBytes) return context.l10n.faxRefuseTooLarge(_megabytes(limits.maxBytes));
    if (!limits.pdf && d.documents.any((f) => f.isPdf)) return context.l10n.faxRefusePdf;
    return null;
  }

  Future<void> _search(String q) async {
    final my = ++_searchGen;
    final t = q.trim();
    if (t.length < 2 || RegExp(r'^[\d\s+()/-]+$').hasMatch(t)) {
      setState(() => _matches = const []);
      return;
    }
    try {
      final snap = await ref.read(contactsRepositoryProvider).loadPhonebook(search: t);
      if (!mounted || my != _searchGen) return;
      setState(
        () => _matches = [
          for (final c in snap.all)
            for (final n in c.numbers)
              if (n.isFax) FaxContact(c.name, n.number),
        ].take(8).toList(),
      );
    } on Object {
      if (mounted) setState(() => _matches = const []);
    }
  }

  Future<void> _add(Future<List<FaxDocument>> Function() pick) async {
    try {
      final docs = await pick();
      if (!mounted || docs.isEmpty) return;
      setState(() => _docs.addAll(docs));
      _schedule(Duration.zero);
    } on FaxScanException catch (e) {
      if (!mounted) return;
      setState(
        () => _problem = switch (e.problem) {
          FaxScanProblem.noCamera => context.l10n.faxNoCamera,
          FaxScanProblem.cameraOff => context.l10n.chatCameraOff,
          FaxScanProblem.failed => context.l10n.faxRefuseFailed,
        },
      );
    } on Object {
      if (mounted) setState(() => _problem = context.l10n.faxRefuseFailed);
    }
  }

  void _move(int i, int by) {
    final j = i + by;
    if (j < 0 || j >= _docs.length) return;
    setState(() {
      final d = _docs.removeAt(i);
      _docs.insert(j, d);
    });
    _schedule(Duration.zero);
  }

  void _remove(int i) {
    if (_joining && _docs[i] == _printed) return;
    setState(() => _docs.removeAt(i));
    _schedule(Duration.zero);
  }

  Future<void> _join(String id) async {
    if (_joining || _sending) return;
    setState(() => _joining = true);
    final limits = ref.read(faxLimitsProvider).value;
    final joined = await ref.read(faxPrinterProvider.notifier).join(id, limits?.maxPages ?? 200);
    if (!mounted) return;
    if (joined == null && ref.read(faxPrinterProvider).held != id) {
      _close();
      return;
    }
    setState(() {
      _joining = false;
      if (joined != null) {
        final index = _docs.indexOf(_printed!);
        if (index >= 0) _docs[index] = joined;
        _printed = joined;
        _preview = null;
        _schedule(Duration.zero);
      }
    });
  }

  Future<void> _send() async {
    if (!_canUseSeed(ref.read(activeSystemProvider))) return;
    final repo = ref.read(faxRepositoryProvider);
    if (repo == null || _sending || _joining) return;
    // Taken before the first wait, so a second tap starts no second upload.
    setState(() => _sending = true);
    final draft = _draft;
    if (await _emergency(draft.number)) {
      if (mounted) {
        setState(() {
          _sending = false;
          _problem = context.l10n.faxApiRecipientEmergency;
        });
      }
      return;
    }
    try {
      final fax = await ref.read(faxUploadsProvider.notifier).during(() => repo.send(draft));
      _sent = true;
      _seed?.onDone?.call(true);
      if (!mounted) return;
      ref.read(faxControllerProvider.notifier).put(fax);
      ref.read(faxSendingProvider.notifier).follow(fax);
      if (context.canPop()) {
        context.pop(fax);
      } else {
        context.go('/fax');
      }
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
        _sending = false;
        _problem = faxRefusalText(context.l10n, e, ref.read(faxLimitsProvider).value);
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _sending = false;
        _problem = context.l10n.faxRefuseFailed;
      });
    }
  }

  void _close() {
    if (context.canPop()) {
      context.pop();
    } else {
      context.go('/fax');
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final printoutId = _seed?.printoutId;
    final printer = printoutId == null ? null : ref.watch(faxPrinterProvider);
    if (printoutId != null && !_canUseSeed(ref.watch(activeSystemProvider))) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && ModalRoute.of(context)?.isCurrent == true) Navigator.of(context).pop();
      });
      return const SizedBox.shrink();
    }
    // Opened before the connection was made: the pages are drawn with it
    ref.listen(faxRepositoryProvider, (prev, next) {
      if (prev == null && next != null) _schedule(Duration.zero);
    });
    final boxesAsync = ref.watch(faxSendableBoxesProvider);
    final boxes = boxesAsync.asData?.value ?? const <FaxBoxInfo>[];
    ref.watch(faxLimitsProvider);
    final scanner = ref.watch(faxScannerProvider);
    final files = ref.watch(faxFilePlatformProvider);
    final pages = _preview?.pages ?? 0;
    final ready =
        boxes.isNotEmpty &&
        _number.isNotEmpty &&
        _preview != null &&
        _problem.isEmpty &&
        !_previewing &&
        !_sending &&
        !_joining;
    final cannotSend = boxesAsync.asData != null && boxes.isEmpty;

    final head = Padding(
      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s2, NeoSpace.s1, NeoSpace.s4, NeoSpace.s1),
      child: Row(
        children: [
          NeoIconButton(
            key: const ValueKey('fax-sender-close'),
            icon: NeoIcons.close,
            label: l10n.cancel,
            onPressed: _joining || _sending ? null : _close,
          ),
          const SizedBox(width: NeoSpace.s2),
          Expanded(child: PageTitle(l10n.faxNew)),
        ],
      ),
    );

    if (cannotSend) {
      return _frame(
        head,
        Padding(
          padding: const EdgeInsets.all(NeoSpace.s5),
          child: NoticeBox(key: const ValueKey('fax-cannot-send'), text: l10n.faxApiNoExtension, icon: NeoIcons.lock),
        ),
        null,
      );
    }

    final fields = <Widget>[
      NeoTextField(
        key: const ValueKey('fax-to'),
        label: l10n.faxTo,
        hint: l10n.faxToPlaceholder,
        controller: _to,
        keyboardType: TextInputType.text,
        autofocus: widget.number.isEmpty && _docs.isEmpty,
        onChanged: (v) {
          _contact = null;
          unawaited(_search(v));
          _schedule();
          setState(() {});
        },
      ),
      if (_contact != null)
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s2),
          child: NeoRow(
            key: const ValueKey('fax-to-contact'),
            title: _contact!.name,
            subtitle: formatNumber(_contact!.number),
            trailing: NeoIconButton(
              icon: NeoIcons.close,
              label: l10n.faxToChange,
              onPressed: () => setState(() {
                _contact = null;
                _to.clear();
                _schedule(Duration.zero);
              }),
            ),
          ),
        ),
      for (final m in _matches)
        NeoRow(
          key: ValueKey('fax-match-${m.number}'),
          title: m.name,
          subtitle: formatNumber(m.number),
          leading: const Icon(FaxIcons.fax, size: 20),
          onPressed: () => setState(() {
            _contact = m;
            _matches = const [];
            _to.text = '';
            _schedule(Duration.zero);
          }),
        ),
      if (boxesAsync.error case final error?) ...[
        const SizedBox(height: NeoSpace.s4),
        NoticeBox(
          text: error is ApiException && error.failure == ApiFailure.network ? l10n.errorNetwork : l10n.faxLoadFailed,
          icon: NeoIcons.problem,
        ),
        Align(
          alignment: AlignmentDirectional.centerStart,
          child: NeoButton(label: l10n.commonRetry, onPressed: boxesAsync.isLoading ? null : _retryBoxes),
        ),
      ],
      if (boxes.length > 1) ...[
        const SizedBox(height: NeoSpace.s4),
        GroupLabel(l10n.faxFrom),
        for (final b in boxes)
          OptionRow(
            key: ValueKey('fax-from-${b.id}'),
            // The box's own name: a person's box carries their name, and
            // someone may send from a colleague's too.
            title: b.name,
            subtitle: b.faxNumber.isEmpty ? null : formatNumber(b.faxNumber),
            selected: (_boxId ?? boxes.first.id) == b.id,
            onPressed: () {
              setState(() => _boxId = b.id);
              _schedule(Duration.zero);
            },
          ),
      ],
      const SizedBox(height: NeoSpace.s4),
      GroupLabel(l10n.faxDocuments),
      for (var i = 0; i < _docs.length; i++)
        _DocumentRow(
          key: ValueKey('fax-doc-$i'),
          doc: _docs[i],
          first: i == 0,
          last: i == _docs.length - 1,
          onUp: () => _move(i, -1),
          onDown: () => _move(i, 1),
          onRemove: () => _remove(i),
        ),
      if (printer != null && printer.held == printoutId && printer.waitingCount > 0) ...[
        Text(
          printer.waitingCount == 1
              ? l10n.faxPrintoutsMoreOne('1')
              : l10n.faxPrintoutsMoreOther('${printer.waitingCount}'),
          style: NeoText.body.copyWith(color: c.ink2),
        ),
        if (printer.canJoin && _printed != null && _docs.contains(_printed))
          Align(
            alignment: AlignmentDirectional.centerStart,
            child: NeoButton(
              key: const ValueKey('fax-printout-join'),
              label: l10n.faxPrintoutsJoin,
              onPressed: _joining || _sending ? null : () => unawaited(_join(printoutId!)),
            ),
          ),
      ],
      Wrap(
        spacing: NeoSpace.s2,
        children: [
          if (scanner.offered)
            NeoButton(
              key: const ValueKey('fax-add-scan'),
              label: l10n.faxScan,
              icon: FaxIcons.scan,
              onPressed: () => unawaited(
                _add(() async {
                  final docs = await scanner.scan(context, firstNumber: _scans + 1);
                  _scans += docs.length;
                  return docs;
                }),
              ),
            ),
          if (scanner.offered)
            NeoButton(
              key: const ValueKey('fax-add-photos'),
              label: l10n.faxPhotos,
              icon: NeoIcons.photo,
              onPressed: () => unawaited(_add(files.pickPhotos)),
            ),
          NeoButton(
            key: const ValueKey('fax-add-files'),
            label: l10n.faxFiles,
            icon: NeoIcons.file,
            onPressed: () => unawaited(_add(files.pickFiles)),
          ),
        ],
      ),
      const SizedBox(height: NeoSpace.s2),
      LineRow(
        key: const ValueKey('fax-cover'),
        icon: NeoIcons.file,
        label: l10n.faxCover,
        switchValue: _cover,
        onPressed: () {
          setState(() => _cover = !_cover);
          _schedule(Duration.zero);
        },
      ),
      if (_cover)
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s2),
          child: NeoTextField(
            key: const ValueKey('fax-note'),
            label: l10n.faxNote,
            hint: l10n.faxNotePlaceholder,
            controller: _note,
            onChanged: (_) => _schedule(),
          ),
        ),
      if (_problem.isNotEmpty)
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s4),
          child: NoticeBox(key: const ValueKey('fax-problem'), text: _problem, icon: NeoIcons.problem),
        ),
      // The camera is off for NeoPBX: the one place that turns it on
      if (_problem == l10n.chatCameraOff)
        Align(
          alignment: AlignmentDirectional.centerStart,
          child: NeoButton(
            key: const ValueKey('fax-camera-settings'),
            label: l10n.settingsOpenPhoneSettings,
            onPressed: () => unawaited(ref.read(permissionsProvider.notifier).openAppSettings()),
          ),
        ),
    ];

    final previewPart = _PreviewPages(
      preview: _preview,
      loading: _previewing,
      hasContent: _draft.hasContent,
      hasNumber: _number.isNotEmpty,
    );

    final send = Padding(
      padding: const EdgeInsets.fromLTRB(NeoSpace.s5, NeoSpace.s2, NeoSpace.s5, NeoSpace.s4),
      child: NeoButton(
        key: const ValueKey('fax-send'),
        label: pages > 0
            ? (pages == 1 ? l10n.faxSendPagesOne('$pages') : l10n.faxSendPagesOther('$pages'))
            : l10n.faxSendNow,
        kind: NeoButtonKind.primary,
        expand: true,
        height: 52,
        onPressed: ready ? () => unawaited(_send()) : null,
      ),
    );

    return LayoutBuilder(
      builder: (context, box) {
        final wide = box.maxWidth >= 760;
        if (!wide) {
          return _frame(
            head,
            ListView(
              padding: const EdgeInsets.fromLTRB(NeoSpace.s5, NeoSpace.s2, NeoSpace.s5, NeoSpace.s5),
              children: [
                ...fields,
                const SizedBox(height: NeoSpace.s5),
                previewPart,
              ],
            ),
            send,
          );
        }
        return _frame(
          head,
          Row(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              SizedBox(
                width: (box.maxWidth * 0.42).clamp(320, 460),
                child: ListView(padding: const EdgeInsets.all(NeoSpace.s5), children: fields),
              ),
              VerticalDivider(width: 1, thickness: 1, color: c.line),
              Expanded(
                child: ListView(padding: const EdgeInsets.all(NeoSpace.s5), children: [previewPart]),
              ),
            ],
          ),
          send,
        );
      },
    );
  }

  Widget _frame(Widget head, Widget body, Widget? bottom) => Scaffold(
    backgroundColor: context.neo.bg,
    body: SafeArea(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          head,
          Expanded(child: body),
          ?bottom,
        ],
      ),
    ),
  );
}

/// A refusal of sending or the preview in words the person can act on.
String faxRefusalText(AppLocalizations l10n, ApiException e, FaxUploadLimits? limits) {
  return switch (e.code) {
    // The limits come from the server's answer; without it, its own words
    'fax_upload_too_large' when limits != null => l10n.faxRefuseTooLarge(_megabytes(limits.maxBytes)),
    'fax_upload_too_many_pages' when limits != null => l10n.faxRefuseTooManyPages('${limits.maxPages}'),
    'fax_upload_unsupported' => l10n.faxRefuseUnsupported,
    'fax_upload_corrupt' => l10n.faxRefuseCorrupt,
    'fax_pdf_unsupported' => l10n.faxRefusePdf,
    'fax_no_extension' => l10n.faxRefuseNoExtension,
    'fax_recipient_invalid' => l10n.faxRefuseNumber,
    'fax_recipient_emergency' => l10n.faxApiRecipientEmergency,
    'fax_recipient_help_line' => l10n.faxApiRecipientHelpLine,
    'fax_recipient_internal' => l10n.faxApiRecipientInternal,
    'fax_recipient_own_box' => l10n.faxApiRecipientOwnBox,
    'fax_number_not_allowed' => l10n.faxApiNumberNotAllowed,
    'fax_number_unreachable' => l10n.faxApiNumberUnreachable,
    'fax_pages_busy' => l10n.faxApiPagesBusy,
    // Limits the server names in its own words (fax_rate_limited,
    // fax_busy and those still to come), in the person's language.
    _ when e.message.isNotEmpty => e.message,
    _ => l10n.faxRefuseFailed,
  };
}

bool faxNumberRefusal(String code) =>
    code.startsWith('fax_recipient_') || code == 'fax_number_not_allowed' || code == 'fax_number_unreachable';

String _megabytes(int bytes) => '${(bytes / 1000000).round()} MB';

class _DocumentRow extends StatelessWidget {
  const _DocumentRow({
    required this.doc,
    required this.first,
    required this.last,
    required this.onUp,
    required this.onDown,
    required this.onRemove,
    super.key,
  });

  final FaxDocument doc;
  final bool first;
  final bool last;
  final VoidCallback onUp;
  final VoidCallback onDown;
  final VoidCallback onRemove;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    return NeoRow(
      title: doc.name,
      leading: Icon(doc.isPdf ? NeoIcons.file : NeoIcons.photo, size: 20),
      trailing: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          // The order matters only with more than one.
          if (!(first && last)) ...[
            NeoIconButton(icon: FaxIcons.up, label: l10n.faxFileUp(doc.name), onPressed: first ? null : onUp),
            NeoIconButton(icon: FaxIcons.downward, label: l10n.faxFileDown(doc.name), onPressed: last ? null : onDown),
          ],
          NeoIconButton(icon: NeoIcons.close, label: l10n.faxFileRemove(doc.name), onPressed: onRemove),
        ],
      ),
    );
  }
}

/// The pages as the recipient gets them.
class _PreviewPages extends StatelessWidget {
  const _PreviewPages({
    required this.preview,
    required this.loading,
    required this.hasContent,
    required this.hasNumber,
  });

  final FaxPreview? preview;
  final bool loading;
  final bool hasContent;
  final bool hasNumber;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final p = preview;
    final String? words = p != null && p.images.isNotEmpty
        ? null
        : loading
        ? l10n.faxPreviewLoading
        : !hasContent
        ? l10n.faxPreviewEmpty
        : !hasNumber
        ? l10n.faxPreviewTo
        : null;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      mainAxisSize: MainAxisSize.min,
      children: [
        GroupLabel(l10n.faxPreview),
        if (words != null)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: NeoSpace.s3),
            child: Text(words, style: NeoText.body.copyWith(color: c.ink2)),
          ),
        if (p != null && p.images.isNotEmpty)
          LayoutBuilder(
            builder: (context, box) {
              final each = box.maxWidth >= 600 ? (box.maxWidth - NeoSpace.s4) / 2 : box.maxWidth * 0.62;
              return Wrap(
                key: const ValueKey('fax-preview-pages'),
                spacing: NeoSpace.s4,
                runSpacing: NeoSpace.s4,
                children: [
                  for (var i = 0; i < p.images.length; i++)
                    Semantics(
                      label: l10n.faxPageOf('${i + 1}', '${p.pages}'),
                      image: true,
                      child: Container(
                        width: each,
                        decoration: BoxDecoration(border: Border.all(color: c.line)),
                        child: p.images[i].isEmpty
                            ? AspectRatio(
                                aspectRatio: 1 / 1.414,
                                child: ColoredBox(color: c.raised),
                              )
                            : Image.memory(p.images[i], fit: BoxFit.fitWidth, gaplessPlayback: true),
                      ),
                    ),
                ],
              );
            },
          ),
      ],
    );
  }
}

/// The entry point for a printout of the desktop's fax printer (docs/desktop-fax.md)
/// and for files handed to the app: the sender opens with [documents] as the fax's
/// first pages, on a computer in the column beside the strip. [onDone] hears
/// whether they were sent (true) or the sender was closed (false), so the
/// printer can let the printout go and offer the next one.
void openFaxSenderWithDocuments(
  T Function<T>(ProviderListenable<T> provider) read,
  List<FaxDocument> documents, {
  void Function(bool sent)? onDone,
  void Function(bool sent)? onDetached,
  String? printoutId,
  String? systemId,
  FaxContact? recipient,
  String? boxId,
}) {
  read(faxSenderSeedProvider.notifier).set(
    FaxSenderSeedValue(
      documents: documents,
      onDone: onDone,
      onDetached: onDetached,
      printoutId: printoutId,
      systemId: systemId,
      recipient: recipient,
      boxId: boxId,
    ),
  );
  if (isDesktopPlatform) {
    final strip = read(stripProvider);
    if (!strip.expanded || strip.section != StripSection.fax) read(stripProvider.notifier).show(StripSection.fax);
    read(routerProvider).go('/fax/new');
    return;
  }
  unawaited(read(routerProvider).push('/fax/new'));
}

/// Opens the sender (from a contact, the reader, a printout).
void openFaxSender(BuildContext context, {String number = '', String name = ''}) {
  final q = <String, String>{if (number.isNotEmpty) 'to': number, if (name.isNotEmpty) 'name': name};
  unawaited(context.push(Uri(path: '/fax/new', queryParameters: q.isEmpty ? null : q).toString()));
}

/// The pages text of a sent fax, for a notice.
String faxPagesWords(AppLocalizations l10n, int n) => faxPagesText(l10n, n);
