import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:qr/qr.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' hide Provider;
import '../../design/design.dart';
import '../../l10n/l10n.dart';

/// Creates and ends the one-time links that sign the phone app in
/// (`POST` and `DELETE /api/me/app-enrolments`).
abstract interface class PhoneSetupLinks {
  Future<AppEnrolment> create();
  Future<void> cancel();
}

class _ApiPhoneSetupLinks implements PhoneSetupLinks {
  const _ApiPhoneSetupLinks(this._ref);

  final Ref _ref;

  Future<NeoPbxApi> _api() async {
    final conn = await _ref.read(activeConnectionProvider.future);
    if (conn == null) throw const ApiException(ApiFailure.network);
    return conn.api;
  }

  @override
  Future<AppEnrolment> create() async => (await _api()).createAppEnrolment();

  @override
  Future<void> cancel() async => (await _api()).cancelAppEnrolment();
}

final phoneSetupLinksProvider = Provider<PhoneSetupLinks>(_ApiPhoneSetupLinks.new);

/// "Set up the phone app" on the computer (#530): a QR code the phone app
/// scans, as the web caller's settings show it. The link works once and for
/// five minutes; the code goes when it expires.
class PhoneAppSetup extends ConsumerStatefulWidget {
  const PhoneAppSetup({super.key});

  @override
  ConsumerState<PhoneAppSetup> createState() => _PhoneAppSetupState();
}

class _PhoneAppSetupState extends ConsumerState<PhoneAppSetup> {
  AppEnrolment? _current;
  Timer? _expiry;
  bool _busy = false;
  bool _expired = false;
  String? _error;

  @override
  void dispose() {
    _expiry?.cancel();
    super.dispose();
  }

  Future<void> _create() async {
    setState(() {
      _busy = true;
      _error = null;
      _expired = false;
    });
    try {
      final link = await ref.read(phoneSetupLinksProvider).create();
      if (!mounted) return;
      _expiry?.cancel();
      final until = DateTime.tryParse(link.expiresAt);
      if (until != null) {
        _expiry = Timer(until.difference(DateTime.now()), () {
          if (mounted) {
            setState(() {
              _current = null;
              _expired = true;
            });
          }
        });
      }
      setState(() {
        _current = link;
        _busy = false;
      });
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _error = e.message.isNotEmpty ? e.message : context.l10n.errorTryAgain;
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _error = context.l10n.errorTryAgain;
      });
    }
  }

  Future<void> _hide() async {
    _expiry?.cancel();
    setState(() {
      _current = null;
      _busy = true;
    });
    try {
      await ref.read(phoneSetupLinksProvider).cancel();
    } on Object {
      // The link ends by itself after five minutes.
    }
    if (mounted) setState(() => _busy = false);
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final current = _current;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        GroupLabel(l10n.phoneSetupTitle),
        if (current == null)
          Align(
            alignment: AlignmentDirectional.centerStart,
            child: NeoButton(
              key: const ValueKey('phone-setup-show'),
              label: l10n.phoneSetupShow,
              icon: NeoIcons.mobile,
              kind: NeoButtonKind.fill,
              onPressed: _busy ? null : _create,
            ),
          )
        else ...[
          Text(l10n.phoneSetupScan, style: NeoText.body.copyWith(color: c.ink2)),
          const SizedBox(height: NeoSpace.s3),
          Align(
            alignment: AlignmentDirectional.centerStart,
            child: QrPicture(key: const ValueKey('phone-setup-qr'), data: current.link, label: l10n.phoneSetupQr),
          ),
          const SizedBox(height: NeoSpace.s3),
          Semantics(
            label: l10n.phoneSetupLink,
            child: SelectableText(current.link, style: NeoText.caption.copyWith(color: c.ink2)),
          ),
          const SizedBox(height: NeoSpace.s2),
          Wrap(
            spacing: NeoSpace.s2,
            children: [
              NeoTextButton(
                key: const ValueKey('phone-setup-copy'),
                label: l10n.phoneSetupCopy,
                onPressed: () => unawaited(Clipboard.setData(ClipboardData(text: current.link))),
              ),
              NeoTextButton(
                key: const ValueKey('phone-setup-replace'),
                label: l10n.phoneSetupReplace,
                onPressed: _busy ? null : _create,
              ),
              NeoTextButton(
                key: const ValueKey('phone-setup-hide'),
                label: l10n.phoneSetupHide,
                onPressed: _busy ? null : _hide,
              ),
            ],
          ),
        ],
        if (_expired || _error != null)
          Padding(
            padding: const EdgeInsets.only(top: NeoSpace.s2),
            child: Text(_error ?? l10n.phoneSetupExpired, style: NeoText.body.copyWith(color: c.ink2)),
          ),
      ],
    );
  }
}

/// A QR code, black on white with its quiet zone, whatever the theme: phones
/// read it from a dark screen too.
class QrPicture extends StatelessWidget {
  const QrPicture({required this.data, required this.label, super.key, this.size = 200});

  final String data;
  final String label;
  final double size;

  @override
  Widget build(BuildContext context) => Semantics(
    label: label,
    image: true,
    child: CustomPaint(
      size: Size.square(size),
      painter: _QrPainter(QrImage(QrCode.fromData(data: data, errorCorrectLevel: QrErrorCorrectLevel.M))),
    ),
  );
}

class _QrPainter extends CustomPainter {
  _QrPainter(this.image);

  final QrImage image;

  @override
  void paint(Canvas canvas, Size size) {
    const quiet = 4;
    final count = image.moduleCount + quiet * 2;
    final cell = size.shortestSide / count;
    canvas.drawRect(Offset.zero & size, Paint()..color = const Color(0xFFFFFFFF));
    final dark = Paint()..color = const Color(0xFF000000);
    for (var row = 0; row < image.moduleCount; row++) {
      for (var col = 0; col < image.moduleCount; col++) {
        if (image.isDark(row, col)) {
          canvas.drawRect(Rect.fromLTWH((col + quiet) * cell, (row + quiet) * cell, cell, cell), dark);
        }
      }
    }
  }

  @override
  bool shouldRepaint(_QrPainter old) => !identical(old.image, image);
}
