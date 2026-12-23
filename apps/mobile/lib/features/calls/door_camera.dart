import 'dart:async';
import 'dart:typed_data';

import 'package:material_ui/material_ui.dart';

import '../../design/design.dart';
import '../../l10n/l10n.dart';
import 'call_state.dart';

/// The picture of a door's camera while the door rings and during the call:
/// a new one every second, the last one standing until the next is there.
/// [otherwise] shows while there is none. The server hands the picture out
/// for this call alone, so it ends with it.
class DoorCamera extends StatefulWidget {
  const DoorCamera({
    required this.door,
    required this.picture,
    required this.height,
    this.otherwise = const SizedBox.shrink(),
    super.key,
  });

  final CallDoor door;

  /// [CallActions.doorPicture].
  final Future<Uint8List?> Function(String callId) picture;
  final double height;
  final Widget otherwise;

  @override
  State<DoorCamera> createState() => _DoorCameraState();
}

class _DoorCameraState extends State<DoorCamera> with WidgetsBindingObserver {
  static const _every = Duration(seconds: 1);

  /// After a picture that did not come.
  static const _again = Duration(seconds: 5);

  Uint8List? _bytes;
  Timer? _timer;
  bool _hidden = false;
  int _run = 0;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    unawaited(_next(++_run));
  }

  @override
  void didUpdateWidget(DoorCamera old) {
    super.didUpdateWidget(old);
    if (old.door.callId == widget.door.callId) return;
    _timer?.cancel();
    _bytes = null;
    unawaited(_next(++_run));
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    // Nobody looks at an app in the background.
    _hidden = state != AppLifecycleState.resumed && state != AppLifecycleState.inactive;
  }

  @override
  void dispose() {
    _run++;
    _timer?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  Future<void> _next(int run) async {
    var wait = _every;
    if (!_hidden) {
      final asked = Stopwatch()..start();
      final bytes = await widget.picture(widget.door.callId);
      if (!mounted || run != _run) return;
      setState(() => _bytes = bytes);
      if (bytes == null) {
        wait = _again;
      } else if (asked.elapsed < _every) {
        wait = _every - asked.elapsed;
      } else {
        wait = Duration.zero;
      }
    }
    _timer = Timer(wait, () => unawaited(_next(run)));
  }

  @override
  Widget build(BuildContext context) {
    final bytes = _bytes;
    if (bytes == null) return widget.otherwise;
    return Padding(
      padding: const EdgeInsets.only(bottom: NeoSpace.s3),
      child: ClipRRect(
        borderRadius: BorderRadius.circular(NeoRadius.m),
        child: Image.memory(
          bytes,
          height: widget.height,
          fit: BoxFit.contain,
          gaplessPlayback: true,
          semanticLabel: context.l10n.callDoorCamera(widget.door.name),
          errorBuilder: (_, _, _) => widget.otherwise,
        ),
      ),
    );
  }
}
