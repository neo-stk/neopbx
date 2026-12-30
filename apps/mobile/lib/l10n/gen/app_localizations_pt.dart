// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Portuguese (`pt`).
class AppLocalizationsPt extends AppLocalizations {
  AppLocalizationsPt([String locale = 'pt']) : super(locale);

  @override
  String get addAddress => 'Endereço';

  @override
  String get addChecking => 'A verificar o endereço';

  @override
  String get addErrorAppTooOld => 'Esta app é demasiado antiga para a central. Atualiza a app e tenta novamente.';

  @override
  String get addErrorCertificate => 'O certificado deste endereço não é válido, por isso a app não se liga.';

  @override
  String get addErrorEmpty => 'Escreve primeiro o endereço.';

  @override
  String get addErrorHttp => 'A app só se liga por https.';

  @override
  String get addErrorInvalid => 'Isto não é um endereço. Escreve-o como pbx.example.com.';

  @override
  String get addErrorNetwork => 'Não é possível chegar ao endereço. Verifica-o e verifica a ligação.';

  @override
  String get addErrorNotNeopbx => 'Nenhum NeoPBX responde neste endereço.';

  @override
  String get addErrorServerTooOld =>
      'Esta central é demasiado antiga para a app. Pede ao administrador para a atualizar.';

  @override
  String get addText => 'Escreve o endereço da tua central telefónica. O teu administrador pode dizer-te qual é.';

  @override
  String get answer => 'Atender';

  @override
  String get askFirst => 'Perguntar primeiro';

  @override
  String get audio => 'Áudio';

  @override
  String get backToCall => 'Voltar à chamada';

  @override
  String get barSettings => 'Definições';

  @override
  String barSystem(String name) {
    return 'Central telefónica: $name. Mudar';
  }

  @override
  String get call => 'Ligar';

  @override
  String get callActionNotSent => 'A ação falhou. Não é possível contactar o servidor.';

  @override
  String callAddBusy(String name) {
    return '$name está ocupado';
  }

  @override
  String callAddDeclined(String name) {
    return '$name recusou';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name não atendeu';
  }

  @override
  String get callAddNow => 'Adicionar à chamada';

  @override
  String get callAddPerson => 'Adicionar pessoa';

  @override
  String callAddRinging(String name) {
    return 'Tocando em $name…';
  }

  @override
  String get callAddTitle => 'Adicionar uma pessoa à chamada';

  @override
  String callAddUnavailable(String name) {
    return 'Não foi possível contactar $name';
  }

  @override
  String callAnd(String first, String second) {
    return '$first e $second';
  }

  @override
  String get callControls => 'Controles da chamada';

  @override
  String callDoorCamera(String name) {
    return 'Câmara de $name';
  }

  @override
  String get callDoorNotOpened => 'Não foi possível abrir a porta. Tente de novo.';

  @override
  String get callDoorOpen => 'Abrir a porta';

  @override
  String get callDoorOpened => 'Porta aberta';

  @override
  String callElsewhereOnDevice(String device) {
    return 'Em uma chamada no seu $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'Não foi possível assumir a chamada. Ela continua em $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Atender aqui';

  @override
  String get callElsewhereTaking => 'Assumindo a chamada…';

  @override
  String get callEmergencyMayNotBeOut =>
      'A chamada de emergência pode não ter saído. Usa outro telefone se puderes. Ainda a tentar.';

  @override
  String get callEmergencyNotPlaced => 'A chamada de emergência não saiu. Use outro telefone.';

  @override
  String get callEmergencyOpen => 'Abrir discador do telefone';

  @override
  String get callEmergencyText =>
      'Números de emergência são sempre chamados pelo discador do telefone, nunca pelo NeoPBX.';

  @override
  String get callEmergencyThroughPbx =>
      'Este dispositivo não tem marcador telefónico, por isso a chamada de emergência passa pelo NeoPBX.';

  @override
  String get callEmergencyTitle => 'Chamada de emergência';

  @override
  String get callEmergencyUsePhone => 'A chamada de emergência ainda não saiu. Usa outro telefone se puderes.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'À espera da ligação à rede, faltam $seconds s';
  }

  @override
  String get callEndAnsweredElsewhere => 'Atendida noutro dispositivo.';

  @override
  String get callEndBusy => 'A linha estava ocupada.';

  @override
  String get callEndDeclined => 'A chamada foi recusada.';

  @override
  String get callEndFailed => 'A chamada falhou.';

  @override
  String get callEndLocal => 'Terminou a chamada.';

  @override
  String get callEndMicrophone => 'A chamada precisa de um microfone.';

  @override
  String get callEndMoved => 'Passada para outro dispositivo';

  @override
  String get callEndNetwork => 'A ligação perdeu-se.';

  @override
  String get callEndNoAnswer => 'Ninguém atendeu.';

  @override
  String get callEndNotFound => 'Este número não existe.';

  @override
  String get callEndRemote => 'A outra parte desligou.';

  @override
  String get callEndTransferred => 'A chamada foi transferida.';

  @override
  String get callEndUnavailable => 'Não foi possível contactar ninguém.';

  @override
  String get callErrorDeviceLimit =>
      'Você já usa todos os dispositivos permitidos. Remova um em Seus dispositivos, nas configurações.';

  @override
  String get callErrorNetwork => 'Não é possível contactar o servidor.';

  @override
  String get callErrorNoExtension => 'A sua conta ainda não tem extensão. Peça uma a um administrador.';

  @override
  String get callErrorRegistrationRefused => 'O sistema telefónico recusou o início de sessão.';

  @override
  String get callErrorSignedOut => 'A sua sessão terminou. Inicie sessão de novo para receber chamadas.';

  @override
  String callFaxIn(String box) {
    return 'Fax recebido, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Fax enviado, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Página $page';
  }

  @override
  String get callFaxTaken => 'O fax vai para sua caixa de fax.';

  @override
  String get callFindColleague => 'Procurar um colega';

  @override
  String get callHandOver => 'Passar';

  @override
  String callHandOverTo(String name, String target) {
    return 'Passar $name para $target';
  }

  @override
  String get callHangUp => 'Desligar';

  @override
  String get callHangupDropped =>
      'Desligaste aqui, mas o fim da chamada não chegou ao servidor: a outra pessoa pode continuar em linha.';

  @override
  String get callHangupNotSent =>
      'Desligaste aqui, mas a outra pessoa pode continuar em linha. O fim da chamada é enviado assim que o servidor voltar.';

  @override
  String get callHangupSent => 'O fim da chamada chegou ao servidor.';

  @override
  String get callHereNow => 'Esta chamada está agora aqui';

  @override
  String get callHoldAnswer => 'Pôr em espera e atender';

  @override
  String callIncomingFrom(String name) {
    return 'Chamada recebida de $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'A entrar em $line';
  }

  @override
  String get callJoin => 'Juntar';

  @override
  String get callKeyOffOnHold => 'Funciona quando retomar a chamada';

  @override
  String get callKeyOffReconnecting => 'Volta a funcionar quando a chamada voltar';

  @override
  String get callKeyOffTwoCalls => 'Funciona com uma chamada: junte ou termine a outra primeiro';

  @override
  String get callKeyOffUntilAnswered => 'Funciona quando a chamada for atendida';

  @override
  String get callKeyUnconfirmed => 'A outra parte pode não ter recebido o que digitou no teclado.';

  @override
  String callMicChanged(String name) {
    return 'Microfone alterado para $name';
  }

  @override
  String get callMicChangedUnnamed => 'Microfone alterado para o predefinido do computador';

  @override
  String get callMicMissing => 'O seu microfone está desligado: o outro lado não o ouve.';

  @override
  String get callMicOpen => 'Abrir as definições do telefone';

  @override
  String get callMicText =>
      'O NeoPBX precisa do microfone para fazer e atender chamadas. Ativa Microfone para o NeoPBX nas definições do telefone e volta.';

  @override
  String get callMicTitle => 'Permitir o microfone';

  @override
  String get callMicTurnOn => 'Ligar o microfone';

  @override
  String get callMove => 'Mover esta chamada';

  @override
  String get callMoveBack => 'Trazer de volta para este telefone';

  @override
  String get callMoveCall => 'Mover chamada';

  @override
  String callMoveDone(String device) {
    return 'A chamada passou para $device.';
  }

  @override
  String get callMoveFailed => 'A chamada não pôde mudar de dispositivo. Ela continua aqui.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device está ocupado. A chamada continua aqui.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device recusou. A chamada continua aqui.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device não atendeu. A chamada continua aqui.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Ninguém pressionou 1 em $device. A chamada continua aqui.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device não pode ser alcançado. A chamada continua aqui.';
  }

  @override
  String get callMoveMobile => 'Meu celular';

  @override
  String get callMoveNone => 'Nenhum dos seus outros dispositivos está conectado.';

  @override
  String callMoveRinging(String device) {
    return 'Tocando em $device…';
  }

  @override
  String get callNoise => 'Supressão de ruído';

  @override
  String callNowOn(String device) {
    return 'Agora em $device';
  }

  @override
  String callOnHold(String time) {
    return 'Em espera $time';
  }

  @override
  String get callPermAllow => 'Permitir';

  @override
  String get callPermBluetoothReason =>
      'O NeoPBX precisa de acesso ao Bluetooth para encaminhar chamadas para o seu fone.';

  @override
  String get callPermMicReason => 'O NeoPBX precisa do microfone para que a outra pessoa possa ouvir você.';

  @override
  String get callPermNotificationsReason =>
      'O NeoPBX precisa de notificações para mostrar chamadas recebidas com a tela bloqueada.';

  @override
  String get callQualityFair => 'Ligação razoável';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Ligação fraca';

  @override
  String get callQualityReasonJitter => 'atraso irregular (jitter)';

  @override
  String get callQualityReasonLatency => 'atraso longo';

  @override
  String get callQualityReasonNoAudio => 'não chega áudio';

  @override
  String get callQualityReasonPacketLoss => 'muita perda de pacotes';

  @override
  String callReconnecting(String seconds) {
    return 'A ligar de novo, $seconds s';
  }

  @override
  String get callReply => 'Responder com uma mensagem';

  @override
  String get callReplyBusy => 'Estou noutra chamada. Deixa uma mensagem, por favor.';

  @override
  String get callReplyChat => 'Podes enviar-me uma mensagem no chat?';

  @override
  String get callReplyLater => 'Ligo-te daqui a uns minutos.';

  @override
  String get callReplyOwn => 'Ou escreve a tua própria';

  @override
  String get callReplySend => 'Enviar e recusar';

  @override
  String callReplyTitle(String name) {
    return 'Responder a $name';
  }

  @override
  String get callResume => 'Retomar';

  @override
  String get callRouteCar => 'Áudio do carro';

  @override
  String get callRouteWired => 'Fone com fio';

  @override
  String get callSecondCall => 'Segunda chamada';

  @override
  String get callSendNow => 'Transferir agora';

  @override
  String get callSendVoicemail => 'Enviar para o correio de voz';

  @override
  String get callStateConnecting => 'A ligar';

  @override
  String get callStateDialing => 'A chamar';

  @override
  String get callStateRemoteHeld => 'Em espera pela outra parte';

  @override
  String get callStateRingingOut => 'A tocar';

  @override
  String get callSwap => 'Alternar';

  @override
  String get callSystemInCall => 'Em chamada';

  @override
  String get callSystemIncoming => 'Chamada recebida';

  @override
  String get callSystemIncomingVideo => 'Videochamada recebida';

  @override
  String get callSystemMuted => 'Sem som';

  @override
  String get callSystemOnHold => 'Em espera';

  @override
  String get callSystemOnHoldMuted => 'Em espera, sem som';

  @override
  String get callTakeFax => 'Receber como fax';

  @override
  String get callTonesSent => 'Tons enviados';

  @override
  String get callTransfer => 'Transferir';

  @override
  String callTransferDone(String name, String target) {
    return '$name agora está com $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'Transferindo $name para $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Transferir $name';
  }

  @override
  String get callVideo => 'Vídeo';

  @override
  String get callWeak => 'Ligação fraca';

  @override
  String get callWeakDelay => 'Conexão fraca: sua voz chega atrasada';

  @override
  String get callWeakNote => 'Ligação fraca: a tua rede está a perder áudio';

  @override
  String callWith(String name) {
    return 'Chamada com $name';
  }

  @override
  String get cancel => 'Cancelar';

  @override
  String get carAddPerson => 'Adicionar alguém';

  @override
  String get carAddTo => 'Adicionar à chamada';

  @override
  String get carAnswer => 'Atender';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Livre';

  @override
  String get carAway => 'Ausente';

  @override
  String get carCall => 'Ligar';

  @override
  String get carCallBack => 'Ligar de volta';

  @override
  String carCalledLine(String line) {
    return 'Ligou para $line';
  }

  @override
  String get carCalling => 'A ligar';

  @override
  String get carContacts => 'Contactos';

  @override
  String get carDecline => 'Recusar';

  @override
  String get carDelete => 'Eliminar';

  @override
  String get carDiscordChannels => 'Canais do Discord';

  @override
  String get carDoNotDisturb => 'Não incomodar';

  @override
  String get carEmptyRoom => 'Ninguém na sala';

  @override
  String get carFavourites => 'Favoritos';

  @override
  String get carHangUp => 'Desligar';

  @override
  String carHeldCall(String name) {
    return '$name, em espera';
  }

  @override
  String get carHold => 'Pôr em espera';

  @override
  String get carInUse => 'Em uso';

  @override
  String get carIncoming => 'Recebidas';

  @override
  String get carIncomingCall => 'Chamada recebida';

  @override
  String get carLockedText => 'Desbloqueia o NeoPBX quando estiveres estacionado.';

  @override
  String get carLockedTitle => 'O NeoPBX está bloqueado';

  @override
  String get carLoggedIn => 'Ligado';

  @override
  String get carLoggedOut => 'Desligado';

  @override
  String get carMarkHeard => 'Marcar como ouvida';

  @override
  String get carMarkNew => 'Marcar como nova';

  @override
  String get carMeetingLocked => 'Bloqueada';

  @override
  String get carMeetings => 'Reuniões e salas';

  @override
  String get carMicrophoneText =>
      'O NeoPBX não pode usar o microfone. Permite-o nas definições quando estiveres estacionado.';

  @override
  String get carMissed => 'Perdidas';

  @override
  String get carMore => 'Mais';

  @override
  String get carMute => 'Silenciar';

  @override
  String get carMuted => 'Sem som';

  @override
  String get carNeedsPin => 'Precisa de um PIN';

  @override
  String get carNewMessage => 'Nova';

  @override
  String get carNoCalls => 'Ainda sem chamadas';

  @override
  String get carNoColleagues => 'Sem colegas';

  @override
  String get carNoContacts => 'Sem contactos';

  @override
  String get carNoFavourites => 'Ainda sem favoritos';

  @override
  String get carNoMeetings => 'Sem reuniões hoje';

  @override
  String get carNoNumber => 'Sem número';

  @override
  String get carNoPhoneOnline => 'Nenhum telefone online';

  @override
  String get carNoQueues => 'Não estás em nenhuma fila';

  @override
  String get carNoVoicemail => 'Sem mensagens de voz';

  @override
  String get carNotByPhone => 'Não por telefone';

  @override
  String get carOffline => 'Offline';

  @override
  String get carOfflineText => 'Sem rede. O NeoPBX volta a ligar-se sozinho.';

  @override
  String get carOnCall => 'Numa chamada';

  @override
  String get carOnHold => 'Em espera';

  @override
  String get carOtherCalls => 'Outras chamadas';

  @override
  String get carOutgoing => 'Efetuadas';

  @override
  String carPeopleInRoom(String count) {
    return '$count na sala';
  }

  @override
  String get carPhoneSystem => 'Central telefónica';

  @override
  String get carPlay => 'Reproduzir';

  @override
  String get carQueues => 'Filas';

  @override
  String get carRecent => 'Recentes';

  @override
  String get carReconnecting => 'A restabelecer';

  @override
  String get carResume => 'Retomar';

  @override
  String get carRinging => 'A tocar';

  @override
  String get carRooms => 'Salas de conferência';

  @override
  String get carRunningNow => 'A decorrer';

  @override
  String get carSignedOutText => 'Inicia sessão no NeoPBX quando estiveres estacionado.';

  @override
  String get carSignedOutTitle => 'Sem sessão iniciada';

  @override
  String carStartsAt(String time) {
    return 'Começa às $time';
  }

  @override
  String get carStatus => 'Estado';

  @override
  String get carStop => 'Parar';

  @override
  String get carSwap => 'Alternar';

  @override
  String get carTalking => 'Em chamada';

  @override
  String get carTeam => 'Equipa';

  @override
  String get carToday => 'Hoje';

  @override
  String get carTransfer => 'Transferir';

  @override
  String get carTransferTo => 'Transferir para';

  @override
  String get carUnmute => 'Ativar som';

  @override
  String get carUnreachableText => 'A central telefónica não responde. O NeoPBX tenta de novo sozinho.';

  @override
  String get carVoicemail => 'Correio de voz';

  @override
  String carWaiting(String count) {
    return '$count em espera';
  }

  @override
  String get carYourRoom => 'A tua sala';

  @override
  String get chatActionFailed => 'Não funcionou. Tente novamente.';

  @override
  String get chatAddMember => 'Adicionar';

  @override
  String get chatAddPeople => 'Adicionar pessoas';

  @override
  String get chatAttach => 'Anexar arquivos';

  @override
  String get chatAttachedFiles => 'Ficheiros anexados';

  @override
  String get chatBackToList => 'Voltar às conversas';

  @override
  String get chatCameraOff =>
      'A câmera está desativada para o NeoPBX. Ative Câmera para o NeoPBX nas configurações do telefone e tente novamente.';

  @override
  String get chatCameraUnavailable => 'Não há câmera disponível neste dispositivo.';

  @override
  String get chatCancelEdit => 'Parar de editar';

  @override
  String get chatCancelReply => 'Parar de responder';

  @override
  String get chatChooseFile => 'Escolher um arquivo';

  @override
  String get chatChooseMembers => 'Escolher os membros';

  @override
  String get chatChoosePerson => 'Escolher uma pessoa';

  @override
  String get chatChoosePhoto => 'Escolher uma foto';

  @override
  String get chatClose => 'Marcar como tratada';

  @override
  String get chatCloseText => 'Sai das listas abertas. Uma nova mensagem da pessoa inicia uma nova conversa.';

  @override
  String chatCloseTitle(String title) {
    return 'Marcar $title como tratada?';
  }

  @override
  String get chatClosedDone => 'A conversa foi marcada como tratada.';

  @override
  String get chatClosedNotice => 'Esta conversa foi tratada. Volte a abri-la para responder.';

  @override
  String get chatContactOptedOut => 'Não quer mensagens (STOP)';

  @override
  String get chatConversationActions => 'Ações da conversa';

  @override
  String get chatConversations => 'Conversas';

  @override
  String get chatCopied => 'Copiado para a área de transferência';

  @override
  String get chatCopy => 'Copiar';

  @override
  String get chatDayToday => 'Hoje';

  @override
  String get chatDayYesterday => 'Ontem';

  @override
  String get chatDecline => 'Recusar';

  @override
  String get chatDelete => 'Excluir';

  @override
  String get chatDeleteMessage => 'Eliminar mensagem';

  @override
  String get chatDeleteMessageText =>
      'Todos na conversa veem que uma mensagem foi eliminada. O texto e os ficheiros desaparecem.';

  @override
  String get chatDeleteMessageTitle => 'Eliminar esta mensagem?';

  @override
  String get chatDeleteText => 'Todas as mensagens e ficheiros da conversa são eliminados para todos.';

  @override
  String chatDeleteTitle(String title) {
    return 'Eliminar $title?';
  }

  @override
  String get chatDeliveryDelivered => 'Entregue';

  @override
  String get chatDeliveryFailed => 'Não entregue';

  @override
  String get chatDeliveryQueued => 'A aguardar envio';

  @override
  String get chatDeliverySent => 'Enviada';

  @override
  String get chatDepartment => 'Departamento';

  @override
  String get chatDepartmentConversation => 'Todos no departamento';

  @override
  String chatDraftPrefix(String text) {
    return 'Rascunho: $text';
  }

  @override
  String get chatEdit => 'Editar';

  @override
  String get chatEdited => 'editada';

  @override
  String get chatEditing => 'A editar a sua mensagem';

  @override
  String get chatEmptyText => 'Os chats com os teus colegas e as mensagens de fora aparecem aqui.';

  @override
  String get chatEmptyTitle => 'Ainda sem conversas';

  @override
  String get chatExtension => 'Ramal';

  @override
  String get chatFileOpenFailed => 'Não foi possível abrir o arquivo.';

  @override
  String chatFileTooLarge(String max) {
    return 'O arquivo é maior que $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Este tipo de arquivo não é permitido.';

  @override
  String chatFilesCount(String count) {
    return 'Ficheiros: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'No máximo $max arquivos por mensagem.';
  }

  @override
  String get chatForbidden => 'Você não tem permissão para isso.';

  @override
  String get chatGroupTitle => 'Nome do grupo';

  @override
  String get chatLeave => 'Sair';

  @override
  String get chatLeaveText => 'Deixa de ver o grupo e as suas mensagens.';

  @override
  String chatLeaveTitle(String title) {
    return 'Sair de $title?';
  }

  @override
  String get chatLinkOpenFailed => 'Não foi possível abrir o link.';

  @override
  String get chatLoadFailed => 'Não foi possível carregar o chat.';

  @override
  String get chatLoadOlder => 'Carregar mensagens anteriores';

  @override
  String get chatLoadingConversations => 'A carregar conversas.';

  @override
  String get chatLoadingMembers => 'A carregar membros.';

  @override
  String get chatLoadingMessages => 'A carregar mensagens.';

  @override
  String get chatLoadingPeople => 'A carregar pessoas.';

  @override
  String chatLost(String title) {
    return 'Deixou de ver a conversa $title.';
  }

  @override
  String get chatMakeAdmin => 'Tornar administrador';

  @override
  String get chatMakeMember => 'Tornar membro';

  @override
  String get chatMakeOwner => 'Transferir o grupo';

  @override
  String chatMemberActions(String name) {
    return 'Ações para $name';
  }

  @override
  String get chatMembers => 'Membros';

  @override
  String chatMembersCount(String count) {
    return 'Membros: $count';
  }

  @override
  String get chatMembersFailed => 'Não foi possível carregar os membros.';

  @override
  String chatMembersTitle(String title) {
    return 'Membros de $title';
  }

  @override
  String get chatMessageActions => 'Ações da mensagem';

  @override
  String get chatMessageDeleted => 'Esta mensagem foi excluída.';

  @override
  String chatMessageTo(String title) {
    return 'Mensagem para $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Mensagens com $title';
  }

  @override
  String get chatMessagesMatching => 'Mensagens';

  @override
  String get chatMute => 'Silenciar';

  @override
  String get chatMuted => 'Silenciada. Só é avisado quando uma mensagem o menciona.';

  @override
  String get chatNew => 'Nova conversa';

  @override
  String get chatNewDirect => 'Uma pessoa';

  @override
  String get chatNewGroup => 'Um grupo';

  @override
  String get chatNewKind => 'Conversa com';

  @override
  String get chatNewMessage => 'Nova mensagem';

  @override
  String chatNewMessageFrom(String name) {
    return 'Nova mensagem de $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Nova conversa';

  @override
  String get chatNoConversation => 'Nenhuma conversa aberta';

  @override
  String get chatNoConversationsFiltered => 'Nenhuma conversa corresponde.';

  @override
  String get chatNoMembers => 'Sem membros.';

  @override
  String get chatNoMessages => 'Ainda não há mensagens. Escreva a primeira.';

  @override
  String get chatNoPeople => 'Ainda não há ninguém com quem possa conversar.';

  @override
  String get chatNoPeopleFound => 'Ninguém corresponde.';

  @override
  String get chatNoPermission => 'Não tem permissão para fazer isto. Peça a um administrador.';

  @override
  String get chatNoSmsNumbers => 'Nenhum dos seus números recebe SMS ainda.';

  @override
  String get chatNotificationChannel => 'Mensagens do chat';

  @override
  String get chatNotificationMarkRead => 'Marcar como lido';

  @override
  String get chatNotificationReply => 'Responder';

  @override
  String get chatNotificationReplyHint => 'Escrever uma resposta';

  @override
  String get chatNumbersFailed => 'Não foi possível carregar os números de SMS.';

  @override
  String chatOfferedTo(String name) {
    return 'oferecido a $name';
  }

  @override
  String get chatOfferedToYou => 'oferecido a si';

  @override
  String get chatOffline => 'Offline';

  @override
  String get chatOfflineQueued => 'Aguardando conexão';

  @override
  String get chatOnline => 'Online';

  @override
  String get chatOpen => 'Abrir';

  @override
  String get chatOpenFile => 'Abrir arquivo';

  @override
  String get chatPeopleFailed => 'Não foi possível carregar as pessoas.';

  @override
  String chatPersonInfo(String name) {
    return 'Detalhes de $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Não foi possível remover os dados de localização desta foto. Salve-a como JPEG ou PNG ou use $chooseFile.';
  }

  @override
  String get chatPick => 'Escolha uma conversa da lista.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Respostas rápidas';

  @override
  String get chatReadOnlyNotice => 'Assuma a conversa para responder.';

  @override
  String chatRemoveFile(String name) {
    return 'Remover $name';
  }

  @override
  String get chatRemoveMember => 'Remover';

  @override
  String get chatRemoveMemberText => 'Deixa de ver o grupo e as suas mensagens.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'Remover $name?';
  }

  @override
  String get chatRename => 'Mudar nome';

  @override
  String get chatRenameTitle => 'Mudar nome do grupo';

  @override
  String get chatReopen => 'Reabrir';

  @override
  String get chatReply => 'Responder';

  @override
  String chatReplyingTo(String name) {
    return 'A responder a $name';
  }

  @override
  String get chatRetry => 'Tentar novamente';

  @override
  String get chatRoleAdmin => 'Administrador';

  @override
  String get chatRoleMember => 'Membro';

  @override
  String get chatRoleOwner => 'Proprietário';

  @override
  String get chatSaveEdit => 'Guardar';

  @override
  String get chatSaveFile => 'Salvar arquivo';

  @override
  String get chatSearchConversations => 'Pesquisar conversas';

  @override
  String get chatSearchPeople => 'Pesquisar pessoas';

  @override
  String get chatSeen => 'Visto';

  @override
  String get chatSend => 'Enviar';

  @override
  String get chatSendFailed => 'Não foi possível enviar a mensagem.';

  @override
  String get chatSending => 'A enviar';

  @override
  String get chatShowAll => 'Todas';

  @override
  String get chatShowClosed => 'Encerradas';

  @override
  String get chatShowExternal => 'Clientes';

  @override
  String get chatShowLabel => 'Mostrar';

  @override
  String get chatShowMine => 'Minhas';

  @override
  String get chatShowTeam => 'Equipe';

  @override
  String get chatShowWaiting => 'Aguardando';

  @override
  String get chatSignedOut => 'Entre novamente para ler e enviar mensagens.';

  @override
  String get chatSmsFirstMessage => 'Primeira mensagem';

  @override
  String get chatSmsFrom => 'Enviar de';

  @override
  String get chatSmsTo => 'Para o número';

  @override
  String get chatSmsToHint => 'Como marca no telefone, por exemplo 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS para $number';
  }

  @override
  String get chatSomeone => 'Alguém';

  @override
  String get chatStart => 'Iniciar';

  @override
  String get chatStartFailed => 'Não foi possível iniciar a conversa.';

  @override
  String get chatStateActive => 'Assumida';

  @override
  String get chatStateClosed => 'Encerrada';

  @override
  String get chatStateWaiting => 'Aguardando';

  @override
  String chatSystemClosed(String name) {
    return '$name marcou a conversa como tratada.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Fechada após $days dias sem mensagens.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name quer voltar a receber mensagens.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name pediu para não receber mais mensagens.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name criou o grupo $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name mudou o nome do grupo para $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name adicionou $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name saiu do grupo.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name removeu $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name tornou $member administrador.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name tornou $member membro.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name transferiu o grupo para $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name voltou a abrir a conversa.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name assumiu a conversa.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name devolveu a conversa a $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name passou a conversa para $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'Um agente terminou o chat do visitante.';

  @override
  String get chatSystemVisitorLeft => 'O visitante saiu do chat.';

  @override
  String get chatSystemVisitorMissed => 'Ninguém respondeu a tempo. Foi pedido ao visitante que deixasse uma mensagem.';

  @override
  String get chatSystemVisitorOfflineMessage => 'O visitante deixou uma mensagem quando ninguém estava disponível.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Assumir';

  @override
  String get chatTakePhoto => 'Tirar uma foto';

  @override
  String chatTakenBy(String name) {
    return 'com $name';
  }

  @override
  String get chatTeamArchived => 'Arquivado num destino de backup';

  @override
  String chatTooLong(String max) {
    return 'A mensagem tem mais de $max caracteres.';
  }

  @override
  String get chatTranscriptHint => 'Deixe vazio para não enviar email.';

  @override
  String get chatTranscriptTo => 'Enviar a transcrição por email para';

  @override
  String get chatTransfer => 'Passar';

  @override
  String chatTransferBack(String name) {
    return 'De volta para $name, onde o primeiro a responder a assume';
  }

  @override
  String get chatTransferFailed => 'Não foi possível passar a conversa.';

  @override
  String chatTransferTitle(String title) {
    return 'Passar $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'Pessoas a escrever: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name está a escrever.';
  }

  @override
  String get chatUnmute => 'Reativar som';

  @override
  String get chatUploadFailed => 'Não foi possível carregar o ficheiro.';

  @override
  String chatUploading(String percent) {
    return 'Enviando, $percent%';
  }

  @override
  String get chatWriteMessage => 'Escrever uma mensagem';

  @override
  String get chatYou => 'Você';

  @override
  String chatYouNamed(String name) {
    return '$name (você)';
  }

  @override
  String get close => 'Fechar';

  @override
  String get commonBack => 'Voltar';

  @override
  String get commonContinue => 'Continuar';

  @override
  String get commonCopied => 'Copiado para a área de transferência';

  @override
  String get commonDone => 'Concluído';

  @override
  String get commonLoading => 'Carregando...';

  @override
  String get commonNobodyMatches => 'Ninguém corresponde.';

  @override
  String get commonNone => 'Nenhum';

  @override
  String get commonOff => 'Desativado';

  @override
  String get commonOn => 'Ativado';

  @override
  String get commonReadOnlyPage => 'Pode ver esta página, mas não a pode alterar.';

  @override
  String get commonRefresh => 'Atualizar';

  @override
  String get commonRetry => 'Tentar novamente';

  @override
  String get commonToday => 'Hoje';

  @override
  String get commonYesterday => 'Ontem';

  @override
  String get contactKindFax => 'Fax';

  @override
  String get contactKindHome => 'Casa';

  @override
  String get contactKindMobile => 'Telemóvel';

  @override
  String get contactKindOther => 'Outro';

  @override
  String get contactKindWork => 'Trabalho';

  @override
  String get contactsCompany => 'Empresa';

  @override
  String get contactsEmail => 'Email';

  @override
  String get contactsEmptyText => 'Os contactos da lista telefónica do sistema telefónico aparecem aqui.';

  @override
  String get contactsEmptyTitle => 'Ainda sem contactos';

  @override
  String get contactsLoadFailed => 'Não foi possível carregar a agenda.';

  @override
  String contactsMoreThanShown(String count) {
    return 'São mostrados os primeiros $count. Pesquise para encontrar os restantes.';
  }

  @override
  String get contactsNoMatch => 'Nada corresponde à pesquisa.';

  @override
  String get contactsNotFound => 'Contacto não encontrado';

  @override
  String get contactsOnPhone => 'Neste telemóvel';

  @override
  String get contactsPermissionAllow => 'Permitir contactos';

  @override
  String get contactsPermissionDeniedText =>
      'O acesso aos contactos está desativado nas definições do telemóvel. Os contactos permanecem neste dispositivo e nunca são enviados.';

  @override
  String get contactsPermissionText =>
      'O NeoPBX lê os contactos do telemóvel apenas neste dispositivo e nunca os envia.';

  @override
  String get contactsPermissionTitle => 'Contactos neste telemóvel';

  @override
  String get contactsPersonal => 'Pessoal';

  @override
  String get contactsPhoneEmptyText =>
      'Os contactos com número de telefone do livro de endereços do telemóvel aparecem aqui.';

  @override
  String get contactsPhoneEmptyTitle => 'Sem contactos neste telemóvel';

  @override
  String get contactsPhonebook => 'Agenda';

  @override
  String get contactsSearch => 'Pesquisar contactos';

  @override
  String get contactsSourceCompany => 'Lista telefónica da empresa';

  @override
  String get contactsSourcePersonal => 'Lista telefónica pessoal';

  @override
  String get dayFriday => 'Sexta-feira';

  @override
  String get dayMonday => 'Segunda-feira';

  @override
  String get daySaturday => 'Sábado';

  @override
  String get daySunday => 'Domingo';

  @override
  String get dayThursday => 'Quinta-feira';

  @override
  String get dayTuesday => 'Terça-feira';

  @override
  String get dayWednesday => 'Quarta-feira';

  @override
  String get decline => 'Recusar';

  @override
  String get deleteLabel => 'Excluir';

  @override
  String get desktopAppLockHint =>
      'Bloqueia a abertura da app com Windows Hello, Touch ID ou a palavra-passe do computador. As chamadas recebidas e as notificações continuam a aparecer.';

  @override
  String get desktopAppLockUnavailable => 'Configure primeiro o Windows Hello ou o Touch ID neste computador.';

  @override
  String get desktopCallPageAnswered => 'Quando atendo';

  @override
  String desktopCallPageHint(String number) {
    return 'Um endereço web com $number no lugar do número de quem liga, por exemplo uma pesquisa no seu sistema de clientes. Deixe vazio para não abrir nada.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Escreva um endereço web que comece por https:// e contenha $number uma única vez.';
  }

  @override
  String get desktopCallPageRinging => 'Quando toca';

  @override
  String get desktopCallPageTitle => 'Página para chamadas recebidas';

  @override
  String get desktopClearSearch => 'Limpar pesquisa';

  @override
  String get desktopCloseToTray => 'Continuar em execução ao fechar';

  @override
  String get desktopDock => 'Ancorar';

  @override
  String get desktopDockMainScreen => 'Ecrã principal';

  @override
  String desktopDockScreen(String number) {
    return 'Ecrã $number';
  }

  @override
  String get desktopDockToEdge => 'Ancorar na margem do ecrã';

  @override
  String get desktopDockWhere => 'Onde ancorar o NeoPBX?';

  @override
  String get desktopDockWhereText => 'Há outros monitores dos dois lados deste ecrã. Escolha um ecrã e uma margem.';

  @override
  String get desktopEnrolAccountNote =>
      'Confirme que confia neste sistema telefónico antes de continuar. Este computador iniciará sessão na conta que criou o código.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Este computador já tem $account neste sistema telefónico. Continuar substitui essa sessão.';
  }

  @override
  String get desktopFaxBackgroundOff => 'As impressões aguardam na fila de impressão até você abrir o NeoPBX.';

  @override
  String get desktopFaxBackgroundSwitch => 'Abrir o NeoPBX quando algo for impresso';

  @override
  String get desktopFaxNotSaved =>
      'Não foi possível guardar as definições da impressora. Configure a impressora novamente.';

  @override
  String get desktopFaxPopupAdd => 'Adicionar páginas';

  @override
  String get desktopFaxPopupAnother => 'Chegou outra impressão';

  @override
  String get desktopFaxPopupCancelled => 'A impressão foi cancelada.';

  @override
  String get desktopFaxPopupMore => 'Mais opções';

  @override
  String get desktopFaxPopupNotAllowed => 'Esta conta não pode enviar faxes. Nada foi enviado.';

  @override
  String get desktopFaxPopupPrintout => 'Impressão';

  @override
  String get desktopFaxPopupReceiving => 'A receber a impressão';

  @override
  String get desktopFaxPopupWaitingServer => 'À espera do sistema telefónico.';

  @override
  String get desktopFaxPreviewReadyOff => 'As impressões aparecem cerca de um segundo mais tarde.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Manter a pré-visualização do fax pronta';

  @override
  String get desktopFaxPrintoutsLostOne => '1 impressão foi perdida quando o NeoPBX fechou. Imprima-a de novo.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return '$count impressões foram perdidas quando o NeoPBX fechou. Imprima-as de novo.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 impressão aguardando';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count impressões aguardando';
  }

  @override
  String get desktopFaxQuitBack => 'Voltar';

  @override
  String get desktopFaxQuitDiscard => 'Sair e descartar';

  @override
  String get desktopFaxQuitUnknown =>
      'Pode haver impressões pendentes. Volte para verificar a impressora ou saia e descarte as impressões.';

  @override
  String get desktopFaxQuitWaitingOne => '1 impressão está aguardando e será descartada.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count impressões estão aguardando e serão descartadas.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'Foi removida uma impressão de outra conta. O NeoPBX Fax só aceita impressões da sua conta.';

  @override
  String get desktopFaxRefusedFull =>
      'A impressão não foi aceite: há demasiadas páginas à espera. Envie-as ou cancele-as primeiro.';

  @override
  String get desktopFaxRemove => 'Remover a impressora';

  @override
  String get desktopFaxSettingsTitle => 'Impressora de fax';

  @override
  String get desktopFaxSetup => 'Configurar a impressora';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Para imprimir em segundo plano, reinicie o NeoPBX sem privilégios de administrador.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name está pronta.';
  }

  @override
  String get desktopFaxStateBusy => 'A configurar a impressora';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'A impressora de fax está em uso em $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name funciona como antes. Um administrador configura-a mais uma vez para concluir uma atualização.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'Outra impressora deste computador já tem o nome da impressora de fax. Um administrador muda-lhe o nome ou remove-a e depois configura a impressora de fax.';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'A sua conta não pode adicionar impressoras. Um administrador pode permiti-lo uma vez.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Este computador não tem sistema de impressão. Instale o CUPS para usar a impressora de fax.';

  @override
  String get desktopFaxStatePolicyOff => 'O seu administrador desativou a impressora de fax.';

  @override
  String get desktopFaxStatePortTaken =>
      'Outro programa está usando a porta da impressora de fax. Configure a impressora para movê-la para uma porta livre.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'A impressora de fax não consegue usar a pasta onde o NeoPBX guarda os dados. Fale com o administrador.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name está pronta. As impressões esperam na fila de impressão enquanto o NeoPBX está fechado.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'A impressora de fax tem de ser configurada de novo por um administrador.';

  @override
  String get desktopFaxStateSignedOut =>
      'A impressora aparece assim que iniciar sessão num sistema telefónico onde pode enviar faxes.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'A tua conta não pode remover $name. Pede a um administrador que a remova nas definições de impressoras deste computador.';
  }

  @override
  String get desktopFaxStorage =>
      'A impressora de fax não consegue aceder ao porta-chaves. Desbloqueie-o e tente novamente.';

  @override
  String get desktopFaxUnavailable =>
      'A impressora de fax não está disponível. Verifique as impressoras deste computador e tente novamente.';

  @override
  String get desktopFaxUnreadable => 'Não foi possível ler a impressão. Imprima-a de novo.';

  @override
  String get desktopIncomingTitle => 'Chamada recebida';

  @override
  String get desktopKeepInTray => 'Continuar na bandeja do sistema ao fechar a janela';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => 'Espaço';

  @override
  String get desktopLinkEmergency => 'Este é um número de emergência. Verifique-o antes de ligar.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'A partir de um link $scheme';
  }

  @override
  String get desktopLinkNoSystem => 'Adiciona primeiro um sistema telefónico e depois abre a ligação de novo.';

  @override
  String get desktopLinkPrefill => 'Colocar no teclado';

  @override
  String get desktopLinkTitle => 'Ligar a partir de link telefónico';

  @override
  String get desktopLogNotPrivate =>
      'O NeoPBX não escreve nenhum registo porque não consegue tornar esta pasta privada. Elimine a pasta e reinicie o NeoPBX.';

  @override
  String get desktopLogNotWritten =>
      'O NeoPBX não escreve nenhum registo porque não consegue escrever nesta pasta. Verifique o espaço livre em disco e reinicie o NeoPBX.';

  @override
  String get desktopMicText =>
      'O NeoPBX precisa do microfone para fazer e receber chamadas. Permita o microfone para o NeoPBX nas definições do computador e volte.';

  @override
  String get desktopMoveBack => 'Voltar para este computador';

  @override
  String get desktopNameOnComputer => 'Nome neste computador';

  @override
  String get desktopNotifyPermissionOff => 'As notificações estão desativadas nas definições do computador.';

  @override
  String get desktopOfflineTitle => 'Não é possível contactar o servidor';

  @override
  String get desktopOpenLinks => 'Abrir links de telefone (tel:, callto: e sip:) com o NeoPBX';

  @override
  String get desktopOpenLogFolder => 'Abrir pasta de registos';

  @override
  String get desktopOpenSystemSettings => 'Abrir definições do sistema';

  @override
  String get desktopPaperFailed => 'Não foi possível ler as impressoras deste computador.';

  @override
  String desktopPaperRefused(String printers) {
    return 'Um administrador removeu $printers. Desative e ative esta opção para oferecê-las de novo.';
  }

  @override
  String get desktopPaperSwitch => 'Imprimir os faxes recebidos nas impressoras deste computador';

  @override
  String get desktopPasskeyNone =>
      'Não foi encontrada nenhuma chave de acesso para este sistema telefónico neste computador.';

  @override
  String get desktopPhoneLinks => 'Abrir ligações telefónicas com o NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'Não é possível ler a política deste computador: $reason. A impressora de fax e o arranque ao iniciar sessão ficam desligados até ser possível.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'Não é possível ler a política deste computador: $reason. Continua a valer o que definiu da última vez.';
  }

  @override
  String get desktopPolicyNote => 'O administrador definiu algumas destas definições para este computador.';

  @override
  String get desktopPolicyReasonJson => 'o ficheiro não é JSON válido';

  @override
  String get desktopPolicyReasonLink => 'o ficheiro é uma ligação';

  @override
  String get desktopPolicyReasonOther => 'não foi possível verificá-lo';

  @override
  String get desktopPolicyReasonOwner => 'o proprietário não é um administrador';

  @override
  String get desktopPolicyReasonSize => 'o ficheiro é demasiado grande';

  @override
  String get desktopPolicyReasonUnchecked => 'não foi possível verificar o ficheiro neste computador';

  @override
  String get desktopPolicyReasonWritable => 'outras contas podem alterar o ficheiro ou a sua pasta';

  @override
  String desktopPolicyRefused(String reason) {
    return 'Foi encontrado um ficheiro de política, mas não é usado: $reason.';
  }

  @override
  String get desktopPolicySet => 'Definido pelo administrador';

  @override
  String desktopPopupOn(String line) {
    return 'Em $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'O fim de uma chamada ainda não chegou ao servidor, por isso a outra pessoa pode continuar em linha. Se o NeoPBX continuar aberto, envia-o assim que o servidor voltar.';

  @override
  String get desktopRecoveryText =>
      'Cada código inicia sessão uma vez se já não puder usar este computador. Guarde-os num lugar seguro. Só os vê agora.';

  @override
  String get desktopRemoveFromComputer => 'Remover deste computador';

  @override
  String get desktopRingDevice => 'Tocar em';

  @override
  String get desktopRingDeviceGone => 'Não ligado: toca na saída do computador';

  @override
  String get desktopRingNeedsMicrophone => 'Para tocar num auricular, o NeoPBX precisa da permissão do microfone.';

  @override
  String get desktopRingToneSystem => 'Predefinido';

  @override
  String get desktopSameAsComputer => 'Igual ao computador';

  @override
  String get desktopSearchAccount => 'conta servidor endereço';

  @override
  String get desktopSearchBrowser => 'URL CRM site navegador chamada';

  @override
  String get desktopSearchChat => 'chat pré-visualização privacidade alertas';

  @override
  String get desktopSearchClipboard => 'área transferência colar número';

  @override
  String get desktopSearchDock => 'ecrã monitor fixar posição';

  @override
  String get desktopSearchLogout => 'terminar sessão sair desligar';

  @override
  String get desktopSearchPrinter => 'impressora imprimir fax fila';

  @override
  String get desktopSearchShortcut => 'atalho combinação teclas';

  @override
  String get desktopSearchSound => 'toque campainha altifalante auscultadores saída dispositivo áudio';

  @override
  String get desktopSearchStartup => 'início automático arranque login';

  @override
  String get desktopSearchStatus => 'presença disponibilidade não incomodar';

  @override
  String get desktopSearchSupport => 'suporte ajuda problemas registos';

  @override
  String get desktopSearchTheme => 'tema cor ecrã modo noturno';

  @override
  String get desktopSearchTray => 'área notificação fundo fechar janela';

  @override
  String get desktopSessionsEndThisComputer =>
      'Isto termina a sessão deste computador neste sistema telefónico. Pode voltar a iniciar sessão mais tarde.';

  @override
  String get desktopSessionsThisComputer => 'Este computador';

  @override
  String get desktopSettingsKeyboard => 'Atalhos de teclado';

  @override
  String get desktopSettingsNoMatch => 'Nenhuma definição corresponde à pesquisa.';

  @override
  String get desktopSettingsSearch => 'Pesquisar definições';

  @override
  String get desktopSettingsSound => 'Som';

  @override
  String get desktopSetupPasskey => 'Usar uma chave de acesso neste computador';

  @override
  String get desktopShortcutCallSelection => 'Ligar para o número selecionado';

  @override
  String get desktopShortcutCopy => 'Copie um número em qualquer programa e prima o atalho.';

  @override
  String get desktopShortcutInvalid =>
      'Este atalho não funciona. Use uma tecla modificadora como Ctrl, Alt ou Shift com uma tecla, por exemplo Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Nenhum';

  @override
  String get desktopShortcutPress => 'Prima as teclas, ou Retrocesso para nenhum';

  @override
  String get desktopShortcutSelect => 'Selecione um número em qualquer programa e prima o atalho.';

  @override
  String get desktopShortcutTaken => 'Outro programa usa este atalho. Escolha outro.';

  @override
  String get desktopShortcutWayland =>
      'Este ambiente de trabalho não dá atalhos às apps enquanto outro programa está à frente.';

  @override
  String get desktopShortcutsTitle => 'Teclado';

  @override
  String get desktopSignOutComputer => 'Terminar sessão neste computador';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Deixará de receber chamadas de $name neste computador até voltar a iniciar sessão.';
  }

  @override
  String get desktopSignOutSystem => 'Terminar sessão nesta central telefónica';

  @override
  String get desktopStartAtSignIn => 'Iniciar o NeoPBX quando entrar neste computador';

  @override
  String get desktopStartTitle => 'Arranque e ligações telefónicas';

  @override
  String get desktopStartup => 'Iniciar ao iniciar sessão';

  @override
  String get desktopStripAskBeforeCall => 'Perguntar antes de ligar a partir da barra';

  @override
  String desktopStripCallPerson(String name) {
    return 'Ligar a $name?';
  }

  @override
  String get desktopStripEdge => 'Margem do ecrã';

  @override
  String get desktopStripEdgeLeft => 'Esquerda';

  @override
  String get desktopStripEdgeRight => 'Direita';

  @override
  String get desktopStripFold => 'Recolher';

  @override
  String get desktopStripMacCovers =>
      'O macOS não deixa nenhuma margem do ecrã livre para aplicações, por isso outras janelas podem ficar por baixo do NeoPBX.';

  @override
  String get desktopStripNoDock =>
      'Este ambiente de trabalho não deixa as aplicações ocupar a margem do ecrã, por isso o NeoPBX abre como uma janela normal.';

  @override
  String get desktopStripOpen => 'Abrir';

  @override
  String get desktopStripSearch => 'Nome ou número';

  @override
  String desktopTrayCall(String name) {
    return 'Ligar para $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Ligar a partir de $system';
  }

  @override
  String get desktopTrayInCall => 'Em chamada';

  @override
  String get desktopTrayKeepRunning => 'Continuar';

  @override
  String get desktopTrayQuit => 'Sair';

  @override
  String get desktopTrayReady => 'Pronto para ligar';

  @override
  String get desktopTrayRinging => 'Está a tocar uma chamada';

  @override
  String get desktopTraySettings => 'Definições…';

  @override
  String get desktopTrayShow => 'Mostrar o NeoPBX';

  @override
  String get desktopUpdateBadSignature =>
      'Uma atualização não passou na verificação: a assinatura não é da NeoPBX. Nada foi instalado.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'A versão $version já saiu. O seu administrador a instala neste computador.';
  }

  @override
  String get desktopUpdateByItself => 'Instalar atualizações enquanto o NeoPBX não é usado';

  @override
  String get desktopUpdateCheckFailed => 'O NeoPBX não conseguiu procurar atualizações. Volta a procurar mais tarde.';

  @override
  String desktopUpdateFailed(String version) {
    return 'Não foi possível instalar a versão $version. O NeoPBX continua funcionando como antes.';
  }

  @override
  String get desktopUpdateFailedShort => 'Falha na atualização';

  @override
  String desktopUpdateInstall(String version) {
    return 'Instalar a versão $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'Uma instalação de software anterior neste computador foi interrompida. Um administrador tem de executar “sudo dpkg --configure -a” antes de a atualização poder ser instalada.';

  @override
  String get desktopUpdateLocked =>
      'Outro programa está a instalar software neste momento. Tenta a atualização mais tarde.';

  @override
  String get desktopUpdateNoSpace => 'Não há espaço livre suficiente neste computador para a atualização.';

  @override
  String get desktopUpdateNotWritable =>
      'O NeoPBX não consegue se substituir na própria pasta. Para receber atualizações, mova o AppImage para uma pasta que você possa alterar.';

  @override
  String get desktopUpdateOthersOpen =>
      'Outra pessoa está com o NeoPBX aberto neste computador. Instale a atualização depois que ela o fechar.';

  @override
  String desktopUpdateReady(String version) {
    return 'A versão $version está pronta. O NeoPBX reinicia para a usar.';
  }

  @override
  String get desktopUpdateRestart => 'Reiniciar agora';

  @override
  String get desktopUpdateWaiting =>
      'Já há uma atualização do NeoPBX em curso neste computador. É instalada assim que o NeoPBX for fechado lá.';

  @override
  String get desktopUpdateWaitsFax => 'Um fax ainda está a caminho do sistema telefónico. Reinicia quando lá chegar.';

  @override
  String get desktopVoicemailMicDenied =>
      'O NeoPBX precisa do microfone para gravar uma saudação. Permita o microfone para o NeoPBX nas definições do computador e tente novamente.';

  @override
  String get desktopWindowMaximize => 'Maximizar';

  @override
  String get desktopWindowMinimize => 'Minimizar';

  @override
  String get desktopWindowRestore => 'Restaurar';

  @override
  String dialCallAgain(String name, String number) {
    return 'Ligar de novo a $name, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'Ligar a $name';
  }

  @override
  String get dialErase => 'Apagar o último carácter';

  @override
  String dialExtension(String number) {
    return 'Extensão $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Ligar, preenche $name';
  }

  @override
  String get dialHash => 'Cardinal';

  @override
  String get dialNothingTyped => 'Nada escrito';

  @override
  String get dialPad => 'Teclado de discagem';

  @override
  String get dialPaste => 'Colar';

  @override
  String get dialPasteNotANumber => 'Não contém um número de telefone.';

  @override
  String get dialPlaceholder => 'Escreve um nome ou número';

  @override
  String get dialPlus => 'Adicionar um sinal de mais';

  @override
  String get dialSmartPasteCallCopied => 'Ligar para o número copiado';

  @override
  String get dialSmartPasteLabel => 'Número da área de transferência';

  @override
  String get dialStar => 'Asterisco';

  @override
  String get errorAddressBlocked => 'As solicitações do seu endereço estão bloqueadas.';

  @override
  String get errorCertificateAuthority =>
      'Este dispositivo não confia na autoridade que emitiu o certificado deste endereço, por isso a app não se liga.';

  @override
  String get errorCertificateExpired =>
      'O certificado deste endereço expirou ou ainda não é válido, por isso a app não se liga.';

  @override
  String get errorCertificateManaged =>
      'Se a sua organização tem uma autoridade própria, o administrador insere-a para o NeoPBX na gestão de dispositivos.';

  @override
  String get errorCertificateName =>
      'O certificado neste endereço pertence a outro servidor, por isso a app não se liga.';

  @override
  String get errorNetwork => 'Não foi possível contactar o servidor. Verifique a ligação e tente novamente.';

  @override
  String get errorNoPermission => 'Não tem permissão para fazer isto. Peça a um administrador.';

  @override
  String get errorRateLimited => 'Solicitações demais. Espere um pouco e tente de novo.';

  @override
  String get errorServer => 'Ocorreu um erro no servidor. Tente novamente.';

  @override
  String get errorTryAgain => 'Tentar novamente';

  @override
  String get faxActionFailed => 'Isso não funcionou. Tente de novo.';

  @override
  String get faxAllBoxes => 'Todas';

  @override
  String get faxAnswer => 'Responder por fax';

  @override
  String get faxApiNoExtension => 'Você precisa de um ramal para enviar faxes.';

  @override
  String get faxApiNumberNotAllowed =>
      'Seu ramal não pode ligar para este número, então ele não pode receber um fax seu. Pergunte a um administrador.';

  @override
  String get faxApiNumberUnreachable =>
      'Nenhuma linha alcança este número. Confira o número ou pergunte a um administrador.';

  @override
  String get faxApiPagesBusy =>
      'O servidor está desenhando muitas páginas de fax agora. Tente de novo em alguns segundos.';

  @override
  String get faxApiRecipientEmergency => 'Faxes nunca vão para números de emergência. Ligue para o número.';

  @override
  String get faxApiRecipientHelpLine => 'Faxes nunca vão para linhas de ajuda. Ligue para o número.';

  @override
  String get faxApiRecipientInternal => 'Este número interno não é uma caixa de fax. Digite um número de fax.';

  @override
  String get faxApiRecipientOwnBox => 'Este é o número da própria caixa. Digite o número de fax do destinatário.';

  @override
  String get faxBack => 'Voltar aos faxes';

  @override
  String get faxCall => 'Ligar';

  @override
  String faxCancelMessage(String name) {
    return 'O fax para $name não é enviado. As páginas que já saíram ficam com o destinatário.';
  }

  @override
  String get faxCancelTitle => 'Parar este fax?';

  @override
  String get faxCancelled => 'O fax foi parado.';

  @override
  String get faxCover => 'Folha de rosto';

  @override
  String get faxDelete => 'Excluir';

  @override
  String get faxDeleteAsk => 'Excluir…';

  @override
  String get faxDeleteMessage => 'O fax é removido para todos que leem esta caixa.';

  @override
  String faxDeleteTitle(String name) {
    return 'Excluir o fax com $name?';
  }

  @override
  String get faxDeleted => 'O fax foi excluído.';

  @override
  String get faxDocuments => 'Documentos';

  @override
  String get faxDownloadPdf => 'Baixar como PDF';

  @override
  String get faxErrorBarred => 'Este ramal não pode ligar para o número.';

  @override
  String get faxErrorBlocked => 'O número está bloqueado.';

  @override
  String get faxErrorBusy => 'A linha estava ocupada.';

  @override
  String get faxErrorCallLimit => 'Foi atingido um limite de chamadas da extensão do remetente.';

  @override
  String get faxErrorCancelled => 'O fax foi cancelado.';

  @override
  String get faxErrorDocumentError => 'Não foi possível ler o documento do fax.';

  @override
  String get faxErrorFailed => 'O fax falhou.';

  @override
  String get faxErrorFaxFailed => 'Os aparelhos de fax não conseguiram terminar o fax.';

  @override
  String get faxErrorHungUp => 'O outro lado desligou durante o fax.';

  @override
  String get faxErrorIncomplete => 'Nem todas as páginas chegaram.';

  @override
  String get faxErrorInterrupted => 'O servidor reiniciou durante o fax.';

  @override
  String faxErrorLineDropped(String page) {
    return 'A linha caiu na página $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'O servidor reiniciou durante este fax, então ele pode ter chegado ao destinatário. Confirme com ele antes de enviar de novo.';

  @override
  String get faxErrorNegotiationFailed => 'Os faxes não conseguiram combinar como enviar.';

  @override
  String get faxErrorNoAnswer => 'Ninguém atendeu.';

  @override
  String get faxErrorNoExtension => 'O remetente não tem ramal.';

  @override
  String get faxErrorNoPages => 'Nenhuma página chegou.';

  @override
  String get faxErrorNoRoute => 'Nenhuma regra de saída cobre este número.';

  @override
  String get faxErrorNotAFax => 'Nesse número não atendeu nenhum fax.';

  @override
  String get faxErrorRecipientInvalid => 'Faxes não podem ir para este número.';

  @override
  String get faxErrorRefused => 'Chamadas para este número são recusadas.';

  @override
  String get faxErrorSenderLeft => 'O remetente não pode mais enviar desta caixa.';

  @override
  String get faxErrorTimeout => 'O fax demorou demais.';

  @override
  String get faxErrorTooLarge => 'O fax era grande demais para guardar.';

  @override
  String get faxErrorTransmissionFailed => 'As páginas não passaram corretamente.';

  @override
  String get faxErrorTrunksFailed => 'Nenhum tronco pôde aceitar a chamada.';

  @override
  String get faxErrorUnavailable => 'Não foi possível alcançar o número.';

  @override
  String get faxErrorUnknownNumber => 'O número não existe.';

  @override
  String faxFileDown(String name) {
    return 'Mover $name para baixo';
  }

  @override
  String faxFileRemove(String name) {
    return 'Remover $name';
  }

  @override
  String faxFileUp(String name) {
    return 'Subir $name';
  }

  @override
  String get faxFiles => 'Arquivos';

  @override
  String get faxForward => 'Encaminhar por e-mail…';

  @override
  String faxForwardDomains(String domains) {
    return 'Apenas endereços de $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'nome@example.com';

  @override
  String get faxForwardSend => 'Encaminhar';

  @override
  String get faxForwardTitle => 'Encaminhar por e-mail';

  @override
  String get faxForwardTo => 'Para';

  @override
  String get faxForwardedOne => 'O fax sai por e-mail.';

  @override
  String get faxFrom => 'De';

  @override
  String get faxLeftMinute => 'falta cerca de 1 minuto';

  @override
  String faxLeftMinutes(String count) {
    return 'faltam cerca de $count minutos';
  }

  @override
  String get faxLeftSeconds => 'faltam alguns segundos';

  @override
  String get faxLeftUnderMinute => 'falta menos de um minuto';

  @override
  String get faxLoadFailed => 'Não foi possível carregar os faxes.';

  @override
  String get faxMarkUnread => 'Marcar como não lido';

  @override
  String faxMore(String name) {
    return 'Mais para o fax com $name';
  }

  @override
  String get faxMyBox => 'Pessoal';

  @override
  String get faxNew => 'Novo fax';

  @override
  String get faxNewTo => 'Novo fax para este número';

  @override
  String get faxNoBoxText => 'Peça uma caixa de fax a um administrador.';

  @override
  String get faxNoBoxTitle => 'Nenhuma caixa de fax';

  @override
  String get faxNoCamera => 'Este dispositivo não tem câmera para digitalizar.';

  @override
  String get faxNoPictures => 'Este servidor não consegue mostrar as páginas. Baixe o PDF para ler o fax.';

  @override
  String get faxNone => 'Ainda não há faxes.';

  @override
  String get faxNoneFound => 'Nenhum fax corresponde.';

  @override
  String get faxNote => 'Nota na folha de rosto';

  @override
  String get faxNotePlaceholder => 'Uma nota para o destinatário';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'O fax para $name não foi enviado. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'O fax para $name foi enviado.';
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
  String get faxPreview => 'Páginas como o destinatário recebe';

  @override
  String get faxPreviewEmpty => 'Adicione um documento ou a folha de rosto para ver as páginas.';

  @override
  String get faxPreviewLoading => 'Preparando as páginas';

  @override
  String get faxPreviewTo => 'Digite um número de fax ou um nome para começar.';

  @override
  String get faxPrint => 'Imprimir';

  @override
  String get faxPrintAgain => 'Imprimir de novo';

  @override
  String faxPrintCancelled(String printer) {
    return 'Não impresso: $printer foi removida.';
  }

  @override
  String get faxPrintElsewhere => 'Imprimir em outra impressora';

  @override
  String get faxPrintElsewhereNone => 'Nenhuma outra impressora está pronta.';

  @override
  String faxPrintFailed(String printer) {
    return 'Não impresso em $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Impresso em $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Imprimindo em $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Talvez já tenha sido impresso em $printer. Confira lá antes de imprimir de novo.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Aguardando $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Descartar';

  @override
  String get faxPrintoutsDiscardMessage => 'Elas são excluídas deste computador. Imprima-as de novo para enviá-las.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Descartar a impressão em espera?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Descartar $count impressões em espera?';
  }

  @override
  String get faxPrintoutsJoin => 'Adicionar as páginas a este fax';

  @override
  String faxPrintoutsMoreOne(String count) {
    return 'Mais $count impressão aguardando';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return 'Mais $count impressões aguardando';
  }

  @override
  String get faxPrintoutsOpen => 'Abrir';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count impressão aguardando desde $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count impressões aguardando desde $time';
  }

  @override
  String get faxProgressConnected => 'Conectado';

  @override
  String get faxProgressDialling => 'Discando';

  @override
  String faxProgressFailed(String reason) {
    return 'Não enviado. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Não recebido. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Recebendo página $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, nova tentativa às $time ($attempt de $attempts)';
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
  String get faxProgressWaiting => 'Aguardando envio';

  @override
  String get faxReasonBusy => 'Ocupado';

  @override
  String get faxReasonCallLimit => 'Limite de chamadas atingido';

  @override
  String get faxReasonFailed => 'Falhou';

  @override
  String get faxReasonFaxFailed => 'Os aparelhos de fax não se entenderam';

  @override
  String get faxReasonHungUp => 'O outro lado desligou';

  @override
  String get faxReasonNoAnswer => 'Sem resposta';

  @override
  String get faxReasonTimeout => 'Demorou demais';

  @override
  String get faxReasonTrunksFailed => 'Nenhuma linha livre';

  @override
  String get faxReasonUnavailable => 'Inalcançável';

  @override
  String get faxReceived => 'recebido';

  @override
  String get faxRefuseCorrupt => 'Um arquivo não pode ser lido. Abra, salve de novo como PDF e adicione de novo.';

  @override
  String get faxRefuseFailed => 'Não foi possível preparar o fax. Tente de novo em instantes.';

  @override
  String get faxRefuseNoExtension => 'Você precisa de um ramal para enviar faxes. Peça um a um administrador.';

  @override
  String get faxRefuseNumber => 'Isto não é um número de fax. Confira e digite de novo.';

  @override
  String get faxRefusePdf =>
      'Este servidor não lê PDF. Adicione as páginas como imagens ou peça a um administrador para instalar o poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'Os arquivos passam de $size. Tire alguns ou digitalize com resolução menor.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Um fax tem no máximo $pages páginas. Tire páginas ou envie dois faxes.';
  }

  @override
  String get faxRefuseUnsupported => 'Este arquivo não é PDF nem imagem. Salve como PDF e adicione de novo.';

  @override
  String get faxRetried => 'O fax é enviado de novo.';

  @override
  String get faxScan => 'Digitalizar';

  @override
  String get faxScanAgain => 'Tirar de novo';

  @override
  String get faxScanCrop => 'Arraste os cantos até as bordas da página.';

  @override
  String faxScanName(String page) {
    return 'Digitalização $page';
  }

  @override
  String get faxScanUse => 'Usar página';

  @override
  String get faxSearch => 'Buscar faxes';

  @override
  String get faxSearchPlaceholder => 'Nome, número ou assunto';

  @override
  String get faxSend => 'Enviar fax';

  @override
  String get faxSendAgain => 'Enviar de novo';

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
  String get faxShare => 'Compartilhar PDF';

  @override
  String get faxStageDone => 'Concluído';

  @override
  String get faxStatusCancelled => 'Cancelado';

  @override
  String get faxStop => 'Parar o fax';

  @override
  String get faxSwitch => 'Correio de voz ou fax';

  @override
  String faxTabNew(String count) {
    return 'Correio de voz e fax, $count novos';
  }

  @override
  String get faxTo => 'Para';

  @override
  String get faxToChange => 'Escolher outro destinatário';

  @override
  String get faxToPlaceholder => 'Número de fax ou nome';

  @override
  String get faxUnknownNumber => 'Número desconhecido';

  @override
  String get faxUnread => 'não lido';

  @override
  String forwardActiveAll(String number) {
    return 'Todas as chamadas vão para $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'As chamadas com a linha ocupada vão para $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'As chamadas não atendidas vão para $number';
  }

  @override
  String get forwardTurnOff => 'Desligar';

  @override
  String forwardingAllCallers(String when) {
    return '$when: todos os chamadores';
  }

  @override
  String get forwardingAllCallersShort => 'Todos os chamadores';

  @override
  String get forwardingBoxUnknown => 'Uma caixa postal que você não pode ver';

  @override
  String get forwardingBusyNow => 'Ocupado';

  @override
  String get forwardingCallerPattern => 'Chamadores';

  @override
  String get forwardingCallerPatternHint =>
      'Um número, um ramal, anonymous, ou dígitos com * no início ou no fim. Vazio para todos os chamadores.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Chamadores: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'O reencaminhamento foi alterado entretanto. Mostra-se agora o estado atual; faz a tua alteração de novo.';

  @override
  String get forwardingChooseBox => 'Escolher uma caixa postal';

  @override
  String get forwardingChooseExtension => 'Escolha um ramal';

  @override
  String get forwardingColDays => 'Dias';

  @override
  String get forwardingDaysEvery => 'Todos os dias';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, das $from às $to';
  }

  @override
  String get forwardingDaysWeekdays => 'De segunda a sexta';

  @override
  String get forwardingDaysWeekend => 'Fim de semana';

  @override
  String get forwardingDid => 'Número chamado';

  @override
  String get forwardingDidHint => 'Só chamadas para este número. Vazio para todas as chamadas.';

  @override
  String forwardingDidLine(String number) {
    return 'Para $number';
  }

  @override
  String get forwardingDndNote =>
      'Não incomodar não faz tocar nenhum dispositivo. As chamadas vão para onde as regras abaixo dizem, ou terminam. Durante uma hora após uma chamada de emergência, as chamadas do exterior tocam na mesma, porque os serviços de emergência podem ligar de volta.';

  @override
  String get forwardingDuration => 'Durante quanto tempo';

  @override
  String get forwardingDurationHint => 'Depois deste tempo o status volta ao anterior.';

  @override
  String get forwardingDurationNone => 'Até eu o mudar';

  @override
  String get forwardingExceptionAdd => 'Adicionar exceção';

  @override
  String get forwardingExceptionAddTitle => 'Adicionar exceção';

  @override
  String get forwardingExceptionDelete => 'Eliminar';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Eliminar a exceção $name? As suas chamadas voltam a seguir as regras do status.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Eliminar exceção';

  @override
  String get forwardingExceptionDeleted => 'Exceção eliminada.';

  @override
  String get forwardingExceptionDestination => 'Para onde vão as chamadas';

  @override
  String get forwardingExceptionEdit => 'Editar';

  @override
  String get forwardingExceptionEditTitle => 'Editar exceção';

  @override
  String get forwardingExceptionName => 'Nome';

  @override
  String get forwardingExceptionNameHint => 'Para a encontrar de novo, por exemplo Escritório de Hamburgo.';

  @override
  String get forwardingExceptionSave => 'Guardar exceção';

  @override
  String get forwardingExceptionSaved => 'Exceção guardada.';

  @override
  String get forwardingExceptionUnnamed => 'Sem nome';

  @override
  String get forwardingExceptionsEmpty => 'Sem exceções. Cada chamada segue as regras do status.';

  @override
  String get forwardingExceptionsNote =>
      'As exceções vêm antes das regras do status, por esta ordem. A primeira que corresponde ao chamador, ao número e à hora fica com a chamada.';

  @override
  String get forwardingExceptionsTitle => 'Exceções';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: chamadores externos';
  }

  @override
  String get forwardingFollowHours => 'Mudar o estado com o horário';

  @override
  String get forwardingFollowHoursHint => 'Um estado definido à mão vale até à próxima mudança do horário.';

  @override
  String get forwardingFrom => 'Das';

  @override
  String get forwardingHoursInvalid => 'Indique as duas horas, ou nenhuma, e duas horas diferentes.';

  @override
  String get forwardingHoursNote =>
      'Sem dias, conta todos os dias. Sem horas, conta o dia inteiro. As horas estão no fuso horário do departamento.';

  @override
  String get forwardingHoursTitle => 'Dias e horas';

  @override
  String get forwardingIgnoreRingGroups => 'Deixar-me fora das chamadas para grupos de toque';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: chamadores desta central';
  }

  @override
  String get forwardingLoadFailed => 'Não foi possível carregar.';

  @override
  String get forwardingMessage => 'Mensagem';

  @override
  String get forwardingMessageHint => 'Os outros veem-na junto ao seu status, por exemplo Volto às 14h.';

  @override
  String get forwardingMobileConfirm => 'Aceitar chamadas no telemóvel com 1';

  @override
  String get forwardingMobileConfirmHint =>
      'O telemóvel ouve um tom e aceita a chamada com 1. Se o correio de voz do telemóvel atender, a chamada conta como não atendida.';

  @override
  String get forwardingMobileNumber => 'Número de telemóvel';

  @override
  String get forwardingMobileNumberHint =>
      'O número para que O meu telemóvel liga. A chamada sai como uma que você faz, com o seu bloqueio de chamadas.';

  @override
  String get forwardingMobileTitle => 'O meu telemóvel';

  @override
  String get forwardingMultipleCalls => 'Aceitar mais chamadas durante uma chamada';

  @override
  String get forwardingMultipleCallsHint =>
      'Desligado: enquanto está numa chamada, as novas seguem a regra de ocupado.';

  @override
  String get forwardingNameCustom1 => 'Nome do primeiro status próprio';

  @override
  String get forwardingNameCustom2 => 'Nome do segundo status próprio';

  @override
  String get forwardingNamesNote => 'Os seus nomes para os dois status próprios. Vazio usa o nome da central.';

  @override
  String get forwardingNamesTitle => 'Nomes dos status';

  @override
  String get forwardingNoExtension =>
      'A sua conta não tem ramal, por isso não tem status nem reencaminhamento. Peça um a um administrador.';

  @override
  String get forwardingOfficeHoursTitle => 'Horário';

  @override
  String get forwardingPickPlace => 'Escolha um destino';

  @override
  String get forwardingPush => 'Avisar as apps de chamadas recebidas';

  @override
  String get forwardingQueues => 'Filas';

  @override
  String get forwardingQueuesHint =>
      'O que este estado faz aos teus inícios de sessão nas filas. Terminar sessão tira-te das filas e volta a ligar-te quando escolhes um estado que não termina sessão.';

  @override
  String get forwardingQueuesKeep => 'Deixar como estão';

  @override
  String get forwardingQueuesLogIn => 'Entrar nas minhas filas';

  @override
  String get forwardingQueuesLogOut => 'Sair das minhas filas';

  @override
  String get forwardingRebound => 'Voltar a tocar aqui se ninguém atender lá';

  @override
  String get forwardingRingDevices => 'Fazer tocar os meus dispositivos';

  @override
  String get forwardingRingDevicesHint => 'Desligado, cada chamada vai logo para a regra de sem resposta.';

  @override
  String get forwardingRingMobile => 'Fazer tocar o meu telemóvel ao mesmo tempo';

  @override
  String get forwardingRingMobileHint => 'Precisa de um número de telemóvel abaixo.';

  @override
  String get forwardingRingSeconds => 'Tempo de toque em segundos';

  @override
  String get forwardingRingSecondsHint =>
      'Quanto tempo os dispositivos tocam antes de uma chamada contar como não atendida. 0 usa o tempo do ramal.';

  @override
  String get forwardingRingSecondsInvalid => 'O tempo de toque é 0 ou de 5 a 600 segundos.';

  @override
  String get forwardingRulesNote =>
      'Escolha um status e diga para onde vão as suas chamadas. Os chamadores desta central e os externos podem ir para sítios diferentes.';

  @override
  String get forwardingRulesTitle => 'Reencaminhamento por status';

  @override
  String get forwardingSameForAll => 'Igual para todos os chamadores';

  @override
  String get forwardingSave => 'Guardar reencaminhamento';

  @override
  String get forwardingSaveFailed => 'Não foi possível guardar o reencaminhamento.';

  @override
  String get forwardingSaved => 'Reencaminhamento guardado.';

  @override
  String get forwardingSendTo => 'Enviar as chamadas para';

  @override
  String get forwardingSkipHolidays => 'Exceto nos feriados';

  @override
  String get forwardingStatusCustom1 => 'Almoço';

  @override
  String get forwardingStatusCustom2 => 'Viagem de trabalho';

  @override
  String get forwardingTargetBusy => 'Sinal de ocupado';

  @override
  String get forwardingTargetCallFlow => 'Fluxo de chamadas';

  @override
  String get forwardingTargetExtension => 'Outro ramal';

  @override
  String get forwardingTargetExternal => 'Número externo';

  @override
  String get forwardingTargetFax => 'Caixa de fax';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'Falta o ramal ou o número numa regra de $status.';
  }

  @override
  String get forwardingTargetMenu => 'Menu';

  @override
  String get forwardingTargetMissing => 'Escolha um ramal ou indique um número.';

  @override
  String get forwardingTargetMyMobile => 'O meu telemóvel';

  @override
  String get forwardingTargetNone => 'Para nenhum lado, terminar a chamada';

  @override
  String get forwardingTargetQueue => 'Fila';

  @override
  String get forwardingTargetRingGroup => 'Grupo de toque';

  @override
  String get forwardingTargetUnknown => 'Um destino que não podes ver';

  @override
  String get forwardingTargetVoicemail => 'Correio de voz';

  @override
  String get forwardingTo => 'Às';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Até $at, depois $status';
  }

  @override
  String get forwardingWhenBreak => 'Durante as pausas';

  @override
  String get forwardingWhenBusy => 'Se ocupado';

  @override
  String get forwardingWhenBusyHint => 'Quando não aceita mais chamadas ou recusa uma.';

  @override
  String get forwardingWhenClosed => 'Fora do horário de funcionamento';

  @override
  String get forwardingWhenHoliday => 'Em feriados';

  @override
  String get forwardingWhenNoAnswer => 'Se ninguém atender';

  @override
  String get forwardingWhenNoAnswerHint => 'Depois do tempo de toque, ou logo se nenhum dispositivo tocar.';

  @override
  String get forwardingWhenOpen => 'No horário de funcionamento';

  @override
  String get forwardingWhenTimes => 'Em dias e horas';

  @override
  String get forwardingWhenUnregistered => 'Se nenhum dispositivo estiver ligado';

  @override
  String get forwardingWhenUnregisteredHint =>
      'Quando nenhum dos seus telefones, apps ou telefones web tem sessão iniciada.';

  @override
  String get hold => 'Em espera';

  @override
  String get keypad => 'Teclado';

  @override
  String get knockAdmit => 'Admitir';

  @override
  String knockCount(String count) {
    return 'Em espera: $count';
  }

  @override
  String get knockDeny => 'Recusar';

  @override
  String get knockFailed => 'Não funcionou. Tente novamente.';

  @override
  String get knockJoin => 'Participar';

  @override
  String knockMore(String count) {
    return 'Mais $count a aguardar';
  }

  @override
  String get knockNone => 'Agora ninguém está à espera';

  @override
  String get knockNotice => 'Alguém aguarda a sua reunião';

  @override
  String get knockPersonal => 'Sala pessoal';

  @override
  String get knockTitle => 'Pessoas que aguardam as suas reuniões';

  @override
  String get microphone => 'Microfone';

  @override
  String get mute => 'Mudo';

  @override
  String get password => 'Palavra-passe';

  @override
  String get phoneDeviceDisabled =>
      'Este dispositivo está desligado para chamadas. Peça a um administrador que o ligue.';

  @override
  String get phoneDeviceRemoved =>
      'Este dispositivo foi removido. Ligue-se novamente para fazer e receber chamadas aqui.';

  @override
  String get phoneNoCalls => 'De momento não há chamadas neste dispositivo.';

  @override
  String get phoneReplaced => 'O telefone foi aberto noutra cópia desta aplicação.';

  @override
  String get phoneServerRefused => 'O servidor não aceitou este dispositivo.';

  @override
  String get phoneSetupCopy => 'Copiar ligação';

  @override
  String get phoneSetupExpired => 'A ligação de configuração expirou.';

  @override
  String get phoneSetupHide => 'Ocultar';

  @override
  String get phoneSetupLink => 'Ligação de configuração da aplicação';

  @override
  String get phoneSetupQr => 'Código QR de configuração da aplicação';

  @override
  String get phoneSetupReplace => 'Substituir';

  @override
  String get phoneSetupScan =>
      'Leia este código na aplicação NeoPBX. A ligação funciona uma vez e expira após cinco minutos.';

  @override
  String get phoneSetupShow => 'Mostrar código QR';

  @override
  String get phoneSetupTitle => 'Configurar a aplicação no telemóvel';

  @override
  String get phoneSignInUnreadable =>
      'A aplicação não consegue ler o início de sessão guardado. Desbloqueie o porta-chaves ou inicie sessão novamente.';

  @override
  String get pushCheckBattery =>
      'A poupança de bateria pode impedir as chamadas de tocar com o NeoPBX em segundo plano.';

  @override
  String get pushCheckDoNotDisturb =>
      'O Não incomodar retém as chamadas. Permite chamadas de qualquer pessoa para as ouvires tocar.';

  @override
  String get pushCheckFullScreen => 'As chamadas não podem ocupar o ecrã com o telefone bloqueado.';

  @override
  String get pushCheckMicrophone => 'O microfone está desativado para o NeoPBX. A outra pessoa não te ouve.';

  @override
  String get pushCheckNotifications =>
      'As notificações estão desativadas para o NeoPBX. Com a app fechada, as chamadas podem não aparecer.';

  @override
  String get pushChecksOk => 'Nada neste telefone impede as chamadas de tocar.';

  @override
  String get pushChecksText => 'Verifica se as chamadas chegam a este telefone com o NeoPBX fechado.';

  @override
  String get pushChecksTitle => 'Chamadas com a app fechada';

  @override
  String get pushEndedOffline => 'A chamada terminou enquanto este telefone estava offline.';

  @override
  String get pushNewFax => 'Novo fax';

  @override
  String get pushNewVoicemail => 'Nova mensagem de voz';

  @override
  String get pushOnlyWhileOpen =>
      'Esta versão não tem serviço de push, por isso as chamadas só chegam enquanto o NeoPBX está aberto.';

  @override
  String get pushProvisionalCaller => 'Chamada do NeoPBX';

  @override
  String get pushTestButton => 'Enviar uma chamada de teste para este telefone';

  @override
  String get pushTestCallName => 'Chamada de teste NeoPBX';

  @override
  String get pushTestLost =>
      'A chamada de teste saiu do sistema telefónico mas não chegou a este telefone. Verifica os pontos acima.';

  @override
  String get pushTestRang => 'A chamada de teste tocou neste telefone.';

  @override
  String get pushTestRefused =>
      'O serviço push recusou a chamada de teste. Pede ao teu administrador para verificar o relay push.';

  @override
  String get pushTestSent => 'Fecha a app ou bloqueia o telefone agora. A chamada de teste toca dentro de 10 segundos.';

  @override
  String get pushTestUnknown => 'O sistema telefónico não consegue dizer o que aconteceu à chamada de teste.';

  @override
  String get pushTestWaiting => 'A chamada de teste está a caminho.';

  @override
  String get queuesActionFailed => 'Não funcionou. Tente novamente.';

  @override
  String get queuesEndBreak => 'Terminar pausa';

  @override
  String get queuesLogInAll => 'Iniciar em todas';

  @override
  String get queuesLogOutAll => 'Terminar em todas';

  @override
  String get queuesLoggedIn => 'Com sessão iniciada';

  @override
  String queuesLoggedInTo(String name) {
    return 'Sessão iniciada em $name';
  }

  @override
  String get queuesMineFailed => 'Não foi possível carregar as suas filas.';

  @override
  String get queuesOnBreakSince => 'Em pausa desde';

  @override
  String get queuesStateAvailable => 'Livre';

  @override
  String get queuesStateBusy => 'Em chamada';

  @override
  String get queuesStateLoggedOut => 'Sem sessão';

  @override
  String get queuesStateOnBreak => 'Em pausa';

  @override
  String get queuesStateRinging => 'A tocar';

  @override
  String get queuesStateWrapUp => 'Pós-atendimento';

  @override
  String get queuesTakeBreak => 'Fazer uma pausa';

  @override
  String get queuesTitle => 'As minhas filas';

  @override
  String get readOnlyPage => 'Pode ver esta página, mas não a pode alterar.';

  @override
  String get recentAddContact => 'Adicionar aos contatos';

  @override
  String get recentAll => 'Todas';

  @override
  String get recentCallBack => 'Ligar de volta';

  @override
  String get recentContactsDenied =>
      'Permita o acesso aos contatos nas definições do telefone para guardar este número.';

  @override
  String get recentCopyNumber => 'Copiar número';

  @override
  String get recentDetailFailed => 'Não foi possível carregar os detalhes da chamada.';

  @override
  String get recentEarpiece => 'Auscultador';

  @override
  String get recentElsewhere => 'Atendida por outra pessoa';

  @override
  String get recentEmptyIncoming => 'Sem chamadas recebidas.';

  @override
  String get recentEmptyMissed => 'Sem chamadas perdidas.';

  @override
  String get recentEmptyOutgoing => 'Sem chamadas efetuadas.';

  @override
  String get recentEmptyText => 'As chamadas que fazes e atendes em qualquer dos teus dispositivos aparecem aqui.';

  @override
  String get recentEmptyTitle => 'Ainda sem chamadas';

  @override
  String get recentFactCall => 'Chamada';

  @override
  String get recentFactDevice => 'Dispositivo';

  @override
  String get recentFactLength => 'Duração';

  @override
  String get recentFactLine => 'Linha';

  @override
  String get recentFactQuality => 'Qualidade';

  @override
  String get recentFactQueue => 'Fila';

  @override
  String get recentFactWhen => 'Quando';

  @override
  String get recentHelpLine => 'Linha de apoio';

  @override
  String get recentHiddenNumber => 'Número oculto';

  @override
  String get recentIncoming => 'Recebida';

  @override
  String get recentLoadFailed => 'Não foi possível carregar as chamadas.';

  @override
  String get recentLoadMore => 'Carregar mais';

  @override
  String get recentMissed => 'Perdida';

  @override
  String get recentMissedAsFax => 'Chamada perdida, parecia uma máquina de fax';

  @override
  String get recentNoExtension => 'A sua conta ainda não tem extensão.';

  @override
  String get recentOpenDialPad => 'Abrir o teclado';

  @override
  String get recentOutgoing => 'Efetuada';

  @override
  String get recentPause => 'Pausar';

  @override
  String get recentPlay => 'Reproduzir';

  @override
  String get recentPlayerFailed => 'Não foi possível tocar o áudio.';

  @override
  String get recentPosition => 'Posição';

  @override
  String get recentRecordingForbidden => 'Não pode ouvir gravações neste servidor.';

  @override
  String get recentRecordingProcessing => 'A gravação está a ser preparada.';

  @override
  String get recentRecordingTitle => 'Gravação';

  @override
  String get recentSavedContact => 'Guardado nos contatos';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Interlocutor $channel';
  }

  @override
  String get recentSummaryTitle => 'Resumo';

  @override
  String get recentTranscribe => 'Transcrever';

  @override
  String get recentTranscriptLoadFailed => 'Não foi possível carregar a transcrição.';

  @override
  String get recentTranscriptNone => 'Não há transcrição.';

  @override
  String get recentTranscriptPending => 'A transcrição está a ser feita.';

  @override
  String get recentTranscriptSilent => 'Ninguém falou.';

  @override
  String get recentTranscriptTitle => 'Transcrição';

  @override
  String get record => 'Gravar';

  @override
  String get recordingsActionFailed => 'Não funcionou. Tente de novo.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from para $to';
  }

  @override
  String get recordingsDelete => 'Excluir';

  @override
  String get recordingsDeleteConfirm => 'A gravação é excluída no servidor e no arquivo. Isso não pode ser desfeito.';

  @override
  String get recordingsDeleteTitle => 'Excluir esta gravação?';

  @override
  String get recordingsEmpty => 'Nenhuma chamada foi gravada ainda.';

  @override
  String get recordingsLoadFailed => 'Não foi possível carregar as gravações.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: não gravado';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: não gravado a partir de $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: não gravado de $from a $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: não gravado até $to';
  }

  @override
  String get recordingsNotPlayable => 'Esta gravação não tem arquivo para tocar.';

  @override
  String get recordingsTitle => 'Gravações';

  @override
  String get recoveryCode => 'Código de recuperação';

  @override
  String get refresh => 'Atualizar';

  @override
  String get retry => 'Tentar novamente';

  @override
  String get save => 'Guardar';

  @override
  String get sessionsAppHeading => 'Sessões de aplicações';

  @override
  String get sessionsBrowserHeading => 'Sessões do navegador';

  @override
  String get sessionsBrowserWebOnly => 'As sessões do navegador só podem ser vistas e terminadas na consola web.';

  @override
  String get sessionsEmpty => 'Não há sessões.';

  @override
  String get sessionsEnd => 'Terminar';

  @override
  String get sessionsEndFailed => 'Não foi possível terminar a sessão.';

  @override
  String get sessionsEndThisPhone =>
      'Isto termina a sessão deste telefone nesta central. Podes iniciar sessão novamente mais tarde.';

  @override
  String sessionsLastSeen(String time) {
    return 'Última atividade: $time';
  }

  @override
  String get sessionsLoadFailed => 'Não foi possível carregar as sessões.';

  @override
  String get sessionsOwnNote => 'Onde a sua conta tem sessão iniciada agora.';

  @override
  String get sessionsSignOutEverywhere => 'Terminar sessão em todo o lado…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Todas as sessões da sua conta terminam, também esta. Depois inicia sessão novamente.';

  @override
  String sessionsStartedAt(String date) {
    return 'Sessão iniciada $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Sessão iniciada $date a partir de $ip';
  }

  @override
  String get sessionsTitle => 'Sessões';

  @override
  String get sessionsUnknownDevice => 'Navegador desconhecido';

  @override
  String get settingsAbout => 'Acerca';

  @override
  String get settingsAllowNotifications => 'Permitir notificações';

  @override
  String get settingsAppLock => 'Bloqueio da aplicação';

  @override
  String get settingsAppLock15m => '15 minutos';

  @override
  String get settingsAppLock1m => '1 minuto';

  @override
  String get settingsAppLock30m => '30 minutos';

  @override
  String get settingsAppLock5m => '5 minutos';

  @override
  String get settingsAppLockAfter => 'Bloquear após';

  @override
  String get settingsAppLockHint =>
      'Bloqueia a abertura da aplicação com impressão digital, reconhecimento facial ou o bloqueio de ecrã do telefone e oculta o conteúdo no alternador de aplicações. As chamadas recebidas e as notificações continuam a aparecer.';

  @override
  String get settingsAppLockImmediately => 'Imediatamente';

  @override
  String get settingsAppLockUnavailable =>
      'Configura primeiro a impressão digital, o reconhecimento facial ou o bloqueio de ecrã nas definições do telefone.';

  @override
  String get settingsAppLockedReason => 'Desbloquear o NeoPBX';

  @override
  String get settingsAppLockedTitle => 'O NeoPBX está bloqueado';

  @override
  String get settingsAppUnlock => 'Desbloquear';

  @override
  String get settingsAppearance => 'Aspeto';

  @override
  String get settingsCallWaiting => 'Chamada em espera';

  @override
  String get settingsCalls => 'Chamadas';

  @override
  String get settingsClose => 'Fechar definições';

  @override
  String get settingsDefaultRoute => 'Saída de áudio predefinida';

  @override
  String get settingsDeviceOffline => 'Offline';

  @override
  String get settingsDeviceOnline => 'Online';

  @override
  String get settingsDevicesEmpty => 'Sem dispositivos registados.';

  @override
  String get settingsDevicesHeading => 'Dispositivos registados';

  @override
  String get settingsDevicesNoPermission =>
      'Apenas administradores podem ver os dispositivos deste sistema telefónico.';

  @override
  String get settingsDiagnostics => 'Guardar diagnóstico';

  @override
  String get settingsDiagnosticsFailed => 'Não foi possível guardar o ficheiro de diagnóstico.';

  @override
  String get settingsDiagnosticsHint => 'Escreve um ficheiro sem tokens, números de telefone nem nomes.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Diagnóstico guardado em $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Se uma chamada correu mal, guarde isto logo a seguir e envie o ficheiro a quem gere o vosso sistema telefónico.';

  @override
  String get settingsForwarding => 'Reencaminhamento';

  @override
  String get settingsForwardingTitle => 'Estado e reencaminhamento';

  @override
  String get settingsGallery => 'Galeria de componentes';

  @override
  String get settingsInputLevel => 'Nível de entrada';

  @override
  String get settingsLanguage => 'Idioma';

  @override
  String get settingsLicences => 'Licenças';

  @override
  String get settingsLicencesNotices => 'Avisos de terceiros';

  @override
  String get settingsLicencesPackages => 'Pacotes';

  @override
  String get settingsMoveDown => 'Mover para baixo';

  @override
  String get settingsMoveUp => 'Mover para cima';

  @override
  String get settingsNoiseDefault => 'Redução de ruído por predefinição';

  @override
  String get settingsNotifications => 'Notificações';

  @override
  String get settingsNotifyCalls => 'Chamadas recebidas';

  @override
  String get settingsNotifyFax => 'Faxes';

  @override
  String get settingsNotifyHidePreview => 'Ocultar remetente e texto da mensagem';

  @override
  String get settingsNotifyHidePreviewHint => 'Mostra apenas NeoPBX e Nova mensagem, sem resposta rápida.';

  @override
  String get settingsNotifyMeetings => 'Reuniões';

  @override
  String get settingsNotifyMessages => 'Mensagens';

  @override
  String get settingsNotifyMissed => 'Chamadas não atendidas';

  @override
  String get settingsNotifyOngoing => 'Chamadas em curso';

  @override
  String get settingsNotifyPermissionOff => 'As notificações estão desativadas nas definições do telefone.';

  @override
  String get settingsNotifyVoicemail => 'Correio de voz';

  @override
  String get settingsOpenPhoneSettings => 'Abrir definições do telefone';

  @override
  String get settingsPermissionDefault => 'Ainda não pedido';

  @override
  String get settingsPermissionDenied => 'Bloqueado';

  @override
  String get settingsPermissionGranted => 'Permitido';

  @override
  String get settingsPhoneCallList => 'Mostrar chamadas no histórico do telefone';

  @override
  String get settingsPhoneSystemActive => 'O teclado liga a partir daqui';

  @override
  String get settingsPhoneSystemName => 'Nome neste telefone';

  @override
  String get settingsPhoneSystemRename => 'Renomear';

  @override
  String get settingsPhoneSystemRenameTitle => 'Renomear sistema telefónico';

  @override
  String get settingsPlayTone => 'Reproduzir o toque';

  @override
  String get settingsRemove => 'Remover deste telefone';

  @override
  String get settingsRemoveEmergency => 'Há uma chamada de emergência em curso. Desligue primeiro.';

  @override
  String get settingsRemoveText =>
      'A app termina a sessão e esquece esta central. Podes adicioná-la de novo mais tarde.';

  @override
  String settingsRemoveTitle(String name) {
    return 'Remover $name?';
  }

  @override
  String get settingsRingTone => 'Toque';

  @override
  String get settingsRingToneSystem => 'Predefinição do telefone';

  @override
  String get settingsRouteBluetooth => 'Bluetooth ou auscultadores';

  @override
  String get settingsRouteEarpiece => 'Telefone';

  @override
  String get settingsRouteSpeaker => 'Altifalante';

  @override
  String get settingsRunSetup => 'Executar configuração novamente';

  @override
  String get settingsSameAsPhone => 'Igual ao telefone';

  @override
  String get settingsSecurity => 'Segurança';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: servidor $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: versão indisponível';
  }

  @override
  String get settingsSessionsAndDevices => 'Sessões e dispositivos';

  @override
  String get settingsSessionsThisPhone => 'Este telefone';

  @override
  String get settingsSignInAgain => 'Iniciar sessão de novo';

  @override
  String get settingsSignOutAfterCall => 'Termina a sessão quando a chamada terminar.';

  @override
  String get settingsSignOutNotDeleted =>
      'Sessão terminada. Ainda não foi possível apagar o início de sessão guardado deste dispositivo. O NeoPBX vai tentar novamente.';

  @override
  String get settingsSignOutPhone => 'Terminar sessão neste telefone';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Deixas de receber chamadas de $name neste telefone até iniciares sessão novamente.';
  }

  @override
  String get settingsSmartPaste => 'Colagem inteligente';

  @override
  String get settingsSmartPasteHint =>
      'Sugerir ligar ou colar quando a área de transferência tiver um número de telefone.';

  @override
  String get settingsStaySignedIn => 'Manter a sessão';

  @override
  String get settingsStopTest => 'Parar';

  @override
  String get settingsTestMic => 'Testar o microfone';

  @override
  String get settingsTestSpeaker => 'Reproduzir um som de teste';

  @override
  String get settingsTitle => 'Definições';

  @override
  String get settingsToneBright => 'Vivo';

  @override
  String get settingsToneChord => 'Acorde';

  @override
  String get settingsToneClassic => 'Clássico';

  @override
  String get settingsToneSoft => 'Suave';

  @override
  String settingsVersion(String version) {
    return 'Versão $version';
  }

  @override
  String get settingsVibration => 'Vibração';

  @override
  String get setupAudioText => 'Diz algo. A barra move-se quando o microfone te ouve.';

  @override
  String get setupAudioTitle => 'Testa o áudio';

  @override
  String get setupMicAllow => 'Permitir microfone';

  @override
  String get setupMicAllowed => 'Microfone permitido.';

  @override
  String get setupMicText =>
      'O NeoPBX precisa do microfone para fazer e atender chamadas. O áudio só é enviado durante uma chamada.';

  @override
  String get setupNotificationsAllowed => 'Notificações permitidas.';

  @override
  String get setupNotificationsText =>
      'O NeoPBX usa notificações para te avisar de chamadas recebidas, mensagens e correio de voz.';

  @override
  String get setupPlayTestSound => 'Reproduzir som de teste';

  @override
  String get setupSkip => 'Ignorar';

  @override
  String get setupStart => 'Começar';

  @override
  String setupStep(String current, String total) {
    return 'Passo $current de $total';
  }

  @override
  String get setupSystemText =>
      'As chamadas do teclado passam por este sistema telefónico. Podes adicionar outro mais tarde nas Definições.';

  @override
  String get setupSystemTitle => 'Escolhe o teu sistema telefónico';

  @override
  String get signIn => 'Entrar';

  @override
  String get signInAddressNotAllowed => 'Não é possível aceder a esta central a partir do seu endereço.';

  @override
  String get signInCode => 'Código';

  @override
  String get signInCodeText =>
      'Abre a tua app de autenticação e introduz os seis dígitos que ela mostra para esta central.';

  @override
  String get signInCodeTitle => 'Introduz o código';

  @override
  String get signInEnrolAccountNote =>
      'Certifica-te de que confias nesta central antes de continuar. Este telefone vai iniciar sessão na conta que criou o código.';

  @override
  String get signInEnrolCameraDenied =>
      'Permite o acesso à câmara nas definições do telefone para ler um código QR ou importa um ficheiro de configuração.';

  @override
  String get signInEnrolCameraUnavailable =>
      'Não há câmara disponível neste dispositivo. Importa um ficheiro de configuração.';

  @override
  String get signInEnrolConfirm => 'Iniciar sessão nesta central';

  @override
  String get signInEnrolExpired =>
      'Este código de configuração expirou ou já foi usado. Cria um novo na consola web e tenta novamente.';

  @override
  String get signInEnrolInvalid => 'Esse código ou ficheiro de configuração não é válido.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Este telefone já tem $account nesta central. Continuar substitui esse início de sessão.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Central: $host';
  }

  @override
  String get signInEnrolTitle => 'Confirmar configuração';

  @override
  String get signInErrorUnknown => 'Algo correu mal. Tenta de novo.';

  @override
  String get signInImportFile => 'Importar ficheiro de configuração';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Conta: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Este código não funciona. Peça um novo a quem o deu a você.';

  @override
  String get signInInviteNeedsBrowser =>
      'Este sistema telefônico pede um segundo fator que este app não consegue configurar. Abra o link num navegador para escolher a senha e depois entre aqui.';

  @override
  String get signInInviteNote =>
      'Continue só se for você e confiar neste sistema telefônico. A seguir escolhe como entra.';

  @override
  String get signInInviteTitle => 'O seu convite';

  @override
  String get signInMustEnrol =>
      'A tua central pede primeiro um segundo fator. Configura-o na consola web e depois inicia sessão aqui.';

  @override
  String get signInNoKeyring =>
      'Este computador não tem um porta-chaves para guardar o teu início de sessão em segurança. Configura o GNOME Keyring ou o KWallet e tenta novamente.';

  @override
  String get signInNoMethods => 'Esta central não oferece nenhuma forma de iniciar sessão nesta app.';

  @override
  String get signInOtherAddress => 'Usar outro endereço';

  @override
  String get signInPasskey => 'Iniciar sessão com uma chave de acesso';

  @override
  String get signInPasskeyFailed => 'O início de sessão com a chave de acesso não funcionou.';

  @override
  String get signInPasskeyNone => 'Não foi encontrada nenhuma chave de acesso para esta central neste telefone.';

  @override
  String signInPresetServer(String host) {
    return 'O administrador definiu este servidor: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Iniciar sessão com $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'O início de sessão através de $name não terminou.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Esta central ainda não consegue iniciar a sessão da app através de $name. Inicia sessão com a tua palavra-passe ou fala com o teu administrador.';
  }

  @override
  String get signInRecoverySaved => 'Já os guardei';

  @override
  String get signInRecoveryText =>
      'Cada código permite entrar uma vez se perder este telefone. Guarde-os num lugar seguro. Só os vê agora.';

  @override
  String get signInRecoveryTitle => 'Guarde os seus códigos de recuperação';

  @override
  String get signInScanQr => 'Ler código QR';

  @override
  String get signInSessionAfterCall => 'A sua sessão terminou. Inicie sessão novamente depois desta chamada.';

  @override
  String get signInSessionEnded => 'A tua sessão terminou no servidor, por isso tens de iniciar sessão novamente.';

  @override
  String get signInSessionMigrated =>
      'Esta app atualizou o início de sessão, por isso tens de iniciar sessão novamente.';

  @override
  String get signInSessionNotSaved =>
      'Não foi possível guardar o novo início de sessão neste dispositivo. Desbloqueie o dispositivo ou o seu porta-chaves, verifique o armazenamento e inicie sessão novamente.';

  @override
  String get signInSessionReused =>
      'Uma cópia antiga deste início de sessão foi usada, por isso foi encerrada por segurança. Inicie sessão novamente e verifique em Sessões se há dispositivos que não conhece.';

  @override
  String get signInSessionUnknown =>
      'Este sistema telefónico já não reconhece este início de sessão. Inicie sessão novamente.';

  @override
  String get signInSetupNewPassword => 'Nova senha';

  @override
  String get signInSetupPasskey => 'Usar uma chave de acesso neste telefone';

  @override
  String get signInSetupPasswordMismatch => 'As duas senhas são diferentes.';

  @override
  String get signInSetupRepeatPassword => 'Repita a senha';

  @override
  String get signInSetupSavePassword => 'Guardar senha';

  @override
  String get signInSetupText =>
      'A partir de agora entra com isto. Mais ninguém o fica a saber, nem o seu administrador.';

  @override
  String get signInSetupTitle => 'Escolha como vai entrar';

  @override
  String signInTitle(String name) {
    return 'Iniciar sessão em $name';
  }

  @override
  String get signInUseAppCode => 'Usar o código da app';

  @override
  String get signInUseRecovery => 'Usar um código de recuperação';

  @override
  String get signOut => 'Terminar sessão';

  @override
  String get speaker => 'Altifalante';

  @override
  String get speechMakeTranscript => 'Transcrever';

  @override
  String get speechMakeTranscriptAgain => 'Transcrever de novo';

  @override
  String get speechSummaryPending => 'O resumo está a ser escrito.';

  @override
  String get speechSummaryTitle => 'Resumo';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Sem transcrição: $reason';
  }

  @override
  String get speechTranscriptPending => 'A transcrição está a ser feita.';

  @override
  String get speechTranscriptSilent => 'Ninguém falou.';

  @override
  String get speechTranscriptTitle => 'Transcrição';

  @override
  String get statusActive => 'Ativa';

  @override
  String get statusAvailable => 'Disponível';

  @override
  String get statusAvailableDetail => 'As chamadas tocam em todos os teus dispositivos';

  @override
  String get statusAway => 'Ausente';

  @override
  String get statusAwayDetail => 'As chamadas continuam a tocar, a equipa vê que estás ausente';

  @override
  String statusChange(String status) {
    return 'O teu estado: $status. Mudar estado';
  }

  @override
  String get statusClear => 'Limpar estado';

  @override
  String get statusCustomTime => 'Escolher hora';

  @override
  String get statusDnd => 'Não incomodar';

  @override
  String get statusDndDetail => 'As chamadas vão para o correio de voz';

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
  String get statusNoRingDetail => 'As chamadas não tocam nos teus dispositivos';

  @override
  String get statusRevertTo => 'Depois voltar para';

  @override
  String get statusSave => 'Guardar';

  @override
  String get statusTitle => 'O teu estado';

  @override
  String statusUntilShort(String time) {
    return 'até $time';
  }

  @override
  String get stayChannel => 'Ligação';

  @override
  String get stayConnecting => 'A ligar';

  @override
  String stayMissed(String time) {
    return 'O NeoPBX estava parado. As chamadas não tocam desde $time.';
  }

  @override
  String get stayOffline => 'As chamadas não tocam agora';

  @override
  String get stayOpenAgain => 'Abre o NeoPBX para voltar a ligar.';

  @override
  String get stayReady => 'Pronto para chamadas';

  @override
  String get staySetting => 'Manter a ligação para chamadas';

  @override
  String get staySettingText =>
      'Esta app não tem serviço push, por isso mantém-se ligada para tocar mesmo fechada. Isso gasta bateria.';

  @override
  String staySystemsAway(String names) {
    return 'Sem ligação a $names';
  }

  @override
  String get stepUpCode => 'Código da sua aplicação';

  @override
  String get stepUpCodeHint => 'Ou um dos seus códigos de recuperação.';

  @override
  String get stepUpCodeRequired => 'Introduza o código.';

  @override
  String get stepUpConfirm => 'Confirmar';

  @override
  String get stepUpFailed => 'A palavra-passe ou o código está errado.';

  @override
  String get stepUpMessage => 'Esta alteração precisa novamente da sua palavra-passe.';

  @override
  String get stepUpPasskey => 'Usar uma chave de acesso';

  @override
  String get stepUpPasskeyFailed => 'Não funcionou. Uma chave de segurança sem PIN também precisa da palavra-passe.';

  @override
  String get stepUpPassword => 'A sua palavra-passe';

  @override
  String get stepUpPasswordRequired => 'Introduza a sua palavra-passe.';

  @override
  String stepUpProvider(String name) {
    return 'Confirme em $name que é você. Isso abre no seu navegador e depois volta à app.';
  }

  @override
  String get stepUpProviderContinue => 'Continuar';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Nenhum navegador deste dispositivo conseguiu abrir $name. Instale ou ative um navegador e tente novamente.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name confirmou que é você, mas não disse quando iniciou sessão, por isso o NeoPBX não pode aceitar. Um administrador tem de fazer com que $name envie a hora de início de sessão.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name não pediu que iniciasse sessão de novo, por isso não conseguiu confirmar que é você. Termine a sessão em $name, inicie sessão lá de novo e tente outra vez.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Iniciou sessão em $name como outra pessoa. Inicie sessão lá com a sua conta e tente de novo.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name não confirmou que é você. O início de sessão lá foi cancelado ou recusado.';
  }

  @override
  String get stepUpProviderSignedOut =>
      'A sua sessão terminou entretanto. Inicie sessão de novo e faça a alteração outra vez.';

  @override
  String get stepUpProviderTooLate => 'A confirmação demorou demasiado. Tente de novo.';

  @override
  String stepUpProviderUnavailable(String name) {
    return 'Não é possível contactar $name neste momento. Tente de novo daqui a pouco.';
  }

  @override
  String get stepUpTitle => 'Confirme que é você';

  @override
  String get stop => 'Parar';

  @override
  String get systemsAdd => 'Adicionar uma central telefónica';

  @override
  String systemsDetail(String name, String number) {
    return '$name, extensão $number';
  }

  @override
  String get systemsHeading => 'Centrais telefónicas';

  @override
  String get systemsSignedOut => 'Sessão terminada';

  @override
  String get systemsTitle => 'Central telefónica';

  @override
  String get tabsChat => 'Chat';

  @override
  String get tabsContacts => 'Contactos';

  @override
  String get tabsFax => 'Fax';

  @override
  String get tabsRecent => 'Recentes';

  @override
  String tabsRecentCount(String count) {
    return 'Recentes ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Recentes, $count perdidas';
  }

  @override
  String get tabsTeam => 'Equipa';

  @override
  String get tabsVoicemail => 'Correio de voz';

  @override
  String get teamAllDepartments => 'Todos os departamentos';

  @override
  String get teamChatAction => 'Chat';

  @override
  String get teamDepartment => 'Departamento';

  @override
  String get teamEmptyText => 'Os teus colegas e o estado deles aparecem aqui.';

  @override
  String get teamEmptyTitle => 'Sem colegas para mostrar';

  @override
  String get teamEveryone => 'Todos';

  @override
  String teamExtensionLine(String number) {
    return 'Extensão $number';
  }

  @override
  String get teamFavourite => 'Favorito';

  @override
  String get teamFavouriteFailed => 'Não foi possível guardar o favorito. Tente novamente.';

  @override
  String get teamFavourites => 'Favoritos';

  @override
  String get teamFavouritesOnly => 'Mostrar apenas favoritos';

  @override
  String get teamLoadFailed => 'Não foi possível carregar os colegas.';

  @override
  String get teamNobodyMatches => 'Ninguém na equipa corresponde.';

  @override
  String get teamNumbers => 'Números';

  @override
  String get teamPresenceOffline => 'Offline';

  @override
  String get teamPresenceOnCall => 'Em chamada';

  @override
  String get teamPresenceOnHold => 'Em espera';

  @override
  String get teamPresenceRinging => 'A tocar';

  @override
  String get teamQueueBreak => 'Em pausa';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, ninguém em espera';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count em espera';
  }

  @override
  String get teamSearch => 'Pesquisar na equipa';

  @override
  String get teamStatusCustom1 => 'Almoço';

  @override
  String get teamStatusCustom2 => 'Viagem de trabalho';

  @override
  String get teamStatusNote => 'Estado';

  @override
  String get themeDark => 'Escuro';

  @override
  String get themeLight => 'Claro';

  @override
  String get today => 'Hoje';

  @override
  String get undo => 'Anular';

  @override
  String get updateAllow => 'O Android pergunta uma vez se o NeoPBX pode instalar as suas próprias atualizações.';

  @override
  String get updateAllowButton => 'Permitir';

  @override
  String get updateBlocked => 'Este telefone não permite a atualização. Pergunta ao teu administrador.';

  @override
  String get updateBusy => 'Não durante uma chamada nem enquanto um fax é enviado. Tenta de novo depois.';

  @override
  String get updateByAdmin => 'O teu administrador atualiza esta app.';

  @override
  String updateDeveloper(String version) {
    return 'O Android não aceitou a versão $version: a Google ainda não conhece o programador. As opções de programador do telefone podem permitir estas apps.';
  }

  @override
  String get updateInstall => 'Atualizar';

  @override
  String get updateInstallText =>
      'O NeoPBX fecha por um momento. As chamadas voltam a tocar logo depois, mesmo antes de o abrires.';

  @override
  String get updateLook => 'Procurar atualizações';

  @override
  String get updateLooking => 'A procurar atualizações…';

  @override
  String get updateNetwork =>
      'O Android não conseguiu verificar a atualização. Liga o telefone à internet e tenta de novo.';

  @override
  String get updateNoPackage => 'A nova versão não tem um pacote para este dispositivo.';

  @override
  String get updateNoSpace => 'Não há espaço suficiente neste telefone para a atualização.';

  @override
  String get updateOtherApp => 'A app que instalou o NeoPBX também o atualiza.';

  @override
  String get updateOwnBuild => 'Esta cópia não foi feita pelo NeoPBX, por isso não recebe as suas atualizações.';

  @override
  String updateReady(String version) {
    return 'A versão $version está pronta.';
  }

  @override
  String get updateTitle => 'Atualizações';

  @override
  String get updateUpToDate => 'O NeoPBX está atualizado.';

  @override
  String updateWaitsWifi(String version) {
    return 'Saiu a versão $version. É transferida quando o telefone estiver em Wi-Fi.';
  }

  @override
  String get updateWifiOnly => 'Transferir só por Wi-Fi';

  @override
  String get username => 'Nome de utilizador';

  @override
  String get voicemailAccessDenied => 'Não tens permissão para ver ou alterar esta caixa de correio de voz.';

  @override
  String get voicemailActionFailed => 'Não funcionou. Tente de novo.';

  @override
  String get voicemailActiveGreeting => 'Saudação ativa';

  @override
  String get voicemailAudioFailed => 'Não foi possível reproduzir a gravação. Tenta novamente.';

  @override
  String get voicemailAudioOutput => 'Saída de áudio';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Saída de áudio: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Desligada: quem liga não pode deixar mensagens';

  @override
  String get voicemailBoxPicker => 'Caixa postal';

  @override
  String get voicemailCallBack => 'Retornar a ligação';

  @override
  String get voicemailChatUnavailable => 'Não foi possível abrir o chat com este colega.';

  @override
  String get voicemailColCaller => 'Quem ligou';

  @override
  String get voicemailColLength => 'Duração';

  @override
  String get voicemailColReceived => 'Recebida';

  @override
  String get voicemailDelete => 'Excluir mensagem';

  @override
  String get voicemailDeletedDone => 'A mensagem foi excluída.';

  @override
  String get voicemailDeliveryAttach => 'Um e-mail com a gravação';

  @override
  String get voicemailDeliveryAttachDelete => 'Um e-mail com a gravação e depois excluí-la';

  @override
  String get voicemailDeliveryNone => 'Nenhum e-mail';

  @override
  String get voicemailDeliveryNotify => 'Um e-mail com um link';

  @override
  String get voicemailEarpiece => 'Auscultador';

  @override
  String get voicemailEmptyFiltered => 'Nenhuma mensagem corresponde ao filtro.';

  @override
  String get voicemailEmptyText => 'As mensagens para ti e as caixas que podes ouvir aparecem aqui.';

  @override
  String get voicemailEmptyTitle => 'Sem mensagens';

  @override
  String get voicemailFilterAll => 'Todas';

  @override
  String get voicemailFilterHeard => 'Ouvidas';

  @override
  String get voicemailFilterNew => 'Novas';

  @override
  String get voicemailForward => 'Encaminhar';

  @override
  String get voicemailForwardHint => 'A caixa postal recebe uma cópia; esta mantém a mensagem.';

  @override
  String get voicemailForwardPick => 'Escolha uma caixa postal';

  @override
  String get voicemailForwardTitle => 'Encaminhar a mensagem';

  @override
  String voicemailForwardedDone(String box) {
    return 'Uma cópia foi para $box.';
  }

  @override
  String get voicemailGreetingBusy => 'Em ligação';

  @override
  String get voicemailGreetingBusyHint => 'Toca enquanto você está em outra ligação.';

  @override
  String get voicemailGreetingByPhone => 'Gravada pelo telefone';

  @override
  String get voicemailGreetingDefault => 'Mensagem padrão';

  @override
  String get voicemailGreetingDelete => 'Excluir saudação';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Excluir a saudação $greeting? A mensagem padrão volta a tocar.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Excluir esta saudação?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'A saudação $greeting foi excluída.';
  }

  @override
  String get voicemailGreetingName => 'Seu nome';

  @override
  String get voicemailGreetingNameHint => 'Falado na mensagem padrão no lugar do número.';

  @override
  String get voicemailGreetingRecordedState => 'Gravada';

  @override
  String get voicemailGreetingTemporary => 'Temporária';

  @override
  String get voicemailGreetingTemporaryHint =>
      'Toca no lugar das outras enquanto estiver ligada, por exemplo nas férias.';

  @override
  String get voicemailGreetingUnavailable => 'Indisponível';

  @override
  String get voicemailGreetingUnavailableHint => 'Toca quando ninguém atende ou nenhum telefone está online.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'A saudação $greeting foi salva.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Enviada';

  @override
  String get voicemailGreetingsFailed => 'Não foi possível carregar as saudações.';

  @override
  String get voicemailGroupAdmin => 'Caixa postal';

  @override
  String get voicemailGroupMenu => 'Menu de acesso';

  @override
  String get voicemailGroupMenuDesc => 'Disque *97 num telefone, ou ligue de fora e informe a caixa postal e o PIN.';

  @override
  String get voicemailGroupTemporary => 'Saudação temporária';

  @override
  String get voicemailHeadphones => 'Auscultadores';

  @override
  String get voicemailLanguageDe => 'Alemão';

  @override
  String get voicemailLanguageDefault => 'Como o departamento';

  @override
  String get voicemailLanguageEn => 'Inglês';

  @override
  String get voicemailListFailed => 'Não foi possível carregar as mensagens.';

  @override
  String get voicemailListen => 'Ouvir';

  @override
  String get voicemailLoadFailed => 'Não foi possível carregar suas caixas postais.';

  @override
  String get voicemailLoadMore => 'Mostrar mais';

  @override
  String get voicemailLockedUntil => 'Bloqueada após PINs errados até';

  @override
  String get voicemailMailAddressInvalid => 'Introduz um endereço de e-mail válido ou deixa em branco.';

  @override
  String get voicemailMarkHeard => 'Marcar como ouvida';

  @override
  String get voicemailMarkNew => 'Marcar como nova';

  @override
  String get voicemailMicDeniedText =>
      'O NeoPBX precisa do microfone para gravar uma saudação. Ativa o Microfone para o NeoPBX nas definições do telefone e tenta novamente.';

  @override
  String voicemailNewCount(String count) {
    return '$count novas';
  }

  @override
  String get voicemailNoBox => 'Sua conta não tem ramal, então não tem caixa postal.';

  @override
  String get voicemailNoForwardTargets => 'Não há outra caixa disponível para reencaminhar.';

  @override
  String get voicemailPause => 'Pausar';

  @override
  String get voicemailPinAgain => 'O mesmo PIN de novo';

  @override
  String get voicemailPinChange => 'Alterar PIN…';

  @override
  String get voicemailPinChoose => 'Escolher um PIN…';

  @override
  String get voicemailPinInvalid => 'Introduz entre 4 e 12 dígitos.';

  @override
  String get voicemailPinMismatch => 'Os dois PINs não são iguais.';

  @override
  String get voicemailPinNew => 'Novo PIN';

  @override
  String get voicemailPinRules =>
      'Só dígitos, pelo menos quatro. Dígitos repetidos, sequências como 1234 e o número do ramal são recusados.';

  @override
  String get voicemailPinSave => 'Salvar PIN';

  @override
  String get voicemailPinSaved => 'O PIN foi salvo.';

  @override
  String get voicemailPinSetHelp => 'A caixa postal tem um PIN.';

  @override
  String get voicemailPinUnsetHelp => 'Sem PIN, a caixa postal só abre a partir dos seus próprios telefones.';

  @override
  String get voicemailPlay => 'Reproduzir';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Velocidade de reprodução: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Gravar novamente';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'Gravar $greeting';
  }

  @override
  String get voicemailRecording => 'A gravar';

  @override
  String get voicemailScrubPosition => 'Posição na mensagem';

  @override
  String get voicemailSelectMessage => 'Seleciona uma mensagem para ouvir e ler a transcrição.';

  @override
  String get voicemailSetDelivery => 'E-mail sobre novas mensagens';

  @override
  String get voicemailSetDeliveryHelp => 'Vai para o endereço abaixo, senão para o endereço da conta.';

  @override
  String get voicemailSetEnabled => 'Quem liga pode deixar mensagens';

  @override
  String get voicemailSetEnabledHelp => 'Desligado: ninguém chega à caixa postal e a luz de mensagem fica apagada.';

  @override
  String get voicemailSetLanguage => 'Idioma das mensagens faladas';

  @override
  String get voicemailSetLanguageHelp => 'O que quem liga e o menu de acesso ouvem.';

  @override
  String get voicemailSetLocked => 'Bloqueio';

  @override
  String get voicemailSetMailAddress => 'Endereço de e-mail';

  @override
  String get voicemailSetMailAddressHelp => 'Vazio: o endereço da sua conta.';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => 'Dizer quem ligou antes de uma mensagem';

  @override
  String get voicemailSetPlayReceivedAt => 'Dizer quando uma mensagem chegou';

  @override
  String get voicemailSetSkipPin => 'Sem PIN nos meus próprios telefones';

  @override
  String get voicemailSetSkipPinHelp => '*97 num dos seus dispositivos abre a caixa postal na hora.';

  @override
  String get voicemailSetTakeUnanswered => 'Receber ligações não atendidas';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Quando nenhuma regra de desvio pega uma ligação não atendida, ocupada ou sem telefone, ela termina aqui.';

  @override
  String get voicemailSetTemporary => 'Tocar a saudação temporária';

  @override
  String get voicemailSetTemporaryHelp => 'Quem liga a ouve no lugar das outras saudações.';

  @override
  String get voicemailSetTemporaryMissing => 'Primeiro grave ou envie uma saudação temporária.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'As definições da caixa foram alteradas entretanto. Mostra-se agora o estado atual; faz a tua alteração de novo.';

  @override
  String get voicemailSettingsSaved => 'Definições da caixa guardadas.';

  @override
  String get voicemailStateHeard => 'Ouvida';

  @override
  String get voicemailStateNew => 'Nova';

  @override
  String get voicemailTabGreetings => 'Saudações';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Correio de voz, $count novas';
  }

  @override
  String get voicemailTabSettings => 'Configurações';

  @override
  String get voicemailUnknownCaller => 'Chamador desconhecido';

  @override
  String get voicemailUnlock => 'Encerrar bloqueio';

  @override
  String get voicemailUnlocked => 'O bloqueio foi encerrado.';

  @override
  String get yesterday => 'Ontem';
}
