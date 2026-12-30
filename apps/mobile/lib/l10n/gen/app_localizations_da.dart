// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Danish (`da`).
class AppLocalizationsDa extends AppLocalizations {
  AppLocalizationsDa([String locale = 'da']) : super(locale);

  @override
  String get addAddress => 'Adresse';

  @override
  String get addChecking => 'Tjekker adressen';

  @override
  String get addErrorAppTooOld => 'Appen er for gammel til telefonsystemet. Opdater appen og prøv igen.';

  @override
  String get addErrorCertificate => 'Certifikatet for denne adresse er ikke gyldigt, så appen forbinder ikke.';

  @override
  String get addErrorEmpty => 'Skriv adressen først.';

  @override
  String get addErrorHttp => 'Appen forbinder kun via https.';

  @override
  String get addErrorInvalid => 'Det er ikke en adresse. Skriv den som pbx.example.com.';

  @override
  String get addErrorNetwork => 'Adressen kan ikke nås. Tjek den og forbindelsen.';

  @override
  String get addErrorNotNeopbx => 'Ingen NeoPBX svarer på denne adresse.';

  @override
  String get addErrorServerTooOld =>
      'Telefonsystemet er for gammelt til appen. Bed din administrator om at opdatere det.';

  @override
  String get addText => 'Skriv adressen på dit telefonsystem. Din administrator kan fortælle dig den.';

  @override
  String get answer => 'Besvar';

  @override
  String get askFirst => 'Spørg først';

  @override
  String get audio => 'Lyd';

  @override
  String get backToCall => 'Tilbage til opkaldet';

  @override
  String get barSettings => 'Indstillinger';

  @override
  String barSystem(String name) {
    return 'Telefonsystem: $name. Skift';
  }

  @override
  String get call => 'Ring op';

  @override
  String get callActionNotSent => 'Det gik ikke igennem. Serveren kan ikke nås.';

  @override
  String callAddBusy(String name) {
    return '$name er optaget';
  }

  @override
  String callAddDeclined(String name) {
    return '$name afviste';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name svarede ikke';
  }

  @override
  String get callAddNow => 'Tilføj til opkaldet';

  @override
  String get callAddPerson => 'Tilføj person';

  @override
  String callAddRinging(String name) {
    return 'Ringer hos $name…';
  }

  @override
  String get callAddTitle => 'Tilføj en person til opkaldet';

  @override
  String callAddUnavailable(String name) {
    return '$name kunne ikke træffes';
  }

  @override
  String callAnd(String first, String second) {
    return '$first og $second';
  }

  @override
  String get callControls => 'Opkaldsknapper';

  @override
  String callDoorCamera(String name) {
    return 'Kamera for $name';
  }

  @override
  String get callDoorNotOpened => 'Døren kunne ikke åbnes. Prøv igen.';

  @override
  String get callDoorOpen => 'Åbn døren';

  @override
  String get callDoorOpened => 'Døren er åbnet';

  @override
  String callElsewhereOnDevice(String device) {
    return 'I et opkald på din $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'Opkaldet kunne ikke overtages. Det bliver på $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Tag det her';

  @override
  String get callElsewhereTaking => 'Overtager opkaldet…';

  @override
  String get callEmergencyMayNotBeOut =>
      'Nødopkaldet er måske ikke gået ud. Brug en anden telefon, hvis du kan. Prøver stadig.';

  @override
  String get callEmergencyNotPlaced => 'Nødopkaldet gik ikke igennem. Brug en anden telefon.';

  @override
  String get callEmergencyOpen => 'Åbn telefonappen';

  @override
  String get callEmergencyText => 'Nødnumre ringes altid op via telefonens egen opkaldsapp, aldrig via NeoPBX.';

  @override
  String get callEmergencyThroughPbx => 'Denne enhed har ingen opkaldsapp, så nødopkaldet går gennem NeoPBX.';

  @override
  String get callEmergencyTitle => 'Nødopkald';

  @override
  String get callEmergencyUsePhone => 'Nødopkaldet er ikke gået ud endnu. Brug en anden telefon, hvis du kan.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Venter på forbindelsen, $seconds s tilbage';
  }

  @override
  String get callEndAnsweredElsewhere => 'Besvaret på en anden enhed.';

  @override
  String get callEndBusy => 'Linjen var optaget.';

  @override
  String get callEndDeclined => 'Opkaldet blev afvist.';

  @override
  String get callEndFailed => 'Opkaldet mislykkedes.';

  @override
  String get callEndLocal => 'Du afsluttede opkaldet.';

  @override
  String get callEndMicrophone => 'Opkaldet kræver en mikrofon.';

  @override
  String get callEndMoved => 'Flyttet til en anden enhed';

  @override
  String get callEndNetwork => 'Forbindelsen blev afbrudt.';

  @override
  String get callEndNoAnswer => 'Ingen svarede.';

  @override
  String get callEndNotFound => 'Dette nummer findes ikke.';

  @override
  String get callEndRemote => 'Den anden part lagde på.';

  @override
  String get callEndTransferred => 'Opkaldet blev viderestillet.';

  @override
  String get callEndUnavailable => 'Ingen kunne nås.';

  @override
  String get callErrorDeviceLimit =>
      'Du bruger allerede så mange enheder, som du må. Fjern en under Dine enheder i indstillingerne.';

  @override
  String get callErrorNetwork => 'Serveren kan ikke nås.';

  @override
  String get callErrorNoExtension => 'Din konto har endnu ikke et lokalnummer. Bed en administrator om et.';

  @override
  String get callErrorRegistrationRefused => 'Telefonsystemet afviste login.';

  @override
  String get callErrorSignedOut => 'Du blev logget ud. Log ind igen for at tage opkald.';

  @override
  String callFaxIn(String box) {
    return 'Indgående fax, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Udgående fax, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Side $page';
  }

  @override
  String get callFaxTaken => 'Faxen går til din faxboks.';

  @override
  String get callFindColleague => 'Find en kollega';

  @override
  String get callHandOver => 'Overdrag';

  @override
  String callHandOverTo(String name, String target) {
    return 'Overdrag $name til $target';
  }

  @override
  String get callHangUp => 'Læg på';

  @override
  String get callHangupDropped =>
      'Lagt på her, men pålægningen nåede ikke frem til serveren: den anden part kan stadig være forbundet.';

  @override
  String get callHangupNotSent =>
      'Lagt på her, men den anden part kan stadig være forbundet. Pålægningen sendes, så snart serveren er tilbage.';

  @override
  String get callHangupSent => 'Pålægningen nåede frem til serveren.';

  @override
  String get callHereNow => 'Dette opkald er her nu';

  @override
  String get callHoldAnswer => 'Parkér og besvar';

  @override
  String callIncomingFrom(String name) {
    return 'Indgående opkald fra $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Indgående på $line';
  }

  @override
  String get callJoin => 'Saml';

  @override
  String get callKeyOffOnHold => 'Virker, når du genoptager opkaldet';

  @override
  String get callKeyOffReconnecting => 'Virker igen, når opkaldet er tilbage';

  @override
  String get callKeyOffTwoCalls => 'Virker med ét opkald: saml eller afslut det andet først';

  @override
  String get callKeyOffUntilAnswered => 'Virker, når opkaldet er besvaret';

  @override
  String get callKeyUnconfirmed => 'Dit tastetryk er muligvis ikke nået frem.';

  @override
  String callMicChanged(String name) {
    return 'Mikrofonen er skiftet til $name';
  }

  @override
  String get callMicChangedUnnamed => 'Mikrofonen er skiftet til computerens standard';

  @override
  String get callMicMissing => 'Din mikrofon er slået fra: den anden part kan ikke høre dig.';

  @override
  String get callMicOpen => 'Åbn telefonens indstillinger';

  @override
  String get callMicText =>
      'NeoPBX skal bruge mikrofonen for at foretage og tage opkald. Slå Mikrofon til for NeoPBX i telefonens indstillinger, og kom så tilbage.';

  @override
  String get callMicTitle => 'Tillad mikrofonen';

  @override
  String get callMicTurnOn => 'Slå mikrofonen til';

  @override
  String get callMove => 'Flyt dette opkald';

  @override
  String get callMoveBack => 'Flyt tilbage til denne telefon';

  @override
  String get callMoveCall => 'Flyt opkald';

  @override
  String callMoveDone(String device) {
    return 'Opkaldet er flyttet til $device.';
  }

  @override
  String get callMoveFailed => 'Opkaldet kunne ikke flytte. Det bliver her.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device er optaget. Opkaldet bliver her.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device afviste. Opkaldet bliver her.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device svarede ikke. Opkaldet bliver her.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Ingen trykkede 1 på $device. Opkaldet bliver her.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device kan ikke nås. Opkaldet bliver her.';
  }

  @override
  String get callMoveMobile => 'Min mobil';

  @override
  String get callMoveNone => 'Ingen af dine andre enheder er forbundet.';

  @override
  String callMoveRinging(String device) {
    return 'Ringer på $device…';
  }

  @override
  String get callNoise => 'Støjdæmpning';

  @override
  String callNowOn(String device) {
    return 'Nu på $device';
  }

  @override
  String callOnHold(String time) {
    return 'Parkeret $time';
  }

  @override
  String get callPermAllow => 'Tillad';

  @override
  String get callPermBluetoothReason => 'NeoPBX skal bruge Bluetooth til at sende lyd til dit headset.';

  @override
  String get callPermMicReason => 'NeoPBX skal bruge mikrofonen, så den anden kan høre dig.';

  @override
  String get callPermNotificationsReason =>
      'NeoPBX skal bruge notifikationer for at vise indgående opkald på en låst skærm.';

  @override
  String get callQualityFair => 'Middel forbindelse';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Dårlig forbindelse';

  @override
  String get callQualityReasonJitter => 'ujævn forsinkelse (jitter)';

  @override
  String get callQualityReasonLatency => 'lang forsinkelse';

  @override
  String get callQualityReasonNoAudio => 'der kommer ingen lyd';

  @override
  String get callQualityReasonPacketLoss => 'højt pakketab';

  @override
  String callReconnecting(String seconds) {
    return 'Genforbinder, $seconds s';
  }

  @override
  String get callReply => 'Svar med en besked';

  @override
  String get callReplyBusy => 'Jeg er i et andet opkald. Læg venligst en besked.';

  @override
  String get callReplyChat => 'Kan du sende mig en chatbesked?';

  @override
  String get callReplyLater => 'Jeg ringer tilbage om et par minutter.';

  @override
  String get callReplyOwn => 'Eller skriv din egen';

  @override
  String get callReplySend => 'Send og afvis';

  @override
  String callReplyTitle(String name) {
    return 'Svar $name';
  }

  @override
  String get callResume => 'Genoptag';

  @override
  String get callRouteCar => 'Billyd';

  @override
  String get callRouteWired => 'Kablet headset';

  @override
  String get callSecondCall => 'Andet opkald';

  @override
  String get callSendNow => 'Viderestil nu';

  @override
  String get callSendVoicemail => 'Send til telefonsvarer';

  @override
  String get callStateConnecting => 'Forbinder';

  @override
  String get callStateDialing => 'Ringer op';

  @override
  String get callStateRemoteHeld => 'Sat på hold af den anden part';

  @override
  String get callStateRingingOut => 'Ringer';

  @override
  String get callSwap => 'Skift';

  @override
  String get callSystemInCall => 'I et opkald';

  @override
  String get callSystemIncoming => 'Indgående opkald';

  @override
  String get callSystemIncomingVideo => 'Indgående videoopkald';

  @override
  String get callSystemMuted => 'Lyd slået fra';

  @override
  String get callSystemOnHold => 'Parkeret';

  @override
  String get callSystemOnHoldMuted => 'Parkeret, lyd slået fra';

  @override
  String get callTakeFax => 'Tag som fax';

  @override
  String get callTonesSent => 'Sendte toner';

  @override
  String get callTransfer => 'Viderestil';

  @override
  String callTransferDone(String name, String target) {
    return '$name er nu hos $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'Viderestiller $name til $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Viderestil $name';
  }

  @override
  String get callVideo => 'Video';

  @override
  String get callWeak => 'Svag forbindelse';

  @override
  String get callWeakDelay => 'Svag forbindelse: din stemme kommer for sent frem';

  @override
  String get callWeakNote => 'Svag forbindelse: dit netværk mister lyd';

  @override
  String callWith(String name) {
    return 'Opkald med $name';
  }

  @override
  String get cancel => 'Annuller';

  @override
  String get carAddPerson => 'Tilføj en person';

  @override
  String get carAddTo => 'Føj til opkaldet';

  @override
  String get carAnswer => 'Besvar';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Ledig';

  @override
  String get carAway => 'Væk';

  @override
  String get carCall => 'Ring op';

  @override
  String get carCallBack => 'Ring tilbage';

  @override
  String carCalledLine(String line) {
    return 'Ringede til $line';
  }

  @override
  String get carCalling => 'Ringer op';

  @override
  String get carContacts => 'Kontakter';

  @override
  String get carDecline => 'Afvis';

  @override
  String get carDelete => 'Slet';

  @override
  String get carDiscordChannels => 'Discord-kanaler';

  @override
  String get carDoNotDisturb => 'Forstyr ikke';

  @override
  String get carEmptyRoom => 'Ingen i rummet';

  @override
  String get carFavourites => 'Favoritter';

  @override
  String get carHangUp => 'Læg på';

  @override
  String carHeldCall(String name) {
    return '$name, parkeret';
  }

  @override
  String get carHold => 'Parker';

  @override
  String get carInUse => 'I brug';

  @override
  String get carIncoming => 'Indgående';

  @override
  String get carIncomingCall => 'Indgående opkald';

  @override
  String get carLockedText => 'Lås NeoPBX op, når du holder parkeret.';

  @override
  String get carLockedTitle => 'NeoPBX er låst';

  @override
  String get carLoggedIn => 'Logget ind';

  @override
  String get carLoggedOut => 'Logget ud';

  @override
  String get carMarkHeard => 'Marker som hørt';

  @override
  String get carMarkNew => 'Marker som ny';

  @override
  String get carMeetingLocked => 'Låst';

  @override
  String get carMeetings => 'Møder og rum';

  @override
  String get carMicrophoneText =>
      'NeoPBX må ikke bruge mikrofonen. Tillad det i indstillingerne, når du holder parkeret.';

  @override
  String get carMissed => 'Ubesvarede';

  @override
  String get carMore => 'Mere';

  @override
  String get carMute => 'Slå lyd fra';

  @override
  String get carMuted => 'Lyd slået fra';

  @override
  String get carNeedsPin => 'Kræver en pinkode';

  @override
  String get carNewMessage => 'Ny';

  @override
  String get carNoCalls => 'Ingen opkald endnu';

  @override
  String get carNoColleagues => 'Ingen kolleger';

  @override
  String get carNoContacts => 'Ingen kontakter';

  @override
  String get carNoFavourites => 'Ingen favoritter endnu';

  @override
  String get carNoMeetings => 'Ingen møder i dag';

  @override
  String get carNoNumber => 'Intet nummer';

  @override
  String get carNoPhoneOnline => 'Ingen telefon online';

  @override
  String get carNoQueues => 'Du er ikke i nogen kø';

  @override
  String get carNoVoicemail => 'Ingen beskeder';

  @override
  String get carNotByPhone => 'Ikke via telefon';

  @override
  String get carOffline => 'Offline';

  @override
  String get carOfflineText => 'Intet netværk. NeoPBX forbinder igen af sig selv.';

  @override
  String get carOnCall => 'I et opkald';

  @override
  String get carOnHold => 'Parkeret';

  @override
  String get carOtherCalls => 'Andre opkald';

  @override
  String get carOutgoing => 'Udgående';

  @override
  String carPeopleInRoom(String count) {
    return '$count i rummet';
  }

  @override
  String get carPhoneSystem => 'Telefonanlæg';

  @override
  String get carPlay => 'Afspil';

  @override
  String get carQueues => 'Køer';

  @override
  String get carRecent => 'Seneste';

  @override
  String get carReconnecting => 'Genopretter forbindelse';

  @override
  String get carResume => 'Genoptag';

  @override
  String get carRinging => 'Ringer';

  @override
  String get carRooms => 'Konferencerum';

  @override
  String get carRunningNow => 'I gang nu';

  @override
  String get carSignedOutText => 'Log ind på NeoPBX, når du holder parkeret.';

  @override
  String get carSignedOutTitle => 'Ikke logget ind';

  @override
  String carStartsAt(String time) {
    return 'Starter kl. $time';
  }

  @override
  String get carStatus => 'Status';

  @override
  String get carStop => 'Stop';

  @override
  String get carSwap => 'Skift';

  @override
  String get carTalking => 'I opkald';

  @override
  String get carTeam => 'Team';

  @override
  String get carToday => 'I dag';

  @override
  String get carTransfer => 'Viderestil';

  @override
  String get carTransferTo => 'Viderestil til';

  @override
  String get carUnmute => 'Slå lyd til';

  @override
  String get carUnreachableText => 'Telefonanlægget svarer ikke. NeoPBX prøver igen af sig selv.';

  @override
  String get carVoicemail => 'Telefonsvarer';

  @override
  String carWaiting(String count) {
    return '$count venter';
  }

  @override
  String get carYourRoom => 'Dit rum';

  @override
  String get chatActionFailed => 'Det lykkedes ikke. Prøv igen.';

  @override
  String get chatAddMember => 'Tilføj';

  @override
  String get chatAddPeople => 'Tilføj personer';

  @override
  String get chatAttach => 'Vedhæft filer';

  @override
  String get chatAttachedFiles => 'Vedhæftede filer';

  @override
  String get chatBackToList => 'Tilbage til samtalerne';

  @override
  String get chatCameraOff =>
      'Kameraet er slået fra for NeoPBX. Slå Kamera til for NeoPBX i telefonens indstillinger, og prøv igen.';

  @override
  String get chatCameraUnavailable => 'Der er intet kamera på denne enhed.';

  @override
  String get chatCancelEdit => 'Stop redigering';

  @override
  String get chatCancelReply => 'Stop svar';

  @override
  String get chatChooseFile => 'Vælg en fil';

  @override
  String get chatChooseMembers => 'Vælg medlemmerne';

  @override
  String get chatChoosePerson => 'Vælg en person';

  @override
  String get chatChoosePhoto => 'Vælg et foto';

  @override
  String get chatClose => 'Markér som afsluttet';

  @override
  String get chatCloseText => 'Den fjernes fra de åbne lister. En ny besked fra personen starter en ny samtale.';

  @override
  String chatCloseTitle(String title) {
    return 'Markér $title som afsluttet?';
  }

  @override
  String get chatClosedDone => 'Samtalen blev markeret som afsluttet.';

  @override
  String get chatClosedNotice => 'Denne samtale er afsluttet. Åbn den igen for at svare.';

  @override
  String get chatContactOptedOut => 'Ønsker ikke beskeder (STOP)';

  @override
  String get chatConversationActions => 'Samtalehandlinger';

  @override
  String get chatConversations => 'Samtaler';

  @override
  String get chatCopied => 'Kopieret til udklipsholder';

  @override
  String get chatCopy => 'Kopiér';

  @override
  String get chatDayToday => 'I dag';

  @override
  String get chatDayYesterday => 'I går';

  @override
  String get chatDecline => 'Afvis';

  @override
  String get chatDelete => 'Slet';

  @override
  String get chatDeleteMessage => 'Slet besked';

  @override
  String get chatDeleteMessageText => 'Alle i samtalen ser, at en besked blev slettet. Teksten og filerne er væk.';

  @override
  String get chatDeleteMessageTitle => 'Slet denne besked?';

  @override
  String get chatDeleteText => 'Alle beskeder og filer i samtalen slettes for alle.';

  @override
  String chatDeleteTitle(String title) {
    return 'Slet $title?';
  }

  @override
  String get chatDeliveryDelivered => 'Leveret';

  @override
  String get chatDeliveryFailed => 'Ikke leveret';

  @override
  String get chatDeliveryQueued => 'Venter på at blive sendt';

  @override
  String get chatDeliverySent => 'Sendt';

  @override
  String get chatDepartment => 'Afdeling';

  @override
  String get chatDepartmentConversation => 'Alle i afdelingen';

  @override
  String chatDraftPrefix(String text) {
    return 'Kladde: $text';
  }

  @override
  String get chatEdit => 'Rediger';

  @override
  String get chatEdited => 'ændret';

  @override
  String get chatEditing => 'Redigerer din besked';

  @override
  String get chatEmptyText => 'Chats med dine kolleger og beskeder udefra vises her.';

  @override
  String get chatEmptyTitle => 'Ingen samtaler endnu';

  @override
  String get chatExtension => 'Lokalnummer';

  @override
  String get chatFileOpenFailed => 'Filen kunne ikke åbnes.';

  @override
  String chatFileTooLarge(String max) {
    return 'Filen er større end $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Denne filtype er ikke tilladt.';

  @override
  String chatFilesCount(String count) {
    return 'Filer: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Højst $max filer pr. besked.';
  }

  @override
  String get chatForbidden => 'Du har ikke tilladelse til dette.';

  @override
  String get chatGroupTitle => 'Gruppens navn';

  @override
  String get chatLeave => 'Forlad';

  @override
  String get chatLeaveText => 'Du kan ikke længere se gruppen og dens beskeder.';

  @override
  String chatLeaveTitle(String title) {
    return 'Forlad $title?';
  }

  @override
  String get chatLinkOpenFailed => 'Linket kunne ikke åbnes.';

  @override
  String get chatLoadFailed => 'Chatten kunne ikke indlæses.';

  @override
  String get chatLoadOlder => 'Indlæs ældre beskeder';

  @override
  String get chatLoadingConversations => 'Indlæser samtaler.';

  @override
  String get chatLoadingMembers => 'Indlæser medlemmer.';

  @override
  String get chatLoadingMessages => 'Indlæser beskeder.';

  @override
  String get chatLoadingPeople => 'Indlæser personer.';

  @override
  String chatLost(String title) {
    return 'Du kan ikke længere se samtalen $title.';
  }

  @override
  String get chatMakeAdmin => 'Gør til administrator';

  @override
  String get chatMakeMember => 'Gør til medlem';

  @override
  String get chatMakeOwner => 'Overdrag gruppen';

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
  String get chatMembersFailed => 'Medlemmerne kunne ikke indlæses.';

  @override
  String chatMembersTitle(String title) {
    return 'Medlemmer af $title';
  }

  @override
  String get chatMessageActions => 'Beskedhandlinger';

  @override
  String get chatMessageDeleted => 'Denne besked blev slettet.';

  @override
  String chatMessageTo(String title) {
    return 'Besked til $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Beskeder med $title';
  }

  @override
  String get chatMessagesMatching => 'Beskeder';

  @override
  String get chatMute => 'Slå lyd fra';

  @override
  String get chatMuted => 'Lydløs. Du hører kun om den, når en besked nævner dig.';

  @override
  String get chatNew => 'Ny samtale';

  @override
  String get chatNewDirect => 'Én person';

  @override
  String get chatNewGroup => 'En gruppe';

  @override
  String get chatNewKind => 'Samtale med';

  @override
  String get chatNewMessage => 'Ny besked';

  @override
  String chatNewMessageFrom(String name) {
    return 'Ny besked fra $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Ny samtale';

  @override
  String get chatNoConversation => 'Ingen åben samtale';

  @override
  String get chatNoConversationsFiltered => 'Ingen samtale passer.';

  @override
  String get chatNoMembers => 'Ingen medlemmer.';

  @override
  String get chatNoMessages => 'Ingen beskeder endnu. Skriv den første.';

  @override
  String get chatNoPeople => 'Der er endnu ingen, du kan chatte med.';

  @override
  String get chatNoPeopleFound => 'Ingen passer.';

  @override
  String get chatNoPermission => 'Du har ikke tilladelse til dette. Spørg en administrator.';

  @override
  String get chatNoSmsNumbers => 'Ingen af dine numre modtager SMS endnu.';

  @override
  String get chatNotificationChannel => 'Chatbeskeder';

  @override
  String get chatNotificationMarkRead => 'Markér som læst';

  @override
  String get chatNotificationReply => 'Svar';

  @override
  String get chatNotificationReplyHint => 'Skriv et svar';

  @override
  String get chatNumbersFailed => 'SMS-numrene kunne ikke indlæses.';

  @override
  String chatOfferedTo(String name) {
    return 'tilbudt $name';
  }

  @override
  String get chatOfferedToYou => 'tilbudt dig';

  @override
  String get chatOffline => 'Offline';

  @override
  String get chatOfflineQueued => 'Venter på forbindelse';

  @override
  String get chatOnline => 'Online';

  @override
  String get chatOpen => 'Åbn';

  @override
  String get chatOpenFile => 'Åbn fil';

  @override
  String get chatPeopleFailed => 'Personerne kunne ikke indlæses.';

  @override
  String chatPersonInfo(String name) {
    return 'Detaljer for $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Placeringsdata kunne ikke fjernes fra dette billede. Gem det som JPEG eller PNG, eller brug $chooseFile.';
  }

  @override
  String get chatPick => 'Vælg en samtale på listen.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Hurtige svar';

  @override
  String get chatReadOnlyNotice => 'Overtag samtalen for at svare.';

  @override
  String chatRemoveFile(String name) {
    return 'Fjern $name';
  }

  @override
  String get chatRemoveMember => 'Fjern';

  @override
  String get chatRemoveMemberText => 'Vedkommende kan ikke længere se gruppen og dens beskeder.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'Fjern $name?';
  }

  @override
  String get chatRename => 'Omdøb';

  @override
  String get chatRenameTitle => 'Omdøb gruppen';

  @override
  String get chatReopen => 'Genåbn';

  @override
  String get chatReply => 'Svar';

  @override
  String chatReplyingTo(String name) {
    return 'Svarer $name';
  }

  @override
  String get chatRetry => 'Prøv igen';

  @override
  String get chatRoleAdmin => 'Administrator';

  @override
  String get chatRoleMember => 'Medlem';

  @override
  String get chatRoleOwner => 'Ejer';

  @override
  String get chatSaveEdit => 'Gem';

  @override
  String get chatSaveFile => 'Gem fil';

  @override
  String get chatSearchConversations => 'Søg i samtaler';

  @override
  String get chatSearchPeople => 'Søg efter personer';

  @override
  String get chatSeen => 'Set';

  @override
  String get chatSend => 'Send';

  @override
  String get chatSendFailed => 'Beskeden kunne ikke sendes.';

  @override
  String get chatSending => 'Sender';

  @override
  String get chatShowAll => 'Alle';

  @override
  String get chatShowClosed => 'Afsluttede';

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
  String get chatSignedOut => 'Log ind igen for at læse og sende beskeder.';

  @override
  String get chatSmsFirstMessage => 'Første besked';

  @override
  String get chatSmsFrom => 'Send fra';

  @override
  String get chatSmsTo => 'Til nummer';

  @override
  String get chatSmsToHint => 'Som du ringer det op, fx 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS til $number';
  }

  @override
  String get chatSomeone => 'Nogen';

  @override
  String get chatStart => 'Start';

  @override
  String get chatStartFailed => 'Samtalen kunne ikke startes.';

  @override
  String get chatStateActive => 'Overtaget';

  @override
  String get chatStateClosed => 'Afsluttet';

  @override
  String get chatStateWaiting => 'Venter';

  @override
  String chatSystemClosed(String name) {
    return '$name markerede samtalen som afsluttet.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Afsluttet efter $days dage uden besked.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name vil gerne have beskeder igen.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name bad om ikke at få flere beskeder.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name oprettede gruppen $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name omdøbte gruppen til $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name tilføjede $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name forlod gruppen.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name fjernede $member.';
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
    return '$name overdrog gruppen til $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name åbnede samtalen igen.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name overtog samtalen.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name sendte samtalen tilbage til $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name overdrog samtalen til $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'En medarbejder afsluttede den besøgendes chat.';

  @override
  String get chatSystemVisitorLeft => 'Den besøgende forlod chatten.';

  @override
  String get chatSystemVisitorMissed => 'Ingen svarede i tide. Den besøgende fik tilbudt at efterlade en besked.';

  @override
  String get chatSystemVisitorOfflineMessage => 'Den besøgende efterlod en besked, da ingen var til stede.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Overtag';

  @override
  String get chatTakePhoto => 'Tag et foto';

  @override
  String chatTakenBy(String name) {
    return 'hos $name';
  }

  @override
  String get chatTeamArchived => 'Arkiveret til et backupmål';

  @override
  String chatTooLong(String max) {
    return 'Beskeden er længere end $max tegn.';
  }

  @override
  String get chatTranscriptHint => 'Lad feltet være tomt for ikke at sende mail.';

  @override
  String get chatTranscriptTo => 'Send udskriften pr. mail til';

  @override
  String get chatTransfer => 'Overdrag';

  @override
  String chatTransferBack(String name) {
    return 'Tilbage til $name, hvor den første, der svarer, tager den';
  }

  @override
  String get chatTransferFailed => 'Samtalen kunne ikke overdrages.';

  @override
  String chatTransferTitle(String title) {
    return 'Overdrag $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'Personer der skriver: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name skriver.';
  }

  @override
  String get chatUnmute => 'Slå lyd til';

  @override
  String get chatUploadFailed => 'Filen kunne ikke uploades.';

  @override
  String chatUploading(String percent) {
    return 'Uploader, $percent %';
  }

  @override
  String get chatWriteMessage => 'Skriv en besked';

  @override
  String get chatYou => 'Dig';

  @override
  String chatYouNamed(String name) {
    return '$name (dig)';
  }

  @override
  String get close => 'Luk';

  @override
  String get commonBack => 'Tilbage';

  @override
  String get commonContinue => 'Fortsæt';

  @override
  String get commonCopied => 'Kopieret til udklipsholder';

  @override
  String get commonDone => 'Færdig';

  @override
  String get commonLoading => 'Indlæser...';

  @override
  String get commonNobodyMatches => 'Ingen passer.';

  @override
  String get commonNone => 'Ingen';

  @override
  String get commonOff => 'Fra';

  @override
  String get commonOn => 'Til';

  @override
  String get commonReadOnlyPage => 'Du kan se denne side, men ikke ændre den.';

  @override
  String get commonRefresh => 'Opdater';

  @override
  String get commonRetry => 'Prøv igen';

  @override
  String get commonToday => 'I dag';

  @override
  String get commonYesterday => 'I går';

  @override
  String get contactKindFax => 'Fax';

  @override
  String get contactKindHome => 'Privat';

  @override
  String get contactKindMobile => 'Mobil';

  @override
  String get contactKindOther => 'Andet';

  @override
  String get contactKindWork => 'Arbejde';

  @override
  String get contactsCompany => 'Firma';

  @override
  String get contactsEmail => 'E-mail';

  @override
  String get contactsEmptyText => 'Kontakter fra dit telefonsystems telefonbog vises her.';

  @override
  String get contactsEmptyTitle => 'Ingen kontakter endnu';

  @override
  String get contactsLoadFailed => 'Telefonbogen kunne ikke indlæses.';

  @override
  String contactsMoreThanShown(String count) {
    return 'De første $count vises. Søg for at finde de andre.';
  }

  @override
  String get contactsNoMatch => 'Intet matcher søgningen.';

  @override
  String get contactsNotFound => 'Kontakt ikke fundet';

  @override
  String get contactsOnPhone => 'På denne telefon';

  @override
  String get contactsPermissionAllow => 'Tillad kontakter';

  @override
  String get contactsPermissionDeniedText =>
      'Adgang til kontakter er slået fra i telefonens indstillinger. Kontakter bliver på denne enhed og bliver aldrig uploadet.';

  @override
  String get contactsPermissionText => 'NeoPBX læser kun telefonens kontakter på denne enhed og uploader dem aldrig.';

  @override
  String get contactsPermissionTitle => 'Kontakter på denne telefon';

  @override
  String get contactsPersonal => 'Personlig';

  @override
  String get contactsPhoneEmptyText => 'Kontakter med et telefonnummer i telefonens adressebog vises her.';

  @override
  String get contactsPhoneEmptyTitle => 'Ingen kontakter på denne telefon';

  @override
  String get contactsPhonebook => 'Telefonbog';

  @override
  String get contactsSearch => 'Søg i kontakter';

  @override
  String get contactsSourceCompany => 'Firmatelefonbog';

  @override
  String get contactsSourcePersonal => 'Personlig telefonbog';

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
  String get decline => 'Afvis';

  @override
  String get deleteLabel => 'Slet';

  @override
  String get desktopAppLockHint =>
      'Låser åbning af appen med Windows Hello, Touch ID eller computerens adgangskode. Indgående opkald og notifikationer vises stadig.';

  @override
  String get desktopAppLockUnavailable => 'Konfigurer først Windows Hello eller Touch ID på denne computer.';

  @override
  String get desktopCallPageAnswered => 'Når jeg svarer';

  @override
  String desktopCallPageHint(String number) {
    return 'En webadresse med $number der, hvor opkalderens nummer skal stå, for eksempel en søgning i dit kundesystem. Lad feltet være tomt for ikke at åbne noget.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Indtast en webadresse, der begynder med https:// og indeholder $number én gang.';
  }

  @override
  String get desktopCallPageRinging => 'Når det ringer';

  @override
  String get desktopCallPageTitle => 'Side for indgående opkald';

  @override
  String get desktopClearSearch => 'Ryd søgning';

  @override
  String get desktopCloseToTray => 'Fortsæt efter lukning';

  @override
  String get desktopDock => 'Dok';

  @override
  String get desktopDockMainScreen => 'Hovedskærm';

  @override
  String desktopDockScreen(String number) {
    return 'Skærm $number';
  }

  @override
  String get desktopDockToEdge => 'Dok ved skærmkanten';

  @override
  String get desktopDockWhere => 'Hvor skal NeoPBX dokkes?';

  @override
  String get desktopDockWhereText =>
      'Der begynder andre skærme på begge sider af denne skærm. Vælg en skærm og en kant.';

  @override
  String get desktopEnrolAccountNote =>
      'Sørg for, at du stoler på dette telefonsystem, før du fortsætter. Det logger denne computer ind på den konto, der lavede koden.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Denne computer har allerede $account på dette telefonsystem. Hvis du fortsætter, erstattes det login.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Udskrifter venter i udskriftskøen, indtil du åbner NeoPBX.';

  @override
  String get desktopFaxBackgroundSwitch => 'Åbn NeoPBX, når noget udskrives';

  @override
  String get desktopFaxNotSaved => 'Printerindstillingerne kunne ikke gemmes. Indstil printeren igen.';

  @override
  String get desktopFaxPopupAdd => 'Tilføj sider';

  @override
  String get desktopFaxPopupAnother => 'Der kom en ny udskrift';

  @override
  String get desktopFaxPopupCancelled => 'Udskrivningen blev annulleret.';

  @override
  String get desktopFaxPopupMore => 'Flere muligheder';

  @override
  String get desktopFaxPopupNotAllowed => 'Denne konto må ikke sende faxer. Intet blev sendt.';

  @override
  String get desktopFaxPopupPrintout => 'Udskrift';

  @override
  String get desktopFaxPopupReceiving => 'Modtager udskriften';

  @override
  String get desktopFaxPopupWaitingServer => 'Venter på telefonsystemet.';

  @override
  String get desktopFaxPreviewReadyOff => 'Udskrifter vises omkring et sekund senere.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Hold faxeksemplet klar';

  @override
  String get desktopFaxPrintoutsLostOne => '1 udskrift gik tabt, da NeoPBX lukkede. Udskriv den igen.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return '$count udskrifter gik tabt, da NeoPBX lukkede. Udskriv dem igen.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 udskrift venter';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count udskrifter venter';
  }

  @override
  String get desktopFaxQuitBack => 'Tilbage';

  @override
  String get desktopFaxQuitDiscard => 'Afslut og kassér';

  @override
  String get desktopFaxQuitUnknown =>
      'Der kan være udskrifter i kø. Gå tilbage og tjek printeren, eller afslut og kassér dem.';

  @override
  String get desktopFaxQuitWaitingOne => '1 udskrift venter og bliver kasseret.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count udskrifter venter og bliver kasseret.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'En udskrift fra en anden konto blev fjernet. NeoPBX Fax tager kun imod udskrifter fra din konto.';

  @override
  String get desktopFaxRefusedFull =>
      'Udskriften blev ikke taget imod: For mange sider venter. Send eller annuller dem først.';

  @override
  String get desktopFaxRemove => 'Fjern printeren';

  @override
  String get desktopFaxSettingsTitle => 'Faxprinter';

  @override
  String get desktopFaxSetup => 'Opsæt printeren';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Genstart NeoPBX uden administratorrettigheder for at udskrive i baggrunden.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name er klar.';
  }

  @override
  String get desktopFaxStateBusy => 'Printeren sættes op';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'Faxprinteren er i brug på $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name virker som før. En administrator sætter den op én gang til for at gøre en opdatering færdig.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'En anden printer på denne computer har allerede faxprinterens navn. En administrator omdøber eller fjerner den og sætter derefter faxprinteren op.';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'Din konto må ikke tilføje printere. En administrator kan tillade det én gang.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Denne computer har intet udskriftssystem. Installer CUPS for at bruge faxprinteren.';

  @override
  String get desktopFaxStatePolicyOff => 'Din administrator har slået faxprinteren fra.';

  @override
  String get desktopFaxStatePortTaken =>
      'Et andet program bruger faxprinterens port. Konfigurer printeren for at flytte den til en ledig port.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'Faxprinteren kan ikke bruge den mappe, hvor NeoPBX gemmer sine data. Kontakt din administrator.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name er klar. Udskrifter venter i udskriftskøen, mens NeoPBX er lukket.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'En administrator skal sætte faxprinteren op igen.';

  @override
  String get desktopFaxStateSignedOut =>
      'Printeren vises, så snart du er logget ind på et telefonsystem, hvor du må sende faxer.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Din konto kan ikke fjerne $name. Bed en administrator om at fjerne den i computerens printerindstillinger.';
  }

  @override
  String get desktopFaxStorage => 'Faxprinteren har ikke adgang til nøgleringen. Lås den op, og prøv igen.';

  @override
  String get desktopFaxUnavailable =>
      'Faxprinteren er ikke tilgængelig. Kontrollér computerens printere, og prøv igen.';

  @override
  String get desktopFaxUnreadable => 'Udskriften kunne ikke læses. Udskriv den igen.';

  @override
  String get desktopIncomingTitle => 'Indgående opkald';

  @override
  String get desktopKeepInTray => 'Bliv ved med at køre i systembakken, når du lukker vinduet';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Skift';

  @override
  String get desktopKeySpace => 'Mellemrum';

  @override
  String get desktopLinkEmergency => 'Dette er et alarmnummer. Tjek det, før du ringer.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Fra et $scheme-link';
  }

  @override
  String get desktopLinkNoSystem => 'Tilføj først et telefonsystem, og åbn så linket igen.';

  @override
  String get desktopLinkPrefill => 'Sæt ind i tastaturet';

  @override
  String get desktopLinkTitle => 'Ring op fra telefonlink';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX skriver ingen log, fordi det ikke kan gøre denne mappe privat. Slet mappen, og genstart NeoPBX.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX skriver ingen log, fordi det ikke kan skrive i denne mappe. Kontrollér den ledige diskplads, og genstart NeoPBX.';

  @override
  String get desktopMicText =>
      'NeoPBX skal bruge mikrofonen for at foretage og modtage opkald. Tillad mikrofonen for NeoPBX i computerens indstillinger, og kom så tilbage.';

  @override
  String get desktopMoveBack => 'Flyt tilbage til denne computer';

  @override
  String get desktopNameOnComputer => 'Navn på denne computer';

  @override
  String get desktopNotifyPermissionOff => 'Notifikationer er slået fra i computerens indstillinger.';

  @override
  String get desktopOfflineTitle => 'Serveren kan ikke nås';

  @override
  String get desktopOpenLinks => 'Åbn telefonlinks (tel:, callto: og sip:) med NeoPBX';

  @override
  String get desktopOpenLogFolder => 'Åbn logmappe';

  @override
  String get desktopOpenSystemSettings => 'Åbn systemindstillinger';

  @override
  String get desktopPaperFailed => 'Denne computers printere kan ikke læses.';

  @override
  String desktopPaperRefused(String printers) {
    return 'En administrator har fjernet $printers. Slå dette fra og til for at tilbyde dem igen.';
  }

  @override
  String get desktopPaperSwitch => 'Udskriv modtagne faxer på denne computers printere';

  @override
  String get desktopPasskeyNone => 'Der blev ikke fundet nogen adgangsnøgle til dette telefonsystem på denne computer.';

  @override
  String get desktopPhoneLinks => 'Åbn telefonlinks med NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'Politikken på denne computer kan ikke læses: $reason. Faxprinteren og start ved login er slået fra, indtil den kan.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'Politikken på denne computer kan ikke læses: $reason. De indstillinger, den satte sidst, gælder stadig.';
  }

  @override
  String get desktopPolicyNote => 'Din administrator har fastsat nogle af disse indstillinger for denne computer.';

  @override
  String get desktopPolicyReasonJson => 'filen er ikke gyldig JSON';

  @override
  String get desktopPolicyReasonLink => 'filen er et link';

  @override
  String get desktopPolicyReasonOther => 'den kunne ikke kontrolleres';

  @override
  String get desktopPolicyReasonOwner => 'dens ejer er ikke administrator';

  @override
  String get desktopPolicyReasonSize => 'filen er for stor';

  @override
  String get desktopPolicyReasonUnchecked => 'filen kunne ikke kontrolleres på denne computer';

  @override
  String get desktopPolicyReasonWritable => 'andre konti kan ændre filen eller dens mappe';

  @override
  String desktopPolicyRefused(String reason) {
    return 'Der blev fundet en politikfil, men den bruges ikke: $reason.';
  }

  @override
  String get desktopPolicySet => 'Fastsat af din administrator';

  @override
  String desktopPopupOn(String line) {
    return 'På $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'En pålægning er endnu ikke nået frem til serveren, så den anden part kan stadig være forbundet. Hvis NeoPBX bliver ved med at køre, sender den pålægningen, så snart serveren er tilbage.';

  @override
  String get desktopRecoveryText =>
      'Hver kode logger dig ind én gang, hvis du ikke længere kan bruge denne computer. Opbevar dem et sikkert sted. Du ser dem kun nu.';

  @override
  String get desktopRemoveFromComputer => 'Fjern fra denne computer';

  @override
  String get desktopRingDevice => 'Ring på';

  @override
  String get desktopRingDeviceGone => 'Ikke tilsluttet: ringer på computerens udgang';

  @override
  String get desktopRingNeedsMicrophone => 'For at ringe i et headset skal NeoPBX have tilladelse til mikrofonen.';

  @override
  String get desktopRingToneSystem => 'Standard';

  @override
  String get desktopSameAsComputer => 'Som computeren';

  @override
  String get desktopSearchAccount => 'konto server adresse';

  @override
  String get desktopSearchBrowser => 'URL CRM websted browser opkalder';

  @override
  String get desktopSearchChat => 'chat forhåndsvisning privatliv beskeder';

  @override
  String get desktopSearchClipboard => 'udklipsholder indsæt nummer';

  @override
  String get desktopSearchDock => 'skærm monitor fastgør placering';

  @override
  String get desktopSearchLogout => 'log ud afbryd';

  @override
  String get desktopSearchPrinter => 'printer udskriv fax kø';

  @override
  String get desktopSearchShortcut => 'genvej tastaturgenvej tastekombination';

  @override
  String get desktopSearchSound => 'ring ringetone højttaler headset lydudgang enhed';

  @override
  String get desktopSearchStartup => 'opstart automatisk start login';

  @override
  String get desktopSearchStatus => 'tilstedeværelse tilgængelighed forstyr ikke';

  @override
  String get desktopSearchSupport => 'support hjælp fejlfinding logfiler';

  @override
  String get desktopSearchTheme => 'tema farve visning nattilstand';

  @override
  String get desktopSearchTray => 'proceslinje baggrund luk vindue';

  @override
  String get desktopSessionsEndThisComputer =>
      'Dette logger denne computer ud af telefonsystemet. Du kan logge ind igen senere.';

  @override
  String get desktopSessionsThisComputer => 'Denne computer';

  @override
  String get desktopSettingsKeyboard => 'Tastaturgenveje';

  @override
  String get desktopSettingsNoMatch => 'Ingen indstilling passer til søgningen.';

  @override
  String get desktopSettingsSearch => 'Søg i indstillinger';

  @override
  String get desktopSettingsSound => 'Lyd';

  @override
  String get desktopSetupPasskey => 'Brug en adgangsnøgle på denne computer';

  @override
  String get desktopShortcutCallSelection => 'Ring til det markerede nummer';

  @override
  String get desktopShortcutCopy => 'Kopiér et nummer i et hvilket som helst program, og tryk på genvejen.';

  @override
  String get desktopShortcutInvalid =>
      'Denne genvej virker ikke. Brug en ændringstast som Ctrl, Alt eller Skift med én tast, for eksempel Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Ingen';

  @override
  String get desktopShortcutPress => 'Tryk på tasterne, eller Tilbage for ingen';

  @override
  String get desktopShortcutSelect => 'Markér et nummer i et hvilket som helst program, og tryk på genvejen.';

  @override
  String get desktopShortcutTaken => 'Et andet program bruger denne genvej. Vælg en anden.';

  @override
  String get desktopShortcutWayland => 'Dette skrivebord giver ingen app genveje, mens et andet program er forrest.';

  @override
  String get desktopShortcutsTitle => 'Tastatur';

  @override
  String get desktopSignOutComputer => 'Log ud på denne computer';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Du får ikke flere opkald fra $name på denne computer, før du logger ind igen.';
  }

  @override
  String get desktopSignOutSystem => 'Log ud af dette telefonsystem';

  @override
  String get desktopStartAtSignIn => 'Start NeoPBX, når du logger på denne computer';

  @override
  String get desktopStartTitle => 'Start og telefonlinks';

  @override
  String get desktopStartup => 'Start ved login';

  @override
  String get desktopStripAskBeforeCall => 'Spørg før opkald fra bjælken';

  @override
  String desktopStripCallPerson(String name) {
    return 'Ring til $name?';
  }

  @override
  String get desktopStripEdge => 'Skærmkant';

  @override
  String get desktopStripEdgeLeft => 'Venstre';

  @override
  String get desktopStripEdgeRight => 'Højre';

  @override
  String get desktopStripFold => 'Fold sammen';

  @override
  String get desktopStripMacCovers =>
      'macOS holder ingen skærmkant fri til apps, så andre vinduer kan ligge under NeoPBX.';

  @override
  String get desktopStripNoDock =>
      'Dette skrivebord lader ikke apps have en plads ved skærmkanten, så NeoPBX åbner som et normalt vindue.';

  @override
  String get desktopStripOpen => 'Åbn';

  @override
  String get desktopStripSearch => 'Navn eller nummer';

  @override
  String desktopTrayCall(String name) {
    return 'Ring til $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Ring fra $system';
  }

  @override
  String get desktopTrayInCall => 'I et opkald';

  @override
  String get desktopTrayKeepRunning => 'Bliv ved med at køre';

  @override
  String get desktopTrayQuit => 'Afslut';

  @override
  String get desktopTrayReady => 'Klar til at ringe';

  @override
  String get desktopTrayRinging => 'Et opkald ringer';

  @override
  String get desktopTraySettings => 'Indstillinger…';

  @override
  String get desktopTrayShow => 'Vis NeoPBX';

  @override
  String get desktopUpdateBadSignature =>
      'En opdatering bestod ikke kontrollen: dens signatur er ikke fra NeoPBX. Intet blev installeret.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'Version $version er udkommet. Din administrator installerer den på denne computer.';
  }

  @override
  String get desktopUpdateByItself => 'Installer opdateringer, mens NeoPBX ikke er i brug';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX kunne ikke søge efter opdateringer. Den prøver igen senere.';

  @override
  String desktopUpdateFailed(String version) {
    return 'Version $version kunne ikke installeres. NeoPBX kører videre som før.';
  }

  @override
  String get desktopUpdateFailedShort => 'Opdatering mislykkedes';

  @override
  String desktopUpdateInstall(String version) {
    return 'Installer version $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'En tidligere softwareinstallation på denne computer blev afbrudt. En administrator skal køre »sudo dpkg --configure -a«, før opdateringen kan installeres.';

  @override
  String get desktopUpdateLocked => 'Et andet program installerer software lige nu. Prøv opdateringen igen senere.';

  @override
  String get desktopUpdateNoSpace => 'Der er ikke nok ledig plads på denne computer til opdateringen.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX kan ikke erstatte sig selv i sin mappe. Flyt AppImage-filen til en mappe, du kan ændre, for at få opdateringer.';

  @override
  String get desktopUpdateOthersOpen =>
      'En anden på denne computer har NeoPBX åben. Installer opdateringen, når de har lukket den.';

  @override
  String desktopUpdateReady(String version) {
    return 'Version $version er klar. NeoPBX genstarter for at bruge den.';
  }

  @override
  String get desktopUpdateRestart => 'Genstart nu';

  @override
  String get desktopUpdateWaiting =>
      'En opdatering af NeoPBX er allerede i gang på denne computer. Den installeres, når NeoPBX er lukket der.';

  @override
  String get desktopUpdateWaitsFax => 'En fax er stadig på vej til telefonsystemet. Genstart, når den er fremme.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX skal bruge mikrofonen for at optage en hilsen. Tillad mikrofonen for NeoPBX i computerens indstillinger, og prøv igen.';

  @override
  String get desktopWindowMaximize => 'Maksimer';

  @override
  String get desktopWindowMinimize => 'Minimer';

  @override
  String get desktopWindowRestore => 'Gendan';

  @override
  String dialCallAgain(String name, String number) {
    return 'Ring til $name igen, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'Ring til $name';
  }

  @override
  String get dialErase => 'Slet det sidste tegn';

  @override
  String dialExtension(String number) {
    return 'Lokalnummer $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Ring, udfylder $name';
  }

  @override
  String get dialHash => 'Firkant';

  @override
  String get dialNothingTyped => 'Intet skrevet';

  @override
  String get dialPad => 'Taltastatur';

  @override
  String get dialPaste => 'Indsæt';

  @override
  String get dialPasteNotANumber => 'Det indeholder ikke et telefonnummer.';

  @override
  String get dialPlaceholder => 'Skriv et navn eller nummer';

  @override
  String get dialPlus => 'Tilføj et plustegn';

  @override
  String get dialSmartPasteCallCopied => 'Ring til kopieret nummer';

  @override
  String get dialSmartPasteLabel => 'Nummer fra udklipsholder';

  @override
  String get dialStar => 'Stjerne';

  @override
  String get errorAddressBlocked => 'Forespørgsler fra din adresse er blokeret.';

  @override
  String get errorCertificateAuthority =>
      'Denne enhed har ikke tillid til den myndighed, der har udstedt certifikatet for denne adresse, så appen forbinder ikke.';

  @override
  String get errorCertificateExpired =>
      'Certifikatet for denne adresse er udløbet eller gælder ikke endnu, så appen forbinder ikke.';

  @override
  String get errorCertificateManaged =>
      'Har din organisation sin egen myndighed, indtaster administratoren den for NeoPBX i enhedsadministrationen.';

  @override
  String get errorCertificateName => 'Certifikatet på denne adresse tilhører en anden server, så appen forbinder ikke.';

  @override
  String get errorNetwork => 'Serveren kunne ikke nås. Tjek din forbindelse, og prøv igen.';

  @override
  String get errorNoPermission => 'Du har ikke tilladelse til dette. Spørg en administrator.';

  @override
  String get errorRateLimited => 'For mange forespørgsler. Vent lidt, og prøv igen.';

  @override
  String get errorServer => 'Der opstod en fejl på serveren. Prøv igen.';

  @override
  String get errorTryAgain => 'Prøv igen';

  @override
  String get faxActionFailed => 'Det lykkedes ikke. Prøv igen.';

  @override
  String get faxAllBoxes => 'Alle';

  @override
  String get faxAnswer => 'Svar med fax';

  @override
  String get faxApiNoExtension => 'Du skal have et lokalnummer for at sende faxer.';

  @override
  String get faxApiNumberNotAllowed =>
      'Dit lokalnummer må ikke ringe til dette nummer, så det kan heller ikke få en fax fra dig. Spørg en administrator.';

  @override
  String get faxApiNumberUnreachable => 'Ingen linje når dette nummer. Tjek nummeret, eller spørg en administrator.';

  @override
  String get faxApiPagesBusy => 'Serveren tegner mange faxsider lige nu. Prøv igen om et par sekunder.';

  @override
  String get faxApiRecipientEmergency => 'Faxer sendes aldrig til alarmnumre. Ring til nummeret i stedet.';

  @override
  String get faxApiRecipientHelpLine => 'Faxer sendes aldrig til hjælpelinjer. Ring til nummeret i stedet.';

  @override
  String get faxApiRecipientInternal => 'Dette interne nummer er ikke en faxboks. Skriv et faxnummer.';

  @override
  String get faxApiRecipientOwnBox => 'Det er boksens eget nummer. Skriv modtagerens faxnummer.';

  @override
  String get faxBack => 'Tilbage til faxer';

  @override
  String get faxCall => 'Ring op';

  @override
  String faxCancelMessage(String name) {
    return 'Faxen til $name bliver ikke sendt. Sider, der allerede er sendt, bliver hos modtageren.';
  }

  @override
  String get faxCancelTitle => 'Stop denne fax?';

  @override
  String get faxCancelled => 'Faxen blev stoppet.';

  @override
  String get faxCover => 'Forside';

  @override
  String get faxDelete => 'Slet';

  @override
  String get faxDeleteAsk => 'Slet…';

  @override
  String get faxDeleteMessage => 'Faxen fjernes for alle, der læser denne faxboks.';

  @override
  String faxDeleteTitle(String name) {
    return 'Slet faxen med $name?';
  }

  @override
  String get faxDeleted => 'Faxen blev slettet.';

  @override
  String get faxDocuments => 'Dokumenter';

  @override
  String get faxDownloadPdf => 'Hent som PDF';

  @override
  String get faxErrorBarred => 'Dette lokalnummer må ikke ringe til nummeret.';

  @override
  String get faxErrorBlocked => 'Nummeret er spærret.';

  @override
  String get faxErrorBusy => 'Linjen var optaget.';

  @override
  String get faxErrorCallLimit => 'En opkaldsgrænse for afsenderens lokalnummer er nået.';

  @override
  String get faxErrorCancelled => 'Faxen blev annulleret.';

  @override
  String get faxErrorDocumentError => 'Faxdokumentet kunne ikke læses.';

  @override
  String get faxErrorFailed => 'Faxen fejlede.';

  @override
  String get faxErrorFaxFailed => 'Faxmaskinerne kunne ikke gøre faxen færdig.';

  @override
  String get faxErrorHungUp => 'Den anden part lagde på under faxen.';

  @override
  String get faxErrorIncomplete => 'Ikke alle sider kom frem.';

  @override
  String get faxErrorInterrupted => 'Serveren genstartede, mens faxen kørte.';

  @override
  String faxErrorLineDropped(String page) {
    return 'Forbindelsen blev afbrudt ved side $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'Serveren genstartede under denne fax, så den kan være nået frem til modtageren. Spørg modtageren, før du sender den igen.';

  @override
  String get faxErrorNegotiationFailed => 'Faxene kunne ikke blive enige om, hvordan der sendes.';

  @override
  String get faxErrorNoAnswer => 'Ingen svarede.';

  @override
  String get faxErrorNoExtension => 'Afsenderen har intet lokalnummer.';

  @override
  String get faxErrorNoPages => 'Ingen side kom frem.';

  @override
  String get faxErrorNoRoute => 'Ingen udgående regel dækker dette nummer.';

  @override
  String get faxErrorNotAFax => 'Nummeret svarede ikke som en fax.';

  @override
  String get faxErrorRecipientInvalid => 'Faxer kan ikke gå til dette nummer.';

  @override
  String get faxErrorRefused => 'Opkald til dette nummer afvises.';

  @override
  String get faxErrorSenderLeft => 'Afsenderen må ikke længere sende fra denne boks.';

  @override
  String get faxErrorTimeout => 'Faxen tog for lang tid.';

  @override
  String get faxErrorTooLarge => 'Faxen var for stor til at gemme.';

  @override
  String get faxErrorTransmissionFailed => 'Siderne kom ikke fejlfrit igennem.';

  @override
  String get faxErrorTrunksFailed => 'Ingen trunk kunne tage opkaldet.';

  @override
  String get faxErrorUnavailable => 'Nummeret kunne ikke nås.';

  @override
  String get faxErrorUnknownNumber => 'Nummeret findes ikke.';

  @override
  String faxFileDown(String name) {
    return 'Flyt $name ned';
  }

  @override
  String faxFileRemove(String name) {
    return 'Fjern $name';
  }

  @override
  String faxFileUp(String name) {
    return 'Flyt $name op';
  }

  @override
  String get faxFiles => 'Filer';

  @override
  String get faxForward => 'Videresend med mail…';

  @override
  String faxForwardDomains(String domains) {
    return 'Kun adresser hos $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'navn@example.com';

  @override
  String get faxForwardSend => 'Videresend';

  @override
  String get faxForwardTitle => 'Videresend med mail';

  @override
  String get faxForwardTo => 'Til';

  @override
  String get faxForwardedOne => 'Faxen sendes med mail.';

  @override
  String get faxFrom => 'Fra';

  @override
  String get faxLeftMinute => 'cirka 1 minut tilbage';

  @override
  String faxLeftMinutes(String count) {
    return 'cirka $count minutter tilbage';
  }

  @override
  String get faxLeftSeconds => 'et par sekunder tilbage';

  @override
  String get faxLeftUnderMinute => 'under et minut tilbage';

  @override
  String get faxLoadFailed => 'Faxerne kunne ikke hentes.';

  @override
  String get faxMarkUnread => 'Markér som ulæst';

  @override
  String faxMore(String name) {
    return 'Mere til faxen med $name';
  }

  @override
  String get faxMyBox => 'Personlig';

  @override
  String get faxNew => 'Ny fax';

  @override
  String get faxNewTo => 'Ny fax til dette nummer';

  @override
  String get faxNoBoxText => 'Bed en administrator om en faxboks.';

  @override
  String get faxNoBoxTitle => 'Ingen faxboks';

  @override
  String get faxNoCamera => 'Enheden har intet kamera at scanne med.';

  @override
  String get faxNoPictures => 'Serveren kan ikke vise siderne. Hent PDF\'en for at læse faxen.';

  @override
  String get faxNone => 'Ingen faxer endnu.';

  @override
  String get faxNoneFound => 'Ingen fax passer.';

  @override
  String get faxNote => 'Note på forsiden';

  @override
  String get faxNotePlaceholder => 'En note til modtageren';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'Faxen til $name blev ikke sendt. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'Faxen til $name er sendt.';
  }

  @override
  String faxPage(String page) {
    return 'Side $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Side $page af $pages';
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
  String get faxPhotos => 'Billeder';

  @override
  String get faxPreview => 'Siderne, som modtageren får dem';

  @override
  String get faxPreviewEmpty => 'Tilføj et dokument eller forsiden for at se siderne.';

  @override
  String get faxPreviewLoading => 'Klargør siderne';

  @override
  String get faxPreviewTo => 'Skriv et faxnummer eller et navn for at begynde.';

  @override
  String get faxPrint => 'Udskriv';

  @override
  String get faxPrintAgain => 'Udskriv igen';

  @override
  String faxPrintCancelled(String printer) {
    return 'Ikke udskrevet: $printer blev fjernet.';
  }

  @override
  String get faxPrintElsewhere => 'Udskriv på en anden printer';

  @override
  String get faxPrintElsewhereNone => 'Ingen anden printer er klar.';

  @override
  String faxPrintFailed(String printer) {
    return 'Ikke udskrevet på $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Udskrevet på $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Udskrives på $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Måske allerede udskrevet på $printer. Se efter der, før du udskriver igen.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Venter på $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Kassér';

  @override
  String get faxPrintoutsDiscardMessage => 'De slettes fra denne computer. Udskriv dem igen for at sende dem.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Kassér den ventende udskrift?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Kassér $count ventende udskrifter?';
  }

  @override
  String get faxPrintoutsJoin => 'Føj dens sider til denne fax';

  @override
  String faxPrintoutsMoreOne(String count) {
    return '$count udskrift mere venter';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return '$count udskrifter mere venter';
  }

  @override
  String get faxPrintoutsOpen => 'Åbn';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count udskrift venter siden $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count udskrifter venter siden $time';
  }

  @override
  String get faxProgressConnected => 'Forbundet';

  @override
  String get faxProgressDialling => 'Ringer op';

  @override
  String faxProgressFailed(String reason) {
    return 'Ikke sendt. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Ikke modtaget. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Modtager side $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, prøver igen kl. $time ($attempt af $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Sender side $page af $pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Sender side $page af $pages';
  }

  @override
  String get faxProgressWaiting => 'Venter på at blive sendt';

  @override
  String get faxReasonBusy => 'Optaget';

  @override
  String get faxReasonCallLimit => 'Opkaldsgrænsen er nået';

  @override
  String get faxReasonFailed => 'Mislykkedes';

  @override
  String get faxReasonFaxFailed => 'Faxmaskinerne forstod ikke hinanden';

  @override
  String get faxReasonHungUp => 'Den anden part lagde på';

  @override
  String get faxReasonNoAnswer => 'Intet svar';

  @override
  String get faxReasonTimeout => 'Tog for lang tid';

  @override
  String get faxReasonTrunksFailed => 'Ingen ledig linje';

  @override
  String get faxReasonUnavailable => 'Kan ikke nås';

  @override
  String get faxReceived => 'modtaget';

  @override
  String get faxRefuseCorrupt => 'En fil kan ikke læses. Åbn den, gem den igen som PDF, og tilføj den igen.';

  @override
  String get faxRefuseFailed => 'Faxen kan ikke klargøres. Prøv igen om lidt.';

  @override
  String get faxRefuseNoExtension => 'Du skal have et lokalnummer for at sende faxer. Bed en administrator om et.';

  @override
  String get faxRefuseNumber => 'Det er ikke et faxnummer. Tjek det, og skriv det igen.';

  @override
  String get faxRefusePdf =>
      'Serveren kan ikke læse PDF-filer. Tilføj siderne som billeder, eller bed en administrator installere poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'Filerne er større end $size. Udelad nogle, eller scan dem med lavere opløsning.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'En fax har højst $pages sider. Udelad sider, eller send to faxer.';
  }

  @override
  String get faxRefuseUnsupported => 'Filen er hverken PDF eller billede. Gem den som PDF, og tilføj den igen.';

  @override
  String get faxRetried => 'Faxen sendes igen.';

  @override
  String get faxScan => 'Scan';

  @override
  String get faxScanAgain => 'Tag igen';

  @override
  String get faxScanCrop => 'Træk hjørnerne ud til sidens kanter.';

  @override
  String faxScanName(String page) {
    return 'Scanning $page';
  }

  @override
  String get faxScanUse => 'Brug siden';

  @override
  String get faxSearch => 'Søg i faxer';

  @override
  String get faxSearchPlaceholder => 'Navn, nummer eller emne';

  @override
  String get faxSend => 'Send fax';

  @override
  String get faxSendAgain => 'Send igen';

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
  String get faxStageDone => 'Færdig';

  @override
  String get faxStatusCancelled => 'Annulleret';

  @override
  String get faxStop => 'Stop faxen';

  @override
  String get faxSwitch => 'Telefonsvarer eller fax';

  @override
  String faxTabNew(String count) {
    return 'Telefonsvarer og fax, $count nye';
  }

  @override
  String get faxTo => 'Til';

  @override
  String get faxToChange => 'Vælg en anden modtager';

  @override
  String get faxToPlaceholder => 'Faxnummer eller navn';

  @override
  String get faxUnknownNumber => 'Ukendt nummer';

  @override
  String get faxUnread => 'ulæst';

  @override
  String forwardActiveAll(String number) {
    return 'Alle opkald går til $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Opkald ved optaget går til $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Ubesvarede opkald går til $number';
  }

  @override
  String get forwardTurnOff => 'Slå fra';

  @override
  String forwardingAllCallers(String when) {
    return '$when: alle opkaldere';
  }

  @override
  String get forwardingAllCallersShort => 'Alle opkaldere';

  @override
  String get forwardingBoxUnknown => 'En telefonsvarer, du ikke kan se';

  @override
  String get forwardingBusyNow => 'Optaget';

  @override
  String get forwardingCallerPattern => 'Opkaldere';

  @override
  String get forwardingCallerPatternHint =>
      'Et nummer, et lokalnummer, anonymous eller cifre med * i starten eller slutningen. Tomt for alle opkaldere.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Opkaldere: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'Viderestillingen er blevet ændret i mellemtiden. Her vises nu, hvad der gælder; foretag din ændring igen.';

  @override
  String get forwardingChooseBox => 'Vælg en telefonsvarer';

  @override
  String get forwardingChooseExtension => 'Vælg et lokalnummer';

  @override
  String get forwardingColDays => 'Dage';

  @override
  String get forwardingDaysEvery => 'Hver dag';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, $from til $to';
  }

  @override
  String get forwardingDaysWeekdays => 'Mandag til fredag';

  @override
  String get forwardingDaysWeekend => 'Weekend';

  @override
  String get forwardingDid => 'Kaldt nummer';

  @override
  String get forwardingDidHint => 'Kun opkald til dette nummer. Tomt for alle opkald.';

  @override
  String forwardingDidLine(String number) {
    return 'Til $number';
  }

  @override
  String get forwardingDndNote =>
      'Forstyr ikke lader ingen enheder ringe. Opkald går derhen, hvor reglerne nedenfor siger, eller slutter. I en time efter et nødopkald ringer opkald udefra alligevel, fordi alarmcentralen kan ringe tilbage.';

  @override
  String get forwardingDuration => 'Hvor længe';

  @override
  String get forwardingDurationHint => 'Derefter går status tilbage til den forrige.';

  @override
  String get forwardingDurationNone => 'Indtil jeg ændrer den';

  @override
  String get forwardingExceptionAdd => 'Tilføj undtagelse';

  @override
  String get forwardingExceptionAddTitle => 'Tilføj undtagelse';

  @override
  String get forwardingExceptionDelete => 'Slet';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Slet undtagelsen $name? Dens opkald følger igen statusreglerne.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Slet undtagelse';

  @override
  String get forwardingExceptionDeleted => 'Undtagelse slettet.';

  @override
  String get forwardingExceptionDestination => 'Hvor opkaldene går hen';

  @override
  String get forwardingExceptionEdit => 'Rediger';

  @override
  String get forwardingExceptionEditTitle => 'Rediger undtagelse';

  @override
  String get forwardingExceptionName => 'Navn';

  @override
  String get forwardingExceptionNameHint => 'Så du kan finde den igen, fx Kontor Hamborg.';

  @override
  String get forwardingExceptionSave => 'Gem undtagelse';

  @override
  String get forwardingExceptionSaved => 'Undtagelse gemt.';

  @override
  String get forwardingExceptionUnnamed => 'Uden navn';

  @override
  String get forwardingExceptionsEmpty => 'Ingen undtagelser. Alle opkald følger statusreglerne.';

  @override
  String get forwardingExceptionsNote =>
      'Undtagelser kommer før statusreglerne, i denne rækkefølge. Den første, der passer til opkalder, nummer og tid, tager opkaldet.';

  @override
  String get forwardingExceptionsTitle => 'Undtagelser';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: opkaldere udefra';
  }

  @override
  String get forwardingFollowHours => 'Skift status med åbningstiderne';

  @override
  String get forwardingFollowHoursHint =>
      'En status, der er sat i hånden, gælder, til åbningstiderne skifter næste gang.';

  @override
  String get forwardingFrom => 'Fra';

  @override
  String get forwardingHoursInvalid => 'Indtast begge tidspunkter eller ingen, og to forskellige tidspunkter.';

  @override
  String get forwardingHoursNote =>
      'Uden dage gælder hver dag. Uden tidspunkter gælder hele dagen. Tidspunkterne gælder i afdelingens tidszone.';

  @override
  String get forwardingHoursTitle => 'Dage og tidspunkter';

  @override
  String get forwardingIgnoreRingGroups => 'Udelad mig fra opkald til ringegrupper';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: opkaldere fra dette telefonsystem';
  }

  @override
  String get forwardingLoadFailed => 'Det kunne ikke indlæses.';

  @override
  String get forwardingMessage => 'Besked';

  @override
  String get forwardingMessageHint => 'Andre ser den ved din status, fx Tilbage kl. 14.';

  @override
  String get forwardingMobileConfirm => 'Tag imod opkald på mobilen med 1';

  @override
  String get forwardingMobileConfirmHint =>
      'Mobilen hører en tone og tager opkaldet med 1. Svarer mobilens telefonsvarer, tæller opkaldet som ubesvaret.';

  @override
  String get forwardingMobileNumber => 'Mobilnummer';

  @override
  String get forwardingMobileNumberHint =>
      'Nummeret, Min mobil ringer til. Opkaldet går ud som et opkald, du selv foretager, med din opkaldsspærring.';

  @override
  String get forwardingMobileTitle => 'Min mobil';

  @override
  String get forwardingMultipleCalls => 'Tag imod flere opkald under et opkald';

  @override
  String get forwardingMultipleCallsHint => 'Fra: mens du er i et opkald, følger nye opkald reglen for optaget.';

  @override
  String get forwardingNameCustom1 => 'Navn på den første egne status';

  @override
  String get forwardingNameCustom2 => 'Navn på den anden egne status';

  @override
  String get forwardingNamesNote => 'Dine navne til de to egne statusser. Tomt bruger telefonsystemets navn.';

  @override
  String get forwardingNamesTitle => 'Navne på statusser';

  @override
  String get forwardingNoExtension =>
      'Din konto har intet lokalnummer og derfor ingen status eller viderestilling. Bed en administrator om et.';

  @override
  String get forwardingOfficeHoursTitle => 'Åbningstider';

  @override
  String get forwardingPickPlace => 'Vælg et mål';

  @override
  String get forwardingPush => 'Giv apps besked om indgående opkald';

  @override
  String get forwardingQueues => 'Køer';

  @override
  String get forwardingQueuesHint =>
      'Hvad denne status gør med dine kølogins. Log ud tager dig ud af dine køer og ind igen, når du vælger en status, der ikke logger ud.';

  @override
  String get forwardingQueuesKeep => 'Lad dem være';

  @override
  String get forwardingQueuesLogIn => 'Log mig på mine køer';

  @override
  String get forwardingQueuesLogOut => 'Log mig af mine køer';

  @override
  String get forwardingRebound => 'Ring her igen, hvis ingen svarer der';

  @override
  String get forwardingRingDevices => 'Lad mine enheder ringe';

  @override
  String get forwardingRingDevicesHint => 'Fra sender hvert opkald straks til reglen for intet svar.';

  @override
  String get forwardingRingMobile => 'Lad min mobil ringe samtidig';

  @override
  String get forwardingRingMobileHint => 'Kræver et mobilnummer nedenfor.';

  @override
  String get forwardingRingSeconds => 'Ringetid i sekunder';

  @override
  String get forwardingRingSecondsHint =>
      'Hvor længe enhederne ringer, før et opkald tæller som ubesvaret. 0 bruger lokalnummerets ringetid.';

  @override
  String get forwardingRingSecondsInvalid => 'Ringetiden er 0 eller 5 til 600 sekunder.';

  @override
  String get forwardingRulesNote =>
      'Vælg en status, og angiv hvor dens opkald går hen. Opkaldere fra dette telefonsystem og udefra kan gå forskellige steder hen.';

  @override
  String get forwardingRulesTitle => 'Viderestilling efter status';

  @override
  String get forwardingSameForAll => 'Det samme for alle opkaldere';

  @override
  String get forwardingSave => 'Gem viderestilling';

  @override
  String get forwardingSaveFailed => 'Viderestillingen kunne ikke gemmes.';

  @override
  String get forwardingSaved => 'Viderestilling gemt.';

  @override
  String get forwardingSendTo => 'Send opkaldene til';

  @override
  String get forwardingSkipHolidays => 'Ikke på helligdage';

  @override
  String get forwardingStatusCustom1 => 'Frokost';

  @override
  String get forwardingStatusCustom2 => 'Forretningsrejse';

  @override
  String get forwardingTargetBusy => 'Optagettone';

  @override
  String get forwardingTargetCallFlow => 'Opkaldsflow';

  @override
  String get forwardingTargetExtension => 'Et andet lokalnummer';

  @override
  String get forwardingTargetExternal => 'Eksternt nummer';

  @override
  String get forwardingTargetFax => 'Faxboks';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'En regel for $status mangler lokalnummer eller nummer.';
  }

  @override
  String get forwardingTargetMenu => 'Menu';

  @override
  String get forwardingTargetMissing => 'Vælg et lokalnummer, eller indtast et nummer.';

  @override
  String get forwardingTargetMyMobile => 'Min mobil';

  @override
  String get forwardingTargetNone => 'Ingen steder, afslut opkaldet';

  @override
  String get forwardingTargetQueue => 'Kø';

  @override
  String get forwardingTargetRingGroup => 'Ringegruppe';

  @override
  String get forwardingTargetUnknown => 'Et mål, du ikke kan se';

  @override
  String get forwardingTargetVoicemail => 'Telefonsvarer';

  @override
  String get forwardingTo => 'Til';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Indtil $at, derefter $status';
  }

  @override
  String get forwardingWhenBreak => 'I pauser';

  @override
  String get forwardingWhenBusy => 'Ved optaget';

  @override
  String get forwardingWhenBusyHint => 'Når du ikke tager flere opkald eller afviser et.';

  @override
  String get forwardingWhenClosed => 'Uden for åbningstid';

  @override
  String get forwardingWhenHoliday => 'På helligdage';

  @override
  String get forwardingWhenNoAnswer => 'Når ingen svarer';

  @override
  String get forwardingWhenNoAnswerHint => 'Efter ringetiden, eller straks når ingen enhed ringer.';

  @override
  String get forwardingWhenOpen => 'I åbningstiden';

  @override
  String get forwardingWhenTimes => 'På dage og tidspunkter';

  @override
  String get forwardingWhenUnregistered => 'Når ingen enhed er online';

  @override
  String get forwardingWhenUnregisteredHint => 'Når ingen af dine telefoner, apps eller webtelefoner er logget på.';

  @override
  String get hold => 'Parkér';

  @override
  String get keypad => 'Tastatur';

  @override
  String get knockAdmit => 'Lukke ind';

  @override
  String knockCount(String count) {
    return 'Venter: $count';
  }

  @override
  String get knockDeny => 'Afvis';

  @override
  String get knockFailed => 'Det virkede ikke. Prøv igen.';

  @override
  String get knockJoin => 'Deltag';

  @override
  String knockMore(String count) {
    return '$count mere venter';
  }

  @override
  String get knockNone => 'Ingen venter nu';

  @override
  String get knockNotice => 'Nogen venter på dit møde';

  @override
  String get knockPersonal => 'Personligt rum';

  @override
  String get knockTitle => 'Personer, der venter på dine møder';

  @override
  String get microphone => 'Mikrofon';

  @override
  String get mute => 'Slå lyd fra';

  @override
  String get password => 'Adgangskode';

  @override
  String get phoneDeviceDisabled => 'Denne enhed er slået fra til opkald. Bed en administrator om at slå den til.';

  @override
  String get phoneDeviceRemoved =>
      'Denne enhed blev fjernet. Opret forbindelse igen for at foretage og modtage opkald her.';

  @override
  String get phoneNoCalls => 'Ingen opkald på denne enhed lige nu.';

  @override
  String get phoneReplaced => 'Telefonen blev åbnet i en anden kopi af denne app.';

  @override
  String get phoneServerRefused => 'Serveren accepterede ikke denne enhed.';

  @override
  String get phoneSetupCopy => 'Kopiér link';

  @override
  String get phoneSetupExpired => 'Opsætningslinket er udløbet.';

  @override
  String get phoneSetupHide => 'Skjul';

  @override
  String get phoneSetupLink => 'Link til opsætning af telefonappen';

  @override
  String get phoneSetupQr => 'QR-kode til opsætning af telefonappen';

  @override
  String get phoneSetupReplace => 'Erstat';

  @override
  String get phoneSetupScan => 'Scan koden i NeoPBX-appen. Linket virker én gang og udløber efter fem minutter.';

  @override
  String get phoneSetupShow => 'Vis QR-kode';

  @override
  String get phoneSetupTitle => 'Konfigurer telefonappen';

  @override
  String get phoneSignInUnreadable => 'Appen kan ikke læse det gemte login. Lås nøgleringen op, eller log ind igen.';

  @override
  String get pushCheckBattery => 'Batterisparing kan forhindre opkald i at ringe, når NeoPBX er i baggrunden.';

  @override
  String get pushCheckDoNotDisturb =>
      'Forstyr ikke holder opkald tilbage. Tillad opkald fra alle for at høre dem ringe.';

  @override
  String get pushCheckFullScreen => 'Opkald kan ikke fylde skærmen, når telefonen er låst.';

  @override
  String get pushCheckMicrophone => 'Mikrofonen er slået fra for NeoPBX. Den anden part kan ikke høre dig.';

  @override
  String get pushCheckNotifications =>
      'Notifikationer er slået fra for NeoPBX. Opkald vises måske ikke, når appen er lukket.';

  @override
  String get pushChecksOk => 'Intet på denne telefon forhindrer opkald i at ringe.';

  @override
  String get pushChecksText => 'Tjek at opkald når frem til denne telefon, når NeoPBX er lukket.';

  @override
  String get pushChecksTitle => 'Opkald når appen er lukket';

  @override
  String get pushEndedOffline => 'Opkaldet sluttede, mens denne telefon var offline.';

  @override
  String get pushNewFax => 'Ny fax';

  @override
  String get pushNewVoicemail => 'Ny talebesked';

  @override
  String get pushOnlyWhileOpen =>
      'Denne version har ingen push-tjeneste, så opkald kommer kun igennem, mens NeoPBX er åben.';

  @override
  String get pushProvisionalCaller => 'NeoPBX-opkald';

  @override
  String get pushTestButton => 'Send et testopkald til denne telefon';

  @override
  String get pushTestCallName => 'NeoPBX-testopkald';

  @override
  String get pushTestLost =>
      'Testopkaldet forlod telefonsystemet, men nåede ikke frem til denne telefon. Tjek punkterne ovenfor.';

  @override
  String get pushTestRang => 'Testopkaldet ringede på denne telefon.';

  @override
  String get pushTestRefused => 'Push-tjenesten afviste testopkaldet. Bed din administrator om at tjekke push-relayet.';

  @override
  String get pushTestSent => 'Luk appen eller lås telefonen nu. Testopkaldet ringer om 10 sekunder.';

  @override
  String get pushTestUnknown => 'Telefonsystemet kan ikke sige, hvad der skete med testopkaldet.';

  @override
  String get pushTestWaiting => 'Testopkaldet er på vej.';

  @override
  String get queuesActionFailed => 'Det lykkedes ikke. Prøv igen.';

  @override
  String get queuesEndBreak => 'Afslut pause';

  @override
  String get queuesLogInAll => 'Log ind i alle';

  @override
  String get queuesLogOutAll => 'Log ud af alle';

  @override
  String get queuesLoggedIn => 'Logget ind';

  @override
  String queuesLoggedInTo(String name) {
    return 'Logget ind i $name';
  }

  @override
  String get queuesMineFailed => 'Dine køer kunne ikke indlæses.';

  @override
  String get queuesOnBreakSince => 'På pause siden';

  @override
  String get queuesStateAvailable => 'Ledig';

  @override
  String get queuesStateBusy => 'I samtale';

  @override
  String get queuesStateLoggedOut => 'Logget ud';

  @override
  String get queuesStateOnBreak => 'På pause';

  @override
  String get queuesStateRinging => 'Ringer';

  @override
  String get queuesStateWrapUp => 'Efterbehandling';

  @override
  String get queuesTakeBreak => 'Hold pause';

  @override
  String get queuesTitle => 'Mine køer';

  @override
  String get readOnlyPage => 'Du kan se denne side, men ikke ændre den.';

  @override
  String get recentAddContact => 'Tilføj til kontakter';

  @override
  String get recentAll => 'Alle';

  @override
  String get recentCallBack => 'Ring tilbage';

  @override
  String get recentContactsDenied => 'Tillad kontakter i telefonens indstillinger for at gemme dette nummer.';

  @override
  String get recentCopyNumber => 'Kopiér nummer';

  @override
  String get recentDetailFailed => 'Opkaldets detaljer kunne ikke hentes.';

  @override
  String get recentEarpiece => 'Ørestykke';

  @override
  String get recentElsewhere => 'Besvaret af en anden';

  @override
  String get recentEmptyIncoming => 'Ingen indgående opkald.';

  @override
  String get recentEmptyMissed => 'Ingen ubesvarede opkald.';

  @override
  String get recentEmptyOutgoing => 'Ingen udgående opkald.';

  @override
  String get recentEmptyText => 'Opkald, du foretager og tager på dine enheder, vises her.';

  @override
  String get recentEmptyTitle => 'Ingen opkald endnu';

  @override
  String get recentFactCall => 'Opkald';

  @override
  String get recentFactDevice => 'Enhed';

  @override
  String get recentFactLength => 'Længde';

  @override
  String get recentFactLine => 'Linje';

  @override
  String get recentFactQuality => 'Kvalitet';

  @override
  String get recentFactQueue => 'Kø';

  @override
  String get recentFactWhen => 'Hvornår';

  @override
  String get recentHelpLine => 'Hjælpelinje';

  @override
  String get recentHiddenNumber => 'Skjult nummer';

  @override
  String get recentIncoming => 'Indgående';

  @override
  String get recentLoadFailed => 'Opkaldene kunne ikke indlæses.';

  @override
  String get recentLoadMore => 'Indlæs flere';

  @override
  String get recentMissed => 'Ubesvaret';

  @override
  String get recentMissedAsFax => 'Ubesvaret opkald, lød som en faxmaskine';

  @override
  String get recentNoExtension => 'Din konto har ikke noget lokalnummer endnu.';

  @override
  String get recentOpenDialPad => 'Åbn tastaturet';

  @override
  String get recentOutgoing => 'Udgående';

  @override
  String get recentPause => 'Pause';

  @override
  String get recentPlay => 'Afspil';

  @override
  String get recentPlayerFailed => 'Lyden kunne ikke afspilles.';

  @override
  String get recentPosition => 'Position';

  @override
  String get recentRecordingForbidden => 'Du kan ikke lytte til optagelser på denne server.';

  @override
  String get recentRecordingProcessing => 'Optagelsen gøres klar.';

  @override
  String get recentRecordingTitle => 'Optagelse';

  @override
  String get recentSavedContact => 'Gemt i kontakter';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Taler $channel';
  }

  @override
  String get recentSummaryTitle => 'Resumé';

  @override
  String get recentTranscribe => 'Transskriber';

  @override
  String get recentTranscriptLoadFailed => 'Transskriptionen kunne ikke indlæses.';

  @override
  String get recentTranscriptNone => 'Der er ingen transskription.';

  @override
  String get recentTranscriptPending => 'Transskriptionen laves.';

  @override
  String get recentTranscriptSilent => 'Ingen talte i den.';

  @override
  String get recentTranscriptTitle => 'Transskription';

  @override
  String get record => 'Optag';

  @override
  String get recordingsActionFailed => 'Det lykkedes ikke. Prøv igen.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from til $to';
  }

  @override
  String get recordingsDelete => 'Slet';

  @override
  String get recordingsDeleteConfirm => 'Optagelsen slettes på serveren og i arkivet. Det kan ikke fortrydes.';

  @override
  String get recordingsDeleteTitle => 'Slet denne optagelse?';

  @override
  String get recordingsEmpty => 'Der er endnu ikke optaget noget opkald.';

  @override
  String get recordingsLoadFailed => 'Optagelserne kunne ikke indlæses.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: ikke optaget';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: ikke optaget fra $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: ikke optaget fra $from til $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: ikke optaget indtil $to';
  }

  @override
  String get recordingsNotPlayable => 'Denne optagelse har ingen fil at afspille.';

  @override
  String get recordingsTitle => 'Optagelser';

  @override
  String get recoveryCode => 'Gendannelseskode';

  @override
  String get refresh => 'Opdater';

  @override
  String get retry => 'Prøv igen';

  @override
  String get save => 'Gem';

  @override
  String get sessionsAppHeading => 'Appsessioner';

  @override
  String get sessionsBrowserHeading => 'Browsersessioner';

  @override
  String get sessionsBrowserWebOnly => 'Browsersessioner kan kun ses og afsluttes i webkonsollen.';

  @override
  String get sessionsEmpty => 'Ingen sessioner.';

  @override
  String get sessionsEnd => 'Afslut';

  @override
  String get sessionsEndFailed => 'Sessionen kunne ikke afsluttes.';

  @override
  String get sessionsEndThisPhone =>
      'Dette logger denne telefon ud af dette telefonsystem. Du kan logge ind igen senere.';

  @override
  String sessionsLastSeen(String time) {
    return 'Sidst aktiv: $time';
  }

  @override
  String get sessionsLoadFailed => 'Sessionerne kunne ikke indlæses.';

  @override
  String get sessionsOwnNote => 'Hvor din konto er logget ind lige nu.';

  @override
  String get sessionsSignOutEverywhere => 'Log ud overalt…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Hver session for din konto slutter, også denne. Derefter logger du ind igen.';

  @override
  String sessionsStartedAt(String date) {
    return 'Logget ind $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Logget ind $date fra $ip';
  }

  @override
  String get sessionsTitle => 'Sessioner';

  @override
  String get sessionsUnknownDevice => 'Ukendt browser';

  @override
  String get settingsAbout => 'Om';

  @override
  String get settingsAllowNotifications => 'Tillad notifikationer';

  @override
  String get settingsAppLock => 'Applås';

  @override
  String get settingsAppLock15m => '15 minutter';

  @override
  String get settingsAppLock1m => '1 minut';

  @override
  String get settingsAppLock30m => '30 minutter';

  @override
  String get settingsAppLock5m => '5 minutter';

  @override
  String get settingsAppLockAfter => 'Lås efter';

  @override
  String get settingsAppLockHint =>
      'Låser åbning af appen med fingeraftryk, ansigtsgenkendelse eller telefonens skærmlås og skjuler indhold i app-skifteren. Indgående opkald og notifikationer vises fortsat.';

  @override
  String get settingsAppLockImmediately => 'Straks';

  @override
  String get settingsAppLockUnavailable =>
      'Indstil først fingeraftryk, ansigtsgenkendelse eller skærmlås i telefonens indstillinger.';

  @override
  String get settingsAppLockedReason => 'Lås NeoPBX op';

  @override
  String get settingsAppLockedTitle => 'NeoPBX er låst';

  @override
  String get settingsAppUnlock => 'Lås op';

  @override
  String get settingsAppearance => 'Udseende';

  @override
  String get settingsCallWaiting => 'Banke på';

  @override
  String get settingsCalls => 'Opkald';

  @override
  String get settingsClose => 'Luk indstillinger';

  @override
  String get settingsDefaultRoute => 'Standard lydudgang';

  @override
  String get settingsDeviceOffline => 'Offline';

  @override
  String get settingsDeviceOnline => 'Online';

  @override
  String get settingsDevicesEmpty => 'Ingen registrerede enheder.';

  @override
  String get settingsDevicesHeading => 'Registrerede enheder';

  @override
  String get settingsDevicesNoPermission => 'Kun administratorer kan se enhederne på dette telefonsystem.';

  @override
  String get settingsDiagnostics => 'Gem diagnostik';

  @override
  String get settingsDiagnosticsFailed => 'Kunne ikke gemme diagnostikfilen.';

  @override
  String get settingsDiagnosticsHint => 'Skriver en fil uden tokens, telefonnumre eller navne.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Diagnostik gemt i $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Hvis et opkald gik galt, så gem dette lige efter og send filen til den, der driver jeres telefonsystem.';

  @override
  String get settingsForwarding => 'Viderestilling';

  @override
  String get settingsForwardingTitle => 'Status og viderestilling';

  @override
  String get settingsGallery => 'Komponentgalleri';

  @override
  String get settingsInputLevel => 'Indgangsniveau';

  @override
  String get settingsLanguage => 'Sprog';

  @override
  String get settingsLicences => 'Licenser';

  @override
  String get settingsLicencesNotices => 'Tredjepartsmeddelelser';

  @override
  String get settingsLicencesPackages => 'Pakker';

  @override
  String get settingsMoveDown => 'Flyt ned';

  @override
  String get settingsMoveUp => 'Flyt op';

  @override
  String get settingsNoiseDefault => 'Støjreduktion som standard';

  @override
  String get settingsNotifications => 'Notifikationer';

  @override
  String get settingsNotifyCalls => 'Indgående opkald';

  @override
  String get settingsNotifyFax => 'Faxer';

  @override
  String get settingsNotifyHidePreview => 'Skjul afsender og beskedtekst';

  @override
  String get settingsNotifyHidePreviewHint => 'Viser kun NeoPBX og Ny besked, uden hurtigt svar.';

  @override
  String get settingsNotifyMeetings => 'Møder';

  @override
  String get settingsNotifyMessages => 'Beskeder';

  @override
  String get settingsNotifyMissed => 'Ubesvarede opkald';

  @override
  String get settingsNotifyOngoing => 'Igangværende opkald';

  @override
  String get settingsNotifyPermissionOff => 'Notifikationer er slået fra i telefonens indstillinger.';

  @override
  String get settingsNotifyVoicemail => 'Telefonsvarer';

  @override
  String get settingsOpenPhoneSettings => 'Åbn telefonindstillinger';

  @override
  String get settingsPermissionDefault => 'Ikke spurgt endnu';

  @override
  String get settingsPermissionDenied => 'Blokeret';

  @override
  String get settingsPermissionGranted => 'Tilladt';

  @override
  String get settingsPhoneCallList => 'Vis opkald i telefonens egen opkaldsliste';

  @override
  String get settingsPhoneSystemActive => 'Tastaturet ringer herfra';

  @override
  String get settingsPhoneSystemName => 'Navn på denne telefon';

  @override
  String get settingsPhoneSystemRename => 'Omdøb';

  @override
  String get settingsPhoneSystemRenameTitle => 'Omdøb telefonsystem';

  @override
  String get settingsPlayTone => 'Afspil ringetonen';

  @override
  String get settingsRemove => 'Fjern fra denne telefon';

  @override
  String get settingsRemoveEmergency => 'Et nødopkald er i gang. Læg på først.';

  @override
  String get settingsRemoveText => 'Appen logger ud og glemmer dette telefonsystem. Du kan tilføje det igen senere.';

  @override
  String settingsRemoveTitle(String name) {
    return 'Fjern $name?';
  }

  @override
  String get settingsRingTone => 'Ringetone';

  @override
  String get settingsRingToneSystem => 'Telefonens standard';

  @override
  String get settingsRouteBluetooth => 'Bluetooth eller headset';

  @override
  String get settingsRouteEarpiece => 'Telefon';

  @override
  String get settingsRouteSpeaker => 'Højttaler';

  @override
  String get settingsRunSetup => 'Kør opsætning igen';

  @override
  String get settingsSameAsPhone => 'Som telefonen';

  @override
  String get settingsSecurity => 'Sikkerhed';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: server $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: version ikke tilgængelig';
  }

  @override
  String get settingsSessionsAndDevices => 'Sessioner og enheder';

  @override
  String get settingsSessionsThisPhone => 'Denne telefon';

  @override
  String get settingsSignInAgain => 'Log ind igen';

  @override
  String get settingsSignOutAfterCall => 'Logger ud, når opkaldet slutter.';

  @override
  String get settingsSignOutNotDeleted =>
      'Logget ud. Det gemte login kunne endnu ikke slettes fra denne enhed. NeoPBX prøver igen.';

  @override
  String get settingsSignOutPhone => 'Log ud på denne telefon';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Du modtager ikke flere opkald fra $name på denne telefon, før du logger ind igen.';
  }

  @override
  String get settingsSmartPaste => 'Smart indsætning';

  @override
  String get settingsSmartPasteHint =>
      'Tilbyd at ringe op eller indsætte, når udklipsholderen indeholder et telefonnummer.';

  @override
  String get settingsStaySignedIn => 'Forbliv logget ind';

  @override
  String get settingsStopTest => 'Stop';

  @override
  String get settingsTestMic => 'Test mikrofonen';

  @override
  String get settingsTestSpeaker => 'Afspil en testtone';

  @override
  String get settingsTitle => 'Indstillinger';

  @override
  String get settingsToneBright => 'Lys';

  @override
  String get settingsToneChord => 'Akkord';

  @override
  String get settingsToneClassic => 'Klassisk';

  @override
  String get settingsToneSoft => 'Blød';

  @override
  String settingsVersion(String version) {
    return 'Version $version';
  }

  @override
  String get settingsVibration => 'Vibration';

  @override
  String get setupAudioText => 'Sig noget. Bjælken bevæger sig, når mikrofonen hører dig.';

  @override
  String get setupAudioTitle => 'Test din lyd';

  @override
  String get setupMicAllow => 'Tillad mikrofon';

  @override
  String get setupMicAllowed => 'Mikrofon er tilladt.';

  @override
  String get setupMicText =>
      'NeoPBX skal bruge mikrofonen til at foretage og modtage opkald. Lyd sendes kun under et opkald.';

  @override
  String get setupNotificationsAllowed => 'Notifikationer er tilladt.';

  @override
  String get setupNotificationsText =>
      'NeoPBX bruger notifikationer til at give dig besked om indgående opkald, beskeder og telefonsvarer.';

  @override
  String get setupPlayTestSound => 'Afspil en testlyd';

  @override
  String get setupSkip => 'Spring over';

  @override
  String get setupStart => 'Start';

  @override
  String setupStep(String current, String total) {
    return 'Trin $current af $total';
  }

  @override
  String get setupSystemText =>
      'Opkald fra tastaturet går gennem dette telefonsystem. Du kan tilføje et andet senere i Indstillinger.';

  @override
  String get setupSystemTitle => 'Vælg dit telefonsystem';

  @override
  String get signIn => 'Log ind';

  @override
  String get signInAddressNotAllowed => 'Telefonsystemet kan ikke nås fra din adresse.';

  @override
  String get signInCode => 'Kode';

  @override
  String get signInCodeText => 'Åbn din godkendelsesapp, og indtast de seks cifre, den viser for dette telefonsystem.';

  @override
  String get signInCodeTitle => 'Indtast koden';

  @override
  String get signInEnrolAccountNote =>
      'Sørg for, at du stoler på dette telefonsystem, før du fortsætter. Telefonen logges ind på den konto, der oprettede koden.';

  @override
  String get signInEnrolCameraDenied =>
      'Giv adgang til kameraet i telefonens indstillinger for at scanne en QR-kode, eller importer en opsætningsfil i stedet.';

  @override
  String get signInEnrolCameraUnavailable => 'Der er intet kamera på denne enhed. Importer en opsætningsfil i stedet.';

  @override
  String get signInEnrolConfirm => 'Log ind på dette telefonsystem';

  @override
  String get signInEnrolExpired =>
      'Denne opsætningskode er udløbet eller allerede brugt. Lav en ny i webkonsollen og prøv igen.';

  @override
  String get signInEnrolInvalid => 'Den opsætningskode eller fil er ikke gyldig.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Denne telefon har allerede $account på dette telefonsystem. Hvis du fortsætter, erstattes det login.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Telefonsystem: $host';
  }

  @override
  String get signInEnrolTitle => 'Bekræft opsætning';

  @override
  String get signInErrorUnknown => 'Noget gik galt. Prøv igen.';

  @override
  String get signInImportFile => 'Importer opsætningsfil';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Konto: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Denne kode virker ikke. Bed den person, der gav dig den, om en ny.';

  @override
  String get signInInviteNeedsBrowser =>
      'Dette telefonsystem kræver en anden faktor, som appen ikke kan sætte op. Åbn linket i en browser for at vælge din adgangskode, og log derefter ind her.';

  @override
  String get signInInviteNote =>
      'Fortsæt kun, hvis det er dig, og du stoler på dette telefonsystem. Bagefter vælger du, hvordan du logger ind.';

  @override
  String get signInInviteTitle => 'Din invitation';

  @override
  String get signInMustEnrol =>
      'Dit telefonsystem kræver først en anden faktor. Opsæt den i webkonsollen, og log så ind her.';

  @override
  String get signInNoKeyring =>
      'Denne computer har ingen nøglering, der kan gemme dit login sikkert. Sæt GNOME Keyring eller KWallet op, og prøv igen.';

  @override
  String get signInNoMethods => 'Telefonsystemet tilbyder ingen måde at logge ind fra denne app.';

  @override
  String get signInOtherAddress => 'Brug en anden adresse';

  @override
  String get signInPasskey => 'Log ind med en adgangsnøgle';

  @override
  String get signInPasskeyFailed => 'Login med adgangsnøglen virkede ikke.';

  @override
  String get signInPasskeyNone => 'Der blev ikke fundet nogen adgangsnøgle til dette telefonsystem på denne telefon.';

  @override
  String signInPresetServer(String host) {
    return 'Din administrator har valgt denne server: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Log ind med $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'Login via $name blev ikke fuldført.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Dette telefonsystem kan endnu ikke logge appen ind via $name. Log ind med din adgangskode, eller spørg din administrator.';
  }

  @override
  String get signInRecoverySaved => 'Jeg har gemt dem';

  @override
  String get signInRecoveryText =>
      'Hver kode logger dig ind én gang, hvis du mister denne telefon. Opbevar dem et sikkert sted. Du ser dem kun nu.';

  @override
  String get signInRecoveryTitle => 'Gem dine gendannelseskoder';

  @override
  String get signInScanQr => 'Scan QR-kode';

  @override
  String get signInSessionAfterCall => 'Din session er afsluttet. Log ind igen efter dette opkald.';

  @override
  String get signInSessionEnded => 'Din session sluttede på serveren, så du skal logge ind igen.';

  @override
  String get signInSessionMigrated => 'Appen har opdateret måden at logge ind på, så du skal logge ind igen.';

  @override
  String get signInSessionNotSaved =>
      'Det nye login kunne ikke gemmes på denne enhed. Lås enheden eller dens nøglering op, tjek dens lager, og log derefter ind igen.';

  @override
  String get signInSessionReused =>
      'En ældre kopi af dette login blev brugt, så det blev afsluttet af sikkerhedshensyn. Log ind igen, og se under Sessioner efter enheder, du ikke kender.';

  @override
  String get signInSessionUnknown => 'Dette telefonsystem kender ikke længere dette login. Log ind igen.';

  @override
  String get signInSetupNewPassword => 'Ny adgangskode';

  @override
  String get signInSetupPasskey => 'Brug en adgangsnøgle på denne telefon';

  @override
  String get signInSetupPasswordMismatch => 'De to adgangskoder er forskellige.';

  @override
  String get signInSetupRepeatPassword => 'Gentag adgangskoden';

  @override
  String get signInSetupSavePassword => 'Gem adgangskode';

  @override
  String get signInSetupText =>
      'Fra nu af logger du ind med dette. Ingen andre får det at vide, heller ikke din administrator.';

  @override
  String get signInSetupTitle => 'Vælg, hvordan du logger ind';

  @override
  String signInTitle(String name) {
    return 'Log ind på $name';
  }

  @override
  String get signInUseAppCode => 'Brug koden fra appen';

  @override
  String get signInUseRecovery => 'Brug en gendannelseskode';

  @override
  String get signOut => 'Log ud';

  @override
  String get speaker => 'Højttaler';

  @override
  String get speechMakeTranscript => 'Transskriber';

  @override
  String get speechMakeTranscriptAgain => 'Transskriber igen';

  @override
  String get speechSummaryPending => 'Resuméet skrives.';

  @override
  String get speechSummaryTitle => 'Resumé';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Ingen transskription: $reason';
  }

  @override
  String get speechTranscriptPending => 'Transskriptionen laves.';

  @override
  String get speechTranscriptSilent => 'Ingen talte i den.';

  @override
  String get speechTranscriptTitle => 'Transskription';

  @override
  String get statusActive => 'Aktiv';

  @override
  String get statusAvailable => 'Tilgængelig';

  @override
  String get statusAvailableDetail => 'Opkald ringer på alle dine enheder';

  @override
  String get statusAway => 'Væk';

  @override
  String get statusAwayDetail => 'Opkald ringer stadig, teamet ser, at du er væk';

  @override
  String statusChange(String status) {
    return 'Din status: $status. Skift status';
  }

  @override
  String get statusClear => 'Ryd status';

  @override
  String get statusCustomTime => 'Vælg et tidspunkt';

  @override
  String get statusDnd => 'Forstyr ikke';

  @override
  String get statusDndDetail => 'Opkald går til telefonsvareren';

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
  String get statusNoRingDetail => 'Opkald ringer ikke på dine enheder';

  @override
  String get statusRevertTo => 'Skift derefter tilbage til';

  @override
  String get statusSave => 'Gem';

  @override
  String get statusTitle => 'Din status';

  @override
  String statusUntilShort(String time) {
    return 'indtil $time';
  }

  @override
  String get stayChannel => 'Forbindelse';

  @override
  String get stayConnecting => 'Opretter forbindelse';

  @override
  String stayMissed(String time) {
    return 'NeoPBX var stoppet. Opkald har ikke ringet siden $time.';
  }

  @override
  String get stayOffline => 'Opkald ringer ikke lige nu';

  @override
  String get stayOpenAgain => 'Åbn NeoPBX for at oprette forbindelse igen.';

  @override
  String get stayReady => 'Klar til opkald';

  @override
  String get staySetting => 'Bliv forbundet for opkald';

  @override
  String get staySettingText =>
      'Appen har ingen push-tjeneste, så den forbliver forbundet for at ringe, mens den er lukket. Det koster batteri.';

  @override
  String staySystemsAway(String names) {
    return 'Ikke forbundet med $names';
  }

  @override
  String get stepUpCode => 'Kode fra din app';

  @override
  String get stepUpCodeHint => 'Eller en af dine gendannelseskoder.';

  @override
  String get stepUpCodeRequired => 'Indtast koden.';

  @override
  String get stepUpConfirm => 'Bekræft';

  @override
  String get stepUpFailed => 'Adgangskoden eller koden er forkert.';

  @override
  String get stepUpMessage => 'Denne ændring kræver din adgangskode igen.';

  @override
  String get stepUpPasskey => 'Brug en adgangsnøgle';

  @override
  String get stepUpPasskeyFailed => 'Det virkede ikke. En sikkerhedsnøgle uden pinkode kræver også din adgangskode.';

  @override
  String get stepUpPassword => 'Din adgangskode';

  @override
  String get stepUpPasswordRequired => 'Indtast din adgangskode.';

  @override
  String stepUpProvider(String name) {
    return 'Bekræft hos $name, at det er dig. Det åbner i din browser, og bagefter kommer du tilbage til appen.';
  }

  @override
  String get stepUpProviderContinue => 'Fortsæt';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Ingen browser på denne enhed kunne åbne $name. Installer eller slå en browser til, og prøv igen.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name bekræftede, at det er dig, men oplyste ikke, hvornår du loggede ind, så NeoPBX kan ikke godtage det. En administrator skal lade $name sende login-tidspunktet.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name bad dig ikke om at logge ind igen og kunne derfor ikke bekræfte, at det er dig. Log ud hos $name, log ind der igen, og prøv en gang til.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Du loggede ind hos $name som en anden. Log ind der som dig selv, og prøv igen.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name bekræftede ikke, at det er dig. Login der blev annulleret eller afvist.';
  }

  @override
  String get stepUpProviderSignedOut =>
      'Du er blevet logget ud i mellemtiden. Log ind igen, og foretag ændringen en gang til.';

  @override
  String get stepUpProviderTooLate => 'Bekræftelsen tog for lang tid. Prøv igen.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name kan ikke nås lige nu. Prøv igen om lidt.';
  }

  @override
  String get stepUpTitle => 'Bekræft, at det er dig';

  @override
  String get stop => 'Stop';

  @override
  String get systemsAdd => 'Tilføj et telefonsystem';

  @override
  String systemsDetail(String name, String number) {
    return '$name, lokalnummer $number';
  }

  @override
  String get systemsHeading => 'Telefonsystemer';

  @override
  String get systemsSignedOut => 'Logget ud';

  @override
  String get systemsTitle => 'Telefonsystem';

  @override
  String get tabsChat => 'Chat';

  @override
  String get tabsContacts => 'Kontakter';

  @override
  String get tabsFax => 'Fax';

  @override
  String get tabsRecent => 'Seneste';

  @override
  String tabsRecentCount(String count) {
    return 'Seneste ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Seneste, $count ubesvarede';
  }

  @override
  String get tabsTeam => 'Team';

  @override
  String get tabsVoicemail => 'Telefonsvarer';

  @override
  String get teamAllDepartments => 'Alle afdelinger';

  @override
  String get teamChatAction => 'Chat';

  @override
  String get teamDepartment => 'Afdeling';

  @override
  String get teamEmptyText => 'Dine kolleger og deres status vises her.';

  @override
  String get teamEmptyTitle => 'Ingen kolleger at vise';

  @override
  String get teamEveryone => 'Alle';

  @override
  String teamExtensionLine(String number) {
    return 'Lokalnummer $number';
  }

  @override
  String get teamFavourite => 'Favorit';

  @override
  String get teamFavouriteFailed => 'Kunne ikke gemme favoritten. Prøv igen.';

  @override
  String get teamFavourites => 'Favoritter';

  @override
  String get teamFavouritesOnly => 'Vis kun favoritter';

  @override
  String get teamLoadFailed => 'Kollegerne kunne ikke indlæses.';

  @override
  String get teamNobodyMatches => 'Ingen på holdet matcher.';

  @override
  String get teamNumbers => 'Numre';

  @override
  String get teamPresenceOffline => 'Offline';

  @override
  String get teamPresenceOnCall => 'I et opkald';

  @override
  String get teamPresenceOnHold => 'Parkeret';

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
  String get teamSearch => 'Søg i holdet';

  @override
  String get teamStatusCustom1 => 'Frokost';

  @override
  String get teamStatusCustom2 => 'Forretningsrejse';

  @override
  String get teamStatusNote => 'Status';

  @override
  String get themeDark => 'Mørk';

  @override
  String get themeLight => 'Lys';

  @override
  String get today => 'I dag';

  @override
  String get undo => 'Fortryd';

  @override
  String get updateAllow => 'Android spørger én gang, om NeoPBX må installere sine egne opdateringer.';

  @override
  String get updateAllowButton => 'Tillad';

  @override
  String get updateBlocked => 'Telefonen tillader ikke opdateringen. Spørg din administrator.';

  @override
  String get updateBusy => 'Ikke under et opkald, eller mens en fax er på vej. Prøv igen bagefter.';

  @override
  String get updateByAdmin => 'Din administrator opdaterer denne app.';

  @override
  String updateDeveloper(String version) {
    return 'Android tog ikke version $version: Google kender endnu ikke udvikleren. Telefonens udviklerindstillinger kan tillade sådanne apps.';
  }

  @override
  String get updateInstall => 'Opdater';

  @override
  String get updateInstallText => 'NeoPBX lukker et øjeblik. Opkald ringer igen lige efter, også før du åbner den.';

  @override
  String get updateLook => 'Søg efter opdateringer';

  @override
  String get updateLooking => 'Søger efter opdateringer…';

  @override
  String get updateNetwork =>
      'Android kunne ikke kontrollere opdateringen. Slut telefonen til internettet, og prøv igen.';

  @override
  String get updateNoPackage => 'Den nye version har ingen pakke til denne enhed.';

  @override
  String get updateNoSpace => 'Der er ikke plads nok på telefonen til opdateringen.';

  @override
  String get updateOtherApp => 'Den app, der installerede NeoPBX, opdaterer den også.';

  @override
  String get updateOwnBuild => 'Denne kopi er ikke lavet af NeoPBX og får derfor ingen opdateringer derfra.';

  @override
  String updateReady(String version) {
    return 'Version $version er klar.';
  }

  @override
  String get updateTitle => 'Opdateringer';

  @override
  String get updateUpToDate => 'NeoPBX er opdateret.';

  @override
  String updateWaitsWifi(String version) {
    return 'Version $version er udkommet. Den hentes, når telefonen er på Wi-Fi.';
  }

  @override
  String get updateWifiOnly => 'Hent kun via Wi-Fi';

  @override
  String get username => 'Brugernavn';

  @override
  String get voicemailAccessDenied => 'Du har ikke tilladelse til at se eller ændre denne telefonsvarer.';

  @override
  String get voicemailActionFailed => 'Det lykkedes ikke. Prøv igen.';

  @override
  String get voicemailActiveGreeting => 'Aktiv hilsen';

  @override
  String get voicemailAudioFailed => 'Optagelsen kunne ikke afspilles. Prøv igen.';

  @override
  String get voicemailAudioOutput => 'Lydudgang';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Lydudgang: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Fra: opkaldere kan ikke lægge beskeder';

  @override
  String get voicemailBoxPicker => 'Telefonsvarer';

  @override
  String get voicemailCallBack => 'Ring tilbage';

  @override
  String get voicemailChatUnavailable => 'Kunne ikke åbne chat med denne kollega.';

  @override
  String get voicemailColCaller => 'Opkalder';

  @override
  String get voicemailColLength => 'Længde';

  @override
  String get voicemailColReceived => 'Modtaget';

  @override
  String get voicemailDelete => 'Slet besked';

  @override
  String get voicemailDeletedDone => 'Beskeden blev slettet.';

  @override
  String get voicemailDeliveryAttach => 'En mail med optagelsen';

  @override
  String get voicemailDeliveryAttachDelete => 'En mail med optagelsen, og slet den bagefter';

  @override
  String get voicemailDeliveryNone => 'Ingen mail';

  @override
  String get voicemailDeliveryNotify => 'En mail med et link';

  @override
  String get voicemailEarpiece => 'Ørestykke';

  @override
  String get voicemailEmptyFiltered => 'Ingen besked passer til filteret.';

  @override
  String get voicemailEmptyText => 'Beskeder til dig og de postkasser, du må lytte til, vises her.';

  @override
  String get voicemailEmptyTitle => 'Ingen beskeder';

  @override
  String get voicemailFilterAll => 'Alle';

  @override
  String get voicemailFilterHeard => 'Aflyttet';

  @override
  String get voicemailFilterNew => 'Nye';

  @override
  String get voicemailForward => 'Videresend';

  @override
  String get voicemailForwardHint => 'Telefonsvareren får en kopi; denne beholder beskeden.';

  @override
  String get voicemailForwardPick => 'Vælg en telefonsvarer';

  @override
  String get voicemailForwardTitle => 'Videresend beskeden';

  @override
  String voicemailForwardedDone(String box) {
    return 'En kopi blev sendt til $box.';
  }

  @override
  String get voicemailGreetingBusy => 'Optaget';

  @override
  String get voicemailGreetingBusyHint => 'Afspilles, mens du taler i et andet opkald.';

  @override
  String get voicemailGreetingByPhone => 'Indtalt på telefonen';

  @override
  String get voicemailGreetingDefault => 'Standardbesked';

  @override
  String get voicemailGreetingDelete => 'Slet hilsen';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Slet hilsenen $greeting? Standardbeskeden afspilles igen.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Slet denne hilsen?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'Hilsenen $greeting blev slettet.';
  }

  @override
  String get voicemailGreetingName => 'Dit navn';

  @override
  String get voicemailGreetingNameHint => 'Siges i standardbeskeden i stedet for nummeret.';

  @override
  String get voicemailGreetingRecordedState => 'Indtalt';

  @override
  String get voicemailGreetingTemporary => 'Midlertidig';

  @override
  String get voicemailGreetingTemporaryHint =>
      'Afspilles i stedet for de andre, så længe den er slået til, fx i ferien.';

  @override
  String get voicemailGreetingUnavailable => 'Ikke tilgængelig';

  @override
  String get voicemailGreetingUnavailableHint => 'Afspilles, når ingen svarer, eller ingen telefon er online.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'Hilsenen $greeting blev gemt.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Uploadet';

  @override
  String get voicemailGreetingsFailed => 'Hilsnerne kunne ikke indlæses.';

  @override
  String get voicemailGroupAdmin => 'Telefonsvarer';

  @override
  String get voicemailGroupMenu => 'Opkaldsmenu';

  @override
  String get voicemailGroupMenuDesc =>
      'Tast *97 på en telefon, eller ring ind udefra og indtast telefonsvareren og dens PIN-kode.';

  @override
  String get voicemailGroupTemporary => 'Midlertidig hilsen';

  @override
  String get voicemailHeadphones => 'Hovedtelefoner';

  @override
  String get voicemailLanguageDe => 'Tysk';

  @override
  String get voicemailLanguageDefault => 'Som afdelingen';

  @override
  String get voicemailLanguageEn => 'Engelsk';

  @override
  String get voicemailListFailed => 'Beskederne kunne ikke indlæses.';

  @override
  String get voicemailListen => 'Lyt';

  @override
  String get voicemailLoadFailed => 'Dine telefonsvarere kunne ikke indlæses.';

  @override
  String get voicemailLoadMore => 'Vis flere';

  @override
  String get voicemailLockedUntil => 'Spærret efter forkerte PIN-koder indtil';

  @override
  String get voicemailMailAddressInvalid => 'Indtast en gyldig mailadresse, eller lad feltet være tomt.';

  @override
  String get voicemailMarkHeard => 'Markér som aflyttet';

  @override
  String get voicemailMarkNew => 'Markér som ny';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX skal bruge mikrofonen til at optage en hilsen. Slå Mikrofon til for NeoPBX i telefonens indstillinger, og prøv igen.';

  @override
  String voicemailNewCount(String count) {
    return '$count nye';
  }

  @override
  String get voicemailNoBox => 'Din konto har intet lokalnummer og derfor ingen telefonsvarer.';

  @override
  String get voicemailNoForwardTargets => 'Ingen anden telefonsvarer er tilgængelig at videresende til.';

  @override
  String get voicemailPause => 'Pause';

  @override
  String get voicemailPinAgain => 'Den samme PIN-kode igen';

  @override
  String get voicemailPinChange => 'Skift PIN-kode…';

  @override
  String get voicemailPinChoose => 'Vælg en PIN-kode…';

  @override
  String get voicemailPinInvalid => 'Indtast 4 til 12 cifre.';

  @override
  String get voicemailPinMismatch => 'De to PIN-koder er ikke ens.';

  @override
  String get voicemailPinNew => 'Ny PIN-kode';

  @override
  String get voicemailPinRules =>
      'Kun cifre, mindst fire. Gentagne cifre, rækker som 1234 og lokalnummerets nummer afvises.';

  @override
  String get voicemailPinSave => 'Gem PIN-kode';

  @override
  String get voicemailPinSaved => 'PIN-koden blev gemt.';

  @override
  String get voicemailPinSetHelp => 'Telefonsvareren har en PIN-kode.';

  @override
  String get voicemailPinUnsetHelp => 'Uden PIN-kode åbner telefonsvareren kun fra sine egne telefoner.';

  @override
  String get voicemailPlay => 'Afspil';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Afspilningshastighed: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Optag igen';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'Optag $greeting';
  }

  @override
  String get voicemailRecording => 'Optager';

  @override
  String get voicemailScrubPosition => 'Position i beskeden';

  @override
  String get voicemailSelectMessage => 'Vælg en besked for at lytte og læse udskriften.';

  @override
  String get voicemailSetDelivery => 'Mail om nye beskeder';

  @override
  String get voicemailSetDeliveryHelp => 'Går til adressen nedenfor, ellers til kontoens adresse.';

  @override
  String get voicemailSetEnabled => 'Opkaldere kan lægge beskeder';

  @override
  String get voicemailSetEnabledHelp => 'Fra: ingen når telefonsvareren, og beskedlampen forbliver slukket.';

  @override
  String get voicemailSetLanguage => 'Sprog for beskederne';

  @override
  String get voicemailSetLanguageHelp => 'Hvad opkaldere og opkaldsmenuen hører.';

  @override
  String get voicemailSetLocked => 'Spærring';

  @override
  String get voicemailSetMailAddress => 'Mailadresse';

  @override
  String get voicemailSetMailAddressHelp => 'Tom: din kontos adresse.';

  @override
  String get voicemailSetPin => 'PIN-kode';

  @override
  String get voicemailSetPlayCallerId => 'Sig, hvem der ringede, før en besked';

  @override
  String get voicemailSetPlayReceivedAt => 'Sig, hvornår en besked kom';

  @override
  String get voicemailSetSkipPin => 'Ingen PIN-kode fra mine egne telefoner';

  @override
  String get voicemailSetSkipPinHelp => '*97 på en af dine enheder åbner telefonsvareren med det samme.';

  @override
  String get voicemailSetTakeUnanswered => 'Tag opkald, som ingen besvarer';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Når ingen viderestillingsregel tager et opkald, der ikke besvares, er optaget eller ikke finder en telefon, ender det her.';

  @override
  String get voicemailSetTemporary => 'Afspil den midlertidige hilsen';

  @override
  String get voicemailSetTemporaryHelp => 'Opkaldere hører den i stedet for de andre hilsner.';

  @override
  String get voicemailSetTemporaryMissing => 'Indtal eller upload først en midlertidig hilsen.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'Indstillingerne for telefonsvareren er blevet ændret i mellemtiden. Her vises nu, hvad der gælder; foretag din ændring igen.';

  @override
  String get voicemailSettingsSaved => 'Indstillinger for telefonsvareren er gemt.';

  @override
  String get voicemailStateHeard => 'Aflyttet';

  @override
  String get voicemailStateNew => 'Ny';

  @override
  String get voicemailTabGreetings => 'Hilsner';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Telefonsvarer, $count nye';
  }

  @override
  String get voicemailTabSettings => 'Indstillinger';

  @override
  String get voicemailUnknownCaller => 'Ukendt opkalder';

  @override
  String get voicemailUnlock => 'Afslut spærring';

  @override
  String get voicemailUnlocked => 'Spærringen blev afsluttet.';

  @override
  String get yesterday => 'I går';
}
