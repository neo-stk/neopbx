// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for French (`fr`).
class AppLocalizationsFr extends AppLocalizations {
  AppLocalizationsFr([String locale = 'fr']) : super(locale);

  @override
  String get addAddress => 'Adresse';

  @override
  String get addChecking => 'Vérification de l’adresse';

  @override
  String get addErrorAppTooOld =>
      'Cette application est trop ancienne pour le standard. Mettez-la à jour puis réessayez.';

  @override
  String get addErrorCertificate =>
      'Le certificat de cette adresse n’est pas valide, l’application ne se connecte donc pas.';

  @override
  String get addErrorEmpty => 'Saisissez d’abord l’adresse.';

  @override
  String get addErrorHttp => 'L’application se connecte uniquement en https.';

  @override
  String get addErrorInvalid => 'Ce n’est pas une adresse. Saisissez-la comme pbx.example.com.';

  @override
  String get addErrorNetwork => 'L’adresse est injoignable. Vérifiez-la ainsi que la connexion.';

  @override
  String get addErrorNotNeopbx => 'Aucun NeoPBX ne répond à cette adresse.';

  @override
  String get addErrorServerTooOld =>
      'Ce standard est trop ancien pour l’application. Demandez à votre administrateur de le mettre à jour.';

  @override
  String get addText => 'Saisissez l’adresse de votre standard téléphonique. Votre administrateur peut vous la donner.';

  @override
  String get answer => 'Répondre';

  @override
  String get askFirst => 'Demander d\'abord';

  @override
  String get audio => 'Audio';

  @override
  String get backToCall => 'Retour à l\'appel';

  @override
  String get barSettings => 'Paramètres';

  @override
  String barSystem(String name) {
    return 'Standard téléphonique : $name. Changer';
  }

  @override
  String get call => 'Appeler';

  @override
  String get callActionNotSent => 'Cela n\'a pas abouti. Le serveur est injoignable.';

  @override
  String callAddBusy(String name) {
    return '$name est en ligne';
  }

  @override
  String callAddDeclined(String name) {
    return '$name a refusé';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name n\'a pas répondu';
  }

  @override
  String get callAddNow => 'Ajouter à l’appel';

  @override
  String get callAddPerson => 'Ajouter une personne';

  @override
  String callAddRinging(String name) {
    return 'Sonne chez $name…';
  }

  @override
  String get callAddTitle => 'Ajouter une personne à l’appel';

  @override
  String callAddUnavailable(String name) {
    return '$name n\'est pas joignable';
  }

  @override
  String callAnd(String first, String second) {
    return '$first et $second';
  }

  @override
  String get callControls => 'Commandes de l’appel';

  @override
  String callDoorCamera(String name) {
    return 'Caméra de $name';
  }

  @override
  String get callDoorNotOpened => 'La porte n\'a pas pu être ouverte. Réessayez.';

  @override
  String get callDoorOpen => 'Ouvrir la porte';

  @override
  String get callDoorOpened => 'Porte ouverte';

  @override
  String callElsewhereOnDevice(String device) {
    return 'En appel sur votre $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'L\'appel n\'a pas pu être repris. Il reste sur $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Le reprendre ici';

  @override
  String get callElsewhereTaking => 'Reprise de l\'appel…';

  @override
  String get callEmergencyMayNotBeOut =>
      'L\'appel d\'urgence n\'est peut-être pas parti. Utilisez un autre téléphone si vous le pouvez. Nouvel essai en cours.';

  @override
  String get callEmergencyNotPlaced => 'L\'appel d\'urgence n\'est pas parti. Utilisez un autre téléphone.';

  @override
  String get callEmergencyOpen => 'Ouvrir l\'application Téléphone';

  @override
  String get callEmergencyText =>
      'Les numéros d\'urgence passent toujours par l\'application Téléphone de l\'appareil, jamais par NeoPBX.';

  @override
  String get callEmergencyThroughPbx =>
      'Cet appareil n\'a pas d\'application Téléphone : l\'appel d\'urgence passe par NeoPBX.';

  @override
  String get callEmergencyTitle => 'Appel d\'urgence';

  @override
  String get callEmergencyUsePhone =>
      'L\'appel d\'urgence n\'est pas encore parti. Utilisez un autre téléphone si vous le pouvez.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'En attente de la connexion, encore $seconds s';
  }

  @override
  String get callEndAnsweredElsewhere => 'Répondu sur un autre appareil.';

  @override
  String get callEndBusy => 'La ligne était occupée.';

  @override
  String get callEndDeclined => 'L\'appel a été refusé.';

  @override
  String get callEndFailed => 'L\'appel a échoué.';

  @override
  String get callEndLocal => 'Vous avez mis fin à l\'appel.';

  @override
  String get callEndMicrophone => 'L\'appel nécessite un microphone.';

  @override
  String get callEndMoved => 'Passé sur un autre appareil';

  @override
  String get callEndNetwork => 'La connexion a été perdue.';

  @override
  String get callEndNoAnswer => 'Personne n\'a répondu.';

  @override
  String get callEndNotFound => 'Ce numéro n\'existe pas.';

  @override
  String get callEndRemote => 'L\'autre partie a raccroché.';

  @override
  String get callEndTransferred => 'L\'appel a été transféré.';

  @override
  String get callEndUnavailable => 'Personne n\'a pu être joint.';

  @override
  String get callErrorDeviceLimit =>
      'Vous utilisez déjà autant d\'appareils que permis. Retirez-en un sous Vos appareils dans les réglages.';

  @override
  String get callErrorNetwork => 'Le serveur est injoignable.';

  @override
  String get callErrorNoExtension => 'Votre compte n\'a pas encore de poste. Demandez-en un à un administrateur.';

  @override
  String get callErrorRegistrationRefused => 'Le système téléphonique a refusé la connexion.';

  @override
  String get callErrorSignedOut => 'Vous avez été déconnecté. Reconnectez-vous pour recevoir des appels.';

  @override
  String callFaxIn(String box) {
    return 'Fax entrant, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Fax sortant, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Page $page';
  }

  @override
  String get callFaxTaken => 'Le fax va dans votre boîte de fax.';

  @override
  String get callFindColleague => 'Chercher un collègue';

  @override
  String get callHandOver => 'Passer';

  @override
  String callHandOverTo(String name, String target) {
    return 'Passer $name à $target';
  }

  @override
  String get callHangUp => 'Raccrocher';

  @override
  String get callHangupDropped =>
      'Raccroché ici, mais le raccrochage n\'est pas arrivé au serveur : l\'autre personne est peut-être encore en ligne.';

  @override
  String get callHangupNotSent =>
      'Raccroché ici, mais l\'autre personne est peut-être encore en ligne. Le raccrochage sera envoyé dès que le serveur sera de retour.';

  @override
  String get callHangupSent => 'Le raccrochage est arrivé au serveur.';

  @override
  String get callHereNow => 'Cet appel est ici maintenant';

  @override
  String get callHoldAnswer => 'Mettre en attente et répondre';

  @override
  String callIncomingFrom(String name) {
    return 'Appel entrant de $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Entrant sur $line';
  }

  @override
  String get callJoin => 'Réunir';

  @override
  String get callKeyOffOnHold => 'Disponible dès que vous reprenez l\'appel';

  @override
  String get callKeyOffReconnecting => 'Disponible dès que l\'appel est rétabli';

  @override
  String get callKeyOffTwoCalls => 'Disponible avec un seul appel : réunissez ou terminez l\'autre d\'abord';

  @override
  String get callKeyOffUntilAnswered => 'Disponible dès que l\'appel est décroché';

  @override
  String get callKeyUnconfirmed => 'Votre saisie sur le clavier n’a peut-être pas été reçue.';

  @override
  String callMicChanged(String name) {
    return 'Micro changé pour $name';
  }

  @override
  String get callMicChangedUnnamed => 'Micro changé pour celui par défaut de l\'ordinateur';

  @override
  String get callMicMissing => 'Votre micro est coupé : votre interlocuteur ne vous entend pas.';

  @override
  String get callMicOpen => 'Ouvrir les réglages du téléphone';

  @override
  String get callMicText =>
      'NeoPBX a besoin du microphone pour passer et recevoir des appels. Activez Microphone pour NeoPBX dans les réglages du téléphone, puis revenez.';

  @override
  String get callMicTitle => 'Autoriser le microphone';

  @override
  String get callMicTurnOn => 'Activer le micro';

  @override
  String get callMove => 'Déplacer cet appel';

  @override
  String get callMoveBack => 'Ramener sur ce téléphone';

  @override
  String get callMoveCall => 'Déplacer l’appel';

  @override
  String callMoveDone(String device) {
    return 'L\'appel est passé sur $device.';
  }

  @override
  String get callMoveFailed => 'L\'appel n\'a pas pu changer d\'appareil. Il reste ici.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device est occupé. L\'appel reste ici.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device a refusé. L\'appel reste ici.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device n\'a pas répondu. L\'appel reste ici.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Personne n\'a appuyé sur 1 sur $device. L\'appel reste ici.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device est injoignable. L\'appel reste ici.';
  }

  @override
  String get callMoveMobile => 'Mon mobile';

  @override
  String get callMoveNone => 'Aucun de vos autres appareils n\'est connecté.';

  @override
  String callMoveRinging(String device) {
    return 'Sonne sur $device…';
  }

  @override
  String get callNoise => 'Réduction du bruit';

  @override
  String callNowOn(String device) {
    return 'Maintenant sur $device';
  }

  @override
  String callOnHold(String time) {
    return 'En attente $time';
  }

  @override
  String get callPermAllow => 'Autoriser';

  @override
  String get callPermBluetoothReason => 'NeoPBX a besoin du Bluetooth pour acheminer les appels vers votre casque.';

  @override
  String get callPermMicReason => 'NeoPBX a besoin du microphone pour que votre correspondant vous entende.';

  @override
  String get callPermNotificationsReason =>
      'NeoPBX a besoin des notifications pour afficher les appels entrants lorsque l\'écran est verrouillé.';

  @override
  String get callQualityFair => 'Connexion moyenne';

  @override
  String callQualityLine(String level, String reason) {
    return '$level : $reason';
  }

  @override
  String get callQualityPoor => 'Mauvaise connexion';

  @override
  String get callQualityReasonJitter => 'délai irrégulier (gigue)';

  @override
  String get callQualityReasonLatency => 'long délai';

  @override
  String get callQualityReasonNoAudio => 'aucun son n\'arrive';

  @override
  String get callQualityReasonPacketLoss => 'forte perte de paquets';

  @override
  String callReconnecting(String seconds) {
    return 'Reconnexion, $seconds s';
  }

  @override
  String get callReply => 'Répondre par un message';

  @override
  String get callReplyBusy => 'Je suis sur un autre appel. Merci de laisser un message.';

  @override
  String get callReplyChat => 'Pouvez-vous m’envoyer un message de chat ?';

  @override
  String get callReplyLater => 'Je vous rappelle dans quelques minutes.';

  @override
  String get callReplyOwn => 'Ou écrivez votre propre message';

  @override
  String get callReplySend => 'Envoyer et refuser';

  @override
  String callReplyTitle(String name) {
    return 'Répondre à $name';
  }

  @override
  String get callResume => 'Reprendre';

  @override
  String get callRouteCar => 'Audio voiture';

  @override
  String get callRouteWired => 'Casque filaire';

  @override
  String get callSecondCall => 'Deuxième appel';

  @override
  String get callSendNow => 'Transférer maintenant';

  @override
  String get callSendVoicemail => 'Vers la messagerie vocale';

  @override
  String get callStateConnecting => 'Connexion';

  @override
  String get callStateDialing => 'Appel en cours';

  @override
  String get callStateRemoteHeld => 'Mis en attente par l\'autre partie';

  @override
  String get callStateRingingOut => 'Sonnerie';

  @override
  String get callSwap => 'Basculer';

  @override
  String get callSystemInCall => 'En communication';

  @override
  String get callSystemIncoming => 'Appel entrant';

  @override
  String get callSystemIncomingVideo => 'Appel vidéo entrant';

  @override
  String get callSystemMuted => 'Micro coupé';

  @override
  String get callSystemOnHold => 'En attente';

  @override
  String get callSystemOnHoldMuted => 'En attente, micro coupé';

  @override
  String get callTakeFax => 'Prendre en fax';

  @override
  String get callTonesSent => 'Tonalités envoyées';

  @override
  String get callTransfer => 'Transférer';

  @override
  String callTransferDone(String name, String target) {
    return '$name est maintenant avec $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'Transfert de $name vers $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Transférer $name';
  }

  @override
  String get callVideo => 'Vidéo';

  @override
  String get callWeak => 'Connexion faible';

  @override
  String get callWeakDelay => 'Connexion faible : votre voix arrive en retard';

  @override
  String get callWeakNote => 'Connexion faible : votre réseau perd du son';

  @override
  String callWith(String name) {
    return 'Appel avec $name';
  }

  @override
  String get cancel => 'Annuler';

  @override
  String get carAddPerson => 'Ajouter quelqu\'un';

  @override
  String get carAddTo => 'Ajouter à l\'appel';

  @override
  String get carAnswer => 'Répondre';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Libre';

  @override
  String get carAway => 'Absent';

  @override
  String get carCall => 'Appeler';

  @override
  String get carCallBack => 'Rappeler';

  @override
  String carCalledLine(String line) {
    return 'A appelé $line';
  }

  @override
  String get carCalling => 'Appel en cours';

  @override
  String get carContacts => 'Contacts';

  @override
  String get carDecline => 'Refuser';

  @override
  String get carDelete => 'Supprimer';

  @override
  String get carDiscordChannels => 'Canaux Discord';

  @override
  String get carDoNotDisturb => 'Ne pas déranger';

  @override
  String get carEmptyRoom => 'Personne dans la salle';

  @override
  String get carFavourites => 'Favoris';

  @override
  String get carHangUp => 'Raccrocher';

  @override
  String carHeldCall(String name) {
    return '$name, en attente';
  }

  @override
  String get carHold => 'Mettre en attente';

  @override
  String get carInUse => 'Utilisé';

  @override
  String get carIncoming => 'Entrants';

  @override
  String get carIncomingCall => 'Appel entrant';

  @override
  String get carLockedText => 'Déverrouillez NeoPBX une fois garé.';

  @override
  String get carLockedTitle => 'NeoPBX est verrouillé';

  @override
  String get carLoggedIn => 'Connecté';

  @override
  String get carLoggedOut => 'Déconnecté';

  @override
  String get carMarkHeard => 'Marquer comme écouté';

  @override
  String get carMarkNew => 'Marquer comme nouveau';

  @override
  String get carMeetingLocked => 'Verrouillée';

  @override
  String get carMeetings => 'Réunions et salles';

  @override
  String get carMicrophoneText => 'NeoPBX ne peut pas utiliser le micro. Autorisez-le dans les réglages une fois garé.';

  @override
  String get carMissed => 'Manqués';

  @override
  String get carMore => 'Plus';

  @override
  String get carMute => 'Couper le micro';

  @override
  String get carMuted => 'Micro coupé';

  @override
  String get carNeedsPin => 'Code PIN requis';

  @override
  String get carNewMessage => 'Nouveau';

  @override
  String get carNoCalls => 'Pas encore d\'appels';

  @override
  String get carNoColleagues => 'Aucun collègue';

  @override
  String get carNoContacts => 'Aucun contact';

  @override
  String get carNoFavourites => 'Pas encore de favoris';

  @override
  String get carNoMeetings => 'Aucune réunion aujourd\'hui';

  @override
  String get carNoNumber => 'Pas de numéro';

  @override
  String get carNoPhoneOnline => 'Aucun téléphone en ligne';

  @override
  String get carNoQueues => 'Vous n\'êtes dans aucune file d\'attente';

  @override
  String get carNoVoicemail => 'Aucun message vocal';

  @override
  String get carNotByPhone => 'Pas par téléphone';

  @override
  String get carOffline => 'Hors ligne';

  @override
  String get carOfflineText => 'Pas de réseau. NeoPBX se reconnecte tout seul.';

  @override
  String get carOnCall => 'En communication';

  @override
  String get carOnHold => 'En attente';

  @override
  String get carOtherCalls => 'Autres appels';

  @override
  String get carOutgoing => 'Sortants';

  @override
  String carPeopleInRoom(String count) {
    return '$count dans la salle';
  }

  @override
  String get carPhoneSystem => 'Système téléphonique';

  @override
  String get carPlay => 'Écouter';

  @override
  String get carQueues => 'Files d\'attente';

  @override
  String get carRecent => 'Récents';

  @override
  String get carReconnecting => 'Reconnexion';

  @override
  String get carResume => 'Reprendre';

  @override
  String get carRinging => 'Sonne';

  @override
  String get carRooms => 'Salles de conférence';

  @override
  String get carRunningNow => 'En cours';

  @override
  String get carSignedOutText => 'Connectez-vous à NeoPBX une fois garé.';

  @override
  String get carSignedOutTitle => 'Non connecté';

  @override
  String carStartsAt(String time) {
    return 'Commence à $time';
  }

  @override
  String get carStatus => 'Statut';

  @override
  String get carStop => 'Arrêter';

  @override
  String get carSwap => 'Basculer';

  @override
  String get carTalking => 'En communication';

  @override
  String get carTeam => 'Équipe';

  @override
  String get carToday => 'Aujourd\'hui';

  @override
  String get carTransfer => 'Transférer';

  @override
  String get carTransferTo => 'Transférer à';

  @override
  String get carUnmute => 'Réactiver le micro';

  @override
  String get carUnreachableText => 'Le système téléphonique ne répond pas. NeoPBX réessaie tout seul.';

  @override
  String get carVoicemail => 'Messagerie vocale';

  @override
  String carWaiting(String count) {
    return '$count en attente';
  }

  @override
  String get carYourRoom => 'Votre salle';

  @override
  String get chatActionFailed => 'Cela n\'a pas fonctionné. Réessayez.';

  @override
  String get chatAddMember => 'Ajouter';

  @override
  String get chatAddPeople => 'Ajouter des personnes';

  @override
  String get chatAttach => 'Joindre des fichiers';

  @override
  String get chatAttachedFiles => 'Fichiers joints';

  @override
  String get chatBackToList => 'Retour aux conversations';

  @override
  String get chatCameraOff =>
      'L\'appareil photo est désactivé pour NeoPBX. Activez Appareil photo pour NeoPBX dans les réglages du téléphone, puis réessayez.';

  @override
  String get chatCameraUnavailable => 'Aucune caméra disponible sur cet appareil.';

  @override
  String get chatCancelEdit => 'Arrêter la modification';

  @override
  String get chatCancelReply => 'Arrêter la réponse';

  @override
  String get chatChooseFile => 'Choisir un fichier';

  @override
  String get chatChooseMembers => 'Choisir les membres';

  @override
  String get chatChoosePerson => 'Choisir une personne';

  @override
  String get chatChoosePhoto => 'Choisir une photo';

  @override
  String get chatClose => 'Marquer comme traitée';

  @override
  String get chatCloseText =>
      'Elle quitte les listes ouvertes. Un nouveau message de la personne ouvre une nouvelle conversation.';

  @override
  String chatCloseTitle(String title) {
    return 'Marquer $title comme traitée ?';
  }

  @override
  String get chatClosedDone => 'La conversation a été marquée comme traitée.';

  @override
  String get chatClosedNotice => 'Cette conversation a été traitée. Rouvrez-la pour répondre.';

  @override
  String get chatContactOptedOut => 'Ne souhaite plus de messages (STOP)';

  @override
  String get chatConversationActions => 'Actions de la conversation';

  @override
  String get chatConversations => 'Conversations';

  @override
  String get chatCopied => 'Copié dans le presse-papiers';

  @override
  String get chatCopy => 'Copier';

  @override
  String get chatDayToday => 'Aujourd\'hui';

  @override
  String get chatDayYesterday => 'Hier';

  @override
  String get chatDecline => 'Refuser';

  @override
  String get chatDelete => 'Supprimer';

  @override
  String get chatDeleteMessage => 'Supprimer le message';

  @override
  String get chatDeleteMessageText =>
      'Tout le monde dans la conversation voit qu\'un message a été supprimé. Son texte et ses fichiers sont effacés.';

  @override
  String get chatDeleteMessageTitle => 'Supprimer ce message ?';

  @override
  String get chatDeleteText => 'Tous les messages et fichiers de la conversation sont supprimés pour tout le monde.';

  @override
  String chatDeleteTitle(String title) {
    return 'Supprimer $title ?';
  }

  @override
  String get chatDeliveryDelivered => 'Distribué';

  @override
  String get chatDeliveryFailed => 'Non distribué';

  @override
  String get chatDeliveryQueued => 'En attente d\'envoi';

  @override
  String get chatDeliverySent => 'Envoyé';

  @override
  String get chatDepartment => 'Service';

  @override
  String get chatDepartmentConversation => 'Tout le monde dans le service';

  @override
  String chatDraftPrefix(String text) {
    return 'Brouillon : $text';
  }

  @override
  String get chatEdit => 'Modifier';

  @override
  String get chatEdited => 'modifié';

  @override
  String get chatEditing => 'Modification de votre message';

  @override
  String get chatEmptyText => 'Les chats avec vos collègues et les messages de l’extérieur apparaissent ici.';

  @override
  String get chatEmptyTitle => 'Pas encore de conversations';

  @override
  String get chatExtension => 'Poste';

  @override
  String get chatFileOpenFailed => 'Le fichier n\'a pas pu être ouvert.';

  @override
  String chatFileTooLarge(String max) {
    return 'Le fichier dépasse $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Ce type de fichier n\'est pas autorisé.';

  @override
  String chatFilesCount(String count) {
    return 'Fichiers : $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Au plus $max fichiers par message.';
  }

  @override
  String get chatForbidden => 'Vous n\'avez pas l\'autorisation pour cela.';

  @override
  String get chatGroupTitle => 'Nom du groupe';

  @override
  String get chatLeave => 'Quitter';

  @override
  String get chatLeaveText => 'Vous ne verrez plus le groupe ni ses messages.';

  @override
  String chatLeaveTitle(String title) {
    return 'Quitter $title ?';
  }

  @override
  String get chatLinkOpenFailed => 'Le lien n\'a pas pu être ouvert.';

  @override
  String get chatLoadFailed => 'Le chat n\'a pas pu être chargé.';

  @override
  String get chatLoadOlder => 'Charger les messages plus anciens';

  @override
  String get chatLoadingConversations => 'Chargement des conversations.';

  @override
  String get chatLoadingMembers => 'Chargement des membres.';

  @override
  String get chatLoadingMessages => 'Chargement des messages.';

  @override
  String get chatLoadingPeople => 'Chargement des personnes.';

  @override
  String chatLost(String title) {
    return 'Vous ne voyez plus la conversation $title.';
  }

  @override
  String get chatMakeAdmin => 'Nommer administrateur';

  @override
  String get chatMakeMember => 'Nommer membre';

  @override
  String get chatMakeOwner => 'Transférer le groupe';

  @override
  String chatMemberActions(String name) {
    return 'Actions pour $name';
  }

  @override
  String get chatMembers => 'Membres';

  @override
  String chatMembersCount(String count) {
    return 'Membres : $count';
  }

  @override
  String get chatMembersFailed => 'Les membres n\'ont pas pu être chargés.';

  @override
  String chatMembersTitle(String title) {
    return 'Membres de $title';
  }

  @override
  String get chatMessageActions => 'Actions du message';

  @override
  String get chatMessageDeleted => 'Ce message a été supprimé.';

  @override
  String chatMessageTo(String title) {
    return 'Message à $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Messages avec $title';
  }

  @override
  String get chatMessagesMatching => 'Messages';

  @override
  String get chatMute => 'Mettre en sourdine';

  @override
  String get chatMuted => 'En sourdine. Vous n\'êtes averti que lorsqu\'un message vous mentionne.';

  @override
  String get chatNew => 'Nouvelle conversation';

  @override
  String get chatNewDirect => 'Une personne';

  @override
  String get chatNewGroup => 'Un groupe';

  @override
  String get chatNewKind => 'Conversation avec';

  @override
  String get chatNewMessage => 'Nouveau message';

  @override
  String chatNewMessageFrom(String name) {
    return 'Nouveau message de $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Nouvelle conversation';

  @override
  String get chatNoConversation => 'Aucune conversation ouverte';

  @override
  String get chatNoConversationsFiltered => 'Aucune conversation ne correspond.';

  @override
  String get chatNoMembers => 'Aucun membre.';

  @override
  String get chatNoMessages => 'Aucun message pour le moment. Écrivez le premier.';

  @override
  String get chatNoPeople => 'Il n\'y a encore personne avec qui discuter.';

  @override
  String get chatNoPeopleFound => 'Personne ne correspond.';

  @override
  String get chatNoPermission => 'Vous n’avez pas l’autorisation de faire ceci. Demandez à un administrateur.';

  @override
  String get chatNoSmsNumbers => 'Aucun de vos numéros ne reçoit encore de SMS.';

  @override
  String get chatNotificationChannel => 'Messages du chat';

  @override
  String get chatNotificationMarkRead => 'Marquer comme lu';

  @override
  String get chatNotificationReply => 'Répondre';

  @override
  String get chatNotificationReplyHint => 'Écrire une réponse';

  @override
  String get chatNumbersFailed => 'Les numéros SMS n\'ont pas pu être chargés.';

  @override
  String chatOfferedTo(String name) {
    return 'proposé à $name';
  }

  @override
  String get chatOfferedToYou => 'proposé à vous';

  @override
  String get chatOffline => 'Hors ligne';

  @override
  String get chatOfflineQueued => 'En attente de connexion';

  @override
  String get chatOnline => 'En ligne';

  @override
  String get chatOpen => 'Ouvrir';

  @override
  String get chatOpenFile => 'Ouvrir le fichier';

  @override
  String get chatPeopleFailed => 'Les personnes n\'ont pas pu être chargées.';

  @override
  String chatPersonInfo(String name) {
    return 'Détails de $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Impossible de supprimer les données de localisation de cette photo. Enregistrez-la en JPEG ou PNG, ou utilisez $chooseFile.';
  }

  @override
  String get chatPick => 'Choisissez une conversation dans la liste.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Réponses rapides';

  @override
  String get chatReadOnlyNotice => 'Prenez la conversation pour répondre.';

  @override
  String chatRemoveFile(String name) {
    return 'Retirer $name';
  }

  @override
  String get chatRemoveMember => 'Retirer';

  @override
  String get chatRemoveMemberText => 'Cette personne ne verra plus le groupe ni ses messages.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'Retirer $name ?';
  }

  @override
  String get chatRename => 'Renommer';

  @override
  String get chatRenameTitle => 'Renommer le groupe';

  @override
  String get chatReopen => 'Rouvrir';

  @override
  String get chatReply => 'Répondre';

  @override
  String chatReplyingTo(String name) {
    return 'Réponse à $name';
  }

  @override
  String get chatRetry => 'Réessayer';

  @override
  String get chatRoleAdmin => 'Administrateur';

  @override
  String get chatRoleMember => 'Membre';

  @override
  String get chatRoleOwner => 'Propriétaire';

  @override
  String get chatSaveEdit => 'Enregistrer';

  @override
  String get chatSaveFile => 'Enregistrer le fichier';

  @override
  String get chatSearchConversations => 'Rechercher des conversations';

  @override
  String get chatSearchPeople => 'Rechercher des personnes';

  @override
  String get chatSeen => 'Vu';

  @override
  String get chatSend => 'Envoyer';

  @override
  String get chatSendFailed => 'Le message n\'a pas pu être envoyé.';

  @override
  String get chatSending => 'Envoi';

  @override
  String get chatShowAll => 'Toutes';

  @override
  String get chatShowClosed => 'Terminées';

  @override
  String get chatShowExternal => 'Clients';

  @override
  String get chatShowLabel => 'Afficher';

  @override
  String get chatShowMine => 'Les miennes';

  @override
  String get chatShowTeam => 'Équipe';

  @override
  String get chatShowWaiting => 'En attente';

  @override
  String get chatSignedOut => 'Reconnectez-vous pour lire et envoyer des messages.';

  @override
  String get chatSmsFirstMessage => 'Premier message';

  @override
  String get chatSmsFrom => 'Envoyer depuis';

  @override
  String get chatSmsTo => 'Vers le numéro';

  @override
  String get chatSmsToHint => 'Tel que vous le composez, par exemple 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS vers $number';
  }

  @override
  String get chatSomeone => 'Quelqu\'un';

  @override
  String get chatStart => 'Démarrer';

  @override
  String get chatStartFailed => 'La conversation n\'a pas pu être démarrée.';

  @override
  String get chatStateActive => 'Prise en charge';

  @override
  String get chatStateClosed => 'Terminée';

  @override
  String get chatStateWaiting => 'En attente';

  @override
  String chatSystemClosed(String name) {
    return '$name a marqué la conversation comme traitée.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Clôturée après $days jours sans message.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name souhaite de nouveau recevoir des messages.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name a demandé à ne plus recevoir de messages.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name a créé le groupe $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name a renommé le groupe en $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name a ajouté $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name a quitté le groupe.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name a retiré $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name a nommé $member administrateur.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name a nommé $member membre.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name a transféré le groupe à $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name a rouvert la conversation.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name a pris la conversation.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name a renvoyé la conversation vers $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name a transmis la conversation à $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'Un agent a mis fin au chat du visiteur.';

  @override
  String get chatSystemVisitorLeft => 'Le visiteur a quitté le chat.';

  @override
  String get chatSystemVisitorMissed => 'Personne n’a répondu à temps. Le visiteur a été invité à laisser un message.';

  @override
  String get chatSystemVisitorOfflineMessage =>
      'Le visiteur a laissé un message pendant que personne n’était disponible.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Prendre';

  @override
  String get chatTakePhoto => 'Prendre une photo';

  @override
  String chatTakenBy(String name) {
    return 'avec $name';
  }

  @override
  String get chatTeamArchived => 'Archivé sur une cible de sauvegarde';

  @override
  String chatTooLong(String max) {
    return 'Le message dépasse $max caractères.';
  }

  @override
  String get chatTranscriptHint => 'Laissez vide pour ne pas envoyer de courriel.';

  @override
  String get chatTranscriptTo => 'Envoyer la transcription par courriel à';

  @override
  String get chatTransfer => 'Transmettre';

  @override
  String chatTransferBack(String name) {
    return 'Retour vers $name, où le premier qui répond la prend';
  }

  @override
  String get chatTransferFailed => 'La conversation n\'a pas pu être transmise.';

  @override
  String chatTransferTitle(String title) {
    return 'Transmettre $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'Personnes en train d\'écrire : $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name est en train d\'écrire.';
  }

  @override
  String get chatUnmute => 'Réactiver les notifications';

  @override
  String get chatUploadFailed => 'Le fichier n\'a pas pu être envoyé.';

  @override
  String chatUploading(String percent) {
    return 'Envoi, $percent %';
  }

  @override
  String get chatWriteMessage => 'Écrire un message';

  @override
  String get chatYou => 'Vous';

  @override
  String chatYouNamed(String name) {
    return '$name (vous)';
  }

  @override
  String get close => 'Fermer';

  @override
  String get commonBack => 'Retour';

  @override
  String get commonContinue => 'Continuer';

  @override
  String get commonCopied => 'Copié dans le presse-papiers';

  @override
  String get commonDone => 'Terminé';

  @override
  String get commonLoading => 'Chargement...';

  @override
  String get commonNobodyMatches => 'Personne ne correspond.';

  @override
  String get commonNone => 'Aucun';

  @override
  String get commonOff => 'Désactivé';

  @override
  String get commonOn => 'Activé';

  @override
  String get commonReadOnlyPage => 'Vous pouvez consulter cette page, mais pas la modifier.';

  @override
  String get commonRefresh => 'Actualiser';

  @override
  String get commonRetry => 'Réessayer';

  @override
  String get commonToday => 'Aujourd\'hui';

  @override
  String get commonYesterday => 'Hier';

  @override
  String get contactKindFax => 'Fax';

  @override
  String get contactKindHome => 'Domicile';

  @override
  String get contactKindMobile => 'Mobile';

  @override
  String get contactKindOther => 'Autre';

  @override
  String get contactKindWork => 'Travail';

  @override
  String get contactsCompany => 'Entreprise';

  @override
  String get contactsEmail => 'E-mail';

  @override
  String get contactsEmptyText => 'Les contacts de l\'annuaire de votre système téléphonique s\'affichent ici.';

  @override
  String get contactsEmptyTitle => 'Aucun contact pour le moment';

  @override
  String get contactsLoadFailed => 'L\'annuaire n\'a pas pu être chargé.';

  @override
  String contactsMoreThanShown(String count) {
    return 'Les $count premiers sont affichés. Faites une recherche pour trouver les autres.';
  }

  @override
  String get contactsNoMatch => 'Rien ne correspond à la recherche.';

  @override
  String get contactsNotFound => 'Contact introuvable';

  @override
  String get contactsOnPhone => 'Sur ce téléphone';

  @override
  String get contactsPermissionAllow => 'Autoriser les contacts';

  @override
  String get contactsPermissionDeniedText =>
      'L\'accès aux contacts est désactivé dans les réglages du téléphone. Les contacts restent sur cet appareil et ne sont jamais envoyés.';

  @override
  String get contactsPermissionText =>
      'NeoPBX lit les contacts du téléphone uniquement sur cet appareil et ne les envoie jamais.';

  @override
  String get contactsPermissionTitle => 'Contacts sur ce téléphone';

  @override
  String get contactsPersonal => 'Personnel';

  @override
  String get contactsPhoneEmptyText =>
      'Les contacts avec un numéro dans le carnet d\'adresses du téléphone s\'affichent ici.';

  @override
  String get contactsPhoneEmptyTitle => 'Aucun contact sur ce téléphone';

  @override
  String get contactsPhonebook => 'Annuaire';

  @override
  String get contactsSearch => 'Rechercher des contacts';

  @override
  String get contactsSourceCompany => 'Annuaire de l\'entreprise';

  @override
  String get contactsSourcePersonal => 'Annuaire personnel';

  @override
  String get dayFriday => 'Vendredi';

  @override
  String get dayMonday => 'Lundi';

  @override
  String get daySaturday => 'Samedi';

  @override
  String get daySunday => 'Dimanche';

  @override
  String get dayThursday => 'Jeudi';

  @override
  String get dayTuesday => 'Mardi';

  @override
  String get dayWednesday => 'Mercredi';

  @override
  String get decline => 'Refuser';

  @override
  String get deleteLabel => 'Supprimer';

  @override
  String get desktopAppLockHint =>
      'Verrouille l\'ouverture de l\'app avec Windows Hello, Touch ID ou le mot de passe de l\'ordinateur. Les appels entrants et les notifications s\'affichent toujours.';

  @override
  String get desktopAppLockUnavailable => 'Configurez d\'abord Windows Hello ou Touch ID sur cet ordinateur.';

  @override
  String get desktopCallPageAnswered => 'Quand je réponds';

  @override
  String desktopCallPageHint(String number) {
    return 'Une adresse web avec $number à la place du numéro de l\'appelant, par exemple une recherche dans votre logiciel client. Laissez vide pour ne rien ouvrir.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Saisissez une adresse web qui commence par https:// et contient $number une seule fois.';
  }

  @override
  String get desktopCallPageRinging => 'Quand ça sonne';

  @override
  String get desktopCallPageTitle => 'Page pour les appels entrants';

  @override
  String get desktopClearSearch => 'Effacer la recherche';

  @override
  String get desktopCloseToTray => 'Rester actif après fermeture';

  @override
  String get desktopDock => 'Ancrer';

  @override
  String get desktopDockMainScreen => 'Écran principal';

  @override
  String desktopDockScreen(String number) {
    return 'Écran $number';
  }

  @override
  String get desktopDockToEdge => 'Ancrer au bord de l\'écran';

  @override
  String get desktopDockWhere => 'Où ancrer NeoPBX ?';

  @override
  String get desktopDockWhereText =>
      'D\'autres écrans commencent des deux côtés de celui-ci. Choisissez un écran et un bord.';

  @override
  String get desktopEnrolAccountNote =>
      'Vérifiez que vous faites confiance à ce système téléphonique avant de continuer. Il connectera cet ordinateur au compte qui a créé le code.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Cet ordinateur est déjà connecté à ce système téléphonique avec $account. Continuer remplace cette connexion.';
  }

  @override
  String get desktopFaxBackgroundOff =>
      'Les impressions attendent dans la file d\'impression jusqu\'à ce que vous ouvriez NeoPBX.';

  @override
  String get desktopFaxBackgroundSwitch => 'Ouvrir NeoPBX quand quelque chose est imprimé';

  @override
  String get desktopFaxNotSaved =>
      'Les réglages de l’imprimante n’ont pas pu être enregistrés. Configurez à nouveau l’imprimante.';

  @override
  String get desktopFaxPopupAdd => 'Ajouter les pages';

  @override
  String get desktopFaxPopupAnother => 'Une autre impression est arrivée';

  @override
  String get desktopFaxPopupCancelled => 'L’impression a été annulée.';

  @override
  String get desktopFaxPopupMore => 'Plus d’options';

  @override
  String get desktopFaxPopupNotAllowed => 'Ce compte ne peut pas envoyer de fax. Rien n\'a été envoyé.';

  @override
  String get desktopFaxPopupPrintout => 'Impression';

  @override
  String get desktopFaxPopupReceiving => 'Réception de l\'impression';

  @override
  String get desktopFaxPopupWaitingServer => 'En attente du système téléphonique.';

  @override
  String get desktopFaxPreviewReadyOff => 'Les impressions s’affichent environ une seconde plus tard.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Garder l’aperçu du fax prêt';

  @override
  String get desktopFaxPrintoutsLostOne => '1 impression a été perdue à la fermeture de NeoPBX. Imprimez-la à nouveau.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return '$count impressions ont été perdues à la fermeture de NeoPBX. Imprimez-les à nouveau.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 impression en attente';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count impressions en attente';
  }

  @override
  String get desktopFaxQuitBack => 'Revenir';

  @override
  String get desktopFaxQuitDiscard => 'Quitter et supprimer';

  @override
  String get desktopFaxQuitUnknown =>
      'Des impressions sont peut-être en attente. Revenez en arrière pour vérifier l’imprimante ou quittez pour les supprimer.';

  @override
  String get desktopFaxQuitWaitingOne => '1 impression est en attente et sera supprimée.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count impressions sont en attente et seront supprimées.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'Une impression d’un autre compte a été supprimée. NeoPBX Fax n’accepte que les impressions de votre compte.';

  @override
  String get desktopFaxRefusedFull =>
      'L\'impression n\'a pas été prise : trop de pages attendent. Envoyez-les ou annulez-les d\'abord.';

  @override
  String get desktopFaxRemove => 'Supprimer l\'imprimante';

  @override
  String get desktopFaxSettingsTitle => 'Imprimante fax';

  @override
  String get desktopFaxSetup => 'Installer l\'imprimante';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Pour imprimer en arrière-plan, redémarrez NeoPBX sans droits d’administrateur.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name est prête.';
  }

  @override
  String get desktopFaxStateBusy => 'Installation de l\'imprimante';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'L’imprimante fax est utilisée sur $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name fonctionne comme avant. Un administrateur la configure encore une fois pour terminer une mise à jour.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'Une autre imprimante de cet ordinateur porte déjà le nom de l\'imprimante fax. Un administrateur la renomme ou la supprime, puis installe l\'imprimante fax.';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'Votre compte ne peut pas ajouter d\'imprimantes. Un administrateur peut l\'autoriser une fois.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Cet ordinateur n\'a pas de système d\'impression. Installez CUPS pour utiliser l\'imprimante fax.';

  @override
  String get desktopFaxStatePolicyOff => 'Votre administrateur a désactivé l\'imprimante fax.';

  @override
  String get desktopFaxStatePortTaken =>
      'Un autre programme utilise le port de l\'imprimante fax. Configurez l\'imprimante pour la déplacer vers un port libre.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'L’imprimante fax ne peut pas utiliser le dossier où NeoPBX enregistre ses données. Contactez votre administrateur.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name est prête. Les impressions attendent dans la file d\'impression tant que NeoPBX est fermé.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'L\'imprimante fax doit être réinstallée par un administrateur.';

  @override
  String get desktopFaxStateSignedOut =>
      'L\'imprimante apparaît dès que vous êtes connecté à un système téléphonique où vous pouvez envoyer des fax.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Ton compte ne peut pas supprimer $name. Demande à un administrateur de la supprimer dans les réglages des imprimantes de cet ordinateur.';
  }

  @override
  String get desktopFaxStorage => 'L’imprimante fax ne peut pas accéder au trousseau. Déverrouillez-le et réessayez.';

  @override
  String get desktopFaxUnavailable =>
      'L’imprimante fax est indisponible. Vérifiez les imprimantes de cet ordinateur et réessayez.';

  @override
  String get desktopFaxUnreadable => 'L\'impression n\'a pas pu être lue. Imprimez-la à nouveau.';

  @override
  String get desktopIncomingTitle => 'Appel entrant';

  @override
  String get desktopKeepInTray => 'Continuer dans la zone de notification quand vous fermez la fenêtre';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Maj';

  @override
  String get desktopKeySpace => 'Espace';

  @override
  String get desktopLinkEmergency => 'C\'est un numéro d\'urgence. Vérifiez-le avant d\'appeler.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Depuis un lien $scheme';
  }

  @override
  String get desktopLinkNoSystem => 'Ajoutez d’abord un système téléphonique, puis rouvrez le lien.';

  @override
  String get desktopLinkPrefill => 'Mettre dans le clavier';

  @override
  String get desktopLinkTitle => 'Appeler depuis un lien téléphonique';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX n\'écrit pas de journal, car il ne peut pas rendre ce dossier privé. Supprimez le dossier, puis redémarrez NeoPBX.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX n\'écrit pas de journal, car il ne peut pas écrire dans ce dossier. Vérifiez l\'espace disque libre, puis redémarrez NeoPBX.';

  @override
  String get desktopMicText =>
      'NeoPBX a besoin du micro pour passer et recevoir des appels. Autorisez le micro pour NeoPBX dans les réglages de l\'ordinateur, puis revenez.';

  @override
  String get desktopMoveBack => 'Revenir sur cet ordinateur';

  @override
  String get desktopNameOnComputer => 'Nom sur cet ordinateur';

  @override
  String get desktopNotifyPermissionOff => 'Les notifications sont désactivées dans les réglages de l\'ordinateur.';

  @override
  String get desktopOfflineTitle => 'Le serveur est injoignable';

  @override
  String get desktopOpenLinks => 'Ouvrir les liens téléphoniques (tel:, callto: et sip:) avec NeoPBX';

  @override
  String get desktopOpenLogFolder => 'Ouvrir le dossier des journaux';

  @override
  String get desktopOpenSystemSettings => 'Ouvrir les réglages du système';

  @override
  String get desktopPaperFailed => 'Impossible de lire les imprimantes de cet ordinateur.';

  @override
  String desktopPaperRefused(String printers) {
    return 'Un administrateur a retiré $printers. Désactivez puis réactivez cette option pour les proposer à nouveau.';
  }

  @override
  String get desktopPaperSwitch => 'Imprimer les fax reçus sur les imprimantes de cet ordinateur';

  @override
  String get desktopPasskeyNone =>
      'Aucune clé d\'accès pour ce système téléphonique n\'a été trouvée sur cet ordinateur.';

  @override
  String get desktopPhoneLinks => 'Ouvrir les liens téléphoniques avec NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'La stratégie de cet ordinateur ne peut pas être lue : $reason. L’imprimante fax et le démarrage à l’ouverture de session restent désactivés en attendant.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'La stratégie de cet ordinateur ne peut pas être lue : $reason. Ce qu’elle avait défini la dernière fois reste en vigueur.';
  }

  @override
  String get desktopPolicyNote => 'Votre administrateur a défini certains de ces réglages pour cet ordinateur.';

  @override
  String get desktopPolicyReasonJson => 'le fichier n’est pas un JSON valide';

  @override
  String get desktopPolicyReasonLink => 'le fichier est un lien';

  @override
  String get desktopPolicyReasonOther => 'il n’a pas pu être vérifié';

  @override
  String get desktopPolicyReasonOwner => 'son propriétaire n’est pas un administrateur';

  @override
  String get desktopPolicyReasonSize => 'le fichier est trop volumineux';

  @override
  String get desktopPolicyReasonUnchecked => 'le fichier n’a pas pu être vérifié sur cet ordinateur';

  @override
  String get desktopPolicyReasonWritable => 'd’autres comptes peuvent modifier le fichier ou son dossier';

  @override
  String desktopPolicyRefused(String reason) {
    return 'Un fichier de stratégie a été trouvé, mais il n’est pas utilisé : $reason.';
  }

  @override
  String get desktopPolicySet => 'Défini par votre administrateur';

  @override
  String desktopPopupOn(String line) {
    return 'Sur $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'Un raccrochage n\'est pas encore arrivé au serveur, l\'autre personne est donc peut-être encore en ligne. Si NeoPBX reste ouvert, il l\'envoie dès que le serveur est de retour.';

  @override
  String get desktopRecoveryText =>
      'Chaque code vous connecte une fois si vous ne pouvez plus utiliser cet ordinateur. Gardez-les en lieu sûr. Vous ne les voyez que maintenant.';

  @override
  String get desktopRemoveFromComputer => 'Retirer de cet ordinateur';

  @override
  String get desktopRingDevice => 'Sonner sur';

  @override
  String get desktopRingDeviceGone => 'Non connecté : sonne sur la sortie de l’ordinateur';

  @override
  String get desktopRingNeedsMicrophone =>
      'Pour sonner sur un casque, NeoPBX a besoin de l\'autorisation du microphone.';

  @override
  String get desktopRingToneSystem => 'Par défaut';

  @override
  String get desktopSameAsComputer => 'Comme l\'ordinateur';

  @override
  String get desktopSearchAccount => 'compte serveur adresse';

  @override
  String get desktopSearchBrowser => 'URL CRM site navigateur appelant';

  @override
  String get desktopSearchChat => 'chat aperçu confidentialité alertes';

  @override
  String get desktopSearchClipboard => 'presse-papiers coller numéro';

  @override
  String get desktopSearchDock => 'écran moniteur ancrage position';

  @override
  String get desktopSearchLogout => 'déconnexion se déconnecter quitter';

  @override
  String get desktopSearchPrinter => 'imprimante imprimer fax file';

  @override
  String get desktopSearchShortcut => 'raccourci combinaison de touches';

  @override
  String get desktopSearchSound => 'sonnerie son haut-parleur casque sortie audio périphérique';

  @override
  String get desktopSearchStartup => 'démarrage automatique lancement connexion';

  @override
  String get desktopSearchStatus => 'présence disponibilité dérangement';

  @override
  String get desktopSearchSupport => 'assistance aide dépannage journaux';

  @override
  String get desktopSearchTheme => 'thème couleur affichage mode nuit';

  @override
  String get desktopSearchTray => 'zone notification arrière-plan fermer fenêtre';

  @override
  String get desktopSessionsEndThisComputer =>
      'Cela déconnecte cet ordinateur de ce système téléphonique. Vous pourrez vous reconnecter plus tard.';

  @override
  String get desktopSessionsThisComputer => 'Cet ordinateur';

  @override
  String get desktopSettingsKeyboard => 'Raccourcis clavier';

  @override
  String get desktopSettingsNoMatch => 'Aucun réglage ne correspond à la recherche.';

  @override
  String get desktopSettingsSearch => 'Rechercher un réglage';

  @override
  String get desktopSettingsSound => 'Son';

  @override
  String get desktopSetupPasskey => 'Utiliser une clé d\'accès sur cet ordinateur';

  @override
  String get desktopShortcutCallSelection => 'Appeler le numéro sélectionné';

  @override
  String get desktopShortcutCopy => 'Copiez un numéro dans n\'importe quel programme et appuyez sur le raccourci.';

  @override
  String get desktopShortcutInvalid =>
      'Ce raccourci ne fonctionne pas. Utilisez une touche de modification comme Ctrl, Alt ou Maj avec une touche, par exemple Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Aucun';

  @override
  String get desktopShortcutPress => 'Appuyez sur les touches, ou Retour arrière pour aucun';

  @override
  String get desktopShortcutSelect =>
      'Sélectionnez un numéro dans n\'importe quel programme et appuyez sur le raccourci.';

  @override
  String get desktopShortcutTaken => 'Un autre programme utilise ce raccourci. Choisissez-en un autre.';

  @override
  String get desktopShortcutWayland =>
      'Ce bureau ne laisse aucune app avoir de raccourcis quand un autre programme est au premier plan.';

  @override
  String get desktopShortcutsTitle => 'Clavier';

  @override
  String get desktopSignOutComputer => 'Se déconnecter de cet ordinateur';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Vous ne recevrez plus d\'appels de $name sur cet ordinateur tant que vous ne vous reconnecterez pas.';
  }

  @override
  String get desktopSignOutSystem => 'Se déconnecter de ce standard';

  @override
  String get desktopStartAtSignIn => 'Démarrer NeoPBX à l\'ouverture de session sur cet ordinateur';

  @override
  String get desktopStartTitle => 'Démarrage et liens téléphoniques';

  @override
  String get desktopStartup => 'Démarrer à la connexion';

  @override
  String get desktopStripAskBeforeCall => 'Demander avant d’appeler depuis la barre';

  @override
  String desktopStripCallPerson(String name) {
    return 'Appeler $name ?';
  }

  @override
  String get desktopStripEdge => 'Bord de l’écran';

  @override
  String get desktopStripEdgeLeft => 'Gauche';

  @override
  String get desktopStripEdgeRight => 'Droite';

  @override
  String get desktopStripFold => 'Replier';

  @override
  String get desktopStripMacCovers =>
      'macOS ne réserve aucun bord de l’écran aux applications, d’autres fenêtres peuvent donc passer sous NeoPBX.';

  @override
  String get desktopStripNoDock =>
      'Ce bureau ne laisse pas les applications occuper le bord de l’écran, NeoPBX s’ouvre donc dans une fenêtre normale.';

  @override
  String get desktopStripOpen => 'Ouvrir';

  @override
  String get desktopStripSearch => 'Nom ou numéro';

  @override
  String desktopTrayCall(String name) {
    return 'Appeler $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Appeler depuis $system';
  }

  @override
  String get desktopTrayInCall => 'En communication';

  @override
  String get desktopTrayKeepRunning => 'Continuer';

  @override
  String get desktopTrayQuit => 'Quitter';

  @override
  String get desktopTrayReady => 'Prêt à appeler';

  @override
  String get desktopTrayRinging => 'Un appel sonne';

  @override
  String get desktopTraySettings => 'Paramètres…';

  @override
  String get desktopTrayShow => 'Afficher NeoPBX';

  @override
  String get desktopUpdateBadSignature =>
      'Une mise à jour n\'a pas passé la vérification : sa signature n\'est pas celle de NeoPBX. Rien n\'a été installé.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'La version $version est disponible. Votre administrateur l\'installe sur cet ordinateur.';
  }

  @override
  String get desktopUpdateByItself => 'Installer les mises à jour quand NeoPBX n\'est pas utilisé';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX n\'a pas pu rechercher de mises à jour. Il réessaiera plus tard.';

  @override
  String desktopUpdateFailed(String version) {
    return 'La version $version n\'a pas pu être installée. NeoPBX continue de fonctionner comme avant.';
  }

  @override
  String get desktopUpdateFailedShort => 'Échec de la mise à jour';

  @override
  String desktopUpdateInstall(String version) {
    return 'Installer la version $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'Une installation de logiciel précédente a été interrompue sur cet ordinateur. Un administrateur doit exécuter « sudo dpkg --configure -a » avant que la mise à jour puisse être installée.';

  @override
  String get desktopUpdateLocked =>
      'Un autre programme installe des logiciels en ce moment. Réessaie la mise à jour plus tard.';

  @override
  String get desktopUpdateNoSpace => 'Il n’y a pas assez d’espace libre sur cet ordinateur pour la mise à jour.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX ne peut pas se remplacer dans son dossier. Pour recevoir les mises à jour, déplacez l\'AppImage dans un dossier que vous pouvez modifier.';

  @override
  String get desktopUpdateOthersOpen =>
      'Une autre personne a NeoPBX ouvert sur cet ordinateur. Installez la mise à jour quand elle l\'aura fermé.';

  @override
  String desktopUpdateReady(String version) {
    return 'La version $version est prête. NeoPBX redémarre pour l\'utiliser.';
  }

  @override
  String get desktopUpdateRestart => 'Redémarrer';

  @override
  String get desktopUpdateWaiting =>
      'Une mise à jour de NeoPBX est déjà en cours sur cet ordinateur. Elle s’installe dès que NeoPBX y est fermé.';

  @override
  String get desktopUpdateWaitsFax =>
      'Un fax est encore en route vers le système téléphonique. Redémarre une fois qu’il y est.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX a besoin du micro pour enregistrer une annonce. Autorisez le micro pour NeoPBX dans les réglages de l\'ordinateur, puis réessayez.';

  @override
  String get desktopWindowMaximize => 'Agrandir';

  @override
  String get desktopWindowMinimize => 'Réduire';

  @override
  String get desktopWindowRestore => 'Restaurer';

  @override
  String dialCallAgain(String name, String number) {
    return 'Rappeler $name, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'Appeler $name';
  }

  @override
  String get dialErase => 'Effacer le dernier caractère';

  @override
  String dialExtension(String number) {
    return 'Poste $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Appeler, remplit $name';
  }

  @override
  String get dialHash => 'Dièse';

  @override
  String get dialNothingTyped => 'Rien de saisi';

  @override
  String get dialPad => 'Clavier de numérotation';

  @override
  String get dialPaste => 'Coller';

  @override
  String get dialPasteNotANumber => 'Ce texte ne contient pas de numéro de téléphone.';

  @override
  String get dialPlaceholder => 'Saisissez un nom ou un numéro';

  @override
  String get dialPlus => 'Ajouter un signe plus';

  @override
  String get dialSmartPasteCallCopied => 'Appeler le numéro copié';

  @override
  String get dialSmartPasteLabel => 'Numéro du presse-papiers';

  @override
  String get dialStar => 'Étoile';

  @override
  String get errorAddressBlocked => 'Les requêtes depuis votre adresse sont bloquées.';

  @override
  String get errorCertificateAuthority =>
      'Cet appareil ne fait pas confiance à l’autorité qui a émis le certificat de cette adresse, l’application ne se connecte donc pas.';

  @override
  String get errorCertificateExpired =>
      'Le certificat de cette adresse a expiré ou n’est pas encore valide, l’application ne se connecte donc pas.';

  @override
  String get errorCertificateManaged =>
      'Si votre organisation a sa propre autorité, son administrateur l’ajoute pour NeoPBX dans la gestion des appareils.';

  @override
  String get errorCertificateName =>
      'Le certificat présenté à cette adresse est celui d’un autre serveur, l’application ne se connecte donc pas.';

  @override
  String get errorNetwork => 'Impossible de joindre le serveur. Vérifiez votre connexion et réessayez.';

  @override
  String get errorNoPermission => 'Vous n’avez pas l’autorisation de faire ceci. Demandez à un administrateur.';

  @override
  String get errorRateLimited => 'Trop de demandes. Patientez un instant et réessayez.';

  @override
  String get errorServer => 'Une erreur est survenue sur le serveur. Réessayez.';

  @override
  String get errorTryAgain => 'Réessayer';

  @override
  String get faxActionFailed => 'Cela n\'a pas fonctionné. Réessayez.';

  @override
  String get faxAllBoxes => 'Toutes';

  @override
  String get faxAnswer => 'Répondre par fax';

  @override
  String get faxApiNoExtension => 'Il vous faut un poste pour envoyer des fax.';

  @override
  String get faxApiNumberNotAllowed =>
      'Votre poste ne peut pas appeler ce numéro, il ne peut donc pas recevoir de fax de votre part. Demandez à un administrateur.';

  @override
  String get faxApiNumberUnreachable =>
      'Aucune ligne n\'atteint ce numéro. Vérifiez le numéro ou demandez à un administrateur.';

  @override
  String get faxApiPagesBusy =>
      'Le serveur dessine beaucoup de pages de fax en ce moment. Réessayez dans quelques secondes.';

  @override
  String get faxApiRecipientEmergency => 'Un fax ne part jamais vers un numéro d\'urgence. Appelez plutôt ce numéro.';

  @override
  String get faxApiRecipientHelpLine => 'Un fax ne part jamais vers une ligne d\'aide. Appelez plutôt ce numéro.';

  @override
  String get faxApiRecipientInternal => 'Ce numéro interne n\'est pas une boîte de fax. Saisissez un numéro de fax.';

  @override
  String get faxApiRecipientOwnBox =>
      'C\'est le numéro de la boîte elle-même. Saisissez le numéro de fax du destinataire.';

  @override
  String get faxBack => 'Retour aux fax';

  @override
  String get faxCall => 'Appeler';

  @override
  String faxCancelMessage(String name) {
    return 'Le fax à $name n\'est pas envoyé. Les pages déjà parties restent chez le destinataire.';
  }

  @override
  String get faxCancelTitle => 'Arrêter ce fax ?';

  @override
  String get faxCancelled => 'Le fax a été arrêté.';

  @override
  String get faxCover => 'Page de garde';

  @override
  String get faxDelete => 'Supprimer';

  @override
  String get faxDeleteAsk => 'Supprimer…';

  @override
  String get faxDeleteMessage => 'Le fax est supprimé pour tous ceux qui lisent cette boîte.';

  @override
  String faxDeleteTitle(String name) {
    return 'Supprimer le fax avec $name ?';
  }

  @override
  String get faxDeleted => 'Le fax a été supprimé.';

  @override
  String get faxDocuments => 'Documents';

  @override
  String get faxDownloadPdf => 'Télécharger en PDF';

  @override
  String get faxErrorBarred => 'Ce poste ne peut pas appeler ce numéro.';

  @override
  String get faxErrorBlocked => 'Le numéro est bloqué.';

  @override
  String get faxErrorBusy => 'La ligne était occupée.';

  @override
  String get faxErrorCallLimit => 'Une limite d\'appels du poste de l\'expéditeur est atteinte.';

  @override
  String get faxErrorCancelled => 'Le fax a été annulé.';

  @override
  String get faxErrorDocumentError => 'Le document du fax n’a pas pu être lu.';

  @override
  String get faxErrorFailed => 'Le fax a échoué.';

  @override
  String get faxErrorFaxFailed => 'Les télécopieurs n\'ont pas pu terminer le fax.';

  @override
  String get faxErrorHungUp => 'L\'autre côté a raccroché pendant le fax.';

  @override
  String get faxErrorIncomplete => 'Toutes les pages ne sont pas arrivées.';

  @override
  String get faxErrorInterrupted => 'Le serveur a redémarré pendant le fax.';

  @override
  String faxErrorLineDropped(String page) {
    return 'La ligne a coupé à la page $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'Le serveur a redémarré pendant ce fax, il est donc peut-être arrivé chez le destinataire. Vérifiez auprès de lui avant de le renvoyer.';

  @override
  String get faxErrorNegotiationFailed => 'Les fax ne se sont pas mis d’accord sur la façon d’envoyer.';

  @override
  String get faxErrorNoAnswer => 'Personne n\'a répondu.';

  @override
  String get faxErrorNoExtension => 'L\'expéditeur n\'a pas de poste.';

  @override
  String get faxErrorNoPages => 'Aucune page n\'est arrivée.';

  @override
  String get faxErrorNoRoute => 'Aucune règle sortante ne couvre ce numéro.';

  @override
  String get faxErrorNotAFax => 'Aucun fax n’a répondu à ce numéro.';

  @override
  String get faxErrorRecipientInvalid => 'Les fax ne peuvent pas aller vers ce numéro.';

  @override
  String get faxErrorRefused => 'Les appels vers ce numéro sont refusés.';

  @override
  String get faxErrorSenderLeft => 'L\'expéditeur ne peut plus envoyer depuis cette boîte.';

  @override
  String get faxErrorTimeout => 'Le fax a pris trop de temps.';

  @override
  String get faxErrorTooLarge => 'Le fax était trop volumineux pour être conservé.';

  @override
  String get faxErrorTransmissionFailed => 'Les pages ne sont pas passées correctement.';

  @override
  String get faxErrorTrunksFailed => 'Aucun trunk n\'a pu prendre l\'appel.';

  @override
  String get faxErrorUnavailable => 'Le numéro était injoignable.';

  @override
  String get faxErrorUnknownNumber => 'Le numéro n\'existe pas.';

  @override
  String faxFileDown(String name) {
    return 'Descendre $name';
  }

  @override
  String faxFileRemove(String name) {
    return 'Retirer $name';
  }

  @override
  String faxFileUp(String name) {
    return 'Monter $name';
  }

  @override
  String get faxFiles => 'Fichiers';

  @override
  String get faxForward => 'Transférer par e-mail…';

  @override
  String faxForwardDomains(String domains) {
    return 'Uniquement les adresses de $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'nom@example.com';

  @override
  String get faxForwardSend => 'Transférer';

  @override
  String get faxForwardTitle => 'Transférer par e-mail';

  @override
  String get faxForwardTo => 'À';

  @override
  String get faxForwardedOne => 'Le fax part par e-mail.';

  @override
  String get faxFrom => 'De';

  @override
  String get faxLeftMinute => 'encore 1 minute environ';

  @override
  String faxLeftMinutes(String count) {
    return 'encore $count minutes environ';
  }

  @override
  String get faxLeftSeconds => 'encore quelques secondes';

  @override
  String get faxLeftUnderMinute => 'encore moins d’une minute';

  @override
  String get faxLoadFailed => 'Les fax n\'ont pas pu être chargés.';

  @override
  String get faxMarkUnread => 'Marquer comme non lu';

  @override
  String faxMore(String name) {
    return 'Plus pour le fax avec $name';
  }

  @override
  String get faxMyBox => 'Personnelle';

  @override
  String get faxNew => 'Nouveau fax';

  @override
  String get faxNewTo => 'Nouveau fax à ce numéro';

  @override
  String get faxNoBoxText => 'Demandez une boîte de fax à un administrateur.';

  @override
  String get faxNoBoxTitle => 'Aucune boîte de fax';

  @override
  String get faxNoCamera => 'Cet appareil n’a pas d’appareil photo pour numériser.';

  @override
  String get faxNoPictures => 'Ce serveur ne peut pas afficher les pages. Téléchargez le PDF pour lire le fax.';

  @override
  String get faxNone => 'Aucun fax pour l\'instant.';

  @override
  String get faxNoneFound => 'Aucun fax ne correspond.';

  @override
  String get faxNote => 'Note sur la page de garde';

  @override
  String get faxNotePlaceholder => 'Une note pour le destinataire';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'Le fax pour $name n’a pas été envoyé. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'Le fax pour $name est parti.';
  }

  @override
  String faxPage(String page) {
    return 'Page $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Page $page sur $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count page';
  }

  @override
  String faxPagesOther(String count) {
    return '$count pages';
  }

  @override
  String get faxPagesStrip => 'Pages';

  @override
  String get faxPhotos => 'Photos';

  @override
  String get faxPreview => 'Pages telles que le destinataire les reçoit';

  @override
  String get faxPreviewEmpty => 'Ajoutez un document ou la page de garde pour voir les pages.';

  @override
  String get faxPreviewLoading => 'Préparation des pages';

  @override
  String get faxPreviewTo => 'Saisissez un numéro de fax ou un nom pour commencer.';

  @override
  String get faxPrint => 'Imprimer';

  @override
  String get faxPrintAgain => 'Réimprimer';

  @override
  String faxPrintCancelled(String printer) {
    return 'Non imprimé : $printer a été supprimée.';
  }

  @override
  String get faxPrintElsewhere => 'Imprimer sur une autre imprimante';

  @override
  String get faxPrintElsewhereNone => 'Aucune autre imprimante n\'est prête.';

  @override
  String faxPrintFailed(String printer) {
    return 'Non imprimé sur $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Imprimé sur $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Impression sur $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Peut-être déjà imprimé sur $printer. Vérifiez sur place avant de réimprimer.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'En attente de $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Supprimer';

  @override
  String get faxPrintoutsDiscardMessage =>
      'Elles sont supprimées de cet ordinateur. Imprimez-les de nouveau pour les envoyer.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Supprimer l\'impression en attente ?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Supprimer $count impressions en attente ?';
  }

  @override
  String get faxPrintoutsJoin => 'Ajouter ses pages à ce fax';

  @override
  String faxPrintoutsMoreOne(String count) {
    return '$count autre impression en attente';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return '$count autres impressions en attente';
  }

  @override
  String get faxPrintoutsOpen => 'Ouvrir';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count impression en attente depuis $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count impressions en attente depuis $time';
  }

  @override
  String get faxProgressConnected => 'Connecté';

  @override
  String get faxProgressDialling => 'Numérotation';

  @override
  String faxProgressFailed(String reason) {
    return 'Non envoyé. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Non reçu. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Réception de la page $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, nouvel essai à $time ($attempt sur $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Envoi de la page $page sur $pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Envoi de la page $page sur $pages';
  }

  @override
  String get faxProgressWaiting => 'En attente d\'envoi';

  @override
  String get faxReasonBusy => 'Occupé';

  @override
  String get faxReasonCallLimit => 'Limite d\'appels atteinte';

  @override
  String get faxReasonFailed => 'Échec';

  @override
  String get faxReasonFaxFailed => 'Les télécopieurs ne se sont pas entendus';

  @override
  String get faxReasonHungUp => 'L\'autre partie a raccroché';

  @override
  String get faxReasonNoAnswer => 'Pas de réponse';

  @override
  String get faxReasonTimeout => 'Trop long';

  @override
  String get faxReasonTrunksFailed => 'Aucune ligne libre';

  @override
  String get faxReasonUnavailable => 'Injoignable';

  @override
  String get faxReceived => 'reçu';

  @override
  String get faxRefuseCorrupt => 'Un fichier est illisible. Ouvrez-le, enregistrez-le en PDF et ajoutez-le à nouveau.';

  @override
  String get faxRefuseFailed => 'Le fax ne peut pas être préparé. Réessayez dans un instant.';

  @override
  String get faxRefuseNoExtension => 'Il vous faut un poste pour envoyer des fax. Demandez-en un à un administrateur.';

  @override
  String get faxRefuseNumber => 'Ce n\'est pas un numéro de fax. Vérifiez-le et saisissez-le à nouveau.';

  @override
  String get faxRefusePdf =>
      'Ce serveur ne lit pas les PDF. Ajoutez les pages en images ou demandez à un administrateur d\'installer poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'Les fichiers dépassent $size. Retirez-en ou numérisez-les avec une résolution plus basse.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Un fax compte au plus $pages pages. Retirez des pages ou envoyez deux fax.';
  }

  @override
  String get faxRefuseUnsupported =>
      'Ce fichier n\'est ni un PDF ni une image. Enregistrez-le en PDF et ajoutez-le à nouveau.';

  @override
  String get faxRetried => 'Le fax est renvoyé.';

  @override
  String get faxScan => 'Numériser';

  @override
  String get faxScanAgain => 'Reprendre';

  @override
  String get faxScanCrop => 'Faites glisser les coins jusqu’aux bords de la page.';

  @override
  String faxScanName(String page) {
    return 'Numérisation $page';
  }

  @override
  String get faxScanUse => 'Utiliser la page';

  @override
  String get faxSearch => 'Rechercher des fax';

  @override
  String get faxSearchPlaceholder => 'Nom, numéro ou objet';

  @override
  String get faxSend => 'Envoyer un fax';

  @override
  String get faxSendAgain => 'Renvoyer';

  @override
  String get faxSendNow => 'Envoyer';

  @override
  String faxSendPagesOne(String count) {
    return 'Envoyer $count page';
  }

  @override
  String faxSendPagesOther(String count) {
    return 'Envoyer $count pages';
  }

  @override
  String get faxSent => 'envoyé';

  @override
  String get faxShare => 'Partager le PDF';

  @override
  String get faxStageDone => 'Terminé';

  @override
  String get faxStatusCancelled => 'Annulé';

  @override
  String get faxStop => 'Arrêter le fax';

  @override
  String get faxSwitch => 'Messagerie ou fax';

  @override
  String faxTabNew(String count) {
    return 'Messagerie et fax, $count nouveaux';
  }

  @override
  String get faxTo => 'À';

  @override
  String get faxToChange => 'Choisir un autre destinataire';

  @override
  String get faxToPlaceholder => 'Numéro de fax ou nom';

  @override
  String get faxUnknownNumber => 'Numéro inconnu';

  @override
  String get faxUnread => 'non lu';

  @override
  String forwardActiveAll(String number) {
    return 'Tous les appels vont au $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Les appels pendant une communication vont au $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Les appels sans réponse vont au $number';
  }

  @override
  String get forwardTurnOff => 'Désactiver';

  @override
  String forwardingAllCallers(String when) {
    return '$when : tous les appelants';
  }

  @override
  String get forwardingAllCallersShort => 'Tous les appelants';

  @override
  String get forwardingBoxUnknown => 'Une messagerie que tu ne vois pas';

  @override
  String get forwardingBusyNow => 'Occupé';

  @override
  String get forwardingCallerPattern => 'Appelants';

  @override
  String get forwardingCallerPatternHint =>
      'Un numéro, un poste, anonymous, ou des chiffres avec * au début ou à la fin. Vide pour tous les appelants.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Appelants : $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'Le renvoi a été modifié entre-temps. L\'état actuel est maintenant affiché ; refais ta modification.';

  @override
  String get forwardingChooseBox => 'Choisir une messagerie';

  @override
  String get forwardingChooseExtension => 'Choisir un poste';

  @override
  String get forwardingColDays => 'Jours';

  @override
  String get forwardingDaysEvery => 'Tous les jours';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, de $from à $to';
  }

  @override
  String get forwardingDaysWeekdays => 'Du lundi au vendredi';

  @override
  String get forwardingDaysWeekend => 'Week-end';

  @override
  String get forwardingDid => 'Numéro appelé';

  @override
  String get forwardingDidHint => 'Seulement les appels vers ce numéro. Vide pour tous les appels.';

  @override
  String forwardingDidLine(String number) {
    return 'Vers $number';
  }

  @override
  String get forwardingDndNote =>
      'Ne pas déranger ne fait sonner aucun appareil. Les appels vont là où les règles ci-dessous l\'indiquent, ou se terminent. Pendant une heure après un appel d\'urgence, les appels de l\'extérieur sonnent quand même, car les secours pourraient rappeler.';

  @override
  String get forwardingDuration => 'Pendant combien de temps';

  @override
  String get forwardingDurationHint => 'Ensuite, le statut revient au précédent.';

  @override
  String get forwardingDurationNone => 'Jusqu\'à ce que je le change';

  @override
  String get forwardingExceptionAdd => 'Ajouter une exception';

  @override
  String get forwardingExceptionAddTitle => 'Ajouter une exception';

  @override
  String get forwardingExceptionDelete => 'Supprimer';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Supprimer l\'exception $name ? Ses appels suivent à nouveau les règles du statut.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Supprimer l\'exception';

  @override
  String get forwardingExceptionDeleted => 'Exception supprimée.';

  @override
  String get forwardingExceptionDestination => 'Où vont les appels';

  @override
  String get forwardingExceptionEdit => 'Modifier';

  @override
  String get forwardingExceptionEditTitle => 'Modifier l\'exception';

  @override
  String get forwardingExceptionName => 'Nom';

  @override
  String get forwardingExceptionNameHint => 'Pour la retrouver, par exemple Bureau de Hambourg.';

  @override
  String get forwardingExceptionSave => 'Enregistrer l\'exception';

  @override
  String get forwardingExceptionSaved => 'Exception enregistrée.';

  @override
  String get forwardingExceptionUnnamed => 'Sans nom';

  @override
  String get forwardingExceptionsEmpty => 'Aucune exception. Chaque appel suit les règles du statut.';

  @override
  String get forwardingExceptionsNote =>
      'Les exceptions passent avant les règles du statut, dans cet ordre. La première qui correspond à l\'appelant, au numéro et à l\'heure prend l\'appel.';

  @override
  String get forwardingExceptionsTitle => 'Exceptions';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when : appelants externes';
  }

  @override
  String get forwardingFollowHours => 'Changer le statut avec les horaires';

  @override
  String get forwardingFollowHoursHint =>
      'Un statut choisi à la main reste jusqu\'au prochain changement des horaires.';

  @override
  String get forwardingFrom => 'De';

  @override
  String get forwardingHoursInvalid => 'Saisissez les deux heures, ou aucune, et deux heures différentes.';

  @override
  String get forwardingHoursNote =>
      'Sans jours, tous les jours comptent. Sans heures, toute la journée compte. Les heures sont dans le fuseau du service.';

  @override
  String get forwardingHoursTitle => 'Jours et heures';

  @override
  String get forwardingIgnoreRingGroups => 'Ne pas me faire sonner pour les groupes d\'appel';

  @override
  String forwardingInternalCallers(String when) {
    return '$when : appelants de ce standard';
  }

  @override
  String get forwardingLoadFailed => 'Le chargement a échoué.';

  @override
  String get forwardingMessage => 'Message';

  @override
  String get forwardingMessageHint => 'Les autres le voient à côté de votre statut, par exemple De retour à 14 h.';

  @override
  String get forwardingMobileConfirm => 'Accepter les appels sur le mobile avec 1';

  @override
  String get forwardingMobileConfirmHint =>
      'Le mobile entend un signal et prend l\'appel avec 1. Un appel pris par la messagerie du mobile compte alors comme sans réponse.';

  @override
  String get forwardingMobileNumber => 'Numéro de mobile';

  @override
  String get forwardingMobileNumberHint =>
      'Le numéro que Mon mobile appelle. L\'appel sort comme un appel que vous passez, avec votre restriction d\'appels.';

  @override
  String get forwardingMobileTitle => 'Mon mobile';

  @override
  String get forwardingMultipleCalls => 'Accepter d\'autres appels pendant une communication';

  @override
  String get forwardingMultipleCallsHint =>
      'Désactivé : pendant une communication, les nouveaux appels suivent la règle d\'occupation.';

  @override
  String get forwardingNameCustom1 => 'Nom du premier statut personnel';

  @override
  String get forwardingNameCustom2 => 'Nom du second statut personnel';

  @override
  String get forwardingNamesNote => 'Vos noms pour les deux statuts personnels. Vide reprend le nom du standard.';

  @override
  String get forwardingNamesTitle => 'Noms des statuts';

  @override
  String get forwardingNoExtension =>
      'Votre compte n\'a pas de poste, donc ni statut ni renvoi. Demandez-en un à un administrateur.';

  @override
  String get forwardingOfficeHoursTitle => 'Horaires';

  @override
  String get forwardingPickPlace => 'Choisir une destination';

  @override
  String get forwardingPush => 'Notifier les applications des appels entrants';

  @override
  String get forwardingQueues => 'Files d\'attente';

  @override
  String get forwardingQueuesHint =>
      'Ce que ce statut fait de tes connexions aux files. Se déconnecter te retire de tes files et t’y reconnecte dès que tu choisis un statut qui ne déconnecte pas.';

  @override
  String get forwardingQueuesKeep => 'Ne rien changer';

  @override
  String get forwardingQueuesLogIn => 'Me connecter à mes files';

  @override
  String get forwardingQueuesLogOut => 'Me déconnecter de mes files';

  @override
  String get forwardingRebound => 'Refaire sonner ici si personne ne répond là-bas';

  @override
  String get forwardingRingDevices => 'Faire sonner mes appareils';

  @override
  String get forwardingRingDevicesHint => 'Désactivé, chaque appel va tout de suite à la règle de non-réponse.';

  @override
  String get forwardingRingMobile => 'Faire sonner mon mobile en même temps';

  @override
  String get forwardingRingMobileHint => 'Nécessite un numéro de mobile ci-dessous.';

  @override
  String get forwardingRingSeconds => 'Durée de sonnerie en secondes';

  @override
  String get forwardingRingSecondsHint =>
      'Combien de temps les appareils sonnent avant qu\'un appel compte comme sans réponse. 0 reprend la durée du poste.';

  @override
  String get forwardingRingSecondsInvalid => 'La durée de sonnerie est 0 ou de 5 à 600 secondes.';

  @override
  String get forwardingRulesNote =>
      'Choisissez un statut, puis indiquez où vont ses appels. Les appelants de ce standard et les appelants externes peuvent aller à des endroits différents.';

  @override
  String get forwardingRulesTitle => 'Renvoi par statut';

  @override
  String get forwardingSameForAll => 'Identique pour tous les appelants';

  @override
  String get forwardingSave => 'Enregistrer le renvoi';

  @override
  String get forwardingSaveFailed => 'Le renvoi n\'a pas pu être enregistré.';

  @override
  String get forwardingSaved => 'Renvoi enregistré.';

  @override
  String get forwardingSendTo => 'Envoyer les appels vers';

  @override
  String get forwardingSkipHolidays => 'Pas les jours fériés';

  @override
  String get forwardingStatusCustom1 => 'Pause déjeuner';

  @override
  String get forwardingStatusCustom2 => 'Déplacement';

  @override
  String get forwardingTargetBusy => 'Tonalité occupée';

  @override
  String get forwardingTargetCallFlow => 'Flux d\'appels';

  @override
  String get forwardingTargetExtension => 'Un autre poste';

  @override
  String get forwardingTargetExternal => 'Numéro externe';

  @override
  String get forwardingTargetFax => 'Boîte de fax';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'Une règle de $status n\'a pas de poste ou de numéro.';
  }

  @override
  String get forwardingTargetMenu => 'Menu';

  @override
  String get forwardingTargetMissing => 'Choisissez un poste ou saisissez un numéro.';

  @override
  String get forwardingTargetMyMobile => 'Mon mobile';

  @override
  String get forwardingTargetNone => 'Nulle part, terminer l\'appel';

  @override
  String get forwardingTargetQueue => 'File';

  @override
  String get forwardingTargetRingGroup => 'Groupe d\'appel';

  @override
  String get forwardingTargetUnknown => 'Une destination que tu ne peux pas voir';

  @override
  String get forwardingTargetVoicemail => 'Messagerie vocale';

  @override
  String get forwardingTo => 'À';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Jusqu\'au $at, puis $status';
  }

  @override
  String get forwardingWhenBreak => 'Pendant les pauses';

  @override
  String get forwardingWhenBusy => 'Si occupé';

  @override
  String get forwardingWhenBusyHint => 'Quand vous ne prenez plus d\'appels ou en refusez un.';

  @override
  String get forwardingWhenClosed => 'Hors horaires d’ouverture';

  @override
  String get forwardingWhenHoliday => 'Les jours fériés';

  @override
  String get forwardingWhenNoAnswer => 'Si personne ne répond';

  @override
  String get forwardingWhenNoAnswerHint => 'Après la durée de sonnerie, ou tout de suite si aucun appareil ne sonne.';

  @override
  String get forwardingWhenOpen => 'Pendant les horaires';

  @override
  String get forwardingWhenTimes => 'Certains jours et à certaines heures';

  @override
  String get forwardingWhenUnregistered => 'Si aucun appareil n\'est connecté';

  @override
  String get forwardingWhenUnregisteredHint =>
      'Quand aucun de vos téléphones, applications ou téléphones web n\'est connecté.';

  @override
  String get hold => 'Attente';

  @override
  String get keypad => 'Clavier';

  @override
  String get knockAdmit => 'Admettre';

  @override
  String knockCount(String count) {
    return 'En attente : $count';
  }

  @override
  String get knockDeny => 'Refuser';

  @override
  String get knockFailed => 'Cela n\'a pas fonctionné. Réessayez.';

  @override
  String get knockJoin => 'Rejoindre';

  @override
  String knockMore(String count) {
    return '$count autres attendent';
  }

  @override
  String get knockNone => 'Personne n\'attend pour le moment';

  @override
  String get knockNotice => 'Quelqu\'un attend votre réunion';

  @override
  String get knockPersonal => 'Salle personnelle';

  @override
  String get knockTitle => 'Personnes qui attendent vos réunions';

  @override
  String get microphone => 'Microphone';

  @override
  String get mute => 'Muet';

  @override
  String get password => 'Mot de passe';

  @override
  String get phoneDeviceDisabled =>
      'Cet appareil est désactivé pour les appels. Demandez à un administrateur de l\'activer.';

  @override
  String get phoneDeviceRemoved =>
      'Cet appareil a été supprimé. Reconnectez-vous pour passer et recevoir des appels ici.';

  @override
  String get phoneNoCalls => 'Aucun appel possible sur cet appareil pour le moment.';

  @override
  String get phoneReplaced => 'Le téléphone a été ouvert dans une autre copie de cette application.';

  @override
  String get phoneServerRefused => 'Le serveur n\'a pas accepté cet appareil.';

  @override
  String get phoneSetupCopy => 'Copier le lien';

  @override
  String get phoneSetupExpired => 'Le lien de configuration a expiré.';

  @override
  String get phoneSetupHide => 'Masquer';

  @override
  String get phoneSetupLink => 'Lien de configuration de l’application';

  @override
  String get phoneSetupQr => 'Code QR de configuration de l’application';

  @override
  String get phoneSetupReplace => 'Remplacer';

  @override
  String get phoneSetupScan =>
      'Scannez ce code dans l’application NeoPBX. Le lien fonctionne une fois et expire au bout de cinq minutes.';

  @override
  String get phoneSetupShow => 'Afficher le code QR';

  @override
  String get phoneSetupTitle => 'Configurer l’application pour téléphone';

  @override
  String get phoneSignInUnreadable =>
      'L\'application ne peut pas lire la connexion enregistrée. Déverrouillez le trousseau ou reconnectez-vous.';

  @override
  String get pushCheckBattery =>
      'L’économie de batterie peut empêcher les appels de sonner quand NeoPBX est en arrière-plan.';

  @override
  String get pushCheckDoNotDisturb =>
      'Ne pas déranger retient les appels. Autorisez les appels de tout le monde pour les entendre sonner.';

  @override
  String get pushCheckFullScreen =>
      'Les appels ne peuvent pas s’afficher en plein écran quand le téléphone est verrouillé.';

  @override
  String get pushCheckMicrophone => 'Le micro est désactivé pour NeoPBX. Votre interlocuteur ne vous entend pas.';

  @override
  String get pushCheckNotifications =>
      'Les notifications sont désactivées pour NeoPBX. Les appels peuvent ne pas s’afficher quand l’app est fermée.';

  @override
  String get pushChecksOk => 'Rien sur ce téléphone n’empêche les appels de sonner.';

  @override
  String get pushChecksText => 'Vérifiez que les appels arrivent sur ce téléphone quand NeoPBX est fermé.';

  @override
  String get pushChecksTitle => 'Appels quand l’app est fermée';

  @override
  String get pushEndedOffline => 'L’appel s’est terminé pendant que ce téléphone était hors ligne.';

  @override
  String get pushNewFax => 'Nouveau fax';

  @override
  String get pushNewVoicemail => 'Nouveau message vocal';

  @override
  String get pushOnlyWhileOpen =>
      'Cette version n’a pas de service push, les appels n’arrivent donc que lorsque NeoPBX est ouvert.';

  @override
  String get pushProvisionalCaller => 'Appel NeoPBX';

  @override
  String get pushTestButton => 'Envoyer un appel de test à ce téléphone';

  @override
  String get pushTestCallName => 'Appel de test NeoPBX';

  @override
  String get pushTestLost =>
      'L’appel de test a quitté le standard mais n’a pas atteint ce téléphone. Vérifiez les points ci-dessus.';

  @override
  String get pushTestRang => 'L’appel de test a sonné sur ce téléphone.';

  @override
  String get pushTestRefused =>
      'Le service push a refusé l’appel de test. Demandez à votre administrateur de vérifier le relais push.';

  @override
  String get pushTestSent =>
      'Fermez l’app ou verrouillez le téléphone maintenant. L’appel de test sonne dans 10 secondes.';

  @override
  String get pushTestUnknown => 'Le standard ne peut pas dire ce qu’est devenu l’appel de test.';

  @override
  String get pushTestWaiting => 'L’appel de test est en route.';

  @override
  String get queuesActionFailed => 'Cela n\'a pas fonctionné. Réessayez.';

  @override
  String get queuesEndBreak => 'Terminer la pause';

  @override
  String get queuesLogInAll => 'Tout connecter';

  @override
  String get queuesLogOutAll => 'Tout déconnecter';

  @override
  String get queuesLoggedIn => 'Connecté';

  @override
  String queuesLoggedInTo(String name) {
    return 'Connecté à $name';
  }

  @override
  String get queuesMineFailed => 'Vos files n\'ont pas pu être chargées.';

  @override
  String get queuesOnBreakSince => 'En pause depuis';

  @override
  String get queuesStateAvailable => 'Libre';

  @override
  String get queuesStateBusy => 'En communication';

  @override
  String get queuesStateLoggedOut => 'Déconnecté';

  @override
  String get queuesStateOnBreak => 'En pause';

  @override
  String get queuesStateRinging => 'Sonne';

  @override
  String get queuesStateWrapUp => 'Post-traitement';

  @override
  String get queuesTakeBreak => 'Faire une pause';

  @override
  String get queuesTitle => 'Mes files d\'attente';

  @override
  String get readOnlyPage => 'Vous pouvez consulter cette page, mais pas la modifier.';

  @override
  String get recentAddContact => 'Ajouter aux contacts';

  @override
  String get recentAll => 'Tous';

  @override
  String get recentCallBack => 'Rappeler';

  @override
  String get recentContactsDenied =>
      'Autorisez les contacts dans les réglages du téléphone pour enregistrer ce numéro.';

  @override
  String get recentCopyNumber => 'Copier le numéro';

  @override
  String get recentDetailFailed => 'Les détails de l\'appel n\'ont pas pu être chargés.';

  @override
  String get recentEarpiece => 'Écouteur';

  @override
  String get recentElsewhere => 'Pris par quelqu\'un d\'autre';

  @override
  String get recentEmptyIncoming => 'Aucun appel entrant.';

  @override
  String get recentEmptyMissed => 'Aucun appel manqué.';

  @override
  String get recentEmptyOutgoing => 'Aucun appel sortant.';

  @override
  String get recentEmptyText => 'Les appels que vous passez et recevez sur vos appareils apparaissent ici.';

  @override
  String get recentEmptyTitle => 'Pas encore d’appels';

  @override
  String get recentFactCall => 'Appel';

  @override
  String get recentFactDevice => 'Appareil';

  @override
  String get recentFactLength => 'Durée';

  @override
  String get recentFactLine => 'Ligne';

  @override
  String get recentFactQuality => 'Qualité';

  @override
  String get recentFactQueue => 'File d\'attente';

  @override
  String get recentFactWhen => 'Quand';

  @override
  String get recentHelpLine => 'Ligne d\'aide';

  @override
  String get recentHiddenNumber => 'Numéro masqué';

  @override
  String get recentIncoming => 'Entrant';

  @override
  String get recentLoadFailed => 'Les appels n\'ont pas pu être chargés.';

  @override
  String get recentLoadMore => 'Charger plus';

  @override
  String get recentMissed => 'Manqué';

  @override
  String get recentMissedAsFax => 'Appel manqué, ressemblait à un fax';

  @override
  String get recentNoExtension => 'Votre compte n\'a pas encore de poste.';

  @override
  String get recentOpenDialPad => 'Ouvrir le clavier';

  @override
  String get recentOutgoing => 'Sortant';

  @override
  String get recentPause => 'Pause';

  @override
  String get recentPlay => 'Lire';

  @override
  String get recentPlayerFailed => 'Le son n\'a pas pu être lu.';

  @override
  String get recentPosition => 'Position';

  @override
  String get recentRecordingForbidden => 'Vous ne pouvez pas écouter les enregistrements sur ce serveur.';

  @override
  String get recentRecordingProcessing => 'L\'enregistrement est en cours de préparation.';

  @override
  String get recentRecordingTitle => 'Enregistrement';

  @override
  String get recentSavedContact => 'Enregistré dans les contacts';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Interlocuteur $channel';
  }

  @override
  String get recentSummaryTitle => 'Résumé';

  @override
  String get recentTranscribe => 'Transcrire';

  @override
  String get recentTranscriptLoadFailed => 'La transcription n\'a pas pu être chargée.';

  @override
  String get recentTranscriptNone => 'Il n\'y a pas de transcription.';

  @override
  String get recentTranscriptPending => 'La transcription est en cours.';

  @override
  String get recentTranscriptSilent => 'Personne n\'y a parlé.';

  @override
  String get recentTranscriptTitle => 'Transcription';

  @override
  String get record => 'Enregistrer';

  @override
  String get recordingsActionFailed => 'Cela n\'a pas fonctionné. Réessayez.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from à $to';
  }

  @override
  String get recordingsDelete => 'Supprimer';

  @override
  String get recordingsDeleteConfirm =>
      'L\'enregistrement est supprimé sur le serveur et dans l\'archive. Cette action est définitive.';

  @override
  String get recordingsDeleteTitle => 'Supprimer cet enregistrement ?';

  @override
  String get recordingsEmpty => 'Aucun appel n\'a encore été enregistré.';

  @override
  String get recordingsLoadFailed => 'Les enregistrements n\'ont pas pu être chargés.';

  @override
  String recordingsMissingAll(String party) {
    return '$party : non enregistré';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party : non enregistré à partir de $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party : non enregistré de $from à $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party : non enregistré jusqu\'à $to';
  }

  @override
  String get recordingsNotPlayable => 'Cet enregistrement n\'a pas de fichier à lire.';

  @override
  String get recordingsTitle => 'Enregistrements';

  @override
  String get recoveryCode => 'Code de récupération';

  @override
  String get refresh => 'Actualiser';

  @override
  String get retry => 'Réessayer';

  @override
  String get save => 'Enregistrer';

  @override
  String get sessionsAppHeading => 'Sessions des applications';

  @override
  String get sessionsBrowserHeading => 'Sessions de navigateur';

  @override
  String get sessionsBrowserWebOnly =>
      'Les sessions de navigateur ne peuvent être consultées et fermées que dans la console web.';

  @override
  String get sessionsEmpty => 'Aucune session.';

  @override
  String get sessionsEnd => 'Terminer';

  @override
  String get sessionsEndFailed => 'Impossible de terminer la session.';

  @override
  String get sessionsEndThisPhone =>
      'Cela déconnecte ce téléphone de ce standard. Vous pourrez vous reconnecter plus tard.';

  @override
  String sessionsLastSeen(String time) {
    return 'Dernière activité : $time';
  }

  @override
  String get sessionsLoadFailed => 'Impossible de charger les sessions.';

  @override
  String get sessionsOwnNote => 'Où votre compte est connecté en ce moment.';

  @override
  String get sessionsSignOutEverywhere => 'Se déconnecter partout…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Chaque session de votre compte se termine, celle-ci aussi. Vous vous reconnectez ensuite.';

  @override
  String sessionsStartedAt(String date) {
    return 'Connecté le $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Connecté le $date depuis $ip';
  }

  @override
  String get sessionsTitle => 'Sessions';

  @override
  String get sessionsUnknownDevice => 'Navigateur inconnu';

  @override
  String get settingsAbout => 'À propos';

  @override
  String get settingsAllowNotifications => 'Autoriser les notifications';

  @override
  String get settingsAppLock => 'Verrouillage de l’application';

  @override
  String get settingsAppLock15m => '15 minutes';

  @override
  String get settingsAppLock1m => '1 minute';

  @override
  String get settingsAppLock30m => '30 minutes';

  @override
  String get settingsAppLock5m => '5 minutes';

  @override
  String get settingsAppLockAfter => 'Verrouiller après';

  @override
  String get settingsAppLockHint =>
      'Verrouille l’ouverture de l’application par empreinte digitale, reconnaissance faciale ou verrouillage d’écran du téléphone et masque le contenu dans le sélecteur d’applications. Les appels entrants et les notifications s’affichent toujours.';

  @override
  String get settingsAppLockImmediately => 'Immédiatement';

  @override
  String get settingsAppLockUnavailable =>
      'Configurez d’abord l’empreinte digitale, la reconnaissance faciale ou un verrouillage d’écran dans les réglages du téléphone.';

  @override
  String get settingsAppLockedReason => 'Déverrouiller NeoPBX';

  @override
  String get settingsAppLockedTitle => 'NeoPBX est verrouillé';

  @override
  String get settingsAppUnlock => 'Déverrouiller';

  @override
  String get settingsAppearance => 'Apparence';

  @override
  String get settingsCallWaiting => 'Double appel';

  @override
  String get settingsCalls => 'Appels';

  @override
  String get settingsClose => 'Fermer les paramètres';

  @override
  String get settingsDefaultRoute => 'Sortie audio par défaut';

  @override
  String get settingsDeviceOffline => 'Hors ligne';

  @override
  String get settingsDeviceOnline => 'En ligne';

  @override
  String get settingsDevicesEmpty => 'Aucun appareil enregistré.';

  @override
  String get settingsDevicesHeading => 'Appareils enregistrés';

  @override
  String get settingsDevicesNoPermission => 'Seuls les administrateurs peuvent afficher les appareils de ce standard.';

  @override
  String get settingsDiagnostics => 'Enregistrer le diagnostic';

  @override
  String get settingsDiagnosticsFailed => 'Impossible d’enregistrer le fichier de diagnostic.';

  @override
  String get settingsDiagnosticsHint => 'Écrit un fichier sans jetons, numéros de téléphone ni noms.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Diagnostic enregistré dans $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Si un appel s\'est mal passé, enregistrez ceci juste après et envoyez le fichier à la personne qui gère votre standard téléphonique.';

  @override
  String get settingsForwarding => 'Renvoi d’appel';

  @override
  String get settingsForwardingTitle => 'Statut et renvoi';

  @override
  String get settingsGallery => 'Galerie de composants';

  @override
  String get settingsInputLevel => 'Niveau d’entrée';

  @override
  String get settingsLanguage => 'Langue';

  @override
  String get settingsLicences => 'Licences';

  @override
  String get settingsLicencesNotices => 'Mentions tierces';

  @override
  String get settingsLicencesPackages => 'Paquets';

  @override
  String get settingsMoveDown => 'Descendre';

  @override
  String get settingsMoveUp => 'Monter';

  @override
  String get settingsNoiseDefault => 'Réduction du bruit par défaut';

  @override
  String get settingsNotifications => 'Notifications';

  @override
  String get settingsNotifyCalls => 'Appels entrants';

  @override
  String get settingsNotifyFax => 'Fax';

  @override
  String get settingsNotifyHidePreview => 'Masquer l’expéditeur et le texte du message';

  @override
  String get settingsNotifyHidePreviewHint => 'Affiche uniquement NeoPBX et Nouveau message, sans réponse rapide.';

  @override
  String get settingsNotifyMeetings => 'Réunions';

  @override
  String get settingsNotifyMessages => 'Messages';

  @override
  String get settingsNotifyMissed => 'Appels manqués';

  @override
  String get settingsNotifyOngoing => 'Appels en cours';

  @override
  String get settingsNotifyPermissionOff => 'Les notifications sont désactivées dans les réglages du téléphone.';

  @override
  String get settingsNotifyVoicemail => 'Messagerie vocale';

  @override
  String get settingsOpenPhoneSettings => 'Ouvrir les réglages du téléphone';

  @override
  String get settingsPermissionDefault => 'Pas encore demandé';

  @override
  String get settingsPermissionDenied => 'Bloqué';

  @override
  String get settingsPermissionGranted => 'Autorisé';

  @override
  String get settingsPhoneCallList => 'Afficher les appels dans le journal du téléphone';

  @override
  String get settingsPhoneSystemActive => 'Le clavier appelle depuis ce standard';

  @override
  String get settingsPhoneSystemName => 'Nom sur ce téléphone';

  @override
  String get settingsPhoneSystemRename => 'Renommer';

  @override
  String get settingsPhoneSystemRenameTitle => 'Renommer le standard';

  @override
  String get settingsPlayTone => 'Écouter la sonnerie';

  @override
  String get settingsRemove => 'Retirer de ce téléphone';

  @override
  String get settingsRemoveEmergency => 'Un appel d\'urgence est en cours. Raccrochez d\'abord.';

  @override
  String get settingsRemoveText =>
      'L’application se déconnecte et oublie ce standard. Vous pourrez l’ajouter de nouveau plus tard.';

  @override
  String settingsRemoveTitle(String name) {
    return 'Retirer $name ?';
  }

  @override
  String get settingsRingTone => 'Sonnerie';

  @override
  String get settingsRingToneSystem => 'Par défaut du téléphone';

  @override
  String get settingsRouteBluetooth => 'Bluetooth ou casque';

  @override
  String get settingsRouteEarpiece => 'Téléphone';

  @override
  String get settingsRouteSpeaker => 'Haut-parleur';

  @override
  String get settingsRunSetup => 'Relancer la configuration';

  @override
  String get settingsSameAsPhone => 'Comme le téléphone';

  @override
  String get settingsSecurity => 'Sécurité';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name : serveur $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name : version indisponible';
  }

  @override
  String get settingsSessionsAndDevices => 'Sessions et appareils';

  @override
  String get settingsSessionsThisPhone => 'Ce téléphone';

  @override
  String get settingsSignInAgain => 'Se reconnecter';

  @override
  String get settingsSignOutAfterCall => 'Se déconnecte à la fin de l\'appel.';

  @override
  String get settingsSignOutNotDeleted =>
      'Déconnecté. La connexion enregistrée n\'a pas encore pu être supprimée de cet appareil. NeoPBX va réessayer.';

  @override
  String get settingsSignOutPhone => 'Se déconnecter de ce téléphone';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Vous ne recevrez plus d’appels de $name sur ce téléphone tant que vous ne vous reconnectez pas.';
  }

  @override
  String get settingsSmartPaste => 'Collage intelligent';

  @override
  String get settingsSmartPasteHint =>
      'Proposer d\'appeler ou de coller lorsque le presse-papiers contient un numéro de téléphone.';

  @override
  String get settingsStaySignedIn => 'Rester connecté';

  @override
  String get settingsStopTest => 'Arrêter';

  @override
  String get settingsTestMic => 'Tester le microphone';

  @override
  String get settingsTestSpeaker => 'Jouer un son de test';

  @override
  String get settingsTitle => 'Paramètres';

  @override
  String get settingsToneBright => 'Clair';

  @override
  String get settingsToneChord => 'Accord';

  @override
  String get settingsToneClassic => 'Classique';

  @override
  String get settingsToneSoft => 'Doux';

  @override
  String settingsVersion(String version) {
    return 'Version $version';
  }

  @override
  String get settingsVibration => 'Vibration';

  @override
  String get setupAudioText => 'Dites quelque chose. La barre bouge quand le microphone vous entend.';

  @override
  String get setupAudioTitle => 'Testez votre audio';

  @override
  String get setupMicAllow => 'Autoriser le microphone';

  @override
  String get setupMicAllowed => 'Microphone autorisé.';

  @override
  String get setupMicText =>
      'NeoPBX a besoin du microphone pour passer et recevoir des appels. L’audio n’est envoyé que pendant un appel.';

  @override
  String get setupNotificationsAllowed => 'Notifications autorisées.';

  @override
  String get setupNotificationsText =>
      'NeoPBX utilise les notifications pour vous prévenir des appels entrants, messages et messages vocaux.';

  @override
  String get setupPlayTestSound => 'Lire un son de test';

  @override
  String get setupSkip => 'Ignorer';

  @override
  String get setupStart => 'Commencer';

  @override
  String setupStep(String current, String total) {
    return 'Étape $current sur $total';
  }

  @override
  String get setupSystemText =>
      'Les appels du clavier passent par ce standard. Vous pourrez en ajouter un autre plus tard dans les Paramètres.';

  @override
  String get setupSystemTitle => 'Choisissez votre standard';

  @override
  String get signIn => 'Se connecter';

  @override
  String get signInAddressNotAllowed => 'Ce standard ne peut pas être joint depuis votre adresse.';

  @override
  String get signInCode => 'Code';

  @override
  String get signInCodeText =>
      'Ouvrez votre application d’authentification et saisissez les six chiffres qu’elle affiche pour ce standard.';

  @override
  String get signInCodeTitle => 'Saisissez le code';

  @override
  String get signInEnrolAccountNote =>
      'Vérifiez que vous faites confiance à ce standard avant de continuer. Ce téléphone sera connecté au compte ayant créé le code.';

  @override
  String get signInEnrolCameraDenied =>
      'Autorisez l’accès à l’appareil photo dans les réglages du téléphone pour scanner un code QR, ou importez un fichier de configuration.';

  @override
  String get signInEnrolCameraUnavailable =>
      'Aucun appareil photo n’est disponible sur cet appareil. Importez un fichier de configuration à la place.';

  @override
  String get signInEnrolConfirm => 'Se connecter à ce standard';

  @override
  String get signInEnrolExpired =>
      'Ce code de configuration a expiré ou a déjà été utilisé. Créez-en un nouveau dans la console web puis réessayez.';

  @override
  String get signInEnrolInvalid => 'Ce code ou ce fichier de configuration n’est pas valide.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Ce téléphone possède déjà $account sur ce standard. Continuer remplace cette connexion.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Standard : $host';
  }

  @override
  String get signInEnrolTitle => 'Confirmer la configuration';

  @override
  String get signInErrorUnknown => 'Une erreur s’est produite. Réessayez.';

  @override
  String get signInImportFile => 'Importer un fichier de configuration';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Compte : $name ($username)';
  }

  @override
  String get signInInviteInvalid =>
      'Ce code ne fonctionne pas. Demandez-en un nouveau à la personne qui vous l\'a donné.';

  @override
  String get signInInviteNeedsBrowser =>
      'Ce standard exige un second facteur que cette application ne peut pas configurer. Ouvrez le lien dans un navigateur pour choisir votre mot de passe, puis connectez-vous ici.';

  @override
  String get signInInviteNote =>
      'Continuez seulement si c\'est vous et si vous faites confiance à ce standard. Ensuite, vous choisissez comment vous connecter.';

  @override
  String get signInInviteTitle => 'Votre invitation';

  @override
  String get signInMustEnrol =>
      'Votre standard demande d’abord un second facteur. Configurez-le dans la console web, puis connectez-vous ici.';

  @override
  String get signInNoKeyring =>
      'Cet ordinateur n’a pas de trousseau pour garder votre connexion en sécurité. Configurez GNOME Keyring ou KWallet, puis réessayez.';

  @override
  String get signInNoMethods => 'Ce standard ne propose aucun moyen de connexion pour cette application.';

  @override
  String get signInOtherAddress => 'Utiliser une autre adresse';

  @override
  String get signInPasskey => 'Se connecter avec une clé d\'accès';

  @override
  String get signInPasskeyFailed => 'La connexion avec la clé d\'accès n\'a pas fonctionné.';

  @override
  String get signInPasskeyNone => 'Aucune clé d’accès pour ce standard n’a été trouvée sur ce téléphone.';

  @override
  String signInPresetServer(String host) {
    return 'Votre administrateur a défini ce serveur : $host';
  }

  @override
  String signInProvider(String name) {
    return 'Se connecter avec $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'La connexion via $name n’est pas allée au bout.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Ce standard ne peut pas encore connecter l’application via $name. Connectez-vous avec votre mot de passe ou demandez à votre administrateur.';
  }

  @override
  String get signInRecoverySaved => 'Je les ai enregistrés';

  @override
  String get signInRecoveryText =>
      'Chaque code vous connecte une fois si vous perdez ce téléphone. Gardez-les en lieu sûr. Vous ne les voyez que maintenant.';

  @override
  String get signInRecoveryTitle => 'Enregistrez vos codes de récupération';

  @override
  String get signInScanQr => 'Scanner le code QR';

  @override
  String get signInSessionAfterCall => 'Votre session est terminée. Reconnectez-vous après cet appel.';

  @override
  String get signInSessionEnded => 'Votre session a pris fin sur le serveur, vous devez donc vous reconnecter.';

  @override
  String get signInSessionMigrated => 'L’application a mis à jour sa connexion, vous devez donc vous reconnecter.';

  @override
  String get signInSessionNotSaved =>
      'La nouvelle connexion n\'a pas pu être enregistrée sur cet appareil. Déverrouillez l\'appareil ou son trousseau, vérifiez son stockage, puis reconnectez-vous.';

  @override
  String get signInSessionReused =>
      'Une ancienne copie de cette connexion a été utilisée, elle a donc été fermée par sécurité. Reconnectez-vous et vérifiez dans Sessions les appareils que vous ne connaissez pas.';

  @override
  String get signInSessionUnknown => 'Ce système téléphonique ne connaît plus cette connexion. Reconnectez-vous.';

  @override
  String get signInSetupNewPassword => 'Nouveau mot de passe';

  @override
  String get signInSetupPasskey => 'Utiliser une clé d\'accès sur ce téléphone';

  @override
  String get signInSetupPasswordMismatch => 'Les deux mots de passe sont différents.';

  @override
  String get signInSetupRepeatPassword => 'Répétez le mot de passe';

  @override
  String get signInSetupSavePassword => 'Enregistrer le mot de passe';

  @override
  String get signInSetupText =>
      'Désormais, vous vous connectez avec ceci. Personne d\'autre ne le connaît, pas même votre administrateur.';

  @override
  String get signInSetupTitle => 'Choisissez comment vous connecter';

  @override
  String signInTitle(String name) {
    return 'Se connecter à $name';
  }

  @override
  String get signInUseAppCode => 'Utiliser le code de l’application';

  @override
  String get signInUseRecovery => 'Utiliser un code de récupération';

  @override
  String get signOut => 'Se déconnecter';

  @override
  String get speaker => 'Haut-parleur';

  @override
  String get speechMakeTranscript => 'Transcrire';

  @override
  String get speechMakeTranscriptAgain => 'Transcrire à nouveau';

  @override
  String get speechSummaryPending => 'Le résumé est en cours de rédaction.';

  @override
  String get speechSummaryTitle => 'Résumé';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Pas de transcription : $reason';
  }

  @override
  String get speechTranscriptPending => 'La transcription est en cours.';

  @override
  String get speechTranscriptSilent => 'Personne n\'y a parlé.';

  @override
  String get speechTranscriptTitle => 'Transcription';

  @override
  String get statusActive => 'Actif';

  @override
  String get statusAvailable => 'Disponible';

  @override
  String get statusAvailableDetail => 'Les appels sonnent sur tous vos appareils';

  @override
  String get statusAway => 'Absent';

  @override
  String get statusAwayDetail => 'Les appels sonnent toujours, l’équipe voit que vous êtes absent';

  @override
  String statusChange(String status) {
    return 'Votre statut : $status. Changer de statut';
  }

  @override
  String get statusClear => 'Effacer le statut';

  @override
  String get statusCustomTime => 'Choisir une heure';

  @override
  String get statusDnd => 'Ne pas déranger';

  @override
  String get statusDndDetail => 'Les appels vont sur la messagerie vocale';

  @override
  String get statusDuration1h => '1 heure';

  @override
  String get statusDuration2h => '2 heures';

  @override
  String get statusDuration30m => '30 minutes';

  @override
  String get statusDuration4h => '4 heures';

  @override
  String get statusDuration8h => '8 heures';

  @override
  String get statusNoRingDetail => 'Les appels ne sonnent pas sur vos appareils';

  @override
  String get statusRevertTo => 'Puis revenir à';

  @override
  String get statusSave => 'Enregistrer';

  @override
  String get statusTitle => 'Votre statut';

  @override
  String statusUntilShort(String time) {
    return 'jusqu’à $time';
  }

  @override
  String get stayChannel => 'Connexion';

  @override
  String get stayConnecting => 'Connexion en cours';

  @override
  String stayMissed(String time) {
    return 'NeoPBX était arrêté. Les appels n’ont pas sonné depuis $time.';
  }

  @override
  String get stayOffline => 'Les appels ne sonnent pas pour le moment';

  @override
  String get stayOpenAgain => 'Ouvre NeoPBX pour te reconnecter.';

  @override
  String get stayReady => 'Prêt pour les appels';

  @override
  String get staySetting => 'Rester connecté pour les appels';

  @override
  String get staySettingText =>
      'Cette app n\'a pas de service push. Elle reste donc connectée pour sonner même fermée. Cela consomme de la batterie.';

  @override
  String staySystemsAway(String names) {
    return 'Non connecté à $names';
  }

  @override
  String get stepUpCode => 'Code de votre application';

  @override
  String get stepUpCodeHint => 'Ou l\'un de vos codes de récupération.';

  @override
  String get stepUpCodeRequired => 'Saisissez le code.';

  @override
  String get stepUpConfirm => 'Confirmer';

  @override
  String get stepUpFailed => 'Le mot de passe ou le code est erroné.';

  @override
  String get stepUpMessage => 'Ce changement demande à nouveau votre mot de passe.';

  @override
  String get stepUpPasskey => 'Utiliser une clé d\'accès';

  @override
  String get stepUpPasskeyFailed =>
      'Cela n\'a pas fonctionné. Une clé de sécurité sans code PIN demande aussi votre mot de passe.';

  @override
  String get stepUpPassword => 'Votre mot de passe';

  @override
  String get stepUpPasswordRequired => 'Saisissez votre mot de passe.';

  @override
  String stepUpProvider(String name) {
    return 'Confirmez chez $name que c\'est bien vous. Cela s\'ouvre dans votre navigateur, puis vous revenez dans l\'application.';
  }

  @override
  String get stepUpProviderContinue => 'Continuer';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Aucun navigateur de cet appareil n\'a pu ouvrir $name. Installez ou activez un navigateur, puis réessayez.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name a confirmé que c\'est bien vous, mais sans indiquer quand vous vous êtes connecté, donc NeoPBX ne peut pas l\'accepter. Un administrateur doit faire envoyer l\'heure de connexion par $name.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name ne vous a pas demandé de vous reconnecter et n\'a donc pas pu confirmer que c\'est bien vous. Déconnectez-vous de $name, reconnectez-vous et réessayez.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Vous vous êtes connecté chez $name en tant que quelqu\'un d\'autre. Connectez-vous avec votre compte et réessayez.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name n\'a pas confirmé que c\'est bien vous. La connexion a été annulée ou refusée.';
  }

  @override
  String get stepUpProviderSignedOut =>
      'Vous avez été déconnecté entre-temps. Reconnectez-vous et refaites la modification.';

  @override
  String get stepUpProviderTooLate => 'La confirmation a pris trop de temps. Réessayez.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name est injoignable pour le moment. Réessayez dans un instant.';
  }

  @override
  String get stepUpTitle => 'Confirmez que c\'est vous';

  @override
  String get stop => 'Arrêter';

  @override
  String get systemsAdd => 'Ajouter un standard téléphonique';

  @override
  String systemsDetail(String name, String number) {
    return '$name, poste $number';
  }

  @override
  String get systemsHeading => 'Standards téléphoniques';

  @override
  String get systemsSignedOut => 'Déconnecté';

  @override
  String get systemsTitle => 'Standard téléphonique';

  @override
  String get tabsChat => 'Chat';

  @override
  String get tabsContacts => 'Contacts';

  @override
  String get tabsFax => 'Fax';

  @override
  String get tabsRecent => 'Récents';

  @override
  String tabsRecentCount(String count) {
    return 'Récents ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Récents, $count manqués';
  }

  @override
  String get tabsTeam => 'Équipe';

  @override
  String get tabsVoicemail => 'Messagerie vocale';

  @override
  String get teamAllDepartments => 'Tous les services';

  @override
  String get teamChatAction => 'Chat';

  @override
  String get teamDepartment => 'Service';

  @override
  String get teamEmptyText => 'Vos collègues et leur statut apparaissent ici.';

  @override
  String get teamEmptyTitle => 'Aucun collègue à afficher';

  @override
  String get teamEveryone => 'Tout le monde';

  @override
  String teamExtensionLine(String number) {
    return 'Poste $number';
  }

  @override
  String get teamFavourite => 'Favori';

  @override
  String get teamFavouriteFailed => 'Impossible d\'enregistrer le favori. Réessayez.';

  @override
  String get teamFavourites => 'Favoris';

  @override
  String get teamFavouritesOnly => 'Afficher uniquement les favoris';

  @override
  String get teamLoadFailed => 'Les collègues n\'ont pas pu être chargés.';

  @override
  String get teamNobodyMatches => 'Personne dans l\'équipe ne correspond.';

  @override
  String get teamNumbers => 'Numéros';

  @override
  String get teamPresenceOffline => 'Hors ligne';

  @override
  String get teamPresenceOnCall => 'En ligne';

  @override
  String get teamPresenceOnHold => 'En attente';

  @override
  String get teamPresenceRinging => 'Sonne';

  @override
  String get teamQueueBreak => 'En pause';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, personne en attente';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count en attente';
  }

  @override
  String get teamSearch => 'Rechercher dans l\'équipe';

  @override
  String get teamStatusCustom1 => 'Déjeuner';

  @override
  String get teamStatusCustom2 => 'Déplacement';

  @override
  String get teamStatusNote => 'Statut';

  @override
  String get themeDark => 'Sombre';

  @override
  String get themeLight => 'Clair';

  @override
  String get today => 'Aujourd\'hui';

  @override
  String get undo => 'Annuler';

  @override
  String get updateAllow => 'Android demande une fois si NeoPBX peut installer ses propres mises à jour.';

  @override
  String get updateAllowButton => 'Autoriser';

  @override
  String get updateBlocked => 'Ce téléphone n\'autorise pas la mise à jour. Demande à ton administrateur.';

  @override
  String get updateBusy => 'Pas pendant un appel ni pendant l\'envoi d\'un fax. Réessaie ensuite.';

  @override
  String get updateByAdmin => 'Ton administrateur met cette app à jour.';

  @override
  String updateDeveloper(String version) {
    return 'Android n\'a pas accepté la version $version : Google ne connaît pas encore son développeur. Les options pour les développeurs du téléphone peuvent autoriser ces apps.';
  }

  @override
  String get updateInstall => 'Mettre à jour';

  @override
  String get updateInstallText =>
      'NeoPBX se ferme un instant. Les appels sonnent de nouveau juste après, même avant que tu l\'ouvres.';

  @override
  String get updateLook => 'Rechercher des mises à jour';

  @override
  String get updateLooking => 'Recherche de mises à jour…';

  @override
  String get updateNetwork =>
      'Android n\'a pas pu vérifier la mise à jour. Connecte le téléphone à Internet et réessaie.';

  @override
  String get updateNoPackage => 'La nouvelle version n\'a pas de paquet pour cet appareil.';

  @override
  String get updateNoSpace => 'Il n\'y a pas assez de place sur ce téléphone pour la mise à jour.';

  @override
  String get updateOtherApp => 'L\'app qui a installé NeoPBX la met aussi à jour.';

  @override
  String get updateOwnBuild => 'Cette copie ne vient pas de NeoPBX, elle n\'en reçoit donc pas les mises à jour.';

  @override
  String updateReady(String version) {
    return 'La version $version est prête.';
  }

  @override
  String get updateTitle => 'Mises à jour';

  @override
  String get updateUpToDate => 'NeoPBX est à jour.';

  @override
  String updateWaitsWifi(String version) {
    return 'La version $version est sortie. Elle se télécharge dès que le téléphone est en Wi-Fi.';
  }

  @override
  String get updateWifiOnly => 'Télécharger en Wi-Fi seulement';

  @override
  String get username => 'Nom d\'utilisateur';

  @override
  String get voicemailAccessDenied => 'Vous ne pouvez pas consulter ou modifier cette messagerie.';

  @override
  String get voicemailActionFailed => 'Cela n\'a pas fonctionné. Réessaie.';

  @override
  String get voicemailActiveGreeting => 'Annonce active';

  @override
  String get voicemailAudioFailed => 'Impossible de lire l’enregistrement. Réessayez.';

  @override
  String get voicemailAudioOutput => 'Sortie audio';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Sortie audio : $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Désactivée : les appelants ne peuvent pas laisser de message';

  @override
  String get voicemailBoxPicker => 'Messagerie';

  @override
  String get voicemailCallBack => 'Rappeler';

  @override
  String get voicemailChatUnavailable => 'Impossible d’ouvrir la discussion avec ce collègue.';

  @override
  String get voicemailColCaller => 'Appelant';

  @override
  String get voicemailColLength => 'Durée';

  @override
  String get voicemailColReceived => 'Reçu';

  @override
  String get voicemailDelete => 'Supprimer le message';

  @override
  String get voicemailDeletedDone => 'Le message a été supprimé.';

  @override
  String get voicemailDeliveryAttach => 'Un e-mail avec l\'enregistrement';

  @override
  String get voicemailDeliveryAttachDelete => 'Un e-mail avec l\'enregistrement, puis suppression';

  @override
  String get voicemailDeliveryNone => 'Pas d\'e-mail';

  @override
  String get voicemailDeliveryNotify => 'Un e-mail avec un lien';

  @override
  String get voicemailEarpiece => 'Écouteur';

  @override
  String get voicemailEmptyFiltered => 'Aucun message ne correspond au filtre.';

  @override
  String get voicemailEmptyText =>
      'Les messages pour vous et les boîtes vocales que vous pouvez écouter apparaissent ici.';

  @override
  String get voicemailEmptyTitle => 'Aucun message';

  @override
  String get voicemailFilterAll => 'Tous';

  @override
  String get voicemailFilterHeard => 'Écoutés';

  @override
  String get voicemailFilterNew => 'Nouveaux';

  @override
  String get voicemailForward => 'Transférer';

  @override
  String get voicemailForwardHint => 'La messagerie reçoit une copie ; celle-ci garde le message.';

  @override
  String get voicemailForwardPick => 'Choisis une messagerie';

  @override
  String get voicemailForwardTitle => 'Transférer le message';

  @override
  String voicemailForwardedDone(String box) {
    return 'Une copie a été envoyée à $box.';
  }

  @override
  String get voicemailGreetingBusy => 'En communication';

  @override
  String get voicemailGreetingBusyHint => 'Diffusée pendant que tu es déjà en ligne.';

  @override
  String get voicemailGreetingByPhone => 'Enregistrée par téléphone';

  @override
  String get voicemailGreetingDefault => 'Annonce par défaut';

  @override
  String get voicemailGreetingDelete => 'Supprimer l\'annonce';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Supprimer l\'annonce $greeting ? L\'annonce par défaut sera de nouveau diffusée.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Supprimer cette annonce ?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'L\'annonce $greeting a été supprimée.';
  }

  @override
  String get voicemailGreetingName => 'Ton nom';

  @override
  String get voicemailGreetingNameHint => 'Dit dans l\'annonce par défaut à la place du numéro.';

  @override
  String get voicemailGreetingRecordedState => 'Enregistrée au micro';

  @override
  String get voicemailGreetingTemporary => 'Temporaire';

  @override
  String get voicemailGreetingTemporaryHint =>
      'Diffusée à la place des autres tant qu\'elle est activée, par exemple pendant les vacances.';

  @override
  String get voicemailGreetingUnavailable => 'Indisponible';

  @override
  String get voicemailGreetingUnavailableHint =>
      'Diffusée quand personne ne répond ou qu\'aucun téléphone n\'est en ligne.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'L\'annonce $greeting a été enregistrée.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Téléversée';

  @override
  String get voicemailGreetingsFailed => 'Les annonces n\'ont pas pu être chargées.';

  @override
  String get voicemailGroupAdmin => 'Messagerie';

  @override
  String get voicemailGroupMenu => 'Menu d\'accès';

  @override
  String get voicemailGroupMenuDesc =>
      'Compose *97 sur un téléphone, ou appelle de l\'extérieur et saisis la messagerie et son code PIN.';

  @override
  String get voicemailGroupTemporary => 'Annonce temporaire';

  @override
  String get voicemailHeadphones => 'Casque';

  @override
  String get voicemailLanguageDe => 'Allemand';

  @override
  String get voicemailLanguageDefault => 'Comme le service';

  @override
  String get voicemailLanguageEn => 'Anglais';

  @override
  String get voicemailListFailed => 'Les messages n\'ont pas pu être chargés.';

  @override
  String get voicemailListen => 'Écouter';

  @override
  String get voicemailLoadFailed => 'Tes messageries n\'ont pas pu être chargées.';

  @override
  String get voicemailLoadMore => 'Afficher plus';

  @override
  String get voicemailLockedUntil => 'Bloquée après des codes PIN erronés jusqu\'à';

  @override
  String get voicemailMailAddressInvalid => 'Saisissez une adresse e-mail valide ou laissez le champ vide.';

  @override
  String get voicemailMarkHeard => 'Marquer comme écouté';

  @override
  String get voicemailMarkNew => 'Marquer comme nouveau';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX a besoin du microphone pour enregistrer une annonce. Activez le microphone pour NeoPBX dans les réglages du téléphone, puis réessayez.';

  @override
  String voicemailNewCount(String count) {
    return '$count nouveaux';
  }

  @override
  String get voicemailNoBox => 'Ton compte n\'a pas de poste, il n\'a donc pas de messagerie.';

  @override
  String get voicemailNoForwardTargets => 'Aucune autre messagerie n’est disponible pour transférer.';

  @override
  String get voicemailPause => 'Pause';

  @override
  String get voicemailPinAgain => 'Le même code PIN encore une fois';

  @override
  String get voicemailPinChange => 'Changer le code PIN…';

  @override
  String get voicemailPinChoose => 'Choisir un code PIN…';

  @override
  String get voicemailPinInvalid => 'Saisissez entre 4 et 12 chiffres.';

  @override
  String get voicemailPinMismatch => 'Les deux codes PIN ne sont pas identiques.';

  @override
  String get voicemailPinNew => 'Nouveau code PIN';

  @override
  String get voicemailPinRules =>
      'Uniquement des chiffres, au moins quatre. Les chiffres répétés, les suites comme 1234 et le numéro du poste sont refusés.';

  @override
  String get voicemailPinSave => 'Enregistrer le code PIN';

  @override
  String get voicemailPinSaved => 'Le code PIN a été enregistré.';

  @override
  String get voicemailPinSetHelp => 'La messagerie a un code PIN.';

  @override
  String get voicemailPinUnsetHelp => 'Sans code PIN, la messagerie ne s\'ouvre que depuis ses propres téléphones.';

  @override
  String get voicemailPlay => 'Lire';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Vitesse de lecture : $speed';
  }

  @override
  String get voicemailRecordAgain => 'Enregistrer à nouveau';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'Enregistrer $greeting';
  }

  @override
  String get voicemailRecording => 'Enregistrement';

  @override
  String get voicemailScrubPosition => 'Position dans le message';

  @override
  String get voicemailSelectMessage => 'Sélectionnez un message pour l’écouter et lire sa transcription.';

  @override
  String get voicemailSetDelivery => 'E-mail pour les nouveaux messages';

  @override
  String get voicemailSetDeliveryHelp => 'Envoyé à l\'adresse ci-dessous, sinon à l\'adresse du compte.';

  @override
  String get voicemailSetEnabled => 'Les appelants peuvent laisser des messages';

  @override
  String get voicemailSetEnabledHelp =>
      'Désactivé : personne n\'atteint la messagerie et le voyant de message reste éteint.';

  @override
  String get voicemailSetLanguage => 'Langue des annonces';

  @override
  String get voicemailSetLanguageHelp => 'Ce qu\'entendent les appelants et le menu d\'accès.';

  @override
  String get voicemailSetLocked => 'Blocage';

  @override
  String get voicemailSetMailAddress => 'Adresse e-mail';

  @override
  String get voicemailSetMailAddressHelp => 'Vide : l\'adresse de ton compte.';

  @override
  String get voicemailSetPin => 'Code PIN';

  @override
  String get voicemailSetPlayCallerId => 'Dire qui a appelé avant un message';

  @override
  String get voicemailSetPlayReceivedAt => 'Dire quand un message est arrivé';

  @override
  String get voicemailSetSkipPin => 'Pas de code PIN depuis mes propres téléphones';

  @override
  String get voicemailSetSkipPinHelp => '*97 sur l\'un de tes appareils ouvre la messagerie tout de suite.';

  @override
  String get voicemailSetTakeUnanswered => 'Prendre les appels sans réponse';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Quand aucune règle de renvoi ne prend un appel sans réponse, occupé ou sans téléphone, il arrive ici.';

  @override
  String get voicemailSetTemporary => 'Diffuser l\'annonce temporaire';

  @override
  String get voicemailSetTemporaryHelp => 'Les appelants l\'entendent à la place des autres annonces.';

  @override
  String get voicemailSetTemporaryMissing => 'Enregistre ou téléverse d\'abord une annonce temporaire.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'Les paramètres de la messagerie ont été modifiés entre-temps. L\'état actuel est maintenant affiché ; refais ta modification.';

  @override
  String get voicemailSettingsSaved => 'Paramètres de la messagerie enregistrés.';

  @override
  String get voicemailStateHeard => 'Écouté';

  @override
  String get voicemailStateNew => 'Nouveau';

  @override
  String get voicemailTabGreetings => 'Annonces';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Messagerie vocale, $count nouveaux';
  }

  @override
  String get voicemailTabSettings => 'Paramètres';

  @override
  String get voicemailUnknownCaller => 'Appelant inconnu';

  @override
  String get voicemailUnlock => 'Lever le blocage';

  @override
  String get voicemailUnlocked => 'Le blocage a été levé.';

  @override
  String get yesterday => 'Hier';
}
