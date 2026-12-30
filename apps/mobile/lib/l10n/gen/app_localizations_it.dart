// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Italian (`it`).
class AppLocalizationsIt extends AppLocalizations {
  AppLocalizationsIt([String locale = 'it']) : super(locale);

  @override
  String get addAddress => 'Indirizzo';

  @override
  String get addChecking => 'Verifica dell’indirizzo';

  @override
  String get addErrorAppTooOld => 'Questa app è troppo vecchia per il centralino. Aggiorna l’app e riprova.';

  @override
  String get addErrorCertificate => 'Il certificato di questo indirizzo non è valido, quindi l’app non si collega.';

  @override
  String get addErrorEmpty => 'Digita prima l’indirizzo.';

  @override
  String get addErrorHttp => 'L’app si collega solo tramite https.';

  @override
  String get addErrorInvalid => 'Questo non è un indirizzo. Scrivilo come pbx.example.com.';

  @override
  String get addErrorNetwork => 'L’indirizzo non è raggiungibile. Controllalo e controlla la connessione.';

  @override
  String get addErrorNotNeopbx => 'Nessun NeoPBX risponde a questo indirizzo.';

  @override
  String get addErrorServerTooOld =>
      'Questo centralino è troppo vecchio per l’app. Chiedi all’amministratore di aggiornarlo.';

  @override
  String get addText => 'Digita l’indirizzo del tuo centralino. Il tuo amministratore può dirtelo.';

  @override
  String get answer => 'Rispondi';

  @override
  String get askFirst => 'Chiedi prima';

  @override
  String get audio => 'Audio';

  @override
  String get backToCall => 'Torna alla chiamata';

  @override
  String get barSettings => 'Impostazioni';

  @override
  String barSystem(String name) {
    return 'Centralino: $name. Cambia';
  }

  @override
  String get call => 'Chiama';

  @override
  String get callActionNotSent => 'Non è andato a buon fine. Il server non è raggiungibile.';

  @override
  String callAddBusy(String name) {
    return '$name è occupato';
  }

  @override
  String callAddDeclined(String name) {
    return '$name ha rifiutato';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name non ha risposto';
  }

  @override
  String get callAddNow => 'Aggiungi alla chiamata';

  @override
  String get callAddPerson => 'Aggiungi persona';

  @override
  String callAddRinging(String name) {
    return 'Squilla su $name…';
  }

  @override
  String get callAddTitle => 'Aggiungi una persona alla chiamata';

  @override
  String callAddUnavailable(String name) {
    return '$name non è raggiungibile';
  }

  @override
  String callAnd(String first, String second) {
    return '$first e $second';
  }

  @override
  String get callControls => 'Comandi della chiamata';

  @override
  String callDoorCamera(String name) {
    return 'Telecamera di $name';
  }

  @override
  String get callDoorNotOpened => 'Impossibile aprire la porta. Riprova.';

  @override
  String get callDoorOpen => 'Apri la porta';

  @override
  String get callDoorOpened => 'Porta aperta';

  @override
  String callElsewhereOnDevice(String device) {
    return 'In chiamata sul tuo $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'Non è stato possibile prendere la chiamata. Resta su $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Prendila qui';

  @override
  String get callElsewhereTaking => 'Presa della chiamata…';

  @override
  String get callEmergencyMayNotBeOut =>
      'La chiamata di emergenza potrebbe non essere partita. Usa un altro telefono se puoi. Si sta ancora provando.';

  @override
  String get callEmergencyNotPlaced => 'La chiamata di emergenza non è partita. Usa un altro telefono.';

  @override
  String get callEmergencyOpen => 'Apri tastierino del telefono';

  @override
  String get callEmergencyText => 'I numeri di emergenza passano sempre dal tastierino del telefono, mai da NeoPBX.';

  @override
  String get callEmergencyThroughPbx =>
      'Questo dispositivo non ha un tastierino telefonico, quindi la chiamata di emergenza passa da NeoPBX.';

  @override
  String get callEmergencyTitle => 'Chiamata di emergenza';

  @override
  String get callEmergencyUsePhone => 'La chiamata di emergenza non è ancora partita. Usa un altro telefono se puoi.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'In attesa della connessione, ancora $seconds s';
  }

  @override
  String get callEndAnsweredElsewhere => 'Risposto su un altro dispositivo.';

  @override
  String get callEndBusy => 'La linea era occupata.';

  @override
  String get callEndDeclined => 'La chiamata è stata rifiutata.';

  @override
  String get callEndFailed => 'La chiamata non è riuscita.';

  @override
  String get callEndLocal => 'Hai terminato la chiamata.';

  @override
  String get callEndMicrophone => 'La chiamata richiede un microfono.';

  @override
  String get callEndMoved => 'Passata a un altro dispositivo';

  @override
  String get callEndNetwork => 'La connessione è stata persa.';

  @override
  String get callEndNoAnswer => 'Nessuno ha risposto.';

  @override
  String get callEndNotFound => 'Questo numero non esiste.';

  @override
  String get callEndRemote => 'L\'altra parte ha riagganciato.';

  @override
  String get callEndTransferred => 'La chiamata è stata trasferita.';

  @override
  String get callEndUnavailable => 'Non è stato possibile raggiungere nessuno.';

  @override
  String get callErrorDeviceLimit =>
      'Usi già tutti i dispositivi consentiti. Rimuovine uno in I tuoi dispositivi nelle impostazioni.';

  @override
  String get callErrorNetwork => 'Il server non è raggiungibile.';

  @override
  String get callErrorNoExtension => 'Il tuo account non ha ancora un interno. Chiedine uno a un amministratore.';

  @override
  String get callErrorRegistrationRefused => 'Il centralino ha rifiutato l\'accesso.';

  @override
  String get callErrorSignedOut => 'Sei stato disconnesso. Accedi di nuovo per ricevere chiamate.';

  @override
  String callFaxIn(String box) {
    return 'Fax in arrivo, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Fax in uscita, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Pagina $page';
  }

  @override
  String get callFaxTaken => 'Il fax va nella tua casella fax.';

  @override
  String get callFindColleague => 'Cerca un collega';

  @override
  String get callHandOver => 'Passa';

  @override
  String callHandOverTo(String name, String target) {
    return 'Passa $name a $target';
  }

  @override
  String get callHangUp => 'Riaggancia';

  @override
  String get callHangupDropped =>
      'Hai riagganciato qui, ma la chiusura non è arrivata al server: l\'altra persona potrebbe essere ancora collegata.';

  @override
  String get callHangupNotSent =>
      'Hai riagganciato qui, ma l\'altra persona potrebbe essere ancora collegata. La chiusura viene inviata appena il server torna disponibile.';

  @override
  String get callHangupSent => 'La chiusura è arrivata al server.';

  @override
  String get callHereNow => 'Questa chiamata ora è qui';

  @override
  String get callHoldAnswer => 'Metti in attesa e rispondi';

  @override
  String callIncomingFrom(String name) {
    return 'Chiamata in arrivo da $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'In arrivo su $line';
  }

  @override
  String get callJoin => 'Unisci';

  @override
  String get callKeyOffOnHold => 'Funziona quando riprendi la chiamata';

  @override
  String get callKeyOffReconnecting => 'Funziona di nuovo quando la chiamata torna';

  @override
  String get callKeyOffTwoCalls => 'Funziona con una chiamata: unisci o chiudi prima l\'altra';

  @override
  String get callKeyOffUntilAnswered => 'Funziona quando la chiamata viene risposta';

  @override
  String get callKeyUnconfirmed => 'La digitazione sul tastierino potrebbe non essere stata ricevuta.';

  @override
  String callMicChanged(String name) {
    return 'Microfono cambiato in $name';
  }

  @override
  String get callMicChangedUnnamed => 'Microfono cambiato in quello predefinito del computer';

  @override
  String get callMicMissing => 'Il microfono è spento: l\'altra parte non ti sente.';

  @override
  String get callMicOpen => 'Apri le impostazioni del telefono';

  @override
  String get callMicText =>
      'NeoPBX ha bisogno del microfono per fare e ricevere chiamate. Attiva Microfono per NeoPBX nelle impostazioni del telefono, poi torna qui.';

  @override
  String get callMicTitle => 'Consenti il microfono';

  @override
  String get callMicTurnOn => 'Attiva il microfono';

  @override
  String get callMove => 'Sposta questa chiamata';

  @override
  String get callMoveBack => 'Riporta su questo telefono';

  @override
  String get callMoveCall => 'Sposta la chiamata';

  @override
  String callMoveDone(String device) {
    return 'La chiamata è passata su $device.';
  }

  @override
  String get callMoveFailed => 'La chiamata non ha potuto cambiare dispositivo. Resta qui.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device è occupato. La chiamata resta qui.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device ha rifiutato. La chiamata resta qui.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device non ha risposto. La chiamata resta qui.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Nessuno ha premuto 1 su $device. La chiamata resta qui.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device non è raggiungibile. La chiamata resta qui.';
  }

  @override
  String get callMoveMobile => 'Il mio cellulare';

  @override
  String get callMoveNone => 'Nessuno dei tuoi altri dispositivi è connesso.';

  @override
  String callMoveRinging(String device) {
    return 'Squilla su $device…';
  }

  @override
  String get callNoise => 'Riduzione del rumore';

  @override
  String callNowOn(String device) {
    return 'Ora su $device';
  }

  @override
  String callOnHold(String time) {
    return 'In attesa $time';
  }

  @override
  String get callPermAllow => 'Consenti';

  @override
  String get callPermBluetoothReason => 'NeoPBX richiede l\'accesso Bluetooth per instradare le chiamate alle cuffie.';

  @override
  String get callPermMicReason => 'NeoPBX richiede il microfono affinché l\'altra persona possa sentirti.';

  @override
  String get callPermNotificationsReason =>
      'NeoPBX richiede le notifiche per mostrare le chiamate in arrivo a schermo bloccato.';

  @override
  String get callQualityFair => 'Connessione discreta';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Connessione scarsa';

  @override
  String get callQualityReasonJitter => 'ritardo irregolare (jitter)';

  @override
  String get callQualityReasonLatency => 'ritardo elevato';

  @override
  String get callQualityReasonNoAudio => 'non arriva audio';

  @override
  String get callQualityReasonPacketLoss => 'perdita di pacchetti elevata';

  @override
  String callReconnecting(String seconds) {
    return 'Riconnessione, $seconds s';
  }

  @override
  String get callReply => 'Rispondi con un messaggio';

  @override
  String get callReplyBusy => 'Sono in un’altra chiamata. Lascia un messaggio, per favore.';

  @override
  String get callReplyChat => 'Puoi mandarmi un messaggio in chat?';

  @override
  String get callReplyLater => 'Ti richiamo tra qualche minuto.';

  @override
  String get callReplyOwn => 'Oppure scrivi tu';

  @override
  String get callReplySend => 'Invia e rifiuta';

  @override
  String callReplyTitle(String name) {
    return 'Rispondi a $name';
  }

  @override
  String get callResume => 'Riprendi';

  @override
  String get callRouteCar => 'Audio auto';

  @override
  String get callRouteWired => 'Cuffie con cavo';

  @override
  String get callSecondCall => 'Seconda chiamata';

  @override
  String get callSendNow => 'Trasferisci ora';

  @override
  String get callSendVoicemail => 'Invia in segreteria';

  @override
  String get callStateConnecting => 'Connessione in corso';

  @override
  String get callStateDialing => 'Chiamata in corso';

  @override
  String get callStateRemoteHeld => 'Messo in attesa dall\'altra parte';

  @override
  String get callStateRingingOut => 'Squilla';

  @override
  String get callSwap => 'Alterna';

  @override
  String get callSystemInCall => 'In chiamata';

  @override
  String get callSystemIncoming => 'Chiamata in arrivo';

  @override
  String get callSystemIncomingVideo => 'Videochiamata in arrivo';

  @override
  String get callSystemMuted => 'Microfono disattivato';

  @override
  String get callSystemOnHold => 'In attesa';

  @override
  String get callSystemOnHoldMuted => 'In attesa, microfono disattivato';

  @override
  String get callTakeFax => 'Ricevi come fax';

  @override
  String get callTonesSent => 'Toni inviati';

  @override
  String get callTransfer => 'Trasferisci';

  @override
  String callTransferDone(String name, String target) {
    return '$name ora è con $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'Trasferimento di $name a $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Trasferisci $name';
  }

  @override
  String get callVideo => 'Video';

  @override
  String get callWeak => 'Connessione debole';

  @override
  String get callWeakDelay => 'Connessione debole: la tua voce arriva in ritardo';

  @override
  String get callWeakNote => 'Connessione debole: la tua rete sta perdendo audio';

  @override
  String callWith(String name) {
    return 'Chiamata con $name';
  }

  @override
  String get cancel => 'Annulla';

  @override
  String get carAddPerson => 'Aggiungi qualcuno';

  @override
  String get carAddTo => 'Aggiungi alla chiamata';

  @override
  String get carAnswer => 'Rispondi';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Libero';

  @override
  String get carAway => 'Assente';

  @override
  String get carCall => 'Chiama';

  @override
  String get carCallBack => 'Richiama';

  @override
  String carCalledLine(String line) {
    return 'Ha chiamato $line';
  }

  @override
  String get carCalling => 'Chiamata in corso';

  @override
  String get carContacts => 'Contatti';

  @override
  String get carDecline => 'Rifiuta';

  @override
  String get carDelete => 'Elimina';

  @override
  String get carDiscordChannels => 'Canali Discord';

  @override
  String get carDoNotDisturb => 'Non disturbare';

  @override
  String get carEmptyRoom => 'Nessuno nella stanza';

  @override
  String get carFavourites => 'Preferiti';

  @override
  String get carHangUp => 'Riaggancia';

  @override
  String carHeldCall(String name) {
    return '$name, in attesa';
  }

  @override
  String get carHold => 'Metti in attesa';

  @override
  String get carInUse => 'In uso';

  @override
  String get carIncoming => 'In arrivo';

  @override
  String get carIncomingCall => 'Chiamata in arrivo';

  @override
  String get carLockedText => 'Sblocca NeoPBX quando sei parcheggiato.';

  @override
  String get carLockedTitle => 'NeoPBX è bloccato';

  @override
  String get carLoggedIn => 'Connesso';

  @override
  String get carLoggedOut => 'Disconnesso';

  @override
  String get carMarkHeard => 'Segna come ascoltato';

  @override
  String get carMarkNew => 'Segna come nuovo';

  @override
  String get carMeetingLocked => 'Bloccata';

  @override
  String get carMeetings => 'Riunioni e stanze';

  @override
  String get carMicrophoneText =>
      'NeoPBX non può usare il microfono. Consentilo nelle impostazioni quando sei parcheggiato.';

  @override
  String get carMissed => 'Perse';

  @override
  String get carMore => 'Altro';

  @override
  String get carMute => 'Disattiva microfono';

  @override
  String get carMuted => 'Microfono disattivato';

  @override
  String get carNeedsPin => 'Serve un PIN';

  @override
  String get carNewMessage => 'Nuovo';

  @override
  String get carNoCalls => 'Ancora nessuna chiamata';

  @override
  String get carNoColleagues => 'Nessun collega';

  @override
  String get carNoContacts => 'Nessun contatto';

  @override
  String get carNoFavourites => 'Ancora nessun preferito';

  @override
  String get carNoMeetings => 'Nessuna riunione oggi';

  @override
  String get carNoNumber => 'Nessun numero';

  @override
  String get carNoPhoneOnline => 'Nessun telefono online';

  @override
  String get carNoQueues => 'Non sei in nessuna coda';

  @override
  String get carNoVoicemail => 'Nessun messaggio';

  @override
  String get carNotByPhone => 'Non per telefono';

  @override
  String get carOffline => 'Offline';

  @override
  String get carOfflineText => 'Nessuna rete. NeoPBX si riconnette da solo.';

  @override
  String get carOnCall => 'Al telefono';

  @override
  String get carOnHold => 'In attesa';

  @override
  String get carOtherCalls => 'Altre chiamate';

  @override
  String get carOutgoing => 'In uscita';

  @override
  String carPeopleInRoom(String count) {
    return '$count nella stanza';
  }

  @override
  String get carPhoneSystem => 'Centralino';

  @override
  String get carPlay => 'Riproduci';

  @override
  String get carQueues => 'Code';

  @override
  String get carRecent => 'Recenti';

  @override
  String get carReconnecting => 'Riconnessione';

  @override
  String get carResume => 'Riprendi';

  @override
  String get carRinging => 'Squilla';

  @override
  String get carRooms => 'Sale conferenza';

  @override
  String get carRunningNow => 'In corso';

  @override
  String get carSignedOutText => 'Accedi a NeoPBX quando sei parcheggiato.';

  @override
  String get carSignedOutTitle => 'Accesso non eseguito';

  @override
  String carStartsAt(String time) {
    return 'Inizia alle $time';
  }

  @override
  String get carStatus => 'Stato';

  @override
  String get carStop => 'Ferma';

  @override
  String get carSwap => 'Alterna';

  @override
  String get carTalking => 'In chiamata';

  @override
  String get carTeam => 'Team';

  @override
  String get carToday => 'Oggi';

  @override
  String get carTransfer => 'Trasferisci';

  @override
  String get carTransferTo => 'Trasferisci a';

  @override
  String get carUnmute => 'Attiva microfono';

  @override
  String get carUnreachableText => 'Il centralino non risponde. NeoPBX riprova da solo.';

  @override
  String get carVoicemail => 'Segreteria';

  @override
  String carWaiting(String count) {
    return '$count in attesa';
  }

  @override
  String get carYourRoom => 'La tua stanza';

  @override
  String get chatActionFailed => 'Non ha funzionato. Riprova.';

  @override
  String get chatAddMember => 'Aggiungi';

  @override
  String get chatAddPeople => 'Aggiungi persone';

  @override
  String get chatAttach => 'Allega file';

  @override
  String get chatAttachedFiles => 'File allegati';

  @override
  String get chatBackToList => 'Torna alle conversazioni';

  @override
  String get chatCameraOff =>
      'La fotocamera è disattivata per NeoPBX. Attiva Fotocamera per NeoPBX nelle impostazioni del telefono, poi riprova.';

  @override
  String get chatCameraUnavailable => 'Nessuna fotocamera disponibile su questo dispositivo.';

  @override
  String get chatCancelEdit => 'Annulla modifica';

  @override
  String get chatCancelReply => 'Annulla risposta';

  @override
  String get chatChooseFile => 'Scegli un file';

  @override
  String get chatChooseMembers => 'Scegli i membri';

  @override
  String get chatChoosePerson => 'Scegli una persona';

  @override
  String get chatChoosePhoto => 'Scegli una foto';

  @override
  String get chatClose => 'Segna come gestita';

  @override
  String get chatCloseText =>
      'Esce dagli elenchi aperti. Un nuovo messaggio della persona apre una nuova conversazione.';

  @override
  String chatCloseTitle(String title) {
    return 'Segnare $title come gestita?';
  }

  @override
  String get chatClosedDone => 'Conversazione segnata come gestita.';

  @override
  String get chatClosedNotice => 'Questa conversazione è stata gestita. Riaprila per rispondere.';

  @override
  String get chatContactOptedOut => 'Non vuole messaggi (STOP)';

  @override
  String get chatConversationActions => 'Azioni conversazione';

  @override
  String get chatConversations => 'Conversazioni';

  @override
  String get chatCopied => 'Copiato negli appunti';

  @override
  String get chatCopy => 'Copia';

  @override
  String get chatDayToday => 'Oggi';

  @override
  String get chatDayYesterday => 'Ieri';

  @override
  String get chatDecline => 'Rifiuta';

  @override
  String get chatDelete => 'Elimina';

  @override
  String get chatDeleteMessage => 'Elimina messaggio';

  @override
  String get chatDeleteMessageText =>
      'Tutti nella conversazione vedono che un messaggio è stato eliminato. Il testo e i file vengono rimossi.';

  @override
  String get chatDeleteMessageTitle => 'Eliminare questo messaggio?';

  @override
  String get chatDeleteText => 'Tutti i messaggi e i file della conversazione vengono eliminati per tutti.';

  @override
  String chatDeleteTitle(String title) {
    return 'Eliminare $title?';
  }

  @override
  String get chatDeliveryDelivered => 'Consegnato';

  @override
  String get chatDeliveryFailed => 'Non consegnato';

  @override
  String get chatDeliveryQueued => 'In attesa di invio';

  @override
  String get chatDeliverySent => 'Inviato';

  @override
  String get chatDepartment => 'Reparto';

  @override
  String get chatDepartmentConversation => 'Tutti nel reparto';

  @override
  String chatDraftPrefix(String text) {
    return 'Bozza: $text';
  }

  @override
  String get chatEdit => 'Modifica';

  @override
  String get chatEdited => 'modificato';

  @override
  String get chatEditing => 'Modifica del messaggio';

  @override
  String get chatEmptyText => 'Qui compaiono le chat con i colleghi e i messaggi dall’esterno.';

  @override
  String get chatEmptyTitle => 'Ancora nessuna conversazione';

  @override
  String get chatExtension => 'Interno';

  @override
  String get chatFileOpenFailed => 'Impossibile aprire il file.';

  @override
  String chatFileTooLarge(String max) {
    return 'Il file supera $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Questo tipo di file non è consentito.';

  @override
  String chatFilesCount(String count) {
    return 'File: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Al massimo $max file per messaggio.';
  }

  @override
  String get chatForbidden => 'Non hai il permesso per farlo.';

  @override
  String get chatGroupTitle => 'Nome del gruppo';

  @override
  String get chatLeave => 'Esci';

  @override
  String get chatLeaveText => 'Non vedrai più il gruppo e i suoi messaggi.';

  @override
  String chatLeaveTitle(String title) {
    return 'Uscire da $title?';
  }

  @override
  String get chatLinkOpenFailed => 'Impossibile aprire il link.';

  @override
  String get chatLoadFailed => 'Impossibile caricare la chat.';

  @override
  String get chatLoadOlder => 'Carica messaggi precedenti';

  @override
  String get chatLoadingConversations => 'Caricamento conversazioni.';

  @override
  String get chatLoadingMembers => 'Caricamento membri.';

  @override
  String get chatLoadingMessages => 'Caricamento messaggi.';

  @override
  String get chatLoadingPeople => 'Caricamento persone.';

  @override
  String chatLost(String title) {
    return 'Non puoi più vedere la conversazione $title.';
  }

  @override
  String get chatMakeAdmin => 'Nomina amministratore';

  @override
  String get chatMakeMember => 'Imposta come membro';

  @override
  String get chatMakeOwner => 'Cedi il gruppo';

  @override
  String chatMemberActions(String name) {
    return 'Azioni per $name';
  }

  @override
  String get chatMembers => 'Membri';

  @override
  String chatMembersCount(String count) {
    return 'Membri: $count';
  }

  @override
  String get chatMembersFailed => 'Impossibile caricare i membri.';

  @override
  String chatMembersTitle(String title) {
    return 'Membri di $title';
  }

  @override
  String get chatMessageActions => 'Azioni messaggio';

  @override
  String get chatMessageDeleted => 'Questo messaggio è stato eliminato.';

  @override
  String chatMessageTo(String title) {
    return 'Messaggio a $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Messaggi con $title';
  }

  @override
  String get chatMessagesMatching => 'Messaggi';

  @override
  String get chatMute => 'Silenzia';

  @override
  String get chatMuted => 'Silenziata. Ricevi avvisi solo quando un messaggio ti nomina.';

  @override
  String get chatNew => 'Nuova conversazione';

  @override
  String get chatNewDirect => 'Una persona';

  @override
  String get chatNewGroup => 'Un gruppo';

  @override
  String get chatNewKind => 'Conversazione con';

  @override
  String get chatNewMessage => 'Nuovo messaggio';

  @override
  String chatNewMessageFrom(String name) {
    return 'Nuovo messaggio da $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Nuova conversazione';

  @override
  String get chatNoConversation => 'Nessuna conversazione aperta';

  @override
  String get chatNoConversationsFiltered => 'Nessuna conversazione corrisponde.';

  @override
  String get chatNoMembers => 'Nessun membro.';

  @override
  String get chatNoMessages => 'Nessun messaggio ancora. Scrivi il primo.';

  @override
  String get chatNoPeople => 'Non c\'è ancora nessuno con cui chattare.';

  @override
  String get chatNoPeopleFound => 'Nessuno corrisponde.';

  @override
  String get chatNoPermission => 'Non hai i permessi per farlo. Chiedi a un amministratore.';

  @override
  String get chatNoSmsNumbers => 'Nessuno dei tuoi numeri riceve ancora SMS.';

  @override
  String get chatNotificationChannel => 'Messaggi chat';

  @override
  String get chatNotificationMarkRead => 'Segna come letto';

  @override
  String get chatNotificationReply => 'Rispondi';

  @override
  String get chatNotificationReplyHint => 'Scrivi una risposta';

  @override
  String get chatNumbersFailed => 'Impossibile caricare i numeri SMS.';

  @override
  String chatOfferedTo(String name) {
    return 'offerta a $name';
  }

  @override
  String get chatOfferedToYou => 'offerta a te';

  @override
  String get chatOffline => 'Offline';

  @override
  String get chatOfflineQueued => 'In attesa di connessione';

  @override
  String get chatOnline => 'Online';

  @override
  String get chatOpen => 'Apri';

  @override
  String get chatOpenFile => 'Apri file';

  @override
  String get chatPeopleFailed => 'Impossibile caricare le persone.';

  @override
  String chatPersonInfo(String name) {
    return 'Dettagli di $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Non è stato possibile rimuovere i dati sulla posizione da questa foto. Salvala come JPEG o PNG oppure usa $chooseFile.';
  }

  @override
  String get chatPick => 'Scegli una conversazione dall’elenco.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Risposte rapide';

  @override
  String get chatReadOnlyNotice => 'Prendi in carico la conversazione per rispondere.';

  @override
  String chatRemoveFile(String name) {
    return 'Rimuovi $name';
  }

  @override
  String get chatRemoveMember => 'Rimuovi';

  @override
  String get chatRemoveMemberText => 'Non vedrà più il gruppo e i suoi messaggi.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'Rimuovere $name?';
  }

  @override
  String get chatRename => 'Rinomina';

  @override
  String get chatRenameTitle => 'Rinomina il gruppo';

  @override
  String get chatReopen => 'Riapri';

  @override
  String get chatReply => 'Rispondi';

  @override
  String chatReplyingTo(String name) {
    return 'Risposta a $name';
  }

  @override
  String get chatRetry => 'Riprova';

  @override
  String get chatRoleAdmin => 'Amministratore';

  @override
  String get chatRoleMember => 'Membro';

  @override
  String get chatRoleOwner => 'Proprietario';

  @override
  String get chatSaveEdit => 'Salva';

  @override
  String get chatSaveFile => 'Salva file';

  @override
  String get chatSearchConversations => 'Cerca conversazioni';

  @override
  String get chatSearchPeople => 'Cerca persone';

  @override
  String get chatSeen => 'Visto';

  @override
  String get chatSend => 'Invia';

  @override
  String get chatSendFailed => 'Impossibile inviare il messaggio.';

  @override
  String get chatSending => 'Invio';

  @override
  String get chatShowAll => 'Tutte';

  @override
  String get chatShowClosed => 'Chiuse';

  @override
  String get chatShowExternal => 'Clienti';

  @override
  String get chatShowLabel => 'Mostra';

  @override
  String get chatShowMine => 'Mie';

  @override
  String get chatShowTeam => 'Team';

  @override
  String get chatShowWaiting => 'In attesa';

  @override
  String get chatSignedOut => 'Accedi di nuovo per leggere e inviare messaggi.';

  @override
  String get chatSmsFirstMessage => 'Primo messaggio';

  @override
  String get chatSmsFrom => 'Invia da';

  @override
  String get chatSmsTo => 'Al numero';

  @override
  String get chatSmsToHint => 'Come lo componi, ad esempio 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS a $number';
  }

  @override
  String get chatSomeone => 'Qualcuno';

  @override
  String get chatStart => 'Avvia';

  @override
  String get chatStartFailed => 'Impossibile avviare la conversazione.';

  @override
  String get chatStateActive => 'Presa in carico';

  @override
  String get chatStateClosed => 'Chiusa';

  @override
  String get chatStateWaiting => 'In attesa';

  @override
  String chatSystemClosed(String name) {
    return '$name ha segnato la conversazione come gestita.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Chiusa dopo $days giorni senza messaggi.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name vuole di nuovo ricevere messaggi.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name ha chiesto di non ricevere più messaggi.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name ha creato il gruppo $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name ha rinominato il gruppo in $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name ha aggiunto $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name ha lasciato il gruppo.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name ha rimosso $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name ha nominato $member amministratore.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name ha impostato $member come membro.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name ha ceduto il gruppo a $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name ha riaperto la conversazione.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name ha preso in carico la conversazione.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name ha rimandato la conversazione a $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name ha ceduto la conversazione a $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'Un operatore ha terminato la chat del visitatore.';

  @override
  String get chatSystemVisitorLeft => 'Il visitatore ha lasciato la chat.';

  @override
  String get chatSystemVisitorMissed =>
      'Nessuno ha risposto in tempo. Al visitatore è stato chiesto di lasciare un messaggio.';

  @override
  String get chatSystemVisitorOfflineMessage =>
      'Il visitatore ha lasciato un messaggio quando nessuno era disponibile.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Prendi in carico';

  @override
  String get chatTakePhoto => 'Scatta una foto';

  @override
  String chatTakenBy(String name) {
    return 'con $name';
  }

  @override
  String get chatTeamArchived => 'Archiviata su una destinazione di backup';

  @override
  String chatTooLong(String max) {
    return 'Il messaggio supera $max caratteri.';
  }

  @override
  String get chatTranscriptHint => 'Lascia vuoto per non inviare email.';

  @override
  String get chatTranscriptTo => 'Invia trascrizione via email a';

  @override
  String get chatTransfer => 'Cedi';

  @override
  String chatTransferBack(String name) {
    return 'Torna a $name, dove la prende il primo che risponde';
  }

  @override
  String get chatTransferFailed => 'Impossibile cedere la conversazione.';

  @override
  String chatTransferTitle(String title) {
    return 'Cedi $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'Persone che scrivono: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name sta scrivendo.';
  }

  @override
  String get chatUnmute => 'Riattiva notifiche';

  @override
  String get chatUploadFailed => 'Impossibile caricare il file.';

  @override
  String chatUploading(String percent) {
    return 'Caricamento, $percent%';
  }

  @override
  String get chatWriteMessage => 'Scrivi un messaggio';

  @override
  String get chatYou => 'Tu';

  @override
  String chatYouNamed(String name) {
    return '$name (tu)';
  }

  @override
  String get close => 'Chiudi';

  @override
  String get commonBack => 'Indietro';

  @override
  String get commonContinue => 'Continua';

  @override
  String get commonCopied => 'Copiato negli appunti';

  @override
  String get commonDone => 'Fatto';

  @override
  String get commonLoading => 'Caricamento...';

  @override
  String get commonNobodyMatches => 'Nessuno corrisponde.';

  @override
  String get commonNone => 'Nessuno';

  @override
  String get commonOff => 'Disattivo';

  @override
  String get commonOn => 'Attivo';

  @override
  String get commonReadOnlyPage => 'Puoi vedere questa pagina, ma non modificarla.';

  @override
  String get commonRefresh => 'Aggiorna';

  @override
  String get commonRetry => 'Riprova';

  @override
  String get commonToday => 'Oggi';

  @override
  String get commonYesterday => 'Ieri';

  @override
  String get contactKindFax => 'Fax';

  @override
  String get contactKindHome => 'Casa';

  @override
  String get contactKindMobile => 'Cellulare';

  @override
  String get contactKindOther => 'Altro';

  @override
  String get contactKindWork => 'Lavoro';

  @override
  String get contactsCompany => 'Azienda';

  @override
  String get contactsEmail => 'Email';

  @override
  String get contactsEmptyText => 'I contatti della rubrica del tuo sistema telefonico compaiono qui.';

  @override
  String get contactsEmptyTitle => 'Nessun contatto';

  @override
  String get contactsLoadFailed => 'Non è stato possibile caricare la rubrica.';

  @override
  String contactsMoreThanShown(String count) {
    return 'Sono mostrati i primi $count. Cerca per trovare gli altri.';
  }

  @override
  String get contactsNoMatch => 'Nessun risultato per la ricerca.';

  @override
  String get contactsNotFound => 'Contatto non trovato';

  @override
  String get contactsOnPhone => 'Su questo telefono';

  @override
  String get contactsPermissionAllow => 'Consenti contatti';

  @override
  String get contactsPermissionDeniedText =>
      'L\'accesso ai contatti è disattivato nelle impostazioni del telefono. I contatti restano su questo dispositivo e non vengono mai caricati.';

  @override
  String get contactsPermissionText =>
      'NeoPBX legge i contatti del telefono solo su questo dispositivo e non li carica mai.';

  @override
  String get contactsPermissionTitle => 'Contatti su questo telefono';

  @override
  String get contactsPersonal => 'Personale';

  @override
  String get contactsPhoneEmptyText => 'I contatti con un numero di telefono nella rubrica del telefono compaiono qui.';

  @override
  String get contactsPhoneEmptyTitle => 'Nessun contatto su questo telefono';

  @override
  String get contactsPhonebook => 'Rubrica';

  @override
  String get contactsSearch => 'Cerca contatti';

  @override
  String get contactsSourceCompany => 'Rubrica aziendale';

  @override
  String get contactsSourcePersonal => 'Rubrica personale';

  @override
  String get dayFriday => 'Venerdì';

  @override
  String get dayMonday => 'Lunedì';

  @override
  String get daySaturday => 'Sabato';

  @override
  String get daySunday => 'Domenica';

  @override
  String get dayThursday => 'Giovedì';

  @override
  String get dayTuesday => 'Martedì';

  @override
  String get dayWednesday => 'Mercoledì';

  @override
  String get decline => 'Rifiuta';

  @override
  String get deleteLabel => 'Elimina';

  @override
  String get desktopAppLockHint =>
      'Blocca l\'apertura dell\'app con Windows Hello, Touch ID o la password del computer. Chiamate in arrivo e notifiche appaiono comunque.';

  @override
  String get desktopAppLockUnavailable => 'Configura prima Windows Hello o Touch ID su questo computer.';

  @override
  String get desktopCallPageAnswered => 'Quando rispondo';

  @override
  String desktopCallPageHint(String number) {
    return 'Un indirizzo web con $number al posto del numero di chi chiama, per esempio una ricerca nel tuo gestionale clienti. Lascialo vuoto per non aprire nulla.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Scrivi un indirizzo web che inizia con https:// e contiene $number una sola volta.';
  }

  @override
  String get desktopCallPageRinging => 'Quando squilla';

  @override
  String get desktopCallPageTitle => 'Pagina per le chiamate in arrivo';

  @override
  String get desktopClearSearch => 'Cancella ricerca';

  @override
  String get desktopCloseToTray => 'Resta attivo alla chiusura';

  @override
  String get desktopDock => 'Aggancia';

  @override
  String get desktopDockMainScreen => 'Schermo principale';

  @override
  String desktopDockScreen(String number) {
    return 'Schermo $number';
  }

  @override
  String get desktopDockToEdge => 'Aggancia al bordo dello schermo';

  @override
  String get desktopDockWhere => 'Dove agganciare NeoPBX?';

  @override
  String get desktopDockWhereText =>
      'Ai due lati di questo schermo iniziano altri monitor. Scegli uno schermo e un bordo.';

  @override
  String get desktopEnrolAccountNote =>
      'Prima di continuare, assicurati di fidarti di questo centralino. Questo computer accederà con l\'account che ha creato il codice.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Su questo computer è già connesso $account a questo centralino. Continuando, quell\'accesso viene sostituito.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Le stampe attendono nella coda di stampa finché non apri NeoPBX.';

  @override
  String get desktopFaxBackgroundSwitch => 'Apri NeoPBX quando si stampa qualcosa';

  @override
  String get desktopFaxNotSaved =>
      'Non è stato possibile salvare le impostazioni della stampante. Configura di nuovo la stampante.';

  @override
  String get desktopFaxPopupAdd => 'Aggiungi pagine';

  @override
  String get desktopFaxPopupAnother => 'È arrivata un’altra stampa';

  @override
  String get desktopFaxPopupCancelled => 'La stampa è stata annullata.';

  @override
  String get desktopFaxPopupMore => 'Altre opzioni';

  @override
  String get desktopFaxPopupNotAllowed => 'Questo account non può inviare fax. Non è stato inviato nulla.';

  @override
  String get desktopFaxPopupPrintout => 'Stampa';

  @override
  String get desktopFaxPopupReceiving => 'Ricezione della stampa';

  @override
  String get desktopFaxPopupWaitingServer => 'In attesa del centralino.';

  @override
  String get desktopFaxPreviewReadyOff => 'Le stampe compaiono circa un secondo dopo.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Tieni pronta l’anteprima del fax';

  @override
  String get desktopFaxPrintoutsLostOne => '1 stampa è andata persa alla chiusura di NeoPBX. Stampala di nuovo.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return '$count stampe sono andate perse alla chiusura di NeoPBX. Stampale di nuovo.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 stampa in attesa';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count stampe in attesa';
  }

  @override
  String get desktopFaxQuitBack => 'Torna indietro';

  @override
  String get desktopFaxQuitDiscard => 'Esci e scarta';

  @override
  String get desktopFaxQuitUnknown =>
      'Potrebbero esserci stampe in attesa. Torna indietro per controllare la stampante oppure esci e scartale.';

  @override
  String get desktopFaxQuitWaitingOne => '1 stampa è in attesa e verrà scartata.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count stampe sono in attesa e verranno scartate.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'Una stampa di un altro account è stata rimossa. NeoPBX Fax accetta solo stampe dal tuo account.';

  @override
  String get desktopFaxRefusedFull =>
      'La stampa non è stata accettata: ci sono troppe pagine in attesa. Inviale o annullale prima.';

  @override
  String get desktopFaxRemove => 'Rimuovi la stampante';

  @override
  String get desktopFaxSettingsTitle => 'Stampante fax';

  @override
  String get desktopFaxSetup => 'Configura la stampante';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Per stampare in background, riavvia NeoPBX senza privilegi di amministratore.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name è pronta.';
  }

  @override
  String get desktopFaxStateBusy => 'Configurazione della stampante';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'La stampante fax è in uso su $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name funziona come prima. Un amministratore la configura ancora una volta per completare un aggiornamento.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'Un\'altra stampante di questo computer ha già il nome della stampante fax. Un amministratore la rinomina o la rimuove, poi configura la stampante fax.';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'Il tuo account non può aggiungere stampanti. Un amministratore può consentirlo una volta.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Questo computer non ha un sistema di stampa. Installa CUPS per usare la stampante fax.';

  @override
  String get desktopFaxStatePolicyOff => 'Il tuo amministratore ha disattivato la stampante fax.';

  @override
  String get desktopFaxStatePortTaken =>
      'Un altro programma usa la porta della stampante fax. Configura la stampante per spostarla su una porta libera.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'La stampante fax non può usare la cartella in cui NeoPBX conserva i suoi dati. Rivolgiti all’amministratore.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name è pronta. Le stampe attendono nella coda di stampa mentre NeoPBX è chiuso.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'La stampante fax deve essere configurata di nuovo da un amministratore.';

  @override
  String get desktopFaxStateSignedOut =>
      'La stampante compare quando hai effettuato l\'accesso a un centralino da cui puoi inviare fax.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Il tuo account non può rimuovere $name. Chiedi a un amministratore di rimuoverla nelle impostazioni delle stampanti del computer.';
  }

  @override
  String get desktopFaxStorage => 'La stampante fax non può accedere al portachiavi. Sbloccalo e riprova.';

  @override
  String get desktopFaxUnavailable =>
      'La stampante fax non è disponibile. Controlla le stampanti del computer e riprova.';

  @override
  String get desktopFaxUnreadable => 'Non è stato possibile leggere la stampa. Stampala di nuovo.';

  @override
  String get desktopIncomingTitle => 'Chiamata in arrivo';

  @override
  String get desktopKeepInTray => 'Continua nell\'area di notifica quando chiudi la finestra';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Maiusc';

  @override
  String get desktopKeySpace => 'Spazio';

  @override
  String get desktopLinkEmergency => 'Questo è un numero di emergenza. Controllalo prima di chiamare.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Da un link $scheme';
  }

  @override
  String get desktopLinkNoSystem => 'Aggiungi prima un centralino, poi apri di nuovo il link.';

  @override
  String get desktopLinkPrefill => 'Inserisci nel tastierino';

  @override
  String get desktopLinkTitle => 'Chiama da link telefonico';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX non scrive alcun log perché non può rendere privata questa cartella. Elimina la cartella, poi riavvia NeoPBX.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX non scrive alcun log perché non può scrivere in questa cartella. Controlla lo spazio libero su disco, poi riavvia NeoPBX.';

  @override
  String get desktopMicText =>
      'NeoPBX ha bisogno del microfono per fare e ricevere chiamate. Consenti il microfono per NeoPBX nelle impostazioni del computer, poi torna qui.';

  @override
  String get desktopMoveBack => 'Riporta su questo computer';

  @override
  String get desktopNameOnComputer => 'Nome su questo computer';

  @override
  String get desktopNotifyPermissionOff => 'Le notifiche sono disattivate nelle impostazioni del computer.';

  @override
  String get desktopOfflineTitle => 'Il server non è raggiungibile';

  @override
  String get desktopOpenLinks => 'Apri i link telefonici (tel:, callto: e sip:) con NeoPBX';

  @override
  String get desktopOpenLogFolder => 'Apri cartella dei log';

  @override
  String get desktopOpenSystemSettings => 'Apri impostazioni di sistema';

  @override
  String get desktopPaperFailed => 'Impossibile leggere le stampanti di questo computer.';

  @override
  String desktopPaperRefused(String printers) {
    return 'Un amministratore ha rimosso $printers. Disattiva e riattiva questa opzione per offrirle di nuovo.';
  }

  @override
  String get desktopPaperSwitch => 'Stampa i fax ricevuti sulle stampanti di questo computer';

  @override
  String get desktopPasskeyNone => 'Su questo computer non è stata trovata nessuna passkey per questo centralino.';

  @override
  String get desktopPhoneLinks => 'Apri link telefonici con NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'Impossibile leggere i criteri di questo computer: $reason. La stampante fax e l’avvio all’accesso restano disattivati finché non sarà possibile.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'Impossibile leggere i criteri di questo computer: $reason. Resta valido ciò che avevano impostato l’ultima volta.';
  }

  @override
  String get desktopPolicyNote => 'L\'amministratore ha impostato alcune di queste impostazioni per questo computer.';

  @override
  String get desktopPolicyReasonJson => 'il file non è un JSON valido';

  @override
  String get desktopPolicyReasonLink => 'il file è un collegamento';

  @override
  String get desktopPolicyReasonOther => 'non è stato possibile verificarlo';

  @override
  String get desktopPolicyReasonOwner => 'il proprietario non è un amministratore';

  @override
  String get desktopPolicyReasonSize => 'il file è troppo grande';

  @override
  String get desktopPolicyReasonUnchecked => 'non è stato possibile verificare il file su questo computer';

  @override
  String get desktopPolicyReasonWritable => 'altri account possono modificare il file o la sua cartella';

  @override
  String desktopPolicyRefused(String reason) {
    return 'È stato trovato un file di criteri, ma non viene usato: $reason.';
  }

  @override
  String get desktopPolicySet => 'Impostato dall\'amministratore';

  @override
  String desktopPopupOn(String line) {
    return 'Su $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'Una chiusura non è ancora arrivata al server, quindi l\'altra persona potrebbe essere ancora collegata. Se NeoPBX resta in esecuzione, la invia appena il server torna disponibile.';

  @override
  String get desktopRecoveryText =>
      'Ogni codice ti fa accedere una volta se non puoi più usare questo computer. Conservali in un posto sicuro. Li vedi solo adesso.';

  @override
  String get desktopRemoveFromComputer => 'Rimuovi da questo computer';

  @override
  String get desktopRingDevice => 'Squilla su';

  @override
  String get desktopRingDeviceGone => 'Non collegato: squilla sull’uscita del computer';

  @override
  String get desktopRingNeedsMicrophone =>
      'Per squillare su una cuffia, NeoPBX ha bisogno dell\'autorizzazione al microfono.';

  @override
  String get desktopRingToneSystem => 'Predefinito';

  @override
  String get desktopSameAsComputer => 'Come il computer';

  @override
  String get desktopSearchAccount => 'account server indirizzo';

  @override
  String get desktopSearchBrowser => 'URL CRM sito browser chiamante';

  @override
  String get desktopSearchChat => 'chat anteprima privacy avvisi';

  @override
  String get desktopSearchClipboard => 'appunti incolla numero';

  @override
  String get desktopSearchDock => 'schermo monitor ancora posizione';

  @override
  String get desktopSearchLogout => 'esci disconnetti logout';

  @override
  String get desktopSearchPrinter => 'stampante stampa fax coda';

  @override
  String get desktopSearchShortcut => 'scorciatoia combinazione tasti';

  @override
  String get desktopSearchSound => 'suoneria squillo altoparlante cuffie uscita dispositivo audio';

  @override
  String get desktopSearchStartup => 'avvio automatico accesso accensione';

  @override
  String get desktopSearchStatus => 'presenza disponibilità non disturbare';

  @override
  String get desktopSearchSupport => 'assistenza aiuto problemi registri';

  @override
  String get desktopSearchTheme => 'tema colore schermo modalità notte';

  @override
  String get desktopSearchTray => 'area notifica sfondo chiudi finestra';

  @override
  String get desktopSessionsEndThisComputer =>
      'Questo disconnette questo computer da questo centralino. Potrai accedere di nuovo più tardi.';

  @override
  String get desktopSessionsThisComputer => 'Questo computer';

  @override
  String get desktopSettingsKeyboard => 'Scorciatoie da tastiera';

  @override
  String get desktopSettingsNoMatch => 'Nessuna impostazione corrisponde alla ricerca.';

  @override
  String get desktopSettingsSearch => 'Cerca impostazioni';

  @override
  String get desktopSettingsSound => 'Suono';

  @override
  String get desktopSetupPasskey => 'Usa una passkey su questo computer';

  @override
  String get desktopShortcutCallSelection => 'Chiama il numero selezionato';

  @override
  String get desktopShortcutCopy => 'Copia un numero in qualsiasi programma e premi la scorciatoia.';

  @override
  String get desktopShortcutInvalid =>
      'Questa scorciatoia non funziona. Usa un tasto modificatore come Ctrl, Alt o Maiusc con un tasto, per esempio Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Nessuna';

  @override
  String get desktopShortcutPress => 'Premi i tasti, o Backspace per nessuna';

  @override
  String get desktopShortcutSelect => 'Seleziona un numero in qualsiasi programma e premi la scorciatoia.';

  @override
  String get desktopShortcutTaken => 'Un altro programma usa questa scorciatoia. Scegline un\'altra.';

  @override
  String get desktopShortcutWayland =>
      'Questo desktop non dà scorciatoie alle app mentre un altro programma è in primo piano.';

  @override
  String get desktopShortcutsTitle => 'Tastiera';

  @override
  String get desktopSignOutComputer => 'Esci da questo computer';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Non riceverai più chiamate da $name su questo computer finché non accedi di nuovo.';
  }

  @override
  String get desktopSignOutSystem => 'Esci da questo centralino';

  @override
  String get desktopStartAtSignIn => 'Avvia NeoPBX quando accedi a questo computer';

  @override
  String get desktopStartTitle => 'Avvio e link telefonici';

  @override
  String get desktopStartup => 'Avvia all’accesso';

  @override
  String get desktopStripAskBeforeCall => 'Chiedi prima di chiamare dalla barra';

  @override
  String desktopStripCallPerson(String name) {
    return 'Chiamare $name?';
  }

  @override
  String get desktopStripEdge => 'Bordo dello schermo';

  @override
  String get desktopStripEdgeLeft => 'Sinistra';

  @override
  String get desktopStripEdgeRight => 'Destra';

  @override
  String get desktopStripFold => 'Chiudi';

  @override
  String get desktopStripMacCovers =>
      'macOS non lascia libero alcun bordo dello schermo per le app, quindi altre finestre possono finire sotto NeoPBX.';

  @override
  String get desktopStripNoDock =>
      'Questo desktop non lascia alle app un posto sul bordo dello schermo, quindi NeoPBX si apre come una finestra normale.';

  @override
  String get desktopStripOpen => 'Apri';

  @override
  String get desktopStripSearch => 'Nome o numero';

  @override
  String desktopTrayCall(String name) {
    return 'Chiama $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Chiama da $system';
  }

  @override
  String get desktopTrayInCall => 'In chiamata';

  @override
  String get desktopTrayKeepRunning => 'Continua';

  @override
  String get desktopTrayQuit => 'Esci';

  @override
  String get desktopTrayReady => 'Pronto a chiamare';

  @override
  String get desktopTrayRinging => 'Una chiamata sta squillando';

  @override
  String get desktopTraySettings => 'Impostazioni…';

  @override
  String get desktopTrayShow => 'Mostra NeoPBX';

  @override
  String get desktopUpdateBadSignature =>
      'Un aggiornamento non ha superato il controllo: la sua firma non è di NeoPBX. Non è stato installato nulla.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'È uscita la versione $version. La installa il tuo amministratore su questo computer.';
  }

  @override
  String get desktopUpdateByItself => 'Installa gli aggiornamenti quando NeoPBX non è in uso';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX non è riuscito a cercare aggiornamenti. Riproverà più tardi.';

  @override
  String desktopUpdateFailed(String version) {
    return 'Non è stato possibile installare la versione $version. NeoPBX continua a funzionare come prima.';
  }

  @override
  String get desktopUpdateFailedShort => 'Aggiornamento non riuscito';

  @override
  String desktopUpdateInstall(String version) {
    return 'Installa la versione $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'Una precedente installazione di software su questo computer si è interrotta. Un amministratore deve eseguire “sudo dpkg --configure -a” prima di poter installare l\'aggiornamento.';

  @override
  String get desktopUpdateLocked =>
      'Un altro programma sta installando software in questo momento. Riprova l\'aggiornamento più tardi.';

  @override
  String get desktopUpdateNoSpace => 'Su questo computer non c\'è abbastanza spazio libero per l\'aggiornamento.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX non può sostituirsi nella sua cartella. Per ricevere gli aggiornamenti, sposta l\'AppImage in una cartella che puoi modificare.';

  @override
  String get desktopUpdateOthersOpen =>
      'Un\'altra persona ha NeoPBX aperto su questo computer. Installa l\'aggiornamento quando l\'avrà chiuso.';

  @override
  String desktopUpdateReady(String version) {
    return 'La versione $version è pronta. NeoPBX si riavvia per usarla.';
  }

  @override
  String get desktopUpdateRestart => 'Riavvia ora';

  @override
  String get desktopUpdateWaiting =>
      'Su questo computer è già in corso un aggiornamento di NeoPBX. Si installa appena NeoPBX viene chiuso lì.';

  @override
  String get desktopUpdateWaitsFax => 'Un fax sta ancora andando al sistema telefonico. Riavvia quando è arrivato.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX ha bisogno del microfono per registrare un messaggio di benvenuto. Consenti il microfono per NeoPBX nelle impostazioni del computer, poi riprova.';

  @override
  String get desktopWindowMaximize => 'Ingrandisci';

  @override
  String get desktopWindowMinimize => 'Riduci a icona';

  @override
  String get desktopWindowRestore => 'Ripristina';

  @override
  String dialCallAgain(String name, String number) {
    return 'Richiama $name, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'Chiama $name';
  }

  @override
  String get dialErase => 'Cancella l’ultimo carattere';

  @override
  String dialExtension(String number) {
    return 'Interno $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Chiama, inserisce $name';
  }

  @override
  String get dialHash => 'Cancelletto';

  @override
  String get dialNothingTyped => 'Niente digitato';

  @override
  String get dialPad => 'Tastiera';

  @override
  String get dialPaste => 'Incolla';

  @override
  String get dialPasteNotANumber => 'Non contiene un numero di telefono.';

  @override
  String get dialPlaceholder => 'Digita un nome o un numero';

  @override
  String get dialPlus => 'Aggiungi un segno più';

  @override
  String get dialSmartPasteCallCopied => 'Chiama il numero copiato';

  @override
  String get dialSmartPasteLabel => 'Numero dagli appunti';

  @override
  String get dialStar => 'Asterisco';

  @override
  String get errorAddressBlocked => 'Le richieste dal tuo indirizzo sono bloccate.';

  @override
  String get errorCertificateAuthority =>
      'Questo dispositivo non considera attendibile l’autorità che ha emesso il certificato di questo indirizzo, quindi l’app non si collega.';

  @override
  String get errorCertificateExpired =>
      'Il certificato di questo indirizzo è scaduto o non è ancora valido, quindi l’app non si collega.';

  @override
  String get errorCertificateManaged =>
      'Se la tua organizzazione ha una propria autorità, il suo amministratore la inserisce per NeoPBX nella gestione dei dispositivi.';

  @override
  String get errorCertificateName =>
      'Il certificato a questo indirizzo appartiene a un altro server, quindi l’app non si collega.';

  @override
  String get errorNetwork => 'Impossibile raggiungere il server. Controlla la connessione e riprova.';

  @override
  String get errorNoPermission => 'Non hai i permessi per farlo. Chiedi a un amministratore.';

  @override
  String get errorRateLimited => 'Troppe richieste. Attendi un momento e riprova.';

  @override
  String get errorServer => 'Si è verificato un errore sul server. Riprova.';

  @override
  String get errorTryAgain => 'Riprova';

  @override
  String get faxActionFailed => 'Non ha funzionato. Riprova.';

  @override
  String get faxAllBoxes => 'Tutte';

  @override
  String get faxAnswer => 'Rispondi via fax';

  @override
  String get faxApiNoExtension => 'Ti serve un interno per inviare fax.';

  @override
  String get faxApiNumberNotAllowed =>
      'Il tuo interno non può chiamare questo numero, quindi non può ricevere un tuo fax. Chiedi a un amministratore.';

  @override
  String get faxApiNumberUnreachable =>
      'Nessuna linea raggiunge questo numero. Controlla il numero o chiedi a un amministratore.';

  @override
  String get faxApiPagesBusy => 'Il server sta disegnando molte pagine di fax. Riprova tra qualche secondo.';

  @override
  String get faxApiRecipientEmergency => 'I fax non vanno mai ai numeri di emergenza. Chiama invece il numero.';

  @override
  String get faxApiRecipientHelpLine => 'I fax non vanno mai alle linee di aiuto. Chiama invece il numero.';

  @override
  String get faxApiRecipientInternal => 'Questo numero interno non è una casella fax. Inserisci un numero di fax.';

  @override
  String get faxApiRecipientOwnBox => 'È il numero della casella stessa. Inserisci il numero di fax del destinatario.';

  @override
  String get faxBack => 'Torna ai fax';

  @override
  String get faxCall => 'Chiama';

  @override
  String faxCancelMessage(String name) {
    return 'Il fax a $name non viene inviato. Le pagine già partite restano al destinatario.';
  }

  @override
  String get faxCancelTitle => 'Fermare questo fax?';

  @override
  String get faxCancelled => 'Il fax è stato fermato.';

  @override
  String get faxCover => 'Copertina';

  @override
  String get faxDelete => 'Elimina';

  @override
  String get faxDeleteAsk => 'Elimina…';

  @override
  String get faxDeleteMessage => 'Il fax viene rimosso per tutti quelli che leggono questa casella.';

  @override
  String faxDeleteTitle(String name) {
    return 'Eliminare il fax con $name?';
  }

  @override
  String get faxDeleted => 'Il fax è stato eliminato.';

  @override
  String get faxDocuments => 'Documenti';

  @override
  String get faxDownloadPdf => 'Scarica come PDF';

  @override
  String get faxErrorBarred => 'Questo interno non può chiamare il numero.';

  @override
  String get faxErrorBlocked => 'Il numero è bloccato.';

  @override
  String get faxErrorBusy => 'La linea era occupata.';

  @override
  String get faxErrorCallLimit => 'È stato raggiunto un limite di chiamate dell\'interno del mittente.';

  @override
  String get faxErrorCancelled => 'Il fax è stato annullato.';

  @override
  String get faxErrorDocumentError => 'Non è stato possibile leggere il documento del fax.';

  @override
  String get faxErrorFailed => 'Il fax non è riuscito.';

  @override
  String get faxErrorFaxFailed => 'I fax non sono riusciti a completare il fax.';

  @override
  String get faxErrorHungUp => 'L\'altra parte ha riagganciato durante il fax.';

  @override
  String get faxErrorIncomplete => 'Non sono arrivate tutte le pagine.';

  @override
  String get faxErrorInterrupted => 'Il server si è riavviato durante il fax.';

  @override
  String faxErrorLineDropped(String page) {
    return 'La linea è caduta alla pagina $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'Il server si è riavviato durante questo fax, quindi potrebbe essere arrivato al destinatario. Verifica con lui prima di inviarlo di nuovo.';

  @override
  String get faxErrorNegotiationFailed => 'I fax non sono riusciti ad accordarsi su come inviare.';

  @override
  String get faxErrorNoAnswer => 'Nessuno ha risposto.';

  @override
  String get faxErrorNoExtension => 'Il mittente non ha un interno.';

  @override
  String get faxErrorNoPages => 'Non è arrivata nessuna pagina.';

  @override
  String get faxErrorNoRoute => 'Nessuna regola in uscita copre questo numero.';

  @override
  String get faxErrorNotAFax => 'A quel numero non ha risposto un fax.';

  @override
  String get faxErrorRecipientInvalid => 'I fax non possono andare a questo numero.';

  @override
  String get faxErrorRefused => 'Le chiamate a questo numero vengono rifiutate.';

  @override
  String get faxErrorSenderLeft => 'Il mittente non può più inviare da questa casella.';

  @override
  String get faxErrorTimeout => 'Il fax ha richiesto troppo tempo.';

  @override
  String get faxErrorTooLarge => 'Il fax era troppo grande per essere conservato.';

  @override
  String get faxErrorTransmissionFailed => 'Le pagine non sono passate correttamente.';

  @override
  String get faxErrorTrunksFailed => 'Nessun trunk ha potuto accettare la chiamata.';

  @override
  String get faxErrorUnavailable => 'Il numero non era raggiungibile.';

  @override
  String get faxErrorUnknownNumber => 'Il numero non esiste.';

  @override
  String faxFileDown(String name) {
    return 'Sposta giù $name';
  }

  @override
  String faxFileRemove(String name) {
    return 'Rimuovi $name';
  }

  @override
  String faxFileUp(String name) {
    return 'Sposta $name su';
  }

  @override
  String get faxFiles => 'File';

  @override
  String get faxForward => 'Inoltra per email…';

  @override
  String faxForwardDomains(String domains) {
    return 'Solo indirizzi di $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'nome@example.com';

  @override
  String get faxForwardSend => 'Inoltra';

  @override
  String get faxForwardTitle => 'Inoltra per email';

  @override
  String get faxForwardTo => 'A';

  @override
  String get faxForwardedOne => 'Il fax parte per email.';

  @override
  String get faxFrom => 'Da';

  @override
  String get faxLeftMinute => 'ancora circa 1 minuto';

  @override
  String faxLeftMinutes(String count) {
    return 'ancora circa $count minuti';
  }

  @override
  String get faxLeftSeconds => 'ancora pochi secondi';

  @override
  String get faxLeftUnderMinute => 'ancora meno di un minuto';

  @override
  String get faxLoadFailed => 'Non è stato possibile caricare i fax.';

  @override
  String get faxMarkUnread => 'Segna come non letto';

  @override
  String faxMore(String name) {
    return 'Altro per il fax con $name';
  }

  @override
  String get faxMyBox => 'Personale';

  @override
  String get faxNew => 'Nuovo fax';

  @override
  String get faxNewTo => 'Nuovo fax a questo numero';

  @override
  String get faxNoBoxText => 'Chiedi una casella fax a un amministratore.';

  @override
  String get faxNoBoxTitle => 'Nessuna casella fax';

  @override
  String get faxNoCamera => 'Questo dispositivo non ha una fotocamera per la scansione.';

  @override
  String get faxNoPictures => 'Questo server non può mostrare le pagine. Scarica il PDF per leggere il fax.';

  @override
  String get faxNone => 'Ancora nessun fax.';

  @override
  String get faxNoneFound => 'Nessun fax corrisponde.';

  @override
  String get faxNote => 'Nota sulla copertina';

  @override
  String get faxNotePlaceholder => 'Una nota per il destinatario';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'Il fax a $name non è stato inviato. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'Il fax a $name è partito.';
  }

  @override
  String faxPage(String page) {
    return 'Pagina $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Pagina $page di $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count pagina';
  }

  @override
  String faxPagesOther(String count) {
    return '$count pagine';
  }

  @override
  String get faxPagesStrip => 'Pagine';

  @override
  String get faxPhotos => 'Foto';

  @override
  String get faxPreview => 'Pagine come le riceve il destinatario';

  @override
  String get faxPreviewEmpty => 'Aggiungi un documento o la copertina per vedere le pagine.';

  @override
  String get faxPreviewLoading => 'Preparazione delle pagine';

  @override
  String get faxPreviewTo => 'Scrivi un numero di fax o un nome per iniziare.';

  @override
  String get faxPrint => 'Stampa';

  @override
  String get faxPrintAgain => 'Stampa di nuovo';

  @override
  String faxPrintCancelled(String printer) {
    return 'Non stampato: $printer è stata rimossa.';
  }

  @override
  String get faxPrintElsewhere => 'Stampa su un\'altra stampante';

  @override
  String get faxPrintElsewhereNone => 'Nessun\'altra stampante è pronta.';

  @override
  String faxPrintFailed(String printer) {
    return 'Non stampato su $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Stampato su $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'In stampa su $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Forse già stampato su $printer. Controlla lì prima di stamparlo di nuovo.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'In attesa di $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Scarta';

  @override
  String get faxPrintoutsDiscardMessage => 'Vengono eliminate da questo computer. Stampale di nuovo per inviarle.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Scartare la stampa in attesa?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Scartare $count stampe in attesa?';
  }

  @override
  String get faxPrintoutsJoin => 'Aggiungi le sue pagine a questo fax';

  @override
  String faxPrintoutsMoreOne(String count) {
    return 'Altra stampa in attesa: $count';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return 'Altre stampe in attesa: $count';
  }

  @override
  String get faxPrintoutsOpen => 'Apri';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count stampa in attesa dalle $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count stampe in attesa dalle $time';
  }

  @override
  String get faxProgressConnected => 'Connesso';

  @override
  String get faxProgressDialling => 'Composizione';

  @override
  String faxProgressFailed(String reason) {
    return 'Non inviato. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Non ricevuto. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Ricezione pagina $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, nuovo tentativo alle $time ($attempt di $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Invio pagina $page di $pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Invio pagina $page di $pages';
  }

  @override
  String get faxProgressWaiting => 'In attesa di invio';

  @override
  String get faxReasonBusy => 'Occupato';

  @override
  String get faxReasonCallLimit => 'Limite di chiamate raggiunto';

  @override
  String get faxReasonFailed => 'Non riuscito';

  @override
  String get faxReasonFaxFailed => 'I fax non si sono capiti';

  @override
  String get faxReasonHungUp => 'L\'altra parte ha riagganciato';

  @override
  String get faxReasonNoAnswer => 'Nessuna risposta';

  @override
  String get faxReasonTimeout => 'Troppo lungo';

  @override
  String get faxReasonTrunksFailed => 'Nessuna linea libera';

  @override
  String get faxReasonUnavailable => 'Non raggiungibile';

  @override
  String get faxReceived => 'ricevuto';

  @override
  String get faxRefuseCorrupt => 'Un file non si può leggere. Aprilo, salvalo come PDF e aggiungilo di nuovo.';

  @override
  String get faxRefuseFailed => 'Il fax non si può preparare. Riprova tra un momento.';

  @override
  String get faxRefuseNoExtension => 'Per inviare fax ti serve un interno. Chiedilo a un amministratore.';

  @override
  String get faxRefuseNumber => 'Questo non è un numero di fax. Controllalo e scrivilo di nuovo.';

  @override
  String get faxRefusePdf =>
      'Questo server non legge i PDF. Aggiungi le pagine come immagini o chiedi a un amministratore di installare poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'I file superano $size. Togline alcuni o scansionali a risoluzione più bassa.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Un fax ha al massimo $pages pagine. Togli delle pagine o invia due fax.';
  }

  @override
  String get faxRefuseUnsupported =>
      'Questo file non è un PDF né un\'immagine. Salvalo come PDF e aggiungilo di nuovo.';

  @override
  String get faxRetried => 'Il fax viene inviato di nuovo.';

  @override
  String get faxScan => 'Scansiona';

  @override
  String get faxScanAgain => 'Rifai';

  @override
  String get faxScanCrop => 'Trascina gli angoli sui bordi della pagina.';

  @override
  String faxScanName(String page) {
    return 'Scansione $page';
  }

  @override
  String get faxScanUse => 'Usa pagina';

  @override
  String get faxSearch => 'Cerca fax';

  @override
  String get faxSearchPlaceholder => 'Nome, numero o oggetto';

  @override
  String get faxSend => 'Invia fax';

  @override
  String get faxSendAgain => 'Invia di nuovo';

  @override
  String get faxSendNow => 'Invia';

  @override
  String faxSendPagesOne(String count) {
    return 'Invia $count pagina';
  }

  @override
  String faxSendPagesOther(String count) {
    return 'Invia $count pagine';
  }

  @override
  String get faxSent => 'inviato';

  @override
  String get faxShare => 'Condividi PDF';

  @override
  String get faxStageDone => 'Fatto';

  @override
  String get faxStatusCancelled => 'Annullato';

  @override
  String get faxStop => 'Ferma il fax';

  @override
  String get faxSwitch => 'Segreteria o fax';

  @override
  String faxTabNew(String count) {
    return 'Segreteria e fax, $count nuovi';
  }

  @override
  String get faxTo => 'A';

  @override
  String get faxToChange => 'Scegli un altro destinatario';

  @override
  String get faxToPlaceholder => 'Numero di fax o nome';

  @override
  String get faxUnknownNumber => 'Numero sconosciuto';

  @override
  String get faxUnread => 'non letto';

  @override
  String forwardActiveAll(String number) {
    return 'Tutte le chiamate vanno al $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Le chiamate con linea occupata vanno al $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Le chiamate senza risposta vanno al $number';
  }

  @override
  String get forwardTurnOff => 'Disattiva';

  @override
  String forwardingAllCallers(String when) {
    return '$when: tutti i chiamanti';
  }

  @override
  String get forwardingAllCallersShort => 'Tutti i chiamanti';

  @override
  String get forwardingBoxUnknown => 'Una casella che non puoi vedere';

  @override
  String get forwardingBusyNow => 'Occupato';

  @override
  String get forwardingCallerPattern => 'Chiamanti';

  @override
  String get forwardingCallerPatternHint =>
      'Un numero, un interno, anonymous, o cifre con * all\'inizio o alla fine. Vuoto per tutti i chiamanti.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Chiamanti: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'L\'inoltro è stato modificato nel frattempo. Ora è mostrato lo stato attuale; rifai la tua modifica.';

  @override
  String get forwardingChooseBox => 'Scegli una casella';

  @override
  String get forwardingChooseExtension => 'Scegli un interno';

  @override
  String get forwardingColDays => 'Giorni';

  @override
  String get forwardingDaysEvery => 'Ogni giorno';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, dalle $from alle $to';
  }

  @override
  String get forwardingDaysWeekdays => 'Da lunedì a venerdì';

  @override
  String get forwardingDaysWeekend => 'Fine settimana';

  @override
  String get forwardingDid => 'Numero chiamato';

  @override
  String get forwardingDidHint => 'Solo le chiamate a questo numero. Vuoto per tutte le chiamate.';

  @override
  String forwardingDidLine(String number) {
    return 'A $number';
  }

  @override
  String get forwardingDndNote =>
      'Non disturbare non fa squillare nessun dispositivo. Le chiamate vanno dove dicono le regole qui sotto, o terminano. Per un\'ora dopo una chiamata di emergenza le chiamate dall\'esterno squillano comunque, perché potrebbero richiamare i soccorsi.';

  @override
  String get forwardingDuration => 'Per quanto tempo';

  @override
  String get forwardingDurationHint => 'Dopo questo tempo lo stato torna a quello precedente.';

  @override
  String get forwardingDurationNone => 'Finché non lo cambio';

  @override
  String get forwardingExceptionAdd => 'Aggiungi eccezione';

  @override
  String get forwardingExceptionAddTitle => 'Aggiungi eccezione';

  @override
  String get forwardingExceptionDelete => 'Elimina';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Eliminare l\'eccezione $name? Le sue chiamate seguono di nuovo le regole dello stato.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Elimina eccezione';

  @override
  String get forwardingExceptionDeleted => 'Eccezione eliminata.';

  @override
  String get forwardingExceptionDestination => 'Dove vanno le chiamate';

  @override
  String get forwardingExceptionEdit => 'Modifica';

  @override
  String get forwardingExceptionEditTitle => 'Modifica eccezione';

  @override
  String get forwardingExceptionName => 'Nome';

  @override
  String get forwardingExceptionNameHint => 'Per ritrovarla, ad esempio Ufficio di Amburgo.';

  @override
  String get forwardingExceptionSave => 'Salva eccezione';

  @override
  String get forwardingExceptionSaved => 'Eccezione salvata.';

  @override
  String get forwardingExceptionUnnamed => 'Senza nome';

  @override
  String get forwardingExceptionsEmpty => 'Nessuna eccezione. Ogni chiamata segue le regole dello stato.';

  @override
  String get forwardingExceptionsNote =>
      'Le eccezioni vengono prima delle regole dello stato, in questo ordine. La prima che corrisponde a chiamante, numero e ora prende la chiamata.';

  @override
  String get forwardingExceptionsTitle => 'Eccezioni';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: chiamanti esterni';
  }

  @override
  String get forwardingFollowHours => 'Cambia lo stato con gli orari';

  @override
  String get forwardingFollowHoursHint => 'Uno stato impostato a mano vale fino al prossimo cambio degli orari.';

  @override
  String get forwardingFrom => 'Dalle';

  @override
  String get forwardingHoursInvalid => 'Inserisci entrambi gli orari, o nessuno, e due orari diversi.';

  @override
  String get forwardingHoursNote =>
      'Senza giorni vale ogni giorno. Senza orari vale l\'intera giornata. Gli orari sono nel fuso del reparto.';

  @override
  String get forwardingHoursTitle => 'Giorni e orari';

  @override
  String get forwardingIgnoreRingGroups => 'Escludimi dalle chiamate ai gruppi di squillo';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: chiamanti di questo centralino';
  }

  @override
  String get forwardingLoadFailed => 'Non è stato possibile caricare.';

  @override
  String get forwardingMessage => 'Messaggio';

  @override
  String get forwardingMessageHint => 'Gli altri lo vedono accanto al tuo stato, ad esempio Di ritorno alle 14.';

  @override
  String get forwardingMobileConfirm => 'Accetta le chiamate sul cellulare con 1';

  @override
  String get forwardingMobileConfirmHint =>
      'Il cellulare sente un tono e prende la chiamata con 1. Se risponde la segreteria del cellulare, la chiamata conta come senza risposta.';

  @override
  String get forwardingMobileNumber => 'Numero di cellulare';

  @override
  String get forwardingMobileNumberHint =>
      'Il numero che chiama Il mio cellulare. La chiamata esce come una che fai tu, con il tuo blocco chiamate.';

  @override
  String get forwardingMobileTitle => 'Il mio cellulare';

  @override
  String get forwardingMultipleCalls => 'Accetta altre chiamate durante una chiamata';

  @override
  String get forwardingMultipleCallsHint =>
      'Disattivato: mentre sei in chiamata, le nuove chiamate seguono la regola di occupato.';

  @override
  String get forwardingNameCustom1 => 'Nome del primo stato personale';

  @override
  String get forwardingNameCustom2 => 'Nome del secondo stato personale';

  @override
  String get forwardingNamesNote => 'I tuoi nomi per i due stati personali. Vuoto usa il nome del centralino.';

  @override
  String get forwardingNamesTitle => 'Nomi degli stati';

  @override
  String get forwardingNoExtension =>
      'Il tuo account non ha un interno, quindi né stato né inoltro. Chiedine uno a un amministratore.';

  @override
  String get forwardingOfficeHoursTitle => 'Orari';

  @override
  String get forwardingPickPlace => 'Scegli una destinazione';

  @override
  String get forwardingPush => 'Avvisa le app delle chiamate in arrivo';

  @override
  String get forwardingQueues => 'Code';

  @override
  String get forwardingQueuesHint =>
      'Cosa fa questo stato con i tuoi accessi alle code. Esci ti toglie dalle code e ti fa rientrare quando scegli uno stato che non disconnette.';

  @override
  String get forwardingQueuesKeep => 'Lasciali come sono';

  @override
  String get forwardingQueuesLogIn => 'Accedi alle mie code';

  @override
  String get forwardingQueuesLogOut => 'Esci dalle mie code';

  @override
  String get forwardingRebound => 'Fai squillare di nuovo qui se là nessuno risponde';

  @override
  String get forwardingRingDevices => 'Fai squillare i miei dispositivi';

  @override
  String get forwardingRingDevicesHint => 'Disattivato, ogni chiamata va subito alla regola senza risposta.';

  @override
  String get forwardingRingMobile => 'Fai squillare anche il mio cellulare';

  @override
  String get forwardingRingMobileHint => 'Serve un numero di cellulare qui sotto.';

  @override
  String get forwardingRingSeconds => 'Tempo di squillo in secondi';

  @override
  String get forwardingRingSecondsHint =>
      'Quanto squillano i dispositivi prima che una chiamata conti come senza risposta. 0 usa il tempo dell\'interno.';

  @override
  String get forwardingRingSecondsInvalid => 'Il tempo di squillo è 0 o da 5 a 600 secondi.';

  @override
  String get forwardingRulesNote =>
      'Scegli uno stato e indica dove vanno le sue chiamate. I chiamanti di questo centralino e quelli esterni possono andare in posti diversi.';

  @override
  String get forwardingRulesTitle => 'Inoltro per stato';

  @override
  String get forwardingSameForAll => 'Uguale per tutti i chiamanti';

  @override
  String get forwardingSave => 'Salva inoltro';

  @override
  String get forwardingSaveFailed => 'Non è stato possibile salvare l\'inoltro.';

  @override
  String get forwardingSaved => 'Inoltro salvato.';

  @override
  String get forwardingSendTo => 'Invia le chiamate a';

  @override
  String get forwardingSkipHolidays => 'Non nei giorni festivi';

  @override
  String get forwardingStatusCustom1 => 'Pausa pranzo';

  @override
  String get forwardingStatusCustom2 => 'Trasferta';

  @override
  String get forwardingTargetBusy => 'Segnale di occupato';

  @override
  String get forwardingTargetCallFlow => 'Flusso chiamate';

  @override
  String get forwardingTargetExtension => 'Un altro interno';

  @override
  String get forwardingTargetExternal => 'Numero esterno';

  @override
  String get forwardingTargetFax => 'Casella fax';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'A una regola di $status manca l\'interno o il numero.';
  }

  @override
  String get forwardingTargetMenu => 'Menu';

  @override
  String get forwardingTargetMissing => 'Scegli un interno o inserisci un numero.';

  @override
  String get forwardingTargetMyMobile => 'Il mio cellulare';

  @override
  String get forwardingTargetNone => 'Da nessuna parte, termina la chiamata';

  @override
  String get forwardingTargetQueue => 'Coda';

  @override
  String get forwardingTargetRingGroup => 'Gruppo di squillo';

  @override
  String get forwardingTargetUnknown => 'Una destinazione che non puoi vedere';

  @override
  String get forwardingTargetVoicemail => 'Segreteria';

  @override
  String get forwardingTo => 'Alle';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Fino al $at, poi $status';
  }

  @override
  String get forwardingWhenBreak => 'Durante le pause';

  @override
  String get forwardingWhenBusy => 'Se occupato';

  @override
  String get forwardingWhenBusyHint => 'Quando non accetti altre chiamate o ne rifiuti una.';

  @override
  String get forwardingWhenClosed => 'Fuori orario';

  @override
  String get forwardingWhenHoliday => 'Nei festivi';

  @override
  String get forwardingWhenNoAnswer => 'Se nessuno risponde';

  @override
  String get forwardingWhenNoAnswerHint => 'Dopo il tempo di squillo, o subito se nessun dispositivo squilla.';

  @override
  String get forwardingWhenOpen => 'In orario di apertura';

  @override
  String get forwardingWhenTimes => 'In certi giorni e orari';

  @override
  String get forwardingWhenUnregistered => 'Se nessun dispositivo è connesso';

  @override
  String get forwardingWhenUnregisteredHint => 'Quando nessuno dei tuoi telefoni, app o telefoni web è connesso.';

  @override
  String get hold => 'Attesa';

  @override
  String get keypad => 'Tastierino';

  @override
  String get knockAdmit => 'Ammetti';

  @override
  String knockCount(String count) {
    return 'In attesa: $count';
  }

  @override
  String get knockDeny => 'Rifiuta';

  @override
  String get knockFailed => 'Non ha funzionato. Riprova.';

  @override
  String get knockJoin => 'Partecipa';

  @override
  String knockMore(String count) {
    return 'Altri $count in attesa';
  }

  @override
  String get knockNone => 'Ora non aspetta nessuno';

  @override
  String get knockNotice => 'Qualcuno attende la tua riunione';

  @override
  String get knockPersonal => 'Stanza personale';

  @override
  String get knockTitle => 'Chi attende le tue riunioni';

  @override
  String get microphone => 'Microfono';

  @override
  String get mute => 'Muto';

  @override
  String get password => 'Password';

  @override
  String get phoneDeviceDisabled =>
      'Questo dispositivo è disattivato per le chiamate. Chiedi a un amministratore di attivarlo.';

  @override
  String get phoneDeviceRemoved =>
      'Questo dispositivo è stato rimosso. Riconnettiti per effettuare e ricevere chiamate qui.';

  @override
  String get phoneNoCalls => 'Al momento nessuna chiamata su questo dispositivo.';

  @override
  String get phoneReplaced => 'Il telefono è stato aperto in un\'altra copia di questa app.';

  @override
  String get phoneServerRefused => 'Il server non ha accettato questo dispositivo.';

  @override
  String get phoneSetupCopy => 'Copia link';

  @override
  String get phoneSetupExpired => 'Il link di configurazione è scaduto.';

  @override
  String get phoneSetupHide => 'Nascondi';

  @override
  String get phoneSetupLink => 'Link di configurazione dell’app';

  @override
  String get phoneSetupQr => 'Codice QR per configurare l’app';

  @override
  String get phoneSetupReplace => 'Sostituisci';

  @override
  String get phoneSetupScan =>
      'Scansiona questo codice nell’app NeoPBX. Il link funziona una sola volta e scade dopo cinque minuti.';

  @override
  String get phoneSetupShow => 'Mostra il codice QR';

  @override
  String get phoneSetupTitle => 'Configura l’app sul telefono';

  @override
  String get phoneSignInUnreadable =>
      'L\'app non riesce a leggere l\'accesso salvato. Sblocca il portachiavi o accedi di nuovo.';

  @override
  String get pushCheckBattery =>
      'Il risparmio batteria può impedire alle chiamate di squillare con NeoPBX in background.';

  @override
  String get pushCheckDoNotDisturb =>
      'Non disturbare trattiene le chiamate. Consenti le chiamate da chiunque per sentirle squillare.';

  @override
  String get pushCheckFullScreen => 'Le chiamate non possono occupare lo schermo quando il telefono è bloccato.';

  @override
  String get pushCheckMicrophone => 'Il microfono è disattivato per NeoPBX. L’altra persona non ti sente.';

  @override
  String get pushCheckNotifications =>
      'Le notifiche sono disattivate per NeoPBX. Con l’app chiusa le chiamate potrebbero non comparire.';

  @override
  String get pushChecksOk => 'Niente su questo telefono impedisce alle chiamate di squillare.';

  @override
  String get pushChecksText => 'Verifica che le chiamate arrivino su questo telefono con NeoPBX chiuso.';

  @override
  String get pushChecksTitle => 'Chiamate con l’app chiusa';

  @override
  String get pushEndedOffline => 'La chiamata è terminata mentre questo telefono era offline.';

  @override
  String get pushNewFax => 'Nuovo fax';

  @override
  String get pushNewVoicemail => 'Nuovo messaggio vocale';

  @override
  String get pushOnlyWhileOpen =>
      'Questa versione non ha un servizio push, quindi le chiamate arrivano solo mentre NeoPBX è aperta.';

  @override
  String get pushProvisionalCaller => 'Chiamata NeoPBX';

  @override
  String get pushTestButton => 'Invia una chiamata di prova a questo telefono';

  @override
  String get pushTestCallName => 'Chiamata di prova NeoPBX';

  @override
  String get pushTestLost =>
      'La chiamata di prova è partita dal centralino ma non ha raggiunto questo telefono. Controlla i punti sopra.';

  @override
  String get pushTestRang => 'La chiamata di prova ha squillato su questo telefono.';

  @override
  String get pushTestRefused =>
      'Il servizio push ha rifiutato la chiamata di prova. Chiedi all’amministratore di controllare il relay push.';

  @override
  String get pushTestSent => 'Chiudi l’app o blocca il telefono ora. La chiamata di prova squilla tra 10 secondi.';

  @override
  String get pushTestUnknown => 'Il centralino non può dire che fine ha fatto la chiamata di prova.';

  @override
  String get pushTestWaiting => 'La chiamata di prova è in arrivo.';

  @override
  String get queuesActionFailed => 'Non ha funzionato. Riprova.';

  @override
  String get queuesEndBreak => 'Termina pausa';

  @override
  String get queuesLogInAll => 'Connetti a tutte';

  @override
  String get queuesLogOutAll => 'Disconnetti da tutte';

  @override
  String get queuesLoggedIn => 'Connesso';

  @override
  String queuesLoggedInTo(String name) {
    return 'Connesso a $name';
  }

  @override
  String get queuesMineFailed => 'Impossibile caricare le tue code.';

  @override
  String get queuesOnBreakSince => 'In pausa dalle';

  @override
  String get queuesStateAvailable => 'Libero';

  @override
  String get queuesStateBusy => 'In chiamata';

  @override
  String get queuesStateLoggedOut => 'Disconnesso';

  @override
  String get queuesStateOnBreak => 'In pausa';

  @override
  String get queuesStateRinging => 'Squilla';

  @override
  String get queuesStateWrapUp => 'Post-chiamata';

  @override
  String get queuesTakeBreak => 'Fai una pausa';

  @override
  String get queuesTitle => 'Le mie code';

  @override
  String get readOnlyPage => 'Puoi vedere questa pagina, ma non modificarla.';

  @override
  String get recentAddContact => 'Aggiungi ai contatti';

  @override
  String get recentAll => 'Tutte';

  @override
  String get recentCallBack => 'Richiama';

  @override
  String get recentContactsDenied => 'Consenti i contatti nelle impostazioni del telefono per salvare questo numero.';

  @override
  String get recentCopyNumber => 'Copia numero';

  @override
  String get recentDetailFailed => 'Non è stato possibile caricare i dettagli della chiamata.';

  @override
  String get recentEarpiece => 'Capsula';

  @override
  String get recentElsewhere => 'Risposta da un\'altra persona';

  @override
  String get recentEmptyIncoming => 'Nessuna chiamata in entrata.';

  @override
  String get recentEmptyMissed => 'Nessuna chiamata persa.';

  @override
  String get recentEmptyOutgoing => 'Nessuna chiamata in uscita.';

  @override
  String get recentEmptyText => 'Qui compaiono le chiamate che fai e ricevi su qualsiasi tuo dispositivo.';

  @override
  String get recentEmptyTitle => 'Ancora nessuna chiamata';

  @override
  String get recentFactCall => 'Chiamata';

  @override
  String get recentFactDevice => 'Dispositivo';

  @override
  String get recentFactLength => 'Durata';

  @override
  String get recentFactLine => 'Linea';

  @override
  String get recentFactQuality => 'Qualità';

  @override
  String get recentFactQueue => 'Coda';

  @override
  String get recentFactWhen => 'Quando';

  @override
  String get recentHelpLine => 'Linea d\'aiuto';

  @override
  String get recentHiddenNumber => 'Numero nascosto';

  @override
  String get recentIncoming => 'In entrata';

  @override
  String get recentLoadFailed => 'Non è stato possibile caricare le chiamate.';

  @override
  String get recentLoadMore => 'Carica altri';

  @override
  String get recentMissed => 'Persa';

  @override
  String get recentMissedAsFax => 'Chiamata persa, sembrava un fax';

  @override
  String get recentNoExtension => 'Il tuo account non ha ancora un interno.';

  @override
  String get recentOpenDialPad => 'Apri il tastierino';

  @override
  String get recentOutgoing => 'In uscita';

  @override
  String get recentPause => 'Pausa';

  @override
  String get recentPlay => 'Riproduci';

  @override
  String get recentPlayerFailed => 'L\'audio non si è potuto riprodurre.';

  @override
  String get recentPosition => 'Posizione';

  @override
  String get recentRecordingForbidden => 'Non puoi ascoltare le registrazioni su questo server.';

  @override
  String get recentRecordingProcessing => 'La registrazione è in preparazione.';

  @override
  String get recentRecordingTitle => 'Registrazione';

  @override
  String get recentSavedContact => 'Salvato nei contatti';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Interlocutore $channel';
  }

  @override
  String get recentSummaryTitle => 'Riepilogo';

  @override
  String get recentTranscribe => 'Trascrivi';

  @override
  String get recentTranscriptLoadFailed => 'Impossibile caricare la trascrizione.';

  @override
  String get recentTranscriptNone => 'Non c\'è una trascrizione.';

  @override
  String get recentTranscriptPending => 'La trascrizione è in corso.';

  @override
  String get recentTranscriptSilent => 'Nessuno ha parlato.';

  @override
  String get recentTranscriptTitle => 'Trascrizione';

  @override
  String get record => 'Registra';

  @override
  String get recordingsActionFailed => 'Non ha funzionato. Riprova.';

  @override
  String recordingsBetween(String from, String to) {
    return 'Da $from a $to';
  }

  @override
  String get recordingsDelete => 'Elimina';

  @override
  String get recordingsDeleteConfirm =>
      'La registrazione viene eliminata sul server e nell\'archivio. Non si può annullare.';

  @override
  String get recordingsDeleteTitle => 'Eliminare questa registrazione?';

  @override
  String get recordingsEmpty => 'Nessuna chiamata è stata ancora registrata.';

  @override
  String get recordingsLoadFailed => 'Le registrazioni non si sono potute caricare.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: non registrato';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: non registrato da $from in poi';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: non registrato da $from a $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: non registrato fino a $to';
  }

  @override
  String get recordingsNotPlayable => 'Questa registrazione non ha un file da riprodurre.';

  @override
  String get recordingsTitle => 'Registrazioni';

  @override
  String get recoveryCode => 'Codice di recupero';

  @override
  String get refresh => 'Aggiorna';

  @override
  String get retry => 'Riprova';

  @override
  String get save => 'Salva';

  @override
  String get sessionsAppHeading => 'Sessioni delle app';

  @override
  String get sessionsBrowserHeading => 'Sessioni del browser';

  @override
  String get sessionsBrowserWebOnly =>
      'Le sessioni del browser possono essere viste e terminate solo nella console web.';

  @override
  String get sessionsEmpty => 'Nessuna sessione.';

  @override
  String get sessionsEnd => 'Chiudi';

  @override
  String get sessionsEndFailed => 'Impossibile chiudere la sessione.';

  @override
  String get sessionsEndThisPhone =>
      'Questo disconnette questo telefono da questo centralino. Puoi accedere di nuovo più tardi.';

  @override
  String sessionsLastSeen(String time) {
    return 'Ultima attività: $time';
  }

  @override
  String get sessionsLoadFailed => 'Impossibile caricare le sessioni.';

  @override
  String get sessionsOwnNote => 'Dove il tuo account ha ora un accesso attivo.';

  @override
  String get sessionsSignOutEverywhere => 'Esci ovunque…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Ogni sessione del tuo account termina, anche questa. Poi accedi di nuovo.';

  @override
  String sessionsStartedAt(String date) {
    return 'Accesso $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Accesso $date da $ip';
  }

  @override
  String get sessionsTitle => 'Sessioni';

  @override
  String get sessionsUnknownDevice => 'Browser sconosciuto';

  @override
  String get settingsAbout => 'Informazioni';

  @override
  String get settingsAllowNotifications => 'Consenti le notifiche';

  @override
  String get settingsAppLock => 'Blocco app';

  @override
  String get settingsAppLock15m => '15 minuti';

  @override
  String get settingsAppLock1m => '1 minuto';

  @override
  String get settingsAppLock30m => '30 minuti';

  @override
  String get settingsAppLock5m => '5 minuti';

  @override
  String get settingsAppLockAfter => 'Blocca dopo';

  @override
  String get settingsAppLockHint =>
      'Blocca l’apertura dell’app con impronta digitale, riconoscimento facciale o blocco schermo del telefono e nasconde i contenuti nel selettore app. Le chiamate in arrivo e le notifiche continuano a essere mostrate.';

  @override
  String get settingsAppLockImmediately => 'Subito';

  @override
  String get settingsAppLockUnavailable =>
      'Configura prima impronta digitale, riconoscimento facciale o blocco schermo nelle impostazioni del telefono.';

  @override
  String get settingsAppLockedReason => 'Sblocca NeoPBX';

  @override
  String get settingsAppLockedTitle => 'NeoPBX è bloccato';

  @override
  String get settingsAppUnlock => 'Sblocca';

  @override
  String get settingsAppearance => 'Aspetto';

  @override
  String get settingsCallWaiting => 'Avviso di chiamata';

  @override
  String get settingsCalls => 'Chiamate';

  @override
  String get settingsClose => 'Chiudi le impostazioni';

  @override
  String get settingsDefaultRoute => 'Uscita audio predefinita';

  @override
  String get settingsDeviceOffline => 'Non in linea';

  @override
  String get settingsDeviceOnline => 'In linea';

  @override
  String get settingsDevicesEmpty => 'Nessun dispositivo registrato.';

  @override
  String get settingsDevicesHeading => 'Dispositivi registrati';

  @override
  String get settingsDevicesNoPermission =>
      'Solo gli amministratori possono visualizzare i dispositivi di questo centralino.';

  @override
  String get settingsDiagnostics => 'Salva diagnostica';

  @override
  String get settingsDiagnosticsFailed => 'Impossibile salvare il file di diagnostica.';

  @override
  String get settingsDiagnosticsHint => 'Scrive un file senza token, numeri di telefono o nomi.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Diagnostica salvata in $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Se una chiamata è andata male, salva questo subito dopo e invia il file a chi gestisce il vostro centralino.';

  @override
  String get settingsForwarding => 'Deviazione chiamate';

  @override
  String get settingsForwardingTitle => 'Stato e deviazione';

  @override
  String get settingsGallery => 'Galleria dei componenti';

  @override
  String get settingsInputLevel => 'Livello di ingresso';

  @override
  String get settingsLanguage => 'Lingua';

  @override
  String get settingsLicences => 'Licenze';

  @override
  String get settingsLicencesNotices => 'Avvisi di terze parti';

  @override
  String get settingsLicencesPackages => 'Pacchetti';

  @override
  String get settingsMoveDown => 'Sposta in basso';

  @override
  String get settingsMoveUp => 'Sposta in alto';

  @override
  String get settingsNoiseDefault => 'Riduzione del rumore predefinita';

  @override
  String get settingsNotifications => 'Notifiche';

  @override
  String get settingsNotifyCalls => 'Chiamate in arrivo';

  @override
  String get settingsNotifyFax => 'Fax';

  @override
  String get settingsNotifyHidePreview => 'Nascondi mittente e testo del messaggio';

  @override
  String get settingsNotifyHidePreviewHint => 'Mostra solo NeoPBX e Nuovo messaggio, senza risposta rapida.';

  @override
  String get settingsNotifyMeetings => 'Riunioni';

  @override
  String get settingsNotifyMessages => 'Messaggi';

  @override
  String get settingsNotifyMissed => 'Chiamate perse';

  @override
  String get settingsNotifyOngoing => 'Chiamate in corso';

  @override
  String get settingsNotifyPermissionOff => 'Le notifiche sono disattivate nelle impostazioni del telefono.';

  @override
  String get settingsNotifyVoicemail => 'Segreteria';

  @override
  String get settingsOpenPhoneSettings => 'Apri impostazioni del telefono';

  @override
  String get settingsPermissionDefault => 'Non ancora chiesto';

  @override
  String get settingsPermissionDenied => 'Bloccato';

  @override
  String get settingsPermissionGranted => 'Consentito';

  @override
  String get settingsPhoneCallList => 'Mostra le chiamate nella cronologia del telefono';

  @override
  String get settingsPhoneSystemActive => 'Il tastierino chiama da qui';

  @override
  String get settingsPhoneSystemName => 'Nome su questo telefono';

  @override
  String get settingsPhoneSystemRename => 'Rinomina';

  @override
  String get settingsPhoneSystemRenameTitle => 'Rinomina centralino';

  @override
  String get settingsPlayTone => 'Riproduci la suoneria';

  @override
  String get settingsRemove => 'Rimuovi da questo telefono';

  @override
  String get settingsRemoveEmergency => 'È in corso una chiamata di emergenza. Prima riaggancia.';

  @override
  String get settingsRemoveText =>
      'L’app si disconnette e dimentica questo centralino. Puoi aggiungerlo di nuovo più tardi.';

  @override
  String settingsRemoveTitle(String name) {
    return 'Rimuovere $name?';
  }

  @override
  String get settingsRingTone => 'Suoneria';

  @override
  String get settingsRingToneSystem => 'Predefinita del telefono';

  @override
  String get settingsRouteBluetooth => 'Bluetooth o auricolare';

  @override
  String get settingsRouteEarpiece => 'Telefono';

  @override
  String get settingsRouteSpeaker => 'Altoparlante';

  @override
  String get settingsRunSetup => 'Esegui di nuovo la configurazione';

  @override
  String get settingsSameAsPhone => 'Come il telefono';

  @override
  String get settingsSecurity => 'Sicurezza';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: server $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: versione non disponibile';
  }

  @override
  String get settingsSessionsAndDevices => 'Sessioni e dispositivi';

  @override
  String get settingsSessionsThisPhone => 'Questo telefono';

  @override
  String get settingsSignInAgain => 'Accedi di nuovo';

  @override
  String get settingsSignOutAfterCall => 'Esce al termine della chiamata.';

  @override
  String get settingsSignOutNotDeleted =>
      'Disconnesso. L\'accesso salvato non è ancora stato eliminato da questo dispositivo. NeoPBX riproverà.';

  @override
  String get settingsSignOutPhone => 'Disconnetti da questo telefono';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Non riceverai più chiamate da $name su questo telefono finché non accedi di nuovo.';
  }

  @override
  String get settingsSmartPaste => 'Incolla intelligente';

  @override
  String get settingsSmartPasteHint =>
      'Proponi di chiamare o incollare quando negli appunti c\'è un numero di telefono.';

  @override
  String get settingsStaySignedIn => 'Resta connesso';

  @override
  String get settingsStopTest => 'Ferma';

  @override
  String get settingsTestMic => 'Prova il microfono';

  @override
  String get settingsTestSpeaker => 'Riproduci un tono di prova';

  @override
  String get settingsTitle => 'Impostazioni';

  @override
  String get settingsToneBright => 'Vivace';

  @override
  String get settingsToneChord => 'Accordo';

  @override
  String get settingsToneClassic => 'Classica';

  @override
  String get settingsToneSoft => 'Morbida';

  @override
  String settingsVersion(String version) {
    return 'Versione $version';
  }

  @override
  String get settingsVibration => 'Vibrazione';

  @override
  String get setupAudioText => 'Di’ qualcosa. La barra si muove quando il microfono ti sente.';

  @override
  String get setupAudioTitle => 'Prova l’audio';

  @override
  String get setupMicAllow => 'Consenti microfono';

  @override
  String get setupMicAllowed => 'Microfono consentito.';

  @override
  String get setupMicText =>
      'NeoPBX ha bisogno del microfono per fare e ricevere chiamate. L’audio viene inviato solo durante una chiamata.';

  @override
  String get setupNotificationsAllowed => 'Notifiche consentite.';

  @override
  String get setupNotificationsText =>
      'NeoPBX usa le notifiche per avvisarti di chiamate in arrivo, messaggi e segreteria.';

  @override
  String get setupPlayTestSound => 'Riproduci un suono di prova';

  @override
  String get setupSkip => 'Salta';

  @override
  String get setupStart => 'Inizia';

  @override
  String setupStep(String current, String total) {
    return 'Passaggio $current di $total';
  }

  @override
  String get setupSystemText =>
      'Le chiamate dal tastierino passano da questo centralino. Puoi aggiungerne un altro più tardi nelle Impostazioni.';

  @override
  String get setupSystemTitle => 'Scegli il tuo centralino';

  @override
  String get signIn => 'Accedi';

  @override
  String get signInAddressNotAllowed => 'Questo centralino non è raggiungibile dal tuo indirizzo.';

  @override
  String get signInCode => 'Codice';

  @override
  String get signInCodeText =>
      'Apri l’app di autenticazione e inserisci le sei cifre che mostra per questo centralino.';

  @override
  String get signInCodeTitle => 'Inserisci il codice';

  @override
  String get signInEnrolAccountNote =>
      'Assicurati di fidarti di questo centralino prima di continuare. Il telefono accederà all’account che ha creato il codice.';

  @override
  String get signInEnrolCameraDenied =>
      'Consenti l’accesso alla fotocamera nelle impostazioni del telefono per scansionare un codice QR, oppure importa un file di configurazione.';

  @override
  String get signInEnrolCameraUnavailable =>
      'Nessuna fotocamera disponibile su questo dispositivo. Importa invece un file di configurazione.';

  @override
  String get signInEnrolConfirm => 'Accedi a questo centralino';

  @override
  String get signInEnrolExpired =>
      'Questo codice di configurazione è scaduto o è già stato usato. Creane uno nuovo nella console web e riprova.';

  @override
  String get signInEnrolInvalid => 'Questo codice o file di configurazione non è valido.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Questo telefono ha già $account su questo centralino. Continuando sostituirai quell’accesso.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Centralino: $host';
  }

  @override
  String get signInEnrolTitle => 'Conferma configurazione';

  @override
  String get signInErrorUnknown => 'Qualcosa è andato storto. Riprova.';

  @override
  String get signInImportFile => 'Importa file di configurazione';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Account: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Questo codice non funziona. Chiedine uno nuovo a chi te l\'ha dato.';

  @override
  String get signInInviteNeedsBrowser =>
      'Questo centralino richiede un secondo fattore che questa app non può configurare. Apri il link in un browser per scegliere la password, poi accedi qui.';

  @override
  String get signInInviteNote => 'Continua solo se sei tu e ti fidi di questo centralino. Dopo scegli come accedere.';

  @override
  String get signInInviteTitle => 'Il tuo invito';

  @override
  String get signInMustEnrol =>
      'Il tuo centralino chiede prima un secondo fattore. Configuralo nella console web, poi accedi qui.';

  @override
  String get signInNoKeyring =>
      'Questo computer non ha un portachiavi per custodire il tuo accesso. Configura GNOME Keyring o KWallet e riprova.';

  @override
  String get signInNoMethods => 'Questo centralino non offre alcun modo per accedere da questa app.';

  @override
  String get signInOtherAddress => 'Usa un altro indirizzo';

  @override
  String get signInPasskey => 'Accedi con una passkey';

  @override
  String get signInPasskeyFailed => 'L\'accesso con la passkey non ha funzionato.';

  @override
  String get signInPasskeyNone => 'Nessuna passkey per questo centralino trovata su questo telefono.';

  @override
  String signInPresetServer(String host) {
    return 'L\'amministratore ha impostato questo server: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Accedi con $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'L’accesso tramite $name non si è concluso.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Questo centralino non può ancora far accedere l’app tramite $name. Accedi con la password o chiedi al tuo amministratore.';
  }

  @override
  String get signInRecoverySaved => 'Li ho salvati';

  @override
  String get signInRecoveryText =>
      'Ogni codice ti fa accedere una volta se perdi questo telefono. Conservali in un posto sicuro. Li vedi solo ora.';

  @override
  String get signInRecoveryTitle => 'Salva i codici di recupero';

  @override
  String get signInScanQr => 'Scansiona codice QR';

  @override
  String get signInSessionAfterCall => 'La sessione è terminata. Accedi di nuovo dopo questa chiamata.';

  @override
  String get signInSessionEnded => 'La tua sessione è terminata sul server, quindi devi accedere di nuovo.';

  @override
  String get signInSessionMigrated => 'L’app ha aggiornato il metodo di accesso, quindi devi accedere di nuovo.';

  @override
  String get signInSessionNotSaved =>
      'Non è stato possibile salvare il nuovo accesso su questo dispositivo. Sblocca il dispositivo o il suo portachiavi, controlla lo spazio di archiviazione, poi accedi di nuovo.';

  @override
  String get signInSessionReused =>
      'È stata usata una copia precedente di questo accesso, quindi è stato chiuso per sicurezza. Accedi di nuovo e controlla in Sessioni i dispositivi che non conosci.';

  @override
  String get signInSessionUnknown => 'Questo centralino non riconosce più questo accesso. Accedi di nuovo.';

  @override
  String get signInSetupNewPassword => 'Nuova password';

  @override
  String get signInSetupPasskey => 'Usa una passkey su questo telefono';

  @override
  String get signInSetupPasswordMismatch => 'Le due password sono diverse.';

  @override
  String get signInSetupRepeatPassword => 'Ripeti la password';

  @override
  String get signInSetupSavePassword => 'Salva password';

  @override
  String get signInSetupText =>
      'D\'ora in poi accedi con questo. Nessun altro lo conosce, nemmeno il tuo amministratore.';

  @override
  String get signInSetupTitle => 'Scegli come accedere';

  @override
  String signInTitle(String name) {
    return 'Accedi a $name';
  }

  @override
  String get signInUseAppCode => 'Usa il codice dell’app';

  @override
  String get signInUseRecovery => 'Usa un codice di recupero';

  @override
  String get signOut => 'Esci';

  @override
  String get speaker => 'Altoparlante';

  @override
  String get speechMakeTranscript => 'Trascrivi';

  @override
  String get speechMakeTranscriptAgain => 'Trascrivi di nuovo';

  @override
  String get speechSummaryPending => 'Il riepilogo è in scrittura.';

  @override
  String get speechSummaryTitle => 'Riepilogo';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Nessuna trascrizione: $reason';
  }

  @override
  String get speechTranscriptPending => 'La trascrizione è in corso.';

  @override
  String get speechTranscriptSilent => 'Nessuno ha parlato.';

  @override
  String get speechTranscriptTitle => 'Trascrizione';

  @override
  String get statusActive => 'Attivo';

  @override
  String get statusAvailable => 'Disponibile';

  @override
  String get statusAvailableDetail => 'Le chiamate squillano su tutti i tuoi dispositivi';

  @override
  String get statusAway => 'Assente';

  @override
  String get statusAwayDetail => 'Le chiamate squillano ancora, il team vede che sei assente';

  @override
  String statusChange(String status) {
    return 'Il tuo stato: $status. Cambia stato';
  }

  @override
  String get statusClear => 'Cancella stato';

  @override
  String get statusCustomTime => 'Scegli un orario';

  @override
  String get statusDnd => 'Non disturbare';

  @override
  String get statusDndDetail => 'Le chiamate vanno in segreteria';

  @override
  String get statusDuration1h => '1 ora';

  @override
  String get statusDuration2h => '2 ore';

  @override
  String get statusDuration30m => '30 minuti';

  @override
  String get statusDuration4h => '4 ore';

  @override
  String get statusDuration8h => '8 ore';

  @override
  String get statusNoRingDetail => 'Le chiamate non squillano sui tuoi dispositivi';

  @override
  String get statusRevertTo => 'Poi torna a';

  @override
  String get statusSave => 'Salva';

  @override
  String get statusTitle => 'Il tuo stato';

  @override
  String statusUntilShort(String time) {
    return 'fino alle $time';
  }

  @override
  String get stayChannel => 'Connessione';

  @override
  String get stayConnecting => 'Connessione in corso';

  @override
  String stayMissed(String time) {
    return 'NeoPBX era fermo. Le chiamate non hanno squillato da: $time.';
  }

  @override
  String get stayOffline => 'Le chiamate ora non squillano';

  @override
  String get stayOpenAgain => 'Apri NeoPBX per riconnetterti.';

  @override
  String get stayReady => 'Pronto per le chiamate';

  @override
  String get staySetting => 'Resta connesso per le chiamate';

  @override
  String get staySettingText =>
      'Questa app non ha un servizio push, quindi resta connessa per squillare anche da chiusa. Questo consuma batteria.';

  @override
  String staySystemsAway(String names) {
    return 'Non connesso a $names';
  }

  @override
  String get stepUpCode => 'Codice della tua app';

  @override
  String get stepUpCodeHint => 'Oppure uno dei tuoi codici di recupero.';

  @override
  String get stepUpCodeRequired => 'Inserisci il codice.';

  @override
  String get stepUpConfirm => 'Conferma';

  @override
  String get stepUpFailed => 'La password o il codice è errato.';

  @override
  String get stepUpMessage => 'Questa modifica richiede di nuovo la tua password.';

  @override
  String get stepUpPasskey => 'Usa una passkey';

  @override
  String get stepUpPasskeyFailed => 'Non ha funzionato. Una chiave di sicurezza senza PIN richiede anche la password.';

  @override
  String get stepUpPassword => 'La tua password';

  @override
  String get stepUpPasswordRequired => 'Inserisci la tua password.';

  @override
  String stepUpProvider(String name) {
    return 'Conferma presso $name che sei tu. Si apre nel browser e poi torni all\'app.';
  }

  @override
  String get stepUpProviderContinue => 'Continua';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Nessun browser su questo dispositivo ha potuto aprire $name. Installa o attiva un browser e riprova.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name ha confermato che sei tu, ma non ha detto quando hai effettuato l\'accesso, quindi NeoPBX non può accettarlo. Un amministratore deve far inviare a $name l\'ora di accesso.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name non ti ha chiesto di accedere di nuovo, quindi non ha potuto confermare che sei tu. Esci da $name, accedi di nuovo e riprova.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Hai effettuato l\'accesso a $name come un\'altra persona. Accedi con il tuo account e riprova.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name non ha confermato che sei tu. L\'accesso è stato annullato o rifiutato.';
  }

  @override
  String get stepUpProviderSignedOut => 'Nel frattempo sei stato disconnesso. Accedi di nuovo e ripeti la modifica.';

  @override
  String get stepUpProviderTooLate => 'La conferma ha richiesto troppo tempo. Riprova.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name non è raggiungibile in questo momento. Riprova tra poco.';
  }

  @override
  String get stepUpTitle => 'Conferma che sei tu';

  @override
  String get stop => 'Ferma';

  @override
  String get systemsAdd => 'Aggiungi un centralino';

  @override
  String systemsDetail(String name, String number) {
    return '$name, interno $number';
  }

  @override
  String get systemsHeading => 'Centralini';

  @override
  String get systemsSignedOut => 'Disconnesso';

  @override
  String get systemsTitle => 'Centralino';

  @override
  String get tabsChat => 'Chat';

  @override
  String get tabsContacts => 'Contatti';

  @override
  String get tabsFax => 'Fax';

  @override
  String get tabsRecent => 'Recenti';

  @override
  String tabsRecentCount(String count) {
    return 'Recenti ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Recenti, $count perse';
  }

  @override
  String get tabsTeam => 'Team';

  @override
  String get tabsVoicemail => 'Segreteria';

  @override
  String get teamAllDepartments => 'Tutti i reparti';

  @override
  String get teamChatAction => 'Chat';

  @override
  String get teamDepartment => 'Reparto';

  @override
  String get teamEmptyText => 'Qui compaiono i tuoi colleghi e il loro stato.';

  @override
  String get teamEmptyTitle => 'Nessun collega da mostrare';

  @override
  String get teamEveryone => 'Tutti';

  @override
  String teamExtensionLine(String number) {
    return 'Interno $number';
  }

  @override
  String get teamFavourite => 'Preferito';

  @override
  String get teamFavouriteFailed => 'Impossibile salvare il preferito. Riprova.';

  @override
  String get teamFavourites => 'Preferiti';

  @override
  String get teamFavouritesOnly => 'Mostra solo i preferiti';

  @override
  String get teamLoadFailed => 'Non è stato possibile caricare i colleghi.';

  @override
  String get teamNobodyMatches => 'Nessuno nel team corrisponde.';

  @override
  String get teamNumbers => 'Numeri';

  @override
  String get teamPresenceOffline => 'Offline';

  @override
  String get teamPresenceOnCall => 'In chiamata';

  @override
  String get teamPresenceOnHold => 'In attesa';

  @override
  String get teamPresenceRinging => 'Squilla';

  @override
  String get teamQueueBreak => 'In pausa';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, nessuno in attesa';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count in attesa';
  }

  @override
  String get teamSearch => 'Cerca nel team';

  @override
  String get teamStatusCustom1 => 'Pranzo';

  @override
  String get teamStatusCustom2 => 'Trasferta';

  @override
  String get teamStatusNote => 'Stato';

  @override
  String get themeDark => 'Scuro';

  @override
  String get themeLight => 'Chiaro';

  @override
  String get today => 'Oggi';

  @override
  String get undo => 'Annulla';

  @override
  String get updateAllow => 'Android chiede una volta se NeoPBX può installare i propri aggiornamenti.';

  @override
  String get updateAllowButton => 'Consenti';

  @override
  String get updateBlocked => 'Questo telefono non consente l\'aggiornamento. Chiedi al tuo amministratore.';

  @override
  String get updateBusy => 'Non durante una chiamata o mentre un fax è in invio. Riprova dopo.';

  @override
  String get updateByAdmin => 'Il tuo amministratore aggiorna questa app.';

  @override
  String updateDeveloper(String version) {
    return 'Android non ha accettato la versione $version: Google non conosce ancora il suo sviluppatore. Le opzioni sviluppatore del telefono possono consentire queste app.';
  }

  @override
  String get updateInstall => 'Aggiorna';

  @override
  String get updateInstallText =>
      'NeoPBX si chiude per un momento. Le chiamate squillano di nuovo subito dopo, anche prima che tu lo apra.';

  @override
  String get updateLook => 'Cerca aggiornamenti';

  @override
  String get updateLooking => 'Ricerca di aggiornamenti…';

  @override
  String get updateNetwork =>
      'Android non ha potuto controllare l\'aggiornamento. Connetti il telefono a internet e riprova.';

  @override
  String get updateNoPackage => 'La nuova versione non ha un pacchetto per questo dispositivo.';

  @override
  String get updateNoSpace => 'Su questo telefono non c\'è abbastanza spazio per l\'aggiornamento.';

  @override
  String get updateOtherApp => 'L\'app che ha installato NeoPBX lo aggiorna anche.';

  @override
  String get updateOwnBuild => 'Questa copia non è di NeoPBX, quindi non ne riceve gli aggiornamenti.';

  @override
  String updateReady(String version) {
    return 'La versione $version è pronta.';
  }

  @override
  String get updateTitle => 'Aggiornamenti';

  @override
  String get updateUpToDate => 'NeoPBX è aggiornato.';

  @override
  String updateWaitsWifi(String version) {
    return 'È uscita la versione $version. Si scarica quando il telefono è in Wi-Fi.';
  }

  @override
  String get updateWifiOnly => 'Scarica solo con il Wi-Fi';

  @override
  String get username => 'Nome utente';

  @override
  String get voicemailAccessDenied => 'Non hai il permesso di vedere o modificare questa segreteria.';

  @override
  String get voicemailActionFailed => 'Non ha funzionato. Riprova.';

  @override
  String get voicemailActiveGreeting => 'Messaggio di benvenuto attivo';

  @override
  String get voicemailAudioFailed => 'Impossibile riprodurre la registrazione. Riprova.';

  @override
  String get voicemailAudioOutput => 'Uscita audio';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Uscita audio: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Disattivata: chi chiama non può lasciare messaggi';

  @override
  String get voicemailBoxPicker => 'Casella';

  @override
  String get voicemailCallBack => 'Richiama';

  @override
  String get voicemailChatUnavailable => 'Impossibile aprire la chat con questo collega.';

  @override
  String get voicemailColCaller => 'Chiamante';

  @override
  String get voicemailColLength => 'Durata';

  @override
  String get voicemailColReceived => 'Ricevuto';

  @override
  String get voicemailDelete => 'Elimina messaggio';

  @override
  String get voicemailDeletedDone => 'Il messaggio è stato eliminato.';

  @override
  String get voicemailDeliveryAttach => 'Un\'e-mail con la registrazione';

  @override
  String get voicemailDeliveryAttachDelete => 'Un\'e-mail con la registrazione, poi eliminarla';

  @override
  String get voicemailDeliveryNone => 'Nessuna e-mail';

  @override
  String get voicemailDeliveryNotify => 'Un\'e-mail con un link';

  @override
  String get voicemailEarpiece => 'Capsula auricolare';

  @override
  String get voicemailEmptyFiltered => 'Nessun messaggio corrisponde al filtro.';

  @override
  String get voicemailEmptyText => 'Qui compaiono i messaggi per te e le caselle che puoi ascoltare.';

  @override
  String get voicemailEmptyTitle => 'Nessun messaggio';

  @override
  String get voicemailFilterAll => 'Tutti';

  @override
  String get voicemailFilterHeard => 'Ascoltati';

  @override
  String get voicemailFilterNew => 'Nuovi';

  @override
  String get voicemailForward => 'Inoltra';

  @override
  String get voicemailForwardHint => 'La casella riceve una copia; questa mantiene il messaggio.';

  @override
  String get voicemailForwardPick => 'Scegli una casella';

  @override
  String get voicemailForwardTitle => 'Inoltra il messaggio';

  @override
  String voicemailForwardedDone(String box) {
    return 'Una copia è andata a $box.';
  }

  @override
  String get voicemailGreetingBusy => 'Al telefono';

  @override
  String get voicemailGreetingBusyHint => 'Si sente mentre sei in un\'altra chiamata.';

  @override
  String get voicemailGreetingByPhone => 'Registrato al telefono';

  @override
  String get voicemailGreetingDefault => 'Annuncio predefinito';

  @override
  String get voicemailGreetingDelete => 'Elimina annuncio';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Eliminare l\'annuncio $greeting? Tornerà l\'annuncio predefinito.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Eliminare questo annuncio?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'L\'annuncio $greeting è stato eliminato.';
  }

  @override
  String get voicemailGreetingName => 'Il tuo nome';

  @override
  String get voicemailGreetingNameHint => 'Detto nell\'annuncio predefinito al posto del numero.';

  @override
  String get voicemailGreetingRecordedState => 'Registrato';

  @override
  String get voicemailGreetingTemporary => 'Temporaneo';

  @override
  String get voicemailGreetingTemporaryHint => 'Si sente al posto degli altri finché è attivo, per esempio in ferie.';

  @override
  String get voicemailGreetingUnavailable => 'Non disponibile';

  @override
  String get voicemailGreetingUnavailableHint => 'Si sente quando nessuno risponde o nessun telefono è online.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'L\'annuncio $greeting è stato salvato.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Caricato';

  @override
  String get voicemailGreetingsFailed => 'Non è stato possibile caricare gli annunci.';

  @override
  String get voicemailGroupAdmin => 'Casella';

  @override
  String get voicemailGroupMenu => 'Menu di accesso';

  @override
  String get voicemailGroupMenuDesc =>
      'Componi *97 su un telefono, oppure chiama da fuori e inserisci la casella e il suo PIN.';

  @override
  String get voicemailGroupTemporary => 'Annuncio temporaneo';

  @override
  String get voicemailHeadphones => 'Cuffie';

  @override
  String get voicemailLanguageDe => 'Tedesco';

  @override
  String get voicemailLanguageDefault => 'Come il reparto';

  @override
  String get voicemailLanguageEn => 'Inglese';

  @override
  String get voicemailListFailed => 'Non è stato possibile caricare i messaggi.';

  @override
  String get voicemailListen => 'Ascolta';

  @override
  String get voicemailLoadFailed => 'Non è stato possibile caricare le tue caselle.';

  @override
  String get voicemailLoadMore => 'Mostra altro';

  @override
  String get voicemailLockedUntil => 'Bloccata dopo PIN errati fino a';

  @override
  String get voicemailMailAddressInvalid => 'Inserisci un indirizzo e-mail valido o lascia il campo vuoto.';

  @override
  String get voicemailMarkHeard => 'Segna come ascoltato';

  @override
  String get voicemailMarkNew => 'Segna come nuovo';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX ha bisogno del microfono per registrare un messaggio di benvenuto. Attiva il microfono per NeoPBX nelle impostazioni del telefono e riprova.';

  @override
  String voicemailNewCount(String count) {
    return '$count nuovi';
  }

  @override
  String get voicemailNoBox => 'Il tuo account non ha un interno, quindi non ha una casella.';

  @override
  String get voicemailNoForwardTargets => 'Nessun’altra segreteria disponibile per l’inoltro.';

  @override
  String get voicemailPause => 'Pausa';

  @override
  String get voicemailPinAgain => 'Lo stesso PIN di nuovo';

  @override
  String get voicemailPinChange => 'Cambia PIN…';

  @override
  String get voicemailPinChoose => 'Scegli un PIN…';

  @override
  String get voicemailPinInvalid => 'Inserisci da 4 a 12 cifre.';

  @override
  String get voicemailPinMismatch => 'I due PIN non sono uguali.';

  @override
  String get voicemailPinNew => 'Nuovo PIN';

  @override
  String get voicemailPinRules =>
      'Solo cifre, almeno quattro. Cifre ripetute, sequenze come 1234 e il numero dell\'interno vengono rifiutati.';

  @override
  String get voicemailPinSave => 'Salva PIN';

  @override
  String get voicemailPinSaved => 'Il PIN è stato salvato.';

  @override
  String get voicemailPinSetHelp => 'La casella ha un PIN.';

  @override
  String get voicemailPinUnsetHelp => 'Senza PIN la casella si apre solo dai suoi telefoni.';

  @override
  String get voicemailPlay => 'Riproduci';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Velocità di riproduzione: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Registra di nuovo';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'Registra $greeting';
  }

  @override
  String get voicemailRecording => 'Registrazione in corso';

  @override
  String get voicemailScrubPosition => 'Posizione nel messaggio';

  @override
  String get voicemailSelectMessage => 'Seleziona un messaggio per ascoltarlo e leggere la trascrizione.';

  @override
  String get voicemailSetDelivery => 'E-mail sui nuovi messaggi';

  @override
  String get voicemailSetDeliveryHelp => 'Va all\'indirizzo qui sotto, altrimenti all\'indirizzo dell\'account.';

  @override
  String get voicemailSetEnabled => 'Chi chiama può lasciare messaggi';

  @override
  String get voicemailSetEnabledHelp =>
      'Disattivata: nessuno raggiunge la casella e la spia dei messaggi resta spenta.';

  @override
  String get voicemailSetLanguage => 'Lingua degli annunci';

  @override
  String get voicemailSetLanguageHelp => 'Ciò che sentono i chiamanti e il menu di accesso.';

  @override
  String get voicemailSetLocked => 'Blocco';

  @override
  String get voicemailSetMailAddress => 'Indirizzo e-mail';

  @override
  String get voicemailSetMailAddressHelp => 'Vuoto: l\'indirizzo del tuo account.';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => 'Dire chi ha chiamato prima di un messaggio';

  @override
  String get voicemailSetPlayReceivedAt => 'Dire quando è arrivato un messaggio';

  @override
  String get voicemailSetSkipPin => 'Nessun PIN dai miei telefoni';

  @override
  String get voicemailSetSkipPinHelp => '*97 su uno dei tuoi dispositivi apre subito la casella.';

  @override
  String get voicemailSetTakeUnanswered => 'Prendere le chiamate senza risposta';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Quando nessuna regola di inoltro prende una chiamata senza risposta, occupata o senza telefono, finisce qui.';

  @override
  String get voicemailSetTemporary => 'Riproduci l\'annuncio temporaneo';

  @override
  String get voicemailSetTemporaryHelp => 'Chi chiama lo sente al posto degli altri annunci.';

  @override
  String get voicemailSetTemporaryMissing => 'Prima registra o carica un annuncio temporaneo.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'Le impostazioni della segreteria sono state modificate nel frattempo. Ora è mostrato lo stato attuale; rifai la tua modifica.';

  @override
  String get voicemailSettingsSaved => 'Impostazioni della segreteria salvate.';

  @override
  String get voicemailStateHeard => 'Ascoltato';

  @override
  String get voicemailStateNew => 'Nuovo';

  @override
  String get voicemailTabGreetings => 'Annunci';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Segreteria, $count nuovi';
  }

  @override
  String get voicemailTabSettings => 'Impostazioni';

  @override
  String get voicemailUnknownCaller => 'Chiamante sconosciuto';

  @override
  String get voicemailUnlock => 'Termina il blocco';

  @override
  String get voicemailUnlocked => 'Il blocco è terminato.';

  @override
  String get yesterday => 'Ieri';
}
