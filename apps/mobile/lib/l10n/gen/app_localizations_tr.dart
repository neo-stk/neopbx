// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Turkish (`tr`).
class AppLocalizationsTr extends AppLocalizations {
  AppLocalizationsTr([String locale = 'tr']) : super(locale);

  @override
  String get addAddress => 'Adres';

  @override
  String get addChecking => 'Adres kontrol ediliyor';

  @override
  String get addErrorAppTooOld => 'Bu uygulama telefon sistemi için çok eski. Uygulamayı güncelle ve tekrar dene.';

  @override
  String get addErrorCertificate => 'Bu adresin sertifikası geçerli değil, bu yüzden uygulama bağlanmaz.';

  @override
  String get addErrorEmpty => 'Önce adresi yaz.';

  @override
  String get addErrorHttp => 'Uygulama yalnızca https üzerinden bağlanır.';

  @override
  String get addErrorInvalid => 'Bu bir adres değil. pbx.example.com gibi yaz.';

  @override
  String get addErrorNetwork => 'Adrese ulaşılamıyor. Adresi ve bağlantıyı kontrol et.';

  @override
  String get addErrorNotNeopbx => 'Bu adreste yanıt veren bir NeoPBX yok.';

  @override
  String get addErrorServerTooOld => 'Bu telefon sistemi uygulama için çok eski. Yöneticinden güncellemesini iste.';

  @override
  String get addText => 'Telefon sisteminin adresini yaz. Yöneticin sana söyleyebilir.';

  @override
  String get answer => 'Yanıtla';

  @override
  String get askFirst => 'Önce sor';

  @override
  String get audio => 'Ses';

  @override
  String get backToCall => 'Aramaya dön';

  @override
  String get barSettings => 'Ayarlar';

  @override
  String barSystem(String name) {
    return 'Telefon sistemi: $name. Değiştir';
  }

  @override
  String get call => 'Ara';

  @override
  String get callActionNotSent => 'Bu gerçekleşmedi. Sunucuya ulaşılamıyor.';

  @override
  String callAddBusy(String name) {
    return '$name meşgul';
  }

  @override
  String callAddDeclined(String name) {
    return '$name reddetti';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name yanıtlamadı';
  }

  @override
  String get callAddNow => 'Aramaya ekle';

  @override
  String get callAddPerson => 'Kişi ekle';

  @override
  String callAddRinging(String name) {
    return '$name çalıyor…';
  }

  @override
  String get callAddTitle => 'Aramaya bir kişi ekle';

  @override
  String callAddUnavailable(String name) {
    return '$name kişisine ulaşılamadı';
  }

  @override
  String callAnd(String first, String second) {
    return '$first ve $second';
  }

  @override
  String get callControls => 'Arama denetimleri';

  @override
  String callDoorCamera(String name) {
    return '$name kamerası';
  }

  @override
  String get callDoorNotOpened => 'Kapı açılamadı. Yeniden dene.';

  @override
  String get callDoorOpen => 'Kapıyı aç';

  @override
  String get callDoorOpened => 'Kapı açıldı';

  @override
  String callElsewhereOnDevice(String device) {
    return '$device üzerinde aramada';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'Çağrı devralınamadı. $device üzerinde kalıyor.';
  }

  @override
  String get callElsewhereTakeHere => 'Burada devral';

  @override
  String get callElsewhereTaking => 'Çağrı devralınıyor…';

  @override
  String get callEmergencyMayNotBeOut =>
      'Acil arama gitmemiş olabilir. Yapabiliyorsan başka bir telefon kullan. Hâlâ deneniyor.';

  @override
  String get callEmergencyNotPlaced => 'Acil arama yapılamadı. Başka bir telefon kullanın.';

  @override
  String get callEmergencyOpen => 'Telefon uygulamasını aç';

  @override
  String get callEmergencyText =>
      'Acil numaralar her zaman telefonun kendi arama uygulamasından aranır, asla NeoPBX üzerinden aranmaz.';

  @override
  String get callEmergencyThroughPbx =>
      'Bu cihazda telefon uygulaması yok, bu yüzden acil arama NeoPBX üzerinden yapılıyor.';

  @override
  String get callEmergencyTitle => 'Acil arama';

  @override
  String get callEmergencyUsePhone => 'Acil arama henüz gitmedi. Yapabiliyorsan başka bir telefon kullan.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Bağlantı bekleniyor, $seconds sn kaldı';
  }

  @override
  String get callEndAnsweredElsewhere => 'Başka bir cihazda yanıtlandı.';

  @override
  String get callEndBusy => 'Hat meşguldü.';

  @override
  String get callEndDeclined => 'Arama reddedildi.';

  @override
  String get callEndFailed => 'Arama başarısız oldu.';

  @override
  String get callEndLocal => 'Aramayı siz sonlandırdınız.';

  @override
  String get callEndMicrophone => 'Arama için mikrofon gerekiyor.';

  @override
  String get callEndMoved => 'Başka bir cihaza taşındı';

  @override
  String get callEndNetwork => 'Bağlantı koptu.';

  @override
  String get callEndNoAnswer => 'Kimse yanıt vermedi.';

  @override
  String get callEndNotFound => 'Bu numara mevcut değil.';

  @override
  String get callEndRemote => 'Karşı taraf kapattı.';

  @override
  String get callEndTransferred => 'Arama aktarıldı.';

  @override
  String get callEndUnavailable => 'Kimseye ulaşılamadı.';

  @override
  String get callErrorDeviceLimit =>
      'İzin verilen sayıda cihazı zaten kullanıyorsun. Ayarlardaki Cihazların bölümünden birini kaldır.';

  @override
  String get callErrorNetwork => 'Sunucuya ulaşılamıyor.';

  @override
  String get callErrorNoExtension => 'Hesabınızın henüz dahili numarası yok. Bir yöneticiden isteyin.';

  @override
  String get callErrorRegistrationRefused => 'Santral girişi reddetti.';

  @override
  String get callErrorSignedOut => 'Oturumunuz kapatıldı. Arama almak için yeniden giriş yapın.';

  @override
  String callFaxIn(String box) {
    return 'Gelen faks, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Giden faks, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Sayfa $page';
  }

  @override
  String get callFaxTaken => 'Faks, faks kutuna gidiyor.';

  @override
  String get callFindColleague => 'İş arkadaşı bul';

  @override
  String get callHandOver => 'Devret';

  @override
  String callHandOverTo(String name, String target) {
    return '$name kişisini $target kişisine devret';
  }

  @override
  String get callHangUp => 'Kapat';

  @override
  String get callHangupDropped => 'Burada kapattın ama kapatma sunucuya ulaşmadı: karşı taraf hâlâ bağlı olabilir.';

  @override
  String get callHangupNotSent =>
      'Burada kapattın ama karşı taraf hâlâ bağlı olabilir. Kapatma, sunucu geri gelir gelmez gönderilecek.';

  @override
  String get callHangupSent => 'Kapatma sunucuya ulaştı.';

  @override
  String get callHereNow => 'Bu arama artık burada';

  @override
  String get callHoldAnswer => 'Beklet ve yanıtla';

  @override
  String callIncomingFrom(String name) {
    return '$name gelen arama';
  }

  @override
  String callIncomingOn(String line) {
    return '$line üzerinden gelen';
  }

  @override
  String get callJoin => 'Birleştir';

  @override
  String get callKeyOffOnHold => 'Aramayı sürdürünce çalışır';

  @override
  String get callKeyOffReconnecting => 'Arama geri gelince yeniden çalışır';

  @override
  String get callKeyOffTwoCalls => 'Tek aramayla çalışır: önce diğerini birleştir veya sonlandır';

  @override
  String get callKeyOffUntilAnswered => 'Arama yanıtlanınca çalışır';

  @override
  String get callKeyUnconfirmed => 'Tuşlama karşı tarafa ulaşmamış olabilir.';

  @override
  String callMicChanged(String name) {
    return 'Mikrofon $name olarak değişti';
  }

  @override
  String get callMicChangedUnnamed => 'Mikrofon bilgisayarın varsayılanına değişti';

  @override
  String get callMicMissing => 'Mikrofonun kapalı: karşı taraf seni duyamıyor.';

  @override
  String get callMicOpen => 'Telefonun ayarlarını aç';

  @override
  String get callMicText =>
      'NeoPBX arama yapmak ve almak için mikrofona ihtiyaç duyar. Telefonun ayarlarında NeoPBX için Mikrofon’u aç, sonra geri dön.';

  @override
  String get callMicTitle => 'Mikrofona izin ver';

  @override
  String get callMicTurnOn => 'Mikrofonu aç';

  @override
  String get callMove => 'Bu aramayı taşı';

  @override
  String get callMoveBack => 'Bu telefona geri taşı';

  @override
  String get callMoveCall => 'Aramayı taşı';

  @override
  String callMoveDone(String device) {
    return 'Çağrı $device cihazına geçti.';
  }

  @override
  String get callMoveFailed => 'Çağrı taşınamadı. Burada kalıyor.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device meşgul. Çağrı burada kalıyor.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device reddetti. Çağrı burada kalıyor.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device cevap vermedi. Çağrı burada kalıyor.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return '$device üzerinde kimse 1\'e basmadı. Çağrı burada kalıyor.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device cihazına ulaşılamıyor. Çağrı burada kalıyor.';
  }

  @override
  String get callMoveMobile => 'Cep telefonum';

  @override
  String get callMoveNone => 'Diğer cihazlarının hiçbiri bağlı değil.';

  @override
  String callMoveRinging(String device) {
    return '$device üzerinde çalıyor…';
  }

  @override
  String get callNoise => 'Gürültü bastırma';

  @override
  String callNowOn(String device) {
    return 'Şimdi $device üzerinde';
  }

  @override
  String callOnHold(String time) {
    return 'Beklemede $time';
  }

  @override
  String get callPermAllow => 'İzin ver';

  @override
  String get callPermBluetoothReason =>
      'NeoPBX, aramaları kulaklığına yönlendirmek için Bluetooth erişimine ihtiyaç duyar.';

  @override
  String get callPermMicReason => 'NeoPBX, karşı tarafın seni duyabilmesi için mikrofona ihtiyaç duyar.';

  @override
  String get callPermNotificationsReason =>
      'NeoPBX, ekran kilitliyken gelen aramaları göstermek için bildirimlere ihtiyaç duyar.';

  @override
  String get callQualityFair => 'Bağlantı orta';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Bağlantı zayıf';

  @override
  String get callQualityReasonJitter => 'dengesiz gecikme (jitter)';

  @override
  String get callQualityReasonLatency => 'uzun gecikme';

  @override
  String get callQualityReasonNoAudio => 'ses gelmiyor';

  @override
  String get callQualityReasonPacketLoss => 'yüksek paket kaybı';

  @override
  String callReconnecting(String seconds) {
    return 'Yeniden bağlanıyor, $seconds sn';
  }

  @override
  String get callReply => 'Mesajla yanıtla';

  @override
  String get callReplyBusy => 'Başka bir aramadayım. Lütfen mesaj bırak.';

  @override
  String get callReplyChat => 'Bana sohbetten mesaj gönderebilir misin?';

  @override
  String get callReplyLater => 'Birkaç dakika içinde seni geri arayacağım.';

  @override
  String get callReplyOwn => 'Ya da kendin yaz';

  @override
  String get callReplySend => 'Gönder ve reddet';

  @override
  String callReplyTitle(String name) {
    return '$name yanıtla';
  }

  @override
  String get callResume => 'Devam et';

  @override
  String get callRouteCar => 'Araç sesi';

  @override
  String get callRouteWired => 'Kablolu kulaklık';

  @override
  String get callSecondCall => 'İkinci arama';

  @override
  String get callSendNow => 'Şimdi aktar';

  @override
  String get callSendVoicemail => 'Sesli mesaja gönder';

  @override
  String get callStateConnecting => 'Bağlanıyor';

  @override
  String get callStateDialing => 'Aranıyor';

  @override
  String get callStateRemoteHeld => 'Karşı taraf beklemeye aldı';

  @override
  String get callStateRingingOut => 'Çalıyor';

  @override
  String get callSwap => 'Değiştir';

  @override
  String get callSystemInCall => 'Görüşmede';

  @override
  String get callSystemIncoming => 'Gelen arama';

  @override
  String get callSystemIncomingVideo => 'Gelen görüntülü arama';

  @override
  String get callSystemMuted => 'Sessiz';

  @override
  String get callSystemOnHold => 'Beklemede';

  @override
  String get callSystemOnHoldMuted => 'Beklemede, sessiz';

  @override
  String get callTakeFax => 'Faks olarak al';

  @override
  String get callTonesSent => 'Gönderilen tonlar';

  @override
  String get callTransfer => 'Aktar';

  @override
  String callTransferDone(String name, String target) {
    return '$name şimdi $target ile görüşüyor';
  }

  @override
  String callTransferSent(String name, String target) {
    return '$name, $target kişisine aktarılıyor';
  }

  @override
  String callTransferTitle(String name) {
    return '$name aktar';
  }

  @override
  String get callVideo => 'Video';

  @override
  String get callWeak => 'Zayıf bağlantı';

  @override
  String get callWeakDelay => 'Zayıf bağlantı: sesin geç ulaşıyor';

  @override
  String get callWeakNote => 'Zayıf bağlantı: ağın ses kaybediyor';

  @override
  String callWith(String name) {
    return '$name ile arama';
  }

  @override
  String get cancel => 'İptal';

  @override
  String get carAddPerson => 'Birini ekle';

  @override
  String get carAddTo => 'Görüşmeye ekle';

  @override
  String get carAnswer => 'Yanıtla';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Müsait';

  @override
  String get carAway => 'Uzakta';

  @override
  String get carCall => 'Ara';

  @override
  String get carCallBack => 'Geri ara';

  @override
  String carCalledLine(String line) {
    return '$line aradı';
  }

  @override
  String get carCalling => 'Aranıyor';

  @override
  String get carContacts => 'Kişiler';

  @override
  String get carDecline => 'Reddet';

  @override
  String get carDelete => 'Sil';

  @override
  String get carDiscordChannels => 'Discord kanalları';

  @override
  String get carDoNotDisturb => 'Rahatsız etmeyin';

  @override
  String get carEmptyRoom => 'Odada kimse yok';

  @override
  String get carFavourites => 'Favoriler';

  @override
  String get carHangUp => 'Kapat';

  @override
  String carHeldCall(String name) {
    return '$name, beklemede';
  }

  @override
  String get carHold => 'Beklemeye al';

  @override
  String get carInUse => 'Kullanımda';

  @override
  String get carIncoming => 'Gelen';

  @override
  String get carIncomingCall => 'Gelen arama';

  @override
  String get carLockedText => 'Park ettiğinde NeoPBX\'in kilidini aç.';

  @override
  String get carLockedTitle => 'NeoPBX kilitli';

  @override
  String get carLoggedIn => 'Oturum açık';

  @override
  String get carLoggedOut => 'Oturum kapalı';

  @override
  String get carMarkHeard => 'Dinlendi olarak işaretle';

  @override
  String get carMarkNew => 'Yeni olarak işaretle';

  @override
  String get carMeetingLocked => 'Kilitli';

  @override
  String get carMeetings => 'Toplantılar ve odalar';

  @override
  String get carMicrophoneText => 'NeoPBX mikrofonu kullanamıyor. Park ettiğinde ayarlardan izin ver.';

  @override
  String get carMissed => 'Cevapsız';

  @override
  String get carMore => 'Daha fazla';

  @override
  String get carMute => 'Sesi kapat';

  @override
  String get carMuted => 'Sessiz';

  @override
  String get carNeedsPin => 'PIN gerekli';

  @override
  String get carNewMessage => 'Yeni';

  @override
  String get carNoCalls => 'Henüz arama yok';

  @override
  String get carNoColleagues => 'İş arkadaşı yok';

  @override
  String get carNoContacts => 'Kişi yok';

  @override
  String get carNoFavourites => 'Henüz favori yok';

  @override
  String get carNoMeetings => 'Bugün toplantı yok';

  @override
  String get carNoNumber => 'Numara yok';

  @override
  String get carNoPhoneOnline => 'Çevrimiçi telefon yok';

  @override
  String get carNoQueues => 'Hiçbir kuyrukta değilsin';

  @override
  String get carNoVoicemail => 'Sesli mesaj yok';

  @override
  String get carNotByPhone => 'Telefonla değil';

  @override
  String get carOffline => 'Çevrimdışı';

  @override
  String get carOfflineText => 'Ağ yok. NeoPBX kendiliğinden yeniden bağlanır.';

  @override
  String get carOnCall => 'Görüşmede';

  @override
  String get carOnHold => 'Beklemede';

  @override
  String get carOtherCalls => 'Diğer aramalar';

  @override
  String get carOutgoing => 'Giden';

  @override
  String carPeopleInRoom(String count) {
    return 'Odada $count kişi';
  }

  @override
  String get carPhoneSystem => 'Santral';

  @override
  String get carPlay => 'Oynat';

  @override
  String get carQueues => 'Kuyruklar';

  @override
  String get carRecent => 'Son aramalar';

  @override
  String get carReconnecting => 'Yeniden bağlanıyor';

  @override
  String get carResume => 'Devam et';

  @override
  String get carRinging => 'Çalıyor';

  @override
  String get carRooms => 'Konferans odaları';

  @override
  String get carRunningNow => 'Şu anda sürüyor';

  @override
  String get carSignedOutText => 'Park ettiğinde NeoPBX\'te oturum aç.';

  @override
  String get carSignedOutTitle => 'Oturum açılmadı';

  @override
  String carStartsAt(String time) {
    return '$time saatinde başlıyor';
  }

  @override
  String get carStatus => 'Durum';

  @override
  String get carStop => 'Durdur';

  @override
  String get carSwap => 'Değiştir';

  @override
  String get carTalking => 'Görüşmede';

  @override
  String get carTeam => 'Ekip';

  @override
  String get carToday => 'Bugün';

  @override
  String get carTransfer => 'Aktar';

  @override
  String get carTransferTo => 'Şuna aktar';

  @override
  String get carUnmute => 'Sesi aç';

  @override
  String get carUnreachableText => 'Santral yanıt vermiyor. NeoPBX kendiliğinden yeniden dener.';

  @override
  String get carVoicemail => 'Sesli mesaj';

  @override
  String carWaiting(String count) {
    return '$count bekliyor';
  }

  @override
  String get carYourRoom => 'Senin odan';

  @override
  String get chatActionFailed => 'İşlem başarısız oldu. Yeniden dene.';

  @override
  String get chatAddMember => 'Ekle';

  @override
  String get chatAddPeople => 'Kişi ekle';

  @override
  String get chatAttach => 'Dosya ekle';

  @override
  String get chatAttachedFiles => 'Ekli dosyalar';

  @override
  String get chatBackToList => 'Konuşmalara dön';

  @override
  String get chatCameraOff =>
      'NeoPBX için kamera kapalı. Telefonun ayarlarında NeoPBX için Kamera\'yı açın, sonra tekrar deneyin.';

  @override
  String get chatCameraUnavailable => 'Bu cihazda kamera kullanılamıyor.';

  @override
  String get chatCancelEdit => 'Düzenlemeyi bitir';

  @override
  String get chatCancelReply => 'Yanıtı iptal et';

  @override
  String get chatChooseFile => 'Dosya seç';

  @override
  String get chatChooseMembers => 'Üyeleri seç';

  @override
  String get chatChoosePerson => 'Bir kişi seç';

  @override
  String get chatChoosePhoto => 'Fotoğraf seç';

  @override
  String get chatClose => 'Tamamlandı olarak işaretle';

  @override
  String get chatCloseText => 'Açık listelerden çıkar. Kişiden gelen yeni bir mesaj yeni bir konuşma başlatır.';

  @override
  String chatCloseTitle(String title) {
    return '$title tamamlandı olarak işaretlensin mi?';
  }

  @override
  String get chatClosedDone => 'Konuşma tamamlandı olarak işaretlendi.';

  @override
  String get chatClosedNotice => 'Bu konuşma kapatıldı. Yanıtlamak için yeniden aç.';

  @override
  String get chatContactOptedOut => 'Mesaj istemiyor (STOP)';

  @override
  String get chatConversationActions => 'Konuşma işlemleri';

  @override
  String get chatConversations => 'Konuşmalar';

  @override
  String get chatCopied => 'Panoya kopyalandı';

  @override
  String get chatCopy => 'Kopyala';

  @override
  String get chatDayToday => 'Bugün';

  @override
  String get chatDayYesterday => 'Dün';

  @override
  String get chatDecline => 'Reddet';

  @override
  String get chatDelete => 'Sil';

  @override
  String get chatDeleteMessage => 'Mesajı sil';

  @override
  String get chatDeleteMessageText =>
      'Konuşmadaki herkes bir mesajın silindiğini görür. Metni ve dosyaları kaldırılır.';

  @override
  String get chatDeleteMessageTitle => 'Bu mesaj silinsin mi?';

  @override
  String get chatDeleteText => 'Konuşmanın tüm mesajları ve dosyaları herkes için silinir.';

  @override
  String chatDeleteTitle(String title) {
    return '$title silinsin mi?';
  }

  @override
  String get chatDeliveryDelivered => 'Teslim edildi';

  @override
  String get chatDeliveryFailed => 'Teslim edilmedi';

  @override
  String get chatDeliveryQueued => 'Gönderilmeyi bekliyor';

  @override
  String get chatDeliverySent => 'Gönderildi';

  @override
  String get chatDepartment => 'Departman';

  @override
  String get chatDepartmentConversation => 'Departmandaki herkes';

  @override
  String chatDraftPrefix(String text) {
    return 'Taslak: $text';
  }

  @override
  String get chatEdit => 'Düzenle';

  @override
  String get chatEdited => 'değiştirildi';

  @override
  String get chatEditing => 'Mesajını düzenliyorsun';

  @override
  String get chatEmptyText => 'İş arkadaşlarınla sohbetler ve dışarıdan gelen mesajlar burada görünür.';

  @override
  String get chatEmptyTitle => 'Henüz konuşma yok';

  @override
  String get chatExtension => 'Dahili';

  @override
  String get chatFileOpenFailed => 'Dosya açılamadı.';

  @override
  String chatFileTooLarge(String max) {
    return 'Dosya $max boyutundan büyük.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Bu dosya türüne izin verilmiyor.';

  @override
  String chatFilesCount(String count) {
    return 'Dosyalar: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Mesaj başına en fazla $max dosya.';
  }

  @override
  String get chatForbidden => 'Bunun için izniniz yok.';

  @override
  String get chatGroupTitle => 'Grup adı';

  @override
  String get chatLeave => 'Ayrıl';

  @override
  String get chatLeaveText => 'Artık grubu ve mesajlarını görmezsin.';

  @override
  String chatLeaveTitle(String title) {
    return '$title grubundan ayrılınsın mı?';
  }

  @override
  String get chatLinkOpenFailed => 'Bağlantı açılamadı.';

  @override
  String get chatLoadFailed => 'Sohbet yüklenemedi.';

  @override
  String get chatLoadOlder => 'Daha eski mesajları yükle';

  @override
  String get chatLoadingConversations => 'Konuşmalar yükleniyor.';

  @override
  String get chatLoadingMembers => 'Üyeler yükleniyor.';

  @override
  String get chatLoadingMessages => 'Mesajlar yükleniyor.';

  @override
  String get chatLoadingPeople => 'Kişiler yükleniyor.';

  @override
  String chatLost(String title) {
    return '$title konuşmasını artık göremiyorsun.';
  }

  @override
  String get chatMakeAdmin => 'Yönetici yap';

  @override
  String get chatMakeMember => 'Üye yap';

  @override
  String get chatMakeOwner => 'Grubu devret';

  @override
  String chatMemberActions(String name) {
    return '$name için işlemler';
  }

  @override
  String get chatMembers => 'Üyeler';

  @override
  String chatMembersCount(String count) {
    return 'Üyeler: $count';
  }

  @override
  String get chatMembersFailed => 'Üyeler yüklenemedi.';

  @override
  String chatMembersTitle(String title) {
    return '$title üyeleri';
  }

  @override
  String get chatMessageActions => 'Mesaj işlemleri';

  @override
  String get chatMessageDeleted => 'Bu mesaj silindi.';

  @override
  String chatMessageTo(String title) {
    return '$title için mesaj';
  }

  @override
  String chatMessagesLabel(String title) {
    return '$title ile mesajlar';
  }

  @override
  String get chatMessagesMatching => 'Mesajlar';

  @override
  String get chatMute => 'Sessize al';

  @override
  String get chatMuted => 'Sessize alındı. Yalnızca bir mesaj senden söz ettiğinde bildirim alırsın.';

  @override
  String get chatNew => 'Yeni konuşma';

  @override
  String get chatNewDirect => 'Tek kişi';

  @override
  String get chatNewGroup => 'Bir grup';

  @override
  String get chatNewKind => 'Konuşma türü';

  @override
  String get chatNewMessage => 'Yeni mesaj';

  @override
  String chatNewMessageFrom(String name) {
    return '$name kişisinden yeni mesaj';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Yeni konuşma';

  @override
  String get chatNoConversation => 'Açık konuşma yok';

  @override
  String get chatNoConversationsFiltered => 'Eşleşen konuşma yok.';

  @override
  String get chatNoMembers => 'Üye yok.';

  @override
  String get chatNoMessages => 'Henüz mesaj yok. İlk mesajı yaz.';

  @override
  String get chatNoPeople => 'Henüz sohbet edebileceğin kimse yok.';

  @override
  String get chatNoPeopleFound => 'Eşleşen kimse yok.';

  @override
  String get chatNoPermission => 'Bunu yapma izniniz yok. Bir yöneticiye başvurun.';

  @override
  String get chatNoSmsNumbers => 'Numaralarından hiçbiri henüz SMS almıyor.';

  @override
  String get chatNotificationChannel => 'Sohbet mesajları';

  @override
  String get chatNotificationMarkRead => 'Okundu olarak işaretle';

  @override
  String get chatNotificationReply => 'Yanıtla';

  @override
  String get chatNotificationReplyHint => 'Yanıt yaz';

  @override
  String get chatNumbersFailed => 'SMS numaraları yüklenemedi.';

  @override
  String chatOfferedTo(String name) {
    return '$name kişisine sunuldu';
  }

  @override
  String get chatOfferedToYou => 'size sunuldu';

  @override
  String get chatOffline => 'Çevrimdışı';

  @override
  String get chatOfflineQueued => 'Bağlantı bekleniyor';

  @override
  String get chatOnline => 'Çevrimiçi';

  @override
  String get chatOpen => 'Aç';

  @override
  String get chatOpenFile => 'Dosyayı aç';

  @override
  String get chatPeopleFailed => 'Kişiler yüklenemedi.';

  @override
  String chatPersonInfo(String name) {
    return '$name ayrıntıları';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Bu fotoğraftan konum verileri kaldırılamadı. JPEG veya PNG olarak kaydedin ya da $chooseFile seçeneğini kullanın.';
  }

  @override
  String get chatPick => 'Listeden bir konuşma seç.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Hızlı yanıtlar';

  @override
  String get chatReadOnlyNotice => 'Yanıtlamak için konuşmayı devral.';

  @override
  String chatRemoveFile(String name) {
    return '$name kaldır';
  }

  @override
  String get chatRemoveMember => 'Çıkar';

  @override
  String get chatRemoveMemberText => 'Artık grubu ve mesajlarını göremez.';

  @override
  String chatRemoveMemberTitle(String name) {
    return '$name çıkarılsın mı?';
  }

  @override
  String get chatRename => 'Yeniden adlandır';

  @override
  String get chatRenameTitle => 'Grubu yeniden adlandır';

  @override
  String get chatReopen => 'Yeniden aç';

  @override
  String get chatReply => 'Yanıtla';

  @override
  String chatReplyingTo(String name) {
    return '$name yanıtlanıyor';
  }

  @override
  String get chatRetry => 'Tekrar dene';

  @override
  String get chatRoleAdmin => 'Yönetici';

  @override
  String get chatRoleMember => 'Üye';

  @override
  String get chatRoleOwner => 'Sahip';

  @override
  String get chatSaveEdit => 'Kaydet';

  @override
  String get chatSaveFile => 'Dosyayı kaydet';

  @override
  String get chatSearchConversations => 'Konuşmalarda ara';

  @override
  String get chatSearchPeople => 'Kişi ara';

  @override
  String get chatSeen => 'Görüldü';

  @override
  String get chatSend => 'Gönder';

  @override
  String get chatSendFailed => 'Mesaj gönderilemedi.';

  @override
  String get chatSending => 'Gönderiliyor';

  @override
  String get chatShowAll => 'Tümü';

  @override
  String get chatShowClosed => 'Kapatılan';

  @override
  String get chatShowExternal => 'Müşteriler';

  @override
  String get chatShowLabel => 'Göster';

  @override
  String get chatShowMine => 'Benimkiler';

  @override
  String get chatShowTeam => 'Ekip';

  @override
  String get chatShowWaiting => 'Bekleyen';

  @override
  String get chatSignedOut => 'Mesajları okumak ve göndermek için yeniden giriş yapın.';

  @override
  String get chatSmsFirstMessage => 'İlk mesaj';

  @override
  String get chatSmsFrom => 'Gönderen';

  @override
  String get chatSmsTo => 'Alıcı numara';

  @override
  String get chatSmsToHint => 'Tuşladığın gibi, örneğin 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return '$number numarasına SMS';
  }

  @override
  String get chatSomeone => 'Biri';

  @override
  String get chatStart => 'Başlat';

  @override
  String get chatStartFailed => 'Konuşma başlatılamadı.';

  @override
  String get chatStateActive => 'Üstlenildi';

  @override
  String get chatStateClosed => 'Kapatıldı';

  @override
  String get chatStateWaiting => 'Bekliyor';

  @override
  String chatSystemClosed(String name) {
    return '$name konuşmayı tamamlandı olarak işaretledi.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return '$days gün mesaj gelmediği için kapatıldı.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name yeniden mesaj almak istiyor.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name artık mesaj istemediğini bildirdi.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name, $title grubunu başlattı.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name grubun adını $title olarak değiştirdi.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name, $member kişisini ekledi.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name gruptan ayrıldı.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name, $member kişisini çıkardı.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name, $member kişisini yönetici yaptı.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name, $member kişisini üye yaptı.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name grubu $member kişisine devretti.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name konuşmayı yeniden açtı.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name konuşmayı devraldı.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name konuşmayı $to hedefine geri gönderdi.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name konuşmayı $to kişisine aktardı.';
  }

  @override
  String get chatSystemVisitorEnded => 'Bir temsilci ziyaretçinin sohbetini sonlandırdı.';

  @override
  String get chatSystemVisitorLeft => 'Ziyaretçi sohbetten ayrıldı.';

  @override
  String get chatSystemVisitorMissed => 'Kimse zamanında yanıt vermedi. Ziyaretçiden mesaj bırakması istendi.';

  @override
  String get chatSystemVisitorOfflineMessage => 'Ziyaretçi, kimse müsait değilken bir mesaj bıraktı.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Üstlen';

  @override
  String get chatTakePhoto => 'Fotoğraf çek';

  @override
  String chatTakenBy(String name) {
    return '$name ilgileniyor';
  }

  @override
  String get chatTeamArchived => 'Bir yedekleme hedefine arşivlendi';

  @override
  String chatTooLong(String max) {
    return 'Mesaj $max karakterden uzun.';
  }

  @override
  String get chatTranscriptHint => 'E-posta göndermemek için boş bırak.';

  @override
  String get chatTranscriptTo => 'Konuşma dökümünü şu adrese e-postayla gönder';

  @override
  String get chatTransfer => 'Devret';

  @override
  String chatTransferBack(String name) {
    return '$name hedefine geri gönder, ilk yanıtlayan devralır';
  }

  @override
  String get chatTransferFailed => 'Konuşma devredilemedi.';

  @override
  String chatTransferTitle(String title) {
    return '$title konuşmasını devret';
  }

  @override
  String chatTypingMany(String count) {
    return 'Yazan kişi sayısı: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name yazıyor.';
  }

  @override
  String get chatUnmute => 'Sesi aç';

  @override
  String get chatUploadFailed => 'Dosya yüklenemedi.';

  @override
  String chatUploading(String percent) {
    return 'Yükleniyor, %$percent';
  }

  @override
  String get chatWriteMessage => 'Mesaj yaz';

  @override
  String get chatYou => 'Sen';

  @override
  String chatYouNamed(String name) {
    return '$name (sen)';
  }

  @override
  String get close => 'Kapat';

  @override
  String get commonBack => 'Geri';

  @override
  String get commonContinue => 'Devam';

  @override
  String get commonCopied => 'Panoya kopyalandı';

  @override
  String get commonDone => 'Bitti';

  @override
  String get commonLoading => 'Yükleniyor...';

  @override
  String get commonNobodyMatches => 'Eşleşen kimse yok.';

  @override
  String get commonNone => 'Yok';

  @override
  String get commonOff => 'Kapalı';

  @override
  String get commonOn => 'Açık';

  @override
  String get commonReadOnlyPage => 'Bu sayfayı görüntüleyebilirsiniz ama değiştiremezsiniz.';

  @override
  String get commonRefresh => 'Yenile';

  @override
  String get commonRetry => 'Tekrar dene';

  @override
  String get commonToday => 'Bugün';

  @override
  String get commonYesterday => 'Dün';

  @override
  String get contactKindFax => 'Faks';

  @override
  String get contactKindHome => 'Ev';

  @override
  String get contactKindMobile => 'Cep';

  @override
  String get contactKindOther => 'Diğer';

  @override
  String get contactKindWork => 'İş';

  @override
  String get contactsCompany => 'Şirket';

  @override
  String get contactsEmail => 'E-posta';

  @override
  String get contactsEmptyText => 'Telefon sisteminin rehberindeki kişiler burada görünür.';

  @override
  String get contactsEmptyTitle => 'Henüz kişi yok';

  @override
  String get contactsLoadFailed => 'Rehber yüklenemedi.';

  @override
  String contactsMoreThanShown(String count) {
    return 'İlk $count kayıt gösteriliyor. Diğerlerini bulmak için ara.';
  }

  @override
  String get contactsNoMatch => 'Aramayla eşleşen bir şey yok.';

  @override
  String get contactsNotFound => 'Kişi bulunamadı';

  @override
  String get contactsOnPhone => 'Bu telefonda';

  @override
  String get contactsPermissionAllow => 'Kişilere izin ver';

  @override
  String get contactsPermissionDeniedText =>
      'Kişilere erişim telefon ayarlarında kapalı. Kişiler yalnızca bu cihazda kalır ve asla yüklenmez.';

  @override
  String get contactsPermissionText => 'NeoPBX telefonundaki kişileri yalnızca bu cihazda okur ve asla yüklemez.';

  @override
  String get contactsPermissionTitle => 'Bu telefondaki kişiler';

  @override
  String get contactsPersonal => 'Kişisel';

  @override
  String get contactsPhoneEmptyText => 'Telefonun adres defterinde numarası olan kişiler burada görünür.';

  @override
  String get contactsPhoneEmptyTitle => 'Bu telefonda kişi yok';

  @override
  String get contactsPhonebook => 'Telefon rehberi';

  @override
  String get contactsSearch => 'Kişilerde ara';

  @override
  String get contactsSourceCompany => 'Şirket rehberi';

  @override
  String get contactsSourcePersonal => 'Kişisel rehber';

  @override
  String get dayFriday => 'Cuma';

  @override
  String get dayMonday => 'Pazartesi';

  @override
  String get daySaturday => 'Cumartesi';

  @override
  String get daySunday => 'Pazar';

  @override
  String get dayThursday => 'Perşembe';

  @override
  String get dayTuesday => 'Salı';

  @override
  String get dayWednesday => 'Çarşamba';

  @override
  String get decline => 'Reddet';

  @override
  String get deleteLabel => 'Sil';

  @override
  String get desktopAppLockHint =>
      'Uygulamanın açılmasını Windows Hello, Touch ID veya bilgisayarın parolasıyla kilitler. Gelen aramalar ve bildirimler yine görünür.';

  @override
  String get desktopAppLockUnavailable => 'Önce bu bilgisayarda Windows Hello veya Touch ID\'yi kur.';

  @override
  String get desktopCallPageAnswered => 'Yanıtladığımda';

  @override
  String desktopCallPageHint(String number) {
    return 'Arayanın numarasının yerine $number bulunan bir web adresi, örneğin müşteri sistemindeki bir arama. Hiçbir şey açılmaması için boş bırak.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'https:// ile başlayan ve $number ifadesini bir kez içeren bir web adresi yaz.';
  }

  @override
  String get desktopCallPageRinging => 'Çaldığında';

  @override
  String get desktopCallPageTitle => 'Gelen aramalar için sayfa';

  @override
  String get desktopClearSearch => 'Aramayı temizle';

  @override
  String get desktopCloseToTray => 'Kapatınca çalışmaya devam et';

  @override
  String get desktopDock => 'Sabitle';

  @override
  String get desktopDockMainScreen => 'Ana ekran';

  @override
  String desktopDockScreen(String number) {
    return 'Ekran $number';
  }

  @override
  String get desktopDockToEdge => 'Ekran kenarına sabitle';

  @override
  String get desktopDockWhere => 'NeoPBX nereye sabitlensin?';

  @override
  String get desktopDockWhereText => 'Bu ekranın iki yanında da başka monitörler başlıyor. Bir ekran ve bir kenar seç.';

  @override
  String get desktopEnrolAccountNote =>
      'Devam etmeden önce bu telefon sistemine güvendiğinden emin ol. Bu bilgisayar, kodu oluşturan hesapla oturum açacak.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Bu bilgisayarda bu telefon sisteminde zaten $account oturum açmış durumda. Devam edersen bu oturum değiştirilir.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Çıktılar, NeoPBX\'i açana kadar yazdırma kuyruğunda bekler.';

  @override
  String get desktopFaxBackgroundSwitch => 'Bir şey yazdırıldığında NeoPBX\'i aç';

  @override
  String get desktopFaxNotSaved => 'Yazıcı ayarları kaydedilemedi. Yazıcıyı yeniden kurun.';

  @override
  String get desktopFaxPopupAdd => 'Sayfaları ekle';

  @override
  String get desktopFaxPopupAnother => 'Bir çıktı daha geldi';

  @override
  String get desktopFaxPopupCancelled => 'Yazdırma iptal edildi.';

  @override
  String get desktopFaxPopupMore => 'Diğer seçenekler';

  @override
  String get desktopFaxPopupNotAllowed => 'Bu hesap faks gönderemez. Hiçbir şey gönderilmedi.';

  @override
  String get desktopFaxPopupPrintout => 'Çıktı';

  @override
  String get desktopFaxPopupReceiving => 'Çıktı alınıyor';

  @override
  String get desktopFaxPopupWaitingServer => 'Telefon sistemi bekleniyor.';

  @override
  String get desktopFaxPreviewReadyOff => 'Çıktılar yaklaşık bir saniye geç görünür.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Faks önizlemesini hazır tut';

  @override
  String get desktopFaxPrintoutsLostOne => 'NeoPBX kapandığında 1 çıktı kayboldu. Yeniden yazdır.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return 'NeoPBX kapandığında $count çıktı kayboldu. Yeniden yazdır.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 çıktı bekliyor';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count çıktı bekliyor';
  }

  @override
  String get desktopFaxQuitBack => 'Geri dön';

  @override
  String get desktopFaxQuitDiscard => 'Çık ve at';

  @override
  String get desktopFaxQuitUnknown =>
      'Bekleyen çıktılar olabilir. Yazıcıyı kontrol etmek için geri dön veya çıktıları silip uygulamadan çık.';

  @override
  String get desktopFaxQuitWaitingOne => '1 çıktı bekliyor ve atılacak.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count çıktı bekliyor ve atılacak.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'Başka bir hesaptan gelen bir baskı kaldırıldı. NeoPBX Fax yalnızca senin hesabından gelen baskıları alır.';

  @override
  String get desktopFaxRefusedFull => 'Çıktı alınmadı: çok fazla sayfa bekliyor. Önce onları gönder veya iptal et.';

  @override
  String get desktopFaxRemove => 'Yazıcıyı kaldır';

  @override
  String get desktopFaxSettingsTitle => 'Faks yazıcısı';

  @override
  String get desktopFaxSetup => 'Yazıcıyı kur';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Arka planda yazdırmak için NeoPBX’i yönetici hakları olmadan yeniden başlat.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name hazır.';
  }

  @override
  String get desktopFaxStateBusy => 'Yazıcı kuruluyor';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'Faks yazıcısı $host üzerinde kullanımda.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name eskisi gibi çalışıyor. Bir güncellemeyi tamamlamak için bir yönetici onu bir kez daha kurar.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'Bu bilgisayardaki başka bir yazıcı zaten faks yazıcısının adını taşıyor. Bir yönetici onu yeniden adlandırır veya kaldırır, ardından faks yazıcısını kurar.';

  @override
  String get desktopFaxStateNeedsAdmin => 'Hesabın yazıcı ekleyemez. Bir yönetici buna bir kez izin verebilir.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Bu bilgisayarda yazdırma sistemi yok. Faks yazıcısını kullanmak için CUPS kur.';

  @override
  String get desktopFaxStatePolicyOff => 'Yöneticin faks yazıcısını kapattı.';

  @override
  String get desktopFaxStatePortTaken =>
      'Faks yazıcısının bağlantı noktasını başka bir program kullanıyor. Boş bir bağlantı noktasına taşımak için yazıcıyı kurun.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'Faks yazıcısı NeoPBX’in verilerini sakladığı klasörü kullanamıyor. Yöneticinize başvurun.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name hazır. NeoPBX kapalıyken çıktılar yazdırma kuyruğunda bekler.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'Faks yazıcısının bir yönetici tarafından yeniden kurulması gerekiyor.';

  @override
  String get desktopFaxStateSignedOut =>
      'Faks gönderebileceğin bir telefon sisteminde oturum açtığında yazıcı görünür.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Hesabınız $name yazıcısını kaldıramaz. Bir yöneticiden bu bilgisayarın yazıcı ayarlarından kaldırmasını isteyin.';
  }

  @override
  String get desktopFaxStorage => 'Faks yazıcısı anahtarlığa erişemiyor. Kilidini açıp tekrar deneyin.';

  @override
  String get desktopFaxUnavailable =>
      'Faks yazıcısı kullanılamıyor. Bu bilgisayarın yazıcılarını kontrol edip tekrar deneyin.';

  @override
  String get desktopFaxUnreadable => 'Çıktı okunamadı. Yeniden yazdır.';

  @override
  String get desktopIncomingTitle => 'Gelen arama';

  @override
  String get desktopKeepInTray => 'Pencereyi kapatınca sistem tepsisinde çalışmaya devam et';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => 'Boşluk';

  @override
  String get desktopLinkEmergency => 'Bu bir acil durum numarası. Aramadan önce kontrol et.';

  @override
  String desktopLinkFrom(String scheme) {
    return '$scheme bağlantısından';
  }

  @override
  String get desktopLinkNoSystem => 'Önce bir telefon sistemi ekle, sonra bağlantıyı yeniden aç.';

  @override
  String get desktopLinkPrefill => 'Tuş takımına yerleştir';

  @override
  String get desktopLinkTitle => 'Telefon bağlantısından ara';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX bu klasörü özel yapamadığı için günlük yazmıyor. Klasörü silin, ardından NeoPBX\'i yeniden başlatın.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX bu klasöre yazamadığı için günlük yazmıyor. Boş disk alanını kontrol edin, ardından NeoPBX\'i yeniden başlatın.';

  @override
  String get desktopMicText =>
      'NeoPBX\'in arama yapmak ve almak için mikrofona ihtiyacı var. Bilgisayarın ayarlarında NeoPBX için mikrofona izin ver, sonra geri gel.';

  @override
  String get desktopMoveBack => 'Bu bilgisayara geri taşı';

  @override
  String get desktopNameOnComputer => 'Bu bilgisayardaki ad';

  @override
  String get desktopNotifyPermissionOff => 'Bildirimler bilgisayarın ayarlarında kapalı.';

  @override
  String get desktopOfflineTitle => 'Sunucuya ulaşılamıyor';

  @override
  String get desktopOpenLinks => 'Telefon bağlantılarını (tel:, callto: ve sip:) NeoPBX ile aç';

  @override
  String get desktopOpenLogFolder => 'Günlük klasörünü aç';

  @override
  String get desktopOpenSystemSettings => 'Sistem ayarlarını aç';

  @override
  String get desktopPaperFailed => 'Bu bilgisayarın yazıcıları okunamıyor.';

  @override
  String desktopPaperRefused(String printers) {
    return 'Bir yönetici şunları kaldırdı: $printers. Yeniden sunmak için bunu kapatıp açın.';
  }

  @override
  String get desktopPaperSwitch => 'Alınan faksları bu bilgisayarın yazıcılarında yazdır';

  @override
  String get desktopPasskeyNone => 'Bu bilgisayarda bu telefon sistemi için geçiş anahtarı bulunamadı.';

  @override
  String get desktopPhoneLinks => 'Telefon bağlantılarını NeoPBX ile aç';

  @override
  String desktopPolicyClosed(String reason) {
    return 'Bu bilgisayardaki ilke okunamıyor: $reason. Okunabilene kadar faks yazıcısı ve oturum açılışında başlatma kapalı kalır.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'Bu bilgisayardaki ilke okunamıyor: $reason. Son belirlediği ayarlar geçerli olmaya devam ediyor.';
  }

  @override
  String get desktopPolicyNote => 'Yöneticiniz bu bilgisayar için bu ayarların bazılarını belirledi.';

  @override
  String get desktopPolicyReasonJson => 'dosya geçerli bir JSON değil';

  @override
  String get desktopPolicyReasonLink => 'dosya bir bağlantı';

  @override
  String get desktopPolicyReasonOther => 'denetlenemedi';

  @override
  String get desktopPolicyReasonOwner => 'sahibi bir yönetici değil';

  @override
  String get desktopPolicyReasonSize => 'dosya çok büyük';

  @override
  String get desktopPolicyReasonUnchecked => 'dosya bu bilgisayarda denetlenemedi';

  @override
  String get desktopPolicyReasonWritable => 'başka hesaplar dosyayı veya klasörünü değiştirebilir';

  @override
  String desktopPolicyRefused(String reason) {
    return 'Bir ilke dosyası bulundu ancak kullanılmıyor: $reason.';
  }

  @override
  String get desktopPolicySet => 'Yöneticiniz belirledi';

  @override
  String desktopPopupOn(String line) {
    return '$line hattında';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'Bir kapatma henüz sunucuya ulaşmadı, bu yüzden karşı taraf hâlâ bağlı olabilir. NeoPBX çalışmaya devam ederse kapatmayı sunucu geri gelir gelmez gönderir.';

  @override
  String get desktopRecoveryText =>
      'Bu bilgisayarı artık kullanamazsan her kod seni bir kez oturum açtırır. Onları güvenli bir yerde sakla. Onları yalnızca şimdi görüyorsun.';

  @override
  String get desktopRemoveFromComputer => 'Bu bilgisayardan kaldır';

  @override
  String get desktopRingDevice => 'Çalma çıkışı';

  @override
  String get desktopRingDeviceGone => 'Bağlı değil: bilgisayarın çıkışında çalar';

  @override
  String get desktopRingNeedsMicrophone => 'Kulaklıkta çalması için NeoPBX\'in mikrofon iznine ihtiyacı var.';

  @override
  String get desktopRingToneSystem => 'Varsayılan';

  @override
  String get desktopSameAsComputer => 'Bilgisayarla aynı';

  @override
  String get desktopSearchAccount => 'hesap sunucu adres';

  @override
  String get desktopSearchBrowser => 'URL CRM site tarayıcı arayan';

  @override
  String get desktopSearchChat => 'sohbet önizleme gizlilik bildirimler';

  @override
  String get desktopSearchClipboard => 'pano yapıştır numara';

  @override
  String get desktopSearchDock => 'ekran monitör sabitle konum';

  @override
  String get desktopSearchLogout => 'çıkış yap oturumu kapat bağlantıyı kes';

  @override
  String get desktopSearchPrinter => 'yazıcı yazdır faks kuyruğu';

  @override
  String get desktopSearchShortcut => 'kısayol tuş kombinasyonu';

  @override
  String get desktopSearchSound => 'zil sesi çalma hoparlör kulaklık çıkış ses cihazı';

  @override
  String get desktopSearchStartup => 'başlangıç otomatik başlat oturum açma';

  @override
  String get desktopSearchStatus => 'durum uygunluk rahatsız etme';

  @override
  String get desktopSearchSupport => 'destek yardım sorun giderme günlükler';

  @override
  String get desktopSearchTheme => 'tema renk görünüm gece modu';

  @override
  String get desktopSearchTray => 'tepsi arka plan pencere kapat';

  @override
  String get desktopSessionsEndThisComputer =>
      'Bu, bu bilgisayarın bu telefon sistemindeki oturumunu kapatır. Daha sonra yeniden oturum açabilirsin.';

  @override
  String get desktopSessionsThisComputer => 'Bu bilgisayar';

  @override
  String get desktopSettingsKeyboard => 'Klavye kısayolları';

  @override
  String get desktopSettingsNoMatch => 'Aramayla eşleşen ayar yok.';

  @override
  String get desktopSettingsSearch => 'Ayarlarda ara';

  @override
  String get desktopSettingsSound => 'Ses';

  @override
  String get desktopSetupPasskey => 'Bu bilgisayarda geçiş anahtarı kullan';

  @override
  String get desktopShortcutCallSelection => 'Seçili numarayı ara';

  @override
  String get desktopShortcutCopy => 'Herhangi bir programda bir numarayı kopyalayın ve kısayola basın.';

  @override
  String get desktopShortcutInvalid =>
      'Bu kısayol çalışmıyor. Ctrl, Alt ya da Shift gibi bir değiştirici tuşu tek bir tuşla kullan, örneğin Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Yok';

  @override
  String get desktopShortcutPress => 'Tuşlara basın ya da hiçbiri için Geri tuşu';

  @override
  String get desktopShortcutSelect => 'Herhangi bir programda bir numara seçin ve kısayola basın.';

  @override
  String get desktopShortcutTaken => 'Başka bir program bu kısayolu kullanıyor. Başka birini seç.';

  @override
  String get desktopShortcutWayland => 'Bu masaüstü, başka bir program öndeyken uygulamalara kısayol vermez.';

  @override
  String get desktopShortcutsTitle => 'Klavye';

  @override
  String get desktopSignOutComputer => 'Bu bilgisayarda oturumu kapat';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Yeniden oturum açana kadar bu bilgisayarda $name aramalarını almayacaksın.';
  }

  @override
  String get desktopSignOutSystem => 'Bu telefon santralinden çıkış yap';

  @override
  String get desktopStartAtSignIn => 'Bu bilgisayarda oturum açtığında NeoPBX\'i başlat';

  @override
  String get desktopStartTitle => 'Başlangıç ve telefon bağlantıları';

  @override
  String get desktopStartup => 'Oturum açınca başlat';

  @override
  String get desktopStripAskBeforeCall => 'Şeritten aramadan önce sor';

  @override
  String desktopStripCallPerson(String name) {
    return '$name aransın mı?';
  }

  @override
  String get desktopStripEdge => 'Ekran kenarı';

  @override
  String get desktopStripEdgeLeft => 'Sol';

  @override
  String get desktopStripEdgeRight => 'Sağ';

  @override
  String get desktopStripFold => 'Daralt';

  @override
  String get desktopStripMacCovers =>
      'macOS uygulamalar için ekran kenarını boş tutmaz, bu yüzden diğer pencereler NeoPBX’in altına girebilir.';

  @override
  String get desktopStripNoDock =>
      'Bu masaüstü uygulamaların ekran kenarında yer tutmasına izin vermiyor, bu yüzden NeoPBX normal bir pencere olarak açılır.';

  @override
  String get desktopStripOpen => 'Aç';

  @override
  String get desktopStripSearch => 'Ad veya numara';

  @override
  String desktopTrayCall(String name) {
    return '$name ara';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return '$system üzerinden ara';
  }

  @override
  String get desktopTrayInCall => 'Görüşmede';

  @override
  String get desktopTrayKeepRunning => 'Çalışmaya devam et';

  @override
  String get desktopTrayQuit => 'Çık';

  @override
  String get desktopTrayReady => 'Aramaya hazır';

  @override
  String get desktopTrayRinging => 'Bir arama çalıyor';

  @override
  String get desktopTraySettings => 'Ayarlar…';

  @override
  String get desktopTrayShow => 'NeoPBX\'i göster';

  @override
  String get desktopUpdateBadSignature =>
      'Bir güncelleme denetimi geçemedi: imzası NeoPBX\'e ait değil. Hiçbir şey kurulmadı.';

  @override
  String desktopUpdateByAdmin(String version) {
    return '$version sürümü çıktı. Bu bilgisayarda yöneticin yüklüyor.';
  }

  @override
  String get desktopUpdateByItself => 'NeoPBX kullanılmazken güncellemeleri yükle';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX güncellemeleri arayamadı. Daha sonra yeniden arayacak.';

  @override
  String desktopUpdateFailed(String version) {
    return '$version sürümü yüklenemedi. NeoPBX olduğu gibi çalışmaya devam ediyor.';
  }

  @override
  String get desktopUpdateFailedShort => 'Güncelleme başarısız';

  @override
  String desktopUpdateInstall(String version) {
    return '$version sürümünü yükle';
  }

  @override
  String get desktopUpdateInterrupted =>
      'Bu bilgisayardaki önceki bir yazılım kurulumu yarıda kesildi. Güncelleme yüklenmeden önce bir yöneticinin “sudo dpkg --configure -a” komutunu çalıştırması gerekir.';

  @override
  String get desktopUpdateLocked => 'Şu anda başka bir program yazılım yüklüyor. Güncellemeyi daha sonra yeniden dene.';

  @override
  String get desktopUpdateNoSpace => 'Bu bilgisayarda güncelleme için yeterli boş alan yok.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX kendi klasöründe kendini değiştiremiyor. Güncelleme almak için AppImage dosyasını değiştirebileceğin bir klasöre taşı.';

  @override
  String get desktopUpdateOthersOpen =>
      'Bu bilgisayarda başka biri NeoPBX\'i açık tutuyor. Kapattıktan sonra güncellemeyi yükle.';

  @override
  String desktopUpdateReady(String version) {
    return '$version sürümü hazır. NeoPBX bunun için yeniden başlar.';
  }

  @override
  String get desktopUpdateRestart => 'Şimdi başlat';

  @override
  String get desktopUpdateWaiting =>
      'Bu bilgisayarda zaten bir NeoPBX güncellemesi sürüyor. NeoPBX orada kapanınca yüklenir.';

  @override
  String get desktopUpdateWaitsFax => 'Bir faks hâlâ telefon sistemine gidiyor. Ulaştığında yeniden başlat.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX\'in karşılama mesajı kaydetmek için mikrofona ihtiyacı var. Bilgisayarın ayarlarında NeoPBX için mikrofona izin ver, sonra tekrar dene.';

  @override
  String get desktopWindowMaximize => 'Ekranı kapla';

  @override
  String get desktopWindowMinimize => 'Simge durumuna küçült';

  @override
  String get desktopWindowRestore => 'Önceki boyuta getir';

  @override
  String dialCallAgain(String name, String number) {
    return '$name yeniden ara, $number';
  }

  @override
  String dialCallTarget(String name) {
    return '$name ara';
  }

  @override
  String get dialErase => 'Son karakteri sil';

  @override
  String dialExtension(String number) {
    return 'Dahili $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Ara, $name doldurulur';
  }

  @override
  String get dialHash => 'Kare';

  @override
  String get dialNothingTyped => 'Hiçbir şey yazılmadı';

  @override
  String get dialPad => 'Tuş takımı';

  @override
  String get dialPaste => 'Yapıştır';

  @override
  String get dialPasteNotANumber => 'Bu metin bir telefon numarası içermiyor.';

  @override
  String get dialPlaceholder => 'Bir ad veya numara yaz';

  @override
  String get dialPlus => 'Artı işareti ekle';

  @override
  String get dialSmartPasteCallCopied => 'Kopyalanan numarayı ara';

  @override
  String get dialSmartPasteLabel => 'Panodaki numara';

  @override
  String get dialStar => 'Yıldız';

  @override
  String get errorAddressBlocked => 'Adresinizden gelen istekler engellendi.';

  @override
  String get errorCertificateAuthority =>
      'Bu cihaz, bu adresin sertifikasını veren makama güvenmiyor, bu yüzden uygulama bağlanmaz.';

  @override
  String get errorCertificateExpired =>
      'Bu adresin sertifikasının süresi dolmuş veya henüz başlamamış, bu yüzden uygulama bağlanmaz.';

  @override
  String get errorCertificateManaged =>
      'Kuruluşunuzun kendi sertifika makamı varsa yöneticisi bunu cihaz yönetiminde NeoPBX için ekler.';

  @override
  String get errorCertificateName => 'Bu adresteki sertifika başka bir sunucuya ait, bu yüzden uygulama bağlanmaz.';

  @override
  String get errorNetwork => 'Sunucuya ulaşılamadı. Bağlantınızı kontrol edip yeniden deneyin.';

  @override
  String get errorNoPermission => 'Bunu yapma izniniz yok. Bir yöneticiye başvurun.';

  @override
  String get errorRateLimited => 'Çok fazla istek. Biraz bekleyip tekrar deneyin.';

  @override
  String get errorServer => 'Sunucuda bir hata oluştu. Tekrar dene.';

  @override
  String get errorTryAgain => 'Tekrar dene';

  @override
  String get faxActionFailed => 'Bu işe yaramadı. Yeniden dene.';

  @override
  String get faxAllBoxes => 'Tümü';

  @override
  String get faxAnswer => 'Faksla yanıtla';

  @override
  String get faxApiNoExtension => 'Faks göndermek için bir dahili hatta ihtiyacın var.';

  @override
  String get faxApiNumberNotAllowed =>
      'Dahili hattın bu numarayı arayamaz, bu yüzden numara senden faks da alamaz. Bir yöneticiye sor.';

  @override
  String get faxApiNumberUnreachable =>
      'Hiçbir hat bu numaraya ulaşmıyor. Numarayı kontrol et ya da bir yöneticiye sor.';

  @override
  String get faxApiPagesBusy => 'Sunucu şu anda çok sayıda faks sayfası çiziyor. Birkaç saniye sonra yeniden dene.';

  @override
  String get faxApiRecipientEmergency => 'Fakslar asla acil durum numaralarına gitmez. Numarayı ara.';

  @override
  String get faxApiRecipientHelpLine => 'Fakslar asla yardım hatlarına gitmez. Numarayı ara.';

  @override
  String get faxApiRecipientInternal => 'Bu dahili numara bir faks kutusu değil. Bir faks numarası gir.';

  @override
  String get faxApiRecipientOwnBox => 'Bu, kutunun kendi numarası. Alıcının faks numarasını gir.';

  @override
  String get faxBack => 'Fakslara dön';

  @override
  String get faxCall => 'Ara';

  @override
  String faxCancelMessage(String name) {
    return '$name alıcısına faks gönderilmez. Gönderilmiş sayfalar alıcıda kalır.';
  }

  @override
  String get faxCancelTitle => 'Bu faks durdurulsun mu?';

  @override
  String get faxCancelled => 'Faks durduruldu.';

  @override
  String get faxCover => 'Kapak sayfası';

  @override
  String get faxDelete => 'Sil';

  @override
  String get faxDeleteAsk => 'Sil…';

  @override
  String get faxDeleteMessage => 'Faks bu kutuyu okuyan herkes için kaldırılır.';

  @override
  String faxDeleteTitle(String name) {
    return '$name ile faks silinsin mi?';
  }

  @override
  String get faxDeleted => 'Faks silindi.';

  @override
  String get faxDocuments => 'Belgeler';

  @override
  String get faxDownloadPdf => 'PDF olarak indir';

  @override
  String get faxErrorBarred => 'Bu dahili hat numarayı arayamaz.';

  @override
  String get faxErrorBlocked => 'Numara engellendi.';

  @override
  String get faxErrorBusy => 'Hat meşguldü.';

  @override
  String get faxErrorCallLimit => 'Gönderenin dahilisinin bir arama sınırına ulaşıldı.';

  @override
  String get faxErrorCancelled => 'Faks iptal edildi.';

  @override
  String get faxErrorDocumentError => 'Faks belgesi okunamadı.';

  @override
  String get faxErrorFailed => 'Faks başarısız oldu.';

  @override
  String get faxErrorFaxFailed => 'Faks makineleri faksı tamamlayamadı.';

  @override
  String get faxErrorHungUp => 'Karşı taraf faks sırasında kapattı.';

  @override
  String get faxErrorIncomplete => 'Sayfaların hepsi ulaşmadı.';

  @override
  String get faxErrorInterrupted => 'Faks sürerken sunucu yeniden başladı.';

  @override
  String faxErrorLineDropped(String page) {
    return 'Hat $page. sayfada koptu.';
  }

  @override
  String get faxErrorMaybeSent =>
      'Bu faks sırasında sunucu yeniden başladı, bu yüzden alıcıya ulaşmış olabilir. Yeniden göndermeden önce alıcıya sorun.';

  @override
  String get faxErrorNegotiationFailed => 'Faks cihazları nasıl gönderileceğinde anlaşamadı.';

  @override
  String get faxErrorNoAnswer => 'Kimse cevap vermedi.';

  @override
  String get faxErrorNoExtension => 'Gönderenin dahili hattı yok.';

  @override
  String get faxErrorNoPages => 'Hiçbir sayfa ulaşmadı.';

  @override
  String get faxErrorNoRoute => 'Bu numarayı kapsayan bir giden kuralı yok.';

  @override
  String get faxErrorNotAFax => 'Numarada faks cihazı yanıt vermedi.';

  @override
  String get faxErrorRecipientInvalid => 'Bu numaraya faks gönderilemez.';

  @override
  String get faxErrorRefused => 'Bu numaraya yapılan aramalar reddediliyor.';

  @override
  String get faxErrorSenderLeft => 'Gönderen artık bu kutudan gönderemez.';

  @override
  String get faxErrorTimeout => 'Faks çok uzun sürdü.';

  @override
  String get faxErrorTooLarge => 'Faks saklanamayacak kadar büyüktü.';

  @override
  String get faxErrorTransmissionFailed => 'Sayfalar düzgün iletilemedi.';

  @override
  String get faxErrorTrunksFailed => 'Hiçbir trunk aramayı alamadı.';

  @override
  String get faxErrorUnavailable => 'Numaraya ulaşılamadı.';

  @override
  String get faxErrorUnknownNumber => 'Numara yok.';

  @override
  String faxFileDown(String name) {
    return '$name öğesini aşağı taşı';
  }

  @override
  String faxFileRemove(String name) {
    return '$name kaldır';
  }

  @override
  String faxFileUp(String name) {
    return '$name yukarı taşı';
  }

  @override
  String get faxFiles => 'Dosyalar';

  @override
  String get faxForward => 'E-postayla ilet…';

  @override
  String faxForwardDomains(String domains) {
    return 'Yalnızca şu alan adlarındaki adresler: $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'ad@example.com';

  @override
  String get faxForwardSend => 'İlet';

  @override
  String get faxForwardTitle => 'E-postayla ilet';

  @override
  String get faxForwardTo => 'Alıcı';

  @override
  String get faxForwardedOne => 'Faks e-postayla gidiyor.';

  @override
  String get faxFrom => 'Gönderen';

  @override
  String get faxLeftMinute => 'yaklaşık 1 dakika kaldı';

  @override
  String faxLeftMinutes(String count) {
    return 'yaklaşık $count dakika kaldı';
  }

  @override
  String get faxLeftSeconds => 'birkaç saniye kaldı';

  @override
  String get faxLeftUnderMinute => 'bir dakikadan az kaldı';

  @override
  String get faxLoadFailed => 'Fakslar yüklenemedi.';

  @override
  String get faxMarkUnread => 'Okunmadı olarak işaretle';

  @override
  String faxMore(String name) {
    return '$name faksı için diğer';
  }

  @override
  String get faxMyBox => 'Kişisel';

  @override
  String get faxNew => 'Yeni faks';

  @override
  String get faxNewTo => 'Bu numaraya yeni faks';

  @override
  String get faxNoBoxText => 'Bir yöneticiden faks kutusu iste.';

  @override
  String get faxNoBoxTitle => 'Faks kutusu yok';

  @override
  String get faxNoCamera => 'Bu cihazda tarama için kamera yok.';

  @override
  String get faxNoPictures => 'Bu sunucu sayfaları gösteremiyor. Faksı okumak için PDF\'yi indir.';

  @override
  String get faxNone => 'Henüz faks yok.';

  @override
  String get faxNoneFound => 'Eşleşen faks yok.';

  @override
  String get faxNote => 'Kapak sayfasındaki not';

  @override
  String get faxNotePlaceholder => 'Alıcıya bir not';

  @override
  String faxNotifyFailed(String name, String reason) {
    return '$name kişisine faks gönderilmedi. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return '$name kişisine faks gitti.';
  }

  @override
  String faxPage(String page) {
    return 'Sayfa $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Sayfa $page/$pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count sayfa';
  }

  @override
  String faxPagesOther(String count) {
    return '$count sayfa';
  }

  @override
  String get faxPagesStrip => 'Sayfalar';

  @override
  String get faxPhotos => 'Fotoğraflar';

  @override
  String get faxPreview => 'Alıcının aldığı haliyle sayfalar';

  @override
  String get faxPreviewEmpty => 'Sayfaları görmek için bir belge ya da kapak sayfası ekle.';

  @override
  String get faxPreviewLoading => 'Sayfalar hazırlanıyor';

  @override
  String get faxPreviewTo => 'Başlamak için bir faks numarası ya da ad yaz.';

  @override
  String get faxPrint => 'Yazdır';

  @override
  String get faxPrintAgain => 'Yeniden yazdır';

  @override
  String faxPrintCancelled(String printer) {
    return 'Yazdırılmadı: $printer kaldırıldı.';
  }

  @override
  String get faxPrintElsewhere => 'Başka yazıcıda yazdır';

  @override
  String get faxPrintElsewhereNone => 'Hazır başka yazıcı yok.';

  @override
  String faxPrintFailed(String printer) {
    return '$printer üzerinde yazdırılmadı.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return '$printer üzerinde yazdırıldı.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return '$printer üzerinde yazdırılıyor.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return '$printer üzerinde zaten yazdırılmış olabilir. Yeniden yazdırmadan önce orada kontrol et.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return '$printer bekleniyor.';
  }

  @override
  String get faxPrintoutsDiscard => 'At';

  @override
  String get faxPrintoutsDiscardMessage => 'Bu bilgisayardan silinirler. Göndermek için yeniden yazdırın.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Bekleyen çıktı atılsın mı?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Bekleyen $count çıktı atılsın mı?';
  }

  @override
  String get faxPrintoutsJoin => 'Sayfalarını bu fakse ekle';

  @override
  String faxPrintoutsMoreOne(String count) {
    return '$count çıktı daha bekliyor';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return '$count çıktı daha bekliyor';
  }

  @override
  String get faxPrintoutsOpen => 'Aç';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count çıktı $time saatinden beri bekliyor';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count çıktı $time saatinden beri bekliyor';
  }

  @override
  String get faxProgressConnected => 'Bağlandı';

  @override
  String get faxProgressDialling => 'Aranıyor';

  @override
  String faxProgressFailed(String reason) {
    return 'Gönderilmedi. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Alınamadı. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Sayfa $page alınıyor, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, $time itibarıyla yeniden denenecek ($attempt/$attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Sayfa $page/$pages gönderiliyor, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Sayfa $page/$pages gönderiliyor';
  }

  @override
  String get faxProgressWaiting => 'Gönderilmeyi bekliyor';

  @override
  String get faxReasonBusy => 'Meşgul';

  @override
  String get faxReasonCallLimit => 'Arama sınırına ulaşıldı';

  @override
  String get faxReasonFailed => 'Başarısız';

  @override
  String get faxReasonFaxFailed => 'Faks cihazları anlaşamadı';

  @override
  String get faxReasonHungUp => 'Karşı taraf kapattı';

  @override
  String get faxReasonNoAnswer => 'Yanıt yok';

  @override
  String get faxReasonTimeout => 'Çok uzun sürdü';

  @override
  String get faxReasonTrunksFailed => 'Boş hat yok';

  @override
  String get faxReasonUnavailable => 'Ulaşılamıyor';

  @override
  String get faxReceived => 'alındı';

  @override
  String get faxRefuseCorrupt => 'Bir dosya okunamıyor. Aç, PDF olarak yeniden kaydet ve yeniden ekle.';

  @override
  String get faxRefuseFailed => 'Faks hazırlanamıyor. Biraz sonra yeniden dene.';

  @override
  String get faxRefuseNoExtension => 'Faks göndermek için bir dahili hat gerekir. Bir yöneticiden iste.';

  @override
  String get faxRefuseNumber => 'Bu bir faks numarası değil. Kontrol et ve yeniden yaz.';

  @override
  String get faxRefusePdf =>
      'Bu sunucu PDF okuyamıyor. Sayfaları resim olarak ekle ya da bir yöneticiden poppler-utils kurmasını iste.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'Dosyalar $size boyutundan büyük. Bazılarını çıkar ya da daha düşük çözünürlükte tara.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Bir faks en fazla $pages sayfadır. Sayfa çıkar ya da iki faks gönder.';
  }

  @override
  String get faxRefuseUnsupported => 'Bu dosya PDF ya da resim değil. PDF olarak kaydet ve yeniden ekle.';

  @override
  String get faxRetried => 'Faks yeniden gönderiliyor.';

  @override
  String get faxScan => 'Tara';

  @override
  String get faxScanAgain => 'Yeniden çek';

  @override
  String get faxScanCrop => 'Köşeleri sayfanın kenarlarına sürükle.';

  @override
  String faxScanName(String page) {
    return 'Tarama $page';
  }

  @override
  String get faxScanUse => 'Sayfayı kullan';

  @override
  String get faxSearch => 'Fakslarda ara';

  @override
  String get faxSearchPlaceholder => 'Ad, numara ya da konu';

  @override
  String get faxSend => 'Faks gönder';

  @override
  String get faxSendAgain => 'Yeniden gönder';

  @override
  String get faxSendNow => 'Gönder';

  @override
  String faxSendPagesOne(String count) {
    return '$count sayfa gönder';
  }

  @override
  String faxSendPagesOther(String count) {
    return '$count sayfa gönder';
  }

  @override
  String get faxSent => 'gönderildi';

  @override
  String get faxShare => 'PDF paylaş';

  @override
  String get faxStageDone => 'Tamam';

  @override
  String get faxStatusCancelled => 'İptal edildi';

  @override
  String get faxStop => 'Faksı durdur';

  @override
  String get faxSwitch => 'Sesli mesaj veya faks';

  @override
  String faxTabNew(String count) {
    return 'Sesli mesaj ve faks, $count yeni';
  }

  @override
  String get faxTo => 'Alıcı';

  @override
  String get faxToChange => 'Başka alıcı seç';

  @override
  String get faxToPlaceholder => 'Faks numarası ya da ad';

  @override
  String get faxUnknownNumber => 'Bilinmeyen numara';

  @override
  String get faxUnread => 'okunmamış';

  @override
  String forwardActiveAll(String number) {
    return 'Tüm çağrılar $number numarasına gidiyor';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Meşgulken gelen çağrılar $number numarasına gidiyor';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Yanıtlanmayan çağrılar $number numarasına gidiyor';
  }

  @override
  String get forwardTurnOff => 'Kapat';

  @override
  String forwardingAllCallers(String when) {
    return '$when: tüm arayanlar';
  }

  @override
  String get forwardingAllCallersShort => 'Tüm arayanlar';

  @override
  String get forwardingBoxUnknown => 'Göremediğin bir posta kutusu';

  @override
  String get forwardingBusyNow => 'Meşgul';

  @override
  String get forwardingCallerPattern => 'Arayanlar';

  @override
  String get forwardingCallerPatternHint =>
      'Bir numara, bir dahili, anonymous veya başında ya da sonunda * olan rakamlar. Tüm arayanlar için boş bırakın.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Arayanlar: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'Yönlendirme bu arada değiştirildi. Artık geçerli durum gösteriliyor; değişikliğini yeniden yap.';

  @override
  String get forwardingChooseBox => 'Bir posta kutusu seç';

  @override
  String get forwardingChooseExtension => 'Bir dahili seçin';

  @override
  String get forwardingColDays => 'Günler';

  @override
  String get forwardingDaysEvery => 'Her gün';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, $from - $to';
  }

  @override
  String get forwardingDaysWeekdays => 'Pazartesiden cumaya';

  @override
  String get forwardingDaysWeekend => 'Hafta sonu';

  @override
  String get forwardingDid => 'Aranan numara';

  @override
  String get forwardingDidHint => 'Yalnızca bu numaraya gelen aramalar. Tüm aramalar için boş bırakın.';

  @override
  String forwardingDidLine(String number) {
    return '$number numarasına';
  }

  @override
  String get forwardingDndNote =>
      'Rahatsız etmeyin hiçbir cihazı çaldırmaz. Aramalar aşağıdaki kuralların söylediği yere gider ya da sona erer. Acil aramadan sonraki bir saat boyunca dışarıdan gelen aramalar yine de çalar, çünkü acil servis geri arıyor olabilir.';

  @override
  String get forwardingDuration => 'Ne kadar süreyle';

  @override
  String get forwardingDurationHint => 'Bu sürenin sonunda durum öncekine döner.';

  @override
  String get forwardingDurationNone => 'Ben değiştirene kadar';

  @override
  String get forwardingExceptionAdd => 'İstisna ekle';

  @override
  String get forwardingExceptionAddTitle => 'İstisna ekle';

  @override
  String get forwardingExceptionDelete => 'Sil';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return '$name istisnası silinsin mi? Aramaları yeniden durum kurallarına uyar.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'İstisnayı sil';

  @override
  String get forwardingExceptionDeleted => 'İstisna silindi.';

  @override
  String get forwardingExceptionDestination => 'Aramaların gideceği yer';

  @override
  String get forwardingExceptionEdit => 'Düzenle';

  @override
  String get forwardingExceptionEditTitle => 'İstisnayı düzenle';

  @override
  String get forwardingExceptionName => 'Ad';

  @override
  String get forwardingExceptionNameHint => 'Yeniden bulmak için, örneğin Hamburg ofisi.';

  @override
  String get forwardingExceptionSave => 'İstisnayı kaydet';

  @override
  String get forwardingExceptionSaved => 'İstisna kaydedildi.';

  @override
  String get forwardingExceptionUnnamed => 'Adsız';

  @override
  String get forwardingExceptionsEmpty => 'İstisna yok. Her arama durum kurallarına uyar.';

  @override
  String get forwardingExceptionsNote =>
      'İstisnalar, durum kurallarından önce bu sırayla gelir. Arayana, numaraya ve saate uyan ilk istisna aramayı alır.';

  @override
  String get forwardingExceptionsTitle => 'İstisnalar';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: dışarıdan arayanlar';
  }

  @override
  String get forwardingFollowHours => 'Durumu çalışma saatleriyle değiştir';

  @override
  String get forwardingFollowHoursHint =>
      'Elle ayarlanan durum, çalışma saatleri bir sonraki kez değişene kadar geçerlidir.';

  @override
  String get forwardingFrom => 'Başlangıç';

  @override
  String get forwardingHoursInvalid => 'İki saati de girin ya da hiçbirini girmeyin; iki saat farklı olsun.';

  @override
  String get forwardingHoursNote =>
      'Gün seçilmezse her gün geçerlidir. Saat girilmezse tüm gün geçerlidir. Saatler departmanın saat dilimindedir.';

  @override
  String get forwardingHoursTitle => 'Günler ve saatler';

  @override
  String get forwardingIgnoreRingGroups => 'Beni çalma grubu aramalarının dışında tut';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: bu santralden arayanlar';
  }

  @override
  String get forwardingLoadFailed => 'Bu yüklenemedi.';

  @override
  String get forwardingMessage => 'Mesaj';

  @override
  String get forwardingMessageHint => 'Diğerleri bunu durumunuzun yanında görür, örneğin Saat 14\'te dönerim.';

  @override
  String get forwardingMobileConfirm => 'Cep telefonunda aramaları 1 ile kabul et';

  @override
  String get forwardingMobileConfirmHint =>
      'Cep telefonu bir ton duyar ve aramayı 1 ile alır. Cep telefonunun sesli mesajı açarsa arama cevapsız sayılır.';

  @override
  String get forwardingMobileNumber => 'Cep telefonu numarası';

  @override
  String get forwardingMobileNumberHint =>
      'Cep telefonum\'un aradığı numara. Arama, sizin yaptığınız bir arama gibi, arama kısıtlamanızla çıkar.';

  @override
  String get forwardingMobileTitle => 'Cep telefonum';

  @override
  String get forwardingMultipleCalls => 'Görüşme sırasında başka aramaları kabul et';

  @override
  String get forwardingMultipleCallsHint => 'Kapalı: görüşmedeyken yeni aramalar meşgul kuralına uyar.';

  @override
  String get forwardingNameCustom1 => 'Birinci özel durumun adı';

  @override
  String get forwardingNameCustom2 => 'İkinci özel durumun adı';

  @override
  String get forwardingNamesNote => 'İki özel durum için kendi adlarınız. Boş bırakılırsa santralin adı kullanılır.';

  @override
  String get forwardingNamesTitle => 'Durum adları';

  @override
  String get forwardingNoExtension =>
      'Hesabınızın dahilisi yok, bu yüzden durumu ve yönlendirmesi de yok. Bir yöneticiden isteyin.';

  @override
  String get forwardingOfficeHoursTitle => 'Çalışma saatleri';

  @override
  String get forwardingPickPlace => 'Bir hedef seçin';

  @override
  String get forwardingPush => 'Gelen aramaları uygulamalara bildir';

  @override
  String get forwardingQueues => 'Kuyruklar';

  @override
  String get forwardingQueuesHint =>
      'Bu durumun kuyruk girişlerine ne yaptığı. Çıkış seni kuyruklardan çıkarır ve çıkış yapmayan bir durum seçtiğinde yeniden giriş yaptırır.';

  @override
  String get forwardingQueuesKeep => 'Olduğu gibi bırak';

  @override
  String get forwardingQueuesLogIn => 'Kuyruklarıma giriş yap';

  @override
  String get forwardingQueuesLogOut => 'Kuyruklarımdan çıkış yap';

  @override
  String get forwardingRebound => 'Orada kimse açmazsa burada yeniden çaldır';

  @override
  String get forwardingRingDevices => 'Cihazlarımı çaldır';

  @override
  String get forwardingRingDevicesHint => 'Kapalıyken her arama hemen cevap yok kuralına gider.';

  @override
  String get forwardingRingMobile => 'Cep telefonumu da aynı anda çaldır';

  @override
  String get forwardingRingMobileHint => 'Aşağıda bir cep telefonu numarası gerekir.';

  @override
  String get forwardingRingSeconds => 'Saniye cinsinden çalma süresi';

  @override
  String get forwardingRingSecondsHint =>
      'Bir arama cevapsız sayılmadan önce cihazların ne kadar çaldığı. 0, dahilinin çalma süresini kullanır.';

  @override
  String get forwardingRingSecondsInvalid => 'Çalma süresi 0 ya da 5 ile 600 saniye arasıdır.';

  @override
  String get forwardingRulesNote =>
      'Bir durum seçin ve aramalarının nereye gideceğini belirtin. Bu santralden ve dışarıdan arayanlar farklı yerlere gidebilir.';

  @override
  String get forwardingRulesTitle => 'Duruma göre yönlendirme';

  @override
  String get forwardingSameForAll => 'Tüm arayanlar için aynı';

  @override
  String get forwardingSave => 'Yönlendirmeyi kaydet';

  @override
  String get forwardingSaveFailed => 'Yönlendirme kaydedilemedi.';

  @override
  String get forwardingSaved => 'Yönlendirme kaydedildi.';

  @override
  String get forwardingSendTo => 'Aramaları gönder';

  @override
  String get forwardingSkipHolidays => 'Tatil günlerinde değil';

  @override
  String get forwardingStatusCustom1 => 'Öğle arası';

  @override
  String get forwardingStatusCustom2 => 'İş seyahati';

  @override
  String get forwardingTargetBusy => 'Meşgul sinyali';

  @override
  String get forwardingTargetCallFlow => 'Çağrı akışı';

  @override
  String get forwardingTargetExtension => 'Başka bir dahili';

  @override
  String get forwardingTargetExternal => 'Dış numara';

  @override
  String get forwardingTargetFax => 'Faks kutusu';

  @override
  String forwardingTargetIncomplete(String status) {
    return '$status kurallarından birinde dahili veya numara eksik.';
  }

  @override
  String get forwardingTargetMenu => 'Menü';

  @override
  String get forwardingTargetMissing => 'Bir dahili seçin veya bir numara girin.';

  @override
  String get forwardingTargetMyMobile => 'Cep telefonum';

  @override
  String get forwardingTargetNone => 'Hiçbir yere, aramayı bitir';

  @override
  String get forwardingTargetQueue => 'Kuyruk';

  @override
  String get forwardingTargetRingGroup => 'Çalma grubu';

  @override
  String get forwardingTargetUnknown => 'Göremediğin bir hedef';

  @override
  String get forwardingTargetVoicemail => 'Sesli mesaj';

  @override
  String get forwardingTo => 'Bitiş';

  @override
  String forwardingUntilLine(String at, String status) {
    return '$at saatine kadar, sonra $status';
  }

  @override
  String get forwardingWhenBreak => 'Molalarda';

  @override
  String get forwardingWhenBusy => 'Meşgulken';

  @override
  String get forwardingWhenBusyHint => 'Başka arama almadığınızda veya birini reddettiğinizde.';

  @override
  String get forwardingWhenClosed => 'Mesai saatleri dışında';

  @override
  String get forwardingWhenHoliday => 'Tatillerde';

  @override
  String get forwardingWhenNoAnswer => 'Kimse cevap vermezse';

  @override
  String get forwardingWhenNoAnswerHint => 'Çalma süresinden sonra veya hiçbir cihaz çalmıyorsa hemen.';

  @override
  String get forwardingWhenOpen => 'Mesai saatlerinde';

  @override
  String get forwardingWhenTimes => 'Belirli gün ve saatlerde';

  @override
  String get forwardingWhenUnregistered => 'Hiçbir cihaz çevrimiçi değilse';

  @override
  String get forwardingWhenUnregisteredHint =>
      'Telefonlarınızdan, uygulamalarınızdan veya web telefonlarınızdan hiçbiri oturum açmamışsa.';

  @override
  String get hold => 'Beklet';

  @override
  String get keypad => 'Tuş takımı';

  @override
  String get knockAdmit => 'Kabul et';

  @override
  String knockCount(String count) {
    return 'Bekleyen: $count';
  }

  @override
  String get knockDeny => 'Reddet';

  @override
  String get knockFailed => 'Bu işe yaramadı. Yeniden dene.';

  @override
  String get knockJoin => 'Katıl';

  @override
  String knockMore(String count) {
    return '$count kişi daha bekliyor';
  }

  @override
  String get knockNone => 'Şu anda bekleyen kimse yok';

  @override
  String get knockNotice => 'Toplantınızı bekleyen biri var';

  @override
  String get knockPersonal => 'Kişisel oda';

  @override
  String get knockTitle => 'Toplantılarınızı bekleyenler';

  @override
  String get microphone => 'Mikrofon';

  @override
  String get mute => 'Sessiz';

  @override
  String get password => 'Parola';

  @override
  String get phoneDeviceDisabled => 'Bu cihaz aramalar için kapalı. Bir yöneticiden açmasını isteyin.';

  @override
  String get phoneDeviceRemoved => 'Bu cihaz kaldırıldı. Burada arama yapmak ve almak için yeniden bağlanın.';

  @override
  String get phoneNoCalls => 'Şu anda bu cihazda arama yapılamıyor.';

  @override
  String get phoneReplaced => 'Telefon bu uygulamanın başka bir kopyasında açıldı.';

  @override
  String get phoneServerRefused => 'Sunucu bu cihazı kabul etmedi.';

  @override
  String get phoneSetupCopy => 'Bağlantıyı kopyala';

  @override
  String get phoneSetupExpired => 'Kurulum bağlantısının süresi doldu.';

  @override
  String get phoneSetupHide => 'Gizle';

  @override
  String get phoneSetupLink => 'Telefon uygulaması kurulum bağlantısı';

  @override
  String get phoneSetupQr => 'Telefon uygulaması kurulum QR kodu';

  @override
  String get phoneSetupReplace => 'Değiştir';

  @override
  String get phoneSetupScan =>
      'Bu kodu NeoPBX uygulamasında tara. Bağlantı bir kez kullanılır ve beş dakika sonra süresi dolar.';

  @override
  String get phoneSetupShow => 'QR kodunu göster';

  @override
  String get phoneSetupTitle => 'Telefon uygulamasını kur';

  @override
  String get phoneSignInUnreadable =>
      'Uygulama kayıtlı oturumu okuyamıyor. Anahtarlığın kilidini açın veya yeniden oturum açın.';

  @override
  String get pushCheckBattery => 'NeoPBX arka plandayken pil tasarrufu aramaların çalmasını engelleyebilir.';

  @override
  String get pushCheckDoNotDisturb =>
      'Rahatsız Etmeyin aramaları tutuyor. Çaldığını duymak için herkesten gelen aramalara izin ver.';

  @override
  String get pushCheckFullScreen => 'Telefon kilitliyken aramalar ekranı kaplayamaz.';

  @override
  String get pushCheckMicrophone => 'NeoPBX için mikrofon kapalı. Karşı taraf seni duyamaz.';

  @override
  String get pushCheckNotifications => 'NeoPBX için bildirimler kapalı. Uygulama kapalıyken aramalar görünmeyebilir.';

  @override
  String get pushChecksOk => 'Bu telefonda aramaların çalmasını engelleyen bir şey yok.';

  @override
  String get pushChecksText => 'NeoPBX kapalıyken aramaların bu telefona ulaştığını kontrol et.';

  @override
  String get pushChecksTitle => 'Uygulama kapalıyken aramalar';

  @override
  String get pushEndedOffline => 'Bu telefon çevrimdışıyken arama sona erdi.';

  @override
  String get pushNewFax => 'Yeni faks';

  @override
  String get pushNewVoicemail => 'Yeni sesli mesaj';

  @override
  String get pushOnlyWhileOpen =>
      'Bu sürümde anlık bildirim hizmeti yok, bu yüzden aramalar yalnızca NeoPBX açıkken gelir.';

  @override
  String get pushProvisionalCaller => 'NeoPBX araması';

  @override
  String get pushTestButton => 'Bu telefona test araması gönder';

  @override
  String get pushTestCallName => 'NeoPBX test araması';

  @override
  String get pushTestLost =>
      'Test araması telefon sisteminden çıktı ama bu telefona ulaşmadı. Yukarıdaki maddeleri kontrol et.';

  @override
  String get pushTestRang => 'Test araması bu telefonda çaldı.';

  @override
  String get pushTestRefused =>
      'Anlık bildirim hizmeti test aramasını reddetti. Yöneticinden bildirim aktarıcısını kontrol etmesini iste.';

  @override
  String get pushTestSent => 'Şimdi uygulamayı kapat veya telefonu kilitle. Test araması 10 saniye içinde çalar.';

  @override
  String get pushTestUnknown => 'Telefon sistemi test aramasına ne olduğunu söyleyemiyor.';

  @override
  String get pushTestWaiting => 'Test araması yolda.';

  @override
  String get queuesActionFailed => 'Bu olmadı. Yeniden deneyin.';

  @override
  String get queuesEndBreak => 'Molayı bitir';

  @override
  String get queuesLogInAll => 'Hepsinde oturum aç';

  @override
  String get queuesLogOutAll => 'Hepsinden çık';

  @override
  String get queuesLoggedIn => 'Oturum açık';

  @override
  String queuesLoggedInTo(String name) {
    return '$name oturumu açık';
  }

  @override
  String get queuesMineFailed => 'Kuyruklarınız yüklenemedi.';

  @override
  String get queuesOnBreakSince => 'Mola başlangıcı';

  @override
  String get queuesStateAvailable => 'Boş';

  @override
  String get queuesStateBusy => 'Görüşmede';

  @override
  String get queuesStateLoggedOut => 'Oturum kapalı';

  @override
  String get queuesStateOnBreak => 'Molada';

  @override
  String get queuesStateRinging => 'Çalıyor';

  @override
  String get queuesStateWrapUp => 'Son işlem';

  @override
  String get queuesTakeBreak => 'Mola ver';

  @override
  String get queuesTitle => 'Kuyruklarım';

  @override
  String get readOnlyPage => 'Bu sayfayı görüntüleyebilirsiniz ama değiştiremezsiniz.';

  @override
  String get recentAddContact => 'Kişilere ekle';

  @override
  String get recentAll => 'Tümü';

  @override
  String get recentCallBack => 'Geri ara';

  @override
  String get recentContactsDenied => 'Bu numarayı kaydetmek için telefon ayarlarından kişilere izin verin.';

  @override
  String get recentCopyNumber => 'Numarayı kopyala';

  @override
  String get recentDetailFailed => 'Aramanın ayrıntıları yüklenemedi.';

  @override
  String get recentEarpiece => 'Ahize';

  @override
  String get recentElsewhere => 'Başka biri yanıtladı';

  @override
  String get recentEmptyIncoming => 'Gelen arama yok.';

  @override
  String get recentEmptyMissed => 'Cevapsız arama yok.';

  @override
  String get recentEmptyOutgoing => 'Giden arama yok.';

  @override
  String get recentEmptyText => 'Cihazlarından yaptığın ve aldığın aramalar burada görünür.';

  @override
  String get recentEmptyTitle => 'Henüz arama yok';

  @override
  String get recentFactCall => 'Arama';

  @override
  String get recentFactDevice => 'Cihaz';

  @override
  String get recentFactLength => 'Süre';

  @override
  String get recentFactLine => 'Hat';

  @override
  String get recentFactQuality => 'Kalite';

  @override
  String get recentFactQueue => 'Kuyruk';

  @override
  String get recentFactWhen => 'Ne zaman';

  @override
  String get recentHelpLine => 'Yardım hattı';

  @override
  String get recentHiddenNumber => 'Gizli numara';

  @override
  String get recentIncoming => 'Gelen';

  @override
  String get recentLoadFailed => 'Aramalar yüklenemedi.';

  @override
  String get recentLoadMore => 'Daha fazla yükle';

  @override
  String get recentMissed => 'Cevapsız';

  @override
  String get recentMissedAsFax => 'Cevapsız arama, faks makinesi gibi duyuldu';

  @override
  String get recentNoExtension => 'Hesabınızın henüz bir dahili numarası yok.';

  @override
  String get recentOpenDialPad => 'Tuş takımını aç';

  @override
  String get recentOutgoing => 'Giden';

  @override
  String get recentPause => 'Duraklat';

  @override
  String get recentPlay => 'Oynat';

  @override
  String get recentPlayerFailed => 'Ses çalınamadı.';

  @override
  String get recentPosition => 'Konum';

  @override
  String get recentRecordingForbidden => 'Bu sunucuda kayıtları dinleyemezsiniz.';

  @override
  String get recentRecordingProcessing => 'Kayıt hazırlanıyor.';

  @override
  String get recentRecordingTitle => 'Kayıt';

  @override
  String get recentSavedContact => 'Kişilere kaydedildi';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Konuşmacı $channel';
  }

  @override
  String get recentSummaryTitle => 'Özet';

  @override
  String get recentTranscribe => 'Dök';

  @override
  String get recentTranscriptLoadFailed => 'Döküm yüklenemedi.';

  @override
  String get recentTranscriptNone => 'Döküm yok.';

  @override
  String get recentTranscriptPending => 'Döküm hazırlanıyor.';

  @override
  String get recentTranscriptSilent => 'Kimse konuşmadı.';

  @override
  String get recentTranscriptTitle => 'Döküm';

  @override
  String get record => 'Kaydet';

  @override
  String get recordingsActionFailed => 'Bu olmadı. Tekrar dene.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from – $to';
  }

  @override
  String get recordingsDelete => 'Sil';

  @override
  String get recordingsDeleteConfirm => 'Kayıt sunucudan ve arşivden silinir. Bu geri alınamaz.';

  @override
  String get recordingsDeleteTitle => 'Bu kayıt silinsin mi?';

  @override
  String get recordingsEmpty => 'Henüz hiçbir arama kaydedilmedi.';

  @override
  String get recordingsLoadFailed => 'Kayıtlar yüklenemedi.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: kaydedilmedi';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: $from anından sonra kaydedilmedi';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: $from ile $to arası kaydedilmedi';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: $to anına kadar kaydedilmedi';
  }

  @override
  String get recordingsNotPlayable => 'Bu kaydın çalınacak dosyası yok.';

  @override
  String get recordingsTitle => 'Kayıtlar';

  @override
  String get recoveryCode => 'Kurtarma kodu';

  @override
  String get refresh => 'Yenile';

  @override
  String get retry => 'Yeniden dene';

  @override
  String get save => 'Kaydet';

  @override
  String get sessionsAppHeading => 'Uygulama oturumları';

  @override
  String get sessionsBrowserHeading => 'Tarayıcı oturumları';

  @override
  String get sessionsBrowserWebOnly =>
      'Tarayıcı oturumları yalnızca web konsolunda görüntülenebilir ve sonlandırılabilir.';

  @override
  String get sessionsEmpty => 'Oturum yok.';

  @override
  String get sessionsEnd => 'Sonlandır';

  @override
  String get sessionsEndFailed => 'Oturum sonlandırılamadı.';

  @override
  String get sessionsEndThisPhone =>
      'Bu işlem bu telefonu bu telefon sisteminden çıkarır. Daha sonra tekrar oturum açabilirsin.';

  @override
  String sessionsLastSeen(String time) {
    return 'Son etkinlik: $time';
  }

  @override
  String get sessionsLoadFailed => 'Oturumlar yüklenemedi.';

  @override
  String get sessionsOwnNote => 'Hesabının şu anda nerede oturum açık olduğu.';

  @override
  String get sessionsSignOutEverywhere => 'Her yerden çıkış yap…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Hesabının her oturumu sona erer, bu da dahil. Sonra yeniden oturum açarsın.';

  @override
  String sessionsStartedAt(String date) {
    return 'Oturum açıldı: $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Oturum açıldı: $date, $ip adresinden';
  }

  @override
  String get sessionsTitle => 'Oturumlar';

  @override
  String get sessionsUnknownDevice => 'Bilinmeyen tarayıcı';

  @override
  String get settingsAbout => 'Hakkında';

  @override
  String get settingsAllowNotifications => 'Bildirimlere izin ver';

  @override
  String get settingsAppLock => 'Uygulama kilidi';

  @override
  String get settingsAppLock15m => '15 dakika';

  @override
  String get settingsAppLock1m => '1 dakika';

  @override
  String get settingsAppLock30m => '30 dakika';

  @override
  String get settingsAppLock5m => '5 dakika';

  @override
  String get settingsAppLockAfter => 'Şu süreden sonra kilitle';

  @override
  String get settingsAppLockHint =>
      'Uygulamayı açmayı parmak izi, yüz tanıma veya telefonun ekran kilidiyle kilitler ve uygulama değiştiricide içeriği gizler. Gelen aramalar ve bildirimler görünmeye devam eder.';

  @override
  String get settingsAppLockImmediately => 'Hemen';

  @override
  String get settingsAppLockUnavailable => 'Önce telefon ayarlarından parmak izi, yüz tanıma veya ekran kilidi ayarla.';

  @override
  String get settingsAppLockedReason => 'NeoPBX kilidini aç';

  @override
  String get settingsAppLockedTitle => 'NeoPBX kilitli';

  @override
  String get settingsAppUnlock => 'Kilidi aç';

  @override
  String get settingsAppearance => 'Görünüm';

  @override
  String get settingsCallWaiting => 'Çağrı bekletme';

  @override
  String get settingsCalls => 'Aramalar';

  @override
  String get settingsClose => 'Ayarları kapat';

  @override
  String get settingsDefaultRoute => 'Varsayılan ses yolu';

  @override
  String get settingsDeviceOffline => 'Çevrimdışı';

  @override
  String get settingsDeviceOnline => 'Çevrimiçi';

  @override
  String get settingsDevicesEmpty => 'Kayıtlı cihaz yok.';

  @override
  String get settingsDevicesHeading => 'Kayıtlı cihazlar';

  @override
  String get settingsDevicesNoPermission => 'Bu telefon sistemindeki cihazları yalnızca yöneticiler görebilir.';

  @override
  String get settingsDiagnostics => 'Tanı verilerini kaydet';

  @override
  String get settingsDiagnosticsFailed => 'Tanı dosyası kaydedilemedi.';

  @override
  String get settingsDiagnosticsHint => 'Belirteç, telefon numarası veya ad olmadan bir dosya yazar.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Tanı verileri $path konumuna kaydedildi.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Bir arama sorunlu geçtiyse, hemen ardından bunu kaydedin ve dosyayı telefon sisteminizi yöneten kişiye gönderin.';

  @override
  String get settingsForwarding => 'Yönlendirme';

  @override
  String get settingsForwardingTitle => 'Durum ve yönlendirme';

  @override
  String get settingsGallery => 'Bileşen galerisi';

  @override
  String get settingsInputLevel => 'Giriş seviyesi';

  @override
  String get settingsLanguage => 'Dil';

  @override
  String get settingsLicences => 'Lisanslar';

  @override
  String get settingsLicencesNotices => 'Üçüncü taraf bildirimleri';

  @override
  String get settingsLicencesPackages => 'Paketler';

  @override
  String get settingsMoveDown => 'Aşağı taşı';

  @override
  String get settingsMoveUp => 'Yukarı taşı';

  @override
  String get settingsNoiseDefault => 'Varsayılan olarak gürültü azaltma';

  @override
  String get settingsNotifications => 'Bildirimler';

  @override
  String get settingsNotifyCalls => 'Gelen aramalar';

  @override
  String get settingsNotifyFax => 'Fakslar';

  @override
  String get settingsNotifyHidePreview => 'Göndereni ve mesaj metnini gizle';

  @override
  String get settingsNotifyHidePreviewHint => 'Hızlı yanıt olmadan yalnızca NeoPBX ve Yeni mesaj gösterir.';

  @override
  String get settingsNotifyMeetings => 'Toplantılar';

  @override
  String get settingsNotifyMessages => 'Mesajlar';

  @override
  String get settingsNotifyMissed => 'Cevapsız aramalar';

  @override
  String get settingsNotifyOngoing => 'Devam eden aramalar';

  @override
  String get settingsNotifyPermissionOff => 'Bildirimler telefon ayarlarında kapalı.';

  @override
  String get settingsNotifyVoicemail => 'Sesli mesaj';

  @override
  String get settingsOpenPhoneSettings => 'Telefon ayarlarını aç';

  @override
  String get settingsPermissionDefault => 'Henüz sorulmadı';

  @override
  String get settingsPermissionDenied => 'Engellendi';

  @override
  String get settingsPermissionGranted => 'İzin verildi';

  @override
  String get settingsPhoneCallList => 'Aramaları telefonun kendi arama listesinde göster';

  @override
  String get settingsPhoneSystemActive => 'Tuş takımı buradan arar';

  @override
  String get settingsPhoneSystemName => 'Bu telefondaki ad';

  @override
  String get settingsPhoneSystemRename => 'Yeniden adlandır';

  @override
  String get settingsPhoneSystemRenameTitle => 'Telefon sistemini yeniden adlandır';

  @override
  String get settingsPlayTone => 'Zil sesini çal';

  @override
  String get settingsRemove => 'Bu telefondan kaldır';

  @override
  String get settingsRemoveEmergency => 'Bir acil arama sürüyor. Önce aramayı kapatın.';

  @override
  String get settingsRemoveText =>
      'Uygulama oturumu kapatır ve bu telefon sistemini unutur. Daha sonra yeniden ekleyebilirsin.';

  @override
  String settingsRemoveTitle(String name) {
    return '$name kaldırılsın mı?';
  }

  @override
  String get settingsRingTone => 'Zil sesi';

  @override
  String get settingsRingToneSystem => 'Telefonun varsayılanı';

  @override
  String get settingsRouteBluetooth => 'Bluetooth veya kulaklık';

  @override
  String get settingsRouteEarpiece => 'Telefon';

  @override
  String get settingsRouteSpeaker => 'Hoparlör';

  @override
  String get settingsRunSetup => 'Kurulumu yeniden çalıştır';

  @override
  String get settingsSameAsPhone => 'Telefonla aynı';

  @override
  String get settingsSecurity => 'Güvenlik';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: sunucu $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: sürüm kullanılamıyor';
  }

  @override
  String get settingsSessionsAndDevices => 'Oturumlar ve cihazlar';

  @override
  String get settingsSessionsThisPhone => 'Bu telefon';

  @override
  String get settingsSignInAgain => 'Yeniden oturum aç';

  @override
  String get settingsSignOutAfterCall => 'Arama bitince oturum kapanır.';

  @override
  String get settingsSignOutNotDeleted =>
      'Oturum kapatıldı. Kayıtlı oturum açma bilgisi bu cihazdan henüz silinemedi. NeoPBX yeniden deneyecek.';

  @override
  String get settingsSignOutPhone => 'Bu telefondan çıkış yap';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Tekrar giriş yapana kadar bu telefonda $name üzerinden arama almayacaksın.';
  }

  @override
  String get settingsSmartPaste => 'Akıllı yapıştırma';

  @override
  String get settingsSmartPasteHint => 'Panoda telefon numarası olduğunda aramayı veya yapıştırmayı öner.';

  @override
  String get settingsStaySignedIn => 'Oturumu açık tut';

  @override
  String get settingsStopTest => 'Durdur';

  @override
  String get settingsTestMic => 'Mikrofonu test et';

  @override
  String get settingsTestSpeaker => 'Test sesi çal';

  @override
  String get settingsTitle => 'Ayarlar';

  @override
  String get settingsToneBright => 'Parlak';

  @override
  String get settingsToneChord => 'Akor';

  @override
  String get settingsToneClassic => 'Klasik';

  @override
  String get settingsToneSoft => 'Yumuşak';

  @override
  String settingsVersion(String version) {
    return 'Sürüm $version';
  }

  @override
  String get settingsVibration => 'Titreşim';

  @override
  String get setupAudioText => 'Bir şey söyle. Mikrofon seni duyduğunda çubuk hareket eder.';

  @override
  String get setupAudioTitle => 'Sesini test et';

  @override
  String get setupMicAllow => 'Mikrofona izin ver';

  @override
  String get setupMicAllowed => 'Mikrofon izni verildi.';

  @override
  String get setupMicText =>
      'NeoPBX arama yapmak ve yanıtlamak için mikrofona ihtiyaç duyar. Ses yalnızca görüşme sırasında gönderilir.';

  @override
  String get setupNotificationsAllowed => 'Bildirim izni verildi.';

  @override
  String get setupNotificationsText =>
      'NeoPBX gelen aramaları, mesajları ve sesli mesajları bildirmek için bildirimleri kullanır.';

  @override
  String get setupPlayTestSound => 'Test sesi çal';

  @override
  String get setupSkip => 'Atla';

  @override
  String get setupStart => 'Başla';

  @override
  String setupStep(String current, String total) {
    return 'Adım $current / $total';
  }

  @override
  String get setupSystemText =>
      'Tuş takımından yapılan aramalar bu telefon sisteminden geçer. Daha sonra Ayarlar bölümünden başka bir tane ekleyebilirsin.';

  @override
  String get setupSystemTitle => 'Telefon sistemini seç';

  @override
  String get signIn => 'Oturum aç';

  @override
  String get signInAddressNotAllowed => 'Bu telefon sistemine adresinden ulaşılamıyor.';

  @override
  String get signInCode => 'Kod';

  @override
  String get signInCodeText => 'Kimlik doğrulama uygulamanı aç ve bu telefon sistemi için gösterdiği altı haneyi gir.';

  @override
  String get signInCodeTitle => 'Kodu gir';

  @override
  String get signInEnrolAccountNote =>
      'Devam etmeden önce bu telefon sistemine güvendiğinden emin ol. Bu telefon, kodu oluşturan hesapta oturum açar.';

  @override
  String get signInEnrolCameraDenied =>
      'QR kod taramak için telefon ayarlarından kamera izni ver veya bunun yerine bir kurulum dosyası içe aktar.';

  @override
  String get signInEnrolCameraUnavailable =>
      'Bu cihazda kullanılabilir kamera yok. Bunun yerine bir kurulum dosyası içe aktar.';

  @override
  String get signInEnrolConfirm => 'Bu telefon sisteminde oturum aç';

  @override
  String get signInEnrolExpired =>
      'Bu kurulum kodunun süresi doldu veya zaten kullanıldı. Web konsolunda yenisini oluştur ve tekrar dene.';

  @override
  String get signInEnrolInvalid => 'Bu kurulum kodu veya dosyası geçerli değil.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Bu telefonda bu telefon sistemi için zaten $account var. Devam etmek o oturumu değiştirir.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Telefon sistemi: $host';
  }

  @override
  String get signInEnrolTitle => 'Kurulumu onayla';

  @override
  String get signInErrorUnknown => 'Bir şeyler ters gitti. Yeniden dene.';

  @override
  String get signInImportFile => 'Kurulum dosyası içe aktar';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Hesap: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Bu kod çalışmıyor. Kodu sana veren kişiden yenisini iste.';

  @override
  String get signInInviteNeedsBrowser =>
      'Bu telefon sistemi, bu uygulamanın kuramadığı ikinci bir faktör istiyor. Parolanı seçmek için bağlantıyı bir tarayıcıda aç, sonra burada oturum aç.';

  @override
  String get signInInviteNote =>
      'Yalnızca bu sensen ve bu telefon sistemine güveniyorsan devam et. Sonra nasıl oturum açacağını seçersin.';

  @override
  String get signInInviteTitle => 'Davetin';

  @override
  String get signInMustEnrol =>
      'Telefon sistemin önce ikinci bir faktör istiyor. Web konsolunda kur, sonra burada oturum aç.';

  @override
  String get signInNoKeyring =>
      'Bu bilgisayarda oturum açma bilgini güvenle saklayacak bir anahtarlık yok. GNOME Keyring veya KWallet\'ı kur ve yeniden dene.';

  @override
  String get signInNoMethods => 'Bu telefon sistemi bu uygulama için bir oturum açma yöntemi sunmuyor.';

  @override
  String get signInOtherAddress => 'Başka bir adres kullan';

  @override
  String get signInPasskey => 'Geçiş anahtarıyla oturum aç';

  @override
  String get signInPasskeyFailed => 'Geçiş anahtarıyla oturum açma çalışmadı.';

  @override
  String get signInPasskeyNone => 'Bu telefonda bu telefon sistemi için geçiş anahtarı bulunamadı.';

  @override
  String signInPresetServer(String host) {
    return 'Bu sunucuyu yöneticiniz belirledi: $host';
  }

  @override
  String signInProvider(String name) {
    return '$name ile oturum aç';
  }

  @override
  String signInProviderFailed(String name) {
    return '$name ile oturum açma tamamlanmadı.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Bu telefon sistemi uygulamada henüz $name ile oturum açamıyor. Parolanla oturum aç veya yöneticine sor.';
  }

  @override
  String get signInRecoverySaved => 'Kaydettim';

  @override
  String get signInRecoveryText =>
      'Bu telefonu kaybedersen her kod seni bir kez oturum açtırır. Onları güvenli bir yerde sakla. Onları yalnızca şimdi görürsün.';

  @override
  String get signInRecoveryTitle => 'Kurtarma kodlarını kaydet';

  @override
  String get signInScanQr => 'QR kodu tara';

  @override
  String get signInSessionAfterCall => 'Oturumunuz sona erdi. Bu aramadan sonra yeniden oturum açın.';

  @override
  String get signInSessionEnded => 'Oturumun sunucuda sona erdiği için tekrar oturum açman gerekiyor.';

  @override
  String get signInSessionMigrated => 'Uygulama oturum açma yöntemini güncellediği için tekrar oturum açman gerekiyor.';

  @override
  String get signInSessionNotSaved =>
      'Yeni oturum açma bu cihaza kaydedilemedi. Cihazın veya anahtar zincirinin kilidini aç, depolama alanını kontrol et, sonra yeniden oturum aç.';

  @override
  String get signInSessionReused =>
      'Bu oturum açmanın eski bir kopyası kullanıldı, bu yüzden güvenlik için sonlandırıldı. Yeniden oturum aç ve Oturumlar bölümünde tanımadığın cihaz olup olmadığına bak.';

  @override
  String get signInSessionUnknown => 'Bu telefon sistemi artık bu oturum açmayı tanımıyor. Yeniden oturum aç.';

  @override
  String get signInSetupNewPassword => 'Yeni parola';

  @override
  String get signInSetupPasskey => 'Bu telefonda geçiş anahtarı kullan';

  @override
  String get signInSetupPasswordMismatch => 'İki parola farklı.';

  @override
  String get signInSetupRepeatPassword => 'Parolayı tekrarla';

  @override
  String get signInSetupSavePassword => 'Parolayı kaydet';

  @override
  String get signInSetupText => 'Bundan sonra bununla oturum açarsın. Başka kimse, yöneticin de bunu öğrenmez.';

  @override
  String get signInSetupTitle => 'Nasıl oturum açacağını seç';

  @override
  String signInTitle(String name) {
    return '$name sistemine oturum aç';
  }

  @override
  String get signInUseAppCode => 'Uygulamadaki kodu kullan';

  @override
  String get signInUseRecovery => 'Kurtarma kodu kullan';

  @override
  String get signOut => 'Oturumu kapat';

  @override
  String get speaker => 'Hoparlör';

  @override
  String get speechMakeTranscript => 'Dök';

  @override
  String get speechMakeTranscriptAgain => 'Yeniden dök';

  @override
  String get speechSummaryPending => 'Özet yazılıyor.';

  @override
  String get speechSummaryTitle => 'Özet';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Döküm yok: $reason';
  }

  @override
  String get speechTranscriptPending => 'Döküm hazırlanıyor.';

  @override
  String get speechTranscriptSilent => 'Kimse konuşmadı.';

  @override
  String get speechTranscriptTitle => 'Döküm';

  @override
  String get statusActive => 'Etkin';

  @override
  String get statusAvailable => 'Müsait';

  @override
  String get statusAvailableDetail => 'Aramalar tüm cihazlarında çalar';

  @override
  String get statusAway => 'Uzakta';

  @override
  String get statusAwayDetail => 'Aramalar yine çalar, ekip uzakta olduğunu görür';

  @override
  String statusChange(String status) {
    return 'Durumun: $status. Durumu değiştir';
  }

  @override
  String get statusClear => 'Durumu temizle';

  @override
  String get statusCustomTime => 'Saat seç';

  @override
  String get statusDnd => 'Rahatsız etmeyin';

  @override
  String get statusDndDetail => 'Aramalar sesli mesaja gider';

  @override
  String get statusDuration1h => '1 saat';

  @override
  String get statusDuration2h => '2 saat';

  @override
  String get statusDuration30m => '30 dakika';

  @override
  String get statusDuration4h => '4 saat';

  @override
  String get statusDuration8h => '8 saat';

  @override
  String get statusNoRingDetail => 'Aramalar cihazlarında çalmaz';

  @override
  String get statusRevertTo => 'Sonra şuna dön';

  @override
  String get statusSave => 'Kaydet';

  @override
  String get statusTitle => 'Durumun';

  @override
  String statusUntilShort(String time) {
    return '$time saatine kadar';
  }

  @override
  String get stayChannel => 'Bağlantı';

  @override
  String get stayConnecting => 'Bağlanıyor';

  @override
  String stayMissed(String time) {
    return 'NeoPBX durdurulmuştu. Aramalar şu zamandan beri çalmadı: $time.';
  }

  @override
  String get stayOffline => 'Aramalar şu anda çalmıyor';

  @override
  String get stayOpenAgain => 'Yeniden bağlanmak için NeoPBX\'i aç.';

  @override
  String get stayReady => 'Aramalara hazır';

  @override
  String get staySetting => 'Aramalar için bağlı kal';

  @override
  String get staySettingText =>
      'Bu uygulamanın push hizmeti yok, bu yüzden kapalıyken de çalmak için bağlı kalır. Bu pil harcar.';

  @override
  String staySystemsAway(String names) {
    return '$names ile bağlantı yok';
  }

  @override
  String get stepUpCode => 'Uygulamandaki kod';

  @override
  String get stepUpCodeHint => 'Ya da kurtarma kodlarından biri.';

  @override
  String get stepUpCodeRequired => 'Kodu gir.';

  @override
  String get stepUpConfirm => 'Onayla';

  @override
  String get stepUpFailed => 'Parola veya kod yanlış.';

  @override
  String get stepUpMessage => 'Bu değişiklik için parolan yeniden gerekiyor.';

  @override
  String get stepUpPasskey => 'Geçiş anahtarı kullan';

  @override
  String get stepUpPasskeyFailed => 'Olmadı. PIN\'siz bir güvenlik anahtarı parolanızı da ister.';

  @override
  String get stepUpPassword => 'Parolan';

  @override
  String get stepUpPasswordRequired => 'Parolanı gir.';

  @override
  String stepUpProvider(String name) {
    return '$name üzerinde sen olduğunu onayla. Bu tarayıcında açılır, sonra uygulamaya geri dönersin.';
  }

  @override
  String get stepUpProviderContinue => 'Devam';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Bu cihazdaki hiçbir tarayıcı $name sayfasını açamadı. Bir tarayıcı kurun veya etkinleştirin ve tekrar deneyin.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name sen olduğunu onayladı, ancak ne zaman giriş yaptığını söylemedi; bu yüzden NeoPBX bunu kabul edemiyor. Bir yöneticinin $name hizmetinin giriş zamanını göndermesini sağlaması gerekiyor.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name senden yeniden giriş yapmanı istemedi, bu yüzden sen olduğunu onaylayamadı. $name oturumunu kapat, orada yeniden giriş yap ve bir kez daha dene.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return '$name üzerinde başka biri olarak giriş yaptın. Orada kendi hesabınla giriş yap ve yeniden dene.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name sen olduğunu onaylamadı. Oradaki giriş iptal edildi veya reddedildi.';
  }

  @override
  String get stepUpProviderSignedOut =>
      'Bu arada oturumun kapatıldı. Yeniden giriş yap ve değişikliği bir kez daha yap.';

  @override
  String get stepUpProviderTooLate => 'Onay çok uzun sürdü. Yeniden dene.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name şu anda erişilemiyor. Biraz sonra yeniden dene.';
  }

  @override
  String get stepUpTitle => 'Sen olduğunu onayla';

  @override
  String get stop => 'Durdur';

  @override
  String get systemsAdd => 'Telefon sistemi ekle';

  @override
  String systemsDetail(String name, String number) {
    return '$name, dahili $number';
  }

  @override
  String get systemsHeading => 'Telefon sistemleri';

  @override
  String get systemsSignedOut => 'Oturum kapalı';

  @override
  String get systemsTitle => 'Telefon sistemi';

  @override
  String get tabsChat => 'Sohbet';

  @override
  String get tabsContacts => 'Kişiler';

  @override
  String get tabsFax => 'Faks';

  @override
  String get tabsRecent => 'Son aramalar';

  @override
  String tabsRecentCount(String count) {
    return 'Son ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Son, $count cevapsız';
  }

  @override
  String get tabsTeam => 'Ekip';

  @override
  String get tabsVoicemail => 'Sesli mesaj';

  @override
  String get teamAllDepartments => 'Tüm departmanlar';

  @override
  String get teamChatAction => 'Sohbet';

  @override
  String get teamDepartment => 'Departman';

  @override
  String get teamEmptyText => 'İş arkadaşların ve durumları burada görünür.';

  @override
  String get teamEmptyTitle => 'Gösterilecek iş arkadaşı yok';

  @override
  String get teamEveryone => 'Herkes';

  @override
  String teamExtensionLine(String number) {
    return 'Dahili $number';
  }

  @override
  String get teamFavourite => 'Favori';

  @override
  String get teamFavouriteFailed => 'Favori kaydedilemedi. Tekrar deneyin.';

  @override
  String get teamFavourites => 'Sık kullanılanlar';

  @override
  String get teamFavouritesOnly => 'Yalnızca favorileri göster';

  @override
  String get teamLoadFailed => 'İş arkadaşları yüklenemedi.';

  @override
  String get teamNobodyMatches => 'Ekipte eşleşen kimse yok.';

  @override
  String get teamNumbers => 'Numaralar';

  @override
  String get teamPresenceOffline => 'Çevrimdışı';

  @override
  String get teamPresenceOnCall => 'Görüşmede';

  @override
  String get teamPresenceOnHold => 'Beklemede';

  @override
  String get teamPresenceRinging => 'Çalıyor';

  @override
  String get teamQueueBreak => 'Molada';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, bekleyen yok';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count bekliyor';
  }

  @override
  String get teamSearch => 'Ekipte ara';

  @override
  String get teamStatusCustom1 => 'Öğle yemeği';

  @override
  String get teamStatusCustom2 => 'İş seyahati';

  @override
  String get teamStatusNote => 'Durum';

  @override
  String get themeDark => 'Koyu';

  @override
  String get themeLight => 'Açık';

  @override
  String get today => 'Bugün';

  @override
  String get undo => 'Geri al';

  @override
  String get updateAllow => 'Android, NeoPBX\'in kendi güncellemelerini yükleyip yükleyemeyeceğini bir kez sorar.';

  @override
  String get updateAllowButton => 'İzin ver';

  @override
  String get updateBlocked => 'Bu telefon güncellemeye izin vermiyor. Yöneticine sor.';

  @override
  String get updateBusy => 'Arama sırasında veya bir faks gönderilirken olmaz. Sonra tekrar dene.';

  @override
  String get updateByAdmin => 'Bu uygulamayı yöneticin günceller.';

  @override
  String updateDeveloper(String version) {
    return 'Android $version sürümünü kabul etmedi: Google geliştiricisini henüz tanımıyor. Telefonun geliştirici seçenekleri bu tür uygulamalara izin verebilir.';
  }

  @override
  String get updateInstall => 'Güncelle';

  @override
  String get updateInstallText =>
      'NeoPBX kısa süreliğine kapanır. Hemen ardından, sen açmadan önce de aramalar yine çalar.';

  @override
  String get updateLook => 'Güncelleme ara';

  @override
  String get updateLooking => 'Güncellemeler aranıyor…';

  @override
  String get updateNetwork => 'Android güncellemeyi denetleyemedi. Telefonu internete bağla ve tekrar dene.';

  @override
  String get updateNoPackage => 'Yeni sürümde bu cihaz için paket yok.';

  @override
  String get updateNoSpace => 'Bu telefonda güncelleme için yeterli yer yok.';

  @override
  String get updateOtherApp => 'NeoPBX\'i yükleyen uygulama onu günceller.';

  @override
  String get updateOwnBuild => 'Bu kopyayı NeoPBX yapmadı, bu yüzden ondan güncelleme almaz.';

  @override
  String updateReady(String version) {
    return '$version sürümü hazır.';
  }

  @override
  String get updateTitle => 'Güncellemeler';

  @override
  String get updateUpToDate => 'NeoPBX güncel.';

  @override
  String updateWaitsWifi(String version) {
    return '$version sürümü çıktı. Telefon Wi-Fi\'a bağlanınca indirilir.';
  }

  @override
  String get updateWifiOnly => 'Yalnızca Wi-Fi ile indir';

  @override
  String get username => 'Kullanıcı adı';

  @override
  String get voicemailAccessDenied => 'Bu sesli mesaj kutusunu görüntüleme veya değiştirme iznin yok.';

  @override
  String get voicemailActionFailed => 'Bu işe yaramadı. Tekrar dene.';

  @override
  String get voicemailActiveGreeting => 'Etkin karşılama';

  @override
  String get voicemailAudioFailed => 'Kayıt oynatılamadı. Tekrar dene.';

  @override
  String get voicemailAudioOutput => 'Ses çıkışı';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Ses çıkışı: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Kapalı: arayanlar mesaj bırakamaz';

  @override
  String get voicemailBoxPicker => 'Posta kutusu';

  @override
  String get voicemailCallBack => 'Geri ara';

  @override
  String get voicemailChatUnavailable => 'Bu iş arkadaşıyla sohbet açılamadı.';

  @override
  String get voicemailColCaller => 'Arayan';

  @override
  String get voicemailColLength => 'Süre';

  @override
  String get voicemailColReceived => 'Alındı';

  @override
  String get voicemailDelete => 'Mesajı sil';

  @override
  String get voicemailDeletedDone => 'Mesaj silindi.';

  @override
  String get voicemailDeliveryAttach => 'Kayıtla birlikte bir e-posta';

  @override
  String get voicemailDeliveryAttachDelete => 'Kayıtla birlikte bir e-posta, sonra kaydı sil';

  @override
  String get voicemailDeliveryNone => 'E-posta yok';

  @override
  String get voicemailDeliveryNotify => 'Bağlantılı bir e-posta';

  @override
  String get voicemailEarpiece => 'Ahize';

  @override
  String get voicemailEmptyFiltered => 'Filtreyle eşleşen mesaj yok.';

  @override
  String get voicemailEmptyText => 'Sana gelen mesajlar ve dinleyebildiğin kutular burada görünür.';

  @override
  String get voicemailEmptyTitle => 'Mesaj yok';

  @override
  String get voicemailFilterAll => 'Tümü';

  @override
  String get voicemailFilterHeard => 'Dinlenen';

  @override
  String get voicemailFilterNew => 'Yeni';

  @override
  String get voicemailForward => 'İlet';

  @override
  String get voicemailForwardHint => 'Posta kutusu bir kopya alır; bu kutu mesajı saklar.';

  @override
  String get voicemailForwardPick => 'Bir posta kutusu seç';

  @override
  String get voicemailForwardTitle => 'Mesajı ilet';

  @override
  String voicemailForwardedDone(String box) {
    return 'Bir kopya $box kutusuna gitti.';
  }

  @override
  String get voicemailGreetingBusy => 'Görüşmede';

  @override
  String get voicemailGreetingBusyHint => 'Başka bir görüşmedeyken çalar.';

  @override
  String get voicemailGreetingByPhone => 'Telefonla kaydedildi';

  @override
  String get voicemailGreetingDefault => 'Varsayılan anons';

  @override
  String get voicemailGreetingDelete => 'Karşılamayı sil';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return '$greeting karşılaması silinsin mi? Varsayılan anons yeniden çalar.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Bu karşılama silinsin mi?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return '$greeting karşılaması silindi.';
  }

  @override
  String get voicemailGreetingName => 'Adın';

  @override
  String get voicemailGreetingNameHint => 'Varsayılan anonsta numara yerine söylenir.';

  @override
  String get voicemailGreetingRecordedState => 'Mikrofonla kaydedildi';

  @override
  String get voicemailGreetingTemporary => 'Geçici';

  @override
  String get voicemailGreetingTemporaryHint => 'Açık olduğu sürece diğerlerinin yerine çalar, örneğin tatilde.';

  @override
  String get voicemailGreetingUnavailable => 'Ulaşılamıyor';

  @override
  String get voicemailGreetingUnavailableHint => 'Kimse açmadığında veya hiçbir telefon çevrimiçi olmadığında çalar.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return '$greeting karşılaması kaydedildi.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Yüklendi';

  @override
  String get voicemailGreetingsFailed => 'Karşılamalar yüklenemedi.';

  @override
  String get voicemailGroupAdmin => 'Posta kutusu';

  @override
  String get voicemailGroupMenu => 'Arama menüsü';

  @override
  String get voicemailGroupMenuDesc =>
      'Bir telefonda *97\'yi tuşla veya dışarıdan ara ve posta kutusunu ve PIN\'ini gir.';

  @override
  String get voicemailGroupTemporary => 'Geçici karşılama';

  @override
  String get voicemailHeadphones => 'Kulaklık';

  @override
  String get voicemailLanguageDe => 'Almanca';

  @override
  String get voicemailLanguageDefault => 'Departman gibi';

  @override
  String get voicemailLanguageEn => 'İngilizce';

  @override
  String get voicemailListFailed => 'Mesajlar yüklenemedi.';

  @override
  String get voicemailListen => 'Dinle';

  @override
  String get voicemailLoadFailed => 'Posta kutuların yüklenemedi.';

  @override
  String get voicemailLoadMore => 'Daha fazla göster';

  @override
  String get voicemailLockedUntil => 'Yanlış PIN\'lerden sonra şu zamana kadar kilitli:';

  @override
  String get voicemailMailAddressInvalid => 'Geçerli bir e-posta adresi gir veya boş bırak.';

  @override
  String get voicemailMarkHeard => 'Dinlendi olarak işaretle';

  @override
  String get voicemailMarkNew => 'Yeni olarak işaretle';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX, karşılama kaydetmek için mikrofona ihtiyaç duyar. Telefon ayarlarından NeoPBX için Mikrofon iznini aç ve tekrar dene.';

  @override
  String voicemailNewCount(String count) {
    return '$count yeni';
  }

  @override
  String get voicemailNoBox => 'Hesabının dahilisi yok, bu yüzden posta kutusu da yok.';

  @override
  String get voicemailNoForwardTargets => 'Yönlendirilecek başka sesli mesaj kutusu yok.';

  @override
  String get voicemailPause => 'Duraklat';

  @override
  String get voicemailPinAgain => 'Aynı PIN bir kez daha';

  @override
  String get voicemailPinChange => 'PIN\'i değiştir…';

  @override
  String get voicemailPinChoose => 'PIN seç…';

  @override
  String get voicemailPinInvalid => '4 ile 12 arasında rakam gir.';

  @override
  String get voicemailPinMismatch => 'İki PIN aynı değil.';

  @override
  String get voicemailPinNew => 'Yeni PIN';

  @override
  String get voicemailPinRules =>
      'Yalnızca rakam, en az dört. Tekrarlanan rakamlar, 1234 gibi diziler ve dahili numarası reddedilir.';

  @override
  String get voicemailPinSave => 'PIN\'i kaydet';

  @override
  String get voicemailPinSaved => 'PIN kaydedildi.';

  @override
  String get voicemailPinSetHelp => 'Posta kutusunun bir PIN\'i var.';

  @override
  String get voicemailPinUnsetHelp => 'PIN olmadan posta kutusu yalnızca kendi telefonlarından açılır.';

  @override
  String get voicemailPlay => 'Oynat';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Oynatma hızı: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Tekrar kaydet';

  @override
  String voicemailRecordGreeting(String greeting) {
    return '$greeting kaydet';
  }

  @override
  String get voicemailRecording => 'Kaydediliyor';

  @override
  String get voicemailScrubPosition => 'Mesajdaki konum';

  @override
  String get voicemailSelectMessage => 'Dinlemek ve dökümü okumak için bir mesaj seç.';

  @override
  String get voicemailSetDelivery => 'Yeni mesajlar hakkında e-posta';

  @override
  String get voicemailSetDeliveryHelp => 'Aşağıdaki adrese, yoksa hesabın adresine gider.';

  @override
  String get voicemailSetEnabled => 'Arayanlar mesaj bırakabilir';

  @override
  String get voicemailSetEnabledHelp => 'Kapalı: kimse posta kutusuna ulaşamaz ve mesaj lambası sönük kalır.';

  @override
  String get voicemailSetLanguage => 'Anonsların dili';

  @override
  String get voicemailSetLanguageHelp => 'Arayanların ve arama menüsünün duyduğu.';

  @override
  String get voicemailSetLocked => 'Kilit';

  @override
  String get voicemailSetMailAddress => 'E-posta adresi';

  @override
  String get voicemailSetMailAddressHelp => 'Boş: hesabının adresi.';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => 'Mesajdan önce kimin aradığını söyle';

  @override
  String get voicemailSetPlayReceivedAt => 'Mesajın ne zaman geldiğini söyle';

  @override
  String get voicemailSetSkipPin => 'Kendi telefonlarımdan PIN yok';

  @override
  String get voicemailSetSkipPinHelp => 'Cihazlarından birinde *97 posta kutusunu hemen açar.';

  @override
  String get voicemailSetTakeUnanswered => 'Cevapsız aramaları al';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Hiçbir yönlendirme kuralı cevaplanmayan, meşgul olan veya telefon bulamayan bir aramayı almazsa arama burada biter.';

  @override
  String get voicemailSetTemporary => 'Geçici karşılamayı çal';

  @override
  String get voicemailSetTemporaryHelp => 'Arayanlar onu diğer karşılamaların yerine duyar.';

  @override
  String get voicemailSetTemporaryMissing => 'Önce geçici bir karşılama kaydet veya yükle.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'Sesli mesaj kutusu ayarları bu arada değiştirildi. Artık geçerli durum gösteriliyor; değişikliğini yeniden yap.';

  @override
  String get voicemailSettingsSaved => 'Sesli mesaj kutusu ayarları kaydedildi.';

  @override
  String get voicemailStateHeard => 'Dinlendi';

  @override
  String get voicemailStateNew => 'Yeni';

  @override
  String get voicemailTabGreetings => 'Karşılamalar';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Sesli mesaj, $count yeni';
  }

  @override
  String get voicemailTabSettings => 'Ayarlar';

  @override
  String get voicemailUnknownCaller => 'Bilinmeyen arayan';

  @override
  String get voicemailUnlock => 'Kilidi bitir';

  @override
  String get voicemailUnlocked => 'Kilit bitti.';

  @override
  String get yesterday => 'Dün';
}
