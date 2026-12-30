// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Japanese (`ja`).
class AppLocalizationsJa extends AppLocalizations {
  AppLocalizationsJa([String locale = 'ja']) : super(locale);

  @override
  String get addAddress => 'アドレス';

  @override
  String get addChecking => 'アドレスを確認中';

  @override
  String get addErrorAppTooOld => 'このアプリは電話システムに対して古すぎます。アプリを更新してからやり直してください。';

  @override
  String get addErrorCertificate => 'このアドレスの証明書が有効でないため、アプリは接続しません。';

  @override
  String get addErrorEmpty => '先にアドレスを入力してください。';

  @override
  String get addErrorHttp => 'アプリは https でのみ接続します。';

  @override
  String get addErrorInvalid => 'これはアドレスではありません。pbx.example.com のように入力してください。';

  @override
  String get addErrorNetwork => 'アドレスに接続できません。アドレスと接続を確認してください。';

  @override
  String get addErrorNotNeopbx => 'このアドレスで応答する NeoPBX はありません。';

  @override
  String get addErrorServerTooOld => 'この電話システムはアプリに対して古すぎます。管理者に更新を依頼してください。';

  @override
  String get addText => '電話システムのアドレスを入力してください。管理者に確認できます。';

  @override
  String get answer => '応答';

  @override
  String get askFirst => '先に確認';

  @override
  String get audio => 'オーディオ';

  @override
  String get backToCall => '通話に戻る';

  @override
  String get barSettings => '設定';

  @override
  String barSystem(String name) {
    return '電話システム: $name。切り替え';
  }

  @override
  String get call => '発信';

  @override
  String get callActionNotSent => '実行できませんでした。サーバーに接続できません。';

  @override
  String callAddBusy(String name) {
    return '$nameは通話中です';
  }

  @override
  String callAddDeclined(String name) {
    return '$nameが拒否しました';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$nameは応答しませんでした';
  }

  @override
  String get callAddNow => '通話に追加';

  @override
  String get callAddPerson => '人を追加';

  @override
  String callAddRinging(String name) {
    return '$name で着信中…';
  }

  @override
  String get callAddTitle => '通話に人を追加';

  @override
  String callAddUnavailable(String name) {
    return '$nameに連絡できませんでした';
  }

  @override
  String callAnd(String first, String second) {
    return '$firstと$second';
  }

  @override
  String get callControls => '通話の操作';

  @override
  String callDoorCamera(String name) {
    return '$name のカメラ';
  }

  @override
  String get callDoorNotOpened => 'ドアを開けられませんでした。もう一度お試しください。';

  @override
  String get callDoorOpen => 'ドアを開ける';

  @override
  String get callDoorOpened => 'ドアを開けました';

  @override
  String callElsewhereOnDevice(String device) {
    return '$device で通話中';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return '通話を引き継げませんでした。$device のままです。';
  }

  @override
  String get callElsewhereTakeHere => 'ここで受ける';

  @override
  String get callElsewhereTaking => '通話を引き継いでいます…';

  @override
  String get callEmergencyMayNotBeOut => '緊急通報が発信されていない可能性があります。できれば別の電話を使ってください。引き続き試行しています。';

  @override
  String get callEmergencyNotPlaced => '緊急通報は発信されませんでした。別の電話を使ってください。';

  @override
  String get callEmergencyOpen => '電話アプリを開く';

  @override
  String get callEmergencyText => '緊急通報番号は NeoPBX ではなく、端末の標準の電話アプリから発信します。';

  @override
  String get callEmergencyThroughPbx => 'この端末には電話アプリがないため、緊急通報は NeoPBX を通して発信されます。';

  @override
  String get callEmergencyTitle => '緊急通報';

  @override
  String get callEmergencyUsePhone => '緊急通報はまだ発信されていません。できれば別の電話を使ってください。';

  @override
  String callEmergencyWaiting(String seconds) {
    return '接続を待っています、残り $seconds 秒';
  }

  @override
  String get callEndAnsweredElsewhere => '別のデバイスで応答されました。';

  @override
  String get callEndBusy => '話し中でした。';

  @override
  String get callEndDeclined => '通話が拒否されました。';

  @override
  String get callEndFailed => '通話に失敗しました。';

  @override
  String get callEndLocal => '通話を終了しました。';

  @override
  String get callEndMicrophone => '通話にはマイクが必要です。';

  @override
  String get callEndMoved => '別のデバイスに移動';

  @override
  String get callEndNetwork => '接続が切れました。';

  @override
  String get callEndNoAnswer => '誰も応答しませんでした。';

  @override
  String get callEndNotFound => 'この番号は存在しません。';

  @override
  String get callEndRemote => '相手が電話を切りました。';

  @override
  String get callEndTransferred => '通話は転送されました。';

  @override
  String get callEndUnavailable => '誰にもつながりませんでした。';

  @override
  String get callErrorDeviceLimit => '使えるデバイスの上限に達しています。設定の「自分のデバイス」から 1 台削除してください。';

  @override
  String get callErrorNetwork => 'サーバーに接続できません。';

  @override
  String get callErrorNoExtension => 'アカウントにまだ内線番号がありません。管理者に依頼してください。';

  @override
  String get callErrorRegistrationRefused => '電話システムがサインインを拒否しました。';

  @override
  String get callErrorSignedOut => 'サインアウトされました。着信を受けるには再度サインインしてください。';

  @override
  String callFaxIn(String box) {
    return '着信ファクス、$box';
  }

  @override
  String callFaxOut(String box) {
    return '発信ファクス、$box';
  }

  @override
  String callFaxPage(String page) {
    return '$page ページ';
  }

  @override
  String get callFaxTaken => 'ファクスはあなたのファクスボックスに届きます。';

  @override
  String get callFindColleague => '同僚を検索';

  @override
  String get callHandOver => '引き渡す';

  @override
  String callHandOverTo(String name, String target) {
    return '$name を $target に引き渡す';
  }

  @override
  String get callHangUp => '通話終了';

  @override
  String get callHangupDropped => 'この端末では通話を終了しましたが、終了はサーバーに届きませんでした。相手はまだ接続中の可能性があります。';

  @override
  String get callHangupNotSent => 'この端末では通話を終了しましたが、相手はまだ接続中の可能性があります。サーバーが復帰しだい終了を送信します。';

  @override
  String get callHangupSent => '通話の終了がサーバーに届きました。';

  @override
  String get callHereNow => 'この通話は今ここにあります';

  @override
  String get callHoldAnswer => '保留して応答';

  @override
  String callIncomingFrom(String name) {
    return '$name からの着信';
  }

  @override
  String callIncomingOn(String line) {
    return '$line への着信';
  }

  @override
  String get callJoin => '統合';

  @override
  String get callKeyOffOnHold => '保留を解除すると使えます';

  @override
  String get callKeyOffReconnecting => '通話が復帰すると再び使えます';

  @override
  String get callKeyOffTwoCalls => '通話が1件のときに使えます。先にもう一方を統合するか終了してください';

  @override
  String get callKeyOffUntilAnswered => '通話がつながると使えます';

  @override
  String get callKeyUnconfirmed => 'キーパッドでの入力が相手に届いていない可能性があります。';

  @override
  String callMicChanged(String name) {
    return 'マイクを $name に切り替えました';
  }

  @override
  String get callMicChangedUnnamed => 'マイクをコンピューターの既定に切り替えました';

  @override
  String get callMicMissing => 'マイクがオフです。相手にはあなたの声が聞こえません。';

  @override
  String get callMicOpen => '電話の設定を開く';

  @override
  String get callMicText => 'NeoPBX で通話するにはマイクが必要です。電話の設定で NeoPBX のマイクをオンにしてから戻ってください。';

  @override
  String get callMicTitle => 'マイクを許可';

  @override
  String get callMicTurnOn => 'マイクをオンにする';

  @override
  String get callMove => 'この通話を移動';

  @override
  String get callMoveBack => 'この電話に戻す';

  @override
  String get callMoveCall => '通話を移動';

  @override
  String callMoveDone(String device) {
    return '通話を $device に移しました。';
  }

  @override
  String get callMoveFailed => '通話を移せませんでした。ここに残ります。';

  @override
  String callMoveFailedBusy(String device) {
    return '$device は話し中です。通話はここに残ります。';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device が拒否しました。通話はここに残ります。';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device が応答しませんでした。通話はここに残ります。';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return '$device で 1 が押されませんでした。通話はここに残ります。';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device に接続できません。通話はここに残ります。';
  }

  @override
  String get callMoveMobile => '自分の携帯電話';

  @override
  String get callMoveNone => 'ほかのデバイスはどれも接続されていません。';

  @override
  String callMoveRinging(String device) {
    return '$device で呼び出し中…';
  }

  @override
  String get callNoise => 'ノイズ抑制';

  @override
  String callNowOn(String device) {
    return '現在 $device';
  }

  @override
  String callOnHold(String time) {
    return '保留中 $time';
  }

  @override
  String get callPermAllow => '許可';

  @override
  String get callPermBluetoothReason => 'ヘッドセットに通話音声を送るため、NeoPBX に Bluetooth の権限が必要です。';

  @override
  String get callPermMicReason => '相手に声を届けるため、NeoPBX にマイクの権限が必要です。';

  @override
  String get callPermNotificationsReason => 'ロック画面で着信を表示するため、NeoPBX に通知の権限が必要です。';

  @override
  String get callQualityFair => '接続はまずまず';

  @override
  String callQualityLine(String level, String reason) {
    return '$level：$reason';
  }

  @override
  String get callQualityPoor => '接続が不安定';

  @override
  String get callQualityReasonJitter => '遅延のばらつき (ジッター)';

  @override
  String get callQualityReasonLatency => '遅延が大きい';

  @override
  String get callQualityReasonNoAudio => '音声が届いていない';

  @override
  String get callQualityReasonPacketLoss => 'パケットロスが多い';

  @override
  String callReconnecting(String seconds) {
    return '再接続中、$seconds 秒';
  }

  @override
  String get callReply => 'メッセージで返信';

  @override
  String get callReplyBusy => '別の通話中です。メッセージを残してください。';

  @override
  String get callReplyChat => 'チャットでメッセージを送ってもらえますか?';

  @override
  String get callReplyLater => '数分後にかけ直します。';

  @override
  String get callReplyOwn => 'または自分で入力';

  @override
  String get callReplySend => '送信して拒否';

  @override
  String callReplyTitle(String name) {
    return '$name に返信';
  }

  @override
  String get callResume => '再開';

  @override
  String get callRouteCar => '車載オーディオ';

  @override
  String get callRouteWired => '有線ヘッドセット';

  @override
  String get callSecondCall => '2 件目の着信';

  @override
  String get callSendNow => '今すぐ転送';

  @override
  String get callSendVoicemail => 'ボイスメールに転送';

  @override
  String get callStateConnecting => '接続中';

  @override
  String get callStateDialing => '発信中';

  @override
  String get callStateRemoteHeld => '相手が保留中';

  @override
  String get callStateRingingOut => '呼び出し中';

  @override
  String get callSwap => '切り替え';

  @override
  String get callSystemInCall => '通話中';

  @override
  String get callSystemIncoming => '着信';

  @override
  String get callSystemIncomingVideo => 'ビデオ通話の着信';

  @override
  String get callSystemMuted => 'ミュート中';

  @override
  String get callSystemOnHold => '保留中';

  @override
  String get callSystemOnHoldMuted => '保留中、ミュート中';

  @override
  String get callTakeFax => 'ファクスとして受ける';

  @override
  String get callTonesSent => '送信したトーン';

  @override
  String get callTransfer => '転送';

  @override
  String callTransferDone(String name, String target) {
    return '$name は $target とつながりました';
  }

  @override
  String callTransferSent(String name, String target) {
    return '$name を $target に転送中';
  }

  @override
  String callTransferTitle(String name) {
    return '$name を転送';
  }

  @override
  String get callVideo => 'ビデオ';

  @override
  String get callWeak => '弱い接続';

  @override
  String get callWeakDelay => '接続が弱い: 声が遅れて届いています';

  @override
  String get callWeakNote => '接続が弱い: ネットワークで音声が途切れています';

  @override
  String callWith(String name) {
    return '$name との通話';
  }

  @override
  String get cancel => 'キャンセル';

  @override
  String get carAddPerson => '相手を追加';

  @override
  String get carAddTo => '通話に追加';

  @override
  String get carAnswer => '応答';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => '対応可能';

  @override
  String get carAway => '離席中';

  @override
  String get carCall => '発信';

  @override
  String get carCallBack => '折り返す';

  @override
  String carCalledLine(String line) {
    return '$line への着信';
  }

  @override
  String get carCalling => '発信中';

  @override
  String get carContacts => '連絡先';

  @override
  String get carDecline => '拒否';

  @override
  String get carDelete => '削除';

  @override
  String get carDiscordChannels => 'Discord チャンネル';

  @override
  String get carDoNotDisturb => '応答不可';

  @override
  String get carEmptyRoom => 'ルームには誰もいません';

  @override
  String get carFavourites => 'お気に入り';

  @override
  String get carHangUp => '通話終了';

  @override
  String carHeldCall(String name) {
    return '$name、保留中';
  }

  @override
  String get carHold => '保留';

  @override
  String get carInUse => '使用中';

  @override
  String get carIncoming => '着信';

  @override
  String get carIncomingCall => '着信';

  @override
  String get carLockedText => '駐車したら NeoPBX のロックを解除してください。';

  @override
  String get carLockedTitle => 'NeoPBX はロックされています';

  @override
  String get carLoggedIn => 'ログイン中';

  @override
  String get carLoggedOut => 'ログアウト中';

  @override
  String get carMarkHeard => '再生済みにする';

  @override
  String get carMarkNew => '新着にする';

  @override
  String get carMeetingLocked => 'ロック中';

  @override
  String get carMeetings => '会議とルーム';

  @override
  String get carMicrophoneText => 'NeoPBX はマイクを使用できません。駐車したら設定で許可してください。';

  @override
  String get carMissed => '不在着信';

  @override
  String get carMore => 'その他';

  @override
  String get carMute => 'ミュート';

  @override
  String get carMuted => 'ミュート中';

  @override
  String get carNeedsPin => 'PIN が必要です';

  @override
  String get carNewMessage => '新着';

  @override
  String get carNoCalls => '通話はまだありません';

  @override
  String get carNoColleagues => '同僚はいません';

  @override
  String get carNoContacts => '連絡先はありません';

  @override
  String get carNoFavourites => 'お気に入りはまだありません';

  @override
  String get carNoMeetings => '今日の会議はありません';

  @override
  String get carNoNumber => '番号なし';

  @override
  String get carNoPhoneOnline => 'オンラインの電話なし';

  @override
  String get carNoQueues => 'どのキューにも参加していません';

  @override
  String get carNoVoicemail => 'ボイスメールはありません';

  @override
  String get carNotByPhone => '電話では参加不可';

  @override
  String get carOffline => 'オフライン';

  @override
  String get carOfflineText => 'ネットワークがありません。NeoPBX は自動で再接続します。';

  @override
  String get carOnCall => '通話中';

  @override
  String get carOnHold => '保留中';

  @override
  String get carOtherCalls => 'その他の通話';

  @override
  String get carOutgoing => '発信';

  @override
  String carPeopleInRoom(String count) {
    return 'ルームに $count 人';
  }

  @override
  String get carPhoneSystem => '電話システム';

  @override
  String get carPlay => '再生';

  @override
  String get carQueues => 'キュー';

  @override
  String get carRecent => '履歴';

  @override
  String get carReconnecting => '再接続中';

  @override
  String get carResume => '再開';

  @override
  String get carRinging => '呼び出し中';

  @override
  String get carRooms => '会議室';

  @override
  String get carRunningNow => '開催中';

  @override
  String get carSignedOutText => '駐車したら NeoPBX にサインインしてください。';

  @override
  String get carSignedOutTitle => 'サインインしていません';

  @override
  String carStartsAt(String time) {
    return '$time に開始';
  }

  @override
  String get carStatus => 'ステータス';

  @override
  String get carStop => '停止';

  @override
  String get carSwap => '切り替え';

  @override
  String get carTalking => '通話中';

  @override
  String get carTeam => 'チーム';

  @override
  String get carToday => '今日';

  @override
  String get carTransfer => '転送';

  @override
  String get carTransferTo => '転送先';

  @override
  String get carUnmute => 'ミュート解除';

  @override
  String get carUnreachableText => '電話システムが応答しません。NeoPBX は自動で再試行します。';

  @override
  String get carVoicemail => 'ボイスメール';

  @override
  String carWaiting(String count) {
    return '$count 件待機中';
  }

  @override
  String get carYourRoom => 'あなたのルーム';

  @override
  String get chatActionFailed => '操作に失敗しました。再試行してください。';

  @override
  String get chatAddMember => '追加';

  @override
  String get chatAddPeople => 'メンバーを追加';

  @override
  String get chatAttach => 'ファイルを添付';

  @override
  String get chatAttachedFiles => '添付ファイル';

  @override
  String get chatBackToList => '会話一覧に戻る';

  @override
  String get chatCameraOff => 'NeoPBX のカメラがオフになっています。スマートフォンの設定で NeoPBX のカメラをオンにしてから、もう一度お試しください。';

  @override
  String get chatCameraUnavailable => 'この端末ではカメラを利用できません。';

  @override
  String get chatCancelEdit => '編集を中止';

  @override
  String get chatCancelReply => '返信を中止';

  @override
  String get chatChooseFile => 'ファイルを選択';

  @override
  String get chatChooseMembers => 'メンバーを選択';

  @override
  String get chatChoosePerson => '相手を選択';

  @override
  String get chatChoosePhoto => '写真を選択';

  @override
  String get chatClose => '対応済みにする';

  @override
  String get chatCloseText => '対応中の一覧から外れます。相手から新しいメッセージが届くと新しい会話が始まります。';

  @override
  String chatCloseTitle(String title) {
    return '$title を対応済みにしますか？';
  }

  @override
  String get chatClosedDone => '会話を対応済みにしました。';

  @override
  String get chatClosedNotice => 'この会話は対応済みです。返信するには再開してください。';

  @override
  String get chatContactOptedOut => '受信停止中（STOP）';

  @override
  String get chatConversationActions => '会話の操作';

  @override
  String get chatConversations => '会話';

  @override
  String get chatCopied => 'クリップボードにコピーしました';

  @override
  String get chatCopy => 'コピー';

  @override
  String get chatDayToday => '今日';

  @override
  String get chatDayYesterday => '昨日';

  @override
  String get chatDecline => '辞退する';

  @override
  String get chatDelete => '削除';

  @override
  String get chatDeleteMessage => 'メッセージを削除';

  @override
  String get chatDeleteMessageText => 'メッセージが削除されたことは会話の全員に表示されます。本文とファイルは消去されます。';

  @override
  String get chatDeleteMessageTitle => 'このメッセージを削除しますか？';

  @override
  String get chatDeleteText => 'この会話のすべてのメッセージとファイルが全員から削除されます。';

  @override
  String chatDeleteTitle(String title) {
    return '$title を削除しますか？';
  }

  @override
  String get chatDeliveryDelivered => '配信済み';

  @override
  String get chatDeliveryFailed => '未配信';

  @override
  String get chatDeliveryQueued => '送信待ち';

  @override
  String get chatDeliverySent => '送信済み';

  @override
  String get chatDepartment => '部署';

  @override
  String get chatDepartmentConversation => '部署の全員';

  @override
  String chatDraftPrefix(String text) {
    return '下書き: $text';
  }

  @override
  String get chatEdit => '編集';

  @override
  String get chatEdited => '編集済み';

  @override
  String get chatEditing => 'メッセージを編集中';

  @override
  String get chatEmptyText => '同僚とのチャットや外部からのメッセージがここに表示されます。';

  @override
  String get chatEmptyTitle => 'まだ会話はありません';

  @override
  String get chatExtension => '内線';

  @override
  String get chatFileOpenFailed => 'ファイルを開けませんでした。';

  @override
  String chatFileTooLarge(String max) {
    return 'ファイルが $max を超えています。';
  }

  @override
  String get chatFileTypeNotAllowed => 'このファイル形式は許可されていません。';

  @override
  String chatFilesCount(String count) {
    return 'ファイル: $count 件';
  }

  @override
  String chatFilesLimit(String max) {
    return '1件のメッセージに添付できるファイルは最大 $max 件です。';
  }

  @override
  String get chatForbidden => 'この操作の権限がありません。';

  @override
  String get chatGroupTitle => 'グループ名';

  @override
  String get chatLeave => '退出';

  @override
  String get chatLeaveText => 'このグループとメッセージは表示されなくなります。';

  @override
  String chatLeaveTitle(String title) {
    return '$title を退出しますか？';
  }

  @override
  String get chatLinkOpenFailed => 'リンクを開けませんでした。';

  @override
  String get chatLoadFailed => 'チャットを読み込めませんでした。';

  @override
  String get chatLoadOlder => '以前のメッセージを読み込む';

  @override
  String get chatLoadingConversations => '会話を読み込み中。';

  @override
  String get chatLoadingMembers => 'メンバーを読み込み中。';

  @override
  String get chatLoadingMessages => 'メッセージを読み込み中。';

  @override
  String get chatLoadingPeople => 'ユーザーを読み込み中。';

  @override
  String chatLost(String title) {
    return '会話 $title を表示できなくなりました。';
  }

  @override
  String get chatMakeAdmin => '管理者にする';

  @override
  String get chatMakeMember => 'メンバーにする';

  @override
  String get chatMakeOwner => 'グループを引き継ぐ';

  @override
  String chatMemberActions(String name) {
    return '$name の操作';
  }

  @override
  String get chatMembers => 'メンバー';

  @override
  String chatMembersCount(String count) {
    return 'メンバー: $count 人';
  }

  @override
  String get chatMembersFailed => 'メンバーを読み込めませんでした。';

  @override
  String chatMembersTitle(String title) {
    return '$title のメンバー';
  }

  @override
  String get chatMessageActions => 'メッセージの操作';

  @override
  String get chatMessageDeleted => 'このメッセージは削除されました。';

  @override
  String chatMessageTo(String title) {
    return '$title へのメッセージ';
  }

  @override
  String chatMessagesLabel(String title) {
    return '$title とのメッセージ';
  }

  @override
  String get chatMessagesMatching => 'メッセージ';

  @override
  String get chatMute => 'ミュート';

  @override
  String get chatMuted => 'ミュート中です。メンションされたときのみ通知されます。';

  @override
  String get chatNew => '新しい会話';

  @override
  String get chatNewDirect => '1 対 1';

  @override
  String get chatNewGroup => 'グループ';

  @override
  String get chatNewKind => '会話の種類';

  @override
  String get chatNewMessage => '新しいメッセージ';

  @override
  String chatNewMessageFrom(String name) {
    return '$name からの新着メッセージ';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => '新しい会話';

  @override
  String get chatNoConversation => '会話が開かれていません';

  @override
  String get chatNoConversationsFiltered => '一致する会話がありません。';

  @override
  String get chatNoMembers => 'メンバーがいません。';

  @override
  String get chatNoMessages => 'メッセージはまだありません。最初のメッセージを書きましょう。';

  @override
  String get chatNoPeople => 'チャットできる相手がまだいません。';

  @override
  String get chatNoPeopleFound => '一致する相手がいません。';

  @override
  String get chatNoPermission => 'この操作を行う権限がありません。管理者に依頼してください。';

  @override
  String get chatNoSmsNumbers => 'SMS を受信できる番号がまだありません。';

  @override
  String get chatNotificationChannel => 'チャットメッセージ';

  @override
  String get chatNotificationMarkRead => '既読にする';

  @override
  String get chatNotificationReply => '返信';

  @override
  String get chatNotificationReplyHint => '返信を入力';

  @override
  String get chatNumbersFailed => 'SMS 番号を読み込めませんでした。';

  @override
  String chatOfferedTo(String name) {
    return '$name に提示中';
  }

  @override
  String get chatOfferedToYou => 'あなたに提示中';

  @override
  String get chatOffline => 'オフライン';

  @override
  String get chatOfflineQueued => '接続を待機中';

  @override
  String get chatOnline => 'オンライン';

  @override
  String get chatOpen => '開く';

  @override
  String get chatOpenFile => 'ファイルを開く';

  @override
  String get chatPeopleFailed => 'ユーザーを読み込めませんでした。';

  @override
  String chatPersonInfo(String name) {
    return '$name の詳細';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'この写真から位置情報を削除できませんでした。JPEGまたはPNGとして保存するか、$chooseFileを使用してください。';
  }

  @override
  String get chatPick => '一覧から会話を選んでください。';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'クイック返信';

  @override
  String get chatReadOnlyNotice => '返信するにはこの会話を引き受けてください。';

  @override
  String chatRemoveFile(String name) {
    return '$name を削除';
  }

  @override
  String get chatRemoveMember => '削除';

  @override
  String get chatRemoveMemberText => 'このユーザーはグループとメッセージを見られなくなります。';

  @override
  String chatRemoveMemberTitle(String name) {
    return '$name を削除しますか？';
  }

  @override
  String get chatRename => '名前を変更';

  @override
  String get chatRenameTitle => 'グループ名を変更';

  @override
  String get chatReopen => '再開';

  @override
  String get chatReply => '返信';

  @override
  String chatReplyingTo(String name) {
    return '$name への返信';
  }

  @override
  String get chatRetry => '再試行';

  @override
  String get chatRoleAdmin => '管理者';

  @override
  String get chatRoleMember => 'メンバー';

  @override
  String get chatRoleOwner => 'オーナー';

  @override
  String get chatSaveEdit => '保存';

  @override
  String get chatSaveFile => 'ファイルを保存';

  @override
  String get chatSearchConversations => '会話を検索';

  @override
  String get chatSearchPeople => 'ユーザーを検索';

  @override
  String get chatSeen => '既読';

  @override
  String get chatSend => '送信';

  @override
  String get chatSendFailed => 'メッセージを送信できませんでした。';

  @override
  String get chatSending => '送信中';

  @override
  String get chatShowAll => 'すべて';

  @override
  String get chatShowClosed => '完了';

  @override
  String get chatShowExternal => '顧客';

  @override
  String get chatShowLabel => '表示';

  @override
  String get chatShowMine => '自分';

  @override
  String get chatShowTeam => 'チーム';

  @override
  String get chatShowWaiting => '待機中';

  @override
  String get chatSignedOut => 'メッセージの閲覧と送信には再度サインインしてください。';

  @override
  String get chatSmsFirstMessage => '最初のメッセージ';

  @override
  String get chatSmsFrom => '送信元番号';

  @override
  String get chatSmsTo => '宛先番号';

  @override
  String get chatSmsToHint => 'ダイヤルする形式で入力（例: 030 23125821）。';

  @override
  String chatSmsVia(String number) {
    return '$number への SMS';
  }

  @override
  String get chatSomeone => '不明なユーザー';

  @override
  String get chatStart => '開始';

  @override
  String get chatStartFailed => '会話を開始できませんでした。';

  @override
  String get chatStateActive => '対応中';

  @override
  String get chatStateClosed => '完了';

  @override
  String get chatStateWaiting => '待機中';

  @override
  String chatSystemClosed(String name) {
    return '$name が会話を対応済みにしました。';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return '$days 日間メッセージがなかったため閉じられました。';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name がメッセージ受信を再開しました。';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name がメッセージ受信の停止を希望しました。';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name がグループ $title を作成しました。';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name がグループ名を $title に変更しました。';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name が $member を追加しました。';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name がグループを退出しました。';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name が $member を削除しました。';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name が $member を管理者にしました。';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name が $member をメンバーにしました。';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name がグループを $member に引き継ぎました。';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name が会話を再開しました。';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name が会話を引き受けました。';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name が会話を $to へ戻しました。';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name が会話を $to へ引き継ぎました。';
  }

  @override
  String get chatSystemVisitorEnded => '担当者が訪問者のチャットを終了しました。';

  @override
  String get chatSystemVisitorLeft => '訪問者がチャットを終了しました。';

  @override
  String get chatSystemVisitorMissed => '時間内に誰も応答しませんでした。訪問者にはメッセージを残すよう案内しました。';

  @override
  String get chatSystemVisitorOfflineMessage => '対応できる担当者がいない間に、訪問者がメッセージを残しました。';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => '担当する';

  @override
  String get chatTakePhoto => '写真を撮る';

  @override
  String chatTakenBy(String name) {
    return '担当: $name';
  }

  @override
  String get chatTeamArchived => 'バックアップ先にアーカイブ';

  @override
  String chatTooLong(String max) {
    return 'メッセージが $max 文字を超えています。';
  }

  @override
  String get chatTranscriptHint => 'メールを送らない場合は空のままにしてください。';

  @override
  String get chatTranscriptTo => '会話の記録をメール送信する宛先';

  @override
  String get chatTransfer => '引き継ぐ';

  @override
  String chatTransferBack(String name) {
    return '$name に戻す（最初に応答した担当者が引き受けます）';
  }

  @override
  String get chatTransferFailed => '会話を引き継げませんでした。';

  @override
  String chatTransferTitle(String title) {
    return '$title を引き継ぐ';
  }

  @override
  String chatTypingMany(String count) {
    return '入力中: $count 人';
  }

  @override
  String chatTypingOne(String name) {
    return '$name が入力中です。';
  }

  @override
  String get chatUnmute => 'ミュート解除';

  @override
  String get chatUploadFailed => 'ファイルをアップロードできませんでした。';

  @override
  String chatUploading(String percent) {
    return 'アップロード中、$percent%';
  }

  @override
  String get chatWriteMessage => 'メッセージを入力';

  @override
  String get chatYou => 'あなた';

  @override
  String chatYouNamed(String name) {
    return '$name（自分）';
  }

  @override
  String get close => '閉じる';

  @override
  String get commonBack => '戻る';

  @override
  String get commonContinue => '続行';

  @override
  String get commonCopied => 'クリップボードにコピーしました';

  @override
  String get commonDone => '完了';

  @override
  String get commonLoading => '読み込み中...';

  @override
  String get commonNobodyMatches => '一致する人はいません。';

  @override
  String get commonNone => 'なし';

  @override
  String get commonOff => 'オフ';

  @override
  String get commonOn => 'オン';

  @override
  String get commonReadOnlyPage => 'このページは表示できますが、変更はできません。';

  @override
  String get commonRefresh => '更新';

  @override
  String get commonRetry => '再試行';

  @override
  String get commonToday => '今日';

  @override
  String get commonYesterday => '昨日';

  @override
  String get contactKindFax => 'FAX';

  @override
  String get contactKindHome => '自宅';

  @override
  String get contactKindMobile => '携帯';

  @override
  String get contactKindOther => 'その他';

  @override
  String get contactKindWork => '勤務先';

  @override
  String get contactsCompany => '会社';

  @override
  String get contactsEmail => 'メール';

  @override
  String get contactsEmptyText => '電話システムの電話帳の連絡先がここに表示されます。';

  @override
  String get contactsEmptyTitle => '連絡先はまだありません';

  @override
  String get contactsLoadFailed => '電話帳を読み込めませんでした。';

  @override
  String contactsMoreThanShown(String count) {
    return '最初の $count 件を表示しています。ほかは検索してください。';
  }

  @override
  String get contactsNoMatch => '検索に一致するものはありません。';

  @override
  String get contactsNotFound => '連絡先が見つかりません';

  @override
  String get contactsOnPhone => 'この端末内';

  @override
  String get contactsPermissionAllow => '連絡先を許可';

  @override
  String get contactsPermissionDeniedText => '端末の設定で連絡先へのアクセスがオフになっています。連絡先はこの端末内にとどまり、アップロードされることはありません。';

  @override
  String get contactsPermissionText => 'NeoPBX はこの端末内でのみ連絡先を読み取り、アップロードすることはありません。';

  @override
  String get contactsPermissionTitle => 'この端末の連絡先';

  @override
  String get contactsPersonal => '個人';

  @override
  String get contactsPhoneEmptyText => '端末のアドレス帳にある電話番号付きの連絡先がここに表示されます。';

  @override
  String get contactsPhoneEmptyTitle => 'この端末に連絡先はありません';

  @override
  String get contactsPhonebook => '電話帳';

  @override
  String get contactsSearch => '連絡先を検索';

  @override
  String get contactsSourceCompany => '会社の電話帳';

  @override
  String get contactsSourcePersonal => '個人の電話帳';

  @override
  String get dayFriday => '金曜日';

  @override
  String get dayMonday => '月曜日';

  @override
  String get daySaturday => '土曜日';

  @override
  String get daySunday => '日曜日';

  @override
  String get dayThursday => '木曜日';

  @override
  String get dayTuesday => '火曜日';

  @override
  String get dayWednesday => '水曜日';

  @override
  String get decline => '拒否';

  @override
  String get deleteLabel => '削除';

  @override
  String get desktopAppLockHint => 'Windows Hello、Touch ID またはコンピューターのパスワードでアプリを開くことをロックします。着信と通知は引き続き表示されます。';

  @override
  String get desktopAppLockUnavailable => 'まずこのコンピューターで Windows Hello または Touch ID を設定してください。';

  @override
  String get desktopCallPageAnswered => '応答したとき';

  @override
  String desktopCallPageHint(String number) {
    return '発信者の番号が入る位置に $number を含む Web アドレス。例: 顧客システムの検索。何も開かない場合は空欄にします。';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'https:// で始まり、$number を 1 回だけ含む Web アドレスを入力してください。';
  }

  @override
  String get desktopCallPageRinging => '着信時';

  @override
  String get desktopCallPageTitle => '着信用のページ';

  @override
  String get desktopClearSearch => '検索をクリア';

  @override
  String get desktopCloseToTray => '閉じても動作を続ける';

  @override
  String get desktopDock => 'ドッキング';

  @override
  String get desktopDockMainScreen => 'メイン画面';

  @override
  String desktopDockScreen(String number) {
    return '画面 $number';
  }

  @override
  String get desktopDockToEdge => '画面の端にドッキング';

  @override
  String get desktopDockWhere => 'NeoPBX をどこにドッキングしますか？';

  @override
  String get desktopDockWhereText => 'この画面の両側に別のモニターがあります。画面と端を選んでください。';

  @override
  String get desktopEnrolAccountNote => '続行する前に、この電話システムを信頼できることを確認してください。このコンピューターはコードを作成したアカウントでサインインします。';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'このコンピューターは既にこの電話システムに $account でサインインしています。続行するとそのサインインが置き換えられます。';
  }

  @override
  String get desktopFaxBackgroundOff => '印刷物は NeoPBX を開くまで印刷キューで待機します。';

  @override
  String get desktopFaxBackgroundSwitch => '何かを印刷したときに NeoPBX を開く';

  @override
  String get desktopFaxNotSaved => 'プリンターの設定を保存できませんでした。もう一度プリンターを設定してください。';

  @override
  String get desktopFaxPopupAdd => 'ページを追加';

  @override
  String get desktopFaxPopupAnother => '別の印刷データが届きました';

  @override
  String get desktopFaxPopupCancelled => '印刷がキャンセルされました。';

  @override
  String get desktopFaxPopupMore => 'その他のオプション';

  @override
  String get desktopFaxPopupNotAllowed => 'このアカウントはファクスを送信できません。何も送信されていません。';

  @override
  String get desktopFaxPopupPrintout => '印刷物';

  @override
  String get desktopFaxPopupReceiving => '印刷物を受信しています';

  @override
  String get desktopFaxPopupWaitingServer => '電話システムを待っています。';

  @override
  String get desktopFaxPreviewReadyOff => '印刷物の表示が約 1 秒遅くなります。';

  @override
  String get desktopFaxPreviewReadySwitch => 'FAX のプレビューを準備しておく';

  @override
  String get desktopFaxPrintoutsLostOne => 'NeoPBX の終了時に印刷物 1 件が失われました。もう一度印刷してください。';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return 'NeoPBX の終了時に印刷物 $count 件が失われました。もう一度印刷してください。';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '印刷物 1 件が待機中';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '印刷物 $count 件が待機中';
  }

  @override
  String get desktopFaxQuitBack => '戻る';

  @override
  String get desktopFaxQuitDiscard => '終了して破棄';

  @override
  String get desktopFaxQuitUnknown => '待機中の印刷データがある可能性があります。戻ってプリンターを確認するか、印刷データを破棄して終了してください。';

  @override
  String get desktopFaxQuitWaitingOne => '印刷物 1 件が待機中で、破棄されます。';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '印刷物 $count 件が待機中で、破棄されます。';
  }

  @override
  String get desktopFaxRefusedForeign => '別のアカウントからの印刷を削除しました。NeoPBX Fax はあなたのアカウントからの印刷だけを受け付けます。';

  @override
  String get desktopFaxRefusedFull => '印刷を受け付けませんでした。待っているページが多すぎます。先に送信するかキャンセルしてください。';

  @override
  String get desktopFaxRemove => 'プリンターを削除';

  @override
  String get desktopFaxSettingsTitle => 'ファクスプリンター';

  @override
  String get desktopFaxSetup => 'プリンターを設定';

  @override
  String get desktopFaxStateBackgroundElevated => 'バックグラウンドで印刷するには、管理者権限なしで NeoPBX を再起動してください。';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name の準備ができました。';
  }

  @override
  String get desktopFaxStateBusy => 'プリンターを設定しています';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'FAX プリンターは $host で使用中です。';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name はこれまでどおり動作します。更新を完了するため、管理者がもう一度設定します。';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'このコンピューターの別のプリンターが、すでに FAX プリンターの名前を使っています。管理者がその名前を変えるか削除してから、FAX プリンターを設定します。';

  @override
  String get desktopFaxStateNeedsAdmin => 'このアカウントはプリンターを追加できません。管理者が一度許可できます。';

  @override
  String get desktopFaxStateNoSpooler => 'このコンピューターには印刷システムがありません。ファクスプリンターを使うには CUPS をインストールしてください。';

  @override
  String get desktopFaxStatePolicyOff => '管理者がファクスプリンターをオフにしました。';

  @override
  String get desktopFaxStatePortTaken => '別のプログラムが FAX プリンターのポートを使用しています。プリンターを設定し直して、空いているポートに移してください。';

  @override
  String get desktopFaxStateProfileMismatch => 'FAX プリンターは NeoPBX がデータを保存するフォルダーを使えません。管理者に問い合わせてください。';

  @override
  String desktopFaxStateReady(String name) {
    return '$name の準備ができました。NeoPBX を閉じている間、印刷は印刷キューで待ちます。';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'FAX プリンターを管理者がもう一度設定する必要があります。';

  @override
  String get desktopFaxStateSignedOut => 'ファクスを送れる電話システムにサインインすると、プリンターが表示されます。';

  @override
  String desktopFaxStateStuck(String name) {
    return 'このアカウントでは $name を削除できません。このコンピューターのプリンター設定から削除するよう管理者に依頼してください。';
  }

  @override
  String get desktopFaxStorage => 'FAX プリンターがキーリングにアクセスできません。ロックを解除してもう一度お試しください。';

  @override
  String get desktopFaxUnavailable => 'FAX プリンターが使用できません。このコンピューターのプリンターを確認して、もう一度お試しください。';

  @override
  String get desktopFaxUnreadable => '印刷を読み取れませんでした。もう一度印刷してください。';

  @override
  String get desktopIncomingTitle => '着信';

  @override
  String get desktopKeepInTray => 'ウィンドウを閉じてもトレイで動作を続ける';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => 'スペース';

  @override
  String get desktopLinkEmergency => 'これは緊急番号です。発信する前に確認してください。';

  @override
  String desktopLinkFrom(String scheme) {
    return '$scheme リンクから';
  }

  @override
  String get desktopLinkNoSystem => '先に電話システムを追加してから、もう一度リンクを開いてください。';

  @override
  String get desktopLinkPrefill => 'ダイヤルパッドに入力';

  @override
  String get desktopLinkTitle => '電話リンクから発信';

  @override
  String get desktopLogNotPrivate => 'このフォルダーを非公開にできないため、NeoPBX はログを書き込んでいません。フォルダーを削除してから NeoPBX を再起動してください。';

  @override
  String get desktopLogNotWritten => 'このフォルダーに書き込めないため、NeoPBX はログを書き込んでいません。ディスクの空き容量を確認してから NeoPBX を再起動してください。';

  @override
  String get desktopMicText => '通話の発信と着信には NeoPBX にマイクが必要です。コンピューターの設定で NeoPBX にマイクを許可してから戻ってください。';

  @override
  String get desktopMoveBack => 'このコンピューターに戻す';

  @override
  String get desktopNameOnComputer => 'このコンピューターでの名前';

  @override
  String get desktopNotifyPermissionOff => 'コンピューターの設定で通知がオフになっています。';

  @override
  String get desktopOfflineTitle => 'サーバーに接続できません';

  @override
  String get desktopOpenLinks => '電話リンク (tel:、callto:、sip:) を NeoPBX で開く';

  @override
  String get desktopOpenLogFolder => 'ログフォルダーを開く';

  @override
  String get desktopOpenSystemSettings => 'システム設定を開く';

  @override
  String get desktopPaperFailed => 'このコンピューターのプリンターを読み取れません。';

  @override
  String desktopPaperRefused(String printers) {
    return '管理者が $printers を削除しました。もう一度提供するには、この設定をオフにしてからオンにしてください。';
  }

  @override
  String get desktopPaperSwitch => '受信したファックスをこのコンピューターのプリンターで印刷';

  @override
  String get desktopPasskeyNone => 'このコンピューターにこの電話システムのパスキーが見つかりませんでした。';

  @override
  String get desktopPhoneLinks => '電話リンクをNeoPBXで開く';

  @override
  String desktopPolicyClosed(String reason) {
    return 'このコンピューターのポリシーを読み取れません: $reason。読み取れるようになるまで、FAXプリンターとサインイン時の起動はオフのままです。';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'このコンピューターのポリシーを読み取れません: $reason。前回の設定が引き続き適用されます。';
  }

  @override
  String get desktopPolicyNote => '管理者がこのコンピューター向けに一部の設定を決めています。';

  @override
  String get desktopPolicyReasonJson => 'ファイルが有効な JSON ではありません';

  @override
  String get desktopPolicyReasonLink => 'ファイルがリンクです';

  @override
  String get desktopPolicyReasonOther => '確認できませんでした';

  @override
  String get desktopPolicyReasonOwner => '所有者が管理者ではありません';

  @override
  String get desktopPolicyReasonSize => 'ファイルが大きすぎます';

  @override
  String get desktopPolicyReasonUnchecked => 'このコンピューターではファイルを確認できませんでした';

  @override
  String get desktopPolicyReasonWritable => '他のアカウントがファイルまたはそのフォルダーを変更できます';

  @override
  String desktopPolicyRefused(String reason) {
    return 'ポリシーファイルが見つかりましたが、使われていません: $reason。';
  }

  @override
  String get desktopPolicySet => '管理者が設定';

  @override
  String desktopPopupOn(String line) {
    return '$line へ';
  }

  @override
  String get desktopQuitHangupWaiting =>
      '通話の終了がまだサーバーに届いていないため、相手はまだ接続中の可能性があります。NeoPBX を実行したままにすると、サーバーが復帰しだい終了を送信します。';

  @override
  String get desktopRecoveryText => 'このコンピューターを使えなくなったとき、各コードで 1 回サインインできます。安全な場所に保管してください。表示されるのは今だけです。';

  @override
  String get desktopRemoveFromComputer => 'このコンピューターから削除';

  @override
  String get desktopRingDevice => '着信音の出力先';

  @override
  String get desktopRingDeviceGone => '接続されていません: コンピューターの出力で鳴ります';

  @override
  String get desktopRingNeedsMicrophone => 'ヘッドセットで着信音を鳴らすには、NeoPBX にマイクの許可が必要です。';

  @override
  String get desktopRingToneSystem => 'デフォルト';

  @override
  String get desktopSameAsComputer => 'コンピューターの設定に合わせる';

  @override
  String get desktopSearchAccount => 'アカウント サーバー アドレス';

  @override
  String get desktopSearchBrowser => 'URL CRM ウェブサイト ブラウザー 発信者';

  @override
  String get desktopSearchChat => 'チャット プレビュー プライバシー 通知';

  @override
  String get desktopSearchClipboard => 'クリップボード 貼り付け 番号';

  @override
  String get desktopSearchDock => '画面 モニター ドッキング 位置';

  @override
  String get desktopSearchLogout => 'サインアウト ログアウト 切断';

  @override
  String get desktopSearchPrinter => 'プリンター 印刷 ファクス キュー';

  @override
  String get desktopSearchShortcut => 'ショートカット ホットキー キーの組み合わせ';

  @override
  String get desktopSearchSound => '着信音 呼び出し音 スピーカー ヘッドセット 出力 オーディオ デバイス';

  @override
  String get desktopSearchStartup => '自動起動 スタートアップ ログオン';

  @override
  String get desktopSearchStatus => 'プレゼンス 在席 応答不可';

  @override
  String get desktopSearchSupport => 'サポート ヘルプ トラブルシューティング ログ';

  @override
  String get desktopSearchTheme => 'テーマ 配色 表示 夜間モード';

  @override
  String get desktopSearchTray => 'トレイ バックグラウンド ウィンドウ 閉じる';

  @override
  String get desktopSessionsEndThisComputer => 'このコンピューターをこの電話システムからサインアウトします。後で再びサインインできます。';

  @override
  String get desktopSessionsThisComputer => 'このコンピューター';

  @override
  String get desktopSettingsKeyboard => 'キーボードショートカット';

  @override
  String get desktopSettingsNoMatch => '検索に一致する設定はありません。';

  @override
  String get desktopSettingsSearch => '設定を検索';

  @override
  String get desktopSettingsSound => 'サウンド';

  @override
  String get desktopSetupPasskey => 'このコンピューターでパスキーを使う';

  @override
  String get desktopShortcutCallSelection => '選択した番号に発信';

  @override
  String get desktopShortcutCopy => '任意のプログラムで番号をコピーし、ショートカットを押します。';

  @override
  String get desktopShortcutInvalid => 'このショートカットは使えません。Ctrl、Alt、Shift などの修飾キーと 1 つのキーを組み合わせてください。例: Ctrl+Shift+D';

  @override
  String get desktopShortcutNone => 'なし';

  @override
  String get desktopShortcutPress => 'キーを押してください。なしにするには Backspace';

  @override
  String get desktopShortcutSelect => '任意のプログラムで番号を選択し、ショートカットを押します。';

  @override
  String get desktopShortcutTaken => '別のプログラムがこのショートカットを使っています。別のものを選んでください。';

  @override
  String get desktopShortcutWayland => 'このデスクトップでは、ほかのプログラムが前面にある間、アプリはショートカットを使えません。';

  @override
  String get desktopShortcutsTitle => 'キーボード';

  @override
  String get desktopSignOutComputer => 'このコンピューターからサインアウト';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return '再びサインインするまで、このコンピューターで $name からの通話を受けられなくなります。';
  }

  @override
  String get desktopSignOutSystem => 'この電話システムからサインアウト';

  @override
  String get desktopStartAtSignIn => 'このコンピューターにサインインしたら NeoPBX を起動する';

  @override
  String get desktopStartTitle => '起動と電話リンク';

  @override
  String get desktopStartup => 'ログイン時に起動';

  @override
  String get desktopStripAskBeforeCall => 'バーから発信する前に確認する';

  @override
  String desktopStripCallPerson(String name) {
    return '$name に発信しますか?';
  }

  @override
  String get desktopStripEdge => '画面の端';

  @override
  String get desktopStripEdgeLeft => '左';

  @override
  String get desktopStripEdgeRight => '右';

  @override
  String get desktopStripFold => 'たたむ';

  @override
  String get desktopStripMacCovers => 'macOS はアプリのために画面の端を空けないため、ほかのウィンドウが NeoPBX の下に入ることがあります。';

  @override
  String get desktopStripNoDock => 'このデスクトップではアプリが画面の端に場所を確保できないため、NeoPBX は通常のウィンドウで開きます。';

  @override
  String get desktopStripOpen => '開く';

  @override
  String get desktopStripSearch => '名前または番号';

  @override
  String desktopTrayCall(String name) {
    return '$name に発信';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return '$system から発信';
  }

  @override
  String get desktopTrayInCall => '通話中';

  @override
  String get desktopTrayKeepRunning => '動作を続ける';

  @override
  String get desktopTrayQuit => '終了';

  @override
  String get desktopTrayReady => '発信できます';

  @override
  String get desktopTrayRinging => '着信中です';

  @override
  String get desktopTraySettings => '設定…';

  @override
  String get desktopTrayShow => 'NeoPBX を表示';

  @override
  String get desktopUpdateBadSignature => '更新が確認に通りませんでした。署名が NeoPBX のものではありません。何もインストールされていません。';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'バージョン $version が公開されました。このコンピューターでは管理者がインストールします。';
  }

  @override
  String get desktopUpdateByItself => 'NeoPBX を使っていないときに更新をインストールする';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX は更新を確認できませんでした。後でもう一度確認します。';

  @override
  String desktopUpdateFailed(String version) {
    return 'バージョン $version をインストールできませんでした。NeoPBX はこれまでどおり動作します。';
  }

  @override
  String get desktopUpdateFailedShort => '更新に失敗';

  @override
  String desktopUpdateInstall(String version) {
    return 'バージョン $version をインストール';
  }

  @override
  String get desktopUpdateInterrupted =>
      'このコンピューターで以前のソフトウェアのインストールが中断されました。アップデートの前に、管理者が「sudo dpkg --configure -a」を実行する必要があります。';

  @override
  String get desktopUpdateLocked => '現在、別のプログラムがソフトウェアをインストールしています。後でもう一度アップデートしてください。';

  @override
  String get desktopUpdateNoSpace => 'このコンピューターにはアップデートに必要な空き容量がありません。';

  @override
  String get desktopUpdateNotWritable => 'NeoPBX は自分のフォルダーで自身を置き換えられません。アップデートを受け取るには、AppImage を変更できるフォルダーに移動してください。';

  @override
  String get desktopUpdateOthersOpen => 'このコンピューターで別のユーザーが NeoPBX を開いています。閉じられてからアップデートをインストールしてください。';

  @override
  String desktopUpdateReady(String version) {
    return 'バージョン $version の準備ができました。NeoPBX を再起動して使います。';
  }

  @override
  String get desktopUpdateRestart => '今すぐ再起動';

  @override
  String get desktopUpdateWaiting => 'このコンピューターでは NeoPBX のアップデートがすでに進行中です。そこで NeoPBX が終了するとインストールされます。';

  @override
  String get desktopUpdateWaitsFax => 'ファックスを電話システムへ送っている途中です。届いてから再起動してください。';

  @override
  String get desktopVoicemailMicDenied => 'あいさつを録音するには NeoPBX にマイクが必要です。コンピューターの設定で NeoPBX にマイクを許可してから、もう一度お試しください。';

  @override
  String get desktopWindowMaximize => '最大化';

  @override
  String get desktopWindowMinimize => '最小化';

  @override
  String get desktopWindowRestore => '元に戻す';

  @override
  String dialCallAgain(String name, String number) {
    return '$name に再発信、$number';
  }

  @override
  String dialCallTarget(String name) {
    return '$name に発信';
  }

  @override
  String get dialErase => '最後の文字を削除';

  @override
  String dialExtension(String number) {
    return '内線 $number';
  }

  @override
  String dialFillsIn(String name) {
    return '発信、$name を入力';
  }

  @override
  String get dialHash => 'シャープ';

  @override
  String get dialNothingTyped => '未入力';

  @override
  String get dialPad => 'ダイヤルパッド';

  @override
  String get dialPaste => '貼り付け';

  @override
  String get dialPasteNotANumber => '電話番号が含まれていません。';

  @override
  String get dialPlaceholder => '名前または番号を入力';

  @override
  String get dialPlus => 'プラス記号を入力';

  @override
  String get dialSmartPasteCallCopied => 'コピーした番号に発信';

  @override
  String get dialSmartPasteLabel => 'クリップボードの番号';

  @override
  String get dialStar => 'スター';

  @override
  String get errorAddressBlocked => 'お使いのアドレスからのリクエストはブロックされています。';

  @override
  String get errorCertificateAuthority => 'このデバイスはこのアドレスの証明書を発行した認証局を信頼していないため、アプリは接続しません。';

  @override
  String get errorCertificateExpired => 'このアドレスの証明書は期限切れか、まだ有効になっていないため、アプリは接続しません。';

  @override
  String get errorCertificateManaged => '組織が独自の認証局を持っている場合は、管理者がデバイス管理で NeoPBX 用に登録します。';

  @override
  String get errorCertificateName => 'このアドレスの証明書は別のサーバーのものなので、アプリは接続しません。';

  @override
  String get errorNetwork => 'サーバーに接続できませんでした。接続を確認して、もう一度お試しください。';

  @override
  String get errorNoPermission => 'この操作を行う権限がありません。管理者に依頼してください。';

  @override
  String get errorRateLimited => 'リクエストが多すぎます。少し待ってからもう一度お試しください。';

  @override
  String get errorServer => 'サーバーでエラーが発生しました。もう一度お試しください。';

  @override
  String get errorTryAgain => '再試行';

  @override
  String get faxActionFailed => 'うまくいきませんでした。もう一度お試しください。';

  @override
  String get faxAllBoxes => 'すべて';

  @override
  String get faxAnswer => 'ファクスで返信';

  @override
  String get faxApiNoExtension => 'ファクスを送るには内線が必要です。';

  @override
  String get faxApiNumberNotAllowed => 'あなたの内線はこの番号に発信できないため、ファクスも送れません。管理者に問い合わせてください。';

  @override
  String get faxApiNumberUnreachable => 'この番号に届く回線がありません。番号を確認するか、管理者に問い合わせてください。';

  @override
  String get faxApiPagesBusy => 'サーバーがいま多くのファクスページを描画しています。数秒後にもう一度お試しください。';

  @override
  String get faxApiRecipientEmergency => 'ファクスは緊急番号には送れません。代わりにその番号に電話してください。';

  @override
  String get faxApiRecipientHelpLine => 'ファクスは相談窓口には送れません。代わりにその番号に電話してください。';

  @override
  String get faxApiRecipientInternal => 'この内線番号はファクスボックスではありません。ファクス番号を入力してください。';

  @override
  String get faxApiRecipientOwnBox => 'これはボックス自身の番号です。受信者のファクス番号を入力してください。';

  @override
  String get faxBack => 'ファクスに戻る';

  @override
  String get faxCall => '電話';

  @override
  String faxCancelMessage(String name) {
    return '$name へのファクスは送信されません。送信済みのページは受信者に残ります。';
  }

  @override
  String get faxCancelTitle => 'このファクスを止めますか?';

  @override
  String get faxCancelled => 'ファクスを止めました。';

  @override
  String get faxCover => '送付状';

  @override
  String get faxDelete => '削除';

  @override
  String get faxDeleteAsk => '削除…';

  @override
  String get faxDeleteMessage => 'このボックスを読むすべての人からファクスが削除されます。';

  @override
  String faxDeleteTitle(String name) {
    return '$name とのファクスを削除しますか?';
  }

  @override
  String get faxDeleted => 'ファクスを削除しました。';

  @override
  String get faxDocuments => '文書';

  @override
  String get faxDownloadPdf => 'PDF でダウンロード';

  @override
  String get faxErrorBarred => 'この内線はその番号に発信できません。';

  @override
  String get faxErrorBlocked => '番号がブロックされています。';

  @override
  String get faxErrorBusy => '回線が話し中でした。';

  @override
  String get faxErrorCallLimit => '送信者の内線の通話制限に達しました。';

  @override
  String get faxErrorCancelled => 'ファクスはキャンセルされました。';

  @override
  String get faxErrorDocumentError => 'FAXの文書を読み込めませんでした。';

  @override
  String get faxErrorFailed => 'ファクスは失敗しました。';

  @override
  String get faxErrorFaxFailed => 'ファクス機がファクスを完了できませんでした。';

  @override
  String get faxErrorHungUp => 'ファクスの途中で相手が切断しました。';

  @override
  String get faxErrorIncomplete => 'すべてのページは届きませんでした。';

  @override
  String get faxErrorInterrupted => 'FAXの途中でサーバーが再起動しました。';

  @override
  String faxErrorLineDropped(String page) {
    return '$pageページ目で回線が切れました。';
  }

  @override
  String get faxErrorMaybeSent => 'この FAX の途中でサーバーが再起動したため、相手に届いている可能性があります。もう一度送る前に相手に確認してください。';

  @override
  String get faxErrorNegotiationFailed => 'FAX同士で送信方法を決められませんでした。';

  @override
  String get faxErrorNoAnswer => '応答がありませんでした。';

  @override
  String get faxErrorNoExtension => '送信者に内線がありません。';

  @override
  String get faxErrorNoPages => 'ページが 1 枚も届きませんでした。';

  @override
  String get faxErrorNoRoute => 'この番号に当てはまる発信ルールがありません。';

  @override
  String get faxErrorNotAFax => 'この番号ではFAXが応答しませんでした。';

  @override
  String get faxErrorRecipientInvalid => 'この番号にはファクスを送れません。';

  @override
  String get faxErrorRefused => 'この番号への通話は拒否されます。';

  @override
  String get faxErrorSenderLeft => '送信者はこのボックスから送信できなくなりました。';

  @override
  String get faxErrorTimeout => 'ファクスに時間がかかりすぎました。';

  @override
  String get faxErrorTooLarge => 'ファクスが大きすぎて保存できませんでした。';

  @override
  String get faxErrorTransmissionFailed => 'ページを正しく送れませんでした。';

  @override
  String get faxErrorTrunksFailed => '通話を受けられるトランクがありませんでした。';

  @override
  String get faxErrorUnavailable => '番号に接続できませんでした。';

  @override
  String get faxErrorUnknownNumber => 'その番号は存在しません。';

  @override
  String faxFileDown(String name) {
    return '$name を下へ移動';
  }

  @override
  String faxFileRemove(String name) {
    return '$name を外す';
  }

  @override
  String faxFileUp(String name) {
    return '$name を上へ';
  }

  @override
  String get faxFiles => 'ファイル';

  @override
  String get faxForward => 'メールで転送…';

  @override
  String faxForwardDomains(String domains) {
    return '$domains のアドレスのみ。';
  }

  @override
  String get faxForwardPlaceholder => 'name@example.com';

  @override
  String get faxForwardSend => '転送';

  @override
  String get faxForwardTitle => 'メールで転送';

  @override
  String get faxForwardTo => '宛先';

  @override
  String get faxForwardedOne => 'ファクスをメールで送ります。';

  @override
  String get faxFrom => '送信元';

  @override
  String get faxLeftMinute => '残り約 1 分';

  @override
  String faxLeftMinutes(String count) {
    return '残り約 $count 分';
  }

  @override
  String get faxLeftSeconds => '残り数秒';

  @override
  String get faxLeftUnderMinute => '残り 1 分未満';

  @override
  String get faxLoadFailed => 'ファクスを読み込めませんでした。';

  @override
  String get faxMarkUnread => '未読にする';

  @override
  String faxMore(String name) {
    return '$name とのファクスのその他';
  }

  @override
  String get faxMyBox => '個人用';

  @override
  String get faxNew => '新しいファクス';

  @override
  String get faxNewTo => 'この番号に新しいファクス';

  @override
  String get faxNoBoxText => '管理者にファクスボックスを依頼してください。';

  @override
  String get faxNoBoxTitle => 'ファクスボックスがありません';

  @override
  String get faxNoCamera => 'この端末にはスキャンに使えるカメラがありません。';

  @override
  String get faxNoPictures => 'このサーバーではページを表示できません。PDF をダウンロードしてファクスを読んでください。';

  @override
  String get faxNone => 'まだファクスはありません。';

  @override
  String get faxNoneFound => '一致するファクスはありません。';

  @override
  String get faxNote => '送付状のメモ';

  @override
  String get faxNotePlaceholder => '受信者へのメモ';

  @override
  String faxNotifyFailed(String name, String reason) {
    return '$name へのファクスは送信されませんでした。$reason';
  }

  @override
  String faxNotifySent(String name) {
    return '$name へのファクスを送信しました。';
  }

  @override
  String faxPage(String page) {
    return '$page ページ';
  }

  @override
  String faxPageOf(String page, String pages) {
    return '$page/$pages ページ';
  }

  @override
  String faxPagesOne(String count) {
    return '$count ページ';
  }

  @override
  String faxPagesOther(String count) {
    return '$count ページ';
  }

  @override
  String get faxPagesStrip => 'ページ';

  @override
  String get faxPhotos => '写真';

  @override
  String get faxPreview => '受信者に届くページ';

  @override
  String get faxPreviewEmpty => '文書か送付状を追加するとページが表示されます。';

  @override
  String get faxPreviewLoading => 'ページを準備中';

  @override
  String get faxPreviewTo => 'ファクス番号か名前を入力して始めます。';

  @override
  String get faxPrint => '印刷';

  @override
  String get faxPrintAgain => 'もう一度印刷';

  @override
  String faxPrintCancelled(String printer) {
    return '印刷されませんでした。$printer は削除されました。';
  }

  @override
  String get faxPrintElsewhere => '別のプリンターで印刷';

  @override
  String get faxPrintElsewhereNone => '使用できる別のプリンターがありません。';

  @override
  String faxPrintFailed(String printer) {
    return '$printer で印刷されませんでした。';
  }

  @override
  String faxPrintPrinted(String printer) {
    return '$printer で印刷しました。';
  }

  @override
  String faxPrintPrinting(String printer) {
    return '$printer で印刷中です。';
  }

  @override
  String faxPrintUnsure(String printer) {
    return '$printer ですでに印刷された可能性があります。もう一度印刷する前に確認してください。';
  }

  @override
  String faxPrintWaiting(String printer) {
    return '$printer を待っています。';
  }

  @override
  String get faxPrintoutsDiscard => '破棄';

  @override
  String get faxPrintoutsDiscardMessage => 'このコンピューターから削除されます。送信するにはもう一度印刷してください。';

  @override
  String get faxPrintoutsDiscardTitleOne => '待機中の印刷物を破棄しますか？';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return '待機中の印刷物 $count 件を破棄しますか？';
  }

  @override
  String get faxPrintoutsJoin => 'このファクスにページを追加';

  @override
  String faxPrintoutsMoreOne(String count) {
    return 'ほかに $count 件の印刷物が待機中です';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return 'ほかに $count 件の印刷物が待機中です';
  }

  @override
  String get faxPrintoutsOpen => '開く';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$time から $count 件の印刷物が待機中です';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$time から $count 件の印刷物が待機中です';
  }

  @override
  String get faxProgressConnected => '接続済み';

  @override
  String get faxProgressDialling => '発信中';

  @override
  String faxProgressFailed(String reason) {
    return '送信できませんでした。$reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return '受信できませんでした。$reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return '$page ページ目を受信中、$speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason。$time に再試行 ($attempt/$attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return '$page/$pages ページ目を送信中、$speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return '$page/$pages ページ目を送信中';
  }

  @override
  String get faxProgressWaiting => '送信待ち';

  @override
  String get faxReasonBusy => '話し中';

  @override
  String get faxReasonCallLimit => '通話制限に到達';

  @override
  String get faxReasonFailed => '失敗';

  @override
  String get faxReasonFaxFailed => 'ファクス機同士が通信できませんでした';

  @override
  String get faxReasonHungUp => '相手が切りました';

  @override
  String get faxReasonNoAnswer => '応答なし';

  @override
  String get faxReasonTimeout => '時間がかかりすぎました';

  @override
  String get faxReasonTrunksFailed => '空き回線なし';

  @override
  String get faxReasonUnavailable => 'つながりません';

  @override
  String get faxReceived => '受信';

  @override
  String get faxRefuseCorrupt => 'ファイルを読み取れません。開いて PDF で保存し直し、もう一度追加してください。';

  @override
  String get faxRefuseFailed => 'ファクスを準備できません。少ししてからもう一度お試しください。';

  @override
  String get faxRefuseNoExtension => 'ファクスを送るには内線が必要です。管理者に依頼してください。';

  @override
  String get faxRefuseNumber => 'ファクス番号ではありません。確認してもう一度入力してください。';

  @override
  String get faxRefusePdf => 'このサーバーは PDF を読めません。ページを画像で追加するか、管理者に poppler-utils のインストールを依頼してください。';

  @override
  String faxRefuseTooLarge(String size) {
    return 'ファイルが $size を超えています。一部を外すか、低い解像度でスキャンしてください。';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'ファクスは最大 $pages ページです。ページを減らすか、2 通に分けて送ってください。';
  }

  @override
  String get faxRefuseUnsupported => 'このファイルは PDF でも画像でもありません。PDF で保存して追加し直してください。';

  @override
  String get faxRetried => 'ファクスをもう一度送信します。';

  @override
  String get faxScan => 'スキャン';

  @override
  String get faxScanAgain => '撮り直す';

  @override
  String get faxScanCrop => '四隅をページの端までドラッグします。';

  @override
  String faxScanName(String page) {
    return 'スキャン $page';
  }

  @override
  String get faxScanUse => 'このページを使う';

  @override
  String get faxSearch => 'ファクスを検索';

  @override
  String get faxSearchPlaceholder => '名前、番号、件名';

  @override
  String get faxSend => 'ファクスを送信';

  @override
  String get faxSendAgain => 'もう一度送信';

  @override
  String get faxSendNow => '送信';

  @override
  String faxSendPagesOne(String count) {
    return '$count ページを送信';
  }

  @override
  String faxSendPagesOther(String count) {
    return '$count ページを送信';
  }

  @override
  String get faxSent => '送信';

  @override
  String get faxShare => 'PDF を共有';

  @override
  String get faxStageDone => '完了';

  @override
  String get faxStatusCancelled => 'キャンセル済み';

  @override
  String get faxStop => 'ファクスを止める';

  @override
  String get faxSwitch => 'ボイスメールまたはファクス';

  @override
  String faxTabNew(String count) {
    return 'ボイスメールとファクス、新着 $count 件';
  }

  @override
  String get faxTo => '宛先';

  @override
  String get faxToChange => '別の宛先を選ぶ';

  @override
  String get faxToPlaceholder => 'ファクス番号または名前';

  @override
  String get faxUnknownNumber => '不明な番号';

  @override
  String get faxUnread => '未読';

  @override
  String forwardActiveAll(String number) {
    return 'すべての通話を $number に転送中';
  }

  @override
  String forwardActiveBusy(String number) {
    return '話し中の通話を $number に転送中';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return '応答のない通話を $number に転送中';
  }

  @override
  String get forwardTurnOff => 'オフにする';

  @override
  String forwardingAllCallers(String when) {
    return '$when: すべての発信者';
  }

  @override
  String get forwardingAllCallersShort => 'すべての発信者';

  @override
  String get forwardingBoxUnknown => '表示できないボイスメールボックス';

  @override
  String get forwardingBusyNow => '通話中';

  @override
  String get forwardingCallerPattern => '発信者';

  @override
  String get forwardingCallerPatternHint => '番号、内線、anonymous、または先頭か末尾に * を付けた数字。空にするとすべての発信者が対象です。';

  @override
  String forwardingCallersLine(String pattern) {
    return '発信者: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile => 'その間に転送が変更されました。現在の状態が表示されています。変更をもう一度行ってください。';

  @override
  String get forwardingChooseBox => 'ボイスメールボックスを選択';

  @override
  String get forwardingChooseExtension => '内線を選ぶ';

  @override
  String get forwardingColDays => '曜日';

  @override
  String get forwardingDaysEvery => '毎日';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days、$from から $to';
  }

  @override
  String get forwardingDaysWeekdays => '月曜から金曜';

  @override
  String get forwardingDaysWeekend => '週末';

  @override
  String get forwardingDid => '着信番号';

  @override
  String get forwardingDidHint => 'この番号への着信だけが対象です。空にするとすべての着信が対象です。';

  @override
  String forwardingDidLine(String number) {
    return '$number への着信';
  }

  @override
  String get forwardingDndNote => '応答不可ではどの端末も鳴りません。着信は下のルールの転送先に送られるか、終了します。緊急通報後の 1 時間は、折り返しの電話の可能性があるため、外線の着信は鳴ります。';

  @override
  String get forwardingDuration => '期間';

  @override
  String get forwardingDurationHint => 'この時間が過ぎると、前のステータスに戻ります。';

  @override
  String get forwardingDurationNone => '自分で変えるまで';

  @override
  String get forwardingExceptionAdd => '例外を追加';

  @override
  String get forwardingExceptionAddTitle => '例外を追加';

  @override
  String get forwardingExceptionDelete => '削除';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return '例外 $name を削除しますか？その着信は再びステータスのルールに従います。';
  }

  @override
  String get forwardingExceptionDeleteTitle => '例外を削除';

  @override
  String get forwardingExceptionDeleted => '例外を削除しました。';

  @override
  String get forwardingExceptionDestination => '着信の転送先';

  @override
  String get forwardingExceptionEdit => '編集';

  @override
  String get forwardingExceptionEditTitle => '例外を編集';

  @override
  String get forwardingExceptionName => '名前';

  @override
  String get forwardingExceptionNameHint => 'あとで見つけやすい名前。例: ハンブルク事務所。';

  @override
  String get forwardingExceptionSave => '例外を保存';

  @override
  String get forwardingExceptionSaved => '例外を保存しました。';

  @override
  String get forwardingExceptionUnnamed => '名前なし';

  @override
  String get forwardingExceptionsEmpty => '例外はありません。すべての着信がステータスのルールに従います。';

  @override
  String get forwardingExceptionsNote => '例外はこの順でステータスのルールより先に適用されます。発信者、番号、時刻が最初に一致した例外が着信を受け取ります。';

  @override
  String get forwardingExceptionsTitle => '例外';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: 外部からの発信者';
  }

  @override
  String get forwardingFollowHours => '営業時間に合わせてステータスを変更';

  @override
  String get forwardingFollowHoursHint => '手動で設定したステータスは、営業時間が次に切り替わるまで有効です。';

  @override
  String get forwardingFrom => '開始';

  @override
  String get forwardingHoursInvalid => '時刻は両方入力するかどちらも空にし、異なる時刻にしてください。';

  @override
  String get forwardingHoursNote => '曜日を選ばなければ毎日、時刻がなければ終日が対象です。時刻は部署のタイムゾーンです。';

  @override
  String get forwardingHoursTitle => '曜日と時刻';

  @override
  String get forwardingIgnoreRingGroups => 'リンググループへの着信で自分を鳴らさない';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: この電話システムの発信者';
  }

  @override
  String get forwardingLoadFailed => '読み込めませんでした。';

  @override
  String get forwardingMessage => 'メッセージ';

  @override
  String get forwardingMessageHint => 'ほかの人にはステータスの横に表示されます。例: 14 時に戻ります。';

  @override
  String get forwardingMobileConfirm => '携帯電話で 1 を押して着信を受ける';

  @override
  String get forwardingMobileConfirmHint => '携帯電話に音が流れ、1 を押すと通話になります。携帯電話の留守番電話が応答した場合は不在着信として扱います。';

  @override
  String get forwardingMobileNumber => '携帯電話番号';

  @override
  String get forwardingMobileNumberHint => '自分の携帯電話が呼び出す番号です。通話は自分の発信と同じく、発信制限に従って外へ出ます。';

  @override
  String get forwardingMobileTitle => '自分の携帯電話';

  @override
  String get forwardingMultipleCalls => '通話中もほかの着信を受ける';

  @override
  String get forwardingMultipleCallsHint => 'オフ: 通話中の新しい着信は話中のルールに従います。';

  @override
  String get forwardingNameCustom1 => '1 つ目の独自ステータスの名前';

  @override
  String get forwardingNameCustom2 => '2 つ目の独自ステータスの名前';

  @override
  String get forwardingNamesNote => '2 つの独自ステータスに付ける名前です。空にすると電話システムの名前を使います。';

  @override
  String get forwardingNamesTitle => 'ステータスの名前';

  @override
  String get forwardingNoExtension => 'あなたのアカウントには内線がないため、ステータスも転送もありません。管理者に内線を頼んでください。';

  @override
  String get forwardingOfficeHoursTitle => '営業時間';

  @override
  String get forwardingPickPlace => '宛先を選択';

  @override
  String get forwardingPush => '着信をアプリに通知する';

  @override
  String get forwardingQueues => 'キュー';

  @override
  String get forwardingQueuesHint => 'このステータスがキューへのログインに何をするか。ログアウトはキューから外し、ログアウトしないステータスを選ぶと再びログインします。';

  @override
  String get forwardingQueuesKeep => 'そのままにする';

  @override
  String get forwardingQueuesLogIn => '自分のキューにログイン';

  @override
  String get forwardingQueuesLogOut => '自分のキューからログアウト';

  @override
  String get forwardingRebound => '転送先で誰も出ないときはここをもう一度鳴らす';

  @override
  String get forwardingRingDevices => '自分の端末を鳴らす';

  @override
  String get forwardingRingDevicesHint => 'オフにすると、着信はすぐに応答なしのルールに送られます。';

  @override
  String get forwardingRingMobile => '携帯電話も同時に鳴らす';

  @override
  String get forwardingRingMobileHint => '下に携帯電話番号が必要です。';

  @override
  String get forwardingRingSeconds => '呼び出し時間 (秒)';

  @override
  String get forwardingRingSecondsHint => '応答なしと見なすまでに端末を鳴らす時間です。0 なら内線の呼び出し時間を使います。';

  @override
  String get forwardingRingSecondsInvalid => '呼び出し時間は 0 か 5 から 600 秒です。';

  @override
  String get forwardingRulesNote => 'ステータスを選び、その着信の転送先を決めます。この電話システムの発信者と外部の発信者で別の転送先にできます。';

  @override
  String get forwardingRulesTitle => 'ステータスごとの転送';

  @override
  String get forwardingSameForAll => 'すべての発信者で同じ';

  @override
  String get forwardingSave => '転送を保存';

  @override
  String get forwardingSaveFailed => '転送を保存できませんでした。';

  @override
  String get forwardingSaved => '転送を保存しました。';

  @override
  String get forwardingSendTo => '着信の転送先';

  @override
  String get forwardingSkipHolidays => '祝日を除く';

  @override
  String get forwardingStatusCustom1 => '昼休み';

  @override
  String get forwardingStatusCustom2 => '出張';

  @override
  String get forwardingTargetBusy => '話中音';

  @override
  String get forwardingTargetCallFlow => 'コールフロー';

  @override
  String get forwardingTargetExtension => '別の内線';

  @override
  String get forwardingTargetExternal => '外線番号';

  @override
  String get forwardingTargetFax => 'ファクスボックス';

  @override
  String forwardingTargetIncomplete(String status) {
    return '$status のルールに内線か番号がありません。';
  }

  @override
  String get forwardingTargetMenu => 'メニュー';

  @override
  String get forwardingTargetMissing => '内線を選ぶか、番号を入力してください。';

  @override
  String get forwardingTargetMyMobile => '自分の携帯電話';

  @override
  String get forwardingTargetNone => '転送しない、通話を終える';

  @override
  String get forwardingTargetQueue => 'キュー';

  @override
  String get forwardingTargetRingGroup => '着信グループ';

  @override
  String get forwardingTargetUnknown => '表示権限のない転送先';

  @override
  String get forwardingTargetVoicemail => 'ボイスメール';

  @override
  String get forwardingTo => '終了';

  @override
  String forwardingUntilLine(String at, String status) {
    return '$at まで、その後は $status';
  }

  @override
  String get forwardingWhenBreak => '休憩中';

  @override
  String get forwardingWhenBusy => '話中のとき';

  @override
  String get forwardingWhenBusyHint => 'ほかの着信を受けないとき、または着信を拒否したとき。';

  @override
  String get forwardingWhenClosed => '営業時間外';

  @override
  String get forwardingWhenHoliday => '休日';

  @override
  String get forwardingWhenNoAnswer => '誰も応答しないとき';

  @override
  String get forwardingWhenNoAnswerHint => '呼び出し時間の後、またはどの端末も鳴らないときはすぐに。';

  @override
  String get forwardingWhenOpen => '営業時間中';

  @override
  String get forwardingWhenTimes => '曜日と時刻で指定';

  @override
  String get forwardingWhenUnregistered => 'オンラインの端末がないとき';

  @override
  String get forwardingWhenUnregisteredHint => '電話、アプリ、Web 電話のどれもサインインしていないとき。';

  @override
  String get hold => '保留';

  @override
  String get keypad => 'キーパッド';

  @override
  String get knockAdmit => '入室を許可';

  @override
  String knockCount(String count) {
    return '待機中: $count';
  }

  @override
  String get knockDeny => '拒否';

  @override
  String get knockFailed => 'うまくいきませんでした。もう一度お試しください。';

  @override
  String get knockJoin => '参加';

  @override
  String knockMore(String count) {
    return 'ほか$count人が待っています';
  }

  @override
  String get knockNone => '現在、待っている人はいません';

  @override
  String get knockNotice => '会議の開始を待っている人がいます';

  @override
  String get knockPersonal => '個人ルーム';

  @override
  String get knockTitle => 'あなたの会議を待っている人';

  @override
  String get microphone => 'マイク';

  @override
  String get mute => 'ミュート';

  @override
  String get password => 'パスワード';

  @override
  String get phoneDeviceDisabled => 'このデバイスの通話はオフになっています。管理者にオンにしてもらってください。';

  @override
  String get phoneDeviceRemoved => 'このデバイスは削除されました。ここで発着信するにはもう一度接続してください。';

  @override
  String get phoneNoCalls => 'このデバイスでは現在通話できません。';

  @override
  String get phoneReplaced => '電話がこのアプリの別のコピーで開かれました。';

  @override
  String get phoneServerRefused => 'サーバーがこのデバイスを受け付けませんでした。';

  @override
  String get phoneSetupCopy => 'リンクをコピー';

  @override
  String get phoneSetupExpired => '設定リンクの有効期限が切れました。';

  @override
  String get phoneSetupHide => '非表示';

  @override
  String get phoneSetupLink => '電話アプリの設定リンク';

  @override
  String get phoneSetupQr => '電話アプリ設定用 QR コード';

  @override
  String get phoneSetupReplace => '置き換える';

  @override
  String get phoneSetupScan => 'NeoPBX アプリでこのコードを読み取ってください。リンクは 1 回だけ使え、5 分で期限切れになります。';

  @override
  String get phoneSetupShow => 'QR コードを表示';

  @override
  String get phoneSetupTitle => '電話アプリを設定';

  @override
  String get phoneSignInUnreadable => '保存されたサインイン情報を読み取れません。キーリングのロックを解除するか、もう一度サインインしてください。';

  @override
  String get pushCheckBattery => 'NeoPBX がバックグラウンドにあると、バッテリー節約機能で着信音が鳴らないことがあります。';

  @override
  String get pushCheckDoNotDisturb => 'おやすみモードが着信を止めています。着信音を鳴らすには、すべての人からの着信を許可してください。';

  @override
  String get pushCheckFullScreen => '電話がロックされていると、着信を全画面で表示できません。';

  @override
  String get pushCheckMicrophone => 'NeoPBX のマイクがオフです。相手にあなたの声が聞こえません。';

  @override
  String get pushCheckNotifications => 'NeoPBX の通知がオフです。アプリを閉じていると着信が表示されないことがあります。';

  @override
  String get pushChecksOk => 'この電話には着信音を妨げる設定はありません。';

  @override
  String get pushChecksText => 'NeoPBX を閉じているときにも、この電話に着信が届くか確認します。';

  @override
  String get pushChecksTitle => 'アプリを閉じているときの着信';

  @override
  String get pushEndedOffline => 'この電話がオフラインの間に通話が終了しました。';

  @override
  String get pushNewFax => '新しいファクス';

  @override
  String get pushNewVoicemail => '新しいボイスメール';

  @override
  String get pushOnlyWhileOpen => 'このビルドにはプッシュサービスがないため、通話は NeoPBX を開いている間だけ届きます。';

  @override
  String get pushProvisionalCaller => 'NeoPBX の通話';

  @override
  String get pushTestButton => 'この電話にテスト通話を送る';

  @override
  String get pushTestCallName => 'NeoPBX テスト通話';

  @override
  String get pushTestLost => 'テスト通話は電話システムから送信されましたが、この電話に届きませんでした。上の項目を確認してください。';

  @override
  String get pushTestRang => 'この電話でテスト通話が鳴りました。';

  @override
  String get pushTestRefused => 'プッシュサービスがテスト通話を拒否しました。管理者にプッシュリレーの確認を依頼してください。';

  @override
  String get pushTestSent => '今すぐアプリを閉じるか電話をロックしてください。10 秒後にテスト通話が鳴ります。';

  @override
  String get pushTestUnknown => 'テスト通話がどうなったか、電話システムから確認できません。';

  @override
  String get pushTestWaiting => 'テスト通話を送信しています。';

  @override
  String get queuesActionFailed => 'うまくいきませんでした。もう一度お試しください。';

  @override
  String get queuesEndBreak => '休憩を終了';

  @override
  String get queuesLogInAll => 'すべてにログイン';

  @override
  String get queuesLogOutAll => 'すべてからログアウト';

  @override
  String get queuesLoggedIn => 'ログイン中';

  @override
  String queuesLoggedInTo(String name) {
    return '$name にログイン中';
  }

  @override
  String get queuesMineFailed => 'キューを読み込めませんでした。';

  @override
  String get queuesOnBreakSince => '休憩開始';

  @override
  String get queuesStateAvailable => '空き';

  @override
  String get queuesStateBusy => '通話中';

  @override
  String get queuesStateLoggedOut => 'ログアウト中';

  @override
  String get queuesStateOnBreak => '休憩中';

  @override
  String get queuesStateRinging => '呼び出し中';

  @override
  String get queuesStateWrapUp => '後処理中';

  @override
  String get queuesTakeBreak => '休憩する';

  @override
  String get queuesTitle => '自分のキュー';

  @override
  String get readOnlyPage => 'このページは表示できますが、変更はできません。';

  @override
  String get recentAddContact => '連絡先に追加';

  @override
  String get recentAll => 'すべて';

  @override
  String get recentCallBack => '折り返す';

  @override
  String get recentContactsDenied => 'この番号を保存するには、端末の設定で連絡先を許可してください。';

  @override
  String get recentCopyNumber => '番号をコピー';

  @override
  String get recentDetailFailed => '通話の詳細を読み込めませんでした。';

  @override
  String get recentEarpiece => '受話口';

  @override
  String get recentElsewhere => 'ほかの人が応答';

  @override
  String get recentEmptyIncoming => '着信はありません。';

  @override
  String get recentEmptyMissed => '不在着信はありません。';

  @override
  String get recentEmptyOutgoing => '発信はありません。';

  @override
  String get recentEmptyText => 'どのデバイスでかけた通話も受けた通話もここに表示されます。';

  @override
  String get recentEmptyTitle => 'まだ通話はありません';

  @override
  String get recentFactCall => '通話';

  @override
  String get recentFactDevice => 'デバイス';

  @override
  String get recentFactLength => '長さ';

  @override
  String get recentFactLine => '回線';

  @override
  String get recentFactQuality => '品質';

  @override
  String get recentFactQueue => 'キュー';

  @override
  String get recentFactWhen => '日時';

  @override
  String get recentHelpLine => '相談窓口';

  @override
  String get recentHiddenNumber => '非通知';

  @override
  String get recentIncoming => '着信';

  @override
  String get recentLoadFailed => '通話を読み込めませんでした。';

  @override
  String get recentLoadMore => 'さらに読み込む';

  @override
  String get recentMissed => '不在着信';

  @override
  String get recentMissedAsFax => '不在着信、ファクス機の音でした';

  @override
  String get recentNoExtension => 'アカウントに内線番号がまだありません。';

  @override
  String get recentOpenDialPad => 'ダイヤルパッドを開く';

  @override
  String get recentOutgoing => '発信';

  @override
  String get recentPause => '一時停止';

  @override
  String get recentPlay => '再生';

  @override
  String get recentPlayerFailed => '音声を再生できませんでした。';

  @override
  String get recentPosition => '再生位置';

  @override
  String get recentRecordingForbidden => 'このサーバーでは録音を再生できません。';

  @override
  String get recentRecordingProcessing => '録音を準備しています。';

  @override
  String get recentRecordingTitle => '録音';

  @override
  String get recentSavedContact => '連絡先に保存しました';

  @override
  String recentSpeakerChannel(String channel) {
    return '話者 $channel';
  }

  @override
  String get recentSummaryTitle => '要約';

  @override
  String get recentTranscribe => '文字起こし';

  @override
  String get recentTranscriptLoadFailed => '文字起こしを読み込めませんでした。';

  @override
  String get recentTranscriptNone => '文字起こしはありません。';

  @override
  String get recentTranscriptPending => '文字起こしを作成中です。';

  @override
  String get recentTranscriptSilent => '誰も話していません。';

  @override
  String get recentTranscriptTitle => '文字起こし';

  @override
  String get record => '録音';

  @override
  String get recordingsActionFailed => 'うまくいきませんでした。もう一度お試しください。';

  @override
  String recordingsBetween(String from, String to) {
    return '$from から $to';
  }

  @override
  String get recordingsDelete => '削除';

  @override
  String get recordingsDeleteConfirm => '録音はサーバーとアーカイブから削除されます。元に戻せません。';

  @override
  String get recordingsDeleteTitle => 'この録音を削除しますか？';

  @override
  String get recordingsEmpty => 'まだ録音された通話はありません。';

  @override
  String get recordingsLoadFailed => '録音を読み込めませんでした。';

  @override
  String recordingsMissingAll(String party) {
    return '$party：録音なし';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party：$from 以降は録音なし';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party：$from から $to まで録音なし';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party：$to まで録音なし';
  }

  @override
  String get recordingsNotPlayable => 'この録音には再生できるファイルがありません。';

  @override
  String get recordingsTitle => '録音';

  @override
  String get recoveryCode => 'リカバリーコード';

  @override
  String get refresh => '更新';

  @override
  String get retry => '再試行';

  @override
  String get save => '保存';

  @override
  String get sessionsAppHeading => 'アプリのセッション';

  @override
  String get sessionsBrowserHeading => 'ブラウザーのセッション';

  @override
  String get sessionsBrowserWebOnly => 'ブラウザーのセッションはウェブコンソールでのみ確認・終了できます。';

  @override
  String get sessionsEmpty => 'セッションはありません。';

  @override
  String get sessionsEnd => '終了';

  @override
  String get sessionsEndFailed => 'セッションを終了できませんでした。';

  @override
  String get sessionsEndThisPhone => 'この端末はこの電話システムからサインアウトされます。あとでもう一度サインインできます。';

  @override
  String sessionsLastSeen(String time) {
    return '最終アクティブ: $time';
  }

  @override
  String get sessionsLoadFailed => 'セッションを読み込めませんでした。';

  @override
  String get sessionsOwnNote => '今このアカウントがサインインしている場所。';

  @override
  String get sessionsSignOutEverywhere => 'すべての場所からサインアウト…';

  @override
  String get sessionsSignOutEverywhereConfirm => 'このセッションも含め、アカウントのすべてのセッションが終了します。その後もう一度サインインします。';

  @override
  String sessionsStartedAt(String date) {
    return '$date にサインイン';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return '$date に $ip からサインイン';
  }

  @override
  String get sessionsTitle => 'セッション';

  @override
  String get sessionsUnknownDevice => '不明なブラウザー';

  @override
  String get settingsAbout => 'このアプリについて';

  @override
  String get settingsAllowNotifications => '通知を許可';

  @override
  String get settingsAppLock => 'アプリロック';

  @override
  String get settingsAppLock15m => '15分';

  @override
  String get settingsAppLock1m => '1分';

  @override
  String get settingsAppLock30m => '30分';

  @override
  String get settingsAppLock5m => '5分';

  @override
  String get settingsAppLockAfter => 'ロックまでの時間';

  @override
  String get settingsAppLockHint => '指紋認証、顔認証、または端末の画面ロックでアプリの起動をロックし、アプリスイッチャーで内容を隠します。着信と通知は引き続き表示されます。';

  @override
  String get settingsAppLockImmediately => 'すぐに';

  @override
  String get settingsAppLockUnavailable => 'まず端末の設定で指紋認証、顔認証、または画面ロックを設定してください。';

  @override
  String get settingsAppLockedReason => 'NeoPBXのロックを解除';

  @override
  String get settingsAppLockedTitle => 'NeoPBXはロックされています';

  @override
  String get settingsAppUnlock => 'ロック解除';

  @override
  String get settingsAppearance => '外観';

  @override
  String get settingsCallWaiting => 'キャッチホン';

  @override
  String get settingsCalls => '通話';

  @override
  String get settingsClose => '設定を閉じる';

  @override
  String get settingsDefaultRoute => 'デフォルトの音声出力';

  @override
  String get settingsDeviceOffline => 'オフライン';

  @override
  String get settingsDeviceOnline => 'オンライン';

  @override
  String get settingsDevicesEmpty => '登録された端末はありません。';

  @override
  String get settingsDevicesHeading => '登録済みの端末';

  @override
  String get settingsDevicesNoPermission => 'この電話システムの端末一覧は管理者のみ表示できます。';

  @override
  String get settingsDiagnostics => '診断情報を保存';

  @override
  String get settingsDiagnosticsFailed => '診断ファイルを保存できませんでした。';

  @override
  String get settingsDiagnosticsHint => 'トークン、電話番号、名前を含まないファイルを作成します。';

  @override
  String settingsDiagnosticsSaved(String path) {
    return '診断情報を $path に保存しました。';
  }

  @override
  String get settingsDiagnosticsSend => '通話に問題があったときは、その直後にこれを保存し、電話システムの管理者にファイルを送ってください。';

  @override
  String get settingsForwarding => '着信転送';

  @override
  String get settingsForwardingTitle => 'ステータスと転送';

  @override
  String get settingsGallery => 'コンポーネントギャラリー';

  @override
  String get settingsInputLevel => '入力レベル';

  @override
  String get settingsLanguage => '言語';

  @override
  String get settingsLicences => 'ライセンス';

  @override
  String get settingsLicencesNotices => 'サードパーティの通知';

  @override
  String get settingsLicencesPackages => 'パッケージ';

  @override
  String get settingsMoveDown => '下へ移動';

  @override
  String get settingsMoveUp => '上へ移動';

  @override
  String get settingsNoiseDefault => 'ノイズ抑制をデフォルトで有効にする';

  @override
  String get settingsNotifications => '通知';

  @override
  String get settingsNotifyCalls => '着信';

  @override
  String get settingsNotifyFax => 'ファクス';

  @override
  String get settingsNotifyHidePreview => '送信者と本文を隠す';

  @override
  String get settingsNotifyHidePreviewHint => 'NeoPBX と新しいメッセージのみを表示し、クイック返信は表示しません。';

  @override
  String get settingsNotifyMeetings => '会議';

  @override
  String get settingsNotifyMessages => 'メッセージ';

  @override
  String get settingsNotifyMissed => '不在着信';

  @override
  String get settingsNotifyOngoing => '通話中の通話';

  @override
  String get settingsNotifyPermissionOff => '端末の設定で通知がオフになっています。';

  @override
  String get settingsNotifyVoicemail => '留守番電話';

  @override
  String get settingsOpenPhoneSettings => '端末の設定を開く';

  @override
  String get settingsPermissionDefault => 'まだ確認していません';

  @override
  String get settingsPermissionDenied => 'ブロック中';

  @override
  String get settingsPermissionGranted => '許可済み';

  @override
  String get settingsPhoneCallList => '端末の通話履歴に通話を表示する';

  @override
  String get settingsPhoneSystemActive => 'ダイヤルパッドの発信元';

  @override
  String get settingsPhoneSystemName => 'この端末での名前';

  @override
  String get settingsPhoneSystemRename => '名前を変更';

  @override
  String get settingsPhoneSystemRenameTitle => '電話システムの名前を変更';

  @override
  String get settingsPlayTone => '着信音を再生';

  @override
  String get settingsRemove => 'この電話から削除';

  @override
  String get settingsRemoveEmergency => '緊急通報の通話中です。先に通話を終了してください。';

  @override
  String get settingsRemoveText => 'アプリはサインアウトし、この電話システムを削除します。後でもう一度追加できます。';

  @override
  String settingsRemoveTitle(String name) {
    return '$name を削除しますか?';
  }

  @override
  String get settingsRingTone => '着信音';

  @override
  String get settingsRingToneSystem => '端末のデフォルト';

  @override
  String get settingsRouteBluetooth => 'Bluetoothまたはヘッドセット';

  @override
  String get settingsRouteEarpiece => '受話口';

  @override
  String get settingsRouteSpeaker => 'スピーカー';

  @override
  String get settingsRunSetup => '初期設定をもう一度行う';

  @override
  String get settingsSameAsPhone => '電話の設定に合わせる';

  @override
  String get settingsSecurity => 'セキュリティ';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: サーバー $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: バージョン不明';
  }

  @override
  String get settingsSessionsAndDevices => 'セッションと端末';

  @override
  String get settingsSessionsThisPhone => 'この端末';

  @override
  String get settingsSignInAgain => 'もう一度サインイン';

  @override
  String get settingsSignOutAfterCall => '通話が終わるとサインアウトします。';

  @override
  String get settingsSignOutNotDeleted => 'サインアウトしました。保存されたサインイン情報をこのデバイスからまだ削除できていません。NeoPBX が再試行します。';

  @override
  String get settingsSignOutPhone => 'この端末からサインアウト';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return '再度サインインするまで、この端末で $name からの着信を受けられなくなります。';
  }

  @override
  String get settingsSmartPaste => 'スマート貼り付け';

  @override
  String get settingsSmartPasteHint => 'クリップボードに電話番号があるときに発信や貼り付けを提案します。';

  @override
  String get settingsStaySignedIn => 'サインインしたままにする';

  @override
  String get settingsStopTest => '停止';

  @override
  String get settingsTestMic => 'マイクをテスト';

  @override
  String get settingsTestSpeaker => 'テスト音を再生';

  @override
  String get settingsTitle => '設定';

  @override
  String get settingsToneBright => '明るい';

  @override
  String get settingsToneChord => '和音';

  @override
  String get settingsToneClassic => 'クラシック';

  @override
  String get settingsToneSoft => 'やわらか';

  @override
  String settingsVersion(String version) {
    return 'バージョン $version';
  }

  @override
  String get settingsVibration => 'バイブレーション';

  @override
  String get setupAudioText => '何か話してください。マイクが声を拾うとバーが動きます。';

  @override
  String get setupAudioTitle => '音声をテスト';

  @override
  String get setupMicAllow => 'マイクを許可';

  @override
  String get setupMicAllowed => 'マイクが許可されました。';

  @override
  String get setupMicText => 'NeoPBXは通話の発信と着信にマイクを使用します。音声は通話中のみ送信されます。';

  @override
  String get setupNotificationsAllowed => '通知が許可されました。';

  @override
  String get setupNotificationsText => 'NeoPBXは着信、メッセージ、留守番電話をお知らせするために通知を使用します。';

  @override
  String get setupPlayTestSound => 'テスト音を再生';

  @override
  String get setupSkip => 'スキップ';

  @override
  String get setupStart => '始める';

  @override
  String setupStep(String current, String total) {
    return 'ステップ $current/$total';
  }

  @override
  String get setupSystemText => 'ダイヤルパッドからの発信はこの電話システムを通ります。他のシステムは後で設定から追加できます。';

  @override
  String get setupSystemTitle => '電話システムを選択';

  @override
  String get signIn => 'サインイン';

  @override
  String get signInAddressNotAllowed => 'お使いのアドレスからはこの電話システムに接続できません。';

  @override
  String get signInCode => 'コード';

  @override
  String get signInCodeText => '認証アプリを開き、この電話システム用に表示される 6 桁を入力してください。';

  @override
  String get signInCodeTitle => 'コードを入力';

  @override
  String get signInEnrolAccountNote => '続行する前に、この電話システムを信頼できるか確認してください。コードを作成したアカウントでこの端末にサインインします。';

  @override
  String get signInEnrolCameraDenied => 'QR コードをスキャンするには端末の設定でカメラへのアクセスを許可するか、代わりに設定ファイルを読み込んでください。';

  @override
  String get signInEnrolCameraUnavailable => 'この端末ではカメラを利用できません。代わりに設定ファイルを読み込んでください。';

  @override
  String get signInEnrolConfirm => 'この電話システムにサインイン';

  @override
  String get signInEnrolExpired => 'この設定コードは期限切れか、すでに使用されています。ウェブコンソールで新しく作成してからやり直してください。';

  @override
  String get signInEnrolInvalid => 'その設定コードまたはファイルは無効です。';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'この端末にはこの電話システムの $account がすでに登録されています。続行するとそのサインインを置き換えます。';
  }

  @override
  String signInEnrolServer(String host) {
    return '電話システム: $host';
  }

  @override
  String get signInEnrolTitle => '設定の確認';

  @override
  String get signInErrorUnknown => '問題が発生しました。もう一度お試しください。';

  @override
  String get signInImportFile => '設定ファイルを読み込む';

  @override
  String signInInviteAccount(String name, String username) {
    return 'アカウント: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'このコードは使えません。コードを渡した人に新しいコードを頼んでください。';

  @override
  String get signInInviteNeedsBrowser => 'この電話システムでは、このアプリでは設定できない2つ目の要素が必要です。リンクをブラウザーで開いてパスワードを設定し、ここでサインインしてください。';

  @override
  String get signInInviteNote => '本人であり、この電話システムを信頼できる場合にだけ続けてください。次にサインイン方法を選びます。';

  @override
  String get signInInviteTitle => 'あなたへの招待';

  @override
  String get signInMustEnrol => '電話システムは先に第 2 要素を求めています。ウェブコンソールで設定してから、ここでサインインしてください。';

  @override
  String get signInNoKeyring => 'このコンピューターには、サインイン情報を安全に保管するキーリングがありません。GNOME Keyring または KWallet を設定してから、もう一度お試しください。';

  @override
  String get signInNoMethods => 'この電話システムには、このアプリからサインインする方法がありません。';

  @override
  String get signInOtherAddress => '別のアドレスを使う';

  @override
  String get signInPasskey => 'パスキーでサインイン';

  @override
  String get signInPasskeyFailed => 'パスキーでのサインインに失敗しました。';

  @override
  String get signInPasskeyNone => 'この電話システム用のパスキーがこの端末に見つかりませんでした。';

  @override
  String signInPresetServer(String host) {
    return 'このサーバーは管理者が設定しました: $host';
  }

  @override
  String signInProvider(String name) {
    return '$name でサインイン';
  }

  @override
  String signInProviderFailed(String name) {
    return '$name でのサインインが完了しませんでした。';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'この電話システムは、まだ $name でアプリにサインインできません。パスワードでサインインするか、管理者に問い合わせてください。';
  }

  @override
  String get signInRecoverySaved => '保存しました';

  @override
  String get signInRecoveryText => 'このスマートフォンをなくしたとき、各コードで1回サインインできます。安全な場所に保管してください。表示されるのは今だけです。';

  @override
  String get signInRecoveryTitle => 'リカバリーコードを保存してください';

  @override
  String get signInScanQr => 'QR コードをスキャン';

  @override
  String get signInSessionAfterCall => 'セッションが終了しました。この通話の後でもう一度サインインしてください。';

  @override
  String get signInSessionEnded => 'サーバー上でセッションが終了したため、もう一度サインインする必要があります。';

  @override
  String get signInSessionMigrated => 'アプリのサインイン方式が更新されたため、もう一度サインインする必要があります。';

  @override
  String get signInSessionNotSaved => '新しいサインインをこのデバイスに保存できませんでした。デバイスまたはキーリングのロックを解除し、ストレージを確認してから、もう一度サインインしてください。';

  @override
  String get signInSessionReused => 'このサインインの古いコピーが使われたため、安全のため終了しました。もう一度サインインし、セッションで見覚えのないデバイスがないか確認してください。';

  @override
  String get signInSessionUnknown => 'この電話システムはこのサインインをもう認識していません。もう一度サインインしてください。';

  @override
  String get signInSetupNewPassword => '新しいパスワード';

  @override
  String get signInSetupPasskey => 'このスマートフォンでパスキーを使う';

  @override
  String get signInSetupPasswordMismatch => '2つのパスワードが一致しません。';

  @override
  String get signInSetupRepeatPassword => 'パスワードをもう一度入力';

  @override
  String get signInSetupSavePassword => 'パスワードを保存';

  @override
  String get signInSetupText => 'これからはこれでサインインします。管理者を含め、ほかの誰にも知られません。';

  @override
  String get signInSetupTitle => 'サインイン方法を選んでください';

  @override
  String signInTitle(String name) {
    return '$name にサインイン';
  }

  @override
  String get signInUseAppCode => 'アプリのコードを使う';

  @override
  String get signInUseRecovery => 'リカバリーコードを使う';

  @override
  String get signOut => 'サインアウト';

  @override
  String get speaker => 'スピーカー';

  @override
  String get speechMakeTranscript => '文字起こし';

  @override
  String get speechMakeTranscriptAgain => 'もう一度文字起こし';

  @override
  String get speechSummaryPending => '要約を作成中です。';

  @override
  String get speechSummaryTitle => '要約';

  @override
  String speechTranscriptFailed(String reason) {
    return '文字起こしなし：$reason';
  }

  @override
  String get speechTranscriptPending => '文字起こしを作成中です。';

  @override
  String get speechTranscriptSilent => '誰も話していません。';

  @override
  String get speechTranscriptTitle => '文字起こし';

  @override
  String get statusActive => '有効';

  @override
  String get statusAvailable => '在席';

  @override
  String get statusAvailableDetail => 'すべてのデバイスで着信します';

  @override
  String get statusAway => '不在';

  @override
  String get statusAwayDetail => '着信は続き、チームには離席中と表示されます';

  @override
  String statusChange(String status) {
    return 'あなたのステータス: $status。ステータスを変更';
  }

  @override
  String get statusClear => 'ステータスをクリア';

  @override
  String get statusCustomTime => '時刻を選択';

  @override
  String get statusDnd => '応答不可';

  @override
  String get statusDndDetail => '着信はボイスメールに転送されます';

  @override
  String get statusDuration1h => '1時間';

  @override
  String get statusDuration2h => '2時間';

  @override
  String get statusDuration30m => '30分';

  @override
  String get statusDuration4h => '4時間';

  @override
  String get statusDuration8h => '8時間';

  @override
  String get statusNoRingDetail => 'お使いの端末では着信音が鳴りません';

  @override
  String get statusRevertTo => '終了後に戻すステータス';

  @override
  String get statusSave => '保存';

  @override
  String get statusTitle => 'あなたのステータス';

  @override
  String statusUntilShort(String time) {
    return '$timeまで';
  }

  @override
  String get stayChannel => '接続';

  @override
  String get stayConnecting => '接続中';

  @override
  String stayMissed(String time) {
    return 'NeoPBX は停止していました。$time から着信音が鳴っていません。';
  }

  @override
  String get stayOffline => '今は着信しません';

  @override
  String get stayOpenAgain => 'NeoPBX を開くと再接続します。';

  @override
  String get stayReady => '通話を受けられます';

  @override
  String get staySetting => '着信のために接続を保つ';

  @override
  String get staySettingText => 'このアプリにはプッシュサービスがないため、閉じていても着信できるように接続を保ちます。バッテリーを消費します。';

  @override
  String staySystemsAway(String names) {
    return '$names に接続していません';
  }

  @override
  String get stepUpCode => 'アプリのコード';

  @override
  String get stepUpCodeHint => 'またはリカバリーコードのいずれか。';

  @override
  String get stepUpCodeRequired => 'コードを入力してください。';

  @override
  String get stepUpConfirm => '確認';

  @override
  String get stepUpFailed => 'パスワードまたはコードが違います。';

  @override
  String get stepUpMessage => 'この変更にはもう一度パスワードが必要です。';

  @override
  String get stepUpPasskey => 'パスキーを使う';

  @override
  String get stepUpPasskeyFailed => 'うまくいきませんでした。PIN のないセキュリティキーにはパスワードも必要です。';

  @override
  String get stepUpPassword => 'パスワード';

  @override
  String get stepUpPasswordRequired => 'パスワードを入力してください。';

  @override
  String stepUpProvider(String name) {
    return '$name で本人であることを確認してください。ブラウザーで開き、その後アプリに戻ります。';
  }

  @override
  String get stepUpProviderContinue => '続ける';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'この端末のブラウザーで $name を開けませんでした。ブラウザーをインストールするか有効にして、もう一度お試しください。';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name は本人であることを確認しましたが、サインインした時刻を伝えなかったため、NeoPBX は受け入れられません。管理者が $name にサインイン時刻を送らせる必要があります。';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name が再サインインを求めなかったため、本人であることを確認できませんでした。$name からサインアウトし、もう一度サインインしてから再度お試しください。';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return '$name に別の人としてサインインしました。ご自身のアカウントでサインインしてから再度お試しください。';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name は本人であることを確認しませんでした。サインインがキャンセルまたは拒否されました。';
  }

  @override
  String get stepUpProviderSignedOut => 'その間にサインアウトされました。もう一度サインインして、変更をやり直してください。';

  @override
  String get stepUpProviderTooLate => '確認に時間がかかりすぎました。もう一度お試しください。';

  @override
  String stepUpProviderUnavailable(String name) {
    return '現在 $name に接続できません。しばらくしてからもう一度お試しください。';
  }

  @override
  String get stepUpTitle => '本人確認';

  @override
  String get stop => '停止';

  @override
  String get systemsAdd => '電話システムを追加';

  @override
  String systemsDetail(String name, String number) {
    return '$name、内線 $number';
  }

  @override
  String get systemsHeading => '電話システム';

  @override
  String get systemsSignedOut => 'サインアウト済み';

  @override
  String get systemsTitle => '電話システム';

  @override
  String get tabsChat => 'チャット';

  @override
  String get tabsContacts => '連絡先';

  @override
  String get tabsFax => 'ファクス';

  @override
  String get tabsRecent => '履歴';

  @override
  String tabsRecentCount(String count) {
    return '履歴 ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return '履歴、不在着信 $count 件';
  }

  @override
  String get tabsTeam => 'チーム';

  @override
  String get tabsVoicemail => 'ボイスメール';

  @override
  String get teamAllDepartments => 'すべての部署';

  @override
  String get teamChatAction => 'チャット';

  @override
  String get teamDepartment => '部署';

  @override
  String get teamEmptyText => '同僚とそのステータスがここに表示されます。';

  @override
  String get teamEmptyTitle => '表示する同僚はいません';

  @override
  String get teamEveryone => '全員';

  @override
  String teamExtensionLine(String number) {
    return '内線 $number';
  }

  @override
  String get teamFavourite => 'お気に入り';

  @override
  String get teamFavouriteFailed => 'お気に入りを保存できませんでした。もう一度お試しください。';

  @override
  String get teamFavourites => 'お気に入り';

  @override
  String get teamFavouritesOnly => 'お気に入りのみ表示';

  @override
  String get teamLoadFailed => '同僚を読み込めませんでした。';

  @override
  String get teamNobodyMatches => '一致するメンバーはいません。';

  @override
  String get teamNumbers => '番号';

  @override
  String get teamPresenceOffline => 'オフライン';

  @override
  String get teamPresenceOnCall => '通話中';

  @override
  String get teamPresenceOnHold => '保留中';

  @override
  String get teamPresenceRinging => '呼び出し中';

  @override
  String get teamQueueBreak => '休憩中';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state、待機なし';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state、$count 件待機中';
  }

  @override
  String get teamSearch => 'チームを検索';

  @override
  String get teamStatusCustom1 => '昼休み';

  @override
  String get teamStatusCustom2 => '出張';

  @override
  String get teamStatusNote => 'ステータス';

  @override
  String get themeDark => 'ダーク';

  @override
  String get themeLight => 'ライト';

  @override
  String get today => '今日';

  @override
  String get undo => '元に戻す';

  @override
  String get updateAllow => 'NeoPBX が自分のアップデートをインストールしてよいか、Android が一度だけ確認します。';

  @override
  String get updateAllowButton => '許可';

  @override
  String get updateBlocked => 'このスマートフォンではアップデートが許可されていません。管理者に確認してください。';

  @override
  String get updateBusy => '通話中やファックスの送信中はできません。終わってからもう一度お試しください。';

  @override
  String get updateByAdmin => 'このアプリは管理者がアップデートします。';

  @override
  String updateDeveloper(String version) {
    return 'Android はバージョン $version を受け付けませんでした。Google が開発者をまだ確認していません。スマートフォンの開発者向けオプションで許可できます。';
  }

  @override
  String get updateInstall => 'アップデート';

  @override
  String get updateInstallText => 'NeoPBX は一時的に閉じます。開く前でも、すぐにまた着信します。';

  @override
  String get updateLook => 'アップデートを確認';

  @override
  String get updateLooking => 'アップデートを確認中…';

  @override
  String get updateNetwork => 'Android がアップデートを確認できませんでした。インターネットに接続してもう一度お試しください。';

  @override
  String get updateNoPackage => '新しいバージョンには、このデバイス用のパッケージがありません。';

  @override
  String get updateNoSpace => 'アップデートに必要な空き容量がありません。';

  @override
  String get updateOtherApp => 'NeoPBX をインストールしたアプリがアップデートも行います。';

  @override
  String get updateOwnBuild => 'このコピーは NeoPBX が作成したものではないため、アップデートを受け取りません。';

  @override
  String updateReady(String version) {
    return 'バージョン $version の準備ができました。';
  }

  @override
  String get updateTitle => 'アップデート';

  @override
  String get updateUpToDate => 'NeoPBX は最新です。';

  @override
  String updateWaitsWifi(String version) {
    return 'バージョン $version が公開されました。Wi-Fi に接続するとダウンロードします。';
  }

  @override
  String get updateWifiOnly => 'Wi-Fi でのみダウンロード';

  @override
  String get username => 'ユーザー名';

  @override
  String get voicemailAccessDenied => 'このボイスメールボックスを表示または変更する権限がありません。';

  @override
  String get voicemailActionFailed => 'うまくいきませんでした。もう一度試してください。';

  @override
  String get voicemailActiveGreeting => '有効な応答メッセージ';

  @override
  String get voicemailAudioFailed => '録音を再生できませんでした。もう一度試してください。';

  @override
  String get voicemailAudioOutput => '音声出力';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return '音声出力: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'オフ: 発信者はメッセージを残せません';

  @override
  String get voicemailBoxPicker => 'ボイスメールボックス';

  @override
  String get voicemailCallBack => '折り返し電話';

  @override
  String get voicemailChatUnavailable => 'この同僚とのチャットを開けませんでした。';

  @override
  String get voicemailColCaller => '発信者';

  @override
  String get voicemailColLength => '長さ';

  @override
  String get voicemailColReceived => '受信日時';

  @override
  String get voicemailDelete => 'メッセージを削除';

  @override
  String get voicemailDeletedDone => 'メッセージを削除しました。';

  @override
  String get voicemailDeliveryAttach => '録音を添付したメール';

  @override
  String get voicemailDeliveryAttachDelete => '録音を添付したメール、その後削除';

  @override
  String get voicemailDeliveryNone => 'メールなし';

  @override
  String get voicemailDeliveryNotify => 'リンク付きのメール';

  @override
  String get voicemailEarpiece => '受話口';

  @override
  String get voicemailEmptyFiltered => 'フィルターに一致するメッセージはありません。';

  @override
  String get voicemailEmptyText => 'あなた宛てのメッセージと、聞くことができるボックスがここに表示されます。';

  @override
  String get voicemailEmptyTitle => 'メッセージはありません';

  @override
  String get voicemailFilterAll => 'すべて';

  @override
  String get voicemailFilterHeard => '再生済み';

  @override
  String get voicemailFilterNew => '新着';

  @override
  String get voicemailForward => '転送';

  @override
  String get voicemailForwardHint => '転送先にコピーが届き、このボックスにもメッセージは残ります。';

  @override
  String get voicemailForwardPick => 'ボイスメールボックスを選択';

  @override
  String get voicemailForwardTitle => 'メッセージを転送';

  @override
  String voicemailForwardedDone(String box) {
    return '$box にコピーを送りました。';
  }

  @override
  String get voicemailGreetingBusy => '通話中';

  @override
  String get voicemailGreetingBusyHint => '別の通話中に流れます。';

  @override
  String get voicemailGreetingByPhone => '電話で録音';

  @override
  String get voicemailGreetingDefault => '既定のアナウンス';

  @override
  String get voicemailGreetingDelete => '挨拶を削除';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return '挨拶「$greeting」を削除しますか？既定のアナウンスが再び流れます。';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'この挨拶を削除しますか？';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return '挨拶「$greeting」を削除しました。';
  }

  @override
  String get voicemailGreetingName => 'あなたの名前';

  @override
  String get voicemailGreetingNameHint => '既定のアナウンスで番号の代わりに読み上げられます。';

  @override
  String get voicemailGreetingRecordedState => '録音済み';

  @override
  String get voicemailGreetingTemporary => '一時的';

  @override
  String get voicemailGreetingTemporaryHint => 'オンの間はほかの挨拶の代わりに流れます。休暇中などに使います。';

  @override
  String get voicemailGreetingUnavailable => '不在';

  @override
  String get voicemailGreetingUnavailableHint => '誰も出ないとき、またはオンラインの電話がないときに流れます。';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return '挨拶「$greeting」を保存しました。';
  }

  @override
  String get voicemailGreetingUploadedState => 'アップロード済み';

  @override
  String get voicemailGreetingsFailed => '挨拶を読み込めませんでした。';

  @override
  String get voicemailGroupAdmin => 'ボイスメールボックス';

  @override
  String get voicemailGroupMenu => 'ダイヤルインメニュー';

  @override
  String get voicemailGroupMenuDesc => '電話で *97 をダイヤルするか、外部から電話してボイスメールボックスと PIN を入力します。';

  @override
  String get voicemailGroupTemporary => '一時的な挨拶';

  @override
  String get voicemailHeadphones => 'ヘッドホン';

  @override
  String get voicemailLanguageDe => 'ドイツ語';

  @override
  String get voicemailLanguageDefault => '部署と同じ';

  @override
  String get voicemailLanguageEn => '英語';

  @override
  String get voicemailListFailed => 'メッセージを読み込めませんでした。';

  @override
  String get voicemailListen => '聞く';

  @override
  String get voicemailLoadFailed => 'あなたのボイスメールボックスを読み込めませんでした。';

  @override
  String get voicemailLoadMore => 'さらに表示';

  @override
  String get voicemailLockedUntil => 'PIN の誤りによりロック中、解除予定:';

  @override
  String get voicemailMailAddressInvalid => '有効なメールアドレスを入力するか、空のままにしてください。';

  @override
  String get voicemailMarkHeard => '再生済みにする';

  @override
  String get voicemailMarkNew => '新着にする';

  @override
  String get voicemailMicDeniedText => '応答メッセージを録音するには NeoPBX にマイクの許可が必要です。端末の設定で NeoPBX のマイクをオンにして、もう一度試してください。';

  @override
  String voicemailNewCount(String count) {
    return '新着 $count 件';
  }

  @override
  String get voicemailNoBox => 'あなたのアカウントには内線がないため、ボイスメールボックスもありません。';

  @override
  String get voicemailNoForwardTargets => '転送できる他のボイスメールボックスがありません。';

  @override
  String get voicemailPause => '一時停止';

  @override
  String get voicemailPinAgain => '同じ PIN をもう一度';

  @override
  String get voicemailPinChange => 'PIN を変更…';

  @override
  String get voicemailPinChoose => 'PIN を設定…';

  @override
  String get voicemailPinInvalid => '4〜12桁の数字を入力してください。';

  @override
  String get voicemailPinMismatch => '2 つの PIN が一致しません。';

  @override
  String get voicemailPinNew => '新しい PIN';

  @override
  String get voicemailPinRules => '数字のみ、4 桁以上。同じ数字の繰り返し、1234 のような並び、内線番号は使えません。';

  @override
  String get voicemailPinSave => 'PIN を保存';

  @override
  String get voicemailPinSaved => 'PIN を保存しました。';

  @override
  String get voicemailPinSetHelp => 'このボイスメールボックスには PIN があります。';

  @override
  String get voicemailPinUnsetHelp => 'PIN がない場合、ボイスメールボックスは自分の電話からのみ開けます。';

  @override
  String get voicemailPlay => '再生';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return '再生速度: $speed';
  }

  @override
  String get voicemailRecordAgain => 'もう一度録音';

  @override
  String voicemailRecordGreeting(String greeting) {
    return '$greetingを録音';
  }

  @override
  String get voicemailRecording => '録音中';

  @override
  String get voicemailScrubPosition => 'メッセージ内の再生位置';

  @override
  String get voicemailSelectMessage => 'メッセージを選択すると再生と文字起こしを表示します。';

  @override
  String get voicemailSetDelivery => '新着メッセージのメール';

  @override
  String get voicemailSetDeliveryHelp => '下のアドレスに送られます。なければアカウントのアドレスに送られます。';

  @override
  String get voicemailSetEnabled => '発信者がメッセージを残せる';

  @override
  String get voicemailSetEnabledHelp => 'オフ: 誰もボイスメールボックスに届かず、メッセージランプは消えたままです。';

  @override
  String get voicemailSetLanguage => 'アナウンスの言語';

  @override
  String get voicemailSetLanguageHelp => '発信者とダイヤルインメニューが聞く言語です。';

  @override
  String get voicemailSetLocked => 'ロック';

  @override
  String get voicemailSetMailAddress => 'メールアドレス';

  @override
  String get voicemailSetMailAddressHelp => '空欄: あなたのアカウントのアドレス。';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => 'メッセージの前に発信者を読み上げる';

  @override
  String get voicemailSetPlayReceivedAt => 'メッセージの受信日時を読み上げる';

  @override
  String get voicemailSetSkipPin => '自分の電話からは PIN 不要';

  @override
  String get voicemailSetSkipPinHelp => '自分の端末で *97 をダイヤルすると、すぐにボイスメールボックスが開きます。';

  @override
  String get voicemailSetTakeUnanswered => '応答のない通話を受ける';

  @override
  String get voicemailSetTakeUnansweredHelp => '応答なし、話し中、電話が見つからない通話をどの転送ルールも受けないとき、ここに届きます。';

  @override
  String get voicemailSetTemporary => '一時的な挨拶を流す';

  @override
  String get voicemailSetTemporaryHelp => '発信者はほかの挨拶の代わりにこれを聞きます。';

  @override
  String get voicemailSetTemporaryMissing => '先に一時的な挨拶を録音またはアップロードしてください。';

  @override
  String get voicemailSettingsChangedMeanwhile => 'その間にボイスメールの設定が変更されました。現在の状態が表示されています。変更をもう一度行ってください。';

  @override
  String get voicemailSettingsSaved => 'ボイスメールの設定を保存しました。';

  @override
  String get voicemailStateHeard => '再生済み';

  @override
  String get voicemailStateNew => '新着';

  @override
  String get voicemailTabGreetings => '挨拶';

  @override
  String voicemailTabNewLabel(String count) {
    return 'ボイスメール、新着 $count 件';
  }

  @override
  String get voicemailTabSettings => '設定';

  @override
  String get voicemailUnknownCaller => '不明な発信者';

  @override
  String get voicemailUnlock => 'ロックを解除';

  @override
  String get voicemailUnlocked => 'ロックを解除しました。';

  @override
  String get yesterday => '昨日';
}
