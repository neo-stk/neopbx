// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Arabic (`ar`).
class AppLocalizationsAr extends AppLocalizations {
  AppLocalizationsAr([String locale = 'ar']) : super(locale);

  @override
  String get addAddress => 'العنوان';

  @override
  String get addChecking => 'جارٍ التحقق من العنوان';

  @override
  String get addErrorAppTooOld => 'هذا التطبيق قديم جدًا لنظام الهاتف. حدّث التطبيق وحاول مجددًا.';

  @override
  String get addErrorCertificate => 'شهادة هذا العنوان غير صالحة، لذلك لا يتصل التطبيق.';

  @override
  String get addErrorEmpty => 'اكتب العنوان أولًا.';

  @override
  String get addErrorHttp => 'يتصل التطبيق عبر https فقط.';

  @override
  String get addErrorInvalid => 'هذا ليس عنوانًا. اكتبه مثل pbx.example.com.';

  @override
  String get addErrorNetwork => 'تعذّر الوصول إلى العنوان. تحقّق منه ومن الاتصال.';

  @override
  String get addErrorNotNeopbx => 'لا يجيب أي NeoPBX على هذا العنوان.';

  @override
  String get addErrorServerTooOld => 'نظام الهاتف هذا قديم جدًا للتطبيق. اطلب من المسؤول تحديثه.';

  @override
  String get addText => 'اكتب عنوان نظام الهاتف الخاص بك. يمكن لمسؤولك أن يخبرك به.';

  @override
  String get answer => 'رد';

  @override
  String get askFirst => 'اسأل أولًا';

  @override
  String get audio => 'الصوت';

  @override
  String get backToCall => 'العودة إلى المكالمة';

  @override
  String get barSettings => 'الإعدادات';

  @override
  String barSystem(String name) {
    return 'نظام الهاتف: $name. تبديل';
  }

  @override
  String get call => 'اتصال';

  @override
  String get callActionNotSent => 'لم يتم ذلك. لا يمكن الوصول إلى الخادم.';

  @override
  String callAddBusy(String name) {
    return '$name مشغول';
  }

  @override
  String callAddDeclined(String name) {
    return 'رفض $name';
  }

  @override
  String callAddNoAnswer(String name) {
    return 'لم يرد $name';
  }

  @override
  String get callAddNow => 'إضافة إلى المكالمة';

  @override
  String get callAddPerson => 'إضافة شخص';

  @override
  String callAddRinging(String name) {
    return 'يرن لدى $name…';
  }

  @override
  String get callAddTitle => 'إضافة شخص إلى المكالمة';

  @override
  String callAddUnavailable(String name) {
    return 'تعذر الوصول إلى $name';
  }

  @override
  String callAnd(String first, String second) {
    return '$first و$second';
  }

  @override
  String get callControls => 'عناصر التحكم في المكالمة';

  @override
  String callDoorCamera(String name) {
    return 'كاميرا $name';
  }

  @override
  String get callDoorNotOpened => 'تعذّر فتح الباب. حاول مرة أخرى.';

  @override
  String get callDoorOpen => 'افتح الباب';

  @override
  String get callDoorOpened => 'فُتح الباب';

  @override
  String callElsewhereOnDevice(String device) {
    return 'في مكالمة على $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'تعذّر تولّي المكالمة. تبقى على $device.';
  }

  @override
  String get callElsewhereTakeHere => 'استلامها هنا';

  @override
  String get callElsewhereTaking => 'جارٍ تولّي المكالمة…';

  @override
  String get callEmergencyMayNotBeOut =>
      'ربما لم تُجرَ مكالمة الطوارئ. استخدم هاتفًا آخر إن أمكنك. ما زالت المحاولة جارية.';

  @override
  String get callEmergencyNotPlaced => 'لم تخرج مكالمة الطوارئ. استخدم هاتفًا آخر.';

  @override
  String get callEmergencyOpen => 'فتح تطبيق الاتصال';

  @override
  String get callEmergencyText => 'تُجرى مكالمات الطوارئ عبر تطبيق الاتصال في الهاتف وليس عبر NeoPBX.';

  @override
  String get callEmergencyThroughPbx => 'لا يوجد في هذا الجهاز تطبيق اتصال، لذلك تمر مكالمة الطوارئ عبر NeoPBX.';

  @override
  String get callEmergencyTitle => 'مكالمة طوارئ';

  @override
  String get callEmergencyUsePhone => 'لم تخرج مكالمة الطوارئ بعد. استخدم هاتفًا آخر إن أمكنك.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'في انتظار الاتصال، بقي $seconds ث';
  }

  @override
  String get callEndAnsweredElsewhere => 'تم الرد على جهاز آخر.';

  @override
  String get callEndBusy => 'كان الخط مشغولًا.';

  @override
  String get callEndDeclined => 'رُفضت المكالمة.';

  @override
  String get callEndFailed => 'فشلت المكالمة.';

  @override
  String get callEndLocal => 'أنهيت المكالمة.';

  @override
  String get callEndMicrophone => 'تحتاج المكالمة إلى ميكروفون.';

  @override
  String get callEndMoved => 'نُقلت إلى جهاز آخر';

  @override
  String get callEndNetwork => 'انقطع الاتصال.';

  @override
  String get callEndNoAnswer => 'لم يرد أحد.';

  @override
  String get callEndNotFound => 'هذا الرقم غير موجود.';

  @override
  String get callEndRemote => 'أغلق الطرف الآخر الخط.';

  @override
  String get callEndTransferred => 'حُوّلت المكالمة.';

  @override
  String get callEndUnavailable => 'تعذّر الوصول إلى أي أحد.';

  @override
  String get callErrorDeviceLimit =>
      'أنت تستخدم بالفعل أقصى عدد مسموح من الأجهزة. أزِل جهازًا من «أجهزتك» في الإعدادات.';

  @override
  String get callErrorNetwork => 'لا يمكن الوصول إلى الخادم.';

  @override
  String get callErrorNoExtension => 'لا يملك حسابك رقمًا داخليًا بعد. اطلب واحدًا من المسؤول.';

  @override
  String get callErrorRegistrationRefused => 'رفض نظام الهاتف تسجيل الدخول.';

  @override
  String get callErrorSignedOut => 'تم تسجيل خروجك. سجّل الدخول مرة أخرى لاستقبال المكالمات.';

  @override
  String callFaxIn(String box) {
    return 'فاكس وارد، $box';
  }

  @override
  String callFaxOut(String box) {
    return 'فاكس صادر، $box';
  }

  @override
  String callFaxPage(String page) {
    return 'الصفحة $page';
  }

  @override
  String get callFaxTaken => 'يذهب الفاكس إلى صندوق الفاكس الخاص بك.';

  @override
  String get callFindColleague => 'البحث عن زميل';

  @override
  String get callHandOver => 'تسليم';

  @override
  String callHandOverTo(String name, String target) {
    return 'تسليم $name إلى $target';
  }

  @override
  String get callHangUp => 'إنهاء المكالمة';

  @override
  String get callHangupDropped => 'تم إنهاء المكالمة هنا، لكن الإنهاء لم يصل إلى الخادم: قد يظل الطرف الآخر متصلاً.';

  @override
  String get callHangupNotSent =>
      'تم إنهاء المكالمة هنا، لكن الطرف الآخر قد يظل متصلاً. سيُرسل إنهاء المكالمة فور عودة الخادم.';

  @override
  String get callHangupSent => 'وصل إنهاء المكالمة إلى الخادم.';

  @override
  String get callHereNow => 'هذه المكالمة هنا الآن';

  @override
  String get callHoldAnswer => 'وضع في الانتظار والرد';

  @override
  String callIncomingFrom(String name) {
    return 'مكالمة واردة من $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'وارد على $line';
  }

  @override
  String get callJoin => 'دمج';

  @override
  String get callKeyOffOnHold => 'يعمل بعد استئناف المكالمة';

  @override
  String get callKeyOffReconnecting => 'يعمل مجددًا عند عودة المكالمة';

  @override
  String get callKeyOffTwoCalls => 'يعمل مع مكالمة واحدة: ادمج المكالمة الأخرى أو أنهها أولًا';

  @override
  String get callKeyOffUntilAnswered => 'يعمل بعد الرد على المكالمة';

  @override
  String get callKeyUnconfirmed => 'ربما لم يصل ما أدخلته بلوحة الأرقام.';

  @override
  String callMicChanged(String name) {
    return 'تم تغيير الميكروفون إلى $name';
  }

  @override
  String get callMicChangedUnnamed => 'تم تغيير الميكروفون إلى الميكروفون الافتراضي للكمبيوتر';

  @override
  String get callMicMissing => 'الميكروفون مغلق: لا يسمعك الطرف الآخر.';

  @override
  String get callMicOpen => 'فتح إعدادات الهاتف';

  @override
  String get callMicText =>
      'يحتاج NeoPBX إلى الميكروفون لإجراء المكالمات وتلقيها. فعّل الميكروفون لـ NeoPBX في إعدادات الهاتف، ثم عُد.';

  @override
  String get callMicTitle => 'السماح بالميكروفون';

  @override
  String get callMicTurnOn => 'تشغيل الميكروفون';

  @override
  String get callMove => 'نقل هذه المكالمة';

  @override
  String get callMoveBack => 'إعادتها إلى هذا الهاتف';

  @override
  String get callMoveCall => 'نقل المكالمة';

  @override
  String callMoveDone(String device) {
    return 'انتقلت المكالمة إلى $device.';
  }

  @override
  String get callMoveFailed => 'تعذّر نقل المكالمة. تبقى هنا.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device مشغول. تبقى المكالمة هنا.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return 'رفض $device. تبقى المكالمة هنا.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return 'لم يرد $device. تبقى المكالمة هنا.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'لم يضغط أحد 1 على $device. تبقى المكالمة هنا.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return 'لا يمكن الوصول إلى $device. تبقى المكالمة هنا.';
  }

  @override
  String get callMoveMobile => 'جوالي';

  @override
  String get callMoveNone => 'لا يوجد أي من أجهزتك الأخرى متصلًا.';

  @override
  String callMoveRinging(String device) {
    return 'يرن على $device…';
  }

  @override
  String get callNoise => 'كتم الضوضاء';

  @override
  String callNowOn(String device) {
    return 'الآن على $device';
  }

  @override
  String callOnHold(String time) {
    return 'في الانتظار $time';
  }

  @override
  String get callPermAllow => 'سماح';

  @override
  String get callPermBluetoothReason => 'يحتاج NeoPBX إلى البلوتوث لتوجيه المكالمات إلى سماعتك.';

  @override
  String get callPermMicReason => 'يحتاج NeoPBX إلى الميكروفون حتى يسمعك الطرف الآخر.';

  @override
  String get callPermNotificationsReason =>
      'يحتاج NeoPBX إلى الإشعارات لعرض المكالمات الواردة عندما تكون الشاشة مقفلة.';

  @override
  String get callQualityFair => 'اتصال مقبول';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'اتصال ضعيف';

  @override
  String get callQualityReasonJitter => 'تأخير غير منتظم (تذبذب)';

  @override
  String get callQualityReasonLatency => 'تأخير طويل';

  @override
  String get callQualityReasonNoAudio => 'لا يصل أي صوت';

  @override
  String get callQualityReasonPacketLoss => 'فقدان كبير في الحزم';

  @override
  String callReconnecting(String seconds) {
    return 'جارٍ إعادة الاتصال، $seconds ث';
  }

  @override
  String get callReply => 'الرد برسالة';

  @override
  String get callReplyBusy => 'أنا في مكالمة أخرى. يُرجى ترك رسالة.';

  @override
  String get callReplyChat => 'هل يمكنك أن ترسل لي رسالة دردشة؟';

  @override
  String get callReplyLater => 'سأتصل بك خلال بضع دقائق.';

  @override
  String get callReplyOwn => 'أو اكتب ردك';

  @override
  String get callReplySend => 'إرسال ورفض';

  @override
  String callReplyTitle(String name) {
    return 'الرد على $name';
  }

  @override
  String get callResume => 'استئناف';

  @override
  String get callRouteCar => 'صوت السيارة';

  @override
  String get callRouteWired => 'سماعة سلكية';

  @override
  String get callSecondCall => 'مكالمة ثانية';

  @override
  String get callSendNow => 'تحويل الآن';

  @override
  String get callSendVoicemail => 'إرسال إلى البريد الصوتي';

  @override
  String get callStateConnecting => 'جارٍ الاتصال';

  @override
  String get callStateDialing => 'جارٍ الاتصال بالرقم';

  @override
  String get callStateRemoteHeld => 'وضعه الطرف الآخر قيد الانتظار';

  @override
  String get callStateRingingOut => 'يرن';

  @override
  String get callSwap => 'تبديل';

  @override
  String get callSystemInCall => 'في مكالمة';

  @override
  String get callSystemIncoming => 'مكالمة واردة';

  @override
  String get callSystemIncomingVideo => 'مكالمة فيديو واردة';

  @override
  String get callSystemMuted => 'مكتوم';

  @override
  String get callSystemOnHold => 'قيد الانتظار';

  @override
  String get callSystemOnHoldMuted => 'قيد الانتظار، مكتوم';

  @override
  String get callTakeFax => 'الاستلام كفاكس';

  @override
  String get callTonesSent => 'النغمات المرسلة';

  @override
  String get callTransfer => 'تحويل';

  @override
  String callTransferDone(String name, String target) {
    return '$name مع $target الآن';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'جارٍ تحويل $name إلى $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'تحويل $name';
  }

  @override
  String get callVideo => 'فيديو';

  @override
  String get callWeak => 'اتصال ضعيف';

  @override
  String get callWeakDelay => 'اتصال ضعيف: يصل صوتك متأخرًا';

  @override
  String get callWeakNote => 'اتصال ضعيف: شبكتك تفقد الصوت';

  @override
  String callWith(String name) {
    return 'مكالمة مع $name';
  }

  @override
  String get cancel => 'يلغي';

  @override
  String get carAddPerson => 'إضافة شخص';

  @override
  String get carAddTo => 'إضافة إلى المكالمة';

  @override
  String get carAnswer => 'رد';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'متاح';

  @override
  String get carAway => 'بعيد';

  @override
  String get carCall => 'اتصال';

  @override
  String get carCallBack => 'معاودة الاتصال';

  @override
  String carCalledLine(String line) {
    return 'اتصل بـ $line';
  }

  @override
  String get carCalling => 'جارٍ الاتصال';

  @override
  String get carContacts => 'جهات الاتصال';

  @override
  String get carDecline => 'رفض';

  @override
  String get carDelete => 'حذف';

  @override
  String get carDiscordChannels => 'قنوات Discord';

  @override
  String get carDoNotDisturb => 'عدم الإزعاج';

  @override
  String get carEmptyRoom => 'لا أحد في الغرفة';

  @override
  String get carFavourites => 'المفضلة';

  @override
  String get carHangUp => 'إنهاء المكالمة';

  @override
  String carHeldCall(String name) {
    return '$name، قيد الانتظار';
  }

  @override
  String get carHold => 'وضع في الانتظار';

  @override
  String get carInUse => 'قيد الاستخدام';

  @override
  String get carIncoming => 'واردة';

  @override
  String get carIncomingCall => 'مكالمة واردة';

  @override
  String get carLockedText => 'افتح قفل NeoPBX عندما تكون متوقفًا.';

  @override
  String get carLockedTitle => 'NeoPBX مقفل';

  @override
  String get carLoggedIn => 'مسجل الدخول';

  @override
  String get carLoggedOut => 'مسجل الخروج';

  @override
  String get carMarkHeard => 'وضع علامة كمسموع';

  @override
  String get carMarkNew => 'وضع علامة كجديد';

  @override
  String get carMeetingLocked => 'مقفل';

  @override
  String get carMeetings => 'الاجتماعات والغرف';

  @override
  String get carMicrophoneText => 'لا يمكن لـ NeoPBX استخدام الميكروفون. اسمح بذلك في الإعدادات عندما تكون متوقفًا.';

  @override
  String get carMissed => 'فائتة';

  @override
  String get carMore => 'المزيد';

  @override
  String get carMute => 'كتم الصوت';

  @override
  String get carMuted => 'مكتوم';

  @override
  String get carNeedsPin => 'يتطلب رمز PIN';

  @override
  String get carNewMessage => 'جديد';

  @override
  String get carNoCalls => 'لا توجد مكالمات بعد';

  @override
  String get carNoColleagues => 'لا يوجد زملاء';

  @override
  String get carNoContacts => 'لا توجد جهات اتصال';

  @override
  String get carNoFavourites => 'لا توجد مفضلة بعد';

  @override
  String get carNoMeetings => 'لا توجد اجتماعات اليوم';

  @override
  String get carNoNumber => 'لا يوجد رقم';

  @override
  String get carNoPhoneOnline => 'لا يوجد هاتف متصل';

  @override
  String get carNoQueues => 'أنت لست في أي قائمة انتظار';

  @override
  String get carNoVoicemail => 'لا يوجد بريد صوتي';

  @override
  String get carNotByPhone => 'ليس عبر الهاتف';

  @override
  String get carOffline => 'غير متصل';

  @override
  String get carOfflineText => 'لا توجد شبكة. يعيد NeoPBX الاتصال تلقائيًا.';

  @override
  String get carOnCall => 'في مكالمة';

  @override
  String get carOnHold => 'قيد الانتظار';

  @override
  String get carOtherCalls => 'مكالمات أخرى';

  @override
  String get carOutgoing => 'صادرة';

  @override
  String carPeopleInRoom(String count) {
    return '$count في الغرفة';
  }

  @override
  String get carPhoneSystem => 'نظام الهاتف';

  @override
  String get carPlay => 'تشغيل';

  @override
  String get carQueues => 'قوائم الانتظار';

  @override
  String get carRecent => 'الأخيرة';

  @override
  String get carReconnecting => 'جارٍ إعادة الاتصال';

  @override
  String get carResume => 'استئناف';

  @override
  String get carRinging => 'يرن';

  @override
  String get carRooms => 'غرف المؤتمرات';

  @override
  String get carRunningNow => 'جارٍ الآن';

  @override
  String get carSignedOutText => 'سجّل الدخول إلى NeoPBX عندما تكون متوقفًا.';

  @override
  String get carSignedOutTitle => 'لم يتم تسجيل الدخول';

  @override
  String carStartsAt(String time) {
    return 'يبدأ الساعة $time';
  }

  @override
  String get carStatus => 'الحالة';

  @override
  String get carStop => 'إيقاف';

  @override
  String get carSwap => 'تبديل';

  @override
  String get carTalking => 'في مكالمة';

  @override
  String get carTeam => 'الفريق';

  @override
  String get carToday => 'اليوم';

  @override
  String get carTransfer => 'تحويل';

  @override
  String get carTransferTo => 'تحويل إلى';

  @override
  String get carUnmute => 'إلغاء الكتم';

  @override
  String get carUnreachableText => 'نظام الهاتف لا يستجيب. يحاول NeoPBX مرة أخرى تلقائيًا.';

  @override
  String get carVoicemail => 'البريد الصوتي';

  @override
  String carWaiting(String count) {
    return '$count في الانتظار';
  }

  @override
  String get carYourRoom => 'غرفتك';

  @override
  String get chatActionFailed => 'تعذّر تنفيذ الإجراء. حاول مرة أخرى.';

  @override
  String get chatAddMember => 'إضافة';

  @override
  String get chatAddPeople => 'إضافة أشخاص';

  @override
  String get chatAttach => 'إرفاق ملفات';

  @override
  String get chatAttachedFiles => 'الملفات المرفقة';

  @override
  String get chatBackToList => 'العودة إلى المحادثات';

  @override
  String get chatCameraOff =>
      'الكاميرا متوقفة لتطبيق NeoPBX. شغّل الكاميرا لتطبيق NeoPBX في إعدادات الهاتف، ثم حاول مرة أخرى.';

  @override
  String get chatCameraUnavailable => 'لا تتوفر كاميرا على هذا الجهاز.';

  @override
  String get chatCancelEdit => 'إلغاء التعديل';

  @override
  String get chatCancelReply => 'إلغاء الرد';

  @override
  String get chatChooseFile => 'اختر ملفًا';

  @override
  String get chatChooseMembers => 'اختر الأعضاء';

  @override
  String get chatChoosePerson => 'اختر شخصًا';

  @override
  String get chatChoosePhoto => 'اختر صورة';

  @override
  String get chatClose => 'تحديد كمنجزة';

  @override
  String get chatCloseText => 'تُزال من القوائم المفتوحة. تبدأ أي رسالة جديدة من الشخص محادثة جديدة.';

  @override
  String chatCloseTitle(String title) {
    return 'تحديد $title كمنجزة؟';
  }

  @override
  String get chatClosedDone => 'تم تحديد المحادثة كمنجزة.';

  @override
  String get chatClosedNotice => 'تم إنجاز هذه المحادثة. أعد فتحها للرد.';

  @override
  String get chatContactOptedOut => 'لا يرغب في الرسائل (STOP)';

  @override
  String get chatConversationActions => 'إجراءات المحادثة';

  @override
  String get chatConversations => 'المحادثات';

  @override
  String get chatCopied => 'تم النسخ إلى الحافظة';

  @override
  String get chatCopy => 'نسخ';

  @override
  String get chatDayToday => 'اليوم';

  @override
  String get chatDayYesterday => 'أمس';

  @override
  String get chatDecline => 'رفض';

  @override
  String get chatDelete => 'حذف';

  @override
  String get chatDeleteMessage => 'حذف الرسالة';

  @override
  String get chatDeleteMessageText => 'يرى الجميع في المحادثة أن رسالة حُذفت. يُحذف نصها وملفاتها.';

  @override
  String get chatDeleteMessageTitle => 'حذف هذه الرسالة؟';

  @override
  String get chatDeleteText => 'تُحذف جميع رسائل وملفات المحادثة لدى الجميع.';

  @override
  String chatDeleteTitle(String title) {
    return 'حذف $title؟';
  }

  @override
  String get chatDeliveryDelivered => 'تم التسليم';

  @override
  String get chatDeliveryFailed => 'لم تُسلَّم';

  @override
  String get chatDeliveryQueued => 'بانتظار الإرسال';

  @override
  String get chatDeliverySent => 'أُرسلت';

  @override
  String get chatDepartment => 'القسم';

  @override
  String get chatDepartmentConversation => 'الجميع في القسم';

  @override
  String chatDraftPrefix(String text) {
    return 'مسودة: $text';
  }

  @override
  String get chatEdit => 'تعديل';

  @override
  String get chatEdited => 'معدلة';

  @override
  String get chatEditing => 'جارٍ تعديل رسالتك';

  @override
  String get chatEmptyText => 'تظهر هنا الدردشات مع زملائك والرسائل من الخارج.';

  @override
  String get chatEmptyTitle => 'لا محادثات بعد';

  @override
  String get chatExtension => 'التحويلة';

  @override
  String get chatFileOpenFailed => 'تعذر فتح الملف.';

  @override
  String chatFileTooLarge(String max) {
    return 'الملف أكبر من $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'نوع الملف هذا غير مسموح به.';

  @override
  String chatFilesCount(String count) {
    return 'الملفات: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'بحد أقصى $max ملفات لكل رسالة.';
  }

  @override
  String get chatForbidden => 'ليس لديك صلاحية لهذا الإجراء.';

  @override
  String get chatGroupTitle => 'اسم المجموعة';

  @override
  String get chatLeave => 'مغادرة';

  @override
  String get chatLeaveText => 'لن ترى المجموعة ورسائلها بعد الآن.';

  @override
  String chatLeaveTitle(String title) {
    return 'مغادرة $title؟';
  }

  @override
  String get chatLinkOpenFailed => 'تعذر فتح الرابط.';

  @override
  String get chatLoadFailed => 'تعذّر تحميل الدردشة.';

  @override
  String get chatLoadOlder => 'تحميل الرسائل الأقدم';

  @override
  String get chatLoadingConversations => 'جارٍ تحميل المحادثات.';

  @override
  String get chatLoadingMembers => 'جارٍ تحميل الأعضاء.';

  @override
  String get chatLoadingMessages => 'جارٍ تحميل الرسائل.';

  @override
  String get chatLoadingPeople => 'جارٍ تحميل الأشخاص.';

  @override
  String chatLost(String title) {
    return 'لم تعد ترى المحادثة $title.';
  }

  @override
  String get chatMakeAdmin => 'جعله مشرفًا';

  @override
  String get chatMakeMember => 'جعله عضوًا';

  @override
  String get chatMakeOwner => 'تسليم المجموعة';

  @override
  String chatMemberActions(String name) {
    return 'إجراءات $name';
  }

  @override
  String get chatMembers => 'الأعضاء';

  @override
  String chatMembersCount(String count) {
    return 'الأعضاء: $count';
  }

  @override
  String get chatMembersFailed => 'تعذّر تحميل الأعضاء.';

  @override
  String chatMembersTitle(String title) {
    return 'أعضاء $title';
  }

  @override
  String get chatMessageActions => 'إجراءات الرسالة';

  @override
  String get chatMessageDeleted => 'تم حذف هذه الرسالة.';

  @override
  String chatMessageTo(String title) {
    return 'رسالة إلى $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'الرسائل مع $title';
  }

  @override
  String get chatMessagesMatching => 'الرسائل';

  @override
  String get chatMute => 'كتم';

  @override
  String get chatMuted => 'مكتومة. ستتلقى إشعارًا فقط عند ذكرك في رسالة.';

  @override
  String get chatNew => 'محادثة جديدة';

  @override
  String get chatNewDirect => 'شخص واحد';

  @override
  String get chatNewGroup => 'مجموعة';

  @override
  String get chatNewKind => 'محادثة مع';

  @override
  String get chatNewMessage => 'رسالة جديدة';

  @override
  String chatNewMessageFrom(String name) {
    return 'رسالة جديدة من $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'محادثة جديدة';

  @override
  String get chatNoConversation => 'لا توجد محادثة مفتوحة';

  @override
  String get chatNoConversationsFiltered => 'لا توجد محادثة مطابقة.';

  @override
  String get chatNoMembers => 'لا يوجد أعضاء.';

  @override
  String get chatNoMessages => 'لا توجد رسائل بعد. اكتب أول رسالة.';

  @override
  String get chatNoPeople => 'لا يوجد أحد يمكنك الدردشة معه بعد.';

  @override
  String get chatNoPeopleFound => 'لا يوجد شخص مطابق.';

  @override
  String get chatNoPermission => 'ليست لديك صلاحية للقيام بذلك. اطلب ذلك من مسؤول.';

  @override
  String get chatNoSmsNumbers => 'لا يستقبل أي رقم من أرقامك رسائل SMS بعد.';

  @override
  String get chatNotificationChannel => 'رسائل الدردشة';

  @override
  String get chatNotificationMarkRead => 'وضع علامة مقروء';

  @override
  String get chatNotificationReply => 'رد';

  @override
  String get chatNotificationReplyHint => 'اكتب ردًا';

  @override
  String get chatNumbersFailed => 'تعذّر تحميل أرقام SMS.';

  @override
  String chatOfferedTo(String name) {
    return 'معروضة على $name';
  }

  @override
  String get chatOfferedToYou => 'معروضة عليك';

  @override
  String get chatOffline => 'غير متصل';

  @override
  String get chatOfflineQueued => 'في انتظار الاتصال';

  @override
  String get chatOnline => 'متصل';

  @override
  String get chatOpen => 'فتح';

  @override
  String get chatOpenFile => 'فتح الملف';

  @override
  String get chatPeopleFailed => 'تعذّر تحميل الأشخاص.';

  @override
  String chatPersonInfo(String name) {
    return 'تفاصيل $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'تعذرت إزالة بيانات الموقع من هذه الصورة. احفظها بصيغة JPEG أو PNG، أو استخدم $chooseFile.';
  }

  @override
  String get chatPick => 'اختر محادثة من القائمة.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'ردود سريعة';

  @override
  String get chatReadOnlyNotice => 'تولَّ المحادثة للرد.';

  @override
  String chatRemoveFile(String name) {
    return 'إزالة $name';
  }

  @override
  String get chatRemoveMember => 'إزالة';

  @override
  String get chatRemoveMemberText => 'لن يرى المجموعة ورسائلها بعد الآن.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'إزالة $name؟';
  }

  @override
  String get chatRename => 'إعادة التسمية';

  @override
  String get chatRenameTitle => 'إعادة تسمية المجموعة';

  @override
  String get chatReopen => 'إعادة الفتح';

  @override
  String get chatReply => 'رد';

  @override
  String chatReplyingTo(String name) {
    return 'الرد على $name';
  }

  @override
  String get chatRetry => 'حاول مجددًا';

  @override
  String get chatRoleAdmin => 'مشرف';

  @override
  String get chatRoleMember => 'عضو';

  @override
  String get chatRoleOwner => 'مالك';

  @override
  String get chatSaveEdit => 'حفظ';

  @override
  String get chatSaveFile => 'حفظ الملف';

  @override
  String get chatSearchConversations => 'البحث في المحادثات';

  @override
  String get chatSearchPeople => 'بحث عن أشخاص';

  @override
  String get chatSeen => 'تمت المشاهدة';

  @override
  String get chatSend => 'إرسال';

  @override
  String get chatSendFailed => 'تعذّر إرسال الرسالة.';

  @override
  String get chatSending => 'جارٍ الإرسال';

  @override
  String get chatShowAll => 'الكل';

  @override
  String get chatShowClosed => 'المغلقة';

  @override
  String get chatShowExternal => 'العملاء';

  @override
  String get chatShowLabel => 'عرض';

  @override
  String get chatShowMine => 'محادثاتي';

  @override
  String get chatShowTeam => 'الفريق';

  @override
  String get chatShowWaiting => 'في الانتظار';

  @override
  String get chatSignedOut => 'سجّل الدخول مجددًا لقراءة الرسائل وإرسالها.';

  @override
  String get chatSmsFirstMessage => 'الرسالة الأولى';

  @override
  String get chatSmsFrom => 'الإرسال من';

  @override
  String get chatSmsTo => 'إلى الرقم';

  @override
  String get chatSmsToHint => 'كما تطلب الرقم، مثل 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS إلى $number';
  }

  @override
  String get chatSomeone => 'شخص ما';

  @override
  String get chatStart => 'بدء';

  @override
  String get chatStartFailed => 'تعذّر بدء المحادثة.';

  @override
  String get chatStateActive => 'تم التولي';

  @override
  String get chatStateClosed => 'مغلقة';

  @override
  String get chatStateWaiting => 'في الانتظار';

  @override
  String chatSystemClosed(String name) {
    return 'حدّد $name المحادثة كمنجزة.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'أُغلقت بعد $days يومًا دون رسائل.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return 'يرغب $name في الرسائل مجددًا.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return 'طلب $name عدم إرسال مزيد من الرسائل.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return 'أنشأ $name المجموعة $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return 'أعاد $name تسمية المجموعة إلى $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return 'أضاف $name العضو $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return 'غادر $name المجموعة.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return 'أزال $name العضو $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return 'جعل $name العضو $member مشرفًا.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return 'جعل $name العضو $member عضوًا.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return 'سلّم $name المجموعة إلى $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return 'أعاد $name فتح المحادثة.';
  }

  @override
  String chatSystemTaken(String name) {
    return 'تولّى $name المحادثة.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return 'أعاد $name المحادثة إلى $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return 'سلّم $name المحادثة إلى $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'أنهى أحد الموظفين دردشة الزائر.';

  @override
  String get chatSystemVisitorLeft => 'غادر الزائر الدردشة.';

  @override
  String get chatSystemVisitorMissed => 'لم يرد أحد في الوقت المناسب. طُلب من الزائر ترك رسالة.';

  @override
  String get chatSystemVisitorOfflineMessage => 'ترك الزائر رسالة عندما لم يكن أحد متاحًا.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'تولي';

  @override
  String get chatTakePhoto => 'التقاط صورة';

  @override
  String chatTakenBy(String name) {
    return 'مع $name';
  }

  @override
  String get chatTeamArchived => 'مؤرشفة في وجهة نسخ احتياطي';

  @override
  String chatTooLong(String max) {
    return 'الرسالة أطول من $max حرف.';
  }

  @override
  String get chatTranscriptHint => 'اتركه فارغًا لعدم إرسال بريد.';

  @override
  String get chatTranscriptTo => 'إرسال نسخة المحادثة بالبريد إلى';

  @override
  String get chatTransfer => 'تسليم';

  @override
  String chatTransferBack(String name) {
    return 'العودة إلى $name، حيث يتولاها أول من يرد';
  }

  @override
  String get chatTransferFailed => 'تعذّر تسليم المحادثة.';

  @override
  String chatTransferTitle(String title) {
    return 'تسليم $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'يكتب الآن: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name يكتب.';
  }

  @override
  String get chatUnmute => 'إلغاء الكتم';

  @override
  String get chatUploadFailed => 'تعذّر رفع الملف.';

  @override
  String chatUploading(String percent) {
    return 'جارٍ الرفع، $percent%';
  }

  @override
  String get chatWriteMessage => 'اكتب رسالة';

  @override
  String get chatYou => 'أنت';

  @override
  String chatYouNamed(String name) {
    return '$name (أنت)';
  }

  @override
  String get close => 'يغلق';

  @override
  String get commonBack => 'رجوع';

  @override
  String get commonContinue => 'متابعة';

  @override
  String get commonCopied => 'تم النسخ إلى الحافظة';

  @override
  String get commonDone => 'تم';

  @override
  String get commonLoading => 'تحميل...';

  @override
  String get commonNobodyMatches => 'لا أحد يطابق.';

  @override
  String get commonNone => 'لا يوجد';

  @override
  String get commonOff => 'معطّل';

  @override
  String get commonOn => 'مفعّل';

  @override
  String get commonReadOnlyPage => 'يمكنك عرض هذه الصفحة دون تغييرها.';

  @override
  String get commonRefresh => 'تحديث';

  @override
  String get commonRetry => 'حاول مرة أخرى';

  @override
  String get commonToday => 'اليوم';

  @override
  String get commonYesterday => 'أمس';

  @override
  String get contactKindFax => 'فاكس';

  @override
  String get contactKindHome => 'المنزل';

  @override
  String get contactKindMobile => 'الجوال';

  @override
  String get contactKindOther => 'آخر';

  @override
  String get contactKindWork => 'العمل';

  @override
  String get contactsCompany => 'الشركة';

  @override
  String get contactsEmail => 'البريد الإلكتروني';

  @override
  String get contactsEmptyText => 'تظهر هنا جهات الاتصال من دليل نظام الهاتف.';

  @override
  String get contactsEmptyTitle => 'لا توجد جهات اتصال بعد';

  @override
  String get contactsLoadFailed => 'تعذر تحميل دليل الهاتف.';

  @override
  String contactsMoreThanShown(String count) {
    return 'تُعرض أول $count. ابحث للعثور على البقية.';
  }

  @override
  String get contactsNoMatch => 'لا شيء يطابق البحث.';

  @override
  String get contactsNotFound => 'جهة الاتصال غير موجودة';

  @override
  String get contactsOnPhone => 'على هذا الهاتف';

  @override
  String get contactsPermissionAllow => 'السماح بجهات الاتصال';

  @override
  String get contactsPermissionDeniedText =>
      'الوصول إلى جهات الاتصال متوقف في إعدادات الهاتف. تبقى جهات الاتصال على هذا الجهاز ولا تُرفع أبداً.';

  @override
  String get contactsPermissionText => 'يقرأ NeoPBX جهات اتصال هاتفك على هذا الجهاز فقط ولا يرفعها أبداً.';

  @override
  String get contactsPermissionTitle => 'جهات الاتصال على هذا الهاتف';

  @override
  String get contactsPersonal => 'شخصي';

  @override
  String get contactsPhoneEmptyText => 'تظهر هنا جهات الاتصال التي لها رقم هاتف في دفتر عناوين هاتفك.';

  @override
  String get contactsPhoneEmptyTitle => 'لا توجد جهات اتصال على هذا الهاتف';

  @override
  String get contactsPhonebook => 'دليل الهاتف';

  @override
  String get contactsSearch => 'البحث في جهات الاتصال';

  @override
  String get contactsSourceCompany => 'دليل الشركة';

  @override
  String get contactsSourcePersonal => 'الدليل الشخصي';

  @override
  String get dayFriday => 'الجمعة';

  @override
  String get dayMonday => 'الاثنين';

  @override
  String get daySaturday => 'السبت';

  @override
  String get daySunday => 'الأحد';

  @override
  String get dayThursday => 'الخميس';

  @override
  String get dayTuesday => 'الثلاثاء';

  @override
  String get dayWednesday => 'الأربعاء';

  @override
  String get decline => 'رفض';

  @override
  String get deleteLabel => 'حذف';

  @override
  String get desktopAppLockHint =>
      'يقفل فتح التطبيق باستخدام Windows Hello أو Touch ID أو كلمة مرور الكمبيوتر. تظل المكالمات الواردة والإشعارات تظهر.';

  @override
  String get desktopAppLockUnavailable => 'اضبط Windows Hello أو Touch ID على هذا الكمبيوتر أولًا.';

  @override
  String get desktopCallPageAnswered => 'عندما أجيب';

  @override
  String desktopCallPageHint(String number) {
    return 'عنوان ويب يحتوي على $number في مكان رقم المتصل، مثل بحث في نظام العملاء لديك. اتركه فارغًا كي لا يُفتح شيء.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'اكتب عنوان ويب يبدأ بـ https:// ويحتوي على $number مرة واحدة.';
  }

  @override
  String get desktopCallPageRinging => 'عند الرنين';

  @override
  String get desktopCallPageTitle => 'صفحة للمكالمات الواردة';

  @override
  String get desktopClearSearch => 'مسح البحث';

  @override
  String get desktopCloseToTray => 'متابعة التشغيل بعد الإغلاق';

  @override
  String get desktopDock => 'إرساء';

  @override
  String get desktopDockMainScreen => 'الشاشة الرئيسية';

  @override
  String desktopDockScreen(String number) {
    return 'الشاشة $number';
  }

  @override
  String get desktopDockToEdge => 'الإرساء على حافة الشاشة';

  @override
  String get desktopDockWhere => 'أين يُرسى NeoPBX؟';

  @override
  String get desktopDockWhereText => 'تبدأ شاشات أخرى على جانبي هذه الشاشة. اختر شاشة وحافة.';

  @override
  String get desktopEnrolAccountNote =>
      'تأكد من أنك تثق بنظام الهاتف هذا قبل المتابعة. سيسجّل دخول هذا الكمبيوتر إلى الحساب الذي أنشأ الرمز.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'هذا الكمبيوتر مسجّل الدخول بالفعل بالحساب $account في نظام الهاتف هذا. المتابعة تستبدل تسجيل الدخول هذا.';
  }

  @override
  String get desktopFaxBackgroundOff => 'تنتظر المطبوعات في قائمة انتظار الطباعة حتى تفتح NeoPBX.';

  @override
  String get desktopFaxBackgroundSwitch => 'فتح NeoPBX عند طباعة شيء';

  @override
  String get desktopFaxNotSaved => 'تعذّر حفظ إعدادات الطابعة. أعد إعداد الطابعة.';

  @override
  String get desktopFaxPopupAdd => 'إضافة صفحات';

  @override
  String get desktopFaxPopupAnother => 'وصلت مطبوعة أخرى';

  @override
  String get desktopFaxPopupCancelled => 'أُلغيت الطباعة.';

  @override
  String get desktopFaxPopupMore => 'خيارات إضافية';

  @override
  String get desktopFaxPopupNotAllowed => 'لا يُسمح لهذا الحساب بإرسال الفاكسات. لم يُرسل شيء.';

  @override
  String get desktopFaxPopupPrintout => 'مطبوعة';

  @override
  String get desktopFaxPopupReceiving => 'جارٍ استلام المطبوعة';

  @override
  String get desktopFaxPopupWaitingServer => 'في انتظار نظام الهاتف.';

  @override
  String get desktopFaxPreviewReadyOff => 'تظهر المطبوعات بعد نحو ثانية.';

  @override
  String get desktopFaxPreviewReadySwitch => 'إبقاء معاينة الفاكس جاهزة';

  @override
  String get desktopFaxPrintoutsLostOne => 'فُقدت مطبوعة واحدة عند إغلاق NeoPBX. اطبعها مرة أخرى.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return 'فُقدت $count مطبوعات عند إغلاق NeoPBX. اطبعها مرة أخرى.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => 'مطبوعة واحدة تنتظر';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count مطبوعات تنتظر';
  }

  @override
  String get desktopFaxQuitBack => 'رجوع';

  @override
  String get desktopFaxQuitDiscard => 'إنهاء وتجاهل';

  @override
  String get desktopFaxQuitUnknown =>
      'قد تكون هناك مطبوعات قيد الانتظار. ارجع للتحقق من الطابعة أو اخرج وتجاهل المطبوعات.';

  @override
  String get desktopFaxQuitWaitingOne => 'مطبوعة واحدة تنتظر وسيتم تجاهلها.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count مطبوعات تنتظر وسيتم تجاهلها.';
  }

  @override
  String get desktopFaxRefusedForeign => 'أُزيلت طباعة من حساب آخر. يقبل NeoPBX Fax الطباعة من حسابك فقط.';

  @override
  String get desktopFaxRefusedFull => 'لم تُقبل المطبوعة: صفحات كثيرة جدًا تنتظر. أرسلها أو ألغها أولًا.';

  @override
  String get desktopFaxRemove => 'إزالة الطابعة';

  @override
  String get desktopFaxSettingsTitle => 'طابعة الفاكس';

  @override
  String get desktopFaxSetup => 'إعداد الطابعة';

  @override
  String get desktopFaxStateBackgroundElevated => 'للطباعة في الخلفية، أعد تشغيل NeoPBX دون صلاحيات المسؤول.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name جاهزة.';
  }

  @override
  String get desktopFaxStateBusy => 'جارٍ إعداد الطابعة';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'طابعة الفاكس قيد الاستخدام على $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return 'يعمل $name كما كان. يُعدّه المسؤول مرة أخرى لإكمال تحديث.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'توجد طابعة أخرى على هذا الكمبيوتر تحمل اسم طابعة الفاكس. يعيد أحد المسؤولين تسميتها أو يزيلها، ثم يُعد طابعة الفاكس.';

  @override
  String get desktopFaxStateNeedsAdmin => 'لا يحق لحسابك إضافة طابعات. يمكن للمسؤول السماح بذلك مرة واحدة.';

  @override
  String get desktopFaxStateNoSpooler => 'لا يوجد نظام طباعة على هذا الحاسوب. ثبّت CUPS لاستخدام طابعة الفاكس.';

  @override
  String get desktopFaxStatePolicyOff => 'أوقف المسؤول طابعة الفاكس.';

  @override
  String get desktopFaxStatePortTaken => 'يستخدم برنامج آخر منفذ طابعة الفاكس. أعد إعداد الطابعة لنقلها إلى منفذ متاح.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'لا يمكن لطابعة الفاكس استخدام المجلد الذي يحفظ فيه NeoPBX بياناته. تواصل مع المسؤول.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name جاهزة. تنتظر المطبوعات في قائمة انتظار الطباعة ما دام NeoPBX مغلقًا.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'يجب أن يعيد أحد المسؤولين إعداد طابعة الفاكس.';

  @override
  String get desktopFaxStateSignedOut => 'تظهر الطابعة بمجرد تسجيل دخولك إلى نظام هاتف يحق لك إرسال الفاكسات منه.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'لا يمكن لحسابك إزالة $name. اطلب من المسؤول إزالتها من إعدادات الطابعات على هذا الكمبيوتر.';
  }

  @override
  String get desktopFaxStorage => 'لا يمكن الوصول إلى مخزن مفاتيح طابعة الفاكس. افتح قفل المخزن وحاول مرة أخرى.';

  @override
  String get desktopFaxUnavailable => 'طابعة الفاكس غير متاحة. تحقق من طابعات الكمبيوتر وحاول مرة أخرى.';

  @override
  String get desktopFaxUnreadable => 'تعذرت قراءة المطبوعة. اطبعها مرة أخرى.';

  @override
  String get desktopIncomingTitle => 'مكالمة واردة';

  @override
  String get desktopKeepInTray => 'مواصلة العمل في شريط النظام عند إغلاق النافذة';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => 'مسافة';

  @override
  String get desktopLinkEmergency => 'هذا رقم طوارئ. تحقق منه قبل الاتصال.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'من رابط $scheme';
  }

  @override
  String get desktopLinkNoSystem => 'أضف نظام هاتف أولًا، ثم افتح الرابط مرة أخرى.';

  @override
  String get desktopLinkPrefill => 'وضع في لوحة الأرقام';

  @override
  String get desktopLinkTitle => 'الاتصال من رابط هاتف';

  @override
  String get desktopLogNotPrivate =>
      'لا يكتب NeoPBX سجلًا لأنه لا يستطيع جعل هذا المجلد خاصًا. احذف المجلد ثم أعد تشغيل NeoPBX.';

  @override
  String get desktopLogNotWritten =>
      'لا يكتب NeoPBX سجلًا لأنه لا يستطيع الكتابة في هذا المجلد. تحقق من المساحة الخالية على القرص ثم أعد تشغيل NeoPBX.';

  @override
  String get desktopMicText =>
      'يحتاج NeoPBX إلى الميكروفون لإجراء المكالمات واستقبالها. اسمح باستخدام الميكروفون لـ NeoPBX في إعدادات الكمبيوتر، ثم عُد.';

  @override
  String get desktopMoveBack => 'النقل مجددًا إلى هذا الكمبيوتر';

  @override
  String get desktopNameOnComputer => 'الاسم على هذا الكمبيوتر';

  @override
  String get desktopNotifyPermissionOff => 'الإشعارات متوقفة في إعدادات الكمبيوتر.';

  @override
  String get desktopOfflineTitle => 'لا يمكن الوصول إلى الخادم';

  @override
  String get desktopOpenLinks => 'افتح روابط الهاتف (tel: و callto: و sip:) باستخدام NeoPBX';

  @override
  String get desktopOpenLogFolder => 'فتح مجلد السجل';

  @override
  String get desktopOpenSystemSettings => 'فتح إعدادات النظام';

  @override
  String get desktopPaperFailed => 'تعذرت قراءة طابعات هذا الكمبيوتر.';

  @override
  String desktopPaperRefused(String printers) {
    return 'أزال أحد المسؤولين $printers. أوقف هذا الخيار ثم شغّله لعرضها من جديد.';
  }

  @override
  String get desktopPaperSwitch => 'طباعة الفاكسات المستلمة على طابعات هذا الكمبيوتر';

  @override
  String get desktopPasskeyNone => 'لم يُعثر على مفتاح مرور لنظام الهاتف هذا على هذا الكمبيوتر.';

  @override
  String get desktopPhoneLinks => 'فتح روابط الهاتف باستخدام NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'تعذّرت قراءة السياسة على هذا الكمبيوتر: $reason. تبقى طابعة الفاكس والبدء عند تسجيل الدخول متوقفين إلى أن تصبح قراءتها ممكنة.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'تعذّرت قراءة السياسة على هذا الكمبيوتر: $reason. تبقى الإعدادات التي حددتها آخر مرة سارية.';
  }

  @override
  String get desktopPolicyNote => 'حدّد المسؤول بعض هذه الإعدادات لهذا الكمبيوتر.';

  @override
  String get desktopPolicyReasonJson => 'الملف ليس JSON صالحًا';

  @override
  String get desktopPolicyReasonLink => 'الملف رابط';

  @override
  String get desktopPolicyReasonOther => 'تعذّر فحصه';

  @override
  String get desktopPolicyReasonOwner => 'مالكه ليس مسؤولًا';

  @override
  String get desktopPolicyReasonSize => 'الملف كبير جدًا';

  @override
  String get desktopPolicyReasonUnchecked => 'تعذّر فحص الملف على هذا الكمبيوتر';

  @override
  String get desktopPolicyReasonWritable => 'يمكن لحسابات أخرى تغيير الملف أو مجلده';

  @override
  String desktopPolicyRefused(String reason) {
    return 'عُثر على ملف سياسة لكنه غير مستخدم: $reason.';
  }

  @override
  String get desktopPolicySet => 'حدّده المسؤول';

  @override
  String desktopPopupOn(String line) {
    return 'على $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'لم يصل إنهاء مكالمة إلى الخادم بعد، لذا قد يظل الطرف الآخر متصلاً. إذا ظل NeoPBX يعمل، فسيرسل الإنهاء فور عودة الخادم.';

  @override
  String get desktopRecoveryText =>
      'يسجّل كل رمز دخولك مرة واحدة إذا لم يعد بإمكانك استخدام هذا الكمبيوتر. احتفظ بها في مكان آمن. لن تراها إلا الآن.';

  @override
  String get desktopRemoveFromComputer => 'إزالة من هذا الكمبيوتر';

  @override
  String get desktopRingDevice => 'الرنين على';

  @override
  String get desktopRingDeviceGone => 'غير متصل: يرن على مخرج الكمبيوتر';

  @override
  String get desktopRingNeedsMicrophone => 'ليرن على سماعة الرأس، يحتاج NeoPBX إلى إذن الميكروفون.';

  @override
  String get desktopRingToneSystem => 'افتراضي';

  @override
  String get desktopSameAsComputer => 'مثل الكمبيوتر';

  @override
  String get desktopSearchAccount => 'حساب خادم عنوان';

  @override
  String get desktopSearchBrowser => 'URL CRM موقع متصفح متصل';

  @override
  String get desktopSearchChat => 'دردشة معاينة خصوصية تنبيهات';

  @override
  String get desktopSearchClipboard => 'حافظة لصق رقم';

  @override
  String get desktopSearchDock => 'شاشة تثبيت موضع';

  @override
  String get desktopSearchLogout => 'خروج تسجيل الخروج قطع الاتصال';

  @override
  String get desktopSearchPrinter => 'طابعة طباعة فاكس قائمة انتظار';

  @override
  String get desktopSearchShortcut => 'اختصار لوحة المفاتيح مفاتيح';

  @override
  String get desktopSearchSound => 'رنين نغمة جرس سماعة مكبر مخرج جهاز صوت';

  @override
  String get desktopSearchStartup => 'بدء التشغيل تلقائي تسجيل الدخول';

  @override
  String get desktopSearchStatus => 'حضور توفر عدم الإزعاج';

  @override
  String get desktopSearchSupport => 'دعم مساعدة إصلاح مشاكل سجلات';

  @override
  String get desktopSearchTheme => 'سمة مظهر لون وضع ليلي';

  @override
  String get desktopSearchTray => 'شريط المهام خلفية إغلاق نافذة';

  @override
  String get desktopSessionsEndThisComputer =>
      'يؤدي هذا إلى تسجيل خروج هذا الكمبيوتر من نظام الهاتف هذا. يمكنك تسجيل الدخول مجددًا لاحقًا.';

  @override
  String get desktopSessionsThisComputer => 'هذا الكمبيوتر';

  @override
  String get desktopSettingsKeyboard => 'اختصارات لوحة المفاتيح';

  @override
  String get desktopSettingsNoMatch => 'لا يطابق أي إعداد البحث.';

  @override
  String get desktopSettingsSearch => 'ابحث في الإعدادات';

  @override
  String get desktopSettingsSound => 'الصوت';

  @override
  String get desktopSetupPasskey => 'استخدام مفتاح مرور على هذا الكمبيوتر';

  @override
  String get desktopShortcutCallSelection => 'اتصل بالرقم المحدد';

  @override
  String get desktopShortcutCopy => 'انسخ رقمًا في أي برنامج واضغط الاختصار.';

  @override
  String get desktopShortcutInvalid =>
      'هذا الاختصار لا يعمل. استخدم مفتاح تعديل مثل Ctrl أو Alt أو Shift مع مفتاح واحد، مثل Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'لا شيء';

  @override
  String get desktopShortcutPress => 'اضغط المفاتيح، أو مفتاح الحذف للإلغاء';

  @override
  String get desktopShortcutSelect => 'حدّد رقمًا في أي برنامج واضغط الاختصار.';

  @override
  String get desktopShortcutTaken => 'يستخدم برنامج آخر هذا الاختصار. اختر غيره.';

  @override
  String get desktopShortcutWayland => 'لا يسمح سطح المكتب هذا لأي تطبيق باختصارات أثناء وجود برنامج آخر في المقدمة.';

  @override
  String get desktopShortcutsTitle => 'لوحة المفاتيح';

  @override
  String get desktopSignOutComputer => 'تسجيل الخروج من هذا الكمبيوتر';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'لن تتلقى مكالمات من $name على هذا الكمبيوتر حتى تسجّل الدخول مجددًا.';
  }

  @override
  String get desktopSignOutSystem => 'تسجيل الخروج من نظام الهاتف هذا';

  @override
  String get desktopStartAtSignIn => 'شغّل NeoPBX عند تسجيل دخولك إلى هذا الحاسوب';

  @override
  String get desktopStartTitle => 'التشغيل وروابط الهاتف';

  @override
  String get desktopStartup => 'التشغيل عند تسجيل الدخول';

  @override
  String get desktopStripAskBeforeCall => 'اسأل قبل الاتصال من الشريط';

  @override
  String desktopStripCallPerson(String name) {
    return 'الاتصال بـ $name؟';
  }

  @override
  String get desktopStripEdge => 'حافة الشاشة';

  @override
  String get desktopStripEdgeLeft => 'يسار';

  @override
  String get desktopStripEdgeRight => 'يمين';

  @override
  String get desktopStripFold => 'طي';

  @override
  String get desktopStripMacCovers => 'لا يترك macOS حافة شاشة فارغة للتطبيقات، لذلك قد تقع نوافذ أخرى تحت NeoPBX.';

  @override
  String get desktopStripNoDock =>
      'لا يسمح سطح المكتب هذا للتطبيقات بالبقاء على حافة الشاشة، لذلك يفتح NeoPBX كنافذة عادية.';

  @override
  String get desktopStripOpen => 'فتح';

  @override
  String get desktopStripSearch => 'الاسم أو الرقم';

  @override
  String desktopTrayCall(String name) {
    return 'الاتصال بـ $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'الاتصال عبر $system';
  }

  @override
  String get desktopTrayInCall => 'في مكالمة';

  @override
  String get desktopTrayKeepRunning => 'مواصلة العمل';

  @override
  String get desktopTrayQuit => 'إنهاء';

  @override
  String get desktopTrayReady => 'جاهز للاتصال';

  @override
  String get desktopTrayRinging => 'هناك مكالمة ترن';

  @override
  String get desktopTraySettings => 'الإعدادات…';

  @override
  String get desktopTrayShow => 'إظهار NeoPBX';

  @override
  String get desktopUpdateBadSignature => 'لم يجتز أحد التحديثات الفحص: توقيعه ليس من NeoPBX. لم يُثبَّت أي شيء.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'صدر الإصدار $version. يثبّته المسؤول على هذا الكمبيوتر.';
  }

  @override
  String get desktopUpdateByItself => 'تثبيت التحديثات عندما لا يكون NeoPBX قيد الاستخدام';

  @override
  String get desktopUpdateCheckFailed => 'تعذر على NeoPBX البحث عن تحديثات. سيبحث مرة أخرى لاحقًا.';

  @override
  String desktopUpdateFailed(String version) {
    return 'تعذّر تثبيت الإصدار $version. يستمر NeoPBX في العمل كما هو.';
  }

  @override
  String get desktopUpdateFailedShort => 'فشل التحديث';

  @override
  String desktopUpdateInstall(String version) {
    return 'تثبيت الإصدار $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'انقطع تثبيت سابق لبرامج على هذا الكمبيوتر. يجب أن يشغّل مسؤول الأمر “sudo dpkg --configure -a” قبل أن يمكن تثبيت التحديث.';

  @override
  String get desktopUpdateLocked => 'يقوم برنامج آخر بتثبيت برامج في الوقت الحالي. حاول التحديث مرة أخرى لاحقًا.';

  @override
  String get desktopUpdateNoSpace => 'لا توجد مساحة خالية كافية على هذا الكمبيوتر للتحديث.';

  @override
  String get desktopUpdateNotWritable =>
      'لا يستطيع NeoPBX استبدال نفسه في مجلده. لتلقي التحديثات، انقل ملف AppImage إلى مجلد يمكنك تعديله.';

  @override
  String get desktopUpdateOthersOpen => 'هناك شخص آخر فتح NeoPBX على هذا الكمبيوتر. ثبّت التحديث بعد أن يغلقه.';

  @override
  String desktopUpdateReady(String version) {
    return 'الإصدار $version جاهز. يعيد NeoPBX التشغيل لاستخدامه.';
  }

  @override
  String get desktopUpdateRestart => 'إعادة التشغيل الآن';

  @override
  String get desktopUpdateWaiting =>
      'يوجد تحديث لـ NeoPBX قيد التنفيذ بالفعل على هذا الكمبيوتر. سيتم تثبيته بعد إغلاق NeoPBX هناك.';

  @override
  String get desktopUpdateWaitsFax => 'لا يزال فاكس في طريقه إلى نظام الهاتف. أعد التشغيل بعد وصوله.';

  @override
  String get desktopVoicemailMicDenied =>
      'يحتاج NeoPBX إلى الميكروفون لتسجيل رسالة ترحيب. اسمح باستخدام الميكروفون لـ NeoPBX في إعدادات الكمبيوتر، ثم حاول مرة أخرى.';

  @override
  String get desktopWindowMaximize => 'تكبير';

  @override
  String get desktopWindowMinimize => 'تصغير';

  @override
  String get desktopWindowRestore => 'استعادة';

  @override
  String dialCallAgain(String name, String number) {
    return 'الاتصال بـ $name مرة أخرى، $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'اتصال بـ $name';
  }

  @override
  String get dialErase => 'حذف آخر حرف';

  @override
  String dialExtension(String number) {
    return 'التحويلة $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'اتصال، يملأ $name';
  }

  @override
  String get dialHash => 'شباك';

  @override
  String get dialNothingTyped => 'لم يُكتب شيء';

  @override
  String get dialPad => 'لوحة الاتصال';

  @override
  String get dialPaste => 'لصق';

  @override
  String get dialPasteNotANumber => 'لا يحتوي ذلك على رقم هاتف.';

  @override
  String get dialPlaceholder => 'اكتب اسمًا أو رقمًا';

  @override
  String get dialPlus => 'إضافة علامة زائد';

  @override
  String get dialSmartPasteCallCopied => 'الاتصال بالرقم المنسوخ';

  @override
  String get dialSmartPasteLabel => 'رقم من الحافظة';

  @override
  String get dialStar => 'نجمة';

  @override
  String get errorAddressBlocked => 'الطلبات من عنوانك محظورة.';

  @override
  String get errorCertificateAuthority =>
      'لا يثق هذا الجهاز بالجهة التي أصدرت شهادة هذا العنوان، لذلك لا يتصل التطبيق.';

  @override
  String get errorCertificateExpired => 'انتهت صلاحية شهادة هذا العنوان أو لم تبدأ بعد، لذلك لا يتصل التطبيق.';

  @override
  String get errorCertificateManaged =>
      'إذا كانت لدى مؤسستك جهة إصدار خاصة بها، يضيفها المسؤول إلى NeoPBX في إدارة الأجهزة.';

  @override
  String get errorCertificateName => 'الشهادة الموجودة على هذا العنوان تخص خادمًا آخر، لذلك لا يتصل التطبيق.';

  @override
  String get errorNetwork => 'تعذّر الوصول إلى الخادم. تحقّق من اتصالك وحاول مرة أخرى.';

  @override
  String get errorNoPermission => 'ليست لديك صلاحية للقيام بذلك. اطلب ذلك من مسؤول.';

  @override
  String get errorRateLimited => 'طلبات كثيرة جدًا. انتظر قليلًا ثم حاول مرة أخرى.';

  @override
  String get errorServer => 'حدث خطأ في الخادم. حاول مرة أخرى.';

  @override
  String get errorTryAgain => 'حاول مرة أخرى';

  @override
  String get faxActionFailed => 'لم ينجح ذلك. حاول مرة أخرى.';

  @override
  String get faxAllBoxes => 'الكل';

  @override
  String get faxAnswer => 'الرد بفاكس';

  @override
  String get faxApiNoExtension => 'تحتاج إلى تحويلة لإرسال الفاكسات.';

  @override
  String get faxApiNumberNotAllowed =>
      'لا يسمح لتحويلتك بالاتصال بهذا الرقم، لذا لا يمكنه استلام فاكس منك. اسأل أحد المسؤولين.';

  @override
  String get faxApiNumberUnreachable => 'لا يصل أي خط إلى هذا الرقم. تحقق من الرقم أو اسأل أحد المسؤولين.';

  @override
  String get faxApiPagesBusy => 'يرسم الخادم الآن صفحات فاكس كثيرة. حاول مرة أخرى بعد ثوانٍ.';

  @override
  String get faxApiRecipientEmergency => 'لا يُرسل الفاكس أبدًا إلى أرقام الطوارئ. اتصل بالرقم بدلًا من ذلك.';

  @override
  String get faxApiRecipientHelpLine => 'لا يُرسل الفاكس أبدًا إلى خطوط المساعدة. اتصل بالرقم بدلًا من ذلك.';

  @override
  String get faxApiRecipientInternal => 'هذا الرقم الداخلي ليس صندوق فاكس. أدخل رقم فاكس.';

  @override
  String get faxApiRecipientOwnBox => 'هذا رقم الصندوق نفسه. أدخل رقم فاكس المستلم.';

  @override
  String get faxBack => 'العودة إلى الفاكسات';

  @override
  String get faxCall => 'اتصال';

  @override
  String faxCancelMessage(String name) {
    return 'لن يُرسل الفاكس إلى $name. تبقى الصفحات التي أُرسلت عند المستلم.';
  }

  @override
  String get faxCancelTitle => 'إيقاف هذا الفاكس؟';

  @override
  String get faxCancelled => 'تم إيقاف الفاكس.';

  @override
  String get faxCover => 'صفحة الغلاف';

  @override
  String get faxDelete => 'حذف';

  @override
  String get faxDeleteAsk => 'حذف…';

  @override
  String get faxDeleteMessage => 'يُحذف الفاكس لدى كل من يقرأ هذا الصندوق.';

  @override
  String faxDeleteTitle(String name) {
    return 'حذف الفاكس مع $name؟';
  }

  @override
  String get faxDeleted => 'تم حذف الفاكس.';

  @override
  String get faxDocuments => 'المستندات';

  @override
  String get faxDownloadPdf => 'تنزيل كملف PDF';

  @override
  String get faxErrorBarred => 'لا يُسمح لهذه التحويلة بالاتصال بهذا الرقم.';

  @override
  String get faxErrorBlocked => 'الرقم محظور.';

  @override
  String get faxErrorBusy => 'كان الخط مشغولًا.';

  @override
  String get faxErrorCallLimit => 'تم بلوغ أحد حدود المكالمات لتحويلة المُرسِل.';

  @override
  String get faxErrorCancelled => 'أُلغي الفاكس.';

  @override
  String get faxErrorDocumentError => 'تعذّرت قراءة مستند الفاكس.';

  @override
  String get faxErrorFailed => 'فشل الفاكس.';

  @override
  String get faxErrorFaxFailed => 'لم تتمكن أجهزة الفاكس من إتمام الفاكس.';

  @override
  String get faxErrorHungUp => 'أغلق الطرف الآخر الخط أثناء الفاكس.';

  @override
  String get faxErrorIncomplete => 'لم تصل كل الصفحات.';

  @override
  String get faxErrorInterrupted => 'أُعيد تشغيل الخادم أثناء الفاكس.';

  @override
  String faxErrorLineDropped(String page) {
    return 'انقطع الخط عند الصفحة $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'أُعيد تشغيل الخادم أثناء هذا الفاكس، لذا ربما وصل إلى المستلم. تحقق معه قبل أن ترسله مرة أخرى.';

  @override
  String get faxErrorNegotiationFailed => 'لم تتفق أجهزة الفاكس على طريقة الإرسال.';

  @override
  String get faxErrorNoAnswer => 'لم يُجب أحد.';

  @override
  String get faxErrorNoExtension => 'ليس لدى المرسل تحويلة.';

  @override
  String get faxErrorNoPages => 'لم تصل أي صفحة.';

  @override
  String get faxErrorNoRoute => 'لا توجد قاعدة صادر تشمل هذا الرقم.';

  @override
  String get faxErrorNotAFax => 'لم يُجب جهاز فاكس على الرقم.';

  @override
  String get faxErrorRecipientInvalid => 'لا يمكن إرسال الفاكسات إلى هذا الرقم.';

  @override
  String get faxErrorRefused => 'تُرفض المكالمات إلى هذا الرقم.';

  @override
  String get faxErrorSenderLeft => 'لم يعد يحق للمرسل الإرسال من هذا الصندوق.';

  @override
  String get faxErrorTimeout => 'استغرق الفاكس وقتًا طويلًا جدًا.';

  @override
  String get faxErrorTooLarge => 'كان الفاكس أكبر من أن يُحفظ.';

  @override
  String get faxErrorTransmissionFailed => 'لم تصل الصفحات سليمة.';

  @override
  String get faxErrorTrunksFailed => 'لم يستطع أي خط قبول المكالمة.';

  @override
  String get faxErrorUnavailable => 'تعذّر الوصول إلى الرقم.';

  @override
  String get faxErrorUnknownNumber => 'الرقم غير موجود.';

  @override
  String faxFileDown(String name) {
    return 'نقل $name إلى الأسفل';
  }

  @override
  String faxFileRemove(String name) {
    return 'إزالة $name';
  }

  @override
  String faxFileUp(String name) {
    return 'نقل $name لأعلى';
  }

  @override
  String get faxFiles => 'الملفات';

  @override
  String get faxForward => 'إعادة توجيه بالبريد…';

  @override
  String faxForwardDomains(String domains) {
    return 'العناوين في $domains فقط.';
  }

  @override
  String get faxForwardPlaceholder => 'name@example.com';

  @override
  String get faxForwardSend => 'إعادة توجيه';

  @override
  String get faxForwardTitle => 'إعادة توجيه بالبريد';

  @override
  String get faxForwardTo => 'إلى';

  @override
  String get faxForwardedOne => 'يُرسل الفاكس بالبريد.';

  @override
  String get faxFrom => 'من';

  @override
  String get faxLeftMinute => 'حوالي دقيقة واحدة متبقية';

  @override
  String faxLeftMinutes(String count) {
    return 'حوالي $count د متبقية';
  }

  @override
  String get faxLeftSeconds => 'بضع ثوانٍ متبقية';

  @override
  String get faxLeftUnderMinute => 'أقل من دقيقة متبقية';

  @override
  String get faxLoadFailed => 'تعذر تحميل الفاكسات.';

  @override
  String get faxMarkUnread => 'تعليم كغير مقروء';

  @override
  String faxMore(String name) {
    return 'المزيد لفاكس $name';
  }

  @override
  String get faxMyBox => 'شخصي';

  @override
  String get faxNew => 'فاكس جديد';

  @override
  String get faxNewTo => 'فاكس جديد إلى هذا الرقم';

  @override
  String get faxNoBoxText => 'اطلب صندوق فاكس من مسؤول.';

  @override
  String get faxNoBoxTitle => 'لا يوجد صندوق فاكس';

  @override
  String get faxNoCamera => 'لا توجد كاميرا في هذا الجهاز للمسح الضوئي.';

  @override
  String get faxNoPictures => 'لا يستطيع هذا الخادم عرض الصفحات. نزّل ملف PDF لقراءة الفاكس.';

  @override
  String get faxNone => 'لا توجد فاكسات بعد.';

  @override
  String get faxNoneFound => 'لا يطابق أي فاكس.';

  @override
  String get faxNote => 'ملاحظة على صفحة الغلاف';

  @override
  String get faxNotePlaceholder => 'ملاحظة للمستلم';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'لم يُرسل الفاكس إلى $name. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'أُرسل الفاكس إلى $name.';
  }

  @override
  String faxPage(String page) {
    return 'الصفحة $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'الصفحة $page من $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count صفحة';
  }

  @override
  String faxPagesOther(String count) {
    return '$count صفحات';
  }

  @override
  String get faxPagesStrip => 'الصفحات';

  @override
  String get faxPhotos => 'الصور';

  @override
  String get faxPreview => 'الصفحات كما يستلمها المستلم';

  @override
  String get faxPreviewEmpty => 'أضف مستندًا أو صفحة الغلاف لرؤية الصفحات.';

  @override
  String get faxPreviewLoading => 'جارٍ تجهيز الصفحات';

  @override
  String get faxPreviewTo => 'اكتب رقم فاكس أو اسمًا للبدء.';

  @override
  String get faxPrint => 'طباعة';

  @override
  String get faxPrintAgain => 'الطباعة مرة أخرى';

  @override
  String faxPrintCancelled(String printer) {
    return 'لم يُطبع: أُزيلت $printer.';
  }

  @override
  String get faxPrintElsewhere => 'الطباعة على طابعة أخرى';

  @override
  String get faxPrintElsewhereNone => 'لا توجد طابعة أخرى جاهزة.';

  @override
  String faxPrintFailed(String printer) {
    return 'لم يُطبع على $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'طُبع على $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'تجري الطباعة على $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'ربما طُبع بالفعل على $printer. تحقق هناك قبل الطباعة مرة أخرى.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'بانتظار $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'تجاهل';

  @override
  String get faxPrintoutsDiscardMessage => 'سيتم حذفها من هذا الكمبيوتر. اطبعها مرة أخرى لإرسالها.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'تجاهل المطبوعة المنتظرة؟';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'تجاهل $count مطبوعات منتظرة؟';
  }

  @override
  String get faxPrintoutsJoin => 'أضف صفحاتها إلى هذا الفاكس';

  @override
  String faxPrintoutsMoreOne(String count) {
    return 'مطبوعة أخرى ($count) تنتظر';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return '$count مطبوعات أخرى تنتظر';
  }

  @override
  String get faxPrintoutsOpen => 'فتح';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return 'مطبوعة واحدة ($count) تنتظر منذ $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count مطبوعات تنتظر منذ $time';
  }

  @override
  String get faxProgressConnected => 'متصل';

  @override
  String get faxProgressDialling => 'جارٍ الاتصال';

  @override
  String faxProgressFailed(String reason) {
    return 'لم يُرسل. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'لم يُستلم. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'استلام الصفحة $page، $speed كيلوبت/ث';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason، محاولة جديدة في $time ($attempt من $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'إرسال الصفحة $page من $pages، $speed كيلوبت/ث';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'إرسال الصفحة $page من $pages';
  }

  @override
  String get faxProgressWaiting => 'بانتظار الإرسال';

  @override
  String get faxReasonBusy => 'مشغول';

  @override
  String get faxReasonCallLimit => 'تم بلوغ حد المكالمات';

  @override
  String get faxReasonFailed => 'فشل';

  @override
  String get faxReasonFaxFailed => 'لم تتفاهم أجهزة الفاكس';

  @override
  String get faxReasonHungUp => 'أغلق الطرف الآخر الخط';

  @override
  String get faxReasonNoAnswer => 'لا رد';

  @override
  String get faxReasonTimeout => 'استغرق وقتًا طويلًا';

  @override
  String get faxReasonTrunksFailed => 'لا خط متاح';

  @override
  String get faxReasonUnavailable => 'يتعذر الوصول';

  @override
  String get faxReceived => 'مستلم';

  @override
  String get faxRefuseCorrupt => 'يتعذر قراءة ملف. افتحه واحفظه بصيغة PDF وأضفه مرة أخرى.';

  @override
  String get faxRefuseFailed => 'يتعذر تجهيز الفاكس. حاول مرة أخرى بعد قليل.';

  @override
  String get faxRefuseNoExtension => 'تحتاج إلى تحويلة لإرسال الفاكسات. اطلب واحدة من مسؤول.';

  @override
  String get faxRefuseNumber => 'هذا ليس رقم فاكس. تحقق منه واكتبه مرة أخرى.';

  @override
  String get faxRefusePdf => 'هذا الخادم لا يقرأ ملفات PDF. أضف الصفحات كصور أو اطلب من مسؤول تثبيت poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'الملفات أكبر من $size. احذف بعضها أو امسحها بدقة أقل.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'الفاكس $pages صفحة على الأكثر. احذف صفحات أو أرسل فاكسين.';
  }

  @override
  String get faxRefuseUnsupported => 'هذا الملف ليس PDF ولا صورة. احفظه بصيغة PDF وأضفه مرة أخرى.';

  @override
  String get faxRetried => 'يُرسل الفاكس مرة أخرى.';

  @override
  String get faxScan => 'مسح ضوئي';

  @override
  String get faxScanAgain => 'التقاط مرة أخرى';

  @override
  String get faxScanCrop => 'اسحب الزوايا إلى حواف الصفحة.';

  @override
  String faxScanName(String page) {
    return 'مسح $page';
  }

  @override
  String get faxScanUse => 'استخدام الصفحة';

  @override
  String get faxSearch => 'البحث في الفاكسات';

  @override
  String get faxSearchPlaceholder => 'الاسم أو الرقم أو الموضوع';

  @override
  String get faxSend => 'إرسال فاكس';

  @override
  String get faxSendAgain => 'إرسال مرة أخرى';

  @override
  String get faxSendNow => 'إرسال';

  @override
  String faxSendPagesOne(String count) {
    return 'إرسال $count صفحة';
  }

  @override
  String faxSendPagesOther(String count) {
    return 'إرسال $count صفحات';
  }

  @override
  String get faxSent => 'مُرسل';

  @override
  String get faxShare => 'مشاركة PDF';

  @override
  String get faxStageDone => 'تم';

  @override
  String get faxStatusCancelled => 'ملغى';

  @override
  String get faxStop => 'إيقاف الفاكس';

  @override
  String get faxSwitch => 'البريد الصوتي أو الفاكس';

  @override
  String faxTabNew(String count) {
    return 'البريد الصوتي والفاكس، $count جديدة';
  }

  @override
  String get faxTo => 'إلى';

  @override
  String get faxToChange => 'اختيار مستلم آخر';

  @override
  String get faxToPlaceholder => 'رقم الفاكس أو الاسم';

  @override
  String get faxUnknownNumber => 'رقم غير معروف';

  @override
  String get faxUnread => 'غير مقروء';

  @override
  String forwardActiveAll(String number) {
    return 'كل المكالمات تذهب إلى $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'المكالمات عند الانشغال تذهب إلى $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'المكالمات التي لم يُرد عليها تذهب إلى $number';
  }

  @override
  String get forwardTurnOff => 'إيقاف';

  @override
  String forwardingAllCallers(String when) {
    return '$when: كل المتصلين';
  }

  @override
  String get forwardingAllCallersShort => 'كل المتصلين';

  @override
  String get forwardingBoxUnknown => 'صندوق بريد صوتي لا يمكنك رؤيته';

  @override
  String get forwardingBusyNow => 'مشغول';

  @override
  String get forwardingCallerPattern => 'المتصلون';

  @override
  String get forwardingCallerPatternHint =>
      'رقم أو تحويلة أو anonymous أو أرقام مع * في البداية أو النهاية. اتركه فارغًا لكل المتصلين.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'المتصلون: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile => 'تم تغيير التحويل في الأثناء. يُعرض الآن ما هو سارٍ؛ أجرِ تغييرك مرة أخرى.';

  @override
  String get forwardingChooseBox => 'اختر صندوق بريد صوتي';

  @override
  String get forwardingChooseExtension => 'اختر تحويلة';

  @override
  String get forwardingColDays => 'الأيام';

  @override
  String get forwardingDaysEvery => 'كل يوم';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days، من $from إلى $to';
  }

  @override
  String get forwardingDaysWeekdays => 'من الاثنين إلى الجمعة';

  @override
  String get forwardingDaysWeekend => 'عطلة نهاية الأسبوع';

  @override
  String get forwardingDid => 'الرقم المطلوب';

  @override
  String get forwardingDidHint => 'المكالمات إلى هذا الرقم فقط. اتركه فارغًا لكل المكالمات.';

  @override
  String forwardingDidLine(String number) {
    return 'إلى $number';
  }

  @override
  String get forwardingDndNote =>
      'عدم الإزعاج لا يرن أي جهاز. تذهب المكالمات إلى حيث تقول القواعد أدناه أو تنتهي. لمدة ساعة بعد مكالمة طوارئ ترن المكالمات الواردة من الخارج رغم ذلك، لأن خدمة الطوارئ قد تعاود الاتصال.';

  @override
  String get forwardingDuration => 'إلى متى';

  @override
  String get forwardingDurationHint => 'بعد هذه المدة تعود الحالة إلى السابقة.';

  @override
  String get forwardingDurationNone => 'حتى أغيّرها';

  @override
  String get forwardingExceptionAdd => 'إضافة استثناء';

  @override
  String get forwardingExceptionAddTitle => 'إضافة استثناء';

  @override
  String get forwardingExceptionDelete => 'حذف';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'حذف الاستثناء $name؟ ستتبع مكالماته قواعد الحالة مرة أخرى.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'حذف الاستثناء';

  @override
  String get forwardingExceptionDeleted => 'تم حذف الاستثناء.';

  @override
  String get forwardingExceptionDestination => 'إلى أين تذهب المكالمات';

  @override
  String get forwardingExceptionEdit => 'تعديل';

  @override
  String get forwardingExceptionEditTitle => 'تعديل الاستثناء';

  @override
  String get forwardingExceptionName => 'الاسم';

  @override
  String get forwardingExceptionNameHint => 'لتجده مرة أخرى، مثل مكتب هامبورغ.';

  @override
  String get forwardingExceptionSave => 'حفظ الاستثناء';

  @override
  String get forwardingExceptionSaved => 'تم حفظ الاستثناء.';

  @override
  String get forwardingExceptionUnnamed => 'بلا اسم';

  @override
  String get forwardingExceptionsEmpty => 'لا توجد استثناءات. كل مكالمة تتبع قواعد الحالة.';

  @override
  String get forwardingExceptionsNote =>
      'تأتي الاستثناءات قبل قواعد الحالة بهذا الترتيب. أول استثناء يطابق المتصل والرقم والوقت يأخذ المكالمة.';

  @override
  String get forwardingExceptionsTitle => 'الاستثناءات';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: المتصلون من الخارج';
  }

  @override
  String get forwardingFollowHours => 'تغيير الحالة مع ساعات العمل';

  @override
  String get forwardingFollowHoursHint => 'الحالة المضبوطة يدويًا تبقى حتى التغيير التالي في ساعات العمل.';

  @override
  String get forwardingFrom => 'من';

  @override
  String get forwardingHoursInvalid => 'أدخل الوقتين أو لا تدخل أيًا منهما، ويجب أن يكونا مختلفين.';

  @override
  String get forwardingHoursNote =>
      'بلا أيام يعني كل يوم. بلا أوقات يعني اليوم كله. الأوقات حسب المنطقة الزمنية للقسم.';

  @override
  String get forwardingHoursTitle => 'الأيام والأوقات';

  @override
  String get forwardingIgnoreRingGroups => 'استبعدني من مكالمات مجموعات الرنين';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: متصلو هذا المقسم';
  }

  @override
  String get forwardingLoadFailed => 'تعذر التحميل.';

  @override
  String get forwardingMessage => 'الرسالة';

  @override
  String get forwardingMessageHint => 'يراها الآخرون بجانب حالتك، مثل سأعود الساعة 2 ظهرًا.';

  @override
  String get forwardingMobileConfirm => 'قبول المكالمات على الجوال بالرقم 1';

  @override
  String get forwardingMobileConfirmHint =>
      'يسمع الجوال نغمة ويقبل المكالمة بالرقم 1. إذا ردّ البريد الصوتي للجوال تُحسب المكالمة دون رد.';

  @override
  String get forwardingMobileNumber => 'رقم الجوال';

  @override
  String get forwardingMobileNumberHint =>
      'الرقم الذي يتصل به جوالي. تخرج المكالمة كأنك أجريتها بنفسك، مع حظر المكالمات الخاص بك.';

  @override
  String get forwardingMobileTitle => 'جوالي';

  @override
  String get forwardingMultipleCalls => 'قبول مكالمات أخرى أثناء مكالمة';

  @override
  String get forwardingMultipleCallsHint => 'متوقف: أثناء مكالمتك تتبع المكالمات الجديدة قاعدة الانشغال.';

  @override
  String get forwardingNameCustom1 => 'اسم الحالة الخاصة الأولى';

  @override
  String get forwardingNameCustom2 => 'اسم الحالة الخاصة الثانية';

  @override
  String get forwardingNamesNote => 'أسماؤك للحالتين الخاصتين. الفارغ يأخذ اسم المقسم.';

  @override
  String get forwardingNamesTitle => 'أسماء الحالات';

  @override
  String get forwardingNoExtension => 'لا يملك حسابك تحويلة، لذا لا حالة ولا تحويل. اطلب واحدة من المسؤول.';

  @override
  String get forwardingOfficeHoursTitle => 'ساعات العمل';

  @override
  String get forwardingPickPlace => 'اختر وجهة';

  @override
  String get forwardingPush => 'إشعار التطبيقات بالمكالمات الواردة';

  @override
  String get forwardingQueues => 'قوائم الانتظار';

  @override
  String get forwardingQueuesHint =>
      'ما تفعله هذه الحالة بتسجيلات دخولك إلى قوائم الانتظار. تسجيل الخروج يخرجك من قوائمك ويعيدك إليها عند اختيار حالة لا تسجّل الخروج.';

  @override
  String get forwardingQueuesKeep => 'إبقاؤها كما هي';

  @override
  String get forwardingQueuesLogIn => 'تسجيل دخولي إلى قوائمي';

  @override
  String get forwardingQueuesLogOut => 'تسجيل خروجي من قوائمي';

  @override
  String get forwardingRebound => 'الرنين هنا مجددًا إذا لم يرد أحد هناك';

  @override
  String get forwardingRingDevices => 'رنين أجهزتي';

  @override
  String get forwardingRingDevicesHint => 'عند الإيقاف تذهب كل مكالمة فورًا إلى قاعدة عدم الرد.';

  @override
  String get forwardingRingMobile => 'رنين جوالي في الوقت نفسه';

  @override
  String get forwardingRingMobileHint => 'يحتاج إلى رقم جوال أدناه.';

  @override
  String get forwardingRingSeconds => 'مدة الرنين بالثواني';

  @override
  String get forwardingRingSecondsHint => 'كم ترن الأجهزة قبل أن تُحسب المكالمة دون رد. 0 يأخذ مدة رنين التحويلة.';

  @override
  String get forwardingRingSecondsInvalid => 'مدة الرنين 0 أو من 5 إلى 600 ثانية.';

  @override
  String get forwardingRulesNote =>
      'اختر حالة وحدد إلى أين تذهب مكالماتها. يمكن أن يذهب متصلو هذا المقسم والمتصلون من الخارج إلى أماكن مختلفة.';

  @override
  String get forwardingRulesTitle => 'التحويل حسب الحالة';

  @override
  String get forwardingSameForAll => 'نفسه لكل المتصلين';

  @override
  String get forwardingSave => 'حفظ التحويل';

  @override
  String get forwardingSaveFailed => 'تعذر حفظ التحويل.';

  @override
  String get forwardingSaved => 'تم حفظ التحويل.';

  @override
  String get forwardingSendTo => 'إرسال المكالمات إلى';

  @override
  String get forwardingSkipHolidays => 'ليس في أيام العطل';

  @override
  String get forwardingStatusCustom1 => 'استراحة الغداء';

  @override
  String get forwardingStatusCustom2 => 'رحلة عمل';

  @override
  String get forwardingTargetBusy => 'نغمة الانشغال';

  @override
  String get forwardingTargetCallFlow => 'تدفق المكالمات';

  @override
  String get forwardingTargetExtension => 'تحويلة أخرى';

  @override
  String get forwardingTargetExternal => 'رقم خارجي';

  @override
  String get forwardingTargetFax => 'صندوق فاكس';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'تنقص قاعدة في $status التحويلة أو الرقم.';
  }

  @override
  String get forwardingTargetMenu => 'قائمة';

  @override
  String get forwardingTargetMissing => 'اختر تحويلة أو أدخل رقمًا.';

  @override
  String get forwardingTargetMyMobile => 'جوالي';

  @override
  String get forwardingTargetNone => 'لا مكان، إنهاء المكالمة';

  @override
  String get forwardingTargetQueue => 'الطابور';

  @override
  String get forwardingTargetRingGroup => 'مجموعة رنين';

  @override
  String get forwardingTargetUnknown => 'وجهة لا يمكنك رؤيتها';

  @override
  String get forwardingTargetVoicemail => 'البريد الصوتي';

  @override
  String get forwardingTo => 'إلى';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'حتى $at، ثم $status';
  }

  @override
  String get forwardingWhenBreak => 'أثناء فترات الاستراحة';

  @override
  String get forwardingWhenBusy => 'عند الانشغال';

  @override
  String get forwardingWhenBusyHint => 'عندما لا تقبل مكالمات أخرى أو ترفض مكالمة.';

  @override
  String get forwardingWhenClosed => 'خارج ساعات الدوام';

  @override
  String get forwardingWhenHoliday => 'في العطلات';

  @override
  String get forwardingWhenNoAnswer => 'عندما لا يرد أحد';

  @override
  String get forwardingWhenNoAnswerHint => 'بعد مدة الرنين، أو فورًا إذا لم يرن أي جهاز.';

  @override
  String get forwardingWhenOpen => 'أثناء ساعات الدوام';

  @override
  String get forwardingWhenTimes => 'في أيام وأوقات محددة';

  @override
  String get forwardingWhenUnregistered => 'عندما لا يكون أي جهاز متصلًا';

  @override
  String get forwardingWhenUnregisteredHint => 'عندما لا يكون أي من هواتفك أو تطبيقاتك أو هواتف الويب مسجّل الدخول.';

  @override
  String get hold => 'تعليق';

  @override
  String get keypad => 'لوحة المفاتيح';

  @override
  String get knockAdmit => 'السماح بالدخول';

  @override
  String knockCount(String count) {
    return 'في الانتظار: $count';
  }

  @override
  String get knockDeny => 'رفض';

  @override
  String get knockFailed => 'لم ينجح ذلك. حاول مرة أخرى.';

  @override
  String get knockJoin => 'انضمام';

  @override
  String knockMore(String count) {
    return 'عدد المنتظرين الآخرين: $count';
  }

  @override
  String get knockNone => 'لا أحد ينتظر الآن';

  @override
  String get knockNotice => 'هناك من ينتظر اجتماعك';

  @override
  String get knockPersonal => 'غرفة شخصية';

  @override
  String get knockTitle => 'المنتظرون لاجتماعاتك';

  @override
  String get microphone => 'الميكروفون';

  @override
  String get mute => 'كتم الصوت';

  @override
  String get password => 'كلمة المرور';

  @override
  String get phoneDeviceDisabled => 'هذا الجهاز متوقف عن المكالمات. اطلب من المسؤول تشغيله.';

  @override
  String get phoneDeviceRemoved => 'تمت إزالة هذا الجهاز. اتصل مجدداً لإجراء المكالمات واستقبالها هنا.';

  @override
  String get phoneNoCalls => 'لا مكالمات على هذا الجهاز الآن.';

  @override
  String get phoneReplaced => 'فُتح الهاتف في نسخة أخرى من هذا التطبيق.';

  @override
  String get phoneServerRefused => 'لم يقبل الخادم هذا الجهاز.';

  @override
  String get phoneSetupCopy => 'نسخ الرابط';

  @override
  String get phoneSetupExpired => 'انتهت صلاحية رابط الإعداد.';

  @override
  String get phoneSetupHide => 'إخفاء';

  @override
  String get phoneSetupLink => 'رابط إعداد تطبيق الهاتف';

  @override
  String get phoneSetupQr => 'رمز QR لإعداد تطبيق الهاتف';

  @override
  String get phoneSetupReplace => 'استبدال';

  @override
  String get phoneSetupScan => 'امسح هذا الرمز في تطبيق NeoPBX. يعمل الرابط مرة واحدة وتنتهي صلاحيته بعد خمس دقائق.';

  @override
  String get phoneSetupShow => 'عرض رمز QR';

  @override
  String get phoneSetupTitle => 'إعداد تطبيق الهاتف';

  @override
  String get phoneSignInUnreadable =>
      'لا يستطيع التطبيق قراءة تسجيل الدخول المحفوظ. افتح قفل سلسلة المفاتيح أو سجّل الدخول من جديد.';

  @override
  String get pushCheckBattery => 'قد يمنع توفير البطارية رنين المكالمات عندما يعمل NeoPBX في الخلفية.';

  @override
  String get pushCheckDoNotDisturb => 'وضع عدم الإزعاج يحجب المكالمات. اسمح بالمكالمات من الجميع لتسمع رنينها.';

  @override
  String get pushCheckFullScreen => 'لا يمكن للمكالمات ملء الشاشة عندما يكون الهاتف مقفلًا.';

  @override
  String get pushCheckMicrophone => 'الميكروفون متوقف لتطبيق NeoPBX. لا يسمعك الطرف الآخر.';

  @override
  String get pushCheckNotifications =>
      'الإشعارات متوقفة لتطبيق NeoPBX. قد لا تظهر المكالمات عندما يكون التطبيق مغلقًا.';

  @override
  String get pushChecksOk => 'لا شيء في هذا الهاتف يمنع رنين المكالمات.';

  @override
  String get pushChecksText => 'تحقق من أن المكالمات تصل إلى هذا الهاتف عندما يكون NeoPBX مغلقًا.';

  @override
  String get pushChecksTitle => 'المكالمات عندما يكون التطبيق مغلقًا';

  @override
  String get pushEndedOffline => 'انتهت المكالمة بينما كان هذا الهاتف غير متصل.';

  @override
  String get pushNewFax => 'فاكس جديد';

  @override
  String get pushNewVoicemail => 'بريد صوتي جديد';

  @override
  String get pushOnlyWhileOpen => 'لا تحتوي هذه النسخة على خدمة إشعارات فورية، لذا تصل المكالمات فقط أثناء فتح NeoPBX.';

  @override
  String get pushProvisionalCaller => 'مكالمة NeoPBX';

  @override
  String get pushTestButton => 'أرسل مكالمة اختبار إلى هذا الهاتف';

  @override
  String get pushTestCallName => 'مكالمة اختبار NeoPBX';

  @override
  String get pushTestLost => 'خرجت مكالمة الاختبار من نظام الهاتف لكنها لم تصل إلى هذا الهاتف. تحقق من النقاط أعلاه.';

  @override
  String get pushTestRang => 'رنت مكالمة الاختبار على هذا الهاتف.';

  @override
  String get pushTestRefused => 'رفضت خدمة الإشعارات مكالمة الاختبار. اطلب من المسؤول التحقق من مرحّل الإشعارات.';

  @override
  String get pushTestSent => 'أغلق التطبيق أو اقفل الهاتف الآن. ترن مكالمة الاختبار بعد 10 ثوانٍ.';

  @override
  String get pushTestUnknown => 'لا يستطيع نظام الهاتف أن يخبر بما حدث لمكالمة الاختبار.';

  @override
  String get pushTestWaiting => 'مكالمة الاختبار في الطريق.';

  @override
  String get queuesActionFailed => 'لم ينجح ذلك. حاول مرة أخرى.';

  @override
  String get queuesEndBreak => 'إنهاء الاستراحة';

  @override
  String get queuesLogInAll => 'تسجيل الدخول في الكل';

  @override
  String get queuesLogOutAll => 'تسجيل الخروج من الكل';

  @override
  String get queuesLoggedIn => 'مسجّل الدخول';

  @override
  String queuesLoggedInTo(String name) {
    return 'مسجّل الدخول في $name';
  }

  @override
  String get queuesMineFailed => 'تعذّر تحميل طوابيرك.';

  @override
  String get queuesOnBreakSince => 'في استراحة منذ';

  @override
  String get queuesStateAvailable => 'متاح';

  @override
  String get queuesStateBusy => 'في مكالمة';

  @override
  String get queuesStateLoggedOut => 'مسجّل الخروج';

  @override
  String get queuesStateOnBreak => 'في استراحة';

  @override
  String get queuesStateRinging => 'يرنّ';

  @override
  String get queuesStateWrapUp => 'إنهاء المهام';

  @override
  String get queuesTakeBreak => 'أخذ استراحة';

  @override
  String get queuesTitle => 'طوابيري';

  @override
  String get readOnlyPage => 'يمكنك عرض هذه الصفحة دون تغييرها.';

  @override
  String get recentAddContact => 'إضافة إلى جهات الاتصال';

  @override
  String get recentAll => 'الكل';

  @override
  String get recentCallBack => 'معاودة الاتصال';

  @override
  String get recentContactsDenied => 'اسمح بالوصول إلى جهات الاتصال في إعدادات الهاتف لحفظ هذا الرقم.';

  @override
  String get recentCopyNumber => 'نسخ الرقم';

  @override
  String get recentDetailFailed => 'تعذّر تحميل تفاصيل المكالمة.';

  @override
  String get recentEarpiece => 'سماعة الأذن';

  @override
  String get recentElsewhere => 'ردّ عليها شخص آخر';

  @override
  String get recentEmptyIncoming => 'لا مكالمات واردة.';

  @override
  String get recentEmptyMissed => 'لا مكالمات فائتة.';

  @override
  String get recentEmptyOutgoing => 'لا مكالمات صادرة.';

  @override
  String get recentEmptyText => 'تظهر هنا المكالمات التي تجريها وتتلقاها على أي من أجهزتك.';

  @override
  String get recentEmptyTitle => 'لا مكالمات بعد';

  @override
  String get recentFactCall => 'المكالمة';

  @override
  String get recentFactDevice => 'الجهاز';

  @override
  String get recentFactLength => 'المدة';

  @override
  String get recentFactLine => 'الخط';

  @override
  String get recentFactQuality => 'الجودة';

  @override
  String get recentFactQueue => 'قائمة الانتظار';

  @override
  String get recentFactWhen => 'متى';

  @override
  String get recentHelpLine => 'خط المساعدة';

  @override
  String get recentHiddenNumber => 'رقم مخفي';

  @override
  String get recentIncoming => 'واردة';

  @override
  String get recentLoadFailed => 'تعذر تحميل المكالمات.';

  @override
  String get recentLoadMore => 'تحميل المزيد';

  @override
  String get recentMissed => 'فائتة';

  @override
  String get recentMissedAsFax => 'مكالمة فائتة، بدت مثل جهاز فاكس';

  @override
  String get recentNoExtension => 'لا يحتوي حسابك على تحويلة بعد.';

  @override
  String get recentOpenDialPad => 'فتح لوحة الاتصال';

  @override
  String get recentOutgoing => 'صادرة';

  @override
  String get recentPause => 'إيقاف مؤقت';

  @override
  String get recentPlay => 'تشغيل';

  @override
  String get recentPlayerFailed => 'تعذر تشغيل الصوت.';

  @override
  String get recentPosition => 'الموضع';

  @override
  String get recentRecordingForbidden => 'لا يمكنك الاستماع إلى التسجيلات على هذا الخادم.';

  @override
  String get recentRecordingProcessing => 'جار تجهيز التسجيل.';

  @override
  String get recentRecordingTitle => 'تسجيل';

  @override
  String get recentSavedContact => 'تم الحفظ في جهات الاتصال';

  @override
  String recentSpeakerChannel(String channel) {
    return 'المتحدث $channel';
  }

  @override
  String get recentSummaryTitle => 'الملخص';

  @override
  String get recentTranscribe => 'تفريغ';

  @override
  String get recentTranscriptLoadFailed => 'تعذّر تحميل النص المفرغ.';

  @override
  String get recentTranscriptNone => 'لا يوجد نص مفرغ.';

  @override
  String get recentTranscriptPending => 'يجري إنشاء النص المفرغ.';

  @override
  String get recentTranscriptSilent => 'لم يتحدث فيه أحد.';

  @override
  String get recentTranscriptTitle => 'النص المفرغ';

  @override
  String get record => 'تسجيل';

  @override
  String get recordingsActionFailed => 'لم ينجح ذلك. حاول مرة أخرى.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from إلى $to';
  }

  @override
  String get recordingsDelete => 'حذف';

  @override
  String get recordingsDeleteConfirm => 'يُحذف التسجيل من الخادم ومن الأرشيف. لا يمكن التراجع عن ذلك.';

  @override
  String get recordingsDeleteTitle => 'هل تريد حذف هذا التسجيل؟';

  @override
  String get recordingsEmpty => 'لم تُسجَّل أي مكالمة بعد.';

  @override
  String get recordingsLoadFailed => 'تعذر تحميل التسجيلات.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: غير مسجَّل';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: غير مسجَّل ابتداءً من $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: غير مسجَّل من $from إلى $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: غير مسجَّل حتى $to';
  }

  @override
  String get recordingsNotPlayable => 'ليس لهذا التسجيل ملف للتشغيل.';

  @override
  String get recordingsTitle => 'التسجيلات';

  @override
  String get recoveryCode => 'رمز الاسترداد';

  @override
  String get refresh => 'تحديث';

  @override
  String get retry => 'إعادة المحاولة';

  @override
  String get save => 'حفظ';

  @override
  String get sessionsAppHeading => 'جلسات التطبيق';

  @override
  String get sessionsBrowserHeading => 'جلسات المتصفح';

  @override
  String get sessionsBrowserWebOnly => 'لا يمكن عرض جلسات المتصفح أو إنهاؤها إلا في وحدة التحكم على الويب.';

  @override
  String get sessionsEmpty => 'لا توجد جلسات.';

  @override
  String get sessionsEnd => 'إنهاء';

  @override
  String get sessionsEndFailed => 'تعذّر إنهاء الجلسة.';

  @override
  String get sessionsEndThisPhone =>
      'سيُخرج هذا الإجراء هذا الهاتف من نظام الهاتف هذا. يمكنك تسجيل الدخول مجددًا لاحقًا.';

  @override
  String sessionsLastSeen(String time) {
    return 'آخر نشاط: $time';
  }

  @override
  String get sessionsLoadFailed => 'تعذّر تحميل الجلسات.';

  @override
  String get sessionsOwnNote => 'حيث يكون حسابك مسجّل الدخول الآن.';

  @override
  String get sessionsSignOutEverywhere => 'تسجيل الخروج من كل مكان…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'تنتهي كل جلسة لحسابك، بما فيها هذه الجلسة. بعد ذلك تسجّل الدخول من جديد.';

  @override
  String sessionsStartedAt(String date) {
    return 'تسجيل الدخول $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'تسجيل الدخول $date من $ip';
  }

  @override
  String get sessionsTitle => 'الجلسات';

  @override
  String get sessionsUnknownDevice => 'متصفح غير معروف';

  @override
  String get settingsAbout => 'حول';

  @override
  String get settingsAllowNotifications => 'السماح بالإشعارات';

  @override
  String get settingsAppLock => 'قفل التطبيق';

  @override
  String get settingsAppLock15m => '15 دقيقة';

  @override
  String get settingsAppLock1m => 'دقيقة واحدة';

  @override
  String get settingsAppLock30m => '30 دقيقة';

  @override
  String get settingsAppLock5m => '5 دقائق';

  @override
  String get settingsAppLockAfter => 'القفل بعد';

  @override
  String get settingsAppLockHint =>
      'يقفل فتح التطبيق بالبصمة أو الوجه أو قفل شاشة الهاتف ويخفي المحتوى في مبدّل التطبيقات. تستمر المكالمات الواردة والإشعارات في الظهور.';

  @override
  String get settingsAppLockImmediately => 'فورًا';

  @override
  String get settingsAppLockUnavailable =>
      'قم بإعداد البصمة أو فتح القفل بالوجه أو قفل الشاشة في إعدادات الهاتف أولًا.';

  @override
  String get settingsAppLockedReason => 'فتح قفل NeoPBX';

  @override
  String get settingsAppLockedTitle => 'تطبيق NeoPBX مقفل';

  @override
  String get settingsAppUnlock => 'فتح القفل';

  @override
  String get settingsAppearance => 'المظهر';

  @override
  String get settingsCallWaiting => 'انتظار المكالمات';

  @override
  String get settingsCalls => 'المكالمات';

  @override
  String get settingsClose => 'إغلاق الإعدادات';

  @override
  String get settingsDefaultRoute => 'مسار الصوت الافتراضي';

  @override
  String get settingsDeviceOffline => 'غير متصل';

  @override
  String get settingsDeviceOnline => 'متصل';

  @override
  String get settingsDevicesEmpty => 'لا توجد أجهزة مسجّلة.';

  @override
  String get settingsDevicesHeading => 'الأجهزة المسجّلة';

  @override
  String get settingsDevicesNoPermission => 'يمكن للمسؤولين فقط عرض الأجهزة على نظام الهاتف هذا.';

  @override
  String get settingsDiagnostics => 'حفظ بيانات التشخيص';

  @override
  String get settingsDiagnosticsFailed => 'تعذر حفظ ملف التشخيص.';

  @override
  String get settingsDiagnosticsHint => 'يكتب ملفًا من دون رموز أو أرقام هواتف أو أسماء.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'تم حفظ التشخيص في $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'إذا حدثت مشكلة في مكالمة، فاحفظ هذا مباشرة بعدها وأرسل الملف إلى الشخص المسؤول عن نظام الهاتف لديكم.';

  @override
  String get settingsForwarding => 'التحويل';

  @override
  String get settingsForwardingTitle => 'الحالة والتحويل';

  @override
  String get settingsGallery => 'معرض المكونات';

  @override
  String get settingsInputLevel => 'مستوى الإدخال';

  @override
  String get settingsLanguage => 'اللغة';

  @override
  String get settingsLicences => 'التراخيص';

  @override
  String get settingsLicencesNotices => 'إشعارات الطرف الثالث';

  @override
  String get settingsLicencesPackages => 'الحزم';

  @override
  String get settingsMoveDown => 'تحريك لأسفل';

  @override
  String get settingsMoveUp => 'تحريك لأعلى';

  @override
  String get settingsNoiseDefault => 'كتم الضوضاء افتراضيًا';

  @override
  String get settingsNotifications => 'الإشعارات';

  @override
  String get settingsNotifyCalls => 'المكالمات الواردة';

  @override
  String get settingsNotifyFax => 'الفاكسات';

  @override
  String get settingsNotifyHidePreview => 'إخفاء المرسل ونص الرسالة';

  @override
  String get settingsNotifyHidePreviewHint => 'يعرض NeoPBX ورسالة جديدة فقط، دون رد سريع.';

  @override
  String get settingsNotifyMeetings => 'الاجتماعات';

  @override
  String get settingsNotifyMessages => 'الرسائل';

  @override
  String get settingsNotifyMissed => 'المكالمات الفائتة';

  @override
  String get settingsNotifyOngoing => 'المكالمات الجارية';

  @override
  String get settingsNotifyPermissionOff => 'الإشعارات متوقفة في إعدادات الهاتف.';

  @override
  String get settingsNotifyVoicemail => 'البريد الصوتي';

  @override
  String get settingsOpenPhoneSettings => 'فتح إعدادات الهاتف';

  @override
  String get settingsPermissionDefault => 'لم يُطلب بعد';

  @override
  String get settingsPermissionDenied => 'محظور';

  @override
  String get settingsPermissionGranted => 'مسموح';

  @override
  String get settingsPhoneCallList => 'إظهار المكالمات في سجل مكالمات الهاتف';

  @override
  String get settingsPhoneSystemActive => 'تتصل لوحة الأرقام من هنا';

  @override
  String get settingsPhoneSystemName => 'الاسم على هذا الهاتف';

  @override
  String get settingsPhoneSystemRename => 'إعادة التسمية';

  @override
  String get settingsPhoneSystemRenameTitle => 'إعادة تسمية نظام الهاتف';

  @override
  String get settingsPlayTone => 'تشغيل نغمة الرنين';

  @override
  String get settingsRemove => 'إزالة من هذا الهاتف';

  @override
  String get settingsRemoveEmergency => 'هناك مكالمة طوارئ جارية. أنهِ المكالمة أولاً.';

  @override
  String get settingsRemoveText => 'يسجّل التطبيق الخروج وينسى نظام الهاتف هذا. يمكنك إضافته مرة أخرى لاحقًا.';

  @override
  String settingsRemoveTitle(String name) {
    return 'إزالة $name؟';
  }

  @override
  String get settingsRingTone => 'نغمة الرنين';

  @override
  String get settingsRingToneSystem => 'افتراضي الهاتف';

  @override
  String get settingsRouteBluetooth => 'بلوتوث أو سماعة رأس';

  @override
  String get settingsRouteEarpiece => 'الهاتف';

  @override
  String get settingsRouteSpeaker => 'مكبر الصوت';

  @override
  String get settingsRunSetup => 'إعادة تشغيل الإعداد';

  @override
  String get settingsSameAsPhone => 'مثل الهاتف';

  @override
  String get settingsSecurity => 'الأمان';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: الخادم $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: الإصدار غير متاح';
  }

  @override
  String get settingsSessionsAndDevices => 'الجلسات والأجهزة';

  @override
  String get settingsSessionsThisPhone => 'هذا الهاتف';

  @override
  String get settingsSignInAgain => 'تسجيل الدخول مرة أخرى';

  @override
  String get settingsSignOutAfterCall => 'سيتم تسجيل الخروج عند انتهاء المكالمة.';

  @override
  String get settingsSignOutNotDeleted =>
      'تم تسجيل الخروج. تعذّر حذف بيانات تسجيل الدخول المحفوظة من هذا الجهاز حتى الآن. سيحاول NeoPBX مرة أخرى.';

  @override
  String get settingsSignOutPhone => 'تسجيل الخروج من هذا الهاتف';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'لن تتلقى مكالمات من $name على هذا الهاتف حتى تسجّل الدخول مرة أخرى.';
  }

  @override
  String get settingsSmartPaste => 'اللصق الذكي';

  @override
  String get settingsSmartPasteHint => 'عرض الاتصال أو اللصق عندما تحتوي الحافظة على رقم هاتف.';

  @override
  String get settingsStaySignedIn => 'البقاء مسجّل الدخول';

  @override
  String get settingsStopTest => 'إيقاف';

  @override
  String get settingsTestMic => 'اختبار الميكروفون';

  @override
  String get settingsTestSpeaker => 'تشغيل نغمة اختبار';

  @override
  String get settingsTitle => 'الإعدادات';

  @override
  String get settingsToneBright => 'ساطعة';

  @override
  String get settingsToneChord => 'وتر';

  @override
  String get settingsToneClassic => 'كلاسيكية';

  @override
  String get settingsToneSoft => 'هادئة';

  @override
  String settingsVersion(String version) {
    return 'الإصدار $version';
  }

  @override
  String get settingsVibration => 'الاهتزاز';

  @override
  String get setupAudioText => 'قل شيئًا. يتحرك الشريط عندما يسمعك الميكروفون.';

  @override
  String get setupAudioTitle => 'اختبر الصوت';

  @override
  String get setupMicAllow => 'السماح بالميكروفون';

  @override
  String get setupMicAllowed => 'تم السماح بالميكروفون.';

  @override
  String get setupMicText =>
      'يحتاج NeoPBX إلى الميكروفون لإجراء المكالمات واستقبالها. لا يُرسل الصوت إلا أثناء المكالمة.';

  @override
  String get setupNotificationsAllowed => 'تم السماح بالإشعارات.';

  @override
  String get setupNotificationsText => 'يستخدم NeoPBX الإشعارات لإخبارك بالمكالمات الواردة والرسائل والبريد الصوتي.';

  @override
  String get setupPlayTestSound => 'تشغيل صوت اختبار';

  @override
  String get setupSkip => 'تخطي';

  @override
  String get setupStart => 'ابدأ';

  @override
  String setupStep(String current, String total) {
    return 'الخطوة $current من $total';
  }

  @override
  String get setupSystemText =>
      'تُجرى المكالمات من لوحة الأرقام عبر نظام الهاتف هذا. يمكنك إضافة نظام آخر لاحقًا من الإعدادات.';

  @override
  String get setupSystemTitle => 'اختر نظام الهاتف';

  @override
  String get signIn => 'تسجيل الدخول';

  @override
  String get signInAddressNotAllowed => 'لا يمكن الوصول إلى نظام الهاتف هذا من عنوانك الحالي.';

  @override
  String get signInCode => 'الرمز';

  @override
  String get signInCodeText => 'افتح تطبيق المصادقة وأدخل الأرقام الستة التي يعرضها لنظام الهاتف هذا.';

  @override
  String get signInCodeTitle => 'أدخل الرمز';

  @override
  String get signInEnrolAccountNote =>
      'تأكّد من أنك تثق بنظام الهاتف هذا قبل المتابعة. سيُسجّل دخول هذا الهاتف إلى الحساب الذي أنشأ الرمز.';

  @override
  String get signInEnrolCameraDenied =>
      'اسمح بالوصول إلى الكاميرا في إعدادات الهاتف لمسح رمز QR، أو استورد ملف إعداد بدلًا من ذلك.';

  @override
  String get signInEnrolCameraUnavailable => 'لا تتوفر كاميرا على هذا الجهاز. استورد ملف إعداد بدلًا من ذلك.';

  @override
  String get signInEnrolConfirm => 'تسجيل الدخول إلى نظام الهاتف هذا';

  @override
  String get signInEnrolExpired =>
      'انتهت صلاحية رمز الإعداد هذا أو استُخدم مسبقًا. أنشئ رمزًا جديدًا في وحدة التحكم على الويب وحاول مجددًا.';

  @override
  String get signInEnrolInvalid => 'رمز الإعداد أو الملف هذا غير صالح.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'يحتوي هذا الهاتف بالفعل على $account في نظام الهاتف هذا. المتابعة تستبدل تسجيل الدخول هذا.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'نظام الهاتف: $host';
  }

  @override
  String get signInEnrolTitle => 'تأكيد الإعداد';

  @override
  String get signInErrorUnknown => 'حدث خطأ ما. حاول مرة أخرى.';

  @override
  String get signInImportFile => 'استيراد ملف الإعداد';

  @override
  String signInInviteAccount(String name, String username) {
    return 'الحساب: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'هذا الرمز لا يعمل. اطلب رمزًا جديدًا من الشخص الذي أعطاك إياه.';

  @override
  String get signInInviteNeedsBrowser =>
      'يتطلب نظام الهاتف هذا عاملًا ثانيًا لا يستطيع هذا التطبيق إعداده. افتح الرابط في متصفح لاختيار كلمة المرور، ثم سجّل الدخول هنا.';

  @override
  String get signInInviteNote => 'تابع فقط إن كان هذا أنت وتثق بنظام الهاتف هذا. بعد ذلك تختار طريقة تسجيل الدخول.';

  @override
  String get signInInviteTitle => 'دعوتك';

  @override
  String get signInMustEnrol =>
      'يطلب نظام الهاتف عاملًا ثانيًا أولًا. اضبطه في وحدة التحكم على الويب، ثم سجّل الدخول هنا.';

  @override
  String get signInNoKeyring =>
      'لا يوجد على هذا الكمبيوتر حلقة مفاتيح تحفظ تسجيل دخولك بأمان. أعدّ GNOME Keyring أو KWallet، ثم حاول مرة أخرى.';

  @override
  String get signInNoMethods => 'لا يوفّر نظام الهاتف هذا طريقة لتسجيل الدخول من هذا التطبيق.';

  @override
  String get signInOtherAddress => 'استخدام عنوان آخر';

  @override
  String get signInPasskey => 'تسجيل الدخول بمفتاح مرور';

  @override
  String get signInPasskeyFailed => 'لم ينجح تسجيل الدخول بمفتاح المرور.';

  @override
  String get signInPasskeyNone => 'لم يُعثر على مفتاح مرور لنظام الهاتف هذا على هذا الهاتف.';

  @override
  String signInPresetServer(String host) {
    return 'حدّد المسؤول هذا الخادم: $host';
  }

  @override
  String signInProvider(String name) {
    return 'تسجيل الدخول عبر $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'لم يكتمل تسجيل الدخول عبر $name.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'لا يستطيع نظام الهاتف هذا بعد تسجيل دخول التطبيق عبر $name. سجّل الدخول بكلمة المرور أو اسأل مسؤولك.';
  }

  @override
  String get signInRecoverySaved => 'حفظتها';

  @override
  String get signInRecoveryText =>
      'كل رمز يسجّل دخولك مرة واحدة إذا فقدت هذا الهاتف. احفظها في مكان آمن. تراها الآن فقط.';

  @override
  String get signInRecoveryTitle => 'احفظ رموز الاسترداد';

  @override
  String get signInScanQr => 'مسح رمز QR';

  @override
  String get signInSessionAfterCall => 'انتهت جلستك. سجّل الدخول مرة أخرى بعد هذه المكالمة.';

  @override
  String get signInSessionEnded => 'انتهت جلستك على الخادم، لذا تحتاج إلى تسجيل الدخول مجددًا.';

  @override
  String get signInSessionMigrated => 'حدّث التطبيق طريقة تسجيل الدخول، لذا تحتاج إلى تسجيل الدخول مجددًا.';

  @override
  String get signInSessionNotSaved =>
      'تعذّر حفظ تسجيل الدخول الجديد على هذا الجهاز. ألغِ قفل الجهاز أو سلسلة مفاتيحه، وتحقق من مساحة التخزين، ثم سجّل الدخول مرة أخرى.';

  @override
  String get signInSessionReused =>
      'استُخدمت نسخة أقدم من تسجيل الدخول هذا، لذلك أُنهي حفاظًا على الأمان. سجّل الدخول مرة أخرى، وتحقق في الجلسات من الأجهزة التي لا تعرفها.';

  @override
  String get signInSessionUnknown => 'لم يعد نظام الهاتف هذا يعرف تسجيل الدخول هذا. سجّل الدخول مرة أخرى.';

  @override
  String get signInSetupNewPassword => 'كلمة المرور الجديدة';

  @override
  String get signInSetupPasskey => 'استخدم مفتاح مرور على هذا الهاتف';

  @override
  String get signInSetupPasswordMismatch => 'كلمتا المرور مختلفتان.';

  @override
  String get signInSetupRepeatPassword => 'كرّر كلمة المرور';

  @override
  String get signInSetupSavePassword => 'حفظ كلمة المرور';

  @override
  String get signInSetupText => 'من الآن تسجّل الدخول بهذا. لا يعرفه أحد غيرك، ولا حتى المسؤول.';

  @override
  String get signInSetupTitle => 'اختر طريقة تسجيل الدخول';

  @override
  String signInTitle(String name) {
    return 'تسجيل الدخول إلى $name';
  }

  @override
  String get signInUseAppCode => 'استخدام الرمز من التطبيق';

  @override
  String get signInUseRecovery => 'استخدام رمز استرداد';

  @override
  String get signOut => 'تسجيل الخروج';

  @override
  String get speaker => 'السماعة';

  @override
  String get speechMakeTranscript => 'تفريغ';

  @override
  String get speechMakeTranscriptAgain => 'التفريغ مرة أخرى';

  @override
  String get speechSummaryPending => 'يجري كتابة الملخص.';

  @override
  String get speechSummaryTitle => 'الملخص';

  @override
  String speechTranscriptFailed(String reason) {
    return 'لا يوجد نص مفرغ: $reason';
  }

  @override
  String get speechTranscriptPending => 'يجري إنشاء النص المفرغ.';

  @override
  String get speechTranscriptSilent => 'لم يتحدث فيه أحد.';

  @override
  String get speechTranscriptTitle => 'النص المفرغ';

  @override
  String get statusActive => 'نشط';

  @override
  String get statusAvailable => 'متاح';

  @override
  String get statusAvailableDetail => 'ترنّ المكالمات على كل أجهزتك';

  @override
  String get statusAway => 'غائب';

  @override
  String get statusAwayDetail => 'تظل المكالمات ترنّ، ويرى الفريق أنك بعيد';

  @override
  String statusChange(String status) {
    return 'حالتك: $status. تغيير الحالة';
  }

  @override
  String get statusClear => 'مسح الحالة';

  @override
  String get statusCustomTime => 'اختر وقتًا';

  @override
  String get statusDnd => 'عدم الإزعاج';

  @override
  String get statusDndDetail => 'تذهب المكالمات إلى البريد الصوتي';

  @override
  String get statusDuration1h => 'ساعة واحدة';

  @override
  String get statusDuration2h => 'ساعتان';

  @override
  String get statusDuration30m => '30 دقيقة';

  @override
  String get statusDuration4h => '4 ساعات';

  @override
  String get statusDuration8h => '8 ساعات';

  @override
  String get statusNoRingDetail => 'لا ترن المكالمات على أجهزتك';

  @override
  String get statusRevertTo => 'ثم العودة إلى';

  @override
  String get statusSave => 'حفظ';

  @override
  String get statusTitle => 'حالتك';

  @override
  String statusUntilShort(String time) {
    return 'حتى $time';
  }

  @override
  String get stayChannel => 'الاتصال';

  @override
  String get stayConnecting => 'جارٍ الاتصال';

  @override
  String stayMissed(String time) {
    return 'كان NeoPBX متوقفًا. لم ترن المكالمات منذ $time.';
  }

  @override
  String get stayOffline => 'المكالمات لا ترن الآن';

  @override
  String get stayOpenAgain => 'افتح NeoPBX ليتصل من جديد.';

  @override
  String get stayReady => 'جاهز للمكالمات';

  @override
  String get staySetting => 'البقاء متصلاً للمكالمات';

  @override
  String get staySettingText =>
      'لا يحتوي هذا التطبيق على خدمة إشعارات فورية، لذلك يبقى متصلاً ليرن وهو مغلق. هذا يستهلك البطارية.';

  @override
  String staySystemsAway(String names) {
    return 'غير متصل بـ $names';
  }

  @override
  String get stepUpCode => 'الرمز من تطبيقك';

  @override
  String get stepUpCodeHint => 'أو أحد رموز الاسترداد.';

  @override
  String get stepUpCodeRequired => 'أدخل الرمز.';

  @override
  String get stepUpConfirm => 'تأكيد';

  @override
  String get stepUpFailed => 'كلمة المرور أو الرمز غير صحيح.';

  @override
  String get stepUpMessage => 'يحتاج هذا التغيير إلى كلمة مرورك مرة أخرى.';

  @override
  String get stepUpPasskey => 'استخدام مفتاح مرور';

  @override
  String get stepUpPasskeyFailed => 'لم ينجح ذلك. يحتاج مفتاح الأمان دون رمز PIN إلى كلمة مرورك أيضًا.';

  @override
  String get stepUpPassword => 'كلمة مرورك';

  @override
  String get stepUpPasswordRequired => 'أدخل كلمة مرورك.';

  @override
  String stepUpProvider(String name) {
    return 'أكّد لدى $name أنك أنت. يُفتح ذلك في متصفحك، ثم تعود إلى التطبيق.';
  }

  @override
  String get stepUpProviderContinue => 'متابعة';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'لم يتمكن أي متصفح على هذا الجهاز من فتح $name. ثبّت متصفحًا أو فعّله ثم حاول مرة أخرى.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return 'أكّد $name أنك أنت، لكنه لم يذكر متى سجّلت الدخول، لذا لا يستطيع NeoPBX قبول التأكيد. يجب على المسؤول أن يجعل $name يرسل وقت تسجيل الدخول.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return 'لم يطلب منك $name تسجيل الدخول مرة أخرى، لذا لم يستطع التأكد من أنك أنت. سجّل الخروج من $name ثم سجّل الدخول هناك مجددًا وحاول مرة أخرى.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'سجّلت الدخول لدى $name بحساب شخص آخر. سجّل الدخول هناك بحسابك وحاول مرة أخرى.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return 'لم يؤكد $name أنك أنت. أُلغي تسجيل الدخول هناك أو رُفض.';
  }

  @override
  String get stepUpProviderSignedOut => 'تم تسجيل خروجك في هذه الأثناء. سجّل الدخول مرة أخرى وأجرِ التغيير من جديد.';

  @override
  String get stepUpProviderTooLate => 'استغرق التأكيد وقتًا طويلًا. حاول مرة أخرى.';

  @override
  String stepUpProviderUnavailable(String name) {
    return 'تعذّر الوصول إلى $name الآن. حاول مرة أخرى بعد قليل.';
  }

  @override
  String get stepUpTitle => 'أكّد أنك أنت';

  @override
  String get stop => 'إيقاف';

  @override
  String get systemsAdd => 'إضافة نظام هاتف';

  @override
  String systemsDetail(String name, String number) {
    return '$name، التحويلة $number';
  }

  @override
  String get systemsHeading => 'أنظمة الهاتف';

  @override
  String get systemsSignedOut => 'تم تسجيل الخروج';

  @override
  String get systemsTitle => 'نظام الهاتف';

  @override
  String get tabsChat => 'الدردشة';

  @override
  String get tabsContacts => 'جهات الاتصال';

  @override
  String get tabsFax => 'فاكس';

  @override
  String get tabsRecent => 'الأخيرة';

  @override
  String tabsRecentCount(String count) {
    return 'الأخيرة ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'الأخيرة، $count فائتة';
  }

  @override
  String get tabsTeam => 'الفريق';

  @override
  String get tabsVoicemail => 'البريد الصوتي';

  @override
  String get teamAllDepartments => 'كل الأقسام';

  @override
  String get teamChatAction => 'الدردشة';

  @override
  String get teamDepartment => 'القسم';

  @override
  String get teamEmptyText => 'يظهر هنا زملاؤك وحالاتهم.';

  @override
  String get teamEmptyTitle => 'لا زملاء لعرضهم';

  @override
  String get teamEveryone => 'الجميع';

  @override
  String teamExtensionLine(String number) {
    return 'تحويلة $number';
  }

  @override
  String get teamFavourite => 'مفضل';

  @override
  String get teamFavouriteFailed => 'تعذر حفظ المفضلة. حاول مرة أخرى.';

  @override
  String get teamFavourites => 'المفضلة';

  @override
  String get teamFavouritesOnly => 'إظهار المفضلة فقط';

  @override
  String get teamLoadFailed => 'تعذر تحميل الزملاء.';

  @override
  String get teamNobodyMatches => 'لا يوجد أحد في الفريق يطابق البحث.';

  @override
  String get teamNumbers => 'الأرقام';

  @override
  String get teamPresenceOffline => 'غير متصل';

  @override
  String get teamPresenceOnCall => 'في مكالمة';

  @override
  String get teamPresenceOnHold => 'قيد الانتظار';

  @override
  String get teamPresenceRinging => 'يرن';

  @override
  String get teamQueueBreak => 'في استراحة';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state، لا أحد ينتظر';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state، $count في الانتظار';
  }

  @override
  String get teamSearch => 'البحث في الفريق';

  @override
  String get teamStatusCustom1 => 'الغداء';

  @override
  String get teamStatusCustom2 => 'رحلة عمل';

  @override
  String get teamStatusNote => 'الحالة';

  @override
  String get themeDark => 'داكن';

  @override
  String get themeLight => 'فاتح';

  @override
  String get today => 'اليوم';

  @override
  String get undo => 'تراجع';

  @override
  String get updateAllow => 'يسأل Android مرة واحدة إن كان يُسمح لـ NeoPBX بتثبيت تحديثاته.';

  @override
  String get updateAllowButton => 'السماح';

  @override
  String get updateBlocked => 'لا يسمح هذا الهاتف بالتحديث. اسأل المسؤول.';

  @override
  String get updateBusy => 'ليس أثناء مكالمة أو أثناء إرسال فاكس. حاول مرة أخرى بعد ذلك.';

  @override
  String get updateByAdmin => 'يتولى المسؤول تحديث هذا التطبيق.';

  @override
  String updateDeveloper(String version) {
    return 'لم يقبل Android الإصدار $version: لا تعرف Google مطوّره بعد. يمكن السماح بمثل هذه التطبيقات في خيارات المطوّر على الهاتف.';
  }

  @override
  String get updateInstall => 'تحديث';

  @override
  String get updateInstallText => 'يُغلق NeoPBX للحظة. ترن المكالمات مجددًا بعد ذلك مباشرة، حتى قبل أن تفتحه.';

  @override
  String get updateLook => 'البحث عن تحديثات';

  @override
  String get updateLooking => 'جارٍ البحث عن تحديثات…';

  @override
  String get updateNetwork => 'تعذّر على Android فحص التحديث. صِل الهاتف بالإنترنت وحاول مرة أخرى.';

  @override
  String get updateNoPackage => 'لا تحتوي النسخة الجديدة على حزمة لهذا الجهاز.';

  @override
  String get updateNoSpace => 'لا توجد مساحة كافية على هذا الهاتف للتحديث.';

  @override
  String get updateOtherApp => 'التطبيق الذي ثبّت NeoPBX يحدّثه أيضًا.';

  @override
  String get updateOwnBuild => 'هذه النسخة ليست من NeoPBX، لذلك لا تحصل على تحديثات منه.';

  @override
  String updateReady(String version) {
    return 'الإصدار $version جاهز.';
  }

  @override
  String get updateTitle => 'التحديثات';

  @override
  String get updateUpToDate => 'NeoPBX محدّث.';

  @override
  String updateWaitsWifi(String version) {
    return 'صدر الإصدار $version. سيُنزَّل عندما يتصل الهاتف بشبكة Wi-Fi.';
  }

  @override
  String get updateWifiOnly => 'التنزيل عبر Wi-Fi فقط';

  @override
  String get username => 'اسم المستخدم';

  @override
  String get voicemailAccessDenied => 'ليس لديك إذن لعرض صندوق البريد الصوتي هذا أو تغييره.';

  @override
  String get voicemailActionFailed => 'لم ينجح ذلك. حاول مرة أخرى.';

  @override
  String get voicemailActiveGreeting => 'التحية النشطة';

  @override
  String get voicemailAudioFailed => 'تعذر تشغيل التسجيل. حاول مرة أخرى.';

  @override
  String get voicemailAudioOutput => 'مخرج الصوت';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'مخرج الصوت: $output';
  }

  @override
  String get voicemailBluetooth => 'بلوتوث';

  @override
  String get voicemailBoxOff => 'متوقف: لا يمكن للمتصلين ترك رسائل';

  @override
  String get voicemailBoxPicker => 'صندوق البريد الصوتي';

  @override
  String get voicemailCallBack => 'معاودة الاتصال';

  @override
  String get voicemailChatUnavailable => 'تعذر فتح المحادثة مع هذا الزميل.';

  @override
  String get voicemailColCaller => 'المتصل';

  @override
  String get voicemailColLength => 'المدة';

  @override
  String get voicemailColReceived => 'وقت الاستلام';

  @override
  String get voicemailDelete => 'حذف الرسالة';

  @override
  String get voicemailDeletedDone => 'تم حذف الرسالة.';

  @override
  String get voicemailDeliveryAttach => 'بريد مع التسجيل';

  @override
  String get voicemailDeliveryAttachDelete => 'بريد مع التسجيل، ثم حذفه';

  @override
  String get voicemailDeliveryNone => 'بدون بريد';

  @override
  String get voicemailDeliveryNotify => 'بريد مع رابط';

  @override
  String get voicemailEarpiece => 'سماعة الأذن';

  @override
  String get voicemailEmptyFiltered => 'لا توجد رسالة تطابق عامل التصفية.';

  @override
  String get voicemailEmptyText => 'تظهر هنا الرسائل الموجهة إليك وصناديق البريد التي يحق لك سماعها.';

  @override
  String get voicemailEmptyTitle => 'لا رسائل';

  @override
  String get voicemailFilterAll => 'الكل';

  @override
  String get voicemailFilterHeard => 'تم الاستماع إليها';

  @override
  String get voicemailFilterNew => 'جديدة';

  @override
  String get voicemailForward => 'إعادة توجيه';

  @override
  String get voicemailForwardHint => 'يحصل الصندوق على نسخة؛ ويحتفظ هذا الصندوق بالرسالة.';

  @override
  String get voicemailForwardPick => 'اختر صندوق بريد صوتي';

  @override
  String get voicemailForwardTitle => 'إعادة توجيه الرسالة';

  @override
  String voicemailForwardedDone(String box) {
    return 'أُرسلت نسخة إلى $box.';
  }

  @override
  String get voicemailGreetingBusy => 'في مكالمة';

  @override
  String get voicemailGreetingBusyHint => 'تُشغَّل وأنت في مكالمة أخرى.';

  @override
  String get voicemailGreetingByPhone => 'مسجلة بالهاتف';

  @override
  String get voicemailGreetingDefault => 'الإعلان الافتراضي';

  @override
  String get voicemailGreetingDelete => 'حذف التحية';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'هل تريد حذف التحية $greeting؟ سيُشغَّل الإعلان الافتراضي مرة أخرى.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'هل تريد حذف هذه التحية؟';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'تم حذف التحية $greeting.';
  }

  @override
  String get voicemailGreetingName => 'اسمك';

  @override
  String get voicemailGreetingNameHint => 'يُقال في الإعلان الافتراضي بدلًا من الرقم.';

  @override
  String get voicemailGreetingRecordedState => 'مسجلة';

  @override
  String get voicemailGreetingTemporary => 'مؤقتة';

  @override
  String get voicemailGreetingTemporaryHint => 'تُشغَّل بدلًا من الأخريات ما دامت مفعّلة، مثلًا في العطلة.';

  @override
  String get voicemailGreetingUnavailable => 'غير متاح';

  @override
  String get voicemailGreetingUnavailableHint => 'تُشغَّل عندما لا يرد أحد أو لا يكون أي هاتف متصلًا.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'تم حفظ التحية $greeting.';
  }

  @override
  String get voicemailGreetingUploadedState => 'مرفوعة';

  @override
  String get voicemailGreetingsFailed => 'تعذر تحميل التحيات.';

  @override
  String get voicemailGroupAdmin => 'صندوق البريد الصوتي';

  @override
  String get voicemailGroupMenu => 'قائمة الاتصال';

  @override
  String get voicemailGroupMenuDesc =>
      'اطلب *97 على هاتف، أو اتصل من الخارج وأدخل صندوق البريد الصوتي ورمز PIN الخاص به.';

  @override
  String get voicemailGroupTemporary => 'التحية المؤقتة';

  @override
  String get voicemailHeadphones => 'سماعات الرأس';

  @override
  String get voicemailLanguageDe => 'الألمانية';

  @override
  String get voicemailLanguageDefault => 'مثل القسم';

  @override
  String get voicemailLanguageEn => 'الإنجليزية';

  @override
  String get voicemailListFailed => 'تعذر تحميل الرسائل.';

  @override
  String get voicemailListen => 'استماع';

  @override
  String get voicemailLoadFailed => 'تعذر تحميل صناديق بريدك الصوتي.';

  @override
  String get voicemailLoadMore => 'عرض المزيد';

  @override
  String get voicemailLockedUntil => 'مقفل بعد رموز PIN خاطئة حتى';

  @override
  String get voicemailMailAddressInvalid => 'أدخل عنوان بريد إلكتروني صالحًا أو اتركه فارغًا.';

  @override
  String get voicemailMarkHeard => 'وضع علامة تم الاستماع';

  @override
  String get voicemailMarkNew => 'وضع علامة جديدة';

  @override
  String get voicemailMicDeniedText =>
      'يحتاج NeoPBX إلى الميكروفون لتسجيل تحية. فعّل الميكروفون لتطبيق NeoPBX في إعدادات الهاتف ثم حاول مرة أخرى.';

  @override
  String voicemailNewCount(String count) {
    return '$count جديدة';
  }

  @override
  String get voicemailNoBox => 'ليس لحسابك تحويلة، لذا ليس له صندوق بريد صوتي.';

  @override
  String get voicemailNoForwardTargets => 'لا يوجد صندوق بريد صوتي آخر متاح لإعادة التوجيه إليه.';

  @override
  String get voicemailPause => 'إيقاف مؤقت';

  @override
  String get voicemailPinAgain => 'رمز PIN نفسه مرة أخرى';

  @override
  String get voicemailPinChange => 'تغيير رمز PIN…';

  @override
  String get voicemailPinChoose => 'اختيار رمز PIN…';

  @override
  String get voicemailPinInvalid => 'أدخل من 4 إلى 12 رقمًا.';

  @override
  String get voicemailPinMismatch => 'رمزا PIN غير متطابقين.';

  @override
  String get voicemailPinNew => 'رمز PIN جديد';

  @override
  String get voicemailPinRules =>
      'أرقام فقط، أربعة على الأقل. تُرفض الأرقام المكررة والتسلسلات مثل 1234 ورقم التحويلة.';

  @override
  String get voicemailPinSave => 'حفظ رمز PIN';

  @override
  String get voicemailPinSaved => 'تم حفظ رمز PIN.';

  @override
  String get voicemailPinSetHelp => 'لصندوق البريد الصوتي رمز PIN.';

  @override
  String get voicemailPinUnsetHelp => 'بدون رمز PIN لا يُفتح الصندوق إلا من هواتفه.';

  @override
  String get voicemailPlay => 'تشغيل';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'سرعة التشغيل: $speed';
  }

  @override
  String get voicemailRecordAgain => 'تسجيل مرة أخرى';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'تسجيل $greeting';
  }

  @override
  String get voicemailRecording => 'جارٍ التسجيل';

  @override
  String get voicemailScrubPosition => 'الموضع في الرسالة';

  @override
  String get voicemailSelectMessage => 'اختر رسالة للاستماع وقراءة النص.';

  @override
  String get voicemailSetDelivery => 'بريد عن الرسائل الجديدة';

  @override
  String get voicemailSetDeliveryHelp => 'يُرسل إلى العنوان أدناه، وإلا إلى عنوان الحساب.';

  @override
  String get voicemailSetEnabled => 'يمكن للمتصلين ترك رسائل';

  @override
  String get voicemailSetEnabledHelp => 'متوقف: لا يصل أحد إلى الصندوق ويبقى مصباح الرسائل مطفأً.';

  @override
  String get voicemailSetLanguage => 'لغة الإعلانات';

  @override
  String get voicemailSetLanguageHelp => 'ما يسمعه المتصلون وقائمة الاتصال.';

  @override
  String get voicemailSetLocked => 'القفل';

  @override
  String get voicemailSetMailAddress => 'عنوان البريد';

  @override
  String get voicemailSetMailAddressHelp => 'فارغ: عنوان حسابك.';

  @override
  String get voicemailSetPin => 'رمز PIN';

  @override
  String get voicemailSetPlayCallerId => 'قل من اتصل قبل الرسالة';

  @override
  String get voicemailSetPlayReceivedAt => 'قل متى وصلت الرسالة';

  @override
  String get voicemailSetSkipPin => 'بدون رمز PIN من هواتفي';

  @override
  String get voicemailSetSkipPinHelp => 'طلب *97 على أحد أجهزتك يفتح الصندوق فورًا.';

  @override
  String get voicemailSetTakeUnanswered => 'استقبال المكالمات التي لا يرد عليها أحد';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'عندما لا تأخذ أي قاعدة تحويل مكالمةً لم يُرد عليها أو مشغولة أو لم تجد هاتفًا، تنتهي هنا.';

  @override
  String get voicemailSetTemporary => 'تشغيل التحية المؤقتة';

  @override
  String get voicemailSetTemporaryHelp => 'يسمعها المتصلون بدلًا من التحيات الأخرى.';

  @override
  String get voicemailSetTemporaryMissing => 'سجّل أو ارفع تحية مؤقتة أولًا.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'تم تغيير إعدادات صندوق البريد الصوتي في الأثناء. يُعرض الآن ما هو سارٍ؛ أجرِ تغييرك مرة أخرى.';

  @override
  String get voicemailSettingsSaved => 'تم حفظ إعدادات صندوق البريد الصوتي.';

  @override
  String get voicemailStateHeard => 'تم الاستماع';

  @override
  String get voicemailStateNew => 'جديدة';

  @override
  String get voicemailTabGreetings => 'التحيات';

  @override
  String voicemailTabNewLabel(String count) {
    return 'البريد الصوتي، $count جديدة';
  }

  @override
  String get voicemailTabSettings => 'الإعدادات';

  @override
  String get voicemailUnknownCaller => 'متصل غير معروف';

  @override
  String get voicemailUnlock => 'إنهاء القفل';

  @override
  String get voicemailUnlocked => 'انتهى القفل.';

  @override
  String get yesterday => 'أمس';
}
