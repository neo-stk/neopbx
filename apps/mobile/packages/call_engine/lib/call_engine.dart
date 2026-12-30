/// Pure-Dart signalling, media abstractions and call state engine for NeoPBX mobile apps.
///
/// For the production `flutter_webrtc` media backend, also import
/// `package:call_engine/flutter_webrtc.dart`.
library;

export 'src/connectivity/connectivity_monitor.dart'
    show ConnectivityMonitor, StaticConnectivityMonitor;
export 'src/engine/call_engine.dart' show CallEngine, CallEngineConfig;
export 'src/engine/call_match.dart'
    show
        CallMergeDelegate,
        CallbackCallMergeDelegate,
        ServerLiveCall,
        ServerLiveParty,
        matchEngineCall;
export 'src/engine/dial_target.dart' show dialTarget, normalizeDtmfTones;
export 'src/engine/end_reason.dart' show mapSessionEndReason;
export 'src/media/audio_hooks.dart'
    show
        AudioRouteController,
        DefaultNoiseSuppressionController,
        NoiseSuppressionController,
        NoopAudioRouteController;
export 'src/media/call_devices.dart'
    show CallDevice, CallDeviceList, CallDevices, SystemDevices, findDevice, forCalls;
export 'src/media/media_engine.dart'
    show
        AudioCaptureConfig,
        CallPeerConnection,
        LocalAudioTrack,
        MediaEngine,
        MicrophoneWatch,
        PeerIceState;
export 'src/media/quality_stats.dart'
    show RtcStatEntry, capturedAudioSeconds, parseCallStatistics;
export 'src/media/sdp.dart'
    show
        SdpDirection,
        defaultAudioCodecOrder,
        hasDtlsSrtp,
        isRemoteHoldSdp,
        prioritizeAudioCodecs,
        readAudioDirection,
        setAudioDirection;
export 'src/models/audio_route.dart' show AudioRoute;
export 'src/models/call_engine_state.dart' show CallEngineState;
export 'src/models/call_snapshot.dart' show CallParty, CallSnapshot;
export 'src/models/call_state.dart'
    show CallDirection, CallEndReason, CallState, RegistrationState;
export 'src/models/call_statistics.dart' show CallStatistics;
export 'src/models/credentials.dart'
    show CallbackCredentialProvider, CredentialProvider, SipCredentials;
export 'src/models/errors.dart' show CallEngineErrorCode, CallEngineException;
export 'src/models/ice_server.dart'
    show CallbackIceServerProvider, IceServer, IceServerProvider;
export 'src/models/network_status.dart' show NetworkStatus, NetworkType;
export 'src/sip/digest_auth.dart' show DigestAuth, DigestChallenge;
export 'src/sip/io_sip_socket.dart' show IoSipSocket;
export 'src/sip/sip_client.dart' show SipClient;
export 'src/sip/sip_message.dart'
    show SipCSeq, SipHeader, SipMessage, SipRequest, SipResponse, parseSipFragStatus;
export 'src/sip/sip_socket.dart'
    show
        SipSocket,
        SipSocketCloseEvent,
        SipSocketConnectException,
        SipSocketConnector;
export 'src/sip/sip_ua.dart'
    show
        SipCallSession,
        SipDelivery,
        SipEndOriginator,
        SipReplacesTarget,
        SipSessionEnd,
        SipStep,
        SipTransactionException,
        sipCloseComingBack,
        sipCloseKeepsDevice,
        sipCloseMoved,
        sipCloseRestartHeld,
        SipUaConfig,
        SipUserAgent,
        SipUserAgentFactory;
export 'src/sip/sip_uri.dart'
    show SipNameAddr, SipUri, isAnsweredElsewhereReason;
