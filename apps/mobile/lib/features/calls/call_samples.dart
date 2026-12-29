import 'call_state.dart';

/// The call states of the mock-up's table, with the sample company Fernhill
/// IT. The gallery shows them and the golden tests draw them.
abstract final class CallSamples {
  static const _nordlicht = CallParty(name: 'Nordlicht Bäckerei', number: '+49 30 23125 417', detail: 'Greta Hansen');
  static const _lea = CallParty(name: 'Lea Brandt', number: '202');
  static const _kanzlei = CallParty(name: 'Kanzlei Voss & Partner', number: '+49 30 23125 682');
  static const _routes = ['Phone', 'Speaker', 'Bluetooth headset'];
  static const _devices = [
    CallDevice(id: 'desk', name: 'Desk phone', detail: 'Extension 200 on your desk', kind: CallDeviceKind.deskPhone),
    CallDevice(
      id: 'mobile',
      name: 'Mobile app',
      detail: 'NeoPBX on your phone',
      kind: CallDeviceKind.mobile,
      current: true,
    ),
    CallDevice(id: 'desktop', name: 'Desktop app', detail: 'NeoPBX on your computer', kind: CallDeviceKind.desktop),
  ];

  static const incoming = CallViewState(party: _nordlicht, phase: CallPhase.incoming, line: 'the Support line');

  static const ringingOut = CallViewState(
    party: _lea,
    phase: CallPhase.outgoing,
    outgoing: true,
    ringingOut: true,
    devices: _devices,
    audioRouteItems: _earAndSpeaker,
  );

  static const _earAndSpeaker = [
    CallAudioRouteItem(id: 'earpiece', name: '', kind: CallAudioRouteKind.earpiece, active: true),
    CallAudioRouteItem(id: 'speaker', name: '', kind: CallAudioRouteKind.speaker, active: false),
  ];

  static const active = CallViewState(
    party: _nordlicht,
    phase: CallPhase.active,
    line: 'the Support line',
    elapsed: Duration(minutes: 1, seconds: 38),
    devices: _devices,
    audioRoutes: _routes,
    audioRoute: 'Phone',
  );

  static const muted = CallViewState(
    party: _nordlicht,
    phase: CallPhase.active,
    line: 'the Support line',
    elapsed: Duration(minutes: 2, seconds: 4),
    muted: true,
    recording: true,
    recordingFor: Duration(seconds: 12),
    devices: _devices,
    audioRouteItems: [
      CallAudioRouteItem(id: 'earpiece', name: '', kind: CallAudioRouteKind.earpiece, active: false),
      CallAudioRouteItem(id: 'speaker', name: '', kind: CallAudioRouteKind.speaker, active: true),
    ],
  );

  static const onHold = CallViewState(
    party: _nordlicht,
    phase: CallPhase.held,
    line: 'the Support line',
    elapsed: Duration(minutes: 3, seconds: 10),
    heldFor: Duration(seconds: 42),
    devices: _devices,
    audioRoutes: _routes,
  );

  static const secondRings = CallViewState(
    party: _nordlicht,
    phase: CallPhase.active,
    line: 'the Support line',
    elapsed: Duration(minutes: 2, seconds: 51),
    waiting: _kanzlei,
    waitingLine: 'extension 200',
    devices: _devices,
    audioRoutes: _routes,
  );

  static const twoCalls = CallViewState(
    party: _kanzlei,
    phase: CallPhase.active,
    elapsed: Duration(seconds: 25),
    onHoldCall: _nordlicht,
    onHoldFor: Duration(seconds: 31),
    devices: _devices,
    audioRoutes: _routes,
  );

  static const transferAskFirst = CallViewState(
    party: _lea,
    phase: CallPhase.active,
    outgoing: true,
    elapsed: Duration(seconds: 9),
    onHoldCall: _nordlicht,
    onHoldFor: Duration(seconds: 14),
    consulting: true,
    devices: _devices,
    audioRoutes: _routes,
  );

  static const joined = CallViewState(
    party: _lea,
    phase: CallPhase.active,
    elapsed: Duration(minutes: 1, seconds: 12),
    others: ['Lea Brandt', 'Nordlicht Bäckerei'],
    devices: _devices,
    audioRouteItems: _earAndSpeaker,
  );

  static const weak = CallViewState(
    party: _nordlicht,
    phase: CallPhase.active,
    line: 'the Support line',
    elapsed: Duration(minutes: 4, seconds: 2),
    quality: CallQuality.weak,
    devices: _devices,
    audioRoutes: _routes,
  );

  static const reconnecting = CallViewState(
    party: _nordlicht,
    phase: CallPhase.reconnecting,
    line: 'the Support line',
    elapsed: Duration(minutes: 4, seconds: 9),
    reconnectingFor: Duration(seconds: 4),
    devices: _devices,
    audioRoutes: _routes,
  );

  static const emergencyWaits = CallViewState(
    party: CallParty(name: '112', number: '112'),
    phase: CallPhase.outgoing,
    outgoing: true,
    emergencyWait: EmergencyWait(number: '112', left: Duration(seconds: 14)),
  );

  static const moved = CallViewState(
    party: _nordlicht,
    phase: CallPhase.moved,
    line: 'the Support line',
    elapsed: Duration(minutes: 5, seconds: 30),
    movedTo: 'Desktop app',
    devices: _devices,
  );

  /// Every sample with its name, in the order of the mock-up's table.
  static const all = <String, CallViewState>{
    'incoming': incoming,
    'ringing-out': ringingOut,
    'in-a-call': active,
    'muted-recording-speaker': muted,
    'on-hold': onHold,
    'second-call-rings': secondRings,
    'two-calls': twoCalls,
    'transfer-ask-first': transferAskFirst,
    'joined': joined,
    'weak-connection': weak,
    'reconnecting': reconnecting,
    'emergency-waits': emergencyWaits,
    'call-moved': moved,
  };
}
