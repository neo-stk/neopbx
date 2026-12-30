// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Romanian Moldavian Moldovan (`ro`).
class AppLocalizationsRo extends AppLocalizations {
  AppLocalizationsRo([String locale = 'ro']) : super(locale);

  @override
  String get addAddress => 'Adresă';

  @override
  String get addChecking => 'Se verifică adresa';

  @override
  String get addErrorAppTooOld =>
      'Această aplicație este prea veche pentru centrală. Actualizează aplicația și încearcă din nou.';

  @override
  String get addErrorCertificate => 'Certificatul acestei adrese nu este valid, așa că aplicația nu se conectează.';

  @override
  String get addErrorEmpty => 'Scrie mai întâi adresa.';

  @override
  String get addErrorHttp => 'Aplicația se conectează doar prin https.';

  @override
  String get addErrorInvalid => 'Aceasta nu este o adresă. Scrie-o ca pbx.example.com.';

  @override
  String get addErrorNetwork => 'Adresa nu poate fi accesată. Verifică adresa și conexiunea.';

  @override
  String get addErrorNotNeopbx => 'Niciun NeoPBX nu răspunde la această adresă.';

  @override
  String get addErrorServerTooOld =>
      'Această centrală este prea veche pentru aplicație. Roagă administratorul să o actualizeze.';

  @override
  String get addText => 'Scrie adresa centralei tale telefonice. Administratorul ți-o poate spune.';

  @override
  String get answer => 'Răspunde';

  @override
  String get askFirst => 'Întreabă întâi';

  @override
  String get audio => 'Audio';

  @override
  String get backToCall => 'Înapoi la apel';

  @override
  String get barSettings => 'Setări';

  @override
  String barSystem(String name) {
    return 'Centrală telefonică: $name. Schimbă';
  }

  @override
  String get call => 'Sună';

  @override
  String get callActionNotSent => 'Nu a reușit. Serverul nu poate fi contactat.';

  @override
  String callAddBusy(String name) {
    return '$name este ocupat';
  }

  @override
  String callAddDeclined(String name) {
    return '$name a refuzat';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name nu a răspuns';
  }

  @override
  String get callAddNow => 'Adaugă la apel';

  @override
  String get callAddPerson => 'Adaugă o persoană';

  @override
  String callAddRinging(String name) {
    return 'Sună la $name…';
  }

  @override
  String get callAddTitle => 'Adaugă o persoană la apel';

  @override
  String callAddUnavailable(String name) {
    return '$name nu a putut fi contactat';
  }

  @override
  String callAnd(String first, String second) {
    return '$first și $second';
  }

  @override
  String get callControls => 'Comenzile apelului';

  @override
  String callDoorCamera(String name) {
    return 'Camera pentru $name';
  }

  @override
  String get callDoorNotOpened => 'Ușa nu a putut fi deschisă. Încearcă din nou.';

  @override
  String get callDoorOpen => 'Deschide ușa';

  @override
  String get callDoorOpened => 'Ușă deschisă';

  @override
  String callElsewhereOnDevice(String device) {
    return 'Într-un apel pe $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'Apelul nu a putut fi preluat. Rămâne pe $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Preia aici';

  @override
  String get callElsewhereTaking => 'Se preia apelul…';

  @override
  String get callEmergencyMayNotBeOut =>
      'Apelul de urgență poate nu a plecat. Folosește alt telefon dacă poți. Se încearcă în continuare.';

  @override
  String get callEmergencyNotPlaced => 'Apelul de urgență nu a plecat. Folosește alt telefon.';

  @override
  String get callEmergencyOpen => 'Deschide aplicația Telefon';

  @override
  String get callEmergencyText =>
      'Numerele de urgență se apelează întotdeauna prin aplicația Telefon a dispozitivului, niciodată prin NeoPBX.';

  @override
  String get callEmergencyThroughPbx =>
      'Acest dispozitiv nu are aplicație de apelare, așa că apelul de urgență trece prin NeoPBX.';

  @override
  String get callEmergencyTitle => 'Apel de urgență';

  @override
  String get callEmergencyUsePhone => 'Apelul de urgență nu a plecat încă. Folosește alt telefon dacă poți.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Se așteaptă conexiunea, încă $seconds s';
  }

  @override
  String get callEndAnsweredElsewhere => 'Preluat pe alt dispozitiv.';

  @override
  String get callEndBusy => 'Linia era ocupată.';

  @override
  String get callEndDeclined => 'Apelul a fost respins.';

  @override
  String get callEndFailed => 'Apelul a eșuat.';

  @override
  String get callEndLocal => 'Ai încheiat apelul.';

  @override
  String get callEndMicrophone => 'Apelul are nevoie de un microfon.';

  @override
  String get callEndMoved => 'Mutat pe alt dispozitiv';

  @override
  String get callEndNetwork => 'Conexiunea s-a pierdut.';

  @override
  String get callEndNoAnswer => 'Nu a răspuns nimeni.';

  @override
  String get callEndNotFound => 'Acest număr nu există.';

  @override
  String get callEndRemote => 'Cealaltă parte a închis.';

  @override
  String get callEndTransferred => 'Apelul a fost transferat.';

  @override
  String get callEndUnavailable => 'Nu a putut fi contactat nimeni.';

  @override
  String get callErrorDeviceLimit =>
      'Folosești deja câte dispozitive ai voie. Elimină unul din Dispozitivele tale, în setări.';

  @override
  String get callErrorNetwork => 'Serverul nu poate fi contactat.';

  @override
  String get callErrorNoExtension => 'Contul tău nu are încă un interior. Cere unul unui administrator.';

  @override
  String get callErrorRegistrationRefused => 'Centrala telefonică a refuzat autentificarea.';

  @override
  String get callErrorSignedOut => 'Ai fost deconectat. Autentifică-te din nou ca să primești apeluri.';

  @override
  String callFaxIn(String box) {
    return 'Fax primit, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Fax trimis, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Pagina $page';
  }

  @override
  String get callFaxTaken => 'Faxul ajunge în cutia ta de fax.';

  @override
  String get callFindColleague => 'Caută un coleg';

  @override
  String get callHandOver => 'Predă';

  @override
  String callHandOverTo(String name, String target) {
    return 'Predă pe $name către $target';
  }

  @override
  String get callHangUp => 'Închide';

  @override
  String get callHangupDropped =>
      'Ai închis aici, dar închiderea nu a ajuns la server: cealaltă parte poate fi încă conectată.';

  @override
  String get callHangupNotSent =>
      'Ai închis aici, dar cealaltă parte poate fi încă conectată. Închiderea se trimite imediat ce serverul revine.';

  @override
  String get callHangupSent => 'Închiderea a ajuns la server.';

  @override
  String get callHereNow => 'Acest apel este acum aici';

  @override
  String get callHoldAnswer => 'Pune în așteptare și răspunde';

  @override
  String callIncomingFrom(String name) {
    return 'Apel de intrare de la $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Intrare pe $line';
  }

  @override
  String get callJoin => 'Unește';

  @override
  String get callKeyOffOnHold => 'Funcționează după ce reiei apelul';

  @override
  String get callKeyOffReconnecting => 'Funcționează din nou după ce apelul revine';

  @override
  String get callKeyOffTwoCalls => 'Funcționează cu un singur apel: unește sau încheie mai întâi celălalt';

  @override
  String get callKeyOffUntilAnswered => 'Funcționează după ce apelul este preluat';

  @override
  String get callKeyUnconfirmed => 'Este posibil ca ce ai tastat să nu fi ajuns la destinatar.';

  @override
  String callMicChanged(String name) {
    return 'Microfon schimbat la $name';
  }

  @override
  String get callMicChangedUnnamed => 'Microfon schimbat la cel implicit al computerului';

  @override
  String get callMicMissing => 'Microfonul este oprit: cealaltă parte nu te aude.';

  @override
  String get callMicOpen => 'Deschide setările telefonului';

  @override
  String get callMicText =>
      'NeoPBX are nevoie de microfon ca să facă și să primească apeluri. Activează Microfon pentru NeoPBX în setările telefonului, apoi revino.';

  @override
  String get callMicTitle => 'Permite microfonul';

  @override
  String get callMicTurnOn => 'Pornește microfonul';

  @override
  String get callMove => 'Mută acest apel';

  @override
  String get callMoveBack => 'Mută înapoi pe acest telefon';

  @override
  String get callMoveCall => 'Mută apelul';

  @override
  String callMoveDone(String device) {
    return 'Apelul a trecut pe $device.';
  }

  @override
  String get callMoveFailed => 'Apelul nu a putut fi mutat. Rămâne aici.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device este ocupat. Apelul rămâne aici.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device a respins. Apelul rămâne aici.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device nu a răspuns. Apelul rămâne aici.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Nimeni nu a apăsat 1 pe $device. Apelul rămâne aici.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device nu poate fi contactat. Apelul rămâne aici.';
  }

  @override
  String get callMoveMobile => 'Mobilul meu';

  @override
  String get callMoveNone => 'Niciunul dintre celelalte dispozitive ale tale nu este conectat.';

  @override
  String callMoveRinging(String device) {
    return 'Sună pe $device…';
  }

  @override
  String get callNoise => 'Reducerea zgomotului';

  @override
  String callNowOn(String device) {
    return 'Acum pe $device';
  }

  @override
  String callOnHold(String time) {
    return 'În așteptare $time';
  }

  @override
  String get callPermAllow => 'Permite';

  @override
  String get callPermBluetoothReason =>
      'NeoPBX are nevoie de acces Bluetooth pentru a direcționa apelurile către căști.';

  @override
  String get callPermMicReason => 'NeoPBX are nevoie de microfon pentru ca interlocutorul să te audă.';

  @override
  String get callPermNotificationsReason =>
      'NeoPBX are nevoie de notificări pentru a afișa apelurile primite când ecranul este blocat.';

  @override
  String get callQualityFair => 'Conexiune acceptabilă';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Conexiune slabă';

  @override
  String get callQualityReasonJitter => 'întârziere neuniformă (jitter)';

  @override
  String get callQualityReasonLatency => 'întârziere mare';

  @override
  String get callQualityReasonNoAudio => 'nu sosește sunet';

  @override
  String get callQualityReasonPacketLoss => 'pierdere mare de pachete';

  @override
  String callReconnecting(String seconds) {
    return 'Se reconectează, $seconds s';
  }

  @override
  String get callReply => 'Răspunde cu un mesaj';

  @override
  String get callReplyBusy => 'Sunt în alt apel. Te rog lasă un mesaj.';

  @override
  String get callReplyChat => 'Îmi poți trimite un mesaj pe chat?';

  @override
  String get callReplyLater => 'Te sun înapoi în câteva minute.';

  @override
  String get callReplyOwn => 'Sau scrie propriul mesaj';

  @override
  String get callReplySend => 'Trimite și respinge';

  @override
  String callReplyTitle(String name) {
    return 'Răspunde lui $name';
  }

  @override
  String get callResume => 'Reia';

  @override
  String get callRouteCar => 'Audio auto';

  @override
  String get callRouteWired => 'Căști cu fir';

  @override
  String get callSecondCall => 'Al doilea apel';

  @override
  String get callSendNow => 'Transferă acum';

  @override
  String get callSendVoicemail => 'Trimite la mesageria vocală';

  @override
  String get callStateConnecting => 'Se conectează';

  @override
  String get callStateDialing => 'Se apelează';

  @override
  String get callStateRemoteHeld => 'Pus în așteptare de cealaltă parte';

  @override
  String get callStateRingingOut => 'Sună';

  @override
  String get callSwap => 'Comută';

  @override
  String get callSystemInCall => 'În apel';

  @override
  String get callSystemIncoming => 'Apel primit';

  @override
  String get callSystemIncomingVideo => 'Apel video primit';

  @override
  String get callSystemMuted => 'Microfon oprit';

  @override
  String get callSystemOnHold => 'În așteptare';

  @override
  String get callSystemOnHoldMuted => 'În așteptare, microfon oprit';

  @override
  String get callTakeFax => 'Preia ca fax';

  @override
  String get callTonesSent => 'Tonuri trimise';

  @override
  String get callTransfer => 'Transferă';

  @override
  String callTransferDone(String name, String target) {
    return '$name este acum cu $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'Se transferă $name către $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Transferă pe $name';
  }

  @override
  String get callVideo => 'Video';

  @override
  String get callWeak => 'Conexiune slabă';

  @override
  String get callWeakDelay => 'Conexiune slabă: vocea ta ajunge cu întârziere';

  @override
  String get callWeakNote => 'Conexiune slabă: rețeaua ta pierde sunet';

  @override
  String callWith(String name) {
    return 'Apel cu $name';
  }

  @override
  String get cancel => 'Anulează';

  @override
  String get carAddPerson => 'Adaugă pe cineva';

  @override
  String get carAddTo => 'Adaugă la apel';

  @override
  String get carAnswer => 'Răspunde';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Liber';

  @override
  String get carAway => 'Plecat';

  @override
  String get carCall => 'Sună';

  @override
  String get carCallBack => 'Sună înapoi';

  @override
  String carCalledLine(String line) {
    return 'A sunat la $line';
  }

  @override
  String get carCalling => 'Se apelează';

  @override
  String get carContacts => 'Contacte';

  @override
  String get carDecline => 'Respinge';

  @override
  String get carDelete => 'Șterge';

  @override
  String get carDiscordChannels => 'Canale Discord';

  @override
  String get carDoNotDisturb => 'Nu deranja';

  @override
  String get carEmptyRoom => 'Nimeni în sală';

  @override
  String get carFavourites => 'Favorite';

  @override
  String get carHangUp => 'Închide';

  @override
  String carHeldCall(String name) {
    return '$name, în așteptare';
  }

  @override
  String get carHold => 'Pune în așteptare';

  @override
  String get carInUse => 'În uz';

  @override
  String get carIncoming => 'Primite';

  @override
  String get carIncomingCall => 'Apel primit';

  @override
  String get carLockedText => 'Deblochează NeoPBX când ești parcat.';

  @override
  String get carLockedTitle => 'NeoPBX este blocat';

  @override
  String get carLoggedIn => 'Conectat';

  @override
  String get carLoggedOut => 'Deconectat';

  @override
  String get carMarkHeard => 'Marchează ca ascultat';

  @override
  String get carMarkNew => 'Marchează ca nou';

  @override
  String get carMeetingLocked => 'Blocată';

  @override
  String get carMeetings => 'Ședințe și săli';

  @override
  String get carMicrophoneText => 'NeoPBX nu poate folosi microfonul. Permite-l în setări când ești parcat.';

  @override
  String get carMissed => 'Pierdute';

  @override
  String get carMore => 'Mai mult';

  @override
  String get carMute => 'Oprește microfonul';

  @override
  String get carMuted => 'Microfon oprit';

  @override
  String get carNeedsPin => 'Necesită un PIN';

  @override
  String get carNewMessage => 'Nou';

  @override
  String get carNoCalls => 'Încă nu există apeluri';

  @override
  String get carNoColleagues => 'Niciun coleg';

  @override
  String get carNoContacts => 'Niciun contact';

  @override
  String get carNoFavourites => 'Încă nu există favorite';

  @override
  String get carNoMeetings => 'Nicio ședință azi';

  @override
  String get carNoNumber => 'Fără număr';

  @override
  String get carNoPhoneOnline => 'Niciun telefon online';

  @override
  String get carNoQueues => 'Nu ești în nicio coadă';

  @override
  String get carNoVoicemail => 'Niciun mesaj vocal';

  @override
  String get carNotByPhone => 'Nu prin telefon';

  @override
  String get carOffline => 'Offline';

  @override
  String get carOfflineText => 'Fără rețea. NeoPBX se reconectează singur.';

  @override
  String get carOnCall => 'Într-un apel';

  @override
  String get carOnHold => 'În așteptare';

  @override
  String get carOtherCalls => 'Alte apeluri';

  @override
  String get carOutgoing => 'Efectuate';

  @override
  String carPeopleInRoom(String count) {
    return '$count în sală';
  }

  @override
  String get carPhoneSystem => 'Centrală telefonică';

  @override
  String get carPlay => 'Redă';

  @override
  String get carQueues => 'Cozi';

  @override
  String get carRecent => 'Recente';

  @override
  String get carReconnecting => 'Se reconectează';

  @override
  String get carResume => 'Reia';

  @override
  String get carRinging => 'Sună';

  @override
  String get carRooms => 'Săli de conferință';

  @override
  String get carRunningNow => 'În desfășurare';

  @override
  String get carSignedOutText => 'Conectează-te la NeoPBX când ești parcat.';

  @override
  String get carSignedOutTitle => 'Neconectat';

  @override
  String carStartsAt(String time) {
    return 'Începe la $time';
  }

  @override
  String get carStatus => 'Stare';

  @override
  String get carStop => 'Oprește';

  @override
  String get carSwap => 'Comută';

  @override
  String get carTalking => 'În apel';

  @override
  String get carTeam => 'Echipă';

  @override
  String get carToday => 'Azi';

  @override
  String get carTransfer => 'Transferă';

  @override
  String get carTransferTo => 'Transferă către';

  @override
  String get carUnmute => 'Pornește microfonul';

  @override
  String get carUnreachableText => 'Centrala telefonică nu răspunde. NeoPBX încearcă din nou singur.';

  @override
  String get carVoicemail => 'Mesagerie vocală';

  @override
  String carWaiting(String count) {
    return '$count așteaptă';
  }

  @override
  String get carYourRoom => 'Sala ta';

  @override
  String get chatActionFailed => 'Nu a funcționat. Încearcă din nou.';

  @override
  String get chatAddMember => 'Adaugă';

  @override
  String get chatAddPeople => 'Adaugă persoane';

  @override
  String get chatAttach => 'Atașează fișiere';

  @override
  String get chatAttachedFiles => 'Fișiere atașate';

  @override
  String get chatBackToList => 'Înapoi la conversații';

  @override
  String get chatCameraOff =>
      'Camera este oprită pentru NeoPBX. Activează Camera pentru NeoPBX în setările telefonului, apoi încearcă din nou.';

  @override
  String get chatCameraUnavailable => 'Nu există o cameră disponibilă pe acest dispozitiv.';

  @override
  String get chatCancelEdit => 'Oprește editarea';

  @override
  String get chatCancelReply => 'Anulează răspunsul';

  @override
  String get chatChooseFile => 'Alege un fișier';

  @override
  String get chatChooseMembers => 'Alege membrii';

  @override
  String get chatChoosePerson => 'Alege o persoană';

  @override
  String get chatChoosePhoto => 'Alege o fotografie';

  @override
  String get chatClose => 'Marchează ca rezolvată';

  @override
  String get chatCloseText => 'Dispare din listele deschise. Un mesaj nou de la persoană pornește o conversație nouă.';

  @override
  String chatCloseTitle(String title) {
    return 'Marchezi $title ca rezolvată?';
  }

  @override
  String get chatClosedDone => 'Conversația a fost marcată ca rezolvată.';

  @override
  String get chatClosedNotice => 'Această conversație este rezolvată. Redeschide-o pentru a răspunde.';

  @override
  String get chatContactOptedOut => 'Nu dorește mesaje (STOP)';

  @override
  String get chatConversationActions => 'Acțiuni conversație';

  @override
  String get chatConversations => 'Conversații';

  @override
  String get chatCopied => 'Copiat în clipboard';

  @override
  String get chatCopy => 'Copiază';

  @override
  String get chatDayToday => 'Astăzi';

  @override
  String get chatDayYesterday => 'Ieri';

  @override
  String get chatDecline => 'Refuză';

  @override
  String get chatDelete => 'Șterge';

  @override
  String get chatDeleteMessage => 'Șterge mesajul';

  @override
  String get chatDeleteMessageText =>
      'Toți din conversație văd că un mesaj a fost șters. Textul și fișierele lui dispar.';

  @override
  String get chatDeleteMessageTitle => 'Ștergi acest mesaj?';

  @override
  String get chatDeleteText => 'Toate mesajele și fișierele conversației sunt șterse pentru toată lumea.';

  @override
  String chatDeleteTitle(String title) {
    return 'Ștergi $title?';
  }

  @override
  String get chatDeliveryDelivered => 'Livrat';

  @override
  String get chatDeliveryFailed => 'Nelivrat';

  @override
  String get chatDeliveryQueued => 'În așteptare pentru trimitere';

  @override
  String get chatDeliverySent => 'Trimis';

  @override
  String get chatDepartment => 'Departament';

  @override
  String get chatDepartmentConversation => 'Toți din departament';

  @override
  String chatDraftPrefix(String text) {
    return 'Ciornă: $text';
  }

  @override
  String get chatEdit => 'Editează';

  @override
  String get chatEdited => 'modificat';

  @override
  String get chatEditing => 'Editezi mesajul tău';

  @override
  String get chatEmptyText => 'Chaturile cu colegii și mesajele din afară apar aici.';

  @override
  String get chatEmptyTitle => 'Încă nu sunt conversații';

  @override
  String get chatExtension => 'Interior';

  @override
  String get chatFileOpenFailed => 'Fișierul nu a putut fi deschis.';

  @override
  String chatFileTooLarge(String max) {
    return 'Fișierul depășește $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Acest tip de fișier nu este permis.';

  @override
  String chatFilesCount(String count) {
    return 'Fișiere: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Cel mult $max fișiere per mesaj.';
  }

  @override
  String get chatForbidden => 'Nu ai permisiunea pentru aceasta.';

  @override
  String get chatGroupTitle => 'Numele grupului';

  @override
  String get chatLeave => 'Părăsește';

  @override
  String get chatLeaveText => 'Nu vei mai vedea grupul și mesajele lui.';

  @override
  String chatLeaveTitle(String title) {
    return 'Părăsești $title?';
  }

  @override
  String get chatLinkOpenFailed => 'Linkul nu a putut fi deschis.';

  @override
  String get chatLoadFailed => 'Chatul nu a putut fi încărcat.';

  @override
  String get chatLoadOlder => 'Încarcă mesaje mai vechi';

  @override
  String get chatLoadingConversations => 'Se încarcă conversațiile.';

  @override
  String get chatLoadingMembers => 'Se încarcă membrii.';

  @override
  String get chatLoadingMessages => 'Se încarcă mesajele.';

  @override
  String get chatLoadingPeople => 'Se încarcă persoanele.';

  @override
  String chatLost(String title) {
    return 'Nu mai vezi conversația $title.';
  }

  @override
  String get chatMakeAdmin => 'Fă administrator';

  @override
  String get chatMakeMember => 'Fă membru';

  @override
  String get chatMakeOwner => 'Predă grupul';

  @override
  String chatMemberActions(String name) {
    return 'Acțiuni pentru $name';
  }

  @override
  String get chatMembers => 'Membri';

  @override
  String chatMembersCount(String count) {
    return 'Membri: $count';
  }

  @override
  String get chatMembersFailed => 'Membrii nu au putut fi încărcați.';

  @override
  String chatMembersTitle(String title) {
    return 'Membrii grupului $title';
  }

  @override
  String get chatMessageActions => 'Acțiuni mesaj';

  @override
  String get chatMessageDeleted => 'Acest mesaj a fost șters.';

  @override
  String chatMessageTo(String title) {
    return 'Mesaj către $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Mesaje cu $title';
  }

  @override
  String get chatMessagesMatching => 'Mesaje';

  @override
  String get chatMute => 'Dezactivează sunetul';

  @override
  String get chatMuted => 'Sunet oprit. Primești notificare doar când un mesaj te menționează.';

  @override
  String get chatNew => 'Conversație nouă';

  @override
  String get chatNewDirect => 'O persoană';

  @override
  String get chatNewGroup => 'Un grup';

  @override
  String get chatNewKind => 'Conversație cu';

  @override
  String get chatNewMessage => 'Mesaj nou';

  @override
  String chatNewMessageFrom(String name) {
    return 'Mesaj nou de la $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Conversație nouă';

  @override
  String get chatNoConversation => 'Nicio conversație deschisă';

  @override
  String get chatNoConversationsFiltered => 'Nicio conversație nu se potrivește.';

  @override
  String get chatNoMembers => 'Fără membri.';

  @override
  String get chatNoMessages => 'Nu există mesaje încă. Scrie primul mesaj.';

  @override
  String get chatNoPeople => 'Nu există încă nimeni cu care poți discuta.';

  @override
  String get chatNoPeopleFound => 'Nimeni nu se potrivește.';

  @override
  String get chatNoPermission => 'Nu aveți permisiunea să faceți acest lucru. Cereți-o unui administrator.';

  @override
  String get chatNoSmsNumbers => 'Niciunul dintre numerele tale nu primește încă SMS.';

  @override
  String get chatNotificationChannel => 'Mesaje de chat';

  @override
  String get chatNotificationMarkRead => 'Marchează ca citit';

  @override
  String get chatNotificationReply => 'Răspunde';

  @override
  String get chatNotificationReplyHint => 'Scrie un răspuns';

  @override
  String get chatNumbersFailed => 'Numerele SMS nu au putut fi încărcate.';

  @override
  String chatOfferedTo(String name) {
    return 'oferit lui $name';
  }

  @override
  String get chatOfferedToYou => 'oferit ție';

  @override
  String get chatOffline => 'Offline';

  @override
  String get chatOfflineQueued => 'Se așteaptă conexiunea';

  @override
  String get chatOnline => 'Online';

  @override
  String get chatOpen => 'Deschide';

  @override
  String get chatOpenFile => 'Deschide fișierul';

  @override
  String get chatPeopleFailed => 'Persoanele nu au putut fi încărcate.';

  @override
  String chatPersonInfo(String name) {
    return 'Detalii pentru $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Datele de localizare nu au putut fi eliminate din această fotografie. Salveaz-o ca JPEG sau PNG sau folosește $chooseFile.';
  }

  @override
  String get chatPick => 'Alege o conversație din listă.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Răspunsuri rapide';

  @override
  String get chatReadOnlyNotice => 'Preia conversația pentru a răspunde.';

  @override
  String chatRemoveFile(String name) {
    return 'Elimină $name';
  }

  @override
  String get chatRemoveMember => 'Elimină';

  @override
  String get chatRemoveMemberText => 'Nu va mai vedea grupul și mesajele lui.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'Elimini $name?';
  }

  @override
  String get chatRename => 'Redenumește';

  @override
  String get chatRenameTitle => 'Redenumește grupul';

  @override
  String get chatReopen => 'Redeschide';

  @override
  String get chatReply => 'Răspunde';

  @override
  String chatReplyingTo(String name) {
    return 'Răspuns la $name';
  }

  @override
  String get chatRetry => 'Încearcă din nou';

  @override
  String get chatRoleAdmin => 'Administrator';

  @override
  String get chatRoleMember => 'Membru';

  @override
  String get chatRoleOwner => 'Proprietar';

  @override
  String get chatSaveEdit => 'Salvează';

  @override
  String get chatSaveFile => 'Salvează fișierul';

  @override
  String get chatSearchConversations => 'Caută conversații';

  @override
  String get chatSearchPeople => 'Caută persoane';

  @override
  String get chatSeen => 'Văzut';

  @override
  String get chatSend => 'Trimite';

  @override
  String get chatSendFailed => 'Mesajul nu a putut fi trimis.';

  @override
  String get chatSending => 'Se trimite';

  @override
  String get chatShowAll => 'Toate';

  @override
  String get chatShowClosed => 'Încheiate';

  @override
  String get chatShowExternal => 'Clienți';

  @override
  String get chatShowLabel => 'Afișează';

  @override
  String get chatShowMine => 'Ale mele';

  @override
  String get chatShowTeam => 'Echipă';

  @override
  String get chatShowWaiting => 'În așteptare';

  @override
  String get chatSignedOut => 'Autentifică-te din nou pentru a citi și trimite mesaje.';

  @override
  String get chatSmsFirstMessage => 'Primul mesaj';

  @override
  String get chatSmsFrom => 'Trimite de pe';

  @override
  String get chatSmsTo => 'Către numărul';

  @override
  String get chatSmsToHint => 'Așa cum îl formezi, de exemplu 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS către $number';
  }

  @override
  String get chatSomeone => 'Cineva';

  @override
  String get chatStart => 'Pornește';

  @override
  String get chatStartFailed => 'Conversația nu a putut fi pornită.';

  @override
  String get chatStateActive => 'Preluată';

  @override
  String get chatStateClosed => 'Încheiată';

  @override
  String get chatStateWaiting => 'În așteptare';

  @override
  String chatSystemClosed(String name) {
    return '$name a marcat conversația ca rezolvată.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Închisă după $days zile fără mesaj.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name dorește din nou mesaje.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name a cerut să nu mai primească mesaje.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name a creat grupul $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name a redenumit grupul în $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name l-a adăugat pe $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name a părăsit grupul.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name l-a eliminat pe $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name l-a făcut administrator pe $member.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name l-a făcut membru pe $member.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name a predat grupul lui $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name a redeschis conversația.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name a preluat conversația.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name a trimis conversația înapoi la $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name a predat conversația lui $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'Un agent a încheiat chatul vizitatorului.';

  @override
  String get chatSystemVisitorLeft => 'Vizitatorul a părăsit chatul.';

  @override
  String get chatSystemVisitorMissed => 'Nimeni nu a răspuns la timp. Vizitatorul a fost rugat să lase un mesaj.';

  @override
  String get chatSystemVisitorOfflineMessage => 'Vizitatorul a lăsat un mesaj când nu era nimeni disponibil.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Preia';

  @override
  String get chatTakePhoto => 'Fă o fotografie';

  @override
  String chatTakenBy(String name) {
    return 'la $name';
  }

  @override
  String get chatTeamArchived => 'Arhivat într-o destinație de backup';

  @override
  String chatTooLong(String max) {
    return 'Mesajul are mai mult de $max caractere.';
  }

  @override
  String get chatTranscriptHint => 'Lasă gol pentru a nu trimite e-mail.';

  @override
  String get chatTranscriptTo => 'Trimite transcrierea prin e-mail la';

  @override
  String get chatTransfer => 'Predă';

  @override
  String chatTransferBack(String name) {
    return 'Înapoi la $name, unde primul care răspunde o preia';
  }

  @override
  String get chatTransferFailed => 'Conversația nu a putut fi predată.';

  @override
  String chatTransferTitle(String title) {
    return 'Predă $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'Persoane care scriu: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name scrie.';
  }

  @override
  String get chatUnmute => 'Activează sunetul';

  @override
  String get chatUploadFailed => 'Fișierul nu a putut fi încărcat.';

  @override
  String chatUploading(String percent) {
    return 'Se încarcă, $percent%';
  }

  @override
  String get chatWriteMessage => 'Scrie un mesaj';

  @override
  String get chatYou => 'Tu';

  @override
  String chatYouNamed(String name) {
    return '$name (tu)';
  }

  @override
  String get close => 'Închide';

  @override
  String get commonBack => 'Înapoi';

  @override
  String get commonContinue => 'Continuă';

  @override
  String get commonCopied => 'Copiat în clipboard';

  @override
  String get commonDone => 'Gata';

  @override
  String get commonLoading => 'Se încarcă...';

  @override
  String get commonNobodyMatches => 'Nu se potrivește nimeni.';

  @override
  String get commonNone => 'Niciunul';

  @override
  String get commonOff => 'Oprit';

  @override
  String get commonOn => 'Pornit';

  @override
  String get commonReadOnlyPage => 'Puteți vedea această pagină, dar nu o puteți modifica.';

  @override
  String get commonRefresh => 'Reîmprospătează';

  @override
  String get commonRetry => 'Încercați din nou';

  @override
  String get commonToday => 'Azi';

  @override
  String get commonYesterday => 'Ieri';

  @override
  String get contactKindFax => 'Fax';

  @override
  String get contactKindHome => 'Acasă';

  @override
  String get contactKindMobile => 'Mobil';

  @override
  String get contactKindOther => 'Altul';

  @override
  String get contactKindWork => 'Serviciu';

  @override
  String get contactsCompany => 'Firmă';

  @override
  String get contactsEmail => 'E-mail';

  @override
  String get contactsEmptyText => 'Contactele din agenda sistemului telefonic apar aici.';

  @override
  String get contactsEmptyTitle => 'Niciun contact încă';

  @override
  String get contactsLoadFailed => 'Agenda nu a putut fi încărcată.';

  @override
  String contactsMoreThanShown(String count) {
    return 'Sunt afișate primele $count. Caută ca să le găsești pe celelalte.';
  }

  @override
  String get contactsNoMatch => 'Nimic nu se potrivește căutării.';

  @override
  String get contactsNotFound => 'Contactul nu a fost găsit';

  @override
  String get contactsOnPhone => 'Pe acest telefon';

  @override
  String get contactsPermissionAllow => 'Permite contactele';

  @override
  String get contactsPermissionDeniedText =>
      'Accesul la contacte este oprit în setările telefonului. Contactele rămân pe acest dispozitiv și nu sunt încărcate niciodată.';

  @override
  String get contactsPermissionText =>
      'NeoPBX citește contactele telefonului doar pe acest dispozitiv și nu le încarcă niciodată.';

  @override
  String get contactsPermissionTitle => 'Contacte pe acest telefon';

  @override
  String get contactsPersonal => 'Personal';

  @override
  String get contactsPhoneEmptyText => 'Contactele cu număr de telefon din agenda telefonului apar aici.';

  @override
  String get contactsPhoneEmptyTitle => 'Niciun contact pe acest telefon';

  @override
  String get contactsPhonebook => 'Agendă';

  @override
  String get contactsSearch => 'Caută contacte';

  @override
  String get contactsSourceCompany => 'Agenda companiei';

  @override
  String get contactsSourcePersonal => 'Agenda personală';

  @override
  String get dayFriday => 'Vineri';

  @override
  String get dayMonday => 'Luni';

  @override
  String get daySaturday => 'Sâmbătă';

  @override
  String get daySunday => 'Duminică';

  @override
  String get dayThursday => 'Joi';

  @override
  String get dayTuesday => 'Marți';

  @override
  String get dayWednesday => 'Miercuri';

  @override
  String get decline => 'Respinge';

  @override
  String get deleteLabel => 'Șterge';

  @override
  String get desktopAppLockHint =>
      'Blochează deschiderea aplicației cu Windows Hello, Touch ID sau parola computerului. Apelurile primite și notificările apar în continuare.';

  @override
  String get desktopAppLockUnavailable => 'Configurează mai întâi Windows Hello sau Touch ID pe acest computer.';

  @override
  String get desktopCallPageAnswered => 'Când răspund';

  @override
  String desktopCallPageHint(String number) {
    return 'O adresă web cu $number în locul numărului apelantului, de exemplu o căutare în sistemul tău de clienți. Lasă gol ca să nu se deschidă nimic.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Scrie o adresă web care începe cu https:// și conține $number o singură dată.';
  }

  @override
  String get desktopCallPageRinging => 'Când sună';

  @override
  String get desktopCallPageTitle => 'Pagină pentru apelurile primite';

  @override
  String get desktopClearSearch => 'Șterge căutarea';

  @override
  String get desktopCloseToTray => 'Rulează și după închidere';

  @override
  String get desktopDock => 'Ancorează';

  @override
  String get desktopDockMainScreen => 'Ecranul principal';

  @override
  String desktopDockScreen(String number) {
    return 'Ecranul $number';
  }

  @override
  String get desktopDockToEdge => 'Ancorează la marginea ecranului';

  @override
  String get desktopDockWhere => 'Unde să se ancoreze NeoPBX?';

  @override
  String get desktopDockWhereText =>
      'De ambele părți ale acestui ecran încep alte monitoare. Alege un ecran și o margine.';

  @override
  String get desktopEnrolAccountNote =>
      'Asigură-te că ai încredere în acest sistem telefonic înainte de a continua. Acest computer va fi conectat la contul care a creat codul.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Pe acest computer este deja conectat $account la acest sistem telefonic. Dacă continui, această conectare este înlocuită.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Tipăririle așteaptă în coada de imprimare până când deschizi NeoPBX.';

  @override
  String get desktopFaxBackgroundSwitch => 'Deschide NeoPBX când se tipărește ceva';

  @override
  String get desktopFaxNotSaved => 'Nu s-au putut salva setările imprimantei. Configurează din nou imprimanta.';

  @override
  String get desktopFaxPopupAdd => 'Adaugă pagini';

  @override
  String get desktopFaxPopupAnother => 'A sosit un alt document tipărit';

  @override
  String get desktopFaxPopupCancelled => 'Imprimarea a fost anulată.';

  @override
  String get desktopFaxPopupMore => 'Mai multe opțiuni';

  @override
  String get desktopFaxPopupNotAllowed => 'Acest cont nu poate trimite faxuri. Nu s-a trimis nimic.';

  @override
  String get desktopFaxPopupPrintout => 'Document tipărit';

  @override
  String get desktopFaxPopupReceiving => 'Se primește documentul tipărit';

  @override
  String get desktopFaxPopupWaitingServer => 'Se așteaptă sistemul telefonic.';

  @override
  String get desktopFaxPreviewReadyOff => 'Tipăririle apar cu aproximativ o secundă mai târziu.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Păstrează previzualizarea faxului pregătită';

  @override
  String get desktopFaxPrintoutsLostOne => '1 imprimare s-a pierdut la închiderea NeoPBX. Imprim-o din nou.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return 'Imprimări pierdute la închiderea NeoPBX: $count. Imprimă-le din nou.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 imprimare așteaptă';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return 'Imprimări în așteptare: $count';
  }

  @override
  String get desktopFaxQuitBack => 'Înapoi';

  @override
  String get desktopFaxQuitDiscard => 'Închide și aruncă';

  @override
  String get desktopFaxQuitUnknown =>
      'Este posibil să existe documente în așteptare. Întoarce-te pentru a verifica imprimanta sau închide aplicația și renunță la ele.';

  @override
  String get desktopFaxQuitWaitingOne => '1 imprimare așteaptă și va fi aruncată.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return 'Imprimările în așteptare ($count) vor fi aruncate.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'O imprimare de la alt cont a fost eliminată. NeoPBX Fax acceptă doar imprimări de la contul tău.';

  @override
  String get desktopFaxRefusedFull =>
      'Imprimarea nu a fost preluată: așteaptă prea multe pagini. Trimite-le sau anulează-le mai întâi.';

  @override
  String get desktopFaxRemove => 'Elimină imprimanta';

  @override
  String get desktopFaxSettingsTitle => 'Imprimantă de fax';

  @override
  String get desktopFaxSetup => 'Configurează imprimanta';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Pentru a imprima în fundal, repornește NeoPBX fără drepturi de administrator.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name este gata.';
  }

  @override
  String get desktopFaxStateBusy => 'Se configurează imprimanta';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'Imprimanta fax este folosită pe $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name funcționează ca înainte. Un administrator o configurează încă o dată pentru a finaliza o actualizare.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'O altă imprimantă de pe acest computer are deja numele imprimantei fax. Un administrator o redenumește sau o elimină, apoi configurează imprimanta fax.';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'Contul tău nu are voie să adauge imprimante. Un administrator poate permite asta o dată.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Acest computer nu are un sistem de imprimare. Instalează CUPS ca să folosești imprimanta de fax.';

  @override
  String get desktopFaxStatePolicyOff => 'Administratorul a dezactivat imprimanta de fax.';

  @override
  String get desktopFaxStatePortTaken =>
      'Un alt program folosește portul imprimantei fax. Configurează imprimanta pentru a o muta pe un port liber.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'Imprimanta de fax nu poate folosi folderul în care NeoPBX își păstrează datele. Contactează administratorul.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name este gata. Imprimările așteaptă în coada de imprimare cât timp NeoPBX este închis.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'Un administrator trebuie să configureze din nou imprimanta fax.';

  @override
  String get desktopFaxStateSignedOut =>
      'Imprimanta apare de îndată ce te conectezi la un sistem telefonic din care poți trimite faxuri.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Contul tău nu poate elimina imprimanta $name. Roagă un administrator să o elimine din setările imprimantelor de pe acest computer.';
  }

  @override
  String get desktopFaxStorage => 'Imprimanta de fax nu poate accesa portcheiul. Deblochează-l și încearcă din nou.';

  @override
  String get desktopFaxUnavailable =>
      'Imprimanta de fax nu este disponibilă. Verifică imprimantele acestui calculator și încearcă din nou.';

  @override
  String get desktopFaxUnreadable => 'Imprimarea nu a putut fi citită. Imprim-o din nou.';

  @override
  String get desktopIncomingTitle => 'Apel primit';

  @override
  String get desktopKeepInTray => 'Rămâi activ în zona de notificare când închizi fereastra';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => 'Spațiu';

  @override
  String get desktopLinkEmergency => 'Acesta este un număr de urgență. Verifică-l înainte să suni.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Dintr-un link $scheme';
  }

  @override
  String get desktopLinkNoSystem => 'Adaugă mai întâi un sistem telefonic, apoi deschide din nou linkul.';

  @override
  String get desktopLinkPrefill => 'Pune în tastatură';

  @override
  String get desktopLinkTitle => 'Apelează dintr-un link de telefon';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX nu scrie niciun jurnal, deoarece nu poate face privat acest folder. Ștergeți folderul, apoi reporniți NeoPBX.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX nu scrie niciun jurnal, deoarece nu poate scrie în acest folder. Verificați spațiul liber pe disc, apoi reporniți NeoPBX.';

  @override
  String get desktopMicText =>
      'NeoPBX are nevoie de microfon pentru a face și a primi apeluri. Permite microfonul pentru NeoPBX în setările computerului, apoi revino.';

  @override
  String get desktopMoveBack => 'Mută înapoi pe acest computer';

  @override
  String get desktopNameOnComputer => 'Nume pe acest computer';

  @override
  String get desktopNotifyPermissionOff => 'Notificările sunt oprite în setările computerului.';

  @override
  String get desktopOfflineTitle => 'Serverul nu poate fi accesat';

  @override
  String get desktopOpenLinks => 'Deschide linkurile de telefon (tel:, callto: și sip:) cu NeoPBX';

  @override
  String get desktopOpenLogFolder => 'Deschide folderul de jurnale';

  @override
  String get desktopOpenSystemSettings => 'Deschide setările sistemului';

  @override
  String get desktopPaperFailed => 'Imprimantele acestui calculator nu pot fi citite.';

  @override
  String desktopPaperRefused(String printers) {
    return 'Un administrator a eliminat $printers. Oprește și pornește din nou opțiunea ca să le oferi iar.';
  }

  @override
  String get desktopPaperSwitch => 'Tipărește faxurile primite la imprimantele acestui calculator';

  @override
  String get desktopPasskeyNone =>
      'Pe acest computer nu a fost găsită nicio cheie de acces pentru acest sistem telefonic.';

  @override
  String get desktopPhoneLinks => 'Deschide linkurile telefonice cu NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'Politica de pe acest computer nu poate fi citită: $reason. Imprimanta fax și pornirea la conectare rămân oprite până când poate fi citită.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'Politica de pe acest computer nu poate fi citită: $reason. Rămâne valabil ce a stabilit ultima dată.';
  }

  @override
  String get desktopPolicyNote => 'Administratorul a setat unele dintre aceste setări pentru acest computer.';

  @override
  String get desktopPolicyReasonJson => 'fișierul nu este JSON valid';

  @override
  String get desktopPolicyReasonLink => 'fișierul este o legătură';

  @override
  String get desktopPolicyReasonOther => 'nu a putut fi verificat';

  @override
  String get desktopPolicyReasonOwner => 'proprietarul nu este administrator';

  @override
  String get desktopPolicyReasonSize => 'fișierul este prea mare';

  @override
  String get desktopPolicyReasonUnchecked => 'fișierul nu a putut fi verificat pe acest computer';

  @override
  String get desktopPolicyReasonWritable => 'alte conturi pot modifica fișierul sau dosarul său';

  @override
  String desktopPolicyRefused(String reason) {
    return 'A fost găsit un fișier de politică, dar nu este folosit: $reason.';
  }

  @override
  String get desktopPolicySet => 'Setat de administrator';

  @override
  String desktopPopupOn(String line) {
    return 'Pe $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'O închidere nu a ajuns încă la server, așa că cealaltă parte poate fi încă conectată. Dacă NeoPBX rămâne pornit, trimite închiderea imediat ce serverul revine.';

  @override
  String get desktopRecoveryText =>
      'Fiecare cod te conectează o dată dacă nu mai poți folosi acest computer. Păstrează-le într-un loc sigur. Le vezi doar acum.';

  @override
  String get desktopRemoveFromComputer => 'Elimină de pe acest computer';

  @override
  String get desktopRingDevice => 'Sună pe';

  @override
  String get desktopRingDeviceGone => 'Neconectat: sună pe ieșirea computerului';

  @override
  String get desktopRingNeedsMicrophone => 'Pentru a suna în căști, NeoPBX are nevoie de permisiunea pentru microfon.';

  @override
  String get desktopRingToneSystem => 'Implicit';

  @override
  String get desktopSameAsComputer => 'La fel ca computerul';

  @override
  String get desktopSearchAccount => 'cont server adresă';

  @override
  String get desktopSearchBrowser => 'URL CRM site browser apelant';

  @override
  String get desktopSearchChat => 'chat previzualizare confidențialitate notificări';

  @override
  String get desktopSearchClipboard => 'clipboard lipire număr';

  @override
  String get desktopSearchDock => 'ecran monitor andocare poziție';

  @override
  String get desktopSearchLogout => 'deconectare ieșire închide sesiunea';

  @override
  String get desktopSearchPrinter => 'imprimantă imprimare fax coadă';

  @override
  String get desktopSearchShortcut => 'scurtătură combinație taste';

  @override
  String get desktopSearchSound => 'sonerie ton difuzor căști ieșire dispozitiv audio';

  @override
  String get desktopSearchStartup => 'pornire automată lansare autentificare';

  @override
  String get desktopSearchStatus => 'prezență disponibilitate nu deranja';

  @override
  String get desktopSearchSupport => 'asistență ajutor depanare jurnale';

  @override
  String get desktopSearchTheme => 'temă culoare afișare mod noapte';

  @override
  String get desktopSearchTray => 'tavă fundal închide fereastră';

  @override
  String get desktopSessionsEndThisComputer =>
      'Aceasta deconectează acest computer de la acest sistem telefonic. Te poți conecta din nou mai târziu.';

  @override
  String get desktopSessionsThisComputer => 'Acest computer';

  @override
  String get desktopSettingsKeyboard => 'Comenzi rapide';

  @override
  String get desktopSettingsNoMatch => 'Nicio setare nu se potrivește căutării.';

  @override
  String get desktopSettingsSearch => 'Caută setări';

  @override
  String get desktopSettingsSound => 'Sunet';

  @override
  String get desktopSetupPasskey => 'Folosește o cheie de acces pe acest computer';

  @override
  String get desktopShortcutCallSelection => 'Sună la numărul selectat';

  @override
  String get desktopShortcutCopy => 'Copiază un număr în orice program și apasă comanda rapidă.';

  @override
  String get desktopShortcutInvalid =>
      'Această comandă rapidă nu merge. Folosește o tastă de modificare precum Ctrl, Alt sau Shift cu o tastă, de exemplu Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Niciuna';

  @override
  String get desktopShortcutPress => 'Apasă tastele sau Backspace pentru niciuna';

  @override
  String get desktopShortcutSelect => 'Selectează un număr în orice program și apasă comanda rapidă.';

  @override
  String get desktopShortcutTaken => 'Alt program folosește această comandă rapidă. Alege alta.';

  @override
  String get desktopShortcutWayland =>
      'Acest desktop nu dă aplicațiilor comenzi rapide cât timp alt program este în față.';

  @override
  String get desktopShortcutsTitle => 'Tastatură';

  @override
  String get desktopSignOutComputer => 'Deconectează-te de pe acest computer';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Nu vei mai primi apeluri de la $name pe acest computer până te conectezi din nou.';
  }

  @override
  String get desktopSignOutSystem => 'Deconectează-te de la această centrală';

  @override
  String get desktopStartAtSignIn => 'Pornește NeoPBX când te conectezi la acest calculator';

  @override
  String get desktopStartTitle => 'Pornire și linkuri de telefon';

  @override
  String get desktopStartup => 'Pornește la conectare';

  @override
  String get desktopStripAskBeforeCall => 'Întreabă înainte de a suna din bară';

  @override
  String desktopStripCallPerson(String name) {
    return 'Suni pe $name?';
  }

  @override
  String get desktopStripEdge => 'Marginea ecranului';

  @override
  String get desktopStripEdgeLeft => 'Stânga';

  @override
  String get desktopStripEdgeRight => 'Dreapta';

  @override
  String get desktopStripFold => 'Restrânge';

  @override
  String get desktopStripMacCovers =>
      'macOS nu lasă liberă nicio margine a ecranului pentru aplicații, așa că alte ferestre pot ajunge sub NeoPBX.';

  @override
  String get desktopStripNoDock =>
      'Acest desktop nu le lasă aplicațiilor un loc la marginea ecranului, așa că NeoPBX se deschide ca fereastră obișnuită.';

  @override
  String get desktopStripOpen => 'Deschide';

  @override
  String get desktopStripSearch => 'Nume sau număr';

  @override
  String desktopTrayCall(String name) {
    return 'Apelează $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Apelează din $system';
  }

  @override
  String get desktopTrayInCall => 'În apel';

  @override
  String get desktopTrayKeepRunning => 'Rămâi activ';

  @override
  String get desktopTrayQuit => 'Ieșire';

  @override
  String get desktopTrayReady => 'Gata de apel';

  @override
  String get desktopTrayRinging => 'Sună un apel';

  @override
  String get desktopTraySettings => 'Setări…';

  @override
  String get desktopTrayShow => 'Arată NeoPBX';

  @override
  String get desktopUpdateBadSignature =>
      'O actualizare nu a trecut verificarea: semnătura ei nu este de la NeoPBX. Nu s-a instalat nimic.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'A apărut versiunea $version. Pe acest computer o instalează administratorul.';
  }

  @override
  String get desktopUpdateByItself => 'Instalează actualizările când NeoPBX nu este folosit';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX nu a putut căuta actualizări. Încearcă din nou mai târziu.';

  @override
  String desktopUpdateFailed(String version) {
    return 'Versiunea $version nu a putut fi instalată. NeoPBX funcționează în continuare ca până acum.';
  }

  @override
  String get desktopUpdateFailedShort => 'Actualizare eșuată';

  @override
  String desktopUpdateInstall(String version) {
    return 'Instalează versiunea $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'O instalare anterioară de software pe acest computer a fost întreruptă. Un administrator trebuie să ruleze „sudo dpkg --configure -a” înainte ca actualizarea să poată fi instalată.';

  @override
  String get desktopUpdateLocked =>
      'Alt program instalează software în acest moment. Încearcă din nou actualizarea mai târziu.';

  @override
  String get desktopUpdateNoSpace => 'Nu există suficient spațiu liber pe acest computer pentru actualizare.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX nu se poate înlocui în propriul folder. Pentru actualizări, mută AppImage-ul într-un folder pe care îl poți modifica.';

  @override
  String get desktopUpdateOthersOpen =>
      'Altcineva are NeoPBX deschis pe acest computer. Instalează actualizarea după ce l-a închis.';

  @override
  String desktopUpdateReady(String version) {
    return 'Versiunea $version este gata. NeoPBX repornește pentru ea.';
  }

  @override
  String get desktopUpdateRestart => 'Repornește acum';

  @override
  String get desktopUpdateWaiting =>
      'O actualizare NeoPBX este deja în curs pe acest computer. Se instalează după ce NeoPBX se închide acolo.';

  @override
  String get desktopUpdateWaitsFax => 'Un fax este încă în drum spre sistemul telefonic. Repornește după ce ajunge.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX are nevoie de microfon pentru a înregistra un mesaj de întâmpinare. Permite microfonul pentru NeoPBX în setările computerului, apoi încearcă din nou.';

  @override
  String get desktopWindowMaximize => 'Maximizare';

  @override
  String get desktopWindowMinimize => 'Minimizare';

  @override
  String get desktopWindowRestore => 'Restaurare';

  @override
  String dialCallAgain(String name, String number) {
    return 'Sună din nou pe $name, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'Sună pe $name';
  }

  @override
  String get dialErase => 'Șterge ultimul caracter';

  @override
  String dialExtension(String number) {
    return 'Interior $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Sună, completează $name';
  }

  @override
  String get dialHash => 'Diez';

  @override
  String get dialNothingTyped => 'Nimic scris';

  @override
  String get dialPad => 'Tastatură de apelare';

  @override
  String get dialPaste => 'Lipește';

  @override
  String get dialPasteNotANumber => 'Nu conține un număr de telefon.';

  @override
  String get dialPlaceholder => 'Scrie un nume sau un număr';

  @override
  String get dialPlus => 'Adaugă semnul plus';

  @override
  String get dialSmartPasteCallCopied => 'Apelează numărul copiat';

  @override
  String get dialSmartPasteLabel => 'Număr din clipboard';

  @override
  String get dialStar => 'Stea';

  @override
  String get errorAddressBlocked => 'Cererile de la adresa ta sunt blocate.';

  @override
  String get errorCertificateAuthority =>
      'Acest dispozitiv nu are încredere în autoritatea care a emis certificatul acestei adrese, așa că aplicația nu se conectează.';

  @override
  String get errorCertificateExpired =>
      'Certificatul acestei adrese a expirat sau nu este încă valid, așa că aplicația nu se conectează.';

  @override
  String get errorCertificateManaged =>
      'Dacă organizația ta are propria autoritate, administratorul o introduce pentru NeoPBX în gestionarea dispozitivelor.';

  @override
  String get errorCertificateName =>
      'Certificatul de la această adresă aparține altui server, așa că aplicația nu se conectează.';

  @override
  String get errorNetwork => 'Serverul nu poate fi accesat. Verifică conexiunea și încearcă din nou.';

  @override
  String get errorNoPermission => 'Nu aveți permisiunea să faceți acest lucru. Cereți-o unui administrator.';

  @override
  String get errorRateLimited => 'Prea multe cereri. Așteptați puțin și încercați din nou.';

  @override
  String get errorServer => 'A apărut o eroare pe server. Încearcă din nou.';

  @override
  String get errorTryAgain => 'Încercați din nou';

  @override
  String get faxActionFailed => 'Nu a mers. Încearcă din nou.';

  @override
  String get faxAllBoxes => 'Toate';

  @override
  String get faxAnswer => 'Răspunde prin fax';

  @override
  String get faxApiNoExtension => 'Ai nevoie de o extensie pentru a trimite faxuri.';

  @override
  String get faxApiNumberNotAllowed =>
      'Interiorul tău nu are voie să sune la acest număr, deci nici nu poate primi un fax de la tine. Întreabă un administrator.';

  @override
  String get faxApiNumberUnreachable =>
      'Nicio linie nu ajunge la acest număr. Verifică numărul sau întreabă un administrator.';

  @override
  String get faxApiPagesBusy => 'Serverul desenează acum multe pagini de fax. Încearcă din nou peste câteva secunde.';

  @override
  String get faxApiRecipientEmergency => 'Faxurile nu merg niciodată la numere de urgență. Sună la număr.';

  @override
  String get faxApiRecipientHelpLine => 'Faxurile nu merg niciodată la linii de ajutor. Sună la număr.';

  @override
  String get faxApiRecipientInternal => 'Acest număr intern nu este o cutie de fax. Introdu un număr de fax.';

  @override
  String get faxApiRecipientOwnBox => 'Acesta este numărul cutiei înseși. Introdu numărul de fax al destinatarului.';

  @override
  String get faxBack => 'Înapoi la faxuri';

  @override
  String get faxCall => 'Sună';

  @override
  String faxCancelMessage(String name) {
    return 'Faxul către $name nu se trimite. Paginile deja plecate rămân la destinatar.';
  }

  @override
  String get faxCancelTitle => 'Oprești acest fax?';

  @override
  String get faxCancelled => 'Faxul a fost oprit.';

  @override
  String get faxCover => 'Copertă';

  @override
  String get faxDelete => 'Șterge';

  @override
  String get faxDeleteAsk => 'Șterge…';

  @override
  String get faxDeleteMessage => 'Faxul dispare pentru toți cei care citesc această cutie.';

  @override
  String faxDeleteTitle(String name) {
    return 'Ștergi faxul cu $name?';
  }

  @override
  String get faxDeleted => 'Faxul a fost șters.';

  @override
  String get faxDocuments => 'Documente';

  @override
  String get faxDownloadPdf => 'Descarcă PDF';

  @override
  String get faxErrorBarred => 'Această extensie nu are voie să sune la număr.';

  @override
  String get faxErrorBlocked => 'Numărul este blocat.';

  @override
  String get faxErrorBusy => 'Linia era ocupată.';

  @override
  String get faxErrorCallLimit => 'S-a atins o limită de apeluri a interiorului expeditorului.';

  @override
  String get faxErrorCancelled => 'Faxul a fost anulat.';

  @override
  String get faxErrorDocumentError => 'Documentul faxului nu a putut fi citit.';

  @override
  String get faxErrorFailed => 'Faxul a eșuat.';

  @override
  String get faxErrorFaxFailed => 'Aparatele de fax nu au putut termina faxul.';

  @override
  String get faxErrorHungUp => 'Cealaltă parte a închis în timpul faxului.';

  @override
  String get faxErrorIncomplete => 'Nu au sosit toate paginile.';

  @override
  String get faxErrorInterrupted => 'Serverul a repornit în timpul faxului.';

  @override
  String faxErrorLineDropped(String page) {
    return 'Linia a căzut la pagina $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'Serverul a repornit în timpul acestui fax, deci poate a ajuns la destinatar. Verifică la el înainte să îl trimiți din nou.';

  @override
  String get faxErrorNegotiationFailed => 'Faxurile nu au putut cădea de acord asupra trimiterii.';

  @override
  String get faxErrorNoAnswer => 'Nu a răspuns nimeni.';

  @override
  String get faxErrorNoExtension => 'Expeditorul nu are extensie.';

  @override
  String get faxErrorNoPages => 'Nu a sosit nicio pagină.';

  @override
  String get faxErrorNoRoute => 'Nicio regulă de ieșire nu acoperă acest număr.';

  @override
  String get faxErrorNotAFax => 'La acest număr nu a răspuns un fax.';

  @override
  String get faxErrorRecipientInvalid => 'Faxurile nu pot merge la acest număr.';

  @override
  String get faxErrorRefused => 'Apelurile către acest număr sunt refuzate.';

  @override
  String get faxErrorSenderLeft => 'Expeditorul nu mai poate trimite din această căsuță.';

  @override
  String get faxErrorTimeout => 'Faxul a durat prea mult.';

  @override
  String get faxErrorTooLarge => 'Faxul era prea mare pentru a fi păstrat.';

  @override
  String get faxErrorTransmissionFailed => 'Paginile nu au trecut corect.';

  @override
  String get faxErrorTrunksFailed => 'Niciun trunchi nu a putut prelua apelul.';

  @override
  String get faxErrorUnavailable => 'Numărul nu a putut fi contactat.';

  @override
  String get faxErrorUnknownNumber => 'Numărul nu există.';

  @override
  String faxFileDown(String name) {
    return 'Mută $name în jos';
  }

  @override
  String faxFileRemove(String name) {
    return 'Scoate $name';
  }

  @override
  String faxFileUp(String name) {
    return 'Mută $name în sus';
  }

  @override
  String get faxFiles => 'Fișiere';

  @override
  String get faxForward => 'Redirecționează pe e-mail…';

  @override
  String faxForwardDomains(String domains) {
    return 'Doar adrese de la $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'nume@example.com';

  @override
  String get faxForwardSend => 'Redirecționează';

  @override
  String get faxForwardTitle => 'Redirecționează pe e-mail';

  @override
  String get faxForwardTo => 'Către';

  @override
  String get faxForwardedOne => 'Faxul pleacă pe e-mail.';

  @override
  String get faxFrom => 'De la';

  @override
  String get faxLeftMinute => 'a mai rămas cam 1 minut';

  @override
  String faxLeftMinutes(String count) {
    return 'au mai rămas cam $count min';
  }

  @override
  String get faxLeftSeconds => 'au mai rămas câteva secunde';

  @override
  String get faxLeftUnderMinute => 'a mai rămas sub un minut';

  @override
  String get faxLoadFailed => 'Faxurile nu au putut fi încărcate.';

  @override
  String get faxMarkUnread => 'Marchează ca necitit';

  @override
  String faxMore(String name) {
    return 'Mai multe pentru faxul cu $name';
  }

  @override
  String get faxMyBox => 'Personală';

  @override
  String get faxNew => 'Fax nou';

  @override
  String get faxNewTo => 'Fax nou către acest număr';

  @override
  String get faxNoBoxText => 'Cere unui administrator o cutie de fax.';

  @override
  String get faxNoBoxTitle => 'Nicio cutie de fax';

  @override
  String get faxNoCamera => 'Acest dispozitiv nu are cameră pentru scanare.';

  @override
  String get faxNoPictures => 'Acest server nu poate afișa paginile. Descarcă PDF-ul ca să citești faxul.';

  @override
  String get faxNone => 'Încă nu sunt faxuri.';

  @override
  String get faxNoneFound => 'Niciun fax nu se potrivește.';

  @override
  String get faxNote => 'Notă pe copertă';

  @override
  String get faxNotePlaceholder => 'O notă pentru destinatar';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'Faxul către $name nu a fost trimis. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'Faxul către $name a plecat.';
  }

  @override
  String faxPage(String page) {
    return 'Pagina $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Pagina $page din $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count pagină';
  }

  @override
  String faxPagesOther(String count) {
    return '$count pagini';
  }

  @override
  String get faxPagesStrip => 'Pagini';

  @override
  String get faxPhotos => 'Fotografii';

  @override
  String get faxPreview => 'Paginile așa cum le primește destinatarul';

  @override
  String get faxPreviewEmpty => 'Adaugă un document sau coperta ca să vezi paginile.';

  @override
  String get faxPreviewLoading => 'Se pregătesc paginile';

  @override
  String get faxPreviewTo => 'Scrie un număr de fax sau un nume ca să începi.';

  @override
  String get faxPrint => 'Tipărește';

  @override
  String get faxPrintAgain => 'Tipărește din nou';

  @override
  String faxPrintCancelled(String printer) {
    return 'Netipărit: $printer a fost eliminată.';
  }

  @override
  String get faxPrintElsewhere => 'Tipărește la altă imprimantă';

  @override
  String get faxPrintElsewhereNone => 'Nicio altă imprimantă nu este pregătită.';

  @override
  String faxPrintFailed(String printer) {
    return 'Netipărit la $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Tipărit la $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Se tipărește la $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Poate a fost deja tipărit la $printer. Verifică acolo înainte să tipărești din nou.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Așteaptă $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Aruncă';

  @override
  String get faxPrintoutsDiscardMessage => 'Sunt șterse de pe acest computer. Imprimă-le din nou pentru a le trimite.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Arunci imprimarea în așteptare?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Arunci imprimările în așteptare ($count)?';
  }

  @override
  String get faxPrintoutsJoin => 'Adaugă paginile la acest fax';

  @override
  String faxPrintoutsMoreOne(String count) {
    return 'Încă $count imprimare așteaptă';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return 'Încă $count imprimări așteaptă';
  }

  @override
  String get faxPrintoutsOpen => 'Deschide';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count imprimare așteaptă de la $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return 'Imprimări care așteaptă de la $time: $count';
  }

  @override
  String get faxProgressConnected => 'Conectat';

  @override
  String get faxProgressDialling => 'Formează';

  @override
  String faxProgressFailed(String reason) {
    return 'Netrimis. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Neprimit. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Primește pagina $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, nouă încercare la $time ($attempt din $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Trimite pagina $page din $pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Trimite pagina $page din $pages';
  }

  @override
  String get faxProgressWaiting => 'Așteaptă trimiterea';

  @override
  String get faxReasonBusy => 'Ocupat';

  @override
  String get faxReasonCallLimit => 'Limită de apeluri atinsă';

  @override
  String get faxReasonFailed => 'Eșuat';

  @override
  String get faxReasonFaxFailed => 'Faxurile nu s-au înțeles';

  @override
  String get faxReasonHungUp => 'Cealaltă parte a închis';

  @override
  String get faxReasonNoAnswer => 'Niciun răspuns';

  @override
  String get faxReasonTimeout => 'A durat prea mult';

  @override
  String get faxReasonTrunksFailed => 'Nicio linie liberă';

  @override
  String get faxReasonUnavailable => 'De neatins';

  @override
  String get faxReceived => 'primit';

  @override
  String get faxRefuseCorrupt => 'Un fișier nu poate fi citit. Deschide-l, salvează-l ca PDF și adaugă-l din nou.';

  @override
  String get faxRefuseFailed => 'Faxul nu poate fi pregătit. Încearcă din nou peste puțin timp.';

  @override
  String get faxRefuseNoExtension => 'Ai nevoie de un interior ca să trimiți faxuri. Cere unul unui administrator.';

  @override
  String get faxRefuseNumber => 'Acesta nu e un număr de fax. Verifică-l și scrie-l din nou.';

  @override
  String get faxRefusePdf =>
      'Acest server nu citește PDF. Adaugă paginile ca imagini sau cere unui administrator să instaleze poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'Fișierele depășesc $size. Scoate câteva sau scanează-le la rezoluție mai mică.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Un fax are cel mult $pages pagini. Scoate pagini sau trimite două faxuri.';
  }

  @override
  String get faxRefuseUnsupported => 'Fișierul nu e nici PDF, nici imagine. Salvează-l ca PDF și adaugă-l din nou.';

  @override
  String get faxRetried => 'Faxul se trimite din nou.';

  @override
  String get faxScan => 'Scanează';

  @override
  String get faxScanAgain => 'Refă poza';

  @override
  String get faxScanCrop => 'Trage colțurile la marginile paginii.';

  @override
  String faxScanName(String page) {
    return 'Scanare $page';
  }

  @override
  String get faxScanUse => 'Folosește pagina';

  @override
  String get faxSearch => 'Caută faxuri';

  @override
  String get faxSearchPlaceholder => 'Nume, număr sau subiect';

  @override
  String get faxSend => 'Trimite fax';

  @override
  String get faxSendAgain => 'Trimite din nou';

  @override
  String get faxSendNow => 'Trimite';

  @override
  String faxSendPagesOne(String count) {
    return 'Trimite $count pagină';
  }

  @override
  String faxSendPagesOther(String count) {
    return 'Trimite $count pagini';
  }

  @override
  String get faxSent => 'trimis';

  @override
  String get faxShare => 'Partajează PDF';

  @override
  String get faxStageDone => 'Gata';

  @override
  String get faxStatusCancelled => 'Anulat';

  @override
  String get faxStop => 'Oprește faxul';

  @override
  String get faxSwitch => 'Mesagerie vocală sau fax';

  @override
  String faxTabNew(String count) {
    return 'Mesagerie vocală și fax, noi: $count';
  }

  @override
  String get faxTo => 'Către';

  @override
  String get faxToChange => 'Alege alt destinatar';

  @override
  String get faxToPlaceholder => 'Număr de fax sau nume';

  @override
  String get faxUnknownNumber => 'Număr necunoscut';

  @override
  String get faxUnread => 'necitit';

  @override
  String forwardActiveAll(String number) {
    return 'Toate apelurile merg la $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Apelurile când e ocupat merg la $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Apelurile fără răspuns merg la $number';
  }

  @override
  String get forwardTurnOff => 'Oprește';

  @override
  String forwardingAllCallers(String when) {
    return '$when: toți apelanții';
  }

  @override
  String get forwardingAllCallersShort => 'Toți apelanții';

  @override
  String get forwardingBoxUnknown => 'O căsuță pe care nu o poți vedea';

  @override
  String get forwardingBusyNow => 'Ocupat';

  @override
  String get forwardingCallerPattern => 'Apelanți';

  @override
  String get forwardingCallerPatternHint =>
      'Un număr, un interior, anonymous sau cifre cu * la început sau la sfârșit. Gol pentru toți apelanții.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Apelanți: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'Redirecționarea a fost modificată între timp. Acum se vede starea actuală; fă din nou modificarea.';

  @override
  String get forwardingChooseBox => 'Alege o căsuță';

  @override
  String get forwardingChooseExtension => 'Alege un interior';

  @override
  String get forwardingColDays => 'Zile';

  @override
  String get forwardingDaysEvery => 'În fiecare zi';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, de la $from la $to';
  }

  @override
  String get forwardingDaysWeekdays => 'De luni până vineri';

  @override
  String get forwardingDaysWeekend => 'Weekend';

  @override
  String get forwardingDid => 'Număr apelat';

  @override
  String get forwardingDidHint => 'Doar apelurile către acest număr. Gol pentru orice apel.';

  @override
  String forwardingDidLine(String number) {
    return 'Către $number';
  }

  @override
  String get forwardingDndNote =>
      'Nu deranja nu face să sune niciun dispozitiv. Apelurile merg unde spun regulile de mai jos sau se încheie. Timp de o oră după un apel de urgență, apelurile din exterior sună totuși, pentru că serviciile de urgență pot suna înapoi.';

  @override
  String get forwardingDuration => 'Pentru cât timp';

  @override
  String get forwardingDurationHint => 'După acest timp starea revine la cea de dinainte.';

  @override
  String get forwardingDurationNone => 'Până o schimb eu';

  @override
  String get forwardingExceptionAdd => 'Adaugă excepție';

  @override
  String get forwardingExceptionAddTitle => 'Adaugă excepție';

  @override
  String get forwardingExceptionDelete => 'Șterge';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Ștergi excepția $name? Apelurile ei urmează din nou regulile stării.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Șterge excepția';

  @override
  String get forwardingExceptionDeleted => 'Excepție ștearsă.';

  @override
  String get forwardingExceptionDestination => 'Unde merg apelurile';

  @override
  String get forwardingExceptionEdit => 'Editează';

  @override
  String get forwardingExceptionEditTitle => 'Editează excepția';

  @override
  String get forwardingExceptionName => 'Nume';

  @override
  String get forwardingExceptionNameHint => 'Ca s-o găsești din nou, de exemplu Biroul Hamburg.';

  @override
  String get forwardingExceptionSave => 'Salvează excepția';

  @override
  String get forwardingExceptionSaved => 'Excepție salvată.';

  @override
  String get forwardingExceptionUnnamed => 'Fără nume';

  @override
  String get forwardingExceptionsEmpty => 'Nicio excepție. Fiecare apel urmează regulile stării.';

  @override
  String get forwardingExceptionsNote =>
      'Excepțiile vin înaintea regulilor stării, în această ordine. Prima care se potrivește cu apelantul, numărul și ora preia apelul.';

  @override
  String get forwardingExceptionsTitle => 'Excepții';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: apelanți din exterior';
  }

  @override
  String get forwardingFollowHours => 'Schimbă starea după programul de lucru';

  @override
  String get forwardingFollowHoursHint => 'O stare setată manual rămâne până la următoarea schimbare a programului.';

  @override
  String get forwardingFrom => 'De la';

  @override
  String get forwardingHoursInvalid => 'Introdu ambele ore, sau niciuna, și două ore diferite.';

  @override
  String get forwardingHoursNote =>
      'Fără zile, contează fiecare zi. Fără ore, contează toată ziua. Orele sunt în fusul orar al departamentului.';

  @override
  String get forwardingHoursTitle => 'Zile și ore';

  @override
  String get forwardingIgnoreRingGroups => 'Lasă-mă în afara apelurilor către grupurile de sunare';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: apelanți din această centrală';
  }

  @override
  String get forwardingLoadFailed => 'Nu s-a putut încărca.';

  @override
  String get forwardingMessage => 'Mesaj';

  @override
  String get forwardingMessageHint => 'Ceilalți îl văd lângă starea ta, de exemplu Revin la ora 14.';

  @override
  String get forwardingMobileConfirm => 'Acceptă apelurile pe mobil cu 1';

  @override
  String get forwardingMobileConfirmHint =>
      'Mobilul aude un ton și preia apelul cu 1. Dacă răspunde căsuța vocală a mobilului, apelul contează ca nepreluat.';

  @override
  String get forwardingMobileNumber => 'Număr de mobil';

  @override
  String get forwardingMobileNumberHint =>
      'Numărul pe care îl sună Mobilul meu. Apelul pleacă ca unul pe care îl faci tu, cu restricția ta de apeluri.';

  @override
  String get forwardingMobileTitle => 'Mobilul meu';

  @override
  String get forwardingMultipleCalls => 'Acceptă mai multe apeluri în timpul unui apel';

  @override
  String get forwardingMultipleCallsHint =>
      'Oprit: cât timp ești într-un apel, apelurile noi urmează regula pentru ocupat.';

  @override
  String get forwardingNameCustom1 => 'Numele primei stări proprii';

  @override
  String get forwardingNameCustom2 => 'Numele celei de-a doua stări proprii';

  @override
  String get forwardingNamesNote => 'Numele tale pentru cele două stări proprii. Gol preia numele centralei.';

  @override
  String get forwardingNamesTitle => 'Numele stărilor';

  @override
  String get forwardingNoExtension =>
      'Contul tău nu are interior, deci nici stare sau redirecționare. Cere unul unui administrator.';

  @override
  String get forwardingOfficeHoursTitle => 'Program de lucru';

  @override
  String get forwardingPickPlace => 'Alege o destinație';

  @override
  String get forwardingPush => 'Anunță aplicațiile despre apelurile primite';

  @override
  String get forwardingQueues => 'Cozi';

  @override
  String get forwardingQueuesHint =>
      'Ce face această stare cu autentificările tale în cozi. Delogarea te scoate din cozi și te readuce când alegi o stare care nu deloghează.';

  @override
  String get forwardingQueuesKeep => 'Lasă-le cum sunt';

  @override
  String get forwardingQueuesLogIn => 'Conectează-mă la cozile mele';

  @override
  String get forwardingQueuesLogOut => 'Deconectează-mă din cozile mele';

  @override
  String get forwardingRebound => 'Sună din nou aici dacă acolo nu răspunde nimeni';

  @override
  String get forwardingRingDevices => 'Fă să sune dispozitivele mele';

  @override
  String get forwardingRingDevicesHint => 'Oprit trimite fiecare apel imediat la regula fără răspuns.';

  @override
  String get forwardingRingMobile => 'Fă să sune și mobilul meu în același timp';

  @override
  String get forwardingRingMobileHint => 'Are nevoie de un număr de mobil mai jos.';

  @override
  String get forwardingRingSeconds => 'Timp de sunare în secunde';

  @override
  String get forwardingRingSecondsHint =>
      'Cât sună dispozitivele înainte ca un apel să conteze ca nepreluat. 0 preia timpul interiorului.';

  @override
  String get forwardingRingSecondsInvalid => 'Timpul de sunare este 0 sau între 5 și 600 de secunde.';

  @override
  String get forwardingRulesNote =>
      'Alege o stare și spune unde merg apelurile ei. Apelanții din această centrală și cei din exterior pot merge în locuri diferite.';

  @override
  String get forwardingRulesTitle => 'Redirecționare după stare';

  @override
  String get forwardingSameForAll => 'La fel pentru toți apelanții';

  @override
  String get forwardingSave => 'Salvează redirecționarea';

  @override
  String get forwardingSaveFailed => 'Redirecționarea nu a putut fi salvată.';

  @override
  String get forwardingSaved => 'Redirecționare salvată.';

  @override
  String get forwardingSendTo => 'Trimite apelurile către';

  @override
  String get forwardingSkipHolidays => 'Nu în zilele de sărbătoare';

  @override
  String get forwardingStatusCustom1 => 'Prânz';

  @override
  String get forwardingStatusCustom2 => 'Deplasare';

  @override
  String get forwardingTargetBusy => 'Ton de ocupat';

  @override
  String get forwardingTargetCallFlow => 'Flux de apeluri';

  @override
  String get forwardingTargetExtension => 'Alt interior';

  @override
  String get forwardingTargetExternal => 'Număr extern';

  @override
  String get forwardingTargetFax => 'Căsuță de fax';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'Unei reguli din $status îi lipsește interiorul sau numărul.';
  }

  @override
  String get forwardingTargetMenu => 'Meniu';

  @override
  String get forwardingTargetMissing => 'Alege un interior sau introdu un număr.';

  @override
  String get forwardingTargetMyMobile => 'Mobilul meu';

  @override
  String get forwardingTargetNone => 'Nicăieri, încheie apelul';

  @override
  String get forwardingTargetQueue => 'Coadă';

  @override
  String get forwardingTargetRingGroup => 'Grup de apel';

  @override
  String get forwardingTargetUnknown => 'O destinație pe care nu o poți vedea';

  @override
  String get forwardingTargetVoicemail => 'Mesagerie vocală';

  @override
  String get forwardingTo => 'Până la';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Până la $at, apoi $status';
  }

  @override
  String get forwardingWhenBreak => 'În pauze';

  @override
  String get forwardingWhenBusy => 'Când e ocupat';

  @override
  String get forwardingWhenBusyHint => 'Când nu mai accepți apeluri sau respingi unul.';

  @override
  String get forwardingWhenClosed => 'În afara programului';

  @override
  String get forwardingWhenHoliday => 'În sărbători';

  @override
  String get forwardingWhenNoAnswer => 'Când nu răspunde nimeni';

  @override
  String get forwardingWhenNoAnswerHint => 'După timpul de sunare, sau imediat dacă nu sună niciun dispozitiv.';

  @override
  String get forwardingWhenOpen => 'În timpul programului';

  @override
  String get forwardingWhenTimes => 'În anumite zile și la anumite ore';

  @override
  String get forwardingWhenUnregistered => 'Când niciun dispozitiv nu e conectat';

  @override
  String get forwardingWhenUnregisteredHint =>
      'Când niciunul dintre telefoanele, aplicațiile sau telefoanele web ale tale nu e conectat.';

  @override
  String get hold => 'Așteptare';

  @override
  String get keypad => 'Tastatură';

  @override
  String get knockAdmit => 'Primește';

  @override
  String knockCount(String count) {
    return 'În așteptare: $count';
  }

  @override
  String get knockDeny => 'Respinge';

  @override
  String get knockFailed => 'Nu a funcționat. Încearcă din nou.';

  @override
  String get knockJoin => 'Alătură-te';

  @override
  String knockMore(String count) {
    return 'Mai așteaptă: $count';
  }

  @override
  String get knockNone => 'Acum nu așteaptă nimeni';

  @override
  String get knockNotice => 'Cineva așteaptă întâlnirea dvs.';

  @override
  String get knockPersonal => 'Cameră personală';

  @override
  String get knockTitle => 'Persoane care așteaptă întâlnirile dvs.';

  @override
  String get microphone => 'Microfon';

  @override
  String get mute => 'Fără sunet';

  @override
  String get password => 'Parolă';

  @override
  String get phoneDeviceDisabled =>
      'Acest dispozitiv este oprit pentru apeluri. Cere unui administrator să îl pornească.';

  @override
  String get phoneDeviceRemoved =>
      'Acest dispozitiv a fost eliminat. Conectează-te din nou pentru a efectua și primi apeluri aici.';

  @override
  String get phoneNoCalls => 'Momentan nu sunt posibile apeluri pe acest dispozitiv.';

  @override
  String get phoneReplaced => 'Telefonul a fost deschis în altă copie a acestei aplicații.';

  @override
  String get phoneServerRefused => 'Serverul nu a acceptat acest dispozitiv.';

  @override
  String get phoneSetupCopy => 'Copiază linkul';

  @override
  String get phoneSetupExpired => 'Linkul de configurare a expirat.';

  @override
  String get phoneSetupHide => 'Ascunde';

  @override
  String get phoneSetupLink => 'Link pentru configurarea aplicației';

  @override
  String get phoneSetupQr => 'Cod QR pentru configurarea aplicației';

  @override
  String get phoneSetupReplace => 'Înlocuiește';

  @override
  String get phoneSetupScan =>
      'Scanează acest cod în aplicația NeoPBX. Linkul funcționează o singură dată și expiră după cinci minute.';

  @override
  String get phoneSetupShow => 'Afișează codul QR';

  @override
  String get phoneSetupTitle => 'Configurează aplicația pe telefon';

  @override
  String get phoneSignInUnreadable =>
      'Aplicația nu poate citi autentificarea salvată. Deblochează portcheiul sau autentifică-te din nou.';

  @override
  String get pushCheckBattery =>
      'Economisirea bateriei poate împiedica apelurile să sune când NeoPBX rulează în fundal.';

  @override
  String get pushCheckDoNotDisturb =>
      'Nu deranja reține apelurile. Permite apelurile de la oricine ca să le auzi sunând.';

  @override
  String get pushCheckFullScreen => 'Apelurile nu pot ocupa ecranul când telefonul este blocat.';

  @override
  String get pushCheckMicrophone => 'Microfonul este oprit pentru NeoPBX. Cealaltă persoană nu te aude.';

  @override
  String get pushCheckNotifications =>
      'Notificările sunt oprite pentru NeoPBX. Cu aplicația închisă, apelurile s-ar putea să nu apară.';

  @override
  String get pushChecksOk => 'Nimic pe acest telefon nu împiedică apelurile să sune.';

  @override
  String get pushChecksText => 'Verifică dacă apelurile ajung pe acest telefon când NeoPBX este închis.';

  @override
  String get pushChecksTitle => 'Apeluri când aplicația este închisă';

  @override
  String get pushEndedOffline => 'Apelul s-a încheiat cât timp acest telefon era offline.';

  @override
  String get pushNewFax => 'Fax nou';

  @override
  String get pushNewVoicemail => 'Mesaj vocal nou';

  @override
  String get pushOnlyWhileOpen =>
      'Această versiune nu are serviciu push, așa că apelurile sosesc doar cât timp NeoPBX este deschis.';

  @override
  String get pushProvisionalCaller => 'Apel NeoPBX';

  @override
  String get pushTestButton => 'Trimite un apel de test pe acest telefon';

  @override
  String get pushTestCallName => 'Apel de test NeoPBX';

  @override
  String get pushTestLost =>
      'Apelul de test a plecat din centrală, dar nu a ajuns pe acest telefon. Verifică punctele de mai sus.';

  @override
  String get pushTestRang => 'Apelul de test a sunat pe acest telefon.';

  @override
  String get pushTestRefused =>
      'Serviciul push a refuzat apelul de test. Roagă administratorul să verifice releul push.';

  @override
  String get pushTestSent => 'Închide acum aplicația sau blochează telefonul. Apelul de test sună în 10 secunde.';

  @override
  String get pushTestUnknown => 'Centrala nu poate spune ce s-a întâmplat cu apelul de test.';

  @override
  String get pushTestWaiting => 'Apelul de test este pe drum.';

  @override
  String get queuesActionFailed => 'Nu a funcționat. Încearcă din nou.';

  @override
  String get queuesEndBreak => 'Încheie pauza';

  @override
  String get queuesLogInAll => 'Conectează peste tot';

  @override
  String get queuesLogOutAll => 'Deconectează peste tot';

  @override
  String get queuesLoggedIn => 'Conectat';

  @override
  String queuesLoggedInTo(String name) {
    return 'Conectat la $name';
  }

  @override
  String get queuesMineFailed => 'Cozile tale nu au putut fi încărcate.';

  @override
  String get queuesOnBreakSince => 'În pauză din';

  @override
  String get queuesStateAvailable => 'Liber';

  @override
  String get queuesStateBusy => 'În apel';

  @override
  String get queuesStateLoggedOut => 'Deconectat';

  @override
  String get queuesStateOnBreak => 'În pauză';

  @override
  String get queuesStateRinging => 'Sună';

  @override
  String get queuesStateWrapUp => 'Post-apel';

  @override
  String get queuesTakeBreak => 'Ia o pauză';

  @override
  String get queuesTitle => 'Cozile mele';

  @override
  String get readOnlyPage => 'Puteți vedea această pagină, dar nu o puteți modifica.';

  @override
  String get recentAddContact => 'Adaugă la contacte';

  @override
  String get recentAll => 'Toate';

  @override
  String get recentCallBack => 'Sună înapoi';

  @override
  String get recentContactsDenied => 'Permite accesul la contacte în setările telefonului pentru a salva acest număr.';

  @override
  String get recentCopyNumber => 'Copiază numărul';

  @override
  String get recentDetailFailed => 'Detaliile apelului nu au putut fi încărcate.';

  @override
  String get recentEarpiece => 'Cască';

  @override
  String get recentElsewhere => 'Preluat de altcineva';

  @override
  String get recentEmptyIncoming => 'Niciun apel primit.';

  @override
  String get recentEmptyMissed => 'Niciun apel pierdut.';

  @override
  String get recentEmptyOutgoing => 'Niciun apel efectuat.';

  @override
  String get recentEmptyText =>
      'Apelurile pe care le faci și le primești pe oricare dintre dispozitivele tale apar aici.';

  @override
  String get recentEmptyTitle => 'Încă nu sunt apeluri';

  @override
  String get recentFactCall => 'Apel';

  @override
  String get recentFactDevice => 'Dispozitiv';

  @override
  String get recentFactLength => 'Durată';

  @override
  String get recentFactLine => 'Linie';

  @override
  String get recentFactQuality => 'Calitate';

  @override
  String get recentFactQueue => 'Coadă';

  @override
  String get recentFactWhen => 'Când';

  @override
  String get recentHelpLine => 'Linie de ajutor';

  @override
  String get recentHiddenNumber => 'Număr ascuns';

  @override
  String get recentIncoming => 'Primit';

  @override
  String get recentLoadFailed => 'Apelurile nu au putut fi încărcate.';

  @override
  String get recentLoadMore => 'Încarcă mai multe';

  @override
  String get recentMissed => 'Pierdut';

  @override
  String get recentMissedAsFax => 'Apel pierdut, suna ca un fax';

  @override
  String get recentNoExtension => 'Contul tău nu are încă o extensie.';

  @override
  String get recentOpenDialPad => 'Deschide tastatura';

  @override
  String get recentOutgoing => 'Efectuat';

  @override
  String get recentPause => 'Pauză';

  @override
  String get recentPlay => 'Redă';

  @override
  String get recentPlayerFailed => 'Sunetul nu a putut fi redat.';

  @override
  String get recentPosition => 'Poziție';

  @override
  String get recentRecordingForbidden => 'Nu poți asculta înregistrări pe acest server.';

  @override
  String get recentRecordingProcessing => 'Înregistrarea este în curs de pregătire.';

  @override
  String get recentRecordingTitle => 'Înregistrare';

  @override
  String get recentSavedContact => 'Salvat în contacte';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Vorbitor $channel';
  }

  @override
  String get recentSummaryTitle => 'Rezumat';

  @override
  String get recentTranscribe => 'Transcrie';

  @override
  String get recentTranscriptLoadFailed => 'Transcrierea nu a putut fi încărcată.';

  @override
  String get recentTranscriptNone => 'Nu există transcriere.';

  @override
  String get recentTranscriptPending => 'Transcrierea se face acum.';

  @override
  String get recentTranscriptSilent => 'Nimeni nu a vorbit.';

  @override
  String get recentTranscriptTitle => 'Transcriere';

  @override
  String get record => 'Înregistrează';

  @override
  String get recordingsActionFailed => 'Nu a mers. Încearcă din nou.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from către $to';
  }

  @override
  String get recordingsDelete => 'Șterge';

  @override
  String get recordingsDeleteConfirm => 'Înregistrarea se șterge de pe server și din arhivă. Nu se poate anula.';

  @override
  String get recordingsDeleteTitle => 'Ștergi această înregistrare?';

  @override
  String get recordingsEmpty => 'Niciun apel nu a fost încă înregistrat.';

  @override
  String get recordingsLoadFailed => 'Înregistrările nu au putut fi încărcate.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: neînregistrat';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: neînregistrat începând cu $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: neînregistrat de la $from la $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: neînregistrat până la $to';
  }

  @override
  String get recordingsNotPlayable => 'Această înregistrare nu are fișier de redat.';

  @override
  String get recordingsTitle => 'Înregistrări';

  @override
  String get recoveryCode => 'Cod de recuperare';

  @override
  String get refresh => 'Reîmprospătează';

  @override
  String get retry => 'Reîncearcă';

  @override
  String get save => 'Salvează';

  @override
  String get sessionsAppHeading => 'Sesiuni ale aplicațiilor';

  @override
  String get sessionsBrowserHeading => 'Sesiuni de browser';

  @override
  String get sessionsBrowserWebOnly => 'Sesiunile de browser pot fi văzute și încheiate doar în consola web.';

  @override
  String get sessionsEmpty => 'Nu există sesiuni.';

  @override
  String get sessionsEnd => 'Încheie';

  @override
  String get sessionsEndFailed => 'Sesiunea nu a putut fi încheiată.';

  @override
  String get sessionsEndThisPhone =>
      'Aceasta deconectează acest telefon de la această centrală. Te poți conecta din nou mai târziu.';

  @override
  String sessionsLastSeen(String time) {
    return 'Ultima activitate: $time';
  }

  @override
  String get sessionsLoadFailed => 'Sesiunile nu au putut fi încărcate.';

  @override
  String get sessionsOwnNote => 'Unde este conectat acum contul tău.';

  @override
  String get sessionsSignOutEverywhere => 'Deconectează-te peste tot…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Fiecare sesiune a contului tău se încheie, inclusiv aceasta. Apoi te conectezi din nou.';

  @override
  String sessionsStartedAt(String date) {
    return 'Conectat $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Conectat $date de la $ip';
  }

  @override
  String get sessionsTitle => 'Sesiuni';

  @override
  String get sessionsUnknownDevice => 'Browser necunoscut';

  @override
  String get settingsAbout => 'Despre';

  @override
  String get settingsAllowNotifications => 'Permite notificările';

  @override
  String get settingsAppLock => 'Blocare aplicație';

  @override
  String get settingsAppLock15m => '15 minute';

  @override
  String get settingsAppLock1m => '1 minut';

  @override
  String get settingsAppLock30m => '30 de minute';

  @override
  String get settingsAppLock5m => '5 minute';

  @override
  String get settingsAppLockAfter => 'Blochează după';

  @override
  String get settingsAppLockHint =>
      'Blochează deschiderea aplicației cu amprentă, recunoaștere facială sau blocarea ecranului telefonului și ascunde conținutul în comutatorul de aplicații. Apelurile primite și notificările apar în continuare.';

  @override
  String get settingsAppLockImmediately => 'Imediat';

  @override
  String get settingsAppLockUnavailable =>
      'Configurează mai întâi amprenta, recunoașterea facială sau blocarea ecranului în setările telefonului.';

  @override
  String get settingsAppLockedReason => 'Deblochează NeoPBX';

  @override
  String get settingsAppLockedTitle => 'NeoPBX este blocat';

  @override
  String get settingsAppUnlock => 'Deblochează';

  @override
  String get settingsAppearance => 'Aspect';

  @override
  String get settingsCallWaiting => 'Apel în așteptare';

  @override
  String get settingsCalls => 'Apeluri';

  @override
  String get settingsClose => 'Închide setările';

  @override
  String get settingsDefaultRoute => 'Rută audio implicită';

  @override
  String get settingsDeviceOffline => 'Deconectat';

  @override
  String get settingsDeviceOnline => 'Conectat';

  @override
  String get settingsDevicesEmpty => 'Niciun dispozitiv înregistrat.';

  @override
  String get settingsDevicesHeading => 'Dispozitive înregistrate';

  @override
  String get settingsDevicesNoPermission => 'Doar administratorii pot vedea dispozitivele din acest sistem telefonic.';

  @override
  String get settingsDiagnostics => 'Salvează diagnoza';

  @override
  String get settingsDiagnosticsFailed => 'Fișierul de diagnoză nu a putut fi salvat.';

  @override
  String get settingsDiagnosticsHint => 'Scrie un fișier fără tokenuri, numere de telefon sau nume.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Diagnoza a fost salvată în $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Dacă un apel nu a mers bine, salvează asta imediat după și trimite fișierul persoanei care administrează sistemul telefonic.';

  @override
  String get settingsForwarding => 'Redirecționare';

  @override
  String get settingsForwardingTitle => 'Stare și redirecționare';

  @override
  String get settingsGallery => 'Galeria de componente';

  @override
  String get settingsInputLevel => 'Nivel intrare';

  @override
  String get settingsLanguage => 'Limbă';

  @override
  String get settingsLicences => 'Licențe';

  @override
  String get settingsLicencesNotices => 'Mențiuni terți';

  @override
  String get settingsLicencesPackages => 'Pachete';

  @override
  String get settingsMoveDown => 'Mută în jos';

  @override
  String get settingsMoveUp => 'Mută în sus';

  @override
  String get settingsNoiseDefault => 'Reducere zgomot implicit';

  @override
  String get settingsNotifications => 'Notificări';

  @override
  String get settingsNotifyCalls => 'Apeluri primite';

  @override
  String get settingsNotifyFax => 'Faxuri';

  @override
  String get settingsNotifyHidePreview => 'Ascunde expeditorul și textul mesajului';

  @override
  String get settingsNotifyHidePreviewHint => 'Afișează doar NeoPBX și Mesaj nou, fără răspuns rapid.';

  @override
  String get settingsNotifyMeetings => 'Întâlniri';

  @override
  String get settingsNotifyMessages => 'Mesaje';

  @override
  String get settingsNotifyMissed => 'Apeluri pierdute';

  @override
  String get settingsNotifyOngoing => 'Apeluri în desfășurare';

  @override
  String get settingsNotifyPermissionOff => 'Notificările sunt dezactivate în setările telefonului.';

  @override
  String get settingsNotifyVoicemail => 'Mesagerie vocală';

  @override
  String get settingsOpenPhoneSettings => 'Deschide setările telefonului';

  @override
  String get settingsPermissionDefault => 'Încă nu s-a cerut';

  @override
  String get settingsPermissionDenied => 'Blocat';

  @override
  String get settingsPermissionGranted => 'Permis';

  @override
  String get settingsPhoneCallList => 'Afișează apelurile în lista de apeluri a telefonului';

  @override
  String get settingsPhoneSystemActive => 'Tastatura apelează de aici';

  @override
  String get settingsPhoneSystemName => 'Nume pe acest telefon';

  @override
  String get settingsPhoneSystemRename => 'Redenumește';

  @override
  String get settingsPhoneSystemRenameTitle => 'Redenumește sistemul telefonic';

  @override
  String get settingsPlayTone => 'Redă tonul de apel';

  @override
  String get settingsRemove => 'Elimină de pe acest telefon';

  @override
  String get settingsRemoveEmergency => 'Un apel de urgență este în curs. Închide mai întâi.';

  @override
  String get settingsRemoveText =>
      'Aplicația se deconectează și uită această centrală. O poți adăuga din nou mai târziu.';

  @override
  String settingsRemoveTitle(String name) {
    return 'Elimini $name?';
  }

  @override
  String get settingsRingTone => 'Ton de apel';

  @override
  String get settingsRingToneSystem => 'Implicit al telefonului';

  @override
  String get settingsRouteBluetooth => 'Bluetooth sau căști';

  @override
  String get settingsRouteEarpiece => 'Telefon';

  @override
  String get settingsRouteSpeaker => 'Difuzor';

  @override
  String get settingsRunSetup => 'Rulează configurarea din nou';

  @override
  String get settingsSameAsPhone => 'La fel ca telefonul';

  @override
  String get settingsSecurity => 'Securitate';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: server $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: versiune indisponibilă';
  }

  @override
  String get settingsSessionsAndDevices => 'Sesiuni și dispozitive';

  @override
  String get settingsSessionsThisPhone => 'Acest telefon';

  @override
  String get settingsSignInAgain => 'Conectează-te din nou';

  @override
  String get settingsSignOutAfterCall => 'Se deconectează când se încheie apelul.';

  @override
  String get settingsSignOutNotDeleted =>
      'Deconectat. Autentificarea salvată nu a putut fi ștearsă încă de pe acest dispozitiv. NeoPBX încearcă din nou.';

  @override
  String get settingsSignOutPhone => 'Deconectează-te de pe acest telefon';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Nu vei mai primi apeluri de la $name pe acest telefon până nu te conectezi din nou.';
  }

  @override
  String get settingsSmartPaste => 'Lipire inteligentă';

  @override
  String get settingsSmartPasteHint => 'Oferă apelarea sau lipirea când în clipboard se află un număr de telefon.';

  @override
  String get settingsStaySignedIn => 'Rămâi conectat';

  @override
  String get settingsStopTest => 'Oprește';

  @override
  String get settingsTestMic => 'Testează microfonul';

  @override
  String get settingsTestSpeaker => 'Redă un ton de test';

  @override
  String get settingsTitle => 'Setări';

  @override
  String get settingsToneBright => 'Luminos';

  @override
  String get settingsToneChord => 'Acord';

  @override
  String get settingsToneClassic => 'Clasic';

  @override
  String get settingsToneSoft => 'Blând';

  @override
  String settingsVersion(String version) {
    return 'Versiunea $version';
  }

  @override
  String get settingsVibration => 'Vibrații';

  @override
  String get setupAudioText => 'Spune ceva. Bara se mișcă atunci când microfonul te aude.';

  @override
  String get setupAudioTitle => 'Testează sunetul';

  @override
  String get setupMicAllow => 'Permite microfonul';

  @override
  String get setupMicAllowed => 'Microfonul este permis.';

  @override
  String get setupMicText =>
      'NeoPBX are nevoie de microfon pentru a efectua și primi apeluri. Sunetul este trimis doar în timpul unui apel.';

  @override
  String get setupNotificationsAllowed => 'Notificările sunt permise.';

  @override
  String get setupNotificationsText =>
      'NeoPBX folosește notificări pentru a te anunța despre apeluri primite, mesaje și mesagerie vocală.';

  @override
  String get setupPlayTestSound => 'Redă un sunet de test';

  @override
  String get setupSkip => 'Omite';

  @override
  String get setupStart => 'Începe';

  @override
  String setupStep(String current, String total) {
    return 'Pasul $current din $total';
  }

  @override
  String get setupSystemText =>
      'Apelurile de pe tastatură trec prin acest sistem telefonic. Poți adăuga altul mai târziu în Setări.';

  @override
  String get setupSystemTitle => 'Alege sistemul tău telefonic';

  @override
  String get signIn => 'Conectare';

  @override
  String get signInAddressNotAllowed => 'Această centrală nu poate fi accesată de la adresa ta.';

  @override
  String get signInCode => 'Cod';

  @override
  String get signInCodeText =>
      'Deschide aplicația de autentificare și introdu cele șase cifre pe care le arată pentru această centrală.';

  @override
  String get signInCodeTitle => 'Introdu codul';

  @override
  String get signInEnrolAccountNote =>
      'Asigură-te că ai încredere în această centrală înainte de a continua. Telefonul se va conecta la contul care a creat codul.';

  @override
  String get signInEnrolCameraDenied =>
      'Permite accesul la cameră în setările telefonului pentru a scana un cod QR sau importă un fișier de configurare.';

  @override
  String get signInEnrolCameraUnavailable =>
      'Nu există nicio cameră disponibilă pe acest dispozitiv. Importă în schimb un fișier de configurare.';

  @override
  String get signInEnrolConfirm => 'Conectează-te la această centrală';

  @override
  String get signInEnrolExpired =>
      'Acest cod de configurare a expirat sau a fost deja folosit. Creează unul nou în consola web și încearcă din nou.';

  @override
  String get signInEnrolInvalid => 'Acel cod sau fișier de configurare nu este valid.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Acest telefon are deja contul $account pe această centrală. Continuarea înlocuiește acea conectare.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Centrală: $host';
  }

  @override
  String get signInEnrolTitle => 'Confirmă configurarea';

  @override
  String get signInErrorUnknown => 'Ceva nu a mers. Încearcă din nou.';

  @override
  String get signInImportFile => 'Importă fișierul de configurare';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Cont: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Acest cod nu funcționează. Cere unul nou persoanei care ți l-a dat.';

  @override
  String get signInInviteNeedsBrowser =>
      'Acest sistem telefonic cere un al doilea factor pe care aplicația nu îl poate configura. Deschide linkul într-un browser, alege parola, apoi autentifică-te aici.';

  @override
  String get signInInviteNote =>
      'Continuă doar dacă ești tu și ai încredere în acest sistem telefonic. Apoi alegi cum te autentifici.';

  @override
  String get signInInviteTitle => 'Invitația ta';

  @override
  String get signInMustEnrol =>
      'Centrala ta cere mai întâi un al doilea factor. Configurează-l în consola web, apoi conectează-te aici.';

  @override
  String get signInNoKeyring =>
      'Acest computer nu are un inel de chei care să-ți păstreze conectarea în siguranță. Configurează GNOME Keyring sau KWallet, apoi încearcă din nou.';

  @override
  String get signInNoMethods => 'Această centrală nu oferă nicio metodă de conectare pentru această aplicație.';

  @override
  String get signInOtherAddress => 'Folosește altă adresă';

  @override
  String get signInPasskey => 'Conectează-te cu o cheie de acces';

  @override
  String get signInPasskeyFailed => 'Conectarea cu cheia de acces nu a funcționat.';

  @override
  String get signInPasskeyNone => 'Nu a fost găsită nicio cheie de acces pentru această centrală pe acest telefon.';

  @override
  String signInPresetServer(String host) {
    return 'Administratorul a setat acest server: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Conectează-te cu $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'Conectarea prin $name nu s-a încheiat.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Această centrală nu poate încă conecta aplicația prin $name. Conectează-te cu parola sau întreabă administratorul.';
  }

  @override
  String get signInRecoverySaved => 'Le-am salvat';

  @override
  String get signInRecoveryText =>
      'Fiecare cod te autentifică o dată dacă pierzi acest telefon. Păstrează-le într-un loc sigur. Le vezi doar acum.';

  @override
  String get signInRecoveryTitle => 'Salvează codurile de recuperare';

  @override
  String get signInScanQr => 'Scanează codul QR';

  @override
  String get signInSessionAfterCall => 'Sesiunea s-a încheiat. Autentifică-te din nou după acest apel.';

  @override
  String get signInSessionEnded => 'Sesiunea ta s-a încheiat pe server, așa că trebuie să te conectezi din nou.';

  @override
  String get signInSessionMigrated =>
      'Aplicația a actualizat modul de conectare, așa că trebuie să te conectezi din nou.';

  @override
  String get signInSessionNotSaved =>
      'Noua autentificare nu a putut fi salvată pe acest dispozitiv. Deblochează dispozitivul sau breloul lui de chei, verifică spațiul de stocare, apoi autentifică-te din nou.';

  @override
  String get signInSessionReused =>
      'A fost folosită o copie mai veche a acestei autentificări, așa că a fost închisă din motive de siguranță. Autentifică-te din nou și verifică în Sesiuni dacă există dispozitive pe care nu le cunoști.';

  @override
  String get signInSessionUnknown =>
      'Această centrală telefonică nu mai recunoaște această autentificare. Autentifică-te din nou.';

  @override
  String get signInSetupNewPassword => 'Parolă nouă';

  @override
  String get signInSetupPasskey => 'Folosește o cheie de acces pe acest telefon';

  @override
  String get signInSetupPasswordMismatch => 'Cele două parole diferă.';

  @override
  String get signInSetupRepeatPassword => 'Repetă parola';

  @override
  String get signInSetupSavePassword => 'Salvează parola';

  @override
  String get signInSetupText => 'De acum te autentifici cu asta. Nimeni altcineva nu o află, nici administratorul tău.';

  @override
  String get signInSetupTitle => 'Alege cum te autentifici';

  @override
  String signInTitle(String name) {
    return 'Conectează-te la $name';
  }

  @override
  String get signInUseAppCode => 'Folosește codul din aplicație';

  @override
  String get signInUseRecovery => 'Folosește un cod de recuperare';

  @override
  String get signOut => 'Deconectare';

  @override
  String get speaker => 'Difuzor';

  @override
  String get speechMakeTranscript => 'Transcrie';

  @override
  String get speechMakeTranscriptAgain => 'Transcrie din nou';

  @override
  String get speechSummaryPending => 'Rezumatul se scrie acum.';

  @override
  String get speechSummaryTitle => 'Rezumat';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Nicio transcriere: $reason';
  }

  @override
  String get speechTranscriptPending => 'Transcrierea se face acum.';

  @override
  String get speechTranscriptSilent => 'Nimeni nu a vorbit.';

  @override
  String get speechTranscriptTitle => 'Transcriere';

  @override
  String get statusActive => 'Activ';

  @override
  String get statusAvailable => 'Disponibil';

  @override
  String get statusAvailableDetail => 'Apelurile sună pe toate dispozitivele tale';

  @override
  String get statusAway => 'Plecat';

  @override
  String get statusAwayDetail => 'Apelurile încă sună, echipa vede că ești plecat';

  @override
  String statusChange(String status) {
    return 'Starea ta: $status. Schimbă starea';
  }

  @override
  String get statusClear => 'Șterge starea';

  @override
  String get statusCustomTime => 'Alege o oră';

  @override
  String get statusDnd => 'Nu deranja';

  @override
  String get statusDndDetail => 'Apelurile merg la mesageria vocală';

  @override
  String get statusDuration1h => '1 oră';

  @override
  String get statusDuration2h => '2 ore';

  @override
  String get statusDuration30m => '30 de minute';

  @override
  String get statusDuration4h => '4 ore';

  @override
  String get statusDuration8h => '8 ore';

  @override
  String get statusNoRingDetail => 'Apelurile nu sună pe dispozitivele tale';

  @override
  String get statusRevertTo => 'Apoi revino la';

  @override
  String get statusSave => 'Salvează';

  @override
  String get statusTitle => 'Starea ta';

  @override
  String statusUntilShort(String time) {
    return 'până la $time';
  }

  @override
  String get stayChannel => 'Conexiune';

  @override
  String get stayConnecting => 'Se conectează';

  @override
  String stayMissed(String time) {
    return 'NeoPBX a fost oprit. Apelurile nu au sunat de la $time.';
  }

  @override
  String get stayOffline => 'Apelurile nu sună acum';

  @override
  String get stayOpenAgain => 'Deschide NeoPBX ca să se conecteze din nou.';

  @override
  String get stayReady => 'Gata pentru apeluri';

  @override
  String get staySetting => 'Rămâi conectat pentru apeluri';

  @override
  String get staySettingText =>
      'Aplicația nu are serviciu push, așa că rămâne conectată ca să sune și închisă. Asta consumă bateria.';

  @override
  String staySystemsAway(String names) {
    return 'Neconectat la $names';
  }

  @override
  String get stepUpCode => 'Codul din aplicația ta';

  @override
  String get stepUpCodeHint => 'Sau unul dintre codurile tale de recuperare.';

  @override
  String get stepUpCodeRequired => 'Introdu codul.';

  @override
  String get stepUpConfirm => 'Confirmă';

  @override
  String get stepUpFailed => 'Parola sau codul este greșit.';

  @override
  String get stepUpMessage => 'Această schimbare are nevoie din nou de parola ta.';

  @override
  String get stepUpPasskey => 'Folosește o cheie de acces';

  @override
  String get stepUpPasskeyFailed => 'Nu a funcționat. O cheie de securitate fără PIN are nevoie și de parolă.';

  @override
  String get stepUpPassword => 'Parola ta';

  @override
  String get stepUpPasswordRequired => 'Introdu parola.';

  @override
  String stepUpProvider(String name) {
    return 'Confirmă la $name că ești tu. Se deschide în browser, apoi revii în aplicație.';
  }

  @override
  String get stepUpProviderContinue => 'Continuă';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Niciun browser de pe acest dispozitiv nu a putut deschide $name. Instalați sau activați un browser și încercați din nou.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name a confirmat că ești tu, dar nu a spus când te-ai conectat, așa că NeoPBX nu poate accepta. Un administrator trebuie să facă $name să trimită ora conectării.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name nu ți-a cerut să te conectezi din nou, așa că nu a putut confirma că ești tu. Deconectează-te de la $name, conectează-te din nou acolo și mai încearcă o dată.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Te-ai conectat la $name ca altă persoană. Conectează-te acolo cu contul tău și încearcă din nou.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name nu a confirmat că ești tu. Conectarea de acolo a fost anulată sau refuzată.';
  }

  @override
  String get stepUpProviderSignedOut =>
      'Între timp ai fost deconectat. Conectează-te din nou și fă modificarea încă o dată.';

  @override
  String get stepUpProviderTooLate => 'Confirmarea a durat prea mult. Încearcă din nou.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name nu poate fi contactat acum. Încearcă din nou peste puțin timp.';
  }

  @override
  String get stepUpTitle => 'Confirmă că ești tu';

  @override
  String get stop => 'Oprește';

  @override
  String get systemsAdd => 'Adaugă o centrală telefonică';

  @override
  String systemsDetail(String name, String number) {
    return '$name, interior $number';
  }

  @override
  String get systemsHeading => 'Centrale telefonice';

  @override
  String get systemsSignedOut => 'Deconectat';

  @override
  String get systemsTitle => 'Centrală telefonică';

  @override
  String get tabsChat => 'Chat';

  @override
  String get tabsContacts => 'Contacte';

  @override
  String get tabsFax => 'Fax';

  @override
  String get tabsRecent => 'Recente';

  @override
  String tabsRecentCount(String count) {
    return 'Recente ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Recente, $count pierdute';
  }

  @override
  String get tabsTeam => 'Echipă';

  @override
  String get tabsVoicemail => 'Mesagerie vocală';

  @override
  String get teamAllDepartments => 'Toate departamentele';

  @override
  String get teamChatAction => 'Chat';

  @override
  String get teamDepartment => 'Departament';

  @override
  String get teamEmptyText => 'Colegii tăi și starea lor apar aici.';

  @override
  String get teamEmptyTitle => 'Niciun coleg de afișat';

  @override
  String get teamEveryone => 'Toți';

  @override
  String teamExtensionLine(String number) {
    return 'Extensia $number';
  }

  @override
  String get teamFavourite => 'Favorit';

  @override
  String get teamFavouriteFailed => 'Favoritul nu a putut fi salvat. Încearcă din nou.';

  @override
  String get teamFavourites => 'Favorite';

  @override
  String get teamFavouritesOnly => 'Arată doar favoritele';

  @override
  String get teamLoadFailed => 'Colegii nu au putut fi încărcați.';

  @override
  String get teamNobodyMatches => 'Nimeni din echipă nu se potrivește.';

  @override
  String get teamNumbers => 'Numere';

  @override
  String get teamPresenceOffline => 'Offline';

  @override
  String get teamPresenceOnCall => 'În apel';

  @override
  String get teamPresenceOnHold => 'În așteptare';

  @override
  String get teamPresenceRinging => 'Sună';

  @override
  String get teamQueueBreak => 'În pauză';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, nimeni nu așteaptă';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count în așteptare';
  }

  @override
  String get teamSearch => 'Caută în echipă';

  @override
  String get teamStatusCustom1 => 'Prânz';

  @override
  String get teamStatusCustom2 => 'Deplasare';

  @override
  String get teamStatusNote => 'Stare';

  @override
  String get themeDark => 'Întunecat';

  @override
  String get themeLight => 'Luminos';

  @override
  String get today => 'Azi';

  @override
  String get undo => 'Anulați';

  @override
  String get updateAllow => 'Android întreabă o dată dacă NeoPBX își poate instala propriile actualizări.';

  @override
  String get updateAllowButton => 'Permite';

  @override
  String get updateBlocked => 'Acest telefon nu permite actualizarea. Întreabă administratorul.';

  @override
  String get updateBusy => 'Nu în timpul unui apel sau cât se trimite un fax. Încearcă din nou după aceea.';

  @override
  String get updateByAdmin => 'Administratorul tău actualizează această aplicație.';

  @override
  String updateDeveloper(String version) {
    return 'Android nu a acceptat versiunea $version: Google nu îi cunoaște încă dezvoltatorul. Opțiunile pentru dezvoltatori ale telefonului pot permite astfel de aplicații.';
  }

  @override
  String get updateInstall => 'Actualizează';

  @override
  String get updateInstallText =>
      'NeoPBX se închide o clipă. Apelurile sună din nou imediat după aceea, și înainte să îl deschizi.';

  @override
  String get updateLook => 'Caută actualizări';

  @override
  String get updateLooking => 'Se caută actualizări…';

  @override
  String get updateNetwork =>
      'Android nu a putut verifica actualizarea. Conectează telefonul la internet și încearcă din nou.';

  @override
  String get updateNoPackage => 'Versiunea nouă nu are un pachet pentru acest dispozitiv.';

  @override
  String get updateNoSpace => 'Nu este destul spațiu pe acest telefon pentru actualizare.';

  @override
  String get updateOtherApp => 'Aplicația care a instalat NeoPBX îl și actualizează.';

  @override
  String get updateOwnBuild => 'Această copie nu este făcută de NeoPBX, așa că nu primește actualizări de la el.';

  @override
  String updateReady(String version) {
    return 'Versiunea $version este gata.';
  }

  @override
  String get updateTitle => 'Actualizări';

  @override
  String get updateUpToDate => 'NeoPBX este la zi.';

  @override
  String updateWaitsWifi(String version) {
    return 'A apărut versiunea $version. Se descarcă imediat ce telefonul este pe Wi-Fi.';
  }

  @override
  String get updateWifiOnly => 'Descarcă doar prin Wi-Fi';

  @override
  String get username => 'Nume de utilizator';

  @override
  String get voicemailAccessDenied => 'Nu ai permisiunea să vezi sau să modifici această căsuță vocală.';

  @override
  String get voicemailActionFailed => 'Nu a mers. Încearcă din nou.';

  @override
  String get voicemailActiveGreeting => 'Mesaj de întâmpinare activ';

  @override
  String get voicemailAudioFailed => 'Înregistrarea nu a putut fi redată. Încearcă din nou.';

  @override
  String get voicemailAudioOutput => 'Ieșire audio';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Ieșire audio: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Oprită: apelanții nu pot lăsa mesaje';

  @override
  String get voicemailBoxPicker => 'Căsuță';

  @override
  String get voicemailCallBack => 'Sună înapoi';

  @override
  String get voicemailChatUnavailable => 'Nu s-a putut deschide chatul cu acest coleg.';

  @override
  String get voicemailColCaller => 'Apelant';

  @override
  String get voicemailColLength => 'Durată';

  @override
  String get voicemailColReceived => 'Primit';

  @override
  String get voicemailDelete => 'Șterge mesajul';

  @override
  String get voicemailDeletedDone => 'Mesajul a fost șters.';

  @override
  String get voicemailDeliveryAttach => 'Un e-mail cu înregistrarea';

  @override
  String get voicemailDeliveryAttachDelete => 'Un e-mail cu înregistrarea, apoi ștergerea ei';

  @override
  String get voicemailDeliveryNone => 'Fără e-mail';

  @override
  String get voicemailDeliveryNotify => 'Un e-mail cu un link';

  @override
  String get voicemailEarpiece => 'Difuzor ureche';

  @override
  String get voicemailEmptyFiltered => 'Niciun mesaj nu se potrivește filtrului.';

  @override
  String get voicemailEmptyText => 'Mesajele pentru tine și căsuțele pe care le poți asculta apar aici.';

  @override
  String get voicemailEmptyTitle => 'Niciun mesaj';

  @override
  String get voicemailFilterAll => 'Toate';

  @override
  String get voicemailFilterHeard => 'Ascultate';

  @override
  String get voicemailFilterNew => 'Noi';

  @override
  String get voicemailForward => 'Redirecționează';

  @override
  String get voicemailForwardHint => 'Căsuța primește o copie; aceasta păstrează mesajul.';

  @override
  String get voicemailForwardPick => 'Alege o căsuță';

  @override
  String get voicemailForwardTitle => 'Redirecționează mesajul';

  @override
  String voicemailForwardedDone(String box) {
    return 'O copie a ajuns la $box.';
  }

  @override
  String get voicemailGreetingBusy => 'În apel';

  @override
  String get voicemailGreetingBusyHint => 'Se aude cât ești într-un alt apel.';

  @override
  String get voicemailGreetingByPhone => 'Înregistrat la telefon';

  @override
  String get voicemailGreetingDefault => 'Mesaj implicit';

  @override
  String get voicemailGreetingDelete => 'Șterge salutul';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Ștergi salutul $greeting? Se aude din nou mesajul implicit.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Ștergi acest salut?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'Salutul $greeting a fost șters.';
  }

  @override
  String get voicemailGreetingName => 'Numele tău';

  @override
  String get voicemailGreetingNameHint => 'Spus în mesajul implicit în locul numărului.';

  @override
  String get voicemailGreetingRecordedState => 'Înregistrat';

  @override
  String get voicemailGreetingTemporary => 'Temporar';

  @override
  String get voicemailGreetingTemporaryHint => 'Se aude în locul celorlalte cât este pornit, de exemplu în concediu.';

  @override
  String get voicemailGreetingUnavailable => 'Indisponibil';

  @override
  String get voicemailGreetingUnavailableHint => 'Se aude când nimeni nu răspunde sau niciun telefon nu este online.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'Salutul $greeting a fost salvat.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Încărcat';

  @override
  String get voicemailGreetingsFailed => 'Saluturile nu au putut fi încărcate.';

  @override
  String get voicemailGroupAdmin => 'Căsuță';

  @override
  String get voicemailGroupMenu => 'Meniu de acces';

  @override
  String get voicemailGroupMenuDesc =>
      'Formează *97 pe un telefon sau sună din exterior și introdu căsuța și PIN-ul ei.';

  @override
  String get voicemailGroupTemporary => 'Salut temporar';

  @override
  String get voicemailHeadphones => 'Căști';

  @override
  String get voicemailLanguageDe => 'Germană';

  @override
  String get voicemailLanguageDefault => 'Ca departamentul';

  @override
  String get voicemailLanguageEn => 'Engleză';

  @override
  String get voicemailListFailed => 'Mesajele nu au putut fi încărcate.';

  @override
  String get voicemailListen => 'Ascultă';

  @override
  String get voicemailLoadFailed => 'Căsuțele tale nu au putut fi încărcate.';

  @override
  String get voicemailLoadMore => 'Arată mai multe';

  @override
  String get voicemailLockedUntil => 'Blocată după PIN-uri greșite până la';

  @override
  String get voicemailMailAddressInvalid => 'Introdu o adresă de e-mail validă sau lasă câmpul gol.';

  @override
  String get voicemailMarkHeard => 'Marchează ca ascultat';

  @override
  String get voicemailMarkNew => 'Marchează ca nou';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX are nevoie de microfon pentru a înregistra un mesaj de întâmpinare. Activează microfonul pentru NeoPBX în setările telefonului, apoi încearcă din nou.';

  @override
  String voicemailNewCount(String count) {
    return '$count noi';
  }

  @override
  String get voicemailNoBox => 'Contul tău nu are interior, deci nu are căsuță.';

  @override
  String get voicemailNoForwardTargets => 'Nu există altă căsuță vocală disponibilă pentru redirecționare.';

  @override
  String get voicemailPause => 'Pauză';

  @override
  String get voicemailPinAgain => 'Același PIN încă o dată';

  @override
  String get voicemailPinChange => 'Schimbă PIN-ul…';

  @override
  String get voicemailPinChoose => 'Alege un PIN…';

  @override
  String get voicemailPinInvalid => 'Introdu între 4 și 12 cifre.';

  @override
  String get voicemailPinMismatch => 'Cele două PIN-uri nu sunt la fel.';

  @override
  String get voicemailPinNew => 'PIN nou';

  @override
  String get voicemailPinRules =>
      'Doar cifre, cel puțin patru. Cifrele repetate, șirurile ca 1234 și numărul interiorului sunt refuzate.';

  @override
  String get voicemailPinSave => 'Salvează PIN-ul';

  @override
  String get voicemailPinSaved => 'PIN-ul a fost salvat.';

  @override
  String get voicemailPinSetHelp => 'Căsuța are un PIN.';

  @override
  String get voicemailPinUnsetHelp => 'Fără PIN căsuța se deschide doar de pe telefoanele ei.';

  @override
  String get voicemailPlay => 'Redă';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Viteză de redare: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Înregistrează din nou';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'Înregistrează $greeting';
  }

  @override
  String get voicemailRecording => 'Se înregistrează';

  @override
  String get voicemailScrubPosition => 'Poziție în mesaj';

  @override
  String get voicemailSelectMessage => 'Selectează un mesaj pentru a-l asculta și a citi transcrierea.';

  @override
  String get voicemailSetDelivery => 'E-mail despre mesaje noi';

  @override
  String get voicemailSetDeliveryHelp => 'Merge la adresa de mai jos, altfel la adresa contului.';

  @override
  String get voicemailSetEnabled => 'Apelanții pot lăsa mesaje';

  @override
  String get voicemailSetEnabledHelp => 'Oprit: nimeni nu ajunge la căsuță și indicatorul de mesaje rămâne stins.';

  @override
  String get voicemailSetLanguage => 'Limba mesajelor vocale';

  @override
  String get voicemailSetLanguageHelp => 'Ce aud apelanții și meniul de acces.';

  @override
  String get voicemailSetLocked => 'Blocare';

  @override
  String get voicemailSetMailAddress => 'Adresă de e-mail';

  @override
  String get voicemailSetMailAddressHelp => 'Gol: adresa contului tău.';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => 'Spune cine a sunat înainte de mesaj';

  @override
  String get voicemailSetPlayReceivedAt => 'Spune când a sosit mesajul';

  @override
  String get voicemailSetSkipPin => 'Fără PIN de pe telefoanele mele';

  @override
  String get voicemailSetSkipPinHelp => '*97 pe unul dintre dispozitivele tale deschide căsuța imediat.';

  @override
  String get voicemailSetTakeUnanswered => 'Preia apelurile la care nu răspunde nimeni';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Când nicio regulă de redirecționare nu preia un apel nepreluat, ocupat sau fără telefon, ajunge aici.';

  @override
  String get voicemailSetTemporary => 'Redă salutul temporar';

  @override
  String get voicemailSetTemporaryHelp => 'Apelanții îl aud în locul celorlalte saluturi.';

  @override
  String get voicemailSetTemporaryMissing => 'Înregistrează sau încarcă mai întâi un salut temporar.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'Setările căsuței vocale au fost modificate între timp. Acum se vede starea actuală; fă din nou modificarea.';

  @override
  String get voicemailSettingsSaved => 'Setările căsuței vocale au fost salvate.';

  @override
  String get voicemailStateHeard => 'Ascultat';

  @override
  String get voicemailStateNew => 'Nou';

  @override
  String get voicemailTabGreetings => 'Saluturi';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Mesagerie vocală, $count noi';
  }

  @override
  String get voicemailTabSettings => 'Setări';

  @override
  String get voicemailUnknownCaller => 'Apelant necunoscut';

  @override
  String get voicemailUnlock => 'Încheie blocarea';

  @override
  String get voicemailUnlocked => 'Blocarea s-a încheiat.';

  @override
  String get yesterday => 'Ieri';
}
