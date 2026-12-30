// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Hindi (`hi`).
class AppLocalizationsHi extends AppLocalizations {
  AppLocalizationsHi([String locale = 'hi']) : super(locale);

  @override
  String get addAddress => 'पता';

  @override
  String get addChecking => 'पता जाँचा जा रहा है';

  @override
  String get addErrorAppTooOld => 'यह ऐप फ़ोन सिस्टम के लिए बहुत पुराना है. ऐप अपडेट करें और फिर कोशिश करें.';

  @override
  String get addErrorCertificate => 'इस पते का प्रमाणपत्र मान्य नहीं है, इसलिए ऐप नहीं जुड़ता.';

  @override
  String get addErrorEmpty => 'पहले पता लिखें.';

  @override
  String get addErrorHttp => 'ऐप केवल https से जुड़ता है.';

  @override
  String get addErrorInvalid => 'यह पता नहीं है. इसे pbx.example.com जैसे लिखें.';

  @override
  String get addErrorNetwork => 'पते तक नहीं पहुँचा जा सकता. पता और कनेक्शन जाँचें.';

  @override
  String get addErrorNotNeopbx => 'इस पते पर कोई NeoPBX जवाब नहीं देता.';

  @override
  String get addErrorServerTooOld =>
      'यह फ़ोन सिस्टम इस ऐप के लिए बहुत पुराना है. अपने एडमिन से इसे अपडेट करने को कहें.';

  @override
  String get addText => 'अपने फ़ोन सिस्टम का पता लिखें. आपके व्यवस्थापक इसे बता सकते हैं.';

  @override
  String get answer => 'उठाएँ';

  @override
  String get askFirst => 'पहले पूछें';

  @override
  String get audio => 'ऑडियो';

  @override
  String get backToCall => 'कॉल पर वापस जाएँ';

  @override
  String get barSettings => 'सेटिंग्स';

  @override
  String barSystem(String name) {
    return 'फ़ोन सिस्टम: $name. बदलें';
  }

  @override
  String get call => 'कॉल करें';

  @override
  String get callActionNotSent => 'यह नहीं हो सका। सर्वर तक नहीं पहुँचा जा सकता।';

  @override
  String callAddBusy(String name) {
    return '$name व्यस्त है';
  }

  @override
  String callAddDeclined(String name) {
    return '$name ने अस्वीकार किया';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name ने जवाब नहीं दिया';
  }

  @override
  String get callAddNow => 'कॉल में जोड़ें';

  @override
  String get callAddPerson => 'व्यक्ति जोड़ें';

  @override
  String callAddRinging(String name) {
    return '$name पर घंटी बज रही है…';
  }

  @override
  String get callAddTitle => 'कॉल में एक व्यक्ति जोड़ें';

  @override
  String callAddUnavailable(String name) {
    return '$name से संपर्क नहीं हो सका';
  }

  @override
  String callAnd(String first, String second) {
    return '$first और $second';
  }

  @override
  String get callControls => 'कॉल नियंत्रण';

  @override
  String callDoorCamera(String name) {
    return '$name का कैमरा';
  }

  @override
  String get callDoorNotOpened => 'दरवाज़ा नहीं खुल सका। फिर से कोशिश करें।';

  @override
  String get callDoorOpen => 'दरवाज़ा खोलें';

  @override
  String get callDoorOpened => 'दरवाज़ा खुल गया';

  @override
  String callElsewhereOnDevice(String device) {
    return 'आपके $device पर कॉल चल रही है';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'कॉल नहीं ली जा सकी। यह $device पर रहेगी।';
  }

  @override
  String get callElsewhereTakeHere => 'यहाँ लें';

  @override
  String get callElsewhereTaking => 'कॉल ली जा रही है…';

  @override
  String get callEmergencyMayNotBeOut =>
      'आपातकालीन कॉल शायद नहीं गई। हो सके तो दूसरा फ़ोन इस्तेमाल करें। कोशिश जारी है।';

  @override
  String get callEmergencyNotPlaced => 'आपातकालीन कॉल नहीं गई। किसी दूसरे फ़ोन का इस्तेमाल करें।';

  @override
  String get callEmergencyOpen => 'फ़ोन डायलर खोलें';

  @override
  String get callEmergencyText => 'आपातकालीन नंबर हमेशा फ़ोन के अपने डायलर से लगाए जाते हैं, कभी NeoPBX से नहीं।';

  @override
  String get callEmergencyThroughPbx => 'इस डिवाइस में फ़ोन डायलर नहीं है, इसलिए आपातकालीन कॉल NeoPBX से जाती है।';

  @override
  String get callEmergencyTitle => 'आपातकालीन कॉल';

  @override
  String get callEmergencyUsePhone => 'आपातकालीन कॉल अभी नहीं गई है। हो सके तो दूसरा फ़ोन इस्तेमाल करें।';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'कनेक्शन का इंतज़ार, $seconds सेकंड बाकी';
  }

  @override
  String get callEndAnsweredElsewhere => 'किसी दूसरे डिवाइस पर उठाई गई।';

  @override
  String get callEndBusy => 'लाइन व्यस्त थी।';

  @override
  String get callEndDeclined => 'कॉल अस्वीकार कर दी गई।';

  @override
  String get callEndFailed => 'कॉल विफल रही।';

  @override
  String get callEndLocal => 'आपने कॉल समाप्त की।';

  @override
  String get callEndMicrophone => 'कॉल के लिए माइक्रोफ़ोन चाहिए।';

  @override
  String get callEndMoved => 'दूसरे डिवाइस पर भेजी गई';

  @override
  String get callEndNetwork => 'कनेक्शन टूट गया।';

  @override
  String get callEndNoAnswer => 'किसी ने जवाब नहीं दिया।';

  @override
  String get callEndNotFound => 'यह नंबर मौजूद नहीं है।';

  @override
  String get callEndRemote => 'दूसरी तरफ़ ने फ़ोन रख दिया।';

  @override
  String get callEndTransferred => 'कॉल ट्रांसफ़र कर दी गई।';

  @override
  String get callEndUnavailable => 'किसी से संपर्क नहीं हो सका।';

  @override
  String get callErrorDeviceLimit =>
      'आप पहले से उतने डिवाइस इस्तेमाल कर रहे हैं जितने की अनुमति है। सेटिंग में आपके डिवाइस से एक हटाएं।';

  @override
  String get callErrorNetwork => 'सर्वर तक नहीं पहुँचा जा सकता।';

  @override
  String get callErrorNoExtension => 'आपके खाते का अभी कोई एक्सटेंशन नहीं है। किसी व्यवस्थापक से माँगें।';

  @override
  String get callErrorRegistrationRefused => 'फ़ोन सिस्टम ने साइन-इन अस्वीकार कर दिया।';

  @override
  String get callErrorSignedOut => 'आप साइन आउट हो गए। कॉल लेने के लिए फिर से साइन इन करें।';

  @override
  String callFaxIn(String box) {
    return 'आने वाला फ़ैक्स, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'जाने वाला फ़ैक्स, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'पेज $page';
  }

  @override
  String get callFaxTaken => 'फ़ैक्स आपके फ़ैक्स बॉक्स में जाएगा।';

  @override
  String get callFindColleague => 'सहकर्मी खोजें';

  @override
  String get callHandOver => 'सौंपें';

  @override
  String callHandOverTo(String name, String target) {
    return '$name को $target को सौंपें';
  }

  @override
  String get callHangUp => 'कॉल काटें';

  @override
  String get callHangupDropped =>
      'यहाँ कॉल काट दी गई, लेकिन कॉल काटने का संदेश सर्वर तक नहीं पहुँचा: दूसरी ओर का व्यक्ति शायद अब भी जुड़ा है।';

  @override
  String get callHangupNotSent =>
      'यहाँ कॉल काट दी गई, लेकिन दूसरी ओर का व्यक्ति शायद अब भी जुड़ा है। सर्वर वापस आते ही कॉल काटने का संदेश भेजा जाएगा।';

  @override
  String get callHangupSent => 'कॉल काटने का संदेश सर्वर तक पहुँच गया।';

  @override
  String get callHereNow => 'यह कॉल अब यहाँ है';

  @override
  String get callHoldAnswer => 'होल्ड करके जवाब दें';

  @override
  String callIncomingFrom(String name) {
    return '$name से आने वाली कॉल';
  }

  @override
  String callIncomingOn(String line) {
    return '$line पर आने वाली';
  }

  @override
  String get callJoin => 'जोड़ें';

  @override
  String get callKeyOffOnHold => 'कॉल फिर से शुरू करने पर काम करता है';

  @override
  String get callKeyOffReconnecting => 'कॉल वापस जुड़ने पर फिर काम करेगा';

  @override
  String get callKeyOffTwoCalls => 'एक कॉल के साथ काम करता है: पहले दूसरी कॉल जोड़ें या समाप्त करें';

  @override
  String get callKeyOffUntilAnswered => 'कॉल उठाए जाने पर काम करता है';

  @override
  String get callKeyUnconfirmed => 'हो सकता है कि कीपैड पर दर्ज की गई जानकारी दूसरे छोर तक न पहुँची हो।';

  @override
  String callMicChanged(String name) {
    return 'माइक्रोफ़ोन बदलकर $name किया गया';
  }

  @override
  String get callMicChangedUnnamed => 'माइक्रोफ़ोन बदलकर कंप्यूटर का डिफ़ॉल्ट किया गया';

  @override
  String get callMicMissing => 'आपका माइक्रोफ़ोन बंद है: दूसरी ओर आपको सुना नहीं जा सकता।';

  @override
  String get callMicOpen => 'फ़ोन की सेटिंग्स खोलें';

  @override
  String get callMicText =>
      'कॉल करने और लेने के लिए NeoPBX को माइक्रोफ़ोन चाहिए. फ़ोन की सेटिंग्स में NeoPBX के लिए माइक्रोफ़ोन चालू करें, फिर वापस आएँ.';

  @override
  String get callMicTitle => 'माइक्रोफ़ोन की अनुमति दें';

  @override
  String get callMicTurnOn => 'माइक्रोफ़ोन चालू करें';

  @override
  String get callMove => 'यह कॉल ले जाएँ';

  @override
  String get callMoveBack => 'इस फ़ोन पर वापस लाएँ';

  @override
  String get callMoveCall => 'कॉल ले जाएँ';

  @override
  String callMoveDone(String device) {
    return 'कॉल $device पर चली गई।';
  }

  @override
  String get callMoveFailed => 'कॉल नहीं भेजी जा सकी। यह यहीं रहेगी।';

  @override
  String callMoveFailedBusy(String device) {
    return '$device व्यस्त है। कॉल यहीं रहेगी।';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device ने अस्वीकार किया। कॉल यहीं रहेगी।';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device ने नहीं उठाया। कॉल यहीं रहेगी।';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return '$device पर किसी ने 1 नहीं दबाया। कॉल यहीं रहेगी।';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device तक नहीं पहुंचा जा सकता। कॉल यहीं रहेगी।';
  }

  @override
  String get callMoveMobile => 'मेरा मोबाइल';

  @override
  String get callMoveNone => 'आपका कोई दूसरा डिवाइस कनेक्ट नहीं है।';

  @override
  String callMoveRinging(String device) {
    return '$device पर बज रहा है…';
  }

  @override
  String get callNoise => 'शोर कम करना';

  @override
  String callNowOn(String device) {
    return 'अब $device पर';
  }

  @override
  String callOnHold(String time) {
    return 'होल्ड पर $time';
  }

  @override
  String get callPermAllow => 'अनुमति दें';

  @override
  String get callPermBluetoothReason => 'आपके हेडसेट पर कॉल ऑडियो भेजने के लिए NeoPBX को ब्लूटूथ की अनुमति चाहिए।';

  @override
  String get callPermMicReason => 'दूसरा व्यक्ति आपको सुन सके, इसके लिए NeoPBX को माइक्रोफ़ोन चाहिए।';

  @override
  String get callPermNotificationsReason =>
      'स्क्रीन लॉक होने पर आने वाली कॉल दिखाने के लिए NeoPBX को सूचनाओं की अनुमति चाहिए।';

  @override
  String get callQualityFair => 'ठीक-ठाक कनेक्शन';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'खराब कनेक्शन';

  @override
  String get callQualityReasonJitter => 'असमान देरी (जिटर)';

  @override
  String get callQualityReasonLatency => 'लंबी देरी';

  @override
  String get callQualityReasonNoAudio => 'कोई ऑडियो नहीं आ रहा';

  @override
  String get callQualityReasonPacketLoss => 'बहुत अधिक पैकेट लॉस';

  @override
  String callReconnecting(String seconds) {
    return 'फिर जुड़ रहा है, $seconds सेकंड';
  }

  @override
  String get callReply => 'संदेश से जवाब दें';

  @override
  String get callReplyBusy => 'मैं दूसरी कॉल पर हूँ. कृपया संदेश छोड़ें.';

  @override
  String get callReplyChat => 'क्या आप मुझे चैट संदेश भेज सकते हैं?';

  @override
  String get callReplyLater => 'मैं कुछ मिनट में वापस कॉल करूँगा.';

  @override
  String get callReplyOwn => 'या अपना लिखें';

  @override
  String get callReplySend => 'भेजें और अस्वीकार करें';

  @override
  String callReplyTitle(String name) {
    return '$name को जवाब दें';
  }

  @override
  String get callResume => 'फिर शुरू करें';

  @override
  String get callRouteCar => 'कार ऑडियो';

  @override
  String get callRouteWired => 'वायर्ड हेडसेट';

  @override
  String get callSecondCall => 'दूसरी कॉल';

  @override
  String get callSendNow => 'अभी ट्रांसफ़र करें';

  @override
  String get callSendVoicemail => 'वॉइसमेल पर भेजें';

  @override
  String get callStateConnecting => 'कनेक्ट हो रहा है';

  @override
  String get callStateDialing => 'कॉल हो रही है';

  @override
  String get callStateRemoteHeld => 'दूसरी तरफ़ ने होल्ड किया';

  @override
  String get callStateRingingOut => 'घंटी बज रही है';

  @override
  String get callSwap => 'बदलें';

  @override
  String get callSystemInCall => 'कॉल पर';

  @override
  String get callSystemIncoming => 'आने वाली कॉल';

  @override
  String get callSystemIncomingVideo => 'आने वाली वीडियो कॉल';

  @override
  String get callSystemMuted => 'म्यूट';

  @override
  String get callSystemOnHold => 'होल्ड पर';

  @override
  String get callSystemOnHoldMuted => 'होल्ड पर, म्यूट';

  @override
  String get callTakeFax => 'फ़ैक्स के रूप में लें';

  @override
  String get callTonesSent => 'भेजी गई टोन';

  @override
  String get callTransfer => 'ट्रांसफ़र करें';

  @override
  String callTransferDone(String name, String target) {
    return '$name अब $target के साथ हैं';
  }

  @override
  String callTransferSent(String name, String target) {
    return '$name को $target पर ट्रांसफ़र किया जा रहा है';
  }

  @override
  String callTransferTitle(String name) {
    return '$name को ट्रांसफ़र करें';
  }

  @override
  String get callVideo => 'वीडियो';

  @override
  String get callWeak => 'कमज़ोर कनेक्शन';

  @override
  String get callWeakDelay => 'कमज़ोर कनेक्शन: आपकी आवाज़ देर से पहुँच रही है';

  @override
  String get callWeakNote => 'कमज़ोर कनेक्शन: आपका नेटवर्क आवाज़ खो रहा है';

  @override
  String callWith(String name) {
    return '$name के साथ कॉल';
  }

  @override
  String get cancel => 'रद्द करना';

  @override
  String get carAddPerson => 'किसी को जोड़ें';

  @override
  String get carAddTo => 'कॉल में जोड़ें';

  @override
  String get carAnswer => 'उत्तर दें';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'उपलब्ध';

  @override
  String get carAway => 'दूर';

  @override
  String get carCall => 'कॉल करें';

  @override
  String get carCallBack => 'वापस कॉल करें';

  @override
  String carCalledLine(String line) {
    return '$line पर कॉल किया';
  }

  @override
  String get carCalling => 'कॉल हो रही है';

  @override
  String get carContacts => 'संपर्क';

  @override
  String get carDecline => 'अस्वीकार करें';

  @override
  String get carDelete => 'हटाएं';

  @override
  String get carDiscordChannels => 'Discord चैनल';

  @override
  String get carDoNotDisturb => 'परेशान न करें';

  @override
  String get carEmptyRoom => 'कमरे में कोई नहीं';

  @override
  String get carFavourites => 'पसंदीदा';

  @override
  String get carHangUp => 'कॉल काटें';

  @override
  String carHeldCall(String name) {
    return '$name, होल्ड पर';
  }

  @override
  String get carHold => 'होल्ड करें';

  @override
  String get carInUse => 'उपयोग में';

  @override
  String get carIncoming => 'आने वाली';

  @override
  String get carIncomingCall => 'आने वाली कॉल';

  @override
  String get carLockedText => 'पार्क होने पर NeoPBX अनलॉक करें।';

  @override
  String get carLockedTitle => 'NeoPBX लॉक है';

  @override
  String get carLoggedIn => 'लॉग इन';

  @override
  String get carLoggedOut => 'लॉग आउट';

  @override
  String get carMarkHeard => 'सुना हुआ चिह्नित करें';

  @override
  String get carMarkNew => 'नया चिह्नित करें';

  @override
  String get carMeetingLocked => 'लॉक है';

  @override
  String get carMeetings => 'मीटिंग और कमरे';

  @override
  String get carMicrophoneText => 'NeoPBX माइक्रोफ़ोन का उपयोग नहीं कर सकता। पार्क होने पर सेटिंग में इसकी अनुमति दें।';

  @override
  String get carMissed => 'छूटी हुई';

  @override
  String get carMore => 'और';

  @override
  String get carMute => 'म्यूट करें';

  @override
  String get carMuted => 'म्यूट';

  @override
  String get carNeedsPin => 'PIN चाहिए';

  @override
  String get carNewMessage => 'नया';

  @override
  String get carNoCalls => 'अभी कोई कॉल नहीं';

  @override
  String get carNoColleagues => 'कोई सहकर्मी नहीं';

  @override
  String get carNoContacts => 'कोई संपर्क नहीं';

  @override
  String get carNoFavourites => 'अभी कोई पसंदीदा नहीं';

  @override
  String get carNoMeetings => 'आज कोई मीटिंग नहीं';

  @override
  String get carNoNumber => 'कोई नंबर नहीं';

  @override
  String get carNoPhoneOnline => 'कोई फ़ोन ऑनलाइन नहीं';

  @override
  String get carNoQueues => 'आप किसी कतार में नहीं हैं';

  @override
  String get carNoVoicemail => 'कोई वॉइसमेल नहीं';

  @override
  String get carNotByPhone => 'फ़ोन से नहीं';

  @override
  String get carOffline => 'ऑफ़लाइन';

  @override
  String get carOfflineText => 'नेटवर्क नहीं है। NeoPBX अपने आप फिर से जुड़ जाएगा।';

  @override
  String get carOnCall => 'कॉल पर';

  @override
  String get carOnHold => 'होल्ड पर';

  @override
  String get carOtherCalls => 'अन्य कॉल';

  @override
  String get carOutgoing => 'जाने वाली';

  @override
  String carPeopleInRoom(String count) {
    return 'कमरे में $count';
  }

  @override
  String get carPhoneSystem => 'फ़ोन सिस्टम';

  @override
  String get carPlay => 'चलाएं';

  @override
  String get carQueues => 'कतारें';

  @override
  String get carRecent => 'हाल के';

  @override
  String get carReconnecting => 'फिर से जुड़ रहा है';

  @override
  String get carResume => 'फिर शुरू करें';

  @override
  String get carRinging => 'बज रहा है';

  @override
  String get carRooms => 'कॉन्फ़्रेंस रूम';

  @override
  String get carRunningNow => 'अभी चल रही है';

  @override
  String get carSignedOutText => 'पार्क होने पर NeoPBX में साइन इन करें।';

  @override
  String get carSignedOutTitle => 'साइन इन नहीं है';

  @override
  String carStartsAt(String time) {
    return '$time बजे शुरू';
  }

  @override
  String get carStatus => 'स्थिति';

  @override
  String get carStop => 'रोकें';

  @override
  String get carSwap => 'बदलें';

  @override
  String get carTalking => 'कॉल पर';

  @override
  String get carTeam => 'टीम';

  @override
  String get carToday => 'आज';

  @override
  String get carTransfer => 'ट्रांसफ़र करें';

  @override
  String get carTransferTo => 'इन्हें ट्रांसफ़र करें';

  @override
  String get carUnmute => 'अनम्यूट करें';

  @override
  String get carUnreachableText => 'फ़ोन सिस्टम जवाब नहीं दे रहा। NeoPBX अपने आप फिर से कोशिश करेगा।';

  @override
  String get carVoicemail => 'वॉइसमेल';

  @override
  String carWaiting(String count) {
    return '$count प्रतीक्षा में';
  }

  @override
  String get carYourRoom => 'आपका कमरा';

  @override
  String get chatActionFailed => 'यह काम नहीं कर सका। फिर प्रयास करें।';

  @override
  String get chatAddMember => 'जोड़ें';

  @override
  String get chatAddPeople => 'लोग जोड़ें';

  @override
  String get chatAttach => 'फ़ाइलें जोड़ें';

  @override
  String get chatAttachedFiles => 'जुड़ी हुई फ़ाइलें';

  @override
  String get chatBackToList => 'बातचीत सूची पर लौटें';

  @override
  String get chatCameraOff =>
      'NeoPBX के लिए कैमरा बंद है। फ़ोन की सेटिंग में NeoPBX के लिए कैमरा चालू करें, फिर दोबारा कोशिश करें।';

  @override
  String get chatCameraUnavailable => 'इस डिवाइस पर कैमरा उपलब्ध नहीं है।';

  @override
  String get chatCancelEdit => 'बदलाव रोकें';

  @override
  String get chatCancelReply => 'उत्तर देना रोकें';

  @override
  String get chatChooseFile => 'फ़ाइल चुनें';

  @override
  String get chatChooseMembers => 'सदस्य चुनें';

  @override
  String get chatChoosePerson => 'कोई व्यक्ति चुनें';

  @override
  String get chatChoosePhoto => 'फ़ोटो चुनें';

  @override
  String get chatClose => 'निपटाया चिह्नित करें';

  @override
  String get chatCloseText => 'यह खुली सूचियों से हट जाती है। इस व्यक्ति का नया संदेश नई बातचीत शुरू करता है।';

  @override
  String chatCloseTitle(String title) {
    return '$title को निपटाया चिह्नित करें?';
  }

  @override
  String get chatClosedDone => 'बातचीत निपटाई गई चिह्नित की गई।';

  @override
  String get chatClosedNotice => 'यह बातचीत निपटाई जा चुकी है। उत्तर देने के लिए इसे फिर खोलें।';

  @override
  String get chatContactOptedOut => 'संदेश नहीं चाहता (STOP)';

  @override
  String get chatConversationActions => 'बातचीत की क्रियाएँ';

  @override
  String get chatConversations => 'बातचीत';

  @override
  String get chatCopied => 'क्लिपबोर्ड पर कॉपी किया गया';

  @override
  String get chatCopy => 'कॉपी करें';

  @override
  String get chatDayToday => 'आज';

  @override
  String get chatDayYesterday => 'कल';

  @override
  String get chatDecline => 'अस्वीकार करें';

  @override
  String get chatDelete => 'हटाएँ';

  @override
  String get chatDeleteMessage => 'संदेश हटाएँ';

  @override
  String get chatDeleteMessageText =>
      'बातचीत में सभी को दिखेगा कि एक संदेश हटाया गया। इसका टेक्स्ट और फ़ाइलें हट जाएँगी।';

  @override
  String get chatDeleteMessageTitle => 'यह संदेश हटाएँ?';

  @override
  String get chatDeleteText => 'बातचीत के सभी संदेश और फ़ाइलें सबके लिए हटा दी जाएँगी।';

  @override
  String chatDeleteTitle(String title) {
    return '$title हटाएँ?';
  }

  @override
  String get chatDeliveryDelivered => 'पहुँचाया गया';

  @override
  String get chatDeliveryFailed => 'नहीं पहुँचा';

  @override
  String get chatDeliveryQueued => 'भेजने की प्रतीक्षा में';

  @override
  String get chatDeliverySent => 'भेजा गया';

  @override
  String get chatDepartment => 'विभाग';

  @override
  String get chatDepartmentConversation => 'विभाग में सभी';

  @override
  String chatDraftPrefix(String text) {
    return 'ड्राफ़्ट: $text';
  }

  @override
  String get chatEdit => 'बदलें';

  @override
  String get chatEdited => 'बदला गया';

  @override
  String get chatEditing => 'आपका संदेश बदला जा रहा है';

  @override
  String get chatEmptyText => 'सहकर्मियों के साथ चैट और बाहर से आए संदेश यहाँ दिखते हैं.';

  @override
  String get chatEmptyTitle => 'अभी कोई बातचीत नहीं';

  @override
  String get chatExtension => 'एक्सटेंशन';

  @override
  String get chatFileOpenFailed => 'फ़ाइल खोली नहीं जा सकी।';

  @override
  String chatFileTooLarge(String max) {
    return 'फ़ाइल $max से बड़ी है।';
  }

  @override
  String get chatFileTypeNotAllowed => 'इस प्रकार की फ़ाइल की अनुमति नहीं है।';

  @override
  String chatFilesCount(String count) {
    return 'फ़ाइलें: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'प्रति संदेश अधिकतम $max फ़ाइलें।';
  }

  @override
  String get chatForbidden => 'आपके पास इसके लिए अनुमति नहीं है।';

  @override
  String get chatGroupTitle => 'समूह का नाम';

  @override
  String get chatLeave => 'छोड़ें';

  @override
  String get chatLeaveText => 'अब आपको यह समूह और इसके संदेश नहीं दिखेंगे।';

  @override
  String chatLeaveTitle(String title) {
    return '$title छोड़ें?';
  }

  @override
  String get chatLinkOpenFailed => 'लिंक खोला नहीं जा सका।';

  @override
  String get chatLoadFailed => 'चैट लोड नहीं हो सका।';

  @override
  String get chatLoadOlder => 'पुराने संदेश लोड करें';

  @override
  String get chatLoadingConversations => 'बातचीत लोड हो रही हैं।';

  @override
  String get chatLoadingMembers => 'सदस्य लोड हो रहे हैं।';

  @override
  String get chatLoadingMessages => 'संदेश लोड हो रहे हैं।';

  @override
  String get chatLoadingPeople => 'लोग लोड हो रहे हैं।';

  @override
  String chatLost(String title) {
    return 'अब आपको बातचीत $title नहीं दिखती।';
  }

  @override
  String get chatMakeAdmin => 'व्यवस्थापक बनाएँ';

  @override
  String get chatMakeMember => 'सदस्य बनाएँ';

  @override
  String get chatMakeOwner => 'समूह सौंपें';

  @override
  String chatMemberActions(String name) {
    return '$name के लिए क्रियाएँ';
  }

  @override
  String get chatMembers => 'सदस्य';

  @override
  String chatMembersCount(String count) {
    return 'सदस्य: $count';
  }

  @override
  String get chatMembersFailed => 'सदस्य लोड नहीं हो सके।';

  @override
  String chatMembersTitle(String title) {
    return '$title के सदस्य';
  }

  @override
  String get chatMessageActions => 'संदेश की क्रियाएँ';

  @override
  String get chatMessageDeleted => 'यह संदेश हटा दिया गया।';

  @override
  String chatMessageTo(String title) {
    return '$title को संदेश';
  }

  @override
  String chatMessagesLabel(String title) {
    return '$title के साथ संदेश';
  }

  @override
  String get chatMessagesMatching => 'संदेश';

  @override
  String get chatMute => 'म्यूट करें';

  @override
  String get chatMuted => 'म्यूट किया गया। किसी संदेश में आपका नाम आने पर ही सूचना मिलेगी।';

  @override
  String get chatNew => 'नई बातचीत';

  @override
  String get chatNewDirect => 'एक व्यक्ति';

  @override
  String get chatNewGroup => 'एक समूह';

  @override
  String get chatNewKind => 'बातचीत का प्रकार';

  @override
  String get chatNewMessage => 'नया संदेश';

  @override
  String chatNewMessageFrom(String name) {
    return '$name से नया संदेश';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'नई बातचीत';

  @override
  String get chatNoConversation => 'कोई बातचीत खुली नहीं है';

  @override
  String get chatNoConversationsFiltered => 'कोई बातचीत मेल नहीं खाई।';

  @override
  String get chatNoMembers => 'कोई सदस्य नहीं।';

  @override
  String get chatNoMessages => 'अभी कोई संदेश नहीं है। पहला संदेश लिखें।';

  @override
  String get chatNoPeople => 'अभी ऐसा कोई नहीं है जिससे आप चैट कर सकें।';

  @override
  String get chatNoPeopleFound => 'कोई मेल नहीं खाया।';

  @override
  String get chatNoPermission => 'आपको यह करने की अनुमति नहीं है। किसी व्यवस्थापक से पूछें।';

  @override
  String get chatNoSmsNumbers => 'आपका कोई भी नंबर अभी SMS प्राप्त नहीं करता।';

  @override
  String get chatNotificationChannel => 'चैट संदेश';

  @override
  String get chatNotificationMarkRead => 'पढ़ा हुआ चिह्नित करें';

  @override
  String get chatNotificationReply => 'जवाब दें';

  @override
  String get chatNotificationReplyHint => 'जवाब लिखें';

  @override
  String get chatNumbersFailed => 'SMS नंबर लोड नहीं हो सके।';

  @override
  String chatOfferedTo(String name) {
    return '$name को ऑफ़र की गई';
  }

  @override
  String get chatOfferedToYou => 'आपको ऑफ़र की गई';

  @override
  String get chatOffline => 'ऑफ़लाइन';

  @override
  String get chatOfflineQueued => 'कनेक्शन की प्रतीक्षा में';

  @override
  String get chatOnline => 'ऑनलाइन';

  @override
  String get chatOpen => 'खोलें';

  @override
  String get chatOpenFile => 'फ़ाइल खोलें';

  @override
  String get chatPeopleFailed => 'लोग लोड नहीं हो सके।';

  @override
  String chatPersonInfo(String name) {
    return '$name का विवरण';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'इस फ़ोटो से स्थान डेटा नहीं हटाया जा सका। इसे JPEG या PNG के रूप में सहेजें, या $chooseFile का उपयोग करें।';
  }

  @override
  String get chatPick => 'सूची से कोई बातचीत चुनें।';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'त्वरित जवाब';

  @override
  String get chatReadOnlyNotice => 'उत्तर देने के लिए बातचीत अपने हाथ में लें।';

  @override
  String chatRemoveFile(String name) {
    return '$name हटाएँ';
  }

  @override
  String get chatRemoveMember => 'हटाएँ';

  @override
  String get chatRemoveMemberText => 'उन्हें अब यह समूह और इसके संदेश नहीं दिखेंगे।';

  @override
  String chatRemoveMemberTitle(String name) {
    return '$name को हटाएँ?';
  }

  @override
  String get chatRename => 'नाम बदलें';

  @override
  String get chatRenameTitle => 'समूह का नाम बदलें';

  @override
  String get chatReopen => 'फिर खोलें';

  @override
  String get chatReply => 'जवाब दें';

  @override
  String chatReplyingTo(String name) {
    return '$name को उत्तर';
  }

  @override
  String get chatRetry => 'फिर से प्रयास करें';

  @override
  String get chatRoleAdmin => 'व्यवस्थापक';

  @override
  String get chatRoleMember => 'सदस्य';

  @override
  String get chatRoleOwner => 'स्वामी';

  @override
  String get chatSaveEdit => 'सहेजें';

  @override
  String get chatSaveFile => 'फ़ाइल सहेजें';

  @override
  String get chatSearchConversations => 'बातचीत खोजें';

  @override
  String get chatSearchPeople => 'लोग खोजें';

  @override
  String get chatSeen => 'देखा गया';

  @override
  String get chatSend => 'भेजें';

  @override
  String get chatSendFailed => 'संदेश भेजा नहीं जा सका।';

  @override
  String get chatSending => 'भेजा जा रहा है';

  @override
  String get chatShowAll => 'सभी';

  @override
  String get chatShowClosed => 'बंद';

  @override
  String get chatShowExternal => 'ग्राहक';

  @override
  String get chatShowLabel => 'दिखाएँ';

  @override
  String get chatShowMine => 'मेरी';

  @override
  String get chatShowTeam => 'टीम';

  @override
  String get chatShowWaiting => 'प्रतीक्षा में';

  @override
  String get chatSignedOut => 'संदेश पढ़ने और भेजने के लिए फिर से साइन इन करें।';

  @override
  String get chatSmsFirstMessage => 'पहला संदेश';

  @override
  String get chatSmsFrom => 'इस नंबर से भेजें';

  @override
  String get chatSmsTo => 'इस नंबर पर';

  @override
  String get chatSmsToHint => 'जैसे आप डायल करते हैं, जैसे 030 23125821।';

  @override
  String chatSmsVia(String number) {
    return '$number को SMS';
  }

  @override
  String get chatSomeone => 'कोई व्यक्ति';

  @override
  String get chatStart => 'शुरू करें';

  @override
  String get chatStartFailed => 'बातचीत शुरू नहीं हो सकी।';

  @override
  String get chatStateActive => 'ली गई';

  @override
  String get chatStateClosed => 'बंद';

  @override
  String get chatStateWaiting => 'प्रतीक्षा में';

  @override
  String chatSystemClosed(String name) {
    return '$name ने बातचीत को निपटाया चिह्नित किया।';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return '$days दिनों तक कोई संदेश न आने पर बंद किया गया।';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name फिर से संदेश चाहते हैं।';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name ने आगे संदेश न भेजने का अनुरोध किया।';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name ने समूह $title शुरू किया।';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name ने समूह का नाम बदलकर $title किया।';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name ने $member को जोड़ा।';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name ने समूह छोड़ दिया।';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name ने $member को हटाया।';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name ने $member को व्यवस्थापक बनाया।';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name ने $member को सदस्य बनाया।';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name ने समूह $member को सौंपा।';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name ने बातचीत फिर से खोली।';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name ने बातचीत ले ली।';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name ने बातचीत को वापस $to भेजा।';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name ने बातचीत $to को सौंपी।';
  }

  @override
  String get chatSystemVisitorEnded => 'एक एजेंट ने आगंतुक की चैट समाप्त कर दी।';

  @override
  String get chatSystemVisitorLeft => 'आगंतुक ने चैट छोड़ दी।';

  @override
  String get chatSystemVisitorMissed => 'किसी ने समय पर जवाब नहीं दिया। आगंतुक से संदेश छोड़ने को कहा गया।';

  @override
  String get chatSystemVisitorOfflineMessage => 'जब कोई उपलब्ध नहीं था, तब आगंतुक ने एक संदेश छोड़ा।';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'लें';

  @override
  String get chatTakePhoto => 'फ़ोटो लें';

  @override
  String chatTakenBy(String name) {
    return '$name के साथ';
  }

  @override
  String get chatTeamArchived => 'एक बैकअप लक्ष्य पर संग्रहित';

  @override
  String chatTooLong(String max) {
    return 'संदेश $max अक्षरों से लंबा है।';
  }

  @override
  String get chatTranscriptHint => 'मेल न भेजने के लिए खाली छोड़ें।';

  @override
  String get chatTranscriptTo => 'प्रतिलेख इस मेल पर भेजें';

  @override
  String get chatTransfer => 'सौंपें';

  @override
  String chatTransferBack(String name) {
    return 'वापस $name पर, जहाँ पहला उत्तर देने वाला इसे ले लेता है';
  }

  @override
  String get chatTransferFailed => 'बातचीत सौंपी नहीं जा सकी।';

  @override
  String chatTransferTitle(String title) {
    return '$title सौंपें';
  }

  @override
  String chatTypingMany(String count) {
    return 'टाइप करने वाले लोग: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name टाइप कर रहे हैं।';
  }

  @override
  String get chatUnmute => 'म्यूट हटाएँ';

  @override
  String get chatUploadFailed => 'फ़ाइल अपलोड नहीं हो सकी।';

  @override
  String chatUploading(String percent) {
    return 'अपलोड हो रहा है, $percent%';
  }

  @override
  String get chatWriteMessage => 'संदेश लिखें';

  @override
  String get chatYou => 'आप';

  @override
  String chatYouNamed(String name) {
    return '$name (आप)';
  }

  @override
  String get close => 'बंद करना';

  @override
  String get commonBack => 'वापस';

  @override
  String get commonContinue => 'जारी रखें';

  @override
  String get commonCopied => 'क्लिपबोर्ड पर कॉपी किया गया';

  @override
  String get commonDone => 'हो गया';

  @override
  String get commonLoading => 'लोड हो रहा है...';

  @override
  String get commonNobodyMatches => 'कोई मेल नहीं खाता.';

  @override
  String get commonNone => 'कोई नहीं';

  @override
  String get commonOff => 'बंद';

  @override
  String get commonOn => 'चालू';

  @override
  String get commonReadOnlyPage => 'आप यह पेज देख सकते हैं, पर इसे बदल नहीं सकते।';

  @override
  String get commonRefresh => 'रीफ़्रेश करें';

  @override
  String get commonRetry => 'फिर से कोशिश करें';

  @override
  String get commonToday => 'आज';

  @override
  String get commonYesterday => 'कल';

  @override
  String get contactKindFax => 'फ़ैक्स';

  @override
  String get contactKindHome => 'घर';

  @override
  String get contactKindMobile => 'मोबाइल';

  @override
  String get contactKindOther => 'अन्य';

  @override
  String get contactKindWork => 'काम';

  @override
  String get contactsCompany => 'कंपनी';

  @override
  String get contactsEmail => 'ईमेल';

  @override
  String get contactsEmptyText => 'आपके फ़ोन सिस्टम की फ़ोनबुक के संपर्क यहाँ दिखते हैं।';

  @override
  String get contactsEmptyTitle => 'अभी कोई संपर्क नहीं';

  @override
  String get contactsLoadFailed => 'फ़ोनबुक लोड नहीं हो सकी।';

  @override
  String contactsMoreThanShown(String count) {
    return 'पहले $count दिखाए जा रहे हैं। बाकी खोजने के लिए खोजें।';
  }

  @override
  String get contactsNoMatch => 'खोज से कुछ मेल नहीं खाता।';

  @override
  String get contactsNotFound => 'संपर्क नहीं मिला';

  @override
  String get contactsOnPhone => 'इस फ़ोन पर';

  @override
  String get contactsPermissionAllow => 'संपर्कों की अनुमति दें';

  @override
  String get contactsPermissionDeniedText =>
      'फ़ोन की सेटिंग में संपर्कों की अनुमति बंद है। संपर्क केवल इस डिवाइस पर रहते हैं और कभी अपलोड नहीं होते।';

  @override
  String get contactsPermissionText =>
      'NeoPBX आपके फ़ोन के संपर्कों को केवल इस डिवाइस पर पढ़ता है और कभी अपलोड नहीं करता।';

  @override
  String get contactsPermissionTitle => 'इस फ़ोन पर संपर्क';

  @override
  String get contactsPersonal => 'निजी';

  @override
  String get contactsPhoneEmptyText => 'आपके फ़ोन की पता पुस्तिका में फ़ोन नंबर वाले संपर्क यहाँ दिखते हैं।';

  @override
  String get contactsPhoneEmptyTitle => 'इस फ़ोन पर कोई संपर्क नहीं';

  @override
  String get contactsPhonebook => 'फ़ोनबुक';

  @override
  String get contactsSearch => 'संपर्क खोजें';

  @override
  String get contactsSourceCompany => 'कंपनी फ़ोनबुक';

  @override
  String get contactsSourcePersonal => 'व्यक्तिगत फ़ोनबुक';

  @override
  String get dayFriday => 'शुक्रवार';

  @override
  String get dayMonday => 'सोमवार';

  @override
  String get daySaturday => 'शनिवार';

  @override
  String get daySunday => 'रविवार';

  @override
  String get dayThursday => 'गुरुवार';

  @override
  String get dayTuesday => 'मंगलवार';

  @override
  String get dayWednesday => 'बुधवार';

  @override
  String get decline => 'अस्वीकार करें';

  @override
  String get deleteLabel => 'हटाएँ';

  @override
  String get desktopAppLockHint =>
      'Windows Hello, Touch ID या कंप्यूटर के पासवर्ड से ऐप खोलना लॉक करता है। आने वाली कॉल और सूचनाएँ फिर भी दिखती हैं।';

  @override
  String get desktopAppLockUnavailable => 'पहले इस कंप्यूटर पर Windows Hello या Touch ID सेट करें।';

  @override
  String get desktopCallPageAnswered => 'जब मैं उत्तर दूँ';

  @override
  String desktopCallPageHint(String number) {
    return 'एक वेब पता जिसमें कॉल करने वाले के नंबर की जगह $number हो, जैसे आपके ग्राहक सिस्टम में खोज। कुछ न खोलने के लिए खाली छोड़ें।';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'ऐसा वेब पता लिखें जो https:// से शुरू हो और जिसमें $number एक बार हो।';
  }

  @override
  String get desktopCallPageRinging => 'जब घंटी बजे';

  @override
  String get desktopCallPageTitle => 'आने वाली कॉल के लिए पेज';

  @override
  String get desktopClearSearch => 'खोज साफ़ करें';

  @override
  String get desktopCloseToTray => 'बंद करने पर भी चलाते रहें';

  @override
  String get desktopDock => 'डॉक करें';

  @override
  String get desktopDockMainScreen => 'मुख्य स्क्रीन';

  @override
  String desktopDockScreen(String number) {
    return 'स्क्रीन $number';
  }

  @override
  String get desktopDockToEdge => 'स्क्रीन के किनारे पर डॉक करें';

  @override
  String get desktopDockWhere => 'NeoPBX कहाँ डॉक हो?';

  @override
  String get desktopDockWhereText =>
      'इस स्क्रीन के दोनों ओर दूसरे मॉनिटर शुरू होते हैं। एक स्क्रीन और एक किनारा चुनें।';

  @override
  String get desktopEnrolAccountNote =>
      'जारी रखने से पहले पक्का करें कि आप इस फ़ोन सिस्टम पर भरोसा करते हैं। यह इस कंप्यूटर को उस खाते में साइन इन करेगा जिसने कोड बनाया।';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'इस कंप्यूटर पर इस फ़ोन सिस्टम में पहले से $account साइन इन है। जारी रखने पर वह साइन-इन बदल जाएगा।';
  }

  @override
  String get desktopFaxBackgroundOff => 'प्रिंटआउट प्रिंट कतार में तब तक रुके रहते हैं जब तक आप NeoPBX नहीं खोलते।';

  @override
  String get desktopFaxBackgroundSwitch => 'कुछ प्रिंट होने पर NeoPBX खोलें';

  @override
  String get desktopFaxNotSaved => 'प्रिंटर की सेटिंग सेव नहीं हो सकीं। प्रिंटर को फिर से सेट अप करें।';

  @override
  String get desktopFaxPopupAdd => 'पृष्ठ जोड़ें';

  @override
  String get desktopFaxPopupAnother => 'एक और प्रिंटआउट आया है';

  @override
  String get desktopFaxPopupCancelled => 'प्रिंट रद्द कर दिया गया।';

  @override
  String get desktopFaxPopupMore => 'और विकल्प';

  @override
  String get desktopFaxPopupNotAllowed => 'यह खाता फ़ैक्स नहीं भेज सकता। कुछ नहीं भेजा गया।';

  @override
  String get desktopFaxPopupPrintout => 'प्रिंटआउट';

  @override
  String get desktopFaxPopupReceiving => 'प्रिंटआउट प्राप्त हो रहा है';

  @override
  String get desktopFaxPopupWaitingServer => 'फ़ोन सिस्टम की प्रतीक्षा हो रही है।';

  @override
  String get desktopFaxPreviewReadyOff => 'प्रिंटआउट लगभग एक सेकंड बाद दिखते हैं।';

  @override
  String get desktopFaxPreviewReadySwitch => 'फ़ैक्स पूर्वावलोकन तैयार रखें';

  @override
  String get desktopFaxPrintoutsLostOne => 'NeoPBX बंद होने पर 1 प्रिंटआउट खो गया। इसे फिर से प्रिंट करें।';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return 'NeoPBX बंद होने पर $count प्रिंटआउट खो गए। इन्हें फिर से प्रिंट करें।';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 प्रिंटआउट इंतज़ार में';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count प्रिंटआउट इंतज़ार में';
  }

  @override
  String get desktopFaxQuitBack => 'वापस जाएं';

  @override
  String get desktopFaxQuitDiscard => 'बंद करें और हटाएं';

  @override
  String get desktopFaxQuitUnknown =>
      'हो सकता है कि कुछ प्रिंटआउट इंतज़ार में हों। प्रिंटर देखने के लिए वापस जाएँ या ऐप बंद करके उन्हें हटा दें।';

  @override
  String get desktopFaxQuitWaitingOne => '1 प्रिंटआउट इंतज़ार में है और हटा दिया जाएगा।';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count प्रिंटआउट इंतज़ार में हैं और हटा दिए जाएंगे।';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'किसी दूसरे अकाउंट का प्रिंट हटा दिया गया। NeoPBX Fax सिर्फ़ आपके अकाउंट के प्रिंट लेता है।';

  @override
  String get desktopFaxRefusedFull =>
      'प्रिंट नहीं लिया गया: बहुत सारे पेज इंतज़ार कर रहे हैं। पहले उन्हें भेजें या रद्द करें।';

  @override
  String get desktopFaxRemove => 'प्रिंटर हटाओ';

  @override
  String get desktopFaxSettingsTitle => 'फ़ैक्स प्रिंटर';

  @override
  String get desktopFaxSetup => 'प्रिंटर सेट अप करें';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'बैकग्राउंड में प्रिंट करने के लिए NeoPBX को एडमिन अधिकारों के बिना फिर से शुरू करें।';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name तैयार है।';
  }

  @override
  String get desktopFaxStateBusy => 'प्रिंटर सेट अप हो रहा है';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'फ़ैक्स प्रिंटर $host पर उपयोग में है।';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name पहले की तरह काम करता है। एक अपडेट पूरा करने के लिए एडमिन इसे एक बार फिर सेट अप करता है।';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'इस कंप्यूटर पर किसी दूसरे प्रिंटर का नाम पहले से फ़ैक्स प्रिंटर का नाम है। एक व्यवस्थापक उसका नाम बदलता है या उसे हटाता है, फिर फ़ैक्स प्रिंटर सेट अप करता है।';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'आपका खाता प्रिंटर नहीं जोड़ सकता। कोई व्यवस्थापक एक बार इसकी अनुमति दे सकता है।';

  @override
  String get desktopFaxStateNoSpooler =>
      'इस कंप्यूटर में कोई प्रिंट सिस्टम नहीं है। फ़ैक्स प्रिंटर इस्तेमाल करने के लिए CUPS इंस्टॉल करें।';

  @override
  String get desktopFaxStatePolicyOff => 'आपके व्यवस्थापक ने फ़ैक्स प्रिंटर बंद कर दिया है।';

  @override
  String get desktopFaxStatePortTaken =>
      'कोई दूसरा प्रोग्राम फ़ैक्स प्रिंटर का पोर्ट इस्तेमाल कर रहा है। प्रिंटर को किसी खाली पोर्ट पर ले जाने के लिए उसे सेट अप करें।';

  @override
  String get desktopFaxStateProfileMismatch =>
      'फ़ैक्स प्रिंटर उस फ़ोल्डर का उपयोग नहीं कर सकता जहाँ NeoPBX अपना डेटा रखता है। अपने व्यवस्थापक से संपर्क करें।';

  @override
  String desktopFaxStateReady(String name) {
    return '$name तैयार है। NeoPBX बंद होने पर प्रिंट, प्रिंट कतार में इंतज़ार करते हैं।';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'किसी व्यवस्थापक को फ़ैक्स प्रिंटर फिर से सेट अप करना होगा।';

  @override
  String get desktopFaxStateSignedOut =>
      'प्रिंटर तब दिखता है जब आप ऐसे फ़ोन सिस्टम में साइन इन होते हैं जहाँ से आप फ़ैक्स भेज सकते हैं।';

  @override
  String desktopFaxStateStuck(String name) {
    return 'आपके खाते को $name हटाने की अनुमति नहीं है। किसी प्रशासक से इस कंप्यूटर की प्रिंटर सेटिंग में इसे हटाने के लिए कहें।';
  }

  @override
  String get desktopFaxStorage => 'फ़ैक्स प्रिंटर कीरिंग तक नहीं पहुँच सकता। इसे अनलॉक करके फिर कोशिश करें।';

  @override
  String get desktopFaxUnavailable => 'फ़ैक्स प्रिंटर उपलब्ध नहीं है। इस कंप्यूटर के प्रिंटर जाँचें और फिर कोशिश करें।';

  @override
  String get desktopFaxUnreadable => 'प्रिंट पढ़ा नहीं जा सका। इसे फिर से प्रिंट करें।';

  @override
  String get desktopIncomingTitle => 'आने वाली कॉल';

  @override
  String get desktopKeepInTray => 'विंडो बंद करने पर ट्रे में चलता रहे';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => 'स्पेस';

  @override
  String get desktopLinkEmergency => 'यह आपातकालीन नंबर है। कॉल करने से पहले इसे जाँच लें।';

  @override
  String desktopLinkFrom(String scheme) {
    return '$scheme लिंक से';
  }

  @override
  String get desktopLinkNoSystem => 'पहले एक फ़ोन सिस्टम जोड़ें, फिर लिंक दोबारा खोलें.';

  @override
  String get desktopLinkPrefill => 'डायल पैड में डालें';

  @override
  String get desktopLinkTitle => 'फ़ोन लिंक से कॉल करें';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX लॉग नहीं लिख रहा है, क्योंकि वह इस फ़ोल्डर को निजी नहीं बना सकता। फ़ोल्डर हटाएँ, फिर NeoPBX को फिर से शुरू करें।';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX लॉग नहीं लिख रहा है, क्योंकि वह इस फ़ोल्डर में लिख नहीं सकता। डिस्क में खाली जगह जाँचें, फिर NeoPBX को फिर से शुरू करें।';

  @override
  String get desktopMicText =>
      'कॉल करने और लेने के लिए NeoPBX को माइक्रोफ़ोन चाहिए। कंप्यूटर की सेटिंग में NeoPBX के लिए माइक्रोफ़ोन की अनुमति दें, फिर वापस आएँ।';

  @override
  String get desktopMoveBack => 'वापस इस कंप्यूटर पर लाएँ';

  @override
  String get desktopNameOnComputer => 'इस कंप्यूटर पर नाम';

  @override
  String get desktopNotifyPermissionOff => 'कंप्यूटर की सेटिंग में सूचनाएँ बंद हैं।';

  @override
  String get desktopOfflineTitle => 'सर्वर तक पहुँचा नहीं जा सकता';

  @override
  String get desktopOpenLinks => 'फ़ोन लिंक (tel:, callto: और sip:) को NeoPBX से खोलें';

  @override
  String get desktopOpenLogFolder => 'लॉग फ़ोल्डर खोलें';

  @override
  String get desktopOpenSystemSettings => 'सिस्टम सेटिंग खोलें';

  @override
  String get desktopPaperFailed => 'इस कंप्यूटर के प्रिंटर पढ़े नहीं जा सकते।';

  @override
  String desktopPaperRefused(String printers) {
    return 'एक एडमिन ने $printers को हटा दिया। इन्हें फिर से देने के लिए इसे बंद करके चालू करें।';
  }

  @override
  String get desktopPaperSwitch => 'मिले हुए फ़ैक्स इस कंप्यूटर के प्रिंटर पर प्रिंट करें';

  @override
  String get desktopPasskeyNone => 'इस कंप्यूटर पर इस फ़ोन सिस्टम के लिए कोई पासकी नहीं मिली।';

  @override
  String get desktopPhoneLinks => 'फ़ोन लिंक NeoPBX में खोलें';

  @override
  String desktopPolicyClosed(String reason) {
    return 'इस कंप्यूटर की नीति पढ़ी नहीं जा सकती: $reason। जब तक यह पढ़ी न जा सके, फ़ैक्स प्रिंटर और साइन-इन पर शुरू होना बंद रहेंगे।';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'इस कंप्यूटर की नीति पढ़ी नहीं जा सकती: $reason। इसने पिछली बार जो तय किया था, वही लागू है।';
  }

  @override
  String get desktopPolicyNote => 'आपके व्यवस्थापक ने इस कंप्यूटर के लिए इनमें से कुछ सेटिंग सेट की हैं।';

  @override
  String get desktopPolicyReasonJson => 'फ़ाइल मान्य JSON नहीं है';

  @override
  String get desktopPolicyReasonLink => 'फ़ाइल एक लिंक है';

  @override
  String get desktopPolicyReasonOther => 'इसकी जाँच नहीं हो सकी';

  @override
  String get desktopPolicyReasonOwner => 'इसका स्वामी व्यवस्थापक नहीं है';

  @override
  String get desktopPolicyReasonSize => 'फ़ाइल बहुत बड़ी है';

  @override
  String get desktopPolicyReasonUnchecked => 'इस कंप्यूटर पर फ़ाइल की जाँच नहीं हो सकी';

  @override
  String get desktopPolicyReasonWritable => 'अन्य खाते फ़ाइल या उसका फ़ोल्डर बदल सकते हैं';

  @override
  String desktopPolicyRefused(String reason) {
    return 'एक नीति फ़ाइल मिली, लेकिन उसका उपयोग नहीं होता: $reason।';
  }

  @override
  String get desktopPolicySet => 'आपके व्यवस्थापक ने सेट किया';

  @override
  String desktopPopupOn(String line) {
    return '$line पर';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'कॉल काटने का संदेश अभी सर्वर तक नहीं पहुँचा है, इसलिए दूसरी ओर का व्यक्ति शायद अब भी जुड़ा है। अगर NeoPBX चलता रहे, तो सर्वर वापस आते ही वह इसे भेज देगा।';

  @override
  String get desktopRecoveryText =>
      'अगर आप यह कंप्यूटर इस्तेमाल नहीं कर पाते, तो हर कोड आपको एक बार साइन इन करता है। इन्हें सुरक्षित जगह रखें। ये आपको सिर्फ़ अभी दिखेंगे।';

  @override
  String get desktopRemoveFromComputer => 'इस कंप्यूटर से हटाएँ';

  @override
  String get desktopRingDevice => 'इस पर रिंग करें';

  @override
  String get desktopRingDeviceGone => 'जुड़ा नहीं है: कंप्यूटर के आउटपुट पर बजता है';

  @override
  String get desktopRingNeedsMicrophone => 'हेडसेट पर घंटी बजाने के लिए NeoPBX को माइक्रोफ़ोन की अनुमति चाहिए।';

  @override
  String get desktopRingToneSystem => 'डिफ़ॉल्ट';

  @override
  String get desktopSameAsComputer => 'कंप्यूटर के समान';

  @override
  String get desktopSearchAccount => 'खाता सर्वर पता';

  @override
  String get desktopSearchBrowser => 'URL CRM वेबसाइट ब्राउज़र कॉलर';

  @override
  String get desktopSearchChat => 'चैट पूर्वावलोकन गोपनीयता सूचना';

  @override
  String get desktopSearchClipboard => 'क्लिपबोर्ड पेस्ट नंबर';

  @override
  String get desktopSearchDock => 'स्क्रीन मॉनिटर डॉक जगह';

  @override
  String get desktopSearchLogout => 'साइन आउट लॉग आउट डिस्कनेक्ट';

  @override
  String get desktopSearchPrinter => 'प्रिंटर प्रिंट फ़ैक्स कतार';

  @override
  String get desktopSearchShortcut => 'शॉर्टकट कुंजी कीबोर्ड';

  @override
  String get desktopSearchSound => 'घंटी रिंगटोन स्पीकर हेडसेट आउटपुट ऑडियो डिवाइस';

  @override
  String get desktopSearchStartup => 'स्टार्टअप अपने आप शुरू लॉगिन';

  @override
  String get desktopSearchStatus => 'स्थिति उपलब्धता परेशान न करें';

  @override
  String get desktopSearchSupport => 'सहायता मदद समस्या लॉग';

  @override
  String get desktopSearchTheme => 'थीम रंग डिस्प्ले रात मोड';

  @override
  String get desktopSearchTray => 'ट्रे पृष्ठभूमि विंडो बंद';

  @override
  String get desktopSessionsEndThisComputer =>
      'यह इस कंप्यूटर को इस फ़ोन सिस्टम से साइन आउट कर देता है। आप बाद में फिर साइन इन कर सकते हैं।';

  @override
  String get desktopSessionsThisComputer => 'यह कंप्यूटर';

  @override
  String get desktopSettingsKeyboard => 'कीबोर्ड शॉर्टकट';

  @override
  String get desktopSettingsNoMatch => 'खोज से कोई सेटिंग मेल नहीं खाती।';

  @override
  String get desktopSettingsSearch => 'सेटिंग खोजें';

  @override
  String get desktopSettingsSound => 'ध्वनि';

  @override
  String get desktopSetupPasskey => 'इस कंप्यूटर पर पासकी इस्तेमाल करें';

  @override
  String get desktopShortcutCallSelection => 'चुने गए नंबर पर कॉल करें';

  @override
  String get desktopShortcutCopy => 'किसी भी प्रोग्राम में नंबर कॉपी करें और शॉर्टकट दबाएँ।';

  @override
  String get desktopShortcutInvalid =>
      'यह शॉर्टकट काम नहीं करता। Ctrl, Alt या Shift जैसी मॉडिफ़ायर कुंजी के साथ एक कुंजी इस्तेमाल करें, जैसे Ctrl+Shift+D।';

  @override
  String get desktopShortcutNone => 'कोई नहीं';

  @override
  String get desktopShortcutPress => 'कुंजियाँ दबाएँ, या कोई नहीं के लिए Backspace';

  @override
  String get desktopShortcutSelect => 'किसी भी प्रोग्राम में नंबर चुनें और शॉर्टकट दबाएँ।';

  @override
  String get desktopShortcutTaken => 'कोई दूसरा प्रोग्राम यह शॉर्टकट इस्तेमाल करता है। कोई और चुनें।';

  @override
  String get desktopShortcutWayland => 'जब कोई दूसरा प्रोग्राम सामने हो, यह डेस्कटॉप किसी ऐप को शॉर्टकट नहीं देता।';

  @override
  String get desktopShortcutsTitle => 'कीबोर्ड';

  @override
  String get desktopSignOutComputer => 'इस कंप्यूटर से साइन आउट करें';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'दोबारा साइन इन करने तक आपको इस कंप्यूटर पर $name से कॉल नहीं मिलेंगी।';
  }

  @override
  String get desktopSignOutSystem => 'इस फ़ोन सिस्टम से साइन आउट करें';

  @override
  String get desktopStartAtSignIn => 'इस कंप्यूटर में साइन इन करने पर NeoPBX शुरू करें';

  @override
  String get desktopStartTitle => 'शुरुआत और फ़ोन लिंक';

  @override
  String get desktopStartup => 'साइन इन पर शुरू करें';

  @override
  String get desktopStripAskBeforeCall => 'स्ट्रिप से कॉल करने से पहले पूछें';

  @override
  String desktopStripCallPerson(String name) {
    return '$name को कॉल करें?';
  }

  @override
  String get desktopStripEdge => 'स्क्रीन का किनारा';

  @override
  String get desktopStripEdgeLeft => 'बायाँ';

  @override
  String get desktopStripEdgeRight => 'दायाँ';

  @override
  String get desktopStripFold => 'समेटें';

  @override
  String get desktopStripMacCovers =>
      'macOS ऐप्स के लिए स्क्रीन का कोई किनारा खाली नहीं रखता, इसलिए दूसरी विंडो NeoPBX के नीचे जा सकती हैं.';

  @override
  String get desktopStripNoDock =>
      'यह डेस्कटॉप ऐप्स को स्क्रीन के किनारे पर जगह नहीं देता, इसलिए NeoPBX एक सामान्य विंडो में खुलता है.';

  @override
  String get desktopStripOpen => 'खोलें';

  @override
  String get desktopStripSearch => 'नाम या नंबर';

  @override
  String desktopTrayCall(String name) {
    return '$name को कॉल करें';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return '$system से कॉल करें';
  }

  @override
  String get desktopTrayInCall => 'कॉल पर';

  @override
  String get desktopTrayKeepRunning => 'चलता रहने दें';

  @override
  String get desktopTrayQuit => 'बंद करें';

  @override
  String get desktopTrayReady => 'कॉल के लिए तैयार';

  @override
  String get desktopTrayRinging => 'एक कॉल बज रही है';

  @override
  String get desktopTraySettings => 'सेटिंग्स…';

  @override
  String get desktopTrayShow => 'NeoPBX दिखाएँ';

  @override
  String get desktopUpdateBadSignature =>
      'एक अपडेट जाँच में पास नहीं हुआ: उसका हस्ताक्षर NeoPBX का नहीं है। कुछ भी इंस्टॉल नहीं हुआ।';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'संस्करण $version आ गया है। आपके एडमिनिस्ट्रेटर इसे इस कंप्यूटर पर इंस्टॉल करते हैं।';
  }

  @override
  String get desktopUpdateByItself => 'जब NeoPBX इस्तेमाल में न हो, तब अपडेट इंस्टॉल करें';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX अपडेट नहीं खोज सका। वह बाद में फिर से खोजेगा।';

  @override
  String desktopUpdateFailed(String version) {
    return 'संस्करण $version इंस्टॉल नहीं हो सका। NeoPBX पहले की तरह चलता रहेगा।';
  }

  @override
  String get desktopUpdateFailedShort => 'अपडेट विफल';

  @override
  String desktopUpdateInstall(String version) {
    return 'संस्करण $version इंस्टॉल करें';
  }

  @override
  String get desktopUpdateInterrupted =>
      'इस कंप्यूटर पर सॉफ़्टवेयर का पिछला इंस्टॉलेशन बीच में रुक गया था। अपडेट इंस्टॉल होने से पहले किसी व्यवस्थापक को “sudo dpkg --configure -a” चलाना होगा।';

  @override
  String get desktopUpdateLocked =>
      'अभी कोई दूसरा प्रोग्राम सॉफ़्टवेयर इंस्टॉल कर रहा है। अपडेट को बाद में फिर से आज़माएँ।';

  @override
  String get desktopUpdateNoSpace => 'अपडेट के लिए इस कंप्यूटर पर पर्याप्त खाली जगह नहीं है।';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX अपने फ़ोल्डर में खुद को बदल नहीं सकता। अपडेट पाने के लिए AppImage को ऐसे फ़ोल्डर में ले जाएँ जिसे आप बदल सकते हैं।';

  @override
  String get desktopUpdateOthersOpen =>
      'इस कंप्यूटर पर किसी और ने NeoPBX खोल रखा है। उनके बंद करने के बाद अपडेट इंस्टॉल करें।';

  @override
  String desktopUpdateReady(String version) {
    return 'संस्करण $version तैयार है। इसके लिए NeoPBX फिर से शुरू होगा।';
  }

  @override
  String get desktopUpdateRestart => 'अभी रीस्टार्ट करें';

  @override
  String get desktopUpdateWaiting =>
      'इस कंप्यूटर पर NeoPBX का एक अपडेट पहले से चल रहा है। वहाँ NeoPBX बंद होते ही यह इंस्टॉल हो जाएगा।';

  @override
  String get desktopUpdateWaitsFax => 'एक फ़ैक्स अभी फ़ोन सिस्टम तक जा रहा है। उसके पहुँचने पर रीस्टार्ट करें।';

  @override
  String get desktopVoicemailMicDenied =>
      'अभिवादन रिकॉर्ड करने के लिए NeoPBX को माइक्रोफ़ोन चाहिए। कंप्यूटर की सेटिंग में NeoPBX के लिए माइक्रोफ़ोन की अनुमति दें, फिर दोबारा कोशिश करें।';

  @override
  String get desktopWindowMaximize => 'बड़ा करें';

  @override
  String get desktopWindowMinimize => 'छोटा करें';

  @override
  String get desktopWindowRestore => 'पहले जैसा करें';

  @override
  String dialCallAgain(String name, String number) {
    return '$name को फिर कॉल करें, $number';
  }

  @override
  String dialCallTarget(String name) {
    return '$name को कॉल करें';
  }

  @override
  String get dialErase => 'आख़िरी अक्षर मिटाएँ';

  @override
  String dialExtension(String number) {
    return 'एक्सटेंशन $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'कॉल करें, $name भरता है';
  }

  @override
  String get dialHash => 'हैश';

  @override
  String get dialNothingTyped => 'कुछ नहीं लिखा';

  @override
  String get dialPad => 'डायल पैड';

  @override
  String get dialPaste => 'पेस्ट करें';

  @override
  String get dialPasteNotANumber => 'इसमें कोई फ़ोन नंबर नहीं है।';

  @override
  String get dialPlaceholder => 'नाम या नंबर लिखें';

  @override
  String get dialPlus => 'प्लस चिह्न जोड़ें';

  @override
  String get dialSmartPasteCallCopied => 'कॉपी किए गए नंबर पर कॉल करें';

  @override
  String get dialSmartPasteLabel => 'क्लिपबोर्ड से नंबर';

  @override
  String get dialStar => 'स्टार';

  @override
  String get errorAddressBlocked => 'आपके पते से आने वाले अनुरोध ब्लॉक हैं।';

  @override
  String get errorCertificateAuthority =>
      'यह डिवाइस इस पते का प्रमाणपत्र जारी करने वाले प्राधिकरण पर भरोसा नहीं करता, इसलिए ऐप नहीं जुड़ता.';

  @override
  String get errorCertificateExpired =>
      'इस पते के प्रमाणपत्र की अवधि समाप्त हो गई है या अभी शुरू नहीं हुई है, इसलिए ऐप नहीं जुड़ता.';

  @override
  String get errorCertificateManaged =>
      'यदि आपके संगठन का अपना प्राधिकरण है, तो उसका व्यवस्थापक उसे डिवाइस प्रबंधन में NeoPBX के लिए दर्ज करता है।';

  @override
  String get errorCertificateName => 'इस पते का प्रमाणपत्र किसी दूसरे सर्वर का है, इसलिए ऐप नहीं जुड़ता.';

  @override
  String get errorNetwork => 'सर्वर तक नहीं पहुँच सके। अपना कनेक्शन जाँचें और फिर से कोशिश करें।';

  @override
  String get errorNoPermission => 'आपको यह करने की अनुमति नहीं है। किसी व्यवस्थापक से पूछें।';

  @override
  String get errorRateLimited => 'बहुत सारे अनुरोध। थोड़ा रुकें और फिर कोशिश करें।';

  @override
  String get errorServer => 'सर्वर में कोई गड़बड़ी हुई। फिर से कोशिश करें।';

  @override
  String get errorTryAgain => 'फिर से कोशिश करें';

  @override
  String get faxActionFailed => 'यह काम नहीं किया। फिर कोशिश करें।';

  @override
  String get faxAllBoxes => 'सभी';

  @override
  String get faxAnswer => 'फ़ैक्स से जवाब दें';

  @override
  String get faxApiNoExtension => 'फ़ैक्स भेजने के लिए आपको एक एक्सटेंशन चाहिए।';

  @override
  String get faxApiNumberNotAllowed =>
      'आपका एक्सटेंशन इस नंबर पर कॉल नहीं कर सकता, इसलिए इसे आपसे फ़ैक्स भी नहीं मिल सकता। किसी एडमिन से पूछें।';

  @override
  String get faxApiNumberUnreachable => 'कोई लाइन इस नंबर तक नहीं पहुँचती। नंबर जाँचें या किसी एडमिन से पूछें।';

  @override
  String get faxApiPagesBusy => 'सर्वर अभी बहुत से फ़ैक्स पेज बना रहा है। कुछ सेकंड बाद फिर कोशिश करें।';

  @override
  String get faxApiRecipientEmergency => 'फ़ैक्स कभी आपातकालीन नंबरों पर नहीं जाते। इसके बजाय नंबर पर कॉल करें।';

  @override
  String get faxApiRecipientHelpLine => 'फ़ैक्स कभी हेल्पलाइन पर नहीं जाते। इसके बजाय नंबर पर कॉल करें।';

  @override
  String get faxApiRecipientInternal => 'यह आंतरिक नंबर कोई फ़ैक्स बॉक्स नहीं है। फ़ैक्स नंबर डालें।';

  @override
  String get faxApiRecipientOwnBox => 'यह बॉक्स का अपना नंबर है। पाने वाले का फ़ैक्स नंबर डालें।';

  @override
  String get faxBack => 'फ़ैक्स पर वापस जाएँ';

  @override
  String get faxCall => 'कॉल करें';

  @override
  String faxCancelMessage(String name) {
    return '$name को फ़ैक्स नहीं भेजा जाएगा। जो पेज जा चुके हैं, वे पाने वाले के पास रहेंगे।';
  }

  @override
  String get faxCancelTitle => 'यह फ़ैक्स रोकें?';

  @override
  String get faxCancelled => 'फ़ैक्स रोक दिया गया।';

  @override
  String get faxCover => 'कवर पेज';

  @override
  String get faxDelete => 'हटाएँ';

  @override
  String get faxDeleteAsk => 'हटाएँ…';

  @override
  String get faxDeleteMessage => 'यह फ़ैक्स इस बॉक्स को पढ़ने वाले सभी लोगों के लिए हट जाएगा।';

  @override
  String faxDeleteTitle(String name) {
    return '$name वाला फ़ैक्स हटाएँ?';
  }

  @override
  String get faxDeleted => 'फ़ैक्स हटा दिया गया।';

  @override
  String get faxDocuments => 'दस्तावेज़';

  @override
  String get faxDownloadPdf => 'PDF के रूप में डाउनलोड करें';

  @override
  String get faxErrorBarred => 'यह एक्सटेंशन इस नंबर पर कॉल नहीं कर सकता।';

  @override
  String get faxErrorBlocked => 'नंबर ब्लॉक है।';

  @override
  String get faxErrorBusy => 'लाइन व्यस्त थी।';

  @override
  String get faxErrorCallLimit => 'भेजने वाले के एक्सटेंशन की कॉल सीमा पूरी हो गई है।';

  @override
  String get faxErrorCancelled => 'फ़ैक्स रद्द कर दिया गया।';

  @override
  String get faxErrorDocumentError => 'फ़ैक्स दस्तावेज़ पढ़ा नहीं जा सका।';

  @override
  String get faxErrorFailed => 'फ़ैक्स विफल रहा।';

  @override
  String get faxErrorFaxFailed => 'फ़ैक्स मशीनें फ़ैक्स पूरा नहीं कर सकीं।';

  @override
  String get faxErrorHungUp => 'फ़ैक्स के दौरान दूसरी ओर से कॉल काट दी गई।';

  @override
  String get faxErrorIncomplete => 'सभी पेज नहीं पहुँचे।';

  @override
  String get faxErrorInterrupted => 'फ़ैक्स के दौरान सर्वर फिर से शुरू हुआ।';

  @override
  String faxErrorLineDropped(String page) {
    return 'पेज $page पर लाइन कट गई।';
  }

  @override
  String get faxErrorMaybeSent =>
      'इस फ़ैक्स के दौरान सर्वर फिर से शुरू हुआ, इसलिए हो सकता है यह प्राप्तकर्ता तक पहुँच गया हो। दोबारा भेजने से पहले उनसे पूछ लें।';

  @override
  String get faxErrorNegotiationFailed => 'फ़ैक्स मशीनें भेजने के तरीके पर सहमत नहीं हो सकीं।';

  @override
  String get faxErrorNoAnswer => 'किसी ने जवाब नहीं दिया।';

  @override
  String get faxErrorNoExtension => 'भेजने वाले के पास कोई एक्सटेंशन नहीं है।';

  @override
  String get faxErrorNoPages => 'कोई पेज नहीं पहुँचा।';

  @override
  String get faxErrorNoRoute => 'कोई आउटगोइंग नियम इस नंबर को कवर नहीं करता।';

  @override
  String get faxErrorNotAFax => 'इस नंबर पर कोई फ़ैक्स मशीन नहीं बोली।';

  @override
  String get faxErrorRecipientInvalid => 'इस नंबर पर फ़ैक्स नहीं जा सकते।';

  @override
  String get faxErrorRefused => 'इस नंबर पर कॉल अस्वीकार की जाती हैं।';

  @override
  String get faxErrorSenderLeft => 'भेजने वाला अब इस बॉक्स से नहीं भेज सकता।';

  @override
  String get faxErrorTimeout => 'फ़ैक्स में बहुत ज़्यादा समय लगा।';

  @override
  String get faxErrorTooLarge => 'फ़ैक्स रखने के लिए बहुत बड़ा था।';

  @override
  String get faxErrorTransmissionFailed => 'पेज ठीक से नहीं पहुँचे।';

  @override
  String get faxErrorTrunksFailed => 'कोई ट्रंक कॉल नहीं ले सका।';

  @override
  String get faxErrorUnavailable => 'नंबर तक नहीं पहुँचा जा सका।';

  @override
  String get faxErrorUnknownNumber => 'नंबर मौजूद नहीं है।';

  @override
  String faxFileDown(String name) {
    return '$name को नीचे ले जाएं';
  }

  @override
  String faxFileRemove(String name) {
    return '$name हटाएँ';
  }

  @override
  String faxFileUp(String name) {
    return '$name ऊपर ले जाएँ';
  }

  @override
  String get faxFiles => 'फ़ाइलें';

  @override
  String get faxForward => 'मेल से फ़ॉरवर्ड करें…';

  @override
  String faxForwardDomains(String domains) {
    return 'केवल $domains के पते।';
  }

  @override
  String get faxForwardPlaceholder => 'name@example.com';

  @override
  String get faxForwardSend => 'फ़ॉरवर्ड करें';

  @override
  String get faxForwardTitle => 'मेल से फ़ॉरवर्ड करें';

  @override
  String get faxForwardTo => 'किसे';

  @override
  String get faxForwardedOne => 'फ़ैक्स मेल से जा रहा है।';

  @override
  String get faxFrom => 'किससे';

  @override
  String get faxLeftMinute => 'लगभग 1 मिनट बाकी';

  @override
  String faxLeftMinutes(String count) {
    return 'लगभग $count मिनट बाकी';
  }

  @override
  String get faxLeftSeconds => 'कुछ सेकंड बाकी';

  @override
  String get faxLeftUnderMinute => 'एक मिनट से कम बाकी';

  @override
  String get faxLoadFailed => 'फ़ैक्स लोड नहीं हो सके।';

  @override
  String get faxMarkUnread => 'बिना पढ़ा चिह्नित करें';

  @override
  String faxMore(String name) {
    return '$name वाले फ़ैक्स के लिए और';
  }

  @override
  String get faxMyBox => 'निजी';

  @override
  String get faxNew => 'नया फ़ैक्स';

  @override
  String get faxNewTo => 'इस नंबर पर नया फ़ैक्स';

  @override
  String get faxNoBoxText => 'किसी एडमिन से फ़ैक्स बॉक्स माँगें।';

  @override
  String get faxNoBoxTitle => 'कोई फ़ैक्स बॉक्स नहीं';

  @override
  String get faxNoCamera => 'इस डिवाइस में स्कैन करने के लिए कैमरा नहीं है।';

  @override
  String get faxNoPictures => 'यह सर्वर पेज नहीं दिखा सकता। फ़ैक्स पढ़ने के लिए PDF डाउनलोड करें।';

  @override
  String get faxNone => 'अभी कोई फ़ैक्स नहीं।';

  @override
  String get faxNoneFound => 'कोई फ़ैक्स मेल नहीं खाता।';

  @override
  String get faxNote => 'कवर पेज पर नोट';

  @override
  String get faxNotePlaceholder => 'पाने वाले के लिए एक नोट';

  @override
  String faxNotifyFailed(String name, String reason) {
    return '$name को फ़ैक्स नहीं भेजा गया। $reason';
  }

  @override
  String faxNotifySent(String name) {
    return '$name को फ़ैक्स चला गया।';
  }

  @override
  String faxPage(String page) {
    return 'पेज $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'पेज $page/$pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count पेज';
  }

  @override
  String faxPagesOther(String count) {
    return '$count पेज';
  }

  @override
  String get faxPagesStrip => 'पेज';

  @override
  String get faxPhotos => 'फ़ोटो';

  @override
  String get faxPreview => 'पेज जैसे पाने वाले को मिलेंगे';

  @override
  String get faxPreviewEmpty => 'पेज देखने के लिए दस्तावेज़ या कवर पेज जोड़ें।';

  @override
  String get faxPreviewLoading => 'पेज तैयार हो रहे हैं';

  @override
  String get faxPreviewTo => 'शुरू करने के लिए फ़ैक्स नंबर या नाम लिखें।';

  @override
  String get faxPrint => 'प्रिंट करें';

  @override
  String get faxPrintAgain => 'फिर से प्रिंट करें';

  @override
  String faxPrintCancelled(String printer) {
    return 'प्रिंट नहीं हुआ: $printer हटा दिया गया।';
  }

  @override
  String get faxPrintElsewhere => 'किसी और प्रिंटर पर प्रिंट करें';

  @override
  String get faxPrintElsewhereNone => 'कोई और प्रिंटर तैयार नहीं है।';

  @override
  String faxPrintFailed(String printer) {
    return '$printer पर प्रिंट नहीं हुआ।';
  }

  @override
  String faxPrintPrinted(String printer) {
    return '$printer पर प्रिंट हुआ।';
  }

  @override
  String faxPrintPrinting(String printer) {
    return '$printer पर प्रिंट हो रहा है।';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'शायद $printer पर पहले ही प्रिंट हो चुका है। फिर से प्रिंट करने से पहले वहाँ देखें।';
  }

  @override
  String faxPrintWaiting(String printer) {
    return '$printer का इंतज़ार है।';
  }

  @override
  String get faxPrintoutsDiscard => 'हटाएं';

  @override
  String get faxPrintoutsDiscardMessage => 'वे इस कंप्यूटर से हटा दिए जाएंगे। भेजने के लिए उन्हें फिर से प्रिंट करें।';

  @override
  String get faxPrintoutsDiscardTitleOne => 'इंतज़ार कर रहा प्रिंटआउट हटाएं?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return '$count इंतज़ार कर रहे प्रिंटआउट हटाएं?';
  }

  @override
  String get faxPrintoutsJoin => 'इसके पेज इस फ़ैक्स में जोड़ें';

  @override
  String faxPrintoutsMoreOne(String count) {
    return '$count और प्रिंटआउट इंतज़ार में है';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return '$count और प्रिंटआउट इंतज़ार में हैं';
  }

  @override
  String get faxPrintoutsOpen => 'खोलें';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count प्रिंटआउट $time से इंतज़ार में है';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count प्रिंटआउट $time से इंतज़ार में हैं';
  }

  @override
  String get faxProgressConnected => 'जुड़ गया';

  @override
  String get faxProgressDialling => 'डायल हो रहा है';

  @override
  String faxProgressFailed(String reason) {
    return 'नहीं भेजा गया। $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'नहीं मिला। $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'पेज $page मिल रहा है, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, $time पर फिर कोशिश ($attempt/$attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'पेज $page/$pages भेजा जा रहा है, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'पेज $page/$pages भेजा जा रहा है';
  }

  @override
  String get faxProgressWaiting => 'भेजे जाने का इंतज़ार';

  @override
  String get faxReasonBusy => 'व्यस्त';

  @override
  String get faxReasonCallLimit => 'कॉल सीमा पूरी';

  @override
  String get faxReasonFailed => 'विफल';

  @override
  String get faxReasonFaxFailed => 'फ़ैक्स मशीनें एक-दूसरे को समझ नहीं पाईं';

  @override
  String get faxReasonHungUp => 'दूसरी ओर से कॉल काट दी गई';

  @override
  String get faxReasonNoAnswer => 'कोई जवाब नहीं';

  @override
  String get faxReasonTimeout => 'बहुत देर लगी';

  @override
  String get faxReasonTrunksFailed => 'कोई लाइन खाली नहीं';

  @override
  String get faxReasonUnavailable => 'पहुँच से बाहर';

  @override
  String get faxReceived => 'प्राप्त';

  @override
  String get faxRefuseCorrupt => 'एक फ़ाइल पढ़ी नहीं जा सकती। उसे खोलें, PDF के रूप में सहेजें और फिर से जोड़ें।';

  @override
  String get faxRefuseFailed => 'फ़ैक्स तैयार नहीं हो सका। थोड़ी देर में फिर कोशिश करें।';

  @override
  String get faxRefuseNoExtension => 'फ़ैक्स भेजने के लिए आपको एक एक्सटेंशन चाहिए। किसी एडमिन से माँगें।';

  @override
  String get faxRefuseNumber => 'यह फ़ैक्स नंबर नहीं है। जाँचें और फिर से लिखें।';

  @override
  String get faxRefusePdf =>
      'यह सर्वर PDF नहीं पढ़ता। पेज तस्वीरों के रूप में जोड़ें या किसी एडमिन से poppler-utils इंस्टॉल करवाएँ।';

  @override
  String faxRefuseTooLarge(String size) {
    return 'फ़ाइलें $size से बड़ी हैं। कुछ हटाएँ या कम रिज़ॉल्यूशन पर स्कैन करें।';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'एक फ़ैक्स में अधिकतम $pages पेज होते हैं। पेज हटाएँ या दो फ़ैक्स भेजें।';
  }

  @override
  String get faxRefuseUnsupported => 'यह फ़ाइल न PDF है न तस्वीर। इसे PDF के रूप में सहेजें और फिर से जोड़ें।';

  @override
  String get faxRetried => 'फ़ैक्स फिर से भेजा जा रहा है।';

  @override
  String get faxScan => 'स्कैन करें';

  @override
  String get faxScanAgain => 'फिर से लें';

  @override
  String get faxScanCrop => 'कोनों को पेज के किनारों तक खींचें।';

  @override
  String faxScanName(String page) {
    return 'स्कैन $page';
  }

  @override
  String get faxScanUse => 'पेज इस्तेमाल करें';

  @override
  String get faxSearch => 'फ़ैक्स खोजें';

  @override
  String get faxSearchPlaceholder => 'नाम, नंबर या विषय';

  @override
  String get faxSend => 'फ़ैक्स भेजें';

  @override
  String get faxSendAgain => 'फिर से भेजें';

  @override
  String get faxSendNow => 'भेजें';

  @override
  String faxSendPagesOne(String count) {
    return '$count पेज भेजें';
  }

  @override
  String faxSendPagesOther(String count) {
    return '$count पेज भेजें';
  }

  @override
  String get faxSent => 'भेजा गया';

  @override
  String get faxShare => 'PDF शेयर करें';

  @override
  String get faxStageDone => 'पूरा';

  @override
  String get faxStatusCancelled => 'रद्द';

  @override
  String get faxStop => 'फ़ैक्स रोकें';

  @override
  String get faxSwitch => 'वॉइसमेल या फ़ैक्स';

  @override
  String faxTabNew(String count) {
    return 'वॉइसमेल और फ़ैक्स, $count नए';
  }

  @override
  String get faxTo => 'किसे';

  @override
  String get faxToChange => 'दूसरा प्राप्तकर्ता चुनें';

  @override
  String get faxToPlaceholder => 'फ़ैक्स नंबर या नाम';

  @override
  String get faxUnknownNumber => 'अज्ञात नंबर';

  @override
  String get faxUnread => 'बिना पढ़ा';

  @override
  String forwardActiveAll(String number) {
    return 'सभी कॉल $number पर जाती हैं';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'व्यस्त होने पर कॉल $number पर जाती हैं';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'अनुत्तरित कॉल $number पर जाती हैं';
  }

  @override
  String get forwardTurnOff => 'बंद करें';

  @override
  String forwardingAllCallers(String when) {
    return '$when: सभी कॉलर';
  }

  @override
  String get forwardingAllCallersShort => 'सभी कॉलर';

  @override
  String get forwardingBoxUnknown => 'ऐसा वॉइसमेल बॉक्स जिसे तुम नहीं देख सकते';

  @override
  String get forwardingBusyNow => 'व्यस्त';

  @override
  String get forwardingCallerPattern => 'कॉलर';

  @override
  String get forwardingCallerPatternHint =>
      'एक नंबर, एक एक्सटेंशन, anonymous, या शुरुआत या अंत में * वाले अंक। सभी कॉलर के लिए खाली छोड़ें।';

  @override
  String forwardingCallersLine(String pattern) {
    return 'कॉलर: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'इस बीच अग्रेषण बदल दिया गया। अब मौजूदा स्थिति दिख रही है; अपना बदलाव फिर से करें।';

  @override
  String get forwardingChooseBox => 'वॉइसमेल बॉक्स चुनो';

  @override
  String get forwardingChooseExtension => 'एक एक्सटेंशन चुनें';

  @override
  String get forwardingColDays => 'दिन';

  @override
  String get forwardingDaysEvery => 'हर दिन';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, $from से $to तक';
  }

  @override
  String get forwardingDaysWeekdays => 'सोमवार से शुक्रवार';

  @override
  String get forwardingDaysWeekend => 'सप्ताहांत';

  @override
  String get forwardingDid => 'कॉल किया गया नंबर';

  @override
  String get forwardingDidHint => 'केवल इस नंबर पर आने वाली कॉल। हर कॉल के लिए खाली छोड़ें।';

  @override
  String forwardingDidLine(String number) {
    return '$number पर';
  }

  @override
  String get forwardingDndNote =>
      'परेशान न करें किसी डिवाइस पर घंटी नहीं बजाता। कॉल वहाँ जाती हैं जहाँ नीचे के नियम कहते हैं, या समाप्त हो जाती हैं। आपातकालीन कॉल के एक घंटे बाद तक बाहर की कॉल फिर भी बजती हैं, क्योंकि आपातकालीन सेवा वापस कॉल कर सकती है।';

  @override
  String get forwardingDuration => 'कितनी देर के लिए';

  @override
  String get forwardingDurationHint => 'इस समय के बाद स्थिति पिछली पर लौट आती है।';

  @override
  String get forwardingDurationNone => 'जब तक मैं न बदलूँ';

  @override
  String get forwardingExceptionAdd => 'अपवाद जोड़ें';

  @override
  String get forwardingExceptionAddTitle => 'अपवाद जोड़ें';

  @override
  String get forwardingExceptionDelete => 'हटाएँ';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'अपवाद $name हटाएँ? इसकी कॉल फिर से स्थिति के नियमों का पालन करेंगी।';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'अपवाद हटाएँ';

  @override
  String get forwardingExceptionDeleted => 'अपवाद हटाया गया।';

  @override
  String get forwardingExceptionDestination => 'कॉल कहाँ जाती हैं';

  @override
  String get forwardingExceptionEdit => 'संपादित करें';

  @override
  String get forwardingExceptionEditTitle => 'अपवाद संपादित करें';

  @override
  String get forwardingExceptionName => 'नाम';

  @override
  String get forwardingExceptionNameHint => 'इसे फिर से ढूँढने के लिए, जैसे हैम्बर्ग कार्यालय।';

  @override
  String get forwardingExceptionSave => 'अपवाद सहेजें';

  @override
  String get forwardingExceptionSaved => 'अपवाद सहेजा गया।';

  @override
  String get forwardingExceptionUnnamed => 'बिना नाम';

  @override
  String get forwardingExceptionsEmpty => 'कोई अपवाद नहीं। हर कॉल स्थिति के नियमों का पालन करती है।';

  @override
  String get forwardingExceptionsNote =>
      'अपवाद स्थिति के नियमों से पहले, इसी क्रम में आते हैं। कॉलर, नंबर और समय से मेल खाने वाला पहला अपवाद कॉल लेता है।';

  @override
  String get forwardingExceptionsTitle => 'अपवाद';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: बाहर के कॉलर';
  }

  @override
  String get forwardingFollowHours => 'कार्य समय के साथ स्थिति बदलें';

  @override
  String get forwardingFollowHoursHint => 'हाथ से चुनी गई स्थिति कार्य समय के अगले बदलाव तक रहती है।';

  @override
  String get forwardingFrom => 'से';

  @override
  String get forwardingHoursInvalid => 'दोनों समय लिखें या कोई नहीं, और दोनों अलग हों।';

  @override
  String get forwardingHoursNote =>
      'दिन न चुनने पर हर दिन लागू होता है। समय न लिखने पर पूरा दिन लागू होता है। समय विभाग के समय क्षेत्र में है।';

  @override
  String get forwardingHoursTitle => 'दिन और समय';

  @override
  String get forwardingIgnoreRingGroups => 'रिंग समूह की कॉल में मुझे शामिल न करें';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: इस फ़ोन सिस्टम के कॉलर';
  }

  @override
  String get forwardingLoadFailed => 'यह लोड नहीं हो सका।';

  @override
  String get forwardingMessage => 'संदेश';

  @override
  String get forwardingMessageHint => 'दूसरे इसे आपकी स्थिति के पास देखते हैं, जैसे दोपहर 2 बजे लौटूँगा।';

  @override
  String get forwardingMobileConfirm => 'मोबाइल पर कॉल 1 दबाकर स्वीकार करें';

  @override
  String get forwardingMobileConfirmHint =>
      'मोबाइल एक टोन सुनता है और 1 दबाकर कॉल लेता है। अगर मोबाइल का वॉइसमेल उत्तर दे, तो कॉल अनुत्तरित मानी जाती है।';

  @override
  String get forwardingMobileNumber => 'मोबाइल नंबर';

  @override
  String get forwardingMobileNumberHint =>
      'वह नंबर जिस पर मेरा मोबाइल कॉल करता है। कॉल आपकी अपनी कॉल की तरह, आपके कॉल प्रतिबंध के साथ, बाहर जाती है।';

  @override
  String get forwardingMobileTitle => 'मेरा मोबाइल';

  @override
  String get forwardingMultipleCalls => 'कॉल के दौरान और कॉल स्वीकार करें';

  @override
  String get forwardingMultipleCallsHint => 'बंद: जब आप कॉल पर हों, नई कॉल व्यस्त वाले नियम का पालन करती हैं।';

  @override
  String get forwardingNameCustom1 => 'पहली अपनी स्थिति का नाम';

  @override
  String get forwardingNameCustom2 => 'दूसरी अपनी स्थिति का नाम';

  @override
  String get forwardingNamesNote =>
      'दो अपनी स्थितियों के लिए आपके नाम। खाली छोड़ने पर फ़ोन सिस्टम का नाम लिया जाता है।';

  @override
  String get forwardingNamesTitle => 'स्थितियों के नाम';

  @override
  String get forwardingNoExtension =>
      'आपके खाते का कोई एक्सटेंशन नहीं है, इसलिए कोई स्थिति या अग्रेषण नहीं है। किसी व्यवस्थापक से एक माँगें।';

  @override
  String get forwardingOfficeHoursTitle => 'कार्य समय';

  @override
  String get forwardingPickPlace => 'गंतव्य चुनें';

  @override
  String get forwardingPush => 'आने वाली कॉल की सूचना ऐप को दें';

  @override
  String get forwardingQueues => 'कतारें';

  @override
  String get forwardingQueuesHint =>
      'यह स्थिति आपके कतार लॉगिन के साथ क्या करती है। लॉग आउट आपको कतारों से हटाता है और ऐसी स्थिति चुनने पर वापस जोड़ता है जो लॉग आउट नहीं करती।';

  @override
  String get forwardingQueuesKeep => 'जैसे हैं वैसे रखें';

  @override
  String get forwardingQueuesLogIn => 'मेरी कतारों में लॉग इन करें';

  @override
  String get forwardingQueuesLogOut => 'मेरी कतारों से लॉग आउट करें';

  @override
  String get forwardingRebound => 'वहाँ कोई न उठाए तो यहाँ फिर घंटी बजाएँ';

  @override
  String get forwardingRingDevices => 'मेरे डिवाइस पर घंटी बजाएँ';

  @override
  String get forwardingRingDevicesHint => 'बंद होने पर हर कॉल तुरंत कोई उत्तर नहीं वाले नियम पर जाती है।';

  @override
  String get forwardingRingMobile => 'साथ ही मेरे मोबाइल पर घंटी बजाएँ';

  @override
  String get forwardingRingMobileHint => 'नीचे एक मोबाइल नंबर चाहिए।';

  @override
  String get forwardingRingSeconds => 'घंटी का समय सेकंड में';

  @override
  String get forwardingRingSecondsHint =>
      'कॉल को अनुत्तरित मानने से पहले डिवाइस कितनी देर बजते हैं। 0 एक्सटेंशन का घंटी समय लेता है।';

  @override
  String get forwardingRingSecondsInvalid => 'घंटी का समय 0 या 5 से 600 सेकंड है।';

  @override
  String get forwardingRulesNote =>
      'एक स्थिति चुनें और बताएँ कि उसकी कॉल कहाँ जाएँ। इस फ़ोन सिस्टम के कॉलर और बाहर के कॉलर अलग जगह जा सकते हैं।';

  @override
  String get forwardingRulesTitle => 'स्थिति के अनुसार अग्रेषण';

  @override
  String get forwardingSameForAll => 'सभी कॉलर के लिए एक जैसा';

  @override
  String get forwardingSave => 'अग्रेषण सहेजें';

  @override
  String get forwardingSaveFailed => 'अग्रेषण सहेजा नहीं जा सका।';

  @override
  String get forwardingSaved => 'अग्रेषण सहेजा गया।';

  @override
  String get forwardingSendTo => 'कॉल यहाँ भेजें';

  @override
  String get forwardingSkipHolidays => 'छुट्टियों पर नहीं';

  @override
  String get forwardingStatusCustom1 => 'दोपहर का भोजन';

  @override
  String get forwardingStatusCustom2 => 'व्यावसायिक यात्रा';

  @override
  String get forwardingTargetBusy => 'व्यस्त टोन';

  @override
  String get forwardingTargetCallFlow => 'कॉल फ़्लो';

  @override
  String get forwardingTargetExtension => 'दूसरा एक्सटेंशन';

  @override
  String get forwardingTargetExternal => 'बाहरी नंबर';

  @override
  String get forwardingTargetFax => 'फ़ैक्स बॉक्स';

  @override
  String forwardingTargetIncomplete(String status) {
    return '$status के एक नियम में एक्सटेंशन या नंबर नहीं है।';
  }

  @override
  String get forwardingTargetMenu => 'मेनू';

  @override
  String get forwardingTargetMissing => 'एक एक्सटेंशन चुनें या नंबर लिखें।';

  @override
  String get forwardingTargetMyMobile => 'मेरा मोबाइल';

  @override
  String get forwardingTargetNone => 'कहीं नहीं, कॉल समाप्त करें';

  @override
  String get forwardingTargetQueue => 'कतार';

  @override
  String get forwardingTargetRingGroup => 'रिंग समूह';

  @override
  String get forwardingTargetUnknown => 'ऐसा गंतव्य जिसे आप नहीं देख सकते';

  @override
  String get forwardingTargetVoicemail => 'वॉइसमेल';

  @override
  String get forwardingTo => 'तक';

  @override
  String forwardingUntilLine(String at, String status) {
    return '$at तक, फिर $status';
  }

  @override
  String get forwardingWhenBreak => 'विराम के दौरान';

  @override
  String get forwardingWhenBusy => 'व्यस्त होने पर';

  @override
  String get forwardingWhenBusyHint => 'जब आप और कॉल नहीं लेते या कोई कॉल अस्वीकार करते हैं।';

  @override
  String get forwardingWhenClosed => 'कार्य समय के बाहर';

  @override
  String get forwardingWhenHoliday => 'छुट्टियों में';

  @override
  String get forwardingWhenNoAnswer => 'जब कोई उत्तर न दे';

  @override
  String get forwardingWhenNoAnswerHint => 'घंटी के समय के बाद, या तुरंत जब कोई डिवाइस न बजे।';

  @override
  String get forwardingWhenOpen => 'कार्य समय के दौरान';

  @override
  String get forwardingWhenTimes => 'तय दिनों और समय पर';

  @override
  String get forwardingWhenUnregistered => 'जब कोई डिवाइस ऑनलाइन न हो';

  @override
  String get forwardingWhenUnregisteredHint => 'जब आपका कोई फ़ोन, ऐप या वेब फ़ोन साइन इन न हो।';

  @override
  String get hold => 'होल्ड';

  @override
  String get keypad => 'कीपैड';

  @override
  String get knockAdmit => 'अंदर आने दें';

  @override
  String knockCount(String count) {
    return 'प्रतीक्षा में: $count';
  }

  @override
  String get knockDeny => 'अस्वीकार करें';

  @override
  String get knockFailed => 'यह काम नहीं किया। फिर से प्रयास करें।';

  @override
  String get knockJoin => 'शामिल हों';

  @override
  String knockMore(String count) {
    return '$count और इंतज़ार कर रहे हैं';
  }

  @override
  String get knockNone => 'अभी कोई इंतज़ार नहीं कर रहा है';

  @override
  String get knockNotice => 'कोई आपकी मीटिंग का इंतज़ार कर रहा है';

  @override
  String get knockPersonal => 'व्यक्तिगत कक्ष';

  @override
  String get knockTitle => 'आपकी मीटिंग का इंतज़ार कर रहे लोग';

  @override
  String get microphone => 'माइक्रोफ़ोन';

  @override
  String get mute => 'म्यूट';

  @override
  String get password => 'पासवर्ड';

  @override
  String get phoneDeviceDisabled => 'यह डिवाइस कॉल के लिए बंद है। किसी व्यवस्थापक से इसे चालू करने को कहें।';

  @override
  String get phoneDeviceRemoved => 'यह डिवाइस हटा दिया गया था। यहाँ कॉल करने और लेने के लिए फिर से कनेक्ट करें।';

  @override
  String get phoneNoCalls => 'इस डिवाइस पर अभी कॉल नहीं हो सकतीं।';

  @override
  String get phoneReplaced => 'फ़ोन इस ऐप की किसी दूसरी कॉपी में खोला गया।';

  @override
  String get phoneServerRefused => 'सर्वर ने इस डिवाइस को स्वीकार नहीं किया।';

  @override
  String get phoneSetupCopy => 'लिंक कॉपी करें';

  @override
  String get phoneSetupExpired => 'सेटअप लिंक की समय सीमा समाप्त हो गई है।';

  @override
  String get phoneSetupHide => 'छिपाएँ';

  @override
  String get phoneSetupLink => 'फ़ोन ऐप सेटअप का लिंक';

  @override
  String get phoneSetupQr => 'फ़ोन ऐप सेटअप का QR कोड';

  @override
  String get phoneSetupReplace => 'बदलें';

  @override
  String get phoneSetupScan =>
      'NeoPBX ऐप में यह कोड स्कैन करें। लिंक एक बार काम करता है और पाँच मिनट में समाप्त हो जाता है।';

  @override
  String get phoneSetupShow => 'QR कोड दिखाएँ';

  @override
  String get phoneSetupTitle => 'फ़ोन ऐप सेट अप करें';

  @override
  String get phoneSignInUnreadable => 'ऐप सहेजा गया साइन-इन नहीं पढ़ सकता। कीरिंग अनलॉक करें या फिर से साइन इन करें।';

  @override
  String get pushCheckBattery => 'NeoPBX बैकग्राउंड में होने पर बैटरी बचत कॉल को बजने से रोक सकती है।';

  @override
  String get pushCheckDoNotDisturb => 'परेशान न करें कॉल रोक रहा है। कॉल बजती सुनने के लिए सभी की कॉल आने दें।';

  @override
  String get pushCheckFullScreen => 'फ़ोन लॉक होने पर कॉल पूरी स्क्रीन पर नहीं आ सकतीं।';

  @override
  String get pushCheckMicrophone => 'NeoPBX के लिए माइक्रोफ़ोन बंद है। दूसरी ओर का व्यक्ति आपको नहीं सुन सकता।';

  @override
  String get pushCheckNotifications => 'NeoPBX के लिए सूचनाएँ बंद हैं। ऐप बंद होने पर कॉल शायद न दिखें।';

  @override
  String get pushChecksOk => 'इस फ़ोन पर कुछ भी कॉल को बजने से नहीं रोकता।';

  @override
  String get pushChecksText => 'जाँचें कि NeoPBX बंद होने पर भी कॉल इस फ़ोन तक पहुँचती हैं।';

  @override
  String get pushChecksTitle => 'ऐप बंद होने पर कॉल';

  @override
  String get pushEndedOffline => 'यह फ़ोन ऑफ़लाइन था, तभी कॉल समाप्त हो गई।';

  @override
  String get pushNewFax => 'नया फ़ैक्स';

  @override
  String get pushNewVoicemail => 'नया वॉइसमेल';

  @override
  String get pushOnlyWhileOpen => 'इस बिल्ड में पुश सेवा नहीं है, इसलिए कॉल केवल तभी आती हैं जब NeoPBX खुला हो।';

  @override
  String get pushProvisionalCaller => 'NeoPBX कॉल';

  @override
  String get pushTestButton => 'इस फ़ोन पर परीक्षण कॉल भेजें';

  @override
  String get pushTestCallName => 'NeoPBX परीक्षण कॉल';

  @override
  String get pushTestLost => 'परीक्षण कॉल फ़ोन सिस्टम से निकली, पर इस फ़ोन तक नहीं पहुँची। ऊपर के बिंदु जाँचें।';

  @override
  String get pushTestRang => 'परीक्षण कॉल इस फ़ोन पर बजी।';

  @override
  String get pushTestRefused => 'पुश सेवा ने परीक्षण कॉल अस्वीकार कर दी। अपने व्यवस्थापक से पुश रिले जाँचने को कहें।';

  @override
  String get pushTestSent => 'अभी ऐप बंद करें या फ़ोन लॉक करें। परीक्षण कॉल 10 सेकंड में बजेगी।';

  @override
  String get pushTestUnknown => 'फ़ोन सिस्टम नहीं बता सकता कि परीक्षण कॉल का क्या हुआ।';

  @override
  String get pushTestWaiting => 'परीक्षण कॉल रास्ते में है।';

  @override
  String get queuesActionFailed => 'यह काम नहीं हुआ। फिर से कोशिश करें।';

  @override
  String get queuesEndBreak => 'ब्रेक खत्म करें';

  @override
  String get queuesLogInAll => 'सब में लॉग इन';

  @override
  String get queuesLogOutAll => 'सब से लॉग आउट';

  @override
  String get queuesLoggedIn => 'लॉग इन';

  @override
  String queuesLoggedInTo(String name) {
    return '$name में लॉग इन';
  }

  @override
  String get queuesMineFailed => 'आपकी कतारें लोड नहीं हो सकीं।';

  @override
  String get queuesOnBreakSince => 'ब्रेक पर, कब से';

  @override
  String get queuesStateAvailable => 'खाली';

  @override
  String get queuesStateBusy => 'कॉल पर';

  @override
  String get queuesStateLoggedOut => 'लॉग आउट';

  @override
  String get queuesStateOnBreak => 'ब्रेक पर';

  @override
  String get queuesStateRinging => 'बज रहा है';

  @override
  String get queuesStateWrapUp => 'कॉल के बाद का काम';

  @override
  String get queuesTakeBreak => 'ब्रेक लें';

  @override
  String get queuesTitle => 'मेरी कतारें';

  @override
  String get readOnlyPage => 'आप यह पेज देख सकते हैं, पर इसे बदल नहीं सकते।';

  @override
  String get recentAddContact => 'संपर्कों में जोड़ें';

  @override
  String get recentAll => 'सभी';

  @override
  String get recentCallBack => 'वापस कॉल करें';

  @override
  String get recentContactsDenied => 'इस नंबर को सहेजने के लिए फ़ोन की सेटिंग में संपर्कों की अनुमति दें।';

  @override
  String get recentCopyNumber => 'नंबर कॉपी करें';

  @override
  String get recentDetailFailed => 'कॉल का ब्योरा लोड नहीं हो सका।';

  @override
  String get recentEarpiece => 'ईयरपीस';

  @override
  String get recentElsewhere => 'किसी और ने उठाई';

  @override
  String get recentEmptyIncoming => 'कोई इनकमिंग कॉल नहीं।';

  @override
  String get recentEmptyMissed => 'कोई मिस्ड कॉल नहीं।';

  @override
  String get recentEmptyOutgoing => 'कोई आउटगोइंग कॉल नहीं।';

  @override
  String get recentEmptyText => 'आपके किसी भी डिवाइस पर की गई और ली गई कॉल यहाँ दिखती हैं.';

  @override
  String get recentEmptyTitle => 'अभी कोई कॉल नहीं';

  @override
  String get recentFactCall => 'कॉल';

  @override
  String get recentFactDevice => 'डिवाइस';

  @override
  String get recentFactLength => 'अवधि';

  @override
  String get recentFactLine => 'लाइन';

  @override
  String get recentFactQuality => 'गुणवत्ता';

  @override
  String get recentFactQueue => 'कतार';

  @override
  String get recentFactWhen => 'कब';

  @override
  String get recentHelpLine => 'हेल्पलाइन';

  @override
  String get recentHiddenNumber => 'छिपा नंबर';

  @override
  String get recentIncoming => 'आने वाली';

  @override
  String get recentLoadFailed => 'कॉल लोड नहीं हो सकीं।';

  @override
  String get recentLoadMore => 'और लोड करें';

  @override
  String get recentMissed => 'छूटी';

  @override
  String get recentMissedAsFax => 'छूटी कॉल, फ़ैक्स मशीन जैसी लगी';

  @override
  String get recentNoExtension => 'आपके खाते में अभी कोई एक्सटेंशन नहीं है।';

  @override
  String get recentOpenDialPad => 'डायल पैड खोलें';

  @override
  String get recentOutgoing => 'जाने वाली';

  @override
  String get recentPause => 'रोकें';

  @override
  String get recentPlay => 'चलाओ';

  @override
  String get recentPlayerFailed => 'आवाज़ नहीं चल सकी।';

  @override
  String get recentPosition => 'स्थिति';

  @override
  String get recentRecordingForbidden => 'आप इस सर्वर पर रिकॉर्डिंग नहीं सुन सकते।';

  @override
  String get recentRecordingProcessing => 'रिकॉर्डिंग तैयार हो रही है।';

  @override
  String get recentRecordingTitle => 'रिकॉर्डिंग';

  @override
  String get recentSavedContact => 'संपर्कों में सहेजा गया';

  @override
  String recentSpeakerChannel(String channel) {
    return 'वक्ता $channel';
  }

  @override
  String get recentSummaryTitle => 'सारांश';

  @override
  String get recentTranscribe => 'ट्रांसक्राइब करें';

  @override
  String get recentTranscriptLoadFailed => 'ट्रांसक्रिप्ट लोड नहीं हो सका।';

  @override
  String get recentTranscriptNone => 'कोई ट्रांसक्रिप्ट नहीं है।';

  @override
  String get recentTranscriptPending => 'ट्रांसक्रिप्ट बन रहा है।';

  @override
  String get recentTranscriptSilent => 'इसमें किसी ने कुछ नहीं कहा।';

  @override
  String get recentTranscriptTitle => 'ट्रांसक्रिप्ट';

  @override
  String get record => 'रिकॉर्ड करें';

  @override
  String get recordingsActionFailed => 'यह नहीं हुआ। फिर से कोशिश करें।';

  @override
  String recordingsBetween(String from, String to) {
    return '$from से $to';
  }

  @override
  String get recordingsDelete => 'हटाएँ';

  @override
  String get recordingsDeleteConfirm => 'रिकॉर्डिंग सर्वर और आर्काइव दोनों से हट जाती है। इसे वापस नहीं किया जा सकता।';

  @override
  String get recordingsDeleteTitle => 'यह रिकॉर्डिंग हटाएँ?';

  @override
  String get recordingsEmpty => 'अभी तक कोई कॉल रिकॉर्ड नहीं हुई है।';

  @override
  String get recordingsLoadFailed => 'रिकॉर्डिंग लोड नहीं हो सकीं।';

  @override
  String recordingsMissingAll(String party) {
    return '$party: रिकॉर्ड नहीं हुआ';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: $from से आगे रिकॉर्ड नहीं हुआ';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: $from से $to तक रिकॉर्ड नहीं हुआ';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: $to तक रिकॉर्ड नहीं हुआ';
  }

  @override
  String get recordingsNotPlayable => 'इस रिकॉर्डिंग में चलाने के लिए कोई फ़ाइल नहीं है।';

  @override
  String get recordingsTitle => 'रिकॉर्डिंग';

  @override
  String get recoveryCode => 'रिकवरी कोड';

  @override
  String get refresh => 'रीफ़्रेश करें';

  @override
  String get retry => 'पुनः प्रयास';

  @override
  String get save => 'सहेजें';

  @override
  String get sessionsAppHeading => 'ऐप सत्र';

  @override
  String get sessionsBrowserHeading => 'ब्राउज़र सत्र';

  @override
  String get sessionsBrowserWebOnly => 'ब्राउज़र सत्र केवल वेब कंसोल में देखे और समाप्त किए जा सकते हैं.';

  @override
  String get sessionsEmpty => 'कोई सेशन नहीं।';

  @override
  String get sessionsEnd => 'खत्म करें';

  @override
  String get sessionsEndFailed => 'सेशन खत्म नहीं हो सका।';

  @override
  String get sessionsEndThisPhone =>
      'इससे यह फ़ोन इस फ़ोन सिस्टम से साइन आउट हो जाएगा. आप बाद में फिर साइन इन कर सकते हैं.';

  @override
  String sessionsLastSeen(String time) {
    return 'आखिरी गतिविधि: $time';
  }

  @override
  String get sessionsLoadFailed => 'सेशन लोड नहीं हो सके।';

  @override
  String get sessionsOwnNote => 'आपका खाता अभी कहाँ साइन इन है।';

  @override
  String get sessionsSignOutEverywhere => 'हर जगह से साइन आउट करें…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'आपके खाते का हर सेशन खत्म होगा, यह वाला भी। फिर आप दोबारा साइन इन करेंगे।';

  @override
  String sessionsStartedAt(String date) {
    return 'साइन इन $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'साइन इन $date, $ip से';
  }

  @override
  String get sessionsTitle => 'सेशन';

  @override
  String get sessionsUnknownDevice => 'अज्ञात ब्राउज़र';

  @override
  String get settingsAbout => 'परिचय';

  @override
  String get settingsAllowNotifications => 'सूचनाओं की अनुमति दें';

  @override
  String get settingsAppLock => 'ऐप लॉक';

  @override
  String get settingsAppLock15m => '15 मिनट';

  @override
  String get settingsAppLock1m => '1 मिनट';

  @override
  String get settingsAppLock30m => '30 मिनट';

  @override
  String get settingsAppLock5m => '5 मिनट';

  @override
  String get settingsAppLockAfter => 'इसके बाद लॉक करें';

  @override
  String get settingsAppLockHint =>
      'फ़िंगरप्रिंट, फेस अनलॉक या फ़ोन के स्क्रीन लॉक से ऐप खोलना लॉक करता है और ऐप स्विचर में सामग्री छिपाता है। आने वाली कॉल और सूचनाएँ फिर भी दिखती हैं।';

  @override
  String get settingsAppLockImmediately => 'तुरंत';

  @override
  String get settingsAppLockUnavailable => 'पहले फ़ोन की सेटिंग में फ़िंगरप्रिंट, फेस अनलॉक या स्क्रीन लॉक सेट करें।';

  @override
  String get settingsAppLockedReason => 'NeoPBX अनलॉक करें';

  @override
  String get settingsAppLockedTitle => 'NeoPBX लॉक है';

  @override
  String get settingsAppUnlock => 'अनलॉक करें';

  @override
  String get settingsAppearance => 'रूप';

  @override
  String get settingsCallWaiting => 'कॉल वेटिंग';

  @override
  String get settingsCalls => 'कॉल';

  @override
  String get settingsClose => 'सेटिंग्स बंद करें';

  @override
  String get settingsDefaultRoute => 'डिफ़ॉल्ट ऑडियो मार्ग';

  @override
  String get settingsDeviceOffline => 'ऑफ़लाइन';

  @override
  String get settingsDeviceOnline => 'ऑनलाइन';

  @override
  String get settingsDevicesEmpty => 'कोई पंजीकृत उपकरण नहीं।';

  @override
  String get settingsDevicesHeading => 'पंजीकृत उपकरण';

  @override
  String get settingsDevicesNoPermission => 'केवल प्रशासक इस फ़ोन सिस्टम के उपकरण देख सकते हैं।';

  @override
  String get settingsDiagnostics => 'निदान सहेजें';

  @override
  String get settingsDiagnosticsFailed => 'निदान फ़ाइल सहेजी नहीं जा सकी।';

  @override
  String get settingsDiagnosticsHint => 'टोकन, फ़ोन नंबर या नाम के बिना एक फ़ाइल लिखता है।';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'निदान $path में सहेजा गया।';
  }

  @override
  String get settingsDiagnosticsSend =>
      'अगर कोई कॉल ठीक नहीं रही, तो उसके तुरंत बाद इसे सहेजें और फ़ाइल उस व्यक्ति को भेजें जो आपका फ़ोन सिस्टम चलाता है।';

  @override
  String get settingsForwarding => 'कॉल अग्रेषण';

  @override
  String get settingsForwardingTitle => 'स्थिति और अग्रेषण';

  @override
  String get settingsGallery => 'कंपोनेंट गैलरी';

  @override
  String get settingsInputLevel => 'इनपुट स्तर';

  @override
  String get settingsLanguage => 'भाषा';

  @override
  String get settingsLicences => 'लाइसेंस';

  @override
  String get settingsLicencesNotices => 'तृतीय-पक्ष सूचनाएँ';

  @override
  String get settingsLicencesPackages => 'पैकेज';

  @override
  String get settingsMoveDown => 'नीचे ले जाएँ';

  @override
  String get settingsMoveUp => 'ऊपर ले जाएँ';

  @override
  String get settingsNoiseDefault => 'डिफ़ॉल्ट रूप से शोर दमन';

  @override
  String get settingsNotifications => 'सूचनाएँ';

  @override
  String get settingsNotifyCalls => 'इनकमिंग कॉल';

  @override
  String get settingsNotifyFax => 'फ़ैक्स';

  @override
  String get settingsNotifyHidePreview => 'प्रेषक और संदेश का पाठ छिपाएं';

  @override
  String get settingsNotifyHidePreviewHint => 'केवल NeoPBX और नया संदेश दिखाता है, बिना त्वरित उत्तर के।';

  @override
  String get settingsNotifyMeetings => 'मीटिंग';

  @override
  String get settingsNotifyMessages => 'संदेश';

  @override
  String get settingsNotifyMissed => 'मिस्ड कॉल';

  @override
  String get settingsNotifyOngoing => 'चल रही कॉल';

  @override
  String get settingsNotifyPermissionOff => 'फ़ोन की सेटिंग में सूचनाएँ बंद हैं।';

  @override
  String get settingsNotifyVoicemail => 'वॉइसमेल';

  @override
  String get settingsOpenPhoneSettings => 'फ़ोन सेटिंग खोलें';

  @override
  String get settingsPermissionDefault => 'अभी पूछा नहीं गया';

  @override
  String get settingsPermissionDenied => 'अवरुद्ध';

  @override
  String get settingsPermissionGranted => 'अनुमति है';

  @override
  String get settingsPhoneCallList => 'फ़ोन की कॉल सूची में कॉल दिखाएँ';

  @override
  String get settingsPhoneSystemActive => 'डायल पैड यहाँ से कॉल करता है';

  @override
  String get settingsPhoneSystemName => 'इस फ़ोन पर नाम';

  @override
  String get settingsPhoneSystemRename => 'नाम बदलें';

  @override
  String get settingsPhoneSystemRenameTitle => 'फ़ोन सिस्टम का नाम बदलें';

  @override
  String get settingsPlayTone => 'रिंग टोन चलाएँ';

  @override
  String get settingsRemove => 'इस फ़ोन से हटाएँ';

  @override
  String get settingsRemoveEmergency => 'एक आपातकालीन कॉल चल रही है। पहले कॉल काटें।';

  @override
  String get settingsRemoveText => 'ऐप साइन आउट करके यह फ़ोन सिस्टम भूल जाता है. आप इसे बाद में फिर जोड़ सकते हैं.';

  @override
  String settingsRemoveTitle(String name) {
    return '$name हटाएँ?';
  }

  @override
  String get settingsRingTone => 'रिंग टोन';

  @override
  String get settingsRingToneSystem => 'फ़ोन का डिफ़ॉल्ट';

  @override
  String get settingsRouteBluetooth => 'ब्लूटूथ या हेडसेट';

  @override
  String get settingsRouteEarpiece => 'फ़ोन';

  @override
  String get settingsRouteSpeaker => 'स्पीकर';

  @override
  String get settingsRunSetup => 'सेटअप फिर से चलाएँ';

  @override
  String get settingsSameAsPhone => 'फ़ोन के जैसा';

  @override
  String get settingsSecurity => 'सुरक्षा';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: सर्वर $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: संस्करण उपलब्ध नहीं';
  }

  @override
  String get settingsSessionsAndDevices => 'सत्र और उपकरण';

  @override
  String get settingsSessionsThisPhone => 'यह फ़ोन';

  @override
  String get settingsSignInAgain => 'फिर से साइन इन करें';

  @override
  String get settingsSignOutAfterCall => 'कॉल समाप्त होने पर साइन आउट होगा।';

  @override
  String get settingsSignOutNotDeleted =>
      'साइन आउट हो गया। सहेजा गया साइन-इन अभी इस डिवाइस से हटाया नहीं जा सका। NeoPBX फिर से कोशिश करेगा।';

  @override
  String get settingsSignOutPhone => 'इस फ़ोन से साइन आउट करें';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'जब तक आप फिर से साइन इन नहीं करते, इस फ़ोन पर $name से कॉल नहीं आएँगी।';
  }

  @override
  String get settingsSmartPaste => 'स्मार्ट पेस्ट';

  @override
  String get settingsSmartPasteHint => 'क्लिपबोर्ड में फ़ोन नंबर होने पर कॉल करने या पेस्ट करने का विकल्प दें।';

  @override
  String get settingsStaySignedIn => 'साइन इन रहें';

  @override
  String get settingsStopTest => 'रोकें';

  @override
  String get settingsTestMic => 'माइक्रोफ़ोन जाँचें';

  @override
  String get settingsTestSpeaker => 'परीक्षण टोन चलाएँ';

  @override
  String get settingsTitle => 'सेटिंग्स';

  @override
  String get settingsToneBright => 'चमकीली';

  @override
  String get settingsToneChord => 'कॉर्ड';

  @override
  String get settingsToneClassic => 'क्लासिक';

  @override
  String get settingsToneSoft => 'मधुर';

  @override
  String settingsVersion(String version) {
    return 'संस्करण $version';
  }

  @override
  String get settingsVibration => 'कंपन';

  @override
  String get setupAudioText => 'कुछ बोलें। जब माइक्रोफ़ोन आपको सुनेगा तो पट्टी हिलेगी।';

  @override
  String get setupAudioTitle => 'अपना ऑडियो जाँचें';

  @override
  String get setupMicAllow => 'माइक्रोफ़ोन की अनुमति दें';

  @override
  String get setupMicAllowed => 'माइक्रोफ़ोन की अनुमति मिल गई।';

  @override
  String get setupMicText =>
      'कॉल करने और लेने के लिए NeoPBX को माइक्रोफ़ोन की आवश्यकता है। ऑडियो केवल कॉल के दौरान भेजा जाता है।';

  @override
  String get setupNotificationsAllowed => 'सूचनाओं की अनुमति मिल गई।';

  @override
  String get setupNotificationsText =>
      'NeoPBX आपको इनकमिंग कॉल, संदेश और वॉइसमेल की सूचना देने के लिए सूचनाओं का उपयोग करता है।';

  @override
  String get setupPlayTestSound => 'परीक्षण ध्वनि चलाएँ';

  @override
  String get setupSkip => 'छोड़ें';

  @override
  String get setupStart => 'शुरू करें';

  @override
  String setupStep(String current, String total) {
    return 'चरण $current / $total';
  }

  @override
  String get setupSystemText =>
      'डायल पैड से कॉल इस फ़ोन सिस्टम के माध्यम से जाती हैं। आप बाद में सेटिंग में दूसरा जोड़ सकते हैं।';

  @override
  String get setupSystemTitle => 'अपना फ़ोन सिस्टम चुनें';

  @override
  String get signIn => 'साइन इन करें';

  @override
  String get signInAddressNotAllowed => 'इस फ़ोन सिस्टम तक आपके पते से नहीं पहुँचा जा सकता।';

  @override
  String get signInCode => 'कोड';

  @override
  String get signInCodeText => 'अपना ऑथेंटिकेटर ऐप खोलें और इस फ़ोन सिस्टम के लिए दिखाए गए छह अंक डालें.';

  @override
  String get signInCodeTitle => 'कोड डालें';

  @override
  String get signInEnrolAccountNote =>
      'आगे बढ़ने से पहले पक्का करें कि आप इस फ़ोन सिस्टम पर भरोसा करते हैं. यह फ़ोन उस खाते में साइन इन होगा जिसने कोड बनाया था.';

  @override
  String get signInEnrolCameraDenied =>
      'QR कोड स्कैन करने के लिए फ़ोन की सेटिंग्स में कैमरा अनुमति दें, या इसके बजाय सेटअप फ़ाइल इम्पोर्ट करें.';

  @override
  String get signInEnrolCameraUnavailable =>
      'इस डिवाइस पर कोई कैमरा उपलब्ध नहीं है. इसके बजाय सेटअप फ़ाइल इम्पोर्ट करें.';

  @override
  String get signInEnrolConfirm => 'इस फ़ोन सिस्टम में साइन इन करें';

  @override
  String get signInEnrolExpired =>
      'यह सेटअप कोड समाप्त हो गया है या पहले ही उपयोग हो चुका है. वेब कंसोल में नया कोड बनाएँ और फिर कोशिश करें.';

  @override
  String get signInEnrolInvalid => 'वह सेटअप कोड या फ़ाइल मान्य नहीं है.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'इस फ़ोन पर इस फ़ोन सिस्टम के लिए $account पहले से है. आगे बढ़ने पर वह साइन-इन बदल जाएगा.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'फ़ोन सिस्टम: $host';
  }

  @override
  String get signInEnrolTitle => 'सेटअप की पुष्टि करें';

  @override
  String get signInErrorUnknown => 'कुछ गड़बड़ हो गई. फिर से कोशिश करें.';

  @override
  String get signInImportFile => 'सेटअप फ़ाइल इम्पोर्ट करें';

  @override
  String signInInviteAccount(String name, String username) {
    return 'खाता: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'यह कोड काम नहीं करता। जिसने यह दिया था, उससे नया कोड माँगें।';

  @override
  String get signInInviteNeedsBrowser =>
      'इस फ़ोन सिस्टम को दूसरा कारक चाहिए जिसे यह ऐप सेट नहीं कर सकता। पासवर्ड चुनने के लिए लिंक ब्राउज़र में खोलें, फिर यहाँ साइन इन करें।';

  @override
  String get signInInviteNote =>
      'तभी आगे बढ़ें जब यह आप हों और आपको इस फ़ोन सिस्टम पर भरोसा हो। इसके बाद आप चुनेंगे कि कैसे साइन इन करें।';

  @override
  String get signInInviteTitle => 'आपका आमंत्रण';

  @override
  String get signInMustEnrol =>
      'आपका फ़ोन सिस्टम पहले दूसरा फ़ैक्टर माँगता है. उसे वेब कंसोल में सेट करें, फिर यहाँ साइन इन करें.';

  @override
  String get signInNoKeyring =>
      'इस कंप्यूटर पर आपका साइन-इन सुरक्षित रखने के लिए कोई कीरिंग नहीं है. GNOME Keyring या KWallet सेट अप करें, फिर दोबारा कोशिश करें.';

  @override
  String get signInNoMethods => 'यह फ़ोन सिस्टम इस ऐप से साइन इन करने का कोई तरीका नहीं देता.';

  @override
  String get signInOtherAddress => 'दूसरा पता इस्तेमाल करें';

  @override
  String get signInPasskey => 'पासकी से साइन इन करें';

  @override
  String get signInPasskeyFailed => 'पासकी से साइन इन नहीं हो पाया।';

  @override
  String get signInPasskeyNone => 'इस फ़ोन पर इस फ़ोन सिस्टम के लिए कोई पासकी नहीं मिली.';

  @override
  String signInPresetServer(String host) {
    return 'आपके व्यवस्थापक ने यह सर्वर तय किया है: $host';
  }

  @override
  String signInProvider(String name) {
    return '$name से साइन इन करें';
  }

  @override
  String signInProviderFailed(String name) {
    return '$name से साइन इन पूरा नहीं हुआ.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'यह फ़ोन सिस्टम अभी $name से ऐप में साइन इन नहीं करा सकता. अपने पासवर्ड से साइन इन करें या अपने व्यवस्थापक से पूछें.';
  }

  @override
  String get signInRecoverySaved => 'मैंने इन्हें सहेज लिया';

  @override
  String get signInRecoveryText =>
      'अगर यह फ़ोन खो जाए तो हर कोड से आप एक बार साइन इन कर सकते हैं। इन्हें सुरक्षित जगह रखें। ये केवल अभी दिखते हैं।';

  @override
  String get signInRecoveryTitle => 'अपने रिकवरी कोड सहेजें';

  @override
  String get signInScanQr => 'QR कोड स्कैन करें';

  @override
  String get signInSessionAfterCall => 'आपका सत्र समाप्त हो गया। इस कॉल के बाद फिर से साइन इन करें।';

  @override
  String get signInSessionEnded => 'सर्वर पर आपका सत्र समाप्त हो गया है, इसलिए आपको फिर से साइन इन करना होगा.';

  @override
  String get signInSessionMigrated => 'इस ऐप में साइन-इन का तरीका अपडेट हुआ है, इसलिए आपको फिर से साइन इन करना होगा.';

  @override
  String get signInSessionNotSaved =>
      'नया साइन-इन इस डिवाइस पर सेव नहीं हो सका। डिवाइस या उसका कीरिंग अनलॉक करें, स्टोरेज जाँचें, फिर से साइन इन करें।';

  @override
  String get signInSessionReused =>
      'इस साइन-इन की एक पुरानी कॉपी इस्तेमाल हुई, इसलिए सुरक्षा के लिए इसे बंद कर दिया गया। फिर से साइन इन करें और सेशन में ऐसे डिवाइस देखें जिन्हें आप नहीं जानते।';

  @override
  String get signInSessionUnknown => 'यह फ़ोन सिस्टम अब इस साइन-इन को नहीं पहचानता। फिर से साइन इन करें।';

  @override
  String get signInSetupNewPassword => 'नया पासवर्ड';

  @override
  String get signInSetupPasskey => 'इस फ़ोन पर पासकी इस्तेमाल करें';

  @override
  String get signInSetupPasswordMismatch => 'दोनों पासवर्ड अलग हैं।';

  @override
  String get signInSetupRepeatPassword => 'पासवर्ड दोबारा लिखें';

  @override
  String get signInSetupSavePassword => 'पासवर्ड सहेजें';

  @override
  String get signInSetupText => 'अब से आप इसी से साइन इन करेंगे। इसे कोई और नहीं जानेगा, आपका व्यवस्थापक भी नहीं।';

  @override
  String get signInSetupTitle => 'चुनें कि आप कैसे साइन इन करेंगे';

  @override
  String signInTitle(String name) {
    return '$name में साइन इन करें';
  }

  @override
  String get signInUseAppCode => 'ऐप का कोड इस्तेमाल करें';

  @override
  String get signInUseRecovery => 'रिकवरी कोड इस्तेमाल करें';

  @override
  String get signOut => 'साइन आउट करें';

  @override
  String get speaker => 'स्पीकर';

  @override
  String get speechMakeTranscript => 'ट्रांसक्राइब करें';

  @override
  String get speechMakeTranscriptAgain => 'फिर से ट्रांसक्राइब करें';

  @override
  String get speechSummaryPending => 'सारांश लिखा जा रहा है।';

  @override
  String get speechSummaryTitle => 'सारांश';

  @override
  String speechTranscriptFailed(String reason) {
    return 'कोई ट्रांसक्रिप्ट नहीं: $reason';
  }

  @override
  String get speechTranscriptPending => 'ट्रांसक्रिप्ट बन रहा है।';

  @override
  String get speechTranscriptSilent => 'इसमें किसी ने कुछ नहीं कहा।';

  @override
  String get speechTranscriptTitle => 'ट्रांसक्रिप्ट';

  @override
  String get statusActive => 'सक्रिय';

  @override
  String get statusAvailable => 'उपलब्ध';

  @override
  String get statusAvailableDetail => 'कॉल आपके सभी डिवाइस पर बजती हैं';

  @override
  String get statusAway => 'दूर';

  @override
  String get statusAwayDetail => 'कॉल बजती रहती हैं, टीम देखती है कि आप दूर हैं';

  @override
  String statusChange(String status) {
    return 'आपकी स्थिति: $status. स्थिति बदलें';
  }

  @override
  String get statusClear => 'स्थिति साफ़ करें';

  @override
  String get statusCustomTime => 'समय चुनें';

  @override
  String get statusDnd => 'परेशान न करें';

  @override
  String get statusDndDetail => 'कॉल वॉइसमेल पर जाती हैं';

  @override
  String get statusDuration1h => '1 घंटा';

  @override
  String get statusDuration2h => '2 घंटे';

  @override
  String get statusDuration30m => '30 मिनट';

  @override
  String get statusDuration4h => '4 घंटे';

  @override
  String get statusDuration8h => '8 घंटे';

  @override
  String get statusNoRingDetail => 'कॉल आपके उपकरणों पर नहीं बजतीं';

  @override
  String get statusRevertTo => 'फिर वापस जाएँ';

  @override
  String get statusSave => 'सहेजें';

  @override
  String get statusTitle => 'आपकी स्थिति';

  @override
  String statusUntilShort(String time) {
    return '$time तक';
  }

  @override
  String get stayChannel => 'कनेक्शन';

  @override
  String get stayConnecting => 'कनेक्ट हो रहा है';

  @override
  String stayMissed(String time) {
    return 'NeoPBX बंद था। $time से कॉल नहीं बजीं।';
  }

  @override
  String get stayOffline => 'अभी कॉल नहीं बजतीं';

  @override
  String get stayOpenAgain => 'फिर से कनेक्ट करने के लिए NeoPBX खोलें।';

  @override
  String get stayReady => 'कॉल के लिए तैयार';

  @override
  String get staySetting => 'कॉल के लिए कनेक्ट रहें';

  @override
  String get staySettingText =>
      'इस ऐप में पुश सेवा नहीं है, इसलिए बंद रहने पर भी बजने के लिए यह कनेक्ट रहता है। इससे बैटरी खर्च होती है।';

  @override
  String staySystemsAway(String names) {
    return '$names से कनेक्ट नहीं';
  }

  @override
  String get stepUpCode => 'आपके ऐप का कोड';

  @override
  String get stepUpCodeHint => 'या आपके रिकवरी कोड में से एक।';

  @override
  String get stepUpCodeRequired => 'कोड डालें।';

  @override
  String get stepUpConfirm => 'पुष्टि करें';

  @override
  String get stepUpFailed => 'पासवर्ड या कोड गलत है।';

  @override
  String get stepUpMessage => 'इस बदलाव के लिए आपका पासवर्ड फिर से चाहिए।';

  @override
  String get stepUpPasskey => 'पासकी इस्तेमाल करें';

  @override
  String get stepUpPasskeyFailed => 'यह काम नहीं किया। बिना PIN वाली सुरक्षा कुंजी को आपका पासवर्ड भी चाहिए।';

  @override
  String get stepUpPassword => 'आपका पासवर्ड';

  @override
  String get stepUpPasswordRequired => 'अपना पासवर्ड डालें।';

  @override
  String stepUpProvider(String name) {
    return '$name पर पुष्टि करें कि यह आप हैं। यह आपके ब्राउज़र में खुलता है, और उसके बाद आप ऐप पर लौट आते हैं।';
  }

  @override
  String get stepUpProviderContinue => 'जारी रखें';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'इस डिवाइस का कोई भी ब्राउज़र $name नहीं खोल सका। कोई ब्राउज़र इंस्टॉल करें या चालू करें और फिर से कोशिश करें।';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name ने पुष्टि की कि यह आप हैं, लेकिन यह नहीं बताया कि आपने कब साइन इन किया, इसलिए NeoPBX इसे स्वीकार नहीं कर सकता। किसी एडमिनिस्ट्रेटर को $name से साइन-इन का समय भिजवाना होगा।';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name ने आपसे दोबारा साइन इन करने को नहीं कहा, इसलिए वह पुष्टि नहीं कर सका कि यह आप हैं। $name से साइन आउट करें, वहाँ फिर से साइन इन करें और एक बार और कोशिश करें।';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'आपने $name पर किसी और के रूप में साइन इन किया। वहाँ अपने खाते से साइन इन करें और फिर से कोशिश करें।';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name ने पुष्टि नहीं की कि यह आप हैं। वहाँ साइन इन रद्द या अस्वीकार हुआ।';
  }

  @override
  String get stepUpProviderSignedOut => 'इस बीच आप साइन आउट हो गए। फिर से साइन इन करें और बदलाव एक बार और करें।';

  @override
  String get stepUpProviderTooLate => 'पुष्टि में बहुत समय लगा। फिर से कोशिश करें।';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name से अभी संपर्क नहीं हो पा रहा है। थोड़ी देर में फिर से कोशिश करें।';
  }

  @override
  String get stepUpTitle => 'पुष्टि करें कि यह आप हैं';

  @override
  String get stop => 'रोकें';

  @override
  String get systemsAdd => 'फ़ोन सिस्टम जोड़ें';

  @override
  String systemsDetail(String name, String number) {
    return '$name, एक्सटेंशन $number';
  }

  @override
  String get systemsHeading => 'फ़ोन सिस्टम';

  @override
  String get systemsSignedOut => 'साइन आउट';

  @override
  String get systemsTitle => 'फ़ोन सिस्टम';

  @override
  String get tabsChat => 'चैट';

  @override
  String get tabsContacts => 'संपर्क';

  @override
  String get tabsFax => 'फ़ैक्स';

  @override
  String get tabsRecent => 'हाल के';

  @override
  String tabsRecentCount(String count) {
    return 'हालिया ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'हालिया, $count मिस्ड';
  }

  @override
  String get tabsTeam => 'टीम';

  @override
  String get tabsVoicemail => 'वॉइसमेल';

  @override
  String get teamAllDepartments => 'सभी विभाग';

  @override
  String get teamChatAction => 'चैट';

  @override
  String get teamDepartment => 'विभाग';

  @override
  String get teamEmptyText => 'आपके सहकर्मी और उनकी स्थिति यहाँ दिखती है.';

  @override
  String get teamEmptyTitle => 'दिखाने के लिए कोई सहकर्मी नहीं';

  @override
  String get teamEveryone => 'सभी';

  @override
  String teamExtensionLine(String number) {
    return 'एक्सटेंशन $number';
  }

  @override
  String get teamFavourite => 'पसंदीदा';

  @override
  String get teamFavouriteFailed => 'पसंदीदा सहेजा नहीं जा सका। फिर से कोशिश करें।';

  @override
  String get teamFavourites => 'पसंदीदा';

  @override
  String get teamFavouritesOnly => 'केवल पसंदीदा दिखाएं';

  @override
  String get teamLoadFailed => 'सहकर्मी लोड नहीं हो सके।';

  @override
  String get teamNobodyMatches => 'टीम में कोई मेल नहीं खाता।';

  @override
  String get teamNumbers => 'नंबर';

  @override
  String get teamPresenceOffline => 'ऑफ़लाइन';

  @override
  String get teamPresenceOnCall => 'कॉल पर';

  @override
  String get teamPresenceOnHold => 'होल्ड पर';

  @override
  String get teamPresenceRinging => 'बज रहा है';

  @override
  String get teamQueueBreak => 'ब्रेक पर';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, कोई प्रतीक्षा में नहीं';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count प्रतीक्षा में';
  }

  @override
  String get teamSearch => 'टीम में खोजें';

  @override
  String get teamStatusCustom1 => 'लंच';

  @override
  String get teamStatusCustom2 => 'व्यावसायिक यात्रा';

  @override
  String get teamStatusNote => 'स्थिति';

  @override
  String get themeDark => 'गहरा';

  @override
  String get themeLight => 'हल्का';

  @override
  String get today => 'आज';

  @override
  String get undo => 'पूर्ववत करें';

  @override
  String get updateAllow => 'Android एक बार पूछता है कि क्या NeoPBX अपने अपडेट इंस्टॉल कर सकता है।';

  @override
  String get updateAllowButton => 'अनुमति दें';

  @override
  String get updateBlocked => 'यह फ़ोन अपडेट की अनुमति नहीं देता। अपने एडमिनिस्ट्रेटर से पूछें।';

  @override
  String get updateBusy => 'कॉल के दौरान या फ़ैक्स भेजे जाते समय नहीं। उसके बाद फिर कोशिश करें।';

  @override
  String get updateByAdmin => 'आपका एडमिनिस्ट्रेटर इस ऐप को अपडेट करता है।';

  @override
  String updateDeveloper(String version) {
    return 'Android ने संस्करण $version नहीं लिया: Google इसके डेवलपर को अभी नहीं जानता। फ़ोन के डेवलपर विकल्प ऐसे ऐप की अनुमति दे सकते हैं।';
  }

  @override
  String get updateInstall => 'अपडेट करें';

  @override
  String get updateInstallText =>
      'NeoPBX थोड़ी देर के लिए बंद होता है। उसके तुरंत बाद कॉल फिर बजती हैं, आपके खोलने से पहले भी।';

  @override
  String get updateLook => 'अपडेट खोजें';

  @override
  String get updateLooking => 'अपडेट खोजे जा रहे हैं…';

  @override
  String get updateNetwork => 'Android अपडेट की जाँच नहीं कर सका। फ़ोन को इंटरनेट से कनेक्ट करें और फिर कोशिश करें।';

  @override
  String get updateNoPackage => 'नए संस्करण में इस डिवाइस के लिए पैकेज नहीं है।';

  @override
  String get updateNoSpace => 'अपडेट के लिए इस फ़ोन पर पर्याप्त जगह नहीं है।';

  @override
  String get updateOtherApp => 'जिस ऐप ने NeoPBX इंस्टॉल किया, वही इसे अपडेट भी करता है।';

  @override
  String get updateOwnBuild => 'यह कॉपी NeoPBX ने नहीं बनाई, इसलिए इसे उससे अपडेट नहीं मिलते।';

  @override
  String updateReady(String version) {
    return 'संस्करण $version तैयार है।';
  }

  @override
  String get updateTitle => 'अपडेट';

  @override
  String get updateUpToDate => 'NeoPBX अप टू डेट है।';

  @override
  String updateWaitsWifi(String version) {
    return 'संस्करण $version आ गया है। फ़ोन के Wi-Fi पर आते ही यह डाउनलोड होगा।';
  }

  @override
  String get updateWifiOnly => 'केवल Wi-Fi पर डाउनलोड करें';

  @override
  String get username => 'उपयोगकर्ता नाम';

  @override
  String get voicemailAccessDenied => 'आपको यह वॉइसमेल बॉक्स देखने या बदलने की अनुमति नहीं है।';

  @override
  String get voicemailActionFailed => 'यह नहीं हुआ। फिर से कोशिश करो।';

  @override
  String get voicemailActiveGreeting => 'सक्रिय अभिवादन';

  @override
  String get voicemailAudioFailed => 'रिकॉर्डिंग चलाई नहीं जा सकी। फिर से कोशिश करें।';

  @override
  String get voicemailAudioOutput => 'ऑडियो आउटपुट';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'ऑडियो आउटपुट: $output';
  }

  @override
  String get voicemailBluetooth => 'ब्लूटूथ';

  @override
  String get voicemailBoxOff => 'बंद: कॉल करने वाले संदेश नहीं छोड़ सकते';

  @override
  String get voicemailBoxPicker => 'वॉइसमेल बॉक्स';

  @override
  String get voicemailCallBack => 'वापस कॉल करो';

  @override
  String get voicemailChatUnavailable => 'इस सहकर्मी के साथ चैट नहीं खुल सकी।';

  @override
  String get voicemailColCaller => 'कॉल करने वाला';

  @override
  String get voicemailColLength => 'अवधि';

  @override
  String get voicemailColReceived => 'प्राप्त';

  @override
  String get voicemailDelete => 'संदेश हटाओ';

  @override
  String get voicemailDeletedDone => 'संदेश हटा दिया गया।';

  @override
  String get voicemailDeliveryAttach => 'रिकॉर्डिंग के साथ एक मेल';

  @override
  String get voicemailDeliveryAttachDelete => 'रिकॉर्डिंग के साथ एक मेल, फिर उसे हटाओ';

  @override
  String get voicemailDeliveryNone => 'कोई मेल नहीं';

  @override
  String get voicemailDeliveryNotify => 'लिंक के साथ एक मेल';

  @override
  String get voicemailEarpiece => 'ईयरपीस';

  @override
  String get voicemailEmptyFiltered => 'फ़िल्टर से कोई संदेश मेल नहीं खाता।';

  @override
  String get voicemailEmptyText => 'आपके लिए संदेश और जिन मेलबॉक्स को आप सुन सकते हैं, वे यहाँ दिखते हैं.';

  @override
  String get voicemailEmptyTitle => 'कोई संदेश नहीं';

  @override
  String get voicemailFilterAll => 'सभी';

  @override
  String get voicemailFilterHeard => 'सुने गए';

  @override
  String get voicemailFilterNew => 'नए';

  @override
  String get voicemailForward => 'आगे भेजो';

  @override
  String get voicemailForwardHint => 'उस वॉइसमेल बॉक्स को एक कॉपी मिलती है; यह बॉक्स संदेश रखता है।';

  @override
  String get voicemailForwardPick => 'वॉइसमेल बॉक्स चुनो';

  @override
  String get voicemailForwardTitle => 'संदेश आगे भेजो';

  @override
  String voicemailForwardedDone(String box) {
    return 'एक कॉपी $box को गई।';
  }

  @override
  String get voicemailGreetingBusy => 'कॉल पर';

  @override
  String get voicemailGreetingBusyHint => 'जब तुम दूसरी कॉल पर होते हो तब बजता है।';

  @override
  String get voicemailGreetingByPhone => 'फ़ोन से रिकॉर्ड किया गया';

  @override
  String get voicemailGreetingDefault => 'डिफ़ॉल्ट घोषणा';

  @override
  String get voicemailGreetingDelete => 'अभिवादन हटाओ';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'अभिवादन $greeting हटाएँ? डिफ़ॉल्ट घोषणा फिर से बजेगी।';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'यह अभिवादन हटाएँ?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'अभिवादन $greeting हटा दिया गया।';
  }

  @override
  String get voicemailGreetingName => 'तुम्हारा नाम';

  @override
  String get voicemailGreetingNameHint => 'डिफ़ॉल्ट घोषणा में नंबर की जगह बोला जाता है।';

  @override
  String get voicemailGreetingRecordedState => 'रिकॉर्ड किया गया';

  @override
  String get voicemailGreetingTemporary => 'अस्थायी';

  @override
  String get voicemailGreetingTemporaryHint => 'चालू रहने तक बाकी अभिवादनों की जगह बजता है, जैसे छुट्टियों में।';

  @override
  String get voicemailGreetingUnavailable => 'उपलब्ध नहीं';

  @override
  String get voicemailGreetingUnavailableHint => 'जब कोई जवाब नहीं देता या कोई फ़ोन ऑनलाइन नहीं होता तब बजता है।';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'अभिवादन $greeting सहेज लिया गया।';
  }

  @override
  String get voicemailGreetingUploadedState => 'अपलोड किया गया';

  @override
  String get voicemailGreetingsFailed => 'अभिवादन लोड नहीं हो सके।';

  @override
  String get voicemailGroupAdmin => 'वॉइसमेल बॉक्स';

  @override
  String get voicemailGroupMenu => 'डायल-इन मेनू';

  @override
  String get voicemailGroupMenuDesc => 'किसी फ़ोन पर *97 डायल करो, या बाहर से कॉल करके वॉइसमेल बॉक्स और उसका PIN डालो।';

  @override
  String get voicemailGroupTemporary => 'अस्थायी अभिवादन';

  @override
  String get voicemailHeadphones => 'हेडफ़ोन';

  @override
  String get voicemailLanguageDe => 'जर्मन';

  @override
  String get voicemailLanguageDefault => 'विभाग जैसा';

  @override
  String get voicemailLanguageEn => 'अंग्रेज़ी';

  @override
  String get voicemailListFailed => 'संदेश लोड नहीं हो सके।';

  @override
  String get voicemailListen => 'सुनो';

  @override
  String get voicemailLoadFailed => 'तुम्हारे वॉइसमेल बॉक्स लोड नहीं हो सके।';

  @override
  String get voicemailLoadMore => 'और दिखाएँ';

  @override
  String get voicemailLockedUntil => 'गलत PIN के बाद तब तक लॉक';

  @override
  String get voicemailMailAddressInvalid => 'मान्य ईमेल पता दर्ज करें या इसे खाली छोड़ें।';

  @override
  String get voicemailMarkHeard => 'सुना हुआ चिह्नित करो';

  @override
  String get voicemailMarkNew => 'नया चिह्नित करो';

  @override
  String get voicemailMicDeniedText =>
      'अभिवादन रिकॉर्ड करने के लिए NeoPBX को माइक्रोफ़ोन की आवश्यकता है। फ़ोन की सेटिंग्स में NeoPBX के लिए माइक्रोफ़ोन चालू करें और फिर कोशिश करें।';

  @override
  String voicemailNewCount(String count) {
    return '$count नए';
  }

  @override
  String get voicemailNoBox => 'तुम्हारे खाते का कोई एक्सटेंशन नहीं है, इसलिए कोई वॉइसमेल बॉक्स नहीं है।';

  @override
  String get voicemailNoForwardTargets => 'फ़ॉरवर्ड करने के लिए कोई अन्य वॉइसमेल बॉक्स उपलब्ध नहीं है।';

  @override
  String get voicemailPause => 'रोकें';

  @override
  String get voicemailPinAgain => 'वही PIN फिर से';

  @override
  String get voicemailPinChange => 'PIN बदलो…';

  @override
  String get voicemailPinChoose => 'PIN चुनो…';

  @override
  String get voicemailPinInvalid => '4 से 12 अंक दर्ज करें।';

  @override
  String get voicemailPinMismatch => 'दोनों PIN एक जैसे नहीं हैं।';

  @override
  String get voicemailPinNew => 'नया PIN';

  @override
  String get voicemailPinRules =>
      'केवल अंक, कम से कम चार। दोहराए गए अंक, 1234 जैसे क्रम और एक्सटेंशन का नंबर स्वीकार नहीं होते।';

  @override
  String get voicemailPinSave => 'PIN सहेजो';

  @override
  String get voicemailPinSaved => 'PIN सहेज लिया गया।';

  @override
  String get voicemailPinSetHelp => 'इस वॉइसमेल बॉक्स का PIN है।';

  @override
  String get voicemailPinUnsetHelp => 'PIN के बिना वॉइसमेल बॉक्स केवल उसके अपने फ़ोन से खुलता है।';

  @override
  String get voicemailPlay => 'चलाओ';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'प्लेबैक गति: $speed';
  }

  @override
  String get voicemailRecordAgain => 'फिर से रिकॉर्ड करें';

  @override
  String voicemailRecordGreeting(String greeting) {
    return '$greeting रिकॉर्ड करें';
  }

  @override
  String get voicemailRecording => 'रिकॉर्डिंग हो रही है';

  @override
  String get voicemailScrubPosition => 'संदेश में स्थिति';

  @override
  String get voicemailSelectMessage => 'सुनने और ट्रांसक्रिप्ट पढ़ने के लिए कोई संदेश चुनें।';

  @override
  String get voicemailSetDelivery => 'नए संदेशों के बारे में मेल';

  @override
  String get voicemailSetDeliveryHelp => 'नीचे दिए पते पर जाता है, नहीं तो खाते के पते पर।';

  @override
  String get voicemailSetEnabled => 'कॉल करने वाले संदेश छोड़ सकते हैं';

  @override
  String get voicemailSetEnabledHelp => 'बंद: कोई वॉइसमेल बॉक्स तक नहीं पहुँचता और संदेश लैंप बुझा रहता है।';

  @override
  String get voicemailSetLanguage => 'घोषणाओं की भाषा';

  @override
  String get voicemailSetLanguageHelp => 'कॉल करने वाले और डायल-इन मेनू क्या सुनते हैं।';

  @override
  String get voicemailSetLocked => 'लॉक';

  @override
  String get voicemailSetMailAddress => 'मेल पता';

  @override
  String get voicemailSetMailAddressHelp => 'खाली: तुम्हारे खाते का पता।';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => 'संदेश से पहले बताओ किसने कॉल किया';

  @override
  String get voicemailSetPlayReceivedAt => 'बताओ संदेश कब आया';

  @override
  String get voicemailSetSkipPin => 'मेरे अपने फ़ोन से PIN नहीं';

  @override
  String get voicemailSetSkipPinHelp => 'तुम्हारे किसी डिवाइस पर *97 वॉइसमेल बॉक्स तुरंत खोल देता है।';

  @override
  String get voicemailSetTakeUnanswered => 'बिना जवाब वाली कॉल लो';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'जब कोई फ़ॉरवर्डिंग नियम ऐसी कॉल नहीं लेता जिसका जवाब नहीं मिला, जो व्यस्त है या जिसे कोई फ़ोन नहीं मिला, तो वह यहाँ खत्म होती है।';

  @override
  String get voicemailSetTemporary => 'अस्थायी अभिवादन चलाओ';

  @override
  String get voicemailSetTemporaryHelp => 'कॉल करने वाले इसे बाकी अभिवादनों की जगह सुनते हैं।';

  @override
  String get voicemailSetTemporaryMissing => 'पहले एक अस्थायी अभिवादन रिकॉर्ड या अपलोड करो।';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'इस बीच वॉइसमेल बॉक्स की सेटिंग्स बदल दी गईं। अब मौजूदा स्थिति दिख रही है; अपना बदलाव फिर से करें।';

  @override
  String get voicemailSettingsSaved => 'वॉइसमेल बॉक्स की सेटिंग्स सहेजी गईं।';

  @override
  String get voicemailStateHeard => 'सुना गया';

  @override
  String get voicemailStateNew => 'नया';

  @override
  String get voicemailTabGreetings => 'अभिवादन';

  @override
  String voicemailTabNewLabel(String count) {
    return 'वॉइसमेल, $count नए';
  }

  @override
  String get voicemailTabSettings => 'सेटिंग्स';

  @override
  String get voicemailUnknownCaller => 'अज्ञात कॉलर';

  @override
  String get voicemailUnlock => 'लॉक खत्म करो';

  @override
  String get voicemailUnlocked => 'लॉक खत्म हो गया।';

  @override
  String get yesterday => 'कल';
}
