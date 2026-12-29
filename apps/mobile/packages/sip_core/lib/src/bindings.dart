// The C interface of native/include/sipcore.h. The library is the code
// asset hook/build.dart builds and bundles with the app.
@DefaultAsset('package:sip_core/src/bindings.dart')
library;

import 'dart:convert';
import 'dart:ffi';

import 'package:ffi/ffi.dart';

const handleSize = 192;

final class SipcoreConfig extends Struct {
  external Pointer<Utf8> userAgent;
  external Pointer<Utf8> caFile;
  external Pointer<Utf8> listen;
  @Int32()
  external int loopback;
  external Pointer<Utf8> extra;
}

final class SipcoreEvent extends Struct {
  @Int32()
  external int type;
  @Int32()
  external int status;
  @Int32()
  external int direction;
  @Int32()
  external int value;
  @Int32()
  external int value2;
  @Array(64)
  external Array<Uint8> account;
  @Array(handleSize)
  external Array<Uint8> call;
  @Array(256)
  external Array<Uint8> peerUri;
  @Array(128)
  external Array<Uint8> peerName;
  @Array(4096)
  external Array<Uint8> text;
}

final class SipcoreAccount extends Struct {
  external Pointer<Utf8> aor;
  external Pointer<Utf8> displayName;
  external Pointer<Utf8> authUser;
  external Pointer<Utf8> password;
  external Pointer<Utf8> outbound;
  @Int32()
  external int transport;
  @Int32()
  external int mediaEncryption;
  @Int32()
  external int mediaNat;
  external Pointer<Utf8> stunServer;
  external Pointer<Utf8> stunUser;
  external Pointer<Utf8> stunPassword;
  external Pointer<Utf8> codecs;
  @Int32()
  external int registerSeconds;
  @Int32()
  external int messageWaiting;
  @Int32()
  external int keepalive;
  external Pointer<Utf8> audioSource;
  external Pointer<Utf8> audioPlayer;
}

final class SipcoreCallInfo extends Struct {
  @Array(handleSize)
  external Array<Uint8> call;
  @Array(64)
  external Array<Uint8> account;
  @Array(256)
  external Array<Uint8> peerUri;
  @Array(128)
  external Array<Uint8> peerName;
  @Array(32)
  external Array<Uint8> codec;
  @Int32()
  external int state;
  @Int32()
  external int direction;
  @Int32()
  external int onHold;
  @Int32()
  external int muted;
  @Int32()
  external int secure;
  @Int32()
  external int srate;
  @Int32()
  external int durationS;
}

final class SipcoreAudioDevice extends Struct {
  @Array(32)
  external Array<Uint8> driver;
  @Array(192)
  external Array<Uint8> name;
  @Int32()
  external int isDefault;
}

/// A zero-terminated UTF-8 string out of a fixed C array, which may end inside a character.
String cString(Array<Uint8> a, int size) {
  final bytes = <int>[];
  for (var i = 0; i < size; i++) {
    final b = a[i];
    if (b == 0) break;
    bytes.add(b);
  }
  return utf8.decode(bytes, allowMalformed: true);
}

@Native<Int32 Function(Pointer<SipcoreConfig>)>(symbol: 'sipcore_start')
external int sipcoreStart(Pointer<SipcoreConfig> config);

@Native<Void Function()>(symbol: 'sipcore_stop')
external void sipcoreStop();

@Native<Pointer<Utf8> Function()>(symbol: 'sipcore_version')
external Pointer<Utf8> sipcoreVersion();

@Native<Int32 Function(Pointer<Void>)>(symbol: 'sipcore_dart_init')
external int sipcoreDartInit(Pointer<Void> apiDlData);

@Native<Void Function(Int64)>(symbol: 'sipcore_set_notify_port')
external void sipcoreSetNotifyPort(int port);

@Native<Int32 Function()>(symbol: 'sipcore_running')
external int sipcoreRunning();

@Native<Int32 Function(Pointer<SipcoreEvent>)>(symbol: 'sipcore_next_event')
external int sipcoreNextEvent(Pointer<SipcoreEvent> out);

@Native<Int32 Function(Pointer<Utf8>, Pointer<SipcoreAccount>)>(symbol: 'sipcore_account_add')
external int sipcoreAccountAdd(Pointer<Utf8> id, Pointer<SipcoreAccount> account);

@Native<Int32 Function(Pointer<Utf8>)>(symbol: 'sipcore_account_remove')
external int sipcoreAccountRemove(Pointer<Utf8> id);

@Native<Int32 Function(Pointer<Utf8>, Int32)>(symbol: 'sipcore_account_register')
external int sipcoreAccountRegister(Pointer<Utf8> id, int on);

@Native<Int32 Function(Pointer<Utf8>, Pointer<Utf8>, Pointer<Utf8>, Size)>(symbol: 'sipcore_call_dial')
external int sipcoreCallDial(Pointer<Utf8> account, Pointer<Utf8> uri, Pointer<Utf8> call, int size);

@Native<Int32 Function(Pointer<Utf8>)>(symbol: 'sipcore_call_answer')
external int sipcoreCallAnswer(Pointer<Utf8> call);

@Native<Int32 Function(Pointer<Utf8>, Int32)>(symbol: 'sipcore_call_hangup')
external int sipcoreCallHangup(Pointer<Utf8> call, int status);

@Native<Int32 Function(Pointer<Utf8>, Int32)>(symbol: 'sipcore_call_hold')
external int sipcoreCallHold(Pointer<Utf8> call, int hold);

@Native<Int32 Function(Pointer<Utf8>, Int32)>(symbol: 'sipcore_call_mute')
external int sipcoreCallMute(Pointer<Utf8> call, int mute);

@Native<Int32 Function(Pointer<Utf8>, Pointer<Utf8>)>(symbol: 'sipcore_call_dtmf')
external int sipcoreCallDtmf(Pointer<Utf8> call, Pointer<Utf8> keys);

@Native<Int32 Function(Pointer<Utf8>, Pointer<Utf8>)>(symbol: 'sipcore_call_transfer')
external int sipcoreCallTransfer(Pointer<Utf8> call, Pointer<Utf8> uri);

@Native<Int32 Function(Pointer<Utf8>, Pointer<Utf8>)>(symbol: 'sipcore_call_attended')
external int sipcoreCallAttended(Pointer<Utf8> call, Pointer<Utf8> consult);

@Native<Int32 Function(Int32)>(symbol: 'sipcore_conference')
external int sipcoreConference(int on);

@Native<Int32 Function(Pointer<Utf8>, Pointer<SipcoreCallInfo>)>(symbol: 'sipcore_call_info_get')
external int sipcoreCallInfoGet(Pointer<Utf8> call, Pointer<SipcoreCallInfo> out);

@Native<Int32 Function(Pointer<SipcoreCallInfo>, Int32)>(symbol: 'sipcore_calls')
external int sipcoreCalls(Pointer<SipcoreCallInfo> out, int max);

@Native<Int32 Function(Pointer<Utf8>, Pointer<Utf8>)>(symbol: 'sipcore_subscribe_dialog')
external int sipcoreSubscribeDialog(Pointer<Utf8> account, Pointer<Utf8> uri);

@Native<Int32 Function(Pointer<Utf8>, Pointer<Utf8>)>(symbol: 'sipcore_unsubscribe_dialog')
external int sipcoreUnsubscribeDialog(Pointer<Utf8> account, Pointer<Utf8> uri);

@Native<Int32 Function(Int32, Pointer<SipcoreAudioDevice>, Int32)>(symbol: 'sipcore_audio_devices')
external int sipcoreAudioDevices(int role, Pointer<SipcoreAudioDevice> out, int max);

@Native<Int32 Function(Int32, Pointer<Utf8>, Pointer<Utf8>)>(symbol: 'sipcore_audio_select')
external int sipcoreAudioSelect(int role, Pointer<Utf8> driver, Pointer<Utf8> device);

@Native<Int32 Function(Int32, Int32)>(symbol: 'sipcore_audio_processing')
external int sipcoreAudioProcessing(int echoCancel, int noiseSuppress);

@Native<Int32 Function(Int32)>(symbol: 'sipcore_test_tone')
external int sipcoreTestTone(int hz);

@Native<Int32 Function(Pointer<Utf8>, Size)>(symbol: 'sipcore_test_hears')
external int sipcoreTestHears(Pointer<Utf8> json, int size);

@Native<Int32 Function()>(symbol: 'sipcore_test_selfsigned')
external int sipcoreTestSelfsigned();

@Native<Int32 Function(Int32)>(symbol: 'sipcore_test_trace')
external int sipcoreTestTrace(int on);

@Native<Int32 Function(Int32)>(symbol: 'sipcore_test_stall')
external int sipcoreTestStall(int ms);
