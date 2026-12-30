// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for English (`en`).
class AppLocalizationsEn extends AppLocalizations {
  AppLocalizationsEn([String locale = 'en']) : super(locale);

  @override
  String get addAddress => 'Address';

  @override
  String get addChecking => 'Checking the address';

  @override
  String get addErrorAppTooOld => 'This app is too old for the phone system. Update the app and try again.';

  @override
  String get addErrorCertificate => 'The certificate of this address is not valid, so the app does not connect.';

  @override
  String get addErrorEmpty => 'Type the address first.';

  @override
  String get addErrorHttp => 'The app only connects over https.';

  @override
  String get addErrorInvalid => 'This is not an address. Type it like pbx.example.com.';

  @override
  String get addErrorNetwork => 'The address cannot be reached. Check it and the connection.';

  @override
  String get addErrorNotNeopbx => 'No NeoPBX answers at this address.';

  @override
  String get addErrorServerTooOld => 'This phone system is too old for the app. Ask your administrator to update it.';

  @override
  String get addText => 'Type the address of your phone system. Your administrator can tell you what it is.';

  @override
  String get answer => 'Answer';

  @override
  String get askFirst => 'Ask first';

  @override
  String get audio => 'Audio';

  @override
  String get backToCall => 'Back to the call';

  @override
  String get barSettings => 'Settings';

  @override
  String barSystem(String name) {
    return 'Phone system: $name. Switch';
  }

  @override
  String get call => 'Call';

  @override
  String get callActionNotSent => 'That didn\'t go through. The server cannot be reached.';

  @override
  String callAddBusy(String name) {
    return '$name is busy';
  }

  @override
  String callAddDeclined(String name) {
    return '$name declined';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name did not answer';
  }

  @override
  String get callAddNow => 'Add to call';

  @override
  String get callAddPerson => 'Add person';

  @override
  String callAddRinging(String name) {
    return 'Ringing $name…';
  }

  @override
  String get callAddTitle => 'Add a person to the call';

  @override
  String callAddUnavailable(String name) {
    return '$name could not be reached';
  }

  @override
  String callAnd(String first, String second) {
    return '$first and $second';
  }

  @override
  String get callControls => 'Call controls';

  @override
  String callDoorCamera(String name) {
    return 'Camera of $name';
  }

  @override
  String get callDoorNotOpened => 'The door could not be opened. Try again.';

  @override
  String get callDoorOpen => 'Open the door';

  @override
  String get callDoorOpened => 'Door opened';

  @override
  String callElsewhereOnDevice(String device) {
    return 'In a call on your $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'The call could not be taken. It stays on $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Take it here';

  @override
  String get callElsewhereTaking => 'Taking the call…';

  @override
  String get callEmergencyMayNotBeOut =>
      'The emergency call may not have gone out. Use another phone if you can. Still trying.';

  @override
  String get callEmergencyNotPlaced => 'The emergency call did not go out. Use another phone.';

  @override
  String get callEmergencyOpen => 'Open phone dialer';

  @override
  String get callEmergencyText => 'Emergency numbers go through your phone\'s own dialer, never through NeoPBX.';

  @override
  String get callEmergencyThroughPbx => 'This device has no phone dialer, so the emergency call goes through NeoPBX.';

  @override
  String get callEmergencyTitle => 'Emergency call';

  @override
  String get callEmergencyUsePhone => 'The emergency call has not gone out yet. Use another phone if you can.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Waiting for the connection, $seconds s left';
  }

  @override
  String get callEndAnsweredElsewhere => 'Answered on another device.';

  @override
  String get callEndBusy => 'The line was busy.';

  @override
  String get callEndDeclined => 'The call was declined.';

  @override
  String get callEndFailed => 'The call failed.';

  @override
  String get callEndLocal => 'You ended the call.';

  @override
  String get callEndMicrophone => 'The call needs a microphone.';

  @override
  String get callEndMoved => 'Moved to another device';

  @override
  String get callEndNetwork => 'The connection was lost.';

  @override
  String get callEndNoAnswer => 'Nobody answered.';

  @override
  String get callEndNotFound => 'This number does not exist.';

  @override
  String get callEndRemote => 'The other side hung up.';

  @override
  String get callEndTransferred => 'The call was transferred.';

  @override
  String get callEndUnavailable => 'Nobody could be reached.';

  @override
  String get callErrorDeviceLimit =>
      'You already use as many devices as you may. Remove one under Your devices in the settings.';

  @override
  String get callErrorNetwork => 'The server cannot be reached.';

  @override
  String get callErrorNoExtension => 'Your account has no extension yet. Ask an administrator for one.';

  @override
  String get callErrorRegistrationRefused => 'The phone system refused the sign-in.';

  @override
  String get callErrorSignedOut => 'You were signed out. Sign in again to take calls.';

  @override
  String callFaxIn(String box) {
    return 'Incoming fax, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Outgoing fax, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Page $page';
  }

  @override
  String get callFaxTaken => 'The fax goes to your fax box.';

  @override
  String get callFindColleague => 'Find a colleague';

  @override
  String get callHandOver => 'Hand over';

  @override
  String callHandOverTo(String name, String target) {
    return 'Hand $name over to $target';
  }

  @override
  String get callHangUp => 'Hang up';

  @override
  String get callHangupDropped =>
      'Hung up here, but the hang-up didn\'t reach the server: the other side may still be connected.';

  @override
  String get callHangupNotSent =>
      'Hung up here, but the other side may still be connected. The hang-up goes out as soon as the server is back.';

  @override
  String get callHangupSent => 'The hang-up reached the server.';

  @override
  String get callHereNow => 'This call is here now';

  @override
  String get callHoldAnswer => 'Hold and answer';

  @override
  String callIncomingFrom(String name) {
    return 'Incoming call from $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Incoming on $line';
  }

  @override
  String get callJoin => 'Join';

  @override
  String get callKeyOffOnHold => 'Works once you resume the call';

  @override
  String get callKeyOffReconnecting => 'Works again once the call is back';

  @override
  String get callKeyOffTwoCalls => 'Works with one call: join or end the other first';

  @override
  String get callKeyOffUntilAnswered => 'Works once the call is answered';

  @override
  String get callKeyUnconfirmed => 'Your keypad entry may not have gone through.';

  @override
  String callMicChanged(String name) {
    return 'Microphone changed to $name';
  }

  @override
  String get callMicChangedUnnamed => 'Microphone changed to the computer\'s default';

  @override
  String get callMicMissing => 'Your microphone is off: the other side can\'t hear you.';

  @override
  String get callMicOpen => 'Open phone settings';

  @override
  String get callMicText =>
      'NeoPBX needs the microphone to make and take calls. Turn on Microphone for NeoPBX in the phone’s settings, then come back.';

  @override
  String get callMicTitle => 'Allow the microphone';

  @override
  String get callMicTurnOn => 'Turn on microphone';

  @override
  String get callMove => 'Move this call';

  @override
  String get callMoveBack => 'Move back to this phone';

  @override
  String get callMoveCall => 'Move call';

  @override
  String callMoveDone(String device) {
    return 'The call moved to $device.';
  }

  @override
  String get callMoveFailed => 'The call could not move. It stays here.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device is busy. The call stays here.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device declined. The call stays here.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device did not answer. The call stays here.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Nobody pressed 1 on $device. The call stays here.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device cannot be reached. The call stays here.';
  }

  @override
  String get callMoveMobile => 'My mobile';

  @override
  String get callMoveNone => 'None of your other devices is connected.';

  @override
  String callMoveRinging(String device) {
    return 'Ringing on $device…';
  }

  @override
  String get callNoise => 'Noise suppression';

  @override
  String callNowOn(String device) {
    return 'Now on $device';
  }

  @override
  String callOnHold(String time) {
    return 'On hold $time';
  }

  @override
  String get callPermAllow => 'Allow';

  @override
  String get callPermBluetoothReason => 'NeoPBX needs Bluetooth access to route calls to your headset.';

  @override
  String get callPermMicReason => 'NeoPBX needs the microphone so the other person can hear you.';

  @override
  String get callPermNotificationsReason =>
      'NeoPBX needs notifications so you see incoming calls when the screen is locked.';

  @override
  String get callQualityFair => 'Fair connection';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Poor connection';

  @override
  String get callQualityReasonJitter => 'uneven delay (jitter)';

  @override
  String get callQualityReasonLatency => 'long delay';

  @override
  String get callQualityReasonNoAudio => 'no audio arrives';

  @override
  String get callQualityReasonPacketLoss => 'high packet loss';

  @override
  String callReconnecting(String seconds) {
    return 'Reconnecting, $seconds s';
  }

  @override
  String get callReply => 'Reply with a message';

  @override
  String get callReplyBusy => 'I’m on another call. Please leave a message.';

  @override
  String get callReplyChat => 'Can you send me a chat message?';

  @override
  String get callReplyLater => 'I’ll call you back in a few minutes.';

  @override
  String get callReplyOwn => 'Or write your own';

  @override
  String get callReplySend => 'Send and decline';

  @override
  String callReplyTitle(String name) {
    return 'Reply to $name';
  }

  @override
  String get callResume => 'Resume';

  @override
  String get callRouteCar => 'Car audio';

  @override
  String get callRouteWired => 'Wired headset';

  @override
  String get callSecondCall => 'Second call';

  @override
  String get callSendNow => 'Send now';

  @override
  String get callSendVoicemail => 'Send to voicemail';

  @override
  String get callStateConnecting => 'Connecting';

  @override
  String get callStateDialing => 'Calling';

  @override
  String get callStateRemoteHeld => 'Held by the other side';

  @override
  String get callStateRingingOut => 'Ringing';

  @override
  String get callSwap => 'Swap';

  @override
  String get callSystemInCall => 'In a call';

  @override
  String get callSystemIncoming => 'Incoming call';

  @override
  String get callSystemIncomingVideo => 'Incoming video call';

  @override
  String get callSystemMuted => 'Muted';

  @override
  String get callSystemOnHold => 'On hold';

  @override
  String get callSystemOnHoldMuted => 'On hold, muted';

  @override
  String get callTakeFax => 'Take as fax';

  @override
  String get callTonesSent => 'Tones sent';

  @override
  String get callTransfer => 'Transfer';

  @override
  String callTransferDone(String name, String target) {
    return '$name is now with $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'Sending $name to $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Transfer $name';
  }

  @override
  String get callVideo => 'Video';

  @override
  String get callWeak => 'Weak connection';

  @override
  String get callWeakDelay => 'Weak connection: your voice arrives late';

  @override
  String get callWeakNote => 'Weak connection: your network is losing audio';

  @override
  String callWith(String name) {
    return 'Call with $name';
  }

  @override
  String get cancel => 'Cancel';

  @override
  String get carAddPerson => 'Add someone';

  @override
  String get carAddTo => 'Add to the call';

  @override
  String get carAnswer => 'Answer';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Free';

  @override
  String get carAway => 'Away';

  @override
  String get carCall => 'Call';

  @override
  String get carCallBack => 'Call back';

  @override
  String carCalledLine(String line) {
    return 'Called $line';
  }

  @override
  String get carCalling => 'Calling';

  @override
  String get carContacts => 'Contacts';

  @override
  String get carDecline => 'Decline';

  @override
  String get carDelete => 'Delete';

  @override
  String get carDiscordChannels => 'Discord channels';

  @override
  String get carDoNotDisturb => 'Do not disturb';

  @override
  String get carEmptyRoom => 'Nobody in the room';

  @override
  String get carFavourites => 'Favourites';

  @override
  String get carHangUp => 'Hang up';

  @override
  String carHeldCall(String name) {
    return '$name, on hold';
  }

  @override
  String get carHold => 'Hold';

  @override
  String get carInUse => 'In use';

  @override
  String get carIncoming => 'Incoming';

  @override
  String get carIncomingCall => 'Incoming call';

  @override
  String get carLockedText => 'Unlock NeoPBX when you are parked.';

  @override
  String get carLockedTitle => 'NeoPBX is locked';

  @override
  String get carLoggedIn => 'Logged in';

  @override
  String get carLoggedOut => 'Logged out';

  @override
  String get carMarkHeard => 'Mark as heard';

  @override
  String get carMarkNew => 'Mark as new';

  @override
  String get carMeetingLocked => 'Locked';

  @override
  String get carMeetings => 'Meetings and rooms';

  @override
  String get carMicrophoneText => 'NeoPBX may not use the microphone. Allow it in the settings when you are parked.';

  @override
  String get carMissed => 'Missed';

  @override
  String get carMore => 'More';

  @override
  String get carMute => 'Mute';

  @override
  String get carMuted => 'Muted';

  @override
  String get carNeedsPin => 'Needs a PIN';

  @override
  String get carNewMessage => 'New';

  @override
  String get carNoCalls => 'No calls yet';

  @override
  String get carNoColleagues => 'No colleagues';

  @override
  String get carNoContacts => 'No contacts';

  @override
  String get carNoFavourites => 'No favourites yet';

  @override
  String get carNoMeetings => 'No meetings today';

  @override
  String get carNoNumber => 'No number';

  @override
  String get carNoPhoneOnline => 'No phone online';

  @override
  String get carNoQueues => 'You are in no queue';

  @override
  String get carNoVoicemail => 'No voicemail';

  @override
  String get carNotByPhone => 'Not by phone';

  @override
  String get carOffline => 'Offline';

  @override
  String get carOfflineText => 'No network. NeoPBX connects again by itself.';

  @override
  String get carOnCall => 'On a call';

  @override
  String get carOnHold => 'On hold';

  @override
  String get carOtherCalls => 'Other calls';

  @override
  String get carOutgoing => 'Outgoing';

  @override
  String carPeopleInRoom(String count) {
    return '$count in the room';
  }

  @override
  String get carPhoneSystem => 'Phone system';

  @override
  String get carPlay => 'Play';

  @override
  String get carQueues => 'Queues';

  @override
  String get carRecent => 'Recent';

  @override
  String get carReconnecting => 'Reconnecting';

  @override
  String get carResume => 'Resume';

  @override
  String get carRinging => 'Ringing';

  @override
  String get carRooms => 'Conference rooms';

  @override
  String get carRunningNow => 'Running now';

  @override
  String get carSignedOutText => 'Sign in to NeoPBX when you are parked.';

  @override
  String get carSignedOutTitle => 'Not signed in';

  @override
  String carStartsAt(String time) {
    return 'Starts at $time';
  }

  @override
  String get carStatus => 'Status';

  @override
  String get carStop => 'Stop';

  @override
  String get carSwap => 'Swap';

  @override
  String get carTalking => 'In a call';

  @override
  String get carTeam => 'Team';

  @override
  String get carToday => 'Today';

  @override
  String get carTransfer => 'Transfer';

  @override
  String get carTransferTo => 'Transfer to';

  @override
  String get carUnmute => 'Unmute';

  @override
  String get carUnreachableText => 'The phone system does not answer. NeoPBX tries again by itself.';

  @override
  String get carVoicemail => 'Voicemail';

  @override
  String carWaiting(String count) {
    return '$count waiting';
  }

  @override
  String get carYourRoom => 'Your room';

  @override
  String get chatActionFailed => 'That did not work. Try again.';

  @override
  String get chatAddMember => 'Add';

  @override
  String get chatAddPeople => 'Add people';

  @override
  String get chatAttach => 'Attach files';

  @override
  String get chatAttachedFiles => 'Attached files';

  @override
  String get chatBackToList => 'Back to the conversations';

  @override
  String get chatCameraOff =>
      'The camera is off for NeoPBX. Turn on Camera for NeoPBX in the phone\'s settings, then try again.';

  @override
  String get chatCameraUnavailable => 'No camera is available on this device.';

  @override
  String get chatCancelEdit => 'Stop editing';

  @override
  String get chatCancelReply => 'Stop replying';

  @override
  String get chatChooseFile => 'Choose a file';

  @override
  String get chatChooseMembers => 'Choose the members';

  @override
  String get chatChoosePerson => 'Choose a person';

  @override
  String get chatChoosePhoto => 'Choose a photo';

  @override
  String get chatClose => 'Mark dealt with';

  @override
  String get chatCloseText => 'It leaves the open lists. A new message of the person starts a new conversation.';

  @override
  String chatCloseTitle(String title) {
    return 'Mark $title dealt with?';
  }

  @override
  String get chatClosedDone => 'The conversation was marked dealt with.';

  @override
  String get chatClosedNotice => 'This conversation was dealt with. Open it again to answer.';

  @override
  String get chatContactOptedOut => 'Does not want messages (STOP)';

  @override
  String get chatConversationActions => 'Conversation actions';

  @override
  String get chatConversations => 'Conversations';

  @override
  String get chatCopied => 'Copied to clipboard';

  @override
  String get chatCopy => 'Copy';

  @override
  String get chatDayToday => 'Today';

  @override
  String get chatDayYesterday => 'Yesterday';

  @override
  String get chatDecline => 'Decline';

  @override
  String get chatDelete => 'Delete';

  @override
  String get chatDeleteMessage => 'Delete message';

  @override
  String get chatDeleteMessageText =>
      'Everyone in the conversation sees that a message was deleted. Its text and files are gone.';

  @override
  String get chatDeleteMessageTitle => 'Delete this message?';

  @override
  String get chatDeleteText => 'Every message and file of the conversation is deleted for everyone.';

  @override
  String chatDeleteTitle(String title) {
    return 'Delete $title?';
  }

  @override
  String get chatDeliveryDelivered => 'Delivered';

  @override
  String get chatDeliveryFailed => 'Not delivered';

  @override
  String get chatDeliveryQueued => 'Waiting to go out';

  @override
  String get chatDeliverySent => 'Sent';

  @override
  String get chatDepartment => 'Department';

  @override
  String get chatDepartmentConversation => 'Everyone in the department';

  @override
  String chatDraftPrefix(String text) {
    return 'Draft: $text';
  }

  @override
  String get chatEdit => 'Edit';

  @override
  String get chatEdited => 'changed';

  @override
  String get chatEditing => 'Editing your message';

  @override
  String get chatEmptyText => 'Chats with your colleagues and messages from outside show up here.';

  @override
  String get chatEmptyTitle => 'No conversations yet';

  @override
  String get chatExtension => 'Extension';

  @override
  String get chatFileOpenFailed => 'The file could not be opened.';

  @override
  String chatFileTooLarge(String max) {
    return 'The file is larger than $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'This file type is not allowed.';

  @override
  String chatFilesCount(String count) {
    return 'Files: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'At most $max files per message.';
  }

  @override
  String get chatForbidden => 'You do not have permission for this.';

  @override
  String get chatGroupTitle => 'Name of the group';

  @override
  String get chatLeave => 'Leave';

  @override
  String get chatLeaveText => 'You no longer see the group and its messages.';

  @override
  String chatLeaveTitle(String title) {
    return 'Leave $title?';
  }

  @override
  String get chatLinkOpenFailed => 'The link could not be opened.';

  @override
  String get chatLoadFailed => 'The chat could not be loaded.';

  @override
  String get chatLoadOlder => 'Load older messages';

  @override
  String get chatLoadingConversations => 'Loading conversations.';

  @override
  String get chatLoadingMembers => 'Loading members.';

  @override
  String get chatLoadingMessages => 'Loading messages.';

  @override
  String get chatLoadingPeople => 'Loading people.';

  @override
  String chatLost(String title) {
    return 'You no longer see the conversation $title.';
  }

  @override
  String get chatMakeAdmin => 'Make admin';

  @override
  String get chatMakeMember => 'Make member';

  @override
  String get chatMakeOwner => 'Hand the group on';

  @override
  String chatMemberActions(String name) {
    return 'Actions for $name';
  }

  @override
  String get chatMembers => 'Members';

  @override
  String chatMembersCount(String count) {
    return 'Members: $count';
  }

  @override
  String get chatMembersFailed => 'The members could not be loaded.';

  @override
  String chatMembersTitle(String title) {
    return 'Members of $title';
  }

  @override
  String get chatMessageActions => 'Message actions';

  @override
  String get chatMessageDeleted => 'This message was deleted.';

  @override
  String chatMessageTo(String title) {
    return 'Message to $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Messages with $title';
  }

  @override
  String get chatMessagesMatching => 'Messages';

  @override
  String get chatMute => 'Mute';

  @override
  String get chatMuted => 'Muted. You hear of it only when a message names you.';

  @override
  String get chatNew => 'New conversation';

  @override
  String get chatNewDirect => 'One person';

  @override
  String get chatNewGroup => 'A group';

  @override
  String get chatNewKind => 'Conversation with';

  @override
  String get chatNewMessage => 'New message';

  @override
  String chatNewMessageFrom(String name) {
    return 'New message from $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'New conversation';

  @override
  String get chatNoConversation => 'No conversation open';

  @override
  String get chatNoConversationsFiltered => 'No conversation matches.';

  @override
  String get chatNoMembers => 'No members.';

  @override
  String get chatNoMessages => 'No messages yet. Write the first one.';

  @override
  String get chatNoPeople => 'There is nobody you can chat with yet.';

  @override
  String get chatNoPeopleFound => 'Nobody matches.';

  @override
  String get chatNoPermission => 'You don\'t have permission to do this. Ask an administrator.';

  @override
  String get chatNoSmsNumbers => 'No number of yours takes SMS yet.';

  @override
  String get chatNotificationChannel => 'Chat messages';

  @override
  String get chatNotificationMarkRead => 'Mark as read';

  @override
  String get chatNotificationReply => 'Reply';

  @override
  String get chatNotificationReplyHint => 'Write a reply';

  @override
  String get chatNumbersFailed => 'The SMS numbers could not be loaded.';

  @override
  String chatOfferedTo(String name) {
    return 'offered to $name';
  }

  @override
  String get chatOfferedToYou => 'offered to you';

  @override
  String get chatOffline => 'Offline';

  @override
  String get chatOfflineQueued => 'Waiting for connection';

  @override
  String get chatOnline => 'Online';

  @override
  String get chatOpen => 'Open';

  @override
  String get chatOpenFile => 'Open file';

  @override
  String get chatPeopleFailed => 'The people could not be loaded.';

  @override
  String chatPersonInfo(String name) {
    return 'Details for $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Location data could not be removed from this photo. Save it as JPEG or PNG, or use $chooseFile.';
  }

  @override
  String get chatPick => 'Pick a conversation from the list.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Quick replies';

  @override
  String get chatReadOnlyNotice => 'Take the conversation to answer.';

  @override
  String chatRemoveFile(String name) {
    return 'Remove $name';
  }

  @override
  String get chatRemoveMember => 'Remove';

  @override
  String get chatRemoveMemberText => 'They no longer see the group and its messages.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'Remove $name?';
  }

  @override
  String get chatRename => 'Rename';

  @override
  String get chatRenameTitle => 'Rename the group';

  @override
  String get chatReopen => 'Open again';

  @override
  String get chatReply => 'Reply';

  @override
  String chatReplyingTo(String name) {
    return 'Replying to $name';
  }

  @override
  String get chatRetry => 'Try again';

  @override
  String get chatRoleAdmin => 'Admin';

  @override
  String get chatRoleMember => 'Member';

  @override
  String get chatRoleOwner => 'Owner';

  @override
  String get chatSaveEdit => 'Save';

  @override
  String get chatSaveFile => 'Save file';

  @override
  String get chatSearchConversations => 'Search conversations';

  @override
  String get chatSearchPeople => 'Search people';

  @override
  String get chatSeen => 'Seen';

  @override
  String get chatSend => 'Send';

  @override
  String get chatSendFailed => 'The message could not be sent.';

  @override
  String get chatSending => 'Sending';

  @override
  String get chatShowAll => 'All';

  @override
  String get chatShowClosed => 'Closed';

  @override
  String get chatShowExternal => 'Customers';

  @override
  String get chatShowLabel => 'Show';

  @override
  String get chatShowMine => 'Mine';

  @override
  String get chatShowTeam => 'Team';

  @override
  String get chatShowWaiting => 'Waiting';

  @override
  String get chatSignedOut => 'Sign in again to read and send messages.';

  @override
  String get chatSmsFirstMessage => 'First message';

  @override
  String get chatSmsFrom => 'Send from';

  @override
  String get chatSmsTo => 'To number';

  @override
  String get chatSmsToHint => 'As you dial it, such as 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS to $number';
  }

  @override
  String get chatSomeone => 'Someone';

  @override
  String get chatStart => 'Start';

  @override
  String get chatStartFailed => 'The conversation could not be started.';

  @override
  String get chatStateActive => 'Taken';

  @override
  String get chatStateClosed => 'Closed';

  @override
  String get chatStateWaiting => 'Waiting';

  @override
  String chatSystemClosed(String name) {
    return '$name marked the conversation dealt with.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Closed after $days days without a message.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name wants messages again.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name asked for no more messages.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name started the group $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name renamed the group to $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name added $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name left the group.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name removed $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name made $member an admin.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name made $member a member.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name handed the group to $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name opened the conversation again.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name took the conversation.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name sent the conversation back to $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name handed the conversation to $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'An agent ended the visitor\'s chat.';

  @override
  String get chatSystemVisitorLeft => 'The visitor left the chat.';

  @override
  String get chatSystemVisitorMissed => 'Nobody answered in time. The visitor was asked to leave a message.';

  @override
  String get chatSystemVisitorOfflineMessage => 'The visitor left a message while nobody was available.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Take';

  @override
  String get chatTakePhoto => 'Take a photo';

  @override
  String chatTakenBy(String name) {
    return 'with $name';
  }

  @override
  String get chatTeamArchived => 'Archived to a backup target';

  @override
  String chatTooLong(String max) {
    return 'The message is longer than $max characters.';
  }

  @override
  String get chatTranscriptHint => 'Leave it empty to send no mail.';

  @override
  String get chatTranscriptTo => 'Mail the transcript to';

  @override
  String get chatTransfer => 'Hand on';

  @override
  String chatTransferBack(String name) {
    return 'Back to $name, where the first who answers takes it';
  }

  @override
  String get chatTransferFailed => 'The conversation could not be handed on.';

  @override
  String chatTransferTitle(String title) {
    return 'Hand on $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'People typing: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name is typing.';
  }

  @override
  String get chatUnmute => 'Unmute';

  @override
  String get chatUploadFailed => 'The file could not be uploaded.';

  @override
  String chatUploading(String percent) {
    return 'Uploading, $percent%';
  }

  @override
  String get chatWriteMessage => 'Write a message';

  @override
  String get chatYou => 'You';

  @override
  String chatYouNamed(String name) {
    return '$name (you)';
  }

  @override
  String get close => 'Close';

  @override
  String get commonBack => 'Back';

  @override
  String get commonContinue => 'Continue';

  @override
  String get commonCopied => 'Copied to clipboard';

  @override
  String get commonDone => 'Done';

  @override
  String get commonLoading => 'Loading...';

  @override
  String get commonNobodyMatches => 'Nobody matches.';

  @override
  String get commonNone => 'None';

  @override
  String get commonOff => 'Off';

  @override
  String get commonOn => 'On';

  @override
  String get commonReadOnlyPage => 'You can view this page but not change it.';

  @override
  String get commonRefresh => 'Refresh';

  @override
  String get commonRetry => 'Try again';

  @override
  String get commonToday => 'Today';

  @override
  String get commonYesterday => 'Yesterday';

  @override
  String get contactKindFax => 'Fax';

  @override
  String get contactKindHome => 'Home';

  @override
  String get contactKindMobile => 'Mobile';

  @override
  String get contactKindOther => 'Other';

  @override
  String get contactKindWork => 'Work';

  @override
  String get contactsCompany => 'Company';

  @override
  String get contactsEmail => 'Email';

  @override
  String get contactsEmptyText => 'Contacts from your phone system\'s phonebook show up here.';

  @override
  String get contactsEmptyTitle => 'No contacts yet';

  @override
  String get contactsLoadFailed => 'The phonebook could not be loaded.';

  @override
  String contactsMoreThanShown(String count) {
    return 'Showing the first $count. Search to find the others.';
  }

  @override
  String get contactsNoMatch => 'Nothing matches the search.';

  @override
  String get contactsNotFound => 'Contact not found';

  @override
  String get contactsOnPhone => 'On this phone';

  @override
  String get contactsPermissionAllow => 'Allow contacts';

  @override
  String get contactsPermissionDeniedText =>
      'Contacts access is turned off in your phone\'s settings. Contacts stay on this device and are never uploaded.';

  @override
  String get contactsPermissionText =>
      'NeoPBX reads your phone\'s contacts only on this device and never uploads them.';

  @override
  String get contactsPermissionTitle => 'Contacts on this phone';

  @override
  String get contactsPersonal => 'Personal';

  @override
  String get contactsPhoneEmptyText => 'Contacts with a phone number in your phone\'s address book show up here.';

  @override
  String get contactsPhoneEmptyTitle => 'No contacts on this phone';

  @override
  String get contactsPhonebook => 'Phonebook';

  @override
  String get contactsSearch => 'Search contacts';

  @override
  String get contactsSourceCompany => 'Company phonebook';

  @override
  String get contactsSourcePersonal => 'Personal phonebook';

  @override
  String get dayFriday => 'Friday';

  @override
  String get dayMonday => 'Monday';

  @override
  String get daySaturday => 'Saturday';

  @override
  String get daySunday => 'Sunday';

  @override
  String get dayThursday => 'Thursday';

  @override
  String get dayTuesday => 'Tuesday';

  @override
  String get dayWednesday => 'Wednesday';

  @override
  String get decline => 'Decline';

  @override
  String get deleteLabel => 'Delete';

  @override
  String get desktopAppLockHint =>
      'Locks opening the app with Windows Hello, Touch ID or the computer\'s password. Incoming calls and notifications still appear.';

  @override
  String get desktopAppLockUnavailable => 'Set up Windows Hello or Touch ID on this computer first.';

  @override
  String get desktopCallPageAnswered => 'When I answer';

  @override
  String desktopCallPageHint(String number) {
    return 'A web address with $number where the caller\'s number goes, such as a search in your customer system. Leave it empty to open nothing.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Type a web address that starts with https:// and holds $number once.';
  }

  @override
  String get desktopCallPageRinging => 'When it rings';

  @override
  String get desktopCallPageTitle => 'Page for incoming calls';

  @override
  String get desktopClearSearch => 'Clear search';

  @override
  String get desktopCloseToTray => 'Keep running when closed';

  @override
  String get desktopDock => 'Dock';

  @override
  String get desktopDockMainScreen => 'Main screen';

  @override
  String desktopDockScreen(String number) {
    return 'Screen $number';
  }

  @override
  String get desktopDockToEdge => 'Dock to the screen edge';

  @override
  String get desktopDockWhere => 'Where should NeoPBX dock?';

  @override
  String get desktopDockWhereText => 'Other monitors begin at both sides of this screen. Pick a screen and an edge.';

  @override
  String get desktopEnrolAccountNote =>
      'Make sure you trust this phone system before continuing. It will sign this computer into the account that created the code.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'This computer already has $account on this phone system. Continuing replaces that sign-in.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Printouts wait in the print queue until you open NeoPBX.';

  @override
  String get desktopFaxBackgroundSwitch => 'Open NeoPBX when something is printed';

  @override
  String get desktopFaxNotSaved => 'The printer settings could not be saved. Set up the printer again.';

  @override
  String get desktopFaxPopupAdd => 'Add pages';

  @override
  String get desktopFaxPopupAnother => 'Another printout arrived';

  @override
  String get desktopFaxPopupCancelled => 'The print was cancelled.';

  @override
  String get desktopFaxPopupMore => 'More options';

  @override
  String get desktopFaxPopupNotAllowed => 'This account may not send faxes. Nothing was sent.';

  @override
  String get desktopFaxPopupPrintout => 'Printout';

  @override
  String get desktopFaxPopupReceiving => 'Receiving the printout';

  @override
  String get desktopFaxPopupWaitingServer => 'Waiting for the phone system.';

  @override
  String get desktopFaxPreviewReadyOff => 'Printouts take about a second longer to show.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Keep the fax preview ready';

  @override
  String get desktopFaxPrintoutsLostOne => 'A printout was lost when NeoPBX closed. Print it again.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return '$count printouts were lost when NeoPBX closed. Print them again.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 printout waiting';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count printouts waiting';
  }

  @override
  String get desktopFaxQuitBack => 'Go back';

  @override
  String get desktopFaxQuitDiscard => 'Quit and discard';

  @override
  String get desktopFaxQuitUnknown =>
      'Printouts may be waiting. Go back to check the printer or quit and discard them.';

  @override
  String get desktopFaxQuitWaitingOne => '1 printout is waiting and will be discarded.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count printouts are waiting and will be discarded.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'A print from another account was removed. NeoPBX Fax takes prints from your account only.';

  @override
  String get desktopFaxRefusedFull =>
      'The printout was not taken: too many pages are waiting. Send or cancel them first.';

  @override
  String get desktopFaxRemove => 'Remove the printer';

  @override
  String get desktopFaxSettingsTitle => 'Fax printer';

  @override
  String get desktopFaxSetup => 'Set up the printer';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'To print in the background, restart NeoPBX without administrator rights.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name is ready.';
  }

  @override
  String get desktopFaxStateBusy => 'Setting up the printer';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'The fax printer is in use on $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name works as before. An administrator sets it up once more to finish an update.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'Another printer on this computer already has the fax printer\'s name. An administrator renames or removes it, then sets up the fax printer.';

  @override
  String get desktopFaxStateNeedsAdmin => 'Your account may not add printers. An administrator can allow it once.';

  @override
  String get desktopFaxStateNoSpooler => 'This computer has no print system. Install CUPS to use the fax printer.';

  @override
  String get desktopFaxStatePolicyOff => 'Your administrator turned the fax printer off.';

  @override
  String get desktopFaxStatePortTaken =>
      'Another program uses the fax printer\'s port. Set up the printer to move it to a free port.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'The fax printer cannot use the folder where NeoPBX keeps its data. Ask your administrator.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name is ready. Printouts wait in the print queue while NeoPBX is closed.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'The fax printer needs setting up again by an administrator.';

  @override
  String get desktopFaxStateSignedOut =>
      'The printer appears once you are signed in to a phone system where you may send faxes.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Your account cannot remove $name. Ask an administrator to remove it in this computer’s printer settings.';
  }

  @override
  String get desktopFaxStorage => 'The fax printer cannot access the keyring. Unlock it and try again.';

  @override
  String get desktopFaxUnavailable => 'The fax printer is unavailable. Check this computer’s printers and try again.';

  @override
  String get desktopFaxUnreadable => 'The printout could not be read. Print it again.';

  @override
  String get desktopIncomingTitle => 'Incoming call';

  @override
  String get desktopKeepInTray => 'Keep running in the tray when you close the window';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => 'Space';

  @override
  String get desktopLinkEmergency => 'This is an emergency number. Check it before you call.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'From a $scheme link';
  }

  @override
  String get desktopLinkNoSystem => 'Add a phone system first, then open the link again.';

  @override
  String get desktopLinkPrefill => 'Put in dial pad';

  @override
  String get desktopLinkTitle => 'Call from phone link';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX writes no log because it can\'t make this folder private. Delete the folder, then restart NeoPBX.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX writes no log because it can\'t write to this folder. Check the free disk space, then restart NeoPBX.';

  @override
  String get desktopMicText =>
      'NeoPBX needs the microphone to make and take calls. Allow the microphone for NeoPBX in the computer\'s settings, then come back.';

  @override
  String get desktopMoveBack => 'Move back to this computer';

  @override
  String get desktopNameOnComputer => 'Name on this computer';

  @override
  String get desktopNotifyPermissionOff => 'Notifications are off in the computer\'s settings.';

  @override
  String get desktopOfflineTitle => 'The server cannot be reached';

  @override
  String get desktopOpenLinks => 'Open phone links (tel:, callto: and sip:) with NeoPBX';

  @override
  String get desktopOpenLogFolder => 'Open log folder';

  @override
  String get desktopOpenSystemSettings => 'Open system settings';

  @override
  String get desktopPaperFailed => 'The printers of this computer cannot be read.';

  @override
  String desktopPaperRefused(String printers) {
    return 'An administrator removed $printers. Turn this off and on to offer them again.';
  }

  @override
  String get desktopPaperSwitch => 'Print received faxes on this computer\'s printers';

  @override
  String get desktopPasskeyNone => 'No passkey for this phone system was found on this computer.';

  @override
  String get desktopPhoneLinks => 'Open phone links with NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'The policy on this computer can\'t be read: $reason. The fax printer and the start at sign-in stay off until it can.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'The policy on this computer can\'t be read: $reason. What it set last time still applies.';
  }

  @override
  String get desktopPolicyNote => 'Your administrator set some of these settings for this computer.';

  @override
  String get desktopPolicyReasonJson => 'the file is not valid JSON';

  @override
  String get desktopPolicyReasonLink => 'the file is a link';

  @override
  String get desktopPolicyReasonOther => 'it could not be checked';

  @override
  String get desktopPolicyReasonOwner => 'its owner is not an administrator';

  @override
  String get desktopPolicyReasonSize => 'the file is too large';

  @override
  String get desktopPolicyReasonUnchecked => 'the file could not be checked on this computer';

  @override
  String get desktopPolicyReasonWritable => 'other accounts can change the file or its folder';

  @override
  String desktopPolicyRefused(String reason) {
    return 'A policy file was found but is not used: $reason.';
  }

  @override
  String get desktopPolicySet => 'Set by your administrator';

  @override
  String desktopPopupOn(String line) {
    return 'On $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'A hang-up hasn\'t reached the server yet, so the other side may still be connected. If NeoPBX keeps running, it sends the hang-up once the server is back.';

  @override
  String get desktopRecoveryText =>
      'Each code signs you in once if you can no longer use this computer. Keep them somewhere safe. You see them only now.';

  @override
  String get desktopRemoveFromComputer => 'Remove from this computer';

  @override
  String get desktopRingDevice => 'Ring on';

  @override
  String get desktopRingDeviceGone => 'Not connected: rings on the computer\'s output';

  @override
  String get desktopRingNeedsMicrophone => 'Ringing on a headset needs the microphone permission.';

  @override
  String get desktopRingToneSystem => 'Default';

  @override
  String get desktopSameAsComputer => 'Same as the computer';

  @override
  String get desktopSearchAccount => 'account server address';

  @override
  String get desktopSearchBrowser => 'url crm website browser caller';

  @override
  String get desktopSearchChat => 'chat preview privacy alerts';

  @override
  String get desktopSearchClipboard => 'clipboard paste phone number';

  @override
  String get desktopSearchDock => 'screen monitor dock position';

  @override
  String get desktopSearchLogout => 'sign out log out logout disconnect';

  @override
  String get desktopSearchPrinter => 'printer print fax queue';

  @override
  String get desktopSearchShortcut => 'hotkey key combination shortcut';

  @override
  String get desktopSearchSound => 'ring ringtone speaker headset output audio device';

  @override
  String get desktopSearchStartup => 'startup autostart launch login boot';

  @override
  String get desktopSearchStatus => 'presence availability dnd';

  @override
  String get desktopSearchSupport => 'support help troubleshooting logs';

  @override
  String get desktopSearchTheme => 'theme colour color display night mode';

  @override
  String get desktopSearchTray => 'tray background close window';

  @override
  String get desktopSessionsEndThisComputer =>
      'This signs this computer out of this phone system. You can sign in again later.';

  @override
  String get desktopSessionsThisComputer => 'This computer';

  @override
  String get desktopSettingsKeyboard => 'Keyboard shortcuts';

  @override
  String get desktopSettingsNoMatch => 'No setting matches the search.';

  @override
  String get desktopSettingsSearch => 'Search settings';

  @override
  String get desktopSettingsSound => 'Sound';

  @override
  String get desktopSetupPasskey => 'Use a passkey on this computer';

  @override
  String get desktopShortcutCallSelection => 'Call the selected number';

  @override
  String get desktopShortcutCopy => 'Copy a number in any program and press the shortcut.';

  @override
  String get desktopShortcutInvalid =>
      'This shortcut does not work. Use a modifier such as Ctrl, Alt or Shift with one key, like Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'None';

  @override
  String get desktopShortcutPress => 'Press the keys, or Backspace for none';

  @override
  String get desktopShortcutSelect => 'Select a number in any program and press the shortcut.';

  @override
  String get desktopShortcutTaken => 'Another program uses this shortcut. Choose another one.';

  @override
  String get desktopShortcutWayland => 'This desktop lets no app have shortcuts while another program is in front.';

  @override
  String get desktopShortcutsTitle => 'Keyboard';

  @override
  String get desktopSignOutComputer => 'Sign out of this computer';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'You will stop getting calls from $name on this computer until you sign in again.';
  }

  @override
  String get desktopSignOutSystem => 'Sign out of this phone system';

  @override
  String get desktopStartAtSignIn => 'Start NeoPBX when you sign in to this computer';

  @override
  String get desktopStartTitle => 'Start and phone links';

  @override
  String get desktopStartup => 'Start at sign-in';

  @override
  String get desktopStripAskBeforeCall => 'Ask before calling from the strip';

  @override
  String desktopStripCallPerson(String name) {
    return 'Call $name?';
  }

  @override
  String get desktopStripEdge => 'Screen edge';

  @override
  String get desktopStripEdgeLeft => 'Left';

  @override
  String get desktopStripEdgeRight => 'Right';

  @override
  String get desktopStripFold => 'Fold in';

  @override
  String get desktopStripMacCovers => 'macOS keeps no screen edge free for apps, so other windows can go under NeoPBX.';

  @override
  String get desktopStripNoDock =>
      'This desktop does not let apps keep a place at the screen edge, so NeoPBX opens as a normal window.';

  @override
  String get desktopStripOpen => 'Open';

  @override
  String get desktopStripSearch => 'Name or number';

  @override
  String desktopTrayCall(String name) {
    return 'Call $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Call from $system';
  }

  @override
  String get desktopTrayInCall => 'In a call';

  @override
  String get desktopTrayKeepRunning => 'Keep running';

  @override
  String get desktopTrayQuit => 'Quit';

  @override
  String get desktopTrayReady => 'Ready to call';

  @override
  String get desktopTrayRinging => 'A call is ringing';

  @override
  String get desktopTraySettings => 'Settings…';

  @override
  String get desktopTrayShow => 'Show NeoPBX';

  @override
  String get desktopUpdateBadSignature =>
      'An update did not check: its signature is not NeoPBX\'s. Nothing was installed.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'Version $version is out. Your administrator installs it on this computer.';
  }

  @override
  String get desktopUpdateByItself => 'Install updates while NeoPBX is not in use';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX could not look for updates. It looks again later.';

  @override
  String desktopUpdateFailed(String version) {
    return 'Version $version could not be installed. NeoPBX keeps running as it is.';
  }

  @override
  String get desktopUpdateFailedShort => 'Update failed';

  @override
  String desktopUpdateInstall(String version) {
    return 'Install version $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'An earlier software install on this computer was cut off. An administrator has to run “sudo dpkg --configure -a” before the update can go in.';

  @override
  String get desktopUpdateLocked => 'Another program is installing software at the moment. Try the update again later.';

  @override
  String get desktopUpdateNoSpace => 'There is not enough free space on this computer for the update.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX can\'t replace itself in its folder. To get updates, move the AppImage to a folder you can change.';

  @override
  String get desktopUpdateOthersOpen =>
      'Someone else on this computer has NeoPBX open. Install the update once they have closed it.';

  @override
  String desktopUpdateReady(String version) {
    return 'Version $version is ready. NeoPBX restarts for it.';
  }

  @override
  String get desktopUpdateRestart => 'Restart now';

  @override
  String get desktopUpdateWaiting =>
      'An update of NeoPBX is already on its way on this computer. It goes in once NeoPBX has closed there.';

  @override
  String get desktopUpdateWaitsFax => 'A fax is still going to the phone system. Restart once it is there.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX needs the microphone to record a greeting. Allow the microphone for NeoPBX in the computer\'s settings, then try again.';

  @override
  String get desktopWindowMaximize => 'Maximize';

  @override
  String get desktopWindowMinimize => 'Minimize';

  @override
  String get desktopWindowRestore => 'Restore';

  @override
  String dialCallAgain(String name, String number) {
    return 'Call $name again, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'Call $name';
  }

  @override
  String get dialErase => 'Delete the last character';

  @override
  String dialExtension(String number) {
    return 'Extension $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Call, fills in $name';
  }

  @override
  String get dialHash => 'Hash';

  @override
  String get dialNothingTyped => 'Nothing typed';

  @override
  String get dialPad => 'Dial pad';

  @override
  String get dialPaste => 'Paste';

  @override
  String get dialPasteNotANumber => 'That does not contain a phone number.';

  @override
  String get dialPlaceholder => 'Type a name or number';

  @override
  String get dialPlus => 'Add a plus sign';

  @override
  String get dialSmartPasteCallCopied => 'Call copied number';

  @override
  String get dialSmartPasteLabel => 'Number from clipboard';

  @override
  String get dialStar => 'Star';

  @override
  String get errorAddressBlocked => 'Requests from your address are blocked.';

  @override
  String get errorCertificateAuthority =>
      'This device does not trust the authority that issued the certificate of this address, so the app does not connect.';

  @override
  String get errorCertificateExpired =>
      'The certificate of this address has expired or is not valid yet, so the app does not connect.';

  @override
  String get errorCertificateManaged =>
      'If your organisation has its own authority, its administrator enters it for NeoPBX in the device management.';

  @override
  String get errorCertificateName =>
      'The certificate at this address belongs to another server, so the app does not connect.';

  @override
  String get errorNetwork => 'Could not reach the server. Check your connection and try again.';

  @override
  String get errorNoPermission => 'You don\'t have permission to do this. Ask an administrator.';

  @override
  String get errorRateLimited => 'Too many requests. Wait a moment and try again.';

  @override
  String get errorServer => 'Something went wrong on the server. Try again.';

  @override
  String get errorTryAgain => 'Try again';

  @override
  String get faxActionFailed => 'That did not work. Try again.';

  @override
  String get faxAllBoxes => 'All';

  @override
  String get faxAnswer => 'Answer by fax';

  @override
  String get faxApiNoExtension => 'You need an extension to send faxes.';

  @override
  String get faxApiNumberNotAllowed =>
      'Your extension may not call this number, so it cannot get a fax from you. Ask an administrator.';

  @override
  String get faxApiNumberUnreachable => 'No line reaches this number. Check the number, or ask an administrator.';

  @override
  String get faxApiPagesBusy => 'The server is drawing many fax pages right now. Try again in a few seconds.';

  @override
  String get faxApiRecipientEmergency => 'Faxes never go to emergency numbers. Call the number instead.';

  @override
  String get faxApiRecipientHelpLine => 'Faxes never go to help lines. Call the number instead.';

  @override
  String get faxApiRecipientInternal => 'This internal number is not a fax box. Enter a fax number.';

  @override
  String get faxApiRecipientOwnBox => 'This is the box\'s own number. Enter the recipient\'s fax number.';

  @override
  String get faxBack => 'Back to faxes';

  @override
  String get faxCall => 'Call';

  @override
  String faxCancelMessage(String name) {
    return 'The fax to $name is not sent. Pages that went out stay with the recipient.';
  }

  @override
  String get faxCancelTitle => 'Stop this fax?';

  @override
  String get faxCancelled => 'The fax was stopped.';

  @override
  String get faxCover => 'Cover page';

  @override
  String get faxDelete => 'Delete';

  @override
  String get faxDeleteAsk => 'Delete…';

  @override
  String get faxDeleteMessage => 'The fax is removed for everyone who reads this box.';

  @override
  String faxDeleteTitle(String name) {
    return 'Delete the fax with $name?';
  }

  @override
  String get faxDeleted => 'The fax was deleted.';

  @override
  String get faxDocuments => 'Documents';

  @override
  String get faxDownloadPdf => 'Download as PDF';

  @override
  String get faxErrorBarred => 'This extension may not call the number.';

  @override
  String get faxErrorBlocked => 'The number is blocked.';

  @override
  String get faxErrorBusy => 'The line was busy.';

  @override
  String get faxErrorCallLimit => 'A call limit of the sender\'s extension is reached.';

  @override
  String get faxErrorCancelled => 'The fax was cancelled.';

  @override
  String get faxErrorDocumentError => 'The fax document could not be read.';

  @override
  String get faxErrorFailed => 'The fax failed.';

  @override
  String get faxErrorFaxFailed => 'The fax machines could not finish the fax.';

  @override
  String get faxErrorHungUp => 'The other side hung up during the fax.';

  @override
  String get faxErrorIncomplete => 'Not every page arrived.';

  @override
  String get faxErrorInterrupted => 'The server restarted while the fax ran.';

  @override
  String faxErrorLineDropped(String page) {
    return 'The line dropped at page $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'The server restarted during this fax, so it may have reached the recipient. Check with them before you send it again.';

  @override
  String get faxErrorNegotiationFailed => 'The fax machines could not agree on how to send.';

  @override
  String get faxErrorNoAnswer => 'Nobody answered.';

  @override
  String get faxErrorNoExtension => 'The sender has no extension.';

  @override
  String get faxErrorNoPages => 'No page arrived.';

  @override
  String get faxErrorNoRoute => 'No outbound rule covers this number.';

  @override
  String get faxErrorNotAFax => 'The number did not answer as a fax machine.';

  @override
  String get faxErrorRecipientInvalid => 'Faxes cannot go to this number.';

  @override
  String get faxErrorRefused => 'Calls to this number are refused.';

  @override
  String get faxErrorSenderLeft => 'The sender may no longer send from this box.';

  @override
  String get faxErrorTimeout => 'The fax took too long.';

  @override
  String get faxErrorTooLarge => 'The fax was too large to keep.';

  @override
  String get faxErrorTransmissionFailed => 'The pages did not get through cleanly.';

  @override
  String get faxErrorTrunksFailed => 'No trunk could take the call.';

  @override
  String get faxErrorUnavailable => 'The number could not be reached.';

  @override
  String get faxErrorUnknownNumber => 'The number does not exist.';

  @override
  String faxFileDown(String name) {
    return 'Move $name down';
  }

  @override
  String faxFileRemove(String name) {
    return 'Remove $name';
  }

  @override
  String faxFileUp(String name) {
    return 'Move $name up';
  }

  @override
  String get faxFiles => 'Files';

  @override
  String get faxForward => 'Forward by mail…';

  @override
  String faxForwardDomains(String domains) {
    return 'Only addresses at $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'name@example.com';

  @override
  String get faxForwardSend => 'Forward';

  @override
  String get faxForwardTitle => 'Forward by mail';

  @override
  String get faxForwardTo => 'To';

  @override
  String get faxForwardedOne => 'The fax goes out by mail.';

  @override
  String get faxFrom => 'From';

  @override
  String get faxLeftMinute => 'about 1 minute left';

  @override
  String faxLeftMinutes(String count) {
    return 'about $count minutes left';
  }

  @override
  String get faxLeftSeconds => 'a few seconds left';

  @override
  String get faxLeftUnderMinute => 'less than a minute left';

  @override
  String get faxLoadFailed => 'The faxes could not be loaded.';

  @override
  String get faxMarkUnread => 'Mark unread';

  @override
  String faxMore(String name) {
    return 'More for the fax with $name';
  }

  @override
  String get faxMyBox => 'Personal';

  @override
  String get faxNew => 'New fax';

  @override
  String get faxNewTo => 'New fax to this number';

  @override
  String get faxNoBoxText => 'Ask an administrator for a fax box.';

  @override
  String get faxNoBoxTitle => 'No fax box';

  @override
  String get faxNoCamera => 'This device has no camera to scan with.';

  @override
  String get faxNoPictures => 'This server cannot show the pages. Download the PDF to read the fax.';

  @override
  String get faxNone => 'No faxes yet.';

  @override
  String get faxNoneFound => 'No fax matches.';

  @override
  String get faxNote => 'Note on the cover page';

  @override
  String get faxNotePlaceholder => 'A note for the recipient';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'The fax to $name was not sent. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'The fax to $name went out.';
  }

  @override
  String faxPage(String page) {
    return 'Page $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Page $page of $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count page';
  }

  @override
  String faxPagesOther(String count) {
    return '$count pages';
  }

  @override
  String get faxPagesStrip => 'Pages';

  @override
  String get faxPhotos => 'Photos';

  @override
  String get faxPreview => 'Pages as the recipient gets them';

  @override
  String get faxPreviewEmpty => 'Add a document or the cover page to see the pages.';

  @override
  String get faxPreviewLoading => 'Preparing the pages';

  @override
  String get faxPreviewTo => 'Type a fax number or a name to start.';

  @override
  String get faxPrint => 'Print';

  @override
  String get faxPrintAgain => 'Print again';

  @override
  String faxPrintCancelled(String printer) {
    return 'Not printed: $printer was removed.';
  }

  @override
  String get faxPrintElsewhere => 'Print on another printer';

  @override
  String get faxPrintElsewhereNone => 'No other printer is ready.';

  @override
  String faxPrintFailed(String printer) {
    return 'Not printed on $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Printed on $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Printing on $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'May have been printed on $printer. Look there before you print it again.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Waits for $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Discard';

  @override
  String get faxPrintoutsDiscardMessage => 'They are deleted from this computer. Print them again to send them.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Discard the waiting printout?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Discard $count waiting printouts?';
  }

  @override
  String get faxPrintoutsJoin => 'Add its pages to this fax';

  @override
  String faxPrintoutsMoreOne(String count) {
    return '$count more printout waiting';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return '$count more printouts waiting';
  }

  @override
  String get faxPrintoutsOpen => 'Open';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count printout waiting since $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count printouts waiting since $time';
  }

  @override
  String get faxProgressConnected => 'Connected';

  @override
  String get faxProgressDialling => 'Dialling';

  @override
  String faxProgressFailed(String reason) {
    return 'Not sent. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Not received. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Receiving page $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, trying again at $time ($attempt of $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Sending page $page of $pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Sending page $page of $pages';
  }

  @override
  String get faxProgressWaiting => 'Waiting to be sent';

  @override
  String get faxReasonBusy => 'Busy';

  @override
  String get faxReasonCallLimit => 'Call limit reached';

  @override
  String get faxReasonFailed => 'Failed';

  @override
  String get faxReasonFaxFailed => 'The fax machines did not agree';

  @override
  String get faxReasonHungUp => 'The other side hung up';

  @override
  String get faxReasonNoAnswer => 'No answer';

  @override
  String get faxReasonTimeout => 'Took too long';

  @override
  String get faxReasonTrunksFailed => 'No line free';

  @override
  String get faxReasonUnavailable => 'Not reachable';

  @override
  String get faxReceived => 'received';

  @override
  String get faxRefuseCorrupt => 'A file cannot be read. Open it, save it again as PDF and add it again.';

  @override
  String get faxRefuseFailed => 'The fax cannot be prepared. Try again in a moment.';

  @override
  String get faxRefuseNoExtension => 'You need an extension to send faxes. Ask an administrator for one.';

  @override
  String get faxRefuseNumber => 'This is not a fax number. Check it and type it again.';

  @override
  String get faxRefusePdf =>
      'This server cannot read PDF files. Add the pages as pictures, or ask an administrator to install poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'The files are larger than $size. Leave some out or scan them at a lower resolution.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'A fax takes at most $pages pages. Leave some pages out or send two faxes.';
  }

  @override
  String get faxRefuseUnsupported => 'This file is not a PDF or a picture. Save it as PDF and add it again.';

  @override
  String get faxRetried => 'The fax is sent again.';

  @override
  String get faxScan => 'Scan';

  @override
  String get faxScanAgain => 'Take again';

  @override
  String get faxScanCrop => 'Drag the corners to the edges of the page.';

  @override
  String faxScanName(String page) {
    return 'Scan $page';
  }

  @override
  String get faxScanUse => 'Use page';

  @override
  String get faxSearch => 'Search faxes';

  @override
  String get faxSearchPlaceholder => 'Name, number or subject';

  @override
  String get faxSend => 'Send fax';

  @override
  String get faxSendAgain => 'Send again';

  @override
  String get faxSendNow => 'Send';

  @override
  String faxSendPagesOne(String count) {
    return 'Send $count page';
  }

  @override
  String faxSendPagesOther(String count) {
    return 'Send $count pages';
  }

  @override
  String get faxSent => 'sent';

  @override
  String get faxShare => 'Share PDF';

  @override
  String get faxStageDone => 'Done';

  @override
  String get faxStatusCancelled => 'Cancelled';

  @override
  String get faxStop => 'Stop fax';

  @override
  String get faxSwitch => 'Voicemail or fax';

  @override
  String faxTabNew(String count) {
    return 'Voicemail and fax, $count new';
  }

  @override
  String get faxTo => 'To';

  @override
  String get faxToChange => 'Choose another recipient';

  @override
  String get faxToPlaceholder => 'Fax number or name';

  @override
  String get faxUnknownNumber => 'Unknown number';

  @override
  String get faxUnread => 'unread';

  @override
  String forwardActiveAll(String number) {
    return 'All calls go to $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Calls while busy go to $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Unanswered calls go to $number';
  }

  @override
  String get forwardTurnOff => 'Switch off';

  @override
  String forwardingAllCallers(String when) {
    return '$when: all callers';
  }

  @override
  String get forwardingAllCallersShort => 'All callers';

  @override
  String get forwardingBoxUnknown => 'A mailbox you cannot see';

  @override
  String get forwardingBusyNow => 'Busy';

  @override
  String get forwardingCallerPattern => 'Callers';

  @override
  String get forwardingCallerPatternHint =>
      'A number, an extension, anonymous, or digits with * at the start or end. Empty for all callers.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Callers: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'The forwarding was changed meanwhile. The screen now shows what holds; make your change again.';

  @override
  String get forwardingChooseBox => 'Choose a mailbox';

  @override
  String get forwardingChooseExtension => 'Choose an extension';

  @override
  String get forwardingColDays => 'Days';

  @override
  String get forwardingDaysEvery => 'Every day';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, $from to $to';
  }

  @override
  String get forwardingDaysWeekdays => 'Monday to Friday';

  @override
  String get forwardingDaysWeekend => 'Weekend';

  @override
  String get forwardingDid => 'Number called';

  @override
  String get forwardingDidHint => 'Only calls to this number. Empty for every call.';

  @override
  String forwardingDidLine(String number) {
    return 'To $number';
  }

  @override
  String get forwardingDndNote =>
      'Do not disturb rings no device. Calls go where the rules below say, or end. For an hour after an emergency call, calls from outside still ring, because it may be the emergency service calling back.';

  @override
  String get forwardingDuration => 'For how long';

  @override
  String get forwardingDurationHint => 'After this time the status goes back to the one before.';

  @override
  String get forwardingDurationNone => 'Until I change it';

  @override
  String get forwardingExceptionAdd => 'Add exception';

  @override
  String get forwardingExceptionAddTitle => 'Add exception';

  @override
  String get forwardingExceptionDelete => 'Delete';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Delete the exception $name? Its calls follow the status rules again.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Delete exception';

  @override
  String get forwardingExceptionDeleted => 'Exception deleted.';

  @override
  String get forwardingExceptionDestination => 'Where the calls go';

  @override
  String get forwardingExceptionEdit => 'Edit';

  @override
  String get forwardingExceptionEditTitle => 'Edit exception';

  @override
  String get forwardingExceptionName => 'Name';

  @override
  String get forwardingExceptionNameHint => 'For you to find it again, such as Hamburg office.';

  @override
  String get forwardingExceptionSave => 'Save exception';

  @override
  String get forwardingExceptionSaved => 'Exception saved.';

  @override
  String get forwardingExceptionUnnamed => 'Without a name';

  @override
  String get forwardingExceptionsEmpty => 'No exceptions. Every call follows the status rules.';

  @override
  String get forwardingExceptionsNote =>
      'Exceptions come before the status rules, in this order. The first that matches the caller, the number and the time takes the call.';

  @override
  String get forwardingExceptionsTitle => 'Exceptions';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: callers from outside';
  }

  @override
  String get forwardingFollowHours => 'Change the status with the office hours';

  @override
  String get forwardingFollowHoursHint => 'A status set by hand holds until the office hours change next.';

  @override
  String get forwardingFrom => 'From';

  @override
  String get forwardingHoursInvalid => 'Enter both times, or neither, and two different times.';

  @override
  String get forwardingHoursNote =>
      'No days means every day. Without times the whole day counts. Times are in the zone of the department.';

  @override
  String get forwardingHoursTitle => 'Days and hours';

  @override
  String get forwardingIgnoreRingGroups => 'Leave me out of ring group calls';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: callers of this phone system';
  }

  @override
  String get forwardingLoadFailed => 'This could not be loaded.';

  @override
  String get forwardingMessage => 'Message';

  @override
  String get forwardingMessageHint => 'Others see it next to your status, such as Back at 2 pm.';

  @override
  String get forwardingMobileConfirm => 'Accept calls on the mobile with 1';

  @override
  String get forwardingMobileConfirmHint =>
      'The mobile hears a tone and takes the call with 1. A call taken by voicemail on the mobile then counts as not answered.';

  @override
  String get forwardingMobileNumber => 'Mobile number';

  @override
  String get forwardingMobileNumberHint =>
      'The number My mobile rings. The call goes out like a call you make, with your call barring.';

  @override
  String get forwardingMobileTitle => 'My mobile';

  @override
  String get forwardingMultipleCalls => 'Accept more calls while on a call';

  @override
  String get forwardingMultipleCallsHint => 'Off: while you are on a call, new calls take the busy rule.';

  @override
  String get forwardingNameCustom1 => 'Name of the first own status';

  @override
  String get forwardingNameCustom2 => 'Name of the second own status';

  @override
  String get forwardingNamesNote => 'Your names for the two own statuses. Empty takes the name the phone system uses.';

  @override
  String get forwardingNamesTitle => 'Status names';

  @override
  String get forwardingNoExtension =>
      'Your account has no extension, so it has no status or forwarding. Ask an administrator for one.';

  @override
  String get forwardingOfficeHoursTitle => 'Office hours';

  @override
  String get forwardingPickPlace => 'Pick a destination';

  @override
  String get forwardingPush => 'Notify the apps of incoming calls';

  @override
  String get forwardingQueues => 'Queues';

  @override
  String get forwardingQueuesHint =>
      'What this status does to your queue logins. Log out takes you out of your queues and back in once you pick a status that does not log out.';

  @override
  String get forwardingQueuesKeep => 'Keep as they are';

  @override
  String get forwardingQueuesLogIn => 'Log in to my queues';

  @override
  String get forwardingQueuesLogOut => 'Log out of my queues';

  @override
  String get forwardingRebound => 'Ring here again when nobody answers there';

  @override
  String get forwardingRingDevices => 'Ring my devices';

  @override
  String get forwardingRingDevicesHint => 'Off sends every call to the no answer rule at once.';

  @override
  String get forwardingRingMobile => 'Ring my mobile at the same time';

  @override
  String get forwardingRingMobileHint => 'Needs a mobile number below.';

  @override
  String get forwardingRingSeconds => 'Ring time in seconds';

  @override
  String get forwardingRingSecondsHint =>
      'How long the devices ring before a call counts as not answered. 0 takes the extension\'s ring time.';

  @override
  String get forwardingRingSecondsInvalid => 'The ring time is 0, or 5 to 600 seconds.';

  @override
  String get forwardingRulesNote =>
      'Pick a status, then say where its calls go. Callers of this phone system and callers from outside can go to different places.';

  @override
  String get forwardingRulesTitle => 'Forwarding by status';

  @override
  String get forwardingSameForAll => 'Same for all callers';

  @override
  String get forwardingSave => 'Save forwarding';

  @override
  String get forwardingSaveFailed => 'The forwarding could not be saved.';

  @override
  String get forwardingSaved => 'Forwarding saved.';

  @override
  String get forwardingSendTo => 'Send the calls to';

  @override
  String get forwardingSkipHolidays => 'Not on holidays';

  @override
  String get forwardingStatusCustom1 => 'Lunch';

  @override
  String get forwardingStatusCustom2 => 'Business trip';

  @override
  String get forwardingTargetBusy => 'Busy signal';

  @override
  String get forwardingTargetCallFlow => 'Call flow';

  @override
  String get forwardingTargetExtension => 'Another extension';

  @override
  String get forwardingTargetExternal => 'Outside number';

  @override
  String get forwardingTargetFax => 'Fax box';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'A rule of $status misses its extension or number.';
  }

  @override
  String get forwardingTargetMenu => 'Menu';

  @override
  String get forwardingTargetMissing => 'Choose an extension or enter a number.';

  @override
  String get forwardingTargetMyMobile => 'My mobile';

  @override
  String get forwardingTargetNone => 'Nowhere, end the call';

  @override
  String get forwardingTargetQueue => 'Queue';

  @override
  String get forwardingTargetRingGroup => 'Ring group';

  @override
  String get forwardingTargetUnknown => 'A destination you cannot see';

  @override
  String get forwardingTargetVoicemail => 'Voicemail';

  @override
  String get forwardingTo => 'To';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Until $at, then $status';
  }

  @override
  String get forwardingWhenBreak => 'During breaks';

  @override
  String get forwardingWhenBusy => 'When busy';

  @override
  String get forwardingWhenBusyHint => 'When you take no more calls or decline one.';

  @override
  String get forwardingWhenClosed => 'Outside office hours';

  @override
  String get forwardingWhenHoliday => 'On holidays';

  @override
  String get forwardingWhenNoAnswer => 'When nobody answers';

  @override
  String get forwardingWhenNoAnswerHint => 'After the ring time, or at once when no device rings.';

  @override
  String get forwardingWhenOpen => 'During office hours';

  @override
  String get forwardingWhenTimes => 'On days and at times';

  @override
  String get forwardingWhenUnregistered => 'When no device is online';

  @override
  String get forwardingWhenUnregisteredHint => 'When none of your phones, apps or web callers is signed in.';

  @override
  String get hold => 'Hold';

  @override
  String get keypad => 'Keypad';

  @override
  String get knockAdmit => 'Admit';

  @override
  String knockCount(String count) {
    return 'Waiting: $count';
  }

  @override
  String get knockDeny => 'Deny';

  @override
  String get knockFailed => 'That did not work. Try again.';

  @override
  String get knockJoin => 'Join';

  @override
  String knockMore(String count) {
    return '$count more are waiting';
  }

  @override
  String get knockNone => 'Nobody is waiting now';

  @override
  String get knockNotice => 'Someone is waiting for your meeting';

  @override
  String get knockPersonal => 'Personal room';

  @override
  String get knockTitle => 'People waiting for your meetings';

  @override
  String get microphone => 'Microphone';

  @override
  String get mute => 'Mute';

  @override
  String get password => 'Password';

  @override
  String get phoneDeviceDisabled => 'This device is switched off for calls. Ask an administrator to switch it on.';

  @override
  String get phoneDeviceRemoved => 'This device was removed. Connect again to make and take calls here.';

  @override
  String get phoneNoCalls => 'No calls on this device right now.';

  @override
  String get phoneReplaced => 'The phone was opened in another copy of this app.';

  @override
  String get phoneServerRefused => 'The server did not accept this device.';

  @override
  String get phoneSetupCopy => 'Copy link';

  @override
  String get phoneSetupExpired => 'The setup link has expired.';

  @override
  String get phoneSetupHide => 'Hide';

  @override
  String get phoneSetupLink => 'Phone app setup link';

  @override
  String get phoneSetupQr => 'Phone app setup QR code';

  @override
  String get phoneSetupReplace => 'Replace';

  @override
  String get phoneSetupScan => 'Scan this code in the NeoPBX app. The link works once and expires in five minutes.';

  @override
  String get phoneSetupShow => 'Show QR code';

  @override
  String get phoneSetupTitle => 'Set up the phone app';

  @override
  String get phoneSignInUnreadable => 'The app can\'t read its saved sign-in. Unlock the keyring, or sign in again.';

  @override
  String get pushCheckBattery => 'Battery saving may keep calls from ringing while NeoPBX is in the background.';

  @override
  String get pushCheckDoNotDisturb =>
      'Do Not Disturb holds back calls. Let calls from anyone through to hear them ring.';

  @override
  String get pushCheckFullScreen => 'Calls cannot fill the screen while the phone is locked.';

  @override
  String get pushCheckMicrophone => 'The microphone is off for NeoPBX. The other side cannot hear you.';

  @override
  String get pushCheckNotifications => 'Notifications are off for NeoPBX. Calls may not show while the app is closed.';

  @override
  String get pushChecksOk => 'Nothing on this phone keeps calls from ringing.';

  @override
  String get pushChecksText => 'Check that calls reach this phone while NeoPBX is closed.';

  @override
  String get pushChecksTitle => 'Calls when the app is closed';

  @override
  String get pushEndedOffline => 'The call ended while this phone was offline.';

  @override
  String get pushNewFax => 'New fax';

  @override
  String get pushNewVoicemail => 'New voicemail';

  @override
  String get pushOnlyWhileOpen => 'This build has no push service, so calls arrive only while NeoPBX is open.';

  @override
  String get pushProvisionalCaller => 'NeoPBX call';

  @override
  String get pushTestButton => 'Send a test call to this phone';

  @override
  String get pushTestCallName => 'NeoPBX test call';

  @override
  String get pushTestLost =>
      'The test call left the phone system but did not reach this phone. Check the points above.';

  @override
  String get pushTestRang => 'The test call rang on this phone.';

  @override
  String get pushTestRefused =>
      'The push service refused the test call. Ask your administrator to check the push relay.';

  @override
  String get pushTestSent => 'Close the app or lock the phone now. The test call rings in 10 seconds.';

  @override
  String get pushTestUnknown => 'The phone system cannot say what became of the test call.';

  @override
  String get pushTestWaiting => 'The test call is on its way.';

  @override
  String get queuesActionFailed => 'That did not work. Try again.';

  @override
  String get queuesEndBreak => 'End break';

  @override
  String get queuesLogInAll => 'Log into all';

  @override
  String get queuesLogOutAll => 'Log out of all';

  @override
  String get queuesLoggedIn => 'Logged in';

  @override
  String queuesLoggedInTo(String name) {
    return 'Logged into $name';
  }

  @override
  String get queuesMineFailed => 'Your queues could not be loaded.';

  @override
  String get queuesOnBreakSince => 'On a break since';

  @override
  String get queuesStateAvailable => 'Free';

  @override
  String get queuesStateBusy => 'On a call';

  @override
  String get queuesStateLoggedOut => 'Logged out';

  @override
  String get queuesStateOnBreak => 'On a break';

  @override
  String get queuesStateRinging => 'Ringing';

  @override
  String get queuesStateWrapUp => 'Wrapping up';

  @override
  String get queuesTakeBreak => 'Take a break';

  @override
  String get queuesTitle => 'My queues';

  @override
  String get readOnlyPage => 'You can view this page but not change it.';

  @override
  String get recentAddContact => 'Add to contacts';

  @override
  String get recentAll => 'All';

  @override
  String get recentCallBack => 'Call back';

  @override
  String get recentContactsDenied => 'Allow contacts in the phone\'s settings to save this number.';

  @override
  String get recentCopyNumber => 'Copy number';

  @override
  String get recentDetailFailed => 'The call\'s details could not be loaded.';

  @override
  String get recentEarpiece => 'Earpiece';

  @override
  String get recentElsewhere => 'Answered by someone else';

  @override
  String get recentEmptyIncoming => 'No incoming calls.';

  @override
  String get recentEmptyMissed => 'No missed calls.';

  @override
  String get recentEmptyOutgoing => 'No outgoing calls.';

  @override
  String get recentEmptyText => 'Calls you make and take on any of your devices show up here.';

  @override
  String get recentEmptyTitle => 'No calls yet';

  @override
  String get recentFactCall => 'Call';

  @override
  String get recentFactDevice => 'Device';

  @override
  String get recentFactLength => 'Length';

  @override
  String get recentFactLine => 'Line';

  @override
  String get recentFactQuality => 'Quality';

  @override
  String get recentFactQueue => 'Queue';

  @override
  String get recentFactWhen => 'When';

  @override
  String get recentHelpLine => 'Help line';

  @override
  String get recentHiddenNumber => 'Hidden number';

  @override
  String get recentIncoming => 'Incoming';

  @override
  String get recentLoadFailed => 'The calls could not be loaded.';

  @override
  String get recentLoadMore => 'Load more';

  @override
  String get recentMissed => 'Missed';

  @override
  String get recentMissedAsFax => 'Missed call, sounded like a fax machine';

  @override
  String get recentNoExtension => 'Your account has no extension yet.';

  @override
  String get recentOpenDialPad => 'Open the dial pad';

  @override
  String get recentOutgoing => 'Outgoing';

  @override
  String get recentPause => 'Pause';

  @override
  String get recentPlay => 'Play';

  @override
  String get recentPlayerFailed => 'The audio could not be played.';

  @override
  String get recentPosition => 'Position';

  @override
  String get recentRecordingForbidden => 'You cannot listen to recordings on this server.';

  @override
  String get recentRecordingProcessing => 'The recording is being prepared.';

  @override
  String get recentRecordingTitle => 'Recording';

  @override
  String get recentSavedContact => 'Saved to contacts';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Speaker $channel';
  }

  @override
  String get recentSummaryTitle => 'Summary';

  @override
  String get recentTranscribe => 'Transcribe';

  @override
  String get recentTranscriptLoadFailed => 'The transcript could not be loaded.';

  @override
  String get recentTranscriptNone => 'There is no transcript.';

  @override
  String get recentTranscriptPending => 'The transcript is being made.';

  @override
  String get recentTranscriptSilent => 'Nobody spoke in it.';

  @override
  String get recentTranscriptTitle => 'Transcript';

  @override
  String get record => 'Record';

  @override
  String get recordingsActionFailed => 'That did not work. Try again.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from to $to';
  }

  @override
  String get recordingsDelete => 'Delete';

  @override
  String get recordingsDeleteConfirm =>
      'The recording is deleted on the server and in the archive. This cannot be undone.';

  @override
  String get recordingsDeleteTitle => 'Delete this recording?';

  @override
  String get recordingsEmpty => 'No call has been recorded yet.';

  @override
  String get recordingsLoadFailed => 'The recordings could not be loaded.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: not recorded';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: not recorded from $from on';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: not recorded from $from to $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: not recorded until $to';
  }

  @override
  String get recordingsNotPlayable => 'This recording has no file to play.';

  @override
  String get recordingsTitle => 'Recordings';

  @override
  String get recoveryCode => 'Recovery code';

  @override
  String get refresh => 'Refresh';

  @override
  String get retry => 'Retry';

  @override
  String get save => 'Save';

  @override
  String get sessionsAppHeading => 'App sessions';

  @override
  String get sessionsBrowserHeading => 'Browser sessions';

  @override
  String get sessionsBrowserWebOnly => 'Browser sessions can only be viewed and ended in the web console.';

  @override
  String get sessionsEmpty => 'No sessions.';

  @override
  String get sessionsEnd => 'End';

  @override
  String get sessionsEndFailed => 'Could not end the session.';

  @override
  String get sessionsEndThisPhone => 'This signs this phone out of this phone system. You can sign in again later.';

  @override
  String sessionsLastSeen(String time) {
    return 'Last seen: $time';
  }

  @override
  String get sessionsLoadFailed => 'Could not load the sessions.';

  @override
  String get sessionsOwnNote => 'Where your account is signed in now.';

  @override
  String get sessionsSignOutEverywhere => 'Sign out everywhere…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Every session of your account ends, this one too. You then sign in again.';

  @override
  String sessionsStartedAt(String date) {
    return 'Signed in $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Signed in $date from $ip';
  }

  @override
  String get sessionsTitle => 'Sessions';

  @override
  String get sessionsUnknownDevice => 'Unknown browser';

  @override
  String get settingsAbout => 'About';

  @override
  String get settingsAllowNotifications => 'Allow notifications';

  @override
  String get settingsAppLock => 'App lock';

  @override
  String get settingsAppLock15m => '15 minutes';

  @override
  String get settingsAppLock1m => '1 minute';

  @override
  String get settingsAppLock30m => '30 minutes';

  @override
  String get settingsAppLock5m => '5 minutes';

  @override
  String get settingsAppLockAfter => 'Lock after';

  @override
  String get settingsAppLockHint =>
      'Locks opening the app with fingerprint, face or the phone’s screen lock, and hides content in the app switcher. Incoming calls and notifications still appear.';

  @override
  String get settingsAppLockImmediately => 'Immediately';

  @override
  String get settingsAppLockUnavailable =>
      'Set up fingerprint, face unlock or a screen lock in the phone settings first.';

  @override
  String get settingsAppLockedReason => 'Unlock NeoPBX';

  @override
  String get settingsAppLockedTitle => 'NeoPBX is locked';

  @override
  String get settingsAppUnlock => 'Unlock';

  @override
  String get settingsAppearance => 'Appearance';

  @override
  String get settingsCallWaiting => 'Call waiting';

  @override
  String get settingsCalls => 'Calls';

  @override
  String get settingsClose => 'Close settings';

  @override
  String get settingsDefaultRoute => 'Default audio route';

  @override
  String get settingsDeviceOffline => 'Offline';

  @override
  String get settingsDeviceOnline => 'Online';

  @override
  String get settingsDevicesEmpty => 'No registered devices.';

  @override
  String get settingsDevicesHeading => 'Registered devices';

  @override
  String get settingsDevicesNoPermission => 'Only administrators can list the devices on this phone system.';

  @override
  String get settingsDiagnostics => 'Save diagnostics';

  @override
  String get settingsDiagnosticsFailed => 'Could not save the diagnostics file.';

  @override
  String get settingsDiagnosticsHint => 'Writes a file without tokens, phone numbers or names.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Diagnostics saved to $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'If a call went wrong, save this right after it and send the file to the person who runs your phone system.';

  @override
  String get settingsForwarding => 'Forwarding';

  @override
  String get settingsForwardingTitle => 'Status and forwarding';

  @override
  String get settingsGallery => 'Component gallery';

  @override
  String get settingsInputLevel => 'Input level';

  @override
  String get settingsLanguage => 'Language';

  @override
  String get settingsLicences => 'Licences';

  @override
  String get settingsLicencesNotices => 'Third-party notices';

  @override
  String get settingsLicencesPackages => 'Packages';

  @override
  String get settingsMoveDown => 'Move down';

  @override
  String get settingsMoveUp => 'Move up';

  @override
  String get settingsNoiseDefault => 'Noise suppression by default';

  @override
  String get settingsNotifications => 'Notifications';

  @override
  String get settingsNotifyCalls => 'Incoming calls';

  @override
  String get settingsNotifyFax => 'Faxes';

  @override
  String get settingsNotifyHidePreview => 'Hide sender and message text';

  @override
  String get settingsNotifyHidePreviewHint => 'Shows only NeoPBX and New message, without quick reply.';

  @override
  String get settingsNotifyMeetings => 'Meetings';

  @override
  String get settingsNotifyMessages => 'Messages';

  @override
  String get settingsNotifyMissed => 'Missed calls';

  @override
  String get settingsNotifyOngoing => 'Ongoing calls';

  @override
  String get settingsNotifyPermissionOff => 'Notifications are off in the phone settings.';

  @override
  String get settingsNotifyVoicemail => 'Voicemail';

  @override
  String get settingsOpenPhoneSettings => 'Open phone settings';

  @override
  String get settingsPermissionDefault => 'Not asked yet';

  @override
  String get settingsPermissionDenied => 'Blocked';

  @override
  String get settingsPermissionGranted => 'Allowed';

  @override
  String get settingsPhoneCallList => 'Show calls in the phone’s own call list';

  @override
  String get settingsPhoneSystemActive => 'Dial pad calls from here';

  @override
  String get settingsPhoneSystemName => 'Name on this phone';

  @override
  String get settingsPhoneSystemRename => 'Rename';

  @override
  String get settingsPhoneSystemRenameTitle => 'Rename phone system';

  @override
  String get settingsPlayTone => 'Play the ring tone';

  @override
  String get settingsRemove => 'Remove from this phone';

  @override
  String get settingsRemoveEmergency => 'An emergency call is up. Hang up first.';

  @override
  String get settingsRemoveText => 'The app signs out and forgets this phone system. You can add it again later.';

  @override
  String settingsRemoveTitle(String name) {
    return 'Remove $name?';
  }

  @override
  String get settingsRingTone => 'Ring tone';

  @override
  String get settingsRingToneSystem => 'Phone’s default';

  @override
  String get settingsRouteBluetooth => 'Bluetooth or headset';

  @override
  String get settingsRouteEarpiece => 'Phone';

  @override
  String get settingsRouteSpeaker => 'Speaker';

  @override
  String get settingsRunSetup => 'Run setup again';

  @override
  String get settingsSameAsPhone => 'Same as the phone';

  @override
  String get settingsSecurity => 'Security';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: server $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: version unavailable';
  }

  @override
  String get settingsSessionsAndDevices => 'Sessions and devices';

  @override
  String get settingsSessionsThisPhone => 'This phone';

  @override
  String get settingsSignInAgain => 'Sign in again';

  @override
  String get settingsSignOutAfterCall => 'Signs out when the call ends.';

  @override
  String get settingsSignOutNotDeleted =>
      'Signed out. The saved sign-in could not be deleted from this device yet. NeoPBX tries again.';

  @override
  String get settingsSignOutPhone => 'Sign out of this phone';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'You will stop getting calls from $name on this phone until you sign in again.';
  }

  @override
  String get settingsSmartPaste => 'Smart paste';

  @override
  String get settingsSmartPasteHint => 'Offer to call or paste when the clipboard holds a phone number.';

  @override
  String get settingsStaySignedIn => 'Stay signed in';

  @override
  String get settingsStopTest => 'Stop';

  @override
  String get settingsTestMic => 'Test the microphone';

  @override
  String get settingsTestSpeaker => 'Play a test tone';

  @override
  String get settingsTitle => 'Settings';

  @override
  String get settingsToneBright => 'Bright';

  @override
  String get settingsToneChord => 'Chord';

  @override
  String get settingsToneClassic => 'Classic';

  @override
  String get settingsToneSoft => 'Soft';

  @override
  String settingsVersion(String version) {
    return 'Version $version';
  }

  @override
  String get settingsVibration => 'Vibration';

  @override
  String get setupAudioText => 'Say something. The bar moves when the microphone hears you.';

  @override
  String get setupAudioTitle => 'Test your audio';

  @override
  String get setupMicAllow => 'Allow microphone';

  @override
  String get setupMicAllowed => 'Microphone allowed.';

  @override
  String get setupMicText =>
      'NeoPBX needs the microphone to make and take calls. Audio is only sent while a call is up.';

  @override
  String get setupNotificationsAllowed => 'Notifications allowed.';

  @override
  String get setupNotificationsText =>
      'NeoPBX uses notifications to tell you about incoming calls, messages and voicemail.';

  @override
  String get setupPlayTestSound => 'Play a test sound';

  @override
  String get setupSkip => 'Skip';

  @override
  String get setupStart => 'Start';

  @override
  String setupStep(String current, String total) {
    return 'Step $current of $total';
  }

  @override
  String get setupSystemText =>
      'Calls from the dial pad go through this phone system. You can add another one later in Settings.';

  @override
  String get setupSystemTitle => 'Choose your phone system';

  @override
  String get signIn => 'Sign in';

  @override
  String get signInAddressNotAllowed => 'This phone system cannot be reached from your address.';

  @override
  String get signInCode => 'Code';

  @override
  String get signInCodeText => 'Open your authenticator app and enter the six digits it shows for this phone system.';

  @override
  String get signInCodeTitle => 'Enter the code';

  @override
  String get signInEnrolAccountNote =>
      'Make sure you trust this phone system before continuing. It will sign this phone into the account that created the code.';

  @override
  String get signInEnrolCameraDenied =>
      'Allow camera access in your phone settings to scan a QR code, or import a setup file instead.';

  @override
  String get signInEnrolCameraUnavailable => 'No camera is available on this device. Import a setup file instead.';

  @override
  String get signInEnrolConfirm => 'Sign in to this phone system';

  @override
  String get signInEnrolExpired =>
      'This setup code has expired or was already used. Make a new one in the web console and try again.';

  @override
  String get signInEnrolInvalid => 'That setup code or file is not valid.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'This phone already has $account on this phone system. Continuing replaces that sign-in.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Phone system: $host';
  }

  @override
  String get signInEnrolTitle => 'Confirm setup';

  @override
  String get signInErrorUnknown => 'Something went wrong. Try again.';

  @override
  String get signInImportFile => 'Import setup file';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Account: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'This code does not work. Ask the person who gave it to you for a new one.';

  @override
  String get signInInviteNeedsBrowser =>
      'This phone system needs a second factor that this app cannot set up. Open the link in a browser to choose your password, then sign in here.';

  @override
  String get signInInviteNote =>
      'Continue only if this is you and you trust this phone system. Next you choose how you sign in.';

  @override
  String get signInInviteTitle => 'Your invitation';

  @override
  String get signInMustEnrol =>
      'Your phone system asks for a second factor first. Set one up in the web console, then sign in here.';

  @override
  String get signInNoKeyring =>
      'This computer has no keyring to keep your sign-in safe. Set up GNOME Keyring or KWallet, then try again.';

  @override
  String get signInNoMethods => 'This phone system offers no way for this app to sign in.';

  @override
  String get signInOtherAddress => 'Use another address';

  @override
  String get signInPasskey => 'Sign in with a passkey';

  @override
  String get signInPasskeyFailed => 'Signing in with the passkey did not work.';

  @override
  String get signInPasskeyNone => 'No passkey for this phone system was found on this phone.';

  @override
  String signInPresetServer(String host) {
    return 'Your administrator set this server: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Sign in with $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'The sign-in through $name did not finish.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'This phone system cannot sign the app in through $name yet. Sign in with your password, or ask your administrator.';
  }

  @override
  String get signInRecoverySaved => 'I saved them';

  @override
  String get signInRecoveryText =>
      'Each code signs you in once if you lose this phone. Keep them somewhere safe. You see them only now.';

  @override
  String get signInRecoveryTitle => 'Save your recovery codes';

  @override
  String get signInScanQr => 'Scan QR code';

  @override
  String get signInSessionAfterCall => 'Your session ended. Sign in again after this call.';

  @override
  String get signInSessionEnded => 'Your session ended on the server, so you need to sign in again.';

  @override
  String get signInSessionMigrated => 'This app updated how sign-in works, so you need to sign in again.';

  @override
  String get signInSessionNotSaved =>
      'The new sign-in couldn\'t be stored on this device. Unlock the device or its keyring, check its storage, then sign in again.';

  @override
  String get signInSessionReused =>
      'An older copy of this sign-in was used, so it was ended for safety. Sign in again, and check Sessions for devices you don\'t know.';

  @override
  String get signInSessionUnknown => 'This phone system no longer knows this sign-in. Sign in again.';

  @override
  String get signInSetupNewPassword => 'New password';

  @override
  String get signInSetupPasskey => 'Use a passkey on this phone';

  @override
  String get signInSetupPasswordMismatch => 'The two passwords differ.';

  @override
  String get signInSetupRepeatPassword => 'Repeat the password';

  @override
  String get signInSetupSavePassword => 'Save password';

  @override
  String get signInSetupText =>
      'From now on you sign in with this. Nobody else learns it, not your administrator either.';

  @override
  String get signInSetupTitle => 'Choose how you sign in';

  @override
  String signInTitle(String name) {
    return 'Sign in to $name';
  }

  @override
  String get signInUseAppCode => 'Use the code from the app';

  @override
  String get signInUseRecovery => 'Use a recovery code';

  @override
  String get signOut => 'Sign out';

  @override
  String get speaker => 'Speaker';

  @override
  String get speechMakeTranscript => 'Transcribe';

  @override
  String get speechMakeTranscriptAgain => 'Transcribe again';

  @override
  String get speechSummaryPending => 'The summary is being written.';

  @override
  String get speechSummaryTitle => 'Summary';

  @override
  String speechTranscriptFailed(String reason) {
    return 'No transcript: $reason';
  }

  @override
  String get speechTranscriptPending => 'The transcript is being made.';

  @override
  String get speechTranscriptSilent => 'Nobody spoke in it.';

  @override
  String get speechTranscriptTitle => 'Transcript';

  @override
  String get statusActive => 'Active';

  @override
  String get statusAvailable => 'Available';

  @override
  String get statusAvailableDetail => 'Calls ring on all your devices';

  @override
  String get statusAway => 'Away';

  @override
  String get statusAwayDetail => 'Calls still ring, the team sees you are away';

  @override
  String statusChange(String status) {
    return 'Your status: $status. Change status';
  }

  @override
  String get statusClear => 'Clear status';

  @override
  String get statusCustomTime => 'Pick a time';

  @override
  String get statusDnd => 'Do not disturb';

  @override
  String get statusDndDetail => 'Calls go to voicemail';

  @override
  String get statusDuration1h => '1 hour';

  @override
  String get statusDuration2h => '2 hours';

  @override
  String get statusDuration30m => '30 minutes';

  @override
  String get statusDuration4h => '4 hours';

  @override
  String get statusDuration8h => '8 hours';

  @override
  String get statusNoRingDetail => 'Calls do not ring on your devices';

  @override
  String get statusRevertTo => 'Then switch back to';

  @override
  String get statusSave => 'Save';

  @override
  String get statusTitle => 'Your status';

  @override
  String statusUntilShort(String time) {
    return 'until $time';
  }

  @override
  String get stayChannel => 'Connection';

  @override
  String get stayConnecting => 'Connecting';

  @override
  String stayMissed(String time) {
    return 'NeoPBX was stopped. Calls have not rung since $time.';
  }

  @override
  String get stayOffline => 'Calls do not ring now';

  @override
  String get stayOpenAgain => 'Open NeoPBX to connect again.';

  @override
  String get stayReady => 'Ready for calls';

  @override
  String get staySetting => 'Stay connected for calls';

  @override
  String get staySettingText =>
      'This app has no push service, so it stays connected to ring while it is closed. That costs battery.';

  @override
  String staySystemsAway(String names) {
    return 'Not connected to $names';
  }

  @override
  String get stepUpCode => 'Code from your app';

  @override
  String get stepUpCodeHint => 'Or one of your recovery codes.';

  @override
  String get stepUpCodeRequired => 'Enter the code.';

  @override
  String get stepUpConfirm => 'Confirm';

  @override
  String get stepUpFailed => 'The password or code is wrong.';

  @override
  String get stepUpMessage => 'This change needs your password again.';

  @override
  String get stepUpPasskey => 'Use a passkey';

  @override
  String get stepUpPasskeyFailed => 'That did not work. A security key without a PIN also needs your password.';

  @override
  String get stepUpPassword => 'Your password';

  @override
  String get stepUpPasswordRequired => 'Enter your password.';

  @override
  String stepUpProvider(String name) {
    return 'Confirm at $name that it is you. It opens in your browser, and you come back to the app afterwards.';
  }

  @override
  String get stepUpProviderContinue => 'Continue';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'No browser on this device could open $name. Set up or turn on a browser and try again.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name confirmed it is you but did not say when you signed in, so NeoPBX cannot accept it. An administrator has to let $name send the sign-in time.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name did not ask you to sign in again, so it could not confirm it is you. Sign out at $name, sign in there again and try once more.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'You signed in at $name as someone else. Sign in there as yourself and try again.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name did not confirm it is you. The sign-in there was cancelled or refused.';
  }

  @override
  String get stepUpProviderSignedOut => 'You were signed out meanwhile. Sign in again and make the change once more.';

  @override
  String get stepUpProviderTooLate => 'The confirmation took too long. Try again.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name cannot be reached right now. Try again in a moment.';
  }

  @override
  String get stepUpTitle => 'Confirm it is you';

  @override
  String get stop => 'Stop';

  @override
  String get systemsAdd => 'Add a phone system';

  @override
  String systemsDetail(String name, String number) {
    return '$name, extension $number';
  }

  @override
  String get systemsHeading => 'Phone systems';

  @override
  String get systemsSignedOut => 'Signed out';

  @override
  String get systemsTitle => 'Phone system';

  @override
  String get tabsChat => 'Chat';

  @override
  String get tabsContacts => 'Contacts';

  @override
  String get tabsFax => 'Fax';

  @override
  String get tabsRecent => 'Recent';

  @override
  String tabsRecentCount(String count) {
    return 'Recent ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Recent, $count missed';
  }

  @override
  String get tabsTeam => 'Team';

  @override
  String get tabsVoicemail => 'Voicemail';

  @override
  String get teamAllDepartments => 'All departments';

  @override
  String get teamChatAction => 'Chat';

  @override
  String get teamDepartment => 'Department';

  @override
  String get teamEmptyText => 'Your colleagues and their status show up here.';

  @override
  String get teamEmptyTitle => 'No colleagues to show';

  @override
  String get teamEveryone => 'Everyone';

  @override
  String teamExtensionLine(String number) {
    return 'Extension $number';
  }

  @override
  String get teamFavourite => 'Favourite';

  @override
  String get teamFavouriteFailed => 'Could not save the favourite. Try again.';

  @override
  String get teamFavourites => 'Favourites';

  @override
  String get teamFavouritesOnly => 'Show favourites only';

  @override
  String get teamLoadFailed => 'The colleagues could not be loaded.';

  @override
  String get teamNobodyMatches => 'Nobody in the team matches.';

  @override
  String get teamNumbers => 'Numbers';

  @override
  String get teamPresenceOffline => 'Offline';

  @override
  String get teamPresenceOnCall => 'On a call';

  @override
  String get teamPresenceOnHold => 'On hold';

  @override
  String get teamPresenceRinging => 'Ringing';

  @override
  String get teamQueueBreak => 'On a break';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, nobody waiting';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count waiting';
  }

  @override
  String get teamSearch => 'Search the team';

  @override
  String get teamStatusCustom1 => 'Lunch';

  @override
  String get teamStatusCustom2 => 'Business trip';

  @override
  String get teamStatusNote => 'Status';

  @override
  String get themeDark => 'Dark';

  @override
  String get themeLight => 'Light';

  @override
  String get today => 'Today';

  @override
  String get undo => 'Undo';

  @override
  String get updateAllow => 'Android asks once whether NeoPBX may install its own updates.';

  @override
  String get updateAllowButton => 'Allow';

  @override
  String get updateBlocked => 'This phone does not allow the update. Ask your administrator.';

  @override
  String get updateBusy => 'Not during a call or while a fax is on its way. Try again afterwards.';

  @override
  String get updateByAdmin => 'Your administrator updates this app.';

  @override
  String updateDeveloper(String version) {
    return 'Android did not take version $version: Google does not know its developer yet. The phone\'s developer options can allow such apps.';
  }

  @override
  String get updateInstall => 'Update';

  @override
  String get updateInstallText => 'NeoPBX closes for a moment. Calls ring again right after, also before you open it.';

  @override
  String get updateLook => 'Look for updates';

  @override
  String get updateLooking => 'Looking for updates…';

  @override
  String get updateNetwork => 'Android could not check the update. Connect the phone to the internet and try again.';

  @override
  String get updateNoPackage => 'The new version has no package for this device.';

  @override
  String get updateNoSpace => 'There is not enough space on this phone for the update.';

  @override
  String get updateOtherApp => 'The app that installed NeoPBX also updates it.';

  @override
  String get updateOwnBuild => 'This copy was not made by NeoPBX, so it gets no updates from it.';

  @override
  String updateReady(String version) {
    return 'Version $version is ready.';
  }

  @override
  String get updateTitle => 'Updates';

  @override
  String get updateUpToDate => 'NeoPBX is up to date.';

  @override
  String updateWaitsWifi(String version) {
    return 'Version $version is out. It downloads once the phone is on Wi-Fi.';
  }

  @override
  String get updateWifiOnly => 'Download over Wi-Fi only';

  @override
  String get username => 'Username';

  @override
  String get voicemailAccessDenied => 'You do not have permission to view or change this mailbox.';

  @override
  String get voicemailActionFailed => 'That did not work. Try again.';

  @override
  String get voicemailActiveGreeting => 'Active greeting';

  @override
  String get voicemailAudioFailed => 'The recording could not be played. Try again.';

  @override
  String get voicemailAudioOutput => 'Audio output';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Audio output: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Off: callers cannot leave messages';

  @override
  String get voicemailBoxPicker => 'Mailbox';

  @override
  String get voicemailCallBack => 'Call back';

  @override
  String get voicemailChatUnavailable => 'Could not open chat with this colleague.';

  @override
  String get voicemailColCaller => 'Caller';

  @override
  String get voicemailColLength => 'Length';

  @override
  String get voicemailColReceived => 'Received';

  @override
  String get voicemailDelete => 'Delete message';

  @override
  String get voicemailDeletedDone => 'The message was deleted.';

  @override
  String get voicemailDeliveryAttach => 'A mail with the recording';

  @override
  String get voicemailDeliveryAttachDelete => 'A mail with the recording, then delete it';

  @override
  String get voicemailDeliveryNone => 'No mail';

  @override
  String get voicemailDeliveryNotify => 'A mail with a link';

  @override
  String get voicemailEarpiece => 'Earpiece';

  @override
  String get voicemailEmptyFiltered => 'No message matches the filter.';

  @override
  String get voicemailEmptyText => 'Messages for you and the mailboxes you may hear show up here.';

  @override
  String get voicemailEmptyTitle => 'No messages';

  @override
  String get voicemailFilterAll => 'All';

  @override
  String get voicemailFilterHeard => 'Heard';

  @override
  String get voicemailFilterNew => 'New';

  @override
  String get voicemailForward => 'Forward';

  @override
  String get voicemailForwardHint => 'The mailbox gets a copy; this one keeps the message.';

  @override
  String get voicemailForwardPick => 'Choose a mailbox';

  @override
  String get voicemailForwardTitle => 'Forward the message';

  @override
  String voicemailForwardedDone(String box) {
    return 'A copy went to $box.';
  }

  @override
  String get voicemailGreetingBusy => 'On a call';

  @override
  String get voicemailGreetingBusyHint => 'Plays while you are on another call.';

  @override
  String get voicemailGreetingByPhone => 'Recorded by phone';

  @override
  String get voicemailGreetingDefault => 'Default prompt';

  @override
  String get voicemailGreetingDelete => 'Delete greeting';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Delete the greeting $greeting? The default prompt plays again.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Delete this greeting?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'The greeting $greeting was deleted.';
  }

  @override
  String get voicemailGreetingName => 'Your name';

  @override
  String get voicemailGreetingNameHint => 'Said in the default prompt instead of the number.';

  @override
  String get voicemailGreetingRecordedState => 'Recorded';

  @override
  String get voicemailGreetingTemporary => 'For a while';

  @override
  String get voicemailGreetingTemporaryHint => 'Plays instead of the others while it is switched on, for holidays.';

  @override
  String get voicemailGreetingUnavailable => 'Not available';

  @override
  String get voicemailGreetingUnavailableHint => 'Plays when nobody answers or no phone is online.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'The greeting $greeting was saved.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Uploaded';

  @override
  String get voicemailGreetingsFailed => 'The greetings could not be loaded.';

  @override
  String get voicemailGroupAdmin => 'Mailbox';

  @override
  String get voicemailGroupMenu => 'Dial-in menu';

  @override
  String get voicemailGroupMenuDesc =>
      'Dial *97 on a phone, or call in from outside and enter the mailbox and its PIN.';

  @override
  String get voicemailGroupTemporary => 'Temporary greeting';

  @override
  String get voicemailHeadphones => 'Headphones';

  @override
  String get voicemailLanguageDe => 'German';

  @override
  String get voicemailLanguageDefault => 'Like the department';

  @override
  String get voicemailLanguageEn => 'English';

  @override
  String get voicemailListFailed => 'The messages could not be loaded.';

  @override
  String get voicemailListen => 'Listen';

  @override
  String get voicemailLoadFailed => 'Your mailboxes could not be loaded.';

  @override
  String get voicemailLoadMore => 'Show more';

  @override
  String get voicemailLockedUntil => 'Locked after wrong PINs until';

  @override
  String get voicemailMailAddressInvalid => 'Enter a valid mail address or leave it empty.';

  @override
  String get voicemailMarkHeard => 'Mark as heard';

  @override
  String get voicemailMarkNew => 'Mark as new';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX needs the microphone to record a greeting. Turn on Microphone for NeoPBX in the phone\'s settings, then try again.';

  @override
  String voicemailNewCount(String count) {
    return '$count new';
  }

  @override
  String get voicemailNoBox => 'Your account has no extension, so it has no mailbox.';

  @override
  String get voicemailNoForwardTargets => 'No other mailbox is available to forward to.';

  @override
  String get voicemailPause => 'Pause';

  @override
  String get voicemailPinAgain => 'The same PIN again';

  @override
  String get voicemailPinChange => 'Change PIN…';

  @override
  String get voicemailPinChoose => 'Choose a PIN…';

  @override
  String get voicemailPinInvalid => 'Enter 4 to 12 digits.';

  @override
  String get voicemailPinMismatch => 'The two PINs are not the same.';

  @override
  String get voicemailPinNew => 'New PIN';

  @override
  String get voicemailPinRules =>
      'Only digits, at least four. Repeated digits, runs like 1234 and the extension\'s number are refused.';

  @override
  String get voicemailPinSave => 'Save PIN';

  @override
  String get voicemailPinSaved => 'The PIN was saved.';

  @override
  String get voicemailPinSetHelp => 'The mailbox has a PIN.';

  @override
  String get voicemailPinUnsetHelp => 'Without a PIN the mailbox opens only from its own phones.';

  @override
  String get voicemailPlay => 'Play';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Playback speed: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Record again';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'Record $greeting';
  }

  @override
  String get voicemailRecording => 'Recording';

  @override
  String get voicemailScrubPosition => 'Position in message';

  @override
  String get voicemailSelectMessage => 'Select a message to listen and read the transcript.';

  @override
  String get voicemailSetDelivery => 'Mail about new messages';

  @override
  String get voicemailSetDeliveryHelp => 'Goes to the address below, else to the account\'s address.';

  @override
  String get voicemailSetEnabled => 'Callers can leave messages';

  @override
  String get voicemailSetEnabledHelp => 'Off: nobody reaches the mailbox and the message lamp stays dark.';

  @override
  String get voicemailSetLanguage => 'Language of the prompts';

  @override
  String get voicemailSetLanguageHelp => 'What callers and the dial-in menu hear.';

  @override
  String get voicemailSetLocked => 'Lockout';

  @override
  String get voicemailSetMailAddress => 'Mail address';

  @override
  String get voicemailSetMailAddressHelp => 'Empty: the address of your account.';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => 'Say who called before a message';

  @override
  String get voicemailSetPlayReceivedAt => 'Say when a message came';

  @override
  String get voicemailSetSkipPin => 'No PIN from my own phones';

  @override
  String get voicemailSetSkipPinHelp => '*97 on one of your devices opens the mailbox at once.';

  @override
  String get voicemailSetTakeUnanswered => 'Take calls nobody answers';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'When no forwarding rule takes a call that is not answered, busy or finds no phone, it ends here.';

  @override
  String get voicemailSetTemporary => 'Play the temporary greeting';

  @override
  String get voicemailSetTemporaryHelp => 'Callers hear it instead of the other greetings.';

  @override
  String get voicemailSetTemporaryMissing => 'Record or upload a temporary greeting first.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'The mailbox settings were changed meanwhile. The screen now shows what holds; make your change again.';

  @override
  String get voicemailSettingsSaved => 'Mailbox settings saved.';

  @override
  String get voicemailStateHeard => 'Heard';

  @override
  String get voicemailStateNew => 'New';

  @override
  String get voicemailTabGreetings => 'Greetings';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Voicemail, $count new';
  }

  @override
  String get voicemailTabSettings => 'Settings';

  @override
  String get voicemailUnknownCaller => 'Unknown caller';

  @override
  String get voicemailUnlock => 'End lockout';

  @override
  String get voicemailUnlocked => 'The lockout ended.';

  @override
  String get yesterday => 'Yesterday';
}
