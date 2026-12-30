// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Swedish (`sv`).
class AppLocalizationsSv extends AppLocalizations {
  AppLocalizationsSv([String locale = 'sv']) : super(locale);

  @override
  String get addAddress => 'Adress';

  @override
  String get addChecking => 'Kontrollerar adressen';

  @override
  String get addErrorAppTooOld => 'Appen är för gammal för telefonsystemet. Uppdatera appen och försök igen.';

  @override
  String get addErrorCertificate => 'Certifikatet för den här adressen är inte giltigt, så appen ansluter inte.';

  @override
  String get addErrorEmpty => 'Skriv adressen först.';

  @override
  String get addErrorHttp => 'Appen ansluter bara via https.';

  @override
  String get addErrorInvalid => 'Det här är ingen adress. Skriv den som pbx.example.com.';

  @override
  String get addErrorNetwork => 'Adressen går inte att nå. Kontrollera den och anslutningen.';

  @override
  String get addErrorNotNeopbx => 'Ingen NeoPBX svarar på den här adressen.';

  @override
  String get addErrorServerTooOld =>
      'Telefonsystemet är för gammalt för appen. Be din administratör att uppdatera det.';

  @override
  String get addText => 'Skriv adressen till ditt telefonsystem. Din administratör kan säga vad den är.';

  @override
  String get answer => 'Svara';

  @override
  String get askFirst => 'Fråga först';

  @override
  String get audio => 'Ljud';

  @override
  String get backToCall => 'Tillbaka till samtalet';

  @override
  String get barSettings => 'Inställningar';

  @override
  String barSystem(String name) {
    return 'Telefonsystem: $name. Byt';
  }

  @override
  String get call => 'Ring';

  @override
  String get callActionNotSent => 'Det gick inte igenom. Servern kan inte nås.';

  @override
  String callAddBusy(String name) {
    return '$name är upptagen';
  }

  @override
  String callAddDeclined(String name) {
    return '$name avböjde';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name svarade inte';
  }

  @override
  String get callAddNow => 'Lägg till i samtalet';

  @override
  String get callAddPerson => 'Lägg till person';

  @override
  String callAddRinging(String name) {
    return 'Ringer hos $name…';
  }

  @override
  String get callAddTitle => 'Lägg till en person i samtalet';

  @override
  String callAddUnavailable(String name) {
    return '$name gick inte att nå';
  }

  @override
  String callAnd(String first, String second) {
    return '$first och $second';
  }

  @override
  String get callControls => 'Samtalsknappar';

  @override
  String callDoorCamera(String name) {
    return 'Kamera för $name';
  }

  @override
  String get callDoorNotOpened => 'Dörren kunde inte öppnas. Försök igen.';

  @override
  String get callDoorOpen => 'Öppna dörren';

  @override
  String get callDoorOpened => 'Dörren öppnad';

  @override
  String callElsewhereOnDevice(String device) {
    return 'I ett samtal på din $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'Samtalet kunde inte tas över. Det stannar på $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Ta det här';

  @override
  String get callElsewhereTaking => 'Tar över samtalet…';

  @override
  String get callEmergencyMayNotBeOut =>
      'Nödsamtalet kanske inte gick ut. Använd en annan telefon om du kan. Försöker fortfarande.';

  @override
  String get callEmergencyNotPlaced => 'Nödsamtalet gick inte ut. Använd en annan telefon.';

  @override
  String get callEmergencyOpen => 'Öppna telefonappen';

  @override
  String get callEmergencyText => 'Nödnummer rings alltid via telefonens egen uppringare, aldrig via NeoPBX.';

  @override
  String get callEmergencyThroughPbx => 'Den här enheten har ingen telefonapp, så nödsamtalet går via NeoPBX.';

  @override
  String get callEmergencyTitle => 'Nödsamtal';

  @override
  String get callEmergencyUsePhone => 'Nödsamtalet har inte gått ut än. Använd en annan telefon om du kan.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Väntar på anslutningen, $seconds s kvar';
  }

  @override
  String get callEndAnsweredElsewhere => 'Besvarat på en annan enhet.';

  @override
  String get callEndBusy => 'Linjen var upptagen.';

  @override
  String get callEndDeclined => 'Samtalet avvisades.';

  @override
  String get callEndFailed => 'Samtalet misslyckades.';

  @override
  String get callEndLocal => 'Du avslutade samtalet.';

  @override
  String get callEndMicrophone => 'Samtalet behöver en mikrofon.';

  @override
  String get callEndMoved => 'Flyttat till en annan enhet';

  @override
  String get callEndNetwork => 'Anslutningen bröts.';

  @override
  String get callEndNoAnswer => 'Ingen svarade.';

  @override
  String get callEndNotFound => 'Det här numret finns inte.';

  @override
  String get callEndRemote => 'Andra parten lade på.';

  @override
  String get callEndTransferred => 'Samtalet kopplades vidare.';

  @override
  String get callEndUnavailable => 'Ingen kunde nås.';

  @override
  String get callErrorDeviceLimit =>
      'Du använder redan så många enheter som du får. Ta bort en under Dina enheter i inställningarna.';

  @override
  String get callErrorNetwork => 'Servern kan inte nås.';

  @override
  String get callErrorNoExtension => 'Ditt konto har inget anknytningsnummer än. Be en administratör om ett.';

  @override
  String get callErrorRegistrationRefused => 'Telefonväxeln nekade inloggningen.';

  @override
  String get callErrorSignedOut => 'Du har loggats ut. Logga in igen för att ta emot samtal.';

  @override
  String callFaxIn(String box) {
    return 'Inkommande fax, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Utgående fax, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Sida $page';
  }

  @override
  String get callFaxTaken => 'Faxet går till din faxlåda.';

  @override
  String get callFindColleague => 'Hitta en kollega';

  @override
  String get callHandOver => 'Lämna över';

  @override
  String callHandOverTo(String name, String target) {
    return 'Lämna över $name till $target';
  }

  @override
  String get callHangUp => 'Lägg på';

  @override
  String get callHangupDropped =>
      'Lagt på här, men avslutet nådde inte servern: den andra parten kan fortfarande vara ansluten.';

  @override
  String get callHangupNotSent =>
      'Lagt på här, men den andra parten kan fortfarande vara ansluten. Avslutet skickas så snart servern är tillbaka.';

  @override
  String get callHangupSent => 'Avslutet nådde servern.';

  @override
  String get callHereNow => 'Det här samtalet är här nu';

  @override
  String get callHoldAnswer => 'Parkera och svara';

  @override
  String callIncomingFrom(String name) {
    return 'Inkommande samtal från $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Inkommande på $line';
  }

  @override
  String get callJoin => 'Slå ihop';

  @override
  String get callKeyOffOnHold => 'Fungerar när du återupptar samtalet';

  @override
  String get callKeyOffReconnecting => 'Fungerar igen när samtalet är tillbaka';

  @override
  String get callKeyOffTwoCalls => 'Fungerar med ett samtal: koppla ihop eller avsluta det andra först';

  @override
  String get callKeyOffUntilAnswered => 'Fungerar när samtalet har besvarats';

  @override
  String get callKeyUnconfirmed => 'Din knapptryckning kanske inte nådde fram.';

  @override
  String callMicChanged(String name) {
    return 'Mikrofonen bytt till $name';
  }

  @override
  String get callMicChangedUnnamed => 'Mikrofonen bytt till datorns standard';

  @override
  String get callMicMissing => 'Din mikrofon är av: den andra parten hör dig inte.';

  @override
  String get callMicOpen => 'Öppna telefonens inställningar';

  @override
  String get callMicText =>
      'NeoPBX behöver mikrofonen för att ringa och ta emot samtal. Slå på Mikrofon för NeoPBX i telefonens inställningar och kom sedan tillbaka.';

  @override
  String get callMicTitle => 'Tillåt mikrofonen';

  @override
  String get callMicTurnOn => 'Slå på mikrofonen';

  @override
  String get callMove => 'Flytta det här samtalet';

  @override
  String get callMoveBack => 'Flytta tillbaka till den här telefonen';

  @override
  String get callMoveCall => 'Flytta samtalet';

  @override
  String callMoveDone(String device) {
    return 'Samtalet flyttade till $device.';
  }

  @override
  String get callMoveFailed => 'Samtalet kunde inte flytta. Det stannar här.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device är upptagen. Samtalet stannar här.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device avvisade. Samtalet stannar här.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device svarade inte. Samtalet stannar här.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Ingen tryckte 1 på $device. Samtalet stannar här.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device går inte att nå. Samtalet stannar här.';
  }

  @override
  String get callMoveMobile => 'Min mobil';

  @override
  String get callMoveNone => 'Ingen av dina andra enheter är ansluten.';

  @override
  String callMoveRinging(String device) {
    return 'Ringer på $device…';
  }

  @override
  String get callNoise => 'Brusreducering';

  @override
  String callNowOn(String device) {
    return 'Nu på $device';
  }

  @override
  String callOnHold(String time) {
    return 'Parkerat $time';
  }

  @override
  String get callPermAllow => 'Tillåt';

  @override
  String get callPermBluetoothReason => 'NeoPBX behöver Bluetooth-åtkomst för att skicka samtal till ditt headset.';

  @override
  String get callPermMicReason => 'NeoPBX behöver mikrofonen så att den andra personen hör dig.';

  @override
  String get callPermNotificationsReason =>
      'NeoPBX behöver aviseringar för att visa inkommande samtal när skärmen är låst.';

  @override
  String get callQualityFair => 'Godtagbar anslutning';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Dålig anslutning';

  @override
  String get callQualityReasonJitter => 'ojämn fördröjning (jitter)';

  @override
  String get callQualityReasonLatency => 'lång fördröjning';

  @override
  String get callQualityReasonNoAudio => 'inget ljud kommer fram';

  @override
  String get callQualityReasonPacketLoss => 'hög paketförlust';

  @override
  String callReconnecting(String seconds) {
    return 'Återansluter, $seconds s';
  }

  @override
  String get callReply => 'Svara med ett meddelande';

  @override
  String get callReplyBusy => 'Jag sitter i ett annat samtal. Lämna gärna ett meddelande.';

  @override
  String get callReplyChat => 'Kan du skicka ett chattmeddelande till mig?';

  @override
  String get callReplyLater => 'Jag ringer tillbaka om några minuter.';

  @override
  String get callReplyOwn => 'Eller skriv ett eget';

  @override
  String get callReplySend => 'Skicka och avvisa';

  @override
  String callReplyTitle(String name) {
    return 'Svara $name';
  }

  @override
  String get callResume => 'Återuppta';

  @override
  String get callRouteCar => 'Billjud';

  @override
  String get callRouteWired => 'Trådbundet headset';

  @override
  String get callSecondCall => 'Andra samtalet';

  @override
  String get callSendNow => 'Koppla vidare nu';

  @override
  String get callSendVoicemail => 'Skicka till röstbrevlådan';

  @override
  String get callStateConnecting => 'Ansluter';

  @override
  String get callStateDialing => 'Ringer upp';

  @override
  String get callStateRemoteHeld => 'Parkerat av andra parten';

  @override
  String get callStateRingingOut => 'Ringer';

  @override
  String get callSwap => 'Växla';

  @override
  String get callSystemInCall => 'I samtal';

  @override
  String get callSystemIncoming => 'Inkommande samtal';

  @override
  String get callSystemIncomingVideo => 'Inkommande videosamtal';

  @override
  String get callSystemMuted => 'Ljud av';

  @override
  String get callSystemOnHold => 'Parkerat';

  @override
  String get callSystemOnHoldMuted => 'Parkerat, ljud av';

  @override
  String get callTakeFax => 'Ta emot som fax';

  @override
  String get callTonesSent => 'Skickade toner';

  @override
  String get callTransfer => 'Koppla vidare';

  @override
  String callTransferDone(String name, String target) {
    return '$name är nu hos $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'Kopplar $name till $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Koppla vidare $name';
  }

  @override
  String get callVideo => 'Video';

  @override
  String get callWeak => 'Svag anslutning';

  @override
  String get callWeakDelay => 'Svag anslutning: din röst kommer fram sent';

  @override
  String get callWeakNote => 'Svag anslutning: ditt nätverk tappar ljud';

  @override
  String callWith(String name) {
    return 'Samtal med $name';
  }

  @override
  String get cancel => 'Avbryt';

  @override
  String get carAddPerson => 'Lägg till någon';

  @override
  String get carAddTo => 'Lägg till i samtalet';

  @override
  String get carAnswer => 'Svara';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Ledig';

  @override
  String get carAway => 'Borta';

  @override
  String get carCall => 'Ring';

  @override
  String get carCallBack => 'Ring upp';

  @override
  String carCalledLine(String line) {
    return 'Ringde $line';
  }

  @override
  String get carCalling => 'Ringer upp';

  @override
  String get carContacts => 'Kontakter';

  @override
  String get carDecline => 'Avvisa';

  @override
  String get carDelete => 'Radera';

  @override
  String get carDiscordChannels => 'Discord-kanaler';

  @override
  String get carDoNotDisturb => 'Stör ej';

  @override
  String get carEmptyRoom => 'Ingen i rummet';

  @override
  String get carFavourites => 'Favoriter';

  @override
  String get carHangUp => 'Lägg på';

  @override
  String carHeldCall(String name) {
    return '$name, parkerat';
  }

  @override
  String get carHold => 'Parkera';

  @override
  String get carInUse => 'Används';

  @override
  String get carIncoming => 'Inkommande';

  @override
  String get carIncomingCall => 'Inkommande samtal';

  @override
  String get carLockedText => 'Lås upp NeoPBX när du har parkerat.';

  @override
  String get carLockedTitle => 'NeoPBX är låst';

  @override
  String get carLoggedIn => 'Inloggad';

  @override
  String get carLoggedOut => 'Utloggad';

  @override
  String get carMarkHeard => 'Markera som lyssnat';

  @override
  String get carMarkNew => 'Markera som nytt';

  @override
  String get carMeetingLocked => 'Låst';

  @override
  String get carMeetings => 'Möten och rum';

  @override
  String get carMicrophoneText =>
      'NeoPBX får inte använda mikrofonen. Tillåt det i inställningarna när du har parkerat.';

  @override
  String get carMissed => 'Missade';

  @override
  String get carMore => 'Mer';

  @override
  String get carMute => 'Stäng av ljudet';

  @override
  String get carMuted => 'Ljud av';

  @override
  String get carNeedsPin => 'Kräver en pinkod';

  @override
  String get carNewMessage => 'Nytt';

  @override
  String get carNoCalls => 'Inga samtal än';

  @override
  String get carNoColleagues => 'Inga kollegor';

  @override
  String get carNoContacts => 'Inga kontakter';

  @override
  String get carNoFavourites => 'Inga favoriter än';

  @override
  String get carNoMeetings => 'Inga möten i dag';

  @override
  String get carNoNumber => 'Inget nummer';

  @override
  String get carNoPhoneOnline => 'Ingen telefon online';

  @override
  String get carNoQueues => 'Du är inte med i någon kö';

  @override
  String get carNoVoicemail => 'Inga röstmeddelanden';

  @override
  String get carNotByPhone => 'Inte via telefon';

  @override
  String get carOffline => 'Offline';

  @override
  String get carOfflineText => 'Inget nätverk. NeoPBX ansluter igen av sig själv.';

  @override
  String get carOnCall => 'I samtal';

  @override
  String get carOnHold => 'Parkerat';

  @override
  String get carOtherCalls => 'Andra samtal';

  @override
  String get carOutgoing => 'Utgående';

  @override
  String carPeopleInRoom(String count) {
    return '$count i rummet';
  }

  @override
  String get carPhoneSystem => 'Telefonväxel';

  @override
  String get carPlay => 'Spela upp';

  @override
  String get carQueues => 'Köer';

  @override
  String get carRecent => 'Senaste';

  @override
  String get carReconnecting => 'Återansluter';

  @override
  String get carResume => 'Återuppta';

  @override
  String get carRinging => 'Ringer';

  @override
  String get carRooms => 'Konferensrum';

  @override
  String get carRunningNow => 'Pågår nu';

  @override
  String get carSignedOutText => 'Logga in i NeoPBX när du har parkerat.';

  @override
  String get carSignedOutTitle => 'Inte inloggad';

  @override
  String carStartsAt(String time) {
    return 'Börjar $time';
  }

  @override
  String get carStatus => 'Status';

  @override
  String get carStop => 'Stoppa';

  @override
  String get carSwap => 'Växla';

  @override
  String get carTalking => 'I samtal';

  @override
  String get carTeam => 'Team';

  @override
  String get carToday => 'I dag';

  @override
  String get carTransfer => 'Koppla vidare';

  @override
  String get carTransferTo => 'Koppla vidare till';

  @override
  String get carUnmute => 'Slå på ljudet';

  @override
  String get carUnreachableText => 'Telefonväxeln svarar inte. NeoPBX försöker igen av sig själv.';

  @override
  String get carVoicemail => 'Röstbrevlåda';

  @override
  String carWaiting(String count) {
    return '$count väntar';
  }

  @override
  String get carYourRoom => 'Ditt rum';

  @override
  String get chatActionFailed => 'Det gick inte. Försök igen.';

  @override
  String get chatAddMember => 'Lägg till';

  @override
  String get chatAddPeople => 'Lägg till personer';

  @override
  String get chatAttach => 'Bifoga filer';

  @override
  String get chatAttachedFiles => 'Bifogade filer';

  @override
  String get chatBackToList => 'Tillbaka till konversationerna';

  @override
  String get chatCameraOff =>
      'Kameran är avstängd för NeoPBX. Slå på Kamera för NeoPBX i telefonens inställningar och försök igen.';

  @override
  String get chatCameraUnavailable => 'Ingen kamera finns tillgänglig på den här enheten.';

  @override
  String get chatCancelEdit => 'Avbryt redigering';

  @override
  String get chatCancelReply => 'Avbryt svar';

  @override
  String get chatChooseFile => 'Välj en fil';

  @override
  String get chatChooseMembers => 'Välj medlemmarna';

  @override
  String get chatChoosePerson => 'Välj en person';

  @override
  String get chatChoosePhoto => 'Välj ett foto';

  @override
  String get chatClose => 'Markera som klar';

  @override
  String get chatCloseText =>
      'Den försvinner från de öppna listorna. Ett nytt meddelande från personen startar en ny konversation.';

  @override
  String chatCloseTitle(String title) {
    return 'Markera $title som klar?';
  }

  @override
  String get chatClosedDone => 'Konversationen markerades som klar.';

  @override
  String get chatClosedNotice => 'Den här konversationen är klar. Öppna den igen för att svara.';

  @override
  String get chatContactOptedOut => 'Vill inte ha meddelanden (STOP)';

  @override
  String get chatConversationActions => 'Konversationsåtgärder';

  @override
  String get chatConversations => 'Konversationer';

  @override
  String get chatCopied => 'Kopierade till urklipp';

  @override
  String get chatCopy => 'Kopiera';

  @override
  String get chatDayToday => 'Idag';

  @override
  String get chatDayYesterday => 'Igår';

  @override
  String get chatDecline => 'Avböj';

  @override
  String get chatDelete => 'Ta bort';

  @override
  String get chatDeleteMessage => 'Ta bort meddelande';

  @override
  String get chatDeleteMessageText =>
      'Alla i konversationen ser att ett meddelande togs bort. Texten och filerna är borta.';

  @override
  String get chatDeleteMessageTitle => 'Ta bort det här meddelandet?';

  @override
  String get chatDeleteText => 'Alla meddelanden och filer i konversationen tas bort för alla.';

  @override
  String chatDeleteTitle(String title) {
    return 'Ta bort $title?';
  }

  @override
  String get chatDeliveryDelivered => 'Levererat';

  @override
  String get chatDeliveryFailed => 'Inte levererat';

  @override
  String get chatDeliveryQueued => 'Väntar på att skickas';

  @override
  String get chatDeliverySent => 'Skickat';

  @override
  String get chatDepartment => 'Avdelning';

  @override
  String get chatDepartmentConversation => 'Alla på avdelningen';

  @override
  String chatDraftPrefix(String text) {
    return 'Utkast: $text';
  }

  @override
  String get chatEdit => 'Redigera';

  @override
  String get chatEdited => 'ändrat';

  @override
  String get chatEditing => 'Redigerar ditt meddelande';

  @override
  String get chatEmptyText => 'Chattar med dina kollegor och meddelanden utifrån visas här.';

  @override
  String get chatEmptyTitle => 'Inga konversationer än';

  @override
  String get chatExtension => 'Anknytning';

  @override
  String get chatFileOpenFailed => 'Filen kunde inte öppnas.';

  @override
  String chatFileTooLarge(String max) {
    return 'Filen är större än $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Den här filtypen är inte tillåten.';

  @override
  String chatFilesCount(String count) {
    return 'Filer: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Högst $max filer per meddelande.';
  }

  @override
  String get chatForbidden => 'Du har inte behörighet till detta.';

  @override
  String get chatGroupTitle => 'Gruppens namn';

  @override
  String get chatLeave => 'Lämna';

  @override
  String get chatLeaveText => 'Du ser inte längre gruppen och dess meddelanden.';

  @override
  String chatLeaveTitle(String title) {
    return 'Lämna $title?';
  }

  @override
  String get chatLinkOpenFailed => 'Länken kunde inte öppnas.';

  @override
  String get chatLoadFailed => 'Chatten kunde inte läsas in.';

  @override
  String get chatLoadOlder => 'Läs in äldre meddelanden';

  @override
  String get chatLoadingConversations => 'Läser in konversationer.';

  @override
  String get chatLoadingMembers => 'Läser in medlemmar.';

  @override
  String get chatLoadingMessages => 'Läser in meddelanden.';

  @override
  String get chatLoadingPeople => 'Läser in personer.';

  @override
  String chatLost(String title) {
    return 'Du ser inte längre konversationen $title.';
  }

  @override
  String get chatMakeAdmin => 'Gör till administratör';

  @override
  String get chatMakeMember => 'Gör till medlem';

  @override
  String get chatMakeOwner => 'Överlåt gruppen';

  @override
  String chatMemberActions(String name) {
    return 'Åtgärder för $name';
  }

  @override
  String get chatMembers => 'Medlemmar';

  @override
  String chatMembersCount(String count) {
    return 'Medlemmar: $count';
  }

  @override
  String get chatMembersFailed => 'Medlemmarna kunde inte läsas in.';

  @override
  String chatMembersTitle(String title) {
    return 'Medlemmar i $title';
  }

  @override
  String get chatMessageActions => 'Meddelandeåtgärder';

  @override
  String get chatMessageDeleted => 'Det här meddelandet togs bort.';

  @override
  String chatMessageTo(String title) {
    return 'Meddelande till $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Meddelanden med $title';
  }

  @override
  String get chatMessagesMatching => 'Meddelanden';

  @override
  String get chatMute => 'Stäng av ljud';

  @override
  String get chatMuted => 'Ljud av. Du hör bara av den när ett meddelande nämner dig.';

  @override
  String get chatNew => 'Ny konversation';

  @override
  String get chatNewDirect => 'En person';

  @override
  String get chatNewGroup => 'En grupp';

  @override
  String get chatNewKind => 'Konversation med';

  @override
  String get chatNewMessage => 'Nytt meddelande';

  @override
  String chatNewMessageFrom(String name) {
    return 'Nytt meddelande från $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Ny konversation';

  @override
  String get chatNoConversation => 'Ingen konversation öppen';

  @override
  String get chatNoConversationsFiltered => 'Ingen konversation matchar.';

  @override
  String get chatNoMembers => 'Inga medlemmar.';

  @override
  String get chatNoMessages => 'Inga meddelanden ännu. Skriv det första.';

  @override
  String get chatNoPeople => 'Det finns ingen du kan chatta med ännu.';

  @override
  String get chatNoPeopleFound => 'Ingen matchar.';

  @override
  String get chatNoPermission => 'Du har inte behörighet att göra detta. Fråga en administratör.';

  @override
  String get chatNoSmsNumbers => 'Inget av dina nummer tar emot SMS ännu.';

  @override
  String get chatNotificationChannel => 'Chattmeddelanden';

  @override
  String get chatNotificationMarkRead => 'Markera som läst';

  @override
  String get chatNotificationReply => 'Svara';

  @override
  String get chatNotificationReplyHint => 'Skriv ett svar';

  @override
  String get chatNumbersFailed => 'SMS-numren kunde inte läsas in.';

  @override
  String chatOfferedTo(String name) {
    return 'erbjuden $name';
  }

  @override
  String get chatOfferedToYou => 'erbjuden dig';

  @override
  String get chatOffline => 'Offline';

  @override
  String get chatOfflineQueued => 'Väntar på anslutning';

  @override
  String get chatOnline => 'Online';

  @override
  String get chatOpen => 'Öppna';

  @override
  String get chatOpenFile => 'Öppna fil';

  @override
  String get chatPeopleFailed => 'Personerna kunde inte läsas in.';

  @override
  String chatPersonInfo(String name) {
    return 'Uppgifter för $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Platsdata kunde inte tas bort från det här fotot. Spara det som JPEG eller PNG, eller använd $chooseFile.';
  }

  @override
  String get chatPick => 'Välj en konversation i listan.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Snabbsvar';

  @override
  String get chatReadOnlyNotice => 'Ta konversationen för att svara.';

  @override
  String chatRemoveFile(String name) {
    return 'Ta bort $name';
  }

  @override
  String get chatRemoveMember => 'Ta bort';

  @override
  String get chatRemoveMemberText => 'De ser inte längre gruppen och dess meddelanden.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'Ta bort $name?';
  }

  @override
  String get chatRename => 'Byt namn';

  @override
  String get chatRenameTitle => 'Byt namn på gruppen';

  @override
  String get chatReopen => 'Öppna igen';

  @override
  String get chatReply => 'Svara';

  @override
  String chatReplyingTo(String name) {
    return 'Svarar $name';
  }

  @override
  String get chatRetry => 'Försök igen';

  @override
  String get chatRoleAdmin => 'Administratör';

  @override
  String get chatRoleMember => 'Medlem';

  @override
  String get chatRoleOwner => 'Ägare';

  @override
  String get chatSaveEdit => 'Spara';

  @override
  String get chatSaveFile => 'Spara fil';

  @override
  String get chatSearchConversations => 'Sök konversationer';

  @override
  String get chatSearchPeople => 'Sök personer';

  @override
  String get chatSeen => 'Sett';

  @override
  String get chatSend => 'Skicka';

  @override
  String get chatSendFailed => 'Meddelandet kunde inte skickas.';

  @override
  String get chatSending => 'Skickar';

  @override
  String get chatShowAll => 'Alla';

  @override
  String get chatShowClosed => 'Avslutade';

  @override
  String get chatShowExternal => 'Kunder';

  @override
  String get chatShowLabel => 'Visa';

  @override
  String get chatShowMine => 'Mina';

  @override
  String get chatShowTeam => 'Team';

  @override
  String get chatShowWaiting => 'Väntar';

  @override
  String get chatSignedOut => 'Logga in igen för att läsa och skicka meddelanden.';

  @override
  String get chatSmsFirstMessage => 'Första meddelandet';

  @override
  String get chatSmsFrom => 'Skicka från';

  @override
  String get chatSmsTo => 'Till nummer';

  @override
  String get chatSmsToHint => 'Som du slår det, till exempel 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS till $number';
  }

  @override
  String get chatSomeone => 'Någon';

  @override
  String get chatStart => 'Starta';

  @override
  String get chatStartFailed => 'Konversationen kunde inte startas.';

  @override
  String get chatStateActive => 'Övertagen';

  @override
  String get chatStateClosed => 'Avslutad';

  @override
  String get chatStateWaiting => 'Väntar';

  @override
  String chatSystemClosed(String name) {
    return '$name markerade konversationen som klar.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Stängd efter $days dagar utan meddelande.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name vill ha meddelanden igen.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name bad om att inte få fler meddelanden.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name startade gruppen $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name bytte namn på gruppen till $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name lade till $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name lämnade gruppen.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name tog bort $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name gjorde $member till administratör.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name gjorde $member till medlem.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name överlät gruppen till $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name öppnade konversationen igen.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name tog konversationen.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name skickade tillbaka konversationen till $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name lämnade över konversationen till $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'En handläggare avslutade besökarens chatt.';

  @override
  String get chatSystemVisitorLeft => 'Besökaren lämnade chatten.';

  @override
  String get chatSystemVisitorMissed => 'Ingen svarade i tid. Besökaren ombads lämna ett meddelande.';

  @override
  String get chatSystemVisitorOfflineMessage => 'Besökaren lämnade ett meddelande när ingen var tillgänglig.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Ta över';

  @override
  String get chatTakePhoto => 'Ta ett foto';

  @override
  String chatTakenBy(String name) {
    return 'hos $name';
  }

  @override
  String get chatTeamArchived => 'Arkiverad till ett säkerhetskopieringsmål';

  @override
  String chatTooLong(String max) {
    return 'Meddelandet är längre än $max tecken.';
  }

  @override
  String get chatTranscriptHint => 'Lämna tomt för att inte skicka något mejl.';

  @override
  String get chatTranscriptTo => 'Mejla konversationsloggen till';

  @override
  String get chatTransfer => 'Lämna över';

  @override
  String chatTransferBack(String name) {
    return 'Tillbaka till $name, där den första som svarar tar den';
  }

  @override
  String get chatTransferFailed => 'Konversationen kunde inte lämnas över.';

  @override
  String chatTransferTitle(String title) {
    return 'Lämna över $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'Personer som skriver: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name skriver.';
  }

  @override
  String get chatUnmute => 'Slå på ljud';

  @override
  String get chatUploadFailed => 'Filen kunde inte laddas upp.';

  @override
  String chatUploading(String percent) {
    return 'Laddar upp, $percent %';
  }

  @override
  String get chatWriteMessage => 'Skriv ett meddelande';

  @override
  String get chatYou => 'Du';

  @override
  String chatYouNamed(String name) {
    return '$name (du)';
  }

  @override
  String get close => 'Stäng';

  @override
  String get commonBack => 'Tillbaka';

  @override
  String get commonContinue => 'Fortsätt';

  @override
  String get commonCopied => 'Kopierade till urklipp';

  @override
  String get commonDone => 'Klar';

  @override
  String get commonLoading => 'Laddar...';

  @override
  String get commonNobodyMatches => 'Ingen matchar.';

  @override
  String get commonNone => 'Ingen';

  @override
  String get commonOff => 'Av';

  @override
  String get commonOn => 'På';

  @override
  String get commonReadOnlyPage => 'Du kan visa den här sidan men inte ändra den.';

  @override
  String get commonRefresh => 'Uppdatera';

  @override
  String get commonRetry => 'Försök igen';

  @override
  String get commonToday => 'I dag';

  @override
  String get commonYesterday => 'I går';

  @override
  String get contactKindFax => 'Fax';

  @override
  String get contactKindHome => 'Hem';

  @override
  String get contactKindMobile => 'Mobil';

  @override
  String get contactKindOther => 'Annat';

  @override
  String get contactKindWork => 'Arbete';

  @override
  String get contactsCompany => 'Företag';

  @override
  String get contactsEmail => 'E-post';

  @override
  String get contactsEmptyText => 'Kontakter från telefonsystemets telefonbok visas här.';

  @override
  String get contactsEmptyTitle => 'Inga kontakter ännu';

  @override
  String get contactsLoadFailed => 'Telefonboken kunde inte läsas in.';

  @override
  String contactsMoreThanShown(String count) {
    return 'De första $count visas. Sök för att hitta de andra.';
  }

  @override
  String get contactsNoMatch => 'Inget matchar sökningen.';

  @override
  String get contactsNotFound => 'Kontakten hittades inte';

  @override
  String get contactsOnPhone => 'På den här telefonen';

  @override
  String get contactsPermissionAllow => 'Tillåt kontakter';

  @override
  String get contactsPermissionDeniedText =>
      'Åtkomst till kontakter är avstängd i telefonens inställningar. Kontakter stannar på den här enheten och laddas aldrig upp.';

  @override
  String get contactsPermissionText =>
      'NeoPBX läser bara telefonens kontakter på den här enheten och laddar aldrig upp dem.';

  @override
  String get contactsPermissionTitle => 'Kontakter på den här telefonen';

  @override
  String get contactsPersonal => 'Personlig';

  @override
  String get contactsPhoneEmptyText => 'Kontakter med ett telefonnummer i telefonens adressbok visas här.';

  @override
  String get contactsPhoneEmptyTitle => 'Inga kontakter på den här telefonen';

  @override
  String get contactsPhonebook => 'Telefonbok';

  @override
  String get contactsSearch => 'Sök kontakter';

  @override
  String get contactsSourceCompany => 'Företagstelefonbok';

  @override
  String get contactsSourcePersonal => 'Personlig telefonbok';

  @override
  String get dayFriday => 'Fredag';

  @override
  String get dayMonday => 'Måndag';

  @override
  String get daySaturday => 'Lördag';

  @override
  String get daySunday => 'Söndag';

  @override
  String get dayThursday => 'Torsdag';

  @override
  String get dayTuesday => 'Tisdag';

  @override
  String get dayWednesday => 'Onsdag';

  @override
  String get decline => 'Avvisa';

  @override
  String get deleteLabel => 'Ta bort';

  @override
  String get desktopAppLockHint =>
      'Låser öppnandet av appen med Windows Hello, Touch ID eller datorns lösenord. Inkommande samtal och notiser visas ändå.';

  @override
  String get desktopAppLockUnavailable => 'Konfigurera Windows Hello eller Touch ID på den här datorn först.';

  @override
  String get desktopCallPageAnswered => 'När jag svarar';

  @override
  String desktopCallPageHint(String number) {
    return 'En webbadress med $number där uppringarens nummer ska stå, till exempel en sökning i ditt kundsystem. Lämna tomt för att inte öppna något.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Skriv en webbadress som börjar med https:// och innehåller $number en gång.';
  }

  @override
  String get desktopCallPageRinging => 'När det ringer';

  @override
  String get desktopCallPageTitle => 'Sida för inkommande samtal';

  @override
  String get desktopClearSearch => 'Rensa sökning';

  @override
  String get desktopCloseToTray => 'Fortsätt köra efter stängning';

  @override
  String get desktopDock => 'Docka';

  @override
  String get desktopDockMainScreen => 'Huvudskärm';

  @override
  String desktopDockScreen(String number) {
    return 'Skärm $number';
  }

  @override
  String get desktopDockToEdge => 'Docka vid skärmkanten';

  @override
  String get desktopDockWhere => 'Var ska NeoPBX dockas?';

  @override
  String get desktopDockWhereText =>
      'Andra skärmar börjar på båda sidor av den här skärmen. Välj en skärm och en kant.';

  @override
  String get desktopEnrolAccountNote =>
      'Se till att du litar på det här telefonsystemet innan du fortsätter. Den här datorn loggas in på kontot som skapade koden.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Den här datorn har redan $account på det här telefonsystemet. Om du fortsätter ersätts den inloggningen.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Utskrifter väntar i utskriftskön tills du öppnar NeoPBX.';

  @override
  String get desktopFaxBackgroundSwitch => 'Öppna NeoPBX när något skrivs ut';

  @override
  String get desktopFaxNotSaved => 'Det gick inte att spara skrivarinställningarna. Ställ in skrivaren igen.';

  @override
  String get desktopFaxPopupAdd => 'Lägg till sidor';

  @override
  String get desktopFaxPopupAnother => 'En till utskrift har kommit';

  @override
  String get desktopFaxPopupCancelled => 'Utskriften avbröts.';

  @override
  String get desktopFaxPopupMore => 'Fler alternativ';

  @override
  String get desktopFaxPopupNotAllowed => 'Det här kontot får inte skicka fax. Inget skickades.';

  @override
  String get desktopFaxPopupPrintout => 'Utskrift';

  @override
  String get desktopFaxPopupReceiving => 'Tar emot utskriften';

  @override
  String get desktopFaxPopupWaitingServer => 'Väntar på telefonsystemet.';

  @override
  String get desktopFaxPreviewReadyOff => 'Utskrifter visas ungefär en sekund senare.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Håll faxförhandsvisningen redo';

  @override
  String get desktopFaxPrintoutsLostOne => '1 utskrift gick förlorad när NeoPBX stängdes. Skriv ut den igen.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return '$count utskrifter gick förlorade när NeoPBX stängdes. Skriv ut dem igen.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 utskrift väntar';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count utskrifter väntar';
  }

  @override
  String get desktopFaxQuitBack => 'Gå tillbaka';

  @override
  String get desktopFaxQuitDiscard => 'Avsluta och släng';

  @override
  String get desktopFaxQuitUnknown =>
      'Det kan finnas utskrifter i kö. Gå tillbaka och kontrollera skrivaren eller avsluta och kasta utskrifterna.';

  @override
  String get desktopFaxQuitWaitingOne => '1 utskrift väntar och slängs.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count utskrifter väntar och slängs.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'En utskrift från ett annat konto togs bort. NeoPBX Fax tar bara emot utskrifter från ditt konto.';

  @override
  String get desktopFaxRefusedFull =>
      'Utskriften togs inte emot: För många sidor väntar. Skicka eller avbryt dem först.';

  @override
  String get desktopFaxRemove => 'Ta bort skrivaren';

  @override
  String get desktopFaxSettingsTitle => 'Faxskrivare';

  @override
  String get desktopFaxSetup => 'Konfigurera skrivaren';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Starta om NeoPBX utan administratörsbehörighet för att skriva ut i bakgrunden.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name är klar.';
  }

  @override
  String get desktopFaxStateBusy => 'Konfigurerar skrivaren';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'Faxskrivaren används på $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name fungerar som förut. En administratör konfigurerar den en gång till för att slutföra en uppdatering.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'En annan skrivare på den här datorn har redan faxskrivarens namn. En administratör byter namn på den eller tar bort den och konfigurerar sedan faxskrivaren.';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'Ditt konto får inte lägga till skrivare. En administratör kan tillåta det en gång.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Den här datorn har inget utskriftssystem. Installera CUPS för att använda faxskrivaren.';

  @override
  String get desktopFaxStatePolicyOff => 'Din administratör har stängt av faxskrivaren.';

  @override
  String get desktopFaxStatePortTaken =>
      'Ett annat program använder faxskrivarens port. Konfigurera skrivaren för att flytta den till en ledig port.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'Faxskrivaren kan inte använda mappen där NeoPBX sparar sina data. Kontakta din administratör.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name är klar. Utskrifter väntar i utskriftskön medan NeoPBX är stängt.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'En administratör behöver konfigurera faxskrivaren igen.';

  @override
  String get desktopFaxStateSignedOut =>
      'Skrivaren visas så snart du är inloggad på ett telefonsystem där du får skicka fax.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Ditt konto får inte ta bort $name. Be en administratör att ta bort den i datorns skrivarinställningar.';
  }

  @override
  String get desktopFaxStorage => 'Faxskrivaren kommer inte åt nyckelringen. Lås upp den och försök igen.';

  @override
  String get desktopFaxUnavailable => 'Faxskrivaren är inte tillgänglig. Kontrollera datorns skrivare och försök igen.';

  @override
  String get desktopFaxUnreadable => 'Utskriften gick inte att läsa. Skriv ut den igen.';

  @override
  String get desktopIncomingTitle => 'Inkommande samtal';

  @override
  String get desktopKeepInTray => 'Fortsätt köra i systemfältet när du stänger fönstret';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Skift';

  @override
  String get desktopKeySpace => 'Blanksteg';

  @override
  String get desktopLinkEmergency => 'Det här är ett nödnummer. Kontrollera det innan du ringer.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Från en $scheme-länk';
  }

  @override
  String get desktopLinkNoSystem => 'Lägg först till ett telefonsystem och öppna sedan länken igen.';

  @override
  String get desktopLinkPrefill => 'Fyll i på knappsatsen';

  @override
  String get desktopLinkTitle => 'Ring från telefonlänk';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX skriver ingen logg eftersom det inte kan göra den här mappen privat. Ta bort mappen och starta om NeoPBX.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX skriver ingen logg eftersom det inte kan skriva till den här mappen. Kontrollera ledigt diskutrymme och starta om NeoPBX.';

  @override
  String get desktopMicText =>
      'NeoPBX behöver mikrofonen för att ringa och ta emot samtal. Tillåt mikrofonen för NeoPBX i datorns inställningar och kom sedan tillbaka.';

  @override
  String get desktopMoveBack => 'Flytta tillbaka till den här datorn';

  @override
  String get desktopNameOnComputer => 'Namn på den här datorn';

  @override
  String get desktopNotifyPermissionOff => 'Notiser är avstängda i datorns inställningar.';

  @override
  String get desktopOfflineTitle => 'Servern går inte att nå';

  @override
  String get desktopOpenLinks => 'Öppna telefonlänkar (tel:, callto: och sip:) med NeoPBX';

  @override
  String get desktopOpenLogFolder => 'Öppna loggmappen';

  @override
  String get desktopOpenSystemSettings => 'Öppna systeminställningar';

  @override
  String get desktopPaperFailed => 'Den här datorns skrivare kan inte läsas.';

  @override
  String desktopPaperRefused(String printers) {
    return 'En administratör har tagit bort $printers. Slå av och på detta för att erbjuda dem igen.';
  }

  @override
  String get desktopPaperSwitch => 'Skriv ut mottagna fax på den här datorns skrivare';

  @override
  String get desktopPasskeyNone => 'Ingen nyckel för det här telefonsystemet hittades på den här datorn.';

  @override
  String get desktopPhoneLinks => 'Öppna telefonlänkar med NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'Policyn på den här datorn kan inte läsas: $reason. Faxskrivaren och start vid inloggning är av tills den kan läsas.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'Policyn på den här datorn kan inte läsas: $reason. Det den angav senast gäller fortfarande.';
  }

  @override
  String get desktopPolicyNote => 'Din administratör har ställt in några av inställningarna för den här datorn.';

  @override
  String get desktopPolicyReasonJson => 'filen är inte giltig JSON';

  @override
  String get desktopPolicyReasonLink => 'filen är en länk';

  @override
  String get desktopPolicyReasonOther => 'den kunde inte kontrolleras';

  @override
  String get desktopPolicyReasonOwner => 'ägaren är inte administratör';

  @override
  String get desktopPolicyReasonSize => 'filen är för stor';

  @override
  String get desktopPolicyReasonUnchecked => 'filen kunde inte kontrolleras på den här datorn';

  @override
  String get desktopPolicyReasonWritable => 'andra konton kan ändra filen eller dess mapp';

  @override
  String desktopPolicyRefused(String reason) {
    return 'En policyfil hittades men används inte: $reason.';
  }

  @override
  String get desktopPolicySet => 'Inställt av din administratör';

  @override
  String desktopPopupOn(String line) {
    return 'På $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'Ett avslut har inte nått servern än, så den andra parten kan fortfarande vara ansluten. Om NeoPBX fortsätter att köra skickar det avslutet så snart servern är tillbaka.';

  @override
  String get desktopRecoveryText =>
      'Varje kod loggar in dig en gång om du inte längre kan använda den här datorn. Förvara dem säkert. Du ser dem bara nu.';

  @override
  String get desktopRemoveFromComputer => 'Ta bort från den här datorn';

  @override
  String get desktopRingDevice => 'Ring på';

  @override
  String get desktopRingDeviceGone => 'Inte ansluten: ringer på datorns utgång';

  @override
  String get desktopRingNeedsMicrophone => 'För att ringa i ett headset behöver NeoPBX behörighet till mikrofonen.';

  @override
  String get desktopRingToneSystem => 'Standard';

  @override
  String get desktopSameAsComputer => 'Som datorn';

  @override
  String get desktopSearchAccount => 'konto server adress';

  @override
  String get desktopSearchBrowser => 'URL CRM webbplats webbläsare uppringare';

  @override
  String get desktopSearchChat => 'chatt förhandsvisning integritet aviseringar';

  @override
  String get desktopSearchClipboard => 'urklipp klistra in nummer';

  @override
  String get desktopSearchDock => 'skärm bildskärm docka placering';

  @override
  String get desktopSearchLogout => 'logga ut koppla från';

  @override
  String get desktopSearchPrinter => 'skrivare skriv ut fax kö';

  @override
  String get desktopSearchShortcut => 'kortkommando snabbtangent tangentkombination';

  @override
  String get desktopSearchSound => 'ring ringsignal högtalare headset ljudutgång enhet';

  @override
  String get desktopSearchStartup => 'autostart uppstart starta logga in';

  @override
  String get desktopSearchStatus => 'närvaro tillgänglighet stör ej';

  @override
  String get desktopSearchSupport => 'support hjälp felsökning loggar';

  @override
  String get desktopSearchTheme => 'tema färg visning nattläge';

  @override
  String get desktopSearchTray => 'meddelandefält bakgrund stäng fönster';

  @override
  String get desktopSessionsEndThisComputer =>
      'Detta loggar ut den här datorn från telefonsystemet. Du kan logga in igen senare.';

  @override
  String get desktopSessionsThisComputer => 'Den här datorn';

  @override
  String get desktopSettingsKeyboard => 'Kortkommandon';

  @override
  String get desktopSettingsNoMatch => 'Ingen inställning matchar sökningen.';

  @override
  String get desktopSettingsSearch => 'Sök inställningar';

  @override
  String get desktopSettingsSound => 'Ljud';

  @override
  String get desktopSetupPasskey => 'Använd en nyckel på den här datorn';

  @override
  String get desktopShortcutCallSelection => 'Ring det markerade numret';

  @override
  String get desktopShortcutCopy => 'Kopiera ett nummer i valfritt program och tryck på kortkommandot.';

  @override
  String get desktopShortcutInvalid =>
      'Kortkommandot fungerar inte. Använd en specialtangent som Ctrl, Alt eller Skift med en tangent, till exempel Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Ingen';

  @override
  String get desktopShortcutPress => 'Tryck på tangenterna, eller Backsteg för ingen';

  @override
  String get desktopShortcutSelect => 'Markera ett nummer i valfritt program och tryck på kortkommandot.';

  @override
  String get desktopShortcutTaken => 'Ett annat program använder det här kortkommandot. Välj ett annat.';

  @override
  String get desktopShortcutWayland =>
      'Det här skrivbordet ger inga appar kortkommandon medan ett annat program är längst fram.';

  @override
  String get desktopShortcutsTitle => 'Tangentbord';

  @override
  String get desktopSignOutComputer => 'Logga ut från den här datorn';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Du får inga samtal från $name på den här datorn förrän du loggar in igen.';
  }

  @override
  String get desktopSignOutSystem => 'Logga ut från den här växeln';

  @override
  String get desktopStartAtSignIn => 'Starta NeoPBX när du loggar in på den här datorn';

  @override
  String get desktopStartTitle => 'Start och telefonlänkar';

  @override
  String get desktopStartup => 'Starta vid inloggning';

  @override
  String get desktopStripAskBeforeCall => 'Fråga innan samtal från listen';

  @override
  String desktopStripCallPerson(String name) {
    return 'Ringa $name?';
  }

  @override
  String get desktopStripEdge => 'Skärmkant';

  @override
  String get desktopStripEdgeLeft => 'Vänster';

  @override
  String get desktopStripEdgeRight => 'Höger';

  @override
  String get desktopStripFold => 'Fäll ihop';

  @override
  String get desktopStripMacCovers =>
      'macOS håller ingen skärmkant fri för appar, så andra fönster kan hamna under NeoPBX.';

  @override
  String get desktopStripNoDock =>
      'Det här skrivbordet låter inte appar ha en plats vid skärmkanten, så NeoPBX öppnas som ett vanligt fönster.';

  @override
  String get desktopStripOpen => 'Öppna';

  @override
  String get desktopStripSearch => 'Namn eller nummer';

  @override
  String desktopTrayCall(String name) {
    return 'Ring $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Ring från $system';
  }

  @override
  String get desktopTrayInCall => 'I samtal';

  @override
  String get desktopTrayKeepRunning => 'Fortsätt köra';

  @override
  String get desktopTrayQuit => 'Avsluta';

  @override
  String get desktopTrayReady => 'Redo att ringa';

  @override
  String get desktopTrayRinging => 'Ett samtal ringer';

  @override
  String get desktopTraySettings => 'Inställningar…';

  @override
  String get desktopTrayShow => 'Visa NeoPBX';

  @override
  String get desktopUpdateBadSignature =>
      'En uppdatering klarade inte kontrollen: dess signatur är inte från NeoPBX. Inget installerades.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'Version $version har kommit. Din administratör installerar den på den här datorn.';
  }

  @override
  String get desktopUpdateByItself => 'Installera uppdateringar när NeoPBX inte används';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX kunde inte söka efter uppdateringar. Det försöker igen senare.';

  @override
  String desktopUpdateFailed(String version) {
    return 'Version $version kunde inte installeras. NeoPBX fortsätter som förut.';
  }

  @override
  String get desktopUpdateFailedShort => 'Uppdateringen misslyckades';

  @override
  String desktopUpdateInstall(String version) {
    return 'Installera version $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'En tidigare programinstallation på den här datorn avbröts. En administratör måste köra ”sudo dpkg --configure -a” innan uppdateringen kan installeras.';

  @override
  String get desktopUpdateLocked =>
      'Ett annat program installerar programvara just nu. Försök med uppdateringen igen senare.';

  @override
  String get desktopUpdateNoSpace =>
      'Det finns inte tillräckligt med ledigt utrymme på den här datorn för uppdateringen.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX kan inte ersätta sig själv i sin mapp. Flytta AppImage-filen till en mapp som du kan ändra för att få uppdateringar.';

  @override
  String get desktopUpdateOthersOpen =>
      'Någon annan på den här datorn har NeoPBX öppet. Installera uppdateringen när de har stängt det.';

  @override
  String desktopUpdateReady(String version) {
    return 'Version $version är klar. NeoPBX startar om för den.';
  }

  @override
  String get desktopUpdateRestart => 'Starta om nu';

  @override
  String get desktopUpdateWaiting =>
      'En uppdatering av NeoPBX är redan på gång på den här datorn. Den installeras när NeoPBX har stängts där.';

  @override
  String get desktopUpdateWaitsFax =>
      'Ett fax är fortfarande på väg till telefonsystemet. Starta om när det är framme.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX behöver mikrofonen för att spela in en hälsning. Tillåt mikrofonen för NeoPBX i datorns inställningar och försök igen.';

  @override
  String get desktopWindowMaximize => 'Maximera';

  @override
  String get desktopWindowMinimize => 'Minimera';

  @override
  String get desktopWindowRestore => 'Återställ';

  @override
  String dialCallAgain(String name, String number) {
    return 'Ring $name igen, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'Ring $name';
  }

  @override
  String get dialErase => 'Radera sista tecknet';

  @override
  String dialExtension(String number) {
    return 'Anknytning $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Ring, fyller i $name';
  }

  @override
  String get dialHash => 'Fyrkant';

  @override
  String get dialNothingTyped => 'Inget skrivet';

  @override
  String get dialPad => 'Knappsats';

  @override
  String get dialPaste => 'Klistra in';

  @override
  String get dialPasteNotANumber => 'Det innehåller inget telefonnummer.';

  @override
  String get dialPlaceholder => 'Skriv ett namn eller nummer';

  @override
  String get dialPlus => 'Lägg till ett plustecken';

  @override
  String get dialSmartPasteCallCopied => 'Ring kopierat nummer';

  @override
  String get dialSmartPasteLabel => 'Nummer från urklipp';

  @override
  String get dialStar => 'Stjärna';

  @override
  String get errorAddressBlocked => 'Förfrågningar från din adress är blockerade.';

  @override
  String get errorCertificateAuthority =>
      'Den här enheten litar inte på utfärdaren av certifikatet för den här adressen, så appen ansluter inte.';

  @override
  String get errorCertificateExpired =>
      'Certifikatet för den här adressen har gått ut eller gäller inte ännu, så appen ansluter inte.';

  @override
  String get errorCertificateManaged =>
      'Har din organisation en egen utfärdare lägger administratören in den för NeoPBX i enhetshanteringen.';

  @override
  String get errorCertificateName =>
      'Certifikatet på den här adressen tillhör en annan server, så appen ansluter inte.';

  @override
  String get errorNetwork => 'Det gick inte att nå servern. Kontrollera anslutningen och försök igen.';

  @override
  String get errorNoPermission => 'Du har inte behörighet att göra detta. Fråga en administratör.';

  @override
  String get errorRateLimited => 'För många förfrågningar. Vänta en stund och försök igen.';

  @override
  String get errorServer => 'Något gick fel på servern. Försök igen.';

  @override
  String get errorTryAgain => 'Försök igen';

  @override
  String get faxActionFailed => 'Det fungerade inte. Försök igen.';

  @override
  String get faxAllBoxes => 'Alla';

  @override
  String get faxAnswer => 'Svara med fax';

  @override
  String get faxApiNoExtension => 'Du behöver en anknytning för att skicka fax.';

  @override
  String get faxApiNumberNotAllowed =>
      'Din anknytning får inte ringa det här numret, så det kan inte heller få ett fax från dig. Fråga en administratör.';

  @override
  String get faxApiNumberUnreachable =>
      'Ingen linje når det här numret. Kontrollera numret eller fråga en administratör.';

  @override
  String get faxApiPagesBusy => 'Servern ritar många faxsidor just nu. Försök igen om några sekunder.';

  @override
  String get faxApiRecipientEmergency => 'Fax skickas aldrig till nödnummer. Ring numret i stället.';

  @override
  String get faxApiRecipientHelpLine => 'Fax skickas aldrig till stödlinjer. Ring numret i stället.';

  @override
  String get faxApiRecipientInternal => 'Det här interna numret är ingen faxlåda. Ange ett faxnummer.';

  @override
  String get faxApiRecipientOwnBox => 'Det är boxens eget nummer. Ange mottagarens faxnummer.';

  @override
  String get faxBack => 'Tillbaka till fax';

  @override
  String get faxCall => 'Ring';

  @override
  String faxCancelMessage(String name) {
    return 'Faxet till $name skickas inte. Sidor som redan gått iväg stannar hos mottagaren.';
  }

  @override
  String get faxCancelTitle => 'Stoppa det här faxet?';

  @override
  String get faxCancelled => 'Faxet stoppades.';

  @override
  String get faxCover => 'Försättsblad';

  @override
  String get faxDelete => 'Ta bort';

  @override
  String get faxDeleteAsk => 'Ta bort…';

  @override
  String get faxDeleteMessage => 'Faxet tas bort för alla som läser den här faxlådan.';

  @override
  String faxDeleteTitle(String name) {
    return 'Ta bort faxet med $name?';
  }

  @override
  String get faxDeleted => 'Faxet togs bort.';

  @override
  String get faxDocuments => 'Dokument';

  @override
  String get faxDownloadPdf => 'Ladda ner som PDF';

  @override
  String get faxErrorBarred => 'Den här anknytningen får inte ringa numret.';

  @override
  String get faxErrorBlocked => 'Numret är spärrat.';

  @override
  String get faxErrorBusy => 'Linjen var upptagen.';

  @override
  String get faxErrorCallLimit => 'En samtalsgräns för avsändarens anknytning är nådd.';

  @override
  String get faxErrorCancelled => 'Faxet avbröts.';

  @override
  String get faxErrorDocumentError => 'Faxdokumentet kunde inte läsas.';

  @override
  String get faxErrorFailed => 'Faxet misslyckades.';

  @override
  String get faxErrorFaxFailed => 'Faxapparaterna kunde inte slutföra faxet.';

  @override
  String get faxErrorHungUp => 'Motparten lade på under faxet.';

  @override
  String get faxErrorIncomplete => 'Alla sidor kom inte fram.';

  @override
  String get faxErrorInterrupted => 'Servern startades om medan faxet pågick.';

  @override
  String faxErrorLineDropped(String page) {
    return 'Linjen bröts vid sida $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'Servern startade om under det här faxet, så det kan ha kommit fram till mottagaren. Fråga mottagaren innan du skickar det igen.';

  @override
  String get faxErrorNegotiationFailed => 'Faxen kunde inte komma överens om hur de skulle skicka.';

  @override
  String get faxErrorNoAnswer => 'Ingen svarade.';

  @override
  String get faxErrorNoExtension => 'Avsändaren har ingen anknytning.';

  @override
  String get faxErrorNoPages => 'Ingen sida kom fram.';

  @override
  String get faxErrorNoRoute => 'Ingen utgående regel täcker det här numret.';

  @override
  String get faxErrorNotAFax => 'Numret svarade inte som en fax.';

  @override
  String get faxErrorRecipientInvalid => 'Fax kan inte gå till det här numret.';

  @override
  String get faxErrorRefused => 'Samtal till det här numret avvisas.';

  @override
  String get faxErrorSenderLeft => 'Avsändaren får inte längre skicka från den här lådan.';

  @override
  String get faxErrorTimeout => 'Faxet tog för lång tid.';

  @override
  String get faxErrorTooLarge => 'Faxet var för stort att spara.';

  @override
  String get faxErrorTransmissionFailed => 'Sidorna gick inte fram felfritt.';

  @override
  String get faxErrorTrunksFailed => 'Ingen trunk kunde ta samtalet.';

  @override
  String get faxErrorUnavailable => 'Numret gick inte att nå.';

  @override
  String get faxErrorUnknownNumber => 'Numret finns inte.';

  @override
  String faxFileDown(String name) {
    return 'Flytta ned $name';
  }

  @override
  String faxFileRemove(String name) {
    return 'Ta bort $name';
  }

  @override
  String faxFileUp(String name) {
    return 'Flytta upp $name';
  }

  @override
  String get faxFiles => 'Filer';

  @override
  String get faxForward => 'Vidarebefordra med e-post…';

  @override
  String faxForwardDomains(String domains) {
    return 'Endast adresser hos $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'namn@example.com';

  @override
  String get faxForwardSend => 'Vidarebefordra';

  @override
  String get faxForwardTitle => 'Vidarebefordra med e-post';

  @override
  String get faxForwardTo => 'Till';

  @override
  String get faxForwardedOne => 'Faxet skickas med e-post.';

  @override
  String get faxFrom => 'Från';

  @override
  String get faxLeftMinute => 'cirka 1 minut kvar';

  @override
  String faxLeftMinutes(String count) {
    return 'cirka $count minuter kvar';
  }

  @override
  String get faxLeftSeconds => 'några sekunder kvar';

  @override
  String get faxLeftUnderMinute => 'mindre än en minut kvar';

  @override
  String get faxLoadFailed => 'Faxen kunde inte hämtas.';

  @override
  String get faxMarkUnread => 'Markera som oläst';

  @override
  String faxMore(String name) {
    return 'Mer för faxet med $name';
  }

  @override
  String get faxMyBox => 'Personlig';

  @override
  String get faxNew => 'Nytt fax';

  @override
  String get faxNewTo => 'Nytt fax till det här numret';

  @override
  String get faxNoBoxText => 'Be en administratör om en faxlåda.';

  @override
  String get faxNoBoxTitle => 'Ingen faxlåda';

  @override
  String get faxNoCamera => 'Enheten har ingen kamera att skanna med.';

  @override
  String get faxNoPictures => 'Servern kan inte visa sidorna. Ladda ner PDF:en för att läsa faxet.';

  @override
  String get faxNone => 'Inga fax än.';

  @override
  String get faxNoneFound => 'Inget fax matchar.';

  @override
  String get faxNote => 'Anteckning på försättsbladet';

  @override
  String get faxNotePlaceholder => 'En anteckning till mottagaren';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'Faxet till $name skickades inte. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'Faxet till $name har skickats.';
  }

  @override
  String faxPage(String page) {
    return 'Sida $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Sida $page av $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count sida';
  }

  @override
  String faxPagesOther(String count) {
    return '$count sidor';
  }

  @override
  String get faxPagesStrip => 'Sidor';

  @override
  String get faxPhotos => 'Bilder';

  @override
  String get faxPreview => 'Sidorna som mottagaren får dem';

  @override
  String get faxPreviewEmpty => 'Lägg till ett dokument eller försättsbladet för att se sidorna.';

  @override
  String get faxPreviewLoading => 'Förbereder sidorna';

  @override
  String get faxPreviewTo => 'Skriv ett faxnummer eller ett namn för att börja.';

  @override
  String get faxPrint => 'Skriv ut';

  @override
  String get faxPrintAgain => 'Skriv ut igen';

  @override
  String faxPrintCancelled(String printer) {
    return 'Inte utskrivet: $printer togs bort.';
  }

  @override
  String get faxPrintElsewhere => 'Skriv ut på en annan skrivare';

  @override
  String get faxPrintElsewhereNone => 'Ingen annan skrivare är redo.';

  @override
  String faxPrintFailed(String printer) {
    return 'Inte utskrivet på $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Utskrivet på $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Skrivs ut på $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Kanske redan utskrivet på $printer. Titta där innan du skriver ut igen.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Väntar på $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Släng';

  @override
  String get faxPrintoutsDiscardMessage => 'De tas bort från den här datorn. Skriv ut dem igen för att skicka dem.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Slänga utskriften som väntar?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Slänga $count utskrifter som väntar?';
  }

  @override
  String get faxPrintoutsJoin => 'Lägg till sidorna i det här faxet';

  @override
  String faxPrintoutsMoreOne(String count) {
    return '$count utskrift till väntar';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return '$count utskrifter till väntar';
  }

  @override
  String get faxPrintoutsOpen => 'Öppna';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count utskrift väntar sedan $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count utskrifter väntar sedan $time';
  }

  @override
  String get faxProgressConnected => 'Ansluten';

  @override
  String get faxProgressDialling => 'Ringer upp';

  @override
  String faxProgressFailed(String reason) {
    return 'Inte skickat. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Inte mottaget. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Tar emot sida $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, försöker igen $time ($attempt av $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Skickar sida $page av $pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Skickar sida $page av $pages';
  }

  @override
  String get faxProgressWaiting => 'Väntar på att skickas';

  @override
  String get faxReasonBusy => 'Upptaget';

  @override
  String get faxReasonCallLimit => 'Samtalsgränsen är nådd';

  @override
  String get faxReasonFailed => 'Misslyckades';

  @override
  String get faxReasonFaxFailed => 'Faxapparaterna förstod inte varandra';

  @override
  String get faxReasonHungUp => 'Andra sidan lade på';

  @override
  String get faxReasonNoAnswer => 'Inget svar';

  @override
  String get faxReasonTimeout => 'Tog för lång tid';

  @override
  String get faxReasonTrunksFailed => 'Ingen ledig linje';

  @override
  String get faxReasonUnavailable => 'Går inte att nå';

  @override
  String get faxReceived => 'mottaget';

  @override
  String get faxRefuseCorrupt => 'En fil går inte att läsa. Öppna den, spara den som PDF och lägg till den igen.';

  @override
  String get faxRefuseFailed => 'Faxet går inte att förbereda. Försök igen om en stund.';

  @override
  String get faxRefuseNoExtension => 'Du behöver en anknytning för att skicka fax. Be en administratör om en.';

  @override
  String get faxRefuseNumber => 'Det här är inget faxnummer. Kontrollera det och skriv det igen.';

  @override
  String get faxRefusePdf =>
      'Servern kan inte läsa PDF-filer. Lägg till sidorna som bilder eller be en administratör installera poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'Filerna är större än $size. Ta bort några eller skanna dem med lägre upplösning.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Ett fax har högst $pages sidor. Ta bort sidor eller skicka två fax.';
  }

  @override
  String get faxRefuseUnsupported => 'Filen är varken en PDF eller en bild. Spara den som PDF och lägg till den igen.';

  @override
  String get faxRetried => 'Faxet skickas igen.';

  @override
  String get faxScan => 'Skanna';

  @override
  String get faxScanAgain => 'Ta om';

  @override
  String get faxScanCrop => 'Dra hörnen till sidans kanter.';

  @override
  String faxScanName(String page) {
    return 'Skanning $page';
  }

  @override
  String get faxScanUse => 'Använd sidan';

  @override
  String get faxSearch => 'Sök fax';

  @override
  String get faxSearchPlaceholder => 'Namn, nummer eller ämne';

  @override
  String get faxSend => 'Skicka fax';

  @override
  String get faxSendAgain => 'Skicka igen';

  @override
  String get faxSendNow => 'Skicka';

  @override
  String faxSendPagesOne(String count) {
    return 'Skicka $count sida';
  }

  @override
  String faxSendPagesOther(String count) {
    return 'Skicka $count sidor';
  }

  @override
  String get faxSent => 'skickat';

  @override
  String get faxShare => 'Dela PDF';

  @override
  String get faxStageDone => 'Klart';

  @override
  String get faxStatusCancelled => 'Avbrutet';

  @override
  String get faxStop => 'Stoppa faxet';

  @override
  String get faxSwitch => 'Röstbrevlåda eller fax';

  @override
  String faxTabNew(String count) {
    return 'Röstbrevlåda och fax, $count nya';
  }

  @override
  String get faxTo => 'Till';

  @override
  String get faxToChange => 'Välj en annan mottagare';

  @override
  String get faxToPlaceholder => 'Faxnummer eller namn';

  @override
  String get faxUnknownNumber => 'Okänt nummer';

  @override
  String get faxUnread => 'oläst';

  @override
  String forwardActiveAll(String number) {
    return 'Alla samtal går till $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Samtal vid upptaget går till $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Obesvarade samtal går till $number';
  }

  @override
  String get forwardTurnOff => 'Stäng av';

  @override
  String forwardingAllCallers(String when) {
    return '$when: alla som ringer';
  }

  @override
  String get forwardingAllCallersShort => 'Alla som ringer';

  @override
  String get forwardingBoxUnknown => 'En röstbrevlåda du inte kan se';

  @override
  String get forwardingBusyNow => 'Upptagen';

  @override
  String get forwardingCallerPattern => 'Uppringare';

  @override
  String get forwardingCallerPatternHint =>
      'Ett nummer, en anknytning, anonymous, eller siffror med * i början eller slutet. Tomt för alla som ringer.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Uppringare: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'Vidarekopplingen har ändrats under tiden. Nu visas det som gäller; gör din ändring igen.';

  @override
  String get forwardingChooseBox => 'Välj en röstbrevlåda';

  @override
  String get forwardingChooseExtension => 'Välj en anknytning';

  @override
  String get forwardingColDays => 'Dagar';

  @override
  String get forwardingDaysEvery => 'Varje dag';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, $from till $to';
  }

  @override
  String get forwardingDaysWeekdays => 'Måndag till fredag';

  @override
  String get forwardingDaysWeekend => 'Helg';

  @override
  String get forwardingDid => 'Uppringt nummer';

  @override
  String get forwardingDidHint => 'Bara samtal till det här numret. Tomt för alla samtal.';

  @override
  String forwardingDidLine(String number) {
    return 'Till $number';
  }

  @override
  String get forwardingDndNote =>
      'Stör ej låter ingen enhet ringa. Samtal går dit reglerna nedan säger, eller avslutas. I en timme efter ett nödsamtal ringer samtal utifrån ändå, eftersom larmcentralen kan ringa tillbaka.';

  @override
  String get forwardingDuration => 'Hur länge';

  @override
  String get forwardingDurationHint => 'Efter den tiden går statusen tillbaka till den förra.';

  @override
  String get forwardingDurationNone => 'Tills jag ändrar den';

  @override
  String get forwardingExceptionAdd => 'Lägg till undantag';

  @override
  String get forwardingExceptionAddTitle => 'Lägg till undantag';

  @override
  String get forwardingExceptionDelete => 'Ta bort';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Ta bort undantaget $name? Dess samtal följer då statusreglerna igen.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Ta bort undantag';

  @override
  String get forwardingExceptionDeleted => 'Undantaget är borttaget.';

  @override
  String get forwardingExceptionDestination => 'Vart samtalen går';

  @override
  String get forwardingExceptionEdit => 'Redigera';

  @override
  String get forwardingExceptionEditTitle => 'Redigera undantag';

  @override
  String get forwardingExceptionName => 'Namn';

  @override
  String get forwardingExceptionNameHint => 'Så att du hittar det igen, till exempel Kontoret i Hamburg.';

  @override
  String get forwardingExceptionSave => 'Spara undantag';

  @override
  String get forwardingExceptionSaved => 'Undantaget är sparat.';

  @override
  String get forwardingExceptionUnnamed => 'Utan namn';

  @override
  String get forwardingExceptionsEmpty => 'Inga undantag. Varje samtal följer statusreglerna.';

  @override
  String get forwardingExceptionsNote =>
      'Undantag kommer före statusreglerna, i den här ordningen. Det första som passar uppringaren, numret och tiden tar samtalet.';

  @override
  String get forwardingExceptionsTitle => 'Undantag';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: uppringare utifrån';
  }

  @override
  String get forwardingFollowHours => 'Ändra status med öppettiderna';

  @override
  String get forwardingFollowHoursHint => 'En status som satts för hand gäller tills öppettiderna ändras nästa gång.';

  @override
  String get forwardingFrom => 'Från';

  @override
  String get forwardingHoursInvalid => 'Ange båda tiderna, eller ingen, och två olika tider.';

  @override
  String get forwardingHoursNote =>
      'Utan dagar gäller varje dag. Utan tider gäller hela dagen. Tiderna gäller i avdelningens tidszon.';

  @override
  String get forwardingHoursTitle => 'Dagar och tider';

  @override
  String get forwardingIgnoreRingGroups => 'Lämna mig utanför samtal till ringgrupper';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: uppringare i det här telefonsystemet';
  }

  @override
  String get forwardingLoadFailed => 'Det gick inte att läsa in.';

  @override
  String get forwardingMessage => 'Meddelande';

  @override
  String get forwardingMessageHint => 'Andra ser det vid din status, till exempel Tillbaka kl. 14.';

  @override
  String get forwardingMobileConfirm => 'Ta emot samtal på mobilen med 1';

  @override
  String get forwardingMobileConfirmHint =>
      'Mobilen hör en ton och tar samtalet med 1. Svarar mobilens röstbrevlåda räknas samtalet som obesvarat.';

  @override
  String get forwardingMobileNumber => 'Mobilnummer';

  @override
  String get forwardingMobileNumberHint =>
      'Numret som Min mobil ringer. Samtalet går ut som ett du själv ringer, med din samtalsspärr.';

  @override
  String get forwardingMobileTitle => 'Min mobil';

  @override
  String get forwardingMultipleCalls => 'Ta emot fler samtal under ett samtal';

  @override
  String get forwardingMultipleCallsHint => 'Av: medan du är i ett samtal följer nya samtal regeln för upptagen.';

  @override
  String get forwardingNameCustom1 => 'Namn på den första egna statusen';

  @override
  String get forwardingNameCustom2 => 'Namn på den andra egna statusen';

  @override
  String get forwardingNamesNote => 'Dina namn på de två egna statusarna. Tomt använder telefonsystemets namn.';

  @override
  String get forwardingNamesTitle => 'Namn på statusar';

  @override
  String get forwardingNoExtension =>
      'Ditt konto har ingen anknytning och därför ingen status eller vidarekoppling. Be en administratör om en.';

  @override
  String get forwardingOfficeHoursTitle => 'Öppettider';

  @override
  String get forwardingPickPlace => 'Välj ett mål';

  @override
  String get forwardingPush => 'Meddela apparna om inkommande samtal';

  @override
  String get forwardingQueues => 'Köer';

  @override
  String get forwardingQueuesHint =>
      'Vad statusen gör med dina köinloggningar. Logga ut tar dig ur dina köer och in igen när du väljer en status som inte loggar ut.';

  @override
  String get forwardingQueuesKeep => 'Låt dem vara';

  @override
  String get forwardingQueuesLogIn => 'Logga in mig i mina köer';

  @override
  String get forwardingQueuesLogOut => 'Logga ut mig ur mina köer';

  @override
  String get forwardingRebound => 'Ring här igen om ingen svarar där';

  @override
  String get forwardingRingDevices => 'Låt mina enheter ringa';

  @override
  String get forwardingRingDevicesHint => 'Av skickar varje samtal direkt till regeln för inget svar.';

  @override
  String get forwardingRingMobile => 'Låt min mobil ringa samtidigt';

  @override
  String get forwardingRingMobileHint => 'Kräver ett mobilnummer nedan.';

  @override
  String get forwardingRingSeconds => 'Ringtid i sekunder';

  @override
  String get forwardingRingSecondsHint =>
      'Hur länge enheterna ringer innan ett samtal räknas som obesvarat. 0 använder anknytningens ringtid.';

  @override
  String get forwardingRingSecondsInvalid => 'Ringtiden är 0 eller 5 till 600 sekunder.';

  @override
  String get forwardingRulesNote =>
      'Välj en status och ange vart dess samtal går. Uppringare i det här telefonsystemet och utifrån kan gå till olika ställen.';

  @override
  String get forwardingRulesTitle => 'Vidarekoppling per status';

  @override
  String get forwardingSameForAll => 'Samma för alla som ringer';

  @override
  String get forwardingSave => 'Spara vidarekoppling';

  @override
  String get forwardingSaveFailed => 'Vidarekopplingen kunde inte sparas.';

  @override
  String get forwardingSaved => 'Vidarekopplingen är sparad.';

  @override
  String get forwardingSendTo => 'Skicka samtalen till';

  @override
  String get forwardingSkipHolidays => 'Inte på helgdagar';

  @override
  String get forwardingStatusCustom1 => 'Lunch';

  @override
  String get forwardingStatusCustom2 => 'Tjänsteresa';

  @override
  String get forwardingTargetBusy => 'Upptagetton';

  @override
  String get forwardingTargetCallFlow => 'Samtalsflöde';

  @override
  String get forwardingTargetExtension => 'En annan anknytning';

  @override
  String get forwardingTargetExternal => 'Externt nummer';

  @override
  String get forwardingTargetFax => 'Faxlåda';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'En regel för $status saknar anknytning eller nummer.';
  }

  @override
  String get forwardingTargetMenu => 'Meny';

  @override
  String get forwardingTargetMissing => 'Välj en anknytning eller ange ett nummer.';

  @override
  String get forwardingTargetMyMobile => 'Min mobil';

  @override
  String get forwardingTargetNone => 'Ingenstans, avsluta samtalet';

  @override
  String get forwardingTargetQueue => 'Kö';

  @override
  String get forwardingTargetRingGroup => 'Ringgrupp';

  @override
  String get forwardingTargetUnknown => 'Ett mål du inte kan se';

  @override
  String get forwardingTargetVoicemail => 'Röstbrevlåda';

  @override
  String get forwardingTo => 'Till';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Till $at, sedan $status';
  }

  @override
  String get forwardingWhenBreak => 'Under raster';

  @override
  String get forwardingWhenBusy => 'Vid upptaget';

  @override
  String get forwardingWhenBusyHint => 'När du inte tar fler samtal eller avvisar ett.';

  @override
  String get forwardingWhenClosed => 'Utanför öppettid';

  @override
  String get forwardingWhenHoliday => 'På helgdagar';

  @override
  String get forwardingWhenNoAnswer => 'När ingen svarar';

  @override
  String get forwardingWhenNoAnswerHint => 'Efter ringtiden, eller direkt när ingen enhet ringer.';

  @override
  String get forwardingWhenOpen => 'Under öppettid';

  @override
  String get forwardingWhenTimes => 'Vissa dagar och tider';

  @override
  String get forwardingWhenUnregistered => 'När ingen enhet är online';

  @override
  String get forwardingWhenUnregisteredHint => 'När ingen av dina telefoner, appar eller webbtelefoner är inloggad.';

  @override
  String get hold => 'Parkera';

  @override
  String get keypad => 'Knappsats';

  @override
  String get knockAdmit => 'Släpp in';

  @override
  String knockCount(String count) {
    return 'Väntar: $count';
  }

  @override
  String get knockDeny => 'Neka';

  @override
  String get knockFailed => 'Det fungerade inte. Försök igen.';

  @override
  String get knockJoin => 'Anslut';

  @override
  String knockMore(String count) {
    return '$count till väntar';
  }

  @override
  String get knockNone => 'Ingen väntar just nu';

  @override
  String get knockNotice => 'Någon väntar på ditt möte';

  @override
  String get knockPersonal => 'Personligt rum';

  @override
  String get knockTitle => 'Personer som väntar på dina möten';

  @override
  String get microphone => 'Mikrofon';

  @override
  String get mute => 'Tyst';

  @override
  String get password => 'Lösenord';

  @override
  String get phoneDeviceDisabled => 'Den här enheten är avstängd för samtal. Be en administratör att slå på den.';

  @override
  String get phoneDeviceRemoved => 'Den här enheten togs bort. Anslut igen för att ringa och ta emot samtal här.';

  @override
  String get phoneNoCalls => 'Inga samtal på den här enheten just nu.';

  @override
  String get phoneReplaced => 'Telefonen öppnades i en annan kopia av den här appen.';

  @override
  String get phoneServerRefused => 'Servern godtog inte den här enheten.';

  @override
  String get phoneSetupCopy => 'Kopiera länk';

  @override
  String get phoneSetupExpired => 'Konfigurationslänken har upphört att gälla.';

  @override
  String get phoneSetupHide => 'Dölj';

  @override
  String get phoneSetupLink => 'Länk för att konfigurera telefonappen';

  @override
  String get phoneSetupQr => 'QR-kod för att konfigurera telefonappen';

  @override
  String get phoneSetupReplace => 'Ersätt';

  @override
  String get phoneSetupScan =>
      'Skanna koden i NeoPBX-appen. Länken fungerar en gång och upphör att gälla efter fem minuter.';

  @override
  String get phoneSetupShow => 'Visa QR-kod';

  @override
  String get phoneSetupTitle => 'Konfigurera telefonappen';

  @override
  String get phoneSignInUnreadable =>
      'Appen kan inte läsa den sparade inloggningen. Lås upp nyckelringen eller logga in igen.';

  @override
  String get pushCheckBattery => 'Batterisparläge kan hindra samtal från att ringa när NeoPBX är i bakgrunden.';

  @override
  String get pushCheckDoNotDisturb =>
      'Stör ej håller tillbaka samtal. Släpp igenom samtal från alla för att höra dem ringa.';

  @override
  String get pushCheckFullScreen => 'Samtal kan inte fylla skärmen när telefonen är låst.';

  @override
  String get pushCheckMicrophone => 'Mikrofonen är avstängd för NeoPBX. Den andra parten hör dig inte.';

  @override
  String get pushCheckNotifications =>
      'Aviseringar är avstängda för NeoPBX. Samtal kanske inte visas när appen är stängd.';

  @override
  String get pushChecksOk => 'Inget på den här telefonen hindrar samtal från att ringa.';

  @override
  String get pushChecksText => 'Kontrollera att samtal når den här telefonen när NeoPBX är stängt.';

  @override
  String get pushChecksTitle => 'Samtal när appen är stängd';

  @override
  String get pushEndedOffline => 'Samtalet avslutades medan den här telefonen var offline.';

  @override
  String get pushNewFax => 'Nytt fax';

  @override
  String get pushNewVoicemail => 'Nytt röstmeddelande';

  @override
  String get pushOnlyWhileOpen =>
      'Den här versionen har ingen push-tjänst, så samtal kommer bara fram medan NeoPBX är öppet.';

  @override
  String get pushProvisionalCaller => 'NeoPBX-samtal';

  @override
  String get pushTestButton => 'Skicka ett testsamtal till den här telefonen';

  @override
  String get pushTestCallName => 'NeoPBX-testsamtal';

  @override
  String get pushTestLost =>
      'Testsamtalet lämnade telefonsystemet men nådde inte den här telefonen. Kontrollera punkterna ovan.';

  @override
  String get pushTestRang => 'Testsamtalet ringde på den här telefonen.';

  @override
  String get pushTestRefused => 'Pushtjänsten avvisade testsamtalet. Be administratören kontrollera pushreläet.';

  @override
  String get pushTestSent => 'Stäng appen eller lås telefonen nu. Testsamtalet ringer om 10 sekunder.';

  @override
  String get pushTestUnknown => 'Telefonsystemet kan inte säga vad som hände med testsamtalet.';

  @override
  String get pushTestWaiting => 'Testsamtalet är på väg.';

  @override
  String get queuesActionFailed => 'Det fungerade inte. Försök igen.';

  @override
  String get queuesEndBreak => 'Avsluta paus';

  @override
  String get queuesLogInAll => 'Logga in i alla';

  @override
  String get queuesLogOutAll => 'Logga ut från alla';

  @override
  String get queuesLoggedIn => 'Inloggad';

  @override
  String queuesLoggedInTo(String name) {
    return 'Inloggad i $name';
  }

  @override
  String get queuesMineFailed => 'Dina köer kunde inte läsas in.';

  @override
  String get queuesOnBreakSince => 'Paus sedan';

  @override
  String get queuesStateAvailable => 'Ledig';

  @override
  String get queuesStateBusy => 'I samtal';

  @override
  String get queuesStateLoggedOut => 'Utloggad';

  @override
  String get queuesStateOnBreak => 'Paus';

  @override
  String get queuesStateRinging => 'Ringer';

  @override
  String get queuesStateWrapUp => 'Efterarbete';

  @override
  String get queuesTakeBreak => 'Ta paus';

  @override
  String get queuesTitle => 'Mina köer';

  @override
  String get readOnlyPage => 'Du kan visa den här sidan men inte ändra den.';

  @override
  String get recentAddContact => 'Lägg till i kontakter';

  @override
  String get recentAll => 'Alla';

  @override
  String get recentCallBack => 'Ring tillbaka';

  @override
  String get recentContactsDenied => 'Tillåt kontakter i telefonens inställningar för att spara numret.';

  @override
  String get recentCopyNumber => 'Kopiera nummer';

  @override
  String get recentDetailFailed => 'Samtalets detaljer kunde inte läsas in.';

  @override
  String get recentEarpiece => 'Hörlur';

  @override
  String get recentElsewhere => 'Besvarat av någon annan';

  @override
  String get recentEmptyIncoming => 'Inga inkommande samtal.';

  @override
  String get recentEmptyMissed => 'Inga missade samtal.';

  @override
  String get recentEmptyOutgoing => 'Inga utgående samtal.';

  @override
  String get recentEmptyText => 'Samtal du ringer och tar emot på någon av dina enheter visas här.';

  @override
  String get recentEmptyTitle => 'Inga samtal än';

  @override
  String get recentFactCall => 'Samtal';

  @override
  String get recentFactDevice => 'Enhet';

  @override
  String get recentFactLength => 'Längd';

  @override
  String get recentFactLine => 'Linje';

  @override
  String get recentFactQuality => 'Kvalitet';

  @override
  String get recentFactQueue => 'Kö';

  @override
  String get recentFactWhen => 'När';

  @override
  String get recentHelpLine => 'Stödlinje';

  @override
  String get recentHiddenNumber => 'Dolt nummer';

  @override
  String get recentIncoming => 'Inkommande';

  @override
  String get recentLoadFailed => 'Samtalen kunde inte läsas in.';

  @override
  String get recentLoadMore => 'Ladda fler';

  @override
  String get recentMissed => 'Missat';

  @override
  String get recentMissedAsFax => 'Missat samtal, lät som en faxmaskin';

  @override
  String get recentNoExtension => 'Ditt konto har ingen anknytning ännu.';

  @override
  String get recentOpenDialPad => 'Öppna knappsatsen';

  @override
  String get recentOutgoing => 'Utgående';

  @override
  String get recentPause => 'Pausa';

  @override
  String get recentPlay => 'Spela upp';

  @override
  String get recentPlayerFailed => 'Ljudet gick inte att spela.';

  @override
  String get recentPosition => 'Position';

  @override
  String get recentRecordingForbidden => 'Du kan inte lyssna på inspelningar på den här servern.';

  @override
  String get recentRecordingProcessing => 'Inspelningen förbereds.';

  @override
  String get recentRecordingTitle => 'Inspelning';

  @override
  String get recentSavedContact => 'Sparad i kontakter';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Talare $channel';
  }

  @override
  String get recentSummaryTitle => 'Sammanfattning';

  @override
  String get recentTranscribe => 'Transkribera';

  @override
  String get recentTranscriptLoadFailed => 'Transkriptionen kunde inte läsas in.';

  @override
  String get recentTranscriptNone => 'Det finns ingen transkription.';

  @override
  String get recentTranscriptPending => 'Transkriptionen görs.';

  @override
  String get recentTranscriptSilent => 'Ingen talade i den.';

  @override
  String get recentTranscriptTitle => 'Transkription';

  @override
  String get record => 'Spela in';

  @override
  String get recordingsActionFailed => 'Det fungerade inte. Försök igen.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from till $to';
  }

  @override
  String get recordingsDelete => 'Ta bort';

  @override
  String get recordingsDeleteConfirm => 'Inspelningen tas bort på servern och i arkivet. Det går inte att ångra.';

  @override
  String get recordingsDeleteTitle => 'Ta bort den här inspelningen?';

  @override
  String get recordingsEmpty => 'Inget samtal har spelats in än.';

  @override
  String get recordingsLoadFailed => 'Inspelningarna gick inte att läsa in.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: inte inspelad';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: inte inspelad från $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: inte inspelad från $from till $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: inte inspelad före $to';
  }

  @override
  String get recordingsNotPlayable => 'Den här inspelningen har ingen fil att spela.';

  @override
  String get recordingsTitle => 'Inspelningar';

  @override
  String get recoveryCode => 'Återställningskod';

  @override
  String get refresh => 'Uppdatera';

  @override
  String get retry => 'Försök igen';

  @override
  String get save => 'Spara';

  @override
  String get sessionsAppHeading => 'Appsessioner';

  @override
  String get sessionsBrowserHeading => 'Webbläsarsessioner';

  @override
  String get sessionsBrowserWebOnly => 'Webbläsarsessioner kan bara ses och avslutas i webbkonsolen.';

  @override
  String get sessionsEmpty => 'Inga sessioner.';

  @override
  String get sessionsEnd => 'Avsluta';

  @override
  String get sessionsEndFailed => 'Sessionen kunde inte avslutas.';

  @override
  String get sessionsEndThisPhone =>
      'Detta loggar ut den här telefonen från det här telefonsystemet. Du kan logga in igen senare.';

  @override
  String sessionsLastSeen(String time) {
    return 'Senast aktiv: $time';
  }

  @override
  String get sessionsLoadFailed => 'Sessionerna kunde inte läsas in.';

  @override
  String get sessionsOwnNote => 'Var ditt konto är inloggat just nu.';

  @override
  String get sessionsSignOutEverywhere => 'Logga ut överallt…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Varje session för ditt konto avslutas, även den här. Sedan loggar du in igen.';

  @override
  String sessionsStartedAt(String date) {
    return 'Inloggad $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Inloggad $date från $ip';
  }

  @override
  String get sessionsTitle => 'Sessioner';

  @override
  String get sessionsUnknownDevice => 'Okänd webbläsare';

  @override
  String get settingsAbout => 'Om';

  @override
  String get settingsAllowNotifications => 'Tillåt aviseringar';

  @override
  String get settingsAppLock => 'Applås';

  @override
  String get settingsAppLock15m => '15 minuter';

  @override
  String get settingsAppLock1m => '1 minut';

  @override
  String get settingsAppLock30m => '30 minuter';

  @override
  String get settingsAppLock5m => '5 minuter';

  @override
  String get settingsAppLockAfter => 'Lås efter';

  @override
  String get settingsAppLockHint =>
      'Låser öppning av appen med fingeravtryck, ansiktsigenkänning eller telefonens skärmlås och döljer innehåll i appväxlaren. Inkommande samtal och aviseringar visas fortfarande.';

  @override
  String get settingsAppLockImmediately => 'Direkt';

  @override
  String get settingsAppLockUnavailable =>
      'Ställ först in fingeravtryck, ansiktsigenkänning eller skärmlås i telefonens inställningar.';

  @override
  String get settingsAppLockedReason => 'Lås upp NeoPBX';

  @override
  String get settingsAppLockedTitle => 'NeoPBX är låst';

  @override
  String get settingsAppUnlock => 'Lås upp';

  @override
  String get settingsAppearance => 'Utseende';

  @override
  String get settingsCallWaiting => 'Samtal väntar';

  @override
  String get settingsCalls => 'Samtal';

  @override
  String get settingsClose => 'Stäng inställningar';

  @override
  String get settingsDefaultRoute => 'Standardljudväg';

  @override
  String get settingsDeviceOffline => 'Offline';

  @override
  String get settingsDeviceOnline => 'Online';

  @override
  String get settingsDevicesEmpty => 'Inga registrerade enheter.';

  @override
  String get settingsDevicesHeading => 'Registrerade enheter';

  @override
  String get settingsDevicesNoPermission => 'Endast administratörer kan se enheterna i detta telefonsystem.';

  @override
  String get settingsDiagnostics => 'Spara diagnostik';

  @override
  String get settingsDiagnosticsFailed => 'Det gick inte att spara diagnostikfilen.';

  @override
  String get settingsDiagnosticsHint => 'Skriver en fil utan token, telefonnummer eller namn.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Diagnostik sparad till $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Om ett samtal gick fel, spara det här direkt efteråt och skicka filen till den som sköter ert telefonsystem.';

  @override
  String get settingsForwarding => 'Vidarekoppling';

  @override
  String get settingsForwardingTitle => 'Status och vidarekoppling';

  @override
  String get settingsGallery => 'Komponentgalleri';

  @override
  String get settingsInputLevel => 'Ingångsnivå';

  @override
  String get settingsLanguage => 'Språk';

  @override
  String get settingsLicences => 'Licenser';

  @override
  String get settingsLicencesNotices => 'Meddelanden från tredje part';

  @override
  String get settingsLicencesPackages => 'Paket';

  @override
  String get settingsMoveDown => 'Flytta nedåt';

  @override
  String get settingsMoveUp => 'Flytta uppåt';

  @override
  String get settingsNoiseDefault => 'Brusreducering som standard';

  @override
  String get settingsNotifications => 'Aviseringar';

  @override
  String get settingsNotifyCalls => 'Inkommande samtal';

  @override
  String get settingsNotifyFax => 'Fax';

  @override
  String get settingsNotifyHidePreview => 'Dölj avsändare och meddelandetext';

  @override
  String get settingsNotifyHidePreviewHint => 'Visar bara NeoPBX och Nytt meddelande, utan snabbsvar.';

  @override
  String get settingsNotifyMeetings => 'Möten';

  @override
  String get settingsNotifyMessages => 'Meddelanden';

  @override
  String get settingsNotifyMissed => 'Missade samtal';

  @override
  String get settingsNotifyOngoing => 'Pågående samtal';

  @override
  String get settingsNotifyPermissionOff => 'Aviseringar är avstängda i telefonens inställningar.';

  @override
  String get settingsNotifyVoicemail => 'Röstbrevlåda';

  @override
  String get settingsOpenPhoneSettings => 'Öppna telefoninställningar';

  @override
  String get settingsPermissionDefault => 'Inte frågat än';

  @override
  String get settingsPermissionDenied => 'Blockerad';

  @override
  String get settingsPermissionGranted => 'Tillåten';

  @override
  String get settingsPhoneCallList => 'Visa samtal i telefonens egen samtalslista';

  @override
  String get settingsPhoneSystemActive => 'Knappsatsen ringer härifrån';

  @override
  String get settingsPhoneSystemName => 'Namn på den här telefonen';

  @override
  String get settingsPhoneSystemRename => 'Byt namn';

  @override
  String get settingsPhoneSystemRenameTitle => 'Byt namn på telefonsystem';

  @override
  String get settingsPlayTone => 'Spela upp ringsignalen';

  @override
  String get settingsRemove => 'Ta bort från den här telefonen';

  @override
  String get settingsRemoveEmergency => 'Ett nödsamtal pågår. Lägg på först.';

  @override
  String get settingsRemoveText =>
      'Appen loggar ut och glömmer det här telefonsystemet. Du kan lägga till det igen senare.';

  @override
  String settingsRemoveTitle(String name) {
    return 'Ta bort $name?';
  }

  @override
  String get settingsRingTone => 'Ringsignal';

  @override
  String get settingsRingToneSystem => 'Telefonens standard';

  @override
  String get settingsRouteBluetooth => 'Bluetooth eller headset';

  @override
  String get settingsRouteEarpiece => 'Telefon';

  @override
  String get settingsRouteSpeaker => 'Högtalare';

  @override
  String get settingsRunSetup => 'Kör konfigurationen igen';

  @override
  String get settingsSameAsPhone => 'Samma som telefonen';

  @override
  String get settingsSecurity => 'Säkerhet';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: server $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: version inte tillgänglig';
  }

  @override
  String get settingsSessionsAndDevices => 'Sessioner och enheter';

  @override
  String get settingsSessionsThisPhone => 'Den här telefonen';

  @override
  String get settingsSignInAgain => 'Logga in igen';

  @override
  String get settingsSignOutAfterCall => 'Loggar ut när samtalet avslutas.';

  @override
  String get settingsSignOutNotDeleted =>
      'Utloggad. Den sparade inloggningen kunde ännu inte tas bort från den här enheten. NeoPBX försöker igen.';

  @override
  String get settingsSignOutPhone => 'Logga ut från den här telefonen';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Du får inga fler samtal från $name på den här telefonen förrän du loggar in igen.';
  }

  @override
  String get settingsSmartPaste => 'Smart inklistring';

  @override
  String get settingsSmartPasteHint => 'Erbjud att ringa eller klistra in när urklipp innehåller ett telefonnummer.';

  @override
  String get settingsStaySignedIn => 'Förbli inloggad';

  @override
  String get settingsStopTest => 'Stoppa';

  @override
  String get settingsTestMic => 'Testa mikrofonen';

  @override
  String get settingsTestSpeaker => 'Spela en testton';

  @override
  String get settingsTitle => 'Inställningar';

  @override
  String get settingsToneBright => 'Ljus';

  @override
  String get settingsToneChord => 'Ackord';

  @override
  String get settingsToneClassic => 'Klassisk';

  @override
  String get settingsToneSoft => 'Mjuk';

  @override
  String settingsVersion(String version) {
    return 'Version $version';
  }

  @override
  String get settingsVibration => 'Vibration';

  @override
  String get setupAudioText => 'Säg något. Stapeln rör sig när mikrofonen hör dig.';

  @override
  String get setupAudioTitle => 'Testa ditt ljud';

  @override
  String get setupMicAllow => 'Tillåt mikrofon';

  @override
  String get setupMicAllowed => 'Mikrofon är tillåten.';

  @override
  String get setupMicText =>
      'NeoPBX behöver mikrofonen för att ringa och ta emot samtal. Ljud skickas bara under ett samtal.';

  @override
  String get setupNotificationsAllowed => 'Aviseringar är tillåtna.';

  @override
  String get setupNotificationsText =>
      'NeoPBX använder aviseringar för att meddela dig om inkommande samtal, meddelanden och röstbrevlåda.';

  @override
  String get setupPlayTestSound => 'Spela ett testljud';

  @override
  String get setupSkip => 'Hoppa över';

  @override
  String get setupStart => 'Starta';

  @override
  String setupStep(String current, String total) {
    return 'Steg $current av $total';
  }

  @override
  String get setupSystemText =>
      'Samtal från knappsatsen går via det här telefonsystemet. Du kan lägga till ett annat senare i Inställningar.';

  @override
  String get setupSystemTitle => 'Välj ditt telefonsystem';

  @override
  String get signIn => 'Logga in';

  @override
  String get signInAddressNotAllowed => 'Telefonsystemet kan inte nås från din adress.';

  @override
  String get signInCode => 'Kod';

  @override
  String get signInCodeText =>
      'Öppna din autentiseringsapp och ange de sex siffror den visar för det här telefonsystemet.';

  @override
  String get signInCodeTitle => 'Ange koden';

  @override
  String get signInEnrolAccountNote =>
      'Se till att du litar på det här telefonsystemet innan du fortsätter. Telefonen loggas in på kontot som skapade koden.';

  @override
  String get signInEnrolCameraDenied =>
      'Tillåt kameraåtkomst i telefonens inställningar för att skanna en QR-kod, eller importera en inställningsfil i stället.';

  @override
  String get signInEnrolCameraUnavailable =>
      'Ingen kamera finns tillgänglig på den här enheten. Importera en inställningsfil i stället.';

  @override
  String get signInEnrolConfirm => 'Logga in på det här telefonsystemet';

  @override
  String get signInEnrolExpired =>
      'Den här inställningskoden har gått ut eller redan använts. Skapa en ny i webbkonsolen och försök igen.';

  @override
  String get signInEnrolInvalid => 'Den koden eller inställningsfilen är inte giltig.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Den här telefonen har redan $account på det här telefonsystemet. Om du fortsätter ersätts den inloggningen.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Telefonsystem: $host';
  }

  @override
  String get signInEnrolTitle => 'Bekräfta inställning';

  @override
  String get signInErrorUnknown => 'Något gick fel. Försök igen.';

  @override
  String get signInImportFile => 'Importera inställningsfil';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Konto: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Den här koden fungerar inte. Be personen som gav dig den om en ny.';

  @override
  String get signInInviteNeedsBrowser =>
      'Det här telefonsystemet kräver en andra faktor som appen inte kan konfigurera. Öppna länken i en webbläsare för att välja lösenord och logga sedan in här.';

  @override
  String get signInInviteNote =>
      'Fortsätt bara om det här är du och du litar på telefonsystemet. Sedan väljer du hur du loggar in.';

  @override
  String get signInInviteTitle => 'Din inbjudan';

  @override
  String get signInMustEnrol =>
      'Ditt telefonsystem kräver först en andra faktor. Ställ in den i webbkonsolen och logga sedan in här.';

  @override
  String get signInNoKeyring =>
      'Den här datorn har ingen nyckelring som kan förvara din inloggning säkert. Konfigurera GNOME Keyring eller KWallet och försök igen.';

  @override
  String get signInNoMethods => 'Telefonsystemet erbjuder inget sätt att logga in från den här appen.';

  @override
  String get signInOtherAddress => 'Använd en annan adress';

  @override
  String get signInPasskey => 'Logga in med en nyckel';

  @override
  String get signInPasskeyFailed => 'Inloggningen med nyckeln fungerade inte.';

  @override
  String get signInPasskeyNone => 'Ingen nyckel för det här telefonsystemet hittades på den här telefonen.';

  @override
  String signInPresetServer(String host) {
    return 'Din administratör har valt den här servern: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Logga in med $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'Inloggningen via $name slutfördes inte.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Det här telefonsystemet kan ännu inte logga in appen via $name. Logga in med ditt lösenord eller fråga din administratör.';
  }

  @override
  String get signInRecoverySaved => 'Jag har sparat dem';

  @override
  String get signInRecoveryText =>
      'Varje kod loggar in dig en gång om du tappar bort telefonen. Förvara dem säkert. Du ser dem bara nu.';

  @override
  String get signInRecoveryTitle => 'Spara dina återställningskoder';

  @override
  String get signInScanQr => 'Skanna QR-kod';

  @override
  String get signInSessionAfterCall => 'Din session har avslutats. Logga in igen efter det här samtalet.';

  @override
  String get signInSessionEnded => 'Din session avslutades på servern, så du behöver logga in igen.';

  @override
  String get signInSessionMigrated => 'Appen har uppdaterat inloggningen, så du behöver logga in igen.';

  @override
  String get signInSessionNotSaved =>
      'Den nya inloggningen kunde inte sparas på den här enheten. Lås upp enheten eller dess nyckelring, kontrollera lagringsutrymmet och logga sedan in igen.';

  @override
  String get signInSessionReused =>
      'En äldre kopia av den här inloggningen användes, så den avslutades av säkerhetsskäl. Logga in igen och se under Sessioner efter enheter du inte känner igen.';

  @override
  String get signInSessionUnknown =>
      'Det här telefonsystemet känner inte längre till den här inloggningen. Logga in igen.';

  @override
  String get signInSetupNewPassword => 'Nytt lösenord';

  @override
  String get signInSetupPasskey => 'Använd en nyckel på den här telefonen';

  @override
  String get signInSetupPasswordMismatch => 'Lösenorden skiljer sig åt.';

  @override
  String get signInSetupRepeatPassword => 'Upprepa lösenordet';

  @override
  String get signInSetupSavePassword => 'Spara lösenord';

  @override
  String get signInSetupText =>
      'Från och med nu loggar du in med detta. Ingen annan får veta det, inte heller din administratör.';

  @override
  String get signInSetupTitle => 'Välj hur du loggar in';

  @override
  String signInTitle(String name) {
    return 'Logga in på $name';
  }

  @override
  String get signInUseAppCode => 'Använd koden från appen';

  @override
  String get signInUseRecovery => 'Använd en återställningskod';

  @override
  String get signOut => 'Logga ut';

  @override
  String get speaker => 'Högtalare';

  @override
  String get speechMakeTranscript => 'Transkribera';

  @override
  String get speechMakeTranscriptAgain => 'Transkribera igen';

  @override
  String get speechSummaryPending => 'Sammanfattningen skrivs.';

  @override
  String get speechSummaryTitle => 'Sammanfattning';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Ingen transkription: $reason';
  }

  @override
  String get speechTranscriptPending => 'Transkriptionen görs.';

  @override
  String get speechTranscriptSilent => 'Ingen talade i den.';

  @override
  String get speechTranscriptTitle => 'Transkription';

  @override
  String get statusActive => 'Aktivt';

  @override
  String get statusAvailable => 'Tillgänglig';

  @override
  String get statusAvailableDetail => 'Samtal ringer på alla dina enheter';

  @override
  String get statusAway => 'Borta';

  @override
  String get statusAwayDetail => 'Samtal ringer fortfarande, teamet ser att du är borta';

  @override
  String statusChange(String status) {
    return 'Din status: $status. Ändra status';
  }

  @override
  String get statusClear => 'Rensa status';

  @override
  String get statusCustomTime => 'Välj en tid';

  @override
  String get statusDnd => 'Stör ej';

  @override
  String get statusDndDetail => 'Samtal går till röstbrevlådan';

  @override
  String get statusDuration1h => '1 timme';

  @override
  String get statusDuration2h => '2 timmar';

  @override
  String get statusDuration30m => '30 minuter';

  @override
  String get statusDuration4h => '4 timmar';

  @override
  String get statusDuration8h => '8 timmar';

  @override
  String get statusNoRingDetail => 'Samtal ringer inte på dina enheter';

  @override
  String get statusRevertTo => 'Byt sedan tillbaka till';

  @override
  String get statusSave => 'Spara';

  @override
  String get statusTitle => 'Din status';

  @override
  String statusUntilShort(String time) {
    return 'till $time';
  }

  @override
  String get stayChannel => 'Anslutning';

  @override
  String get stayConnecting => 'Ansluter';

  @override
  String stayMissed(String time) {
    return 'NeoPBX var stoppat. Samtal har inte ringt sedan $time.';
  }

  @override
  String get stayOffline => 'Samtal ringer inte just nu';

  @override
  String get stayOpenAgain => 'Öppna NeoPBX för att ansluta igen.';

  @override
  String get stayReady => 'Redo för samtal';

  @override
  String get staySetting => 'Håll anslutningen för samtal';

  @override
  String get staySettingText =>
      'Appen har ingen push-tjänst, så den håller sig ansluten för att ringa även när den är stängd. Det drar batteri.';

  @override
  String staySystemsAway(String names) {
    return 'Inte ansluten till $names';
  }

  @override
  String get stepUpCode => 'Kod från din app';

  @override
  String get stepUpCodeHint => 'Eller en av dina återställningskoder.';

  @override
  String get stepUpCodeRequired => 'Ange koden.';

  @override
  String get stepUpConfirm => 'Bekräfta';

  @override
  String get stepUpFailed => 'Lösenordet eller koden är fel.';

  @override
  String get stepUpMessage => 'Den här ändringen kräver ditt lösenord igen.';

  @override
  String get stepUpPasskey => 'Använd en nyckel';

  @override
  String get stepUpPasskeyFailed => 'Det fungerade inte. En säkerhetsnyckel utan PIN behöver också ditt lösenord.';

  @override
  String get stepUpPassword => 'Ditt lösenord';

  @override
  String get stepUpPasswordRequired => 'Ange ditt lösenord.';

  @override
  String stepUpProvider(String name) {
    return 'Bekräfta hos $name att det är du. Det öppnas i din webbläsare, och sedan kommer du tillbaka till appen.';
  }

  @override
  String get stepUpProviderContinue => 'Fortsätt';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Ingen webbläsare på den här enheten kunde öppna $name. Installera eller aktivera en webbläsare och försök igen.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name bekräftade att det är du men sa inte när du loggade in, så NeoPBX kan inte godta det. En administratör måste låta $name skicka inloggningstiden.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name bad dig inte logga in igen och kunde därför inte bekräfta att det är du. Logga ut hos $name, logga in där igen och försök en gång till.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Du loggade in hos $name som någon annan. Logga in där som dig själv och försök igen.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name bekräftade inte att det är du. Inloggningen där avbröts eller nekades.';
  }

  @override
  String get stepUpProviderSignedOut => 'Du loggades ut under tiden. Logga in igen och gör ändringen en gång till.';

  @override
  String get stepUpProviderTooLate => 'Bekräftelsen tog för lång tid. Försök igen.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name går inte att nå just nu. Försök igen om en stund.';
  }

  @override
  String get stepUpTitle => 'Bekräfta att det är du';

  @override
  String get stop => 'Stoppa';

  @override
  String get systemsAdd => 'Lägg till ett telefonsystem';

  @override
  String systemsDetail(String name, String number) {
    return '$name, anknytning $number';
  }

  @override
  String get systemsHeading => 'Telefonsystem';

  @override
  String get systemsSignedOut => 'Utloggad';

  @override
  String get systemsTitle => 'Telefonsystem';

  @override
  String get tabsChat => 'Chatt';

  @override
  String get tabsContacts => 'Kontakter';

  @override
  String get tabsFax => 'Fax';

  @override
  String get tabsRecent => 'Senaste';

  @override
  String tabsRecentCount(String count) {
    return 'Senaste ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Senaste, $count missade';
  }

  @override
  String get tabsTeam => 'Team';

  @override
  String get tabsVoicemail => 'Röstbrevlåda';

  @override
  String get teamAllDepartments => 'Alla avdelningar';

  @override
  String get teamChatAction => 'Chatt';

  @override
  String get teamDepartment => 'Avdelning';

  @override
  String get teamEmptyText => 'Dina kollegor och deras status visas här.';

  @override
  String get teamEmptyTitle => 'Inga kollegor att visa';

  @override
  String get teamEveryone => 'Alla';

  @override
  String teamExtensionLine(String number) {
    return 'Anknytning $number';
  }

  @override
  String get teamFavourite => 'Favorit';

  @override
  String get teamFavouriteFailed => 'Det gick inte att spara favoriten. Försök igen.';

  @override
  String get teamFavourites => 'Favoriter';

  @override
  String get teamFavouritesOnly => 'Visa bara favoriter';

  @override
  String get teamLoadFailed => 'Kollegorna kunde inte läsas in.';

  @override
  String get teamNobodyMatches => 'Ingen i teamet matchar.';

  @override
  String get teamNumbers => 'Nummer';

  @override
  String get teamPresenceOffline => 'Offline';

  @override
  String get teamPresenceOnCall => 'I samtal';

  @override
  String get teamPresenceOnHold => 'Parkerat';

  @override
  String get teamPresenceRinging => 'Ringer';

  @override
  String get teamQueueBreak => 'På rast';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, ingen väntar';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count väntar';
  }

  @override
  String get teamSearch => 'Sök i teamet';

  @override
  String get teamStatusCustom1 => 'Lunch';

  @override
  String get teamStatusCustom2 => 'Tjänsteresa';

  @override
  String get teamStatusNote => 'Status';

  @override
  String get themeDark => 'Mörkt';

  @override
  String get themeLight => 'Ljust';

  @override
  String get today => 'I dag';

  @override
  String get undo => 'Ångra';

  @override
  String get updateAllow => 'Android frågar en gång om NeoPBX får installera sina egna uppdateringar.';

  @override
  String get updateAllowButton => 'Tillåt';

  @override
  String get updateBlocked => 'Telefonen tillåter inte uppdateringen. Fråga din administratör.';

  @override
  String get updateBusy => 'Inte under ett samtal eller medan ett fax är på väg. Försök igen efteråt.';

  @override
  String get updateByAdmin => 'Din administratör uppdaterar den här appen.';

  @override
  String updateDeveloper(String version) {
    return 'Android tog inte emot version $version: Google känner inte till utvecklaren än. Telefonens utvecklaralternativ kan tillåta sådana appar.';
  }

  @override
  String get updateInstall => 'Uppdatera';

  @override
  String get updateInstallText =>
      'NeoPBX stängs en stund. Samtal ringer igen direkt efteråt, även innan du öppnar appen.';

  @override
  String get updateLook => 'Sök efter uppdateringar';

  @override
  String get updateLooking => 'Söker efter uppdateringar…';

  @override
  String get updateNetwork =>
      'Android kunde inte kontrollera uppdateringen. Anslut telefonen till internet och försök igen.';

  @override
  String get updateNoPackage => 'Den nya versionen har inget paket för den här enheten.';

  @override
  String get updateNoSpace => 'Det finns inte tillräckligt med plats på telefonen för uppdateringen.';

  @override
  String get updateOtherApp => 'Appen som installerade NeoPBX uppdaterar det också.';

  @override
  String get updateOwnBuild => 'Den här kopian är inte gjord av NeoPBX och får därför inga uppdateringar därifrån.';

  @override
  String updateReady(String version) {
    return 'Version $version är klar.';
  }

  @override
  String get updateTitle => 'Uppdateringar';

  @override
  String get updateUpToDate => 'NeoPBX är uppdaterat.';

  @override
  String updateWaitsWifi(String version) {
    return 'Version $version är ute. Den hämtas när telefonen är på wifi.';
  }

  @override
  String get updateWifiOnly => 'Hämta bara via wifi';

  @override
  String get username => 'Användarnamn';

  @override
  String get voicemailAccessDenied => 'Du har inte behörighet att visa eller ändra den här röstbrevlådan.';

  @override
  String get voicemailActionFailed => 'Det fungerade inte. Försök igen.';

  @override
  String get voicemailActiveGreeting => 'Aktiv hälsning';

  @override
  String get voicemailAudioFailed => 'Inspelningen kunde inte spelas upp. Försök igen.';

  @override
  String get voicemailAudioOutput => 'Ljudutgång';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Ljudutgång: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Av: uppringare kan inte lämna meddelanden';

  @override
  String get voicemailBoxPicker => 'Röstbrevlåda';

  @override
  String get voicemailCallBack => 'Ring tillbaka';

  @override
  String get voicemailChatUnavailable => 'Kunde inte öppna chatten med den här kollegan.';

  @override
  String get voicemailColCaller => 'Uppringare';

  @override
  String get voicemailColLength => 'Längd';

  @override
  String get voicemailColReceived => 'Mottaget';

  @override
  String get voicemailDelete => 'Ta bort meddelandet';

  @override
  String get voicemailDeletedDone => 'Meddelandet har tagits bort.';

  @override
  String get voicemailDeliveryAttach => 'Ett mejl med inspelningen';

  @override
  String get voicemailDeliveryAttachDelete => 'Ett mejl med inspelningen, sedan tas den bort';

  @override
  String get voicemailDeliveryNone => 'Inget mejl';

  @override
  String get voicemailDeliveryNotify => 'Ett mejl med en länk';

  @override
  String get voicemailEarpiece => 'Hörlur';

  @override
  String get voicemailEmptyFiltered => 'Inget meddelande matchar filtret.';

  @override
  String get voicemailEmptyText => 'Meddelanden till dig och de brevlådor du får lyssna på visas här.';

  @override
  String get voicemailEmptyTitle => 'Inga meddelanden';

  @override
  String get voicemailFilterAll => 'Alla';

  @override
  String get voicemailFilterHeard => 'Avlyssnade';

  @override
  String get voicemailFilterNew => 'Nya';

  @override
  String get voicemailForward => 'Vidarebefordra';

  @override
  String get voicemailForwardHint => 'Röstbrevlådan får en kopia; den här behåller meddelandet.';

  @override
  String get voicemailForwardPick => 'Välj en röstbrevlåda';

  @override
  String get voicemailForwardTitle => 'Vidarebefordra meddelandet';

  @override
  String voicemailForwardedDone(String box) {
    return 'En kopia skickades till $box.';
  }

  @override
  String get voicemailGreetingBusy => 'I samtal';

  @override
  String get voicemailGreetingBusyHint => 'Spelas medan du är i ett annat samtal.';

  @override
  String get voicemailGreetingByPhone => 'Inspelad via telefon';

  @override
  String get voicemailGreetingDefault => 'Standardmeddelande';

  @override
  String get voicemailGreetingDelete => 'Ta bort hälsningen';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Ta bort hälsningen $greeting? Standardmeddelandet spelas igen.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Ta bort den här hälsningen?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'Hälsningen $greeting har tagits bort.';
  }

  @override
  String get voicemailGreetingName => 'Ditt namn';

  @override
  String get voicemailGreetingNameHint => 'Sägs i standardmeddelandet i stället för numret.';

  @override
  String get voicemailGreetingRecordedState => 'Inspelad';

  @override
  String get voicemailGreetingTemporary => 'Tillfällig';

  @override
  String get voicemailGreetingTemporaryHint =>
      'Spelas i stället för de andra medan den är påslagen, till exempel under semestern.';

  @override
  String get voicemailGreetingUnavailable => 'Inte tillgänglig';

  @override
  String get voicemailGreetingUnavailableHint => 'Spelas när ingen svarar eller ingen telefon är online.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'Hälsningen $greeting har sparats.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Uppladdad';

  @override
  String get voicemailGreetingsFailed => 'Hälsningarna kunde inte läsas in.';

  @override
  String get voicemailGroupAdmin => 'Röstbrevlåda';

  @override
  String get voicemailGroupMenu => 'Inringningsmeny';

  @override
  String get voicemailGroupMenuDesc =>
      'Slå *97 på en telefon, eller ring in utifrån och ange röstbrevlådan och dess PIN-kod.';

  @override
  String get voicemailGroupTemporary => 'Tillfällig hälsning';

  @override
  String get voicemailHeadphones => 'Hörlurar';

  @override
  String get voicemailLanguageDe => 'Tyska';

  @override
  String get voicemailLanguageDefault => 'Som avdelningen';

  @override
  String get voicemailLanguageEn => 'Engelska';

  @override
  String get voicemailListFailed => 'Meddelandena kunde inte läsas in.';

  @override
  String get voicemailListen => 'Lyssna';

  @override
  String get voicemailLoadFailed => 'Dina röstbrevlådor kunde inte läsas in.';

  @override
  String get voicemailLoadMore => 'Visa fler';

  @override
  String get voicemailLockedUntil => 'Spärrad efter felaktiga PIN-koder till';

  @override
  String get voicemailMailAddressInvalid => 'Ange en giltig e-postadress eller lämna fältet tomt.';

  @override
  String get voicemailMarkHeard => 'Markera som avlyssnat';

  @override
  String get voicemailMarkNew => 'Markera som nytt';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX behöver mikrofonen för att spela in en hälsning. Slå på Mikrofon för NeoPBX i telefonens inställningar och försök igen.';

  @override
  String voicemailNewCount(String count) {
    return '$count nya';
  }

  @override
  String get voicemailNoBox => 'Ditt konto har ingen anknytning och därför ingen röstbrevlåda.';

  @override
  String get voicemailNoForwardTargets => 'Ingen annan röstbrevlåda är tillgänglig att vidarebefordra till.';

  @override
  String get voicemailPause => 'Pausa';

  @override
  String get voicemailPinAgain => 'Samma PIN-kod igen';

  @override
  String get voicemailPinChange => 'Byt PIN-kod…';

  @override
  String get voicemailPinChoose => 'Välj en PIN-kod…';

  @override
  String get voicemailPinInvalid => 'Ange 4 till 12 siffror.';

  @override
  String get voicemailPinMismatch => 'De två PIN-koderna är inte likadana.';

  @override
  String get voicemailPinNew => 'Ny PIN-kod';

  @override
  String get voicemailPinRules =>
      'Bara siffror, minst fyra. Upprepade siffror, följder som 1234 och anknytningens nummer avvisas.';

  @override
  String get voicemailPinSave => 'Spara PIN-kod';

  @override
  String get voicemailPinSaved => 'PIN-koden har sparats.';

  @override
  String get voicemailPinSetHelp => 'Röstbrevlådan har en PIN-kod.';

  @override
  String get voicemailPinUnsetHelp => 'Utan PIN-kod öppnas röstbrevlådan bara från sina egna telefoner.';

  @override
  String get voicemailPlay => 'Spela upp';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Uppspelningshastighet: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Spela in igen';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'Spela in $greeting';
  }

  @override
  String get voicemailRecording => 'Spelar in';

  @override
  String get voicemailScrubPosition => 'Position i meddelandet';

  @override
  String get voicemailSelectMessage => 'Välj ett meddelande för att lyssna och läsa transkriberingen.';

  @override
  String get voicemailSetDelivery => 'Mejl om nya meddelanden';

  @override
  String get voicemailSetDeliveryHelp => 'Går till adressen nedan, annars till kontots adress.';

  @override
  String get voicemailSetEnabled => 'Uppringare kan lämna meddelanden';

  @override
  String get voicemailSetEnabledHelp => 'Av: ingen når röstbrevlådan och meddelandelampan förblir släckt.';

  @override
  String get voicemailSetLanguage => 'Språk för meddelandena';

  @override
  String get voicemailSetLanguageHelp => 'Det som uppringare och inringningsmenyn hör.';

  @override
  String get voicemailSetLocked => 'Spärr';

  @override
  String get voicemailSetMailAddress => 'Mejladress';

  @override
  String get voicemailSetMailAddressHelp => 'Tom: ditt kontos adress.';

  @override
  String get voicemailSetPin => 'PIN-kod';

  @override
  String get voicemailSetPlayCallerId => 'Säg vem som ringde före ett meddelande';

  @override
  String get voicemailSetPlayReceivedAt => 'Säg när ett meddelande kom';

  @override
  String get voicemailSetSkipPin => 'Ingen PIN-kod från mina egna telefoner';

  @override
  String get voicemailSetSkipPinHelp => '*97 på en av dina enheter öppnar röstbrevlådan direkt.';

  @override
  String get voicemailSetTakeUnanswered => 'Ta samtal som ingen svarar på';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'När ingen vidarekopplingsregel tar ett samtal som inte besvaras, är upptaget eller inte hittar någon telefon, hamnar det här.';

  @override
  String get voicemailSetTemporary => 'Spela den tillfälliga hälsningen';

  @override
  String get voicemailSetTemporaryHelp => 'Uppringare hör den i stället för de andra hälsningarna.';

  @override
  String get voicemailSetTemporaryMissing => 'Spela in eller ladda upp en tillfällig hälsning först.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'Röstbrevlådans inställningar har ändrats under tiden. Nu visas det som gäller; gör din ändring igen.';

  @override
  String get voicemailSettingsSaved => 'Röstbrevlådans inställningar har sparats.';

  @override
  String get voicemailStateHeard => 'Avlyssnat';

  @override
  String get voicemailStateNew => 'Nytt';

  @override
  String get voicemailTabGreetings => 'Hälsningar';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Röstbrevlåda, $count nya';
  }

  @override
  String get voicemailTabSettings => 'Inställningar';

  @override
  String get voicemailUnknownCaller => 'Okänd uppringare';

  @override
  String get voicemailUnlock => 'Avsluta spärren';

  @override
  String get voicemailUnlocked => 'Spärren har avslutats.';

  @override
  String get yesterday => 'I går';
}
