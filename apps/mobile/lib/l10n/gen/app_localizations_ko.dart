// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Korean (`ko`).
class AppLocalizationsKo extends AppLocalizations {
  AppLocalizationsKo([String locale = 'ko']) : super(locale);

  @override
  String get addAddress => '주소';

  @override
  String get addChecking => '주소 확인 중';

  @override
  String get addErrorAppTooOld => '이 앱은 전화 시스템에 비해 너무 오래되었습니다. 앱을 업데이트한 뒤 다시 시도하세요.';

  @override
  String get addErrorCertificate => '이 주소의 인증서가 유효하지 않아 앱이 연결하지 않습니다.';

  @override
  String get addErrorEmpty => '먼저 주소를 입력하세요.';

  @override
  String get addErrorHttp => '앱은 https로만 연결합니다.';

  @override
  String get addErrorInvalid => '주소가 아닙니다. pbx.example.com처럼 입력하세요.';

  @override
  String get addErrorNetwork => '주소에 연결할 수 없습니다. 주소와 연결을 확인하세요.';

  @override
  String get addErrorNotNeopbx => '이 주소에서 응답하는 NeoPBX가 없습니다.';

  @override
  String get addErrorServerTooOld => '이 전화 시스템은 앱에 비해 너무 오래되었습니다. 관리자에게 업데이트를 요청하세요.';

  @override
  String get addText => '전화 시스템의 주소를 입력하세요. 관리자가 알려 줄 수 있습니다.';

  @override
  String get answer => '받기';

  @override
  String get askFirst => '먼저 묻기';

  @override
  String get audio => '오디오';

  @override
  String get backToCall => '통화로 돌아가기';

  @override
  String get barSettings => '설정';

  @override
  String barSystem(String name) {
    return '전화 시스템: $name. 전환';
  }

  @override
  String get call => '전화 걸기';

  @override
  String get callActionNotSent => '처리되지 않았습니다. 서버에 연결할 수 없습니다.';

  @override
  String callAddBusy(String name) {
    return '$name 님이 통화 중입니다';
  }

  @override
  String callAddDeclined(String name) {
    return '$name 님이 거절했습니다';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name 님이 받지 않았습니다';
  }

  @override
  String get callAddNow => '통화에 추가';

  @override
  String get callAddPerson => '사람 추가';

  @override
  String callAddRinging(String name) {
    return '$name에서 울리는 중…';
  }

  @override
  String get callAddTitle => '통화에 사람 추가';

  @override
  String callAddUnavailable(String name) {
    return '$name 님에게 연결할 수 없었습니다';
  }

  @override
  String callAnd(String first, String second) {
    return '$first, $second';
  }

  @override
  String get callControls => '통화 조작';

  @override
  String callDoorCamera(String name) {
    return '$name 카메라';
  }

  @override
  String get callDoorNotOpened => '문을 열 수 없습니다. 다시 시도하세요.';

  @override
  String get callDoorOpen => '문 열기';

  @override
  String get callDoorOpened => '문을 열었습니다';

  @override
  String callElsewhereOnDevice(String device) {
    return '$device에서 통화 중';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return '통화를 넘겨받지 못했습니다. $device에 그대로 있습니다.';
  }

  @override
  String get callElsewhereTakeHere => '여기서 받기';

  @override
  String get callElsewhereTaking => '통화를 넘겨받는 중…';

  @override
  String get callEmergencyMayNotBeOut => '긴급 전화가 걸리지 않았을 수 있습니다. 가능하면 다른 전화를 사용하세요. 계속 시도하고 있습니다.';

  @override
  String get callEmergencyNotPlaced => '긴급 전화가 걸리지 않았습니다. 다른 전화를 사용하세요.';

  @override
  String get callEmergencyOpen => '전화 앱 열기';

  @override
  String get callEmergencyText => '긴급 전화번호는 NeoPBX가 아니라 휴대전화의 기본 전화 앱으로 연결됩니다.';

  @override
  String get callEmergencyThroughPbx => '이 기기에는 전화 앱이 없어 긴급 전화가 NeoPBX를 통해 연결됩니다.';

  @override
  String get callEmergencyTitle => '긴급 통화';

  @override
  String get callEmergencyUsePhone => '긴급 전화가 아직 걸리지 않았습니다. 가능하면 다른 전화를 사용하세요.';

  @override
  String callEmergencyWaiting(String seconds) {
    return '연결을 기다리는 중, $seconds초 남음';
  }

  @override
  String get callEndAnsweredElsewhere => '다른 기기에서 받았습니다.';

  @override
  String get callEndBusy => '통화 중이었습니다.';

  @override
  String get callEndDeclined => '통화가 거절되었습니다.';

  @override
  String get callEndFailed => '통화에 실패했습니다.';

  @override
  String get callEndLocal => '통화를 종료했습니다.';

  @override
  String get callEndMicrophone => '통화하려면 마이크가 필요합니다.';

  @override
  String get callEndMoved => '다른 기기로 옮김';

  @override
  String get callEndNetwork => '연결이 끊어졌습니다.';

  @override
  String get callEndNoAnswer => '아무도 받지 않았습니다.';

  @override
  String get callEndNotFound => '없는 번호입니다.';

  @override
  String get callEndRemote => '상대방이 전화를 끊었습니다.';

  @override
  String get callEndTransferred => '통화가 돌려졌습니다.';

  @override
  String get callEndUnavailable => '아무에게도 연결되지 않았습니다.';

  @override
  String get callErrorDeviceLimit => '허용된 만큼의 기기를 이미 사용하고 있습니다. 설정의 내 기기에서 하나를 제거하세요.';

  @override
  String get callErrorNetwork => '서버에 연결할 수 없습니다.';

  @override
  String get callErrorNoExtension => '계정에 아직 내선 번호가 없습니다. 관리자에게 요청하세요.';

  @override
  String get callErrorRegistrationRefused => '전화 시스템이 로그인을 거부했습니다.';

  @override
  String get callErrorSignedOut => '로그아웃되었습니다. 전화를 받으려면 다시 로그인하세요.';

  @override
  String callFaxIn(String box) {
    return '받는 팩스, $box';
  }

  @override
  String callFaxOut(String box) {
    return '보내는 팩스, $box';
  }

  @override
  String callFaxPage(String page) {
    return '$page페이지';
  }

  @override
  String get callFaxTaken => '팩스가 내 팩스함으로 갑니다.';

  @override
  String get callFindColleague => '동료 찾기';

  @override
  String get callHandOver => '넘기기';

  @override
  String callHandOverTo(String name, String target) {
    return '$name을(를) $target에게 넘기기';
  }

  @override
  String get callHangUp => '통화 종료';

  @override
  String get callHangupDropped => '여기서는 통화를 끊었지만 통화 종료가 서버에 전달되지 않았습니다. 상대방은 아직 연결되어 있을 수 있습니다.';

  @override
  String get callHangupNotSent => '여기서는 통화를 끊었지만 상대방은 아직 연결되어 있을 수 있습니다. 서버가 돌아오는 즉시 통화 종료를 보냅니다.';

  @override
  String get callHangupSent => '통화 종료가 서버에 전달되었습니다.';

  @override
  String get callHereNow => '이 통화는 이제 여기 있습니다';

  @override
  String get callHoldAnswer => '보류하고 받기';

  @override
  String callIncomingFrom(String name) {
    return '$name의 수신 전화';
  }

  @override
  String callIncomingOn(String line) {
    return '$line(으)로 수신';
  }

  @override
  String get callJoin => '합치기';

  @override
  String get callKeyOffOnHold => '통화를 재개하면 사용할 수 있습니다';

  @override
  String get callKeyOffReconnecting => '통화가 복구되면 다시 사용할 수 있습니다';

  @override
  String get callKeyOffTwoCalls => '통화가 하나일 때 사용할 수 있습니다. 먼저 다른 통화를 합치거나 종료하세요';

  @override
  String get callKeyOffUntilAnswered => '통화가 연결되면 사용할 수 있습니다';

  @override
  String get callKeyUnconfirmed => '키패드 입력이 상대방에게 전달되지 않았을 수 있습니다.';

  @override
  String callMicChanged(String name) {
    return '마이크가 $name(으)로 바뀌었습니다';
  }

  @override
  String get callMicChangedUnnamed => '마이크가 컴퓨터 기본값으로 바뀌었습니다';

  @override
  String get callMicMissing => '마이크가 꺼져 있습니다. 상대방이 내 목소리를 들을 수 없습니다.';

  @override
  String get callMicOpen => '전화 설정 열기';

  @override
  String get callMicText => 'NeoPBX가 전화를 걸고 받으려면 마이크가 필요합니다. 전화 설정에서 NeoPBX의 마이크를 켠 뒤 돌아오세요.';

  @override
  String get callMicTitle => '마이크 허용';

  @override
  String get callMicTurnOn => '마이크 켜기';

  @override
  String get callMove => '이 통화 옮기기';

  @override
  String get callMoveBack => '이 전화로 다시 옮기기';

  @override
  String get callMoveCall => '통화 옮기기';

  @override
  String callMoveDone(String device) {
    return '통화를 $device(으)로 옮겼습니다.';
  }

  @override
  String get callMoveFailed => '통화를 옮기지 못했습니다. 여기에 그대로 있습니다.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device이(가) 통화 중입니다. 통화는 여기에 있습니다.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device에서 거절했습니다. 통화는 여기에 있습니다.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device에서 받지 않았습니다. 통화는 여기에 있습니다.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return '$device에서 아무도 1을 누르지 않았습니다. 통화는 여기에 있습니다.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device에 연결할 수 없습니다. 통화는 여기에 있습니다.';
  }

  @override
  String get callMoveMobile => '내 휴대폰';

  @override
  String get callMoveNone => '연결된 다른 기기가 없습니다.';

  @override
  String callMoveRinging(String device) {
    return '$device에서 벨이 울리는 중…';
  }

  @override
  String get callNoise => '소음 억제';

  @override
  String callNowOn(String device) {
    return '지금 $device';
  }

  @override
  String callOnHold(String time) {
    return '보류 중 $time';
  }

  @override
  String get callPermAllow => '허용';

  @override
  String get callPermBluetoothReason => '헤드셋으로 통화 오디오를 연결하려면 NeoPBX에 Bluetooth 권한이 필요합니다.';

  @override
  String get callPermMicReason => '상대방이 내 목소리를 들을 수 있도록 NeoPBX에 마이크 권한이 필요합니다.';

  @override
  String get callPermNotificationsReason => '잠금 화면에서 수신 전화를 표시하려면 NeoPBX에 알림 권한이 필요합니다.';

  @override
  String get callQualityFair => '연결 보통';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => '연결 나쁨';

  @override
  String get callQualityReasonJitter => '고르지 않은 지연 (지터)';

  @override
  String get callQualityReasonLatency => '지연 김';

  @override
  String get callQualityReasonNoAudio => '오디오가 들어오지 않음';

  @override
  String get callQualityReasonPacketLoss => '패킷 손실 많음';

  @override
  String callReconnecting(String seconds) {
    return '다시 연결 중, $seconds초';
  }

  @override
  String get callReply => '메시지로 답장';

  @override
  String get callReplyBusy => '다른 통화 중입니다. 메시지를 남겨 주세요.';

  @override
  String get callReplyChat => '채팅으로 메시지를 보내 줄 수 있나요?';

  @override
  String get callReplyLater => '몇 분 뒤에 다시 전화할게요.';

  @override
  String get callReplyOwn => '또는 직접 작성';

  @override
  String get callReplySend => '보내고 거절';

  @override
  String callReplyTitle(String name) {
    return '$name에게 답장';
  }

  @override
  String get callResume => '재개';

  @override
  String get callRouteCar => '차량 오디오';

  @override
  String get callRouteWired => '유선 헤드셋';

  @override
  String get callSecondCall => '두 번째 전화';

  @override
  String get callSendNow => '지금 돌려주기';

  @override
  String get callSendVoicemail => '음성 사서함으로 보내기';

  @override
  String get callStateConnecting => '연결 중';

  @override
  String get callStateDialing => '거는 중';

  @override
  String get callStateRemoteHeld => '상대방이 보류함';

  @override
  String get callStateRingingOut => '신호 가는 중';

  @override
  String get callSwap => '전환';

  @override
  String get callSystemInCall => '통화 중';

  @override
  String get callSystemIncoming => '수신 전화';

  @override
  String get callSystemIncomingVideo => '수신 영상 통화';

  @override
  String get callSystemMuted => '음소거됨';

  @override
  String get callSystemOnHold => '보류 중';

  @override
  String get callSystemOnHoldMuted => '보류 중, 음소거됨';

  @override
  String get callTakeFax => '팩스로 받기';

  @override
  String get callTonesSent => '보낸 톤';

  @override
  String get callTransfer => '돌려주기';

  @override
  String callTransferDone(String name, String target) {
    return '$name님이 이제 $target님과 연결되었습니다';
  }

  @override
  String callTransferSent(String name, String target) {
    return '$name님을 $target님에게 돌려주는 중';
  }

  @override
  String callTransferTitle(String name) {
    return '$name 돌려주기';
  }

  @override
  String get callVideo => '영상';

  @override
  String get callWeak => '연결 약함';

  @override
  String get callWeakDelay => '연결 약함: 목소리가 늦게 도착합니다';

  @override
  String get callWeakNote => '연결 약함: 네트워크에서 소리가 끊깁니다';

  @override
  String callWith(String name) {
    return '$name과(와) 통화';
  }

  @override
  String get cancel => '취소';

  @override
  String get carAddPerson => '사람 추가';

  @override
  String get carAddTo => '통화에 추가';

  @override
  String get carAnswer => '받기';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => '대기 중';

  @override
  String get carAway => '자리 비움';

  @override
  String get carCall => '전화 걸기';

  @override
  String get carCallBack => '다시 걸기';

  @override
  String carCalledLine(String line) {
    return '$line(으)로 걸려 옴';
  }

  @override
  String get carCalling => '거는 중';

  @override
  String get carContacts => '연락처';

  @override
  String get carDecline => '거절';

  @override
  String get carDelete => '삭제';

  @override
  String get carDiscordChannels => 'Discord 채널';

  @override
  String get carDoNotDisturb => '방해 금지';

  @override
  String get carEmptyRoom => '회의실에 아무도 없음';

  @override
  String get carFavourites => '즐겨찾기';

  @override
  String get carHangUp => '통화 종료';

  @override
  String carHeldCall(String name) {
    return '$name, 보류 중';
  }

  @override
  String get carHold => '보류';

  @override
  String get carInUse => '사용 중';

  @override
  String get carIncoming => '수신';

  @override
  String get carIncomingCall => '수신 전화';

  @override
  String get carLockedText => '주차한 후 NeoPBX 잠금을 해제하세요.';

  @override
  String get carLockedTitle => 'NeoPBX가 잠겨 있습니다';

  @override
  String get carLoggedIn => '로그인됨';

  @override
  String get carLoggedOut => '로그아웃됨';

  @override
  String get carMarkHeard => '들음으로 표시';

  @override
  String get carMarkNew => '새 메시지로 표시';

  @override
  String get carMeetingLocked => '잠김';

  @override
  String get carMeetings => '회의 및 회의실';

  @override
  String get carMicrophoneText => 'NeoPBX가 마이크를 사용할 수 없습니다. 주차한 후 설정에서 허용하세요.';

  @override
  String get carMissed => '부재중';

  @override
  String get carMore => '더보기';

  @override
  String get carMute => '음소거';

  @override
  String get carMuted => '음소거됨';

  @override
  String get carNeedsPin => 'PIN 필요';

  @override
  String get carNewMessage => '새 메시지';

  @override
  String get carNoCalls => '아직 통화가 없습니다';

  @override
  String get carNoColleagues => '동료가 없습니다';

  @override
  String get carNoContacts => '연락처가 없습니다';

  @override
  String get carNoFavourites => '아직 즐겨찾기가 없습니다';

  @override
  String get carNoMeetings => '오늘 회의가 없습니다';

  @override
  String get carNoNumber => '번호 없음';

  @override
  String get carNoPhoneOnline => '온라인 전화 없음';

  @override
  String get carNoQueues => '어떤 대기열에도 속해 있지 않습니다';

  @override
  String get carNoVoicemail => '음성 메시지가 없습니다';

  @override
  String get carNotByPhone => '전화로는 불가';

  @override
  String get carOffline => '오프라인';

  @override
  String get carOfflineText => '네트워크가 없습니다. NeoPBX가 자동으로 다시 연결합니다.';

  @override
  String get carOnCall => '통화 중';

  @override
  String get carOnHold => '보류 중';

  @override
  String get carOtherCalls => '기타 통화';

  @override
  String get carOutgoing => '발신';

  @override
  String carPeopleInRoom(String count) {
    return '회의실에 $count명';
  }

  @override
  String get carPhoneSystem => '전화 시스템';

  @override
  String get carPlay => '재생';

  @override
  String get carQueues => '대기열';

  @override
  String get carRecent => '최근';

  @override
  String get carReconnecting => '다시 연결 중';

  @override
  String get carResume => '재개';

  @override
  String get carRinging => '벨 울림';

  @override
  String get carRooms => '회의실';

  @override
  String get carRunningNow => '진행 중';

  @override
  String get carSignedOutText => '주차한 후 NeoPBX에 로그인하세요.';

  @override
  String get carSignedOutTitle => '로그인되지 않음';

  @override
  String carStartsAt(String time) {
    return '$time에 시작';
  }

  @override
  String get carStatus => '상태';

  @override
  String get carStop => '정지';

  @override
  String get carSwap => '전환';

  @override
  String get carTalking => '통화 중';

  @override
  String get carTeam => '팀';

  @override
  String get carToday => '오늘';

  @override
  String get carTransfer => '돌려주기';

  @override
  String get carTransferTo => '돌려줄 대상';

  @override
  String get carUnmute => '음소거 해제';

  @override
  String get carUnreachableText => '전화 시스템이 응답하지 않습니다. NeoPBX가 자동으로 다시 시도합니다.';

  @override
  String get carVoicemail => '음성 사서함';

  @override
  String carWaiting(String count) {
    return '$count명 대기 중';
  }

  @override
  String get carYourRoom => '내 회의실';

  @override
  String get chatActionFailed => '작업을 완료하지 못했습니다. 다시 시도하세요.';

  @override
  String get chatAddMember => '추가';

  @override
  String get chatAddPeople => '사람 추가';

  @override
  String get chatAttach => '파일 첨부';

  @override
  String get chatAttachedFiles => '첨부 파일';

  @override
  String get chatBackToList => '대화 목록으로 돌아가기';

  @override
  String get chatCameraOff => 'NeoPBX의 카메라가 꺼져 있습니다. 휴대전화 설정에서 NeoPBX의 카메라를 켠 다음 다시 시도하세요.';

  @override
  String get chatCameraUnavailable => '이 기기에서 카메라를 사용할 수 없습니다.';

  @override
  String get chatCancelEdit => '편집 취소';

  @override
  String get chatCancelReply => '답장 취소';

  @override
  String get chatChooseFile => '파일 선택';

  @override
  String get chatChooseMembers => '멤버 선택';

  @override
  String get chatChoosePerson => '상대 선택';

  @override
  String get chatChoosePhoto => '사진 선택';

  @override
  String get chatClose => '처리 완료로 표시';

  @override
  String get chatCloseText => '진행 중인 목록에서 제외됩니다. 상대가 새 메시지를 보내면 새 대화가 시작됩니다.';

  @override
  String chatCloseTitle(String title) {
    return '$title을 처리 완료로 표시할까요?';
  }

  @override
  String get chatClosedDone => '대화를 처리 완료로 표시했습니다.';

  @override
  String get chatClosedNotice => '이 대화는 처리 완료되었습니다. 답장하려면 다시 여세요.';

  @override
  String get chatContactOptedOut => '수신 거부함(STOP)';

  @override
  String get chatConversationActions => '대화 작업';

  @override
  String get chatConversations => '대화';

  @override
  String get chatCopied => '클립보드에 복사됨';

  @override
  String get chatCopy => '복사';

  @override
  String get chatDayToday => '오늘';

  @override
  String get chatDayYesterday => '어제';

  @override
  String get chatDecline => '거절';

  @override
  String get chatDelete => '삭제';

  @override
  String get chatDeleteMessage => '메시지 삭제';

  @override
  String get chatDeleteMessageText => '대화의 모든 참여자에게 메시지가 삭제되었음이 표시됩니다. 내용과 파일은 사라집니다.';

  @override
  String get chatDeleteMessageTitle => '이 메시지를 삭제할까요?';

  @override
  String get chatDeleteText => '이 대화의 모든 메시지와 파일이 모든 참여자에게서 삭제됩니다.';

  @override
  String chatDeleteTitle(String title) {
    return '$title을 삭제할까요?';
  }

  @override
  String get chatDeliveryDelivered => '전달됨';

  @override
  String get chatDeliveryFailed => '전달 안 됨';

  @override
  String get chatDeliveryQueued => '전송 대기 중';

  @override
  String get chatDeliverySent => '보냄';

  @override
  String get chatDepartment => '부서';

  @override
  String get chatDepartmentConversation => '부서 전체';

  @override
  String chatDraftPrefix(String text) {
    return '임시 보관: $text';
  }

  @override
  String get chatEdit => '편집';

  @override
  String get chatEdited => '수정됨';

  @override
  String get chatEditing => '메시지 편집 중';

  @override
  String get chatEmptyText => '동료와의 채팅과 외부 메시지가 여기에 표시됩니다.';

  @override
  String get chatEmptyTitle => '아직 대화가 없습니다';

  @override
  String get chatExtension => '내선';

  @override
  String get chatFileOpenFailed => '파일을 열 수 없습니다.';

  @override
  String chatFileTooLarge(String max) {
    return '파일 크기가 $max보다 큽니다.';
  }

  @override
  String get chatFileTypeNotAllowed => '허용되지 않는 파일 형식입니다.';

  @override
  String chatFilesCount(String count) {
    return '파일: $count개';
  }

  @override
  String chatFilesLimit(String max) {
    return '메시지당 파일은 최대 $max개까지 보낼 수 있습니다.';
  }

  @override
  String get chatForbidden => '이 작업에 대한 권한이 없습니다.';

  @override
  String get chatGroupTitle => '그룹 이름';

  @override
  String get chatLeave => '나가기';

  @override
  String get chatLeaveText => '더 이상 이 그룹과 메시지를 볼 수 없습니다.';

  @override
  String chatLeaveTitle(String title) {
    return '$title에서 나갈까요?';
  }

  @override
  String get chatLinkOpenFailed => '링크를 열 수 없습니다.';

  @override
  String get chatLoadFailed => '채팅을 불러오지 못했습니다.';

  @override
  String get chatLoadOlder => '이전 메시지 불러오기';

  @override
  String get chatLoadingConversations => '대화 불러오는 중.';

  @override
  String get chatLoadingMembers => '멤버 불러오는 중.';

  @override
  String get chatLoadingMessages => '메시지 불러오는 중.';

  @override
  String get chatLoadingPeople => '사람 불러오는 중.';

  @override
  String chatLost(String title) {
    return '대화 $title을 더 이상 볼 수 없습니다.';
  }

  @override
  String get chatMakeAdmin => '관리자로 지정';

  @override
  String get chatMakeMember => '멤버로 변경';

  @override
  String get chatMakeOwner => '그룹 넘기기';

  @override
  String chatMemberActions(String name) {
    return '$name 작업';
  }

  @override
  String get chatMembers => '멤버';

  @override
  String chatMembersCount(String count) {
    return '멤버: $count명';
  }

  @override
  String get chatMembersFailed => '멤버를 불러오지 못했습니다.';

  @override
  String chatMembersTitle(String title) {
    return '$title 멤버';
  }

  @override
  String get chatMessageActions => '메시지 작업';

  @override
  String get chatMessageDeleted => '이 메시지는 삭제되었습니다.';

  @override
  String chatMessageTo(String title) {
    return '$title에게 메시지 보내기';
  }

  @override
  String chatMessagesLabel(String title) {
    return '$title와의 메시지';
  }

  @override
  String get chatMessagesMatching => '메시지';

  @override
  String get chatMute => '알림 끄기';

  @override
  String get chatMuted => '알림이 꺼져 있습니다. 메시지에서 언급될 때만 알림을 받습니다.';

  @override
  String get chatNew => '새 대화';

  @override
  String get chatNewDirect => '한 사람';

  @override
  String get chatNewGroup => '그룹';

  @override
  String get chatNewKind => '대화 대상';

  @override
  String get chatNewMessage => '새 메시지';

  @override
  String chatNewMessageFrom(String name) {
    return '$name님의 새 메시지';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => '새 대화';

  @override
  String get chatNoConversation => '열린 대화가 없습니다';

  @override
  String get chatNoConversationsFiltered => '일치하는 대화가 없습니다.';

  @override
  String get chatNoMembers => '멤버가 없습니다.';

  @override
  String get chatNoMessages => '아직 메시지가 없습니다. 첫 메시지를 작성하세요.';

  @override
  String get chatNoPeople => '아직 채팅할 수 있는 사람이 없습니다.';

  @override
  String get chatNoPeopleFound => '일치하는 사람이 없습니다.';

  @override
  String get chatNoPermission => '이 작업을 할 권한이 없습니다. 관리자에게 문의하세요.';

  @override
  String get chatNoSmsNumbers => '아직 SMS를 받는 번호가 없습니다.';

  @override
  String get chatNotificationChannel => '채팅 메시지';

  @override
  String get chatNotificationMarkRead => '읽음으로 표시';

  @override
  String get chatNotificationReply => '답장';

  @override
  String get chatNotificationReplyHint => '답장 입력';

  @override
  String get chatNumbersFailed => 'SMS 번호를 불러오지 못했습니다.';

  @override
  String chatOfferedTo(String name) {
    return '$name에게 제안됨';
  }

  @override
  String get chatOfferedToYou => '나에게 제안됨';

  @override
  String get chatOffline => '오프라인';

  @override
  String get chatOfflineQueued => '연결 대기 중';

  @override
  String get chatOnline => '온라인';

  @override
  String get chatOpen => '열기';

  @override
  String get chatOpenFile => '파일 열기';

  @override
  String get chatPeopleFailed => '사람 목록을 불러오지 못했습니다.';

  @override
  String chatPersonInfo(String name) {
    return '$name 상세 정보';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return '이 사진에서 위치 데이터를 제거할 수 없습니다. JPEG 또는 PNG로 저장하거나 $chooseFile을(를) 사용하세요.';
  }

  @override
  String get chatPick => '목록에서 대화를 선택하세요.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => '빠른 답장';

  @override
  String get chatReadOnlyNotice => '답장하려면 이 대화를 맡으세요.';

  @override
  String chatRemoveFile(String name) {
    return '$name 제거';
  }

  @override
  String get chatRemoveMember => '제거';

  @override
  String get chatRemoveMemberText => '더 이상 이 그룹과 메시지를 볼 수 없게 됩니다.';

  @override
  String chatRemoveMemberTitle(String name) {
    return '$name님을 제거할까요?';
  }

  @override
  String get chatRename => '이름 변경';

  @override
  String get chatRenameTitle => '그룹 이름 변경';

  @override
  String get chatReopen => '다시 열기';

  @override
  String get chatReply => '답장';

  @override
  String chatReplyingTo(String name) {
    return '$name님에게 답장 중';
  }

  @override
  String get chatRetry => '다시 시도';

  @override
  String get chatRoleAdmin => '관리자';

  @override
  String get chatRoleMember => '멤버';

  @override
  String get chatRoleOwner => '소유자';

  @override
  String get chatSaveEdit => '저장';

  @override
  String get chatSaveFile => '파일 저장';

  @override
  String get chatSearchConversations => '대화 검색';

  @override
  String get chatSearchPeople => '사람 검색';

  @override
  String get chatSeen => '읽음';

  @override
  String get chatSend => '보내기';

  @override
  String get chatSendFailed => '메시지를 보내지 못했습니다.';

  @override
  String get chatSending => '보내는 중';

  @override
  String get chatShowAll => '전체';

  @override
  String get chatShowClosed => '완료됨';

  @override
  String get chatShowExternal => '고객';

  @override
  String get chatShowLabel => '표시';

  @override
  String get chatShowMine => '내 대화';

  @override
  String get chatShowTeam => '팀';

  @override
  String get chatShowWaiting => '대기 중';

  @override
  String get chatSignedOut => '메시지를 읽고 보내려면 다시 로그인하세요.';

  @override
  String get chatSmsFirstMessage => '첫 메시지';

  @override
  String get chatSmsFrom => '발신 번호';

  @override
  String get chatSmsTo => '수신 번호';

  @override
  String get chatSmsToHint => '전화 걸 때와 같이 입력, 예: 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return '$number로 SMS';
  }

  @override
  String get chatSomeone => '알 수 없는 사용자';

  @override
  String get chatStart => '시작';

  @override
  String get chatStartFailed => '대화를 시작하지 못했습니다.';

  @override
  String get chatStateActive => '처리 중';

  @override
  String get chatStateClosed => '완료됨';

  @override
  String get chatStateWaiting => '대기 중';

  @override
  String chatSystemClosed(String name) {
    return '$name님이 대화를 처리 완료로 표시했습니다.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return '메시지 없이 $days일이 지나 종료되었습니다.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name님이 다시 메시지를 받길 원합니다.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name님이 메시지 수신 거부를 요청했습니다.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name님이 그룹 $title을 시작했습니다.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name님이 그룹 이름을 $title로 변경했습니다.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name님이 $member님을 추가했습니다.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name님이 그룹을 나갔습니다.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name님이 $member님을 제거했습니다.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name님이 $member님을 관리자로 지정했습니다.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name님이 $member님을 멤버로 변경했습니다.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name님이 그룹을 $member님에게 넘겼습니다.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name님이 대화를 다시 열었습니다.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name님이 대화를 맡았습니다.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name님이 대화를 $to로 되돌렸습니다.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name님이 대화를 $to님에게 넘겼습니다.';
  }

  @override
  String get chatSystemVisitorEnded => '상담원이 방문자의 채팅을 종료했습니다.';

  @override
  String get chatSystemVisitorLeft => '방문자가 채팅을 나갔습니다.';

  @override
  String get chatSystemVisitorMissed => '제때 답변한 사람이 없습니다. 방문자에게 메시지를 남기도록 안내했습니다.';

  @override
  String get chatSystemVisitorOfflineMessage => '응대할 사람이 없을 때 방문자가 메시지를 남겼습니다.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => '맡기';

  @override
  String get chatTakePhoto => '사진 촬영';

  @override
  String chatTakenBy(String name) {
    return '담당: $name';
  }

  @override
  String get chatTeamArchived => '백업 대상에 보관됨';

  @override
  String chatTooLong(String max) {
    return '메시지가 $max자보다 깁니다.';
  }

  @override
  String get chatTranscriptHint => '메일을 보내지 않으려면 비워 두세요.';

  @override
  String get chatTranscriptTo => '대화 기록을 보낼 메일 주소';

  @override
  String get chatTransfer => '넘기기';

  @override
  String chatTransferBack(String name) {
    return '$name로 되돌리기(먼저 응답한 사람이 맡음)';
  }

  @override
  String get chatTransferFailed => '대화를 넘기지 못했습니다.';

  @override
  String chatTransferTitle(String title) {
    return '$title 넘기기';
  }

  @override
  String chatTypingMany(String count) {
    return '입력 중인 사람: $count명';
  }

  @override
  String chatTypingOne(String name) {
    return '$name님이 입력 중입니다.';
  }

  @override
  String get chatUnmute => '알림 켜기';

  @override
  String get chatUploadFailed => '파일을 업로드하지 못했습니다.';

  @override
  String chatUploading(String percent) {
    return '업로드 중, $percent%';
  }

  @override
  String get chatWriteMessage => '메시지 입력';

  @override
  String get chatYou => '나';

  @override
  String chatYouNamed(String name) {
    return '$name (나)';
  }

  @override
  String get close => '닫기';

  @override
  String get commonBack => '뒤로';

  @override
  String get commonContinue => '계속';

  @override
  String get commonCopied => '클립보드에 복사됨';

  @override
  String get commonDone => '완료';

  @override
  String get commonLoading => '로딩 중...';

  @override
  String get commonNobodyMatches => '일치하는 사람이 없습니다.';

  @override
  String get commonNone => '없음';

  @override
  String get commonOff => '꺼짐';

  @override
  String get commonOn => '켜짐';

  @override
  String get commonReadOnlyPage => '이 페이지를 볼 수는 있지만 변경할 수는 없습니다.';

  @override
  String get commonRefresh => '새로고침';

  @override
  String get commonRetry => '다시 시도';

  @override
  String get commonToday => '오늘';

  @override
  String get commonYesterday => '어제';

  @override
  String get contactKindFax => '팩스';

  @override
  String get contactKindHome => '집';

  @override
  String get contactKindMobile => '휴대전화';

  @override
  String get contactKindOther => '기타';

  @override
  String get contactKindWork => '직장';

  @override
  String get contactsCompany => '회사';

  @override
  String get contactsEmail => '이메일';

  @override
  String get contactsEmptyText => '전화 시스템의 전화번호부 연락처가 여기에 표시됩니다.';

  @override
  String get contactsEmptyTitle => '연락처가 아직 없습니다';

  @override
  String get contactsLoadFailed => '전화번호부를 불러올 수 없습니다.';

  @override
  String contactsMoreThanShown(String count) {
    return '처음 $count개를 표시합니다. 나머지는 검색하세요.';
  }

  @override
  String get contactsNoMatch => '검색과 일치하는 항목이 없습니다.';

  @override
  String get contactsNotFound => '연락처를 찾을 수 없습니다';

  @override
  String get contactsOnPhone => '이 휴대전화';

  @override
  String get contactsPermissionAllow => '연락처 허용';

  @override
  String get contactsPermissionDeniedText => '휴대전화 설정에서 연락처 접근이 꺼져 있습니다. 연락처는 이 기기에만 유지되며 절대 업로드되지 않습니다.';

  @override
  String get contactsPermissionText => 'NeoPBX는 이 기기에서만 휴대전화 연락처를 읽으며 절대 업로드하지 않습니다.';

  @override
  String get contactsPermissionTitle => '이 휴대전화의 연락처';

  @override
  String get contactsPersonal => '개인';

  @override
  String get contactsPhoneEmptyText => '휴대전화 주소록에 전화번호가 있는 연락처가 여기에 표시됩니다.';

  @override
  String get contactsPhoneEmptyTitle => '이 휴대전화에 연락처가 없습니다';

  @override
  String get contactsPhonebook => '전화번호부';

  @override
  String get contactsSearch => '연락처 검색';

  @override
  String get contactsSourceCompany => '회사 전화번호부';

  @override
  String get contactsSourcePersonal => '개인 전화번호부';

  @override
  String get dayFriday => '금요일';

  @override
  String get dayMonday => '월요일';

  @override
  String get daySaturday => '토요일';

  @override
  String get daySunday => '일요일';

  @override
  String get dayThursday => '목요일';

  @override
  String get dayTuesday => '화요일';

  @override
  String get dayWednesday => '수요일';

  @override
  String get decline => '거절';

  @override
  String get deleteLabel => '삭제';

  @override
  String get desktopAppLockHint => 'Windows Hello, Touch ID 또는 컴퓨터 암호로 앱 열기를 잠급니다. 수신 전화와 알림은 계속 표시됩니다.';

  @override
  String get desktopAppLockUnavailable => '먼저 이 컴퓨터에서 Windows Hello 또는 Touch ID를 설정하세요.';

  @override
  String get desktopCallPageAnswered => '내가 받을 때';

  @override
  String desktopCallPageHint(String number) {
    return '발신자 번호 자리에 $number가 들어간 웹 주소, 예: 고객 시스템 검색. 아무것도 열지 않으려면 비워 두세요.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'https://로 시작하고 $number를 한 번 포함하는 웹 주소를 입력하세요.';
  }

  @override
  String get desktopCallPageRinging => '벨이 울릴 때';

  @override
  String get desktopCallPageTitle => '수신 전화용 페이지';

  @override
  String get desktopClearSearch => '검색 지우기';

  @override
  String get desktopCloseToTray => '닫아도 계속 실행';

  @override
  String get desktopDock => '고정';

  @override
  String get desktopDockMainScreen => '주 화면';

  @override
  String desktopDockScreen(String number) {
    return '화면 $number';
  }

  @override
  String get desktopDockToEdge => '화면 가장자리에 고정';

  @override
  String get desktopDockWhere => 'NeoPBX를 어디에 고정할까요?';

  @override
  String get desktopDockWhereText => '이 화면의 양쪽에 다른 모니터가 있습니다. 화면과 가장자리를 선택하세요.';

  @override
  String get desktopEnrolAccountNote => '계속하기 전에 이 전화 시스템을 신뢰할 수 있는지 확인하세요. 이 컴퓨터는 코드를 만든 계정으로 로그인됩니다.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return '이 컴퓨터는 이미 이 전화 시스템에 $account(으)로 로그인되어 있습니다. 계속하면 그 로그인이 대체됩니다.';
  }

  @override
  String get desktopFaxBackgroundOff => 'NeoPBX를 열 때까지 인쇄물은 인쇄 대기열에서 기다립니다.';

  @override
  String get desktopFaxBackgroundSwitch => '무언가를 인쇄하면 NeoPBX 열기';

  @override
  String get desktopFaxNotSaved => '프린터 설정을 저장하지 못했습니다. 프린터를 다시 설정하세요.';

  @override
  String get desktopFaxPopupAdd => '페이지 추가';

  @override
  String get desktopFaxPopupAnother => '다른 인쇄물이 도착했습니다';

  @override
  String get desktopFaxPopupCancelled => '인쇄가 취소되었습니다.';

  @override
  String get desktopFaxPopupMore => '추가 옵션';

  @override
  String get desktopFaxPopupNotAllowed => '이 계정은 팩스를 보낼 수 없습니다. 아무것도 보내지 않았습니다.';

  @override
  String get desktopFaxPopupPrintout => '인쇄물';

  @override
  String get desktopFaxPopupReceiving => '인쇄물을 받는 중';

  @override
  String get desktopFaxPopupWaitingServer => '전화 시스템을 기다리는 중입니다.';

  @override
  String get desktopFaxPreviewReadyOff => '인쇄물이 약 1초 늦게 표시됩니다.';

  @override
  String get desktopFaxPreviewReadySwitch => '팩스 미리 보기 준비해 두기';

  @override
  String get desktopFaxPrintoutsLostOne => 'NeoPBX가 닫힐 때 인쇄물 1개가 사라졌습니다. 다시 인쇄하세요.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return 'NeoPBX가 닫힐 때 인쇄물 $count개가 사라졌습니다. 다시 인쇄하세요.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '인쇄물 1개 대기 중';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '인쇄물 $count개 대기 중';
  }

  @override
  String get desktopFaxQuitBack => '돌아가기';

  @override
  String get desktopFaxQuitDiscard => '종료 후 삭제';

  @override
  String get desktopFaxQuitUnknown => '대기 중인 인쇄물이 있을 수 있습니다. 돌아가서 프린터를 확인하거나 인쇄물을 버리고 종료하세요.';

  @override
  String get desktopFaxQuitWaitingOne => '인쇄물 1개가 대기 중이며 삭제됩니다.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '인쇄물 $count개가 대기 중이며 삭제됩니다.';
  }

  @override
  String get desktopFaxRefusedForeign => '다른 계정에서 보낸 인쇄를 삭제했습니다. NeoPBX Fax는 내 계정의 인쇄만 받습니다.';

  @override
  String get desktopFaxRefusedFull => '인쇄물을 받지 않았습니다. 기다리는 페이지가 너무 많습니다. 먼저 보내거나 취소하세요.';

  @override
  String get desktopFaxRemove => '프린터 제거';

  @override
  String get desktopFaxSettingsTitle => '팩스 프린터';

  @override
  String get desktopFaxSetup => '프린터 설정';

  @override
  String get desktopFaxStateBackgroundElevated => '백그라운드에서 인쇄하려면 관리자 권한 없이 NeoPBX를 다시 시작하세요.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name이 준비되었습니다.';
  }

  @override
  String get desktopFaxStateBusy => '프린터를 설정하는 중';

  @override
  String desktopFaxStateElsewhere(String host) {
    return '팩스 프린터가 $host에서 사용 중입니다.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name은(는) 이전처럼 작동합니다. 업데이트를 마치려면 관리자가 한 번 더 설정합니다.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      '이 컴퓨터의 다른 프린터가 이미 팩스 프린터의 이름을 쓰고 있습니다. 관리자가 그 프린터의 이름을 바꾸거나 제거한 다음 팩스 프린터를 설정합니다.';

  @override
  String get desktopFaxStateNeedsAdmin => '이 계정은 프린터를 추가할 수 없습니다. 관리자가 한 번 허용할 수 있습니다.';

  @override
  String get desktopFaxStateNoSpooler => '이 컴퓨터에는 인쇄 시스템이 없습니다. 팩스 프린터를 쓰려면 CUPS를 설치하세요.';

  @override
  String get desktopFaxStatePolicyOff => '관리자가 팩스 프린터를 껐습니다.';

  @override
  String get desktopFaxStatePortTaken => '다른 프로그램이 팩스 프린터의 포트를 사용하고 있습니다. 프린터를 설정해 빈 포트로 옮기세요.';

  @override
  String get desktopFaxStateProfileMismatch => '팩스 프린터가 NeoPBX가 데이터를 저장하는 폴더를 사용할 수 없습니다. 관리자에게 문의하세요.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name이 준비되었습니다. NeoPBX가 닫혀 있는 동안 인쇄물은 인쇄 대기열에서 기다립니다.';
  }

  @override
  String get desktopFaxStateSetUpAgain => '관리자가 팩스 프린터를 다시 설정해야 합니다.';

  @override
  String get desktopFaxStateSignedOut => '팩스를 보낼 수 있는 전화 시스템에 로그인하면 프린터가 나타납니다.';

  @override
  String desktopFaxStateStuck(String name) {
    return '이 계정으로는 $name 프린터를 제거할 수 없습니다. 관리자에게 이 컴퓨터의 프린터 설정에서 제거해 달라고 요청하세요.';
  }

  @override
  String get desktopFaxStorage => '팩스 프린터가 키 모음에 접근할 수 없습니다. 잠금을 해제하고 다시 시도하세요.';

  @override
  String get desktopFaxUnavailable => '팩스 프린터를 사용할 수 없습니다. 이 컴퓨터의 프린터를 확인한 후 다시 시도하세요.';

  @override
  String get desktopFaxUnreadable => '인쇄물을 읽을 수 없습니다. 다시 인쇄하세요.';

  @override
  String get desktopIncomingTitle => '수신 전화';

  @override
  String get desktopKeepInTray => '창을 닫아도 트레이에서 계속 실행';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => '스페이스';

  @override
  String get desktopLinkEmergency => '긴급 번호입니다. 전화하기 전에 확인하세요.';

  @override
  String desktopLinkFrom(String scheme) {
    return '$scheme 링크에서';
  }

  @override
  String get desktopLinkNoSystem => '먼저 전화 시스템을 추가한 다음 링크를 다시 여세요.';

  @override
  String get desktopLinkPrefill => '키패드에 입력';

  @override
  String get desktopLinkTitle => '전화 링크에서 발신';

  @override
  String get desktopLogNotPrivate => '이 폴더를 비공개로 만들 수 없어 NeoPBX가 로그를 기록하지 않습니다. 폴더를 삭제한 다음 NeoPBX를 다시 시작하세요.';

  @override
  String get desktopLogNotWritten => '이 폴더에 쓸 수 없어 NeoPBX가 로그를 기록하지 않습니다. 남은 디스크 공간을 확인한 다음 NeoPBX를 다시 시작하세요.';

  @override
  String get desktopMicText => '전화를 걸고 받으려면 NeoPBX에 마이크가 필요합니다. 컴퓨터 설정에서 NeoPBX의 마이크를 허용한 다음 돌아오세요.';

  @override
  String get desktopMoveBack => '이 컴퓨터로 다시 옮기기';

  @override
  String get desktopNameOnComputer => '이 컴퓨터에서의 이름';

  @override
  String get desktopNotifyPermissionOff => '컴퓨터 설정에서 알림이 꺼져 있습니다.';

  @override
  String get desktopOfflineTitle => '서버에 연결할 수 없습니다';

  @override
  String get desktopOpenLinks => 'NeoPBX로 전화 링크(tel:, callto:, sip:) 열기';

  @override
  String get desktopOpenLogFolder => '로그 폴더 열기';

  @override
  String get desktopOpenSystemSettings => '시스템 설정 열기';

  @override
  String get desktopPaperFailed => '이 컴퓨터의 프린터를 읽을 수 없습니다.';

  @override
  String desktopPaperRefused(String printers) {
    return '관리자가 $printers을(를) 제거했습니다. 다시 제공하려면 이 설정을 껐다가 켜세요.';
  }

  @override
  String get desktopPaperSwitch => '받은 팩스를 이 컴퓨터의 프린터로 인쇄';

  @override
  String get desktopPasskeyNone => '이 컴퓨터에서 이 전화 시스템의 패스키를 찾지 못했습니다.';

  @override
  String get desktopPhoneLinks => 'NeoPBX로 전화 링크 열기';

  @override
  String desktopPolicyClosed(String reason) {
    return '이 컴퓨터의 정책을 읽을 수 없습니다: $reason. 읽을 수 있을 때까지 팩스 프린터와 로그인 시 시작이 꺼진 상태로 유지됩니다.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return '이 컴퓨터의 정책을 읽을 수 없습니다: $reason. 마지막으로 정한 설정이 계속 적용됩니다.';
  }

  @override
  String get desktopPolicyNote => '관리자가 이 컴퓨터의 일부 설정을 지정했습니다.';

  @override
  String get desktopPolicyReasonJson => '파일이 올바른 JSON이 아닙니다';

  @override
  String get desktopPolicyReasonLink => '파일이 링크입니다';

  @override
  String get desktopPolicyReasonOther => '확인할 수 없습니다';

  @override
  String get desktopPolicyReasonOwner => '소유자가 관리자가 아닙니다';

  @override
  String get desktopPolicyReasonSize => '파일이 너무 큽니다';

  @override
  String get desktopPolicyReasonUnchecked => '이 컴퓨터에서 파일을 확인할 수 없습니다';

  @override
  String get desktopPolicyReasonWritable => '다른 계정이 파일이나 폴더를 변경할 수 있습니다';

  @override
  String desktopPolicyRefused(String reason) {
    return '정책 파일을 찾았지만 사용하지 않습니다: $reason.';
  }

  @override
  String get desktopPolicySet => '관리자가 설정함';

  @override
  String desktopPopupOn(String line) {
    return '$line(으)로';
  }

  @override
  String get desktopQuitHangupWaiting =>
      '통화 종료가 아직 서버에 전달되지 않아 상대방은 아직 연결되어 있을 수 있습니다. NeoPBX가 계속 실행되면 서버가 돌아오는 즉시 통화 종료를 보냅니다.';

  @override
  String get desktopRecoveryText => '이 컴퓨터를 더 이상 쓸 수 없을 때 각 코드로 한 번 로그인할 수 있습니다. 안전한 곳에 보관하세요. 지금만 볼 수 있습니다.';

  @override
  String get desktopRemoveFromComputer => '이 컴퓨터에서 제거';

  @override
  String get desktopRingDevice => '벨소리 출력';

  @override
  String get desktopRingDeviceGone => '연결되지 않음: 컴퓨터 출력으로 울립니다';

  @override
  String get desktopRingNeedsMicrophone => '헤드셋에서 벨이 울리려면 NeoPBX에 마이크 권한이 필요합니다.';

  @override
  String get desktopRingToneSystem => '기본값';

  @override
  String get desktopSameAsComputer => '컴퓨터와 동일';

  @override
  String get desktopSearchAccount => '계정 서버 주소';

  @override
  String get desktopSearchBrowser => 'URL CRM 웹사이트 브라우저 발신자';

  @override
  String get desktopSearchChat => '채팅 미리보기 개인 정보 알림';

  @override
  String get desktopSearchClipboard => '클립보드 붙여넣기 번호';

  @override
  String get desktopSearchDock => '화면 모니터 고정 위치';

  @override
  String get desktopSearchLogout => '로그아웃 연결 해제';

  @override
  String get desktopSearchPrinter => '프린터 인쇄 팩스 대기열';

  @override
  String get desktopSearchShortcut => '단축키 바로 가기 키 조합';

  @override
  String get desktopSearchSound => '벨소리 수신음 스피커 헤드셋 출력 오디오 장치';

  @override
  String get desktopSearchStartup => '자동 시작 실행 로그인';

  @override
  String get desktopSearchStatus => '상태 접속 가능 방해 금지';

  @override
  String get desktopSearchSupport => '지원 도움말 문제 해결 로그';

  @override
  String get desktopSearchTheme => '테마 색상 화면 야간 모드';

  @override
  String get desktopSearchTray => '트레이 백그라운드 창 닫기';

  @override
  String get desktopSessionsEndThisComputer => '이 컴퓨터를 이 전화 시스템에서 로그아웃합니다. 나중에 다시 로그인할 수 있습니다.';

  @override
  String get desktopSessionsThisComputer => '이 컴퓨터';

  @override
  String get desktopSettingsKeyboard => '키보드 단축키';

  @override
  String get desktopSettingsNoMatch => '검색과 일치하는 설정이 없습니다.';

  @override
  String get desktopSettingsSearch => '설정 검색';

  @override
  String get desktopSettingsSound => '소리';

  @override
  String get desktopSetupPasskey => '이 컴퓨터에서 패스키 사용';

  @override
  String get desktopShortcutCallSelection => '선택한 번호로 전화';

  @override
  String get desktopShortcutCopy => '아무 프로그램에서 번호를 복사하고 단축키를 누르세요.';

  @override
  String get desktopShortcutInvalid => '이 단축키는 쓸 수 없습니다. Ctrl, Alt, Shift 같은 보조 키와 키 하나를 함께 쓰세요. 예: Ctrl+Shift+D';

  @override
  String get desktopShortcutNone => '없음';

  @override
  String get desktopShortcutPress => '키를 누르세요. 없애려면 Backspace';

  @override
  String get desktopShortcutSelect => '아무 프로그램에서 번호를 선택하고 단축키를 누르세요.';

  @override
  String get desktopShortcutTaken => '다른 프로그램이 이 단축키를 쓰고 있습니다. 다른 것을 고르세요.';

  @override
  String get desktopShortcutWayland => '이 데스크톱은 다른 프로그램이 앞에 있는 동안 앱에 단축키를 주지 않습니다.';

  @override
  String get desktopShortcutsTitle => '키보드';

  @override
  String get desktopSignOutComputer => '이 컴퓨터에서 로그아웃';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return '다시 로그인할 때까지 이 컴퓨터에서 $name의 전화를 받지 않습니다.';
  }

  @override
  String get desktopSignOutSystem => '이 전화 시스템에서 로그아웃';

  @override
  String get desktopStartAtSignIn => '이 컴퓨터에 로그인하면 NeoPBX 시작';

  @override
  String get desktopStartTitle => '시작과 전화 링크';

  @override
  String get desktopStartup => '로그인 시 시작';

  @override
  String get desktopStripAskBeforeCall => '바에서 전화하기 전에 묻기';

  @override
  String desktopStripCallPerson(String name) {
    return '$name에게 전화할까요?';
  }

  @override
  String get desktopStripEdge => '화면 가장자리';

  @override
  String get desktopStripEdgeLeft => '왼쪽';

  @override
  String get desktopStripEdgeRight => '오른쪽';

  @override
  String get desktopStripFold => '접기';

  @override
  String get desktopStripMacCovers => 'macOS는 앱을 위해 화면 가장자리를 비워 두지 않으므로 다른 창이 NeoPBX 아래로 갈 수 있습니다.';

  @override
  String get desktopStripNoDock => '이 데스크톱은 앱이 화면 가장자리에 자리를 둘 수 없게 하므로 NeoPBX가 일반 창으로 열립니다.';

  @override
  String get desktopStripOpen => '열기';

  @override
  String get desktopStripSearch => '이름 또는 번호';

  @override
  String desktopTrayCall(String name) {
    return '$name에게 전화';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return '$system에서 전화 걸기';
  }

  @override
  String get desktopTrayInCall => '통화 중';

  @override
  String get desktopTrayKeepRunning => '계속 실행';

  @override
  String get desktopTrayQuit => '종료';

  @override
  String get desktopTrayReady => '전화 걸 준비 완료';

  @override
  String get desktopTrayRinging => '전화가 울리고 있습니다';

  @override
  String get desktopTraySettings => '설정…';

  @override
  String get desktopTrayShow => 'NeoPBX 보기';

  @override
  String get desktopUpdateBadSignature => '업데이트가 확인을 통과하지 못했습니다. 서명이 NeoPBX의 것이 아닙니다. 아무것도 설치되지 않았습니다.';

  @override
  String desktopUpdateByAdmin(String version) {
    return '버전 $version이(가) 나왔습니다. 이 컴퓨터에서는 관리자가 설치합니다.';
  }

  @override
  String get desktopUpdateByItself => 'NeoPBX를 사용하지 않을 때 업데이트 설치';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX가 업데이트를 확인할 수 없습니다. 나중에 다시 확인합니다.';

  @override
  String desktopUpdateFailed(String version) {
    return '버전 $version을(를) 설치하지 못했습니다. NeoPBX는 지금처럼 계속 실행됩니다.';
  }

  @override
  String get desktopUpdateFailedShort => '업데이트 실패';

  @override
  String desktopUpdateInstall(String version) {
    return '버전 $version 설치';
  }

  @override
  String get desktopUpdateInterrupted =>
      '이 컴퓨터에서 이전 소프트웨어 설치가 중단되었습니다. 업데이트를 설치하려면 먼저 관리자가 “sudo dpkg --configure -a”를 실행해야 합니다.';

  @override
  String get desktopUpdateLocked => '지금 다른 프로그램이 소프트웨어를 설치하고 있습니다. 나중에 업데이트를 다시 시도하세요.';

  @override
  String get desktopUpdateNoSpace => '이 컴퓨터에 업데이트를 위한 여유 공간이 부족합니다.';

  @override
  String get desktopUpdateNotWritable => 'NeoPBX가 자신의 폴더에서 스스로를 교체할 수 없습니다. 업데이트를 받으려면 AppImage를 변경할 수 있는 폴더로 옮기세요.';

  @override
  String get desktopUpdateOthersOpen => '이 컴퓨터에서 다른 사람이 NeoPBX를 열어 두었습니다. 그 사람이 닫은 후에 업데이트를 설치하세요.';

  @override
  String desktopUpdateReady(String version) {
    return '버전 $version이 준비되었습니다. 적용하려면 NeoPBX가 다시 시작됩니다.';
  }

  @override
  String get desktopUpdateRestart => '지금 다시 시작';

  @override
  String get desktopUpdateWaiting => '이 컴퓨터에서 이미 NeoPBX 업데이트가 진행 중입니다. 그곳에서 NeoPBX가 종료되면 설치됩니다.';

  @override
  String get desktopUpdateWaitsFax => '팩스가 아직 전화 시스템으로 전송 중입니다. 도착한 후 다시 시작하세요.';

  @override
  String get desktopVoicemailMicDenied => '인사말을 녹음하려면 NeoPBX에 마이크가 필요합니다. 컴퓨터 설정에서 NeoPBX의 마이크를 허용한 다음 다시 시도하세요.';

  @override
  String get desktopWindowMaximize => '최대화';

  @override
  String get desktopWindowMinimize => '최소화';

  @override
  String get desktopWindowRestore => '이전 크기로 복원';

  @override
  String dialCallAgain(String name, String number) {
    return '$name에게 다시 전화, $number';
  }

  @override
  String dialCallTarget(String name) {
    return '$name에게 전화';
  }

  @override
  String get dialErase => '마지막 글자 지우기';

  @override
  String dialExtension(String number) {
    return '내선 $number';
  }

  @override
  String dialFillsIn(String name) {
    return '전화, $name 입력';
  }

  @override
  String get dialHash => '우물 정자';

  @override
  String get dialNothingTyped => '입력한 내용 없음';

  @override
  String get dialPad => '다이얼 패드';

  @override
  String get dialPaste => '붙여넣기';

  @override
  String get dialPasteNotANumber => '전화번호가 포함되어 있지 않습니다.';

  @override
  String get dialPlaceholder => '이름이나 번호 입력';

  @override
  String get dialPlus => '더하기 기호 추가';

  @override
  String get dialSmartPasteCallCopied => '복사한 번호로 통화';

  @override
  String get dialSmartPasteLabel => '클립보드의 번호';

  @override
  String get dialStar => '별표';

  @override
  String get errorAddressBlocked => '사용자 주소에서 온 요청이 차단되었습니다.';

  @override
  String get errorCertificateAuthority => '이 기기가 이 주소의 인증서를 발급한 기관을 신뢰하지 않아 앱이 연결하지 않습니다.';

  @override
  String get errorCertificateExpired => '이 주소의 인증서가 만료되었거나 아직 유효하지 않아 앱이 연결하지 않습니다.';

  @override
  String get errorCertificateManaged => '조직에 자체 인증 기관이 있으면 관리자가 기기 관리에서 NeoPBX용으로 등록합니다.';

  @override
  String get errorCertificateName => '이 주소의 인증서는 다른 서버의 것이어서 앱이 연결하지 않습니다.';

  @override
  String get errorNetwork => '서버에 연결할 수 없습니다. 연결을 확인하고 다시 시도하세요.';

  @override
  String get errorNoPermission => '이 작업을 할 권한이 없습니다. 관리자에게 문의하세요.';

  @override
  String get errorRateLimited => '요청이 너무 많습니다. 잠시 기다린 후 다시 시도하세요.';

  @override
  String get errorServer => '서버에서 오류가 발생했습니다. 다시 시도하세요.';

  @override
  String get errorTryAgain => '다시 시도';

  @override
  String get faxActionFailed => '실패했습니다. 다시 시도하세요.';

  @override
  String get faxAllBoxes => '전체';

  @override
  String get faxAnswer => '팩스로 답장';

  @override
  String get faxApiNoExtension => '팩스를 보내려면 내선이 필요합니다.';

  @override
  String get faxApiNumberNotAllowed => '내 내선은 이 번호로 전화할 수 없으므로 팩스도 보낼 수 없습니다. 관리자에게 문의하세요.';

  @override
  String get faxApiNumberUnreachable => '이 번호에 닿는 회선이 없습니다. 번호를 확인하거나 관리자에게 문의하세요.';

  @override
  String get faxApiPagesBusy => '서버가 지금 많은 팩스 페이지를 그리고 있습니다. 몇 초 후에 다시 시도하세요.';

  @override
  String get faxApiRecipientEmergency => '팩스는 긴급 번호로 보내지 않습니다. 대신 그 번호로 전화하세요.';

  @override
  String get faxApiRecipientHelpLine => '팩스는 상담 전화로 보내지 않습니다. 대신 그 번호로 전화하세요.';

  @override
  String get faxApiRecipientInternal => '이 내선 번호는 팩스함이 아닙니다. 팩스 번호를 입력하세요.';

  @override
  String get faxApiRecipientOwnBox => '이 번호는 팩스함 자신의 번호입니다. 받는 사람의 팩스 번호를 입력하세요.';

  @override
  String get faxBack => '팩스로 돌아가기';

  @override
  String get faxCall => '전화';

  @override
  String faxCancelMessage(String name) {
    return '$name에게 팩스를 보내지 않습니다. 이미 보낸 페이지는 받는 사람에게 남습니다.';
  }

  @override
  String get faxCancelTitle => '이 팩스를 멈출까요?';

  @override
  String get faxCancelled => '팩스를 멈췄습니다.';

  @override
  String get faxCover => '표지';

  @override
  String get faxDelete => '삭제';

  @override
  String get faxDeleteAsk => '삭제…';

  @override
  String get faxDeleteMessage => '이 팩스함을 읽는 모든 사람에게서 팩스가 삭제됩니다.';

  @override
  String faxDeleteTitle(String name) {
    return '$name와(과)의 팩스를 삭제할까요?';
  }

  @override
  String get faxDeleted => '팩스를 삭제했습니다.';

  @override
  String get faxDocuments => '문서';

  @override
  String get faxDownloadPdf => 'PDF로 내려받기';

  @override
  String get faxErrorBarred => '이 내선은 해당 번호로 전화할 수 없습니다.';

  @override
  String get faxErrorBlocked => '번호가 차단되었습니다.';

  @override
  String get faxErrorBusy => '회선이 통화 중이었습니다.';

  @override
  String get faxErrorCallLimit => '보낸 사람 내선의 통화 한도에 도달했습니다.';

  @override
  String get faxErrorCancelled => '팩스가 취소되었습니다.';

  @override
  String get faxErrorDocumentError => '팩스 문서를 읽을 수 없었습니다.';

  @override
  String get faxErrorFailed => '팩스가 실패했습니다.';

  @override
  String get faxErrorFaxFailed => '팩스기가 팩스를 마치지 못했습니다.';

  @override
  String get faxErrorHungUp => '팩스 도중 상대방이 끊었습니다.';

  @override
  String get faxErrorIncomplete => '모든 페이지가 도착하지는 않았습니다.';

  @override
  String get faxErrorInterrupted => '팩스 도중 서버가 다시 시작되었습니다.';

  @override
  String faxErrorLineDropped(String page) {
    return '$page페이지에서 회선이 끊겼습니다.';
  }

  @override
  String get faxErrorMaybeSent => '이 팩스를 보내는 중에 서버가 다시 시작되어 받는 사람에게 이미 도착했을 수 있습니다. 다시 보내기 전에 받는 사람에게 확인하세요.';

  @override
  String get faxErrorNegotiationFailed => '팩스끼리 전송 방식을 맞추지 못했습니다.';

  @override
  String get faxErrorNoAnswer => '아무도 받지 않았습니다.';

  @override
  String get faxErrorNoExtension => '보낸 사람에게 내선이 없습니다.';

  @override
  String get faxErrorNoPages => '도착한 페이지가 없습니다.';

  @override
  String get faxErrorNoRoute => '이 번호에 해당하는 발신 규칙이 없습니다.';

  @override
  String get faxErrorNotAFax => '이 번호에서 팩스가 응답하지 않았습니다.';

  @override
  String get faxErrorRecipientInvalid => '이 번호로는 팩스를 보낼 수 없습니다.';

  @override
  String get faxErrorRefused => '이 번호로 거는 통화는 거부됩니다.';

  @override
  String get faxErrorSenderLeft => '보낸 사람이 더 이상 이 팩스함에서 보낼 수 없습니다.';

  @override
  String get faxErrorTimeout => '팩스가 너무 오래 걸렸습니다.';

  @override
  String get faxErrorTooLarge => '팩스가 너무 커서 보관할 수 없었습니다.';

  @override
  String get faxErrorTransmissionFailed => '페이지가 제대로 전송되지 않았습니다.';

  @override
  String get faxErrorTrunksFailed => '통화를 받을 수 있는 트렁크가 없었습니다.';

  @override
  String get faxErrorUnavailable => '번호에 연결할 수 없었습니다.';

  @override
  String get faxErrorUnknownNumber => '없는 번호입니다.';

  @override
  String faxFileDown(String name) {
    return '$name 아래로 이동';
  }

  @override
  String faxFileRemove(String name) {
    return '$name 빼기';
  }

  @override
  String faxFileUp(String name) {
    return '$name 위로';
  }

  @override
  String get faxFiles => '파일';

  @override
  String get faxForward => '메일로 전달…';

  @override
  String faxForwardDomains(String domains) {
    return '$domains의 주소만 가능합니다.';
  }

  @override
  String get faxForwardPlaceholder => 'name@example.com';

  @override
  String get faxForwardSend => '전달';

  @override
  String get faxForwardTitle => '메일로 전달';

  @override
  String get faxForwardTo => '받는 사람';

  @override
  String get faxForwardedOne => '팩스를 메일로 보냅니다.';

  @override
  String get faxFrom => '보내는 곳';

  @override
  String get faxLeftMinute => '약 1분 남음';

  @override
  String faxLeftMinutes(String count) {
    return '약 $count분 남음';
  }

  @override
  String get faxLeftSeconds => '몇 초 남음';

  @override
  String get faxLeftUnderMinute => '1분 미만 남음';

  @override
  String get faxLoadFailed => '팩스를 불러올 수 없습니다.';

  @override
  String get faxMarkUnread => '읽지 않음으로 표시';

  @override
  String faxMore(String name) {
    return '$name와(과)의 팩스 더 보기';
  }

  @override
  String get faxMyBox => '개인';

  @override
  String get faxNew => '새 팩스';

  @override
  String get faxNewTo => '이 번호로 새 팩스';

  @override
  String get faxNoBoxText => '관리자에게 팩스함을 요청하세요.';

  @override
  String get faxNoBoxTitle => '팩스함 없음';

  @override
  String get faxNoCamera => '이 기기에는 스캔할 카메라가 없습니다.';

  @override
  String get faxNoPictures => '이 서버는 페이지를 보여줄 수 없습니다. PDF를 내려받아 팩스를 읽으세요.';

  @override
  String get faxNone => '아직 팩스가 없습니다.';

  @override
  String get faxNoneFound => '일치하는 팩스가 없습니다.';

  @override
  String get faxNote => '표지 메모';

  @override
  String get faxNotePlaceholder => '받는 사람에게 남길 메모';

  @override
  String faxNotifyFailed(String name, String reason) {
    return '$name에게 팩스를 보내지 못했습니다. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return '$name에게 팩스를 보냈습니다.';
  }

  @override
  String faxPage(String page) {
    return '$page페이지';
  }

  @override
  String faxPageOf(String page, String pages) {
    return '$pages페이지 중 $page페이지';
  }

  @override
  String faxPagesOne(String count) {
    return '$count페이지';
  }

  @override
  String faxPagesOther(String count) {
    return '$count페이지';
  }

  @override
  String get faxPagesStrip => '페이지';

  @override
  String get faxPhotos => '사진';

  @override
  String get faxPreview => '받는 사람이 받는 페이지';

  @override
  String get faxPreviewEmpty => '문서나 표지를 추가하면 페이지가 보입니다.';

  @override
  String get faxPreviewLoading => '페이지 준비 중';

  @override
  String get faxPreviewTo => '팩스 번호나 이름을 입력해 시작하세요.';

  @override
  String get faxPrint => '인쇄';

  @override
  String get faxPrintAgain => '다시 인쇄';

  @override
  String faxPrintCancelled(String printer) {
    return '인쇄되지 않음: $printer이(가) 제거되었습니다.';
  }

  @override
  String get faxPrintElsewhere => '다른 프린터로 인쇄';

  @override
  String get faxPrintElsewhereNone => '준비된 다른 프린터가 없습니다.';

  @override
  String faxPrintFailed(String printer) {
    return '$printer에서 인쇄되지 않았습니다.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return '$printer에서 인쇄했습니다.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return '$printer에서 인쇄 중입니다.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return '$printer에서 이미 인쇄되었을 수 있습니다. 다시 인쇄하기 전에 확인하세요.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return '$printer 대기 중입니다.';
  }

  @override
  String get faxPrintoutsDiscard => '삭제';

  @override
  String get faxPrintoutsDiscardMessage => '이 컴퓨터에서 삭제됩니다. 보내려면 다시 인쇄하세요.';

  @override
  String get faxPrintoutsDiscardTitleOne => '대기 중인 인쇄물을 삭제할까요?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return '대기 중인 인쇄물 $count개를 삭제할까요?';
  }

  @override
  String get faxPrintoutsJoin => '이 팩스에 페이지 추가';

  @override
  String faxPrintoutsMoreOne(String count) {
    return '인쇄물 $count개가 더 대기 중입니다';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return '인쇄물 $count개가 더 대기 중입니다';
  }

  @override
  String get faxPrintoutsOpen => '열기';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$time부터 인쇄물 $count개가 대기 중입니다';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$time부터 인쇄물 $count개가 대기 중입니다';
  }

  @override
  String get faxProgressConnected => '연결됨';

  @override
  String get faxProgressDialling => '전화 거는 중';

  @override
  String faxProgressFailed(String reason) {
    return '보내지 못했습니다. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return '받지 못했습니다. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return '$page페이지 받는 중, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, $time에 다시 시도 ($attempts회 중 $attempt회)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return '$pages페이지 중 $page페이지 보내는 중, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return '$pages페이지 중 $page페이지 보내는 중';
  }

  @override
  String get faxProgressWaiting => '보내기 대기 중';

  @override
  String get faxReasonBusy => '통화 중';

  @override
  String get faxReasonCallLimit => '통화 한도 도달';

  @override
  String get faxReasonFailed => '실패';

  @override
  String get faxReasonFaxFailed => '팩스기끼리 통신하지 못했습니다';

  @override
  String get faxReasonHungUp => '상대방이 끊었습니다';

  @override
  String get faxReasonNoAnswer => '응답 없음';

  @override
  String get faxReasonTimeout => '너무 오래 걸렸습니다';

  @override
  String get faxReasonTrunksFailed => '빈 회선 없음';

  @override
  String get faxReasonUnavailable => '연결할 수 없음';

  @override
  String get faxReceived => '받음';

  @override
  String get faxRefuseCorrupt => '파일을 읽을 수 없습니다. 열어서 PDF로 다시 저장한 뒤 다시 추가하세요.';

  @override
  String get faxRefuseFailed => '팩스를 준비할 수 없습니다. 잠시 후 다시 시도하세요.';

  @override
  String get faxRefuseNoExtension => '팩스를 보내려면 내선이 필요합니다. 관리자에게 요청하세요.';

  @override
  String get faxRefuseNumber => '팩스 번호가 아닙니다. 확인하고 다시 입력하세요.';

  @override
  String get faxRefusePdf => '이 서버는 PDF를 읽지 못합니다. 페이지를 이미지로 추가하거나 관리자에게 poppler-utils 설치를 요청하세요.';

  @override
  String faxRefuseTooLarge(String size) {
    return '파일이 $size보다 큽니다. 일부를 빼거나 낮은 해상도로 스캔하세요.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return '팩스는 최대 $pages페이지입니다. 페이지를 빼거나 두 번에 나눠 보내세요.';
  }

  @override
  String get faxRefuseUnsupported => '이 파일은 PDF도 이미지도 아닙니다. PDF로 저장해 다시 추가하세요.';

  @override
  String get faxRetried => '팩스를 다시 보냅니다.';

  @override
  String get faxScan => '스캔';

  @override
  String get faxScanAgain => '다시 찍기';

  @override
  String get faxScanCrop => '모서리를 페이지 가장자리로 끌어 놓으세요.';

  @override
  String faxScanName(String page) {
    return '스캔 $page';
  }

  @override
  String get faxScanUse => '페이지 사용';

  @override
  String get faxSearch => '팩스 검색';

  @override
  String get faxSearchPlaceholder => '이름, 번호 또는 제목';

  @override
  String get faxSend => '팩스 보내기';

  @override
  String get faxSendAgain => '다시 보내기';

  @override
  String get faxSendNow => '보내기';

  @override
  String faxSendPagesOne(String count) {
    return '$count페이지 보내기';
  }

  @override
  String faxSendPagesOther(String count) {
    return '$count페이지 보내기';
  }

  @override
  String get faxSent => '보냄';

  @override
  String get faxShare => 'PDF 공유';

  @override
  String get faxStageDone => '완료';

  @override
  String get faxStatusCancelled => '취소됨';

  @override
  String get faxStop => '팩스 멈추기';

  @override
  String get faxSwitch => '음성 사서함 또는 팩스';

  @override
  String faxTabNew(String count) {
    return '음성 사서함과 팩스, 새 항목 $count개';
  }

  @override
  String get faxTo => '받는 사람';

  @override
  String get faxToChange => '다른 받는 사람 선택';

  @override
  String get faxToPlaceholder => '팩스 번호 또는 이름';

  @override
  String get faxUnknownNumber => '알 수 없는 번호';

  @override
  String get faxUnread => '읽지 않음';

  @override
  String forwardActiveAll(String number) {
    return '모든 통화가 $number(으)로 갑니다';
  }

  @override
  String forwardActiveBusy(String number) {
    return '통화 중일 때 통화가 $number(으)로 갑니다';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return '받지 않은 통화가 $number(으)로 갑니다';
  }

  @override
  String get forwardTurnOff => '끄기';

  @override
  String forwardingAllCallers(String when) {
    return '$when: 모든 발신자';
  }

  @override
  String get forwardingAllCallersShort => '모든 발신자';

  @override
  String get forwardingBoxUnknown => '볼 수 없는 음성 사서함';

  @override
  String get forwardingBusyNow => '통화 중';

  @override
  String get forwardingCallerPattern => '발신자';

  @override
  String get forwardingCallerPatternHint => '번호, 내선, anonymous, 또는 앞이나 끝에 *가 붙은 숫자. 비우면 모든 발신자입니다.';

  @override
  String forwardingCallersLine(String pattern) {
    return '발신자: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile => '그사이 착신 전환이 변경되었습니다. 이제 현재 상태가 표시됩니다. 변경을 다시 하세요.';

  @override
  String get forwardingChooseBox => '음성 사서함 선택';

  @override
  String get forwardingChooseExtension => '내선 선택';

  @override
  String get forwardingColDays => '요일';

  @override
  String get forwardingDaysEvery => '매일';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, $from~$to';
  }

  @override
  String get forwardingDaysWeekdays => '월요일~금요일';

  @override
  String get forwardingDaysWeekend => '주말';

  @override
  String get forwardingDid => '걸려 온 번호';

  @override
  String get forwardingDidHint => '이 번호로 온 전화만 해당합니다. 비우면 모든 전화입니다.';

  @override
  String forwardingDidLine(String number) {
    return '$number(으)로 온 전화';
  }

  @override
  String get forwardingDndNote =>
      '방해 금지는 어떤 기기도 울리지 않습니다. 전화는 아래 규칙이 정한 곳으로 가거나 끝납니다. 긴급 통화 후 한 시간 동안은 긴급 기관이 다시 전화할 수 있으므로 외부 전화가 울립니다.';

  @override
  String get forwardingDuration => '기간';

  @override
  String get forwardingDurationHint => '이 시간이 지나면 이전 상태로 돌아갑니다.';

  @override
  String get forwardingDurationNone => '직접 바꿀 때까지';

  @override
  String get forwardingExceptionAdd => '예외 추가';

  @override
  String get forwardingExceptionAddTitle => '예외 추가';

  @override
  String get forwardingExceptionDelete => '삭제';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return '$name 예외를 삭제할까요? 해당 전화는 다시 상태 규칙을 따릅니다.';
  }

  @override
  String get forwardingExceptionDeleteTitle => '예외 삭제';

  @override
  String get forwardingExceptionDeleted => '예외를 삭제했습니다.';

  @override
  String get forwardingExceptionDestination => '전화가 가는 곳';

  @override
  String get forwardingExceptionEdit => '편집';

  @override
  String get forwardingExceptionEditTitle => '예외 편집';

  @override
  String get forwardingExceptionName => '이름';

  @override
  String get forwardingExceptionNameHint => '다시 찾기 쉬운 이름. 예: 함부르크 사무소.';

  @override
  String get forwardingExceptionSave => '예외 저장';

  @override
  String get forwardingExceptionSaved => '예외를 저장했습니다.';

  @override
  String get forwardingExceptionUnnamed => '이름 없음';

  @override
  String get forwardingExceptionsEmpty => '예외가 없습니다. 모든 전화가 상태 규칙을 따릅니다.';

  @override
  String get forwardingExceptionsNote => '예외는 이 순서대로 상태 규칙보다 먼저 적용됩니다. 발신자, 번호, 시각이 처음으로 맞는 예외가 전화를 받습니다.';

  @override
  String get forwardingExceptionsTitle => '예외';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: 외부 발신자';
  }

  @override
  String get forwardingFollowHours => '근무 시간에 따라 상태 변경';

  @override
  String get forwardingFollowHoursHint => '직접 설정한 상태는 근무 시간이 다음에 바뀔 때까지 유지됩니다.';

  @override
  String get forwardingFrom => '시작';

  @override
  String get forwardingHoursInvalid => '두 시각을 모두 입력하거나 둘 다 비우고, 서로 다른 시각으로 하세요.';

  @override
  String get forwardingHoursNote => '요일을 고르지 않으면 매일, 시각이 없으면 하루 종일입니다. 시각은 부서의 시간대 기준입니다.';

  @override
  String get forwardingHoursTitle => '요일과 시각';

  @override
  String get forwardingIgnoreRingGroups => '링 그룹으로 온 전화에서 나를 빼기';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: 이 전화 시스템의 발신자';
  }

  @override
  String get forwardingLoadFailed => '불러오지 못했습니다.';

  @override
  String get forwardingMessage => '메시지';

  @override
  String get forwardingMessageHint => '다른 사람에게 상태 옆에 보입니다. 예: 오후 2시에 복귀.';

  @override
  String get forwardingMobileConfirm => '휴대폰에서 1을 눌러 전화 받기';

  @override
  String get forwardingMobileConfirmHint => '휴대폰에 신호음이 들리고 1을 누르면 연결됩니다. 휴대폰 음성 사서함이 받으면 받지 않은 전화로 칩니다.';

  @override
  String get forwardingMobileNumber => '휴대폰 번호';

  @override
  String get forwardingMobileNumberHint => '내 휴대폰이 거는 번호입니다. 직접 건 전화처럼 내 발신 제한에 따라 나갑니다.';

  @override
  String get forwardingMobileTitle => '내 휴대폰';

  @override
  String get forwardingMultipleCalls => '통화 중에도 다른 전화 받기';

  @override
  String get forwardingMultipleCallsHint => '끔: 통화 중에 온 새 전화는 통화 중 규칙을 따릅니다.';

  @override
  String get forwardingNameCustom1 => '첫 번째 사용자 상태 이름';

  @override
  String get forwardingNameCustom2 => '두 번째 사용자 상태 이름';

  @override
  String get forwardingNamesNote => '두 사용자 상태에 붙일 이름입니다. 비우면 전화 시스템의 이름을 씁니다.';

  @override
  String get forwardingNamesTitle => '상태 이름';

  @override
  String get forwardingNoExtension => '계정에 내선이 없어서 상태와 착신 전환도 없습니다. 관리자에게 내선을 요청하세요.';

  @override
  String get forwardingOfficeHoursTitle => '근무 시간';

  @override
  String get forwardingPickPlace => '대상 선택';

  @override
  String get forwardingPush => '걸려 오는 전화를 앱에 알리기';

  @override
  String get forwardingQueues => '대기열';

  @override
  String get forwardingQueuesHint => '이 상태가 대기열 로그인에 하는 일. 로그아웃은 대기열에서 빼고, 로그아웃하지 않는 상태를 고르면 다시 로그인합니다.';

  @override
  String get forwardingQueuesKeep => '그대로 두기';

  @override
  String get forwardingQueuesLogIn => '내 대기열에 로그인';

  @override
  String get forwardingQueuesLogOut => '내 대기열에서 로그아웃';

  @override
  String get forwardingRebound => '그쪽에서 아무도 받지 않으면 여기로 다시 울리기';

  @override
  String get forwardingRingDevices => '내 기기 울리기';

  @override
  String get forwardingRingDevicesHint => '끄면 모든 전화가 바로 응답 없음 규칙으로 갑니다.';

  @override
  String get forwardingRingMobile => '내 휴대폰도 동시에 울리기';

  @override
  String get forwardingRingMobileHint => '아래에 휴대폰 번호가 필요합니다.';

  @override
  String get forwardingRingSeconds => '벨 시간(초)';

  @override
  String get forwardingRingSecondsHint => '받지 않은 전화로 치기 전에 기기가 울리는 시간입니다. 0이면 내선의 벨 시간을 씁니다.';

  @override
  String get forwardingRingSecondsInvalid => '벨 시간은 0 또는 5~600초입니다.';

  @override
  String get forwardingRulesNote => '상태를 고르고 그 전화가 갈 곳을 정하세요. 이 전화 시스템의 발신자와 외부 발신자를 다른 곳으로 보낼 수 있습니다.';

  @override
  String get forwardingRulesTitle => '상태별 착신 전환';

  @override
  String get forwardingSameForAll => '모든 발신자에게 같게';

  @override
  String get forwardingSave => '착신 전환 저장';

  @override
  String get forwardingSaveFailed => '착신 전환을 저장하지 못했습니다.';

  @override
  String get forwardingSaved => '착신 전환을 저장했습니다.';

  @override
  String get forwardingSendTo => '전화를 보낼 곳';

  @override
  String get forwardingSkipHolidays => '공휴일 제외';

  @override
  String get forwardingStatusCustom1 => '점심시간';

  @override
  String get forwardingStatusCustom2 => '출장';

  @override
  String get forwardingTargetBusy => '통화 중 신호음';

  @override
  String get forwardingTargetCallFlow => '콜 플로';

  @override
  String get forwardingTargetExtension => '다른 내선';

  @override
  String get forwardingTargetExternal => '외부 번호';

  @override
  String get forwardingTargetFax => '팩스함';

  @override
  String forwardingTargetIncomplete(String status) {
    return '$status 규칙 하나에 내선이나 번호가 없습니다.';
  }

  @override
  String get forwardingTargetMenu => '메뉴';

  @override
  String get forwardingTargetMissing => '내선을 고르거나 번호를 입력하세요.';

  @override
  String get forwardingTargetMyMobile => '내 휴대폰';

  @override
  String get forwardingTargetNone => '보내지 않고 통화 종료';

  @override
  String get forwardingTargetQueue => '대기열';

  @override
  String get forwardingTargetRingGroup => '링 그룹';

  @override
  String get forwardingTargetUnknown => '볼 수 없는 대상';

  @override
  String get forwardingTargetVoicemail => '음성 사서함';

  @override
  String get forwardingTo => '종료';

  @override
  String forwardingUntilLine(String at, String status) {
    return '$at까지, 그 뒤 $status';
  }

  @override
  String get forwardingWhenBreak => '휴식 시간 동안';

  @override
  String get forwardingWhenBusy => '통화 중일 때';

  @override
  String get forwardingWhenBusyHint => '더 이상 전화를 받지 않거나 전화를 거절했을 때.';

  @override
  String get forwardingWhenClosed => '영업시간 외';

  @override
  String get forwardingWhenHoliday => '공휴일에';

  @override
  String get forwardingWhenNoAnswer => '아무도 받지 않을 때';

  @override
  String get forwardingWhenNoAnswerHint => '벨 시간이 지난 뒤, 또는 울리는 기기가 없으면 바로.';

  @override
  String get forwardingWhenOpen => '영업시간 중';

  @override
  String get forwardingWhenTimes => '요일과 시간 지정';

  @override
  String get forwardingWhenUnregistered => '온라인인 기기가 없을 때';

  @override
  String get forwardingWhenUnregisteredHint => '전화기, 앱, 웹 전화 중 어느 것도 로그인하지 않았을 때.';

  @override
  String get hold => '보류';

  @override
  String get keypad => '키패드';

  @override
  String get knockAdmit => '입장 허락';

  @override
  String knockCount(String count) {
    return '대기 중: $count';
  }

  @override
  String get knockDeny => '거부';

  @override
  String get knockFailed => '잘 되지 않았습니다. 다시 시도하세요.';

  @override
  String get knockJoin => '참가';

  @override
  String knockMore(String count) {
    return '$count명 더 대기 중';
  }

  @override
  String get knockNone => '지금 기다리는 사람이 없습니다';

  @override
  String get knockNotice => '회의를 기다리는 사람이 있습니다';

  @override
  String get knockPersonal => '개인 회의실';

  @override
  String get knockTitle => '내 회의를 기다리는 사람';

  @override
  String get microphone => '마이크';

  @override
  String get mute => '음소거';

  @override
  String get password => '비밀번호';

  @override
  String get phoneDeviceDisabled => '이 기기의 통화가 꺼져 있습니다. 관리자에게 켜 달라고 요청하세요.';

  @override
  String get phoneDeviceRemoved => '이 기기가 제거되었습니다. 여기서 전화를 걸고 받으려면 다시 연결하세요.';

  @override
  String get phoneNoCalls => '지금은 이 기기에서 통화할 수 없습니다.';

  @override
  String get phoneReplaced => '전화가 이 앱의 다른 사본에서 열렸습니다.';

  @override
  String get phoneServerRefused => '서버가 이 기기를 받아들이지 않았습니다.';

  @override
  String get phoneSetupCopy => '링크 복사';

  @override
  String get phoneSetupExpired => '설정 링크가 만료되었습니다.';

  @override
  String get phoneSetupHide => '숨기기';

  @override
  String get phoneSetupLink => '전화 앱 설정 링크';

  @override
  String get phoneSetupQr => '전화 앱 설정용 QR 코드';

  @override
  String get phoneSetupReplace => '교체';

  @override
  String get phoneSetupScan => 'NeoPBX 앱에서 이 코드를 스캔하세요. 링크는 한 번만 사용할 수 있으며 5분 후에 만료됩니다.';

  @override
  String get phoneSetupShow => 'QR 코드 표시';

  @override
  String get phoneSetupTitle => '전화 앱 설정';

  @override
  String get phoneSignInUnreadable => '앱이 저장된 로그인을 읽을 수 없습니다. 키링의 잠금을 해제하거나 다시 로그인하세요.';

  @override
  String get pushCheckBattery => 'NeoPBX가 백그라운드에 있을 때 배터리 절약 기능 때문에 통화 벨이 울리지 않을 수 있습니다.';

  @override
  String get pushCheckDoNotDisturb => '방해 금지 모드가 통화를 막고 있습니다. 벨소리를 들으려면 모든 사람의 전화를 허용하세요.';

  @override
  String get pushCheckFullScreen => '전화가 잠겨 있을 때 통화가 전체 화면으로 표시될 수 없습니다.';

  @override
  String get pushCheckMicrophone => 'NeoPBX의 마이크가 꺼져 있습니다. 상대방이 내 목소리를 들을 수 없습니다.';

  @override
  String get pushCheckNotifications => 'NeoPBX의 알림이 꺼져 있습니다. 앱이 닫혀 있으면 통화가 표시되지 않을 수 있습니다.';

  @override
  String get pushChecksOk => '이 전화에는 통화 벨소리를 막는 설정이 없습니다.';

  @override
  String get pushChecksText => 'NeoPBX가 닫혀 있을 때도 이 전화로 통화가 오는지 확인하세요.';

  @override
  String get pushChecksTitle => '앱이 닫혀 있을 때의 통화';

  @override
  String get pushEndedOffline => '이 전화가 오프라인인 동안 통화가 끝났습니다.';

  @override
  String get pushNewFax => '새 팩스';

  @override
  String get pushNewVoicemail => '새 음성 메시지';

  @override
  String get pushOnlyWhileOpen => '이 빌드에는 푸시 서비스가 없어 NeoPBX가 열려 있을 때만 전화가 옵니다.';

  @override
  String get pushProvisionalCaller => 'NeoPBX 전화';

  @override
  String get pushTestButton => '이 전화로 테스트 통화 보내기';

  @override
  String get pushTestCallName => 'NeoPBX 테스트 통화';

  @override
  String get pushTestLost => '테스트 통화가 전화 시스템에서 나갔지만 이 전화에 도착하지 않았습니다. 위 항목을 확인하세요.';

  @override
  String get pushTestRang => '이 전화에서 테스트 통화가 울렸습니다.';

  @override
  String get pushTestRefused => '푸시 서비스가 테스트 통화를 거부했습니다. 관리자에게 푸시 릴레이 확인을 요청하세요.';

  @override
  String get pushTestSent => '지금 앱을 닫거나 전화를 잠그세요. 10초 후에 테스트 통화가 울립니다.';

  @override
  String get pushTestUnknown => '전화 시스템이 테스트 통화가 어떻게 되었는지 알려 줄 수 없습니다.';

  @override
  String get pushTestWaiting => '테스트 통화가 가는 중입니다.';

  @override
  String get queuesActionFailed => '실패했습니다. 다시 시도하세요.';

  @override
  String get queuesEndBreak => '휴식 끝내기';

  @override
  String get queuesLogInAll => '모두 로그인';

  @override
  String get queuesLogOutAll => '모두 로그아웃';

  @override
  String get queuesLoggedIn => '로그인됨';

  @override
  String queuesLoggedInTo(String name) {
    return '$name에 로그인됨';
  }

  @override
  String get queuesMineFailed => '내 대기열을 불러오지 못했습니다.';

  @override
  String get queuesOnBreakSince => '휴식 시작';

  @override
  String get queuesStateAvailable => '여유';

  @override
  String get queuesStateBusy => '통화 중';

  @override
  String get queuesStateLoggedOut => '로그아웃됨';

  @override
  String get queuesStateOnBreak => '휴식 중';

  @override
  String get queuesStateRinging => '울리는 중';

  @override
  String get queuesStateWrapUp => '후처리 중';

  @override
  String get queuesTakeBreak => '휴식하기';

  @override
  String get queuesTitle => '내 대기열';

  @override
  String get readOnlyPage => '이 페이지를 볼 수는 있지만 변경할 수는 없습니다.';

  @override
  String get recentAddContact => '연락처에 추가';

  @override
  String get recentAll => '전체';

  @override
  String get recentCallBack => '다시 걸기';

  @override
  String get recentContactsDenied => '이 번호를 저장하려면 휴대전화 설정에서 연락처 접근을 허용하세요.';

  @override
  String get recentCopyNumber => '번호 복사';

  @override
  String get recentDetailFailed => '통화 세부 정보를 불러오지 못했습니다.';

  @override
  String get recentEarpiece => '수화기';

  @override
  String get recentElsewhere => '다른 사람이 받음';

  @override
  String get recentEmptyIncoming => '수신 통화가 없습니다.';

  @override
  String get recentEmptyMissed => '부재중 통화가 없습니다.';

  @override
  String get recentEmptyOutgoing => '발신 통화가 없습니다.';

  @override
  String get recentEmptyText => '어느 기기에서든 걸고 받은 통화가 여기에 표시됩니다.';

  @override
  String get recentEmptyTitle => '아직 통화가 없습니다';

  @override
  String get recentFactCall => '통화';

  @override
  String get recentFactDevice => '기기';

  @override
  String get recentFactLength => '길이';

  @override
  String get recentFactLine => '회선';

  @override
  String get recentFactQuality => '품질';

  @override
  String get recentFactQueue => '대기열';

  @override
  String get recentFactWhen => '일시';

  @override
  String get recentHelpLine => '상담 전화';

  @override
  String get recentHiddenNumber => '발신자 번호 숨김';

  @override
  String get recentIncoming => '수신';

  @override
  String get recentLoadFailed => '통화를 불러올 수 없습니다.';

  @override
  String get recentLoadMore => '더 불러오기';

  @override
  String get recentMissed => '부재중';

  @override
  String get recentMissedAsFax => '부재중 전화, 팩스기 소리였습니다';

  @override
  String get recentNoExtension => '계정에 아직 내선 번호가 없습니다.';

  @override
  String get recentOpenDialPad => '다이얼 패드 열기';

  @override
  String get recentOutgoing => '발신';

  @override
  String get recentPause => '일시정지';

  @override
  String get recentPlay => '재생';

  @override
  String get recentPlayerFailed => '오디오를 재생할 수 없습니다.';

  @override
  String get recentPosition => '재생 위치';

  @override
  String get recentRecordingForbidden => '이 서버에서는 녹음을 들을 수 없습니다.';

  @override
  String get recentRecordingProcessing => '녹음을 준비하고 있습니다.';

  @override
  String get recentRecordingTitle => '녹음';

  @override
  String get recentSavedContact => '연락처에 저장됨';

  @override
  String recentSpeakerChannel(String channel) {
    return '화자 $channel';
  }

  @override
  String get recentSummaryTitle => '요약';

  @override
  String get recentTranscribe => '전사';

  @override
  String get recentTranscriptLoadFailed => '전사를 불러오지 못했습니다.';

  @override
  String get recentTranscriptNone => '전사가 없습니다.';

  @override
  String get recentTranscriptPending => '전사를 만드는 중입니다.';

  @override
  String get recentTranscriptSilent => '아무도 말하지 않았습니다.';

  @override
  String get recentTranscriptTitle => '전사';

  @override
  String get record => '녹음';

  @override
  String get recordingsActionFailed => '실패했습니다. 다시 시도하세요.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from → $to';
  }

  @override
  String get recordingsDelete => '삭제';

  @override
  String get recordingsDeleteConfirm => '녹음이 서버와 보관함에서 삭제됩니다. 되돌릴 수 없습니다.';

  @override
  String get recordingsDeleteTitle => '이 녹음을 삭제할까요?';

  @override
  String get recordingsEmpty => '아직 녹음된 통화가 없습니다.';

  @override
  String get recordingsLoadFailed => '녹음을 불러올 수 없습니다.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: 녹음되지 않음';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: $from부터 녹음되지 않음';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: $from부터 $to까지 녹음되지 않음';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: $to까지 녹음되지 않음';
  }

  @override
  String get recordingsNotPlayable => '이 녹음에는 재생할 파일이 없습니다.';

  @override
  String get recordingsTitle => '녹음';

  @override
  String get recoveryCode => '복구 코드';

  @override
  String get refresh => '새로고침';

  @override
  String get retry => '다시 시도';

  @override
  String get save => '저장';

  @override
  String get sessionsAppHeading => '앱 세션';

  @override
  String get sessionsBrowserHeading => '브라우저 세션';

  @override
  String get sessionsBrowserWebOnly => '브라우저 세션은 웹 콘솔에서만 보고 종료할 수 있습니다.';

  @override
  String get sessionsEmpty => '세션이 없습니다.';

  @override
  String get sessionsEnd => '종료';

  @override
  String get sessionsEndFailed => '세션을 종료하지 못했습니다.';

  @override
  String get sessionsEndThisPhone => '이 휴대폰이 이 전화 시스템에서 로그아웃됩니다. 나중에 다시 로그인할 수 있습니다.';

  @override
  String sessionsLastSeen(String time) {
    return '마지막 활동: $time';
  }

  @override
  String get sessionsLoadFailed => '세션을 불러오지 못했습니다.';

  @override
  String get sessionsOwnNote => '지금 계정이 로그인되어 있는 곳.';

  @override
  String get sessionsSignOutEverywhere => '모든 곳에서 로그아웃…';

  @override
  String get sessionsSignOutEverywhereConfirm => '이 세션을 포함해 계정의 모든 세션이 끝납니다. 그 후 다시 로그인합니다.';

  @override
  String sessionsStartedAt(String date) {
    return '$date에 로그인';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return '$date에 $ip에서 로그인';
  }

  @override
  String get sessionsTitle => '세션';

  @override
  String get sessionsUnknownDevice => '알 수 없는 브라우저';

  @override
  String get settingsAbout => '정보';

  @override
  String get settingsAllowNotifications => '알림 허용';

  @override
  String get settingsAppLock => '앱 잠금';

  @override
  String get settingsAppLock15m => '15분';

  @override
  String get settingsAppLock1m => '1분';

  @override
  String get settingsAppLock30m => '30분';

  @override
  String get settingsAppLock5m => '5분';

  @override
  String get settingsAppLockAfter => '잠금 대기 시간';

  @override
  String get settingsAppLockHint => '지문, 얼굴 인식 또는 휴대폰 화면 잠금으로 앱 열기를 잠그고 앱 전환기에서 내용을 숨깁니다. 수신 전화와 알림은 계속 표시됩니다.';

  @override
  String get settingsAppLockImmediately => '즉시';

  @override
  String get settingsAppLockUnavailable => '먼저 휴대폰 설정에서 지문, 얼굴 인식 또는 화면 잠금을 설정하세요.';

  @override
  String get settingsAppLockedReason => 'NeoPBX 잠금 해제';

  @override
  String get settingsAppLockedTitle => 'NeoPBX가 잠겨 있습니다';

  @override
  String get settingsAppUnlock => '잠금 해제';

  @override
  String get settingsAppearance => '모양';

  @override
  String get settingsCallWaiting => '통화 대기';

  @override
  String get settingsCalls => '통화';

  @override
  String get settingsClose => '설정 닫기';

  @override
  String get settingsDefaultRoute => '기본 오디오 경로';

  @override
  String get settingsDeviceOffline => '오프라인';

  @override
  String get settingsDeviceOnline => '온라인';

  @override
  String get settingsDevicesEmpty => '등록된 기기가 없습니다.';

  @override
  String get settingsDevicesHeading => '등록된 기기';

  @override
  String get settingsDevicesNoPermission => '관리자만 이 전화 시스템의 기기 목록을 볼 수 있습니다.';

  @override
  String get settingsDiagnostics => '진단 정보 저장';

  @override
  String get settingsDiagnosticsFailed => '진단 파일을 저장할 수 없습니다.';

  @override
  String get settingsDiagnosticsHint => '토큰, 전화번호, 이름 없이 파일을 작성합니다.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return '진단 정보를 $path에 저장했습니다.';
  }

  @override
  String get settingsDiagnosticsSend => '통화에 문제가 있었다면 바로 이것을 저장하고 전화 시스템 관리자에게 파일을 보내세요.';

  @override
  String get settingsForwarding => '착신 전환';

  @override
  String get settingsForwardingTitle => '상태 및 착신 전환';

  @override
  String get settingsGallery => '구성 요소 갤러리';

  @override
  String get settingsInputLevel => '입력 레벨';

  @override
  String get settingsLanguage => '언어';

  @override
  String get settingsLicences => '라이선스';

  @override
  String get settingsLicencesNotices => '서드파티 고지';

  @override
  String get settingsLicencesPackages => '패키지';

  @override
  String get settingsMoveDown => '아래로 이동';

  @override
  String get settingsMoveUp => '위로 이동';

  @override
  String get settingsNoiseDefault => '기본으로 소음 억제 사용';

  @override
  String get settingsNotifications => '알림';

  @override
  String get settingsNotifyCalls => '수신 전화';

  @override
  String get settingsNotifyFax => '팩스';

  @override
  String get settingsNotifyHidePreview => '보낸 사람과 메시지 내용 숨기기';

  @override
  String get settingsNotifyHidePreviewHint => '빠른 답장 없이 NeoPBX와 새 메시지만 표시합니다.';

  @override
  String get settingsNotifyMeetings => '회의';

  @override
  String get settingsNotifyMessages => '메시지';

  @override
  String get settingsNotifyMissed => '부재중 전화';

  @override
  String get settingsNotifyOngoing => '진행 중인 통화';

  @override
  String get settingsNotifyPermissionOff => '휴대폰 설정에서 알림이 꺼져 있습니다.';

  @override
  String get settingsNotifyVoicemail => '음성 사서함';

  @override
  String get settingsOpenPhoneSettings => '휴대폰 설정 열기';

  @override
  String get settingsPermissionDefault => '아직 묻지 않음';

  @override
  String get settingsPermissionDenied => '차단됨';

  @override
  String get settingsPermissionGranted => '허용됨';

  @override
  String get settingsPhoneCallList => '휴대폰 기본 통화 기록에 통화 표시';

  @override
  String get settingsPhoneSystemActive => '다이얼 패드 발신 시스템';

  @override
  String get settingsPhoneSystemName => '이 기기에서의 이름';

  @override
  String get settingsPhoneSystemRename => '이름 바꾸기';

  @override
  String get settingsPhoneSystemRenameTitle => '전화 시스템 이름 바꾸기';

  @override
  String get settingsPlayTone => '벨소리 재생';

  @override
  String get settingsRemove => '이 전화에서 제거';

  @override
  String get settingsRemoveEmergency => '긴급 전화가 진행 중입니다. 먼저 통화를 종료하세요.';

  @override
  String get settingsRemoveText => '앱이 로그아웃하고 이 전화 시스템을 잊습니다. 나중에 다시 추가할 수 있습니다.';

  @override
  String settingsRemoveTitle(String name) {
    return '$name을(를) 제거할까요?';
  }

  @override
  String get settingsRingTone => '벨소리';

  @override
  String get settingsRingToneSystem => '휴대폰 기본값';

  @override
  String get settingsRouteBluetooth => '블루투스 또는 헤드셋';

  @override
  String get settingsRouteEarpiece => '수화기';

  @override
  String get settingsRouteSpeaker => '스피커';

  @override
  String get settingsRunSetup => '초기 설정 다시 실행';

  @override
  String get settingsSameAsPhone => '전화와 동일';

  @override
  String get settingsSecurity => '보안';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: 서버 $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: 버전 확인 불가';
  }

  @override
  String get settingsSessionsAndDevices => '세션 및 기기';

  @override
  String get settingsSessionsThisPhone => '이 휴대폰';

  @override
  String get settingsSignInAgain => '다시 로그인';

  @override
  String get settingsSignOutAfterCall => '통화가 끝나면 로그아웃합니다.';

  @override
  String get settingsSignOutNotDeleted => '로그아웃했습니다. 저장된 로그인 정보를 아직 이 기기에서 삭제하지 못했습니다. NeoPBX가 다시 시도합니다.';

  @override
  String get settingsSignOutPhone => '이 기기에서 로그아웃';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return '다시 로그인할 때까지 이 휴대폰에서 $name의 전화를 받을 수 없습니다.';
  }

  @override
  String get settingsSmartPaste => '스마트 붙여넣기';

  @override
  String get settingsSmartPasteHint => '클립보드에 전화번호가 있을 때 통화 또는 붙여넣기를 제안합니다.';

  @override
  String get settingsStaySignedIn => '로그인 유지';

  @override
  String get settingsStopTest => '중지';

  @override
  String get settingsTestMic => '마이크 테스트';

  @override
  String get settingsTestSpeaker => '테스트 음 재생';

  @override
  String get settingsTitle => '설정';

  @override
  String get settingsToneBright => '밝게';

  @override
  String get settingsToneChord => '화음';

  @override
  String get settingsToneClassic => '클래식';

  @override
  String get settingsToneSoft => '부드럽게';

  @override
  String settingsVersion(String version) {
    return '버전 $version';
  }

  @override
  String get settingsVibration => '진동';

  @override
  String get setupAudioText => '무언가 말해 보세요. 마이크에 소리가 들어오면 막대가 움직입니다.';

  @override
  String get setupAudioTitle => '오디오 테스트';

  @override
  String get setupMicAllow => '마이크 허용';

  @override
  String get setupMicAllowed => '마이크가 허용되었습니다.';

  @override
  String get setupMicText => 'NeoPBX는 전화를 걸고 받기 위해 마이크가 필요합니다. 오디오는 통화 중에만 전송됩니다.';

  @override
  String get setupNotificationsAllowed => '알림이 허용되었습니다.';

  @override
  String get setupNotificationsText => 'NeoPBX는 수신 전화, 메시지 및 음성 사서함을 알리기 위해 알림을 사용합니다.';

  @override
  String get setupPlayTestSound => '테스트 소리 재생';

  @override
  String get setupSkip => '건너뛰기';

  @override
  String get setupStart => '시작';

  @override
  String setupStep(String current, String total) {
    return '$total단계 중 $current단계';
  }

  @override
  String get setupSystemText => '다이얼 패드 통화는 이 전화 시스템을 통해 발신됩니다. 나중에 설정에서 다른 시스템을 추가할 수 있습니다.';

  @override
  String get setupSystemTitle => '전화 시스템 선택';

  @override
  String get signIn => '로그인';

  @override
  String get signInAddressNotAllowed => '현재 주소에서는 이 전화 시스템에 연결할 수 없습니다.';

  @override
  String get signInCode => '코드';

  @override
  String get signInCodeText => '인증 앱을 열고 이 전화 시스템에 표시되는 여섯 자리를 입력하세요.';

  @override
  String get signInCodeTitle => '코드 입력';

  @override
  String get signInEnrolAccountNote => '계속하기 전에 이 전화 시스템을 신뢰할 수 있는지 확인하세요. 코드를 만든 계정으로 이 휴대폰에 로그인합니다.';

  @override
  String get signInEnrolCameraDenied => 'QR 코드를 스캔하려면 휴대폰 설정에서 카메라 접근을 허용하거나 대신 설정 파일을 가져오세요.';

  @override
  String get signInEnrolCameraUnavailable => '이 기기에서는 카메라를 사용할 수 없습니다. 대신 설정 파일을 가져오세요.';

  @override
  String get signInEnrolConfirm => '이 전화 시스템에 로그인';

  @override
  String get signInEnrolExpired => '이 설정 코드는 만료되었거나 이미 사용되었습니다. 웹 콘솔에서 새 코드를 만든 뒤 다시 시도하세요.';

  @override
  String get signInEnrolInvalid => '해당 설정 코드 또는 파일이 올바르지 않습니다.';

  @override
  String signInEnrolReplaceNote(String account) {
    return '이 휴대폰에는 이미 이 전화 시스템의 $account 계정이 있습니다. 계속하면 해당 로그인을 대체합니다.';
  }

  @override
  String signInEnrolServer(String host) {
    return '전화 시스템: $host';
  }

  @override
  String get signInEnrolTitle => '설정 확인';

  @override
  String get signInErrorUnknown => '문제가 발생했습니다. 다시 시도하세요.';

  @override
  String get signInImportFile => '설정 파일 가져오기';

  @override
  String signInInviteAccount(String name, String username) {
    return '계정: $name ($username)';
  }

  @override
  String get signInInviteInvalid => '이 코드는 사용할 수 없습니다. 코드를 준 사람에게 새 코드를 요청하세요.';

  @override
  String get signInInviteNeedsBrowser =>
      '이 전화 시스템은 이 앱에서 설정할 수 없는 두 번째 인증 수단을 요구합니다. 브라우저에서 링크를 열어 비밀번호를 정한 다음 여기서 로그인하세요.';

  @override
  String get signInInviteNote => '본인이고 이 전화 시스템을 신뢰할 때만 계속하세요. 다음에 로그인 방법을 정합니다.';

  @override
  String get signInInviteTitle => '받은 초대';

  @override
  String get signInMustEnrol => '전화 시스템이 먼저 2단계 인증을 요구합니다. 웹 콘솔에서 설정한 뒤 여기서 로그인하세요.';

  @override
  String get signInNoKeyring => '이 컴퓨터에는 로그인 정보를 안전하게 보관할 키링이 없습니다. GNOME Keyring 또는 KWallet을 설정한 뒤 다시 시도하세요.';

  @override
  String get signInNoMethods => '이 전화 시스템은 이 앱으로 로그인할 방법을 제공하지 않습니다.';

  @override
  String get signInOtherAddress => '다른 주소 사용';

  @override
  String get signInPasskey => '패스키로 로그인';

  @override
  String get signInPasskeyFailed => '패스키로 로그인하지 못했습니다.';

  @override
  String get signInPasskeyNone => '이 휴대폰에서 이 전화 시스템의 패스키를 찾을 수 없습니다.';

  @override
  String signInPresetServer(String host) {
    return '관리자가 이 서버를 지정했습니다: $host';
  }

  @override
  String signInProvider(String name) {
    return '$name(으)로 로그인';
  }

  @override
  String signInProviderFailed(String name) {
    return '$name을(를) 통한 로그인이 끝나지 않았습니다.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return '이 전화 시스템은 아직 $name을(를) 통해 앱에 로그인할 수 없습니다. 비밀번호로 로그인하거나 관리자에게 문의하세요.';
  }

  @override
  String get signInRecoverySaved => '저장했습니다';

  @override
  String get signInRecoveryText => '이 휴대폰을 잃어버리면 각 코드로 한 번 로그인할 수 있습니다. 안전한 곳에 보관하세요. 지금만 볼 수 있습니다.';

  @override
  String get signInRecoveryTitle => '복구 코드를 저장하세요';

  @override
  String get signInScanQr => 'QR 코드 스캔';

  @override
  String get signInSessionAfterCall => '세션이 종료되었습니다. 이 통화가 끝나면 다시 로그인하세요.';

  @override
  String get signInSessionEnded => '서버에서 세션이 종료되어 다시 로그인해야 합니다.';

  @override
  String get signInSessionMigrated => '앱의 로그인 방식이 업데이트되어 다시 로그인해야 합니다.';

  @override
  String get signInSessionNotSaved => '새 로그인을 이 기기에 저장하지 못했습니다. 기기나 키링의 잠금을 풀고 저장 공간을 확인한 다음 다시 로그인하세요.';

  @override
  String get signInSessionReused => '이 로그인의 이전 사본이 사용되어 안전을 위해 종료했습니다. 다시 로그인하고 세션에서 모르는 기기가 있는지 확인하세요.';

  @override
  String get signInSessionUnknown => '이 전화 시스템은 더 이상 이 로그인을 알지 못합니다. 다시 로그인하세요.';

  @override
  String get signInSetupNewPassword => '새 비밀번호';

  @override
  String get signInSetupPasskey => '이 휴대폰에서 패스키 사용';

  @override
  String get signInSetupPasswordMismatch => '두 비밀번호가 다릅니다.';

  @override
  String get signInSetupRepeatPassword => '비밀번호 다시 입력';

  @override
  String get signInSetupSavePassword => '비밀번호 저장';

  @override
  String get signInSetupText => '이제부터 이것으로 로그인합니다. 관리자를 포함해 다른 누구도 알 수 없습니다.';

  @override
  String get signInSetupTitle => '로그인 방법을 정하세요';

  @override
  String signInTitle(String name) {
    return '$name에 로그인';
  }

  @override
  String get signInUseAppCode => '앱의 코드 사용';

  @override
  String get signInUseRecovery => '복구 코드 사용';

  @override
  String get signOut => '로그아웃';

  @override
  String get speaker => '스피커';

  @override
  String get speechMakeTranscript => '전사';

  @override
  String get speechMakeTranscriptAgain => '다시 전사';

  @override
  String get speechSummaryPending => '요약을 쓰는 중입니다.';

  @override
  String get speechSummaryTitle => '요약';

  @override
  String speechTranscriptFailed(String reason) {
    return '전사 없음: $reason';
  }

  @override
  String get speechTranscriptPending => '전사를 만드는 중입니다.';

  @override
  String get speechTranscriptSilent => '아무도 말하지 않았습니다.';

  @override
  String get speechTranscriptTitle => '전사';

  @override
  String get statusActive => '활성';

  @override
  String get statusAvailable => '대기 중';

  @override
  String get statusAvailableDetail => '모든 기기에서 전화가 울립니다';

  @override
  String get statusAway => '자리 비움';

  @override
  String get statusAwayDetail => '전화는 계속 울리고, 팀은 자리 비움으로 봅니다';

  @override
  String statusChange(String status) {
    return '내 상태: $status. 상태 변경';
  }

  @override
  String get statusClear => '상태 지우기';

  @override
  String get statusCustomTime => '시간 선택';

  @override
  String get statusDnd => '방해 금지';

  @override
  String get statusDndDetail => '전화가 음성 사서함으로 갑니다';

  @override
  String get statusDuration1h => '1시간';

  @override
  String get statusDuration2h => '2시간';

  @override
  String get statusDuration30m => '30분';

  @override
  String get statusDuration4h => '4시간';

  @override
  String get statusDuration8h => '8시간';

  @override
  String get statusNoRingDetail => '기기에서 전화가 울리지 않습니다';

  @override
  String get statusRevertTo => '이후 돌아갈 상태';

  @override
  String get statusSave => '저장';

  @override
  String get statusTitle => '내 상태';

  @override
  String statusUntilShort(String time) {
    return '$time까지';
  }

  @override
  String get stayChannel => '연결';

  @override
  String get stayConnecting => '연결 중';

  @override
  String stayMissed(String time) {
    return 'NeoPBX가 중지되어 있었습니다. $time부터 전화가 울리지 않았습니다.';
  }

  @override
  String get stayOffline => '지금은 전화가 울리지 않음';

  @override
  String get stayOpenAgain => 'NeoPBX를 열면 다시 연결됩니다.';

  @override
  String get stayReady => '전화를 받을 수 있음';

  @override
  String get staySetting => '전화를 위해 연결 유지';

  @override
  String get staySettingText => '이 앱에는 푸시 서비스가 없어서 닫혀 있어도 울리도록 연결을 유지합니다. 배터리를 사용합니다.';

  @override
  String staySystemsAway(String names) {
    return '$names에 연결되지 않음';
  }

  @override
  String get stepUpCode => '앱의 코드';

  @override
  String get stepUpCodeHint => '또는 복구 코드 중 하나.';

  @override
  String get stepUpCodeRequired => '코드를 입력하세요.';

  @override
  String get stepUpConfirm => '확인';

  @override
  String get stepUpFailed => '비밀번호나 코드가 틀렸습니다.';

  @override
  String get stepUpMessage => '이 변경에는 비밀번호가 다시 필요합니다.';

  @override
  String get stepUpPasskey => '패스키 사용';

  @override
  String get stepUpPasskeyFailed => '실패했습니다. PIN이 없는 보안 키는 비밀번호도 필요합니다.';

  @override
  String get stepUpPassword => '비밀번호';

  @override
  String get stepUpPasswordRequired => '비밀번호를 입력하세요.';

  @override
  String stepUpProvider(String name) {
    return '$name에서 본인임을 확인하세요. 브라우저에서 열리며, 그다음 앱으로 돌아옵니다.';
  }

  @override
  String get stepUpProviderContinue => '계속';

  @override
  String stepUpProviderNoBrowser(String name) {
    return '이 기기의 어떤 브라우저도 $name을(를) 열 수 없습니다. 브라우저를 설치하거나 켠 다음 다시 시도하세요.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name이(가) 본인임을 확인했지만 언제 로그인했는지 알려 주지 않아 NeoPBX가 받아들일 수 없습니다. 관리자가 $name이(가) 로그인 시각을 보내도록 설정해야 합니다.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name이(가) 다시 로그인하라고 요청하지 않아 본인임을 확인할 수 없었습니다. $name에서 로그아웃한 뒤 다시 로그인하고 한 번 더 시도하세요.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return '$name에 다른 사람으로 로그인했습니다. 본인 계정으로 로그인한 뒤 다시 시도하세요.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name이(가) 본인임을 확인하지 않았습니다. 그곳의 로그인이 취소되었거나 거부되었습니다.';
  }

  @override
  String get stepUpProviderSignedOut => '그 사이에 로그아웃되었습니다. 다시 로그인한 뒤 변경을 한 번 더 하세요.';

  @override
  String get stepUpProviderTooLate => '확인에 시간이 너무 오래 걸렸습니다. 다시 시도하세요.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '지금은 $name에 연결할 수 없습니다. 잠시 후 다시 시도하세요.';
  }

  @override
  String get stepUpTitle => '본인 확인';

  @override
  String get stop => '중지';

  @override
  String get systemsAdd => '전화 시스템 추가';

  @override
  String systemsDetail(String name, String number) {
    return '$name, 내선 $number';
  }

  @override
  String get systemsHeading => '전화 시스템';

  @override
  String get systemsSignedOut => '로그아웃됨';

  @override
  String get systemsTitle => '전화 시스템';

  @override
  String get tabsChat => '채팅';

  @override
  String get tabsContacts => '연락처';

  @override
  String get tabsFax => '팩스';

  @override
  String get tabsRecent => '최근';

  @override
  String tabsRecentCount(String count) {
    return '최근 ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return '최근, 부재중 $count건';
  }

  @override
  String get tabsTeam => '팀';

  @override
  String get tabsVoicemail => '음성 사서함';

  @override
  String get teamAllDepartments => '모든 부서';

  @override
  String get teamChatAction => '채팅';

  @override
  String get teamDepartment => '부서';

  @override
  String get teamEmptyText => '동료와 그 상태가 여기에 표시됩니다.';

  @override
  String get teamEmptyTitle => '표시할 동료가 없습니다';

  @override
  String get teamEveryone => '모두';

  @override
  String teamExtensionLine(String number) {
    return '내선 $number';
  }

  @override
  String get teamFavourite => '즐겨찾기';

  @override
  String get teamFavouriteFailed => '즐겨찾기를 저장하지 못했습니다. 다시 시도하세요.';

  @override
  String get teamFavourites => '즐겨찾기';

  @override
  String get teamFavouritesOnly => '즐겨찾기만 보기';

  @override
  String get teamLoadFailed => '동료를 불러올 수 없습니다.';

  @override
  String get teamNobodyMatches => '일치하는 팀원이 없습니다.';

  @override
  String get teamNumbers => '번호';

  @override
  String get teamPresenceOffline => '오프라인';

  @override
  String get teamPresenceOnCall => '통화 중';

  @override
  String get teamPresenceOnHold => '보류 중';

  @override
  String get teamPresenceRinging => '울리는 중';

  @override
  String get teamQueueBreak => '휴식 중';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, 대기 없음';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count명 대기 중';
  }

  @override
  String get teamSearch => '팀 검색';

  @override
  String get teamStatusCustom1 => '점심';

  @override
  String get teamStatusCustom2 => '출장';

  @override
  String get teamStatusNote => '상태';

  @override
  String get themeDark => '다크';

  @override
  String get themeLight => '라이트';

  @override
  String get today => '오늘';

  @override
  String get undo => '실행 취소';

  @override
  String get updateAllow => 'NeoPBX가 자체 업데이트를 설치해도 되는지 Android가 한 번 묻습니다.';

  @override
  String get updateAllowButton => '허용';

  @override
  String get updateBlocked => '이 휴대전화는 업데이트를 허용하지 않습니다. 관리자에게 문의하세요.';

  @override
  String get updateBusy => '통화 중이거나 팩스를 보내는 동안에는 할 수 없습니다. 끝난 뒤 다시 시도하세요.';

  @override
  String get updateByAdmin => '관리자가 이 앱을 업데이트합니다.';

  @override
  String updateDeveloper(String version) {
    return 'Android가 버전 $version을(를) 받아들이지 않았습니다. Google이 아직 개발자를 확인하지 않았습니다. 휴대전화의 개발자 옵션에서 이런 앱을 허용할 수 있습니다.';
  }

  @override
  String get updateInstall => '업데이트';

  @override
  String get updateInstallText => 'NeoPBX가 잠시 닫힙니다. 열기 전에도 곧바로 다시 전화가 울립니다.';

  @override
  String get updateLook => '업데이트 확인';

  @override
  String get updateLooking => '업데이트 확인 중…';

  @override
  String get updateNetwork => 'Android가 업데이트를 확인하지 못했습니다. 휴대전화를 인터넷에 연결하고 다시 시도하세요.';

  @override
  String get updateNoPackage => '새 버전에는 이 기기용 패키지가 없습니다.';

  @override
  String get updateNoSpace => '이 휴대전화에 업데이트할 공간이 부족합니다.';

  @override
  String get updateOtherApp => 'NeoPBX를 설치한 앱이 업데이트도 합니다.';

  @override
  String get updateOwnBuild => '이 사본은 NeoPBX에서 만든 것이 아니어서 업데이트를 받지 않습니다.';

  @override
  String updateReady(String version) {
    return '버전 $version이(가) 준비되었습니다.';
  }

  @override
  String get updateTitle => '업데이트';

  @override
  String get updateUpToDate => 'NeoPBX가 최신 상태입니다.';

  @override
  String updateWaitsWifi(String version) {
    return '버전 $version이(가) 나왔습니다. 휴대전화가 Wi-Fi에 연결되면 다운로드합니다.';
  }

  @override
  String get updateWifiOnly => 'Wi-Fi에서만 다운로드';

  @override
  String get username => '사용자 이름';

  @override
  String get voicemailAccessDenied => '이 음성 사서함을 보거나 변경할 권한이 없습니다.';

  @override
  String get voicemailActionFailed => '잘 되지 않았습니다. 다시 시도하세요.';

  @override
  String get voicemailActiveGreeting => '사용 중인 인사말';

  @override
  String get voicemailAudioFailed => '녹음을 재생할 수 없습니다. 다시 시도하세요.';

  @override
  String get voicemailAudioOutput => '오디오 출력';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return '오디오 출력: $output';
  }

  @override
  String get voicemailBluetooth => '블루투스';

  @override
  String get voicemailBoxOff => '꺼짐: 발신자가 메시지를 남길 수 없습니다';

  @override
  String get voicemailBoxPicker => '음성 사서함';

  @override
  String get voicemailCallBack => '다시 걸기';

  @override
  String get voicemailChatUnavailable => '이 동료와의 채팅을 열 수 없습니다.';

  @override
  String get voicemailColCaller => '발신자';

  @override
  String get voicemailColLength => '길이';

  @override
  String get voicemailColReceived => '받은 시각';

  @override
  String get voicemailDelete => '메시지 삭제';

  @override
  String get voicemailDeletedDone => '메시지를 삭제했습니다.';

  @override
  String get voicemailDeliveryAttach => '녹음이 첨부된 메일';

  @override
  String get voicemailDeliveryAttachDelete => '녹음이 첨부된 메일, 이후 삭제';

  @override
  String get voicemailDeliveryNone => '메일 없음';

  @override
  String get voicemailDeliveryNotify => '링크가 담긴 메일';

  @override
  String get voicemailEarpiece => '수화기';

  @override
  String get voicemailEmptyFiltered => '필터와 일치하는 메시지가 없습니다.';

  @override
  String get voicemailEmptyText => '나에게 온 메시지와 들을 수 있는 사서함이 여기에 표시됩니다.';

  @override
  String get voicemailEmptyTitle => '메시지가 없습니다';

  @override
  String get voicemailFilterAll => '전체';

  @override
  String get voicemailFilterHeard => '들은 메시지';

  @override
  String get voicemailFilterNew => '새 메시지';

  @override
  String get voicemailForward => '전달';

  @override
  String get voicemailForwardHint => '대상 음성 사서함에 사본이 가고, 이 사서함에도 메시지가 남습니다.';

  @override
  String get voicemailForwardPick => '음성 사서함 선택';

  @override
  String get voicemailForwardTitle => '메시지 전달';

  @override
  String voicemailForwardedDone(String box) {
    return '$box(으)로 사본을 보냈습니다.';
  }

  @override
  String get voicemailGreetingBusy => '통화 중';

  @override
  String get voicemailGreetingBusyHint => '다른 통화 중일 때 재생됩니다.';

  @override
  String get voicemailGreetingByPhone => '전화로 녹음함';

  @override
  String get voicemailGreetingDefault => '기본 안내';

  @override
  String get voicemailGreetingDelete => '인사말 삭제';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return '$greeting 인사말을 삭제할까요? 기본 안내가 다시 재생됩니다.';
  }

  @override
  String get voicemailGreetingDeleteTitle => '이 인사말을 삭제할까요?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return '$greeting 인사말을 삭제했습니다.';
  }

  @override
  String get voicemailGreetingName => '내 이름';

  @override
  String get voicemailGreetingNameHint => '기본 안내에서 번호 대신 말합니다.';

  @override
  String get voicemailGreetingRecordedState => '녹음됨';

  @override
  String get voicemailGreetingTemporary => '임시';

  @override
  String get voicemailGreetingTemporaryHint => '켜져 있는 동안 다른 인사말 대신 재생됩니다. 휴가 때 쓰세요.';

  @override
  String get voicemailGreetingUnavailable => '부재중';

  @override
  String get voicemailGreetingUnavailableHint => '아무도 받지 않거나 온라인인 전화가 없을 때 재생됩니다.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return '$greeting 인사말을 저장했습니다.';
  }

  @override
  String get voicemailGreetingUploadedState => '업로드됨';

  @override
  String get voicemailGreetingsFailed => '인사말을 불러오지 못했습니다.';

  @override
  String get voicemailGroupAdmin => '음성 사서함';

  @override
  String get voicemailGroupMenu => '전화 접속 메뉴';

  @override
  String get voicemailGroupMenuDesc => '전화기에서 *97을 누르거나, 외부에서 전화해 음성 사서함과 PIN을 입력하세요.';

  @override
  String get voicemailGroupTemporary => '임시 인사말';

  @override
  String get voicemailHeadphones => '헤드폰';

  @override
  String get voicemailLanguageDe => '독일어';

  @override
  String get voicemailLanguageDefault => '부서와 같게';

  @override
  String get voicemailLanguageEn => '영어';

  @override
  String get voicemailListFailed => '메시지를 불러오지 못했습니다.';

  @override
  String get voicemailListen => '듣기';

  @override
  String get voicemailLoadFailed => '내 음성 사서함을 불러오지 못했습니다.';

  @override
  String get voicemailLoadMore => '더 보기';

  @override
  String get voicemailLockedUntil => '잘못된 PIN으로 잠김, 해제 시각:';

  @override
  String get voicemailMailAddressInvalid => '올바른 이메일 주소를 입력하거나 비워 두세요.';

  @override
  String get voicemailMarkHeard => '들은 것으로 표시';

  @override
  String get voicemailMarkNew => '새 메시지로 표시';

  @override
  String get voicemailMicDeniedText => '인사말을 녹음하려면 NeoPBX에 마이크 권한이 필요합니다. 휴대폰 설정에서 NeoPBX의 마이크를 켠 다음 다시 시도하세요.';

  @override
  String voicemailNewCount(String count) {
    return '새 메시지 $count건';
  }

  @override
  String get voicemailNoBox => '계정에 내선이 없어서 음성 사서함도 없습니다.';

  @override
  String get voicemailNoForwardTargets => '전달할 수 있는 다른 음성 사서함이 없습니다.';

  @override
  String get voicemailPause => '일시정지';

  @override
  String get voicemailPinAgain => '같은 PIN 다시 입력';

  @override
  String get voicemailPinChange => 'PIN 변경…';

  @override
  String get voicemailPinChoose => 'PIN 설정…';

  @override
  String get voicemailPinInvalid => '4~12자리 숫자를 입력하세요.';

  @override
  String get voicemailPinMismatch => '두 PIN이 같지 않습니다.';

  @override
  String get voicemailPinNew => '새 PIN';

  @override
  String get voicemailPinRules => '숫자만, 4자리 이상. 반복 숫자, 1234 같은 연속 숫자, 내선 번호는 거부됩니다.';

  @override
  String get voicemailPinSave => 'PIN 저장';

  @override
  String get voicemailPinSaved => 'PIN을 저장했습니다.';

  @override
  String get voicemailPinSetHelp => '이 음성 사서함에는 PIN이 있습니다.';

  @override
  String get voicemailPinUnsetHelp => 'PIN이 없으면 음성 사서함은 자기 전화기에서만 열립니다.';

  @override
  String get voicemailPlay => '재생';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return '재생 속도: $speed';
  }

  @override
  String get voicemailRecordAgain => '다시 녹음';

  @override
  String voicemailRecordGreeting(String greeting) {
    return '$greeting 녹음';
  }

  @override
  String get voicemailRecording => '녹음 중';

  @override
  String get voicemailScrubPosition => '메시지 재생 위치';

  @override
  String get voicemailSelectMessage => '메시지를 선택해 듣고 텍스트 변환을 확인하세요.';

  @override
  String get voicemailSetDelivery => '새 메시지 알림 메일';

  @override
  String get voicemailSetDeliveryHelp => '아래 주소로, 없으면 계정 주소로 보냅니다.';

  @override
  String get voicemailSetEnabled => '발신자가 메시지를 남길 수 있음';

  @override
  String get voicemailSetEnabledHelp => '꺼짐: 아무도 음성 사서함에 닿지 않고 메시지 램프는 꺼진 채로 있습니다.';

  @override
  String get voicemailSetLanguage => '안내 언어';

  @override
  String get voicemailSetLanguageHelp => '발신자와 전화 접속 메뉴가 듣는 언어입니다.';

  @override
  String get voicemailSetLocked => '잠금';

  @override
  String get voicemailSetMailAddress => '메일 주소';

  @override
  String get voicemailSetMailAddressHelp => '비워 두면: 내 계정 주소.';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => '메시지 전에 발신자 알려 주기';

  @override
  String get voicemailSetPlayReceivedAt => '메시지가 온 시각 알려 주기';

  @override
  String get voicemailSetSkipPin => '내 전화기에서는 PIN 없이';

  @override
  String get voicemailSetSkipPinHelp => '내 기기에서 *97을 누르면 음성 사서함이 바로 열립니다.';

  @override
  String get voicemailSetTakeUnanswered => '받지 않은 통화 받기';

  @override
  String get voicemailSetTakeUnansweredHelp => '받지 않거나 통화 중이거나 전화기를 찾지 못한 통화를 어떤 착신 전환 규칙도 받지 않으면 여기로 옵니다.';

  @override
  String get voicemailSetTemporary => '임시 인사말 재생';

  @override
  String get voicemailSetTemporaryHelp => '발신자는 다른 인사말 대신 이것을 듣습니다.';

  @override
  String get voicemailSetTemporaryMissing => '먼저 임시 인사말을 녹음하거나 업로드하세요.';

  @override
  String get voicemailSettingsChangedMeanwhile => '그사이 음성 사서함 설정이 변경되었습니다. 이제 현재 상태가 표시됩니다. 변경을 다시 하세요.';

  @override
  String get voicemailSettingsSaved => '음성 사서함 설정이 저장되었습니다.';

  @override
  String get voicemailStateHeard => '들음';

  @override
  String get voicemailStateNew => '새 메시지';

  @override
  String get voicemailTabGreetings => '인사말';

  @override
  String voicemailTabNewLabel(String count) {
    return '음성 사서함, 새 메시지 $count건';
  }

  @override
  String get voicemailTabSettings => '설정';

  @override
  String get voicemailUnknownCaller => '알 수 없는 발신자';

  @override
  String get voicemailUnlock => '잠금 해제';

  @override
  String get voicemailUnlocked => '잠금을 해제했습니다.';

  @override
  String get yesterday => '어제';
}
