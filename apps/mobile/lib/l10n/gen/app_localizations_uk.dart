// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Ukrainian (`uk`).
class AppLocalizationsUk extends AppLocalizations {
  AppLocalizationsUk([String locale = 'uk']) : super(locale);

  @override
  String get addAddress => 'Адреса';

  @override
  String get addChecking => 'Перевірка адреси';

  @override
  String get addErrorAppTooOld => 'Цей застосунок застарий для телефонної системи. Онови застосунок і спробуй ще раз.';

  @override
  String get addErrorCertificate => 'Сертифікат цієї адреси недійсний, тому застосунок не під’єднується.';

  @override
  String get addErrorEmpty => 'Спочатку введи адресу.';

  @override
  String get addErrorHttp => 'Застосунок під’єднується лише через https.';

  @override
  String get addErrorInvalid => 'Це не адреса. Введи її як pbx.example.com.';

  @override
  String get addErrorNetwork => 'Адреса недоступна. Перевір її та з’єднання.';

  @override
  String get addErrorNotNeopbx => 'За цією адресою не відповідає NeoPBX.';

  @override
  String get addErrorServerTooOld => 'Ця телефонна система застара для застосунку. Попроси адміністратора оновити її.';

  @override
  String get addText => 'Введи адресу своєї телефонної системи. Її може підказати адміністратор.';

  @override
  String get answer => 'Відповісти';

  @override
  String get askFirst => 'Спершу запитати';

  @override
  String get audio => 'Звук';

  @override
  String get backToCall => 'Назад до дзвінка';

  @override
  String get barSettings => 'Налаштування';

  @override
  String barSystem(String name) {
    return 'Телефонна система: $name. Змінити';
  }

  @override
  String get call => 'Подзвонити';

  @override
  String get callActionNotSent => 'Не вдалося. Сервер недоступний.';

  @override
  String callAddBusy(String name) {
    return '$name: зайнято';
  }

  @override
  String callAddDeclined(String name) {
    return '$name: відхилено';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name не відповідає';
  }

  @override
  String get callAddNow => 'Додати до дзвінка';

  @override
  String get callAddPerson => 'Додати особу';

  @override
  String callAddRinging(String name) {
    return 'Дзвонить у $name…';
  }

  @override
  String get callAddTitle => 'Додати особу до дзвінка';

  @override
  String callAddUnavailable(String name) {
    return '$name: немає зв\'язку';
  }

  @override
  String callAnd(String first, String second) {
    return '$first і $second';
  }

  @override
  String get callControls => 'Керування викликом';

  @override
  String callDoorCamera(String name) {
    return 'Камера: $name';
  }

  @override
  String get callDoorNotOpened => 'Не вдалося відчинити двері. Спробуйте ще раз.';

  @override
  String get callDoorOpen => 'Відчинити двері';

  @override
  String get callDoorOpened => 'Двері відчинено';

  @override
  String callElsewhereOnDevice(String device) {
    return 'Виклик на пристрої $device';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'Не вдалося перейняти дзвінок. Він залишається на $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Прийняти тут';

  @override
  String get callElsewhereTaking => 'Дзвінок переймається…';

  @override
  String get callEmergencyMayNotBeOut =>
      'Екстрений виклик, можливо, не пішов. Якщо можеш, скористайся іншим телефоном. Спроби тривають.';

  @override
  String get callEmergencyNotPlaced => 'Екстрений виклик не відбувся. Скористайтеся іншим телефоном.';

  @override
  String get callEmergencyOpen => 'Відкрити телефон';

  @override
  String get callEmergencyText =>
      'Екстрені номери завжди набираються через стандартний телефон пристрою, ніколи через NeoPBX.';

  @override
  String get callEmergencyThroughPbx =>
      'На цьому пристрої немає застосунку для дзвінків, тому екстрений виклик іде через NeoPBX.';

  @override
  String get callEmergencyTitle => 'Екстрений виклик';

  @override
  String get callEmergencyUsePhone => 'Екстрений виклик ще не пішов. Якщо можеш, скористайся іншим телефоном.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Очікування з\'єднання, ще $seconds с';
  }

  @override
  String get callEndAnsweredElsewhere => 'Прийнято на іншому пристрої.';

  @override
  String get callEndBusy => 'Лінія була зайнята.';

  @override
  String get callEndDeclined => 'Дзвінок відхилено.';

  @override
  String get callEndFailed => 'Дзвінок не вдався.';

  @override
  String get callEndLocal => 'Ти завершив дзвінок.';

  @override
  String get callEndMicrophone => 'Для дзвінка потрібен мікрофон.';

  @override
  String get callEndMoved => 'Перенесено на інший пристрій';

  @override
  String get callEndNetwork => 'З\'єднання втрачено.';

  @override
  String get callEndNoAnswer => 'Ніхто не відповів.';

  @override
  String get callEndNotFound => 'Такого номера не існує.';

  @override
  String get callEndRemote => 'Інша сторона поклала слухавку.';

  @override
  String get callEndTransferred => 'Дзвінок переадресовано.';

  @override
  String get callEndUnavailable => 'Нікого не вдалося застати.';

  @override
  String get callErrorDeviceLimit =>
      'Ви вже використовуєте стільки пристроїв, скільки дозволено. Вилучіть один у розділі Ваші пристрої в налаштуваннях.';

  @override
  String get callErrorNetwork => 'Сервер недоступний.';

  @override
  String get callErrorNoExtension =>
      'Твій обліковий запис ще не має внутрішнього номера. Попроси адміністратора про нього.';

  @override
  String get callErrorRegistrationRefused => 'Телефонна станція відхилила вхід.';

  @override
  String get callErrorSignedOut => 'Тебе виведено з облікового запису. Увійди знову, щоб приймати дзвінки.';

  @override
  String callFaxIn(String box) {
    return 'Вхідний факс, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Вихідний факс, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Сторінка $page';
  }

  @override
  String get callFaxTaken => 'Факс піде у твою факсову скриньку.';

  @override
  String get callFindColleague => 'Знайти колегу';

  @override
  String get callHandOver => 'Передати';

  @override
  String callHandOverTo(String name, String target) {
    return 'Передати $name до $target';
  }

  @override
  String get callHangUp => 'Завершити';

  @override
  String get callHangupDropped =>
      'Тут виклик завершено, але завершення не дійшло до сервера: інша сторона, можливо, ще на зв\'язку.';

  @override
  String get callHangupNotSent =>
      'Тут виклик завершено, але інша сторона, можливо, ще на зв\'язку. Завершення буде надіслано, щойно сервер повернеться.';

  @override
  String get callHangupSent => 'Завершення дійшло до сервера.';

  @override
  String get callHereNow => 'Цей дзвінок тепер тут';

  @override
  String get callHoldAnswer => 'Утримати й відповісти';

  @override
  String callIncomingFrom(String name) {
    return 'Вхідний дзвінок від $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Вхідний на $line';
  }

  @override
  String get callJoin => 'Об’єднати';

  @override
  String get callKeyOffOnHold => 'Працює, щойно ви відновите виклик';

  @override
  String get callKeyOffReconnecting => 'Знову працюватиме, щойно виклик відновиться';

  @override
  String get callKeyOffTwoCalls => 'Працює з одним викликом: спершу об\'єднайте або завершіть інший';

  @override
  String get callKeyOffUntilAnswered => 'Працює, щойно на виклик відповіли';

  @override
  String get callKeyUnconfirmed => 'Сигнал натискання клавіші міг не дійти до співрозмовника.';

  @override
  String callMicChanged(String name) {
    return 'Мікрофон змінено на $name';
  }

  @override
  String get callMicChangedUnnamed => 'Мікрофон змінено на типовий мікрофон комп’ютера';

  @override
  String get callMicMissing => 'Мікрофон вимкнено: співрозмовник вас не чує.';

  @override
  String get callMicOpen => 'Відкрити налаштування телефона';

  @override
  String get callMicText =>
      'NeoPBX потрібен мікрофон, щоб дзвонити та приймати дзвінки. Увімкни Мікрофон для NeoPBX у налаштуваннях телефона й повернися.';

  @override
  String get callMicTitle => 'Дозволити мікрофон';

  @override
  String get callMicTurnOn => 'Увімкнути мікрофон';

  @override
  String get callMove => 'Перенести цей дзвінок';

  @override
  String get callMoveBack => 'Повернути на цей телефон';

  @override
  String get callMoveCall => 'Перенести дзвінок';

  @override
  String callMoveDone(String device) {
    return 'Дзвінок перейшов на $device.';
  }

  @override
  String get callMoveFailed => 'Не вдалося перенести дзвінок. Він залишається тут.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device зайнятий. Дзвінок залишається тут.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device відхилив. Дзвінок залишається тут.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device не відповів. Дзвінок залишається тут.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'На $device ніхто не натиснув 1. Дзвінок залишається тут.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device недоступний. Дзвінок залишається тут.';
  }

  @override
  String get callMoveMobile => 'Мій мобільний';

  @override
  String get callMoveNone => 'Жоден з інших ваших пристроїв не підключено.';

  @override
  String callMoveRinging(String device) {
    return 'Дзвонить на $device…';
  }

  @override
  String get callNoise => 'Шумозаглушення';

  @override
  String callNowOn(String device) {
    return 'Тепер на $device';
  }

  @override
  String callOnHold(String time) {
    return 'На утриманні $time';
  }

  @override
  String get callPermAllow => 'Дозволити';

  @override
  String get callPermBluetoothReason => 'NeoPBX потрібен доступ до Bluetooth, щоб перенаправляти дзвінки на гарнітуру.';

  @override
  String get callPermMicReason => 'NeoPBX потрібен мікрофон, щоб співрозмовник міг вас чути.';

  @override
  String get callPermNotificationsReason =>
      'NeoPBX потрібні сповіщення, щоб показувати вхідні дзвінки на заблокованому екрані.';

  @override
  String get callQualityFair => 'Посереднє з\'єднання';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Погане з\'єднання';

  @override
  String get callQualityReasonJitter => 'нерівна затримка (джитер)';

  @override
  String get callQualityReasonLatency => 'велика затримка';

  @override
  String get callQualityReasonNoAudio => 'звук не надходить';

  @override
  String get callQualityReasonPacketLoss => 'велика втрата пакетів';

  @override
  String callReconnecting(String seconds) {
    return 'Перепідключення, $seconds с';
  }

  @override
  String get callReply => 'Відповісти повідомленням';

  @override
  String get callReplyBusy => 'Я на іншому дзвінку. Залиш, будь ласка, повідомлення.';

  @override
  String get callReplyChat => 'Можеш надіслати мені повідомлення в чат?';

  @override
  String get callReplyLater => 'Я передзвоню за кілька хвилин.';

  @override
  String get callReplyOwn => 'Або напиши своє';

  @override
  String get callReplySend => 'Надіслати й відхилити';

  @override
  String callReplyTitle(String name) {
    return 'Відповісти $name';
  }

  @override
  String get callResume => 'Продовжити';

  @override
  String get callRouteCar => 'Аудіо в авто';

  @override
  String get callRouteWired => 'Дротова гарнітура';

  @override
  String get callSecondCall => 'Другий дзвінок';

  @override
  String get callSendNow => 'Переадресувати зараз';

  @override
  String get callSendVoicemail => 'На голосову пошту';

  @override
  String get callStateConnecting => 'Під\'єднання';

  @override
  String get callStateDialing => 'Виклик';

  @override
  String get callStateRemoteHeld => 'Утримується іншою стороною';

  @override
  String get callStateRingingOut => 'Дзвонить';

  @override
  String get callSwap => 'Перемкнути';

  @override
  String get callSystemInCall => 'Триває дзвінок';

  @override
  String get callSystemIncoming => 'Вхідний дзвінок';

  @override
  String get callSystemIncomingVideo => 'Вхідний відеодзвінок';

  @override
  String get callSystemMuted => 'Мікрофон вимкнено';

  @override
  String get callSystemOnHold => 'На утриманні';

  @override
  String get callSystemOnHoldMuted => 'На утриманні, мікрофон вимкнено';

  @override
  String get callTakeFax => 'Прийняти як факс';

  @override
  String get callTonesSent => 'Надіслані тони';

  @override
  String get callTransfer => 'Переадресувати';

  @override
  String callTransferDone(String name, String target) {
    return '$name тепер розмовляє з $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'Переадресація $name до $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Переадресувати $name';
  }

  @override
  String get callVideo => 'Відео';

  @override
  String get callWeak => 'Слабке з’єднання';

  @override
  String get callWeakDelay => 'Слабке з’єднання: ваш голос надходить із запізненням';

  @override
  String get callWeakNote => 'Слабке з’єднання: твоя мережа втрачає звук';

  @override
  String callWith(String name) {
    return 'Дзвінок з $name';
  }

  @override
  String get cancel => 'Скасувати';

  @override
  String get carAddPerson => 'Додати когось';

  @override
  String get carAddTo => 'Додати до розмови';

  @override
  String get carAnswer => 'Відповісти';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Вільний';

  @override
  String get carAway => 'Відійшов';

  @override
  String get carCall => 'Подзвонити';

  @override
  String get carCallBack => 'Передзвонити';

  @override
  String carCalledLine(String line) {
    return 'Дзвонив на $line';
  }

  @override
  String get carCalling => 'Виклик';

  @override
  String get carContacts => 'Контакти';

  @override
  String get carDecline => 'Відхилити';

  @override
  String get carDelete => 'Видалити';

  @override
  String get carDiscordChannels => 'Канали Discord';

  @override
  String get carDoNotDisturb => 'Не турбувати';

  @override
  String get carEmptyRoom => 'У кімнаті нікого немає';

  @override
  String get carFavourites => 'Вибране';

  @override
  String get carHangUp => 'Завершити';

  @override
  String carHeldCall(String name) {
    return '$name, на утриманні';
  }

  @override
  String get carHold => 'Поставити на утримання';

  @override
  String get carInUse => 'Використовується';

  @override
  String get carIncoming => 'Вхідні';

  @override
  String get carIncomingCall => 'Вхідний дзвінок';

  @override
  String get carLockedText => 'Розблокуй NeoPBX, коли припаркуєшся.';

  @override
  String get carLockedTitle => 'NeoPBX заблоковано';

  @override
  String get carLoggedIn => 'Увійшов';

  @override
  String get carLoggedOut => 'Вийшов';

  @override
  String get carMarkHeard => 'Позначити як прослухане';

  @override
  String get carMarkNew => 'Позначити як нове';

  @override
  String get carMeetingLocked => 'Заблоковано';

  @override
  String get carMeetings => 'Зустрічі й кімнати';

  @override
  String get carMicrophoneText =>
      'NeoPBX не може використовувати мікрофон. Дозволь це в налаштуваннях, коли припаркуєшся.';

  @override
  String get carMissed => 'Пропущені';

  @override
  String get carMore => 'Більше';

  @override
  String get carMute => 'Вимкнути мікрофон';

  @override
  String get carMuted => 'Мікрофон вимкнено';

  @override
  String get carNeedsPin => 'Потрібен PIN';

  @override
  String get carNewMessage => 'Нове';

  @override
  String get carNoCalls => 'Ще немає дзвінків';

  @override
  String get carNoColleagues => 'Немає колег';

  @override
  String get carNoContacts => 'Немає контактів';

  @override
  String get carNoFavourites => 'Ще немає вибраного';

  @override
  String get carNoMeetings => 'Сьогодні немає зустрічей';

  @override
  String get carNoNumber => 'Без номера';

  @override
  String get carNoPhoneOnline => 'Немає телефона в мережі';

  @override
  String get carNoQueues => 'Ти не в жодній черзі';

  @override
  String get carNoVoicemail => 'Немає голосових повідомлень';

  @override
  String get carNotByPhone => 'Не телефоном';

  @override
  String get carOffline => 'Не в мережі';

  @override
  String get carOfflineText => 'Немає мережі. NeoPBX з\'єднається знову сам.';

  @override
  String get carOnCall => 'Розмовляє';

  @override
  String get carOnHold => 'На утриманні';

  @override
  String get carOtherCalls => 'Інші дзвінки';

  @override
  String get carOutgoing => 'Вихідні';

  @override
  String carPeopleInRoom(String count) {
    return '$count у кімнаті';
  }

  @override
  String get carPhoneSystem => 'Телефонна станція';

  @override
  String get carPlay => 'Відтворити';

  @override
  String get carQueues => 'Черги';

  @override
  String get carRecent => 'Останні';

  @override
  String get carReconnecting => 'Повторне з\'єднання';

  @override
  String get carResume => 'Продовжити';

  @override
  String get carRinging => 'Дзвонить';

  @override
  String get carRooms => 'Конференц-кімнати';

  @override
  String get carRunningNow => 'Триває зараз';

  @override
  String get carSignedOutText => 'Увійди в NeoPBX, коли припаркуєшся.';

  @override
  String get carSignedOutTitle => 'Вхід не виконано';

  @override
  String carStartsAt(String time) {
    return 'Починається о $time';
  }

  @override
  String get carStatus => 'Статус';

  @override
  String get carStop => 'Зупинити';

  @override
  String get carSwap => 'Перемкнути';

  @override
  String get carTalking => 'У розмові';

  @override
  String get carTeam => 'Команда';

  @override
  String get carToday => 'Сьогодні';

  @override
  String get carTransfer => 'Переадресувати';

  @override
  String get carTransferTo => 'Переадресувати до';

  @override
  String get carUnmute => 'Увімкнути мікрофон';

  @override
  String get carUnreachableText => 'Телефонна станція не відповідає. NeoPBX спробує знову сам.';

  @override
  String get carVoicemail => 'Голосова пошта';

  @override
  String carWaiting(String count) {
    return '$count чекають';
  }

  @override
  String get carYourRoom => 'Твоя кімната';

  @override
  String get chatActionFailed => 'Не вдалося виконати дію. Спробуй ще раз.';

  @override
  String get chatAddMember => 'Додати';

  @override
  String get chatAddPeople => 'Додати людей';

  @override
  String get chatAttach => 'Додати файли';

  @override
  String get chatAttachedFiles => 'Прикріплені файли';

  @override
  String get chatBackToList => 'Назад до розмов';

  @override
  String get chatCameraOff =>
      'Камеру для NeoPBX вимкнено. Увімкніть Камеру для NeoPBX у налаштуваннях телефона й спробуйте ще раз.';

  @override
  String get chatCameraUnavailable => 'На цьому пристрої камера недоступна.';

  @override
  String get chatCancelEdit => 'Скасувати редагування';

  @override
  String get chatCancelReply => 'Скасувати відповідь';

  @override
  String get chatChooseFile => 'Вибрати файл';

  @override
  String get chatChooseMembers => 'Обери учасників';

  @override
  String get chatChoosePerson => 'Обери людину';

  @override
  String get chatChoosePhoto => 'Вибрати фото';

  @override
  String get chatClose => 'Позначити як завершену';

  @override
  String get chatCloseText => 'Вона зникне з відкритих списків. Нове повідомлення від цієї людини почне нову розмову.';

  @override
  String chatCloseTitle(String title) {
    return 'Позначити $title як завершену?';
  }

  @override
  String get chatClosedDone => 'Розмову позначено як завершену.';

  @override
  String get chatClosedNotice => 'Цю розмову завершено. Відкрий її знову, щоб відповісти.';

  @override
  String get chatContactOptedOut => 'Не хоче отримувати повідомлення (STOP)';

  @override
  String get chatConversationActions => 'Дії розмови';

  @override
  String get chatConversations => 'Розмови';

  @override
  String get chatCopied => 'Скопійовано в буфер обміну';

  @override
  String get chatCopy => 'Копіювати';

  @override
  String get chatDayToday => 'Сьогодні';

  @override
  String get chatDayYesterday => 'Учора';

  @override
  String get chatDecline => 'Відхилити';

  @override
  String get chatDelete => 'Видалити';

  @override
  String get chatDeleteMessage => 'Видалити повідомлення';

  @override
  String get chatDeleteMessageText => 'Усі в розмові побачать, що повідомлення видалено. Його текст і файли зникнуть.';

  @override
  String get chatDeleteMessageTitle => 'Видалити це повідомлення?';

  @override
  String get chatDeleteText => 'Усі повідомлення та файли розмови буде видалено для всіх.';

  @override
  String chatDeleteTitle(String title) {
    return 'Видалити $title?';
  }

  @override
  String get chatDeliveryDelivered => 'Доставлено';

  @override
  String get chatDeliveryFailed => 'Не доставлено';

  @override
  String get chatDeliveryQueued => 'Очікує надсилання';

  @override
  String get chatDeliverySent => 'Надіслано';

  @override
  String get chatDepartment => 'Відділ';

  @override
  String get chatDepartmentConversation => 'Усі у відділі';

  @override
  String chatDraftPrefix(String text) {
    return 'Чернетка: $text';
  }

  @override
  String get chatEdit => 'Змінити';

  @override
  String get chatEdited => 'змінено';

  @override
  String get chatEditing => 'Редагування твого повідомлення';

  @override
  String get chatEmptyText => 'Тут з’являються чати з колегами та повідомлення ззовні.';

  @override
  String get chatEmptyTitle => 'Ще немає розмов';

  @override
  String get chatExtension => 'Внутрішній номер';

  @override
  String get chatFileOpenFailed => 'Не вдалося відкрити файл.';

  @override
  String chatFileTooLarge(String max) {
    return 'Файл більший за $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Цей тип файлу не дозволено.';

  @override
  String chatFilesCount(String count) {
    return 'Файли: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Щонайбільше $max файлів на повідомлення.';
  }

  @override
  String get chatForbidden => 'У вас немає дозволу на цю дію.';

  @override
  String get chatGroupTitle => 'Назва групи';

  @override
  String get chatLeave => 'Вийти';

  @override
  String get chatLeaveText => 'Ти більше не бачитимеш цю групу та її повідомлення.';

  @override
  String chatLeaveTitle(String title) {
    return 'Вийти з $title?';
  }

  @override
  String get chatLinkOpenFailed => 'Не вдалося відкрити посилання.';

  @override
  String get chatLoadFailed => 'Не вдалося завантажити чат.';

  @override
  String get chatLoadOlder => 'Завантажити старіші повідомлення';

  @override
  String get chatLoadingConversations => 'Завантаження розмов.';

  @override
  String get chatLoadingMembers => 'Завантаження учасників.';

  @override
  String get chatLoadingMessages => 'Завантаження повідомлень.';

  @override
  String get chatLoadingPeople => 'Завантаження людей.';

  @override
  String chatLost(String title) {
    return 'Ти більше не бачиш розмову $title.';
  }

  @override
  String get chatMakeAdmin => 'Зробити адміністратором';

  @override
  String get chatMakeMember => 'Зробити учасником';

  @override
  String get chatMakeOwner => 'Передати групу';

  @override
  String chatMemberActions(String name) {
    return 'Дії для $name';
  }

  @override
  String get chatMembers => 'Учасники';

  @override
  String chatMembersCount(String count) {
    return 'Учасники: $count';
  }

  @override
  String get chatMembersFailed => 'Не вдалося завантажити учасників.';

  @override
  String chatMembersTitle(String title) {
    return 'Учасники $title';
  }

  @override
  String get chatMessageActions => 'Дії повідомлення';

  @override
  String get chatMessageDeleted => 'Це повідомлення видалено.';

  @override
  String chatMessageTo(String title) {
    return 'Повідомлення для $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Повідомлення з $title';
  }

  @override
  String get chatMessagesMatching => 'Повідомлення';

  @override
  String get chatMute => 'Вимкнути звук';

  @override
  String get chatMuted => 'Звук вимкнено. Ти отримаєш сповіщення, лише коли повідомлення згадає тебе.';

  @override
  String get chatNew => 'Нова розмова';

  @override
  String get chatNewDirect => 'Одна людина';

  @override
  String get chatNewGroup => 'Група';

  @override
  String get chatNewKind => 'Розмова з';

  @override
  String get chatNewMessage => 'Нове повідомлення';

  @override
  String chatNewMessageFrom(String name) {
    return 'Нове повідомлення від $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Нова розмова';

  @override
  String get chatNoConversation => 'Немає відкритої розмови';

  @override
  String get chatNoConversationsFiltered => 'Жодна розмова не підходить.';

  @override
  String get chatNoMembers => 'Немає учасників.';

  @override
  String get chatNoMessages => 'Повідомлень ще немає. Напиши перше.';

  @override
  String get chatNoPeople => 'Ще немає нікого, з ким можна спілкуватися.';

  @override
  String get chatNoPeopleFound => 'Нікого не знайдено.';

  @override
  String get chatNoPermission => 'У вас немає дозволу на цю дію. Зверніться до адміністратора.';

  @override
  String get chatNoSmsNumbers => 'Жоден із твоїх номерів ще не приймає SMS.';

  @override
  String get chatNotificationChannel => 'Повідомлення чату';

  @override
  String get chatNotificationMarkRead => 'Позначити як прочитаний';

  @override
  String get chatNotificationReply => 'Відповісти';

  @override
  String get chatNotificationReplyHint => 'Написати відповідь';

  @override
  String get chatNumbersFailed => 'Не вдалося завантажити номери SMS.';

  @override
  String chatOfferedTo(String name) {
    return 'запропоновано: $name';
  }

  @override
  String get chatOfferedToYou => 'запропоновано вам';

  @override
  String get chatOffline => 'Не в мережі';

  @override
  String get chatOfflineQueued => 'Очікування з\'єднання';

  @override
  String get chatOnline => 'У мережі';

  @override
  String get chatOpen => 'Відкрити';

  @override
  String get chatOpenFile => 'Відкрити файл';

  @override
  String get chatPeopleFailed => 'Не вдалося завантажити список людей.';

  @override
  String chatPersonInfo(String name) {
    return 'Відомості про $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Не вдалося видалити дані про місцезнаходження з цього фото. Збережіть його у форматі JPEG або PNG або скористайтеся опцією $chooseFile.';
  }

  @override
  String get chatPick => 'Виберіть розмову зі списку.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Швидкі відповіді';

  @override
  String get chatReadOnlyNotice => 'Візьми розмову, щоб відповісти.';

  @override
  String chatRemoveFile(String name) {
    return 'Вилучити $name';
  }

  @override
  String get chatRemoveMember => 'Вилучити';

  @override
  String get chatRemoveMemberText => 'Людина більше не бачитиме групу та її повідомлення.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'Вилучити $name?';
  }

  @override
  String get chatRename => 'Перейменувати';

  @override
  String get chatRenameTitle => 'Перейменувати групу';

  @override
  String get chatReopen => 'Відкрити знову';

  @override
  String get chatReply => 'Відповісти';

  @override
  String chatReplyingTo(String name) {
    return 'Відповідь для $name';
  }

  @override
  String get chatRetry => 'Спробувати ще раз';

  @override
  String get chatRoleAdmin => 'Адміністратор';

  @override
  String get chatRoleMember => 'Учасник';

  @override
  String get chatRoleOwner => 'Власник';

  @override
  String get chatSaveEdit => 'Зберегти';

  @override
  String get chatSaveFile => 'Зберегти файл';

  @override
  String get chatSearchConversations => 'Шукати розмови';

  @override
  String get chatSearchPeople => 'Шукати людей';

  @override
  String get chatSeen => 'Переглянуто';

  @override
  String get chatSend => 'Надіслати';

  @override
  String get chatSendFailed => 'Не вдалося надіслати повідомлення.';

  @override
  String get chatSending => 'Надсилання';

  @override
  String get chatShowAll => 'Усі';

  @override
  String get chatShowClosed => 'Завершені';

  @override
  String get chatShowExternal => 'Клієнти';

  @override
  String get chatShowLabel => 'Показати';

  @override
  String get chatShowMine => 'Мої';

  @override
  String get chatShowTeam => 'Команда';

  @override
  String get chatShowWaiting => 'Очікують';

  @override
  String get chatSignedOut => 'Увійдіть знову, щоб читати й надсилати повідомлення.';

  @override
  String get chatSmsFirstMessage => 'Перше повідомлення';

  @override
  String get chatSmsFrom => 'Надіслати з';

  @override
  String get chatSmsTo => 'На номер';

  @override
  String get chatSmsToHint => 'Як набираєш на телефоні, наприклад 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS на $number';
  }

  @override
  String get chatSomeone => 'Хтось';

  @override
  String get chatStart => 'Почати';

  @override
  String get chatStartFailed => 'Не вдалося розпочати розмову.';

  @override
  String get chatStateActive => 'Взято';

  @override
  String get chatStateClosed => 'Завершено';

  @override
  String get chatStateWaiting => 'Очікує';

  @override
  String chatSystemClosed(String name) {
    return '$name позначив розмову як завершену.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Закрито після $days днів без повідомлень.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name знову хоче отримувати повідомлення.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name попросив більше не надсилати повідомлень.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name створив групу $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name перейменував групу на $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name додав $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name вийшов із групи.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name вилучив $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name зробив $member адміністратором.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name зробив $member учасником.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name передав групу $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name знову відкрив розмову.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name узяв розмову.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name повернув розмову до $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name передав розмову $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'Оператор завершив чат відвідувача.';

  @override
  String get chatSystemVisitorLeft => 'Відвідувач вийшов із чату.';

  @override
  String get chatSystemVisitorMissed => 'Ніхто не відповів вчасно. Відвідувачу запропонували залишити повідомлення.';

  @override
  String get chatSystemVisitorOfflineMessage => 'Відвідувач залишив повідомлення, коли нікого не було на зв’язку.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Взяти';

  @override
  String get chatTakePhoto => 'Зробити фото';

  @override
  String chatTakenBy(String name) {
    return 'у $name';
  }

  @override
  String get chatTeamArchived => 'Заархівовано до цілі резервних копій';

  @override
  String chatTooLong(String max) {
    return 'Повідомлення довше за $max символів.';
  }

  @override
  String get chatTranscriptHint => 'Залиш порожнім, щоб не надсилати листа.';

  @override
  String get chatTranscriptTo => 'Надіслати стенограму листом на';

  @override
  String get chatTransfer => 'Передати';

  @override
  String chatTransferBack(String name) {
    return 'Назад до $name, де її забере перший, хто відповість';
  }

  @override
  String get chatTransferFailed => 'Не вдалося передати розмову.';

  @override
  String chatTransferTitle(String title) {
    return 'Передати $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'Друкують: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name друкує.';
  }

  @override
  String get chatUnmute => 'Увімкнути звук';

  @override
  String get chatUploadFailed => 'Не вдалося завантажити файл.';

  @override
  String chatUploading(String percent) {
    return 'Завантаження, $percent%';
  }

  @override
  String get chatWriteMessage => 'Написати повідомлення';

  @override
  String get chatYou => 'Ви';

  @override
  String chatYouNamed(String name) {
    return '$name (ти)';
  }

  @override
  String get close => 'Закрити';

  @override
  String get commonBack => 'Назад';

  @override
  String get commonContinue => 'Далі';

  @override
  String get commonCopied => 'Скопійовано в буфер обміну';

  @override
  String get commonDone => 'Готово';

  @override
  String get commonLoading => 'Завантаження...';

  @override
  String get commonNobodyMatches => 'Нікого не знайдено.';

  @override
  String get commonNone => 'Немає';

  @override
  String get commonOff => 'Вимкнено';

  @override
  String get commonOn => 'Увімкнено';

  @override
  String get commonReadOnlyPage => 'Ви можете переглядати цю сторінку, але не змінювати її.';

  @override
  String get commonRefresh => 'Оновити';

  @override
  String get commonRetry => 'Спробувати ще раз';

  @override
  String get commonToday => 'Сьогодні';

  @override
  String get commonYesterday => 'Учора';

  @override
  String get contactKindFax => 'Факс';

  @override
  String get contactKindHome => 'Домашній';

  @override
  String get contactKindMobile => 'Мобільний';

  @override
  String get contactKindOther => 'Інший';

  @override
  String get contactKindWork => 'Робочий';

  @override
  String get contactsCompany => 'Компанія';

  @override
  String get contactsEmail => 'Ел. пошта';

  @override
  String get contactsEmptyText => 'Тут відображаються контакти з телефонної книги вашої телефонної системи.';

  @override
  String get contactsEmptyTitle => 'Контактів ще немає';

  @override
  String get contactsLoadFailed => 'Не вдалося завантажити телефонну книгу.';

  @override
  String contactsMoreThanShown(String count) {
    return 'Показано перші записи: $count. Шукайте, щоб знайти інші.';
  }

  @override
  String get contactsNoMatch => 'За запитом нічого не знайдено.';

  @override
  String get contactsNotFound => 'Контакт не знайдено';

  @override
  String get contactsOnPhone => 'На цьому телефоні';

  @override
  String get contactsPermissionAllow => 'Дозволити контакти';

  @override
  String get contactsPermissionDeniedText =>
      'Доступ до контактів вимкнено в налаштуваннях телефону. Контакти залишаються на цьому пристрої й ніколи не завантажуються.';

  @override
  String get contactsPermissionText =>
      'NeoPBX читає контакти телефону лише на цьому пристрої й ніколи не завантажує їх.';

  @override
  String get contactsPermissionTitle => 'Контакти на цьому телефоні';

  @override
  String get contactsPersonal => 'Особисті';

  @override
  String get contactsPhoneEmptyText => 'Тут відображаються контакти з номером телефону з адресної книги телефону.';

  @override
  String get contactsPhoneEmptyTitle => 'На цьому телефоні немає контактів';

  @override
  String get contactsPhonebook => 'Телефонна книга';

  @override
  String get contactsSearch => 'Шукати контакти';

  @override
  String get contactsSourceCompany => 'Книга компанії';

  @override
  String get contactsSourcePersonal => 'Особиста книга';

  @override
  String get dayFriday => 'П\'ятниця';

  @override
  String get dayMonday => 'Понеділок';

  @override
  String get daySaturday => 'Субота';

  @override
  String get daySunday => 'Неділя';

  @override
  String get dayThursday => 'Четвер';

  @override
  String get dayTuesday => 'Вівторок';

  @override
  String get dayWednesday => 'Середа';

  @override
  String get decline => 'Відхилити';

  @override
  String get deleteLabel => 'Видалити';

  @override
  String get desktopAppLockHint =>
      'Блокує відкриття застосунку за допомогою Windows Hello, Touch ID або пароля комп\'ютера. Вхідні дзвінки й сповіщення все одно з\'являються.';

  @override
  String get desktopAppLockUnavailable => 'Спершу налаштуйте Windows Hello або Touch ID на цьому комп\'ютері.';

  @override
  String get desktopCallPageAnswered => 'Коли я відповідаю';

  @override
  String desktopCallPageHint(String number) {
    return 'Вебадреса з $number на місці номера абонента, наприклад пошук у вашій системі клієнтів. Залиште порожнім, щоб нічого не відкривати.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Введіть вебадресу, що починається з https:// і містить $number один раз.';
  }

  @override
  String get desktopCallPageRinging => 'Коли дзвонить';

  @override
  String get desktopCallPageTitle => 'Сторінка для вхідних дзвінків';

  @override
  String get desktopClearSearch => 'Очистити пошук';

  @override
  String get desktopCloseToTray => 'Працювати після закриття';

  @override
  String get desktopDock => 'Закріпити';

  @override
  String get desktopDockMainScreen => 'Головний екран';

  @override
  String desktopDockScreen(String number) {
    return 'Екран $number';
  }

  @override
  String get desktopDockToEdge => 'Закріпити біля краю екрана';

  @override
  String get desktopDockWhere => 'Де закріпити NeoPBX?';

  @override
  String get desktopDockWhereText => 'По обидва боки цього екрана починаються інші монітори. Виберіть екран і край.';

  @override
  String get desktopEnrolAccountNote =>
      'Перш ніж продовжити, переконайтеся, що довіряєте цій телефонній системі. Цей комп\'ютер увійде в обліковий запис, який створив код.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'На цьому комп\'ютері вже виконано вхід як $account у цю телефонну систему. Якщо продовжити, цей вхід буде замінено.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Роздруківки чекають у черзі друку, доки ви не відкриєте NeoPBX.';

  @override
  String get desktopFaxBackgroundSwitch => 'Відкривати NeoPBX, коли щось друкується';

  @override
  String get desktopFaxNotSaved => 'Не вдалося зберегти налаштування принтера. Налаштуйте принтер ще раз.';

  @override
  String get desktopFaxPopupAdd => 'Додати сторінки';

  @override
  String get desktopFaxPopupAnother => 'Надійшов ще один документ';

  @override
  String get desktopFaxPopupCancelled => 'Друк скасовано.';

  @override
  String get desktopFaxPopupMore => 'Інші параметри';

  @override
  String get desktopFaxPopupNotAllowed => 'Цей обліковий запис не може надсилати факси. Нічого не надіслано.';

  @override
  String get desktopFaxPopupPrintout => 'Роздруківка';

  @override
  String get desktopFaxPopupReceiving => 'Отримання роздруківки';

  @override
  String get desktopFaxPopupWaitingServer => 'Очікування телефонної системи.';

  @override
  String get desktopFaxPreviewReadyOff => 'Роздруківки з’являються приблизно на секунду пізніше.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Тримати попередній перегляд факсу напоготові';

  @override
  String get desktopFaxPrintoutsLostOne => 'Під час закриття NeoPBX втрачено 1 роздруківку. Надрукуйте її ще раз.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return 'Роздруківок втрачено під час закриття NeoPBX: $count. Надрукуйте їх ще раз.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 роздруківка чекає';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return 'Роздруківок чекає: $count';
  }

  @override
  String get desktopFaxQuitBack => 'Повернутися';

  @override
  String get desktopFaxQuitDiscard => 'Вийти й відкинути';

  @override
  String get desktopFaxQuitUnknown =>
      'Можливо, є роздруківки в черзі. Повернися, щоб перевірити принтер, або вийди й відкинь їх.';

  @override
  String get desktopFaxQuitWaitingOne => '1 роздруківка чекає і буде відкинута.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return 'Роздруківки, що чекають ($count), буде відкинуто.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'Друк з іншого облікового запису видалено. NeoPBX Fax приймає друк лише з вашого облікового запису.';

  @override
  String get desktopFaxRefusedFull => 'Друк не прийнято: чекає забагато сторінок. Спершу надішліть або скасуйте їх.';

  @override
  String get desktopFaxRemove => 'Видалити принтер';

  @override
  String get desktopFaxSettingsTitle => 'Факсовий принтер';

  @override
  String get desktopFaxSetup => 'Налаштувати принтер';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Щоб друкувати у фоновому режимі, перезапустіть NeoPBX без прав адміністратора.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name готовий.';
  }

  @override
  String get desktopFaxStateBusy => 'Налаштування принтера';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'Факс-принтер використовується на $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name працює як раніше. Адміністратор налаштує його ще раз, щоб завершити оновлення.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'Інший принтер на цьому комп\'ютері вже має назву факс-принтера. Адміністратор перейменовує або видаляє його, а потім налаштовує факс-принтер.';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'Ваш обліковий запис не може додавати принтери. Адміністратор може дозволити це один раз.';

  @override
  String get desktopFaxStateNoSpooler =>
      'На цьому комп\'ютері немає системи друку. Установіть CUPS, щоб користуватися факсовим принтером.';

  @override
  String get desktopFaxStatePolicyOff => 'Адміністратор вимкнув факсовий принтер.';

  @override
  String get desktopFaxStatePortTaken =>
      'Порт факс-принтера використовує інша програма. Налаштуйте принтер, щоб перенести його на вільний порт.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'Факс-принтер не може використовувати папку, де NeoPBX зберігає дані. Зверніться до адміністратора.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name готовий. Друк чекає в черзі друку, поки NeoPBX закрито.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'Адміністратор має знову налаштувати факс-принтер.';

  @override
  String get desktopFaxStateSignedOut =>
      'Принтер з\'явиться, щойно ви ввійдете в телефонну систему, з якої можете надсилати факси.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Твій обліковий запис не має права видаляти принтер $name. Попроси адміністратора видалити його в налаштуваннях принтерів цього комп’ютера.';
  }

  @override
  String get desktopFaxStorage => 'Факс-принтер не має доступу до в’язки ключів. Розблокуйте її та спробуйте ще раз.';

  @override
  String get desktopFaxUnavailable =>
      'Факс-принтер недоступний. Перевірте принтери цього комп’ютера й повторіть спробу.';

  @override
  String get desktopFaxUnreadable => 'Не вдалося прочитати друк. Надрукуйте його ще раз.';

  @override
  String get desktopIncomingTitle => 'Вхідний дзвінок';

  @override
  String get desktopKeepInTray => 'Працювати далі в системному лотку після закриття вікна';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => 'Пробіл';

  @override
  String get desktopLinkEmergency => 'Це номер екстреної служби. Перевірте його перед дзвінком.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Із посилання $scheme';
  }

  @override
  String get desktopLinkNoSystem => 'Спершу додай телефонну систему, а потім відкрий посилання знову.';

  @override
  String get desktopLinkPrefill => 'Вставити на клавіатуру';

  @override
  String get desktopLinkTitle => 'Виклик за телефонним посиланням';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX не веде журнал, бо не може зробити цю теку приватною. Видаліть теку й перезапустіть NeoPBX.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX не веде журнал, бо не може записувати в цю теку. Перевірте вільне місце на диску й перезапустіть NeoPBX.';

  @override
  String get desktopMicText =>
      'NeoPBX потрібен мікрофон, щоб телефонувати й приймати дзвінки. Дозвольте мікрофон для NeoPBX у налаштуваннях комп\'ютера й поверніться.';

  @override
  String get desktopMoveBack => 'Повернути на цей комп\'ютер';

  @override
  String get desktopNameOnComputer => 'Назва на цьому комп\'ютері';

  @override
  String get desktopNotifyPermissionOff => 'Сповіщення вимкнено в налаштуваннях комп\'ютера.';

  @override
  String get desktopOfflineTitle => 'Сервер недоступний';

  @override
  String get desktopOpenLinks => 'Відкривати телефонні посилання (tel:, callto: та sip:) у NeoPBX';

  @override
  String get desktopOpenLogFolder => 'Відкрити теку журналу';

  @override
  String get desktopOpenSystemSettings => 'Відкрити налаштування системи';

  @override
  String get desktopPaperFailed => 'Не вдалося прочитати принтери цього комп\'ютера.';

  @override
  String desktopPaperRefused(String printers) {
    return 'Адміністратор вилучив: $printers. Вимкніть і ввімкніть це, щоб запропонувати їх знову.';
  }

  @override
  String get desktopPaperSwitch => 'Друкувати отримані факси на принтерах цього комп\'ютера';

  @override
  String get desktopPasskeyNone => 'На цьому комп\'ютері не знайдено ключа доступу для цієї телефонної системи.';

  @override
  String get desktopPhoneLinks => 'Відкривати телефонні посилання в NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'Не вдається прочитати політику на цьому комп’ютері: $reason. Факс-принтер і запуск під час входу залишаються вимкненими, доки це не вдасться.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'Не вдається прочитати політику на цьому комп’ютері: $reason. Далі діє те, що вона встановила востаннє.';
  }

  @override
  String get desktopPolicyNote => 'Адміністратор задав деякі з цих налаштувань для цього комп\'ютера.';

  @override
  String get desktopPolicyReasonJson => 'файл не є коректним JSON';

  @override
  String get desktopPolicyReasonLink => 'файл є посиланням';

  @override
  String get desktopPolicyReasonOther => 'його не вдалося перевірити';

  @override
  String get desktopPolicyReasonOwner => 'його власник не адміністратор';

  @override
  String get desktopPolicyReasonSize => 'файл завеликий';

  @override
  String get desktopPolicyReasonUnchecked => 'файл не вдалося перевірити на цьому комп’ютері';

  @override
  String get desktopPolicyReasonWritable => 'інші облікові записи можуть змінити файл або його папку';

  @override
  String desktopPolicyRefused(String reason) {
    return 'Знайдено файл політики, але він не використовується: $reason.';
  }

  @override
  String get desktopPolicySet => 'Встановлено адміністратором';

  @override
  String desktopPopupOn(String line) {
    return 'На $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'Завершення ще не дійшло до сервера, тож інша сторона, можливо, ще на зв\'язку. Якщо NeoPBX працюватиме далі, він надішле завершення, щойно сервер повернеться.';

  @override
  String get desktopRecoveryText =>
      'Кожен код один раз впустить вас, якщо ви більше не зможете користуватися цим комп\'ютером. Зберігайте їх у безпечному місці. Ви бачите їх лише зараз.';

  @override
  String get desktopRemoveFromComputer => 'Вилучити з цього комп\'ютера';

  @override
  String get desktopRingDevice => 'Дзвонити на';

  @override
  String get desktopRingDeviceGone => 'Не під’єднано: дзвонить на виході комп’ютера';

  @override
  String get desktopRingNeedsMicrophone => 'Щоб дзвонило на гарнітурі, NeoPBX потрібен дозвіл на мікрофон.';

  @override
  String get desktopRingToneSystem => 'Типовий';

  @override
  String get desktopSameAsComputer => 'Як на комп\'ютері';

  @override
  String get desktopSearchAccount => 'обліковий запис сервер адреса';

  @override
  String get desktopSearchBrowser => 'URL CRM сайт браузер абонент';

  @override
  String get desktopSearchChat => 'чат перегляд конфіденційність сповіщення';

  @override
  String get desktopSearchClipboard => 'буфер обміну вставити номер';

  @override
  String get desktopSearchDock => 'екран монітор закріпити положення';

  @override
  String get desktopSearchLogout => 'вихід вийти відключити';

  @override
  String get desktopSearchPrinter => 'принтер друк факс черга';

  @override
  String get desktopSearchShortcut => 'гарячі клавіші сполучення клавіш';

  @override
  String get desktopSearchSound => 'дзвінок мелодія динамік навушники вихід аудіопристрій';

  @override
  String get desktopSearchStartup => 'автозапуск запуск вхід';

  @override
  String get desktopSearchStatus => 'присутність доступність не турбувати';

  @override
  String get desktopSearchSupport => 'підтримка допомога усунення проблем журнали';

  @override
  String get desktopSearchTheme => 'тема колір вигляд нічний режим';

  @override
  String get desktopSearchTray => 'трей фон закрити вікно';

  @override
  String get desktopSessionsEndThisComputer =>
      'Це виведе цей комп\'ютер із цієї телефонної системи. Пізніше можна ввійти знову.';

  @override
  String get desktopSessionsThisComputer => 'Цей комп\'ютер';

  @override
  String get desktopSettingsKeyboard => 'Сполучення клавіш';

  @override
  String get desktopSettingsNoMatch => 'Жодне налаштування не відповідає пошуку.';

  @override
  String get desktopSettingsSearch => 'Шукати налаштування';

  @override
  String get desktopSettingsSound => 'Звук';

  @override
  String get desktopSetupPasskey => 'Використати ключ доступу на цьому комп\'ютері';

  @override
  String get desktopShortcutCallSelection => 'Подзвонити на виділений номер';

  @override
  String get desktopShortcutCopy => 'Скопіюйте номер у будь-якій програмі й натисніть сполучення клавіш.';

  @override
  String get desktopShortcutInvalid =>
      'Це сполучення не працює. Використайте клавішу-модифікатор, як-от Ctrl, Alt або Shift, з однією клавішею, наприклад Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Немає';

  @override
  String get desktopShortcutPress => 'Натисніть клавіші або Backspace, щоб прибрати';

  @override
  String get desktopShortcutSelect => 'Виділіть номер у будь-якій програмі й натисніть сполучення клавіш.';

  @override
  String get desktopShortcutTaken => 'Інша програма використовує це сполучення. Виберіть інше.';

  @override
  String get desktopShortcutWayland =>
      'Цей робочий стіл не дає застосункам сполучень клавіш, поки попереду інша програма.';

  @override
  String get desktopShortcutsTitle => 'Клавіатура';

  @override
  String get desktopSignOutComputer => 'Вийти на цьому комп\'ютері';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Ви не отримуватимете дзвінків від $name на цьому комп\'ютері, доки не ввійдете знову.';
  }

  @override
  String get desktopSignOutSystem => 'Вийти з цієї АТС';

  @override
  String get desktopStartAtSignIn => 'Запускати NeoPBX під час входу на цей комп\'ютер';

  @override
  String get desktopStartTitle => 'Запуск і телефонні посилання';

  @override
  String get desktopStartup => 'Запускати під час входу';

  @override
  String get desktopStripAskBeforeCall => 'Питати перед дзвінком зі смуги';

  @override
  String desktopStripCallPerson(String name) {
    return 'Подзвонити $name?';
  }

  @override
  String get desktopStripEdge => 'Край екрана';

  @override
  String get desktopStripEdgeLeft => 'Ліворуч';

  @override
  String get desktopStripEdgeRight => 'Праворуч';

  @override
  String get desktopStripFold => 'Згорнути';

  @override
  String get desktopStripMacCovers =>
      'macOS не залишає застосункам вільного краю екрана, тож інші вікна можуть опинитися під NeoPBX.';

  @override
  String get desktopStripNoDock =>
      'Цей робочий стіл не дає застосункам місця біля краю екрана, тому NeoPBX відкривається звичайним вікном.';

  @override
  String get desktopStripOpen => 'Відкрити';

  @override
  String get desktopStripSearch => 'Ім’я або номер';

  @override
  String desktopTrayCall(String name) {
    return 'Подзвонити: $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Дзвонити з $system';
  }

  @override
  String get desktopTrayInCall => 'У розмові';

  @override
  String get desktopTrayKeepRunning => 'Працювати далі';

  @override
  String get desktopTrayQuit => 'Вийти';

  @override
  String get desktopTrayReady => 'Готово до дзвінків';

  @override
  String get desktopTrayRinging => 'Дзвонить дзвінок';

  @override
  String get desktopTraySettings => 'Налаштування…';

  @override
  String get desktopTrayShow => 'Показати NeoPBX';

  @override
  String get desktopUpdateBadSignature =>
      'Оновлення не пройшло перевірку: його підпис не від NeoPBX. Нічого не встановлено.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'Вийшла версія $version. На цьому комп\'ютері її встановлює ваш адміністратор.';
  }

  @override
  String get desktopUpdateByItself => 'Установлювати оновлення, коли NeoPBX не використовується';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX не зміг пошукати оновлення. Він спробує пізніше.';

  @override
  String desktopUpdateFailed(String version) {
    return 'Не вдалося встановити версію $version. NeoPBX і далі працює як раніше.';
  }

  @override
  String get desktopUpdateFailedShort => 'Не вдалося оновити';

  @override
  String desktopUpdateInstall(String version) {
    return 'Установити версію $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'Попереднє встановлення програм на цьому комп’ютері перервалося. Перш ніж оновлення можна буде встановити, адміністратор має виконати «sudo dpkg --configure -a».';

  @override
  String get desktopUpdateLocked => 'Зараз інша програма встановлює програмне забезпечення. Спробуй оновити пізніше.';

  @override
  String get desktopUpdateNoSpace => 'На цьому комп’ютері недостатньо вільного місця для оновлення.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX не може замінити себе у своїй теці. Щоб отримувати оновлення, перемістіть AppImage до теки, яку ви можете змінювати.';

  @override
  String get desktopUpdateOthersOpen =>
      'Хтось інший відкрив NeoPBX на цьому комп\'ютері. Встановіть оновлення, коли він його закриє.';

  @override
  String desktopUpdateReady(String version) {
    return 'Версія $version готова. NeoPBX перезапуститься для неї.';
  }

  @override
  String get desktopUpdateRestart => 'Перезапустити';

  @override
  String get desktopUpdateWaiting =>
      'На цьому комп’ютері вже триває оновлення NeoPBX. Воно встановиться, щойно NeoPBX там закриється.';

  @override
  String get desktopUpdateWaitsFax => 'Факс ще передається до телефонної системи. Перезапусти, коли він буде там.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX потрібен мікрофон, щоб записати привітання. Дозвольте мікрофон для NeoPBX у налаштуваннях комп\'ютера й спробуйте ще раз.';

  @override
  String get desktopWindowMaximize => 'Розгорнути';

  @override
  String get desktopWindowMinimize => 'Згорнути';

  @override
  String get desktopWindowRestore => 'Відновити';

  @override
  String dialCallAgain(String name, String number) {
    return 'Подзвонити $name ще раз, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'Подзвонити $name';
  }

  @override
  String get dialErase => 'Видалити останній символ';

  @override
  String dialExtension(String number) {
    return 'Внутрішній номер $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Подзвонити, підставить $name';
  }

  @override
  String get dialHash => 'Решітка';

  @override
  String get dialNothingTyped => 'Нічого не введено';

  @override
  String get dialPad => 'Номеронабирач';

  @override
  String get dialPaste => 'Вставити';

  @override
  String get dialPasteNotANumber => 'Це не містить номера телефону.';

  @override
  String get dialPlaceholder => 'Введи ім’я або номер';

  @override
  String get dialPlus => 'Додати знак плюс';

  @override
  String get dialSmartPasteCallCopied => 'Зателефонувати на скопійований номер';

  @override
  String get dialSmartPasteLabel => 'Номер із буфера обміну';

  @override
  String get dialStar => 'Зірочка';

  @override
  String get errorAddressBlocked => 'Запити з вашої адреси заблоковано.';

  @override
  String get errorCertificateAuthority =>
      'Цей пристрій не довіряє центру, який видав сертифікат цієї адреси, тому застосунок не під’єднується.';

  @override
  String get errorCertificateExpired =>
      'Термін дії сертифіката цієї адреси закінчився або ще не почався, тому застосунок не під’єднується.';

  @override
  String get errorCertificateManaged =>
      'Якщо ваша організація має власний центр сертифікації, її адміністратор додає його для NeoPBX у керуванні пристроями.';

  @override
  String get errorCertificateName =>
      'Сертифікат за цією адресою належить іншому серверу, тому застосунок не під’єднується.';

  @override
  String get errorNetwork => 'Не вдалося зв\'язатися із сервером. Перевірте з\'єднання й спробуйте ще раз.';

  @override
  String get errorNoPermission => 'У вас немає дозволу на цю дію. Зверніться до адміністратора.';

  @override
  String get errorRateLimited => 'Забагато запитів. Зачекайте трохи й спробуйте ще раз.';

  @override
  String get errorServer => 'На сервері сталася помилка. Спробуйте ще раз.';

  @override
  String get errorTryAgain => 'Спробувати ще раз';

  @override
  String get faxActionFailed => 'Не вийшло. Спробуй ще раз.';

  @override
  String get faxAllBoxes => 'Усі';

  @override
  String get faxAnswer => 'Відповісти факсом';

  @override
  String get faxApiNoExtension => 'Щоб надсилати факси, потрібен внутрішній номер.';

  @override
  String get faxApiNumberNotAllowed =>
      'Твій внутрішній номер не може дзвонити на цей номер, тож він не отримає від тебе й факс. Звернися до адміністратора.';

  @override
  String get faxApiNumberUnreachable =>
      'Жодна лінія не досягає цього номера. Перевір номер або звернися до адміністратора.';

  @override
  String get faxApiPagesBusy => 'Сервер зараз малює багато сторінок факсів. Спробуй ще раз за кілька секунд.';

  @override
  String get faxApiRecipientEmergency => 'Факси ніколи не йдуть на екстрені номери. Краще зателефонуй на цей номер.';

  @override
  String get faxApiRecipientHelpLine => 'Факси ніколи не йдуть на лінії допомоги. Краще зателефонуй на цей номер.';

  @override
  String get faxApiRecipientInternal => 'Цей внутрішній номер не є факсовою скринькою. Введи номер факсу.';

  @override
  String get faxApiRecipientOwnBox => 'Це власний номер скриньки. Введи номер факсу одержувача.';

  @override
  String get faxBack => 'Назад до факсів';

  @override
  String get faxCall => 'Подзвонити';

  @override
  String faxCancelMessage(String name) {
    return 'Факс для $name не буде надіслано. Сторінки, що вже пішли, лишаються в одержувача.';
  }

  @override
  String get faxCancelTitle => 'Зупинити цей факс?';

  @override
  String get faxCancelled => 'Факс зупинено.';

  @override
  String get faxCover => 'Титульна сторінка';

  @override
  String get faxDelete => 'Видалити';

  @override
  String get faxDeleteAsk => 'Видалити…';

  @override
  String get faxDeleteMessage => 'Факс зникне для всіх, хто читає цю скриньку.';

  @override
  String faxDeleteTitle(String name) {
    return 'Видалити факс із $name?';
  }

  @override
  String get faxDeleted => 'Факс видалено.';

  @override
  String get faxDocuments => 'Документи';

  @override
  String get faxDownloadPdf => 'Завантажити як PDF';

  @override
  String get faxErrorBarred => 'Цьому внутрішньому номеру не можна дзвонити на цей номер.';

  @override
  String get faxErrorBlocked => 'Номер заблоковано.';

  @override
  String get faxErrorBusy => 'Лінія була зайнята.';

  @override
  String get faxErrorCallLimit => 'Досягнуто ліміту дзвінків внутрішнього номера відправника.';

  @override
  String get faxErrorCancelled => 'Факс скасовано.';

  @override
  String get faxErrorDocumentError => 'Документ факсу не вдалося прочитати.';

  @override
  String get faxErrorFailed => 'Факс не вдався.';

  @override
  String get faxErrorFaxFailed => 'Факсові апарати не змогли завершити факс.';

  @override
  String get faxErrorHungUp => 'Інша сторона поклала слухавку під час факсу.';

  @override
  String get faxErrorIncomplete => 'Дійшли не всі сторінки.';

  @override
  String get faxErrorInterrupted => 'Сервер перезапустився під час факсу.';

  @override
  String faxErrorLineDropped(String page) {
    return 'Зв’язок обірвався на сторінці $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'Під час цього факсу сервер перезапустився, тож факс міг дійти до одержувача. Перевірте в нього, перш ніж надсилати знову.';

  @override
  String get faxErrorNegotiationFailed => 'Факси не змогли домовитися, як надсилати.';

  @override
  String get faxErrorNoAnswer => 'Ніхто не відповів.';

  @override
  String get faxErrorNoExtension => 'Відправник не має внутрішнього номера.';

  @override
  String get faxErrorNoPages => 'Не дійшла жодна сторінка.';

  @override
  String get faxErrorNoRoute => 'Жодне вихідне правило не охоплює цей номер.';

  @override
  String get faxErrorNotAFax => 'За номером відповів не факс.';

  @override
  String get faxErrorRecipientInvalid => 'Факси не можуть іти на цей номер.';

  @override
  String get faxErrorRefused => 'Виклики на цей номер відхиляються.';

  @override
  String get faxErrorSenderLeft => 'Відправник більше не може надсилати з цієї скриньки.';

  @override
  String get faxErrorTimeout => 'Факс тривав надто довго.';

  @override
  String get faxErrorTooLarge => 'Факс був завеликий, щоб його зберегти.';

  @override
  String get faxErrorTransmissionFailed => 'Сторінки не пройшли без помилок.';

  @override
  String get faxErrorTrunksFailed => 'Жоден транк не зміг прийняти виклик.';

  @override
  String get faxErrorUnavailable => 'Номер був недоступний.';

  @override
  String get faxErrorUnknownNumber => 'Номера не існує.';

  @override
  String faxFileDown(String name) {
    return 'Перемістити $name вниз';
  }

  @override
  String faxFileRemove(String name) {
    return 'Прибрати $name';
  }

  @override
  String faxFileUp(String name) {
    return 'Підняти $name';
  }

  @override
  String get faxFiles => 'Файли';

  @override
  String get faxForward => 'Переслати поштою…';

  @override
  String faxForwardDomains(String domains) {
    return 'Лише адреси в доменах $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'name@example.com';

  @override
  String get faxForwardSend => 'Переслати';

  @override
  String get faxForwardTitle => 'Переслати поштою';

  @override
  String get faxForwardTo => 'Кому';

  @override
  String get faxForwardedOne => 'Факс іде поштою.';

  @override
  String get faxFrom => 'Від';

  @override
  String get faxLeftMinute => 'залишилася приблизно 1 хвилина';

  @override
  String faxLeftMinutes(String count) {
    return 'залишилося приблизно $count хв';
  }

  @override
  String get faxLeftSeconds => 'залишилося кілька секунд';

  @override
  String get faxLeftUnderMinute => 'залишилося менше хвилини';

  @override
  String get faxLoadFailed => 'Не вдалося завантажити факси.';

  @override
  String get faxMarkUnread => 'Позначити непрочитаним';

  @override
  String faxMore(String name) {
    return 'Більше для факсу з $name';
  }

  @override
  String get faxMyBox => 'Особиста';

  @override
  String get faxNew => 'Новий факс';

  @override
  String get faxNewTo => 'Новий факс на цей номер';

  @override
  String get faxNoBoxText => 'Попроси в адміністратора факсову скриньку.';

  @override
  String get faxNoBoxTitle => 'Немає факсової скриньки';

  @override
  String get faxNoCamera => 'На цьому пристрої немає камери для сканування.';

  @override
  String get faxNoPictures => 'Цей сервер не може показати сторінки. Завантаж PDF, щоб прочитати факс.';

  @override
  String get faxNone => 'Факсів ще немає.';

  @override
  String get faxNoneFound => 'Жоден факс не підходить.';

  @override
  String get faxNote => 'Нотатка на титульній сторінці';

  @override
  String get faxNotePlaceholder => 'Нотатка для одержувача';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'Факс для $name не надіслано. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'Факс для $name надіслано.';
  }

  @override
  String faxPage(String page) {
    return 'Сторінка $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Сторінка $page з $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count сторінка';
  }

  @override
  String faxPagesOther(String count) {
    return 'Сторінок: $count';
  }

  @override
  String get faxPagesStrip => 'Сторінки';

  @override
  String get faxPhotos => 'Фото';

  @override
  String get faxPreview => 'Сторінки такими, як їх отримає одержувач';

  @override
  String get faxPreviewEmpty => 'Додай документ або титульну сторінку, щоб побачити сторінки.';

  @override
  String get faxPreviewLoading => 'Готуємо сторінки';

  @override
  String get faxPreviewTo => 'Почни з номера факсу або імені.';

  @override
  String get faxPrint => 'Друкувати';

  @override
  String get faxPrintAgain => 'Друкувати знову';

  @override
  String faxPrintCancelled(String printer) {
    return 'Не надруковано: $printer вилучено.';
  }

  @override
  String get faxPrintElsewhere => 'Друкувати на іншому принтері';

  @override
  String get faxPrintElsewhereNone => 'Немає іншого готового принтера.';

  @override
  String faxPrintFailed(String printer) {
    return 'Не надруковано на $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Надруковано на $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Друкується на $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Можливо, вже надруковано на $printer. Перевірте там, перш ніж друкувати знову.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Очікує на $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Відкинути';

  @override
  String get faxPrintoutsDiscardMessage => 'Їх буде видалено з цього комп’ютера. Щоб надіслати, надрукуйте їх знову.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Відкинути роздруківку, що чекає?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Відкинути роздруківки, що чекають ($count)?';
  }

  @override
  String get faxPrintoutsJoin => 'Додати сторінки до цього факсу';

  @override
  String faxPrintoutsMoreOne(String count) {
    return 'Ще роздруківок чекає: $count';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return 'Ще роздруківок чекає: $count';
  }

  @override
  String get faxPrintoutsOpen => 'Відкрити';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count роздруківка чекає з $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return 'Роздруківок чекає з $time: $count';
  }

  @override
  String get faxProgressConnected => 'З\'єднано';

  @override
  String get faxProgressDialling => 'Набір номера';

  @override
  String faxProgressFailed(String reason) {
    return 'Не надіслано. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Не отримано. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Отримання сторінки $page, $speed кбіт/с';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, нова спроба о $time ($attempt з $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Надсилання сторінки $page з $pages, $speed кбіт/с';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Надсилання сторінки $page з $pages';
  }

  @override
  String get faxProgressWaiting => 'Чекає на надсилання';

  @override
  String get faxReasonBusy => 'Зайнято';

  @override
  String get faxReasonCallLimit => 'Досягнуто ліміту дзвінків';

  @override
  String get faxReasonFailed => 'Не вдалося';

  @override
  String get faxReasonFaxFailed => 'Факсапарати не порозумілися';

  @override
  String get faxReasonHungUp => 'Інша сторона поклала слухавку';

  @override
  String get faxReasonNoAnswer => 'Немає відповіді';

  @override
  String get faxReasonTimeout => 'Тривало задовго';

  @override
  String get faxReasonTrunksFailed => 'Немає вільної лінії';

  @override
  String get faxReasonUnavailable => 'Недоступний';

  @override
  String get faxReceived => 'отримано';

  @override
  String get faxRefuseCorrupt => 'Файл не читається. Відкрий його, збережи як PDF і додай знову.';

  @override
  String get faxRefuseFailed => 'Не вдається підготувати факс. Спробуй за мить.';

  @override
  String get faxRefuseNoExtension => 'Щоб надсилати факси, потрібен внутрішній номер. Попроси його в адміністратора.';

  @override
  String get faxRefuseNumber => 'Це не номер факсу. Перевір його і введи знову.';

  @override
  String get faxRefusePdf =>
      'Цей сервер не читає PDF. Додай сторінки як зображення або попроси адміністратора встановити poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'Файли більші за $size. Залиш частину або відскануй із меншою роздільністю.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Факс має не більше $pages сторінок. Прибери сторінки або надішли два факси.';
  }

  @override
  String get faxRefuseUnsupported => 'Цей файл не PDF і не зображення. Збережи його як PDF і додай знову.';

  @override
  String get faxRetried => 'Факс надсилається знову.';

  @override
  String get faxScan => 'Сканувати';

  @override
  String get faxScanAgain => 'Зняти ще раз';

  @override
  String get faxScanCrop => 'Перетягни кути до країв сторінки.';

  @override
  String faxScanName(String page) {
    return 'Скан $page';
  }

  @override
  String get faxScanUse => 'Використати сторінку';

  @override
  String get faxSearch => 'Пошук факсів';

  @override
  String get faxSearchPlaceholder => 'Ім\'я, номер або тема';

  @override
  String get faxSend => 'Надіслати факс';

  @override
  String get faxSendAgain => 'Надіслати знову';

  @override
  String get faxSendNow => 'Надіслати';

  @override
  String faxSendPagesOne(String count) {
    return 'Надіслати $count сторінку';
  }

  @override
  String faxSendPagesOther(String count) {
    return 'Надіслати сторінок: $count';
  }

  @override
  String get faxSent => 'надіслано';

  @override
  String get faxShare => 'Поділитися PDF';

  @override
  String get faxStageDone => 'Готово';

  @override
  String get faxStatusCancelled => 'Скасовано';

  @override
  String get faxStop => 'Зупинити факс';

  @override
  String get faxSwitch => 'Голосова пошта або факс';

  @override
  String faxTabNew(String count) {
    return 'Голосова пошта і факс, нових: $count';
  }

  @override
  String get faxTo => 'Кому';

  @override
  String get faxToChange => 'Вибрати іншого одержувача';

  @override
  String get faxToPlaceholder => 'Номер факсу або ім\'я';

  @override
  String get faxUnknownNumber => 'Невідомий номер';

  @override
  String get faxUnread => 'непрочитаний';

  @override
  String forwardActiveAll(String number) {
    return 'Усі дзвінки йдуть на $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Дзвінки, коли зайнято, йдуть на $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Дзвінки без відповіді йдуть на $number';
  }

  @override
  String get forwardTurnOff => 'Вимкнути';

  @override
  String forwardingAllCallers(String when) {
    return '$when: усі абоненти';
  }

  @override
  String get forwardingAllCallersShort => 'Усі абоненти';

  @override
  String get forwardingBoxUnknown => 'Скринька, якої ти не бачиш';

  @override
  String get forwardingBusyNow => 'Зайнято';

  @override
  String get forwardingCallerPattern => 'Абоненти';

  @override
  String get forwardingCallerPatternHint =>
      'Номер, внутрішній номер, anonymous або цифри з * на початку чи в кінці. Порожньо для всіх абонентів.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Абоненти: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'Переадресацію тим часом змінено. Тепер показано поточний стан; зроби свою зміну ще раз.';

  @override
  String get forwardingChooseBox => 'Вибери скриньку';

  @override
  String get forwardingChooseExtension => 'Виберіть внутрішній номер';

  @override
  String get forwardingColDays => 'Дні';

  @override
  String get forwardingDaysEvery => 'Щодня';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, з $from до $to';
  }

  @override
  String get forwardingDaysWeekdays => 'З понеділка до п\'ятниці';

  @override
  String get forwardingDaysWeekend => 'Вихідні';

  @override
  String get forwardingDid => 'Набраний номер';

  @override
  String get forwardingDidHint => 'Лише дзвінки на цей номер. Порожньо для всіх дзвінків.';

  @override
  String forwardingDidLine(String number) {
    return 'На $number';
  }

  @override
  String get forwardingDndNote =>
      'Не турбувати не вмикає дзвінок на жодному пристрої. Дзвінки йдуть туди, куди кажуть правила нижче, або завершуються. Протягом години після екстреного виклику дзвінки ззовні все одно дзвонять, бо може передзвонювати екстрена служба.';

  @override
  String get forwardingDuration => 'На який час';

  @override
  String get forwardingDurationHint => 'Після цього статус повертається до попереднього.';

  @override
  String get forwardingDurationNone => 'Доки я не зміню';

  @override
  String get forwardingExceptionAdd => 'Додати виняток';

  @override
  String get forwardingExceptionAddTitle => 'Додати виняток';

  @override
  String get forwardingExceptionDelete => 'Видалити';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Видалити виняток $name? Його дзвінки знову підуть за правилами статусу.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Видалити виняток';

  @override
  String get forwardingExceptionDeleted => 'Виняток видалено.';

  @override
  String get forwardingExceptionDestination => 'Куди йдуть дзвінки';

  @override
  String get forwardingExceptionEdit => 'Змінити';

  @override
  String get forwardingExceptionEditTitle => 'Змінити виняток';

  @override
  String get forwardingExceptionName => 'Назва';

  @override
  String get forwardingExceptionNameHint => 'Щоб знайти його знову, наприклад Офіс у Гамбурзі.';

  @override
  String get forwardingExceptionSave => 'Зберегти виняток';

  @override
  String get forwardingExceptionSaved => 'Виняток збережено.';

  @override
  String get forwardingExceptionUnnamed => 'Без назви';

  @override
  String get forwardingExceptionsEmpty => 'Винятків немає. Кожен дзвінок іде за правилами статусу.';

  @override
  String get forwardingExceptionsNote =>
      'Винятки діють перед правилами статусу, у цьому порядку. Дзвінок бере перший, що підходить до абонента, номера й часу.';

  @override
  String get forwardingExceptionsTitle => 'Винятки';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: зовнішні абоненти';
  }

  @override
  String get forwardingFollowHours => 'Змінювати статус за робочим часом';

  @override
  String get forwardingFollowHoursHint => 'Статус, установлений вручну, діє до наступної зміни робочого часу.';

  @override
  String get forwardingFrom => 'З';

  @override
  String get forwardingHoursInvalid => 'Введіть обидва часи або жодного, і щоб вони відрізнялися.';

  @override
  String get forwardingHoursNote => 'Без днів діє щодня. Без часу діє весь день. Час вказано в часовому поясі відділу.';

  @override
  String get forwardingHoursTitle => 'Дні та час';

  @override
  String get forwardingIgnoreRingGroups => 'Не залучати мене до дзвінків групам дзвінка';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: абоненти цієї АТС';
  }

  @override
  String get forwardingLoadFailed => 'Не вдалося завантажити.';

  @override
  String get forwardingMessage => 'Повідомлення';

  @override
  String get forwardingMessageHint => 'Інші бачать його поруч із вашим статусом, наприклад Повернуся о 14:00.';

  @override
  String get forwardingMobileConfirm => 'Приймати дзвінки на мобільному клавішею 1';

  @override
  String get forwardingMobileConfirmHint =>
      'Мобільний чує сигнал і бере дзвінок клавішею 1. Якщо відповідає голосова пошта мобільного, дзвінок вважається без відповіді.';

  @override
  String get forwardingMobileNumber => 'Номер мобільного';

  @override
  String get forwardingMobileNumberHint =>
      'Номер, на який дзвонить Мій мобільний. Дзвінок іде як ваш власний, з вашою забороною дзвінків.';

  @override
  String get forwardingMobileTitle => 'Мій мобільний';

  @override
  String get forwardingMultipleCalls => 'Приймати інші дзвінки під час розмови';

  @override
  String get forwardingMultipleCallsHint => 'Вимкнено: поки ви в розмові, нові дзвінки йдуть за правилом «зайнято».';

  @override
  String get forwardingNameCustom1 => 'Назва першого власного статусу';

  @override
  String get forwardingNameCustom2 => 'Назва другого власного статусу';

  @override
  String get forwardingNamesNote => 'Ваші назви для двох власних статусів. Порожньо бере назву АТС.';

  @override
  String get forwardingNamesTitle => 'Назви статусів';

  @override
  String get forwardingNoExtension =>
      'Ваш обліковий запис не має внутрішнього номера, тож і статусу та переадресації немає. Попросіть його в адміністратора.';

  @override
  String get forwardingOfficeHoursTitle => 'Робочий час';

  @override
  String get forwardingPickPlace => 'Виберіть призначення';

  @override
  String get forwardingPush => 'Сповіщати застосунки про вхідні дзвінки';

  @override
  String get forwardingQueues => 'Черги';

  @override
  String get forwardingQueuesHint =>
      'Що цей статус робить із твоїми входами в черги. Вихід виводить тебе з черг і повертає, щойно ти обираєш статус, який не виводить.';

  @override
  String get forwardingQueuesKeep => 'Залишити як є';

  @override
  String get forwardingQueuesLogIn => 'Увійти в мої черги';

  @override
  String get forwardingQueuesLogOut => 'Вийти з моїх черг';

  @override
  String get forwardingRebound => 'Дзвонити знову тут, якщо там ніхто не відповість';

  @override
  String get forwardingRingDevices => 'Дзвонити на мої пристрої';

  @override
  String get forwardingRingDevicesHint => 'Вимкнено: кожен дзвінок одразу йде за правилом «немає відповіді».';

  @override
  String get forwardingRingMobile => 'Водночас дзвонити на мій мобільний';

  @override
  String get forwardingRingMobileHint => 'Потрібен номер мобільного нижче.';

  @override
  String get forwardingRingSeconds => 'Час дзвінка в секундах';

  @override
  String get forwardingRingSecondsHint =>
      'Скільки дзвонять пристрої, перш ніж дзвінок вважається без відповіді. 0 бере час внутрішнього номера.';

  @override
  String get forwardingRingSecondsInvalid => 'Час дзвінка 0 або від 5 до 600 секунд.';

  @override
  String get forwardingRulesNote =>
      'Виберіть статус і вкажіть, куди йдуть його дзвінки. Абоненти цієї АТС і зовнішні абоненти можуть іти в різні місця.';

  @override
  String get forwardingRulesTitle => 'Переадресація за статусом';

  @override
  String get forwardingSameForAll => 'Однаково для всіх абонентів';

  @override
  String get forwardingSave => 'Зберегти переадресацію';

  @override
  String get forwardingSaveFailed => 'Не вдалося зберегти переадресацію.';

  @override
  String get forwardingSaved => 'Переадресацію збережено.';

  @override
  String get forwardingSendTo => 'Надсилати дзвінки на';

  @override
  String get forwardingSkipHolidays => 'Не у святкові дні';

  @override
  String get forwardingStatusCustom1 => 'Обід';

  @override
  String get forwardingStatusCustom2 => 'Відрядження';

  @override
  String get forwardingTargetBusy => 'Сигнал «зайнято»';

  @override
  String get forwardingTargetCallFlow => 'Сценарій дзвінків';

  @override
  String get forwardingTargetExtension => 'Інший внутрішній номер';

  @override
  String get forwardingTargetExternal => 'Зовнішній номер';

  @override
  String get forwardingTargetFax => 'Факсова скринька';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'У правилі статусу $status бракує внутрішнього номера або номера.';
  }

  @override
  String get forwardingTargetMenu => 'Меню';

  @override
  String get forwardingTargetMissing => 'Виберіть внутрішній номер або введіть номер.';

  @override
  String get forwardingTargetMyMobile => 'Мій мобільний';

  @override
  String get forwardingTargetNone => 'Нікуди, завершити дзвінок';

  @override
  String get forwardingTargetQueue => 'Черга';

  @override
  String get forwardingTargetRingGroup => 'Група дзвінків';

  @override
  String get forwardingTargetUnknown => 'Ціль, яку ти не бачиш';

  @override
  String get forwardingTargetVoicemail => 'Голосова пошта';

  @override
  String get forwardingTo => 'До';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'До $at, потім $status';
  }

  @override
  String get forwardingWhenBreak => 'Під час перерв';

  @override
  String get forwardingWhenBusy => 'Коли зайнято';

  @override
  String get forwardingWhenBusyHint => 'Коли ви не приймаєте більше дзвінків або відхиляєте один.';

  @override
  String get forwardingWhenClosed => 'Поза годинами роботи';

  @override
  String get forwardingWhenHoliday => 'У свята';

  @override
  String get forwardingWhenNoAnswer => 'Коли ніхто не відповідає';

  @override
  String get forwardingWhenNoAnswerHint => 'Після часу дзвінка або одразу, якщо жоден пристрій не дзвонить.';

  @override
  String get forwardingWhenOpen => 'У години роботи';

  @override
  String get forwardingWhenTimes => 'У певні дні та години';

  @override
  String get forwardingWhenUnregistered => 'Коли жоден пристрій не в мережі';

  @override
  String get forwardingWhenUnregisteredHint => 'Коли жоден із ваших телефонів, застосунків чи вебтелефонів не ввійшов.';

  @override
  String get hold => 'Утримання';

  @override
  String get keypad => 'Клавіатура';

  @override
  String get knockAdmit => 'Впустити';

  @override
  String knockCount(String count) {
    return 'Очікують: $count';
  }

  @override
  String get knockDeny => 'Відхилити';

  @override
  String get knockFailed => 'Не вдалося. Спробуйте ще раз.';

  @override
  String get knockJoin => 'Приєднатися';

  @override
  String knockMore(String count) {
    return 'Чекають ще: $count';
  }

  @override
  String get knockNone => 'Зараз ніхто не чекає';

  @override
  String get knockNotice => 'Хтось чекає на вашу нараду';

  @override
  String get knockPersonal => 'Особиста кімната';

  @override
  String get knockTitle => 'Хто чекає на ваші наради';

  @override
  String get microphone => 'Мікрофон';

  @override
  String get mute => 'Вимкнути мікрофон';

  @override
  String get password => 'Пароль';

  @override
  String get phoneDeviceDisabled => 'Цей пристрій вимкнено для дзвінків. Попроси адміністратора увімкнути його.';

  @override
  String get phoneDeviceRemoved => 'Цей пристрій видалено. Підключіться знову, щоб здійснювати й приймати дзвінки тут.';

  @override
  String get phoneNoCalls => 'Зараз на цьому пристрої немає дзвінків.';

  @override
  String get phoneReplaced => 'Телефон відкрито в іншій копії цього застосунку.';

  @override
  String get phoneServerRefused => 'Сервер не прийняв цей пристрій.';

  @override
  String get phoneSetupCopy => 'Копіювати посилання';

  @override
  String get phoneSetupExpired => 'Термін дії посилання для налаштування минув.';

  @override
  String get phoneSetupHide => 'Сховати';

  @override
  String get phoneSetupLink => 'Посилання для налаштування застосунку';

  @override
  String get phoneSetupQr => 'QR-код для налаштування застосунку';

  @override
  String get phoneSetupReplace => 'Замінити';

  @override
  String get phoneSetupScan => 'Відскануйте цей код у NeoPBX. Посилання одноразове й діє п’ять хвилин.';

  @override
  String get phoneSetupShow => 'Показати QR-код';

  @override
  String get phoneSetupTitle => 'Налаштувати застосунок на телефоні';

  @override
  String get phoneSignInUnreadable =>
      'Застосунок не може прочитати збережений вхід. Розблокуй сховище ключів або увійди знову.';

  @override
  String get pushCheckBattery => 'Економія заряду може заважати дзвінкам дзвонити, коли NeoPBX працює у фоні.';

  @override
  String get pushCheckDoNotDisturb => 'Режим «Не турбувати» затримує дзвінки. Дозвольте дзвінки від усіх, щоб їх чути.';

  @override
  String get pushCheckFullScreen => 'Дзвінки не можуть займати весь екран, коли телефон заблоковано.';

  @override
  String get pushCheckMicrophone => 'Мікрофон для NeoPBX вимкнено. Співрозмовник вас не чує.';

  @override
  String get pushCheckNotifications =>
      'Сповіщення для NeoPBX вимкнено. Коли застосунок закрито, дзвінки можуть не з’являтися.';

  @override
  String get pushChecksOk => 'Ніщо на цьому телефоні не заважає дзвінкам дзвонити.';

  @override
  String get pushChecksText => 'Перевірте, що дзвінки надходять на цей телефон, коли NeoPBX закрито.';

  @override
  String get pushChecksTitle => 'Дзвінки, коли застосунок закрито';

  @override
  String get pushEndedOffline => 'Дзвінок завершився, поки цей телефон був офлайн.';

  @override
  String get pushNewFax => 'Новий факс';

  @override
  String get pushNewVoicemail => 'Нове голосове повідомлення';

  @override
  String get pushOnlyWhileOpen =>
      'У цій версії немає служби push-сповіщень, тому дзвінки надходять лише тоді, коли NeoPBX відкрито.';

  @override
  String get pushProvisionalCaller => 'Дзвінок NeoPBX';

  @override
  String get pushTestButton => 'Надіслати тестовий дзвінок на цей телефон';

  @override
  String get pushTestCallName => 'Тестовий дзвінок NeoPBX';

  @override
  String get pushTestLost =>
      'Тестовий дзвінок вийшов із телефонної системи, але не дійшов до цього телефону. Перевірте пункти вище.';

  @override
  String get pushTestRang => 'Тестовий дзвінок пролунав на цьому телефоні.';

  @override
  String get pushTestRefused =>
      'Служба push відхилила тестовий дзвінок. Попросіть адміністратора перевірити push-ретранслятор.';

  @override
  String get pushTestSent =>
      'Закрийте застосунок або заблокуйте телефон зараз. Тестовий дзвінок пролунає через 10 секунд.';

  @override
  String get pushTestUnknown => 'Телефонна система не може сказати, що сталося з тестовим дзвінком.';

  @override
  String get pushTestWaiting => 'Тестовий дзвінок у дорозі.';

  @override
  String get queuesActionFailed => 'Не вдалося. Спробуйте ще раз.';

  @override
  String get queuesEndBreak => 'Завершити перерву';

  @override
  String get queuesLogInAll => 'Увійти в усі';

  @override
  String get queuesLogOutAll => 'Вийти з усіх';

  @override
  String get queuesLoggedIn => 'Увійшов';

  @override
  String queuesLoggedInTo(String name) {
    return 'Увійшов у $name';
  }

  @override
  String get queuesMineFailed => 'Не вдалося завантажити ваші черги.';

  @override
  String get queuesOnBreakSince => 'Перерва з';

  @override
  String get queuesStateAvailable => 'Вільний';

  @override
  String get queuesStateBusy => 'Розмовляє';

  @override
  String get queuesStateLoggedOut => 'Вийшов';

  @override
  String get queuesStateOnBreak => 'На перерві';

  @override
  String get queuesStateRinging => 'Дзвонить';

  @override
  String get queuesStateWrapUp => 'Обробка після дзвінка';

  @override
  String get queuesTakeBreak => 'Зробити перерву';

  @override
  String get queuesTitle => 'Мої черги';

  @override
  String get readOnlyPage => 'Ви можете переглядати цю сторінку, але не змінювати її.';

  @override
  String get recentAddContact => 'Додати до контактів';

  @override
  String get recentAll => 'Усі';

  @override
  String get recentCallBack => 'Передзвонити';

  @override
  String get recentContactsDenied => 'Дозвольте доступ до контактів у налаштуваннях телефона, щоб зберегти цей номер.';

  @override
  String get recentCopyNumber => 'Скопіювати номер';

  @override
  String get recentDetailFailed => 'Не вдалося завантажити подробиці дзвінка.';

  @override
  String get recentEarpiece => 'Слухавка';

  @override
  String get recentElsewhere => 'Відповів хтось інший';

  @override
  String get recentEmptyIncoming => 'Немає вхідних викликів.';

  @override
  String get recentEmptyMissed => 'Немає пропущених викликів.';

  @override
  String get recentEmptyOutgoing => 'Немає вихідних викликів.';

  @override
  String get recentEmptyText => 'Тут з’являються дзвінки, які ти робиш і приймаєш на будь-якому своєму пристрої.';

  @override
  String get recentEmptyTitle => 'Ще немає дзвінків';

  @override
  String get recentFactCall => 'Виклик';

  @override
  String get recentFactDevice => 'Пристрій';

  @override
  String get recentFactLength => 'Тривалість';

  @override
  String get recentFactLine => 'Лінія';

  @override
  String get recentFactQuality => 'Якість';

  @override
  String get recentFactQueue => 'Черга';

  @override
  String get recentFactWhen => 'Коли';

  @override
  String get recentHelpLine => 'Лінія допомоги';

  @override
  String get recentHiddenNumber => 'Прихований номер';

  @override
  String get recentIncoming => 'Вхідний';

  @override
  String get recentLoadFailed => 'Не вдалося завантажити дзвінки.';

  @override
  String get recentLoadMore => 'Завантажити ще';

  @override
  String get recentMissed => 'Пропущений';

  @override
  String get recentMissedAsFax => 'Пропущений дзвінок, звучав як факс';

  @override
  String get recentNoExtension => 'Ваш обліковий запис ще не має внутрішнього номера.';

  @override
  String get recentOpenDialPad => 'Відкрити клавіатуру';

  @override
  String get recentOutgoing => 'Вихідний';

  @override
  String get recentPause => 'Пауза';

  @override
  String get recentPlay => 'Відтворити';

  @override
  String get recentPlayerFailed => 'Не вдалося відтворити звук.';

  @override
  String get recentPosition => 'Позиція';

  @override
  String get recentRecordingForbidden => 'Ви не можете прослуховувати записи на цьому сервері.';

  @override
  String get recentRecordingProcessing => 'Запис готується.';

  @override
  String get recentRecordingTitle => 'Запис';

  @override
  String get recentSavedContact => 'Збережено в контактах';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Мовець $channel';
  }

  @override
  String get recentSummaryTitle => 'Підсумок';

  @override
  String get recentTranscribe => 'Транскрибувати';

  @override
  String get recentTranscriptLoadFailed => 'Не вдалося завантажити транскрипцію.';

  @override
  String get recentTranscriptNone => 'Транскрипції немає.';

  @override
  String get recentTranscriptPending => 'Транскрипція створюється.';

  @override
  String get recentTranscriptSilent => 'Ніхто нічого не сказав.';

  @override
  String get recentTranscriptTitle => 'Транскрипція';

  @override
  String get record => 'Записати';

  @override
  String get recordingsActionFailed => 'Не вдалося. Спробуйте ще раз.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from до $to';
  }

  @override
  String get recordingsDelete => 'Видалити';

  @override
  String get recordingsDeleteConfirm => 'Запис буде видалено на сервері та в архіві. Це не можна скасувати.';

  @override
  String get recordingsDeleteTitle => 'Видалити цей запис?';

  @override
  String get recordingsEmpty => 'Ще жоден виклик не записано.';

  @override
  String get recordingsLoadFailed => 'Не вдалося завантажити записи.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: не записано';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: не записано з $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: не записано з $from до $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: не записано до $to';
  }

  @override
  String get recordingsNotPlayable => 'Цей запис не має файлу для відтворення.';

  @override
  String get recordingsTitle => 'Записи';

  @override
  String get recoveryCode => 'Код відновлення';

  @override
  String get refresh => 'Оновити';

  @override
  String get retry => 'Повторити';

  @override
  String get save => 'Зберегти';

  @override
  String get sessionsAppHeading => 'Сеанси застосунків';

  @override
  String get sessionsBrowserHeading => 'Сесії браузера';

  @override
  String get sessionsBrowserWebOnly => 'Сесії браузера можна переглядати та завершувати лише у вебконсолі.';

  @override
  String get sessionsEmpty => 'Сеансів немає.';

  @override
  String get sessionsEnd => 'Завершити';

  @override
  String get sessionsEndFailed => 'Не вдалося завершити сеанс.';

  @override
  String get sessionsEndThisPhone =>
      'Це вийде з цієї телефонної системи на цьому телефоні. Ти зможеш увійти знову пізніше.';

  @override
  String sessionsLastSeen(String time) {
    return 'Остання активність: $time';
  }

  @override
  String get sessionsLoadFailed => 'Не вдалося завантажити сеанси.';

  @override
  String get sessionsOwnNote => 'Де зараз виконано вхід у твій обліковий запис.';

  @override
  String get sessionsSignOutEverywhere => 'Вийти всюди…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Кожен сеанс твого облікового запису завершиться, і цей теж. Потім ти увійдеш знову.';

  @override
  String sessionsStartedAt(String date) {
    return 'Вхід $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Вхід $date з $ip';
  }

  @override
  String get sessionsTitle => 'Сеанси';

  @override
  String get sessionsUnknownDevice => 'Невідомий браузер';

  @override
  String get settingsAbout => 'Про застосунок';

  @override
  String get settingsAllowNotifications => 'Дозволити сповіщення';

  @override
  String get settingsAppLock => 'Блокування додатку';

  @override
  String get settingsAppLock15m => '15 хвилин';

  @override
  String get settingsAppLock1m => '1 хвилина';

  @override
  String get settingsAppLock30m => '30 хвилин';

  @override
  String get settingsAppLock5m => '5 хвилин';

  @override
  String get settingsAppLockAfter => 'Блокувати через';

  @override
  String get settingsAppLockHint =>
      'Блокує відкриття додатка відбитком пальця, розпізнаванням обличчя або блокуванням екрана телефону та приховує вміст у перемикачі додатків. Вхідні виклики й сповіщення показуються й надалі.';

  @override
  String get settingsAppLockImmediately => 'Негайно';

  @override
  String get settingsAppLockUnavailable =>
      'Спочатку налаштуй відбиток пальця, розпізнавання обличчя або блокування екрана в налаштуваннях телефону.';

  @override
  String get settingsAppLockedReason => 'Розблокувати NeoPBX';

  @override
  String get settingsAppLockedTitle => 'NeoPBX заблоковано';

  @override
  String get settingsAppUnlock => 'Розблокувати';

  @override
  String get settingsAppearance => 'Вигляд';

  @override
  String get settingsCallWaiting => 'Очікування виклику';

  @override
  String get settingsCalls => 'Дзвінки';

  @override
  String get settingsClose => 'Закрити налаштування';

  @override
  String get settingsDefaultRoute => 'Стандартний аудіовихід';

  @override
  String get settingsDeviceOffline => 'Не в мережі';

  @override
  String get settingsDeviceOnline => 'У мережі';

  @override
  String get settingsDevicesEmpty => 'Немає зареєстрованих пристроїв.';

  @override
  String get settingsDevicesHeading => 'Зареєстровані пристрої';

  @override
  String get settingsDevicesNoPermission => 'Лише адміністратори можуть переглядати пристрої цієї телефонної системи.';

  @override
  String get settingsDiagnostics => 'Зберегти діагностику';

  @override
  String get settingsDiagnosticsFailed => 'Не вдалося зберегти файл діагностики.';

  @override
  String get settingsDiagnosticsHint => 'Записує файл без токенів, номерів телефонів та імен.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Діагностику збережено в $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Якщо дзвінок пішов не так, збережіть це одразу після нього й надішліть файл тому, хто керує вашою телефонною системою.';

  @override
  String get settingsForwarding => 'Переадресація';

  @override
  String get settingsForwardingTitle => 'Статус і переадресація';

  @override
  String get settingsGallery => 'Галерея компонентів';

  @override
  String get settingsInputLevel => 'Рівень сигналу';

  @override
  String get settingsLanguage => 'Мова';

  @override
  String get settingsLicences => 'Ліцензії';

  @override
  String get settingsLicencesNotices => 'Повідомлення третіх сторін';

  @override
  String get settingsLicencesPackages => 'Пакети';

  @override
  String get settingsMoveDown => 'Перемістити вниз';

  @override
  String get settingsMoveUp => 'Перемістити вгору';

  @override
  String get settingsNoiseDefault => 'Приглушення шуму за замовчуванням';

  @override
  String get settingsNotifications => 'Сповіщення';

  @override
  String get settingsNotifyCalls => 'Вхідні дзвінки';

  @override
  String get settingsNotifyFax => 'Факси';

  @override
  String get settingsNotifyHidePreview => 'Приховати відправника та текст повідомлення';

  @override
  String get settingsNotifyHidePreviewHint => 'Показує лише NeoPBX і Нове повідомлення, без швидкої відповіді.';

  @override
  String get settingsNotifyMeetings => 'Зустрічі';

  @override
  String get settingsNotifyMessages => 'Повідомлення';

  @override
  String get settingsNotifyMissed => 'Пропущені дзвінки';

  @override
  String get settingsNotifyOngoing => 'Поточні дзвінки';

  @override
  String get settingsNotifyPermissionOff => 'Сповіщення вимкнено в налаштуваннях телефону.';

  @override
  String get settingsNotifyVoicemail => 'Голосова пошта';

  @override
  String get settingsOpenPhoneSettings => 'Відкрити налаштування телефону';

  @override
  String get settingsPermissionDefault => 'Ще не запитано';

  @override
  String get settingsPermissionDenied => 'Заблоковано';

  @override
  String get settingsPermissionGranted => 'Дозволено';

  @override
  String get settingsPhoneCallList => 'Показувати дзвінки в журналі викликів телефону';

  @override
  String get settingsPhoneSystemActive => 'Клавіатура телефонує звідси';

  @override
  String get settingsPhoneSystemName => 'Назва на цьому телефоні';

  @override
  String get settingsPhoneSystemRename => 'Перейменувати';

  @override
  String get settingsPhoneSystemRenameTitle => 'Перейменувати телефонну систему';

  @override
  String get settingsPlayTone => 'Відтворити мелодію дзвінка';

  @override
  String get settingsRemove => 'Видалити з цього телефона';

  @override
  String get settingsRemoveEmergency => 'Триває екстрений виклик. Спочатку завершіть його.';

  @override
  String get settingsRemoveText => 'Застосунок вийде й забуде цю телефонну систему. Ти зможеш додати її знову пізніше.';

  @override
  String settingsRemoveTitle(String name) {
    return 'Видалити $name?';
  }

  @override
  String get settingsRingTone => 'Мелодія дзвінка';

  @override
  String get settingsRingToneSystem => 'Стандартний мелодії телефону';

  @override
  String get settingsRouteBluetooth => 'Bluetooth або гарнітура';

  @override
  String get settingsRouteEarpiece => 'Телефон';

  @override
  String get settingsRouteSpeaker => 'Гучномовець';

  @override
  String get settingsRunSetup => 'Запустити налаштування знову';

  @override
  String get settingsSameAsPhone => 'Як на телефоні';

  @override
  String get settingsSecurity => 'Безпека';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: сервер $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: версія недоступна';
  }

  @override
  String get settingsSessionsAndDevices => 'Сеанси та пристрої';

  @override
  String get settingsSessionsThisPhone => 'Цей телефон';

  @override
  String get settingsSignInAgain => 'Увійти знову';

  @override
  String get settingsSignOutAfterCall => 'Вийде після завершення дзвінка.';

  @override
  String get settingsSignOutNotDeleted =>
      'Ви вийшли. Збережений вхід поки не вдалося видалити з цього пристрою. NeoPBX спробує ще раз.';

  @override
  String get settingsSignOutPhone => 'Вийти на цьому телефоні';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Ти більше не отримуватимеш дзвінки з $name на цьому телефоні, доки не увійдеш знову.';
  }

  @override
  String get settingsSmartPaste => 'Розумне вставлення';

  @override
  String get settingsSmartPasteHint => 'Пропонувати дзвінок або вставлення, коли в буфері обміну є номер телефону.';

  @override
  String get settingsStaySignedIn => 'Залишитися в системі';

  @override
  String get settingsStopTest => 'Зупинити';

  @override
  String get settingsTestMic => 'Перевірити мікрофон';

  @override
  String get settingsTestSpeaker => 'Відтворити тестовий сигнал';

  @override
  String get settingsTitle => 'Налаштування';

  @override
  String get settingsToneBright => 'Яскрава';

  @override
  String get settingsToneChord => 'Акорд';

  @override
  String get settingsToneClassic => 'Класична';

  @override
  String get settingsToneSoft => 'М\'яка';

  @override
  String settingsVersion(String version) {
    return 'Версія $version';
  }

  @override
  String get settingsVibration => 'Вібрація';

  @override
  String get setupAudioText => 'Скажи щось. Смужка рухається, коли мікрофон тебе чує.';

  @override
  String get setupAudioTitle => 'Перевір звук';

  @override
  String get setupMicAllow => 'Дозволити мікрофон';

  @override
  String get setupMicAllowed => 'Доступ до мікрофона надано.';

  @override
  String get setupMicText =>
      'NeoPBX потрібен мікрофон для здійснення та прийому дзвінків. Звук передається лише під час розмови.';

  @override
  String get setupNotificationsAllowed => 'Сповіщення дозволено.';

  @override
  String get setupNotificationsText =>
      'NeoPBX використовує сповіщення для вхідних дзвінків, повідомлень і голосової пошти.';

  @override
  String get setupPlayTestSound => 'Відтворити тестовий звук';

  @override
  String get setupSkip => 'Пропустити';

  @override
  String get setupStart => 'Почати';

  @override
  String setupStep(String current, String total) {
    return 'Крок $current із $total';
  }

  @override
  String get setupSystemText =>
      'Дзвінки з клавіатури проходять через цю телефонну систему. Ти можеш додати іншу пізніше в Налаштуваннях.';

  @override
  String get setupSystemTitle => 'Вибери свою телефонну систему';

  @override
  String get signIn => 'Увійти';

  @override
  String get signInAddressNotAllowed => 'Ця телефонна система недоступна з вашої адреси.';

  @override
  String get signInCode => 'Код';

  @override
  String get signInCodeText =>
      'Відкрий застосунок автентифікації та введи шість цифр, які він показує для цієї телефонної системи.';

  @override
  String get signInCodeTitle => 'Введи код';

  @override
  String get signInEnrolAccountNote =>
      'Перш ніж продовжити, переконайся, що довіряєш цій телефонній системі. Телефон увійде в обліковий запис, який створив код.';

  @override
  String get signInEnrolCameraDenied =>
      'Дозволь доступ до камери в налаштуваннях телефону, щоб сканувати QR-код, або імпортуй файл налаштування.';

  @override
  String get signInEnrolCameraUnavailable =>
      'На цьому пристрої немає доступної камери. Імпортуй натомість файл налаштування.';

  @override
  String get signInEnrolConfirm => 'Увійти в цю телефонну систему';

  @override
  String get signInEnrolExpired =>
      'Термін дії цього коду налаштування минув або його вже використано. Створи новий у вебконсолі та спробуй ще раз.';

  @override
  String get signInEnrolInvalid => 'Цей код або файл налаштування недійсний.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'На цьому телефоні вже є $account у цій телефонній системі. Продовження замінить цей вхід.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Телефонна система: $host';
  }

  @override
  String get signInEnrolTitle => 'Підтвердити налаштування';

  @override
  String get signInErrorUnknown => 'Щось пішло не так. Спробуй ще раз.';

  @override
  String get signInImportFile => 'Імпортувати файл налаштування';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Обліковий запис: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Цей код не працює. Попросіть нового в того, хто його дав.';

  @override
  String get signInInviteNeedsBrowser =>
      'Ця телефонна система вимагає другого чинника, якого цей застосунок не налаштує. Відкрийте посилання в браузері, виберіть пароль, а потім увійдіть тут.';

  @override
  String get signInInviteNote =>
      'Продовжуйте, лише якщо це ви і ви довіряєте цій телефонній системі. Далі ви виберете, як входити.';

  @override
  String get signInInviteTitle => 'Ваше запрошення';

  @override
  String get signInMustEnrol =>
      'Твоя телефонна система спершу вимагає другий фактор. Налаштуй його у вебконсолі, а потім увійди тут.';

  @override
  String get signInNoKeyring =>
      'На цьому комп’ютері немає в’язки ключів, щоб безпечно зберегти твій вхід. Налаштуй GNOME Keyring або KWallet і спробуй ще раз.';

  @override
  String get signInNoMethods => 'Ця телефонна система не пропонує жодного способу входу для цього застосунку.';

  @override
  String get signInOtherAddress => 'Використати іншу адресу';

  @override
  String get signInPasskey => 'Увійти з ключем доступу';

  @override
  String get signInPasskeyFailed => 'Вхід за ключем доступу не вдався.';

  @override
  String get signInPasskeyNone => 'На цьому телефоні не знайдено ключа доступу для цієї телефонної системи.';

  @override
  String signInPresetServer(String host) {
    return 'Адміністратор задав цей сервер: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Увійти через $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'Вхід через $name не завершився.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Ця телефонна система ще не може впустити застосунок через $name. Увійди з паролем або звернися до адміністратора.';
  }

  @override
  String get signInRecoverySaved => 'Я їх зберіг';

  @override
  String get signInRecoveryText =>
      'Кожен код дає змогу увійти один раз, якщо ви загубите цей телефон. Зберігайте їх у надійному місці. Ви бачите їх лише зараз.';

  @override
  String get signInRecoveryTitle => 'Збережіть коди відновлення';

  @override
  String get signInScanQr => 'Сканувати QR-код';

  @override
  String get signInSessionAfterCall => 'Ваш сеанс завершено. Увійдіть знову після цього дзвінка.';

  @override
  String get signInSessionEnded => 'Твою сесію завершено на сервері, тому потрібно увійти ще раз.';

  @override
  String get signInSessionMigrated => 'У застосунку оновлено спосіб входу, тому потрібно увійти ще раз.';

  @override
  String get signInSessionNotSaved =>
      'Не вдалося зберегти новий вхід на цьому пристрої. Розблокуйте пристрій або його сховище ключів, перевірте вільне місце, а потім увійдіть знову.';

  @override
  String get signInSessionReused =>
      'Було використано старішу копію цього входу, тому його завершено з міркувань безпеки. Увійдіть знову та перевірте в розділі Сеанси, чи немає незнайомих пристроїв.';

  @override
  String get signInSessionUnknown => 'Ця телефонна система більше не знає цього входу. Увійдіть знову.';

  @override
  String get signInSetupNewPassword => 'Новий пароль';

  @override
  String get signInSetupPasskey => 'Використати ключ доступу на цьому телефоні';

  @override
  String get signInSetupPasswordMismatch => 'Паролі не збігаються.';

  @override
  String get signInSetupRepeatPassword => 'Повторіть пароль';

  @override
  String get signInSetupSavePassword => 'Зберегти пароль';

  @override
  String get signInSetupText => 'Відтепер ви входите саме так. Ніхто інший цього не дізнається, навіть адміністратор.';

  @override
  String get signInSetupTitle => 'Виберіть, як входити';

  @override
  String signInTitle(String name) {
    return 'Увійти в $name';
  }

  @override
  String get signInUseAppCode => 'Використати код із застосунку';

  @override
  String get signInUseRecovery => 'Використати код відновлення';

  @override
  String get signOut => 'Вийти';

  @override
  String get speaker => 'Динамік';

  @override
  String get speechMakeTranscript => 'Транскрибувати';

  @override
  String get speechMakeTranscriptAgain => 'Транскрибувати знову';

  @override
  String get speechSummaryPending => 'Підсумок пишеться.';

  @override
  String get speechSummaryTitle => 'Підсумок';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Немає транскрипції: $reason';
  }

  @override
  String get speechTranscriptPending => 'Транскрипція створюється.';

  @override
  String get speechTranscriptSilent => 'Ніхто нічого не сказав.';

  @override
  String get speechTranscriptTitle => 'Транскрипція';

  @override
  String get statusActive => 'Активний';

  @override
  String get statusAvailable => 'Доступний';

  @override
  String get statusAvailableDetail => 'Дзвінки лунають на всіх твоїх пристроях';

  @override
  String get statusAway => 'Відсутній';

  @override
  String get statusAwayDetail => 'Дзвінки й далі лунають, команда бачить, що тебе немає';

  @override
  String statusChange(String status) {
    return 'Твій статус: $status. Змінити статус';
  }

  @override
  String get statusClear => 'Скинути статус';

  @override
  String get statusCustomTime => 'Вибрати час';

  @override
  String get statusDnd => 'Не турбувати';

  @override
  String get statusDndDetail => 'Дзвінки йдуть на голосову пошту';

  @override
  String get statusDuration1h => '1 година';

  @override
  String get statusDuration2h => '2 години';

  @override
  String get statusDuration30m => '30 хвилин';

  @override
  String get statusDuration4h => '4 години';

  @override
  String get statusDuration8h => '8 годин';

  @override
  String get statusNoRingDetail => 'Дзвінки не лунають на твоїх пристроях';

  @override
  String get statusRevertTo => 'Потім повернутися до';

  @override
  String get statusSave => 'Зберегти';

  @override
  String get statusTitle => 'Твій статус';

  @override
  String statusUntilShort(String time) {
    return 'до $time';
  }

  @override
  String get stayChannel => 'З\'єднання';

  @override
  String get stayConnecting => 'З\'єднання…';

  @override
  String stayMissed(String time) {
    return 'NeoPBX було зупинено. Дзвінки не дзвонили з $time.';
  }

  @override
  String get stayOffline => 'Дзвінки зараз не дзвонять';

  @override
  String get stayOpenAgain => 'Відкрий NeoPBX, щоб під\'єднатися знову.';

  @override
  String get stayReady => 'Готово до дзвінків';

  @override
  String get staySetting => 'Залишатися на зв\'язку для дзвінків';

  @override
  String get staySettingText =>
      'У цього застосунку немає push-служби, тому він залишається на зв\'язку, щоб дзвонити й закритим. Це витрачає батарею.';

  @override
  String staySystemsAway(String names) {
    return 'Немає з\'єднання з $names';
  }

  @override
  String get stepUpCode => 'Код із твого застосунку';

  @override
  String get stepUpCodeHint => 'Або один із твоїх кодів відновлення.';

  @override
  String get stepUpCodeRequired => 'Введи код.';

  @override
  String get stepUpConfirm => 'Підтвердити';

  @override
  String get stepUpFailed => 'Пароль або код неправильний.';

  @override
  String get stepUpMessage => 'Ця зміна знову потребує твого пароля.';

  @override
  String get stepUpPasskey => 'Використати ключ доступу';

  @override
  String get stepUpPasskeyFailed => 'Не вийшло. Ключу безпеки без PIN-коду потрібен і ваш пароль.';

  @override
  String get stepUpPassword => 'Твій пароль';

  @override
  String get stepUpPasswordRequired => 'Введи пароль.';

  @override
  String stepUpProvider(String name) {
    return 'Підтвердьте в $name, що це ви. Це відкриється у браузері, а потім ви повернетеся до застосунку.';
  }

  @override
  String get stepUpProviderContinue => 'Продовжити';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Жоден браузер на цьому пристрої не зміг відкрити $name. Установіть або ввімкніть браузер і спробуйте ще раз.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name підтвердив, що це ви, але не вказав, коли ви увійшли, тому NeoPBX не може це прийняти. Адміністратор має налаштувати, щоб $name надсилав час входу.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name не попросив вас увійти знову, тому не зміг підтвердити, що це ви. Вийдіть із $name, увійдіть там знову і спробуйте ще раз.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Ви увійшли в $name як інша людина. Увійдіть там зі своїм обліковим записом і спробуйте знову.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name не підтвердив, що це ви. Вхід там було скасовано або відхилено.';
  }

  @override
  String get stepUpProviderSignedOut =>
      'Тим часом вас було виведено з облікового запису. Увійдіть знову і внесіть зміну ще раз.';

  @override
  String get stepUpProviderTooLate => 'Підтвердження тривало надто довго. Спробуйте знову.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name зараз недоступний. Спробуйте знову трохи згодом.';
  }

  @override
  String get stepUpTitle => 'Підтверди, що це ти';

  @override
  String get stop => 'Зупинити';

  @override
  String get systemsAdd => 'Додати телефонну систему';

  @override
  String systemsDetail(String name, String number) {
    return '$name, внутрішній номер $number';
  }

  @override
  String get systemsHeading => 'Телефонні системи';

  @override
  String get systemsSignedOut => 'Вийшли';

  @override
  String get systemsTitle => 'Телефонна система';

  @override
  String get tabsChat => 'Чат';

  @override
  String get tabsContacts => 'Контакти';

  @override
  String get tabsFax => 'Факс';

  @override
  String get tabsRecent => 'Останні';

  @override
  String tabsRecentCount(String count) {
    return 'Останні ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Останні, $count пропущених';
  }

  @override
  String get tabsTeam => 'Команда';

  @override
  String get tabsVoicemail => 'Голосова пошта';

  @override
  String get teamAllDepartments => 'Усі відділи';

  @override
  String get teamChatAction => 'Чат';

  @override
  String get teamDepartment => 'Відділ';

  @override
  String get teamEmptyText => 'Тут з’являються твої колеги та їхній статус.';

  @override
  String get teamEmptyTitle => 'Немає колег для показу';

  @override
  String get teamEveryone => 'Усі';

  @override
  String teamExtensionLine(String number) {
    return 'Внутрішній $number';
  }

  @override
  String get teamFavourite => 'Обраний';

  @override
  String get teamFavouriteFailed => 'Не вдалося зберегти обране. Спробуйте ще раз.';

  @override
  String get teamFavourites => 'Обрані';

  @override
  String get teamFavouritesOnly => 'Показувати лише обраних';

  @override
  String get teamLoadFailed => 'Не вдалося завантажити колег.';

  @override
  String get teamNobodyMatches => 'У команді нікого не знайдено.';

  @override
  String get teamNumbers => 'Номери';

  @override
  String get teamPresenceOffline => 'Не в мережі';

  @override
  String get teamPresenceOnCall => 'На дзвінку';

  @override
  String get teamPresenceOnHold => 'На утриманні';

  @override
  String get teamPresenceRinging => 'Дзвонить';

  @override
  String get teamQueueBreak => 'На перерві';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, ніхто не чекає';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count очікує';
  }

  @override
  String get teamSearch => 'Пошук у команді';

  @override
  String get teamStatusCustom1 => 'Обід';

  @override
  String get teamStatusCustom2 => 'Відрядження';

  @override
  String get teamStatusNote => 'Статус';

  @override
  String get themeDark => 'Темна';

  @override
  String get themeLight => 'Світла';

  @override
  String get today => 'Сьогодні';

  @override
  String get undo => 'Скасувати';

  @override
  String get updateAllow => 'Android один раз запитає, чи може NeoPBX встановлювати власні оновлення.';

  @override
  String get updateAllowButton => 'Дозволити';

  @override
  String get updateBlocked => 'Цей телефон не дозволяє оновлення. Запитай адміністратора.';

  @override
  String get updateBusy => 'Не під час дзвінка й не поки надсилається факс. Спробуй ще раз потім.';

  @override
  String get updateByAdmin => 'Цей застосунок оновлює твій адміністратор.';

  @override
  String updateDeveloper(String version) {
    return 'Android не прийняв версію $version: Google ще не знає її розробника. Такі застосунки можна дозволити в параметрах розробника на телефоні.';
  }

  @override
  String get updateInstall => 'Оновити';

  @override
  String get updateInstallText =>
      'NeoPBX закриється на мить. Одразу після цього дзвінки знову дзвонять, ще до того, як ти його відкриєш.';

  @override
  String get updateLook => 'Шукати оновлення';

  @override
  String get updateLooking => 'Пошук оновлень…';

  @override
  String get updateNetwork => 'Android не зміг перевірити оновлення. Під\'єднай телефон до інтернету й спробуй ще раз.';

  @override
  String get updateNoPackage => 'Нова версія не має пакета для цього пристрою.';

  @override
  String get updateNoSpace => 'На телефоні недостатньо місця для оновлення.';

  @override
  String get updateOtherApp => 'Застосунок, який встановив NeoPBX, також його оновлює.';

  @override
  String get updateOwnBuild => 'Цю копію зробив не NeoPBX, тому вона не отримує від нього оновлень.';

  @override
  String updateReady(String version) {
    return 'Версія $version готова.';
  }

  @override
  String get updateTitle => 'Оновлення';

  @override
  String get updateUpToDate => 'NeoPBX має найновішу версію.';

  @override
  String updateWaitsWifi(String version) {
    return 'Вийшла версія $version. Вона завантажиться, щойно телефон буде у Wi-Fi.';
  }

  @override
  String get updateWifiOnly => 'Завантажувати лише через Wi-Fi';

  @override
  String get username => 'Ім\'я користувача';

  @override
  String get voicemailAccessDenied => 'Ти не маєш дозволу переглядати або змінювати цю скриньку.';

  @override
  String get voicemailActionFailed => 'Не вдалося. Спробуй ще раз.';

  @override
  String get voicemailActiveGreeting => 'Активне привітання';

  @override
  String get voicemailAudioFailed => 'Не вдалося відтворити запис. Спробуй ще раз.';

  @override
  String get voicemailAudioOutput => 'Аудіовихід';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Аудіовихід: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Вимкнено: абоненти не можуть залишати повідомлення';

  @override
  String get voicemailBoxPicker => 'Скринька';

  @override
  String get voicemailCallBack => 'Передзвонити';

  @override
  String get voicemailChatUnavailable => 'Не вдалося відкрити чат із цим колегою.';

  @override
  String get voicemailColCaller => 'Абонент';

  @override
  String get voicemailColLength => 'Тривалість';

  @override
  String get voicemailColReceived => 'Отримано';

  @override
  String get voicemailDelete => 'Видалити повідомлення';

  @override
  String get voicemailDeletedDone => 'Повідомлення видалено.';

  @override
  String get voicemailDeliveryAttach => 'Лист із записом';

  @override
  String get voicemailDeliveryAttachDelete => 'Лист із записом, потім видалити його';

  @override
  String get voicemailDeliveryNone => 'Без листа';

  @override
  String get voicemailDeliveryNotify => 'Лист із посиланням';

  @override
  String get voicemailEarpiece => 'Слухавка';

  @override
  String get voicemailEmptyFiltered => 'Жодне повідомлення не відповідає фільтру.';

  @override
  String get voicemailEmptyText => 'Тут з’являються повідомлення для тебе та скриньки, які ти можеш слухати.';

  @override
  String get voicemailEmptyTitle => 'Немає повідомлень';

  @override
  String get voicemailFilterAll => 'Усі';

  @override
  String get voicemailFilterHeard => 'Прослухані';

  @override
  String get voicemailFilterNew => 'Нові';

  @override
  String get voicemailForward => 'Переслати';

  @override
  String get voicemailForwardHint => 'Скринька отримує копію; ця зберігає повідомлення.';

  @override
  String get voicemailForwardPick => 'Вибери скриньку';

  @override
  String get voicemailForwardTitle => 'Переслати повідомлення';

  @override
  String voicemailForwardedDone(String box) {
    return 'Копію надіслано до $box.';
  }

  @override
  String get voicemailGreetingBusy => 'На дзвінку';

  @override
  String get voicemailGreetingBusyHint => 'Звучить, поки ти на іншому дзвінку.';

  @override
  String get voicemailGreetingByPhone => 'Записано телефоном';

  @override
  String get voicemailGreetingDefault => 'Стандартне оголошення';

  @override
  String get voicemailGreetingDelete => 'Видалити привітання';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Видалити привітання $greeting? Знову звучатиме стандартне оголошення.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Видалити це привітання?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'Привітання $greeting видалено.';
  }

  @override
  String get voicemailGreetingName => 'Твоє ім\'я';

  @override
  String get voicemailGreetingNameHint => 'Звучить у стандартному оголошенні замість номера.';

  @override
  String get voicemailGreetingRecordedState => 'Записано';

  @override
  String get voicemailGreetingTemporary => 'Тимчасове';

  @override
  String get voicemailGreetingTemporaryHint => 'Звучить замість інших, поки увімкнене, наприклад у відпустці.';

  @override
  String get voicemailGreetingUnavailable => 'Недоступний';

  @override
  String get voicemailGreetingUnavailableHint => 'Звучить, коли ніхто не відповідає або жоден телефон не в мережі.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'Привітання $greeting збережено.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Завантажено';

  @override
  String get voicemailGreetingsFailed => 'Не вдалося завантажити привітання.';

  @override
  String get voicemailGroupAdmin => 'Скринька';

  @override
  String get voicemailGroupMenu => 'Меню доступу';

  @override
  String get voicemailGroupMenuDesc => 'Набери *97 на телефоні або зателефонуй ззовні і введи скриньку та її PIN.';

  @override
  String get voicemailGroupTemporary => 'Тимчасове привітання';

  @override
  String get voicemailHeadphones => 'Навушники';

  @override
  String get voicemailLanguageDe => 'Німецька';

  @override
  String get voicemailLanguageDefault => 'Як у відділу';

  @override
  String get voicemailLanguageEn => 'Англійська';

  @override
  String get voicemailListFailed => 'Не вдалося завантажити повідомлення.';

  @override
  String get voicemailListen => 'Прослухати';

  @override
  String get voicemailLoadFailed => 'Не вдалося завантажити твої скриньки.';

  @override
  String get voicemailLoadMore => 'Показати ще';

  @override
  String get voicemailLockedUntil => 'Заблоковано після неправильних PIN до';

  @override
  String get voicemailMailAddressInvalid => 'Введи дійсну адресу електронної пошти або залиш поле порожнім.';

  @override
  String get voicemailMarkHeard => 'Позначити як прослухане';

  @override
  String get voicemailMarkNew => 'Позначити як нове';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX потрібен мікрофон для запису привітання. Увімкни мікрофон для NeoPBX у налаштуваннях телефону й спробуй ще раз.';

  @override
  String voicemailNewCount(String count) {
    return '$count нових';
  }

  @override
  String get voicemailNoBox => 'Твій обліковий запис не має внутрішньої лінії, тому не має скриньки.';

  @override
  String get voicemailNoForwardTargets => 'Немає іншої скриньки, доступної для пересилання.';

  @override
  String get voicemailPause => 'Пауза';

  @override
  String get voicemailPinAgain => 'Той самий PIN ще раз';

  @override
  String get voicemailPinChange => 'Змінити PIN…';

  @override
  String get voicemailPinChoose => 'Вибрати PIN…';

  @override
  String get voicemailPinInvalid => 'Введи від 4 до 12 цифр.';

  @override
  String get voicemailPinMismatch => 'Два PIN не збігаються.';

  @override
  String get voicemailPinNew => 'Новий PIN';

  @override
  String get voicemailPinRules =>
      'Лише цифри, щонайменше чотири. Повторювані цифри, послідовності на зразок 1234 і номер внутрішньої лінії відхиляються.';

  @override
  String get voicemailPinSave => 'Зберегти PIN';

  @override
  String get voicemailPinSaved => 'PIN збережено.';

  @override
  String get voicemailPinSetHelp => 'Скринька має PIN.';

  @override
  String get voicemailPinUnsetHelp => 'Без PIN скринька відкривається лише з її власних телефонів.';

  @override
  String get voicemailPlay => 'Відтворити';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Швидкість відтворення: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Записати ще раз';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'Записати $greeting';
  }

  @override
  String get voicemailRecording => 'Запис';

  @override
  String get voicemailScrubPosition => 'Позиція в повідомленні';

  @override
  String get voicemailSelectMessage => 'Вибери повідомлення, щоб прослухати його й прочитати розшифрування.';

  @override
  String get voicemailSetDelivery => 'Лист про нові повідомлення';

  @override
  String get voicemailSetDeliveryHelp => 'Надходить на адресу нижче, інакше на адресу облікового запису.';

  @override
  String get voicemailSetEnabled => 'Абоненти можуть залишати повідомлення';

  @override
  String get voicemailSetEnabledHelp =>
      'Вимкнено: ніхто не потрапляє до скриньки, а індикатор повідомлень не світиться.';

  @override
  String get voicemailSetLanguage => 'Мова оголошень';

  @override
  String get voicemailSetLanguageHelp => 'Що чують абоненти і меню доступу.';

  @override
  String get voicemailSetLocked => 'Блокування';

  @override
  String get voicemailSetMailAddress => 'Адреса пошти';

  @override
  String get voicemailSetMailAddressHelp => 'Порожньо: адреса твого облікового запису.';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => 'Казати перед повідомленням, хто дзвонив';

  @override
  String get voicemailSetPlayReceivedAt => 'Казати, коли надійшло повідомлення';

  @override
  String get voicemailSetSkipPin => 'Без PIN з моїх телефонів';

  @override
  String get voicemailSetSkipPinHelp => '*97 на одному з твоїх пристроїв одразу відкриває скриньку.';

  @override
  String get voicemailSetTakeUnanswered => 'Приймати дзвінки без відповіді';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Коли жодне правило переадресації не бере дзвінок без відповіді, зайнятий або без телефону, він потрапляє сюди.';

  @override
  String get voicemailSetTemporary => 'Відтворювати тимчасове привітання';

  @override
  String get voicemailSetTemporaryHelp => 'Абоненти чують його замість інших привітань.';

  @override
  String get voicemailSetTemporaryMissing => 'Спершу запиши або завантаж тимчасове привітання.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'Налаштування скриньки тим часом змінено. Тепер показано поточний стан; зроби свою зміну ще раз.';

  @override
  String get voicemailSettingsSaved => 'Налаштування скриньки збережено.';

  @override
  String get voicemailStateHeard => 'Прослухане';

  @override
  String get voicemailStateNew => 'Нове';

  @override
  String get voicemailTabGreetings => 'Привітання';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Голосова пошта, $count нових';
  }

  @override
  String get voicemailTabSettings => 'Налаштування';

  @override
  String get voicemailUnknownCaller => 'Невідомий абонент';

  @override
  String get voicemailUnlock => 'Зняти блокування';

  @override
  String get voicemailUnlocked => 'Блокування знято.';

  @override
  String get yesterday => 'Учора';
}
