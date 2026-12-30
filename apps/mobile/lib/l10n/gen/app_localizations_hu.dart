// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Hungarian (`hu`).
class AppLocalizationsHu extends AppLocalizations {
  AppLocalizationsHu([String locale = 'hu']) : super(locale);

  @override
  String get addAddress => 'Cím';

  @override
  String get addChecking => 'A cím ellenőrzése';

  @override
  String get addErrorAppTooOld =>
      'Ez az alkalmazás túl régi a telefonrendszerhez. Frissítsd az alkalmazást, és próbáld újra.';

  @override
  String get addErrorCertificate => 'Ennek a címnek a tanúsítványa nem érvényes, ezért az alkalmazás nem csatlakozik.';

  @override
  String get addErrorEmpty => 'Előbb írd be a címet.';

  @override
  String get addErrorHttp => 'Az alkalmazás csak https-en keresztül csatlakozik.';

  @override
  String get addErrorInvalid => 'Ez nem cím. Így írd be: pbx.example.com.';

  @override
  String get addErrorNetwork => 'A cím nem érhető el. Ellenőrizd a címet és a kapcsolatot.';

  @override
  String get addErrorNotNeopbx => 'Ezen a címen nem válaszol NeoPBX.';

  @override
  String get addErrorServerTooOld =>
      'Ez a telefonrendszer túl régi az alkalmazáshoz. Kérd meg a rendszergazdát, hogy frissítse.';

  @override
  String get addText => 'Írd be a telefonrendszered címét. A rendszergazdád meg tudja mondani.';

  @override
  String get answer => 'Felvétel';

  @override
  String get askFirst => 'Előbb kérdezz';

  @override
  String get audio => 'Hang';

  @override
  String get backToCall => 'Vissza a híváshoz';

  @override
  String get barSettings => 'Beállítások';

  @override
  String barSystem(String name) {
    return 'Telefonrendszer: $name. Váltás';
  }

  @override
  String get call => 'Hívás';

  @override
  String get callActionNotSent => 'Ez nem sikerült. A szerver nem érhető el.';

  @override
  String callAddBusy(String name) {
    return '$name foglalt';
  }

  @override
  String callAddDeclined(String name) {
    return '$name elutasította';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name nem vette fel';
  }

  @override
  String get callAddNow => 'Hozzáadás a híváshoz';

  @override
  String get callAddPerson => 'Személy hozzáadása';

  @override
  String callAddRinging(String name) {
    return 'Csörög itt: $name…';
  }

  @override
  String get callAddTitle => 'Személy hozzáadása a híváshoz';

  @override
  String callAddUnavailable(String name) {
    return '$name nem érhető el';
  }

  @override
  String callAnd(String first, String second) {
    return '$first és $second';
  }

  @override
  String get callControls => 'Hívásvezérlők';

  @override
  String callDoorCamera(String name) {
    return '$name kamerája';
  }

  @override
  String get callDoorNotOpened => 'Az ajtót nem sikerült kinyitni. Próbáld újra.';

  @override
  String get callDoorOpen => 'Ajtó nyitása';

  @override
  String get callDoorOpened => 'Ajtó kinyitva';

  @override
  String callElsewhereOnDevice(String device) {
    return 'Hívásban ezen: $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'A hívást nem sikerült átvenni. Marad itt: $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Átvétel ide';

  @override
  String get callElsewhereTaking => 'Hívás átvétele…';

  @override
  String get callEmergencyMayNotBeOut =>
      'Lehet, hogy a segélyhívás nem ment ki. Ha tudsz, használj másik telefont. A próbálkozás folytatódik.';

  @override
  String get callEmergencyNotPlaced => 'A segélyhívás nem ment ki. Használj másik telefont.';

  @override
  String get callEmergencyOpen => 'Telefon alkalmazás megnyitása';

  @override
  String get callEmergencyText =>
      'A segélyhívó számok mindig a telefon saját tárcsázóján keresztül indulnak, soha nem a NeoPBX-en.';

  @override
  String get callEmergencyThroughPbx =>
      'Ezen az eszközön nincs tárcsázó, ezért a segélyhívás a NeoPBX-en keresztül megy.';

  @override
  String get callEmergencyTitle => 'Segélyhívás';

  @override
  String get callEmergencyUsePhone => 'A segélyhívás még nem ment ki. Ha tudsz, használj másik telefont.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Várakozás a kapcsolatra, még $seconds mp';
  }

  @override
  String get callEndAnsweredElsewhere => 'Egy másik eszközön fogadták.';

  @override
  String get callEndBusy => 'A vonal foglalt volt.';

  @override
  String get callEndDeclined => 'A hívást elutasították.';

  @override
  String get callEndFailed => 'A hívás sikertelen.';

  @override
  String get callEndLocal => 'Befejezted a hívást.';

  @override
  String get callEndMicrophone => 'A híváshoz mikrofon kell.';

  @override
  String get callEndMoved => 'Másik eszközre áthelyezve';

  @override
  String get callEndNetwork => 'A kapcsolat megszakadt.';

  @override
  String get callEndNoAnswer => 'Senki sem vette fel.';

  @override
  String get callEndNotFound => 'Ez a szám nem létezik.';

  @override
  String get callEndRemote => 'A másik fél letette.';

  @override
  String get callEndTransferred => 'A hívást átadták.';

  @override
  String get callEndUnavailable => 'Senkit sem lehetett elérni.';

  @override
  String get callErrorDeviceLimit =>
      'Már annyi eszközt használsz, amennyit szabad. Távolíts el egyet a beállítások Saját eszközök részében.';

  @override
  String get callErrorNetwork => 'A szerver nem érhető el.';

  @override
  String get callErrorNoExtension => 'A fiókodhoz még nem tartozik mellék. Kérj egyet egy rendszergazdától.';

  @override
  String get callErrorRegistrationRefused => 'A telefonközpont elutasította a bejelentkezést.';

  @override
  String get callErrorSignedOut => 'Kijelentkeztettünk. Jelentkezz be újra a hívások fogadásához.';

  @override
  String callFaxIn(String box) {
    return 'Bejövő fax, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Kimenő fax, $box';
  }

  @override
  String callFaxPage(String page) {
    return '$page. oldal';
  }

  @override
  String get callFaxTaken => 'A fax a faxfiókodba kerül.';

  @override
  String get callFindColleague => 'Kolléga keresése';

  @override
  String get callHandOver => 'Átkapcsolás';

  @override
  String callHandOverTo(String name, String target) {
    return '$name átkapcsolása: $target';
  }

  @override
  String get callHangUp => 'Hívás bontása';

  @override
  String get callHangupDropped =>
      'Itt letetted, de a bontás nem érkezett meg a szerverre: a másik fél talán még kapcsolódik.';

  @override
  String get callHangupNotSent =>
      'Itt letetted, de a másik fél talán még kapcsolódik. A bontás elmegy, amint a szerver újra elérhető.';

  @override
  String get callHangupSent => 'A bontás megérkezett a szerverre.';

  @override
  String get callHereNow => 'Ez a hívás most itt van';

  @override
  String get callHoldAnswer => 'Tartás és fogadás';

  @override
  String callIncomingFrom(String name) {
    return 'Bejövő hívás tőle: $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Bejövő itt: $line';
  }

  @override
  String get callJoin => 'Összevonás';

  @override
  String get callKeyOffOnHold => 'A hívás folytatása után működik';

  @override
  String get callKeyOffReconnecting => 'Újra működik, amint a hívás helyreáll';

  @override
  String get callKeyOffTwoCalls => 'Egy hívással működik: előbb kapcsold össze vagy fejezd be a másikat';

  @override
  String get callKeyOffUntilAnswered => 'A hívás fogadása után működik';

  @override
  String get callKeyUnconfirmed => 'Lehet, hogy a gombnyomás nem jutott el a másik félhez.';

  @override
  String callMicChanged(String name) {
    return 'Mikrofon átváltva: $name';
  }

  @override
  String get callMicChangedUnnamed => 'Mikrofon átváltva a számítógép alapértelmezettjére';

  @override
  String get callMicMissing => 'A mikrofonod ki van kapcsolva: a másik fél nem hall téged.';

  @override
  String get callMicOpen => 'Telefon beállításainak megnyitása';

  @override
  String get callMicText =>
      'A NeoPBX-nek mikrofon kell a hívások indításához és fogadásához. Kapcsold be a NeoPBX Mikrofon engedélyét a telefon beállításaiban, majd térj vissza.';

  @override
  String get callMicTitle => 'Mikrofon engedélyezése';

  @override
  String get callMicTurnOn => 'Mikrofon bekapcsolása';

  @override
  String get callMove => 'Hívás áthelyezése';

  @override
  String get callMoveBack => 'Vissza erre a telefonra';

  @override
  String get callMoveCall => 'Hívás áthelyezése';

  @override
  String callMoveDone(String device) {
    return 'A hívás átkerült ide: $device.';
  }

  @override
  String get callMoveFailed => 'A hívást nem sikerült áthelyezni. Itt marad.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device foglalt. A hívás itt marad.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device elutasította. A hívás itt marad.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device nem vette fel. A hívás itt marad.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Senki nem nyomta meg az 1-et ezen: $device. A hívás itt marad.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device nem érhető el. A hívás itt marad.';
  }

  @override
  String get callMoveMobile => 'Saját mobil';

  @override
  String get callMoveNone => 'Egyik másik eszközöd sincs csatlakozva.';

  @override
  String callMoveRinging(String device) {
    return 'Csörög ezen: $device…';
  }

  @override
  String get callNoise => 'Zajszűrés';

  @override
  String callNowOn(String device) {
    return 'Most itt: $device';
  }

  @override
  String callOnHold(String time) {
    return 'Tartásban $time';
  }

  @override
  String get callPermAllow => 'Engedélyezés';

  @override
  String get callPermBluetoothReason => 'A NeoPBX Bluetooth-hozzáférést igényel a hívások fejhallgatóra irányításához.';

  @override
  String get callPermMicReason => 'A NeoPBX mikrofonhozzáférést igényel, hogy a másik fél halljon téged.';

  @override
  String get callPermNotificationsReason =>
      'A NeoPBX értesítéseket igényel a bejövő hívások megjelenítéséhez zárolt képernyőn.';

  @override
  String get callQualityFair => 'Közepes kapcsolat';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Gyenge kapcsolat';

  @override
  String get callQualityReasonJitter => 'ingadozó késleltetés (jitter)';

  @override
  String get callQualityReasonLatency => 'nagy késleltetés';

  @override
  String get callQualityReasonNoAudio => 'nem érkezik hang';

  @override
  String get callQualityReasonPacketLoss => 'nagy csomagvesztés';

  @override
  String callReconnecting(String seconds) {
    return 'Újracsatlakozás, $seconds mp';
  }

  @override
  String get callReply => 'Válasz üzenettel';

  @override
  String get callReplyBusy => 'Másik hívásban vagyok. Kérlek, hagyj üzenetet.';

  @override
  String get callReplyChat => 'Tudnál küldeni egy csevegőüzenetet?';

  @override
  String get callReplyLater => 'Pár perc múlva visszahívlak.';

  @override
  String get callReplyOwn => 'Vagy írj sajátot';

  @override
  String get callReplySend => 'Küldés és elutasítás';

  @override
  String callReplyTitle(String name) {
    return 'Válasz neki: $name';
  }

  @override
  String get callResume => 'Folytatás';

  @override
  String get callRouteCar => 'Autós hang';

  @override
  String get callRouteWired => 'Vezetékes fejhallgató';

  @override
  String get callSecondCall => 'Második hívás';

  @override
  String get callSendNow => 'Átadás most';

  @override
  String get callSendVoicemail => 'Küldés hangpostára';

  @override
  String get callStateConnecting => 'Kapcsolódás';

  @override
  String get callStateDialing => 'Hívás';

  @override
  String get callStateRemoteHeld => 'A másik fél tartásba tette';

  @override
  String get callStateRingingOut => 'Kicseng';

  @override
  String get callSwap => 'Váltás';

  @override
  String get callSystemInCall => 'Hívásban';

  @override
  String get callSystemIncoming => 'Bejövő hívás';

  @override
  String get callSystemIncomingVideo => 'Bejövő videohívás';

  @override
  String get callSystemMuted => 'Némítva';

  @override
  String get callSystemOnHold => 'Tartásban';

  @override
  String get callSystemOnHoldMuted => 'Tartásban, némítva';

  @override
  String get callTakeFax => 'Átvétel faxként';

  @override
  String get callTonesSent => 'Elküldött hangok';

  @override
  String get callTransfer => 'Átadás';

  @override
  String callTransferDone(String name, String target) {
    return '$name most ővele beszél: $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return '$name átkapcsolása ide: $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Átadás: $name';
  }

  @override
  String get callVideo => 'Videó';

  @override
  String get callWeak => 'Gyenge kapcsolat';

  @override
  String get callWeakDelay => 'Gyenge kapcsolat: a hangod késve érkezik';

  @override
  String get callWeakNote => 'Gyenge kapcsolat: a hálózatod hangot veszít';

  @override
  String callWith(String name) {
    return 'Hívás vele: $name';
  }

  @override
  String get cancel => 'Mégse';

  @override
  String get carAddPerson => 'Valaki hozzáadása';

  @override
  String get carAddTo => 'Hozzáadás a híváshoz';

  @override
  String get carAnswer => 'Fogadás';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Szabad';

  @override
  String get carAway => 'Távol';

  @override
  String get carCall => 'Hívás';

  @override
  String get carCallBack => 'Visszahívás';

  @override
  String carCalledLine(String line) {
    return 'Hívta: $line';
  }

  @override
  String get carCalling => 'Hívás folyamatban';

  @override
  String get carContacts => 'Névjegyek';

  @override
  String get carDecline => 'Elutasítás';

  @override
  String get carDelete => 'Törlés';

  @override
  String get carDiscordChannels => 'Discord-csatornák';

  @override
  String get carDoNotDisturb => 'Ne zavarjanak';

  @override
  String get carEmptyRoom => 'Senki sincs a teremben';

  @override
  String get carFavourites => 'Kedvencek';

  @override
  String get carHangUp => 'Hívás bontása';

  @override
  String carHeldCall(String name) {
    return '$name, tartva';
  }

  @override
  String get carHold => 'Tartás';

  @override
  String get carInUse => 'Használatban';

  @override
  String get carIncoming => 'Bejövő';

  @override
  String get carIncomingCall => 'Bejövő hívás';

  @override
  String get carLockedText => 'Oldd fel a NeoPBX-et, amikor parkolsz.';

  @override
  String get carLockedTitle => 'A NeoPBX zárolva van';

  @override
  String get carLoggedIn => 'Bejelentkezve';

  @override
  String get carLoggedOut => 'Kijelentkezve';

  @override
  String get carMarkHeard => 'Megjelölés meghallgatottként';

  @override
  String get carMarkNew => 'Megjelölés újként';

  @override
  String get carMeetingLocked => 'Zárolva';

  @override
  String get carMeetings => 'Megbeszélések és termek';

  @override
  String get carMicrophoneText =>
      'A NeoPBX nem használhatja a mikrofont. Engedélyezd a beállításokban, amikor parkolsz.';

  @override
  String get carMissed => 'Nem fogadott';

  @override
  String get carMore => 'Továbbiak';

  @override
  String get carMute => 'Némítás';

  @override
  String get carMuted => 'Némítva';

  @override
  String get carNeedsPin => 'PIN szükséges';

  @override
  String get carNewMessage => 'Új';

  @override
  String get carNoCalls => 'Még nincsenek hívások';

  @override
  String get carNoColleagues => 'Nincsenek kollégák';

  @override
  String get carNoContacts => 'Nincsenek névjegyek';

  @override
  String get carNoFavourites => 'Még nincsenek kedvencek';

  @override
  String get carNoMeetings => 'Ma nincs megbeszélés';

  @override
  String get carNoNumber => 'Nincs szám';

  @override
  String get carNoPhoneOnline => 'Nincs online telefon';

  @override
  String get carNoQueues => 'Egyik várólistában sem vagy';

  @override
  String get carNoVoicemail => 'Nincs hangüzenet';

  @override
  String get carNotByPhone => 'Telefonon nem';

  @override
  String get carOffline => 'Offline';

  @override
  String get carOfflineText => 'Nincs hálózat. A NeoPBX magától újra csatlakozik.';

  @override
  String get carOnCall => 'Hívásban';

  @override
  String get carOnHold => 'Tartva';

  @override
  String get carOtherCalls => 'Egyéb hívások';

  @override
  String get carOutgoing => 'Kimenő';

  @override
  String carPeopleInRoom(String count) {
    return '$count a teremben';
  }

  @override
  String get carPhoneSystem => 'Telefonközpont';

  @override
  String get carPlay => 'Lejátszás';

  @override
  String get carQueues => 'Várólisták';

  @override
  String get carRecent => 'Legutóbbi';

  @override
  String get carReconnecting => 'Újracsatlakozás';

  @override
  String get carResume => 'Folytatás';

  @override
  String get carRinging => 'Csörög';

  @override
  String get carRooms => 'Konferenciatermek';

  @override
  String get carRunningNow => 'Most zajlik';

  @override
  String get carSignedOutText => 'Jelentkezz be a NeoPBX-be, amikor parkolsz.';

  @override
  String get carSignedOutTitle => 'Nincs bejelentkezve';

  @override
  String carStartsAt(String time) {
    return 'Kezdés: $time';
  }

  @override
  String get carStatus => 'Állapot';

  @override
  String get carStop => 'Leállítás';

  @override
  String get carSwap => 'Váltás';

  @override
  String get carTalking => 'Hívásban';

  @override
  String get carTeam => 'Csapat';

  @override
  String get carToday => 'Ma';

  @override
  String get carTransfer => 'Átadás';

  @override
  String get carTransferTo => 'Átadás neki';

  @override
  String get carUnmute => 'Némítás ki';

  @override
  String get carUnreachableText => 'A telefonközpont nem válaszol. A NeoPBX magától újra próbálkozik.';

  @override
  String get carVoicemail => 'Hangposta';

  @override
  String carWaiting(String count) {
    return '$count vár';
  }

  @override
  String get carYourRoom => 'A te termed';

  @override
  String get chatActionFailed => 'Ez nem sikerült. Próbáld meg újra.';

  @override
  String get chatAddMember => 'Hozzáadás';

  @override
  String get chatAddPeople => 'Személyek hozzáadása';

  @override
  String get chatAttach => 'Fájlok csatolása';

  @override
  String get chatAttachedFiles => 'Csatolt fájlok';

  @override
  String get chatBackToList => 'Vissza a beszélgetésekhez';

  @override
  String get chatCameraOff =>
      'A kamera ki van kapcsolva a NeoPBX számára. Kapcsolja be a Kamera engedélyt a NeoPBX-hez a telefon beállításaiban, majd próbálja újra.';

  @override
  String get chatCameraUnavailable => 'Ezen az eszközön nem érhető el kamera.';

  @override
  String get chatCancelEdit => 'Szerkesztés megszakítása';

  @override
  String get chatCancelReply => 'Válasz megszakítása';

  @override
  String get chatChooseFile => 'Fájl kiválasztása';

  @override
  String get chatChooseMembers => 'Tagok kiválasztása';

  @override
  String get chatChoosePerson => 'Személy kiválasztása';

  @override
  String get chatChoosePhoto => 'Fotó kiválasztása';

  @override
  String get chatClose => 'Megjelölés elintézettként';

  @override
  String get chatCloseText => 'Kikerül a nyitott listákból. Az illető új üzenete új beszélgetést indít.';

  @override
  String chatCloseTitle(String title) {
    return 'Elintézettnek jelölöd: $title?';
  }

  @override
  String get chatClosedDone => 'A beszélgetés elintézettnek lett jelölve.';

  @override
  String get chatClosedNotice => 'Ez a beszélgetés el van intézve. A válaszhoz nyisd meg újra.';

  @override
  String get chatContactOptedOut => 'Nem kér üzeneteket (STOP)';

  @override
  String get chatConversationActions => 'Beszélgetés műveletei';

  @override
  String get chatConversations => 'Beszélgetések';

  @override
  String get chatCopied => 'Vágólapra másolva';

  @override
  String get chatCopy => 'Másolás';

  @override
  String get chatDayToday => 'Ma';

  @override
  String get chatDayYesterday => 'Tegnap';

  @override
  String get chatDecline => 'Elutasítás';

  @override
  String get chatDelete => 'Törlés';

  @override
  String get chatDeleteMessage => 'Üzenet törlése';

  @override
  String get chatDeleteMessageText =>
      'A beszélgetésben mindenki látja, hogy egy üzenet törölve lett. A szövege és a fájljai eltűnnek.';

  @override
  String get chatDeleteMessageTitle => 'Törlöd ezt az üzenetet?';

  @override
  String get chatDeleteText => 'A beszélgetés minden üzenete és fájlja mindenkinél törlődik.';

  @override
  String chatDeleteTitle(String title) {
    return 'Törlöd: $title?';
  }

  @override
  String get chatDeliveryDelivered => 'Kézbesítve';

  @override
  String get chatDeliveryFailed => 'Nem kézbesítve';

  @override
  String get chatDeliveryQueued => 'Küldésre vár';

  @override
  String get chatDeliverySent => 'Elküldve';

  @override
  String get chatDepartment => 'Részleg';

  @override
  String get chatDepartmentConversation => 'Mindenki a részlegben';

  @override
  String chatDraftPrefix(String text) {
    return 'Piszkozat: $text';
  }

  @override
  String get chatEdit => 'Szerkesztés';

  @override
  String get chatEdited => 'módosítva';

  @override
  String get chatEditing => 'Üzenet szerkesztése';

  @override
  String get chatEmptyText => 'A kollégákkal folytatott csevegések és a kívülről érkező üzenetek itt jelennek meg.';

  @override
  String get chatEmptyTitle => 'Még nincsenek beszélgetések';

  @override
  String get chatExtension => 'Mellék';

  @override
  String get chatFileOpenFailed => 'A fájlt nem sikerült megnyitni.';

  @override
  String chatFileTooLarge(String max) {
    return 'A fájl nagyobb mint $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Ez a fájltípus nem engedélyezett.';

  @override
  String chatFilesCount(String count) {
    return 'Fájlok: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Üzenetenként legfeljebb $max fájl.';
  }

  @override
  String get chatForbidden => 'Ehhez nincs jogosultságod.';

  @override
  String get chatGroupTitle => 'Csoport neve';

  @override
  String get chatLeave => 'Kilépés';

  @override
  String get chatLeaveText => 'Többé nem látod a csoportot és az üzeneteit.';

  @override
  String chatLeaveTitle(String title) {
    return 'Kilépsz innen: $title?';
  }

  @override
  String get chatLinkOpenFailed => 'A hivatkozást nem sikerült megnyitni.';

  @override
  String get chatLoadFailed => 'A csevegést nem sikerült betölteni.';

  @override
  String get chatLoadOlder => 'Régebbi üzenetek betöltése';

  @override
  String get chatLoadingConversations => 'Beszélgetések betöltése.';

  @override
  String get chatLoadingMembers => 'Tagok betöltése.';

  @override
  String get chatLoadingMessages => 'Üzenetek betöltése.';

  @override
  String get chatLoadingPeople => 'Személyek betöltése.';

  @override
  String chatLost(String title) {
    return 'Többé nem látod a(z) $title beszélgetést.';
  }

  @override
  String get chatMakeAdmin => 'Kinevezés adminisztrátorrá';

  @override
  String get chatMakeMember => 'Átállítás taggá';

  @override
  String get chatMakeOwner => 'Csoport átadása';

  @override
  String chatMemberActions(String name) {
    return 'Műveletek: $name';
  }

  @override
  String get chatMembers => 'Tagok';

  @override
  String chatMembersCount(String count) {
    return 'Tagok: $count';
  }

  @override
  String get chatMembersFailed => 'A tagokat nem sikerült betölteni.';

  @override
  String chatMembersTitle(String title) {
    return '$title tagjai';
  }

  @override
  String get chatMessageActions => 'Üzenet műveletei';

  @override
  String get chatMessageDeleted => 'Ez az üzenet törölve lett.';

  @override
  String chatMessageTo(String title) {
    return 'Üzenet ide: $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Üzenetek vele: $title';
  }

  @override
  String get chatMessagesMatching => 'Üzenetek';

  @override
  String get chatMute => 'Némítás';

  @override
  String get chatMuted => 'Némítva. Csak akkor kapsz értesítést, ha egy üzenet megemlít.';

  @override
  String get chatNew => 'Új beszélgetés';

  @override
  String get chatNewDirect => 'Egy személy';

  @override
  String get chatNewGroup => 'Csoport';

  @override
  String get chatNewKind => 'Beszélgetés vele';

  @override
  String get chatNewMessage => 'Új üzenet';

  @override
  String chatNewMessageFrom(String name) {
    return 'Új üzenet tőle: $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Új beszélgetés';

  @override
  String get chatNoConversation => 'Nincs nyitott beszélgetés';

  @override
  String get chatNoConversationsFiltered => 'Egyetlen beszélgetés sem egyezik.';

  @override
  String get chatNoMembers => 'Nincsenek tagok.';

  @override
  String get chatNoMessages => 'Még nincsenek üzenetek. Írd meg az elsőt.';

  @override
  String get chatNoPeople => 'Még nincs senki, akivel cseveghetnél.';

  @override
  String get chatNoPeopleFound => 'Senki sem egyezik.';

  @override
  String get chatNoPermission => 'Ehhez nincs jogosultsága. Forduljon egy rendszergazdához.';

  @override
  String get chatNoSmsNumbers => 'Egyetlen számod sem fogad még SMS-t.';

  @override
  String get chatNotificationChannel => 'Csevegési üzenetek';

  @override
  String get chatNotificationMarkRead => 'Megjelölés olvasottként';

  @override
  String get chatNotificationReply => 'Válasz';

  @override
  String get chatNotificationReplyHint => 'Válasz írása';

  @override
  String get chatNumbersFailed => 'Az SMS-számokat nem sikerült betölteni.';

  @override
  String chatOfferedTo(String name) {
    return 'felajánlva: $name';
  }

  @override
  String get chatOfferedToYou => 'neked felajánlva';

  @override
  String get chatOffline => 'Nem elérhető';

  @override
  String get chatOfflineQueued => 'Kapcsolatra vár';

  @override
  String get chatOnline => 'Elérhető';

  @override
  String get chatOpen => 'Megnyitás';

  @override
  String get chatOpenFile => 'Fájl megnyitása';

  @override
  String get chatPeopleFailed => 'A személyeket nem sikerült betölteni.';

  @override
  String chatPersonInfo(String name) {
    return '$name adatai';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Nem sikerült eltávolítani a helyadatokat erről a fényképről. Mentsd JPEG vagy PNG formátumban, vagy használd ezt: $chooseFile.';
  }

  @override
  String get chatPick => 'Válassz egy beszélgetést a listából.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Gyors válaszok';

  @override
  String get chatReadOnlyNotice => 'A válaszhoz vedd át a beszélgetést.';

  @override
  String chatRemoveFile(String name) {
    return '$name eltávolítása';
  }

  @override
  String get chatRemoveMember => 'Eltávolítás';

  @override
  String get chatRemoveMemberText => 'Többé nem látja a csoportot és az üzeneteit.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'Eltávolítod: $name?';
  }

  @override
  String get chatRename => 'Átnevezés';

  @override
  String get chatRenameTitle => 'Csoport átnevezése';

  @override
  String get chatReopen => 'Újranyitás';

  @override
  String get chatReply => 'Válasz';

  @override
  String chatReplyingTo(String name) {
    return 'Válasz neki: $name';
  }

  @override
  String get chatRetry => 'Próbáld újra';

  @override
  String get chatRoleAdmin => 'Adminisztrátor';

  @override
  String get chatRoleMember => 'Tag';

  @override
  String get chatRoleOwner => 'Tulajdonos';

  @override
  String get chatSaveEdit => 'Mentés';

  @override
  String get chatSaveFile => 'Fájl mentése';

  @override
  String get chatSearchConversations => 'Beszélgetések keresése';

  @override
  String get chatSearchPeople => 'Személyek keresése';

  @override
  String get chatSeen => 'Látta';

  @override
  String get chatSend => 'Küldés';

  @override
  String get chatSendFailed => 'Az üzenetet nem sikerült elküldeni.';

  @override
  String get chatSending => 'Küldés';

  @override
  String get chatShowAll => 'Mind';

  @override
  String get chatShowClosed => 'Lezárt';

  @override
  String get chatShowExternal => 'Ügyfelek';

  @override
  String get chatShowLabel => 'Megjelenítés';

  @override
  String get chatShowMine => 'Saját';

  @override
  String get chatShowTeam => 'Csapat';

  @override
  String get chatShowWaiting => 'Várakozó';

  @override
  String get chatSignedOut => 'Jelentkezz be újra az üzenetek olvasásához és küldéséhez.';

  @override
  String get chatSmsFirstMessage => 'Első üzenet';

  @override
  String get chatSmsFrom => 'Küldés erről';

  @override
  String get chatSmsTo => 'Címzett szám';

  @override
  String get chatSmsToHint => 'Ahogy tárcsázod, például 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS ide: $number';
  }

  @override
  String get chatSomeone => 'Valaki';

  @override
  String get chatStart => 'Indítás';

  @override
  String get chatStartFailed => 'A beszélgetést nem sikerült elindítani.';

  @override
  String get chatStateActive => 'Átvéve';

  @override
  String get chatStateClosed => 'Lezárva';

  @override
  String get chatStateWaiting => 'Várakozik';

  @override
  String chatSystemClosed(String name) {
    return '$name elintézettnek jelölte a beszélgetést.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Lezárva $days nap üzenet nélküliség után.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name újra kér üzeneteket.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name kérte, hogy ne kapjon több üzenetet.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name létrehozta a(z) $title csoportot.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name átnevezte a csoportot erre: $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name hozzáadta: $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name kilépett a csoportból.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name eltávolította: $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name adminisztrátorrá tette: $member.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name taggá tette: $member.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name átadta a csoportot: $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name újra megnyitotta a beszélgetést.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name átvette a beszélgetést.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name visszaküldte a beszélgetést ide: $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name átadta a beszélgetést neki: $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'Egy ügyintéző befejezte a látogató chatjét.';

  @override
  String get chatSystemVisitorLeft => 'A látogató kilépett a chatből.';

  @override
  String get chatSystemVisitorMissed => 'Senki sem válaszolt időben. A látogatót üzenethagyásra kértük.';

  @override
  String get chatSystemVisitorOfflineMessage => 'A látogató üzenetet hagyott, amikor senki sem volt elérhető.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Átvétel';

  @override
  String get chatTakePhoto => 'Fotó készítése';

  @override
  String chatTakenBy(String name) {
    return 'kezelő: $name';
  }

  @override
  String get chatTeamArchived => 'Mentési célra archiválva';

  @override
  String chatTooLong(String max) {
    return 'Az üzenet hosszabb, mint $max karakter.';
  }

  @override
  String get chatTranscriptHint => 'Hagyd üresen, ha nem szeretnél e-mailt küldeni.';

  @override
  String get chatTranscriptTo => 'Átirat küldése e-mailben ide';

  @override
  String get chatTransfer => 'Átadás';

  @override
  String chatTransferBack(String name) {
    return 'Vissza ide: $name, ahol az első válaszoló átveszi';
  }

  @override
  String get chatTransferFailed => 'A beszélgetést nem sikerült átadni.';

  @override
  String chatTransferTitle(String title) {
    return '$title átadása';
  }

  @override
  String chatTypingMany(String count) {
    return 'Gépelők száma: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name gépel.';
  }

  @override
  String get chatUnmute => 'Némítás feloldása';

  @override
  String get chatUploadFailed => 'A fájlt nem sikerült feltölteni.';

  @override
  String chatUploading(String percent) {
    return 'Feltöltés, $percent%';
  }

  @override
  String get chatWriteMessage => 'Üzenet írása';

  @override
  String get chatYou => 'Te';

  @override
  String chatYouNamed(String name) {
    return '$name (te)';
  }

  @override
  String get close => 'Bezárás';

  @override
  String get commonBack => 'Vissza';

  @override
  String get commonContinue => 'Tovább';

  @override
  String get commonCopied => 'Vágólapra másolva';

  @override
  String get commonDone => 'Kész';

  @override
  String get commonLoading => 'Betöltés...';

  @override
  String get commonNobodyMatches => 'Senki sem egyezik.';

  @override
  String get commonNone => 'Nincs';

  @override
  String get commonOff => 'Ki';

  @override
  String get commonOn => 'Be';

  @override
  String get commonReadOnlyPage => 'Ezt az oldalt megtekintheti, de nem módosíthatja.';

  @override
  String get commonRefresh => 'Frissítés';

  @override
  String get commonRetry => 'Újrapróbálás';

  @override
  String get commonToday => 'Ma';

  @override
  String get commonYesterday => 'Tegnap';

  @override
  String get contactKindFax => 'Fax';

  @override
  String get contactKindHome => 'Otthoni';

  @override
  String get contactKindMobile => 'Mobil';

  @override
  String get contactKindOther => 'Egyéb';

  @override
  String get contactKindWork => 'Munkahelyi';

  @override
  String get contactsCompany => 'Cég';

  @override
  String get contactsEmail => 'E-mail';

  @override
  String get contactsEmptyText => 'A telefonrendszer telefonkönyvének névjegyei itt jelennek meg.';

  @override
  String get contactsEmptyTitle => 'Még nincsenek névjegyek';

  @override
  String get contactsLoadFailed => 'A telefonkönyvet nem sikerült betölteni.';

  @override
  String contactsMoreThanShown(String count) {
    return 'Az első $count látszik. Keress a többiért.';
  }

  @override
  String get contactsNoMatch => 'Semmi sem felel meg a keresésnek.';

  @override
  String get contactsNotFound => 'A névjegy nem található';

  @override
  String get contactsOnPhone => 'Ezen a telefonon';

  @override
  String get contactsPermissionAllow => 'Névjegyek engedélyezése';

  @override
  String get contactsPermissionDeniedText =>
      'A névjegyekhez való hozzáférés ki van kapcsolva a telefon beállításaiban. A névjegyek ezen az eszközön maradnak, és sosem töltődnek fel.';

  @override
  String get contactsPermissionText =>
      'A NeoPBX csak ezen az eszközön olvassa a telefon névjegyeit, és sosem tölti fel őket.';

  @override
  String get contactsPermissionTitle => 'Névjegyek ezen a telefonon';

  @override
  String get contactsPersonal => 'Személyes';

  @override
  String get contactsPhoneEmptyText => 'A telefon címjegyzékének telefonszámmal rendelkező névjegyei itt jelennek meg.';

  @override
  String get contactsPhoneEmptyTitle => 'Nincsenek névjegyek ezen a telefonon';

  @override
  String get contactsPhonebook => 'Telefonkönyv';

  @override
  String get contactsSearch => 'Névjegyek keresése';

  @override
  String get contactsSourceCompany => 'Céges telefonkönyv';

  @override
  String get contactsSourcePersonal => 'Személyes telefonkönyv';

  @override
  String get dayFriday => 'Péntek';

  @override
  String get dayMonday => 'Hétfő';

  @override
  String get daySaturday => 'Szombat';

  @override
  String get daySunday => 'Vasárnap';

  @override
  String get dayThursday => 'Csütörtök';

  @override
  String get dayTuesday => 'Kedd';

  @override
  String get dayWednesday => 'Szerda';

  @override
  String get decline => 'Elutasítás';

  @override
  String get deleteLabel => 'Törlés';

  @override
  String get desktopAppLockHint =>
      'Windows Hellóval, Touch ID-val vagy a számítógép jelszavával zárja az alkalmazás megnyitását. A bejövő hívások és értesítések továbbra is megjelennek.';

  @override
  String get desktopAppLockUnavailable => 'Előbb állítsd be a Windows Hellót vagy a Touch ID-t ezen a számítógépen.';

  @override
  String get desktopCallPageAnswered => 'Amikor felveszem';

  @override
  String desktopCallPageHint(String number) {
    return 'Egy webcím, amelyben $number áll a hívó száma helyén, például egy keresés az ügyfélrendszeredben. Hagyd üresen, ha semmit sem akarsz megnyitni.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Írj be egy https://-sel kezdődő webcímet, amely pontosan egyszer tartalmazza ezt: $number.';
  }

  @override
  String get desktopCallPageRinging => 'Amikor csörög';

  @override
  String get desktopCallPageTitle => 'Oldal a bejövő hívásokhoz';

  @override
  String get desktopClearSearch => 'Keresés törlése';

  @override
  String get desktopCloseToTray => 'Bezárás után is fusson';

  @override
  String get desktopDock => 'Rögzítés';

  @override
  String get desktopDockMainScreen => 'Fő képernyő';

  @override
  String desktopDockScreen(String number) {
    return '$number. képernyő';
  }

  @override
  String get desktopDockToEdge => 'Rögzítés a képernyő széléhez';

  @override
  String get desktopDockWhere => 'Hova rögzüljön a NeoPBX?';

  @override
  String get desktopDockWhereText =>
      'Ennek a képernyőnek mindkét oldalán másik monitor kezdődik. Válassz képernyőt és szélt.';

  @override
  String get desktopEnrolAccountNote =>
      'Folytatás előtt győződj meg róla, hogy megbízol ebben a telefonrendszerben. Ez a számítógép annak a fióknak a nevében jelentkezik be, amely a kódot létrehozta.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Ezen a számítógépen már be van jelentkezve $account ebbe a telefonrendszerbe. Ha folytatod, ez a bejelentkezés lecserélődik.';
  }

  @override
  String get desktopFaxBackgroundOff => 'A nyomatok a nyomtatási sorban várnak, amíg meg nem nyitod a NeoPBX-et.';

  @override
  String get desktopFaxBackgroundSwitch => 'A NeoPBX megnyitása, ha valamit nyomtatnak';

  @override
  String get desktopFaxNotSaved => 'A nyomtató beállításait nem sikerült menteni. Állítsd be újra a nyomtatót.';

  @override
  String get desktopFaxPopupAdd => 'Oldalak hozzáadása';

  @override
  String get desktopFaxPopupAnother => 'Újabb nyomtatás érkezett';

  @override
  String get desktopFaxPopupCancelled => 'A nyomtatás megszakadt.';

  @override
  String get desktopFaxPopupMore => 'További lehetőségek';

  @override
  String get desktopFaxPopupNotAllowed => 'Ez a fiók nem küldhet faxot. Semmi sem lett elküldve.';

  @override
  String get desktopFaxPopupPrintout => 'Nyomat';

  @override
  String get desktopFaxPopupReceiving => 'A nyomat fogadása';

  @override
  String get desktopFaxPopupWaitingServer => 'Várakozás a telefonrendszerre.';

  @override
  String get desktopFaxPreviewReadyOff => 'A nyomatok körülbelül egy másodperccel később jelennek meg.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Faxelőnézet készenlétben tartása';

  @override
  String get desktopFaxPrintoutsLostOne => '1 nyomat elveszett, amikor a NeoPBX bezárult. Nyomtasd ki újra.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return '$count nyomat elveszett, amikor a NeoPBX bezárult. Nyomtasd ki őket újra.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 nyomat vár';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count nyomat vár';
  }

  @override
  String get desktopFaxQuitBack => 'Vissza';

  @override
  String get desktopFaxQuitDiscard => 'Kilépés és elvetés';

  @override
  String get desktopFaxQuitUnknown =>
      'Lehet, hogy nyomatok várakoznak. Lépj vissza a nyomtató ellenőrzéséhez, vagy lépj ki, és vesd el a nyomatokat.';

  @override
  String get desktopFaxQuitWaitingOne => '1 nyomat vár, és el lesz vetve.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count nyomat vár, és el lesz vetve.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'Egy másik fiókból érkező nyomtatás el lett távolítva. A NeoPBX Fax csak a te fiókodból fogad nyomtatást.';

  @override
  String get desktopFaxRefusedFull => 'A nyomat nem lett átvéve: túl sok oldal vár. Előbb küldd el vagy töröld őket.';

  @override
  String get desktopFaxRemove => 'Nyomtató eltávolítása';

  @override
  String get desktopFaxSettingsTitle => 'Faxnyomtató';

  @override
  String get desktopFaxSetup => 'Nyomtató beállítása';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'A háttérben történő nyomtatáshoz indítsd újra a NeoPBX-et rendszergazdai jogosultság nélkül.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name kész.';
  }

  @override
  String get desktopFaxStateBusy => 'A nyomtató beállítása folyamatban';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'A faxnyomtató a(z) $host gépen van használatban.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return 'A(z) $name a korábbiak szerint működik. Egy frissítés befejezéséhez egy rendszergazda még egyszer beállítja.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'A számítógép egy másik nyomtatója már a faxnyomtató nevét viseli. Egy rendszergazda átnevezi vagy eltávolítja, majd beállítja a faxnyomtatót.';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'A fiókod nem adhat hozzá nyomtatót. Egy rendszergazda egyszer engedélyezheti.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Ezen a számítógépen nincs nyomtatási rendszer. A faxnyomtatóhoz telepítsd a CUPS-ot.';

  @override
  String get desktopFaxStatePolicyOff => 'A rendszergazda kikapcsolta a faxnyomtatót.';

  @override
  String get desktopFaxStatePortTaken =>
      'Egy másik program használja a faxnyomtató portját. Állítsd be a nyomtatót, hogy szabad portra kerüljön.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'A faxnyomtató nem tudja használni azt a mappát, ahol a NeoPBX az adatait tárolja. Fordulj a rendszergazdához.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name kész. A nyomatok a nyomtatási sorban várnak, amíg a NeoPBX be van zárva.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'Egy rendszergazdának újra be kell állítania a faxnyomtatót.';

  @override
  String get desktopFaxStateSignedOut =>
      'A nyomtató akkor jelenik meg, ha bejelentkeztél egy telefonrendszerbe, ahonnan küldhetsz faxot.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'A fiókoddal nem távolítható el a(z) $name nyomtató. Kérd meg a rendszergazdát, hogy távolítsa el a számítógép nyomtatóbeállításaiban.';
  }

  @override
  String get desktopFaxStorage => 'A faxnyomtató nem fér hozzá a kulcstartóhoz. Oldja fel, és próbálja újra.';

  @override
  String get desktopFaxUnavailable =>
      'A faxnyomtató nem érhető el. Ellenőrizze a számítógép nyomtatóit, majd próbálja újra.';

  @override
  String get desktopFaxUnreadable => 'A nyomatot nem sikerült beolvasni. Nyomtasd ki újra.';

  @override
  String get desktopIncomingTitle => 'Bejövő hívás';

  @override
  String get desktopKeepInTray => 'Az ablak bezárása után fusson tovább a tálcán';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => 'Szóköz';

  @override
  String get desktopLinkEmergency => 'Ez egy segélyhívó szám. Hívás előtt ellenőrizd.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Ebből: $scheme hivatkozás';
  }

  @override
  String get desktopLinkNoSystem => 'Előbb adj hozzá egy telefonrendszert, aztán nyisd meg újra a linket.';

  @override
  String get desktopLinkPrefill => 'Beírás a tárcsázóba';

  @override
  String get desktopLinkTitle => 'Hívás telefonhivatkozásból';

  @override
  String get desktopLogNotPrivate =>
      'A NeoPBX nem ír naplót, mert ezt a mappát nem tudja priváttá tenni. Törölje a mappát, majd indítsa újra a NeoPBX-et.';

  @override
  String get desktopLogNotWritten =>
      'A NeoPBX nem ír naplót, mert nem tud írni ebbe a mappába. Ellenőrizze a szabad lemezterületet, majd indítsa újra a NeoPBX-et.';

  @override
  String get desktopMicText =>
      'A NeoPBX-nek mikrofon kell a hívások indításához és fogadásához. Engedélyezd a mikrofont a NeoPBX számára a számítógép beállításaiban, majd gyere vissza.';

  @override
  String get desktopMoveBack => 'Vissza erre a számítógépre';

  @override
  String get desktopNameOnComputer => 'Név ezen a számítógépen';

  @override
  String get desktopNotifyPermissionOff => 'Az értesítések ki vannak kapcsolva a számítógép beállításaiban.';

  @override
  String get desktopOfflineTitle => 'A szerver nem érhető el';

  @override
  String get desktopOpenLinks => 'Telefonhivatkozások (tel:, callto: és sip:) megnyitása a NeoPBX-szel';

  @override
  String get desktopOpenLogFolder => 'Naplómappa megnyitása';

  @override
  String get desktopOpenSystemSettings => 'Rendszerbeállítások megnyitása';

  @override
  String get desktopPaperFailed => 'A számítógép nyomtatói nem olvashatók.';

  @override
  String desktopPaperRefused(String printers) {
    return 'Egy rendszergazda eltávolította: $printers. Kapcsold ki, majd be ezt, hogy újra elérhetők legyenek.';
  }

  @override
  String get desktopPaperSwitch => 'A fogadott faxok nyomtatása ennek a számítógépnek a nyomtatóin';

  @override
  String get desktopPasskeyNone => 'Ezen a számítógépen nem található hozzáférési kulcs ehhez a telefonrendszerhez.';

  @override
  String get desktopPhoneLinks => 'Telefonhivatkozások megnyitása a NeoPBX-ben';

  @override
  String desktopPolicyClosed(String reason) {
    return 'A számítógép házirendje nem olvasható: $reason. A faxnyomtató és a bejelentkezéskori indítás kikapcsolva marad, amíg nem olvasható.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'A számítógép házirendje nem olvasható: $reason. Továbbra is érvényes, amit legutóbb beállított.';
  }

  @override
  String get desktopPolicyNote => 'A rendszergazda ezen a számítógépen beállított néhányat ezek közül.';

  @override
  String get desktopPolicyReasonJson => 'a fájl nem érvényes JSON';

  @override
  String get desktopPolicyReasonLink => 'a fájl egy hivatkozás';

  @override
  String get desktopPolicyReasonOther => 'nem sikerült ellenőrizni';

  @override
  String get desktopPolicyReasonOwner => 'a tulajdonosa nem rendszergazda';

  @override
  String get desktopPolicyReasonSize => 'a fájl túl nagy';

  @override
  String get desktopPolicyReasonUnchecked => 'a fájlt nem sikerült ellenőrizni ezen a számítógépen';

  @override
  String get desktopPolicyReasonWritable => 'más fiókok módosíthatják a fájlt vagy a mappáját';

  @override
  String desktopPolicyRefused(String reason) {
    return 'Találtunk egy házirendfájlt, de nincs használatban: $reason.';
  }

  @override
  String get desktopPolicySet => 'A rendszergazda állította be';

  @override
  String desktopPopupOn(String line) {
    return 'Vonal: $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'Egy bontás még nem érkezett meg a szerverre, így a másik fél talán még kapcsolódik. Ha a NeoPBX tovább fut, elküldi a bontást, amint a szerver újra elérhető.';

  @override
  String get desktopRecoveryText =>
      'Mindegyik kód egyszer bejelentkeztet, ha már nem tudod használni ezt a számítógépet. Tartsd őket biztonságos helyen. Csak most látod őket.';

  @override
  String get desktopRemoveFromComputer => 'Eltávolítás erről a számítógépről';

  @override
  String get desktopRingDevice => 'Csörgés ezen';

  @override
  String get desktopRingDeviceGone => 'Nincs csatlakoztatva: a számítógép kimenetén cseng';

  @override
  String get desktopRingNeedsMicrophone => 'A headseten való csörgéshez a NeoPBX-nek mikrofonengedély kell.';

  @override
  String get desktopRingToneSystem => 'Alapértelmezett';

  @override
  String get desktopSameAsComputer => 'Mint a számítógép';

  @override
  String get desktopSearchAccount => 'fiók kiszolgáló cím';

  @override
  String get desktopSearchBrowser => 'URL CRM webhely böngésző hívó';

  @override
  String get desktopSearchChat => 'csevegés előnézet adatvédelem értesítések';

  @override
  String get desktopSearchClipboard => 'vágólap beillesztés telefonszám';

  @override
  String get desktopSearchDock => 'képernyő monitor dokkolás helyzet';

  @override
  String get desktopSearchLogout => 'kijelentkezés kilépés bontás';

  @override
  String get desktopSearchPrinter => 'nyomtató nyomtatás fax sor';

  @override
  String get desktopSearchShortcut => 'gyorsbillentyű billentyűkombináció';

  @override
  String get desktopSearchSound => 'csengés csengőhang hangszóró fejhallgató hangkimenet eszköz';

  @override
  String get desktopSearchStartup => 'automatikus indítás rendszerindítás bejelentkezés';

  @override
  String get desktopSearchStatus => 'jelenlét elérhetőség ne zavarjanak';

  @override
  String get desktopSearchSupport => 'támogatás súgó hibaelhárítás naplók';

  @override
  String get desktopSearchTheme => 'téma szín megjelenés éjszakai mód';

  @override
  String get desktopSearchTray => 'tálca háttér ablak bezárása';

  @override
  String get desktopSessionsEndThisComputer =>
      'Ez kijelentkezteti ezt a számítógépet ebből a telefonrendszerből. Később újra bejelentkezhetsz.';

  @override
  String get desktopSessionsThisComputer => 'Ez a számítógép';

  @override
  String get desktopSettingsKeyboard => 'Billentyűparancsok';

  @override
  String get desktopSettingsNoMatch => 'Egy beállítás sem felel meg a keresésnek.';

  @override
  String get desktopSettingsSearch => 'Beállítások keresése';

  @override
  String get desktopSettingsSound => 'Hang';

  @override
  String get desktopSetupPasskey => 'Hozzáférési kulcs ezen a számítógépen';

  @override
  String get desktopShortcutCallSelection => 'A kijelölt szám hívása';

  @override
  String get desktopShortcutCopy => 'Másoljon ki egy számot bármelyik programban, és nyomja meg a billentyűparancsot.';

  @override
  String get desktopShortcutInvalid =>
      'Ez a billentyűparancs nem működik. Használj egy módosítóbillentyűt, például Ctrl, Alt vagy Shift, egy billentyűvel, például Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Nincs';

  @override
  String get desktopShortcutPress => 'Nyomja le a billentyűket, vagy a Backspace-t, ha nem kell';

  @override
  String get desktopShortcutSelect =>
      'Jelöljön ki egy számot bármelyik programban, és nyomja meg a billentyűparancsot.';

  @override
  String get desktopShortcutTaken => 'Egy másik program használja ezt a billentyűparancsot. Válassz másikat.';

  @override
  String get desktopShortcutWayland =>
      'Ez az asztal nem ad billentyűparancsot alkalmazásoknak, amíg másik program van elöl.';

  @override
  String get desktopShortcutsTitle => 'Billentyűzet';

  @override
  String get desktopSignOutComputer => 'Kijelentkezés erről a számítógépről';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Ezen a számítógépen nem kapsz hívást a(z) $name rendszerből, amíg újra be nem jelentkezel.';
  }

  @override
  String get desktopSignOutSystem => 'Kijelentkezés ebből a telefonközpontból';

  @override
  String get desktopStartAtSignIn => 'A NeoPBX indítása, amikor bejelentkezel erre a számítógépre';

  @override
  String get desktopStartTitle => 'Indítás és telefonos linkek';

  @override
  String get desktopStartup => 'Indítás bejelentkezéskor';

  @override
  String get desktopStripAskBeforeCall => 'Kérdezzen, mielőtt a sávból hív';

  @override
  String desktopStripCallPerson(String name) {
    return 'Felhívod: $name?';
  }

  @override
  String get desktopStripEdge => 'Képernyő széle';

  @override
  String get desktopStripEdgeLeft => 'Bal';

  @override
  String get desktopStripEdgeRight => 'Jobb';

  @override
  String get desktopStripFold => 'Becsukás';

  @override
  String get desktopStripMacCovers =>
      'A macOS nem tart szabadon képernyőszélt az alkalmazásoknak, ezért más ablakok a NeoPBX alá kerülhetnek.';

  @override
  String get desktopStripNoDock =>
      'Ez az asztal nem enged helyet az alkalmazásoknak a képernyő szélén, ezért a NeoPBX normál ablakként nyílik meg.';

  @override
  String get desktopStripOpen => 'Megnyitás';

  @override
  String get desktopStripSearch => 'Név vagy szám';

  @override
  String desktopTrayCall(String name) {
    return '$name hívása';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Hívás innen: $system';
  }

  @override
  String get desktopTrayInCall => 'Hívásban';

  @override
  String get desktopTrayKeepRunning => 'Fusson tovább';

  @override
  String get desktopTrayQuit => 'Kilépés';

  @override
  String get desktopTrayReady => 'Hívásra kész';

  @override
  String get desktopTrayRinging => 'Hívás csörög';

  @override
  String get desktopTraySettings => 'Beállítások…';

  @override
  String get desktopTrayShow => 'A NeoPBX megjelenítése';

  @override
  String get desktopUpdateBadSignature =>
      'Egy frissítés nem ment át az ellenőrzésen: az aláírása nem a NeoPBX-é. Semmi sem lett telepítve.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'Megjelent a(z) $version verzió. Ezen a számítógépen a rendszergazda telepíti.';
  }

  @override
  String get desktopUpdateByItself => 'Frissítések telepítése, amikor a NeoPBX nincs használatban';

  @override
  String get desktopUpdateCheckFailed => 'A NeoPBX nem tudott frissítéseket keresni. Később újra megpróbálja.';

  @override
  String desktopUpdateFailed(String version) {
    return 'A(z) $version verziót nem sikerült telepíteni. A NeoPBX a korábbiak szerint fut tovább.';
  }

  @override
  String get desktopUpdateFailedShort => 'Sikertelen frissítés';

  @override
  String desktopUpdateInstall(String version) {
    return 'A(z) $version verzió telepítése';
  }

  @override
  String get desktopUpdateInterrupted =>
      'Egy korábbi szoftvertelepítés megszakadt ezen a számítógépen. A frissítés telepítése előtt egy rendszergazdának le kell futtatnia ezt: „sudo dpkg --configure -a”.';

  @override
  String get desktopUpdateLocked => 'Egy másik program éppen szoftvert telepít. Próbáld újra a frissítést később.';

  @override
  String get desktopUpdateNoSpace => 'Nincs elég szabad hely ezen a számítógépen a frissítéshez.';

  @override
  String get desktopUpdateNotWritable =>
      'A NeoPBX nem tudja lecserélni magát a mappájában. A frissítésekhez helyezd az AppImage-et egy olyan mappába, amelyet módosíthatsz.';

  @override
  String get desktopUpdateOthersOpen =>
      'Ezen a számítógépen valaki más nyitva tartja a NeoPBX-et. Telepítsd a frissítést, amikor bezárta.';

  @override
  String desktopUpdateReady(String version) {
    return 'A(z) $version verzió készen áll. A NeoPBX újraindul hozzá.';
  }

  @override
  String get desktopUpdateRestart => 'Újraindítás most';

  @override
  String get desktopUpdateWaiting =>
      'Ezen a számítógépen már folyamatban van egy NeoPBX-frissítés. Akkor települ, amikor a NeoPBX ott bezárult.';

  @override
  String get desktopUpdateWaitsFax => 'Egy fax még úton van a telefonrendszerhez. Indítsd újra, ha odaért.';

  @override
  String get desktopVoicemailMicDenied =>
      'A NeoPBX-nek mikrofon kell az üdvözlés felvételéhez. Engedélyezd a mikrofont a NeoPBX számára a számítógép beállításaiban, majd próbáld újra.';

  @override
  String get desktopWindowMaximize => 'Teljes méret';

  @override
  String get desktopWindowMinimize => 'Kis méret';

  @override
  String get desktopWindowRestore => 'Előző méret';

  @override
  String dialCallAgain(String name, String number) {
    return '$name újrahívása, $number';
  }

  @override
  String dialCallTarget(String name) {
    return '$name hívása';
  }

  @override
  String get dialErase => 'Utolsó karakter törlése';

  @override
  String dialExtension(String number) {
    return 'Mellék: $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Hívás, kitölti: $name';
  }

  @override
  String get dialHash => 'Kettőskereszt';

  @override
  String get dialNothingTyped => 'Nincs beírva semmi';

  @override
  String get dialPad => 'Tárcsázó';

  @override
  String get dialPaste => 'Beillesztés';

  @override
  String get dialPasteNotANumber => 'Ez nem tartalmaz telefonszámot.';

  @override
  String get dialPlaceholder => 'Írj be egy nevet vagy számot';

  @override
  String get dialPlus => 'Pluszjel hozzáadása';

  @override
  String get dialSmartPasteCallCopied => 'Másolt szám hívása';

  @override
  String get dialSmartPasteLabel => 'Szám a vágólapról';

  @override
  String get dialStar => 'Csillag';

  @override
  String get errorAddressBlocked => 'Az Ön címéről érkező kérések le vannak tiltva.';

  @override
  String get errorCertificateAuthority =>
      'Ez az eszköz nem bízik a cím tanúsítványát kiállító hitelesítésszolgáltatóban, ezért az alkalmazás nem csatlakozik.';

  @override
  String get errorCertificateExpired =>
      'Ennek a címnek a tanúsítványa lejárt vagy még nem érvényes, ezért az alkalmazás nem csatlakozik.';

  @override
  String get errorCertificateManaged =>
      'Ha a szervezetednek saját hitelesítésszolgáltatója van, a rendszergazda adja meg a NeoPBX számára az eszközkezelőben.';

  @override
  String get errorCertificateName =>
      'Az ezen a címen lévő tanúsítvány egy másik kiszolgálóé, ezért az alkalmazás nem csatlakozik.';

  @override
  String get errorNetwork => 'A szerver nem érhető el. Ellenőrizze a kapcsolatot, és próbálja újra.';

  @override
  String get errorNoPermission => 'Ehhez nincs jogosultsága. Forduljon egy rendszergazdához.';

  @override
  String get errorRateLimited => 'Túl sok kérés. Várjon egy kicsit, és próbálja újra.';

  @override
  String get errorServer => 'Hiba történt a kiszolgálón. Próbáld újra.';

  @override
  String get errorTryAgain => 'Újrapróbálás';

  @override
  String get faxActionFailed => 'Ez nem sikerült. Próbáld újra.';

  @override
  String get faxAllBoxes => 'Mind';

  @override
  String get faxAnswer => 'Válasz faxon';

  @override
  String get faxApiNoExtension => 'Faxküldéshez mellék kell.';

  @override
  String get faxApiNumberNotAllowed =>
      'A melléked nem hívhatja ezt a számot, így faxot sem kaphat tőled. Kérdezz meg egy rendszergazdát.';

  @override
  String get faxApiNumberUnreachable =>
      'Egyik vonal sem éri el ezt a számot. Ellenőrizd a számot, vagy kérdezz meg egy rendszergazdát.';

  @override
  String get faxApiPagesBusy => 'A szerver most sok faxoldalt rajzol. Próbáld újra néhány másodperc múlva.';

  @override
  String get faxApiRecipientEmergency => 'Fax soha nem megy segélyhívó számra. Inkább hívd fel a számot.';

  @override
  String get faxApiRecipientHelpLine => 'Fax soha nem megy segélyvonalra. Inkább hívd fel a számot.';

  @override
  String get faxApiRecipientInternal => 'Ez a belső szám nem faxfiók. Adj meg egy faxszámot.';

  @override
  String get faxApiRecipientOwnBox => 'Ez a fiók saját száma. Add meg a címzett faxszámát.';

  @override
  String get faxBack => 'Vissza a faxokhoz';

  @override
  String get faxCall => 'Hívás';

  @override
  String faxCancelMessage(String name) {
    return 'A fax nem megy el ide: $name. A már elküldött oldalak a címzettnél maradnak.';
  }

  @override
  String get faxCancelTitle => 'Leállítod ezt a faxot?';

  @override
  String get faxCancelled => 'A fax leállt.';

  @override
  String get faxCover => 'Fedőlap';

  @override
  String get faxDelete => 'Törlés';

  @override
  String get faxDeleteAsk => 'Törlés…';

  @override
  String get faxDeleteMessage => 'A fax mindenkinél eltűnik, aki ezt a fiókot olvassa.';

  @override
  String faxDeleteTitle(String name) {
    return 'Törlöd a faxot ($name)?';
  }

  @override
  String get faxDeleted => 'A fax törölve.';

  @override
  String get faxDocuments => 'Dokumentumok';

  @override
  String get faxDownloadPdf => 'Letöltés PDF-ként';

  @override
  String get faxErrorBarred => 'Ez a mellék nem hívhatja ezt a számot.';

  @override
  String get faxErrorBlocked => 'A szám tiltva van.';

  @override
  String get faxErrorBusy => 'A vonal foglalt volt.';

  @override
  String get faxErrorCallLimit => 'A feladó melléke elérte az egyik híváskorlátot.';

  @override
  String get faxErrorCancelled => 'A faxot megszakították.';

  @override
  String get faxErrorDocumentError => 'A fax dokumentumát nem lehetett beolvasni.';

  @override
  String get faxErrorFailed => 'A fax sikertelen volt.';

  @override
  String get faxErrorFaxFailed => 'A faxgépek nem tudták befejezni a faxot.';

  @override
  String get faxErrorHungUp => 'A másik fél a fax közben letette.';

  @override
  String get faxErrorIncomplete => 'Nem érkezett meg minden oldal.';

  @override
  String get faxErrorInterrupted => 'A szerver a fax közben újraindult.';

  @override
  String faxErrorLineDropped(String page) {
    return 'A vonal a(z) $page. oldalnál megszakadt.';
  }

  @override
  String get faxErrorMaybeSent =>
      'A szerver újraindult a fax közben, így lehet, hogy megérkezett a címzetthez. Mielőtt újra elküldöd, kérdezd meg őket.';

  @override
  String get faxErrorNegotiationFailed => 'A faxok nem tudtak megegyezni a küldés módjáról.';

  @override
  String get faxErrorNoAnswer => 'Senki sem vette fel.';

  @override
  String get faxErrorNoExtension => 'A feladónak nincs melléke.';

  @override
  String get faxErrorNoPages => 'Egyetlen oldal sem érkezett meg.';

  @override
  String get faxErrorNoRoute => 'Egyik kimenő szabály sem fedi le ezt a számot.';

  @override
  String get faxErrorNotAFax => 'A számon nem fax válaszolt.';

  @override
  String get faxErrorRecipientInvalid => 'Erre a számra nem mehet fax.';

  @override
  String get faxErrorRefused => 'Az erre a számra irányuló hívásokat elutasítják.';

  @override
  String get faxErrorSenderLeft => 'A feladó már nem küldhet ebből a fiókból.';

  @override
  String get faxErrorTimeout => 'A fax túl sokáig tartott.';

  @override
  String get faxErrorTooLarge => 'A fax túl nagy volt a tároláshoz.';

  @override
  String get faxErrorTransmissionFailed => 'Az oldalak nem mentek át hibátlanul.';

  @override
  String get faxErrorTrunksFailed => 'Egyik trönk sem tudta fogadni a hívást.';

  @override
  String get faxErrorUnavailable => 'A szám nem volt elérhető.';

  @override
  String get faxErrorUnknownNumber => 'A szám nem létezik.';

  @override
  String faxFileDown(String name) {
    return '$name lejjebb';
  }

  @override
  String faxFileRemove(String name) {
    return '$name eltávolítása';
  }

  @override
  String faxFileUp(String name) {
    return '$name feljebb';
  }

  @override
  String get faxFiles => 'Fájlok';

  @override
  String get faxForward => 'Továbbítás e-mailben…';

  @override
  String faxForwardDomains(String domains) {
    return 'Csak ezekben a tartományokban lévő címek: $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'nev@example.com';

  @override
  String get faxForwardSend => 'Továbbítás';

  @override
  String get faxForwardTitle => 'Továbbítás e-mailben';

  @override
  String get faxForwardTo => 'Címzett';

  @override
  String get faxForwardedOne => 'A fax e-mailben megy.';

  @override
  String get faxFrom => 'Feladó';

  @override
  String get faxLeftMinute => 'még körülbelül 1 perc';

  @override
  String faxLeftMinutes(String count) {
    return 'még körülbelül $count perc';
  }

  @override
  String get faxLeftSeconds => 'még néhány másodperc';

  @override
  String get faxLeftUnderMinute => 'még kevesebb mint egy perc';

  @override
  String get faxLoadFailed => 'A faxokat nem sikerült betölteni.';

  @override
  String get faxMarkUnread => 'Olvasatlannak jelölés';

  @override
  String faxMore(String name) {
    return 'Továbbiak a faxhoz ($name)';
  }

  @override
  String get faxMyBox => 'Személyes';

  @override
  String get faxNew => 'Új fax';

  @override
  String get faxNewTo => 'Új fax erre a számra';

  @override
  String get faxNoBoxText => 'Kérj faxfiókot a rendszergazdától.';

  @override
  String get faxNoBoxTitle => 'Nincs faxfiók';

  @override
  String get faxNoCamera => 'Ezen az eszközön nincs kamera a beolvasáshoz.';

  @override
  String get faxNoPictures =>
      'Ez a szerver nem tudja megjeleníteni az oldalakat. Töltsd le a PDF-et a fax elolvasásához.';

  @override
  String get faxNone => 'Még nincs fax.';

  @override
  String get faxNoneFound => 'Nincs egyező fax.';

  @override
  String get faxNote => 'Megjegyzés a fedőlapon';

  @override
  String get faxNotePlaceholder => 'Megjegyzés a címzettnek';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'A fax nem ment el ide: $name. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'A fax elment ide: $name.';
  }

  @override
  String faxPage(String page) {
    return '$page. oldal';
  }

  @override
  String faxPageOf(String page, String pages) {
    return '$page. oldal / $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count oldal';
  }

  @override
  String faxPagesOther(String count) {
    return '$count oldal';
  }

  @override
  String get faxPagesStrip => 'Oldalak';

  @override
  String get faxPhotos => 'Fotók';

  @override
  String get faxPreview => 'Oldalak, ahogy a címzett megkapja';

  @override
  String get faxPreviewEmpty => 'Adj hozzá egy dokumentumot vagy a fedőlapot az oldalak megtekintéséhez.';

  @override
  String get faxPreviewLoading => 'Oldalak előkészítése';

  @override
  String get faxPreviewTo => 'Kezdésként írj be egy faxszámot vagy nevet.';

  @override
  String get faxPrint => 'Nyomtatás';

  @override
  String get faxPrintAgain => 'Nyomtatás újra';

  @override
  String faxPrintCancelled(String printer) {
    return 'Nem lett kinyomtatva: $printer el lett távolítva.';
  }

  @override
  String get faxPrintElsewhere => 'Nyomtatás másik nyomtatón';

  @override
  String get faxPrintElsewhereNone => 'Nincs másik kész nyomtató.';

  @override
  String faxPrintFailed(String printer) {
    return 'Nem lett kinyomtatva itt: $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Kinyomtatva itt: $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Nyomtatás itt: $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Lehet, hogy már ki lett nyomtatva itt: $printer. Nézd meg ott, mielőtt újra nyomtatod.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Erre vár: $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Elvetés';

  @override
  String get faxPrintoutsDiscardMessage => 'Törlődnek erről a számítógépről. A küldéshez nyomtassa ki őket újra.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Elveti a várakozó nyomatot?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Elvet $count várakozó nyomatot?';
  }

  @override
  String get faxPrintoutsJoin => 'Oldalainak hozzáadása ehhez a faxhoz';

  @override
  String faxPrintoutsMoreOne(String count) {
    return 'Még $count nyomat vár';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return 'Még $count nyomat vár';
  }

  @override
  String get faxPrintoutsOpen => 'Megnyitás';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count nyomat vár $time óta';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count nyomat vár $time óta';
  }

  @override
  String get faxProgressConnected => 'Kapcsolódva';

  @override
  String get faxProgressDialling => 'Tárcsáz';

  @override
  String faxProgressFailed(String reason) {
    return 'Nem ment el. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Nem érkezett meg. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return '$page. oldal fogadása, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, új próba: $time ($attempt/$attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return '$page. oldal küldése / $pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return '$page. oldal küldése / $pages';
  }

  @override
  String get faxProgressWaiting => 'Küldésre vár';

  @override
  String get faxReasonBusy => 'Foglalt';

  @override
  String get faxReasonCallLimit => 'Híváskorlát elérve';

  @override
  String get faxReasonFailed => 'Sikertelen';

  @override
  String get faxReasonFaxFailed => 'A faxgépek nem értették egymást';

  @override
  String get faxReasonHungUp => 'A másik fél letette';

  @override
  String get faxReasonNoAnswer => 'Nincs válasz';

  @override
  String get faxReasonTimeout => 'Túl sokáig tartott';

  @override
  String get faxReasonTrunksFailed => 'Nincs szabad vonal';

  @override
  String get faxReasonUnavailable => 'Nem elérhető';

  @override
  String get faxReceived => 'fogadott';

  @override
  String get faxRefuseCorrupt => 'Egy fájl nem olvasható. Nyisd meg, mentsd újra PDF-ként, és add hozzá újra.';

  @override
  String get faxRefuseFailed => 'A faxot most nem lehet előkészíteni. Próbáld újra egy kicsit később.';

  @override
  String get faxRefuseNoExtension => 'Faxküldéshez mellék kell. Kérj egyet a rendszergazdától.';

  @override
  String get faxRefuseNumber => 'Ez nem faxszám. Ellenőrizd, és írd be újra.';

  @override
  String get faxRefusePdf =>
      'Ez a szerver nem olvas PDF-et. Add hozzá az oldalakat képként, vagy kérd meg a rendszergazdát, hogy telepítse a poppler-utils csomagot.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'A fájlok nagyobbak, mint $size. Hagyj ki néhányat, vagy szkenneld kisebb felbontással.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Egy fax legfeljebb $pages oldal. Hagyj ki oldalakat, vagy küldj két faxot.';
  }

  @override
  String get faxRefuseUnsupported => 'Ez a fájl se nem PDF, se nem kép. Mentsd PDF-ként, és add hozzá újra.';

  @override
  String get faxRetried => 'A fax újra megy.';

  @override
  String get faxScan => 'Beolvasás';

  @override
  String get faxScanAgain => 'Újra';

  @override
  String get faxScanCrop => 'Húzd a sarkokat az oldal széleihez.';

  @override
  String faxScanName(String page) {
    return '$page. beolvasás';
  }

  @override
  String get faxScanUse => 'Oldal használata';

  @override
  String get faxSearch => 'Keresés a faxokban';

  @override
  String get faxSearchPlaceholder => 'Név, szám vagy tárgy';

  @override
  String get faxSend => 'Fax küldése';

  @override
  String get faxSendAgain => 'Küldés újra';

  @override
  String get faxSendNow => 'Küldés';

  @override
  String faxSendPagesOne(String count) {
    return '$count oldal küldése';
  }

  @override
  String faxSendPagesOther(String count) {
    return '$count oldal küldése';
  }

  @override
  String get faxSent => 'küldött';

  @override
  String get faxShare => 'PDF megosztása';

  @override
  String get faxStageDone => 'Kész';

  @override
  String get faxStatusCancelled => 'Megszakítva';

  @override
  String get faxStop => 'Fax leállítása';

  @override
  String get faxSwitch => 'Hangposta vagy fax';

  @override
  String faxTabNew(String count) {
    return 'Hangposta és fax, $count új';
  }

  @override
  String get faxTo => 'Címzett';

  @override
  String get faxToChange => 'Másik címzett';

  @override
  String get faxToPlaceholder => 'Faxszám vagy név';

  @override
  String get faxUnknownNumber => 'Ismeretlen szám';

  @override
  String get faxUnread => 'olvasatlan';

  @override
  String forwardActiveAll(String number) {
    return 'Minden hívás ide megy: $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Foglaltság esetén a hívások ide mennek: $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'A nem fogadott hívások ide mennek: $number';
  }

  @override
  String get forwardTurnOff => 'Kikapcsolás';

  @override
  String forwardingAllCallers(String when) {
    return '$when: minden hívó';
  }

  @override
  String get forwardingAllCallersShort => 'Minden hívó';

  @override
  String get forwardingBoxUnknown => 'Egy hangposta, amelyet nem látsz';

  @override
  String get forwardingBusyNow => 'Foglalt';

  @override
  String get forwardingCallerPattern => 'Hívók';

  @override
  String get forwardingCallerPatternHint =>
      'Egy szám, egy mellékállomás, anonymous, vagy számjegyek *-gal az elején vagy a végén. Üresen minden hívó.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Hívók: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'Az átirányítást időközben módosították. Most az érvényes állapot látható; végezd el újra a módosítást.';

  @override
  String get forwardingChooseBox => 'Válassz hangpostát';

  @override
  String get forwardingChooseExtension => 'Válassz mellékállomást';

  @override
  String get forwardingColDays => 'Napok';

  @override
  String get forwardingDaysEvery => 'Minden nap';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, $from és $to között';
  }

  @override
  String get forwardingDaysWeekdays => 'Hétfőtől péntekig';

  @override
  String get forwardingDaysWeekend => 'Hétvége';

  @override
  String get forwardingDid => 'Hívott szám';

  @override
  String get forwardingDidHint => 'Csak az erre a számra érkező hívások. Üresen minden hívás.';

  @override
  String forwardingDidLine(String number) {
    return 'Ide: $number';
  }

  @override
  String get forwardingDndNote =>
      'A Ne zavarj egyik eszközt sem csengeti. A hívások oda mennek, ahová az alábbi szabályok mondják, vagy véget érnek. Segélyhívás után egy órán át a külső hívások mégis csengenek, mert a segélyszolgálat visszahívhat.';

  @override
  String get forwardingDuration => 'Meddig';

  @override
  String get forwardingDurationHint => 'Utána az állapot visszaáll az előzőre.';

  @override
  String get forwardingDurationNone => 'Amíg meg nem változtatom';

  @override
  String get forwardingExceptionAdd => 'Kivétel hozzáadása';

  @override
  String get forwardingExceptionAddTitle => 'Kivétel hozzáadása';

  @override
  String get forwardingExceptionDelete => 'Törlés';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Törlöd a(z) $name kivételt? A hívásai ismét az állapot szabályait követik.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Kivétel törlése';

  @override
  String get forwardingExceptionDeleted => 'A kivétel törölve.';

  @override
  String get forwardingExceptionDestination => 'Hová mennek a hívások';

  @override
  String get forwardingExceptionEdit => 'Szerkesztés';

  @override
  String get forwardingExceptionEditTitle => 'Kivétel szerkesztése';

  @override
  String get forwardingExceptionName => 'Név';

  @override
  String get forwardingExceptionNameHint => 'Hogy újra megtaláld, például Hamburgi iroda.';

  @override
  String get forwardingExceptionSave => 'Kivétel mentése';

  @override
  String get forwardingExceptionSaved => 'A kivétel mentve.';

  @override
  String get forwardingExceptionUnnamed => 'Név nélkül';

  @override
  String get forwardingExceptionsEmpty => 'Nincsenek kivételek. Minden hívás az állapot szabályait követi.';

  @override
  String get forwardingExceptionsNote =>
      'A kivételek az állapot szabályai előtt jönnek, ebben a sorrendben. Az első, amely illik a hívóra, a számra és az időre, viszi a hívást.';

  @override
  String get forwardingExceptionsTitle => 'Kivételek';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: külső hívók';
  }

  @override
  String get forwardingFollowHours => 'Állapot váltása a nyitvatartás szerint';

  @override
  String get forwardingFollowHoursHint => 'A kézzel beállított állapot a nyitvatartás következő váltásáig érvényes.';

  @override
  String get forwardingFrom => 'Ettől';

  @override
  String get forwardingHoursInvalid => 'Add meg mindkét időpontot, vagy egyiket sem, és két különbözőt.';

  @override
  String get forwardingHoursNote =>
      'Napok nélkül minden nap számít. Időpontok nélkül az egész nap számít. Az időpontok az osztály időzónájában értendők.';

  @override
  String get forwardingHoursTitle => 'Napok és időpontok';

  @override
  String get forwardingIgnoreRingGroups => 'Hagyj ki a csengetési csoportok hívásaiból';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: e telefonrendszer hívói';
  }

  @override
  String get forwardingLoadFailed => 'Ezt nem sikerült betölteni.';

  @override
  String get forwardingMessage => 'Üzenet';

  @override
  String get forwardingMessageHint => 'Mások az állapotod mellett látják, például 14 órától újra itt.';

  @override
  String get forwardingMobileConfirm => 'Hívások fogadása a mobilon az 1-es gombbal';

  @override
  String get forwardingMobileConfirmHint =>
      'A mobil hangjelzést hall, és az 1-gyel veszi fel a hívást. Ha a mobil hangpostája veszi fel, a hívás fogadatlannak számít.';

  @override
  String get forwardingMobileNumber => 'Mobilszám';

  @override
  String get forwardingMobileNumberHint =>
      'A szám, amelyet a Saját mobil hív. A hívás úgy megy ki, mint egy általad indított hívás, a híváskorlátozásoddal.';

  @override
  String get forwardingMobileTitle => 'Saját mobil';

  @override
  String get forwardingMultipleCalls => 'További hívások fogadása hívás közben';

  @override
  String get forwardingMultipleCallsHint => 'Ki: amíg hívásban vagy, az új hívások a foglalt szabályt követik.';

  @override
  String get forwardingNameCustom1 => 'Az első saját állapot neve';

  @override
  String get forwardingNameCustom2 => 'A második saját állapot neve';

  @override
  String get forwardingNamesNote => 'A két saját állapot általad adott neve. Üresen a telefonrendszer nevét kapja.';

  @override
  String get forwardingNamesTitle => 'Állapotok nevei';

  @override
  String get forwardingNoExtension =>
      'A fiókodnak nincs mellékállomása, így állapota és átirányítása sincs. Kérj egyet egy rendszergazdától.';

  @override
  String get forwardingOfficeHoursTitle => 'Nyitvatartás';

  @override
  String get forwardingPickPlace => 'Válassz célt';

  @override
  String get forwardingPush => 'Értesítsd az alkalmazásokat a bejövő hívásokról';

  @override
  String get forwardingQueues => 'Várólisták';

  @override
  String get forwardingQueuesHint =>
      'Mit tesz ez az állapot a sorbejelentkezéseiddel. A kijelentkezés kivesz a soraidból, és visszavesz, amint olyan állapotot választasz, amely nem jelentkeztet ki.';

  @override
  String get forwardingQueuesKeep => 'Maradjanak, ahogy vannak';

  @override
  String get forwardingQueuesLogIn => 'Bejelentkezés a várólistáimba';

  @override
  String get forwardingQueuesLogOut => 'Kijelentkezés a várólistáimból';

  @override
  String get forwardingRebound => 'Csörögjön újra itt, ha ott senki sem veszi fel';

  @override
  String get forwardingRingDevices => 'Csengessenek az eszközeim';

  @override
  String get forwardingRingDevicesHint => 'Kikapcsolva minden hívás azonnal a nincs válasz szabályhoz kerül.';

  @override
  String get forwardingRingMobile => 'Egyszerre csengessen a mobilom is';

  @override
  String get forwardingRingMobileHint => 'Ehhez lent egy mobilszám kell.';

  @override
  String get forwardingRingSeconds => 'Csengetési idő másodpercben';

  @override
  String get forwardingRingSecondsHint =>
      'Meddig csengenek az eszközök, mielőtt a hívás fogadatlannak számít. A 0 a mellékállomás csengetési idejét használja.';

  @override
  String get forwardingRingSecondsInvalid => 'A csengetési idő 0 vagy 5–600 másodperc.';

  @override
  String get forwardingRulesNote =>
      'Válassz egy állapotot, és add meg, hová mennek a hívásai. E telefonrendszer hívói és a külső hívók különböző helyre mehetnek.';

  @override
  String get forwardingRulesTitle => 'Átirányítás állapot szerint';

  @override
  String get forwardingSameForAll => 'Minden hívónak ugyanaz';

  @override
  String get forwardingSave => 'Átirányítás mentése';

  @override
  String get forwardingSaveFailed => 'Az átirányítást nem sikerült menteni.';

  @override
  String get forwardingSaved => 'Az átirányítás mentve.';

  @override
  String get forwardingSendTo => 'A hívások küldése ide';

  @override
  String get forwardingSkipHolidays => 'Ünnepnapokon nem';

  @override
  String get forwardingStatusCustom1 => 'Ebéd';

  @override
  String get forwardingStatusCustom2 => 'Üzleti út';

  @override
  String get forwardingTargetBusy => 'Foglaltjelzés';

  @override
  String get forwardingTargetCallFlow => 'Hívásfolyam';

  @override
  String get forwardingTargetExtension => 'Másik mellékállomás';

  @override
  String get forwardingTargetExternal => 'Külső szám';

  @override
  String get forwardingTargetFax => 'Faxdoboz';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'A(z) $status egyik szabályából hiányzik a mellékállomás vagy a szám.';
  }

  @override
  String get forwardingTargetMenu => 'Menü';

  @override
  String get forwardingTargetMissing => 'Válassz mellékállomást, vagy adj meg egy számot.';

  @override
  String get forwardingTargetMyMobile => 'Saját mobil';

  @override
  String get forwardingTargetNone => 'Sehová, a hívás vége';

  @override
  String get forwardingTargetQueue => 'Várólista';

  @override
  String get forwardingTargetRingGroup => 'Csengetési csoport';

  @override
  String get forwardingTargetUnknown => 'Nem látható cél';

  @override
  String get forwardingTargetVoicemail => 'Hangposta';

  @override
  String get forwardingTo => 'Eddig';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Eddig: $at, utána $status';
  }

  @override
  String get forwardingWhenBreak => 'Szünetekben';

  @override
  String get forwardingWhenBusy => 'Ha foglalt';

  @override
  String get forwardingWhenBusyHint => 'Ha nem fogadsz több hívást, vagy elutasítasz egyet.';

  @override
  String get forwardingWhenClosed => 'Nyitvatartáson kívül';

  @override
  String get forwardingWhenHoliday => 'Ünnepnapokon';

  @override
  String get forwardingWhenNoAnswer => 'Ha senki nem veszi fel';

  @override
  String get forwardingWhenNoAnswerHint => 'A csengetési idő után, vagy azonnal, ha egy eszköz sem csenget.';

  @override
  String get forwardingWhenOpen => 'Nyitvatartás alatt';

  @override
  String get forwardingWhenTimes => 'Napokon és időpontokban';

  @override
  String get forwardingWhenUnregistered => 'Ha egy eszköz sincs online';

  @override
  String get forwardingWhenUnregisteredHint =>
      'Ha egyik telefonod, alkalmazásod vagy webes telefonod sincs bejelentkezve.';

  @override
  String get hold => 'Tartás';

  @override
  String get keypad => 'Billentyűzet';

  @override
  String get knockAdmit => 'Beengedés';

  @override
  String knockCount(String count) {
    return 'Várakozik: $count';
  }

  @override
  String get knockDeny => 'Elutasítás';

  @override
  String get knockFailed => 'Ez nem sikerült. Próbáld újra.';

  @override
  String get knockJoin => 'Csatlakozás';

  @override
  String knockMore(String count) {
    return 'Még $count várakozik';
  }

  @override
  String get knockNone => 'Most senki sem vár';

  @override
  String get knockNotice => 'Valaki a megbeszélésére vár';

  @override
  String get knockPersonal => 'Személyes szoba';

  @override
  String get knockTitle => 'Akik a megbeszéléseire várnak';

  @override
  String get microphone => 'Mikrofon';

  @override
  String get mute => 'Némítás';

  @override
  String get password => 'Jelszó';

  @override
  String get phoneDeviceDisabled =>
      'Ez az eszköz ki van kapcsolva a hívásokhoz. Kérd meg egy rendszergazdát, hogy kapcsolja be.';

  @override
  String get phoneDeviceRemoved =>
      'Ez az eszköz el lett távolítva. Csatlakozzon újra, ha innen szeretne hívásokat indítani és fogadni.';

  @override
  String get phoneNoCalls => 'Ezen az eszközön most nincsenek hívások.';

  @override
  String get phoneReplaced => 'A telefont az alkalmazás egy másik példányában nyitották meg.';

  @override
  String get phoneServerRefused => 'A szerver nem fogadta el ezt az eszközt.';

  @override
  String get phoneSetupCopy => 'Hivatkozás másolása';

  @override
  String get phoneSetupExpired => 'A beállítási hivatkozás lejárt.';

  @override
  String get phoneSetupHide => 'Elrejtés';

  @override
  String get phoneSetupLink => 'A telefonos alkalmazás beállítási hivatkozása';

  @override
  String get phoneSetupQr => 'A telefonos alkalmazás beállítási QR-kódja';

  @override
  String get phoneSetupReplace => 'Csere';

  @override
  String get phoneSetupScan =>
      'Olvasd be ezt a kódot a NeoPBX alkalmazásban. A hivatkozás egyszer használható, és öt perc után lejár.';

  @override
  String get phoneSetupShow => 'QR-kód megjelenítése';

  @override
  String get phoneSetupTitle => 'A telefonos alkalmazás beállítása';

  @override
  String get phoneSignInUnreadable =>
      'Az alkalmazás nem tudja olvasni a mentett bejelentkezést. Oldd fel a kulcstartót, vagy jelentkezz be újra.';

  @override
  String get pushCheckBattery =>
      'Az akkumulátorkímélés megakadályozhatja a hívások csörgését, amikor a NeoPBX a háttérben fut.';

  @override
  String get pushCheckDoNotDisturb =>
      'A Ne zavarjanak mód visszatartja a hívásokat. Engedélyezze mindenki hívását, hogy csörögjenek.';

  @override
  String get pushCheckFullScreen => 'A hívások nem tölthetik ki a képernyőt, amikor a telefon zárolva van.';

  @override
  String get pushCheckMicrophone => 'A mikrofon ki van kapcsolva a NeoPBX számára. A másik fél nem hallja Önt.';

  @override
  String get pushCheckNotifications =>
      'Az értesítések ki vannak kapcsolva a NeoPBX számára. Bezárt alkalmazásnál a hívások talán nem jelennek meg.';

  @override
  String get pushChecksOk => 'Ezen a telefonon semmi sem akadályozza a hívások csörgését.';

  @override
  String get pushChecksText => 'Ellenőrizze, hogy a hívások bezárt NeoPBX mellett is elérik ezt a telefont.';

  @override
  String get pushChecksTitle => 'Hívások bezárt alkalmazásnál';

  @override
  String get pushEndedOffline => 'A hívás akkor ért véget, amikor ez a telefon offline volt.';

  @override
  String get pushNewFax => 'Új fax';

  @override
  String get pushNewVoicemail => 'Új hangüzenet';

  @override
  String get pushOnlyWhileOpen =>
      'Ebben a változatban nincs push szolgáltatás, ezért a hívások csak akkor érkeznek meg, amikor a NeoPBX nyitva van.';

  @override
  String get pushProvisionalCaller => 'NeoPBX-hívás';

  @override
  String get pushTestButton => 'Teszthívás küldése erre a telefonra';

  @override
  String get pushTestCallName => 'NeoPBX teszthívás';

  @override
  String get pushTestLost =>
      'A teszthívás elhagyta a telefonrendszert, de nem érte el ezt a telefont. Ellenőrizze a fenti pontokat.';

  @override
  String get pushTestRang => 'A teszthívás csörgött ezen a telefonon.';

  @override
  String get pushTestRefused =>
      'A push szolgáltatás elutasította a teszthívást. Kérje meg a rendszergazdát, hogy ellenőrizze a push továbbítót.';

  @override
  String get pushTestSent =>
      'Most zárja be az alkalmazást vagy zárolja a telefont. A teszthívás 10 másodperc múlva csörög.';

  @override
  String get pushTestUnknown => 'A telefonrendszer nem tudja megmondani, mi lett a teszthívással.';

  @override
  String get pushTestWaiting => 'A teszthívás úton van.';

  @override
  String get queuesActionFailed => 'Ez nem sikerült. Próbáld újra.';

  @override
  String get queuesEndBreak => 'Szünet vége';

  @override
  String get queuesLogInAll => 'Bejelentkezés mindenhova';

  @override
  String get queuesLogOutAll => 'Kijelentkezés mindenhonnan';

  @override
  String get queuesLoggedIn => 'Bejelentkezve';

  @override
  String queuesLoggedInTo(String name) {
    return 'Bejelentkezve ide: $name';
  }

  @override
  String get queuesMineFailed => 'A várólistáid nem tölthetők be.';

  @override
  String get queuesOnBreakSince => 'Szüneten ekkor óta:';

  @override
  String get queuesStateAvailable => 'Szabad';

  @override
  String get queuesStateBusy => 'Hívásban';

  @override
  String get queuesStateLoggedOut => 'Kijelentkezve';

  @override
  String get queuesStateOnBreak => 'Szüneten';

  @override
  String get queuesStateRinging => 'Cseng';

  @override
  String get queuesStateWrapUp => 'Utómunka';

  @override
  String get queuesTakeBreak => 'Szünet tartása';

  @override
  String get queuesTitle => 'Saját várólistáim';

  @override
  String get readOnlyPage => 'Ezt az oldalt megtekintheti, de nem módosíthatja.';

  @override
  String get recentAddContact => 'Hozzáadás a névjegyekhez';

  @override
  String get recentAll => 'Mind';

  @override
  String get recentCallBack => 'Visszahívás';

  @override
  String get recentContactsDenied => 'Engedélyezd a névjegyeket a telefon beállításaiban a szám mentéséhez.';

  @override
  String get recentCopyNumber => 'Szám másolása';

  @override
  String get recentDetailFailed => 'A hívás részleteit nem sikerült betölteni.';

  @override
  String get recentEarpiece => 'Hallgató';

  @override
  String get recentElsewhere => 'Valaki más vette fel';

  @override
  String get recentEmptyIncoming => 'Nincs bejövő hívás.';

  @override
  String get recentEmptyMissed => 'Nincs nem fogadott hívás.';

  @override
  String get recentEmptyOutgoing => 'Nincs kimenő hívás.';

  @override
  String get recentEmptyText => 'Az eszközeiden indított és fogadott hívások itt jelennek meg.';

  @override
  String get recentEmptyTitle => 'Még nincsenek hívások';

  @override
  String get recentFactCall => 'Hívás';

  @override
  String get recentFactDevice => 'Eszköz';

  @override
  String get recentFactLength => 'Hossz';

  @override
  String get recentFactLine => 'Vonal';

  @override
  String get recentFactQuality => 'Minőség';

  @override
  String get recentFactQueue => 'Sor';

  @override
  String get recentFactWhen => 'Mikor';

  @override
  String get recentHelpLine => 'Segélyvonal';

  @override
  String get recentHiddenNumber => 'Rejtett szám';

  @override
  String get recentIncoming => 'Bejövő';

  @override
  String get recentLoadFailed => 'A hívásokat nem sikerült betölteni.';

  @override
  String get recentLoadMore => 'Továbbiak betöltése';

  @override
  String get recentMissed => 'Nem fogadott';

  @override
  String get recentMissedAsFax => 'Nem fogadott hívás, faxgépnek hangzott';

  @override
  String get recentNoExtension => 'A fiókodhoz még nincs mellék rendelve.';

  @override
  String get recentOpenDialPad => 'Billentyűzet megnyitása';

  @override
  String get recentOutgoing => 'Kimenő';

  @override
  String get recentPause => 'Szünet';

  @override
  String get recentPlay => 'Lejátszás';

  @override
  String get recentPlayerFailed => 'A hangot nem lehetett lejátszani.';

  @override
  String get recentPosition => 'Pozíció';

  @override
  String get recentRecordingForbidden => 'Ezen a szerveren nem hallgathatsz meg felvételeket.';

  @override
  String get recentRecordingProcessing => 'A felvétel előkészítés alatt áll.';

  @override
  String get recentRecordingTitle => 'Felvétel';

  @override
  String get recentSavedContact => 'Mentve a névjegyekhez';

  @override
  String recentSpeakerChannel(String channel) {
    return '$channel. beszélő';
  }

  @override
  String get recentSummaryTitle => 'Összefoglaló';

  @override
  String get recentTranscribe => 'Átírás';

  @override
  String get recentTranscriptLoadFailed => 'Az átiratot nem sikerült betölteni.';

  @override
  String get recentTranscriptNone => 'Nincs átirat.';

  @override
  String get recentTranscriptPending => 'Az átirat készül.';

  @override
  String get recentTranscriptSilent => 'Senki sem beszélt benne.';

  @override
  String get recentTranscriptTitle => 'Átirat';

  @override
  String get record => 'Felvétel';

  @override
  String get recordingsActionFailed => 'Ez nem sikerült. Próbáld újra.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from – $to';
  }

  @override
  String get recordingsDelete => 'Törlés';

  @override
  String get recordingsDeleteConfirm => 'A felvétel törlődik a szerveren és az archívumban. Ez nem vonható vissza.';

  @override
  String get recordingsDeleteTitle => 'Törlöd ezt a felvételt?';

  @override
  String get recordingsEmpty => 'Még egy hívást sem rögzítettünk.';

  @override
  String get recordingsLoadFailed => 'A felvételeket nem lehetett betölteni.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: nincs felvéve';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: nincs felvéve ettől: $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: nincs felvéve $from és $to között';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: nincs felvéve eddig: $to';
  }

  @override
  String get recordingsNotPlayable => 'Ennek a felvételnek nincs lejátszható fájlja.';

  @override
  String get recordingsTitle => 'Felvételek';

  @override
  String get recoveryCode => 'Helyreállító kód';

  @override
  String get refresh => 'Frissítés';

  @override
  String get retry => 'Újra';

  @override
  String get save => 'Mentés';

  @override
  String get sessionsAppHeading => 'Alkalmazás-munkamenetek';

  @override
  String get sessionsBrowserHeading => 'Böngészős munkamenetek';

  @override
  String get sessionsBrowserWebOnly => 'A böngészős munkamenetek csak a webes konzolon tekinthetők meg és zárhatók le.';

  @override
  String get sessionsEmpty => 'Nincsenek munkamenetek.';

  @override
  String get sessionsEnd => 'Befejezés';

  @override
  String get sessionsEndFailed => 'A munkamenetet nem sikerült befejezni.';

  @override
  String get sessionsEndThisPhone =>
      'Ez kijelentkezteti ezt a telefont ebből a telefonrendszerből. Később újra bejelentkezhetsz.';

  @override
  String sessionsLastSeen(String time) {
    return 'Utoljára aktív: $time';
  }

  @override
  String get sessionsLoadFailed => 'A munkameneteket nem sikerült betölteni.';

  @override
  String get sessionsOwnNote => 'Hol van most bejelentkezve a fiókod.';

  @override
  String get sessionsSignOutEverywhere => 'Kijelentkezés mindenhol…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'A fiókod minden munkamenete véget ér, ez is. Utána újra bejelentkezel.';

  @override
  String sessionsStartedAt(String date) {
    return 'Bejelentkezve: $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Bejelentkezve: $date, innen: $ip';
  }

  @override
  String get sessionsTitle => 'Munkamenetek';

  @override
  String get sessionsUnknownDevice => 'Ismeretlen böngésző';

  @override
  String get settingsAbout => 'Névjegy';

  @override
  String get settingsAllowNotifications => 'Értesítések engedélyezése';

  @override
  String get settingsAppLock => 'Alkalmazászár';

  @override
  String get settingsAppLock15m => '15 perc';

  @override
  String get settingsAppLock1m => '1 perc';

  @override
  String get settingsAppLock30m => '30 perc';

  @override
  String get settingsAppLock5m => '5 perc';

  @override
  String get settingsAppLockAfter => 'Zárolás ennyi idő után';

  @override
  String get settingsAppLockHint =>
      'Ujjlenyomattal, arcfelismeréssel vagy a telefon képernyőzárával zárolja az alkalmazás megnyitását, és elrejti a tartalmat az alkalmazásváltóban. A bejövő hívások és az értesítések továbbra is megjelennek.';

  @override
  String get settingsAppLockImmediately => 'Azonnal';

  @override
  String get settingsAppLockUnavailable =>
      'Először állíts be ujjlenyomatot, arcfelismerést vagy képernyőzárat a telefon beállításaiban.';

  @override
  String get settingsAppLockedReason => 'NeoPBX feloldása';

  @override
  String get settingsAppLockedTitle => 'A NeoPBX zárolva van';

  @override
  String get settingsAppUnlock => 'Feloldás';

  @override
  String get settingsAppearance => 'Megjelenés';

  @override
  String get settingsCallWaiting => 'Hívásvárakoztatás';

  @override
  String get settingsCalls => 'Hívások';

  @override
  String get settingsClose => 'Beállítások bezárása';

  @override
  String get settingsDefaultRoute => 'Alapértelmezett hangút';

  @override
  String get settingsDeviceOffline => 'Offline';

  @override
  String get settingsDeviceOnline => 'Online';

  @override
  String get settingsDevicesEmpty => 'Nincs regisztrált eszköz.';

  @override
  String get settingsDevicesHeading => 'Regisztrált eszközök';

  @override
  String get settingsDevicesNoPermission => 'Csak rendszergazdák láthatják a telefonrendszer eszközeit.';

  @override
  String get settingsDiagnostics => 'Diagnosztika mentése';

  @override
  String get settingsDiagnosticsFailed => 'A diagnosztikai fájl mentése nem sikerült.';

  @override
  String get settingsDiagnosticsHint => 'Tokenek, telefonszámok és nevek nélküli fájlt ír.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'A diagnosztika mentve ide: $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Ha egy hívás rosszul sikerült, mentse ezt el közvetlenül utána, és küldje el a fájlt a telefonrendszer üzemeltetőjének.';

  @override
  String get settingsForwarding => 'Átirányítás';

  @override
  String get settingsForwardingTitle => 'Állapot és átirányítás';

  @override
  String get settingsGallery => 'Komponensgaléria';

  @override
  String get settingsInputLevel => 'Bemeneti szint';

  @override
  String get settingsLanguage => 'Nyelv';

  @override
  String get settingsLicences => 'Licencek';

  @override
  String get settingsLicencesNotices => 'Harmadik féltől származó közlemények';

  @override
  String get settingsLicencesPackages => 'Csomagok';

  @override
  String get settingsMoveDown => 'Mozgatás lefelé';

  @override
  String get settingsMoveUp => 'Mozgatás felfelé';

  @override
  String get settingsNoiseDefault => 'Zajcsökkentés alapértelmezés szerint';

  @override
  String get settingsNotifications => 'Értesítések';

  @override
  String get settingsNotifyCalls => 'Bejövő hívások';

  @override
  String get settingsNotifyFax => 'Faxok';

  @override
  String get settingsNotifyHidePreview => 'Feladó és üzenetszöveg elrejtése';

  @override
  String get settingsNotifyHidePreviewHint => 'Csak a NeoPBX és az Új üzenet jelenik meg, gyors válasz nélkül.';

  @override
  String get settingsNotifyMeetings => 'Megbeszélések';

  @override
  String get settingsNotifyMessages => 'Üzenetek';

  @override
  String get settingsNotifyMissed => 'Nem fogadott hívások';

  @override
  String get settingsNotifyOngoing => 'Folyamatban lévő hívások';

  @override
  String get settingsNotifyPermissionOff => 'Az értesítések ki vannak kapcsolva a telefon beállításaiban.';

  @override
  String get settingsNotifyVoicemail => 'Hangposta';

  @override
  String get settingsOpenPhoneSettings => 'Telefonbeállítások megnyitása';

  @override
  String get settingsPermissionDefault => 'Még nem kérdezte';

  @override
  String get settingsPermissionDenied => 'Letiltva';

  @override
  String get settingsPermissionGranted => 'Engedélyezve';

  @override
  String get settingsPhoneCallList => 'Hívások megjelenítése a telefon híváslistájában';

  @override
  String get settingsPhoneSystemActive => 'A tárcsázó innen hív';

  @override
  String get settingsPhoneSystemName => 'Név ezen a telefonon';

  @override
  String get settingsPhoneSystemRename => 'Átnevezés';

  @override
  String get settingsPhoneSystemRenameTitle => 'Telefonrendszer átnevezése';

  @override
  String get settingsPlayTone => 'Csengőhang lejátszása';

  @override
  String get settingsRemove => 'Eltávolítás erről a telefonról';

  @override
  String get settingsRemoveEmergency => 'Segélyhívás van folyamatban. Előbb bontsd a hívást.';

  @override
  String get settingsRemoveText =>
      'Az alkalmazás kijelentkezik, és elfelejti ezt a telefonrendszert. Később újra hozzáadhatod.';

  @override
  String settingsRemoveTitle(String name) {
    return 'Eltávolítod: $name?';
  }

  @override
  String get settingsRingTone => 'Csengőhang';

  @override
  String get settingsRingToneSystem => 'A telefon alapértelmezése';

  @override
  String get settingsRouteBluetooth => 'Bluetooth vagy headset';

  @override
  String get settingsRouteEarpiece => 'Telefon';

  @override
  String get settingsRouteSpeaker => 'Hangszóró';

  @override
  String get settingsRunSetup => 'Beállítás újraindítása';

  @override
  String get settingsSameAsPhone => 'Mint a telefonon';

  @override
  String get settingsSecurity => 'Biztonság';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: szerver $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: a verzió nem érhető el';
  }

  @override
  String get settingsSessionsAndDevices => 'Munkamenetek és eszközök';

  @override
  String get settingsSessionsThisPhone => 'Ez a telefon';

  @override
  String get settingsSignInAgain => 'Bejelentkezés újra';

  @override
  String get settingsSignOutAfterCall => 'A hívás végén kijelentkezik.';

  @override
  String get settingsSignOutNotDeleted =>
      'Kijelentkezve. A mentett bejelentkezést még nem sikerült törölni erről az eszközről. A NeoPBX újra megpróbálja.';

  @override
  String get settingsSignOutPhone => 'Kijelentkezés ezen a telefonon';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Amíg újra be nem jelentkezel, nem kapsz hívásokat innen: $name.';
  }

  @override
  String get settingsSmartPaste => 'Intelligens beillesztés';

  @override
  String get settingsSmartPasteHint => 'Hívás vagy beillesztés felajánlása, ha telefonszám van a vágólapon.';

  @override
  String get settingsStaySignedIn => 'Bejelentkezve marad';

  @override
  String get settingsStopTest => 'Leállítás';

  @override
  String get settingsTestMic => 'Mikrofon tesztelése';

  @override
  String get settingsTestSpeaker => 'Teszthang lejátszása';

  @override
  String get settingsTitle => 'Beállítások';

  @override
  String get settingsToneBright => 'Élénk';

  @override
  String get settingsToneChord => 'Akkord';

  @override
  String get settingsToneClassic => 'Klasszikus';

  @override
  String get settingsToneSoft => 'Lágy';

  @override
  String settingsVersion(String version) {
    return 'Verzió: $version';
  }

  @override
  String get settingsVibration => 'Rezgés';

  @override
  String get setupAudioText => 'Mondj valamit. A sáv mozog, amikor a mikrofon hall téged.';

  @override
  String get setupAudioTitle => 'Teszteld a hangot';

  @override
  String get setupMicAllow => 'Mikrofon engedélyezése';

  @override
  String get setupMicAllowed => 'A mikrofon engedélyezve van.';

  @override
  String get setupMicText =>
      'A NeoPBX-nek a mikrofonra van szüksége hívások indításához és fogadásához. Hang csak hívás közben továbbítódik.';

  @override
  String get setupNotificationsAllowed => 'Az értesítések engedélyezve vannak.';

  @override
  String get setupNotificationsText => 'A NeoPBX értesítésekkel jelzi a bejövő hívásokat, üzeneteket és hangpostát.';

  @override
  String get setupPlayTestSound => 'Teszt hang lejátszása';

  @override
  String get setupSkip => 'Kihagyás';

  @override
  String get setupStart => 'Kezdés';

  @override
  String setupStep(String current, String total) {
    return '$current. lépés / $total';
  }

  @override
  String get setupSystemText =>
      'A tárcsázóról indított hívások ezen a telefonrendszeren mennek át. Később a Beállításokban adhatsz hozzá másikat.';

  @override
  String get setupSystemTitle => 'Válaszd ki a telefonrendszered';

  @override
  String get signIn => 'Bejelentkezés';

  @override
  String get signInAddressNotAllowed => 'Ez a telefonrendszer nem érhető el a címedről.';

  @override
  String get signInCode => 'Kód';

  @override
  String get signInCodeText =>
      'Nyisd meg a hitelesítő alkalmazást, és írd be a hat számjegyet, amelyet ehhez a telefonrendszerhez mutat.';

  @override
  String get signInCodeTitle => 'Add meg a kódot';

  @override
  String get signInEnrolAccountNote =>
      'Folytatás előtt győződj meg róla, hogy megbízol ebben a telefonrendszerben. A telefon abba a fiókba jelentkezik be, amely a kódot létrehozta.';

  @override
  String get signInEnrolCameraDenied =>
      'Engedélyezd a kamera hozzáférését a telefon beállításaiban a QR-kód beolvasásához, vagy importálj inkább beállítási fájlt.';

  @override
  String get signInEnrolCameraUnavailable =>
      'Ezen az eszközön nincs elérhető kamera. Importálj inkább beállítási fájlt.';

  @override
  String get signInEnrolConfirm => 'Bejelentkezés ebbe a telefonrendszerbe';

  @override
  String get signInEnrolExpired =>
      'Ez a beállítási kód lejárt vagy már felhasználták. Készíts újat a webes konzolon, és próbáld újra.';

  @override
  String get signInEnrolInvalid => 'Ez a beállítási kód vagy fájl érvénytelen.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Ezen a telefonon már be van jelentkezve $account ezen a telefonrendszeren. A folytatás lecseréli azt a bejelentkezést.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Telefonrendszer: $host';
  }

  @override
  String get signInEnrolTitle => 'Beállítás megerősítése';

  @override
  String get signInErrorUnknown => 'Valami hiba történt. Próbáld újra.';

  @override
  String get signInImportFile => 'Beállítási fájl importálása';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Fiók: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Ez a kód nem működik. Kérj újat attól, aki adta.';

  @override
  String get signInInviteNeedsBrowser =>
      'Ez a telefonrendszer második faktort kér, amelyet ez az alkalmazás nem tud beállítani. Nyisd meg a hivatkozást böngészőben, válassz jelszót, majd jelentkezz be itt.';

  @override
  String get signInInviteNote =>
      'Csak akkor folytasd, ha ez te vagy, és megbízol ebben a telefonrendszerben. Utána kiválasztod, hogyan jelentkezel be.';

  @override
  String get signInInviteTitle => 'A meghívód';

  @override
  String get signInMustEnrol =>
      'A telefonrendszered először második faktort kér. Állítsd be a webes konzolon, majd jelentkezz be itt.';

  @override
  String get signInNoKeyring =>
      'Ezen a számítógépen nincs kulcstartó, amely biztonságban tartaná a bejelentkezésedet. Állítsd be a GNOME Keyringet vagy a KWalletet, majd próbáld újra.';

  @override
  String get signInNoMethods => 'Ez a telefonrendszer nem kínál bejelentkezési módot ehhez az alkalmazáshoz.';

  @override
  String get signInOtherAddress => 'Másik cím használata';

  @override
  String get signInPasskey => 'Bejelentkezés jelkulccsal';

  @override
  String get signInPasskeyFailed => 'A bejelentkezés a jelkulccsal nem sikerült.';

  @override
  String get signInPasskeyNone => 'Ezen a telefonon nem található hozzáférési kulcs ehhez a telefonrendszerhez.';

  @override
  String signInPresetServer(String host) {
    return 'Ezt a kiszolgálót a rendszergazda állította be: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Bejelentkezés ezzel: $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'A bejelentkezés ezen keresztül nem fejeződött be: $name.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Ez a telefonrendszer még nem tudja beléptetni az alkalmazást ezen keresztül: $name. Jelentkezz be a jelszavaddal, vagy kérdezd a rendszergazdát.';
  }

  @override
  String get signInRecoverySaved => 'Elmentettem';

  @override
  String get signInRecoveryText =>
      'Ha elveszíted ezt a telefont, minden kód egyszer bejelentkeztet. Tartsd őket biztonságos helyen. Csak most látod őket.';

  @override
  String get signInRecoveryTitle => 'Mentsd el a helyreállító kódokat';

  @override
  String get signInScanQr => 'QR-kód beolvasása';

  @override
  String get signInSessionAfterCall => 'A munkameneted véget ért. A hívás után jelentkezz be újra.';

  @override
  String get signInSessionEnded => 'A munkameneted véget ért a szerveren, ezért újra be kell jelentkezned.';

  @override
  String get signInSessionMigrated =>
      'Az alkalmazás frissítette a bejelentkezés módját, ezért újra be kell jelentkezned.';

  @override
  String get signInSessionNotSaved =>
      'Az új bejelentkezést nem sikerült menteni ezen az eszközön. Oldd fel az eszközt vagy a kulcstartóját, ellenőrizd a tárhelyet, majd jelentkezz be újra.';

  @override
  String get signInSessionReused =>
      'A bejelentkezés egy régebbi másolatát használták, ezért biztonsági okból megszűnt. Jelentkezz be újra, és nézd meg a Munkamenetek között, van-e ismeretlen eszköz.';

  @override
  String get signInSessionUnknown => 'Ez a telefonrendszer már nem ismeri ezt a bejelentkezést. Jelentkezz be újra.';

  @override
  String get signInSetupNewPassword => 'Új jelszó';

  @override
  String get signInSetupPasskey => 'Azonosítókulcs ezen a telefonon';

  @override
  String get signInSetupPasswordMismatch => 'A két jelszó eltér.';

  @override
  String get signInSetupRepeatPassword => 'Jelszó még egyszer';

  @override
  String get signInSetupSavePassword => 'Jelszó mentése';

  @override
  String get signInSetupText => 'Mostantól ezzel jelentkezel be. Senki más nem tudja meg, a rendszergazdád sem.';

  @override
  String get signInSetupTitle => 'Válaszd ki, hogyan jelentkezel be';

  @override
  String signInTitle(String name) {
    return 'Bejelentkezés: $name';
  }

  @override
  String get signInUseAppCode => 'Az alkalmazás kódjának használata';

  @override
  String get signInUseRecovery => 'Helyreállító kód használata';

  @override
  String get signOut => 'Kijelentkezés';

  @override
  String get speaker => 'Hangszóró';

  @override
  String get speechMakeTranscript => 'Átírás';

  @override
  String get speechMakeTranscriptAgain => 'Újbóli átírás';

  @override
  String get speechSummaryPending => 'Az összefoglaló készül.';

  @override
  String get speechSummaryTitle => 'Összefoglaló';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Nincs átirat: $reason';
  }

  @override
  String get speechTranscriptPending => 'Az átirat készül.';

  @override
  String get speechTranscriptSilent => 'Senki sem beszélt benne.';

  @override
  String get speechTranscriptTitle => 'Átirat';

  @override
  String get statusActive => 'Aktív';

  @override
  String get statusAvailable => 'Elérhető';

  @override
  String get statusAvailableDetail => 'A hívások minden eszközödön csengenek';

  @override
  String get statusAway => 'Távol';

  @override
  String get statusAwayDetail => 'A hívások továbbra is csengenek, a csapat látja, hogy távol vagy';

  @override
  String statusChange(String status) {
    return 'Állapotod: $status. Állapot módosítása';
  }

  @override
  String get statusClear => 'Állapot törlése';

  @override
  String get statusCustomTime => 'Időpont választása';

  @override
  String get statusDnd => 'Ne zavarj';

  @override
  String get statusDndDetail => 'A hívások a hangpostára mennek';

  @override
  String get statusDuration1h => '1 óra';

  @override
  String get statusDuration2h => '2 óra';

  @override
  String get statusDuration30m => '30 perc';

  @override
  String get statusDuration4h => '4 óra';

  @override
  String get statusDuration8h => '8 óra';

  @override
  String get statusNoRingDetail => 'A hívások nem csörögnek az eszközeiden';

  @override
  String get statusRevertTo => 'Utána visszaállítás erre';

  @override
  String get statusSave => 'Mentés';

  @override
  String get statusTitle => 'Állapotod';

  @override
  String statusUntilShort(String time) {
    return '$time-ig';
  }

  @override
  String get stayChannel => 'Kapcsolat';

  @override
  String get stayConnecting => 'Kapcsolódás';

  @override
  String stayMissed(String time) {
    return 'A NeoPBX le volt állítva. A hívások nem csörögtek ettől kezdve: $time.';
  }

  @override
  String get stayOffline => 'A hívások most nem csörögnek';

  @override
  String get stayOpenAgain => 'Nyisd meg a NeoPBX-et, hogy újra kapcsolódjon.';

  @override
  String get stayReady => 'Készen áll a hívásokra';

  @override
  String get staySetting => 'Maradjon kapcsolatban a hívásokhoz';

  @override
  String get staySettingText =>
      'Az alkalmazásnak nincs push szolgáltatása, ezért kapcsolatban marad, hogy bezárva is csörögjön. Ez meríti az akkumulátort.';

  @override
  String staySystemsAway(String names) {
    return 'Nincs kapcsolat: $names';
  }

  @override
  String get stepUpCode => 'Kód az alkalmazásodból';

  @override
  String get stepUpCodeHint => 'Vagy az egyik helyreállító kódod.';

  @override
  String get stepUpCodeRequired => 'Add meg a kódot.';

  @override
  String get stepUpConfirm => 'Megerősítés';

  @override
  String get stepUpFailed => 'A jelszó vagy a kód hibás.';

  @override
  String get stepUpMessage => 'Ehhez a módosításhoz újra kell a jelszavad.';

  @override
  String get stepUpPasskey => 'Jelkulcs használata';

  @override
  String get stepUpPasskeyFailed => 'Nem sikerült. A PIN nélküli biztonsági kulcshoz a jelszavad is kell.';

  @override
  String get stepUpPassword => 'A jelszavad';

  @override
  String get stepUpPasswordRequired => 'Add meg a jelszavad.';

  @override
  String stepUpProvider(String name) {
    return 'Erősítsd meg itt: $name, hogy te vagy az. A böngésződben nyílik meg, utána visszatérsz az alkalmazásba.';
  }

  @override
  String get stepUpProviderContinue => 'Tovább';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Ezen az eszközön egyetlen böngésző sem tudta megnyitni ezt: $name. Telepítsen vagy kapcsoljon be egy böngészőt, és próbálja újra.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name megerősítette, hogy te vagy az, de nem közölte, mikor jelentkeztél be, ezért a NeoPBX nem fogadhatja el. Egy rendszergazdának be kell állítania, hogy $name elküldje a bejelentkezés idejét.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name nem kért újra bejelentkezést, ezért nem tudta megerősíteni, hogy te vagy az. Jelentkezz ki itt: $name, jelentkezz be újra, és próbáld meg még egyszer.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Itt: $name, valaki más nevében jelentkeztél be. Jelentkezz be a saját fiókoddal, és próbáld újra.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name nem erősítette meg, hogy te vagy az. Az ottani bejelentkezést megszakították vagy elutasították.';
  }

  @override
  String get stepUpProviderSignedOut =>
      'Közben kijelentkeztettünk. Jelentkezz be újra, és végezd el még egyszer a módosítást.';

  @override
  String get stepUpProviderTooLate => 'A megerősítés túl sokáig tartott. Próbáld újra.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name most nem érhető el. Próbáld újra egy kicsit később.';
  }

  @override
  String get stepUpTitle => 'Erősítsd meg, hogy te vagy';

  @override
  String get stop => 'Leállítás';

  @override
  String get systemsAdd => 'Telefonrendszer hozzáadása';

  @override
  String systemsDetail(String name, String number) {
    return '$name, mellék: $number';
  }

  @override
  String get systemsHeading => 'Telefonrendszerek';

  @override
  String get systemsSignedOut => 'Kijelentkezve';

  @override
  String get systemsTitle => 'Telefonrendszer';

  @override
  String get tabsChat => 'Csevegés';

  @override
  String get tabsContacts => 'Névjegyek';

  @override
  String get tabsFax => 'Fax';

  @override
  String get tabsRecent => 'Legutóbbi';

  @override
  String tabsRecentCount(String count) {
    return 'Legutóbbi ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Legutóbbi, $count nem fogadott';
  }

  @override
  String get tabsTeam => 'Csapat';

  @override
  String get tabsVoicemail => 'Hangposta';

  @override
  String get teamAllDepartments => 'Minden osztály';

  @override
  String get teamChatAction => 'Csevegés';

  @override
  String get teamDepartment => 'Osztály';

  @override
  String get teamEmptyText => 'A kollégáid és az állapotuk itt jelennek meg.';

  @override
  String get teamEmptyTitle => 'Nincs megjeleníthető kolléga';

  @override
  String get teamEveryone => 'Mindenki';

  @override
  String teamExtensionLine(String number) {
    return '$number mellék';
  }

  @override
  String get teamFavourite => 'Kedvenc';

  @override
  String get teamFavouriteFailed => 'A kedvenc mentése nem sikerült. Próbáld újra.';

  @override
  String get teamFavourites => 'Kedvencek';

  @override
  String get teamFavouritesOnly => 'Csak a kedvencek megjelenítése';

  @override
  String get teamLoadFailed => 'A kollégákat nem sikerült betölteni.';

  @override
  String get teamNobodyMatches => 'Senki sem felel meg a csapatból.';

  @override
  String get teamNumbers => 'Számok';

  @override
  String get teamPresenceOffline => 'Offline';

  @override
  String get teamPresenceOnCall => 'Hívásban';

  @override
  String get teamPresenceOnHold => 'Tartva';

  @override
  String get teamPresenceRinging => 'Csörög';

  @override
  String get teamQueueBreak => 'Szüneten';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, senki sem várakozik';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count várakozik';
  }

  @override
  String get teamSearch => 'Keresés a csapatban';

  @override
  String get teamStatusCustom1 => 'Ebéd';

  @override
  String get teamStatusCustom2 => 'Üzleti út';

  @override
  String get teamStatusNote => 'Állapot';

  @override
  String get themeDark => 'Sötét';

  @override
  String get themeLight => 'Világos';

  @override
  String get today => 'Ma';

  @override
  String get undo => 'Visszavonás';

  @override
  String get updateAllow => 'Az Android egyszer megkérdezi, hogy a NeoPBX telepítheti-e a saját frissítéseit.';

  @override
  String get updateAllowButton => 'Engedélyezés';

  @override
  String get updateBlocked => 'Ez a telefon nem engedi a frissítést. Kérdezd meg a rendszergazdádat.';

  @override
  String get updateBusy => 'Hívás közben vagy fax küldése alatt nem. Próbáld újra utána.';

  @override
  String get updateByAdmin => 'Ezt az alkalmazást a rendszergazdád frissíti.';

  @override
  String updateDeveloper(String version) {
    return 'Az Android nem fogadta el a(z) $version verziót: a Google még nem ismeri a fejlesztőjét. A telefon fejlesztői beállításai engedélyezhetik az ilyen alkalmazásokat.';
  }

  @override
  String get updateInstall => 'Frissítés';

  @override
  String get updateInstallText =>
      'A NeoPBX egy pillanatra bezárul. A hívások rögtön utána újra csörögnek, még mielőtt megnyitnád.';

  @override
  String get updateLook => 'Frissítések keresése';

  @override
  String get updateLooking => 'Frissítések keresése…';

  @override
  String get updateNetwork =>
      'Az Android nem tudta ellenőrizni a frissítést. Csatlakoztasd a telefont az internethez, és próbáld újra.';

  @override
  String get updateNoPackage => 'Az új verzióhoz nincs csomag ehhez az eszközhöz.';

  @override
  String get updateNoSpace => 'Nincs elég hely a telefonon a frissítéshez.';

  @override
  String get updateOtherApp => 'Az az alkalmazás frissíti is a NeoPBX-et, amelyik telepítette.';

  @override
  String get updateOwnBuild => 'Ezt a példányt nem a NeoPBX készítette, ezért nem kap tőle frissítést.';

  @override
  String updateReady(String version) {
    return 'A(z) $version verzió készen áll.';
  }

  @override
  String get updateTitle => 'Frissítések';

  @override
  String get updateUpToDate => 'A NeoPBX naprakész.';

  @override
  String updateWaitsWifi(String version) {
    return 'Megjelent a(z) $version verzió. Letöltődik, amint a telefon Wi-Fin van.';
  }

  @override
  String get updateWifiOnly => 'Letöltés csak Wi-Fin';

  @override
  String get username => 'Felhasználónév';

  @override
  String get voicemailAccessDenied =>
      'Nincs jogosultságod ennek a hangpostafióknak a megtekintéséhez vagy módosításához.';

  @override
  String get voicemailActionFailed => 'Ez nem sikerült. Próbáld újra.';

  @override
  String get voicemailActiveGreeting => 'Aktív üdvözlés';

  @override
  String get voicemailAudioFailed => 'A felvételt nem sikerült lejátszani. Próbáld újra.';

  @override
  String get voicemailAudioOutput => 'Hangkimenet';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Hangkimenet: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Ki: a hívók nem hagyhatnak üzenetet';

  @override
  String get voicemailBoxPicker => 'Hangposta';

  @override
  String get voicemailCallBack => 'Visszahívás';

  @override
  String get voicemailChatUnavailable => 'Nem sikerült megnyitni a csevegést ezzel a kollégával.';

  @override
  String get voicemailColCaller => 'Hívó';

  @override
  String get voicemailColLength => 'Hossz';

  @override
  String get voicemailColReceived => 'Érkezett';

  @override
  String get voicemailDelete => 'Üzenet törlése';

  @override
  String get voicemailDeletedDone => 'Az üzenet törölve.';

  @override
  String get voicemailDeliveryAttach => 'E-mail a felvétellel';

  @override
  String get voicemailDeliveryAttachDelete => 'E-mail a felvétellel, utána törlés';

  @override
  String get voicemailDeliveryNone => 'Nincs e-mail';

  @override
  String get voicemailDeliveryNotify => 'E-mail egy hivatkozással';

  @override
  String get voicemailEarpiece => 'Beszédhangszóró';

  @override
  String get voicemailEmptyFiltered => 'Egy üzenet sem felel meg a szűrőnek.';

  @override
  String get voicemailEmptyText => 'A neked szóló üzenetek és a meghallgatható postafiókok itt jelennek meg.';

  @override
  String get voicemailEmptyTitle => 'Nincsenek üzenetek';

  @override
  String get voicemailFilterAll => 'Mind';

  @override
  String get voicemailFilterHeard => 'Meghallgatott';

  @override
  String get voicemailFilterNew => 'Új';

  @override
  String get voicemailForward => 'Továbbítás';

  @override
  String get voicemailForwardHint => 'A hangposta másolatot kap; ez megtartja az üzenetet.';

  @override
  String get voicemailForwardPick => 'Válassz hangpostát';

  @override
  String get voicemailForwardTitle => 'Az üzenet továbbítása';

  @override
  String voicemailForwardedDone(String box) {
    return 'Egy másolat ment ide: $box.';
  }

  @override
  String get voicemailGreetingBusy => 'Hívásban';

  @override
  String get voicemailGreetingBusyHint => 'Akkor szól, amikor másik hívásban vagy.';

  @override
  String get voicemailGreetingByPhone => 'Telefonon felvéve';

  @override
  String get voicemailGreetingDefault => 'Alapértelmezett bemondás';

  @override
  String get voicemailGreetingDelete => 'Köszöntés törlése';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Törlöd a(z) $greeting köszöntést? Újra az alapértelmezett bemondás szól.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Törlöd ezt a köszöntést?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'A(z) $greeting köszöntés törölve.';
  }

  @override
  String get voicemailGreetingName => 'A neved';

  @override
  String get voicemailGreetingNameHint => 'Az alapértelmezett bemondásban hangzik el a szám helyett.';

  @override
  String get voicemailGreetingRecordedState => 'Felvéve';

  @override
  String get voicemailGreetingTemporary => 'Ideiglenes';

  @override
  String get voicemailGreetingTemporaryHint => 'A többi helyett szól, amíg be van kapcsolva, például szabadság idején.';

  @override
  String get voicemailGreetingUnavailable => 'Nem elérhető';

  @override
  String get voicemailGreetingUnavailableHint => 'Akkor szól, ha senki nem veszi fel, vagy egy telefon sincs online.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'A(z) $greeting köszöntés mentve.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Feltöltve';

  @override
  String get voicemailGreetingsFailed => 'A köszöntések betöltése nem sikerült.';

  @override
  String get voicemailGroupAdmin => 'Hangposta';

  @override
  String get voicemailGroupMenu => 'Behívási menü';

  @override
  String get voicemailGroupMenuDesc =>
      'Tárcsázd a *97-et egy telefonon, vagy hívj be kívülről, és add meg a hangpostát és a PIN-jét.';

  @override
  String get voicemailGroupTemporary => 'Ideiglenes köszöntés';

  @override
  String get voicemailHeadphones => 'Fejhallgató';

  @override
  String get voicemailLanguageDe => 'Német';

  @override
  String get voicemailLanguageDefault => 'Mint az osztályé';

  @override
  String get voicemailLanguageEn => 'Angol';

  @override
  String get voicemailListFailed => 'Az üzenetek betöltése nem sikerült.';

  @override
  String get voicemailListen => 'Meghallgatás';

  @override
  String get voicemailLoadFailed => 'A hangpostáid betöltése nem sikerült.';

  @override
  String get voicemailLoadMore => 'Több megjelenítése';

  @override
  String get voicemailLockedUntil => 'Hibás PIN-ek miatt zárolva eddig:';

  @override
  String get voicemailMailAddressInvalid => 'Adj meg egy érvényes e-mail-címet, vagy hagyd üresen.';

  @override
  String get voicemailMarkHeard => 'Megjelölés meghallgatottként';

  @override
  String get voicemailMarkNew => 'Megjelölés újként';

  @override
  String get voicemailMicDeniedText =>
      'A NeoPBX-nek szüksége van a mikrofonra az üdvözlés felvételéhez. Kapcsold be a mikrofont a NeoPBX számára a telefon beállításaiban, majd próbáld újra.';

  @override
  String voicemailNewCount(String count) {
    return '$count új';
  }

  @override
  String get voicemailNoBox => 'A fiókodnak nincs melléke, ezért hangpostája sincs.';

  @override
  String get voicemailNoForwardTargets => 'Nincs más elérhető hangpostafiók a továbbításhoz.';

  @override
  String get voicemailPause => 'Szünet';

  @override
  String get voicemailPinAgain => 'Ugyanaz a PIN még egyszer';

  @override
  String get voicemailPinChange => 'PIN módosítása…';

  @override
  String get voicemailPinChoose => 'PIN megadása…';

  @override
  String get voicemailPinInvalid => 'Adj meg 4–12 számjegyet.';

  @override
  String get voicemailPinMismatch => 'A két PIN nem egyezik.';

  @override
  String get voicemailPinNew => 'Új PIN';

  @override
  String get voicemailPinRules =>
      'Csak számjegyek, legalább négy. Az ismétlődő számjegyeket, az 1234-hez hasonló sorokat és a mellék számát elutasítjuk.';

  @override
  String get voicemailPinSave => 'PIN mentése';

  @override
  String get voicemailPinSaved => 'A PIN mentve.';

  @override
  String get voicemailPinSetHelp => 'A hangpostának van PIN-je.';

  @override
  String get voicemailPinUnsetHelp => 'PIN nélkül a hangposta csak a saját telefonjairól nyílik meg.';

  @override
  String get voicemailPlay => 'Lejátszás';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Lejátszási sebesség: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Felvétel újra';

  @override
  String voicemailRecordGreeting(String greeting) {
    return '$greeting felvétele';
  }

  @override
  String get voicemailRecording => 'Felvétel folyamatban';

  @override
  String get voicemailScrubPosition => 'Pozíció az üzenetben';

  @override
  String get voicemailSelectMessage => 'Válassz egy üzenetet a meghallgatáshoz és az átirat elolvasásához.';

  @override
  String get voicemailSetDelivery => 'E-mail az új üzenetekről';

  @override
  String get voicemailSetDeliveryHelp => 'Az alábbi címre megy, különben a fiók címére.';

  @override
  String get voicemailSetEnabled => 'A hívók hagyhatnak üzenetet';

  @override
  String get voicemailSetEnabledHelp => 'Ki: senki nem éri el a hangpostát, és az üzenetjelző lámpa sötét marad.';

  @override
  String get voicemailSetLanguage => 'A bemondások nyelve';

  @override
  String get voicemailSetLanguageHelp => 'Amit a hívók és a behívási menü hallanak.';

  @override
  String get voicemailSetLocked => 'Zárolás';

  @override
  String get voicemailSetMailAddress => 'E-mail-cím';

  @override
  String get voicemailSetMailAddressHelp => 'Üres: a fiókod címe.';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => 'Az üzenet előtt mondja be, ki hívott';

  @override
  String get voicemailSetPlayReceivedAt => 'Mondja be, mikor érkezett az üzenet';

  @override
  String get voicemailSetSkipPin => 'Nincs PIN a saját telefonjaimról';

  @override
  String get voicemailSetSkipPinHelp => 'A *97 valamelyik eszközödön azonnal megnyitja a hangpostát.';

  @override
  String get voicemailSetTakeUnanswered => 'A fel nem vett hívások fogadása';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Ha egyik átirányítási szabály sem veszi át a fel nem vett, foglalt vagy telefont nem találó hívást, ide kerül.';

  @override
  String get voicemailSetTemporary => 'Az ideiglenes köszöntés lejátszása';

  @override
  String get voicemailSetTemporaryHelp => 'A hívók ezt hallják a többi köszöntés helyett.';

  @override
  String get voicemailSetTemporaryMissing => 'Előbb vegyél fel vagy tölts fel egy ideiglenes köszöntést.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'A hangpostafiók beállításait időközben módosították. Most az érvényes állapot látható; végezd el újra a módosítást.';

  @override
  String get voicemailSettingsSaved => 'A hangpostafiók beállításai mentve.';

  @override
  String get voicemailStateHeard => 'Meghallgatott';

  @override
  String get voicemailStateNew => 'Új';

  @override
  String get voicemailTabGreetings => 'Köszöntések';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Hangposta, $count új';
  }

  @override
  String get voicemailTabSettings => 'Beállítások';

  @override
  String get voicemailUnknownCaller => 'Ismeretlen hívó';

  @override
  String get voicemailUnlock => 'Zárolás feloldása';

  @override
  String get voicemailUnlocked => 'A zárolás feloldva.';

  @override
  String get yesterday => 'Tegnap';
}
