// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Polish (`pl`).
class AppLocalizationsPl extends AppLocalizations {
  AppLocalizationsPl([String locale = 'pl']) : super(locale);

  @override
  String get addAddress => 'Adres';

  @override
  String get addChecking => 'Sprawdzanie adresu';

  @override
  String get addErrorAppTooOld =>
      'Ta aplikacja jest za stara dla tej centrali. Zaktualizuj aplikację i spróbuj ponownie.';

  @override
  String get addErrorCertificate => 'Certyfikat tego adresu jest nieważny, więc aplikacja się nie łączy.';

  @override
  String get addErrorEmpty => 'Najpierw wpisz adres.';

  @override
  String get addErrorHttp => 'Aplikacja łączy się tylko przez https.';

  @override
  String get addErrorInvalid => 'To nie jest adres. Wpisz go tak: pbx.example.com.';

  @override
  String get addErrorNetwork => 'Adres jest nieosiągalny. Sprawdź go i połączenie.';

  @override
  String get addErrorNotNeopbx => 'Pod tym adresem nie odpowiada żaden NeoPBX.';

  @override
  String get addErrorServerTooOld =>
      'Ta centrala jest za stara dla tej aplikacji. Poproś administratora o jej aktualizację.';

  @override
  String get addText => 'Wpisz adres swojej centrali telefonicznej. Administrator może ci go podać.';

  @override
  String get answer => 'Odbierz';

  @override
  String get askFirst => 'Najpierw zapytaj';

  @override
  String get audio => 'Dźwięk';

  @override
  String get backToCall => 'Wróć do połączenia';

  @override
  String get barSettings => 'Ustawienia';

  @override
  String barSystem(String name) {
    return 'Centrala telefoniczna: $name. Zmień';
  }

  @override
  String get call => 'Zadzwoń';

  @override
  String get callActionNotSent => 'Nie udało się. Nie można połączyć się z serwerem.';

  @override
  String callAddBusy(String name) {
    return '$name: zajęte';
  }

  @override
  String callAddDeclined(String name) {
    return '$name: odrzucono';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name nie odbiera';
  }

  @override
  String get callAddNow => 'Dodaj do połączenia';

  @override
  String get callAddPerson => 'Dodaj osobę';

  @override
  String callAddRinging(String name) {
    return 'Dzwoni u $name…';
  }

  @override
  String get callAddTitle => 'Dodaj osobę do połączenia';

  @override
  String callAddUnavailable(String name) {
    return '$name: brak połączenia';
  }

  @override
  String callAnd(String first, String second) {
    return '$first i $second';
  }

  @override
  String get callControls => 'Przyciski rozmowy';

  @override
  String callDoorCamera(String name) {
    return 'Kamera: $name';
  }

  @override
  String get callDoorNotOpened => 'Nie udało się otworzyć drzwi. Spróbuj ponownie.';

  @override
  String get callDoorOpen => 'Otwórz drzwi';

  @override
  String get callDoorOpened => 'Drzwi otwarte';

  @override
  String callElsewhereOnDevice(String device) {
    return 'W rozmowie na urządzeniu: $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'Nie udało się przejąć połączenia. Zostaje na $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Przejmij tutaj';

  @override
  String get callElsewhereTaking => 'Przejmowanie połączenia…';

  @override
  String get callEmergencyMayNotBeOut =>
      'Połączenie alarmowe mogło nie wyjść. Jeśli możesz, użyj innego telefonu. Wciąż próbujemy.';

  @override
  String get callEmergencyNotPlaced => 'Połączenie alarmowe nie zostało wykonane. Użyj innego telefonu.';

  @override
  String get callEmergencyOpen => 'Otwórz aplikację Telefon';

  @override
  String get callEmergencyText => 'Numery alarmowe są zawsze wybierane przez aplikację Telefon, nigdy przez NeoPBX.';

  @override
  String get callEmergencyThroughPbx =>
      'To urządzenie nie ma aplikacji do dzwonienia, więc połączenie alarmowe idzie przez NeoPBX.';

  @override
  String get callEmergencyTitle => 'Połączenie alarmowe';

  @override
  String get callEmergencyUsePhone => 'Połączenie alarmowe jeszcze nie wyszło. Jeśli możesz, użyj innego telefonu.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Oczekiwanie na połączenie z siecią, jeszcze $seconds s';
  }

  @override
  String get callEndAnsweredElsewhere => 'Odebrano na innym urządzeniu.';

  @override
  String get callEndBusy => 'Linia była zajęta.';

  @override
  String get callEndDeclined => 'Połączenie zostało odrzucone.';

  @override
  String get callEndFailed => 'Połączenie nie powiodło się.';

  @override
  String get callEndLocal => 'Zakończyłeś połączenie.';

  @override
  String get callEndMicrophone => 'Połączenie wymaga mikrofonu.';

  @override
  String get callEndMoved => 'Przeniesione na inne urządzenie';

  @override
  String get callEndNetwork => 'Połączenie zostało utracone.';

  @override
  String get callEndNoAnswer => 'Nikt nie odebrał.';

  @override
  String get callEndNotFound => 'Ten numer nie istnieje.';

  @override
  String get callEndRemote => 'Druga strona się rozłączyła.';

  @override
  String get callEndTransferred => 'Połączenie zostało przekazane.';

  @override
  String get callEndUnavailable => 'Nie udało się nikogo osiągnąć.';

  @override
  String get callErrorDeviceLimit =>
      'Używasz już tylu urządzeń, ile możesz. Usuń jedno w sekcji Twoje urządzenia w ustawieniach.';

  @override
  String get callErrorNetwork => 'Nie można połączyć się z serwerem.';

  @override
  String get callErrorNoExtension =>
      'Twoje konto nie ma jeszcze numeru wewnętrznego. Poproś administratora o jego przydzielenie.';

  @override
  String get callErrorRegistrationRefused => 'Centrala odrzuciła logowanie.';

  @override
  String get callErrorSignedOut => 'Zostałeś wylogowany. Zaloguj się ponownie, aby odbierać połączenia.';

  @override
  String callFaxIn(String box) {
    return 'Faks przychodzący, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Faks wychodzący, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Strona $page';
  }

  @override
  String get callFaxTaken => 'Faks trafi do twojej skrzynki faksowej.';

  @override
  String get callFindColleague => 'Znajdź współpracownika';

  @override
  String get callHandOver => 'Połącz';

  @override
  String callHandOverTo(String name, String target) {
    return 'Połącz $name z $target';
  }

  @override
  String get callHangUp => 'Rozłącz';

  @override
  String get callHangupDropped =>
      'Rozłączono tutaj, ale rozłączenie nie dotarło do serwera: druga strona może być nadal połączona.';

  @override
  String get callHangupNotSent =>
      'Rozłączono tutaj, ale druga strona może być nadal połączona. Rozłączenie zostanie wysłane, gdy tylko serwer wróci.';

  @override
  String get callHangupSent => 'Rozłączenie dotarło do serwera.';

  @override
  String get callHereNow => 'To połączenie jest teraz tutaj';

  @override
  String get callHoldAnswer => 'Wstrzymaj i odbierz';

  @override
  String callIncomingFrom(String name) {
    return 'Połączenie przychodzące od $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Przychodzące na $line';
  }

  @override
  String get callJoin => 'Połącz';

  @override
  String get callKeyOffOnHold => 'Działa po wznowieniu połączenia';

  @override
  String get callKeyOffReconnecting => 'Zadziała ponownie po przywróceniu połączenia';

  @override
  String get callKeyOffTwoCalls => 'Działa przy jednym połączeniu: najpierw połącz lub zakończ drugie';

  @override
  String get callKeyOffUntilAnswered => 'Działa po odebraniu połączenia';

  @override
  String get callKeyUnconfirmed => 'Sygnał z klawiatury mógł nie dotrzeć do odbiorcy.';

  @override
  String callMicChanged(String name) {
    return 'Mikrofon zmieniony na $name';
  }

  @override
  String get callMicChangedUnnamed => 'Mikrofon zmieniony na domyślny mikrofon komputera';

  @override
  String get callMicMissing => 'Mikrofon jest wyłączony: druga strona cię nie słyszy.';

  @override
  String get callMicOpen => 'Otwórz ustawienia telefonu';

  @override
  String get callMicText =>
      'NeoPBX potrzebuje mikrofonu, aby wykonywać i odbierać połączenia. Włącz Mikrofon dla NeoPBX w ustawieniach telefonu i wróć.';

  @override
  String get callMicTitle => 'Zezwól na mikrofon';

  @override
  String get callMicTurnOn => 'Włącz mikrofon';

  @override
  String get callMove => 'Przenieś to połączenie';

  @override
  String get callMoveBack => 'Przenieś z powrotem na ten telefon';

  @override
  String get callMoveCall => 'Przenieś połączenie';

  @override
  String callMoveDone(String device) {
    return 'Połączenie przeszło na $device.';
  }

  @override
  String get callMoveFailed => 'Nie udało się przenieść połączenia. Zostaje tutaj.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device jest zajęte. Połączenie zostaje tutaj.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device odrzuciło. Połączenie zostaje tutaj.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device nie odebrało. Połączenie zostaje tutaj.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Nikt nie nacisnął 1 na $device. Połączenie zostaje tutaj.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device jest nieosiągalne. Połączenie zostaje tutaj.';
  }

  @override
  String get callMoveMobile => 'Moja komórka';

  @override
  String get callMoveNone => 'Żadne z twoich innych urządzeń nie jest połączone.';

  @override
  String callMoveRinging(String device) {
    return 'Dzwoni na $device…';
  }

  @override
  String get callNoise => 'Tłumienie szumów';

  @override
  String callNowOn(String device) {
    return 'Teraz na $device';
  }

  @override
  String callOnHold(String time) {
    return 'Wstrzymane $time';
  }

  @override
  String get callPermAllow => 'Zezwól';

  @override
  String get callPermBluetoothReason =>
      'NeoPBX potrzebuje dostępu do Bluetooth, aby kierować połączenia na zestaw słuchawkowy.';

  @override
  String get callPermMicReason => 'NeoPBX potrzebuje mikrofonu, aby rozmówca mógł cię słyszeć.';

  @override
  String get callPermNotificationsReason =>
      'NeoPBX potrzebuje powiadomień, aby pokazywać połączenia przychodzące na zablokowanym ekranie.';

  @override
  String get callQualityFair => 'Przeciętne połączenie';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Słabe połączenie';

  @override
  String get callQualityReasonJitter => 'nierówne opóźnienie (jitter)';

  @override
  String get callQualityReasonLatency => 'duże opóźnienie';

  @override
  String get callQualityReasonNoAudio => 'nie dociera dźwięk';

  @override
  String get callQualityReasonPacketLoss => 'duża utrata pakietów';

  @override
  String callReconnecting(String seconds) {
    return 'Ponowne łączenie, $seconds s';
  }

  @override
  String get callReply => 'Odpowiedz wiadomością';

  @override
  String get callReplyBusy => 'Rozmawiam teraz z kimś innym. Zostaw wiadomość.';

  @override
  String get callReplyChat => 'Możesz wysłać mi wiadomość na czacie?';

  @override
  String get callReplyLater => 'Oddzwonię za kilka minut.';

  @override
  String get callReplyOwn => 'Albo napisz własną';

  @override
  String get callReplySend => 'Wyślij i odrzuć';

  @override
  String callReplyTitle(String name) {
    return 'Odpowiedz $name';
  }

  @override
  String get callResume => 'Wznów';

  @override
  String get callRouteCar => 'Audio w aucie';

  @override
  String get callRouteWired => 'Słuchawki przewodowe';

  @override
  String get callSecondCall => 'Drugie połączenie';

  @override
  String get callSendNow => 'Przekaż teraz';

  @override
  String get callSendVoicemail => 'Wyślij na pocztę głosową';

  @override
  String get callStateConnecting => 'Łączenie';

  @override
  String get callStateDialing => 'Dzwonienie';

  @override
  String get callStateRemoteHeld => 'Zawieszone przez drugą stronę';

  @override
  String get callStateRingingOut => 'Dzwoni';

  @override
  String get callSwap => 'Przełącz';

  @override
  String get callSystemInCall => 'W trakcie połączenia';

  @override
  String get callSystemIncoming => 'Połączenie przychodzące';

  @override
  String get callSystemIncomingVideo => 'Przychodzące połączenie wideo';

  @override
  String get callSystemMuted => 'Wyciszone';

  @override
  String get callSystemOnHold => 'Zawieszone';

  @override
  String get callSystemOnHoldMuted => 'Zawieszone, wyciszone';

  @override
  String get callTakeFax => 'Odbierz jako faks';

  @override
  String get callTonesSent => 'Wysłane tony';

  @override
  String get callTransfer => 'Przekaż';

  @override
  String callTransferDone(String name, String target) {
    return '$name rozmawia teraz z $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'Przekazywanie $name do $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Przekaż $name';
  }

  @override
  String get callVideo => 'Wideo';

  @override
  String get callWeak => 'Słabe połączenie';

  @override
  String get callWeakDelay => 'Słabe połączenie: twój głos dociera z opóźnieniem';

  @override
  String get callWeakNote => 'Słabe połączenie: twoja sieć gubi dźwięk';

  @override
  String callWith(String name) {
    return 'Połączenie z $name';
  }

  @override
  String get cancel => 'Anuluj';

  @override
  String get carAddPerson => 'Dodaj osobę';

  @override
  String get carAddTo => 'Dodaj do rozmowy';

  @override
  String get carAnswer => 'Odbierz';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Wolny';

  @override
  String get carAway => 'Nieobecny';

  @override
  String get carCall => 'Zadzwoń';

  @override
  String get carCallBack => 'Oddzwoń';

  @override
  String carCalledLine(String line) {
    return 'Dzwonił(a) na $line';
  }

  @override
  String get carCalling => 'Łączenie';

  @override
  String get carContacts => 'Kontakty';

  @override
  String get carDecline => 'Odrzuć';

  @override
  String get carDelete => 'Usuń';

  @override
  String get carDiscordChannels => 'Kanały Discord';

  @override
  String get carDoNotDisturb => 'Nie przeszkadzać';

  @override
  String get carEmptyRoom => 'Nikogo w pokoju';

  @override
  String get carFavourites => 'Ulubione';

  @override
  String get carHangUp => 'Rozłącz';

  @override
  String carHeldCall(String name) {
    return '$name, zawieszone';
  }

  @override
  String get carHold => 'Zawieś';

  @override
  String get carInUse => 'W użyciu';

  @override
  String get carIncoming => 'Przychodzące';

  @override
  String get carIncomingCall => 'Połączenie przychodzące';

  @override
  String get carLockedText => 'Odblokuj NeoPBX, gdy zaparkujesz.';

  @override
  String get carLockedTitle => 'NeoPBX jest zablokowany';

  @override
  String get carLoggedIn => 'Zalogowany';

  @override
  String get carLoggedOut => 'Wylogowany';

  @override
  String get carMarkHeard => 'Oznacz jako odsłuchaną';

  @override
  String get carMarkNew => 'Oznacz jako nową';

  @override
  String get carMeetingLocked => 'Zablokowane';

  @override
  String get carMeetings => 'Spotkania i pokoje';

  @override
  String get carMicrophoneText => 'NeoPBX nie może używać mikrofonu. Zezwól na to w ustawieniach, gdy zaparkujesz.';

  @override
  String get carMissed => 'Nieodebrane';

  @override
  String get carMore => 'Więcej';

  @override
  String get carMute => 'Wycisz';

  @override
  String get carMuted => 'Wyciszone';

  @override
  String get carNeedsPin => 'Wymaga PIN-u';

  @override
  String get carNewMessage => 'Nowa';

  @override
  String get carNoCalls => 'Brak połączeń';

  @override
  String get carNoColleagues => 'Brak współpracowników';

  @override
  String get carNoContacts => 'Brak kontaktów';

  @override
  String get carNoFavourites => 'Brak ulubionych';

  @override
  String get carNoMeetings => 'Brak spotkań dzisiaj';

  @override
  String get carNoNumber => 'Brak numeru';

  @override
  String get carNoPhoneOnline => 'Brak telefonu online';

  @override
  String get carNoQueues => 'Nie należysz do żadnej kolejki';

  @override
  String get carNoVoicemail => 'Brak wiadomości głosowych';

  @override
  String get carNotByPhone => 'Nie przez telefon';

  @override
  String get carOffline => 'Offline';

  @override
  String get carOfflineText => 'Brak sieci. NeoPBX połączy się ponownie sam.';

  @override
  String get carOnCall => 'Rozmawia';

  @override
  String get carOnHold => 'Zawieszone';

  @override
  String get carOtherCalls => 'Inne połączenia';

  @override
  String get carOutgoing => 'Wychodzące';

  @override
  String carPeopleInRoom(String count) {
    return '$count w pokoju';
  }

  @override
  String get carPhoneSystem => 'Centrala';

  @override
  String get carPlay => 'Odtwórz';

  @override
  String get carQueues => 'Kolejki';

  @override
  String get carRecent => 'Ostatnie';

  @override
  String get carReconnecting => 'Ponowne łączenie';

  @override
  String get carResume => 'Wznów';

  @override
  String get carRinging => 'Dzwoni';

  @override
  String get carRooms => 'Pokoje konferencyjne';

  @override
  String get carRunningNow => 'Trwa teraz';

  @override
  String get carSignedOutText => 'Zaloguj się do NeoPBX, gdy zaparkujesz.';

  @override
  String get carSignedOutTitle => 'Nie zalogowano';

  @override
  String carStartsAt(String time) {
    return 'Zaczyna się o $time';
  }

  @override
  String get carStatus => 'Status';

  @override
  String get carStop => 'Zatrzymaj';

  @override
  String get carSwap => 'Przełącz';

  @override
  String get carTalking => 'W rozmowie';

  @override
  String get carTeam => 'Zespół';

  @override
  String get carToday => 'Dzisiaj';

  @override
  String get carTransfer => 'Przekaż';

  @override
  String get carTransferTo => 'Przekaż do';

  @override
  String get carUnmute => 'Wyłącz wyciszenie';

  @override
  String get carUnreachableText => 'Centrala nie odpowiada. NeoPBX spróbuje ponownie sam.';

  @override
  String get carVoicemail => 'Poczta głosowa';

  @override
  String carWaiting(String count) {
    return '$count czeka';
  }

  @override
  String get carYourRoom => 'Twój pokój';

  @override
  String get chatActionFailed => 'To nie zadziałało. Spróbuj ponownie.';

  @override
  String get chatAddMember => 'Dodaj';

  @override
  String get chatAddPeople => 'Dodaj osoby';

  @override
  String get chatAttach => 'Dołącz pliki';

  @override
  String get chatAttachedFiles => 'Załączone pliki';

  @override
  String get chatBackToList => 'Powrót do rozmów';

  @override
  String get chatCameraOff =>
      'Aparat jest wyłączony dla NeoPBX. Włącz Aparat dla NeoPBX w ustawieniach telefonu i spróbuj ponownie.';

  @override
  String get chatCameraUnavailable => 'Na tym urządzeniu nie ma dostępnego aparatu.';

  @override
  String get chatCancelEdit => 'Zakończ edycję';

  @override
  String get chatCancelReply => 'Anuluj odpowiedź';

  @override
  String get chatChooseFile => 'Wybierz plik';

  @override
  String get chatChooseMembers => 'Wybierz członków';

  @override
  String get chatChoosePerson => 'Wybierz osobę';

  @override
  String get chatChoosePhoto => 'Wybierz zdjęcie';

  @override
  String get chatClose => 'Oznacz jako załatwioną';

  @override
  String get chatCloseText => 'Zniknie z list otwartych rozmów. Nowa wiadomość od tej osoby rozpocznie nową rozmowę.';

  @override
  String chatCloseTitle(String title) {
    return 'Oznaczyć $title jako załatwioną?';
  }

  @override
  String get chatClosedDone => 'Rozmowa została oznaczona jako załatwiona.';

  @override
  String get chatClosedNotice => 'Ta rozmowa została załatwiona. Otwórz ją ponownie, aby odpowiedzieć.';

  @override
  String get chatContactOptedOut => 'Nie chce otrzymywać wiadomości (STOP)';

  @override
  String get chatConversationActions => 'Akcje rozmowy';

  @override
  String get chatConversations => 'Rozmowy';

  @override
  String get chatCopied => 'Skopiowano do schowka';

  @override
  String get chatCopy => 'Kopiuj';

  @override
  String get chatDayToday => 'Dzisiaj';

  @override
  String get chatDayYesterday => 'Wczoraj';

  @override
  String get chatDecline => 'Odrzuć';

  @override
  String get chatDelete => 'Usuń';

  @override
  String get chatDeleteMessage => 'Usuń wiadomość';

  @override
  String get chatDeleteMessageText =>
      'Wszyscy w rozmowie zobaczą, że wiadomość została usunięta. Jej treść i pliki znikną.';

  @override
  String get chatDeleteMessageTitle => 'Usunąć tę wiadomość?';

  @override
  String get chatDeleteText => 'Wszystkie wiadomości i pliki tej rozmowy zostaną usunięte dla wszystkich.';

  @override
  String chatDeleteTitle(String title) {
    return 'Usunąć $title?';
  }

  @override
  String get chatDeliveryDelivered => 'Dostarczono';

  @override
  String get chatDeliveryFailed => 'Nie dostarczono';

  @override
  String get chatDeliveryQueued => 'Czeka na wysłanie';

  @override
  String get chatDeliverySent => 'Wysłano';

  @override
  String get chatDepartment => 'Dział';

  @override
  String get chatDepartmentConversation => 'Wszyscy w dziale';

  @override
  String chatDraftPrefix(String text) {
    return 'Szkic: $text';
  }

  @override
  String get chatEdit => 'Edytuj';

  @override
  String get chatEdited => 'zmieniono';

  @override
  String get chatEditing => 'Edytowanie wiadomości';

  @override
  String get chatEmptyText => 'Tu pojawiają się czaty ze współpracownikami i wiadomości z zewnątrz.';

  @override
  String get chatEmptyTitle => 'Jeszcze brak rozmów';

  @override
  String get chatExtension => 'Numer wewnętrzny';

  @override
  String get chatFileOpenFailed => 'Nie udało się otworzyć pliku.';

  @override
  String chatFileTooLarge(String max) {
    return 'Plik jest większy niż $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Ten typ pliku nie jest dozwolony.';

  @override
  String chatFilesCount(String count) {
    return 'Pliki: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Maksymalnie $max plików na wiadomość.';
  }

  @override
  String get chatForbidden => 'Nie masz do tego uprawnień.';

  @override
  String get chatGroupTitle => 'Nazwa grupy';

  @override
  String get chatLeave => 'Opuść';

  @override
  String get chatLeaveText => 'Nie będziesz już widzieć tej grupy ani jej wiadomości.';

  @override
  String chatLeaveTitle(String title) {
    return 'Opuścić $title?';
  }

  @override
  String get chatLinkOpenFailed => 'Nie udało się otworzyć linku.';

  @override
  String get chatLoadFailed => 'Nie udało się wczytać czatu.';

  @override
  String get chatLoadOlder => 'Wczytaj starsze wiadomości';

  @override
  String get chatLoadingConversations => 'Wczytywanie rozmów.';

  @override
  String get chatLoadingMembers => 'Wczytywanie członków.';

  @override
  String get chatLoadingMessages => 'Wczytywanie wiadomości.';

  @override
  String get chatLoadingPeople => 'Wczytywanie osób.';

  @override
  String chatLost(String title) {
    return 'Nie masz już dostępu do rozmowy $title.';
  }

  @override
  String get chatMakeAdmin => 'Mianuj administratorem';

  @override
  String get chatMakeMember => 'Ustaw jako członka';

  @override
  String get chatMakeOwner => 'Przekaż grupę';

  @override
  String chatMemberActions(String name) {
    return 'Akcje dla $name';
  }

  @override
  String get chatMembers => 'Członkowie';

  @override
  String chatMembersCount(String count) {
    return 'Członkowie: $count';
  }

  @override
  String get chatMembersFailed => 'Nie udało się wczytać członków.';

  @override
  String chatMembersTitle(String title) {
    return 'Członkowie grupy $title';
  }

  @override
  String get chatMessageActions => 'Akcje wiadomości';

  @override
  String get chatMessageDeleted => 'Ta wiadomość została usunięta.';

  @override
  String chatMessageTo(String title) {
    return 'Wiadomość do $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Wiadomości z $title';
  }

  @override
  String get chatMessagesMatching => 'Wiadomości';

  @override
  String get chatMute => 'Wycisz';

  @override
  String get chatMuted => 'Wyciszona. Otrzymasz powiadomienie tylko wtedy, gdy wiadomość Cię wspomni.';

  @override
  String get chatNew => 'Nowa rozmowa';

  @override
  String get chatNewDirect => 'Jedna osoba';

  @override
  String get chatNewGroup => 'Grupa';

  @override
  String get chatNewKind => 'Rozmowa z';

  @override
  String get chatNewMessage => 'Nowa wiadomość';

  @override
  String chatNewMessageFrom(String name) {
    return 'Nowa wiadomość od $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Nowa rozmowa';

  @override
  String get chatNoConversation => 'Brak otwartej rozmowy';

  @override
  String get chatNoConversationsFiltered => 'Żadna rozmowa nie pasuje.';

  @override
  String get chatNoMembers => 'Brak członków.';

  @override
  String get chatNoMessages => 'Brak wiadomości. Napisz pierwszą.';

  @override
  String get chatNoPeople => 'Nie ma jeszcze nikogo, z kim możesz rozmawiać.';

  @override
  String get chatNoPeopleFound => 'Nikt nie pasuje.';

  @override
  String get chatNoPermission => 'Nie masz uprawnień do tej czynności. Poproś administratora.';

  @override
  String get chatNoSmsNumbers => 'Żaden z Twoich numerów nie odbiera jeszcze SMS-ów.';

  @override
  String get chatNotificationChannel => 'Wiadomości czatu';

  @override
  String get chatNotificationMarkRead => 'Oznacz jako przeczytany';

  @override
  String get chatNotificationReply => 'Odpowiedz';

  @override
  String get chatNotificationReplyHint => 'Napisz odpowiedź';

  @override
  String get chatNumbersFailed => 'Nie udało się wczytać numerów SMS.';

  @override
  String chatOfferedTo(String name) {
    return 'oferowany: $name';
  }

  @override
  String get chatOfferedToYou => 'oferowany tobie';

  @override
  String get chatOffline => 'Niedostępny';

  @override
  String get chatOfflineQueued => 'Oczekiwanie na połączenie';

  @override
  String get chatOnline => 'Dostępny';

  @override
  String get chatOpen => 'Otwórz';

  @override
  String get chatOpenFile => 'Otwórz plik';

  @override
  String get chatPeopleFailed => 'Nie udało się wczytać listy osób.';

  @override
  String chatPersonInfo(String name) {
    return 'Szczegóły dla $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Nie udało się usunąć danych o lokalizacji z tego zdjęcia. Zapisz je jako JPEG lub PNG albo użyj opcji $chooseFile.';
  }

  @override
  String get chatPick => 'Wybierz rozmowę z listy.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Szybkie odpowiedzi';

  @override
  String get chatReadOnlyNotice => 'Przejmij rozmowę, aby odpowiedzieć.';

  @override
  String chatRemoveFile(String name) {
    return 'Usuń $name';
  }

  @override
  String get chatRemoveMember => 'Usuń';

  @override
  String get chatRemoveMemberText => 'Ta osoba nie będzie już widzieć grupy ani jej wiadomości.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'Usunąć $name?';
  }

  @override
  String get chatRename => 'Zmień nazwę';

  @override
  String get chatRenameTitle => 'Zmień nazwę grupy';

  @override
  String get chatReopen => 'Otwórz ponownie';

  @override
  String get chatReply => 'Odpowiedz';

  @override
  String chatReplyingTo(String name) {
    return 'Odpowiedź do $name';
  }

  @override
  String get chatRetry => 'Spróbuj ponownie';

  @override
  String get chatRoleAdmin => 'Administrator';

  @override
  String get chatRoleMember => 'Członek';

  @override
  String get chatRoleOwner => 'Właściciel';

  @override
  String get chatSaveEdit => 'Zapisz';

  @override
  String get chatSaveFile => 'Zapisz plik';

  @override
  String get chatSearchConversations => 'Szukaj rozmów';

  @override
  String get chatSearchPeople => 'Szukaj osób';

  @override
  String get chatSeen => 'Wyświetlono';

  @override
  String get chatSend => 'Wyślij';

  @override
  String get chatSendFailed => 'Nie udało się wysłać wiadomości.';

  @override
  String get chatSending => 'Wysyłanie';

  @override
  String get chatShowAll => 'Wszystkie';

  @override
  String get chatShowClosed => 'Zamknięte';

  @override
  String get chatShowExternal => 'Klienci';

  @override
  String get chatShowLabel => 'Pokaż';

  @override
  String get chatShowMine => 'Moje';

  @override
  String get chatShowTeam => 'Zespół';

  @override
  String get chatShowWaiting => 'Oczekujące';

  @override
  String get chatSignedOut => 'Zaloguj się ponownie, aby czytać i wysyłać wiadomości.';

  @override
  String get chatSmsFirstMessage => 'Pierwsza wiadomość';

  @override
  String get chatSmsFrom => 'Wyślij z';

  @override
  String get chatSmsTo => 'Na numer';

  @override
  String get chatSmsToHint => 'Tak jak go wybierasz, np. 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS na $number';
  }

  @override
  String get chatSomeone => 'Ktoś';

  @override
  String get chatStart => 'Rozpocznij';

  @override
  String get chatStartFailed => 'Nie udało się rozpocząć rozmowy.';

  @override
  String get chatStateActive => 'Przejęta';

  @override
  String get chatStateClosed => 'Zamknięta';

  @override
  String get chatStateWaiting => 'Oczekuje';

  @override
  String chatSystemClosed(String name) {
    return '$name oznaczył rozmowę jako załatwioną.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Zamknięto po $days dniach bez wiadomości.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name znów chce otrzymywać wiadomości.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name poprosił o niewysyłanie kolejnych wiadomości.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name utworzył grupę $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name zmienił nazwę grupy na $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name dodał $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name opuścił grupę.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name usunął $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name mianował $member administratorem.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name ustawił $member jako członka.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name przekazał grupę $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name ponownie otworzył rozmowę.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name przejął rozmowę.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name odesłał rozmowę z powrotem do $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name przekazał rozmowę do $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'Konsultant zakończył czat odwiedzającego.';

  @override
  String get chatSystemVisitorLeft => 'Odwiedzający opuścił czat.';

  @override
  String get chatSystemVisitorMissed =>
      'Nikt nie odpowiedział na czas. Odwiedzającego poproszono o zostawienie wiadomości.';

  @override
  String get chatSystemVisitorOfflineMessage => 'Odwiedzający zostawił wiadomość, gdy nikt nie był dostępny.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Przejmij';

  @override
  String get chatTakePhoto => 'Zrób zdjęcie';

  @override
  String chatTakenBy(String name) {
    return 'u $name';
  }

  @override
  String get chatTeamArchived => 'Archiwizowane w miejscu kopii zapasowych';

  @override
  String chatTooLong(String max) {
    return 'Wiadomość ma więcej niż $max znaków.';
  }

  @override
  String get chatTranscriptHint => 'Zostaw puste, aby nie wysyłać e-maila.';

  @override
  String get chatTranscriptTo => 'Wyślij zapis rozmowy e-mailem na';

  @override
  String get chatTransfer => 'Przekaż';

  @override
  String chatTransferBack(String name) {
    return 'Z powrotem do $name, gdzie przejmie ją pierwsza osoba, która odpowie';
  }

  @override
  String get chatTransferFailed => 'Nie udało się przekazać rozmowy.';

  @override
  String chatTransferTitle(String title) {
    return 'Przekaż $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'Piszą: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name pisze.';
  }

  @override
  String get chatUnmute => 'Wyłącz wyciszenie';

  @override
  String get chatUploadFailed => 'Nie udało się przesłać pliku.';

  @override
  String chatUploading(String percent) {
    return 'Przesyłanie, $percent%';
  }

  @override
  String get chatWriteMessage => 'Napisz wiadomość';

  @override
  String get chatYou => 'Ty';

  @override
  String chatYouNamed(String name) {
    return '$name (Ty)';
  }

  @override
  String get close => 'Zamknij';

  @override
  String get commonBack => 'Wstecz';

  @override
  String get commonContinue => 'Dalej';

  @override
  String get commonCopied => 'Skopiowano do schowka';

  @override
  String get commonDone => 'Gotowe';

  @override
  String get commonLoading => 'Ładowanie...';

  @override
  String get commonNobodyMatches => 'Nikt nie pasuje.';

  @override
  String get commonNone => 'Brak';

  @override
  String get commonOff => 'Wyłączone';

  @override
  String get commonOn => 'Włączone';

  @override
  String get commonReadOnlyPage => 'Możesz wyświetlić tę stronę, ale nie możesz jej zmienić.';

  @override
  String get commonRefresh => 'Odśwież';

  @override
  String get commonRetry => 'Spróbuj ponownie';

  @override
  String get commonToday => 'Dziś';

  @override
  String get commonYesterday => 'Wczoraj';

  @override
  String get contactKindFax => 'Faks';

  @override
  String get contactKindHome => 'Dom';

  @override
  String get contactKindMobile => 'Komórka';

  @override
  String get contactKindOther => 'Inny';

  @override
  String get contactKindWork => 'Praca';

  @override
  String get contactsCompany => 'Firma';

  @override
  String get contactsEmail => 'E-mail';

  @override
  String get contactsEmptyText => 'Tutaj pojawią się kontakty z książki telefonicznej systemu telefonicznego.';

  @override
  String get contactsEmptyTitle => 'Brak kontaktów';

  @override
  String get contactsLoadFailed => 'Nie udało się wczytać książki telefonicznej.';

  @override
  String contactsMoreThanShown(String count) {
    return 'Widoczne są pierwsze pozycje (liczba: $count). Wyszukaj, aby znaleźć pozostałe.';
  }

  @override
  String get contactsNoMatch => 'Nic nie pasuje do wyszukiwania.';

  @override
  String get contactsNotFound => 'Nie znaleziono kontaktu';

  @override
  String get contactsOnPhone => 'Na tym telefonie';

  @override
  String get contactsPermissionAllow => 'Zezwól na kontakty';

  @override
  String get contactsPermissionDeniedText =>
      'Dostęp do kontaktów jest wyłączony w ustawieniach telefonu. Kontakty pozostają na tym urządzeniu i nigdy nie są przesyłane.';

  @override
  String get contactsPermissionText =>
      'NeoPBX odczytuje kontakty telefonu tylko na tym urządzeniu i nigdy ich nie przesyła.';

  @override
  String get contactsPermissionTitle => 'Kontakty na tym telefonie';

  @override
  String get contactsPersonal => 'Osobiste';

  @override
  String get contactsPhoneEmptyText => 'Tutaj pojawią się kontakty z numerem telefonu z książki adresowej telefonu.';

  @override
  String get contactsPhoneEmptyTitle => 'Brak kontaktów na tym telefonie';

  @override
  String get contactsPhonebook => 'Książka telefoniczna';

  @override
  String get contactsSearch => 'Szukaj kontaktów';

  @override
  String get contactsSourceCompany => 'Książka firmowa';

  @override
  String get contactsSourcePersonal => 'Książka osobista';

  @override
  String get dayFriday => 'Piątek';

  @override
  String get dayMonday => 'Poniedziałek';

  @override
  String get daySaturday => 'Sobota';

  @override
  String get daySunday => 'Niedziela';

  @override
  String get dayThursday => 'Czwartek';

  @override
  String get dayTuesday => 'Wtorek';

  @override
  String get dayWednesday => 'Środa';

  @override
  String get decline => 'Odrzuć';

  @override
  String get deleteLabel => 'Usuń';

  @override
  String get desktopAppLockHint =>
      'Blokuje otwieranie aplikacji za pomocą Windows Hello, Touch ID lub hasła komputera. Połączenia przychodzące i powiadomienia nadal się pojawiają.';

  @override
  String get desktopAppLockUnavailable => 'Najpierw skonfiguruj Windows Hello lub Touch ID na tym komputerze.';

  @override
  String get desktopCallPageAnswered => 'Gdy odbiorę';

  @override
  String desktopCallPageHint(String number) {
    return 'Adres strony z $number w miejscu numeru dzwoniącego, na przykład wyszukiwanie w systemie klientów. Zostaw puste, aby nic nie otwierać.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Wpisz adres strony zaczynający się od https:// i zawierający $number jeden raz.';
  }

  @override
  String get desktopCallPageRinging => 'Gdy dzwoni';

  @override
  String get desktopCallPageTitle => 'Strona dla połączeń przychodzących';

  @override
  String get desktopClearSearch => 'Wyczyść wyszukiwanie';

  @override
  String get desktopCloseToTray => 'Działaj po zamknięciu okna';

  @override
  String get desktopDock => 'Przypnij';

  @override
  String get desktopDockMainScreen => 'Ekran główny';

  @override
  String desktopDockScreen(String number) {
    return 'Ekran $number';
  }

  @override
  String get desktopDockToEdge => 'Przypnij do krawędzi ekranu';

  @override
  String get desktopDockWhere => 'Gdzie przypiąć NeoPBX?';

  @override
  String get desktopDockWhereText =>
      'Po obu stronach tego ekranu zaczynają się inne monitory. Wybierz ekran i krawędź.';

  @override
  String get desktopEnrolAccountNote =>
      'Zanim przejdziesz dalej, upewnij się, że ufasz tej centrali telefonicznej. Ten komputer zostanie zalogowany na konto, które utworzyło kod.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Na tym komputerze w tej centrali jest już zalogowane konto $account. Kontynuowanie zastąpi to logowanie.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Wydruki czekają w kolejce drukowania, dopóki nie otworzysz NeoPBX.';

  @override
  String get desktopFaxBackgroundSwitch => 'Otwieraj NeoPBX, gdy coś jest drukowane';

  @override
  String get desktopFaxNotSaved => 'Nie udało się zapisać ustawień drukarki. Skonfiguruj drukarkę ponownie.';

  @override
  String get desktopFaxPopupAdd => 'Dodaj strony';

  @override
  String get desktopFaxPopupAnother => 'Nadszedł kolejny wydruk';

  @override
  String get desktopFaxPopupCancelled => 'Drukowanie zostało anulowane.';

  @override
  String get desktopFaxPopupMore => 'Więcej opcji';

  @override
  String get desktopFaxPopupNotAllowed => 'To konto nie może wysyłać faksów. Nic nie zostało wysłane.';

  @override
  String get desktopFaxPopupPrintout => 'Wydruk';

  @override
  String get desktopFaxPopupReceiving => 'Odbieranie wydruku';

  @override
  String get desktopFaxPopupWaitingServer => 'Oczekiwanie na system telefoniczny.';

  @override
  String get desktopFaxPreviewReadyOff => 'Wydruki pojawiają się około sekundy później.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Utrzymuj podgląd faksu w gotowości';

  @override
  String get desktopFaxPrintoutsLostOne => '1 wydruk przepadł po zamknięciu NeoPBX. Wydrukuj go ponownie.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return 'Wydruki utracone po zamknięciu NeoPBX: $count. Wydrukuj je ponownie.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 wydruk czeka';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return 'Czekające wydruki: $count';
  }

  @override
  String get desktopFaxQuitBack => 'Wróć';

  @override
  String get desktopFaxQuitDiscard => 'Zakończ i odrzuć';

  @override
  String get desktopFaxQuitUnknown =>
      'Mogą czekać wydruki. Wróć, by sprawdzić drukarkę, albo zamknij aplikację i odrzuć wydruki.';

  @override
  String get desktopFaxQuitWaitingOne => '1 wydruk czeka i zostanie odrzucony.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return 'Czekające wydruki ($count) zostaną odrzucone.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'Usunięto wydruk z innego konta. NeoPBX Fax przyjmuje tylko wydruki z Twojego konta.';

  @override
  String get desktopFaxRefusedFull =>
      'Wydruk nie został przyjęty: czeka zbyt wiele stron. Najpierw je wyślij lub anuluj.';

  @override
  String get desktopFaxRemove => 'Usuń drukarkę';

  @override
  String get desktopFaxSettingsTitle => 'Drukarka faksu';

  @override
  String get desktopFaxSetup => 'Skonfiguruj drukarkę';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Aby drukować w tle, uruchom ponownie NeoPBX bez uprawnień administratora.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name jest gotowa.';
  }

  @override
  String get desktopFaxStateBusy => 'Konfigurowanie drukarki';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'Drukarka faksu jest używana na komputerze $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name działa jak wcześniej. Administrator skonfiguruje ją jeszcze raz, aby dokończyć aktualizację.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'Inna drukarka na tym komputerze ma już nazwę drukarki faksu. Administrator zmienia jej nazwę lub ją usuwa, a potem konfiguruje drukarkę faksu.';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'Twoje konto nie może dodawać drukarek. Administrator może raz na to zezwolić.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Ten komputer nie ma systemu drukowania. Zainstaluj CUPS, aby używać drukarki faksu.';

  @override
  String get desktopFaxStatePolicyOff => 'Administrator wyłączył drukarkę faksu.';

  @override
  String get desktopFaxStatePortTaken =>
      'Inny program używa portu drukarki faksu. Skonfiguruj drukarkę, aby przenieść ją na wolny port.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'Drukarka faksowa nie może użyć folderu, w którym NeoPBX przechowuje dane. Skontaktuj się z administratorem.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name jest gotowa. Wydruki czekają w kolejce drukowania, gdy NeoPBX jest zamknięty.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'Administrator musi ponownie skonfigurować drukarkę faksu.';

  @override
  String get desktopFaxStateSignedOut =>
      'Drukarka pojawi się, gdy zalogujesz się w systemie telefonicznym, z którego możesz wysyłać faksy.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Twoje konto nie ma uprawnień do usunięcia drukarki $name. Poproś administratora o usunięcie jej w ustawieniach drukarek tego komputera.';
  }

  @override
  String get desktopFaxStorage => 'Drukarka faksowa nie ma dostępu do pęku kluczy. Odblokuj go i spróbuj ponownie.';

  @override
  String get desktopFaxUnavailable =>
      'Drukarka faksowa jest niedostępna. Sprawdź drukarki na tym komputerze i spróbuj ponownie.';

  @override
  String get desktopFaxUnreadable => 'Nie udało się odczytać wydruku. Wydrukuj go ponownie.';

  @override
  String get desktopIncomingTitle => 'Połączenie przychodzące';

  @override
  String get desktopKeepInTray => 'Działaj dalej w zasobniku po zamknięciu okna';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => 'Spacja';

  @override
  String get desktopLinkEmergency => 'To numer alarmowy. Sprawdź go przed połączeniem.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Z linku $scheme';
  }

  @override
  String get desktopLinkNoSystem => 'Najpierw dodaj system telefoniczny, a potem otwórz link ponownie.';

  @override
  String get desktopLinkPrefill => 'Wpisz na klawiaturze';

  @override
  String get desktopLinkTitle => 'Zadzwoń z linku telefonicznego';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX nie zapisuje dziennika, ponieważ nie może ustawić tego folderu jako prywatnego. Usuń folder i uruchom NeoPBX ponownie.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX nie zapisuje dziennika, ponieważ nie może zapisywać w tym folderze. Sprawdź wolne miejsce na dysku i uruchom NeoPBX ponownie.';

  @override
  String get desktopMicText =>
      'NeoPBX potrzebuje mikrofonu, aby dzwonić i odbierać połączenia. Zezwól NeoPBX na mikrofon w ustawieniach komputera, a potem wróć.';

  @override
  String get desktopMoveBack => 'Przenieś z powrotem na ten komputer';

  @override
  String get desktopNameOnComputer => 'Nazwa na tym komputerze';

  @override
  String get desktopNotifyPermissionOff => 'Powiadomienia są wyłączone w ustawieniach komputera.';

  @override
  String get desktopOfflineTitle => 'Serwer jest nieosiągalny';

  @override
  String get desktopOpenLinks => 'Otwieraj linki telefoniczne (tel:, callto: i sip:) w NeoPBX';

  @override
  String get desktopOpenLogFolder => 'Otwórz folder dziennika';

  @override
  String get desktopOpenSystemSettings => 'Otwórz ustawienia systemu';

  @override
  String get desktopPaperFailed => 'Nie można odczytać drukarek tego komputera.';

  @override
  String desktopPaperRefused(String printers) {
    return 'Administrator usunął: $printers. Wyłącz i włącz tę opcję, aby znów je udostępnić.';
  }

  @override
  String get desktopPaperSwitch => 'Drukuj odebrane faksy na drukarkach tego komputera';

  @override
  String get desktopPasskeyNone => 'Na tym komputerze nie znaleziono klucza dostępu do tej centrali telefonicznej.';

  @override
  String get desktopPhoneLinks => 'Otwieraj linki telefoniczne w NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'Nie można odczytać zasad na tym komputerze: $reason. Drukarka faksowa i uruchamianie przy logowaniu pozostają wyłączone, dopóki nie będzie to możliwe.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'Nie można odczytać zasad na tym komputerze: $reason. Nadal obowiązuje to, co ustawiły ostatnio.';
  }

  @override
  String get desktopPolicyNote => 'Administrator ustawił część tych ustawień dla tego komputera.';

  @override
  String get desktopPolicyReasonJson => 'plik nie jest poprawnym JSON-em';

  @override
  String get desktopPolicyReasonLink => 'plik jest dowiązaniem';

  @override
  String get desktopPolicyReasonOther => 'nie udało się go sprawdzić';

  @override
  String get desktopPolicyReasonOwner => 'jego właściciel nie jest administratorem';

  @override
  String get desktopPolicyReasonSize => 'plik jest za duży';

  @override
  String get desktopPolicyReasonUnchecked => 'nie udało się sprawdzić pliku na tym komputerze';

  @override
  String get desktopPolicyReasonWritable => 'inne konta mogą zmienić plik lub jego folder';

  @override
  String desktopPolicyRefused(String reason) {
    return 'Znaleziono plik zasad, ale nie jest używany: $reason.';
  }

  @override
  String get desktopPolicySet => 'Ustawione przez administratora';

  @override
  String desktopPopupOn(String line) {
    return 'Na $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'Rozłączenie jeszcze nie dotarło do serwera, więc druga strona może być nadal połączona. Jeśli NeoPBX będzie dalej działać, wyśle rozłączenie, gdy tylko serwer wróci.';

  @override
  String get desktopRecoveryText =>
      'Każdy kod zaloguje cię jeden raz, jeśli nie będziesz już mieć dostępu do tego komputera. Przechowuj je w bezpiecznym miejscu. Widzisz je tylko teraz.';

  @override
  String get desktopRemoveFromComputer => 'Usuń z tego komputera';

  @override
  String get desktopRingDevice => 'Dzwoń na';

  @override
  String get desktopRingDeviceGone => 'Nie podłączono: dzwoni na wyjściu komputera';

  @override
  String get desktopRingNeedsMicrophone =>
      'Aby dzwonić na zestawie słuchawkowym, NeoPBX potrzebuje uprawnienia do mikrofonu.';

  @override
  String get desktopRingToneSystem => 'Domyślny';

  @override
  String get desktopSameAsComputer => 'Jak w komputerze';

  @override
  String get desktopSearchAccount => 'konto serwer adres';

  @override
  String get desktopSearchBrowser => 'URL CRM strona przeglądarka rozmówca';

  @override
  String get desktopSearchChat => 'czat podgląd prywatność powiadomienia';

  @override
  String get desktopSearchClipboard => 'schowek wklej numer';

  @override
  String get desktopSearchDock => 'ekran monitor dokowanie pozycja';

  @override
  String get desktopSearchLogout => 'wyloguj wylogowanie rozłącz';

  @override
  String get desktopSearchPrinter => 'drukarka drukuj faks kolejka';

  @override
  String get desktopSearchShortcut => 'skrót klawiszowy kombinacja klawiszy';

  @override
  String get desktopSearchSound => 'dzwonek dźwięk głośnik słuchawki wyjście urządzenie audio';

  @override
  String get desktopSearchStartup => 'autostart uruchamianie start logowanie';

  @override
  String get desktopSearchStatus => 'obecność dostępność nie przeszkadzać';

  @override
  String get desktopSearchSupport => 'wsparcie pomoc problemy dzienniki';

  @override
  String get desktopSearchTheme => 'motyw wygląd kolor tryb nocny';

  @override
  String get desktopSearchTray => 'zasobnik tło zamknij okno';

  @override
  String get desktopSessionsEndThisComputer =>
      'To wyloguje ten komputer z tej centrali telefonicznej. Możesz zalogować się ponownie później.';

  @override
  String get desktopSessionsThisComputer => 'Ten komputer';

  @override
  String get desktopSettingsKeyboard => 'Skróty klawiszowe';

  @override
  String get desktopSettingsNoMatch => 'Żadne ustawienie nie pasuje do wyszukiwania.';

  @override
  String get desktopSettingsSearch => 'Szukaj ustawień';

  @override
  String get desktopSettingsSound => 'Dźwięk';

  @override
  String get desktopSetupPasskey => 'Użyj klucza dostępu na tym komputerze';

  @override
  String get desktopShortcutCallSelection => 'Zadzwoń pod zaznaczony numer';

  @override
  String get desktopShortcutCopy => 'Skopiuj numer w dowolnym programie i naciśnij skrót.';

  @override
  String get desktopShortcutInvalid =>
      'Ten skrót nie działa. Użyj klawisza modyfikującego, takiego jak Ctrl, Alt lub Shift, z jednym klawiszem, na przykład Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Brak';

  @override
  String get desktopShortcutPress => 'Naciśnij klawisze lub Backspace, aby usunąć';

  @override
  String get desktopShortcutSelect => 'Zaznacz numer w dowolnym programie i naciśnij skrót.';

  @override
  String get desktopShortcutTaken => 'Inny program używa tego skrótu. Wybierz inny.';

  @override
  String get desktopShortcutWayland => 'Ten pulpit nie daje aplikacjom skrótów, gdy na wierzchu jest inny program.';

  @override
  String get desktopShortcutsTitle => 'Klawiatura';

  @override
  String get desktopSignOutComputer => 'Wyloguj się na tym komputerze';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Nie będziesz odbierać połączeń z $name na tym komputerze, dopóki nie zalogujesz się ponownie.';
  }

  @override
  String get desktopSignOutSystem => 'Wyloguj się z tej centrali';

  @override
  String get desktopStartAtSignIn => 'Uruchamiaj NeoPBX po zalogowaniu na tym komputerze';

  @override
  String get desktopStartTitle => 'Uruchamianie i linki telefoniczne';

  @override
  String get desktopStartup => 'Uruchamiaj po zalogowaniu';

  @override
  String get desktopStripAskBeforeCall => 'Pytaj przed połączeniem z paska';

  @override
  String desktopStripCallPerson(String name) {
    return 'Zadzwonić do: $name?';
  }

  @override
  String get desktopStripEdge => 'Krawędź ekranu';

  @override
  String get desktopStripEdgeLeft => 'Lewa';

  @override
  String get desktopStripEdgeRight => 'Prawa';

  @override
  String get desktopStripFold => 'Zwiń';

  @override
  String get desktopStripMacCovers =>
      'macOS nie zostawia aplikacjom wolnej krawędzi ekranu, więc inne okna mogą znaleźć się pod NeoPBX.';

  @override
  String get desktopStripNoDock =>
      'Ten pulpit nie pozwala aplikacjom zajmować miejsca przy krawędzi ekranu, więc NeoPBX otwiera się jako zwykłe okno.';

  @override
  String get desktopStripOpen => 'Otwórz';

  @override
  String get desktopStripSearch => 'Nazwa lub numer';

  @override
  String desktopTrayCall(String name) {
    return 'Zadzwoń: $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Dzwoń z $system';
  }

  @override
  String get desktopTrayInCall => 'W rozmowie';

  @override
  String get desktopTrayKeepRunning => 'Działaj dalej';

  @override
  String get desktopTrayQuit => 'Zakończ';

  @override
  String get desktopTrayReady => 'Gotowy do dzwonienia';

  @override
  String get desktopTrayRinging => 'Dzwoni połączenie';

  @override
  String get desktopTraySettings => 'Ustawienia…';

  @override
  String get desktopTrayShow => 'Pokaż NeoPBX';

  @override
  String get desktopUpdateBadSignature =>
      'Aktualizacja nie przeszła sprawdzenia: jej podpis nie pochodzi od NeoPBX. Nic nie zostało zainstalowane.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'Wersja $version jest dostępna. Na tym komputerze instaluje ją administrator.';
  }

  @override
  String get desktopUpdateByItself => 'Instaluj aktualizacje, gdy NeoPBX nie jest używany';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX nie mógł sprawdzić aktualizacji. Spróbuje ponownie później.';

  @override
  String desktopUpdateFailed(String version) {
    return 'Nie udało się zainstalować wersji $version. NeoPBX działa dalej jak dotąd.';
  }

  @override
  String get desktopUpdateFailedShort => 'Aktualizacja nieudana';

  @override
  String desktopUpdateInstall(String version) {
    return 'Zainstaluj wersję $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'Wcześniejsza instalacja oprogramowania na tym komputerze została przerwana. Zanim można zainstalować aktualizację, administrator musi uruchomić „sudo dpkg --configure -a”.';

  @override
  String get desktopUpdateLocked =>
      'Inny program instaluje teraz oprogramowanie. Spróbuj zaktualizować ponownie później.';

  @override
  String get desktopUpdateNoSpace => 'Na tym komputerze nie ma dość wolnego miejsca na aktualizację.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX nie może się zastąpić w swoim folderze. Aby otrzymywać aktualizacje, przenieś plik AppImage do folderu, który możesz zmieniać.';

  @override
  String get desktopUpdateOthersOpen =>
      'Ktoś inny ma otwarty NeoPBX na tym komputerze. Zainstaluj aktualizację, gdy go zamknie.';

  @override
  String desktopUpdateReady(String version) {
    return 'Wersja $version jest gotowa. NeoPBX uruchomi się dla niej ponownie.';
  }

  @override
  String get desktopUpdateRestart => 'Uruchom ponownie';

  @override
  String get desktopUpdateWaiting =>
      'Na tym komputerze trwa już aktualizacja NeoPBX. Zainstaluje się, gdy NeoPBX zostanie tam zamknięty.';

  @override
  String get desktopUpdateWaitsFax => 'Faks jest jeszcze przekazywany do centrali. Uruchom ponownie, gdy tam dotrze.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX potrzebuje mikrofonu, aby nagrać powitanie. Zezwól NeoPBX na mikrofon w ustawieniach komputera i spróbuj ponownie.';

  @override
  String get desktopWindowMaximize => 'Maksymalizuj';

  @override
  String get desktopWindowMinimize => 'Minimalizuj';

  @override
  String get desktopWindowRestore => 'Przywróć';

  @override
  String dialCallAgain(String name, String number) {
    return 'Zadzwoń ponownie do $name, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'Zadzwoń do $name';
  }

  @override
  String get dialErase => 'Usuń ostatni znak';

  @override
  String dialExtension(String number) {
    return 'Numer wewnętrzny $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Zadzwoń, wstawia $name';
  }

  @override
  String get dialHash => 'Krzyżyk';

  @override
  String get dialNothingTyped => 'Nic nie wpisano';

  @override
  String get dialPad => 'Klawiatura numeryczna';

  @override
  String get dialPaste => 'Wklej';

  @override
  String get dialPasteNotANumber => 'Ten tekst nie zawiera numeru telefonu.';

  @override
  String get dialPlaceholder => 'Wpisz nazwę lub numer';

  @override
  String get dialPlus => 'Dodaj znak plus';

  @override
  String get dialSmartPasteCallCopied => 'Zadzwoń na skopiowany numer';

  @override
  String get dialSmartPasteLabel => 'Numer ze schowka';

  @override
  String get dialStar => 'Gwiazdka';

  @override
  String get errorAddressBlocked => 'Żądania z Twojego adresu są zablokowane.';

  @override
  String get errorCertificateAuthority =>
      'To urządzenie nie ufa urzędowi, który wystawił certyfikat tego adresu, więc aplikacja się nie łączy.';

  @override
  String get errorCertificateExpired =>
      'Certyfikat tego adresu wygasł lub jeszcze nie obowiązuje, więc aplikacja się nie łączy.';

  @override
  String get errorCertificateManaged =>
      'Jeśli Twoja organizacja ma własny urząd certyfikacji, jej administrator dodaje go dla NeoPBX w zarządzaniu urządzeniami.';

  @override
  String get errorCertificateName =>
      'Certyfikat pod tym adresem należy do innego serwera, więc aplikacja się nie łączy.';

  @override
  String get errorNetwork => 'Nie można połączyć się z serwerem. Sprawdź połączenie i spróbuj ponownie.';

  @override
  String get errorNoPermission => 'Nie masz uprawnień do tej czynności. Poproś administratora.';

  @override
  String get errorRateLimited => 'Za dużo żądań. Odczekaj chwilę i spróbuj ponownie.';

  @override
  String get errorServer => 'Wystąpił błąd serwera. Spróbuj ponownie.';

  @override
  String get errorTryAgain => 'Spróbuj ponownie';

  @override
  String get faxActionFailed => 'Nie udało się. Spróbuj ponownie.';

  @override
  String get faxAllBoxes => 'Wszystkie';

  @override
  String get faxAnswer => 'Odpowiedz faksem';

  @override
  String get faxApiNoExtension => 'Do wysyłania faksów potrzebujesz numeru wewnętrznego.';

  @override
  String get faxApiNumberNotAllowed =>
      'Twój numer wewnętrzny nie może dzwonić pod ten numer, więc nie może też dostać od ciebie faksu. Zapytaj administratora.';

  @override
  String get faxApiNumberUnreachable => 'Żadna linia nie sięga tego numeru. Sprawdź numer albo zapytaj administratora.';

  @override
  String get faxApiPagesBusy => 'Serwer rysuje teraz wiele stron faksów. Spróbuj ponownie za kilka sekund.';

  @override
  String get faxApiRecipientEmergency => 'Faksy nigdy nie trafiają na numery alarmowe. Zadzwoń pod ten numer.';

  @override
  String get faxApiRecipientHelpLine => 'Faksy nigdy nie trafiają na telefony zaufania. Zadzwoń pod ten numer.';

  @override
  String get faxApiRecipientInternal => 'Ten numer wewnętrzny nie jest skrzynką faksową. Wpisz numer faksu.';

  @override
  String get faxApiRecipientOwnBox => 'To numer tej skrzynki. Wpisz numer faksu odbiorcy.';

  @override
  String get faxBack => 'Wróć do faksów';

  @override
  String get faxCall => 'Zadzwoń';

  @override
  String faxCancelMessage(String name) {
    return 'Faks do $name nie zostanie wysłany. Strony, które już wyszły, zostają u odbiorcy.';
  }

  @override
  String get faxCancelTitle => 'Zatrzymać ten faks?';

  @override
  String get faxCancelled => 'Faks został zatrzymany.';

  @override
  String get faxCover => 'Strona tytułowa';

  @override
  String get faxDelete => 'Usuń';

  @override
  String get faxDeleteAsk => 'Usuń…';

  @override
  String get faxDeleteMessage => 'Faks zniknie dla wszystkich, którzy czytają tę skrzynkę.';

  @override
  String faxDeleteTitle(String name) {
    return 'Usunąć faks z $name?';
  }

  @override
  String get faxDeleted => 'Faks został usunięty.';

  @override
  String get faxDocuments => 'Dokumenty';

  @override
  String get faxDownloadPdf => 'Pobierz jako PDF';

  @override
  String get faxErrorBarred => 'Ten numer wewnętrzny nie może dzwonić pod ten numer.';

  @override
  String get faxErrorBlocked => 'Numer jest zablokowany.';

  @override
  String get faxErrorBusy => 'Linia była zajęta.';

  @override
  String get faxErrorCallLimit => 'Osiągnięto limit połączeń numeru wewnętrznego nadawcy.';

  @override
  String get faxErrorCancelled => 'Faks został anulowany.';

  @override
  String get faxErrorDocumentError => 'Nie udało się odczytać dokumentu faksu.';

  @override
  String get faxErrorFailed => 'Faks się nie powiódł.';

  @override
  String get faxErrorFaxFailed => 'Faksy nie zdołały dokończyć transmisji.';

  @override
  String get faxErrorHungUp => 'Druga strona rozłączyła się w trakcie faksu.';

  @override
  String get faxErrorIncomplete => 'Nie wszystkie strony dotarły.';

  @override
  String get faxErrorInterrupted => 'Serwer uruchomił się ponownie w trakcie faksu.';

  @override
  String faxErrorLineDropped(String page) {
    return 'Połączenie zerwało się na stronie $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'Serwer uruchomił się ponownie podczas tego faksu, więc mógł on dotrzeć do odbiorcy. Sprawdź u niego, zanim wyślesz go ponownie.';

  @override
  String get faxErrorNegotiationFailed => 'Faksy nie uzgodniły sposobu wysyłania.';

  @override
  String get faxErrorNoAnswer => 'Nikt nie odebrał.';

  @override
  String get faxErrorNoExtension => 'Nadawca nie ma numeru wewnętrznego.';

  @override
  String get faxErrorNoPages => 'Nie dotarła żadna strona.';

  @override
  String get faxErrorNoRoute => 'Żadna reguła wychodząca nie obejmuje tego numeru.';

  @override
  String get faxErrorNotAFax => 'Pod tym numerem nie odpowiedział faks.';

  @override
  String get faxErrorRecipientInvalid => 'Faksy nie mogą iść na ten numer.';

  @override
  String get faxErrorRefused => 'Połączenia na ten numer są odrzucane.';

  @override
  String get faxErrorSenderLeft => 'Nadawca nie może już wysyłać z tej skrzynki.';

  @override
  String get faxErrorTimeout => 'Faks trwał za długo.';

  @override
  String get faxErrorTooLarge => 'Faks był za duży, by go zapisać.';

  @override
  String get faxErrorTransmissionFailed => 'Strony nie przeszły poprawnie.';

  @override
  String get faxErrorTrunksFailed => 'Żaden trunk nie mógł przyjąć połączenia.';

  @override
  String get faxErrorUnavailable => 'Nie udało się połączyć z numerem.';

  @override
  String get faxErrorUnknownNumber => 'Numer nie istnieje.';

  @override
  String faxFileDown(String name) {
    return 'Przesuń $name w dół';
  }

  @override
  String faxFileRemove(String name) {
    return 'Usuń $name';
  }

  @override
  String faxFileUp(String name) {
    return 'Przesuń $name w górę';
  }

  @override
  String get faxFiles => 'Pliki';

  @override
  String get faxForward => 'Prześlij mailem…';

  @override
  String faxForwardDomains(String domains) {
    return 'Tylko adresy w domenach: $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'nazwa@example.com';

  @override
  String get faxForwardSend => 'Prześlij';

  @override
  String get faxForwardTitle => 'Prześlij mailem';

  @override
  String get faxForwardTo => 'Do';

  @override
  String get faxForwardedOne => 'Faks wychodzi mailem.';

  @override
  String get faxFrom => 'Od';

  @override
  String get faxLeftMinute => 'została około 1 minuta';

  @override
  String faxLeftMinutes(String count) {
    return 'zostało około $count min';
  }

  @override
  String get faxLeftSeconds => 'zostało kilka sekund';

  @override
  String get faxLeftUnderMinute => 'została niecała minuta';

  @override
  String get faxLoadFailed => 'Nie udało się wczytać faksów.';

  @override
  String get faxMarkUnread => 'Oznacz jako nieprzeczytany';

  @override
  String faxMore(String name) {
    return 'Więcej dla faksu z $name';
  }

  @override
  String get faxMyBox => 'Osobista';

  @override
  String get faxNew => 'Nowy faks';

  @override
  String get faxNewTo => 'Nowy faks na ten numer';

  @override
  String get faxNoBoxText => 'Poproś administratora o skrzynkę faksową.';

  @override
  String get faxNoBoxTitle => 'Brak skrzynki faksowej';

  @override
  String get faxNoCamera => 'To urządzenie nie ma aparatu do skanowania.';

  @override
  String get faxNoPictures => 'Ten serwer nie może pokazać stron. Pobierz PDF, aby przeczytać faks.';

  @override
  String get faxNone => 'Jeszcze nie ma faksów.';

  @override
  String get faxNoneFound => 'Żaden faks nie pasuje.';

  @override
  String get faxNote => 'Notatka na stronie tytułowej';

  @override
  String get faxNotePlaceholder => 'Notatka dla odbiorcy';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'Faks do $name nie został wysłany. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'Faks do $name został wysłany.';
  }

  @override
  String faxPage(String page) {
    return 'Strona $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Strona $page z $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count strona';
  }

  @override
  String faxPagesOther(String count) {
    return 'Strony: $count';
  }

  @override
  String get faxPagesStrip => 'Strony';

  @override
  String get faxPhotos => 'Zdjęcia';

  @override
  String get faxPreview => 'Strony tak, jak dostanie je odbiorca';

  @override
  String get faxPreviewEmpty => 'Dodaj dokument lub stronę tytułową, aby zobaczyć strony.';

  @override
  String get faxPreviewLoading => 'Przygotowywanie stron';

  @override
  String get faxPreviewTo => 'Wpisz numer faksu lub nazwę, aby zacząć.';

  @override
  String get faxPrint => 'Drukuj';

  @override
  String get faxPrintAgain => 'Drukuj ponownie';

  @override
  String faxPrintCancelled(String printer) {
    return 'Nie wydrukowano: usunięto drukarkę $printer.';
  }

  @override
  String get faxPrintElsewhere => 'Drukuj na innej drukarce';

  @override
  String get faxPrintElsewhereNone => 'Żadna inna drukarka nie jest gotowa.';

  @override
  String faxPrintFailed(String printer) {
    return 'Nie wydrukowano na $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Wydrukowano na $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Drukowanie na $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Być może już wydrukowano na $printer. Sprawdź tam, zanim wydrukujesz ponownie.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Czeka na drukarkę $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Odrzuć';

  @override
  String get faxPrintoutsDiscardMessage => 'Zostaną usunięte z tego komputera. Aby je wysłać, wydrukuj je ponownie.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Odrzucić czekający wydruk?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Odrzucić czekające wydruki ($count)?';
  }

  @override
  String get faxPrintoutsJoin => 'Dodaj jego strony do tego faksu';

  @override
  String faxPrintoutsMoreOne(String count) {
    return 'Czeka jeszcze wydruków: $count';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return 'Czeka jeszcze wydruków: $count';
  }

  @override
  String get faxPrintoutsOpen => 'Otwórz';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count wydruk czeka od $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return 'Wydruki czekające od $time: $count';
  }

  @override
  String get faxProgressConnected => 'Połączono';

  @override
  String get faxProgressDialling => 'Wybieranie';

  @override
  String faxProgressFailed(String reason) {
    return 'Nie wysłano. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Nie odebrano. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Odbieranie strony $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, kolejna próba o $time ($attempt z $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Wysyłanie strony $page z $pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Wysyłanie strony $page z $pages';
  }

  @override
  String get faxProgressWaiting => 'Czeka na wysłanie';

  @override
  String get faxReasonBusy => 'Zajęte';

  @override
  String get faxReasonCallLimit => 'Osiągnięto limit połączeń';

  @override
  String get faxReasonFailed => 'Nie udało się';

  @override
  String get faxReasonFaxFailed => 'Faksy się nie porozumiały';

  @override
  String get faxReasonHungUp => 'Druga strona się rozłączyła';

  @override
  String get faxReasonNoAnswer => 'Brak odpowiedzi';

  @override
  String get faxReasonTimeout => 'Trwało za długo';

  @override
  String get faxReasonTrunksFailed => 'Brak wolnej linii';

  @override
  String get faxReasonUnavailable => 'Nieosiągalny';

  @override
  String get faxReceived => 'odebrany';

  @override
  String get faxRefuseCorrupt => 'Nie da się odczytać pliku. Otwórz go, zapisz jako PDF i dodaj ponownie.';

  @override
  String get faxRefuseFailed => 'Nie da się przygotować faksu. Spróbuj za chwilę.';

  @override
  String get faxRefuseNoExtension =>
      'Do wysyłania faksów potrzebujesz numeru wewnętrznego. Poproś o niego administratora.';

  @override
  String get faxRefuseNumber => 'To nie jest numer faksu. Sprawdź go i wpisz ponownie.';

  @override
  String get faxRefusePdf =>
      'Ten serwer nie czyta plików PDF. Dodaj strony jako obrazy albo poproś administratora o instalację poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'Pliki są większe niż $size. Pomiń część albo zeskanuj je w niższej rozdzielczości.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Faks ma najwyżej $pages stron. Pomiń strony albo wyślij dwa faksy.';
  }

  @override
  String get faxRefuseUnsupported => 'Ten plik nie jest PDF ani obrazem. Zapisz go jako PDF i dodaj ponownie.';

  @override
  String get faxRetried => 'Faks jest wysyłany ponownie.';

  @override
  String get faxScan => 'Skanuj';

  @override
  String get faxScanAgain => 'Zrób ponownie';

  @override
  String get faxScanCrop => 'Przeciągnij narożniki do krawędzi strony.';

  @override
  String faxScanName(String page) {
    return 'Skan $page';
  }

  @override
  String get faxScanUse => 'Użyj strony';

  @override
  String get faxSearch => 'Szukaj faksów';

  @override
  String get faxSearchPlaceholder => 'Nazwa, numer lub temat';

  @override
  String get faxSend => 'Wyślij faks';

  @override
  String get faxSendAgain => 'Wyślij ponownie';

  @override
  String get faxSendNow => 'Wyślij';

  @override
  String faxSendPagesOne(String count) {
    return 'Wyślij $count stronę';
  }

  @override
  String faxSendPagesOther(String count) {
    return 'Wyślij strony: $count';
  }

  @override
  String get faxSent => 'wysłany';

  @override
  String get faxShare => 'Udostępnij PDF';

  @override
  String get faxStageDone => 'Gotowe';

  @override
  String get faxStatusCancelled => 'Anulowany';

  @override
  String get faxStop => 'Zatrzymaj faks';

  @override
  String get faxSwitch => 'Poczta głosowa lub faks';

  @override
  String faxTabNew(String count) {
    return 'Poczta głosowa i faks, nowe: $count';
  }

  @override
  String get faxTo => 'Do';

  @override
  String get faxToChange => 'Wybierz innego odbiorcę';

  @override
  String get faxToPlaceholder => 'Numer faksu lub nazwa';

  @override
  String get faxUnknownNumber => 'Nieznany numer';

  @override
  String get faxUnread => 'nieprzeczytany';

  @override
  String forwardActiveAll(String number) {
    return 'Wszystkie połączenia idą na $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Połączenia przy zajętej linii idą na $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Nieodebrane połączenia idą na $number';
  }

  @override
  String get forwardTurnOff => 'Wyłącz';

  @override
  String forwardingAllCallers(String when) {
    return '$when: wszyscy dzwoniący';
  }

  @override
  String get forwardingAllCallersShort => 'Wszyscy dzwoniący';

  @override
  String get forwardingBoxUnknown => 'Skrzynka, której nie widzisz';

  @override
  String get forwardingBusyNow => 'Zajęty';

  @override
  String get forwardingCallerPattern => 'Dzwoniący';

  @override
  String get forwardingCallerPatternHint =>
      'Numer, numer wewnętrzny, anonymous lub cyfry z * na początku albo na końcu. Puste dla wszystkich dzwoniących.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Dzwoniący: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'Przekierowanie zostało w międzyczasie zmienione. Widzisz teraz aktualny stan; wprowadź swoją zmianę ponownie.';

  @override
  String get forwardingChooseBox => 'Wybierz skrzynkę';

  @override
  String get forwardingChooseExtension => 'Wybierz numer wewnętrzny';

  @override
  String get forwardingColDays => 'Dni';

  @override
  String get forwardingDaysEvery => 'Codziennie';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, od $from do $to';
  }

  @override
  String get forwardingDaysWeekdays => 'Od poniedziałku do piątku';

  @override
  String get forwardingDaysWeekend => 'Weekend';

  @override
  String get forwardingDid => 'Wybrany numer';

  @override
  String get forwardingDidHint => 'Tylko połączenia na ten numer. Puste dla wszystkich połączeń.';

  @override
  String forwardingDidLine(String number) {
    return 'Na $number';
  }

  @override
  String get forwardingDndNote =>
      'Nie przeszkadzać nie uruchamia dzwonienia żadnego urządzenia. Połączenia trafiają tam, gdzie mówią reguły poniżej, albo się kończą. Przez godzinę po połączeniu alarmowym połączenia z zewnątrz dzwonią mimo to, bo mogą oddzwaniać służby ratunkowe.';

  @override
  String get forwardingDuration => 'Na jak długo';

  @override
  String get forwardingDurationHint => 'Po tym czasie status wraca do poprzedniego.';

  @override
  String get forwardingDurationNone => 'Dopóki go nie zmienię';

  @override
  String get forwardingExceptionAdd => 'Dodaj wyjątek';

  @override
  String get forwardingExceptionAddTitle => 'Dodaj wyjątek';

  @override
  String get forwardingExceptionDelete => 'Usuń';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Usunąć wyjątek $name? Jego połączenia znowu będą podlegać regułom statusu.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Usuń wyjątek';

  @override
  String get forwardingExceptionDeleted => 'Wyjątek usunięty.';

  @override
  String get forwardingExceptionDestination => 'Dokąd trafiają połączenia';

  @override
  String get forwardingExceptionEdit => 'Edytuj';

  @override
  String get forwardingExceptionEditTitle => 'Edytuj wyjątek';

  @override
  String get forwardingExceptionName => 'Nazwa';

  @override
  String get forwardingExceptionNameHint => 'Aby go łatwo znaleźć, na przykład Biuro w Hamburgu.';

  @override
  String get forwardingExceptionSave => 'Zapisz wyjątek';

  @override
  String get forwardingExceptionSaved => 'Wyjątek zapisany.';

  @override
  String get forwardingExceptionUnnamed => 'Bez nazwy';

  @override
  String get forwardingExceptionsEmpty => 'Brak wyjątków. Każde połączenie podlega regułom statusu.';

  @override
  String get forwardingExceptionsNote =>
      'Wyjątki mają pierwszeństwo przed regułami statusu, w tej kolejności. Pierwszy pasujący do dzwoniącego, numeru i godziny przejmuje połączenie.';

  @override
  String get forwardingExceptionsTitle => 'Wyjątki';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: dzwoniący z zewnątrz';
  }

  @override
  String get forwardingFollowHours => 'Zmieniaj status według godzin pracy';

  @override
  String get forwardingFollowHoursHint => 'Status ustawiony ręcznie obowiązuje do następnej zmiany godzin pracy.';

  @override
  String get forwardingFrom => 'Od';

  @override
  String get forwardingHoursInvalid => 'Wpisz obie godziny albo żadnej, i dwie różne godziny.';

  @override
  String get forwardingHoursNote =>
      'Bez dni liczy się każdy dzień. Bez godzin liczy się cały dzień. Godziny są w strefie czasowej działu.';

  @override
  String get forwardingHoursTitle => 'Dni i godziny';

  @override
  String get forwardingIgnoreRingGroups => 'Pomijaj mnie w połączeniach do grup dzwonienia';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: dzwoniący z tej centrali';
  }

  @override
  String get forwardingLoadFailed => 'Nie udało się tego wczytać.';

  @override
  String get forwardingMessage => 'Wiadomość';

  @override
  String get forwardingMessageHint => 'Inni widzą ją obok Twojego statusu, na przykład Wracam o 14:00.';

  @override
  String get forwardingMobileConfirm => 'Przyjmuj połączenia na komórce klawiszem 1';

  @override
  String get forwardingMobileConfirmHint =>
      'Komórka słyszy sygnał i przyjmuje połączenie klawiszem 1. Gdy odbierze poczta głosowa komórki, połączenie liczy się jako nieodebrane.';

  @override
  String get forwardingMobileNumber => 'Numer komórki';

  @override
  String get forwardingMobileNumberHint =>
      'Numer, pod który dzwoni Moja komórka. Połączenie wychodzi jak połączenie wykonane przez Ciebie, z Twoją blokadą połączeń.';

  @override
  String get forwardingMobileTitle => 'Moja komórka';

  @override
  String get forwardingMultipleCalls => 'Przyjmuj kolejne połączenia w trakcie rozmowy';

  @override
  String get forwardingMultipleCallsHint =>
      'Wyłączone: w trakcie rozmowy nowe połączenia trafiają do reguły zajętości.';

  @override
  String get forwardingNameCustom1 => 'Nazwa pierwszego własnego statusu';

  @override
  String get forwardingNameCustom2 => 'Nazwa drugiego własnego statusu';

  @override
  String get forwardingNamesNote => 'Twoje nazwy dwóch własnych statusów. Puste przejmuje nazwę centrali.';

  @override
  String get forwardingNamesTitle => 'Nazwy statusów';

  @override
  String get forwardingNoExtension =>
      'Twoje konto nie ma numeru wewnętrznego, więc nie ma statusu ani przekierowań. Poproś o niego administratora.';

  @override
  String get forwardingOfficeHoursTitle => 'Godziny pracy';

  @override
  String get forwardingPickPlace => 'Wybierz cel';

  @override
  String get forwardingPush => 'Powiadamiaj aplikacje o połączeniach przychodzących';

  @override
  String get forwardingQueues => 'Kolejki';

  @override
  String get forwardingQueuesHint =>
      'Co ten status robi z twoimi logowaniami do kolejek. Wyloguj zabiera cię z kolejek i loguje ponownie, gdy wybierzesz status, który nie wylogowuje.';

  @override
  String get forwardingQueuesKeep => 'Bez zmian';

  @override
  String get forwardingQueuesLogIn => 'Zaloguj mnie do moich kolejek';

  @override
  String get forwardingQueuesLogOut => 'Wyloguj mnie z moich kolejek';

  @override
  String get forwardingRebound => 'Dzwoń tu ponownie, gdy tam nikt nie odbierze';

  @override
  String get forwardingRingDevices => 'Dzwoń na moje urządzenia';

  @override
  String get forwardingRingDevicesHint => 'Wyłączone wysyła każde połączenie od razu do reguły braku odpowiedzi.';

  @override
  String get forwardingRingMobile => 'Dzwoń jednocześnie na moją komórkę';

  @override
  String get forwardingRingMobileHint => 'Wymaga numeru komórki poniżej.';

  @override
  String get forwardingRingSeconds => 'Czas dzwonienia w sekundach';

  @override
  String get forwardingRingSecondsHint =>
      'Jak długo dzwonią urządzenia, zanim połączenie liczy się jako nieodebrane. 0 przejmuje czas numeru wewnętrznego.';

  @override
  String get forwardingRingSecondsInvalid => 'Czas dzwonienia to 0 lub od 5 do 600 sekund.';

  @override
  String get forwardingRulesNote =>
      'Wybierz status i wskaż, dokąd trafiają jego połączenia. Dzwoniący z tej centrali i z zewnątrz mogą trafiać w różne miejsca.';

  @override
  String get forwardingRulesTitle => 'Przekierowanie według statusu';

  @override
  String get forwardingSameForAll => 'Tak samo dla wszystkich dzwoniących';

  @override
  String get forwardingSave => 'Zapisz przekierowanie';

  @override
  String get forwardingSaveFailed => 'Nie udało się zapisać przekierowania.';

  @override
  String get forwardingSaved => 'Przekierowanie zapisane.';

  @override
  String get forwardingSendTo => 'Wysyłaj połączenia do';

  @override
  String get forwardingSkipHolidays => 'Nie w święta';

  @override
  String get forwardingStatusCustom1 => 'Przerwa obiadowa';

  @override
  String get forwardingStatusCustom2 => 'Podróż służbowa';

  @override
  String get forwardingTargetBusy => 'Sygnał zajętości';

  @override
  String get forwardingTargetCallFlow => 'Przepływ połączeń';

  @override
  String get forwardingTargetExtension => 'Inny numer wewnętrzny';

  @override
  String get forwardingTargetExternal => 'Numer zewnętrzny';

  @override
  String get forwardingTargetFax => 'Skrzynka faksowa';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'W regule statusu $status brakuje numeru wewnętrznego lub numeru.';
  }

  @override
  String get forwardingTargetMenu => 'Menu';

  @override
  String get forwardingTargetMissing => 'Wybierz numer wewnętrzny lub wpisz numer.';

  @override
  String get forwardingTargetMyMobile => 'Moja komórka';

  @override
  String get forwardingTargetNone => 'Nigdzie, zakończ połączenie';

  @override
  String get forwardingTargetQueue => 'Kolejka';

  @override
  String get forwardingTargetRingGroup => 'Grupa dzwonienia';

  @override
  String get forwardingTargetUnknown => 'Cel, którego nie możesz zobaczyć';

  @override
  String get forwardingTargetVoicemail => 'Poczta głosowa';

  @override
  String get forwardingTo => 'Do';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Do $at, potem $status';
  }

  @override
  String get forwardingWhenBreak => 'W przerwach';

  @override
  String get forwardingWhenBusy => 'Gdy zajęty';

  @override
  String get forwardingWhenBusyHint => 'Gdy nie przyjmujesz kolejnych połączeń lub jedno odrzucisz.';

  @override
  String get forwardingWhenClosed => 'Poza godzinami pracy';

  @override
  String get forwardingWhenHoliday => 'W święta';

  @override
  String get forwardingWhenNoAnswer => 'Gdy nikt nie odbiera';

  @override
  String get forwardingWhenNoAnswerHint => 'Po czasie dzwonienia albo od razu, gdy żadne urządzenie nie dzwoni.';

  @override
  String get forwardingWhenOpen => 'W godzinach pracy';

  @override
  String get forwardingWhenTimes => 'W dni i godziny';

  @override
  String get forwardingWhenUnregistered => 'Gdy żadne urządzenie nie jest online';

  @override
  String get forwardingWhenUnregisteredHint =>
      'Gdy żaden z Twoich telefonów, aplikacji ani telefonów w przeglądarce nie jest zalogowany.';

  @override
  String get hold => 'Zawieś';

  @override
  String get keypad => 'Klawiatura';

  @override
  String get knockAdmit => 'Wpuść';

  @override
  String knockCount(String count) {
    return 'Oczekujący: $count';
  }

  @override
  String get knockDeny => 'Odrzuć';

  @override
  String get knockFailed => 'To się nie udało. Spróbuj ponownie.';

  @override
  String get knockJoin => 'Dołącz';

  @override
  String knockMore(String count) {
    return 'Czeka jeszcze: $count';
  }

  @override
  String get knockNone => 'Teraz nikt nie czeka';

  @override
  String get knockNotice => 'Ktoś czeka na Twoje spotkanie';

  @override
  String get knockPersonal => 'Pokój osobisty';

  @override
  String get knockTitle => 'Osoby czekające na Twoje spotkania';

  @override
  String get microphone => 'Mikrofon';

  @override
  String get mute => 'Wycisz';

  @override
  String get password => 'Hasło';

  @override
  String get phoneDeviceDisabled =>
      'To urządzenie jest wyłączone dla połączeń. Poproś administratora o jego włączenie.';

  @override
  String get phoneDeviceRemoved =>
      'To urządzenie zostało usunięte. Połącz ponownie, aby dzwonić i odbierać połączenia tutaj.';

  @override
  String get phoneNoCalls => 'Na tym urządzeniu nie ma teraz połączeń.';

  @override
  String get phoneReplaced => 'Telefon otwarto w innej kopii tej aplikacji.';

  @override
  String get phoneServerRefused => 'Serwer nie przyjął tego urządzenia.';

  @override
  String get phoneSetupCopy => 'Skopiuj link';

  @override
  String get phoneSetupExpired => 'Link konfiguracyjny wygasł.';

  @override
  String get phoneSetupHide => 'Ukryj';

  @override
  String get phoneSetupLink => 'Link do konfiguracji aplikacji na telefonie';

  @override
  String get phoneSetupQr => 'Kod QR do konfiguracji aplikacji na telefonie';

  @override
  String get phoneSetupReplace => 'Zastąp';

  @override
  String get phoneSetupScan => 'Zeskanuj ten kod w aplikacji NeoPBX. Link działa raz i wygasa po pięciu minutach.';

  @override
  String get phoneSetupShow => 'Pokaż kod QR';

  @override
  String get phoneSetupTitle => 'Skonfiguruj aplikację na telefonie';

  @override
  String get phoneSignInUnreadable =>
      'Aplikacja nie może odczytać zapisanego logowania. Odblokuj pęk kluczy lub zaloguj się ponownie.';

  @override
  String get pushCheckBattery => 'Oszczędzanie baterii może blokować dzwonienie połączeń, gdy NeoPBX działa w tle.';

  @override
  String get pushCheckDoNotDisturb =>
      'Tryb Nie przeszkadzać wstrzymuje połączenia. Zezwól na połączenia od wszystkich, aby dzwoniły.';

  @override
  String get pushCheckFullScreen => 'Połączenia nie mogą zająć ekranu, gdy telefon jest zablokowany.';

  @override
  String get pushCheckMicrophone => 'Mikrofon jest wyłączony dla NeoPBX. Rozmówca cię nie słyszy.';

  @override
  String get pushCheckNotifications =>
      'Powiadomienia są wyłączone dla NeoPBX. Przy zamkniętej aplikacji połączenia mogą się nie pokazać.';

  @override
  String get pushChecksOk => 'Nic w tym telefonie nie blokuje dzwonienia połączeń.';

  @override
  String get pushChecksText => 'Sprawdź, czy połączenia docierają na ten telefon, gdy NeoPBX jest zamknięty.';

  @override
  String get pushChecksTitle => 'Połączenia przy zamkniętej aplikacji';

  @override
  String get pushEndedOffline => 'Połączenie zakończyło się, gdy ten telefon był offline.';

  @override
  String get pushNewFax => 'Nowy faks';

  @override
  String get pushNewVoicemail => 'Nowa wiadomość głosowa';

  @override
  String get pushOnlyWhileOpen =>
      'Ta wersja nie ma usługi push, więc połączenia docierają tylko wtedy, gdy NeoPBX jest otwarty.';

  @override
  String get pushProvisionalCaller => 'Połączenie NeoPBX';

  @override
  String get pushTestButton => 'Wyślij połączenie testowe na ten telefon';

  @override
  String get pushTestCallName => 'Połączenie testowe NeoPBX';

  @override
  String get pushTestLost =>
      'Połączenie testowe wyszło z centrali, ale nie dotarło na ten telefon. Sprawdź punkty powyżej.';

  @override
  String get pushTestRang => 'Połączenie testowe zadzwoniło na tym telefonie.';

  @override
  String get pushTestRefused =>
      'Usługa push odrzuciła połączenie testowe. Poproś administratora o sprawdzenie przekaźnika push.';

  @override
  String get pushTestSent => 'Zamknij teraz aplikację lub zablokuj telefon. Połączenie testowe zadzwoni za 10 sekund.';

  @override
  String get pushTestUnknown => 'Centrala nie może powiedzieć, co stało się z połączeniem testowym.';

  @override
  String get pushTestWaiting => 'Połączenie testowe jest w drodze.';

  @override
  String get queuesActionFailed => 'To się nie udało. Spróbuj ponownie.';

  @override
  String get queuesEndBreak => 'Zakończ przerwę';

  @override
  String get queuesLogInAll => 'Zaloguj wszędzie';

  @override
  String get queuesLogOutAll => 'Wyloguj wszędzie';

  @override
  String get queuesLoggedIn => 'Zalogowany';

  @override
  String queuesLoggedInTo(String name) {
    return 'Zalogowany w $name';
  }

  @override
  String get queuesMineFailed => 'Nie udało się wczytać twoich kolejek.';

  @override
  String get queuesOnBreakSince => 'Przerwa od';

  @override
  String get queuesStateAvailable => 'Wolny';

  @override
  String get queuesStateBusy => 'W rozmowie';

  @override
  String get queuesStateLoggedOut => 'Wylogowany';

  @override
  String get queuesStateOnBreak => 'Na przerwie';

  @override
  String get queuesStateRinging => 'Dzwoni';

  @override
  String get queuesStateWrapUp => 'Obsługa po rozmowie';

  @override
  String get queuesTakeBreak => 'Zrób przerwę';

  @override
  String get queuesTitle => 'Moje kolejki';

  @override
  String get readOnlyPage => 'Możesz wyświetlić tę stronę, ale nie możesz jej zmienić.';

  @override
  String get recentAddContact => 'Dodaj do kontaktów';

  @override
  String get recentAll => 'Wszystkie';

  @override
  String get recentCallBack => 'Oddzwoń';

  @override
  String get recentContactsDenied => 'Zezwól na dostęp do kontaktów w ustawieniach telefonu, aby zapisać ten numer.';

  @override
  String get recentCopyNumber => 'Kopiuj numer';

  @override
  String get recentDetailFailed => 'Nie udało się wczytać szczegółów połączenia.';

  @override
  String get recentEarpiece => 'Słuchawka';

  @override
  String get recentElsewhere => 'Odebrane przez kogoś innego';

  @override
  String get recentEmptyIncoming => 'Brak połączeń przychodzących.';

  @override
  String get recentEmptyMissed => 'Brak nieodebranych połączeń.';

  @override
  String get recentEmptyOutgoing => 'Brak połączeń wychodzących.';

  @override
  String get recentEmptyText => 'Tu pojawiają się połączenia wykonane i odebrane na dowolnym z twoich urządzeń.';

  @override
  String get recentEmptyTitle => 'Jeszcze brak połączeń';

  @override
  String get recentFactCall => 'Połączenie';

  @override
  String get recentFactDevice => 'Urządzenie';

  @override
  String get recentFactLength => 'Długość';

  @override
  String get recentFactLine => 'Linia';

  @override
  String get recentFactQuality => 'Jakość';

  @override
  String get recentFactQueue => 'Kolejka';

  @override
  String get recentFactWhen => 'Kiedy';

  @override
  String get recentHelpLine => 'Telefon zaufania';

  @override
  String get recentHiddenNumber => 'Numer ukryty';

  @override
  String get recentIncoming => 'Przychodzące';

  @override
  String get recentLoadFailed => 'Nie udało się wczytać połączeń.';

  @override
  String get recentLoadMore => 'Załaduj więcej';

  @override
  String get recentMissed => 'Nieodebrane';

  @override
  String get recentMissedAsFax => 'Nieodebrane połączenie, brzmiało jak faks';

  @override
  String get recentNoExtension => 'Twoje konto nie ma jeszcze numeru wewnętrznego.';

  @override
  String get recentOpenDialPad => 'Otwórz klawiaturę';

  @override
  String get recentOutgoing => 'Wychodzące';

  @override
  String get recentPause => 'Wstrzymaj';

  @override
  String get recentPlay => 'Odtwórz';

  @override
  String get recentPlayerFailed => 'Nie udało się odtworzyć dźwięku.';

  @override
  String get recentPosition => 'Pozycja';

  @override
  String get recentRecordingForbidden => 'Nie możesz odsłuchiwać nagrań na tym serwerze.';

  @override
  String get recentRecordingProcessing => 'Nagranie jest przygotowywane.';

  @override
  String get recentRecordingTitle => 'Nagranie';

  @override
  String get recentSavedContact => 'Zapisano w kontaktach';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Rozmówca $channel';
  }

  @override
  String get recentSummaryTitle => 'Podsumowanie';

  @override
  String get recentTranscribe => 'Transkrybuj';

  @override
  String get recentTranscriptLoadFailed => 'Nie udało się wczytać transkrypcji.';

  @override
  String get recentTranscriptNone => 'Brak transkrypcji.';

  @override
  String get recentTranscriptPending => 'Transkrypcja jest tworzona.';

  @override
  String get recentTranscriptSilent => 'Nikt w nim nie mówił.';

  @override
  String get recentTranscriptTitle => 'Transkrypcja';

  @override
  String get record => 'Nagrywaj';

  @override
  String get recordingsActionFailed => 'To się nie udało. Spróbuj ponownie.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from do $to';
  }

  @override
  String get recordingsDelete => 'Usuń';

  @override
  String get recordingsDeleteConfirm => 'Nagranie zostanie usunięte z serwera i z archiwum. Tego nie można cofnąć.';

  @override
  String get recordingsDeleteTitle => 'Usunąć to nagranie?';

  @override
  String get recordingsEmpty => 'Żadna rozmowa nie została jeszcze nagrana.';

  @override
  String get recordingsLoadFailed => 'Nie udało się wczytać nagrań.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: nie nagrano';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: nie nagrano od $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: nie nagrano od $from do $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: nie nagrano do $to';
  }

  @override
  String get recordingsNotPlayable => 'To nagranie nie ma pliku do odtworzenia.';

  @override
  String get recordingsTitle => 'Nagrania';

  @override
  String get recoveryCode => 'Kod odzyskiwania';

  @override
  String get refresh => 'Odśwież';

  @override
  String get retry => 'Ponów';

  @override
  String get save => 'Zapisz';

  @override
  String get sessionsAppHeading => 'Sesje aplikacji';

  @override
  String get sessionsBrowserHeading => 'Sesje przeglądarki';

  @override
  String get sessionsBrowserWebOnly => 'Sesje przeglądarki można przeglądać i kończyć tylko w konsoli internetowej.';

  @override
  String get sessionsEmpty => 'Brak sesji.';

  @override
  String get sessionsEnd => 'Zakończ';

  @override
  String get sessionsEndFailed => 'Nie udało się zakończyć sesji.';

  @override
  String get sessionsEndThisPhone => 'To wyloguje ten telefon z tej centrali. Później możesz zalogować się ponownie.';

  @override
  String sessionsLastSeen(String time) {
    return 'Ostatnia aktywność: $time';
  }

  @override
  String get sessionsLoadFailed => 'Nie udało się wczytać sesji.';

  @override
  String get sessionsOwnNote => 'Gdzie twoje konto jest teraz zalogowane.';

  @override
  String get sessionsSignOutEverywhere => 'Wyloguj wszędzie…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Każda sesja twojego konta się kończy, również ta. Potem logujesz się ponownie.';

  @override
  String sessionsStartedAt(String date) {
    return 'Zalogowano $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Zalogowano $date z $ip';
  }

  @override
  String get sessionsTitle => 'Sesje';

  @override
  String get sessionsUnknownDevice => 'Nieznana przeglądarka';

  @override
  String get settingsAbout => 'Informacje';

  @override
  String get settingsAllowNotifications => 'Zezwól na powiadomienia';

  @override
  String get settingsAppLock => 'Blokada aplikacji';

  @override
  String get settingsAppLock15m => '15 minut';

  @override
  String get settingsAppLock1m => '1 minuta';

  @override
  String get settingsAppLock30m => '30 minut';

  @override
  String get settingsAppLock5m => '5 minut';

  @override
  String get settingsAppLockAfter => 'Zablokuj po';

  @override
  String get settingsAppLockHint =>
      'Blokuje otwieranie aplikacji odciskiem palca, rozpoznawaniem twarzy lub blokadą ekranu telefonu i ukrywa zawartość w przełączniku aplikacji. Połączenia przychodzące i powiadomienia są nadal wyświetlane.';

  @override
  String get settingsAppLockImmediately => 'Natychmiast';

  @override
  String get settingsAppLockUnavailable =>
      'Najpierw skonfiguruj odcisk palca, rozpoznawanie twarzy lub blokadę ekranu w ustawieniach telefonu.';

  @override
  String get settingsAppLockedReason => 'Odblokuj NeoPBX';

  @override
  String get settingsAppLockedTitle => 'Aplikacja NeoPBX jest zablokowana';

  @override
  String get settingsAppUnlock => 'Odblokuj';

  @override
  String get settingsAppearance => 'Wygląd';

  @override
  String get settingsCallWaiting => 'Połączenie oczekujące';

  @override
  String get settingsCalls => 'Połączenia';

  @override
  String get settingsClose => 'Zamknij ustawienia';

  @override
  String get settingsDefaultRoute => 'Domyślna ścieżka dźwięku';

  @override
  String get settingsDeviceOffline => 'Offline';

  @override
  String get settingsDeviceOnline => 'Online';

  @override
  String get settingsDevicesEmpty => 'Brak zarejestrowanych urządzeń.';

  @override
  String get settingsDevicesHeading => 'Zarejestrowane urządzenia';

  @override
  String get settingsDevicesNoPermission => 'Tylko administratorzy mogą wyświetlać urządzenia w tej centrali.';

  @override
  String get settingsDiagnostics => 'Zapisz diagnostykę';

  @override
  String get settingsDiagnosticsFailed => 'Nie udało się zapisać pliku diagnostycznego.';

  @override
  String get settingsDiagnosticsHint => 'Zapisuje plik bez tokenów, numerów telefonów i nazw.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Diagnostyka zapisana w $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Jeśli połączenie się nie udało, zapisz to zaraz po nim i wyślij plik osobie, która zarządza waszą centralą telefoniczną.';

  @override
  String get settingsForwarding => 'Przekierowanie';

  @override
  String get settingsForwardingTitle => 'Status i przekierowanie';

  @override
  String get settingsGallery => 'Galeria komponentów';

  @override
  String get settingsInputLevel => 'Poziom wejściowy';

  @override
  String get settingsLanguage => 'Język';

  @override
  String get settingsLicences => 'Licencje';

  @override
  String get settingsLicencesNotices => 'Informacje o licencjach podmiotów trzecich';

  @override
  String get settingsLicencesPackages => 'Pakiety';

  @override
  String get settingsMoveDown => 'Przesuń w dół';

  @override
  String get settingsMoveUp => 'Przesuń w górę';

  @override
  String get settingsNoiseDefault => 'Domyślna redukcja szumów';

  @override
  String get settingsNotifications => 'Powiadomienia';

  @override
  String get settingsNotifyCalls => 'Połączenia przychodzące';

  @override
  String get settingsNotifyFax => 'Faksy';

  @override
  String get settingsNotifyHidePreview => 'Ukryj nadawcę i treść wiadomości';

  @override
  String get settingsNotifyHidePreviewHint => 'Pokazuje tylko NeoPBX i Nowa wiadomość, bez szybkiej odpowiedzi.';

  @override
  String get settingsNotifyMeetings => 'Spotkania';

  @override
  String get settingsNotifyMessages => 'Wiadomości';

  @override
  String get settingsNotifyMissed => 'Nieodebrane połączenia';

  @override
  String get settingsNotifyOngoing => 'Trwające połączenia';

  @override
  String get settingsNotifyPermissionOff => 'Powiadomienia są wyłączone w ustawieniach telefonu.';

  @override
  String get settingsNotifyVoicemail => 'Poczta głosowa';

  @override
  String get settingsOpenPhoneSettings => 'Otwórz ustawienia telefonu';

  @override
  String get settingsPermissionDefault => 'Jeszcze nie zapytano';

  @override
  String get settingsPermissionDenied => 'Zablokowany';

  @override
  String get settingsPermissionGranted => 'Dozwolony';

  @override
  String get settingsPhoneCallList => 'Pokazuj połączenia na liście połączeń telefonu';

  @override
  String get settingsPhoneSystemActive => 'Klawiatura dzwoni stąd';

  @override
  String get settingsPhoneSystemName => 'Nazwa na tym telefonie';

  @override
  String get settingsPhoneSystemRename => 'Zmień nazwę';

  @override
  String get settingsPhoneSystemRenameTitle => 'Zmień nazwę centrali';

  @override
  String get settingsPlayTone => 'Odtwórz dzwonek';

  @override
  String get settingsRemove => 'Usuń z tego telefonu';

  @override
  String get settingsRemoveEmergency => 'Trwa połączenie alarmowe. Najpierw się rozłącz.';

  @override
  String get settingsRemoveText => 'Aplikacja wyloguje się i zapomni tę centralę. Możesz ją później dodać ponownie.';

  @override
  String settingsRemoveTitle(String name) {
    return 'Usunąć $name?';
  }

  @override
  String get settingsRingTone => 'Dzwonek';

  @override
  String get settingsRingToneSystem => 'Domyślny telefonu';

  @override
  String get settingsRouteBluetooth => 'Bluetooth lub słuchawki';

  @override
  String get settingsRouteEarpiece => 'Telefon';

  @override
  String get settingsRouteSpeaker => 'Głośnik';

  @override
  String get settingsRunSetup => 'Uruchom konfigurację ponownie';

  @override
  String get settingsSameAsPhone => 'Jak w telefonie';

  @override
  String get settingsSecurity => 'Bezpieczeństwo';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: serwer $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: wersja niedostępna';
  }

  @override
  String get settingsSessionsAndDevices => 'Sesje i urządzenia';

  @override
  String get settingsSessionsThisPhone => 'Ten telefon';

  @override
  String get settingsSignInAgain => 'Zaloguj się ponownie';

  @override
  String get settingsSignOutAfterCall => 'Wyloguje się po zakończeniu połączenia.';

  @override
  String get settingsSignOutNotDeleted =>
      'Wylogowano. Zapisanego logowania nie udało się jeszcze usunąć z tego urządzenia. NeoPBX spróbuje ponownie.';

  @override
  String get settingsSignOutPhone => 'Wyloguj z tego telefonu';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Nie będziesz odbierać połączeń z $name na tym telefonie do ponownego zalogowania.';
  }

  @override
  String get settingsSmartPaste => 'Inteligentne wklejanie';

  @override
  String get settingsSmartPasteHint => 'Proponuj połączenie lub wklejenie, gdy w schowku jest numer telefonu.';

  @override
  String get settingsStaySignedIn => 'Pozostań zalogowany';

  @override
  String get settingsStopTest => 'Zatrzymaj';

  @override
  String get settingsTestMic => 'Przetestuj mikrofon';

  @override
  String get settingsTestSpeaker => 'Odtwórz dźwięk testowy';

  @override
  String get settingsTitle => 'Ustawienia';

  @override
  String get settingsToneBright => 'Jasny';

  @override
  String get settingsToneChord => 'Akord';

  @override
  String get settingsToneClassic => 'Klasyczny';

  @override
  String get settingsToneSoft => 'Łagodny';

  @override
  String settingsVersion(String version) {
    return 'Wersja $version';
  }

  @override
  String get settingsVibration => 'Wibracje';

  @override
  String get setupAudioText => 'Powiedz coś. Pasek porusza się, gdy mikrofon cię słyszy.';

  @override
  String get setupAudioTitle => 'Przetestuj dźwięk';

  @override
  String get setupMicAllow => 'Zezwól na mikrofon';

  @override
  String get setupMicAllowed => 'Mikrofon jest dozwolony.';

  @override
  String get setupMicText =>
      'NeoPBX potrzebuje mikrofonu do wykonywania i odbierania połączeń. Dźwięk jest przesyłany tylko w trakcie rozmowy.';

  @override
  String get setupNotificationsAllowed => 'Powiadomienia są dozwolone.';

  @override
  String get setupNotificationsText =>
      'NeoPBX używa powiadomień, aby informować o połączeniach przychodzących, wiadomościach i poczcie głosowej.';

  @override
  String get setupPlayTestSound => 'Odtwórz dźwięk testowy';

  @override
  String get setupSkip => 'Pomiń';

  @override
  String get setupStart => 'Rozpocznij';

  @override
  String setupStep(String current, String total) {
    return 'Krok $current z $total';
  }

  @override
  String get setupSystemText =>
      'Połączenia z klawiatury przechodzą przez tę centralę. Kolejną możesz dodać później w Ustawieniach.';

  @override
  String get setupSystemTitle => 'Wybierz swoją centralę telefoniczną';

  @override
  String get signIn => 'Zaloguj się';

  @override
  String get signInAddressNotAllowed => 'Ta centrala nie jest dostępna z twojego adresu.';

  @override
  String get signInCode => 'Kod';

  @override
  String get signInCodeText =>
      'Otwórz aplikację uwierzytelniającą i wpisz sześć cyfr, które pokazuje dla tej centrali.';

  @override
  String get signInCodeTitle => 'Wpisz kod';

  @override
  String get signInEnrolAccountNote =>
      'Zanim przejdziesz dalej, upewnij się, że ufasz tej centrali. Telefon zostanie zalogowany na konto, które utworzyło kod.';

  @override
  String get signInEnrolCameraDenied =>
      'Zezwól na dostęp do aparatu w ustawieniach telefonu, aby zeskanować kod QR, lub zaimportuj plik konfiguracji.';

  @override
  String get signInEnrolCameraUnavailable =>
      'Na tym urządzeniu nie ma dostępnego aparatu. Zamiast tego zaimportuj plik konfiguracji.';

  @override
  String get signInEnrolConfirm => 'Zaloguj się do tej centrali';

  @override
  String get signInEnrolExpired =>
      'Ten kod konfiguracji wygasł lub został już użyty. Utwórz nowy w konsoli internetowej i spróbuj ponownie.';

  @override
  String get signInEnrolInvalid => 'Ten kod lub plik konfiguracji jest nieprawidłowy.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Ten telefon ma już konto $account w tej centrali. Kontynuacja zastąpi to logowanie.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Centrala: $host';
  }

  @override
  String get signInEnrolTitle => 'Potwierdź konfigurację';

  @override
  String get signInErrorUnknown => 'Coś poszło nie tak. Spróbuj ponownie.';

  @override
  String get signInImportFile => 'Importuj plik konfiguracji';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Konto: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Ten kod nie działa. Poproś osobę, która go podała, o nowy.';

  @override
  String get signInInviteNeedsBrowser =>
      'Ten system telefoniczny wymaga drugiego składnika, którego ta aplikacja nie skonfiguruje. Otwórz link w przeglądarce, wybierz hasło, a potem zaloguj się tutaj.';

  @override
  String get signInInviteNote =>
      'Kontynuuj tylko wtedy, gdy to ty i ufasz temu systemowi telefonicznemu. Potem wybierzesz sposób logowania.';

  @override
  String get signInInviteTitle => 'Twoje zaproszenie';

  @override
  String get signInMustEnrol =>
      'Twoja centrala najpierw wymaga drugiego składnika. Skonfiguruj go w konsoli internetowej, a potem zaloguj się tutaj.';

  @override
  String get signInNoKeyring =>
      'Ten komputer nie ma pęku kluczy, który bezpiecznie przechowa Twoje logowanie. Skonfiguruj GNOME Keyring lub KWallet i spróbuj ponownie.';

  @override
  String get signInNoMethods => 'Ta centrala nie udostępnia żadnego sposobu logowania dla tej aplikacji.';

  @override
  String get signInOtherAddress => 'Użyj innego adresu';

  @override
  String get signInPasskey => 'Zaloguj się kluczem dostępu';

  @override
  String get signInPasskeyFailed => 'Logowanie kluczem dostępu się nie udało.';

  @override
  String get signInPasskeyNone => 'Na tym telefonie nie znaleziono klucza dostępu dla tej centrali.';

  @override
  String signInPresetServer(String host) {
    return 'Administrator ustawił ten serwer: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Zaloguj się przez $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'Logowanie przez $name nie zostało dokończone.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Ta centrala nie może jeszcze zalogować aplikacji przez $name. Zaloguj się hasłem albo zapytaj administratora.';
  }

  @override
  String get signInRecoverySaved => 'Zapisałem je';

  @override
  String get signInRecoveryText =>
      'Każdy kod zaloguje cię raz, jeśli zgubisz ten telefon. Przechowuj je w bezpiecznym miejscu. Widzisz je tylko teraz.';

  @override
  String get signInRecoveryTitle => 'Zapisz kody odzyskiwania';

  @override
  String get signInScanQr => 'Zeskanuj kod QR';

  @override
  String get signInSessionAfterCall => 'Twoja sesja się zakończyła. Zaloguj się ponownie po tej rozmowie.';

  @override
  String get signInSessionEnded => 'Twoja sesja zakończyła się na serwerze, więc musisz zalogować się ponownie.';

  @override
  String get signInSessionMigrated => 'Aplikacja zaktualizowała sposób logowania, więc musisz zalogować się ponownie.';

  @override
  String get signInSessionNotSaved =>
      'Nie udało się zapisać nowego logowania na tym urządzeniu. Odblokuj urządzenie lub jego pęk kluczy, sprawdź pamięć, a potem zaloguj się ponownie.';

  @override
  String get signInSessionReused =>
      'Użyto starszej kopii tego logowania, więc ze względów bezpieczeństwa zostało zakończone. Zaloguj się ponownie i sprawdź w Sesjach, czy nie ma urządzeń, których nie znasz.';

  @override
  String get signInSessionUnknown => 'Ta centrala nie zna już tego logowania. Zaloguj się ponownie.';

  @override
  String get signInSetupNewPassword => 'Nowe hasło';

  @override
  String get signInSetupPasskey => 'Użyj klucza dostępu na tym telefonie';

  @override
  String get signInSetupPasswordMismatch => 'Hasła się różnią.';

  @override
  String get signInSetupRepeatPassword => 'Powtórz hasło';

  @override
  String get signInSetupSavePassword => 'Zapisz hasło';

  @override
  String get signInSetupText =>
      'Od teraz logujesz się w ten sposób. Nikt inny tego nie pozna, także twój administrator.';

  @override
  String get signInSetupTitle => 'Wybierz, jak będziesz się logować';

  @override
  String signInTitle(String name) {
    return 'Zaloguj się do $name';
  }

  @override
  String get signInUseAppCode => 'Użyj kodu z aplikacji';

  @override
  String get signInUseRecovery => 'Użyj kodu odzyskiwania';

  @override
  String get signOut => 'Wyloguj się';

  @override
  String get speaker => 'Głośnik';

  @override
  String get speechMakeTranscript => 'Transkrybuj';

  @override
  String get speechMakeTranscriptAgain => 'Transkrybuj ponownie';

  @override
  String get speechSummaryPending => 'Podsumowanie jest pisane.';

  @override
  String get speechSummaryTitle => 'Podsumowanie';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Brak transkrypcji: $reason';
  }

  @override
  String get speechTranscriptPending => 'Transkrypcja jest tworzona.';

  @override
  String get speechTranscriptSilent => 'Nikt w nim nie mówił.';

  @override
  String get speechTranscriptTitle => 'Transkrypcja';

  @override
  String get statusActive => 'Aktywne';

  @override
  String get statusAvailable => 'Dostępny';

  @override
  String get statusAvailableDetail => 'Połączenia dzwonią na wszystkich twoich urządzeniach';

  @override
  String get statusAway => 'Nieobecny';

  @override
  String get statusAwayDetail => 'Połączenia nadal dzwonią, zespół widzi, że cię nie ma';

  @override
  String statusChange(String status) {
    return 'Twój status: $status. Zmień status';
  }

  @override
  String get statusClear => 'Wyczyść status';

  @override
  String get statusCustomTime => 'Wybierz godzinę';

  @override
  String get statusDnd => 'Nie przeszkadzać';

  @override
  String get statusDndDetail => 'Połączenia trafiają na pocztę głosową';

  @override
  String get statusDuration1h => '1 godzina';

  @override
  String get statusDuration2h => '2 godziny';

  @override
  String get statusDuration30m => '30 minut';

  @override
  String get statusDuration4h => '4 godziny';

  @override
  String get statusDuration8h => '8 godzin';

  @override
  String get statusNoRingDetail => 'Połączenia nie dzwonią na twoich urządzeniach';

  @override
  String get statusRevertTo => 'Potem wróć do';

  @override
  String get statusSave => 'Zapisz';

  @override
  String get statusTitle => 'Twój status';

  @override
  String statusUntilShort(String time) {
    return 'do $time';
  }

  @override
  String get stayChannel => 'Połączenie';

  @override
  String get stayConnecting => 'Łączenie';

  @override
  String stayMissed(String time) {
    return 'NeoPBX był zatrzymany. Połączenia nie dzwoniły od $time.';
  }

  @override
  String get stayOffline => 'Połączenia teraz nie dzwonią';

  @override
  String get stayOpenAgain => 'Otwórz NeoPBX, aby połączyć ponownie.';

  @override
  String get stayReady => 'Gotowe na połączenia';

  @override
  String get staySetting => 'Pozostań w łączności dla połączeń';

  @override
  String get staySettingText =>
      'Ta aplikacja nie ma usługi push, więc pozostaje połączona, aby dzwonić także po zamknięciu. To zużywa baterię.';

  @override
  String staySystemsAway(String names) {
    return 'Brak połączenia z $names';
  }

  @override
  String get stepUpCode => 'Kod z twojej aplikacji';

  @override
  String get stepUpCodeHint => 'Albo jeden z twoich kodów odzyskiwania.';

  @override
  String get stepUpCodeRequired => 'Wpisz kod.';

  @override
  String get stepUpConfirm => 'Potwierdź';

  @override
  String get stepUpFailed => 'Hasło lub kod jest błędne.';

  @override
  String get stepUpMessage => 'Ta zmiana wymaga ponownie twojego hasła.';

  @override
  String get stepUpPasskey => 'Użyj klucza dostępu';

  @override
  String get stepUpPasskeyFailed => 'To się nie udało. Klucz bezpieczeństwa bez PIN-u potrzebuje też hasła.';

  @override
  String get stepUpPassword => 'Twoje hasło';

  @override
  String get stepUpPasswordRequired => 'Wpisz hasło.';

  @override
  String stepUpProvider(String name) {
    return 'Potwierdź u $name, że to ty. Otworzy się to w przeglądarce, a potem wrócisz do aplikacji.';
  }

  @override
  String get stepUpProviderContinue => 'Dalej';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Żadna przeglądarka na tym urządzeniu nie mogła otworzyć $name. Zainstaluj lub włącz przeglądarkę i spróbuj ponownie.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name potwierdził, że to ty, ale nie podał, kiedy się zalogowałeś, więc NeoPBX nie może tego przyjąć. Administrator musi sprawić, by $name wysyłał czas logowania.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name nie poprosił cię o ponowne zalogowanie, więc nie mógł potwierdzić, że to ty. Wyloguj się z $name, zaloguj się tam ponownie i spróbuj jeszcze raz.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Zalogowano cię do $name jako kogoś innego. Zaloguj się tam na swoje konto i spróbuj ponownie.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name nie potwierdził, że to ty. Logowanie tam zostało anulowane lub odrzucone.';
  }

  @override
  String get stepUpProviderSignedOut =>
      'W międzyczasie zostałeś wylogowany. Zaloguj się ponownie i wprowadź zmianę jeszcze raz.';

  @override
  String get stepUpProviderTooLate => 'Potwierdzenie trwało zbyt długo. Spróbuj ponownie.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name jest teraz niedostępny. Spróbuj ponownie za chwilę.';
  }

  @override
  String get stepUpTitle => 'Potwierdź, że to ty';

  @override
  String get stop => 'Zatrzymaj';

  @override
  String get systemsAdd => 'Dodaj centralę telefoniczną';

  @override
  String systemsDetail(String name, String number) {
    return '$name, numer wewnętrzny $number';
  }

  @override
  String get systemsHeading => 'Centrale telefoniczne';

  @override
  String get systemsSignedOut => 'Wylogowano';

  @override
  String get systemsTitle => 'Centrala telefoniczna';

  @override
  String get tabsChat => 'Czat';

  @override
  String get tabsContacts => 'Kontakty';

  @override
  String get tabsFax => 'Faks';

  @override
  String get tabsRecent => 'Ostatnie';

  @override
  String tabsRecentCount(String count) {
    return 'Ostatnie ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Ostatnie, $count nieodebranych';
  }

  @override
  String get tabsTeam => 'Zespół';

  @override
  String get tabsVoicemail => 'Poczta głosowa';

  @override
  String get teamAllDepartments => 'Wszystkie działy';

  @override
  String get teamChatAction => 'Czat';

  @override
  String get teamDepartment => 'Dział';

  @override
  String get teamEmptyText => 'Tu pojawiają się twoi współpracownicy i ich status.';

  @override
  String get teamEmptyTitle => 'Brak współpracowników do pokazania';

  @override
  String get teamEveryone => 'Wszyscy';

  @override
  String teamExtensionLine(String number) {
    return 'Numer wewnętrzny $number';
  }

  @override
  String get teamFavourite => 'Ulubiony';

  @override
  String get teamFavouriteFailed => 'Nie udało się zapisać ulubionego. Spróbuj ponownie.';

  @override
  String get teamFavourites => 'Ulubione';

  @override
  String get teamFavouritesOnly => 'Pokaż tylko ulubionych';

  @override
  String get teamLoadFailed => 'Nie udało się wczytać współpracowników.';

  @override
  String get teamNobodyMatches => 'Nikt w zespole nie pasuje.';

  @override
  String get teamNumbers => 'Numery';

  @override
  String get teamPresenceOffline => 'Offline';

  @override
  String get teamPresenceOnCall => 'W rozmowie';

  @override
  String get teamPresenceOnHold => 'Zawieszony';

  @override
  String get teamPresenceRinging => 'Dzwoni';

  @override
  String get teamQueueBreak => 'Na przerwie';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, nikt nie czeka';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count oczekuje';
  }

  @override
  String get teamSearch => 'Szukaj w zespole';

  @override
  String get teamStatusCustom1 => 'Obiad';

  @override
  String get teamStatusCustom2 => 'Podróż służbowa';

  @override
  String get teamStatusNote => 'Status';

  @override
  String get themeDark => 'Ciemny';

  @override
  String get themeLight => 'Jasny';

  @override
  String get today => 'Dziś';

  @override
  String get undo => 'Cofnij';

  @override
  String get updateAllow => 'Android zapyta raz, czy NeoPBX może instalować własne aktualizacje.';

  @override
  String get updateAllowButton => 'Zezwól';

  @override
  String get updateBlocked => 'Ten telefon nie pozwala na aktualizację. Zapytaj administratora.';

  @override
  String get updateBusy => 'Nie podczas rozmowy ani wysyłania faksu. Spróbuj potem ponownie.';

  @override
  String get updateByAdmin => 'Tę aplikację aktualizuje twój administrator.';

  @override
  String updateDeveloper(String version) {
    return 'Android nie przyjął wersji $version: Google nie zna jeszcze jej dewelopera. Takie aplikacje można dopuścić w opcjach programisty telefonu.';
  }

  @override
  String get updateInstall => 'Aktualizuj';

  @override
  String get updateInstallText =>
      'NeoPBX zamknie się na chwilę. Połączenia zaraz potem znów dzwonią, także zanim otworzysz aplikację.';

  @override
  String get updateLook => 'Szukaj aktualizacji';

  @override
  String get updateLooking => 'Szukanie aktualizacji…';

  @override
  String get updateNetwork =>
      'Android nie mógł sprawdzić aktualizacji. Połącz telefon z internetem i spróbuj ponownie.';

  @override
  String get updateNoPackage => 'Nowa wersja nie ma pakietu dla tego urządzenia.';

  @override
  String get updateNoSpace => 'W telefonie brakuje miejsca na aktualizację.';

  @override
  String get updateOtherApp => 'Aplikacja, która zainstalowała NeoPBX, także go aktualizuje.';

  @override
  String get updateOwnBuild => 'Ta kopia nie pochodzi od NeoPBX, więc nie dostaje od niego aktualizacji.';

  @override
  String updateReady(String version) {
    return 'Wersja $version jest gotowa.';
  }

  @override
  String get updateTitle => 'Aktualizacje';

  @override
  String get updateUpToDate => 'NeoPBX jest aktualny.';

  @override
  String updateWaitsWifi(String version) {
    return 'Wyszła wersja $version. Pobierze się, gdy telefon będzie w sieci Wi-Fi.';
  }

  @override
  String get updateWifiOnly => 'Pobieraj tylko przez Wi-Fi';

  @override
  String get username => 'Nazwa użytkownika';

  @override
  String get voicemailAccessDenied => 'Nie masz uprawnień do przeglądania ani zmiany tej skrzynki.';

  @override
  String get voicemailActionFailed => 'Nie udało się. Spróbuj ponownie.';

  @override
  String get voicemailActiveGreeting => 'Aktywne powitanie';

  @override
  String get voicemailAudioFailed => 'Nie udało się odtworzyć nagrania. Spróbuj ponownie.';

  @override
  String get voicemailAudioOutput => 'Wyjście dźwięku';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Wyjście dźwięku: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Wyłączona: dzwoniący nie mogą zostawiać wiadomości';

  @override
  String get voicemailBoxPicker => 'Skrzynka';

  @override
  String get voicemailCallBack => 'Oddzwoń';

  @override
  String get voicemailChatUnavailable => 'Nie udało się otworzyć czatu z tą osobą.';

  @override
  String get voicemailColCaller => 'Dzwoniący';

  @override
  String get voicemailColLength => 'Długość';

  @override
  String get voicemailColReceived => 'Odebrano';

  @override
  String get voicemailDelete => 'Usuń wiadomość';

  @override
  String get voicemailDeletedDone => 'Wiadomość została usunięta.';

  @override
  String get voicemailDeliveryAttach => 'E-mail z nagraniem';

  @override
  String get voicemailDeliveryAttachDelete => 'E-mail z nagraniem, potem usunięcie';

  @override
  String get voicemailDeliveryNone => 'Bez e-maila';

  @override
  String get voicemailDeliveryNotify => 'E-mail z linkiem';

  @override
  String get voicemailEarpiece => 'Słuchawka';

  @override
  String get voicemailEmptyFiltered => 'Żadna wiadomość nie pasuje do filtra.';

  @override
  String get voicemailEmptyText => 'Tu pojawiają się wiadomości dla ciebie i skrzynek, których możesz słuchać.';

  @override
  String get voicemailEmptyTitle => 'Brak wiadomości';

  @override
  String get voicemailFilterAll => 'Wszystkie';

  @override
  String get voicemailFilterHeard => 'Odsłuchane';

  @override
  String get voicemailFilterNew => 'Nowe';

  @override
  String get voicemailForward => 'Przekaż';

  @override
  String get voicemailForwardHint => 'Skrzynka dostaje kopię; ta zachowuje wiadomość.';

  @override
  String get voicemailForwardPick => 'Wybierz skrzynkę';

  @override
  String get voicemailForwardTitle => 'Przekaż wiadomość';

  @override
  String voicemailForwardedDone(String box) {
    return 'Kopia trafiła do $box.';
  }

  @override
  String get voicemailGreetingBusy => 'W trakcie rozmowy';

  @override
  String get voicemailGreetingBusyHint => 'Odtwarzane, gdy prowadzisz inną rozmowę.';

  @override
  String get voicemailGreetingByPhone => 'Nagrane przez telefon';

  @override
  String get voicemailGreetingDefault => 'Komunikat domyślny';

  @override
  String get voicemailGreetingDelete => 'Usuń powitanie';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Usunąć powitanie $greeting? Znowu będzie odtwarzany komunikat domyślny.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Usunąć to powitanie?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'Powitanie $greeting zostało usunięte.';
  }

  @override
  String get voicemailGreetingName => 'Twoje imię';

  @override
  String get voicemailGreetingNameHint => 'Wypowiadane w komunikacie domyślnym zamiast numeru.';

  @override
  String get voicemailGreetingRecordedState => 'Nagrane';

  @override
  String get voicemailGreetingTemporary => 'Tymczasowe';

  @override
  String get voicemailGreetingTemporaryHint =>
      'Odtwarzane zamiast pozostałych, dopóki jest włączone, na przykład w czasie urlopu.';

  @override
  String get voicemailGreetingUnavailable => 'Niedostępny';

  @override
  String get voicemailGreetingUnavailableHint => 'Odtwarzane, gdy nikt nie odbiera lub żaden telefon nie jest online.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'Powitanie $greeting zostało zapisane.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Przesłane';

  @override
  String get voicemailGreetingsFailed => 'Nie udało się wczytać powitań.';

  @override
  String get voicemailGroupAdmin => 'Skrzynka';

  @override
  String get voicemailGroupMenu => 'Menu dostępowe';

  @override
  String get voicemailGroupMenuDesc =>
      'Wybierz *97 na telefonie albo zadzwoń z zewnątrz i podaj skrzynkę oraz jej PIN.';

  @override
  String get voicemailGroupTemporary => 'Powitanie tymczasowe';

  @override
  String get voicemailHeadphones => 'Słuchawki';

  @override
  String get voicemailLanguageDe => 'Niemiecki';

  @override
  String get voicemailLanguageDefault => 'Jak dział';

  @override
  String get voicemailLanguageEn => 'Angielski';

  @override
  String get voicemailListFailed => 'Nie udało się wczytać wiadomości.';

  @override
  String get voicemailListen => 'Odsłuchaj';

  @override
  String get voicemailLoadFailed => 'Nie udało się wczytać twoich skrzynek.';

  @override
  String get voicemailLoadMore => 'Pokaż więcej';

  @override
  String get voicemailLockedUntil => 'Zablokowana po błędnych PIN-ach do';

  @override
  String get voicemailMailAddressInvalid => 'Wpisz prawidłowy adres e-mail lub zostaw pole puste.';

  @override
  String get voicemailMarkHeard => 'Oznacz jako odsłuchaną';

  @override
  String get voicemailMarkNew => 'Oznacz jako nową';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX potrzebuje mikrofonu, aby nagrać powitanie. Włącz mikrofon dla NeoPBX w ustawieniach telefonu i spróbuj ponownie.';

  @override
  String voicemailNewCount(String count) {
    return '$count nowe';
  }

  @override
  String get voicemailNoBox => 'Twoje konto nie ma numeru wewnętrznego, więc nie ma skrzynki.';

  @override
  String get voicemailNoForwardTargets => 'Brak innej skrzynki dostępnej do przekazania.';

  @override
  String get voicemailPause => 'Wstrzymaj';

  @override
  String get voicemailPinAgain => 'Ten sam PIN jeszcze raz';

  @override
  String get voicemailPinChange => 'Zmień PIN…';

  @override
  String get voicemailPinChoose => 'Wybierz PIN…';

  @override
  String get voicemailPinInvalid => 'Wpisz od 4 do 12 cyfr.';

  @override
  String get voicemailPinMismatch => 'Oba PIN-y nie są takie same.';

  @override
  String get voicemailPinNew => 'Nowy PIN';

  @override
  String get voicemailPinRules =>
      'Tylko cyfry, co najmniej cztery. Powtórzone cyfry, ciągi typu 1234 i numer wewnętrzny są odrzucane.';

  @override
  String get voicemailPinSave => 'Zapisz PIN';

  @override
  String get voicemailPinSaved => 'PIN został zapisany.';

  @override
  String get voicemailPinSetHelp => 'Skrzynka ma PIN.';

  @override
  String get voicemailPinUnsetHelp => 'Bez PIN-u skrzynka otwiera się tylko z jej własnych telefonów.';

  @override
  String get voicemailPlay => 'Odtwórz';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Prędkość odtwarzania: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Nagraj ponownie';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'Nagraj $greeting';
  }

  @override
  String get voicemailRecording => 'Nagrywanie';

  @override
  String get voicemailScrubPosition => 'Pozycja w wiadomości';

  @override
  String get voicemailSelectMessage => 'Wybierz wiadomość, aby odsłuchać i przeczytać transkrypcję.';

  @override
  String get voicemailSetDelivery => 'E-mail o nowych wiadomościach';

  @override
  String get voicemailSetDeliveryHelp => 'Trafia na adres poniżej, a w przeciwnym razie na adres konta.';

  @override
  String get voicemailSetEnabled => 'Dzwoniący mogą zostawiać wiadomości';

  @override
  String get voicemailSetEnabledHelp =>
      'Wyłączone: nikt nie dociera do skrzynki, a lampka wiadomości pozostaje zgaszona.';

  @override
  String get voicemailSetLanguage => 'Język komunikatów';

  @override
  String get voicemailSetLanguageHelp => 'Co słyszą dzwoniący i menu dostępowe.';

  @override
  String get voicemailSetLocked => 'Blokada';

  @override
  String get voicemailSetMailAddress => 'Adres e-mail';

  @override
  String get voicemailSetMailAddressHelp => 'Puste: adres twojego konta.';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => 'Mów, kto dzwonił, przed wiadomością';

  @override
  String get voicemailSetPlayReceivedAt => 'Mów, kiedy przyszła wiadomość';

  @override
  String get voicemailSetSkipPin => 'Bez PIN-u z moich telefonów';

  @override
  String get voicemailSetSkipPinHelp => '*97 na jednym z twoich urządzeń od razu otwiera skrzynkę.';

  @override
  String get voicemailSetTakeUnanswered => 'Przyjmuj nieodebrane połączenia';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Gdy żadna reguła przekierowania nie przejmie połączenia nieodebranego, zajętego lub bez telefonu, trafia ono tutaj.';

  @override
  String get voicemailSetTemporary => 'Odtwarzaj powitanie tymczasowe';

  @override
  String get voicemailSetTemporaryHelp => 'Dzwoniący słyszą je zamiast pozostałych powitań.';

  @override
  String get voicemailSetTemporaryMissing => 'Najpierw nagraj lub prześlij powitanie tymczasowe.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'Ustawienia skrzynki zostały w międzyczasie zmienione. Widzisz teraz aktualny stan; wprowadź swoją zmianę ponownie.';

  @override
  String get voicemailSettingsSaved => 'Zapisano ustawienia skrzynki.';

  @override
  String get voicemailStateHeard => 'Odsłuchana';

  @override
  String get voicemailStateNew => 'Nowa';

  @override
  String get voicemailTabGreetings => 'Powitania';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Poczta głosowa, $count nowe';
  }

  @override
  String get voicemailTabSettings => 'Ustawienia';

  @override
  String get voicemailUnknownCaller => 'Nieznany dzwoniący';

  @override
  String get voicemailUnlock => 'Zakończ blokadę';

  @override
  String get voicemailUnlocked => 'Blokada została zakończona.';

  @override
  String get yesterday => 'Wczoraj';
}
