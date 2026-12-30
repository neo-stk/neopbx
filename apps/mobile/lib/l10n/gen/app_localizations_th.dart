// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Thai (`th`).
class AppLocalizationsTh extends AppLocalizations {
  AppLocalizationsTh([String locale = 'th']) : super(locale);

  @override
  String get addAddress => 'ที่อยู่';

  @override
  String get addChecking => 'กำลังตรวจสอบที่อยู่';

  @override
  String get addErrorAppTooOld => 'แอปนี้เก่าเกินไปสำหรับระบบโทรศัพท์ อัปเดตแอปแล้วลองอีกครั้ง';

  @override
  String get addErrorCertificate => 'ใบรับรองของที่อยู่นี้ไม่ถูกต้อง แอปจึงไม่เชื่อมต่อ';

  @override
  String get addErrorEmpty => 'พิมพ์ที่อยู่ก่อน';

  @override
  String get addErrorHttp => 'แอปเชื่อมต่อผ่าน https เท่านั้น';

  @override
  String get addErrorInvalid => 'นี่ไม่ใช่ที่อยู่ พิมพ์แบบ pbx.example.com';

  @override
  String get addErrorNetwork => 'ติดต่อที่อยู่นี้ไม่ได้ ตรวจสอบที่อยู่และการเชื่อมต่อ';

  @override
  String get addErrorNotNeopbx => 'ไม่มี NeoPBX ตอบที่ที่อยู่นี้';

  @override
  String get addErrorServerTooOld => 'ระบบโทรศัพท์นี้เก่าเกินไปสำหรับแอป ขอให้ผู้ดูแลระบบอัปเดตให้';

  @override
  String get addText => 'พิมพ์ที่อยู่ของระบบโทรศัพท์ของคุณ ผู้ดูแลระบบบอกคุณได้';

  @override
  String get answer => 'รับสาย';

  @override
  String get askFirst => 'ถามก่อน';

  @override
  String get audio => 'เสียง';

  @override
  String get backToCall => 'กลับไปที่สาย';

  @override
  String get barSettings => 'การตั้งค่า';

  @override
  String barSystem(String name) {
    return 'ระบบโทรศัพท์: $name สลับ';
  }

  @override
  String get call => 'โทร';

  @override
  String get callActionNotSent => 'ดำเนินการไม่สำเร็จ ติดต่อเซิร์ฟเวอร์ไม่ได้';

  @override
  String callAddBusy(String name) {
    return '$name สายไม่ว่าง';
  }

  @override
  String callAddDeclined(String name) {
    return '$name ปฏิเสธสาย';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name ไม่รับสาย';
  }

  @override
  String get callAddNow => 'เพิ่มเข้าสาย';

  @override
  String get callAddPerson => 'เพิ่มคน';

  @override
  String callAddRinging(String name) {
    return 'กำลังเรียกที่ $name…';
  }

  @override
  String get callAddTitle => 'เพิ่มคนเข้าสาย';

  @override
  String callAddUnavailable(String name) {
    return 'ติดต่อ $name ไม่ได้';
  }

  @override
  String callAnd(String first, String second) {
    return '$first และ $second';
  }

  @override
  String get callControls => 'ปุ่มควบคุมการโทร';

  @override
  String callDoorCamera(String name) {
    return 'กล้องของ $name';
  }

  @override
  String get callDoorNotOpened => 'เปิดประตูไม่ได้ ลองอีกครั้ง';

  @override
  String get callDoorOpen => 'เปิดประตู';

  @override
  String get callDoorOpened => 'เปิดประตูแล้ว';

  @override
  String callElsewhereOnDevice(String device) {
    return 'กำลังคุยบน $device ของคุณ';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'รับสายต่อไม่ได้ สายยังอยู่บน $device';
  }

  @override
  String get callElsewhereTakeHere => 'รับที่นี่';

  @override
  String get callElsewhereTaking => 'กำลังรับสายต่อ…';

  @override
  String get callEmergencyMayNotBeOut =>
      'การโทรฉุกเฉินอาจยังไม่ได้ออกไป ใช้โทรศัพท์เครื่องอื่นถ้าทำได้ ระบบยังพยายามอยู่';

  @override
  String get callEmergencyNotPlaced => 'การโทรฉุกเฉินไม่ได้ออกไป โปรดใช้โทรศัพท์เครื่องอื่น';

  @override
  String get callEmergencyOpen => 'เปิดแอปโทรศัพท์';

  @override
  String get callEmergencyText => 'หมายเลขฉุกเฉินจะโทรผ่านแอปโทรศัพท์ของเครื่องเสมอ ไม่ผ่าน NeoPBX';

  @override
  String get callEmergencyThroughPbx => 'อุปกรณ์นี้ไม่มีแอปโทรออก การโทรฉุกเฉินจึงผ่าน NeoPBX';

  @override
  String get callEmergencyTitle => 'การโทรฉุกเฉิน';

  @override
  String get callEmergencyUsePhone => 'การโทรฉุกเฉินยังไม่ได้ออกไป ใช้โทรศัพท์เครื่องอื่นถ้าทำได้';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'กำลังรอการเชื่อมต่อ, เหลือ $seconds วิ';
  }

  @override
  String get callEndAnsweredElsewhere => 'รับสายบนอุปกรณ์อื่นแล้ว';

  @override
  String get callEndBusy => 'สายไม่ว่าง';

  @override
  String get callEndDeclined => 'สายถูกปฏิเสธ';

  @override
  String get callEndFailed => 'การโทรล้มเหลว';

  @override
  String get callEndLocal => 'คุณวางสายแล้ว';

  @override
  String get callEndMicrophone => 'การโทรต้องใช้ไมโครโฟน';

  @override
  String get callEndMoved => 'ย้ายไปอุปกรณ์อื่นแล้ว';

  @override
  String get callEndNetwork => 'การเชื่อมต่อขาด';

  @override
  String get callEndNoAnswer => 'ไม่มีผู้รับสาย';

  @override
  String get callEndNotFound => 'ไม่มีหมายเลขนี้';

  @override
  String get callEndRemote => 'อีกฝ่ายวางสายแล้ว';

  @override
  String get callEndTransferred => 'โอนสายแล้ว';

  @override
  String get callEndUnavailable => 'ติดต่อใครไม่ได้เลย';

  @override
  String get callErrorDeviceLimit =>
      'คุณใช้อุปกรณ์ครบจำนวนที่อนุญาตแล้ว โปรดนำออกหนึ่งเครื่องในอุปกรณ์ของคุณในการตั้งค่า';

  @override
  String get callErrorNetwork => 'ติดต่อเซิร์ฟเวอร์ไม่ได้';

  @override
  String get callErrorNoExtension => 'บัญชีของคุณยังไม่มีหมายเลขภายใน โปรดขอจากผู้ดูแลระบบ';

  @override
  String get callErrorRegistrationRefused => 'ระบบโทรศัพท์ปฏิเสธการเข้าสู่ระบบ';

  @override
  String get callErrorSignedOut => 'คุณออกจากระบบแล้ว โปรดเข้าสู่ระบบอีกครั้งเพื่อรับสาย';

  @override
  String callFaxIn(String box) {
    return 'แฟกซ์ขาเข้า, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'แฟกซ์ขาออก, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'หน้า $page';
  }

  @override
  String get callFaxTaken => 'แฟกซ์จะเข้ากล่องแฟกซ์ของคุณ';

  @override
  String get callFindColleague => 'ค้นหาเพื่อนร่วมงาน';

  @override
  String get callHandOver => 'ส่งต่อ';

  @override
  String callHandOverTo(String name, String target) {
    return 'ส่ง $name ต่อให้ $target';
  }

  @override
  String get callHangUp => 'วางสาย';

  @override
  String get callHangupDropped => 'วางสายที่นี่แล้ว แต่การวางสายไปไม่ถึงเซิร์ฟเวอร์ อีกฝ่ายอาจยังเชื่อมต่ออยู่';

  @override
  String get callHangupNotSent =>
      'วางสายที่นี่แล้ว แต่อีกฝ่ายอาจยังเชื่อมต่ออยู่ ระบบจะส่งการวางสายทันทีที่เซิร์ฟเวอร์กลับมา';

  @override
  String get callHangupSent => 'การวางสายไปถึงเซิร์ฟเวอร์แล้ว';

  @override
  String get callHereNow => 'สายนี้อยู่ที่นี่แล้ว';

  @override
  String get callHoldAnswer => 'พักสายแล้วรับ';

  @override
  String callIncomingFrom(String name) {
    return 'สายเรียกเข้าจาก $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'สายเข้าทาง $line';
  }

  @override
  String get callJoin => 'รวมสาย';

  @override
  String get callKeyOffOnHold => 'ใช้ได้เมื่อกลับมาคุยสายต่อ';

  @override
  String get callKeyOffReconnecting => 'ใช้ได้อีกครั้งเมื่อสายกลับมา';

  @override
  String get callKeyOffTwoCalls => 'ใช้ได้เมื่อมีสายเดียว: รวมหรือวางอีกสายก่อน';

  @override
  String get callKeyOffUntilAnswered => 'ใช้ได้เมื่อรับสายแล้ว';

  @override
  String get callKeyUnconfirmed => 'ปลายทางอาจไม่ได้รับข้อมูลที่คุณกดบนแป้นหมายเลข';

  @override
  String callMicChanged(String name) {
    return 'เปลี่ยนไมโครโฟนเป็น $name แล้ว';
  }

  @override
  String get callMicChangedUnnamed => 'เปลี่ยนไมโครโฟนเป็นค่าเริ่มต้นของคอมพิวเตอร์แล้ว';

  @override
  String get callMicMissing => 'ไมโครโฟนของคุณปิดอยู่: ปลายสายไม่ได้ยินเสียงคุณ';

  @override
  String get callMicOpen => 'เปิดการตั้งค่าโทรศัพท์';

  @override
  String get callMicText =>
      'NeoPBX ต้องใช้ไมโครโฟนเพื่อโทรออกและรับสาย เปิดไมโครโฟนสำหรับ NeoPBX ในการตั้งค่าของโทรศัพท์ แล้วกลับมา';

  @override
  String get callMicTitle => 'อนุญาตไมโครโฟน';

  @override
  String get callMicTurnOn => 'เปิดไมโครโฟน';

  @override
  String get callMove => 'ย้ายสายนี้';

  @override
  String get callMoveBack => 'ย้ายกลับมาที่โทรศัพท์นี้';

  @override
  String get callMoveCall => 'ย้ายสาย';

  @override
  String callMoveDone(String device) {
    return 'ย้ายสายไปที่ $device แล้ว';
  }

  @override
  String get callMoveFailed => 'ย้ายสายไม่ได้ สายยังอยู่ที่นี่';

  @override
  String callMoveFailedBusy(String device) {
    return '$device ไม่ว่าง สายยังอยู่ที่นี่';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device ปฏิเสธ สายยังอยู่ที่นี่';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device ไม่รับสาย สายยังอยู่ที่นี่';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'ไม่มีใครกด 1 บน $device สายยังอยู่ที่นี่';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return 'ติดต่อ $device ไม่ได้ สายยังอยู่ที่นี่';
  }

  @override
  String get callMoveMobile => 'มือถือของฉัน';

  @override
  String get callMoveNone => 'ไม่มีอุปกรณ์อื่นของคุณที่เชื่อมต่ออยู่';

  @override
  String callMoveRinging(String device) {
    return 'กำลังดังบน $device…';
  }

  @override
  String get callNoise => 'ลดเสียงรบกวน';

  @override
  String callNowOn(String device) {
    return 'ตอนนี้อยู่ที่ $device';
  }

  @override
  String callOnHold(String time) {
    return 'พักสาย $time';
  }

  @override
  String get callPermAllow => 'อนุญาต';

  @override
  String get callPermBluetoothReason => 'NeoPBX ต้องการสิทธิ์บลูทูธเพื่อส่งเสียงสายไปยังชุดหูฟังของคุณ';

  @override
  String get callPermMicReason => 'NeoPBX ต้องการไมโครโฟนเพื่อให้อีกฝ่ายได้ยินเสียงของคุณ';

  @override
  String get callPermNotificationsReason => 'NeoPBX ต้องการการแจ้งเตือนเพื่อแสดงสายเรียกเข้าเมื่อหน้าจอล็อกอยู่';

  @override
  String get callQualityFair => 'การเชื่อมต่อพอใช้';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'การเชื่อมต่อไม่ดี';

  @override
  String get callQualityReasonJitter => 'ความหน่วงไม่สม่ำเสมอ (จิตเตอร์)';

  @override
  String get callQualityReasonLatency => 'ความหน่วงสูง';

  @override
  String get callQualityReasonNoAudio => 'ไม่มีเสียงเข้ามา';

  @override
  String get callQualityReasonPacketLoss => 'แพ็กเก็ตสูญหายมาก';

  @override
  String callReconnecting(String seconds) {
    return 'กำลังเชื่อมต่อใหม่, $seconds วิ';
  }

  @override
  String get callReply => 'ตอบด้วยข้อความ';

  @override
  String get callReplyBusy => 'กำลังคุยสายอื่นอยู่ กรุณาฝากข้อความ';

  @override
  String get callReplyChat => 'ช่วยส่งข้อความแชทมาได้ไหม';

  @override
  String get callReplyLater => 'จะโทรกลับในอีกไม่กี่นาที';

  @override
  String get callReplyOwn => 'หรือเขียนเอง';

  @override
  String get callReplySend => 'ส่งและปฏิเสธ';

  @override
  String callReplyTitle(String name) {
    return 'ตอบ $name';
  }

  @override
  String get callResume => 'กลับมาคุย';

  @override
  String get callRouteCar => 'เสียงในรถยนต์';

  @override
  String get callRouteWired => 'ชุดหูฟังแบบมีสาย';

  @override
  String get callSecondCall => 'สายที่สอง';

  @override
  String get callSendNow => 'โอนทันที';

  @override
  String get callSendVoicemail => 'ส่งไปที่ข้อความเสียง';

  @override
  String get callStateConnecting => 'กำลังเชื่อมต่อ';

  @override
  String get callStateDialing => 'กำลังโทร';

  @override
  String get callStateRemoteHeld => 'อีกฝ่ายพักสายไว้';

  @override
  String get callStateRingingOut => 'กำลังดังสาย';

  @override
  String get callSwap => 'สลับ';

  @override
  String get callSystemInCall => 'กำลังโทร';

  @override
  String get callSystemIncoming => 'สายเรียกเข้า';

  @override
  String get callSystemIncomingVideo => 'วิดีโอคอลเข้า';

  @override
  String get callSystemMuted => 'ปิดเสียง';

  @override
  String get callSystemOnHold => 'พักสาย';

  @override
  String get callSystemOnHoldMuted => 'พักสาย ปิดเสียง';

  @override
  String get callTakeFax => 'รับเป็นแฟกซ์';

  @override
  String get callTonesSent => 'เสียงที่ส่งแล้ว';

  @override
  String get callTransfer => 'โอนสาย';

  @override
  String callTransferDone(String name, String target) {
    return '$name อยู่กับ $target แล้ว';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'กำลังโอน $name ไปที่ $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'โอน $name';
  }

  @override
  String get callVideo => 'วิดีโอ';

  @override
  String get callWeak => 'การเชื่อมต่ออ่อน';

  @override
  String get callWeakDelay => 'การเชื่อมต่ออ่อน: เสียงของคุณไปถึงช้า';

  @override
  String get callWeakNote => 'การเชื่อมต่ออ่อน: เครือข่ายของคุณทำเสียงหาย';

  @override
  String callWith(String name) {
    return 'สายกับ $name';
  }

  @override
  String get cancel => 'ยกเลิก';

  @override
  String get carAddPerson => 'เพิ่มคน';

  @override
  String get carAddTo => 'เพิ่มในสาย';

  @override
  String get carAnswer => 'รับสาย';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'ว่าง';

  @override
  String get carAway => 'ไม่อยู่';

  @override
  String get carCall => 'โทร';

  @override
  String get carCallBack => 'โทรกลับ';

  @override
  String carCalledLine(String line) {
    return 'โทรถึง $line';
  }

  @override
  String get carCalling => 'กำลังโทร';

  @override
  String get carContacts => 'รายชื่อติดต่อ';

  @override
  String get carDecline => 'ปฏิเสธ';

  @override
  String get carDelete => 'ลบ';

  @override
  String get carDiscordChannels => 'ช่อง Discord';

  @override
  String get carDoNotDisturb => 'ห้ามรบกวน';

  @override
  String get carEmptyRoom => 'ไม่มีใครในห้อง';

  @override
  String get carFavourites => 'รายการโปรด';

  @override
  String get carHangUp => 'วางสาย';

  @override
  String carHeldCall(String name) {
    return '$name พักสายอยู่';
  }

  @override
  String get carHold => 'พักสาย';

  @override
  String get carInUse => 'กำลังใช้';

  @override
  String get carIncoming => 'สายเข้า';

  @override
  String get carIncomingCall => 'สายเรียกเข้า';

  @override
  String get carLockedText => 'ปลดล็อก NeoPBX เมื่อคุณจอดรถแล้ว';

  @override
  String get carLockedTitle => 'NeoPBX ถูกล็อก';

  @override
  String get carLoggedIn => 'เข้าสู่ระบบแล้ว';

  @override
  String get carLoggedOut => 'ออกจากระบบแล้ว';

  @override
  String get carMarkHeard => 'ทำเครื่องหมายว่าฟังแล้ว';

  @override
  String get carMarkNew => 'ทำเครื่องหมายว่าใหม่';

  @override
  String get carMeetingLocked => 'ล็อกอยู่';

  @override
  String get carMeetings => 'การประชุมและห้อง';

  @override
  String get carMicrophoneText => 'NeoPBX ใช้ไมโครโฟนไม่ได้ อนุญาตในการตั้งค่าเมื่อคุณจอดรถแล้ว';

  @override
  String get carMissed => 'ไม่ได้รับ';

  @override
  String get carMore => 'เพิ่มเติม';

  @override
  String get carMute => 'ปิดเสียง';

  @override
  String get carMuted => 'ปิดเสียง';

  @override
  String get carNeedsPin => 'ต้องใช้ PIN';

  @override
  String get carNewMessage => 'ใหม่';

  @override
  String get carNoCalls => 'ยังไม่มีการโทร';

  @override
  String get carNoColleagues => 'ไม่มีเพื่อนร่วมงาน';

  @override
  String get carNoContacts => 'ไม่มีรายชื่อติดต่อ';

  @override
  String get carNoFavourites => 'ยังไม่มีรายการโปรด';

  @override
  String get carNoMeetings => 'วันนี้ไม่มีการประชุม';

  @override
  String get carNoNumber => 'ไม่มีหมายเลข';

  @override
  String get carNoPhoneOnline => 'ไม่มีโทรศัพท์ออนไลน์';

  @override
  String get carNoQueues => 'คุณไม่ได้อยู่ในคิวใด';

  @override
  String get carNoVoicemail => 'ไม่มีข้อความเสียง';

  @override
  String get carNotByPhone => 'ไม่ใช่ทางโทรศัพท์';

  @override
  String get carOffline => 'ออฟไลน์';

  @override
  String get carOfflineText => 'ไม่มีเครือข่าย NeoPBX จะเชื่อมต่อใหม่เอง';

  @override
  String get carOnCall => 'กำลังคุยสาย';

  @override
  String get carOnHold => 'พักสาย';

  @override
  String get carOtherCalls => 'สายอื่น';

  @override
  String get carOutgoing => 'สายออก';

  @override
  String carPeopleInRoom(String count) {
    return '$count คนในห้อง';
  }

  @override
  String get carPhoneSystem => 'ระบบโทรศัพท์';

  @override
  String get carPlay => 'เล่น';

  @override
  String get carQueues => 'คิว';

  @override
  String get carRecent => 'ล่าสุด';

  @override
  String get carReconnecting => 'กำลังเชื่อมต่อใหม่';

  @override
  String get carResume => 'กลับมาคุย';

  @override
  String get carRinging => 'กำลังดัง';

  @override
  String get carRooms => 'ห้องประชุมสาย';

  @override
  String get carRunningNow => 'กำลังดำเนินอยู่';

  @override
  String get carSignedOutText => 'ลงชื่อเข้าใช้ NeoPBX เมื่อคุณจอดรถแล้ว';

  @override
  String get carSignedOutTitle => 'ยังไม่ได้ลงชื่อเข้าใช้';

  @override
  String carStartsAt(String time) {
    return 'เริ่มเวลา $time';
  }

  @override
  String get carStatus => 'สถานะ';

  @override
  String get carStop => 'หยุด';

  @override
  String get carSwap => 'สลับ';

  @override
  String get carTalking => 'อยู่ในสาย';

  @override
  String get carTeam => 'ทีม';

  @override
  String get carToday => 'วันนี้';

  @override
  String get carTransfer => 'โอนสาย';

  @override
  String get carTransferTo => 'โอนไปที่';

  @override
  String get carUnmute => 'เปิดเสียง';

  @override
  String get carUnreachableText => 'ระบบโทรศัพท์ไม่ตอบ NeoPBX จะลองใหม่เอง';

  @override
  String get carVoicemail => 'ข้อความเสียง';

  @override
  String carWaiting(String count) {
    return 'รอ $count สาย';
  }

  @override
  String get carYourRoom => 'ห้องของคุณ';

  @override
  String get chatActionFailed => 'ดำเนินการไม่สำเร็จ ลองอีกครั้ง';

  @override
  String get chatAddMember => 'เพิ่ม';

  @override
  String get chatAddPeople => 'เพิ่มบุคคล';

  @override
  String get chatAttach => 'แนบไฟล์';

  @override
  String get chatAttachedFiles => 'ไฟล์ที่แนบ';

  @override
  String get chatBackToList => 'กลับไปที่การสนทนา';

  @override
  String get chatCameraOff => 'กล้องถูกปิดสำหรับ NeoPBX เปิดกล้องสำหรับ NeoPBX ในการตั้งค่าของโทรศัพท์ แล้วลองอีกครั้ง';

  @override
  String get chatCameraUnavailable => 'ไม่มีกล้องบนอุปกรณ์นี้';

  @override
  String get chatCancelEdit => 'หยุดแก้ไข';

  @override
  String get chatCancelReply => 'ยกเลิกการตอบกลับ';

  @override
  String get chatChooseFile => 'เลือกไฟล์';

  @override
  String get chatChooseMembers => 'เลือกสมาชิก';

  @override
  String get chatChoosePerson => 'เลือกบุคคล';

  @override
  String get chatChoosePhoto => 'เลือกรูปภาพ';

  @override
  String get chatClose => 'ทำเครื่องหมายว่าเสร็จสิ้น';

  @override
  String get chatCloseText => 'การสนทนาจะออกจากรายการที่เปิดอยู่ ข้อความใหม่จากบุคคลนี้จะเริ่มการสนทนาใหม่';

  @override
  String chatCloseTitle(String title) {
    return 'ทำเครื่องหมาย $title ว่าเสร็จสิ้นหรือไม่';
  }

  @override
  String get chatClosedDone => 'ทำเครื่องหมายการสนทนาว่าเสร็จสิ้นแล้ว';

  @override
  String get chatClosedNotice => 'การสนทนานี้เสร็จสิ้นแล้ว เปิดใหม่อีกครั้งเพื่อตอบกลับ';

  @override
  String get chatContactOptedOut => 'ไม่ต้องการรับข้อความ (STOP)';

  @override
  String get chatConversationActions => 'การดำเนินการของการสนทนา';

  @override
  String get chatConversations => 'การสนทนา';

  @override
  String get chatCopied => 'คัดลอกไปยังคลิปบอร์ดแล้ว';

  @override
  String get chatCopy => 'คัดลอก';

  @override
  String get chatDayToday => 'วันนี้';

  @override
  String get chatDayYesterday => 'เมื่อวาน';

  @override
  String get chatDecline => 'ปฏิเสธ';

  @override
  String get chatDelete => 'ลบ';

  @override
  String get chatDeleteMessage => 'ลบข้อความ';

  @override
  String get chatDeleteMessageText => 'ทุกคนในการสนทนาจะเห็นว่ามีข้อความถูกลบ เนื้อหาและไฟล์จะหายไป';

  @override
  String get chatDeleteMessageTitle => 'ลบข้อความนี้หรือไม่';

  @override
  String get chatDeleteText => 'ข้อความและไฟล์ทั้งหมดในการสนทนาจะถูกลบสำหรับทุกคน';

  @override
  String chatDeleteTitle(String title) {
    return 'ลบ $title หรือไม่';
  }

  @override
  String get chatDeliveryDelivered => 'ส่งถึงแล้ว';

  @override
  String get chatDeliveryFailed => 'ส่งไม่ถึง';

  @override
  String get chatDeliveryQueued => 'รอการส่งออก';

  @override
  String get chatDeliverySent => 'ส่งแล้ว';

  @override
  String get chatDepartment => 'แผนก';

  @override
  String get chatDepartmentConversation => 'ทุกคนในแผนก';

  @override
  String chatDraftPrefix(String text) {
    return 'ฉบับร่าง: $text';
  }

  @override
  String get chatEdit => 'แก้ไข';

  @override
  String get chatEdited => 'แก้ไขแล้ว';

  @override
  String get chatEditing => 'กำลังแก้ไขข้อความของคุณ';

  @override
  String get chatEmptyText => 'แชทกับเพื่อนร่วมงานและข้อความจากภายนอกจะแสดงที่นี่';

  @override
  String get chatEmptyTitle => 'ยังไม่มีการสนทนา';

  @override
  String get chatExtension => 'หมายเลขภายใน';

  @override
  String get chatFileOpenFailed => 'ไม่สามารถเปิดไฟล์ได้';

  @override
  String chatFileTooLarge(String max) {
    return 'ไฟล์มีขนาดใหญ่กว่า $max';
  }

  @override
  String get chatFileTypeNotAllowed => 'ไม่อนุญาตไฟล์ประเภทนี้';

  @override
  String chatFilesCount(String count) {
    return 'ไฟล์: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'แนบได้สูงสุด $max ไฟล์ต่อข้อความ';
  }

  @override
  String get chatForbidden => 'คุณไม่มีสิทธิ์ดำเนินการนี้';

  @override
  String get chatGroupTitle => 'ชื่อกลุ่ม';

  @override
  String get chatLeave => 'ออก';

  @override
  String get chatLeaveText => 'คุณจะไม่เห็นกลุ่มนี้และข้อความในกลุ่มอีก';

  @override
  String chatLeaveTitle(String title) {
    return 'ออกจาก $title หรือไม่';
  }

  @override
  String get chatLinkOpenFailed => 'ไม่สามารถเปิดลิงก์ได้';

  @override
  String get chatLoadFailed => 'โหลดแชทไม่ได้';

  @override
  String get chatLoadOlder => 'โหลดข้อความเก่า';

  @override
  String get chatLoadingConversations => 'กำลังโหลดการสนทนา';

  @override
  String get chatLoadingMembers => 'กำลังโหลดสมาชิก';

  @override
  String get chatLoadingMessages => 'กำลังโหลดข้อความ';

  @override
  String get chatLoadingPeople => 'กำลังโหลดรายชื่อบุคคล';

  @override
  String chatLost(String title) {
    return 'คุณไม่เห็นการสนทนา $title อีกแล้ว';
  }

  @override
  String get chatMakeAdmin => 'ตั้งเป็นผู้ดูแลระบบ';

  @override
  String get chatMakeMember => 'ตั้งเป็นสมาชิก';

  @override
  String get chatMakeOwner => 'โอนสิทธิ์เจ้าของกลุ่ม';

  @override
  String chatMemberActions(String name) {
    return 'การดำเนินการสำหรับ $name';
  }

  @override
  String get chatMembers => 'สมาชิก';

  @override
  String chatMembersCount(String count) {
    return 'สมาชิก: $count';
  }

  @override
  String get chatMembersFailed => 'โหลดรายชื่อสมาชิกไม่ได้';

  @override
  String chatMembersTitle(String title) {
    return 'สมาชิกของ $title';
  }

  @override
  String get chatMessageActions => 'การดำเนินการของข้อความ';

  @override
  String get chatMessageDeleted => 'ข้อความนี้ถูกลบแล้ว';

  @override
  String chatMessageTo(String title) {
    return 'ข้อความถึง $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'ข้อความกับ $title';
  }

  @override
  String get chatMessagesMatching => 'ข้อความ';

  @override
  String get chatMute => 'ปิดเสียง';

  @override
  String get chatMuted => 'ปิดเสียงแล้ว คุณจะได้รับการแจ้งเตือนเฉพาะเมื่อมีข้อความเอ่ยถึงคุณ';

  @override
  String get chatNew => 'การสนทนาใหม่';

  @override
  String get chatNewDirect => 'บุคคลเดียว';

  @override
  String get chatNewGroup => 'กลุ่ม';

  @override
  String get chatNewKind => 'การสนทนากับ';

  @override
  String get chatNewMessage => 'ข้อความใหม่';

  @override
  String chatNewMessageFrom(String name) {
    return 'ข้อความใหม่จาก $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'การสนทนาใหม่';

  @override
  String get chatNoConversation => 'ไม่มีการสนทนาที่เปิดอยู่';

  @override
  String get chatNoConversationsFiltered => 'ไม่มีการสนทนาที่ตรงกัน';

  @override
  String get chatNoMembers => 'ไม่มีสมาชิก';

  @override
  String get chatNoMessages => 'ยังไม่มีข้อความ พิมพ์ข้อความแรกได้เลย';

  @override
  String get chatNoPeople => 'ยังไม่มีใครให้แชทด้วย';

  @override
  String get chatNoPeopleFound => 'ไม่พบบุคคลที่ตรงกัน';

  @override
  String get chatNoPermission => 'คุณไม่มีสิทธิ์ทำสิ่งนี้ โปรดติดต่อผู้ดูแลระบบ';

  @override
  String get chatNoSmsNumbers => 'ยังไม่มีหมายเลขของคุณที่รับ SMS';

  @override
  String get chatNotificationChannel => 'ข้อความแชท';

  @override
  String get chatNotificationMarkRead => 'ทำเครื่องหมายว่าอ่านแล้ว';

  @override
  String get chatNotificationReply => 'ตอบกลับ';

  @override
  String get chatNotificationReplyHint => 'เขียนคำตอบ';

  @override
  String get chatNumbersFailed => 'โหลดหมายเลข SMS ไม่ได้';

  @override
  String chatOfferedTo(String name) {
    return 'เสนอให้ $name';
  }

  @override
  String get chatOfferedToYou => 'เสนอให้คุณ';

  @override
  String get chatOffline => 'ออฟไลน์';

  @override
  String get chatOfflineQueued => 'รอการเชื่อมต่อ';

  @override
  String get chatOnline => 'ออนไลน์';

  @override
  String get chatOpen => 'เปิด';

  @override
  String get chatOpenFile => 'เปิดไฟล์';

  @override
  String get chatPeopleFailed => 'โหลดรายชื่อบุคคลไม่ได้';

  @override
  String chatPersonInfo(String name) {
    return 'รายละเอียดของ $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'ไม่สามารถลบข้อมูลตำแหน่งออกจากรูปภาพนี้ได้ โปรดบันทึกเป็น JPEG หรือ PNG หรือใช้ $chooseFile';
  }

  @override
  String get chatPick => 'เลือกการสนทนาจากรายการ';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'คำตอบด่วน';

  @override
  String get chatReadOnlyNotice => 'รับการสนทนาเพื่อตอบกลับ';

  @override
  String chatRemoveFile(String name) {
    return 'นำ $name ออก';
  }

  @override
  String get chatRemoveMember => 'นำออก';

  @override
  String get chatRemoveMemberText => 'บุคคลนี้จะไม่เห็นกลุ่มและข้อความในกลุ่มอีก';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'นำ $name ออกหรือไม่';
  }

  @override
  String get chatRename => 'เปลี่ยนชื่อ';

  @override
  String get chatRenameTitle => 'เปลี่ยนชื่อกลุ่ม';

  @override
  String get chatReopen => 'เปิดอีกครั้ง';

  @override
  String get chatReply => 'ตอบกลับ';

  @override
  String chatReplyingTo(String name) {
    return 'กำลังตอบกลับ $name';
  }

  @override
  String get chatRetry => 'ลองอีกครั้ง';

  @override
  String get chatRoleAdmin => 'ผู้ดูแลระบบ';

  @override
  String get chatRoleMember => 'สมาชิก';

  @override
  String get chatRoleOwner => 'เจ้าของ';

  @override
  String get chatSaveEdit => 'บันทึก';

  @override
  String get chatSaveFile => 'บันทึกไฟล์';

  @override
  String get chatSearchConversations => 'ค้นหาการสนทนา';

  @override
  String get chatSearchPeople => 'ค้นหาบุคคล';

  @override
  String get chatSeen => 'เห็นแล้ว';

  @override
  String get chatSend => 'ส่ง';

  @override
  String get chatSendFailed => 'ส่งข้อความไม่ได้';

  @override
  String get chatSending => 'กำลังส่ง';

  @override
  String get chatShowAll => 'ทั้งหมด';

  @override
  String get chatShowClosed => 'ปิดแล้ว';

  @override
  String get chatShowExternal => 'ลูกค้า';

  @override
  String get chatShowLabel => 'แสดง';

  @override
  String get chatShowMine => 'ของฉัน';

  @override
  String get chatShowTeam => 'ทีม';

  @override
  String get chatShowWaiting => 'รออยู่';

  @override
  String get chatSignedOut => 'ลงชื่อเข้าใช้อีกครั้งเพื่ออ่านและส่งข้อความ';

  @override
  String get chatSmsFirstMessage => 'ข้อความแรก';

  @override
  String get chatSmsFrom => 'ส่งจาก';

  @override
  String get chatSmsTo => 'ไปยังหมายเลข';

  @override
  String get chatSmsToHint => 'ตามรูปแบบที่กดโทร เช่น 030 23125821';

  @override
  String chatSmsVia(String number) {
    return 'SMS ถึง $number';
  }

  @override
  String get chatSomeone => 'ใครบางคน';

  @override
  String get chatStart => 'เริ่ม';

  @override
  String get chatStartFailed => 'เริ่มการสนทนาไม่ได้';

  @override
  String get chatStateActive => 'รับเรื่องแล้ว';

  @override
  String get chatStateClosed => 'ปิดแล้ว';

  @override
  String get chatStateWaiting => 'รออยู่';

  @override
  String chatSystemClosed(String name) {
    return '$name ทำเครื่องหมายการสนทนาว่าเสร็จสิ้น';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'ปิดหลังจากไม่มีข้อความเป็นเวลา $days วัน';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name ต้องการรับข้อความอีกครั้ง';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name ขอไม่รับข้อความเพิ่มเติม';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name สร้างกลุ่ม $title';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name เปลี่ยนชื่อกลุ่มเป็น $title';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name เพิ่ม $member';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name ออกจากกลุ่ม';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name นำ $member ออก';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name ตั้ง $member เป็นผู้ดูแลระบบ';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name ตั้ง $member เป็นสมาชิก';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name โอนกลุ่มให้ $member';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name เปิดการสนทนาอีกครั้ง';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name รับการสนทนาแล้ว';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name ส่งการสนทนากลับไปยัง $to';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name ส่งต่อการสนทนาให้ $to';
  }

  @override
  String get chatSystemVisitorEnded => 'เจ้าหน้าที่จบแชทของผู้เยี่ยมชมแล้ว';

  @override
  String get chatSystemVisitorLeft => 'ผู้เยี่ยมชมออกจากแชทแล้ว';

  @override
  String get chatSystemVisitorMissed => 'ไม่มีใครตอบทันเวลา ผู้เยี่ยมชมได้รับคำแนะนำให้ฝากข้อความ';

  @override
  String get chatSystemVisitorOfflineMessage => 'ผู้เยี่ยมชมฝากข้อความไว้ขณะที่ไม่มีใครว่าง';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'รับเรื่อง';

  @override
  String get chatTakePhoto => 'ถ่ายรูป';

  @override
  String chatTakenBy(String name) {
    return 'ดูแลโดย $name';
  }

  @override
  String get chatTeamArchived => 'เก็บถาวรไปยังปลายทางสำรองข้อมูล';

  @override
  String chatTooLong(String max) {
    return 'ข้อความยาวเกิน $max อักขระ';
  }

  @override
  String get chatTranscriptHint => 'เว้นว่างไว้หากไม่ต้องการส่งอีเมล';

  @override
  String get chatTranscriptTo => 'ส่งบันทึกการสนทนาทางอีเมลไปที่';

  @override
  String get chatTransfer => 'ส่งต่อ';

  @override
  String chatTransferBack(String name) {
    return 'ส่งกลับไปยัง $name โดยคนแรกที่ตอบจะเป็นผู้รับเรื่อง';
  }

  @override
  String get chatTransferFailed => 'ส่งต่อการสนทนาไม่ได้';

  @override
  String chatTransferTitle(String title) {
    return 'ส่งต่อ $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'กำลังพิมพ์: $count คน';
  }

  @override
  String chatTypingOne(String name) {
    return '$name กำลังพิมพ์';
  }

  @override
  String get chatUnmute => 'เปิดเสียง';

  @override
  String get chatUploadFailed => 'อัปโหลดไฟล์ไม่ได้';

  @override
  String chatUploading(String percent) {
    return 'กำลังอัปโหลด $percent%';
  }

  @override
  String get chatWriteMessage => 'เขียนข้อความ';

  @override
  String get chatYou => 'คุณ';

  @override
  String chatYouNamed(String name) {
    return '$name (คุณ)';
  }

  @override
  String get close => 'ปิด';

  @override
  String get commonBack => 'กลับ';

  @override
  String get commonContinue => 'ดำเนินการต่อ';

  @override
  String get commonCopied => 'คัดลอกไปยังคลิปบอร์ดแล้ว';

  @override
  String get commonDone => 'เสร็จ';

  @override
  String get commonLoading => 'กำลังโหลด...';

  @override
  String get commonNobodyMatches => 'ไม่มีใครตรงกัน';

  @override
  String get commonNone => 'ไม่มี';

  @override
  String get commonOff => 'ปิด';

  @override
  String get commonOn => 'เปิด';

  @override
  String get commonReadOnlyPage => 'คุณดูหน้านี้ได้ แต่เปลี่ยนแปลงไม่ได้';

  @override
  String get commonRefresh => 'รีเฟรช';

  @override
  String get commonRetry => 'ลองอีกครั้ง';

  @override
  String get commonToday => 'วันนี้';

  @override
  String get commonYesterday => 'เมื่อวาน';

  @override
  String get contactKindFax => 'แฟกซ์';

  @override
  String get contactKindHome => 'บ้าน';

  @override
  String get contactKindMobile => 'มือถือ';

  @override
  String get contactKindOther => 'อื่นๆ';

  @override
  String get contactKindWork => 'ที่ทำงาน';

  @override
  String get contactsCompany => 'บริษัท';

  @override
  String get contactsEmail => 'อีเมล';

  @override
  String get contactsEmptyText => 'รายชื่อติดต่อจากสมุดโทรศัพท์ของระบบโทรศัพท์จะแสดงที่นี่';

  @override
  String get contactsEmptyTitle => 'ยังไม่มีรายชื่อติดต่อ';

  @override
  String get contactsLoadFailed => 'ไม่สามารถโหลดสมุดโทรศัพท์ได้';

  @override
  String contactsMoreThanShown(String count) {
    return 'แสดง $count รายการแรก ค้นหาเพื่อดูรายการอื่น';
  }

  @override
  String get contactsNoMatch => 'ไม่มีรายการที่ตรงกับการค้นหา';

  @override
  String get contactsNotFound => 'ไม่พบรายชื่อติดต่อ';

  @override
  String get contactsOnPhone => 'ในโทรศัพท์เครื่องนี้';

  @override
  String get contactsPermissionAllow => 'อนุญาตรายชื่อติดต่อ';

  @override
  String get contactsPermissionDeniedText =>
      'ปิดการเข้าถึงรายชื่อติดต่อในการตั้งค่าโทรศัพท์แล้ว รายชื่อติดต่อจะอยู่บนอุปกรณ์นี้เท่านั้นและไม่มีการอัปโหลด';

  @override
  String get contactsPermissionText => 'NeoPBX อ่านรายชื่อติดต่อของโทรศัพท์บนอุปกรณ์นี้เท่านั้นและไม่มีการอัปโหลด';

  @override
  String get contactsPermissionTitle => 'รายชื่อติดต่อในโทรศัพท์เครื่องนี้';

  @override
  String get contactsPersonal => 'ส่วนตัว';

  @override
  String get contactsPhoneEmptyText => 'รายชื่อติดต่อที่มีหมายเลขโทรศัพท์ในสมุดรายชื่อของโทรศัพท์จะแสดงที่นี่';

  @override
  String get contactsPhoneEmptyTitle => 'ไม่มีรายชื่อติดต่อในโทรศัพท์เครื่องนี้';

  @override
  String get contactsPhonebook => 'สมุดโทรศัพท์';

  @override
  String get contactsSearch => 'ค้นหารายชื่อ';

  @override
  String get contactsSourceCompany => 'สมุดโทรศัพท์บริษัท';

  @override
  String get contactsSourcePersonal => 'สมุดโทรศัพท์ส่วนตัว';

  @override
  String get dayFriday => 'วันศุกร์';

  @override
  String get dayMonday => 'วันจันทร์';

  @override
  String get daySaturday => 'วันเสาร์';

  @override
  String get daySunday => 'วันอาทิตย์';

  @override
  String get dayThursday => 'วันพฤหัสบดี';

  @override
  String get dayTuesday => 'วันอังคาร';

  @override
  String get dayWednesday => 'วันพุธ';

  @override
  String get decline => 'ปฏิเสธ';

  @override
  String get deleteLabel => 'ลบ';

  @override
  String get desktopAppLockHint =>
      'ล็อกการเปิดแอปด้วย Windows Hello, Touch ID หรือรหัสผ่านของคอมพิวเตอร์ สายเรียกเข้าและการแจ้งเตือนยังแสดงอยู่';

  @override
  String get desktopAppLockUnavailable => 'ตั้งค่า Windows Hello หรือ Touch ID บนคอมพิวเตอร์เครื่องนี้ก่อน';

  @override
  String get desktopCallPageAnswered => 'เมื่อฉันรับสาย';

  @override
  String desktopCallPageHint(String number) {
    return 'ที่อยู่เว็บที่มี $number แทนหมายเลขของผู้โทร เช่น การค้นหาในระบบลูกค้าของคุณ เว้นว่างไว้หากไม่ต้องการเปิดอะไร';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'พิมพ์ที่อยู่เว็บที่ขึ้นต้นด้วย https:// และมี $number หนึ่งครั้ง';
  }

  @override
  String get desktopCallPageRinging => 'เมื่อมีเสียงเรียกเข้า';

  @override
  String get desktopCallPageTitle => 'หน้าสำหรับสายเรียกเข้า';

  @override
  String get desktopClearSearch => 'ล้างการค้นหา';

  @override
  String get desktopCloseToTray => 'ทำงานต่อเมื่อปิดหน้าต่าง';

  @override
  String get desktopDock => 'ยึด';

  @override
  String get desktopDockMainScreen => 'จอหลัก';

  @override
  String desktopDockScreen(String number) {
    return 'จอ $number';
  }

  @override
  String get desktopDockToEdge => 'ยึดไว้ที่ขอบจอ';

  @override
  String get desktopDockWhere => 'จะให้ NeoPBX ยึดไว้ที่ใด';

  @override
  String get desktopDockWhereText => 'มีจอภาพอื่นอยู่ทั้งสองข้างของจอนี้ เลือกจอและขอบ';

  @override
  String get desktopEnrolAccountNote =>
      'ตรวจสอบให้แน่ใจว่าคุณเชื่อถือระบบโทรศัพท์นี้ก่อนดำเนินการต่อ คอมพิวเตอร์เครื่องนี้จะลงชื่อเข้าใช้บัญชีที่สร้างรหัส';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'คอมพิวเตอร์เครื่องนี้ลงชื่อเข้าใช้ระบบโทรศัพท์นี้ด้วย $account อยู่แล้ว หากดำเนินการต่อ การลงชื่อเข้าใช้นั้นจะถูกแทนที่';
  }

  @override
  String get desktopFaxBackgroundOff => 'งานพิมพ์จะรออยู่ในคิวการพิมพ์จนกว่าคุณจะเปิด NeoPBX';

  @override
  String get desktopFaxBackgroundSwitch => 'เปิด NeoPBX เมื่อมีการพิมพ์';

  @override
  String get desktopFaxNotSaved => 'บันทึกการตั้งค่าเครื่องพิมพ์ไม่ได้ โปรดตั้งค่าเครื่องพิมพ์อีกครั้ง';

  @override
  String get desktopFaxPopupAdd => 'เพิ่มหน้า';

  @override
  String get desktopFaxPopupAnother => 'มีงานพิมพ์เข้ามาอีกงาน';

  @override
  String get desktopFaxPopupCancelled => 'ยกเลิกการพิมพ์แล้ว';

  @override
  String get desktopFaxPopupMore => 'ตัวเลือกเพิ่มเติม';

  @override
  String get desktopFaxPopupNotAllowed => 'บัญชีนี้ส่งแฟกซ์ไม่ได้ ไม่มีสิ่งใดถูกส่ง';

  @override
  String get desktopFaxPopupPrintout => 'งานพิมพ์';

  @override
  String get desktopFaxPopupReceiving => 'กำลังรับงานพิมพ์';

  @override
  String get desktopFaxPopupWaitingServer => 'กำลังรอระบบโทรศัพท์';

  @override
  String get desktopFaxPreviewReadyOff => 'งานพิมพ์จะแสดงช้าลงประมาณหนึ่งวินาที';

  @override
  String get desktopFaxPreviewReadySwitch => 'เตรียมตัวอย่างแฟกซ์ไว้ล่วงหน้า';

  @override
  String get desktopFaxPrintoutsLostOne => 'งานพิมพ์ 1 รายการหายไปเมื่อ NeoPBX ปิด พิมพ์อีกครั้ง';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return 'งานพิมพ์ $count รายการหายไปเมื่อ NeoPBX ปิด พิมพ์อีกครั้ง';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => 'งานพิมพ์ 1 รายการรออยู่';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return 'งานพิมพ์ $count รายการรออยู่';
  }

  @override
  String get desktopFaxQuitBack => 'ย้อนกลับ';

  @override
  String get desktopFaxQuitDiscard => 'ออกและทิ้ง';

  @override
  String get desktopFaxQuitUnknown => 'อาจมีงานพิมพ์รออยู่ กลับไปตรวจสอบเครื่องพิมพ์ หรือออกและทิ้งงานพิมพ์เหล่านั้น';

  @override
  String get desktopFaxQuitWaitingOne => 'งานพิมพ์ 1 รายการรออยู่และจะถูกทิ้ง';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return 'งานพิมพ์ $count รายการรออยู่และจะถูกทิ้ง';
  }

  @override
  String get desktopFaxRefusedForeign => 'นำงานพิมพ์จากบัญชีอื่นออกแล้ว NeoPBX Fax รับงานพิมพ์จากบัญชีของคุณเท่านั้น';

  @override
  String get desktopFaxRefusedFull => 'ไม่ได้รับงานพิมพ์: มีหน้ารออยู่มากเกินไป ส่งหรือยกเลิกก่อน';

  @override
  String get desktopFaxRemove => 'ลบเครื่องพิมพ์';

  @override
  String get desktopFaxSettingsTitle => 'เครื่องพิมพ์แฟกซ์';

  @override
  String get desktopFaxSetup => 'ตั้งค่าเครื่องพิมพ์';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'หากต้องการพิมพ์ในเบื้องหลัง ให้เปิด NeoPBX ใหม่โดยไม่ใช้สิทธิ์ผู้ดูแลระบบ';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name พร้อมแล้ว';
  }

  @override
  String get desktopFaxStateBusy => 'กำลังตั้งค่าเครื่องพิมพ์';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'เครื่องพิมพ์แฟกซ์กำลังใช้งานอยู่บน $host';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name ทำงานได้เหมือนเดิม ผู้ดูแลระบบจะตั้งค่าอีกครั้งเพื่อให้การอัปเดตเสร็จสมบูรณ์';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'มีเครื่องพิมพ์อื่นในคอมพิวเตอร์นี้ใช้ชื่อของเครื่องพิมพ์แฟกซ์อยู่แล้ว ผู้ดูแลระบบจะเปลี่ยนชื่อหรือลบเครื่องพิมพ์นั้น แล้วตั้งค่าเครื่องพิมพ์แฟกซ์';

  @override
  String get desktopFaxStateNeedsAdmin => 'บัญชีของคุณเพิ่มเครื่องพิมพ์ไม่ได้ ผู้ดูแลระบบอนุญาตได้หนึ่งครั้ง';

  @override
  String get desktopFaxStateNoSpooler => 'คอมพิวเตอร์นี้ไม่มีระบบการพิมพ์ ติดตั้ง CUPS เพื่อใช้เครื่องพิมพ์แฟกซ์';

  @override
  String get desktopFaxStatePolicyOff => 'ผู้ดูแลระบบปิดเครื่องพิมพ์แฟกซ์แล้ว';

  @override
  String get desktopFaxStatePortTaken =>
      'โปรแกรมอื่นกำลังใช้พอร์ตของเครื่องพิมพ์แฟกซ์ ตั้งค่าเครื่องพิมพ์เพื่อย้ายไปยังพอร์ตที่ว่าง';

  @override
  String get desktopFaxStateProfileMismatch =>
      'เครื่องพิมพ์แฟกซ์ใช้โฟลเดอร์ที่ NeoPBX เก็บข้อมูลไม่ได้ ติดต่อผู้ดูแลระบบ';

  @override
  String desktopFaxStateReady(String name) {
    return '$name พร้อมแล้ว งานพิมพ์จะรอในคิวพิมพ์ระหว่างที่ NeoPBX ปิดอยู่';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'ผู้ดูแลระบบต้องตั้งค่าเครื่องพิมพ์แฟกซ์ใหม่อีกครั้ง';

  @override
  String get desktopFaxStateSignedOut => 'เครื่องพิมพ์จะปรากฏเมื่อคุณลงชื่อเข้าใช้ระบบโทรศัพท์ที่คุณส่งแฟกซ์ได้';

  @override
  String desktopFaxStateStuck(String name) {
    return 'บัญชีของคุณไม่สามารถลบ $name ได้ ขอให้ผู้ดูแลระบบลบเครื่องพิมพ์นี้ในการตั้งค่าเครื่องพิมพ์ของคอมพิวเตอร์เครื่องนี้';
  }

  @override
  String get desktopFaxStorage => 'เครื่องพิมพ์แฟกซ์เข้าถึงพวงกุญแจไม่ได้ ปลดล็อกแล้วลองอีกครั้ง';

  @override
  String get desktopFaxUnavailable =>
      'เครื่องพิมพ์แฟกซ์ไม่พร้อมใช้งาน ตรวจสอบเครื่องพิมพ์ของคอมพิวเตอร์นี้แล้วลองอีกครั้ง';

  @override
  String get desktopFaxUnreadable => 'อ่านงานพิมพ์ไม่ได้ พิมพ์อีกครั้ง';

  @override
  String get desktopIncomingTitle => 'สายเรียกเข้า';

  @override
  String get desktopKeepInTray => 'ทำงานต่อในถาดระบบเมื่อปิดหน้าต่าง';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => 'เว้นวรรค';

  @override
  String get desktopLinkEmergency => 'นี่คือหมายเลขฉุกเฉิน ตรวจสอบก่อนโทร';

  @override
  String desktopLinkFrom(String scheme) {
    return 'จากลิงก์ $scheme';
  }

  @override
  String get desktopLinkNoSystem => 'เพิ่มระบบโทรศัพท์ก่อน แล้วเปิดลิงก์อีกครั้ง';

  @override
  String get desktopLinkPrefill => 'ใส่ลงในแป้นกด';

  @override
  String get desktopLinkTitle => 'โทรจากลิงก์โทรศัพท์';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX ไม่ได้เขียนบันทึก เพราะทำให้โฟลเดอร์นี้เป็นส่วนตัวไม่ได้ ลบโฟลเดอร์ แล้วเริ่ม NeoPBX ใหม่';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX ไม่ได้เขียนบันทึก เพราะเขียนลงในโฟลเดอร์นี้ไม่ได้ ตรวจสอบพื้นที่ว่างในดิสก์ แล้วเริ่ม NeoPBX ใหม่';

  @override
  String get desktopMicText =>
      'NeoPBX ต้องใช้ไมโครโฟนเพื่อโทรออกและรับสาย อนุญาตไมโครโฟนให้ NeoPBX ในการตั้งค่าของคอมพิวเตอร์ แล้วกลับมา';

  @override
  String get desktopMoveBack => 'ย้ายกลับมาที่คอมพิวเตอร์เครื่องนี้';

  @override
  String get desktopNameOnComputer => 'ชื่อบนคอมพิวเตอร์เครื่องนี้';

  @override
  String get desktopNotifyPermissionOff => 'การแจ้งเตือนปิดอยู่ในการตั้งค่าของคอมพิวเตอร์';

  @override
  String get desktopOfflineTitle => 'ติดต่อเซิร์ฟเวอร์ไม่ได้';

  @override
  String get desktopOpenLinks => 'เปิดลิงก์โทรศัพท์ (tel:, callto: และ sip:) ด้วย NeoPBX';

  @override
  String get desktopOpenLogFolder => 'เปิดโฟลเดอร์บันทึก';

  @override
  String get desktopOpenSystemSettings => 'เปิดการตั้งค่าระบบ';

  @override
  String get desktopPaperFailed => 'อ่านเครื่องพิมพ์ของคอมพิวเตอร์นี้ไม่ได้';

  @override
  String desktopPaperRefused(String printers) {
    return 'ผู้ดูแลระบบนำ $printers ออกแล้ว ปิดแล้วเปิดตัวเลือกนี้เพื่อให้ใช้ได้อีกครั้ง';
  }

  @override
  String get desktopPaperSwitch => 'พิมพ์แฟกซ์ที่ได้รับบนเครื่องพิมพ์ของคอมพิวเตอร์นี้';

  @override
  String get desktopPasskeyNone => 'ไม่พบพาสคีย์สำหรับระบบโทรศัพท์นี้บนคอมพิวเตอร์เครื่องนี้';

  @override
  String get desktopPhoneLinks => 'เปิดลิงก์โทรศัพท์ด้วย NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'อ่านนโยบายบนคอมพิวเตอร์เครื่องนี้ไม่ได้: $reason เครื่องพิมพ์แฟกซ์และการเริ่มเมื่อลงชื่อเข้าใช้จะปิดอยู่จนกว่าจะอ่านได้';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'อ่านนโยบายบนคอมพิวเตอร์เครื่องนี้ไม่ได้: $reason สิ่งที่ตั้งไว้ครั้งล่าสุดยังมีผลอยู่';
  }

  @override
  String get desktopPolicyNote => 'ผู้ดูแลระบบของคุณตั้งค่าบางรายการไว้สำหรับคอมพิวเตอร์เครื่องนี้';

  @override
  String get desktopPolicyReasonJson => 'ไฟล์ไม่ใช่ JSON ที่ถูกต้อง';

  @override
  String get desktopPolicyReasonLink => 'ไฟล์เป็นลิงก์';

  @override
  String get desktopPolicyReasonOther => 'ตรวจสอบไม่ได้';

  @override
  String get desktopPolicyReasonOwner => 'เจ้าของไม่ใช่ผู้ดูแลระบบ';

  @override
  String get desktopPolicyReasonSize => 'ไฟล์ใหญ่เกินไป';

  @override
  String get desktopPolicyReasonUnchecked => 'ตรวจสอบไฟล์บนคอมพิวเตอร์เครื่องนี้ไม่ได้';

  @override
  String get desktopPolicyReasonWritable => 'บัญชีอื่นแก้ไขไฟล์หรือโฟลเดอร์ได้';

  @override
  String desktopPolicyRefused(String reason) {
    return 'พบไฟล์นโยบาย แต่ไม่ได้ใช้: $reason';
  }

  @override
  String get desktopPolicySet => 'ผู้ดูแลระบบของคุณตั้งค่าไว้';

  @override
  String desktopPopupOn(String line) {
    return 'ที่ $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'การวางสายยังไปไม่ถึงเซิร์ฟเวอร์ อีกฝ่ายจึงอาจยังเชื่อมต่ออยู่ ถ้า NeoPBX ยังทำงานต่อ ระบบจะส่งการวางสายทันทีที่เซิร์ฟเวอร์กลับมา';

  @override
  String get desktopRecoveryText =>
      'แต่ละรหัสใช้ลงชื่อเข้าใช้ได้หนึ่งครั้งหากคุณใช้คอมพิวเตอร์เครื่องนี้ไม่ได้อีก เก็บไว้ในที่ปลอดภัย คุณจะเห็นรหัสเหล่านี้เฉพาะตอนนี้';

  @override
  String get desktopRemoveFromComputer => 'นำออกจากคอมพิวเตอร์เครื่องนี้';

  @override
  String get desktopRingDevice => 'เสียงเรียกเข้าออกที่';

  @override
  String get desktopRingDeviceGone => 'ไม่ได้เชื่อมต่อ: ดังที่เอาต์พุตของคอมพิวเตอร์';

  @override
  String get desktopRingNeedsMicrophone =>
      'หากต้องการให้เสียงเรียกเข้าดังที่ชุดหูฟัง NeoPBX ต้องได้รับสิทธิ์ใช้ไมโครโฟน';

  @override
  String get desktopRingToneSystem => 'ค่าเริ่มต้น';

  @override
  String get desktopSameAsComputer => 'เหมือนคอมพิวเตอร์';

  @override
  String get desktopSearchAccount => 'บัญชี เซิร์ฟเวอร์ ที่อยู่';

  @override
  String get desktopSearchBrowser => 'URL CRM เว็บไซต์ เบราว์เซอร์ ผู้โทร';

  @override
  String get desktopSearchChat => 'แชต ตัวอย่าง ความเป็นส่วนตัว การแจ้งเตือน';

  @override
  String get desktopSearchClipboard => 'คลิปบอร์ด วาง หมายเลข';

  @override
  String get desktopSearchDock => 'จอภาพ หน้าจอ จัดชิด ตำแหน่ง';

  @override
  String get desktopSearchLogout => 'ออกจากระบบ ตัดการเชื่อมต่อ';

  @override
  String get desktopSearchPrinter => 'เครื่องพิมพ์ พิมพ์ แฟกซ์ คิว';

  @override
  String get desktopSearchShortcut => 'ทางลัด แป้นพิมพ์ลัด ปุ่มลัด';

  @override
  String get desktopSearchSound => 'เสียงเรียกเข้า ลำโพง หูฟัง เอาต์พุต อุปกรณ์เสียง';

  @override
  String get desktopSearchStartup => 'เริ่มต้นอัตโนมัติ เข้าสู่ระบบ';

  @override
  String get desktopSearchStatus => 'สถานะ พร้อมใช้งาน ห้ามรบกวน';

  @override
  String get desktopSearchSupport => 'สนับสนุน ช่วยเหลือ แก้ไขปัญหา บันทึก';

  @override
  String get desktopSearchTheme => 'ธีม สี การแสดงผล โหมดกลางคืน';

  @override
  String get desktopSearchTray => 'ถาด เบื้องหลัง ปิดหน้าต่าง';

  @override
  String get desktopSessionsEndThisComputer =>
      'การดำเนินการนี้จะออกจากระบบคอมพิวเตอร์เครื่องนี้จากระบบโทรศัพท์นี้ คุณลงชื่อเข้าใช้ใหม่ได้ภายหลัง';

  @override
  String get desktopSessionsThisComputer => 'คอมพิวเตอร์เครื่องนี้';

  @override
  String get desktopSettingsKeyboard => 'แป้นพิมพ์ลัด';

  @override
  String get desktopSettingsNoMatch => 'ไม่มีการตั้งค่าที่ตรงกับการค้นหา';

  @override
  String get desktopSettingsSearch => 'ค้นหาการตั้งค่า';

  @override
  String get desktopSettingsSound => 'เสียง';

  @override
  String get desktopSetupPasskey => 'ใช้พาสคีย์บนคอมพิวเตอร์เครื่องนี้';

  @override
  String get desktopShortcutCallSelection => 'โทรหาหมายเลขที่เลือก';

  @override
  String get desktopShortcutCopy => 'คัดลอกหมายเลขในโปรแกรมใดก็ได้แล้วกดทางลัด';

  @override
  String get desktopShortcutInvalid =>
      'ปุ่มลัดนี้ใช้ไม่ได้ ใช้ปุ่มปรับแต่ง เช่น Ctrl, Alt หรือ Shift ร่วมกับปุ่มหนึ่งปุ่ม เช่น Ctrl+Shift+D';

  @override
  String get desktopShortcutNone => 'ไม่มี';

  @override
  String get desktopShortcutPress => 'กดปุ่ม หรือกด Backspace เพื่อไม่ใช้';

  @override
  String get desktopShortcutSelect => 'เลือกหมายเลขในโปรแกรมใดก็ได้แล้วกดทางลัด';

  @override
  String get desktopShortcutTaken => 'โปรแกรมอื่นใช้ปุ่มลัดนี้อยู่ เลือกปุ่มอื่น';

  @override
  String get desktopShortcutWayland => 'เดสก์ท็อปนี้ไม่ให้แอปใช้ทางลัดขณะที่โปรแกรมอื่นอยู่ด้านหน้า';

  @override
  String get desktopShortcutsTitle => 'แป้นพิมพ์';

  @override
  String get desktopSignOutComputer => 'ออกจากระบบบนคอมพิวเตอร์เครื่องนี้';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'คุณจะไม่ได้รับสายจาก $name บนคอมพิวเตอร์เครื่องนี้จนกว่าจะลงชื่อเข้าใช้อีกครั้ง';
  }

  @override
  String get desktopSignOutSystem => 'ออกจากระบบโทรศัพท์นี้';

  @override
  String get desktopStartAtSignIn => 'เริ่ม NeoPBX เมื่อคุณลงชื่อเข้าใช้คอมพิวเตอร์เครื่องนี้';

  @override
  String get desktopStartTitle => 'การเริ่มและลิงก์โทรศัพท์';

  @override
  String get desktopStartup => 'เริ่มเมื่อเข้าสู่ระบบ';

  @override
  String get desktopStripAskBeforeCall => 'ถามก่อนโทรจากแถบ';

  @override
  String desktopStripCallPerson(String name) {
    return 'โทรหา $name ไหม';
  }

  @override
  String get desktopStripEdge => 'ขอบหน้าจอ';

  @override
  String get desktopStripEdgeLeft => 'ซ้าย';

  @override
  String get desktopStripEdgeRight => 'ขวา';

  @override
  String get desktopStripFold => 'พับเก็บ';

  @override
  String get desktopStripMacCovers => 'macOS ไม่เว้นขอบหน้าจอไว้ให้แอป หน้าต่างอื่นจึงอาจอยู่ใต้ NeoPBX ได้';

  @override
  String get desktopStripNoDock => 'เดสก์ท็อปนี้ไม่ให้แอปมีพื้นที่ที่ขอบหน้าจอ NeoPBX จึงเปิดเป็นหน้าต่างปกติ';

  @override
  String get desktopStripOpen => 'เปิด';

  @override
  String get desktopStripSearch => 'ชื่อหรือหมายเลข';

  @override
  String desktopTrayCall(String name) {
    return 'โทรหา $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'โทรจาก $system';
  }

  @override
  String get desktopTrayInCall => 'อยู่ในสาย';

  @override
  String get desktopTrayKeepRunning => 'ทำงานต่อ';

  @override
  String get desktopTrayQuit => 'ออก';

  @override
  String get desktopTrayReady => 'พร้อมโทร';

  @override
  String get desktopTrayRinging => 'มีสายเรียกเข้า';

  @override
  String get desktopTraySettings => 'การตั้งค่า…';

  @override
  String get desktopTrayShow => 'แสดง NeoPBX';

  @override
  String get desktopUpdateBadSignature => 'การอัปเดตไม่ผ่านการตรวจสอบ: ลายเซ็นไม่ใช่ของ NeoPBX ไม่มีการติดตั้งสิ่งใด';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'เวอร์ชัน $version ออกแล้ว ผู้ดูแลระบบของคุณเป็นผู้ติดตั้งบนคอมพิวเตอร์เครื่องนี้';
  }

  @override
  String get desktopUpdateByItself => 'ติดตั้งอัปเดตเมื่อไม่ได้ใช้ NeoPBX';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX ค้นหาการอัปเดตไม่ได้ จะลองค้นหาอีกครั้งภายหลัง';

  @override
  String desktopUpdateFailed(String version) {
    return 'ติดตั้งเวอร์ชัน $version ไม่ได้ NeoPBX ยังทำงานต่อเหมือนเดิม';
  }

  @override
  String get desktopUpdateFailedShort => 'อัปเดตไม่สำเร็จ';

  @override
  String desktopUpdateInstall(String version) {
    return 'ติดตั้งเวอร์ชัน $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'การติดตั้งซอฟต์แวร์ก่อนหน้านี้บนคอมพิวเตอร์เครื่องนี้ถูกตัดขาด ผู้ดูแลระบบต้องเรียกใช้ “sudo dpkg --configure -a” ก่อนจึงจะติดตั้งการอัปเดตได้';

  @override
  String get desktopUpdateLocked => 'ขณะนี้มีโปรแกรมอื่นกำลังติดตั้งซอฟต์แวร์ ลองอัปเดตอีกครั้งในภายหลัง';

  @override
  String get desktopUpdateNoSpace => 'คอมพิวเตอร์เครื่องนี้มีพื้นที่ว่างไม่พอสำหรับการอัปเดต';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX แทนที่ตัวเองในโฟลเดอร์ของมันไม่ได้ ย้าย AppImage ไปไว้ในโฟลเดอร์ที่คุณแก้ไขได้เพื่อรับอัปเดต';

  @override
  String get desktopUpdateOthersOpen =>
      'มีคนอื่นเปิด NeoPBX อยู่บนคอมพิวเตอร์เครื่องนี้ ติดตั้งอัปเดตหลังจากที่เขาปิดแล้ว';

  @override
  String desktopUpdateReady(String version) {
    return 'เวอร์ชัน $version พร้อมแล้ว NeoPBX จะเริ่มใหม่เพื่อใช้เวอร์ชันนี้';
  }

  @override
  String get desktopUpdateRestart => 'เริ่มใหม่ตอนนี้';

  @override
  String get desktopUpdateWaiting =>
      'มีการอัปเดต NeoPBX ดำเนินอยู่แล้วบนคอมพิวเตอร์เครื่องนี้ จะติดตั้งเมื่อปิด NeoPBX ที่นั่นแล้ว';

  @override
  String get desktopUpdateWaitsFax => 'แฟกซ์ยังส่งไปที่ระบบโทรศัพท์ไม่เสร็จ เริ่มใหม่เมื่อส่งถึงแล้ว';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX ต้องใช้ไมโครโฟนเพื่ออัดคำทักทาย อนุญาตไมโครโฟนให้ NeoPBX ในการตั้งค่าของคอมพิวเตอร์ แล้วลองอีกครั้ง';

  @override
  String get desktopWindowMaximize => 'ขยายใหญ่สุด';

  @override
  String get desktopWindowMinimize => 'ย่อเล็กสุด';

  @override
  String get desktopWindowRestore => 'คืนค่าขนาด';

  @override
  String dialCallAgain(String name, String number) {
    return 'โทรหา $name อีกครั้ง, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'โทรหา $name';
  }

  @override
  String get dialErase => 'ลบอักขระสุดท้าย';

  @override
  String dialExtension(String number) {
    return 'เบอร์ภายใน $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'โทร โดยกรอก $name';
  }

  @override
  String get dialHash => 'สี่เหลี่ยม';

  @override
  String get dialNothingTyped => 'ยังไม่ได้พิมพ์';

  @override
  String get dialPad => 'แป้นหมุนหมายเลข';

  @override
  String get dialPaste => 'วาง';

  @override
  String get dialPasteNotANumber => 'ข้อความนี้ไม่มีหมายเลขโทรศัพท์';

  @override
  String get dialPlaceholder => 'พิมพ์ชื่อหรือหมายเลข';

  @override
  String get dialPlus => 'เพิ่มเครื่องหมายบวก';

  @override
  String get dialSmartPasteCallCopied => 'โทรหาหมายเลขที่คัดลอกไว้';

  @override
  String get dialSmartPasteLabel => 'หมายเลขจากคลิปบอร์ด';

  @override
  String get dialStar => 'ดอกจัน';

  @override
  String get errorAddressBlocked => 'คำขอจากที่อยู่ของคุณถูกบล็อก';

  @override
  String get errorCertificateAuthority => 'อุปกรณ์นี้ไม่เชื่อถือหน่วยงานที่ออกใบรับรองของที่อยู่นี้ แอปจึงไม่เชื่อมต่อ';

  @override
  String get errorCertificateExpired => 'ใบรับรองของที่อยู่นี้หมดอายุหรือยังไม่เริ่มใช้ได้ แอปจึงไม่เชื่อมต่อ';

  @override
  String get errorCertificateManaged =>
      'หากองค์กรของคุณมีหน่วยงานออกใบรับรองของตนเอง ผู้ดูแลระบบจะเพิ่มให้ NeoPBX ในการจัดการอุปกรณ์';

  @override
  String get errorCertificateName => 'ใบรับรองที่ที่อยู่นี้เป็นของเซิร์ฟเวอร์อื่น แอปจึงไม่เชื่อมต่อ';

  @override
  String get errorNetwork => 'เชื่อมต่อเซิร์ฟเวอร์ไม่ได้ ตรวจสอบการเชื่อมต่อแล้วลองอีกครั้ง';

  @override
  String get errorNoPermission => 'คุณไม่มีสิทธิ์ทำสิ่งนี้ โปรดติดต่อผู้ดูแลระบบ';

  @override
  String get errorRateLimited => 'คำขอมากเกินไป รอสักครู่แล้วลองอีกครั้ง';

  @override
  String get errorServer => 'เกิดข้อผิดพลาดบนเซิร์ฟเวอร์ ลองอีกครั้ง';

  @override
  String get errorTryAgain => 'ลองอีกครั้ง';

  @override
  String get faxActionFailed => 'ไม่สำเร็จ ลองอีกครั้ง';

  @override
  String get faxAllBoxes => 'ทั้งหมด';

  @override
  String get faxAnswer => 'ตอบกลับทางแฟกซ์';

  @override
  String get faxApiNoExtension => 'คุณต้องมีหมายเลขต่อเพื่อส่งแฟกซ์';

  @override
  String get faxApiNumberNotAllowed =>
      'เบอร์ภายในของคุณโทรหาหมายเลขนี้ไม่ได้ จึงส่งแฟกซ์ถึงหมายเลขนี้ไม่ได้ด้วย ถามผู้ดูแลระบบ';

  @override
  String get faxApiNumberUnreachable => 'ไม่มีสายใดถึงหมายเลขนี้ ตรวจสอบหมายเลขหรือถามผู้ดูแลระบบ';

  @override
  String get faxApiPagesBusy => 'เซิร์ฟเวอร์กำลังวาดหน้าแฟกซ์จำนวนมาก ลองอีกครั้งในอีกไม่กี่วินาที';

  @override
  String get faxApiRecipientEmergency => 'แฟกซ์จะไม่ส่งไปยังหมายเลขฉุกเฉิน ให้โทรหาหมายเลขนั้นแทน';

  @override
  String get faxApiRecipientHelpLine => 'แฟกซ์จะไม่ส่งไปยังสายด่วนช่วยเหลือ ให้โทรหาหมายเลขนั้นแทน';

  @override
  String get faxApiRecipientInternal => 'หมายเลขภายในนี้ไม่ใช่กล่องแฟกซ์ ใส่หมายเลขแฟกซ์';

  @override
  String get faxApiRecipientOwnBox => 'นี่คือหมายเลขของกล่องเอง ใส่หมายเลขแฟกซ์ของผู้รับ';

  @override
  String get faxBack => 'กลับไปที่แฟกซ์';

  @override
  String get faxCall => 'โทร';

  @override
  String faxCancelMessage(String name) {
    return 'จะไม่ส่งแฟกซ์ถึง $name หน้าที่ส่งไปแล้วยังอยู่กับผู้รับ';
  }

  @override
  String get faxCancelTitle => 'หยุดแฟกซ์นี้ไหม';

  @override
  String get faxCancelled => 'หยุดแฟกซ์แล้ว';

  @override
  String get faxCover => 'หน้าปก';

  @override
  String get faxDelete => 'ลบ';

  @override
  String get faxDeleteAsk => 'ลบ…';

  @override
  String get faxDeleteMessage => 'แฟกซ์จะถูกลบสำหรับทุกคนที่อ่านกล่องนี้';

  @override
  String faxDeleteTitle(String name) {
    return 'ลบแฟกซ์กับ $name ไหม';
  }

  @override
  String get faxDeleted => 'ลบแฟกซ์แล้ว';

  @override
  String get faxDocuments => 'เอกสาร';

  @override
  String get faxDownloadPdf => 'ดาวน์โหลดเป็น PDF';

  @override
  String get faxErrorBarred => 'หมายเลขต่อนี้ไม่ได้รับอนุญาตให้โทรหาหมายเลขนั้น';

  @override
  String get faxErrorBlocked => 'หมายเลขถูกบล็อก';

  @override
  String get faxErrorBusy => 'สายไม่ว่าง';

  @override
  String get faxErrorCallLimit => 'ถึงขีดจำกัดการโทรของหมายเลขภายในของผู้ส่งแล้ว';

  @override
  String get faxErrorCancelled => 'ยกเลิกแฟกซ์แล้ว';

  @override
  String get faxErrorDocumentError => 'อ่านเอกสารแฟกซ์ไม่ได้';

  @override
  String get faxErrorFailed => 'แฟกซ์ล้มเหลว';

  @override
  String get faxErrorFaxFailed => 'เครื่องแฟกซ์ส่งแฟกซ์ไม่สำเร็จ';

  @override
  String get faxErrorHungUp => 'อีกฝ่ายวางสายระหว่างแฟกซ์';

  @override
  String get faxErrorIncomplete => 'หน้าไม่ได้มาถึงครบทุกหน้า';

  @override
  String get faxErrorInterrupted => 'เซิร์ฟเวอร์เริ่มใหม่ระหว่างส่งแฟกซ์';

  @override
  String faxErrorLineDropped(String page) {
    return 'สายหลุดที่หน้า $page';
  }

  @override
  String get faxErrorMaybeSent =>
      'เซิร์ฟเวอร์เริ่มใหม่ระหว่างส่งแฟกซ์นี้ แฟกซ์จึงอาจถึงผู้รับแล้ว ตรวจสอบกับผู้รับก่อนส่งอีกครั้ง';

  @override
  String get faxErrorNegotiationFailed => 'เครื่องแฟกซ์ตกลงวิธีส่งกันไม่ได้';

  @override
  String get faxErrorNoAnswer => 'ไม่มีผู้รับสาย';

  @override
  String get faxErrorNoExtension => 'ผู้ส่งไม่มีหมายเลขต่อ';

  @override
  String get faxErrorNoPages => 'ไม่มีหน้าใดมาถึง';

  @override
  String get faxErrorNoRoute => 'ไม่มีกฎสายออกที่ครอบคลุมหมายเลขนี้';

  @override
  String get faxErrorNotAFax => 'หมายเลขนี้ไม่ได้รับสายเป็นเครื่องแฟกซ์';

  @override
  String get faxErrorRecipientInvalid => 'ส่งแฟกซ์ไปยังหมายเลขนี้ไม่ได้';

  @override
  String get faxErrorRefused => 'สายที่โทรหาหมายเลขนี้ถูกปฏิเสธ';

  @override
  String get faxErrorSenderLeft => 'ผู้ส่งไม่มีสิทธิ์ส่งจากกล่องนี้อีกแล้ว';

  @override
  String get faxErrorTimeout => 'แฟกซ์ใช้เวลานานเกินไป';

  @override
  String get faxErrorTooLarge => 'แฟกซ์ใหญ่เกินกว่าจะเก็บไว้';

  @override
  String get faxErrorTransmissionFailed => 'หน้าส่งผ่านไม่สมบูรณ์';

  @override
  String get faxErrorTrunksFailed => 'ไม่มีทรังก์ใดรับสายได้';

  @override
  String get faxErrorUnavailable => 'ติดต่อหมายเลขไม่ได้';

  @override
  String get faxErrorUnknownNumber => 'ไม่มีหมายเลขนี้';

  @override
  String faxFileDown(String name) {
    return 'ย้าย $name ลง';
  }

  @override
  String faxFileRemove(String name) {
    return 'นำ $name ออก';
  }

  @override
  String faxFileUp(String name) {
    return 'เลื่อน $name ขึ้น';
  }

  @override
  String get faxFiles => 'ไฟล์';

  @override
  String get faxForward => 'ส่งต่อทางอีเมล…';

  @override
  String faxForwardDomains(String domains) {
    return 'เฉพาะที่อยู่ที่ $domains เท่านั้น';
  }

  @override
  String get faxForwardPlaceholder => 'name@example.com';

  @override
  String get faxForwardSend => 'ส่งต่อ';

  @override
  String get faxForwardTitle => 'ส่งต่อทางอีเมล';

  @override
  String get faxForwardTo => 'ถึง';

  @override
  String get faxForwardedOne => 'กำลังส่งแฟกซ์ทางอีเมล';

  @override
  String get faxFrom => 'จาก';

  @override
  String get faxLeftMinute => 'เหลือประมาณ 1 นาที';

  @override
  String faxLeftMinutes(String count) {
    return 'เหลือประมาณ $count นาที';
  }

  @override
  String get faxLeftSeconds => 'เหลือไม่กี่วินาที';

  @override
  String get faxLeftUnderMinute => 'เหลือไม่ถึงหนึ่งนาที';

  @override
  String get faxLoadFailed => 'โหลดแฟกซ์ไม่ได้';

  @override
  String get faxMarkUnread => 'ทำเครื่องหมายว่ายังไม่อ่าน';

  @override
  String faxMore(String name) {
    return 'เพิ่มเติมสำหรับแฟกซ์กับ $name';
  }

  @override
  String get faxMyBox => 'ส่วนตัว';

  @override
  String get faxNew => 'แฟกซ์ใหม่';

  @override
  String get faxNewTo => 'แฟกซ์ใหม่ถึงหมายเลขนี้';

  @override
  String get faxNoBoxText => 'ขอกล่องแฟกซ์จากผู้ดูแลระบบ';

  @override
  String get faxNoBoxTitle => 'ไม่มีกล่องแฟกซ์';

  @override
  String get faxNoCamera => 'อุปกรณ์นี้ไม่มีกล้องสำหรับสแกน';

  @override
  String get faxNoPictures => 'เซิร์ฟเวอร์นี้แสดงหน้าไม่ได้ ดาวน์โหลด PDF เพื่ออ่านแฟกซ์';

  @override
  String get faxNone => 'ยังไม่มีแฟกซ์';

  @override
  String get faxNoneFound => 'ไม่มีแฟกซ์ที่ตรงกัน';

  @override
  String get faxNote => 'บันทึกบนหน้าปก';

  @override
  String get faxNotePlaceholder => 'บันทึกถึงผู้รับ';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'ไม่ได้ส่งแฟกซ์ถึง $name $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'ส่งแฟกซ์ถึง $name แล้ว';
  }

  @override
  String faxPage(String page) {
    return 'หน้า $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'หน้า $page จาก $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count หน้า';
  }

  @override
  String faxPagesOther(String count) {
    return '$count หน้า';
  }

  @override
  String get faxPagesStrip => 'หน้า';

  @override
  String get faxPhotos => 'รูปภาพ';

  @override
  String get faxPreview => 'หน้าตามที่ผู้รับจะได้รับ';

  @override
  String get faxPreviewEmpty => 'เพิ่มเอกสารหรือหน้าปกเพื่อดูหน้า';

  @override
  String get faxPreviewLoading => 'กำลังเตรียมหน้า';

  @override
  String get faxPreviewTo => 'พิมพ์หมายเลขแฟกซ์หรือชื่อเพื่อเริ่ม';

  @override
  String get faxPrint => 'พิมพ์';

  @override
  String get faxPrintAgain => 'พิมพ์อีกครั้ง';

  @override
  String faxPrintCancelled(String printer) {
    return 'ไม่ได้พิมพ์: $printer ถูกลบออกแล้ว';
  }

  @override
  String get faxPrintElsewhere => 'พิมพ์ที่เครื่องพิมพ์อื่น';

  @override
  String get faxPrintElsewhereNone => 'ไม่มีเครื่องพิมพ์อื่นที่พร้อมใช้งาน';

  @override
  String faxPrintFailed(String printer) {
    return 'ไม่ได้พิมพ์ที่ $printer';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'พิมพ์ที่ $printer แล้ว';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'กำลังพิมพ์ที่ $printer';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'อาจพิมพ์ที่ $printer ไปแล้ว ตรวจดูที่นั่นก่อนพิมพ์อีกครั้ง';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'กำลังรอ $printer';
  }

  @override
  String get faxPrintoutsDiscard => 'ทิ้ง';

  @override
  String get faxPrintoutsDiscardMessage => 'งานพิมพ์จะถูกลบออกจากคอมพิวเตอร์นี้ พิมพ์อีกครั้งเพื่อส่ง';

  @override
  String get faxPrintoutsDiscardTitleOne => 'ทิ้งงานพิมพ์ที่รออยู่หรือไม่';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'ทิ้งงานพิมพ์ที่รออยู่ $count รายการหรือไม่';
  }

  @override
  String get faxPrintoutsJoin => 'เพิ่มหน้าลงในแฟกซ์นี้';

  @override
  String faxPrintoutsMoreOne(String count) {
    return 'งานพิมพ์อีก $count รายการรออยู่';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return 'งานพิมพ์อีก $count รายการรออยู่';
  }

  @override
  String get faxPrintoutsOpen => 'เปิด';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return 'งานพิมพ์ $count รายการรออยู่ตั้งแต่ $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return 'งานพิมพ์ $count รายการรออยู่ตั้งแต่ $time';
  }

  @override
  String get faxProgressConnected => 'เชื่อมต่อแล้ว';

  @override
  String get faxProgressDialling => 'กำลังโทรออก';

  @override
  String faxProgressFailed(String reason) {
    return 'ส่งไม่สำเร็จ $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'รับไม่สำเร็จ $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'กำลังรับหน้า $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason จะลองใหม่เวลา $time ($attempt จาก $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'กำลังส่งหน้า $page จาก $pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'กำลังส่งหน้า $page จาก $pages';
  }

  @override
  String get faxProgressWaiting => 'รอส่ง';

  @override
  String get faxReasonBusy => 'สายไม่ว่าง';

  @override
  String get faxReasonCallLimit => 'ถึงขีดจำกัดการโทร';

  @override
  String get faxReasonFailed => 'ล้มเหลว';

  @override
  String get faxReasonFaxFailed => 'เครื่องแฟกซ์สื่อสารกันไม่ได้';

  @override
  String get faxReasonHungUp => 'อีกฝ่ายวางสาย';

  @override
  String get faxReasonNoAnswer => 'ไม่มีผู้รับสาย';

  @override
  String get faxReasonTimeout => 'ใช้เวลานานเกินไป';

  @override
  String get faxReasonTrunksFailed => 'ไม่มีสายว่าง';

  @override
  String get faxReasonUnavailable => 'ติดต่อไม่ได้';

  @override
  String get faxReceived => 'ได้รับ';

  @override
  String get faxRefuseCorrupt => 'อ่านไฟล์ไม่ได้ เปิดไฟล์ บันทึกเป็น PDF ใหม่ แล้วเพิ่มอีกครั้ง';

  @override
  String get faxRefuseFailed => 'เตรียมแฟกซ์ไม่ได้ ลองอีกครั้งในอีกสักครู่';

  @override
  String get faxRefuseNoExtension => 'คุณต้องมีเบอร์ภายในเพื่อส่งแฟกซ์ ขอจากผู้ดูแลระบบ';

  @override
  String get faxRefuseNumber => 'นี่ไม่ใช่หมายเลขแฟกซ์ ตรวจสอบแล้วพิมพ์ใหม่';

  @override
  String get faxRefusePdf =>
      'เซิร์ฟเวอร์นี้อ่าน PDF ไม่ได้ เพิ่มหน้าเป็นรูปภาพ หรือขอให้ผู้ดูแลระบบติดตั้ง poppler-utils';

  @override
  String faxRefuseTooLarge(String size) {
    return 'ไฟล์ใหญ่กว่า $size ตัดบางไฟล์ออกหรือสแกนด้วยความละเอียดต่ำลง';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'แฟกซ์มีได้สูงสุด $pages หน้า ตัดหน้าออกหรือส่งเป็นสองฉบับ';
  }

  @override
  String get faxRefuseUnsupported => 'ไฟล์นี้ไม่ใช่ PDF หรือรูปภาพ บันทึกเป็น PDF แล้วเพิ่มใหม่';

  @override
  String get faxRetried => 'กำลังส่งแฟกซ์อีกครั้ง';

  @override
  String get faxScan => 'สแกน';

  @override
  String get faxScanAgain => 'ถ่ายใหม่';

  @override
  String get faxScanCrop => 'ลากมุมไปที่ขอบของหน้า';

  @override
  String faxScanName(String page) {
    return 'สแกน $page';
  }

  @override
  String get faxScanUse => 'ใช้หน้านี้';

  @override
  String get faxSearch => 'ค้นหาแฟกซ์';

  @override
  String get faxSearchPlaceholder => 'ชื่อ หมายเลข หรือหัวเรื่อง';

  @override
  String get faxSend => 'ส่งแฟกซ์';

  @override
  String get faxSendAgain => 'ส่งอีกครั้ง';

  @override
  String get faxSendNow => 'ส่ง';

  @override
  String faxSendPagesOne(String count) {
    return 'ส่ง $count หน้า';
  }

  @override
  String faxSendPagesOther(String count) {
    return 'ส่ง $count หน้า';
  }

  @override
  String get faxSent => 'ส่งแล้ว';

  @override
  String get faxShare => 'แชร์ PDF';

  @override
  String get faxStageDone => 'เสร็จแล้ว';

  @override
  String get faxStatusCancelled => 'ยกเลิกแล้ว';

  @override
  String get faxStop => 'หยุดแฟกซ์';

  @override
  String get faxSwitch => 'ข้อความเสียงหรือแฟกซ์';

  @override
  String faxTabNew(String count) {
    return 'ข้อความเสียงและแฟกซ์ ใหม่ $count รายการ';
  }

  @override
  String get faxTo => 'ถึง';

  @override
  String get faxToChange => 'เลือกผู้รับคนอื่น';

  @override
  String get faxToPlaceholder => 'หมายเลขแฟกซ์หรือชื่อ';

  @override
  String get faxUnknownNumber => 'หมายเลขที่ไม่รู้จัก';

  @override
  String get faxUnread => 'ยังไม่อ่าน';

  @override
  String forwardActiveAll(String number) {
    return 'ทุกสายไปที่ $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'สายขณะไม่ว่างไปที่ $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'สายที่ไม่ได้รับไปที่ $number';
  }

  @override
  String get forwardTurnOff => 'ปิด';

  @override
  String forwardingAllCallers(String when) {
    return '$when: ผู้โทรทั้งหมด';
  }

  @override
  String get forwardingAllCallersShort => 'ผู้โทรทั้งหมด';

  @override
  String get forwardingBoxUnknown => 'กล่องข้อความเสียงที่คุณมองไม่เห็น';

  @override
  String get forwardingBusyNow => 'ไม่ว่าง';

  @override
  String get forwardingCallerPattern => 'ผู้โทร';

  @override
  String get forwardingCallerPatternHint =>
      'หมายเลข เบอร์ภายใน anonymous หรือตัวเลขที่มี * ข้างหน้าหรือข้างท้าย เว้นว่างสำหรับผู้โทรทั้งหมด';

  @override
  String forwardingCallersLine(String pattern) {
    return 'ผู้โทร: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'ระหว่างนี้การโอนสายถูกเปลี่ยน ตอนนี้แสดงสถานะปัจจุบันแล้ว โปรดทำการเปลี่ยนแปลงอีกครั้ง';

  @override
  String get forwardingChooseBox => 'เลือกกล่องข้อความเสียง';

  @override
  String get forwardingChooseExtension => 'เลือกเบอร์ภายใน';

  @override
  String get forwardingColDays => 'วัน';

  @override
  String get forwardingDaysEvery => 'ทุกวัน';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days $from ถึง $to';
  }

  @override
  String get forwardingDaysWeekdays => 'วันจันทร์ถึงวันศุกร์';

  @override
  String get forwardingDaysWeekend => 'สุดสัปดาห์';

  @override
  String get forwardingDid => 'หมายเลขที่ถูกโทร';

  @override
  String get forwardingDidHint => 'เฉพาะสายที่โทรเข้าหมายเลขนี้ เว้นว่างสำหรับทุกสาย';

  @override
  String forwardingDidLine(String number) {
    return 'ถึง $number';
  }

  @override
  String get forwardingDndNote =>
      'ห้ามรบกวนไม่ทำให้อุปกรณ์ใดดัง สายจะไปตามกฎด้านล่างหรือสิ้นสุดลง ภายในหนึ่งชั่วโมงหลังการโทรฉุกเฉิน สายจากภายนอกจะยังดัง เพราะอาจเป็นหน่วยฉุกเฉินโทรกลับ';

  @override
  String get forwardingDuration => 'นานเท่าไร';

  @override
  String get forwardingDurationHint => 'หลังจากนั้นสถานะจะกลับเป็นสถานะก่อนหน้า';

  @override
  String get forwardingDurationNone => 'จนกว่าฉันจะเปลี่ยน';

  @override
  String get forwardingExceptionAdd => 'เพิ่มข้อยกเว้น';

  @override
  String get forwardingExceptionAddTitle => 'เพิ่มข้อยกเว้น';

  @override
  String get forwardingExceptionDelete => 'ลบ';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'ลบข้อยกเว้น $name หรือไม่ สายของข้อยกเว้นนี้จะกลับไปทำตามกฎของสถานะ';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'ลบข้อยกเว้น';

  @override
  String get forwardingExceptionDeleted => 'ลบข้อยกเว้นแล้ว';

  @override
  String get forwardingExceptionDestination => 'สายไปที่ไหน';

  @override
  String get forwardingExceptionEdit => 'แก้ไข';

  @override
  String get forwardingExceptionEditTitle => 'แก้ไขข้อยกเว้น';

  @override
  String get forwardingExceptionName => 'ชื่อ';

  @override
  String get forwardingExceptionNameHint => 'เพื่อให้หาเจออีกครั้ง เช่น สำนักงานฮัมบูร์ก';

  @override
  String get forwardingExceptionSave => 'บันทึกข้อยกเว้น';

  @override
  String get forwardingExceptionSaved => 'บันทึกข้อยกเว้นแล้ว';

  @override
  String get forwardingExceptionUnnamed => 'ไม่มีชื่อ';

  @override
  String get forwardingExceptionsEmpty => 'ไม่มีข้อยกเว้น ทุกสายทำตามกฎของสถานะ';

  @override
  String get forwardingExceptionsNote =>
      'ข้อยกเว้นทำงานก่อนกฎของสถานะตามลำดับนี้ ข้อแรกที่ตรงกับผู้โทร หมายเลข และเวลาจะรับสายไป';

  @override
  String get forwardingExceptionsTitle => 'ข้อยกเว้น';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: ผู้โทรจากภายนอก';
  }

  @override
  String get forwardingFollowHours => 'เปลี่ยนสถานะตามเวลาทำการ';

  @override
  String get forwardingFollowHoursHint => 'สถานะที่ตั้งเองมีผลจนกว่าเวลาทำการจะเปลี่ยนครั้งถัดไป';

  @override
  String get forwardingFrom => 'ตั้งแต่';

  @override
  String get forwardingHoursInvalid => 'ใส่เวลาทั้งสองหรือไม่ใส่เลย และต้องเป็นเวลาที่ต่างกัน';

  @override
  String get forwardingHoursNote => 'ถ้าไม่เลือกวันหมายถึงทุกวัน ถ้าไม่ใส่เวลาหมายถึงทั้งวัน เวลาเป็นตามเขตเวลาของแผนก';

  @override
  String get forwardingHoursTitle => 'วันและเวลา';

  @override
  String get forwardingIgnoreRingGroups => 'ไม่ต้องให้ฉันดังเมื่อมีสายเข้ากลุ่มเรียก';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: ผู้โทรจากระบบโทรศัพท์นี้';
  }

  @override
  String get forwardingLoadFailed => 'โหลดไม่ได้';

  @override
  String get forwardingMessage => 'ข้อความ';

  @override
  String get forwardingMessageHint => 'คนอื่นจะเห็นข้อความนี้ข้างสถานะของคุณ เช่น กลับมาบ่ายสองโมง';

  @override
  String get forwardingMobileConfirm => 'รับสายบนมือถือด้วยการกด 1';

  @override
  String get forwardingMobileConfirmHint =>
      'มือถือจะได้ยินเสียงสัญญาณและรับสายด้วยการกด 1 ถ้าวอยซ์เมลของมือถือรับสาย จะนับเป็นสายที่ไม่ได้รับ';

  @override
  String get forwardingMobileNumber => 'หมายเลขมือถือ';

  @override
  String get forwardingMobileNumberHint =>
      'หมายเลขที่ มือถือของฉัน โทรไป สายจะออกไปเหมือนสายที่คุณโทรเอง พร้อมการจำกัดการโทรของคุณ';

  @override
  String get forwardingMobileTitle => 'มือถือของฉัน';

  @override
  String get forwardingMultipleCalls => 'รับสายอื่นระหว่างสนทนา';

  @override
  String get forwardingMultipleCallsHint => 'ปิด: ระหว่างที่คุณสนทนา สายใหม่จะทำตามกฎเมื่อไม่ว่าง';

  @override
  String get forwardingNameCustom1 => 'ชื่อของสถานะส่วนตัวแรก';

  @override
  String get forwardingNameCustom2 => 'ชื่อของสถานะส่วนตัวที่สอง';

  @override
  String get forwardingNamesNote => 'ชื่อของคุณสำหรับสถานะส่วนตัวทั้งสอง เว้นว่างเพื่อใช้ชื่อของระบบโทรศัพท์';

  @override
  String get forwardingNamesTitle => 'ชื่อสถานะ';

  @override
  String get forwardingNoExtension =>
      'บัญชีของคุณไม่มีเบอร์ภายใน จึงไม่มีสถานะหรือการโอนสาย ขอเบอร์ภายในจากผู้ดูแลระบบ';

  @override
  String get forwardingOfficeHoursTitle => 'เวลาทำการ';

  @override
  String get forwardingPickPlace => 'เลือกปลายทาง';

  @override
  String get forwardingPush => 'แจ้งแอปเมื่อมีสายเข้า';

  @override
  String get forwardingQueues => 'คิว';

  @override
  String get forwardingQueuesHint =>
      'สถานะนี้ทำอะไรกับการเข้าคิวของคุณ การออกจากระบบจะนำคุณออกจากคิวและกลับเข้าเมื่อเลือกสถานะที่ไม่ออกจากระบบ';

  @override
  String get forwardingQueuesKeep => 'คงไว้ตามเดิม';

  @override
  String get forwardingQueuesLogIn => 'ลงชื่อเข้าคิวของฉัน';

  @override
  String get forwardingQueuesLogOut => 'ลงชื่อออกจากคิวของฉัน';

  @override
  String get forwardingRebound => 'ให้ดังที่นี่อีกครั้งเมื่อไม่มีใครรับที่นั่น';

  @override
  String get forwardingRingDevices => 'ให้อุปกรณ์ของฉันดัง';

  @override
  String get forwardingRingDevicesHint => 'เมื่อปิด ทุกสายจะไปที่กฎไม่มีผู้รับสายทันที';

  @override
  String get forwardingRingMobile => 'ให้มือถือของฉันดังพร้อมกัน';

  @override
  String get forwardingRingMobileHint => 'ต้องมีหมายเลขมือถือด้านล่าง';

  @override
  String get forwardingRingSeconds => 'เวลาเรียกเข้าเป็นวินาที';

  @override
  String get forwardingRingSecondsHint =>
      'อุปกรณ์ดังนานเท่าไรก่อนนับเป็นสายที่ไม่ได้รับ 0 ใช้เวลาเรียกเข้าของเบอร์ภายใน';

  @override
  String get forwardingRingSecondsInvalid => 'เวลาเรียกเข้าคือ 0 หรือ 5 ถึง 600 วินาที';

  @override
  String get forwardingRulesNote =>
      'เลือกสถานะแล้วกำหนดว่าสายไปที่ไหน ผู้โทรจากระบบโทรศัพท์นี้และจากภายนอกไปคนละที่ได้';

  @override
  String get forwardingRulesTitle => 'การโอนสายตามสถานะ';

  @override
  String get forwardingSameForAll => 'เหมือนกันสำหรับผู้โทรทั้งหมด';

  @override
  String get forwardingSave => 'บันทึกการโอนสาย';

  @override
  String get forwardingSaveFailed => 'บันทึกการโอนสายไม่ได้';

  @override
  String get forwardingSaved => 'บันทึกการโอนสายแล้ว';

  @override
  String get forwardingSendTo => 'ส่งสายไปที่';

  @override
  String get forwardingSkipHolidays => 'ยกเว้นวันหยุด';

  @override
  String get forwardingStatusCustom1 => 'พักกลางวัน';

  @override
  String get forwardingStatusCustom2 => 'เดินทางไปทำงาน';

  @override
  String get forwardingTargetBusy => 'สัญญาณสายไม่ว่าง';

  @override
  String get forwardingTargetCallFlow => 'โฟลว์การโทร';

  @override
  String get forwardingTargetExtension => 'เบอร์ภายในอื่น';

  @override
  String get forwardingTargetExternal => 'หมายเลขภายนอก';

  @override
  String get forwardingTargetFax => 'กล่องแฟกซ์';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'กฎหนึ่งของ $status ยังไม่มีเบอร์ภายในหรือหมายเลข';
  }

  @override
  String get forwardingTargetMenu => 'เมนู';

  @override
  String get forwardingTargetMissing => 'เลือกเบอร์ภายในหรือใส่หมายเลข';

  @override
  String get forwardingTargetMyMobile => 'มือถือของฉัน';

  @override
  String get forwardingTargetNone => 'ไม่ส่งต่อ วางสาย';

  @override
  String get forwardingTargetQueue => 'คิว';

  @override
  String get forwardingTargetRingGroup => 'กลุ่มเรียกสาย';

  @override
  String get forwardingTargetUnknown => 'ปลายทางที่คุณดูไม่ได้';

  @override
  String get forwardingTargetVoicemail => 'ข้อความเสียง';

  @override
  String get forwardingTo => 'ถึง';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'จนถึง $at จากนั้น $status';
  }

  @override
  String get forwardingWhenBreak => 'ระหว่างพัก';

  @override
  String get forwardingWhenBusy => 'เมื่อไม่ว่าง';

  @override
  String get forwardingWhenBusyHint => 'เมื่อคุณไม่รับสายเพิ่มหรือปฏิเสธสาย';

  @override
  String get forwardingWhenClosed => 'นอกเวลาทำการ';

  @override
  String get forwardingWhenHoliday => 'ในวันหยุด';

  @override
  String get forwardingWhenNoAnswer => 'เมื่อไม่มีผู้รับสาย';

  @override
  String get forwardingWhenNoAnswerHint => 'หลังเวลาเรียกเข้า หรือทันทีเมื่อไม่มีอุปกรณ์ใดดัง';

  @override
  String get forwardingWhenOpen => 'ระหว่างเวลาทำการ';

  @override
  String get forwardingWhenTimes => 'ตามวันและเวลา';

  @override
  String get forwardingWhenUnregistered => 'เมื่อไม่มีอุปกรณ์ออนไลน์';

  @override
  String get forwardingWhenUnregisteredHint => 'เมื่อไม่มีโทรศัพท์ แอป หรือโทรศัพท์เว็บของคุณลงชื่อเข้าใช้';

  @override
  String get hold => 'พักสาย';

  @override
  String get keypad => 'แป้นตัวเลข';

  @override
  String get knockAdmit => 'ให้เข้า';

  @override
  String knockCount(String count) {
    return 'กำลังรอ: $count';
  }

  @override
  String get knockDeny => 'ปฏิเสธ';

  @override
  String get knockFailed => 'ไม่สำเร็จ ลองอีกครั้ง';

  @override
  String get knockJoin => 'เข้าร่วม';

  @override
  String knockMore(String count) {
    return 'รออีก $count คน';
  }

  @override
  String get knockNone => 'ตอนนี้ไม่มีใครรออยู่';

  @override
  String get knockNotice => 'มีคนกำลังรอเข้าประชุมของคุณ';

  @override
  String get knockPersonal => 'ห้องส่วนตัว';

  @override
  String get knockTitle => 'คนที่รอเข้าประชุมของคุณ';

  @override
  String get microphone => 'ไมโครโฟน';

  @override
  String get mute => 'ปิดเสียง';

  @override
  String get password => 'รหัสผ่าน';

  @override
  String get phoneDeviceDisabled => 'อุปกรณ์นี้ปิดการโทรอยู่ โปรดขอให้ผู้ดูแลระบบเปิดให้';

  @override
  String get phoneDeviceRemoved => 'อุปกรณ์นี้ถูกลบแล้ว เชื่อมต่ออีกครั้งเพื่อโทรออกและรับสายที่นี่';

  @override
  String get phoneNoCalls => 'ขณะนี้โทรบนอุปกรณ์นี้ไม่ได้';

  @override
  String get phoneReplaced => 'มีการเปิดโทรศัพท์ในแอปนี้อีกสำเนาหนึ่ง';

  @override
  String get phoneServerRefused => 'เซิร์ฟเวอร์ไม่ยอมรับอุปกรณ์นี้';

  @override
  String get phoneSetupCopy => 'คัดลอกลิงก์';

  @override
  String get phoneSetupExpired => 'ลิงก์ตั้งค่าหมดอายุแล้ว';

  @override
  String get phoneSetupHide => 'ซ่อน';

  @override
  String get phoneSetupLink => 'ลิงก์ตั้งค่าแอปโทรศัพท์';

  @override
  String get phoneSetupQr => 'คิวอาร์โค้ดสำหรับตั้งค่าแอปโทรศัพท์';

  @override
  String get phoneSetupReplace => 'แทนที่';

  @override
  String get phoneSetupScan => 'สแกนโค้ดนี้ในแอป NeoPBX ลิงก์ใช้ได้ครั้งเดียวและหมดอายุในห้านาที';

  @override
  String get phoneSetupShow => 'แสดงคิวอาร์โค้ด';

  @override
  String get phoneSetupTitle => 'ตั้งค่าแอปโทรศัพท์';

  @override
  String get phoneSignInUnreadable =>
      'แอปอ่านข้อมูลการลงชื่อเข้าใช้ที่บันทึกไว้ไม่ได้ โปรดปลดล็อกพวงกุญแจหรือลงชื่อเข้าใช้อีกครั้ง';

  @override
  String get pushCheckBattery => 'การประหยัดแบตเตอรี่อาจทำให้สายไม่ดังเมื่อ NeoPBX ทำงานอยู่เบื้องหลัง';

  @override
  String get pushCheckDoNotDisturb => 'โหมดห้ามรบกวนกักสายเรียกเข้าไว้ อนุญาตสายจากทุกคนเพื่อให้ได้ยินเสียงเรียกเข้า';

  @override
  String get pushCheckFullScreen => 'สายเรียกเข้าแสดงเต็มหน้าจอไม่ได้เมื่อโทรศัพท์ล็อกอยู่';

  @override
  String get pushCheckMicrophone => 'ไมโครโฟนปิดอยู่สำหรับ NeoPBX ปลายสายจะไม่ได้ยินเสียงคุณ';

  @override
  String get pushCheckNotifications => 'การแจ้งเตือนของ NeoPBX ปิดอยู่ สายเรียกเข้าอาจไม่แสดงเมื่อปิดแอป';

  @override
  String get pushChecksOk => 'ไม่มีการตั้งค่าใดในโทรศัพท์นี้ที่ทำให้สายไม่ดัง';

  @override
  String get pushChecksText => 'ตรวจสอบว่าสายเรียกเข้าถึงโทรศัพท์นี้ได้เมื่อปิด NeoPBX';

  @override
  String get pushChecksTitle => 'สายเรียกเข้าเมื่อปิดแอป';

  @override
  String get pushEndedOffline => 'สายสิ้นสุดลงขณะที่โทรศัพท์นี้ออฟไลน์';

  @override
  String get pushNewFax => 'แฟกซ์ใหม่';

  @override
  String get pushNewVoicemail => 'ข้อความเสียงใหม่';

  @override
  String get pushOnlyWhileOpen => 'รุ่นนี้ไม่มีบริการพุช จึงรับสายได้เฉพาะตอนที่เปิด NeoPBX อยู่';

  @override
  String get pushProvisionalCaller => 'สาย NeoPBX';

  @override
  String get pushTestButton => 'ส่งสายทดสอบมาที่โทรศัพท์นี้';

  @override
  String get pushTestCallName => 'สายทดสอบ NeoPBX';

  @override
  String get pushTestLost => 'สายทดสอบออกจากระบบโทรศัพท์แล้วแต่ไม่ถึงโทรศัพท์นี้ ตรวจสอบรายการด้านบน';

  @override
  String get pushTestRang => 'สายทดสอบดังบนโทรศัพท์นี้แล้ว';

  @override
  String get pushTestRefused => 'บริการพุชปฏิเสธสายทดสอบ ขอให้ผู้ดูแลระบบตรวจสอบรีเลย์พุช';

  @override
  String get pushTestSent => 'ปิดแอปหรือล็อกโทรศัพท์ตอนนี้ สายทดสอบจะดังในอีก 10 วินาที';

  @override
  String get pushTestUnknown => 'ระบบโทรศัพท์บอกไม่ได้ว่าสายทดสอบเป็นอย่างไร';

  @override
  String get pushTestWaiting => 'สายทดสอบกำลังส่งมา';

  @override
  String get queuesActionFailed => 'ไม่สำเร็จ ลองอีกครั้ง';

  @override
  String get queuesEndBreak => 'สิ้นสุดการพัก';

  @override
  String get queuesLogInAll => 'ลงชื่อเข้าทั้งหมด';

  @override
  String get queuesLogOutAll => 'ลงชื่อออกทั้งหมด';

  @override
  String get queuesLoggedIn => 'ลงชื่อเข้าแล้ว';

  @override
  String queuesLoggedInTo(String name) {
    return 'ลงชื่อเข้า $name แล้ว';
  }

  @override
  String get queuesMineFailed => 'โหลดคิวของคุณไม่ได้';

  @override
  String get queuesOnBreakSince => 'พักตั้งแต่';

  @override
  String get queuesStateAvailable => 'ว่าง';

  @override
  String get queuesStateBusy => 'อยู่ในสาย';

  @override
  String get queuesStateLoggedOut => 'ลงชื่อออกแล้ว';

  @override
  String get queuesStateOnBreak => 'พักอยู่';

  @override
  String get queuesStateRinging => 'กำลังดัง';

  @override
  String get queuesStateWrapUp => 'สรุปงานหลังวางสาย';

  @override
  String get queuesTakeBreak => 'พัก';

  @override
  String get queuesTitle => 'คิวของฉัน';

  @override
  String get readOnlyPage => 'คุณดูหน้านี้ได้ แต่เปลี่ยนแปลงไม่ได้';

  @override
  String get recentAddContact => 'เพิ่มในรายชื่อ';

  @override
  String get recentAll => 'ทั้งหมด';

  @override
  String get recentCallBack => 'โทรกลับ';

  @override
  String get recentContactsDenied => 'อนุญาตการเข้าถึงรายชื่อในการตั้งค่าโทรศัพท์เพื่อบันทึกหมายเลขนี้';

  @override
  String get recentCopyNumber => 'คัดลอกหมายเลข';

  @override
  String get recentDetailFailed => 'โหลดรายละเอียดการโทรไม่ได้';

  @override
  String get recentEarpiece => 'ลำโพงแนบหู';

  @override
  String get recentElsewhere => 'มีคนอื่นรับสาย';

  @override
  String get recentEmptyIncoming => 'ไม่มีสายเรียกเข้า';

  @override
  String get recentEmptyMissed => 'ไม่มีสายที่ไม่ได้รับ';

  @override
  String get recentEmptyOutgoing => 'ไม่มีสายโทรออก';

  @override
  String get recentEmptyText => 'การโทรที่คุณโทรออกและรับสายในอุปกรณ์ใดก็ตามจะแสดงที่นี่';

  @override
  String get recentEmptyTitle => 'ยังไม่มีการโทร';

  @override
  String get recentFactCall => 'สาย';

  @override
  String get recentFactDevice => 'อุปกรณ์';

  @override
  String get recentFactLength => 'ความยาว';

  @override
  String get recentFactLine => 'สาย';

  @override
  String get recentFactQuality => 'คุณภาพ';

  @override
  String get recentFactQueue => 'คิว';

  @override
  String get recentFactWhen => 'เมื่อไร';

  @override
  String get recentHelpLine => 'สายด่วนช่วยเหลือ';

  @override
  String get recentHiddenNumber => 'หมายเลขที่ซ่อน';

  @override
  String get recentIncoming => 'สายเข้า';

  @override
  String get recentLoadFailed => 'ไม่สามารถโหลดรายการโทรได้';

  @override
  String get recentLoadMore => 'โหลดเพิ่มเติม';

  @override
  String get recentMissed => 'ไม่ได้รับ';

  @override
  String get recentMissedAsFax => 'สายที่ไม่ได้รับ ฟังดูเหมือนเครื่องแฟกซ์';

  @override
  String get recentNoExtension => 'บัญชีของคุณยังไม่มีหมายเลขภายใน';

  @override
  String get recentOpenDialPad => 'เปิดแป้นกด';

  @override
  String get recentOutgoing => 'สายออก';

  @override
  String get recentPause => 'หยุดชั่วคราว';

  @override
  String get recentPlay => 'เล่น';

  @override
  String get recentPlayerFailed => 'เล่นเสียงไม่ได้';

  @override
  String get recentPosition => 'ตำแหน่ง';

  @override
  String get recentRecordingForbidden => 'คุณไม่สามารถฟังการบันทึกเสียงบนเซิร์ฟเวอร์นี้ได้';

  @override
  String get recentRecordingProcessing => 'กำลังเตรียมการบันทึกเสียง';

  @override
  String get recentRecordingTitle => 'การบันทึก';

  @override
  String get recentSavedContact => 'บันทึกในรายชื่อแล้ว';

  @override
  String recentSpeakerChannel(String channel) {
    return 'ผู้พูด $channel';
  }

  @override
  String get recentSummaryTitle => 'สรุป';

  @override
  String get recentTranscribe => 'ถอดความ';

  @override
  String get recentTranscriptLoadFailed => 'โหลดข้อความถอดความไม่ได้';

  @override
  String get recentTranscriptNone => 'ไม่มีข้อความถอดความ';

  @override
  String get recentTranscriptPending => 'กำลังสร้างข้อความถอดความ';

  @override
  String get recentTranscriptSilent => 'ไม่มีใครพูด';

  @override
  String get recentTranscriptTitle => 'ข้อความถอดความ';

  @override
  String get record => 'บันทึกเสียง';

  @override
  String get recordingsActionFailed => 'ไม่สำเร็จ ลองอีกครั้ง';

  @override
  String recordingsBetween(String from, String to) {
    return '$from ถึง $to';
  }

  @override
  String get recordingsDelete => 'ลบ';

  @override
  String get recordingsDeleteConfirm => 'การบันทึกจะถูกลบทั้งบนเซิร์ฟเวอร์และในที่เก็บถาวร ย้อนกลับไม่ได้';

  @override
  String get recordingsDeleteTitle => 'ลบการบันทึกนี้หรือไม่';

  @override
  String get recordingsEmpty => 'ยังไม่มีสายใดถูกบันทึก';

  @override
  String get recordingsLoadFailed => 'โหลดการบันทึกไม่ได้';

  @override
  String recordingsMissingAll(String party) {
    return '$party: ไม่ได้บันทึก';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: ไม่ได้บันทึกตั้งแต่ $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: ไม่ได้บันทึกตั้งแต่ $from ถึง $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: ไม่ได้บันทึกจนถึง $to';
  }

  @override
  String get recordingsNotPlayable => 'การบันทึกนี้ไม่มีไฟล์ให้เล่น';

  @override
  String get recordingsTitle => 'การบันทึก';

  @override
  String get recoveryCode => 'รหัสกู้คืน';

  @override
  String get refresh => 'รีเฟรช';

  @override
  String get retry => 'ลองอีกครั้ง';

  @override
  String get save => 'บันทึก';

  @override
  String get sessionsAppHeading => 'เซสชันของแอป';

  @override
  String get sessionsBrowserHeading => 'เซสชันเบราว์เซอร์';

  @override
  String get sessionsBrowserWebOnly => 'ดูและสิ้นสุดเซสชันเบราว์เซอร์ได้ในเว็บคอนโซลเท่านั้น';

  @override
  String get sessionsEmpty => 'ไม่มีเซสชัน';

  @override
  String get sessionsEnd => 'สิ้นสุด';

  @override
  String get sessionsEndFailed => 'สิ้นสุดเซสชันไม่ได้';

  @override
  String get sessionsEndThisPhone =>
      'การดำเนินการนี้จะออกจากระบบโทรศัพท์นี้บนโทรศัพท์เครื่องนี้ คุณสามารถเข้าสู่ระบบใหม่ภายหลังได้';

  @override
  String sessionsLastSeen(String time) {
    return 'ใช้งานล่าสุด: $time';
  }

  @override
  String get sessionsLoadFailed => 'โหลดเซสชันไม่ได้';

  @override
  String get sessionsOwnNote => 'ที่ที่บัญชีของคุณลงชื่อเข้าใช้อยู่ตอนนี้';

  @override
  String get sessionsSignOutEverywhere => 'ลงชื่อออกทุกที่…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'ทุกเซสชันของบัญชีคุณจะสิ้นสุด รวมทั้งเซสชันนี้ จากนั้นคุณลงชื่อเข้าใช้ใหม่';

  @override
  String sessionsStartedAt(String date) {
    return 'ลงชื่อเข้าใช้ $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'ลงชื่อเข้าใช้ $date จาก $ip';
  }

  @override
  String get sessionsTitle => 'เซสชัน';

  @override
  String get sessionsUnknownDevice => 'เบราว์เซอร์ที่ไม่รู้จัก';

  @override
  String get settingsAbout => 'เกี่ยวกับ';

  @override
  String get settingsAllowNotifications => 'อนุญาตการแจ้งเตือน';

  @override
  String get settingsAppLock => 'ล็อกแอป';

  @override
  String get settingsAppLock15m => '15 นาที';

  @override
  String get settingsAppLock1m => '1 นาที';

  @override
  String get settingsAppLock30m => '30 นาที';

  @override
  String get settingsAppLock5m => '5 นาที';

  @override
  String get settingsAppLockAfter => 'ล็อกหลังจาก';

  @override
  String get settingsAppLockHint =>
      'ล็อกการเปิดแอปด้วยลายนิ้วมือ ใบหน้า หรือการล็อกหน้าจอของโทรศัพท์ และซ่อนเนื้อหาในตัวสลับแอป สายเรียกเข้าและการแจ้งเตือนยังคงแสดงตามปกติ';

  @override
  String get settingsAppLockImmediately => 'ทันที';

  @override
  String get settingsAppLockUnavailable => 'ตั้งค่าลายนิ้วมือ ปลดล็อกด้วยใบหน้า หรือล็อกหน้าจอในการตั้งค่าโทรศัพท์ก่อน';

  @override
  String get settingsAppLockedReason => 'ปลดล็อก NeoPBX';

  @override
  String get settingsAppLockedTitle => 'NeoPBX ถูกล็อกอยู่';

  @override
  String get settingsAppUnlock => 'ปลดล็อก';

  @override
  String get settingsAppearance => 'รูปลักษณ์';

  @override
  String get settingsCallWaiting => 'สายซ้อน';

  @override
  String get settingsCalls => 'การโทร';

  @override
  String get settingsClose => 'ปิดการตั้งค่า';

  @override
  String get settingsDefaultRoute => 'เส้นทางเสียงเริ่มต้น';

  @override
  String get settingsDeviceOffline => 'ออฟไลน์';

  @override
  String get settingsDeviceOnline => 'ออนไลน์';

  @override
  String get settingsDevicesEmpty => 'ไม่มีอุปกรณ์ที่ลงทะเบียน';

  @override
  String get settingsDevicesHeading => 'อุปกรณ์ที่ลงทะเบียน';

  @override
  String get settingsDevicesNoPermission => 'ผู้ดูแลระบบเท่านั้นที่ดูรายการอุปกรณ์ในระบบโทรศัพท์นี้ได้';

  @override
  String get settingsDiagnostics => 'บันทึกข้อมูลวินิจฉัย';

  @override
  String get settingsDiagnosticsFailed => 'ไม่สามารถบันทึกไฟล์ข้อมูลวินิจฉัยได้';

  @override
  String get settingsDiagnosticsHint => 'เขียนไฟล์โดยไม่มีโทเค็น หมายเลขโทรศัพท์ หรือชื่อ';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'บันทึกข้อมูลวินิจฉัยไปที่ $path แล้ว';
  }

  @override
  String get settingsDiagnosticsSend =>
      'หากการโทรมีปัญหา ให้บันทึกสิ่งนี้ทันทีหลังจากนั้นและส่งไฟล์ให้ผู้ดูแลระบบโทรศัพท์ของคุณ';

  @override
  String get settingsForwarding => 'การโอนสาย';

  @override
  String get settingsForwardingTitle => 'สถานะและการโอนสาย';

  @override
  String get settingsGallery => 'คลังคอมโพเนนต์';

  @override
  String get settingsInputLevel => 'ระดับเสียงเข้า';

  @override
  String get settingsLanguage => 'ภาษา';

  @override
  String get settingsLicences => 'สัญญาอนุญาต';

  @override
  String get settingsLicencesNotices => 'ประกาศของบุคคลที่สาม';

  @override
  String get settingsLicencesPackages => 'แพ็กเกจ';

  @override
  String get settingsMoveDown => 'เลื่อนลง';

  @override
  String get settingsMoveUp => 'เลื่อนขึ้น';

  @override
  String get settingsNoiseDefault => 'เปิดลดเสียงรบกวนเป็นค่าเริ่มต้น';

  @override
  String get settingsNotifications => 'การแจ้งเตือน';

  @override
  String get settingsNotifyCalls => 'สายเรียกเข้า';

  @override
  String get settingsNotifyFax => 'แฟกซ์';

  @override
  String get settingsNotifyHidePreview => 'ซ่อนชื่อผู้ส่งและข้อความ';

  @override
  String get settingsNotifyHidePreviewHint => 'แสดงเฉพาะ NeoPBX และข้อความใหม่ โดยไม่มีการตอบกลับด่วน';

  @override
  String get settingsNotifyMeetings => 'การประชุม';

  @override
  String get settingsNotifyMessages => 'ข้อความ';

  @override
  String get settingsNotifyMissed => 'สายที่ไม่ได้รับ';

  @override
  String get settingsNotifyOngoing => 'สายที่กำลังโทร';

  @override
  String get settingsNotifyPermissionOff => 'ปิดการแจ้งเตือนไว้ในการตั้งค่าโทรศัพท์';

  @override
  String get settingsNotifyVoicemail => 'ข้อความเสียง';

  @override
  String get settingsOpenPhoneSettings => 'เปิดการตั้งค่าโทรศัพท์';

  @override
  String get settingsPermissionDefault => 'ยังไม่ได้ขอ';

  @override
  String get settingsPermissionDenied => 'ถูกบล็อก';

  @override
  String get settingsPermissionGranted => 'อนุญาตแล้ว';

  @override
  String get settingsPhoneCallList => 'แสดงการโทรในรายการโทรของโทรศัพท์';

  @override
  String get settingsPhoneSystemActive => 'แป้นกดโทรออกจากที่นี่';

  @override
  String get settingsPhoneSystemName => 'ชื่อบนโทรศัพท์เครื่องนี้';

  @override
  String get settingsPhoneSystemRename => 'เปลี่ยนชื่อ';

  @override
  String get settingsPhoneSystemRenameTitle => 'เปลี่ยนชื่อระบบโทรศัพท์';

  @override
  String get settingsPlayTone => 'เล่นเสียงเรียกเข้า';

  @override
  String get settingsRemove => 'ลบออกจากโทรศัพท์เครื่องนี้';

  @override
  String get settingsRemoveEmergency => 'กำลังมีการโทรฉุกเฉินอยู่ โปรดวางสายก่อน';

  @override
  String get settingsRemoveText => 'แอปจะออกจากระบบและลืมระบบโทรศัพท์นี้ คุณเพิ่มกลับมาได้ในภายหลัง';

  @override
  String settingsRemoveTitle(String name) {
    return 'ลบ $name หรือไม่';
  }

  @override
  String get settingsRingTone => 'เสียงเรียกเข้า';

  @override
  String get settingsRingToneSystem => 'ค่าเริ่มต้นของโทรศัพท์';

  @override
  String get settingsRouteBluetooth => 'บลูทูธหรือชุดหูฟัง';

  @override
  String get settingsRouteEarpiece => 'โทรศัพท์';

  @override
  String get settingsRouteSpeaker => 'ลำโพง';

  @override
  String get settingsRunSetup => 'ตั้งค่าใหม่อีกครั้ง';

  @override
  String get settingsSameAsPhone => 'เหมือนโทรศัพท์';

  @override
  String get settingsSecurity => 'ความปลอดภัย';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: เซิร์ฟเวอร์ $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: ไม่ทราบเวอร์ชัน';
  }

  @override
  String get settingsSessionsAndDevices => 'เซสชันและอุปกรณ์';

  @override
  String get settingsSessionsThisPhone => 'โทรศัพท์เครื่องนี้';

  @override
  String get settingsSignInAgain => 'เข้าสู่ระบบอีกครั้ง';

  @override
  String get settingsSignOutAfterCall => 'จะออกจากระบบเมื่อการโทรสิ้นสุด';

  @override
  String get settingsSignOutNotDeleted =>
      'ออกจากระบบแล้ว ยังลบข้อมูลการลงชื่อเข้าใช้ที่บันทึกไว้ออกจากอุปกรณ์นี้ไม่ได้ NeoPBX จะลองอีกครั้ง';

  @override
  String get settingsSignOutPhone => 'ออกจากระบบบนโทรศัพท์เครื่องนี้';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'คุณจะไม่ได้รับสายจาก $name บนโทรศัพท์เครื่องนี้จนกว่าจะลงชื่อเข้าใช้อีกครั้ง';
  }

  @override
  String get settingsSmartPaste => 'วางอัจฉริยะ';

  @override
  String get settingsSmartPasteHint => 'เสนอให้โทรหรือวางเมื่อมีหมายเลขโทรศัพท์อยู่ในคลิปบอร์ด';

  @override
  String get settingsStaySignedIn => 'อยู่ในระบบต่อ';

  @override
  String get settingsStopTest => 'หยุด';

  @override
  String get settingsTestMic => 'ทดสอบไมโครโฟน';

  @override
  String get settingsTestSpeaker => 'เล่นเสียงทดสอบ';

  @override
  String get settingsTitle => 'การตั้งค่า';

  @override
  String get settingsToneBright => 'สดใส';

  @override
  String get settingsToneChord => 'คอร์ด';

  @override
  String get settingsToneClassic => 'คลาสสิก';

  @override
  String get settingsToneSoft => 'นุ่มนวล';

  @override
  String settingsVersion(String version) {
    return 'เวอร์ชัน $version';
  }

  @override
  String get settingsVibration => 'การสั่น';

  @override
  String get setupAudioText => 'ลองพูดอะไรบางอย่าง แถบจะขยับเมื่อไมโครโฟนได้ยินเสียงคุณ';

  @override
  String get setupAudioTitle => 'ทดสอบเสียงของคุณ';

  @override
  String get setupMicAllow => 'อนุญาตไมโครโฟน';

  @override
  String get setupMicAllowed => 'อนุญาตไมโครโฟนแล้ว';

  @override
  String get setupMicText => 'NeoPBX ต้องใช้ไมโครโฟนเพื่อโทรออกและรับสาย เสียงจะถูกส่งเฉพาะขณะอยู่ในสายเท่านั้น';

  @override
  String get setupNotificationsAllowed => 'อนุญาตการแจ้งเตือนแล้ว';

  @override
  String get setupNotificationsText => 'NeoPBX ใช้การแจ้งเตือนเพื่อแจ้งสายเรียกเข้า ข้อความ และข้อความเสียง';

  @override
  String get setupPlayTestSound => 'เล่นเสียงทดสอบ';

  @override
  String get setupSkip => 'ข้าม';

  @override
  String get setupStart => 'เริ่มต้น';

  @override
  String setupStep(String current, String total) {
    return 'ขั้นตอนที่ $current จาก $total';
  }

  @override
  String get setupSystemText => 'การโทรจากแป้นกดจะผ่านระบบโทรศัพท์นี้ คุณสามารถเพิ่มระบบอื่นได้ภายหลังในการตั้งค่า';

  @override
  String get setupSystemTitle => 'เลือกระบบโทรศัพท์ของคุณ';

  @override
  String get signIn => 'เข้าสู่ระบบ';

  @override
  String get signInAddressNotAllowed => 'ไม่สามารถเข้าถึงระบบโทรศัพท์นี้จากที่อยู่ของคุณได้';

  @override
  String get signInCode => 'รหัส';

  @override
  String get signInCodeText => 'เปิดแอปยืนยันตัวตนแล้วป้อนตัวเลขหกหลักที่แสดงสำหรับระบบโทรศัพท์นี้';

  @override
  String get signInCodeTitle => 'ป้อนรหัส';

  @override
  String get signInEnrolAccountNote =>
      'ตรวจสอบให้แน่ใจว่าคุณเชื่อถือระบบโทรศัพท์นี้ก่อนดำเนินการต่อ โทรศัพท์นี้จะเข้าสู่ระบบด้วยบัญชีที่สร้างโค้ดนี้';

  @override
  String get signInEnrolCameraDenied =>
      'อนุญาตการเข้าถึงกล้องในการตั้งค่าโทรศัพท์เพื่อสแกนคิวอาร์โค้ด หรือนำเข้าไฟล์ตั้งค่าแทน';

  @override
  String get signInEnrolCameraUnavailable => 'ไม่มีกล้องบนอุปกรณ์นี้ นำเข้าไฟล์ตั้งค่าแทน';

  @override
  String get signInEnrolConfirm => 'เข้าสู่ระบบโทรศัพท์นี้';

  @override
  String get signInEnrolExpired => 'โค้ดตั้งค่านี้หมดอายุหรือถูกใช้งานไปแล้ว สร้างใหม่ในเว็บคอนโซลแล้วลองอีกครั้ง';

  @override
  String get signInEnrolInvalid => 'โค้ดหรือไฟล์ตั้งค่านั้นไม่ถูกต้อง';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'โทรศัพท์นี้มีบัญชี $account บนระบบโทรศัพท์นี้อยู่แล้ว การดำเนินการต่อจะแทนที่การเข้าสู่ระบบนั้น';
  }

  @override
  String signInEnrolServer(String host) {
    return 'ระบบโทรศัพท์: $host';
  }

  @override
  String get signInEnrolTitle => 'ยืนยันการตั้งค่า';

  @override
  String get signInErrorUnknown => 'เกิดข้อผิดพลาด ลองอีกครั้ง';

  @override
  String get signInImportFile => 'นำเข้าไฟล์ตั้งค่า';

  @override
  String signInInviteAccount(String name, String username) {
    return 'บัญชี: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'รหัสนี้ใช้ไม่ได้ ขอรหัสใหม่จากผู้ที่ให้รหัสนี้แก่คุณ';

  @override
  String get signInInviteNeedsBrowser =>
      'ระบบโทรศัพท์นี้ต้องใช้ปัจจัยที่สองที่แอปนี้ตั้งค่าไม่ได้ เปิดลิงก์ในเบราว์เซอร์เพื่อเลือกรหัสผ่าน แล้วลงชื่อเข้าใช้ที่นี่';

  @override
  String get signInInviteNote =>
      'ดำเนินการต่อเฉพาะเมื่อเป็นคุณและคุณเชื่อถือระบบโทรศัพท์นี้ จากนั้นคุณจะเลือกวิธีลงชื่อเข้าใช้';

  @override
  String get signInInviteTitle => 'คำเชิญของคุณ';

  @override
  String get signInMustEnrol => 'ระบบโทรศัพท์ของคุณต้องการปัจจัยที่สองก่อน ตั้งค่าในเว็บคอนโซลแล้วเข้าสู่ระบบที่นี่';

  @override
  String get signInNoKeyring =>
      'คอมพิวเตอร์เครื่องนี้ไม่มีพวงกุญแจสำหรับเก็บการลงชื่อเข้าใช้ของคุณอย่างปลอดภัย ตั้งค่า GNOME Keyring หรือ KWallet แล้วลองอีกครั้ง';

  @override
  String get signInNoMethods => 'ระบบโทรศัพท์นี้ไม่มีวิธีเข้าสู่ระบบสำหรับแอปนี้';

  @override
  String get signInOtherAddress => 'ใช้ที่อยู่อื่น';

  @override
  String get signInPasskey => 'ลงชื่อเข้าใช้ด้วยพาสคีย์';

  @override
  String get signInPasskeyFailed => 'ลงชื่อเข้าใช้ด้วยพาสคีย์ไม่สำเร็จ';

  @override
  String get signInPasskeyNone => 'ไม่พบพาสคีย์สำหรับระบบโทรศัพท์นี้บนโทรศัพท์เครื่องนี้';

  @override
  String signInPresetServer(String host) {
    return 'ผู้ดูแลระบบของคุณกำหนดเซิร์ฟเวอร์นี้: $host';
  }

  @override
  String signInProvider(String name) {
    return 'เข้าสู่ระบบด้วย $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'การเข้าสู่ระบบผ่าน $name ไม่เสร็จสิ้น';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'ระบบโทรศัพท์นี้ยังให้แอปเข้าสู่ระบบผ่าน $name ไม่ได้ เข้าสู่ระบบด้วยรหัสผ่าน หรือสอบถามผู้ดูแลระบบ';
  }

  @override
  String get signInRecoverySaved => 'บันทึกแล้ว';

  @override
  String get signInRecoveryText =>
      'แต่ละรหัสใช้ลงชื่อเข้าใช้ได้หนึ่งครั้งหากคุณทำโทรศัพท์นี้หาย เก็บไว้ในที่ปลอดภัย คุณจะเห็นรหัสเหล่านี้แค่ตอนนี้';

  @override
  String get signInRecoveryTitle => 'บันทึกรหัสกู้คืน';

  @override
  String get signInScanQr => 'สแกนคิวอาร์โค้ด';

  @override
  String get signInSessionAfterCall => 'เซสชันของคุณสิ้นสุดแล้ว ลงชื่อเข้าใช้อีกครั้งหลังจากการโทรนี้';

  @override
  String get signInSessionEnded => 'เซสชันของคุณสิ้นสุดบนเซิร์ฟเวอร์แล้ว จึงต้องเข้าสู่ระบบอีกครั้ง';

  @override
  String get signInSessionMigrated => 'แอปอัปเดตวิธีเข้าสู่ระบบแล้ว จึงต้องเข้าสู่ระบบอีกครั้ง';

  @override
  String get signInSessionNotSaved =>
      'บันทึกการลงชื่อเข้าใช้ใหม่บนอุปกรณ์นี้ไม่ได้ ปลดล็อกอุปกรณ์หรือพวงกุญแจของอุปกรณ์ ตรวจสอบพื้นที่จัดเก็บ แล้วลงชื่อเข้าใช้อีกครั้ง';

  @override
  String get signInSessionReused =>
      'มีการใช้สำเนาเก่าของการลงชื่อเข้าใช้นี้ จึงยุติไว้เพื่อความปลอดภัย ลงชื่อเข้าใช้อีกครั้ง และตรวจดูอุปกรณ์ที่คุณไม่รู้จักในเซสชัน';

  @override
  String get signInSessionUnknown => 'ระบบโทรศัพท์นี้ไม่รู้จักการลงชื่อเข้าใช้นี้อีกต่อไป ลงชื่อเข้าใช้อีกครั้ง';

  @override
  String get signInSetupNewPassword => 'รหัสผ่านใหม่';

  @override
  String get signInSetupPasskey => 'ใช้พาสคีย์บนโทรศัพท์นี้';

  @override
  String get signInSetupPasswordMismatch => 'รหัสผ่านทั้งสองไม่ตรงกัน';

  @override
  String get signInSetupRepeatPassword => 'พิมพ์รหัสผ่านอีกครั้ง';

  @override
  String get signInSetupSavePassword => 'บันทึกรหัสผ่าน';

  @override
  String get signInSetupText => 'จากนี้คุณจะลงชื่อเข้าใช้ด้วยสิ่งนี้ ไม่มีใครอื่นรู้ รวมถึงผู้ดูแลระบบด้วย';

  @override
  String get signInSetupTitle => 'เลือกวิธีลงชื่อเข้าใช้';

  @override
  String signInTitle(String name) {
    return 'เข้าสู่ระบบ $name';
  }

  @override
  String get signInUseAppCode => 'ใช้รหัสจากแอป';

  @override
  String get signInUseRecovery => 'ใช้รหัสกู้คืน';

  @override
  String get signOut => 'ออกจากระบบ';

  @override
  String get speaker => 'ลำโพง';

  @override
  String get speechMakeTranscript => 'ถอดความ';

  @override
  String get speechMakeTranscriptAgain => 'ถอดความอีกครั้ง';

  @override
  String get speechSummaryPending => 'กำลังเขียนสรุป';

  @override
  String get speechSummaryTitle => 'สรุป';

  @override
  String speechTranscriptFailed(String reason) {
    return 'ไม่มีข้อความถอดความ: $reason';
  }

  @override
  String get speechTranscriptPending => 'กำลังสร้างข้อความถอดความ';

  @override
  String get speechTranscriptSilent => 'ไม่มีใครพูด';

  @override
  String get speechTranscriptTitle => 'ข้อความถอดความ';

  @override
  String get statusActive => 'ใช้งานอยู่';

  @override
  String get statusAvailable => 'พร้อมรับสาย';

  @override
  String get statusAvailableDetail => 'สายเรียกเข้าจะดังในทุกอุปกรณ์ของคุณ';

  @override
  String get statusAway => 'ไม่อยู่';

  @override
  String get statusAwayDetail => 'สายยังคงดัง ทีมจะเห็นว่าคุณไม่อยู่';

  @override
  String statusChange(String status) {
    return 'สถานะของคุณ: $status เปลี่ยนสถานะ';
  }

  @override
  String get statusClear => 'ล้างสถานะ';

  @override
  String get statusCustomTime => 'เลือกเวลา';

  @override
  String get statusDnd => 'ห้ามรบกวน';

  @override
  String get statusDndDetail => 'สายจะไปที่ข้อความเสียง';

  @override
  String get statusDuration1h => '1 ชั่วโมง';

  @override
  String get statusDuration2h => '2 ชั่วโมง';

  @override
  String get statusDuration30m => '30 นาที';

  @override
  String get statusDuration4h => '4 ชั่วโมง';

  @override
  String get statusDuration8h => '8 ชั่วโมง';

  @override
  String get statusNoRingDetail => 'สายเรียกเข้าจะไม่ดังบนอุปกรณ์ของคุณ';

  @override
  String get statusRevertTo => 'จากนั้นเปลี่ยนกลับเป็น';

  @override
  String get statusSave => 'บันทึก';

  @override
  String get statusTitle => 'สถานะของคุณ';

  @override
  String statusUntilShort(String time) {
    return 'จนถึง $time';
  }

  @override
  String get stayChannel => 'การเชื่อมต่อ';

  @override
  String get stayConnecting => 'กำลังเชื่อมต่อ';

  @override
  String stayMissed(String time) {
    return 'NeoPBX หยุดทำงานอยู่ สายไม่ดังตั้งแต่ $time';
  }

  @override
  String get stayOffline => 'ขณะนี้สายไม่ดัง';

  @override
  String get stayOpenAgain => 'เปิด NeoPBX เพื่อเชื่อมต่ออีกครั้ง';

  @override
  String get stayReady => 'พร้อมรับสาย';

  @override
  String get staySetting => 'เชื่อมต่อไว้เพื่อรับสาย';

  @override
  String get staySettingText => 'แอปนี้ไม่มีบริการพุช จึงเชื่อมต่อไว้เพื่อให้ดังแม้ปิดอยู่ ซึ่งใช้แบตเตอรี่';

  @override
  String staySystemsAway(String names) {
    return 'ไม่ได้เชื่อมต่อกับ $names';
  }

  @override
  String get stepUpCode => 'รหัสจากแอปของคุณ';

  @override
  String get stepUpCodeHint => 'หรือรหัสกู้คืนรหัสใดรหัสหนึ่งของคุณ';

  @override
  String get stepUpCodeRequired => 'ใส่รหัส';

  @override
  String get stepUpConfirm => 'ยืนยัน';

  @override
  String get stepUpFailed => 'รหัสผ่านหรือรหัสไม่ถูกต้อง';

  @override
  String get stepUpMessage => 'การเปลี่ยนนี้ต้องใช้รหัสผ่านของคุณอีกครั้ง';

  @override
  String get stepUpPasskey => 'ใช้พาสคีย์';

  @override
  String get stepUpPasskeyFailed => 'ไม่สำเร็จ คีย์ความปลอดภัยที่ไม่มี PIN ต้องใช้รหัสผ่านของคุณด้วย';

  @override
  String get stepUpPassword => 'รหัสผ่านของคุณ';

  @override
  String get stepUpPasswordRequired => 'ใส่รหัสผ่าน';

  @override
  String stepUpProvider(String name) {
    return 'ยืนยันที่ $name ว่าเป็นคุณ ระบบจะเปิดในเบราว์เซอร์ แล้วคุณจะกลับมาที่แอป';
  }

  @override
  String get stepUpProviderContinue => 'ดำเนินการต่อ';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'ไม่มีเบราว์เซอร์ในอุปกรณ์นี้ที่เปิด $name ได้ ติดตั้งหรือเปิดใช้เบราว์เซอร์ แล้วลองอีกครั้ง';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name ยืนยันว่าเป็นคุณ แต่ไม่ได้บอกว่าคุณลงชื่อเข้าใช้เมื่อใด NeoPBX จึงยอมรับไม่ได้ ผู้ดูแลระบบต้องตั้งให้ $name ส่งเวลาลงชื่อเข้าใช้';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name ไม่ได้ขอให้คุณลงชื่อเข้าใช้อีกครั้ง จึงยืนยันไม่ได้ว่าเป็นคุณ ออกจากระบบ $name แล้วลงชื่อเข้าใช้ที่นั่นอีกครั้ง จากนั้นลองใหม่';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'คุณลงชื่อเข้าใช้ $name เป็นคนอื่น ลงชื่อเข้าใช้ที่นั่นด้วยบัญชีของคุณแล้วลองใหม่';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name ไม่ได้ยืนยันว่าเป็นคุณ การลงชื่อเข้าใช้ที่นั่นถูกยกเลิกหรือถูกปฏิเสธ';
  }

  @override
  String get stepUpProviderSignedOut => 'ระหว่างนั้นคุณถูกออกจากระบบ ลงชื่อเข้าใช้อีกครั้งแล้วทำการเปลี่ยนแปลงอีกครั้ง';

  @override
  String get stepUpProviderTooLate => 'การยืนยันใช้เวลานานเกินไป ลองใหม่';

  @override
  String stepUpProviderUnavailable(String name) {
    return 'ติดต่อ $name ไม่ได้ในขณะนี้ ลองใหม่อีกสักครู่';
  }

  @override
  String get stepUpTitle => 'ยืนยันว่าเป็นคุณ';

  @override
  String get stop => 'หยุด';

  @override
  String get systemsAdd => 'เพิ่มระบบโทรศัพท์';

  @override
  String systemsDetail(String name, String number) {
    return '$name, เบอร์ภายใน $number';
  }

  @override
  String get systemsHeading => 'ระบบโทรศัพท์';

  @override
  String get systemsSignedOut => 'ออกจากระบบแล้ว';

  @override
  String get systemsTitle => 'ระบบโทรศัพท์';

  @override
  String get tabsChat => 'แชท';

  @override
  String get tabsContacts => 'รายชื่อ';

  @override
  String get tabsFax => 'แฟกซ์';

  @override
  String get tabsRecent => 'ล่าสุด';

  @override
  String tabsRecentCount(String count) {
    return 'ล่าสุด ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'ล่าสุด, ไม่ได้รับสาย $count';
  }

  @override
  String get tabsTeam => 'ทีม';

  @override
  String get tabsVoicemail => 'ข้อความเสียง';

  @override
  String get teamAllDepartments => 'ทุกแผนก';

  @override
  String get teamChatAction => 'แชท';

  @override
  String get teamDepartment => 'แผนก';

  @override
  String get teamEmptyText => 'เพื่อนร่วมงานและสถานะของพวกเขาจะแสดงที่นี่';

  @override
  String get teamEmptyTitle => 'ไม่มีเพื่อนร่วมงานที่จะแสดง';

  @override
  String get teamEveryone => 'ทุกคน';

  @override
  String teamExtensionLine(String number) {
    return 'ภายใน $number';
  }

  @override
  String get teamFavourite => 'รายการโปรด';

  @override
  String get teamFavouriteFailed => 'ไม่สามารถบันทึกรายการโปรดได้ ลองอีกครั้ง';

  @override
  String get teamFavourites => 'รายการโปรด';

  @override
  String get teamFavouritesOnly => 'แสดงเฉพาะรายการโปรด';

  @override
  String get teamLoadFailed => 'ไม่สามารถโหลดเพื่อนร่วมงานได้';

  @override
  String get teamNobodyMatches => 'ไม่มีใครในทีมที่ตรงกัน';

  @override
  String get teamNumbers => 'หมายเลข';

  @override
  String get teamPresenceOffline => 'ออฟไลน์';

  @override
  String get teamPresenceOnCall => 'กำลังคุยสาย';

  @override
  String get teamPresenceOnHold => 'พักสาย';

  @override
  String get teamPresenceRinging => 'กำลังดัง';

  @override
  String get teamQueueBreak => 'กำลังพัก';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, ไม่มีผู้รอสาย';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, รอสาย $count ราย';
  }

  @override
  String get teamSearch => 'ค้นหาในทีม';

  @override
  String get teamStatusCustom1 => 'พักกลางวัน';

  @override
  String get teamStatusCustom2 => 'เดินทางไปทำงาน';

  @override
  String get teamStatusNote => 'สถานะ';

  @override
  String get themeDark => 'มืด';

  @override
  String get themeLight => 'สว่าง';

  @override
  String get today => 'วันนี้';

  @override
  String get undo => 'เลิกทำ';

  @override
  String get updateAllow => 'Android จะถามหนึ่งครั้งว่าให้ NeoPBX ติดตั้งการอัปเดตของตัวเองได้หรือไม่';

  @override
  String get updateAllowButton => 'อนุญาต';

  @override
  String get updateBlocked => 'โทรศัพท์นี้ไม่อนุญาตการอัปเดต สอบถามผู้ดูแลระบบของคุณ';

  @override
  String get updateBusy => 'ทำไม่ได้ระหว่างโทรหรือขณะกำลังส่งแฟกซ์ ลองอีกครั้งหลังจากนั้น';

  @override
  String get updateByAdmin => 'ผู้ดูแลระบบของคุณเป็นผู้อัปเดตแอปนี้';

  @override
  String updateDeveloper(String version) {
    return 'Android ไม่รับเวอร์ชัน $version: Google ยังไม่รู้จักผู้พัฒนา ตัวเลือกสำหรับนักพัฒนาในโทรศัพท์อนุญาตแอปเช่นนี้ได้';
  }

  @override
  String get updateInstall => 'อัปเดต';

  @override
  String get updateInstallText => 'NeoPBX จะปิดสักครู่ หลังจากนั้นสายจะดังอีกครั้งทันที แม้คุณยังไม่ได้เปิดแอป';

  @override
  String get updateLook => 'ค้นหาการอัปเดต';

  @override
  String get updateLooking => 'กำลังค้นหาการอัปเดต…';

  @override
  String get updateNetwork => 'Android ตรวจสอบการอัปเดตไม่ได้ เชื่อมต่ออินเทอร์เน็ตแล้วลองอีกครั้ง';

  @override
  String get updateNoPackage => 'เวอร์ชันใหม่ไม่มีแพ็กเกจสำหรับอุปกรณ์นี้';

  @override
  String get updateNoSpace => 'พื้นที่ในโทรศัพท์ไม่พอสำหรับการอัปเดต';

  @override
  String get updateOtherApp => 'แอปที่ติดตั้ง NeoPBX เป็นผู้อัปเดตด้วย';

  @override
  String get updateOwnBuild => 'สำเนานี้ไม่ได้สร้างโดย NeoPBX จึงไม่ได้รับการอัปเดต';

  @override
  String updateReady(String version) {
    return 'เวอร์ชัน $version พร้อมแล้ว';
  }

  @override
  String get updateTitle => 'การอัปเดต';

  @override
  String get updateUpToDate => 'NeoPBX เป็นเวอร์ชันล่าสุดแล้ว';

  @override
  String updateWaitsWifi(String version) {
    return 'เวอร์ชัน $version ออกแล้ว จะดาวน์โหลดเมื่อโทรศัพท์ใช้ Wi-Fi';
  }

  @override
  String get updateWifiOnly => 'ดาวน์โหลดผ่าน Wi-Fi เท่านั้น';

  @override
  String get username => 'ชื่อผู้ใช้';

  @override
  String get voicemailAccessDenied => 'คุณไม่มีสิทธิ์ดูหรือแก้ไขกล่องข้อความเสียงนี้';

  @override
  String get voicemailActionFailed => 'ไม่สำเร็จ ลองอีกครั้ง';

  @override
  String get voicemailActiveGreeting => 'ข้อความทักทายที่ใช้งานอยู่';

  @override
  String get voicemailAudioFailed => 'ไม่สามารถเล่นเสียงบันทึกได้ ลองอีกครั้ง';

  @override
  String get voicemailAudioOutput => 'ช่องทางออกเสียง';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'ช่องทางออกเสียง: $output';
  }

  @override
  String get voicemailBluetooth => 'บลูทูธ';

  @override
  String get voicemailBoxOff => 'ปิด: ผู้โทรฝากข้อความไม่ได้';

  @override
  String get voicemailBoxPicker => 'กล่องข้อความเสียง';

  @override
  String get voicemailCallBack => 'โทรกลับ';

  @override
  String get voicemailChatUnavailable => 'ไม่สามารถเปิดแชทกับเพื่อนร่วมงานคนนี้ได้';

  @override
  String get voicemailColCaller => 'ผู้โทร';

  @override
  String get voicemailColLength => 'ความยาว';

  @override
  String get voicemailColReceived => 'ได้รับเมื่อ';

  @override
  String get voicemailDelete => 'ลบข้อความ';

  @override
  String get voicemailDeletedDone => 'ลบข้อความแล้ว';

  @override
  String get voicemailDeliveryAttach => 'อีเมลพร้อมไฟล์บันทึก';

  @override
  String get voicemailDeliveryAttachDelete => 'อีเมลพร้อมไฟล์บันทึก แล้วลบทิ้ง';

  @override
  String get voicemailDeliveryNone => 'ไม่ส่งอีเมล';

  @override
  String get voicemailDeliveryNotify => 'อีเมลพร้อมลิงก์';

  @override
  String get voicemailEarpiece => 'ลำโพงสนทนา';

  @override
  String get voicemailEmptyFiltered => 'ไม่มีข้อความที่ตรงกับตัวกรอง';

  @override
  String get voicemailEmptyText => 'ข้อความถึงคุณและกล่องข้อความที่คุณฟังได้จะแสดงที่นี่';

  @override
  String get voicemailEmptyTitle => 'ไม่มีข้อความ';

  @override
  String get voicemailFilterAll => 'ทั้งหมด';

  @override
  String get voicemailFilterHeard => 'ฟังแล้ว';

  @override
  String get voicemailFilterNew => 'ใหม่';

  @override
  String get voicemailForward => 'ส่งต่อ';

  @override
  String get voicemailForwardHint => 'กล่องปลายทางได้รับสำเนา กล่องนี้ยังเก็บข้อความไว้';

  @override
  String get voicemailForwardPick => 'เลือกกล่องข้อความเสียง';

  @override
  String get voicemailForwardTitle => 'ส่งต่อข้อความ';

  @override
  String voicemailForwardedDone(String box) {
    return 'ส่งสำเนาไปยัง $box แล้ว';
  }

  @override
  String get voicemailGreetingBusy => 'กำลังสนทนา';

  @override
  String get voicemailGreetingBusyHint => 'เล่นขณะที่คุณอยู่ในสายอื่น';

  @override
  String get voicemailGreetingByPhone => 'บันทึกทางโทรศัพท์';

  @override
  String get voicemailGreetingDefault => 'ข้อความแจ้งเริ่มต้น';

  @override
  String get voicemailGreetingDelete => 'ลบคำทักทาย';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'ลบคำทักทาย $greeting หรือไม่ ข้อความแจ้งเริ่มต้นจะกลับมาเล่นอีกครั้ง';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'ลบคำทักทายนี้หรือไม่';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'ลบคำทักทาย $greeting แล้ว';
  }

  @override
  String get voicemailGreetingName => 'ชื่อของคุณ';

  @override
  String get voicemailGreetingNameHint => 'พูดในข้อความแจ้งเริ่มต้นแทนหมายเลข';

  @override
  String get voicemailGreetingRecordedState => 'บันทึกเสียงแล้ว';

  @override
  String get voicemailGreetingTemporary => 'ชั่วคราว';

  @override
  String get voicemailGreetingTemporaryHint => 'เล่นแทนคำทักทายอื่นตราบที่เปิดอยู่ เช่น ช่วงวันหยุด';

  @override
  String get voicemailGreetingUnavailable => 'ไม่ว่าง';

  @override
  String get voicemailGreetingUnavailableHint => 'เล่นเมื่อไม่มีใครรับสายหรือไม่มีโทรศัพท์ออนไลน์';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'บันทึกคำทักทาย $greeting แล้ว';
  }

  @override
  String get voicemailGreetingUploadedState => 'อัปโหลดแล้ว';

  @override
  String get voicemailGreetingsFailed => 'โหลดคำทักทายไม่ได้';

  @override
  String get voicemailGroupAdmin => 'กล่องข้อความเสียง';

  @override
  String get voicemailGroupMenu => 'เมนูโทรเข้า';

  @override
  String get voicemailGroupMenuDesc => 'กด *97 บนโทรศัพท์ หรือโทรเข้าจากภายนอกแล้วป้อนกล่องข้อความเสียงและ PIN';

  @override
  String get voicemailGroupTemporary => 'คำทักทายชั่วคราว';

  @override
  String get voicemailHeadphones => 'หูฟัง';

  @override
  String get voicemailLanguageDe => 'ภาษาเยอรมัน';

  @override
  String get voicemailLanguageDefault => 'ตามแผนก';

  @override
  String get voicemailLanguageEn => 'ภาษาอังกฤษ';

  @override
  String get voicemailListFailed => 'โหลดข้อความไม่ได้';

  @override
  String get voicemailListen => 'ฟัง';

  @override
  String get voicemailLoadFailed => 'โหลดกล่องข้อความเสียงของคุณไม่ได้';

  @override
  String get voicemailLoadMore => 'แสดงเพิ่มเติม';

  @override
  String get voicemailLockedUntil => 'ถูกล็อกเพราะใส่ PIN ผิด จนถึง';

  @override
  String get voicemailMailAddressInvalid => 'ป้อนที่อยู่อีเมลที่ถูกต้องหรือเว้นว่างไว้';

  @override
  String get voicemailMarkHeard => 'ทำเครื่องหมายว่าฟังแล้ว';

  @override
  String get voicemailMarkNew => 'ทำเครื่องหมายว่าใหม่';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX ต้องใช้ไมโครโฟนเพื่อบันทึกข้อความทักทาย เปิดไมโครโฟนสำหรับ NeoPBX ในการตั้งค่าของโทรศัพท์ แล้วลองอีกครั้ง';

  @override
  String voicemailNewCount(String count) {
    return 'ใหม่ $count';
  }

  @override
  String get voicemailNoBox => 'บัญชีของคุณไม่มีหมายเลขภายใน จึงไม่มีกล่องข้อความเสียง';

  @override
  String get voicemailNoForwardTargets => 'ไม่มีกล่องข้อความเสียงอื่นที่สามารถส่งต่อได้';

  @override
  String get voicemailPause => 'หยุดชั่วคราว';

  @override
  String get voicemailPinAgain => 'PIN เดิมอีกครั้ง';

  @override
  String get voicemailPinChange => 'เปลี่ยน PIN…';

  @override
  String get voicemailPinChoose => 'ตั้ง PIN…';

  @override
  String get voicemailPinInvalid => 'ป้อนตัวเลข 4 ถึง 12 หลัก';

  @override
  String get voicemailPinMismatch => 'PIN ทั้งสองไม่ตรงกัน';

  @override
  String get voicemailPinNew => 'PIN ใหม่';

  @override
  String get voicemailPinRules =>
      'ตัวเลขเท่านั้น อย่างน้อยสี่หลัก ตัวเลขซ้ำ ลำดับอย่าง 1234 และหมายเลขภายในจะถูกปฏิเสธ';

  @override
  String get voicemailPinSave => 'บันทึก PIN';

  @override
  String get voicemailPinSaved => 'บันทึก PIN แล้ว';

  @override
  String get voicemailPinSetHelp => 'กล่องนี้มี PIN';

  @override
  String get voicemailPinUnsetHelp => 'หากไม่มี PIN กล่องจะเปิดได้จากโทรศัพท์ของตัวเองเท่านั้น';

  @override
  String get voicemailPlay => 'เล่น';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'ความเร็วในการเล่น: $speed';
  }

  @override
  String get voicemailRecordAgain => 'บันทึกอีกครั้ง';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'บันทึก$greeting';
  }

  @override
  String get voicemailRecording => 'กำลังบันทึก';

  @override
  String get voicemailScrubPosition => 'ตำแหน่งในข้อความ';

  @override
  String get voicemailSelectMessage => 'เลือกข้อความเพื่อฟังและอ่านคำถอดเสียง';

  @override
  String get voicemailSetDelivery => 'อีเมลเกี่ยวกับข้อความใหม่';

  @override
  String get voicemailSetDeliveryHelp => 'ส่งไปยังที่อยู่ด้านล่าง หรือที่อยู่ของบัญชีถ้าไม่มี';

  @override
  String get voicemailSetEnabled => 'ผู้โทรฝากข้อความได้';

  @override
  String get voicemailSetEnabledHelp => 'ปิด: ไม่มีใครเข้าถึงกล่องได้ และไฟแจ้งข้อความจะดับอยู่';

  @override
  String get voicemailSetLanguage => 'ภาษาของข้อความแจ้ง';

  @override
  String get voicemailSetLanguageHelp => 'สิ่งที่ผู้โทรและเมนูโทรเข้าได้ยิน';

  @override
  String get voicemailSetLocked => 'การล็อก';

  @override
  String get voicemailSetMailAddress => 'ที่อยู่อีเมล';

  @override
  String get voicemailSetMailAddressHelp => 'ว่าง: ที่อยู่ของบัญชีคุณ';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => 'บอกว่าใครโทรมาก่อนข้อความ';

  @override
  String get voicemailSetPlayReceivedAt => 'บอกเวลาที่ข้อความเข้ามา';

  @override
  String get voicemailSetSkipPin => 'ไม่ต้องใช้ PIN จากโทรศัพท์ของฉัน';

  @override
  String get voicemailSetSkipPinHelp => 'กด *97 บนอุปกรณ์ของคุณเครื่องใดก็ได้เพื่อเปิดกล่องทันที';

  @override
  String get voicemailSetTakeUnanswered => 'รับสายที่ไม่มีใครรับ';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'เมื่อไม่มีกฎการโอนสายใดรับสายที่ไม่มีคนรับ สายไม่ว่าง หรือไม่พบโทรศัพท์ สายนั้นจะมาสิ้นสุดที่นี่';

  @override
  String get voicemailSetTemporary => 'เล่นคำทักทายชั่วคราว';

  @override
  String get voicemailSetTemporaryHelp => 'ผู้โทรจะได้ยินคำทักทายนี้แทนคำทักทายอื่น';

  @override
  String get voicemailSetTemporaryMissing => 'บันทึกหรืออัปโหลดคำทักทายชั่วคราวก่อน';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'ระหว่างนี้การตั้งค่ากล่องข้อความเสียงถูกเปลี่ยน ตอนนี้แสดงสถานะปัจจุบันแล้ว โปรดทำการเปลี่ยนแปลงอีกครั้ง';

  @override
  String get voicemailSettingsSaved => 'บันทึกการตั้งค่ากล่องข้อความเสียงแล้ว';

  @override
  String get voicemailStateHeard => 'ฟังแล้ว';

  @override
  String get voicemailStateNew => 'ใหม่';

  @override
  String get voicemailTabGreetings => 'คำทักทาย';

  @override
  String voicemailTabNewLabel(String count) {
    return 'ข้อความเสียง ใหม่ $count';
  }

  @override
  String get voicemailTabSettings => 'การตั้งค่า';

  @override
  String get voicemailUnknownCaller => 'ผู้โทรที่ไม่ทราบ';

  @override
  String get voicemailUnlock => 'ปลดล็อก';

  @override
  String get voicemailUnlocked => 'ปลดล็อกแล้ว';

  @override
  String get yesterday => 'เมื่อวาน';
}
