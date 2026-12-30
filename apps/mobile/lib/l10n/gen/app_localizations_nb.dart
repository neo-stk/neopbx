// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Norwegian Bokmål (`nb`).
class AppLocalizationsNb extends AppLocalizations {
  AppLocalizationsNb([String locale = 'nb']) : super(locale);

  @override
  String get addAddress => 'Adresse';

  @override
  String get addChecking => 'Sjekker adressen';

  @override
  String get addErrorAppTooOld => 'Appen er for gammel for telefonsystemet. Oppdater appen og prøv igjen.';

  @override
  String get addErrorCertificate => 'Sertifikatet for denne adressen er ikke gyldig, så appen kobler ikke til.';

  @override
  String get addErrorEmpty => 'Skriv adressen først.';

  @override
  String get addErrorHttp => 'Appen kobler til bare over https.';

  @override
  String get addErrorInvalid => 'Dette er ikke en adresse. Skriv den som pbx.example.com.';

  @override
  String get addErrorNetwork => 'Adressen kan ikke nås. Sjekk den og tilkoblingen.';

  @override
  String get addErrorNotNeopbx => 'Ingen NeoPBX svarer på denne adressen.';

  @override
  String get addErrorServerTooOld =>
      'Telefonsystemet er for gammelt for appen. Be administratoren din om å oppdatere det.';

  @override
  String get addText => 'Skriv adressen til telefonsystemet ditt. Administratoren din kan fortelle deg hva den er.';

  @override
  String get answer => 'Svar';

  @override
  String get askFirst => 'Spør først';

  @override
  String get audio => 'Lyd';

  @override
  String get backToCall => 'Tilbake til samtalen';

  @override
  String get barSettings => 'Innstillinger';

  @override
  String barSystem(String name) {
    return 'Telefonsystem: $name. Bytt';
  }

  @override
  String get call => 'Ring';

  @override
  String get callActionNotSent => 'Det gikk ikke gjennom. Serveren kan ikke nås.';

  @override
  String callAddBusy(String name) {
    return '$name er opptatt';
  }

  @override
  String callAddDeclined(String name) {
    return '$name avviste';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name svarte ikke';
  }

  @override
  String get callAddNow => 'Legg til i anropet';

  @override
  String get callAddPerson => 'Legg til person';

  @override
  String callAddRinging(String name) {
    return 'Ringer hos $name…';
  }

  @override
  String get callAddTitle => 'Legg til en person i anropet';

  @override
  String callAddUnavailable(String name) {
    return '$name kunne ikke nås';
  }

  @override
  String callAnd(String first, String second) {
    return '$first og $second';
  }

  @override
  String get callControls => 'Samtaleknapper';

  @override
  String callDoorCamera(String name) {
    return 'Kamera for $name';
  }

  @override
  String get callDoorNotOpened => 'Døren kunne ikke åpnes. Prøv igjen.';

  @override
  String get callDoorOpen => 'Åpne døren';

  @override
  String get callDoorOpened => 'Døren er åpnet';

  @override
  String callElsewhereOnDevice(String device) {
    return 'I en samtale på $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'Samtalen kunne ikke tas over. Den blir på $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Ta den her';

  @override
  String get callElsewhereTaking => 'Tar over samtalen…';

  @override
  String get callEmergencyMayNotBeOut =>
      'Nødanropet har kanskje ikke gått ut. Bruk en annen telefon hvis du kan. Prøver fortsatt.';

  @override
  String get callEmergencyNotPlaced => 'Nødanropet gikk ikke ut. Bruk en annen telefon.';

  @override
  String get callEmergencyOpen => 'Åpne telefonappen';

  @override
  String get callEmergencyText => 'Nødnumre ringes alltid gjennom telefonens egen telefonapp, aldri gjennom NeoPBX.';

  @override
  String get callEmergencyThroughPbx => 'Denne enheten har ingen ringeapp, så nødanropet går gjennom NeoPBX.';

  @override
  String get callEmergencyTitle => 'Nødanrop';

  @override
  String get callEmergencyUsePhone => 'Nødanropet har ikke gått ut ennå. Bruk en annen telefon hvis du kan.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Venter på forbindelsen, $seconds s igjen';
  }

  @override
  String get callEndAnsweredElsewhere => 'Besvart på en annen enhet.';

  @override
  String get callEndBusy => 'Linjen var opptatt.';

  @override
  String get callEndDeclined => 'Samtalen ble avvist.';

  @override
  String get callEndFailed => 'Samtalen mislyktes.';

  @override
  String get callEndLocal => 'Du avsluttet samtalen.';

  @override
  String get callEndMicrophone => 'Samtalen trenger en mikrofon.';

  @override
  String get callEndMoved => 'Flyttet til en annen enhet';

  @override
  String get callEndNetwork => 'Forbindelsen ble brutt.';

  @override
  String get callEndNoAnswer => 'Ingen svarte.';

  @override
  String get callEndNotFound => 'Dette nummeret finnes ikke.';

  @override
  String get callEndRemote => 'Den andre parten la på.';

  @override
  String get callEndTransferred => 'Samtalen ble satt over.';

  @override
  String get callEndUnavailable => 'Ingen kunne nås.';

  @override
  String get callErrorDeviceLimit =>
      'Du bruker allerede så mange enheter som du har lov til. Fjern én under Dine enheter i innstillingene.';

  @override
  String get callErrorNetwork => 'Serveren kan ikke nås.';

  @override
  String get callErrorNoExtension => 'Kontoen din har ikke noe internnummer ennå. Be en administrator om et.';

  @override
  String get callErrorRegistrationRefused => 'Telefonsentralen avviste påloggingen.';

  @override
  String get callErrorSignedOut => 'Du ble logget ut. Logg på igjen for å ta imot samtaler.';

  @override
  String callFaxIn(String box) {
    return 'Innkommende faks, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Utgående faks, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Side $page';
  }

  @override
  String get callFaxTaken => 'Faksen går til faksboksen din.';

  @override
  String get callFindColleague => 'Finn en kollega';

  @override
  String get callHandOver => 'Overlever';

  @override
  String callHandOverTo(String name, String target) {
    return 'Overlever $name til $target';
  }

  @override
  String get callHangUp => 'Legg på';

  @override
  String get callHangupDropped =>
      'Lagt på her, men påleggingen kom ikke frem til serveren: den andre parten kan fortsatt være tilkoblet.';

  @override
  String get callHangupNotSent =>
      'Lagt på her, men den andre parten kan fortsatt være tilkoblet. Påleggingen sendes så snart serveren er tilbake.';

  @override
  String get callHangupSent => 'Påleggingen kom frem til serveren.';

  @override
  String get callHereNow => 'Dette anropet er her nå';

  @override
  String get callHoldAnswer => 'Parker og svar';

  @override
  String callIncomingFrom(String name) {
    return 'Innkommende anrop fra $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Innkommende på $line';
  }

  @override
  String get callJoin => 'Slå sammen';

  @override
  String get callKeyOffOnHold => 'Virker når du fortsetter samtalen';

  @override
  String get callKeyOffReconnecting => 'Virker igjen når samtalen er tilbake';

  @override
  String get callKeyOffTwoCalls => 'Virker med én samtale: slå sammen eller avslutt den andre først';

  @override
  String get callKeyOffUntilAnswered => 'Virker når samtalen er besvart';

  @override
  String get callKeyUnconfirmed => 'Tastetrykket ditt har kanskje ikke kommet frem.';

  @override
  String callMicChanged(String name) {
    return 'Mikrofonen er byttet til $name';
  }

  @override
  String get callMicChangedUnnamed => 'Mikrofonen er byttet til datamaskinens standard';

  @override
  String get callMicMissing => 'Mikrofonen din er av: den andre parten hører deg ikke.';

  @override
  String get callMicOpen => 'Åpne telefonens innstillinger';

  @override
  String get callMicText =>
      'NeoPBX trenger mikrofonen for å ringe og ta imot anrop. Slå på Mikrofon for NeoPBX i telefonens innstillinger, og kom så tilbake.';

  @override
  String get callMicTitle => 'Tillat mikrofonen';

  @override
  String get callMicTurnOn => 'Slå på mikrofonen';

  @override
  String get callMove => 'Flytt dette anropet';

  @override
  String get callMoveBack => 'Flytt tilbake til denne telefonen';

  @override
  String get callMoveCall => 'Flytt anropet';

  @override
  String callMoveDone(String device) {
    return 'Samtalen er flyttet til $device.';
  }

  @override
  String get callMoveFailed => 'Samtalen kunne ikke flyttes. Den blir her.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device er opptatt. Samtalen blir her.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device avviste. Samtalen blir her.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device svarte ikke. Samtalen blir her.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Ingen trykket 1 på $device. Samtalen blir her.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device kan ikke nås. Samtalen blir her.';
  }

  @override
  String get callMoveMobile => 'Mobilen min';

  @override
  String get callMoveNone => 'Ingen av de andre enhetene dine er tilkoblet.';

  @override
  String callMoveRinging(String device) {
    return 'Ringer på $device…';
  }

  @override
  String get callNoise => 'Støydemping';

  @override
  String callNowOn(String device) {
    return 'Nå på $device';
  }

  @override
  String callOnHold(String time) {
    return 'Parkert $time';
  }

  @override
  String get callPermAllow => 'Tillat';

  @override
  String get callPermBluetoothReason => 'NeoPBX trenger Bluetooth-tilgang for å sende anrop til hodesettet ditt.';

  @override
  String get callPermMicReason => 'NeoPBX trenger mikrofonen slik at den andre personen kan høre deg.';

  @override
  String get callPermNotificationsReason => 'NeoPBX trenger varsler for å vise innkommende anrop når skjermen er låst.';

  @override
  String get callQualityFair => 'Middels forbindelse';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Dårlig forbindelse';

  @override
  String get callQualityReasonJitter => 'ujevn forsinkelse (jitter)';

  @override
  String get callQualityReasonLatency => 'lang forsinkelse';

  @override
  String get callQualityReasonNoAudio => 'ingen lyd kommer frem';

  @override
  String get callQualityReasonPacketLoss => 'høyt pakketap';

  @override
  String callReconnecting(String seconds) {
    return 'Kobler til igjen, $seconds s';
  }

  @override
  String get callReply => 'Svar med en melding';

  @override
  String get callReplyBusy => 'Jeg er i et annet anrop. Legg gjerne igjen en melding.';

  @override
  String get callReplyChat => 'Kan du sende meg en chatmelding?';

  @override
  String get callReplyLater => 'Jeg ringer deg tilbake om noen minutter.';

  @override
  String get callReplyOwn => 'Eller skriv din egen';

  @override
  String get callReplySend => 'Send og avvis';

  @override
  String callReplyTitle(String name) {
    return 'Svar $name';
  }

  @override
  String get callResume => 'Gjenoppta';

  @override
  String get callRouteCar => 'Billyd';

  @override
  String get callRouteWired => 'Kablet hodesett';

  @override
  String get callSecondCall => 'Andre anrop';

  @override
  String get callSendNow => 'Sett over nå';

  @override
  String get callSendVoicemail => 'Send til talepost';

  @override
  String get callStateConnecting => 'Kobler til';

  @override
  String get callStateDialing => 'Ringer opp';

  @override
  String get callStateRemoteHeld => 'Satt på vent av den andre parten';

  @override
  String get callStateRingingOut => 'Ringer';

  @override
  String get callSwap => 'Bytt';

  @override
  String get callSystemInCall => 'I en samtale';

  @override
  String get callSystemIncoming => 'Innkommende anrop';

  @override
  String get callSystemIncomingVideo => 'Innkommende videoanrop';

  @override
  String get callSystemMuted => 'Dempet';

  @override
  String get callSystemOnHold => 'På vent';

  @override
  String get callSystemOnHoldMuted => 'På vent, dempet';

  @override
  String get callTakeFax => 'Ta imot som faks';

  @override
  String get callTonesSent => 'Sendte toner';

  @override
  String get callTransfer => 'Sett over';

  @override
  String callTransferDone(String name, String target) {
    return '$name er nå hos $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'Setter $name over til $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Sett over $name';
  }

  @override
  String get callVideo => 'Video';

  @override
  String get callWeak => 'Svak forbindelse';

  @override
  String get callWeakDelay => 'Svak tilkobling: stemmen din kommer fram sent';

  @override
  String get callWeakNote => 'Svak forbindelse: nettverket ditt mister lyd';

  @override
  String callWith(String name) {
    return 'Anrop med $name';
  }

  @override
  String get cancel => 'Avbryt';

  @override
  String get carAddPerson => 'Legg til noen';

  @override
  String get carAddTo => 'Legg til i samtalen';

  @override
  String get carAnswer => 'Svar';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Ledig';

  @override
  String get carAway => 'Borte';

  @override
  String get carCall => 'Ring';

  @override
  String get carCallBack => 'Ring tilbake';

  @override
  String carCalledLine(String line) {
    return 'Ringte $line';
  }

  @override
  String get carCalling => 'Ringer opp';

  @override
  String get carContacts => 'Kontakter';

  @override
  String get carDecline => 'Avvis';

  @override
  String get carDelete => 'Slett';

  @override
  String get carDiscordChannels => 'Discord-kanaler';

  @override
  String get carDoNotDisturb => 'Ikke forstyrr';

  @override
  String get carEmptyRoom => 'Ingen i rommet';

  @override
  String get carFavourites => 'Favoritter';

  @override
  String get carHangUp => 'Legg på';

  @override
  String carHeldCall(String name) {
    return '$name, på vent';
  }

  @override
  String get carHold => 'Sett på vent';

  @override
  String get carInUse => 'I bruk';

  @override
  String get carIncoming => 'Innkommende';

  @override
  String get carIncomingCall => 'Innkommende anrop';

  @override
  String get carLockedText => 'Lås opp NeoPBX når du har parkert.';

  @override
  String get carLockedTitle => 'NeoPBX er låst';

  @override
  String get carLoggedIn => 'Pålogget';

  @override
  String get carLoggedOut => 'Avlogget';

  @override
  String get carMarkHeard => 'Merk som hørt';

  @override
  String get carMarkNew => 'Merk som ny';

  @override
  String get carMeetingLocked => 'Låst';

  @override
  String get carMeetings => 'Møter og rom';

  @override
  String get carMicrophoneText => 'NeoPBX får ikke bruke mikrofonen. Tillat det i innstillingene når du har parkert.';

  @override
  String get carMissed => 'Tapte';

  @override
  String get carMore => 'Mer';

  @override
  String get carMute => 'Demp';

  @override
  String get carMuted => 'Dempet';

  @override
  String get carNeedsPin => 'Krever en PIN-kode';

  @override
  String get carNewMessage => 'Ny';

  @override
  String get carNoCalls => 'Ingen anrop ennå';

  @override
  String get carNoColleagues => 'Ingen kolleger';

  @override
  String get carNoContacts => 'Ingen kontakter';

  @override
  String get carNoFavourites => 'Ingen favoritter ennå';

  @override
  String get carNoMeetings => 'Ingen møter i dag';

  @override
  String get carNoNumber => 'Ikke noe nummer';

  @override
  String get carNoPhoneOnline => 'Ingen telefon pålogget';

  @override
  String get carNoQueues => 'Du er ikke i noen kø';

  @override
  String get carNoVoicemail => 'Ingen talemeldinger';

  @override
  String get carNotByPhone => 'Ikke via telefon';

  @override
  String get carOffline => 'Frakoblet';

  @override
  String get carOfflineText => 'Ikke noe nettverk. NeoPBX kobler til igjen av seg selv.';

  @override
  String get carOnCall => 'I en samtale';

  @override
  String get carOnHold => 'På vent';

  @override
  String get carOtherCalls => 'Andre anrop';

  @override
  String get carOutgoing => 'Utgående';

  @override
  String carPeopleInRoom(String count) {
    return '$count i rommet';
  }

  @override
  String get carPhoneSystem => 'Telefonsentral';

  @override
  String get carPlay => 'Spill av';

  @override
  String get carQueues => 'Køer';

  @override
  String get carRecent => 'Siste';

  @override
  String get carReconnecting => 'Kobler til igjen';

  @override
  String get carResume => 'Gjenoppta';

  @override
  String get carRinging => 'Ringer';

  @override
  String get carRooms => 'Konferanserom';

  @override
  String get carRunningNow => 'Pågår nå';

  @override
  String get carSignedOutText => 'Logg på NeoPBX når du har parkert.';

  @override
  String get carSignedOutTitle => 'Ikke pålogget';

  @override
  String carStartsAt(String time) {
    return 'Starter kl. $time';
  }

  @override
  String get carStatus => 'Status';

  @override
  String get carStop => 'Stopp';

  @override
  String get carSwap => 'Bytt';

  @override
  String get carTalking => 'I samtale';

  @override
  String get carTeam => 'Team';

  @override
  String get carToday => 'I dag';

  @override
  String get carTransfer => 'Sett over';

  @override
  String get carTransferTo => 'Sett over til';

  @override
  String get carUnmute => 'Slå på lyden';

  @override
  String get carUnreachableText => 'Telefonsentralen svarer ikke. NeoPBX prøver igjen av seg selv.';

  @override
  String get carVoicemail => 'Talepost';

  @override
  String carWaiting(String count) {
    return '$count venter';
  }

  @override
  String get carYourRoom => 'Ditt rom';

  @override
  String get chatActionFailed => 'Det gikk ikke. Prøv igjen.';

  @override
  String get chatAddMember => 'Legg til';

  @override
  String get chatAddPeople => 'Legg til personer';

  @override
  String get chatAttach => 'Legg ved filer';

  @override
  String get chatAttachedFiles => 'Vedlagte filer';

  @override
  String get chatBackToList => 'Tilbake til samtalene';

  @override
  String get chatCameraOff =>
      'Kameraet er slått av for NeoPBX. Slå på Kamera for NeoPBX i telefonens innstillinger, og prøv igjen.';

  @override
  String get chatCameraUnavailable => 'Ingen kamera er tilgjengelig på denne enheten.';

  @override
  String get chatCancelEdit => 'Avslutt redigering';

  @override
  String get chatCancelReply => 'Avslutt svar';

  @override
  String get chatChooseFile => 'Velg en fil';

  @override
  String get chatChooseMembers => 'Velg medlemmene';

  @override
  String get chatChoosePerson => 'Velg en person';

  @override
  String get chatChoosePhoto => 'Velg et bilde';

  @override
  String get chatClose => 'Merk som behandlet';

  @override
  String get chatCloseText => 'Den forsvinner fra de åpne listene. En ny melding fra personen starter en ny samtale.';

  @override
  String chatCloseTitle(String title) {
    return 'Merke $title som behandlet?';
  }

  @override
  String get chatClosedDone => 'Samtalen ble merket som behandlet.';

  @override
  String get chatClosedNotice => 'Denne samtalen er behandlet. Åpne den igjen for å svare.';

  @override
  String get chatContactOptedOut => 'Vil ikke ha meldinger (STOP)';

  @override
  String get chatConversationActions => 'Samtalehandlinger';

  @override
  String get chatConversations => 'Samtaler';

  @override
  String get chatCopied => 'Kopiert til utklippstavlen';

  @override
  String get chatCopy => 'Kopier';

  @override
  String get chatDayToday => 'I dag';

  @override
  String get chatDayYesterday => 'I går';

  @override
  String get chatDecline => 'Avslå';

  @override
  String get chatDelete => 'Slett';

  @override
  String get chatDeleteMessage => 'Slett melding';

  @override
  String get chatDeleteMessageText => 'Alle i samtalen ser at en melding ble slettet. Teksten og filene er borte.';

  @override
  String get chatDeleteMessageTitle => 'Slette denne meldingen?';

  @override
  String get chatDeleteText => 'Alle meldinger og filer i samtalen slettes for alle.';

  @override
  String chatDeleteTitle(String title) {
    return 'Slette $title?';
  }

  @override
  String get chatDeliveryDelivered => 'Levert';

  @override
  String get chatDeliveryFailed => 'Ikke levert';

  @override
  String get chatDeliveryQueued => 'Venter på utsending';

  @override
  String get chatDeliverySent => 'Sendt';

  @override
  String get chatDepartment => 'Avdeling';

  @override
  String get chatDepartmentConversation => 'Alle i avdelingen';

  @override
  String chatDraftPrefix(String text) {
    return 'Utkast: $text';
  }

  @override
  String get chatEdit => 'Rediger';

  @override
  String get chatEdited => 'endret';

  @override
  String get chatEditing => 'Redigerer meldingen din';

  @override
  String get chatEmptyText => 'Chatter med kollegene dine og meldinger utenfra vises her.';

  @override
  String get chatEmptyTitle => 'Ingen samtaler ennå';

  @override
  String get chatExtension => 'Internnummer';

  @override
  String get chatFileOpenFailed => 'Filen kunne ikke åpnes.';

  @override
  String chatFileTooLarge(String max) {
    return 'Filen er større enn $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Denne filtypen er ikke tillatt.';

  @override
  String chatFilesCount(String count) {
    return 'Filer: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Høyst $max filer per melding.';
  }

  @override
  String get chatForbidden => 'Du har ikke tillatelse til dette.';

  @override
  String get chatGroupTitle => 'Navn på gruppen';

  @override
  String get chatLeave => 'Forlat';

  @override
  String get chatLeaveText => 'Du ser ikke lenger gruppen og meldingene i den.';

  @override
  String chatLeaveTitle(String title) {
    return 'Forlate $title?';
  }

  @override
  String get chatLinkOpenFailed => 'Lenken kunne ikke åpnes.';

  @override
  String get chatLoadFailed => 'Chatten kunne ikke lastes inn.';

  @override
  String get chatLoadOlder => 'Last inn eldre meldinger';

  @override
  String get chatLoadingConversations => 'Laster samtaler.';

  @override
  String get chatLoadingMembers => 'Laster medlemmer.';

  @override
  String get chatLoadingMessages => 'Laster meldinger.';

  @override
  String get chatLoadingPeople => 'Laster personer.';

  @override
  String chatLost(String title) {
    return 'Du ser ikke lenger samtalen $title.';
  }

  @override
  String get chatMakeAdmin => 'Gjør til administrator';

  @override
  String get chatMakeMember => 'Gjør til medlem';

  @override
  String get chatMakeOwner => 'Overfør gruppen';

  @override
  String chatMemberActions(String name) {
    return 'Handlinger for $name';
  }

  @override
  String get chatMembers => 'Medlemmer';

  @override
  String chatMembersCount(String count) {
    return 'Medlemmer: $count';
  }

  @override
  String get chatMembersFailed => 'Medlemmene kunne ikke lastes inn.';

  @override
  String chatMembersTitle(String title) {
    return 'Medlemmer i $title';
  }

  @override
  String get chatMessageActions => 'Meldingshandlinger';

  @override
  String get chatMessageDeleted => 'Denne meldingen ble slettet.';

  @override
  String chatMessageTo(String title) {
    return 'Melding til $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Meldinger med $title';
  }

  @override
  String get chatMessagesMatching => 'Meldinger';

  @override
  String get chatMute => 'Demp';

  @override
  String get chatMuted => 'Dempet. Du hører bare fra den når en melding nevner deg.';

  @override
  String get chatNew => 'Ny samtale';

  @override
  String get chatNewDirect => 'Én person';

  @override
  String get chatNewGroup => 'En gruppe';

  @override
  String get chatNewKind => 'Samtale med';

  @override
  String get chatNewMessage => 'Ny melding';

  @override
  String chatNewMessageFrom(String name) {
    return 'Ny melding fra $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Ny samtale';

  @override
  String get chatNoConversation => 'Ingen samtale åpen';

  @override
  String get chatNoConversationsFiltered => 'Ingen samtaler passer.';

  @override
  String get chatNoMembers => 'Ingen medlemmer.';

  @override
  String get chatNoMessages => 'Ingen meldinger ennå. Skriv den første.';

  @override
  String get chatNoPeople => 'Det er ingen du kan chatte med ennå.';

  @override
  String get chatNoPeopleFound => 'Ingen passer.';

  @override
  String get chatNoPermission => 'Du har ikke tillatelse til dette. Spør en administrator.';

  @override
  String get chatNoSmsNumbers => 'Ingen av numrene dine mottar SMS ennå.';

  @override
  String get chatNotificationChannel => 'Chatmeldinger';

  @override
  String get chatNotificationMarkRead => 'Merk som lest';

  @override
  String get chatNotificationReply => 'Svar';

  @override
  String get chatNotificationReplyHint => 'Skriv et svar';

  @override
  String get chatNumbersFailed => 'SMS-numrene kunne ikke lastes inn.';

  @override
  String chatOfferedTo(String name) {
    return 'tilbudt $name';
  }

  @override
  String get chatOfferedToYou => 'tilbudt deg';

  @override
  String get chatOffline => 'Offline';

  @override
  String get chatOfflineQueued => 'Venter på tilkobling';

  @override
  String get chatOnline => 'Online';

  @override
  String get chatOpen => 'Åpne';

  @override
  String get chatOpenFile => 'Åpne fil';

  @override
  String get chatPeopleFailed => 'Personene kunne ikke lastes inn.';

  @override
  String chatPersonInfo(String name) {
    return 'Detaljer for $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Posisjonsdata kunne ikke fjernes fra dette bildet. Lagre det som JPEG eller PNG, eller bruk $chooseFile.';
  }

  @override
  String get chatPick => 'Velg en samtale i listen.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Hurtigsvar';

  @override
  String get chatReadOnlyNotice => 'Ta over samtalen for å svare.';

  @override
  String chatRemoveFile(String name) {
    return 'Fjern $name';
  }

  @override
  String get chatRemoveMember => 'Fjern';

  @override
  String get chatRemoveMemberText => 'Vedkommende ser ikke lenger gruppen og meldingene i den.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'Fjerne $name?';
  }

  @override
  String get chatRename => 'Gi nytt navn';

  @override
  String get chatRenameTitle => 'Gi gruppen nytt navn';

  @override
  String get chatReopen => 'Åpne igjen';

  @override
  String get chatReply => 'Svar';

  @override
  String chatReplyingTo(String name) {
    return 'Svarer til $name';
  }

  @override
  String get chatRetry => 'Prøv igjen';

  @override
  String get chatRoleAdmin => 'Administrator';

  @override
  String get chatRoleMember => 'Medlem';

  @override
  String get chatRoleOwner => 'Eier';

  @override
  String get chatSaveEdit => 'Lagre';

  @override
  String get chatSaveFile => 'Lagre fil';

  @override
  String get chatSearchConversations => 'Søk i samtaler';

  @override
  String get chatSearchPeople => 'Søk etter personer';

  @override
  String get chatSeen => 'Sett';

  @override
  String get chatSend => 'Send';

  @override
  String get chatSendFailed => 'Meldingen kunne ikke sendes.';

  @override
  String get chatSending => 'Sender';

  @override
  String get chatShowAll => 'Alle';

  @override
  String get chatShowClosed => 'Avsluttet';

  @override
  String get chatShowExternal => 'Kunder';

  @override
  String get chatShowLabel => 'Vis';

  @override
  String get chatShowMine => 'Mine';

  @override
  String get chatShowTeam => 'Team';

  @override
  String get chatShowWaiting => 'Venter';

  @override
  String get chatSignedOut => 'Logg inn igjen for å lese og sende meldinger.';

  @override
  String get chatSmsFirstMessage => 'Første melding';

  @override
  String get chatSmsFrom => 'Send fra';

  @override
  String get chatSmsTo => 'Til nummer';

  @override
  String get chatSmsToHint => 'Slik du slår det, for eksempel 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS til $number';
  }

  @override
  String get chatSomeone => 'Noen';

  @override
  String get chatStart => 'Start';

  @override
  String get chatStartFailed => 'Samtalen kunne ikke startes.';

  @override
  String get chatStateActive => 'Overtatt';

  @override
  String get chatStateClosed => 'Avsluttet';

  @override
  String get chatStateWaiting => 'Venter';

  @override
  String chatSystemClosed(String name) {
    return '$name merket samtalen som behandlet.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Lukket etter $days dager uten melding.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name vil ha meldinger igjen.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name ba om å ikke få flere meldinger.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name startet gruppen $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name ga gruppen nytt navn: $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name la til $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name forlot gruppen.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name fjernet $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name gjorde $member til administrator.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name gjorde $member til medlem.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name overførte gruppen til $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name åpnet samtalen igjen.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name tok over samtalen.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name sendte samtalen tilbake til $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name sendte samtalen videre til $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'En medarbeider avsluttet den besøkendes chat.';

  @override
  String get chatSystemVisitorLeft => 'Den besøkende forlot chatten.';

  @override
  String get chatSystemVisitorMissed => 'Ingen svarte i tide. Den besøkende ble bedt om å legge igjen en melding.';

  @override
  String get chatSystemVisitorOfflineMessage => 'Den besøkende la igjen en melding mens ingen var tilgjengelig.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Ta over';

  @override
  String get chatTakePhoto => 'Ta et bilde';

  @override
  String chatTakenBy(String name) {
    return 'hos $name';
  }

  @override
  String get chatTeamArchived => 'Arkivert til et sikkerhetskopimål';

  @override
  String chatTooLong(String max) {
    return 'Meldingen er lengre enn $max tegn.';
  }

  @override
  String get chatTranscriptHint => 'La feltet stå tomt for å ikke sende e-post.';

  @override
  String get chatTranscriptTo => 'Send samtaleloggen på e-post til';

  @override
  String get chatTransfer => 'Send videre';

  @override
  String chatTransferBack(String name) {
    return 'Tilbake til $name, der den første som svarer tar den';
  }

  @override
  String get chatTransferFailed => 'Samtalen kunne ikke sendes videre.';

  @override
  String chatTransferTitle(String title) {
    return 'Send $title videre';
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
  String get chatUnmute => 'Opphev demping';

  @override
  String get chatUploadFailed => 'Filen kunne ikke lastes opp.';

  @override
  String chatUploading(String percent) {
    return 'Laster opp, $percent %';
  }

  @override
  String get chatWriteMessage => 'Skriv en melding';

  @override
  String get chatYou => 'Du';

  @override
  String chatYouNamed(String name) {
    return '$name (deg)';
  }

  @override
  String get close => 'Lukk';

  @override
  String get commonBack => 'Tilbake';

  @override
  String get commonContinue => 'Fortsett';

  @override
  String get commonCopied => 'Kopiert til utklippstavlen';

  @override
  String get commonDone => 'Ferdig';

  @override
  String get commonLoading => 'Laster inn...';

  @override
  String get commonNobodyMatches => 'Ingen passer.';

  @override
  String get commonNone => 'Ingen';

  @override
  String get commonOff => 'Av';

  @override
  String get commonOn => 'På';

  @override
  String get commonReadOnlyPage => 'Du kan se denne siden, men ikke endre den.';

  @override
  String get commonRefresh => 'Oppdater';

  @override
  String get commonRetry => 'Prøv igjen';

  @override
  String get commonToday => 'I dag';

  @override
  String get commonYesterday => 'I går';

  @override
  String get contactKindFax => 'Faks';

  @override
  String get contactKindHome => 'Privat';

  @override
  String get contactKindMobile => 'Mobil';

  @override
  String get contactKindOther => 'Annet';

  @override
  String get contactKindWork => 'Arbeid';

  @override
  String get contactsCompany => 'Firma';

  @override
  String get contactsEmail => 'E-post';

  @override
  String get contactsEmptyText => 'Kontakter fra telefonsystemets telefonbok vises her.';

  @override
  String get contactsEmptyTitle => 'Ingen kontakter ennå';

  @override
  String get contactsLoadFailed => 'Telefonboken kunne ikke lastes inn.';

  @override
  String contactsMoreThanShown(String count) {
    return 'De første $count vises. Søk for å finne de andre.';
  }

  @override
  String get contactsNoMatch => 'Ingenting passer til søket.';

  @override
  String get contactsNotFound => 'Kontakten ble ikke funnet';

  @override
  String get contactsOnPhone => 'På denne telefonen';

  @override
  String get contactsPermissionAllow => 'Tillat kontakter';

  @override
  String get contactsPermissionDeniedText =>
      'Tilgang til kontakter er slått av i telefonens innstillinger. Kontakter blir på denne enheten og lastes aldri opp.';

  @override
  String get contactsPermissionText =>
      'NeoPBX leser telefonens kontakter kun på denne enheten og laster dem aldri opp.';

  @override
  String get contactsPermissionTitle => 'Kontakter på denne telefonen';

  @override
  String get contactsPersonal => 'Personlig';

  @override
  String get contactsPhoneEmptyText => 'Kontakter med telefonnummer i telefonens adressebok vises her.';

  @override
  String get contactsPhoneEmptyTitle => 'Ingen kontakter på denne telefonen';

  @override
  String get contactsPhonebook => 'Telefonkatalog';

  @override
  String get contactsSearch => 'Søk i kontakter';

  @override
  String get contactsSourceCompany => 'Firmatelefonbok';

  @override
  String get contactsSourcePersonal => 'Personlig telefonbok';

  @override
  String get dayFriday => 'Fredag';

  @override
  String get dayMonday => 'Mandag';

  @override
  String get daySaturday => 'Lørdag';

  @override
  String get daySunday => 'Søndag';

  @override
  String get dayThursday => 'Torsdag';

  @override
  String get dayTuesday => 'Tirsdag';

  @override
  String get dayWednesday => 'Onsdag';

  @override
  String get decline => 'Avvis';

  @override
  String get deleteLabel => 'Slett';

  @override
  String get desktopAppLockHint =>
      'Låser åpning av appen med Windows Hello, Touch ID eller datamaskinens passord. Innkommende anrop og varsler vises fortsatt.';

  @override
  String get desktopAppLockUnavailable => 'Sett opp Windows Hello eller Touch ID på denne datamaskinen først.';

  @override
  String get desktopCallPageAnswered => 'Når jeg svarer';

  @override
  String desktopCallPageHint(String number) {
    return 'En nettadresse med $number der innringerens nummer skal stå, for eksempel et søk i kundesystemet ditt. La feltet stå tomt for å ikke åpne noe.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Skriv en nettadresse som begynner med https:// og inneholder $number én gang.';
  }

  @override
  String get desktopCallPageRinging => 'Når det ringer';

  @override
  String get desktopCallPageTitle => 'Side for innkommende anrop';

  @override
  String get desktopClearSearch => 'Tøm søket';

  @override
  String get desktopCloseToTray => 'Fortsett å kjøre etter lukking';

  @override
  String get desktopDock => 'Dokk';

  @override
  String get desktopDockMainScreen => 'Hovedskjerm';

  @override
  String desktopDockScreen(String number) {
    return 'Skjerm $number';
  }

  @override
  String get desktopDockToEdge => 'Dokk til skjermkanten';

  @override
  String get desktopDockWhere => 'Hvor skal NeoPBX dokkes?';

  @override
  String get desktopDockWhereText =>
      'Andre skjermer begynner på begge sider av denne skjermen. Velg en skjerm og en kant.';

  @override
  String get desktopEnrolAccountNote =>
      'Sørg for at du stoler på dette telefonsystemet før du fortsetter. Det logger denne datamaskinen på kontoen som laget koden.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Denne datamaskinen har allerede $account på dette telefonsystemet. Hvis du fortsetter, erstattes den påloggingen.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Utskrifter venter i utskriftskøen til du åpner NeoPBX.';

  @override
  String get desktopFaxBackgroundSwitch => 'Åpne NeoPBX når noe skrives ut';

  @override
  String get desktopFaxNotSaved => 'Skriverinnstillingene kunne ikke lagres. Sett opp skriveren på nytt.';

  @override
  String get desktopFaxPopupAdd => 'Legg til sider';

  @override
  String get desktopFaxPopupAnother => 'En ny utskrift har kommet';

  @override
  String get desktopFaxPopupCancelled => 'Utskriften ble avbrutt.';

  @override
  String get desktopFaxPopupMore => 'Flere valg';

  @override
  String get desktopFaxPopupNotAllowed => 'Denne kontoen kan ikke sende fakser. Ingenting ble sendt.';

  @override
  String get desktopFaxPopupPrintout => 'Utskrift';

  @override
  String get desktopFaxPopupReceiving => 'Tar imot utskriften';

  @override
  String get desktopFaxPopupWaitingServer => 'Venter på telefonsystemet.';

  @override
  String get desktopFaxPreviewReadyOff => 'Utskrifter vises omtrent ett sekund senere.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Hold forhåndsvisningen av faks klar';

  @override
  String get desktopFaxPrintoutsLostOne => '1 utskrift gikk tapt da NeoPBX ble lukket. Skriv den ut igjen.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return '$count utskrifter gikk tapt da NeoPBX ble lukket. Skriv dem ut igjen.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 utskrift venter';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count utskrifter venter';
  }

  @override
  String get desktopFaxQuitBack => 'Gå tilbake';

  @override
  String get desktopFaxQuitDiscard => 'Avslutt og forkast';

  @override
  String get desktopFaxQuitUnknown =>
      'Det kan være utskrifter i kø. Gå tilbake og sjekk skriveren, eller avslutt og forkast dem.';

  @override
  String get desktopFaxQuitWaitingOne => '1 utskrift venter og blir forkastet.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count utskrifter venter og blir forkastet.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'En utskrift fra en annen konto ble fjernet. NeoPBX Fax tar bare imot utskrifter fra kontoen din.';

  @override
  String get desktopFaxRefusedFull =>
      'Utskriften ble ikke tatt imot: For mange sider venter. Send eller avbryt dem først.';

  @override
  String get desktopFaxRemove => 'Fjern skriveren';

  @override
  String get desktopFaxSettingsTitle => 'Faksskriver';

  @override
  String get desktopFaxSetup => 'Sett opp skriveren';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Start NeoPBX på nytt uten administratorrettigheter for å skrive ut i bakgrunnen.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name er klar.';
  }

  @override
  String get desktopFaxStateBusy => 'Setter opp skriveren';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'Faksskriveren er i bruk på $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name virker som før. En administrator setter den opp én gang til for å fullføre en oppdatering.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'En annen skriver på denne datamaskinen har allerede navnet til faksskriveren. En administrator gir den nytt navn eller fjerner den og setter deretter opp faksskriveren.';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'Kontoen din har ikke lov til å legge til skrivere. En administrator kan tillate det én gang.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Denne datamaskinen har ikke noe utskriftssystem. Installer CUPS for å bruke faksskriveren.';

  @override
  String get desktopFaxStatePolicyOff => 'Administratoren har slått av faksskriveren.';

  @override
  String get desktopFaxStatePortTaken =>
      'Et annet program bruker faksskriverens port. Sett opp skriveren for å flytte den til en ledig port.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'Faksskriveren kan ikke bruke mappen der NeoPBX lagrer dataene sine. Kontakt administratoren.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name er klar. Utskrifter venter i utskriftskøen mens NeoPBX er lukket.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'En administrator må sette opp faksskriveren på nytt.';

  @override
  String get desktopFaxStateSignedOut =>
      'Skriveren dukker opp så snart du er logget inn på et telefonsystem der du kan sende fakser.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Kontoen din kan ikke fjerne $name. Be en administrator fjerne den i skriverinnstillingene på denne datamaskinen.';
  }

  @override
  String get desktopFaxStorage => 'Faksskriveren får ikke tilgang til nøkkelringen. Lås den opp og prøv igjen.';

  @override
  String get desktopFaxUnavailable =>
      'Faksskriveren er ikke tilgjengelig. Sjekk skriverne på datamaskinen og prøv igjen.';

  @override
  String get desktopFaxUnreadable => 'Utskriften kunne ikke leses. Skriv den ut igjen.';

  @override
  String get desktopIncomingTitle => 'Innkommende anrop';

  @override
  String get desktopKeepInTray => 'Fortsett å kjøre i systemstatusfeltet når du lukker vinduet';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Skift';

  @override
  String get desktopKeySpace => 'Mellomrom';

  @override
  String get desktopLinkEmergency => 'Dette er et nødnummer. Sjekk det før du ringer.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Fra en $scheme-lenke';
  }

  @override
  String get desktopLinkNoSystem => 'Legg til et telefonsystem først, og åpne lenken på nytt.';

  @override
  String get desktopLinkPrefill => 'Sett inn på tastaturet';

  @override
  String get desktopLinkTitle => 'Ring fra telefonlenke';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX skriver ingen logg fordi det ikke kan gjøre denne mappen privat. Slett mappen, og start NeoPBX på nytt.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX skriver ingen logg fordi det ikke kan skrive til denne mappen. Kontroller ledig diskplass, og start NeoPBX på nytt.';

  @override
  String get desktopMicText =>
      'NeoPBX trenger mikrofonen for å ringe og ta imot anrop. Tillat mikrofonen for NeoPBX i datamaskinens innstillinger, og kom så tilbake.';

  @override
  String get desktopMoveBack => 'Flytt tilbake til denne datamaskinen';

  @override
  String get desktopNameOnComputer => 'Navn på denne datamaskinen';

  @override
  String get desktopNotifyPermissionOff => 'Varsler er slått av i datamaskinens innstillinger.';

  @override
  String get desktopOfflineTitle => 'Serveren kan ikke nås';

  @override
  String get desktopOpenLinks => 'Åpne telefonlenker (tel:, callto: og sip:) med NeoPBX';

  @override
  String get desktopOpenLogFolder => 'Åpne loggmappe';

  @override
  String get desktopOpenSystemSettings => 'Åpne systeminnstillinger';

  @override
  String get desktopPaperFailed => 'Skriverne på denne datamaskinen kan ikke leses.';

  @override
  String desktopPaperRefused(String printers) {
    return 'En administrator har fjernet $printers. Slå dette av og på for å tilby dem igjen.';
  }

  @override
  String get desktopPaperSwitch => 'Skriv ut mottatte fakser på skriverne til denne datamaskinen';

  @override
  String get desktopPasskeyNone => 'Ingen passnøkkel for dette telefonsystemet ble funnet på denne datamaskinen.';

  @override
  String get desktopPhoneLinks => 'Åpne telefonlenker med NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'Policyen på denne datamaskinen kan ikke leses: $reason. Faksskriveren og start ved pålogging er av til den kan leses.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'Policyen på denne datamaskinen kan ikke leses: $reason. Det den satte sist, gjelder fortsatt.';
  }

  @override
  String get desktopPolicyNote => 'Administratoren din har satt noen av disse innstillingene for denne datamaskinen.';

  @override
  String get desktopPolicyReasonJson => 'filen er ikke gyldig JSON';

  @override
  String get desktopPolicyReasonLink => 'filen er en lenke';

  @override
  String get desktopPolicyReasonOther => 'den kunne ikke kontrolleres';

  @override
  String get desktopPolicyReasonOwner => 'eieren er ikke administrator';

  @override
  String get desktopPolicyReasonSize => 'filen er for stor';

  @override
  String get desktopPolicyReasonUnchecked => 'filen kunne ikke kontrolleres på denne datamaskinen';

  @override
  String get desktopPolicyReasonWritable => 'andre kontoer kan endre filen eller mappen';

  @override
  String desktopPolicyRefused(String reason) {
    return 'Det ble funnet en policyfil, men den brukes ikke: $reason.';
  }

  @override
  String get desktopPolicySet => 'Satt av administratoren din';

  @override
  String desktopPopupOn(String line) {
    return 'På $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'En pålegging har ennå ikke kommet frem til serveren, så den andre parten kan fortsatt være tilkoblet. Hvis NeoPBX fortsetter å kjøre, sender den påleggingen så snart serveren er tilbake.';

  @override
  String get desktopRecoveryText =>
      'Hver kode logger deg på én gang hvis du ikke lenger kan bruke denne datamaskinen. Oppbevar dem et trygt sted. Du ser dem bare nå.';

  @override
  String get desktopRemoveFromComputer => 'Fjern fra denne datamaskinen';

  @override
  String get desktopRingDevice => 'Ring på';

  @override
  String get desktopRingDeviceGone => 'Ikke tilkoblet: ringer på datamaskinens utgang';

  @override
  String get desktopRingNeedsMicrophone => 'For å ringe i et hodesett trenger NeoPBX tillatelse til mikrofonen.';

  @override
  String get desktopRingToneSystem => 'Standard';

  @override
  String get desktopSameAsComputer => 'Som datamaskinen';

  @override
  String get desktopSearchAccount => 'konto server adresse';

  @override
  String get desktopSearchBrowser => 'URL CRM nettsted nettleser innringer';

  @override
  String get desktopSearchChat => 'chat forhåndsvisning personvern varsler';

  @override
  String get desktopSearchClipboard => 'utklippstavle lim inn nummer';

  @override
  String get desktopSearchDock => 'skjerm dokking plassering';

  @override
  String get desktopSearchLogout => 'logg ut koble fra';

  @override
  String get desktopSearchPrinter => 'skriver skriv ut faks kø';

  @override
  String get desktopSearchShortcut => 'hurtigtast snarvei tastekombinasjon';

  @override
  String get desktopSearchSound => 'ring ringetone høyttaler hodetelefoner lydutgang enhet';

  @override
  String get desktopSearchStartup => 'oppstart automatisk start pålogging';

  @override
  String get desktopSearchStatus => 'tilstedeværelse tilgjengelighet ikke forstyrr';

  @override
  String get desktopSearchSupport => 'støtte hjelp feilsøking logger';

  @override
  String get desktopSearchTheme => 'tema farge visning nattmodus';

  @override
  String get desktopSearchTray => 'systemstatusfelt bakgrunn lukk vindu';

  @override
  String get desktopSessionsEndThisComputer =>
      'Dette logger denne datamaskinen av telefonsystemet. Du kan logge på igjen senere.';

  @override
  String get desktopSessionsThisComputer => 'Denne datamaskinen';

  @override
  String get desktopSettingsKeyboard => 'Hurtigtaster';

  @override
  String get desktopSettingsNoMatch => 'Ingen innstilling passer til søket.';

  @override
  String get desktopSettingsSearch => 'Søk i innstillinger';

  @override
  String get desktopSettingsSound => 'Lyd';

  @override
  String get desktopSetupPasskey => 'Bruk en passnøkkel på denne datamaskinen';

  @override
  String get desktopShortcutCallSelection => 'Ring det markerte nummeret';

  @override
  String get desktopShortcutCopy => 'Kopier et nummer i et hvilket som helst program, og trykk snarveien.';

  @override
  String get desktopShortcutInvalid =>
      'Denne snarveien virker ikke. Bruk en endringstast som Ctrl, Alt eller Shift med én tast, for eksempel Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Ingen';

  @override
  String get desktopShortcutPress => 'Trykk tastene, eller Tilbake for ingen';

  @override
  String get desktopShortcutSelect => 'Merk et nummer i et hvilket som helst program, og trykk snarveien.';

  @override
  String get desktopShortcutTaken => 'Et annet program bruker denne snarveien. Velg en annen.';

  @override
  String get desktopShortcutWayland => 'Dette skrivebordet gir ingen app snarveier mens et annet program er foran.';

  @override
  String get desktopShortcutsTitle => 'Tastatur';

  @override
  String get desktopSignOutComputer => 'Logg av på denne datamaskinen';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Du får ikke anrop fra $name på denne datamaskinen før du logger på igjen.';
  }

  @override
  String get desktopSignOutSystem => 'Logg ut av dette telefonsystemet';

  @override
  String get desktopStartAtSignIn => 'Start NeoPBX når du logger på denne datamaskinen';

  @override
  String get desktopStartTitle => 'Start og telefonlenker';

  @override
  String get desktopStartup => 'Start ved innlogging';

  @override
  String get desktopStripAskBeforeCall => 'Spør før du ringer fra stripen';

  @override
  String desktopStripCallPerson(String name) {
    return 'Ringe $name?';
  }

  @override
  String get desktopStripEdge => 'Skjermkant';

  @override
  String get desktopStripEdgeLeft => 'Venstre';

  @override
  String get desktopStripEdgeRight => 'Høyre';

  @override
  String get desktopStripFold => 'Brett sammen';

  @override
  String get desktopStripMacCovers =>
      'macOS holder ingen skjermkant fri for apper, så andre vinduer kan havne under NeoPBX.';

  @override
  String get desktopStripNoDock =>
      'Dette skrivebordet lar ikke apper ha en plass ved skjermkanten, så NeoPBX åpnes som et vanlig vindu.';

  @override
  String get desktopStripOpen => 'Åpne';

  @override
  String get desktopStripSearch => 'Navn eller nummer';

  @override
  String desktopTrayCall(String name) {
    return 'Ring $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Ring fra $system';
  }

  @override
  String get desktopTrayInCall => 'I samtale';

  @override
  String get desktopTrayKeepRunning => 'Fortsett';

  @override
  String get desktopTrayQuit => 'Avslutt';

  @override
  String get desktopTrayReady => 'Klar til å ringe';

  @override
  String get desktopTrayRinging => 'Et anrop ringer';

  @override
  String get desktopTraySettings => 'Innstillinger…';

  @override
  String get desktopTrayShow => 'Vis NeoPBX';

  @override
  String get desktopUpdateBadSignature =>
      'En oppdatering besto ikke kontrollen: signaturen er ikke fra NeoPBX. Ingenting ble installert.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'Versjon $version er ute. Administratoren din installerer den på denne datamaskinen.';
  }

  @override
  String get desktopUpdateByItself => 'Installer oppdateringer mens NeoPBX ikke er i bruk';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX kunne ikke se etter oppdateringer. Det prøver igjen senere.';

  @override
  String desktopUpdateFailed(String version) {
    return 'Versjon $version kunne ikke installeres. NeoPBX kjører videre som før.';
  }

  @override
  String get desktopUpdateFailedShort => 'Oppdateringen mislyktes';

  @override
  String desktopUpdateInstall(String version) {
    return 'Installer versjon $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'En tidligere programvareinstallasjon på denne datamaskinen ble avbrutt. En administrator må kjøre «sudo dpkg --configure -a» før oppdateringen kan installeres.';

  @override
  String get desktopUpdateLocked =>
      'Et annet program installerer programvare akkurat nå. Prøv oppdateringen igjen senere.';

  @override
  String get desktopUpdateNoSpace => 'Det er ikke nok ledig plass på denne datamaskinen til oppdateringen.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX kan ikke erstatte seg selv i mappen sin. Flytt AppImage-filen til en mappe du kan endre, for å få oppdateringer.';

  @override
  String get desktopUpdateOthersOpen =>
      'Noen andre på denne datamaskinen har NeoPBX åpen. Installer oppdateringen når de har lukket den.';

  @override
  String desktopUpdateReady(String version) {
    return 'Versjon $version er klar. NeoPBX starter på nytt for den.';
  }

  @override
  String get desktopUpdateRestart => 'Start på nytt nå';

  @override
  String get desktopUpdateWaiting =>
      'En oppdatering av NeoPBX er allerede i gang på denne datamaskinen. Den installeres når NeoPBX er lukket der.';

  @override
  String get desktopUpdateWaitsFax =>
      'En faks er fortsatt på vei til telefonsystemet. Start på nytt når den er fremme.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX trenger mikrofonen for å spille inn en hilsen. Tillat mikrofonen for NeoPBX i datamaskinens innstillinger, og prøv igjen.';

  @override
  String get desktopWindowMaximize => 'Maksimer';

  @override
  String get desktopWindowMinimize => 'Minimer';

  @override
  String get desktopWindowRestore => 'Gjenopprett';

  @override
  String dialCallAgain(String name, String number) {
    return 'Ring $name igjen, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'Ring $name';
  }

  @override
  String get dialErase => 'Slett siste tegn';

  @override
  String dialExtension(String number) {
    return 'Internnummer $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Ring, fyller inn $name';
  }

  @override
  String get dialHash => 'Firkant';

  @override
  String get dialNothingTyped => 'Ingenting skrevet';

  @override
  String get dialPad => 'Talltastatur';

  @override
  String get dialPaste => 'Lim inn';

  @override
  String get dialPasteNotANumber => 'Dette inneholder ikke et telefonnummer.';

  @override
  String get dialPlaceholder => 'Skriv et navn eller nummer';

  @override
  String get dialPlus => 'Legg til et plusstegn';

  @override
  String get dialSmartPasteCallCopied => 'Ring kopiert nummer';

  @override
  String get dialSmartPasteLabel => 'Nummer fra utklippstavlen';

  @override
  String get dialStar => 'Stjerne';

  @override
  String get errorAddressBlocked => 'Forespørsler fra adressen din er blokkert.';

  @override
  String get errorCertificateAuthority =>
      'Denne enheten stoler ikke på utstederen av sertifikatet for denne adressen, så appen kobler ikke til.';

  @override
  String get errorCertificateExpired =>
      'Sertifikatet for denne adressen er utløpt eller ikke gyldig ennå, så appen kobler ikke til.';

  @override
  String get errorCertificateManaged =>
      'Har organisasjonen din en egen utsteder, legger administratoren den inn for NeoPBX i enhetsadministrasjonen.';

  @override
  String get errorCertificateName =>
      'Sertifikatet på denne adressen tilhører en annen server, så appen kobler ikke til.';

  @override
  String get errorNetwork => 'Får ikke kontakt med serveren. Sjekk tilkoblingen og prøv igjen.';

  @override
  String get errorNoPermission => 'Du har ikke tillatelse til dette. Spør en administrator.';

  @override
  String get errorRateLimited => 'For mange forespørsler. Vent litt og prøv igjen.';

  @override
  String get errorServer => 'Noe gikk galt på serveren. Prøv igjen.';

  @override
  String get errorTryAgain => 'Prøv igjen';

  @override
  String get faxActionFailed => 'Det gikk ikke. Prøv igjen.';

  @override
  String get faxAllBoxes => 'Alle';

  @override
  String get faxAnswer => 'Svar med faks';

  @override
  String get faxApiNoExtension => 'Du trenger et internnummer for å sende faks.';

  @override
  String get faxApiNumberNotAllowed =>
      'Internnummeret ditt får ikke ringe dette nummeret, så det kan heller ikke få en faks fra deg. Spør en administrator.';

  @override
  String get faxApiNumberUnreachable => 'Ingen linje når dette nummeret. Sjekk nummeret, eller spør en administrator.';

  @override
  String get faxApiPagesBusy => 'Serveren tegner mange faksider akkurat nå. Prøv igjen om noen sekunder.';

  @override
  String get faxApiRecipientEmergency => 'Fakser går aldri til nødnumre. Ring nummeret i stedet.';

  @override
  String get faxApiRecipientHelpLine => 'Fakser går aldri til hjelpetelefoner. Ring nummeret i stedet.';

  @override
  String get faxApiRecipientInternal => 'Dette interne nummeret er ingen faksboks. Skriv inn et faksnummer.';

  @override
  String get faxApiRecipientOwnBox => 'Dette er boksens eget nummer. Skriv inn mottakerens faksnummer.';

  @override
  String get faxBack => 'Tilbake til fakser';

  @override
  String get faxCall => 'Ring';

  @override
  String faxCancelMessage(String name) {
    return 'Faksen til $name blir ikke sendt. Sider som allerede er sendt, blir hos mottakeren.';
  }

  @override
  String get faxCancelTitle => 'Stoppe denne faksen?';

  @override
  String get faxCancelled => 'Faksen ble stoppet.';

  @override
  String get faxCover => 'Forside';

  @override
  String get faxDelete => 'Slett';

  @override
  String get faxDeleteAsk => 'Slett…';

  @override
  String get faxDeleteMessage => 'Faksen fjernes for alle som leser denne faksboksen.';

  @override
  String faxDeleteTitle(String name) {
    return 'Slette faksen med $name?';
  }

  @override
  String get faxDeleted => 'Faksen ble slettet.';

  @override
  String get faxDocuments => 'Dokumenter';

  @override
  String get faxDownloadPdf => 'Last ned som PDF';

  @override
  String get faxErrorBarred => 'Dette internnummeret får ikke ringe nummeret.';

  @override
  String get faxErrorBlocked => 'Nummeret er sperret.';

  @override
  String get faxErrorBusy => 'Linjen var opptatt.';

  @override
  String get faxErrorCallLimit => 'En anropsgrense for avsenderens internnummer er nådd.';

  @override
  String get faxErrorCancelled => 'Fakset ble avbrutt.';

  @override
  String get faxErrorDocumentError => 'Faksdokumentet kunne ikke leses.';

  @override
  String get faxErrorFailed => 'Fakset mislyktes.';

  @override
  String get faxErrorFaxFailed => 'Faksmaskinene kunne ikke fullføre fakset.';

  @override
  String get faxErrorHungUp => 'Den andre parten la på under fakset.';

  @override
  String get faxErrorIncomplete => 'Ikke alle sidene kom fram.';

  @override
  String get faxErrorInterrupted => 'Serveren startet på nytt mens faksen pågikk.';

  @override
  String faxErrorLineDropped(String page) {
    return 'Linjen falt ut ved side $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'Serveren startet på nytt under denne faksen, så den kan ha kommet fram til mottakeren. Sjekk med mottakeren før du sender den igjen.';

  @override
  String get faxErrorNegotiationFailed => 'Faksene ble ikke enige om hvordan de skulle sende.';

  @override
  String get faxErrorNoAnswer => 'Ingen svarte.';

  @override
  String get faxErrorNoExtension => 'Avsenderen har ikke internnummer.';

  @override
  String get faxErrorNoPages => 'Ingen side kom fram.';

  @override
  String get faxErrorNoRoute => 'Ingen utgående regel dekker dette nummeret.';

  @override
  String get faxErrorNotAFax => 'Nummeret svarte ikke som en faks.';

  @override
  String get faxErrorRecipientInvalid => 'Faks kan ikke gå til dette nummeret.';

  @override
  String get faxErrorRefused => 'Samtaler til dette nummeret avvises.';

  @override
  String get faxErrorSenderLeft => 'Avsenderen kan ikke lenger sende fra denne boksen.';

  @override
  String get faxErrorTimeout => 'Fakset tok for lang tid.';

  @override
  String get faxErrorTooLarge => 'Fakset var for stort til å lagres.';

  @override
  String get faxErrorTransmissionFailed => 'Sidene kom ikke feilfritt gjennom.';

  @override
  String get faxErrorTrunksFailed => 'Ingen trunk kunne ta samtalen.';

  @override
  String get faxErrorUnavailable => 'Nummeret kunne ikke nås.';

  @override
  String get faxErrorUnknownNumber => 'Nummeret finnes ikke.';

  @override
  String faxFileDown(String name) {
    return 'Flytt $name ned';
  }

  @override
  String faxFileRemove(String name) {
    return 'Fjern $name';
  }

  @override
  String faxFileUp(String name) {
    return 'Flytt $name opp';
  }

  @override
  String get faxFiles => 'Filer';

  @override
  String get faxForward => 'Videresend med e-post…';

  @override
  String faxForwardDomains(String domains) {
    return 'Bare adresser hos $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'navn@example.com';

  @override
  String get faxForwardSend => 'Videresend';

  @override
  String get faxForwardTitle => 'Videresend med e-post';

  @override
  String get faxForwardTo => 'Til';

  @override
  String get faxForwardedOne => 'Faksen sendes med e-post.';

  @override
  String get faxFrom => 'Fra';

  @override
  String get faxLeftMinute => 'omtrent 1 minutt igjen';

  @override
  String faxLeftMinutes(String count) {
    return 'omtrent $count minutter igjen';
  }

  @override
  String get faxLeftSeconds => 'noen sekunder igjen';

  @override
  String get faxLeftUnderMinute => 'under et minutt igjen';

  @override
  String get faxLoadFailed => 'Faksene kunne ikke lastes.';

  @override
  String get faxMarkUnread => 'Merk som ulest';

  @override
  String faxMore(String name) {
    return 'Mer for faksen med $name';
  }

  @override
  String get faxMyBox => 'Personlig';

  @override
  String get faxNew => 'Ny faks';

  @override
  String get faxNewTo => 'Ny faks til dette nummeret';

  @override
  String get faxNoBoxText => 'Be en administrator om en faksboks.';

  @override
  String get faxNoBoxTitle => 'Ingen faksboks';

  @override
  String get faxNoCamera => 'Denne enheten har ikke noe kamera å skanne med.';

  @override
  String get faxNoPictures => 'Serveren kan ikke vise sidene. Last ned PDF-en for å lese faksen.';

  @override
  String get faxNone => 'Ingen fakser ennå.';

  @override
  String get faxNoneFound => 'Ingen faks passer.';

  @override
  String get faxNote => 'Notat på forsiden';

  @override
  String get faxNotePlaceholder => 'Et notat til mottakeren';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'Faksen til $name ble ikke sendt. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'Faksen til $name er sendt.';
  }

  @override
  String faxPage(String page) {
    return 'Side $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Side $page av $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count side';
  }

  @override
  String faxPagesOther(String count) {
    return '$count sider';
  }

  @override
  String get faxPagesStrip => 'Sider';

  @override
  String get faxPhotos => 'Bilder';

  @override
  String get faxPreview => 'Sidene slik mottakeren får dem';

  @override
  String get faxPreviewEmpty => 'Legg til et dokument eller forsiden for å se sidene.';

  @override
  String get faxPreviewLoading => 'Klargjør sidene';

  @override
  String get faxPreviewTo => 'Skriv et faksnummer eller et navn for å begynne.';

  @override
  String get faxPrint => 'Skriv ut';

  @override
  String get faxPrintAgain => 'Skriv ut igjen';

  @override
  String faxPrintCancelled(String printer) {
    return 'Ikke skrevet ut: $printer ble fjernet.';
  }

  @override
  String get faxPrintElsewhere => 'Skriv ut på en annen skriver';

  @override
  String get faxPrintElsewhereNone => 'Ingen annen skriver er klar.';

  @override
  String faxPrintFailed(String printer) {
    return 'Ikke skrevet ut på $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Skrevet ut på $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Skrives ut på $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Kanskje allerede skrevet ut på $printer. Se etter der før du skriver ut igjen.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Venter på $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Forkast';

  @override
  String get faxPrintoutsDiscardMessage => 'De slettes fra denne datamaskinen. Skriv dem ut på nytt for å sende dem.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Forkaste utskriften som venter?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Forkaste $count utskrifter som venter?';
  }

  @override
  String get faxPrintoutsJoin => 'Legg sidene til denne faksen';

  @override
  String faxPrintoutsMoreOne(String count) {
    return '$count utskrift til venter';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return '$count utskrifter til venter';
  }

  @override
  String get faxPrintoutsOpen => 'Åpne';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count utskrift venter siden $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count utskrifter venter siden $time';
  }

  @override
  String get faxProgressConnected => 'Tilkoblet';

  @override
  String get faxProgressDialling => 'Ringer';

  @override
  String faxProgressFailed(String reason) {
    return 'Ikke sendt. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Ikke mottatt. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Mottar side $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, prøver igjen kl. $time ($attempt av $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Sender side $page av $pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Sender side $page av $pages';
  }

  @override
  String get faxProgressWaiting => 'Venter på å bli sendt';

  @override
  String get faxReasonBusy => 'Opptatt';

  @override
  String get faxReasonCallLimit => 'Anropsgrensen er nådd';

  @override
  String get faxReasonFailed => 'Mislyktes';

  @override
  String get faxReasonFaxFailed => 'Faksmaskinene forsto ikke hverandre';

  @override
  String get faxReasonHungUp => 'Den andre siden la på';

  @override
  String get faxReasonNoAnswer => 'Ikke svar';

  @override
  String get faxReasonTimeout => 'Tok for lang tid';

  @override
  String get faxReasonTrunksFailed => 'Ingen ledig linje';

  @override
  String get faxReasonUnavailable => 'Ikke tilgjengelig';

  @override
  String get faxReceived => 'mottatt';

  @override
  String get faxRefuseCorrupt => 'En fil kan ikke leses. Åpne den, lagre den som PDF og legg den til igjen.';

  @override
  String get faxRefuseFailed => 'Faksen kan ikke klargjøres. Prøv igjen om litt.';

  @override
  String get faxRefuseNoExtension => 'Du trenger et internnummer for å sende fakser. Be en administrator om et.';

  @override
  String get faxRefuseNumber => 'Dette er ikke et faksnummer. Sjekk det og skriv det inn igjen.';

  @override
  String get faxRefusePdf =>
      'Serveren kan ikke lese PDF-filer. Legg til sidene som bilder, eller be en administrator installere poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'Filene er større enn $size. Utelat noen, eller skann dem med lavere oppløsning.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'En faks har høyst $pages sider. Utelat sider, eller send to fakser.';
  }

  @override
  String get faxRefuseUnsupported => 'Filen er verken PDF eller bilde. Lagre den som PDF og legg den til igjen.';

  @override
  String get faxRetried => 'Faksen sendes igjen.';

  @override
  String get faxScan => 'Skann';

  @override
  String get faxScanAgain => 'Ta på nytt';

  @override
  String get faxScanCrop => 'Dra hjørnene ut til kantene av siden.';

  @override
  String faxScanName(String page) {
    return 'Skanning $page';
  }

  @override
  String get faxScanUse => 'Bruk siden';

  @override
  String get faxSearch => 'Søk i fakser';

  @override
  String get faxSearchPlaceholder => 'Navn, nummer eller emne';

  @override
  String get faxSend => 'Send faks';

  @override
  String get faxSendAgain => 'Send igjen';

  @override
  String get faxSendNow => 'Send';

  @override
  String faxSendPagesOne(String count) {
    return 'Send $count side';
  }

  @override
  String faxSendPagesOther(String count) {
    return 'Send $count sider';
  }

  @override
  String get faxSent => 'sendt';

  @override
  String get faxShare => 'Del PDF';

  @override
  String get faxStageDone => 'Ferdig';

  @override
  String get faxStatusCancelled => 'Avbrutt';

  @override
  String get faxStop => 'Stopp faksen';

  @override
  String get faxSwitch => 'Talepost eller faks';

  @override
  String faxTabNew(String count) {
    return 'Talepost og faks, $count nye';
  }

  @override
  String get faxTo => 'Til';

  @override
  String get faxToChange => 'Velg en annen mottaker';

  @override
  String get faxToPlaceholder => 'Faksnummer eller navn';

  @override
  String get faxUnknownNumber => 'Ukjent nummer';

  @override
  String get faxUnread => 'ulest';

  @override
  String forwardActiveAll(String number) {
    return 'Alle anrop går til $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Anrop ved opptatt går til $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Ubesvarte anrop går til $number';
  }

  @override
  String get forwardTurnOff => 'Slå av';

  @override
  String forwardingAllCallers(String when) {
    return '$when: alle som ringer';
  }

  @override
  String get forwardingAllCallersShort => 'Alle som ringer';

  @override
  String get forwardingBoxUnknown => 'En talepostkasse du ikke kan se';

  @override
  String get forwardingBusyNow => 'Opptatt';

  @override
  String get forwardingCallerPattern => 'Innringere';

  @override
  String get forwardingCallerPatternHint =>
      'Et nummer, et internnummer, anonymous, eller sifre med * i starten eller slutten. Tomt for alle som ringer.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Innringere: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'Viderekoblingen er endret i mellomtiden. Nå vises det som gjelder; gjør endringen din på nytt.';

  @override
  String get forwardingChooseBox => 'Velg en talepostkasse';

  @override
  String get forwardingChooseExtension => 'Velg et internnummer';

  @override
  String get forwardingColDays => 'Dager';

  @override
  String get forwardingDaysEvery => 'Hver dag';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, $from til $to';
  }

  @override
  String get forwardingDaysWeekdays => 'Mandag til fredag';

  @override
  String get forwardingDaysWeekend => 'Helg';

  @override
  String get forwardingDid => 'Oppringt nummer';

  @override
  String get forwardingDidHint => 'Bare samtaler til dette nummeret. Tomt for alle samtaler.';

  @override
  String forwardingDidLine(String number) {
    return 'Til $number';
  }

  @override
  String get forwardingDndNote =>
      'Ikke forstyrr lar ingen enheter ringe. Samtaler går dit reglene nedenfor sier, eller avsluttes. I en time etter et nødanrop ringer samtaler utenfra likevel, fordi nødsentralen kan ringe tilbake.';

  @override
  String get forwardingDuration => 'Hvor lenge';

  @override
  String get forwardingDurationHint => 'Etterpå går statusen tilbake til den forrige.';

  @override
  String get forwardingDurationNone => 'Til jeg endrer den';

  @override
  String get forwardingExceptionAdd => 'Legg til unntak';

  @override
  String get forwardingExceptionAddTitle => 'Legg til unntak';

  @override
  String get forwardingExceptionDelete => 'Slett';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Slette unntaket $name? Samtalene følger da statusreglene igjen.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Slett unntak';

  @override
  String get forwardingExceptionDeleted => 'Unntaket er slettet.';

  @override
  String get forwardingExceptionDestination => 'Hvor samtalene går';

  @override
  String get forwardingExceptionEdit => 'Rediger';

  @override
  String get forwardingExceptionEditTitle => 'Rediger unntak';

  @override
  String get forwardingExceptionName => 'Navn';

  @override
  String get forwardingExceptionNameHint => 'Så du finner det igjen, for eksempel Kontor Hamburg.';

  @override
  String get forwardingExceptionSave => 'Lagre unntak';

  @override
  String get forwardingExceptionSaved => 'Unntaket er lagret.';

  @override
  String get forwardingExceptionUnnamed => 'Uten navn';

  @override
  String get forwardingExceptionsEmpty => 'Ingen unntak. Hver samtale følger statusreglene.';

  @override
  String get forwardingExceptionsNote =>
      'Unntak kommer før statusreglene, i denne rekkefølgen. Det første som passer innringer, nummer og tid, tar samtalen.';

  @override
  String get forwardingExceptionsTitle => 'Unntak';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: innringere utenfra';
  }

  @override
  String get forwardingFollowHours => 'Endre status med åpningstidene';

  @override
  String get forwardingFollowHoursHint =>
      'En status som er satt for hånd, gjelder til åpningstidene endres neste gang.';

  @override
  String get forwardingFrom => 'Fra';

  @override
  String get forwardingHoursInvalid => 'Skriv inn begge klokkeslett, eller ingen, og to forskjellige.';

  @override
  String get forwardingHoursNote =>
      'Uten dager gjelder hver dag. Uten klokkeslett gjelder hele dagen. Klokkeslettene gjelder i avdelingens tidssone.';

  @override
  String get forwardingHoursTitle => 'Dager og klokkeslett';

  @override
  String get forwardingIgnoreRingGroups => 'Hold meg utenfor samtaler til ringegrupper';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: innringere fra dette telefonsystemet';
  }

  @override
  String get forwardingLoadFailed => 'Dette kunne ikke lastes inn.';

  @override
  String get forwardingMessage => 'Melding';

  @override
  String get forwardingMessageHint => 'Andre ser den ved statusen din, for eksempel Tilbake kl. 14.';

  @override
  String get forwardingMobileConfirm => 'Ta imot samtaler på mobilen med 1';

  @override
  String get forwardingMobileConfirmHint =>
      'Mobilen hører en tone og tar samtalen med 1. Svarer mobilsvareren, teller samtalen som ubesvart.';

  @override
  String get forwardingMobileNumber => 'Mobilnummer';

  @override
  String get forwardingMobileNumberHint =>
      'Nummeret Min mobil ringer. Samtalen går ut som en du ringer selv, med din anropssperre.';

  @override
  String get forwardingMobileTitle => 'Min mobil';

  @override
  String get forwardingMultipleCalls => 'Ta imot flere samtaler under en samtale';

  @override
  String get forwardingMultipleCallsHint => 'Av: mens du er i en samtale, følger nye samtaler regelen for opptatt.';

  @override
  String get forwardingNameCustom1 => 'Navn på den første egne statusen';

  @override
  String get forwardingNameCustom2 => 'Navn på den andre egne statusen';

  @override
  String get forwardingNamesNote => 'Dine navn på de to egne statusene. Tomt bruker telefonsystemets navn.';

  @override
  String get forwardingNamesTitle => 'Navn på statuser';

  @override
  String get forwardingNoExtension =>
      'Kontoen din har ikke noe internnummer, og dermed ingen status eller viderekobling. Be en administrator om et.';

  @override
  String get forwardingOfficeHoursTitle => 'Åpningstider';

  @override
  String get forwardingPickPlace => 'Velg et mål';

  @override
  String get forwardingPush => 'Varsle appene om innkommende samtaler';

  @override
  String get forwardingQueues => 'Køer';

  @override
  String get forwardingQueuesHint =>
      'Hva denne statusen gjør med køpåloggingene dine. Logg ut tar deg ut av køene og inn igjen når du velger en status som ikke logger ut.';

  @override
  String get forwardingQueuesKeep => 'La dem være';

  @override
  String get forwardingQueuesLogIn => 'Logg meg inn i køene mine';

  @override
  String get forwardingQueuesLogOut => 'Logg meg ut av køene mine';

  @override
  String get forwardingRebound => 'Ring her igjen hvis ingen svarer der';

  @override
  String get forwardingRingDevices => 'La enhetene mine ringe';

  @override
  String get forwardingRingDevicesHint => 'Av sender hver samtale straks til regelen for ikke svar.';

  @override
  String get forwardingRingMobile => 'La mobilen min ringe samtidig';

  @override
  String get forwardingRingMobileHint => 'Krever et mobilnummer nedenfor.';

  @override
  String get forwardingRingSeconds => 'Ringetid i sekunder';

  @override
  String get forwardingRingSecondsHint =>
      'Hvor lenge enhetene ringer før en samtale teller som ubesvart. 0 bruker internnummerets ringetid.';

  @override
  String get forwardingRingSecondsInvalid => 'Ringetiden er 0 eller 5 til 600 sekunder.';

  @override
  String get forwardingRulesNote =>
      'Velg en status og angi hvor samtalene går. Innringere fra dette telefonsystemet og utenfra kan gå til ulike steder.';

  @override
  String get forwardingRulesTitle => 'Viderekobling etter status';

  @override
  String get forwardingSameForAll => 'Likt for alle som ringer';

  @override
  String get forwardingSave => 'Lagre viderekobling';

  @override
  String get forwardingSaveFailed => 'Viderekoblingen kunne ikke lagres.';

  @override
  String get forwardingSaved => 'Viderekoblingen er lagret.';

  @override
  String get forwardingSendTo => 'Send samtalene til';

  @override
  String get forwardingSkipHolidays => 'Ikke på helligdager';

  @override
  String get forwardingStatusCustom1 => 'Lunsj';

  @override
  String get forwardingStatusCustom2 => 'Forretningsreise';

  @override
  String get forwardingTargetBusy => 'Opptattsignal';

  @override
  String get forwardingTargetCallFlow => 'Samtaleflyt';

  @override
  String get forwardingTargetExtension => 'Et annet internnummer';

  @override
  String get forwardingTargetExternal => 'Eksternt nummer';

  @override
  String get forwardingTargetFax => 'Faksboks';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'En regel for $status mangler internnummer eller nummer.';
  }

  @override
  String get forwardingTargetMenu => 'Meny';

  @override
  String get forwardingTargetMissing => 'Velg et internnummer eller skriv inn et nummer.';

  @override
  String get forwardingTargetMyMobile => 'Min mobil';

  @override
  String get forwardingTargetNone => 'Ingen steder, avslutt samtalen';

  @override
  String get forwardingTargetQueue => 'Kø';

  @override
  String get forwardingTargetRingGroup => 'Ringegruppe';

  @override
  String get forwardingTargetUnknown => 'Et mål du ikke kan se';

  @override
  String get forwardingTargetVoicemail => 'Talepost';

  @override
  String get forwardingTo => 'Til';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Til $at, deretter $status';
  }

  @override
  String get forwardingWhenBreak => 'I pauser';

  @override
  String get forwardingWhenBusy => 'Ved opptatt';

  @override
  String get forwardingWhenBusyHint => 'Når du ikke tar flere samtaler eller avviser en.';

  @override
  String get forwardingWhenClosed => 'Utenfor åpningstid';

  @override
  String get forwardingWhenHoliday => 'På helligdager';

  @override
  String get forwardingWhenNoAnswer => 'Når ingen svarer';

  @override
  String get forwardingWhenNoAnswerHint => 'Etter ringetiden, eller straks når ingen enhet ringer.';

  @override
  String get forwardingWhenOpen => 'I åpningstiden';

  @override
  String get forwardingWhenTimes => 'På dager og klokkeslett';

  @override
  String get forwardingWhenUnregistered => 'Når ingen enhet er pålogget';

  @override
  String get forwardingWhenUnregisteredHint => 'Når ingen av telefonene, appene eller nettelefonene dine er pålogget.';

  @override
  String get hold => 'Sett på vent';

  @override
  String get keypad => 'Tastatur';

  @override
  String get knockAdmit => 'Slipp inn';

  @override
  String knockCount(String count) {
    return 'Venter: $count';
  }

  @override
  String get knockDeny => 'Avvis';

  @override
  String get knockFailed => 'Det fungerte ikke. Prøv igjen.';

  @override
  String get knockJoin => 'Bli med';

  @override
  String knockMore(String count) {
    return '$count til venter';
  }

  @override
  String get knockNone => 'Ingen venter nå';

  @override
  String get knockNotice => 'Noen venter på møtet ditt';

  @override
  String get knockPersonal => 'Personlig rom';

  @override
  String get knockTitle => 'Personer som venter på møtene dine';

  @override
  String get microphone => 'Mikrofon';

  @override
  String get mute => 'Demp';

  @override
  String get password => 'Passord';

  @override
  String get phoneDeviceDisabled => 'Denne enheten er slått av for samtaler. Be en administrator om å slå den på.';

  @override
  String get phoneDeviceRemoved => 'Denne enheten ble fjernet. Koble til på nytt for å ringe og motta samtaler her.';

  @override
  String get phoneNoCalls => 'Ingen samtaler på denne enheten akkurat nå.';

  @override
  String get phoneReplaced => 'Telefonen ble åpnet i en annen kopi av denne appen.';

  @override
  String get phoneServerRefused => 'Serveren godtok ikke denne enheten.';

  @override
  String get phoneSetupCopy => 'Kopier lenke';

  @override
  String get phoneSetupExpired => 'Oppsettlenken er utløpt.';

  @override
  String get phoneSetupHide => 'Skjul';

  @override
  String get phoneSetupLink => 'Lenke for oppsett av telefonappen';

  @override
  String get phoneSetupQr => 'QR-kode for oppsett av telefonappen';

  @override
  String get phoneSetupReplace => 'Erstatt';

  @override
  String get phoneSetupScan => 'Skann denne koden i NeoPBX-appen. Lenken virker én gang og utløper etter fem minutter.';

  @override
  String get phoneSetupShow => 'Vis QR-kode';

  @override
  String get phoneSetupTitle => 'Sett opp telefonappen';

  @override
  String get phoneSignInUnreadable =>
      'Appen kan ikke lese den lagrede påloggingen. Lås opp nøkkelringen, eller logg på igjen.';

  @override
  String get pushCheckBattery => 'Batterisparing kan hindre samtaler i å ringe når NeoPBX er i bakgrunnen.';

  @override
  String get pushCheckDoNotDisturb =>
      'Ikke forstyrr holder samtaler tilbake. Slipp gjennom samtaler fra alle for å høre dem ringe.';

  @override
  String get pushCheckFullScreen => 'Samtaler kan ikke fylle skjermen når telefonen er låst.';

  @override
  String get pushCheckMicrophone => 'Mikrofonen er slått av for NeoPBX. Den andre parten hører deg ikke.';

  @override
  String get pushCheckNotifications =>
      'Varsler er slått av for NeoPBX. Samtaler vises kanskje ikke når appen er lukket.';

  @override
  String get pushChecksOk => 'Ingenting på denne telefonen hindrer samtaler i å ringe.';

  @override
  String get pushChecksText => 'Sjekk at samtaler kommer frem til denne telefonen når NeoPBX er lukket.';

  @override
  String get pushChecksTitle => 'Samtaler når appen er lukket';

  @override
  String get pushEndedOffline => 'Samtalen ble avsluttet mens denne telefonen var frakoblet.';

  @override
  String get pushNewFax => 'Ny faks';

  @override
  String get pushNewVoicemail => 'Ny talemelding';

  @override
  String get pushOnlyWhileOpen =>
      'Denne versjonen har ingen push-tjeneste, så anrop kommer bare frem mens NeoPBX er åpen.';

  @override
  String get pushProvisionalCaller => 'NeoPBX-anrop';

  @override
  String get pushTestButton => 'Send en testsamtale til denne telefonen';

  @override
  String get pushTestCallName => 'NeoPBX-testsamtale';

  @override
  String get pushTestLost =>
      'Testsamtalen forlot telefonsystemet, men kom ikke frem til denne telefonen. Sjekk punktene over.';

  @override
  String get pushTestRang => 'Testsamtalen ringte på denne telefonen.';

  @override
  String get pushTestRefused => 'Push-tjenesten avviste testsamtalen. Be administratoren sjekke push-reléet.';

  @override
  String get pushTestSent => 'Lukk appen eller lås telefonen nå. Testsamtalen ringer om 10 sekunder.';

  @override
  String get pushTestUnknown => 'Telefonsystemet kan ikke si hva som skjedde med testsamtalen.';

  @override
  String get pushTestWaiting => 'Testsamtalen er på vei.';

  @override
  String get queuesActionFailed => 'Det fungerte ikke. Prøv igjen.';

  @override
  String get queuesEndBreak => 'Avslutt pause';

  @override
  String get queuesLogInAll => 'Logg inn i alle';

  @override
  String get queuesLogOutAll => 'Logg ut av alle';

  @override
  String get queuesLoggedIn => 'Logget inn';

  @override
  String queuesLoggedInTo(String name) {
    return 'Logget inn i $name';
  }

  @override
  String get queuesMineFailed => 'Køene dine kunne ikke lastes inn.';

  @override
  String get queuesOnBreakSince => 'Pause siden';

  @override
  String get queuesStateAvailable => 'Ledig';

  @override
  String get queuesStateBusy => 'I samtale';

  @override
  String get queuesStateLoggedOut => 'Logget ut';

  @override
  String get queuesStateOnBreak => 'Pause';

  @override
  String get queuesStateRinging => 'Ringer';

  @override
  String get queuesStateWrapUp => 'Etterarbeid';

  @override
  String get queuesTakeBreak => 'Ta pause';

  @override
  String get queuesTitle => 'Mine køer';

  @override
  String get readOnlyPage => 'Du kan se denne siden, men ikke endre den.';

  @override
  String get recentAddContact => 'Legg til i kontakter';

  @override
  String get recentAll => 'Alle';

  @override
  String get recentCallBack => 'Ring tilbake';

  @override
  String get recentContactsDenied => 'Tillat kontakter i telefonens innstillinger for å lagre dette nummeret.';

  @override
  String get recentCopyNumber => 'Kopier nummer';

  @override
  String get recentDetailFailed => 'Detaljene for samtalen kunne ikke lastes.';

  @override
  String get recentEarpiece => 'Ørestykke';

  @override
  String get recentElsewhere => 'Besvart av en annen';

  @override
  String get recentEmptyIncoming => 'Ingen innkommende samtaler.';

  @override
  String get recentEmptyMissed => 'Ingen tapte samtaler.';

  @override
  String get recentEmptyOutgoing => 'Ingen utgående samtaler.';

  @override
  String get recentEmptyText => 'Anrop du ringer og tar imot på enhetene dine, vises her.';

  @override
  String get recentEmptyTitle => 'Ingen anrop ennå';

  @override
  String get recentFactCall => 'Samtale';

  @override
  String get recentFactDevice => 'Enhet';

  @override
  String get recentFactLength => 'Lengde';

  @override
  String get recentFactLine => 'Linje';

  @override
  String get recentFactQuality => 'Kvalitet';

  @override
  String get recentFactQueue => 'Kø';

  @override
  String get recentFactWhen => 'Når';

  @override
  String get recentHelpLine => 'Hjelpetelefon';

  @override
  String get recentHiddenNumber => 'Skjult nummer';

  @override
  String get recentIncoming => 'Innkommende';

  @override
  String get recentLoadFailed => 'Samtalene kunne ikke lastes inn.';

  @override
  String get recentLoadMore => 'Last flere';

  @override
  String get recentMissed => 'Tapt';

  @override
  String get recentMissedAsFax => 'Tapt anrop, hørtes ut som en faksmaskin';

  @override
  String get recentNoExtension => 'Kontoen din har ikke noe internnummer ennå.';

  @override
  String get recentOpenDialPad => 'Åpne tastaturet';

  @override
  String get recentOutgoing => 'Utgående';

  @override
  String get recentPause => 'Pause';

  @override
  String get recentPlay => 'Spill av';

  @override
  String get recentPlayerFailed => 'Lyden kunne ikke spilles av.';

  @override
  String get recentPosition => 'Posisjon';

  @override
  String get recentRecordingForbidden => 'Du kan ikke høre på opptak på denne serveren.';

  @override
  String get recentRecordingProcessing => 'Opptaket klargjøres.';

  @override
  String get recentRecordingTitle => 'Opptak';

  @override
  String get recentSavedContact => 'Lagret i kontakter';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Taler $channel';
  }

  @override
  String get recentSummaryTitle => 'Sammendrag';

  @override
  String get recentTranscribe => 'Transkriber';

  @override
  String get recentTranscriptLoadFailed => 'Transkripsjonen kunne ikke lastes inn.';

  @override
  String get recentTranscriptNone => 'Det finnes ingen transkripsjon.';

  @override
  String get recentTranscriptPending => 'Transkripsjonen lages.';

  @override
  String get recentTranscriptSilent => 'Ingen snakket i den.';

  @override
  String get recentTranscriptTitle => 'Transkripsjon';

  @override
  String get record => 'Ta opp';

  @override
  String get recordingsActionFailed => 'Det gikk ikke. Prøv igjen.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from til $to';
  }

  @override
  String get recordingsDelete => 'Slett';

  @override
  String get recordingsDeleteConfirm => 'Opptaket slettes på serveren og i arkivet. Dette kan ikke angres.';

  @override
  String get recordingsDeleteTitle => 'Slette dette opptaket?';

  @override
  String get recordingsEmpty => 'Ingen samtale er tatt opp ennå.';

  @override
  String get recordingsLoadFailed => 'Opptakene kunne ikke lastes inn.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: ikke tatt opp';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: ikke tatt opp fra $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: ikke tatt opp fra $from til $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: ikke tatt opp før $to';
  }

  @override
  String get recordingsNotPlayable => 'Dette opptaket har ingen fil å spille av.';

  @override
  String get recordingsTitle => 'Opptak';

  @override
  String get recoveryCode => 'Gjenopprettingskode';

  @override
  String get refresh => 'Oppdater';

  @override
  String get retry => 'Prøv igjen';

  @override
  String get save => 'Lagre';

  @override
  String get sessionsAppHeading => 'Appøkter';

  @override
  String get sessionsBrowserHeading => 'Nettleserøkter';

  @override
  String get sessionsBrowserWebOnly => 'Nettleserøkter kan bare vises og avsluttes i nettkonsollen.';

  @override
  String get sessionsEmpty => 'Ingen økter.';

  @override
  String get sessionsEnd => 'Avslutt';

  @override
  String get sessionsEndFailed => 'Kunne ikke avslutte økten.';

  @override
  String get sessionsEndThisPhone =>
      'Dette logger denne telefonen ut av dette telefonsystemet. Du kan logge inn igjen senere.';

  @override
  String sessionsLastSeen(String time) {
    return 'Sist aktiv: $time';
  }

  @override
  String get sessionsLoadFailed => 'Kunne ikke laste øktene.';

  @override
  String get sessionsOwnNote => 'Hvor kontoen din er innlogget nå.';

  @override
  String get sessionsSignOutEverywhere => 'Logg ut overalt…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Hver økt for kontoen din avsluttes, også denne. Deretter logger du inn igjen.';

  @override
  String sessionsStartedAt(String date) {
    return 'Logget inn $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Logget inn $date fra $ip';
  }

  @override
  String get sessionsTitle => 'Økter';

  @override
  String get sessionsUnknownDevice => 'Ukjent nettleser';

  @override
  String get settingsAbout => 'Om';

  @override
  String get settingsAllowNotifications => 'Tillat varsler';

  @override
  String get settingsAppLock => 'Applås';

  @override
  String get settingsAppLock15m => '15 minutter';

  @override
  String get settingsAppLock1m => '1 minutt';

  @override
  String get settingsAppLock30m => '30 minutter';

  @override
  String get settingsAppLock5m => '5 minutter';

  @override
  String get settingsAppLockAfter => 'Lås etter';

  @override
  String get settingsAppLockHint =>
      'Låser åpning av appen med fingeravtrykk, ansiktsgjenkjenning eller telefonens skjermlås og skjuler innhold i appbytteren. Innkommende anrop og varsler vises fortsatt.';

  @override
  String get settingsAppLockImmediately => 'Umiddelbart';

  @override
  String get settingsAppLockUnavailable =>
      'Sett opp fingeravtrykk, ansiktsgjenkjenning eller skjermlås i telefonens innstillinger først.';

  @override
  String get settingsAppLockedReason => 'Lås opp NeoPBX';

  @override
  String get settingsAppLockedTitle => 'NeoPBX er låst';

  @override
  String get settingsAppUnlock => 'Lås opp';

  @override
  String get settingsAppearance => 'Utseende';

  @override
  String get settingsCallWaiting => 'Samtale venter';

  @override
  String get settingsCalls => 'Samtaler';

  @override
  String get settingsClose => 'Lukk innstillinger';

  @override
  String get settingsDefaultRoute => 'Standard lydrute';

  @override
  String get settingsDeviceOffline => 'Frakoblet';

  @override
  String get settingsDeviceOnline => 'Tilkoblet';

  @override
  String get settingsDevicesEmpty => 'Ingen registrerte enheter.';

  @override
  String get settingsDevicesHeading => 'Registrerte enheter';

  @override
  String get settingsDevicesNoPermission => 'Bare administratorer kan se enhetene på dette telefonsystemet.';

  @override
  String get settingsDiagnostics => 'Lagre diagnostikk';

  @override
  String get settingsDiagnosticsFailed => 'Kunne ikke lagre diagnostikkfilen.';

  @override
  String get settingsDiagnosticsHint => 'Skriver en fil uten tokener, telefonnumre eller navn.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Diagnostikk lagret i $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Hvis en samtale gikk galt, lagre dette rett etterpå og send filen til den som drifter telefonsystemet deres.';

  @override
  String get settingsForwarding => 'Viderekobling';

  @override
  String get settingsForwardingTitle => 'Status og viderekobling';

  @override
  String get settingsGallery => 'Komponentgalleri';

  @override
  String get settingsInputLevel => 'Inngangsnivå';

  @override
  String get settingsLanguage => 'Språk';

  @override
  String get settingsLicences => 'Lisenser';

  @override
  String get settingsLicencesNotices => 'Tredjepartsmeldinger';

  @override
  String get settingsLicencesPackages => 'Pakker';

  @override
  String get settingsMoveDown => 'Flytt ned';

  @override
  String get settingsMoveUp => 'Flytt opp';

  @override
  String get settingsNoiseDefault => 'Støyreduksjon som standard';

  @override
  String get settingsNotifications => 'Varsler';

  @override
  String get settingsNotifyCalls => 'Innkommende anrop';

  @override
  String get settingsNotifyFax => 'Fakser';

  @override
  String get settingsNotifyHidePreview => 'Skjul avsender og meldingstekst';

  @override
  String get settingsNotifyHidePreviewHint => 'Viser bare NeoPBX og Ny melding, uten hurtigsvar.';

  @override
  String get settingsNotifyMeetings => 'Møter';

  @override
  String get settingsNotifyMessages => 'Meldinger';

  @override
  String get settingsNotifyMissed => 'Tapte anrop';

  @override
  String get settingsNotifyOngoing => 'Pågående anrop';

  @override
  String get settingsNotifyPermissionOff => 'Varsler er slått av i telefonens innstillinger.';

  @override
  String get settingsNotifyVoicemail => 'Telefonsvarer';

  @override
  String get settingsOpenPhoneSettings => 'Åpne telefoninnstillinger';

  @override
  String get settingsPermissionDefault => 'Ikke spurt ennå';

  @override
  String get settingsPermissionDenied => 'Blokkert';

  @override
  String get settingsPermissionGranted => 'Tillatt';

  @override
  String get settingsPhoneCallList => 'Vis samtaler i telefonens egen anropsliste';

  @override
  String get settingsPhoneSystemActive => 'Tastaturet ringer herfra';

  @override
  String get settingsPhoneSystemName => 'Navn på denne telefonen';

  @override
  String get settingsPhoneSystemRename => 'Gi nytt navn';

  @override
  String get settingsPhoneSystemRenameTitle => 'Gi telefonsystemet nytt navn';

  @override
  String get settingsPlayTone => 'Spill av ringetonen';

  @override
  String get settingsRemove => 'Fjern fra denne telefonen';

  @override
  String get settingsRemoveEmergency => 'Et nødanrop pågår. Legg på først.';

  @override
  String get settingsRemoveText =>
      'Appen logger ut og glemmer dette telefonsystemet. Du kan legge det til igjen senere.';

  @override
  String settingsRemoveTitle(String name) {
    return 'Fjerne $name?';
  }

  @override
  String get settingsRingTone => 'Ringetone';

  @override
  String get settingsRingToneSystem => 'Telefonens standard';

  @override
  String get settingsRouteBluetooth => 'Bluetooth eller hodesett';

  @override
  String get settingsRouteEarpiece => 'Telefon';

  @override
  String get settingsRouteSpeaker => 'Høyttaler';

  @override
  String get settingsRunSetup => 'Kjør oppsettet på nytt';

  @override
  String get settingsSameAsPhone => 'Samme som telefonen';

  @override
  String get settingsSecurity => 'Sikkerhet';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: server $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: versjon ikke tilgjengelig';
  }

  @override
  String get settingsSessionsAndDevices => 'Økter og enheter';

  @override
  String get settingsSessionsThisPhone => 'Denne telefonen';

  @override
  String get settingsSignInAgain => 'Logg inn igjen';

  @override
  String get settingsSignOutAfterCall => 'Logger ut når samtalen avsluttes.';

  @override
  String get settingsSignOutNotDeleted =>
      'Logget ut. Den lagrede påloggingen kunne ennå ikke slettes fra denne enheten. NeoPBX prøver igjen.';

  @override
  String get settingsSignOutPhone => 'Logg ut på denne telefonen';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Du vil ikke lenger motta anrop fra $name på denne telefonen før du logger inn igjen.';
  }

  @override
  String get settingsSmartPaste => 'Smart innliming';

  @override
  String get settingsSmartPasteHint => 'Tilby å ringe eller lime inn når utklippstavlen inneholder et telefonnummer.';

  @override
  String get settingsStaySignedIn => 'Forbli logget inn';

  @override
  String get settingsStopTest => 'Stopp';

  @override
  String get settingsTestMic => 'Test mikrofonen';

  @override
  String get settingsTestSpeaker => 'Spill av en testtone';

  @override
  String get settingsTitle => 'Innstillinger';

  @override
  String get settingsToneBright => 'Lys';

  @override
  String get settingsToneChord => 'Akkord';

  @override
  String get settingsToneClassic => 'Klassisk';

  @override
  String get settingsToneSoft => 'Myk';

  @override
  String settingsVersion(String version) {
    return 'Versjon $version';
  }

  @override
  String get settingsVibration => 'Vibrasjon';

  @override
  String get setupAudioText => 'Si noe. Linjen beveger seg når mikrofonen hører deg.';

  @override
  String get setupAudioTitle => 'Test lyden';

  @override
  String get setupMicAllow => 'Tillat mikrofon';

  @override
  String get setupMicAllowed => 'Mikrofon er tillatt.';

  @override
  String get setupMicText =>
      'NeoPBX trenger mikrofonen for å ringe og svare på anrop. Lyd sendes bare under en samtale.';

  @override
  String get setupNotificationsAllowed => 'Varsler er tillatt.';

  @override
  String get setupNotificationsText =>
      'NeoPBX bruker varsler for å gi beskjed om innkommende anrop, meldinger og telefonsvarer.';

  @override
  String get setupPlayTestSound => 'Spill av en testlyd';

  @override
  String get setupSkip => 'Hopp over';

  @override
  String get setupStart => 'Start';

  @override
  String setupStep(String current, String total) {
    return 'Steg $current av $total';
  }

  @override
  String get setupSystemText =>
      'Anrop fra tastaturet går gjennom dette telefonsystemet. Du kan legge til et annet senere i Innstillinger.';

  @override
  String get setupSystemTitle => 'Velg ditt telefonsystem';

  @override
  String get signIn => 'Logg inn';

  @override
  String get signInAddressNotAllowed => 'Telefonsystemet kan ikke nås fra adressen din.';

  @override
  String get signInCode => 'Kode';

  @override
  String get signInCodeText =>
      'Åpne autentiseringsappen din og skriv inn de seks sifrene den viser for dette telefonsystemet.';

  @override
  String get signInCodeTitle => 'Skriv inn koden';

  @override
  String get signInEnrolAccountNote =>
      'Kontroller at du stoler på dette telefonsystemet før du fortsetter. Telefonen logges inn på kontoen som opprettet koden.';

  @override
  String get signInEnrolCameraDenied =>
      'Tillat kameratilgang i telefoninnstillingene for å skanne en QR-kode, eller importer en oppsettsfil i stedet.';

  @override
  String get signInEnrolCameraUnavailable =>
      'Ingen kamera er tilgjengelig på denne enheten. Importer en oppsettsfil i stedet.';

  @override
  String get signInEnrolConfirm => 'Logg inn på dette telefonsystemet';

  @override
  String get signInEnrolExpired =>
      'Denne oppsettskoden har utløpt eller er allerede brukt. Lag en ny i nettkonsollen og prøv igjen.';

  @override
  String get signInEnrolInvalid => 'Oppsettskoden eller filen er ikke gyldig.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Denne telefonen har allerede $account på dette telefonsystemet. Hvis du fortsetter, erstattes den innloggingen.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Telefonsystem: $host';
  }

  @override
  String get signInEnrolTitle => 'Bekreft oppsett';

  @override
  String get signInErrorUnknown => 'Noe gikk galt. Prøv igjen.';

  @override
  String get signInImportFile => 'Importer oppsettsfil';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Konto: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Denne koden virker ikke. Be personen som ga deg den om en ny.';

  @override
  String get signInInviteNeedsBrowser =>
      'Dette telefonsystemet krever en annen faktor som appen ikke kan sette opp. Åpne lenken i en nettleser for å velge passord, og logg deretter på her.';

  @override
  String get signInInviteNote =>
      'Fortsett bare hvis dette er deg og du stoler på dette telefonsystemet. Deretter velger du hvordan du logger på.';

  @override
  String get signInInviteTitle => 'Invitasjonen din';

  @override
  String get signInMustEnrol =>
      'Telefonsystemet ditt krever først en annen faktor. Sett den opp i nettkonsollen, og logg deretter inn her.';

  @override
  String get signInNoKeyring =>
      'Denne datamaskinen har ingen nøkkelring som kan ta vare på påloggingen din. Sett opp GNOME Keyring eller KWallet, og prøv igjen.';

  @override
  String get signInNoMethods => 'Telefonsystemet tilbyr ingen måte å logge inn fra denne appen.';

  @override
  String get signInOtherAddress => 'Bruk en annen adresse';

  @override
  String get signInPasskey => 'Logg inn med en tilgangsnøkkel';

  @override
  String get signInPasskeyFailed => 'Innloggingen med tilgangsnøkkelen virket ikke.';

  @override
  String get signInPasskeyNone => 'Ingen passnøkkel for dette telefonsystemet ble funnet på denne telefonen.';

  @override
  String signInPresetServer(String host) {
    return 'Administratoren din har valgt denne serveren: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Logg inn med $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'Påloggingen via $name ble ikke fullført.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Dette telefonsystemet kan ennå ikke logge appen inn via $name. Logg inn med passordet ditt, eller spør administratoren din.';
  }

  @override
  String get signInRecoverySaved => 'Jeg har lagret dem';

  @override
  String get signInRecoveryText =>
      'Hver kode logger deg på én gang hvis du mister denne telefonen. Oppbevar dem trygt. Du ser dem bare nå.';

  @override
  String get signInRecoveryTitle => 'Lagre gjenopprettingskodene';

  @override
  String get signInScanQr => 'Skann QR-kode';

  @override
  String get signInSessionAfterCall => 'Økten din er avsluttet. Logg inn igjen etter denne samtalen.';

  @override
  String get signInSessionEnded => 'Økten din ble avsluttet på serveren, så du må logge inn igjen.';

  @override
  String get signInSessionMigrated => 'Appen har oppdatert hvordan innlogging fungerer, så du må logge inn igjen.';

  @override
  String get signInSessionNotSaved =>
      'Den nye påloggingen kunne ikke lagres på denne enheten. Lås opp enheten eller nøkkelringen, sjekk lagringsplassen, og logg deretter på igjen.';

  @override
  String get signInSessionReused =>
      'En eldre kopi av denne påloggingen ble brukt, så den ble avsluttet av sikkerhetshensyn. Logg på igjen, og se under Økter etter enheter du ikke kjenner.';

  @override
  String get signInSessionUnknown => 'Dette telefonsystemet kjenner ikke lenger denne påloggingen. Logg på igjen.';

  @override
  String get signInSetupNewPassword => 'Nytt passord';

  @override
  String get signInSetupPasskey => 'Bruk en passnøkkel på denne telefonen';

  @override
  String get signInSetupPasswordMismatch => 'De to passordene er ulike.';

  @override
  String get signInSetupRepeatPassword => 'Gjenta passordet';

  @override
  String get signInSetupSavePassword => 'Lagre passord';

  @override
  String get signInSetupText =>
      'Fra nå av logger du på med dette. Ingen andre får vite det, heller ikke administratoren din.';

  @override
  String get signInSetupTitle => 'Velg hvordan du logger på';

  @override
  String signInTitle(String name) {
    return 'Logg inn på $name';
  }

  @override
  String get signInUseAppCode => 'Bruk koden fra appen';

  @override
  String get signInUseRecovery => 'Bruk en gjenopprettingskode';

  @override
  String get signOut => 'Logg ut';

  @override
  String get speaker => 'Høyttaler';

  @override
  String get speechMakeTranscript => 'Transkriber';

  @override
  String get speechMakeTranscriptAgain => 'Transkriber på nytt';

  @override
  String get speechSummaryPending => 'Sammendraget skrives.';

  @override
  String get speechSummaryTitle => 'Sammendrag';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Ingen transkripsjon: $reason';
  }

  @override
  String get speechTranscriptPending => 'Transkripsjonen lages.';

  @override
  String get speechTranscriptSilent => 'Ingen snakket i den.';

  @override
  String get speechTranscriptTitle => 'Transkripsjon';

  @override
  String get statusActive => 'Aktiv';

  @override
  String get statusAvailable => 'Tilgjengelig';

  @override
  String get statusAvailableDetail => 'Anrop ringer på alle enhetene dine';

  @override
  String get statusAway => 'Borte';

  @override
  String get statusAwayDetail => 'Anrop ringer fortsatt, teamet ser at du er borte';

  @override
  String statusChange(String status) {
    return 'Din status: $status. Endre status';
  }

  @override
  String get statusClear => 'Fjern status';

  @override
  String get statusCustomTime => 'Velg et tidspunkt';

  @override
  String get statusDnd => 'Ikke forstyrr';

  @override
  String get statusDndDetail => 'Anrop går til talepost';

  @override
  String get statusDuration1h => '1 time';

  @override
  String get statusDuration2h => '2 timer';

  @override
  String get statusDuration30m => '30 minutter';

  @override
  String get statusDuration4h => '4 timer';

  @override
  String get statusDuration8h => '8 timer';

  @override
  String get statusNoRingDetail => 'Anrop ringer ikke på enhetene dine';

  @override
  String get statusRevertTo => 'Bytt deretter tilbake til';

  @override
  String get statusSave => 'Lagre';

  @override
  String get statusTitle => 'Din status';

  @override
  String statusUntilShort(String time) {
    return 'til $time';
  }

  @override
  String get stayChannel => 'Tilkobling';

  @override
  String get stayConnecting => 'Kobler til';

  @override
  String stayMissed(String time) {
    return 'NeoPBX var stoppet. Anrop har ikke ringt siden $time.';
  }

  @override
  String get stayOffline => 'Anrop ringer ikke nå';

  @override
  String get stayOpenAgain => 'Åpne NeoPBX for å koble til igjen.';

  @override
  String get stayReady => 'Klar for anrop';

  @override
  String get staySetting => 'Hold tilkoblingen for anrop';

  @override
  String get staySettingText =>
      'Appen har ingen push-tjeneste, så den holder seg tilkoblet for å ringe mens den er lukket. Det koster batteri.';

  @override
  String staySystemsAway(String names) {
    return 'Ikke koblet til $names';
  }

  @override
  String get stepUpCode => 'Kode fra appen din';

  @override
  String get stepUpCodeHint => 'Eller en av gjenopprettingskodene dine.';

  @override
  String get stepUpCodeRequired => 'Skriv inn koden.';

  @override
  String get stepUpConfirm => 'Bekreft';

  @override
  String get stepUpFailed => 'Passordet eller koden er feil.';

  @override
  String get stepUpMessage => 'Denne endringen krever passordet ditt igjen.';

  @override
  String get stepUpPasskey => 'Bruk en tilgangsnøkkel';

  @override
  String get stepUpPasskeyFailed => 'Det virket ikke. En sikkerhetsnøkkel uten PIN trenger også passordet ditt.';

  @override
  String get stepUpPassword => 'Passordet ditt';

  @override
  String get stepUpPasswordRequired => 'Skriv inn passordet ditt.';

  @override
  String stepUpProvider(String name) {
    return 'Bekreft hos $name at det er deg. Det åpnes i nettleseren din, og etterpå kommer du tilbake til appen.';
  }

  @override
  String get stepUpProviderContinue => 'Fortsett';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Ingen nettleser på denne enheten kunne åpne $name. Installer eller slå på en nettleser og prøv igjen.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name bekreftet at det er deg, men sa ikke når du logget inn, så NeoPBX kan ikke godta det. En administrator må la $name sende innloggingstidspunktet.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name ba deg ikke logge inn på nytt og kunne derfor ikke bekrefte at det er deg. Logg ut hos $name, logg inn der igjen og prøv en gang til.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Du logget inn hos $name som noen andre. Logg inn der som deg selv og prøv igjen.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name bekreftet ikke at det er deg. Innloggingen der ble avbrutt eller avvist.';
  }

  @override
  String get stepUpProviderSignedOut => 'Du ble logget ut i mellomtiden. Logg inn igjen og gjør endringen en gang til.';

  @override
  String get stepUpProviderTooLate => 'Bekreftelsen tok for lang tid. Prøv igjen.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name kan ikke nås akkurat nå. Prøv igjen om litt.';
  }

  @override
  String get stepUpTitle => 'Bekreft at det er deg';

  @override
  String get stop => 'Stopp';

  @override
  String get systemsAdd => 'Legg til et telefonsystem';

  @override
  String systemsDetail(String name, String number) {
    return '$name, internnummer $number';
  }

  @override
  String get systemsHeading => 'Telefonsystemer';

  @override
  String get systemsSignedOut => 'Logget ut';

  @override
  String get systemsTitle => 'Telefonsystem';

  @override
  String get tabsChat => 'Chat';

  @override
  String get tabsContacts => 'Kontakter';

  @override
  String get tabsFax => 'Faks';

  @override
  String get tabsRecent => 'Siste';

  @override
  String tabsRecentCount(String count) {
    return 'Nylige ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Nylige, $count tapte';
  }

  @override
  String get tabsTeam => 'Team';

  @override
  String get tabsVoicemail => 'Talepost';

  @override
  String get teamAllDepartments => 'Alle avdelinger';

  @override
  String get teamChatAction => 'Chat';

  @override
  String get teamDepartment => 'Avdeling';

  @override
  String get teamEmptyText => 'Kollegene dine og statusen deres vises her.';

  @override
  String get teamEmptyTitle => 'Ingen kolleger å vise';

  @override
  String get teamEveryone => 'Alle';

  @override
  String teamExtensionLine(String number) {
    return 'Internnummer $number';
  }

  @override
  String get teamFavourite => 'Favoritt';

  @override
  String get teamFavouriteFailed => 'Kunne ikke lagre favoritten. Prøv igjen.';

  @override
  String get teamFavourites => 'Favoritter';

  @override
  String get teamFavouritesOnly => 'Vis bare favoritter';

  @override
  String get teamLoadFailed => 'Kollegene kunne ikke lastes inn.';

  @override
  String get teamNobodyMatches => 'Ingen i teamet samsvarer.';

  @override
  String get teamNumbers => 'Numre';

  @override
  String get teamPresenceOffline => 'Frakoblet';

  @override
  String get teamPresenceOnCall => 'I samtale';

  @override
  String get teamPresenceOnHold => 'På vent';

  @override
  String get teamPresenceRinging => 'Ringer';

  @override
  String get teamQueueBreak => 'På pause';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, ingen venter';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count venter';
  }

  @override
  String get teamSearch => 'Søk i teamet';

  @override
  String get teamStatusCustom1 => 'Lunsj';

  @override
  String get teamStatusCustom2 => 'Forretningsreise';

  @override
  String get teamStatusNote => 'Status';

  @override
  String get themeDark => 'Mørk';

  @override
  String get themeLight => 'Lys';

  @override
  String get today => 'I dag';

  @override
  String get undo => 'Angre';

  @override
  String get updateAllow => 'Android spør én gang om NeoPBX kan installere sine egne oppdateringer.';

  @override
  String get updateAllowButton => 'Tillat';

  @override
  String get updateBlocked => 'Telefonen tillater ikke oppdateringen. Spør administratoren din.';

  @override
  String get updateBusy => 'Ikke under et anrop eller mens en faks er på vei. Prøv igjen etterpå.';

  @override
  String get updateByAdmin => 'Administratoren din oppdaterer denne appen.';

  @override
  String updateDeveloper(String version) {
    return 'Android tok ikke imot versjon $version: Google kjenner ikke utvikleren ennå. Utvikleralternativene på telefonen kan tillate slike apper.';
  }

  @override
  String get updateInstall => 'Oppdater';

  @override
  String get updateInstallText => 'NeoPBX lukkes et øyeblikk. Anrop ringer igjen rett etterpå, også før du åpner den.';

  @override
  String get updateLook => 'Se etter oppdateringer';

  @override
  String get updateLooking => 'Ser etter oppdateringer…';

  @override
  String get updateNetwork =>
      'Android kunne ikke kontrollere oppdateringen. Koble telefonen til internett og prøv igjen.';

  @override
  String get updateNoPackage => 'Den nye versjonen har ingen pakke for denne enheten.';

  @override
  String get updateNoSpace => 'Det er ikke nok plass på telefonen til oppdateringen.';

  @override
  String get updateOtherApp => 'Appen som installerte NeoPBX, oppdaterer den også.';

  @override
  String get updateOwnBuild => 'Denne kopien er ikke laget av NeoPBX og får derfor ingen oppdateringer derfra.';

  @override
  String updateReady(String version) {
    return 'Versjon $version er klar.';
  }

  @override
  String get updateTitle => 'Oppdateringer';

  @override
  String get updateUpToDate => 'NeoPBX er oppdatert.';

  @override
  String updateWaitsWifi(String version) {
    return 'Versjon $version er ute. Den lastes ned når telefonen er på Wi-Fi.';
  }

  @override
  String get updateWifiOnly => 'Last ned bare over Wi-Fi';

  @override
  String get username => 'Brukernavn';

  @override
  String get voicemailAccessDenied => 'Du har ikke tilgang til å se eller endre denne talepostkassen.';

  @override
  String get voicemailActionFailed => 'Det gikk ikke. Prøv igjen.';

  @override
  String get voicemailActiveGreeting => 'Aktiv hilsen';

  @override
  String get voicemailAudioFailed => 'Opptaket kunne ikke spilles av. Prøv igjen.';

  @override
  String get voicemailAudioOutput => 'Lydutgang';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Lydutgang: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Av: innringere kan ikke legge igjen meldinger';

  @override
  String get voicemailBoxPicker => 'Talepostkasse';

  @override
  String get voicemailCallBack => 'Ring tilbake';

  @override
  String get voicemailChatUnavailable => 'Kunne ikke åpne chat med denne kollegaen.';

  @override
  String get voicemailColCaller => 'Innringer';

  @override
  String get voicemailColLength => 'Lengde';

  @override
  String get voicemailColReceived => 'Mottatt';

  @override
  String get voicemailDelete => 'Slett meldingen';

  @override
  String get voicemailDeletedDone => 'Meldingen ble slettet.';

  @override
  String get voicemailDeliveryAttach => 'En e-post med opptaket';

  @override
  String get voicemailDeliveryAttachDelete => 'En e-post med opptaket, og slett det etterpå';

  @override
  String get voicemailDeliveryNone => 'Ingen e-post';

  @override
  String get voicemailDeliveryNotify => 'En e-post med en lenke';

  @override
  String get voicemailEarpiece => 'Ørehøyttaler';

  @override
  String get voicemailEmptyFiltered => 'Ingen melding passer til filteret.';

  @override
  String get voicemailEmptyText => 'Meldinger til deg og postkassene du kan lytte til, vises her.';

  @override
  String get voicemailEmptyTitle => 'Ingen meldinger';

  @override
  String get voicemailFilterAll => 'Alle';

  @override
  String get voicemailFilterHeard => 'Avlyttet';

  @override
  String get voicemailFilterNew => 'Nye';

  @override
  String get voicemailForward => 'Videresend';

  @override
  String get voicemailForwardHint => 'Talepostkassen får en kopi; denne beholder meldingen.';

  @override
  String get voicemailForwardPick => 'Velg en talepostkasse';

  @override
  String get voicemailForwardTitle => 'Videresend meldingen';

  @override
  String voicemailForwardedDone(String box) {
    return 'En kopi ble sendt til $box.';
  }

  @override
  String get voicemailGreetingBusy => 'I en samtale';

  @override
  String get voicemailGreetingBusyHint => 'Spilles mens du er i en annen samtale.';

  @override
  String get voicemailGreetingByPhone => 'Spilt inn på telefonen';

  @override
  String get voicemailGreetingDefault => 'Standardmelding';

  @override
  String get voicemailGreetingDelete => 'Slett hilsenen';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Slette hilsenen $greeting? Standardmeldingen spilles igjen.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Slette denne hilsenen?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'Hilsenen $greeting ble slettet.';
  }

  @override
  String get voicemailGreetingName => 'Navnet ditt';

  @override
  String get voicemailGreetingNameHint => 'Sies i standardmeldingen i stedet for nummeret.';

  @override
  String get voicemailGreetingRecordedState => 'Spilt inn';

  @override
  String get voicemailGreetingTemporary => 'Midlertidig';

  @override
  String get voicemailGreetingTemporaryHint =>
      'Spilles i stedet for de andre så lenge den er slått på, for eksempel i ferien.';

  @override
  String get voicemailGreetingUnavailable => 'Ikke tilgjengelig';

  @override
  String get voicemailGreetingUnavailableHint => 'Spilles når ingen svarer eller ingen telefon er pålogget.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'Hilsenen $greeting ble lagret.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Lastet opp';

  @override
  String get voicemailGreetingsFailed => 'Hilsenene kunne ikke lastes inn.';

  @override
  String get voicemailGroupAdmin => 'Talepostkasse';

  @override
  String get voicemailGroupMenu => 'Innringingsmeny';

  @override
  String get voicemailGroupMenuDesc =>
      'Slå *97 på en telefon, eller ring inn utenfra og tast talepostkassen og PIN-koden.';

  @override
  String get voicemailGroupTemporary => 'Midlertidig hilsen';

  @override
  String get voicemailHeadphones => 'Hodetelefoner';

  @override
  String get voicemailLanguageDe => 'Tysk';

  @override
  String get voicemailLanguageDefault => 'Som avdelingen';

  @override
  String get voicemailLanguageEn => 'Engelsk';

  @override
  String get voicemailListFailed => 'Meldingene kunne ikke lastes inn.';

  @override
  String get voicemailListen => 'Lytt';

  @override
  String get voicemailLoadFailed => 'Talepostkassene dine kunne ikke lastes inn.';

  @override
  String get voicemailLoadMore => 'Vis flere';

  @override
  String get voicemailLockedUntil => 'Sperret etter feil PIN-koder til';

  @override
  String get voicemailMailAddressInvalid => 'Skriv inn en gyldig e-postadresse, eller la feltet stå tomt.';

  @override
  String get voicemailMarkHeard => 'Merk som avlyttet';

  @override
  String get voicemailMarkNew => 'Merk som ny';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX trenger mikrofonen for å spille inn en hilsen. Slå på Mikrofon for NeoPBX i telefoninnstillingene og prøv igjen.';

  @override
  String voicemailNewCount(String count) {
    return '$count nye';
  }

  @override
  String get voicemailNoBox => 'Kontoen din har ikke noe internnummer og derfor ingen talepostkasse.';

  @override
  String get voicemailNoForwardTargets => 'Ingen annen talepostkasse er tilgjengelig å videresende til.';

  @override
  String get voicemailPause => 'Pause';

  @override
  String get voicemailPinAgain => 'Den samme PIN-koden igjen';

  @override
  String get voicemailPinChange => 'Endre PIN-kode…';

  @override
  String get voicemailPinChoose => 'Velg en PIN-kode…';

  @override
  String get voicemailPinInvalid => 'Skriv inn 4 til 12 sifre.';

  @override
  String get voicemailPinMismatch => 'De to PIN-kodene er ikke like.';

  @override
  String get voicemailPinNew => 'Ny PIN-kode';

  @override
  String get voicemailPinRules => 'Bare sifre, minst fire. Gjentatte sifre, rekker som 1234 og internnummeret avvises.';

  @override
  String get voicemailPinSave => 'Lagre PIN-kode';

  @override
  String get voicemailPinSaved => 'PIN-koden ble lagret.';

  @override
  String get voicemailPinSetHelp => 'Talepostkassen har en PIN-kode.';

  @override
  String get voicemailPinUnsetHelp => 'Uten PIN-kode åpner talepostkassen bare fra sine egne telefoner.';

  @override
  String get voicemailPlay => 'Spill av';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Avspillingshastighet: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Spill inn på nytt';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'Spill inn $greeting';
  }

  @override
  String get voicemailRecording => 'Tar opp';

  @override
  String get voicemailScrubPosition => 'Posisjon i meldingen';

  @override
  String get voicemailSelectMessage => 'Velg en melding for å lytte og lese utskriften.';

  @override
  String get voicemailSetDelivery => 'E-post om nye meldinger';

  @override
  String get voicemailSetDeliveryHelp => 'Går til adressen nedenfor, ellers til kontoens adresse.';

  @override
  String get voicemailSetEnabled => 'Innringere kan legge igjen meldinger';

  @override
  String get voicemailSetEnabledHelp => 'Av: ingen når talepostkassen, og meldingslampen forblir slukket.';

  @override
  String get voicemailSetLanguage => 'Språk for meldingene';

  @override
  String get voicemailSetLanguageHelp => 'Det innringere og innringingsmenyen hører.';

  @override
  String get voicemailSetLocked => 'Sperring';

  @override
  String get voicemailSetMailAddress => 'E-postadresse';

  @override
  String get voicemailSetMailAddressHelp => 'Tom: adressen til kontoen din.';

  @override
  String get voicemailSetPin => 'PIN-kode';

  @override
  String get voicemailSetPlayCallerId => 'Si hvem som ringte før en melding';

  @override
  String get voicemailSetPlayReceivedAt => 'Si når en melding kom';

  @override
  String get voicemailSetSkipPin => 'Ingen PIN-kode fra mine egne telefoner';

  @override
  String get voicemailSetSkipPinHelp => '*97 på en av enhetene dine åpner talepostkassen med en gang.';

  @override
  String get voicemailSetTakeUnanswered => 'Ta anrop ingen svarer på';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Når ingen viderekoblingsregel tar et anrop som ikke besvares, er opptatt eller ikke finner noen telefon, havner det her.';

  @override
  String get voicemailSetTemporary => 'Spill av den midlertidige hilsenen';

  @override
  String get voicemailSetTemporaryHelp => 'Innringere hører den i stedet for de andre hilsenene.';

  @override
  String get voicemailSetTemporaryMissing => 'Spill inn eller last opp en midlertidig hilsen først.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'Innstillingene for talepostkassen er endret i mellomtiden. Nå vises det som gjelder; gjør endringen din på nytt.';

  @override
  String get voicemailSettingsSaved => 'Innstillinger for talepostkassen er lagret.';

  @override
  String get voicemailStateHeard => 'Avlyttet';

  @override
  String get voicemailStateNew => 'Ny';

  @override
  String get voicemailTabGreetings => 'Hilsener';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Talepost, $count nye';
  }

  @override
  String get voicemailTabSettings => 'Innstillinger';

  @override
  String get voicemailUnknownCaller => 'Ukjent innringer';

  @override
  String get voicemailUnlock => 'Avslutt sperringen';

  @override
  String get voicemailUnlocked => 'Sperringen ble avsluttet.';

  @override
  String get yesterday => 'I går';
}
