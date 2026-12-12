// Shows the engine's version and the audio devices it finds. The work is
// in integration_test/loopback_test.dart.
import 'package:flutter/widgets.dart';
import 'package:sip_core/sip_core.dart';

void main() => runApp(const EngineInfo());

class EngineInfo extends StatelessWidget {
  const EngineInfo({super.key});

  static Future<List<String>> _lines() async {
    final core = SipCore.instance;
    await core.start();
    return [
      core.version,
      for (final d in await core.audioDevices(SipAudioRole.input)) 'in: $d',
      for (final d in await core.audioDevices(SipAudioRole.output)) 'out: $d',
    ];
  }

  @override
  Widget build(BuildContext context) {
    return Directionality(
      textDirection: TextDirection.ltr,
      child: ColoredBox(
        color: const Color(0xFFFFFFFF),
        child: FutureBuilder<List<String>>(
          future: _lines(),
          builder: (context, snapshot) => ListView(
            padding: const EdgeInsets.all(16),
            children: [
              for (final l in snapshot.data ?? [if (snapshot.hasError) '${snapshot.error}'])
                Text(l, style: const TextStyle(color: Color(0xFF000000))),
            ],
          ),
        ),
      ),
    );
  }
}
