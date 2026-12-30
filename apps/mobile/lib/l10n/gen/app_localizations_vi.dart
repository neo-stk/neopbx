// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Vietnamese (`vi`).
class AppLocalizationsVi extends AppLocalizations {
  AppLocalizationsVi([String locale = 'vi']) : super(locale);

  @override
  String get addAddress => 'Địa chỉ';

  @override
  String get addChecking => 'Đang kiểm tra địa chỉ';

  @override
  String get addErrorAppTooOld => 'Ứng dụng này quá cũ đối với hệ thống điện thoại. Hãy cập nhật ứng dụng rồi thử lại.';

  @override
  String get addErrorCertificate => 'Chứng chỉ của địa chỉ này không hợp lệ nên ứng dụng không kết nối.';

  @override
  String get addErrorEmpty => 'Hãy nhập địa chỉ trước.';

  @override
  String get addErrorHttp => 'Ứng dụng chỉ kết nối qua https.';

  @override
  String get addErrorInvalid => 'Đây không phải địa chỉ. Hãy nhập như pbx.example.com.';

  @override
  String get addErrorNetwork => 'Không thể truy cập địa chỉ. Hãy kiểm tra địa chỉ và kết nối.';

  @override
  String get addErrorNotNeopbx => 'Không có NeoPBX nào trả lời tại địa chỉ này.';

  @override
  String get addErrorServerTooOld => 'Hệ thống điện thoại này quá cũ đối với ứng dụng. Hãy nhờ quản trị viên cập nhật.';

  @override
  String get addText => 'Nhập địa chỉ hệ thống điện thoại của bạn. Quản trị viên có thể cho bạn biết.';

  @override
  String get answer => 'Nghe máy';

  @override
  String get askFirst => 'Hỏi trước';

  @override
  String get audio => 'Âm thanh';

  @override
  String get backToCall => 'Quay lại cuộc gọi';

  @override
  String get barSettings => 'Cài đặt';

  @override
  String barSystem(String name) {
    return 'Hệ thống điện thoại: $name. Chuyển';
  }

  @override
  String get call => 'Gọi';

  @override
  String get callActionNotSent => 'Không thực hiện được. Không thể kết nối tới máy chủ.';

  @override
  String callAddBusy(String name) {
    return '$name đang bận';
  }

  @override
  String callAddDeclined(String name) {
    return '$name đã từ chối';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name không trả lời';
  }

  @override
  String get callAddNow => 'Thêm vào cuộc gọi';

  @override
  String get callAddPerson => 'Thêm người';

  @override
  String callAddRinging(String name) {
    return 'Đang đổ chuông tại $name…';
  }

  @override
  String get callAddTitle => 'Thêm người vào cuộc gọi';

  @override
  String callAddUnavailable(String name) {
    return 'Không liên lạc được với $name';
  }

  @override
  String callAnd(String first, String second) {
    return '$first và $second';
  }

  @override
  String get callControls => 'Điều khiển cuộc gọi';

  @override
  String callDoorCamera(String name) {
    return 'Camera của $name';
  }

  @override
  String get callDoorNotOpened => 'Không mở được cửa. Hãy thử lại.';

  @override
  String get callDoorOpen => 'Mở cửa';

  @override
  String get callDoorOpened => 'Đã mở cửa';

  @override
  String callElsewhereOnDevice(String device) {
    return 'Đang gọi trên $device của bạn';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'Không nhận được cuộc gọi. Cuộc gọi vẫn ở $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Nhận ở đây';

  @override
  String get callElsewhereTaking => 'Đang nhận cuộc gọi…';

  @override
  String get callEmergencyMayNotBeOut =>
      'Cuộc gọi khẩn cấp có thể chưa đi. Hãy dùng điện thoại khác nếu có thể. Vẫn đang thử.';

  @override
  String get callEmergencyNotPlaced => 'Cuộc gọi khẩn cấp chưa được thực hiện. Hãy dùng điện thoại khác.';

  @override
  String get callEmergencyOpen => 'Mở trình gọi điện';

  @override
  String get callEmergencyText =>
      'Số khẩn cấp luôn được gọi bằng ứng dụng điện thoại của thiết bị, không bao giờ qua NeoPBX.';

  @override
  String get callEmergencyThroughPbx => 'Thiết bị này không có ứng dụng gọi điện, nên cuộc gọi khẩn cấp đi qua NeoPBX.';

  @override
  String get callEmergencyTitle => 'Cuộc gọi khẩn cấp';

  @override
  String get callEmergencyUsePhone => 'Cuộc gọi khẩn cấp chưa đi. Hãy dùng điện thoại khác nếu có thể.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Đang chờ kết nối, còn $seconds giây';
  }

  @override
  String get callEndAnsweredElsewhere => 'Đã nghe trên thiết bị khác.';

  @override
  String get callEndBusy => 'Đường dây bận.';

  @override
  String get callEndDeclined => 'Cuộc gọi bị từ chối.';

  @override
  String get callEndFailed => 'Cuộc gọi thất bại.';

  @override
  String get callEndLocal => 'Bạn đã kết thúc cuộc gọi.';

  @override
  String get callEndMicrophone => 'Cuộc gọi cần micrô.';

  @override
  String get callEndMoved => 'Đã chuyển sang thiết bị khác';

  @override
  String get callEndNetwork => 'Mất kết nối.';

  @override
  String get callEndNoAnswer => 'Không ai trả lời.';

  @override
  String get callEndNotFound => 'Số này không tồn tại.';

  @override
  String get callEndRemote => 'Bên kia đã gác máy.';

  @override
  String get callEndTransferred => 'Cuộc gọi đã được chuyển.';

  @override
  String get callEndUnavailable => 'Không liên lạc được với ai.';

  @override
  String get callErrorDeviceLimit =>
      'Bạn đã dùng số thiết bị tối đa được phép. Hãy gỡ một thiết bị trong Thiết bị của bạn ở phần cài đặt.';

  @override
  String get callErrorNetwork => 'Không thể kết nối tới máy chủ.';

  @override
  String get callErrorNoExtension => 'Tài khoản của bạn chưa có số máy lẻ. Hãy xin quản trị viên một số.';

  @override
  String get callErrorRegistrationRefused => 'Tổng đài đã từ chối đăng nhập.';

  @override
  String get callErrorSignedOut => 'Bạn đã bị đăng xuất. Hãy đăng nhập lại để nhận cuộc gọi.';

  @override
  String callFaxIn(String box) {
    return 'Fax đến, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Fax đi, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Trang $page';
  }

  @override
  String get callFaxTaken => 'Fax sẽ vào hộp fax của bạn.';

  @override
  String get callFindColleague => 'Tìm đồng nghiệp';

  @override
  String get callHandOver => 'Bàn giao';

  @override
  String callHandOverTo(String name, String target) {
    return 'Bàn giao $name cho $target';
  }

  @override
  String get callHangUp => 'Gác máy';

  @override
  String get callHangupDropped =>
      'Đã gác máy ở đây, nhưng lệnh gác máy không đến được máy chủ: bên kia có thể vẫn còn kết nối.';

  @override
  String get callHangupNotSent =>
      'Đã gác máy ở đây, nhưng bên kia có thể vẫn còn kết nối. Lệnh gác máy sẽ được gửi ngay khi máy chủ hoạt động lại.';

  @override
  String get callHangupSent => 'Lệnh gác máy đã đến máy chủ.';

  @override
  String get callHereNow => 'Cuộc gọi này hiện ở đây';

  @override
  String get callHoldAnswer => 'Giữ và trả lời';

  @override
  String callIncomingFrom(String name) {
    return 'Cuộc gọi đến từ $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Gọi đến trên $line';
  }

  @override
  String get callJoin => 'Gộp';

  @override
  String get callKeyOffOnHold => 'Dùng được khi bạn tiếp tục cuộc gọi';

  @override
  String get callKeyOffReconnecting => 'Dùng lại được khi cuộc gọi kết nối lại';

  @override
  String get callKeyOffTwoCalls => 'Dùng được khi chỉ có một cuộc gọi: hãy gộp hoặc kết thúc cuộc kia trước';

  @override
  String get callKeyOffUntilAnswered => 'Dùng được khi cuộc gọi được trả lời';

  @override
  String get callKeyUnconfirmed => 'Đầu bên kia có thể chưa nhận được phím bạn bấm.';

  @override
  String callMicChanged(String name) {
    return 'Đã đổi micrô sang $name';
  }

  @override
  String get callMicChangedUnnamed => 'Đã đổi micrô sang mặc định của máy tính';

  @override
  String get callMicMissing => 'Micrô của bạn đang tắt: bên kia không nghe thấy bạn.';

  @override
  String get callMicOpen => 'Mở cài đặt điện thoại';

  @override
  String get callMicText =>
      'NeoPBX cần micrô để gọi và nhận cuộc gọi. Hãy bật Micrô cho NeoPBX trong cài đặt của điện thoại rồi quay lại.';

  @override
  String get callMicTitle => 'Cho phép micrô';

  @override
  String get callMicTurnOn => 'Bật micrô';

  @override
  String get callMove => 'Chuyển cuộc gọi này';

  @override
  String get callMoveBack => 'Chuyển lại về điện thoại này';

  @override
  String get callMoveCall => 'Chuyển cuộc gọi';

  @override
  String callMoveDone(String device) {
    return 'Cuộc gọi đã chuyển sang $device.';
  }

  @override
  String get callMoveFailed => 'Không chuyển được cuộc gọi. Cuộc gọi vẫn ở đây.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device đang bận. Cuộc gọi vẫn ở đây.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device đã từ chối. Cuộc gọi vẫn ở đây.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device không trả lời. Cuộc gọi vẫn ở đây.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Không ai bấm 1 trên $device. Cuộc gọi vẫn ở đây.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return 'Không liên lạc được $device. Cuộc gọi vẫn ở đây.';
  }

  @override
  String get callMoveMobile => 'Di động của tôi';

  @override
  String get callMoveNone => 'Không có thiết bị nào khác của bạn đang kết nối.';

  @override
  String callMoveRinging(String device) {
    return 'Đang đổ chuông trên $device…';
  }

  @override
  String get callNoise => 'Khử tiếng ồn';

  @override
  String callNowOn(String device) {
    return 'Hiện trên $device';
  }

  @override
  String callOnHold(String time) {
    return 'Đang giữ $time';
  }

  @override
  String get callPermAllow => 'Cho phép';

  @override
  String get callPermBluetoothReason => 'NeoPBX cần quyền Bluetooth để chuyển âm thanh cuộc gọi sang tai nghe.';

  @override
  String get callPermMicReason => 'NeoPBX cần micrô để người bên kia có thể nghe thấy bạn.';

  @override
  String get callPermNotificationsReason => 'NeoPBX cần thông báo để hiển thị cuộc gọi đến khi màn hình đang khóa.';

  @override
  String get callQualityFair => 'Kết nối tạm được';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Kết nối kém';

  @override
  String get callQualityReasonJitter => 'độ trễ không đều (jitter)';

  @override
  String get callQualityReasonLatency => 'độ trễ lớn';

  @override
  String get callQualityReasonNoAudio => 'không có âm thanh tới';

  @override
  String get callQualityReasonPacketLoss => 'mất gói nhiều';

  @override
  String callReconnecting(String seconds) {
    return 'Đang kết nối lại, $seconds giây';
  }

  @override
  String get callReply => 'Trả lời bằng tin nhắn';

  @override
  String get callReplyBusy => 'Tôi đang có cuộc gọi khác. Vui lòng để lại lời nhắn.';

  @override
  String get callReplyChat => 'Bạn có thể gửi tin nhắn trò chuyện cho tôi không?';

  @override
  String get callReplyLater => 'Tôi sẽ gọi lại cho bạn sau vài phút.';

  @override
  String get callReplyOwn => 'Hoặc tự viết';

  @override
  String get callReplySend => 'Gửi và từ chối';

  @override
  String callReplyTitle(String name) {
    return 'Trả lời $name';
  }

  @override
  String get callResume => 'Tiếp tục';

  @override
  String get callRouteCar => 'Âm thanh ô tô';

  @override
  String get callRouteWired => 'Tai nghe có dây';

  @override
  String get callSecondCall => 'Cuộc gọi thứ hai';

  @override
  String get callSendNow => 'Chuyển ngay';

  @override
  String get callSendVoicemail => 'Chuyển vào hộp thư thoại';

  @override
  String get callStateConnecting => 'Đang kết nối';

  @override
  String get callStateDialing => 'Đang gọi';

  @override
  String get callStateRemoteHeld => 'Bên kia đang giữ máy';

  @override
  String get callStateRingingOut => 'Đang đổ chuông';

  @override
  String get callSwap => 'Hoán đổi';

  @override
  String get callSystemInCall => 'Đang gọi';

  @override
  String get callSystemIncoming => 'Cuộc gọi đến';

  @override
  String get callSystemIncomingVideo => 'Cuộc gọi video đến';

  @override
  String get callSystemMuted => 'Đã tắt tiếng';

  @override
  String get callSystemOnHold => 'Đang giữ máy';

  @override
  String get callSystemOnHoldMuted => 'Đang giữ máy, đã tắt tiếng';

  @override
  String get callTakeFax => 'Nhận thành fax';

  @override
  String get callTonesSent => 'Âm đã gửi';

  @override
  String get callTransfer => 'Chuyển tiếp';

  @override
  String callTransferDone(String name, String target) {
    return '$name đang nói chuyện với $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'Đang chuyển $name tới $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Chuyển tiếp $name';
  }

  @override
  String get callVideo => 'Video';

  @override
  String get callWeak => 'Kết nối yếu';

  @override
  String get callWeakDelay => 'Kết nối yếu: giọng bạn đến chậm';

  @override
  String get callWeakNote => 'Kết nối yếu: mạng của bạn đang mất âm thanh';

  @override
  String callWith(String name) {
    return 'Cuộc gọi với $name';
  }

  @override
  String get cancel => 'Hủy bỏ';

  @override
  String get carAddPerson => 'Thêm người';

  @override
  String get carAddTo => 'Thêm vào cuộc gọi';

  @override
  String get carAnswer => 'Trả lời';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Rảnh';

  @override
  String get carAway => 'Vắng mặt';

  @override
  String get carCall => 'Gọi';

  @override
  String get carCallBack => 'Gọi lại';

  @override
  String carCalledLine(String line) {
    return 'Đã gọi $line';
  }

  @override
  String get carCalling => 'Đang gọi';

  @override
  String get carContacts => 'Danh bạ';

  @override
  String get carDecline => 'Từ chối';

  @override
  String get carDelete => 'Xóa';

  @override
  String get carDiscordChannels => 'Kênh Discord';

  @override
  String get carDoNotDisturb => 'Không làm phiền';

  @override
  String get carEmptyRoom => 'Không có ai trong phòng';

  @override
  String get carFavourites => 'Yêu thích';

  @override
  String get carHangUp => 'Gác máy';

  @override
  String carHeldCall(String name) {
    return '$name, đang giữ máy';
  }

  @override
  String get carHold => 'Giữ máy';

  @override
  String get carInUse => 'Đang dùng';

  @override
  String get carIncoming => 'Đến';

  @override
  String get carIncomingCall => 'Cuộc gọi đến';

  @override
  String get carLockedText => 'Mở khóa NeoPBX khi bạn đã đỗ xe.';

  @override
  String get carLockedTitle => 'NeoPBX đang bị khóa';

  @override
  String get carLoggedIn => 'Đã đăng nhập';

  @override
  String get carLoggedOut => 'Đã đăng xuất';

  @override
  String get carMarkHeard => 'Đánh dấu đã nghe';

  @override
  String get carMarkNew => 'Đánh dấu là mới';

  @override
  String get carMeetingLocked => 'Đã khóa';

  @override
  String get carMeetings => 'Cuộc họp và phòng';

  @override
  String get carMicrophoneText => 'NeoPBX không được dùng micrô. Hãy cho phép trong cài đặt khi bạn đã đỗ xe.';

  @override
  String get carMissed => 'Nhỡ';

  @override
  String get carMore => 'Thêm';

  @override
  String get carMute => 'Tắt tiếng';

  @override
  String get carMuted => 'Đã tắt tiếng';

  @override
  String get carNeedsPin => 'Cần mã PIN';

  @override
  String get carNewMessage => 'Mới';

  @override
  String get carNoCalls => 'Chưa có cuộc gọi';

  @override
  String get carNoColleagues => 'Không có đồng nghiệp';

  @override
  String get carNoContacts => 'Không có danh bạ';

  @override
  String get carNoFavourites => 'Chưa có mục yêu thích';

  @override
  String get carNoMeetings => 'Hôm nay không có cuộc họp';

  @override
  String get carNoNumber => 'Không có số';

  @override
  String get carNoPhoneOnline => 'Không có điện thoại trực tuyến';

  @override
  String get carNoQueues => 'Bạn không ở hàng đợi nào';

  @override
  String get carNoVoicemail => 'Không có thư thoại';

  @override
  String get carNotByPhone => 'Không qua điện thoại';

  @override
  String get carOffline => 'Ngoại tuyến';

  @override
  String get carOfflineText => 'Không có mạng. NeoPBX sẽ tự kết nối lại.';

  @override
  String get carOnCall => 'Đang gọi';

  @override
  String get carOnHold => 'Đang giữ máy';

  @override
  String get carOtherCalls => 'Cuộc gọi khác';

  @override
  String get carOutgoing => 'Đi';

  @override
  String carPeopleInRoom(String count) {
    return '$count người trong phòng';
  }

  @override
  String get carPhoneSystem => 'Hệ thống điện thoại';

  @override
  String get carPlay => 'Phát';

  @override
  String get carQueues => 'Hàng đợi';

  @override
  String get carRecent => 'Gần đây';

  @override
  String get carReconnecting => 'Đang kết nối lại';

  @override
  String get carResume => 'Tiếp tục';

  @override
  String get carRinging => 'Đang đổ chuông';

  @override
  String get carRooms => 'Phòng hội nghị';

  @override
  String get carRunningNow => 'Đang diễn ra';

  @override
  String get carSignedOutText => 'Đăng nhập vào NeoPBX khi bạn đã đỗ xe.';

  @override
  String get carSignedOutTitle => 'Chưa đăng nhập';

  @override
  String carStartsAt(String time) {
    return 'Bắt đầu lúc $time';
  }

  @override
  String get carStatus => 'Trạng thái';

  @override
  String get carStop => 'Dừng';

  @override
  String get carSwap => 'Hoán đổi';

  @override
  String get carTalking => 'Trong cuộc gọi';

  @override
  String get carTeam => 'Nhóm';

  @override
  String get carToday => 'Hôm nay';

  @override
  String get carTransfer => 'Chuyển tiếp';

  @override
  String get carTransferTo => 'Chuyển tiếp đến';

  @override
  String get carUnmute => 'Bật tiếng';

  @override
  String get carUnreachableText => 'Hệ thống điện thoại không phản hồi. NeoPBX sẽ tự thử lại.';

  @override
  String get carVoicemail => 'Hộp thư thoại';

  @override
  String carWaiting(String count) {
    return '$count đang chờ';
  }

  @override
  String get carYourRoom => 'Phòng của bạn';

  @override
  String get chatActionFailed => 'Không thực hiện được. Thử lại.';

  @override
  String get chatAddMember => 'Thêm';

  @override
  String get chatAddPeople => 'Thêm người';

  @override
  String get chatAttach => 'Đính kèm tệp';

  @override
  String get chatAttachedFiles => 'Tệp đính kèm';

  @override
  String get chatBackToList => 'Quay lại danh sách cuộc trò chuyện';

  @override
  String get chatCameraOff =>
      'Máy ảnh đang tắt cho NeoPBX. Hãy bật Máy ảnh cho NeoPBX trong phần cài đặt của điện thoại rồi thử lại.';

  @override
  String get chatCameraUnavailable => 'Thiết bị này không có máy ảnh.';

  @override
  String get chatCancelEdit => 'Dừng sửa';

  @override
  String get chatCancelReply => 'Hủy trả lời';

  @override
  String get chatChooseFile => 'Chọn tệp';

  @override
  String get chatChooseMembers => 'Chọn thành viên';

  @override
  String get chatChoosePerson => 'Chọn một người';

  @override
  String get chatChoosePhoto => 'Chọn ảnh';

  @override
  String get chatClose => 'Đánh dấu đã xử lý';

  @override
  String get chatCloseText =>
      'Cuộc trò chuyện sẽ rời khỏi danh sách đang mở. Tin nhắn mới từ người đó sẽ bắt đầu cuộc trò chuyện mới.';

  @override
  String chatCloseTitle(String title) {
    return 'Đánh dấu $title đã xử lý?';
  }

  @override
  String get chatClosedDone => 'Đã đánh dấu cuộc trò chuyện là đã xử lý.';

  @override
  String get chatClosedNotice => 'Cuộc trò chuyện này đã được xử lý. Mở lại để trả lời.';

  @override
  String get chatContactOptedOut => 'Không muốn nhận tin nhắn (STOP)';

  @override
  String get chatConversationActions => 'Thao tác cuộc trò chuyện';

  @override
  String get chatConversations => 'Cuộc trò chuyện';

  @override
  String get chatCopied => 'Đã sao chép vào bảng nhớ tạm';

  @override
  String get chatCopy => 'Sao chép';

  @override
  String get chatDayToday => 'Hôm nay';

  @override
  String get chatDayYesterday => 'Hôm qua';

  @override
  String get chatDecline => 'Từ chối';

  @override
  String get chatDelete => 'Xóa';

  @override
  String get chatDeleteMessage => 'Xóa tin nhắn';

  @override
  String get chatDeleteMessageText =>
      'Mọi người trong cuộc trò chuyện sẽ thấy có tin nhắn bị xóa. Nội dung và tệp của nó sẽ mất.';

  @override
  String get chatDeleteMessageTitle => 'Xóa tin nhắn này?';

  @override
  String get chatDeleteText => 'Toàn bộ tin nhắn và tệp của cuộc trò chuyện sẽ bị xóa với mọi người.';

  @override
  String chatDeleteTitle(String title) {
    return 'Xóa $title?';
  }

  @override
  String get chatDeliveryDelivered => 'Đã giao';

  @override
  String get chatDeliveryFailed => 'Chưa giao';

  @override
  String get chatDeliveryQueued => 'Đang chờ gửi';

  @override
  String get chatDeliverySent => 'Đã gửi';

  @override
  String get chatDepartment => 'Phòng ban';

  @override
  String get chatDepartmentConversation => 'Mọi người trong phòng ban';

  @override
  String chatDraftPrefix(String text) {
    return 'Bản nháp: $text';
  }

  @override
  String get chatEdit => 'Sửa';

  @override
  String get chatEdited => 'đã sửa';

  @override
  String get chatEditing => 'Đang sửa tin nhắn của bạn';

  @override
  String get chatEmptyText => 'Trò chuyện với đồng nghiệp và tin nhắn từ bên ngoài sẽ hiện ở đây.';

  @override
  String get chatEmptyTitle => 'Chưa có cuộc trò chuyện';

  @override
  String get chatExtension => 'Số máy lẻ';

  @override
  String get chatFileOpenFailed => 'Không thể mở tệp.';

  @override
  String chatFileTooLarge(String max) {
    return 'Tệp lớn hơn $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Không cho phép loại tệp này.';

  @override
  String chatFilesCount(String count) {
    return 'Tệp: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Tối đa $max tệp cho mỗi tin nhắn.';
  }

  @override
  String get chatForbidden => 'Bạn không có quyền thực hiện việc này.';

  @override
  String get chatGroupTitle => 'Tên nhóm';

  @override
  String get chatLeave => 'Rời nhóm';

  @override
  String get chatLeaveText => 'Bạn sẽ không còn thấy nhóm này và tin nhắn của nó.';

  @override
  String chatLeaveTitle(String title) {
    return 'Rời khỏi $title?';
  }

  @override
  String get chatLinkOpenFailed => 'Không thể mở liên kết.';

  @override
  String get chatLoadFailed => 'Không thể tải trò chuyện.';

  @override
  String get chatLoadOlder => 'Tải tin nhắn cũ hơn';

  @override
  String get chatLoadingConversations => 'Đang tải cuộc trò chuyện.';

  @override
  String get chatLoadingMembers => 'Đang tải thành viên.';

  @override
  String get chatLoadingMessages => 'Đang tải tin nhắn.';

  @override
  String get chatLoadingPeople => 'Đang tải danh sách người.';

  @override
  String chatLost(String title) {
    return 'Bạn không còn thấy cuộc trò chuyện $title.';
  }

  @override
  String get chatMakeAdmin => 'Đặt làm quản trị viên';

  @override
  String get chatMakeMember => 'Đặt làm thành viên';

  @override
  String get chatMakeOwner => 'Chuyển quyền chủ nhóm';

  @override
  String chatMemberActions(String name) {
    return 'Thao tác cho $name';
  }

  @override
  String get chatMembers => 'Thành viên';

  @override
  String chatMembersCount(String count) {
    return 'Thành viên: $count';
  }

  @override
  String get chatMembersFailed => 'Không thể tải danh sách thành viên.';

  @override
  String chatMembersTitle(String title) {
    return 'Thành viên của $title';
  }

  @override
  String get chatMessageActions => 'Thao tác tin nhắn';

  @override
  String get chatMessageDeleted => 'Tin nhắn này đã bị xóa.';

  @override
  String chatMessageTo(String title) {
    return 'Tin nhắn gửi $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Tin nhắn với $title';
  }

  @override
  String get chatMessagesMatching => 'Tin nhắn';

  @override
  String get chatMute => 'Tắt tiếng';

  @override
  String get chatMuted => 'Đã tắt tiếng. Bạn chỉ nhận thông báo khi có tin nhắn nhắc đến bạn.';

  @override
  String get chatNew => 'Cuộc trò chuyện mới';

  @override
  String get chatNewDirect => 'Một người';

  @override
  String get chatNewGroup => 'Một nhóm';

  @override
  String get chatNewKind => 'Trò chuyện với';

  @override
  String get chatNewMessage => 'Tin nhắn mới';

  @override
  String chatNewMessageFrom(String name) {
    return 'Tin nhắn mới từ $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Cuộc trò chuyện mới';

  @override
  String get chatNoConversation => 'Chưa mở cuộc trò chuyện nào';

  @override
  String get chatNoConversationsFiltered => 'Không có cuộc trò chuyện phù hợp.';

  @override
  String get chatNoMembers => 'Không có thành viên.';

  @override
  String get chatNoMessages => 'Chưa có tin nhắn nào. Hãy viết tin nhắn đầu tiên.';

  @override
  String get chatNoPeople => 'Chưa có ai để bạn trò chuyện.';

  @override
  String get chatNoPeopleFound => 'Không tìm thấy ai phù hợp.';

  @override
  String get chatNoPermission => 'Bạn không có quyền làm việc này. Hãy hỏi quản trị viên.';

  @override
  String get chatNoSmsNumbers => 'Chưa có số nào của bạn nhận SMS.';

  @override
  String get chatNotificationChannel => 'Tin nhắn trò chuyện';

  @override
  String get chatNotificationMarkRead => 'Đánh dấu đã đọc';

  @override
  String get chatNotificationReply => 'Trả lời';

  @override
  String get chatNotificationReplyHint => 'Viết câu trả lời';

  @override
  String get chatNumbersFailed => 'Không thể tải các số SMS.';

  @override
  String chatOfferedTo(String name) {
    return 'đang giao cho $name';
  }

  @override
  String get chatOfferedToYou => 'đang giao cho bạn';

  @override
  String get chatOffline => 'Ngoại tuyến';

  @override
  String get chatOfflineQueued => 'Đang chờ kết nối';

  @override
  String get chatOnline => 'Trực tuyến';

  @override
  String get chatOpen => 'Mở';

  @override
  String get chatOpenFile => 'Mở tệp';

  @override
  String get chatPeopleFailed => 'Không thể tải danh sách người.';

  @override
  String chatPersonInfo(String name) {
    return 'Chi tiết về $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Không thể xóa dữ liệu vị trí khỏi ảnh này. Hãy lưu dưới dạng JPEG hoặc PNG, hoặc dùng $chooseFile.';
  }

  @override
  String get chatPick => 'Chọn một cuộc trò chuyện trong danh sách.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Trả lời nhanh';

  @override
  String get chatReadOnlyNotice => 'Nhận cuộc trò chuyện để trả lời.';

  @override
  String chatRemoveFile(String name) {
    return 'Gỡ $name';
  }

  @override
  String get chatRemoveMember => 'Gỡ';

  @override
  String get chatRemoveMemberText => 'Họ sẽ không còn thấy nhóm này và các tin nhắn của nhóm.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'Gỡ $name?';
  }

  @override
  String get chatRename => 'Đổi tên';

  @override
  String get chatRenameTitle => 'Đổi tên nhóm';

  @override
  String get chatReopen => 'Mở lại';

  @override
  String get chatReply => 'Trả lời';

  @override
  String chatReplyingTo(String name) {
    return 'Đang trả lời $name';
  }

  @override
  String get chatRetry => 'Thử lại';

  @override
  String get chatRoleAdmin => 'Quản trị viên';

  @override
  String get chatRoleMember => 'Thành viên';

  @override
  String get chatRoleOwner => 'Chủ nhóm';

  @override
  String get chatSaveEdit => 'Lưu';

  @override
  String get chatSaveFile => 'Lưu tệp';

  @override
  String get chatSearchConversations => 'Tìm cuộc trò chuyện';

  @override
  String get chatSearchPeople => 'Tìm người';

  @override
  String get chatSeen => 'Đã xem';

  @override
  String get chatSend => 'Gửi';

  @override
  String get chatSendFailed => 'Không thể gửi tin nhắn.';

  @override
  String get chatSending => 'Đang gửi';

  @override
  String get chatShowAll => 'Tất cả';

  @override
  String get chatShowClosed => 'Đã xong';

  @override
  String get chatShowExternal => 'Khách hàng';

  @override
  String get chatShowLabel => 'Hiển thị';

  @override
  String get chatShowMine => 'Của tôi';

  @override
  String get chatShowTeam => 'Nhóm';

  @override
  String get chatShowWaiting => 'Đang chờ';

  @override
  String get chatSignedOut => 'Đăng nhập lại để đọc và gửi tin nhắn.';

  @override
  String get chatSmsFirstMessage => 'Tin nhắn đầu tiên';

  @override
  String get chatSmsFrom => 'Gửi từ';

  @override
  String get chatSmsTo => 'Đến số';

  @override
  String get chatSmsToHint => 'Như cách bạn bấm gọi, ví dụ 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS tới $number';
  }

  @override
  String get chatSomeone => 'Ai đó';

  @override
  String get chatStart => 'Bắt đầu';

  @override
  String get chatStartFailed => 'Không thể bắt đầu cuộc trò chuyện.';

  @override
  String get chatStateActive => 'Đã nhận';

  @override
  String get chatStateClosed => 'Đã xong';

  @override
  String get chatStateWaiting => 'Đang chờ';

  @override
  String chatSystemClosed(String name) {
    return '$name đã đánh dấu cuộc trò chuyện là đã xử lý.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Đã đóng sau $days ngày không có tin nhắn.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name muốn nhận tin nhắn trở lại.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name đã yêu cầu ngừng nhận tin nhắn.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name đã tạo nhóm $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name đã đổi tên nhóm thành $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name đã thêm $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name đã rời nhóm.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name đã gỡ $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name đã đặt $member làm quản trị viên.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name đã đặt $member làm thành viên.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name đã chuyển quyền chủ nhóm cho $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name đã mở lại cuộc trò chuyện.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name đã nhận cuộc trò chuyện.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name đã chuyển cuộc trò chuyện về lại $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name đã chuyển cuộc trò chuyện cho $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'Một nhân viên đã kết thúc cuộc trò chuyện của khách truy cập.';

  @override
  String get chatSystemVisitorLeft => 'Khách truy cập đã rời cuộc trò chuyện.';

  @override
  String get chatSystemVisitorMissed => 'Không ai trả lời kịp. Khách truy cập đã được đề nghị để lại tin nhắn.';

  @override
  String get chatSystemVisitorOfflineMessage => 'Khách truy cập đã để lại tin nhắn khi không có ai trực.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Nhận';

  @override
  String get chatTakePhoto => 'Chụp ảnh';

  @override
  String chatTakenBy(String name) {
    return 'do $name phụ trách';
  }

  @override
  String get chatTeamArchived => 'Đã lưu trữ vào một đích sao lưu';

  @override
  String chatTooLong(String max) {
    return 'Tin nhắn dài hơn $max ký tự.';
  }

  @override
  String get chatTranscriptHint => 'Để trống nếu không muốn gửi email.';

  @override
  String get chatTranscriptTo => 'Gửi bản ghi cuộc trò chuyện qua email tới';

  @override
  String get chatTransfer => 'Chuyển tiếp';

  @override
  String chatTransferBack(String name) {
    return 'Trả về $name, nơi người trả lời đầu tiên sẽ tiếp nhận';
  }

  @override
  String get chatTransferFailed => 'Không thể chuyển tiếp cuộc trò chuyện.';

  @override
  String chatTransferTitle(String title) {
    return 'Chuyển tiếp $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'Số người đang nhập: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name đang nhập.';
  }

  @override
  String get chatUnmute => 'Bật tiếng';

  @override
  String get chatUploadFailed => 'Không thể tải tệp lên.';

  @override
  String chatUploading(String percent) {
    return 'Đang tải lên, $percent%';
  }

  @override
  String get chatWriteMessage => 'Viết tin nhắn';

  @override
  String get chatYou => 'Bạn';

  @override
  String chatYouNamed(String name) {
    return '$name (bạn)';
  }

  @override
  String get close => 'Đóng';

  @override
  String get commonBack => 'Quay lại';

  @override
  String get commonContinue => 'Tiếp tục';

  @override
  String get commonCopied => 'Đã sao chép vào bảng nhớ tạm';

  @override
  String get commonDone => 'Xong';

  @override
  String get commonLoading => 'Đang tải...';

  @override
  String get commonNobodyMatches => 'Không có ai khớp.';

  @override
  String get commonNone => 'Không có';

  @override
  String get commonOff => 'Tắt';

  @override
  String get commonOn => 'Bật';

  @override
  String get commonReadOnlyPage => 'Bạn có thể xem trang này nhưng không thể thay đổi.';

  @override
  String get commonRefresh => 'Làm mới';

  @override
  String get commonRetry => 'Thử lại';

  @override
  String get commonToday => 'Hôm nay';

  @override
  String get commonYesterday => 'Hôm qua';

  @override
  String get contactKindFax => 'Fax';

  @override
  String get contactKindHome => 'Nhà';

  @override
  String get contactKindMobile => 'Di động';

  @override
  String get contactKindOther => 'Khác';

  @override
  String get contactKindWork => 'Cơ quan';

  @override
  String get contactsCompany => 'Công ty';

  @override
  String get contactsEmail => 'Email';

  @override
  String get contactsEmptyText => 'Các liên hệ từ danh bạ của tổng đài sẽ hiển thị tại đây.';

  @override
  String get contactsEmptyTitle => 'Chưa có liên hệ nào';

  @override
  String get contactsLoadFailed => 'Không thể tải danh bạ.';

  @override
  String contactsMoreThanShown(String count) {
    return 'Đang hiển thị $count mục đầu. Hãy tìm kiếm để thấy các mục khác.';
  }

  @override
  String get contactsNoMatch => 'Không có kết quả phù hợp.';

  @override
  String get contactsNotFound => 'Không tìm thấy liên hệ';

  @override
  String get contactsOnPhone => 'Trên điện thoại này';

  @override
  String get contactsPermissionAllow => 'Cho phép danh bạ';

  @override
  String get contactsPermissionDeniedText =>
      'Quyền truy cập danh bạ đang tắt trong cài đặt điện thoại. Danh bạ chỉ ở trên thiết bị này và không bao giờ được tải lên.';

  @override
  String get contactsPermissionText => 'NeoPBX chỉ đọc danh bạ điện thoại trên thiết bị này và không bao giờ tải lên.';

  @override
  String get contactsPermissionTitle => 'Danh bạ trên điện thoại này';

  @override
  String get contactsPersonal => 'Cá nhân';

  @override
  String get contactsPhoneEmptyText => 'Các liên hệ có số điện thoại trong danh bạ máy sẽ hiển thị tại đây.';

  @override
  String get contactsPhoneEmptyTitle => 'Không có liên hệ nào trên điện thoại này';

  @override
  String get contactsPhonebook => 'Danh bạ';

  @override
  String get contactsSearch => 'Tìm liên hệ';

  @override
  String get contactsSourceCompany => 'Danh bạ công ty';

  @override
  String get contactsSourcePersonal => 'Danh bạ cá nhân';

  @override
  String get dayFriday => 'Thứ Sáu';

  @override
  String get dayMonday => 'Thứ Hai';

  @override
  String get daySaturday => 'Thứ Bảy';

  @override
  String get daySunday => 'Chủ Nhật';

  @override
  String get dayThursday => 'Thứ Năm';

  @override
  String get dayTuesday => 'Thứ Ba';

  @override
  String get dayWednesday => 'Thứ Tư';

  @override
  String get decline => 'Từ chối';

  @override
  String get deleteLabel => 'Xóa';

  @override
  String get desktopAppLockHint =>
      'Khóa việc mở ứng dụng bằng Windows Hello, Touch ID hoặc mật khẩu máy tính. Cuộc gọi đến và thông báo vẫn hiện.';

  @override
  String get desktopAppLockUnavailable => 'Hãy thiết lập Windows Hello hoặc Touch ID trên máy tính này trước.';

  @override
  String get desktopCallPageAnswered => 'Khi tôi trả lời';

  @override
  String desktopCallPageHint(String number) {
    return 'Một địa chỉ web có $number ở chỗ số của người gọi, ví dụ một tìm kiếm trong hệ thống khách hàng của bạn. Để trống nếu không muốn mở gì.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Nhập địa chỉ web bắt đầu bằng https:// và chứa $number đúng một lần.';
  }

  @override
  String get desktopCallPageRinging => 'Khi đổ chuông';

  @override
  String get desktopCallPageTitle => 'Trang cho cuộc gọi đến';

  @override
  String get desktopClearSearch => 'Xóa tìm kiếm';

  @override
  String get desktopCloseToTray => 'Tiếp tục chạy khi đóng';

  @override
  String get desktopDock => 'Gắn';

  @override
  String get desktopDockMainScreen => 'Màn hình chính';

  @override
  String desktopDockScreen(String number) {
    return 'Màn hình $number';
  }

  @override
  String get desktopDockToEdge => 'Gắn vào cạnh màn hình';

  @override
  String get desktopDockWhere => 'Gắn NeoPBX ở đâu?';

  @override
  String get desktopDockWhereText => 'Hai bên màn hình này đều có màn hình khác. Hãy chọn màn hình và cạnh.';

  @override
  String get desktopEnrolAccountNote =>
      'Hãy chắc rằng bạn tin tưởng hệ thống điện thoại này trước khi tiếp tục. Máy tính này sẽ đăng nhập vào tài khoản đã tạo mã.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Máy tính này đã đăng nhập $account trên hệ thống điện thoại này. Tiếp tục sẽ thay thế lần đăng nhập đó.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Bản in sẽ chờ trong hàng đợi in cho đến khi bạn mở NeoPBX.';

  @override
  String get desktopFaxBackgroundSwitch => 'Mở NeoPBX khi có tài liệu được in';

  @override
  String get desktopFaxNotSaved => 'Không thể lưu cài đặt máy in. Hãy thiết lập lại máy in.';

  @override
  String get desktopFaxPopupAdd => 'Thêm trang';

  @override
  String get desktopFaxPopupAnother => 'Đã nhận thêm một bản in';

  @override
  String get desktopFaxPopupCancelled => 'Đã hủy in.';

  @override
  String get desktopFaxPopupMore => 'Tùy chọn khác';

  @override
  String get desktopFaxPopupNotAllowed => 'Tài khoản này không được gửi fax. Chưa có gì được gửi.';

  @override
  String get desktopFaxPopupPrintout => 'Bản in';

  @override
  String get desktopFaxPopupReceiving => 'Đang nhận bản in';

  @override
  String get desktopFaxPopupWaitingServer => 'Đang chờ hệ thống điện thoại.';

  @override
  String get desktopFaxPreviewReadyOff => 'Bản in hiển thị chậm hơn khoảng một giây.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Giữ sẵn bản xem trước fax';

  @override
  String get desktopFaxPrintoutsLostOne => '1 bản in bị mất khi NeoPBX đóng. Hãy in lại.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return '$count bản in bị mất khi NeoPBX đóng. Hãy in lại.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 bản in đang chờ';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count bản in đang chờ';
  }

  @override
  String get desktopFaxQuitBack => 'Quay lại';

  @override
  String get desktopFaxQuitDiscard => 'Thoát và bỏ';

  @override
  String get desktopFaxQuitUnknown =>
      'Có thể có bản in đang chờ. Quay lại để kiểm tra máy in hoặc thoát và bỏ các bản in đó.';

  @override
  String get desktopFaxQuitWaitingOne => '1 bản in đang chờ và sẽ bị bỏ.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count bản in đang chờ và sẽ bị bỏ.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'Đã xóa một bản in từ tài khoản khác. NeoPBX Fax chỉ nhận bản in từ tài khoản của bạn.';

  @override
  String get desktopFaxRefusedFull =>
      'Bản in không được nhận: có quá nhiều trang đang chờ. Hãy gửi hoặc hủy chúng trước.';

  @override
  String get desktopFaxRemove => 'Gỡ máy in';

  @override
  String get desktopFaxSettingsTitle => 'Máy in fax';

  @override
  String get desktopFaxSetup => 'Thiết lập máy in';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Để in trong nền, hãy khởi động lại NeoPBX mà không dùng quyền quản trị viên.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name đã sẵn sàng.';
  }

  @override
  String get desktopFaxStateBusy => 'Đang thiết lập máy in';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'Máy in fax đang được dùng trên $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name vẫn hoạt động như trước. Quản trị viên thiết lập lại một lần nữa để hoàn tất bản cập nhật.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'Một máy in khác trên máy tính này đã dùng tên của máy in fax. Quản trị viên đổi tên hoặc gỡ máy in đó, rồi thiết lập máy in fax.';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'Tài khoản của bạn không được thêm máy in. Quản trị viên có thể cho phép một lần.';

  @override
  String get desktopFaxStateNoSpooler => 'Máy tính này không có hệ thống in. Hãy cài CUPS để dùng máy in fax.';

  @override
  String get desktopFaxStatePolicyOff => 'Quản trị viên đã tắt máy in fax.';

  @override
  String get desktopFaxStatePortTaken =>
      'Một chương trình khác đang dùng cổng của máy in fax. Hãy thiết lập máy in để chuyển nó sang một cổng trống.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'Máy in fax không dùng được thư mục NeoPBX lưu dữ liệu. Hãy liên hệ quản trị viên.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name đã sẵn sàng. Bản in chờ trong hàng đợi in khi NeoPBX đóng.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'Quản trị viên cần thiết lập lại máy in fax.';

  @override
  String get desktopFaxStateSignedOut =>
      'Máy in sẽ xuất hiện khi bạn đăng nhập vào một hệ thống điện thoại cho phép bạn gửi fax.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Tài khoản của bạn không thể xóa $name. Hãy nhờ quản trị viên xóa máy in này trong phần cài đặt máy in của máy tính.';
  }

  @override
  String get desktopFaxStorage => 'Máy in fax không thể truy cập chuỗi khóa. Hãy mở khóa rồi thử lại.';

  @override
  String get desktopFaxUnavailable =>
      'Máy in fax không khả dụng. Hãy kiểm tra các máy in trên máy tính này và thử lại.';

  @override
  String get desktopFaxUnreadable => 'Không đọc được bản in. Hãy in lại.';

  @override
  String get desktopIncomingTitle => 'Cuộc gọi đến';

  @override
  String get desktopKeepInTray => 'Tiếp tục chạy trong khay hệ thống khi đóng cửa sổ';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => 'Dấu cách';

  @override
  String get desktopLinkEmergency => 'Đây là số khẩn cấp. Hãy kiểm tra trước khi gọi.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Từ liên kết $scheme';
  }

  @override
  String get desktopLinkNoSystem => 'Hãy thêm một hệ thống điện thoại trước, rồi mở lại liên kết.';

  @override
  String get desktopLinkPrefill => 'Đưa vào bàn phím số';

  @override
  String get desktopLinkTitle => 'Gọi từ liên kết điện thoại';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX không ghi nhật ký vì không thể đặt thư mục này thành riêng tư. Hãy xóa thư mục rồi khởi động lại NeoPBX.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX không ghi nhật ký vì không thể ghi vào thư mục này. Hãy kiểm tra dung lượng đĩa còn trống rồi khởi động lại NeoPBX.';

  @override
  String get desktopMicText =>
      'NeoPBX cần micrô để gọi và nhận cuộc gọi. Cho phép micrô cho NeoPBX trong cài đặt của máy tính, rồi quay lại.';

  @override
  String get desktopMoveBack => 'Chuyển lại về máy tính này';

  @override
  String get desktopNameOnComputer => 'Tên trên máy tính này';

  @override
  String get desktopNotifyPermissionOff => 'Thông báo đang tắt trong cài đặt của máy tính.';

  @override
  String get desktopOfflineTitle => 'Không thể kết nối máy chủ';

  @override
  String get desktopOpenLinks => 'Mở liên kết điện thoại (tel:, callto: và sip:) bằng NeoPBX';

  @override
  String get desktopOpenLogFolder => 'Mở thư mục nhật ký';

  @override
  String get desktopOpenSystemSettings => 'Mở cài đặt hệ thống';

  @override
  String get desktopPaperFailed => 'Không đọc được máy in của máy tính này.';

  @override
  String desktopPaperRefused(String printers) {
    return 'Quản trị viên đã gỡ $printers. Tắt rồi bật lại mục này để cung cấp lại.';
  }

  @override
  String get desktopPaperSwitch => 'In fax nhận được trên các máy in của máy tính này';

  @override
  String get desktopPasskeyNone => 'Không tìm thấy khóa truy cập cho hệ thống điện thoại này trên máy tính này.';

  @override
  String get desktopPhoneLinks => 'Mở liên kết điện thoại bằng NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'Không đọc được chính sách trên máy tính này: $reason. Máy in fax và khởi động khi đăng nhập vẫn tắt cho đến khi đọc được.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'Không đọc được chính sách trên máy tính này: $reason. Những gì nó đặt lần trước vẫn được áp dụng.';
  }

  @override
  String get desktopPolicyNote => 'Quản trị viên của bạn đã đặt một số cài đặt này cho máy tính này.';

  @override
  String get desktopPolicyReasonJson => 'tệp không phải JSON hợp lệ';

  @override
  String get desktopPolicyReasonLink => 'tệp là một liên kết';

  @override
  String get desktopPolicyReasonOther => 'không thể kiểm tra';

  @override
  String get desktopPolicyReasonOwner => 'chủ sở hữu không phải quản trị viên';

  @override
  String get desktopPolicyReasonSize => 'tệp quá lớn';

  @override
  String get desktopPolicyReasonUnchecked => 'không thể kiểm tra tệp trên máy tính này';

  @override
  String get desktopPolicyReasonWritable => 'tài khoản khác có thể thay đổi tệp hoặc thư mục của nó';

  @override
  String desktopPolicyRefused(String reason) {
    return 'Đã tìm thấy tệp chính sách nhưng không được dùng: $reason.';
  }

  @override
  String get desktopPolicySet => 'Do quản trị viên của bạn đặt';

  @override
  String desktopPopupOn(String line) {
    return 'Trên $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'Lệnh gác máy chưa đến được máy chủ, nên bên kia có thể vẫn còn kết nối. Nếu NeoPBX tiếp tục chạy, ứng dụng sẽ gửi lệnh gác máy ngay khi máy chủ hoạt động lại.';

  @override
  String get desktopRecoveryText =>
      'Mỗi mã giúp bạn đăng nhập một lần nếu bạn không còn dùng được máy tính này. Hãy cất giữ chúng ở nơi an toàn. Bạn chỉ thấy chúng lúc này.';

  @override
  String get desktopRemoveFromComputer => 'Xóa khỏi máy tính này';

  @override
  String get desktopRingDevice => 'Đổ chuông trên';

  @override
  String get desktopRingDeviceGone => 'Chưa kết nối: đổ chuông ở đầu ra của máy tính';

  @override
  String get desktopRingNeedsMicrophone => 'Để đổ chuông trên tai nghe, NeoPBX cần quyền dùng micrô.';

  @override
  String get desktopRingToneSystem => 'Mặc định';

  @override
  String get desktopSameAsComputer => 'Giống máy tính';

  @override
  String get desktopSearchAccount => 'tài khoản máy chủ địa chỉ';

  @override
  String get desktopSearchBrowser => 'URL CRM trang web trình duyệt người gọi';

  @override
  String get desktopSearchChat => 'trò chuyện xem trước riêng tư thông báo';

  @override
  String get desktopSearchClipboard => 'bảng nhớ tạm dán số';

  @override
  String get desktopSearchDock => 'màn hình ghim vị trí';

  @override
  String get desktopSearchLogout => 'đăng xuất thoát ngắt kết nối';

  @override
  String get desktopSearchPrinter => 'máy in in fax hàng đợi';

  @override
  String get desktopSearchShortcut => 'phím tắt tổ hợp phím';

  @override
  String get desktopSearchSound => 'chuông nhạc chuông loa tai nghe đầu ra thiết bị âm thanh';

  @override
  String get desktopSearchStartup => 'tự động khởi động đăng nhập';

  @override
  String get desktopSearchStatus => 'hiện diện sẵn sàng không làm phiền';

  @override
  String get desktopSearchSupport => 'hỗ trợ trợ giúp khắc phục sự cố nhật ký';

  @override
  String get desktopSearchTheme => 'chủ đề màu giao diện chế độ ban đêm';

  @override
  String get desktopSearchTray => 'khay nền đóng cửa sổ';

  @override
  String get desktopSessionsEndThisComputer =>
      'Thao tác này đăng xuất máy tính này khỏi hệ thống điện thoại này. Bạn có thể đăng nhập lại sau.';

  @override
  String get desktopSessionsThisComputer => 'Máy tính này';

  @override
  String get desktopSettingsKeyboard => 'Phím tắt';

  @override
  String get desktopSettingsNoMatch => 'Không có cài đặt nào khớp với tìm kiếm.';

  @override
  String get desktopSettingsSearch => 'Tìm cài đặt';

  @override
  String get desktopSettingsSound => 'Âm thanh';

  @override
  String get desktopSetupPasskey => 'Dùng khóa truy cập trên máy tính này';

  @override
  String get desktopShortcutCallSelection => 'Gọi số đã chọn';

  @override
  String get desktopShortcutCopy => 'Sao chép một số trong bất kỳ chương trình nào và nhấn phím tắt.';

  @override
  String get desktopShortcutInvalid =>
      'Phím tắt này không dùng được. Hãy dùng phím bổ trợ như Ctrl, Alt hoặc Shift với một phím, ví dụ Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Không có';

  @override
  String get desktopShortcutPress => 'Nhấn các phím, hoặc Backspace để bỏ';

  @override
  String get desktopShortcutSelect => 'Chọn một số trong bất kỳ chương trình nào và nhấn phím tắt.';

  @override
  String get desktopShortcutTaken => 'Một chương trình khác đang dùng phím tắt này. Hãy chọn phím khác.';

  @override
  String get desktopShortcutWayland =>
      'Màn hình này không cho ứng dụng dùng phím tắt khi chương trình khác đang ở phía trước.';

  @override
  String get desktopShortcutsTitle => 'Bàn phím';

  @override
  String get desktopSignOutComputer => 'Đăng xuất khỏi máy tính này';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Bạn sẽ không nhận cuộc gọi từ $name trên máy tính này cho đến khi đăng nhập lại.';
  }

  @override
  String get desktopSignOutSystem => 'Đăng xuất khỏi tổng đài này';

  @override
  String get desktopStartAtSignIn => 'Khởi động NeoPBX khi bạn đăng nhập vào máy tính này';

  @override
  String get desktopStartTitle => 'Khởi động và liên kết điện thoại';

  @override
  String get desktopStartup => 'Khởi động khi đăng nhập';

  @override
  String get desktopStripAskBeforeCall => 'Hỏi trước khi gọi từ dải';

  @override
  String desktopStripCallPerson(String name) {
    return 'Gọi cho $name?';
  }

  @override
  String get desktopStripEdge => 'Cạnh màn hình';

  @override
  String get desktopStripEdgeLeft => 'Trái';

  @override
  String get desktopStripEdgeRight => 'Phải';

  @override
  String get desktopStripFold => 'Thu gọn';

  @override
  String get desktopStripMacCovers =>
      'macOS không chừa cạnh màn hình cho ứng dụng, nên cửa sổ khác có thể nằm dưới NeoPBX.';

  @override
  String get desktopStripNoDock =>
      'Màn hình nền này không cho ứng dụng giữ chỗ ở cạnh màn hình, nên NeoPBX mở thành cửa sổ thường.';

  @override
  String get desktopStripOpen => 'Mở';

  @override
  String get desktopStripSearch => 'Tên hoặc số';

  @override
  String desktopTrayCall(String name) {
    return 'Gọi $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Gọi từ $system';
  }

  @override
  String get desktopTrayInCall => 'Đang gọi';

  @override
  String get desktopTrayKeepRunning => 'Tiếp tục chạy';

  @override
  String get desktopTrayQuit => 'Thoát';

  @override
  String get desktopTrayReady => 'Sẵn sàng gọi';

  @override
  String get desktopTrayRinging => 'Có cuộc gọi đang đổ chuông';

  @override
  String get desktopTraySettings => 'Cài đặt…';

  @override
  String get desktopTrayShow => 'Hiện NeoPBX';

  @override
  String get desktopUpdateBadSignature =>
      'Một bản cập nhật không qua được kiểm tra: chữ ký của nó không phải của NeoPBX. Không có gì được cài đặt.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'Đã có phiên bản $version. Quản trị viên của bạn cài nó trên máy tính này.';
  }

  @override
  String get desktopUpdateByItself => 'Cài đặt bản cập nhật khi không dùng NeoPBX';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX không thể tìm bản cập nhật. Ứng dụng sẽ thử lại sau.';

  @override
  String desktopUpdateFailed(String version) {
    return 'Không thể cài phiên bản $version. NeoPBX vẫn chạy như trước.';
  }

  @override
  String get desktopUpdateFailedShort => 'Cập nhật thất bại';

  @override
  String desktopUpdateInstall(String version) {
    return 'Cài đặt phiên bản $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'Một lần cài đặt phần mềm trước đó trên máy tính này đã bị gián đoạn. Quản trị viên phải chạy “sudo dpkg --configure -a” trước khi có thể cài đặt bản cập nhật.';

  @override
  String get desktopUpdateLocked => 'Một chương trình khác đang cài đặt phần mềm. Hãy thử cập nhật lại sau.';

  @override
  String get desktopUpdateNoSpace => 'Máy tính này không đủ dung lượng trống cho bản cập nhật.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX không thể tự thay thế trong thư mục của nó. Để nhận bản cập nhật, hãy chuyển AppImage sang thư mục bạn có thể thay đổi.';

  @override
  String get desktopUpdateOthersOpen =>
      'Một người khác đang mở NeoPBX trên máy tính này. Hãy cài bản cập nhật sau khi họ đóng nó.';

  @override
  String desktopUpdateReady(String version) {
    return 'Phiên bản $version đã sẵn sàng. NeoPBX sẽ khởi động lại để dùng.';
  }

  @override
  String get desktopUpdateRestart => 'Khởi động lại';

  @override
  String get desktopUpdateWaiting =>
      'Một bản cập nhật NeoPBX đang được thực hiện trên máy tính này. Bản cập nhật sẽ được cài khi NeoPBX ở đó đã đóng.';

  @override
  String get desktopUpdateWaitsFax =>
      'Một bản fax vẫn đang được gửi đến hệ thống điện thoại. Hãy khởi động lại khi gửi xong.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX cần micrô để ghi lời chào. Cho phép micrô cho NeoPBX trong cài đặt của máy tính, rồi thử lại.';

  @override
  String get desktopWindowMaximize => 'Phóng to';

  @override
  String get desktopWindowMinimize => 'Thu nhỏ';

  @override
  String get desktopWindowRestore => 'Khôi phục';

  @override
  String dialCallAgain(String name, String number) {
    return 'Gọi lại $name, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'Gọi $name';
  }

  @override
  String get dialErase => 'Xóa ký tự cuối';

  @override
  String dialExtension(String number) {
    return 'Số máy lẻ $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Gọi, điền $name';
  }

  @override
  String get dialHash => 'Dấu thăng';

  @override
  String get dialNothingTyped => 'Chưa nhập gì';

  @override
  String get dialPad => 'Bàn phím quay số';

  @override
  String get dialPaste => 'Dán';

  @override
  String get dialPasteNotANumber => 'Nội dung này không chứa số điện thoại.';

  @override
  String get dialPlaceholder => 'Nhập tên hoặc số';

  @override
  String get dialPlus => 'Thêm dấu cộng';

  @override
  String get dialSmartPasteCallCopied => 'Gọi số đã sao chép';

  @override
  String get dialSmartPasteLabel => 'Số từ bảng nhớ tạm';

  @override
  String get dialStar => 'Dấu sao';

  @override
  String get errorAddressBlocked => 'Yêu cầu từ địa chỉ của bạn bị chặn.';

  @override
  String get errorCertificateAuthority =>
      'Thiết bị này không tin cậy tổ chức đã cấp chứng chỉ của địa chỉ này nên ứng dụng không kết nối.';

  @override
  String get errorCertificateExpired =>
      'Chứng chỉ của địa chỉ này đã hết hạn hoặc chưa có hiệu lực nên ứng dụng không kết nối.';

  @override
  String get errorCertificateManaged =>
      'Nếu tổ chức của bạn có tổ chức cấp chứng chỉ riêng, quản trị viên sẽ nhập nó cho NeoPBX trong phần quản lý thiết bị.';

  @override
  String get errorCertificateName => 'Chứng chỉ tại địa chỉ này thuộc về máy chủ khác nên ứng dụng không kết nối.';

  @override
  String get errorNetwork => 'Không kết nối được máy chủ. Hãy kiểm tra kết nối rồi thử lại.';

  @override
  String get errorNoPermission => 'Bạn không có quyền làm việc này. Hãy hỏi quản trị viên.';

  @override
  String get errorRateLimited => 'Quá nhiều yêu cầu. Hãy đợi một chút rồi thử lại.';

  @override
  String get errorServer => 'Máy chủ gặp lỗi. Hãy thử lại.';

  @override
  String get errorTryAgain => 'Thử lại';

  @override
  String get faxActionFailed => 'Không thành công. Hãy thử lại.';

  @override
  String get faxAllBoxes => 'Tất cả';

  @override
  String get faxAnswer => 'Trả lời bằng fax';

  @override
  String get faxApiNoExtension => 'Bạn cần một máy nhánh để gửi fax.';

  @override
  String get faxApiNumberNotAllowed =>
      'Số máy lẻ của bạn không được gọi số này, nên số này cũng không thể nhận fax từ bạn. Hãy hỏi quản trị viên.';

  @override
  String get faxApiNumberUnreachable => 'Không có đường dây nào tới số này. Kiểm tra lại số hoặc hỏi quản trị viên.';

  @override
  String get faxApiPagesBusy => 'Máy chủ đang vẽ nhiều trang fax. Hãy thử lại sau vài giây.';

  @override
  String get faxApiRecipientEmergency => 'Fax không bao giờ gửi tới số khẩn cấp. Hãy gọi số đó.';

  @override
  String get faxApiRecipientHelpLine => 'Fax không bao giờ gửi tới đường dây hỗ trợ. Hãy gọi số đó.';

  @override
  String get faxApiRecipientInternal => 'Số nội bộ này không phải hộp fax. Nhập một số fax.';

  @override
  String get faxApiRecipientOwnBox => 'Đây là số của chính hộp fax. Nhập số fax của người nhận.';

  @override
  String get faxBack => 'Quay lại fax';

  @override
  String get faxCall => 'Gọi';

  @override
  String faxCancelMessage(String name) {
    return 'Fax tới $name sẽ không được gửi. Các trang đã đi vẫn ở bên nhận.';
  }

  @override
  String get faxCancelTitle => 'Dừng fax này?';

  @override
  String get faxCancelled => 'Đã dừng fax.';

  @override
  String get faxCover => 'Trang bìa';

  @override
  String get faxDelete => 'Xóa';

  @override
  String get faxDeleteAsk => 'Xóa…';

  @override
  String get faxDeleteMessage => 'Fax bị xóa với mọi người đọc hộp này.';

  @override
  String faxDeleteTitle(String name) {
    return 'Xóa fax với $name?';
  }

  @override
  String get faxDeleted => 'Đã xóa fax.';

  @override
  String get faxDocuments => 'Tài liệu';

  @override
  String get faxDownloadPdf => 'Tải xuống PDF';

  @override
  String get faxErrorBarred => 'Máy nhánh này không được phép gọi số đó.';

  @override
  String get faxErrorBlocked => 'Số đã bị chặn.';

  @override
  String get faxErrorBusy => 'Đường dây bận.';

  @override
  String get faxErrorCallLimit => 'Máy nhánh của người gửi đã đạt giới hạn cuộc gọi.';

  @override
  String get faxErrorCancelled => 'Bản fax đã bị hủy.';

  @override
  String get faxErrorDocumentError => 'Không đọc được tài liệu fax.';

  @override
  String get faxErrorFailed => 'Bản fax bị lỗi.';

  @override
  String get faxErrorFaxFailed => 'Các máy fax không thể hoàn tất bản fax.';

  @override
  String get faxErrorHungUp => 'Bên kia đã gác máy trong khi fax.';

  @override
  String get faxErrorIncomplete => 'Không phải tất cả các trang đều đến.';

  @override
  String get faxErrorInterrupted => 'Máy chủ khởi động lại khi fax đang chạy.';

  @override
  String faxErrorLineDropped(String page) {
    return 'Đường dây bị ngắt ở trang $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'Máy chủ đã khởi động lại trong lúc gửi fax này nên fax có thể đã đến người nhận. Hãy hỏi họ trước khi gửi lại.';

  @override
  String get faxErrorNegotiationFailed => 'Các máy fax không thống nhất được cách gửi.';

  @override
  String get faxErrorNoAnswer => 'Không ai trả lời.';

  @override
  String get faxErrorNoExtension => 'Người gửi không có máy nhánh.';

  @override
  String get faxErrorNoPages => 'Không có trang nào đến.';

  @override
  String get faxErrorNoRoute => 'Không có quy tắc gọi đi nào áp dụng cho số này.';

  @override
  String get faxErrorNotAFax => 'Số này không trả lời như một máy fax.';

  @override
  String get faxErrorRecipientInvalid => 'Không thể gửi fax tới số này.';

  @override
  String get faxErrorRefused => 'Các cuộc gọi tới số này bị từ chối.';

  @override
  String get faxErrorSenderLeft => 'Người gửi không còn được gửi từ hộp này.';

  @override
  String get faxErrorTimeout => 'Bản fax mất quá nhiều thời gian.';

  @override
  String get faxErrorTooLarge => 'Bản fax quá lớn để lưu.';

  @override
  String get faxErrorTransmissionFailed => 'Các trang không truyền qua được trọn vẹn.';

  @override
  String get faxErrorTrunksFailed => 'Không trunk nào nhận được cuộc gọi.';

  @override
  String get faxErrorUnavailable => 'Không liên lạc được số này.';

  @override
  String get faxErrorUnknownNumber => 'Số không tồn tại.';

  @override
  String faxFileDown(String name) {
    return 'Chuyển $name xuống';
  }

  @override
  String faxFileRemove(String name) {
    return 'Bỏ $name';
  }

  @override
  String faxFileUp(String name) {
    return 'Đưa $name lên';
  }

  @override
  String get faxFiles => 'Tệp';

  @override
  String get faxForward => 'Chuyển tiếp qua email…';

  @override
  String faxForwardDomains(String domains) {
    return 'Chỉ địa chỉ thuộc $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'ten@example.com';

  @override
  String get faxForwardSend => 'Chuyển tiếp';

  @override
  String get faxForwardTitle => 'Chuyển tiếp qua email';

  @override
  String get faxForwardTo => 'Tới';

  @override
  String get faxForwardedOne => 'Fax được gửi qua email.';

  @override
  String get faxFrom => 'Từ';

  @override
  String get faxLeftMinute => 'còn khoảng 1 phút';

  @override
  String faxLeftMinutes(String count) {
    return 'còn khoảng $count phút';
  }

  @override
  String get faxLeftSeconds => 'còn vài giây';

  @override
  String get faxLeftUnderMinute => 'còn chưa đến một phút';

  @override
  String get faxLoadFailed => 'Không tải được fax.';

  @override
  String get faxMarkUnread => 'Đánh dấu chưa đọc';

  @override
  String faxMore(String name) {
    return 'Thêm cho fax với $name';
  }

  @override
  String get faxMyBox => 'Cá nhân';

  @override
  String get faxNew => 'Fax mới';

  @override
  String get faxNewTo => 'Fax mới tới số này';

  @override
  String get faxNoBoxText => 'Hãy xin quản trị viên một hộp fax.';

  @override
  String get faxNoBoxTitle => 'Chưa có hộp fax';

  @override
  String get faxNoCamera => 'Thiết bị này không có camera để quét.';

  @override
  String get faxNoPictures => 'Máy chủ này không hiển thị được các trang. Tải PDF xuống để đọc fax.';

  @override
  String get faxNone => 'Chưa có fax nào.';

  @override
  String get faxNoneFound => 'Không có fax phù hợp.';

  @override
  String get faxNote => 'Ghi chú trên trang bìa';

  @override
  String get faxNotePlaceholder => 'Ghi chú cho người nhận';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'Fax gửi $name chưa được gửi. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'Fax gửi $name đã đi.';
  }

  @override
  String faxPage(String page) {
    return 'Trang $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Trang $page/$pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count trang';
  }

  @override
  String faxPagesOther(String count) {
    return '$count trang';
  }

  @override
  String get faxPagesStrip => 'Các trang';

  @override
  String get faxPhotos => 'Ảnh';

  @override
  String get faxPreview => 'Các trang như người nhận sẽ thấy';

  @override
  String get faxPreviewEmpty => 'Thêm tài liệu hoặc trang bìa để xem các trang.';

  @override
  String get faxPreviewLoading => 'Đang chuẩn bị các trang';

  @override
  String get faxPreviewTo => 'Nhập số fax hoặc tên để bắt đầu.';

  @override
  String get faxPrint => 'In';

  @override
  String get faxPrintAgain => 'In lại';

  @override
  String faxPrintCancelled(String printer) {
    return 'Chưa in: $printer đã bị gỡ.';
  }

  @override
  String get faxPrintElsewhere => 'In trên máy in khác';

  @override
  String get faxPrintElsewhereNone => 'Không có máy in nào khác sẵn sàng.';

  @override
  String faxPrintFailed(String printer) {
    return 'Chưa in trên $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Đã in trên $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Đang in trên $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Có thể đã in trên $printer. Hãy kiểm tra ở đó trước khi in lại.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Đang chờ $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Bỏ';

  @override
  String get faxPrintoutsDiscardMessage => 'Chúng sẽ bị xóa khỏi máy tính này. In lại để gửi.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Bỏ bản in đang chờ?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Bỏ $count bản in đang chờ?';
  }

  @override
  String get faxPrintoutsJoin => 'Thêm các trang vào fax này';

  @override
  String faxPrintoutsMoreOne(String count) {
    return 'Còn $count bản in đang chờ';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return 'Còn $count bản in đang chờ';
  }

  @override
  String get faxPrintoutsOpen => 'Mở';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count bản in đang chờ từ $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count bản in đang chờ từ $time';
  }

  @override
  String get faxProgressConnected => 'Đã kết nối';

  @override
  String get faxProgressDialling => 'Đang quay số';

  @override
  String faxProgressFailed(String reason) {
    return 'Chưa gửi được. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Chưa nhận được. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Đang nhận trang $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, thử lại lúc $time ($attempt/$attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Đang gửi trang $page/$pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Đang gửi trang $page/$pages';
  }

  @override
  String get faxProgressWaiting => 'Đang chờ gửi';

  @override
  String get faxReasonBusy => 'Bận';

  @override
  String get faxReasonCallLimit => 'Đã đạt giới hạn cuộc gọi';

  @override
  String get faxReasonFailed => 'Thất bại';

  @override
  String get faxReasonFaxFailed => 'Các máy fax không hiểu nhau';

  @override
  String get faxReasonHungUp => 'Bên kia đã gác máy';

  @override
  String get faxReasonNoAnswer => 'Không trả lời';

  @override
  String get faxReasonTimeout => 'Quá lâu';

  @override
  String get faxReasonTrunksFailed => 'Không còn đường dây trống';

  @override
  String get faxReasonUnavailable => 'Không liên lạc được';

  @override
  String get faxReceived => 'đã nhận';

  @override
  String get faxRefuseCorrupt => 'Không đọc được một tệp. Mở tệp, lưu lại thành PDF rồi thêm lại.';

  @override
  String get faxRefuseFailed => 'Không chuẩn bị được fax. Thử lại sau giây lát.';

  @override
  String get faxRefuseNoExtension => 'Bạn cần một số máy lẻ để gửi fax. Hãy xin quản trị viên.';

  @override
  String get faxRefuseNumber => 'Đây không phải số fax. Kiểm tra và nhập lại.';

  @override
  String get faxRefusePdf =>
      'Máy chủ này không đọc được PDF. Thêm các trang dưới dạng ảnh hoặc nhờ quản trị viên cài poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'Các tệp lớn hơn $size. Bỏ bớt hoặc quét với độ phân giải thấp hơn.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Một fax có tối đa $pages trang. Bỏ bớt trang hoặc gửi hai fax.';
  }

  @override
  String get faxRefuseUnsupported => 'Tệp này không phải PDF hay ảnh. Lưu thành PDF rồi thêm lại.';

  @override
  String get faxRetried => 'Fax đang được gửi lại.';

  @override
  String get faxScan => 'Quét';

  @override
  String get faxScanAgain => 'Chụp lại';

  @override
  String get faxScanCrop => 'Kéo các góc đến mép trang.';

  @override
  String faxScanName(String page) {
    return 'Bản quét $page';
  }

  @override
  String get faxScanUse => 'Dùng trang';

  @override
  String get faxSearch => 'Tìm fax';

  @override
  String get faxSearchPlaceholder => 'Tên, số hoặc chủ đề';

  @override
  String get faxSend => 'Gửi fax';

  @override
  String get faxSendAgain => 'Gửi lại';

  @override
  String get faxSendNow => 'Gửi';

  @override
  String faxSendPagesOne(String count) {
    return 'Gửi $count trang';
  }

  @override
  String faxSendPagesOther(String count) {
    return 'Gửi $count trang';
  }

  @override
  String get faxSent => 'đã gửi';

  @override
  String get faxShare => 'Chia sẻ PDF';

  @override
  String get faxStageDone => 'Xong';

  @override
  String get faxStatusCancelled => 'Đã hủy';

  @override
  String get faxStop => 'Dừng fax';

  @override
  String get faxSwitch => 'Thư thoại hoặc fax';

  @override
  String faxTabNew(String count) {
    return 'Thư thoại và fax, $count mới';
  }

  @override
  String get faxTo => 'Tới';

  @override
  String get faxToChange => 'Chọn người nhận khác';

  @override
  String get faxToPlaceholder => 'Số fax hoặc tên';

  @override
  String get faxUnknownNumber => 'Số không xác định';

  @override
  String get faxUnread => 'chưa đọc';

  @override
  String forwardActiveAll(String number) {
    return 'Tất cả cuộc gọi đến $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Cuộc gọi khi bận đến $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Cuộc gọi không trả lời đến $number';
  }

  @override
  String get forwardTurnOff => 'Tắt';

  @override
  String forwardingAllCallers(String when) {
    return '$when: tất cả người gọi';
  }

  @override
  String get forwardingAllCallersShort => 'Tất cả người gọi';

  @override
  String get forwardingBoxUnknown => 'Một hộp thư bạn không xem được';

  @override
  String get forwardingBusyNow => 'Bận';

  @override
  String get forwardingCallerPattern => 'Người gọi';

  @override
  String get forwardingCallerPatternHint =>
      'Một số, một máy nhánh, anonymous, hoặc chữ số có * ở đầu hoặc cuối. Để trống cho tất cả người gọi.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Người gọi: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'Chuyển tiếp đã được thay đổi trong lúc đó. Hiện đang hiển thị trạng thái hiện tại; hãy thực hiện lại thay đổi của bạn.';

  @override
  String get forwardingChooseBox => 'Chọn hộp thư';

  @override
  String get forwardingChooseExtension => 'Chọn máy nhánh';

  @override
  String get forwardingColDays => 'Ngày';

  @override
  String get forwardingDaysEvery => 'Mỗi ngày';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, từ $from đến $to';
  }

  @override
  String get forwardingDaysWeekdays => 'Thứ Hai đến thứ Sáu';

  @override
  String get forwardingDaysWeekend => 'Cuối tuần';

  @override
  String get forwardingDid => 'Số được gọi';

  @override
  String get forwardingDidHint => 'Chỉ các cuộc gọi đến số này. Để trống cho mọi cuộc gọi.';

  @override
  String forwardingDidLine(String number) {
    return 'Đến $number';
  }

  @override
  String get forwardingDndNote =>
      'Không làm phiền không đổ chuông thiết bị nào. Cuộc gọi đi đến nơi các quy tắc bên dưới chỉ định, hoặc kết thúc. Trong một giờ sau cuộc gọi khẩn cấp, cuộc gọi từ bên ngoài vẫn đổ chuông vì có thể là dịch vụ khẩn cấp gọi lại.';

  @override
  String get forwardingDuration => 'Trong bao lâu';

  @override
  String get forwardingDurationHint => 'Sau thời gian này trạng thái trở lại trạng thái trước.';

  @override
  String get forwardingDurationNone => 'Đến khi tôi đổi';

  @override
  String get forwardingExceptionAdd => 'Thêm ngoại lệ';

  @override
  String get forwardingExceptionAddTitle => 'Thêm ngoại lệ';

  @override
  String get forwardingExceptionDelete => 'Xóa';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Xóa ngoại lệ $name? Các cuộc gọi của nó lại theo quy tắc trạng thái.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Xóa ngoại lệ';

  @override
  String get forwardingExceptionDeleted => 'Đã xóa ngoại lệ.';

  @override
  String get forwardingExceptionDestination => 'Cuộc gọi đi đâu';

  @override
  String get forwardingExceptionEdit => 'Sửa';

  @override
  String get forwardingExceptionEditTitle => 'Sửa ngoại lệ';

  @override
  String get forwardingExceptionName => 'Tên';

  @override
  String get forwardingExceptionNameHint => 'Để tìm lại dễ dàng, ví dụ Văn phòng Hamburg.';

  @override
  String get forwardingExceptionSave => 'Lưu ngoại lệ';

  @override
  String get forwardingExceptionSaved => 'Đã lưu ngoại lệ.';

  @override
  String get forwardingExceptionUnnamed => 'Không có tên';

  @override
  String get forwardingExceptionsEmpty => 'Không có ngoại lệ. Mọi cuộc gọi theo quy tắc trạng thái.';

  @override
  String get forwardingExceptionsNote =>
      'Ngoại lệ được áp dụng trước quy tắc trạng thái, theo thứ tự này. Ngoại lệ đầu tiên khớp với người gọi, số và giờ sẽ nhận cuộc gọi.';

  @override
  String get forwardingExceptionsTitle => 'Ngoại lệ';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: người gọi từ bên ngoài';
  }

  @override
  String get forwardingFollowHours => 'Đổi trạng thái theo giờ làm việc';

  @override
  String get forwardingFollowHoursHint => 'Trạng thái đặt thủ công có hiệu lực đến lần đổi giờ làm việc tiếp theo.';

  @override
  String get forwardingFrom => 'Từ';

  @override
  String get forwardingHoursInvalid => 'Nhập cả hai giờ hoặc không nhập giờ nào, và hai giờ phải khác nhau.';

  @override
  String get forwardingHoursNote =>
      'Không chọn ngày nghĩa là mọi ngày. Không nhập giờ nghĩa là cả ngày. Giờ tính theo múi giờ của phòng ban.';

  @override
  String get forwardingHoursTitle => 'Ngày và giờ';

  @override
  String get forwardingIgnoreRingGroups => 'Không đổ chuông tôi trong cuộc gọi nhóm đổ chuông';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: người gọi trong tổng đài này';
  }

  @override
  String get forwardingLoadFailed => 'Không tải được.';

  @override
  String get forwardingMessage => 'Tin nhắn';

  @override
  String get forwardingMessageHint => 'Người khác thấy nó cạnh trạng thái của bạn, ví dụ Quay lại lúc 14 giờ.';

  @override
  String get forwardingMobileConfirm => 'Nhận cuộc gọi trên di động bằng phím 1';

  @override
  String get forwardingMobileConfirmHint =>
      'Di động nghe một âm báo và nhận cuộc gọi bằng phím 1. Nếu hộp thư thoại của di động trả lời, cuộc gọi được tính là không trả lời.';

  @override
  String get forwardingMobileNumber => 'Số di động';

  @override
  String get forwardingMobileNumberHint =>
      'Số mà Di động của tôi gọi đến. Cuộc gọi đi ra như cuộc gọi bạn tự gọi, theo chặn cuộc gọi của bạn.';

  @override
  String get forwardingMobileTitle => 'Di động của tôi';

  @override
  String get forwardingMultipleCalls => 'Nhận thêm cuộc gọi khi đang gọi';

  @override
  String get forwardingMultipleCallsHint => 'Tắt: khi bạn đang gọi, cuộc gọi mới theo quy tắc khi bận.';

  @override
  String get forwardingNameCustom1 => 'Tên trạng thái riêng thứ nhất';

  @override
  String get forwardingNameCustom2 => 'Tên trạng thái riêng thứ hai';

  @override
  String get forwardingNamesNote => 'Tên của bạn cho hai trạng thái riêng. Để trống thì dùng tên của tổng đài.';

  @override
  String get forwardingNamesTitle => 'Tên trạng thái';

  @override
  String get forwardingNoExtension =>
      'Tài khoản của bạn không có máy nhánh nên không có trạng thái hay chuyển tiếp. Hãy xin quản trị viên một máy nhánh.';

  @override
  String get forwardingOfficeHoursTitle => 'Giờ làm việc';

  @override
  String get forwardingPickPlace => 'Chọn một đích';

  @override
  String get forwardingPush => 'Báo cho ứng dụng về cuộc gọi đến';

  @override
  String get forwardingQueues => 'Hàng đợi';

  @override
  String get forwardingQueuesHint =>
      'Trạng thái này làm gì với việc đăng nhập hàng chờ của bạn. Đăng xuất đưa bạn ra khỏi hàng chờ và vào lại khi bạn chọn trạng thái không đăng xuất.';

  @override
  String get forwardingQueuesKeep => 'Giữ nguyên';

  @override
  String get forwardingQueuesLogIn => 'Đăng nhập vào hàng đợi của tôi';

  @override
  String get forwardingQueuesLogOut => 'Đăng xuất khỏi hàng đợi của tôi';

  @override
  String get forwardingRebound => 'Đổ chuông lại ở đây khi không ai trả lời ở đó';

  @override
  String get forwardingRingDevices => 'Đổ chuông thiết bị của tôi';

  @override
  String get forwardingRingDevicesHint => 'Tắt thì mọi cuộc gọi đi ngay đến quy tắc không trả lời.';

  @override
  String get forwardingRingMobile => 'Đổ chuông di động của tôi cùng lúc';

  @override
  String get forwardingRingMobileHint => 'Cần một số di động bên dưới.';

  @override
  String get forwardingRingSeconds => 'Thời gian đổ chuông (giây)';

  @override
  String get forwardingRingSecondsHint =>
      'Thiết bị đổ chuông bao lâu trước khi cuộc gọi được tính là không trả lời. 0 dùng thời gian của máy nhánh.';

  @override
  String get forwardingRingSecondsInvalid => 'Thời gian đổ chuông là 0 hoặc từ 5 đến 600 giây.';

  @override
  String get forwardingRulesNote =>
      'Chọn một trạng thái rồi cho biết cuộc gọi đi đâu. Người gọi trong tổng đài này và người gọi từ bên ngoài có thể đi đến nơi khác nhau.';

  @override
  String get forwardingRulesTitle => 'Chuyển tiếp theo trạng thái';

  @override
  String get forwardingSameForAll => 'Giống nhau cho mọi người gọi';

  @override
  String get forwardingSave => 'Lưu chuyển tiếp';

  @override
  String get forwardingSaveFailed => 'Không lưu được chuyển tiếp.';

  @override
  String get forwardingSaved => 'Đã lưu chuyển tiếp.';

  @override
  String get forwardingSendTo => 'Gửi cuộc gọi đến';

  @override
  String get forwardingSkipHolidays => 'Không áp dụng vào ngày lễ';

  @override
  String get forwardingStatusCustom1 => 'Nghỉ trưa';

  @override
  String get forwardingStatusCustom2 => 'Công tác';

  @override
  String get forwardingTargetBusy => 'Tín hiệu bận';

  @override
  String get forwardingTargetCallFlow => 'Luồng cuộc gọi';

  @override
  String get forwardingTargetExtension => 'Máy nhánh khác';

  @override
  String get forwardingTargetExternal => 'Số bên ngoài';

  @override
  String get forwardingTargetFax => 'Hộp fax';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'Một quy tắc của $status thiếu máy nhánh hoặc số.';
  }

  @override
  String get forwardingTargetMenu => 'Menu';

  @override
  String get forwardingTargetMissing => 'Chọn máy nhánh hoặc nhập số.';

  @override
  String get forwardingTargetMyMobile => 'Di động của tôi';

  @override
  String get forwardingTargetNone => 'Không chuyển, kết thúc cuộc gọi';

  @override
  String get forwardingTargetQueue => 'Hàng đợi';

  @override
  String get forwardingTargetRingGroup => 'Nhóm đổ chuông';

  @override
  String get forwardingTargetUnknown => 'Đích mà bạn không thấy được';

  @override
  String get forwardingTargetVoicemail => 'Hộp thư thoại';

  @override
  String get forwardingTo => 'Đến';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Đến $at, sau đó $status';
  }

  @override
  String get forwardingWhenBreak => 'Trong giờ nghỉ';

  @override
  String get forwardingWhenBusy => 'Khi bận';

  @override
  String get forwardingWhenBusyHint => 'Khi bạn không nhận thêm cuộc gọi hoặc từ chối một cuộc gọi.';

  @override
  String get forwardingWhenClosed => 'Ngoài giờ làm việc';

  @override
  String get forwardingWhenHoliday => 'Vào ngày lễ';

  @override
  String get forwardingWhenNoAnswer => 'Khi không ai trả lời';

  @override
  String get forwardingWhenNoAnswerHint =>
      'Sau thời gian đổ chuông, hoặc ngay lập tức nếu không thiết bị nào đổ chuông.';

  @override
  String get forwardingWhenOpen => 'Trong giờ làm việc';

  @override
  String get forwardingWhenTimes => 'Vào ngày và giờ nhất định';

  @override
  String get forwardingWhenUnregistered => 'Khi không có thiết bị nào trực tuyến';

  @override
  String get forwardingWhenUnregisteredHint =>
      'Khi không có điện thoại, ứng dụng hay điện thoại web nào của bạn đăng nhập.';

  @override
  String get hold => 'Giữ máy';

  @override
  String get keypad => 'Bàn phím';

  @override
  String get knockAdmit => 'Cho vào';

  @override
  String knockCount(String count) {
    return 'Đang chờ: $count';
  }

  @override
  String get knockDeny => 'Từ chối';

  @override
  String get knockFailed => 'Không thành công. Hãy thử lại.';

  @override
  String get knockJoin => 'Tham gia';

  @override
  String knockMore(String count) {
    return '$count người khác đang chờ';
  }

  @override
  String get knockNone => 'Hiện không có ai đang chờ';

  @override
  String get knockNotice => 'Có người đang chờ cuộc họp của bạn';

  @override
  String get knockPersonal => 'Phòng cá nhân';

  @override
  String get knockTitle => 'Những người chờ cuộc họp của bạn';

  @override
  String get microphone => 'Micrô';

  @override
  String get mute => 'Tắt tiếng';

  @override
  String get password => 'Mật khẩu';

  @override
  String get phoneDeviceDisabled => 'Thiết bị này đang tắt chức năng gọi. Hãy nhờ quản trị viên bật lên.';

  @override
  String get phoneDeviceRemoved => 'Thiết bị này đã bị xóa. Hãy kết nối lại để thực hiện và nhận cuộc gọi tại đây.';

  @override
  String get phoneNoCalls => 'Hiện không thể gọi trên thiết bị này.';

  @override
  String get phoneReplaced => 'Điện thoại đã được mở trong một bản khác của ứng dụng này.';

  @override
  String get phoneServerRefused => 'Máy chủ không chấp nhận thiết bị này.';

  @override
  String get phoneSetupCopy => 'Sao chép liên kết';

  @override
  String get phoneSetupExpired => 'Liên kết thiết lập đã hết hạn.';

  @override
  String get phoneSetupHide => 'Ẩn';

  @override
  String get phoneSetupLink => 'Liên kết thiết lập ứng dụng điện thoại';

  @override
  String get phoneSetupQr => 'Mã QR thiết lập ứng dụng điện thoại';

  @override
  String get phoneSetupReplace => 'Thay thế';

  @override
  String get phoneSetupScan => 'Quét mã này trong ứng dụng NeoPBX. Liên kết chỉ dùng một lần và hết hạn sau năm phút.';

  @override
  String get phoneSetupShow => 'Hiện mã QR';

  @override
  String get phoneSetupTitle => 'Thiết lập ứng dụng trên điện thoại';

  @override
  String get phoneSignInUnreadable =>
      'Ứng dụng không đọc được thông tin đăng nhập đã lưu. Hãy mở khóa chuỗi khóa hoặc đăng nhập lại.';

  @override
  String get pushCheckBattery => 'Tiết kiệm pin có thể khiến cuộc gọi không đổ chuông khi NeoPBX chạy nền.';

  @override
  String get pushCheckDoNotDisturb =>
      'Không làm phiền đang chặn cuộc gọi. Cho phép cuộc gọi từ mọi người để nghe chuông.';

  @override
  String get pushCheckFullScreen => 'Cuộc gọi không thể hiện toàn màn hình khi điện thoại đang khóa.';

  @override
  String get pushCheckMicrophone => 'Micrô đang tắt với NeoPBX. Người bên kia không nghe được bạn.';

  @override
  String get pushCheckNotifications =>
      'Thông báo đang tắt với NeoPBX. Cuộc gọi có thể không hiện khi ứng dụng đã đóng.';

  @override
  String get pushChecksOk => 'Không có gì trên điện thoại này ngăn cuộc gọi đổ chuông.';

  @override
  String get pushChecksText => 'Kiểm tra rằng cuộc gọi đến được điện thoại này khi NeoPBX đã đóng.';

  @override
  String get pushChecksTitle => 'Cuộc gọi khi ứng dụng đã đóng';

  @override
  String get pushEndedOffline => 'Cuộc gọi đã kết thúc khi điện thoại này ngoại tuyến.';

  @override
  String get pushNewFax => 'Fax mới';

  @override
  String get pushNewVoicemail => 'Thư thoại mới';

  @override
  String get pushOnlyWhileOpen => 'Bản này không có dịch vụ đẩy, nên cuộc gọi chỉ đến khi NeoPBX đang mở.';

  @override
  String get pushProvisionalCaller => 'Cuộc gọi NeoPBX';

  @override
  String get pushTestButton => 'Gửi cuộc gọi thử đến điện thoại này';

  @override
  String get pushTestCallName => 'Cuộc gọi thử NeoPBX';

  @override
  String get pushTestLost =>
      'Cuộc gọi thử đã rời hệ thống điện thoại nhưng không đến được điện thoại này. Kiểm tra các mục ở trên.';

  @override
  String get pushTestRang => 'Cuộc gọi thử đã đổ chuông trên điện thoại này.';

  @override
  String get pushTestRefused =>
      'Dịch vụ thông báo đẩy đã từ chối cuộc gọi thử. Hãy nhờ quản trị viên kiểm tra máy chuyển tiếp.';

  @override
  String get pushTestSent => 'Hãy đóng ứng dụng hoặc khóa điện thoại ngay. Cuộc gọi thử sẽ đổ chuông sau 10 giây.';

  @override
  String get pushTestUnknown => 'Hệ thống điện thoại không cho biết cuộc gọi thử ra sao.';

  @override
  String get pushTestWaiting => 'Cuộc gọi thử đang được gửi.';

  @override
  String get queuesActionFailed => 'Không thành công. Hãy thử lại.';

  @override
  String get queuesEndBreak => 'Kết thúc nghỉ';

  @override
  String get queuesLogInAll => 'Đăng nhập tất cả';

  @override
  String get queuesLogOutAll => 'Đăng xuất tất cả';

  @override
  String get queuesLoggedIn => 'Đã đăng nhập';

  @override
  String queuesLoggedInTo(String name) {
    return 'Đã đăng nhập vào $name';
  }

  @override
  String get queuesMineFailed => 'Không tải được hàng đợi của bạn.';

  @override
  String get queuesOnBreakSince => 'Nghỉ từ';

  @override
  String get queuesStateAvailable => 'Rảnh';

  @override
  String get queuesStateBusy => 'Đang gọi';

  @override
  String get queuesStateLoggedOut => 'Đã đăng xuất';

  @override
  String get queuesStateOnBreak => 'Đang nghỉ';

  @override
  String get queuesStateRinging => 'Đang đổ chuông';

  @override
  String get queuesStateWrapUp => 'Xử lý sau cuộc gọi';

  @override
  String get queuesTakeBreak => 'Nghỉ một lát';

  @override
  String get queuesTitle => 'Hàng đợi của tôi';

  @override
  String get readOnlyPage => 'Bạn có thể xem trang này nhưng không thể thay đổi.';

  @override
  String get recentAddContact => 'Thêm vào danh bạ';

  @override
  String get recentAll => 'Tất cả';

  @override
  String get recentCallBack => 'Gọi lại';

  @override
  String get recentContactsDenied => 'Hãy cấp quyền danh bạ trong cài đặt điện thoại để lưu số này.';

  @override
  String get recentCopyNumber => 'Sao chép số';

  @override
  String get recentDetailFailed => 'Không tải được chi tiết cuộc gọi.';

  @override
  String get recentEarpiece => 'Loa trong';

  @override
  String get recentElsewhere => 'Người khác đã nghe máy';

  @override
  String get recentEmptyIncoming => 'Không có cuộc gọi đến.';

  @override
  String get recentEmptyMissed => 'Không có cuộc gọi nhỡ.';

  @override
  String get recentEmptyOutgoing => 'Không có cuộc gọi đi.';

  @override
  String get recentEmptyText => 'Các cuộc gọi bạn thực hiện và nhận trên bất kỳ thiết bị nào sẽ hiện ở đây.';

  @override
  String get recentEmptyTitle => 'Chưa có cuộc gọi';

  @override
  String get recentFactCall => 'Cuộc gọi';

  @override
  String get recentFactDevice => 'Thiết bị';

  @override
  String get recentFactLength => 'Thời lượng';

  @override
  String get recentFactLine => 'Đường dây';

  @override
  String get recentFactQuality => 'Chất lượng';

  @override
  String get recentFactQueue => 'Hàng đợi';

  @override
  String get recentFactWhen => 'Khi nào';

  @override
  String get recentHelpLine => 'Đường dây trợ giúp';

  @override
  String get recentHiddenNumber => 'Số ẩn';

  @override
  String get recentIncoming => 'Gọi đến';

  @override
  String get recentLoadFailed => 'Không thể tải cuộc gọi.';

  @override
  String get recentLoadMore => 'Tải thêm';

  @override
  String get recentMissed => 'Gọi nhỡ';

  @override
  String get recentMissedAsFax => 'Cuộc gọi nhỡ, nghe như máy fax';

  @override
  String get recentNoExtension => 'Tài khoản của bạn chưa có số máy lẻ.';

  @override
  String get recentOpenDialPad => 'Mở bàn phím số';

  @override
  String get recentOutgoing => 'Gọi đi';

  @override
  String get recentPause => 'Tạm dừng';

  @override
  String get recentPlay => 'Phát';

  @override
  String get recentPlayerFailed => 'Không phát được âm thanh.';

  @override
  String get recentPosition => 'Vị trí';

  @override
  String get recentRecordingForbidden => 'Bạn không thể nghe bản ghi trên máy chủ này.';

  @override
  String get recentRecordingProcessing => 'Đang chuẩn bị bản ghi.';

  @override
  String get recentRecordingTitle => 'Bản ghi âm';

  @override
  String get recentSavedContact => 'Đã lưu vào danh bạ';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Người nói $channel';
  }

  @override
  String get recentSummaryTitle => 'Tóm tắt';

  @override
  String get recentTranscribe => 'Chép lời';

  @override
  String get recentTranscriptLoadFailed => 'Không tải được bản chép lời.';

  @override
  String get recentTranscriptNone => 'Chưa có bản chép lời.';

  @override
  String get recentTranscriptPending => 'Đang làm bản chép lời.';

  @override
  String get recentTranscriptSilent => 'Không ai nói gì.';

  @override
  String get recentTranscriptTitle => 'Bản chép lời';

  @override
  String get record => 'Ghi âm';

  @override
  String get recordingsActionFailed => 'Không thành công. Hãy thử lại.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from đến $to';
  }

  @override
  String get recordingsDelete => 'Xóa';

  @override
  String get recordingsDeleteConfirm => 'Bản ghi bị xóa trên máy chủ và trong kho lưu trữ. Không thể hoàn tác.';

  @override
  String get recordingsDeleteTitle => 'Xóa bản ghi này?';

  @override
  String get recordingsEmpty => 'Chưa có cuộc gọi nào được ghi âm.';

  @override
  String get recordingsLoadFailed => 'Không tải được các bản ghi.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: không được ghi âm';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: không được ghi âm từ $from trở đi';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: không được ghi âm từ $from đến $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: không được ghi âm đến $to';
  }

  @override
  String get recordingsNotPlayable => 'Bản ghi này không có tệp để phát.';

  @override
  String get recordingsTitle => 'Bản ghi âm';

  @override
  String get recoveryCode => 'Mã khôi phục';

  @override
  String get refresh => 'Làm mới';

  @override
  String get retry => 'Thử lại';

  @override
  String get save => 'Lưu';

  @override
  String get sessionsAppHeading => 'Phiên ứng dụng';

  @override
  String get sessionsBrowserHeading => 'Phiên trình duyệt';

  @override
  String get sessionsBrowserWebOnly => 'Chỉ có thể xem và kết thúc phiên trình duyệt trong bảng điều khiển web.';

  @override
  String get sessionsEmpty => 'Không có phiên.';

  @override
  String get sessionsEnd => 'Kết thúc';

  @override
  String get sessionsEndFailed => 'Không kết thúc được phiên.';

  @override
  String get sessionsEndThisPhone =>
      'Thao tác này sẽ đăng xuất điện thoại này khỏi hệ thống điện thoại này. Bạn có thể đăng nhập lại sau.';

  @override
  String sessionsLastSeen(String time) {
    return 'Hoạt động lần cuối: $time';
  }

  @override
  String get sessionsLoadFailed => 'Không tải được các phiên.';

  @override
  String get sessionsOwnNote => 'Nơi tài khoản của bạn đang đăng nhập.';

  @override
  String get sessionsSignOutEverywhere => 'Đăng xuất ở mọi nơi…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Mọi phiên của tài khoản bạn sẽ kết thúc, kể cả phiên này. Sau đó bạn đăng nhập lại.';

  @override
  String sessionsStartedAt(String date) {
    return 'Đăng nhập $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Đăng nhập $date từ $ip';
  }

  @override
  String get sessionsTitle => 'Phiên';

  @override
  String get sessionsUnknownDevice => 'Trình duyệt không rõ';

  @override
  String get settingsAbout => 'Giới thiệu';

  @override
  String get settingsAllowNotifications => 'Cho phép thông báo';

  @override
  String get settingsAppLock => 'Khóa ứng dụng';

  @override
  String get settingsAppLock15m => '15 phút';

  @override
  String get settingsAppLock1m => '1 phút';

  @override
  String get settingsAppLock30m => '30 phút';

  @override
  String get settingsAppLock5m => '5 phút';

  @override
  String get settingsAppLockAfter => 'Khóa sau';

  @override
  String get settingsAppLockHint =>
      'Khóa việc mở ứng dụng bằng vân tay, khuôn mặt hoặc khóa màn hình điện thoại và ẩn nội dung trong trình chuyển đổi ứng dụng. Cuộc gọi đến và thông báo vẫn hiển thị.';

  @override
  String get settingsAppLockImmediately => 'Ngay lập tức';

  @override
  String get settingsAppLockUnavailable =>
      'Hãy thiết lập vân tay, khuôn mặt hoặc khóa màn hình trong cài đặt điện thoại trước.';

  @override
  String get settingsAppLockedReason => 'Mở khóa NeoPBX';

  @override
  String get settingsAppLockedTitle => 'NeoPBX đang bị khóa';

  @override
  String get settingsAppUnlock => 'Mở khóa';

  @override
  String get settingsAppearance => 'Giao diện';

  @override
  String get settingsCallWaiting => 'Cuộc gọi chờ';

  @override
  String get settingsCalls => 'Cuộc gọi';

  @override
  String get settingsClose => 'Đóng cài đặt';

  @override
  String get settingsDefaultRoute => 'Đường âm thanh mặc định';

  @override
  String get settingsDeviceOffline => 'Ngoại tuyến';

  @override
  String get settingsDeviceOnline => 'Trực tuyến';

  @override
  String get settingsDevicesEmpty => 'Không có thiết bị đã đăng ký.';

  @override
  String get settingsDevicesHeading => 'Thiết bị đã đăng ký';

  @override
  String get settingsDevicesNoPermission =>
      'Chỉ quản trị viên mới có thể xem danh sách thiết bị trên hệ thống điện thoại này.';

  @override
  String get settingsDiagnostics => 'Lưu chẩn đoán';

  @override
  String get settingsDiagnosticsFailed => 'Không thể lưu tệp chẩn đoán.';

  @override
  String get settingsDiagnosticsHint => 'Ghi tệp không chứa mã thông báo, số điện thoại hay tên.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Đã lưu chẩn đoán vào $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Nếu cuộc gọi gặp sự cố, hãy lưu mục này ngay sau đó và gửi tệp cho người quản lý hệ thống điện thoại của bạn.';

  @override
  String get settingsForwarding => 'Chuyển tiếp cuộc gọi';

  @override
  String get settingsForwardingTitle => 'Trạng thái và chuyển tiếp';

  @override
  String get settingsGallery => 'Thư viện thành phần';

  @override
  String get settingsInputLevel => 'Mức đầu vào';

  @override
  String get settingsLanguage => 'Ngôn ngữ';

  @override
  String get settingsLicences => 'Giấy phép';

  @override
  String get settingsLicencesNotices => 'Thông báo của bên thứ ba';

  @override
  String get settingsLicencesPackages => 'Gói';

  @override
  String get settingsMoveDown => 'Di chuyển xuống';

  @override
  String get settingsMoveUp => 'Di chuyển lên';

  @override
  String get settingsNoiseDefault => 'Giảm tiếng ồn mặc định';

  @override
  String get settingsNotifications => 'Thông báo';

  @override
  String get settingsNotifyCalls => 'Cuộc gọi đến';

  @override
  String get settingsNotifyFax => 'Fax';

  @override
  String get settingsNotifyHidePreview => 'Ẩn người gửi và nội dung tin nhắn';

  @override
  String get settingsNotifyHidePreviewHint => 'Chỉ hiển thị NeoPBX và Tin nhắn mới, không có trả lời nhanh.';

  @override
  String get settingsNotifyMeetings => 'Cuộc họp';

  @override
  String get settingsNotifyMessages => 'Tin nhắn';

  @override
  String get settingsNotifyMissed => 'Cuộc gọi nhỡ';

  @override
  String get settingsNotifyOngoing => 'Cuộc gọi đang diễn ra';

  @override
  String get settingsNotifyPermissionOff => 'Thông báo đang tắt trong cài đặt điện thoại.';

  @override
  String get settingsNotifyVoicemail => 'Thư thoại';

  @override
  String get settingsOpenPhoneSettings => 'Mở cài đặt điện thoại';

  @override
  String get settingsPermissionDefault => 'Chưa hỏi';

  @override
  String get settingsPermissionDenied => 'Bị chặn';

  @override
  String get settingsPermissionGranted => 'Đã cho phép';

  @override
  String get settingsPhoneCallList => 'Hiển thị cuộc gọi trong danh sách cuộc gọi của điện thoại';

  @override
  String get settingsPhoneSystemActive => 'Bàn phím gọi từ đây';

  @override
  String get settingsPhoneSystemName => 'Tên trên điện thoại này';

  @override
  String get settingsPhoneSystemRename => 'Đổi tên';

  @override
  String get settingsPhoneSystemRenameTitle => 'Đổi tên hệ thống điện thoại';

  @override
  String get settingsPlayTone => 'Phát nhạc chuông';

  @override
  String get settingsRemove => 'Gỡ khỏi điện thoại này';

  @override
  String get settingsRemoveEmergency => 'Đang có cuộc gọi khẩn cấp. Hãy gác máy trước.';

  @override
  String get settingsRemoveText => 'Ứng dụng sẽ đăng xuất và quên hệ thống điện thoại này. Bạn có thể thêm lại sau.';

  @override
  String settingsRemoveTitle(String name) {
    return 'Gỡ $name?';
  }

  @override
  String get settingsRingTone => 'Nhạc chuông';

  @override
  String get settingsRingToneSystem => 'Mặc định của điện thoại';

  @override
  String get settingsRouteBluetooth => 'Bluetooth hoặc tai nghe';

  @override
  String get settingsRouteEarpiece => 'Điện thoại';

  @override
  String get settingsRouteSpeaker => 'Loa ngoài';

  @override
  String get settingsRunSetup => 'Chạy lại thiết lập';

  @override
  String get settingsSameAsPhone => 'Giống điện thoại';

  @override
  String get settingsSecurity => 'Bảo mật';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: máy chủ $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: không có thông tin phiên bản';
  }

  @override
  String get settingsSessionsAndDevices => 'Phiên và thiết bị';

  @override
  String get settingsSessionsThisPhone => 'Điện thoại này';

  @override
  String get settingsSignInAgain => 'Đăng nhập lại';

  @override
  String get settingsSignOutAfterCall => 'Sẽ đăng xuất khi cuộc gọi kết thúc.';

  @override
  String get settingsSignOutNotDeleted =>
      'Đã đăng xuất. Chưa thể xóa thông tin đăng nhập đã lưu khỏi thiết bị này. NeoPBX sẽ thử lại.';

  @override
  String get settingsSignOutPhone => 'Đăng xuất khỏi điện thoại này';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Bạn sẽ không nhận được cuộc gọi từ $name trên điện thoại này cho đến khi đăng nhập lại.';
  }

  @override
  String get settingsSmartPaste => 'Dán thông minh';

  @override
  String get settingsSmartPasteHint => 'Gợi ý gọi hoặc dán khi bảng nhớ tạm có số điện thoại.';

  @override
  String get settingsStaySignedIn => 'Giữ đăng nhập';

  @override
  String get settingsStopTest => 'Dừng';

  @override
  String get settingsTestMic => 'Thử micrô';

  @override
  String get settingsTestSpeaker => 'Phát âm thử';

  @override
  String get settingsTitle => 'Cài đặt';

  @override
  String get settingsToneBright => 'Trong trẻo';

  @override
  String get settingsToneChord => 'Hợp âm';

  @override
  String get settingsToneClassic => 'Cổ điển';

  @override
  String get settingsToneSoft => 'Êm dịu';

  @override
  String settingsVersion(String version) {
    return 'Phiên bản $version';
  }

  @override
  String get settingsVibration => 'Rung';

  @override
  String get setupAudioText => 'Hãy nói gì đó. Thanh mức sẽ di chuyển khi micrô nghe thấy bạn.';

  @override
  String get setupAudioTitle => 'Kiểm tra âm thanh';

  @override
  String get setupMicAllow => 'Cho phép micrô';

  @override
  String get setupMicAllowed => 'Đã cho phép micrô.';

  @override
  String get setupMicText => 'NeoPBX cần micrô để thực hiện và nhận cuộc gọi. Âm thanh chỉ được gửi khi đang gọi.';

  @override
  String get setupNotificationsAllowed => 'Đã cho phép thông báo.';

  @override
  String get setupNotificationsText => 'NeoPBX dùng thông báo để báo cuộc gọi đến, tin nhắn và thư thoại.';

  @override
  String get setupPlayTestSound => 'Phát âm thanh kiểm tra';

  @override
  String get setupSkip => 'Bỏ qua';

  @override
  String get setupStart => 'Bắt đầu';

  @override
  String setupStep(String current, String total) {
    return 'Bước $current / $total';
  }

  @override
  String get setupSystemText =>
      'Cuộc gọi từ bàn phím sẽ đi qua hệ thống điện thoại này. Bạn có thể thêm hệ thống khác sau trong Cài đặt.';

  @override
  String get setupSystemTitle => 'Chọn hệ thống điện thoại của bạn';

  @override
  String get signIn => 'Đăng nhập';

  @override
  String get signInAddressNotAllowed => 'Không thể kết nối tới hệ thống điện thoại này từ địa chỉ của bạn.';

  @override
  String get signInCode => 'Mã';

  @override
  String get signInCodeText => 'Mở ứng dụng xác thực và nhập sáu chữ số nó hiển thị cho hệ thống điện thoại này.';

  @override
  String get signInCodeTitle => 'Nhập mã';

  @override
  String get signInEnrolAccountNote =>
      'Hãy chắc chắn rằng bạn tin cậy hệ thống điện thoại này trước khi tiếp tục. Điện thoại này sẽ đăng nhập vào tài khoản đã tạo mã.';

  @override
  String get signInEnrolCameraDenied =>
      'Cho phép truy cập máy ảnh trong cài đặt điện thoại để quét mã QR, hoặc nhập tệp thiết lập thay thế.';

  @override
  String get signInEnrolCameraUnavailable => 'Thiết bị này không có máy ảnh. Hãy nhập tệp thiết lập thay thế.';

  @override
  String get signInEnrolConfirm => 'Đăng nhập vào hệ thống điện thoại này';

  @override
  String get signInEnrolExpired =>
      'Mã thiết lập này đã hết hạn hoặc đã được dùng. Hãy tạo mã mới trong bảng điều khiển web rồi thử lại.';

  @override
  String get signInEnrolInvalid => 'Mã hoặc tệp thiết lập đó không hợp lệ.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Điện thoại này đã có $account trên hệ thống điện thoại này. Tiếp tục sẽ thay thế lần đăng nhập đó.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Hệ thống điện thoại: $host';
  }

  @override
  String get signInEnrolTitle => 'Xác nhận thiết lập';

  @override
  String get signInErrorUnknown => 'Đã xảy ra lỗi. Hãy thử lại.';

  @override
  String get signInImportFile => 'Nhập tệp thiết lập';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Tài khoản: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Mã này không dùng được. Hãy xin mã mới từ người đã đưa mã cho bạn.';

  @override
  String get signInInviteNeedsBrowser =>
      'Hệ thống điện thoại này cần yếu tố thứ hai mà ứng dụng không thiết lập được. Hãy mở liên kết trong trình duyệt để chọn mật khẩu, rồi đăng nhập tại đây.';

  @override
  String get signInInviteNote =>
      'Chỉ tiếp tục nếu đây là bạn và bạn tin hệ thống điện thoại này. Tiếp theo bạn chọn cách đăng nhập.';

  @override
  String get signInInviteTitle => 'Lời mời của bạn';

  @override
  String get signInMustEnrol =>
      'Hệ thống điện thoại của bạn yêu cầu yếu tố thứ hai trước. Hãy thiết lập trong bảng điều khiển web rồi đăng nhập ở đây.';

  @override
  String get signInNoKeyring =>
      'Máy tính này không có chùm khóa để giữ thông tin đăng nhập của bạn an toàn. Hãy thiết lập GNOME Keyring hoặc KWallet rồi thử lại.';

  @override
  String get signInNoMethods => 'Hệ thống điện thoại này không cung cấp cách đăng nhập nào cho ứng dụng này.';

  @override
  String get signInOtherAddress => 'Dùng địa chỉ khác';

  @override
  String get signInPasskey => 'Đăng nhập bằng khóa truy cập';

  @override
  String get signInPasskeyFailed => 'Đăng nhập bằng khóa truy cập không thành công.';

  @override
  String get signInPasskeyNone => 'Không tìm thấy khóa truy cập cho hệ thống điện thoại này trên điện thoại này.';

  @override
  String signInPresetServer(String host) {
    return 'Quản trị viên của bạn đã đặt máy chủ này: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Đăng nhập bằng $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'Đăng nhập qua $name chưa hoàn tất.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Hệ thống điện thoại này chưa thể đăng nhập ứng dụng qua $name. Hãy đăng nhập bằng mật khẩu hoặc hỏi quản trị viên.';
  }

  @override
  String get signInRecoverySaved => 'Tôi đã lưu';

  @override
  String get signInRecoveryText =>
      'Mỗi mã cho bạn đăng nhập một lần nếu mất điện thoại này. Hãy cất ở nơi an toàn. Bạn chỉ thấy chúng lúc này.';

  @override
  String get signInRecoveryTitle => 'Lưu mã khôi phục';

  @override
  String get signInScanQr => 'Quét mã QR';

  @override
  String get signInSessionAfterCall => 'Phiên của bạn đã kết thúc. Hãy đăng nhập lại sau cuộc gọi này.';

  @override
  String get signInSessionEnded => 'Phiên của bạn đã kết thúc trên máy chủ nên bạn cần đăng nhập lại.';

  @override
  String get signInSessionMigrated => 'Ứng dụng đã cập nhật cách đăng nhập nên bạn cần đăng nhập lại.';

  @override
  String get signInSessionNotSaved =>
      'Không thể lưu lần đăng nhập mới trên thiết bị này. Hãy mở khóa thiết bị hoặc chùm khóa của nó, kiểm tra bộ nhớ, rồi đăng nhập lại.';

  @override
  String get signInSessionReused =>
      'Một bản sao cũ của lần đăng nhập này đã được dùng, nên nó đã bị kết thúc để đảm bảo an toàn. Hãy đăng nhập lại và kiểm tra trong Phiên các thiết bị bạn không biết.';

  @override
  String get signInSessionUnknown => 'Hệ thống điện thoại này không còn nhận ra lần đăng nhập này. Hãy đăng nhập lại.';

  @override
  String get signInSetupNewPassword => 'Mật khẩu mới';

  @override
  String get signInSetupPasskey => 'Dùng khóa truy cập trên điện thoại này';

  @override
  String get signInSetupPasswordMismatch => 'Hai mật khẩu không khớp.';

  @override
  String get signInSetupRepeatPassword => 'Nhập lại mật khẩu';

  @override
  String get signInSetupSavePassword => 'Lưu mật khẩu';

  @override
  String get signInSetupText => 'Từ giờ bạn đăng nhập bằng cách này. Không ai khác biết, kể cả quản trị viên.';

  @override
  String get signInSetupTitle => 'Chọn cách bạn đăng nhập';

  @override
  String signInTitle(String name) {
    return 'Đăng nhập vào $name';
  }

  @override
  String get signInUseAppCode => 'Dùng mã từ ứng dụng';

  @override
  String get signInUseRecovery => 'Dùng mã khôi phục';

  @override
  String get signOut => 'Đăng xuất';

  @override
  String get speaker => 'Loa';

  @override
  String get speechMakeTranscript => 'Chép lời';

  @override
  String get speechMakeTranscriptAgain => 'Chép lời lại';

  @override
  String get speechSummaryPending => 'Đang viết bản tóm tắt.';

  @override
  String get speechSummaryTitle => 'Tóm tắt';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Không có bản chép lời: $reason';
  }

  @override
  String get speechTranscriptPending => 'Đang làm bản chép lời.';

  @override
  String get speechTranscriptSilent => 'Không ai nói gì.';

  @override
  String get speechTranscriptTitle => 'Bản chép lời';

  @override
  String get statusActive => 'Đang hoạt động';

  @override
  String get statusAvailable => 'Sẵn sàng';

  @override
  String get statusAvailableDetail => 'Cuộc gọi đổ chuông trên mọi thiết bị của bạn';

  @override
  String get statusAway => 'Vắng mặt';

  @override
  String get statusAwayDetail => 'Cuộc gọi vẫn đổ chuông, nhóm thấy bạn đang vắng mặt';

  @override
  String statusChange(String status) {
    return 'Trạng thái của bạn: $status. Đổi trạng thái';
  }

  @override
  String get statusClear => 'Xóa trạng thái';

  @override
  String get statusCustomTime => 'Chọn thời gian';

  @override
  String get statusDnd => 'Không làm phiền';

  @override
  String get statusDndDetail => 'Cuộc gọi chuyển vào hộp thư thoại';

  @override
  String get statusDuration1h => '1 giờ';

  @override
  String get statusDuration2h => '2 giờ';

  @override
  String get statusDuration30m => '30 phút';

  @override
  String get statusDuration4h => '4 giờ';

  @override
  String get statusDuration8h => '8 giờ';

  @override
  String get statusNoRingDetail => 'Cuộc gọi không đổ chuông trên thiết bị của bạn';

  @override
  String get statusRevertTo => 'Sau đó chuyển lại sang';

  @override
  String get statusSave => 'Lưu';

  @override
  String get statusTitle => 'Trạng thái của bạn';

  @override
  String statusUntilShort(String time) {
    return 'đến $time';
  }

  @override
  String get stayChannel => 'Kết nối';

  @override
  String get stayConnecting => 'Đang kết nối';

  @override
  String stayMissed(String time) {
    return 'NeoPBX đã bị dừng. Cuộc gọi không đổ chuông từ $time.';
  }

  @override
  String get stayOffline => 'Cuộc gọi hiện không đổ chuông';

  @override
  String get stayOpenAgain => 'Mở NeoPBX để kết nối lại.';

  @override
  String get stayReady => 'Sẵn sàng nhận cuộc gọi';

  @override
  String get staySetting => 'Giữ kết nối để nhận cuộc gọi';

  @override
  String get staySettingText =>
      'Ứng dụng này không có dịch vụ đẩy nên giữ kết nối để đổ chuông cả khi đã đóng. Việc này tốn pin.';

  @override
  String staySystemsAway(String names) {
    return 'Chưa kết nối với $names';
  }

  @override
  String get stepUpCode => 'Mã từ ứng dụng của bạn';

  @override
  String get stepUpCodeHint => 'Hoặc một trong các mã khôi phục của bạn.';

  @override
  String get stepUpCodeRequired => 'Nhập mã.';

  @override
  String get stepUpConfirm => 'Xác nhận';

  @override
  String get stepUpFailed => 'Mật khẩu hoặc mã không đúng.';

  @override
  String get stepUpMessage => 'Thay đổi này cần mật khẩu của bạn một lần nữa.';

  @override
  String get stepUpPasskey => 'Dùng khóa truy cập';

  @override
  String get stepUpPasskeyFailed => 'Không thành công. Khóa bảo mật không có PIN cũng cần mật khẩu của bạn.';

  @override
  String get stepUpPassword => 'Mật khẩu của bạn';

  @override
  String get stepUpPasswordRequired => 'Nhập mật khẩu.';

  @override
  String stepUpProvider(String name) {
    return 'Hãy xác nhận ở $name rằng đó là bạn. Việc này mở trong trình duyệt, sau đó bạn quay lại ứng dụng.';
  }

  @override
  String get stepUpProviderContinue => 'Tiếp tục';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Không trình duyệt nào trên thiết bị này mở được $name. Hãy cài đặt hoặc bật một trình duyệt rồi thử lại.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name đã xác nhận đó là bạn nhưng không cho biết bạn đăng nhập lúc nào, nên NeoPBX không thể chấp nhận. Quản trị viên cần để $name gửi thời điểm đăng nhập.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name không yêu cầu bạn đăng nhập lại nên không thể xác nhận đó là bạn. Hãy đăng xuất khỏi $name, đăng nhập lại ở đó rồi thử thêm lần nữa.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Bạn đã đăng nhập vào $name bằng tài khoản của người khác. Hãy đăng nhập ở đó bằng tài khoản của bạn rồi thử lại.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name không xác nhận đó là bạn. Việc đăng nhập ở đó đã bị hủy hoặc bị từ chối.';
  }

  @override
  String get stepUpProviderSignedOut =>
      'Trong lúc đó bạn đã bị đăng xuất. Hãy đăng nhập lại và thực hiện thay đổi thêm lần nữa.';

  @override
  String get stepUpProviderTooLate => 'Việc xác nhận mất quá nhiều thời gian. Hãy thử lại.';

  @override
  String stepUpProviderUnavailable(String name) {
    return 'Hiện không thể kết nối tới $name. Hãy thử lại sau ít phút.';
  }

  @override
  String get stepUpTitle => 'Xác nhận đó là bạn';

  @override
  String get stop => 'Dừng';

  @override
  String get systemsAdd => 'Thêm hệ thống điện thoại';

  @override
  String systemsDetail(String name, String number) {
    return '$name, số máy lẻ $number';
  }

  @override
  String get systemsHeading => 'Hệ thống điện thoại';

  @override
  String get systemsSignedOut => 'Đã đăng xuất';

  @override
  String get systemsTitle => 'Hệ thống điện thoại';

  @override
  String get tabsChat => 'Trò chuyện';

  @override
  String get tabsContacts => 'Liên hệ';

  @override
  String get tabsFax => 'Fax';

  @override
  String get tabsRecent => 'Gần đây';

  @override
  String tabsRecentCount(String count) {
    return 'Gần đây ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Gần đây, $count cuộc gọi nhỡ';
  }

  @override
  String get tabsTeam => 'Nhóm';

  @override
  String get tabsVoicemail => 'Hộp thư thoại';

  @override
  String get teamAllDepartments => 'Tất cả phòng ban';

  @override
  String get teamChatAction => 'Trò chuyện';

  @override
  String get teamDepartment => 'Phòng ban';

  @override
  String get teamEmptyText => 'Đồng nghiệp và trạng thái của họ sẽ hiện ở đây.';

  @override
  String get teamEmptyTitle => 'Không có đồng nghiệp để hiển thị';

  @override
  String get teamEveryone => 'Mọi người';

  @override
  String teamExtensionLine(String number) {
    return 'Máy lẻ $number';
  }

  @override
  String get teamFavourite => 'Yêu thích';

  @override
  String get teamFavouriteFailed => 'Không thể lưu mục yêu thích. Hãy thử lại.';

  @override
  String get teamFavourites => 'Yêu thích';

  @override
  String get teamFavouritesOnly => 'Chỉ hiện mục yêu thích';

  @override
  String get teamLoadFailed => 'Không thể tải danh sách đồng nghiệp.';

  @override
  String get teamNobodyMatches => 'Không có ai trong nhóm khớp.';

  @override
  String get teamNumbers => 'Số điện thoại';

  @override
  String get teamPresenceOffline => 'Ngoại tuyến';

  @override
  String get teamPresenceOnCall => 'Đang gọi';

  @override
  String get teamPresenceOnHold => 'Đang giữ máy';

  @override
  String get teamPresenceRinging => 'Đang đổ chuông';

  @override
  String get teamQueueBreak => 'Đang nghỉ';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, không có ai đang chờ';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count đang chờ';
  }

  @override
  String get teamSearch => 'Tìm trong nhóm';

  @override
  String get teamStatusCustom1 => 'Ăn trưa';

  @override
  String get teamStatusCustom2 => 'Đi công tác';

  @override
  String get teamStatusNote => 'Trạng thái';

  @override
  String get themeDark => 'Tối';

  @override
  String get themeLight => 'Sáng';

  @override
  String get today => 'Hôm nay';

  @override
  String get undo => 'Hoàn tác';

  @override
  String get updateAllow => 'Android hỏi một lần xem NeoPBX có được cài các bản cập nhật của chính nó không.';

  @override
  String get updateAllowButton => 'Cho phép';

  @override
  String get updateBlocked => 'Điện thoại này không cho phép cập nhật. Hãy hỏi quản trị viên.';

  @override
  String get updateBusy => 'Không thể trong khi gọi hoặc khi đang gửi fax. Hãy thử lại sau đó.';

  @override
  String get updateByAdmin => 'Quản trị viên của bạn cập nhật ứng dụng này.';

  @override
  String updateDeveloper(String version) {
    return 'Android không nhận phiên bản $version: Google chưa biết nhà phát triển. Tùy chọn nhà phát triển trên điện thoại có thể cho phép ứng dụng như vậy.';
  }

  @override
  String get updateInstall => 'Cập nhật';

  @override
  String get updateInstallText =>
      'NeoPBX đóng trong giây lát. Ngay sau đó cuộc gọi lại đổ chuông, cả trước khi bạn mở ứng dụng.';

  @override
  String get updateLook => 'Tìm bản cập nhật';

  @override
  String get updateLooking => 'Đang tìm bản cập nhật…';

  @override
  String get updateNetwork =>
      'Android không kiểm tra được bản cập nhật. Hãy kết nối điện thoại với internet và thử lại.';

  @override
  String get updateNoPackage => 'Phiên bản mới không có gói cho thiết bị này.';

  @override
  String get updateNoSpace => 'Điện thoại không đủ chỗ cho bản cập nhật.';

  @override
  String get updateOtherApp => 'Ứng dụng đã cài NeoPBX cũng cập nhật nó.';

  @override
  String get updateOwnBuild => 'Bản này không do NeoPBX tạo nên không nhận bản cập nhật.';

  @override
  String updateReady(String version) {
    return 'Phiên bản $version đã sẵn sàng.';
  }

  @override
  String get updateTitle => 'Cập nhật';

  @override
  String get updateUpToDate => 'NeoPBX đã là bản mới nhất.';

  @override
  String updateWaitsWifi(String version) {
    return 'Đã có phiên bản $version. Bản này được tải khi điện thoại dùng Wi-Fi.';
  }

  @override
  String get updateWifiOnly => 'Chỉ tải qua Wi-Fi';

  @override
  String get username => 'Tên người dùng';

  @override
  String get voicemailAccessDenied => 'Bạn không có quyền xem hoặc thay đổi hộp thư thoại này.';

  @override
  String get voicemailActionFailed => 'Không thành công. Hãy thử lại.';

  @override
  String get voicemailActiveGreeting => 'Lời chào đang dùng';

  @override
  String get voicemailAudioFailed => 'Không thể phát bản ghi âm. Hãy thử lại.';

  @override
  String get voicemailAudioOutput => 'Đầu ra âm thanh';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Đầu ra âm thanh: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Tắt: người gọi không thể để lại tin nhắn';

  @override
  String get voicemailBoxPicker => 'Hộp thư';

  @override
  String get voicemailCallBack => 'Gọi lại';

  @override
  String get voicemailChatUnavailable => 'Không thể mở cuộc trò chuyện với đồng nghiệp này.';

  @override
  String get voicemailColCaller => 'Người gọi';

  @override
  String get voicemailColLength => 'Thời lượng';

  @override
  String get voicemailColReceived => 'Đã nhận';

  @override
  String get voicemailDelete => 'Xóa tin nhắn';

  @override
  String get voicemailDeletedDone => 'Đã xóa tin nhắn.';

  @override
  String get voicemailDeliveryAttach => 'Email kèm bản ghi';

  @override
  String get voicemailDeliveryAttachDelete => 'Email kèm bản ghi, sau đó xóa bản ghi';

  @override
  String get voicemailDeliveryNone => 'Không gửi email';

  @override
  String get voicemailDeliveryNotify => 'Email kèm liên kết';

  @override
  String get voicemailEarpiece => 'Loa trong';

  @override
  String get voicemailEmptyFiltered => 'Không có tin nhắn nào khớp với bộ lọc.';

  @override
  String get voicemailEmptyText => 'Tin nhắn cho bạn và các hộp thư bạn được nghe sẽ hiện ở đây.';

  @override
  String get voicemailEmptyTitle => 'Không có tin nhắn';

  @override
  String get voicemailFilterAll => 'Tất cả';

  @override
  String get voicemailFilterHeard => 'Đã nghe';

  @override
  String get voicemailFilterNew => 'Mới';

  @override
  String get voicemailForward => 'Chuyển tiếp';

  @override
  String get voicemailForwardHint => 'Hộp thư kia nhận một bản sao; hộp này vẫn giữ tin nhắn.';

  @override
  String get voicemailForwardPick => 'Chọn hộp thư';

  @override
  String get voicemailForwardTitle => 'Chuyển tiếp tin nhắn';

  @override
  String voicemailForwardedDone(String box) {
    return 'Đã gửi một bản sao đến $box.';
  }

  @override
  String get voicemailGreetingBusy => 'Đang gọi';

  @override
  String get voicemailGreetingBusyHint => 'Phát khi bạn đang ở cuộc gọi khác.';

  @override
  String get voicemailGreetingByPhone => 'Ghi âm qua điện thoại';

  @override
  String get voicemailGreetingDefault => 'Lời nhắc mặc định';

  @override
  String get voicemailGreetingDelete => 'Xóa lời chào';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Xóa lời chào $greeting? Lời nhắc mặc định sẽ phát lại.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Xóa lời chào này?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'Đã xóa lời chào $greeting.';
  }

  @override
  String get voicemailGreetingName => 'Tên của bạn';

  @override
  String get voicemailGreetingNameHint => 'Được đọc trong lời nhắc mặc định thay cho số.';

  @override
  String get voicemailGreetingRecordedState => 'Đã ghi âm';

  @override
  String get voicemailGreetingTemporary => 'Tạm thời';

  @override
  String get voicemailGreetingTemporaryHint => 'Phát thay cho các lời chào khác khi được bật, ví dụ trong kỳ nghỉ.';

  @override
  String get voicemailGreetingUnavailable => 'Không có mặt';

  @override
  String get voicemailGreetingUnavailableHint => 'Phát khi không ai nghe máy hoặc không có điện thoại nào trực tuyến.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'Đã lưu lời chào $greeting.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Đã tải lên';

  @override
  String get voicemailGreetingsFailed => 'Không tải được các lời chào.';

  @override
  String get voicemailGroupAdmin => 'Hộp thư';

  @override
  String get voicemailGroupMenu => 'Menu truy cập';

  @override
  String get voicemailGroupMenuDesc =>
      'Bấm *97 trên điện thoại, hoặc gọi từ bên ngoài rồi nhập hộp thư và mã PIN của nó.';

  @override
  String get voicemailGroupTemporary => 'Lời chào tạm thời';

  @override
  String get voicemailHeadphones => 'Tai nghe';

  @override
  String get voicemailLanguageDe => 'Tiếng Đức';

  @override
  String get voicemailLanguageDefault => 'Giống phòng ban';

  @override
  String get voicemailLanguageEn => 'Tiếng Anh';

  @override
  String get voicemailListFailed => 'Không tải được tin nhắn.';

  @override
  String get voicemailListen => 'Nghe';

  @override
  String get voicemailLoadFailed => 'Không tải được hộp thư của bạn.';

  @override
  String get voicemailLoadMore => 'Xem thêm';

  @override
  String get voicemailLockedUntil => 'Bị khóa do nhập sai PIN đến';

  @override
  String get voicemailMailAddressInvalid => 'Nhập địa chỉ email hợp lệ hoặc để trống.';

  @override
  String get voicemailMarkHeard => 'Đánh dấu đã nghe';

  @override
  String get voicemailMarkNew => 'Đánh dấu là mới';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX cần micro để ghi âm lời chào. Bật Micro cho NeoPBX trong cài đặt điện thoại rồi thử lại.';

  @override
  String voicemailNewCount(String count) {
    return '$count mới';
  }

  @override
  String get voicemailNoBox => 'Tài khoản của bạn không có số nội bộ nên không có hộp thư.';

  @override
  String get voicemailNoForwardTargets => 'Không có hộp thư thoại nào khác để chuyển tiếp.';

  @override
  String get voicemailPause => 'Tạm dừng';

  @override
  String get voicemailPinAgain => 'Nhập lại cùng mã PIN';

  @override
  String get voicemailPinChange => 'Đổi mã PIN…';

  @override
  String get voicemailPinChoose => 'Chọn mã PIN…';

  @override
  String get voicemailPinInvalid => 'Nhập từ 4 đến 12 chữ số.';

  @override
  String get voicemailPinMismatch => 'Hai mã PIN không giống nhau.';

  @override
  String get voicemailPinNew => 'Mã PIN mới';

  @override
  String get voicemailPinRules => 'Chỉ chữ số, ít nhất bốn. Chữ số lặp lại, dãy như 1234 và số nội bộ sẽ bị từ chối.';

  @override
  String get voicemailPinSave => 'Lưu mã PIN';

  @override
  String get voicemailPinSaved => 'Đã lưu mã PIN.';

  @override
  String get voicemailPinSetHelp => 'Hộp thư có mã PIN.';

  @override
  String get voicemailPinUnsetHelp => 'Không có mã PIN, hộp thư chỉ mở được từ điện thoại của chính nó.';

  @override
  String get voicemailPlay => 'Phát';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Tốc độ phát: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Ghi lại';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'Ghi âm $greeting';
  }

  @override
  String get voicemailRecording => 'Đang ghi âm';

  @override
  String get voicemailScrubPosition => 'Vị trí trong tin nhắn';

  @override
  String get voicemailSelectMessage => 'Chọn một tin nhắn để nghe và đọc bản chép lời.';

  @override
  String get voicemailSetDelivery => 'Email về tin nhắn mới';

  @override
  String get voicemailSetDeliveryHelp => 'Gửi đến địa chỉ bên dưới, nếu không thì đến địa chỉ của tài khoản.';

  @override
  String get voicemailSetEnabled => 'Người gọi có thể để lại tin nhắn';

  @override
  String get voicemailSetEnabledHelp => 'Tắt: không ai vào được hộp thư và đèn báo tin nhắn luôn tắt.';

  @override
  String get voicemailSetLanguage => 'Ngôn ngữ của lời nhắc';

  @override
  String get voicemailSetLanguageHelp => 'Những gì người gọi và menu truy cập nghe thấy.';

  @override
  String get voicemailSetLocked => 'Khóa';

  @override
  String get voicemailSetMailAddress => 'Địa chỉ email';

  @override
  String get voicemailSetMailAddressHelp => 'Để trống: địa chỉ tài khoản của bạn.';

  @override
  String get voicemailSetPin => 'Mã PIN';

  @override
  String get voicemailSetPlayCallerId => 'Đọc người gọi trước mỗi tin nhắn';

  @override
  String get voicemailSetPlayReceivedAt => 'Đọc thời điểm tin nhắn đến';

  @override
  String get voicemailSetSkipPin => 'Không cần PIN từ điện thoại của tôi';

  @override
  String get voicemailSetSkipPinHelp => '*97 trên một thiết bị của bạn mở hộp thư ngay.';

  @override
  String get voicemailSetTakeUnanswered => 'Nhận cuộc gọi không ai trả lời';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Khi không có quy tắc chuyển tiếp nào nhận cuộc gọi không được trả lời, bận hoặc không tìm thấy điện thoại, cuộc gọi kết thúc ở đây.';

  @override
  String get voicemailSetTemporary => 'Phát lời chào tạm thời';

  @override
  String get voicemailSetTemporaryHelp => 'Người gọi nghe lời chào này thay cho các lời chào khác.';

  @override
  String get voicemailSetTemporaryMissing => 'Hãy ghi âm hoặc tải lên lời chào tạm thời trước.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'Cài đặt hộp thư thoại đã được thay đổi trong lúc đó. Hiện đang hiển thị trạng thái hiện tại; hãy thực hiện lại thay đổi của bạn.';

  @override
  String get voicemailSettingsSaved => 'Đã lưu cài đặt hộp thư thoại.';

  @override
  String get voicemailStateHeard => 'Đã nghe';

  @override
  String get voicemailStateNew => 'Mới';

  @override
  String get voicemailTabGreetings => 'Lời chào';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Hộp thư thoại, $count mới';
  }

  @override
  String get voicemailTabSettings => 'Cài đặt';

  @override
  String get voicemailUnknownCaller => 'Người gọi không xác định';

  @override
  String get voicemailUnlock => 'Mở khóa';

  @override
  String get voicemailUnlocked => 'Đã mở khóa.';

  @override
  String get yesterday => 'Hôm qua';
}
