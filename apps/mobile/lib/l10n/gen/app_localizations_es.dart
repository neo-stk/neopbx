// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Spanish Castilian (`es`).
class AppLocalizationsEs extends AppLocalizations {
  AppLocalizationsEs([String locale = 'es']) : super(locale);

  @override
  String get addAddress => 'Dirección';

  @override
  String get addChecking => 'Comprobando la dirección';

  @override
  String get addErrorAppTooOld =>
      'Esta app es demasiado antigua para la centralita. Actualiza la app e inténtalo de nuevo.';

  @override
  String get addErrorCertificate => 'El certificado de esta dirección no es válido, así que la app no se conecta.';

  @override
  String get addErrorEmpty => 'Escribe primero la dirección.';

  @override
  String get addErrorHttp => 'La app solo se conecta por https.';

  @override
  String get addErrorInvalid => 'Esto no es una dirección. Escríbela como pbx.example.com.';

  @override
  String get addErrorNetwork => 'No se puede acceder a la dirección. Revísala y revisa la conexión.';

  @override
  String get addErrorNotNeopbx => 'Ningún NeoPBX responde en esta dirección.';

  @override
  String get addErrorServerTooOld =>
      'Esta centralita es demasiado antigua para la app. Pide a tu administrador que la actualice.';

  @override
  String get addText => 'Escribe la dirección de tu centralita. Tu administrador puede decírtela.';

  @override
  String get answer => 'Contestar';

  @override
  String get askFirst => 'Preguntar antes';

  @override
  String get audio => 'Audio';

  @override
  String get backToCall => 'Volver a la llamada';

  @override
  String get barSettings => 'Ajustes';

  @override
  String barSystem(String name) {
    return 'Centralita: $name. Cambiar';
  }

  @override
  String get call => 'Llamar';

  @override
  String get callActionNotSent => 'No se ha podido hacer. No se puede contactar con el servidor.';

  @override
  String callAddBusy(String name) {
    return '$name está ocupado';
  }

  @override
  String callAddDeclined(String name) {
    return '$name ha rechazado';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name no ha contestado';
  }

  @override
  String get callAddNow => 'Añadir a la llamada';

  @override
  String get callAddPerson => 'Añadir persona';

  @override
  String callAddRinging(String name) {
    return 'Sonando en $name…';
  }

  @override
  String get callAddTitle => 'Añadir una persona a la llamada';

  @override
  String callAddUnavailable(String name) {
    return 'No se ha podido localizar a $name';
  }

  @override
  String callAnd(String first, String second) {
    return '$first y $second';
  }

  @override
  String get callControls => 'Controles de la llamada';

  @override
  String callDoorCamera(String name) {
    return 'Cámara de $name';
  }

  @override
  String get callDoorNotOpened => 'No se pudo abrir la puerta. Inténtalo de nuevo.';

  @override
  String get callDoorOpen => 'Abrir la puerta';

  @override
  String get callDoorOpened => 'Puerta abierta';

  @override
  String callElsewhereOnDevice(String device) {
    return 'En una llamada en tu $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'No se pudo tomar la llamada. Sigue en $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Tomarla aquí';

  @override
  String get callElsewhereTaking => 'Tomando la llamada…';

  @override
  String get callEmergencyMayNotBeOut =>
      'Puede que la llamada de emergencia no haya salido. Usa otro teléfono si puedes. Se sigue intentando.';

  @override
  String get callEmergencyNotPlaced => 'La llamada de emergencia no ha salido. Usa otro teléfono.';

  @override
  String get callEmergencyOpen => 'Abrir marcador del teléfono';

  @override
  String get callEmergencyText =>
      'Los números de emergencia se llaman desde el marcador del teléfono, nunca desde NeoPBX.';

  @override
  String get callEmergencyThroughPbx =>
      'Este dispositivo no tiene marcador de teléfono, así que la llamada de emergencia pasa por NeoPBX.';

  @override
  String get callEmergencyTitle => 'Llamada de emergencia';

  @override
  String get callEmergencyUsePhone => 'La llamada de emergencia aún no ha salido. Usa otro teléfono si puedes.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Esperando la conexión, quedan $seconds s';
  }

  @override
  String get callEndAnsweredElsewhere => 'Contestada en otro dispositivo.';

  @override
  String get callEndBusy => 'La línea estaba ocupada.';

  @override
  String get callEndDeclined => 'La llamada fue rechazada.';

  @override
  String get callEndFailed => 'La llamada falló.';

  @override
  String get callEndLocal => 'Has finalizado la llamada.';

  @override
  String get callEndMicrophone => 'La llamada necesita un micrófono.';

  @override
  String get callEndMoved => 'Pasada a otro dispositivo';

  @override
  String get callEndNetwork => 'Se perdió la conexión.';

  @override
  String get callEndNoAnswer => 'Nadie contestó.';

  @override
  String get callEndNotFound => 'Este número no existe.';

  @override
  String get callEndRemote => 'La otra parte colgó.';

  @override
  String get callEndTransferred => 'La llamada se transfirió.';

  @override
  String get callEndUnavailable => 'No se pudo contactar con nadie.';

  @override
  String get callErrorDeviceLimit =>
      'Ya usas tantos dispositivos como se permite. Quita uno en Tus dispositivos, en los ajustes.';

  @override
  String get callErrorNetwork => 'No se puede contactar con el servidor.';

  @override
  String get callErrorNoExtension => 'Tu cuenta aún no tiene extensión. Pide una a un administrador.';

  @override
  String get callErrorRegistrationRefused => 'La centralita rechazó el inicio de sesión.';

  @override
  String get callErrorSignedOut => 'Se cerró tu sesión. Vuelve a iniciarla para recibir llamadas.';

  @override
  String callFaxIn(String box) {
    return 'Fax entrante, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Fax saliente, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Página $page';
  }

  @override
  String get callFaxTaken => 'El fax va a tu buzón de fax.';

  @override
  String get callFindColleague => 'Buscar un compañero';

  @override
  String get callHandOver => 'Pasar';

  @override
  String callHandOverTo(String name, String target) {
    return 'Pasar $name a $target';
  }

  @override
  String get callHangUp => 'Colgar';

  @override
  String get callHangupDropped =>
      'Colgado aquí, pero el cuelgue no ha llegado al servidor: la otra parte puede seguir conectada.';

  @override
  String get callHangupNotSent =>
      'Colgado aquí, pero la otra parte puede seguir conectada. El cuelgue se envía en cuanto vuelva el servidor.';

  @override
  String get callHangupSent => 'El cuelgue ha llegado al servidor.';

  @override
  String get callHereNow => 'Esta llamada está aquí ahora';

  @override
  String get callHoldAnswer => 'Poner en espera y responder';

  @override
  String callIncomingFrom(String name) {
    return 'Llamada entrante de $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Entrante en $line';
  }

  @override
  String get callJoin => 'Unir';

  @override
  String get callKeyOffOnHold => 'Funciona cuando reanudes la llamada';

  @override
  String get callKeyOffReconnecting => 'Vuelve a funcionar cuando se recupere la llamada';

  @override
  String get callKeyOffTwoCalls => 'Funciona con una llamada: une o termina la otra primero';

  @override
  String get callKeyOffUntilAnswered => 'Funciona cuando se responde la llamada';

  @override
  String get callKeyUnconfirmed => 'Es posible que no se haya recibido lo que marcaste en el teclado.';

  @override
  String callMicChanged(String name) {
    return 'Micrófono cambiado a $name';
  }

  @override
  String get callMicChangedUnnamed => 'Micrófono cambiado al predeterminado del ordenador';

  @override
  String get callMicMissing => 'Tu micrófono está apagado: la otra parte no te oye.';

  @override
  String get callMicOpen => 'Abrir los ajustes del teléfono';

  @override
  String get callMicText =>
      'NeoPBX necesita el micrófono para hacer y recibir llamadas. Activa Micrófono para NeoPBX en los ajustes del teléfono y vuelve.';

  @override
  String get callMicTitle => 'Permitir el micrófono';

  @override
  String get callMicTurnOn => 'Activar micrófono';

  @override
  String get callMove => 'Mover esta llamada';

  @override
  String get callMoveBack => 'Volver a este teléfono';

  @override
  String get callMoveCall => 'Mover llamada';

  @override
  String callMoveDone(String device) {
    return 'La llamada pasó a $device.';
  }

  @override
  String get callMoveFailed => 'La llamada no pudo cambiar de dispositivo. Sigue aquí.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device está ocupado. La llamada sigue aquí.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device la rechazó. La llamada sigue aquí.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device no contestó. La llamada sigue aquí.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Nadie pulsó 1 en $device. La llamada sigue aquí.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return 'No se puede localizar $device. La llamada sigue aquí.';
  }

  @override
  String get callMoveMobile => 'Mi móvil';

  @override
  String get callMoveNone => 'Ninguno de tus otros dispositivos está conectado.';

  @override
  String callMoveRinging(String device) {
    return 'Sonando en $device…';
  }

  @override
  String get callNoise => 'Supresión de ruido';

  @override
  String callNowOn(String device) {
    return 'Ahora en $device';
  }

  @override
  String callOnHold(String time) {
    return 'En espera $time';
  }

  @override
  String get callPermAllow => 'Permitir';

  @override
  String get callPermBluetoothReason =>
      'NeoPBX necesita acceso a Bluetooth para enviar las llamadas a tus auriculares.';

  @override
  String get callPermMicReason => 'NeoPBX necesita el micrófono para que la otra persona pueda oírte.';

  @override
  String get callPermNotificationsReason =>
      'NeoPBX necesita notificaciones para mostrar las llamadas entrantes con la pantalla bloqueada.';

  @override
  String get callQualityFair => 'Conexión regular';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Mala conexión';

  @override
  String get callQualityReasonJitter => 'retardo irregular (jitter)';

  @override
  String get callQualityReasonLatency => 'mucho retardo';

  @override
  String get callQualityReasonNoAudio => 'no llega audio';

  @override
  String get callQualityReasonPacketLoss => 'mucha pérdida de paquetes';

  @override
  String callReconnecting(String seconds) {
    return 'Reconectando, $seconds s';
  }

  @override
  String get callReply => 'Responder con un mensaje';

  @override
  String get callReplyBusy => 'Estoy en otra llamada. Deja un mensaje, por favor.';

  @override
  String get callReplyChat => '¿Me puedes enviar un mensaje de chat?';

  @override
  String get callReplyLater => 'Te llamo en unos minutos.';

  @override
  String get callReplyOwn => 'O escribe tu propio mensaje';

  @override
  String get callReplySend => 'Enviar y rechazar';

  @override
  String callReplyTitle(String name) {
    return 'Responder a $name';
  }

  @override
  String get callResume => 'Reanudar';

  @override
  String get callRouteCar => 'Audio del coche';

  @override
  String get callRouteWired => 'Auriculares con cable';

  @override
  String get callSecondCall => 'Segunda llamada';

  @override
  String get callSendNow => 'Transferir ahora';

  @override
  String get callSendVoicemail => 'Enviar al buzón de voz';

  @override
  String get callStateConnecting => 'Conectando';

  @override
  String get callStateDialing => 'Llamando';

  @override
  String get callStateRemoteHeld => 'En espera por la otra parte';

  @override
  String get callStateRingingOut => 'Sonando';

  @override
  String get callSwap => 'Alternar';

  @override
  String get callSystemInCall => 'En una llamada';

  @override
  String get callSystemIncoming => 'Llamada entrante';

  @override
  String get callSystemIncomingVideo => 'Videollamada entrante';

  @override
  String get callSystemMuted => 'Silenciado';

  @override
  String get callSystemOnHold => 'En espera';

  @override
  String get callSystemOnHoldMuted => 'En espera, silenciado';

  @override
  String get callTakeFax => 'Recibir como fax';

  @override
  String get callTonesSent => 'Tonos enviados';

  @override
  String get callTransfer => 'Transferir';

  @override
  String callTransferDone(String name, String target) {
    return '$name está ahora con $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'Transfiriendo a $name a $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Transferir a $name';
  }

  @override
  String get callVideo => 'Vídeo';

  @override
  String get callWeak => 'Conexión débil';

  @override
  String get callWeakDelay => 'Conexión débil: tu voz llega tarde';

  @override
  String get callWeakNote => 'Conexión débil: tu red está perdiendo audio';

  @override
  String callWith(String name) {
    return 'Llamada con $name';
  }

  @override
  String get cancel => 'Cancelar';

  @override
  String get carAddPerson => 'Añadir a alguien';

  @override
  String get carAddTo => 'Añadir a la llamada';

  @override
  String get carAnswer => 'Responder';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Libre';

  @override
  String get carAway => 'Ausente';

  @override
  String get carCall => 'Llamar';

  @override
  String get carCallBack => 'Devolver la llamada';

  @override
  String carCalledLine(String line) {
    return 'Llamó a $line';
  }

  @override
  String get carCalling => 'Llamando';

  @override
  String get carContacts => 'Contactos';

  @override
  String get carDecline => 'Rechazar';

  @override
  String get carDelete => 'Eliminar';

  @override
  String get carDiscordChannels => 'Canales de Discord';

  @override
  String get carDoNotDisturb => 'No molestar';

  @override
  String get carEmptyRoom => 'Nadie en la sala';

  @override
  String get carFavourites => 'Favoritos';

  @override
  String get carHangUp => 'Colgar';

  @override
  String carHeldCall(String name) {
    return '$name, en espera';
  }

  @override
  String get carHold => 'Poner en espera';

  @override
  String get carInUse => 'En uso';

  @override
  String get carIncoming => 'Entrantes';

  @override
  String get carIncomingCall => 'Llamada entrante';

  @override
  String get carLockedText => 'Desbloquea NeoPBX cuando estés aparcado.';

  @override
  String get carLockedTitle => 'NeoPBX está bloqueado';

  @override
  String get carLoggedIn => 'Conectado';

  @override
  String get carLoggedOut => 'Desconectado';

  @override
  String get carMarkHeard => 'Marcar como escuchado';

  @override
  String get carMarkNew => 'Marcar como nuevo';

  @override
  String get carMeetingLocked => 'Bloqueada';

  @override
  String get carMeetings => 'Reuniones y salas';

  @override
  String get carMicrophoneText => 'NeoPBX no puede usar el micrófono. Permítelo en los ajustes cuando estés aparcado.';

  @override
  String get carMissed => 'Perdidas';

  @override
  String get carMore => 'Más';

  @override
  String get carMute => 'Silenciar';

  @override
  String get carMuted => 'Silenciado';

  @override
  String get carNeedsPin => 'Necesita un PIN';

  @override
  String get carNewMessage => 'Nuevo';

  @override
  String get carNoCalls => 'Aún no hay llamadas';

  @override
  String get carNoColleagues => 'No hay compañeros';

  @override
  String get carNoContacts => 'No hay contactos';

  @override
  String get carNoFavourites => 'Aún no hay favoritos';

  @override
  String get carNoMeetings => 'No hay reuniones hoy';

  @override
  String get carNoNumber => 'Sin número';

  @override
  String get carNoPhoneOnline => 'Ningún teléfono en línea';

  @override
  String get carNoQueues => 'No estás en ninguna cola';

  @override
  String get carNoVoicemail => 'No hay mensajes de voz';

  @override
  String get carNotByPhone => 'No por teléfono';

  @override
  String get carOffline => 'Desconectado';

  @override
  String get carOfflineText => 'Sin red. NeoPBX se vuelve a conectar solo.';

  @override
  String get carOnCall => 'En una llamada';

  @override
  String get carOnHold => 'En espera';

  @override
  String get carOtherCalls => 'Otras llamadas';

  @override
  String get carOutgoing => 'Salientes';

  @override
  String carPeopleInRoom(String count) {
    return '$count en la sala';
  }

  @override
  String get carPhoneSystem => 'Centralita';

  @override
  String get carPlay => 'Reproducir';

  @override
  String get carQueues => 'Colas';

  @override
  String get carRecent => 'Recientes';

  @override
  String get carReconnecting => 'Reconectando';

  @override
  String get carResume => 'Reanudar';

  @override
  String get carRinging => 'Sonando';

  @override
  String get carRooms => 'Salas de conferencia';

  @override
  String get carRunningNow => 'En curso';

  @override
  String get carSignedOutText => 'Inicia sesión en NeoPBX cuando estés aparcado.';

  @override
  String get carSignedOutTitle => 'Sin sesión iniciada';

  @override
  String carStartsAt(String time) {
    return 'Empieza a las $time';
  }

  @override
  String get carStatus => 'Estado';

  @override
  String get carStop => 'Detener';

  @override
  String get carSwap => 'Alternar';

  @override
  String get carTalking => 'En llamada';

  @override
  String get carTeam => 'Equipo';

  @override
  String get carToday => 'Hoy';

  @override
  String get carTransfer => 'Transferir';

  @override
  String get carTransferTo => 'Transferir a';

  @override
  String get carUnmute => 'Activar sonido';

  @override
  String get carUnreachableText => 'La centralita no responde. NeoPBX lo vuelve a intentar solo.';

  @override
  String get carVoicemail => 'Buzón de voz';

  @override
  String carWaiting(String count) {
    return '$count en espera';
  }

  @override
  String get carYourRoom => 'Tu sala';

  @override
  String get chatActionFailed => 'No funcionó. Inténtalo de nuevo.';

  @override
  String get chatAddMember => 'Añadir';

  @override
  String get chatAddPeople => 'Añadir personas';

  @override
  String get chatAttach => 'Adjuntar archivos';

  @override
  String get chatAttachedFiles => 'Archivos adjuntos';

  @override
  String get chatBackToList => 'Volver a las conversaciones';

  @override
  String get chatCameraOff =>
      'La cámara está desactivada para NeoPBX. Activa Cámara para NeoPBX en los ajustes del teléfono y vuelve a intentarlo.';

  @override
  String get chatCameraUnavailable => 'No hay cámara disponible en este dispositivo.';

  @override
  String get chatCancelEdit => 'Dejar de editar';

  @override
  String get chatCancelReply => 'Dejar de responder';

  @override
  String get chatChooseFile => 'Elegir un archivo';

  @override
  String get chatChooseMembers => 'Elige los miembros';

  @override
  String get chatChoosePerson => 'Elige una persona';

  @override
  String get chatChoosePhoto => 'Elegir una foto';

  @override
  String get chatClose => 'Marcar como atendida';

  @override
  String get chatCloseText => 'Sale de las listas abiertas. Un mensaje nuevo de la persona inicia otra conversación.';

  @override
  String chatCloseTitle(String title) {
    return '¿Marcar $title como atendida?';
  }

  @override
  String get chatClosedDone => 'Conversación marcada como atendida.';

  @override
  String get chatClosedNotice => 'Esta conversación se marcó como atendida. Vuelve a abrirla para responder.';

  @override
  String get chatContactOptedOut => 'No quiere mensajes (STOP)';

  @override
  String get chatConversationActions => 'Acciones de la conversación';

  @override
  String get chatConversations => 'Conversaciones';

  @override
  String get chatCopied => 'Copiado al portapapeles';

  @override
  String get chatCopy => 'Copiar';

  @override
  String get chatDayToday => 'Hoy';

  @override
  String get chatDayYesterday => 'Ayer';

  @override
  String get chatDecline => 'Rechazar';

  @override
  String get chatDelete => 'Eliminar';

  @override
  String get chatDeleteMessage => 'Eliminar mensaje';

  @override
  String get chatDeleteMessageText =>
      'Todos en la conversación ven que se eliminó un mensaje. Su texto y archivos desaparecen.';

  @override
  String get chatDeleteMessageTitle => '¿Eliminar este mensaje?';

  @override
  String get chatDeleteText => 'Todos los mensajes y archivos de la conversación se eliminan para todos.';

  @override
  String chatDeleteTitle(String title) {
    return '¿Eliminar $title?';
  }

  @override
  String get chatDeliveryDelivered => 'Entregado';

  @override
  String get chatDeliveryFailed => 'No entregado';

  @override
  String get chatDeliveryQueued => 'En espera de envío';

  @override
  String get chatDeliverySent => 'Enviado';

  @override
  String get chatDepartment => 'Departamento';

  @override
  String get chatDepartmentConversation => 'Todos en el departamento';

  @override
  String chatDraftPrefix(String text) {
    return 'Borrador: $text';
  }

  @override
  String get chatEdit => 'Editar';

  @override
  String get chatEdited => 'editado';

  @override
  String get chatEditing => 'Editando tu mensaje';

  @override
  String get chatEmptyText => 'Aquí aparecen los chats con tus compañeros y los mensajes de fuera.';

  @override
  String get chatEmptyTitle => 'Aún no hay conversaciones';

  @override
  String get chatExtension => 'Extensión';

  @override
  String get chatFileOpenFailed => 'No se pudo abrir el archivo.';

  @override
  String chatFileTooLarge(String max) {
    return 'El archivo supera $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Este tipo de archivo no está permitido.';

  @override
  String chatFilesCount(String count) {
    return 'Archivos: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Como máximo $max archivos por mensaje.';
  }

  @override
  String get chatForbidden => 'No tienes permiso para esto.';

  @override
  String get chatGroupTitle => 'Nombre del grupo';

  @override
  String get chatLeave => 'Salir';

  @override
  String get chatLeaveText => 'Dejarás de ver el grupo y sus mensajes.';

  @override
  String chatLeaveTitle(String title) {
    return '¿Salir de $title?';
  }

  @override
  String get chatLinkOpenFailed => 'No se pudo abrir el enlace.';

  @override
  String get chatLoadFailed => 'No se pudo cargar el chat.';

  @override
  String get chatLoadOlder => 'Cargar mensajes anteriores';

  @override
  String get chatLoadingConversations => 'Cargando conversaciones.';

  @override
  String get chatLoadingMembers => 'Cargando miembros.';

  @override
  String get chatLoadingMessages => 'Cargando mensajes.';

  @override
  String get chatLoadingPeople => 'Cargando personas.';

  @override
  String chatLost(String title) {
    return 'Ya no tienes acceso a la conversación $title.';
  }

  @override
  String get chatMakeAdmin => 'Hacer administrador';

  @override
  String get chatMakeMember => 'Hacer miembro';

  @override
  String get chatMakeOwner => 'Ceder el grupo';

  @override
  String chatMemberActions(String name) {
    return 'Acciones para $name';
  }

  @override
  String get chatMembers => 'Miembros';

  @override
  String chatMembersCount(String count) {
    return 'Miembros: $count';
  }

  @override
  String get chatMembersFailed => 'No se pudieron cargar los miembros.';

  @override
  String chatMembersTitle(String title) {
    return 'Miembros de $title';
  }

  @override
  String get chatMessageActions => 'Acciones del mensaje';

  @override
  String get chatMessageDeleted => 'Este mensaje se eliminó.';

  @override
  String chatMessageTo(String title) {
    return 'Mensaje para $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Mensajes con $title';
  }

  @override
  String get chatMessagesMatching => 'Mensajes';

  @override
  String get chatMute => 'Silenciar';

  @override
  String get chatMuted => 'Silenciada. Solo recibes avisos cuando un mensaje te menciona.';

  @override
  String get chatNew => 'Nueva conversación';

  @override
  String get chatNewDirect => 'Una persona';

  @override
  String get chatNewGroup => 'Un grupo';

  @override
  String get chatNewKind => 'Conversación con';

  @override
  String get chatNewMessage => 'Mensaje nuevo';

  @override
  String chatNewMessageFrom(String name) {
    return 'Mensaje nuevo de $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Nueva conversación';

  @override
  String get chatNoConversation => 'Ninguna conversación abierta';

  @override
  String get chatNoConversationsFiltered => 'Ninguna conversación coincide.';

  @override
  String get chatNoMembers => 'Sin miembros.';

  @override
  String get chatNoMessages => 'Todavía no hay mensajes. Escribe el primero.';

  @override
  String get chatNoPeople => 'Todavía no hay nadie con quien chatear.';

  @override
  String get chatNoPeopleFound => 'Nadie coincide.';

  @override
  String get chatNoPermission => 'No tiene permiso para hacer esto. Pídalo a un administrador.';

  @override
  String get chatNoSmsNumbers => 'Ninguno de tus números recibe SMS todavía.';

  @override
  String get chatNotificationChannel => 'Mensajes de chat';

  @override
  String get chatNotificationMarkRead => 'Marcar como leído';

  @override
  String get chatNotificationReply => 'Responder';

  @override
  String get chatNotificationReplyHint => 'Escribir una respuesta';

  @override
  String get chatNumbersFailed => 'No se pudieron cargar los números de SMS.';

  @override
  String chatOfferedTo(String name) {
    return 'ofrecido a $name';
  }

  @override
  String get chatOfferedToYou => 'ofrecido a ti';

  @override
  String get chatOffline => 'Desconectado';

  @override
  String get chatOfflineQueued => 'Esperando conexión';

  @override
  String get chatOnline => 'En línea';

  @override
  String get chatOpen => 'Abrir';

  @override
  String get chatOpenFile => 'Abrir archivo';

  @override
  String get chatPeopleFailed => 'No se pudieron cargar las personas.';

  @override
  String chatPersonInfo(String name) {
    return 'Detalles de $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'No se pudieron quitar los datos de ubicación de esta foto. Guárdala como JPEG o PNG, o usa $chooseFile.';
  }

  @override
  String get chatPick => 'Elige una conversación de la lista.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Respuestas rápidas';

  @override
  String get chatReadOnlyNotice => 'Toma la conversación para responder.';

  @override
  String chatRemoveFile(String name) {
    return 'Quitar $name';
  }

  @override
  String get chatRemoveMember => 'Quitar';

  @override
  String get chatRemoveMemberText => 'Dejará de ver el grupo y sus mensajes.';

  @override
  String chatRemoveMemberTitle(String name) {
    return '¿Quitar a $name?';
  }

  @override
  String get chatRename => 'Cambiar nombre';

  @override
  String get chatRenameTitle => 'Cambiar nombre del grupo';

  @override
  String get chatReopen => 'Volver a abrir';

  @override
  String get chatReply => 'Responder';

  @override
  String chatReplyingTo(String name) {
    return 'Respondiendo a $name';
  }

  @override
  String get chatRetry => 'Intentar de nuevo';

  @override
  String get chatRoleAdmin => 'Administrador';

  @override
  String get chatRoleMember => 'Miembro';

  @override
  String get chatRoleOwner => 'Propietario';

  @override
  String get chatSaveEdit => 'Guardar';

  @override
  String get chatSaveFile => 'Guardar archivo';

  @override
  String get chatSearchConversations => 'Buscar conversaciones';

  @override
  String get chatSearchPeople => 'Buscar personas';

  @override
  String get chatSeen => 'Visto';

  @override
  String get chatSend => 'Enviar';

  @override
  String get chatSendFailed => 'No se pudo enviar el mensaje.';

  @override
  String get chatSending => 'Enviando';

  @override
  String get chatShowAll => 'Todas';

  @override
  String get chatShowClosed => 'Cerradas';

  @override
  String get chatShowExternal => 'Clientes';

  @override
  String get chatShowLabel => 'Mostrar';

  @override
  String get chatShowMine => 'Mías';

  @override
  String get chatShowTeam => 'Equipo';

  @override
  String get chatShowWaiting => 'En espera';

  @override
  String get chatSignedOut => 'Vuelve a iniciar sesión para leer y enviar mensajes.';

  @override
  String get chatSmsFirstMessage => 'Primer mensaje';

  @override
  String get chatSmsFrom => 'Enviar desde';

  @override
  String get chatSmsTo => 'Al número';

  @override
  String get chatSmsToHint => 'Tal como lo marcas, por ejemplo 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS a $number';
  }

  @override
  String get chatSomeone => 'Alguien';

  @override
  String get chatStart => 'Iniciar';

  @override
  String get chatStartFailed => 'No se pudo iniciar la conversación.';

  @override
  String get chatStateActive => 'Atendida';

  @override
  String get chatStateClosed => 'Cerrada';

  @override
  String get chatStateWaiting => 'En espera';

  @override
  String chatSystemClosed(String name) {
    return '$name marcó la conversación como atendida.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Cerrada tras $days días sin mensajes.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name quiere volver a recibir mensajes.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name pidió no recibir más mensajes.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name creó el grupo $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name cambió el nombre del grupo a $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name añadió a $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name salió del grupo.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name quitó a $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name hizo administrador a $member.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name hizo miembro a $member.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name cedió el grupo a $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name volvió a abrir la conversación.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name tomó la conversación.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name devolvió la conversación a $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name cedió la conversación a $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'Un agente terminó el chat del visitante.';

  @override
  String get chatSystemVisitorLeft => 'El visitante salió del chat.';

  @override
  String get chatSystemVisitorMissed => 'Nadie respondió a tiempo. Se pidió al visitante que dejara un mensaje.';

  @override
  String get chatSystemVisitorOfflineMessage => 'El visitante dejó un mensaje cuando no había nadie disponible.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Atender';

  @override
  String get chatTakePhoto => 'Hacer una foto';

  @override
  String chatTakenBy(String name) {
    return 'con $name';
  }

  @override
  String get chatTeamArchived => 'Archivado en un destino de copia';

  @override
  String chatTooLong(String max) {
    return 'El mensaje supera los $max caracteres.';
  }

  @override
  String get chatTranscriptHint => 'Déjalo vacío para no enviar correo.';

  @override
  String get chatTranscriptTo => 'Enviar la transcripción por correo a';

  @override
  String get chatTransfer => 'Ceder';

  @override
  String chatTransferBack(String name) {
    return 'Devolver a $name, donde la toma la primera persona que responda';
  }

  @override
  String get chatTransferFailed => 'No se pudo ceder la conversación.';

  @override
  String chatTransferTitle(String title) {
    return 'Ceder $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'Personas escribiendo: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name está escribiendo.';
  }

  @override
  String get chatUnmute => 'Quitar silencio';

  @override
  String get chatUploadFailed => 'No se pudo subir el archivo.';

  @override
  String chatUploading(String percent) {
    return 'Subiendo, $percent %';
  }

  @override
  String get chatWriteMessage => 'Escribir un mensaje';

  @override
  String get chatYou => 'Tú';

  @override
  String chatYouNamed(String name) {
    return '$name (tú)';
  }

  @override
  String get close => 'Cerrar';

  @override
  String get commonBack => 'Atrás';

  @override
  String get commonContinue => 'Continuar';

  @override
  String get commonCopied => 'Copiado al portapapeles';

  @override
  String get commonDone => 'Listo';

  @override
  String get commonLoading => 'Cargando...';

  @override
  String get commonNobodyMatches => 'Nadie coincide.';

  @override
  String get commonNone => 'Ninguno';

  @override
  String get commonOff => 'Desactivado';

  @override
  String get commonOn => 'Activado';

  @override
  String get commonReadOnlyPage => 'Puede ver esta página, pero no cambiarla.';

  @override
  String get commonRefresh => 'Actualizar';

  @override
  String get commonRetry => 'Reintentar';

  @override
  String get commonToday => 'Hoy';

  @override
  String get commonYesterday => 'Ayer';

  @override
  String get contactKindFax => 'Fax';

  @override
  String get contactKindHome => 'Casa';

  @override
  String get contactKindMobile => 'Móvil';

  @override
  String get contactKindOther => 'Otro';

  @override
  String get contactKindWork => 'Trabajo';

  @override
  String get contactsCompany => 'Empresa';

  @override
  String get contactsEmail => 'Correo';

  @override
  String get contactsEmptyText => 'Los contactos de la agenda de tu sistema telefónico aparecen aquí.';

  @override
  String get contactsEmptyTitle => 'Todavía no hay contactos';

  @override
  String get contactsLoadFailed => 'No se pudo cargar la agenda.';

  @override
  String contactsMoreThanShown(String count) {
    return 'Se muestran los primeros $count. Busca para encontrar los demás.';
  }

  @override
  String get contactsNoMatch => 'Nada coincide con la búsqueda.';

  @override
  String get contactsNotFound => 'Contacto no encontrado';

  @override
  String get contactsOnPhone => 'En este teléfono';

  @override
  String get contactsPermissionAllow => 'Permitir contactos';

  @override
  String get contactsPermissionDeniedText =>
      'El acceso a los contactos está desactivado en los ajustes del teléfono. Los contactos permanecen en este dispositivo y nunca se suben.';

  @override
  String get contactsPermissionText =>
      'NeoPBX lee los contactos de tu teléfono solo en este dispositivo y nunca los sube.';

  @override
  String get contactsPermissionTitle => 'Contactos en este teléfono';

  @override
  String get contactsPersonal => 'Personal';

  @override
  String get contactsPhoneEmptyText =>
      'Los contactos con número de teléfono de la agenda de tu teléfono aparecen aquí.';

  @override
  String get contactsPhoneEmptyTitle => 'No hay contactos en este teléfono';

  @override
  String get contactsPhonebook => 'Agenda';

  @override
  String get contactsSearch => 'Buscar contactos';

  @override
  String get contactsSourceCompany => 'Agenda de la empresa';

  @override
  String get contactsSourcePersonal => 'Agenda personal';

  @override
  String get dayFriday => 'Viernes';

  @override
  String get dayMonday => 'Lunes';

  @override
  String get daySaturday => 'Sábado';

  @override
  String get daySunday => 'Domingo';

  @override
  String get dayThursday => 'Jueves';

  @override
  String get dayTuesday => 'Martes';

  @override
  String get dayWednesday => 'Miércoles';

  @override
  String get decline => 'Rechazar';

  @override
  String get deleteLabel => 'Eliminar';

  @override
  String get desktopAppLockHint =>
      'Bloquea la apertura de la app con Windows Hello, Touch ID o la contraseña del ordenador. Las llamadas entrantes y las notificaciones siguen apareciendo.';

  @override
  String get desktopAppLockUnavailable => 'Configura primero Windows Hello o Touch ID en este ordenador.';

  @override
  String get desktopCallPageAnswered => 'Cuando contesto';

  @override
  String desktopCallPageHint(String number) {
    return 'Una dirección web con $number donde va el número de quien llama, por ejemplo una búsqueda en tu sistema de clientes. Déjalo vacío para no abrir nada.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Escribe una dirección web que empiece por https:// y contenga $number una sola vez.';
  }

  @override
  String get desktopCallPageRinging => 'Cuando suena';

  @override
  String get desktopCallPageTitle => 'Página para llamadas entrantes';

  @override
  String get desktopClearSearch => 'Borrar búsqueda';

  @override
  String get desktopCloseToTray => 'Seguir activo al cerrar';

  @override
  String get desktopDock => 'Acoplar';

  @override
  String get desktopDockMainScreen => 'Pantalla principal';

  @override
  String desktopDockScreen(String number) {
    return 'Pantalla $number';
  }

  @override
  String get desktopDockToEdge => 'Acoplar al borde de la pantalla';

  @override
  String get desktopDockWhere => '¿Dónde se acopla NeoPBX?';

  @override
  String get desktopDockWhereText =>
      'Hay otros monitores a ambos lados de esta pantalla. Elige una pantalla y un borde.';

  @override
  String get desktopEnrolAccountNote =>
      'Asegúrate de que confías en esta centralita antes de continuar. Este ordenador iniciará sesión con la cuenta que creó el código.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Este ordenador ya tiene $account en esta centralita. Si continúas, se sustituye ese inicio de sesión.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Las impresiones esperan en la cola de impresión hasta que abras NeoPBX.';

  @override
  String get desktopFaxBackgroundSwitch => 'Abrir NeoPBX al imprimir algo';

  @override
  String get desktopFaxNotSaved => 'No se pudo guardar la configuración de la impresora. Vuelve a configurarla.';

  @override
  String get desktopFaxPopupAdd => 'Añadir páginas';

  @override
  String get desktopFaxPopupAnother => 'Ha llegado otra impresión';

  @override
  String get desktopFaxPopupCancelled => 'Se canceló la impresión.';

  @override
  String get desktopFaxPopupMore => 'Más opciones';

  @override
  String get desktopFaxPopupNotAllowed => 'Esta cuenta no puede enviar faxes. No se ha enviado nada.';

  @override
  String get desktopFaxPopupPrintout => 'Impresión';

  @override
  String get desktopFaxPopupReceiving => 'Recibiendo la impresión';

  @override
  String get desktopFaxPopupWaitingServer => 'Esperando a la centralita.';

  @override
  String get desktopFaxPreviewReadyOff => 'Las impresiones tardan aproximadamente un segundo más en mostrarse.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Mantener lista la vista previa del fax';

  @override
  String get desktopFaxPrintoutsLostOne => 'Se perdió 1 impresión al cerrarse NeoPBX. Vuelve a imprimirla.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return 'Se perdieron $count impresiones al cerrarse NeoPBX. Vuelve a imprimirlas.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 impresión en espera';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count impresiones en espera';
  }

  @override
  String get desktopFaxQuitBack => 'Volver';

  @override
  String get desktopFaxQuitDiscard => 'Salir y descartar';

  @override
  String get desktopFaxQuitUnknown =>
      'Puede haber impresiones pendientes. Vuelve para comprobar la impresora o sal y descártalas.';

  @override
  String get desktopFaxQuitWaitingOne => '1 impresión está en espera y se descartará.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count impresiones están en espera y se descartarán.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'Se ha quitado una impresión de otra cuenta. NeoPBX Fax solo acepta impresiones de tu cuenta.';

  @override
  String get desktopFaxRefusedFull =>
      'No se ha aceptado la impresión: hay demasiadas páginas esperando. Envíalas o cancélalas primero.';

  @override
  String get desktopFaxRemove => 'Quitar la impresora';

  @override
  String get desktopFaxSettingsTitle => 'Impresora de fax';

  @override
  String get desktopFaxSetup => 'Configurar la impresora';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Para imprimir en segundo plano, reinicia NeoPBX sin permisos de administrador.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name está lista.';
  }

  @override
  String get desktopFaxStateBusy => 'Configurando la impresora';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'La impresora de fax está en uso en $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name funciona como antes. Un administrador la configura una vez más para terminar una actualización.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'Otra impresora de este ordenador ya tiene el nombre de la impresora de fax. Un administrador le cambia el nombre o la elimina y luego configura la impresora de fax.';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'Tu cuenta no puede añadir impresoras. Un administrador puede permitirlo una vez.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Este ordenador no tiene sistema de impresión. Instala CUPS para usar la impresora de fax.';

  @override
  String get desktopFaxStatePolicyOff => 'Tu administrador ha desactivado la impresora de fax.';

  @override
  String get desktopFaxStatePortTaken =>
      'Otro programa usa el puerto de la impresora de fax. Configura la impresora para moverla a un puerto libre.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'La impresora de fax no puede usar la carpeta donde NeoPBX guarda sus datos. Consulta a tu administrador.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name está lista. Las impresiones esperan en la cola de impresión mientras NeoPBX está cerrado.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'Un administrador tiene que volver a configurar la impresora de fax.';

  @override
  String get desktopFaxStateSignedOut =>
      'La impresora aparece en cuanto inicias sesión en una centralita desde la que puedes enviar faxes.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Tu cuenta no puede eliminar $name. Pide a un administrador que la elimine en la configuración de impresoras del equipo.';
  }

  @override
  String get desktopFaxStorage => 'La impresora de fax no puede acceder al llavero. Desbloquéalo e inténtalo de nuevo.';

  @override
  String get desktopFaxUnavailable =>
      'La impresora de fax no está disponible. Comprueba las impresoras del equipo e inténtalo de nuevo.';

  @override
  String get desktopFaxUnreadable => 'No se ha podido leer la impresión. Vuelve a imprimirla.';

  @override
  String get desktopIncomingTitle => 'Llamada entrante';

  @override
  String get desktopKeepInTray => 'Seguir en la bandeja del sistema al cerrar la ventana';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Mayús';

  @override
  String get desktopKeySpace => 'Espacio';

  @override
  String get desktopLinkEmergency => 'Es un número de emergencia. Compruébalo antes de llamar.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Desde un enlace $scheme';
  }

  @override
  String get desktopLinkNoSystem => 'Primero añade un sistema telefónico y luego vuelve a abrir el enlace.';

  @override
  String get desktopLinkPrefill => 'Poner en el teclado';

  @override
  String get desktopLinkTitle => 'Llamar desde enlace de teléfono';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX no escribe ningún registro porque no puede hacer privada esta carpeta. Elimina la carpeta y reinicia NeoPBX.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX no escribe ningún registro porque no puede escribir en esta carpeta. Comprueba el espacio libre en disco y reinicia NeoPBX.';

  @override
  String get desktopMicText =>
      'NeoPBX necesita el micrófono para hacer y recibir llamadas. Permite el micrófono para NeoPBX en los ajustes del ordenador y vuelve.';

  @override
  String get desktopMoveBack => 'Volver a este ordenador';

  @override
  String get desktopNameOnComputer => 'Nombre en este ordenador';

  @override
  String get desktopNotifyPermissionOff => 'Las notificaciones están desactivadas en los ajustes del ordenador.';

  @override
  String get desktopOfflineTitle => 'No se puede acceder al servidor';

  @override
  String get desktopOpenLinks => 'Abrir los enlaces de teléfono (tel:, callto: y sip:) con NeoPBX';

  @override
  String get desktopOpenLogFolder => 'Abrir carpeta de registros';

  @override
  String get desktopOpenSystemSettings => 'Abrir ajustes del sistema';

  @override
  String get desktopPaperFailed => 'No se pueden leer las impresoras de este ordenador.';

  @override
  String desktopPaperRefused(String printers) {
    return 'Un administrador quitó $printers. Desactiva y vuelve a activar esta opción para ofrecerlas de nuevo.';
  }

  @override
  String get desktopPaperSwitch => 'Imprimir los faxes recibidos en las impresoras de este ordenador';

  @override
  String get desktopPasskeyNone => 'No se encontró ninguna llave de acceso para esta centralita en este ordenador.';

  @override
  String get desktopPhoneLinks => 'Abrir enlaces telefónicos con NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'No se puede leer la política de este ordenador: $reason. La impresora de fax y el inicio al iniciar sesión quedan desactivados hasta que se pueda.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'No se puede leer la política de este ordenador: $reason. Sigue vigente lo que estableció la última vez.';
  }

  @override
  String get desktopPolicyNote => 'Tu administrador fijó algunos de estos ajustes para este ordenador.';

  @override
  String get desktopPolicyReasonJson => 'el archivo no es JSON válido';

  @override
  String get desktopPolicyReasonLink => 'el archivo es un enlace';

  @override
  String get desktopPolicyReasonOther => 'no se pudo comprobar';

  @override
  String get desktopPolicyReasonOwner => 'su propietario no es un administrador';

  @override
  String get desktopPolicyReasonSize => 'el archivo es demasiado grande';

  @override
  String get desktopPolicyReasonUnchecked => 'no se pudo comprobar el archivo en este ordenador';

  @override
  String get desktopPolicyReasonWritable => 'otras cuentas pueden cambiar el archivo o su carpeta';

  @override
  String desktopPolicyRefused(String reason) {
    return 'Se encontró un archivo de política, pero no se usa: $reason.';
  }

  @override
  String get desktopPolicySet => 'Lo fija tu administrador';

  @override
  String desktopPopupOn(String line) {
    return 'En $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'Un cuelgue aún no ha llegado al servidor, así que la otra parte puede seguir conectada. Si NeoPBX sigue en marcha, lo envía en cuanto vuelva el servidor.';

  @override
  String get desktopRecoveryText =>
      'Cada código te permite iniciar sesión una vez si ya no puedes usar este ordenador. Guárdalos en un lugar seguro. Solo los ves ahora.';

  @override
  String get desktopRemoveFromComputer => 'Quitar de este ordenador';

  @override
  String get desktopRingDevice => 'Sonar en';

  @override
  String get desktopRingDeviceGone => 'No conectado: suena en la salida del ordenador';

  @override
  String get desktopRingNeedsMicrophone => 'Para sonar en unos auriculares, NeoPBX necesita el permiso del micrófono.';

  @override
  String get desktopRingToneSystem => 'Predeterminado';

  @override
  String get desktopSameAsComputer => 'Igual que el ordenador';

  @override
  String get desktopSearchAccount => 'cuenta servidor dirección';

  @override
  String get desktopSearchBrowser => 'URL CRM sitio navegador llamada';

  @override
  String get desktopSearchChat => 'chat vista previa privacidad avisos';

  @override
  String get desktopSearchClipboard => 'portapapeles pegar número';

  @override
  String get desktopSearchDock => 'pantalla monitor anclar posición';

  @override
  String get desktopSearchLogout => 'cerrar sesión salir desconectar';

  @override
  String get desktopSearchPrinter => 'impresora imprimir fax cola';

  @override
  String get desktopSearchShortcut => 'atajo teclado combinación teclas';

  @override
  String get desktopSearchSound => 'timbre tono altavoz auriculares salida dispositivo audio';

  @override
  String get desktopSearchStartup => 'inicio automático arranque iniciar sesión';

  @override
  String get desktopSearchStatus => 'presencia disponibilidad no molestar';

  @override
  String get desktopSearchSupport => 'soporte ayuda problemas registros';

  @override
  String get desktopSearchTheme => 'tema color pantalla modo nocturno';

  @override
  String get desktopSearchTray => 'bandeja segundo plano cerrar ventana';

  @override
  String get desktopSessionsEndThisComputer =>
      'Esto cierra la sesión de este ordenador en esta centralita. Puedes volver a iniciar sesión más tarde.';

  @override
  String get desktopSessionsThisComputer => 'Este ordenador';

  @override
  String get desktopSettingsKeyboard => 'Atajos de teclado';

  @override
  String get desktopSettingsNoMatch => 'Ningún ajuste coincide con la búsqueda.';

  @override
  String get desktopSettingsSearch => 'Buscar ajustes';

  @override
  String get desktopSettingsSound => 'Sonido';

  @override
  String get desktopSetupPasskey => 'Usar una llave de acceso en este ordenador';

  @override
  String get desktopShortcutCallSelection => 'Llamar al número seleccionado';

  @override
  String get desktopShortcutCopy => 'Copia un número en cualquier programa y pulsa el atajo.';

  @override
  String get desktopShortcutInvalid =>
      'Este atajo no funciona. Usa una tecla modificadora como Ctrl, Alt o Mayús con una tecla, por ejemplo Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Ninguna';

  @override
  String get desktopShortcutPress => 'Pulsa las teclas, o Retroceso para ninguna';

  @override
  String get desktopShortcutSelect => 'Selecciona un número en cualquier programa y pulsa el atajo.';

  @override
  String get desktopShortcutTaken => 'Otro programa usa este atajo. Elige otro.';

  @override
  String get desktopShortcutWayland =>
      'Este escritorio no deja a las apps tener atajos mientras otro programa está delante.';

  @override
  String get desktopShortcutsTitle => 'Teclado';

  @override
  String get desktopSignOutComputer => 'Cerrar sesión en este ordenador';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Dejarás de recibir llamadas de $name en este ordenador hasta que vuelvas a iniciar sesión.';
  }

  @override
  String get desktopSignOutSystem => 'Cerrar sesión en esta centralita';

  @override
  String get desktopStartAtSignIn => 'Iniciar NeoPBX al iniciar sesión en este ordenador';

  @override
  String get desktopStartTitle => 'Inicio y enlaces de teléfono';

  @override
  String get desktopStartup => 'Iniciar al iniciar sesión';

  @override
  String get desktopStripAskBeforeCall => 'Preguntar antes de llamar desde la barra';

  @override
  String desktopStripCallPerson(String name) {
    return '¿Llamar a $name?';
  }

  @override
  String get desktopStripEdge => 'Borde de la pantalla';

  @override
  String get desktopStripEdgeLeft => 'Izquierda';

  @override
  String get desktopStripEdgeRight => 'Derecha';

  @override
  String get desktopStripFold => 'Plegar';

  @override
  String get desktopStripMacCovers =>
      'macOS no deja libre ningún borde de la pantalla para las aplicaciones, así que otras ventanas pueden quedar debajo de NeoPBX.';

  @override
  String get desktopStripNoDock =>
      'Este escritorio no deja que las aplicaciones ocupen un lugar en el borde de la pantalla, así que NeoPBX se abre como una ventana normal.';

  @override
  String get desktopStripOpen => 'Abrir';

  @override
  String get desktopStripSearch => 'Nombre o número';

  @override
  String desktopTrayCall(String name) {
    return 'Llamar a $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Llamar desde $system';
  }

  @override
  String get desktopTrayInCall => 'En una llamada';

  @override
  String get desktopTrayKeepRunning => 'Seguir activo';

  @override
  String get desktopTrayQuit => 'Salir';

  @override
  String get desktopTrayReady => 'Listo para llamar';

  @override
  String get desktopTrayRinging => 'Está sonando una llamada';

  @override
  String get desktopTraySettings => 'Ajustes…';

  @override
  String get desktopTrayShow => 'Mostrar NeoPBX';

  @override
  String get desktopUpdateBadSignature =>
      'Una actualización no ha superado la comprobación: su firma no es de NeoPBX. No se ha instalado nada.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'Ya está disponible la versión $version. Tu administrador la instala en este ordenador.';
  }

  @override
  String get desktopUpdateByItself => 'Instalar actualizaciones mientras NeoPBX no se usa';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX no ha podido buscar actualizaciones. Lo volverá a intentar más tarde.';

  @override
  String desktopUpdateFailed(String version) {
    return 'No se pudo instalar la versión $version. NeoPBX sigue funcionando como hasta ahora.';
  }

  @override
  String get desktopUpdateFailedShort => 'Error al actualizar';

  @override
  String desktopUpdateInstall(String version) {
    return 'Instalar la versión $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'Una instalación de software anterior en este ordenador se interrumpió. Un administrador tiene que ejecutar «sudo dpkg --configure -a» antes de poder instalar la actualización.';

  @override
  String get desktopUpdateLocked =>
      'Otro programa está instalando software en este momento. Vuelve a intentar la actualización más tarde.';

  @override
  String get desktopUpdateNoSpace => 'No hay suficiente espacio libre en este ordenador para la actualización.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX no puede reemplazarse en su carpeta. Para recibir actualizaciones, mueve el AppImage a una carpeta que puedas modificar.';

  @override
  String get desktopUpdateOthersOpen =>
      'Otra persona tiene NeoPBX abierto en este ordenador. Instala la actualización cuando lo haya cerrado.';

  @override
  String desktopUpdateReady(String version) {
    return 'La versión $version está lista. NeoPBX se reinicia para usarla.';
  }

  @override
  String get desktopUpdateRestart => 'Reiniciar ahora';

  @override
  String get desktopUpdateWaiting =>
      'Ya hay una actualización de NeoPBX en curso en este ordenador. Se instala en cuanto NeoPBX se cierre allí.';

  @override
  String get desktopUpdateWaitsFax => 'Un fax todavía se está enviando a la centralita. Reinicia cuando haya llegado.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX necesita el micrófono para grabar un saludo. Permite el micrófono para NeoPBX en los ajustes del ordenador y vuelve a intentarlo.';

  @override
  String get desktopWindowMaximize => 'Maximizar';

  @override
  String get desktopWindowMinimize => 'Minimizar';

  @override
  String get desktopWindowRestore => 'Restaurar';

  @override
  String dialCallAgain(String name, String number) {
    return 'Volver a llamar a $name, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'Llamar a $name';
  }

  @override
  String get dialErase => 'Borrar el último carácter';

  @override
  String dialExtension(String number) {
    return 'Extensión $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Llamar, rellena $name';
  }

  @override
  String get dialHash => 'Almohadilla';

  @override
  String get dialNothingTyped => 'Nada escrito';

  @override
  String get dialPad => 'Teclado de marcación';

  @override
  String get dialPaste => 'Pegar';

  @override
  String get dialPasteNotANumber => 'No contiene un número de teléfono.';

  @override
  String get dialPlaceholder => 'Escribe un nombre o número';

  @override
  String get dialPlus => 'Añadir un signo más';

  @override
  String get dialSmartPasteCallCopied => 'Llamar al número copiado';

  @override
  String get dialSmartPasteLabel => 'Número del portapapeles';

  @override
  String get dialStar => 'Asterisco';

  @override
  String get errorAddressBlocked => 'Las solicitudes desde tu dirección están bloqueadas.';

  @override
  String get errorCertificateAuthority =>
      'Este dispositivo no confía en la autoridad que emitió el certificado de esta dirección, así que la app no se conecta.';

  @override
  String get errorCertificateExpired =>
      'El certificado de esta dirección ha caducado o aún no es válido, así que la app no se conecta.';

  @override
  String get errorCertificateManaged =>
      'Si tu organización tiene su propia autoridad, su administrador la introduce para NeoPBX en la gestión de dispositivos.';

  @override
  String get errorCertificateName =>
      'El certificado de esta dirección pertenece a otro servidor, así que la app no se conecta.';

  @override
  String get errorNetwork => 'No se pudo conectar con el servidor. Comprueba tu conexión e inténtalo de nuevo.';

  @override
  String get errorNoPermission => 'No tiene permiso para hacer esto. Pídalo a un administrador.';

  @override
  String get errorRateLimited => 'Demasiadas solicitudes. Espera un momento e inténtalo de nuevo.';

  @override
  String get errorServer => 'Ha ocurrido un error en el servidor. Inténtalo de nuevo.';

  @override
  String get errorTryAgain => 'Reintentar';

  @override
  String get faxActionFailed => 'No ha funcionado. Inténtalo de nuevo.';

  @override
  String get faxAllBoxes => 'Todos';

  @override
  String get faxAnswer => 'Responder por fax';

  @override
  String get faxApiNoExtension => 'Necesitas una extensión para enviar faxes.';

  @override
  String get faxApiNumberNotAllowed =>
      'Tu extensión no puede llamar a este número, así que no puede recibir un fax tuyo. Pregunta a un administrador.';

  @override
  String get faxApiNumberUnreachable =>
      'Ninguna línea llega a este número. Comprueba el número o pregunta a un administrador.';

  @override
  String get faxApiPagesBusy =>
      'El servidor está dibujando muchas páginas de fax ahora. Inténtalo de nuevo en unos segundos.';

  @override
  String get faxApiRecipientEmergency => 'Los faxes nunca van a números de emergencia. Llama al número.';

  @override
  String get faxApiRecipientHelpLine => 'Los faxes nunca van a líneas de ayuda. Llama al número.';

  @override
  String get faxApiRecipientInternal => 'Este número interno no es un buzón de fax. Escribe un número de fax.';

  @override
  String get faxApiRecipientOwnBox => 'Es el número del propio buzón. Escribe el número de fax del destinatario.';

  @override
  String get faxBack => 'Volver a los faxes';

  @override
  String get faxCall => 'Llamar';

  @override
  String faxCancelMessage(String name) {
    return 'El fax a $name no se envía. Las páginas que ya salieron se quedan con el destinatario.';
  }

  @override
  String get faxCancelTitle => '¿Detener este fax?';

  @override
  String get faxCancelled => 'El fax se detuvo.';

  @override
  String get faxCover => 'Portada';

  @override
  String get faxDelete => 'Eliminar';

  @override
  String get faxDeleteAsk => 'Eliminar…';

  @override
  String get faxDeleteMessage => 'El fax se elimina para todos los que leen este buzón.';

  @override
  String faxDeleteTitle(String name) {
    return '¿Eliminar el fax con $name?';
  }

  @override
  String get faxDeleted => 'El fax se eliminó.';

  @override
  String get faxDocuments => 'Documentos';

  @override
  String get faxDownloadPdf => 'Descargar como PDF';

  @override
  String get faxErrorBarred => 'Esta extensión no puede llamar al número.';

  @override
  String get faxErrorBlocked => 'El número está bloqueado.';

  @override
  String get faxErrorBusy => 'La línea estaba ocupada.';

  @override
  String get faxErrorCallLimit => 'Se ha alcanzado un límite de llamadas de la extensión del remitente.';

  @override
  String get faxErrorCancelled => 'El fax se canceló.';

  @override
  String get faxErrorDocumentError => 'No se pudo leer el documento del fax.';

  @override
  String get faxErrorFailed => 'El fax falló.';

  @override
  String get faxErrorFaxFailed => 'Los faxes no pudieron terminar el fax.';

  @override
  String get faxErrorHungUp => 'La otra parte colgó durante el fax.';

  @override
  String get faxErrorIncomplete => 'No llegaron todas las páginas.';

  @override
  String get faxErrorInterrupted => 'El servidor se reinició durante el fax.';

  @override
  String faxErrorLineDropped(String page) {
    return 'La línea se cortó en la página $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'El servidor se reinició durante este fax, así que puede haber llegado al destinatario. Compruébalo con él antes de volver a enviarlo.';

  @override
  String get faxErrorNegotiationFailed => 'Los faxes no pudieron ponerse de acuerdo para enviar.';

  @override
  String get faxErrorNoAnswer => 'Nadie contestó.';

  @override
  String get faxErrorNoExtension => 'El remitente no tiene extensión.';

  @override
  String get faxErrorNoPages => 'No llegó ninguna página.';

  @override
  String get faxErrorNoRoute => 'Ninguna regla saliente cubre este número.';

  @override
  String get faxErrorNotAFax => 'En ese número no respondió ningún fax.';

  @override
  String get faxErrorRecipientInvalid => 'No se pueden enviar faxes a este número.';

  @override
  String get faxErrorRefused => 'Las llamadas a este número se rechazan.';

  @override
  String get faxErrorSenderLeft => 'El remitente ya no puede enviar desde este buzón.';

  @override
  String get faxErrorTimeout => 'El fax tardó demasiado.';

  @override
  String get faxErrorTooLarge => 'El fax era demasiado grande para conservarlo.';

  @override
  String get faxErrorTransmissionFailed => 'Las páginas no llegaron bien.';

  @override
  String get faxErrorTrunksFailed => 'Ningún trunk pudo aceptar la llamada.';

  @override
  String get faxErrorUnavailable => 'No se pudo contactar con el número.';

  @override
  String get faxErrorUnknownNumber => 'El número no existe.';

  @override
  String faxFileDown(String name) {
    return 'Bajar $name';
  }

  @override
  String faxFileRemove(String name) {
    return 'Quitar $name';
  }

  @override
  String faxFileUp(String name) {
    return 'Subir $name';
  }

  @override
  String get faxFiles => 'Archivos';

  @override
  String get faxForward => 'Reenviar por correo…';

  @override
  String faxForwardDomains(String domains) {
    return 'Solo direcciones de $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'nombre@example.com';

  @override
  String get faxForwardSend => 'Reenviar';

  @override
  String get faxForwardTitle => 'Reenviar por correo';

  @override
  String get faxForwardTo => 'Para';

  @override
  String get faxForwardedOne => 'El fax sale por correo.';

  @override
  String get faxFrom => 'De';

  @override
  String get faxLeftMinute => 'queda cerca de 1 minuto';

  @override
  String faxLeftMinutes(String count) {
    return 'quedan unos $count minutos';
  }

  @override
  String get faxLeftSeconds => 'quedan unos segundos';

  @override
  String get faxLeftUnderMinute => 'queda menos de un minuto';

  @override
  String get faxLoadFailed => 'No se pudieron cargar los faxes.';

  @override
  String get faxMarkUnread => 'Marcar como no leído';

  @override
  String faxMore(String name) {
    return 'Más para el fax con $name';
  }

  @override
  String get faxMyBox => 'Personal';

  @override
  String get faxNew => 'Nuevo fax';

  @override
  String get faxNewTo => 'Nuevo fax a este número';

  @override
  String get faxNoBoxText => 'Pide un buzón de fax a un administrador.';

  @override
  String get faxNoBoxTitle => 'Ningún buzón de fax';

  @override
  String get faxNoCamera => 'Este dispositivo no tiene cámara para escanear.';

  @override
  String get faxNoPictures => 'Este servidor no puede mostrar las páginas. Descarga el PDF para leer el fax.';

  @override
  String get faxNone => 'Aún no hay faxes.';

  @override
  String get faxNoneFound => 'Ningún fax coincide.';

  @override
  String get faxNote => 'Nota en la portada';

  @override
  String get faxNotePlaceholder => 'Una nota para el destinatario';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'El fax a $name no se envió. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'El fax a $name se envió.';
  }

  @override
  String faxPage(String page) {
    return 'Página $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Página $page de $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count página';
  }

  @override
  String faxPagesOther(String count) {
    return '$count páginas';
  }

  @override
  String get faxPagesStrip => 'Páginas';

  @override
  String get faxPhotos => 'Fotos';

  @override
  String get faxPreview => 'Páginas tal como las recibe el destinatario';

  @override
  String get faxPreviewEmpty => 'Añade un documento o la portada para ver las páginas.';

  @override
  String get faxPreviewLoading => 'Preparando las páginas';

  @override
  String get faxPreviewTo => 'Escribe un número de fax o un nombre para empezar.';

  @override
  String get faxPrint => 'Imprimir';

  @override
  String get faxPrintAgain => 'Imprimir de nuevo';

  @override
  String faxPrintCancelled(String printer) {
    return 'No impreso: se eliminó $printer.';
  }

  @override
  String get faxPrintElsewhere => 'Imprimir en otra impresora';

  @override
  String get faxPrintElsewhereNone => 'No hay otra impresora lista.';

  @override
  String faxPrintFailed(String printer) {
    return 'No impreso en $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Impreso en $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Imprimiendo en $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Puede que ya se haya impreso en $printer. Compruébalo allí antes de imprimirlo de nuevo.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Espera a $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Descartar';

  @override
  String get faxPrintoutsDiscardMessage => 'Se eliminan de este ordenador. Vuelve a imprimirlas para enviarlas.';

  @override
  String get faxPrintoutsDiscardTitleOne => '¿Descartar la impresión en espera?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return '¿Descartar $count impresiones en espera?';
  }

  @override
  String get faxPrintoutsJoin => 'Añadir sus páginas a este fax';

  @override
  String faxPrintoutsMoreOne(String count) {
    return '$count impresión más en espera';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return '$count impresiones más en espera';
  }

  @override
  String get faxPrintoutsOpen => 'Abrir';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count impresión en espera desde las $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count impresiones en espera desde las $time';
  }

  @override
  String get faxProgressConnected => 'Conectado';

  @override
  String get faxProgressDialling => 'Marcando';

  @override
  String faxProgressFailed(String reason) {
    return 'No enviado. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'No recibido. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Recibiendo página $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, nuevo intento a las $time ($attempt de $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Enviando página $page de $pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Enviando página $page de $pages';
  }

  @override
  String get faxProgressWaiting => 'Esperando para enviarse';

  @override
  String get faxReasonBusy => 'Ocupado';

  @override
  String get faxReasonCallLimit => 'Límite de llamadas alcanzado';

  @override
  String get faxReasonFailed => 'Falló';

  @override
  String get faxReasonFaxFailed => 'Los faxes no se entendieron';

  @override
  String get faxReasonHungUp => 'La otra parte colgó';

  @override
  String get faxReasonNoAnswer => 'Sin respuesta';

  @override
  String get faxReasonTimeout => 'Tardó demasiado';

  @override
  String get faxReasonTrunksFailed => 'Ninguna línea libre';

  @override
  String get faxReasonUnavailable => 'No disponible';

  @override
  String get faxReceived => 'recibido';

  @override
  String get faxRefuseCorrupt => 'No se puede leer un archivo. Ábrelo, guárdalo como PDF y añádelo de nuevo.';

  @override
  String get faxRefuseFailed => 'No se puede preparar el fax. Inténtalo de nuevo en un momento.';

  @override
  String get faxRefuseNoExtension => 'Necesitas una extensión para enviar faxes. Pide una a un administrador.';

  @override
  String get faxRefuseNumber => 'Esto no es un número de fax. Compruébalo y escríbelo de nuevo.';

  @override
  String get faxRefusePdf =>
      'Este servidor no lee PDF. Añade las páginas como imágenes o pide a un administrador que instale poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'Los archivos ocupan más de $size. Quita algunos o escanéalos con menos resolución.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Un fax tiene como máximo $pages páginas. Quita páginas o envía dos faxes.';
  }

  @override
  String get faxRefuseUnsupported => 'Este archivo no es un PDF ni una imagen. Guárdalo como PDF y añádelo de nuevo.';

  @override
  String get faxRetried => 'El fax se envía de nuevo.';

  @override
  String get faxScan => 'Escanear';

  @override
  String get faxScanAgain => 'Repetir foto';

  @override
  String get faxScanCrop => 'Arrastra las esquinas hasta los bordes de la página.';

  @override
  String faxScanName(String page) {
    return 'Escaneo $page';
  }

  @override
  String get faxScanUse => 'Usar página';

  @override
  String get faxSearch => 'Buscar faxes';

  @override
  String get faxSearchPlaceholder => 'Nombre, número o asunto';

  @override
  String get faxSend => 'Enviar fax';

  @override
  String get faxSendAgain => 'Enviar de nuevo';

  @override
  String get faxSendNow => 'Enviar';

  @override
  String faxSendPagesOne(String count) {
    return 'Enviar $count página';
  }

  @override
  String faxSendPagesOther(String count) {
    return 'Enviar $count páginas';
  }

  @override
  String get faxSent => 'enviado';

  @override
  String get faxShare => 'Compartir PDF';

  @override
  String get faxStageDone => 'Hecho';

  @override
  String get faxStatusCancelled => 'Cancelado';

  @override
  String get faxStop => 'Detener el fax';

  @override
  String get faxSwitch => 'Buzón de voz o fax';

  @override
  String faxTabNew(String count) {
    return 'Buzón de voz y fax, $count nuevos';
  }

  @override
  String get faxTo => 'Para';

  @override
  String get faxToChange => 'Elegir otro destinatario';

  @override
  String get faxToPlaceholder => 'Número de fax o nombre';

  @override
  String get faxUnknownNumber => 'Número desconocido';

  @override
  String get faxUnread => 'sin leer';

  @override
  String forwardActiveAll(String number) {
    return 'Todas las llamadas van al $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Las llamadas con la línea ocupada van al $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Las llamadas sin respuesta van al $number';
  }

  @override
  String get forwardTurnOff => 'Desactivar';

  @override
  String forwardingAllCallers(String when) {
    return '$when: todos los llamantes';
  }

  @override
  String get forwardingAllCallersShort => 'Todos los llamantes';

  @override
  String get forwardingBoxUnknown => 'Un buzón que no puedes ver';

  @override
  String get forwardingBusyNow => 'Ocupado';

  @override
  String get forwardingCallerPattern => 'Llamantes';

  @override
  String get forwardingCallerPatternHint =>
      'Un número, una extensión, anonymous, o dígitos con * al principio o al final. Vacío para todos los llamantes.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Llamantes: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'El desvío ha cambiado mientras tanto. Ahora se muestra lo vigente; vuelve a hacer tu cambio.';

  @override
  String get forwardingChooseBox => 'Elegir un buzón';

  @override
  String get forwardingChooseExtension => 'Elige una extensión';

  @override
  String get forwardingColDays => 'Días';

  @override
  String get forwardingDaysEvery => 'Todos los días';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, de $from a $to';
  }

  @override
  String get forwardingDaysWeekdays => 'De lunes a viernes';

  @override
  String get forwardingDaysWeekend => 'Fin de semana';

  @override
  String get forwardingDid => 'Número llamado';

  @override
  String get forwardingDidHint => 'Solo llamadas a este número. Vacío para todas las llamadas.';

  @override
  String forwardingDidLine(String number) {
    return 'A $number';
  }

  @override
  String get forwardingDndNote =>
      'No molestar no hace sonar ningún dispositivo. Las llamadas van adonde dicen las reglas de abajo, o terminan. Durante una hora después de una llamada de emergencia, las llamadas de fuera suenan igualmente, porque podrían devolver la llamada los servicios de emergencia.';

  @override
  String get forwardingDuration => 'Durante cuánto tiempo';

  @override
  String get forwardingDurationHint => 'Después, el estado vuelve al anterior.';

  @override
  String get forwardingDurationNone => 'Hasta que lo cambie';

  @override
  String get forwardingExceptionAdd => 'Añadir excepción';

  @override
  String get forwardingExceptionAddTitle => 'Añadir excepción';

  @override
  String get forwardingExceptionDelete => 'Eliminar';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return '¿Eliminar la excepción $name? Sus llamadas vuelven a seguir las reglas del estado.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Eliminar excepción';

  @override
  String get forwardingExceptionDeleted => 'Excepción eliminada.';

  @override
  String get forwardingExceptionDestination => 'Adónde van las llamadas';

  @override
  String get forwardingExceptionEdit => 'Editar';

  @override
  String get forwardingExceptionEditTitle => 'Editar excepción';

  @override
  String get forwardingExceptionName => 'Nombre';

  @override
  String get forwardingExceptionNameHint => 'Para encontrarla de nuevo, por ejemplo Oficina de Hamburgo.';

  @override
  String get forwardingExceptionSave => 'Guardar excepción';

  @override
  String get forwardingExceptionSaved => 'Excepción guardada.';

  @override
  String get forwardingExceptionUnnamed => 'Sin nombre';

  @override
  String get forwardingExceptionsEmpty => 'No hay excepciones. Cada llamada sigue las reglas del estado.';

  @override
  String get forwardingExceptionsNote =>
      'Las excepciones van antes que las reglas del estado, en este orden. La primera que coincide con el llamante, el número y la hora toma la llamada.';

  @override
  String get forwardingExceptionsTitle => 'Excepciones';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: llamantes externos';
  }

  @override
  String get forwardingFollowHours => 'Cambiar el estado con el horario de oficina';

  @override
  String get forwardingFollowHoursHint => 'Un estado puesto a mano vale hasta el próximo cambio del horario.';

  @override
  String get forwardingFrom => 'Desde';

  @override
  String get forwardingHoursInvalid => 'Escribe las dos horas, o ninguna, y que sean distintas.';

  @override
  String get forwardingHoursNote =>
      'Sin días, cuenta cada día. Sin horas, cuenta el día entero. Las horas van en la zona horaria del departamento.';

  @override
  String get forwardingHoursTitle => 'Días y horas';

  @override
  String get forwardingIgnoreRingGroups => 'Dejarme fuera de las llamadas a grupos de timbre';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: llamantes de esta centralita';
  }

  @override
  String get forwardingLoadFailed => 'No se pudo cargar.';

  @override
  String get forwardingMessage => 'Mensaje';

  @override
  String get forwardingMessageHint => 'Los demás lo ven junto a tu estado, por ejemplo Vuelvo a las 14:00.';

  @override
  String get forwardingMobileConfirm => 'Aceptar las llamadas en el móvil con 1';

  @override
  String get forwardingMobileConfirmHint =>
      'El móvil oye un tono y toma la llamada con 1. Si contesta el buzón del móvil, la llamada cuenta como no contestada.';

  @override
  String get forwardingMobileNumber => 'Número de móvil';

  @override
  String get forwardingMobileNumberHint =>
      'El número al que llama Mi móvil. La llamada sale como una que haces tú, con tu restricción de llamadas.';

  @override
  String get forwardingMobileTitle => 'Mi móvil';

  @override
  String get forwardingMultipleCalls => 'Aceptar más llamadas durante una llamada';

  @override
  String get forwardingMultipleCallsHint =>
      'Desactivado: mientras estás en una llamada, las nuevas siguen la regla de ocupado.';

  @override
  String get forwardingNameCustom1 => 'Nombre del primer estado propio';

  @override
  String get forwardingNameCustom2 => 'Nombre del segundo estado propio';

  @override
  String get forwardingNamesNote => 'Tus nombres para los dos estados propios. Vacío toma el nombre de la centralita.';

  @override
  String get forwardingNamesTitle => 'Nombres de los estados';

  @override
  String get forwardingNoExtension =>
      'Tu cuenta no tiene extensión, así que no tiene estado ni desvío. Pide una a un administrador.';

  @override
  String get forwardingOfficeHoursTitle => 'Horario';

  @override
  String get forwardingPickPlace => 'Elige un destino';

  @override
  String get forwardingPush => 'Avisar a las apps de las llamadas entrantes';

  @override
  String get forwardingQueues => 'Colas';

  @override
  String get forwardingQueuesHint =>
      'Lo que este estado hace con tus sesiones en colas. Cerrar sesión te saca de tus colas y te vuelve a conectar al elegir un estado que no cierra sesión.';

  @override
  String get forwardingQueuesKeep => 'Dejarlas como están';

  @override
  String get forwardingQueuesLogIn => 'Entrar en mis colas';

  @override
  String get forwardingQueuesLogOut => 'Salir de mis colas';

  @override
  String get forwardingRebound => 'Volver a sonar aquí si nadie contesta allí';

  @override
  String get forwardingRingDevices => 'Hacer sonar mis dispositivos';

  @override
  String get forwardingRingDevicesHint => 'Desactivado, cada llamada va enseguida a la regla de sin respuesta.';

  @override
  String get forwardingRingMobile => 'Hacer sonar mi móvil a la vez';

  @override
  String get forwardingRingMobileHint => 'Necesita un número de móvil abajo.';

  @override
  String get forwardingRingSeconds => 'Tiempo de timbre en segundos';

  @override
  String get forwardingRingSecondsHint =>
      'Cuánto suenan los dispositivos antes de que una llamada cuente como no contestada. 0 toma el tiempo de la extensión.';

  @override
  String get forwardingRingSecondsInvalid => 'El tiempo de timbre es 0 o de 5 a 600 segundos.';

  @override
  String get forwardingRulesNote =>
      'Elige un estado y di adónde van sus llamadas. Los llamantes de esta centralita y los externos pueden ir a sitios distintos.';

  @override
  String get forwardingRulesTitle => 'Desvío por estado';

  @override
  String get forwardingSameForAll => 'Igual para todos los llamantes';

  @override
  String get forwardingSave => 'Guardar desvío';

  @override
  String get forwardingSaveFailed => 'No se pudo guardar el desvío.';

  @override
  String get forwardingSaved => 'Desvío guardado.';

  @override
  String get forwardingSendTo => 'Enviar las llamadas a';

  @override
  String get forwardingSkipHolidays => 'No en festivos';

  @override
  String get forwardingStatusCustom1 => 'Almuerzo';

  @override
  String get forwardingStatusCustom2 => 'Viaje de trabajo';

  @override
  String get forwardingTargetBusy => 'Señal de ocupado';

  @override
  String get forwardingTargetCallFlow => 'Flujo de llamadas';

  @override
  String get forwardingTargetExtension => 'Otra extensión';

  @override
  String get forwardingTargetExternal => 'Número externo';

  @override
  String get forwardingTargetFax => 'Buzón de fax';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'A una regla de $status le falta la extensión o el número.';
  }

  @override
  String get forwardingTargetMenu => 'Menú';

  @override
  String get forwardingTargetMissing => 'Elige una extensión o escribe un número.';

  @override
  String get forwardingTargetMyMobile => 'Mi móvil';

  @override
  String get forwardingTargetNone => 'A ningún sitio, terminar la llamada';

  @override
  String get forwardingTargetQueue => 'Cola';

  @override
  String get forwardingTargetRingGroup => 'Grupo de timbrado';

  @override
  String get forwardingTargetUnknown => 'Un destino que no puedes ver';

  @override
  String get forwardingTargetVoicemail => 'Buzón de voz';

  @override
  String get forwardingTo => 'Hasta';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Hasta $at, luego $status';
  }

  @override
  String get forwardingWhenBreak => 'En las pausas';

  @override
  String get forwardingWhenBusy => 'Si está ocupado';

  @override
  String get forwardingWhenBusyHint => 'Cuando no aceptas más llamadas o rechazas una.';

  @override
  String get forwardingWhenClosed => 'Fuera del horario';

  @override
  String get forwardingWhenHoliday => 'En festivos';

  @override
  String get forwardingWhenNoAnswer => 'Si nadie contesta';

  @override
  String get forwardingWhenNoAnswerHint => 'Tras el tiempo de timbre, o enseguida si no suena ningún dispositivo.';

  @override
  String get forwardingWhenOpen => 'En horario de apertura';

  @override
  String get forwardingWhenTimes => 'En días y horas';

  @override
  String get forwardingWhenUnregistered => 'Si no hay ningún dispositivo conectado';

  @override
  String get forwardingWhenUnregisteredHint => 'Cuando ninguno de tus teléfonos, apps o teléfonos web está conectado.';

  @override
  String get hold => 'Retener';

  @override
  String get keypad => 'Teclado';

  @override
  String get knockAdmit => 'Admitir';

  @override
  String knockCount(String count) {
    return 'En espera: $count';
  }

  @override
  String get knockDeny => 'Rechazar';

  @override
  String get knockFailed => 'No ha funcionado. Inténtalo de nuevo.';

  @override
  String get knockJoin => 'Unirse';

  @override
  String knockMore(String count) {
    return '$count más esperando';
  }

  @override
  String get knockNone => 'Ahora no espera nadie';

  @override
  String get knockNotice => 'Alguien espera su reunión';

  @override
  String get knockPersonal => 'Sala personal';

  @override
  String get knockTitle => 'Personas que esperan sus reuniones';

  @override
  String get microphone => 'Micrófono';

  @override
  String get mute => 'Silenciar';

  @override
  String get password => 'Contraseña';

  @override
  String get phoneDeviceDisabled =>
      'Este dispositivo está desactivado para llamadas. Pide a un administrador que lo active.';

  @override
  String get phoneDeviceRemoved =>
      'Se eliminó este dispositivo. Vuelve a conectarlo para hacer y recibir llamadas aquí.';

  @override
  String get phoneNoCalls => 'Ahora mismo no hay llamadas en este dispositivo.';

  @override
  String get phoneReplaced => 'El teléfono se abrió en otra copia de esta aplicación.';

  @override
  String get phoneServerRefused => 'El servidor no aceptó este dispositivo.';

  @override
  String get phoneSetupCopy => 'Copiar enlace';

  @override
  String get phoneSetupExpired => 'El enlace de configuración ha caducado.';

  @override
  String get phoneSetupHide => 'Ocultar';

  @override
  String get phoneSetupLink => 'Enlace de configuración de la aplicación';

  @override
  String get phoneSetupQr => 'Código QR para configurar la aplicación';

  @override
  String get phoneSetupReplace => 'Reemplazar';

  @override
  String get phoneSetupScan =>
      'Escanea este código en la aplicación NeoPBX. El enlace funciona una sola vez y caduca a los cinco minutos.';

  @override
  String get phoneSetupShow => 'Mostrar código QR';

  @override
  String get phoneSetupTitle => 'Configurar la aplicación del teléfono';

  @override
  String get phoneSignInUnreadable =>
      'La aplicación no puede leer el inicio de sesión guardado. Desbloquea el llavero o vuelve a iniciar sesión.';

  @override
  String get pushCheckBattery =>
      'El ahorro de batería puede impedir que suenen las llamadas con NeoPBX en segundo plano.';

  @override
  String get pushCheckDoNotDisturb =>
      'No molestar retiene las llamadas. Permite las llamadas de cualquiera para oírlas sonar.';

  @override
  String get pushCheckFullScreen => 'Las llamadas no pueden ocupar la pantalla con el teléfono bloqueado.';

  @override
  String get pushCheckMicrophone => 'El micrófono está desactivado para NeoPBX. La otra persona no te oye.';

  @override
  String get pushCheckNotifications =>
      'Las notificaciones están desactivadas para NeoPBX. Puede que las llamadas no aparezcan con la app cerrada.';

  @override
  String get pushChecksOk => 'Nada en este teléfono impide que suenen las llamadas.';

  @override
  String get pushChecksText => 'Comprueba que las llamadas llegan a este teléfono con NeoPBX cerrado.';

  @override
  String get pushChecksTitle => 'Llamadas con la app cerrada';

  @override
  String get pushEndedOffline => 'La llamada terminó mientras este teléfono estaba sin conexión.';

  @override
  String get pushNewFax => 'Fax nuevo';

  @override
  String get pushNewVoicemail => 'Nuevo mensaje de voz';

  @override
  String get pushOnlyWhileOpen =>
      'Esta versión no tiene servicio push, así que las llamadas solo llegan mientras NeoPBX está abierta.';

  @override
  String get pushProvisionalCaller => 'Llamada de NeoPBX';

  @override
  String get pushTestButton => 'Enviar una llamada de prueba a este teléfono';

  @override
  String get pushTestCallName => 'Llamada de prueba de NeoPBX';

  @override
  String get pushTestLost =>
      'La llamada de prueba salió de la centralita pero no llegó a este teléfono. Revisa los puntos de arriba.';

  @override
  String get pushTestRang => 'La llamada de prueba sonó en este teléfono.';

  @override
  String get pushTestRefused =>
      'El servicio push rechazó la llamada de prueba. Pide a tu administrador que revise el relé push.';

  @override
  String get pushTestSent => 'Cierra la app o bloquea el teléfono ahora. La llamada de prueba sonará en 10 segundos.';

  @override
  String get pushTestUnknown => 'La centralita no puede decir qué pasó con la llamada de prueba.';

  @override
  String get pushTestWaiting => 'La llamada de prueba está en camino.';

  @override
  String get queuesActionFailed => 'No ha funcionado. Inténtalo de nuevo.';

  @override
  String get queuesEndBreak => 'Terminar pausa';

  @override
  String get queuesLogInAll => 'Iniciar en todas';

  @override
  String get queuesLogOutAll => 'Cerrar en todas';

  @override
  String get queuesLoggedIn => 'Con sesión iniciada';

  @override
  String queuesLoggedInTo(String name) {
    return 'Sesión iniciada en $name';
  }

  @override
  String get queuesMineFailed => 'No se han podido cargar tus colas.';

  @override
  String get queuesOnBreakSince => 'En pausa desde';

  @override
  String get queuesStateAvailable => 'Libre';

  @override
  String get queuesStateBusy => 'En llamada';

  @override
  String get queuesStateLoggedOut => 'Sin sesión';

  @override
  String get queuesStateOnBreak => 'En pausa';

  @override
  String get queuesStateRinging => 'Sonando';

  @override
  String get queuesStateWrapUp => 'Tareas posteriores';

  @override
  String get queuesTakeBreak => 'Hacer una pausa';

  @override
  String get queuesTitle => 'Mis colas';

  @override
  String get readOnlyPage => 'Puede ver esta página, pero no cambiarla.';

  @override
  String get recentAddContact => 'Añadir a contactos';

  @override
  String get recentAll => 'Todas';

  @override
  String get recentCallBack => 'Devolver la llamada';

  @override
  String get recentContactsDenied =>
      'Permite el acceso a contactos en los ajustes del teléfono para guardar este número.';

  @override
  String get recentCopyNumber => 'Copiar número';

  @override
  String get recentDetailFailed => 'No se pudieron cargar los detalles de la llamada.';

  @override
  String get recentEarpiece => 'Auricular';

  @override
  String get recentElsewhere => 'Atendida por otra persona';

  @override
  String get recentEmptyIncoming => 'No hay llamadas entrantes.';

  @override
  String get recentEmptyMissed => 'No hay llamadas perdidas.';

  @override
  String get recentEmptyOutgoing => 'No hay llamadas salientes.';

  @override
  String get recentEmptyText => 'Aquí aparecen las llamadas que haces y recibes en cualquiera de tus dispositivos.';

  @override
  String get recentEmptyTitle => 'Aún no hay llamadas';

  @override
  String get recentFactCall => 'Llamada';

  @override
  String get recentFactDevice => 'Dispositivo';

  @override
  String get recentFactLength => 'Duración';

  @override
  String get recentFactLine => 'Línea';

  @override
  String get recentFactQuality => 'Calidad';

  @override
  String get recentFactQueue => 'Cola';

  @override
  String get recentFactWhen => 'Cuándo';

  @override
  String get recentHelpLine => 'Línea de ayuda';

  @override
  String get recentHiddenNumber => 'Número oculto';

  @override
  String get recentIncoming => 'Entrante';

  @override
  String get recentLoadFailed => 'No se pudieron cargar las llamadas.';

  @override
  String get recentLoadMore => 'Cargar más';

  @override
  String get recentMissed => 'Perdida';

  @override
  String get recentMissedAsFax => 'Llamada perdida, sonaba como un fax';

  @override
  String get recentNoExtension => 'Tu cuenta todavía no tiene extensión.';

  @override
  String get recentOpenDialPad => 'Abrir el teclado';

  @override
  String get recentOutgoing => 'Saliente';

  @override
  String get recentPause => 'Pausar';

  @override
  String get recentPlay => 'Reproducir';

  @override
  String get recentPlayerFailed => 'No se pudo reproducir el audio.';

  @override
  String get recentPosition => 'Posición';

  @override
  String get recentRecordingForbidden => 'No puedes escuchar grabaciones en este servidor.';

  @override
  String get recentRecordingProcessing => 'La grabación se está preparando.';

  @override
  String get recentRecordingTitle => 'Grabación';

  @override
  String get recentSavedContact => 'Guardado en contactos';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Interlocutor $channel';
  }

  @override
  String get recentSummaryTitle => 'Resumen';

  @override
  String get recentTranscribe => 'Transcribir';

  @override
  String get recentTranscriptLoadFailed => 'No se pudo cargar la transcripción.';

  @override
  String get recentTranscriptNone => 'No hay transcripción.';

  @override
  String get recentTranscriptPending => 'Se está haciendo la transcripción.';

  @override
  String get recentTranscriptSilent => 'Nadie habló en ella.';

  @override
  String get recentTranscriptTitle => 'Transcripción';

  @override
  String get record => 'Grabar';

  @override
  String get recordingsActionFailed => 'No ha funcionado. Inténtalo de nuevo.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from a $to';
  }

  @override
  String get recordingsDelete => 'Eliminar';

  @override
  String get recordingsDeleteConfirm => 'La grabación se elimina en el servidor y en el archivo. No se puede deshacer.';

  @override
  String get recordingsDeleteTitle => '¿Eliminar esta grabación?';

  @override
  String get recordingsEmpty => 'Todavía no se ha grabado ninguna llamada.';

  @override
  String get recordingsLoadFailed => 'No se pudieron cargar las grabaciones.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: sin grabar';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: sin grabar desde $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: sin grabar de $from a $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: sin grabar hasta $to';
  }

  @override
  String get recordingsNotPlayable => 'Esta grabación no tiene archivo para reproducir.';

  @override
  String get recordingsTitle => 'Grabaciones';

  @override
  String get recoveryCode => 'Código de recuperación';

  @override
  String get refresh => 'Actualizar';

  @override
  String get retry => 'Reintentar';

  @override
  String get save => 'Guardar';

  @override
  String get sessionsAppHeading => 'Sesiones de aplicaciones';

  @override
  String get sessionsBrowserHeading => 'Sesiones del navegador';

  @override
  String get sessionsBrowserWebOnly => 'Las sesiones del navegador solo se pueden ver y cerrar en la consola web.';

  @override
  String get sessionsEmpty => 'No hay sesiones.';

  @override
  String get sessionsEnd => 'Cerrar';

  @override
  String get sessionsEndFailed => 'No se pudo cerrar la sesión.';

  @override
  String get sessionsEndThisPhone =>
      'Esto cierra la sesión de este teléfono en esta centralita. Puedes volver a iniciar sesión más tarde.';

  @override
  String sessionsLastSeen(String time) {
    return 'Última actividad: $time';
  }

  @override
  String get sessionsLoadFailed => 'No se pudieron cargar las sesiones.';

  @override
  String get sessionsOwnNote => 'Dónde tiene sesión iniciada tu cuenta ahora.';

  @override
  String get sessionsSignOutEverywhere => 'Cerrar sesión en todas partes…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Se cierran todas las sesiones de tu cuenta, también esta. Después vuelves a iniciar sesión.';

  @override
  String sessionsStartedAt(String date) {
    return 'Inicio de sesión $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Inicio de sesión $date desde $ip';
  }

  @override
  String get sessionsTitle => 'Sesiones';

  @override
  String get sessionsUnknownDevice => 'Navegador desconocido';

  @override
  String get settingsAbout => 'Acerca de';

  @override
  String get settingsAllowNotifications => 'Permitir notificaciones';

  @override
  String get settingsAppLock => 'Bloqueo de la aplicación';

  @override
  String get settingsAppLock15m => '15 minutos';

  @override
  String get settingsAppLock1m => '1 minuto';

  @override
  String get settingsAppLock30m => '30 minutos';

  @override
  String get settingsAppLock5m => '5 minutos';

  @override
  String get settingsAppLockAfter => 'Bloquear después de';

  @override
  String get settingsAppLockHint =>
      'Bloquea la apertura de la aplicación con huella, reconocimiento facial o el bloqueo de pantalla del teléfono y oculta el contenido en el selector de aplicaciones. Las llamadas entrantes y las notificaciones siguen mostrándose.';

  @override
  String get settingsAppLockImmediately => 'De inmediato';

  @override
  String get settingsAppLockUnavailable =>
      'Configura primero la huella, el reconocimiento facial o el bloqueo de pantalla en los ajustes del teléfono.';

  @override
  String get settingsAppLockedReason => 'Desbloquear NeoPBX';

  @override
  String get settingsAppLockedTitle => 'NeoPBX está bloqueado';

  @override
  String get settingsAppUnlock => 'Desbloquear';

  @override
  String get settingsAppearance => 'Apariencia';

  @override
  String get settingsCallWaiting => 'Llamada en espera';

  @override
  String get settingsCalls => 'Llamadas';

  @override
  String get settingsClose => 'Cerrar ajustes';

  @override
  String get settingsDefaultRoute => 'Salida de audio predeterminada';

  @override
  String get settingsDeviceOffline => 'Desconectado';

  @override
  String get settingsDeviceOnline => 'Conectado';

  @override
  String get settingsDevicesEmpty => 'No hay dispositivos registrados.';

  @override
  String get settingsDevicesHeading => 'Dispositivos registrados';

  @override
  String get settingsDevicesNoPermission =>
      'Solo los administradores pueden ver los dispositivos de este sistema telefónico.';

  @override
  String get settingsDiagnostics => 'Guardar diagnóstico';

  @override
  String get settingsDiagnosticsFailed => 'No se pudo guardar el archivo de diagnóstico.';

  @override
  String get settingsDiagnosticsHint => 'Escribe un archivo sin tokens, números de teléfono ni nombres.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Diagnóstico guardado en $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Si una llamada ha fallado, guarda esto justo después y envía el archivo a quien administra vuestra centralita.';

  @override
  String get settingsForwarding => 'Desvío de llamadas';

  @override
  String get settingsForwardingTitle => 'Estado y desvío';

  @override
  String get settingsGallery => 'Galería de componentes';

  @override
  String get settingsInputLevel => 'Nivel de entrada';

  @override
  String get settingsLanguage => 'Idioma';

  @override
  String get settingsLicences => 'Licencias';

  @override
  String get settingsLicencesNotices => 'Avisos de terceros';

  @override
  String get settingsLicencesPackages => 'Paquetes';

  @override
  String get settingsMoveDown => 'Bajar';

  @override
  String get settingsMoveUp => 'Subir';

  @override
  String get settingsNoiseDefault => 'Reducción de ruido por defecto';

  @override
  String get settingsNotifications => 'Notificaciones';

  @override
  String get settingsNotifyCalls => 'Llamadas entrantes';

  @override
  String get settingsNotifyFax => 'Faxes';

  @override
  String get settingsNotifyHidePreview => 'Ocultar remitente y texto del mensaje';

  @override
  String get settingsNotifyHidePreviewHint => 'Muestra solo NeoPBX y Mensaje nuevo, sin respuesta rápida.';

  @override
  String get settingsNotifyMeetings => 'Reuniones';

  @override
  String get settingsNotifyMessages => 'Mensajes';

  @override
  String get settingsNotifyMissed => 'Llamadas perdidas';

  @override
  String get settingsNotifyOngoing => 'Llamadas en curso';

  @override
  String get settingsNotifyPermissionOff => 'Las notificaciones están desactivadas en los ajustes del teléfono.';

  @override
  String get settingsNotifyVoicemail => 'Buzón de voz';

  @override
  String get settingsOpenPhoneSettings => 'Abrir ajustes del teléfono';

  @override
  String get settingsPermissionDefault => 'Aún no se ha pedido';

  @override
  String get settingsPermissionDenied => 'Bloqueado';

  @override
  String get settingsPermissionGranted => 'Permitido';

  @override
  String get settingsPhoneCallList => 'Mostrar llamadas en el historial del teléfono';

  @override
  String get settingsPhoneSystemActive => 'El teclado llama desde aquí';

  @override
  String get settingsPhoneSystemName => 'Nombre en este teléfono';

  @override
  String get settingsPhoneSystemRename => 'Cambiar nombre';

  @override
  String get settingsPhoneSystemRenameTitle => 'Cambiar nombre del sistema telefónico';

  @override
  String get settingsPlayTone => 'Reproducir el tono de llamada';

  @override
  String get settingsRemove => 'Quitar de este teléfono';

  @override
  String get settingsRemoveEmergency => 'Hay una llamada de emergencia en curso. Cuelga primero.';

  @override
  String get settingsRemoveText =>
      'La app cierra la sesión y olvida esta centralita. Puedes volver a añadirla más tarde.';

  @override
  String settingsRemoveTitle(String name) {
    return '¿Quitar $name?';
  }

  @override
  String get settingsRingTone => 'Tono de llamada';

  @override
  String get settingsRingToneSystem => 'Predeterminado del teléfono';

  @override
  String get settingsRouteBluetooth => 'Bluetooth o auriculares';

  @override
  String get settingsRouteEarpiece => 'Teléfono';

  @override
  String get settingsRouteSpeaker => 'Altavoz';

  @override
  String get settingsRunSetup => 'Volver a ejecutar la configuración';

  @override
  String get settingsSameAsPhone => 'Igual que el teléfono';

  @override
  String get settingsSecurity => 'Seguridad';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: servidor $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: versión no disponible';
  }

  @override
  String get settingsSessionsAndDevices => 'Sesiones y dispositivos';

  @override
  String get settingsSessionsThisPhone => 'Este teléfono';

  @override
  String get settingsSignInAgain => 'Volver a iniciar sesión';

  @override
  String get settingsSignOutAfterCall => 'Se cerrará la sesión cuando termine la llamada.';

  @override
  String get settingsSignOutNotDeleted =>
      'Sesión cerrada. Aún no se pudo borrar el inicio de sesión guardado de este dispositivo. NeoPBX lo volverá a intentar.';

  @override
  String get settingsSignOutPhone => 'Cerrar sesión en este teléfono';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Dejarás de recibir llamadas de $name en este teléfono hasta que vuelvas a iniciar sesión.';
  }

  @override
  String get settingsSmartPaste => 'Pegado inteligente';

  @override
  String get settingsSmartPasteHint => 'Ofrecer llamar o pegar cuando haya un número de teléfono en el portapapeles.';

  @override
  String get settingsStaySignedIn => 'Mantener la sesión';

  @override
  String get settingsStopTest => 'Detener';

  @override
  String get settingsTestMic => 'Probar el micrófono';

  @override
  String get settingsTestSpeaker => 'Reproducir un tono de prueba';

  @override
  String get settingsTitle => 'Ajustes';

  @override
  String get settingsToneBright => 'Brillante';

  @override
  String get settingsToneChord => 'Acorde';

  @override
  String get settingsToneClassic => 'Clásico';

  @override
  String get settingsToneSoft => 'Suave';

  @override
  String settingsVersion(String version) {
    return 'Versión $version';
  }

  @override
  String get settingsVibration => 'Vibración';

  @override
  String get setupAudioText => 'Di algo. La barra se mueve cuando el micrófono te escucha.';

  @override
  String get setupAudioTitle => 'Prueba el audio';

  @override
  String get setupMicAllow => 'Permitir micrófono';

  @override
  String get setupMicAllowed => 'Micrófono permitido.';

  @override
  String get setupMicText =>
      'NeoPBX necesita el micrófono para hacer y recibir llamadas. El audio solo se envía durante una llamada.';

  @override
  String get setupNotificationsAllowed => 'Notificaciones permitidas.';

  @override
  String get setupNotificationsText =>
      'NeoPBX usa notificaciones para avisarte de llamadas entrantes, mensajes y buzón de voz.';

  @override
  String get setupPlayTestSound => 'Reproducir sonido de prueba';

  @override
  String get setupSkip => 'Omitir';

  @override
  String get setupStart => 'Empezar';

  @override
  String setupStep(String current, String total) {
    return 'Paso $current de $total';
  }

  @override
  String get setupSystemText =>
      'Las llamadas del teclado salen por este sistema telefónico. Puedes añadir otro más tarde en Ajustes.';

  @override
  String get setupSystemTitle => 'Elige tu sistema telefónico';

  @override
  String get signIn => 'Iniciar sesión';

  @override
  String get signInAddressNotAllowed => 'No se puede acceder a esta centralita desde tu dirección.';

  @override
  String get signInCode => 'Código';

  @override
  String get signInCodeText =>
      'Abre tu app de autenticación y escribe los seis dígitos que muestra para esta centralita.';

  @override
  String get signInCodeTitle => 'Escribe el código';

  @override
  String get signInEnrolAccountNote =>
      'Asegúrate de confiar en esta centralita antes de continuar. Este teléfono iniciará sesión en la cuenta que creó el código.';

  @override
  String get signInEnrolCameraDenied =>
      'Permite el acceso a la cámara en los ajustes del teléfono para escanear un código QR o importa un archivo de configuración.';

  @override
  String get signInEnrolCameraUnavailable =>
      'No hay ninguna cámara disponible en este dispositivo. Importa un archivo de configuración en su lugar.';

  @override
  String get signInEnrolConfirm => 'Iniciar sesión en esta centralita';

  @override
  String get signInEnrolExpired =>
      'Este código de configuración caducó o ya se usó. Crea uno nuevo en la consola web e inténtalo de nuevo.';

  @override
  String get signInEnrolInvalid => 'Ese código o archivo de configuración no es válido.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Este teléfono ya tiene a $account en esta centralita. Continuar reemplaza ese inicio de sesión.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Centralita: $host';
  }

  @override
  String get signInEnrolTitle => 'Confirmar configuración';

  @override
  String get signInErrorUnknown => 'Algo salió mal. Inténtalo de nuevo.';

  @override
  String get signInImportFile => 'Importar archivo de configuración';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Cuenta: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Este código no funciona. Pide uno nuevo a quien te lo dio.';

  @override
  String get signInInviteNeedsBrowser =>
      'Esta centralita pide un segundo factor que esta app no puede configurar. Abre el enlace en un navegador para elegir tu contraseña y luego inicia sesión aquí.';

  @override
  String get signInInviteNote =>
      'Continúa solo si eres tú y confías en esta centralita. Después eliges cómo inicias sesión.';

  @override
  String get signInInviteTitle => 'Tu invitación';

  @override
  String get signInMustEnrol =>
      'Tu centralita pide primero un segundo factor. Configúralo en la consola web y luego inicia sesión aquí.';

  @override
  String get signInNoKeyring =>
      'Este ordenador no tiene un llavero para guardar tu inicio de sesión de forma segura. Configura GNOME Keyring o KWallet y vuelve a intentarlo.';

  @override
  String get signInNoMethods => 'Esta centralita no ofrece ningún método para iniciar sesión en esta app.';

  @override
  String get signInOtherAddress => 'Usar otra dirección';

  @override
  String get signInPasskey => 'Iniciar sesión con una llave de acceso';

  @override
  String get signInPasskeyFailed => 'El inicio de sesión con la llave de acceso no funcionó.';

  @override
  String get signInPasskeyNone => 'No se encontró ninguna llave de acceso para esta centralita en este teléfono.';

  @override
  String signInPresetServer(String host) {
    return 'Tu administrador fijó este servidor: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Iniciar sesión con $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'El inicio de sesión con $name no terminó.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Esta centralita aún no puede iniciar la sesión de la app con $name. Inicia sesión con tu contraseña o pregunta a tu administrador.';
  }

  @override
  String get signInRecoverySaved => 'Ya los guardé';

  @override
  String get signInRecoveryText =>
      'Cada código te permite iniciar sesión una vez si pierdes este teléfono. Guárdalos en un lugar seguro. Solo los ves ahora.';

  @override
  String get signInRecoveryTitle => 'Guarda tus códigos de recuperación';

  @override
  String get signInScanQr => 'Escanear código QR';

  @override
  String get signInSessionAfterCall => 'Tu sesión ha terminado. Vuelve a iniciar sesión después de esta llamada.';

  @override
  String get signInSessionEnded => 'Tu sesión terminó en el servidor, así que debes iniciar sesión de nuevo.';

  @override
  String get signInSessionMigrated => 'Esta app actualizó el inicio de sesión, así que debes iniciar sesión de nuevo.';

  @override
  String get signInSessionNotSaved =>
      'No se pudo guardar el nuevo inicio de sesión en este dispositivo. Desbloquea el dispositivo o su llavero, revisa su almacenamiento y vuelve a iniciar sesión.';

  @override
  String get signInSessionReused =>
      'Se usó una copia anterior de este inicio de sesión, así que se cerró por seguridad. Vuelve a iniciar sesión y revisa en Sesiones si hay dispositivos que no conoces.';

  @override
  String get signInSessionUnknown => 'Esta centralita ya no reconoce este inicio de sesión. Vuelve a iniciar sesión.';

  @override
  String get signInSetupNewPassword => 'Contraseña nueva';

  @override
  String get signInSetupPasskey => 'Usar una llave de acceso en este teléfono';

  @override
  String get signInSetupPasswordMismatch => 'Las dos contraseñas no coinciden.';

  @override
  String get signInSetupRepeatPassword => 'Repite la contraseña';

  @override
  String get signInSetupSavePassword => 'Guardar contraseña';

  @override
  String get signInSetupText =>
      'A partir de ahora inicias sesión con esto. Nadie más lo sabrá, tampoco tu administrador.';

  @override
  String get signInSetupTitle => 'Elige cómo inicias sesión';

  @override
  String signInTitle(String name) {
    return 'Iniciar sesión en $name';
  }

  @override
  String get signInUseAppCode => 'Usar el código de la app';

  @override
  String get signInUseRecovery => 'Usar un código de recuperación';

  @override
  String get signOut => 'Cerrar sesión';

  @override
  String get speaker => 'Altavoz';

  @override
  String get speechMakeTranscript => 'Transcribir';

  @override
  String get speechMakeTranscriptAgain => 'Transcribir de nuevo';

  @override
  String get speechSummaryPending => 'Se está escribiendo el resumen.';

  @override
  String get speechSummaryTitle => 'Resumen';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Sin transcripción: $reason';
  }

  @override
  String get speechTranscriptPending => 'Se está haciendo la transcripción.';

  @override
  String get speechTranscriptSilent => 'Nadie habló en ella.';

  @override
  String get speechTranscriptTitle => 'Transcripción';

  @override
  String get statusActive => 'Activa';

  @override
  String get statusAvailable => 'Disponible';

  @override
  String get statusAvailableDetail => 'Las llamadas suenan en todos tus dispositivos';

  @override
  String get statusAway => 'Ausente';

  @override
  String get statusAwayDetail => 'Las llamadas siguen sonando, el equipo ve que estás ausente';

  @override
  String statusChange(String status) {
    return 'Tu estado: $status. Cambiar estado';
  }

  @override
  String get statusClear => 'Borrar estado';

  @override
  String get statusCustomTime => 'Elegir una hora';

  @override
  String get statusDnd => 'No molestar';

  @override
  String get statusDndDetail => 'Las llamadas van al buzón de voz';

  @override
  String get statusDuration1h => '1 hora';

  @override
  String get statusDuration2h => '2 horas';

  @override
  String get statusDuration30m => '30 minutos';

  @override
  String get statusDuration4h => '4 horas';

  @override
  String get statusDuration8h => '8 horas';

  @override
  String get statusNoRingDetail => 'Las llamadas no suenan en tus dispositivos';

  @override
  String get statusRevertTo => 'Luego volver a';

  @override
  String get statusSave => 'Guardar';

  @override
  String get statusTitle => 'Tu estado';

  @override
  String statusUntilShort(String time) {
    return 'hasta $time';
  }

  @override
  String get stayChannel => 'Conexión';

  @override
  String get stayConnecting => 'Conectando';

  @override
  String stayMissed(String time) {
    return 'NeoPBX estaba detenido. Las llamadas no han sonado desde $time.';
  }

  @override
  String get stayOffline => 'Las llamadas no suenan ahora';

  @override
  String get stayOpenAgain => 'Abre NeoPBX para volver a conectar.';

  @override
  String get stayReady => 'Listo para llamadas';

  @override
  String get staySetting => 'Seguir conectado para las llamadas';

  @override
  String get staySettingText =>
      'Esta aplicación no tiene servicio push, así que sigue conectada para sonar aunque esté cerrada. Eso gasta batería.';

  @override
  String staySystemsAway(String names) {
    return 'Sin conexión con $names';
  }

  @override
  String get stepUpCode => 'Código de tu app';

  @override
  String get stepUpCodeHint => 'O uno de tus códigos de recuperación.';

  @override
  String get stepUpCodeRequired => 'Introduce el código.';

  @override
  String get stepUpConfirm => 'Confirmar';

  @override
  String get stepUpFailed => 'La contraseña o el código no son correctos.';

  @override
  String get stepUpMessage => 'Este cambio necesita de nuevo tu contraseña.';

  @override
  String get stepUpPasskey => 'Usar una llave de acceso';

  @override
  String get stepUpPasskeyFailed => 'No funcionó. Una llave de seguridad sin PIN también necesita su contraseña.';

  @override
  String get stepUpPassword => 'Tu contraseña';

  @override
  String get stepUpPasswordRequired => 'Introduce tu contraseña.';

  @override
  String stepUpProvider(String name) {
    return 'Confirma en $name que eres tú. Se abre en tu navegador y después vuelves a la app.';
  }

  @override
  String get stepUpProviderContinue => 'Continuar';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Ningún navegador de este dispositivo pudo abrir $name. Instala o activa un navegador y vuelve a intentarlo.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name confirmó que eres tú, pero no indicó cuándo iniciaste sesión, así que NeoPBX no puede aceptarlo. Un administrador tiene que hacer que $name envíe la hora de inicio de sesión.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name no te pidió que volvieras a iniciar sesión, así que no pudo confirmar que eres tú. Cierra la sesión en $name, vuelve a iniciarla allí e inténtalo otra vez.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Iniciaste sesión en $name como otra persona. Inicia sesión allí con tu cuenta e inténtalo de nuevo.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name no confirmó que eres tú. El inicio de sesión allí se canceló o se rechazó.';
  }

  @override
  String get stepUpProviderSignedOut =>
      'Se cerró tu sesión mientras tanto. Vuelve a iniciar sesión y haz el cambio otra vez.';

  @override
  String get stepUpProviderTooLate => 'La confirmación tardó demasiado. Inténtalo de nuevo.';

  @override
  String stepUpProviderUnavailable(String name) {
    return 'No se puede contactar con $name ahora mismo. Inténtalo de nuevo en un momento.';
  }

  @override
  String get stepUpTitle => 'Confirma que eres tú';

  @override
  String get stop => 'Detener';

  @override
  String get systemsAdd => 'Añadir una centralita';

  @override
  String systemsDetail(String name, String number) {
    return '$name, extensión $number';
  }

  @override
  String get systemsHeading => 'Centralitas';

  @override
  String get systemsSignedOut => 'Sesión cerrada';

  @override
  String get systemsTitle => 'Centralita';

  @override
  String get tabsChat => 'Chat';

  @override
  String get tabsContacts => 'Contactos';

  @override
  String get tabsFax => 'Fax';

  @override
  String get tabsRecent => 'Recientes';

  @override
  String tabsRecentCount(String count) {
    return 'Recientes ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Recientes, $count perdidas';
  }

  @override
  String get tabsTeam => 'Equipo';

  @override
  String get tabsVoicemail => 'Buzón de voz';

  @override
  String get teamAllDepartments => 'Todos los departamentos';

  @override
  String get teamChatAction => 'Chat';

  @override
  String get teamDepartment => 'Departamento';

  @override
  String get teamEmptyText => 'Aquí aparecen tus compañeros y su estado.';

  @override
  String get teamEmptyTitle => 'No hay compañeros que mostrar';

  @override
  String get teamEveryone => 'Todos';

  @override
  String teamExtensionLine(String number) {
    return 'Extensión $number';
  }

  @override
  String get teamFavourite => 'Favorito';

  @override
  String get teamFavouriteFailed => 'No se pudo guardar el favorito. Inténtalo de nuevo.';

  @override
  String get teamFavourites => 'Favoritos';

  @override
  String get teamFavouritesOnly => 'Mostrar solo favoritos';

  @override
  String get teamLoadFailed => 'No se pudieron cargar los compañeros.';

  @override
  String get teamNobodyMatches => 'Nadie del equipo coincide.';

  @override
  String get teamNumbers => 'Números';

  @override
  String get teamPresenceOffline => 'Sin conexión';

  @override
  String get teamPresenceOnCall => 'En una llamada';

  @override
  String get teamPresenceOnHold => 'En espera';

  @override
  String get teamPresenceRinging => 'Sonando';

  @override
  String get teamQueueBreak => 'En pausa';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, nadie en espera';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count en espera';
  }

  @override
  String get teamSearch => 'Buscar en el equipo';

  @override
  String get teamStatusCustom1 => 'Comida';

  @override
  String get teamStatusCustom2 => 'Viaje de trabajo';

  @override
  String get teamStatusNote => 'Estado';

  @override
  String get themeDark => 'Oscuro';

  @override
  String get themeLight => 'Claro';

  @override
  String get today => 'Hoy';

  @override
  String get undo => 'Deshacer';

  @override
  String get updateAllow => 'Android pregunta una vez si NeoPBX puede instalar sus propias actualizaciones.';

  @override
  String get updateAllowButton => 'Permitir';

  @override
  String get updateBlocked => 'Este teléfono no permite la actualización. Pregunta a tu administrador.';

  @override
  String get updateBusy => 'No durante una llamada ni mientras se envía un fax. Inténtalo después.';

  @override
  String get updateByAdmin => 'Tu administrador actualiza esta aplicación.';

  @override
  String updateDeveloper(String version) {
    return 'Android no aceptó la versión $version: Google aún no conoce a su desarrollador. Las opciones de desarrollador del teléfono pueden permitir estas aplicaciones.';
  }

  @override
  String get updateInstall => 'Actualizar';

  @override
  String get updateInstallText =>
      'NeoPBX se cierra un momento. Las llamadas vuelven a sonar enseguida, también antes de que la abras.';

  @override
  String get updateLook => 'Buscar actualizaciones';

  @override
  String get updateLooking => 'Buscando actualizaciones…';

  @override
  String get updateNetwork =>
      'Android no pudo comprobar la actualización. Conecta el teléfono a internet e inténtalo de nuevo.';

  @override
  String get updateNoPackage => 'La nueva versión no tiene un paquete para este dispositivo.';

  @override
  String get updateNoSpace => 'No hay espacio suficiente en este teléfono para la actualización.';

  @override
  String get updateOtherApp => 'La aplicación que instaló NeoPBX también la actualiza.';

  @override
  String get updateOwnBuild => 'Esta copia no la hizo NeoPBX, así que no recibe sus actualizaciones.';

  @override
  String updateReady(String version) {
    return 'La versión $version está lista.';
  }

  @override
  String get updateTitle => 'Actualizaciones';

  @override
  String get updateUpToDate => 'NeoPBX está al día.';

  @override
  String updateWaitsWifi(String version) {
    return 'Ya está la versión $version. Se descarga cuando el teléfono esté en una red Wi-Fi.';
  }

  @override
  String get updateWifiOnly => 'Descargar solo por Wi-Fi';

  @override
  String get username => 'Nombre de usuario';

  @override
  String get voicemailAccessDenied => 'No tienes permiso para ver o cambiar este buzón.';

  @override
  String get voicemailActionFailed => 'No ha funcionado. Inténtalo de nuevo.';

  @override
  String get voicemailActiveGreeting => 'Saludo activo';

  @override
  String get voicemailAudioFailed => 'No se pudo reproducir la grabación. Inténtalo de nuevo.';

  @override
  String get voicemailAudioOutput => 'Salida de audio';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Salida de audio: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Desactivado: quien llama no puede dejar mensajes';

  @override
  String get voicemailBoxPicker => 'Buzón';

  @override
  String get voicemailCallBack => 'Devolver la llamada';

  @override
  String get voicemailChatUnavailable => 'No se pudo abrir el chat con esta persona.';

  @override
  String get voicemailColCaller => 'Llamante';

  @override
  String get voicemailColLength => 'Duración';

  @override
  String get voicemailColReceived => 'Recibido';

  @override
  String get voicemailDelete => 'Eliminar mensaje';

  @override
  String get voicemailDeletedDone => 'Se ha eliminado el mensaje.';

  @override
  String get voicemailDeliveryAttach => 'Un correo con la grabación';

  @override
  String get voicemailDeliveryAttachDelete => 'Un correo con la grabación y después eliminarla';

  @override
  String get voicemailDeliveryNone => 'Sin correo';

  @override
  String get voicemailDeliveryNotify => 'Un correo con un enlace';

  @override
  String get voicemailEarpiece => 'Auricular';

  @override
  String get voicemailEmptyFiltered => 'Ningún mensaje coincide con el filtro.';

  @override
  String get voicemailEmptyText => 'Aquí aparecen los mensajes para ti y los buzones que puedes escuchar.';

  @override
  String get voicemailEmptyTitle => 'No hay mensajes';

  @override
  String get voicemailFilterAll => 'Todos';

  @override
  String get voicemailFilterHeard => 'Escuchados';

  @override
  String get voicemailFilterNew => 'Nuevos';

  @override
  String get voicemailForward => 'Reenviar';

  @override
  String get voicemailForwardHint => 'El buzón recibe una copia; este conserva el mensaje.';

  @override
  String get voicemailForwardPick => 'Elige un buzón';

  @override
  String get voicemailForwardTitle => 'Reenviar el mensaje';

  @override
  String voicemailForwardedDone(String box) {
    return 'Se ha enviado una copia a $box.';
  }

  @override
  String get voicemailGreetingBusy => 'En una llamada';

  @override
  String get voicemailGreetingBusyHint => 'Suena mientras estás en otra llamada.';

  @override
  String get voicemailGreetingByPhone => 'Grabado por teléfono';

  @override
  String get voicemailGreetingDefault => 'Locución predeterminada';

  @override
  String get voicemailGreetingDelete => 'Eliminar saludo';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return '¿Eliminar el saludo $greeting? Volverá a sonar la locución predeterminada.';
  }

  @override
  String get voicemailGreetingDeleteTitle => '¿Eliminar este saludo?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'Se ha eliminado el saludo $greeting.';
  }

  @override
  String get voicemailGreetingName => 'Tu nombre';

  @override
  String get voicemailGreetingNameHint => 'Se dice en la locución predeterminada en lugar del número.';

  @override
  String get voicemailGreetingRecordedState => 'Grabado';

  @override
  String get voicemailGreetingTemporary => 'Temporal';

  @override
  String get voicemailGreetingTemporaryHint =>
      'Suena en lugar de los demás mientras está activado, por ejemplo en vacaciones.';

  @override
  String get voicemailGreetingUnavailable => 'No disponible';

  @override
  String get voicemailGreetingUnavailableHint => 'Suena cuando nadie contesta o no hay ningún teléfono conectado.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'Se ha guardado el saludo $greeting.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Subido';

  @override
  String get voicemailGreetingsFailed => 'No se han podido cargar los saludos.';

  @override
  String get voicemailGroupAdmin => 'Buzón';

  @override
  String get voicemailGroupMenu => 'Menú de acceso';

  @override
  String get voicemailGroupMenuDesc => 'Marca *97 en un teléfono o llama desde fuera e introduce el buzón y su PIN.';

  @override
  String get voicemailGroupTemporary => 'Saludo temporal';

  @override
  String get voicemailHeadphones => 'Auriculares';

  @override
  String get voicemailLanguageDe => 'Alemán';

  @override
  String get voicemailLanguageDefault => 'Como el departamento';

  @override
  String get voicemailLanguageEn => 'Inglés';

  @override
  String get voicemailListFailed => 'No se han podido cargar los mensajes.';

  @override
  String get voicemailListen => 'Escuchar';

  @override
  String get voicemailLoadFailed => 'No se han podido cargar tus buzones.';

  @override
  String get voicemailLoadMore => 'Mostrar más';

  @override
  String get voicemailLockedUntil => 'Bloqueado tras PIN incorrectos hasta';

  @override
  String get voicemailMailAddressInvalid => 'Introduce una dirección de correo válida o déjala vacía.';

  @override
  String get voicemailMarkHeard => 'Marcar como escuchado';

  @override
  String get voicemailMarkNew => 'Marcar como nuevo';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX necesita el micrófono para grabar un saludo. Activa el micrófono para NeoPBX en los ajustes del teléfono e inténtalo de nuevo.';

  @override
  String voicemailNewCount(String count) {
    return '$count nuevas';
  }

  @override
  String get voicemailNoBox => 'Tu cuenta no tiene extensión, así que no tiene buzón.';

  @override
  String get voicemailNoForwardTargets => 'No hay otro buzón disponible para reenviar.';

  @override
  String get voicemailPause => 'Pausar';

  @override
  String get voicemailPinAgain => 'El mismo PIN otra vez';

  @override
  String get voicemailPinChange => 'Cambiar PIN…';

  @override
  String get voicemailPinChoose => 'Elegir un PIN…';

  @override
  String get voicemailPinInvalid => 'Introduce entre 4 y 12 dígitos.';

  @override
  String get voicemailPinMismatch => 'Los dos PIN no son iguales.';

  @override
  String get voicemailPinNew => 'PIN nuevo';

  @override
  String get voicemailPinRules =>
      'Solo dígitos, al menos cuatro. Se rechazan los dígitos repetidos, las secuencias como 1234 y el número de la extensión.';

  @override
  String get voicemailPinSave => 'Guardar PIN';

  @override
  String get voicemailPinSaved => 'Se ha guardado el PIN.';

  @override
  String get voicemailPinSetHelp => 'El buzón tiene un PIN.';

  @override
  String get voicemailPinUnsetHelp => 'Sin PIN, el buzón solo se abre desde sus propios teléfonos.';

  @override
  String get voicemailPlay => 'Reproducir';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Velocidad de reproducción: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Grabar de nuevo';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'Grabar $greeting';
  }

  @override
  String get voicemailRecording => 'Grabando';

  @override
  String get voicemailScrubPosition => 'Posición en el mensaje';

  @override
  String get voicemailSelectMessage => 'Selecciona un mensaje para escucharlo y leer la transcripción.';

  @override
  String get voicemailSetDelivery => 'Correo sobre mensajes nuevos';

  @override
  String get voicemailSetDeliveryHelp => 'Va a la dirección de abajo o, si no hay, a la de la cuenta.';

  @override
  String get voicemailSetEnabled => 'Quien llama puede dejar mensajes';

  @override
  String get voicemailSetEnabledHelp => 'Desactivado: nadie llega al buzón y la luz de mensajes queda apagada.';

  @override
  String get voicemailSetLanguage => 'Idioma de las locuciones';

  @override
  String get voicemailSetLanguageHelp => 'Lo que oyen quienes llaman y el menú de acceso.';

  @override
  String get voicemailSetLocked => 'Bloqueo';

  @override
  String get voicemailSetMailAddress => 'Dirección de correo';

  @override
  String get voicemailSetMailAddressHelp => 'Vacía: la dirección de tu cuenta.';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => 'Decir quién llamó antes de un mensaje';

  @override
  String get voicemailSetPlayReceivedAt => 'Decir cuándo llegó un mensaje';

  @override
  String get voicemailSetSkipPin => 'Sin PIN desde mis propios teléfonos';

  @override
  String get voicemailSetSkipPinHelp => '*97 en uno de tus dispositivos abre el buzón al momento.';

  @override
  String get voicemailSetTakeUnanswered => 'Atender las llamadas que nadie contesta';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Cuando ninguna regla de desvío toma una llamada sin respuesta, ocupada o sin teléfono, termina aquí.';

  @override
  String get voicemailSetTemporary => 'Reproducir el saludo temporal';

  @override
  String get voicemailSetTemporaryHelp => 'Quien llama lo oye en lugar de los otros saludos.';

  @override
  String get voicemailSetTemporaryMissing => 'Primero graba o sube un saludo temporal.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'Los ajustes del buzón han cambiado mientras tanto. Ahora se muestra lo vigente; vuelve a hacer tu cambio.';

  @override
  String get voicemailSettingsSaved => 'Ajustes del buzón guardados.';

  @override
  String get voicemailStateHeard => 'Escuchado';

  @override
  String get voicemailStateNew => 'Nuevo';

  @override
  String get voicemailTabGreetings => 'Saludos';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Buzón de voz, $count nuevas';
  }

  @override
  String get voicemailTabSettings => 'Ajustes';

  @override
  String get voicemailUnknownCaller => 'Llamante desconocido';

  @override
  String get voicemailUnlock => 'Terminar el bloqueo';

  @override
  String get voicemailUnlocked => 'El bloqueo ha terminado.';

  @override
  String get yesterday => 'Ayer';
}
