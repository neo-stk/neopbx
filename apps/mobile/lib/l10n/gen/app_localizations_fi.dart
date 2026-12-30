// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Finnish (`fi`).
class AppLocalizationsFi extends AppLocalizations {
  AppLocalizationsFi([String locale = 'fi']) : super(locale);

  @override
  String get addAddress => 'Osoite';

  @override
  String get addChecking => 'Osoitetta tarkistetaan';

  @override
  String get addErrorAppTooOld => 'Sovellus on liian vanha puhelinjärjestelmälle. Päivitä sovellus ja yritä uudelleen.';

  @override
  String get addErrorCertificate => 'Tämän osoitteen varmenne ei ole kelvollinen, joten sovellus ei muodosta yhteyttä.';

  @override
  String get addErrorEmpty => 'Kirjoita ensin osoite.';

  @override
  String get addErrorHttp => 'Sovellus muodostaa yhteyden vain https:n kautta.';

  @override
  String get addErrorInvalid => 'Tämä ei ole osoite. Kirjoita se muodossa pbx.example.com.';

  @override
  String get addErrorNetwork => 'Osoitteeseen ei saada yhteyttä. Tarkista osoite ja yhteys.';

  @override
  String get addErrorNotNeopbx => 'Tässä osoitteessa ei vastaa NeoPBX.';

  @override
  String get addErrorServerTooOld =>
      'Puhelinjärjestelmä on liian vanha sovellukselle. Pyydä ylläpitäjää päivittämään se.';

  @override
  String get addText => 'Kirjoita puhelinjärjestelmäsi osoite. Ylläpitäjäsi voi kertoa sen.';

  @override
  String get answer => 'Vastaa';

  @override
  String get askFirst => 'Kysy ensin';

  @override
  String get audio => 'Ääni';

  @override
  String get backToCall => 'Takaisin puheluun';

  @override
  String get barSettings => 'Asetukset';

  @override
  String barSystem(String name) {
    return 'Puhelinjärjestelmä: $name. Vaihda';
  }

  @override
  String get call => 'Soita';

  @override
  String get callActionNotSent => 'Se ei mennyt läpi. Palvelimeen ei saada yhteyttä.';

  @override
  String callAddBusy(String name) {
    return '$name on varattu';
  }

  @override
  String callAddDeclined(String name) {
    return '$name hylkäsi';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name ei vastannut';
  }

  @override
  String get callAddNow => 'Lisää puheluun';

  @override
  String get callAddPerson => 'Lisää henkilö';

  @override
  String callAddRinging(String name) {
    return 'Hälyttää: $name…';
  }

  @override
  String get callAddTitle => 'Lisää henkilö puheluun';

  @override
  String callAddUnavailable(String name) {
    return '$name ei ole tavoitettavissa';
  }

  @override
  String callAnd(String first, String second) {
    return '$first ja $second';
  }

  @override
  String get callControls => 'Puhelun painikkeet';

  @override
  String callDoorCamera(String name) {
    return 'Kamera: $name';
  }

  @override
  String get callDoorNotOpened => 'Ovea ei voitu avata. Yritä uudelleen.';

  @override
  String get callDoorOpen => 'Avaa ovi';

  @override
  String get callDoorOpened => 'Ovi avattu';

  @override
  String callElsewhereOnDevice(String device) {
    return 'Puhelu laitteessa $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'Puhelua ei voitu ottaa. Se jää laitteeseen $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Ota tähän';

  @override
  String get callElsewhereTaking => 'Otetaan puhelua…';

  @override
  String get callEmergencyMayNotBeOut =>
      'Hätäpuhelu ei ehkä lähtenyt. Käytä toista puhelinta, jos voit. Yritetään yhä.';

  @override
  String get callEmergencyNotPlaced => 'Hätäpuhelu ei lähtenyt. Käytä toista puhelinta.';

  @override
  String get callEmergencyOpen => 'Avaa puhelinsovellus';

  @override
  String get callEmergencyText =>
      'Hätänumerot soitetaan aina puhelimen omalla puhelinsovelluksella, ei koskaan NeoPBX:n kautta.';

  @override
  String get callEmergencyThroughPbx =>
      'Tässä laitteessa ei ole soittosovellusta, joten hätäpuhelu kulkee NeoPBX:n kautta.';

  @override
  String get callEmergencyTitle => 'Hätäpuhelu';

  @override
  String get callEmergencyUsePhone => 'Hätäpuhelu ei ole vielä lähtenyt. Käytä toista puhelinta, jos voit.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Odotetaan yhteyttä, $seconds s jäljellä';
  }

  @override
  String get callEndAnsweredElsewhere => 'Vastattu toisella laitteella.';

  @override
  String get callEndBusy => 'Linja oli varattu.';

  @override
  String get callEndDeclined => 'Puhelu hylättiin.';

  @override
  String get callEndFailed => 'Puhelu epäonnistui.';

  @override
  String get callEndLocal => 'Lopetit puhelun.';

  @override
  String get callEndMicrophone => 'Puheluun tarvitaan mikrofoni.';

  @override
  String get callEndMoved => 'Siirretty toiseen laitteeseen';

  @override
  String get callEndNetwork => 'Yhteys katkesi.';

  @override
  String get callEndNoAnswer => 'Kukaan ei vastannut.';

  @override
  String get callEndNotFound => 'Tätä numeroa ei ole.';

  @override
  String get callEndRemote => 'Toinen osapuoli katkaisi puhelun.';

  @override
  String get callEndTransferred => 'Puhelu siirrettiin.';

  @override
  String get callEndUnavailable => 'Ketään ei tavoitettu.';

  @override
  String get callErrorDeviceLimit =>
      'Käytät jo niin monta laitetta kuin saat. Poista yksi asetusten kohdassa Omat laitteet.';

  @override
  String get callErrorNetwork => 'Palvelimeen ei saada yhteyttä.';

  @override
  String get callErrorNoExtension => 'Tililläsi ei ole vielä alanumeroa. Pyydä sellainen ylläpitäjältä.';

  @override
  String get callErrorRegistrationRefused => 'Puhelinvaihde hylkäsi kirjautumisen.';

  @override
  String get callErrorSignedOut => 'Sinut kirjattiin ulos. Kirjaudu uudelleen vastaanottaaksesi puheluita.';

  @override
  String callFaxIn(String box) {
    return 'Saapuva faksi, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Lähtevä faksi, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Sivu $page';
  }

  @override
  String get callFaxTaken => 'Faksi menee faksilaatikkoosi.';

  @override
  String get callFindColleague => 'Etsi kollega';

  @override
  String get callHandOver => 'Yhdistä';

  @override
  String callHandOverTo(String name, String target) {
    return 'Yhdistä $name ja $target';
  }

  @override
  String get callHangUp => 'Lopeta puhelu';

  @override
  String get callHangupDropped =>
      'Puhelu lopetettu täällä, mutta lopetus ei tavoittanut palvelinta: toinen osapuoli voi olla yhä linjalla.';

  @override
  String get callHangupNotSent =>
      'Puhelu lopetettu täällä, mutta toinen osapuoli voi olla yhä linjalla. Lopetus lähetetään heti, kun palvelin on taas tavoitettavissa.';

  @override
  String get callHangupSent => 'Puhelun lopetus tavoitti palvelimen.';

  @override
  String get callHereNow => 'Tämä puhelu on nyt täällä';

  @override
  String get callHoldAnswer => 'Pito ja vastaa';

  @override
  String callIncomingFrom(String name) {
    return 'Saapuva puhelu: $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Saapuva: $line';
  }

  @override
  String get callJoin => 'Yhdistä';

  @override
  String get callKeyOffOnHold => 'Toimii, kun jatkat puhelua';

  @override
  String get callKeyOffReconnecting => 'Toimii taas, kun puhelu palaa';

  @override
  String get callKeyOffTwoCalls => 'Toimii yhdellä puhelulla: yhdistä tai lopeta toinen ensin';

  @override
  String get callKeyOffUntilAnswered => 'Toimii, kun puheluun on vastattu';

  @override
  String get callKeyUnconfirmed => 'Näppäinpainallus ei ehkä välittynyt perille.';

  @override
  String callMicChanged(String name) {
    return 'Mikrofoni vaihdettu: $name';
  }

  @override
  String get callMicChangedUnnamed => 'Mikrofoni vaihdettu tietokoneen oletukseen';

  @override
  String get callMicMissing => 'Mikrofonisi on pois päältä: toinen osapuoli ei kuule sinua.';

  @override
  String get callMicOpen => 'Avaa puhelimen asetukset';

  @override
  String get callMicText =>
      'NeoPBX tarvitsee mikrofonin puheluiden soittamiseen ja vastaanottamiseen. Ota NeoPBX:n Mikrofoni käyttöön puhelimen asetuksista ja palaa sitten.';

  @override
  String get callMicTitle => 'Salli mikrofoni';

  @override
  String get callMicTurnOn => 'Ota mikrofoni käyttöön';

  @override
  String get callMove => 'Siirrä tämä puhelu';

  @override
  String get callMoveBack => 'Siirrä takaisin tähän puhelimeen';

  @override
  String get callMoveCall => 'Siirrä puhelu';

  @override
  String callMoveDone(String device) {
    return 'Puhelu siirtyi laitteeseen $device.';
  }

  @override
  String get callMoveFailed => 'Puhelu ei voinut siirtyä. Se jää tähän.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device on varattu. Puhelu jää tähän.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device hylkäsi. Puhelu jää tähän.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device ei vastannut. Puhelu jää tähän.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Kukaan ei painanut 1 laitteessa $device. Puhelu jää tähän.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device ei ole tavoitettavissa. Puhelu jää tähän.';
  }

  @override
  String get callMoveMobile => 'Oma matkapuhelin';

  @override
  String get callMoveNone => 'Mikään muista laitteistasi ei ole yhteydessä.';

  @override
  String callMoveRinging(String device) {
    return 'Soi laitteessa $device…';
  }

  @override
  String get callNoise => 'Kohinanvaimennus';

  @override
  String callNowOn(String device) {
    return 'Nyt laitteella $device';
  }

  @override
  String callOnHold(String time) {
    return 'Pidossa $time';
  }

  @override
  String get callPermAllow => 'Salli';

  @override
  String get callPermBluetoothReason => 'NeoPBX tarvitsee Bluetooth-oikeuden ohjatakseen puhelut kuulokkeisiin.';

  @override
  String get callPermMicReason => 'NeoPBX tarvitsee mikrofonin, jotta toinen osapuoli kuulee sinut.';

  @override
  String get callPermNotificationsReason =>
      'NeoPBX tarvitsee ilmoitukset, jotta näet saapuvat puhelut lukitulla näytöllä.';

  @override
  String get callQualityFair => 'Kohtalainen yhteys';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Huono yhteys';

  @override
  String get callQualityReasonJitter => 'vaihteleva viive (jitter)';

  @override
  String get callQualityReasonLatency => 'pitkä viive';

  @override
  String get callQualityReasonNoAudio => 'ääntä ei tule';

  @override
  String get callQualityReasonPacketLoss => 'paljon pakettihäviötä';

  @override
  String callReconnecting(String seconds) {
    return 'Yhdistetään uudelleen, $seconds s';
  }

  @override
  String get callReply => 'Vastaa viestillä';

  @override
  String get callReplyBusy => 'Olen toisessa puhelussa. Jätä viesti.';

  @override
  String get callReplyChat => 'Voitko lähettää minulle chat-viestin?';

  @override
  String get callReplyLater => 'Soitan sinulle takaisin muutaman minuutin päästä.';

  @override
  String get callReplyOwn => 'Tai kirjoita oma';

  @override
  String get callReplySend => 'Lähetä ja hylkää';

  @override
  String callReplyTitle(String name) {
    return 'Vastaa: $name';
  }

  @override
  String get callResume => 'Jatka';

  @override
  String get callRouteCar => 'Auton ääni';

  @override
  String get callRouteWired => 'Langalliset kuulokkeet';

  @override
  String get callSecondCall => 'Toinen puhelu';

  @override
  String get callSendNow => 'Siirrä nyt';

  @override
  String get callSendVoicemail => 'Lähetä vastaajaan';

  @override
  String get callStateConnecting => 'Yhdistetään';

  @override
  String get callStateDialing => 'Soitetaan';

  @override
  String get callStateRemoteHeld => 'Toinen osapuoli asetti pitoon';

  @override
  String get callStateRingingOut => 'Hälyttää';

  @override
  String get callSwap => 'Vaihda';

  @override
  String get callSystemInCall => 'Puhelu käynnissä';

  @override
  String get callSystemIncoming => 'Saapuva puhelu';

  @override
  String get callSystemIncomingVideo => 'Saapuva videopuhelu';

  @override
  String get callSystemMuted => 'Mykistetty';

  @override
  String get callSystemOnHold => 'Pidossa';

  @override
  String get callSystemOnHoldMuted => 'Pidossa, mykistetty';

  @override
  String get callTakeFax => 'Ota vastaan faksina';

  @override
  String get callTonesSent => 'Lähetetyt äänet';

  @override
  String get callTransfer => 'Siirrä';

  @override
  String callTransferDone(String name, String target) {
    return '$name on nyt yhteydessä: $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'Siirretään $name → $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Siirrä: $name';
  }

  @override
  String get callVideo => 'Video';

  @override
  String get callWeak => 'Heikko yhteys';

  @override
  String get callWeakDelay => 'Heikko yhteys: äänesi tulee perille myöhässä';

  @override
  String get callWeakNote => 'Heikko yhteys: verkkosi menettää ääntä';

  @override
  String callWith(String name) {
    return 'Puhelu: $name';
  }

  @override
  String get cancel => 'Peruuta';

  @override
  String get carAddPerson => 'Lisää joku';

  @override
  String get carAddTo => 'Lisää puheluun';

  @override
  String get carAnswer => 'Vastaa';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Vapaa';

  @override
  String get carAway => 'Poissa';

  @override
  String get carCall => 'Soita';

  @override
  String get carCallBack => 'Soita takaisin';

  @override
  String carCalledLine(String line) {
    return 'Soitti numeroon $line';
  }

  @override
  String get carCalling => 'Soitetaan';

  @override
  String get carContacts => 'Yhteystiedot';

  @override
  String get carDecline => 'Hylkää';

  @override
  String get carDelete => 'Poista';

  @override
  String get carDiscordChannels => 'Discord-kanavat';

  @override
  String get carDoNotDisturb => 'Älä häiritse';

  @override
  String get carEmptyRoom => 'Huoneessa ei ole ketään';

  @override
  String get carFavourites => 'Suosikit';

  @override
  String get carHangUp => 'Lopeta puhelu';

  @override
  String carHeldCall(String name) {
    return '$name, pidossa';
  }

  @override
  String get carHold => 'Aseta pitoon';

  @override
  String get carInUse => 'Käytössä';

  @override
  String get carIncoming => 'Saapuvat';

  @override
  String get carIncomingCall => 'Saapuva puhelu';

  @override
  String get carLockedText => 'Avaa NeoPBX:n lukitus, kun olet pysäköinyt.';

  @override
  String get carLockedTitle => 'NeoPBX on lukittu';

  @override
  String get carLoggedIn => 'Kirjautunut';

  @override
  String get carLoggedOut => 'Kirjautunut ulos';

  @override
  String get carMarkHeard => 'Merkitse kuunnelluksi';

  @override
  String get carMarkNew => 'Merkitse uudeksi';

  @override
  String get carMeetingLocked => 'Lukittu';

  @override
  String get carMeetings => 'Kokoukset ja huoneet';

  @override
  String get carMicrophoneText => 'NeoPBX ei saa käyttää mikrofonia. Salli se asetuksista, kun olet pysäköinyt.';

  @override
  String get carMissed => 'Vastaamattomat';

  @override
  String get carMore => 'Lisää';

  @override
  String get carMute => 'Mykistä';

  @override
  String get carMuted => 'Mykistetty';

  @override
  String get carNeedsPin => 'Vaatii PIN-koodin';

  @override
  String get carNewMessage => 'Uusi';

  @override
  String get carNoCalls => 'Ei vielä puheluita';

  @override
  String get carNoColleagues => 'Ei kollegoita';

  @override
  String get carNoContacts => 'Ei yhteystietoja';

  @override
  String get carNoFavourites => 'Ei vielä suosikkeja';

  @override
  String get carNoMeetings => 'Ei kokouksia tänään';

  @override
  String get carNoNumber => 'Ei numeroa';

  @override
  String get carNoPhoneOnline => 'Ei puhelinta verkossa';

  @override
  String get carNoQueues => 'Et ole missään jonossa';

  @override
  String get carNoVoicemail => 'Ei vastaajaviestejä';

  @override
  String get carNotByPhone => 'Ei puhelimitse';

  @override
  String get carOffline => 'Ei yhteyttä';

  @override
  String get carOfflineText => 'Ei verkkoa. NeoPBX yhdistää uudelleen itse.';

  @override
  String get carOnCall => 'Puhelussa';

  @override
  String get carOnHold => 'Pidossa';

  @override
  String get carOtherCalls => 'Muut puhelut';

  @override
  String get carOutgoing => 'Lähtevät';

  @override
  String carPeopleInRoom(String count) {
    return '$count huoneessa';
  }

  @override
  String get carPhoneSystem => 'Puhelinjärjestelmä';

  @override
  String get carPlay => 'Toista';

  @override
  String get carQueues => 'Jonot';

  @override
  String get carRecent => 'Viimeisimmät';

  @override
  String get carReconnecting => 'Yhdistetään uudelleen';

  @override
  String get carResume => 'Jatka';

  @override
  String get carRinging => 'Soi';

  @override
  String get carRooms => 'Neuvotteluhuoneet';

  @override
  String get carRunningNow => 'Käynnissä nyt';

  @override
  String get carSignedOutText => 'Kirjaudu NeoPBX:ään, kun olet pysäköinyt.';

  @override
  String get carSignedOutTitle => 'Ei kirjautunut';

  @override
  String carStartsAt(String time) {
    return 'Alkaa klo $time';
  }

  @override
  String get carStatus => 'Tila';

  @override
  String get carStop => 'Pysäytä';

  @override
  String get carSwap => 'Vaihda';

  @override
  String get carTalking => 'Puhelussa';

  @override
  String get carTeam => 'Tiimi';

  @override
  String get carToday => 'Tänään';

  @override
  String get carTransfer => 'Siirrä';

  @override
  String get carTransferTo => 'Siirrä kohteeseen';

  @override
  String get carUnmute => 'Poista mykistys';

  @override
  String get carUnreachableText => 'Puhelinjärjestelmä ei vastaa. NeoPBX yrittää uudelleen itse.';

  @override
  String get carVoicemail => 'Vastaaja';

  @override
  String carWaiting(String count) {
    return '$count jonossa';
  }

  @override
  String get carYourRoom => 'Oma huoneesi';

  @override
  String get chatActionFailed => 'Toiminto ei onnistunut. Yritä uudelleen.';

  @override
  String get chatAddMember => 'Lisää';

  @override
  String get chatAddPeople => 'Lisää henkilöitä';

  @override
  String get chatAttach => 'Liitä tiedostoja';

  @override
  String get chatAttachedFiles => 'Liitetiedostot';

  @override
  String get chatBackToList => 'Takaisin keskusteluihin';

  @override
  String get chatCameraOff =>
      'Kamera on poistettu käytöstä NeoPBX:ltä. Ota Kamera käyttöön NeoPBX:lle puhelimen asetuksista ja yritä uudelleen.';

  @override
  String get chatCameraUnavailable => 'Tässä laitteessa ei ole kameraa.';

  @override
  String get chatCancelEdit => 'Lopeta muokkaus';

  @override
  String get chatCancelReply => 'Lopeta vastaaminen';

  @override
  String get chatChooseFile => 'Valitse tiedosto';

  @override
  String get chatChooseMembers => 'Valitse jäsenet';

  @override
  String get chatChoosePerson => 'Valitse henkilö';

  @override
  String get chatChoosePhoto => 'Valitse kuva';

  @override
  String get chatClose => 'Merkitse hoidetuksi';

  @override
  String get chatCloseText => 'Se poistuu avoimista luetteloista. Uusi viesti henkilöltä aloittaa uuden keskustelun.';

  @override
  String chatCloseTitle(String title) {
    return 'Merkitäänkö $title hoidetuksi?';
  }

  @override
  String get chatClosedDone => 'Keskustelu merkittiin hoidetuksi.';

  @override
  String get chatClosedNotice => 'Tämä keskustelu on merkitty hoidetuksi. Avaa se uudelleen vastataksesi.';

  @override
  String get chatContactOptedOut => 'Ei halua viestejä (STOP)';

  @override
  String get chatConversationActions => 'Keskustelun toiminnot';

  @override
  String get chatConversations => 'Keskustelut';

  @override
  String get chatCopied => 'Kopioitu leikepöydälle';

  @override
  String get chatCopy => 'Kopioi';

  @override
  String get chatDayToday => 'Tänään';

  @override
  String get chatDayYesterday => 'Eilen';

  @override
  String get chatDecline => 'Hylkää';

  @override
  String get chatDelete => 'Poista';

  @override
  String get chatDeleteMessage => 'Poista viesti';

  @override
  String get chatDeleteMessageText =>
      'Kaikki keskustelussa näkevät, että viesti poistettiin. Sen teksti ja tiedostot katoavat.';

  @override
  String get chatDeleteMessageTitle => 'Poistetaanko tämä viesti?';

  @override
  String get chatDeleteText => 'Kaikki keskustelun viestit ja tiedostot poistetaan kaikilta.';

  @override
  String chatDeleteTitle(String title) {
    return 'Poistetaanko $title?';
  }

  @override
  String get chatDeliveryDelivered => 'Toimitettu';

  @override
  String get chatDeliveryFailed => 'Ei toimitettu';

  @override
  String get chatDeliveryQueued => 'Odottaa lähetystä';

  @override
  String get chatDeliverySent => 'Lähetetty';

  @override
  String get chatDepartment => 'Osasto';

  @override
  String get chatDepartmentConversation => 'Kaikki osastolla';

  @override
  String chatDraftPrefix(String text) {
    return 'Luonnos: $text';
  }

  @override
  String get chatEdit => 'Muokkaa';

  @override
  String get chatEdited => 'muokattu';

  @override
  String get chatEditing => 'Muokataan viestiäsi';

  @override
  String get chatEmptyText => 'Chatit kollegoiden kanssa ja viestit ulkopuolelta näkyvät tässä.';

  @override
  String get chatEmptyTitle => 'Ei vielä keskusteluja';

  @override
  String get chatExtension => 'Alanumero';

  @override
  String get chatFileOpenFailed => 'Tiedostoa ei voitu avata.';

  @override
  String chatFileTooLarge(String max) {
    return 'Tiedosto on suurempi kuin $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Tämä tiedostotyyppi ei ole sallittu.';

  @override
  String chatFilesCount(String count) {
    return 'Tiedostot: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Enintään $max tiedostoa viestiä kohden.';
  }

  @override
  String get chatForbidden => 'Sinulla ei ole lupaa tähän.';

  @override
  String get chatGroupTitle => 'Ryhmän nimi';

  @override
  String get chatLeave => 'Poistu';

  @override
  String get chatLeaveText => 'Et enää näe ryhmää etkä sen viestejä.';

  @override
  String chatLeaveTitle(String title) {
    return 'Poistutaanko ryhmästä $title?';
  }

  @override
  String get chatLinkOpenFailed => 'Linkkiä ei voitu avata.';

  @override
  String get chatLoadFailed => 'Chatia ei voitu ladata.';

  @override
  String get chatLoadOlder => 'Lataa vanhemmat viestit';

  @override
  String get chatLoadingConversations => 'Ladataan keskusteluja.';

  @override
  String get chatLoadingMembers => 'Ladataan jäseniä.';

  @override
  String get chatLoadingMessages => 'Ladataan viestejä.';

  @override
  String get chatLoadingPeople => 'Ladataan henkilöitä.';

  @override
  String chatLost(String title) {
    return 'Et enää näe keskustelua $title.';
  }

  @override
  String get chatMakeAdmin => 'Tee ylläpitäjäksi';

  @override
  String get chatMakeMember => 'Tee jäseneksi';

  @override
  String get chatMakeOwner => 'Luovuta ryhmä';

  @override
  String chatMemberActions(String name) {
    return 'Toiminnot kohteelle $name';
  }

  @override
  String get chatMembers => 'Jäsenet';

  @override
  String chatMembersCount(String count) {
    return 'Jäsenet: $count';
  }

  @override
  String get chatMembersFailed => 'Jäseniä ei voitu ladata.';

  @override
  String chatMembersTitle(String title) {
    return 'Ryhmän $title jäsenet';
  }

  @override
  String get chatMessageActions => 'Viestin toiminnot';

  @override
  String get chatMessageDeleted => 'Tämä viesti poistettiin.';

  @override
  String chatMessageTo(String title) {
    return 'Viesti kohteelle $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Viestit kohteessa $title';
  }

  @override
  String get chatMessagesMatching => 'Viestit';

  @override
  String get chatMute => 'Mykistä';

  @override
  String get chatMuted => 'Mykistetty. Saat ilmoituksen vain, kun viesti mainitsee sinut.';

  @override
  String get chatNew => 'Uusi keskustelu';

  @override
  String get chatNewDirect => 'Yksi henkilö';

  @override
  String get chatNewGroup => 'Ryhmä';

  @override
  String get chatNewKind => 'Keskustelu';

  @override
  String get chatNewMessage => 'Uusi viesti';

  @override
  String chatNewMessageFrom(String name) {
    return 'Uusi viesti henkilöltä $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Uusi keskustelu';

  @override
  String get chatNoConversation => 'Ei avointa keskustelua';

  @override
  String get chatNoConversationsFiltered => 'Yhtään keskustelua ei löytynyt.';

  @override
  String get chatNoMembers => 'Ei jäseniä.';

  @override
  String get chatNoMessages => 'Ei viestejä vielä. Kirjoita ensimmäinen.';

  @override
  String get chatNoPeople => 'Ei ole vielä ketään, jonka kanssa keskustella.';

  @override
  String get chatNoPeopleFound => 'Ketään ei löytynyt.';

  @override
  String get chatNoPermission => 'Sinulla ei ole oikeutta tähän. Pyydä ylläpitäjää.';

  @override
  String get chatNoSmsNumbers => 'Mikään numeroistasi ei vielä vastaanota tekstiviestejä.';

  @override
  String get chatNotificationChannel => 'Chat-viestit';

  @override
  String get chatNotificationMarkRead => 'Merkitse luetuksi';

  @override
  String get chatNotificationReply => 'Vastaa';

  @override
  String get chatNotificationReplyHint => 'Kirjoita vastaus';

  @override
  String get chatNumbersFailed => 'SMS-numeroita ei voitu ladata.';

  @override
  String chatOfferedTo(String name) {
    return 'tarjottu: $name';
  }

  @override
  String get chatOfferedToYou => 'tarjottu sinulle';

  @override
  String get chatOffline => 'Ei verkossa';

  @override
  String get chatOfflineQueued => 'Odottaa yhteyttä';

  @override
  String get chatOnline => 'Paikalla';

  @override
  String get chatOpen => 'Avaa';

  @override
  String get chatOpenFile => 'Avaa tiedosto';

  @override
  String get chatPeopleFailed => 'Henkilöitä ei voitu ladata.';

  @override
  String chatPersonInfo(String name) {
    return 'Henkilön $name tiedot';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Sijaintitietoja ei voitu poistaa tästä kuvasta. Tallenna se JPEG- tai PNG-muodossa tai käytä vaihtoehtoa $chooseFile.';
  }

  @override
  String get chatPick => 'Valitse keskustelu luettelosta.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Pikavastaukset';

  @override
  String get chatReadOnlyNotice => 'Ota keskustelu hoitaaksesi vastataksesi.';

  @override
  String chatRemoveFile(String name) {
    return 'Poista $name';
  }

  @override
  String get chatRemoveMember => 'Poista';

  @override
  String get chatRemoveMemberText => 'Hän ei enää näe ryhmää eikä sen viestejä.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'Poistetaanko $name?';
  }

  @override
  String get chatRename => 'Nimeä uudelleen';

  @override
  String get chatRenameTitle => 'Nimeä ryhmä uudelleen';

  @override
  String get chatReopen => 'Avaa uudelleen';

  @override
  String get chatReply => 'Vastaa';

  @override
  String chatReplyingTo(String name) {
    return 'Vastataan henkilölle $name';
  }

  @override
  String get chatRetry => 'Yritä uudelleen';

  @override
  String get chatRoleAdmin => 'Ylläpitäjä';

  @override
  String get chatRoleMember => 'Jäsen';

  @override
  String get chatRoleOwner => 'Omistaja';

  @override
  String get chatSaveEdit => 'Tallenna';

  @override
  String get chatSaveFile => 'Tallenna tiedosto';

  @override
  String get chatSearchConversations => 'Hae keskusteluja';

  @override
  String get chatSearchPeople => 'Hae henkilöitä';

  @override
  String get chatSeen => 'Nähty';

  @override
  String get chatSend => 'Lähetä';

  @override
  String get chatSendFailed => 'Viestiä ei voitu lähettää.';

  @override
  String get chatSending => 'Lähetetään';

  @override
  String get chatShowAll => 'Kaikki';

  @override
  String get chatShowClosed => 'Hoidetut';

  @override
  String get chatShowExternal => 'Asiakkaat';

  @override
  String get chatShowLabel => 'Näytä';

  @override
  String get chatShowMine => 'Omat';

  @override
  String get chatShowTeam => 'Tiimi';

  @override
  String get chatShowWaiting => 'Odottavat';

  @override
  String get chatSignedOut => 'Kirjaudu sisään uudelleen lukeaksesi ja lähettääksesi viestejä.';

  @override
  String get chatSmsFirstMessage => 'Ensimmäinen viesti';

  @override
  String get chatSmsFrom => 'Lähetä numerosta';

  @override
  String get chatSmsTo => 'Numeroon';

  @override
  String get chatSmsToHint => 'Kuten soitat siihen, esimerkiksi 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS numeroon $number';
  }

  @override
  String get chatSomeone => 'Joku';

  @override
  String get chatStart => 'Aloita';

  @override
  String get chatStartFailed => 'Keskustelua ei voitu aloittaa.';

  @override
  String get chatStateActive => 'Hoidossa';

  @override
  String get chatStateClosed => 'Hoidettu';

  @override
  String get chatStateWaiting => 'Odottaa';

  @override
  String chatSystemClosed(String name) {
    return '$name merkitsi keskustelun hoidetuksi.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Suljettu $days päivän hiljaisuuden jälkeen.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name haluaa taas viestejä.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name pyysi, ettei viestejä enää lähetetä.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name perusti ryhmän $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name nimesi ryhmän uudelleen: $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name lisäsi henkilön $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name poistui ryhmästä.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name poisti henkilön $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name teki henkilöstä $member ylläpitäjän.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name teki henkilöstä $member jäsenen.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name luovutti ryhmän henkilölle $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name avasi keskustelun uudelleen.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name otti keskustelun hoitaakseen.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name palautti keskustelun kohteeseen $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name siirsi keskustelun henkilölle $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'Agentti lopetti kävijän keskustelun.';

  @override
  String get chatSystemVisitorLeft => 'Kävijä poistui keskustelusta.';

  @override
  String get chatSystemVisitorMissed => 'Kukaan ei vastannut ajoissa. Kävijää pyydettiin jättämään viesti.';

  @override
  String get chatSystemVisitorOfflineMessage => 'Kävijä jätti viestin, kun kukaan ei ollut paikalla.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Ota hoitoon';

  @override
  String get chatTakePhoto => 'Ota kuva';

  @override
  String chatTakenBy(String name) {
    return 'hoitaa $name';
  }

  @override
  String get chatTeamArchived => 'Arkistoitu varmuuskopiokohteeseen';

  @override
  String chatTooLong(String max) {
    return 'Viesti on pidempi kuin $max merkkiä.';
  }

  @override
  String get chatTranscriptHint => 'Jätä tyhjäksi, jos et halua lähettää sähköpostia.';

  @override
  String get chatTranscriptTo => 'Lähetä loki sähköpostilla osoitteeseen';

  @override
  String get chatTransfer => 'Siirrä';

  @override
  String chatTransferBack(String name) {
    return 'Takaisin kohteeseen $name, jossa ensimmäinen vastaaja ottaa sen';
  }

  @override
  String get chatTransferFailed => 'Keskustelua ei voitu siirtää.';

  @override
  String chatTransferTitle(String title) {
    return 'Siirrä $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'Kirjoittamassa: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name kirjoittaa.';
  }

  @override
  String get chatUnmute => 'Poista mykistys';

  @override
  String get chatUploadFailed => 'Tiedostoa ei voitu lähettää.';

  @override
  String chatUploading(String percent) {
    return 'Ladataan, $percent %';
  }

  @override
  String get chatWriteMessage => 'Kirjoita viesti';

  @override
  String get chatYou => 'Sinä';

  @override
  String chatYouNamed(String name) {
    return '$name (sinä)';
  }

  @override
  String get close => 'Sulje';

  @override
  String get commonBack => 'Takaisin';

  @override
  String get commonContinue => 'Jatka';

  @override
  String get commonCopied => 'Kopioitu leikepöydälle';

  @override
  String get commonDone => 'Valmis';

  @override
  String get commonLoading => 'Ladataan...';

  @override
  String get commonNobodyMatches => 'Kukaan ei vastaa hakua.';

  @override
  String get commonNone => 'Ei mitään';

  @override
  String get commonOff => 'Pois';

  @override
  String get commonOn => 'Päällä';

  @override
  String get commonReadOnlyPage => 'Voit katsoa tätä sivua, mutta et muuttaa sitä.';

  @override
  String get commonRefresh => 'Päivitä';

  @override
  String get commonRetry => 'Yritä uudelleen';

  @override
  String get commonToday => 'Tänään';

  @override
  String get commonYesterday => 'Eilen';

  @override
  String get contactKindFax => 'Faksi';

  @override
  String get contactKindHome => 'Koti';

  @override
  String get contactKindMobile => 'Matkapuhelin';

  @override
  String get contactKindOther => 'Muu';

  @override
  String get contactKindWork => 'Työ';

  @override
  String get contactsCompany => 'Yritys';

  @override
  String get contactsEmail => 'Sähköposti';

  @override
  String get contactsEmptyText => 'Puhelinjärjestelmäsi puhelinluettelon yhteystiedot näkyvät täällä.';

  @override
  String get contactsEmptyTitle => 'Ei vielä yhteystietoja';

  @override
  String get contactsLoadFailed => 'Puhelinluetteloa ei voitu ladata.';

  @override
  String contactsMoreThanShown(String count) {
    return 'Näytetään ensimmäiset $count. Hae löytääksesi muut.';
  }

  @override
  String get contactsNoMatch => 'Haulla ei löytynyt mitään.';

  @override
  String get contactsNotFound => 'Yhteystietoa ei löytynyt';

  @override
  String get contactsOnPhone => 'Tässä puhelimessa';

  @override
  String get contactsPermissionAllow => 'Salli yhteystiedot';

  @override
  String get contactsPermissionDeniedText =>
      'Yhteystietojen käyttö on pois päältä puhelimen asetuksissa. Yhteystiedot pysyvät tässä laitteessa eikä niitä koskaan lähetetä eteenpäin.';

  @override
  String get contactsPermissionText =>
      'NeoPBX lukee puhelimen yhteystietoja vain tässä laitteessa eikä koskaan lähetä niitä eteenpäin.';

  @override
  String get contactsPermissionTitle => 'Yhteystiedot tässä puhelimessa';

  @override
  String get contactsPersonal => 'Oma';

  @override
  String get contactsPhoneEmptyText => 'Puhelimen osoitekirjan yhteystiedot, joilla on puhelinnumero, näkyvät täällä.';

  @override
  String get contactsPhoneEmptyTitle => 'Ei yhteystietoja tässä puhelimessa';

  @override
  String get contactsPhonebook => 'Puhelinluettelo';

  @override
  String get contactsSearch => 'Hae yhteystietoja';

  @override
  String get contactsSourceCompany => 'Yrityksen puhelinluettelo';

  @override
  String get contactsSourcePersonal => 'Henkilökohtainen puhelinluettelo';

  @override
  String get dayFriday => 'Perjantai';

  @override
  String get dayMonday => 'Maanantai';

  @override
  String get daySaturday => 'Lauantai';

  @override
  String get daySunday => 'Sunnuntai';

  @override
  String get dayThursday => 'Torstai';

  @override
  String get dayTuesday => 'Tiistai';

  @override
  String get dayWednesday => 'Keskiviikko';

  @override
  String get decline => 'Hylkää';

  @override
  String get deleteLabel => 'Poista';

  @override
  String get desktopAppLockHint =>
      'Lukitsee sovelluksen avaamisen Windows Hellolla, Touch ID:llä tai tietokoneen salasanalla. Saapuvat puhelut ja ilmoitukset näkyvät silti.';

  @override
  String get desktopAppLockUnavailable => 'Ota ensin Windows Hello tai Touch ID käyttöön tällä tietokoneella.';

  @override
  String get desktopCallPageAnswered => 'Kun vastaan';

  @override
  String desktopCallPageHint(String number) {
    return 'Verkko-osoite, jossa $number on soittajan numeron paikalla, esimerkiksi haku asiakasjärjestelmässäsi. Jätä tyhjäksi, jos mitään ei avata.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Kirjoita verkko-osoite, joka alkaa https:// ja sisältää $number kerran.';
  }

  @override
  String get desktopCallPageRinging => 'Kun puhelin soi';

  @override
  String get desktopCallPageTitle => 'Sivu saapuville puheluille';

  @override
  String get desktopClearSearch => 'Tyhjennä haku';

  @override
  String get desktopCloseToTray => 'Jatka taustalla sulkemisen jälkeen';

  @override
  String get desktopDock => 'Telakoi';

  @override
  String get desktopDockMainScreen => 'Päänäyttö';

  @override
  String desktopDockScreen(String number) {
    return 'Näyttö $number';
  }

  @override
  String get desktopDockToEdge => 'Telakoi näytön reunaan';

  @override
  String get desktopDockWhere => 'Mihin NeoPBX telakoidaan?';

  @override
  String get desktopDockWhereText => 'Tämän näytön molemmin puolin alkaa toinen näyttö. Valitse näyttö ja reuna.';

  @override
  String get desktopEnrolAccountNote =>
      'Varmista ennen jatkamista, että luotat tähän puhelinjärjestelmään. Tämä tietokone kirjautuu tilille, joka loi koodin.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Tällä tietokoneella on jo $account tässä puhelinjärjestelmässä. Jatkaminen korvaa tämän kirjautumisen.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Tulosteet odottavat tulostusjonossa, kunnes avaat NeoPBX:n.';

  @override
  String get desktopFaxBackgroundSwitch => 'Avaa NeoPBX, kun jotain tulostetaan';

  @override
  String get desktopFaxNotSaved => 'Tulostimen asetuksia ei voitu tallentaa. Määritä tulostin uudelleen.';

  @override
  String get desktopFaxPopupAdd => 'Lisää sivut';

  @override
  String get desktopFaxPopupAnother => 'Uusi tuloste saapui';

  @override
  String get desktopFaxPopupCancelled => 'Tulostus peruttiin.';

  @override
  String get desktopFaxPopupMore => 'Lisää vaihtoehtoja';

  @override
  String get desktopFaxPopupNotAllowed => 'Tämä tili ei saa lähettää fakseja. Mitään ei lähetetty.';

  @override
  String get desktopFaxPopupPrintout => 'Tuloste';

  @override
  String get desktopFaxPopupReceiving => 'Vastaanotetaan tulostetta';

  @override
  String get desktopFaxPopupWaitingServer => 'Odotetaan puhelinjärjestelmää.';

  @override
  String get desktopFaxPreviewReadyOff => 'Tulosteet näkyvät noin sekuntia myöhemmin.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Pidä faksin esikatselu valmiina';

  @override
  String get desktopFaxPrintoutsLostOne => '1 tuloste katosi, kun NeoPBX suljettiin. Tulosta se uudelleen.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return '$count tulostetta katosi, kun NeoPBX suljettiin. Tulosta ne uudelleen.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 tuloste odottaa';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count tulostetta odottaa';
  }

  @override
  String get desktopFaxQuitBack => 'Takaisin';

  @override
  String get desktopFaxQuitDiscard => 'Lopeta ja hylkää';

  @override
  String get desktopFaxQuitUnknown =>
      'Tulosteita saattaa olla jonossa. Palaa tarkistamaan tulostin tai lopeta ja hylkää tulosteet.';

  @override
  String get desktopFaxQuitWaitingOne => '1 tuloste odottaa ja hylätään.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count tulostetta odottaa ja hylätään.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'Toisen tilin tuloste poistettiin. NeoPBX Fax ottaa vastaan vain sinun tilisi tulosteet.';

  @override
  String get desktopFaxRefusedFull =>
      'Tulostetta ei otettu vastaan: liian monta sivua odottaa. Lähetä tai peru ne ensin.';

  @override
  String get desktopFaxRemove => 'Poista tulostin';

  @override
  String get desktopFaxSettingsTitle => 'Faksitulostin';

  @override
  String get desktopFaxSetup => 'Ota tulostin käyttöön';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Jos haluat tulostaa taustalla, käynnistä NeoPBX uudelleen ilman järjestelmänvalvojan oikeuksia.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name on valmis.';
  }

  @override
  String get desktopFaxStateBusy => 'Tulostinta otetaan käyttöön';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'Faksitulostin on käytössä laitteella $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name toimii kuten ennenkin. Järjestelmänvalvoja määrittää sen vielä kerran päivityksen viimeistelemiseksi.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'Toisella tämän tietokoneen tulostimella on jo faksitulostimen nimi. Järjestelmänvalvoja nimeää sen uudelleen tai poistaa sen ja ottaa sitten faksitulostimen käyttöön.';

  @override
  String get desktopFaxStateNeedsAdmin => 'Tilisi ei saa lisätä tulostimia. Ylläpitäjä voi sallia sen kerran.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Tässä tietokoneessa ei ole tulostusjärjestelmää. Asenna CUPS käyttääksesi faksitulostinta.';

  @override
  String get desktopFaxStatePolicyOff => 'Ylläpitäjä on poistanut faksitulostimen käytöstä.';

  @override
  String get desktopFaxStatePortTaken =>
      'Toinen ohjelma käyttää faksitulostimen porttia. Ota tulostin käyttöön, niin se siirtyy vapaaseen porttiin.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'Faksitulostin ei voi käyttää kansiota, johon NeoPBX tallentaa tietonsa. Ota yhteyttä ylläpitäjään.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name on valmis. Tulosteet odottavat tulostusjonossa, kun NeoPBX on suljettu.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'Järjestelmänvalvojan on otettava faksitulostin käyttöön uudelleen.';

  @override
  String get desktopFaxStateSignedOut =>
      'Tulostin tulee näkyviin, kun olet kirjautunut puhelinjärjestelmään, josta saat lähettää fakseja.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Tilisi ei voi poistaa tulostinta $name. Pyydä ylläpitäjää poistamaan se tämän tietokoneen tulostinasetuksista.';
  }

  @override
  String get desktopFaxStorage => 'Faksitulostin ei voi käyttää avainnippua. Avaa sen lukitus ja yritä uudelleen.';

  @override
  String get desktopFaxUnavailable =>
      'Faksitulostin ei ole käytettävissä. Tarkista tietokoneen tulostimet ja yritä uudelleen.';

  @override
  String get desktopFaxUnreadable => 'Tulostetta ei voitu lukea. Tulosta se uudelleen.';

  @override
  String get desktopIncomingTitle => 'Saapuva puhelu';

  @override
  String get desktopKeepInTray => 'Jatka ilmaisinalueella, kun suljet ikkunan';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Vaihto';

  @override
  String get desktopKeySpace => 'Välilyönti';

  @override
  String get desktopLinkEmergency => 'Tämä on hätänumero. Tarkista se ennen soittamista.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Linkistä $scheme';
  }

  @override
  String get desktopLinkNoSystem => 'Lisää ensin puhelinjärjestelmä ja avaa linkki sitten uudelleen.';

  @override
  String get desktopLinkPrefill => 'Lisää numeronäppäimistöön';

  @override
  String get desktopLinkTitle => 'Soita puhelinlinkistä';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX ei kirjoita lokia, koska se ei voi tehdä tästä kansiosta yksityistä. Poista kansio ja käynnistä NeoPBX uudelleen.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX ei kirjoita lokia, koska se ei voi kirjoittaa tähän kansioon. Tarkista vapaa levytila ja käynnistä NeoPBX uudelleen.';

  @override
  String get desktopMicText =>
      'NeoPBX tarvitsee mikrofonia puheluiden soittamiseen ja vastaanottamiseen. Salli mikrofoni NeoPBX:lle tietokoneen asetuksissa ja palaa sitten takaisin.';

  @override
  String get desktopMoveBack => 'Siirrä takaisin tähän tietokoneeseen';

  @override
  String get desktopNameOnComputer => 'Nimi tällä tietokoneella';

  @override
  String get desktopNotifyPermissionOff => 'Ilmoitukset ovat pois päältä tietokoneen asetuksissa.';

  @override
  String get desktopOfflineTitle => 'Palvelimeen ei saada yhteyttä';

  @override
  String get desktopOpenLinks => 'Avaa puhelinlinkit (tel:, callto: ja sip:) NeoPBX:llä';

  @override
  String get desktopOpenLogFolder => 'Avaa lokikansio';

  @override
  String get desktopOpenSystemSettings => 'Avaa järjestelmäasetukset';

  @override
  String get desktopPaperFailed => 'Tämän tietokoneen tulostimia ei voi lukea.';

  @override
  String desktopPaperRefused(String printers) {
    return 'Ylläpitäjä poisti: $printers. Kytke tämä pois ja takaisin päälle, niin ne ovat taas tarjolla.';
  }

  @override
  String get desktopPaperSwitch => 'Tulosta vastaanotetut faksit tämän tietokoneen tulostimilla';

  @override
  String get desktopPasskeyNone => 'Tältä tietokoneelta ei löytynyt pääsyavainta tähän puhelinjärjestelmään.';

  @override
  String get desktopPhoneLinks => 'Avaa puhelinlinkit NeoPBX:llä';

  @override
  String desktopPolicyClosed(String reason) {
    return 'Tämän tietokoneen käytäntöä ei voi lukea: $reason. Faksitulostin ja käynnistys kirjautuessa ovat pois päältä, kunnes sen voi lukea.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'Tämän tietokoneen käytäntöä ei voi lukea: $reason. Sen viimeksi asettamat asetukset ovat edelleen voimassa.';
  }

  @override
  String get desktopPolicyNote => 'Ylläpitäjäsi on asettanut osan näistä asetuksista tälle tietokoneelle.';

  @override
  String get desktopPolicyReasonJson => 'tiedosto ei ole kelvollista JSONia';

  @override
  String get desktopPolicyReasonLink => 'tiedosto on linkki';

  @override
  String get desktopPolicyReasonOther => 'sitä ei voitu tarkistaa';

  @override
  String get desktopPolicyReasonOwner => 'sen omistaja ei ole ylläpitäjä';

  @override
  String get desktopPolicyReasonSize => 'tiedosto on liian suuri';

  @override
  String get desktopPolicyReasonUnchecked => 'tiedostoa ei voitu tarkistaa tällä tietokoneella';

  @override
  String get desktopPolicyReasonWritable => 'muut tilit voivat muuttaa tiedostoa tai sen kansiota';

  @override
  String desktopPolicyRefused(String reason) {
    return 'Käytäntötiedosto löytyi, mutta sitä ei käytetä: $reason.';
  }

  @override
  String get desktopPolicySet => 'Ylläpitäjäsi asettama';

  @override
  String desktopPopupOn(String line) {
    return 'Linjalla $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'Puhelun lopetus ei ole vielä tavoittanut palvelinta, joten toinen osapuoli voi olla yhä linjalla. Jos NeoPBX on edelleen käynnissä, se lähettää lopetuksen heti, kun palvelin on taas tavoitettavissa.';

  @override
  String get desktopRecoveryText =>
      'Jokainen koodi kirjaa sinut sisään kerran, jos et voi enää käyttää tätä tietokonetta. Säilytä ne turvallisessa paikassa. Näet ne vain nyt.';

  @override
  String get desktopRemoveFromComputer => 'Poista tältä tietokoneelta';

  @override
  String get desktopRingDevice => 'Soita laitteella';

  @override
  String get desktopRingDeviceGone => 'Ei yhdistetty: soi tietokoneen omasta lähdöstä';

  @override
  String get desktopRingNeedsMicrophone =>
      'Jotta soittoääni kuuluu kuulokkeissa, NeoPBX tarvitsee mikrofonin käyttöoikeuden.';

  @override
  String get desktopRingToneSystem => 'Oletus';

  @override
  String get desktopSameAsComputer => 'Kuten tietokone';

  @override
  String get desktopSearchAccount => 'tili palvelin osoite';

  @override
  String get desktopSearchBrowser => 'URL CRM sivusto selain soittaja';

  @override
  String get desktopSearchChat => 'keskustelu esikatselu yksityisyys ilmoitukset';

  @override
  String get desktopSearchClipboard => 'leikepöytä liitä numero';

  @override
  String get desktopSearchDock => 'näyttö kiinnitys sijainti';

  @override
  String get desktopSearchLogout => 'kirjaudu ulos katkaise';

  @override
  String get desktopSearchPrinter => 'tulostin tulosta faksi jono';

  @override
  String get desktopSearchShortcut => 'pikanäppäin näppäinyhdistelmä';

  @override
  String get desktopSearchSound => 'soitto soittoääni kaiutin kuulokkeet äänilaite ulostulo';

  @override
  String get desktopSearchStartup => 'automaattinen käynnistys kirjautuminen';

  @override
  String get desktopSearchStatus => 'läsnäolo saatavuus älä häiritse';

  @override
  String get desktopSearchSupport => 'tuki ohje vianmääritys lokit';

  @override
  String get desktopSearchTheme => 'teema väri näyttö yötila';

  @override
  String get desktopSearchTray => 'ilmoitusalue tausta sulje ikkuna';

  @override
  String get desktopSessionsEndThisComputer =>
      'Tämä kirjaa tämän tietokoneen ulos tästä puhelinjärjestelmästä. Voit kirjautua myöhemmin uudelleen.';

  @override
  String get desktopSessionsThisComputer => 'Tämä tietokone';

  @override
  String get desktopSettingsKeyboard => 'Pikanäppäimet';

  @override
  String get desktopSettingsNoMatch => 'Mikään asetus ei vastaa hakua.';

  @override
  String get desktopSettingsSearch => 'Hae asetuksia';

  @override
  String get desktopSettingsSound => 'Ääni';

  @override
  String get desktopSetupPasskey => 'Käytä pääsyavainta tällä tietokoneella';

  @override
  String get desktopShortcutCallSelection => 'Soita valittuun numeroon';

  @override
  String get desktopShortcutCopy => 'Kopioi numero missä tahansa ohjelmassa ja paina pikanäppäintä.';

  @override
  String get desktopShortcutInvalid =>
      'Tämä pikanäppäin ei toimi. Käytä muokkausnäppäintä, kuten Ctrl, Alt tai Vaihto, ja yhtä näppäintä, esimerkiksi Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Ei mitään';

  @override
  String get desktopShortcutPress => 'Paina näppäimiä, tai askelpalautinta, jos ei mitään';

  @override
  String get desktopShortcutSelect => 'Valitse numero missä tahansa ohjelmassa ja paina pikanäppäintä.';

  @override
  String get desktopShortcutTaken => 'Toinen ohjelma käyttää tätä pikanäppäintä. Valitse toinen.';

  @override
  String get desktopShortcutWayland =>
      'Tämä työpöytä ei anna sovelluksille pikanäppäimiä, kun toinen ohjelma on edessä.';

  @override
  String get desktopShortcutsTitle => 'Näppäimistö';

  @override
  String get desktopSignOutComputer => 'Kirjaudu ulos tältä tietokoneelta';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Et saa puheluita kohteesta $name tällä tietokoneella, ennen kuin kirjaudut taas sisään.';
  }

  @override
  String get desktopSignOutSystem => 'Kirjaudu ulos tästä puhelinjärjestelmästä';

  @override
  String get desktopStartAtSignIn => 'Käynnistä NeoPBX, kun kirjaudut tähän tietokoneeseen';

  @override
  String get desktopStartTitle => 'Käynnistys ja puhelinlinkit';

  @override
  String get desktopStartup => 'Käynnistä kirjautuessa';

  @override
  String get desktopStripAskBeforeCall => 'Kysy ennen soittamista palkista';

  @override
  String desktopStripCallPerson(String name) {
    return 'Soitetaanko: $name?';
  }

  @override
  String get desktopStripEdge => 'Näytön reuna';

  @override
  String get desktopStripEdgeLeft => 'Vasen';

  @override
  String get desktopStripEdgeRight => 'Oikea';

  @override
  String get desktopStripFold => 'Pienennä';

  @override
  String get desktopStripMacCovers =>
      'macOS ei pidä näytön reunaa vapaana sovelluksille, joten muut ikkunat voivat jäädä NeoPBX:n alle.';

  @override
  String get desktopStripNoDock =>
      'Tämä työpöytä ei anna sovellusten pitää paikkaa näytön reunassa, joten NeoPBX avautuu tavallisena ikkunana.';

  @override
  String get desktopStripOpen => 'Avaa';

  @override
  String get desktopStripSearch => 'Nimi tai numero';

  @override
  String desktopTrayCall(String name) {
    return 'Soita: $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Soita järjestelmästä $system';
  }

  @override
  String get desktopTrayInCall => 'Puhelussa';

  @override
  String get desktopTrayKeepRunning => 'Jatka käynnissä';

  @override
  String get desktopTrayQuit => 'Lopeta';

  @override
  String get desktopTrayReady => 'Valmis soittamaan';

  @override
  String get desktopTrayRinging => 'Puhelu soi';

  @override
  String get desktopTraySettings => 'Asetukset…';

  @override
  String get desktopTrayShow => 'Näytä NeoPBX';

  @override
  String get desktopUpdateBadSignature =>
      'Päivitys ei läpäissyt tarkistusta: sen allekirjoitus ei ole NeoPBX:n. Mitään ei asennettu.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'Versio $version on julkaistu. Ylläpitäjä asentaa sen tähän tietokoneeseen.';
  }

  @override
  String get desktopUpdateByItself => 'Asenna päivitykset, kun NeoPBX ei ole käytössä';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX ei voinut etsiä päivityksiä. Se yrittää myöhemmin uudelleen.';

  @override
  String desktopUpdateFailed(String version) {
    return 'Versiota $version ei voitu asentaa. NeoPBX toimii edelleen entiseen tapaan.';
  }

  @override
  String get desktopUpdateFailedShort => 'Päivitys epäonnistui';

  @override
  String desktopUpdateInstall(String version) {
    return 'Asenna versio $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'Aiempi ohjelmistoasennus tässä tietokoneessa keskeytyi. Ylläpitäjän on suoritettava ”sudo dpkg --configure -a”, ennen kuin päivityksen voi asentaa.';

  @override
  String get desktopUpdateLocked => 'Toinen ohjelma asentaa juuri ohjelmistoa. Yritä päivitystä myöhemmin uudelleen.';

  @override
  String get desktopUpdateNoSpace => 'Tässä tietokoneessa ei ole tarpeeksi vapaata tilaa päivitykselle.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX ei voi korvata itseään kansiossaan. Saat päivitykset siirtämällä AppImagen kansioon, jota voit muuttaa.';

  @override
  String get desktopUpdateOthersOpen =>
      'Jollakulla toisella on NeoPBX auki tässä tietokoneessa. Asenna päivitys, kun hän on sulkenut sen.';

  @override
  String desktopUpdateReady(String version) {
    return 'Versio $version on valmis. NeoPBX käynnistyy uudelleen sitä varten.';
  }

  @override
  String get desktopUpdateRestart => 'Käynnistä nyt';

  @override
  String get desktopUpdateWaiting =>
      'NeoPBX-päivitys on jo käynnissä tässä tietokoneessa. Se asennetaan, kun NeoPBX on siellä suljettu.';

  @override
  String get desktopUpdateWaitsFax =>
      'Faksi on vielä matkalla puhelinjärjestelmään. Käynnistä uudelleen, kun se on perillä.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX tarvitsee mikrofonia tervehdyksen nauhoittamiseen. Salli mikrofoni NeoPBX:lle tietokoneen asetuksissa ja yritä uudelleen.';

  @override
  String get desktopWindowMaximize => 'Suurenna';

  @override
  String get desktopWindowMinimize => 'Pienennä';

  @override
  String get desktopWindowRestore => 'Palauta';

  @override
  String dialCallAgain(String name, String number) {
    return 'Soita uudelleen: $name, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'Soita: $name';
  }

  @override
  String get dialErase => 'Poista viimeinen merkki';

  @override
  String dialExtension(String number) {
    return 'Alanumero $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Soita, täyttää: $name';
  }

  @override
  String get dialHash => 'Risuaita';

  @override
  String get dialNothingTyped => 'Ei mitään kirjoitettu';

  @override
  String get dialPad => 'Numeronäppäimistö';

  @override
  String get dialPaste => 'Liitä';

  @override
  String get dialPasteNotANumber => 'Se ei sisällä puhelinnumeroa.';

  @override
  String get dialPlaceholder => 'Kirjoita nimi tai numero';

  @override
  String get dialPlus => 'Lisää plusmerkki';

  @override
  String get dialSmartPasteCallCopied => 'Soita kopioituun numeroon';

  @override
  String get dialSmartPasteLabel => 'Numero leikepöydältä';

  @override
  String get dialStar => 'Tähti';

  @override
  String get errorAddressBlocked => 'Osoitteestasi tulevat pyynnöt on estetty.';

  @override
  String get errorCertificateAuthority =>
      'Tämä laite ei luota tämän osoitteen varmenteen myöntäjään, joten sovellus ei muodosta yhteyttä.';

  @override
  String get errorCertificateExpired =>
      'Tämän osoitteen varmenne on vanhentunut tai ei ole vielä voimassa, joten sovellus ei muodosta yhteyttä.';

  @override
  String get errorCertificateManaged =>
      'Jos organisaatiollasi on oma varmenteiden myöntäjä, ylläpitäjä lisää sen NeoPBX:lle laitehallinnassa.';

  @override
  String get errorCertificateName =>
      'Tämän osoitteen varmenne kuuluu toiselle palvelimelle, joten sovellus ei muodosta yhteyttä.';

  @override
  String get errorNetwork => 'Palvelimeen ei saatu yhteyttä. Tarkista yhteys ja yritä uudelleen.';

  @override
  String get errorNoPermission => 'Sinulla ei ole oikeutta tähän. Pyydä ylläpitäjää.';

  @override
  String get errorRateLimited => 'Liikaa pyyntöjä. Odota hetki ja yritä uudelleen.';

  @override
  String get errorServer => 'Palvelimella tapahtui virhe. Yritä uudelleen.';

  @override
  String get errorTryAgain => 'Yritä uudelleen';

  @override
  String get faxActionFailed => 'Se ei onnistunut. Yritä uudelleen.';

  @override
  String get faxAllBoxes => 'Kaikki';

  @override
  String get faxAnswer => 'Vastaa faksilla';

  @override
  String get faxApiNoExtension => 'Tarvitset alanumeron faksien lähettämiseen.';

  @override
  String get faxApiNumberNotAllowed =>
      'Alanumerosi ei saa soittaa tähän numeroon, joten se ei voi myöskään saada sinulta faksia. Kysy ylläpitäjältä.';

  @override
  String get faxApiNumberUnreachable => 'Mikään linja ei tavoita tätä numeroa. Tarkista numero tai kysy ylläpitäjältä.';

  @override
  String get faxApiPagesBusy =>
      'Palvelin piirtää juuri nyt monta faksisivua. Yritä uudelleen muutaman sekunnin päästä.';

  @override
  String get faxApiRecipientEmergency => 'Fakseja ei koskaan lähetetä hätänumeroihin. Soita numeroon.';

  @override
  String get faxApiRecipientHelpLine => 'Fakseja ei koskaan lähetetä auttaviin puhelimiin. Soita numeroon.';

  @override
  String get faxApiRecipientInternal => 'Tämä sisäinen numero ei ole faksilaatikko. Anna faksinumero.';

  @override
  String get faxApiRecipientOwnBox => 'Tämä on laatikon oma numero. Anna vastaanottajan faksinumero.';

  @override
  String get faxBack => 'Takaisin fakseihin';

  @override
  String get faxCall => 'Soita';

  @override
  String faxCancelMessage(String name) {
    return 'Faksia vastaanottajalle $name ei lähetetä. Jo lähteneet sivut jäävät vastaanottajalle.';
  }

  @override
  String get faxCancelTitle => 'Pysäytetäänkö tämä faksi?';

  @override
  String get faxCancelled => 'Faksi pysäytettiin.';

  @override
  String get faxCover => 'Saatesivu';

  @override
  String get faxDelete => 'Poista';

  @override
  String get faxDeleteAsk => 'Poista…';

  @override
  String get faxDeleteMessage => 'Faksi poistuu kaikilta tämän faksilaatikon lukijoilta.';

  @override
  String faxDeleteTitle(String name) {
    return 'Poistetaanko faksi, jonka osapuoli on $name?';
  }

  @override
  String get faxDeleted => 'Faksi poistettiin.';

  @override
  String get faxDocuments => 'Asiakirjat';

  @override
  String get faxDownloadPdf => 'Lataa PDF-tiedostona';

  @override
  String get faxErrorBarred => 'Tämä alanumero ei saa soittaa numeroon.';

  @override
  String get faxErrorBlocked => 'Numero on estetty.';

  @override
  String get faxErrorBusy => 'Linja oli varattu.';

  @override
  String get faxErrorCallLimit => 'Lähettäjän alanumeron puheluraja on täynnä.';

  @override
  String get faxErrorCancelled => 'Faksi peruttiin.';

  @override
  String get faxErrorDocumentError => 'Faksiasiakirjaa ei voitu lukea.';

  @override
  String get faxErrorFailed => 'Faksi epäonnistui.';

  @override
  String get faxErrorFaxFailed => 'Faksilaitteet eivät saaneet faksia valmiiksi.';

  @override
  String get faxErrorHungUp => 'Toinen osapuoli katkaisi faksin aikana.';

  @override
  String get faxErrorIncomplete => 'Kaikki sivut eivät tulleet perille.';

  @override
  String get faxErrorInterrupted => 'Palvelin käynnistyi uudelleen faksin aikana.';

  @override
  String faxErrorLineDropped(String page) {
    return 'Yhteys katkesi sivulla $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'Palvelin käynnistyi uudelleen tämän faksin aikana, joten se on ehkä mennyt perille. Tarkista vastaanottajalta ennen kuin lähetät sen uudelleen.';

  @override
  String get faxErrorNegotiationFailed => 'Faksit eivät päässeet sopuun lähetystavasta.';

  @override
  String get faxErrorNoAnswer => 'Kukaan ei vastannut.';

  @override
  String get faxErrorNoExtension => 'Lähettäjällä ei ole alanumeroa.';

  @override
  String get faxErrorNoPages => 'Yhtään sivua ei tullut perille.';

  @override
  String get faxErrorNoRoute => 'Mikään lähtevien sääntö ei kata tätä numeroa.';

  @override
  String get faxErrorNotAFax => 'Numerossa ei vastannut faksi.';

  @override
  String get faxErrorRecipientInvalid => 'Fakseja ei voi lähettää tähän numeroon.';

  @override
  String get faxErrorRefused => 'Puhelut tähän numeroon hylätään.';

  @override
  String get faxErrorSenderLeft => 'Lähettäjä ei enää saa lähettää tästä laatikosta.';

  @override
  String get faxErrorTimeout => 'Faksi kesti liian kauan.';

  @override
  String get faxErrorTooLarge => 'Faksi oli liian suuri tallennettavaksi.';

  @override
  String get faxErrorTransmissionFailed => 'Sivut eivät menneet läpi virheittä.';

  @override
  String get faxErrorTrunksFailed => 'Mikään runkolinja ei voinut ottaa puhelua.';

  @override
  String get faxErrorUnavailable => 'Numeroa ei tavoitettu.';

  @override
  String get faxErrorUnknownNumber => 'Numeroa ei ole olemassa.';

  @override
  String faxFileDown(String name) {
    return 'Siirrä $name alas';
  }

  @override
  String faxFileRemove(String name) {
    return 'Poista $name';
  }

  @override
  String faxFileUp(String name) {
    return 'Siirrä $name ylös';
  }

  @override
  String get faxFiles => 'Tiedostot';

  @override
  String get faxForward => 'Välitä sähköpostilla…';

  @override
  String faxForwardDomains(String domains) {
    return 'Vain osoitteet verkkotunnuksissa $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'nimi@example.com';

  @override
  String get faxForwardSend => 'Välitä';

  @override
  String get faxForwardTitle => 'Välitä sähköpostilla';

  @override
  String get faxForwardTo => 'Vastaanottaja';

  @override
  String get faxForwardedOne => 'Faksi lähtee sähköpostilla.';

  @override
  String get faxFrom => 'Lähettäjä';

  @override
  String get faxLeftMinute => 'noin 1 minuutti jäljellä';

  @override
  String faxLeftMinutes(String count) {
    return 'noin $count minuuttia jäljellä';
  }

  @override
  String get faxLeftSeconds => 'muutama sekunti jäljellä';

  @override
  String get faxLeftUnderMinute => 'alle minuutti jäljellä';

  @override
  String get faxLoadFailed => 'Fakseja ei voitu ladata.';

  @override
  String get faxMarkUnread => 'Merkitse lukemattomaksi';

  @override
  String faxMore(String name) {
    return 'Lisää faksille: $name';
  }

  @override
  String get faxMyBox => 'Oma';

  @override
  String get faxNew => 'Uusi faksi';

  @override
  String get faxNewTo => 'Uusi faksi tähän numeroon';

  @override
  String get faxNoBoxText => 'Pyydä ylläpitäjältä faksilaatikko.';

  @override
  String get faxNoBoxTitle => 'Ei faksilaatikkoa';

  @override
  String get faxNoCamera => 'Laitteessa ei ole kameraa skannaukseen.';

  @override
  String get faxNoPictures => 'Palvelin ei voi näyttää sivuja. Lataa PDF lukeaksesi faksin.';

  @override
  String get faxNone => 'Ei vielä fakseja.';

  @override
  String get faxNoneFound => 'Mikään faksi ei vastaa.';

  @override
  String get faxNote => 'Huomautus saatesivulla';

  @override
  String get faxNotePlaceholder => 'Huomautus vastaanottajalle';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'Faksia vastaanottajalle $name ei lähetetty. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'Faksi vastaanottajalle $name lähti.';
  }

  @override
  String faxPage(String page) {
    return 'Sivu $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Sivu $page/$pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count sivu';
  }

  @override
  String faxPagesOther(String count) {
    return '$count sivua';
  }

  @override
  String get faxPagesStrip => 'Sivut';

  @override
  String get faxPhotos => 'Kuvat';

  @override
  String get faxPreview => 'Sivut niin kuin vastaanottaja ne saa';

  @override
  String get faxPreviewEmpty => 'Lisää asiakirja tai saatesivu nähdäksesi sivut.';

  @override
  String get faxPreviewLoading => 'Valmistellaan sivuja';

  @override
  String get faxPreviewTo => 'Aloita kirjoittamalla faksinumero tai nimi.';

  @override
  String get faxPrint => 'Tulosta';

  @override
  String get faxPrintAgain => 'Tulosta uudelleen';

  @override
  String faxPrintCancelled(String printer) {
    return 'Ei tulostettu: $printer poistettiin.';
  }

  @override
  String get faxPrintElsewhere => 'Tulosta toisella tulostimella';

  @override
  String get faxPrintElsewhereNone => 'Mikään muu tulostin ei ole valmiina.';

  @override
  String faxPrintFailed(String printer) {
    return 'Ei tulostettu: $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Tulostettu: $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Tulostetaan: $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Saattoi jo tulostua: $printer. Tarkista siellä ennen kuin tulostat uudelleen.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Odottaa tulostinta $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Hylkää';

  @override
  String get faxPrintoutsDiscardMessage => 'Ne poistetaan tältä tietokoneelta. Tulosta ne uudelleen lähettääksesi ne.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Hylätäänkö odottava tuloste?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Hylätäänkö $count odottavaa tulostetta?';
  }

  @override
  String get faxPrintoutsJoin => 'Lisää sen sivut tähän faksiin';

  @override
  String faxPrintoutsMoreOne(String count) {
    return '$count tuloste lisää odottaa';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return '$count tulostetta lisää odottaa';
  }

  @override
  String get faxPrintoutsOpen => 'Avaa';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count tuloste odottaa klo $time alkaen';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count tulostetta odottaa klo $time alkaen';
  }

  @override
  String get faxProgressConnected => 'Yhdistetty';

  @override
  String get faxProgressDialling => 'Soittaa';

  @override
  String faxProgressFailed(String reason) {
    return 'Ei lähetetty. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Ei vastaanotettu. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Vastaanottaa sivua $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, uusi yritys klo $time ($attempt/$attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Lähettää sivua $page/$pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Lähettää sivua $page/$pages';
  }

  @override
  String get faxProgressWaiting => 'Odottaa lähetystä';

  @override
  String get faxReasonBusy => 'Varattu';

  @override
  String get faxReasonCallLimit => 'Puheluraja täynnä';

  @override
  String get faxReasonFailed => 'Epäonnistui';

  @override
  String get faxReasonFaxFailed => 'Faksilaitteet eivät ymmärtäneet toisiaan';

  @override
  String get faxReasonHungUp => 'Toinen osapuoli katkaisi';

  @override
  String get faxReasonNoAnswer => 'Ei vastausta';

  @override
  String get faxReasonTimeout => 'Kesti liian kauan';

  @override
  String get faxReasonTrunksFailed => 'Ei vapaata linjaa';

  @override
  String get faxReasonUnavailable => 'Ei tavoitettavissa';

  @override
  String get faxReceived => 'vastaanotettu';

  @override
  String get faxRefuseCorrupt => 'Tiedostoa ei voi lukea. Avaa se, tallenna PDF-muotoon ja lisää uudelleen.';

  @override
  String get faxRefuseFailed => 'Faksia ei voi valmistella. Yritä hetken päästä uudelleen.';

  @override
  String get faxRefuseNoExtension => 'Tarvitset alanumeron faksien lähettämiseen. Pyydä sellainen ylläpitäjältä.';

  @override
  String get faxRefuseNumber => 'Tämä ei ole faksinumero. Tarkista se ja kirjoita uudelleen.';

  @override
  String get faxRefusePdf =>
      'Palvelin ei lue PDF-tiedostoja. Lisää sivut kuvina tai pyydä ylläpitäjää asentamaan poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'Tiedostot ovat suurempia kuin $size. Jätä osa pois tai skannaa pienemmällä tarkkuudella.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Faksissa on enintään $pages sivua. Jätä sivuja pois tai lähetä kaksi faksia.';
  }

  @override
  String get faxRefuseUnsupported => 'Tiedosto ei ole PDF eikä kuva. Tallenna se PDF-muotoon ja lisää uudelleen.';

  @override
  String get faxRetried => 'Faksi lähetetään uudelleen.';

  @override
  String get faxScan => 'Skannaa';

  @override
  String get faxScanAgain => 'Ota uudelleen';

  @override
  String get faxScanCrop => 'Vedä kulmat sivun reunoihin.';

  @override
  String faxScanName(String page) {
    return 'Skannaus $page';
  }

  @override
  String get faxScanUse => 'Käytä sivua';

  @override
  String get faxSearch => 'Hae fakseista';

  @override
  String get faxSearchPlaceholder => 'Nimi, numero tai aihe';

  @override
  String get faxSend => 'Lähetä faksi';

  @override
  String get faxSendAgain => 'Lähetä uudelleen';

  @override
  String get faxSendNow => 'Lähetä';

  @override
  String faxSendPagesOne(String count) {
    return 'Lähetä $count sivu';
  }

  @override
  String faxSendPagesOther(String count) {
    return 'Lähetä $count sivua';
  }

  @override
  String get faxSent => 'lähetetty';

  @override
  String get faxShare => 'Jaa PDF';

  @override
  String get faxStageDone => 'Valmis';

  @override
  String get faxStatusCancelled => 'Peruttu';

  @override
  String get faxStop => 'Pysäytä faksi';

  @override
  String get faxSwitch => 'Vastaaja tai faksi';

  @override
  String faxTabNew(String count) {
    return 'Vastaaja ja faksi, $count uutta';
  }

  @override
  String get faxTo => 'Vastaanottaja';

  @override
  String get faxToChange => 'Valitse toinen vastaanottaja';

  @override
  String get faxToPlaceholder => 'Faksinumero tai nimi';

  @override
  String get faxUnknownNumber => 'Tuntematon numero';

  @override
  String get faxUnread => 'lukematon';

  @override
  String forwardActiveAll(String number) {
    return 'Kaikki puhelut menevät numeroon $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Puhelut varattuna menevät numeroon $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Vastaamattomat puhelut menevät numeroon $number';
  }

  @override
  String get forwardTurnOff => 'Kytke pois';

  @override
  String forwardingAllCallers(String when) {
    return '$when: kaikki soittajat';
  }

  @override
  String get forwardingAllCallersShort => 'Kaikki soittajat';

  @override
  String get forwardingBoxUnknown => 'Vastaaja, jota et näe';

  @override
  String get forwardingBusyNow => 'Varattu';

  @override
  String get forwardingCallerPattern => 'Soittajat';

  @override
  String get forwardingCallerPatternHint =>
      'Numero, alanumero, anonymous tai numeroita, joiden alussa tai lopussa on *. Tyhjä kaikille soittajille.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Soittajat: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'Siirtoja muutettiin sillä välin. Nyt näkyy voimassa oleva tila; tee muutoksesi uudelleen.';

  @override
  String get forwardingChooseBox => 'Valitse vastaaja';

  @override
  String get forwardingChooseExtension => 'Valitse alanumero';

  @override
  String get forwardingColDays => 'Päivät';

  @override
  String get forwardingDaysEvery => 'Joka päivä';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, $from–$to';
  }

  @override
  String get forwardingDaysWeekdays => 'Maanantaista perjantaihin';

  @override
  String get forwardingDaysWeekend => 'Viikonloppu';

  @override
  String get forwardingDid => 'Soitettu numero';

  @override
  String get forwardingDidHint => 'Vain tähän numeroon tulevat puhelut. Tyhjä kaikille puheluille.';

  @override
  String forwardingDidLine(String number) {
    return 'Numeroon $number';
  }

  @override
  String get forwardingDndNote =>
      'Älä häiritse ei soita mitään laitetta. Puhelut menevät sinne, minne alla olevat säännöt sanovat, tai päättyvät. Tunnin ajan hätäpuhelun jälkeen ulkopuolelta tulevat puhelut soivat silti, koska hätäkeskus voi soittaa takaisin.';

  @override
  String get forwardingDuration => 'Kuinka kauan';

  @override
  String get forwardingDurationHint => 'Sen jälkeen tila palaa edelliseen.';

  @override
  String get forwardingDurationNone => 'Kunnes muutan sen';

  @override
  String get forwardingExceptionAdd => 'Lisää poikkeus';

  @override
  String get forwardingExceptionAddTitle => 'Lisää poikkeus';

  @override
  String get forwardingExceptionDelete => 'Poista';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Poistetaanko poikkeus $name? Sen puhelut noudattavat taas tilan sääntöjä.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Poista poikkeus';

  @override
  String get forwardingExceptionDeleted => 'Poikkeus poistettu.';

  @override
  String get forwardingExceptionDestination => 'Minne puhelut menevät';

  @override
  String get forwardingExceptionEdit => 'Muokkaa';

  @override
  String get forwardingExceptionEditTitle => 'Muokkaa poikkeusta';

  @override
  String get forwardingExceptionName => 'Nimi';

  @override
  String get forwardingExceptionNameHint => 'Jotta löydät sen taas, esimerkiksi Hampurin toimisto.';

  @override
  String get forwardingExceptionSave => 'Tallenna poikkeus';

  @override
  String get forwardingExceptionSaved => 'Poikkeus tallennettu.';

  @override
  String get forwardingExceptionUnnamed => 'Nimetön';

  @override
  String get forwardingExceptionsEmpty => 'Ei poikkeuksia. Jokainen puhelu noudattaa tilan sääntöjä.';

  @override
  String get forwardingExceptionsNote =>
      'Poikkeukset tulevat ennen tilan sääntöjä tässä järjestyksessä. Ensimmäinen, joka sopii soittajaan, numeroon ja aikaan, ottaa puhelun.';

  @override
  String get forwardingExceptionsTitle => 'Poikkeukset';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: ulkopuoliset soittajat';
  }

  @override
  String get forwardingFollowHours => 'Vaihda tila aukioloaikojen mukaan';

  @override
  String get forwardingFollowHoursHint => 'Käsin asetettu tila pätee, kunnes aukioloajat seuraavan kerran vaihtuvat.';

  @override
  String get forwardingFrom => 'Alkaen';

  @override
  String get forwardingHoursInvalid => 'Anna kumpikin aika tai ei kumpaakaan, ja kaksi eri aikaa.';

  @override
  String get forwardingHoursNote =>
      'Ilman päiviä pätee joka päivä. Ilman kellonaikoja pätee koko päivä. Ajat ovat osaston aikavyöhykkeellä.';

  @override
  String get forwardingHoursTitle => 'Päivät ja kellonajat';

  @override
  String get forwardingIgnoreRingGroups => 'Jätä minut pois soittoryhmien puheluista';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: tämän puhelinjärjestelmän soittajat';
  }

  @override
  String get forwardingLoadFailed => 'Tätä ei voitu ladata.';

  @override
  String get forwardingMessage => 'Viesti';

  @override
  String get forwardingMessageHint => 'Muut näkevät sen tilasi vieressä, esimerkiksi Takaisin klo 14.';

  @override
  String get forwardingMobileConfirm => 'Ota puhelut matkapuhelimessa vastaan numerolla 1';

  @override
  String get forwardingMobileConfirmHint =>
      'Matkapuhelin kuulee äänen ja ottaa puhelun numerolla 1. Jos matkapuhelimen vastaaja vastaa, puhelu lasketaan vastaamattomaksi.';

  @override
  String get forwardingMobileNumber => 'Matkapuhelinnumero';

  @override
  String get forwardingMobileNumberHint =>
      'Numero, johon Oma matkapuhelin soittaa. Puhelu lähtee kuin itse soittamasi puhelu, puhelunestosi mukaan.';

  @override
  String get forwardingMobileTitle => 'Oma matkapuhelin';

  @override
  String get forwardingMultipleCalls => 'Ota vastaan muita puheluita puhelun aikana';

  @override
  String get forwardingMultipleCallsHint => 'Pois: kun olet puhelussa, uudet puhelut noudattavat varattu-sääntöä.';

  @override
  String get forwardingNameCustom1 => 'Ensimmäisen oman tilan nimi';

  @override
  String get forwardingNameCustom2 => 'Toisen oman tilan nimi';

  @override
  String get forwardingNamesNote => 'Omat nimesi kahdelle omalle tilalle. Tyhjä käyttää puhelinjärjestelmän nimeä.';

  @override
  String get forwardingNamesTitle => 'Tilojen nimet';

  @override
  String get forwardingNoExtension =>
      'Tililläsi ei ole alanumeroa, joten sillä ei ole tilaa eikä siirtoja. Pyydä sellaista ylläpitäjältä.';

  @override
  String get forwardingOfficeHoursTitle => 'Aukioloajat';

  @override
  String get forwardingPickPlace => 'Valitse kohde';

  @override
  String get forwardingPush => 'Ilmoita sovelluksille saapuvista puheluista';

  @override
  String get forwardingQueues => 'Jonot';

  @override
  String get forwardingQueuesHint =>
      'Mitä tämä tila tekee jonokirjautumisillesi. Uloskirjaus vie sinut pois jonoistasi ja takaisin, kun valitset tilan, joka ei kirjaa ulos.';

  @override
  String get forwardingQueuesKeep => 'Pidä ennallaan';

  @override
  String get forwardingQueuesLogIn => 'Kirjaa minut jonoihini';

  @override
  String get forwardingQueuesLogOut => 'Kirjaa minut ulos jonoistani';

  @override
  String get forwardingRebound => 'Soita täällä uudelleen, jos siellä ei vastata';

  @override
  String get forwardingRingDevices => 'Soita laitteisiini';

  @override
  String get forwardingRingDevicesHint => 'Pois lähettää jokaisen puhelun heti ei vastausta -sääntöön.';

  @override
  String get forwardingRingMobile => 'Soita samalla matkapuhelimeeni';

  @override
  String get forwardingRingMobileHint => 'Tarvitsee alla matkapuhelinnumeron.';

  @override
  String get forwardingRingSeconds => 'Soittoaika sekunteina';

  @override
  String get forwardingRingSecondsHint =>
      'Kuinka kauan laitteet soivat, ennen kuin puhelu lasketaan vastaamattomaksi. 0 käyttää alanumeron soittoaikaa.';

  @override
  String get forwardingRingSecondsInvalid => 'Soittoaika on 0 tai 5–600 sekuntia.';

  @override
  String get forwardingRulesNote =>
      'Valitse tila ja kerro, minne sen puhelut menevät. Tämän puhelinjärjestelmän ja ulkopuoliset soittajat voivat mennä eri paikkoihin.';

  @override
  String get forwardingRulesTitle => 'Siirrot tilan mukaan';

  @override
  String get forwardingSameForAll => 'Sama kaikille soittajille';

  @override
  String get forwardingSave => 'Tallenna siirrot';

  @override
  String get forwardingSaveFailed => 'Siirtoja ei voitu tallentaa.';

  @override
  String get forwardingSaved => 'Siirrot tallennettu.';

  @override
  String get forwardingSendTo => 'Lähetä puhelut';

  @override
  String get forwardingSkipHolidays => 'Ei pyhäpäivinä';

  @override
  String get forwardingStatusCustom1 => 'Lounas';

  @override
  String get forwardingStatusCustom2 => 'Työmatka';

  @override
  String get forwardingTargetBusy => 'Varattu-ääni';

  @override
  String get forwardingTargetCallFlow => 'Puhelunkulku';

  @override
  String get forwardingTargetExtension => 'Toinen alanumero';

  @override
  String get forwardingTargetExternal => 'Ulkoinen numero';

  @override
  String get forwardingTargetFax => 'Faksilaatikko';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'Tilan $status säännöstä puuttuu alanumero tai numero.';
  }

  @override
  String get forwardingTargetMenu => 'Valikko';

  @override
  String get forwardingTargetMissing => 'Valitse alanumero tai anna numero.';

  @override
  String get forwardingTargetMyMobile => 'Oma matkapuhelin';

  @override
  String get forwardingTargetNone => 'Ei minnekään, lopeta puhelu';

  @override
  String get forwardingTargetQueue => 'Jono';

  @override
  String get forwardingTargetRingGroup => 'Soittoryhmä';

  @override
  String get forwardingTargetUnknown => 'Kohde, jota et näe';

  @override
  String get forwardingTargetVoicemail => 'Vastaaja';

  @override
  String get forwardingTo => 'Asti';

  @override
  String forwardingUntilLine(String at, String status) {
    return '$at asti, sitten $status';
  }

  @override
  String get forwardingWhenBreak => 'Taukojen aikana';

  @override
  String get forwardingWhenBusy => 'Kun varattu';

  @override
  String get forwardingWhenBusyHint => 'Kun et ota enempää puheluita tai hylkäät puhelun.';

  @override
  String get forwardingWhenClosed => 'Aukioloaikojen ulkopuolella';

  @override
  String get forwardingWhenHoliday => 'Pyhäpäivinä';

  @override
  String get forwardingWhenNoAnswer => 'Kun kukaan ei vastaa';

  @override
  String get forwardingWhenNoAnswerHint => 'Soittoajan jälkeen tai heti, jos mikään laite ei soi.';

  @override
  String get forwardingWhenOpen => 'Aukioloaikana';

  @override
  String get forwardingWhenTimes => 'Tiettyinä päivinä ja aikoina';

  @override
  String get forwardingWhenUnregistered => 'Kun mikään laite ei ole verkossa';

  @override
  String get forwardingWhenUnregisteredHint =>
      'Kun mikään puhelimistasi, sovelluksistasi tai verkkopuhelimistasi ei ole kirjautunut.';

  @override
  String get hold => 'Pito';

  @override
  String get keypad => 'Näppäimistö';

  @override
  String get knockAdmit => 'Päästä sisään';

  @override
  String knockCount(String count) {
    return 'Odottaa: $count';
  }

  @override
  String get knockDeny => 'Hylkää';

  @override
  String get knockFailed => 'Se ei onnistunut. Yritä uudelleen.';

  @override
  String get knockJoin => 'Liity';

  @override
  String knockMore(String count) {
    return 'Odottajia lisäksi: $count';
  }

  @override
  String get knockNone => 'Kukaan ei odota nyt';

  @override
  String get knockNotice => 'Joku odottaa kokoustasi';

  @override
  String get knockPersonal => 'Henkilökohtainen huone';

  @override
  String get knockTitle => 'Kokouksiasi odottavat';

  @override
  String get microphone => 'Mikrofoni';

  @override
  String get mute => 'Mykistä';

  @override
  String get password => 'Salasana';

  @override
  String get phoneDeviceDisabled => 'Puhelut on kytketty pois tältä laitteelta. Pyydä ylläpitäjää kytkemään ne päälle.';

  @override
  String get phoneDeviceRemoved =>
      'Tämä laite poistettiin. Yhdistä uudelleen, jotta voit soittaa ja vastata puheluihin täällä.';

  @override
  String get phoneNoCalls => 'Tällä laitteella ei voi juuri nyt puhua puheluita.';

  @override
  String get phoneReplaced => 'Puhelin avattiin tämän sovelluksen toisessa kopiossa.';

  @override
  String get phoneServerRefused => 'Palvelin ei hyväksynyt tätä laitetta.';

  @override
  String get phoneSetupCopy => 'Kopioi linkki';

  @override
  String get phoneSetupExpired => 'Käyttöönottolinkki on vanhentunut.';

  @override
  String get phoneSetupHide => 'Piilota';

  @override
  String get phoneSetupLink => 'Puhelinsovelluksen käyttöönottolinkki';

  @override
  String get phoneSetupQr => 'Puhelinsovelluksen käyttöönoton QR-koodi';

  @override
  String get phoneSetupReplace => 'Korvaa';

  @override
  String get phoneSetupScan =>
      'Skannaa tämä koodi NeoPBX-sovelluksessa. Linkki toimii kerran ja vanhenee viidessä minuutissa.';

  @override
  String get phoneSetupShow => 'Näytä QR-koodi';

  @override
  String get phoneSetupTitle => 'Ota puhelinsovellus käyttöön';

  @override
  String get phoneSignInUnreadable =>
      'Sovellus ei voi lukea tallennettua kirjautumista. Avaa avainnippu tai kirjaudu uudelleen.';

  @override
  String get pushCheckBattery => 'Virransäästö voi estää puheluiden soimisen, kun NeoPBX on taustalla.';

  @override
  String get pushCheckDoNotDisturb =>
      'Älä häiritse -tila pidättää puhelut. Salli puhelut keneltä tahansa, jotta ne soivat.';

  @override
  String get pushCheckFullScreen => 'Puhelut eivät voi täyttää näyttöä, kun puhelin on lukittu.';

  @override
  String get pushCheckMicrophone => 'Mikrofoni on pois päältä NeoPBX:ltä. Toinen osapuoli ei kuule sinua.';

  @override
  String get pushCheckNotifications =>
      'Ilmoitukset ovat pois päältä NeoPBX:ltä. Puhelut eivät ehkä näy, kun sovellus on suljettu.';

  @override
  String get pushChecksOk => 'Mikään tässä puhelimessa ei estä puheluiden soimista.';

  @override
  String get pushChecksText => 'Tarkista, että puhelut tulevat tähän puhelimeen, kun NeoPBX on suljettu.';

  @override
  String get pushChecksTitle => 'Puhelut, kun sovellus on suljettu';

  @override
  String get pushEndedOffline => 'Puhelu päättyi, kun tämä puhelin oli offline-tilassa.';

  @override
  String get pushNewFax => 'Uusi faksi';

  @override
  String get pushNewVoicemail => 'Uusi vastaajaviesti';

  @override
  String get pushOnlyWhileOpen =>
      'Tässä versiossa ei ole push-palvelua, joten puhelut tulevat vain, kun NeoPBX on auki.';

  @override
  String get pushProvisionalCaller => 'NeoPBX-puhelu';

  @override
  String get pushTestButton => 'Lähetä testipuhelu tähän puhelimeen';

  @override
  String get pushTestCallName => 'NeoPBX-testipuhelu';

  @override
  String get pushTestLost =>
      'Testipuhelu lähti puhelinjärjestelmästä, mutta ei tullut tähän puhelimeen. Tarkista yllä olevat kohdat.';

  @override
  String get pushTestRang => 'Testipuhelu soi tässä puhelimessa.';

  @override
  String get pushTestRefused =>
      'Push-palvelu hylkäsi testipuhelun. Pyydä ylläpitäjää tarkistamaan push-välityspalvelin.';

  @override
  String get pushTestSent => 'Sulje sovellus tai lukitse puhelin nyt. Testipuhelu soi 10 sekunnin kuluttua.';

  @override
  String get pushTestUnknown => 'Puhelinjärjestelmä ei pysty kertomaan, mitä testipuhelulle tapahtui.';

  @override
  String get pushTestWaiting => 'Testipuhelu on tulossa.';

  @override
  String get queuesActionFailed => 'Se ei onnistunut. Yritä uudelleen.';

  @override
  String get queuesEndBreak => 'Lopeta tauko';

  @override
  String get queuesLogInAll => 'Kirjaa kaikkiin';

  @override
  String get queuesLogOutAll => 'Kirjaa ulos kaikista';

  @override
  String get queuesLoggedIn => 'Kirjautunut';

  @override
  String queuesLoggedInTo(String name) {
    return 'Kirjautunut jonoon $name';
  }

  @override
  String get queuesMineFailed => 'Jonojasi ei voitu ladata.';

  @override
  String get queuesOnBreakSince => 'Tauolla alkaen';

  @override
  String get queuesStateAvailable => 'Vapaa';

  @override
  String get queuesStateBusy => 'Puhelussa';

  @override
  String get queuesStateLoggedOut => 'Kirjautunut ulos';

  @override
  String get queuesStateOnBreak => 'Tauolla';

  @override
  String get queuesStateRinging => 'Soi';

  @override
  String get queuesStateWrapUp => 'Jälkikäsittely';

  @override
  String get queuesTakeBreak => 'Pidä tauko';

  @override
  String get queuesTitle => 'Omat jononi';

  @override
  String get readOnlyPage => 'Voit katsoa tätä sivua, mutta et muuttaa sitä.';

  @override
  String get recentAddContact => 'Lisää yhteystietoihin';

  @override
  String get recentAll => 'Kaikki';

  @override
  String get recentCallBack => 'Soita takaisin';

  @override
  String get recentContactsDenied => 'Salli yhteystiedot puhelimen asetuksissa tallentaaksesi tämän numeron.';

  @override
  String get recentCopyNumber => 'Kopioi numero';

  @override
  String get recentDetailFailed => 'Puhelun tietoja ei voitu ladata.';

  @override
  String get recentEarpiece => 'Kuuloke';

  @override
  String get recentElsewhere => 'Joku muu vastasi';

  @override
  String get recentEmptyIncoming => 'Ei saapuneita puheluita.';

  @override
  String get recentEmptyMissed => 'Ei vastaamattomia puheluita.';

  @override
  String get recentEmptyOutgoing => 'Ei soitettuja puheluita.';

  @override
  String get recentEmptyText => 'Puhelut, jotka soitat ja vastaanotat millä tahansa laitteellasi, näkyvät tässä.';

  @override
  String get recentEmptyTitle => 'Ei vielä puheluita';

  @override
  String get recentFactCall => 'Puhelu';

  @override
  String get recentFactDevice => 'Laite';

  @override
  String get recentFactLength => 'Kesto';

  @override
  String get recentFactLine => 'Linja';

  @override
  String get recentFactQuality => 'Laatu';

  @override
  String get recentFactQueue => 'Jono';

  @override
  String get recentFactWhen => 'Milloin';

  @override
  String get recentHelpLine => 'Auttava puhelin';

  @override
  String get recentHiddenNumber => 'Salainen numero';

  @override
  String get recentIncoming => 'Saapuva';

  @override
  String get recentLoadFailed => 'Puheluita ei voitu ladata.';

  @override
  String get recentLoadMore => 'Lataa lisää';

  @override
  String get recentMissed => 'Vastaamaton';

  @override
  String get recentMissedAsFax => 'Vastaamaton puhelu, kuulosti faksilaitteelta';

  @override
  String get recentNoExtension => 'Tililläsi ei ole vielä alanumeroa.';

  @override
  String get recentOpenDialPad => 'Avaa näppäimistö';

  @override
  String get recentOutgoing => 'Lähtevä';

  @override
  String get recentPause => 'Keskeytä';

  @override
  String get recentPlay => 'Toista';

  @override
  String get recentPlayerFailed => 'Ääntä ei voitu toistaa.';

  @override
  String get recentPosition => 'Kohta';

  @override
  String get recentRecordingForbidden => 'Et voi kuunnella tallenteita tällä palvelimella.';

  @override
  String get recentRecordingProcessing => 'Tallennetta valmistellaan.';

  @override
  String get recentRecordingTitle => 'Tallenne';

  @override
  String get recentSavedContact => 'Tallennettu yhteystietoihin';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Puhuja $channel';
  }

  @override
  String get recentSummaryTitle => 'Tiivistelmä';

  @override
  String get recentTranscribe => 'Litteroi';

  @override
  String get recentTranscriptLoadFailed => 'Litterointia ei voitu ladata.';

  @override
  String get recentTranscriptNone => 'Litterointia ei ole.';

  @override
  String get recentTranscriptPending => 'Litterointia tehdään.';

  @override
  String get recentTranscriptSilent => 'Siinä ei puhunut kukaan.';

  @override
  String get recentTranscriptTitle => 'Litterointi';

  @override
  String get record => 'Nauhoita';

  @override
  String get recordingsActionFailed => 'Se ei onnistunut. Yritä uudelleen.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from – $to';
  }

  @override
  String get recordingsDelete => 'Poista';

  @override
  String get recordingsDeleteConfirm => 'Tallenne poistetaan palvelimelta ja arkistosta. Tätä ei voi perua.';

  @override
  String get recordingsDeleteTitle => 'Poistetaanko tämä tallenne?';

  @override
  String get recordingsEmpty => 'Yhtään puhelua ei ole vielä tallennettu.';

  @override
  String get recordingsLoadFailed => 'Tallenteita ei voitu ladata.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: ei tallennettu';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: ei tallennettu alkaen $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: ei tallennettu $from–$to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: ei tallennettu ennen $to';
  }

  @override
  String get recordingsNotPlayable => 'Tällä tallenteella ei ole toistettavaa tiedostoa.';

  @override
  String get recordingsTitle => 'Tallenteet';

  @override
  String get recoveryCode => 'Palautuskoodi';

  @override
  String get refresh => 'Päivitä';

  @override
  String get retry => 'Yritä uudelleen';

  @override
  String get save => 'Tallenna';

  @override
  String get sessionsAppHeading => 'Sovellusistunnot';

  @override
  String get sessionsBrowserHeading => 'Selainistunnot';

  @override
  String get sessionsBrowserWebOnly => 'Selainistuntoja voi tarkastella ja lopettaa vain verkkokonsolissa.';

  @override
  String get sessionsEmpty => 'Ei istuntoja.';

  @override
  String get sessionsEnd => 'Lopeta';

  @override
  String get sessionsEndFailed => 'Istuntoa ei voitu lopettaa.';

  @override
  String get sessionsEndThisPhone =>
      'Tämä kirjaa tämän puhelimen ulos tästä puhelinjärjestelmästä. Voit kirjautua myöhemmin uudelleen.';

  @override
  String sessionsLastSeen(String time) {
    return 'Viimeksi aktiivinen: $time';
  }

  @override
  String get sessionsLoadFailed => 'Istuntoja ei voitu ladata.';

  @override
  String get sessionsOwnNote => 'Missä tilisi on nyt kirjautuneena.';

  @override
  String get sessionsSignOutEverywhere => 'Kirjaudu ulos kaikkialta…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Tilisi jokainen istunto päättyy, myös tämä. Sen jälkeen kirjaudut uudelleen.';

  @override
  String sessionsStartedAt(String date) {
    return 'Kirjautunut $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Kirjautunut $date osoitteesta $ip';
  }

  @override
  String get sessionsTitle => 'Istunnot';

  @override
  String get sessionsUnknownDevice => 'Tuntematon selain';

  @override
  String get settingsAbout => 'Tietoja';

  @override
  String get settingsAllowNotifications => 'Salli ilmoitukset';

  @override
  String get settingsAppLock => 'Sovelluslukitus';

  @override
  String get settingsAppLock15m => '15 minuuttia';

  @override
  String get settingsAppLock1m => '1 minuutti';

  @override
  String get settingsAppLock30m => '30 minuuttia';

  @override
  String get settingsAppLock5m => '5 minuuttia';

  @override
  String get settingsAppLockAfter => 'Lukitse ajan kuluttua';

  @override
  String get settingsAppLockHint =>
      'Lukitsee sovelluksen avaamisen sormenjäljellä, kasvojentunnistuksella tai puhelimen näytön lukituksella ja piilottaa sisällön sovellusvaihtajassa. Saapuvat puhelut ja ilmoitukset näkyvät edelleen.';

  @override
  String get settingsAppLockImmediately => 'Heti';

  @override
  String get settingsAppLockUnavailable =>
      'Ota ensin sormenjälki, kasvojentunnistus tai näytön lukitus käyttöön puhelimen asetuksissa.';

  @override
  String get settingsAppLockedReason => 'Avaa NeoPBX';

  @override
  String get settingsAppLockedTitle => 'NeoPBX on lukittu';

  @override
  String get settingsAppUnlock => 'Avaa lukitus';

  @override
  String get settingsAppearance => 'Ulkoasu';

  @override
  String get settingsCallWaiting => 'Koputus';

  @override
  String get settingsCalls => 'Puhelut';

  @override
  String get settingsClose => 'Sulje asetukset';

  @override
  String get settingsDefaultRoute => 'Oletusäänireitti';

  @override
  String get settingsDeviceOffline => 'Offline';

  @override
  String get settingsDeviceOnline => 'Online';

  @override
  String get settingsDevicesEmpty => 'Ei rekisteröityjä laitteita.';

  @override
  String get settingsDevicesHeading => 'Rekisteröidyt laitteet';

  @override
  String get settingsDevicesNoPermission =>
      'Vain järjestelmänvalvojat voivat nähdä tämän puhelinjärjestelmän laitteet.';

  @override
  String get settingsDiagnostics => 'Tallenna diagnostiikka';

  @override
  String get settingsDiagnosticsFailed => 'Diagnostiikkatiedostoa ei voitu tallentaa.';

  @override
  String get settingsDiagnosticsHint => 'Kirjoittaa tiedoston ilman tunnisteita, puhelinnumeroita tai nimiä.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Diagnostiikka tallennettu polkuun $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Jos puhelu meni pieleen, tallenna tämä heti sen jälkeen ja lähetä tiedosto puhelinjärjestelmänne ylläpitäjälle.';

  @override
  String get settingsForwarding => 'Soitonsiirto';

  @override
  String get settingsForwardingTitle => 'Tila ja soitonsiirto';

  @override
  String get settingsGallery => 'Komponenttigalleria';

  @override
  String get settingsInputLevel => 'Tulotaso';

  @override
  String get settingsLanguage => 'Kieli';

  @override
  String get settingsLicences => 'Lisenssit';

  @override
  String get settingsLicencesNotices => 'Kolmansien osapuolten ilmoitukset';

  @override
  String get settingsLicencesPackages => 'Paketit';

  @override
  String get settingsMoveDown => 'Siirrä alas';

  @override
  String get settingsMoveUp => 'Siirrä ylös';

  @override
  String get settingsNoiseDefault => 'Melunvaimennus oletuksena';

  @override
  String get settingsNotifications => 'Ilmoitukset';

  @override
  String get settingsNotifyCalls => 'Saapuvat puhelut';

  @override
  String get settingsNotifyFax => 'Faksit';

  @override
  String get settingsNotifyHidePreview => 'Piilota lähettäjä ja viestin teksti';

  @override
  String get settingsNotifyHidePreviewHint => 'Näyttää vain NeoPBX ja Uusi viesti, ilman pikavastausta.';

  @override
  String get settingsNotifyMeetings => 'Kokoukset';

  @override
  String get settingsNotifyMessages => 'Viestit';

  @override
  String get settingsNotifyMissed => 'Vastaamattomat puhelut';

  @override
  String get settingsNotifyOngoing => 'Käynnissä olevat puhelut';

  @override
  String get settingsNotifyPermissionOff => 'Ilmoitukset ovat pois päältä puhelimen asetuksissa.';

  @override
  String get settingsNotifyVoicemail => 'Vastaaja';

  @override
  String get settingsOpenPhoneSettings => 'Avaa puhelimen asetukset';

  @override
  String get settingsPermissionDefault => 'Ei vielä kysytty';

  @override
  String get settingsPermissionDenied => 'Estetty';

  @override
  String get settingsPermissionGranted => 'Sallittu';

  @override
  String get settingsPhoneCallList => 'Näytä puhelut puhelimen omassa puhelulokissa';

  @override
  String get settingsPhoneSystemActive => 'Numeronäppäimistö soittaa tästä';

  @override
  String get settingsPhoneSystemName => 'Nimi tässä puhelimessa';

  @override
  String get settingsPhoneSystemRename => 'Nimeä uudelleen';

  @override
  String get settingsPhoneSystemRenameTitle => 'Nimeä puhelinjärjestelmä uudelleen';

  @override
  String get settingsPlayTone => 'Toista soittoääni';

  @override
  String get settingsRemove => 'Poista tästä puhelimesta';

  @override
  String get settingsRemoveEmergency => 'Hätäpuhelu on käynnissä. Lopeta puhelu ensin.';

  @override
  String get settingsRemoveText =>
      'Sovellus kirjautuu ulos ja unohtaa tämän puhelinjärjestelmän. Voit lisätä sen myöhemmin uudelleen.';

  @override
  String settingsRemoveTitle(String name) {
    return 'Poistetaanko $name?';
  }

  @override
  String get settingsRingTone => 'Soittoääni';

  @override
  String get settingsRingToneSystem => 'Puhelimen oletus';

  @override
  String get settingsRouteBluetooth => 'Bluetooth tai kuulokkeet';

  @override
  String get settingsRouteEarpiece => 'Puhelin';

  @override
  String get settingsRouteSpeaker => 'Kaiutin';

  @override
  String get settingsRunSetup => 'Suorita käyttöönotto uudelleen';

  @override
  String get settingsSameAsPhone => 'Sama kuin puhelimessa';

  @override
  String get settingsSecurity => 'Suojaus';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: palvelin $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: versio ei saatavilla';
  }

  @override
  String get settingsSessionsAndDevices => 'Istunnot ja laitteet';

  @override
  String get settingsSessionsThisPhone => 'Tämä puhelin';

  @override
  String get settingsSignInAgain => 'Kirjaudu uudelleen';

  @override
  String get settingsSignOutAfterCall => 'Kirjautuu ulos, kun puhelu päättyy.';

  @override
  String get settingsSignOutNotDeleted =>
      'Kirjauduttu ulos. Tallennettua kirjautumista ei vielä voitu poistaa tältä laitteelta. NeoPBX yrittää uudelleen.';

  @override
  String get settingsSignOutPhone => 'Kirjaudu ulos tästä puhelimesta';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Et saa enää puheluita järjestelmästä $name tähän puhelimeen ennen kuin kirjaudut uudelleen sisään.';
  }

  @override
  String get settingsSmartPaste => 'Älykäs liittäminen';

  @override
  String get settingsSmartPasteHint => 'Tarjoa soittamista tai liittämistä, kun leikepöydällä on puhelinnumero.';

  @override
  String get settingsStaySignedIn => 'Pysy kirjautuneena';

  @override
  String get settingsStopTest => 'Lopeta';

  @override
  String get settingsTestMic => 'Testaa mikrofonia';

  @override
  String get settingsTestSpeaker => 'Toista testiääni';

  @override
  String get settingsTitle => 'Asetukset';

  @override
  String get settingsToneBright => 'Kirkas';

  @override
  String get settingsToneChord => 'Sointu';

  @override
  String get settingsToneClassic => 'Klassinen';

  @override
  String get settingsToneSoft => 'Pehmeä';

  @override
  String settingsVersion(String version) {
    return 'Versio $version';
  }

  @override
  String get settingsVibration => 'Värinä';

  @override
  String get setupAudioText => 'Sano jotain. Palkki liikkuu, kun mikrofoni kuulee sinut.';

  @override
  String get setupAudioTitle => 'Testaa ääni';

  @override
  String get setupMicAllow => 'Salli mikrofoni';

  @override
  String get setupMicAllowed => 'Mikrofoni sallittu.';

  @override
  String get setupMicText =>
      'NeoPBX tarvitsee mikrofonin puheluiden soittamiseen ja vastaanottamiseen. Ääntä lähetetään vain puhelun aikana.';

  @override
  String get setupNotificationsAllowed => 'Ilmoitukset sallittu.';

  @override
  String get setupNotificationsText => 'NeoPBX käyttää ilmoituksia saapuvista puheluista, viesteistä ja vastaajasta.';

  @override
  String get setupPlayTestSound => 'Toista testiääni';

  @override
  String get setupSkip => 'Ohita';

  @override
  String get setupStart => 'Aloita';

  @override
  String setupStep(String current, String total) {
    return 'Vaihe $current/$total';
  }

  @override
  String get setupSystemText =>
      'Numeronäppäimistön puhelut kulkevat tämän puhelinjärjestelmän kautta. Voit lisätä toisen myöhemmin Asetuksista.';

  @override
  String get setupSystemTitle => 'Valitse puhelinjärjestelmäsi';

  @override
  String get signIn => 'Kirjaudu sisään';

  @override
  String get signInAddressNotAllowed => 'Tähän puhelinjärjestelmään ei saa yhteyttä osoitteestasi.';

  @override
  String get signInCode => 'Koodi';

  @override
  String get signInCodeText =>
      'Avaa todennussovellus ja anna kuusi numeroa, jotka se näyttää tälle puhelinjärjestelmälle.';

  @override
  String get signInCodeTitle => 'Anna koodi';

  @override
  String get signInEnrolAccountNote =>
      'Varmista ennen jatkamista, että luotat tähän puhelinjärjestelmään. Puhelin kirjautuu tilille, joka loi koodin.';

  @override
  String get signInEnrolCameraDenied =>
      'Salli kameran käyttö puhelimen asetuksissa skannataksesi QR-koodin, tai tuo asetustiedosto sen sijaan.';

  @override
  String get signInEnrolCameraUnavailable => 'Tässä laitteessa ei ole kameraa. Tuo asetustiedosto sen sijaan.';

  @override
  String get signInEnrolConfirm => 'Kirjaudu tähän puhelinjärjestelmään';

  @override
  String get signInEnrolExpired =>
      'Tämä käyttöönottokoodi on vanhentunut tai jo käytetty. Luo uusi verkkokonsolissa ja yritä uudelleen.';

  @override
  String get signInEnrolInvalid => 'Käyttöönottokoodi tai tiedosto ei kelpaa.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Tässä puhelimessa on jo tili $account tässä puhelinjärjestelmässä. Jatkaminen korvaa sen kirjautumisen.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Puhelinjärjestelmä: $host';
  }

  @override
  String get signInEnrolTitle => 'Vahvista käyttöönotto';

  @override
  String get signInErrorUnknown => 'Jokin meni pieleen. Yritä uudelleen.';

  @override
  String get signInImportFile => 'Tuo asetustiedosto';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Tili: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Tämä koodi ei toimi. Pyydä uusi henkilöltä, joka antoi sen sinulle.';

  @override
  String get signInInviteNeedsBrowser =>
      'Tämä puhelinjärjestelmä vaatii toisen tekijän, jota tämä sovellus ei voi ottaa käyttöön. Avaa linkki selaimessa, valitse salasana ja kirjaudu sitten tässä.';

  @override
  String get signInInviteNote =>
      'Jatka vain, jos tämä olet sinä ja luotat tähän puhelinjärjestelmään. Seuraavaksi valitset, miten kirjaudut.';

  @override
  String get signInInviteTitle => 'Kutsusi';

  @override
  String get signInMustEnrol =>
      'Puhelinjärjestelmäsi vaatii ensin toisen tekijän. Ota se käyttöön verkkokonsolissa ja kirjaudu sitten tässä.';

  @override
  String get signInNoKeyring =>
      'Tässä tietokoneessa ei ole avainnippua, joka säilyttäisi kirjautumisesi turvassa. Ota käyttöön GNOME Keyring tai KWallet ja yritä uudelleen.';

  @override
  String get signInNoMethods => 'Tämä puhelinjärjestelmä ei tarjoa tapaa kirjautua tällä sovelluksella.';

  @override
  String get signInOtherAddress => 'Käytä toista osoitetta';

  @override
  String get signInPasskey => 'Kirjaudu pääsyavaimella';

  @override
  String get signInPasskeyFailed => 'Kirjautuminen pääsyavaimella ei onnistunut.';

  @override
  String get signInPasskeyNone => 'Tästä puhelimesta ei löytynyt pääsyavainta tälle puhelinjärjestelmälle.';

  @override
  String signInPresetServer(String host) {
    return 'Ylläpitäjäsi on asettanut tämän palvelimen: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Kirjaudu palvelulla $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'Kirjautuminen palvelun $name kautta ei päättynyt.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Tämä puhelinjärjestelmä ei vielä voi kirjata sovellusta sisään palvelun $name kautta. Kirjaudu salasanallasi tai kysy ylläpitäjältäsi.';
  }

  @override
  String get signInRecoverySaved => 'Tallensin ne';

  @override
  String get signInRecoveryText =>
      'Kukin koodi kirjaa sinut sisään kerran, jos kadotat tämän puhelimen. Säilytä ne turvassa. Näet ne vain nyt.';

  @override
  String get signInRecoveryTitle => 'Tallenna palautuskoodisi';

  @override
  String get signInScanQr => 'Skannaa QR-koodi';

  @override
  String get signInSessionAfterCall => 'Istuntosi päättyi. Kirjaudu uudelleen tämän puhelun jälkeen.';

  @override
  String get signInSessionEnded => 'Istuntosi päättyi palvelimella, joten sinun on kirjauduttava uudelleen.';

  @override
  String get signInSessionMigrated => 'Sovellus päivitti kirjautumistavan, joten sinun on kirjauduttava uudelleen.';

  @override
  String get signInSessionNotSaved =>
      'Uutta kirjautumista ei voitu tallentaa tähän laitteeseen. Avaa laitteen tai sen avainnipun lukitus, tarkista tallennustila ja kirjaudu sitten uudelleen.';

  @override
  String get signInSessionReused =>
      'Tämän kirjautumisen vanhempaa kopiota käytettiin, joten se lopetettiin turvallisuussyistä. Kirjaudu uudelleen ja tarkista Istunnot-kohdasta laitteet, joita et tunne.';

  @override
  String get signInSessionUnknown => 'Tämä puhelinjärjestelmä ei enää tunne tätä kirjautumista. Kirjaudu uudelleen.';

  @override
  String get signInSetupNewPassword => 'Uusi salasana';

  @override
  String get signInSetupPasskey => 'Käytä pääsyavainta tässä puhelimessa';

  @override
  String get signInSetupPasswordMismatch => 'Salasanat eroavat toisistaan.';

  @override
  String get signInSetupRepeatPassword => 'Toista salasana';

  @override
  String get signInSetupSavePassword => 'Tallenna salasana';

  @override
  String get signInSetupText => 'Tästä lähtien kirjaudut tällä. Kukaan muu ei saa sitä tietää, ei edes ylläpitäjäsi.';

  @override
  String get signInSetupTitle => 'Valitse, miten kirjaudut';

  @override
  String signInTitle(String name) {
    return 'Kirjaudu: $name';
  }

  @override
  String get signInUseAppCode => 'Käytä sovelluksen koodia';

  @override
  String get signInUseRecovery => 'Käytä palautuskoodia';

  @override
  String get signOut => 'Kirjaudu ulos';

  @override
  String get speaker => 'Kaiutin';

  @override
  String get speechMakeTranscript => 'Litteroi';

  @override
  String get speechMakeTranscriptAgain => 'Litteroi uudelleen';

  @override
  String get speechSummaryPending => 'Tiivistelmää kirjoitetaan.';

  @override
  String get speechSummaryTitle => 'Tiivistelmä';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Ei litterointia: $reason';
  }

  @override
  String get speechTranscriptPending => 'Litterointia tehdään.';

  @override
  String get speechTranscriptSilent => 'Siinä ei puhunut kukaan.';

  @override
  String get speechTranscriptTitle => 'Litterointi';

  @override
  String get statusActive => 'Aktiivinen';

  @override
  String get statusAvailable => 'Tavoitettavissa';

  @override
  String get statusAvailableDetail => 'Puhelut soivat kaikilla laitteillasi';

  @override
  String get statusAway => 'Poissa';

  @override
  String get statusAwayDetail => 'Puhelut soivat yhä, tiimi näkee, että olet poissa';

  @override
  String statusChange(String status) {
    return 'Tilasi: $status. Vaihda tila';
  }

  @override
  String get statusClear => 'Tyhjennä tila';

  @override
  String get statusCustomTime => 'Valitse aika';

  @override
  String get statusDnd => 'Älä häiritse';

  @override
  String get statusDndDetail => 'Puhelut menevät vastaajaan';

  @override
  String get statusDuration1h => '1 tunti';

  @override
  String get statusDuration2h => '2 tuntia';

  @override
  String get statusDuration30m => '30 minuuttia';

  @override
  String get statusDuration4h => '4 tuntia';

  @override
  String get statusDuration8h => '8 tuntia';

  @override
  String get statusNoRingDetail => 'Puhelut eivät soi laitteillasi';

  @override
  String get statusRevertTo => 'Vaihda sitten takaisin tilaan';

  @override
  String get statusSave => 'Tallenna';

  @override
  String get statusTitle => 'Tilasi';

  @override
  String statusUntilShort(String time) {
    return 'klo $time asti';
  }

  @override
  String get stayChannel => 'Yhteys';

  @override
  String get stayConnecting => 'Yhdistetään';

  @override
  String stayMissed(String time) {
    return 'NeoPBX oli pysäytetty. Puhelut eivät ole soineet tästä lähtien: $time.';
  }

  @override
  String get stayOffline => 'Puhelut eivät soi nyt';

  @override
  String get stayOpenAgain => 'Avaa NeoPBX, niin se yhdistää uudelleen.';

  @override
  String get stayReady => 'Valmis puheluihin';

  @override
  String get staySetting => 'Pysy yhteydessä puheluita varten';

  @override
  String get staySettingText =>
      'Tällä sovelluksella ei ole push-palvelua, joten se pysyy yhteydessä soidakseen suljettunakin. Se kuluttaa akkua.';

  @override
  String staySystemsAway(String names) {
    return 'Ei yhteyttä: $names';
  }

  @override
  String get stepUpCode => 'Sovelluksesi koodi';

  @override
  String get stepUpCodeHint => 'Tai yksi palautuskoodeistasi.';

  @override
  String get stepUpCodeRequired => 'Anna koodi.';

  @override
  String get stepUpConfirm => 'Vahvista';

  @override
  String get stepUpFailed => 'Salasana tai koodi on väärin.';

  @override
  String get stepUpMessage => 'Tämä muutos vaatii salasanasi uudelleen.';

  @override
  String get stepUpPasskey => 'Käytä pääsyavainta';

  @override
  String get stepUpPasskeyFailed => 'Se ei onnistunut. Suojausavain ilman PIN-koodia tarvitsee myös salasanasi.';

  @override
  String get stepUpPassword => 'Salasanasi';

  @override
  String get stepUpPasswordRequired => 'Anna salasanasi.';

  @override
  String stepUpProvider(String name) {
    return 'Vahvista palvelussa $name, että olet sinä. Se avautuu selaimeesi, ja sen jälkeen palaat sovellukseen.';
  }

  @override
  String get stepUpProviderContinue => 'Jatka';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Mikään tämän laitteen selain ei voinut avata palvelua $name. Asenna tai ota käyttöön selain ja yritä uudelleen.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name vahvisti, että olet sinä, mutta ei kertonut, milloin kirjauduit, joten NeoPBX ei voi hyväksyä sitä. Ylläpitäjän on annettava palvelun $name lähettää kirjautumisaika.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name ei pyytänyt sinua kirjautumaan uudelleen, joten se ei voinut vahvistaa, että olet sinä. Kirjaudu ulos palvelusta $name, kirjaudu sinne uudelleen ja yritä vielä kerran.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Kirjauduit palveluun $name jonkun toisen tunnuksilla. Kirjaudu sinne omilla tunnuksillasi ja yritä uudelleen.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name ei vahvistanut, että olet sinä. Kirjautuminen siellä peruttiin tai hylättiin.';
  }

  @override
  String get stepUpProviderSignedOut =>
      'Sinut kirjattiin sillä välin ulos. Kirjaudu uudelleen ja tee muutos vielä kerran.';

  @override
  String get stepUpProviderTooLate => 'Vahvistus kesti liian kauan. Yritä uudelleen.';

  @override
  String stepUpProviderUnavailable(String name) {
    return 'Palveluun $name ei saada juuri nyt yhteyttä. Yritä hetken kuluttua uudelleen.';
  }

  @override
  String get stepUpTitle => 'Vahvista, että se olet sinä';

  @override
  String get stop => 'Lopeta';

  @override
  String get systemsAdd => 'Lisää puhelinjärjestelmä';

  @override
  String systemsDetail(String name, String number) {
    return '$name, alanumero $number';
  }

  @override
  String get systemsHeading => 'Puhelinjärjestelmät';

  @override
  String get systemsSignedOut => 'Kirjautunut ulos';

  @override
  String get systemsTitle => 'Puhelinjärjestelmä';

  @override
  String get tabsChat => 'Chat';

  @override
  String get tabsContacts => 'Yhteystiedot';

  @override
  String get tabsFax => 'Faksi';

  @override
  String get tabsRecent => 'Viimeisimmät';

  @override
  String tabsRecentCount(String count) {
    return 'Viimeisimmät ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Viimeisimmät, $count vastaamatonta';
  }

  @override
  String get tabsTeam => 'Tiimi';

  @override
  String get tabsVoicemail => 'Vastaaja';

  @override
  String get teamAllDepartments => 'Kaikki osastot';

  @override
  String get teamChatAction => 'Chat';

  @override
  String get teamDepartment => 'Osasto';

  @override
  String get teamEmptyText => 'Kollegasi ja heidän tilansa näkyvät tässä.';

  @override
  String get teamEmptyTitle => 'Ei näytettäviä kollegoita';

  @override
  String get teamEveryone => 'Kaikki';

  @override
  String teamExtensionLine(String number) {
    return 'Alanumero $number';
  }

  @override
  String get teamFavourite => 'Suosikki';

  @override
  String get teamFavouriteFailed => 'Suosikkia ei voitu tallentaa. Yritä uudelleen.';

  @override
  String get teamFavourites => 'Suosikit';

  @override
  String get teamFavouritesOnly => 'Näytä vain suosikit';

  @override
  String get teamLoadFailed => 'Kollegoita ei voitu ladata.';

  @override
  String get teamNobodyMatches => 'Kukaan tiimissä ei vastaa hakua.';

  @override
  String get teamNumbers => 'Numerot';

  @override
  String get teamPresenceOffline => 'Offline';

  @override
  String get teamPresenceOnCall => 'Puhelussa';

  @override
  String get teamPresenceOnHold => 'Pidossa';

  @override
  String get teamPresenceRinging => 'Soi';

  @override
  String get teamQueueBreak => 'Tauolla';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, kukaan ei jonota';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count jonossa';
  }

  @override
  String get teamSearch => 'Hae tiimistä';

  @override
  String get teamStatusCustom1 => 'Lounas';

  @override
  String get teamStatusCustom2 => 'Työmatka';

  @override
  String get teamStatusNote => 'Tila';

  @override
  String get themeDark => 'Tumma';

  @override
  String get themeLight => 'Vaalea';

  @override
  String get today => 'Tänään';

  @override
  String get undo => 'Kumoa';

  @override
  String get updateAllow => 'Android kysyy kerran, saako NeoPBX asentaa omat päivityksensä.';

  @override
  String get updateAllowButton => 'Salli';

  @override
  String get updateBlocked => 'Tämä puhelin ei salli päivitystä. Kysy järjestelmänvalvojalta.';

  @override
  String get updateBusy => 'Ei puhelun aikana eikä faksin ollessa matkalla. Yritä sen jälkeen uudelleen.';

  @override
  String get updateByAdmin => 'Järjestelmänvalvojasi päivittää tämän sovelluksen.';

  @override
  String updateDeveloper(String version) {
    return 'Android ei hyväksynyt versiota $version: Google ei vielä tunne sen kehittäjää. Tällaiset sovellukset voi sallia puhelimen kehittäjäasetuksissa.';
  }

  @override
  String get updateInstall => 'Päivitä';

  @override
  String get updateInstallText =>
      'NeoPBX sulkeutuu hetkeksi. Puhelut soivat heti sen jälkeen taas, myös ennen kuin avaat sen.';

  @override
  String get updateLook => 'Etsi päivityksiä';

  @override
  String get updateLooking => 'Etsitään päivityksiä…';

  @override
  String get updateNetwork => 'Android ei voinut tarkistaa päivitystä. Yhdistä puhelin internetiin ja yritä uudelleen.';

  @override
  String get updateNoPackage => 'Uudessa versiossa ei ole pakettia tälle laitteelle.';

  @override
  String get updateNoSpace => 'Puhelimessa ei ole tarpeeksi tilaa päivitykselle.';

  @override
  String get updateOtherApp => 'NeoPBX:n asentanut sovellus myös päivittää sen.';

  @override
  String get updateOwnBuild => 'Tämä kopio ei ole NeoPBX:n tekemä, joten se ei saa siltä päivityksiä.';

  @override
  String updateReady(String version) {
    return 'Versio $version on valmis.';
  }

  @override
  String get updateTitle => 'Päivitykset';

  @override
  String get updateUpToDate => 'NeoPBX on ajan tasalla.';

  @override
  String updateWaitsWifi(String version) {
    return 'Versio $version on julkaistu. Se ladataan, kun puhelin on Wi-Fi-verkossa.';
  }

  @override
  String get updateWifiOnly => 'Lataa vain Wi-Fi-yhteydellä';

  @override
  String get username => 'Käyttäjätunnus';

  @override
  String get voicemailAccessDenied => 'Sinulla ei ole oikeutta nähdä tai muuttaa tätä vastaajaa.';

  @override
  String get voicemailActionFailed => 'Se ei onnistunut. Yritä uudelleen.';

  @override
  String get voicemailActiveGreeting => 'Käytössä oleva tervehdys';

  @override
  String get voicemailAudioFailed => 'Tallennetta ei voitu toistaa. Yritä uudelleen.';

  @override
  String get voicemailAudioOutput => 'Äänilähtö';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Äänilähtö: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Pois: soittajat eivät voi jättää viestejä';

  @override
  String get voicemailBoxPicker => 'Vastaaja';

  @override
  String get voicemailCallBack => 'Soita takaisin';

  @override
  String get voicemailChatUnavailable => 'Keskustelua tämän kollegan kanssa ei voitu avata.';

  @override
  String get voicemailColCaller => 'Soittaja';

  @override
  String get voicemailColLength => 'Kesto';

  @override
  String get voicemailColReceived => 'Vastaanotettu';

  @override
  String get voicemailDelete => 'Poista viesti';

  @override
  String get voicemailDeletedDone => 'Viesti poistettiin.';

  @override
  String get voicemailDeliveryAttach => 'Sähköposti, jossa tallenne';

  @override
  String get voicemailDeliveryAttachDelete => 'Sähköposti, jossa tallenne, ja sen jälkeen poisto';

  @override
  String get voicemailDeliveryNone => 'Ei sähköpostia';

  @override
  String get voicemailDeliveryNotify => 'Sähköposti, jossa linkki';

  @override
  String get voicemailEarpiece => 'Kuuloke';

  @override
  String get voicemailEmptyFiltered => 'Mikään viesti ei vastaa suodatinta.';

  @override
  String get voicemailEmptyText => 'Viestit sinulle ja vastaajat, joita saat kuunnella, näkyvät tässä.';

  @override
  String get voicemailEmptyTitle => 'Ei viestejä';

  @override
  String get voicemailFilterAll => 'Kaikki';

  @override
  String get voicemailFilterHeard => 'Kuunnellut';

  @override
  String get voicemailFilterNew => 'Uudet';

  @override
  String get voicemailForward => 'Välitä';

  @override
  String get voicemailForwardHint => 'Vastaaja saa kopion; tämä säilyttää viestin.';

  @override
  String get voicemailForwardPick => 'Valitse vastaaja';

  @override
  String get voicemailForwardTitle => 'Välitä viesti';

  @override
  String voicemailForwardedDone(String box) {
    return 'Kopio lähti kohteeseen $box.';
  }

  @override
  String get voicemailGreetingBusy => 'Puhelussa';

  @override
  String get voicemailGreetingBusyHint => 'Soi, kun olet toisessa puhelussa.';

  @override
  String get voicemailGreetingByPhone => 'Nauhoitettu puhelimella';

  @override
  String get voicemailGreetingDefault => 'Oletustiedote';

  @override
  String get voicemailGreetingDelete => 'Poista tervehdys';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Poistetaanko tervehdys $greeting? Oletustiedote soi taas.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Poistetaanko tämä tervehdys?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'Tervehdys $greeting poistettiin.';
  }

  @override
  String get voicemailGreetingName => 'Nimesi';

  @override
  String get voicemailGreetingNameHint => 'Sanotaan oletustiedotteessa numeron sijaan.';

  @override
  String get voicemailGreetingRecordedState => 'Nauhoitettu';

  @override
  String get voicemailGreetingTemporary => 'Tilapäinen';

  @override
  String get voicemailGreetingTemporaryHint => 'Soi muiden sijaan niin kauan kuin se on päällä, esimerkiksi lomalla.';

  @override
  String get voicemailGreetingUnavailable => 'Ei tavoitettavissa';

  @override
  String get voicemailGreetingUnavailableHint => 'Soi, kun kukaan ei vastaa tai yksikään puhelin ei ole verkossa.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'Tervehdys $greeting tallennettiin.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Ladattu';

  @override
  String get voicemailGreetingsFailed => 'Tervehdyksiä ei voitu ladata.';

  @override
  String get voicemailGroupAdmin => 'Vastaaja';

  @override
  String get voicemailGroupMenu => 'Soittovalikko';

  @override
  String get voicemailGroupMenuDesc => 'Valitse puhelimessa *97 tai soita ulkoa ja anna vastaaja ja sen PIN-koodi.';

  @override
  String get voicemailGroupTemporary => 'Tilapäinen tervehdys';

  @override
  String get voicemailHeadphones => 'Kuulokkeet';

  @override
  String get voicemailLanguageDe => 'Saksa';

  @override
  String get voicemailLanguageDefault => 'Kuten osastolla';

  @override
  String get voicemailLanguageEn => 'Englanti';

  @override
  String get voicemailListFailed => 'Viestejä ei voitu ladata.';

  @override
  String get voicemailListen => 'Kuuntele';

  @override
  String get voicemailLoadFailed => 'Vastaajiasi ei voitu ladata.';

  @override
  String get voicemailLoadMore => 'Näytä lisää';

  @override
  String get voicemailLockedUntil => 'Lukittu väärien PIN-koodien jälkeen asti';

  @override
  String get voicemailMailAddressInvalid => 'Anna kelvollinen sähköpostiosoite tai jätä kenttä tyhjäksi.';

  @override
  String get voicemailMarkHeard => 'Merkitse kuunnelluksi';

  @override
  String get voicemailMarkNew => 'Merkitse uudeksi';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX tarvitsee mikrofonin tervehdyksen äänittämiseen. Ota mikrofoni käyttöön NeoPBX-sovellukselle puhelimen asetuksissa ja yritä uudelleen.';

  @override
  String voicemailNewCount(String count) {
    return '$count uutta';
  }

  @override
  String get voicemailNoBox => 'Tililläsi ei ole alanumeroa, joten sillä ei ole vastaajaa.';

  @override
  String get voicemailNoForwardTargets => 'Muita vastaajia ei ole saatavilla edelleenlähetystä varten.';

  @override
  String get voicemailPause => 'Keskeytä';

  @override
  String get voicemailPinAgain => 'Sama PIN-koodi uudelleen';

  @override
  String get voicemailPinChange => 'Vaihda PIN-koodi…';

  @override
  String get voicemailPinChoose => 'Valitse PIN-koodi…';

  @override
  String get voicemailPinInvalid => 'Anna 4–12 numeroa.';

  @override
  String get voicemailPinMismatch => 'PIN-koodit eivät ole samat.';

  @override
  String get voicemailPinNew => 'Uusi PIN-koodi';

  @override
  String get voicemailPinRules =>
      'Vain numeroita, vähintään neljä. Toistuvat numerot, sarjat kuten 1234 ja alanumero hylätään.';

  @override
  String get voicemailPinSave => 'Tallenna PIN-koodi';

  @override
  String get voicemailPinSaved => 'PIN-koodi tallennettiin.';

  @override
  String get voicemailPinSetHelp => 'Vastaajalla on PIN-koodi.';

  @override
  String get voicemailPinUnsetHelp => 'Ilman PIN-koodia vastaaja aukeaa vain omista puhelimistaan.';

  @override
  String get voicemailPlay => 'Toista';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Toistonopeus: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Äänitä uudelleen';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'Äänitä $greeting';
  }

  @override
  String get voicemailRecording => 'Äänitetään';

  @override
  String get voicemailScrubPosition => 'Sijainti viestissä';

  @override
  String get voicemailSelectMessage => 'Valitse viesti kuunnellaksesi sen ja lukeaksesi tekstityksen.';

  @override
  String get voicemailSetDelivery => 'Sähköposti uusista viesteistä';

  @override
  String get voicemailSetDeliveryHelp => 'Menee alla olevaan osoitteeseen, muuten tilin osoitteeseen.';

  @override
  String get voicemailSetEnabled => 'Soittajat voivat jättää viestejä';

  @override
  String get voicemailSetEnabledHelp => 'Pois: kukaan ei tavoita vastaajaa ja viestivalo pysyy pimeänä.';

  @override
  String get voicemailSetLanguage => 'Tiedotteiden kieli';

  @override
  String get voicemailSetLanguageHelp => 'Mitä soittajat ja soittovalikko kuulevat.';

  @override
  String get voicemailSetLocked => 'Lukitus';

  @override
  String get voicemailSetMailAddress => 'Sähköpostiosoite';

  @override
  String get voicemailSetMailAddressHelp => 'Tyhjä: tilisi osoite.';

  @override
  String get voicemailSetPin => 'PIN-koodi';

  @override
  String get voicemailSetPlayCallerId => 'Kerro soittaja ennen viestiä';

  @override
  String get voicemailSetPlayReceivedAt => 'Kerro, milloin viesti tuli';

  @override
  String get voicemailSetSkipPin => 'Ei PIN-koodia omista puhelimistani';

  @override
  String get voicemailSetSkipPinHelp => '*97 jollakin laitteellasi avaa vastaajan heti.';

  @override
  String get voicemailSetTakeUnanswered => 'Ota puhelut, joihin kukaan ei vastaa';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Kun mikään siirtosääntö ei ota puhelua, johon ei vastata, joka on varattu tai joka ei löydä puhelinta, se päätyy tänne.';

  @override
  String get voicemailSetTemporary => 'Toista tilapäinen tervehdys';

  @override
  String get voicemailSetTemporaryHelp => 'Soittajat kuulevat sen muiden tervehdysten sijaan.';

  @override
  String get voicemailSetTemporaryMissing => 'Nauhoita tai lataa ensin tilapäinen tervehdys.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'Vastaajan asetuksia muutettiin sillä välin. Nyt näkyy voimassa oleva tila; tee muutoksesi uudelleen.';

  @override
  String get voicemailSettingsSaved => 'Vastaajan asetukset tallennettu.';

  @override
  String get voicemailStateHeard => 'Kuunneltu';

  @override
  String get voicemailStateNew => 'Uusi';

  @override
  String get voicemailTabGreetings => 'Tervehdykset';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Vastaaja, $count uutta';
  }

  @override
  String get voicemailTabSettings => 'Asetukset';

  @override
  String get voicemailUnknownCaller => 'Tuntematon soittaja';

  @override
  String get voicemailUnlock => 'Lopeta lukitus';

  @override
  String get voicemailUnlocked => 'Lukitus lopetettiin.';

  @override
  String get yesterday => 'Eilen';
}
