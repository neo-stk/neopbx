// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Chinese (`zh`).
class AppLocalizationsZh extends AppLocalizations {
  AppLocalizationsZh([String locale = 'zh']) : super(locale);

  @override
  String get addAddress => '地址';

  @override
  String get addChecking => '正在检查地址';

  @override
  String get addErrorAppTooOld => '此应用版本过旧，无法连接该电话系统。请更新应用后重试。';

  @override
  String get addErrorCertificate => '此地址的证书无效，因此应用不会连接。';

  @override
  String get addErrorEmpty => '请先输入地址。';

  @override
  String get addErrorHttp => '应用只通过 https 连接。';

  @override
  String get addErrorInvalid => '这不是地址。请按 pbx.example.com 的格式输入。';

  @override
  String get addErrorNetwork => '无法访问该地址。请检查地址和网络连接。';

  @override
  String get addErrorNotNeopbx => '此地址没有 NeoPBX 应答。';

  @override
  String get addErrorServerTooOld => '此电话系统版本过旧，无法使用此应用。请联系管理员更新。';

  @override
  String get addText => '输入你的电话系统的地址。你的管理员可以告诉你。';

  @override
  String get answer => '接听';

  @override
  String get askFirst => '先询问';

  @override
  String get audio => '音频';

  @override
  String get backToCall => '返回通话';

  @override
  String get barSettings => '设置';

  @override
  String barSystem(String name) {
    return '电话系统：$name。切换';
  }

  @override
  String get call => '呼叫';

  @override
  String get callActionNotSent => '未能完成。无法连接到服务器。';

  @override
  String callAddBusy(String name) {
    return '$name 忙线';
  }

  @override
  String callAddDeclined(String name) {
    return '$name 已拒绝';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name 未接听';
  }

  @override
  String get callAddNow => '添加到通话';

  @override
  String get callAddPerson => '添加人员';

  @override
  String callAddRinging(String name) {
    return '正在振铃 $name…';
  }

  @override
  String get callAddTitle => '向通话添加人员';

  @override
  String callAddUnavailable(String name) {
    return '无法联系 $name';
  }

  @override
  String callAnd(String first, String second) {
    return '$first和$second';
  }

  @override
  String get callControls => '通话控制';

  @override
  String callDoorCamera(String name) {
    return '$name 的摄像头';
  }

  @override
  String get callDoorNotOpened => '无法开门。请重试。';

  @override
  String get callDoorOpen => '开门';

  @override
  String get callDoorOpened => '门已打开';

  @override
  String callElsewhereOnDevice(String device) {
    return '正在你的 $device 上通话';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return '无法接过通话。通话仍在 $device 上。';
  }

  @override
  String get callElsewhereTakeHere => '在这里接听';

  @override
  String get callElsewhereTaking => '正在接过通话…';

  @override
  String get callEmergencyMayNotBeOut => '紧急呼叫可能没有拨出。如有可能，请使用另一部电话。仍在尝试。';

  @override
  String get callEmergencyNotPlaced => '紧急电话没有拨出。请改用其他电话。';

  @override
  String get callEmergencyOpen => '打开电话应用';

  @override
  String get callEmergencyText => '紧急号码始终通过手机自带的拨号应用拨打，不会通过 NeoPBX。';

  @override
  String get callEmergencyThroughPbx => '这台设备没有拨号程序，因此紧急电话会通过 NeoPBX 拨出。';

  @override
  String get callEmergencyTitle => '紧急呼叫';

  @override
  String get callEmergencyUsePhone => '紧急呼叫尚未拨出。如有可能，请使用另一部电话。';

  @override
  String callEmergencyWaiting(String seconds) {
    return '正在等待连接，剩余 $seconds 秒';
  }

  @override
  String get callEndAnsweredElsewhere => '已在其他设备上接听。';

  @override
  String get callEndBusy => '线路忙。';

  @override
  String get callEndDeclined => '通话被拒绝。';

  @override
  String get callEndFailed => '通话失败。';

  @override
  String get callEndLocal => '你结束了通话。';

  @override
  String get callEndMicrophone => '通话需要麦克风。';

  @override
  String get callEndMoved => '已转到另一台设备';

  @override
  String get callEndNetwork => '连接已中断。';

  @override
  String get callEndNoAnswer => '无人接听。';

  @override
  String get callEndNotFound => '此号码不存在。';

  @override
  String get callEndRemote => '对方已挂断。';

  @override
  String get callEndTransferred => '通话已转接。';

  @override
  String get callEndUnavailable => '无法联系到任何人。';

  @override
  String get callErrorDeviceLimit => '你使用的设备已达上限。请在设置的“你的设备”中移除一台。';

  @override
  String get callErrorNetwork => '无法连接到服务器。';

  @override
  String get callErrorNoExtension => '你的账户还没有分机号。请向管理员申请一个。';

  @override
  String get callErrorRegistrationRefused => '电话系统拒绝了登录。';

  @override
  String get callErrorSignedOut => '你已退出登录。请重新登录以接听来电。';

  @override
  String callFaxIn(String box) {
    return '来电传真，$box';
  }

  @override
  String callFaxOut(String box) {
    return '外发传真，$box';
  }

  @override
  String callFaxPage(String page) {
    return '第 $page 页';
  }

  @override
  String get callFaxTaken => '传真将进入你的传真箱。';

  @override
  String get callFindColleague => '查找同事';

  @override
  String get callHandOver => '交接';

  @override
  String callHandOverTo(String name, String target) {
    return '将 $name 交给 $target';
  }

  @override
  String get callHangUp => '挂断';

  @override
  String get callHangupDropped => '已在此处挂断，但挂断未送达服务器：对方可能仍在通话中。';

  @override
  String get callHangupNotSent => '已在此处挂断，但对方可能仍在通话中。服务器恢复后会立即发送挂断。';

  @override
  String get callHangupSent => '挂断已送达服务器。';

  @override
  String get callHereNow => '此通话现在在这里';

  @override
  String get callHoldAnswer => '保持并接听';

  @override
  String callIncomingFrom(String name) {
    return '$name 的来电';
  }

  @override
  String callIncomingOn(String line) {
    return '来自 $line 的来电';
  }

  @override
  String get callJoin => '合并';

  @override
  String get callKeyOffOnHold => '恢复通话后可用';

  @override
  String get callKeyOffReconnecting => '通话恢复后可再次使用';

  @override
  String get callKeyOffTwoCalls => '仅一路通话时可用：请先合并或结束另一路';

  @override
  String get callKeyOffUntilAnswered => '接通后可用';

  @override
  String get callKeyUnconfirmed => '对方可能未收到您在拨号键盘上的输入。';

  @override
  String callMicChanged(String name) {
    return '麦克风已切换为 $name';
  }

  @override
  String get callMicChangedUnnamed => '麦克风已切换为电脑的默认设备';

  @override
  String get callMicMissing => '麦克风已关闭：对方听不到你的声音。';

  @override
  String get callMicOpen => '打开手机设置';

  @override
  String get callMicText => 'NeoPBX 需要麦克风来拨打和接听电话。请在手机设置中为 NeoPBX 打开麦克风，然后返回。';

  @override
  String get callMicTitle => '允许使用麦克风';

  @override
  String get callMicTurnOn => '打开麦克风';

  @override
  String get callMove => '转移此通话';

  @override
  String get callMoveBack => '移回这部手机';

  @override
  String get callMoveCall => '转移通话';

  @override
  String callMoveDone(String device) {
    return '通话已转到 $device。';
  }

  @override
  String get callMoveFailed => '无法转移通话。通话仍在这里。';

  @override
  String callMoveFailedBusy(String device) {
    return '$device 忙。通话仍在这里。';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device 拒接了。通话仍在这里。';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device 未接听。通话仍在这里。';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return '$device 上没有人按 1。通话仍在这里。';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '无法联系 $device。通话仍在这里。';
  }

  @override
  String get callMoveMobile => '我的手机';

  @override
  String get callMoveNone => '你的其他设备都未连接。';

  @override
  String callMoveRinging(String device) {
    return '正在 $device 上响铃…';
  }

  @override
  String get callNoise => '降噪';

  @override
  String callNowOn(String device) {
    return '现在在 $device';
  }

  @override
  String callOnHold(String time) {
    return '保持中 $time';
  }

  @override
  String get callPermAllow => '允许';

  @override
  String get callPermBluetoothReason => 'NeoPBX 需要蓝牙权限以将通话音频路由到你的耳机。';

  @override
  String get callPermMicReason => 'NeoPBX 需要麦克风权限，以便对方听到你的声音。';

  @override
  String get callPermNotificationsReason => 'NeoPBX 需要通知权限，以便在锁屏时显示来电。';

  @override
  String get callQualityFair => '连接一般';

  @override
  String callQualityLine(String level, String reason) {
    return '$level：$reason';
  }

  @override
  String get callQualityPoor => '连接较差';

  @override
  String get callQualityReasonJitter => '延迟不稳定（抖动）';

  @override
  String get callQualityReasonLatency => '延迟较长';

  @override
  String get callQualityReasonNoAudio => '收不到声音';

  @override
  String get callQualityReasonPacketLoss => '丢包严重';

  @override
  String callReconnecting(String seconds) {
    return '正在重新连接，$seconds 秒';
  }

  @override
  String get callReply => '用消息回复';

  @override
  String get callReplyBusy => '我正在通话中。请留言。';

  @override
  String get callReplyChat => '你能给我发聊天消息吗？';

  @override
  String get callReplyLater => '我几分钟后给你回电。';

  @override
  String get callReplyOwn => '或自己写';

  @override
  String get callReplySend => '发送并拒绝';

  @override
  String callReplyTitle(String name) {
    return '回复 $name';
  }

  @override
  String get callResume => '恢复';

  @override
  String get callRouteCar => '车载音频';

  @override
  String get callRouteWired => '有线耳机';

  @override
  String get callSecondCall => '第二个来电';

  @override
  String get callSendNow => '立即转接';

  @override
  String get callSendVoicemail => '转到语音信箱';

  @override
  String get callStateConnecting => '正在连接';

  @override
  String get callStateDialing => '正在呼叫';

  @override
  String get callStateRemoteHeld => '对方已保持通话';

  @override
  String get callStateRingingOut => '正在振铃';

  @override
  String get callSwap => '切换';

  @override
  String get callSystemInCall => '通话中';

  @override
  String get callSystemIncoming => '来电';

  @override
  String get callSystemIncomingVideo => '视频来电';

  @override
  String get callSystemMuted => '已静音';

  @override
  String get callSystemOnHold => '保持中';

  @override
  String get callSystemOnHoldMuted => '保持中，已静音';

  @override
  String get callTakeFax => '作为传真接收';

  @override
  String get callTonesSent => '已发送的音调';

  @override
  String get callTransfer => '转接';

  @override
  String callTransferDone(String name, String target) {
    return '$name 现在与 $target 通话';
  }

  @override
  String callTransferSent(String name, String target) {
    return '正在将 $name 转接给 $target';
  }

  @override
  String callTransferTitle(String name) {
    return '转接 $name';
  }

  @override
  String get callVideo => '视频';

  @override
  String get callWeak => '连接较弱';

  @override
  String get callWeakDelay => '连接较弱：你的声音延迟到达';

  @override
  String get callWeakNote => '连接较弱：你的网络正在丢失音频';

  @override
  String callWith(String name) {
    return '与 $name 通话';
  }

  @override
  String get cancel => '取消';

  @override
  String get carAddPerson => '添加他人';

  @override
  String get carAddTo => '加入通话';

  @override
  String get carAnswer => '接听';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => '空闲';

  @override
  String get carAway => '离开';

  @override
  String get carCall => '呼叫';

  @override
  String get carCallBack => '回拨';

  @override
  String carCalledLine(String line) {
    return '呼叫了 $line';
  }

  @override
  String get carCalling => '正在呼叫';

  @override
  String get carContacts => '联系人';

  @override
  String get carDecline => '拒接';

  @override
  String get carDelete => '删除';

  @override
  String get carDiscordChannels => 'Discord 频道';

  @override
  String get carDoNotDisturb => '勿扰';

  @override
  String get carEmptyRoom => '会议室里没有人';

  @override
  String get carFavourites => '收藏';

  @override
  String get carHangUp => '挂断';

  @override
  String carHeldCall(String name) {
    return '$name，保持中';
  }

  @override
  String get carHold => '保持';

  @override
  String get carInUse => '正在使用';

  @override
  String get carIncoming => '来电';

  @override
  String get carIncomingCall => '来电';

  @override
  String get carLockedText => '停车后再解锁 NeoPBX。';

  @override
  String get carLockedTitle => 'NeoPBX 已锁定';

  @override
  String get carLoggedIn => '已登录';

  @override
  String get carLoggedOut => '已退出';

  @override
  String get carMarkHeard => '标为已听';

  @override
  String get carMarkNew => '标为新留言';

  @override
  String get carMeetingLocked => '已锁定';

  @override
  String get carMeetings => '会议和会议室';

  @override
  String get carMicrophoneText => 'NeoPBX 不能使用麦克风。停车后在设置中允许。';

  @override
  String get carMissed => '未接';

  @override
  String get carMore => '更多';

  @override
  String get carMute => '静音';

  @override
  String get carMuted => '已静音';

  @override
  String get carNeedsPin => '需要 PIN 码';

  @override
  String get carNewMessage => '新';

  @override
  String get carNoCalls => '还没有通话';

  @override
  String get carNoColleagues => '没有同事';

  @override
  String get carNoContacts => '没有联系人';

  @override
  String get carNoFavourites => '还没有收藏';

  @override
  String get carNoMeetings => '今天没有会议';

  @override
  String get carNoNumber => '没有号码';

  @override
  String get carNoPhoneOnline => '没有电话在线';

  @override
  String get carNoQueues => '你不在任何队列中';

  @override
  String get carNoVoicemail => '没有语音留言';

  @override
  String get carNotByPhone => '不能通过电话';

  @override
  String get carOffline => '离线';

  @override
  String get carOfflineText => '没有网络。NeoPBX 会自动重新连接。';

  @override
  String get carOnCall => '通话中';

  @override
  String get carOnHold => '保持中';

  @override
  String get carOtherCalls => '其他通话';

  @override
  String get carOutgoing => '去电';

  @override
  String carPeopleInRoom(String count) {
    return '会议室里有 $count 人';
  }

  @override
  String get carPhoneSystem => '电话系统';

  @override
  String get carPlay => '播放';

  @override
  String get carQueues => '队列';

  @override
  String get carRecent => '最近';

  @override
  String get carReconnecting => '正在重新连接';

  @override
  String get carResume => '恢复';

  @override
  String get carRinging => '响铃中';

  @override
  String get carRooms => '电话会议室';

  @override
  String get carRunningNow => '正在进行';

  @override
  String get carSignedOutText => '停车后再登录 NeoPBX。';

  @override
  String get carSignedOutTitle => '未登录';

  @override
  String carStartsAt(String time) {
    return '$time 开始';
  }

  @override
  String get carStatus => '状态';

  @override
  String get carStop => '停止';

  @override
  String get carSwap => '切换';

  @override
  String get carTalking => '通话中';

  @override
  String get carTeam => '团队';

  @override
  String get carToday => '今天';

  @override
  String get carTransfer => '转接';

  @override
  String get carTransferTo => '转接给';

  @override
  String get carUnmute => '取消静音';

  @override
  String get carUnreachableText => '电话系统没有响应。NeoPBX 会自动重试。';

  @override
  String get carVoicemail => '语音信箱';

  @override
  String carWaiting(String count) {
    return '$count 人在等待';
  }

  @override
  String get carYourRoom => '你的会议室';

  @override
  String get chatActionFailed => '操作失败，请重试。';

  @override
  String get chatAddMember => '添加';

  @override
  String get chatAddPeople => '添加人员';

  @override
  String get chatAttach => '添加附件';

  @override
  String get chatAttachedFiles => '附件';

  @override
  String get chatBackToList => '返回会话列表';

  @override
  String get chatCameraOff => 'NeoPBX 的相机已关闭。请在手机设置中为 NeoPBX 开启相机，然后重试。';

  @override
  String get chatCameraUnavailable => '此设备没有可用的摄像头。';

  @override
  String get chatCancelEdit => '取消编辑';

  @override
  String get chatCancelReply => '取消回复';

  @override
  String get chatChooseFile => '选择文件';

  @override
  String get chatChooseMembers => '选择成员';

  @override
  String get chatChoosePerson => '选择人员';

  @override
  String get chatChoosePhoto => '选择照片';

  @override
  String get chatClose => '标记为已处理';

  @override
  String get chatCloseText => '该会话会从进行中列表移出。对方发来新消息时会开始新会话。';

  @override
  String chatCloseTitle(String title) {
    return '要将 $title 标记为已处理吗？';
  }

  @override
  String get chatClosedDone => '已将会话标记为已处理。';

  @override
  String get chatClosedNotice => '此会话已处理完毕，请重新打开后再回复。';

  @override
  String get chatContactOptedOut => '拒收消息（STOP）';

  @override
  String get chatConversationActions => '会话操作';

  @override
  String get chatConversations => '会话';

  @override
  String get chatCopied => '已复制到剪贴板';

  @override
  String get chatCopy => '复制';

  @override
  String get chatDayToday => '今天';

  @override
  String get chatDayYesterday => '昨天';

  @override
  String get chatDecline => '拒绝';

  @override
  String get chatDelete => '删除';

  @override
  String get chatDeleteMessage => '删除消息';

  @override
  String get chatDeleteMessageText => '会话中的所有人都会看到有一条消息被删除，其正文和文件将被移除。';

  @override
  String get chatDeleteMessageTitle => '删除此消息？';

  @override
  String get chatDeleteText => '此会话的所有消息和文件都将对所有人删除。';

  @override
  String chatDeleteTitle(String title) {
    return '删除 $title？';
  }

  @override
  String get chatDeliveryDelivered => '已送达';

  @override
  String get chatDeliveryFailed => '未送达';

  @override
  String get chatDeliveryQueued => '等待发送';

  @override
  String get chatDeliverySent => '已发送';

  @override
  String get chatDepartment => '部门';

  @override
  String get chatDepartmentConversation => '部门全体成员';

  @override
  String chatDraftPrefix(String text) {
    return '草稿：$text';
  }

  @override
  String get chatEdit => '编辑';

  @override
  String get chatEdited => '已修改';

  @override
  String get chatEditing => '正在编辑你的消息';

  @override
  String get chatEmptyText => '与同事的聊天和来自外部的消息会显示在这里。';

  @override
  String get chatEmptyTitle => '还没有会话';

  @override
  String get chatExtension => '分机';

  @override
  String get chatFileOpenFailed => '无法打开文件。';

  @override
  String chatFileTooLarge(String max) {
    return '文件大于 $max。';
  }

  @override
  String get chatFileTypeNotAllowed => '不允许此文件类型。';

  @override
  String chatFilesCount(String count) {
    return '文件：$count';
  }

  @override
  String chatFilesLimit(String max) {
    return '每条消息最多 $max 个文件。';
  }

  @override
  String get chatForbidden => '你没有此操作的权限。';

  @override
  String get chatGroupTitle => '群组名称';

  @override
  String get chatLeave => '退出';

  @override
  String get chatLeaveText => '你将无法再看到此群组及其消息。';

  @override
  String chatLeaveTitle(String title) {
    return '退出 $title？';
  }

  @override
  String get chatLinkOpenFailed => '无法打开链接。';

  @override
  String get chatLoadFailed => '无法加载聊天。';

  @override
  String get chatLoadOlder => '加载更早的消息';

  @override
  String get chatLoadingConversations => '正在加载会话。';

  @override
  String get chatLoadingMembers => '正在加载成员。';

  @override
  String get chatLoadingMessages => '正在加载消息。';

  @override
  String get chatLoadingPeople => '正在加载人员。';

  @override
  String chatLost(String title) {
    return '你已无法查看会话 $title。';
  }

  @override
  String get chatMakeAdmin => '设为管理员';

  @override
  String get chatMakeMember => '设为成员';

  @override
  String get chatMakeOwner => '转让群组';

  @override
  String chatMemberActions(String name) {
    return '$name 的操作';
  }

  @override
  String get chatMembers => '成员';

  @override
  String chatMembersCount(String count) {
    return '成员：$count';
  }

  @override
  String get chatMembersFailed => '无法加载成员列表。';

  @override
  String chatMembersTitle(String title) {
    return '$title 的成员';
  }

  @override
  String get chatMessageActions => '消息操作';

  @override
  String get chatMessageDeleted => '此消息已被删除。';

  @override
  String chatMessageTo(String title) {
    return '发送给 $title 的消息';
  }

  @override
  String chatMessagesLabel(String title) {
    return '与 $title 的消息';
  }

  @override
  String get chatMessagesMatching => '消息';

  @override
  String get chatMute => '免打扰';

  @override
  String get chatMuted => '已免打扰，仅当消息提及你时才会提醒。';

  @override
  String get chatNew => '新会话';

  @override
  String get chatNewDirect => '单人';

  @override
  String get chatNewGroup => '群组';

  @override
  String get chatNewKind => '会话对象';

  @override
  String get chatNewMessage => '新消息';

  @override
  String chatNewMessageFrom(String name) {
    return '来自 $name 的新消息';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => '新会话';

  @override
  String get chatNoConversation => '未打开会话';

  @override
  String get chatNoConversationsFiltered => '没有匹配的会话。';

  @override
  String get chatNoMembers => '暂无成员。';

  @override
  String get chatNoMessages => '尚无消息，发第一条吧。';

  @override
  String get chatNoPeople => '目前还没有可以聊天的人员。';

  @override
  String get chatNoPeopleFound => '没有匹配的人员。';

  @override
  String get chatNoPermission => '您没有执行此操作的权限。请联系管理员。';

  @override
  String get chatNoSmsNumbers => '你的号码尚未开通短信功能。';

  @override
  String get chatNotificationChannel => '聊天消息';

  @override
  String get chatNotificationMarkRead => '标为已读';

  @override
  String get chatNotificationReply => '回复';

  @override
  String get chatNotificationReplyHint => '输入回复';

  @override
  String get chatNumbersFailed => '无法加载短信号码。';

  @override
  String chatOfferedTo(String name) {
    return '已分配给 $name';
  }

  @override
  String get chatOfferedToYou => '已分配给你';

  @override
  String get chatOffline => '离线';

  @override
  String get chatOfflineQueued => '等待连接';

  @override
  String get chatOnline => '在线';

  @override
  String get chatOpen => '打开';

  @override
  String get chatOpenFile => '打开文件';

  @override
  String get chatPeopleFailed => '无法加载人员列表。';

  @override
  String chatPersonInfo(String name) {
    return '$name 的详情';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return '无法从此照片中移除位置数据。请将其另存为 JPEG 或 PNG，或使用“$chooseFile”。';
  }

  @override
  String get chatPick => '请从列表中选择一个会话。';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => '快速回复';

  @override
  String get chatReadOnlyNotice => '请先接手此会话再回复。';

  @override
  String chatRemoveFile(String name) {
    return '移除 $name';
  }

  @override
  String get chatRemoveMember => '移除';

  @override
  String get chatRemoveMemberText => '对方将无法再看到此群组及其消息。';

  @override
  String chatRemoveMemberTitle(String name) {
    return '移除 $name？';
  }

  @override
  String get chatRename => '重命名';

  @override
  String get chatRenameTitle => '重命名群组';

  @override
  String get chatReopen => '重新打开';

  @override
  String get chatReply => '回复';

  @override
  String chatReplyingTo(String name) {
    return '正在回复 $name';
  }

  @override
  String get chatRetry => '重试';

  @override
  String get chatRoleAdmin => '管理员';

  @override
  String get chatRoleMember => '成员';

  @override
  String get chatRoleOwner => '群主';

  @override
  String get chatSaveEdit => '保存';

  @override
  String get chatSaveFile => '保存文件';

  @override
  String get chatSearchConversations => '搜索会话';

  @override
  String get chatSearchPeople => '搜索人员';

  @override
  String get chatSeen => '已读';

  @override
  String get chatSend => '发送';

  @override
  String get chatSendFailed => '消息发送失败。';

  @override
  String get chatSending => '正在发送';

  @override
  String get chatShowAll => '全部';

  @override
  String get chatShowClosed => '已处理';

  @override
  String get chatShowExternal => '客户';

  @override
  String get chatShowLabel => '显示';

  @override
  String get chatShowMine => '我的';

  @override
  String get chatShowTeam => '团队';

  @override
  String get chatShowWaiting => '等待中';

  @override
  String get chatSignedOut => '请重新登录以阅读和发送消息。';

  @override
  String get chatSmsFirstMessage => '首条消息';

  @override
  String get chatSmsFrom => '发送号码';

  @override
  String get chatSmsTo => '收件号码';

  @override
  String get chatSmsToHint => '按拨号方式填写，例如 030 23125821。';

  @override
  String chatSmsVia(String number) {
    return '发往 $number 的短信';
  }

  @override
  String get chatSomeone => '某人';

  @override
  String get chatStart => '开始';

  @override
  String get chatStartFailed => '无法开始会话。';

  @override
  String get chatStateActive => '已接手';

  @override
  String get chatStateClosed => '已处理';

  @override
  String get chatStateWaiting => '等待中';

  @override
  String chatSystemClosed(String name) {
    return '$name 将会话标记为已处理。';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return '因 $days 天无消息而自动关闭。';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name 希望重新接收消息。';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name 要求不再接收消息。';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name 创建了群组 $title。';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name 将群组重命名为 $title。';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name 添加了 $member。';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name 退出了群组。';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name 移除了 $member。';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name 将 $member 设为管理员。';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name 将 $member 设为成员。';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name 将群组转让给了 $member。';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name 重新打开了会话。';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name 接手了会话。';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name 将会话退回至 $to。';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name 将会话转交给了 $to。';
  }

  @override
  String get chatSystemVisitorEnded => '客服人员已结束访客的聊天。';

  @override
  String get chatSystemVisitorLeft => '访客已离开聊天。';

  @override
  String get chatSystemVisitorMissed => '无人及时回复。已请访客留言。';

  @override
  String get chatSystemVisitorOfflineMessage => '访客在无人值守时留下了消息。';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => '接手';

  @override
  String get chatTakePhoto => '拍照';

  @override
  String chatTakenBy(String name) {
    return '由 $name 负责';
  }

  @override
  String get chatTeamArchived => '已归档到备份目标';

  @override
  String chatTooLong(String max) {
    return '消息超过 $max 个字符。';
  }

  @override
  String get chatTranscriptHint => '留空则不发送邮件。';

  @override
  String get chatTranscriptTo => '将聊天记录发送至邮箱';

  @override
  String get chatTransfer => '转交';

  @override
  String chatTransferBack(String name) {
    return '退回至 $name，由首位回复的人接手';
  }

  @override
  String get chatTransferFailed => '无法转交会话。';

  @override
  String chatTransferTitle(String title) {
    return '转交 $title';
  }

  @override
  String chatTypingMany(String count) {
    return '正在输入的人数：$count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name 正在输入。';
  }

  @override
  String get chatUnmute => '取消免打扰';

  @override
  String get chatUploadFailed => '文件上传失败。';

  @override
  String chatUploading(String percent) {
    return '正在上传，$percent%';
  }

  @override
  String get chatWriteMessage => '输入消息';

  @override
  String get chatYou => '你';

  @override
  String chatYouNamed(String name) {
    return '$name（你）';
  }

  @override
  String get close => '关闭';

  @override
  String get commonBack => '返回';

  @override
  String get commonContinue => '继续';

  @override
  String get commonCopied => '已复制到剪贴板';

  @override
  String get commonDone => '完成';

  @override
  String get commonLoading => '加载中...';

  @override
  String get commonNobodyMatches => '没有匹配的人。';

  @override
  String get commonNone => '无';

  @override
  String get commonOff => '关';

  @override
  String get commonOn => '开';

  @override
  String get commonReadOnlyPage => '您可以查看此页面，但无法更改。';

  @override
  String get commonRefresh => '刷新';

  @override
  String get commonRetry => '重试';

  @override
  String get commonToday => '今天';

  @override
  String get commonYesterday => '昨天';

  @override
  String get contactKindFax => '传真';

  @override
  String get contactKindHome => '住宅';

  @override
  String get contactKindMobile => '手机';

  @override
  String get contactKindOther => '其他';

  @override
  String get contactKindWork => '工作';

  @override
  String get contactsCompany => '公司';

  @override
  String get contactsEmail => '电子邮件';

  @override
  String get contactsEmptyText => '电话系统通讯录中的联系人会显示在这里。';

  @override
  String get contactsEmptyTitle => '还没有联系人';

  @override
  String get contactsLoadFailed => '无法加载电话簿。';

  @override
  String contactsMoreThanShown(String count) {
    return '显示前 $count 个。搜索以找到其他联系人。';
  }

  @override
  String get contactsNoMatch => '没有与搜索匹配的结果。';

  @override
  String get contactsNotFound => '未找到联系人';

  @override
  String get contactsOnPhone => '此手机上';

  @override
  String get contactsPermissionAllow => '允许访问联系人';

  @override
  String get contactsPermissionDeniedText => '手机设置中已关闭联系人权限。联系人仅保留在此设备上，绝不会上传。';

  @override
  String get contactsPermissionText => 'NeoPBX 仅在此设备上读取手机联系人，绝不会上传。';

  @override
  String get contactsPermissionTitle => '此手机上的联系人';

  @override
  String get contactsPersonal => '个人';

  @override
  String get contactsPhoneEmptyText => '手机通讯录中带有电话号码的联系人会显示在这里。';

  @override
  String get contactsPhoneEmptyTitle => '此手机上没有联系人';

  @override
  String get contactsPhonebook => '电话簿';

  @override
  String get contactsSearch => '搜索联系人';

  @override
  String get contactsSourceCompany => '公司通讯录';

  @override
  String get contactsSourcePersonal => '个人通讯录';

  @override
  String get dayFriday => '星期五';

  @override
  String get dayMonday => '星期一';

  @override
  String get daySaturday => '星期六';

  @override
  String get daySunday => '星期日';

  @override
  String get dayThursday => '星期四';

  @override
  String get dayTuesday => '星期二';

  @override
  String get dayWednesday => '星期三';

  @override
  String get decline => '拒接';

  @override
  String get deleteLabel => '删除';

  @override
  String get desktopAppLockHint => '使用 Windows Hello、Touch ID 或电脑密码锁定应用的打开。来电和通知仍会显示。';

  @override
  String get desktopAppLockUnavailable => '请先在此电脑上设置 Windows Hello 或 Touch ID。';

  @override
  String get desktopCallPageAnswered => '我接听时';

  @override
  String desktopCallPageHint(String number) {
    return '一个网址，在来电号码的位置写 $number，例如你的客户系统中的搜索。留空则不打开任何页面。';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return '请输入以 https:// 开头并且只包含一次 $number 的网址。';
  }

  @override
  String get desktopCallPageRinging => '响铃时';

  @override
  String get desktopCallPageTitle => '来电页面';

  @override
  String get desktopClearSearch => '清除搜索';

  @override
  String get desktopCloseToTray => '关闭后继续运行';

  @override
  String get desktopDock => '停靠';

  @override
  String get desktopDockMainScreen => '主屏幕';

  @override
  String desktopDockScreen(String number) {
    return '屏幕 $number';
  }

  @override
  String get desktopDockToEdge => '停靠在屏幕边缘';

  @override
  String get desktopDockWhere => 'NeoPBX 停靠在哪里？';

  @override
  String get desktopDockWhereText => '此屏幕两侧都连着其他显示器。请选择屏幕和边缘。';

  @override
  String get desktopEnrolAccountNote => '继续之前，请确认你信任此电话系统。此电脑将登录到创建该代码的账户。';

  @override
  String desktopEnrolReplaceNote(String account) {
    return '此电脑已在此电话系统上登录了 $account。继续将替换该登录。';
  }

  @override
  String get desktopFaxBackgroundOff => '打印内容会在打印队列中等待，直到你打开 NeoPBX。';

  @override
  String get desktopFaxBackgroundSwitch => '打印时打开 NeoPBX';

  @override
  String get desktopFaxNotSaved => '无法保存打印机设置。请重新设置打印机。';

  @override
  String get desktopFaxPopupAdd => '添加页面';

  @override
  String get desktopFaxPopupAnother => '又收到了一份打印件';

  @override
  String get desktopFaxPopupCancelled => '打印已取消。';

  @override
  String get desktopFaxPopupMore => '更多选项';

  @override
  String get desktopFaxPopupNotAllowed => '此账户不能发送传真。未发送任何内容。';

  @override
  String get desktopFaxPopupPrintout => '打印件';

  @override
  String get desktopFaxPopupReceiving => '正在接收打印件';

  @override
  String get desktopFaxPopupWaitingServer => '正在等待电话系统。';

  @override
  String get desktopFaxPreviewReadyOff => '打印内容的显示会晚约一秒。';

  @override
  String get desktopFaxPreviewReadySwitch => '保持传真预览就绪';

  @override
  String get desktopFaxPrintoutsLostOne => 'NeoPBX 关闭时丢失了 1 份打印件。请重新打印。';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return 'NeoPBX 关闭时丢失了 $count 份打印件。请重新打印。';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 份打印件等待中';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count 份打印件等待中';
  }

  @override
  String get desktopFaxQuitBack => '返回';

  @override
  String get desktopFaxQuitDiscard => '退出并丢弃';

  @override
  String get desktopFaxQuitUnknown => '可能有打印件正在等待。请返回检查打印机，或退出并丢弃这些打印件。';

  @override
  String get desktopFaxQuitWaitingOne => '1 份打印件正在等待，将被丢弃。';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count 份打印件正在等待，将被丢弃。';
  }

  @override
  String get desktopFaxRefusedForeign => '已移除来自其他账户的打印。NeoPBX Fax 只接受你账户的打印。';

  @override
  String get desktopFaxRefusedFull => '未接收打印件：等待的页面太多。请先发送或取消它们。';

  @override
  String get desktopFaxRemove => '移除打印机';

  @override
  String get desktopFaxSettingsTitle => '传真打印机';

  @override
  String get desktopFaxSetup => '设置打印机';

  @override
  String get desktopFaxStateBackgroundElevated => '如需在后台打印，请以非管理员身份重新启动 NeoPBX。';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name 已就绪。';
  }

  @override
  String get desktopFaxStateBusy => '正在设置打印机';

  @override
  String desktopFaxStateElsewhere(String host) {
    return '传真打印机正在 $host 上使用。';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name 照常工作。管理员需要再设置一次以完成更新。';
  }

  @override
  String get desktopFaxStateNameTaken => '这台电脑上的另一台打印机已经使用了传真打印机的名称。管理员先将其重命名或删除，再设置传真打印机。';

  @override
  String get desktopFaxStateNeedsAdmin => '你的账户不能添加打印机。管理员可以允许一次。';

  @override
  String get desktopFaxStateNoSpooler => '这台电脑没有打印系统。请安装 CUPS 以使用传真打印机。';

  @override
  String get desktopFaxStatePolicyOff => '管理员已关闭传真打印机。';

  @override
  String get desktopFaxStatePortTaken => '另一个程序正在使用传真打印机的端口。请设置打印机，将其移到空闲端口。';

  @override
  String get desktopFaxStateProfileMismatch => '传真打印机无法使用 NeoPBX 存放数据的文件夹。请联系管理员。';

  @override
  String desktopFaxStateReady(String name) {
    return '$name 已就绪。NeoPBX 关闭时，打印件会在打印队列中等待。';
  }

  @override
  String get desktopFaxStateSetUpAgain => '需要管理员重新设置传真打印机。';

  @override
  String get desktopFaxStateSignedOut => '登录到可以发送传真的电话系统后，打印机就会出现。';

  @override
  String desktopFaxStateStuck(String name) {
    return '你的账户无法移除 $name。请管理员在此电脑的打印机设置中移除它。';
  }

  @override
  String get desktopFaxStorage => '传真打印机无法访问密钥环。请解锁后重试。';

  @override
  String get desktopFaxUnavailable => '传真打印机不可用。请检查此计算机上的打印机，然后重试。';

  @override
  String get desktopFaxUnreadable => '无法读取打印件。请重新打印。';

  @override
  String get desktopIncomingTitle => '来电';

  @override
  String get desktopKeepInTray => '关闭窗口后在托盘中继续运行';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => '空格';

  @override
  String get desktopLinkEmergency => '这是紧急号码。拨打前请核对。';

  @override
  String desktopLinkFrom(String scheme) {
    return '来自 $scheme 链接';
  }

  @override
  String get desktopLinkNoSystem => '请先添加电话系统，然后重新打开链接。';

  @override
  String get desktopLinkPrefill => '填入拨号盘';

  @override
  String get desktopLinkTitle => '通过电话链接拨号';

  @override
  String get desktopLogNotPrivate => 'NeoPBX 无法将此文件夹设为私有，因此没有写入日志。请删除该文件夹，然后重新启动 NeoPBX。';

  @override
  String get desktopLogNotWritten => 'NeoPBX 无法写入此文件夹，因此没有写入日志。请检查可用磁盘空间，然后重新启动 NeoPBX。';

  @override
  String get desktopMicText => 'NeoPBX 需要麦克风才能拨打和接听电话。请在电脑设置中允许 NeoPBX 使用麦克风，然后返回。';

  @override
  String get desktopMoveBack => '移回此电脑';

  @override
  String get desktopNameOnComputer => '在此电脑上的名称';

  @override
  String get desktopNotifyPermissionOff => '电脑设置中的通知已关闭。';

  @override
  String get desktopOfflineTitle => '无法连接服务器';

  @override
  String get desktopOpenLinks => '使用 NeoPBX 打开电话链接（tel:、callto: 和 sip:）';

  @override
  String get desktopOpenLogFolder => '打开日志文件夹';

  @override
  String get desktopOpenSystemSettings => '打开系统设置';

  @override
  String get desktopPaperFailed => '无法读取这台电脑的打印机。';

  @override
  String desktopPaperRefused(String printers) {
    return '管理员移除了 $printers。关闭再打开此选项即可重新提供。';
  }

  @override
  String get desktopPaperSwitch => '在这台电脑的打印机上打印收到的传真';

  @override
  String get desktopPasskeyNone => '在此电脑上未找到此电话系统的通行密钥。';

  @override
  String get desktopPhoneLinks => '用 NeoPBX 打开电话链接';

  @override
  String desktopPolicyClosed(String reason) {
    return '无法读取此计算机上的策略：$reason。在能够读取之前，传真打印机和登录时启动保持关闭。';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return '无法读取此计算机上的策略：$reason。它上次设定的内容仍然有效。';
  }

  @override
  String get desktopPolicyNote => '管理员已为此电脑设置了其中部分设置。';

  @override
  String get desktopPolicyReasonJson => '文件不是有效的 JSON';

  @override
  String get desktopPolicyReasonLink => '文件是链接';

  @override
  String get desktopPolicyReasonOther => '无法检查';

  @override
  String get desktopPolicyReasonOwner => '所有者不是管理员';

  @override
  String get desktopPolicyReasonSize => '文件太大';

  @override
  String get desktopPolicyReasonUnchecked => '无法在此电脑上检查该文件';

  @override
  String get desktopPolicyReasonWritable => '其他账户可以更改该文件或其文件夹';

  @override
  String desktopPolicyRefused(String reason) {
    return '找到了策略文件，但未使用：$reason。';
  }

  @override
  String get desktopPolicySet => '由管理员设置';

  @override
  String desktopPopupOn(String line) {
    return '$line';
  }

  @override
  String get desktopQuitHangupWaiting => '挂断尚未送达服务器，因此对方可能仍在通话中。如果 NeoPBX 保持运行，服务器恢复后会立即发送挂断。';

  @override
  String get desktopRecoveryText => '如果你无法再使用此电脑，每个代码可让你登录一次。请妥善保存。它们只显示这一次。';

  @override
  String get desktopRemoveFromComputer => '从此电脑移除';

  @override
  String get desktopRingDevice => '响铃设备';

  @override
  String get desktopRingDeviceGone => '未连接：在电脑的输出响铃';

  @override
  String get desktopRingNeedsMicrophone => '要在耳机上响铃，NeoPBX 需要麦克风权限。';

  @override
  String get desktopRingToneSystem => '默认';

  @override
  String get desktopSameAsComputer => '跟随电脑';

  @override
  String get desktopSearchAccount => '账户 帐号 服务器 地址';

  @override
  String get desktopSearchBrowser => 'URL CRM 网站 浏览器 来电者';

  @override
  String get desktopSearchChat => '聊天 预览 隐私 通知';

  @override
  String get desktopSearchClipboard => '剪贴板 粘贴 号码';

  @override
  String get desktopSearchDock => '屏幕 显示器 停靠 位置';

  @override
  String get desktopSearchLogout => '退出登录 注销 断开连接';

  @override
  String get desktopSearchPrinter => '打印机 打印 传真 队列';

  @override
  String get desktopSearchShortcut => '快捷键 热键 按键组合';

  @override
  String get desktopSearchSound => '响铃 铃声 扬声器 耳机 输出 音频 设备';

  @override
  String get desktopSearchStartup => '开机启动 自动运行 登录';

  @override
  String get desktopSearchStatus => '在线状态 可用 勿扰';

  @override
  String get desktopSearchSupport => '支持 帮助 故障排查 日志';

  @override
  String get desktopSearchTheme => '主题 颜色 外观 夜间模式';

  @override
  String get desktopSearchTray => '托盘 后台 关闭窗口';

  @override
  String get desktopSessionsEndThisComputer => '这会让此电脑退出此电话系统。之后可以重新登录。';

  @override
  String get desktopSessionsThisComputer => '此电脑';

  @override
  String get desktopSettingsKeyboard => '键盘快捷键';

  @override
  String get desktopSettingsNoMatch => '没有与搜索匹配的设置。';

  @override
  String get desktopSettingsSearch => '搜索设置';

  @override
  String get desktopSettingsSound => '声音';

  @override
  String get desktopSetupPasskey => '在此电脑上使用通行密钥';

  @override
  String get desktopShortcutCallSelection => '拨打选中的号码';

  @override
  String get desktopShortcutCopy => '在任意程序中复制号码，然后按快捷键。';

  @override
  String get desktopShortcutInvalid => '此快捷键无效。请使用 Ctrl、Alt 或 Shift 等修饰键加一个键，例如 Ctrl+Shift+D。';

  @override
  String get desktopShortcutNone => '无';

  @override
  String get desktopShortcutPress => '按下按键，或按 Backspace 表示不设置';

  @override
  String get desktopShortcutSelect => '在任意程序中选中号码，然后按快捷键。';

  @override
  String get desktopShortcutTaken => '另一个程序正在使用此快捷键。请换一个。';

  @override
  String get desktopShortcutWayland => '当其他程序在前台时，此桌面不允许应用使用快捷键。';

  @override
  String get desktopShortcutsTitle => '键盘';

  @override
  String get desktopSignOutComputer => '在此电脑上退出登录';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return '在重新登录前，此电脑将不再接收来自 $name 的来电。';
  }

  @override
  String get desktopSignOutSystem => '退出此电话系统';

  @override
  String get desktopStartAtSignIn => '登录这台电脑时启动 NeoPBX';

  @override
  String get desktopStartTitle => '启动和电话链接';

  @override
  String get desktopStartup => '登录时启动';

  @override
  String get desktopStripAskBeforeCall => '从侧边栏拨号前先询问';

  @override
  String desktopStripCallPerson(String name) {
    return '要呼叫 $name 吗？';
  }

  @override
  String get desktopStripEdge => '屏幕边缘';

  @override
  String get desktopStripEdgeLeft => '左侧';

  @override
  String get desktopStripEdgeRight => '右侧';

  @override
  String get desktopStripFold => '收起';

  @override
  String get desktopStripMacCovers => 'macOS 不会为应用保留屏幕边缘，因此其他窗口可能位于 NeoPBX 下方。';

  @override
  String get desktopStripNoDock => '这个桌面不让应用占用屏幕边缘，因此 NeoPBX 以普通窗口打开。';

  @override
  String get desktopStripOpen => '打开';

  @override
  String get desktopStripSearch => '姓名或号码';

  @override
  String desktopTrayCall(String name) {
    return '拨打 $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return '通过 $system 拨打';
  }

  @override
  String get desktopTrayInCall => '通话中';

  @override
  String get desktopTrayKeepRunning => '继续运行';

  @override
  String get desktopTrayQuit => '退出';

  @override
  String get desktopTrayReady => '可以拨打电话';

  @override
  String get desktopTrayRinging => '有来电正在响铃';

  @override
  String get desktopTraySettings => '设置…';

  @override
  String get desktopTrayShow => '显示 NeoPBX';

  @override
  String get desktopUpdateBadSignature => '有一个更新未通过检查：其签名不属于 NeoPBX。未安装任何内容。';

  @override
  String desktopUpdateByAdmin(String version) {
    return '版本 $version 已发布。此电脑上由管理员安装。';
  }

  @override
  String get desktopUpdateByItself => '在 NeoPBX 未使用时安装更新';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX 无法检查更新，稍后会再次检查。';

  @override
  String desktopUpdateFailed(String version) {
    return '无法安装版本 $version。NeoPBX 会照常运行。';
  }

  @override
  String get desktopUpdateFailedShort => '更新失败';

  @override
  String desktopUpdateInstall(String version) {
    return '安装版本 $version';
  }

  @override
  String get desktopUpdateInterrupted => '此计算机上之前的软件安装被中断。管理员需要先运行“sudo dpkg --configure -a”，才能安装更新。';

  @override
  String get desktopUpdateLocked => '另一个程序正在安装软件。请稍后再试更新。';

  @override
  String get desktopUpdateNoSpace => '此计算机上没有足够的可用空间进行更新。';

  @override
  String get desktopUpdateNotWritable => 'NeoPBX 无法在其文件夹中替换自身。要获取更新，请将 AppImage 移到你可以修改的文件夹。';

  @override
  String get desktopUpdateOthersOpen => '此电脑上有其他人打开了 NeoPBX。请在其关闭后再安装更新。';

  @override
  String desktopUpdateReady(String version) {
    return '版本 $version 已就绪。NeoPBX 将重新启动以使用它。';
  }

  @override
  String get desktopUpdateRestart => '立即重启';

  @override
  String get desktopUpdateWaiting => '此计算机上已有一个 NeoPBX 更新正在进行。NeoPBX 在那里关闭后即会安装。';

  @override
  String get desktopUpdateWaitsFax => '传真仍在发往电话系统。送达后再重启。';

  @override
  String get desktopVoicemailMicDenied => 'NeoPBX 需要麦克风来录制问候语。请在电脑设置中允许 NeoPBX 使用麦克风，然后重试。';

  @override
  String get desktopWindowMaximize => '最大化';

  @override
  String get desktopWindowMinimize => '最小化';

  @override
  String get desktopWindowRestore => '还原';

  @override
  String dialCallAgain(String name, String number) {
    return '再次呼叫 $name，$number';
  }

  @override
  String dialCallTarget(String name) {
    return '呼叫 $name';
  }

  @override
  String get dialErase => '删除最后一个字符';

  @override
  String dialExtension(String number) {
    return '分机 $number';
  }

  @override
  String dialFillsIn(String name) {
    return '呼叫，填入 $name';
  }

  @override
  String get dialHash => '井号';

  @override
  String get dialNothingTyped => '未输入内容';

  @override
  String get dialPad => '拨号盘';

  @override
  String get dialPaste => '粘贴';

  @override
  String get dialPasteNotANumber => '其中不包含电话号码。';

  @override
  String get dialPlaceholder => '输入姓名或号码';

  @override
  String get dialPlus => '添加加号';

  @override
  String get dialSmartPasteCallCopied => '拨打已复制的号码';

  @override
  String get dialSmartPasteLabel => '剪贴板中的号码';

  @override
  String get dialStar => '星号';

  @override
  String get errorAddressBlocked => '来自你的地址的请求已被阻止。';

  @override
  String get errorCertificateAuthority => '此设备不信任签发此地址证书的机构，因此应用不会连接。';

  @override
  String get errorCertificateExpired => '此地址的证书已过期或尚未生效，因此应用不会连接。';

  @override
  String get errorCertificateManaged => '如果你的组织有自己的证书颁发机构，管理员会在设备管理中为 NeoPBX 添加它。';

  @override
  String get errorCertificateName => '此地址的证书属于另一台服务器，因此应用不会连接。';

  @override
  String get errorNetwork => '无法连接到服务器。请检查网络连接后重试。';

  @override
  String get errorNoPermission => '您没有执行此操作的权限。请联系管理员。';

  @override
  String get errorRateLimited => '请求过多。请稍候再试。';

  @override
  String get errorServer => '服务器出错。请重试。';

  @override
  String get errorTryAgain => '重试';

  @override
  String get faxActionFailed => '操作未成功。请重试。';

  @override
  String get faxAllBoxes => '全部';

  @override
  String get faxAnswer => '用传真回复';

  @override
  String get faxApiNoExtension => '你需要一个分机才能发送传真。';

  @override
  String get faxApiNumberNotAllowed => '你的分机不能拨打这个号码，所以也无法向它发送传真。请询问管理员。';

  @override
  String get faxApiNumberUnreachable => '没有线路能到达这个号码。请检查号码或询问管理员。';

  @override
  String get faxApiPagesBusy => '服务器正在绘制大量传真页面。请几秒后再试。';

  @override
  String get faxApiRecipientEmergency => '传真不会发往紧急号码。请直接拨打该号码。';

  @override
  String get faxApiRecipientHelpLine => '传真不会发往求助热线。请直接拨打该号码。';

  @override
  String get faxApiRecipientInternal => '这个内部号码不是传真箱。请输入传真号码。';

  @override
  String get faxApiRecipientOwnBox => '这是该传真箱自己的号码。请输入收件人的传真号码。';

  @override
  String get faxBack => '返回传真';

  @override
  String get faxCall => '呼叫';

  @override
  String faxCancelMessage(String name) {
    return '发给 $name 的传真将不会发送。已发出的页面会留在收件人处。';
  }

  @override
  String get faxCancelTitle => '停止这份传真？';

  @override
  String get faxCancelled => '传真已停止。';

  @override
  String get faxCover => '封面页';

  @override
  String get faxDelete => '删除';

  @override
  String get faxDeleteAsk => '删除…';

  @override
  String get faxDeleteMessage => '所有阅读此传真箱的人都将看不到这份传真。';

  @override
  String faxDeleteTitle(String name) {
    return '删除与 $name 的传真？';
  }

  @override
  String get faxDeleted => '传真已删除。';

  @override
  String get faxDocuments => '文档';

  @override
  String get faxDownloadPdf => '下载为 PDF';

  @override
  String get faxErrorBarred => '此分机不允许拨打该号码。';

  @override
  String get faxErrorBlocked => '该号码已被屏蔽。';

  @override
  String get faxErrorBusy => '线路忙。';

  @override
  String get faxErrorCallLimit => '发送者的分机已达到呼叫限制。';

  @override
  String get faxErrorCancelled => '传真已取消。';

  @override
  String get faxErrorDocumentError => '无法读取传真文档。';

  @override
  String get faxErrorFailed => '传真失败。';

  @override
  String get faxErrorFaxFailed => '传真机未能完成传真。';

  @override
  String get faxErrorHungUp => '对方在传真过程中挂断。';

  @override
  String get faxErrorIncomplete => '并非所有页面都已送达。';

  @override
  String get faxErrorInterrupted => '传真进行中服务器重新启动。';

  @override
  String faxErrorLineDropped(String page) {
    return '线路在第 $page 页断开。';
  }

  @override
  String get faxErrorMaybeSent => '发送此传真期间服务器重新启动，传真可能已送达收件人。再次发送前请先向对方确认。';

  @override
  String get faxErrorNegotiationFailed => '两台传真机无法商定发送方式。';

  @override
  String get faxErrorNoAnswer => '无人接听。';

  @override
  String get faxErrorNoExtension => '发件人没有分机。';

  @override
  String get faxErrorNoPages => '没有页面送达。';

  @override
  String get faxErrorNoRoute => '没有呼出规则涵盖此号码。';

  @override
  String get faxErrorNotAFax => '该号码没有传真机应答。';

  @override
  String get faxErrorRecipientInvalid => '无法向此号码发送传真。';

  @override
  String get faxErrorRefused => '拨往此号码的呼叫会被拒绝。';

  @override
  String get faxErrorSenderLeft => '发送人已无权从此传真箱发送。';

  @override
  String get faxErrorTimeout => '传真耗时过长。';

  @override
  String get faxErrorTooLarge => '传真太大，无法保存。';

  @override
  String get faxErrorTransmissionFailed => '页面未能完整传输。';

  @override
  String get faxErrorTrunksFailed => '没有中继能接受此呼叫。';

  @override
  String get faxErrorUnavailable => '无法接通该号码。';

  @override
  String get faxErrorUnknownNumber => '该号码不存在。';

  @override
  String faxFileDown(String name) {
    return '将 $name 下移';
  }

  @override
  String faxFileRemove(String name) {
    return '移除 $name';
  }

  @override
  String faxFileUp(String name) {
    return '上移 $name';
  }

  @override
  String get faxFiles => '文件';

  @override
  String get faxForward => '通过邮件转发…';

  @override
  String faxForwardDomains(String domains) {
    return '仅限 $domains 的地址。';
  }

  @override
  String get faxForwardPlaceholder => 'name@example.com';

  @override
  String get faxForwardSend => '转发';

  @override
  String get faxForwardTitle => '通过邮件转发';

  @override
  String get faxForwardTo => '收件人';

  @override
  String get faxForwardedOne => '传真将通过邮件发出。';

  @override
  String get faxFrom => '发件方';

  @override
  String get faxLeftMinute => '还剩约 1 分钟';

  @override
  String faxLeftMinutes(String count) {
    return '还剩约 $count 分钟';
  }

  @override
  String get faxLeftSeconds => '还剩几秒';

  @override
  String get faxLeftUnderMinute => '还剩不到一分钟';

  @override
  String get faxLoadFailed => '无法加载传真。';

  @override
  String get faxMarkUnread => '标为未读';

  @override
  String faxMore(String name) {
    return '与 $name 的传真的更多操作';
  }

  @override
  String get faxMyBox => '个人';

  @override
  String get faxNew => '新传真';

  @override
  String get faxNewTo => '向此号码发送新传真';

  @override
  String get faxNoBoxText => '请向管理员申请传真箱。';

  @override
  String get faxNoBoxTitle => '没有传真箱';

  @override
  String get faxNoCamera => '此设备没有可用于扫描的相机。';

  @override
  String get faxNoPictures => '此服务器无法显示页面。请下载 PDF 阅读传真。';

  @override
  String get faxNone => '还没有传真。';

  @override
  String get faxNoneFound => '没有匹配的传真。';

  @override
  String get faxNote => '封面页备注';

  @override
  String get faxNotePlaceholder => '给收件人的备注';

  @override
  String faxNotifyFailed(String name, String reason) {
    return '发给 $name 的传真未发出。$reason';
  }

  @override
  String faxNotifySent(String name) {
    return '发给 $name 的传真已发出。';
  }

  @override
  String faxPage(String page) {
    return '第 $page 页';
  }

  @override
  String faxPageOf(String page, String pages) {
    return '第 $page 页，共 $pages 页';
  }

  @override
  String faxPagesOne(String count) {
    return '$count 页';
  }

  @override
  String faxPagesOther(String count) {
    return '$count 页';
  }

  @override
  String get faxPagesStrip => '页面';

  @override
  String get faxPhotos => '照片';

  @override
  String get faxPreview => '收件人收到的页面';

  @override
  String get faxPreviewEmpty => '添加文档或封面页即可查看页面。';

  @override
  String get faxPreviewLoading => '正在准备页面';

  @override
  String get faxPreviewTo => '输入传真号码或姓名开始。';

  @override
  String get faxPrint => '打印';

  @override
  String get faxPrintAgain => '重新打印';

  @override
  String faxPrintCancelled(String printer) {
    return '未打印：$printer 已被移除。';
  }

  @override
  String get faxPrintElsewhere => '用其他打印机打印';

  @override
  String get faxPrintElsewhereNone => '没有其他可用的打印机。';

  @override
  String faxPrintFailed(String printer) {
    return '未在 $printer 上打印。';
  }

  @override
  String faxPrintPrinted(String printer) {
    return '已在 $printer 上打印。';
  }

  @override
  String faxPrintPrinting(String printer) {
    return '正在 $printer 上打印。';
  }

  @override
  String faxPrintUnsure(String printer) {
    return '可能已在 $printer 上打印。重新打印前请先去查看。';
  }

  @override
  String faxPrintWaiting(String printer) {
    return '正在等待 $printer。';
  }

  @override
  String get faxPrintoutsDiscard => '丢弃';

  @override
  String get faxPrintoutsDiscardMessage => '它们将从这台电脑中删除。要发送，请重新打印。';

  @override
  String get faxPrintoutsDiscardTitleOne => '丢弃等待中的打印件？';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return '丢弃 $count 份等待中的打印件？';
  }

  @override
  String get faxPrintoutsJoin => '将页面加入此传真';

  @override
  String faxPrintoutsMoreOne(String count) {
    return '还有 $count 份打印件等待中';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return '还有 $count 份打印件等待中';
  }

  @override
  String get faxPrintoutsOpen => '打开';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count 份打印件自 $time 起等待中';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count 份打印件自 $time 起等待中';
  }

  @override
  String get faxProgressConnected => '已连接';

  @override
  String get faxProgressDialling => '正在拨号';

  @override
  String faxProgressFailed(String reason) {
    return '未发送。$reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return '未收到。$reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return '正在接收第 $page 页，$speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason，将于 $time 重试（第 $attempt 次，共 $attempts 次）';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return '正在发送第 $page 页，共 $pages 页，$speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return '正在发送第 $page 页，共 $pages 页';
  }

  @override
  String get faxProgressWaiting => '等待发送';

  @override
  String get faxReasonBusy => '占线';

  @override
  String get faxReasonCallLimit => '已达呼叫限制';

  @override
  String get faxReasonFailed => '失败';

  @override
  String get faxReasonFaxFailed => '传真机之间无法通信';

  @override
  String get faxReasonHungUp => '对方已挂断';

  @override
  String get faxReasonNoAnswer => '无人接听';

  @override
  String get faxReasonTimeout => '耗时太长';

  @override
  String get faxReasonTrunksFailed => '没有空闲线路';

  @override
  String get faxReasonUnavailable => '无法接通';

  @override
  String get faxReceived => '已收到';

  @override
  String get faxRefuseCorrupt => '有文件无法读取。请打开它，另存为 PDF 后重新添加。';

  @override
  String get faxRefuseFailed => '无法准备传真。请稍后再试。';

  @override
  String get faxRefuseNoExtension => '发送传真需要分机。请向管理员申请。';

  @override
  String get faxRefuseNumber => '这不是传真号码。请检查后重新输入。';

  @override
  String get faxRefusePdf => '此服务器无法读取 PDF。请以图片添加页面，或请管理员安装 poppler-utils。';

  @override
  String faxRefuseTooLarge(String size) {
    return '文件超过 $size。请去掉一些，或用较低分辨率扫描。';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return '一份传真最多 $pages 页。请去掉一些页面或分两份发送。';
  }

  @override
  String get faxRefuseUnsupported => '此文件既不是 PDF 也不是图片。请另存为 PDF 后重新添加。';

  @override
  String get faxRetried => '传真正在重新发送。';

  @override
  String get faxScan => '扫描';

  @override
  String get faxScanAgain => '重拍';

  @override
  String get faxScanCrop => '把四个角拖到页面边缘。';

  @override
  String faxScanName(String page) {
    return '扫描 $page';
  }

  @override
  String get faxScanUse => '使用此页';

  @override
  String get faxSearch => '搜索传真';

  @override
  String get faxSearchPlaceholder => '姓名、号码或主题';

  @override
  String get faxSend => '发送传真';

  @override
  String get faxSendAgain => '重新发送';

  @override
  String get faxSendNow => '发送';

  @override
  String faxSendPagesOne(String count) {
    return '发送 $count 页';
  }

  @override
  String faxSendPagesOther(String count) {
    return '发送 $count 页';
  }

  @override
  String get faxSent => '已发送';

  @override
  String get faxShare => '分享 PDF';

  @override
  String get faxStageDone => '完成';

  @override
  String get faxStatusCancelled => '已取消';

  @override
  String get faxStop => '停止传真';

  @override
  String get faxSwitch => '语音信箱或传真';

  @override
  String faxTabNew(String count) {
    return '语音信箱和传真，$count 条新项目';
  }

  @override
  String get faxTo => '收件人';

  @override
  String get faxToChange => '选择其他收件人';

  @override
  String get faxToPlaceholder => '传真号码或姓名';

  @override
  String get faxUnknownNumber => '未知号码';

  @override
  String get faxUnread => '未读';

  @override
  String forwardActiveAll(String number) {
    return '所有来电转到 $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return '忙线时的来电转到 $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return '无人接听的来电转到 $number';
  }

  @override
  String get forwardTurnOff => '关闭';

  @override
  String forwardingAllCallers(String when) {
    return '$when：所有来电者';
  }

  @override
  String get forwardingAllCallersShort => '所有来电者';

  @override
  String get forwardingBoxUnknown => '你无法查看的语音信箱';

  @override
  String get forwardingBusyNow => '通话中';

  @override
  String get forwardingCallerPattern => '来电者';

  @override
  String get forwardingCallerPatternHint => '号码、分机、anonymous，或开头或结尾带 * 的数字。留空表示所有来电者。';

  @override
  String forwardingCallersLine(String pattern) {
    return '来电者：$pattern';
  }

  @override
  String get forwardingChangedMeanwhile => '转接在此期间已被更改。现在显示当前状态；请再做一次你的更改。';

  @override
  String get forwardingChooseBox => '选择语音信箱';

  @override
  String get forwardingChooseExtension => '选择分机';

  @override
  String get forwardingColDays => '日期';

  @override
  String get forwardingDaysEvery => '每天';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days，$from 至 $to';
  }

  @override
  String get forwardingDaysWeekdays => '周一至周五';

  @override
  String get forwardingDaysWeekend => '周末';

  @override
  String get forwardingDid => '被叫号码';

  @override
  String get forwardingDidHint => '仅限打到此号码的来电。留空表示所有来电。';

  @override
  String forwardingDidLine(String number) {
    return '打到 $number';
  }

  @override
  String get forwardingDndNote => '免打扰不会让任何设备振铃。来电会转到下方规则指定的位置，或结束。紧急呼叫后的一小时内，外线来电仍会响铃，因为可能是应急部门回拨。';

  @override
  String get forwardingDuration => '持续多久';

  @override
  String get forwardingDurationHint => '之后状态会恢复为之前的状态。';

  @override
  String get forwardingDurationNone => '直到我更改';

  @override
  String get forwardingExceptionAdd => '添加例外';

  @override
  String get forwardingExceptionAddTitle => '添加例外';

  @override
  String get forwardingExceptionDelete => '删除';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return '删除例外 $name？其来电将重新按状态规则处理。';
  }

  @override
  String get forwardingExceptionDeleteTitle => '删除例外';

  @override
  String get forwardingExceptionDeleted => '已删除例外。';

  @override
  String get forwardingExceptionDestination => '来电去向';

  @override
  String get forwardingExceptionEdit => '编辑';

  @override
  String get forwardingExceptionEditTitle => '编辑例外';

  @override
  String get forwardingExceptionName => '名称';

  @override
  String get forwardingExceptionNameHint => '便于再次找到，例如汉堡办公室。';

  @override
  String get forwardingExceptionSave => '保存例外';

  @override
  String get forwardingExceptionSaved => '已保存例外。';

  @override
  String get forwardingExceptionUnnamed => '未命名';

  @override
  String get forwardingExceptionsEmpty => '没有例外。所有来电都按状态规则处理。';

  @override
  String get forwardingExceptionsNote => '例外按此顺序先于状态规则生效。第一个与来电者、号码和时间相符的例外接收来电。';

  @override
  String get forwardingExceptionsTitle => '例外';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when：外部来电者';
  }

  @override
  String get forwardingFollowHours => '随营业时间更改状态';

  @override
  String get forwardingFollowHoursHint => '手动设置的状态会保持到营业时间下次变化为止。';

  @override
  String get forwardingFrom => '从';

  @override
  String get forwardingHoursInvalid => '请填写两个时间或都不填，且两个时间不同。';

  @override
  String get forwardingHoursNote => '不选日期表示每天，不填时间表示全天。时间按部门所在时区计算。';

  @override
  String get forwardingHoursTitle => '日期和时间';

  @override
  String get forwardingIgnoreRingGroups => '振铃组来电时不呼叫我';

  @override
  String forwardingInternalCallers(String when) {
    return '$when：本电话系统的来电者';
  }

  @override
  String get forwardingLoadFailed => '无法加载。';

  @override
  String get forwardingMessage => '消息';

  @override
  String get forwardingMessageHint => '其他人会在你的状态旁看到它，例如下午 2 点回来。';

  @override
  String get forwardingMobileConfirm => '在手机上按 1 接听来电';

  @override
  String get forwardingMobileConfirmHint => '手机会听到提示音，按 1 接听。如果是手机的语音信箱接听，来电算作未接。';

  @override
  String get forwardingMobileNumber => '手机号码';

  @override
  String get forwardingMobileNumberHint => '我的手机拨打的号码。来电会像你自己拨出的电话一样外呼，并受你的呼叫限制约束。';

  @override
  String get forwardingMobileTitle => '我的手机';

  @override
  String get forwardingMultipleCalls => '通话中也接受其他来电';

  @override
  String get forwardingMultipleCallsHint => '关闭：通话时，新来电按忙线规则处理。';

  @override
  String get forwardingNameCustom1 => '第一个自定义状态的名称';

  @override
  String get forwardingNameCustom2 => '第二个自定义状态的名称';

  @override
  String get forwardingNamesNote => '你为两个自定义状态起的名称。留空则使用电话系统的名称。';

  @override
  String get forwardingNamesTitle => '状态名称';

  @override
  String get forwardingNoExtension => '你的账户没有分机，因此没有状态和转接。请向管理员申请一个分机。';

  @override
  String get forwardingOfficeHoursTitle => '营业时间';

  @override
  String get forwardingPickPlace => '选择目的地';

  @override
  String get forwardingPush => '向应用推送来电通知';

  @override
  String get forwardingQueues => '队列';

  @override
  String get forwardingQueuesHint => '此状态如何处理你的队列登录。登出会让你离开队列，并在你选择不登出的状态时重新登录。';

  @override
  String get forwardingQueuesKeep => '保持不变';

  @override
  String get forwardingQueuesLogIn => '登录我的队列';

  @override
  String get forwardingQueuesLogOut => '退出我的队列';

  @override
  String get forwardingRebound => '那边无人接听时，在此再次响铃';

  @override
  String get forwardingRingDevices => '让我的设备振铃';

  @override
  String get forwardingRingDevicesHint => '关闭后，每个来电会立即按无人接听规则处理。';

  @override
  String get forwardingRingMobile => '同时让我的手机振铃';

  @override
  String get forwardingRingMobileHint => '需要在下方填写手机号码。';

  @override
  String get forwardingRingSeconds => '振铃时间（秒）';

  @override
  String get forwardingRingSecondsHint => '设备振铃多久后来电算作未接。0 表示使用分机的振铃时间。';

  @override
  String get forwardingRingSecondsInvalid => '振铃时间为 0 或 5 到 600 秒。';

  @override
  String get forwardingRulesNote => '选择一种状态，然后设置其来电的去向。本电话系统的来电者和外部来电者可以转到不同位置。';

  @override
  String get forwardingRulesTitle => '按状态转接';

  @override
  String get forwardingSameForAll => '对所有来电者相同';

  @override
  String get forwardingSave => '保存转接';

  @override
  String get forwardingSaveFailed => '无法保存转接。';

  @override
  String get forwardingSaved => '已保存转接。';

  @override
  String get forwardingSendTo => '来电转到';

  @override
  String get forwardingSkipHolidays => '节假日除外';

  @override
  String get forwardingStatusCustom1 => '午休';

  @override
  String get forwardingStatusCustom2 => '出差';

  @override
  String get forwardingTargetBusy => '忙音';

  @override
  String get forwardingTargetCallFlow => '呼叫流程';

  @override
  String get forwardingTargetExtension => '其他分机';

  @override
  String get forwardingTargetExternal => '外部号码';

  @override
  String get forwardingTargetFax => '传真箱';

  @override
  String forwardingTargetIncomplete(String status) {
    return '$status 的某条规则缺少分机或号码。';
  }

  @override
  String get forwardingTargetMenu => '菜单';

  @override
  String get forwardingTargetMissing => '请选择分机或输入号码。';

  @override
  String get forwardingTargetMyMobile => '我的手机';

  @override
  String get forwardingTargetNone => '不转接，结束通话';

  @override
  String get forwardingTargetQueue => '队列';

  @override
  String get forwardingTargetRingGroup => '振铃组';

  @override
  String get forwardingTargetUnknown => '你无权查看的目的地';

  @override
  String get forwardingTargetVoicemail => '语音信箱';

  @override
  String get forwardingTo => '至';

  @override
  String forwardingUntilLine(String at, String status) {
    return '截至 $at，之后为 $status';
  }

  @override
  String get forwardingWhenBreak => '休息期间';

  @override
  String get forwardingWhenBusy => '忙线时';

  @override
  String get forwardingWhenBusyHint => '当你不再接听来电或拒接一个来电时。';

  @override
  String get forwardingWhenClosed => '营业时间外';

  @override
  String get forwardingWhenHoliday => '节假日';

  @override
  String get forwardingWhenNoAnswer => '无人接听时';

  @override
  String get forwardingWhenNoAnswerHint => '振铃时间结束后，或在没有设备振铃时立即。';

  @override
  String get forwardingWhenOpen => '营业时间内';

  @override
  String get forwardingWhenTimes => '按日期和时间';

  @override
  String get forwardingWhenUnregistered => '没有设备在线时';

  @override
  String get forwardingWhenUnregisteredHint => '当你的电话、应用和网页电话都没有登录时。';

  @override
  String get hold => '保持';

  @override
  String get keypad => '拨号键盘';

  @override
  String get knockAdmit => '准许进入';

  @override
  String knockCount(String count) {
    return '等候中：$count';
  }

  @override
  String get knockDeny => '拒绝';

  @override
  String get knockFailed => '没有成功。请重试。';

  @override
  String get knockJoin => '加入';

  @override
  String knockMore(String count) {
    return '还有 $count 人在等候';
  }

  @override
  String get knockNone => '现在没有人在等待';

  @override
  String get knockNotice => '有人在等候您的会议';

  @override
  String get knockPersonal => '个人会议室';

  @override
  String get knockTitle => '等候您会议的人';

  @override
  String get microphone => '麦克风';

  @override
  String get mute => '静音';

  @override
  String get password => '密码';

  @override
  String get phoneDeviceDisabled => '此设备的通话功能已关闭。请让管理员将其开启。';

  @override
  String get phoneDeviceRemoved => '此设备已被移除。重新连接后即可在此拨打和接听电话。';

  @override
  String get phoneNoCalls => '此设备目前无法通话。';

  @override
  String get phoneReplaced => '电话已在此应用的另一个副本中打开。';

  @override
  String get phoneServerRefused => '服务器未接受此设备。';

  @override
  String get phoneSetupCopy => '复制链接';

  @override
  String get phoneSetupExpired => '设置链接已失效。';

  @override
  String get phoneSetupHide => '隐藏';

  @override
  String get phoneSetupLink => '手机应用设置链接';

  @override
  String get phoneSetupQr => '手机应用设置二维码';

  @override
  String get phoneSetupReplace => '替换';

  @override
  String get phoneSetupScan => '在 NeoPBX 应用中扫描此二维码。链接只能使用一次，五分钟后失效。';

  @override
  String get phoneSetupShow => '显示二维码';

  @override
  String get phoneSetupTitle => '设置手机应用';

  @override
  String get phoneSignInUnreadable => '应用无法读取已保存的登录信息。请解锁密钥环，或重新登录。';

  @override
  String get pushCheckBattery => 'NeoPBX 在后台时，省电功能可能让来电不响铃。';

  @override
  String get pushCheckDoNotDisturb => '勿扰模式拦住了来电。允许所有人的来电才能听到响铃。';

  @override
  String get pushCheckFullScreen => '手机锁定时，来电无法全屏显示。';

  @override
  String get pushCheckMicrophone => 'NeoPBX 的麦克风已关闭，对方听不到你的声音。';

  @override
  String get pushCheckNotifications => 'NeoPBX 的通知已关闭。应用关闭时可能不会显示来电。';

  @override
  String get pushChecksOk => '此手机上没有阻止来电响铃的设置。';

  @override
  String get pushChecksText => '检查 NeoPBX 关闭时来电能否到达此手机。';

  @override
  String get pushChecksTitle => '应用关闭时的来电';

  @override
  String get pushEndedOffline => '此手机离线时通话已结束。';

  @override
  String get pushNewFax => '新传真';

  @override
  String get pushNewVoicemail => '新语音留言';

  @override
  String get pushOnlyWhileOpen => '此版本没有推送服务，因此只有在 NeoPBX 打开时才能接到来电。';

  @override
  String get pushProvisionalCaller => 'NeoPBX 来电';

  @override
  String get pushTestButton => '向此手机发送测试来电';

  @override
  String get pushTestCallName => 'NeoPBX 测试来电';

  @override
  String get pushTestLost => '测试来电已从电话系统发出，但没有到达此手机。请检查上面的各项。';

  @override
  String get pushTestRang => '测试来电已在此手机上响起。';

  @override
  String get pushTestRefused => '推送服务拒绝了测试来电。请让管理员检查推送中继。';

  @override
  String get pushTestSent => '现在关闭应用或锁定手机。测试来电将在 10 秒后响起。';

  @override
  String get pushTestUnknown => '电话系统无法说明测试来电的结果。';

  @override
  String get pushTestWaiting => '测试来电正在路上。';

  @override
  String get queuesActionFailed => '操作未成功，请重试。';

  @override
  String get queuesEndBreak => '结束休息';

  @override
  String get queuesLogInAll => '全部登录';

  @override
  String get queuesLogOutAll => '全部登出';

  @override
  String get queuesLoggedIn => '已登录';

  @override
  String queuesLoggedInTo(String name) {
    return '已登录 $name';
  }

  @override
  String get queuesMineFailed => '无法加载你的队列。';

  @override
  String get queuesOnBreakSince => '休息开始于';

  @override
  String get queuesStateAvailable => '空闲';

  @override
  String get queuesStateBusy => '通话中';

  @override
  String get queuesStateLoggedOut => '已登出';

  @override
  String get queuesStateOnBreak => '休息中';

  @override
  String get queuesStateRinging => '振铃中';

  @override
  String get queuesStateWrapUp => '话后处理';

  @override
  String get queuesTakeBreak => '休息一下';

  @override
  String get queuesTitle => '我的队列';

  @override
  String get readOnlyPage => '您可以查看此页面，但无法更改。';

  @override
  String get recentAddContact => '添加到联系人';

  @override
  String get recentAll => '全部';

  @override
  String get recentCallBack => '回拨';

  @override
  String get recentContactsDenied => '请在手机设置中允许访问联系人以保存此号码。';

  @override
  String get recentCopyNumber => '复制号码';

  @override
  String get recentDetailFailed => '无法加载通话详情。';

  @override
  String get recentEarpiece => '听筒';

  @override
  String get recentElsewhere => '由他人接听';

  @override
  String get recentEmptyIncoming => '没有来电。';

  @override
  String get recentEmptyMissed => '没有未接来电。';

  @override
  String get recentEmptyOutgoing => '没有去电。';

  @override
  String get recentEmptyText => '你在任何设备上拨打和接听的电话都会显示在这里。';

  @override
  String get recentEmptyTitle => '还没有通话';

  @override
  String get recentFactCall => '通话';

  @override
  String get recentFactDevice => '设备';

  @override
  String get recentFactLength => '时长';

  @override
  String get recentFactLine => '线路';

  @override
  String get recentFactQuality => '质量';

  @override
  String get recentFactQueue => '队列';

  @override
  String get recentFactWhen => '时间';

  @override
  String get recentHelpLine => '求助热线';

  @override
  String get recentHiddenNumber => '隐藏号码';

  @override
  String get recentIncoming => '来电';

  @override
  String get recentLoadFailed => '无法加载通话。';

  @override
  String get recentLoadMore => '加载更多';

  @override
  String get recentMissed => '未接';

  @override
  String get recentMissedAsFax => '未接来电，听起来像传真机';

  @override
  String get recentNoExtension => '你的账号还没有分机号。';

  @override
  String get recentOpenDialPad => '打开拨号盘';

  @override
  String get recentOutgoing => '去电';

  @override
  String get recentPause => '暂停';

  @override
  String get recentPlay => '播放';

  @override
  String get recentPlayerFailed => '无法播放音频。';

  @override
  String get recentPosition => '位置';

  @override
  String get recentRecordingForbidden => '你无法在此服务器上收听录音。';

  @override
  String get recentRecordingProcessing => '正在准备录音。';

  @override
  String get recentRecordingTitle => '录音';

  @override
  String get recentSavedContact => '已保存到联系人';

  @override
  String recentSpeakerChannel(String channel) {
    return '说话人 $channel';
  }

  @override
  String get recentSummaryTitle => '摘要';

  @override
  String get recentTranscribe => '转写';

  @override
  String get recentTranscriptLoadFailed => '无法加载转写。';

  @override
  String get recentTranscriptNone => '没有转写。';

  @override
  String get recentTranscriptPending => '正在生成转写。';

  @override
  String get recentTranscriptSilent => '没有人说话。';

  @override
  String get recentTranscriptTitle => '转写';

  @override
  String get record => '录音';

  @override
  String get recordingsActionFailed => '操作未成功，请重试。';

  @override
  String recordingsBetween(String from, String to) {
    return '$from 到 $to';
  }

  @override
  String get recordingsDelete => '删除';

  @override
  String get recordingsDeleteConfirm => '录音将从服务器和归档中删除，无法撤销。';

  @override
  String get recordingsDeleteTitle => '删除这条录音？';

  @override
  String get recordingsEmpty => '还没有录音的通话。';

  @override
  String get recordingsLoadFailed => '无法加载录音。';

  @override
  String recordingsMissingAll(String party) {
    return '$party：未录音';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party：$from 之后未录音';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party：从 $from 到 $to 未录音';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party：$to 之前未录音';
  }

  @override
  String get recordingsNotPlayable => '这条录音没有可播放的文件。';

  @override
  String get recordingsTitle => '录音';

  @override
  String get recoveryCode => '恢复码';

  @override
  String get refresh => '刷新';

  @override
  String get retry => '重试';

  @override
  String get save => '保存';

  @override
  String get sessionsAppHeading => '应用会话';

  @override
  String get sessionsBrowserHeading => '浏览器会话';

  @override
  String get sessionsBrowserWebOnly => '浏览器会话只能在网页控制台中查看和结束。';

  @override
  String get sessionsEmpty => '没有会话。';

  @override
  String get sessionsEnd => '结束';

  @override
  String get sessionsEndFailed => '无法结束会话。';

  @override
  String get sessionsEndThisPhone => '这会将此手机从此电话系统退出登录。你可以稍后重新登录。';

  @override
  String sessionsLastSeen(String time) {
    return '最后活动：$time';
  }

  @override
  String get sessionsLoadFailed => '无法加载会话。';

  @override
  String get sessionsOwnNote => '你的账户当前登录的位置。';

  @override
  String get sessionsSignOutEverywhere => '在所有地方注销…';

  @override
  String get sessionsSignOutEverywhereConfirm => '你账户的每个会话都会结束，包括当前会话。之后你需要重新登录。';

  @override
  String sessionsStartedAt(String date) {
    return '$date 登录';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return '$date 从 $ip 登录';
  }

  @override
  String get sessionsTitle => '会话';

  @override
  String get sessionsUnknownDevice => '未知浏览器';

  @override
  String get settingsAbout => '关于';

  @override
  String get settingsAllowNotifications => '允许通知';

  @override
  String get settingsAppLock => '应用锁';

  @override
  String get settingsAppLock15m => '15分钟';

  @override
  String get settingsAppLock1m => '1分钟';

  @override
  String get settingsAppLock30m => '30分钟';

  @override
  String get settingsAppLock5m => '5分钟';

  @override
  String get settingsAppLockAfter => '锁定时长';

  @override
  String get settingsAppLockHint => '使用指纹、面容或手机屏幕锁锁定打开应用，并在应用切换器中隐藏内容。来电和通知仍会显示。';

  @override
  String get settingsAppLockImmediately => '立即';

  @override
  String get settingsAppLockUnavailable => '请先在手机设置中启用指纹、面容或屏幕锁。';

  @override
  String get settingsAppLockedReason => '解锁 NeoPBX';

  @override
  String get settingsAppLockedTitle => 'NeoPBX 已锁定';

  @override
  String get settingsAppUnlock => '解锁';

  @override
  String get settingsAppearance => '外观';

  @override
  String get settingsCallWaiting => '呼叫等待';

  @override
  String get settingsCalls => '通话';

  @override
  String get settingsClose => '关闭设置';

  @override
  String get settingsDefaultRoute => '默认音频路由';

  @override
  String get settingsDeviceOffline => '离线';

  @override
  String get settingsDeviceOnline => '在线';

  @override
  String get settingsDevicesEmpty => '没有已注册的设备。';

  @override
  String get settingsDevicesHeading => '已注册的设备';

  @override
  String get settingsDevicesNoPermission => '只有管理员可以查看此电话系统上的设备。';

  @override
  String get settingsDiagnostics => '保存诊断信息';

  @override
  String get settingsDiagnosticsFailed => '无法保存诊断文件。';

  @override
  String get settingsDiagnosticsHint => '生成不包含令牌、电话号码或姓名的文件。';

  @override
  String settingsDiagnosticsSaved(String path) {
    return '诊断信息已保存到 $path。';
  }

  @override
  String get settingsDiagnosticsSend => '如果通话出了问题，请在通话后立即保存，并将文件发送给管理你们电话系统的人。';

  @override
  String get settingsForwarding => '呼叫转移';

  @override
  String get settingsForwardingTitle => '状态与转移';

  @override
  String get settingsGallery => '组件库';

  @override
  String get settingsInputLevel => '输入音量';

  @override
  String get settingsLanguage => '语言';

  @override
  String get settingsLicences => '许可证';

  @override
  String get settingsLicencesNotices => '第三方声明';

  @override
  String get settingsLicencesPackages => '软件包';

  @override
  String get settingsMoveDown => '下移';

  @override
  String get settingsMoveUp => '上移';

  @override
  String get settingsNoiseDefault => '默认开启降噪';

  @override
  String get settingsNotifications => '通知';

  @override
  String get settingsNotifyCalls => '来电';

  @override
  String get settingsNotifyFax => '传真';

  @override
  String get settingsNotifyHidePreview => '隐藏发送者和消息正文';

  @override
  String get settingsNotifyHidePreviewHint => '仅显示 NeoPBX 和新消息，不提供快捷回复。';

  @override
  String get settingsNotifyMeetings => '会议';

  @override
  String get settingsNotifyMessages => '消息';

  @override
  String get settingsNotifyMissed => '未接来电';

  @override
  String get settingsNotifyOngoing => '进行中的通话';

  @override
  String get settingsNotifyPermissionOff => '手机设置中的通知已关闭。';

  @override
  String get settingsNotifyVoicemail => '语音信箱';

  @override
  String get settingsOpenPhoneSettings => '打开手机设置';

  @override
  String get settingsPermissionDefault => '尚未询问';

  @override
  String get settingsPermissionDenied => '已阻止';

  @override
  String get settingsPermissionGranted => '已允许';

  @override
  String get settingsPhoneCallList => '在手机通话记录中显示通话';

  @override
  String get settingsPhoneSystemActive => '拨号盘从此系统呼出';

  @override
  String get settingsPhoneSystemName => '此手机上的名称';

  @override
  String get settingsPhoneSystemRename => '重命名';

  @override
  String get settingsPhoneSystemRenameTitle => '重命名电话系统';

  @override
  String get settingsPlayTone => '播放铃声';

  @override
  String get settingsRemove => '从此手机移除';

  @override
  String get settingsRemoveEmergency => '紧急电话正在通话中。请先挂断。';

  @override
  String get settingsRemoveText => '应用会退出并忘记此电话系统。你以后可以再次添加。';

  @override
  String settingsRemoveTitle(String name) {
    return '移除 $name？';
  }

  @override
  String get settingsRingTone => '铃声';

  @override
  String get settingsRingToneSystem => '手机默认';

  @override
  String get settingsRouteBluetooth => '蓝牙或耳机';

  @override
  String get settingsRouteEarpiece => '听筒';

  @override
  String get settingsRouteSpeaker => '扬声器';

  @override
  String get settingsRunSetup => '重新运行初始设置';

  @override
  String get settingsSameAsPhone => '与手机相同';

  @override
  String get settingsSecurity => '安全';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name：服务器 $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name：版本不可用';
  }

  @override
  String get settingsSessionsAndDevices => '会话和设备';

  @override
  String get settingsSessionsThisPhone => '此手机';

  @override
  String get settingsSignInAgain => '重新登录';

  @override
  String get settingsSignOutAfterCall => '通话结束后将退出登录。';

  @override
  String get settingsSignOutNotDeleted => '已退出登录。暂时无法从此设备删除已保存的登录信息。NeoPBX 会再次尝试。';

  @override
  String get settingsSignOutPhone => '从此手机退出登录';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return '在重新登录之前，此手机将不再接收来自 $name 的来电。';
  }

  @override
  String get settingsSmartPaste => '智能粘贴';

  @override
  String get settingsSmartPasteHint => '剪贴板中有电话号码时，提供拨打或粘贴选项。';

  @override
  String get settingsStaySignedIn => '保持登录';

  @override
  String get settingsStopTest => '停止';

  @override
  String get settingsTestMic => '测试麦克风';

  @override
  String get settingsTestSpeaker => '播放测试音';

  @override
  String get settingsTitle => '设置';

  @override
  String get settingsToneBright => '明亮';

  @override
  String get settingsToneChord => '和弦';

  @override
  String get settingsToneClassic => '经典';

  @override
  String get settingsToneSoft => '柔和';

  @override
  String settingsVersion(String version) {
    return '版本 $version';
  }

  @override
  String get settingsVibration => '振动';

  @override
  String get setupAudioText => '说点什么。麦克风收到声音时，音量条会移动。';

  @override
  String get setupAudioTitle => '测试音频';

  @override
  String get setupMicAllow => '允许使用麦克风';

  @override
  String get setupMicAllowed => '已允许使用麦克风。';

  @override
  String get setupMicText => 'NeoPBX 需要麦克风才能拨打和接听电话。仅在通话期间传输音频。';

  @override
  String get setupNotificationsAllowed => '已允许通知。';

  @override
  String get setupNotificationsText => 'NeoPBX 使用通知提醒你接听来电、查看消息和语音信箱。';

  @override
  String get setupPlayTestSound => '播放测试音';

  @override
  String get setupSkip => '跳过';

  @override
  String get setupStart => '开始';

  @override
  String setupStep(String current, String total) {
    return '第 $current 步，共 $total 步';
  }

  @override
  String get setupSystemText => '拨号盘的通话将通过此电话系统呼出。你可以稍后在设置中添加其他系统。';

  @override
  String get setupSystemTitle => '选择你的电话系统';

  @override
  String get signIn => '登录';

  @override
  String get signInAddressNotAllowed => '无法从您当前的地址访问此电话系统。';

  @override
  String get signInCode => '验证码';

  @override
  String get signInCodeText => '打开你的身份验证应用，输入它为此电话系统显示的六位数字。';

  @override
  String get signInCodeTitle => '输入验证码';

  @override
  String get signInEnrolAccountNote => '继续前请确认你信任此电话系统。此手机将登录到创建该代码的账号。';

  @override
  String get signInEnrolCameraDenied => '请在手机设置中允许访问相机以扫描二维码，或改用导入设置文件。';

  @override
  String get signInEnrolCameraUnavailable => '此设备没有可用相机。请改用导入设置文件。';

  @override
  String get signInEnrolConfirm => '登录到此电话系统';

  @override
  String get signInEnrolExpired => '此设置代码已过期或已使用。请在网页控制台中重新生成后再试。';

  @override
  String get signInEnrolInvalid => '该设置代码或文件无效。';

  @override
  String signInEnrolReplaceNote(String account) {
    return '此手机上已有此电话系统的 $account。继续将替换该登录。';
  }

  @override
  String signInEnrolServer(String host) {
    return '电话系统：$host';
  }

  @override
  String get signInEnrolTitle => '确认设置';

  @override
  String get signInErrorUnknown => '出了点问题。请重试。';

  @override
  String get signInImportFile => '导入设置文件';

  @override
  String signInInviteAccount(String name, String username) {
    return '账户：$name（$username）';
  }

  @override
  String get signInInviteInvalid => '此代码无效。请向给你代码的人索取新代码。';

  @override
  String get signInInviteNeedsBrowser => '此电话系统需要第二重验证，而此应用无法设置。请在浏览器中打开链接设置密码，然后在这里登录。';

  @override
  String get signInInviteNote => '只有在这是你本人且你信任此电话系统时才继续。接下来你将选择登录方式。';

  @override
  String get signInInviteTitle => '你的邀请';

  @override
  String get signInMustEnrol => '你的电话系统要求先设置第二因素。请在网页控制台中设置，然后在这里登录。';

  @override
  String get signInNoKeyring => '这台电脑没有可安全保存登录信息的密钥环。请设置 GNOME Keyring 或 KWallet 后重试。';

  @override
  String get signInNoMethods => '此电话系统未提供适用于此应用的登录方式。';

  @override
  String get signInOtherAddress => '使用其他地址';

  @override
  String get signInPasskey => '用通行密钥登录';

  @override
  String get signInPasskeyFailed => '用通行密钥登录未成功。';

  @override
  String get signInPasskeyNone => '此手机上未找到此电话系统的通行密钥。';

  @override
  String signInPresetServer(String host) {
    return '管理员已设置此服务器：$host';
  }

  @override
  String signInProvider(String name) {
    return '使用 $name 登录';
  }

  @override
  String signInProviderFailed(String name) {
    return '通过 $name 的登录没有完成。';
  }

  @override
  String signInProviderUnsupported(String name) {
    return '此电话系统暂时无法通过 $name 让应用登录。请使用密码登录，或询问你的管理员。';
  }

  @override
  String get signInRecoverySaved => '我已保存';

  @override
  String get signInRecoveryText => '如果丢失此手机，每个代码可让你登录一次。请妥善保管。它们只在此刻显示。';

  @override
  String get signInRecoveryTitle => '保存恢复码';

  @override
  String get signInScanQr => '扫描二维码';

  @override
  String get signInSessionAfterCall => '你的会话已结束。请在此通话结束后重新登录。';

  @override
  String get signInSessionEnded => '你的会话已在服务器上结束，因此需要重新登录。';

  @override
  String get signInSessionMigrated => '应用已更新登录方式，因此需要重新登录。';

  @override
  String get signInSessionNotSaved => '无法在此设备上保存新的登录。请解锁设备或其钥匙串，检查存储空间，然后重新登录。';

  @override
  String get signInSessionReused => '此登录的旧副本被使用了，为安全起见已将其结束。请重新登录，并在会话中检查是否有你不认识的设备。';

  @override
  String get signInSessionUnknown => '此电话系统已不再识别此登录。请重新登录。';

  @override
  String get signInSetupNewPassword => '新密码';

  @override
  String get signInSetupPasskey => '在此手机上使用通行密钥';

  @override
  String get signInSetupPasswordMismatch => '两次输入的密码不一致。';

  @override
  String get signInSetupRepeatPassword => '再次输入密码';

  @override
  String get signInSetupSavePassword => '保存密码';

  @override
  String get signInSetupText => '从现在起你用它登录。其他人都不会知道，包括管理员。';

  @override
  String get signInSetupTitle => '选择登录方式';

  @override
  String signInTitle(String name) {
    return '登录到 $name';
  }

  @override
  String get signInUseAppCode => '使用应用中的验证码';

  @override
  String get signInUseRecovery => '使用恢复码';

  @override
  String get signOut => '退出登录';

  @override
  String get speaker => '扬声器';

  @override
  String get speechMakeTranscript => '转写';

  @override
  String get speechMakeTranscriptAgain => '重新转写';

  @override
  String get speechSummaryPending => '正在撰写摘要。';

  @override
  String get speechSummaryTitle => '摘要';

  @override
  String speechTranscriptFailed(String reason) {
    return '没有转写：$reason';
  }

  @override
  String get speechTranscriptPending => '正在生成转写。';

  @override
  String get speechTranscriptSilent => '没有人说话。';

  @override
  String get speechTranscriptTitle => '转写';

  @override
  String get statusActive => '启用';

  @override
  String get statusAvailable => '空闲可接';

  @override
  String get statusAvailableDetail => '来电会在你的所有设备上响铃';

  @override
  String get statusAway => '离开';

  @override
  String get statusAwayDetail => '来电仍会响铃，团队会看到你不在';

  @override
  String statusChange(String status) {
    return '你的状态：$status。更改状态';
  }

  @override
  String get statusClear => '清除状态';

  @override
  String get statusCustomTime => '选择时间';

  @override
  String get statusDnd => '免打扰';

  @override
  String get statusDndDetail => '来电转到语音信箱';

  @override
  String get statusDuration1h => '1小时';

  @override
  String get statusDuration2h => '2小时';

  @override
  String get statusDuration30m => '30分钟';

  @override
  String get statusDuration4h => '4小时';

  @override
  String get statusDuration8h => '8小时';

  @override
  String get statusNoRingDetail => '来电不会在你的设备上响铃';

  @override
  String get statusRevertTo => '之后恢复为';

  @override
  String get statusSave => '保存';

  @override
  String get statusTitle => '你的状态';

  @override
  String statusUntilShort(String time) {
    return '至 $time';
  }

  @override
  String get stayChannel => '连接';

  @override
  String get stayConnecting => '正在连接';

  @override
  String stayMissed(String time) {
    return 'NeoPBX 曾被停止。自 $time 起来电没有响铃。';
  }

  @override
  String get stayOffline => '目前来电不会响铃';

  @override
  String get stayOpenAgain => '打开 NeoPBX 以重新连接。';

  @override
  String get stayReady => '可以接听来电';

  @override
  String get staySetting => '为来电保持连接';

  @override
  String get staySettingText => '此应用没有推送服务，因此会保持连接，关闭时也能响铃。这会消耗电量。';

  @override
  String staySystemsAway(String names) {
    return '未连接到 $names';
  }

  @override
  String get stepUpCode => '应用中的验证码';

  @override
  String get stepUpCodeHint => '或你的某个恢复码。';

  @override
  String get stepUpCodeRequired => '输入验证码。';

  @override
  String get stepUpConfirm => '确认';

  @override
  String get stepUpFailed => '密码或验证码错误。';

  @override
  String get stepUpMessage => '此更改需要再次输入你的密码。';

  @override
  String get stepUpPasskey => '使用通行密钥';

  @override
  String get stepUpPasskeyFailed => '未成功。没有 PIN 的安全密钥还需要你的密码。';

  @override
  String get stepUpPassword => '你的密码';

  @override
  String get stepUpPasswordRequired => '输入你的密码。';

  @override
  String stepUpProvider(String name) {
    return '请在 $name 确认是你本人。这会在浏览器中打开，之后你会回到应用。';
  }

  @override
  String get stepUpProviderContinue => '继续';

  @override
  String stepUpProviderNoBrowser(String name) {
    return '此设备上没有浏览器能打开 $name。请安装或启用浏览器后重试。';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name 已确认是你本人，但没有说明你何时登录，因此 NeoPBX 无法接受。需要管理员让 $name 发送登录时间。';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name 没有要求你重新登录，因此无法确认是你本人。请退出 $name，再在那里重新登录，然后再试一次。';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return '你在 $name 以其他人的身份登录。请在那里用你自己的账号登录，然后再试一次。';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name 没有确认是你本人。那里的登录已被取消或拒绝。';
  }

  @override
  String get stepUpProviderSignedOut => '在此期间你已被退出登录。请重新登录，再进行一次更改。';

  @override
  String get stepUpProviderTooLate => '确认花了太长时间。请再试一次。';

  @override
  String stepUpProviderUnavailable(String name) {
    return '目前无法连接到 $name。请稍后再试。';
  }

  @override
  String get stepUpTitle => '确认是你本人';

  @override
  String get stop => '停止';

  @override
  String get systemsAdd => '添加电话系统';

  @override
  String systemsDetail(String name, String number) {
    return '$name，分机 $number';
  }

  @override
  String get systemsHeading => '电话系统';

  @override
  String get systemsSignedOut => '已退出';

  @override
  String get systemsTitle => '电话系统';

  @override
  String get tabsChat => '聊天';

  @override
  String get tabsContacts => '联系人';

  @override
  String get tabsFax => '传真';

  @override
  String get tabsRecent => '最近';

  @override
  String tabsRecentCount(String count) {
    return '最近 ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return '最近，$count 个未接来电';
  }

  @override
  String get tabsTeam => '团队';

  @override
  String get tabsVoicemail => '语音信箱';

  @override
  String get teamAllDepartments => '所有部门';

  @override
  String get teamChatAction => '聊天';

  @override
  String get teamDepartment => '部门';

  @override
  String get teamEmptyText => '你的同事及其状态会显示在这里。';

  @override
  String get teamEmptyTitle => '没有可显示的同事';

  @override
  String get teamEveryone => '所有人';

  @override
  String teamExtensionLine(String number) {
    return '分机 $number';
  }

  @override
  String get teamFavourite => '收藏';

  @override
  String get teamFavouriteFailed => '无法保存收藏。请重试。';

  @override
  String get teamFavourites => '收藏';

  @override
  String get teamFavouritesOnly => '仅显示收藏';

  @override
  String get teamLoadFailed => '无法加载同事。';

  @override
  String get teamNobodyMatches => '团队中没有匹配项。';

  @override
  String get teamNumbers => '号码';

  @override
  String get teamPresenceOffline => '离线';

  @override
  String get teamPresenceOnCall => '通话中';

  @override
  String get teamPresenceOnHold => '保持中';

  @override
  String get teamPresenceRinging => '响铃中';

  @override
  String get teamQueueBreak => '休息中';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state，无人等待';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state，$count 人等待';
  }

  @override
  String get teamSearch => '搜索团队';

  @override
  String get teamStatusCustom1 => '午餐';

  @override
  String get teamStatusCustom2 => '出差';

  @override
  String get teamStatusNote => '状态';

  @override
  String get themeDark => '深色';

  @override
  String get themeLight => '浅色';

  @override
  String get today => '今天';

  @override
  String get undo => '撤销';

  @override
  String get updateAllow => 'Android 会询问一次是否允许 NeoPBX 安装自己的更新。';

  @override
  String get updateAllowButton => '允许';

  @override
  String get updateBlocked => '此手机不允许更新。请询问你的管理员。';

  @override
  String get updateBusy => '通话中或传真发送中无法更新。请稍后再试。';

  @override
  String get updateByAdmin => '由你的管理员更新此应用。';

  @override
  String updateDeveloper(String version) {
    return 'Android 未接受版本 $version：Google 尚未认识其开发者。可在手机的开发者选项中允许这类应用。';
  }

  @override
  String get updateInstall => '更新';

  @override
  String get updateInstallText => 'NeoPBX 会短暂关闭。之后来电会立即再次响铃，即使你还没打开它。';

  @override
  String get updateLook => '查找更新';

  @override
  String get updateLooking => '正在查找更新…';

  @override
  String get updateNetwork => 'Android 无法检查更新。请将手机连上网络后重试。';

  @override
  String get updateNoPackage => '新版本没有适用于此设备的安装包。';

  @override
  String get updateNoSpace => '此手机空间不足，无法更新。';

  @override
  String get updateOtherApp => '安装 NeoPBX 的应用也会更新它。';

  @override
  String get updateOwnBuild => '此副本不是由 NeoPBX 制作，因此不会收到更新。';

  @override
  String updateReady(String version) {
    return '版本 $version 已就绪。';
  }

  @override
  String get updateTitle => '更新';

  @override
  String get updateUpToDate => 'NeoPBX 已是最新版本。';

  @override
  String updateWaitsWifi(String version) {
    return '版本 $version 已发布。手机连上 Wi-Fi 后便会下载。';
  }

  @override
  String get updateWifiOnly => '仅通过 Wi-Fi 下载';

  @override
  String get username => '用户名';

  @override
  String get voicemailAccessDenied => '你没有权限查看或更改此语音信箱。';

  @override
  String get voicemailActionFailed => '没有成功。请重试。';

  @override
  String get voicemailActiveGreeting => '当前问候语';

  @override
  String get voicemailAudioFailed => '无法播放录音，请重试。';

  @override
  String get voicemailAudioOutput => '音频输出';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return '音频输出：$output';
  }

  @override
  String get voicemailBluetooth => '蓝牙';

  @override
  String get voicemailBoxOff => '关闭：来电者无法留言';

  @override
  String get voicemailBoxPicker => '语音信箱';

  @override
  String get voicemailCallBack => '回拨';

  @override
  String get voicemailChatUnavailable => '无法打开与此同事的聊天。';

  @override
  String get voicemailColCaller => '来电者';

  @override
  String get voicemailColLength => '时长';

  @override
  String get voicemailColReceived => '收到时间';

  @override
  String get voicemailDelete => '删除留言';

  @override
  String get voicemailDeletedDone => '留言已删除。';

  @override
  String get voicemailDeliveryAttach => '附带录音的邮件';

  @override
  String get voicemailDeliveryAttachDelete => '附带录音的邮件，然后删除录音';

  @override
  String get voicemailDeliveryNone => '不发邮件';

  @override
  String get voicemailDeliveryNotify => '附带链接的邮件';

  @override
  String get voicemailEarpiece => '听筒';

  @override
  String get voicemailEmptyFiltered => '没有与筛选条件匹配的留言。';

  @override
  String get voicemailEmptyText => '给你的留言和你可以收听的信箱会显示在这里。';

  @override
  String get voicemailEmptyTitle => '没有留言';

  @override
  String get voicemailFilterAll => '全部';

  @override
  String get voicemailFilterHeard => '已听';

  @override
  String get voicemailFilterNew => '新留言';

  @override
  String get voicemailForward => '转发';

  @override
  String get voicemailForwardHint => '目标语音信箱收到一份副本；本信箱保留留言。';

  @override
  String get voicemailForwardPick => '选择语音信箱';

  @override
  String get voicemailForwardTitle => '转发留言';

  @override
  String voicemailForwardedDone(String box) {
    return '已将副本发送到 $box。';
  }

  @override
  String get voicemailGreetingBusy => '通话中';

  @override
  String get voicemailGreetingBusyHint => '在你进行另一通电话时播放。';

  @override
  String get voicemailGreetingByPhone => '通过电话录制';

  @override
  String get voicemailGreetingDefault => '默认提示音';

  @override
  String get voicemailGreetingDelete => '删除问候语';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return '删除问候语“$greeting”？将重新播放默认提示音。';
  }

  @override
  String get voicemailGreetingDeleteTitle => '删除此问候语？';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return '问候语“$greeting”已删除。';
  }

  @override
  String get voicemailGreetingName => '你的名字';

  @override
  String get voicemailGreetingNameHint => '在默认提示音中代替号码播报。';

  @override
  String get voicemailGreetingRecordedState => '已录制';

  @override
  String get voicemailGreetingTemporary => '临时';

  @override
  String get voicemailGreetingTemporaryHint => '开启期间代替其他问候语播放，例如休假时。';

  @override
  String get voicemailGreetingUnavailable => '无法接听';

  @override
  String get voicemailGreetingUnavailableHint => '无人接听或没有电话在线时播放。';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return '问候语“$greeting”已保存。';
  }

  @override
  String get voicemailGreetingUploadedState => '已上传';

  @override
  String get voicemailGreetingsFailed => '无法加载问候语。';

  @override
  String get voicemailGroupAdmin => '语音信箱';

  @override
  String get voicemailGroupMenu => '拨入菜单';

  @override
  String get voicemailGroupMenuDesc => '在电话上拨 *97，或从外部拨入并输入语音信箱及其 PIN。';

  @override
  String get voicemailGroupTemporary => '临时问候语';

  @override
  String get voicemailHeadphones => '耳机';

  @override
  String get voicemailLanguageDe => '德语';

  @override
  String get voicemailLanguageDefault => '与部门相同';

  @override
  String get voicemailLanguageEn => '英语';

  @override
  String get voicemailListFailed => '无法加载留言。';

  @override
  String get voicemailListen => '收听';

  @override
  String get voicemailLoadFailed => '无法加载你的语音信箱。';

  @override
  String get voicemailLoadMore => '显示更多';

  @override
  String get voicemailLockedUntil => '因 PIN 错误而锁定，直到';

  @override
  String get voicemailMailAddressInvalid => '请输入有效的邮箱地址，或将其留空。';

  @override
  String get voicemailMarkHeard => '标为已听';

  @override
  String get voicemailMarkNew => '标为新留言';

  @override
  String get voicemailMicDeniedText => 'NeoPBX 需要使用麦克风来录制问候语。请在手机设置中为 NeoPBX 开启麦克风，然后重试。';

  @override
  String voicemailNewCount(String count) {
    return '$count 条新留言';
  }

  @override
  String get voicemailNoBox => '你的账户没有分机，因此没有语音信箱。';

  @override
  String get voicemailNoForwardTargets => '没有其他可转发的语音信箱。';

  @override
  String get voicemailPause => '暂停';

  @override
  String get voicemailPinAgain => '再次输入相同的 PIN';

  @override
  String get voicemailPinChange => '更改 PIN…';

  @override
  String get voicemailPinChoose => '设置 PIN…';

  @override
  String get voicemailPinInvalid => '请输入 4 到 12 位数字。';

  @override
  String get voicemailPinMismatch => '两次输入的 PIN 不一致。';

  @override
  String get voicemailPinNew => '新 PIN';

  @override
  String get voicemailPinRules => '只能是数字，至少四位。重复数字、1234 这样的连续数字和分机号码会被拒绝。';

  @override
  String get voicemailPinSave => '保存 PIN';

  @override
  String get voicemailPinSaved => 'PIN 已保存。';

  @override
  String get voicemailPinSetHelp => '此语音信箱已设置 PIN。';

  @override
  String get voicemailPinUnsetHelp => '没有 PIN 时，语音信箱只能从它自己的电话打开。';

  @override
  String get voicemailPlay => '播放';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return '播放速度：$speed';
  }

  @override
  String get voicemailRecordAgain => '重新录制';

  @override
  String voicemailRecordGreeting(String greeting) {
    return '录制$greeting';
  }

  @override
  String get voicemailRecording => '正在录制';

  @override
  String get voicemailScrubPosition => '留言播放位置';

  @override
  String get voicemailSelectMessage => '选择一条留言以收听并阅读文字转写。';

  @override
  String get voicemailSetDelivery => '新留言邮件';

  @override
  String get voicemailSetDeliveryHelp => '发送到下面的地址，否则发送到账户地址。';

  @override
  String get voicemailSetEnabled => '来电者可以留言';

  @override
  String get voicemailSetEnabledHelp => '关闭：没人能进入语音信箱，留言指示灯保持熄灭。';

  @override
  String get voicemailSetLanguage => '提示音语言';

  @override
  String get voicemailSetLanguageHelp => '来电者和拨入菜单听到的语言。';

  @override
  String get voicemailSetLocked => '锁定';

  @override
  String get voicemailSetMailAddress => '邮件地址';

  @override
  String get voicemailSetMailAddressHelp => '留空：使用你账户的地址。';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => '在留言前播报来电者';

  @override
  String get voicemailSetPlayReceivedAt => '播报留言到达时间';

  @override
  String get voicemailSetSkipPin => '从我自己的电话访问时无需 PIN';

  @override
  String get voicemailSetSkipPinHelp => '在你的任一设备上拨 *97 会立即打开语音信箱。';

  @override
  String get voicemailSetTakeUnanswered => '接收无人接听的来电';

  @override
  String get voicemailSetTakeUnansweredHelp => '当没有转接规则接收无人接听、占线或找不到电话的来电时，来电会到这里。';

  @override
  String get voicemailSetTemporary => '播放临时问候语';

  @override
  String get voicemailSetTemporaryHelp => '来电者会听到它，而不是其他问候语。';

  @override
  String get voicemailSetTemporaryMissing => '请先录制或上传临时问候语。';

  @override
  String get voicemailSettingsChangedMeanwhile => '语音信箱设置在此期间已被更改。现在显示当前状态；请再做一次你的更改。';

  @override
  String get voicemailSettingsSaved => '语音信箱设置已保存。';

  @override
  String get voicemailStateHeard => '已听';

  @override
  String get voicemailStateNew => '新留言';

  @override
  String get voicemailTabGreetings => '问候语';

  @override
  String voicemailTabNewLabel(String count) {
    return '语音信箱，$count 条新留言';
  }

  @override
  String get voicemailTabSettings => '设置';

  @override
  String get voicemailUnknownCaller => '未知来电者';

  @override
  String get voicemailUnlock => '解除锁定';

  @override
  String get voicemailUnlocked => '锁定已解除。';

  @override
  String get yesterday => '昨天';
}

/// The translations for Chinese, as used in Taiwan (`zh_TW`).
class AppLocalizationsZhTw extends AppLocalizationsZh {
  AppLocalizationsZhTw() : super('zh_TW');

  @override
  String get addAddress => '位址';

  @override
  String get addChecking => '正在檢查位址';

  @override
  String get addErrorAppTooOld => '這個 App 版本過舊，無法連線至電話系統。請更新 App 後再試一次。';

  @override
  String get addErrorCertificate => '這個位址的憑證無效，因此 App 不會連線。';

  @override
  String get addErrorEmpty => '請先輸入位址。';

  @override
  String get addErrorHttp => 'App 只透過 https 連線。';

  @override
  String get addErrorInvalid => '這不是位址。請依 pbx.example.com 的格式輸入。';

  @override
  String get addErrorNetwork => '無法連到這個位址。請檢查位址和網路連線。';

  @override
  String get addErrorNotNeopbx => '這個位址沒有 NeoPBX 回應。';

  @override
  String get addErrorServerTooOld => '這個電話系統版本過舊，無法使用此 App。請聯絡管理員更新。';

  @override
  String get addText => '輸入你的電話系統位址。你的管理員可以告訴你。';

  @override
  String get answer => '接聽';

  @override
  String get askFirst => '先詢問';

  @override
  String get audio => '音訊';

  @override
  String get backToCall => '返回通話';

  @override
  String get barSettings => '設定';

  @override
  String barSystem(String name) {
    return '電話系統：$name。切換';
  }

  @override
  String get call => '撥打';

  @override
  String get callActionNotSent => '未能完成。無法連線到伺服器。';

  @override
  String callAddBusy(String name) {
    return '$name 忙線';
  }

  @override
  String callAddDeclined(String name) {
    return '$name 已拒絕';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name 未接聽';
  }

  @override
  String get callAddNow => '新增到通話';

  @override
  String get callAddPerson => '新增人員';

  @override
  String callAddRinging(String name) {
    return '正在響鈴 $name…';
  }

  @override
  String get callAddTitle => '在通話中新增人員';

  @override
  String callAddUnavailable(String name) {
    return '無法聯絡 $name';
  }

  @override
  String callAnd(String first, String second) {
    return '$first和$second';
  }

  @override
  String get callControls => '通話控制';

  @override
  String callDoorCamera(String name) {
    return '$name 的攝影機';
  }

  @override
  String get callDoorNotOpened => '無法開門。請重試。';

  @override
  String get callDoorOpen => '開門';

  @override
  String get callDoorOpened => '門已開啟';

  @override
  String callElsewhereOnDevice(String device) {
    return '正在你的 $device 上通話';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return '無法接手通話。通話仍在 $device 上。';
  }

  @override
  String get callElsewhereTakeHere => '在這裡接聽';

  @override
  String get callElsewhereTaking => '正在接手通話…';

  @override
  String get callEmergencyMayNotBeOut => '緊急通話可能沒有撥出。如有可能，請使用另一支電話。仍在嘗試。';

  @override
  String get callEmergencyNotPlaced => '緊急電話沒有撥出。請改用其他電話。';

  @override
  String get callEmergencyOpen => '開啟電話應用程式';

  @override
  String get callEmergencyText => '緊急號碼一律透過手機內建的撥號程式撥打，不會透過 NeoPBX。';

  @override
  String get callEmergencyThroughPbx => '這部裝置沒有撥號程式，因此緊急電話會透過 NeoPBX 撥出。';

  @override
  String get callEmergencyTitle => '緊急通話';

  @override
  String get callEmergencyUsePhone => '緊急通話尚未撥出。如有可能，請使用另一支電話。';

  @override
  String callEmergencyWaiting(String seconds) {
    return '正在等待連線，剩餘 $seconds 秒';
  }

  @override
  String get callEndAnsweredElsewhere => '已在其他裝置上接聽。';

  @override
  String get callEndBusy => '線路忙碌。';

  @override
  String get callEndDeclined => '通話遭到拒絕。';

  @override
  String get callEndFailed => '通話失敗。';

  @override
  String get callEndLocal => '你結束了通話。';

  @override
  String get callEndMicrophone => '通話需要麥克風。';

  @override
  String get callEndMoved => '已轉到另一台裝置';

  @override
  String get callEndNetwork => '連線已中斷。';

  @override
  String get callEndNoAnswer => '無人接聽。';

  @override
  String get callEndNotFound => '此號碼不存在。';

  @override
  String get callEndRemote => '對方已掛斷。';

  @override
  String get callEndTransferred => '通話已轉接。';

  @override
  String get callEndUnavailable => '無法聯絡到任何人。';

  @override
  String get callErrorDeviceLimit => '你使用的裝置已達上限。請在設定的「你的裝置」中移除一台。';

  @override
  String get callErrorNetwork => '無法連線到伺服器。';

  @override
  String get callErrorNoExtension => '你的帳戶還沒有分機號碼。請向管理員申請一個。';

  @override
  String get callErrorRegistrationRefused => '電話系統拒絕了登入。';

  @override
  String get callErrorSignedOut => '你已登出。請重新登入以接聽來電。';

  @override
  String callFaxIn(String box) {
    return '來電傳真，$box';
  }

  @override
  String callFaxOut(String box) {
    return '外撥傳真，$box';
  }

  @override
  String callFaxPage(String page) {
    return '第 $page 頁';
  }

  @override
  String get callFaxTaken => '傳真將進入你的傳真箱。';

  @override
  String get callFindColleague => '尋找同事';

  @override
  String get callHandOver => '交接';

  @override
  String callHandOverTo(String name, String target) {
    return '將 $name 交給 $target';
  }

  @override
  String get callHangUp => '掛斷';

  @override
  String get callHangupDropped => '已在此處掛斷，但掛斷未送達伺服器：對方可能仍在通話中。';

  @override
  String get callHangupNotSent => '已在此處掛斷，但對方可能仍在通話中。伺服器恢復後會立即送出掛斷。';

  @override
  String get callHangupSent => '掛斷已送達伺服器。';

  @override
  String get callHereNow => '這通電話現在在這裡';

  @override
  String get callHoldAnswer => '保留並接聽';

  @override
  String callIncomingFrom(String name) {
    return '$name 的來電';
  }

  @override
  String callIncomingOn(String line) {
    return '來自 $line 的來電';
  }

  @override
  String get callJoin => '合併';

  @override
  String get callKeyOffOnHold => '恢復通話後可用';

  @override
  String get callKeyOffReconnecting => '通話恢復後可再次使用';

  @override
  String get callKeyOffTwoCalls => '僅一通通話時可用：請先合併或結束另一通';

  @override
  String get callKeyOffUntilAnswered => '接通後可用';

  @override
  String get callKeyUnconfirmed => '對方可能未收到您在撥號鍵盤上的輸入。';

  @override
  String callMicChanged(String name) {
    return '麥克風已切換為 $name';
  }

  @override
  String get callMicChangedUnnamed => '麥克風已切換為電腦的預設裝置';

  @override
  String get callMicMissing => '麥克風已關閉：對方聽不到你的聲音。';

  @override
  String get callMicOpen => '開啟手機設定';

  @override
  String get callMicText => 'NeoPBX 需要麥克風來撥打和接聽電話。請在手機設定中為 NeoPBX 開啟麥克風，然後返回。';

  @override
  String get callMicTitle => '允許使用麥克風';

  @override
  String get callMicTurnOn => '開啟麥克風';

  @override
  String get callMove => '移動這通電話';

  @override
  String get callMoveBack => '移回這支手機';

  @override
  String get callMoveCall => '移動通話';

  @override
  String callMoveDone(String device) {
    return '通話已轉到 $device。';
  }

  @override
  String get callMoveFailed => '無法轉移通話。通話仍在這裡。';

  @override
  String callMoveFailedBusy(String device) {
    return '$device 忙線中。通話仍在這裡。';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device 拒接了。通話仍在這裡。';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device 未接聽。通話仍在這裡。';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return '$device 上沒有人按 1。通話仍在這裡。';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '無法聯絡 $device。通話仍在這裡。';
  }

  @override
  String get callMoveMobile => '我的手機';

  @override
  String get callMoveNone => '你的其他裝置都未連線。';

  @override
  String callMoveRinging(String device) {
    return '正在 $device 上響鈴…';
  }

  @override
  String get callNoise => '降噪';

  @override
  String callNowOn(String device) {
    return '現在在 $device';
  }

  @override
  String callOnHold(String time) {
    return '保留中 $time';
  }

  @override
  String get callPermAllow => '允許';

  @override
  String get callPermBluetoothReason => 'NeoPBX 需要藍牙權限以將通話音訊路由至你的耳機。';

  @override
  String get callPermMicReason => 'NeoPBX 需要麥克風權限，讓對方能聽見你的聲音。';

  @override
  String get callPermNotificationsReason => 'NeoPBX 需要通知權限，以便在鎖定螢幕時顯示來電。';

  @override
  String get callQualityFair => '連線普通';

  @override
  String callQualityLine(String level, String reason) {
    return '$level：$reason';
  }

  @override
  String get callQualityPoor => '連線不佳';

  @override
  String get callQualityReasonJitter => '延遲不穩定（抖動）';

  @override
  String get callQualityReasonLatency => '延遲較長';

  @override
  String get callQualityReasonNoAudio => '收不到聲音';

  @override
  String get callQualityReasonPacketLoss => '封包遺失嚴重';

  @override
  String callReconnecting(String seconds) {
    return '正在重新連線，$seconds 秒';
  }

  @override
  String get callReply => '以訊息回覆';

  @override
  String get callReplyBusy => '我正在通話中。請留言。';

  @override
  String get callReplyChat => '你可以傳聊天訊息給我嗎？';

  @override
  String get callReplyLater => '我幾分鐘後回電給你。';

  @override
  String get callReplyOwn => '或自己寫';

  @override
  String get callReplySend => '傳送並拒絕';

  @override
  String callReplyTitle(String name) {
    return '回覆 $name';
  }

  @override
  String get callResume => '繼續通話';

  @override
  String get callRouteCar => '車用音訊';

  @override
  String get callRouteWired => '有線耳機';

  @override
  String get callSecondCall => '第二通來電';

  @override
  String get callSendNow => '立即轉接';

  @override
  String get callSendVoicemail => '轉到語音信箱';

  @override
  String get callStateConnecting => '正在連線';

  @override
  String get callStateDialing => '正在撥號';

  @override
  String get callStateRemoteHeld => '對方已保留通話';

  @override
  String get callStateRingingOut => '正在響鈴';

  @override
  String get callSwap => '切換';

  @override
  String get callSystemInCall => '通話中';

  @override
  String get callSystemIncoming => '來電';

  @override
  String get callSystemIncomingVideo => '視訊來電';

  @override
  String get callSystemMuted => '已靜音';

  @override
  String get callSystemOnHold => '保留中';

  @override
  String get callSystemOnHoldMuted => '保留中，已靜音';

  @override
  String get callTakeFax => '作為傳真接收';

  @override
  String get callTonesSent => '已傳送的音調';

  @override
  String get callTransfer => '轉接';

  @override
  String callTransferDone(String name, String target) {
    return '$name 現在與 $target 通話';
  }

  @override
  String callTransferSent(String name, String target) {
    return '正在將 $name 轉接給 $target';
  }

  @override
  String callTransferTitle(String name) {
    return '轉接 $name';
  }

  @override
  String get callVideo => '視訊';

  @override
  String get callWeak => '連線較弱';

  @override
  String get callWeakDelay => '連線較弱：你的聲音延遲抵達';

  @override
  String get callWeakNote => '連線較弱：你的網路正在遺失聲音';

  @override
  String callWith(String name) {
    return '與 $name 通話';
  }

  @override
  String get cancel => '取消';

  @override
  String get carAddPerson => '新增其他人';

  @override
  String get carAddTo => '加入通話';

  @override
  String get carAnswer => '接聽';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => '有空';

  @override
  String get carAway => '離開';

  @override
  String get carCall => '撥打';

  @override
  String get carCallBack => '回撥';

  @override
  String carCalledLine(String line) {
    return '撥打了 $line';
  }

  @override
  String get carCalling => '正在撥號';

  @override
  String get carContacts => '聯絡人';

  @override
  String get carDecline => '拒接';

  @override
  String get carDelete => '刪除';

  @override
  String get carDiscordChannels => 'Discord 頻道';

  @override
  String get carDoNotDisturb => '勿擾';

  @override
  String get carEmptyRoom => '會議室裡沒有人';

  @override
  String get carFavourites => '我的最愛';

  @override
  String get carHangUp => '掛斷';

  @override
  String carHeldCall(String name) {
    return '$name，保留中';
  }

  @override
  String get carHold => '保留';

  @override
  String get carInUse => '使用中';

  @override
  String get carIncoming => '來電';

  @override
  String get carIncomingCall => '來電';

  @override
  String get carLockedText => '停車後再解鎖 NeoPBX。';

  @override
  String get carLockedTitle => 'NeoPBX 已鎖定';

  @override
  String get carLoggedIn => '已登入';

  @override
  String get carLoggedOut => '已登出';

  @override
  String get carMarkHeard => '標為已聽';

  @override
  String get carMarkNew => '標為新留言';

  @override
  String get carMeetingLocked => '已鎖定';

  @override
  String get carMeetings => '會議和會議室';

  @override
  String get carMicrophoneText => 'NeoPBX 無法使用麥克風。停車後在設定中允許。';

  @override
  String get carMissed => '未接';

  @override
  String get carMore => '更多';

  @override
  String get carMute => '靜音';

  @override
  String get carMuted => '已靜音';

  @override
  String get carNeedsPin => '需要 PIN 碼';

  @override
  String get carNewMessage => '新';

  @override
  String get carNoCalls => '還沒有通話';

  @override
  String get carNoColleagues => '沒有同事';

  @override
  String get carNoContacts => '沒有聯絡人';

  @override
  String get carNoFavourites => '還沒有我的最愛';

  @override
  String get carNoMeetings => '今天沒有會議';

  @override
  String get carNoNumber => '沒有號碼';

  @override
  String get carNoPhoneOnline => '沒有電話在線上';

  @override
  String get carNoQueues => '你不在任何佇列中';

  @override
  String get carNoVoicemail => '沒有語音留言';

  @override
  String get carNotByPhone => '無法透過電話';

  @override
  String get carOffline => '離線';

  @override
  String get carOfflineText => '沒有網路。NeoPBX 會自動重新連線。';

  @override
  String get carOnCall => '通話中';

  @override
  String get carOnHold => '保留中';

  @override
  String get carOtherCalls => '其他通話';

  @override
  String get carOutgoing => '撥出';

  @override
  String carPeopleInRoom(String count) {
    return '會議室裡有 $count 人';
  }

  @override
  String get carPhoneSystem => '電話系統';

  @override
  String get carPlay => '播放';

  @override
  String get carQueues => '佇列';

  @override
  String get carRecent => '最近';

  @override
  String get carReconnecting => '正在重新連線';

  @override
  String get carResume => '繼續通話';

  @override
  String get carRinging => '響鈴中';

  @override
  String get carRooms => '電話會議室';

  @override
  String get carRunningNow => '正在進行';

  @override
  String get carSignedOutText => '停車後再登入 NeoPBX。';

  @override
  String get carSignedOutTitle => '未登入';

  @override
  String carStartsAt(String time) {
    return '$time 開始';
  }

  @override
  String get carStatus => '狀態';

  @override
  String get carStop => '停止';

  @override
  String get carSwap => '切換';

  @override
  String get carTalking => '通話中';

  @override
  String get carTeam => '團隊';

  @override
  String get carToday => '今天';

  @override
  String get carTransfer => '轉接';

  @override
  String get carTransferTo => '轉接給';

  @override
  String get carUnmute => '取消靜音';

  @override
  String get carUnreachableText => '電話系統沒有回應。NeoPBX 會自動重試。';

  @override
  String get carVoicemail => '語音信箱';

  @override
  String carWaiting(String count) {
    return '$count 人在等候';
  }

  @override
  String get carYourRoom => '你的會議室';

  @override
  String get chatActionFailed => '操作失敗，請再試一次。';

  @override
  String get chatAddMember => '新增';

  @override
  String get chatAddPeople => '新增人員';

  @override
  String get chatAttach => '附加檔案';

  @override
  String get chatAttachedFiles => '附加檔案';

  @override
  String get chatBackToList => '返回對話清單';

  @override
  String get chatCameraOff => 'NeoPBX 的相機已關閉。請在手機設定中為 NeoPBX 開啟相機，然後再試一次。';

  @override
  String get chatCameraUnavailable => '此裝置沒有可用的相機。';

  @override
  String get chatCancelEdit => '取消編輯';

  @override
  String get chatCancelReply => '取消回覆';

  @override
  String get chatChooseFile => '選擇檔案';

  @override
  String get chatChooseMembers => '選擇成員';

  @override
  String get chatChoosePerson => '選擇人員';

  @override
  String get chatChoosePhoto => '選擇相片';

  @override
  String get chatClose => '標記為已處理';

  @override
  String get chatCloseText => '對話會移出開啟中清單。對方傳來新訊息時會建立新對話。';

  @override
  String chatCloseTitle(String title) {
    return '要將 $title 標記為已處理嗎？';
  }

  @override
  String get chatClosedDone => '已將對話標記為已處理。';

  @override
  String get chatClosedNotice => '此對話已處理完畢，請重新開啟後再回覆。';

  @override
  String get chatContactOptedOut => '拒收訊息（STOP）';

  @override
  String get chatConversationActions => '對話操作';

  @override
  String get chatConversations => '對話';

  @override
  String get chatCopied => '已複製到剪貼板';

  @override
  String get chatCopy => '複製';

  @override
  String get chatDayToday => '今天';

  @override
  String get chatDayYesterday => '昨天';

  @override
  String get chatDecline => '拒絕';

  @override
  String get chatDelete => '刪除';

  @override
  String get chatDeleteMessage => '刪除訊息';

  @override
  String get chatDeleteMessageText => '對話中的所有人都會看到有一則訊息被刪除，其內容與檔案將會移除。';

  @override
  String get chatDeleteMessageTitle => '刪除此訊息？';

  @override
  String get chatDeleteText => '此對話的所有訊息與檔案都會對所有人刪除。';

  @override
  String chatDeleteTitle(String title) {
    return '刪除 $title？';
  }

  @override
  String get chatDeliveryDelivered => '已送達';

  @override
  String get chatDeliveryFailed => '未送達';

  @override
  String get chatDeliveryQueued => '等待傳送';

  @override
  String get chatDeliverySent => '已傳送';

  @override
  String get chatDepartment => '部門';

  @override
  String get chatDepartmentConversation => '部門全體成員';

  @override
  String chatDraftPrefix(String text) {
    return '草稿：$text';
  }

  @override
  String get chatEdit => '編輯';

  @override
  String get chatEdited => '已修改';

  @override
  String get chatEditing => '正在編輯你的訊息';

  @override
  String get chatEmptyText => '與同事的聊天和來自外部的訊息會顯示在這裡。';

  @override
  String get chatEmptyTitle => '還沒有對話';

  @override
  String get chatExtension => '分機';

  @override
  String get chatFileOpenFailed => '無法開啟檔案。';

  @override
  String chatFileTooLarge(String max) {
    return '檔案大於 $max。';
  }

  @override
  String get chatFileTypeNotAllowed => '不允許此檔案類型。';

  @override
  String chatFilesCount(String count) {
    return '檔案：$count';
  }

  @override
  String chatFilesLimit(String max) {
    return '每則訊息最多 $max 個檔案。';
  }

  @override
  String get chatForbidden => '你沒有此操作的權限。';

  @override
  String get chatGroupTitle => '群組名稱';

  @override
  String get chatLeave => '離開';

  @override
  String get chatLeaveText => '你將無法再看到此群組與其訊息。';

  @override
  String chatLeaveTitle(String title) {
    return '離開 $title？';
  }

  @override
  String get chatLinkOpenFailed => '無法開啟連結。';

  @override
  String get chatLoadFailed => '無法載入聊天。';

  @override
  String get chatLoadOlder => '載入較早的訊息';

  @override
  String get chatLoadingConversations => '正在載入對話。';

  @override
  String get chatLoadingMembers => '正在載入成員。';

  @override
  String get chatLoadingMessages => '正在載入訊息。';

  @override
  String get chatLoadingPeople => '正在載入人員。';

  @override
  String chatLost(String title) {
    return '你已無法檢視對話 $title。';
  }

  @override
  String get chatMakeAdmin => '設為管理員';

  @override
  String get chatMakeMember => '設為成員';

  @override
  String get chatMakeOwner => '移交群組';

  @override
  String chatMemberActions(String name) {
    return '$name 的操作';
  }

  @override
  String get chatMembers => '成員';

  @override
  String chatMembersCount(String count) {
    return '成員：$count';
  }

  @override
  String get chatMembersFailed => '無法載入成員清單。';

  @override
  String chatMembersTitle(String title) {
    return '$title 的成員';
  }

  @override
  String get chatMessageActions => '訊息操作';

  @override
  String get chatMessageDeleted => '此訊息已被刪除。';

  @override
  String chatMessageTo(String title) {
    return '傳給 $title 的訊息';
  }

  @override
  String chatMessagesLabel(String title) {
    return '與 $title 的訊息';
  }

  @override
  String get chatMessagesMatching => '訊息';

  @override
  String get chatMute => '靜音';

  @override
  String get chatMuted => '已靜音，僅當訊息提及你時才會通知。';

  @override
  String get chatNew => '新對話';

  @override
  String get chatNewDirect => '單人';

  @override
  String get chatNewGroup => '群組';

  @override
  String get chatNewKind => '對話對象';

  @override
  String get chatNewMessage => '新訊息';

  @override
  String chatNewMessageFrom(String name) {
    return '來自 $name 的新訊息';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => '新對話';

  @override
  String get chatNoConversation => '未開啟對話';

  @override
  String get chatNoConversationsFiltered => '沒有符合的對話。';

  @override
  String get chatNoMembers => '尚無成員。';

  @override
  String get chatNoMessages => '尚無訊息，輸入第一則訊息吧。';

  @override
  String get chatNoPeople => '目前沒有可聊天的人員。';

  @override
  String get chatNoPeopleFound => '沒有符合的人員。';

  @override
  String get chatNoPermission => '您沒有執行此操作的權限。請聯絡管理員。';

  @override
  String get chatNoSmsNumbers => '你的號碼尚未啟用簡訊功能。';

  @override
  String get chatNotificationChannel => '聊天訊息';

  @override
  String get chatNotificationMarkRead => '標示為已讀';

  @override
  String get chatNotificationReply => '回覆';

  @override
  String get chatNotificationReplyHint => '輸入回覆';

  @override
  String get chatNumbersFailed => '無法載入簡訊號碼。';

  @override
  String chatOfferedTo(String name) {
    return '已分派給 $name';
  }

  @override
  String get chatOfferedToYou => '已分派給你';

  @override
  String get chatOffline => '離線';

  @override
  String get chatOfflineQueued => '等待連線';

  @override
  String get chatOnline => '在線';

  @override
  String get chatOpen => '開啟';

  @override
  String get chatOpenFile => '開啟檔案';

  @override
  String get chatPeopleFailed => '無法載入人員清單。';

  @override
  String chatPersonInfo(String name) {
    return '$name 的詳細資訊';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return '無法從此照片移除位置資料。請另存為 JPEG 或 PNG，或使用「$chooseFile」。';
  }

  @override
  String get chatPick => '請從清單中選擇一個對話。';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => '快速回覆';

  @override
  String get chatReadOnlyNotice => '請先接手此對話再回覆。';

  @override
  String chatRemoveFile(String name) {
    return '移除 $name';
  }

  @override
  String get chatRemoveMember => '移除';

  @override
  String get chatRemoveMemberText => '對方將無法再看到此群組與其訊息。';

  @override
  String chatRemoveMemberTitle(String name) {
    return '移除 $name？';
  }

  @override
  String get chatRename => '重新命名';

  @override
  String get chatRenameTitle => '重新命名群組';

  @override
  String get chatReopen => '重新開啟';

  @override
  String get chatReply => '回覆';

  @override
  String chatReplyingTo(String name) {
    return '正在回覆 $name';
  }

  @override
  String get chatRetry => '重試';

  @override
  String get chatRoleAdmin => '管理員';

  @override
  String get chatRoleMember => '成員';

  @override
  String get chatRoleOwner => '擁有者';

  @override
  String get chatSaveEdit => '儲存';

  @override
  String get chatSaveFile => '儲存檔案';

  @override
  String get chatSearchConversations => '搜尋對話';

  @override
  String get chatSearchPeople => '搜尋人員';

  @override
  String get chatSeen => '已讀';

  @override
  String get chatSend => '傳送';

  @override
  String get chatSendFailed => '訊息傳送失敗。';

  @override
  String get chatSending => '傳送中';

  @override
  String get chatShowAll => '全部';

  @override
  String get chatShowClosed => '已處理';

  @override
  String get chatShowExternal => '客戶';

  @override
  String get chatShowLabel => '顯示';

  @override
  String get chatShowMine => '我的';

  @override
  String get chatShowTeam => '團隊';

  @override
  String get chatShowWaiting => '等待中';

  @override
  String get chatSignedOut => '請重新登入以閱讀和傳送訊息。';

  @override
  String get chatSmsFirstMessage => '第一則訊息';

  @override
  String get chatSmsFrom => '發訊號碼';

  @override
  String get chatSmsTo => '收訊號碼';

  @override
  String get chatSmsToHint => '依撥號方式輸入，例如 030 23125821。';

  @override
  String chatSmsVia(String number) {
    return '傳至 $number 的簡訊';
  }

  @override
  String get chatSomeone => '某人';

  @override
  String get chatStart => '開始';

  @override
  String get chatStartFailed => '無法開始對話。';

  @override
  String get chatStateActive => '已接手';

  @override
  String get chatStateClosed => '已處理';

  @override
  String get chatStateWaiting => '等待中';

  @override
  String chatSystemClosed(String name) {
    return '$name 將對話標記為已處理。';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return '因連續 $days 天無訊息而自動關閉。';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name 希望重新接收訊息。';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name 要求不再接收訊息。';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name 建立了群組 $title。';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name 將群組重新命名為 $title。';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name 新增了 $member。';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name 離開了群組。';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name 移除了 $member。';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name 將 $member 設為管理員。';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name 將 $member 設為成員。';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name 將群組移交給 $member。';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name 重新開啟了對話。';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name 接手了對話。';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name 將對話退回至 $to。';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name 將對話轉交給 $to。';
  }

  @override
  String get chatSystemVisitorEnded => '客服人員已結束訪客的聊天。';

  @override
  String get chatSystemVisitorLeft => '訪客已離開聊天。';

  @override
  String get chatSystemVisitorMissed => '無人及時回覆。已請訪客留言。';

  @override
  String get chatSystemVisitorOfflineMessage => '訪客在無人值守時留下了訊息。';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => '接手';

  @override
  String get chatTakePhoto => '拍照';

  @override
  String chatTakenBy(String name) {
    return '由 $name 負責';
  }

  @override
  String get chatTeamArchived => '已封存到備份目標';

  @override
  String chatTooLong(String max) {
    return '訊息超過 $max 個字元。';
  }

  @override
  String get chatTranscriptHint => '留空則不寄送郵件。';

  @override
  String get chatTranscriptTo => '將對話紀錄寄送至信箱';

  @override
  String get chatTransfer => '轉交';

  @override
  String chatTransferBack(String name) {
    return '退回至 $name，由首位回覆的人接手';
  }

  @override
  String get chatTransferFailed => '無法轉交對話。';

  @override
  String chatTransferTitle(String title) {
    return '轉交 $title';
  }

  @override
  String chatTypingMany(String count) {
    return '正在輸入的人數：$count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name 正在輸入。';
  }

  @override
  String get chatUnmute => '取消靜音';

  @override
  String get chatUploadFailed => '檔案上傳失敗。';

  @override
  String chatUploading(String percent) {
    return '正在上傳，$percent%';
  }

  @override
  String get chatWriteMessage => '輸入訊息';

  @override
  String get chatYou => '你';

  @override
  String chatYouNamed(String name) {
    return '$name（你）';
  }

  @override
  String get close => '關閉';

  @override
  String get commonBack => '返回';

  @override
  String get commonContinue => '繼續';

  @override
  String get commonCopied => '已複製到剪貼板';

  @override
  String get commonDone => '完成';

  @override
  String get commonLoading => '加載中...';

  @override
  String get commonNobodyMatches => '沒有符合的人。';

  @override
  String get commonNone => '無';

  @override
  String get commonOff => '關';

  @override
  String get commonOn => '開';

  @override
  String get commonReadOnlyPage => '您可以檢視此頁面，但無法變更。';

  @override
  String get commonRefresh => '重新整理';

  @override
  String get commonRetry => '重試';

  @override
  String get commonToday => '今天';

  @override
  String get commonYesterday => '昨天';

  @override
  String get contactKindFax => '傳真';

  @override
  String get contactKindHome => '住家';

  @override
  String get contactKindMobile => '手機';

  @override
  String get contactKindOther => '其他';

  @override
  String get contactKindWork => '公司';

  @override
  String get contactsCompany => '公司';

  @override
  String get contactsEmail => '電子郵件';

  @override
  String get contactsEmptyText => '電話系統通訊錄中的聯絡人會顯示在這裡。';

  @override
  String get contactsEmptyTitle => '還沒有聯絡人';

  @override
  String get contactsLoadFailed => '無法載入電話簿。';

  @override
  String contactsMoreThanShown(String count) {
    return '顯示前 $count 位。搜尋即可找到其他聯絡人。';
  }

  @override
  String get contactsNoMatch => '沒有符合搜尋的結果。';

  @override
  String get contactsNotFound => '找不到聯絡人';

  @override
  String get contactsOnPhone => '在此手機上';

  @override
  String get contactsPermissionAllow => '允許存取聯絡人';

  @override
  String get contactsPermissionDeniedText => '手機設定中已關閉聯絡人權限。聯絡人只會留在此裝置上，絕不會上傳。';

  @override
  String get contactsPermissionText => 'NeoPBX 只會在此裝置上讀取手機聯絡人，絕不會上傳。';

  @override
  String get contactsPermissionTitle => '此手機上的聯絡人';

  @override
  String get contactsPersonal => '個人';

  @override
  String get contactsPhoneEmptyText => '手機通訊錄中含有電話號碼的聯絡人會顯示在這裡。';

  @override
  String get contactsPhoneEmptyTitle => '此手機上沒有聯絡人';

  @override
  String get contactsPhonebook => '電話簿';

  @override
  String get contactsSearch => '搜尋聯絡人';

  @override
  String get contactsSourceCompany => '公司通訊錄';

  @override
  String get contactsSourcePersonal => '個人通訊錄';

  @override
  String get dayFriday => '星期五';

  @override
  String get dayMonday => '星期一';

  @override
  String get daySaturday => '星期六';

  @override
  String get daySunday => '星期日';

  @override
  String get dayThursday => '星期四';

  @override
  String get dayTuesday => '星期二';

  @override
  String get dayWednesday => '星期三';

  @override
  String get decline => '拒接';

  @override
  String get deleteLabel => '刪除';

  @override
  String get desktopAppLockHint => '使用 Windows Hello、Touch ID 或電腦密碼鎖定 App 的開啟。來電和通知仍會顯示。';

  @override
  String get desktopAppLockUnavailable => '請先在此電腦上設定 Windows Hello 或 Touch ID。';

  @override
  String get desktopCallPageAnswered => '我接聽時';

  @override
  String desktopCallPageHint(String number) {
    return '一個網址，在來電號碼的位置寫 $number，例如你的客戶系統中的搜尋。留空則不開啟任何頁面。';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return '請輸入以 https:// 開頭並且只包含一次 $number 的網址。';
  }

  @override
  String get desktopCallPageRinging => '響鈴時';

  @override
  String get desktopCallPageTitle => '來電頁面';

  @override
  String get desktopClearSearch => '清除搜尋';

  @override
  String get desktopCloseToTray => '關閉後繼續執行';

  @override
  String get desktopDock => '停靠';

  @override
  String get desktopDockMainScreen => '主螢幕';

  @override
  String desktopDockScreen(String number) {
    return '螢幕 $number';
  }

  @override
  String get desktopDockToEdge => '停靠在螢幕邊緣';

  @override
  String get desktopDockWhere => 'NeoPBX 要停靠在哪裡？';

  @override
  String get desktopDockWhereText => '此螢幕兩側都連著其他顯示器。請選擇螢幕和邊緣。';

  @override
  String get desktopEnrolAccountNote => '繼續之前，請確認你信任此電話系統。此電腦將登入建立該代碼的帳號。';

  @override
  String desktopEnrolReplaceNote(String account) {
    return '此電腦已在此電話系統上登入 $account。繼續將取代該登入。';
  }

  @override
  String get desktopFaxBackgroundOff => '列印內容會在列印佇列中等待，直到你開啟 NeoPBX。';

  @override
  String get desktopFaxBackgroundSwitch => '列印時開啟 NeoPBX';

  @override
  String get desktopFaxNotSaved => '無法儲存印表機設定。請重新設定印表機。';

  @override
  String get desktopFaxPopupAdd => '新增頁面';

  @override
  String get desktopFaxPopupAnother => '又收到了一份列印文件';

  @override
  String get desktopFaxPopupCancelled => '已取消列印。';

  @override
  String get desktopFaxPopupMore => '更多選項';

  @override
  String get desktopFaxPopupNotAllowed => '此帳戶不能傳送傳真。未傳送任何內容。';

  @override
  String get desktopFaxPopupPrintout => '列印文件';

  @override
  String get desktopFaxPopupReceiving => '正在接收列印文件';

  @override
  String get desktopFaxPopupWaitingServer => '正在等待電話系統。';

  @override
  String get desktopFaxPreviewReadyOff => '列印內容的顯示會晚約一秒。';

  @override
  String get desktopFaxPreviewReadySwitch => '保持傳真預覽就緒';

  @override
  String get desktopFaxPrintoutsLostOne => 'NeoPBX 關閉時遺失了 1 份列印文件。請重新列印。';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return 'NeoPBX 關閉時遺失了 $count 份列印文件。請重新列印。';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 份列印文件等待中';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count 份列印文件等待中';
  }

  @override
  String get desktopFaxQuitBack => '返回';

  @override
  String get desktopFaxQuitDiscard => '結束並捨棄';

  @override
  String get desktopFaxQuitUnknown => '可能有列印文件正在等候。請返回檢查印表機，或結束並捨棄這些文件。';

  @override
  String get desktopFaxQuitWaitingOne => '1 份列印文件正在等待，將會捨棄。';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count 份列印文件正在等待，將會捨棄。';
  }

  @override
  String get desktopFaxRefusedForeign => '已移除來自其他帳戶的列印。NeoPBX Fax 只接受您帳戶的列印。';

  @override
  String get desktopFaxRefusedFull => '未接收列印件：等待的頁面太多。請先傳送或取消它們。';

  @override
  String get desktopFaxRemove => '移除印表機';

  @override
  String get desktopFaxSettingsTitle => '傳真印表機';

  @override
  String get desktopFaxSetup => '設定印表機';

  @override
  String get desktopFaxStateBackgroundElevated => '如要在背景列印，請以非系統管理員身分重新啟動 NeoPBX。';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name 已就緒。';
  }

  @override
  String get desktopFaxStateBusy => '正在設定印表機';

  @override
  String desktopFaxStateElsewhere(String host) {
    return '傳真印表機正在 $host 上使用。';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name 照常運作。系統管理員需要再設定一次以完成更新。';
  }

  @override
  String get desktopFaxStateNameTaken => '這台電腦上的另一台印表機已經使用傳真印表機的名稱。管理員先將它重新命名或移除，再設定傳真印表機。';

  @override
  String get desktopFaxStateNeedsAdmin => '你的帳戶不能新增印表機。管理員可以允許一次。';

  @override
  String get desktopFaxStateNoSpooler => '這台電腦沒有列印系統。請安裝 CUPS 以使用傳真印表機。';

  @override
  String get desktopFaxStatePolicyOff => '管理員已關閉傳真印表機。';

  @override
  String get desktopFaxStatePortTaken => '另一個程式正在使用傳真印表機的連接埠。請設定印表機，將它移到可用的連接埠。';

  @override
  String get desktopFaxStateProfileMismatch => '傳真印表機無法使用 NeoPBX 存放資料的資料夾。請聯絡管理員。';

  @override
  String desktopFaxStateReady(String name) {
    return '$name 已就緒。NeoPBX 關閉時，列印件會在列印佇列中等待。';
  }

  @override
  String get desktopFaxStateSetUpAgain => '需要管理員重新設定傳真印表機。';

  @override
  String get desktopFaxStateSignedOut => '登入可傳送傳真的電話系統後，印表機就會出現。';

  @override
  String desktopFaxStateStuck(String name) {
    return '你的帳號無法移除 $name。請管理員在此電腦的印表機設定中移除它。';
  }

  @override
  String get desktopFaxStorage => '傳真印表機無法存取鑰匙圈。請解鎖後再試一次。';

  @override
  String get desktopFaxUnavailable => '傳真印表機無法使用。請檢查這部電腦的印表機，然後再試一次。';

  @override
  String get desktopFaxUnreadable => '無法讀取列印件。請重新列印。';

  @override
  String get desktopIncomingTitle => '來電';

  @override
  String get desktopKeepInTray => '關閉視窗後在系統匣中繼續執行';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => '空白鍵';

  @override
  String get desktopLinkEmergency => '這是緊急號碼。撥打前請核對。';

  @override
  String desktopLinkFrom(String scheme) {
    return '來自 $scheme 連結';
  }

  @override
  String get desktopLinkNoSystem => '請先新增電話系統，再重新開啟連結。';

  @override
  String get desktopLinkPrefill => '填入撥號盤';

  @override
  String get desktopLinkTitle => '透過電話連結撥號';

  @override
  String get desktopLogNotPrivate => 'NeoPBX 無法將此資料夾設為私人，因此沒有寫入記錄檔。請刪除該資料夾，然後重新啟動 NeoPBX。';

  @override
  String get desktopLogNotWritten => 'NeoPBX 無法寫入此資料夾，因此沒有寫入記錄檔。請檢查可用磁碟空間，然後重新啟動 NeoPBX。';

  @override
  String get desktopMicText => 'NeoPBX 需要麥克風才能撥打和接聽電話。請在電腦設定中允許 NeoPBX 使用麥克風，然後返回。';

  @override
  String get desktopMoveBack => '移回此電腦';

  @override
  String get desktopNameOnComputer => '在此電腦上的名稱';

  @override
  String get desktopNotifyPermissionOff => '電腦設定中的通知已關閉。';

  @override
  String get desktopOfflineTitle => '無法連線到伺服器';

  @override
  String get desktopOpenLinks => '使用 NeoPBX 開啟電話連結（tel:、callto: 和 sip:）';

  @override
  String get desktopOpenLogFolder => '開啟記錄檔資料夾';

  @override
  String get desktopOpenSystemSettings => '開啟系統設定';

  @override
  String get desktopPaperFailed => '無法讀取這台電腦的印表機。';

  @override
  String desktopPaperRefused(String printers) {
    return '管理員移除了 $printers。關閉再開啟此選項即可重新提供。';
  }

  @override
  String get desktopPaperSwitch => '在這部電腦的印表機上列印收到的傳真';

  @override
  String get desktopPasskeyNone => '此電腦上找不到此電話系統的通行金鑰。';

  @override
  String get desktopPhoneLinks => '使用 NeoPBX 開啟電話連結';

  @override
  String desktopPolicyClosed(String reason) {
    return '無法讀取此電腦上的原則：$reason。在能夠讀取之前，傳真印表機和登入時啟動會保持關閉。';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return '無法讀取此電腦上的原則：$reason。它上次設定的內容仍然有效。';
  }

  @override
  String get desktopPolicyNote => '管理員已為這台電腦設定其中部分設定。';

  @override
  String get desktopPolicyReasonJson => '檔案不是有效的 JSON';

  @override
  String get desktopPolicyReasonLink => '檔案是連結';

  @override
  String get desktopPolicyReasonOther => '無法檢查';

  @override
  String get desktopPolicyReasonOwner => '擁有者不是管理員';

  @override
  String get desktopPolicyReasonSize => '檔案太大';

  @override
  String get desktopPolicyReasonUnchecked => '無法在這台電腦上檢查檔案';

  @override
  String get desktopPolicyReasonWritable => '其他帳戶可以變更檔案或其資料夾';

  @override
  String desktopPolicyRefused(String reason) {
    return '找到原則檔案，但未使用：$reason。';
  }

  @override
  String get desktopPolicySet => '由管理員設定';

  @override
  String desktopPopupOn(String line) {
    return '$line';
  }

  @override
  String get desktopQuitHangupWaiting => '掛斷尚未送達伺服器，因此對方可能仍在通話中。如果 NeoPBX 保持執行，伺服器恢復後會立即送出掛斷。';

  @override
  String get desktopRecoveryText => '如果你無法再使用此電腦，每個代碼可讓你登入一次。請妥善保存。它們只顯示這一次。';

  @override
  String get desktopRemoveFromComputer => '從這台電腦移除';

  @override
  String get desktopRingDevice => '響鈴裝置';

  @override
  String get desktopRingDeviceGone => '未連接：在電腦的輸出響鈴';

  @override
  String get desktopRingNeedsMicrophone => '要在耳機上響鈴，NeoPBX 需要麥克風權限。';

  @override
  String get desktopRingToneSystem => '預設';

  @override
  String get desktopSameAsComputer => '跟隨電腦';

  @override
  String get desktopSearchAccount => '帳戶 帳號 伺服器 位址';

  @override
  String get desktopSearchBrowser => 'URL CRM 網站 瀏覽器 來電者';

  @override
  String get desktopSearchChat => '聊天 預覽 隱私 通知';

  @override
  String get desktopSearchClipboard => '剪貼簿 貼上 號碼';

  @override
  String get desktopSearchDock => '螢幕 顯示器 停駐 位置';

  @override
  String get desktopSearchLogout => '登出 中斷連線';

  @override
  String get desktopSearchPrinter => '印表機 列印 傳真 佇列';

  @override
  String get desktopSearchShortcut => '快捷鍵 快速鍵 熱鍵 按鍵組合';

  @override
  String get desktopSearchSound => '響鈴 鈴聲 喇叭 耳機 輸出 音訊 裝置';

  @override
  String get desktopSearchStartup => '開機啟動 自動執行 登入';

  @override
  String get desktopSearchStatus => '上線狀態 可用 請勿打擾';

  @override
  String get desktopSearchSupport => '支援 說明 疑難排解 記錄';

  @override
  String get desktopSearchTheme => '主題 色彩 外觀 夜間模式';

  @override
  String get desktopSearchTray => '系統匣 背景 關閉視窗';

  @override
  String get desktopSessionsEndThisComputer => '這會讓此電腦登出此電話系統。之後可以重新登入。';

  @override
  String get desktopSessionsThisComputer => '此電腦';

  @override
  String get desktopSettingsKeyboard => '鍵盤快速鍵';

  @override
  String get desktopSettingsNoMatch => '沒有符合搜尋的設定。';

  @override
  String get desktopSettingsSearch => '搜尋設定';

  @override
  String get desktopSettingsSound => '聲音';

  @override
  String get desktopSetupPasskey => '在此電腦上使用密碼金鑰';

  @override
  String get desktopShortcutCallSelection => '撥打選取的號碼';

  @override
  String get desktopShortcutCopy => '在任何程式中複製號碼，然後按快速鍵。';

  @override
  String get desktopShortcutInvalid => '此快速鍵無效。請使用 Ctrl、Alt 或 Shift 等輔助鍵加一個鍵，例如 Ctrl+Shift+D。';

  @override
  String get desktopShortcutNone => '無';

  @override
  String get desktopShortcutPress => '按下按鍵，或按 Backspace 表示不設定';

  @override
  String get desktopShortcutSelect => '在任何程式中選取號碼，然後按快速鍵。';

  @override
  String get desktopShortcutTaken => '另一個程式正在使用此快速鍵。請換一個。';

  @override
  String get desktopShortcutWayland => '當其他程式在前景時，此桌面不允許應用程式使用快速鍵。';

  @override
  String get desktopShortcutsTitle => '鍵盤';

  @override
  String get desktopSignOutComputer => '在此電腦上登出';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return '在重新登入前，此電腦將不再接收來自 $name 的來電。';
  }

  @override
  String get desktopSignOutSystem => '登出此電話系統';

  @override
  String get desktopStartAtSignIn => '登入這台電腦時啟動 NeoPBX';

  @override
  String get desktopStartTitle => '啟動和電話連結';

  @override
  String get desktopStartup => '登入時啟動';

  @override
  String get desktopStripAskBeforeCall => '從側邊列撥號前先詢問';

  @override
  String desktopStripCallPerson(String name) {
    return '要撥給 $name 嗎？';
  }

  @override
  String get desktopStripEdge => '螢幕邊緣';

  @override
  String get desktopStripEdgeLeft => '左側';

  @override
  String get desktopStripEdgeRight => '右側';

  @override
  String get desktopStripFold => '收合';

  @override
  String get desktopStripMacCovers => 'macOS 不會為應用程式保留螢幕邊緣，因此其他視窗可能位於 NeoPBX 下方。';

  @override
  String get desktopStripNoDock => '這個桌面不讓應用程式佔用螢幕邊緣，因此 NeoPBX 以一般視窗開啟。';

  @override
  String get desktopStripOpen => '開啟';

  @override
  String get desktopStripSearch => '姓名或號碼';

  @override
  String desktopTrayCall(String name) {
    return '撥打 $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return '透過 $system 撥打';
  }

  @override
  String get desktopTrayInCall => '通話中';

  @override
  String get desktopTrayKeepRunning => '繼續執行';

  @override
  String get desktopTrayQuit => '結束';

  @override
  String get desktopTrayReady => '可以撥打電話';

  @override
  String get desktopTrayRinging => '有來電正在響鈴';

  @override
  String get desktopTraySettings => '設定…';

  @override
  String get desktopTrayShow => '顯示 NeoPBX';

  @override
  String get desktopUpdateBadSignature => '有一個更新未通過檢查：其簽章不屬於 NeoPBX。未安裝任何內容。';

  @override
  String desktopUpdateByAdmin(String version) {
    return '版本 $version 已推出。此電腦上由管理員安裝。';
  }

  @override
  String get desktopUpdateByItself => '在 NeoPBX 未使用時安裝更新';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX 無法檢查更新，稍後會再次檢查。';

  @override
  String desktopUpdateFailed(String version) {
    return '無法安裝版本 $version。NeoPBX 會照常運作。';
  }

  @override
  String get desktopUpdateFailedShort => '更新失敗';

  @override
  String desktopUpdateInstall(String version) {
    return '安裝版本 $version';
  }

  @override
  String get desktopUpdateInterrupted => '此電腦上先前的軟體安裝被中斷。管理員需要先執行「sudo dpkg --configure -a」，才能安裝更新。';

  @override
  String get desktopUpdateLocked => '另一個程式正在安裝軟體。請稍後再試更新。';

  @override
  String get desktopUpdateNoSpace => '此電腦沒有足夠的可用空間進行更新。';

  @override
  String get desktopUpdateNotWritable => 'NeoPBX 無法在其資料夾中取代自身。若要取得更新，請將 AppImage 移到你可以修改的資料夾。';

  @override
  String get desktopUpdateOthersOpen => '此電腦上有其他人開啟了 NeoPBX。請在對方關閉後再安裝更新。';

  @override
  String desktopUpdateReady(String version) {
    return '版本 $version 已就緒。NeoPBX 將重新啟動以使用它。';
  }

  @override
  String get desktopUpdateRestart => '立即重新啟動';

  @override
  String get desktopUpdateWaiting => '此電腦上已有一個 NeoPBX 更新正在進行。NeoPBX 在那裡關閉後即會安裝。';

  @override
  String get desktopUpdateWaitsFax => '傳真仍在送往電話系統。送達後再重新啟動。';

  @override
  String get desktopVoicemailMicDenied => 'NeoPBX 需要麥克風來錄製問候語。請在電腦設定中允許 NeoPBX 使用麥克風，然後再試一次。';

  @override
  String get desktopWindowMaximize => '最大化';

  @override
  String get desktopWindowMinimize => '最小化';

  @override
  String get desktopWindowRestore => '還原';

  @override
  String dialCallAgain(String name, String number) {
    return '再次撥打給 $name，$number';
  }

  @override
  String dialCallTarget(String name) {
    return '撥打給 $name';
  }

  @override
  String get dialErase => '刪除最後一個字元';

  @override
  String dialExtension(String number) {
    return '分機 $number';
  }

  @override
  String dialFillsIn(String name) {
    return '撥打，填入 $name';
  }

  @override
  String get dialHash => '井字號';

  @override
  String get dialNothingTyped => '尚未輸入';

  @override
  String get dialPad => '撥號鍵盤';

  @override
  String get dialPaste => '貼上';

  @override
  String get dialPasteNotANumber => '其中不包含電話號碼。';

  @override
  String get dialPlaceholder => '輸入姓名或號碼';

  @override
  String get dialPlus => '新增加號';

  @override
  String get dialSmartPasteCallCopied => '撥打已複製的號碼';

  @override
  String get dialSmartPasteLabel => '剪貼簿中的號碼';

  @override
  String get dialStar => '星號';

  @override
  String get errorAddressBlocked => '來自你的位址的請求已被封鎖。';

  @override
  String get errorCertificateAuthority => '這部裝置不信任簽發這個位址憑證的機構，因此 App 不會連線。';

  @override
  String get errorCertificateExpired => '這個位址的憑證已過期或尚未生效，因此 App 不會連線。';

  @override
  String get errorCertificateManaged => '如果你的組織有自己的憑證機構，管理員會在裝置管理中為 NeoPBX 加入它。';

  @override
  String get errorCertificateName => '這個位址的憑證屬於另一台伺服器，因此 App 不會連線。';

  @override
  String get errorNetwork => '無法連線到伺服器。請檢查網路連線後再試一次。';

  @override
  String get errorNoPermission => '您沒有執行此操作的權限。請聯絡管理員。';

  @override
  String get errorRateLimited => '請求過多。請稍候再試。';

  @override
  String get errorServer => '伺服器發生錯誤。請再試一次。';

  @override
  String get errorTryAgain => '重試';

  @override
  String get faxActionFailed => '沒有成功。請再試一次。';

  @override
  String get faxAllBoxes => '全部';

  @override
  String get faxAnswer => '用傳真回覆';

  @override
  String get faxApiNoExtension => '你需要一個分機才能傳送傳真。';

  @override
  String get faxApiNumberNotAllowed => '你的分機不能撥打這個號碼，所以也無法向它發送傳真。請詢問管理員。';

  @override
  String get faxApiNumberUnreachable => '沒有線路能到達這個號碼。請檢查號碼或詢問管理員。';

  @override
  String get faxApiPagesBusy => '伺服器正在繪製大量傳真頁面。請幾秒後再試。';

  @override
  String get faxApiRecipientEmergency => '傳真不會發往緊急號碼。請直接撥打該號碼。';

  @override
  String get faxApiRecipientHelpLine => '傳真不會發往求助專線。請直接撥打該號碼。';

  @override
  String get faxApiRecipientInternal => '這個內部號碼不是傳真箱。請輸入傳真號碼。';

  @override
  String get faxApiRecipientOwnBox => '這是該傳真箱自己的號碼。請輸入收件人的傳真號碼。';

  @override
  String get faxBack => '返回傳真';

  @override
  String get faxCall => '撥打';

  @override
  String faxCancelMessage(String name) {
    return '給 $name 的傳真將不會傳送。已送出的頁面會留在收件人處。';
  }

  @override
  String get faxCancelTitle => '停止這份傳真？';

  @override
  String get faxCancelled => '傳真已停止。';

  @override
  String get faxCover => '封面頁';

  @override
  String get faxDelete => '刪除';

  @override
  String get faxDeleteAsk => '刪除…';

  @override
  String get faxDeleteMessage => '所有閱讀此傳真箱的人都將看不到這份傳真。';

  @override
  String faxDeleteTitle(String name) {
    return '刪除與 $name 的傳真？';
  }

  @override
  String get faxDeleted => '傳真已刪除。';

  @override
  String get faxDocuments => '文件';

  @override
  String get faxDownloadPdf => '下載為 PDF';

  @override
  String get faxErrorBarred => '此分機不得撥打該號碼。';

  @override
  String get faxErrorBlocked => '該號碼已封鎖。';

  @override
  String get faxErrorBusy => '線路忙碌。';

  @override
  String get faxErrorCallLimit => '寄件者的分機已達到通話限制。';

  @override
  String get faxErrorCancelled => '傳真已取消。';

  @override
  String get faxErrorDocumentError => '無法讀取傳真文件。';

  @override
  String get faxErrorFailed => '傳真失敗。';

  @override
  String get faxErrorFaxFailed => '傳真機無法完成傳真。';

  @override
  String get faxErrorHungUp => '對方在傳真過程中掛斷。';

  @override
  String get faxErrorIncomplete => '並非所有頁面都已送達。';

  @override
  String get faxErrorInterrupted => '傳真進行中伺服器重新啟動。';

  @override
  String faxErrorLineDropped(String page) {
    return '線路在第 $page 頁中斷。';
  }

  @override
  String get faxErrorMaybeSent => '傳送此傳真期間伺服器重新啟動，傳真可能已送達收件人。再次傳送前請先向對方確認。';

  @override
  String get faxErrorNegotiationFailed => '兩台傳真機無法協商傳送方式。';

  @override
  String get faxErrorNoAnswer => '無人接聽。';

  @override
  String get faxErrorNoExtension => '寄件者沒有分機。';

  @override
  String get faxErrorNoPages => '沒有任何頁面送達。';

  @override
  String get faxErrorNoRoute => '沒有撥出規則涵蓋此號碼。';

  @override
  String get faxErrorNotAFax => '該號碼沒有傳真機應答。';

  @override
  String get faxErrorRecipientInvalid => '無法傳真到此號碼。';

  @override
  String get faxErrorRefused => '撥往此號碼的通話會被拒絕。';

  @override
  String get faxErrorSenderLeft => '傳送人已無權從此傳真箱傳送。';

  @override
  String get faxErrorTimeout => '傳真耗時過久。';

  @override
  String get faxErrorTooLarge => '傳真太大，無法保存。';

  @override
  String get faxErrorTransmissionFailed => '頁面未能完整傳輸。';

  @override
  String get faxErrorTrunksFailed => '沒有中繼能接受此通話。';

  @override
  String get faxErrorUnavailable => '無法接通該號碼。';

  @override
  String get faxErrorUnknownNumber => '該號碼不存在。';

  @override
  String faxFileDown(String name) {
    return '將 $name 下移';
  }

  @override
  String faxFileRemove(String name) {
    return '移除 $name';
  }

  @override
  String faxFileUp(String name) {
    return '上移 $name';
  }

  @override
  String get faxFiles => '檔案';

  @override
  String get faxForward => '透過郵件轉寄…';

  @override
  String faxForwardDomains(String domains) {
    return '僅限 $domains 的地址。';
  }

  @override
  String get faxForwardPlaceholder => 'name@example.com';

  @override
  String get faxForwardSend => '轉寄';

  @override
  String get faxForwardTitle => '透過郵件轉寄';

  @override
  String get faxForwardTo => '收件人';

  @override
  String get faxForwardedOne => '傳真將透過郵件寄出。';

  @override
  String get faxFrom => '寄件方';

  @override
  String get faxLeftMinute => '剩下約 1 分鐘';

  @override
  String faxLeftMinutes(String count) {
    return '剩下約 $count 分鐘';
  }

  @override
  String get faxLeftSeconds => '剩下幾秒';

  @override
  String get faxLeftUnderMinute => '剩下不到一分鐘';

  @override
  String get faxLoadFailed => '無法載入傳真。';

  @override
  String get faxMarkUnread => '標為未讀';

  @override
  String faxMore(String name) {
    return '與 $name 的傳真的更多操作';
  }

  @override
  String get faxMyBox => '個人';

  @override
  String get faxNew => '新傳真';

  @override
  String get faxNewTo => '傳送新傳真到此號碼';

  @override
  String get faxNoBoxText => '請向管理員申請傳真箱。';

  @override
  String get faxNoBoxTitle => '沒有傳真箱';

  @override
  String get faxNoCamera => '這台裝置沒有可用來掃描的相機。';

  @override
  String get faxNoPictures => '此伺服器無法顯示頁面。請下載 PDF 閱讀傳真。';

  @override
  String get faxNone => '還沒有傳真。';

  @override
  String get faxNoneFound => '沒有相符的傳真。';

  @override
  String get faxNote => '封面頁備註';

  @override
  String get faxNotePlaceholder => '給收件人的備註';

  @override
  String faxNotifyFailed(String name, String reason) {
    return '給 $name 的傳真未送出。$reason';
  }

  @override
  String faxNotifySent(String name) {
    return '給 $name 的傳真已送出。';
  }

  @override
  String faxPage(String page) {
    return '第 $page 頁';
  }

  @override
  String faxPageOf(String page, String pages) {
    return '第 $page 頁，共 $pages 頁';
  }

  @override
  String faxPagesOne(String count) {
    return '$count 頁';
  }

  @override
  String faxPagesOther(String count) {
    return '$count 頁';
  }

  @override
  String get faxPagesStrip => '頁面';

  @override
  String get faxPhotos => '照片';

  @override
  String get faxPreview => '收件人收到的頁面';

  @override
  String get faxPreviewEmpty => '加入文件或封面頁即可查看頁面。';

  @override
  String get faxPreviewLoading => '正在準備頁面';

  @override
  String get faxPreviewTo => '輸入傳真號碼或姓名開始。';

  @override
  String get faxPrint => '列印';

  @override
  String get faxPrintAgain => '重新列印';

  @override
  String faxPrintCancelled(String printer) {
    return '未列印：$printer 已被移除。';
  }

  @override
  String get faxPrintElsewhere => '用其他印表機列印';

  @override
  String get faxPrintElsewhereNone => '沒有其他可用的印表機。';

  @override
  String faxPrintFailed(String printer) {
    return '未在 $printer 上列印。';
  }

  @override
  String faxPrintPrinted(String printer) {
    return '已在 $printer 上列印。';
  }

  @override
  String faxPrintPrinting(String printer) {
    return '正在 $printer 上列印。';
  }

  @override
  String faxPrintUnsure(String printer) {
    return '可能已在 $printer 上列印。重新列印前請先去查看。';
  }

  @override
  String faxPrintWaiting(String printer) {
    return '正在等待 $printer。';
  }

  @override
  String get faxPrintoutsDiscard => '捨棄';

  @override
  String get faxPrintoutsDiscardMessage => '將從此電腦刪除。若要傳送，請重新列印。';

  @override
  String get faxPrintoutsDiscardTitleOne => '要捨棄等待中的列印文件嗎？';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return '要捨棄 $count 份等待中的列印文件嗎？';
  }

  @override
  String get faxPrintoutsJoin => '將頁面加入此傳真';

  @override
  String faxPrintoutsMoreOne(String count) {
    return '還有 $count 份列印文件等待中';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return '還有 $count 份列印文件等待中';
  }

  @override
  String get faxPrintoutsOpen => '開啟';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count 份列印文件自 $time 起等待中';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count 份列印文件自 $time 起等待中';
  }

  @override
  String get faxProgressConnected => '已連線';

  @override
  String get faxProgressDialling => '正在撥號';

  @override
  String faxProgressFailed(String reason) {
    return '未傳送。$reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return '未收到。$reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return '正在接收第 $page 頁，$speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason，將於 $time 重試（第 $attempt 次，共 $attempts 次）';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return '正在傳送第 $page 頁，共 $pages 頁，$speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return '正在傳送第 $page 頁，共 $pages 頁';
  }

  @override
  String get faxProgressWaiting => '等待傳送';

  @override
  String get faxReasonBusy => '忙線';

  @override
  String get faxReasonCallLimit => '已達通話限制';

  @override
  String get faxReasonFailed => '失敗';

  @override
  String get faxReasonFaxFailed => '傳真機之間無法溝通';

  @override
  String get faxReasonHungUp => '對方已掛斷';

  @override
  String get faxReasonNoAnswer => '無人接聽';

  @override
  String get faxReasonTimeout => '耗時太長';

  @override
  String get faxReasonTrunksFailed => '沒有空閒線路';

  @override
  String get faxReasonUnavailable => '無法接通';

  @override
  String get faxReceived => '已收到';

  @override
  String get faxRefuseCorrupt => '有檔案無法讀取。請開啟它，另存為 PDF 後重新加入。';

  @override
  String get faxRefuseFailed => '無法準備傳真。請稍後再試。';

  @override
  String get faxRefuseNoExtension => '傳送傳真需要分機。請向管理員申請。';

  @override
  String get faxRefuseNumber => '這不是傳真號碼。請檢查後重新輸入。';

  @override
  String get faxRefusePdf => '此伺服器無法讀取 PDF。請以圖片加入頁面，或請管理員安裝 poppler-utils。';

  @override
  String faxRefuseTooLarge(String size) {
    return '檔案超過 $size。請移除一些，或用較低解析度掃描。';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return '一份傳真最多 $pages 頁。請移除一些頁面或分兩份傳送。';
  }

  @override
  String get faxRefuseUnsupported => '此檔案既不是 PDF 也不是圖片。請另存為 PDF 後重新加入。';

  @override
  String get faxRetried => '傳真正在重新傳送。';

  @override
  String get faxScan => '掃描';

  @override
  String get faxScanAgain => '重拍';

  @override
  String get faxScanCrop => '把四個角拖到頁面邊緣。';

  @override
  String faxScanName(String page) {
    return '掃描 $page';
  }

  @override
  String get faxScanUse => '使用此頁';

  @override
  String get faxSearch => '搜尋傳真';

  @override
  String get faxSearchPlaceholder => '姓名、號碼或主旨';

  @override
  String get faxSend => '傳送傳真';

  @override
  String get faxSendAgain => '重新傳送';

  @override
  String get faxSendNow => '傳送';

  @override
  String faxSendPagesOne(String count) {
    return '傳送 $count 頁';
  }

  @override
  String faxSendPagesOther(String count) {
    return '傳送 $count 頁';
  }

  @override
  String get faxSent => '已傳送';

  @override
  String get faxShare => '分享 PDF';

  @override
  String get faxStageDone => '完成';

  @override
  String get faxStatusCancelled => '已取消';

  @override
  String get faxStop => '停止傳真';

  @override
  String get faxSwitch => '語音信箱或傳真';

  @override
  String faxTabNew(String count) {
    return '語音信箱和傳真，$count 則新項目';
  }

  @override
  String get faxTo => '收件人';

  @override
  String get faxToChange => '選擇其他收件人';

  @override
  String get faxToPlaceholder => '傳真號碼或姓名';

  @override
  String get faxUnknownNumber => '未知號碼';

  @override
  String get faxUnread => '未讀';

  @override
  String forwardActiveAll(String number) {
    return '所有來電轉到 $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return '忙線時的來電轉到 $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return '無人接聽的來電轉到 $number';
  }

  @override
  String get forwardTurnOff => '關閉';

  @override
  String forwardingAllCallers(String when) {
    return '$when：所有來電者';
  }

  @override
  String get forwardingAllCallersShort => '所有來電者';

  @override
  String get forwardingBoxUnknown => '你無法檢視的語音信箱';

  @override
  String get forwardingBusyNow => '通話中';

  @override
  String get forwardingCallerPattern => '來電者';

  @override
  String get forwardingCallerPatternHint => '號碼、分機、anonymous，或開頭或結尾帶 * 的數字。留空表示所有來電者。';

  @override
  String forwardingCallersLine(String pattern) {
    return '來電者：$pattern';
  }

  @override
  String get forwardingChangedMeanwhile => '轉接在此期間已被變更。現在顯示目前的狀態；請再做一次你的變更。';

  @override
  String get forwardingChooseBox => '選擇語音信箱';

  @override
  String get forwardingChooseExtension => '選擇分機';

  @override
  String get forwardingColDays => '日期';

  @override
  String get forwardingDaysEvery => '每天';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days，$from 至 $to';
  }

  @override
  String get forwardingDaysWeekdays => '星期一至星期五';

  @override
  String get forwardingDaysWeekend => '週末';

  @override
  String get forwardingDid => '被叫號碼';

  @override
  String get forwardingDidHint => '僅限打到此號碼的來電。留空表示所有來電。';

  @override
  String forwardingDidLine(String number) {
    return '打到 $number';
  }

  @override
  String get forwardingDndNote => '勿擾不會讓任何裝置響鈴。來電會轉到下方規則指定的位置，或結束。緊急通話後的一小時內，外線來電仍會響鈴，因為可能是緊急單位回撥。';

  @override
  String get forwardingDuration => '持續多久';

  @override
  String get forwardingDurationHint => '之後狀態會恢復為之前的狀態。';

  @override
  String get forwardingDurationNone => '直到我變更';

  @override
  String get forwardingExceptionAdd => '新增例外';

  @override
  String get forwardingExceptionAddTitle => '新增例外';

  @override
  String get forwardingExceptionDelete => '刪除';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return '刪除例外 $name？其來電將重新依狀態規則處理。';
  }

  @override
  String get forwardingExceptionDeleteTitle => '刪除例外';

  @override
  String get forwardingExceptionDeleted => '已刪除例外。';

  @override
  String get forwardingExceptionDestination => '來電去向';

  @override
  String get forwardingExceptionEdit => '編輯';

  @override
  String get forwardingExceptionEditTitle => '編輯例外';

  @override
  String get forwardingExceptionName => '名稱';

  @override
  String get forwardingExceptionNameHint => '方便再次找到，例如漢堡辦公室。';

  @override
  String get forwardingExceptionSave => '儲存例外';

  @override
  String get forwardingExceptionSaved => '已儲存例外。';

  @override
  String get forwardingExceptionUnnamed => '未命名';

  @override
  String get forwardingExceptionsEmpty => '沒有例外。所有來電都依狀態規則處理。';

  @override
  String get forwardingExceptionsNote => '例外依此順序先於狀態規則生效。第一個符合來電者、號碼和時間的例外接收來電。';

  @override
  String get forwardingExceptionsTitle => '例外';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when：外部來電者';
  }

  @override
  String get forwardingFollowHours => '隨營業時間變更狀態';

  @override
  String get forwardingFollowHoursHint => '手動設定的狀態會維持到營業時間下次變更為止。';

  @override
  String get forwardingFrom => '從';

  @override
  String get forwardingHoursInvalid => '請填寫兩個時間或都不填，且兩個時間不同。';

  @override
  String get forwardingHoursNote => '不選日期表示每天，不填時間表示全天。時間依部門所在時區計算。';

  @override
  String get forwardingHoursTitle => '日期與時間';

  @override
  String get forwardingIgnoreRingGroups => '響鈴群組來電時不呼叫我';

  @override
  String forwardingInternalCallers(String when) {
    return '$when：本電話系統的來電者';
  }

  @override
  String get forwardingLoadFailed => '無法載入。';

  @override
  String get forwardingMessage => '訊息';

  @override
  String get forwardingMessageHint => '其他人會在你的狀態旁看到它，例如下午 2 點回來。';

  @override
  String get forwardingMobileConfirm => '在手機上按 1 接聽來電';

  @override
  String get forwardingMobileConfirmHint => '手機會聽到提示音，按 1 接聽。如果是手機的語音信箱接聽，來電算作未接。';

  @override
  String get forwardingMobileNumber => '手機號碼';

  @override
  String get forwardingMobileNumberHint => '我的手機撥打的號碼。來電會像你自己撥出的電話一樣外撥，並受你的撥號限制約束。';

  @override
  String get forwardingMobileTitle => '我的手機';

  @override
  String get forwardingMultipleCalls => '通話中也接受其他來電';

  @override
  String get forwardingMultipleCallsHint => '關閉：通話時，新來電依忙線規則處理。';

  @override
  String get forwardingNameCustom1 => '第一個自訂狀態的名稱';

  @override
  String get forwardingNameCustom2 => '第二個自訂狀態的名稱';

  @override
  String get forwardingNamesNote => '你為兩個自訂狀態取的名稱。留空則使用電話系統的名稱。';

  @override
  String get forwardingNamesTitle => '狀態名稱';

  @override
  String get forwardingNoExtension => '你的帳戶沒有分機，因此沒有狀態和轉接。請向管理員申請一個分機。';

  @override
  String get forwardingOfficeHoursTitle => '營業時間';

  @override
  String get forwardingPickPlace => '選擇目的地';

  @override
  String get forwardingPush => '向應用程式推送來電通知';

  @override
  String get forwardingQueues => '佇列';

  @override
  String get forwardingQueuesHint => '此狀態如何處理你的佇列登入。登出會讓你離開佇列，並在你選擇不登出的狀態時重新登入。';

  @override
  String get forwardingQueuesKeep => '保持不變';

  @override
  String get forwardingQueuesLogIn => '登入我的佇列';

  @override
  String get forwardingQueuesLogOut => '登出我的佇列';

  @override
  String get forwardingRebound => '那邊無人接聽時，在此再次響鈴';

  @override
  String get forwardingRingDevices => '讓我的裝置響鈴';

  @override
  String get forwardingRingDevicesHint => '關閉後，每通來電會立即依無人接聽規則處理。';

  @override
  String get forwardingRingMobile => '同時讓我的手機響鈴';

  @override
  String get forwardingRingMobileHint => '需要在下方填寫手機號碼。';

  @override
  String get forwardingRingSeconds => '響鈴時間（秒）';

  @override
  String get forwardingRingSecondsHint => '裝置響鈴多久後來電算作未接。0 表示使用分機的響鈴時間。';

  @override
  String get forwardingRingSecondsInvalid => '響鈴時間為 0 或 5 到 600 秒。';

  @override
  String get forwardingRulesNote => '選擇一種狀態，然後設定其來電的去向。本電話系統的來電者和外部來電者可以轉到不同位置。';

  @override
  String get forwardingRulesTitle => '依狀態轉接';

  @override
  String get forwardingSameForAll => '對所有來電者相同';

  @override
  String get forwardingSave => '儲存轉接';

  @override
  String get forwardingSaveFailed => '無法儲存轉接。';

  @override
  String get forwardingSaved => '已儲存轉接。';

  @override
  String get forwardingSendTo => '來電轉到';

  @override
  String get forwardingSkipHolidays => '國定假日除外';

  @override
  String get forwardingStatusCustom1 => '午休';

  @override
  String get forwardingStatusCustom2 => '出差';

  @override
  String get forwardingTargetBusy => '忙線音';

  @override
  String get forwardingTargetCallFlow => '通話流程';

  @override
  String get forwardingTargetExtension => '其他分機';

  @override
  String get forwardingTargetExternal => '外部號碼';

  @override
  String get forwardingTargetFax => '傳真箱';

  @override
  String forwardingTargetIncomplete(String status) {
    return '$status 的某條規則缺少分機或號碼。';
  }

  @override
  String get forwardingTargetMenu => '選單';

  @override
  String get forwardingTargetMissing => '請選擇分機或輸入號碼。';

  @override
  String get forwardingTargetMyMobile => '我的手機';

  @override
  String get forwardingTargetNone => '不轉接，結束通話';

  @override
  String get forwardingTargetQueue => '佇列';

  @override
  String get forwardingTargetRingGroup => '響鈴群組';

  @override
  String get forwardingTargetUnknown => '你無權檢視的目的地';

  @override
  String get forwardingTargetVoicemail => '語音信箱';

  @override
  String get forwardingTo => '至';

  @override
  String forwardingUntilLine(String at, String status) {
    return '截至 $at，之後為 $status';
  }

  @override
  String get forwardingWhenBreak => '休息期間';

  @override
  String get forwardingWhenBusy => '忙線時';

  @override
  String get forwardingWhenBusyHint => '當你不再接聽來電或拒接一通來電時。';

  @override
  String get forwardingWhenClosed => '營業時間外';

  @override
  String get forwardingWhenHoliday => '假日';

  @override
  String get forwardingWhenNoAnswer => '無人接聽時';

  @override
  String get forwardingWhenNoAnswerHint => '響鈴時間結束後，或在沒有裝置響鈴時立即。';

  @override
  String get forwardingWhenOpen => '營業時間內';

  @override
  String get forwardingWhenTimes => '依日期和時間';

  @override
  String get forwardingWhenUnregistered => '沒有裝置在線時';

  @override
  String get forwardingWhenUnregisteredHint => '當你的電話、應用程式和網頁電話都沒有登入時。';

  @override
  String get hold => '保留';

  @override
  String get keypad => '撥號鍵盤';

  @override
  String get knockAdmit => '准許進入';

  @override
  String knockCount(String count) {
    return '等候中：$count';
  }

  @override
  String get knockDeny => '拒絕';

  @override
  String get knockFailed => '沒有成功。請再試一次。';

  @override
  String get knockJoin => '加入';

  @override
  String knockMore(String count) {
    return '還有 $count 人在等候';
  }

  @override
  String get knockNone => '現在沒有人在等待';

  @override
  String get knockNotice => '有人在等候您的會議';

  @override
  String get knockPersonal => '個人會議室';

  @override
  String get knockTitle => '等候您會議的人';

  @override
  String get microphone => '麥克風';

  @override
  String get mute => '靜音';

  @override
  String get password => '密碼';

  @override
  String get phoneDeviceDisabled => '此裝置的通話功能已關閉。請管理員將它開啟。';

  @override
  String get phoneDeviceRemoved => '此裝置已被移除。重新連線後即可在此撥打和接聽電話。';

  @override
  String get phoneNoCalls => '此裝置目前無法通話。';

  @override
  String get phoneReplaced => '電話已在此應用程式的另一個副本中開啟。';

  @override
  String get phoneServerRefused => '伺服器未接受此裝置。';

  @override
  String get phoneSetupCopy => '複製連結';

  @override
  String get phoneSetupExpired => '設定連結已失效。';

  @override
  String get phoneSetupHide => '隱藏';

  @override
  String get phoneSetupLink => '手機應用程式設定連結';

  @override
  String get phoneSetupQr => '手機應用程式設定 QR 碼';

  @override
  String get phoneSetupReplace => '取代';

  @override
  String get phoneSetupScan => '在 NeoPBX 應用程式中掃描此條碼。連結只能使用一次，五分鐘後失效。';

  @override
  String get phoneSetupShow => '顯示 QR 碼';

  @override
  String get phoneSetupTitle => '設定手機應用程式';

  @override
  String get phoneSignInUnreadable => '應用程式無法讀取已儲存的登入資訊。請解鎖金鑰圈，或重新登入。';

  @override
  String get pushCheckBattery => 'NeoPBX 在背景時，省電功能可能讓來電不響鈴。';

  @override
  String get pushCheckDoNotDisturb => '勿擾模式擋住了來電。允許所有人的來電才能聽到響鈴。';

  @override
  String get pushCheckFullScreen => '手機鎖定時，來電無法全螢幕顯示。';

  @override
  String get pushCheckMicrophone => 'NeoPBX 的麥克風已關閉，對方聽不到你的聲音。';

  @override
  String get pushCheckNotifications => 'NeoPBX 的通知已關閉。App 關閉時可能不會顯示來電。';

  @override
  String get pushChecksOk => '這支手機上沒有阻止來電響鈴的設定。';

  @override
  String get pushChecksText => '檢查 NeoPBX 關閉時來電能否到達這支手機。';

  @override
  String get pushChecksTitle => 'App 關閉時的來電';

  @override
  String get pushEndedOffline => '這支手機離線時通話已結束。';

  @override
  String get pushNewFax => '新傳真';

  @override
  String get pushNewVoicemail => '新語音留言';

  @override
  String get pushOnlyWhileOpen => '此版本沒有推播服務，因此只有在 NeoPBX 開啟時才會收到來電。';

  @override
  String get pushProvisionalCaller => 'NeoPBX 來電';

  @override
  String get pushTestButton => '向這支手機傳送測試來電';

  @override
  String get pushTestCallName => 'NeoPBX 測試來電';

  @override
  String get pushTestLost => '測試來電已從電話系統送出，但沒有到達這支手機。請檢查上面的各項。';

  @override
  String get pushTestRang => '測試來電已在這支手機上響起。';

  @override
  String get pushTestRefused => '推播服務拒絕了測試來電。請管理員檢查推播中繼。';

  @override
  String get pushTestSent => '現在關閉 App 或鎖定手機。測試來電將在 10 秒後響起。';

  @override
  String get pushTestUnknown => '電話系統無法說明測試來電的結果。';

  @override
  String get pushTestWaiting => '測試來電正在路上。';

  @override
  String get queuesActionFailed => '操作未成功，請再試一次。';

  @override
  String get queuesEndBreak => '結束休息';

  @override
  String get queuesLogInAll => '全部登入';

  @override
  String get queuesLogOutAll => '全部登出';

  @override
  String get queuesLoggedIn => '已登入';

  @override
  String queuesLoggedInTo(String name) {
    return '已登入 $name';
  }

  @override
  String get queuesMineFailed => '無法載入你的佇列。';

  @override
  String get queuesOnBreakSince => '休息開始於';

  @override
  String get queuesStateAvailable => '空閒';

  @override
  String get queuesStateBusy => '通話中';

  @override
  String get queuesStateLoggedOut => '已登出';

  @override
  String get queuesStateOnBreak => '休息中';

  @override
  String get queuesStateRinging => '響鈴中';

  @override
  String get queuesStateWrapUp => '話後處理';

  @override
  String get queuesTakeBreak => '休息一下';

  @override
  String get queuesTitle => '我的佇列';

  @override
  String get readOnlyPage => '您可以檢視此頁面，但無法變更。';

  @override
  String get recentAddContact => '加入聯絡人';

  @override
  String get recentAll => '全部';

  @override
  String get recentCallBack => '回撥';

  @override
  String get recentContactsDenied => '請在手機設定中允許存取聯絡人以儲存此號碼。';

  @override
  String get recentCopyNumber => '複製號碼';

  @override
  String get recentDetailFailed => '無法載入通話詳細資料。';

  @override
  String get recentEarpiece => '聽筒';

  @override
  String get recentElsewhere => '由他人接聽';

  @override
  String get recentEmptyIncoming => '沒有來電。';

  @override
  String get recentEmptyMissed => '沒有未接來電。';

  @override
  String get recentEmptyOutgoing => '沒有去電。';

  @override
  String get recentEmptyText => '你在任何裝置上撥打和接聽的電話都會顯示在這裡。';

  @override
  String get recentEmptyTitle => '還沒有通話';

  @override
  String get recentFactCall => '通話';

  @override
  String get recentFactDevice => '裝置';

  @override
  String get recentFactLength => '長度';

  @override
  String get recentFactLine => '線路';

  @override
  String get recentFactQuality => '品質';

  @override
  String get recentFactQueue => '佇列';

  @override
  String get recentFactWhen => '時間';

  @override
  String get recentHelpLine => '求助專線';

  @override
  String get recentHiddenNumber => '隱藏號碼';

  @override
  String get recentIncoming => '來電';

  @override
  String get recentLoadFailed => '無法載入通話。';

  @override
  String get recentLoadMore => '載入更多';

  @override
  String get recentMissed => '未接';

  @override
  String get recentMissedAsFax => '未接來電，聽起來像傳真機';

  @override
  String get recentNoExtension => '你的帳號還沒有分機號碼。';

  @override
  String get recentOpenDialPad => '開啟撥號鍵盤';

  @override
  String get recentOutgoing => '撥出';

  @override
  String get recentPause => '暫停';

  @override
  String get recentPlay => '播放';

  @override
  String get recentPlayerFailed => '無法播放音訊。';

  @override
  String get recentPosition => '位置';

  @override
  String get recentRecordingForbidden => '你無法在此伺服器上收聽錄音。';

  @override
  String get recentRecordingProcessing => '正在準備錄音。';

  @override
  String get recentRecordingTitle => '錄音';

  @override
  String get recentSavedContact => '已儲存到聯絡人';

  @override
  String recentSpeakerChannel(String channel) {
    return '說話者 $channel';
  }

  @override
  String get recentSummaryTitle => '摘要';

  @override
  String get recentTranscribe => '轉寫';

  @override
  String get recentTranscriptLoadFailed => '無法載入逐字稿。';

  @override
  String get recentTranscriptNone => '沒有逐字稿。';

  @override
  String get recentTranscriptPending => '正在製作逐字稿。';

  @override
  String get recentTranscriptSilent => '沒有人說話。';

  @override
  String get recentTranscriptTitle => '逐字稿';

  @override
  String get record => '錄音';

  @override
  String get recordingsActionFailed => '操作未成功，請再試一次。';

  @override
  String recordingsBetween(String from, String to) {
    return '$from 到 $to';
  }

  @override
  String get recordingsDelete => '刪除';

  @override
  String get recordingsDeleteConfirm => '錄音將從伺服器和封存中刪除，無法復原。';

  @override
  String get recordingsDeleteTitle => '刪除這筆錄音？';

  @override
  String get recordingsEmpty => '還沒有錄音的通話。';

  @override
  String get recordingsLoadFailed => '無法載入錄音。';

  @override
  String recordingsMissingAll(String party) {
    return '$party：未錄音';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party：$from 之後未錄音';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party：從 $from 到 $to 未錄音';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party：$to 之前未錄音';
  }

  @override
  String get recordingsNotPlayable => '這筆錄音沒有可播放的檔案。';

  @override
  String get recordingsTitle => '錄音';

  @override
  String get recoveryCode => '復原碼';

  @override
  String get refresh => '重新整理';

  @override
  String get retry => '重試';

  @override
  String get save => '儲存';

  @override
  String get sessionsAppHeading => '應用程式工作階段';

  @override
  String get sessionsBrowserHeading => '瀏覽器工作階段';

  @override
  String get sessionsBrowserWebOnly => '瀏覽器工作階段只能在網頁主控台中檢視和結束。';

  @override
  String get sessionsEmpty => '沒有會話。';

  @override
  String get sessionsEnd => '結束';

  @override
  String get sessionsEndFailed => '無法結束會話。';

  @override
  String get sessionsEndThisPhone => '這會將這支手機從這個電話系統登出。你可以稍後重新登入。';

  @override
  String sessionsLastSeen(String time) {
    return '最後活動：$time';
  }

  @override
  String get sessionsLoadFailed => '無法載入會話。';

  @override
  String get sessionsOwnNote => '你的帳戶當前登入的位置。';

  @override
  String get sessionsSignOutEverywhere => '在所有地方登出…';

  @override
  String get sessionsSignOutEverywhereConfirm => '你帳戶的每個會話都會結束，包括當前會話。之後你需要重新登入。';

  @override
  String sessionsStartedAt(String date) {
    return '$date 登入';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return '$date 從 $ip 登入';
  }

  @override
  String get sessionsTitle => '會話';

  @override
  String get sessionsUnknownDevice => '未知瀏覽器';

  @override
  String get settingsAbout => '關於';

  @override
  String get settingsAllowNotifications => '允許通知';

  @override
  String get settingsAppLock => '應用程式鎖';

  @override
  String get settingsAppLock15m => '15分鐘';

  @override
  String get settingsAppLock1m => '1分鐘';

  @override
  String get settingsAppLock30m => '30分鐘';

  @override
  String get settingsAppLock5m => '5分鐘';

  @override
  String get settingsAppLockAfter => '鎖定時間';

  @override
  String get settingsAppLockHint => '使用指紋、臉部或手機螢幕鎖定來鎖定開啟應用程式，並在應用程式切換器中隱藏內容。來電與通知仍會顯示。';

  @override
  String get settingsAppLockImmediately => '立即';

  @override
  String get settingsAppLockUnavailable => '請先在手機設定中啟用指紋、臉部或螢幕鎖定。';

  @override
  String get settingsAppLockedReason => '解鎖 NeoPBX';

  @override
  String get settingsAppLockedTitle => 'NeoPBX 已鎖定';

  @override
  String get settingsAppUnlock => '解鎖';

  @override
  String get settingsAppearance => '外觀';

  @override
  String get settingsCallWaiting => '插撥';

  @override
  String get settingsCalls => '通話';

  @override
  String get settingsClose => '關閉設定';

  @override
  String get settingsDefaultRoute => '預設音訊路徑';

  @override
  String get settingsDeviceOffline => '離線';

  @override
  String get settingsDeviceOnline => '線上';

  @override
  String get settingsDevicesEmpty => '沒有已註冊的裝置。';

  @override
  String get settingsDevicesHeading => '已註冊的裝置';

  @override
  String get settingsDevicesNoPermission => '只有管理員可以檢視此電話系統上的裝置。';

  @override
  String get settingsDiagnostics => '儲存診斷資訊';

  @override
  String get settingsDiagnosticsFailed => '無法儲存診斷檔案。';

  @override
  String get settingsDiagnosticsHint => '產生不包含權杖、電話號碼或姓名的檔案。';

  @override
  String settingsDiagnosticsSaved(String path) {
    return '診斷資訊已儲存至 $path。';
  }

  @override
  String get settingsDiagnosticsSend => '如果通話出了問題，請在通話後立即儲存，並將檔案傳給管理你們電話系統的人。';

  @override
  String get settingsForwarding => '來電轉接';

  @override
  String get settingsForwardingTitle => '狀態與轉接';

  @override
  String get settingsGallery => '元件庫';

  @override
  String get settingsInputLevel => '輸入音量';

  @override
  String get settingsLanguage => '語言';

  @override
  String get settingsLicences => '授權';

  @override
  String get settingsLicencesNotices => '第三方聲明';

  @override
  String get settingsLicencesPackages => '套件';

  @override
  String get settingsMoveDown => '下移';

  @override
  String get settingsMoveUp => '上移';

  @override
  String get settingsNoiseDefault => '預設開啟降噪';

  @override
  String get settingsNotifications => '通知';

  @override
  String get settingsNotifyCalls => '來電';

  @override
  String get settingsNotifyFax => '傳真';

  @override
  String get settingsNotifyHidePreview => '隱藏寄件者與訊息內容';

  @override
  String get settingsNotifyHidePreviewHint => '只顯示 NeoPBX 與新訊息，不提供快速回覆。';

  @override
  String get settingsNotifyMeetings => '會議';

  @override
  String get settingsNotifyMessages => '訊息';

  @override
  String get settingsNotifyMissed => '未接來電';

  @override
  String get settingsNotifyOngoing => '進行中的通話';

  @override
  String get settingsNotifyPermissionOff => '手機設定中的通知已關閉。';

  @override
  String get settingsNotifyVoicemail => '語音信箱';

  @override
  String get settingsOpenPhoneSettings => '開啟手機設定';

  @override
  String get settingsPermissionDefault => '尚未詢問';

  @override
  String get settingsPermissionDenied => '已封鎖';

  @override
  String get settingsPermissionGranted => '已允許';

  @override
  String get settingsPhoneCallList => '在手機通話紀錄中顯示通話';

  @override
  String get settingsPhoneSystemActive => '撥號鍵盤從此系統撥出';

  @override
  String get settingsPhoneSystemName => '此手機上的名稱';

  @override
  String get settingsPhoneSystemRename => '重新命名';

  @override
  String get settingsPhoneSystemRenameTitle => '重新命名電話系統';

  @override
  String get settingsPlayTone => '播放鈴聲';

  @override
  String get settingsRemove => '從這支手機移除';

  @override
  String get settingsRemoveEmergency => '緊急電話正在通話中。請先掛斷。';

  @override
  String get settingsRemoveText => 'App 會登出並忘記這個電話系統。你之後可以再新增。';

  @override
  String settingsRemoveTitle(String name) {
    return '移除 $name？';
  }

  @override
  String get settingsRingTone => '鈴聲';

  @override
  String get settingsRingToneSystem => '手機預設';

  @override
  String get settingsRouteBluetooth => '藍牙或耳機';

  @override
  String get settingsRouteEarpiece => '聽筒';

  @override
  String get settingsRouteSpeaker => '擴音器';

  @override
  String get settingsRunSetup => '重新執行初始設定';

  @override
  String get settingsSameAsPhone => '與手機相同';

  @override
  String get settingsSecurity => '安全性';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name：伺服器 $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name：版本無法取得';
  }

  @override
  String get settingsSessionsAndDevices => '工作階段與裝置';

  @override
  String get settingsSessionsThisPhone => '此手機';

  @override
  String get settingsSignInAgain => '重新登入';

  @override
  String get settingsSignOutAfterCall => '通話結束後將登出。';

  @override
  String get settingsSignOutNotDeleted => '已登出。暫時無法從此裝置刪除已儲存的登入資訊。NeoPBX 會再試一次。';

  @override
  String get settingsSignOutPhone => '從此手機登出';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return '在重新登入之前，此手機將不再接收來自 $name 的來電。';
  }

  @override
  String get settingsSmartPaste => '智慧貼上';

  @override
  String get settingsSmartPasteHint => '剪貼簿中有電話號碼時，提供撥打或貼上選項。';

  @override
  String get settingsStaySignedIn => '保持登入';

  @override
  String get settingsStopTest => '停止';

  @override
  String get settingsTestMic => '測試麥克風';

  @override
  String get settingsTestSpeaker => '播放測試音';

  @override
  String get settingsTitle => '設定';

  @override
  String get settingsToneBright => '明亮';

  @override
  String get settingsToneChord => '和弦';

  @override
  String get settingsToneClassic => '經典';

  @override
  String get settingsToneSoft => '柔和';

  @override
  String settingsVersion(String version) {
    return '版本 $version';
  }

  @override
  String get settingsVibration => '震動';

  @override
  String get setupAudioText => '說些什麼。麥克風收到聲音時，音量條會移動。';

  @override
  String get setupAudioTitle => '測試音訊';

  @override
  String get setupMicAllow => '允許使用麥克風';

  @override
  String get setupMicAllowed => '已允許使用麥克風。';

  @override
  String get setupMicText => 'NeoPBX 需要麥克風才能撥打和接聽電話。僅在通話期間傳輸音訊。';

  @override
  String get setupNotificationsAllowed => '已允許通知。';

  @override
  String get setupNotificationsText => 'NeoPBX 使用通知提醒你接聽來電、查看訊息與語音信箱。';

  @override
  String get setupPlayTestSound => '播放測試音';

  @override
  String get setupSkip => '略過';

  @override
  String get setupStart => '開始';

  @override
  String setupStep(String current, String total) {
    return '第 $current 步，共 $total 步';
  }

  @override
  String get setupSystemText => '撥號鍵盤的通話將透過此電話系統撥出。你可以稍後在設定中新增其他系統。';

  @override
  String get setupSystemTitle => '選擇你的電話系統';

  @override
  String get signIn => '登入';

  @override
  String get signInAddressNotAllowed => '無法從您目前的位址連線到這個電話系統。';

  @override
  String get signInCode => '驗證碼';

  @override
  String get signInCodeText => '開啟你的驗證器 App，輸入它為這個電話系統顯示的六位數字。';

  @override
  String get signInCodeTitle => '輸入驗證碼';

  @override
  String get signInEnrolAccountNote => '繼續前請確認你信任這個電話系統。這支手機會登入建立該代碼的帳號。';

  @override
  String get signInEnrolCameraDenied => '請在手機設定中允許相機權限以掃描 QR 碼，或改為匯入設定檔。';

  @override
  String get signInEnrolCameraUnavailable => '這個裝置沒有可用的相機。請改為匯入設定檔。';

  @override
  String get signInEnrolConfirm => '登入這個電話系統';

  @override
  String get signInEnrolExpired => '這個設定代碼已過期或已使用。請在網頁主控台重新建立後再試一次。';

  @override
  String get signInEnrolInvalid => '該設定代碼或檔案無效。';

  @override
  String signInEnrolReplaceNote(String account) {
    return '這支手機上已有這個電話系統的 $account。繼續會取代該登入。';
  }

  @override
  String signInEnrolServer(String host) {
    return '電話系統：$host';
  }

  @override
  String get signInEnrolTitle => '確認設定';

  @override
  String get signInErrorUnknown => '發生錯誤。請再試一次。';

  @override
  String get signInImportFile => '匯入設定檔';

  @override
  String signInInviteAccount(String name, String username) {
    return '帳號：$name（$username）';
  }

  @override
  String get signInInviteInvalid => '此代碼無效。請向給你代碼的人索取新代碼。';

  @override
  String get signInInviteNeedsBrowser => '此電話系統需要第二重驗證，而此應用程式無法設定。請在瀏覽器中開啟連結設定密碼，然後在這裡登入。';

  @override
  String get signInInviteNote => '只有在這是你本人且你信任此電話系統時才繼續。接下來你將選擇登入方式。';

  @override
  String get signInInviteTitle => '你的邀請';

  @override
  String get signInMustEnrol => '你的電話系統要求先設定第二因素。請在網頁主控台設定，然後在這裡登入。';

  @override
  String get signInNoKeyring => '這台電腦沒有可安全保存登入資訊的鑰匙圈。請設定 GNOME Keyring 或 KWallet 後再試一次。';

  @override
  String get signInNoMethods => '這個電話系統未提供適用於此 App 的登入方式。';

  @override
  String get signInOtherAddress => '使用其他位址';

  @override
  String get signInPasskey => '用通行金鑰登入';

  @override
  String get signInPasskeyFailed => '用通行金鑰登入未成功。';

  @override
  String get signInPasskeyNone => '此手機上找不到此電話系統的通行金鑰。';

  @override
  String signInPresetServer(String host) {
    return '管理員已設定此伺服器：$host';
  }

  @override
  String signInProvider(String name) {
    return '使用 $name 登入';
  }

  @override
  String signInProviderFailed(String name) {
    return '透過 $name 的登入沒有完成。';
  }

  @override
  String signInProviderUnsupported(String name) {
    return '這個電話系統目前無法透過 $name 讓 App 登入。請用密碼登入，或詢問你的管理員。';
  }

  @override
  String get signInRecoverySaved => '我已儲存';

  @override
  String get signInRecoveryText => '如果遺失此手機，每個代碼可讓你登入一次。請妥善保管。它們只在此刻顯示。';

  @override
  String get signInRecoveryTitle => '儲存復原碼';

  @override
  String get signInScanQr => '掃描 QR 碼';

  @override
  String get signInSessionAfterCall => '你的工作階段已結束。請在這通電話結束後重新登入。';

  @override
  String get signInSessionEnded => '你的工作階段已在伺服器上結束，因此需要重新登入。';

  @override
  String get signInSessionMigrated => 'App 已更新登入方式，因此需要重新登入。';

  @override
  String get signInSessionNotSaved => '無法在此裝置上儲存新的登入。請解鎖裝置或其鑰匙圈，檢查儲存空間，然後重新登入。';

  @override
  String get signInSessionReused => '此登入的舊副本被使用了，為了安全已將其結束。請重新登入，並在會話中檢查是否有你不認識的裝置。';

  @override
  String get signInSessionUnknown => '此電話系統已不再識別此登入。請重新登入。';

  @override
  String get signInSetupNewPassword => '新密碼';

  @override
  String get signInSetupPasskey => '在此手機上使用密碼金鑰';

  @override
  String get signInSetupPasswordMismatch => '兩次輸入的密碼不一致。';

  @override
  String get signInSetupRepeatPassword => '再次輸入密碼';

  @override
  String get signInSetupSavePassword => '儲存密碼';

  @override
  String get signInSetupText => '從現在起你用它登入。其他人都不會知道，包括管理員。';

  @override
  String get signInSetupTitle => '選擇登入方式';

  @override
  String signInTitle(String name) {
    return '登入 $name';
  }

  @override
  String get signInUseAppCode => '使用 App 中的驗證碼';

  @override
  String get signInUseRecovery => '使用復原碼';

  @override
  String get signOut => '登出';

  @override
  String get speaker => '喇叭';

  @override
  String get speechMakeTranscript => '轉寫';

  @override
  String get speechMakeTranscriptAgain => '重新轉寫';

  @override
  String get speechSummaryPending => '正在撰寫摘要。';

  @override
  String get speechSummaryTitle => '摘要';

  @override
  String speechTranscriptFailed(String reason) {
    return '沒有逐字稿：$reason';
  }

  @override
  String get speechTranscriptPending => '正在製作逐字稿。';

  @override
  String get speechTranscriptSilent => '沒有人說話。';

  @override
  String get speechTranscriptTitle => '逐字稿';

  @override
  String get statusActive => '啟用';

  @override
  String get statusAvailable => '可接聽';

  @override
  String get statusAvailableDetail => '來電會在你的所有裝置上響鈴';

  @override
  String get statusAway => '離開';

  @override
  String get statusAwayDetail => '來電仍會響鈴，團隊會看到你不在';

  @override
  String statusChange(String status) {
    return '你的狀態：$status。變更狀態';
  }

  @override
  String get statusClear => '清除狀態';

  @override
  String get statusCustomTime => '選擇時間';

  @override
  String get statusDnd => '勿擾';

  @override
  String get statusDndDetail => '來電轉到語音信箱';

  @override
  String get statusDuration1h => '1小時';

  @override
  String get statusDuration2h => '2小時';

  @override
  String get statusDuration30m => '30分鐘';

  @override
  String get statusDuration4h => '4小時';

  @override
  String get statusDuration8h => '8小時';

  @override
  String get statusNoRingDetail => '來電不會在你的裝置上響鈴';

  @override
  String get statusRevertTo => '之後恢復為';

  @override
  String get statusSave => '儲存';

  @override
  String get statusTitle => '你的狀態';

  @override
  String statusUntilShort(String time) {
    return '至 $time';
  }

  @override
  String get stayChannel => '連線';

  @override
  String get stayConnecting => '正在連線';

  @override
  String stayMissed(String time) {
    return 'NeoPBX 曾被停止。自 $time 起來電沒有響鈴。';
  }

  @override
  String get stayOffline => '目前來電不會響鈴';

  @override
  String get stayOpenAgain => '開啟 NeoPBX 以重新連線。';

  @override
  String get stayReady => '可以接聽來電';

  @override
  String get staySetting => '為來電保持連線';

  @override
  String get staySettingText => '此應用程式沒有推播服務，因此會保持連線，關閉時也能響鈴。這會消耗電量。';

  @override
  String staySystemsAway(String names) {
    return '未連線到 $names';
  }

  @override
  String get stepUpCode => '應用程式中的驗證碼';

  @override
  String get stepUpCodeHint => '或你的某個恢復碼。';

  @override
  String get stepUpCodeRequired => '輸入驗證碼。';

  @override
  String get stepUpConfirm => '確認';

  @override
  String get stepUpFailed => '密碼或驗證碼錯誤。';

  @override
  String get stepUpMessage => '此更改需要再次輸入你的密碼。';

  @override
  String get stepUpPasskey => '使用通行金鑰';

  @override
  String get stepUpPasskeyFailed => '未成功。沒有 PIN 的安全金鑰還需要您的密碼。';

  @override
  String get stepUpPassword => '你的密碼';

  @override
  String get stepUpPasswordRequired => '輸入你的密碼。';

  @override
  String stepUpProvider(String name) {
    return '請在 $name 確認是你本人。這會在瀏覽器中開啟，之後你會回到 App。';
  }

  @override
  String get stepUpProviderContinue => '繼續';

  @override
  String stepUpProviderNoBrowser(String name) {
    return '此裝置上沒有瀏覽器能開啟 $name。請安裝或啟用瀏覽器後再試一次。';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name 已確認是你本人，但沒有說明你何時登入，因此 NeoPBX 無法接受。需要管理員讓 $name 傳送登入時間。';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name 沒有要求你重新登入，因此無法確認是你本人。請登出 $name，再在那裡重新登入，然後再試一次。';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return '你在 $name 以其他人的身分登入。請在那裡用你自己的帳號登入，然後再試一次。';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name 沒有確認是你本人。那裡的登入已被取消或拒絕。';
  }

  @override
  String get stepUpProviderSignedOut => '在此期間你已被登出。請重新登入，再進行一次變更。';

  @override
  String get stepUpProviderTooLate => '確認花了太久時間。請再試一次。';

  @override
  String stepUpProviderUnavailable(String name) {
    return '目前無法連線到 $name。請稍後再試。';
  }

  @override
  String get stepUpTitle => '確認是你本人';

  @override
  String get stop => '停止';

  @override
  String get systemsAdd => '新增電話系統';

  @override
  String systemsDetail(String name, String number) {
    return '$name，分機 $number';
  }

  @override
  String get systemsHeading => '電話系統';

  @override
  String get systemsSignedOut => '已登出';

  @override
  String get systemsTitle => '電話系統';

  @override
  String get tabsChat => '聊天';

  @override
  String get tabsContacts => '聯絡人';

  @override
  String get tabsFax => '傳真';

  @override
  String get tabsRecent => '最近';

  @override
  String tabsRecentCount(String count) {
    return '最近 ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return '最近，$count 通未接來電';
  }

  @override
  String get tabsTeam => '團隊';

  @override
  String get tabsVoicemail => '語音信箱';

  @override
  String get teamAllDepartments => '所有部門';

  @override
  String get teamChatAction => '聊天';

  @override
  String get teamDepartment => '部門';

  @override
  String get teamEmptyText => '你的同事及其狀態會顯示在這裡。';

  @override
  String get teamEmptyTitle => '沒有可顯示的同事';

  @override
  String get teamEveryone => '所有人';

  @override
  String teamExtensionLine(String number) {
    return '分機 $number';
  }

  @override
  String get teamFavourite => '最愛';

  @override
  String get teamFavouriteFailed => '無法儲存最愛。請重試。';

  @override
  String get teamFavourites => '最愛';

  @override
  String get teamFavouritesOnly => '僅顯示最愛';

  @override
  String get teamLoadFailed => '無法載入同事。';

  @override
  String get teamNobodyMatches => '團隊中沒有符合的項目。';

  @override
  String get teamNumbers => '號碼';

  @override
  String get teamPresenceOffline => '離線';

  @override
  String get teamPresenceOnCall => '通話中';

  @override
  String get teamPresenceOnHold => '保留中';

  @override
  String get teamPresenceRinging => '響鈴中';

  @override
  String get teamQueueBreak => '休息中';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state，無人等待';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state，$count 人等待';
  }

  @override
  String get teamSearch => '搜尋團隊';

  @override
  String get teamStatusCustom1 => '午餐';

  @override
  String get teamStatusCustom2 => '出差';

  @override
  String get teamStatusNote => '狀態';

  @override
  String get themeDark => '深色';

  @override
  String get themeLight => '淺色';

  @override
  String get today => '今天';

  @override
  String get undo => '復原';

  @override
  String get updateAllow => 'Android 會詢問一次是否允許 NeoPBX 安裝自己的更新。';

  @override
  String get updateAllowButton => '允許';

  @override
  String get updateBlocked => '此手機不允許更新。請詢問您的管理員。';

  @override
  String get updateBusy => '通話中或傳真傳送中無法更新。請稍後再試。';

  @override
  String get updateByAdmin => '由您的管理員更新此應用程式。';

  @override
  String updateDeveloper(String version) {
    return 'Android 未接受版本 $version：Google 尚未認識其開發人員。可在手機的開發人員選項中允許這類應用程式。';
  }

  @override
  String get updateInstall => '更新';

  @override
  String get updateInstallText => 'NeoPBX 會短暫關閉。之後來電會立即再次響鈴，即使您還沒開啟它。';

  @override
  String get updateLook => '尋找更新';

  @override
  String get updateLooking => '正在尋找更新…';

  @override
  String get updateNetwork => 'Android 無法檢查更新。請將手機連上網路後再試一次。';

  @override
  String get updateNoPackage => '新版本沒有適用於此裝置的套件。';

  @override
  String get updateNoSpace => '此手機空間不足，無法更新。';

  @override
  String get updateOtherApp => '安裝 NeoPBX 的應用程式也會更新它。';

  @override
  String get updateOwnBuild => '此副本不是由 NeoPBX 製作，因此不會收到更新。';

  @override
  String updateReady(String version) {
    return '版本 $version 已就緒。';
  }

  @override
  String get updateTitle => '更新';

  @override
  String get updateUpToDate => 'NeoPBX 已是最新版本。';

  @override
  String updateWaitsWifi(String version) {
    return '版本 $version 已推出。手機連上 Wi-Fi 後便會下載。';
  }

  @override
  String get updateWifiOnly => '僅透過 Wi-Fi 下載';

  @override
  String get username => '使用者名稱';

  @override
  String get voicemailAccessDenied => '你沒有權限檢視或變更此語音信箱。';

  @override
  String get voicemailActionFailed => '沒有成功。請再試一次。';

  @override
  String get voicemailActiveGreeting => '目前的問候語';

  @override
  String get voicemailAudioFailed => '無法播放錄音，請重試。';

  @override
  String get voicemailAudioOutput => '音訊輸出';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return '音訊輸出：$output';
  }

  @override
  String get voicemailBluetooth => '藍牙';

  @override
  String get voicemailBoxOff => '關閉：來電者無法留言';

  @override
  String get voicemailBoxPicker => '語音信箱';

  @override
  String get voicemailCallBack => '回撥';

  @override
  String get voicemailChatUnavailable => '無法開啟與這位同事的聊天。';

  @override
  String get voicemailColCaller => '來電者';

  @override
  String get voicemailColLength => '長度';

  @override
  String get voicemailColReceived => '收到時間';

  @override
  String get voicemailDelete => '刪除留言';

  @override
  String get voicemailDeletedDone => '留言已刪除。';

  @override
  String get voicemailDeliveryAttach => '附上錄音的郵件';

  @override
  String get voicemailDeliveryAttachDelete => '附上錄音的郵件，然後刪除錄音';

  @override
  String get voicemailDeliveryNone => '不寄郵件';

  @override
  String get voicemailDeliveryNotify => '附上連結的郵件';

  @override
  String get voicemailEarpiece => '聽筒';

  @override
  String get voicemailEmptyFiltered => '沒有符合篩選條件的留言。';

  @override
  String get voicemailEmptyText => '給你的留言和你可以收聽的信箱會顯示在這裡。';

  @override
  String get voicemailEmptyTitle => '沒有留言';

  @override
  String get voicemailFilterAll => '全部';

  @override
  String get voicemailFilterHeard => '已聽';

  @override
  String get voicemailFilterNew => '新留言';

  @override
  String get voicemailForward => '轉寄';

  @override
  String get voicemailForwardHint => '目標語音信箱會收到一份副本；本信箱保留留言。';

  @override
  String get voicemailForwardPick => '選擇語音信箱';

  @override
  String get voicemailForwardTitle => '轉寄留言';

  @override
  String voicemailForwardedDone(String box) {
    return '已將副本寄到 $box。';
  }

  @override
  String get voicemailGreetingBusy => '通話中';

  @override
  String get voicemailGreetingBusyHint => '在你正在進行另一通電話時播放。';

  @override
  String get voicemailGreetingByPhone => '以電話錄製';

  @override
  String get voicemailGreetingDefault => '預設提示音';

  @override
  String get voicemailGreetingDelete => '刪除問候語';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return '刪除問候語「$greeting」？將再次播放預設提示音。';
  }

  @override
  String get voicemailGreetingDeleteTitle => '刪除此問候語？';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return '問候語「$greeting」已刪除。';
  }

  @override
  String get voicemailGreetingName => '你的名字';

  @override
  String get voicemailGreetingNameHint => '在預設提示音中代替號碼念出。';

  @override
  String get voicemailGreetingRecordedState => '已錄製';

  @override
  String get voicemailGreetingTemporary => '暫時';

  @override
  String get voicemailGreetingTemporaryHint => '開啟期間取代其他問候語播放，例如休假時。';

  @override
  String get voicemailGreetingUnavailable => '無法接聽';

  @override
  String get voicemailGreetingUnavailableHint => '沒人接聽或沒有電話在線上時播放。';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return '問候語「$greeting」已儲存。';
  }

  @override
  String get voicemailGreetingUploadedState => '已上傳';

  @override
  String get voicemailGreetingsFailed => '無法載入問候語。';

  @override
  String get voicemailGroupAdmin => '語音信箱';

  @override
  String get voicemailGroupMenu => '撥入選單';

  @override
  String get voicemailGroupMenuDesc => '在電話上撥 *97，或從外部撥入並輸入語音信箱及其 PIN。';

  @override
  String get voicemailGroupTemporary => '暫時問候語';

  @override
  String get voicemailHeadphones => '耳機';

  @override
  String get voicemailLanguageDe => '德文';

  @override
  String get voicemailLanguageDefault => '與部門相同';

  @override
  String get voicemailLanguageEn => '英文';

  @override
  String get voicemailListFailed => '無法載入留言。';

  @override
  String get voicemailListen => '收聽';

  @override
  String get voicemailLoadFailed => '無法載入你的語音信箱。';

  @override
  String get voicemailLoadMore => '顯示更多';

  @override
  String get voicemailLockedUntil => '因 PIN 錯誤而鎖定，直到';

  @override
  String get voicemailMailAddressInvalid => '請輸入有效的電子郵件地址，或保持空白。';

  @override
  String get voicemailMarkHeard => '標為已聽';

  @override
  String get voicemailMarkNew => '標為新留言';

  @override
  String get voicemailMicDeniedText => 'NeoPBX 需要使用麥克風來錄製問候語。請在手機設定中為 NeoPBX 開啟麥克風，然後重試。';

  @override
  String voicemailNewCount(String count) {
    return '$count 則新留言';
  }

  @override
  String get voicemailNoBox => '你的帳戶沒有分機，因此沒有語音信箱。';

  @override
  String get voicemailNoForwardTargets => '沒有其他可轉寄的語音信箱。';

  @override
  String get voicemailPause => '暫停';

  @override
  String get voicemailPinAgain => '再次輸入相同的 PIN';

  @override
  String get voicemailPinChange => '變更 PIN…';

  @override
  String get voicemailPinChoose => '設定 PIN…';

  @override
  String get voicemailPinInvalid => '請輸入 4 到 12 位數字。';

  @override
  String get voicemailPinMismatch => '兩次輸入的 PIN 不一樣。';

  @override
  String get voicemailPinNew => '新 PIN';

  @override
  String get voicemailPinRules => '只能是數字，至少四位。重複數字、1234 這類連續數字和分機號碼會被拒絕。';

  @override
  String get voicemailPinSave => '儲存 PIN';

  @override
  String get voicemailPinSaved => 'PIN 已儲存。';

  @override
  String get voicemailPinSetHelp => '此語音信箱已設定 PIN。';

  @override
  String get voicemailPinUnsetHelp => '沒有 PIN 時，語音信箱只能從它自己的電話開啟。';

  @override
  String get voicemailPlay => '播放';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return '播放速度：$speed';
  }

  @override
  String get voicemailRecordAgain => '重新錄製';

  @override
  String voicemailRecordGreeting(String greeting) {
    return '錄製$greeting';
  }

  @override
  String get voicemailRecording => '正在錄製';

  @override
  String get voicemailScrubPosition => '留言播放位置';

  @override
  String get voicemailSelectMessage => '選擇一則留言以收聽並閱讀逐字稿。';

  @override
  String get voicemailSetDelivery => '新留言郵件';

  @override
  String get voicemailSetDeliveryHelp => '寄到下方的地址，否則寄到帳戶的地址。';

  @override
  String get voicemailSetEnabled => '來電者可以留言';

  @override
  String get voicemailSetEnabledHelp => '關閉：沒人能進入語音信箱，留言指示燈保持熄滅。';

  @override
  String get voicemailSetLanguage => '提示音語言';

  @override
  String get voicemailSetLanguageHelp => '來電者和撥入選單聽到的語言。';

  @override
  String get voicemailSetLocked => '鎖定';

  @override
  String get voicemailSetMailAddress => '郵件地址';

  @override
  String get voicemailSetMailAddressHelp => '留空：使用你帳戶的地址。';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => '在留言前念出來電者';

  @override
  String get voicemailSetPlayReceivedAt => '念出留言到達的時間';

  @override
  String get voicemailSetSkipPin => '從我自己的電話使用時不需 PIN';

  @override
  String get voicemailSetSkipPinHelp => '在你的任一裝置上撥 *97 會立即開啟語音信箱。';

  @override
  String get voicemailSetTakeUnanswered => '接收沒人接聽的來電';

  @override
  String get voicemailSetTakeUnansweredHelp => '當沒有轉接規則接收未接、忙線或找不到電話的來電時，來電會到這裡。';

  @override
  String get voicemailSetTemporary => '播放暫時問候語';

  @override
  String get voicemailSetTemporaryHelp => '來電者會聽到它，而不是其他問候語。';

  @override
  String get voicemailSetTemporaryMissing => '請先錄製或上傳暫時問候語。';

  @override
  String get voicemailSettingsChangedMeanwhile => '語音信箱設定在此期間已被變更。現在顯示目前的狀態；請再做一次你的變更。';

  @override
  String get voicemailSettingsSaved => '已儲存語音信箱設定。';

  @override
  String get voicemailStateHeard => '已聽';

  @override
  String get voicemailStateNew => '新留言';

  @override
  String get voicemailTabGreetings => '問候語';

  @override
  String voicemailTabNewLabel(String count) {
    return '語音信箱，$count 則新留言';
  }

  @override
  String get voicemailTabSettings => '設定';

  @override
  String get voicemailUnknownCaller => '不明來電者';

  @override
  String get voicemailUnlock => '解除鎖定';

  @override
  String get voicemailUnlocked => '鎖定已解除。';

  @override
  String get yesterday => '昨天';
}
