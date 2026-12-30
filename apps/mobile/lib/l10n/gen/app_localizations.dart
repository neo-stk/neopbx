import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:material_ui/material_ui.dart' show GlobalMaterialLocalizations;
import 'package:intl/intl.dart' as intl;

import 'app_localizations_ar.dart';
import 'app_localizations_cs.dart';
import 'app_localizations_da.dart';
import 'app_localizations_de.dart';
import 'app_localizations_en.dart';
import 'app_localizations_es.dart';
import 'app_localizations_fi.dart';
import 'app_localizations_fr.dart';
import 'app_localizations_hi.dart';
import 'app_localizations_hu.dart';
import 'app_localizations_id.dart';
import 'app_localizations_it.dart';
import 'app_localizations_ja.dart';
import 'app_localizations_ko.dart';
import 'app_localizations_nb.dart';
import 'app_localizations_nl.dart';
import 'app_localizations_pl.dart';
import 'app_localizations_pt.dart';
import 'app_localizations_ro.dart';
import 'app_localizations_sv.dart';
import 'app_localizations_th.dart';
import 'app_localizations_tr.dart';
import 'app_localizations_uk.dart';
import 'app_localizations_vi.dart';
import 'app_localizations_zh.dart';

// ignore_for_file: type=lint

/// Callers can lookup localized strings with an instance of AppLocalizations
/// returned by `AppLocalizations.of(context)`.
///
/// Applications need to include `AppLocalizations.delegate()` in their app's
/// `localizationDelegates` list, and the locales they support in the app's
/// `supportedLocales` list. For example:
///
/// ```dart
/// import 'gen/app_localizations.dart';
///
/// return MaterialApp(
///   localizationsDelegates: AppLocalizations.localizationsDelegates,
///   supportedLocales: AppLocalizations.supportedLocales,
///   home: MyApplicationHome(),
/// );
/// ```
///
/// ## Update pubspec.yaml
///
/// Please make sure to update your pubspec.yaml to include the following
/// packages:
///
/// ```yaml
/// dependencies:
///   # Internationalization support.
///   flutter_localizations:
///     sdk: flutter
///   intl: any # Use the pinned version from flutter_localizations
///
///   # Rest of dependencies
/// ```
///
/// ## iOS Applications
///
/// iOS applications define key application metadata, including supported
/// locales, in an Info.plist file that is built into the application bundle.
/// To configure the locales supported by your app, you’ll need to edit this
/// file.
///
/// First, open your project’s ios/Runner.xcworkspace Xcode workspace file.
/// Then, in the Project Navigator, open the Info.plist file under the Runner
/// project’s Runner folder.
///
/// Next, select the Information Property List item, select Add Item from the
/// Editor menu, then select Localizations from the pop-up menu.
///
/// Select and expand the newly-created Localizations item then, for each
/// locale your application supports, add a new item and select the locale
/// you wish to add from the pop-up menu in the Value field. This list should
/// be consistent with the languages listed in the AppLocalizations.supportedLocales
/// property.
abstract class AppLocalizations {
  AppLocalizations(String locale) : localeName = intl.Intl.canonicalizedLocale(locale.toString());

  final String localeName;

  static AppLocalizations of(BuildContext context) {
    return Localizations.of<AppLocalizations>(context, AppLocalizations)!;
  }

  static const LocalizationsDelegate<AppLocalizations> delegate = _AppLocalizationsDelegate();

  /// A list of this localizations delegate along with the default localizations
  /// delegates.
  ///
  /// Returns a list of localizations delegates containing this delegate along with
  /// GlobalMaterialLocalizations.delegates.
  ///
  /// Additional delegates can be added by appending to this list in
  /// MaterialApp. This list does not have to be used at all if a custom list
  /// of delegates is preferred or required.
  static const List<LocalizationsDelegate<dynamic>> localizationsDelegates = <LocalizationsDelegate<dynamic>>[
    delegate,
    ...GlobalMaterialLocalizations.delegates,
  ];

  /// A list of this localizations delegate's supported locales.
  static const List<Locale> supportedLocales = <Locale>[
    Locale('ar'),
    Locale('cs'),
    Locale('da'),
    Locale('de'),
    Locale('en'),
    Locale('es'),
    Locale('fi'),
    Locale('fr'),
    Locale('hi'),
    Locale('hu'),
    Locale('id'),
    Locale('it'),
    Locale('ja'),
    Locale('ko'),
    Locale('nb'),
    Locale('nl'),
    Locale('pl'),
    Locale('pt'),
    Locale('ro'),
    Locale('sv'),
    Locale('th'),
    Locale('tr'),
    Locale('uk'),
    Locale('vi'),
    Locale('zh'),
    Locale('zh', 'TW'),
  ];

  /// Product key mobile.add.address
  ///
  /// In en, this message translates to:
  /// **'Address'**
  String get addAddress;

  /// Product key mobile.add.checking
  ///
  /// In en, this message translates to:
  /// **'Checking the address'**
  String get addChecking;

  /// Product key mobile.add.error_app_too_old
  ///
  /// In en, this message translates to:
  /// **'This app is too old for the phone system. Update the app and try again.'**
  String get addErrorAppTooOld;

  /// Product key mobile.add.error_certificate
  ///
  /// In en, this message translates to:
  /// **'The certificate of this address is not valid, so the app does not connect.'**
  String get addErrorCertificate;

  /// Product key mobile.add.error_empty
  ///
  /// In en, this message translates to:
  /// **'Type the address first.'**
  String get addErrorEmpty;

  /// Product key mobile.add.error_http
  ///
  /// In en, this message translates to:
  /// **'The app only connects over https.'**
  String get addErrorHttp;

  /// Product key mobile.add.error_invalid
  ///
  /// In en, this message translates to:
  /// **'This is not an address. Type it like pbx.example.com.'**
  String get addErrorInvalid;

  /// Product key mobile.add.error_network
  ///
  /// In en, this message translates to:
  /// **'The address cannot be reached. Check it and the connection.'**
  String get addErrorNetwork;

  /// Product key mobile.add.error_not_neopbx
  ///
  /// In en, this message translates to:
  /// **'No NeoPBX answers at this address.'**
  String get addErrorNotNeopbx;

  /// Product key mobile.add.error_server_too_old
  ///
  /// In en, this message translates to:
  /// **'This phone system is too old for the app. Ask your administrator to update it.'**
  String get addErrorServerTooOld;

  /// Product key mobile.add.text
  ///
  /// In en, this message translates to:
  /// **'Type the address of your phone system. Your administrator can tell you what it is.'**
  String get addText;

  /// Product key webcaller.incoming.answer
  ///
  /// In en, this message translates to:
  /// **'Answer'**
  String get answer;

  /// Product key webcaller.transfer.ask_first
  ///
  /// In en, this message translates to:
  /// **'Ask first'**
  String get askFirst;

  /// Product key webcaller.settings.audio
  ///
  /// In en, this message translates to:
  /// **'Audio'**
  String get audio;

  /// Product key webcaller.back_to_call
  ///
  /// In en, this message translates to:
  /// **'Back to the call'**
  String get backToCall;

  /// Product key mobile.bar.settings
  ///
  /// In en, this message translates to:
  /// **'Settings'**
  String get barSettings;

  /// Product key mobile.bar.system
  ///
  /// In en, this message translates to:
  /// **'Phone system: {name}. Switch'**
  String barSystem(String name);

  /// Product key webcaller.call_button
  ///
  /// In en, this message translates to:
  /// **'Call'**
  String get call;

  /// Product key mobile.call.action_not_sent
  ///
  /// In en, this message translates to:
  /// **'That didn\'t go through. The server cannot be reached.'**
  String get callActionNotSent;

  /// Product key supervisor.live_add_busy
  ///
  /// In en, this message translates to:
  /// **'{name} is busy'**
  String callAddBusy(String name);

  /// Product key supervisor.live_add_declined
  ///
  /// In en, this message translates to:
  /// **'{name} declined'**
  String callAddDeclined(String name);

  /// Product key supervisor.live_add_no_answer
  ///
  /// In en, this message translates to:
  /// **'{name} did not answer'**
  String callAddNoAnswer(String name);

  /// Product key mobile.call.add_now
  ///
  /// In en, this message translates to:
  /// **'Add to call'**
  String get callAddNow;

  /// Product key mobile.call.add_person
  ///
  /// In en, this message translates to:
  /// **'Add person'**
  String get callAddPerson;

  /// Product key caller.add.ringing
  ///
  /// In en, this message translates to:
  /// **'Ringing {name}…'**
  String callAddRinging(String name);

  /// Product key mobile.call.add_title
  ///
  /// In en, this message translates to:
  /// **'Add a person to the call'**
  String get callAddTitle;

  /// Product key supervisor.live_add_unavailable
  ///
  /// In en, this message translates to:
  /// **'{name} could not be reached'**
  String callAddUnavailable(String name);

  /// Product key mobile.call.and
  ///
  /// In en, this message translates to:
  /// **'{first} and {second}'**
  String callAnd(String first, String second);

  /// Product key caller.call.controls
  ///
  /// In en, this message translates to:
  /// **'Call controls'**
  String get callControls;

  /// Product key caller.door.camera
  ///
  /// In en, this message translates to:
  /// **'Camera of {name}'**
  String callDoorCamera(String name);

  /// Product key api_errors.door_not_opened
  ///
  /// In en, this message translates to:
  /// **'The door could not be opened. Try again.'**
  String get callDoorNotOpened;

  /// Product key caller.door.open
  ///
  /// In en, this message translates to:
  /// **'Open the door'**
  String get callDoorOpen;

  /// Product key caller.door.opened
  ///
  /// In en, this message translates to:
  /// **'Door opened'**
  String get callDoorOpened;

  /// Product key caller.move.on_device
  ///
  /// In en, this message translates to:
  /// **'In a call on your {device}'**
  String callElsewhereOnDevice(String device);

  /// Product key webcaller.elsewhere.take_failed
  ///
  /// In en, this message translates to:
  /// **'The call could not be taken. It stays on {device}.'**
  String callElsewhereTakeFailed(String device);

  /// Product key caller.move.take_here
  ///
  /// In en, this message translates to:
  /// **'Take it here'**
  String get callElsewhereTakeHere;

  /// Product key webcaller.elsewhere.taking
  ///
  /// In en, this message translates to:
  /// **'Taking the call…'**
  String get callElsewhereTaking;

  /// Product key mobile.call.emergency_may_not_be_out
  ///
  /// In en, this message translates to:
  /// **'The emergency call may not have gone out. Use another phone if you can. Still trying.'**
  String get callEmergencyMayNotBeOut;

  /// Product key mobile.call.emergency_not_placed
  ///
  /// In en, this message translates to:
  /// **'The emergency call did not go out. Use another phone.'**
  String get callEmergencyNotPlaced;

  /// Product key mobile.call.emergency_open
  ///
  /// In en, this message translates to:
  /// **'Open phone dialer'**
  String get callEmergencyOpen;

  /// Product key mobile.call.emergency_text
  ///
  /// In en, this message translates to:
  /// **'Emergency numbers go through your phone\'s own dialer, never through NeoPBX.'**
  String get callEmergencyText;

  /// Product key mobile.call.emergency_through_pbx
  ///
  /// In en, this message translates to:
  /// **'This device has no phone dialer, so the emergency call goes through NeoPBX.'**
  String get callEmergencyThroughPbx;

  /// Product key mobile.call.emergency_title
  ///
  /// In en, this message translates to:
  /// **'Emergency call'**
  String get callEmergencyTitle;

  /// Product key mobile.call.emergency_use_phone
  ///
  /// In en, this message translates to:
  /// **'The emergency call has not gone out yet. Use another phone if you can.'**
  String get callEmergencyUsePhone;

  /// Product key mobile.call.emergency_waiting
  ///
  /// In en, this message translates to:
  /// **'Waiting for the connection, {seconds} s left'**
  String callEmergencyWaiting(String seconds);

  /// Product key softphone.end.answered_elsewhere
  ///
  /// In en, this message translates to:
  /// **'Answered on another device.'**
  String get callEndAnsweredElsewhere;

  /// Product key softphone.end.busy
  ///
  /// In en, this message translates to:
  /// **'The line was busy.'**
  String get callEndBusy;

  /// Product key softphone.end.declined
  ///
  /// In en, this message translates to:
  /// **'The call was declined.'**
  String get callEndDeclined;

  /// Product key softphone.end.failed
  ///
  /// In en, this message translates to:
  /// **'The call failed.'**
  String get callEndFailed;

  /// Product key softphone.end.local
  ///
  /// In en, this message translates to:
  /// **'You ended the call.'**
  String get callEndLocal;

  /// Product key softphone.end.microphone
  ///
  /// In en, this message translates to:
  /// **'The call needs a microphone.'**
  String get callEndMicrophone;

  /// Product key softphone.end.moved
  ///
  /// In en, this message translates to:
  /// **'Moved to another device'**
  String get callEndMoved;

  /// Product key softphone.end.network
  ///
  /// In en, this message translates to:
  /// **'The connection was lost.'**
  String get callEndNetwork;

  /// Product key softphone.end.no_answer
  ///
  /// In en, this message translates to:
  /// **'Nobody answered.'**
  String get callEndNoAnswer;

  /// Product key softphone.end.not_found
  ///
  /// In en, this message translates to:
  /// **'This number does not exist.'**
  String get callEndNotFound;

  /// Product key softphone.end.remote
  ///
  /// In en, this message translates to:
  /// **'The other side hung up.'**
  String get callEndRemote;

  /// Product key softphone.end.transferred
  ///
  /// In en, this message translates to:
  /// **'The call was transferred.'**
  String get callEndTransferred;

  /// Product key softphone.end.unavailable
  ///
  /// In en, this message translates to:
  /// **'Nobody could be reached.'**
  String get callEndUnavailable;

  /// Product key softphone.error.device_limit
  ///
  /// In en, this message translates to:
  /// **'You already use as many devices as you may. Remove one under Your devices in the settings.'**
  String get callErrorDeviceLimit;

  /// Product key softphone.error.network
  ///
  /// In en, this message translates to:
  /// **'The server cannot be reached.'**
  String get callErrorNetwork;

  /// Product key softphone.error.no_extension
  ///
  /// In en, this message translates to:
  /// **'Your account has no extension yet. Ask an administrator for one.'**
  String get callErrorNoExtension;

  /// Product key softphone.error.registration_refused
  ///
  /// In en, this message translates to:
  /// **'The phone system refused the sign-in.'**
  String get callErrorRegistrationRefused;

  /// Product key softphone.error.signed_out
  ///
  /// In en, this message translates to:
  /// **'You were signed out. Sign in again to take calls.'**
  String get callErrorSignedOut;

  /// Product key caller.call.fax_in
  ///
  /// In en, this message translates to:
  /// **'Incoming fax, {box}'**
  String callFaxIn(String box);

  /// Product key caller.call.fax_out
  ///
  /// In en, this message translates to:
  /// **'Outgoing fax, {box}'**
  String callFaxOut(String box);

  /// Product key caller.call.fax_page
  ///
  /// In en, this message translates to:
  /// **'Page {page}'**
  String callFaxPage(String page);

  /// Product key caller.call.fax_taken
  ///
  /// In en, this message translates to:
  /// **'The fax goes to your fax box.'**
  String get callFaxTaken;

  /// Product key mobile.call.find_colleague
  ///
  /// In en, this message translates to:
  /// **'Find a colleague'**
  String get callFindColleague;

  /// Product key mobile.call.hand_over
  ///
  /// In en, this message translates to:
  /// **'Hand over'**
  String get callHandOver;

  /// Product key mobile.call.hand_over_to
  ///
  /// In en, this message translates to:
  /// **'Hand {name} over to {target}'**
  String callHandOverTo(String name, String target);

  /// Product key mobile.call.hang_up
  ///
  /// In en, this message translates to:
  /// **'Hang up'**
  String get callHangUp;

  /// Product key mobile.call.hangup_dropped
  ///
  /// In en, this message translates to:
  /// **'Hung up here, but the hang-up didn\'t reach the server: the other side may still be connected.'**
  String get callHangupDropped;

  /// Product key mobile.call.hangup_not_sent
  ///
  /// In en, this message translates to:
  /// **'Hung up here, but the other side may still be connected. The hang-up goes out as soon as the server is back.'**
  String get callHangupNotSent;

  /// Product key mobile.call.hangup_sent
  ///
  /// In en, this message translates to:
  /// **'The hang-up reached the server.'**
  String get callHangupSent;

  /// Product key mobile.call.here_now
  ///
  /// In en, this message translates to:
  /// **'This call is here now'**
  String get callHereNow;

  /// Product key mobile.call.hold_answer
  ///
  /// In en, this message translates to:
  /// **'Hold and answer'**
  String get callHoldAnswer;

  /// Product key mobile.call.incoming_from
  ///
  /// In en, this message translates to:
  /// **'Incoming call from {name}'**
  String callIncomingFrom(String name);

  /// Product key mobile.call.incoming_on
  ///
  /// In en, this message translates to:
  /// **'Incoming on {line}'**
  String callIncomingOn(String line);

  /// Product key mobile.call.join
  ///
  /// In en, this message translates to:
  /// **'Join'**
  String get callJoin;

  /// Product key mobile.call.key_off_on_hold
  ///
  /// In en, this message translates to:
  /// **'Works once you resume the call'**
  String get callKeyOffOnHold;

  /// Product key mobile.call.key_off_reconnecting
  ///
  /// In en, this message translates to:
  /// **'Works again once the call is back'**
  String get callKeyOffReconnecting;

  /// Product key mobile.call.key_off_two_calls
  ///
  /// In en, this message translates to:
  /// **'Works with one call: join or end the other first'**
  String get callKeyOffTwoCalls;

  /// Product key mobile.call.key_off_until_answered
  ///
  /// In en, this message translates to:
  /// **'Works once the call is answered'**
  String get callKeyOffUntilAnswered;

  /// Product key mobile.call.key_unconfirmed
  ///
  /// In en, this message translates to:
  /// **'Your keypad entry may not have gone through.'**
  String get callKeyUnconfirmed;

  /// Product key mobile.call.mic_changed
  ///
  /// In en, this message translates to:
  /// **'Microphone changed to {name}'**
  String callMicChanged(String name);

  /// Product key mobile.call.mic_changed_unnamed
  ///
  /// In en, this message translates to:
  /// **'Microphone changed to the computer\'s default'**
  String get callMicChangedUnnamed;

  /// Product key mobile.call.mic_missing
  ///
  /// In en, this message translates to:
  /// **'Your microphone is off: the other side can\'t hear you.'**
  String get callMicMissing;

  /// Product key mobile.call.mic_open
  ///
  /// In en, this message translates to:
  /// **'Open phone settings'**
  String get callMicOpen;

  /// Product key mobile.call.mic_text
  ///
  /// In en, this message translates to:
  /// **'NeoPBX needs the microphone to make and take calls. Turn on Microphone for NeoPBX in the phone’s settings, then come back.'**
  String get callMicText;

  /// Product key mobile.call.mic_title
  ///
  /// In en, this message translates to:
  /// **'Allow the microphone'**
  String get callMicTitle;

  /// Product key mobile.call.mic_turn_on
  ///
  /// In en, this message translates to:
  /// **'Turn on microphone'**
  String get callMicTurnOn;

  /// Product key mobile.call.move
  ///
  /// In en, this message translates to:
  /// **'Move this call'**
  String get callMove;

  /// Product key mobile.call.move_back
  ///
  /// In en, this message translates to:
  /// **'Move back to this phone'**
  String get callMoveBack;

  /// Product key mobile.call.move_call
  ///
  /// In en, this message translates to:
  /// **'Move call'**
  String get callMoveCall;

  /// Product key webcaller.move.done
  ///
  /// In en, this message translates to:
  /// **'The call moved to {device}.'**
  String callMoveDone(String device);

  /// Product key webcaller.move.failed
  ///
  /// In en, this message translates to:
  /// **'The call could not move. It stays here.'**
  String get callMoveFailed;

  /// Product key webcaller.move.failed_busy
  ///
  /// In en, this message translates to:
  /// **'{device} is busy. The call stays here.'**
  String callMoveFailedBusy(String device);

  /// Product key webcaller.move.failed_declined
  ///
  /// In en, this message translates to:
  /// **'{device} declined. The call stays here.'**
  String callMoveFailedDeclined(String device);

  /// Product key webcaller.move.failed_no_answer
  ///
  /// In en, this message translates to:
  /// **'{device} did not answer. The call stays here.'**
  String callMoveFailedNoAnswer(String device);

  /// Product key webcaller.move.failed_not_confirmed
  ///
  /// In en, this message translates to:
  /// **'Nobody pressed 1 on {device}. The call stays here.'**
  String callMoveFailedNotConfirmed(String device);

  /// Product key webcaller.move.failed_unavailable
  ///
  /// In en, this message translates to:
  /// **'{device} cannot be reached. The call stays here.'**
  String callMoveFailedUnavailable(String device);

  /// Product key webcaller.move.mobile
  ///
  /// In en, this message translates to:
  /// **'My mobile'**
  String get callMoveMobile;

  /// Product key webcaller.move.none
  ///
  /// In en, this message translates to:
  /// **'None of your other devices is connected.'**
  String get callMoveNone;

  /// Product key webcaller.move.ringing
  ///
  /// In en, this message translates to:
  /// **'Ringing on {device}…'**
  String callMoveRinging(String device);

  /// Product key mobile.call.noise
  ///
  /// In en, this message translates to:
  /// **'Noise suppression'**
  String get callNoise;

  /// Product key mobile.call.now_on
  ///
  /// In en, this message translates to:
  /// **'Now on {device}'**
  String callNowOn(String device);

  /// Product key mobile.call.on_hold
  ///
  /// In en, this message translates to:
  /// **'On hold {time}'**
  String callOnHold(String time);

  /// Product key mobile.call.perm_allow
  ///
  /// In en, this message translates to:
  /// **'Allow'**
  String get callPermAllow;

  /// Product key mobile.call.perm_bluetooth_reason
  ///
  /// In en, this message translates to:
  /// **'NeoPBX needs Bluetooth access to route calls to your headset.'**
  String get callPermBluetoothReason;

  /// Product key mobile.call.perm_mic_reason
  ///
  /// In en, this message translates to:
  /// **'NeoPBX needs the microphone so the other person can hear you.'**
  String get callPermMicReason;

  /// Product key mobile.call.perm_notifications_reason
  ///
  /// In en, this message translates to:
  /// **'NeoPBX needs notifications so you see incoming calls when the screen is locked.'**
  String get callPermNotificationsReason;

  /// Product key softphone.quality.fair
  ///
  /// In en, this message translates to:
  /// **'Fair connection'**
  String get callQualityFair;

  /// Product key softphone.quality.line
  ///
  /// In en, this message translates to:
  /// **'{level}: {reason}'**
  String callQualityLine(String level, String reason);

  /// Product key softphone.quality.poor
  ///
  /// In en, this message translates to:
  /// **'Poor connection'**
  String get callQualityPoor;

  /// Product key softphone.quality_reason.jitter
  ///
  /// In en, this message translates to:
  /// **'uneven delay (jitter)'**
  String get callQualityReasonJitter;

  /// Product key softphone.quality_reason.latency
  ///
  /// In en, this message translates to:
  /// **'long delay'**
  String get callQualityReasonLatency;

  /// Product key softphone.quality_reason.no_audio
  ///
  /// In en, this message translates to:
  /// **'no audio arrives'**
  String get callQualityReasonNoAudio;

  /// Product key softphone.quality_reason.packet_loss
  ///
  /// In en, this message translates to:
  /// **'high packet loss'**
  String get callQualityReasonPacketLoss;

  /// Product key mobile.call.reconnecting
  ///
  /// In en, this message translates to:
  /// **'Reconnecting, {seconds} s'**
  String callReconnecting(String seconds);

  /// Product key mobile.call.reply
  ///
  /// In en, this message translates to:
  /// **'Reply with a message'**
  String get callReply;

  /// Product key mobile.call.reply_busy
  ///
  /// In en, this message translates to:
  /// **'I’m on another call. Please leave a message.'**
  String get callReplyBusy;

  /// Product key mobile.call.reply_chat
  ///
  /// In en, this message translates to:
  /// **'Can you send me a chat message?'**
  String get callReplyChat;

  /// Product key mobile.call.reply_later
  ///
  /// In en, this message translates to:
  /// **'I’ll call you back in a few minutes.'**
  String get callReplyLater;

  /// Product key mobile.call.reply_own
  ///
  /// In en, this message translates to:
  /// **'Or write your own'**
  String get callReplyOwn;

  /// Product key mobile.call.reply_send
  ///
  /// In en, this message translates to:
  /// **'Send and decline'**
  String get callReplySend;

  /// Product key mobile.call.reply_title
  ///
  /// In en, this message translates to:
  /// **'Reply to {name}'**
  String callReplyTitle(String name);

  /// Product key mobile.call.resume
  ///
  /// In en, this message translates to:
  /// **'Resume'**
  String get callResume;

  /// Product key mobile.call.route_car
  ///
  /// In en, this message translates to:
  /// **'Car audio'**
  String get callRouteCar;

  /// Product key mobile.call.route_wired
  ///
  /// In en, this message translates to:
  /// **'Wired headset'**
  String get callRouteWired;

  /// Product key mobile.call.second_call
  ///
  /// In en, this message translates to:
  /// **'Second call'**
  String get callSecondCall;

  /// Product key mobile.call.send_now
  ///
  /// In en, this message translates to:
  /// **'Send now'**
  String get callSendNow;

  /// Product key mobile.call.send_voicemail
  ///
  /// In en, this message translates to:
  /// **'Send to voicemail'**
  String get callSendVoicemail;

  /// Product key softphone.call.connecting
  ///
  /// In en, this message translates to:
  /// **'Connecting'**
  String get callStateConnecting;

  /// Product key softphone.call.dialing
  ///
  /// In en, this message translates to:
  /// **'Calling'**
  String get callStateDialing;

  /// Product key softphone.call.remote_held
  ///
  /// In en, this message translates to:
  /// **'Held by the other side'**
  String get callStateRemoteHeld;

  /// Product key softphone.call.ringing_out
  ///
  /// In en, this message translates to:
  /// **'Ringing'**
  String get callStateRingingOut;

  /// Product key mobile.call.swap
  ///
  /// In en, this message translates to:
  /// **'Swap'**
  String get callSwap;

  /// Product key mobile.call.system_in_call
  ///
  /// In en, this message translates to:
  /// **'In a call'**
  String get callSystemInCall;

  /// Product key mobile.call.system_incoming
  ///
  /// In en, this message translates to:
  /// **'Incoming call'**
  String get callSystemIncoming;

  /// Product key mobile.call.system_incoming_video
  ///
  /// In en, this message translates to:
  /// **'Incoming video call'**
  String get callSystemIncomingVideo;

  /// Product key mobile.call.system_muted
  ///
  /// In en, this message translates to:
  /// **'Muted'**
  String get callSystemMuted;

  /// Product key mobile.call.system_on_hold
  ///
  /// In en, this message translates to:
  /// **'On hold'**
  String get callSystemOnHold;

  /// Product key mobile.call.system_on_hold_muted
  ///
  /// In en, this message translates to:
  /// **'On hold, muted'**
  String get callSystemOnHoldMuted;

  /// Product key caller.call.take_fax
  ///
  /// In en, this message translates to:
  /// **'Take as fax'**
  String get callTakeFax;

  /// Product key mobile.call.tones_sent
  ///
  /// In en, this message translates to:
  /// **'Tones sent'**
  String get callTonesSent;

  /// Product key mobile.call.transfer
  ///
  /// In en, this message translates to:
  /// **'Transfer'**
  String get callTransfer;

  /// Product key caller.transfer.done
  ///
  /// In en, this message translates to:
  /// **'{name} is now with {target}'**
  String callTransferDone(String name, String target);

  /// Product key caller.transfer.sent
  ///
  /// In en, this message translates to:
  /// **'Sending {name} to {target}'**
  String callTransferSent(String name, String target);

  /// Product key mobile.call.transfer_title
  ///
  /// In en, this message translates to:
  /// **'Transfer {name}'**
  String callTransferTitle(String name);

  /// Product key mobile.call.video
  ///
  /// In en, this message translates to:
  /// **'Video'**
  String get callVideo;

  /// Product key mobile.call.weak
  ///
  /// In en, this message translates to:
  /// **'Weak connection'**
  String get callWeak;

  /// Product key caller.call.weak_delay
  ///
  /// In en, this message translates to:
  /// **'Weak connection: your voice arrives late'**
  String get callWeakDelay;

  /// Product key mobile.call.weak_note
  ///
  /// In en, this message translates to:
  /// **'Weak connection: your network is losing audio'**
  String get callWeakNote;

  /// Product key mobile.call.with
  ///
  /// In en, this message translates to:
  /// **'Call with {name}'**
  String callWith(String name);

  /// Product key common.cancel
  ///
  /// In en, this message translates to:
  /// **'Cancel'**
  String get cancel;

  /// Product key mobile.car.add_person
  ///
  /// In en, this message translates to:
  /// **'Add someone'**
  String get carAddPerson;

  /// Product key mobile.car.add_to
  ///
  /// In en, this message translates to:
  /// **'Add to the call'**
  String get carAddTo;

  /// Product key mobile.car.answer
  ///
  /// In en, this message translates to:
  /// **'Answer'**
  String get carAnswer;

  /// Product key mobile.car.app_name
  ///
  /// In en, this message translates to:
  /// **'NeoPBX'**
  String get carAppName;

  /// Product key mobile.car.available
  ///
  /// In en, this message translates to:
  /// **'Free'**
  String get carAvailable;

  /// Product key mobile.car.away
  ///
  /// In en, this message translates to:
  /// **'Away'**
  String get carAway;

  /// Product key mobile.car.call
  ///
  /// In en, this message translates to:
  /// **'Call'**
  String get carCall;

  /// Product key mobile.car.call_back
  ///
  /// In en, this message translates to:
  /// **'Call back'**
  String get carCallBack;

  /// Product key mobile.car.called_line
  ///
  /// In en, this message translates to:
  /// **'Called {line}'**
  String carCalledLine(String line);

  /// Product key mobile.car.calling
  ///
  /// In en, this message translates to:
  /// **'Calling'**
  String get carCalling;

  /// Product key mobile.car.contacts
  ///
  /// In en, this message translates to:
  /// **'Contacts'**
  String get carContacts;

  /// Product key mobile.car.decline
  ///
  /// In en, this message translates to:
  /// **'Decline'**
  String get carDecline;

  /// Product key mobile.car.delete
  ///
  /// In en, this message translates to:
  /// **'Delete'**
  String get carDelete;

  /// Product key mobile.car.discord_channels
  ///
  /// In en, this message translates to:
  /// **'Discord channels'**
  String get carDiscordChannels;

  /// Product key mobile.car.do_not_disturb
  ///
  /// In en, this message translates to:
  /// **'Do not disturb'**
  String get carDoNotDisturb;

  /// Product key mobile.car.empty_room
  ///
  /// In en, this message translates to:
  /// **'Nobody in the room'**
  String get carEmptyRoom;

  /// Product key mobile.car.favourites
  ///
  /// In en, this message translates to:
  /// **'Favourites'**
  String get carFavourites;

  /// Product key mobile.car.hang_up
  ///
  /// In en, this message translates to:
  /// **'Hang up'**
  String get carHangUp;

  /// Product key mobile.car.held_call
  ///
  /// In en, this message translates to:
  /// **'{name}, on hold'**
  String carHeldCall(String name);

  /// Product key mobile.car.hold
  ///
  /// In en, this message translates to:
  /// **'Hold'**
  String get carHold;

  /// Product key mobile.car.in_use
  ///
  /// In en, this message translates to:
  /// **'In use'**
  String get carInUse;

  /// Product key mobile.car.incoming
  ///
  /// In en, this message translates to:
  /// **'Incoming'**
  String get carIncoming;

  /// Product key mobile.car.incoming_call
  ///
  /// In en, this message translates to:
  /// **'Incoming call'**
  String get carIncomingCall;

  /// Product key mobile.car.locked_text
  ///
  /// In en, this message translates to:
  /// **'Unlock NeoPBX when you are parked.'**
  String get carLockedText;

  /// Product key mobile.car.locked_title
  ///
  /// In en, this message translates to:
  /// **'NeoPBX is locked'**
  String get carLockedTitle;

  /// Product key mobile.car.logged_in
  ///
  /// In en, this message translates to:
  /// **'Logged in'**
  String get carLoggedIn;

  /// Product key mobile.car.logged_out
  ///
  /// In en, this message translates to:
  /// **'Logged out'**
  String get carLoggedOut;

  /// Product key mobile.car.mark_heard
  ///
  /// In en, this message translates to:
  /// **'Mark as heard'**
  String get carMarkHeard;

  /// Product key mobile.car.mark_new
  ///
  /// In en, this message translates to:
  /// **'Mark as new'**
  String get carMarkNew;

  /// Product key mobile.car.meeting_locked
  ///
  /// In en, this message translates to:
  /// **'Locked'**
  String get carMeetingLocked;

  /// Product key mobile.car.meetings
  ///
  /// In en, this message translates to:
  /// **'Meetings and rooms'**
  String get carMeetings;

  /// Product key mobile.car.microphone_text
  ///
  /// In en, this message translates to:
  /// **'NeoPBX may not use the microphone. Allow it in the settings when you are parked.'**
  String get carMicrophoneText;

  /// Product key mobile.car.missed
  ///
  /// In en, this message translates to:
  /// **'Missed'**
  String get carMissed;

  /// Product key mobile.car.more
  ///
  /// In en, this message translates to:
  /// **'More'**
  String get carMore;

  /// Product key mobile.car.mute
  ///
  /// In en, this message translates to:
  /// **'Mute'**
  String get carMute;

  /// Product key mobile.car.muted
  ///
  /// In en, this message translates to:
  /// **'Muted'**
  String get carMuted;

  /// Product key mobile.car.needs_pin
  ///
  /// In en, this message translates to:
  /// **'Needs a PIN'**
  String get carNeedsPin;

  /// Product key mobile.car.new_message
  ///
  /// In en, this message translates to:
  /// **'New'**
  String get carNewMessage;

  /// Product key mobile.car.no_calls
  ///
  /// In en, this message translates to:
  /// **'No calls yet'**
  String get carNoCalls;

  /// Product key mobile.car.no_colleagues
  ///
  /// In en, this message translates to:
  /// **'No colleagues'**
  String get carNoColleagues;

  /// Product key mobile.car.no_contacts
  ///
  /// In en, this message translates to:
  /// **'No contacts'**
  String get carNoContacts;

  /// Product key mobile.car.no_favourites
  ///
  /// In en, this message translates to:
  /// **'No favourites yet'**
  String get carNoFavourites;

  /// Product key mobile.car.no_meetings
  ///
  /// In en, this message translates to:
  /// **'No meetings today'**
  String get carNoMeetings;

  /// Product key mobile.car.no_number
  ///
  /// In en, this message translates to:
  /// **'No number'**
  String get carNoNumber;

  /// Product key mobile.car.no_phone_online
  ///
  /// In en, this message translates to:
  /// **'No phone online'**
  String get carNoPhoneOnline;

  /// Product key mobile.car.no_queues
  ///
  /// In en, this message translates to:
  /// **'You are in no queue'**
  String get carNoQueues;

  /// Product key mobile.car.no_voicemail
  ///
  /// In en, this message translates to:
  /// **'No voicemail'**
  String get carNoVoicemail;

  /// Product key mobile.car.not_by_phone
  ///
  /// In en, this message translates to:
  /// **'Not by phone'**
  String get carNotByPhone;

  /// Product key mobile.car.offline
  ///
  /// In en, this message translates to:
  /// **'Offline'**
  String get carOffline;

  /// Product key mobile.car.offline_text
  ///
  /// In en, this message translates to:
  /// **'No network. NeoPBX connects again by itself.'**
  String get carOfflineText;

  /// Product key mobile.car.on_call
  ///
  /// In en, this message translates to:
  /// **'On a call'**
  String get carOnCall;

  /// Product key mobile.car.on_hold
  ///
  /// In en, this message translates to:
  /// **'On hold'**
  String get carOnHold;

  /// Product key mobile.car.other_calls
  ///
  /// In en, this message translates to:
  /// **'Other calls'**
  String get carOtherCalls;

  /// Product key mobile.car.outgoing
  ///
  /// In en, this message translates to:
  /// **'Outgoing'**
  String get carOutgoing;

  /// Product key mobile.car.people_in_room
  ///
  /// In en, this message translates to:
  /// **'{count} in the room'**
  String carPeopleInRoom(String count);

  /// Product key mobile.car.phone_system
  ///
  /// In en, this message translates to:
  /// **'Phone system'**
  String get carPhoneSystem;

  /// Product key mobile.car.play
  ///
  /// In en, this message translates to:
  /// **'Play'**
  String get carPlay;

  /// Product key mobile.car.queues
  ///
  /// In en, this message translates to:
  /// **'Queues'**
  String get carQueues;

  /// Product key mobile.car.recent
  ///
  /// In en, this message translates to:
  /// **'Recent'**
  String get carRecent;

  /// Product key mobile.car.reconnecting
  ///
  /// In en, this message translates to:
  /// **'Reconnecting'**
  String get carReconnecting;

  /// Product key mobile.car.resume
  ///
  /// In en, this message translates to:
  /// **'Resume'**
  String get carResume;

  /// Product key mobile.car.ringing
  ///
  /// In en, this message translates to:
  /// **'Ringing'**
  String get carRinging;

  /// Product key mobile.car.rooms
  ///
  /// In en, this message translates to:
  /// **'Conference rooms'**
  String get carRooms;

  /// Product key mobile.car.running_now
  ///
  /// In en, this message translates to:
  /// **'Running now'**
  String get carRunningNow;

  /// Product key mobile.car.signed_out_text
  ///
  /// In en, this message translates to:
  /// **'Sign in to NeoPBX when you are parked.'**
  String get carSignedOutText;

  /// Product key mobile.car.signed_out_title
  ///
  /// In en, this message translates to:
  /// **'Not signed in'**
  String get carSignedOutTitle;

  /// Product key mobile.car.starts_at
  ///
  /// In en, this message translates to:
  /// **'Starts at {time}'**
  String carStartsAt(String time);

  /// Product key mobile.car.status
  ///
  /// In en, this message translates to:
  /// **'Status'**
  String get carStatus;

  /// Product key mobile.car.stop
  ///
  /// In en, this message translates to:
  /// **'Stop'**
  String get carStop;

  /// Product key mobile.car.swap
  ///
  /// In en, this message translates to:
  /// **'Swap'**
  String get carSwap;

  /// Product key mobile.car.talking
  ///
  /// In en, this message translates to:
  /// **'In a call'**
  String get carTalking;

  /// Product key mobile.car.team
  ///
  /// In en, this message translates to:
  /// **'Team'**
  String get carTeam;

  /// Product key mobile.car.today
  ///
  /// In en, this message translates to:
  /// **'Today'**
  String get carToday;

  /// Product key mobile.car.transfer
  ///
  /// In en, this message translates to:
  /// **'Transfer'**
  String get carTransfer;

  /// Product key mobile.car.transfer_to
  ///
  /// In en, this message translates to:
  /// **'Transfer to'**
  String get carTransferTo;

  /// Product key mobile.car.unmute
  ///
  /// In en, this message translates to:
  /// **'Unmute'**
  String get carUnmute;

  /// Product key mobile.car.unreachable_text
  ///
  /// In en, this message translates to:
  /// **'The phone system does not answer. NeoPBX tries again by itself.'**
  String get carUnreachableText;

  /// Product key mobile.car.voicemail
  ///
  /// In en, this message translates to:
  /// **'Voicemail'**
  String get carVoicemail;

  /// Product key mobile.car.waiting
  ///
  /// In en, this message translates to:
  /// **'{count} waiting'**
  String carWaiting(String count);

  /// Product key mobile.car.your_room
  ///
  /// In en, this message translates to:
  /// **'Your room'**
  String get carYourRoom;

  /// Product key chat.action_failed
  ///
  /// In en, this message translates to:
  /// **'That did not work. Try again.'**
  String get chatActionFailed;

  /// Product key chat.add_member
  ///
  /// In en, this message translates to:
  /// **'Add'**
  String get chatAddMember;

  /// Product key chat.add_people
  ///
  /// In en, this message translates to:
  /// **'Add people'**
  String get chatAddPeople;

  /// Product key chat.attach
  ///
  /// In en, this message translates to:
  /// **'Attach files'**
  String get chatAttach;

  /// Product key chat.attached_files
  ///
  /// In en, this message translates to:
  /// **'Attached files'**
  String get chatAttachedFiles;

  /// Product key chat.back_to_list
  ///
  /// In en, this message translates to:
  /// **'Back to the conversations'**
  String get chatBackToList;

  /// Product key mobile.chat.camera_off
  ///
  /// In en, this message translates to:
  /// **'The camera is off for NeoPBX. Turn on Camera for NeoPBX in the phone\'s settings, then try again.'**
  String get chatCameraOff;

  /// Product key mobile.chat.camera_unavailable
  ///
  /// In en, this message translates to:
  /// **'No camera is available on this device.'**
  String get chatCameraUnavailable;

  /// Product key chat.cancel_edit
  ///
  /// In en, this message translates to:
  /// **'Stop editing'**
  String get chatCancelEdit;

  /// Product key chat.cancel_reply
  ///
  /// In en, this message translates to:
  /// **'Stop replying'**
  String get chatCancelReply;

  /// Product key mobile.chat.choose_file
  ///
  /// In en, this message translates to:
  /// **'Choose a file'**
  String get chatChooseFile;

  /// Product key chat.choose_members
  ///
  /// In en, this message translates to:
  /// **'Choose the members'**
  String get chatChooseMembers;

  /// Product key chat.choose_person
  ///
  /// In en, this message translates to:
  /// **'Choose a person'**
  String get chatChoosePerson;

  /// Product key mobile.chat.choose_photo
  ///
  /// In en, this message translates to:
  /// **'Choose a photo'**
  String get chatChoosePhoto;

  /// Product key chat.close
  ///
  /// In en, this message translates to:
  /// **'Mark dealt with'**
  String get chatClose;

  /// Product key chat.close_text
  ///
  /// In en, this message translates to:
  /// **'It leaves the open lists. A new message of the person starts a new conversation.'**
  String get chatCloseText;

  /// Product key chat.close_title
  ///
  /// In en, this message translates to:
  /// **'Mark {title} dealt with?'**
  String chatCloseTitle(String title);

  /// Product key chat.closed_done
  ///
  /// In en, this message translates to:
  /// **'The conversation was marked dealt with.'**
  String get chatClosedDone;

  /// Product key chat.closed_notice
  ///
  /// In en, this message translates to:
  /// **'This conversation was dealt with. Open it again to answer.'**
  String get chatClosedNotice;

  /// Product key chat.contact_opted_out
  ///
  /// In en, this message translates to:
  /// **'Does not want messages (STOP)'**
  String get chatContactOptedOut;

  /// Product key chat.conversation_actions
  ///
  /// In en, this message translates to:
  /// **'Conversation actions'**
  String get chatConversationActions;

  /// Product key chat.conversations
  ///
  /// In en, this message translates to:
  /// **'Conversations'**
  String get chatConversations;

  /// Product key common.copied
  ///
  /// In en, this message translates to:
  /// **'Copied to clipboard'**
  String get chatCopied;

  /// Product key mobile.chat.copy
  ///
  /// In en, this message translates to:
  /// **'Copy'**
  String get chatCopy;

  /// Product key mobile.chat.day_today
  ///
  /// In en, this message translates to:
  /// **'Today'**
  String get chatDayToday;

  /// Product key mobile.chat.day_yesterday
  ///
  /// In en, this message translates to:
  /// **'Yesterday'**
  String get chatDayYesterday;

  /// Product key chat.decline
  ///
  /// In en, this message translates to:
  /// **'Decline'**
  String get chatDecline;

  /// Product key chat.delete
  ///
  /// In en, this message translates to:
  /// **'Delete'**
  String get chatDelete;

  /// Product key chat.delete_message
  ///
  /// In en, this message translates to:
  /// **'Delete message'**
  String get chatDeleteMessage;

  /// Product key chat.delete_message_text
  ///
  /// In en, this message translates to:
  /// **'Everyone in the conversation sees that a message was deleted. Its text and files are gone.'**
  String get chatDeleteMessageText;

  /// Product key chat.delete_message_title
  ///
  /// In en, this message translates to:
  /// **'Delete this message?'**
  String get chatDeleteMessageTitle;

  /// Product key chat.delete_text
  ///
  /// In en, this message translates to:
  /// **'Every message and file of the conversation is deleted for everyone.'**
  String get chatDeleteText;

  /// Product key chat.delete_title
  ///
  /// In en, this message translates to:
  /// **'Delete {title}?'**
  String chatDeleteTitle(String title);

  /// Product key chat.delivery.delivered
  ///
  /// In en, this message translates to:
  /// **'Delivered'**
  String get chatDeliveryDelivered;

  /// Product key chat.delivery.failed
  ///
  /// In en, this message translates to:
  /// **'Not delivered'**
  String get chatDeliveryFailed;

  /// Product key chat.delivery.queued
  ///
  /// In en, this message translates to:
  /// **'Waiting to go out'**
  String get chatDeliveryQueued;

  /// Product key chat.delivery.sent
  ///
  /// In en, this message translates to:
  /// **'Sent'**
  String get chatDeliverySent;

  /// Product key mobile.chat.department
  ///
  /// In en, this message translates to:
  /// **'Department'**
  String get chatDepartment;

  /// Product key chat.department_conversation
  ///
  /// In en, this message translates to:
  /// **'Everyone in the department'**
  String get chatDepartmentConversation;

  /// Product key mobile.chat.draft_prefix
  ///
  /// In en, this message translates to:
  /// **'Draft: {text}'**
  String chatDraftPrefix(String text);

  /// Product key chat.edit
  ///
  /// In en, this message translates to:
  /// **'Edit'**
  String get chatEdit;

  /// Product key chat.edited
  ///
  /// In en, this message translates to:
  /// **'changed'**
  String get chatEdited;

  /// Product key chat.editing
  ///
  /// In en, this message translates to:
  /// **'Editing your message'**
  String get chatEditing;

  /// Product key mobile.chat.empty_text
  ///
  /// In en, this message translates to:
  /// **'Chats with your colleagues and messages from outside show up here.'**
  String get chatEmptyText;

  /// Product key mobile.chat.empty_title
  ///
  /// In en, this message translates to:
  /// **'No conversations yet'**
  String get chatEmptyTitle;

  /// Product key mobile.chat.extension
  ///
  /// In en, this message translates to:
  /// **'Extension'**
  String get chatExtension;

  /// Product key mobile.chat.file_open_failed
  ///
  /// In en, this message translates to:
  /// **'The file could not be opened.'**
  String get chatFileOpenFailed;

  /// Product key mobile.chat.file_too_large
  ///
  /// In en, this message translates to:
  /// **'The file is larger than {max}.'**
  String chatFileTooLarge(String max);

  /// Product key mobile.chat.file_type_not_allowed
  ///
  /// In en, this message translates to:
  /// **'This file type is not allowed.'**
  String get chatFileTypeNotAllowed;

  /// Product key chat.files_count
  ///
  /// In en, this message translates to:
  /// **'Files: {count}'**
  String chatFilesCount(String count);

  /// Product key mobile.chat.files_limit
  ///
  /// In en, this message translates to:
  /// **'At most {max} files per message.'**
  String chatFilesLimit(String max);

  /// Product key mobile.chat.forbidden
  ///
  /// In en, this message translates to:
  /// **'You do not have permission for this.'**
  String get chatForbidden;

  /// Product key chat.group_title
  ///
  /// In en, this message translates to:
  /// **'Name of the group'**
  String get chatGroupTitle;

  /// Product key chat.leave
  ///
  /// In en, this message translates to:
  /// **'Leave'**
  String get chatLeave;

  /// Product key chat.leave_text
  ///
  /// In en, this message translates to:
  /// **'You no longer see the group and its messages.'**
  String get chatLeaveText;

  /// Product key chat.leave_title
  ///
  /// In en, this message translates to:
  /// **'Leave {title}?'**
  String chatLeaveTitle(String title);

  /// Product key mobile.chat.link_open_failed
  ///
  /// In en, this message translates to:
  /// **'The link could not be opened.'**
  String get chatLinkOpenFailed;

  /// Product key chat.load_failed
  ///
  /// In en, this message translates to:
  /// **'The chat could not be loaded.'**
  String get chatLoadFailed;

  /// Product key chat.load_older
  ///
  /// In en, this message translates to:
  /// **'Load older messages'**
  String get chatLoadOlder;

  /// Product key chat.loading_conversations
  ///
  /// In en, this message translates to:
  /// **'Loading conversations.'**
  String get chatLoadingConversations;

  /// Product key chat.loading_members
  ///
  /// In en, this message translates to:
  /// **'Loading members.'**
  String get chatLoadingMembers;

  /// Product key chat.loading_messages
  ///
  /// In en, this message translates to:
  /// **'Loading messages.'**
  String get chatLoadingMessages;

  /// Product key chat.loading_people
  ///
  /// In en, this message translates to:
  /// **'Loading people.'**
  String get chatLoadingPeople;

  /// Product key chat.lost
  ///
  /// In en, this message translates to:
  /// **'You no longer see the conversation {title}.'**
  String chatLost(String title);

  /// Product key chat.make_admin
  ///
  /// In en, this message translates to:
  /// **'Make admin'**
  String get chatMakeAdmin;

  /// Product key chat.make_member
  ///
  /// In en, this message translates to:
  /// **'Make member'**
  String get chatMakeMember;

  /// Product key chat.make_owner
  ///
  /// In en, this message translates to:
  /// **'Hand the group on'**
  String get chatMakeOwner;

  /// Product key chat.member_actions
  ///
  /// In en, this message translates to:
  /// **'Actions for {name}'**
  String chatMemberActions(String name);

  /// Product key chat.members
  ///
  /// In en, this message translates to:
  /// **'Members'**
  String get chatMembers;

  /// Product key chat.members_count
  ///
  /// In en, this message translates to:
  /// **'Members: {count}'**
  String chatMembersCount(String count);

  /// Product key chat.members_failed
  ///
  /// In en, this message translates to:
  /// **'The members could not be loaded.'**
  String get chatMembersFailed;

  /// Product key chat.members_title
  ///
  /// In en, this message translates to:
  /// **'Members of {title}'**
  String chatMembersTitle(String title);

  /// Product key chat.message_actions
  ///
  /// In en, this message translates to:
  /// **'Message actions'**
  String get chatMessageActions;

  /// Product key chat.message_deleted
  ///
  /// In en, this message translates to:
  /// **'This message was deleted.'**
  String get chatMessageDeleted;

  /// Product key chat.message_to
  ///
  /// In en, this message translates to:
  /// **'Message to {title}'**
  String chatMessageTo(String title);

  /// Product key chat.messages_label
  ///
  /// In en, this message translates to:
  /// **'Messages with {title}'**
  String chatMessagesLabel(String title);

  /// Product key mobile.chat.messages_matching
  ///
  /// In en, this message translates to:
  /// **'Messages'**
  String get chatMessagesMatching;

  /// Product key chat.mute
  ///
  /// In en, this message translates to:
  /// **'Mute'**
  String get chatMute;

  /// Product key chat.muted
  ///
  /// In en, this message translates to:
  /// **'Muted. You hear of it only when a message names you.'**
  String get chatMuted;

  /// Product key chat.new
  ///
  /// In en, this message translates to:
  /// **'New conversation'**
  String get chatNew;

  /// Product key chat.new_direct
  ///
  /// In en, this message translates to:
  /// **'One person'**
  String get chatNewDirect;

  /// Product key chat.new_group
  ///
  /// In en, this message translates to:
  /// **'A group'**
  String get chatNewGroup;

  /// Product key chat.new_kind
  ///
  /// In en, this message translates to:
  /// **'Conversation with'**
  String get chatNewKind;

  /// Product key chat.new_message
  ///
  /// In en, this message translates to:
  /// **'New message'**
  String get chatNewMessage;

  /// Product key chat.new_message_from
  ///
  /// In en, this message translates to:
  /// **'New message from {name}'**
  String chatNewMessageFrom(String name);

  /// Product key chat.new_sms
  ///
  /// In en, this message translates to:
  /// **'SMS'**
  String get chatNewSms;

  /// Product key chat.new_title
  ///
  /// In en, this message translates to:
  /// **'New conversation'**
  String get chatNewTitle;

  /// Product key chat.no_conversation
  ///
  /// In en, this message translates to:
  /// **'No conversation open'**
  String get chatNoConversation;

  /// Product key chat.no_conversations_filtered
  ///
  /// In en, this message translates to:
  /// **'No conversation matches.'**
  String get chatNoConversationsFiltered;

  /// Product key chat.no_members
  ///
  /// In en, this message translates to:
  /// **'No members.'**
  String get chatNoMembers;

  /// Product key chat.no_messages
  ///
  /// In en, this message translates to:
  /// **'No messages yet. Write the first one.'**
  String get chatNoMessages;

  /// Product key chat.no_people
  ///
  /// In en, this message translates to:
  /// **'There is nobody you can chat with yet.'**
  String get chatNoPeople;

  /// Product key chat.no_people_found
  ///
  /// In en, this message translates to:
  /// **'Nobody matches.'**
  String get chatNoPeopleFound;

  /// Product key errors.no_permission
  ///
  /// In en, this message translates to:
  /// **'You don\'t have permission to do this. Ask an administrator.'**
  String get chatNoPermission;

  /// Product key chat.no_sms_numbers
  ///
  /// In en, this message translates to:
  /// **'No number of yours takes SMS yet.'**
  String get chatNoSmsNumbers;

  /// Product key mobile.chat.notification_channel
  ///
  /// In en, this message translates to:
  /// **'Chat messages'**
  String get chatNotificationChannel;

  /// Product key fax.mark_read
  ///
  /// In en, this message translates to:
  /// **'Mark as read'**
  String get chatNotificationMarkRead;

  /// Product key mobile.chat.notification_reply
  ///
  /// In en, this message translates to:
  /// **'Reply'**
  String get chatNotificationReply;

  /// Product key mobile.chat.notification_reply_hint
  ///
  /// In en, this message translates to:
  /// **'Write a reply'**
  String get chatNotificationReplyHint;

  /// Product key chat.numbers_failed
  ///
  /// In en, this message translates to:
  /// **'The SMS numbers could not be loaded.'**
  String get chatNumbersFailed;

  /// Product key chat.offered_to
  ///
  /// In en, this message translates to:
  /// **'offered to {name}'**
  String chatOfferedTo(String name);

  /// Product key chat.offered_to_you
  ///
  /// In en, this message translates to:
  /// **'offered to you'**
  String get chatOfferedToYou;

  /// Product key chat.presence_offline
  ///
  /// In en, this message translates to:
  /// **'Offline'**
  String get chatOffline;

  /// Product key mobile.chat.offline_queued
  ///
  /// In en, this message translates to:
  /// **'Waiting for connection'**
  String get chatOfflineQueued;

  /// Product key chat.presence_online
  ///
  /// In en, this message translates to:
  /// **'Online'**
  String get chatOnline;

  /// Product key chat.open
  ///
  /// In en, this message translates to:
  /// **'Open'**
  String get chatOpen;

  /// Product key mobile.chat.open_file
  ///
  /// In en, this message translates to:
  /// **'Open file'**
  String get chatOpenFile;

  /// Product key chat.people_failed
  ///
  /// In en, this message translates to:
  /// **'The people could not be loaded.'**
  String get chatPeopleFailed;

  /// Product key mobile.chat.person_info
  ///
  /// In en, this message translates to:
  /// **'Details for {name}'**
  String chatPersonInfo(String name);

  /// Product key mobile.chat.photo_unsupported
  ///
  /// In en, this message translates to:
  /// **'Location data could not be removed from this photo. Save it as JPEG or PNG, or use {chooseFile}.'**
  String chatPhotoUnsupported(String chooseFile);

  /// Product key chat.pick
  ///
  /// In en, this message translates to:
  /// **'Pick a conversation from the list.'**
  String get chatPick;

  /// Product key chat.preview_by
  ///
  /// In en, this message translates to:
  /// **'{name}: {text}'**
  String chatPreviewBy(String name, String text);

  /// Product key chat.quick_replies
  ///
  /// In en, this message translates to:
  /// **'Quick replies'**
  String get chatQuickReplies;

  /// Product key chat.read_only_notice
  ///
  /// In en, this message translates to:
  /// **'Take the conversation to answer.'**
  String get chatReadOnlyNotice;

  /// Product key chat.remove_file
  ///
  /// In en, this message translates to:
  /// **'Remove {name}'**
  String chatRemoveFile(String name);

  /// Product key chat.remove_member
  ///
  /// In en, this message translates to:
  /// **'Remove'**
  String get chatRemoveMember;

  /// Product key chat.remove_member_text
  ///
  /// In en, this message translates to:
  /// **'They no longer see the group and its messages.'**
  String get chatRemoveMemberText;

  /// Product key chat.remove_member_title
  ///
  /// In en, this message translates to:
  /// **'Remove {name}?'**
  String chatRemoveMemberTitle(String name);

  /// Product key chat.rename
  ///
  /// In en, this message translates to:
  /// **'Rename'**
  String get chatRename;

  /// Product key chat.rename_title
  ///
  /// In en, this message translates to:
  /// **'Rename the group'**
  String get chatRenameTitle;

  /// Product key chat.reopen
  ///
  /// In en, this message translates to:
  /// **'Open again'**
  String get chatReopen;

  /// Product key chat.reply
  ///
  /// In en, this message translates to:
  /// **'Reply'**
  String get chatReply;

  /// Product key chat.replying_to
  ///
  /// In en, this message translates to:
  /// **'Replying to {name}'**
  String chatReplyingTo(String name);

  /// Product key mobile.chat.retry
  ///
  /// In en, this message translates to:
  /// **'Try again'**
  String get chatRetry;

  /// Product key chat.role_admin
  ///
  /// In en, this message translates to:
  /// **'Admin'**
  String get chatRoleAdmin;

  /// Product key chat.role_member
  ///
  /// In en, this message translates to:
  /// **'Member'**
  String get chatRoleMember;

  /// Product key chat.role_owner
  ///
  /// In en, this message translates to:
  /// **'Owner'**
  String get chatRoleOwner;

  /// Product key chat.save_edit
  ///
  /// In en, this message translates to:
  /// **'Save'**
  String get chatSaveEdit;

  /// Product key mobile.chat.save_file
  ///
  /// In en, this message translates to:
  /// **'Save file'**
  String get chatSaveFile;

  /// Product key chat.search_conversations
  ///
  /// In en, this message translates to:
  /// **'Search conversations'**
  String get chatSearchConversations;

  /// Product key chat.search_people
  ///
  /// In en, this message translates to:
  /// **'Search people'**
  String get chatSearchPeople;

  /// Product key chat.seen
  ///
  /// In en, this message translates to:
  /// **'Seen'**
  String get chatSeen;

  /// Product key chat.send
  ///
  /// In en, this message translates to:
  /// **'Send'**
  String get chatSend;

  /// Product key chat.send_failed
  ///
  /// In en, this message translates to:
  /// **'The message could not be sent.'**
  String get chatSendFailed;

  /// Product key chat.sending
  ///
  /// In en, this message translates to:
  /// **'Sending'**
  String get chatSending;

  /// Product key chat.show.all
  ///
  /// In en, this message translates to:
  /// **'All'**
  String get chatShowAll;

  /// Product key chat.show.closed
  ///
  /// In en, this message translates to:
  /// **'Closed'**
  String get chatShowClosed;

  /// Product key chat.show.external
  ///
  /// In en, this message translates to:
  /// **'Customers'**
  String get chatShowExternal;

  /// Product key chat.show_label
  ///
  /// In en, this message translates to:
  /// **'Show'**
  String get chatShowLabel;

  /// Product key chat.show.mine
  ///
  /// In en, this message translates to:
  /// **'Mine'**
  String get chatShowMine;

  /// Product key chat.show.team
  ///
  /// In en, this message translates to:
  /// **'Team'**
  String get chatShowTeam;

  /// Product key chat.show.waiting
  ///
  /// In en, this message translates to:
  /// **'Waiting'**
  String get chatShowWaiting;

  /// Product key mobile.chat.signed_out
  ///
  /// In en, this message translates to:
  /// **'Sign in again to read and send messages.'**
  String get chatSignedOut;

  /// Product key chat.sms_first_message
  ///
  /// In en, this message translates to:
  /// **'First message'**
  String get chatSmsFirstMessage;

  /// Product key chat.sms_from
  ///
  /// In en, this message translates to:
  /// **'Send from'**
  String get chatSmsFrom;

  /// Product key chat.sms_to
  ///
  /// In en, this message translates to:
  /// **'To number'**
  String get chatSmsTo;

  /// Product key chat.sms_to_hint
  ///
  /// In en, this message translates to:
  /// **'As you dial it, such as 030 23125821.'**
  String get chatSmsToHint;

  /// Product key chat.sms_via
  ///
  /// In en, this message translates to:
  /// **'SMS to {number}'**
  String chatSmsVia(String number);

  /// Product key chat.someone
  ///
  /// In en, this message translates to:
  /// **'Someone'**
  String get chatSomeone;

  /// Product key chat.start
  ///
  /// In en, this message translates to:
  /// **'Start'**
  String get chatStart;

  /// Product key chat.start_failed
  ///
  /// In en, this message translates to:
  /// **'The conversation could not be started.'**
  String get chatStartFailed;

  /// Product key chat.state.active
  ///
  /// In en, this message translates to:
  /// **'Taken'**
  String get chatStateActive;

  /// Product key chat.state.closed
  ///
  /// In en, this message translates to:
  /// **'Closed'**
  String get chatStateClosed;

  /// Product key chat.state.waiting
  ///
  /// In en, this message translates to:
  /// **'Waiting'**
  String get chatStateWaiting;

  /// Product key chat.system.closed
  ///
  /// In en, this message translates to:
  /// **'{name} marked the conversation dealt with.'**
  String chatSystemClosed(String name);

  /// Product key chat.system.closed_idle
  ///
  /// In en, this message translates to:
  /// **'Closed after {days} days without a message.'**
  String chatSystemClosedIdle(String days);

  /// Product key chat.system.contact_opted_in
  ///
  /// In en, this message translates to:
  /// **'{name} wants messages again.'**
  String chatSystemContactOptedIn(String name);

  /// Product key chat.system.contact_opted_out
  ///
  /// In en, this message translates to:
  /// **'{name} asked for no more messages.'**
  String chatSystemContactOptedOut(String name);

  /// Product key chat.system.group_created
  ///
  /// In en, this message translates to:
  /// **'{name} started the group {title}.'**
  String chatSystemGroupCreated(String name, String title);

  /// Product key chat.system.group_renamed
  ///
  /// In en, this message translates to:
  /// **'{name} renamed the group to {title}.'**
  String chatSystemGroupRenamed(String name, String title);

  /// Product key chat.system.member_added
  ///
  /// In en, this message translates to:
  /// **'{name} added {member}.'**
  String chatSystemMemberAdded(String member, String name);

  /// Product key chat.system.member_left
  ///
  /// In en, this message translates to:
  /// **'{name} left the group.'**
  String chatSystemMemberLeft(String name);

  /// Product key chat.system.member_removed
  ///
  /// In en, this message translates to:
  /// **'{name} removed {member}.'**
  String chatSystemMemberRemoved(String member, String name);

  /// Product key chat.system.member_role_admin
  ///
  /// In en, this message translates to:
  /// **'{name} made {member} an admin.'**
  String chatSystemMemberRoleAdmin(String member, String name);

  /// Product key chat.system.member_role_member
  ///
  /// In en, this message translates to:
  /// **'{name} made {member} a member.'**
  String chatSystemMemberRoleMember(String member, String name);

  /// Product key chat.system.member_role_owner
  ///
  /// In en, this message translates to:
  /// **'{name} handed the group to {member}.'**
  String chatSystemMemberRoleOwner(String member, String name);

  /// Product key chat.system.reopened
  ///
  /// In en, this message translates to:
  /// **'{name} opened the conversation again.'**
  String chatSystemReopened(String name);

  /// Product key chat.system.taken
  ///
  /// In en, this message translates to:
  /// **'{name} took the conversation.'**
  String chatSystemTaken(String name);

  /// Product key chat.system.transferred_to_destination
  ///
  /// In en, this message translates to:
  /// **'{name} sent the conversation back to {to}.'**
  String chatSystemTransferredToDestination(String name, String to);

  /// Product key chat.system.transferred_to_person
  ///
  /// In en, this message translates to:
  /// **'{name} handed the conversation to {to}.'**
  String chatSystemTransferredToPerson(String name, String to);

  /// Product key chat.system.visitor_ended
  ///
  /// In en, this message translates to:
  /// **'An agent ended the visitor\'s chat.'**
  String get chatSystemVisitorEnded;

  /// Product key chat.system.visitor_left
  ///
  /// In en, this message translates to:
  /// **'The visitor left the chat.'**
  String get chatSystemVisitorLeft;

  /// Product key chat.system.visitor_missed
  ///
  /// In en, this message translates to:
  /// **'Nobody answered in time. The visitor was asked to leave a message.'**
  String get chatSystemVisitorMissed;

  /// Product key chat.system.visitor_offline_message
  ///
  /// In en, this message translates to:
  /// **'The visitor left a message while nobody was available.'**
  String get chatSystemVisitorOfflineMessage;

  /// Product key mobile.chat.tab_unread
  ///
  /// In en, this message translates to:
  /// **'{label} ({count})'**
  String chatTabUnread(String count, String label);

  /// Product key chat.take
  ///
  /// In en, this message translates to:
  /// **'Take'**
  String get chatTake;

  /// Product key mobile.chat.take_photo
  ///
  /// In en, this message translates to:
  /// **'Take a photo'**
  String get chatTakePhoto;

  /// Product key chat.taken_by
  ///
  /// In en, this message translates to:
  /// **'with {name}'**
  String chatTakenBy(String name);

  /// Product key chat.team_archived
  ///
  /// In en, this message translates to:
  /// **'Archived to a backup target'**
  String get chatTeamArchived;

  /// Product key chat.too_long
  ///
  /// In en, this message translates to:
  /// **'The message is longer than {max} characters.'**
  String chatTooLong(String max);

  /// Product key chat.transcript_hint
  ///
  /// In en, this message translates to:
  /// **'Leave it empty to send no mail.'**
  String get chatTranscriptHint;

  /// Product key chat.transcript_to
  ///
  /// In en, this message translates to:
  /// **'Mail the transcript to'**
  String get chatTranscriptTo;

  /// Product key chat.transfer
  ///
  /// In en, this message translates to:
  /// **'Hand on'**
  String get chatTransfer;

  /// Product key chat.transfer_back
  ///
  /// In en, this message translates to:
  /// **'Back to {name}, where the first who answers takes it'**
  String chatTransferBack(String name);

  /// Product key chat.transfer_failed
  ///
  /// In en, this message translates to:
  /// **'The conversation could not be handed on.'**
  String get chatTransferFailed;

  /// Product key chat.transfer_title
  ///
  /// In en, this message translates to:
  /// **'Hand on {title}'**
  String chatTransferTitle(String title);

  /// Product key chat.typing_many
  ///
  /// In en, this message translates to:
  /// **'People typing: {count}'**
  String chatTypingMany(String count);

  /// Product key chat.typing_one
  ///
  /// In en, this message translates to:
  /// **'{name} is typing.'**
  String chatTypingOne(String name);

  /// Product key chat.unmute
  ///
  /// In en, this message translates to:
  /// **'Unmute'**
  String get chatUnmute;

  /// Product key chat.upload_failed
  ///
  /// In en, this message translates to:
  /// **'The file could not be uploaded.'**
  String get chatUploadFailed;

  /// Product key mobile.chat.uploading
  ///
  /// In en, this message translates to:
  /// **'Uploading, {percent}%'**
  String chatUploading(String percent);

  /// Product key mobile.chat.write_message
  ///
  /// In en, this message translates to:
  /// **'Write a message'**
  String get chatWriteMessage;

  /// Product key chat.you
  ///
  /// In en, this message translates to:
  /// **'You'**
  String get chatYou;

  /// Product key chat.you_named
  ///
  /// In en, this message translates to:
  /// **'{name} (you)'**
  String chatYouNamed(String name);

  /// Product key common.close
  ///
  /// In en, this message translates to:
  /// **'Close'**
  String get close;

  /// Product key mobile.common.back
  ///
  /// In en, this message translates to:
  /// **'Back'**
  String get commonBack;

  /// Product key mobile.common.continue
  ///
  /// In en, this message translates to:
  /// **'Continue'**
  String get commonContinue;

  /// Product key common.copied
  ///
  /// In en, this message translates to:
  /// **'Copied to clipboard'**
  String get commonCopied;

  /// Product key mobile.common.done
  ///
  /// In en, this message translates to:
  /// **'Done'**
  String get commonDone;

  /// Product key common.loading
  ///
  /// In en, this message translates to:
  /// **'Loading...'**
  String get commonLoading;

  /// Product key mobile.common.nobody_matches
  ///
  /// In en, this message translates to:
  /// **'Nobody matches.'**
  String get commonNobodyMatches;

  /// Product key common.none
  ///
  /// In en, this message translates to:
  /// **'None'**
  String get commonNone;

  /// Product key common.off
  ///
  /// In en, this message translates to:
  /// **'Off'**
  String get commonOff;

  /// Product key common.on
  ///
  /// In en, this message translates to:
  /// **'On'**
  String get commonOn;

  /// Product key common.read_only_page
  ///
  /// In en, this message translates to:
  /// **'You can view this page but not change it.'**
  String get commonReadOnlyPage;

  /// Product key common.refresh
  ///
  /// In en, this message translates to:
  /// **'Refresh'**
  String get commonRefresh;

  /// Product key errors.try_again
  ///
  /// In en, this message translates to:
  /// **'Try again'**
  String get commonRetry;

  /// Product key reports.period_today
  ///
  /// In en, this message translates to:
  /// **'Today'**
  String get commonToday;

  /// Product key reports.period_yesterday
  ///
  /// In en, this message translates to:
  /// **'Yesterday'**
  String get commonYesterday;

  /// Product key webcaller.contacts.kind_fax
  ///
  /// In en, this message translates to:
  /// **'Fax'**
  String get contactKindFax;

  /// Product key webcaller.contacts.kind_home
  ///
  /// In en, this message translates to:
  /// **'Home'**
  String get contactKindHome;

  /// Product key webcaller.contacts.kind_mobile
  ///
  /// In en, this message translates to:
  /// **'Mobile'**
  String get contactKindMobile;

  /// Product key webcaller.contacts.kind_other
  ///
  /// In en, this message translates to:
  /// **'Other'**
  String get contactKindOther;

  /// Product key webcaller.contacts.kind_work
  ///
  /// In en, this message translates to:
  /// **'Work'**
  String get contactKindWork;

  /// Product key webcaller.contacts.company
  ///
  /// In en, this message translates to:
  /// **'Company'**
  String get contactsCompany;

  /// Product key webcaller.contacts.email
  ///
  /// In en, this message translates to:
  /// **'Email'**
  String get contactsEmail;

  /// Product key mobile.contacts.empty_text
  ///
  /// In en, this message translates to:
  /// **'Contacts from your phone system\'s phonebook show up here.'**
  String get contactsEmptyText;

  /// Product key mobile.contacts.empty_title
  ///
  /// In en, this message translates to:
  /// **'No contacts yet'**
  String get contactsEmptyTitle;

  /// Product key webcaller.contacts.load_failed
  ///
  /// In en, this message translates to:
  /// **'The phonebook could not be loaded.'**
  String get contactsLoadFailed;

  /// Product key webcaller.contacts.more_than_shown
  ///
  /// In en, this message translates to:
  /// **'Showing the first {count}. Search to find the others.'**
  String contactsMoreThanShown(String count);

  /// Product key webcaller.contacts.no_match
  ///
  /// In en, this message translates to:
  /// **'Nothing matches the search.'**
  String get contactsNoMatch;

  /// Product key mobile.contacts.not_found
  ///
  /// In en, this message translates to:
  /// **'Contact not found'**
  String get contactsNotFound;

  /// Product key mobile.contacts.on_phone
  ///
  /// In en, this message translates to:
  /// **'On this phone'**
  String get contactsOnPhone;

  /// Product key mobile.contacts.permission_allow
  ///
  /// In en, this message translates to:
  /// **'Allow contacts'**
  String get contactsPermissionAllow;

  /// Product key mobile.contacts.permission_denied_text
  ///
  /// In en, this message translates to:
  /// **'Contacts access is turned off in your phone\'s settings. Contacts stay on this device and are never uploaded.'**
  String get contactsPermissionDeniedText;

  /// Product key mobile.contacts.permission_text
  ///
  /// In en, this message translates to:
  /// **'NeoPBX reads your phone\'s contacts only on this device and never uploads them.'**
  String get contactsPermissionText;

  /// Product key mobile.contacts.permission_title
  ///
  /// In en, this message translates to:
  /// **'Contacts on this phone'**
  String get contactsPermissionTitle;

  /// Product key webcaller.contacts.personal
  ///
  /// In en, this message translates to:
  /// **'Personal'**
  String get contactsPersonal;

  /// Product key mobile.contacts.phone_empty_text
  ///
  /// In en, this message translates to:
  /// **'Contacts with a phone number in your phone\'s address book show up here.'**
  String get contactsPhoneEmptyText;

  /// Product key mobile.contacts.phone_empty_title
  ///
  /// In en, this message translates to:
  /// **'No contacts on this phone'**
  String get contactsPhoneEmptyTitle;

  /// Product key caller.team.phonebook
  ///
  /// In en, this message translates to:
  /// **'Phonebook'**
  String get contactsPhonebook;

  /// Product key webcaller.contacts.search
  ///
  /// In en, this message translates to:
  /// **'Search contacts'**
  String get contactsSearch;

  /// Product key mobile.contacts.source_company
  ///
  /// In en, this message translates to:
  /// **'Company phonebook'**
  String get contactsSourceCompany;

  /// Product key mobile.contacts.source_personal
  ///
  /// In en, this message translates to:
  /// **'Personal phonebook'**
  String get contactsSourcePersonal;

  /// Product key officehours.day_friday
  ///
  /// In en, this message translates to:
  /// **'Friday'**
  String get dayFriday;

  /// Product key officehours.day_monday
  ///
  /// In en, this message translates to:
  /// **'Monday'**
  String get dayMonday;

  /// Product key officehours.day_saturday
  ///
  /// In en, this message translates to:
  /// **'Saturday'**
  String get daySaturday;

  /// Product key officehours.day_sunday
  ///
  /// In en, this message translates to:
  /// **'Sunday'**
  String get daySunday;

  /// Product key officehours.day_thursday
  ///
  /// In en, this message translates to:
  /// **'Thursday'**
  String get dayThursday;

  /// Product key officehours.day_tuesday
  ///
  /// In en, this message translates to:
  /// **'Tuesday'**
  String get dayTuesday;

  /// Product key officehours.day_wednesday
  ///
  /// In en, this message translates to:
  /// **'Wednesday'**
  String get dayWednesday;

  /// Product key webcaller.incoming.decline
  ///
  /// In en, this message translates to:
  /// **'Decline'**
  String get decline;

  /// Product key chat.delete
  ///
  /// In en, this message translates to:
  /// **'Delete'**
  String get deleteLabel;

  /// Product key mobile.desktop.app_lock_hint
  ///
  /// In en, this message translates to:
  /// **'Locks opening the app with Windows Hello, Touch ID or the computer\'s password. Incoming calls and notifications still appear.'**
  String get desktopAppLockHint;

  /// Product key mobile.desktop.app_lock_unavailable
  ///
  /// In en, this message translates to:
  /// **'Set up Windows Hello or Touch ID on this computer first.'**
  String get desktopAppLockUnavailable;

  /// Product key mobile.desktop.call_page_answered
  ///
  /// In en, this message translates to:
  /// **'When I answer'**
  String get desktopCallPageAnswered;

  /// Product key desktop.settings_call_page_hint
  ///
  /// In en, this message translates to:
  /// **'A web address with {number} where the caller\'s number goes, such as a search in your customer system. Leave it empty to open nothing.'**
  String desktopCallPageHint(String number);

  /// Product key desktop.settings_call_page_invalid
  ///
  /// In en, this message translates to:
  /// **'Type a web address that starts with https:// and holds {number} once.'**
  String desktopCallPageInvalid(String number);

  /// Product key mobile.desktop.call_page_ringing
  ///
  /// In en, this message translates to:
  /// **'When it rings'**
  String get desktopCallPageRinging;

  /// Product key desktop.settings_call_page_title
  ///
  /// In en, this message translates to:
  /// **'Page for incoming calls'**
  String get desktopCallPageTitle;

  /// Product key mobile.desktop.clear_search
  ///
  /// In en, this message translates to:
  /// **'Clear search'**
  String get desktopClearSearch;

  /// Product key mobile.desktop.close_to_tray
  ///
  /// In en, this message translates to:
  /// **'Keep running when closed'**
  String get desktopCloseToTray;

  /// Product key mobile.desktop.dock
  ///
  /// In en, this message translates to:
  /// **'Dock'**
  String get desktopDock;

  /// Product key mobile.desktop.dock_main_screen
  ///
  /// In en, this message translates to:
  /// **'Main screen'**
  String get desktopDockMainScreen;

  /// Product key mobile.desktop.dock_screen
  ///
  /// In en, this message translates to:
  /// **'Screen {number}'**
  String desktopDockScreen(String number);

  /// Product key mobile.desktop.dock_to_edge
  ///
  /// In en, this message translates to:
  /// **'Dock to the screen edge'**
  String get desktopDockToEdge;

  /// Product key mobile.desktop.dock_where
  ///
  /// In en, this message translates to:
  /// **'Where should NeoPBX dock?'**
  String get desktopDockWhere;

  /// Product key mobile.desktop.dock_where_text
  ///
  /// In en, this message translates to:
  /// **'Other monitors begin at both sides of this screen. Pick a screen and an edge.'**
  String get desktopDockWhereText;

  /// Product key mobile.desktop.enrol_account_note
  ///
  /// In en, this message translates to:
  /// **'Make sure you trust this phone system before continuing. It will sign this computer into the account that created the code.'**
  String get desktopEnrolAccountNote;

  /// Product key mobile.desktop.enrol_replace_note
  ///
  /// In en, this message translates to:
  /// **'This computer already has {account} on this phone system. Continuing replaces that sign-in.'**
  String desktopEnrolReplaceNote(String account);

  /// Product key mobile.desktop.fax_background_off
  ///
  /// In en, this message translates to:
  /// **'Printouts wait in the print queue until you open NeoPBX.'**
  String get desktopFaxBackgroundOff;

  /// Product key mobile.desktop.fax_background_switch
  ///
  /// In en, this message translates to:
  /// **'Open NeoPBX when something is printed'**
  String get desktopFaxBackgroundSwitch;

  /// Product key mobile.desktop.fax_not_saved
  ///
  /// In en, this message translates to:
  /// **'The printer settings could not be saved. Set up the printer again.'**
  String get desktopFaxNotSaved;

  /// Product key mobile.desktop.fax_popup_add
  ///
  /// In en, this message translates to:
  /// **'Add pages'**
  String get desktopFaxPopupAdd;

  /// Product key mobile.desktop.fax_popup_another
  ///
  /// In en, this message translates to:
  /// **'Another printout arrived'**
  String get desktopFaxPopupAnother;

  /// Product key mobile.desktop.fax_popup_cancelled
  ///
  /// In en, this message translates to:
  /// **'The print was cancelled.'**
  String get desktopFaxPopupCancelled;

  /// Product key mobile.desktop.fax_popup_more
  ///
  /// In en, this message translates to:
  /// **'More options'**
  String get desktopFaxPopupMore;

  /// Product key mobile.desktop.fax_popup_not_allowed
  ///
  /// In en, this message translates to:
  /// **'This account may not send faxes. Nothing was sent.'**
  String get desktopFaxPopupNotAllowed;

  /// Product key mobile.desktop.fax_popup_printout
  ///
  /// In en, this message translates to:
  /// **'Printout'**
  String get desktopFaxPopupPrintout;

  /// Product key mobile.desktop.fax_popup_receiving
  ///
  /// In en, this message translates to:
  /// **'Receiving the printout'**
  String get desktopFaxPopupReceiving;

  /// Product key mobile.desktop.fax_popup_waiting_server
  ///
  /// In en, this message translates to:
  /// **'Waiting for the phone system.'**
  String get desktopFaxPopupWaitingServer;

  /// Product key mobile.desktop.fax_preview_ready_off
  ///
  /// In en, this message translates to:
  /// **'Printouts take about a second longer to show.'**
  String get desktopFaxPreviewReadyOff;

  /// Product key mobile.desktop.fax_preview_ready_switch
  ///
  /// In en, this message translates to:
  /// **'Keep the fax preview ready'**
  String get desktopFaxPreviewReadySwitch;

  /// Product key mobile.desktop.fax_printouts_lost_one
  ///
  /// In en, this message translates to:
  /// **'A printout was lost when NeoPBX closed. Print it again.'**
  String get desktopFaxPrintoutsLostOne;

  /// Product key mobile.desktop.fax_printouts_lost_other
  ///
  /// In en, this message translates to:
  /// **'{count} printouts were lost when NeoPBX closed. Print them again.'**
  String desktopFaxPrintoutsLostOther(String count);

  /// Product key mobile.desktop.fax_printouts_waiting_one
  ///
  /// In en, this message translates to:
  /// **'1 printout waiting'**
  String get desktopFaxPrintoutsWaitingOne;

  /// Product key mobile.desktop.fax_printouts_waiting_other
  ///
  /// In en, this message translates to:
  /// **'{count} printouts waiting'**
  String desktopFaxPrintoutsWaitingOther(String count);

  /// Product key mobile.desktop.fax_quit_back
  ///
  /// In en, this message translates to:
  /// **'Go back'**
  String get desktopFaxQuitBack;

  /// Product key mobile.desktop.fax_quit_discard
  ///
  /// In en, this message translates to:
  /// **'Quit and discard'**
  String get desktopFaxQuitDiscard;

  /// Product key mobile.desktop.fax_quit_unknown
  ///
  /// In en, this message translates to:
  /// **'Printouts may be waiting. Go back to check the printer or quit and discard them.'**
  String get desktopFaxQuitUnknown;

  /// Product key mobile.desktop.fax_quit_waiting_one
  ///
  /// In en, this message translates to:
  /// **'1 printout is waiting and will be discarded.'**
  String get desktopFaxQuitWaitingOne;

  /// Product key mobile.desktop.fax_quit_waiting_other
  ///
  /// In en, this message translates to:
  /// **'{count} printouts are waiting and will be discarded.'**
  String desktopFaxQuitWaitingOther(String count);

  /// Product key mobile.desktop.fax_refused_foreign
  ///
  /// In en, this message translates to:
  /// **'A print from another account was removed. NeoPBX Fax takes prints from your account only.'**
  String get desktopFaxRefusedForeign;

  /// Product key mobile.desktop.fax_refused_full
  ///
  /// In en, this message translates to:
  /// **'The printout was not taken: too many pages are waiting. Send or cancel them first.'**
  String get desktopFaxRefusedFull;

  /// Product key mobile.desktop.fax_remove
  ///
  /// In en, this message translates to:
  /// **'Remove the printer'**
  String get desktopFaxRemove;

  /// Product key mobile.desktop.fax_settings_title
  ///
  /// In en, this message translates to:
  /// **'Fax printer'**
  String get desktopFaxSettingsTitle;

  /// Product key mobile.desktop.fax_setup
  ///
  /// In en, this message translates to:
  /// **'Set up the printer'**
  String get desktopFaxSetup;

  /// Product key mobile.desktop.fax_state_background_elevated
  ///
  /// In en, this message translates to:
  /// **'To print in the background, restart NeoPBX without administrator rights.'**
  String get desktopFaxStateBackgroundElevated;

  /// Product key mobile.desktop.fax_state_background_ready
  ///
  /// In en, this message translates to:
  /// **'{name} is ready.'**
  String desktopFaxStateBackgroundReady(String name);

  /// Product key mobile.desktop.fax_state_busy
  ///
  /// In en, this message translates to:
  /// **'Setting up the printer'**
  String get desktopFaxStateBusy;

  /// Product key mobile.desktop.fax_state_elsewhere
  ///
  /// In en, this message translates to:
  /// **'The fax printer is in use on {host}.'**
  String desktopFaxStateElsewhere(String host);

  /// Product key mobile.desktop.fax_state_move
  ///
  /// In en, this message translates to:
  /// **'{name} works as before. An administrator sets it up once more to finish an update.'**
  String desktopFaxStateMove(String name);

  /// Product key mobile.desktop.fax_state_name_taken
  ///
  /// In en, this message translates to:
  /// **'Another printer on this computer already has the fax printer\'s name. An administrator renames or removes it, then sets up the fax printer.'**
  String get desktopFaxStateNameTaken;

  /// Product key mobile.desktop.fax_state_needs_admin
  ///
  /// In en, this message translates to:
  /// **'Your account may not add printers. An administrator can allow it once.'**
  String get desktopFaxStateNeedsAdmin;

  /// Product key mobile.desktop.fax_state_no_spooler
  ///
  /// In en, this message translates to:
  /// **'This computer has no print system. Install CUPS to use the fax printer.'**
  String get desktopFaxStateNoSpooler;

  /// Product key mobile.desktop.fax_state_policy_off
  ///
  /// In en, this message translates to:
  /// **'Your administrator turned the fax printer off.'**
  String get desktopFaxStatePolicyOff;

  /// Product key mobile.desktop.fax_state_port_taken
  ///
  /// In en, this message translates to:
  /// **'Another program uses the fax printer\'s port. Set up the printer to move it to a free port.'**
  String get desktopFaxStatePortTaken;

  /// Product key mobile.desktop.fax_state_profile_mismatch
  ///
  /// In en, this message translates to:
  /// **'The fax printer cannot use the folder where NeoPBX keeps its data. Ask your administrator.'**
  String get desktopFaxStateProfileMismatch;

  /// Product key mobile.desktop.fax_state_ready
  ///
  /// In en, this message translates to:
  /// **'{name} is ready. Printouts wait in the print queue while NeoPBX is closed.'**
  String desktopFaxStateReady(String name);

  /// Product key mobile.desktop.fax_state_set_up_again
  ///
  /// In en, this message translates to:
  /// **'The fax printer needs setting up again by an administrator.'**
  String get desktopFaxStateSetUpAgain;

  /// Product key mobile.desktop.fax_state_signed_out
  ///
  /// In en, this message translates to:
  /// **'The printer appears once you are signed in to a phone system where you may send faxes.'**
  String get desktopFaxStateSignedOut;

  /// Product key mobile.desktop.fax_state_stuck
  ///
  /// In en, this message translates to:
  /// **'Your account cannot remove {name}. Ask an administrator to remove it in this computer’s printer settings.'**
  String desktopFaxStateStuck(String name);

  /// Product key mobile.desktop.fax_storage
  ///
  /// In en, this message translates to:
  /// **'The fax printer cannot access the keyring. Unlock it and try again.'**
  String get desktopFaxStorage;

  /// Product key mobile.desktop.fax_unavailable
  ///
  /// In en, this message translates to:
  /// **'The fax printer is unavailable. Check this computer’s printers and try again.'**
  String get desktopFaxUnavailable;

  /// Product key mobile.desktop.fax_unreadable
  ///
  /// In en, this message translates to:
  /// **'The printout could not be read. Print it again.'**
  String get desktopFaxUnreadable;

  /// Product key desktop.incoming_title
  ///
  /// In en, this message translates to:
  /// **'Incoming call'**
  String get desktopIncomingTitle;

  /// Product key mobile.desktop.keep_in_tray
  ///
  /// In en, this message translates to:
  /// **'Keep running in the tray when you close the window'**
  String get desktopKeepInTray;

  /// Product key mobile.desktop.key_alt
  ///
  /// In en, this message translates to:
  /// **'Alt'**
  String get desktopKeyAlt;

  /// Product key mobile.desktop.key_ctrl
  ///
  /// In en, this message translates to:
  /// **'Ctrl'**
  String get desktopKeyCtrl;

  /// Product key mobile.desktop.key_shift
  ///
  /// In en, this message translates to:
  /// **'Shift'**
  String get desktopKeyShift;

  /// Product key mobile.desktop.key_space
  ///
  /// In en, this message translates to:
  /// **'Space'**
  String get desktopKeySpace;

  /// Product key mobile.desktop.link_emergency
  ///
  /// In en, this message translates to:
  /// **'This is an emergency number. Check it before you call.'**
  String get desktopLinkEmergency;

  /// Product key mobile.desktop.link_from
  ///
  /// In en, this message translates to:
  /// **'From a {scheme} link'**
  String desktopLinkFrom(String scheme);

  /// Product key mobile.desktop.link_no_system
  ///
  /// In en, this message translates to:
  /// **'Add a phone system first, then open the link again.'**
  String get desktopLinkNoSystem;

  /// Product key mobile.desktop.link_prefill
  ///
  /// In en, this message translates to:
  /// **'Put in dial pad'**
  String get desktopLinkPrefill;

  /// Product key mobile.desktop.link_title
  ///
  /// In en, this message translates to:
  /// **'Call from phone link'**
  String get desktopLinkTitle;

  /// Product key mobile.desktop.log_not_private
  ///
  /// In en, this message translates to:
  /// **'NeoPBX writes no log because it can\'t make this folder private. Delete the folder, then restart NeoPBX.'**
  String get desktopLogNotPrivate;

  /// Product key mobile.desktop.log_not_written
  ///
  /// In en, this message translates to:
  /// **'NeoPBX writes no log because it can\'t write to this folder. Check the free disk space, then restart NeoPBX.'**
  String get desktopLogNotWritten;

  /// Product key mobile.desktop.mic_text
  ///
  /// In en, this message translates to:
  /// **'NeoPBX needs the microphone to make and take calls. Allow the microphone for NeoPBX in the computer\'s settings, then come back.'**
  String get desktopMicText;

  /// Product key mobile.desktop.move_back
  ///
  /// In en, this message translates to:
  /// **'Move back to this computer'**
  String get desktopMoveBack;

  /// Product key mobile.desktop.name_on_computer
  ///
  /// In en, this message translates to:
  /// **'Name on this computer'**
  String get desktopNameOnComputer;

  /// Product key mobile.desktop.notify_permission_off
  ///
  /// In en, this message translates to:
  /// **'Notifications are off in the computer\'s settings.'**
  String get desktopNotifyPermissionOff;

  /// Product key desktop.offline_title
  ///
  /// In en, this message translates to:
  /// **'The server cannot be reached'**
  String get desktopOfflineTitle;

  /// Product key mobile.desktop.open_links
  ///
  /// In en, this message translates to:
  /// **'Open phone links (tel:, callto: and sip:) with NeoPBX'**
  String get desktopOpenLinks;

  /// Product key mobile.desktop.open_log_folder
  ///
  /// In en, this message translates to:
  /// **'Open log folder'**
  String get desktopOpenLogFolder;

  /// Product key mobile.desktop.open_system_settings
  ///
  /// In en, this message translates to:
  /// **'Open system settings'**
  String get desktopOpenSystemSettings;

  /// Product key mobile.desktop.paper_failed
  ///
  /// In en, this message translates to:
  /// **'The printers of this computer cannot be read.'**
  String get desktopPaperFailed;

  /// Product key mobile.desktop.paper_refused
  ///
  /// In en, this message translates to:
  /// **'An administrator removed {printers}. Turn this off and on to offer them again.'**
  String desktopPaperRefused(String printers);

  /// Product key mobile.desktop.paper_switch
  ///
  /// In en, this message translates to:
  /// **'Print received faxes on this computer\'s printers'**
  String get desktopPaperSwitch;

  /// Product key mobile.desktop.passkey_none
  ///
  /// In en, this message translates to:
  /// **'No passkey for this phone system was found on this computer.'**
  String get desktopPasskeyNone;

  /// Product key mobile.desktop.phone_links
  ///
  /// In en, this message translates to:
  /// **'Open phone links with NeoPBX'**
  String get desktopPhoneLinks;

  /// Product key mobile.desktop.policy_closed
  ///
  /// In en, this message translates to:
  /// **'The policy on this computer can\'t be read: {reason}. The fax printer and the start at sign-in stay off until it can.'**
  String desktopPolicyClosed(String reason);

  /// Product key mobile.desktop.policy_last_known
  ///
  /// In en, this message translates to:
  /// **'The policy on this computer can\'t be read: {reason}. What it set last time still applies.'**
  String desktopPolicyLastKnown(String reason);

  /// Product key mobile.desktop.policy_note
  ///
  /// In en, this message translates to:
  /// **'Your administrator set some of these settings for this computer.'**
  String get desktopPolicyNote;

  /// Product key mobile.desktop.policy_reason_json
  ///
  /// In en, this message translates to:
  /// **'the file is not valid JSON'**
  String get desktopPolicyReasonJson;

  /// Product key mobile.desktop.policy_reason_link
  ///
  /// In en, this message translates to:
  /// **'the file is a link'**
  String get desktopPolicyReasonLink;

  /// Product key mobile.desktop.policy_reason_other
  ///
  /// In en, this message translates to:
  /// **'it could not be checked'**
  String get desktopPolicyReasonOther;

  /// Product key mobile.desktop.policy_reason_owner
  ///
  /// In en, this message translates to:
  /// **'its owner is not an administrator'**
  String get desktopPolicyReasonOwner;

  /// Product key mobile.desktop.policy_reason_size
  ///
  /// In en, this message translates to:
  /// **'the file is too large'**
  String get desktopPolicyReasonSize;

  /// Product key mobile.desktop.policy_reason_unchecked
  ///
  /// In en, this message translates to:
  /// **'the file could not be checked on this computer'**
  String get desktopPolicyReasonUnchecked;

  /// Product key mobile.desktop.policy_reason_writable
  ///
  /// In en, this message translates to:
  /// **'other accounts can change the file or its folder'**
  String get desktopPolicyReasonWritable;

  /// Product key mobile.desktop.policy_refused
  ///
  /// In en, this message translates to:
  /// **'A policy file was found but is not used: {reason}.'**
  String desktopPolicyRefused(String reason);

  /// Product key mobile.desktop.policy_set
  ///
  /// In en, this message translates to:
  /// **'Set by your administrator'**
  String get desktopPolicySet;

  /// Product key mobile.desktop.popup_on
  ///
  /// In en, this message translates to:
  /// **'On {line}'**
  String desktopPopupOn(String line);

  /// Product key mobile.desktop.quit_hangup_waiting
  ///
  /// In en, this message translates to:
  /// **'A hang-up hasn\'t reached the server yet, so the other side may still be connected. If NeoPBX keeps running, it sends the hang-up once the server is back.'**
  String get desktopQuitHangupWaiting;

  /// Product key mobile.desktop.recovery_text
  ///
  /// In en, this message translates to:
  /// **'Each code signs you in once if you can no longer use this computer. Keep them somewhere safe. You see them only now.'**
  String get desktopRecoveryText;

  /// Product key mobile.desktop.remove_from_computer
  ///
  /// In en, this message translates to:
  /// **'Remove from this computer'**
  String get desktopRemoveFromComputer;

  /// Product key mobile.desktop.ring_device
  ///
  /// In en, this message translates to:
  /// **'Ring on'**
  String get desktopRingDevice;

  /// Product key mobile.desktop.ring_device_gone
  ///
  /// In en, this message translates to:
  /// **'Not connected: rings on the computer\'s output'**
  String get desktopRingDeviceGone;

  /// Product key mobile.desktop.ring_needs_microphone
  ///
  /// In en, this message translates to:
  /// **'Ringing on a headset needs the microphone permission.'**
  String get desktopRingNeedsMicrophone;

  /// Product key mobile.desktop.ring_tone_system
  ///
  /// In en, this message translates to:
  /// **'Default'**
  String get desktopRingToneSystem;

  /// Product key mobile.desktop.same_as_computer
  ///
  /// In en, this message translates to:
  /// **'Same as the computer'**
  String get desktopSameAsComputer;

  /// Product key mobile.desktop.search_account
  ///
  /// In en, this message translates to:
  /// **'account server address'**
  String get desktopSearchAccount;

  /// Product key mobile.desktop.search_browser
  ///
  /// In en, this message translates to:
  /// **'url crm website browser caller'**
  String get desktopSearchBrowser;

  /// Product key mobile.desktop.search_chat
  ///
  /// In en, this message translates to:
  /// **'chat preview privacy alerts'**
  String get desktopSearchChat;

  /// Product key mobile.desktop.search_clipboard
  ///
  /// In en, this message translates to:
  /// **'clipboard paste phone number'**
  String get desktopSearchClipboard;

  /// Product key mobile.desktop.search_dock
  ///
  /// In en, this message translates to:
  /// **'screen monitor dock position'**
  String get desktopSearchDock;

  /// Product key mobile.desktop.search_logout
  ///
  /// In en, this message translates to:
  /// **'sign out log out logout disconnect'**
  String get desktopSearchLogout;

  /// Product key mobile.desktop.search_printer
  ///
  /// In en, this message translates to:
  /// **'printer print fax queue'**
  String get desktopSearchPrinter;

  /// Product key mobile.desktop.search_shortcut
  ///
  /// In en, this message translates to:
  /// **'hotkey key combination shortcut'**
  String get desktopSearchShortcut;

  /// Product key mobile.desktop.search_sound
  ///
  /// In en, this message translates to:
  /// **'ring ringtone speaker headset output audio device'**
  String get desktopSearchSound;

  /// Product key mobile.desktop.search_startup
  ///
  /// In en, this message translates to:
  /// **'startup autostart launch login boot'**
  String get desktopSearchStartup;

  /// Product key mobile.desktop.search_status
  ///
  /// In en, this message translates to:
  /// **'presence availability dnd'**
  String get desktopSearchStatus;

  /// Product key mobile.desktop.search_support
  ///
  /// In en, this message translates to:
  /// **'support help troubleshooting logs'**
  String get desktopSearchSupport;

  /// Product key mobile.desktop.search_theme
  ///
  /// In en, this message translates to:
  /// **'theme colour color display night mode'**
  String get desktopSearchTheme;

  /// Product key mobile.desktop.search_tray
  ///
  /// In en, this message translates to:
  /// **'tray background close window'**
  String get desktopSearchTray;

  /// Product key mobile.desktop.sessions_end_this_computer
  ///
  /// In en, this message translates to:
  /// **'This signs this computer out of this phone system. You can sign in again later.'**
  String get desktopSessionsEndThisComputer;

  /// Product key mobile.desktop.sessions_this_computer
  ///
  /// In en, this message translates to:
  /// **'This computer'**
  String get desktopSessionsThisComputer;

  /// Product key help.panel.shortcuts
  ///
  /// In en, this message translates to:
  /// **'Keyboard shortcuts'**
  String get desktopSettingsKeyboard;

  /// Product key system.advanced.none_match
  ///
  /// In en, this message translates to:
  /// **'No setting matches the search.'**
  String get desktopSettingsNoMatch;

  /// Product key system.advanced.search
  ///
  /// In en, this message translates to:
  /// **'Search settings'**
  String get desktopSettingsSearch;

  /// Product key caller.settings.sound
  ///
  /// In en, this message translates to:
  /// **'Sound'**
  String get desktopSettingsSound;

  /// Product key mobile.desktop.setup_passkey
  ///
  /// In en, this message translates to:
  /// **'Use a passkey on this computer'**
  String get desktopSetupPasskey;

  /// Product key desktop.settings_hotkey_label
  ///
  /// In en, this message translates to:
  /// **'Call the selected number'**
  String get desktopShortcutCallSelection;

  /// Product key mobile.desktop.shortcut_copy
  ///
  /// In en, this message translates to:
  /// **'Copy a number in any program and press the shortcut.'**
  String get desktopShortcutCopy;

  /// Product key desktop.settings_hotkey_invalid
  ///
  /// In en, this message translates to:
  /// **'This shortcut does not work. Use a modifier such as Ctrl, Alt or Shift with one key, like Ctrl+Shift+D.'**
  String get desktopShortcutInvalid;

  /// Product key mobile.desktop.shortcut_none
  ///
  /// In en, this message translates to:
  /// **'None'**
  String get desktopShortcutNone;

  /// Product key mobile.desktop.shortcut_press
  ///
  /// In en, this message translates to:
  /// **'Press the keys, or Backspace for none'**
  String get desktopShortcutPress;

  /// Product key mobile.desktop.shortcut_select
  ///
  /// In en, this message translates to:
  /// **'Select a number in any program and press the shortcut.'**
  String get desktopShortcutSelect;

  /// Product key desktop.settings_hotkey_taken
  ///
  /// In en, this message translates to:
  /// **'Another program uses this shortcut. Choose another one.'**
  String get desktopShortcutTaken;

  /// Product key mobile.desktop.shortcut_wayland
  ///
  /// In en, this message translates to:
  /// **'This desktop lets no app have shortcuts while another program is in front.'**
  String get desktopShortcutWayland;

  /// Product key mobile.desktop.shortcuts_title
  ///
  /// In en, this message translates to:
  /// **'Keyboard'**
  String get desktopShortcutsTitle;

  /// Product key mobile.desktop.sign_out_computer
  ///
  /// In en, this message translates to:
  /// **'Sign out of this computer'**
  String get desktopSignOutComputer;

  /// Product key mobile.desktop.sign_out_computer_confirm
  ///
  /// In en, this message translates to:
  /// **'You will stop getting calls from {name} on this computer until you sign in again.'**
  String desktopSignOutComputerConfirm(String name);

  /// Product key mobile.desktop.sign_out_system
  ///
  /// In en, this message translates to:
  /// **'Sign out of this phone system'**
  String get desktopSignOutSystem;

  /// Product key desktop.settings_launch
  ///
  /// In en, this message translates to:
  /// **'Start NeoPBX when you sign in to this computer'**
  String get desktopStartAtSignIn;

  /// Product key desktop.settings_start_title
  ///
  /// In en, this message translates to:
  /// **'Start and phone links'**
  String get desktopStartTitle;

  /// Product key mobile.desktop.startup
  ///
  /// In en, this message translates to:
  /// **'Start at sign-in'**
  String get desktopStartup;

  /// Product key mobile.desktop.strip_ask_before_call
  ///
  /// In en, this message translates to:
  /// **'Ask before calling from the strip'**
  String get desktopStripAskBeforeCall;

  /// Product key mobile.desktop.strip_call_person
  ///
  /// In en, this message translates to:
  /// **'Call {name}?'**
  String desktopStripCallPerson(String name);

  /// Product key mobile.desktop.strip_edge
  ///
  /// In en, this message translates to:
  /// **'Screen edge'**
  String get desktopStripEdge;

  /// Product key mobile.desktop.strip_edge_left
  ///
  /// In en, this message translates to:
  /// **'Left'**
  String get desktopStripEdgeLeft;

  /// Product key mobile.desktop.strip_edge_right
  ///
  /// In en, this message translates to:
  /// **'Right'**
  String get desktopStripEdgeRight;

  /// Product key mobile.desktop.strip_fold
  ///
  /// In en, this message translates to:
  /// **'Fold in'**
  String get desktopStripFold;

  /// Product key mobile.desktop.strip_mac_covers
  ///
  /// In en, this message translates to:
  /// **'macOS keeps no screen edge free for apps, so other windows can go under NeoPBX.'**
  String get desktopStripMacCovers;

  /// Product key mobile.desktop.strip_no_dock
  ///
  /// In en, this message translates to:
  /// **'This desktop does not let apps keep a place at the screen edge, so NeoPBX opens as a normal window.'**
  String get desktopStripNoDock;

  /// Product key mobile.desktop.strip_open
  ///
  /// In en, this message translates to:
  /// **'Open'**
  String get desktopStripOpen;

  /// Product key mobile.desktop.strip_search
  ///
  /// In en, this message translates to:
  /// **'Name or number'**
  String get desktopStripSearch;

  /// Product key mobile.desktop.tray_call
  ///
  /// In en, this message translates to:
  /// **'Call {name}'**
  String desktopTrayCall(String name);

  /// Product key mobile.desktop.tray_call_from
  ///
  /// In en, this message translates to:
  /// **'Call from {system}'**
  String desktopTrayCallFrom(String system);

  /// Product key desktop.tray_in_call
  ///
  /// In en, this message translates to:
  /// **'In a call'**
  String get desktopTrayInCall;

  /// Product key mobile.desktop.tray_keep_running
  ///
  /// In en, this message translates to:
  /// **'Keep running'**
  String get desktopTrayKeepRunning;

  /// Product key desktop.tray_quit
  ///
  /// In en, this message translates to:
  /// **'Quit'**
  String get desktopTrayQuit;

  /// Product key desktop.tray_ready
  ///
  /// In en, this message translates to:
  /// **'Ready to call'**
  String get desktopTrayReady;

  /// Product key desktop.tray_ringing
  ///
  /// In en, this message translates to:
  /// **'A call is ringing'**
  String get desktopTrayRinging;

  /// Product key desktop.tray_settings
  ///
  /// In en, this message translates to:
  /// **'Settings…'**
  String get desktopTraySettings;

  /// Product key desktop.tray_show
  ///
  /// In en, this message translates to:
  /// **'Show NeoPBX'**
  String get desktopTrayShow;

  /// Product key mobile.desktop.update_bad_signature
  ///
  /// In en, this message translates to:
  /// **'An update did not check: its signature is not NeoPBX\'s. Nothing was installed.'**
  String get desktopUpdateBadSignature;

  /// Product key mobile.desktop.update_by_admin
  ///
  /// In en, this message translates to:
  /// **'Version {version} is out. Your administrator installs it on this computer.'**
  String desktopUpdateByAdmin(String version);

  /// Product key mobile.desktop.update_by_itself
  ///
  /// In en, this message translates to:
  /// **'Install updates while NeoPBX is not in use'**
  String get desktopUpdateByItself;

  /// Product key mobile.desktop.update_check_failed
  ///
  /// In en, this message translates to:
  /// **'NeoPBX could not look for updates. It looks again later.'**
  String get desktopUpdateCheckFailed;

  /// Product key mobile.desktop.update_failed
  ///
  /// In en, this message translates to:
  /// **'Version {version} could not be installed. NeoPBX keeps running as it is.'**
  String desktopUpdateFailed(String version);

  /// Product key mobile.desktop.update_failed_short
  ///
  /// In en, this message translates to:
  /// **'Update failed'**
  String get desktopUpdateFailedShort;

  /// Product key mobile.desktop.update_install
  ///
  /// In en, this message translates to:
  /// **'Install version {version}'**
  String desktopUpdateInstall(String version);

  /// Product key mobile.desktop.update_interrupted
  ///
  /// In en, this message translates to:
  /// **'An earlier software install on this computer was cut off. An administrator has to run “sudo dpkg --configure -a” before the update can go in.'**
  String get desktopUpdateInterrupted;

  /// Product key mobile.desktop.update_locked
  ///
  /// In en, this message translates to:
  /// **'Another program is installing software at the moment. Try the update again later.'**
  String get desktopUpdateLocked;

  /// Product key mobile.desktop.update_no_space
  ///
  /// In en, this message translates to:
  /// **'There is not enough free space on this computer for the update.'**
  String get desktopUpdateNoSpace;

  /// Product key mobile.desktop.update_not_writable
  ///
  /// In en, this message translates to:
  /// **'NeoPBX can\'t replace itself in its folder. To get updates, move the AppImage to a folder you can change.'**
  String get desktopUpdateNotWritable;

  /// Product key mobile.desktop.update_others_open
  ///
  /// In en, this message translates to:
  /// **'Someone else on this computer has NeoPBX open. Install the update once they have closed it.'**
  String get desktopUpdateOthersOpen;

  /// Product key mobile.desktop.update_ready
  ///
  /// In en, this message translates to:
  /// **'Version {version} is ready. NeoPBX restarts for it.'**
  String desktopUpdateReady(String version);

  /// Product key mobile.desktop.update_restart
  ///
  /// In en, this message translates to:
  /// **'Restart now'**
  String get desktopUpdateRestart;

  /// Product key mobile.desktop.update_waiting
  ///
  /// In en, this message translates to:
  /// **'An update of NeoPBX is already on its way on this computer. It goes in once NeoPBX has closed there.'**
  String get desktopUpdateWaiting;

  /// Product key mobile.desktop.update_waits_fax
  ///
  /// In en, this message translates to:
  /// **'A fax is still going to the phone system. Restart once it is there.'**
  String get desktopUpdateWaitsFax;

  /// Product key mobile.desktop.voicemail_mic_denied
  ///
  /// In en, this message translates to:
  /// **'NeoPBX needs the microphone to record a greeting. Allow the microphone for NeoPBX in the computer\'s settings, then try again.'**
  String get desktopVoicemailMicDenied;

  /// Product key mobile.desktop.window_maximize
  ///
  /// In en, this message translates to:
  /// **'Maximize'**
  String get desktopWindowMaximize;

  /// Product key mobile.desktop.window_minimize
  ///
  /// In en, this message translates to:
  /// **'Minimize'**
  String get desktopWindowMinimize;

  /// Product key mobile.desktop.window_restore
  ///
  /// In en, this message translates to:
  /// **'Restore'**
  String get desktopWindowRestore;

  /// Product key mobile.dial.call_again
  ///
  /// In en, this message translates to:
  /// **'Call {name} again, {number}'**
  String dialCallAgain(String name, String number);

  /// Product key mobile.dial.call_target
  ///
  /// In en, this message translates to:
  /// **'Call {name}'**
  String dialCallTarget(String name);

  /// Product key mobile.dial.erase
  ///
  /// In en, this message translates to:
  /// **'Delete the last character'**
  String get dialErase;

  /// Product key mobile.dial.extension
  ///
  /// In en, this message translates to:
  /// **'Extension {number}'**
  String dialExtension(String number);

  /// Product key mobile.dial.fills_in
  ///
  /// In en, this message translates to:
  /// **'Call, fills in {name}'**
  String dialFillsIn(String name);

  /// Product key mobile.dial.hash
  ///
  /// In en, this message translates to:
  /// **'Hash'**
  String get dialHash;

  /// Product key mobile.dial.nothing_typed
  ///
  /// In en, this message translates to:
  /// **'Nothing typed'**
  String get dialNothingTyped;

  /// Product key caller.dial.title
  ///
  /// In en, this message translates to:
  /// **'Dial pad'**
  String get dialPad;

  /// Product key mobile.dial.paste
  ///
  /// In en, this message translates to:
  /// **'Paste'**
  String get dialPaste;

  /// Product key mobile.dial.paste_not_a_number
  ///
  /// In en, this message translates to:
  /// **'That does not contain a phone number.'**
  String get dialPasteNotANumber;

  /// Product key mobile.dial.placeholder
  ///
  /// In en, this message translates to:
  /// **'Type a name or number'**
  String get dialPlaceholder;

  /// Product key mobile.dial.plus
  ///
  /// In en, this message translates to:
  /// **'Add a plus sign'**
  String get dialPlus;

  /// Product key mobile.dial.smart_paste_call_copied
  ///
  /// In en, this message translates to:
  /// **'Call copied number'**
  String get dialSmartPasteCallCopied;

  /// Product key mobile.dial.smart_paste_label
  ///
  /// In en, this message translates to:
  /// **'Number from clipboard'**
  String get dialSmartPasteLabel;

  /// Product key mobile.dial.star
  ///
  /// In en, this message translates to:
  /// **'Star'**
  String get dialStar;

  /// Product key api_errors.address_blocked
  ///
  /// In en, this message translates to:
  /// **'Requests from your address are blocked.'**
  String get errorAddressBlocked;

  /// Product key mobile.add.error_certificate_authority
  ///
  /// In en, this message translates to:
  /// **'This device does not trust the authority that issued the certificate of this address, so the app does not connect.'**
  String get errorCertificateAuthority;

  /// Product key mobile.add.error_certificate_expired
  ///
  /// In en, this message translates to:
  /// **'The certificate of this address has expired or is not valid yet, so the app does not connect.'**
  String get errorCertificateExpired;

  /// Product key mobile.add.error_certificate_managed
  ///
  /// In en, this message translates to:
  /// **'If your organisation has its own authority, its administrator enters it for NeoPBX in the device management.'**
  String get errorCertificateManaged;

  /// Product key mobile.add.error_certificate_name
  ///
  /// In en, this message translates to:
  /// **'The certificate at this address belongs to another server, so the app does not connect.'**
  String get errorCertificateName;

  /// Product key errors.network
  ///
  /// In en, this message translates to:
  /// **'Could not reach the server. Check your connection and try again.'**
  String get errorNetwork;

  /// Product key errors.no_permission
  ///
  /// In en, this message translates to:
  /// **'You don\'t have permission to do this. Ask an administrator.'**
  String get errorNoPermission;

  /// Product key api_errors.widget_rate_limited
  ///
  /// In en, this message translates to:
  /// **'Too many requests. Wait a moment and try again.'**
  String get errorRateLimited;

  /// Product key api_errors.internal
  ///
  /// In en, this message translates to:
  /// **'Something went wrong on the server. Try again.'**
  String get errorServer;

  /// Product key errors.try_again
  ///
  /// In en, this message translates to:
  /// **'Try again'**
  String get errorTryAgain;

  /// Product key fax.action_failed
  ///
  /// In en, this message translates to:
  /// **'That did not work. Try again.'**
  String get faxActionFailed;

  /// Product key caller.fax.all_boxes
  ///
  /// In en, this message translates to:
  /// **'All'**
  String get faxAllBoxes;

  /// Product key caller.fax.answer
  ///
  /// In en, this message translates to:
  /// **'Answer by fax'**
  String get faxAnswer;

  /// Product key api_errors.fax_no_extension
  ///
  /// In en, this message translates to:
  /// **'You need an extension to send faxes.'**
  String get faxApiNoExtension;

  /// Product key api_errors.fax_number_not_allowed
  ///
  /// In en, this message translates to:
  /// **'Your extension may not call this number, so it cannot get a fax from you. Ask an administrator.'**
  String get faxApiNumberNotAllowed;

  /// Product key api_errors.fax_number_unreachable
  ///
  /// In en, this message translates to:
  /// **'No line reaches this number. Check the number, or ask an administrator.'**
  String get faxApiNumberUnreachable;

  /// Product key api_errors.fax_pages_busy
  ///
  /// In en, this message translates to:
  /// **'The server is drawing many fax pages right now. Try again in a few seconds.'**
  String get faxApiPagesBusy;

  /// Product key api_errors.fax_recipient_emergency
  ///
  /// In en, this message translates to:
  /// **'Faxes never go to emergency numbers. Call the number instead.'**
  String get faxApiRecipientEmergency;

  /// Product key api_errors.fax_recipient_help_line
  ///
  /// In en, this message translates to:
  /// **'Faxes never go to help lines. Call the number instead.'**
  String get faxApiRecipientHelpLine;

  /// Product key api_errors.fax_recipient_internal
  ///
  /// In en, this message translates to:
  /// **'This internal number is not a fax box. Enter a fax number.'**
  String get faxApiRecipientInternal;

  /// Product key api_errors.fax_recipient_own_box
  ///
  /// In en, this message translates to:
  /// **'This is the box\'s own number. Enter the recipient\'s fax number.'**
  String get faxApiRecipientOwnBox;

  /// Product key caller.fax.back
  ///
  /// In en, this message translates to:
  /// **'Back to faxes'**
  String get faxBack;

  /// Product key caller.fax.call
  ///
  /// In en, this message translates to:
  /// **'Call'**
  String get faxCall;

  /// Product key caller.fax.cancel_message
  ///
  /// In en, this message translates to:
  /// **'The fax to {name} is not sent. Pages that went out stay with the recipient.'**
  String faxCancelMessage(String name);

  /// Product key caller.fax.cancel_title
  ///
  /// In en, this message translates to:
  /// **'Stop this fax?'**
  String get faxCancelTitle;

  /// Product key caller.fax.cancelled
  ///
  /// In en, this message translates to:
  /// **'The fax was stopped.'**
  String get faxCancelled;

  /// Product key caller.fax.cover
  ///
  /// In en, this message translates to:
  /// **'Cover page'**
  String get faxCover;

  /// Product key caller.fax.delete
  ///
  /// In en, this message translates to:
  /// **'Delete'**
  String get faxDelete;

  /// Product key caller.fax.delete_ask
  ///
  /// In en, this message translates to:
  /// **'Delete…'**
  String get faxDeleteAsk;

  /// Product key caller.fax.delete_message
  ///
  /// In en, this message translates to:
  /// **'The fax is removed for everyone who reads this box.'**
  String get faxDeleteMessage;

  /// Product key caller.fax.delete_title
  ///
  /// In en, this message translates to:
  /// **'Delete the fax with {name}?'**
  String faxDeleteTitle(String name);

  /// Product key caller.fax.deleted
  ///
  /// In en, this message translates to:
  /// **'The fax was deleted.'**
  String get faxDeleted;

  /// Product key caller.fax.documents
  ///
  /// In en, this message translates to:
  /// **'Documents'**
  String get faxDocuments;

  /// Product key caller.fax.download_pdf
  ///
  /// In en, this message translates to:
  /// **'Download as PDF'**
  String get faxDownloadPdf;

  /// Product key fax.error.barred
  ///
  /// In en, this message translates to:
  /// **'This extension may not call the number.'**
  String get faxErrorBarred;

  /// Product key fax.error.blocked
  ///
  /// In en, this message translates to:
  /// **'The number is blocked.'**
  String get faxErrorBlocked;

  /// Product key fax.error.busy
  ///
  /// In en, this message translates to:
  /// **'The line was busy.'**
  String get faxErrorBusy;

  /// Product key fax.error.call_limit
  ///
  /// In en, this message translates to:
  /// **'A call limit of the sender\'s extension is reached.'**
  String get faxErrorCallLimit;

  /// Product key fax.error.cancelled
  ///
  /// In en, this message translates to:
  /// **'The fax was cancelled.'**
  String get faxErrorCancelled;

  /// Product key fax.error.document_error
  ///
  /// In en, this message translates to:
  /// **'The fax document could not be read.'**
  String get faxErrorDocumentError;

  /// Product key fax.error.failed
  ///
  /// In en, this message translates to:
  /// **'The fax failed.'**
  String get faxErrorFailed;

  /// Product key fax.error.fax_failed
  ///
  /// In en, this message translates to:
  /// **'The fax machines could not finish the fax.'**
  String get faxErrorFaxFailed;

  /// Product key fax.error.hung_up
  ///
  /// In en, this message translates to:
  /// **'The other side hung up during the fax.'**
  String get faxErrorHungUp;

  /// Product key fax.error.incomplete
  ///
  /// In en, this message translates to:
  /// **'Not every page arrived.'**
  String get faxErrorIncomplete;

  /// Product key fax.error.interrupted
  ///
  /// In en, this message translates to:
  /// **'The server restarted while the fax ran.'**
  String get faxErrorInterrupted;

  /// Product key fax.error.line_dropped
  ///
  /// In en, this message translates to:
  /// **'The line dropped at page {page}.'**
  String faxErrorLineDropped(String page);

  /// Product key fax.error.maybe_sent
  ///
  /// In en, this message translates to:
  /// **'The server restarted during this fax, so it may have reached the recipient. Check with them before you send it again.'**
  String get faxErrorMaybeSent;

  /// Product key fax.error.negotiation_failed
  ///
  /// In en, this message translates to:
  /// **'The fax machines could not agree on how to send.'**
  String get faxErrorNegotiationFailed;

  /// Product key fax.error.no_answer
  ///
  /// In en, this message translates to:
  /// **'Nobody answered.'**
  String get faxErrorNoAnswer;

  /// Product key fax.error.no_extension
  ///
  /// In en, this message translates to:
  /// **'The sender has no extension.'**
  String get faxErrorNoExtension;

  /// Product key fax.error.no_pages
  ///
  /// In en, this message translates to:
  /// **'No page arrived.'**
  String get faxErrorNoPages;

  /// Product key fax.error.no_route
  ///
  /// In en, this message translates to:
  /// **'No outbound rule covers this number.'**
  String get faxErrorNoRoute;

  /// Product key fax.error.not_a_fax
  ///
  /// In en, this message translates to:
  /// **'The number did not answer as a fax machine.'**
  String get faxErrorNotAFax;

  /// Product key fax.error.recipient_invalid
  ///
  /// In en, this message translates to:
  /// **'Faxes cannot go to this number.'**
  String get faxErrorRecipientInvalid;

  /// Product key fax.error.refused
  ///
  /// In en, this message translates to:
  /// **'Calls to this number are refused.'**
  String get faxErrorRefused;

  /// Product key fax.error.sender_left
  ///
  /// In en, this message translates to:
  /// **'The sender may no longer send from this box.'**
  String get faxErrorSenderLeft;

  /// Product key fax.error.timeout
  ///
  /// In en, this message translates to:
  /// **'The fax took too long.'**
  String get faxErrorTimeout;

  /// Product key fax.error.too_large
  ///
  /// In en, this message translates to:
  /// **'The fax was too large to keep.'**
  String get faxErrorTooLarge;

  /// Product key fax.error.transmission_failed
  ///
  /// In en, this message translates to:
  /// **'The pages did not get through cleanly.'**
  String get faxErrorTransmissionFailed;

  /// Product key fax.error.trunks_failed
  ///
  /// In en, this message translates to:
  /// **'No trunk could take the call.'**
  String get faxErrorTrunksFailed;

  /// Product key fax.error.unavailable
  ///
  /// In en, this message translates to:
  /// **'The number could not be reached.'**
  String get faxErrorUnavailable;

  /// Product key fax.error.unknown_number
  ///
  /// In en, this message translates to:
  /// **'The number does not exist.'**
  String get faxErrorUnknownNumber;

  /// Product key mobile.fax.file_down
  ///
  /// In en, this message translates to:
  /// **'Move {name} down'**
  String faxFileDown(String name);

  /// Product key caller.fax.file_remove
  ///
  /// In en, this message translates to:
  /// **'Remove {name}'**
  String faxFileRemove(String name);

  /// Product key caller.fax.file_up
  ///
  /// In en, this message translates to:
  /// **'Move {name} up'**
  String faxFileUp(String name);

  /// Product key mobile.fax.files
  ///
  /// In en, this message translates to:
  /// **'Files'**
  String get faxFiles;

  /// Product key caller.fax.forward
  ///
  /// In en, this message translates to:
  /// **'Forward by mail…'**
  String get faxForward;

  /// Product key caller.fax.forward_domains
  ///
  /// In en, this message translates to:
  /// **'Only addresses at {domains}.'**
  String faxForwardDomains(String domains);

  /// Product key caller.fax.forward_placeholder
  ///
  /// In en, this message translates to:
  /// **'name@example.com'**
  String get faxForwardPlaceholder;

  /// Product key caller.fax.forward_send
  ///
  /// In en, this message translates to:
  /// **'Forward'**
  String get faxForwardSend;

  /// Product key caller.fax.forward_title
  ///
  /// In en, this message translates to:
  /// **'Forward by mail'**
  String get faxForwardTitle;

  /// Product key caller.fax.forward_to
  ///
  /// In en, this message translates to:
  /// **'To'**
  String get faxForwardTo;

  /// Product key caller.fax.forwarded_one
  ///
  /// In en, this message translates to:
  /// **'The fax goes out by mail.'**
  String get faxForwardedOne;

  /// Product key caller.fax.from
  ///
  /// In en, this message translates to:
  /// **'From'**
  String get faxFrom;

  /// Product key caller.fax.progress.left_minute
  ///
  /// In en, this message translates to:
  /// **'about 1 minute left'**
  String get faxLeftMinute;

  /// Product key caller.fax.progress.left_minutes
  ///
  /// In en, this message translates to:
  /// **'about {count} minutes left'**
  String faxLeftMinutes(String count);

  /// Product key caller.fax.progress.left_seconds
  ///
  /// In en, this message translates to:
  /// **'a few seconds left'**
  String get faxLeftSeconds;

  /// Product key caller.fax.progress.left_under_minute
  ///
  /// In en, this message translates to:
  /// **'less than a minute left'**
  String get faxLeftUnderMinute;

  /// Product key caller.fax.load_failed
  ///
  /// In en, this message translates to:
  /// **'The faxes could not be loaded.'**
  String get faxLoadFailed;

  /// Product key caller.fax.mark_unread
  ///
  /// In en, this message translates to:
  /// **'Mark unread'**
  String get faxMarkUnread;

  /// Product key caller.fax.more
  ///
  /// In en, this message translates to:
  /// **'More for the fax with {name}'**
  String faxMore(String name);

  /// Product key caller.fax.my_box
  ///
  /// In en, this message translates to:
  /// **'Personal'**
  String get faxMyBox;

  /// Product key caller.fax.new
  ///
  /// In en, this message translates to:
  /// **'New fax'**
  String get faxNew;

  /// Product key caller.fax.new_to
  ///
  /// In en, this message translates to:
  /// **'New fax to this number'**
  String get faxNewTo;

  /// Product key caller.fax.no_box_text
  ///
  /// In en, this message translates to:
  /// **'Ask an administrator for a fax box.'**
  String get faxNoBoxText;

  /// Product key caller.fax.no_box_title
  ///
  /// In en, this message translates to:
  /// **'No fax box'**
  String get faxNoBoxTitle;

  /// Product key mobile.fax.no_camera
  ///
  /// In en, this message translates to:
  /// **'This device has no camera to scan with.'**
  String get faxNoCamera;

  /// Product key caller.fax.no_pictures
  ///
  /// In en, this message translates to:
  /// **'This server cannot show the pages. Download the PDF to read the fax.'**
  String get faxNoPictures;

  /// Product key caller.fax.none
  ///
  /// In en, this message translates to:
  /// **'No faxes yet.'**
  String get faxNone;

  /// Product key caller.fax.none_found
  ///
  /// In en, this message translates to:
  /// **'No fax matches.'**
  String get faxNoneFound;

  /// Product key caller.fax.note
  ///
  /// In en, this message translates to:
  /// **'Note on the cover page'**
  String get faxNote;

  /// Product key caller.fax.note_placeholder
  ///
  /// In en, this message translates to:
  /// **'A note for the recipient'**
  String get faxNotePlaceholder;

  /// Product key mobile.fax.notify_failed
  ///
  /// In en, this message translates to:
  /// **'The fax to {name} was not sent. {reason}'**
  String faxNotifyFailed(String name, String reason);

  /// Product key mobile.fax.notify_sent
  ///
  /// In en, this message translates to:
  /// **'The fax to {name} went out.'**
  String faxNotifySent(String name);

  /// Product key caller.fax.page
  ///
  /// In en, this message translates to:
  /// **'Page {page}'**
  String faxPage(String page);

  /// Product key caller.fax.page_of
  ///
  /// In en, this message translates to:
  /// **'Page {page} of {pages}'**
  String faxPageOf(String page, String pages);

  /// Product key caller.fax.pages_one
  ///
  /// In en, this message translates to:
  /// **'{count} page'**
  String faxPagesOne(String count);

  /// Product key caller.fax.pages_other
  ///
  /// In en, this message translates to:
  /// **'{count} pages'**
  String faxPagesOther(String count);

  /// Product key caller.fax.pages_strip
  ///
  /// In en, this message translates to:
  /// **'Pages'**
  String get faxPagesStrip;

  /// Product key mobile.fax.photos
  ///
  /// In en, this message translates to:
  /// **'Photos'**
  String get faxPhotos;

  /// Product key caller.fax.preview
  ///
  /// In en, this message translates to:
  /// **'Pages as the recipient gets them'**
  String get faxPreview;

  /// Product key caller.fax.preview_empty
  ///
  /// In en, this message translates to:
  /// **'Add a document or the cover page to see the pages.'**
  String get faxPreviewEmpty;

  /// Product key caller.fax.preview_loading
  ///
  /// In en, this message translates to:
  /// **'Preparing the pages'**
  String get faxPreviewLoading;

  /// Product key caller.fax.preview_to
  ///
  /// In en, this message translates to:
  /// **'Type a fax number or a name to start.'**
  String get faxPreviewTo;

  /// Product key fax.print.action
  ///
  /// In en, this message translates to:
  /// **'Print'**
  String get faxPrint;

  /// Product key fax.print.again
  ///
  /// In en, this message translates to:
  /// **'Print again'**
  String get faxPrintAgain;

  /// Product key fax.print.state.cancelled
  ///
  /// In en, this message translates to:
  /// **'Not printed: {printer} was removed.'**
  String faxPrintCancelled(String printer);

  /// Product key fax.print.elsewhere
  ///
  /// In en, this message translates to:
  /// **'Print on another printer'**
  String get faxPrintElsewhere;

  /// Product key fax.print.elsewhere_none
  ///
  /// In en, this message translates to:
  /// **'No other printer is ready.'**
  String get faxPrintElsewhereNone;

  /// Product key fax.print.state.failed
  ///
  /// In en, this message translates to:
  /// **'Not printed on {printer}.'**
  String faxPrintFailed(String printer);

  /// Product key fax.print.state.printed
  ///
  /// In en, this message translates to:
  /// **'Printed on {printer}.'**
  String faxPrintPrinted(String printer);

  /// Product key fax.print.state.printing
  ///
  /// In en, this message translates to:
  /// **'Printing on {printer}.'**
  String faxPrintPrinting(String printer);

  /// Product key fax.print.state.unsure
  ///
  /// In en, this message translates to:
  /// **'May have been printed on {printer}. Look there before you print it again.'**
  String faxPrintUnsure(String printer);

  /// Product key fax.print.state.waiting
  ///
  /// In en, this message translates to:
  /// **'Waits for {printer}.'**
  String faxPrintWaiting(String printer);

  /// Product key caller.fax.printouts_discard
  ///
  /// In en, this message translates to:
  /// **'Discard'**
  String get faxPrintoutsDiscard;

  /// Product key caller.fax.printouts_discard_message
  ///
  /// In en, this message translates to:
  /// **'They are deleted from this computer. Print them again to send them.'**
  String get faxPrintoutsDiscardMessage;

  /// Product key caller.fax.printouts_discard_title_one
  ///
  /// In en, this message translates to:
  /// **'Discard the waiting printout?'**
  String get faxPrintoutsDiscardTitleOne;

  /// Product key caller.fax.printouts_discard_title_other
  ///
  /// In en, this message translates to:
  /// **'Discard {count} waiting printouts?'**
  String faxPrintoutsDiscardTitleOther(String count);

  /// Product key caller.fax.printouts_join
  ///
  /// In en, this message translates to:
  /// **'Add its pages to this fax'**
  String get faxPrintoutsJoin;

  /// Product key caller.fax.printouts_more_one
  ///
  /// In en, this message translates to:
  /// **'{count} more printout waiting'**
  String faxPrintoutsMoreOne(String count);

  /// Product key caller.fax.printouts_more_other
  ///
  /// In en, this message translates to:
  /// **'{count} more printouts waiting'**
  String faxPrintoutsMoreOther(String count);

  /// Product key caller.fax.printouts_open
  ///
  /// In en, this message translates to:
  /// **'Open'**
  String get faxPrintoutsOpen;

  /// Product key caller.fax.printouts_waiting_one
  ///
  /// In en, this message translates to:
  /// **'{count} printout waiting since {time}'**
  String faxPrintoutsWaitingOne(String count, String time);

  /// Product key caller.fax.printouts_waiting_other
  ///
  /// In en, this message translates to:
  /// **'{count} printouts waiting since {time}'**
  String faxPrintoutsWaitingOther(String count, String time);

  /// Product key caller.fax.progress.connected
  ///
  /// In en, this message translates to:
  /// **'Connected'**
  String get faxProgressConnected;

  /// Product key caller.fax.progress.dialling
  ///
  /// In en, this message translates to:
  /// **'Dialling'**
  String get faxProgressDialling;

  /// Product key caller.fax.progress.failed
  ///
  /// In en, this message translates to:
  /// **'Not sent. {reason}'**
  String faxProgressFailed(String reason);

  /// Product key caller.fax.progress.not_received
  ///
  /// In en, this message translates to:
  /// **'Not received. {reason}'**
  String faxProgressNotReceived(String reason);

  /// Product key caller.fax.progress.receiving
  ///
  /// In en, this message translates to:
  /// **'Receiving page {page}, {speed} kbit/s'**
  String faxProgressReceiving(String page, String speed);

  /// Product key caller.fax.progress.retry
  ///
  /// In en, this message translates to:
  /// **'{reason}, trying again at {time} ({attempt} of {attempts})'**
  String faxProgressRetry(String attempt, String attempts, String reason, String time);

  /// Product key caller.fax.progress.sending_of
  ///
  /// In en, this message translates to:
  /// **'Sending page {page} of {pages}, {speed} kbit/s'**
  String faxProgressSendingOf(String page, String pages, String speed);

  /// Product key caller.fax.progress.sending_page
  ///
  /// In en, this message translates to:
  /// **'Sending page {page} of {pages}'**
  String faxProgressSendingPage(String page, String pages);

  /// Product key caller.fax.progress.waiting
  ///
  /// In en, this message translates to:
  /// **'Waiting to be sent'**
  String get faxProgressWaiting;

  /// Product key caller.fax.reason.busy
  ///
  /// In en, this message translates to:
  /// **'Busy'**
  String get faxReasonBusy;

  /// Product key caller.fax.reason.call_limit
  ///
  /// In en, this message translates to:
  /// **'Call limit reached'**
  String get faxReasonCallLimit;

  /// Product key caller.fax.reason.failed
  ///
  /// In en, this message translates to:
  /// **'Failed'**
  String get faxReasonFailed;

  /// Product key caller.fax.reason.fax_failed
  ///
  /// In en, this message translates to:
  /// **'The fax machines did not agree'**
  String get faxReasonFaxFailed;

  /// Product key caller.fax.reason.hung_up
  ///
  /// In en, this message translates to:
  /// **'The other side hung up'**
  String get faxReasonHungUp;

  /// Product key caller.fax.reason.no_answer
  ///
  /// In en, this message translates to:
  /// **'No answer'**
  String get faxReasonNoAnswer;

  /// Product key caller.fax.reason.timeout
  ///
  /// In en, this message translates to:
  /// **'Took too long'**
  String get faxReasonTimeout;

  /// Product key caller.fax.reason.trunks_failed
  ///
  /// In en, this message translates to:
  /// **'No line free'**
  String get faxReasonTrunksFailed;

  /// Product key caller.fax.reason.unavailable
  ///
  /// In en, this message translates to:
  /// **'Not reachable'**
  String get faxReasonUnavailable;

  /// Product key caller.fax.received
  ///
  /// In en, this message translates to:
  /// **'received'**
  String get faxReceived;

  /// Product key caller.fax.refuse.corrupt
  ///
  /// In en, this message translates to:
  /// **'A file cannot be read. Open it, save it again as PDF and add it again.'**
  String get faxRefuseCorrupt;

  /// Product key caller.fax.refuse.failed
  ///
  /// In en, this message translates to:
  /// **'The fax cannot be prepared. Try again in a moment.'**
  String get faxRefuseFailed;

  /// Product key caller.fax.refuse.no_extension
  ///
  /// In en, this message translates to:
  /// **'You need an extension to send faxes. Ask an administrator for one.'**
  String get faxRefuseNoExtension;

  /// Product key caller.fax.refuse.number
  ///
  /// In en, this message translates to:
  /// **'This is not a fax number. Check it and type it again.'**
  String get faxRefuseNumber;

  /// Product key caller.fax.refuse.pdf
  ///
  /// In en, this message translates to:
  /// **'This server cannot read PDF files. Add the pages as pictures, or ask an administrator to install poppler-utils.'**
  String get faxRefusePdf;

  /// Product key caller.fax.refuse.too_large
  ///
  /// In en, this message translates to:
  /// **'The files are larger than {size}. Leave some out or scan them at a lower resolution.'**
  String faxRefuseTooLarge(String size);

  /// Product key caller.fax.refuse.too_many_pages
  ///
  /// In en, this message translates to:
  /// **'A fax takes at most {pages} pages. Leave some pages out or send two faxes.'**
  String faxRefuseTooManyPages(String pages);

  /// Product key caller.fax.refuse.unsupported
  ///
  /// In en, this message translates to:
  /// **'This file is not a PDF or a picture. Save it as PDF and add it again.'**
  String get faxRefuseUnsupported;

  /// Product key caller.fax.retried
  ///
  /// In en, this message translates to:
  /// **'The fax is sent again.'**
  String get faxRetried;

  /// Product key mobile.fax.scan
  ///
  /// In en, this message translates to:
  /// **'Scan'**
  String get faxScan;

  /// Product key mobile.fax.scan_again
  ///
  /// In en, this message translates to:
  /// **'Take again'**
  String get faxScanAgain;

  /// Product key mobile.fax.scan_crop
  ///
  /// In en, this message translates to:
  /// **'Drag the corners to the edges of the page.'**
  String get faxScanCrop;

  /// Product key mobile.fax.scan_name
  ///
  /// In en, this message translates to:
  /// **'Scan {page}'**
  String faxScanName(String page);

  /// Product key mobile.fax.scan_use
  ///
  /// In en, this message translates to:
  /// **'Use page'**
  String get faxScanUse;

  /// Product key caller.fax.search
  ///
  /// In en, this message translates to:
  /// **'Search faxes'**
  String get faxSearch;

  /// Product key caller.fax.search_placeholder
  ///
  /// In en, this message translates to:
  /// **'Name, number or subject'**
  String get faxSearchPlaceholder;

  /// Product key caller.fax.send
  ///
  /// In en, this message translates to:
  /// **'Send fax'**
  String get faxSend;

  /// Product key caller.fax.send_again
  ///
  /// In en, this message translates to:
  /// **'Send again'**
  String get faxSendAgain;

  /// Product key caller.fax.send_now
  ///
  /// In en, this message translates to:
  /// **'Send'**
  String get faxSendNow;

  /// Product key caller.fax.send_pages_one
  ///
  /// In en, this message translates to:
  /// **'Send {count} page'**
  String faxSendPagesOne(String count);

  /// Product key caller.fax.send_pages_other
  ///
  /// In en, this message translates to:
  /// **'Send {count} pages'**
  String faxSendPagesOther(String count);

  /// Product key caller.fax.sent
  ///
  /// In en, this message translates to:
  /// **'sent'**
  String get faxSent;

  /// Product key mobile.fax.share
  ///
  /// In en, this message translates to:
  /// **'Share PDF'**
  String get faxShare;

  /// Product key fax.stage.done
  ///
  /// In en, this message translates to:
  /// **'Done'**
  String get faxStageDone;

  /// Product key fax.status_cancelled
  ///
  /// In en, this message translates to:
  /// **'Cancelled'**
  String get faxStatusCancelled;

  /// Product key caller.fax.stop
  ///
  /// In en, this message translates to:
  /// **'Stop fax'**
  String get faxStop;

  /// Product key mobile.fax.switch
  ///
  /// In en, this message translates to:
  /// **'Voicemail or fax'**
  String get faxSwitch;

  /// Product key mobile.fax.tab_new
  ///
  /// In en, this message translates to:
  /// **'Voicemail and fax, {count} new'**
  String faxTabNew(String count);

  /// Product key caller.fax.to
  ///
  /// In en, this message translates to:
  /// **'To'**
  String get faxTo;

  /// Product key caller.fax.to_change
  ///
  /// In en, this message translates to:
  /// **'Choose another recipient'**
  String get faxToChange;

  /// Product key caller.fax.to_placeholder
  ///
  /// In en, this message translates to:
  /// **'Fax number or name'**
  String get faxToPlaceholder;

  /// Product key fax.unknown_number
  ///
  /// In en, this message translates to:
  /// **'Unknown number'**
  String get faxUnknownNumber;

  /// Product key caller.fax.unread
  ///
  /// In en, this message translates to:
  /// **'unread'**
  String get faxUnread;

  /// Product key forwarding.active_all
  ///
  /// In en, this message translates to:
  /// **'All calls go to {number}'**
  String forwardActiveAll(String number);

  /// Product key forwarding.active_busy
  ///
  /// In en, this message translates to:
  /// **'Calls while busy go to {number}'**
  String forwardActiveBusy(String number);

  /// Product key forwarding.active_no_answer
  ///
  /// In en, this message translates to:
  /// **'Unanswered calls go to {number}'**
  String forwardActiveNoAnswer(String number);

  /// Product key forwarding.turn_off
  ///
  /// In en, this message translates to:
  /// **'Switch off'**
  String get forwardTurnOff;

  /// Product key forwarding.all_callers
  ///
  /// In en, this message translates to:
  /// **'{when}: all callers'**
  String forwardingAllCallers(String when);

  /// Product key forwarding.all_callers_short
  ///
  /// In en, this message translates to:
  /// **'All callers'**
  String get forwardingAllCallersShort;

  /// Product key forwarding.box_unknown
  ///
  /// In en, this message translates to:
  /// **'A mailbox you cannot see'**
  String get forwardingBoxUnknown;

  /// Product key forwarding.busy_now
  ///
  /// In en, this message translates to:
  /// **'Busy'**
  String get forwardingBusyNow;

  /// Product key forwarding.caller_pattern
  ///
  /// In en, this message translates to:
  /// **'Callers'**
  String get forwardingCallerPattern;

  /// Product key forwarding.caller_pattern_hint
  ///
  /// In en, this message translates to:
  /// **'A number, an extension, anonymous, or digits with * at the start or end. Empty for all callers.'**
  String get forwardingCallerPatternHint;

  /// Product key forwarding.callers_line
  ///
  /// In en, this message translates to:
  /// **'Callers: {pattern}'**
  String forwardingCallersLine(String pattern);

  /// Product key forwarding.changed_meanwhile
  ///
  /// In en, this message translates to:
  /// **'The forwarding was changed meanwhile. The screen now shows what holds; make your change again.'**
  String get forwardingChangedMeanwhile;

  /// Product key forwarding.choose_box
  ///
  /// In en, this message translates to:
  /// **'Choose a mailbox'**
  String get forwardingChooseBox;

  /// Product key forwarding.choose_extension
  ///
  /// In en, this message translates to:
  /// **'Choose an extension'**
  String get forwardingChooseExtension;

  /// Product key forwarding.col_days
  ///
  /// In en, this message translates to:
  /// **'Days'**
  String get forwardingColDays;

  /// Product key forwarding.days_every
  ///
  /// In en, this message translates to:
  /// **'Every day'**
  String get forwardingDaysEvery;

  /// Product key forwarding.days_hours
  ///
  /// In en, this message translates to:
  /// **'{days}, {from} to {to}'**
  String forwardingDaysHours(String days, String from, String to);

  /// Product key forwarding.days_weekdays
  ///
  /// In en, this message translates to:
  /// **'Monday to Friday'**
  String get forwardingDaysWeekdays;

  /// Product key forwarding.days_weekend
  ///
  /// In en, this message translates to:
  /// **'Weekend'**
  String get forwardingDaysWeekend;

  /// Product key forwarding.did
  ///
  /// In en, this message translates to:
  /// **'Number called'**
  String get forwardingDid;

  /// Product key forwarding.did_hint
  ///
  /// In en, this message translates to:
  /// **'Only calls to this number. Empty for every call.'**
  String get forwardingDidHint;

  /// Product key forwarding.did_line
  ///
  /// In en, this message translates to:
  /// **'To {number}'**
  String forwardingDidLine(String number);

  /// Product key forwarding.dnd_note
  ///
  /// In en, this message translates to:
  /// **'Do not disturb rings no device. Calls go where the rules below say, or end. For an hour after an emergency call, calls from outside still ring, because it may be the emergency service calling back.'**
  String get forwardingDndNote;

  /// Product key forwarding.duration
  ///
  /// In en, this message translates to:
  /// **'For how long'**
  String get forwardingDuration;

  /// Product key forwarding.duration_hint
  ///
  /// In en, this message translates to:
  /// **'After this time the status goes back to the one before.'**
  String get forwardingDurationHint;

  /// Product key forwarding.duration_none
  ///
  /// In en, this message translates to:
  /// **'Until I change it'**
  String get forwardingDurationNone;

  /// Product key forwarding.exception_add
  ///
  /// In en, this message translates to:
  /// **'Add exception'**
  String get forwardingExceptionAdd;

  /// Product key forwarding.exception_add_title
  ///
  /// In en, this message translates to:
  /// **'Add exception'**
  String get forwardingExceptionAddTitle;

  /// Product key forwarding.exception_delete
  ///
  /// In en, this message translates to:
  /// **'Delete'**
  String get forwardingExceptionDelete;

  /// Product key forwarding.exception_delete_confirm
  ///
  /// In en, this message translates to:
  /// **'Delete the exception {name}? Its calls follow the status rules again.'**
  String forwardingExceptionDeleteConfirm(String name);

  /// Product key forwarding.exception_delete_title
  ///
  /// In en, this message translates to:
  /// **'Delete exception'**
  String get forwardingExceptionDeleteTitle;

  /// Product key forwarding.exception_deleted
  ///
  /// In en, this message translates to:
  /// **'Exception deleted.'**
  String get forwardingExceptionDeleted;

  /// Product key forwarding.exception_destination
  ///
  /// In en, this message translates to:
  /// **'Where the calls go'**
  String get forwardingExceptionDestination;

  /// Product key forwarding.exception_edit
  ///
  /// In en, this message translates to:
  /// **'Edit'**
  String get forwardingExceptionEdit;

  /// Product key forwarding.exception_edit_title
  ///
  /// In en, this message translates to:
  /// **'Edit exception'**
  String get forwardingExceptionEditTitle;

  /// Product key forwarding.exception_name
  ///
  /// In en, this message translates to:
  /// **'Name'**
  String get forwardingExceptionName;

  /// Product key forwarding.exception_name_hint
  ///
  /// In en, this message translates to:
  /// **'For you to find it again, such as Hamburg office.'**
  String get forwardingExceptionNameHint;

  /// Product key forwarding.exception_save
  ///
  /// In en, this message translates to:
  /// **'Save exception'**
  String get forwardingExceptionSave;

  /// Product key forwarding.exception_saved
  ///
  /// In en, this message translates to:
  /// **'Exception saved.'**
  String get forwardingExceptionSaved;

  /// Product key forwarding.exception_unnamed
  ///
  /// In en, this message translates to:
  /// **'Without a name'**
  String get forwardingExceptionUnnamed;

  /// Product key forwarding.exceptions_empty
  ///
  /// In en, this message translates to:
  /// **'No exceptions. Every call follows the status rules.'**
  String get forwardingExceptionsEmpty;

  /// Product key forwarding.exceptions_note
  ///
  /// In en, this message translates to:
  /// **'Exceptions come before the status rules, in this order. The first that matches the caller, the number and the time takes the call.'**
  String get forwardingExceptionsNote;

  /// Product key forwarding.exceptions_title
  ///
  /// In en, this message translates to:
  /// **'Exceptions'**
  String get forwardingExceptionsTitle;

  /// Product key forwarding.extension_option
  ///
  /// In en, this message translates to:
  /// **'{number} {name}'**
  String forwardingExtensionOption(String name, String number);

  /// Product key forwarding.external_callers
  ///
  /// In en, this message translates to:
  /// **'{when}: callers from outside'**
  String forwardingExternalCallers(String when);

  /// Product key forwarding.follow_hours
  ///
  /// In en, this message translates to:
  /// **'Change the status with the office hours'**
  String get forwardingFollowHours;

  /// Product key forwarding.follow_hours_hint
  ///
  /// In en, this message translates to:
  /// **'A status set by hand holds until the office hours change next.'**
  String get forwardingFollowHoursHint;

  /// Product key forwarding.from
  ///
  /// In en, this message translates to:
  /// **'From'**
  String get forwardingFrom;

  /// Product key forwarding.hours_invalid
  ///
  /// In en, this message translates to:
  /// **'Enter both times, or neither, and two different times.'**
  String get forwardingHoursInvalid;

  /// Product key forwarding.hours_note
  ///
  /// In en, this message translates to:
  /// **'No days means every day. Without times the whole day counts. Times are in the zone of the department.'**
  String get forwardingHoursNote;

  /// Product key forwarding.hours_title
  ///
  /// In en, this message translates to:
  /// **'Days and hours'**
  String get forwardingHoursTitle;

  /// Product key forwarding.ignore_ring_groups
  ///
  /// In en, this message translates to:
  /// **'Leave me out of ring group calls'**
  String get forwardingIgnoreRingGroups;

  /// Product key forwarding.internal_callers
  ///
  /// In en, this message translates to:
  /// **'{when}: callers of this phone system'**
  String forwardingInternalCallers(String when);

  /// Product key forwarding.load_failed
  ///
  /// In en, this message translates to:
  /// **'This could not be loaded.'**
  String get forwardingLoadFailed;

  /// Product key forwarding.message
  ///
  /// In en, this message translates to:
  /// **'Message'**
  String get forwardingMessage;

  /// Product key forwarding.message_hint
  ///
  /// In en, this message translates to:
  /// **'Others see it next to your status, such as Back at 2 pm.'**
  String get forwardingMessageHint;

  /// Product key forwarding.mobile_confirm
  ///
  /// In en, this message translates to:
  /// **'Accept calls on the mobile with 1'**
  String get forwardingMobileConfirm;

  /// Product key forwarding.mobile_confirm_hint
  ///
  /// In en, this message translates to:
  /// **'The mobile hears a tone and takes the call with 1. A call taken by voicemail on the mobile then counts as not answered.'**
  String get forwardingMobileConfirmHint;

  /// Product key forwarding.mobile_number
  ///
  /// In en, this message translates to:
  /// **'Mobile number'**
  String get forwardingMobileNumber;

  /// Product key forwarding.mobile_number_hint
  ///
  /// In en, this message translates to:
  /// **'The number My mobile rings. The call goes out like a call you make, with your call barring.'**
  String get forwardingMobileNumberHint;

  /// Product key forwarding.mobile_title
  ///
  /// In en, this message translates to:
  /// **'My mobile'**
  String get forwardingMobileTitle;

  /// Product key forwarding.multiple_calls
  ///
  /// In en, this message translates to:
  /// **'Accept more calls while on a call'**
  String get forwardingMultipleCalls;

  /// Product key forwarding.multiple_calls_hint
  ///
  /// In en, this message translates to:
  /// **'Off: while you are on a call, new calls take the busy rule.'**
  String get forwardingMultipleCallsHint;

  /// Product key forwarding.name_custom_1
  ///
  /// In en, this message translates to:
  /// **'Name of the first own status'**
  String get forwardingNameCustom1;

  /// Product key forwarding.name_custom_2
  ///
  /// In en, this message translates to:
  /// **'Name of the second own status'**
  String get forwardingNameCustom2;

  /// Product key forwarding.names_note
  ///
  /// In en, this message translates to:
  /// **'Your names for the two own statuses. Empty takes the name the phone system uses.'**
  String get forwardingNamesNote;

  /// Product key forwarding.names_title
  ///
  /// In en, this message translates to:
  /// **'Status names'**
  String get forwardingNamesTitle;

  /// Product key forwarding.no_extension
  ///
  /// In en, this message translates to:
  /// **'Your account has no extension, so it has no status or forwarding. Ask an administrator for one.'**
  String get forwardingNoExtension;

  /// Product key ivr.hours_title
  ///
  /// In en, this message translates to:
  /// **'Office hours'**
  String get forwardingOfficeHoursTitle;

  /// Product key callrules.dest_pick
  ///
  /// In en, this message translates to:
  /// **'Pick a destination'**
  String get forwardingPickPlace;

  /// Product key forwarding.push
  ///
  /// In en, this message translates to:
  /// **'Notify the apps of incoming calls'**
  String get forwardingPush;

  /// Product key forwarding.queues
  ///
  /// In en, this message translates to:
  /// **'Queues'**
  String get forwardingQueues;

  /// Product key forwarding.queues_hint
  ///
  /// In en, this message translates to:
  /// **'What this status does to your queue logins. Log out takes you out of your queues and back in once you pick a status that does not log out.'**
  String get forwardingQueuesHint;

  /// Product key forwarding.queues_keep
  ///
  /// In en, this message translates to:
  /// **'Keep as they are'**
  String get forwardingQueuesKeep;

  /// Product key forwarding.queues_log_in
  ///
  /// In en, this message translates to:
  /// **'Log in to my queues'**
  String get forwardingQueuesLogIn;

  /// Product key forwarding.queues_log_out
  ///
  /// In en, this message translates to:
  /// **'Log out of my queues'**
  String get forwardingQueuesLogOut;

  /// Product key forwarding.rebound
  ///
  /// In en, this message translates to:
  /// **'Ring here again when nobody answers there'**
  String get forwardingRebound;

  /// Product key forwarding.ring_devices
  ///
  /// In en, this message translates to:
  /// **'Ring my devices'**
  String get forwardingRingDevices;

  /// Product key forwarding.ring_devices_hint
  ///
  /// In en, this message translates to:
  /// **'Off sends every call to the no answer rule at once.'**
  String get forwardingRingDevicesHint;

  /// Product key forwarding.ring_mobile
  ///
  /// In en, this message translates to:
  /// **'Ring my mobile at the same time'**
  String get forwardingRingMobile;

  /// Product key forwarding.ring_mobile_hint
  ///
  /// In en, this message translates to:
  /// **'Needs a mobile number below.'**
  String get forwardingRingMobileHint;

  /// Product key forwarding.ring_seconds
  ///
  /// In en, this message translates to:
  /// **'Ring time in seconds'**
  String get forwardingRingSeconds;

  /// Product key forwarding.ring_seconds_hint
  ///
  /// In en, this message translates to:
  /// **'How long the devices ring before a call counts as not answered. 0 takes the extension\'s ring time.'**
  String get forwardingRingSecondsHint;

  /// Product key forwarding.ring_seconds_invalid
  ///
  /// In en, this message translates to:
  /// **'The ring time is 0, or 5 to 600 seconds.'**
  String get forwardingRingSecondsInvalid;

  /// Product key forwarding.rules_note
  ///
  /// In en, this message translates to:
  /// **'Pick a status, then say where its calls go. Callers of this phone system and callers from outside can go to different places.'**
  String get forwardingRulesNote;

  /// Product key forwarding.rules_title
  ///
  /// In en, this message translates to:
  /// **'Forwarding by status'**
  String get forwardingRulesTitle;

  /// Product key forwarding.same_for_all
  ///
  /// In en, this message translates to:
  /// **'Same for all callers'**
  String get forwardingSameForAll;

  /// Product key forwarding.save
  ///
  /// In en, this message translates to:
  /// **'Save forwarding'**
  String get forwardingSave;

  /// Product key forwarding.save_failed
  ///
  /// In en, this message translates to:
  /// **'The forwarding could not be saved.'**
  String get forwardingSaveFailed;

  /// Product key forwarding.saved
  ///
  /// In en, this message translates to:
  /// **'Forwarding saved.'**
  String get forwardingSaved;

  /// Product key forwarding.send_to
  ///
  /// In en, this message translates to:
  /// **'Send the calls to'**
  String get forwardingSendTo;

  /// Product key forwarding.skip_holidays
  ///
  /// In en, this message translates to:
  /// **'Not on holidays'**
  String get forwardingSkipHolidays;

  /// Product key forwarding.status_custom_1
  ///
  /// In en, this message translates to:
  /// **'Lunch'**
  String get forwardingStatusCustom1;

  /// Product key forwarding.status_custom_2
  ///
  /// In en, this message translates to:
  /// **'Business trip'**
  String get forwardingStatusCustom2;

  /// Product key forwarding.target_busy
  ///
  /// In en, this message translates to:
  /// **'Busy signal'**
  String get forwardingTargetBusy;

  /// Product key callrules.kind_call_flow
  ///
  /// In en, this message translates to:
  /// **'Call flow'**
  String get forwardingTargetCallFlow;

  /// Product key forwarding.target_extension
  ///
  /// In en, this message translates to:
  /// **'Another extension'**
  String get forwardingTargetExtension;

  /// Product key forwarding.target_external
  ///
  /// In en, this message translates to:
  /// **'Outside number'**
  String get forwardingTargetExternal;

  /// Product key callrules.kind_fax
  ///
  /// In en, this message translates to:
  /// **'Fax box'**
  String get forwardingTargetFax;

  /// Product key forwarding.target_incomplete
  ///
  /// In en, this message translates to:
  /// **'A rule of {status} misses its extension or number.'**
  String forwardingTargetIncomplete(String status);

  /// Product key callrules.kind_ivr_menu
  ///
  /// In en, this message translates to:
  /// **'Menu'**
  String get forwardingTargetMenu;

  /// Product key forwarding.target_missing
  ///
  /// In en, this message translates to:
  /// **'Choose an extension or enter a number.'**
  String get forwardingTargetMissing;

  /// Product key forwarding.target_my_mobile
  ///
  /// In en, this message translates to:
  /// **'My mobile'**
  String get forwardingTargetMyMobile;

  /// Product key forwarding.target_none
  ///
  /// In en, this message translates to:
  /// **'Nowhere, end the call'**
  String get forwardingTargetNone;

  /// Product key callrules.kind_queue
  ///
  /// In en, this message translates to:
  /// **'Queue'**
  String get forwardingTargetQueue;

  /// Product key callrules.kind_ring_group
  ///
  /// In en, this message translates to:
  /// **'Ring group'**
  String get forwardingTargetRingGroup;

  /// Product key ivr.target_unknown
  ///
  /// In en, this message translates to:
  /// **'A destination you cannot see'**
  String get forwardingTargetUnknown;

  /// Product key forwarding.target_voicemail
  ///
  /// In en, this message translates to:
  /// **'Voicemail'**
  String get forwardingTargetVoicemail;

  /// Product key forwarding.to
  ///
  /// In en, this message translates to:
  /// **'To'**
  String get forwardingTo;

  /// Product key forwarding.until_line
  ///
  /// In en, this message translates to:
  /// **'Until {at}, then {status}'**
  String forwardingUntilLine(String at, String status);

  /// Product key forwarding.when_break
  ///
  /// In en, this message translates to:
  /// **'During breaks'**
  String get forwardingWhenBreak;

  /// Product key forwarding.when_busy
  ///
  /// In en, this message translates to:
  /// **'When busy'**
  String get forwardingWhenBusy;

  /// Product key forwarding.when_busy_hint
  ///
  /// In en, this message translates to:
  /// **'When you take no more calls or decline one.'**
  String get forwardingWhenBusyHint;

  /// Product key incoming.step4_closed
  ///
  /// In en, this message translates to:
  /// **'Outside office hours'**
  String get forwardingWhenClosed;

  /// Product key incoming.on_holidays
  ///
  /// In en, this message translates to:
  /// **'On holidays'**
  String get forwardingWhenHoliday;

  /// Product key forwarding.when_no_answer
  ///
  /// In en, this message translates to:
  /// **'When nobody answers'**
  String get forwardingWhenNoAnswer;

  /// Product key forwarding.when_no_answer_hint
  ///
  /// In en, this message translates to:
  /// **'After the ring time, or at once when no device rings.'**
  String get forwardingWhenNoAnswerHint;

  /// Product key incoming.step2_open
  ///
  /// In en, this message translates to:
  /// **'During office hours'**
  String get forwardingWhenOpen;

  /// Product key forwarding.when_times
  ///
  /// In en, this message translates to:
  /// **'On days and at times'**
  String get forwardingWhenTimes;

  /// Product key forwarding.when_unregistered
  ///
  /// In en, this message translates to:
  /// **'When no device is online'**
  String get forwardingWhenUnregistered;

  /// Product key forwarding.when_unregistered_hint
  ///
  /// In en, this message translates to:
  /// **'When none of your phones, apps or web callers is signed in.'**
  String get forwardingWhenUnregisteredHint;

  /// Product key caller.call.hold
  ///
  /// In en, this message translates to:
  /// **'Hold'**
  String get hold;

  /// Product key caller.call.keypad
  ///
  /// In en, this message translates to:
  /// **'Keypad'**
  String get keypad;

  /// Product key meet.admit
  ///
  /// In en, this message translates to:
  /// **'Admit'**
  String get knockAdmit;

  /// Product key meet.lobby_count
  ///
  /// In en, this message translates to:
  /// **'Waiting: {count}'**
  String knockCount(String count);

  /// Product key meet.deny
  ///
  /// In en, this message translates to:
  /// **'Deny'**
  String get knockDeny;

  /// Product key meet.action_failed
  ///
  /// In en, this message translates to:
  /// **'That did not work. Try again.'**
  String get knockFailed;

  /// Product key meet.join
  ///
  /// In en, this message translates to:
  /// **'Join'**
  String get knockJoin;

  /// Product key meetings.knock_more
  ///
  /// In en, this message translates to:
  /// **'{count} more are waiting'**
  String knockMore(String count);

  /// Product key meetings.knock_none
  ///
  /// In en, this message translates to:
  /// **'Nobody is waiting now'**
  String get knockNone;

  /// Product key webcaller.push.knock_title
  ///
  /// In en, this message translates to:
  /// **'Someone is waiting for your meeting'**
  String get knockNotice;

  /// Product key meetings.kind_personal
  ///
  /// In en, this message translates to:
  /// **'Personal room'**
  String get knockPersonal;

  /// Product key meetings.knock_title
  ///
  /// In en, this message translates to:
  /// **'People waiting for your meetings'**
  String get knockTitle;

  /// Product key webcaller.settings.microphone
  ///
  /// In en, this message translates to:
  /// **'Microphone'**
  String get microphone;

  /// Product key caller.call.mute
  ///
  /// In en, this message translates to:
  /// **'Mute'**
  String get mute;

  /// Product key auth.password
  ///
  /// In en, this message translates to:
  /// **'Password'**
  String get password;

  /// Product key mobile.phone.device_disabled
  ///
  /// In en, this message translates to:
  /// **'This device is switched off for calls. Ask an administrator to switch it on.'**
  String get phoneDeviceDisabled;

  /// Product key softphone.error.device_removed
  ///
  /// In en, this message translates to:
  /// **'This device was removed. Connect again to make and take calls here.'**
  String get phoneDeviceRemoved;

  /// Product key mobile.phone.no_calls
  ///
  /// In en, this message translates to:
  /// **'No calls on this device right now.'**
  String get phoneNoCalls;

  /// Product key mobile.phone.replaced
  ///
  /// In en, this message translates to:
  /// **'The phone was opened in another copy of this app.'**
  String get phoneReplaced;

  /// Product key mobile.phone.server
  ///
  /// In en, this message translates to:
  /// **'The server did not accept this device.'**
  String get phoneServerRefused;

  /// Product key app_sign_in.copy
  ///
  /// In en, this message translates to:
  /// **'Copy link'**
  String get phoneSetupCopy;

  /// Product key app_sign_in.expired
  ///
  /// In en, this message translates to:
  /// **'The setup link has expired.'**
  String get phoneSetupExpired;

  /// Product key app_sign_in.hide
  ///
  /// In en, this message translates to:
  /// **'Hide'**
  String get phoneSetupHide;

  /// Product key app_sign_in.link
  ///
  /// In en, this message translates to:
  /// **'Phone app setup link'**
  String get phoneSetupLink;

  /// Product key app_sign_in.qr
  ///
  /// In en, this message translates to:
  /// **'Phone app setup QR code'**
  String get phoneSetupQr;

  /// Product key app_sign_in.replace
  ///
  /// In en, this message translates to:
  /// **'Replace'**
  String get phoneSetupReplace;

  /// Product key app_sign_in.scan
  ///
  /// In en, this message translates to:
  /// **'Scan this code in the NeoPBX app. The link works once and expires in five minutes.'**
  String get phoneSetupScan;

  /// Product key app_sign_in.show
  ///
  /// In en, this message translates to:
  /// **'Show QR code'**
  String get phoneSetupShow;

  /// Product key app_sign_in.setup
  ///
  /// In en, this message translates to:
  /// **'Set up the phone app'**
  String get phoneSetupTitle;

  /// Product key mobile.phone.sign_in_unreadable
  ///
  /// In en, this message translates to:
  /// **'The app can\'t read its saved sign-in. Unlock the keyring, or sign in again.'**
  String get phoneSignInUnreadable;

  /// Product key mobile.push.check_battery
  ///
  /// In en, this message translates to:
  /// **'Battery saving may keep calls from ringing while NeoPBX is in the background.'**
  String get pushCheckBattery;

  /// Product key mobile.push.check_do_not_disturb
  ///
  /// In en, this message translates to:
  /// **'Do Not Disturb holds back calls. Let calls from anyone through to hear them ring.'**
  String get pushCheckDoNotDisturb;

  /// Product key mobile.push.check_full_screen
  ///
  /// In en, this message translates to:
  /// **'Calls cannot fill the screen while the phone is locked.'**
  String get pushCheckFullScreen;

  /// Product key mobile.push.check_microphone
  ///
  /// In en, this message translates to:
  /// **'The microphone is off for NeoPBX. The other side cannot hear you.'**
  String get pushCheckMicrophone;

  /// Product key mobile.push.check_notifications
  ///
  /// In en, this message translates to:
  /// **'Notifications are off for NeoPBX. Calls may not show while the app is closed.'**
  String get pushCheckNotifications;

  /// Product key mobile.push.checks_ok
  ///
  /// In en, this message translates to:
  /// **'Nothing on this phone keeps calls from ringing.'**
  String get pushChecksOk;

  /// Product key mobile.push.checks_text
  ///
  /// In en, this message translates to:
  /// **'Check that calls reach this phone while NeoPBX is closed.'**
  String get pushChecksText;

  /// Product key mobile.push.checks_title
  ///
  /// In en, this message translates to:
  /// **'Calls when the app is closed'**
  String get pushChecksTitle;

  /// Product key mobile.push.ended_offline
  ///
  /// In en, this message translates to:
  /// **'The call ended while this phone was offline.'**
  String get pushEndedOffline;

  /// Product key mobile.push.new_fax
  ///
  /// In en, this message translates to:
  /// **'New fax'**
  String get pushNewFax;

  /// Product key mobile.push.new_voicemail
  ///
  /// In en, this message translates to:
  /// **'New voicemail'**
  String get pushNewVoicemail;

  /// Product key mobile.push.only_while_open
  ///
  /// In en, this message translates to:
  /// **'This build has no push service, so calls arrive only while NeoPBX is open.'**
  String get pushOnlyWhileOpen;

  /// Product key mobile.push.provisional_caller
  ///
  /// In en, this message translates to:
  /// **'NeoPBX call'**
  String get pushProvisionalCaller;

  /// Product key mobile.push.test_button
  ///
  /// In en, this message translates to:
  /// **'Send a test call to this phone'**
  String get pushTestButton;

  /// Product key mobile.push.test_call_name
  ///
  /// In en, this message translates to:
  /// **'NeoPBX test call'**
  String get pushTestCallName;

  /// Product key mobile.push.test_lost
  ///
  /// In en, this message translates to:
  /// **'The test call left the phone system but did not reach this phone. Check the points above.'**
  String get pushTestLost;

  /// Product key mobile.push.test_rang
  ///
  /// In en, this message translates to:
  /// **'The test call rang on this phone.'**
  String get pushTestRang;

  /// Product key mobile.push.test_refused
  ///
  /// In en, this message translates to:
  /// **'The push service refused the test call. Ask your administrator to check the push relay.'**
  String get pushTestRefused;

  /// Product key mobile.push.test_sent
  ///
  /// In en, this message translates to:
  /// **'Close the app or lock the phone now. The test call rings in 10 seconds.'**
  String get pushTestSent;

  /// Product key mobile.push.test_unknown
  ///
  /// In en, this message translates to:
  /// **'The phone system cannot say what became of the test call.'**
  String get pushTestUnknown;

  /// Product key mobile.push.test_waiting
  ///
  /// In en, this message translates to:
  /// **'The test call is on its way.'**
  String get pushTestWaiting;

  /// Product key queues.action_failed
  ///
  /// In en, this message translates to:
  /// **'That did not work. Try again.'**
  String get queuesActionFailed;

  /// Product key queues.end_break
  ///
  /// In en, this message translates to:
  /// **'End break'**
  String get queuesEndBreak;

  /// Product key queues.log_in_all
  ///
  /// In en, this message translates to:
  /// **'Log into all'**
  String get queuesLogInAll;

  /// Product key queues.log_out_all
  ///
  /// In en, this message translates to:
  /// **'Log out of all'**
  String get queuesLogOutAll;

  /// Product key queues.logged_in
  ///
  /// In en, this message translates to:
  /// **'Logged in'**
  String get queuesLoggedIn;

  /// Product key queues.logged_in_to
  ///
  /// In en, this message translates to:
  /// **'Logged into {name}'**
  String queuesLoggedInTo(String name);

  /// Product key queues.mine_failed
  ///
  /// In en, this message translates to:
  /// **'Your queues could not be loaded.'**
  String get queuesMineFailed;

  /// Product key queues.on_break_since
  ///
  /// In en, this message translates to:
  /// **'On a break since'**
  String get queuesOnBreakSince;

  /// Product key queues.state_available
  ///
  /// In en, this message translates to:
  /// **'Free'**
  String get queuesStateAvailable;

  /// Product key queues.state_busy
  ///
  /// In en, this message translates to:
  /// **'On a call'**
  String get queuesStateBusy;

  /// Product key queues.state_logged_out
  ///
  /// In en, this message translates to:
  /// **'Logged out'**
  String get queuesStateLoggedOut;

  /// Product key queues.state_on_break
  ///
  /// In en, this message translates to:
  /// **'On a break'**
  String get queuesStateOnBreak;

  /// Product key queues.state_ringing
  ///
  /// In en, this message translates to:
  /// **'Ringing'**
  String get queuesStateRinging;

  /// Product key queues.state_wrap_up
  ///
  /// In en, this message translates to:
  /// **'Wrapping up'**
  String get queuesStateWrapUp;

  /// Product key queues.take_break
  ///
  /// In en, this message translates to:
  /// **'Take a break'**
  String get queuesTakeBreak;

  /// Product key server.nav.my_queues
  ///
  /// In en, this message translates to:
  /// **'My queues'**
  String get queuesTitle;

  /// Product key common.read_only_page
  ///
  /// In en, this message translates to:
  /// **'You can view this page but not change it.'**
  String get readOnlyPage;

  /// Product key mobile.recent.add_contact
  ///
  /// In en, this message translates to:
  /// **'Add to contacts'**
  String get recentAddContact;

  /// Product key webcaller.history.all
  ///
  /// In en, this message translates to:
  /// **'All'**
  String get recentAll;

  /// Product key webcaller.history.call_back
  ///
  /// In en, this message translates to:
  /// **'Call back'**
  String get recentCallBack;

  /// Product key mobile.recent.contacts_denied
  ///
  /// In en, this message translates to:
  /// **'Allow contacts in the phone\'s settings to save this number.'**
  String get recentContactsDenied;

  /// Product key mobile.recent.copy_number
  ///
  /// In en, this message translates to:
  /// **'Copy number'**
  String get recentCopyNumber;

  /// Product key calls.detail_failed
  ///
  /// In en, this message translates to:
  /// **'The call\'s details could not be loaded.'**
  String get recentDetailFailed;

  /// Product key mobile.recent.earpiece
  ///
  /// In en, this message translates to:
  /// **'Earpiece'**
  String get recentEarpiece;

  /// Product key webcaller.history.elsewhere
  ///
  /// In en, this message translates to:
  /// **'Answered by someone else'**
  String get recentElsewhere;

  /// Product key mobile.recent.empty_incoming
  ///
  /// In en, this message translates to:
  /// **'No incoming calls.'**
  String get recentEmptyIncoming;

  /// Product key mobile.recent.empty_missed
  ///
  /// In en, this message translates to:
  /// **'No missed calls.'**
  String get recentEmptyMissed;

  /// Product key mobile.recent.empty_outgoing
  ///
  /// In en, this message translates to:
  /// **'No outgoing calls.'**
  String get recentEmptyOutgoing;

  /// Product key mobile.recent.empty_text
  ///
  /// In en, this message translates to:
  /// **'Calls you make and take on any of your devices show up here.'**
  String get recentEmptyText;

  /// Product key mobile.recent.empty_title
  ///
  /// In en, this message translates to:
  /// **'No calls yet'**
  String get recentEmptyTitle;

  /// Product key mobile.recent.fact_call
  ///
  /// In en, this message translates to:
  /// **'Call'**
  String get recentFactCall;

  /// Product key home.col_device
  ///
  /// In en, this message translates to:
  /// **'Device'**
  String get recentFactDevice;

  /// Product key recordings.fact_duration
  ///
  /// In en, this message translates to:
  /// **'Length'**
  String get recentFactLength;

  /// Product key presence.line
  ///
  /// In en, this message translates to:
  /// **'Line'**
  String get recentFactLine;

  /// Product key mobile.recent.fact_quality
  ///
  /// In en, this message translates to:
  /// **'Quality'**
  String get recentFactQuality;

  /// Product key mobile.recent.fact_queue
  ///
  /// In en, this message translates to:
  /// **'Queue'**
  String get recentFactQueue;

  /// Product key meetings.field_when
  ///
  /// In en, this message translates to:
  /// **'When'**
  String get recentFactWhen;

  /// Product key calls.help_line
  ///
  /// In en, this message translates to:
  /// **'Help line'**
  String get recentHelpLine;

  /// Product key webcaller.history.hidden_number
  ///
  /// In en, this message translates to:
  /// **'Hidden number'**
  String get recentHiddenNumber;

  /// Product key webcaller.history.incoming
  ///
  /// In en, this message translates to:
  /// **'Incoming'**
  String get recentIncoming;

  /// Product key webcaller.history.load_failed
  ///
  /// In en, this message translates to:
  /// **'The calls could not be loaded.'**
  String get recentLoadFailed;

  /// Product key mobile.recent.load_more
  ///
  /// In en, this message translates to:
  /// **'Load more'**
  String get recentLoadMore;

  /// Product key webcaller.history.missed
  ///
  /// In en, this message translates to:
  /// **'Missed'**
  String get recentMissed;

  /// Product key mobile.recent.missed_as_fax
  ///
  /// In en, this message translates to:
  /// **'Missed call, sounded like a fax machine'**
  String get recentMissedAsFax;

  /// Product key mobile.recent.no_extension
  ///
  /// In en, this message translates to:
  /// **'Your account has no extension yet.'**
  String get recentNoExtension;

  /// Product key mobile.recent.open_dial_pad
  ///
  /// In en, this message translates to:
  /// **'Open the dial pad'**
  String get recentOpenDialPad;

  /// Product key webcaller.history.outgoing
  ///
  /// In en, this message translates to:
  /// **'Outgoing'**
  String get recentOutgoing;

  /// Product key mobile.recent.pause
  ///
  /// In en, this message translates to:
  /// **'Pause'**
  String get recentPause;

  /// Product key voicemail.play
  ///
  /// In en, this message translates to:
  /// **'Play'**
  String get recentPlay;

  /// Product key recordings.player_failed
  ///
  /// In en, this message translates to:
  /// **'The audio could not be played.'**
  String get recentPlayerFailed;

  /// Product key mobile.recent.position
  ///
  /// In en, this message translates to:
  /// **'Position'**
  String get recentPosition;

  /// Product key mobile.recent.recording_forbidden
  ///
  /// In en, this message translates to:
  /// **'You cannot listen to recordings on this server.'**
  String get recentRecordingForbidden;

  /// Product key mobile.recent.recording_processing
  ///
  /// In en, this message translates to:
  /// **'The recording is being prepared.'**
  String get recentRecordingProcessing;

  /// Product key audit.target_recording
  ///
  /// In en, this message translates to:
  /// **'Recording'**
  String get recentRecordingTitle;

  /// Product key mobile.recent.saved_contact
  ///
  /// In en, this message translates to:
  /// **'Saved to contacts'**
  String get recentSavedContact;

  /// Product key speech.speaker_channel
  ///
  /// In en, this message translates to:
  /// **'Speaker {channel}'**
  String recentSpeakerChannel(String channel);

  /// Product key speech.summary_title
  ///
  /// In en, this message translates to:
  /// **'Summary'**
  String get recentSummaryTitle;

  /// Product key speech.make_transcript
  ///
  /// In en, this message translates to:
  /// **'Transcribe'**
  String get recentTranscribe;

  /// Product key speech.transcript_load_failed
  ///
  /// In en, this message translates to:
  /// **'The transcript could not be loaded.'**
  String get recentTranscriptLoadFailed;

  /// Product key speech.transcript_none
  ///
  /// In en, this message translates to:
  /// **'There is no transcript.'**
  String get recentTranscriptNone;

  /// Product key speech.transcript_pending
  ///
  /// In en, this message translates to:
  /// **'The transcript is being made.'**
  String get recentTranscriptPending;

  /// Product key speech.transcript_silent
  ///
  /// In en, this message translates to:
  /// **'Nobody spoke in it.'**
  String get recentTranscriptSilent;

  /// Product key speech.transcript_title
  ///
  /// In en, this message translates to:
  /// **'Transcript'**
  String get recentTranscriptTitle;

  /// Product key caller.call.record
  ///
  /// In en, this message translates to:
  /// **'Record'**
  String get record;

  /// Product key recordings.action_failed
  ///
  /// In en, this message translates to:
  /// **'That did not work. Try again.'**
  String get recordingsActionFailed;

  /// Product key recordings.sheet_title
  ///
  /// In en, this message translates to:
  /// **'{from} to {to}'**
  String recordingsBetween(String from, String to);

  /// Product key recordings.delete
  ///
  /// In en, this message translates to:
  /// **'Delete'**
  String get recordingsDelete;

  /// Product key recordings.delete_confirm
  ///
  /// In en, this message translates to:
  /// **'The recording is deleted on the server and in the archive. This cannot be undone.'**
  String get recordingsDeleteConfirm;

  /// Product key recordings.delete_title
  ///
  /// In en, this message translates to:
  /// **'Delete this recording?'**
  String get recordingsDeleteTitle;

  /// Product key recordings.empty
  ///
  /// In en, this message translates to:
  /// **'No call has been recorded yet.'**
  String get recordingsEmpty;

  /// Product key recordings.list_failed
  ///
  /// In en, this message translates to:
  /// **'The recordings could not be loaded.'**
  String get recordingsLoadFailed;

  /// Product key recordings.missing_all
  ///
  /// In en, this message translates to:
  /// **'{party}: not recorded'**
  String recordingsMissingAll(String party);

  /// Product key recordings.missing_from
  ///
  /// In en, this message translates to:
  /// **'{party}: not recorded from {from} on'**
  String recordingsMissingFrom(String from, String party);

  /// Product key recordings.missing_range
  ///
  /// In en, this message translates to:
  /// **'{party}: not recorded from {from} to {to}'**
  String recordingsMissingRange(String from, String party, String to);

  /// Product key recordings.missing_until
  ///
  /// In en, this message translates to:
  /// **'{party}: not recorded until {to}'**
  String recordingsMissingUntil(String party, String to);

  /// Product key recordings.not_playable
  ///
  /// In en, this message translates to:
  /// **'This recording has no file to play.'**
  String get recordingsNotPlayable;

  /// Product key server.nav.recordings
  ///
  /// In en, this message translates to:
  /// **'Recordings'**
  String get recordingsTitle;

  /// Product key auth.recovery_code
  ///
  /// In en, this message translates to:
  /// **'Recovery code'**
  String get recoveryCode;

  /// Product key common.refresh
  ///
  /// In en, this message translates to:
  /// **'Refresh'**
  String get refresh;

  /// Product key actions.retry
  ///
  /// In en, this message translates to:
  /// **'Retry'**
  String get retry;

  /// Product key webcaller.contacts.save
  ///
  /// In en, this message translates to:
  /// **'Save'**
  String get save;

  /// Product key app_sign_in.sessions
  ///
  /// In en, this message translates to:
  /// **'App sessions'**
  String get sessionsAppHeading;

  /// Product key mobile.settings.sessions_browser_heading
  ///
  /// In en, this message translates to:
  /// **'Browser sessions'**
  String get sessionsBrowserHeading;

  /// Product key mobile.settings.sessions_browser_web_only
  ///
  /// In en, this message translates to:
  /// **'Browser sessions can only be viewed and ended in the web console.'**
  String get sessionsBrowserWebOnly;

  /// Product key sessions.empty
  ///
  /// In en, this message translates to:
  /// **'No sessions.'**
  String get sessionsEmpty;

  /// Product key sessions.end
  ///
  /// In en, this message translates to:
  /// **'End'**
  String get sessionsEnd;

  /// Product key sessions.end_failed
  ///
  /// In en, this message translates to:
  /// **'Could not end the session.'**
  String get sessionsEndFailed;

  /// Product key mobile.settings.sessions_end_this_phone
  ///
  /// In en, this message translates to:
  /// **'This signs this phone out of this phone system. You can sign in again later.'**
  String get sessionsEndThisPhone;

  /// Product key sessions.last_seen
  ///
  /// In en, this message translates to:
  /// **'Last seen: {time}'**
  String sessionsLastSeen(String time);

  /// Product key sessions.load_failed
  ///
  /// In en, this message translates to:
  /// **'Could not load the sessions.'**
  String get sessionsLoadFailed;

  /// Product key sessions.own_note
  ///
  /// In en, this message translates to:
  /// **'Where your account is signed in now.'**
  String get sessionsOwnNote;

  /// Product key sessions.sign_out_everywhere
  ///
  /// In en, this message translates to:
  /// **'Sign out everywhere…'**
  String get sessionsSignOutEverywhere;

  /// Product key sessions.sign_out_everywhere_confirm
  ///
  /// In en, this message translates to:
  /// **'Every session of your account ends, this one too. You then sign in again.'**
  String get sessionsSignOutEverywhereConfirm;

  /// Product key sessions.started_at
  ///
  /// In en, this message translates to:
  /// **'Signed in {date}'**
  String sessionsStartedAt(String date);

  /// Product key sessions.started_from
  ///
  /// In en, this message translates to:
  /// **'Signed in {date} from {ip}'**
  String sessionsStartedFrom(String date, String ip);

  /// Product key sessions.title
  ///
  /// In en, this message translates to:
  /// **'Sessions'**
  String get sessionsTitle;

  /// Product key sessions.unknown_device
  ///
  /// In en, this message translates to:
  /// **'Unknown browser'**
  String get sessionsUnknownDevice;

  /// Product key mobile.settings.about
  ///
  /// In en, this message translates to:
  /// **'About'**
  String get settingsAbout;

  /// Product key webcaller.settings.allow_notifications
  ///
  /// In en, this message translates to:
  /// **'Allow notifications'**
  String get settingsAllowNotifications;

  /// Product key mobile.settings.app_lock
  ///
  /// In en, this message translates to:
  /// **'App lock'**
  String get settingsAppLock;

  /// Product key mobile.settings.app_lock_15m
  ///
  /// In en, this message translates to:
  /// **'15 minutes'**
  String get settingsAppLock15m;

  /// Product key mobile.settings.app_lock_1m
  ///
  /// In en, this message translates to:
  /// **'1 minute'**
  String get settingsAppLock1m;

  /// Product key mobile.settings.app_lock_30m
  ///
  /// In en, this message translates to:
  /// **'30 minutes'**
  String get settingsAppLock30m;

  /// Product key mobile.settings.app_lock_5m
  ///
  /// In en, this message translates to:
  /// **'5 minutes'**
  String get settingsAppLock5m;

  /// Product key mobile.settings.app_lock_after
  ///
  /// In en, this message translates to:
  /// **'Lock after'**
  String get settingsAppLockAfter;

  /// Product key mobile.settings.app_lock_hint
  ///
  /// In en, this message translates to:
  /// **'Locks opening the app with fingerprint, face or the phone’s screen lock, and hides content in the app switcher. Incoming calls and notifications still appear.'**
  String get settingsAppLockHint;

  /// Product key mobile.settings.app_lock_immediately
  ///
  /// In en, this message translates to:
  /// **'Immediately'**
  String get settingsAppLockImmediately;

  /// Product key mobile.settings.app_lock_unavailable
  ///
  /// In en, this message translates to:
  /// **'Set up fingerprint, face unlock or a screen lock in the phone settings first.'**
  String get settingsAppLockUnavailable;

  /// Product key mobile.settings.app_locked_reason
  ///
  /// In en, this message translates to:
  /// **'Unlock NeoPBX'**
  String get settingsAppLockedReason;

  /// Product key mobile.settings.app_locked_title
  ///
  /// In en, this message translates to:
  /// **'NeoPBX is locked'**
  String get settingsAppLockedTitle;

  /// Product key mobile.settings.app_unlock
  ///
  /// In en, this message translates to:
  /// **'Unlock'**
  String get settingsAppUnlock;

  /// Product key mobile.settings.appearance
  ///
  /// In en, this message translates to:
  /// **'Appearance'**
  String get settingsAppearance;

  /// Product key mobile.settings.call_waiting
  ///
  /// In en, this message translates to:
  /// **'Call waiting'**
  String get settingsCallWaiting;

  /// Product key mobile.settings.calls
  ///
  /// In en, this message translates to:
  /// **'Calls'**
  String get settingsCalls;

  /// Product key mobile.settings.close
  ///
  /// In en, this message translates to:
  /// **'Close settings'**
  String get settingsClose;

  /// Product key mobile.settings.default_route
  ///
  /// In en, this message translates to:
  /// **'Default audio route'**
  String get settingsDefaultRoute;

  /// Product key mobile.settings.device_offline
  ///
  /// In en, this message translates to:
  /// **'Offline'**
  String get settingsDeviceOffline;

  /// Product key mobile.settings.device_online
  ///
  /// In en, this message translates to:
  /// **'Online'**
  String get settingsDeviceOnline;

  /// Product key mobile.settings.devices_empty
  ///
  /// In en, this message translates to:
  /// **'No registered devices.'**
  String get settingsDevicesEmpty;

  /// Product key mobile.settings.devices_heading
  ///
  /// In en, this message translates to:
  /// **'Registered devices'**
  String get settingsDevicesHeading;

  /// Product key mobile.settings.devices_no_permission
  ///
  /// In en, this message translates to:
  /// **'Only administrators can list the devices on this phone system.'**
  String get settingsDevicesNoPermission;

  /// Product key mobile.settings.diagnostics
  ///
  /// In en, this message translates to:
  /// **'Save diagnostics'**
  String get settingsDiagnostics;

  /// Product key mobile.settings.diagnostics_failed
  ///
  /// In en, this message translates to:
  /// **'Could not save the diagnostics file.'**
  String get settingsDiagnosticsFailed;

  /// Product key mobile.settings.diagnostics_hint
  ///
  /// In en, this message translates to:
  /// **'Writes a file without tokens, phone numbers or names.'**
  String get settingsDiagnosticsHint;

  /// Product key mobile.settings.diagnostics_saved
  ///
  /// In en, this message translates to:
  /// **'Diagnostics saved to {path}.'**
  String settingsDiagnosticsSaved(String path);

  /// Product key mobile.settings.diagnostics_send
  ///
  /// In en, this message translates to:
  /// **'If a call went wrong, save this right after it and send the file to the person who runs your phone system.'**
  String get settingsDiagnosticsSend;

  /// Product key mobile.settings.forwarding
  ///
  /// In en, this message translates to:
  /// **'Forwarding'**
  String get settingsForwarding;

  /// Product key mobile.settings.forwarding_title
  ///
  /// In en, this message translates to:
  /// **'Status and forwarding'**
  String get settingsForwardingTitle;

  /// Product key mobile.settings.gallery
  ///
  /// In en, this message translates to:
  /// **'Component gallery'**
  String get settingsGallery;

  /// Product key mobile.settings.input_level
  ///
  /// In en, this message translates to:
  /// **'Input level'**
  String get settingsInputLevel;

  /// Product key mobile.settings.language
  ///
  /// In en, this message translates to:
  /// **'Language'**
  String get settingsLanguage;

  /// Product key mobile.settings.licences
  ///
  /// In en, this message translates to:
  /// **'Licences'**
  String get settingsLicences;

  /// Product key mobile.settings.licences_notices
  ///
  /// In en, this message translates to:
  /// **'Third-party notices'**
  String get settingsLicencesNotices;

  /// Product key mobile.settings.licences_packages
  ///
  /// In en, this message translates to:
  /// **'Packages'**
  String get settingsLicencesPackages;

  /// Product key mobile.settings.move_down
  ///
  /// In en, this message translates to:
  /// **'Move down'**
  String get settingsMoveDown;

  /// Product key mobile.settings.move_up
  ///
  /// In en, this message translates to:
  /// **'Move up'**
  String get settingsMoveUp;

  /// Product key mobile.settings.noise_default
  ///
  /// In en, this message translates to:
  /// **'Noise suppression by default'**
  String get settingsNoiseDefault;

  /// Product key webcaller.settings.notifications
  ///
  /// In en, this message translates to:
  /// **'Notifications'**
  String get settingsNotifications;

  /// Product key mobile.settings.notify_calls
  ///
  /// In en, this message translates to:
  /// **'Incoming calls'**
  String get settingsNotifyCalls;

  /// Product key mobile.settings.notify_fax
  ///
  /// In en, this message translates to:
  /// **'Faxes'**
  String get settingsNotifyFax;

  /// Product key mobile.settings.notify_hide_preview
  ///
  /// In en, this message translates to:
  /// **'Hide sender and message text'**
  String get settingsNotifyHidePreview;

  /// Product key mobile.settings.notify_hide_preview_hint
  ///
  /// In en, this message translates to:
  /// **'Shows only NeoPBX and New message, without quick reply.'**
  String get settingsNotifyHidePreviewHint;

  /// Product key meetings.list_heading
  ///
  /// In en, this message translates to:
  /// **'Meetings'**
  String get settingsNotifyMeetings;

  /// Product key mobile.settings.notify_messages
  ///
  /// In en, this message translates to:
  /// **'Messages'**
  String get settingsNotifyMessages;

  /// Product key mobile.settings.notify_missed
  ///
  /// In en, this message translates to:
  /// **'Missed calls'**
  String get settingsNotifyMissed;

  /// Product key mobile.settings.notify_ongoing
  ///
  /// In en, this message translates to:
  /// **'Ongoing calls'**
  String get settingsNotifyOngoing;

  /// Product key mobile.settings.notify_permission_off
  ///
  /// In en, this message translates to:
  /// **'Notifications are off in the phone settings.'**
  String get settingsNotifyPermissionOff;

  /// Product key mobile.settings.notify_voicemail
  ///
  /// In en, this message translates to:
  /// **'Voicemail'**
  String get settingsNotifyVoicemail;

  /// Product key mobile.settings.open_phone_settings
  ///
  /// In en, this message translates to:
  /// **'Open phone settings'**
  String get settingsOpenPhoneSettings;

  /// Product key softphone.microphone.unknown
  ///
  /// In en, this message translates to:
  /// **'Not asked yet'**
  String get settingsPermissionDefault;

  /// Product key softphone.microphone.denied
  ///
  /// In en, this message translates to:
  /// **'Blocked'**
  String get settingsPermissionDenied;

  /// Product key softphone.microphone.granted
  ///
  /// In en, this message translates to:
  /// **'Allowed'**
  String get settingsPermissionGranted;

  /// Product key mobile.settings.phone_call_list
  ///
  /// In en, this message translates to:
  /// **'Show calls in the phone’s own call list'**
  String get settingsPhoneCallList;

  /// Product key mobile.settings.phone_system_active
  ///
  /// In en, this message translates to:
  /// **'Dial pad calls from here'**
  String get settingsPhoneSystemActive;

  /// Product key mobile.settings.phone_system_name
  ///
  /// In en, this message translates to:
  /// **'Name on this phone'**
  String get settingsPhoneSystemName;

  /// Product key mobile.settings.phone_system_rename
  ///
  /// In en, this message translates to:
  /// **'Rename'**
  String get settingsPhoneSystemRename;

  /// Product key mobile.settings.phone_system_rename_title
  ///
  /// In en, this message translates to:
  /// **'Rename phone system'**
  String get settingsPhoneSystemRenameTitle;

  /// Product key webcaller.settings.play_tone
  ///
  /// In en, this message translates to:
  /// **'Play the ring tone'**
  String get settingsPlayTone;

  /// Product key mobile.settings.remove
  ///
  /// In en, this message translates to:
  /// **'Remove from this phone'**
  String get settingsRemove;

  /// Product key mobile.settings.remove_emergency
  ///
  /// In en, this message translates to:
  /// **'An emergency call is up. Hang up first.'**
  String get settingsRemoveEmergency;

  /// Product key mobile.settings.remove_text
  ///
  /// In en, this message translates to:
  /// **'The app signs out and forgets this phone system. You can add it again later.'**
  String get settingsRemoveText;

  /// Product key mobile.settings.remove_title
  ///
  /// In en, this message translates to:
  /// **'Remove {name}?'**
  String settingsRemoveTitle(String name);

  /// Product key webcaller.settings.ring_tone
  ///
  /// In en, this message translates to:
  /// **'Ring tone'**
  String get settingsRingTone;

  /// Product key mobile.settings.ring_tone_system
  ///
  /// In en, this message translates to:
  /// **'Phone’s default'**
  String get settingsRingToneSystem;

  /// Product key mobile.settings.route_bluetooth
  ///
  /// In en, this message translates to:
  /// **'Bluetooth or headset'**
  String get settingsRouteBluetooth;

  /// Product key mobile.settings.route_earpiece
  ///
  /// In en, this message translates to:
  /// **'Phone'**
  String get settingsRouteEarpiece;

  /// Product key mobile.settings.route_speaker
  ///
  /// In en, this message translates to:
  /// **'Speaker'**
  String get settingsRouteSpeaker;

  /// Product key mobile.settings.run_setup
  ///
  /// In en, this message translates to:
  /// **'Run setup again'**
  String get settingsRunSetup;

  /// Product key mobile.settings.same_as_phone
  ///
  /// In en, this message translates to:
  /// **'Same as the phone'**
  String get settingsSameAsPhone;

  /// Product key mobile.settings.security
  ///
  /// In en, this message translates to:
  /// **'Security'**
  String get settingsSecurity;

  /// Product key mobile.settings.server_version
  ///
  /// In en, this message translates to:
  /// **'{name}: server {version}'**
  String settingsServerVersion(String name, String version);

  /// Product key mobile.settings.server_version_unknown
  ///
  /// In en, this message translates to:
  /// **'{name}: version unavailable'**
  String settingsServerVersionUnknown(String name);

  /// Product key mobile.settings.sessions_and_devices
  ///
  /// In en, this message translates to:
  /// **'Sessions and devices'**
  String get settingsSessionsAndDevices;

  /// Product key mobile.settings.sessions_this_phone
  ///
  /// In en, this message translates to:
  /// **'This phone'**
  String get settingsSessionsThisPhone;

  /// Product key mobile.settings.sign_in_again
  ///
  /// In en, this message translates to:
  /// **'Sign in again'**
  String get settingsSignInAgain;

  /// Product key mobile.settings.sign_out_after_call
  ///
  /// In en, this message translates to:
  /// **'Signs out when the call ends.'**
  String get settingsSignOutAfterCall;

  /// Product key mobile.settings.sign_out_not_deleted
  ///
  /// In en, this message translates to:
  /// **'Signed out. The saved sign-in could not be deleted from this device yet. NeoPBX tries again.'**
  String get settingsSignOutNotDeleted;

  /// Product key mobile.settings.sign_out_phone
  ///
  /// In en, this message translates to:
  /// **'Sign out of this phone'**
  String get settingsSignOutPhone;

  /// Product key mobile.settings.sign_out_phone_confirm
  ///
  /// In en, this message translates to:
  /// **'You will stop getting calls from {name} on this phone until you sign in again.'**
  String settingsSignOutPhoneConfirm(String name);

  /// Product key mobile.settings.smart_paste
  ///
  /// In en, this message translates to:
  /// **'Smart paste'**
  String get settingsSmartPaste;

  /// Product key mobile.settings.smart_paste_hint
  ///
  /// In en, this message translates to:
  /// **'Offer to call or paste when the clipboard holds a phone number.'**
  String get settingsSmartPasteHint;

  /// Product key mobile.settings.stay_signed_in
  ///
  /// In en, this message translates to:
  /// **'Stay signed in'**
  String get settingsStaySignedIn;

  /// Product key webcaller.settings.stop_test
  ///
  /// In en, this message translates to:
  /// **'Stop'**
  String get settingsStopTest;

  /// Product key webcaller.settings.test_mic
  ///
  /// In en, this message translates to:
  /// **'Test the microphone'**
  String get settingsTestMic;

  /// Product key webcaller.settings.test_speaker
  ///
  /// In en, this message translates to:
  /// **'Play a test tone'**
  String get settingsTestSpeaker;

  /// Product key mobile.settings.title
  ///
  /// In en, this message translates to:
  /// **'Settings'**
  String get settingsTitle;

  /// Product key webcaller.settings.tone_bright
  ///
  /// In en, this message translates to:
  /// **'Bright'**
  String get settingsToneBright;

  /// Product key webcaller.settings.tone_chord
  ///
  /// In en, this message translates to:
  /// **'Chord'**
  String get settingsToneChord;

  /// Product key webcaller.settings.tone_classic
  ///
  /// In en, this message translates to:
  /// **'Classic'**
  String get settingsToneClassic;

  /// Product key webcaller.settings.tone_soft
  ///
  /// In en, this message translates to:
  /// **'Soft'**
  String get settingsToneSoft;

  /// Product key mobile.settings.version
  ///
  /// In en, this message translates to:
  /// **'Version {version}'**
  String settingsVersion(String version);

  /// Product key mobile.settings.vibration
  ///
  /// In en, this message translates to:
  /// **'Vibration'**
  String get settingsVibration;

  /// Product key mobile.setup.audio_text
  ///
  /// In en, this message translates to:
  /// **'Say something. The bar moves when the microphone hears you.'**
  String get setupAudioText;

  /// Product key mobile.setup.audio_title
  ///
  /// In en, this message translates to:
  /// **'Test your audio'**
  String get setupAudioTitle;

  /// Product key mobile.setup.mic_allow
  ///
  /// In en, this message translates to:
  /// **'Allow microphone'**
  String get setupMicAllow;

  /// Product key mobile.setup.mic_allowed
  ///
  /// In en, this message translates to:
  /// **'Microphone allowed.'**
  String get setupMicAllowed;

  /// Product key mobile.setup.mic_text
  ///
  /// In en, this message translates to:
  /// **'NeoPBX needs the microphone to make and take calls. Audio is only sent while a call is up.'**
  String get setupMicText;

  /// Product key mobile.setup.notifications_allowed
  ///
  /// In en, this message translates to:
  /// **'Notifications allowed.'**
  String get setupNotificationsAllowed;

  /// Product key mobile.setup.notifications_text
  ///
  /// In en, this message translates to:
  /// **'NeoPBX uses notifications to tell you about incoming calls, messages and voicemail.'**
  String get setupNotificationsText;

  /// Product key mobile.setup.play_test_sound
  ///
  /// In en, this message translates to:
  /// **'Play a test sound'**
  String get setupPlayTestSound;

  /// Product key mobile.setup.skip
  ///
  /// In en, this message translates to:
  /// **'Skip'**
  String get setupSkip;

  /// Product key mobile.setup.start
  ///
  /// In en, this message translates to:
  /// **'Start'**
  String get setupStart;

  /// Product key mobile.setup.step
  ///
  /// In en, this message translates to:
  /// **'Step {current} of {total}'**
  String setupStep(String current, String total);

  /// Product key mobile.setup.system_text
  ///
  /// In en, this message translates to:
  /// **'Calls from the dial pad go through this phone system. You can add another one later in Settings.'**
  String get setupSystemText;

  /// Product key mobile.setup.system_title
  ///
  /// In en, this message translates to:
  /// **'Choose your phone system'**
  String get setupSystemTitle;

  /// Product key auth.sign_in
  ///
  /// In en, this message translates to:
  /// **'Sign in'**
  String get signIn;

  /// Product key mobile.sign_in.address_not_allowed
  ///
  /// In en, this message translates to:
  /// **'This phone system cannot be reached from your address.'**
  String get signInAddressNotAllowed;

  /// Product key mobile.sign_in.code
  ///
  /// In en, this message translates to:
  /// **'Code'**
  String get signInCode;

  /// Product key mobile.sign_in.code_text
  ///
  /// In en, this message translates to:
  /// **'Open your authenticator app and enter the six digits it shows for this phone system.'**
  String get signInCodeText;

  /// Product key mobile.sign_in.code_title
  ///
  /// In en, this message translates to:
  /// **'Enter the code'**
  String get signInCodeTitle;

  /// Product key mobile.sign_in.enrol_account_note
  ///
  /// In en, this message translates to:
  /// **'Make sure you trust this phone system before continuing. It will sign this phone into the account that created the code.'**
  String get signInEnrolAccountNote;

  /// Product key mobile.sign_in.enrol_camera_denied
  ///
  /// In en, this message translates to:
  /// **'Allow camera access in your phone settings to scan a QR code, or import a setup file instead.'**
  String get signInEnrolCameraDenied;

  /// Product key mobile.sign_in.enrol_camera_unavailable
  ///
  /// In en, this message translates to:
  /// **'No camera is available on this device. Import a setup file instead.'**
  String get signInEnrolCameraUnavailable;

  /// Product key mobile.sign_in.enrol_confirm
  ///
  /// In en, this message translates to:
  /// **'Sign in to this phone system'**
  String get signInEnrolConfirm;

  /// Product key mobile.sign_in.enrol_expired
  ///
  /// In en, this message translates to:
  /// **'This setup code has expired or was already used. Make a new one in the web console and try again.'**
  String get signInEnrolExpired;

  /// Product key mobile.sign_in.enrol_invalid
  ///
  /// In en, this message translates to:
  /// **'That setup code or file is not valid.'**
  String get signInEnrolInvalid;

  /// Product key mobile.sign_in.enrol_replace_note
  ///
  /// In en, this message translates to:
  /// **'This phone already has {account} on this phone system. Continuing replaces that sign-in.'**
  String signInEnrolReplaceNote(String account);

  /// Product key mobile.sign_in.enrol_server
  ///
  /// In en, this message translates to:
  /// **'Phone system: {host}'**
  String signInEnrolServer(String host);

  /// Product key mobile.sign_in.enrol_title
  ///
  /// In en, this message translates to:
  /// **'Confirm setup'**
  String get signInEnrolTitle;

  /// Product key mobile.sign_in.error_unknown
  ///
  /// In en, this message translates to:
  /// **'Something went wrong. Try again.'**
  String get signInErrorUnknown;

  /// Product key mobile.sign_in.import_file
  ///
  /// In en, this message translates to:
  /// **'Import setup file'**
  String get signInImportFile;

  /// Product key mobile.sign_in.invite_account
  ///
  /// In en, this message translates to:
  /// **'Account: {name} ({username})'**
  String signInInviteAccount(String name, String username);

  /// Product key mobile.sign_in.invite_invalid
  ///
  /// In en, this message translates to:
  /// **'This code does not work. Ask the person who gave it to you for a new one.'**
  String get signInInviteInvalid;

  /// Product key mobile.sign_in.invite_needs_browser
  ///
  /// In en, this message translates to:
  /// **'This phone system needs a second factor that this app cannot set up. Open the link in a browser to choose your password, then sign in here.'**
  String get signInInviteNeedsBrowser;

  /// Product key mobile.sign_in.invite_note
  ///
  /// In en, this message translates to:
  /// **'Continue only if this is you and you trust this phone system. Next you choose how you sign in.'**
  String get signInInviteNote;

  /// Product key mobile.sign_in.invite_title
  ///
  /// In en, this message translates to:
  /// **'Your invitation'**
  String get signInInviteTitle;

  /// Product key mobile.sign_in.must_enrol
  ///
  /// In en, this message translates to:
  /// **'Your phone system asks for a second factor first. Set one up in the web console, then sign in here.'**
  String get signInMustEnrol;

  /// Product key mobile.sign_in.no_keyring
  ///
  /// In en, this message translates to:
  /// **'This computer has no keyring to keep your sign-in safe. Set up GNOME Keyring or KWallet, then try again.'**
  String get signInNoKeyring;

  /// Product key mobile.sign_in.no_methods
  ///
  /// In en, this message translates to:
  /// **'This phone system offers no way for this app to sign in.'**
  String get signInNoMethods;

  /// Product key mobile.sign_in.other_address
  ///
  /// In en, this message translates to:
  /// **'Use another address'**
  String get signInOtherAddress;

  /// Product key auth.passkey_sign_in
  ///
  /// In en, this message translates to:
  /// **'Sign in with a passkey'**
  String get signInPasskey;

  /// Product key auth.passkey_failed
  ///
  /// In en, this message translates to:
  /// **'Signing in with the passkey did not work.'**
  String get signInPasskeyFailed;

  /// Product key mobile.sign_in.passkey_none
  ///
  /// In en, this message translates to:
  /// **'No passkey for this phone system was found on this phone.'**
  String get signInPasskeyNone;

  /// Product key mobile.sign_in.preset_server
  ///
  /// In en, this message translates to:
  /// **'Your administrator set this server: {host}'**
  String signInPresetServer(String host);

  /// Product key mobile.sign_in.provider
  ///
  /// In en, this message translates to:
  /// **'Sign in with {name}'**
  String signInProvider(String name);

  /// Product key mobile.sign_in.provider_failed
  ///
  /// In en, this message translates to:
  /// **'The sign-in through {name} did not finish.'**
  String signInProviderFailed(String name);

  /// Product key mobile.sign_in.provider_unsupported
  ///
  /// In en, this message translates to:
  /// **'This phone system cannot sign the app in through {name} yet. Sign in with your password, or ask your administrator.'**
  String signInProviderUnsupported(String name);

  /// Product key mobile.sign_in.recovery_saved
  ///
  /// In en, this message translates to:
  /// **'I saved them'**
  String get signInRecoverySaved;

  /// Product key mobile.sign_in.recovery_text
  ///
  /// In en, this message translates to:
  /// **'Each code signs you in once if you lose this phone. Keep them somewhere safe. You see them only now.'**
  String get signInRecoveryText;

  /// Product key mobile.sign_in.recovery_title
  ///
  /// In en, this message translates to:
  /// **'Save your recovery codes'**
  String get signInRecoveryTitle;

  /// Product key mobile.sign_in.scan_qr
  ///
  /// In en, this message translates to:
  /// **'Scan QR code'**
  String get signInScanQr;

  /// Product key mobile.sign_in.session_after_call
  ///
  /// In en, this message translates to:
  /// **'Your session ended. Sign in again after this call.'**
  String get signInSessionAfterCall;

  /// Product key mobile.sign_in.session_ended
  ///
  /// In en, this message translates to:
  /// **'Your session ended on the server, so you need to sign in again.'**
  String get signInSessionEnded;

  /// Product key mobile.sign_in.session_migrated
  ///
  /// In en, this message translates to:
  /// **'This app updated how sign-in works, so you need to sign in again.'**
  String get signInSessionMigrated;

  /// Product key mobile.sign_in.session_not_saved
  ///
  /// In en, this message translates to:
  /// **'The new sign-in couldn\'t be stored on this device. Unlock the device or its keyring, check its storage, then sign in again.'**
  String get signInSessionNotSaved;

  /// Product key mobile.sign_in.session_reused
  ///
  /// In en, this message translates to:
  /// **'An older copy of this sign-in was used, so it was ended for safety. Sign in again, and check Sessions for devices you don\'t know.'**
  String get signInSessionReused;

  /// Product key mobile.sign_in.session_unknown
  ///
  /// In en, this message translates to:
  /// **'This phone system no longer knows this sign-in. Sign in again.'**
  String get signInSessionUnknown;

  /// Product key mobile.sign_in.setup_new_password
  ///
  /// In en, this message translates to:
  /// **'New password'**
  String get signInSetupNewPassword;

  /// Product key mobile.sign_in.setup_passkey
  ///
  /// In en, this message translates to:
  /// **'Use a passkey on this phone'**
  String get signInSetupPasskey;

  /// Product key mobile.sign_in.setup_password_mismatch
  ///
  /// In en, this message translates to:
  /// **'The two passwords differ.'**
  String get signInSetupPasswordMismatch;

  /// Product key mobile.sign_in.setup_repeat_password
  ///
  /// In en, this message translates to:
  /// **'Repeat the password'**
  String get signInSetupRepeatPassword;

  /// Product key mobile.sign_in.setup_save_password
  ///
  /// In en, this message translates to:
  /// **'Save password'**
  String get signInSetupSavePassword;

  /// Product key mobile.sign_in.setup_text
  ///
  /// In en, this message translates to:
  /// **'From now on you sign in with this. Nobody else learns it, not your administrator either.'**
  String get signInSetupText;

  /// Product key mobile.sign_in.setup_title
  ///
  /// In en, this message translates to:
  /// **'Choose how you sign in'**
  String get signInSetupTitle;

  /// Product key mobile.sign_in.title
  ///
  /// In en, this message translates to:
  /// **'Sign in to {name}'**
  String signInTitle(String name);

  /// Product key mobile.sign_in.use_app_code
  ///
  /// In en, this message translates to:
  /// **'Use the code from the app'**
  String get signInUseAppCode;

  /// Product key mobile.sign_in.use_recovery
  ///
  /// In en, this message translates to:
  /// **'Use a recovery code'**
  String get signInUseRecovery;

  /// Product key user_menu.sign_out
  ///
  /// In en, this message translates to:
  /// **'Sign out'**
  String get signOut;

  /// Product key webcaller.settings.speaker
  ///
  /// In en, this message translates to:
  /// **'Speaker'**
  String get speaker;

  /// Product key speech.make_transcript
  ///
  /// In en, this message translates to:
  /// **'Transcribe'**
  String get speechMakeTranscript;

  /// Product key speech.make_transcript_again
  ///
  /// In en, this message translates to:
  /// **'Transcribe again'**
  String get speechMakeTranscriptAgain;

  /// Product key speech.summary_pending
  ///
  /// In en, this message translates to:
  /// **'The summary is being written.'**
  String get speechSummaryPending;

  /// Product key speech.summary_title
  ///
  /// In en, this message translates to:
  /// **'Summary'**
  String get speechSummaryTitle;

  /// Product key speech.transcript_failed
  ///
  /// In en, this message translates to:
  /// **'No transcript: {reason}'**
  String speechTranscriptFailed(String reason);

  /// Product key speech.transcript_pending
  ///
  /// In en, this message translates to:
  /// **'The transcript is being made.'**
  String get speechTranscriptPending;

  /// Product key speech.transcript_silent
  ///
  /// In en, this message translates to:
  /// **'Nobody spoke in it.'**
  String get speechTranscriptSilent;

  /// Product key speech.transcript_title
  ///
  /// In en, this message translates to:
  /// **'Transcript'**
  String get speechTranscriptTitle;

  /// Product key users.status_active
  ///
  /// In en, this message translates to:
  /// **'Active'**
  String get statusActive;

  /// Product key webcaller.status.available
  ///
  /// In en, this message translates to:
  /// **'Available'**
  String get statusAvailable;

  /// Product key mobile.status.available_detail
  ///
  /// In en, this message translates to:
  /// **'Calls ring on all your devices'**
  String get statusAvailableDetail;

  /// Product key forwarding.status_away
  ///
  /// In en, this message translates to:
  /// **'Away'**
  String get statusAway;

  /// Product key mobile.status.away_detail
  ///
  /// In en, this message translates to:
  /// **'Calls still ring, the team sees you are away'**
  String get statusAwayDetail;

  /// Product key mobile.status.change
  ///
  /// In en, this message translates to:
  /// **'Your status: {status}. Change status'**
  String statusChange(String status);

  /// Product key mobile.status.clear
  ///
  /// In en, this message translates to:
  /// **'Clear status'**
  String get statusClear;

  /// Product key mobile.status.custom_time
  ///
  /// In en, this message translates to:
  /// **'Pick a time'**
  String get statusCustomTime;

  /// Product key forwarding.status_dnd
  ///
  /// In en, this message translates to:
  /// **'Do not disturb'**
  String get statusDnd;

  /// Product key mobile.status.dnd_detail
  ///
  /// In en, this message translates to:
  /// **'Calls go to voicemail'**
  String get statusDndDetail;

  /// Product key mobile.status.duration_1h
  ///
  /// In en, this message translates to:
  /// **'1 hour'**
  String get statusDuration1h;

  /// Product key mobile.status.duration_2h
  ///
  /// In en, this message translates to:
  /// **'2 hours'**
  String get statusDuration2h;

  /// Product key mobile.status.duration_30m
  ///
  /// In en, this message translates to:
  /// **'30 minutes'**
  String get statusDuration30m;

  /// Product key mobile.status.duration_4h
  ///
  /// In en, this message translates to:
  /// **'4 hours'**
  String get statusDuration4h;

  /// Product key mobile.status.duration_8h
  ///
  /// In en, this message translates to:
  /// **'8 hours'**
  String get statusDuration8h;

  /// Product key mobile.status.no_ring_detail
  ///
  /// In en, this message translates to:
  /// **'Calls do not ring on your devices'**
  String get statusNoRingDetail;

  /// Product key mobile.status.revert_to
  ///
  /// In en, this message translates to:
  /// **'Then switch back to'**
  String get statusRevertTo;

  /// Product key mobile.status.save
  ///
  /// In en, this message translates to:
  /// **'Save'**
  String get statusSave;

  /// Product key mobile.status.title
  ///
  /// In en, this message translates to:
  /// **'Your status'**
  String get statusTitle;

  /// Product key mobile.status.until_short
  ///
  /// In en, this message translates to:
  /// **'until {time}'**
  String statusUntilShort(String time);

  /// Product key mobile.stay.channel
  ///
  /// In en, this message translates to:
  /// **'Connection'**
  String get stayChannel;

  /// Product key mobile.stay.connecting
  ///
  /// In en, this message translates to:
  /// **'Connecting'**
  String get stayConnecting;

  /// Product key mobile.stay.missed
  ///
  /// In en, this message translates to:
  /// **'NeoPBX was stopped. Calls have not rung since {time}.'**
  String stayMissed(String time);

  /// Product key mobile.stay.offline
  ///
  /// In en, this message translates to:
  /// **'Calls do not ring now'**
  String get stayOffline;

  /// Product key mobile.stay.open_again
  ///
  /// In en, this message translates to:
  /// **'Open NeoPBX to connect again.'**
  String get stayOpenAgain;

  /// Product key mobile.stay.ready
  ///
  /// In en, this message translates to:
  /// **'Ready for calls'**
  String get stayReady;

  /// Product key mobile.stay.setting
  ///
  /// In en, this message translates to:
  /// **'Stay connected for calls'**
  String get staySetting;

  /// Product key mobile.stay.setting_text
  ///
  /// In en, this message translates to:
  /// **'This app has no push service, so it stays connected to ring while it is closed. That costs battery.'**
  String get staySettingText;

  /// Product key mobile.stay.systems_away
  ///
  /// In en, this message translates to:
  /// **'Not connected to {names}'**
  String staySystemsAway(String names);

  /// Product key stepup.code
  ///
  /// In en, this message translates to:
  /// **'Code from your app'**
  String get stepUpCode;

  /// Product key stepup.code_hint
  ///
  /// In en, this message translates to:
  /// **'Or one of your recovery codes.'**
  String get stepUpCodeHint;

  /// Product key stepup.code_required
  ///
  /// In en, this message translates to:
  /// **'Enter the code.'**
  String get stepUpCodeRequired;

  /// Product key stepup.confirm
  ///
  /// In en, this message translates to:
  /// **'Confirm'**
  String get stepUpConfirm;

  /// Product key stepup.failed
  ///
  /// In en, this message translates to:
  /// **'The password or code is wrong.'**
  String get stepUpFailed;

  /// Product key stepup.message
  ///
  /// In en, this message translates to:
  /// **'This change needs your password again.'**
  String get stepUpMessage;

  /// Product key stepup.passkey
  ///
  /// In en, this message translates to:
  /// **'Use a passkey'**
  String get stepUpPasskey;

  /// Product key stepup.passkey_failed
  ///
  /// In en, this message translates to:
  /// **'That did not work. A security key without a PIN also needs your password.'**
  String get stepUpPasskeyFailed;

  /// Product key stepup.password
  ///
  /// In en, this message translates to:
  /// **'Your password'**
  String get stepUpPassword;

  /// Product key stepup.password_required
  ///
  /// In en, this message translates to:
  /// **'Enter your password.'**
  String get stepUpPasswordRequired;

  /// Product key mobile.sign_in.step_up_provider
  ///
  /// In en, this message translates to:
  /// **'Confirm at {name} that it is you. It opens in your browser, and you come back to the app afterwards.'**
  String stepUpProvider(String name);

  /// Product key identity.step_up_continue
  ///
  /// In en, this message translates to:
  /// **'Continue'**
  String get stepUpProviderContinue;

  /// Product key mobile.sign_in.step_up_no_browser
  ///
  /// In en, this message translates to:
  /// **'No browser on this device could open {name}. Set up or turn on a browser and try again.'**
  String stepUpProviderNoBrowser(String name);

  /// Product key identity.step_up_no_sign_in_time
  ///
  /// In en, this message translates to:
  /// **'{name} confirmed it is you but did not say when you signed in, so NeoPBX cannot accept it. An administrator has to let {name} send the sign-in time.'**
  String stepUpProviderNoSignInTime(String name);

  /// Product key identity.step_up_not_again
  ///
  /// In en, this message translates to:
  /// **'{name} did not ask you to sign in again, so it could not confirm it is you. Sign out at {name}, sign in there again and try once more.'**
  String stepUpProviderNotAgain(String name);

  /// Product key identity.step_up_other_person
  ///
  /// In en, this message translates to:
  /// **'You signed in at {name} as someone else. Sign in there as yourself and try again.'**
  String stepUpProviderOtherPerson(String name);

  /// Product key identity.step_up_refused
  ///
  /// In en, this message translates to:
  /// **'{name} did not confirm it is you. The sign-in there was cancelled or refused.'**
  String stepUpProviderRefused(String name);

  /// Product key identity.step_up_signed_out
  ///
  /// In en, this message translates to:
  /// **'You were signed out meanwhile. Sign in again and make the change once more.'**
  String get stepUpProviderSignedOut;

  /// Product key identity.step_up_too_late
  ///
  /// In en, this message translates to:
  /// **'The confirmation took too long. Try again.'**
  String get stepUpProviderTooLate;

  /// Product key identity.step_up_unavailable
  ///
  /// In en, this message translates to:
  /// **'{name} cannot be reached right now. Try again in a moment.'**
  String stepUpProviderUnavailable(String name);

  /// Product key stepup.title
  ///
  /// In en, this message translates to:
  /// **'Confirm it is you'**
  String get stepUpTitle;

  /// Product key webcaller.settings.stop_test
  ///
  /// In en, this message translates to:
  /// **'Stop'**
  String get stop;

  /// Product key mobile.systems.add
  ///
  /// In en, this message translates to:
  /// **'Add a phone system'**
  String get systemsAdd;

  /// Product key mobile.systems.detail
  ///
  /// In en, this message translates to:
  /// **'{name}, extension {number}'**
  String systemsDetail(String name, String number);

  /// Product key mobile.systems.heading
  ///
  /// In en, this message translates to:
  /// **'Phone systems'**
  String get systemsHeading;

  /// Product key mobile.systems.signed_out
  ///
  /// In en, this message translates to:
  /// **'Signed out'**
  String get systemsSignedOut;

  /// Product key mobile.systems.title
  ///
  /// In en, this message translates to:
  /// **'Phone system'**
  String get systemsTitle;

  /// Product key mobile.tabs.chat
  ///
  /// In en, this message translates to:
  /// **'Chat'**
  String get tabsChat;

  /// Product key webcaller.nav.contacts
  ///
  /// In en, this message translates to:
  /// **'Contacts'**
  String get tabsContacts;

  /// Product key caller.tabs.fax
  ///
  /// In en, this message translates to:
  /// **'Fax'**
  String get tabsFax;

  /// Product key mobile.tabs.recent
  ///
  /// In en, this message translates to:
  /// **'Recent'**
  String get tabsRecent;

  /// Product key mobile.tabs.recent_count
  ///
  /// In en, this message translates to:
  /// **'Recent ({count})'**
  String tabsRecentCount(String count);

  /// Product key mobile.tabs.recent_missed_label
  ///
  /// In en, this message translates to:
  /// **'Recent, {count} missed'**
  String tabsRecentMissedLabel(String count);

  /// Product key mobile.tabs.team
  ///
  /// In en, this message translates to:
  /// **'Team'**
  String get tabsTeam;

  /// Product key mobile.tabs.voicemail
  ///
  /// In en, this message translates to:
  /// **'Voicemail'**
  String get tabsVoicemail;

  /// Product key calls.department_any
  ///
  /// In en, this message translates to:
  /// **'All departments'**
  String get teamAllDepartments;

  /// Product key chat.title
  ///
  /// In en, this message translates to:
  /// **'Chat'**
  String get teamChatAction;

  /// Product key calls.department
  ///
  /// In en, this message translates to:
  /// **'Department'**
  String get teamDepartment;

  /// Product key mobile.team.empty_text
  ///
  /// In en, this message translates to:
  /// **'Your colleagues and their status show up here.'**
  String get teamEmptyText;

  /// Product key mobile.team.empty_title
  ///
  /// In en, this message translates to:
  /// **'No colleagues to show'**
  String get teamEmptyTitle;

  /// Product key paging.intercom_scope_everyone
  ///
  /// In en, this message translates to:
  /// **'Everyone'**
  String get teamEveryone;

  /// Product key mobile.team.extension_line
  ///
  /// In en, this message translates to:
  /// **'Extension {number}'**
  String teamExtensionLine(String number);

  /// Product key mobile.team.favourite
  ///
  /// In en, this message translates to:
  /// **'Favourite'**
  String get teamFavourite;

  /// Product key mobile.team.favourite_failed
  ///
  /// In en, this message translates to:
  /// **'Could not save the favourite. Try again.'**
  String get teamFavouriteFailed;

  /// Product key webcaller.favourites.title
  ///
  /// In en, this message translates to:
  /// **'Favourites'**
  String get teamFavourites;

  /// Product key mobile.team.favourites_only
  ///
  /// In en, this message translates to:
  /// **'Show favourites only'**
  String get teamFavouritesOnly;

  /// Product key webcaller.contacts.colleagues_failed
  ///
  /// In en, this message translates to:
  /// **'The colleagues could not be loaded.'**
  String get teamLoadFailed;

  /// Product key mobile.team.nobody_matches
  ///
  /// In en, this message translates to:
  /// **'Nobody in the team matches.'**
  String get teamNobodyMatches;

  /// Product key mobile.team.numbers
  ///
  /// In en, this message translates to:
  /// **'Numbers'**
  String get teamNumbers;

  /// Product key webcaller.lamp.offline
  ///
  /// In en, this message translates to:
  /// **'Offline'**
  String get teamPresenceOffline;

  /// Product key webcaller.lamp.busy
  ///
  /// In en, this message translates to:
  /// **'On a call'**
  String get teamPresenceOnCall;

  /// Product key webcaller.lamp.held
  ///
  /// In en, this message translates to:
  /// **'On hold'**
  String get teamPresenceOnHold;

  /// Product key webcaller.lamp.ringing
  ///
  /// In en, this message translates to:
  /// **'Ringing'**
  String get teamPresenceRinging;

  /// Product key mobile.team.queue_break
  ///
  /// In en, this message translates to:
  /// **'On a break'**
  String get teamQueueBreak;

  /// Product key mobile.team.queue_none_waiting
  ///
  /// In en, this message translates to:
  /// **'{state}, nobody waiting'**
  String teamQueueNoneWaiting(String state);

  /// Product key mobile.team.queue_waiting
  ///
  /// In en, this message translates to:
  /// **'{state}, {count} waiting'**
  String teamQueueWaiting(String count, String state);

  /// Product key mobile.team.search
  ///
  /// In en, this message translates to:
  /// **'Search the team'**
  String get teamSearch;

  /// Product key webcaller.status.custom_1
  ///
  /// In en, this message translates to:
  /// **'Lunch'**
  String get teamStatusCustom1;

  /// Product key webcaller.status.custom_2
  ///
  /// In en, this message translates to:
  /// **'Business trip'**
  String get teamStatusCustom2;

  /// Product key mobile.team.status_note
  ///
  /// In en, this message translates to:
  /// **'Status'**
  String get teamStatusNote;

  /// Product key theme.dark
  ///
  /// In en, this message translates to:
  /// **'Dark'**
  String get themeDark;

  /// Product key theme.light
  ///
  /// In en, this message translates to:
  /// **'Light'**
  String get themeLight;

  /// Product key reports.period_today
  ///
  /// In en, this message translates to:
  /// **'Today'**
  String get today;

  /// Product key settings_ui.undo
  ///
  /// In en, this message translates to:
  /// **'Undo'**
  String get undo;

  /// Product key mobile.update.allow
  ///
  /// In en, this message translates to:
  /// **'Android asks once whether NeoPBX may install its own updates.'**
  String get updateAllow;

  /// Product key mobile.update.allow_button
  ///
  /// In en, this message translates to:
  /// **'Allow'**
  String get updateAllowButton;

  /// Product key mobile.update.blocked
  ///
  /// In en, this message translates to:
  /// **'This phone does not allow the update. Ask your administrator.'**
  String get updateBlocked;

  /// Product key mobile.update.busy
  ///
  /// In en, this message translates to:
  /// **'Not during a call or while a fax is on its way. Try again afterwards.'**
  String get updateBusy;

  /// Product key mobile.update.by_admin
  ///
  /// In en, this message translates to:
  /// **'Your administrator updates this app.'**
  String get updateByAdmin;

  /// Product key mobile.update.developer
  ///
  /// In en, this message translates to:
  /// **'Android did not take version {version}: Google does not know its developer yet. The phone\'s developer options can allow such apps.'**
  String updateDeveloper(String version);

  /// Product key mobile.update.install
  ///
  /// In en, this message translates to:
  /// **'Update'**
  String get updateInstall;

  /// Product key mobile.update.install_text
  ///
  /// In en, this message translates to:
  /// **'NeoPBX closes for a moment. Calls ring again right after, also before you open it.'**
  String get updateInstallText;

  /// Product key mobile.update.look
  ///
  /// In en, this message translates to:
  /// **'Look for updates'**
  String get updateLook;

  /// Product key mobile.update.looking
  ///
  /// In en, this message translates to:
  /// **'Looking for updates…'**
  String get updateLooking;

  /// Product key mobile.update.network
  ///
  /// In en, this message translates to:
  /// **'Android could not check the update. Connect the phone to the internet and try again.'**
  String get updateNetwork;

  /// Product key mobile.update.no_package
  ///
  /// In en, this message translates to:
  /// **'The new version has no package for this device.'**
  String get updateNoPackage;

  /// Product key mobile.update.no_space
  ///
  /// In en, this message translates to:
  /// **'There is not enough space on this phone for the update.'**
  String get updateNoSpace;

  /// Product key mobile.update.other_app
  ///
  /// In en, this message translates to:
  /// **'The app that installed NeoPBX also updates it.'**
  String get updateOtherApp;

  /// Product key mobile.update.own_build
  ///
  /// In en, this message translates to:
  /// **'This copy was not made by NeoPBX, so it gets no updates from it.'**
  String get updateOwnBuild;

  /// Product key mobile.update.ready
  ///
  /// In en, this message translates to:
  /// **'Version {version} is ready.'**
  String updateReady(String version);

  /// Product key mobile.update.title
  ///
  /// In en, this message translates to:
  /// **'Updates'**
  String get updateTitle;

  /// Product key mobile.update.up_to_date
  ///
  /// In en, this message translates to:
  /// **'NeoPBX is up to date.'**
  String get updateUpToDate;

  /// Product key mobile.update.waits_wifi
  ///
  /// In en, this message translates to:
  /// **'Version {version} is out. It downloads once the phone is on Wi-Fi.'**
  String updateWaitsWifi(String version);

  /// Product key mobile.update.wifi_only
  ///
  /// In en, this message translates to:
  /// **'Download over Wi-Fi only'**
  String get updateWifiOnly;

  /// Product key auth.username
  ///
  /// In en, this message translates to:
  /// **'Username'**
  String get username;

  /// Product key mobile.voicemail.access_denied
  ///
  /// In en, this message translates to:
  /// **'You do not have permission to view or change this mailbox.'**
  String get voicemailAccessDenied;

  /// Product key voicemail.action_failed
  ///
  /// In en, this message translates to:
  /// **'That did not work. Try again.'**
  String get voicemailActionFailed;

  /// Product key mobile.voicemail.active_greeting
  ///
  /// In en, this message translates to:
  /// **'Active greeting'**
  String get voicemailActiveGreeting;

  /// Product key mobile.voicemail.audio_failed
  ///
  /// In en, this message translates to:
  /// **'The recording could not be played. Try again.'**
  String get voicemailAudioFailed;

  /// Product key mobile.voicemail.audio_output
  ///
  /// In en, this message translates to:
  /// **'Audio output'**
  String get voicemailAudioOutput;

  /// Product key mobile.voicemail.audio_output_current
  ///
  /// In en, this message translates to:
  /// **'Audio output: {output}'**
  String voicemailAudioOutputCurrent(String output);

  /// Product key mobile.voicemail.bluetooth
  ///
  /// In en, this message translates to:
  /// **'Bluetooth'**
  String get voicemailBluetooth;

  /// Product key voicemail.box_off
  ///
  /// In en, this message translates to:
  /// **'Off: callers cannot leave messages'**
  String get voicemailBoxOff;

  /// Product key voicemail.box_picker
  ///
  /// In en, this message translates to:
  /// **'Mailbox'**
  String get voicemailBoxPicker;

  /// Product key voicemail.call_back
  ///
  /// In en, this message translates to:
  /// **'Call back'**
  String get voicemailCallBack;

  /// Product key mobile.voicemail.chat_unavailable
  ///
  /// In en, this message translates to:
  /// **'Could not open chat with this colleague.'**
  String get voicemailChatUnavailable;

  /// Product key voicemail.col_caller
  ///
  /// In en, this message translates to:
  /// **'Caller'**
  String get voicemailColCaller;

  /// Product key voicemail.col_length
  ///
  /// In en, this message translates to:
  /// **'Length'**
  String get voicemailColLength;

  /// Product key voicemail.col_received
  ///
  /// In en, this message translates to:
  /// **'Received'**
  String get voicemailColReceived;

  /// Product key voicemail.delete
  ///
  /// In en, this message translates to:
  /// **'Delete message'**
  String get voicemailDelete;

  /// Product key voicemail.deleted_done
  ///
  /// In en, this message translates to:
  /// **'The message was deleted.'**
  String get voicemailDeletedDone;

  /// Product key voicemail.delivery_attach
  ///
  /// In en, this message translates to:
  /// **'A mail with the recording'**
  String get voicemailDeliveryAttach;

  /// Product key voicemail.delivery_attach_delete
  ///
  /// In en, this message translates to:
  /// **'A mail with the recording, then delete it'**
  String get voicemailDeliveryAttachDelete;

  /// Product key voicemail.delivery_none
  ///
  /// In en, this message translates to:
  /// **'No mail'**
  String get voicemailDeliveryNone;

  /// Product key voicemail.delivery_notify
  ///
  /// In en, this message translates to:
  /// **'A mail with a link'**
  String get voicemailDeliveryNotify;

  /// Product key mobile.voicemail.earpiece
  ///
  /// In en, this message translates to:
  /// **'Earpiece'**
  String get voicemailEarpiece;

  /// Product key voicemail.empty_filtered
  ///
  /// In en, this message translates to:
  /// **'No message matches the filter.'**
  String get voicemailEmptyFiltered;

  /// Product key mobile.voicemail.empty_text
  ///
  /// In en, this message translates to:
  /// **'Messages for you and the mailboxes you may hear show up here.'**
  String get voicemailEmptyText;

  /// Product key mobile.voicemail.empty_title
  ///
  /// In en, this message translates to:
  /// **'No messages'**
  String get voicemailEmptyTitle;

  /// Product key voicemail.filter_all
  ///
  /// In en, this message translates to:
  /// **'All'**
  String get voicemailFilterAll;

  /// Product key voicemail.filter_heard
  ///
  /// In en, this message translates to:
  /// **'Heard'**
  String get voicemailFilterHeard;

  /// Product key voicemail.filter_new
  ///
  /// In en, this message translates to:
  /// **'New'**
  String get voicemailFilterNew;

  /// Product key voicemail.forward
  ///
  /// In en, this message translates to:
  /// **'Forward'**
  String get voicemailForward;

  /// Product key voicemail.forward_hint
  ///
  /// In en, this message translates to:
  /// **'The mailbox gets a copy; this one keeps the message.'**
  String get voicemailForwardHint;

  /// Product key voicemail.forward_pick
  ///
  /// In en, this message translates to:
  /// **'Choose a mailbox'**
  String get voicemailForwardPick;

  /// Product key voicemail.forward_title
  ///
  /// In en, this message translates to:
  /// **'Forward the message'**
  String get voicemailForwardTitle;

  /// Product key voicemail.forwarded_done
  ///
  /// In en, this message translates to:
  /// **'A copy went to {box}.'**
  String voicemailForwardedDone(String box);

  /// Product key voicemail.greeting_busy
  ///
  /// In en, this message translates to:
  /// **'On a call'**
  String get voicemailGreetingBusy;

  /// Product key voicemail.greeting_busy_hint
  ///
  /// In en, this message translates to:
  /// **'Plays while you are on another call.'**
  String get voicemailGreetingBusyHint;

  /// Product key voicemail.greeting_by_phone
  ///
  /// In en, this message translates to:
  /// **'Recorded by phone'**
  String get voicemailGreetingByPhone;

  /// Product key voicemail.greeting_default
  ///
  /// In en, this message translates to:
  /// **'Default prompt'**
  String get voicemailGreetingDefault;

  /// Product key voicemail.greeting_delete
  ///
  /// In en, this message translates to:
  /// **'Delete greeting'**
  String get voicemailGreetingDelete;

  /// Product key voicemail.greeting_delete_confirm
  ///
  /// In en, this message translates to:
  /// **'Delete the greeting {greeting}? The default prompt plays again.'**
  String voicemailGreetingDeleteConfirm(String greeting);

  /// Product key voicemail.greeting_delete_title
  ///
  /// In en, this message translates to:
  /// **'Delete this greeting?'**
  String get voicemailGreetingDeleteTitle;

  /// Product key voicemail.greeting_deleted
  ///
  /// In en, this message translates to:
  /// **'The greeting {greeting} was deleted.'**
  String voicemailGreetingDeleted(String greeting);

  /// Product key voicemail.greeting_name
  ///
  /// In en, this message translates to:
  /// **'Your name'**
  String get voicemailGreetingName;

  /// Product key voicemail.greeting_name_hint
  ///
  /// In en, this message translates to:
  /// **'Said in the default prompt instead of the number.'**
  String get voicemailGreetingNameHint;

  /// Product key voicemail.greeting_recorded_state
  ///
  /// In en, this message translates to:
  /// **'Recorded'**
  String get voicemailGreetingRecordedState;

  /// Product key voicemail.greeting_temporary
  ///
  /// In en, this message translates to:
  /// **'For a while'**
  String get voicemailGreetingTemporary;

  /// Product key voicemail.greeting_temporary_hint
  ///
  /// In en, this message translates to:
  /// **'Plays instead of the others while it is switched on, for holidays.'**
  String get voicemailGreetingTemporaryHint;

  /// Product key voicemail.greeting_unavailable
  ///
  /// In en, this message translates to:
  /// **'Not available'**
  String get voicemailGreetingUnavailable;

  /// Product key voicemail.greeting_unavailable_hint
  ///
  /// In en, this message translates to:
  /// **'Plays when nobody answers or no phone is online.'**
  String get voicemailGreetingUnavailableHint;

  /// Product key voicemail.greeting_uploaded
  ///
  /// In en, this message translates to:
  /// **'The greeting {greeting} was saved.'**
  String voicemailGreetingUploaded(String greeting);

  /// Product key voicemail.greeting_uploaded_state
  ///
  /// In en, this message translates to:
  /// **'Uploaded'**
  String get voicemailGreetingUploadedState;

  /// Product key voicemail.greetings_failed
  ///
  /// In en, this message translates to:
  /// **'The greetings could not be loaded.'**
  String get voicemailGreetingsFailed;

  /// Product key voicemail.group_admin
  ///
  /// In en, this message translates to:
  /// **'Mailbox'**
  String get voicemailGroupAdmin;

  /// Product key voicemail.group_menu
  ///
  /// In en, this message translates to:
  /// **'Dial-in menu'**
  String get voicemailGroupMenu;

  /// Product key voicemail.group_menu_desc
  ///
  /// In en, this message translates to:
  /// **'Dial *97 on a phone, or call in from outside and enter the mailbox and its PIN.'**
  String get voicemailGroupMenuDesc;

  /// Product key voicemail.group_temporary
  ///
  /// In en, this message translates to:
  /// **'Temporary greeting'**
  String get voicemailGroupTemporary;

  /// Product key mobile.voicemail.headphones
  ///
  /// In en, this message translates to:
  /// **'Headphones'**
  String get voicemailHeadphones;

  /// Product key voicemail.language_de
  ///
  /// In en, this message translates to:
  /// **'German'**
  String get voicemailLanguageDe;

  /// Product key voicemail.language_default
  ///
  /// In en, this message translates to:
  /// **'Like the department'**
  String get voicemailLanguageDefault;

  /// Product key voicemail.language_en
  ///
  /// In en, this message translates to:
  /// **'English'**
  String get voicemailLanguageEn;

  /// Product key voicemail.list_failed
  ///
  /// In en, this message translates to:
  /// **'The messages could not be loaded.'**
  String get voicemailListFailed;

  /// Product key voicemail.listen
  ///
  /// In en, this message translates to:
  /// **'Listen'**
  String get voicemailListen;

  /// Product key voicemail.load_failed
  ///
  /// In en, this message translates to:
  /// **'Your mailboxes could not be loaded.'**
  String get voicemailLoadFailed;

  /// Product key mobile.voicemail.load_more
  ///
  /// In en, this message translates to:
  /// **'Show more'**
  String get voicemailLoadMore;

  /// Product key voicemail.locked_until
  ///
  /// In en, this message translates to:
  /// **'Locked after wrong PINs until'**
  String get voicemailLockedUntil;

  /// Product key mobile.voicemail.mail_address_invalid
  ///
  /// In en, this message translates to:
  /// **'Enter a valid mail address or leave it empty.'**
  String get voicemailMailAddressInvalid;

  /// Product key voicemail.mark_heard
  ///
  /// In en, this message translates to:
  /// **'Mark as heard'**
  String get voicemailMarkHeard;

  /// Product key voicemail.mark_new
  ///
  /// In en, this message translates to:
  /// **'Mark as new'**
  String get voicemailMarkNew;

  /// Product key mobile.voicemail.mic_denied_text
  ///
  /// In en, this message translates to:
  /// **'NeoPBX needs the microphone to record a greeting. Turn on Microphone for NeoPBX in the phone\'s settings, then try again.'**
  String get voicemailMicDeniedText;

  /// Product key mobile.voicemail.new_count
  ///
  /// In en, this message translates to:
  /// **'{count} new'**
  String voicemailNewCount(String count);

  /// Product key voicemail.no_box
  ///
  /// In en, this message translates to:
  /// **'Your account has no extension, so it has no mailbox.'**
  String get voicemailNoBox;

  /// Product key mobile.voicemail.no_forward_targets
  ///
  /// In en, this message translates to:
  /// **'No other mailbox is available to forward to.'**
  String get voicemailNoForwardTargets;

  /// Product key mobile.voicemail.pause
  ///
  /// In en, this message translates to:
  /// **'Pause'**
  String get voicemailPause;

  /// Product key voicemail.pin_again
  ///
  /// In en, this message translates to:
  /// **'The same PIN again'**
  String get voicemailPinAgain;

  /// Product key voicemail.pin_change
  ///
  /// In en, this message translates to:
  /// **'Change PIN…'**
  String get voicemailPinChange;

  /// Product key voicemail.pin_choose
  ///
  /// In en, this message translates to:
  /// **'Choose a PIN…'**
  String get voicemailPinChoose;

  /// Product key mobile.voicemail.pin_invalid
  ///
  /// In en, this message translates to:
  /// **'Enter 4 to 12 digits.'**
  String get voicemailPinInvalid;

  /// Product key voicemail.pin_mismatch
  ///
  /// In en, this message translates to:
  /// **'The two PINs are not the same.'**
  String get voicemailPinMismatch;

  /// Product key voicemail.pin_new
  ///
  /// In en, this message translates to:
  /// **'New PIN'**
  String get voicemailPinNew;

  /// Product key voicemail.pin_rules
  ///
  /// In en, this message translates to:
  /// **'Only digits, at least four. Repeated digits, runs like 1234 and the extension\'s number are refused.'**
  String get voicemailPinRules;

  /// Product key voicemail.pin_save
  ///
  /// In en, this message translates to:
  /// **'Save PIN'**
  String get voicemailPinSave;

  /// Product key voicemail.pin_saved
  ///
  /// In en, this message translates to:
  /// **'The PIN was saved.'**
  String get voicemailPinSaved;

  /// Product key voicemail.pin_set_help
  ///
  /// In en, this message translates to:
  /// **'The mailbox has a PIN.'**
  String get voicemailPinSetHelp;

  /// Product key voicemail.pin_unset_help
  ///
  /// In en, this message translates to:
  /// **'Without a PIN the mailbox opens only from its own phones.'**
  String get voicemailPinUnsetHelp;

  /// Product key voicemail.play
  ///
  /// In en, this message translates to:
  /// **'Play'**
  String get voicemailPlay;

  /// Product key mobile.voicemail.playback_speed
  ///
  /// In en, this message translates to:
  /// **'Playback speed: {speed}'**
  String voicemailPlaybackSpeed(String speed);

  /// Product key mobile.voicemail.record_again
  ///
  /// In en, this message translates to:
  /// **'Record again'**
  String get voicemailRecordAgain;

  /// Product key mobile.voicemail.record_greeting
  ///
  /// In en, this message translates to:
  /// **'Record {greeting}'**
  String voicemailRecordGreeting(String greeting);

  /// Product key mobile.voicemail.recording
  ///
  /// In en, this message translates to:
  /// **'Recording'**
  String get voicemailRecording;

  /// Product key mobile.voicemail.scrub_position
  ///
  /// In en, this message translates to:
  /// **'Position in message'**
  String get voicemailScrubPosition;

  /// Product key mobile.voicemail.select_message
  ///
  /// In en, this message translates to:
  /// **'Select a message to listen and read the transcript.'**
  String get voicemailSelectMessage;

  /// Product key voicemail.set_delivery
  ///
  /// In en, this message translates to:
  /// **'Mail about new messages'**
  String get voicemailSetDelivery;

  /// Product key voicemail.set_delivery_help
  ///
  /// In en, this message translates to:
  /// **'Goes to the address below, else to the account\'s address.'**
  String get voicemailSetDeliveryHelp;

  /// Product key voicemail.set_enabled
  ///
  /// In en, this message translates to:
  /// **'Callers can leave messages'**
  String get voicemailSetEnabled;

  /// Product key voicemail.set_enabled_help
  ///
  /// In en, this message translates to:
  /// **'Off: nobody reaches the mailbox and the message lamp stays dark.'**
  String get voicemailSetEnabledHelp;

  /// Product key voicemail.set_language
  ///
  /// In en, this message translates to:
  /// **'Language of the prompts'**
  String get voicemailSetLanguage;

  /// Product key voicemail.set_language_help
  ///
  /// In en, this message translates to:
  /// **'What callers and the dial-in menu hear.'**
  String get voicemailSetLanguageHelp;

  /// Product key voicemail.set_locked
  ///
  /// In en, this message translates to:
  /// **'Lockout'**
  String get voicemailSetLocked;

  /// Product key voicemail.set_mail_address
  ///
  /// In en, this message translates to:
  /// **'Mail address'**
  String get voicemailSetMailAddress;

  /// Product key voicemail.set_mail_address_help
  ///
  /// In en, this message translates to:
  /// **'Empty: the address of your account.'**
  String get voicemailSetMailAddressHelp;

  /// Product key voicemail.set_pin
  ///
  /// In en, this message translates to:
  /// **'PIN'**
  String get voicemailSetPin;

  /// Product key voicemail.set_play_caller_id
  ///
  /// In en, this message translates to:
  /// **'Say who called before a message'**
  String get voicemailSetPlayCallerId;

  /// Product key voicemail.set_play_received_at
  ///
  /// In en, this message translates to:
  /// **'Say when a message came'**
  String get voicemailSetPlayReceivedAt;

  /// Product key voicemail.set_skip_pin
  ///
  /// In en, this message translates to:
  /// **'No PIN from my own phones'**
  String get voicemailSetSkipPin;

  /// Product key voicemail.set_skip_pin_help
  ///
  /// In en, this message translates to:
  /// **'*97 on one of your devices opens the mailbox at once.'**
  String get voicemailSetSkipPinHelp;

  /// Product key voicemail.set_take_unanswered
  ///
  /// In en, this message translates to:
  /// **'Take calls nobody answers'**
  String get voicemailSetTakeUnanswered;

  /// Product key voicemail.set_take_unanswered_help
  ///
  /// In en, this message translates to:
  /// **'When no forwarding rule takes a call that is not answered, busy or finds no phone, it ends here.'**
  String get voicemailSetTakeUnansweredHelp;

  /// Product key voicemail.set_temporary
  ///
  /// In en, this message translates to:
  /// **'Play the temporary greeting'**
  String get voicemailSetTemporary;

  /// Product key voicemail.set_temporary_help
  ///
  /// In en, this message translates to:
  /// **'Callers hear it instead of the other greetings.'**
  String get voicemailSetTemporaryHelp;

  /// Product key voicemail.set_temporary_missing
  ///
  /// In en, this message translates to:
  /// **'Record or upload a temporary greeting first.'**
  String get voicemailSetTemporaryMissing;

  /// Product key mobile.voicemail.settings_changed_meanwhile
  ///
  /// In en, this message translates to:
  /// **'The mailbox settings were changed meanwhile. The screen now shows what holds; make your change again.'**
  String get voicemailSettingsChangedMeanwhile;

  /// Product key mobile.voicemail.settings_saved
  ///
  /// In en, this message translates to:
  /// **'Mailbox settings saved.'**
  String get voicemailSettingsSaved;

  /// Product key voicemail.state_heard
  ///
  /// In en, this message translates to:
  /// **'Heard'**
  String get voicemailStateHeard;

  /// Product key voicemail.state_new
  ///
  /// In en, this message translates to:
  /// **'New'**
  String get voicemailStateNew;

  /// Product key voicemail.tab_greetings
  ///
  /// In en, this message translates to:
  /// **'Greetings'**
  String get voicemailTabGreetings;

  /// Product key mobile.voicemail.tab_new_label
  ///
  /// In en, this message translates to:
  /// **'Voicemail, {count} new'**
  String voicemailTabNewLabel(String count);

  /// Product key voicemail.tab_settings
  ///
  /// In en, this message translates to:
  /// **'Settings'**
  String get voicemailTabSettings;

  /// Product key voicemail.unknown_caller
  ///
  /// In en, this message translates to:
  /// **'Unknown caller'**
  String get voicemailUnknownCaller;

  /// Product key voicemail.unlock
  ///
  /// In en, this message translates to:
  /// **'End lockout'**
  String get voicemailUnlock;

  /// Product key voicemail.unlocked
  ///
  /// In en, this message translates to:
  /// **'The lockout ended.'**
  String get voicemailUnlocked;

  /// Product key reports.period_yesterday
  ///
  /// In en, this message translates to:
  /// **'Yesterday'**
  String get yesterday;
}

class _AppLocalizationsDelegate extends LocalizationsDelegate<AppLocalizations> {
  const _AppLocalizationsDelegate();

  @override
  Future<AppLocalizations> load(Locale locale) {
    return SynchronousFuture<AppLocalizations>(lookupAppLocalizations(locale));
  }

  @override
  bool isSupported(Locale locale) => <String>[
    'ar',
    'cs',
    'da',
    'de',
    'en',
    'es',
    'fi',
    'fr',
    'hi',
    'hu',
    'id',
    'it',
    'ja',
    'ko',
    'nb',
    'nl',
    'pl',
    'pt',
    'ro',
    'sv',
    'th',
    'tr',
    'uk',
    'vi',
    'zh',
  ].contains(locale.languageCode);

  @override
  bool shouldReload(_AppLocalizationsDelegate old) => false;
}

AppLocalizations lookupAppLocalizations(Locale locale) {
  // Lookup logic when language+country codes are specified.
  switch (locale.languageCode) {
    case 'zh':
      {
        switch (locale.countryCode) {
          case 'TW':
            return AppLocalizationsZhTw();
        }
        break;
      }
  }

  // Lookup logic when only language code is specified.
  switch (locale.languageCode) {
    case 'ar':
      return AppLocalizationsAr();
    case 'cs':
      return AppLocalizationsCs();
    case 'da':
      return AppLocalizationsDa();
    case 'de':
      return AppLocalizationsDe();
    case 'en':
      return AppLocalizationsEn();
    case 'es':
      return AppLocalizationsEs();
    case 'fi':
      return AppLocalizationsFi();
    case 'fr':
      return AppLocalizationsFr();
    case 'hi':
      return AppLocalizationsHi();
    case 'hu':
      return AppLocalizationsHu();
    case 'id':
      return AppLocalizationsId();
    case 'it':
      return AppLocalizationsIt();
    case 'ja':
      return AppLocalizationsJa();
    case 'ko':
      return AppLocalizationsKo();
    case 'nb':
      return AppLocalizationsNb();
    case 'nl':
      return AppLocalizationsNl();
    case 'pl':
      return AppLocalizationsPl();
    case 'pt':
      return AppLocalizationsPt();
    case 'ro':
      return AppLocalizationsRo();
    case 'sv':
      return AppLocalizationsSv();
    case 'th':
      return AppLocalizationsTh();
    case 'tr':
      return AppLocalizationsTr();
    case 'uk':
      return AppLocalizationsUk();
    case 'vi':
      return AppLocalizationsVi();
    case 'zh':
      return AppLocalizationsZh();
  }

  throw FlutterError(
    'AppLocalizations.delegate failed to load unsupported locale "$locale". This is likely '
    'an issue with the localizations generation tool. Please file an issue '
    'on GitHub with a reproducible sample app and the gen-l10n configuration '
    'that was used.',
  );
}
