// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for German (`de`).
class AppLocalizationsDe extends AppLocalizations {
  AppLocalizationsDe([String locale = 'de']) : super(locale);

  @override
  String get addAddress => 'Adresse';

  @override
  String get addChecking => 'Adresse wird geprüft';

  @override
  String get addErrorAppTooOld =>
      'Diese App ist zu alt für die Telefonanlage. Aktualisiere die App und versuche es erneut.';

  @override
  String get addErrorCertificate =>
      'Das Zertifikat dieser Adresse ist nicht gültig, deshalb verbindet sich die App nicht.';

  @override
  String get addErrorEmpty => 'Gib zuerst die Adresse ein.';

  @override
  String get addErrorHttp => 'Die App verbindet sich nur über https.';

  @override
  String get addErrorInvalid => 'Das ist keine Adresse. Gib sie so ein: pbx.example.com.';

  @override
  String get addErrorNetwork => 'Die Adresse ist nicht erreichbar. Prüfe sie und die Verbindung.';

  @override
  String get addErrorNotNeopbx => 'Unter dieser Adresse antwortet keine NeoPBX.';

  @override
  String get addErrorServerTooOld =>
      'Diese Telefonanlage ist zu alt für die App. Bitte deinen Administrator, sie zu aktualisieren.';

  @override
  String get addText => 'Gib die Adresse deiner Telefonanlage ein. Dein Administrator kann sie dir sagen.';

  @override
  String get answer => 'Annehmen';

  @override
  String get askFirst => 'Erst nachfragen';

  @override
  String get audio => 'Audio';

  @override
  String get backToCall => 'Zurück zum Anruf';

  @override
  String get barSettings => 'Einstellungen';

  @override
  String barSystem(String name) {
    return 'Telefonanlage: $name. Wechseln';
  }

  @override
  String get call => 'Anrufen';

  @override
  String get callActionNotSent => 'Das hat nicht geklappt. Der Server ist nicht erreichbar.';

  @override
  String callAddBusy(String name) {
    return '$name ist besetzt';
  }

  @override
  String callAddDeclined(String name) {
    return '$name hat abgelehnt';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name hat nicht abgenommen';
  }

  @override
  String get callAddNow => 'Zum Anruf hinzufügen';

  @override
  String get callAddPerson => 'Person hinzufügen';

  @override
  String callAddRinging(String name) {
    return 'Klingelt bei $name…';
  }

  @override
  String get callAddTitle => 'Eine Person zum Anruf hinzufügen';

  @override
  String callAddUnavailable(String name) {
    return '$name war nicht erreichbar';
  }

  @override
  String callAnd(String first, String second) {
    return '$first und $second';
  }

  @override
  String get callControls => 'Anrufsteuerung';

  @override
  String callDoorCamera(String name) {
    return 'Kamera von $name';
  }

  @override
  String get callDoorNotOpened => 'Die Tür konnte nicht geöffnet werden. Versuch es noch einmal.';

  @override
  String get callDoorOpen => 'Tür öffnen';

  @override
  String get callDoorOpened => 'Tür geöffnet';

  @override
  String callElsewhereOnDevice(String device) {
    return 'Im Gespräch auf deinem $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'Der Anruf konnte nicht übernommen werden. Er bleibt auf $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Hier übernehmen';

  @override
  String get callElsewhereTaking => 'Anruf wird übernommen…';

  @override
  String get callEmergencyMayNotBeOut =>
      'Der Notruf ist vielleicht nicht abgesetzt worden. Nutze ein anderes Telefon, wenn du kannst. Es wird weiter versucht.';

  @override
  String get callEmergencyNotPlaced => 'Der Notruf wurde nicht abgesetzt. Nutze ein anderes Telefon.';

  @override
  String get callEmergencyOpen => 'Telefon-App öffnen';

  @override
  String get callEmergencyText => 'Notrufe gehen immer über die Telefon-App deines Geräts, nie über NeoPBX.';

  @override
  String get callEmergencyThroughPbx => 'Dieses Gerät hat keine eigene Telefon-App, daher geht der Notruf über NeoPBX.';

  @override
  String get callEmergencyTitle => 'Notruf';

  @override
  String get callEmergencyUsePhone => 'Der Notruf ist noch nicht abgesetzt. Nutze ein anderes Telefon, wenn du kannst.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Warten auf die Verbindung, noch $seconds s';
  }

  @override
  String get callEndAnsweredElsewhere => 'Auf einem anderen Gerät angenommen.';

  @override
  String get callEndBusy => 'Die Leitung war besetzt.';

  @override
  String get callEndDeclined => 'Der Anruf wurde abgelehnt.';

  @override
  String get callEndFailed => 'Der Anruf ist fehlgeschlagen.';

  @override
  String get callEndLocal => 'Du hast den Anruf beendet.';

  @override
  String get callEndMicrophone => 'Für den Anruf wird ein Mikrofon gebraucht.';

  @override
  String get callEndMoved => 'Auf ein anderes Gerät gewechselt';

  @override
  String get callEndNetwork => 'Die Verbindung ist abgebrochen.';

  @override
  String get callEndNoAnswer => 'Niemand hat abgenommen.';

  @override
  String get callEndNotFound => 'Diese Nummer gibt es nicht.';

  @override
  String get callEndRemote => 'Die Gegenseite hat aufgelegt.';

  @override
  String get callEndTransferred => 'Der Anruf wurde weitergeleitet.';

  @override
  String get callEndUnavailable => 'Niemand war erreichbar.';

  @override
  String get callErrorDeviceLimit =>
      'Du nutzt schon so viele Geräte, wie du darfst. Entferne eines unter „Deine Geräte“ in den Einstellungen.';

  @override
  String get callErrorNetwork => 'Der Server ist nicht erreichbar.';

  @override
  String get callErrorNoExtension => 'Dein Konto hat noch keine Nebenstelle. Bitte einen Administrator um eine.';

  @override
  String get callErrorRegistrationRefused => 'Die Telefonanlage hat die Anmeldung abgelehnt.';

  @override
  String get callErrorSignedOut => 'Du wurdest abgemeldet. Melde dich wieder an, um Anrufe anzunehmen.';

  @override
  String callFaxIn(String box) {
    return 'Eingehendes Fax, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Ausgehendes Fax, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Seite $page';
  }

  @override
  String get callFaxTaken => 'Das Fax geht in dein Faxpostfach.';

  @override
  String get callFindColleague => 'Kollegen suchen';

  @override
  String get callHandOver => 'Übergeben';

  @override
  String callHandOverTo(String name, String target) {
    return '$name an $target übergeben';
  }

  @override
  String get callHangUp => 'Auflegen';

  @override
  String get callHangupDropped =>
      'Hier aufgelegt, aber das Auflegen ist nicht beim Server angekommen: Die andere Seite ist vielleicht noch verbunden.';

  @override
  String get callHangupNotSent =>
      'Hier aufgelegt, aber die andere Seite ist vielleicht noch verbunden. Das Auflegen geht raus, sobald der Server wieder da ist.';

  @override
  String get callHangupSent => 'Das Auflegen ist beim Server angekommen.';

  @override
  String get callHereNow => 'Dieser Anruf ist jetzt hier';

  @override
  String get callHoldAnswer => 'Halten und annehmen';

  @override
  String callIncomingFrom(String name) {
    return 'Eingehender Anruf von $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Eingehend auf $line';
  }

  @override
  String get callJoin => 'Zusammenlegen';

  @override
  String get callKeyOffOnHold => 'Geht, sobald du den Anruf fortsetzt';

  @override
  String get callKeyOffReconnecting => 'Geht wieder, sobald der Anruf zurück ist';

  @override
  String get callKeyOffTwoCalls => 'Geht mit einem Anruf: verbinde oder beende zuerst den anderen';

  @override
  String get callKeyOffUntilAnswered => 'Geht, sobald der Anruf angenommen ist';

  @override
  String get callKeyUnconfirmed => 'Deine Tasteneingabe ist vielleicht nicht angekommen.';

  @override
  String callMicChanged(String name) {
    return 'Mikrofon gewechselt zu $name';
  }

  @override
  String get callMicChangedUnnamed => 'Mikrofon gewechselt zum Standard des Computers';

  @override
  String get callMicMissing => 'Dein Mikrofon ist aus: Die Gegenseite hört dich nicht.';

  @override
  String get callMicOpen => 'Einstellungen des Telefons öffnen';

  @override
  String get callMicText =>
      'NeoPBX braucht das Mikrofon, um Anrufe zu führen und anzunehmen. Schalte in den Einstellungen des Telefons Mikrofon für NeoPBX ein und komm dann zurück.';

  @override
  String get callMicTitle => 'Mikrofon erlauben';

  @override
  String get callMicTurnOn => 'Mikrofon einschalten';

  @override
  String get callMove => 'Anruf verschieben';

  @override
  String get callMoveBack => 'Zurück auf dieses Telefon';

  @override
  String get callMoveCall => 'Anruf verschieben';

  @override
  String callMoveDone(String device) {
    return 'Der Anruf ist jetzt auf $device.';
  }

  @override
  String get callMoveFailed => 'Der Anruf konnte nicht wechseln. Er bleibt hier.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device ist besetzt. Der Anruf bleibt hier.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device hat abgelehnt. Der Anruf bleibt hier.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device hat nicht abgenommen. Der Anruf bleibt hier.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Auf $device wurde nicht 1 gedrückt. Der Anruf bleibt hier.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device ist nicht erreichbar. Der Anruf bleibt hier.';
  }

  @override
  String get callMoveMobile => 'Mein Handy';

  @override
  String get callMoveNone => 'Keines deiner anderen Geräte ist verbunden.';

  @override
  String callMoveRinging(String device) {
    return 'Klingelt auf $device…';
  }

  @override
  String get callNoise => 'Rauschunterdrückung';

  @override
  String callNowOn(String device) {
    return 'Jetzt auf $device';
  }

  @override
  String callOnHold(String time) {
    return 'Gehalten $time';
  }

  @override
  String get callPermAllow => 'Erlauben';

  @override
  String get callPermBluetoothReason => 'NeoPBX braucht Bluetooth, um Anrufe auf dein Headset zu leiten.';

  @override
  String get callPermMicReason => 'NeoPBX braucht das Mikrofon, damit dich dein Gesprächspartner hört.';

  @override
  String get callPermNotificationsReason =>
      'NeoPBX braucht Mitteilungen, um eingehende Anrufe bei gesperrtem Bildschirm anzuzeigen.';

  @override
  String get callQualityFair => 'Mittlere Verbindung';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Schlechte Verbindung';

  @override
  String get callQualityReasonJitter => 'schwankende Verzögerung (Jitter)';

  @override
  String get callQualityReasonLatency => 'lange Verzögerung';

  @override
  String get callQualityReasonNoAudio => 'es kommt kein Ton an';

  @override
  String get callQualityReasonPacketLoss => 'hoher Paketverlust';

  @override
  String callReconnecting(String seconds) {
    return 'Neu verbinden, $seconds s';
  }

  @override
  String get callReply => 'Mit Nachricht antworten';

  @override
  String get callReplyBusy => 'Ich bin in einem anderen Gespräch. Bitte hinterlass eine Nachricht.';

  @override
  String get callReplyChat => 'Kannst du mir eine Chatnachricht schicken?';

  @override
  String get callReplyLater => 'Ich rufe dich in ein paar Minuten zurück.';

  @override
  String get callReplyOwn => 'Oder schreib selbst etwas';

  @override
  String get callReplySend => 'Senden und ablehnen';

  @override
  String callReplyTitle(String name) {
    return '$name antworten';
  }

  @override
  String get callResume => 'Fortsetzen';

  @override
  String get callRouteCar => 'Auto-Audio';

  @override
  String get callRouteWired => 'Kabel-Headset';

  @override
  String get callSecondCall => 'Zweiter Anruf';

  @override
  String get callSendNow => 'Jetzt weiterleiten';

  @override
  String get callSendVoicemail => 'Auf die Mailbox';

  @override
  String get callStateConnecting => 'Verbindung wird aufgebaut';

  @override
  String get callStateDialing => 'Wählt';

  @override
  String get callStateRemoteHeld => 'Von der Gegenseite gehalten';

  @override
  String get callStateRingingOut => 'Klingelt';

  @override
  String get callSwap => 'Wechseln';

  @override
  String get callSystemInCall => 'Im Gespräch';

  @override
  String get callSystemIncoming => 'Eingehender Anruf';

  @override
  String get callSystemIncomingVideo => 'Eingehender Videoanruf';

  @override
  String get callSystemMuted => 'Stummgeschaltet';

  @override
  String get callSystemOnHold => 'Gehalten';

  @override
  String get callSystemOnHoldMuted => 'Gehalten, stummgeschaltet';

  @override
  String get callTakeFax => 'Als Fax annehmen';

  @override
  String get callTonesSent => 'Gesendete Töne';

  @override
  String get callTransfer => 'Weiterleiten';

  @override
  String callTransferDone(String name, String target) {
    return '$name ist jetzt mit $target verbunden';
  }

  @override
  String callTransferSent(String name, String target) {
    return '$name wird an $target weitergeleitet';
  }

  @override
  String callTransferTitle(String name) {
    return '$name weiterleiten';
  }

  @override
  String get callVideo => 'Video';

  @override
  String get callWeak => 'Schwache Verbindung';

  @override
  String get callWeakDelay => 'Schwache Verbindung: deine Stimme kommt verspätet an';

  @override
  String get callWeakNote => 'Schwache Verbindung: dein Netz verliert Ton';

  @override
  String callWith(String name) {
    return 'Anruf mit $name';
  }

  @override
  String get cancel => 'Abbrechen';

  @override
  String get carAddPerson => 'Jemanden hinzufügen';

  @override
  String get carAddTo => 'Zum Anruf hinzufügen';

  @override
  String get carAnswer => 'Annehmen';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Frei';

  @override
  String get carAway => 'Abwesend';

  @override
  String get carCall => 'Anrufen';

  @override
  String get carCallBack => 'Zurückrufen';

  @override
  String carCalledLine(String line) {
    return 'Anruf für $line';
  }

  @override
  String get carCalling => 'Wählt';

  @override
  String get carContacts => 'Kontakte';

  @override
  String get carDecline => 'Ablehnen';

  @override
  String get carDelete => 'Löschen';

  @override
  String get carDiscordChannels => 'Discord-Kanäle';

  @override
  String get carDoNotDisturb => 'Nicht stören';

  @override
  String get carEmptyRoom => 'Niemand im Raum';

  @override
  String get carFavourites => 'Favoriten';

  @override
  String get carHangUp => 'Auflegen';

  @override
  String carHeldCall(String name) {
    return '$name, gehalten';
  }

  @override
  String get carHold => 'Halten';

  @override
  String get carInUse => 'In Benutzung';

  @override
  String get carIncoming => 'Eingehend';

  @override
  String get carIncomingCall => 'Eingehender Anruf';

  @override
  String get carLockedText => 'Entsperre NeoPBX, wenn du parkst.';

  @override
  String get carLockedTitle => 'NeoPBX ist gesperrt';

  @override
  String get carLoggedIn => 'Angemeldet';

  @override
  String get carLoggedOut => 'Abgemeldet';

  @override
  String get carMarkHeard => 'Als gehört markieren';

  @override
  String get carMarkNew => 'Als neu markieren';

  @override
  String get carMeetingLocked => 'Gesperrt';

  @override
  String get carMeetings => 'Meetings und Räume';

  @override
  String get carMicrophoneText =>
      'NeoPBX darf das Mikrofon nicht nutzen. Erlaube es in den Einstellungen, wenn du parkst.';

  @override
  String get carMissed => 'Verpasst';

  @override
  String get carMore => 'Mehr';

  @override
  String get carMute => 'Stummschalten';

  @override
  String get carMuted => 'Stummgeschaltet';

  @override
  String get carNeedsPin => 'Braucht eine PIN';

  @override
  String get carNewMessage => 'Neu';

  @override
  String get carNoCalls => 'Noch keine Anrufe';

  @override
  String get carNoColleagues => 'Keine Kollegen';

  @override
  String get carNoContacts => 'Keine Kontakte';

  @override
  String get carNoFavourites => 'Noch keine Favoriten';

  @override
  String get carNoMeetings => 'Heute keine Meetings';

  @override
  String get carNoNumber => 'Keine Nummer';

  @override
  String get carNoPhoneOnline => 'Kein Telefon online';

  @override
  String get carNoQueues => 'Du bist in keiner Warteschlange';

  @override
  String get carNoVoicemail => 'Keine Nachrichten';

  @override
  String get carNotByPhone => 'Nicht per Telefon';

  @override
  String get carOffline => 'Offline';

  @override
  String get carOfflineText => 'Kein Netz. NeoPBX verbindet sich von selbst wieder.';

  @override
  String get carOnCall => 'Im Gespräch';

  @override
  String get carOnHold => 'Gehalten';

  @override
  String get carOtherCalls => 'Andere Anrufe';

  @override
  String get carOutgoing => 'Ausgehend';

  @override
  String carPeopleInRoom(String count) {
    return '$count im Raum';
  }

  @override
  String get carPhoneSystem => 'Telefonanlage';

  @override
  String get carPlay => 'Abspielen';

  @override
  String get carQueues => 'Warteschlangen';

  @override
  String get carRecent => 'Letzte';

  @override
  String get carReconnecting => 'Verbindet neu';

  @override
  String get carResume => 'Fortsetzen';

  @override
  String get carRinging => 'Klingelt';

  @override
  String get carRooms => 'Konferenzräume';

  @override
  String get carRunningNow => 'Läuft gerade';

  @override
  String get carSignedOutText => 'Melde dich bei NeoPBX an, wenn du parkst.';

  @override
  String get carSignedOutTitle => 'Nicht angemeldet';

  @override
  String carStartsAt(String time) {
    return 'Beginnt um $time';
  }

  @override
  String get carStatus => 'Status';

  @override
  String get carStop => 'Stopp';

  @override
  String get carSwap => 'Wechseln';

  @override
  String get carTalking => 'Im Gespräch';

  @override
  String get carTeam => 'Team';

  @override
  String get carToday => 'Heute';

  @override
  String get carTransfer => 'Weiterleiten';

  @override
  String get carTransferTo => 'Weiterleiten an';

  @override
  String get carUnmute => 'Stummschaltung aus';

  @override
  String get carUnreachableText => 'Die Telefonanlage antwortet nicht. NeoPBX versucht es von selbst wieder.';

  @override
  String get carVoicemail => 'Mailbox';

  @override
  String carWaiting(String count) {
    return '$count warten';
  }

  @override
  String get carYourRoom => 'Dein Raum';

  @override
  String get chatActionFailed => 'Das hat nicht geklappt. Versuch es noch einmal.';

  @override
  String get chatAddMember => 'Hinzufügen';

  @override
  String get chatAddPeople => 'Personen hinzufügen';

  @override
  String get chatAttach => 'Dateien anhängen';

  @override
  String get chatAttachedFiles => 'Angehängte Dateien';

  @override
  String get chatBackToList => 'Zurück zu den Unterhaltungen';

  @override
  String get chatCameraOff =>
      'Die Kamera ist für NeoPBX ausgeschaltet. Schalte in den Einstellungen deines Telefons die Kamera für NeoPBX ein und versuch es dann noch mal.';

  @override
  String get chatCameraUnavailable => 'Auf diesem Gerät ist keine Kamera verfügbar.';

  @override
  String get chatCancelEdit => 'Bearbeiten abbrechen';

  @override
  String get chatCancelReply => 'Antwort abbrechen';

  @override
  String get chatChooseFile => 'Datei auswählen';

  @override
  String get chatChooseMembers => 'Wähle die Mitglieder';

  @override
  String get chatChoosePerson => 'Wähle eine Person';

  @override
  String get chatChoosePhoto => 'Foto auswählen';

  @override
  String get chatClose => 'Als erledigt markieren';

  @override
  String get chatCloseText =>
      'Die Unterhaltung verschwindet aus den offenen Listen. Eine neue Nachricht der Person beginnt eine neue Unterhaltung.';

  @override
  String chatCloseTitle(String title) {
    return '$title als erledigt markieren?';
  }

  @override
  String get chatClosedDone => 'Die Unterhaltung wurde als erledigt markiert.';

  @override
  String get chatClosedNotice => 'Diese Unterhaltung ist erledigt. Öffne sie wieder, um zu antworten.';

  @override
  String get chatContactOptedOut => 'Möchte keine Nachrichten (STOP)';

  @override
  String get chatConversationActions => 'Aktionen für die Unterhaltung';

  @override
  String get chatConversations => 'Unterhaltungen';

  @override
  String get chatCopied => 'In die Zwischenablage kopiert';

  @override
  String get chatCopy => 'Kopieren';

  @override
  String get chatDayToday => 'Heute';

  @override
  String get chatDayYesterday => 'Gestern';

  @override
  String get chatDecline => 'Ablehnen';

  @override
  String get chatDelete => 'Löschen';

  @override
  String get chatDeleteMessage => 'Nachricht löschen';

  @override
  String get chatDeleteMessageText =>
      'Alle in der Unterhaltung sehen, dass eine Nachricht gelöscht wurde. Text und Dateien sind weg.';

  @override
  String get chatDeleteMessageTitle => 'Diese Nachricht löschen?';

  @override
  String get chatDeleteText => 'Alle Nachrichten und Dateien der Unterhaltung werden für alle gelöscht.';

  @override
  String chatDeleteTitle(String title) {
    return '$title löschen?';
  }

  @override
  String get chatDeliveryDelivered => 'Zugestellt';

  @override
  String get chatDeliveryFailed => 'Nicht zugestellt';

  @override
  String get chatDeliveryQueued => 'Wartet auf den Versand';

  @override
  String get chatDeliverySent => 'Gesendet';

  @override
  String get chatDepartment => 'Abteilung';

  @override
  String get chatDepartmentConversation => 'Alle in der Abteilung';

  @override
  String chatDraftPrefix(String text) {
    return 'Entwurf: $text';
  }

  @override
  String get chatEdit => 'Bearbeiten';

  @override
  String get chatEdited => 'geändert';

  @override
  String get chatEditing => 'Du bearbeitest deine Nachricht';

  @override
  String get chatEmptyText => 'Chats mit deinen Kollegen und Nachrichten von außen erscheinen hier.';

  @override
  String get chatEmptyTitle => 'Noch keine Unterhaltungen';

  @override
  String get chatExtension => 'Nebenstelle';

  @override
  String get chatFileOpenFailed => 'Die Datei konnte nicht geöffnet werden.';

  @override
  String chatFileTooLarge(String max) {
    return 'Die Datei ist größer als $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Dieser Dateityp ist nicht erlaubt.';

  @override
  String chatFilesCount(String count) {
    return 'Dateien: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Höchstens $max Dateien pro Nachricht.';
  }

  @override
  String get chatForbidden => 'Du hast dafür keine Berechtigung.';

  @override
  String get chatGroupTitle => 'Name der Gruppe';

  @override
  String get chatLeave => 'Verlassen';

  @override
  String get chatLeaveText => 'Du siehst die Gruppe und ihre Nachrichten nicht mehr.';

  @override
  String chatLeaveTitle(String title) {
    return '$title verlassen?';
  }

  @override
  String get chatLinkOpenFailed => 'Der Link konnte nicht geöffnet werden.';

  @override
  String get chatLoadFailed => 'Der Chat konnte nicht geladen werden.';

  @override
  String get chatLoadOlder => 'Ältere Nachrichten laden';

  @override
  String get chatLoadingConversations => 'Unterhaltungen werden geladen.';

  @override
  String get chatLoadingMembers => 'Mitglieder werden geladen.';

  @override
  String get chatLoadingMessages => 'Nachrichten werden geladen.';

  @override
  String get chatLoadingPeople => 'Personen werden geladen.';

  @override
  String chatLost(String title) {
    return 'Du siehst die Unterhaltung $title nicht mehr.';
  }

  @override
  String get chatMakeAdmin => 'Zum Admin machen';

  @override
  String get chatMakeMember => 'Zum Mitglied machen';

  @override
  String get chatMakeOwner => 'Gruppe übergeben';

  @override
  String chatMemberActions(String name) {
    return 'Aktionen für $name';
  }

  @override
  String get chatMembers => 'Mitglieder';

  @override
  String chatMembersCount(String count) {
    return 'Mitglieder: $count';
  }

  @override
  String get chatMembersFailed => 'Die Mitglieder konnten nicht geladen werden.';

  @override
  String chatMembersTitle(String title) {
    return 'Mitglieder von $title';
  }

  @override
  String get chatMessageActions => 'Aktionen für die Nachricht';

  @override
  String get chatMessageDeleted => 'Diese Nachricht wurde gelöscht.';

  @override
  String chatMessageTo(String title) {
    return 'Nachricht an $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Nachrichten mit $title';
  }

  @override
  String get chatMessagesMatching => 'Nachrichten';

  @override
  String get chatMute => 'Stummschalten';

  @override
  String get chatMuted => 'Stumm. Du erfährst nur noch davon, wenn eine Nachricht dich nennt.';

  @override
  String get chatNew => 'Neue Unterhaltung';

  @override
  String get chatNewDirect => 'Einer Person';

  @override
  String get chatNewGroup => 'Einer Gruppe';

  @override
  String get chatNewKind => 'Unterhaltung mit';

  @override
  String get chatNewMessage => 'Neue Nachricht';

  @override
  String chatNewMessageFrom(String name) {
    return 'Neue Nachricht von $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Neue Unterhaltung';

  @override
  String get chatNoConversation => 'Keine Unterhaltung geöffnet';

  @override
  String get chatNoConversationsFiltered => 'Keine Unterhaltung passt.';

  @override
  String get chatNoMembers => 'Keine Mitglieder.';

  @override
  String get chatNoMessages => 'Noch keine Nachrichten. Schreib die erste.';

  @override
  String get chatNoPeople => 'Es gibt noch niemanden, mit dem du chatten kannst.';

  @override
  String get chatNoPeopleFound => 'Niemand passt.';

  @override
  String get chatNoPermission => 'Du hast keine Berechtigung dafür. Wende dich an einen Administrator.';

  @override
  String get chatNoSmsNumbers => 'Noch keine deiner Nummern nimmt SMS an.';

  @override
  String get chatNotificationChannel => 'Chat-Nachrichten';

  @override
  String get chatNotificationMarkRead => 'Als gelesen markieren';

  @override
  String get chatNotificationReply => 'Antworten';

  @override
  String get chatNotificationReplyHint => 'Antwort schreiben';

  @override
  String get chatNumbersFailed => 'Die SMS-Nummern konnten nicht geladen werden.';

  @override
  String chatOfferedTo(String name) {
    return 'angeboten an $name';
  }

  @override
  String get chatOfferedToYou => 'dir angeboten';

  @override
  String get chatOffline => 'Offline';

  @override
  String get chatOfflineQueued => 'Wartet auf Verbindung';

  @override
  String get chatOnline => 'Online';

  @override
  String get chatOpen => 'Öffnen';

  @override
  String get chatOpenFile => 'Datei öffnen';

  @override
  String get chatPeopleFailed => 'Die Personen konnten nicht geladen werden.';

  @override
  String chatPersonInfo(String name) {
    return 'Details zu $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Standortdaten konnten aus diesem Foto nicht entfernt werden. Speichere es als JPEG oder PNG oder nutze $chooseFile.';
  }

  @override
  String get chatPick => 'Wähle eine Unterhaltung aus der Liste.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Schnellantworten';

  @override
  String get chatReadOnlyNotice => 'Übernimm die Unterhaltung, um zu antworten.';

  @override
  String chatRemoveFile(String name) {
    return '$name entfernen';
  }

  @override
  String get chatRemoveMember => 'Entfernen';

  @override
  String get chatRemoveMemberText => 'Die Person sieht die Gruppe und ihre Nachrichten nicht mehr.';

  @override
  String chatRemoveMemberTitle(String name) {
    return '$name entfernen?';
  }

  @override
  String get chatRename => 'Umbenennen';

  @override
  String get chatRenameTitle => 'Gruppe umbenennen';

  @override
  String get chatReopen => 'Wieder öffnen';

  @override
  String get chatReply => 'Antworten';

  @override
  String chatReplyingTo(String name) {
    return 'Antwort an $name';
  }

  @override
  String get chatRetry => 'Erneut versuchen';

  @override
  String get chatRoleAdmin => 'Admin';

  @override
  String get chatRoleMember => 'Mitglied';

  @override
  String get chatRoleOwner => 'Besitzer';

  @override
  String get chatSaveEdit => 'Speichern';

  @override
  String get chatSaveFile => 'Datei speichern';

  @override
  String get chatSearchConversations => 'Unterhaltungen durchsuchen';

  @override
  String get chatSearchPeople => 'Personen suchen';

  @override
  String get chatSeen => 'Gesehen';

  @override
  String get chatSend => 'Senden';

  @override
  String get chatSendFailed => 'Die Nachricht konnte nicht gesendet werden.';

  @override
  String get chatSending => 'Wird gesendet';

  @override
  String get chatShowAll => 'Alle';

  @override
  String get chatShowClosed => 'Erledigt';

  @override
  String get chatShowExternal => 'Kunden';

  @override
  String get chatShowLabel => 'Anzeigen';

  @override
  String get chatShowMine => 'Meine';

  @override
  String get chatShowTeam => 'Team';

  @override
  String get chatShowWaiting => 'Wartend';

  @override
  String get chatSignedOut => 'Melde dich erneut an, um Nachrichten zu lesen und zu senden.';

  @override
  String get chatSmsFirstMessage => 'Erste Nachricht';

  @override
  String get chatSmsFrom => 'Senden von';

  @override
  String get chatSmsTo => 'An Nummer';

  @override
  String get chatSmsToHint => 'So, wie du sie wählst, etwa 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS an $number';
  }

  @override
  String get chatSomeone => 'Jemand';

  @override
  String get chatStart => 'Starten';

  @override
  String get chatStartFailed => 'Die Unterhaltung konnte nicht gestartet werden.';

  @override
  String get chatStateActive => 'Übernommen';

  @override
  String get chatStateClosed => 'Erledigt';

  @override
  String get chatStateWaiting => 'Wartet';

  @override
  String chatSystemClosed(String name) {
    return '$name hat die Unterhaltung als erledigt markiert.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Nach $days Tagen ohne Nachricht erledigt.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name möchte wieder Nachrichten.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name möchte keine Nachrichten mehr.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name hat die Gruppe $title gestartet.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name hat die Gruppe in $title umbenannt.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name hat $member hinzugefügt.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name hat die Gruppe verlassen.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name hat $member entfernt.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name hat $member zum Admin gemacht.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name hat $member zum Mitglied gemacht.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name hat die Gruppe an $member übergeben.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name hat die Unterhaltung wieder geöffnet.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name hat die Unterhaltung übernommen.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name hat die Unterhaltung an $to zurückgegeben.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name hat die Unterhaltung an $to weitergegeben.';
  }

  @override
  String get chatSystemVisitorEnded => 'Ein Mitarbeiter hat den Chat des Besuchers beendet.';

  @override
  String get chatSystemVisitorLeft => 'Der Besucher hat den Chat verlassen.';

  @override
  String get chatSystemVisitorMissed =>
      'Niemand hat rechtzeitig geantwortet. Der Besucher wurde gebeten, eine Nachricht zu hinterlassen.';

  @override
  String get chatSystemVisitorOfflineMessage =>
      'Der Besucher hat eine Nachricht hinterlassen, als niemand erreichbar war.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Übernehmen';

  @override
  String get chatTakePhoto => 'Foto aufnehmen';

  @override
  String chatTakenBy(String name) {
    return 'bei $name';
  }

  @override
  String get chatTeamArchived => 'Auf ein Sicherungsziel archiviert';

  @override
  String chatTooLong(String max) {
    return 'Die Nachricht ist länger als $max Zeichen.';
  }

  @override
  String get chatTranscriptHint => 'Leer lassen, um keine Mail zu senden.';

  @override
  String get chatTranscriptTo => 'Verlauf mailen an';

  @override
  String get chatTransfer => 'Weitergeben';

  @override
  String chatTransferBack(String name) {
    return 'Zurück an $name, wo es die erste Antwort übernimmt';
  }

  @override
  String get chatTransferFailed => 'Die Unterhaltung konnte nicht weitergegeben werden.';

  @override
  String chatTransferTitle(String title) {
    return '$title weitergeben';
  }

  @override
  String chatTypingMany(String count) {
    return 'Schreiben gerade: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name schreibt gerade.';
  }

  @override
  String get chatUnmute => 'Stummschaltung aufheben';

  @override
  String get chatUploadFailed => 'Die Datei konnte nicht hochgeladen werden.';

  @override
  String chatUploading(String percent) {
    return 'Wird hochgeladen, $percent %';
  }

  @override
  String get chatWriteMessage => 'Nachricht schreiben';

  @override
  String get chatYou => 'Du';

  @override
  String chatYouNamed(String name) {
    return '$name (du)';
  }

  @override
  String get close => 'Schließen';

  @override
  String get commonBack => 'Zurück';

  @override
  String get commonContinue => 'Weiter';

  @override
  String get commonCopied => 'In die Zwischenablage kopiert';

  @override
  String get commonDone => 'Fertig';

  @override
  String get commonLoading => 'Laden...';

  @override
  String get commonNobodyMatches => 'Niemand passt.';

  @override
  String get commonNone => 'Keine Angabe';

  @override
  String get commonOff => 'Aus';

  @override
  String get commonOn => 'Ein';

  @override
  String get commonReadOnlyPage => 'Du kannst diese Seite ansehen, aber nicht ändern.';

  @override
  String get commonRefresh => 'Aktualisieren';

  @override
  String get commonRetry => 'Erneut versuchen';

  @override
  String get commonToday => 'Heute';

  @override
  String get commonYesterday => 'Gestern';

  @override
  String get contactKindFax => 'Fax';

  @override
  String get contactKindHome => 'Privat';

  @override
  String get contactKindMobile => 'Mobil';

  @override
  String get contactKindOther => 'Andere';

  @override
  String get contactKindWork => 'Arbeit';

  @override
  String get contactsCompany => 'Firma';

  @override
  String get contactsEmail => 'E-Mail';

  @override
  String get contactsEmptyText => 'Kontakte aus dem Telefonbuch deiner Telefonanlage erscheinen hier.';

  @override
  String get contactsEmptyTitle => 'Noch keine Kontakte';

  @override
  String get contactsLoadFailed => 'Das Telefonbuch konnte nicht geladen werden.';

  @override
  String contactsMoreThanShown(String count) {
    return 'Die ersten $count werden gezeigt. Suche, um die anderen zu finden.';
  }

  @override
  String get contactsNoMatch => 'Nichts passt zur Suche.';

  @override
  String get contactsNotFound => 'Kontakt nicht gefunden';

  @override
  String get contactsOnPhone => 'Auf diesem Handy';

  @override
  String get contactsPermissionAllow => 'Kontakte erlauben';

  @override
  String get contactsPermissionDeniedText =>
      'Der Zugriff auf Kontakte ist in den Einstellungen deines Handys aus. Kontakte bleiben auf diesem Gerät und werden nie hochgeladen.';

  @override
  String get contactsPermissionText => 'NeoPBX liest deine Kontakte nur auf diesem Gerät und lädt sie nie hoch.';

  @override
  String get contactsPermissionTitle => 'Kontakte auf diesem Handy';

  @override
  String get contactsPersonal => 'Persönlich';

  @override
  String get contactsPhoneEmptyText =>
      'Kontakte mit einer Telefonnummer aus dem Adressbuch deines Handys erscheinen hier.';

  @override
  String get contactsPhoneEmptyTitle => 'Keine Kontakte auf diesem Handy';

  @override
  String get contactsPhonebook => 'Telefonbuch';

  @override
  String get contactsSearch => 'Kontakte durchsuchen';

  @override
  String get contactsSourceCompany => 'Firmentelefonbuch';

  @override
  String get contactsSourcePersonal => 'Persönliches Telefonbuch';

  @override
  String get dayFriday => 'Freitag';

  @override
  String get dayMonday => 'Montag';

  @override
  String get daySaturday => 'Samstag';

  @override
  String get daySunday => 'Sonntag';

  @override
  String get dayThursday => 'Donnerstag';

  @override
  String get dayTuesday => 'Dienstag';

  @override
  String get dayWednesday => 'Mittwoch';

  @override
  String get decline => 'Ablehnen';

  @override
  String get deleteLabel => 'Löschen';

  @override
  String get desktopAppLockHint =>
      'Sperrt das Öffnen der App mit Windows Hello, Touch ID oder dem Passwort des Computers. Eingehende Anrufe und Mitteilungen erscheinen trotzdem.';

  @override
  String get desktopAppLockUnavailable => 'Richte zuerst Windows Hello oder Touch ID auf diesem Computer ein.';

  @override
  String get desktopCallPageAnswered => 'Wenn ich annehme';

  @override
  String desktopCallPageHint(String number) {
    return 'Eine Webadresse mit $number an der Stelle der Nummer des Anrufers, zum Beispiel eine Suche in deinem Kundensystem. Lass das Feld leer, damit sich nichts öffnet.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Gib eine Webadresse ein, die mit https:// beginnt und $number genau einmal enthält.';
  }

  @override
  String get desktopCallPageRinging => 'Wenn es klingelt';

  @override
  String get desktopCallPageTitle => 'Seite für eingehende Anrufe';

  @override
  String get desktopClearSearch => 'Suche löschen';

  @override
  String get desktopCloseToTray => 'Nach dem Schließen weiterlaufen';

  @override
  String get desktopDock => 'Andocken';

  @override
  String get desktopDockMainScreen => 'Hauptbildschirm';

  @override
  String desktopDockScreen(String number) {
    return 'Bildschirm $number';
  }

  @override
  String get desktopDockToEdge => 'Am Bildschirmrand andocken';

  @override
  String get desktopDockWhere => 'Wo soll NeoPBX andocken?';

  @override
  String get desktopDockWhereText =>
      'An beiden Seiten dieses Bildschirms beginnen weitere Monitore. Wähle einen Bildschirm und einen Rand.';

  @override
  String get desktopEnrolAccountNote =>
      'Prüfe vor dem Fortfahren, ob du dieser Telefonanlage vertraust. Dieser Computer wird bei dem Konto angemeldet, das den Code erstellt hat.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Auf diesem Computer ist bereits $account an dieser Telefonanlage angemeldet. Wenn du fortfährst, wird diese Anmeldung ersetzt.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Ausdrucke warten in der Druckwarteschlange, bis du NeoPBX öffnest.';

  @override
  String get desktopFaxBackgroundSwitch => 'NeoPBX öffnen, wenn etwas gedruckt wird';

  @override
  String get desktopFaxNotSaved =>
      'Die Druckereinstellungen konnten nicht gespeichert werden. Richte den Drucker noch einmal ein.';

  @override
  String get desktopFaxPopupAdd => 'Seiten hinzufügen';

  @override
  String get desktopFaxPopupAnother => 'Ein weiterer Ausdruck ist da';

  @override
  String get desktopFaxPopupCancelled => 'Der Druck wurde abgebrochen.';

  @override
  String get desktopFaxPopupMore => 'Weitere Optionen';

  @override
  String get desktopFaxPopupNotAllowed => 'Dieses Konto darf keine Faxe senden. Es wurde nichts gesendet.';

  @override
  String get desktopFaxPopupPrintout => 'Ausdruck';

  @override
  String get desktopFaxPopupReceiving => 'Ausdruck wird empfangen';

  @override
  String get desktopFaxPopupWaitingServer => 'Warte auf die Telefonanlage.';

  @override
  String get desktopFaxPreviewReadyOff => 'Ausdrucke erscheinen etwa eine Sekunde später.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Fax-Vorschau bereithalten';

  @override
  String get desktopFaxPrintoutsLostOne =>
      '1 Ausdruck ging verloren, als NeoPBX beendet wurde. Drucke ihn noch einmal.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return '$count Ausdrucke gingen verloren, als NeoPBX beendet wurde. Drucke sie noch einmal.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 Ausdruck wartet';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count Ausdrucke warten';
  }

  @override
  String get desktopFaxQuitBack => 'Zurück';

  @override
  String get desktopFaxQuitDiscard => 'Beenden und verwerfen';

  @override
  String get desktopFaxQuitUnknown =>
      'Es könnten noch Ausdrucke warten. Geh zurück und prüfe den Drucker oder beende die App und verwirf die Ausdrucke.';

  @override
  String get desktopFaxQuitWaitingOne => '1 Ausdruck wartet und wird verworfen.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count Ausdrucke warten und werden verworfen.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'Ein Druck von einem anderen Konto wurde entfernt. NeoPBX Fax nimmt nur Drucke von deinem Konto an.';

  @override
  String get desktopFaxRefusedFull =>
      'Der Ausdruck wurde nicht angenommen: Es warten zu viele Seiten. Sende oder verwirf sie zuerst.';

  @override
  String get desktopFaxRemove => 'Drucker entfernen';

  @override
  String get desktopFaxSettingsTitle => 'Faxdrucker';

  @override
  String get desktopFaxSetup => 'Drucker einrichten';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Starte NeoPBX ohne Administratorrechte neu, um im Hintergrund zu drucken.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name ist bereit.';
  }

  @override
  String get desktopFaxStateBusy => 'Der Drucker wird eingerichtet';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'Der Faxdrucker wird auf $host verwendet.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name funktioniert wie bisher. Ein Administrator richtet ihn einmal neu ein, um ein Update abzuschließen.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'Ein anderer Drucker auf diesem Computer hat schon den Namen des Faxdruckers. Eine Administratorin oder ein Administrator benennt ihn um oder entfernt ihn und richtet dann den Faxdrucker ein.';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'Dein Konto darf keine Drucker hinzufügen. Eine Administratorin oder ein Administrator kann es einmal erlauben.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Dieser Computer hat kein Drucksystem. Installiere CUPS, um den Faxdrucker zu nutzen.';

  @override
  String get desktopFaxStatePolicyOff => 'Deine Administration hat den Faxdrucker ausgeschaltet.';

  @override
  String get desktopFaxStatePortTaken =>
      'Ein anderes Programm verwendet den Port des Faxdruckers. Richte den Drucker ein, um ihn auf einen freien Port zu legen.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'Der Faxdrucker kann den Ordner nicht nutzen, in dem NeoPBX seine Daten ablegt. Wende dich an deine Administration.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name ist bereit. Ausdrucke warten in der Druckwarteschlange, solange NeoPBX geschlossen ist.';
  }

  @override
  String get desktopFaxStateSetUpAgain =>
      'Der Faxdrucker muss von einer Administratorin oder einem Administrator neu eingerichtet werden.';

  @override
  String get desktopFaxStateSignedOut =>
      'Der Drucker erscheint, sobald du bei einer Telefonanlage angemeldet bist, über die du Faxe senden darfst.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Du darfst $name nicht entfernen. Bitte einen Administrator, den Drucker in den Druckereinstellungen dieses Computers zu entfernen.';
  }

  @override
  String get desktopFaxStorage =>
      'Der Faxdrucker kann nicht auf den Schlüsselbund zugreifen. Entsperre ihn und versuche es erneut.';

  @override
  String get desktopFaxUnavailable =>
      'Der Faxdrucker ist nicht verfügbar. Prüfe die Drucker deines Computers und versuche es erneut.';

  @override
  String get desktopFaxUnreadable => 'Der Ausdruck ließ sich nicht lesen. Drucke ihn noch einmal.';

  @override
  String get desktopIncomingTitle => 'Eingehender Anruf';

  @override
  String get desktopKeepInTray => 'Im Infobereich weiterlaufen, wenn du das Fenster schließt';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Strg';

  @override
  String get desktopKeyShift => 'Umschalt';

  @override
  String get desktopKeySpace => 'Leertaste';

  @override
  String get desktopLinkEmergency => 'Das ist eine Notrufnummer. Prüfe sie, bevor du anrufst.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Aus einem $scheme-Link';
  }

  @override
  String get desktopLinkNoSystem => 'Füge zuerst eine Telefonanlage hinzu und öffne den Link dann noch einmal.';

  @override
  String get desktopLinkPrefill => 'Ins Tastenfeld übernehmen';

  @override
  String get desktopLinkTitle => 'Über Telefonlink anrufen';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX schreibt kein Protokoll, weil es diesen Ordner nicht für andere sperren kann. Lösche den Ordner und starte NeoPBX neu.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX schreibt kein Protokoll, weil es in diesen Ordner nicht schreiben kann. Prüfe den freien Speicherplatz und starte NeoPBX neu.';

  @override
  String get desktopMicText =>
      'NeoPBX braucht das Mikrofon, um Anrufe zu führen und anzunehmen. Erlaube das Mikrofon für NeoPBX in den Einstellungen des Computers und komm dann zurück.';

  @override
  String get desktopMoveBack => 'Zurück auf diesen Computer';

  @override
  String get desktopNameOnComputer => 'Name auf diesem Computer';

  @override
  String get desktopNotifyPermissionOff => 'Mitteilungen sind in den Einstellungen des Computers aus.';

  @override
  String get desktopOfflineTitle => 'Der Server ist nicht erreichbar';

  @override
  String get desktopOpenLinks => 'Telefonlinks (tel:, callto: und sip:) mit NeoPBX öffnen';

  @override
  String get desktopOpenLogFolder => 'Protokollordner öffnen';

  @override
  String get desktopOpenSystemSettings => 'Systemeinstellungen öffnen';

  @override
  String get desktopPaperFailed => 'Die Drucker dieses Computers sind nicht lesbar.';

  @override
  String desktopPaperRefused(String printers) {
    return 'Ein Administrator hat $printers entfernt. Schalte dies aus und wieder ein, um sie erneut anzubieten.';
  }

  @override
  String get desktopPaperSwitch => 'Empfangene Faxe auf den Druckern dieses Computers drucken';

  @override
  String get desktopPasskeyNone => 'Auf diesem Computer wurde kein Passkey für diese Telefonanlage gefunden.';

  @override
  String get desktopPhoneLinks => 'Telefonlinks mit NeoPBX öffnen';

  @override
  String desktopPolicyClosed(String reason) {
    return 'Die Richtlinie auf diesem Computer kann nicht gelesen werden: $reason. Der Faxdrucker und der Start bei der Anmeldung bleiben aus, bis das wieder geht.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'Die Richtlinie auf diesem Computer kann nicht gelesen werden: $reason. Was sie zuletzt festgelegt hat, gilt weiter.';
  }

  @override
  String get desktopPolicyNote =>
      'Deine Administration hat einige dieser Einstellungen für diesen Computer festgelegt.';

  @override
  String get desktopPolicyReasonJson => 'die Datei ist kein gültiges JSON';

  @override
  String get desktopPolicyReasonLink => 'die Datei ist eine Verknüpfung';

  @override
  String get desktopPolicyReasonOther => 'sie konnte nicht geprüft werden';

  @override
  String get desktopPolicyReasonOwner => 'sie gehört keiner Administration';

  @override
  String get desktopPolicyReasonSize => 'die Datei ist zu groß';

  @override
  String get desktopPolicyReasonUnchecked => 'die Datei konnte auf diesem Computer nicht geprüft werden';

  @override
  String get desktopPolicyReasonWritable => 'andere Konten können die Datei oder ihren Ordner ändern';

  @override
  String desktopPolicyRefused(String reason) {
    return 'Eine Richtliniendatei wurde gefunden, wird aber nicht verwendet: $reason.';
  }

  @override
  String get desktopPolicySet => 'Von deiner Administration festgelegt';

  @override
  String desktopPopupOn(String line) {
    return 'Über $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'Ein Auflegen ist noch nicht beim Server angekommen, die andere Seite ist also vielleicht noch verbunden. Wenn NeoPBX weiterläuft, schickt es das Auflegen, sobald der Server wieder da ist.';

  @override
  String get desktopRecoveryText =>
      'Jeder Code meldet dich einmal an, wenn du diesen Computer nicht mehr nutzen kannst. Bewahre sie sicher auf. Du siehst sie nur jetzt.';

  @override
  String get desktopRemoveFromComputer => 'Von diesem Computer entfernen';

  @override
  String get desktopRingDevice => 'Klingeln auf';

  @override
  String get desktopRingDeviceGone => 'Nicht verbunden: klingelt am Ausgang des Computers';

  @override
  String get desktopRingNeedsMicrophone =>
      'Damit es auf einem Headset klingelt, braucht NeoPBX die Berechtigung für das Mikrofon.';

  @override
  String get desktopRingToneSystem => 'Standard';

  @override
  String get desktopSameAsComputer => 'Wie der Computer';

  @override
  String get desktopSearchAccount => 'Konto Server Adresse';

  @override
  String get desktopSearchBrowser => 'URL CRM Webseite Browser Anrufer';

  @override
  String get desktopSearchChat => 'Chat Vorschau Datenschutz Benachrichtigung';

  @override
  String get desktopSearchClipboard => 'Zwischenablage Einfügen Rufnummer';

  @override
  String get desktopSearchDock => 'Bildschirm Monitor andocken Position';

  @override
  String get desktopSearchLogout => 'Abmelden Ausloggen Logout trennen';

  @override
  String get desktopSearchPrinter => 'Drucker drucken Fax Warteschlange';

  @override
  String get desktopSearchShortcut => 'Hotkey Kurzbefehl Tastaturkürzel Tastenkombination';

  @override
  String get desktopSearchSound => 'Klingeln Klingelton Lautsprecher Headset Ausgabe Audiogerät';

  @override
  String get desktopSearchStartup => 'Autostart Start Anmeldung Hochfahren';

  @override
  String get desktopSearchStatus => 'Präsenz Erreichbarkeit Verfügbarkeit DND';

  @override
  String get desktopSearchSupport => 'Support Hilfe Fehler Protokoll Logs';

  @override
  String get desktopSearchTheme => 'Design Aussehen Thema Farben Nachtmodus';

  @override
  String get desktopSearchTray => 'Infobereich Hintergrund Fenster schließen';

  @override
  String get desktopSessionsEndThisComputer =>
      'Das meldet diesen Computer von dieser Telefonanlage ab. Du kannst dich später wieder anmelden.';

  @override
  String get desktopSessionsThisComputer => 'Dieser Computer';

  @override
  String get desktopSettingsKeyboard => 'Tastenkürzel';

  @override
  String get desktopSettingsNoMatch => 'Keine Einstellung passt zur Suche.';

  @override
  String get desktopSettingsSearch => 'Einstellungen durchsuchen';

  @override
  String get desktopSettingsSound => 'Klang';

  @override
  String get desktopSetupPasskey => 'Passkey auf diesem Computer verwenden';

  @override
  String get desktopShortcutCallSelection => 'Die markierte Nummer anrufen';

  @override
  String get desktopShortcutCopy => 'Eine Nummer in einem beliebigen Programm kopieren und das Tastenkürzel drücken.';

  @override
  String get desktopShortcutInvalid =>
      'Dieses Tastenkürzel geht nicht. Nimm eine Sondertaste wie Strg, Alt oder Umschalt mit einer Taste, etwa Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Keine';

  @override
  String get desktopShortcutPress => 'Tasten drücken, oder Rücktaste für keine';

  @override
  String get desktopShortcutSelect =>
      'Eine Nummer in einem beliebigen Programm markieren und das Tastenkürzel drücken.';

  @override
  String get desktopShortcutTaken => 'Ein anderes Programm nutzt dieses Tastenkürzel. Wähle ein anderes.';

  @override
  String get desktopShortcutWayland =>
      'Dieser Desktop gibt Apps keine Tastenkürzel, solange ein anderes Programm vorne ist.';

  @override
  String get desktopShortcutsTitle => 'Tastatur';

  @override
  String get desktopSignOutComputer => 'Auf diesem Computer abmelden';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Du bekommst auf diesem Computer keine Anrufe von $name mehr, bis du dich wieder anmeldest.';
  }

  @override
  String get desktopSignOutSystem => 'Von dieser Telefonanlage abmelden';

  @override
  String get desktopStartAtSignIn => 'NeoPBX starten, wenn du dich an diesem Computer anmeldest';

  @override
  String get desktopStartTitle => 'Start und Telefonlinks';

  @override
  String get desktopStartup => 'Bei Anmeldung starten';

  @override
  String get desktopStripAskBeforeCall => 'Vor dem Anrufen aus der Leiste fragen';

  @override
  String desktopStripCallPerson(String name) {
    return '$name anrufen?';
  }

  @override
  String get desktopStripEdge => 'Bildschirmrand';

  @override
  String get desktopStripEdgeLeft => 'Links';

  @override
  String get desktopStripEdgeRight => 'Rechts';

  @override
  String get desktopStripFold => 'Einklappen';

  @override
  String get desktopStripMacCovers =>
      'macOS hält Apps keinen Bildschirmrand frei, darum können andere Fenster unter NeoPBX liegen.';

  @override
  String get desktopStripNoDock =>
      'Dieser Desktop lässt Apps keinen Platz am Bildschirmrand, darum öffnet sich NeoPBX als normales Fenster.';

  @override
  String get desktopStripOpen => 'Öffnen';

  @override
  String get desktopStripSearch => 'Name oder Nummer';

  @override
  String desktopTrayCall(String name) {
    return '$name anrufen';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Anrufen über $system';
  }

  @override
  String get desktopTrayInCall => 'Im Gespräch';

  @override
  String get desktopTrayKeepRunning => 'Weiterlaufen lassen';

  @override
  String get desktopTrayQuit => 'Beenden';

  @override
  String get desktopTrayReady => 'Bereit zum Telefonieren';

  @override
  String get desktopTrayRinging => 'Ein Anruf klingelt';

  @override
  String get desktopTraySettings => 'Einstellungen…';

  @override
  String get desktopTrayShow => 'NeoPBX zeigen';

  @override
  String get desktopUpdateBadSignature =>
      'Ein Update hat die Prüfung nicht bestanden: Seine Signatur stammt nicht von NeoPBX. Es wurde nichts installiert.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'Version $version ist erschienen. Eine Administratorin oder ein Administrator dieses Computers installiert sie.';
  }

  @override
  String get desktopUpdateByItself => 'Updates installieren, während NeoPBX nicht benutzt wird';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX konnte nicht nach Updates suchen. Es sucht später erneut.';

  @override
  String desktopUpdateFailed(String version) {
    return 'Version $version konnte nicht installiert werden. NeoPBX läuft weiter wie bisher.';
  }

  @override
  String get desktopUpdateFailedShort => 'Update fehlgeschlagen';

  @override
  String desktopUpdateInstall(String version) {
    return 'Version $version installieren';
  }

  @override
  String get desktopUpdateInterrupted =>
      'Eine frühere Softwareinstallation auf diesem Computer wurde abgebrochen. Ein Administrator muss „sudo dpkg --configure -a“ ausführen, bevor das Update installiert werden kann.';

  @override
  String get desktopUpdateLocked =>
      'Ein anderes Programm installiert gerade Software. Versuche das Update später noch einmal.';

  @override
  String get desktopUpdateNoSpace => 'Auf diesem Computer ist nicht genug Platz für das Update frei.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX kann sich in seinem Ordner nicht ersetzen. Für Updates verschiebe das AppImage in einen Ordner, den du ändern darfst.';

  @override
  String get desktopUpdateOthersOpen =>
      'Jemand anderes hat NeoPBX auf diesem Computer geöffnet. Installiere das Update, sobald es dort geschlossen ist.';

  @override
  String desktopUpdateReady(String version) {
    return 'Version $version ist bereit. NeoPBX startet dafür neu.';
  }

  @override
  String get desktopUpdateRestart => 'Jetzt neu starten';

  @override
  String get desktopUpdateWaiting =>
      'Auf diesem Computer ist schon ein Update von NeoPBX unterwegs. Es wird installiert, sobald NeoPBX dort beendet ist.';

  @override
  String get desktopUpdateWaitsFax => 'Ein Fax ist noch auf dem Weg zur Telefonanlage. Starte neu, sobald es dort ist.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX braucht das Mikrofon, um eine Ansage aufzunehmen. Erlaube das Mikrofon für NeoPBX in den Einstellungen des Computers und versuche es erneut.';

  @override
  String get desktopWindowMaximize => 'Maximieren';

  @override
  String get desktopWindowMinimize => 'Minimieren';

  @override
  String get desktopWindowRestore => 'Wiederherstellen';

  @override
  String dialCallAgain(String name, String number) {
    return '$name noch einmal anrufen, $number';
  }

  @override
  String dialCallTarget(String name) {
    return '$name anrufen';
  }

  @override
  String get dialErase => 'Letztes Zeichen löschen';

  @override
  String dialExtension(String number) {
    return 'Nebenstelle $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Anrufen, setzt $name ein';
  }

  @override
  String get dialHash => 'Raute';

  @override
  String get dialNothingTyped => 'Nichts eingegeben';

  @override
  String get dialPad => 'Wähltastatur';

  @override
  String get dialPaste => 'Einfügen';

  @override
  String get dialPasteNotANumber => 'Das enthält keine Telefonnummer.';

  @override
  String get dialPlaceholder => 'Name oder Nummer eingeben';

  @override
  String get dialPlus => 'Pluszeichen einfügen';

  @override
  String get dialSmartPasteCallCopied => 'Kopierte Nummer anrufen';

  @override
  String get dialSmartPasteLabel => 'Nummer aus der Zwischenablage';

  @override
  String get dialStar => 'Stern';

  @override
  String get errorAddressBlocked => 'Anfragen von deiner Adresse sind gesperrt.';

  @override
  String get errorCertificateAuthority =>
      'Dieses Gerät vertraut der Stelle nicht, die das Zertifikat dieser Adresse ausgestellt hat, deshalb verbindet sich die App nicht.';

  @override
  String get errorCertificateExpired =>
      'Das Zertifikat dieser Adresse ist abgelaufen oder gilt noch nicht, deshalb verbindet sich die App nicht.';

  @override
  String get errorCertificateManaged =>
      'Hat deine Organisation eine eigene Zertifizierungsstelle, trägt ihr Administrator sie in der Geräteverwaltung für NeoPBX ein.';

  @override
  String get errorCertificateName =>
      'Das Zertifikat unter dieser Adresse gehört zu einem anderen Server, deshalb verbindet sich die App nicht.';

  @override
  String get errorNetwork => 'Der Server ist nicht erreichbar. Prüf deine Verbindung und versuch es noch einmal.';

  @override
  String get errorNoPermission => 'Du hast keine Berechtigung dafür. Wende dich an einen Administrator.';

  @override
  String get errorRateLimited => 'Zu viele Anfragen. Warte kurz und versuch es noch einmal.';

  @override
  String get errorServer => 'Auf dem Server ist etwas schiefgegangen. Versuche es erneut.';

  @override
  String get errorTryAgain => 'Erneut versuchen';

  @override
  String get faxActionFailed => 'Das hat nicht geklappt. Versuch es noch einmal.';

  @override
  String get faxAllBoxes => 'Alle';

  @override
  String get faxAnswer => 'Per Fax antworten';

  @override
  String get faxApiNoExtension => 'Du brauchst eine Nebenstelle, um Faxe zu senden.';

  @override
  String get faxApiNumberNotAllowed =>
      'Deine Nebenstelle darf diese Nummer nicht anrufen, also kann sie auch kein Fax von dir bekommen. Frag eine Administratorin oder einen Administrator.';

  @override
  String get faxApiNumberUnreachable =>
      'Keine Leitung erreicht diese Nummer. Prüf die Nummer oder frag eine Administratorin oder einen Administrator.';

  @override
  String get faxApiPagesBusy => 'Der Server zeichnet gerade viele Faxseiten. Versuch es in ein paar Sekunden noch mal.';

  @override
  String get faxApiRecipientEmergency => 'Faxe gehen nie an Notrufnummern. Ruf die Nummer stattdessen an.';

  @override
  String get faxApiRecipientHelpLine => 'Faxe gehen nie an Hilfetelefone. Ruf die Nummer stattdessen an.';

  @override
  String get faxApiRecipientInternal => 'Diese interne Nummer ist kein Faxpostfach. Gib eine Faxnummer ein.';

  @override
  String get faxApiRecipientOwnBox =>
      'Das ist die eigene Nummer des Faxpostfachs. Gib die Faxnummer des Empfängers ein.';

  @override
  String get faxBack => 'Zurück zu den Faxen';

  @override
  String get faxCall => 'Anrufen';

  @override
  String faxCancelMessage(String name) {
    return 'Das Fax an $name wird nicht gesendet. Seiten, die schon raus sind, bleiben beim Empfänger.';
  }

  @override
  String get faxCancelTitle => 'Dieses Fax stoppen?';

  @override
  String get faxCancelled => 'Das Fax wurde gestoppt.';

  @override
  String get faxCover => 'Deckblatt';

  @override
  String get faxDelete => 'Löschen';

  @override
  String get faxDeleteAsk => 'Löschen…';

  @override
  String get faxDeleteMessage => 'Das Fax wird für alle entfernt, die dieses Faxpostfach lesen.';

  @override
  String faxDeleteTitle(String name) {
    return 'Fax mit $name löschen?';
  }

  @override
  String get faxDeleted => 'Das Fax wurde gelöscht.';

  @override
  String get faxDocuments => 'Dokumente';

  @override
  String get faxDownloadPdf => 'Als PDF herunterladen';

  @override
  String get faxErrorBarred => 'Diese Nebenstelle darf die Nummer nicht anrufen.';

  @override
  String get faxErrorBlocked => 'Die Nummer ist gesperrt.';

  @override
  String get faxErrorBusy => 'Die Leitung war besetzt.';

  @override
  String get faxErrorCallLimit => 'Ein Anruflimit der Nebenstelle des Absenders ist erreicht.';

  @override
  String get faxErrorCancelled => 'Das Fax wurde abgebrochen.';

  @override
  String get faxErrorDocumentError => 'Das Faxdokument konnte nicht gelesen werden.';

  @override
  String get faxErrorFailed => 'Das Fax ist fehlgeschlagen.';

  @override
  String get faxErrorFaxFailed => 'Die Faxgeräte konnten das Fax nicht abschließen.';

  @override
  String get faxErrorHungUp => 'Die Gegenseite hat während des Faxes aufgelegt.';

  @override
  String get faxErrorIncomplete => 'Nicht alle Seiten sind angekommen.';

  @override
  String get faxErrorInterrupted => 'Der Server wurde während des Faxes neu gestartet.';

  @override
  String faxErrorLineDropped(String page) {
    return 'Die Verbindung brach bei Seite $page ab.';
  }

  @override
  String get faxErrorMaybeSent =>
      'Der Server wurde während dieses Faxes neu gestartet, es kann also beim Empfänger angekommen sein. Frag dort nach, bevor du es noch einmal sendest.';

  @override
  String get faxErrorNegotiationFailed => 'Die Faxgeräte konnten sich nicht einigen, wie sie senden.';

  @override
  String get faxErrorNoAnswer => 'Niemand hat abgenommen.';

  @override
  String get faxErrorNoExtension => 'Der Absender hat keine Nebenstelle.';

  @override
  String get faxErrorNoPages => 'Keine Seite ist angekommen.';

  @override
  String get faxErrorNoRoute => 'Keine ausgehende Regel deckt diese Nummer ab.';

  @override
  String get faxErrorNotAFax => 'Unter der Nummer hat kein Faxgerät geantwortet.';

  @override
  String get faxErrorRecipientInvalid => 'An diese Nummer können keine Faxe gehen.';

  @override
  String get faxErrorRefused => 'Anrufe an diese Nummer werden abgewiesen.';

  @override
  String get faxErrorSenderLeft => 'Der Absender darf aus diesem Postfach nicht mehr senden.';

  @override
  String get faxErrorTimeout => 'Das Fax hat zu lange gedauert.';

  @override
  String get faxErrorTooLarge => 'Das Fax war zu groß zum Aufbewahren.';

  @override
  String get faxErrorTransmissionFailed => 'Die Seiten kamen nicht fehlerfrei durch.';

  @override
  String get faxErrorTrunksFailed => 'Kein Trunk konnte den Anruf übernehmen.';

  @override
  String get faxErrorUnavailable => 'Die Nummer war nicht erreichbar.';

  @override
  String get faxErrorUnknownNumber => 'Die Nummer gibt es nicht.';

  @override
  String faxFileDown(String name) {
    return '$name nach unten schieben';
  }

  @override
  String faxFileRemove(String name) {
    return '$name entfernen';
  }

  @override
  String faxFileUp(String name) {
    return '$name nach oben';
  }

  @override
  String get faxFiles => 'Dateien';

  @override
  String get faxForward => 'Per Mail weiterleiten…';

  @override
  String faxForwardDomains(String domains) {
    return 'Nur Adressen bei $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'name@example.com';

  @override
  String get faxForwardSend => 'Weiterleiten';

  @override
  String get faxForwardTitle => 'Per Mail weiterleiten';

  @override
  String get faxForwardTo => 'An';

  @override
  String get faxForwardedOne => 'Das Fax geht per Mail raus.';

  @override
  String get faxFrom => 'Von';

  @override
  String get faxLeftMinute => 'noch etwa 1 Minute';

  @override
  String faxLeftMinutes(String count) {
    return 'noch etwa $count Minuten';
  }

  @override
  String get faxLeftSeconds => 'noch ein paar Sekunden';

  @override
  String get faxLeftUnderMinute => 'noch unter einer Minute';

  @override
  String get faxLoadFailed => 'Die Faxe konnten nicht geladen werden.';

  @override
  String get faxMarkUnread => 'Als ungelesen markieren';

  @override
  String faxMore(String name) {
    return 'Mehr zum Fax mit $name';
  }

  @override
  String get faxMyBox => 'Persönlich';

  @override
  String get faxNew => 'Neues Fax';

  @override
  String get faxNewTo => 'Neues Fax an diese Nummer';

  @override
  String get faxNoBoxText => 'Frag eine Administratorin oder einen Administrator nach einem Faxpostfach.';

  @override
  String get faxNoBoxTitle => 'Kein Faxpostfach';

  @override
  String get faxNoCamera => 'Dieses Gerät hat keine Kamera zum Scannen.';

  @override
  String get faxNoPictures => 'Dieser Server kann die Seiten nicht zeigen. Lade das PDF herunter, um das Fax zu lesen.';

  @override
  String get faxNone => 'Noch keine Faxe.';

  @override
  String get faxNoneFound => 'Kein Fax passt.';

  @override
  String get faxNote => 'Notiz auf dem Deckblatt';

  @override
  String get faxNotePlaceholder => 'Eine Notiz für den Empfänger';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'Das Fax an $name wurde nicht gesendet. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'Das Fax an $name ist raus.';
  }

  @override
  String faxPage(String page) {
    return 'Seite $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Seite $page von $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count Seite';
  }

  @override
  String faxPagesOther(String count) {
    return '$count Seiten';
  }

  @override
  String get faxPagesStrip => 'Seiten';

  @override
  String get faxPhotos => 'Fotos';

  @override
  String get faxPreview => 'Seiten, wie der Empfänger sie bekommt';

  @override
  String get faxPreviewEmpty => 'Füg ein Dokument oder das Deckblatt hinzu, um die Seiten zu sehen.';

  @override
  String get faxPreviewLoading => 'Seiten werden vorbereitet';

  @override
  String get faxPreviewTo => 'Gib eine Faxnummer oder einen Namen ein.';

  @override
  String get faxPrint => 'Drucken';

  @override
  String get faxPrintAgain => 'Noch einmal drucken';

  @override
  String faxPrintCancelled(String printer) {
    return 'Nicht gedruckt: $printer wurde entfernt.';
  }

  @override
  String get faxPrintElsewhere => 'Auf anderem Drucker drucken';

  @override
  String get faxPrintElsewhereNone => 'Kein anderer Drucker ist bereit.';

  @override
  String faxPrintFailed(String printer) {
    return 'Nicht gedruckt auf $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Gedruckt auf $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Druckt auf $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Vielleicht schon auf $printer gedruckt. Sieh dort nach, bevor du es noch einmal druckst.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Wartet auf $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Verwerfen';

  @override
  String get faxPrintoutsDiscardMessage =>
      'Die Ausdrucke werden von diesem Computer gelöscht. Drucke sie noch einmal, um sie zu senden.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Wartenden Ausdruck verwerfen?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return '$count wartende Ausdrucke verwerfen?';
  }

  @override
  String get faxPrintoutsJoin => 'Seiten zu diesem Fax hinzufügen';

  @override
  String faxPrintoutsMoreOne(String count) {
    return '$count weiterer Ausdruck wartet';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return '$count weitere Ausdrucke warten';
  }

  @override
  String get faxPrintoutsOpen => 'Öffnen';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count Ausdruck wartet seit $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count Ausdrucke warten seit $time';
  }

  @override
  String get faxProgressConnected => 'Verbunden';

  @override
  String get faxProgressDialling => 'Wählt';

  @override
  String faxProgressFailed(String reason) {
    return 'Nicht gesendet. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Nicht empfangen. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Empfängt Seite $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, neuer Versuch um $time ($attempt von $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Sendet Seite $page von $pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Sendet Seite $page von $pages';
  }

  @override
  String get faxProgressWaiting => 'Wartet auf das Senden';

  @override
  String get faxReasonBusy => 'Besetzt';

  @override
  String get faxReasonCallLimit => 'Anruflimit erreicht';

  @override
  String get faxReasonFailed => 'Fehlgeschlagen';

  @override
  String get faxReasonFaxFailed => 'Die Faxgeräte haben sich nicht verstanden';

  @override
  String get faxReasonHungUp => 'Die Gegenseite hat aufgelegt';

  @override
  String get faxReasonNoAnswer => 'Keine Antwort';

  @override
  String get faxReasonTimeout => 'Hat zu lange gedauert';

  @override
  String get faxReasonTrunksFailed => 'Keine Leitung frei';

  @override
  String get faxReasonUnavailable => 'Nicht erreichbar';

  @override
  String get faxReceived => 'empfangen';

  @override
  String get faxRefuseCorrupt =>
      'Eine Datei lässt sich nicht lesen. Öffne sie, speichere sie neu als PDF und füg sie noch mal hinzu.';

  @override
  String get faxRefuseFailed => 'Das Fax lässt sich gerade nicht vorbereiten. Versuch es gleich noch mal.';

  @override
  String get faxRefuseNoExtension =>
      'Zum Faxen brauchst du eine Nebenstelle. Frag eine Administratorin oder einen Administrator danach.';

  @override
  String get faxRefuseNumber => 'Das ist keine Faxnummer. Prüf sie und gib sie noch mal ein.';

  @override
  String get faxRefusePdf =>
      'Dieser Server kann keine PDF-Dateien lesen. Füg die Seiten als Bilder hinzu oder frag eine Administratorin oder einen Administrator nach poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'Die Dateien sind größer als $size. Lass einige weg oder scanne sie mit geringerer Auflösung.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Ein Fax hat höchstens $pages Seiten. Lass Seiten weg oder sende zwei Faxe.';
  }

  @override
  String get faxRefuseUnsupported =>
      'Diese Datei ist kein PDF und kein Bild. Speichere sie als PDF und füg sie noch mal hinzu.';

  @override
  String get faxRetried => 'Das Fax wird noch mal gesendet.';

  @override
  String get faxScan => 'Scannen';

  @override
  String get faxScanAgain => 'Neu aufnehmen';

  @override
  String get faxScanCrop => 'Zieh die Ecken an die Kanten der Seite.';

  @override
  String faxScanName(String page) {
    return 'Scan $page';
  }

  @override
  String get faxScanUse => 'Seite übernehmen';

  @override
  String get faxSearch => 'Faxe durchsuchen';

  @override
  String get faxSearchPlaceholder => 'Name, Nummer oder Betreff';

  @override
  String get faxSend => 'Fax senden';

  @override
  String get faxSendAgain => 'Noch mal senden';

  @override
  String get faxSendNow => 'Senden';

  @override
  String faxSendPagesOne(String count) {
    return '$count Seite senden';
  }

  @override
  String faxSendPagesOther(String count) {
    return '$count Seiten senden';
  }

  @override
  String get faxSent => 'gesendet';

  @override
  String get faxShare => 'PDF teilen';

  @override
  String get faxStageDone => 'Fertig';

  @override
  String get faxStatusCancelled => 'Abgebrochen';

  @override
  String get faxStop => 'Fax stoppen';

  @override
  String get faxSwitch => 'Mailbox oder Fax';

  @override
  String faxTabNew(String count) {
    return 'Mailbox und Fax, $count neu';
  }

  @override
  String get faxTo => 'An';

  @override
  String get faxToChange => 'Anderen Empfänger wählen';

  @override
  String get faxToPlaceholder => 'Faxnummer oder Name';

  @override
  String get faxUnknownNumber => 'Unbekannte Nummer';

  @override
  String get faxUnread => 'ungelesen';

  @override
  String forwardActiveAll(String number) {
    return 'Alle Anrufe gehen an $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Anrufe bei Besetzt gehen an $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Nicht angenommene Anrufe gehen an $number';
  }

  @override
  String get forwardTurnOff => 'Ausschalten';

  @override
  String forwardingAllCallers(String when) {
    return '$when: alle Anrufer';
  }

  @override
  String get forwardingAllCallersShort => 'Alle Anrufer';

  @override
  String get forwardingBoxUnknown => 'Eine Mailbox, die du nicht siehst';

  @override
  String get forwardingBusyNow => 'Besetzt';

  @override
  String get forwardingCallerPattern => 'Anrufer';

  @override
  String get forwardingCallerPatternHint =>
      'Eine Rufnummer, eine Nebenstelle, anonymous, oder Ziffern mit * am Anfang oder Ende. Leer für alle Anrufer.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Anrufer: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'Die Weiterleitung wurde inzwischen geändert. Hier steht jetzt der aktuelle Stand; nimm deine Änderung noch einmal vor.';

  @override
  String get forwardingChooseBox => 'Mailbox wählen';

  @override
  String get forwardingChooseExtension => 'Nebenstelle wählen';

  @override
  String get forwardingColDays => 'Tage';

  @override
  String get forwardingDaysEvery => 'Jeden Tag';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, $from bis $to';
  }

  @override
  String get forwardingDaysWeekdays => 'Montag bis Freitag';

  @override
  String get forwardingDaysWeekend => 'Wochenende';

  @override
  String get forwardingDid => 'Angerufene Nummer';

  @override
  String get forwardingDidHint => 'Nur Anrufe an diese Nummer. Leer für jeden Anruf.';

  @override
  String forwardingDidLine(String number) {
    return 'An $number';
  }

  @override
  String get forwardingDndNote =>
      'Bitte nicht stören lässt kein Gerät klingeln. Anrufe gehen dorthin, wo die Regeln unten es sagen, oder enden. Bis eine Stunde nach einem Notruf klingeln Anrufe von außen trotzdem, weil die Leitstelle zurückrufen könnte.';

  @override
  String get forwardingDuration => 'Wie lange';

  @override
  String get forwardingDurationHint => 'Danach geht der Status zurück auf den vorherigen.';

  @override
  String get forwardingDurationNone => 'Bis ich ihn ändere';

  @override
  String get forwardingExceptionAdd => 'Ausnahme hinzufügen';

  @override
  String get forwardingExceptionAddTitle => 'Ausnahme hinzufügen';

  @override
  String get forwardingExceptionDelete => 'Löschen';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Die Ausnahme $name löschen? Die Anrufe, die sie traf, folgen dann wieder den Statusregeln.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Ausnahme löschen';

  @override
  String get forwardingExceptionDeleted => 'Ausnahme gelöscht.';

  @override
  String get forwardingExceptionDestination => 'Wohin die Anrufe gehen';

  @override
  String get forwardingExceptionEdit => 'Bearbeiten';

  @override
  String get forwardingExceptionEditTitle => 'Ausnahme bearbeiten';

  @override
  String get forwardingExceptionName => 'Name';

  @override
  String get forwardingExceptionNameHint => 'Damit du sie wiederfindest, etwa Büro Hamburg.';

  @override
  String get forwardingExceptionSave => 'Ausnahme speichern';

  @override
  String get forwardingExceptionSaved => 'Ausnahme gespeichert.';

  @override
  String get forwardingExceptionUnnamed => 'Ohne Namen';

  @override
  String get forwardingExceptionsEmpty => 'Keine Ausnahmen. Jeder Anruf folgt den Statusregeln.';

  @override
  String get forwardingExceptionsNote =>
      'Ausnahmen kommen vor den Statusregeln, in dieser Reihenfolge. Die erste, die zu Anrufer, Nummer und Uhrzeit passt, nimmt den Anruf.';

  @override
  String get forwardingExceptionsTitle => 'Ausnahmen';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: Anrufer von außen';
  }

  @override
  String get forwardingFollowHours => 'Status mit den Geschäftszeiten ändern';

  @override
  String get forwardingFollowHoursHint =>
      'Ein von Hand gesetzter Status gilt, bis die Geschäftszeiten das nächste Mal wechseln.';

  @override
  String get forwardingFrom => 'Von';

  @override
  String get forwardingHoursInvalid => 'Gib beide Uhrzeiten ein oder keine, und zwei verschiedene.';

  @override
  String get forwardingHoursNote =>
      'Ohne Tage gilt jeder Tag. Ohne Uhrzeiten gilt der ganze Tag. Die Uhrzeiten gelten in der Zeitzone der Abteilung.';

  @override
  String get forwardingHoursTitle => 'Tage und Uhrzeiten';

  @override
  String get forwardingIgnoreRingGroups => 'Mich bei Anrufen an Gruppen auslassen';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: Anrufer dieser Telefonanlage';
  }

  @override
  String get forwardingLoadFailed => 'Das konnte nicht geladen werden.';

  @override
  String get forwardingMessage => 'Nachricht';

  @override
  String get forwardingMessageHint => 'Andere sehen sie neben deinem Status, etwa Ab 14 Uhr wieder da.';

  @override
  String get forwardingMobileConfirm => 'Anrufe auf dem Handy mit 1 annehmen';

  @override
  String get forwardingMobileConfirmHint =>
      'Das Handy hört einen Ton und nimmt den Anruf mit 1 an. Nimmt die Mailbox des Handys ab, zählt der Anruf als nicht angenommen.';

  @override
  String get forwardingMobileNumber => 'Handynummer';

  @override
  String get forwardingMobileNumberHint =>
      'Die Nummer, die Mein Handy anruft. Der Anruf geht hinaus wie einer, den du wählst, mit deiner Anrufsperre.';

  @override
  String get forwardingMobileTitle => 'Mein Handy';

  @override
  String get forwardingMultipleCalls => 'Weitere Anrufe während eines Gesprächs annehmen';

  @override
  String get forwardingMultipleCallsHint => 'Aus: Während du telefonierst, nehmen neue Anrufe die Regel für besetzt.';

  @override
  String get forwardingNameCustom1 => 'Name des ersten eigenen Status';

  @override
  String get forwardingNameCustom2 => 'Name des zweiten eigenen Status';

  @override
  String get forwardingNamesNote => 'Deine Namen für die zwei eigenen Status. Leer nimmt den Namen der Telefonanlage.';

  @override
  String get forwardingNamesTitle => 'Namen der Status';

  @override
  String get forwardingNoExtension =>
      'Dein Konto hat keine Nebenstelle, also keinen Status und keine Weiterleitung. Frag eine Administratorin oder einen Administrator danach.';

  @override
  String get forwardingOfficeHoursTitle => 'Geschäftszeiten';

  @override
  String get forwardingPickPlace => 'Ziel wählen';

  @override
  String get forwardingPush => 'Die Apps über eingehende Anrufe benachrichtigen';

  @override
  String get forwardingQueues => 'Warteschlangen';

  @override
  String get forwardingQueuesHint =>
      'Was dieser Status mit deinen Warteschlangen-Anmeldungen macht. Abmelden nimmt dich aus deinen Warteschlangen und meldet dich wieder an, sobald du einen Status wählst, der nicht abmeldet.';

  @override
  String get forwardingQueuesKeep => 'So lassen';

  @override
  String get forwardingQueuesLogIn => 'In meinen Warteschlangen anmelden';

  @override
  String get forwardingQueuesLogOut => 'Aus meinen Warteschlangen abmelden';

  @override
  String get forwardingRebound => 'Hier wieder klingeln, wenn dort niemand abnimmt';

  @override
  String get forwardingRingDevices => 'Meine Geräte klingeln lassen';

  @override
  String get forwardingRingDevicesHint => 'Aus schickt jeden Anruf sofort zur Regel für keine Antwort.';

  @override
  String get forwardingRingMobile => 'Mein Handy gleichzeitig klingeln lassen';

  @override
  String get forwardingRingMobileHint => 'Braucht unten eine Handynummer.';

  @override
  String get forwardingRingSeconds => 'Klingelzeit in Sekunden';

  @override
  String get forwardingRingSecondsHint =>
      'Wie lange die Geräte klingeln, bevor ein Anruf als nicht angenommen zählt. 0 nimmt die Klingelzeit der Nebenstelle.';

  @override
  String get forwardingRingSecondsInvalid => 'Die Klingelzeit ist 0 oder 5 bis 600 Sekunden.';

  @override
  String get forwardingRulesNote =>
      'Wähle einen Status und lege fest, wohin seine Anrufe gehen. Anrufer dieser Telefonanlage und Anrufer von außen können an verschiedene Ziele gehen.';

  @override
  String get forwardingRulesTitle => 'Weiterleitung nach Status';

  @override
  String get forwardingSameForAll => 'Gleich für alle Anrufer';

  @override
  String get forwardingSave => 'Weiterleitung speichern';

  @override
  String get forwardingSaveFailed => 'Die Weiterleitung konnte nicht gespeichert werden.';

  @override
  String get forwardingSaved => 'Weiterleitung gespeichert.';

  @override
  String get forwardingSendTo => 'Anrufe senden an';

  @override
  String get forwardingSkipHolidays => 'Nicht an Feiertagen';

  @override
  String get forwardingStatusCustom1 => 'Mittagspause';

  @override
  String get forwardingStatusCustom2 => 'Dienstreise';

  @override
  String get forwardingTargetBusy => 'Besetztzeichen';

  @override
  String get forwardingTargetCallFlow => 'Call Flow';

  @override
  String get forwardingTargetExtension => 'Andere Nebenstelle';

  @override
  String get forwardingTargetExternal => 'Externe Rufnummer';

  @override
  String get forwardingTargetFax => 'Faxpostfach';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'Einer Regel von $status fehlt die Nebenstelle oder die Nummer.';
  }

  @override
  String get forwardingTargetMenu => 'Menü';

  @override
  String get forwardingTargetMissing => 'Wähle eine Nebenstelle oder gib eine Nummer ein.';

  @override
  String get forwardingTargetMyMobile => 'Mein Handy';

  @override
  String get forwardingTargetNone => 'Nirgendwohin, Anruf beenden';

  @override
  String get forwardingTargetQueue => 'Warteschlange';

  @override
  String get forwardingTargetRingGroup => 'Ringgruppe';

  @override
  String get forwardingTargetUnknown => 'Ein Ziel, das du nicht sehen kannst';

  @override
  String get forwardingTargetVoicemail => 'Mailbox';

  @override
  String get forwardingTo => 'Bis';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Bis $at, dann $status';
  }

  @override
  String get forwardingWhenBreak => 'In Pausen';

  @override
  String get forwardingWhenBusy => 'Bei besetzt';

  @override
  String get forwardingWhenBusyHint => 'Wenn du keine weiteren Anrufe annimmst oder einen ablehnst.';

  @override
  String get forwardingWhenClosed => 'Außerhalb der Geschäftszeiten';

  @override
  String get forwardingWhenHoliday => 'An Feiertagen';

  @override
  String get forwardingWhenNoAnswer => 'Wenn niemand antwortet';

  @override
  String get forwardingWhenNoAnswerHint => 'Nach der Klingelzeit, oder sofort, wenn kein Gerät klingelt.';

  @override
  String get forwardingWhenOpen => 'Während der Geschäftszeiten';

  @override
  String get forwardingWhenTimes => 'An Tagen und zu Uhrzeiten';

  @override
  String get forwardingWhenUnregistered => 'Wenn kein Gerät angemeldet ist';

  @override
  String get forwardingWhenUnregisteredHint =>
      'Wenn keines deiner Telefone, keine App und kein Web-Telefon angemeldet ist.';

  @override
  String get hold => 'Halten';

  @override
  String get keypad => 'Tastenfeld';

  @override
  String get knockAdmit => 'Hereinlassen';

  @override
  String knockCount(String count) {
    return 'Wartend: $count';
  }

  @override
  String get knockDeny => 'Ablehnen';

  @override
  String get knockFailed => 'Das hat nicht geklappt. Versuche es noch einmal.';

  @override
  String get knockJoin => 'Beitreten';

  @override
  String knockMore(String count) {
    return '$count weitere warten';
  }

  @override
  String get knockNone => 'Gerade wartet niemand';

  @override
  String get knockNotice => 'Jemand wartet auf dein Meeting';

  @override
  String get knockPersonal => 'Persönlicher Raum';

  @override
  String get knockTitle => 'Wer auf deine Meetings wartet';

  @override
  String get microphone => 'Mikrofon';

  @override
  String get mute => 'Stumm';

  @override
  String get password => 'Passwort';

  @override
  String get phoneDeviceDisabled =>
      'Dieses Gerät ist für Anrufe ausgeschaltet. Bitte einen Administrator, es einzuschalten.';

  @override
  String get phoneDeviceRemoved =>
      'Dieses Gerät wurde entfernt. Verbinde dich erneut, um hier anzurufen und Anrufe anzunehmen.';

  @override
  String get phoneNoCalls => 'Auf diesem Gerät gehen gerade keine Anrufe.';

  @override
  String get phoneReplaced => 'Das Telefon wurde in einer anderen Kopie dieser App geöffnet.';

  @override
  String get phoneServerRefused => 'Der Server hat dieses Gerät nicht angenommen.';

  @override
  String get phoneSetupCopy => 'Link kopieren';

  @override
  String get phoneSetupExpired => 'Der Einrichtungslink ist abgelaufen.';

  @override
  String get phoneSetupHide => 'Ausblenden';

  @override
  String get phoneSetupLink => 'Link zum Einrichten der Handy-App';

  @override
  String get phoneSetupQr => 'QR-Code zum Einrichten der Handy-App';

  @override
  String get phoneSetupReplace => 'Ersetzen';

  @override
  String get phoneSetupScan =>
      'Scanne diesen Code in der NeoPBX-App. Der Link funktioniert einmal und läuft nach fünf Minuten ab.';

  @override
  String get phoneSetupShow => 'QR-Code anzeigen';

  @override
  String get phoneSetupTitle => 'Handy-App einrichten';

  @override
  String get phoneSignInUnreadable =>
      'Die App kann die gespeicherte Anmeldung nicht lesen. Entsperre den Schlüsselbund oder melde dich neu an.';

  @override
  String get pushCheckBattery => 'Akkusparen kann Anrufe vom Klingeln abhalten, wenn NeoPBX im Hintergrund ist.';

  @override
  String get pushCheckDoNotDisturb =>
      'Nicht stören hält Anrufe zurück. Lass Anrufe von allen durch, damit sie klingeln.';

  @override
  String get pushCheckFullScreen => 'Anrufe können den Bildschirm nicht füllen, wenn das Telefon gesperrt ist.';

  @override
  String get pushCheckMicrophone => 'Das Mikrofon ist für NeoPBX aus. Die andere Seite hört dich nicht.';

  @override
  String get pushCheckNotifications =>
      'Mitteilungen sind für NeoPBX aus. Bei geschlossener App erscheinen Anrufe vielleicht nicht.';

  @override
  String get pushChecksOk => 'Nichts auf diesem Telefon hält Anrufe vom Klingeln ab.';

  @override
  String get pushChecksText => 'Prüfe, ob Anrufe dieses Telefon erreichen, wenn NeoPBX geschlossen ist.';

  @override
  String get pushChecksTitle => 'Anrufe bei geschlossener App';

  @override
  String get pushEndedOffline => 'Der Anruf endete, während dieses Telefon offline war.';

  @override
  String get pushNewFax => 'Neues Fax';

  @override
  String get pushNewVoicemail => 'Neue Mailbox-Nachricht';

  @override
  String get pushOnlyWhileOpen =>
      'Diese Version hat keinen Push-Dienst, daher kommen Anrufe nur an, während NeoPBX geöffnet ist.';

  @override
  String get pushProvisionalCaller => 'NeoPBX-Anruf';

  @override
  String get pushTestButton => 'Testanruf an dieses Telefon senden';

  @override
  String get pushTestCallName => 'NeoPBX-Testanruf';

  @override
  String get pushTestLost =>
      'Der Testanruf hat die Telefonanlage verlassen, dieses Telefon aber nicht erreicht. Prüfe die Punkte oben.';

  @override
  String get pushTestRang => 'Der Testanruf hat auf diesem Telefon geklingelt.';

  @override
  String get pushTestRefused =>
      'Der Push-Dienst hat den Testanruf abgelehnt. Frag eine Administratorin oder einen Administrator, das Push-Relay zu prüfen.';

  @override
  String get pushTestSent => 'Schließe jetzt die App oder sperre das Telefon. Der Testanruf klingelt in 10 Sekunden.';

  @override
  String get pushTestUnknown => 'Die Telefonanlage kann nicht sagen, was aus dem Testanruf wurde.';

  @override
  String get pushTestWaiting => 'Der Testanruf ist unterwegs.';

  @override
  String get queuesActionFailed => 'Das hat nicht geklappt. Versuch es noch einmal.';

  @override
  String get queuesEndBreak => 'Pause beenden';

  @override
  String get queuesLogInAll => 'Überall anmelden';

  @override
  String get queuesLogOutAll => 'Überall abmelden';

  @override
  String get queuesLoggedIn => 'Angemeldet';

  @override
  String queuesLoggedInTo(String name) {
    return 'In $name angemeldet';
  }

  @override
  String get queuesMineFailed => 'Deine Warteschlangen konnten nicht geladen werden.';

  @override
  String get queuesOnBreakSince => 'In Pause seit';

  @override
  String get queuesStateAvailable => 'Frei';

  @override
  String get queuesStateBusy => 'Im Gespräch';

  @override
  String get queuesStateLoggedOut => 'Abgemeldet';

  @override
  String get queuesStateOnBreak => 'In Pause';

  @override
  String get queuesStateRinging => 'Klingelt';

  @override
  String get queuesStateWrapUp => 'Nachbearbeitung';

  @override
  String get queuesTakeBreak => 'Pause machen';

  @override
  String get queuesTitle => 'Meine Warteschlangen';

  @override
  String get readOnlyPage => 'Du kannst diese Seite ansehen, aber nicht ändern.';

  @override
  String get recentAddContact => 'Zu Kontakten hinzufügen';

  @override
  String get recentAll => 'Alle';

  @override
  String get recentCallBack => 'Zurückrufen';

  @override
  String get recentContactsDenied =>
      'Erlaube Kontakte in den Einstellungen des Telefons, um diese Nummer zu speichern.';

  @override
  String get recentCopyNumber => 'Nummer kopieren';

  @override
  String get recentDetailFailed => 'Die Details des Anrufs konnten nicht geladen werden.';

  @override
  String get recentEarpiece => 'Hörer';

  @override
  String get recentElsewhere => 'Von jemand anderem angenommen';

  @override
  String get recentEmptyIncoming => 'Keine eingehenden Anrufe.';

  @override
  String get recentEmptyMissed => 'Keine verpassten Anrufe.';

  @override
  String get recentEmptyOutgoing => 'Keine ausgehenden Anrufe.';

  @override
  String get recentEmptyText => 'Anrufe, die du auf einem deiner Geräte führst oder annimmst, erscheinen hier.';

  @override
  String get recentEmptyTitle => 'Noch keine Anrufe';

  @override
  String get recentFactCall => 'Anruf';

  @override
  String get recentFactDevice => 'Gerät';

  @override
  String get recentFactLength => 'Länge';

  @override
  String get recentFactLine => 'Leitung';

  @override
  String get recentFactQuality => 'Qualität';

  @override
  String get recentFactQueue => 'Warteschlange';

  @override
  String get recentFactWhen => 'Wann';

  @override
  String get recentHelpLine => 'Hilfetelefon';

  @override
  String get recentHiddenNumber => 'Unterdrückte Nummer';

  @override
  String get recentIncoming => 'Eingehend';

  @override
  String get recentLoadFailed => 'Die Anrufe konnten nicht geladen werden.';

  @override
  String get recentLoadMore => 'Mehr laden';

  @override
  String get recentMissed => 'Verpasst';

  @override
  String get recentMissedAsFax => 'Verpasster Anruf, klang wie ein Faxgerät';

  @override
  String get recentNoExtension => 'Dein Konto hat noch keine Nebenstelle.';

  @override
  String get recentOpenDialPad => 'Wähltastatur öffnen';

  @override
  String get recentOutgoing => 'Ausgehend';

  @override
  String get recentPause => 'Pause';

  @override
  String get recentPlay => 'Abspielen';

  @override
  String get recentPlayerFailed => 'Der Ton ließ sich nicht abspielen.';

  @override
  String get recentPosition => 'Position';

  @override
  String get recentRecordingForbidden => 'Du darfst auf diesem Server keine Aufnahmen anhören.';

  @override
  String get recentRecordingProcessing => 'Die Aufnahme wird vorbereitet.';

  @override
  String get recentRecordingTitle => 'Aufzeichnung';

  @override
  String get recentSavedContact => 'In Kontakten gespeichert';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Sprecher $channel';
  }

  @override
  String get recentSummaryTitle => 'Zusammenfassung';

  @override
  String get recentTranscribe => 'Transkribieren';

  @override
  String get recentTranscriptLoadFailed => 'Das Transkript konnte nicht geladen werden.';

  @override
  String get recentTranscriptNone => 'Es gibt kein Transkript.';

  @override
  String get recentTranscriptPending => 'Das Transkript wird erstellt.';

  @override
  String get recentTranscriptSilent => 'Darin hat niemand gesprochen.';

  @override
  String get recentTranscriptTitle => 'Transkript';

  @override
  String get record => 'Aufnehmen';

  @override
  String get recordingsActionFailed => 'Das hat nicht geklappt. Versuch es noch einmal.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from an $to';
  }

  @override
  String get recordingsDelete => 'Löschen';

  @override
  String get recordingsDeleteConfirm =>
      'Die Aufzeichnung wird auf dem Server und im Archiv gelöscht. Das lässt sich nicht rückgängig machen.';

  @override
  String get recordingsDeleteTitle => 'Diese Aufzeichnung löschen?';

  @override
  String get recordingsEmpty => 'Noch kein Gespräch wurde aufgezeichnet.';

  @override
  String get recordingsLoadFailed => 'Die Aufzeichnungen ließen sich nicht laden.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: nicht aufgezeichnet';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: ab $from nicht aufgezeichnet';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: von $from bis $to nicht aufgezeichnet';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: bis $to nicht aufgezeichnet';
  }

  @override
  String get recordingsNotPlayable => 'Diese Aufzeichnung hat keine Datei zum Abspielen.';

  @override
  String get recordingsTitle => 'Aufzeichnungen';

  @override
  String get recoveryCode => 'Wiederherstellungscode';

  @override
  String get refresh => 'Aktualisieren';

  @override
  String get retry => 'Erneut versuchen';

  @override
  String get save => 'Speichern';

  @override
  String get sessionsAppHeading => 'App-Sitzungen';

  @override
  String get sessionsBrowserHeading => 'Browsersitzungen';

  @override
  String get sessionsBrowserWebOnly => 'Browsersitzungen lassen sich nur in der Webkonsole ansehen und beenden.';

  @override
  String get sessionsEmpty => 'Keine Sitzungen.';

  @override
  String get sessionsEnd => 'Beenden';

  @override
  String get sessionsEndFailed => 'Die Sitzung konnte nicht beendet werden.';

  @override
  String get sessionsEndThisPhone =>
      'Dieses Telefon wird von dieser Telefonanlage abgemeldet. Du kannst dich später wieder anmelden.';

  @override
  String sessionsLastSeen(String time) {
    return 'Zuletzt aktiv: $time';
  }

  @override
  String get sessionsLoadFailed => 'Die Sitzungen konnten nicht geladen werden.';

  @override
  String get sessionsOwnNote => 'Wo dein Konto gerade angemeldet ist.';

  @override
  String get sessionsSignOutEverywhere => 'Überall abmelden…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Jede Sitzung deines Kontos endet, auch diese. Danach meldest du dich neu an.';

  @override
  String sessionsStartedAt(String date) {
    return 'Angemeldet $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Angemeldet $date von $ip';
  }

  @override
  String get sessionsTitle => 'Sitzungen';

  @override
  String get sessionsUnknownDevice => 'Unbekannter Browser';

  @override
  String get settingsAbout => 'Über die App';

  @override
  String get settingsAllowNotifications => 'Benachrichtigungen erlauben';

  @override
  String get settingsAppLock => 'App-Sperre';

  @override
  String get settingsAppLock15m => '15 Minuten';

  @override
  String get settingsAppLock1m => '1 Minute';

  @override
  String get settingsAppLock30m => '30 Minuten';

  @override
  String get settingsAppLock5m => '5 Minuten';

  @override
  String get settingsAppLockAfter => 'Sperren nach';

  @override
  String get settingsAppLockHint =>
      'Sperrt das Öffnen der App mit Fingerabdruck, Gesichtserkennung oder der Displaysperre des Telefons und verbirgt Inhalte im App-Umschalter. Eingehende Anrufe und Benachrichtigungen erscheinen weiter.';

  @override
  String get settingsAppLockImmediately => 'Sofort';

  @override
  String get settingsAppLockUnavailable =>
      'Richte zuerst Fingerabdruck, Gesichtserkennung oder eine Displaysperre in den Telefoneinstellungen ein.';

  @override
  String get settingsAppLockedReason => 'NeoPBX entsperren';

  @override
  String get settingsAppLockedTitle => 'NeoPBX ist gesperrt';

  @override
  String get settingsAppUnlock => 'Entsperren';

  @override
  String get settingsAppearance => 'Darstellung';

  @override
  String get settingsCallWaiting => 'Anklopfen';

  @override
  String get settingsCalls => 'Anrufe';

  @override
  String get settingsClose => 'Einstellungen schließen';

  @override
  String get settingsDefaultRoute => 'Standard-Audioweg';

  @override
  String get settingsDeviceOffline => 'Offline';

  @override
  String get settingsDeviceOnline => 'Online';

  @override
  String get settingsDevicesEmpty => 'Keine registrierten Geräte.';

  @override
  String get settingsDevicesHeading => 'Registrierte Geräte';

  @override
  String get settingsDevicesNoPermission => 'Nur Administratoren können die Geräte dieser Telefonanlage anzeigen.';

  @override
  String get settingsDiagnostics => 'Diagnosedaten speichern';

  @override
  String get settingsDiagnosticsFailed => 'Die Diagnosedatei konnte nicht gespeichert werden.';

  @override
  String get settingsDiagnosticsHint => 'Schreibt eine Datei ohne Token, Rufnummern oder Namen.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Diagnosedaten unter $path gespeichert.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Ging ein Anruf schief, speichere das gleich danach und schick die Datei an die Person, die eure Telefonanlage betreut.';

  @override
  String get settingsForwarding => 'Weiterleitung';

  @override
  String get settingsForwardingTitle => 'Status und Weiterleitung';

  @override
  String get settingsGallery => 'Komponentengalerie';

  @override
  String get settingsInputLevel => 'Eingangspegel';

  @override
  String get settingsLanguage => 'Sprache';

  @override
  String get settingsLicences => 'Lizenzen';

  @override
  String get settingsLicencesNotices => 'Hinweise zu Drittanbietern';

  @override
  String get settingsLicencesPackages => 'Pakete';

  @override
  String get settingsMoveDown => 'Nach unten';

  @override
  String get settingsMoveUp => 'Nach oben';

  @override
  String get settingsNoiseDefault => 'Rauschunterdrückung standardmäßig an';

  @override
  String get settingsNotifications => 'Benachrichtigungen';

  @override
  String get settingsNotifyCalls => 'Eingehende Anrufe';

  @override
  String get settingsNotifyFax => 'Faxe';

  @override
  String get settingsNotifyHidePreview => 'Absender und Nachrichtentext ausblenden';

  @override
  String get settingsNotifyHidePreviewHint => 'Zeigt nur NeoPBX und Neue Nachricht, ohne Direktantwort.';

  @override
  String get settingsNotifyMeetings => 'Meetings';

  @override
  String get settingsNotifyMessages => 'Nachrichten';

  @override
  String get settingsNotifyMissed => 'Verpasste Anrufe';

  @override
  String get settingsNotifyOngoing => 'Laufende Anrufe';

  @override
  String get settingsNotifyPermissionOff => 'Benachrichtigungen sind in den Telefoneinstellungen aus.';

  @override
  String get settingsNotifyVoicemail => 'Mailbox';

  @override
  String get settingsOpenPhoneSettings => 'Telefoneinstellungen öffnen';

  @override
  String get settingsPermissionDefault => 'Noch nicht gefragt';

  @override
  String get settingsPermissionDenied => 'Blockiert';

  @override
  String get settingsPermissionGranted => 'Erlaubt';

  @override
  String get settingsPhoneCallList => 'Anrufe in der Anrufliste des Telefons zeigen';

  @override
  String get settingsPhoneSystemActive => 'Wählfeld ruft über diese Anlage an';

  @override
  String get settingsPhoneSystemName => 'Name auf diesem Telefon';

  @override
  String get settingsPhoneSystemRename => 'Umbenennen';

  @override
  String get settingsPhoneSystemRenameTitle => 'Telefonanlage umbenennen';

  @override
  String get settingsPlayTone => 'Klingelton abspielen';

  @override
  String get settingsRemove => 'Von diesem Telefon entfernen';

  @override
  String get settingsRemoveEmergency => 'Ein Notruf läuft. Leg zuerst auf.';

  @override
  String get settingsRemoveText =>
      'Die App meldet sich ab und vergisst diese Telefonanlage. Du kannst sie später wieder hinzufügen.';

  @override
  String settingsRemoveTitle(String name) {
    return '$name entfernen?';
  }

  @override
  String get settingsRingTone => 'Klingelton';

  @override
  String get settingsRingToneSystem => 'Standard des Telefons';

  @override
  String get settingsRouteBluetooth => 'Bluetooth oder Headset';

  @override
  String get settingsRouteEarpiece => 'Telefon';

  @override
  String get settingsRouteSpeaker => 'Lautsprecher';

  @override
  String get settingsRunSetup => 'Einrichtung erneut starten';

  @override
  String get settingsSameAsPhone => 'Wie das Telefon';

  @override
  String get settingsSecurity => 'Sicherheit';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: Server $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: Version nicht verfügbar';
  }

  @override
  String get settingsSessionsAndDevices => 'Sitzungen und Geräte';

  @override
  String get settingsSessionsThisPhone => 'Dieses Telefon';

  @override
  String get settingsSignInAgain => 'Erneut anmelden';

  @override
  String get settingsSignOutAfterCall => 'Meldet sich ab, wenn der Anruf endet.';

  @override
  String get settingsSignOutNotDeleted =>
      'Abgemeldet. Die gespeicherte Anmeldung ließ sich auf diesem Gerät noch nicht löschen. NeoPBX versucht es erneut.';

  @override
  String get settingsSignOutPhone => 'Auf diesem Telefon abmelden';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Du erhältst auf diesem Telefon keine Anrufe von $name mehr, bis du dich wieder anmeldest.';
  }

  @override
  String get settingsSmartPaste => 'Intelligentes Einfügen';

  @override
  String get settingsSmartPasteHint =>
      'Anrufen oder Einfügen anbieten, wenn eine Telefonnummer in der Zwischenablage liegt.';

  @override
  String get settingsStaySignedIn => 'Angemeldet bleiben';

  @override
  String get settingsStopTest => 'Stopp';

  @override
  String get settingsTestMic => 'Mikrofon testen';

  @override
  String get settingsTestSpeaker => 'Testton abspielen';

  @override
  String get settingsTitle => 'Einstellungen';

  @override
  String get settingsToneBright => 'Hell';

  @override
  String get settingsToneChord => 'Akkord';

  @override
  String get settingsToneClassic => 'Klassisch';

  @override
  String get settingsToneSoft => 'Sanft';

  @override
  String settingsVersion(String version) {
    return 'Version $version';
  }

  @override
  String get settingsVibration => 'Vibration';

  @override
  String get setupAudioText => 'Sag etwas. Der Balken bewegt sich, wenn dich das Mikrofon hört.';

  @override
  String get setupAudioTitle => 'Teste dein Audio';

  @override
  String get setupMicAllow => 'Mikrofon erlauben';

  @override
  String get setupMicAllowed => 'Mikrofon ist erlaubt.';

  @override
  String get setupMicText => 'NeoPBX braucht das Mikrofon für Anrufe. Ton wird nur während eines Anrufs gesendet.';

  @override
  String get setupNotificationsAllowed => 'Benachrichtigungen sind erlaubt.';

  @override
  String get setupNotificationsText =>
      'NeoPBX nutzt Benachrichtigungen für eingehende Anrufe, Nachrichten und Mailbox.';

  @override
  String get setupPlayTestSound => 'Testton abspielen';

  @override
  String get setupSkip => 'Überspringen';

  @override
  String get setupStart => 'Starten';

  @override
  String setupStep(String current, String total) {
    return 'Schritt $current von $total';
  }

  @override
  String get setupSystemText =>
      'Anrufe vom Wählfeld gehen über diese Telefonanlage. Weitere kannst du später in den Einstellungen hinzufügen.';

  @override
  String get setupSystemTitle => 'Wähle deine Telefonanlage';

  @override
  String get signIn => 'Anmelden';

  @override
  String get signInAddressNotAllowed => 'Diese Telefonanlage ist von deiner Adresse aus nicht erreichbar.';

  @override
  String get signInCode => 'Code';

  @override
  String get signInCodeText =>
      'Öffne deine Authenticator-App und gib die sechs Ziffern ein, die sie für diese Telefonanlage zeigt.';

  @override
  String get signInCodeTitle => 'Code eingeben';

  @override
  String get signInEnrolAccountNote =>
      'Prüfe vor dem Fortfahren, ob du dieser Telefonanlage vertraust. Dieses Telefon wird bei dem Konto angemeldet, das den Code erstellt hat.';

  @override
  String get signInEnrolCameraDenied =>
      'Erlaube den Kamerazugriff in den Telefoneinstellungen, um einen QR-Code zu scannen, oder importiere stattdessen eine Einrichtungsdatei.';

  @override
  String get signInEnrolCameraUnavailable =>
      'Auf diesem Gerät ist keine Kamera verfügbar. Importiere stattdessen eine Einrichtungsdatei.';

  @override
  String get signInEnrolConfirm => 'Bei dieser Telefonanlage anmelden';

  @override
  String get signInEnrolExpired =>
      'Dieser Einrichtungscode ist abgelaufen oder wurde bereits verwendet. Erstelle in der Webkonsole einen neuen und versuche es erneut.';

  @override
  String get signInEnrolInvalid => 'Dieser Einrichtungscode oder diese Datei ist ungültig.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Auf diesem Telefon ist bereits $account an dieser Telefonanlage angemeldet. Wenn du fortfährst, wird diese Anmeldung ersetzt.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Telefonanlage: $host';
  }

  @override
  String get signInEnrolTitle => 'Einrichtung bestätigen';

  @override
  String get signInErrorUnknown => 'Etwas ist schiefgegangen. Versuch es noch einmal.';

  @override
  String get signInImportFile => 'Einrichtungsdatei importieren';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Konto: $name ($username)';
  }

  @override
  String get signInInviteInvalid =>
      'Dieser Code funktioniert nicht. Bitte die Person, die ihn dir gegeben hat, um einen neuen.';

  @override
  String get signInInviteNeedsBrowser =>
      'Diese Telefonanlage verlangt einen zweiten Faktor, den diese App nicht einrichten kann. Öffne den Link in einem Browser, wähle dort dein Passwort und melde dich dann hier an.';

  @override
  String get signInInviteNote =>
      'Mach nur weiter, wenn das du bist und du dieser Telefonanlage vertraust. Danach wählst du, wie du dich anmeldest.';

  @override
  String get signInInviteTitle => 'Deine Einladung';

  @override
  String get signInMustEnrol =>
      'Deine Telefonanlage verlangt zuerst einen zweiten Faktor. Richte ihn in der Webkonsole ein und melde dich dann hier an.';

  @override
  String get signInNoKeyring =>
      'Dieser Computer hat keinen Schlüsselbund, der deine Anmeldung sicher aufbewahrt. Richte GNOME Keyring oder KWallet ein und versuche es noch einmal.';

  @override
  String get signInNoMethods => 'Diese Telefonanlage bietet keine Anmeldeart für diese App an.';

  @override
  String get signInOtherAddress => 'Andere Adresse verwenden';

  @override
  String get signInPasskey => 'Mit Passkey anmelden';

  @override
  String get signInPasskeyFailed => 'Die Anmeldung mit dem Passkey hat nicht funktioniert.';

  @override
  String get signInPasskeyNone => 'Auf diesem Telefon wurde kein Passkey für diese Telefonanlage gefunden.';

  @override
  String signInPresetServer(String host) {
    return 'Deine Administration hat diesen Server festgelegt: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Mit $name anmelden';
  }

  @override
  String signInProviderFailed(String name) {
    return 'Die Anmeldung über $name wurde nicht abgeschlossen.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Diese Telefonanlage kann die App noch nicht über $name anmelden. Melde dich mit deinem Passwort an oder frag deinen Administrator.';
  }

  @override
  String get signInRecoverySaved => 'Ich habe sie gespeichert';

  @override
  String get signInRecoveryText =>
      'Jeder Code meldet dich einmal an, wenn du dieses Telefon verlierst. Bewahre sie sicher auf. Du siehst sie nur jetzt.';

  @override
  String get signInRecoveryTitle => 'Speichere deine Wiederherstellungscodes';

  @override
  String get signInScanQr => 'QR-Code scannen';

  @override
  String get signInSessionAfterCall => 'Deine Sitzung ist beendet. Melde dich nach diesem Anruf wieder an.';

  @override
  String get signInSessionEnded => 'Deine Sitzung wurde auf dem Server beendet, melde dich bitte neu an.';

  @override
  String get signInSessionMigrated => 'Die Anmeldung in dieser App wurde aktualisiert, melde dich bitte neu an.';

  @override
  String get signInSessionNotSaved =>
      'Die neue Anmeldung konnte auf diesem Gerät nicht gespeichert werden. Entsperre das Gerät oder seinen Schlüsselbund, prüfe seinen Speicher und melde dich dann neu an.';

  @override
  String get signInSessionReused =>
      'Eine ältere Kopie dieser Anmeldung wurde benutzt, deshalb wurde sie zur Sicherheit beendet. Melde dich neu an und sieh unter Sitzungen nach Geräten, die du nicht kennst.';

  @override
  String get signInSessionUnknown => 'Diese Telefonanlage kennt diese Anmeldung nicht mehr. Melde dich neu an.';

  @override
  String get signInSetupNewPassword => 'Neues Passwort';

  @override
  String get signInSetupPasskey => 'Passkey auf diesem Telefon verwenden';

  @override
  String get signInSetupPasswordMismatch => 'Die beiden Passwörter sind verschieden.';

  @override
  String get signInSetupRepeatPassword => 'Passwort wiederholen';

  @override
  String get signInSetupSavePassword => 'Passwort speichern';

  @override
  String get signInSetupText =>
      'Damit meldest du dich ab jetzt an. Niemand sonst erfährt es, auch dein Administrator nicht.';

  @override
  String get signInSetupTitle => 'Wähle, wie du dich anmeldest';

  @override
  String signInTitle(String name) {
    return 'Bei $name anmelden';
  }

  @override
  String get signInUseAppCode => 'Code aus der App verwenden';

  @override
  String get signInUseRecovery => 'Wiederherstellungscode verwenden';

  @override
  String get signOut => 'Abmelden';

  @override
  String get speaker => 'Lautsprecher';

  @override
  String get speechMakeTranscript => 'Transkribieren';

  @override
  String get speechMakeTranscriptAgain => 'Erneut transkribieren';

  @override
  String get speechSummaryPending => 'Die Zusammenfassung wird geschrieben.';

  @override
  String get speechSummaryTitle => 'Zusammenfassung';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Kein Transkript: $reason';
  }

  @override
  String get speechTranscriptPending => 'Das Transkript wird erstellt.';

  @override
  String get speechTranscriptSilent => 'Darin hat niemand gesprochen.';

  @override
  String get speechTranscriptTitle => 'Transkript';

  @override
  String get statusActive => 'Aktiv';

  @override
  String get statusAvailable => 'Verfügbar';

  @override
  String get statusAvailableDetail => 'Anrufe klingeln auf all deinen Geräten';

  @override
  String get statusAway => 'Abwesend';

  @override
  String get statusAwayDetail => 'Anrufe klingeln weiter, das Team sieht, dass du abwesend bist';

  @override
  String statusChange(String status) {
    return 'Dein Status: $status. Status ändern';
  }

  @override
  String get statusClear => 'Status zurücksetzen';

  @override
  String get statusCustomTime => 'Zeit wählen';

  @override
  String get statusDnd => 'Bitte nicht stören';

  @override
  String get statusDndDetail => 'Anrufe gehen auf die Mailbox';

  @override
  String get statusDuration1h => '1 Stunde';

  @override
  String get statusDuration2h => '2 Stunden';

  @override
  String get statusDuration30m => '30 Minuten';

  @override
  String get statusDuration4h => '4 Stunden';

  @override
  String get statusDuration8h => '8 Stunden';

  @override
  String get statusNoRingDetail => 'Anrufe klingeln nicht auf deinen Geräten';

  @override
  String get statusRevertTo => 'Danach zurück zu';

  @override
  String get statusSave => 'Speichern';

  @override
  String get statusTitle => 'Dein Status';

  @override
  String statusUntilShort(String time) {
    return 'bis $time';
  }

  @override
  String get stayChannel => 'Verbindung';

  @override
  String get stayConnecting => 'Wird verbunden';

  @override
  String stayMissed(String time) {
    return 'NeoPBX war beendet. Seit $time haben Anrufe nicht geklingelt.';
  }

  @override
  String get stayOffline => 'Anrufe klingeln gerade nicht';

  @override
  String get stayOpenAgain => 'Öffne NeoPBX, damit es sich wieder verbindet.';

  @override
  String get stayReady => 'Bereit für Anrufe';

  @override
  String get staySetting => 'Für Anrufe verbunden bleiben';

  @override
  String get staySettingText =>
      'Diese App hat keinen Push-Dienst. Damit sie auch geschlossen klingelt, bleibt sie verbunden. Das kostet Akku.';

  @override
  String staySystemsAway(String names) {
    return 'Nicht verbunden mit $names';
  }

  @override
  String get stepUpCode => 'Code aus deiner App';

  @override
  String get stepUpCodeHint => 'Oder einer deiner Wiederherstellungscodes.';

  @override
  String get stepUpCodeRequired => 'Gib den Code ein.';

  @override
  String get stepUpConfirm => 'Bestätigen';

  @override
  String get stepUpFailed => 'Passwort oder Code ist falsch.';

  @override
  String get stepUpMessage => 'Diese Änderung braucht noch einmal dein Passwort.';

  @override
  String get stepUpPasskey => 'Passkey verwenden';

  @override
  String get stepUpPasskeyFailed =>
      'Das hat nicht funktioniert. Ein Sicherheitsschlüssel ohne PIN braucht auch dein Passwort.';

  @override
  String get stepUpPassword => 'Dein Passwort';

  @override
  String get stepUpPasswordRequired => 'Gib dein Passwort ein.';

  @override
  String stepUpProvider(String name) {
    return 'Bestätige bei $name, dass du es bist. Das öffnet sich in deinem Browser, danach kommst du zurück in die App.';
  }

  @override
  String get stepUpProviderContinue => 'Weiter';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Kein Browser auf diesem Gerät konnte $name öffnen. Richte einen Browser ein oder schalte ihn ein und versuch es noch einmal.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name hat bestätigt, dass du es bist, aber nicht gesagt, wann du dich angemeldet hast. Deshalb kann NeoPBX die Bestätigung nicht annehmen. Eine Administratorin oder ein Administrator muss $name die Anmeldezeit mitschicken lassen.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name hat dich nicht erneut nach der Anmeldung gefragt und konnte deshalb nicht bestätigen, dass du es bist. Melde dich bei $name ab, dort wieder an und versuche es noch einmal.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Du hast dich bei $name als jemand anderes angemeldet. Melde dich dort mit deinem Konto an und versuche es noch einmal.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name hat nicht bestätigt, dass du es bist. Die Anmeldung dort wurde abgebrochen oder abgelehnt.';
  }

  @override
  String get stepUpProviderSignedOut =>
      'Du wurdest in der Zwischenzeit abgemeldet. Melde dich wieder an und nimm die Änderung noch einmal vor.';

  @override
  String get stepUpProviderTooLate => 'Die Bestätigung hat zu lange gedauert. Versuche es noch einmal.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name ist gerade nicht erreichbar. Versuche es gleich noch einmal.';
  }

  @override
  String get stepUpTitle => 'Bestätige, dass du es bist';

  @override
  String get stop => 'Stopp';

  @override
  String get systemsAdd => 'Telefonanlage hinzufügen';

  @override
  String systemsDetail(String name, String number) {
    return '$name, Nebenstelle $number';
  }

  @override
  String get systemsHeading => 'Telefonanlagen';

  @override
  String get systemsSignedOut => 'Abgemeldet';

  @override
  String get systemsTitle => 'Telefonanlage';

  @override
  String get tabsChat => 'Chat';

  @override
  String get tabsContacts => 'Kontakte';

  @override
  String get tabsFax => 'Fax';

  @override
  String get tabsRecent => 'Letzte';

  @override
  String tabsRecentCount(String count) {
    return 'Letzte ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Letzte, $count verpasst';
  }

  @override
  String get tabsTeam => 'Team';

  @override
  String get tabsVoicemail => 'Mailbox';

  @override
  String get teamAllDepartments => 'Alle Abteilungen';

  @override
  String get teamChatAction => 'Chat';

  @override
  String get teamDepartment => 'Abteilung';

  @override
  String get teamEmptyText => 'Deine Kollegen und ihr Status erscheinen hier.';

  @override
  String get teamEmptyTitle => 'Keine Kollegen da';

  @override
  String get teamEveryone => 'Alle';

  @override
  String teamExtensionLine(String number) {
    return 'Nebenstelle $number';
  }

  @override
  String get teamFavourite => 'Favorit';

  @override
  String get teamFavouriteFailed => 'Der Favorit konnte nicht gespeichert werden. Versuche es erneut.';

  @override
  String get teamFavourites => 'Favoriten';

  @override
  String get teamFavouritesOnly => 'Nur Favoriten anzeigen';

  @override
  String get teamLoadFailed => 'Die Kollegen konnten nicht geladen werden.';

  @override
  String get teamNobodyMatches => 'Niemand im Team passt dazu.';

  @override
  String get teamNumbers => 'Nummern';

  @override
  String get teamPresenceOffline => 'Offline';

  @override
  String get teamPresenceOnCall => 'Im Gespräch';

  @override
  String get teamPresenceOnHold => 'Gehalten';

  @override
  String get teamPresenceRinging => 'Klingelt';

  @override
  String get teamQueueBreak => 'In Pause';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, niemand wartet';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count wartend';
  }

  @override
  String get teamSearch => 'Team durchsuchen';

  @override
  String get teamStatusCustom1 => 'Mittagspause';

  @override
  String get teamStatusCustom2 => 'Dienstreise';

  @override
  String get teamStatusNote => 'Status';

  @override
  String get themeDark => 'Dunkel';

  @override
  String get themeLight => 'Hell';

  @override
  String get today => 'Heute';

  @override
  String get undo => 'Rückgängig';

  @override
  String get updateAllow => 'Android fragt einmal, ob NeoPBX seine eigenen Updates installieren darf.';

  @override
  String get updateAllowButton => 'Erlauben';

  @override
  String get updateBlocked => 'Dieses Telefon lässt das Update nicht zu. Frag deinen Administrator.';

  @override
  String get updateBusy =>
      'Nicht während eines Anrufs oder solange ein Fax unterwegs ist. Versuch es danach noch einmal.';

  @override
  String get updateByAdmin => 'Dein Administrator aktualisiert diese App.';

  @override
  String updateDeveloper(String version) {
    return 'Android hat Version $version nicht angenommen: Google kennt den Entwickler noch nicht. In den Entwickleroptionen des Telefons lassen sich solche Apps erlauben.';
  }

  @override
  String get updateInstall => 'Aktualisieren';

  @override
  String get updateInstallText =>
      'NeoPBX schließt sich kurz. Anrufe klingeln gleich danach wieder, auch bevor du die App öffnest.';

  @override
  String get updateLook => 'Nach Updates suchen';

  @override
  String get updateLooking => 'Suche nach Updates…';

  @override
  String get updateNetwork =>
      'Android konnte das Update nicht prüfen. Verbinde das Telefon mit dem Internet und versuch es noch einmal.';

  @override
  String get updateNoPackage => 'Die neue Version hat kein Paket für dieses Gerät.';

  @override
  String get updateNoSpace => 'Auf diesem Telefon ist nicht genug Platz für das Update.';

  @override
  String get updateOtherApp => 'Die App, die NeoPBX installiert hat, aktualisiert es auch.';

  @override
  String get updateOwnBuild => 'Diese Kopie stammt nicht von NeoPBX und bekommt deshalb keine Updates.';

  @override
  String updateReady(String version) {
    return 'Version $version ist bereit.';
  }

  @override
  String get updateTitle => 'Updates';

  @override
  String get updateUpToDate => 'NeoPBX ist aktuell.';

  @override
  String updateWaitsWifi(String version) {
    return 'Version $version ist da und wird geladen, sobald das Telefon im WLAN ist.';
  }

  @override
  String get updateWifiOnly => 'Nur über WLAN laden';

  @override
  String get username => 'Benutzername';

  @override
  String get voicemailAccessDenied => 'Du darfst diese Mailbox nicht ansehen oder ändern.';

  @override
  String get voicemailActionFailed => 'Das hat nicht geklappt. Versuch es noch einmal.';

  @override
  String get voicemailActiveGreeting => 'Aktive Ansage';

  @override
  String get voicemailAudioFailed => 'Die Aufnahme konnte nicht abgespielt werden. Versuche es erneut.';

  @override
  String get voicemailAudioOutput => 'Audioausgabe';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Audioausgabe: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Aus: Anrufer können keine Nachrichten hinterlassen';

  @override
  String get voicemailBoxPicker => 'Mailbox';

  @override
  String get voicemailCallBack => 'Zurückrufen';

  @override
  String get voicemailChatUnavailable => 'Der Chat mit dieser Person konnte nicht geöffnet werden.';

  @override
  String get voicemailColCaller => 'Anrufer';

  @override
  String get voicemailColLength => 'Länge';

  @override
  String get voicemailColReceived => 'Empfangen';

  @override
  String get voicemailDelete => 'Nachricht löschen';

  @override
  String get voicemailDeletedDone => 'Die Nachricht wurde gelöscht.';

  @override
  String get voicemailDeliveryAttach => 'Eine Mail mit der Aufnahme';

  @override
  String get voicemailDeliveryAttachDelete => 'Eine Mail mit der Aufnahme, danach löschen';

  @override
  String get voicemailDeliveryNone => 'Keine Mail';

  @override
  String get voicemailDeliveryNotify => 'Eine Mail mit Link';

  @override
  String get voicemailEarpiece => 'Hörer';

  @override
  String get voicemailEmptyFiltered => 'Keine Nachricht passt zum Filter.';

  @override
  String get voicemailEmptyText => 'Nachrichten für dich und die Mailboxen, die du abhören darfst, erscheinen hier.';

  @override
  String get voicemailEmptyTitle => 'Keine Nachrichten';

  @override
  String get voicemailFilterAll => 'Alle';

  @override
  String get voicemailFilterHeard => 'Abgehört';

  @override
  String get voicemailFilterNew => 'Neu';

  @override
  String get voicemailForward => 'Weiterleiten';

  @override
  String get voicemailForwardHint => 'Die Mailbox bekommt eine Kopie; diese hier behält die Nachricht.';

  @override
  String get voicemailForwardPick => 'Wähl eine Mailbox';

  @override
  String get voicemailForwardTitle => 'Nachricht weiterleiten';

  @override
  String voicemailForwardedDone(String box) {
    return 'Eine Kopie ging an $box.';
  }

  @override
  String get voicemailGreetingBusy => 'Im Gespräch';

  @override
  String get voicemailGreetingBusyHint => 'Läuft, während du in einem anderen Gespräch bist.';

  @override
  String get voicemailGreetingByPhone => 'Am Telefon aufgenommen';

  @override
  String get voicemailGreetingDefault => 'Standardansage';

  @override
  String get voicemailGreetingDelete => 'Ansage löschen';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Die Ansage $greeting löschen? Dann läuft wieder die Standardansage.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Diese Ansage löschen?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'Die Ansage $greeting wurde gelöscht.';
  }

  @override
  String get voicemailGreetingName => 'Dein Name';

  @override
  String get voicemailGreetingNameHint => 'Wird in der Standardansage statt der Nummer gesagt.';

  @override
  String get voicemailGreetingRecordedState => 'Aufgenommen';

  @override
  String get voicemailGreetingTemporary => 'Vorübergehend';

  @override
  String get voicemailGreetingTemporaryHint =>
      'Läuft statt der anderen, solange sie eingeschaltet ist, etwa im Urlaub.';

  @override
  String get voicemailGreetingUnavailable => 'Nicht erreichbar';

  @override
  String get voicemailGreetingUnavailableHint => 'Läuft, wenn niemand abhebt oder kein Telefon online ist.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'Die Ansage $greeting wurde gespeichert.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Hochgeladen';

  @override
  String get voicemailGreetingsFailed => 'Die Ansagen konnten nicht geladen werden.';

  @override
  String get voicemailGroupAdmin => 'Mailbox';

  @override
  String get voicemailGroupMenu => 'Abhörmenü';

  @override
  String get voicemailGroupMenuDesc => 'Wähl *97 an einem Telefon oder ruf von außen an und gib Mailbox und PIN ein.';

  @override
  String get voicemailGroupTemporary => 'Vorübergehende Ansage';

  @override
  String get voicemailHeadphones => 'Kopfhörer';

  @override
  String get voicemailLanguageDe => 'Deutsch';

  @override
  String get voicemailLanguageDefault => 'Wie die Abteilung';

  @override
  String get voicemailLanguageEn => 'Englisch';

  @override
  String get voicemailListFailed => 'Die Nachrichten konnten nicht geladen werden.';

  @override
  String get voicemailListen => 'Anhören';

  @override
  String get voicemailLoadFailed => 'Deine Mailboxen konnten nicht geladen werden.';

  @override
  String get voicemailLoadMore => 'Mehr anzeigen';

  @override
  String get voicemailLockedUntil => 'Nach falschen PINs gesperrt bis';

  @override
  String get voicemailMailAddressInvalid => 'Gib eine gültige Mailadresse ein oder lass das Feld leer.';

  @override
  String get voicemailMarkHeard => 'Als abgehört markieren';

  @override
  String get voicemailMarkNew => 'Als neu markieren';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX braucht das Mikrofon, um eine Ansage aufzunehmen. Erlaube das Mikrofon für NeoPBX in den Einstellungen des Telefons und versuche es erneut.';

  @override
  String voicemailNewCount(String count) {
    return '$count neu';
  }

  @override
  String get voicemailNoBox => 'Dein Konto hat keine Nebenstelle und damit keine Mailbox.';

  @override
  String get voicemailNoForwardTargets => 'Keine andere Mailbox zum Weiterleiten verfügbar.';

  @override
  String get voicemailPause => 'Pause';

  @override
  String get voicemailPinAgain => 'Dieselbe PIN noch einmal';

  @override
  String get voicemailPinChange => 'PIN ändern…';

  @override
  String get voicemailPinChoose => 'PIN festlegen…';

  @override
  String get voicemailPinInvalid => 'Gib 4 bis 12 Ziffern ein.';

  @override
  String get voicemailPinMismatch => 'Die beiden PINs stimmen nicht überein.';

  @override
  String get voicemailPinNew => 'Neue PIN';

  @override
  String get voicemailPinRules =>
      'Nur Ziffern, mindestens vier. Wiederholte Ziffern, Folgen wie 1234 und die Nummer der Nebenstelle werden abgelehnt.';

  @override
  String get voicemailPinSave => 'PIN speichern';

  @override
  String get voicemailPinSaved => 'Die PIN wurde gespeichert.';

  @override
  String get voicemailPinSetHelp => 'Die Mailbox hat eine PIN.';

  @override
  String get voicemailPinUnsetHelp => 'Ohne PIN öffnet sich die Mailbox nur an ihren eigenen Telefonen.';

  @override
  String get voicemailPlay => 'Abspielen';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Wiedergabegeschwindigkeit: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Neu aufnehmen';

  @override
  String voicemailRecordGreeting(String greeting) {
    return '$greeting aufnehmen';
  }

  @override
  String get voicemailRecording => 'Aufnahme läuft';

  @override
  String get voicemailScrubPosition => 'Position in der Nachricht';

  @override
  String get voicemailSelectMessage => 'Wähle eine Nachricht aus, um zuzuhören und die Abschrift zu lesen.';

  @override
  String get voicemailSetDelivery => 'Mail bei neuen Nachrichten';

  @override
  String get voicemailSetDeliveryHelp => 'Geht an die Adresse unten, sonst an die Adresse des Kontos.';

  @override
  String get voicemailSetEnabled => 'Anrufer können Nachrichten hinterlassen';

  @override
  String get voicemailSetEnabledHelp => 'Aus: Niemand erreicht die Mailbox und die Nachrichtenlampe bleibt dunkel.';

  @override
  String get voicemailSetLanguage => 'Sprache der Ansagen';

  @override
  String get voicemailSetLanguageHelp => 'Was Anrufer und das Abhörmenü hören.';

  @override
  String get voicemailSetLocked => 'Sperre';

  @override
  String get voicemailSetMailAddress => 'Mail-Adresse';

  @override
  String get voicemailSetMailAddressHelp => 'Leer: die Adresse deines Kontos.';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => 'Vor einer Nachricht sagen, wer angerufen hat';

  @override
  String get voicemailSetPlayReceivedAt => 'Sagen, wann eine Nachricht kam';

  @override
  String get voicemailSetSkipPin => 'Keine PIN an meinen eigenen Telefonen';

  @override
  String get voicemailSetSkipPinHelp => '*97 an einem deiner Geräte öffnet die Mailbox sofort.';

  @override
  String get voicemailSetTakeUnanswered => 'Unbeantwortete Anrufe annehmen';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Wenn keine Weiterleitungsregel einen Anruf übernimmt, der nicht angenommen wird, besetzt ist oder kein Telefon findet, landet er hier.';

  @override
  String get voicemailSetTemporary => 'Vorübergehende Ansage abspielen';

  @override
  String get voicemailSetTemporaryHelp => 'Anrufer hören sie statt der anderen Ansagen.';

  @override
  String get voicemailSetTemporaryMissing => 'Nimm zuerst eine vorübergehende Ansage auf oder lade sie hoch.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'Die Einstellungen der Mailbox wurden inzwischen geändert. Hier steht jetzt der aktuelle Stand; nimm deine Änderung noch einmal vor.';

  @override
  String get voicemailSettingsSaved => 'Einstellungen der Mailbox gespeichert.';

  @override
  String get voicemailStateHeard => 'Abgehört';

  @override
  String get voicemailStateNew => 'Neu';

  @override
  String get voicemailTabGreetings => 'Ansagen';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Mailbox, $count neu';
  }

  @override
  String get voicemailTabSettings => 'Einstellungen';

  @override
  String get voicemailUnknownCaller => 'Unbekannter Anrufer';

  @override
  String get voicemailUnlock => 'Sperre aufheben';

  @override
  String get voicemailUnlocked => 'Die Sperre wurde aufgehoben.';

  @override
  String get yesterday => 'Gestern';
}
