import 'package:neopbx/core/logging/app_log.dart';

/// A log whose last lines take a moment to reach the disk.
class SlowLog extends AppLog {
  SlowLog(this.meanwhile) : super('unused');

  final void Function() meanwhile;

  @override
  void log(String event, [Map<String, Object?> fields = const {}]) {}

  @override
  Future<void> settle() async {
    await Future<void>.delayed(const Duration(milliseconds: 300));
    meanwhile();
  }
}
