// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Dutch Flemish (`nl`).
class AppLocalizationsNl extends AppLocalizations {
  AppLocalizationsNl([String locale = 'nl']) : super(locale);

  @override
  String get addAddress => 'Adres';

  @override
  String get addChecking => 'Adres controleren';

  @override
  String get addErrorAppTooOld =>
      'Deze app is te oud voor de telefooncentrale. Werk de app bij en probeer het opnieuw.';

  @override
  String get addErrorCertificate => 'Het certificaat van dit adres is niet geldig, dus de app maakt geen verbinding.';

  @override
  String get addErrorEmpty => 'Typ eerst het adres.';

  @override
  String get addErrorHttp => 'De app maakt alleen verbinding via https.';

  @override
  String get addErrorInvalid => 'Dit is geen adres. Typ het zoals pbx.example.com.';

  @override
  String get addErrorNetwork => 'Het adres is niet bereikbaar. Controleer het adres en de verbinding.';

  @override
  String get addErrorNotNeopbx => 'Op dit adres antwoordt geen NeoPBX.';

  @override
  String get addErrorServerTooOld =>
      'Deze telefooncentrale is te oud voor de app. Vraag je beheerder om hem bij te werken.';

  @override
  String get addText => 'Typ het adres van je telefooncentrale. Je beheerder kan je zeggen wat het is.';

  @override
  String get answer => 'Aannemen';

  @override
  String get askFirst => 'Eerst vragen';

  @override
  String get audio => 'Audio';

  @override
  String get backToCall => 'Terug naar het gesprek';

  @override
  String get barSettings => 'Instellingen';

  @override
  String barSystem(String name) {
    return 'Telefooncentrale: $name. Wisselen';
  }

  @override
  String get call => 'Bellen';

  @override
  String get callActionNotSent => 'Dat is niet gelukt. De server is niet bereikbaar.';

  @override
  String callAddBusy(String name) {
    return '$name is in gesprek';
  }

  @override
  String callAddDeclined(String name) {
    return '$name weigerde';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name nam niet op';
  }

  @override
  String get callAddNow => 'Aan gesprek toevoegen';

  @override
  String get callAddPerson => 'Persoon toevoegen';

  @override
  String callAddRinging(String name) {
    return 'Gaat over bij $name…';
  }

  @override
  String get callAddTitle => 'Een persoon aan het gesprek toevoegen';

  @override
  String callAddUnavailable(String name) {
    return '$name was niet bereikbaar';
  }

  @override
  String callAnd(String first, String second) {
    return '$first en $second';
  }

  @override
  String get callControls => 'Gespreksknoppen';

  @override
  String callDoorCamera(String name) {
    return 'Camera van $name';
  }

  @override
  String get callDoorNotOpened => 'De deur kon niet worden geopend. Probeer het opnieuw.';

  @override
  String get callDoorOpen => 'Deur openen';

  @override
  String get callDoorOpened => 'Deur geopend';

  @override
  String callElsewhereOnDevice(String device) {
    return 'In gesprek op je $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'Het gesprek kon niet worden overgenomen. Het blijft op $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Hier overnemen';

  @override
  String get callElsewhereTaking => 'Gesprek wordt overgenomen…';

  @override
  String get callEmergencyMayNotBeOut =>
      'De noodoproep is misschien niet uitgegaan. Gebruik een andere telefoon als dat kan. Er wordt nog geprobeerd.';

  @override
  String get callEmergencyNotPlaced => 'De noodoproep is niet uitgegaan. Gebruik een andere telefoon.';

  @override
  String get callEmergencyOpen => 'Telefoon-app openen';

  @override
  String get callEmergencyText => 'Noodnummers gaan altijd via de eigen telefoon-app van je toestel, nooit via NeoPBX.';

  @override
  String get callEmergencyThroughPbx =>
      'Dit toestel heeft geen telefoon-app, dus het noodnummer wordt gebeld via NeoPBX.';

  @override
  String get callEmergencyTitle => 'Noodoproep';

  @override
  String get callEmergencyUsePhone => 'De noodoproep is nog niet uitgegaan. Gebruik een andere telefoon als dat kan.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Wachten op de verbinding, nog $seconds s';
  }

  @override
  String get callEndAnsweredElsewhere => 'Op een ander apparaat aangenomen.';

  @override
  String get callEndBusy => 'De lijn was bezet.';

  @override
  String get callEndDeclined => 'Het gesprek is geweigerd.';

  @override
  String get callEndFailed => 'Het gesprek is mislukt.';

  @override
  String get callEndLocal => 'Je hebt het gesprek beëindigd.';

  @override
  String get callEndMicrophone => 'Voor het gesprek is een microfoon nodig.';

  @override
  String get callEndMoved => 'Naar een ander apparaat verplaatst';

  @override
  String get callEndNetwork => 'De verbinding is verbroken.';

  @override
  String get callEndNoAnswer => 'Niemand nam op.';

  @override
  String get callEndNotFound => 'Dit nummer bestaat niet.';

  @override
  String get callEndRemote => 'De andere kant heeft opgehangen.';

  @override
  String get callEndTransferred => 'Het gesprek is doorverbonden.';

  @override
  String get callEndUnavailable => 'Niemand was bereikbaar.';

  @override
  String get callErrorDeviceLimit =>
      'Je gebruikt al zoveel apparaten als mag. Verwijder er een onder Jouw apparaten in de instellingen.';

  @override
  String get callErrorNetwork => 'De server is niet bereikbaar.';

  @override
  String get callErrorNoExtension => 'Je account heeft nog geen toestel. Vraag een beheerder om er een.';

  @override
  String get callErrorRegistrationRefused => 'De telefooncentrale heeft de aanmelding geweigerd.';

  @override
  String get callErrorSignedOut => 'Je bent afgemeld. Meld je opnieuw aan om gesprekken aan te nemen.';

  @override
  String callFaxIn(String box) {
    return 'Inkomende fax, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Uitgaande fax, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Pagina $page';
  }

  @override
  String get callFaxTaken => 'De fax gaat naar je faxbox.';

  @override
  String get callFindColleague => 'Collega zoeken';

  @override
  String get callHandOver => 'Overdragen';

  @override
  String callHandOverTo(String name, String target) {
    return '$name overdragen aan $target';
  }

  @override
  String get callHangUp => 'Ophangen';

  @override
  String get callHangupDropped =>
      'Hier opgehangen, maar het ophangen is niet bij de server aangekomen: de andere kant is misschien nog verbonden.';

  @override
  String get callHangupNotSent =>
      'Hier opgehangen, maar de andere kant is misschien nog verbonden. Het ophangen wordt verstuurd zodra de server terug is.';

  @override
  String get callHangupSent => 'Het ophangen is bij de server aangekomen.';

  @override
  String get callHereNow => 'Dit gesprek is nu hier';

  @override
  String get callHoldAnswer => 'In de wacht zetten en opnemen';

  @override
  String callIncomingFrom(String name) {
    return 'Inkomend gesprek van $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Inkomend op $line';
  }

  @override
  String get callJoin => 'Samenvoegen';

  @override
  String get callKeyOffOnHold => 'Werkt zodra je het gesprek hervat';

  @override
  String get callKeyOffReconnecting => 'Werkt weer zodra het gesprek terug is';

  @override
  String get callKeyOffTwoCalls => 'Werkt met één gesprek: voeg het andere eerst samen of beëindig het';

  @override
  String get callKeyOffUntilAnswered => 'Werkt zodra het gesprek is aangenomen';

  @override
  String get callKeyUnconfirmed => 'Je toetsinvoer is mogelijk niet aangekomen.';

  @override
  String callMicChanged(String name) {
    return 'Microfoon gewijzigd naar $name';
  }

  @override
  String get callMicChangedUnnamed => 'Microfoon gewijzigd naar de standaard van de computer';

  @override
  String get callMicMissing => 'Je microfoon staat uit: de andere kant hoort je niet.';

  @override
  String get callMicOpen => 'Instellingen van de telefoon openen';

  @override
  String get callMicText =>
      'NeoPBX heeft de microfoon nodig om te bellen en gesprekken aan te nemen. Zet Microfoon voor NeoPBX aan in de instellingen van de telefoon en kom dan terug.';

  @override
  String get callMicTitle => 'Microfoon toestaan';

  @override
  String get callMicTurnOn => 'Microfoon inschakelen';

  @override
  String get callMove => 'Dit gesprek verplaatsen';

  @override
  String get callMoveBack => 'Terug naar deze telefoon';

  @override
  String get callMoveCall => 'Gesprek verplaatsen';

  @override
  String callMoveDone(String device) {
    return 'Het gesprek is verplaatst naar $device.';
  }

  @override
  String get callMoveFailed => 'Het gesprek kon niet verplaatsen. Het blijft hier.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device is in gesprek. Het gesprek blijft hier.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device heeft geweigerd. Het gesprek blijft hier.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device nam niet op. Het gesprek blijft hier.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Niemand drukte op 1 op $device. Het gesprek blijft hier.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device is niet bereikbaar. Het gesprek blijft hier.';
  }

  @override
  String get callMoveMobile => 'Mijn mobiel';

  @override
  String get callMoveNone => 'Geen van je andere apparaten is verbonden.';

  @override
  String callMoveRinging(String device) {
    return 'Gaat over op $device…';
  }

  @override
  String get callNoise => 'Ruisonderdrukking';

  @override
  String callNowOn(String device) {
    return 'Nu op $device';
  }

  @override
  String callOnHold(String time) {
    return 'In de wacht $time';
  }

  @override
  String get callPermAllow => 'Toestaan';

  @override
  String get callPermBluetoothReason => 'NeoPBX heeft Bluetooth nodig om gesprekken naar je headset te sturen.';

  @override
  String get callPermMicReason => 'NeoPBX heeft de microfoon nodig zodat de ander je kan horen.';

  @override
  String get callPermNotificationsReason =>
      'NeoPBX heeft meldingen nodig om inkomende gesprekken te tonen bij een vergrendeld scherm.';

  @override
  String get callQualityFair => 'Matige verbinding';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Slechte verbinding';

  @override
  String get callQualityReasonJitter => 'wisselende vertraging (jitter)';

  @override
  String get callQualityReasonLatency => 'lange vertraging';

  @override
  String get callQualityReasonNoAudio => 'er komt geen geluid aan';

  @override
  String get callQualityReasonPacketLoss => 'veel pakketverlies';

  @override
  String callReconnecting(String seconds) {
    return 'Opnieuw verbinden, $seconds s';
  }

  @override
  String get callReply => 'Antwoorden met een bericht';

  @override
  String get callReplyBusy => 'Ik zit in een ander gesprek. Laat een bericht achter.';

  @override
  String get callReplyChat => 'Kun je me een chatbericht sturen?';

  @override
  String get callReplyLater => 'Ik bel je over een paar minuten terug.';

  @override
  String get callReplyOwn => 'Of schrijf zelf iets';

  @override
  String get callReplySend => 'Versturen en weigeren';

  @override
  String callReplyTitle(String name) {
    return '$name antwoorden';
  }

  @override
  String get callResume => 'Hervatten';

  @override
  String get callRouteCar => 'Auto-audio';

  @override
  String get callRouteWired => 'Bedrade headset';

  @override
  String get callSecondCall => 'Tweede gesprek';

  @override
  String get callSendNow => 'Nu doorverbinden';

  @override
  String get callSendVoicemail => 'Naar voicemail';

  @override
  String get callStateConnecting => 'Verbinden';

  @override
  String get callStateDialing => 'Bellen';

  @override
  String get callStateRemoteHeld => 'In de wacht gezet door de andere kant';

  @override
  String get callStateRingingOut => 'Gaat over';

  @override
  String get callSwap => 'Wisselen';

  @override
  String get callSystemInCall => 'In gesprek';

  @override
  String get callSystemIncoming => 'Inkomend gesprek';

  @override
  String get callSystemIncomingVideo => 'Inkomend videogesprek';

  @override
  String get callSystemMuted => 'Gedempt';

  @override
  String get callSystemOnHold => 'In de wacht';

  @override
  String get callSystemOnHoldMuted => 'In de wacht, gedempt';

  @override
  String get callTakeFax => 'Als fax aannemen';

  @override
  String get callTonesSent => 'Verstuurde tonen';

  @override
  String get callTransfer => 'Doorverbinden';

  @override
  String callTransferDone(String name, String target) {
    return '$name is nu bij $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return '$name wordt doorverbonden met $target';
  }

  @override
  String callTransferTitle(String name) {
    return '$name doorverbinden';
  }

  @override
  String get callVideo => 'Video';

  @override
  String get callWeak => 'Zwakke verbinding';

  @override
  String get callWeakDelay => 'Zwakke verbinding: je stem komt te laat aan';

  @override
  String get callWeakNote => 'Zwakke verbinding: je netwerk verliest geluid';

  @override
  String callWith(String name) {
    return 'Gesprek met $name';
  }

  @override
  String get cancel => 'Annuleren';

  @override
  String get carAddPerson => 'Iemand toevoegen';

  @override
  String get carAddTo => 'Aan het gesprek toevoegen';

  @override
  String get carAnswer => 'Opnemen';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Vrij';

  @override
  String get carAway => 'Afwezig';

  @override
  String get carCall => 'Bellen';

  @override
  String get carCallBack => 'Terugbellen';

  @override
  String carCalledLine(String line) {
    return 'Belde $line';
  }

  @override
  String get carCalling => 'Belt';

  @override
  String get carContacts => 'Contacten';

  @override
  String get carDecline => 'Weigeren';

  @override
  String get carDelete => 'Verwijderen';

  @override
  String get carDiscordChannels => 'Discord-kanalen';

  @override
  String get carDoNotDisturb => 'Niet storen';

  @override
  String get carEmptyRoom => 'Niemand in de ruimte';

  @override
  String get carFavourites => 'Favorieten';

  @override
  String get carHangUp => 'Ophangen';

  @override
  String carHeldCall(String name) {
    return '$name, in de wacht';
  }

  @override
  String get carHold => 'In de wacht zetten';

  @override
  String get carInUse => 'In gebruik';

  @override
  String get carIncoming => 'Inkomend';

  @override
  String get carIncomingCall => 'Inkomend gesprek';

  @override
  String get carLockedText => 'Ontgrendel NeoPBX als je geparkeerd staat.';

  @override
  String get carLockedTitle => 'NeoPBX is vergrendeld';

  @override
  String get carLoggedIn => 'Aangemeld';

  @override
  String get carLoggedOut => 'Afgemeld';

  @override
  String get carMarkHeard => 'Markeren als beluisterd';

  @override
  String get carMarkNew => 'Markeren als nieuw';

  @override
  String get carMeetingLocked => 'Vergrendeld';

  @override
  String get carMeetings => 'Vergaderingen en ruimtes';

  @override
  String get carMicrophoneText =>
      'NeoPBX mag de microfoon niet gebruiken. Sta het toe in de instellingen als je geparkeerd staat.';

  @override
  String get carMissed => 'Gemist';

  @override
  String get carMore => 'Meer';

  @override
  String get carMute => 'Dempen';

  @override
  String get carMuted => 'Gedempt';

  @override
  String get carNeedsPin => 'Pincode nodig';

  @override
  String get carNewMessage => 'Nieuw';

  @override
  String get carNoCalls => 'Nog geen gesprekken';

  @override
  String get carNoColleagues => 'Geen collega\'s';

  @override
  String get carNoContacts => 'Geen contacten';

  @override
  String get carNoFavourites => 'Nog geen favorieten';

  @override
  String get carNoMeetings => 'Vandaag geen vergaderingen';

  @override
  String get carNoNumber => 'Geen nummer';

  @override
  String get carNoPhoneOnline => 'Geen telefoon online';

  @override
  String get carNoQueues => 'Je zit in geen enkele wachtrij';

  @override
  String get carNoVoicemail => 'Geen voicemail';

  @override
  String get carNotByPhone => 'Niet per telefoon';

  @override
  String get carOffline => 'Offline';

  @override
  String get carOfflineText => 'Geen netwerk. NeoPBX maakt vanzelf weer verbinding.';

  @override
  String get carOnCall => 'In gesprek';

  @override
  String get carOnHold => 'In de wacht';

  @override
  String get carOtherCalls => 'Andere gesprekken';

  @override
  String get carOutgoing => 'Uitgaand';

  @override
  String carPeopleInRoom(String count) {
    return '$count in de ruimte';
  }

  @override
  String get carPhoneSystem => 'Telefooncentrale';

  @override
  String get carPlay => 'Afspelen';

  @override
  String get carQueues => 'Wachtrijen';

  @override
  String get carRecent => 'Recent';

  @override
  String get carReconnecting => 'Opnieuw verbinden';

  @override
  String get carResume => 'Hervatten';

  @override
  String get carRinging => 'Gaat over';

  @override
  String get carRooms => 'Vergaderruimtes';

  @override
  String get carRunningNow => 'Loopt nu';

  @override
  String get carSignedOutText => 'Meld je aan bij NeoPBX als je geparkeerd staat.';

  @override
  String get carSignedOutTitle => 'Niet aangemeld';

  @override
  String carStartsAt(String time) {
    return 'Begint om $time';
  }

  @override
  String get carStatus => 'Status';

  @override
  String get carStop => 'Stoppen';

  @override
  String get carSwap => 'Wisselen';

  @override
  String get carTalking => 'In gesprek';

  @override
  String get carTeam => 'Team';

  @override
  String get carToday => 'Vandaag';

  @override
  String get carTransfer => 'Doorverbinden';

  @override
  String get carTransferTo => 'Doorverbinden naar';

  @override
  String get carUnmute => 'Dempen uit';

  @override
  String get carUnreachableText => 'De telefooncentrale antwoordt niet. NeoPBX probeert het vanzelf opnieuw.';

  @override
  String get carVoicemail => 'Voicemail';

  @override
  String carWaiting(String count) {
    return '$count wachtend';
  }

  @override
  String get carYourRoom => 'Jouw ruimte';

  @override
  String get chatActionFailed => 'Dat is niet gelukt. Probeer het opnieuw.';

  @override
  String get chatAddMember => 'Toevoegen';

  @override
  String get chatAddPeople => 'Mensen toevoegen';

  @override
  String get chatAttach => 'Bestanden bijvoegen';

  @override
  String get chatAttachedFiles => 'Bijgevoegde bestanden';

  @override
  String get chatBackToList => 'Terug naar de gesprekken';

  @override
  String get chatCameraOff =>
      'De camera staat uit voor NeoPBX. Zet Camera aan voor NeoPBX in de instellingen van de telefoon en probeer het opnieuw.';

  @override
  String get chatCameraUnavailable => 'Op dit apparaat is geen camera beschikbaar.';

  @override
  String get chatCancelEdit => 'Stoppen met bewerken';

  @override
  String get chatCancelReply => 'Stoppen met antwoorden';

  @override
  String get chatChooseFile => 'Kies een bestand';

  @override
  String get chatChooseMembers => 'Kies de leden';

  @override
  String get chatChoosePerson => 'Kies een persoon';

  @override
  String get chatChoosePhoto => 'Kies een foto';

  @override
  String get chatClose => 'Als afgehandeld markeren';

  @override
  String get chatCloseText =>
      'Het gesprek verdwijnt uit de open lijsten. Een nieuw bericht van de persoon start een nieuw gesprek.';

  @override
  String chatCloseTitle(String title) {
    return '$title als afgehandeld markeren?';
  }

  @override
  String get chatClosedDone => 'Het gesprek is als afgehandeld gemarkeerd.';

  @override
  String get chatClosedNotice => 'Dit gesprek is afgehandeld. Open het opnieuw om te antwoorden.';

  @override
  String get chatContactOptedOut => 'Wil geen berichten (STOP)';

  @override
  String get chatConversationActions => 'Gespreksacties';

  @override
  String get chatConversations => 'Gesprekken';

  @override
  String get chatCopied => 'Gekopieerd naar klembord';

  @override
  String get chatCopy => 'Kopiëren';

  @override
  String get chatDayToday => 'Vandaag';

  @override
  String get chatDayYesterday => 'Gisteren';

  @override
  String get chatDecline => 'Weigeren';

  @override
  String get chatDelete => 'Verwijderen';

  @override
  String get chatDeleteMessage => 'Bericht verwijderen';

  @override
  String get chatDeleteMessageText =>
      'Iedereen in het gesprek ziet dat er een bericht is verwijderd. De tekst en bestanden zijn weg.';

  @override
  String get chatDeleteMessageTitle => 'Dit bericht verwijderen?';

  @override
  String get chatDeleteText => 'Alle berichten en bestanden van het gesprek worden voor iedereen verwijderd.';

  @override
  String chatDeleteTitle(String title) {
    return '$title verwijderen?';
  }

  @override
  String get chatDeliveryDelivered => 'Afgeleverd';

  @override
  String get chatDeliveryFailed => 'Niet afgeleverd';

  @override
  String get chatDeliveryQueued => 'Wacht op verzending';

  @override
  String get chatDeliverySent => 'Verstuurd';

  @override
  String get chatDepartment => 'Afdeling';

  @override
  String get chatDepartmentConversation => 'Iedereen op de afdeling';

  @override
  String chatDraftPrefix(String text) {
    return 'Concept: $text';
  }

  @override
  String get chatEdit => 'Bewerken';

  @override
  String get chatEdited => 'bewerkt';

  @override
  String get chatEditing => 'Je bericht bewerken';

  @override
  String get chatEmptyText => 'Chats met je collega’s en berichten van buiten verschijnen hier.';

  @override
  String get chatEmptyTitle => 'Nog geen gesprekken in de chat';

  @override
  String get chatExtension => 'Toestelnummer';

  @override
  String get chatFileOpenFailed => 'Het bestand kon niet worden geopend.';

  @override
  String chatFileTooLarge(String max) {
    return 'Het bestand is groter dan $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Dit bestandstype is niet toegestaan.';

  @override
  String chatFilesCount(String count) {
    return 'Bestanden: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Maximaal $max bestanden per bericht.';
  }

  @override
  String get chatForbidden => 'Je hebt hier geen toestemming voor.';

  @override
  String get chatGroupTitle => 'Naam van de groep';

  @override
  String get chatLeave => 'Verlaten';

  @override
  String get chatLeaveText => 'Je ziet de groep en de berichten erin niet meer.';

  @override
  String chatLeaveTitle(String title) {
    return '$title verlaten?';
  }

  @override
  String get chatLinkOpenFailed => 'De link kon niet worden geopend.';

  @override
  String get chatLoadFailed => 'De chat kon niet worden geladen.';

  @override
  String get chatLoadOlder => 'Oudere berichten laden';

  @override
  String get chatLoadingConversations => 'Gesprekken laden.';

  @override
  String get chatLoadingMembers => 'Leden laden.';

  @override
  String get chatLoadingMessages => 'Berichten laden.';

  @override
  String get chatLoadingPeople => 'Mensen laden.';

  @override
  String chatLost(String title) {
    return 'Je ziet het gesprek $title niet meer.';
  }

  @override
  String get chatMakeAdmin => 'Beheerder maken';

  @override
  String get chatMakeMember => 'Lid maken';

  @override
  String get chatMakeOwner => 'Groep overdragen';

  @override
  String chatMemberActions(String name) {
    return 'Acties voor $name';
  }

  @override
  String get chatMembers => 'Leden';

  @override
  String chatMembersCount(String count) {
    return 'Leden: $count';
  }

  @override
  String get chatMembersFailed => 'De leden konden niet worden geladen.';

  @override
  String chatMembersTitle(String title) {
    return 'Leden van $title';
  }

  @override
  String get chatMessageActions => 'Berichtacties';

  @override
  String get chatMessageDeleted => 'Dit bericht is verwijderd.';

  @override
  String chatMessageTo(String title) {
    return 'Bericht aan $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Berichten met $title';
  }

  @override
  String get chatMessagesMatching => 'Berichten';

  @override
  String get chatMute => 'Dempen';

  @override
  String get chatMuted => 'Gedempt. Je hoort er alleen van als een bericht jou noemt.';

  @override
  String get chatNew => 'Nieuw gesprek';

  @override
  String get chatNewDirect => 'Eén persoon';

  @override
  String get chatNewGroup => 'Een groep';

  @override
  String get chatNewKind => 'Gesprek met';

  @override
  String get chatNewMessage => 'Nieuw bericht';

  @override
  String chatNewMessageFrom(String name) {
    return 'Nieuw bericht van $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Nieuw gesprek';

  @override
  String get chatNoConversation => 'Geen gesprek geopend';

  @override
  String get chatNoConversationsFiltered => 'Geen gesprek komt overeen.';

  @override
  String get chatNoMembers => 'Geen leden.';

  @override
  String get chatNoMessages => 'Nog geen berichten. Schrijf het eerste.';

  @override
  String get chatNoPeople => 'Er is nog niemand met wie je kunt chatten.';

  @override
  String get chatNoPeopleFound => 'Niemand komt overeen.';

  @override
  String get chatNoPermission => 'U hebt geen toestemming om dit te doen. Vraag het een beheerder.';

  @override
  String get chatNoSmsNumbers => 'Geen van je nummers ontvangt nog sms.';

  @override
  String get chatNotificationChannel => 'Chatberichten';

  @override
  String get chatNotificationMarkRead => 'Markeren als gelezen';

  @override
  String get chatNotificationReply => 'Beantwoorden';

  @override
  String get chatNotificationReplyHint => 'Schrijf een antwoord';

  @override
  String get chatNumbersFailed => 'De sms-nummers konden niet worden geladen.';

  @override
  String chatOfferedTo(String name) {
    return 'aangeboden aan $name';
  }

  @override
  String get chatOfferedToYou => 'aan jou aangeboden';

  @override
  String get chatOffline => 'Offline';

  @override
  String get chatOfflineQueued => 'Wacht op verbinding';

  @override
  String get chatOnline => 'Online';

  @override
  String get chatOpen => 'Openen';

  @override
  String get chatOpenFile => 'Bestand openen';

  @override
  String get chatPeopleFailed => 'De mensen konden niet worden geladen.';

  @override
  String chatPersonInfo(String name) {
    return 'Details voor $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Locatiegegevens konden niet uit deze foto worden verwijderd. Sla deze op als JPEG of PNG, of gebruik $chooseFile.';
  }

  @override
  String get chatPick => 'Kies een gesprek uit de lijst.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Snelle antwoorden';

  @override
  String get chatReadOnlyNotice => 'Neem het gesprek aan om te antwoorden.';

  @override
  String chatRemoveFile(String name) {
    return '$name verwijderen';
  }

  @override
  String get chatRemoveMember => 'Verwijderen';

  @override
  String get chatRemoveMemberText => 'Die persoon ziet de groep en de berichten erin niet meer.';

  @override
  String chatRemoveMemberTitle(String name) {
    return '$name verwijderen?';
  }

  @override
  String get chatRename => 'Hernoemen';

  @override
  String get chatRenameTitle => 'Groep hernoemen';

  @override
  String get chatReopen => 'Heropenen';

  @override
  String get chatReply => 'Beantwoorden';

  @override
  String chatReplyingTo(String name) {
    return 'Antwoord op $name';
  }

  @override
  String get chatRetry => 'Opnieuw proberen';

  @override
  String get chatRoleAdmin => 'Beheerder';

  @override
  String get chatRoleMember => 'Lid';

  @override
  String get chatRoleOwner => 'Eigenaar';

  @override
  String get chatSaveEdit => 'Opslaan';

  @override
  String get chatSaveFile => 'Bestand opslaan';

  @override
  String get chatSearchConversations => 'Gesprekken zoeken';

  @override
  String get chatSearchPeople => 'Mensen zoeken';

  @override
  String get chatSeen => 'Gezien';

  @override
  String get chatSend => 'Versturen';

  @override
  String get chatSendFailed => 'Het bericht kon niet worden verstuurd.';

  @override
  String get chatSending => 'Versturen';

  @override
  String get chatShowAll => 'Alle';

  @override
  String get chatShowClosed => 'Afgehandeld';

  @override
  String get chatShowExternal => 'Klanten';

  @override
  String get chatShowLabel => 'Tonen';

  @override
  String get chatShowMine => 'Mijn';

  @override
  String get chatShowTeam => 'Team';

  @override
  String get chatShowWaiting => 'Wachtend';

  @override
  String get chatSignedOut => 'Log opnieuw in om berichten te lezen en te versturen.';

  @override
  String get chatSmsFirstMessage => 'Eerste bericht';

  @override
  String get chatSmsFrom => 'Verzenden vanaf';

  @override
  String get chatSmsTo => 'Naar nummer';

  @override
  String get chatSmsToHint => 'Zoals je het kiest, bijvoorbeeld 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'Sms naar $number';
  }

  @override
  String get chatSomeone => 'Iemand';

  @override
  String get chatStart => 'Starten';

  @override
  String get chatStartFailed => 'Het gesprek kon niet worden gestart.';

  @override
  String get chatStateActive => 'Overgenomen';

  @override
  String get chatStateClosed => 'Afgehandeld';

  @override
  String get chatStateWaiting => 'Wacht';

  @override
  String chatSystemClosed(String name) {
    return '$name heeft het gesprek als afgehandeld gemarkeerd.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Gesloten na $days dagen zonder bericht.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name wil weer berichten ontvangen.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name wil geen berichten meer ontvangen.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name heeft de groep $title gestart.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name heeft de groep hernoemd naar $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name heeft $member toegevoegd.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name heeft de groep verlaten.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name heeft $member verwijderd.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name heeft $member beheerder gemaakt.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name heeft $member lid gemaakt.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name heeft de groep overgedragen aan $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name heeft het gesprek weer geopend.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name heeft het gesprek overgenomen.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name heeft het gesprek teruggestuurd naar $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name heeft het gesprek overgedragen aan $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'Een medewerker heeft de chat van de bezoeker beëindigd.';

  @override
  String get chatSystemVisitorLeft => 'De bezoeker heeft de chat verlaten.';

  @override
  String get chatSystemVisitorMissed =>
      'Niemand antwoordde op tijd. De bezoeker is gevraagd een bericht achter te laten.';

  @override
  String get chatSystemVisitorOfflineMessage => 'De bezoeker liet een bericht achter toen niemand beschikbaar was.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Overnemen';

  @override
  String get chatTakePhoto => 'Maak een foto';

  @override
  String chatTakenBy(String name) {
    return 'bij $name';
  }

  @override
  String get chatTeamArchived => 'Gearchiveerd naar een back-updoel';

  @override
  String chatTooLong(String max) {
    return 'Het bericht is langer dan $max tekens.';
  }

  @override
  String get chatTranscriptHint => 'Laat dit leeg om geen mail te sturen.';

  @override
  String get chatTranscriptTo => 'Transcript mailen naar';

  @override
  String get chatTransfer => 'Overdragen';

  @override
  String chatTransferBack(String name) {
    return 'Terug naar $name, waar de eerste die antwoordt het overneemt';
  }

  @override
  String get chatTransferFailed => 'Het gesprek kon niet worden overgedragen.';

  @override
  String chatTransferTitle(String title) {
    return '$title overdragen';
  }

  @override
  String chatTypingMany(String count) {
    return 'Mensen aan het typen: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name is aan het typen.';
  }

  @override
  String get chatUnmute => 'Dempen opheffen';

  @override
  String get chatUploadFailed => 'Het bestand kon niet worden geüpload.';

  @override
  String chatUploading(String percent) {
    return 'Uploaden, $percent%';
  }

  @override
  String get chatWriteMessage => 'Schrijf een bericht';

  @override
  String get chatYou => 'Jij';

  @override
  String chatYouNamed(String name) {
    return '$name (jij)';
  }

  @override
  String get close => 'Sluiten';

  @override
  String get commonBack => 'Terug';

  @override
  String get commonContinue => 'Doorgaan';

  @override
  String get commonCopied => 'Gekopieerd naar klembord';

  @override
  String get commonDone => 'Klaar';

  @override
  String get commonLoading => 'Laden...';

  @override
  String get commonNobodyMatches => 'Niemand komt overeen.';

  @override
  String get commonNone => 'Geen';

  @override
  String get commonOff => 'Uit';

  @override
  String get commonOn => 'Aan';

  @override
  String get commonReadOnlyPage => 'U kunt deze pagina bekijken, maar niet wijzigen.';

  @override
  String get commonRefresh => 'Vernieuwen';

  @override
  String get commonRetry => 'Opnieuw proberen';

  @override
  String get commonToday => 'Vandaag';

  @override
  String get commonYesterday => 'Gisteren';

  @override
  String get contactKindFax => 'Fax';

  @override
  String get contactKindHome => 'Thuis';

  @override
  String get contactKindMobile => 'Mobiel';

  @override
  String get contactKindOther => 'Overig';

  @override
  String get contactKindWork => 'Werk';

  @override
  String get contactsCompany => 'Bedrijf';

  @override
  String get contactsEmail => 'E-mail';

  @override
  String get contactsEmptyText => 'Contacten uit het telefoonboek van je telefoonsysteem verschijnen hier.';

  @override
  String get contactsEmptyTitle => 'Nog geen contacten';

  @override
  String get contactsLoadFailed => 'Het telefoonboek kon niet worden geladen.';

  @override
  String contactsMoreThanShown(String count) {
    return 'De eerste $count worden getoond. Zoek om de andere te vinden.';
  }

  @override
  String get contactsNoMatch => 'Niets komt overeen met de zoekopdracht.';

  @override
  String get contactsNotFound => 'Contact niet gevonden';

  @override
  String get contactsOnPhone => 'Op deze telefoon';

  @override
  String get contactsPermissionAllow => 'Contacten toestaan';

  @override
  String get contactsPermissionDeniedText =>
      'Toegang tot contacten staat uit in de instellingen van je telefoon. Contacten blijven op dit apparaat en worden nooit geüpload.';

  @override
  String get contactsPermissionText =>
      'NeoPBX leest de contacten van je telefoon alleen op dit apparaat en uploadt ze nooit.';

  @override
  String get contactsPermissionTitle => 'Contacten op deze telefoon';

  @override
  String get contactsPersonal => 'Persoonlijk';

  @override
  String get contactsPhoneEmptyText =>
      'Contacten met een telefoonnummer uit het adresboek van je telefoon verschijnen hier.';

  @override
  String get contactsPhoneEmptyTitle => 'Geen contacten op deze telefoon';

  @override
  String get contactsPhonebook => 'Telefoonboek';

  @override
  String get contactsSearch => 'Contacten zoeken';

  @override
  String get contactsSourceCompany => 'Bedrijfstelefoonboek';

  @override
  String get contactsSourcePersonal => 'Persoonlijk telefoonboek';

  @override
  String get dayFriday => 'Vrijdag';

  @override
  String get dayMonday => 'Maandag';

  @override
  String get daySaturday => 'Zaterdag';

  @override
  String get daySunday => 'Zondag';

  @override
  String get dayThursday => 'Donderdag';

  @override
  String get dayTuesday => 'Dinsdag';

  @override
  String get dayWednesday => 'Woensdag';

  @override
  String get decline => 'Weigeren';

  @override
  String get deleteLabel => 'Verwijderen';

  @override
  String get desktopAppLockHint =>
      'Vergrendelt het openen van de app met Windows Hello, Touch ID of het wachtwoord van de computer. Inkomende gesprekken en meldingen verschijnen nog steeds.';

  @override
  String get desktopAppLockUnavailable => 'Stel eerst Windows Hello of Touch ID in op deze computer.';

  @override
  String get desktopCallPageAnswered => 'Als ik opneem';

  @override
  String desktopCallPageHint(String number) {
    return 'Een webadres met $number waar het nummer van de beller komt, bijvoorbeeld een zoekopdracht in je klantensysteem. Laat het leeg om niets te openen.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Typ een webadres dat met https:// begint en $number precies één keer bevat.';
  }

  @override
  String get desktopCallPageRinging => 'Als het belt';

  @override
  String get desktopCallPageTitle => 'Pagina voor inkomende gesprekken';

  @override
  String get desktopClearSearch => 'Zoekopdracht wissen';

  @override
  String get desktopCloseToTray => 'Actief blijven na sluiten';

  @override
  String get desktopDock => 'Vastzetten';

  @override
  String get desktopDockMainScreen => 'Hoofdscherm';

  @override
  String desktopDockScreen(String number) {
    return 'Scherm $number';
  }

  @override
  String get desktopDockToEdge => 'Aan de schermrand vastzetten';

  @override
  String get desktopDockWhere => 'Waar moet NeoPBX vastzitten?';

  @override
  String get desktopDockWhereText =>
      'Aan beide kanten van dit scherm beginnen andere monitoren. Kies een scherm en een rand.';

  @override
  String get desktopEnrolAccountNote =>
      'Controleer of je deze telefooncentrale vertrouwt voordat je verdergaat. Deze computer wordt aangemeld bij het account dat de code heeft gemaakt.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Op deze computer is $account al aangemeld bij deze telefooncentrale. Als je doorgaat, wordt die aanmelding vervangen.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Afdrukken wachten in de afdrukwachtrij tot je NeoPBX opent.';

  @override
  String get desktopFaxBackgroundSwitch => 'NeoPBX openen als er iets wordt afgedrukt';

  @override
  String get desktopFaxNotSaved => 'De printerinstellingen konden niet worden opgeslagen. Stel de printer opnieuw in.';

  @override
  String get desktopFaxPopupAdd => 'Pagina’s toevoegen';

  @override
  String get desktopFaxPopupAnother => 'Er is nog een afdruk binnengekomen';

  @override
  String get desktopFaxPopupCancelled => 'Het afdrukken is geannuleerd.';

  @override
  String get desktopFaxPopupMore => 'Meer opties';

  @override
  String get desktopFaxPopupNotAllowed => 'Dit account mag geen faxen versturen. Er is niets verstuurd.';

  @override
  String get desktopFaxPopupPrintout => 'Afdruk';

  @override
  String get desktopFaxPopupReceiving => 'Afdruk wordt ontvangen';

  @override
  String get desktopFaxPopupWaitingServer => 'Wachten op het telefoonsysteem.';

  @override
  String get desktopFaxPreviewReadyOff => 'Afdrukken verschijnen ongeveer een seconde later.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Faxvoorbeeld gereed houden';

  @override
  String get desktopFaxPrintoutsLostOne => '1 afdruk ging verloren toen NeoPBX sloot. Druk hem opnieuw af.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return '$count afdrukken gingen verloren toen NeoPBX sloot. Druk ze opnieuw af.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 afdruk wacht';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count afdrukken wachten';
  }

  @override
  String get desktopFaxQuitBack => 'Terug';

  @override
  String get desktopFaxQuitDiscard => 'Afsluiten en verwijderen';

  @override
  String get desktopFaxQuitUnknown =>
      'Er staan mogelijk afdrukken in de wachtrij. Ga terug om de printer te controleren of sluit af en verwijder de afdrukken.';

  @override
  String get desktopFaxQuitWaitingOne => '1 afdruk wacht en wordt verwijderd.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count afdrukken wachten en worden verwijderd.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'Een afdruk van een ander account is verwijderd. NeoPBX Fax neemt alleen afdrukken van je eigen account aan.';

  @override
  String get desktopFaxRefusedFull =>
      'De afdruk is niet aangenomen: er wachten te veel pagina\'s. Verstuur of annuleer ze eerst.';

  @override
  String get desktopFaxRemove => 'Printer verwijderen';

  @override
  String get desktopFaxSettingsTitle => 'Faxprinter';

  @override
  String get desktopFaxSetup => 'Printer instellen';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Start NeoPBX opnieuw zonder beheerdersrechten om op de achtergrond af te drukken.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name is klaar.';
  }

  @override
  String get desktopFaxStateBusy => 'Printer wordt ingesteld';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'De faxprinter is in gebruik op $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name werkt zoals voorheen. Een beheerder stelt hem nog één keer in om een update af te ronden.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'Een andere printer op deze computer heeft al de naam van de faxprinter. Een beheerder geeft die een andere naam of verwijdert hem en stelt dan de faxprinter in.';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'Je account mag geen printers toevoegen. Een beheerder kan het één keer toestaan.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Deze computer heeft geen afdruksysteem. Installeer CUPS om de faxprinter te gebruiken.';

  @override
  String get desktopFaxStatePolicyOff => 'Je beheerder heeft de faxprinter uitgeschakeld.';

  @override
  String get desktopFaxStatePortTaken =>
      'Een ander programma gebruikt de poort van de faxprinter. Stel de printer in om hem naar een vrije poort te verplaatsen.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'De faxprinter kan de map waarin NeoPBX zijn gegevens bewaart niet gebruiken. Neem contact op met je beheerder.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name is klaar. Afdrukken wachten in de afdrukwachtrij zolang NeoPBX gesloten is.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'Een beheerder moet de faxprinter opnieuw instellen.';

  @override
  String get desktopFaxStateSignedOut =>
      'De printer verschijnt zodra je bent aangemeld bij een telefoonsysteem waarvan je faxen mag versturen.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Je account mag $name niet verwijderen. Vraag een beheerder om de printer te verwijderen in de printerinstellingen van deze computer.';
  }

  @override
  String get desktopFaxStorage =>
      'De faxprinter kan de sleutelbos niet openen. Ontgrendel deze en probeer het opnieuw.';

  @override
  String get desktopFaxUnavailable =>
      'De faxprinter is niet beschikbaar. Controleer de printers van deze computer en probeer het opnieuw.';

  @override
  String get desktopFaxUnreadable => 'De afdruk kon niet worden gelezen. Druk hem opnieuw af.';

  @override
  String get desktopIncomingTitle => 'Inkomend gesprek';

  @override
  String get desktopKeepInTray => 'Blijf actief in het systeemvak als je het venster sluit';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => 'Spatiebalk';

  @override
  String get desktopLinkEmergency => 'Dit is een alarmnummer. Controleer het voordat je belt.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Van een $scheme-link';
  }

  @override
  String get desktopLinkNoSystem => 'Voeg eerst een telefooncentrale toe en open de link daarna opnieuw.';

  @override
  String get desktopLinkPrefill => 'In kiestoetsen zetten';

  @override
  String get desktopLinkTitle => 'Bellen via telefoonlink';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX schrijft geen logboek omdat het deze map niet privé kan maken. Verwijder de map en start NeoPBX opnieuw.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX schrijft geen logboek omdat het niet in deze map kan schrijven. Controleer de vrije schijfruimte en start NeoPBX opnieuw.';

  @override
  String get desktopMicText =>
      'NeoPBX heeft de microfoon nodig om te bellen en gebeld te worden. Sta de microfoon toe voor NeoPBX in de instellingen van de computer en kom dan terug.';

  @override
  String get desktopMoveBack => 'Terugzetten naar deze computer';

  @override
  String get desktopNameOnComputer => 'Naam op deze computer';

  @override
  String get desktopNotifyPermissionOff => 'Meldingen staan uit in de instellingen van de computer.';

  @override
  String get desktopOfflineTitle => 'De server is niet bereikbaar';

  @override
  String get desktopOpenLinks => 'Open telefoonlinks (tel:, callto: en sip:) met NeoPBX';

  @override
  String get desktopOpenLogFolder => 'Logmap openen';

  @override
  String get desktopOpenSystemSettings => 'Systeeminstellingen openen';

  @override
  String get desktopPaperFailed => 'De printers van deze computer kunnen niet worden gelezen.';

  @override
  String desktopPaperRefused(String printers) {
    return 'Een beheerder heeft $printers verwijderd. Zet dit uit en weer aan om ze opnieuw aan te bieden.';
  }

  @override
  String get desktopPaperSwitch => 'Ontvangen faxen afdrukken op de printers van deze computer';

  @override
  String get desktopPasskeyNone => 'Er is op deze computer geen toegangssleutel voor deze telefooncentrale gevonden.';

  @override
  String get desktopPhoneLinks => 'Telefoonlinks openen met NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'Het beleid op deze computer kan niet worden gelezen: $reason. De faxprinter en het starten bij aanmelden blijven uit tot dat wel kan.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'Het beleid op deze computer kan niet worden gelezen: $reason. Wat het de vorige keer instelde, blijft gelden.';
  }

  @override
  String get desktopPolicyNote => 'Je beheerder heeft een deel van deze instellingen voor deze computer vastgelegd.';

  @override
  String get desktopPolicyReasonJson => 'het bestand is geen geldige JSON';

  @override
  String get desktopPolicyReasonLink => 'het bestand is een koppeling';

  @override
  String get desktopPolicyReasonOther => 'het kon niet worden gecontroleerd';

  @override
  String get desktopPolicyReasonOwner => 'de eigenaar is geen beheerder';

  @override
  String get desktopPolicyReasonSize => 'het bestand is te groot';

  @override
  String get desktopPolicyReasonUnchecked => 'het bestand kon op deze computer niet worden gecontroleerd';

  @override
  String get desktopPolicyReasonWritable => 'andere accounts kunnen het bestand of de map wijzigen';

  @override
  String desktopPolicyRefused(String reason) {
    return 'Er is een beleidsbestand gevonden, maar het wordt niet gebruikt: $reason.';
  }

  @override
  String get desktopPolicySet => 'Ingesteld door je beheerder';

  @override
  String desktopPopupOn(String line) {
    return 'Op $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'Een ophangen is nog niet bij de server aangekomen, dus de andere kant is misschien nog verbonden. Als NeoPBX blijft draaien, verstuurt het het ophangen zodra de server terug is.';

  @override
  String get desktopRecoveryText =>
      'Elke code meldt je één keer aan als je deze computer niet meer kunt gebruiken. Bewaar ze op een veilige plek. Je ziet ze alleen nu.';

  @override
  String get desktopRemoveFromComputer => 'Van deze computer verwijderen';

  @override
  String get desktopRingDevice => 'Overgaan op';

  @override
  String get desktopRingDeviceGone => 'Niet verbonden: rinkelt op de uitgang van de computer';

  @override
  String get desktopRingNeedsMicrophone =>
      'Om op een headset over te gaan heeft NeoPBX toestemming voor de microfoon nodig.';

  @override
  String get desktopRingToneSystem => 'Standaard';

  @override
  String get desktopSameAsComputer => 'Zoals de computer';

  @override
  String get desktopSearchAccount => 'account server adres';

  @override
  String get desktopSearchBrowser => 'URL CRM website browser beller';

  @override
  String get desktopSearchChat => 'chat voorbeeld privacy meldingen';

  @override
  String get desktopSearchClipboard => 'klembord plakken telefoonnummer';

  @override
  String get desktopSearchDock => 'scherm monitor vastzetten positie';

  @override
  String get desktopSearchLogout => 'afmelden uitloggen verbreken';

  @override
  String get desktopSearchPrinter => 'printer afdrukken fax wachtrij';

  @override
  String get desktopSearchShortcut => 'sneltoets toetsencombinatie';

  @override
  String get desktopSearchSound => 'bellen beltoon luidspreker headset uitvoer audioapparaat';

  @override
  String get desktopSearchStartup => 'automatisch opstarten autostart inloggen aanmelden';

  @override
  String get desktopSearchStatus => 'aanwezigheid beschikbaarheid niet storen';

  @override
  String get desktopSearchSupport => 'ondersteuning hulp problemen logboeken';

  @override
  String get desktopSearchTheme => 'thema kleur weergave nachtmodus';

  @override
  String get desktopSearchTray => 'systeemvak achtergrond venster sluiten';

  @override
  String get desktopSessionsEndThisComputer =>
      'Hiermee wordt deze computer afgemeld bij deze telefooncentrale. Je kunt je later weer aanmelden.';

  @override
  String get desktopSessionsThisComputer => 'Deze computer';

  @override
  String get desktopSettingsKeyboard => 'Sneltoetsen';

  @override
  String get desktopSettingsNoMatch => 'Geen instelling past bij de zoekopdracht.';

  @override
  String get desktopSettingsSearch => 'Instellingen zoeken';

  @override
  String get desktopSettingsSound => 'Geluid';

  @override
  String get desktopSetupPasskey => 'Een toegangssleutel op deze computer gebruiken';

  @override
  String get desktopShortcutCallSelection => 'Het geselecteerde nummer bellen';

  @override
  String get desktopShortcutCopy => 'Kopieer een nummer in een willekeurig programma en druk op de sneltoets.';

  @override
  String get desktopShortcutInvalid =>
      'Deze sneltoets werkt niet. Gebruik een wijzigingstoets zoals Ctrl, Alt of Shift met één toets, zoals Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Geen';

  @override
  String get desktopShortcutPress => 'Druk op de toetsen, of Backspace voor geen';

  @override
  String get desktopShortcutSelect => 'Selecteer een nummer in een willekeurig programma en druk op de sneltoets.';

  @override
  String get desktopShortcutTaken => 'Een ander programma gebruikt deze sneltoets. Kies een andere.';

  @override
  String get desktopShortcutWayland =>
      'Dit bureaublad geeft apps geen sneltoetsen terwijl een ander programma vooraan staat.';

  @override
  String get desktopShortcutsTitle => 'Toetsenbord';

  @override
  String get desktopSignOutComputer => 'Afmelden op deze computer';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Je krijgt op deze computer geen gesprekken van $name meer tot je je weer aanmeldt.';
  }

  @override
  String get desktopSignOutSystem => 'Afmelden bij deze telefooncentrale';

  @override
  String get desktopStartAtSignIn => 'NeoPBX starten als je je op deze computer aanmeldt';

  @override
  String get desktopStartTitle => 'Starten en telefoonlinks';

  @override
  String get desktopStartup => 'Starten bij aanmelden';

  @override
  String get desktopStripAskBeforeCall => 'Vragen voor bellen vanuit de balk';

  @override
  String desktopStripCallPerson(String name) {
    return '$name bellen?';
  }

  @override
  String get desktopStripEdge => 'Schermrand';

  @override
  String get desktopStripEdgeLeft => 'Links';

  @override
  String get desktopStripEdgeRight => 'Rechts';

  @override
  String get desktopStripFold => 'Inklappen';

  @override
  String get desktopStripMacCovers =>
      'macOS houdt geen schermrand vrij voor apps, dus andere vensters kunnen onder NeoPBX vallen.';

  @override
  String get desktopStripNoDock =>
      'Deze desktop geeft apps geen plek aan de schermrand, dus NeoPBX opent als een normaal venster.';

  @override
  String get desktopStripOpen => 'Openen';

  @override
  String get desktopStripSearch => 'Naam of nummer';

  @override
  String desktopTrayCall(String name) {
    return '$name bellen';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Bellen via $system';
  }

  @override
  String get desktopTrayInCall => 'In gesprek';

  @override
  String get desktopTrayKeepRunning => 'Actief laten';

  @override
  String get desktopTrayQuit => 'Afsluiten';

  @override
  String get desktopTrayReady => 'Klaar om te bellen';

  @override
  String get desktopTrayRinging => 'Er komt een gesprek binnen';

  @override
  String get desktopTraySettings => 'Instellingen…';

  @override
  String get desktopTrayShow => 'NeoPBX tonen';

  @override
  String get desktopUpdateBadSignature =>
      'Een update is niet door de controle gekomen: de handtekening is niet van NeoPBX. Er is niets geïnstalleerd.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'Versie $version is uit. Je beheerder installeert die op deze computer.';
  }

  @override
  String get desktopUpdateByItself => 'Updates installeren terwijl NeoPBX niet wordt gebruikt';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX kon niet naar updates zoeken. Het zoekt later opnieuw.';

  @override
  String desktopUpdateFailed(String version) {
    return 'Versie $version kon niet worden geïnstalleerd. NeoPBX blijft werken zoals het was.';
  }

  @override
  String get desktopUpdateFailedShort => 'Update mislukt';

  @override
  String desktopUpdateInstall(String version) {
    return 'Versie $version installeren';
  }

  @override
  String get desktopUpdateInterrupted =>
      'Een eerdere software-installatie op deze computer is afgebroken. Een beheerder moet “sudo dpkg --configure -a” uitvoeren voordat de update geïnstalleerd kan worden.';

  @override
  String get desktopUpdateLocked =>
      'Een ander programma installeert op dit moment software. Probeer de update later opnieuw.';

  @override
  String get desktopUpdateNoSpace => 'Er is niet genoeg vrije ruimte op deze computer voor de update.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX kan zichzelf niet vervangen in zijn map. Verplaats de AppImage naar een map die je kunt wijzigen om updates te krijgen.';

  @override
  String get desktopUpdateOthersOpen =>
      'Iemand anders heeft NeoPBX open op deze computer. Installeer de update zodra die het heeft gesloten.';

  @override
  String desktopUpdateReady(String version) {
    return 'Versie $version staat klaar. NeoPBX start ervoor opnieuw.';
  }

  @override
  String get desktopUpdateRestart => 'Nu herstarten';

  @override
  String get desktopUpdateWaiting =>
      'Er is op deze computer al een update van NeoPBX onderweg. Die wordt geïnstalleerd zodra NeoPBX daar is afgesloten.';

  @override
  String get desktopUpdateWaitsFax => 'Er is nog een fax onderweg naar het telefoonsysteem. Herstart zodra die er is.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX heeft de microfoon nodig om een begroeting op te nemen. Sta de microfoon toe voor NeoPBX in de instellingen van de computer en probeer het opnieuw.';

  @override
  String get desktopWindowMaximize => 'Maximaliseren';

  @override
  String get desktopWindowMinimize => 'Minimaliseren';

  @override
  String get desktopWindowRestore => 'Vorig formaat';

  @override
  String dialCallAgain(String name, String number) {
    return '$name opnieuw bellen, $number';
  }

  @override
  String dialCallTarget(String name) {
    return '$name bellen';
  }

  @override
  String get dialErase => 'Laatste teken wissen';

  @override
  String dialExtension(String number) {
    return 'Toestel $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Bellen, vult $name in';
  }

  @override
  String get dialHash => 'Hekje';

  @override
  String get dialNothingTyped => 'Niets getypt';

  @override
  String get dialPad => 'Kiesblok';

  @override
  String get dialPaste => 'Plakken';

  @override
  String get dialPasteNotANumber => 'Dit bevat geen telefoonnummer.';

  @override
  String get dialPlaceholder => 'Typ een naam of nummer';

  @override
  String get dialPlus => 'Plusteken toevoegen';

  @override
  String get dialSmartPasteCallCopied => 'Gekopieerd nummer bellen';

  @override
  String get dialSmartPasteLabel => 'Nummer van klembord';

  @override
  String get dialStar => 'Ster';

  @override
  String get errorAddressBlocked => 'Verzoeken vanaf je adres zijn geblokkeerd.';

  @override
  String get errorCertificateAuthority =>
      'Dit apparaat vertrouwt de instantie niet die het certificaat van dit adres heeft uitgegeven, dus de app maakt geen verbinding.';

  @override
  String get errorCertificateExpired =>
      'Het certificaat van dit adres is verlopen of nog niet geldig, dus de app maakt geen verbinding.';

  @override
  String get errorCertificateManaged =>
      'Heeft je organisatie een eigen instantie, dan voert de beheerder die voor NeoPBX in het apparaatbeheer in.';

  @override
  String get errorCertificateName =>
      'Het certificaat op dit adres hoort bij een andere server, dus de app maakt geen verbinding.';

  @override
  String get errorNetwork => 'De server is niet bereikbaar. Controleer je verbinding en probeer het opnieuw.';

  @override
  String get errorNoPermission => 'U hebt geen toestemming om dit te doen. Vraag het een beheerder.';

  @override
  String get errorRateLimited => 'Te veel verzoeken. Wacht even en probeer het opnieuw.';

  @override
  String get errorServer => 'Er is iets misgegaan op de server. Probeer het opnieuw.';

  @override
  String get errorTryAgain => 'Opnieuw proberen';

  @override
  String get faxActionFailed => 'Dat lukte niet. Probeer het opnieuw.';

  @override
  String get faxAllBoxes => 'Alle';

  @override
  String get faxAnswer => 'Antwoorden per fax';

  @override
  String get faxApiNoExtension => 'Je hebt een toestel nodig om faxen te versturen.';

  @override
  String get faxApiNumberNotAllowed =>
      'Je toestel mag dit nummer niet bellen, dus het kan ook geen fax van je krijgen. Vraag het een beheerder.';

  @override
  String get faxApiNumberUnreachable =>
      'Geen lijn bereikt dit nummer. Controleer het nummer of vraag het een beheerder.';

  @override
  String get faxApiPagesBusy => 'De server tekent nu veel faxpagina\'s. Probeer het over een paar seconden opnieuw.';

  @override
  String get faxApiRecipientEmergency => 'Faxen gaan nooit naar alarmnummers. Bel het nummer liever.';

  @override
  String get faxApiRecipientHelpLine => 'Faxen gaan nooit naar hulplijnen. Bel het nummer liever.';

  @override
  String get faxApiRecipientInternal => 'Dit interne nummer is geen faxbox. Vul een faxnummer in.';

  @override
  String get faxApiRecipientOwnBox => 'Dit is het eigen nummer van de faxbox. Vul het faxnummer van de ontvanger in.';

  @override
  String get faxBack => 'Terug naar faxen';

  @override
  String get faxCall => 'Bellen';

  @override
  String faxCancelMessage(String name) {
    return 'De fax aan $name wordt niet verzonden. Pagina\'s die al weg zijn blijven bij de ontvanger.';
  }

  @override
  String get faxCancelTitle => 'Deze fax stoppen?';

  @override
  String get faxCancelled => 'De fax is gestopt.';

  @override
  String get faxCover => 'Voorblad';

  @override
  String get faxDelete => 'Verwijderen';

  @override
  String get faxDeleteAsk => 'Verwijderen…';

  @override
  String get faxDeleteMessage => 'De fax verdwijnt voor iedereen die deze faxbox leest.';

  @override
  String faxDeleteTitle(String name) {
    return 'De fax met $name verwijderen?';
  }

  @override
  String get faxDeleted => 'De fax is verwijderd.';

  @override
  String get faxDocuments => 'Documenten';

  @override
  String get faxDownloadPdf => 'Downloaden als pdf';

  @override
  String get faxErrorBarred => 'Dit toestel mag het nummer niet bellen.';

  @override
  String get faxErrorBlocked => 'Het nummer is geblokkeerd.';

  @override
  String get faxErrorBusy => 'De lijn was bezet.';

  @override
  String get faxErrorCallLimit => 'Een oproeplimiet van het toestel van de afzender is bereikt.';

  @override
  String get faxErrorCancelled => 'De fax is geannuleerd.';

  @override
  String get faxErrorDocumentError => 'Het faxdocument kon niet worden gelezen.';

  @override
  String get faxErrorFailed => 'De fax is mislukt.';

  @override
  String get faxErrorFaxFailed => 'De faxapparaten konden de fax niet afronden.';

  @override
  String get faxErrorHungUp => 'De andere kant hing op tijdens de fax.';

  @override
  String get faxErrorIncomplete => 'Niet alle pagina\'s zijn aangekomen.';

  @override
  String get faxErrorInterrupted => 'De server is tijdens de fax opnieuw gestart.';

  @override
  String faxErrorLineDropped(String page) {
    return 'De verbinding viel weg bij pagina $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'De server is tijdens deze fax opnieuw gestart, dus hij kan bij de ontvanger zijn aangekomen. Vraag het na voordat je hem opnieuw verstuurt.';

  @override
  String get faxErrorNegotiationFailed => 'De faxapparaten konden het niet eens worden over het versturen.';

  @override
  String get faxErrorNoAnswer => 'Niemand nam op.';

  @override
  String get faxErrorNoExtension => 'De afzender heeft geen toestel.';

  @override
  String get faxErrorNoPages => 'Er is geen pagina aangekomen.';

  @override
  String get faxErrorNoRoute => 'Geen uitgaande regel dekt dit nummer.';

  @override
  String get faxErrorNotAFax => 'Op dit nummer nam geen faxapparaat op.';

  @override
  String get faxErrorRecipientInvalid => 'Faxen kunnen niet naar dit nummer.';

  @override
  String get faxErrorRefused => 'Gesprekken naar dit nummer worden geweigerd.';

  @override
  String get faxErrorSenderLeft => 'De afzender mag niet meer vanuit deze box versturen.';

  @override
  String get faxErrorTimeout => 'De fax duurde te lang.';

  @override
  String get faxErrorTooLarge => 'De fax was te groot om te bewaren.';

  @override
  String get faxErrorTransmissionFailed => 'De pagina’s kwamen niet goed door.';

  @override
  String get faxErrorTrunksFailed => 'Geen trunk kon het gesprek aannemen.';

  @override
  String get faxErrorUnavailable => 'Het nummer was niet bereikbaar.';

  @override
  String get faxErrorUnknownNumber => 'Het nummer bestaat niet.';

  @override
  String faxFileDown(String name) {
    return '$name omlaag';
  }

  @override
  String faxFileRemove(String name) {
    return '$name verwijderen';
  }

  @override
  String faxFileUp(String name) {
    return '$name omhoog';
  }

  @override
  String get faxFiles => 'Bestanden';

  @override
  String get faxForward => 'Doorsturen per mail…';

  @override
  String faxForwardDomains(String domains) {
    return 'Alleen adressen bij $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'naam@example.com';

  @override
  String get faxForwardSend => 'Doorsturen';

  @override
  String get faxForwardTitle => 'Doorsturen per mail';

  @override
  String get faxForwardTo => 'Aan';

  @override
  String get faxForwardedOne => 'De fax gaat per mail weg.';

  @override
  String get faxFrom => 'Van';

  @override
  String get faxLeftMinute => 'nog ongeveer 1 minuut';

  @override
  String faxLeftMinutes(String count) {
    return 'nog ongeveer $count minuten';
  }

  @override
  String get faxLeftSeconds => 'nog een paar seconden';

  @override
  String get faxLeftUnderMinute => 'nog minder dan een minuut';

  @override
  String get faxLoadFailed => 'De faxen konden niet worden geladen.';

  @override
  String get faxMarkUnread => 'Als ongelezen markeren';

  @override
  String faxMore(String name) {
    return 'Meer voor de fax met $name';
  }

  @override
  String get faxMyBox => 'Persoonlijk';

  @override
  String get faxNew => 'Nieuwe fax';

  @override
  String get faxNewTo => 'Nieuwe fax naar dit nummer';

  @override
  String get faxNoBoxText => 'Vraag een beheerder om een faxbox.';

  @override
  String get faxNoBoxTitle => 'Geen faxbox';

  @override
  String get faxNoCamera => 'Dit apparaat heeft geen camera om mee te scannen.';

  @override
  String get faxNoPictures => 'Deze server kan de pagina\'s niet tonen. Download de pdf om de fax te lezen.';

  @override
  String get faxNone => 'Nog geen faxen.';

  @override
  String get faxNoneFound => 'Geen fax past.';

  @override
  String get faxNote => 'Notitie op het voorblad';

  @override
  String get faxNotePlaceholder => 'Een notitie voor de ontvanger';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'De fax aan $name is niet verstuurd. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'De fax aan $name is verstuurd.';
  }

  @override
  String faxPage(String page) {
    return 'Pagina $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Pagina $page van $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count pagina';
  }

  @override
  String faxPagesOther(String count) {
    return '$count pagina\'s';
  }

  @override
  String get faxPagesStrip => 'Pagina\'s';

  @override
  String get faxPhotos => 'Foto\'s';

  @override
  String get faxPreview => 'Pagina\'s zoals de ontvanger ze krijgt';

  @override
  String get faxPreviewEmpty => 'Voeg een document of het voorblad toe om de pagina\'s te zien.';

  @override
  String get faxPreviewLoading => 'Pagina\'s worden voorbereid';

  @override
  String get faxPreviewTo => 'Typ een faxnummer of een naam om te beginnen.';

  @override
  String get faxPrint => 'Afdrukken';

  @override
  String get faxPrintAgain => 'Opnieuw afdrukken';

  @override
  String faxPrintCancelled(String printer) {
    return 'Niet afgedrukt: $printer is verwijderd.';
  }

  @override
  String get faxPrintElsewhere => 'Op een andere printer afdrukken';

  @override
  String get faxPrintElsewhereNone => 'Geen andere printer is gereed.';

  @override
  String faxPrintFailed(String printer) {
    return 'Niet afgedrukt op $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Afgedrukt op $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Wordt afgedrukt op $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Mogelijk al afgedrukt op $printer. Kijk daar voordat je opnieuw afdrukt.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Wacht op $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Verwijderen';

  @override
  String get faxPrintoutsDiscardMessage =>
      'Ze worden van deze computer verwijderd. Druk ze opnieuw af om ze te verzenden.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Wachtende afdruk verwijderen?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return '$count wachtende afdrukken verwijderen?';
  }

  @override
  String get faxPrintoutsJoin => 'Pagina’s aan deze fax toevoegen';

  @override
  String faxPrintoutsMoreOne(String count) {
    return 'Nog $count afdruk wacht';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return 'Nog $count afdrukken wachten';
  }

  @override
  String get faxPrintoutsOpen => 'Openen';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count afdruk wacht sinds $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count afdrukken wachten sinds $time';
  }

  @override
  String get faxProgressConnected => 'Verbonden';

  @override
  String get faxProgressDialling => 'Kiest';

  @override
  String faxProgressFailed(String reason) {
    return 'Niet verzonden. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Niet ontvangen. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Ontvangt pagina $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, nieuwe poging om $time ($attempt van $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Verzendt pagina $page van $pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Verzendt pagina $page van $pages';
  }

  @override
  String get faxProgressWaiting => 'Wacht op verzenden';

  @override
  String get faxReasonBusy => 'In gesprek';

  @override
  String get faxReasonCallLimit => 'Oproeplimiet bereikt';

  @override
  String get faxReasonFailed => 'Mislukt';

  @override
  String get faxReasonFaxFailed => 'De faxapparaten begrepen elkaar niet';

  @override
  String get faxReasonHungUp => 'De andere kant heeft opgehangen';

  @override
  String get faxReasonNoAnswer => 'Geen antwoord';

  @override
  String get faxReasonTimeout => 'Duurde te lang';

  @override
  String get faxReasonTrunksFailed => 'Geen lijn vrij';

  @override
  String get faxReasonUnavailable => 'Niet bereikbaar';

  @override
  String get faxReceived => 'ontvangen';

  @override
  String get faxRefuseCorrupt =>
      'Een bestand is niet te lezen. Open het, sla het opnieuw op als pdf en voeg het opnieuw toe.';

  @override
  String get faxRefuseFailed => 'De fax kan niet worden voorbereid. Probeer het zo opnieuw.';

  @override
  String get faxRefuseNoExtension => 'Je hebt een toestel nodig om te faxen. Vraag er een aan een beheerder.';

  @override
  String get faxRefuseNumber => 'Dit is geen faxnummer. Controleer het en typ het opnieuw.';

  @override
  String get faxRefusePdf =>
      'Deze server leest geen pdf\'s. Voeg de pagina\'s toe als afbeeldingen of vraag een beheerder om poppler-utils te installeren.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'De bestanden zijn groter dan $size. Laat er een paar weg of scan ze met een lagere resolutie.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Een fax heeft hoogstens $pages pagina\'s. Laat pagina\'s weg of verstuur twee faxen.';
  }

  @override
  String get faxRefuseUnsupported =>
      'Dit bestand is geen pdf en geen afbeelding. Sla het op als pdf en voeg het opnieuw toe.';

  @override
  String get faxRetried => 'De fax wordt opnieuw verzonden.';

  @override
  String get faxScan => 'Scannen';

  @override
  String get faxScanAgain => 'Opnieuw';

  @override
  String get faxScanCrop => 'Sleep de hoeken naar de randen van de pagina.';

  @override
  String faxScanName(String page) {
    return 'Scan $page';
  }

  @override
  String get faxScanUse => 'Pagina gebruiken';

  @override
  String get faxSearch => 'Faxen zoeken';

  @override
  String get faxSearchPlaceholder => 'Naam, nummer of onderwerp';

  @override
  String get faxSend => 'Fax verzenden';

  @override
  String get faxSendAgain => 'Opnieuw verzenden';

  @override
  String get faxSendNow => 'Verzenden';

  @override
  String faxSendPagesOne(String count) {
    return '$count pagina verzenden';
  }

  @override
  String faxSendPagesOther(String count) {
    return '$count pagina\'s verzenden';
  }

  @override
  String get faxSent => 'verzonden';

  @override
  String get faxShare => 'PDF delen';

  @override
  String get faxStageDone => 'Klaar';

  @override
  String get faxStatusCancelled => 'Geannuleerd';

  @override
  String get faxStop => 'Fax stoppen';

  @override
  String get faxSwitch => 'Voicemail of fax';

  @override
  String faxTabNew(String count) {
    return 'Voicemail en fax, $count nieuw';
  }

  @override
  String get faxTo => 'Aan';

  @override
  String get faxToChange => 'Andere ontvanger kiezen';

  @override
  String get faxToPlaceholder => 'Faxnummer of naam';

  @override
  String get faxUnknownNumber => 'Onbekend nummer';

  @override
  String get faxUnread => 'ongelezen';

  @override
  String forwardActiveAll(String number) {
    return 'Alle gesprekken gaan naar $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Gesprekken bij bezet gaan naar $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Onbeantwoorde gesprekken gaan naar $number';
  }

  @override
  String get forwardTurnOff => 'Uitzetten';

  @override
  String forwardingAllCallers(String when) {
    return '$when: alle bellers';
  }

  @override
  String get forwardingAllCallersShort => 'Alle bellers';

  @override
  String get forwardingBoxUnknown => 'Een voicemailbox die je niet kunt zien';

  @override
  String get forwardingBusyNow => 'In gesprek';

  @override
  String get forwardingCallerPattern => 'Bellers';

  @override
  String get forwardingCallerPatternHint =>
      'Een nummer, een toestel, anonymous, of cijfers met * aan het begin of eind. Leeg voor alle bellers.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Bellers: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'De doorschakeling is intussen gewijzigd. Nu zie je wat geldt; voer je wijziging opnieuw uit.';

  @override
  String get forwardingChooseBox => 'Kies een voicemailbox';

  @override
  String get forwardingChooseExtension => 'Kies een toestel';

  @override
  String get forwardingColDays => 'Dagen';

  @override
  String get forwardingDaysEvery => 'Elke dag';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, $from tot $to';
  }

  @override
  String get forwardingDaysWeekdays => 'Maandag tot vrijdag';

  @override
  String get forwardingDaysWeekend => 'Weekend';

  @override
  String get forwardingDid => 'Gebeld nummer';

  @override
  String get forwardingDidHint => 'Alleen gesprekken naar dit nummer. Leeg voor elk gesprek.';

  @override
  String forwardingDidLine(String number) {
    return 'Naar $number';
  }

  @override
  String get forwardingDndNote =>
      'Niet storen laat geen enkel apparaat bellen. Gesprekken gaan waar de regels hieronder zeggen, of eindigen. Tot een uur na een noodoproep gaan gesprekken van buiten toch over, omdat de meldkamer kan terugbellen.';

  @override
  String get forwardingDuration => 'Hoe lang';

  @override
  String get forwardingDurationHint => 'Daarna gaat de status terug naar de vorige.';

  @override
  String get forwardingDurationNone => 'Tot ik hem verander';

  @override
  String get forwardingExceptionAdd => 'Uitzondering toevoegen';

  @override
  String get forwardingExceptionAddTitle => 'Uitzondering toevoegen';

  @override
  String get forwardingExceptionDelete => 'Verwijderen';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'De uitzondering $name verwijderen? Haar gesprekken volgen dan weer de statusregels.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Uitzondering verwijderen';

  @override
  String get forwardingExceptionDeleted => 'Uitzondering verwijderd.';

  @override
  String get forwardingExceptionDestination => 'Waar de gesprekken heen gaan';

  @override
  String get forwardingExceptionEdit => 'Bewerken';

  @override
  String get forwardingExceptionEditTitle => 'Uitzondering bewerken';

  @override
  String get forwardingExceptionName => 'Naam';

  @override
  String get forwardingExceptionNameHint => 'Om haar terug te vinden, bijvoorbeeld Kantoor Hamburg.';

  @override
  String get forwardingExceptionSave => 'Uitzondering opslaan';

  @override
  String get forwardingExceptionSaved => 'Uitzondering opgeslagen.';

  @override
  String get forwardingExceptionUnnamed => 'Zonder naam';

  @override
  String get forwardingExceptionsEmpty => 'Geen uitzonderingen. Elk gesprek volgt de statusregels.';

  @override
  String get forwardingExceptionsNote =>
      'Uitzonderingen komen voor de statusregels, in deze volgorde. De eerste die past bij beller, nummer en tijd neemt het gesprek.';

  @override
  String get forwardingExceptionsTitle => 'Uitzonderingen';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: bellers van buiten';
  }

  @override
  String get forwardingFollowHours => 'De status met de openingstijden wijzigen';

  @override
  String get forwardingFollowHoursHint => 'Een zelf gekozen status geldt tot de openingstijden weer wisselen.';

  @override
  String get forwardingFrom => 'Van';

  @override
  String get forwardingHoursInvalid => 'Vul beide tijden in, of geen, en twee verschillende tijden.';

  @override
  String get forwardingHoursNote =>
      'Zonder dagen geldt elke dag. Zonder tijden geldt de hele dag. De tijden gelden in de tijdzone van de afdeling.';

  @override
  String get forwardingHoursTitle => 'Dagen en tijden';

  @override
  String get forwardingIgnoreRingGroups => 'Laat mij buiten gesprekken naar belgroepen';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: bellers van deze telefooncentrale';
  }

  @override
  String get forwardingLoadFailed => 'Dit kon niet worden geladen.';

  @override
  String get forwardingMessage => 'Bericht';

  @override
  String get forwardingMessageHint => 'Anderen zien het naast je status, bijvoorbeeld Terug om 14.00 uur.';

  @override
  String get forwardingMobileConfirm => 'Gesprekken op de mobiel met 1 aannemen';

  @override
  String get forwardingMobileConfirmHint =>
      'De mobiel hoort een toon en neemt het gesprek aan met 1. Neemt de voicemail van de mobiel op, dan telt het gesprek als niet beantwoord.';

  @override
  String get forwardingMobileNumber => 'Mobiel nummer';

  @override
  String get forwardingMobileNumberHint =>
      'Het nummer dat Mijn mobiel belt. Het gesprek gaat uit als een gesprek dat jij voert, met je belbeperking.';

  @override
  String get forwardingMobileTitle => 'Mijn mobiel';

  @override
  String get forwardingMultipleCalls => 'Meer gesprekken aannemen tijdens een gesprek';

  @override
  String get forwardingMultipleCallsHint =>
      'Uit: zolang je in gesprek bent, volgen nieuwe gesprekken de regel voor in gesprek.';

  @override
  String get forwardingNameCustom1 => 'Naam van de eerste eigen status';

  @override
  String get forwardingNameCustom2 => 'Naam van de tweede eigen status';

  @override
  String get forwardingNamesNote =>
      'Jouw namen voor de twee eigen statussen. Leeg neemt de naam van de telefooncentrale.';

  @override
  String get forwardingNamesTitle => 'Namen van statussen';

  @override
  String get forwardingNoExtension =>
      'Je account heeft geen toestel, dus geen status en geen doorschakeling. Vraag een beheerder erom.';

  @override
  String get forwardingOfficeHoursTitle => 'Openingstijden';

  @override
  String get forwardingPickPlace => 'Kies een bestemming';

  @override
  String get forwardingPush => 'De apps melden dat er een gesprek binnenkomt';

  @override
  String get forwardingQueues => 'Wachtrijen';

  @override
  String get forwardingQueuesHint =>
      'Wat deze status met je wachtrij-aanmeldingen doet. Afmelden haalt je uit je wachtrijen en meldt je weer aan zodra je een status kiest die niet afmeldt.';

  @override
  String get forwardingQueuesKeep => 'Laten zoals ze zijn';

  @override
  String get forwardingQueuesLogIn => 'Aanmelden bij mijn wachtrijen';

  @override
  String get forwardingQueuesLogOut => 'Afmelden bij mijn wachtrijen';

  @override
  String get forwardingRebound => 'Hier opnieuw laten overgaan als daar niemand opneemt';

  @override
  String get forwardingRingDevices => 'Mijn apparaten laten bellen';

  @override
  String get forwardingRingDevicesHint => 'Uit stuurt elk gesprek meteen naar de regel voor geen antwoord.';

  @override
  String get forwardingRingMobile => 'Mijn mobiel tegelijk laten bellen';

  @override
  String get forwardingRingMobileHint => 'Hiervoor is hieronder een mobiel nummer nodig.';

  @override
  String get forwardingRingSeconds => 'Beltijd in seconden';

  @override
  String get forwardingRingSecondsHint =>
      'Hoe lang de apparaten bellen voordat een gesprek als niet beantwoord telt. 0 neemt de beltijd van het toestel.';

  @override
  String get forwardingRingSecondsInvalid => 'De beltijd is 0 of 5 tot 600 seconden.';

  @override
  String get forwardingRulesNote =>
      'Kies een status en geef aan waar de gesprekken heen gaan. Bellers van deze telefooncentrale en bellers van buiten kunnen naar verschillende plekken gaan.';

  @override
  String get forwardingRulesTitle => 'Doorschakelen per status';

  @override
  String get forwardingSameForAll => 'Hetzelfde voor alle bellers';

  @override
  String get forwardingSave => 'Doorschakeling opslaan';

  @override
  String get forwardingSaveFailed => 'De doorschakeling kon niet worden opgeslagen.';

  @override
  String get forwardingSaved => 'Doorschakeling opgeslagen.';

  @override
  String get forwardingSendTo => 'Gesprekken sturen naar';

  @override
  String get forwardingSkipHolidays => 'Niet op feestdagen';

  @override
  String get forwardingStatusCustom1 => 'Lunch';

  @override
  String get forwardingStatusCustom2 => 'Zakenreis';

  @override
  String get forwardingTargetBusy => 'Bezettoon';

  @override
  String get forwardingTargetCallFlow => 'Belstroom';

  @override
  String get forwardingTargetExtension => 'Ander toestel';

  @override
  String get forwardingTargetExternal => 'Extern nummer';

  @override
  String get forwardingTargetFax => 'Faxbox';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'Bij een regel van $status ontbreekt het toestel of het nummer.';
  }

  @override
  String get forwardingTargetMenu => 'Menu';

  @override
  String get forwardingTargetMissing => 'Kies een toestel of vul een nummer in.';

  @override
  String get forwardingTargetMyMobile => 'Mijn mobiel';

  @override
  String get forwardingTargetNone => 'Nergens heen, gesprek beëindigen';

  @override
  String get forwardingTargetQueue => 'Wachtrij';

  @override
  String get forwardingTargetRingGroup => 'Belgroep';

  @override
  String get forwardingTargetUnknown => 'Een bestemming die je niet kunt zien';

  @override
  String get forwardingTargetVoicemail => 'Voicemail';

  @override
  String get forwardingTo => 'Tot';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Tot $at, daarna $status';
  }

  @override
  String get forwardingWhenBreak => 'Tijdens pauzes';

  @override
  String get forwardingWhenBusy => 'Bij in gesprek';

  @override
  String get forwardingWhenBusyHint => 'Als je geen gesprekken meer aanneemt of er een weigert.';

  @override
  String get forwardingWhenClosed => 'Buiten openingstijd';

  @override
  String get forwardingWhenHoliday => 'Op feestdagen';

  @override
  String get forwardingWhenNoAnswer => 'Als niemand opneemt';

  @override
  String get forwardingWhenNoAnswerHint => 'Na de beltijd, of meteen als geen apparaat belt.';

  @override
  String get forwardingWhenOpen => 'Tijdens openingstijd';

  @override
  String get forwardingWhenTimes => 'Op dagen en tijden';

  @override
  String get forwardingWhenUnregistered => 'Als geen apparaat online is';

  @override
  String get forwardingWhenUnregisteredHint => 'Als geen van je telefoons, apps of webtelefoons is aangemeld.';

  @override
  String get hold => 'In de wacht';

  @override
  String get keypad => 'Toetsenblok';

  @override
  String get knockAdmit => 'Toelaten';

  @override
  String knockCount(String count) {
    return 'Wachtend: $count';
  }

  @override
  String get knockDeny => 'Weigeren';

  @override
  String get knockFailed => 'Dat lukte niet. Probeer het opnieuw.';

  @override
  String get knockJoin => 'Deelnemen';

  @override
  String knockMore(String count) {
    return 'Nog $count wachten';
  }

  @override
  String get knockNone => 'Er wacht nu niemand';

  @override
  String get knockNotice => 'Er wacht iemand op uw vergadering';

  @override
  String get knockPersonal => 'Persoonlijke ruimte';

  @override
  String get knockTitle => 'Wie op uw vergaderingen wacht';

  @override
  String get microphone => 'Microfoon';

  @override
  String get mute => 'Dempen';

  @override
  String get password => 'Wachtwoord';

  @override
  String get phoneDeviceDisabled => 'Dit apparaat staat uit voor gesprekken. Vraag een beheerder om het aan te zetten.';

  @override
  String get phoneDeviceRemoved =>
      'Dit apparaat is verwijderd. Maak opnieuw verbinding om hier te bellen en gebeld te worden.';

  @override
  String get phoneNoCalls => 'Bellen kan nu niet op dit apparaat.';

  @override
  String get phoneReplaced => 'De telefoon is in een andere kopie van deze app geopend.';

  @override
  String get phoneServerRefused => 'De server heeft dit apparaat niet geaccepteerd.';

  @override
  String get phoneSetupCopy => 'Link kopiëren';

  @override
  String get phoneSetupExpired => 'De instellink is verlopen.';

  @override
  String get phoneSetupHide => 'Verbergen';

  @override
  String get phoneSetupLink => 'Instellink voor de telefoonapp';

  @override
  String get phoneSetupQr => 'QR-code voor het instellen van de telefoonapp';

  @override
  String get phoneSetupReplace => 'Vervangen';

  @override
  String get phoneSetupScan => 'Scan deze code in de NeoPBX-app. De link werkt één keer en verloopt na vijf minuten.';

  @override
  String get phoneSetupShow => 'QR-code tonen';

  @override
  String get phoneSetupTitle => 'De telefoonapp instellen';

  @override
  String get phoneSignInUnreadable =>
      'De app kan de opgeslagen aanmelding niet lezen. Ontgrendel de sleutelbos of meld je opnieuw aan.';

  @override
  String get pushCheckBattery => 'Batterijbesparing kan gesprekken tegenhouden als NeoPBX op de achtergrond is.';

  @override
  String get pushCheckDoNotDisturb =>
      'Niet storen houdt gesprekken tegen. Laat gesprekken van iedereen door om ze te horen.';

  @override
  String get pushCheckFullScreen => 'Gesprekken kunnen het scherm niet vullen als de telefoon vergrendeld is.';

  @override
  String get pushCheckMicrophone => 'De microfoon staat uit voor NeoPBX. De ander hoort je niet.';

  @override
  String get pushCheckNotifications =>
      'Meldingen staan uit voor NeoPBX. Gesprekken verschijnen misschien niet als de app gesloten is.';

  @override
  String get pushChecksOk => 'Niets op deze telefoon houdt gesprekken tegen.';

  @override
  String get pushChecksText => 'Controleer of gesprekken deze telefoon bereiken als NeoPBX gesloten is.';

  @override
  String get pushChecksTitle => 'Gesprekken als de app gesloten is';

  @override
  String get pushEndedOffline => 'Het gesprek eindigde terwijl deze telefoon offline was.';

  @override
  String get pushNewFax => 'Nieuwe fax';

  @override
  String get pushNewVoicemail => 'Nieuw voicemailbericht';

  @override
  String get pushOnlyWhileOpen =>
      'Deze versie heeft geen pushdienst, dus oproepen komen alleen binnen terwijl NeoPBX open is.';

  @override
  String get pushProvisionalCaller => 'NeoPBX-oproep';

  @override
  String get pushTestButton => 'Stuur een testoproep naar deze telefoon';

  @override
  String get pushTestCallName => 'NeoPBX-testoproep';

  @override
  String get pushTestLost =>
      'De testoproep verliet de telefooncentrale maar bereikte deze telefoon niet. Controleer de punten hierboven.';

  @override
  String get pushTestRang => 'De testoproep ging over op deze telefoon.';

  @override
  String get pushTestRefused => 'De pushdienst weigerde de testoproep. Vraag je beheerder de pushrelay te controleren.';

  @override
  String get pushTestSent => 'Sluit nu de app of vergrendel de telefoon. De testoproep gaat over 10 seconden over.';

  @override
  String get pushTestUnknown => 'De telefooncentrale kan niet zeggen wat er met de testoproep is gebeurd.';

  @override
  String get pushTestWaiting => 'De testoproep is onderweg.';

  @override
  String get queuesActionFailed => 'Dat lukte niet. Probeer het opnieuw.';

  @override
  String get queuesEndBreak => 'Pauze beëindigen';

  @override
  String get queuesLogInAll => 'Overal aanmelden';

  @override
  String get queuesLogOutAll => 'Overal afmelden';

  @override
  String get queuesLoggedIn => 'Aangemeld';

  @override
  String queuesLoggedInTo(String name) {
    return 'Aangemeld bij $name';
  }

  @override
  String get queuesMineFailed => 'Je wachtrijen konden niet worden geladen.';

  @override
  String get queuesOnBreakSince => 'Pauze sinds';

  @override
  String get queuesStateAvailable => 'Vrij';

  @override
  String get queuesStateBusy => 'In gesprek';

  @override
  String get queuesStateLoggedOut => 'Afgemeld';

  @override
  String get queuesStateOnBreak => 'Pauze';

  @override
  String get queuesStateRinging => 'Gaat over';

  @override
  String get queuesStateWrapUp => 'Nawerk';

  @override
  String get queuesTakeBreak => 'Pauze nemen';

  @override
  String get queuesTitle => 'Mijn wachtrijen';

  @override
  String get readOnlyPage => 'U kunt deze pagina bekijken, maar niet wijzigen.';

  @override
  String get recentAddContact => 'Toevoegen aan contacten';

  @override
  String get recentAll => 'Alle';

  @override
  String get recentCallBack => 'Terugbellen';

  @override
  String get recentContactsDenied => 'Geef toegang tot contacten in de telefooninstellingen om dit nummer op te slaan.';

  @override
  String get recentCopyNumber => 'Nummer kopiëren';

  @override
  String get recentDetailFailed => 'De details van het gesprek konden niet worden geladen.';

  @override
  String get recentEarpiece => 'Oorstuk';

  @override
  String get recentElsewhere => 'Door iemand anders aangenomen';

  @override
  String get recentEmptyIncoming => 'Geen inkomende gesprekken.';

  @override
  String get recentEmptyMissed => 'Geen gemiste gesprekken.';

  @override
  String get recentEmptyOutgoing => 'Geen uitgaande gesprekken.';

  @override
  String get recentEmptyText => 'Gesprekken die je op een van je apparaten voert en aanneemt, verschijnen hier.';

  @override
  String get recentEmptyTitle => 'Nog geen gesprekken';

  @override
  String get recentFactCall => 'Gesprek';

  @override
  String get recentFactDevice => 'Apparaat';

  @override
  String get recentFactLength => 'Duur';

  @override
  String get recentFactLine => 'Lijn';

  @override
  String get recentFactQuality => 'Kwaliteit';

  @override
  String get recentFactQueue => 'Wachtrij';

  @override
  String get recentFactWhen => 'Wanneer';

  @override
  String get recentHelpLine => 'Hulplijn';

  @override
  String get recentHiddenNumber => 'Verborgen nummer';

  @override
  String get recentIncoming => 'Inkomend';

  @override
  String get recentLoadFailed => 'De gesprekken konden niet worden geladen.';

  @override
  String get recentLoadMore => 'Meer laden';

  @override
  String get recentMissed => 'Gemist';

  @override
  String get recentMissedAsFax => 'Gemiste oproep, klonk als een faxapparaat';

  @override
  String get recentNoExtension => 'Je account heeft nog geen toestelnummer.';

  @override
  String get recentOpenDialPad => 'Toetsenblok openen';

  @override
  String get recentOutgoing => 'Uitgaand';

  @override
  String get recentPause => 'Pauzeren';

  @override
  String get recentPlay => 'Afspelen';

  @override
  String get recentPlayerFailed => 'Het geluid kon niet worden afgespeeld.';

  @override
  String get recentPosition => 'Positie';

  @override
  String get recentRecordingForbidden => 'Je kunt op deze server geen opnamen beluisteren.';

  @override
  String get recentRecordingProcessing => 'De opname wordt voorbereid.';

  @override
  String get recentRecordingTitle => 'Opname';

  @override
  String get recentSavedContact => 'Opgeslagen in contacten';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Spreker $channel';
  }

  @override
  String get recentSummaryTitle => 'Samenvatting';

  @override
  String get recentTranscribe => 'Transcriberen';

  @override
  String get recentTranscriptLoadFailed => 'De transcriptie kon niet worden geladen.';

  @override
  String get recentTranscriptNone => 'Er is geen transcriptie.';

  @override
  String get recentTranscriptPending => 'De transcriptie wordt gemaakt.';

  @override
  String get recentTranscriptSilent => 'Er werd niets in gezegd.';

  @override
  String get recentTranscriptTitle => 'Transcriptie';

  @override
  String get record => 'Opnemen';

  @override
  String get recordingsActionFailed => 'Dat is niet gelukt. Probeer het opnieuw.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from naar $to';
  }

  @override
  String get recordingsDelete => 'Verwijderen';

  @override
  String get recordingsDeleteConfirm =>
      'De opname wordt op de server en in het archief verwijderd. Dit kan niet ongedaan worden gemaakt.';

  @override
  String get recordingsDeleteTitle => 'Deze opname verwijderen?';

  @override
  String get recordingsEmpty => 'Er is nog geen gesprek opgenomen.';

  @override
  String get recordingsLoadFailed => 'De opnamen konden niet worden geladen.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: niet opgenomen';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: niet opgenomen vanaf $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: niet opgenomen van $from tot $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: niet opgenomen tot $to';
  }

  @override
  String get recordingsNotPlayable => 'Deze opname heeft geen bestand om af te spelen.';

  @override
  String get recordingsTitle => 'Opnamen';

  @override
  String get recoveryCode => 'Herstelcode';

  @override
  String get refresh => 'Vernieuwen';

  @override
  String get retry => 'Opnieuw';

  @override
  String get save => 'Opslaan';

  @override
  String get sessionsAppHeading => 'Appsessies';

  @override
  String get sessionsBrowserHeading => 'Browsersessies';

  @override
  String get sessionsBrowserWebOnly => 'Browsersessies kunnen alleen in de webconsole worden bekeken en beëindigd.';

  @override
  String get sessionsEmpty => 'Geen sessies.';

  @override
  String get sessionsEnd => 'Beëindigen';

  @override
  String get sessionsEndFailed => 'De sessie kon niet worden beëindigd.';

  @override
  String get sessionsEndThisPhone =>
      'Hiermee meld je deze telefoon af bij deze telefooncentrale. Je kunt je later opnieuw aanmelden.';

  @override
  String sessionsLastSeen(String time) {
    return 'Laatst actief: $time';
  }

  @override
  String get sessionsLoadFailed => 'De sessies konden niet worden geladen.';

  @override
  String get sessionsOwnNote => 'Waar je account nu is aangemeld.';

  @override
  String get sessionsSignOutEverywhere => 'Overal afmelden…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Elke sessie van je account eindigt, ook deze. Daarna meld je je opnieuw aan.';

  @override
  String sessionsStartedAt(String date) {
    return 'Aangemeld $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Aangemeld $date vanaf $ip';
  }

  @override
  String get sessionsTitle => 'Sessies';

  @override
  String get sessionsUnknownDevice => 'Onbekende browser';

  @override
  String get settingsAbout => 'Over';

  @override
  String get settingsAllowNotifications => 'Meldingen toestaan';

  @override
  String get settingsAppLock => 'App-vergrendeling';

  @override
  String get settingsAppLock15m => '15 minuten';

  @override
  String get settingsAppLock1m => '1 minuut';

  @override
  String get settingsAppLock30m => '30 minuten';

  @override
  String get settingsAppLock5m => '5 minuten';

  @override
  String get settingsAppLockAfter => 'Vergrendelen na';

  @override
  String get settingsAppLockHint =>
      'Vergrendelt het openen van de app met vingerafdruk, gezichtsherkenning of de schermvergrendeling van de telefoon en verbergt inhoud in de app-wisselaar. Inkomende oproepen en meldingen blijven zichtbaar.';

  @override
  String get settingsAppLockImmediately => 'Direct';

  @override
  String get settingsAppLockUnavailable =>
      'Stel eerst vingerafdruk, gezichtsherkenning of schermvergrendeling in via de telefooninstellingen.';

  @override
  String get settingsAppLockedReason => 'NeoPBX ontgrendelen';

  @override
  String get settingsAppLockedTitle => 'NeoPBX is vergrendeld';

  @override
  String get settingsAppUnlock => 'Ontgrendelen';

  @override
  String get settingsAppearance => 'Weergave';

  @override
  String get settingsCallWaiting => 'Wisselgesprek';

  @override
  String get settingsCalls => 'Oproepen';

  @override
  String get settingsClose => 'Instellingen sluiten';

  @override
  String get settingsDefaultRoute => 'Standaard audioroute';

  @override
  String get settingsDeviceOffline => 'Offline';

  @override
  String get settingsDeviceOnline => 'Online';

  @override
  String get settingsDevicesEmpty => 'Geen geregistreerde apparaten.';

  @override
  String get settingsDevicesHeading => 'Geregistreerde apparaten';

  @override
  String get settingsDevicesNoPermission => 'Alleen beheerders kunnen de apparaten van deze telefooncentrale bekijken.';

  @override
  String get settingsDiagnostics => 'Diagnostiek opslaan';

  @override
  String get settingsDiagnosticsFailed => 'Het diagnostiekbestand kon niet worden opgeslagen.';

  @override
  String get settingsDiagnosticsHint => 'Schrijft een bestand zonder tokens, telefoonnummers of namen.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Diagnostiek opgeslagen in $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Ging een gesprek mis, sla dit dan direct daarna op en stuur het bestand naar degene die jullie telefooncentrale beheert.';

  @override
  String get settingsForwarding => 'Doorschakelen';

  @override
  String get settingsForwardingTitle => 'Status en doorschakelen';

  @override
  String get settingsGallery => 'Componentengalerij';

  @override
  String get settingsInputLevel => 'Ingangsniveau';

  @override
  String get settingsLanguage => 'Taal';

  @override
  String get settingsLicences => 'Licenties';

  @override
  String get settingsLicencesNotices => 'Meldingen van derden';

  @override
  String get settingsLicencesPackages => 'Pakketten';

  @override
  String get settingsMoveDown => 'Omlaag verplaatsen';

  @override
  String get settingsMoveUp => 'Omhoog verplaatsen';

  @override
  String get settingsNoiseDefault => 'Ruisonderdrukking standaard aan';

  @override
  String get settingsNotifications => 'Meldingen';

  @override
  String get settingsNotifyCalls => 'Inkomende oproepen';

  @override
  String get settingsNotifyFax => 'Faxen';

  @override
  String get settingsNotifyHidePreview => 'Afzender en berichttekst verbergen';

  @override
  String get settingsNotifyHidePreviewHint => 'Toont alleen NeoPBX en Nieuw bericht, zonder snel antwoorden.';

  @override
  String get settingsNotifyMeetings => 'Vergaderingen';

  @override
  String get settingsNotifyMessages => 'Berichten';

  @override
  String get settingsNotifyMissed => 'Gemiste oproepen';

  @override
  String get settingsNotifyOngoing => 'Lopende gesprekken';

  @override
  String get settingsNotifyPermissionOff => 'Meldingen staan uit in de telefooninstellingen.';

  @override
  String get settingsNotifyVoicemail => 'Voicemail';

  @override
  String get settingsOpenPhoneSettings => 'Telefooninstellingen openen';

  @override
  String get settingsPermissionDefault => 'Nog niet gevraagd';

  @override
  String get settingsPermissionDenied => 'Geblokkeerd';

  @override
  String get settingsPermissionGranted => 'Toegestaan';

  @override
  String get settingsPhoneCallList => 'Oproepen tonen in de bellijst van de telefoon';

  @override
  String get settingsPhoneSystemActive => 'Toetsenblok belt vanaf hier';

  @override
  String get settingsPhoneSystemName => 'Naam op deze telefoon';

  @override
  String get settingsPhoneSystemRename => 'Hernoemen';

  @override
  String get settingsPhoneSystemRenameTitle => 'Telefooncentrale hernoemen';

  @override
  String get settingsPlayTone => 'Beltoon afspelen';

  @override
  String get settingsRemove => 'Van deze telefoon verwijderen';

  @override
  String get settingsRemoveEmergency => 'Er loopt een noodoproep. Hang eerst op.';

  @override
  String get settingsRemoveText =>
      'De app meldt zich af en vergeet deze telefooncentrale. Je kunt hem later weer toevoegen.';

  @override
  String settingsRemoveTitle(String name) {
    return '$name verwijderen?';
  }

  @override
  String get settingsRingTone => 'Beltoon';

  @override
  String get settingsRingToneSystem => 'Standaard van de telefoon';

  @override
  String get settingsRouteBluetooth => 'Bluetooth of headset';

  @override
  String get settingsRouteEarpiece => 'Telefoon';

  @override
  String get settingsRouteSpeaker => 'Luidspreker';

  @override
  String get settingsRunSetup => 'Instellen opnieuw uitvoeren';

  @override
  String get settingsSameAsPhone => 'Zoals de telefoon';

  @override
  String get settingsSecurity => 'Beveiliging';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: server $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: versie niet beschikbaar';
  }

  @override
  String get settingsSessionsAndDevices => 'Sessies en apparaten';

  @override
  String get settingsSessionsThisPhone => 'Deze telefoon';

  @override
  String get settingsSignInAgain => 'Opnieuw aanmelden';

  @override
  String get settingsSignOutAfterCall => 'Meldt af wanneer het gesprek eindigt.';

  @override
  String get settingsSignOutNotDeleted =>
      'Afgemeld. De opgeslagen aanmelding kon nog niet van dit apparaat worden verwijderd. NeoPBX probeert het opnieuw.';

  @override
  String get settingsSignOutPhone => 'Uitloggen op deze telefoon';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Je ontvangt geen oproepen meer van $name op deze telefoon totdat je weer inlogt.';
  }

  @override
  String get settingsSmartPaste => 'Slim plakken';

  @override
  String get settingsSmartPasteHint =>
      'Aanbieden om te bellen of te plakken als er een telefoonnummer op het klembord staat.';

  @override
  String get settingsStaySignedIn => 'Aangemeld blijven';

  @override
  String get settingsStopTest => 'Stoppen';

  @override
  String get settingsTestMic => 'De microfoon testen';

  @override
  String get settingsTestSpeaker => 'Testtoon afspelen';

  @override
  String get settingsTitle => 'Instellingen';

  @override
  String get settingsToneBright => 'Helder';

  @override
  String get settingsToneChord => 'Akkoord';

  @override
  String get settingsToneClassic => 'Klassiek';

  @override
  String get settingsToneSoft => 'Zacht';

  @override
  String settingsVersion(String version) {
    return 'Versie $version';
  }

  @override
  String get settingsVibration => 'Trillen';

  @override
  String get setupAudioText => 'Zeg iets. De balk beweegt wanneer de microfoon je hoort.';

  @override
  String get setupAudioTitle => 'Test je audio';

  @override
  String get setupMicAllow => 'Microfoon toestaan';

  @override
  String get setupMicAllowed => 'Microfoon is toegestaan.';

  @override
  String get setupMicText =>
      'NeoPBX heeft de microfoon nodig om te bellen en gebeld te worden. Geluid wordt alleen tijdens een gesprek verzonden.';

  @override
  String get setupNotificationsAllowed => 'Meldingen zijn toegestaan.';

  @override
  String get setupNotificationsText => 'NeoPBX gebruikt meldingen voor inkomende oproepen, berichten en voicemail.';

  @override
  String get setupPlayTestSound => 'Testgeluid afspelen';

  @override
  String get setupSkip => 'Overslaan';

  @override
  String get setupStart => 'Starten';

  @override
  String setupStep(String current, String total) {
    return 'Stap $current van $total';
  }

  @override
  String get setupSystemText =>
      'Oproepen vanaf het toetsenblok gaan via deze telefooncentrale. Je kunt er later nog een toevoegen in Instellingen.';

  @override
  String get setupSystemTitle => 'Kies je telefooncentrale';

  @override
  String get signIn => 'Inloggen';

  @override
  String get signInAddressNotAllowed => 'Deze telefooncentrale is niet bereikbaar vanaf je adres.';

  @override
  String get signInCode => 'Code';

  @override
  String get signInCodeText =>
      'Open je authenticator-app en voer de zes cijfers in die hij voor deze telefooncentrale toont.';

  @override
  String get signInCodeTitle => 'Voer de code in';

  @override
  String get signInEnrolAccountNote =>
      'Controleer of je deze telefooncentrale vertrouwt voordat je doorgaat. Deze telefoon wordt aangemeld bij het account dat de code maakte.';

  @override
  String get signInEnrolCameraDenied =>
      'Geef toegang tot de camera in de telefooninstellingen om een QR-code te scannen, of importeer een installatiebestand.';

  @override
  String get signInEnrolCameraUnavailable =>
      'Er is geen camera beschikbaar op dit apparaat. Importeer in plaats daarvan een installatiebestand.';

  @override
  String get signInEnrolConfirm => 'Aanmelden bij deze telefooncentrale';

  @override
  String get signInEnrolExpired =>
      'Deze instelcode is verlopen of al gebruikt. Maak een nieuwe in de webconsole en probeer het opnieuw.';

  @override
  String get signInEnrolInvalid => 'Die instelcode of dat bestand is niet geldig.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Op deze telefoon staat al $account voor deze telefooncentrale. Doorgaan vervangt die aanmelding.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Telefooncentrale: $host';
  }

  @override
  String get signInEnrolTitle => 'Instellen bevestigen';

  @override
  String get signInErrorUnknown => 'Er ging iets mis. Probeer het opnieuw.';

  @override
  String get signInImportFile => 'Installatiebestand importeren';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Account: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Deze code werkt niet. Vraag de persoon die hem gaf om een nieuwe.';

  @override
  String get signInInviteNeedsBrowser =>
      'Deze telefooncentrale vraagt een tweede factor die deze app niet kan instellen. Open de link in een browser om je wachtwoord te kiezen en meld je daarna hier aan.';

  @override
  String get signInInviteNote =>
      'Ga alleen verder als dit jij bent en je deze telefooncentrale vertrouwt. Daarna kies je hoe je je aanmeldt.';

  @override
  String get signInInviteTitle => 'Je uitnodiging';

  @override
  String get signInMustEnrol =>
      'Je telefooncentrale vraagt eerst om een tweede factor. Stel die in de webconsole in en meld je dan hier aan.';

  @override
  String get signInNoKeyring =>
      'Deze computer heeft geen sleutelbos om je aanmelding veilig te bewaren. Stel GNOME Keyring of KWallet in en probeer het opnieuw.';

  @override
  String get signInNoMethods => 'Deze telefooncentrale biedt geen manier om met deze app aan te melden.';

  @override
  String get signInOtherAddress => 'Ander adres gebruiken';

  @override
  String get signInPasskey => 'Aanmelden met een passkey';

  @override
  String get signInPasskeyFailed => 'Aanmelden met de passkey is niet gelukt.';

  @override
  String get signInPasskeyNone => 'Er is geen toegangssleutel voor deze telefooncentrale gevonden op deze telefoon.';

  @override
  String signInPresetServer(String host) {
    return 'Je beheerder heeft deze server ingesteld: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Aanmelden met $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'De aanmelding via $name is niet afgerond.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Deze telefooncentrale kan de app nog niet aanmelden via $name. Meld je aan met je wachtwoord of vraag het je beheerder.';
  }

  @override
  String get signInRecoverySaved => 'Ik heb ze bewaard';

  @override
  String get signInRecoveryText =>
      'Elke code meldt je één keer aan als je deze telefoon kwijtraakt. Bewaar ze op een veilige plek. Je ziet ze alleen nu.';

  @override
  String get signInRecoveryTitle => 'Bewaar je herstelcodes';

  @override
  String get signInScanQr => 'QR-code scannen';

  @override
  String get signInSessionAfterCall => 'Je sessie is beëindigd. Meld je na dit gesprek opnieuw aan.';

  @override
  String get signInSessionEnded => 'Je sessie is op de server beëindigd, dus je moet je opnieuw aanmelden.';

  @override
  String get signInSessionMigrated => 'De app heeft het aanmelden vernieuwd, dus je moet je opnieuw aanmelden.';

  @override
  String get signInSessionNotSaved =>
      'De nieuwe aanmelding kon niet op dit apparaat worden opgeslagen. Ontgrendel het apparaat of zijn sleutelhanger, controleer de opslag en meld je daarna opnieuw aan.';

  @override
  String get signInSessionReused =>
      'Er is een oudere kopie van deze aanmelding gebruikt, daarom is ze voor de veiligheid beëindigd. Meld je opnieuw aan en kijk bij Sessies naar apparaten die je niet kent.';

  @override
  String get signInSessionUnknown => 'Deze telefooncentrale kent deze aanmelding niet meer. Meld je opnieuw aan.';

  @override
  String get signInSetupNewPassword => 'Nieuw wachtwoord';

  @override
  String get signInSetupPasskey => 'Een passkey op deze telefoon gebruiken';

  @override
  String get signInSetupPasswordMismatch => 'De twee wachtwoorden verschillen.';

  @override
  String get signInSetupRepeatPassword => 'Herhaal het wachtwoord';

  @override
  String get signInSetupSavePassword => 'Wachtwoord opslaan';

  @override
  String get signInSetupText =>
      'Hiermee meld je je vanaf nu aan. Niemand anders komt het te weten, ook je beheerder niet.';

  @override
  String get signInSetupTitle => 'Kies hoe je je aanmeldt';

  @override
  String signInTitle(String name) {
    return 'Aanmelden bij $name';
  }

  @override
  String get signInUseAppCode => 'Code uit de app gebruiken';

  @override
  String get signInUseRecovery => 'Herstelcode gebruiken';

  @override
  String get signOut => 'Afmelden';

  @override
  String get speaker => 'Luidspreker';

  @override
  String get speechMakeTranscript => 'Transcriberen';

  @override
  String get speechMakeTranscriptAgain => 'Opnieuw transcriberen';

  @override
  String get speechSummaryPending => 'De samenvatting wordt geschreven.';

  @override
  String get speechSummaryTitle => 'Samenvatting';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Geen transcriptie: $reason';
  }

  @override
  String get speechTranscriptPending => 'De transcriptie wordt gemaakt.';

  @override
  String get speechTranscriptSilent => 'Er werd niets in gezegd.';

  @override
  String get speechTranscriptTitle => 'Transcriptie';

  @override
  String get statusActive => 'Actief';

  @override
  String get statusAvailable => 'Beschikbaar';

  @override
  String get statusAvailableDetail => 'Gesprekken gaan over op al je apparaten';

  @override
  String get statusAway => 'Afwezig';

  @override
  String get statusAwayDetail => 'Gesprekken gaan nog over, het team ziet dat je afwezig bent';

  @override
  String statusChange(String status) {
    return 'Je status: $status. Status wijzigen';
  }

  @override
  String get statusClear => 'Status wissen';

  @override
  String get statusCustomTime => 'Tijd kiezen';

  @override
  String get statusDnd => 'Niet storen';

  @override
  String get statusDndDetail => 'Gesprekken gaan naar voicemail';

  @override
  String get statusDuration1h => '1 uur';

  @override
  String get statusDuration2h => '2 uur';

  @override
  String get statusDuration30m => '30 minuten';

  @override
  String get statusDuration4h => '4 uur';

  @override
  String get statusDuration8h => '8 uur';

  @override
  String get statusNoRingDetail => 'Oproepen gaan niet over op je apparaten';

  @override
  String get statusRevertTo => 'Daarna terug naar';

  @override
  String get statusSave => 'Opslaan';

  @override
  String get statusTitle => 'Je status';

  @override
  String statusUntilShort(String time) {
    return 'tot $time';
  }

  @override
  String get stayChannel => 'Verbinding';

  @override
  String get stayConnecting => 'Verbinden';

  @override
  String stayMissed(String time) {
    return 'NeoPBX was gestopt. Oproepen gingen niet over sinds $time.';
  }

  @override
  String get stayOffline => 'Oproepen gaan nu niet over';

  @override
  String get stayOpenAgain => 'Open NeoPBX om weer te verbinden.';

  @override
  String get stayReady => 'Klaar voor oproepen';

  @override
  String get staySetting => 'Verbonden blijven voor oproepen';

  @override
  String get staySettingText =>
      'Deze app heeft geen pushdienst en blijft daarom verbonden, zodat hij ook overgaat als hij dicht is. Dat kost batterij.';

  @override
  String staySystemsAway(String names) {
    return 'Niet verbonden met $names';
  }

  @override
  String get stepUpCode => 'Code uit je app';

  @override
  String get stepUpCodeHint => 'Of een van je herstelcodes.';

  @override
  String get stepUpCodeRequired => 'Voer de code in.';

  @override
  String get stepUpConfirm => 'Bevestigen';

  @override
  String get stepUpFailed => 'Het wachtwoord of de code is onjuist.';

  @override
  String get stepUpMessage => 'Deze wijziging vraagt opnieuw om je wachtwoord.';

  @override
  String get stepUpPasskey => 'Passkey gebruiken';

  @override
  String get stepUpPasskeyFailed =>
      'Dat is niet gelukt. Een beveiligingssleutel zonder pincode heeft ook je wachtwoord nodig.';

  @override
  String get stepUpPassword => 'Je wachtwoord';

  @override
  String get stepUpPasswordRequired => 'Voer je wachtwoord in.';

  @override
  String stepUpProvider(String name) {
    return 'Bevestig bij $name dat jij het bent. Dit opent in je browser, daarna kom je terug in de app.';
  }

  @override
  String get stepUpProviderContinue => 'Doorgaan';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Geen browser op dit apparaat kon $name openen. Installeer of activeer een browser en probeer het opnieuw.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name heeft bevestigd dat jij het bent, maar niet gezegd wanneer je je hebt aangemeld, dus NeoPBX kan het niet accepteren. Een beheerder moet $name de aanmeldtijd laten meesturen.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name vroeg je niet om opnieuw aan te melden en kon dus niet bevestigen dat jij het bent. Meld je af bij $name, meld je daar opnieuw aan en probeer het nog een keer.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Je hebt je bij $name aangemeld als iemand anders. Meld je daar aan met je eigen account en probeer het opnieuw.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name heeft niet bevestigd dat jij het bent. De aanmelding daar is geannuleerd of geweigerd.';
  }

  @override
  String get stepUpProviderSignedOut =>
      'Je bent intussen afgemeld. Meld je opnieuw aan en voer de wijziging nog een keer uit.';

  @override
  String get stepUpProviderTooLate => 'De bevestiging duurde te lang. Probeer het opnieuw.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name is nu niet bereikbaar. Probeer het zo opnieuw.';
  }

  @override
  String get stepUpTitle => 'Bevestig dat jij het bent';

  @override
  String get stop => 'Stoppen';

  @override
  String get systemsAdd => 'Telefooncentrale toevoegen';

  @override
  String systemsDetail(String name, String number) {
    return '$name, toestel $number';
  }

  @override
  String get systemsHeading => 'Telefooncentrales';

  @override
  String get systemsSignedOut => 'Afgemeld';

  @override
  String get systemsTitle => 'Telefooncentrale';

  @override
  String get tabsChat => 'Chat';

  @override
  String get tabsContacts => 'Contacten';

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
    return 'Recent, $count gemist';
  }

  @override
  String get tabsTeam => 'Team';

  @override
  String get tabsVoicemail => 'Voicemail';

  @override
  String get teamAllDepartments => 'Alle afdelingen';

  @override
  String get teamChatAction => 'Chat';

  @override
  String get teamDepartment => 'Afdeling';

  @override
  String get teamEmptyText => 'Je collega’s en hun status verschijnen hier.';

  @override
  String get teamEmptyTitle => 'Geen collega’s om te tonen';

  @override
  String get teamEveryone => 'Iedereen';

  @override
  String teamExtensionLine(String number) {
    return 'Toestel $number';
  }

  @override
  String get teamFavourite => 'Favoriet';

  @override
  String get teamFavouriteFailed => 'De favoriet kon niet worden opgeslagen. Probeer het opnieuw.';

  @override
  String get teamFavourites => 'Favorieten';

  @override
  String get teamFavouritesOnly => 'Alleen favorieten tonen';

  @override
  String get teamLoadFailed => 'De collega\'s konden niet worden geladen.';

  @override
  String get teamNobodyMatches => 'Niemand in het team komt overeen.';

  @override
  String get teamNumbers => 'Nummers';

  @override
  String get teamPresenceOffline => 'Offline';

  @override
  String get teamPresenceOnCall => 'In gesprek';

  @override
  String get teamPresenceOnHold => 'In de wacht';

  @override
  String get teamPresenceRinging => 'Gaat over';

  @override
  String get teamQueueBreak => 'Op pauze';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, niemand in de wacht';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count in de wacht';
  }

  @override
  String get teamSearch => 'Team doorzoeken';

  @override
  String get teamStatusCustom1 => 'Lunch';

  @override
  String get teamStatusCustom2 => 'Zakenreis';

  @override
  String get teamStatusNote => 'Status';

  @override
  String get themeDark => 'Donker';

  @override
  String get themeLight => 'Licht';

  @override
  String get today => 'Vandaag';

  @override
  String get undo => 'Ongedaan maken';

  @override
  String get updateAllow => 'Android vraagt één keer of NeoPBX zijn eigen updates mag installeren.';

  @override
  String get updateAllowButton => 'Toestaan';

  @override
  String get updateBlocked => 'Deze telefoon staat de update niet toe. Vraag het je beheerder.';

  @override
  String get updateBusy => 'Niet tijdens een oproep of terwijl een fax onderweg is. Probeer het daarna opnieuw.';

  @override
  String get updateByAdmin => 'Je beheerder werkt deze app bij.';

  @override
  String updateDeveloper(String version) {
    return 'Android nam versie $version niet aan: Google kent de ontwikkelaar nog niet. In de ontwikkelaarsopties van de telefoon kun je zulke apps toestaan.';
  }

  @override
  String get updateInstall => 'Bijwerken';

  @override
  String get updateInstallText =>
      'NeoPBX sluit even. Oproepen gaan direct daarna weer over, ook voordat je de app opent.';

  @override
  String get updateLook => 'Naar updates zoeken';

  @override
  String get updateLooking => 'Zoeken naar updates…';

  @override
  String get updateNetwork =>
      'Android kon de update niet controleren. Verbind de telefoon met internet en probeer het opnieuw.';

  @override
  String get updateNoPackage => 'De nieuwe versie heeft geen pakket voor dit apparaat.';

  @override
  String get updateNoSpace => 'Er is niet genoeg ruimte op deze telefoon voor de update.';

  @override
  String get updateOtherApp => 'De app die NeoPBX heeft geïnstalleerd, werkt het ook bij.';

  @override
  String get updateOwnBuild => 'Deze kopie is niet door NeoPBX gemaakt en krijgt er dus geen updates van.';

  @override
  String updateReady(String version) {
    return 'Versie $version staat klaar.';
  }

  @override
  String get updateTitle => 'Updates';

  @override
  String get updateUpToDate => 'NeoPBX is bijgewerkt.';

  @override
  String updateWaitsWifi(String version) {
    return 'Versie $version is uit. Die wordt gedownload zodra de telefoon wifi heeft.';
  }

  @override
  String get updateWifiOnly => 'Alleen via wifi downloaden';

  @override
  String get username => 'Gebruikersnaam';

  @override
  String get voicemailAccessDenied => 'Je hebt geen rechten om deze voicemailbox te bekijken of te wijzigen.';

  @override
  String get voicemailActionFailed => 'Dat is niet gelukt. Probeer het opnieuw.';

  @override
  String get voicemailActiveGreeting => 'Actieve begroeting';

  @override
  String get voicemailAudioFailed => 'De opname kon niet worden afgespeeld. Probeer het opnieuw.';

  @override
  String get voicemailAudioOutput => 'Audio-uitvoer';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Audio-uitvoer: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Uit: bellers kunnen geen bericht achterlaten';

  @override
  String get voicemailBoxPicker => 'Voicemailbox';

  @override
  String get voicemailCallBack => 'Terugbellen';

  @override
  String get voicemailChatUnavailable => 'De chat met deze collega kon niet worden geopend.';

  @override
  String get voicemailColCaller => 'Beller';

  @override
  String get voicemailColLength => 'Duur';

  @override
  String get voicemailColReceived => 'Ontvangen';

  @override
  String get voicemailDelete => 'Bericht verwijderen';

  @override
  String get voicemailDeletedDone => 'Het bericht is verwijderd.';

  @override
  String get voicemailDeliveryAttach => 'Een mail met de opname';

  @override
  String get voicemailDeliveryAttachDelete => 'Een mail met de opname, daarna verwijderen';

  @override
  String get voicemailDeliveryNone => 'Geen mail';

  @override
  String get voicemailDeliveryNotify => 'Een mail met een link';

  @override
  String get voicemailEarpiece => 'Oorspeaker';

  @override
  String get voicemailEmptyFiltered => 'Geen bericht past bij het filter.';

  @override
  String get voicemailEmptyText => 'Berichten voor jou en de voicemailboxen die je mag beluisteren, verschijnen hier.';

  @override
  String get voicemailEmptyTitle => 'Geen berichten';

  @override
  String get voicemailFilterAll => 'Alle';

  @override
  String get voicemailFilterHeard => 'Beluisterd';

  @override
  String get voicemailFilterNew => 'Nieuw';

  @override
  String get voicemailForward => 'Doorsturen';

  @override
  String get voicemailForwardHint => 'De voicemailbox krijgt een kopie; deze houdt het bericht.';

  @override
  String get voicemailForwardPick => 'Kies een voicemailbox';

  @override
  String get voicemailForwardTitle => 'Het bericht doorsturen';

  @override
  String voicemailForwardedDone(String box) {
    return 'Er is een kopie naar $box gegaan.';
  }

  @override
  String get voicemailGreetingBusy => 'In gesprek';

  @override
  String get voicemailGreetingBusyHint => 'Speelt terwijl je in een ander gesprek bent.';

  @override
  String get voicemailGreetingByPhone => 'Via de telefoon opgenomen';

  @override
  String get voicemailGreetingDefault => 'Standaardmelding';

  @override
  String get voicemailGreetingDelete => 'Begroeting verwijderen';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'De begroeting $greeting verwijderen? De standaardmelding speelt weer.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Deze begroeting verwijderen?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'De begroeting $greeting is verwijderd.';
  }

  @override
  String get voicemailGreetingName => 'Je naam';

  @override
  String get voicemailGreetingNameHint => 'Wordt in de standaardmelding gezegd in plaats van het nummer.';

  @override
  String get voicemailGreetingRecordedState => 'Opgenomen';

  @override
  String get voicemailGreetingTemporary => 'Tijdelijk';

  @override
  String get voicemailGreetingTemporaryHint =>
      'Speelt in plaats van de andere zolang hij aan staat, bijvoorbeeld tijdens vakantie.';

  @override
  String get voicemailGreetingUnavailable => 'Niet bereikbaar';

  @override
  String get voicemailGreetingUnavailableHint => 'Speelt als niemand opneemt of geen telefoon online is.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'De begroeting $greeting is opgeslagen.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Geüpload';

  @override
  String get voicemailGreetingsFailed => 'De begroetingen konden niet worden geladen.';

  @override
  String get voicemailGroupAdmin => 'Voicemailbox';

  @override
  String get voicemailGroupMenu => 'Inbelmenu';

  @override
  String get voicemailGroupMenuDesc =>
      'Kies *97 op een telefoon, of bel van buiten in en voer de voicemailbox en de pincode in.';

  @override
  String get voicemailGroupTemporary => 'Tijdelijke begroeting';

  @override
  String get voicemailHeadphones => 'Koptelefoon';

  @override
  String get voicemailLanguageDe => 'Duits';

  @override
  String get voicemailLanguageDefault => 'Zoals de afdeling';

  @override
  String get voicemailLanguageEn => 'Engels';

  @override
  String get voicemailListFailed => 'De berichten konden niet worden geladen.';

  @override
  String get voicemailListen => 'Beluisteren';

  @override
  String get voicemailLoadFailed => 'Je voicemailboxen konden niet worden geladen.';

  @override
  String get voicemailLoadMore => 'Meer tonen';

  @override
  String get voicemailLockedUntil => 'Geblokkeerd na verkeerde pincodes tot';

  @override
  String get voicemailMailAddressInvalid => 'Vul een geldig e-mailadres in of laat het veld leeg.';

  @override
  String get voicemailMarkHeard => 'Markeren als beluisterd';

  @override
  String get voicemailMarkNew => 'Markeren als nieuw';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX heeft de microfoon nodig om een begroeting op te nemen. Zet Microfoon aan voor NeoPBX in de telefooninstellingen en probeer het opnieuw.';

  @override
  String voicemailNewCount(String count) {
    return '$count nieuw';
  }

  @override
  String get voicemailNoBox => 'Je account heeft geen toestel en dus geen voicemailbox.';

  @override
  String get voicemailNoForwardTargets => 'Er is geen andere voicemailbox beschikbaar om naar door te sturen.';

  @override
  String get voicemailPause => 'Pauzeren';

  @override
  String get voicemailPinAgain => 'Dezelfde pincode nog een keer';

  @override
  String get voicemailPinChange => 'Pincode wijzigen…';

  @override
  String get voicemailPinChoose => 'Een pincode kiezen…';

  @override
  String get voicemailPinInvalid => 'Vul 4 tot 12 cijfers in.';

  @override
  String get voicemailPinMismatch => 'De twee pincodes zijn niet gelijk.';

  @override
  String get voicemailPinNew => 'Nieuwe pincode';

  @override
  String get voicemailPinRules =>
      'Alleen cijfers, minstens vier. Herhaalde cijfers, reeksen als 1234 en het nummer van het toestel worden geweigerd.';

  @override
  String get voicemailPinSave => 'Pincode opslaan';

  @override
  String get voicemailPinSaved => 'De pincode is opgeslagen.';

  @override
  String get voicemailPinSetHelp => 'De voicemailbox heeft een pincode.';

  @override
  String get voicemailPinUnsetHelp => 'Zonder pincode opent de voicemailbox alleen vanaf de eigen telefoons.';

  @override
  String get voicemailPlay => 'Afspelen';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Afspeelsnelheid: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Opnieuw opnemen';

  @override
  String voicemailRecordGreeting(String greeting) {
    return '$greeting opnemen';
  }

  @override
  String get voicemailRecording => 'Bezig met opnemen';

  @override
  String get voicemailScrubPosition => 'Positie in bericht';

  @override
  String get voicemailSelectMessage => 'Kies een bericht om te luisteren en het transcript te lezen.';

  @override
  String get voicemailSetDelivery => 'Mail over nieuwe berichten';

  @override
  String get voicemailSetDeliveryHelp => 'Gaat naar het adres hieronder, anders naar het adres van het account.';

  @override
  String get voicemailSetEnabled => 'Bellers kunnen berichten achterlaten';

  @override
  String get voicemailSetEnabledHelp => 'Uit: niemand bereikt de voicemailbox en het berichtlampje blijft uit.';

  @override
  String get voicemailSetLanguage => 'Taal van de meldingen';

  @override
  String get voicemailSetLanguageHelp => 'Wat bellers en het inbelmenu horen.';

  @override
  String get voicemailSetLocked => 'Blokkering';

  @override
  String get voicemailSetMailAddress => 'Mailadres';

  @override
  String get voicemailSetMailAddressHelp => 'Leeg: het adres van je account.';

  @override
  String get voicemailSetPin => 'Pincode';

  @override
  String get voicemailSetPlayCallerId => 'Zeggen wie er belde voor een bericht';

  @override
  String get voicemailSetPlayReceivedAt => 'Zeggen wanneer een bericht binnenkwam';

  @override
  String get voicemailSetSkipPin => 'Geen pincode vanaf mijn eigen telefoons';

  @override
  String get voicemailSetSkipPinHelp => '*97 op een van je apparaten opent de voicemailbox meteen.';

  @override
  String get voicemailSetTakeUnanswered => 'Onbeantwoorde gesprekken aannemen';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Als geen doorschakelregel een gesprek aanneemt dat niet wordt opgenomen, in gesprek is of geen telefoon vindt, eindigt het hier.';

  @override
  String get voicemailSetTemporary => 'De tijdelijke begroeting afspelen';

  @override
  String get voicemailSetTemporaryHelp => 'Bellers horen hem in plaats van de andere begroetingen.';

  @override
  String get voicemailSetTemporaryMissing => 'Neem eerst een tijdelijke begroeting op of upload er een.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'De instellingen van de voicemailbox zijn intussen gewijzigd. Nu zie je wat geldt; voer je wijziging opnieuw uit.';

  @override
  String get voicemailSettingsSaved => 'Instellingen van de voicemailbox opgeslagen.';

  @override
  String get voicemailStateHeard => 'Beluisterd';

  @override
  String get voicemailStateNew => 'Nieuw';

  @override
  String get voicemailTabGreetings => 'Begroetingen';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Voicemail, $count nieuw';
  }

  @override
  String get voicemailTabSettings => 'Instellingen';

  @override
  String get voicemailUnknownCaller => 'Onbekende beller';

  @override
  String get voicemailUnlock => 'Blokkering beëindigen';

  @override
  String get voicemailUnlocked => 'De blokkering is beëindigd.';

  @override
  String get yesterday => 'Gisteren';
}
