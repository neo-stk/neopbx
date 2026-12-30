// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Czech (`cs`).
class AppLocalizationsCs extends AppLocalizations {
  AppLocalizationsCs([String locale = 'cs']) : super(locale);

  @override
  String get addAddress => 'Adresa';

  @override
  String get addChecking => 'Kontrola adresy';

  @override
  String get addErrorAppTooOld => 'Tahle aplikace je pro ústřednu příliš stará. Aktualizuj ji a zkus to znovu.';

  @override
  String get addErrorCertificate => 'Certifikát této adresy není platný, proto se aplikace nepřipojí.';

  @override
  String get addErrorEmpty => 'Nejdřív zadej adresu.';

  @override
  String get addErrorHttp => 'Aplikace se připojuje jen přes https.';

  @override
  String get addErrorInvalid => 'Tohle není adresa. Zadej ji jako pbx.example.com.';

  @override
  String get addErrorNetwork => 'Adresa není dostupná. Zkontroluj ji i připojení.';

  @override
  String get addErrorNotNeopbx => 'Na této adrese neodpovídá žádná NeoPBX.';

  @override
  String get addErrorServerTooOld => 'Tahle ústředna je pro aplikaci příliš stará. Požádej správce o aktualizaci.';

  @override
  String get addText => 'Zadej adresu své telefonní ústředny. Řekne ti ji tvůj správce.';

  @override
  String get answer => 'Přijmout';

  @override
  String get askFirst => 'Nejdřív se zeptat';

  @override
  String get audio => 'Zvuk';

  @override
  String get backToCall => 'Zpět k hovoru';

  @override
  String get barSettings => 'Nastavení';

  @override
  String barSystem(String name) {
    return 'Telefonní ústředna: $name. Přepnout';
  }

  @override
  String get call => 'Volat';

  @override
  String get callActionNotSent => 'Nepodařilo se to. Server není dostupný.';

  @override
  String callAddBusy(String name) {
    return '$name: obsazeno';
  }

  @override
  String callAddDeclined(String name) {
    return '$name: odmítnuto';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name nebere hovor';
  }

  @override
  String get callAddNow => 'Přidat do hovoru';

  @override
  String get callAddPerson => 'Přidat osobu';

  @override
  String callAddRinging(String name) {
    return 'Zvoní u $name…';
  }

  @override
  String get callAddTitle => 'Přidat osobu do hovoru';

  @override
  String callAddUnavailable(String name) {
    return '$name: nedostupné';
  }

  @override
  String callAnd(String first, String second) {
    return '$first a $second';
  }

  @override
  String get callControls => 'Ovládání hovoru';

  @override
  String callDoorCamera(String name) {
    return 'Kamera: $name';
  }

  @override
  String get callDoorNotOpened => 'Dveře se nepodařilo otevřít. Zkuste to znovu.';

  @override
  String get callDoorOpen => 'Otevřít dveře';

  @override
  String get callDoorOpened => 'Dveře otevřeny';

  @override
  String callElsewhereOnDevice(String device) {
    return 'Hovor na zařízení $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'Hovor se nepodařilo převzít. Zůstává na $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Převzít tady';

  @override
  String get callElsewhereTaking => 'Přebírání hovoru…';

  @override
  String get callEmergencyMayNotBeOut =>
      'Tísňové volání možná neodešlo. Pokud můžeš, použij jiný telefon. Stále se zkouší.';

  @override
  String get callEmergencyNotPlaced => 'Tísňové volání se neuskutečnilo. Použijte jiný telefon.';

  @override
  String get callEmergencyOpen => 'Otevřít aplikaci Telefon';

  @override
  String get callEmergencyText => 'Tísňová čísla volá přímo telefon, nikdy NeoPBX.';

  @override
  String get callEmergencyThroughPbx => 'Toto zařízení nemá vlastní vytáčení, proto tísňové volání jde přes NeoPBX.';

  @override
  String get callEmergencyTitle => 'Tísňové volání';

  @override
  String get callEmergencyUsePhone => 'Tísňové volání ještě neodešlo. Pokud můžeš, použij jiný telefon.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Čeká se na připojení, zbývá $seconds s';
  }

  @override
  String get callEndAnsweredElsewhere => 'Přijato na jiném zařízení.';

  @override
  String get callEndBusy => 'Linka byla obsazená.';

  @override
  String get callEndDeclined => 'Hovor byl odmítnut.';

  @override
  String get callEndFailed => 'Hovor se nezdařil.';

  @override
  String get callEndLocal => 'Ukončil jsi hovor.';

  @override
  String get callEndMicrophone => 'Hovor potřebuje mikrofon.';

  @override
  String get callEndMoved => 'Přesunuto na jiné zařízení';

  @override
  String get callEndNetwork => 'Spojení se přerušilo.';

  @override
  String get callEndNoAnswer => 'Nikdo to nevzal.';

  @override
  String get callEndNotFound => 'Toto číslo neexistuje.';

  @override
  String get callEndRemote => 'Druhá strana zavěsila.';

  @override
  String get callEndTransferred => 'Hovor byl přepojen.';

  @override
  String get callEndUnavailable => 'Nikoho se nepodařilo zastihnout.';

  @override
  String get callErrorDeviceLimit =>
      'Už používáte tolik zařízení, kolik smíte. Odeberte jedno v nastavení v části Vaše zařízení.';

  @override
  String get callErrorNetwork => 'Server není dostupný.';

  @override
  String get callErrorNoExtension => 'Tvůj účet zatím nemá linku. Požádej správce, aby ti ji přidělil.';

  @override
  String get callErrorRegistrationRefused => 'Telefonní ústředna přihlášení odmítla.';

  @override
  String get callErrorSignedOut => 'Byl jsi odhlášen. Přihlas se znovu, abys mohl přijímat hovory.';

  @override
  String callFaxIn(String box) {
    return 'Příchozí fax, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Odchozí fax, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Stránka $page';
  }

  @override
  String get callFaxTaken => 'Fax půjde do tvé faxové schránky.';

  @override
  String get callFindColleague => 'Najít kolegu';

  @override
  String get callHandOver => 'Předat';

  @override
  String callHandOverTo(String name, String target) {
    return 'Předat $name k $target';
  }

  @override
  String get callHangUp => 'Zavěsit';

  @override
  String get callHangupDropped =>
      'Zavěšeno zde, ale zavěšení nedorazilo na server: druhá strana může být stále spojená.';

  @override
  String get callHangupNotSent =>
      'Zavěšeno zde, ale druhá strana může být stále spojená. Zavěšení se odešle, jakmile bude server opět dostupný.';

  @override
  String get callHangupSent => 'Zavěšení dorazilo na server.';

  @override
  String get callHereNow => 'Tento hovor je teď tady';

  @override
  String get callHoldAnswer => 'Podržet a přijmout';

  @override
  String callIncomingFrom(String name) {
    return 'Příchozí hovor od $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Příchozí na $line';
  }

  @override
  String get callJoin => 'Spojit';

  @override
  String get callKeyOffOnHold => 'Funguje, jakmile hovor obnovíte';

  @override
  String get callKeyOffReconnecting => 'Bude fungovat, až se hovor obnoví';

  @override
  String get callKeyOffTwoCalls => 'Funguje s jedním hovorem: nejprve druhý spojte nebo ukončete';

  @override
  String get callKeyOffUntilAnswered => 'Funguje, jakmile je hovor přijat';

  @override
  String get callKeyUnconfirmed => 'Zadání z číselníku se možná nepřeneslo.';

  @override
  String callMicChanged(String name) {
    return 'Mikrofon změněn na $name';
  }

  @override
  String get callMicChangedUnnamed => 'Mikrofon změněn na výchozí mikrofon počítače';

  @override
  String get callMicMissing => 'Mikrofon je vypnutý: druhá strana vás neslyší.';

  @override
  String get callMicOpen => 'Otevřít nastavení telefonu';

  @override
  String get callMicText =>
      'NeoPBX potřebuje mikrofon, aby mohl volat a přijímat hovory. Zapni Mikrofon pro NeoPBX v nastavení telefonu a vrať se.';

  @override
  String get callMicTitle => 'Povolit mikrofon';

  @override
  String get callMicTurnOn => 'Zapnout mikrofon';

  @override
  String get callMove => 'Přesunout tento hovor';

  @override
  String get callMoveBack => 'Přesunout zpět na tento telefon';

  @override
  String get callMoveCall => 'Přesunout hovor';

  @override
  String callMoveDone(String device) {
    return 'Hovor přešel na $device.';
  }

  @override
  String get callMoveFailed => 'Hovor se nepodařilo přesunout. Zůstává zde.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device je obsazené. Hovor zůstává zde.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device odmítlo. Hovor zůstává zde.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device nepřijalo. Hovor zůstává zde.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Na $device nikdo nestiskl 1. Hovor zůstává zde.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device není dostupné. Hovor zůstává zde.';
  }

  @override
  String get callMoveMobile => 'Můj mobil';

  @override
  String get callMoveNone => 'Žádné z vašich dalších zařízení není připojené.';

  @override
  String callMoveRinging(String device) {
    return 'Zvoní na $device…';
  }

  @override
  String get callNoise => 'Potlačení šumu';

  @override
  String callNowOn(String device) {
    return 'Teď na $device';
  }

  @override
  String callOnHold(String time) {
    return 'Podrženo $time';
  }

  @override
  String get callPermAllow => 'Povolit';

  @override
  String get callPermBluetoothReason => 'NeoPBX potřebuje Bluetooth k přesměrování hovorů do sluchátek.';

  @override
  String get callPermMicReason => 'NeoPBX potřebuje mikrofon, aby tě druhá strana slyšela.';

  @override
  String get callPermNotificationsReason =>
      'NeoPBX potřebuje oznámení pro zobrazení příchozích hovorů na zamčené obrazovce.';

  @override
  String get callQualityFair => 'Průměrné spojení';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Špatné spojení';

  @override
  String get callQualityReasonJitter => 'kolísavé zpoždění (jitter)';

  @override
  String get callQualityReasonLatency => 'dlouhé zpoždění';

  @override
  String get callQualityReasonNoAudio => 'nepřichází žádný zvuk';

  @override
  String get callQualityReasonPacketLoss => 'velká ztráta paketů';

  @override
  String callReconnecting(String seconds) {
    return 'Znovu připojuji, $seconds s';
  }

  @override
  String get callReply => 'Odpovědět zprávou';

  @override
  String get callReplyBusy => 'Mám jiný hovor. Nech mi prosím zprávu.';

  @override
  String get callReplyChat => 'Můžeš mi poslat zprávu v chatu?';

  @override
  String get callReplyLater => 'Zavolám ti zpátky za pár minut.';

  @override
  String get callReplyOwn => 'Nebo napiš vlastní';

  @override
  String get callReplySend => 'Odeslat a odmítnout';

  @override
  String callReplyTitle(String name) {
    return 'Odpovědět $name';
  }

  @override
  String get callResume => 'Pokračovat';

  @override
  String get callRouteCar => 'Audio v autě';

  @override
  String get callRouteWired => 'Drátová sluchátka';

  @override
  String get callSecondCall => 'Druhý hovor';

  @override
  String get callSendNow => 'Přepojit hned';

  @override
  String get callSendVoicemail => 'Poslat do hlasové schránky';

  @override
  String get callStateConnecting => 'Připojování';

  @override
  String get callStateDialing => 'Volá se';

  @override
  String get callStateRemoteHeld => 'Přidrženo druhou stranou';

  @override
  String get callStateRingingOut => 'Vyzvání';

  @override
  String get callSwap => 'Přepnout';

  @override
  String get callSystemInCall => 'Probíhá hovor';

  @override
  String get callSystemIncoming => 'Příchozí hovor';

  @override
  String get callSystemIncomingVideo => 'Příchozí videohovor';

  @override
  String get callSystemMuted => 'Ztlumeno';

  @override
  String get callSystemOnHold => 'Přidrženo';

  @override
  String get callSystemOnHoldMuted => 'Přidrženo, ztlumeno';

  @override
  String get callTakeFax => 'Přijmout jako fax';

  @override
  String get callTonesSent => 'Odeslané tóny';

  @override
  String get callTransfer => 'Přepojit';

  @override
  String callTransferDone(String name, String target) {
    return '$name je teď s $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'Přepojuje se $name na $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Přepojit $name';
  }

  @override
  String get callVideo => 'Video';

  @override
  String get callWeak => 'Slabé připojení';

  @override
  String get callWeakDelay => 'Slabé spojení: váš hlas přichází pozdě';

  @override
  String get callWeakNote => 'Slabé připojení: tvoje síť ztrácí zvuk';

  @override
  String callWith(String name) {
    return 'Hovor s $name';
  }

  @override
  String get cancel => 'Zrušit';

  @override
  String get carAddPerson => 'Přidat někoho';

  @override
  String get carAddTo => 'Přidat do hovoru';

  @override
  String get carAnswer => 'Přijmout';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Volný';

  @override
  String get carAway => 'Pryč';

  @override
  String get carCall => 'Zavolat';

  @override
  String get carCallBack => 'Zavolat zpět';

  @override
  String carCalledLine(String line) {
    return 'Volal(a) na $line';
  }

  @override
  String get carCalling => 'Volá se';

  @override
  String get carContacts => 'Kontakty';

  @override
  String get carDecline => 'Odmítnout';

  @override
  String get carDelete => 'Smazat';

  @override
  String get carDiscordChannels => 'Kanály Discordu';

  @override
  String get carDoNotDisturb => 'Nerušit';

  @override
  String get carEmptyRoom => 'V místnosti nikdo není';

  @override
  String get carFavourites => 'Oblíbené';

  @override
  String get carHangUp => 'Zavěsit';

  @override
  String carHeldCall(String name) {
    return '$name, přidrženo';
  }

  @override
  String get carHold => 'Přidržet';

  @override
  String get carInUse => 'Používá se';

  @override
  String get carIncoming => 'Příchozí';

  @override
  String get carIncomingCall => 'Příchozí hovor';

  @override
  String get carLockedText => 'Odemkni NeoPBX, až zaparkuješ.';

  @override
  String get carLockedTitle => 'NeoPBX je zamčený';

  @override
  String get carLoggedIn => 'Přihlášen';

  @override
  String get carLoggedOut => 'Odhlášen';

  @override
  String get carMarkHeard => 'Označit jako poslechnuté';

  @override
  String get carMarkNew => 'Označit jako nové';

  @override
  String get carMeetingLocked => 'Zamčeno';

  @override
  String get carMeetings => 'Schůzky a místnosti';

  @override
  String get carMicrophoneText => 'NeoPBX nesmí používat mikrofon. Povol to v nastavení, až zaparkuješ.';

  @override
  String get carMissed => 'Zmeškané';

  @override
  String get carMore => 'Více';

  @override
  String get carMute => 'Ztlumit';

  @override
  String get carMuted => 'Ztlumeno';

  @override
  String get carNeedsPin => 'Vyžaduje PIN';

  @override
  String get carNewMessage => 'Nová';

  @override
  String get carNoCalls => 'Zatím žádné hovory';

  @override
  String get carNoColleagues => 'Žádní kolegové';

  @override
  String get carNoContacts => 'Žádné kontakty';

  @override
  String get carNoFavourites => 'Zatím žádné oblíbené';

  @override
  String get carNoMeetings => 'Dnes žádné schůzky';

  @override
  String get carNoNumber => 'Bez čísla';

  @override
  String get carNoPhoneOnline => 'Žádný telefon online';

  @override
  String get carNoQueues => 'Nejsi v žádné frontě';

  @override
  String get carNoVoicemail => 'Žádné hlasové zprávy';

  @override
  String get carNotByPhone => 'Ne po telefonu';

  @override
  String get carOffline => 'Offline';

  @override
  String get carOfflineText => 'Žádná síť. NeoPBX se znovu připojí sám.';

  @override
  String get carOnCall => 'Telefonuje';

  @override
  String get carOnHold => 'Přidrženo';

  @override
  String get carOtherCalls => 'Další hovory';

  @override
  String get carOutgoing => 'Odchozí';

  @override
  String carPeopleInRoom(String count) {
    return '$count v místnosti';
  }

  @override
  String get carPhoneSystem => 'Telefonní ústředna';

  @override
  String get carPlay => 'Přehrát';

  @override
  String get carQueues => 'Fronty';

  @override
  String get carRecent => 'Nedávné';

  @override
  String get carReconnecting => 'Znovu se připojuje';

  @override
  String get carResume => 'Pokračovat';

  @override
  String get carRinging => 'Vyzvání';

  @override
  String get carRooms => 'Konferenční místnosti';

  @override
  String get carRunningNow => 'Právě probíhá';

  @override
  String get carSignedOutText => 'Přihlas se do NeoPBX, až zaparkuješ.';

  @override
  String get carSignedOutTitle => 'Nepřihlášen';

  @override
  String carStartsAt(String time) {
    return 'Začíná v $time';
  }

  @override
  String get carStatus => 'Stav';

  @override
  String get carStop => 'Zastavit';

  @override
  String get carSwap => 'Přepnout';

  @override
  String get carTalking => 'V hovoru';

  @override
  String get carTeam => 'Tým';

  @override
  String get carToday => 'Dnes';

  @override
  String get carTransfer => 'Přepojit';

  @override
  String get carTransferTo => 'Přepojit na';

  @override
  String get carUnmute => 'Zrušit ztlumení';

  @override
  String get carUnreachableText => 'Telefonní ústředna neodpovídá. NeoPBX to zkusí znovu sám.';

  @override
  String get carVoicemail => 'Hlasová schránka';

  @override
  String carWaiting(String count) {
    return '$count čeká';
  }

  @override
  String get carYourRoom => 'Tvoje místnost';

  @override
  String get chatActionFailed => 'To se nezdařilo. Zkuste to znovu.';

  @override
  String get chatAddMember => 'Přidat';

  @override
  String get chatAddPeople => 'Přidat lidi';

  @override
  String get chatAttach => 'Přiložit soubory';

  @override
  String get chatAttachedFiles => 'Přiložené soubory';

  @override
  String get chatBackToList => 'Zpět na konverzace';

  @override
  String get chatCameraOff =>
      'Fotoaparát je pro NeoPBX vypnutý. Zapněte Fotoaparát pro NeoPBX v nastavení telefonu a zkuste to znovu.';

  @override
  String get chatCameraUnavailable => 'Na tomto zařízení není dostupný fotoaparát.';

  @override
  String get chatCancelEdit => 'Zrušit úpravu';

  @override
  String get chatCancelReply => 'Zrušit odpověď';

  @override
  String get chatChooseFile => 'Vybrat soubor';

  @override
  String get chatChooseMembers => 'Vyberte členy';

  @override
  String get chatChoosePerson => 'Vyberte osobu';

  @override
  String get chatChoosePhoto => 'Vybrat fotku';

  @override
  String get chatClose => 'Označit jako vyřízené';

  @override
  String get chatCloseText => 'Zmizí z otevřených seznamů. Nová zpráva od této osoby založí novou konverzaci.';

  @override
  String chatCloseTitle(String title) {
    return 'Označit $title jako vyřízené?';
  }

  @override
  String get chatClosedDone => 'Konverzace byla označena jako vyřízená.';

  @override
  String get chatClosedNotice => 'Tato konverzace byla vyřízena. Pro odpověď ji znovu otevřete.';

  @override
  String get chatContactOptedOut => 'Nechce zprávy (STOP)';

  @override
  String get chatConversationActions => 'Akce konverzace';

  @override
  String get chatConversations => 'Konverzace';

  @override
  String get chatCopied => 'Zkopírováno do schránky';

  @override
  String get chatCopy => 'Kopírovat';

  @override
  String get chatDayToday => 'Dnes';

  @override
  String get chatDayYesterday => 'Včera';

  @override
  String get chatDecline => 'Odmítnout';

  @override
  String get chatDelete => 'Smazat';

  @override
  String get chatDeleteMessage => 'Smazat zprávu';

  @override
  String get chatDeleteMessageText =>
      'Všichni v konverzaci uvidí, že zpráva byla smazána. Její text a soubory jsou pryč.';

  @override
  String get chatDeleteMessageTitle => 'Smazat tuto zprávu?';

  @override
  String get chatDeleteText => 'Všechny zprávy a soubory konverzace se smažou u všech.';

  @override
  String chatDeleteTitle(String title) {
    return 'Smazat $title?';
  }

  @override
  String get chatDeliveryDelivered => 'Doručeno';

  @override
  String get chatDeliveryFailed => 'Nedoručeno';

  @override
  String get chatDeliveryQueued => 'Čeká na odeslání';

  @override
  String get chatDeliverySent => 'Odesláno';

  @override
  String get chatDepartment => 'Oddělení';

  @override
  String get chatDepartmentConversation => 'Všichni v oddělení';

  @override
  String chatDraftPrefix(String text) {
    return 'Koncept: $text';
  }

  @override
  String get chatEdit => 'Upravit';

  @override
  String get chatEdited => 'upraveno';

  @override
  String get chatEditing => 'Úprava vaší zprávy';

  @override
  String get chatEmptyText => 'Chaty s kolegy a zprávy zvenčí se zobrazí tady.';

  @override
  String get chatEmptyTitle => 'Zatím žádné konverzace';

  @override
  String get chatExtension => 'Linka';

  @override
  String get chatFileOpenFailed => 'Soubor se nepodařilo otevřít.';

  @override
  String chatFileTooLarge(String max) {
    return 'Soubor je větší než $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Tento typ souboru není povolen.';

  @override
  String chatFilesCount(String count) {
    return 'Soubory: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Nejvýše $max souborů na zprávu.';
  }

  @override
  String get chatForbidden => 'K tomu nemáš oprávnění.';

  @override
  String get chatGroupTitle => 'Název skupiny';

  @override
  String get chatLeave => 'Opustit';

  @override
  String get chatLeaveText => 'Skupinu ani její zprávy už neuvidíte.';

  @override
  String chatLeaveTitle(String title) {
    return 'Opustit $title?';
  }

  @override
  String get chatLinkOpenFailed => 'Odkaz se nepodařilo otevřít.';

  @override
  String get chatLoadFailed => 'Chat se nepodařilo načíst.';

  @override
  String get chatLoadOlder => 'Načíst starší zprávy';

  @override
  String get chatLoadingConversations => 'Načítání konverzací.';

  @override
  String get chatLoadingMembers => 'Načítání členů.';

  @override
  String get chatLoadingMessages => 'Načítání zpráv.';

  @override
  String get chatLoadingPeople => 'Načítání lidí.';

  @override
  String chatLost(String title) {
    return 'Konverzaci $title už nevidíte.';
  }

  @override
  String get chatMakeAdmin => 'Nastavit jako správce';

  @override
  String get chatMakeMember => 'Nastavit jako člena';

  @override
  String get chatMakeOwner => 'Předat skupinu';

  @override
  String chatMemberActions(String name) {
    return 'Akce pro $name';
  }

  @override
  String get chatMembers => 'Členové';

  @override
  String chatMembersCount(String count) {
    return 'Členové: $count';
  }

  @override
  String get chatMembersFailed => 'Členy se nepodařilo načíst.';

  @override
  String chatMembersTitle(String title) {
    return 'Členové skupiny $title';
  }

  @override
  String get chatMessageActions => 'Akce zprávy';

  @override
  String get chatMessageDeleted => 'Tato zpráva byla smazána.';

  @override
  String chatMessageTo(String title) {
    return 'Zpráva pro $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Zprávy s $title';
  }

  @override
  String get chatMessagesMatching => 'Zprávy';

  @override
  String get chatMute => 'Ztlumit';

  @override
  String get chatMuted => 'Ztlumeno. Upozornění dostanete jen při zmínce ve zprávě.';

  @override
  String get chatNew => 'Nová konverzace';

  @override
  String get chatNewDirect => 'Jedna osoba';

  @override
  String get chatNewGroup => 'Skupina';

  @override
  String get chatNewKind => 'Konverzace s';

  @override
  String get chatNewMessage => 'Nová zpráva';

  @override
  String chatNewMessageFrom(String name) {
    return 'Nová zpráva od $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Nová konverzace';

  @override
  String get chatNoConversation => 'Žádná otevřená konverzace';

  @override
  String get chatNoConversationsFiltered => 'Žádná konverzace neodpovídá.';

  @override
  String get chatNoMembers => 'Žádní členové.';

  @override
  String get chatNoMessages => 'Zatím žádné zprávy. Napište první.';

  @override
  String get chatNoPeople => 'Zatím není nikdo, s kým byste mohli chatovat.';

  @override
  String get chatNoPeopleFound => 'Nikdo neodpovídá.';

  @override
  String get chatNoPermission => 'K této akci nemáte oprávnění. Obraťte se na správce.';

  @override
  String get chatNoSmsNumbers => 'Žádné z vašich čísel zatím nepřijímá SMS.';

  @override
  String get chatNotificationChannel => 'Zprávy chatu';

  @override
  String get chatNotificationMarkRead => 'Označit jako přečtené';

  @override
  String get chatNotificationReply => 'Odpovědět';

  @override
  String get chatNotificationReplyHint => 'Napsat odpověď';

  @override
  String get chatNumbersFailed => 'Čísla SMS se nepodařilo načíst.';

  @override
  String chatOfferedTo(String name) {
    return 'nabídnuto: $name';
  }

  @override
  String get chatOfferedToYou => 'nabídnuto vám';

  @override
  String get chatOffline => 'Offline';

  @override
  String get chatOfflineQueued => 'Čeká na připojení';

  @override
  String get chatOnline => 'Online';

  @override
  String get chatOpen => 'Otevřít';

  @override
  String get chatOpenFile => 'Otevřít soubor';

  @override
  String get chatPeopleFailed => 'Lidi se nepodařilo načíst.';

  @override
  String chatPersonInfo(String name) {
    return 'Podrobnosti o $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Z této fotky se nepodařilo odstranit údaje o poloze. Uložte ji jako JPEG nebo PNG, nebo použijte $chooseFile.';
  }

  @override
  String get chatPick => 'Vyberte konverzaci ze seznamu.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Rychlé odpovědi';

  @override
  String get chatReadOnlyNotice => 'Chcete-li odpovědět, převezměte konverzaci.';

  @override
  String chatRemoveFile(String name) {
    return 'Odebrat $name';
  }

  @override
  String get chatRemoveMember => 'Odebrat';

  @override
  String get chatRemoveMemberText => 'Skupinu ani její zprávy už neuvidí.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'Odebrat $name?';
  }

  @override
  String get chatRename => 'Přejmenovat';

  @override
  String get chatRenameTitle => 'Přejmenovat skupinu';

  @override
  String get chatReopen => 'Znovu otevřít';

  @override
  String get chatReply => 'Odpovědět';

  @override
  String chatReplyingTo(String name) {
    return 'Odpověď pro $name';
  }

  @override
  String get chatRetry => 'Zkusit znovu';

  @override
  String get chatRoleAdmin => 'Správce';

  @override
  String get chatRoleMember => 'Člen';

  @override
  String get chatRoleOwner => 'Vlastník';

  @override
  String get chatSaveEdit => 'Uložit';

  @override
  String get chatSaveFile => 'Uložit soubor';

  @override
  String get chatSearchConversations => 'Hledat konverzace';

  @override
  String get chatSearchPeople => 'Hledat lidi';

  @override
  String get chatSeen => 'Zobrazeno';

  @override
  String get chatSend => 'Odeslat';

  @override
  String get chatSendFailed => 'Zprávu se nepodařilo odeslat.';

  @override
  String get chatSending => 'Odesílání';

  @override
  String get chatShowAll => 'Vše';

  @override
  String get chatShowClosed => 'Vyřízené';

  @override
  String get chatShowExternal => 'Zákazníci';

  @override
  String get chatShowLabel => 'Zobrazit';

  @override
  String get chatShowMine => 'Moje';

  @override
  String get chatShowTeam => 'Tým';

  @override
  String get chatShowWaiting => 'Čekající';

  @override
  String get chatSignedOut => 'Pro čtení a posílání zpráv se znovu přihlas.';

  @override
  String get chatSmsFirstMessage => 'První zpráva';

  @override
  String get chatSmsFrom => 'Odeslat z';

  @override
  String get chatSmsTo => 'Na číslo';

  @override
  String get chatSmsToHint => 'Tak, jak ho vytáčíte, například 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS na $number';
  }

  @override
  String get chatSomeone => 'Někdo';

  @override
  String get chatStart => 'Zahájit';

  @override
  String get chatStartFailed => 'Konverzaci se nepodařilo založit.';

  @override
  String get chatStateActive => 'Převzato';

  @override
  String get chatStateClosed => 'Vyřízeno';

  @override
  String get chatStateWaiting => 'Čeká';

  @override
  String chatSystemClosed(String name) {
    return '$name označil konverzaci jako vyřízenou.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Uzavřeno po $days dnech bez zprávy.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name chce znovu dostávat zprávy.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name požádal o zastavení zpráv.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name založil skupinu $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name přejmenoval skupinu na $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name přidal uživatele $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name opustil skupinu.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name odebral uživatele $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name nastavil uživatele $member jako správce.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name nastavil uživatele $member jako člena.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name předal skupinu uživateli $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name znovu otevřel konverzaci.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name převzal konverzaci.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name vrátil konverzaci do $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name předal konverzaci uživateli $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'Pracovník ukončil chat návštěvníka.';

  @override
  String get chatSystemVisitorLeft => 'Návštěvník opustil chat.';

  @override
  String get chatSystemVisitorMissed => 'Nikdo neodpověděl včas. Návštěvník dostal nabídku zanechat zprávu.';

  @override
  String get chatSystemVisitorOfflineMessage => 'Návštěvník zanechal zprávu, když nikdo nebyl k dispozici.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Převzít';

  @override
  String get chatTakePhoto => 'Vyfotit';

  @override
  String chatTakenBy(String name) {
    return 'vyřizuje $name';
  }

  @override
  String get chatTeamArchived => 'Archivováno do cíle záloh';

  @override
  String chatTooLong(String max) {
    return 'Zpráva je delší než $max znaků.';
  }

  @override
  String get chatTranscriptHint => 'Nechte prázdné, pokud nechcete e-mail posílat.';

  @override
  String get chatTranscriptTo => 'Poslat přepis e-mailem na';

  @override
  String get chatTransfer => 'Předat';

  @override
  String chatTransferBack(String name) {
    return 'Zpět na $name, kde ji převezme první, kdo odpoví';
  }

  @override
  String get chatTransferFailed => 'Konverzaci se nepodařilo předat.';

  @override
  String chatTransferTitle(String title) {
    return 'Předat $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'Píše více lidí: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name píše.';
  }

  @override
  String get chatUnmute => 'Zrušit ztlumení';

  @override
  String get chatUploadFailed => 'Soubor se nepodařilo nahrát.';

  @override
  String chatUploading(String percent) {
    return 'Nahrávání, $percent %';
  }

  @override
  String get chatWriteMessage => 'Napsat zprávu';

  @override
  String get chatYou => 'Vy';

  @override
  String chatYouNamed(String name) {
    return '$name (vy)';
  }

  @override
  String get close => 'Zavřít';

  @override
  String get commonBack => 'Zpět';

  @override
  String get commonContinue => 'Pokračovat';

  @override
  String get commonCopied => 'Zkopírováno do schránky';

  @override
  String get commonDone => 'Hotovo';

  @override
  String get commonLoading => 'Načítání...';

  @override
  String get commonNobodyMatches => 'Nikdo neodpovídá.';

  @override
  String get commonNone => 'Žádné';

  @override
  String get commonOff => 'Vypnuto';

  @override
  String get commonOn => 'Zapnuto';

  @override
  String get commonReadOnlyPage => 'Tuto stránku můžete zobrazit, ale ne měnit.';

  @override
  String get commonRefresh => 'Obnovit';

  @override
  String get commonRetry => 'Zkusit znovu';

  @override
  String get commonToday => 'Dnes';

  @override
  String get commonYesterday => 'Včera';

  @override
  String get contactKindFax => 'Fax';

  @override
  String get contactKindHome => 'Domů';

  @override
  String get contactKindMobile => 'Mobil';

  @override
  String get contactKindOther => 'Jiné';

  @override
  String get contactKindWork => 'Práce';

  @override
  String get contactsCompany => 'Firma';

  @override
  String get contactsEmail => 'E-mail';

  @override
  String get contactsEmptyText => 'Zde se zobrazí kontakty z telefonního seznamu vaší ústředny.';

  @override
  String get contactsEmptyTitle => 'Zatím žádné kontakty';

  @override
  String get contactsLoadFailed => 'Telefonní seznam se nepodařilo načíst.';

  @override
  String contactsMoreThanShown(String count) {
    return 'Zobrazeno prvních položek: $count. Vyhledáváním najdete ostatní.';
  }

  @override
  String get contactsNoMatch => 'Vyhledávání nic nenašlo.';

  @override
  String get contactsNotFound => 'Kontakt nebyl nalezen';

  @override
  String get contactsOnPhone => 'V tomto telefonu';

  @override
  String get contactsPermissionAllow => 'Povolit kontakty';

  @override
  String get contactsPermissionDeniedText =>
      'Přístup ke kontaktům je v nastavení telefonu vypnutý. Kontakty zůstávají v tomto zařízení a nikdy se nenahrávají.';

  @override
  String get contactsPermissionText => 'NeoPBX čte kontakty telefonu pouze v tomto zařízení a nikdy je nenahrává.';

  @override
  String get contactsPermissionTitle => 'Kontakty v tomto telefonu';

  @override
  String get contactsPersonal => 'Osobní';

  @override
  String get contactsPhoneEmptyText => 'Zde se zobrazí kontakty s telefonním číslem z adresáře tohoto telefonu.';

  @override
  String get contactsPhoneEmptyTitle => 'V tomto telefonu nejsou žádné kontakty';

  @override
  String get contactsPhonebook => 'Telefonní seznam';

  @override
  String get contactsSearch => 'Hledat kontakty';

  @override
  String get contactsSourceCompany => 'Firemní telefonní seznam';

  @override
  String get contactsSourcePersonal => 'Osobní telefonní seznam';

  @override
  String get dayFriday => 'Pátek';

  @override
  String get dayMonday => 'Pondělí';

  @override
  String get daySaturday => 'Sobota';

  @override
  String get daySunday => 'Neděle';

  @override
  String get dayThursday => 'Čtvrtek';

  @override
  String get dayTuesday => 'Úterý';

  @override
  String get dayWednesday => 'Středa';

  @override
  String get decline => 'Odmítnout';

  @override
  String get deleteLabel => 'Smazat';

  @override
  String get desktopAppLockHint =>
      'Zamkne otevírání aplikace pomocí Windows Hello, Touch ID nebo hesla počítače. Příchozí hovory a oznámení se zobrazují dál.';

  @override
  String get desktopAppLockUnavailable => 'Nejprve na tomto počítači nastavte Windows Hello nebo Touch ID.';

  @override
  String get desktopCallPageAnswered => 'Když přijmu';

  @override
  String desktopCallPageHint(String number) {
    return 'Webová adresa s $number na místě čísla volajícího, například hledání ve vašem zákaznickém systému. Nechte prázdné, aby se nic neotevíralo.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Zadejte webovou adresu, která začíná https:// a obsahuje $number právě jednou.';
  }

  @override
  String get desktopCallPageRinging => 'Když zvoní';

  @override
  String get desktopCallPageTitle => 'Stránka pro příchozí hovory';

  @override
  String get desktopClearSearch => 'Vymazat hledání';

  @override
  String get desktopCloseToTray => 'Po zavření nechat běžet';

  @override
  String get desktopDock => 'Ukotvit';

  @override
  String get desktopDockMainScreen => 'Hlavní obrazovka';

  @override
  String desktopDockScreen(String number) {
    return 'Obrazovka $number';
  }

  @override
  String get desktopDockToEdge => 'Ukotvit k okraji obrazovky';

  @override
  String get desktopDockWhere => 'Kde se má NeoPBX ukotvit?';

  @override
  String get desktopDockWhereText =>
      'Na obou stranách této obrazovky začínají další monitory. Vyberte obrazovku a okraj.';

  @override
  String get desktopEnrolAccountNote =>
      'Než budete pokračovat, ověřte, že této telefonní ústředně důvěřujete. Tento počítač se přihlásí k účtu, který kód vytvořil.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Na tomto počítači je už k této telefonní ústředně přihlášen účet $account. Pokračováním toto přihlášení nahradíte.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Výtisky čekají v tiskové frontě, dokud neotevřete NeoPBX.';

  @override
  String get desktopFaxBackgroundSwitch => 'Otevřít NeoPBX, když se něco tiskne';

  @override
  String get desktopFaxNotSaved => 'Nastavení tiskárny se nepodařilo uložit. Nastavte tiskárnu znovu.';

  @override
  String get desktopFaxPopupAdd => 'Přidat stránky';

  @override
  String get desktopFaxPopupAnother => 'Přišel další výtisk';

  @override
  String get desktopFaxPopupCancelled => 'Tisk byl zrušen.';

  @override
  String get desktopFaxPopupMore => 'Další možnosti';

  @override
  String get desktopFaxPopupNotAllowed => 'Tento účet nesmí odesílat faxy. Nic nebylo odesláno.';

  @override
  String get desktopFaxPopupPrintout => 'Výtisk';

  @override
  String get desktopFaxPopupReceiving => 'Přijímá se výtisk';

  @override
  String get desktopFaxPopupWaitingServer => 'Čeká se na telefonní systém.';

  @override
  String get desktopFaxPreviewReadyOff => 'Výtisky se zobrazí asi o sekundu později.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Udržovat náhled faxu připravený';

  @override
  String get desktopFaxPrintoutsLostOne => 'Při zavření NeoPBX se ztratil 1 výtisk. Vytiskněte ho znovu.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return 'Výtisky ztracené při zavření NeoPBX: $count. Vytiskněte je znovu.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 výtisk čeká';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return 'Čekající výtisky: $count';
  }

  @override
  String get desktopFaxQuitBack => 'Zpět';

  @override
  String get desktopFaxQuitDiscard => 'Ukončit a zahodit';

  @override
  String get desktopFaxQuitUnknown =>
      'Na zpracování možná čekají výtisky. Vrať se a zkontroluj tiskárnu, nebo aplikaci ukonči a výtisky zahoď.';

  @override
  String get desktopFaxQuitWaitingOne => '1 výtisk čeká a bude zahozen.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return 'Čekající výtisky ($count) budou zahozeny.';
  }

  @override
  String get desktopFaxRefusedForeign => 'Tisk z jiného účtu byl odstraněn. NeoPBX Fax přijímá tisky jen z tvého účtu.';

  @override
  String get desktopFaxRefusedFull => 'Výtisk nebyl přijat: čeká příliš mnoho stran. Nejdřív je odešlete nebo zrušte.';

  @override
  String get desktopFaxRemove => 'Odebrat tiskárnu';

  @override
  String get desktopFaxSettingsTitle => 'Faxová tiskárna';

  @override
  String get desktopFaxSetup => 'Nastavit tiskárnu';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Pokud chceš tisknout na pozadí, spusť NeoPBX znovu bez oprávnění správce.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name je připravena.';
  }

  @override
  String get desktopFaxStateBusy => 'Nastavuje se tiskárna';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'Faxová tiskárna se používá na počítači $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name funguje jako dřív. Správce ho jednou znovu nastaví, aby dokončil aktualizaci.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'Jiná tiskárna na tomto počítači už má název faxové tiskárny. Správce ji přejmenuje nebo odebere a pak faxovou tiskárnu nastaví.';

  @override
  String get desktopFaxStateNeedsAdmin => 'Váš účet nesmí přidávat tiskárny. Správce to může jednou povolit.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Tento počítač nemá tiskový systém. Nainstalujte CUPS, abyste mohli používat faxovou tiskárnu.';

  @override
  String get desktopFaxStatePolicyOff => 'Správce faxovou tiskárnu vypnul.';

  @override
  String get desktopFaxStatePortTaken =>
      'Port faxové tiskárny používá jiný program. Nastavte tiskárnu, aby se přesunula na volný port.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'Faxová tiskárna nemůže použít složku, ve které NeoPBX ukládá svá data. Obraťte se na správce.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name je připravena. Výtisky čekají ve frontě tisku, dokud je NeoPBX zavřený.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'Správce musí faxovou tiskárnu nastavit znovu.';

  @override
  String get desktopFaxStateSignedOut =>
      'Tiskárna se objeví, jakmile se přihlásíte do telefonního systému, ze kterého smíte odesílat faxy.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Tvůj účet nemůže odebrat tiskárnu $name. Požádej správce, aby ji odebral v nastavení tiskáren tohoto počítače.';
  }

  @override
  String get desktopFaxStorage => 'Faxová tiskárna nemá přístup ke klíčence. Odemkněte ji a zkuste to znovu.';

  @override
  String get desktopFaxUnavailable =>
      'Faxová tiskárna není dostupná. Zkontrolujte tiskárny počítače a zkuste to znovu.';

  @override
  String get desktopFaxUnreadable => 'Výtisk se nepodařilo přečíst. Vytiskněte ho znovu.';

  @override
  String get desktopIncomingTitle => 'Příchozí hovor';

  @override
  String get desktopKeepInTray => 'Po zavření okna běžet dál v oznamovací oblasti';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => 'Mezerník';

  @override
  String get desktopLinkEmergency => 'Toto je tísňové číslo. Před voláním ho zkontrolujte.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Z odkazu $scheme';
  }

  @override
  String get desktopLinkNoSystem => 'Nejdřív přidej telefonní systém a pak odkaz otevři znovu.';

  @override
  String get desktopLinkPrefill => 'Vložit do číselníku';

  @override
  String get desktopLinkTitle => 'Volat z telefonního odkazu';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX nezapisuje protokol, protože tuto složku nemůže nastavit jako soukromou. Smažte složku a restartujte NeoPBX.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX nezapisuje protokol, protože do této složky nemůže zapisovat. Zkontrolujte volné místo na disku a restartujte NeoPBX.';

  @override
  String get desktopMicText =>
      'NeoPBX potřebuje mikrofon, aby mohl volat a přijímat hovory. Povolte mikrofon pro NeoPBX v nastavení počítače a pak se vraťte.';

  @override
  String get desktopMoveBack => 'Přesunout zpět na tento počítač';

  @override
  String get desktopNameOnComputer => 'Název na tomto počítači';

  @override
  String get desktopNotifyPermissionOff => 'Oznámení jsou v nastavení počítače vypnutá.';

  @override
  String get desktopOfflineTitle => 'Server není dostupný';

  @override
  String get desktopOpenLinks => 'Otevírat telefonní odkazy (tel:, callto: a sip:) v NeoPBX';

  @override
  String get desktopOpenLogFolder => 'Otevřít složku s protokoly';

  @override
  String get desktopOpenSystemSettings => 'Otevřít nastavení systému';

  @override
  String get desktopPaperFailed => 'Tiskárny tohoto počítače nelze načíst.';

  @override
  String desktopPaperRefused(String printers) {
    return 'Správce odebral: $printers. Vypněte a zapněte tuto volbu a budou znovu k dispozici.';
  }

  @override
  String get desktopPaperSwitch => 'Tisknout přijaté faxy na tiskárnách tohoto počítače';

  @override
  String get desktopPasskeyNone => 'Na tomto počítači nebyl nalezen žádný přístupový klíč pro tuto telefonní ústřednu.';

  @override
  String get desktopPhoneLinks => 'Otevírat telefonní odkazy v NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'Zásady na tomto počítači nelze přečíst: $reason. Faxová tiskárna a spouštění při přihlášení zůstanou vypnuté, dokud to nepůjde.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'Zásady na tomto počítači nelze přečíst: $reason. Dál platí nastavení, která určily naposledy.';
  }

  @override
  String get desktopPolicyNote => 'Správce nastavil některá z těchto nastavení pro tento počítač.';

  @override
  String get desktopPolicyReasonJson => 'soubor není platný JSON';

  @override
  String get desktopPolicyReasonLink => 'soubor je odkaz';

  @override
  String get desktopPolicyReasonOther => 'nepodařilo se ho ověřit';

  @override
  String get desktopPolicyReasonOwner => 'jeho vlastník není správce';

  @override
  String get desktopPolicyReasonSize => 'soubor je příliš velký';

  @override
  String get desktopPolicyReasonUnchecked => 'soubor se na tomto počítači nepodařilo ověřit';

  @override
  String get desktopPolicyReasonWritable => 'jiné účty mohou soubor nebo jeho složku změnit';

  @override
  String desktopPolicyRefused(String reason) {
    return 'Byl nalezen soubor zásad, ale nepoužívá se: $reason.';
  }

  @override
  String get desktopPolicySet => 'Nastavil správce';

  @override
  String desktopPopupOn(String line) {
    return 'Na $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'Zavěšení ještě nedorazilo na server, takže druhá strana může být stále spojená. Pokud NeoPBX poběží dál, odešle zavěšení, jakmile bude server opět dostupný.';

  @override
  String get desktopRecoveryText =>
      'Každý kód vás jednou přihlásí, pokud už tento počítač nebudete moci používat. Uložte je na bezpečné místo. Vidíte je jen teď.';

  @override
  String get desktopRemoveFromComputer => 'Odebrat z tohoto počítače';

  @override
  String get desktopRingDevice => 'Zvonit na';

  @override
  String get desktopRingDeviceGone => 'Nepřipojeno: zvoní na výstupu počítače';

  @override
  String get desktopRingNeedsMicrophone => 'Aby zvonilo na náhlavní soupravě, potřebuje NeoPBX oprávnění k mikrofonu.';

  @override
  String get desktopRingToneSystem => 'Výchozí';

  @override
  String get desktopSameAsComputer => 'Podle počítače';

  @override
  String get desktopSearchAccount => 'účet server adresa';

  @override
  String get desktopSearchBrowser => 'URL CRM web prohlížeč volající';

  @override
  String get desktopSearchChat => 'chat náhled soukromí upozornění';

  @override
  String get desktopSearchClipboard => 'schránka vložit číslo';

  @override
  String get desktopSearchDock => 'obrazovka monitor ukotvení pozice';

  @override
  String get desktopSearchLogout => 'odhlásit odhlášení odpojit';

  @override
  String get desktopSearchPrinter => 'tiskárna tisk fax fronta';

  @override
  String get desktopSearchShortcut => 'klávesová zkratka kombinace kláves';

  @override
  String get desktopSearchSound => 'zvonění vyzvánění reproduktor sluchátka výstup zvuk zařízení';

  @override
  String get desktopSearchStartup => 'automatické spuštění start přihlášení';

  @override
  String get desktopSearchStatus => 'přítomnost dostupnost nerušit';

  @override
  String get desktopSearchSupport => 'podpora nápověda potíže protokoly';

  @override
  String get desktopSearchTheme => 'motiv vzhled barva noční režim';

  @override
  String get desktopSearchTray => 'oznamovací oblast pozadí zavřít okno';

  @override
  String get desktopSessionsEndThisComputer =>
      'Tímto se tento počítač odhlásí z této telefonní ústředny. Později se můžete znovu přihlásit.';

  @override
  String get desktopSessionsThisComputer => 'Tento počítač';

  @override
  String get desktopSettingsKeyboard => 'Klávesové zkratky';

  @override
  String get desktopSettingsNoMatch => 'Hledání neodpovídá žádné nastavení.';

  @override
  String get desktopSettingsSearch => 'Hledat nastavení';

  @override
  String get desktopSettingsSound => 'Zvuk';

  @override
  String get desktopSetupPasskey => 'Použít přístupový klíč na tomto počítači';

  @override
  String get desktopShortcutCallSelection => 'Zavolat na označené číslo';

  @override
  String get desktopShortcutCopy => 'Zkopírujte číslo v libovolném programu a stiskněte zkratku.';

  @override
  String get desktopShortcutInvalid =>
      'Tato zkratka nefunguje. Použijte modifikační klávesu jako Ctrl, Alt nebo Shift s jednou klávesou, například Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Žádná';

  @override
  String get desktopShortcutPress => 'Stiskněte klávesy, nebo Backspace pro žádnou';

  @override
  String get desktopShortcutSelect => 'Označte číslo v libovolném programu a stiskněte zkratku.';

  @override
  String get desktopShortcutTaken => 'Tuto zkratku používá jiný program. Zvolte jinou.';

  @override
  String get desktopShortcutWayland =>
      'Tato plocha nedovolí aplikacím klávesové zkratky, když je vepředu jiný program.';

  @override
  String get desktopShortcutsTitle => 'Klávesnice';

  @override
  String get desktopSignOutComputer => 'Odhlásit z tohoto počítače';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Na tomto počítači přestanete dostávat hovory z $name, dokud se znovu nepřihlásíte.';
  }

  @override
  String get desktopSignOutSystem => 'Odhlásit se z této ústředny';

  @override
  String get desktopStartAtSignIn => 'Spouštět NeoPBX po přihlášení k tomuto počítači';

  @override
  String get desktopStartTitle => 'Spuštění a telefonní odkazy';

  @override
  String get desktopStartup => 'Spustit při přihlášení';

  @override
  String get desktopStripAskBeforeCall => 'Před voláním z lišty se zeptat';

  @override
  String desktopStripCallPerson(String name) {
    return 'Zavolat $name?';
  }

  @override
  String get desktopStripEdge => 'Okraj obrazovky';

  @override
  String get desktopStripEdgeLeft => 'Vlevo';

  @override
  String get desktopStripEdgeRight => 'Vpravo';

  @override
  String get desktopStripFold => 'Sbalit';

  @override
  String get desktopStripMacCovers =>
      'macOS aplikacím nenechává volný okraj obrazovky, takže jiná okna můžou být pod NeoPBX.';

  @override
  String get desktopStripNoDock =>
      'Tahle plocha aplikacím nedovolí mít místo u okraje obrazovky, proto se NeoPBX otevře jako běžné okno.';

  @override
  String get desktopStripOpen => 'Otevřít';

  @override
  String get desktopStripSearch => 'Jméno nebo číslo';

  @override
  String desktopTrayCall(String name) {
    return 'Volat $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Volat přes $system';
  }

  @override
  String get desktopTrayInCall => 'V hovoru';

  @override
  String get desktopTrayKeepRunning => 'Nechat běžet';

  @override
  String get desktopTrayQuit => 'Ukončit';

  @override
  String get desktopTrayReady => 'Připraveno k volání';

  @override
  String get desktopTrayRinging => 'Zvoní hovor';

  @override
  String get desktopTraySettings => 'Nastavení…';

  @override
  String get desktopTrayShow => 'Zobrazit NeoPBX';

  @override
  String get desktopUpdateBadSignature =>
      'Aktualizace neprošla kontrolou: její podpis není od NeoPBX. Nic se nenainstalovalo.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'Vyšla verze $version. Na tomto počítači ji instaluje váš správce.';
  }

  @override
  String get desktopUpdateByItself => 'Instalovat aktualizace, když se NeoPBX nepoužívá';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX nemohl vyhledat aktualizace. Zkusí to znovu později.';

  @override
  String desktopUpdateFailed(String version) {
    return 'Verzi $version se nepodařilo nainstalovat. NeoPBX běží dál jako dosud.';
  }

  @override
  String get desktopUpdateFailedShort => 'Aktualizace selhala';

  @override
  String desktopUpdateInstall(String version) {
    return 'Nainstalovat verzi $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'Dřívější instalace softwaru v tomto počítači byla přerušena. Než půjde aktualizace nainstalovat, musí správce spustit „sudo dpkg --configure -a“.';

  @override
  String get desktopUpdateLocked => 'Jiný program právě instaluje software. Zkus aktualizaci znovu později.';

  @override
  String get desktopUpdateNoSpace => 'V tomto počítači není pro aktualizaci dost volného místa.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX se nemůže nahradit ve své složce. Pro aktualizace přesuňte AppImage do složky, kterou můžete měnit.';

  @override
  String get desktopUpdateOthersOpen =>
      'Na tomto počítači má NeoPBX otevřené někdo jiný. Aktualizaci nainstalujte, až ho zavře.';

  @override
  String desktopUpdateReady(String version) {
    return 'Verze $version je připravena. NeoPBX se kvůli ní restartuje.';
  }

  @override
  String get desktopUpdateRestart => 'Restartovat';

  @override
  String get desktopUpdateWaiting =>
      'Aktualizace NeoPBX už v tomto počítači probíhá. Nainstaluje se, jakmile se tam NeoPBX ukončí.';

  @override
  String get desktopUpdateWaitsFax => 'Fax se ještě předává telefonní ústředně. Restartuj, až tam bude.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX potřebuje mikrofon, aby mohl nahrát pozdrav. Povolte mikrofon pro NeoPBX v nastavení počítače a zkuste to znovu.';

  @override
  String get desktopWindowMaximize => 'Maximalizovat';

  @override
  String get desktopWindowMinimize => 'Minimalizovat';

  @override
  String get desktopWindowRestore => 'Obnovit';

  @override
  String dialCallAgain(String name, String number) {
    return 'Znovu zavolat $name, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'Zavolat $name';
  }

  @override
  String get dialErase => 'Smazat poslední znak';

  @override
  String dialExtension(String number) {
    return 'Linka $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Zavolat, doplní $name';
  }

  @override
  String get dialHash => 'Mřížka';

  @override
  String get dialNothingTyped => 'Nic nezadáno';

  @override
  String get dialPad => 'Číselník';

  @override
  String get dialPaste => 'Vložit';

  @override
  String get dialPasteNotANumber => 'Text neobsahuje telefonní číslo.';

  @override
  String get dialPlaceholder => 'Zadej jméno nebo číslo';

  @override
  String get dialPlus => 'Přidat znaménko plus';

  @override
  String get dialSmartPasteCallCopied => 'Zavolat zkopírované číslo';

  @override
  String get dialSmartPasteLabel => 'Číslo ze schránky';

  @override
  String get dialStar => 'Hvězdička';

  @override
  String get errorAddressBlocked => 'Požadavky z vaší adresy jsou blokovány.';

  @override
  String get errorCertificateAuthority =>
      'Toto zařízení nedůvěřuje autoritě, která vydala certifikát této adresy, proto se aplikace nepřipojí.';

  @override
  String get errorCertificateExpired =>
      'Certifikát této adresy vypršel nebo ještě neplatí, proto se aplikace nepřipojí.';

  @override
  String get errorCertificateManaged =>
      'Má-li vaše organizace vlastní autoritu, její správce ji zadá pro NeoPBX ve správě zařízení.';

  @override
  String get errorCertificateName => 'Certifikát na této adrese patří jinému serveru, proto se aplikace nepřipojí.';

  @override
  String get errorNetwork => 'Server není dostupný. Zkontrolujte připojení a zkuste to znovu.';

  @override
  String get errorNoPermission => 'K této akci nemáte oprávnění. Obraťte se na správce.';

  @override
  String get errorRateLimited => 'Příliš mnoho požadavků. Chvíli počkejte a zkuste to znovu.';

  @override
  String get errorServer => 'Na serveru došlo k chybě. Zkuste to znovu.';

  @override
  String get errorTryAgain => 'Zkusit znovu';

  @override
  String get faxActionFailed => 'To se nepovedlo. Zkus to znovu.';

  @override
  String get faxAllBoxes => 'Všechny';

  @override
  String get faxAnswer => 'Odpovědět faxem';

  @override
  String get faxApiNoExtension => 'K odesílání faxů potřebuješ linku.';

  @override
  String get faxApiNumberNotAllowed =>
      'Tvoje linka na toto číslo volat nesmí, takže od tebe nemůže dostat ani fax. Zeptej se správce.';

  @override
  String get faxApiNumberUnreachable => 'Na toto číslo nevede žádná linka. Zkontroluj číslo nebo se zeptej správce.';

  @override
  String get faxApiPagesBusy => 'Server právě kreslí mnoho stránek faxů. Zkus to znovu za pár sekund.';

  @override
  String get faxApiRecipientEmergency => 'Faxy nikdy nejdou na tísňová čísla. Raději na číslo zavolej.';

  @override
  String get faxApiRecipientHelpLine => 'Faxy nikdy nejdou na linky pomoci. Raději na číslo zavolej.';

  @override
  String get faxApiRecipientInternal => 'Toto interní číslo není faxová schránka. Zadej faxové číslo.';

  @override
  String get faxApiRecipientOwnBox => 'To je vlastní číslo schránky. Zadej faxové číslo příjemce.';

  @override
  String get faxBack => 'Zpět na faxy';

  @override
  String get faxCall => 'Zavolat';

  @override
  String faxCancelMessage(String name) {
    return 'Fax pro $name se neodešle. Stránky, které už odešly, zůstanou u příjemce.';
  }

  @override
  String get faxCancelTitle => 'Zastavit tento fax?';

  @override
  String get faxCancelled => 'Fax byl zastaven.';

  @override
  String get faxCover => 'Titulní strana';

  @override
  String get faxDelete => 'Smazat';

  @override
  String get faxDeleteAsk => 'Smazat…';

  @override
  String get faxDeleteMessage => 'Fax zmizí všem, kdo tuto schránku čtou.';

  @override
  String faxDeleteTitle(String name) {
    return 'Smazat fax s $name?';
  }

  @override
  String get faxDeleted => 'Fax byl smazán.';

  @override
  String get faxDocuments => 'Dokumenty';

  @override
  String get faxDownloadPdf => 'Stáhnout jako PDF';

  @override
  String get faxErrorBarred => 'Tato linka nesmí volat na toto číslo.';

  @override
  String get faxErrorBlocked => 'Číslo je blokované.';

  @override
  String get faxErrorBusy => 'Linka byla obsazená.';

  @override
  String get faxErrorCallLimit => 'Bylo dosaženo limitu hovorů linky odesílatele.';

  @override
  String get faxErrorCancelled => 'Fax byl zrušen.';

  @override
  String get faxErrorDocumentError => 'Dokument faxu nešlo přečíst.';

  @override
  String get faxErrorFailed => 'Fax selhal.';

  @override
  String get faxErrorFaxFailed => 'Faxy nedokázaly přenos dokončit.';

  @override
  String get faxErrorHungUp => 'Druhá strana během faxu zavěsila.';

  @override
  String get faxErrorIncomplete => 'Nedorazily všechny strany.';

  @override
  String get faxErrorInterrupted => 'Server se během faxu restartoval.';

  @override
  String faxErrorLineDropped(String page) {
    return 'Spojení se přerušilo na straně $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'Server se během tohoto faxu restartoval, takže mohl k příjemci dorazit. Než ho pošlete znovu, ověřte si to u něj.';

  @override
  String get faxErrorNegotiationFailed => 'Faxy se nedohodly, jak odesílat.';

  @override
  String get faxErrorNoAnswer => 'Nikdo to nevzal.';

  @override
  String get faxErrorNoExtension => 'Odesílatel nemá linku.';

  @override
  String get faxErrorNoPages => 'Nedorazila žádná strana.';

  @override
  String get faxErrorNoRoute => 'Žádné odchozí pravidlo nepokrývá toto číslo.';

  @override
  String get faxErrorNotAFax => 'Na čísle neodpověděl fax.';

  @override
  String get faxErrorRecipientInvalid => 'Faxy nemohou jít na toto číslo.';

  @override
  String get faxErrorRefused => 'Hovory na toto číslo se odmítají.';

  @override
  String get faxErrorSenderLeft => 'Odesílatel už z této schránky nesmí odesílat.';

  @override
  String get faxErrorTimeout => 'Fax trval příliš dlouho.';

  @override
  String get faxErrorTooLarge => 'Fax byl příliš velký na uložení.';

  @override
  String get faxErrorTransmissionFailed => 'Strany neprošly bez chyb.';

  @override
  String get faxErrorTrunksFailed => 'Žádný trunk nemohl hovor přijmout.';

  @override
  String get faxErrorUnavailable => 'Číslo nebylo dostupné.';

  @override
  String get faxErrorUnknownNumber => 'Číslo neexistuje.';

  @override
  String faxFileDown(String name) {
    return 'Posunout $name dolů';
  }

  @override
  String faxFileRemove(String name) {
    return 'Odebrat $name';
  }

  @override
  String faxFileUp(String name) {
    return 'Posunout $name nahoru';
  }

  @override
  String get faxFiles => 'Soubory';

  @override
  String get faxForward => 'Přeposlat e-mailem…';

  @override
  String faxForwardDomains(String domains) {
    return 'Jen adresy v doménách $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'jmeno@example.com';

  @override
  String get faxForwardSend => 'Přeposlat';

  @override
  String get faxForwardTitle => 'Přeposlat e-mailem';

  @override
  String get faxForwardTo => 'Komu';

  @override
  String get faxForwardedOne => 'Fax odchází e-mailem.';

  @override
  String get faxFrom => 'Od';

  @override
  String get faxLeftMinute => 'zbývá asi 1 minuta';

  @override
  String faxLeftMinutes(String count) {
    return 'zbývá asi $count min';
  }

  @override
  String get faxLeftSeconds => 'zbývá pár sekund';

  @override
  String get faxLeftUnderMinute => 'zbývá méně než minuta';

  @override
  String get faxLoadFailed => 'Faxy se nepodařilo načíst.';

  @override
  String get faxMarkUnread => 'Označit jako nepřečtené';

  @override
  String faxMore(String name) {
    return 'Další pro fax s $name';
  }

  @override
  String get faxMyBox => 'Osobní';

  @override
  String get faxNew => 'Nový fax';

  @override
  String get faxNewTo => 'Nový fax na toto číslo';

  @override
  String get faxNoBoxText => 'Požádej správce o faxovou schránku.';

  @override
  String get faxNoBoxTitle => 'Žádná faxová schránka';

  @override
  String get faxNoCamera => 'Toto zařízení nemá fotoaparát ke skenování.';

  @override
  String get faxNoPictures => 'Tento server neumí zobrazit stránky. Stáhni PDF a přečti si fax.';

  @override
  String get faxNone => 'Zatím žádné faxy.';

  @override
  String get faxNoneFound => 'Žádný fax neodpovídá.';

  @override
  String get faxNote => 'Poznámka na titulní straně';

  @override
  String get faxNotePlaceholder => 'Poznámka pro příjemce';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'Fax pro $name nebyl odeslán. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'Fax pro $name byl odeslán.';
  }

  @override
  String faxPage(String page) {
    return 'Stránka $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Stránka $page z $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count stránka';
  }

  @override
  String faxPagesOther(String count) {
    return 'Stránky: $count';
  }

  @override
  String get faxPagesStrip => 'Stránky';

  @override
  String get faxPhotos => 'Fotky';

  @override
  String get faxPreview => 'Stránky tak, jak je dostane příjemce';

  @override
  String get faxPreviewEmpty => 'Přidej dokument nebo titulní stranu a uvidíš stránky.';

  @override
  String get faxPreviewLoading => 'Připravují se stránky';

  @override
  String get faxPreviewTo => 'Začni zadáním faxového čísla nebo jména.';

  @override
  String get faxPrint => 'Tisknout';

  @override
  String get faxPrintAgain => 'Vytisknout znovu';

  @override
  String faxPrintCancelled(String printer) {
    return 'Nevytištěno: tiskárna $printer byla odebrána.';
  }

  @override
  String get faxPrintElsewhere => 'Vytisknout na jiné tiskárně';

  @override
  String get faxPrintElsewhereNone => 'Žádná jiná tiskárna není připravena.';

  @override
  String faxPrintFailed(String printer) {
    return 'Nevytištěno na $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Vytištěno na $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Tiskne se na $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Možná už vytištěno na $printer. Než vytiskneš znovu, podívej se tam.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Čeká na tiskárnu $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Zahodit';

  @override
  String get faxPrintoutsDiscardMessage =>
      'Budou z tohoto počítače smazány. Chcete-li je odeslat, vytiskněte je znovu.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Zahodit čekající výtisk?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Zahodit čekající výtisky ($count)?';
  }

  @override
  String get faxPrintoutsJoin => 'Přidat jeho stránky k tomuto faxu';

  @override
  String faxPrintoutsMoreOne(String count) {
    return 'Čeká další výtisk: $count';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return 'Čeká dalších výtisků: $count';
  }

  @override
  String get faxPrintoutsOpen => 'Otevřít';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count výtisk čeká od $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return 'Výtisků čeká od $time: $count';
  }

  @override
  String get faxProgressConnected => 'Spojeno';

  @override
  String get faxProgressDialling => 'Vytáčí';

  @override
  String faxProgressFailed(String reason) {
    return 'Neodesláno. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Nepřijato. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Přijímá stránku $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, další pokus v $time ($attempt z $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Odesílá stránku $page z $pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Odesílá stránku $page z $pages';
  }

  @override
  String get faxProgressWaiting => 'Čeká na odeslání';

  @override
  String get faxReasonBusy => 'Obsazeno';

  @override
  String get faxReasonCallLimit => 'Dosažen limit hovorů';

  @override
  String get faxReasonFailed => 'Nezdařilo se';

  @override
  String get faxReasonFaxFailed => 'Faxy se nedorozuměly';

  @override
  String get faxReasonHungUp => 'Druhá strana zavěsila';

  @override
  String get faxReasonNoAnswer => 'Bez odpovědi';

  @override
  String get faxReasonTimeout => 'Trvalo příliš dlouho';

  @override
  String get faxReasonTrunksFailed => 'Žádná volná linka';

  @override
  String get faxReasonUnavailable => 'Nedostupné';

  @override
  String get faxReceived => 'přijatý';

  @override
  String get faxRefuseCorrupt => 'Soubor nejde přečíst. Otevři ho, ulož znovu jako PDF a přidej znovu.';

  @override
  String get faxRefuseFailed => 'Fax teď nejde připravit. Zkus to za chvíli.';

  @override
  String get faxRefuseNoExtension => 'K odesílání faxů potřebuješ linku. Požádej o ni správce.';

  @override
  String get faxRefuseNumber => 'Tohle není faxové číslo. Zkontroluj ho a zadej znovu.';

  @override
  String get faxRefusePdf =>
      'Tento server nečte PDF. Přidej stránky jako obrázky nebo požádej správce o instalaci poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'Soubory jsou větší než $size. Některé vynech nebo je naskenuj v nižším rozlišení.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Fax má nejvýš $pages stránek. Vynech stránky nebo pošli dva faxy.';
  }

  @override
  String get faxRefuseUnsupported => 'Tento soubor není PDF ani obrázek. Ulož ho jako PDF a přidej znovu.';

  @override
  String get faxRetried => 'Fax se odesílá znovu.';

  @override
  String get faxScan => 'Skenovat';

  @override
  String get faxScanAgain => 'Vyfotit znovu';

  @override
  String get faxScanCrop => 'Přetáhni rohy k okrajům stránky.';

  @override
  String faxScanName(String page) {
    return 'Sken $page';
  }

  @override
  String get faxScanUse => 'Použít stránku';

  @override
  String get faxSearch => 'Hledat faxy';

  @override
  String get faxSearchPlaceholder => 'Jméno, číslo nebo předmět';

  @override
  String get faxSend => 'Odeslat fax';

  @override
  String get faxSendAgain => 'Odeslat znovu';

  @override
  String get faxSendNow => 'Odeslat';

  @override
  String faxSendPagesOne(String count) {
    return 'Odeslat $count stránku';
  }

  @override
  String faxSendPagesOther(String count) {
    return 'Odeslat stránky: $count';
  }

  @override
  String get faxSent => 'odeslaný';

  @override
  String get faxShare => 'Sdílet PDF';

  @override
  String get faxStageDone => 'Hotovo';

  @override
  String get faxStatusCancelled => 'Zrušený';

  @override
  String get faxStop => 'Zastavit fax';

  @override
  String get faxSwitch => 'Hlasová schránka nebo fax';

  @override
  String faxTabNew(String count) {
    return 'Hlasová schránka a fax, nové: $count';
  }

  @override
  String get faxTo => 'Komu';

  @override
  String get faxToChange => 'Vybrat jiného příjemce';

  @override
  String get faxToPlaceholder => 'Faxové číslo nebo jméno';

  @override
  String get faxUnknownNumber => 'Neznámé číslo';

  @override
  String get faxUnread => 'nepřečtený';

  @override
  String forwardActiveAll(String number) {
    return 'Všechny hovory jdou na $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Hovory při obsazení jdou na $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Nepřijaté hovory jdou na $number';
  }

  @override
  String get forwardTurnOff => 'Vypnout';

  @override
  String forwardingAllCallers(String when) {
    return '$when: všichni volající';
  }

  @override
  String get forwardingAllCallersShort => 'Všichni volající';

  @override
  String get forwardingBoxUnknown => 'Schránka, kterou nevidíš';

  @override
  String get forwardingBusyNow => 'Obsazeno';

  @override
  String get forwardingCallerPattern => 'Volající';

  @override
  String get forwardingCallerPatternHint =>
      'Číslo, linka, anonymous nebo číslice s * na začátku či na konci. Prázdné pro všechny volající.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Volající: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'Přesměrování bylo mezitím změněno. Teď vidíš aktuální stav; proveď svou změnu znovu.';

  @override
  String get forwardingChooseBox => 'Vyber schránku';

  @override
  String get forwardingChooseExtension => 'Vyberte linku';

  @override
  String get forwardingColDays => 'Dny';

  @override
  String get forwardingDaysEvery => 'Každý den';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, od $from do $to';
  }

  @override
  String get forwardingDaysWeekdays => 'Pondělí až pátek';

  @override
  String get forwardingDaysWeekend => 'Víkend';

  @override
  String get forwardingDid => 'Volané číslo';

  @override
  String get forwardingDidHint => 'Jen hovory na toto číslo. Prázdné pro každý hovor.';

  @override
  String forwardingDidLine(String number) {
    return 'Na $number';
  }

  @override
  String get forwardingDndNote =>
      'Nerušit nenechá vyzvánět žádné zařízení. Hovory jdou tam, kam říkají pravidla níže, nebo skončí. Hodinu po tísňovém volání hovory zvenčí přesto zvoní, protože může volat zpět tísňová linka.';

  @override
  String get forwardingDuration => 'Na jak dlouho';

  @override
  String get forwardingDurationHint => 'Potom se stav vrátí na předchozí.';

  @override
  String get forwardingDurationNone => 'Dokud ho nezměním';

  @override
  String get forwardingExceptionAdd => 'Přidat výjimku';

  @override
  String get forwardingExceptionAddTitle => 'Přidat výjimku';

  @override
  String get forwardingExceptionDelete => 'Smazat';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Smazat výjimku $name? Její hovory se znovu řídí pravidly stavu.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Smazat výjimku';

  @override
  String get forwardingExceptionDeleted => 'Výjimka smazána.';

  @override
  String get forwardingExceptionDestination => 'Kam hovory jdou';

  @override
  String get forwardingExceptionEdit => 'Upravit';

  @override
  String get forwardingExceptionEditTitle => 'Upravit výjimku';

  @override
  String get forwardingExceptionName => 'Název';

  @override
  String get forwardingExceptionNameHint => 'Abyste ji znovu našli, například Kancelář Hamburk.';

  @override
  String get forwardingExceptionSave => 'Uložit výjimku';

  @override
  String get forwardingExceptionSaved => 'Výjimka uložena.';

  @override
  String get forwardingExceptionUnnamed => 'Bez názvu';

  @override
  String get forwardingExceptionsEmpty => 'Žádné výjimky. Každý hovor se řídí pravidly stavu.';

  @override
  String get forwardingExceptionsNote =>
      'Výjimky mají přednost před pravidly stavu, v tomto pořadí. Hovor převezme první, která odpovídá volajícímu, číslu a času.';

  @override
  String get forwardingExceptionsTitle => 'Výjimky';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: volající zvenku';
  }

  @override
  String get forwardingFollowHours => 'Měnit stav podle pracovní doby';

  @override
  String get forwardingFollowHoursHint => 'Ručně nastavený stav platí do příští změny pracovní doby.';

  @override
  String get forwardingFrom => 'Od';

  @override
  String get forwardingHoursInvalid => 'Zadejte oba časy, nebo žádný, a dva různé časy.';

  @override
  String get forwardingHoursNote =>
      'Bez dnů platí každý den. Bez časů platí celý den. Časy jsou v časovém pásmu oddělení.';

  @override
  String get forwardingHoursTitle => 'Dny a časy';

  @override
  String get forwardingIgnoreRingGroups => 'Vynechat mě z hovorů na vyzváněcí skupiny';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: volající z této ústředny';
  }

  @override
  String get forwardingLoadFailed => 'Načtení se nepodařilo.';

  @override
  String get forwardingMessage => 'Zpráva';

  @override
  String get forwardingMessageHint => 'Ostatní ji vidí u vašeho stavu, například Zpět ve 14:00.';

  @override
  String get forwardingMobileConfirm => 'Přijímat hovory na mobilu klávesou 1';

  @override
  String get forwardingMobileConfirmHint =>
      'Mobil uslyší tón a přijme hovor klávesou 1. Když hovor přijme hlasová schránka mobilu, počítá se jako nepřijatý.';

  @override
  String get forwardingMobileNumber => 'Číslo mobilu';

  @override
  String get forwardingMobileNumberHint =>
      'Číslo, které volá Můj mobil. Hovor odchází jako hovor, který voláte vy, s vaším blokováním hovorů.';

  @override
  String get forwardingMobileTitle => 'Můj mobil';

  @override
  String get forwardingMultipleCalls => 'Přijímat další hovory během hovoru';

  @override
  String get forwardingMultipleCallsHint => 'Vypnuto: během hovoru jdou nové hovory podle pravidla pro obsazeno.';

  @override
  String get forwardingNameCustom1 => 'Název prvního vlastního stavu';

  @override
  String get forwardingNameCustom2 => 'Název druhého vlastního stavu';

  @override
  String get forwardingNamesNote => 'Vaše názvy dvou vlastních stavů. Prázdné převezme název ústředny.';

  @override
  String get forwardingNamesTitle => 'Názvy stavů';

  @override
  String get forwardingNoExtension => 'Váš účet nemá linku, a tedy ani stav a přesměrování. Požádejte o ni správce.';

  @override
  String get forwardingOfficeHoursTitle => 'Pracovní doba';

  @override
  String get forwardingPickPlace => 'Vyberte cíl';

  @override
  String get forwardingPush => 'Upozorňovat aplikace na příchozí hovory';

  @override
  String get forwardingQueues => 'Fronty';

  @override
  String get forwardingQueuesHint =>
      'Co tento stav dělá s tvým přihlášením do front. Odhlášení tě z front odhlásí a znovu přihlásí, jakmile zvolíš stav, který neodhlašuje.';

  @override
  String get forwardingQueuesKeep => 'Nechat beze změny';

  @override
  String get forwardingQueuesLogIn => 'Přihlásit do mých front';

  @override
  String get forwardingQueuesLogOut => 'Odhlásit z mých front';

  @override
  String get forwardingRebound => 'Zvonit znovu tady, když to tam nikdo nezvedne';

  @override
  String get forwardingRingDevices => 'Vyzvánět na mých zařízeních';

  @override
  String get forwardingRingDevicesHint => 'Vypnuto pošle každý hovor hned na pravidlo pro nepřijatý hovor.';

  @override
  String get forwardingRingMobile => 'Vyzvánět zároveň na mém mobilu';

  @override
  String get forwardingRingMobileHint => 'Potřebuje číslo mobilu níže.';

  @override
  String get forwardingRingSeconds => 'Doba vyzvánění v sekundách';

  @override
  String get forwardingRingSecondsHint =>
      'Jak dlouho zařízení vyzvánějí, než se hovor počítá jako nepřijatý. 0 převezme dobu linky.';

  @override
  String get forwardingRingSecondsInvalid => 'Doba vyzvánění je 0 nebo 5 až 600 sekund.';

  @override
  String get forwardingRulesNote =>
      'Vyberte stav a určete, kam jdou jeho hovory. Volající z této ústředny a zvenku mohou jít na různá místa.';

  @override
  String get forwardingRulesTitle => 'Přesměrování podle stavu';

  @override
  String get forwardingSameForAll => 'Stejně pro všechny volající';

  @override
  String get forwardingSave => 'Uložit přesměrování';

  @override
  String get forwardingSaveFailed => 'Přesměrování se nepodařilo uložit.';

  @override
  String get forwardingSaved => 'Přesměrování uloženo.';

  @override
  String get forwardingSendTo => 'Posílat hovory na';

  @override
  String get forwardingSkipHolidays => 'Ne o svátcích';

  @override
  String get forwardingStatusCustom1 => 'Oběd';

  @override
  String get forwardingStatusCustom2 => 'Služební cesta';

  @override
  String get forwardingTargetBusy => 'Obsazovací tón';

  @override
  String get forwardingTargetCallFlow => 'Tok hovorů';

  @override
  String get forwardingTargetExtension => 'Jiná linka';

  @override
  String get forwardingTargetExternal => 'Externí číslo';

  @override
  String get forwardingTargetFax => 'Faxová schránka';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'Pravidlu stavu $status chybí linka nebo číslo.';
  }

  @override
  String get forwardingTargetMenu => 'Menu';

  @override
  String get forwardingTargetMissing => 'Vyberte linku nebo zadejte číslo.';

  @override
  String get forwardingTargetMyMobile => 'Můj mobil';

  @override
  String get forwardingTargetNone => 'Nikam, ukončit hovor';

  @override
  String get forwardingTargetQueue => 'Fronta';

  @override
  String get forwardingTargetRingGroup => 'Vyzváněcí skupina';

  @override
  String get forwardingTargetUnknown => 'Cíl, který nemůžete zobrazit';

  @override
  String get forwardingTargetVoicemail => 'Hlasová schránka';

  @override
  String get forwardingTo => 'Do';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Do $at, potom $status';
  }

  @override
  String get forwardingWhenBreak => 'O přestávkách';

  @override
  String get forwardingWhenBusy => 'Při obsazení';

  @override
  String get forwardingWhenBusyHint => 'Když už nepřijímáte další hovory nebo jeden odmítnete.';

  @override
  String get forwardingWhenClosed => 'Mimo otevírací dobu';

  @override
  String get forwardingWhenHoliday => 'O svátcích';

  @override
  String get forwardingWhenNoAnswer => 'Když nikdo nepřijme';

  @override
  String get forwardingWhenNoAnswerHint => 'Po době vyzvánění, nebo hned, když nevyzvání žádné zařízení.';

  @override
  String get forwardingWhenOpen => 'V otevírací době';

  @override
  String get forwardingWhenTimes => 'Ve dnech a časech';

  @override
  String get forwardingWhenUnregistered => 'Když žádné zařízení není online';

  @override
  String get forwardingWhenUnregisteredHint =>
      'Když není přihlášený žádný z vašich telefonů, aplikací ani webových telefonů.';

  @override
  String get hold => 'Podržet';

  @override
  String get keypad => 'Klávesnice';

  @override
  String get knockAdmit => 'Vpustit';

  @override
  String knockCount(String count) {
    return 'Čeká: $count';
  }

  @override
  String get knockDeny => 'Odmítnout';

  @override
  String get knockFailed => 'To se nepovedlo. Zkuste to znovu.';

  @override
  String get knockJoin => 'Připojit se';

  @override
  String knockMore(String count) {
    return 'Čekají ještě: $count';
  }

  @override
  String get knockNone => 'Teď nikdo nečeká';

  @override
  String get knockNotice => 'Někdo čeká na vaši schůzku';

  @override
  String get knockPersonal => 'Osobní místnost';

  @override
  String get knockTitle => 'Kdo čeká na vaše schůzky';

  @override
  String get microphone => 'Mikrofon';

  @override
  String get mute => 'Ztlumit';

  @override
  String get password => 'Heslo';

  @override
  String get phoneDeviceDisabled => 'Toto zařízení je pro hovory vypnuté. Požádej správce, aby ho zapnul.';

  @override
  String get phoneDeviceRemoved =>
      'Toto zařízení bylo odebráno. Připojte se znovu, abyste zde mohli volat a přijímat hovory.';

  @override
  String get phoneNoCalls => 'Na tomto zařízení teď nejde volat.';

  @override
  String get phoneReplaced => 'Telefon byl otevřen v jiné kopii této aplikace.';

  @override
  String get phoneServerRefused => 'Server toto zařízení nepřijal.';

  @override
  String get phoneSetupCopy => 'Zkopírovat odkaz';

  @override
  String get phoneSetupExpired => 'Platnost odkazu pro nastavení vypršela.';

  @override
  String get phoneSetupHide => 'Skrýt';

  @override
  String get phoneSetupLink => 'Odkaz pro nastavení aplikace';

  @override
  String get phoneSetupQr => 'QR kód pro nastavení aplikace';

  @override
  String get phoneSetupReplace => 'Nahradit';

  @override
  String get phoneSetupScan => 'Naskenujte tento kód v aplikaci NeoPBX. Odkaz funguje jednou a platí pět minut.';

  @override
  String get phoneSetupShow => 'Zobrazit QR kód';

  @override
  String get phoneSetupTitle => 'Nastavit aplikaci v telefonu';

  @override
  String get phoneSignInUnreadable =>
      'Aplikace nemůže přečíst uložené přihlášení. Odemkni klíčenku nebo se přihlas znovu.';

  @override
  String get pushCheckBattery => 'Úspora baterie může bránit vyzvánění hovorů, když běží NeoPBX na pozadí.';

  @override
  String get pushCheckDoNotDisturb => 'Režim Nerušit zadržuje hovory. Aby zvonily, povolte hovory od kohokoli.';

  @override
  String get pushCheckFullScreen => 'Hovory nemohou zaplnit obrazovku, když je telefon zamčený.';

  @override
  String get pushCheckMicrophone => 'Mikrofon je pro NeoPBX vypnutý. Druhá strana vás neuslyší.';

  @override
  String get pushCheckNotifications =>
      'Oznámení jsou pro NeoPBX vypnutá. Při zavřené aplikaci se hovory nemusí zobrazit.';

  @override
  String get pushChecksOk => 'Nic v tomto telefonu nebrání vyzvánění hovorů.';

  @override
  String get pushChecksText => 'Ověřte, že hovory dorazí na tento telefon, i když je NeoPBX zavřený.';

  @override
  String get pushChecksTitle => 'Hovory při zavřené aplikaci';

  @override
  String get pushEndedOffline => 'Hovor skončil, když byl tento telefon offline.';

  @override
  String get pushNewFax => 'Nový fax';

  @override
  String get pushNewVoicemail => 'Nová hlasová zpráva';

  @override
  String get pushOnlyWhileOpen =>
      'Tato verze nemá službu push, proto hovory přicházejí jen tehdy, když je NeoPBX otevřený.';

  @override
  String get pushProvisionalCaller => 'Hovor NeoPBX';

  @override
  String get pushTestButton => 'Poslat zkušební hovor na tento telefon';

  @override
  String get pushTestCallName => 'Zkušební hovor NeoPBX';

  @override
  String get pushTestLost =>
      'Zkušební hovor opustil telefonní ústřednu, ale na tento telefon nedorazil. Zkontrolujte body výše.';

  @override
  String get pushTestRang => 'Zkušební hovor na tomto telefonu zazvonil.';

  @override
  String get pushTestRefused =>
      'Služba oznámení push zkušební hovor odmítla. Požádejte správce, ať zkontroluje push relay.';

  @override
  String get pushTestSent => 'Teď zavřete aplikaci nebo zamkněte telefon. Zkušební hovor zazvoní za 10 sekund.';

  @override
  String get pushTestUnknown => 'Telefonní ústředna nedokáže říct, co se se zkušebním hovorem stalo.';

  @override
  String get pushTestWaiting => 'Zkušební hovor je na cestě.';

  @override
  String get queuesActionFailed => 'To se nepovedlo. Zkuste to znovu.';

  @override
  String get queuesEndBreak => 'Ukončit přestávku';

  @override
  String get queuesLogInAll => 'Přihlásit všude';

  @override
  String get queuesLogOutAll => 'Odhlásit všude';

  @override
  String get queuesLoggedIn => 'Přihlášen';

  @override
  String queuesLoggedInTo(String name) {
    return 'Přihlášen do $name';
  }

  @override
  String get queuesMineFailed => 'Vaše fronty se nepodařilo načíst.';

  @override
  String get queuesOnBreakSince => 'Přestávka od';

  @override
  String get queuesStateAvailable => 'Volný';

  @override
  String get queuesStateBusy => 'V hovoru';

  @override
  String get queuesStateLoggedOut => 'Odhlášen';

  @override
  String get queuesStateOnBreak => 'Přestávka';

  @override
  String get queuesStateRinging => 'Vyzvání';

  @override
  String get queuesStateWrapUp => 'Dokončování';

  @override
  String get queuesTakeBreak => 'Dát si přestávku';

  @override
  String get queuesTitle => 'Moje fronty';

  @override
  String get readOnlyPage => 'Tuto stránku můžete zobrazit, ale ne měnit.';

  @override
  String get recentAddContact => 'Přidat do kontaktů';

  @override
  String get recentAll => 'Vše';

  @override
  String get recentCallBack => 'Zavolat zpět';

  @override
  String get recentContactsDenied => 'Povolte přístup ke kontaktům v nastavení telefonu pro uložení tohoto čísla.';

  @override
  String get recentCopyNumber => 'Kopírovat číslo';

  @override
  String get recentDetailFailed => 'Podrobnosti hovoru se nepodařilo načíst.';

  @override
  String get recentEarpiece => 'Sluchátko';

  @override
  String get recentElsewhere => 'Přijal někdo jiný';

  @override
  String get recentEmptyIncoming => 'Žádné příchozí hovory.';

  @override
  String get recentEmptyMissed => 'Žádné zmeškané hovory.';

  @override
  String get recentEmptyOutgoing => 'Žádné odchozí hovory.';

  @override
  String get recentEmptyText => 'Hovory, které vedeš a přijímáš na svých zařízeních, se zobrazí tady.';

  @override
  String get recentEmptyTitle => 'Zatím žádné hovory';

  @override
  String get recentFactCall => 'Hovor';

  @override
  String get recentFactDevice => 'Zařízení';

  @override
  String get recentFactLength => 'Délka';

  @override
  String get recentFactLine => 'Linka';

  @override
  String get recentFactQuality => 'Kvalita';

  @override
  String get recentFactQueue => 'Fronta';

  @override
  String get recentFactWhen => 'Kdy';

  @override
  String get recentHelpLine => 'Linka pomoci';

  @override
  String get recentHiddenNumber => 'Skryté číslo';

  @override
  String get recentIncoming => 'Příchozí';

  @override
  String get recentLoadFailed => 'Hovory se nepodařilo načíst.';

  @override
  String get recentLoadMore => 'Načíst další';

  @override
  String get recentMissed => 'Zmeškaný';

  @override
  String get recentMissedAsFax => 'Zmeškaný hovor, zněl jako fax';

  @override
  String get recentNoExtension => 'Váš účet zatím nemá klapku.';

  @override
  String get recentOpenDialPad => 'Otevřít klávesnici';

  @override
  String get recentOutgoing => 'Odchozí';

  @override
  String get recentPause => 'Pozastavit';

  @override
  String get recentPlay => 'Přehrát';

  @override
  String get recentPlayerFailed => 'Zvuk nešlo přehrát.';

  @override
  String get recentPosition => 'Pozice';

  @override
  String get recentRecordingForbidden => 'Na tomto serveru nemůžete poslouchat nahrávky.';

  @override
  String get recentRecordingProcessing => 'Nahrávka se připravuje.';

  @override
  String get recentRecordingTitle => 'Nahrávka';

  @override
  String get recentSavedContact => 'Uloženo do kontaktů';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Mluvčí $channel';
  }

  @override
  String get recentSummaryTitle => 'Shrnutí';

  @override
  String get recentTranscribe => 'Přepsat';

  @override
  String get recentTranscriptLoadFailed => 'Přepis se nepodařilo načíst.';

  @override
  String get recentTranscriptNone => 'Žádný přepis není.';

  @override
  String get recentTranscriptPending => 'Přepis se vytváří.';

  @override
  String get recentTranscriptSilent => 'Nikdo v ní nemluvil.';

  @override
  String get recentTranscriptTitle => 'Přepis';

  @override
  String get record => 'Nahrávat';

  @override
  String get recordingsActionFailed => 'Nepovedlo se to. Zkuste to znovu.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from pro $to';
  }

  @override
  String get recordingsDelete => 'Smazat';

  @override
  String get recordingsDeleteConfirm => 'Nahrávka se smaže na serveru i v archivu. Nelze to vrátit.';

  @override
  String get recordingsDeleteTitle => 'Smazat tuto nahrávku?';

  @override
  String get recordingsEmpty => 'Zatím nebyl nahrán žádný hovor.';

  @override
  String get recordingsLoadFailed => 'Nahrávky nešlo načíst.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: nenahráno';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: nenahráno od $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: nenahráno od $from do $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: nenahráno do $to';
  }

  @override
  String get recordingsNotPlayable => 'Tato nahrávka nemá soubor k přehrání.';

  @override
  String get recordingsTitle => 'Nahrávky';

  @override
  String get recoveryCode => 'Obnovovací kód';

  @override
  String get refresh => 'Obnovit';

  @override
  String get retry => 'Zkusit znovu';

  @override
  String get save => 'Uložit';

  @override
  String get sessionsAppHeading => 'Relace aplikací';

  @override
  String get sessionsBrowserHeading => 'Relace v prohlížeči';

  @override
  String get sessionsBrowserWebOnly => 'Relace v prohlížeči lze zobrazit a ukončit jen ve webové konzoli.';

  @override
  String get sessionsEmpty => 'Žádné relace.';

  @override
  String get sessionsEnd => 'Ukončit';

  @override
  String get sessionsEndFailed => 'Relaci se nepodařilo ukončit.';

  @override
  String get sessionsEndThisPhone =>
      'Tím se tenhle telefon odhlásí od téhle ústředny. Později se můžeš přihlásit znovu.';

  @override
  String sessionsLastSeen(String time) {
    return 'Naposledy aktivní: $time';
  }

  @override
  String get sessionsLoadFailed => 'Relace se nepodařilo načíst.';

  @override
  String get sessionsOwnNote => 'Kde je tvůj účet právě přihlášený.';

  @override
  String get sessionsSignOutEverywhere => 'Odhlásit všude…';

  @override
  String get sessionsSignOutEverywhereConfirm => 'Každá relace tvého účtu skončí, i tato. Pak se znovu přihlásíš.';

  @override
  String sessionsStartedAt(String date) {
    return 'Přihlášeno $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Přihlášeno $date z $ip';
  }

  @override
  String get sessionsTitle => 'Relace';

  @override
  String get sessionsUnknownDevice => 'Neznámý prohlížeč';

  @override
  String get settingsAbout => 'O aplikaci';

  @override
  String get settingsAllowNotifications => 'Povolit oznámení';

  @override
  String get settingsAppLock => 'Zámek aplikace';

  @override
  String get settingsAppLock15m => '15 minut';

  @override
  String get settingsAppLock1m => '1 minuta';

  @override
  String get settingsAppLock30m => '30 minut';

  @override
  String get settingsAppLock5m => '5 minut';

  @override
  String get settingsAppLockAfter => 'Zamknout po';

  @override
  String get settingsAppLockHint =>
      'Zamkne otevření aplikace otiskem prstu, obličejem nebo zámkem obrazovky telefonu a skryje obsah v přepínači aplikací. Příchozí hovory a oznámení se zobrazují dál.';

  @override
  String get settingsAppLockImmediately => 'Okamžitě';

  @override
  String get settingsAppLockUnavailable =>
      'Nejprve nastavte otisk prstu, obličej nebo zámek obrazovky v nastavení telefonu.';

  @override
  String get settingsAppLockedReason => 'Odemknout NeoPBX';

  @override
  String get settingsAppLockedTitle => 'NeoPBX je zamčený';

  @override
  String get settingsAppUnlock => 'Odemknout';

  @override
  String get settingsAppearance => 'Vzhled';

  @override
  String get settingsCallWaiting => 'Čekající hovor';

  @override
  String get settingsCalls => 'Hovory';

  @override
  String get settingsClose => 'Zavřít nastavení';

  @override
  String get settingsDefaultRoute => 'Výchozí zvukový výstup';

  @override
  String get settingsDeviceOffline => 'Offline';

  @override
  String get settingsDeviceOnline => 'Online';

  @override
  String get settingsDevicesEmpty => 'Žádná registrovaná zařízení.';

  @override
  String get settingsDevicesHeading => 'Registrovaná zařízení';

  @override
  String get settingsDevicesNoPermission => 'Seznam zařízení v této telefonní ústředně mohou zobrazit jen správci.';

  @override
  String get settingsDiagnostics => 'Uložit diagnostiku';

  @override
  String get settingsDiagnosticsFailed => 'Diagnostický soubor se nepodařilo uložit.';

  @override
  String get settingsDiagnosticsHint => 'Zapíše soubor bez tokenů, telefonních čísel a jmen.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Diagnostika uložena do $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Pokud se hovor nepovedl, uložte to hned po něm a pošlete soubor tomu, kdo spravuje vaši telefonní ústřednu.';

  @override
  String get settingsForwarding => 'Přesměrování';

  @override
  String get settingsForwardingTitle => 'Stav a přesměrování';

  @override
  String get settingsGallery => 'Galerie komponent';

  @override
  String get settingsInputLevel => 'Vstupní úroveň';

  @override
  String get settingsLanguage => 'Jazyk';

  @override
  String get settingsLicences => 'Licence';

  @override
  String get settingsLicencesNotices => 'Oznámení třetích stran';

  @override
  String get settingsLicencesPackages => 'Balíčky';

  @override
  String get settingsMoveDown => 'Posunout dolů';

  @override
  String get settingsMoveUp => 'Posunout nahoru';

  @override
  String get settingsNoiseDefault => 'Potlačení hluku ve výchozím nastavení';

  @override
  String get settingsNotifications => 'Oznámení';

  @override
  String get settingsNotifyCalls => 'Příchozí hovory';

  @override
  String get settingsNotifyFax => 'Faxy';

  @override
  String get settingsNotifyHidePreview => 'Skrýt odesílatele a text zprávy';

  @override
  String get settingsNotifyHidePreviewHint => 'Zobrazí jen NeoPBX a Nová zpráva, bez rychlé odpovědi.';

  @override
  String get settingsNotifyMeetings => 'Schůzky';

  @override
  String get settingsNotifyMessages => 'Zprávy';

  @override
  String get settingsNotifyMissed => 'Zmeškané hovory';

  @override
  String get settingsNotifyOngoing => 'Probíhající hovory';

  @override
  String get settingsNotifyPermissionOff => 'Oznámení jsou v nastavení telefonu vypnutá.';

  @override
  String get settingsNotifyVoicemail => 'Hlasová schránka';

  @override
  String get settingsOpenPhoneSettings => 'Otevřít nastavení telefonu';

  @override
  String get settingsPermissionDefault => 'Zatím nevyžádáno';

  @override
  String get settingsPermissionDenied => 'Blokováno';

  @override
  String get settingsPermissionGranted => 'Povoleno';

  @override
  String get settingsPhoneCallList => 'Zobrazovat hovory v seznamu hovorů telefonu';

  @override
  String get settingsPhoneSystemActive => 'Číselník volá z této ústředny';

  @override
  String get settingsPhoneSystemName => 'Název v tomto telefonu';

  @override
  String get settingsPhoneSystemRename => 'Přejmenovat';

  @override
  String get settingsPhoneSystemRenameTitle => 'Přejmenovat telefonní ústřednu';

  @override
  String get settingsPlayTone => 'Přehrát vyzvánění';

  @override
  String get settingsRemove => 'Odebrat z tohoto telefonu';

  @override
  String get settingsRemoveEmergency => 'Probíhá tísňové volání. Nejprve zavěste.';

  @override
  String get settingsRemoveText => 'Aplikace se odhlásí a zapomene tuto ústřednu. Později ji můžeš přidat znovu.';

  @override
  String settingsRemoveTitle(String name) {
    return 'Odebrat $name?';
  }

  @override
  String get settingsRingTone => 'Vyzvánění';

  @override
  String get settingsRingToneSystem => 'Výchozí v telefonu';

  @override
  String get settingsRouteBluetooth => 'Bluetooth nebo sluchátka';

  @override
  String get settingsRouteEarpiece => 'Telefon';

  @override
  String get settingsRouteSpeaker => 'Reproduktor';

  @override
  String get settingsRunSetup => 'Spustit nastavení znovu';

  @override
  String get settingsSameAsPhone => 'Stejně jako telefon';

  @override
  String get settingsSecurity => 'Zabezpečení';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: server $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: verze není dostupná';
  }

  @override
  String get settingsSessionsAndDevices => 'Relace a zařízení';

  @override
  String get settingsSessionsThisPhone => 'Tento telefon';

  @override
  String get settingsSignInAgain => 'Znovu se přihlásit';

  @override
  String get settingsSignOutAfterCall => 'Odhlásí se po skončení hovoru.';

  @override
  String get settingsSignOutNotDeleted =>
      'Odhlášeno. Uložené přihlášení se z tohoto zařízení zatím nepodařilo smazat. NeoPBX to zkusí znovu.';

  @override
  String get settingsSignOutPhone => 'Odhlásit se v tomto telefonu';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Na tomto telefonu nebudete dostávat hovory z $name, dokud se znovu nepřihlásíte.';
  }

  @override
  String get settingsSmartPaste => 'Chytré vkládání';

  @override
  String get settingsSmartPasteHint => 'Nabídnout volání nebo vložení, když je ve schránce telefonní číslo.';

  @override
  String get settingsStaySignedIn => 'Zůstat přihlášen';

  @override
  String get settingsStopTest => 'Zastavit';

  @override
  String get settingsTestMic => 'Vyzkoušet mikrofon';

  @override
  String get settingsTestSpeaker => 'Přehrát zkušební tón';

  @override
  String get settingsTitle => 'Nastavení';

  @override
  String get settingsToneBright => 'Jasné';

  @override
  String get settingsToneChord => 'Akord';

  @override
  String get settingsToneClassic => 'Klasické';

  @override
  String get settingsToneSoft => 'Jemné';

  @override
  String settingsVersion(String version) {
    return 'Verze $version';
  }

  @override
  String get settingsVibration => 'Vibrace';

  @override
  String get setupAudioText => 'Řekněte něco. Pruhem se pohne, jakmile vás mikrofon uslyší.';

  @override
  String get setupAudioTitle => 'Otestujte zvuk';

  @override
  String get setupMicAllow => 'Povolit mikrofon';

  @override
  String get setupMicAllowed => 'Mikrofon je povolený.';

  @override
  String get setupMicText => 'NeoPBX potřebuje mikrofon k volání a přijímání hovorů. Zvuk se přenáší jen během hovoru.';

  @override
  String get setupNotificationsAllowed => 'Oznámení jsou povolená.';

  @override
  String get setupNotificationsText => 'NeoPBX používá oznámení pro příchozí hovory, zprávy a hlasovou schránku.';

  @override
  String get setupPlayTestSound => 'Přehrát zkušební zvuk';

  @override
  String get setupSkip => 'Přeskočit';

  @override
  String get setupStart => 'Spustit';

  @override
  String setupStep(String current, String total) {
    return 'Krok $current z $total';
  }

  @override
  String get setupSystemText =>
      'Hovory z číselníku jdou přes tuto telefonní ústřednu. Další můžete přidat později v Nastavení.';

  @override
  String get setupSystemTitle => 'Vyberte svou telefonní ústřednu';

  @override
  String get signIn => 'Přihlásit se';

  @override
  String get signInAddressNotAllowed => 'Tahle ústředna není z vaší adresy dostupná.';

  @override
  String get signInCode => 'Kód';

  @override
  String get signInCodeText => 'Otevři ověřovací aplikaci a zadej šest číslic, které ukazuje pro tuto ústřednu.';

  @override
  String get signInCodeTitle => 'Zadej kód';

  @override
  String get signInEnrolAccountNote =>
      'Než budeš pokračovat, ujisti se, že téhle ústředně důvěřuješ. Telefon se přihlásí k účtu, který kód vytvořil.';

  @override
  String get signInEnrolCameraDenied =>
      'Povol v nastavení telefonu přístup ke kameře pro skenování QR kódu, nebo místo toho importuj soubor nastavení.';

  @override
  String get signInEnrolCameraUnavailable =>
      'V tomhle zařízení není dostupná kamera. Importuj místo toho soubor nastavení.';

  @override
  String get signInEnrolConfirm => 'Přihlásit se k téhle ústředně';

  @override
  String get signInEnrolExpired =>
      'Tenhle nastavovací kód vypršel nebo už byl použit. Vytvoř nový ve webové konzoli a zkus to znovu.';

  @override
  String get signInEnrolInvalid => 'Tenhle nastavovací kód nebo soubor není platný.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'V tomhle telefonu už je na téhle ústředně účet $account. Pokračováním to přihlášení nahradíš.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Ústředna: $host';
  }

  @override
  String get signInEnrolTitle => 'Potvrdit nastavení';

  @override
  String get signInErrorUnknown => 'Něco se pokazilo. Zkus to znovu.';

  @override
  String get signInImportFile => 'Importovat soubor nastavení';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Účet: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Tento kód nefunguje. Požádejte toho, kdo vám ho dal, o nový.';

  @override
  String get signInInviteNeedsBrowser =>
      'Tento telefonní systém vyžaduje druhý faktor, který tato aplikace nastavit neumí. Otevřete odkaz v prohlížeči, zvolte heslo a pak se přihlaste zde.';

  @override
  String get signInInviteNote =>
      'Pokračujte jen tehdy, pokud jste to vy a tomuto telefonnímu systému důvěřujete. Potom si zvolíte, jak se budete přihlašovat.';

  @override
  String get signInInviteTitle => 'Vaše pozvánka';

  @override
  String get signInMustEnrol =>
      'Tvoje ústředna nejdřív vyžaduje druhý faktor. Nastav ho ve webové konzoli a pak se přihlas tady.';

  @override
  String get signInNoKeyring =>
      'Tenhle počítač nemá klíčenku, která by bezpečně uložila tvoje přihlášení. Nastav GNOME Keyring nebo KWallet a zkus to znovu.';

  @override
  String get signInNoMethods => 'Tahle ústředna nenabízí žádný způsob přihlášení pro tuto aplikaci.';

  @override
  String get signInOtherAddress => 'Použít jinou adresu';

  @override
  String get signInPasskey => 'Přihlásit se přístupovým klíčem';

  @override
  String get signInPasskeyFailed => 'Přihlášení přístupovým klíčem nefungovalo.';

  @override
  String get signInPasskeyNone => 'V tomto telefonu nebyl nalezen žádný přístupový klíč pro tuto ústřednu.';

  @override
  String signInPresetServer(String host) {
    return 'Správce nastavil tento server: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Přihlásit se přes $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'Přihlášení přes $name nebylo dokončeno.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Tato ústředna zatím nemůže přihlásit aplikaci přes $name. Přihlas se heslem nebo se zeptej správce.';
  }

  @override
  String get signInRecoverySaved => 'Uložil(a) jsem je';

  @override
  String get signInRecoveryText =>
      'Každý kód vás jednou přihlásí, pokud tento telefon ztratíte. Uložte je na bezpečné místo. Vidíte je jen teď.';

  @override
  String get signInRecoveryTitle => 'Uložte si záložní kódy';

  @override
  String get signInScanQr => 'Naskenovat QR kód';

  @override
  String get signInSessionAfterCall => 'Tvoje relace skončila. Po tomto hovoru se znovu přihlas.';

  @override
  String get signInSessionEnded => 'Tvoje relace na serveru skončila, přihlas se prosím znovu.';

  @override
  String get signInSessionMigrated => 'Aplikace změnila způsob přihlašování, přihlas se prosím znovu.';

  @override
  String get signInSessionNotSaved =>
      'Nové přihlášení se nepodařilo uložit do tohoto zařízení. Odemkni zařízení nebo jeho klíčenku, zkontroluj úložiště a pak se přihlas znovu.';

  @override
  String get signInSessionReused =>
      'Byla použita starší kopie tohoto přihlášení, proto bylo z bezpečnostních důvodů ukončeno. Přihlas se znovu a v Relacích zkontroluj zařízení, která neznáš.';

  @override
  String get signInSessionUnknown => 'Tato telefonní ústředna už toto přihlášení nezná. Přihlas se znovu.';

  @override
  String get signInSetupNewPassword => 'Nové heslo';

  @override
  String get signInSetupPasskey => 'Použít přístupový klíč v tomto telefonu';

  @override
  String get signInSetupPasswordMismatch => 'Hesla se liší.';

  @override
  String get signInSetupRepeatPassword => 'Zopakujte heslo';

  @override
  String get signInSetupSavePassword => 'Uložit heslo';

  @override
  String get signInSetupText => 'Od teď se budete přihlašovat tímto. Nikdo jiný to nezjistí, ani váš správce.';

  @override
  String get signInSetupTitle => 'Zvolte, jak se budete přihlašovat';

  @override
  String signInTitle(String name) {
    return 'Přihlásit se k $name';
  }

  @override
  String get signInUseAppCode => 'Použít kód z aplikace';

  @override
  String get signInUseRecovery => 'Použít obnovovací kód';

  @override
  String get signOut => 'Odhlásit se';

  @override
  String get speaker => 'Reproduktor';

  @override
  String get speechMakeTranscript => 'Přepsat';

  @override
  String get speechMakeTranscriptAgain => 'Přepsat znovu';

  @override
  String get speechSummaryPending => 'Shrnutí se píše.';

  @override
  String get speechSummaryTitle => 'Shrnutí';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Žádný přepis: $reason';
  }

  @override
  String get speechTranscriptPending => 'Přepis se vytváří.';

  @override
  String get speechTranscriptSilent => 'Nikdo v ní nemluvil.';

  @override
  String get speechTranscriptTitle => 'Přepis';

  @override
  String get statusActive => 'Aktivní';

  @override
  String get statusAvailable => 'Dostupný';

  @override
  String get statusAvailableDetail => 'Hovory zvoní na všech tvých zařízeních';

  @override
  String get statusAway => 'Pryč';

  @override
  String get statusAwayDetail => 'Hovory dál zvoní, tým vidí, že jsi pryč';

  @override
  String statusChange(String status) {
    return 'Tvůj stav: $status. Změnit stav';
  }

  @override
  String get statusClear => 'Vymazat stav';

  @override
  String get statusCustomTime => 'Vybrat čas';

  @override
  String get statusDnd => 'Nerušit';

  @override
  String get statusDndDetail => 'Hovory jdou do hlasové schránky';

  @override
  String get statusDuration1h => '1 hodina';

  @override
  String get statusDuration2h => '2 hodiny';

  @override
  String get statusDuration30m => '30 minut';

  @override
  String get statusDuration4h => '4 hodiny';

  @override
  String get statusDuration8h => '8 hodin';

  @override
  String get statusNoRingDetail => 'Hovory nevyzvánějí na vašich zařízeních';

  @override
  String get statusRevertTo => 'Poté přepnout zpět na';

  @override
  String get statusSave => 'Uložit';

  @override
  String get statusTitle => 'Tvůj stav';

  @override
  String statusUntilShort(String time) {
    return 'do $time';
  }

  @override
  String get stayChannel => 'Připojení';

  @override
  String get stayConnecting => 'Připojování';

  @override
  String stayMissed(String time) {
    return 'NeoPBX byl ukončen. Hovory nezvonily od $time.';
  }

  @override
  String get stayOffline => 'Hovory teď nezvoní';

  @override
  String get stayOpenAgain => 'Otevřete NeoPBX, aby se znovu připojil.';

  @override
  String get stayReady => 'Připraveno na hovory';

  @override
  String get staySetting => 'Zůstat připojeno kvůli hovorům';

  @override
  String get staySettingText =>
      'Tato aplikace nemá službu push, a proto zůstává připojená, aby zvonila i zavřená. To stojí baterii.';

  @override
  String staySystemsAway(String names) {
    return 'Nepřipojeno: $names';
  }

  @override
  String get stepUpCode => 'Kód z tvé aplikace';

  @override
  String get stepUpCodeHint => 'Nebo jeden z tvých obnovovacích kódů.';

  @override
  String get stepUpCodeRequired => 'Zadej kód.';

  @override
  String get stepUpConfirm => 'Potvrdit';

  @override
  String get stepUpFailed => 'Heslo nebo kód je špatně.';

  @override
  String get stepUpMessage => 'Tato změna znovu potřebuje tvoje heslo.';

  @override
  String get stepUpPasskey => 'Použít přístupový klíč';

  @override
  String get stepUpPasskeyFailed => 'Nepovedlo se. Bezpečnostní klíč bez PINu potřebuje i vaše heslo.';

  @override
  String get stepUpPassword => 'Tvoje heslo';

  @override
  String get stepUpPasswordRequired => 'Zadej heslo.';

  @override
  String stepUpProvider(String name) {
    return 'Potvrďte u $name, že jste to vy. Otevře se to v prohlížeči a potom se vrátíte do aplikace.';
  }

  @override
  String get stepUpProviderContinue => 'Pokračovat';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Žádný prohlížeč v tomto zařízení nemohl otevřít $name. Nainstalujte nebo zapněte prohlížeč a zkuste to znovu.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name potvrdil, že jste to vy, ale neuvedl, kdy jste se přihlásili, takže to NeoPBX nemůže přijmout. Správce musí u $name zapnout posílání času přihlášení.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name vás nepožádal o nové přihlášení, a proto nemohl potvrdit, že jste to vy. Odhlaste se u $name, znovu se tam přihlaste a zkuste to ještě jednou.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'U $name jste se přihlásili jako někdo jiný. Přihlaste se tam svým účtem a zkuste to znovu.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name nepotvrdil, že jste to vy. Přihlášení tam bylo zrušeno nebo odmítnuto.';
  }

  @override
  String get stepUpProviderSignedOut =>
      'Mezitím jste byli odhlášeni. Přihlaste se znovu a proveďte změnu ještě jednou.';

  @override
  String get stepUpProviderTooLate => 'Potvrzení trvalo příliš dlouho. Zkuste to znovu.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name teď není dostupný. Zkuste to za chvíli znovu.';
  }

  @override
  String get stepUpTitle => 'Potvrď, že jsi to ty';

  @override
  String get stop => 'Zastavit';

  @override
  String get systemsAdd => 'Přidat telefonní ústřednu';

  @override
  String systemsDetail(String name, String number) {
    return '$name, linka $number';
  }

  @override
  String get systemsHeading => 'Telefonní ústředny';

  @override
  String get systemsSignedOut => 'Odhlášeno';

  @override
  String get systemsTitle => 'Telefonní ústředna';

  @override
  String get tabsChat => 'Chat';

  @override
  String get tabsContacts => 'Kontakty';

  @override
  String get tabsFax => 'Fax';

  @override
  String get tabsRecent => 'Nedávné';

  @override
  String tabsRecentCount(String count) {
    return 'Poslední ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Poslední, $count zmeškaných';
  }

  @override
  String get tabsTeam => 'Tým';

  @override
  String get tabsVoicemail => 'Hlasová schránka';

  @override
  String get teamAllDepartments => 'Všechna oddělení';

  @override
  String get teamChatAction => 'Chat';

  @override
  String get teamDepartment => 'Oddělení';

  @override
  String get teamEmptyText => 'Tví kolegové a jejich stav se zobrazí tady.';

  @override
  String get teamEmptyTitle => 'Žádní kolegové k zobrazení';

  @override
  String get teamEveryone => 'Všichni';

  @override
  String teamExtensionLine(String number) {
    return 'Klapka $number';
  }

  @override
  String get teamFavourite => 'Oblíbený';

  @override
  String get teamFavouriteFailed => 'Oblíbeného se nepodařilo uložit. Zkuste to znovu.';

  @override
  String get teamFavourites => 'Oblíbené';

  @override
  String get teamFavouritesOnly => 'Zobrazit jen oblíbené';

  @override
  String get teamLoadFailed => 'Kolegy se nepodařilo načíst.';

  @override
  String get teamNobodyMatches => 'Nikdo z týmu neodpovídá.';

  @override
  String get teamNumbers => 'Čísla';

  @override
  String get teamPresenceOffline => 'Offline';

  @override
  String get teamPresenceOnCall => 'Telefonuje';

  @override
  String get teamPresenceOnHold => 'Podržen';

  @override
  String get teamPresenceRinging => 'Zvoní';

  @override
  String get teamQueueBreak => 'Na přestávce';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, nikdo nečeká';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count čeká';
  }

  @override
  String get teamSearch => 'Hledat v týmu';

  @override
  String get teamStatusCustom1 => 'Oběd';

  @override
  String get teamStatusCustom2 => 'Služební cesta';

  @override
  String get teamStatusNote => 'Stav';

  @override
  String get themeDark => 'Tmavý';

  @override
  String get themeLight => 'Světlý';

  @override
  String get today => 'Dnes';

  @override
  String get undo => 'Zpět';

  @override
  String get updateAllow => 'Android se jednou zeptá, zda NeoPBX smí instalovat vlastní aktualizace.';

  @override
  String get updateAllowButton => 'Povolit';

  @override
  String get updateBlocked => 'Tento telefon aktualizaci nedovoluje. Zeptejte se správce.';

  @override
  String get updateBusy => 'Ne během hovoru ani při odesílání faxu. Zkuste to potom znovu.';

  @override
  String get updateByAdmin => 'Tuto aplikaci aktualizuje váš správce.';

  @override
  String updateDeveloper(String version) {
    return 'Android nepřijal verzi $version: Google jejího vývojáře ještě nezná. Takové aplikace lze povolit v možnostech pro vývojáře v telefonu.';
  }

  @override
  String get updateInstall => 'Aktualizovat';

  @override
  String get updateInstallText => 'NeoPBX se na chvíli zavře. Hovory hned potom zase zvoní, i než ji otevřete.';

  @override
  String get updateLook => 'Vyhledat aktualizace';

  @override
  String get updateLooking => 'Hledání aktualizací…';

  @override
  String get updateNetwork => 'Android nemohl aktualizaci ověřit. Připojte telefon k internetu a zkuste to znovu.';

  @override
  String get updateNoPackage => 'Nová verze nemá balíček pro toto zařízení.';

  @override
  String get updateNoSpace => 'V telefonu není dost místa pro aktualizaci.';

  @override
  String get updateOtherApp => 'Aplikace, která NeoPBX nainstalovala, ji také aktualizuje.';

  @override
  String get updateOwnBuild => 'Tato kopie nepochází od NeoPBX, a proto od něj nedostává aktualizace.';

  @override
  String updateReady(String version) {
    return 'Verze $version je připravena.';
  }

  @override
  String get updateTitle => 'Aktualizace';

  @override
  String get updateUpToDate => 'NeoPBX je aktuální.';

  @override
  String updateWaitsWifi(String version) {
    return 'Vyšla verze $version. Stáhne se, jakmile bude telefon na Wi-Fi.';
  }

  @override
  String get updateWifiOnly => 'Stahovat jen přes Wi-Fi';

  @override
  String get username => 'Uživatelské jméno';

  @override
  String get voicemailAccessDenied => 'Nemáš oprávnění zobrazit nebo měnit tuto schránku.';

  @override
  String get voicemailActionFailed => 'Nepovedlo se to. Zkus to znovu.';

  @override
  String get voicemailActiveGreeting => 'Aktivní uvítání';

  @override
  String get voicemailAudioFailed => 'Nahrávku se nepodařilo přehrát. Zkus to znovu.';

  @override
  String get voicemailAudioOutput => 'Zvukový výstup';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Zvukový výstup: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Vypnuto: volající nemohou zanechat zprávy';

  @override
  String get voicemailBoxPicker => 'Schránka';

  @override
  String get voicemailCallBack => 'Zavolat zpět';

  @override
  String get voicemailChatUnavailable => 'Chat s tímto kolegou se nepodařilo otevřít.';

  @override
  String get voicemailColCaller => 'Volající';

  @override
  String get voicemailColLength => 'Délka';

  @override
  String get voicemailColReceived => 'Přijato';

  @override
  String get voicemailDelete => 'Smazat zprávu';

  @override
  String get voicemailDeletedDone => 'Zpráva byla smazána.';

  @override
  String get voicemailDeliveryAttach => 'E-mail s nahrávkou';

  @override
  String get voicemailDeliveryAttachDelete => 'E-mail s nahrávkou, potom ji smazat';

  @override
  String get voicemailDeliveryNone => 'Žádný e-mail';

  @override
  String get voicemailDeliveryNotify => 'E-mail s odkazem';

  @override
  String get voicemailEarpiece => 'Sluchátko';

  @override
  String get voicemailEmptyFiltered => 'Filtru neodpovídá žádná zpráva.';

  @override
  String get voicemailEmptyText => 'Zprávy pro tebe a schránky, které smíš poslouchat, se zobrazí tady.';

  @override
  String get voicemailEmptyTitle => 'Žádné zprávy';

  @override
  String get voicemailFilterAll => 'Vše';

  @override
  String get voicemailFilterHeard => 'Poslechnuté';

  @override
  String get voicemailFilterNew => 'Nové';

  @override
  String get voicemailForward => 'Přeposlat';

  @override
  String get voicemailForwardHint => 'Schránka dostane kopii; tato si zprávu ponechá.';

  @override
  String get voicemailForwardPick => 'Vyber schránku';

  @override
  String get voicemailForwardTitle => 'Přeposlat zprávu';

  @override
  String voicemailForwardedDone(String box) {
    return 'Kopie odešla do $box.';
  }

  @override
  String get voicemailGreetingBusy => 'Při hovoru';

  @override
  String get voicemailGreetingBusyHint => 'Hraje, když máš jiný hovor.';

  @override
  String get voicemailGreetingByPhone => 'Namluveno telefonem';

  @override
  String get voicemailGreetingDefault => 'Výchozí hlášení';

  @override
  String get voicemailGreetingDelete => 'Smazat pozdrav';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Smazat pozdrav $greeting? Znovu bude hrát výchozí hlášení.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Smazat tento pozdrav?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'Pozdrav $greeting byl smazán.';
  }

  @override
  String get voicemailGreetingName => 'Tvoje jméno';

  @override
  String get voicemailGreetingNameHint => 'Řekne se ve výchozím hlášení místo čísla.';

  @override
  String get voicemailGreetingRecordedState => 'Namluveno';

  @override
  String get voicemailGreetingTemporary => 'Dočasný';

  @override
  String get voicemailGreetingTemporaryHint => 'Hraje místo ostatních, dokud je zapnutý, třeba o dovolené.';

  @override
  String get voicemailGreetingUnavailable => 'Nedostupný';

  @override
  String get voicemailGreetingUnavailableHint => 'Hraje, když nikdo nezvedá nebo není online žádný telefon.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'Pozdrav $greeting byl uložen.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Nahráno';

  @override
  String get voicemailGreetingsFailed => 'Pozdravy se nepodařilo načíst.';

  @override
  String get voicemailGroupAdmin => 'Schránka';

  @override
  String get voicemailGroupMenu => 'Přístupové menu';

  @override
  String get voicemailGroupMenuDesc => 'Vytoč na telefonu *97 nebo zavolej zvenku a zadej schránku a její PIN.';

  @override
  String get voicemailGroupTemporary => 'Dočasný pozdrav';

  @override
  String get voicemailHeadphones => 'Sluchátka';

  @override
  String get voicemailLanguageDe => 'Němčina';

  @override
  String get voicemailLanguageDefault => 'Jako oddělení';

  @override
  String get voicemailLanguageEn => 'Angličtina';

  @override
  String get voicemailListFailed => 'Zprávy se nepodařilo načíst.';

  @override
  String get voicemailListen => 'Poslechnout';

  @override
  String get voicemailLoadFailed => 'Tvoje schránky se nepodařilo načíst.';

  @override
  String get voicemailLoadMore => 'Zobrazit další';

  @override
  String get voicemailLockedUntil => 'Zamčeno po chybných PIN až do';

  @override
  String get voicemailMailAddressInvalid => 'Zadej platnou e-mailovou adresu, nebo pole nech prázdné.';

  @override
  String get voicemailMarkHeard => 'Označit jako poslechnuté';

  @override
  String get voicemailMarkNew => 'Označit jako nové';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX potřebuje mikrofon k nahrání uvítání. Povol mikrofon pro NeoPBX v nastavení telefonu a zkus to znovu.';

  @override
  String voicemailNewCount(String count) {
    return '$count nové';
  }

  @override
  String get voicemailNoBox => 'Tvůj účet nemá pobočku, a proto nemá schránku.';

  @override
  String get voicemailNoForwardTargets => 'K přeposlání není dostupná žádná jiná schránka.';

  @override
  String get voicemailPause => 'Pozastavit';

  @override
  String get voicemailPinAgain => 'Stejný PIN ještě jednou';

  @override
  String get voicemailPinChange => 'Změnit PIN…';

  @override
  String get voicemailPinChoose => 'Zvolit PIN…';

  @override
  String get voicemailPinInvalid => 'Zadej 4 až 12 číslic.';

  @override
  String get voicemailPinMismatch => 'Oba PIN nejsou stejné.';

  @override
  String get voicemailPinNew => 'Nový PIN';

  @override
  String get voicemailPinRules =>
      'Jen číslice, aspoň čtyři. Opakované číslice, řady jako 1234 a číslo pobočky jsou odmítnuty.';

  @override
  String get voicemailPinSave => 'Uložit PIN';

  @override
  String get voicemailPinSaved => 'PIN byl uložen.';

  @override
  String get voicemailPinSetHelp => 'Schránka má PIN.';

  @override
  String get voicemailPinUnsetHelp => 'Bez PIN se schránka otevře jen z vlastních telefonů.';

  @override
  String get voicemailPlay => 'Přehrát';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Rychlost přehrávání: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Nahrát znovu';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'Nahrát $greeting';
  }

  @override
  String get voicemailRecording => 'Nahrávání';

  @override
  String get voicemailScrubPosition => 'Pozice ve zprávě';

  @override
  String get voicemailSelectMessage => 'Vyber zprávu pro poslech a čtení přepisu.';

  @override
  String get voicemailSetDelivery => 'E-mail o nových zprávách';

  @override
  String get voicemailSetDeliveryHelp => 'Jde na adresu níže, jinak na adresu účtu.';

  @override
  String get voicemailSetEnabled => 'Volající mohou zanechat zprávy';

  @override
  String get voicemailSetEnabledHelp => 'Vypnuto: nikdo se do schránky nedostane a kontrolka zpráv zůstane zhasnutá.';

  @override
  String get voicemailSetLanguage => 'Jazyk hlášení';

  @override
  String get voicemailSetLanguageHelp => 'Co slyší volající a přístupové menu.';

  @override
  String get voicemailSetLocked => 'Zámek';

  @override
  String get voicemailSetMailAddress => 'E-mailová adresa';

  @override
  String get voicemailSetMailAddressHelp => 'Prázdné: adresa tvého účtu.';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => 'Říct před zprávou, kdo volal';

  @override
  String get voicemailSetPlayReceivedAt => 'Říct, kdy zpráva přišla';

  @override
  String get voicemailSetSkipPin => 'Bez PIN z mých telefonů';

  @override
  String get voicemailSetSkipPinHelp => '*97 na některém z tvých zařízení otevře schránku hned.';

  @override
  String get voicemailSetTakeUnanswered => 'Přijímat nepřijaté hovory';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Když žádné pravidlo přesměrování nepřevezme hovor, který není přijat, je obsazeno nebo nenajde telefon, skončí tady.';

  @override
  String get voicemailSetTemporary => 'Přehrávat dočasný pozdrav';

  @override
  String get voicemailSetTemporaryHelp => 'Volající ho uslyší místo ostatních pozdravů.';

  @override
  String get voicemailSetTemporaryMissing => 'Nejdřív namluv nebo nahraj dočasný pozdrav.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'Nastavení schránky bylo mezitím změněno. Teď vidíš aktuální stav; proveď svou změnu znovu.';

  @override
  String get voicemailSettingsSaved => 'Nastavení schránky bylo uloženo.';

  @override
  String get voicemailStateHeard => 'Poslechnuto';

  @override
  String get voicemailStateNew => 'Nové';

  @override
  String get voicemailTabGreetings => 'Pozdravy';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Hlasová schránka, $count nové';
  }

  @override
  String get voicemailTabSettings => 'Nastavení';

  @override
  String get voicemailUnknownCaller => 'Neznámý volající';

  @override
  String get voicemailUnlock => 'Ukončit zámek';

  @override
  String get voicemailUnlocked => 'Zámek byl ukončen.';

  @override
  String get yesterday => 'Včera';
}
