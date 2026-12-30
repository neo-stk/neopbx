// ignore: unused_import
import 'package:intl/intl.dart' as intl;

import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Indonesian (`id`).
class AppLocalizationsId extends AppLocalizations {
  AppLocalizationsId([String locale = 'id']) : super(locale);

  @override
  String get addAddress => 'Alamat';

  @override
  String get addChecking => 'Memeriksa alamat';

  @override
  String get addErrorAppTooOld => 'Aplikasi ini terlalu lama untuk sistem telepon. Perbarui aplikasi lalu coba lagi.';

  @override
  String get addErrorCertificate => 'Sertifikat alamat ini tidak valid, jadi aplikasi tidak terhubung.';

  @override
  String get addErrorEmpty => 'Ketik alamatnya dulu.';

  @override
  String get addErrorHttp => 'Aplikasi hanya terhubung melalui https.';

  @override
  String get addErrorInvalid => 'Ini bukan alamat. Ketik seperti pbx.example.com.';

  @override
  String get addErrorNetwork => 'Alamat tidak dapat dijangkau. Periksa alamat dan koneksinya.';

  @override
  String get addErrorNotNeopbx => 'Tidak ada NeoPBX yang menjawab di alamat ini.';

  @override
  String get addErrorServerTooOld =>
      'Sistem telepon ini terlalu lama untuk aplikasi. Minta administrator Anda untuk memperbaruinya.';

  @override
  String get addText => 'Ketik alamat sistem telepon Anda. Administrator Anda dapat memberitahukannya.';

  @override
  String get answer => 'Jawab';

  @override
  String get askFirst => 'Tanya dulu';

  @override
  String get audio => 'Audio';

  @override
  String get backToCall => 'Kembali ke panggilan';

  @override
  String get barSettings => 'Pengaturan';

  @override
  String barSystem(String name) {
    return 'Sistem telepon: $name. Ganti';
  }

  @override
  String get call => 'Panggil';

  @override
  String get callActionNotSent => 'Tidak berhasil. Server tidak dapat dihubungi.';

  @override
  String callAddBusy(String name) {
    return '$name sedang sibuk';
  }

  @override
  String callAddDeclined(String name) {
    return '$name menolak';
  }

  @override
  String callAddNoAnswer(String name) {
    return '$name tidak menjawab';
  }

  @override
  String get callAddNow => 'Tambahkan ke panggilan';

  @override
  String get callAddPerson => 'Tambah orang';

  @override
  String callAddRinging(String name) {
    return 'Berdering di $name…';
  }

  @override
  String get callAddTitle => 'Tambahkan orang ke panggilan';

  @override
  String callAddUnavailable(String name) {
    return '$name tidak bisa dihubungi';
  }

  @override
  String callAnd(String first, String second) {
    return '$first dan $second';
  }

  @override
  String get callControls => 'Kontrol panggilan';

  @override
  String callDoorCamera(String name) {
    return 'Kamera $name';
  }

  @override
  String get callDoorNotOpened => 'Pintu tidak dapat dibuka. Coba lagi.';

  @override
  String get callDoorOpen => 'Buka pintu';

  @override
  String get callDoorOpened => 'Pintu dibuka';

  @override
  String callElsewhereOnDevice(String device) {
    return 'Dalam panggilan di $device Anda';
  }

  @override
  String callElsewhereTakeFailed(String device) {
    return 'Panggilan tidak dapat diambil. Panggilan tetap di $device.';
  }

  @override
  String get callElsewhereTakeHere => 'Ambil di sini';

  @override
  String get callElsewhereTaking => 'Mengambil panggilan…';

  @override
  String get callEmergencyMayNotBeOut =>
      'Panggilan darurat mungkin belum keluar. Gunakan telepon lain jika bisa. Masih dicoba.';

  @override
  String get callEmergencyNotPlaced => 'Panggilan darurat tidak terkirim. Gunakan telepon lain.';

  @override
  String get callEmergencyOpen => 'Buka aplikasi telepon';

  @override
  String get callEmergencyText =>
      'Nomor darurat selalu dihubungi melalui aplikasi telepon perangkat, tidak pernah melalui NeoPBX.';

  @override
  String get callEmergencyThroughPbx =>
      'Perangkat ini tidak memiliki aplikasi telepon, jadi panggilan darurat melalui NeoPBX.';

  @override
  String get callEmergencyTitle => 'Panggilan darurat';

  @override
  String get callEmergencyUsePhone => 'Panggilan darurat belum keluar. Gunakan telepon lain jika bisa.';

  @override
  String callEmergencyWaiting(String seconds) {
    return 'Menunggu koneksi, sisa $seconds dtk';
  }

  @override
  String get callEndAnsweredElsewhere => 'Dijawab di perangkat lain.';

  @override
  String get callEndBusy => 'Saluran sedang sibuk.';

  @override
  String get callEndDeclined => 'Panggilan ditolak.';

  @override
  String get callEndFailed => 'Panggilan gagal.';

  @override
  String get callEndLocal => 'Anda mengakhiri panggilan.';

  @override
  String get callEndMicrophone => 'Panggilan memerlukan mikrofon.';

  @override
  String get callEndMoved => 'Dipindahkan ke perangkat lain';

  @override
  String get callEndNetwork => 'Koneksi terputus.';

  @override
  String get callEndNoAnswer => 'Tidak ada yang menjawab.';

  @override
  String get callEndNotFound => 'Nomor ini tidak ada.';

  @override
  String get callEndRemote => 'Pihak lain menutup telepon.';

  @override
  String get callEndTransferred => 'Panggilan dialihkan.';

  @override
  String get callEndUnavailable => 'Tidak ada yang bisa dihubungi.';

  @override
  String get callErrorDeviceLimit =>
      'Anda sudah memakai perangkat sebanyak yang diizinkan. Hapus satu di Perangkat Anda pada pengaturan.';

  @override
  String get callErrorNetwork => 'Server tidak dapat dihubungi.';

  @override
  String get callErrorNoExtension => 'Akun Anda belum memiliki ekstensi. Minta satu kepada administrator.';

  @override
  String get callErrorRegistrationRefused => 'Sistem telepon menolak proses masuk.';

  @override
  String get callErrorSignedOut => 'Anda telah keluar. Masuk lagi untuk menerima panggilan.';

  @override
  String callFaxIn(String box) {
    return 'Faks masuk, $box';
  }

  @override
  String callFaxOut(String box) {
    return 'Faks keluar, $box';
  }

  @override
  String callFaxPage(String page) {
    return 'Halaman $page';
  }

  @override
  String get callFaxTaken => 'Faks masuk ke kotak faksmu.';

  @override
  String get callFindColleague => 'Cari rekan';

  @override
  String get callHandOver => 'Serahkan';

  @override
  String callHandOverTo(String name, String target) {
    return 'Serahkan $name ke $target';
  }

  @override
  String get callHangUp => 'Tutup telepon';

  @override
  String get callHangupDropped =>
      'Panggilan ditutup di sini, tetapi penutupan tidak sampai ke server: pihak lain mungkin masih tersambung.';

  @override
  String get callHangupNotSent =>
      'Panggilan ditutup di sini, tetapi pihak lain mungkin masih tersambung. Penutupan dikirim begitu server kembali.';

  @override
  String get callHangupSent => 'Penutupan panggilan sudah sampai ke server.';

  @override
  String get callHereNow => 'Panggilan ini sekarang di sini';

  @override
  String get callHoldAnswer => 'Tahan dan jawab';

  @override
  String callIncomingFrom(String name) {
    return 'Panggilan masuk dari $name';
  }

  @override
  String callIncomingOn(String line) {
    return 'Masuk di $line';
  }

  @override
  String get callJoin => 'Gabungkan';

  @override
  String get callKeyOffOnHold => 'Berfungsi setelah Anda melanjutkan panggilan';

  @override
  String get callKeyOffReconnecting => 'Berfungsi lagi setelah panggilan tersambung kembali';

  @override
  String get callKeyOffTwoCalls => 'Berfungsi dengan satu panggilan: gabungkan atau akhiri yang lain dulu';

  @override
  String get callKeyOffUntilAnswered => 'Berfungsi setelah panggilan dijawab';

  @override
  String get callKeyUnconfirmed => 'Tombol yang Anda tekan mungkin tidak diterima oleh pihak lain.';

  @override
  String callMicChanged(String name) {
    return 'Mikrofon diganti ke $name';
  }

  @override
  String get callMicChangedUnnamed => 'Mikrofon diganti ke bawaan komputer';

  @override
  String get callMicMissing => 'Mikrofon Anda mati: pihak lain tidak dapat mendengar Anda.';

  @override
  String get callMicOpen => 'Buka pengaturan telepon';

  @override
  String get callMicText =>
      'NeoPBX memerlukan mikrofon untuk melakukan dan menerima panggilan. Aktifkan Mikrofon untuk NeoPBX di pengaturan telepon, lalu kembali.';

  @override
  String get callMicTitle => 'Izinkan mikrofon';

  @override
  String get callMicTurnOn => 'Nyalakan mikrofon';

  @override
  String get callMove => 'Pindahkan panggilan ini';

  @override
  String get callMoveBack => 'Pindahkan kembali ke telepon ini';

  @override
  String get callMoveCall => 'Pindahkan panggilan';

  @override
  String callMoveDone(String device) {
    return 'Panggilan pindah ke $device.';
  }

  @override
  String get callMoveFailed => 'Panggilan tidak dapat dipindahkan. Panggilan tetap di sini.';

  @override
  String callMoveFailedBusy(String device) {
    return '$device sibuk. Panggilan tetap di sini.';
  }

  @override
  String callMoveFailedDeclined(String device) {
    return '$device menolak. Panggilan tetap di sini.';
  }

  @override
  String callMoveFailedNoAnswer(String device) {
    return '$device tidak menjawab. Panggilan tetap di sini.';
  }

  @override
  String callMoveFailedNotConfirmed(String device) {
    return 'Tidak ada yang menekan 1 di $device. Panggilan tetap di sini.';
  }

  @override
  String callMoveFailedUnavailable(String device) {
    return '$device tidak dapat dihubungi. Panggilan tetap di sini.';
  }

  @override
  String get callMoveMobile => 'Ponsel saya';

  @override
  String get callMoveNone => 'Tidak ada perangkat Anda yang lain yang terhubung.';

  @override
  String callMoveRinging(String device) {
    return 'Berdering di $device…';
  }

  @override
  String get callNoise => 'Peredam bising';

  @override
  String callNowOn(String device) {
    return 'Sekarang di $device';
  }

  @override
  String callOnHold(String time) {
    return 'Ditahan $time';
  }

  @override
  String get callPermAllow => 'Izinkan';

  @override
  String get callPermBluetoothReason =>
      'NeoPBX memerlukan akses Bluetooth untuk mengarahkan panggilan ke headset Anda.';

  @override
  String get callPermMicReason => 'NeoPBX memerlukan mikrofon agar lawan bicara dapat mendengar Anda.';

  @override
  String get callPermNotificationsReason =>
      'NeoPBX memerlukan notifikasi untuk menampilkan panggilan masuk saat layar terkunci.';

  @override
  String get callQualityFair => 'Koneksi cukup';

  @override
  String callQualityLine(String level, String reason) {
    return '$level: $reason';
  }

  @override
  String get callQualityPoor => 'Koneksi buruk';

  @override
  String get callQualityReasonJitter => 'jeda tidak stabil (jitter)';

  @override
  String get callQualityReasonLatency => 'jeda panjang';

  @override
  String get callQualityReasonNoAudio => 'tidak ada audio yang masuk';

  @override
  String get callQualityReasonPacketLoss => 'banyak paket hilang';

  @override
  String callReconnecting(String seconds) {
    return 'Menyambung ulang, $seconds dtk';
  }

  @override
  String get callReply => 'Balas dengan pesan';

  @override
  String get callReplyBusy => 'Saya sedang dalam panggilan lain. Silakan tinggalkan pesan.';

  @override
  String get callReplyChat => 'Bisakah Anda mengirim pesan obrolan?';

  @override
  String get callReplyLater => 'Saya akan menelepon balik dalam beberapa menit.';

  @override
  String get callReplyOwn => 'Atau tulis sendiri';

  @override
  String get callReplySend => 'Kirim dan tolak';

  @override
  String callReplyTitle(String name) {
    return 'Balas $name';
  }

  @override
  String get callResume => 'Lanjutkan';

  @override
  String get callRouteCar => 'Audio mobil';

  @override
  String get callRouteWired => 'Headset kabel';

  @override
  String get callSecondCall => 'Panggilan kedua';

  @override
  String get callSendNow => 'Alihkan sekarang';

  @override
  String get callSendVoicemail => 'Kirim ke pesan suara';

  @override
  String get callStateConnecting => 'Menghubungkan';

  @override
  String get callStateDialing => 'Memanggil';

  @override
  String get callStateRemoteHeld => 'Ditahan oleh pihak lain';

  @override
  String get callStateRingingOut => 'Berdering';

  @override
  String get callSwap => 'Tukar';

  @override
  String get callSystemInCall => 'Dalam panggilan';

  @override
  String get callSystemIncoming => 'Panggilan masuk';

  @override
  String get callSystemIncomingVideo => 'Panggilan video masuk';

  @override
  String get callSystemMuted => 'Dibisukan';

  @override
  String get callSystemOnHold => 'Ditahan';

  @override
  String get callSystemOnHoldMuted => 'Ditahan, dibisukan';

  @override
  String get callTakeFax => 'Terima sebagai faks';

  @override
  String get callTonesSent => 'Nada terkirim';

  @override
  String get callTransfer => 'Alihkan';

  @override
  String callTransferDone(String name, String target) {
    return '$name sekarang bersama $target';
  }

  @override
  String callTransferSent(String name, String target) {
    return 'Mengalihkan $name ke $target';
  }

  @override
  String callTransferTitle(String name) {
    return 'Alihkan $name';
  }

  @override
  String get callVideo => 'Video';

  @override
  String get callWeak => 'Koneksi lemah';

  @override
  String get callWeakDelay => 'Koneksi lemah: suara Anda tiba terlambat';

  @override
  String get callWeakNote => 'Koneksi lemah: jaringan Anda kehilangan suara';

  @override
  String callWith(String name) {
    return 'Panggilan dengan $name';
  }

  @override
  String get cancel => 'Batalkan';

  @override
  String get carAddPerson => 'Tambahkan seseorang';

  @override
  String get carAddTo => 'Tambahkan ke panggilan';

  @override
  String get carAnswer => 'Jawab';

  @override
  String get carAppName => 'NeoPBX';

  @override
  String get carAvailable => 'Tersedia';

  @override
  String get carAway => 'Pergi';

  @override
  String get carCall => 'Telepon';

  @override
  String get carCallBack => 'Telepon balik';

  @override
  String carCalledLine(String line) {
    return 'Menelepon $line';
  }

  @override
  String get carCalling => 'Memanggil';

  @override
  String get carContacts => 'Kontak';

  @override
  String get carDecline => 'Tolak';

  @override
  String get carDelete => 'Hapus';

  @override
  String get carDiscordChannels => 'Saluran Discord';

  @override
  String get carDoNotDisturb => 'Jangan ganggu';

  @override
  String get carEmptyRoom => 'Tidak ada orang di ruang';

  @override
  String get carFavourites => 'Favorit';

  @override
  String get carHangUp => 'Tutup telepon';

  @override
  String carHeldCall(String name) {
    return '$name, ditahan';
  }

  @override
  String get carHold => 'Tahan';

  @override
  String get carInUse => 'Digunakan';

  @override
  String get carIncoming => 'Masuk';

  @override
  String get carIncomingCall => 'Panggilan masuk';

  @override
  String get carLockedText => 'Buka kunci NeoPBX saat Anda parkir.';

  @override
  String get carLockedTitle => 'NeoPBX terkunci';

  @override
  String get carLoggedIn => 'Masuk';

  @override
  String get carLoggedOut => 'Keluar';

  @override
  String get carMarkHeard => 'Tandai sudah didengar';

  @override
  String get carMarkNew => 'Tandai sebagai baru';

  @override
  String get carMeetingLocked => 'Terkunci';

  @override
  String get carMeetings => 'Rapat dan ruang';

  @override
  String get carMicrophoneText => 'NeoPBX tidak boleh memakai mikrofon. Izinkan di pengaturan saat Anda parkir.';

  @override
  String get carMissed => 'Tak terjawab';

  @override
  String get carMore => 'Lainnya';

  @override
  String get carMute => 'Bisukan';

  @override
  String get carMuted => 'Dibisukan';

  @override
  String get carNeedsPin => 'Perlu PIN';

  @override
  String get carNewMessage => 'Baru';

  @override
  String get carNoCalls => 'Belum ada panggilan';

  @override
  String get carNoColleagues => 'Tidak ada rekan';

  @override
  String get carNoContacts => 'Tidak ada kontak';

  @override
  String get carNoFavourites => 'Belum ada favorit';

  @override
  String get carNoMeetings => 'Tidak ada rapat hari ini';

  @override
  String get carNoNumber => 'Tidak ada nomor';

  @override
  String get carNoPhoneOnline => 'Tidak ada telepon online';

  @override
  String get carNoQueues => 'Anda tidak ada di antrean mana pun';

  @override
  String get carNoVoicemail => 'Tidak ada pesan suara';

  @override
  String get carNotByPhone => 'Tidak lewat telepon';

  @override
  String get carOffline => 'Offline';

  @override
  String get carOfflineText => 'Tidak ada jaringan. NeoPBX tersambung lagi dengan sendirinya.';

  @override
  String get carOnCall => 'Sedang menelepon';

  @override
  String get carOnHold => 'Ditahan';

  @override
  String get carOtherCalls => 'Panggilan lain';

  @override
  String get carOutgoing => 'Keluar';

  @override
  String carPeopleInRoom(String count) {
    return '$count di ruang';
  }

  @override
  String get carPhoneSystem => 'Sistem telepon';

  @override
  String get carPlay => 'Putar';

  @override
  String get carQueues => 'Antrean';

  @override
  String get carRecent => 'Terbaru';

  @override
  String get carReconnecting => 'Menyambung ulang';

  @override
  String get carResume => 'Lanjutkan';

  @override
  String get carRinging => 'Berdering';

  @override
  String get carRooms => 'Ruang konferensi';

  @override
  String get carRunningNow => 'Sedang berlangsung';

  @override
  String get carSignedOutText => 'Masuk ke NeoPBX saat Anda parkir.';

  @override
  String get carSignedOutTitle => 'Belum masuk';

  @override
  String carStartsAt(String time) {
    return 'Mulai pukul $time';
  }

  @override
  String get carStatus => 'Status';

  @override
  String get carStop => 'Hentikan';

  @override
  String get carSwap => 'Tukar';

  @override
  String get carTalking => 'Dalam panggilan';

  @override
  String get carTeam => 'Tim';

  @override
  String get carToday => 'Hari ini';

  @override
  String get carTransfer => 'Alihkan';

  @override
  String get carTransferTo => 'Alihkan ke';

  @override
  String get carUnmute => 'Bunyikan';

  @override
  String get carUnreachableText => 'Sistem telepon tidak menjawab. NeoPBX mencoba lagi dengan sendirinya.';

  @override
  String get carVoicemail => 'Pesan suara';

  @override
  String carWaiting(String count) {
    return '$count menunggu';
  }

  @override
  String get carYourRoom => 'Ruang Anda';

  @override
  String get chatActionFailed => 'Gagal dilakukan. Coba lagi.';

  @override
  String get chatAddMember => 'Tambah';

  @override
  String get chatAddPeople => 'Tambah orang';

  @override
  String get chatAttach => 'Lampirkan file';

  @override
  String get chatAttachedFiles => 'File terlampir';

  @override
  String get chatBackToList => 'Kembali ke daftar percakapan';

  @override
  String get chatCameraOff =>
      'Kamera dimatikan untuk NeoPBX. Aktifkan Kamera untuk NeoPBX di setelan ponsel, lalu coba lagi.';

  @override
  String get chatCameraUnavailable => 'Kamera tidak tersedia di perangkat ini.';

  @override
  String get chatCancelEdit => 'Batal ubah';

  @override
  String get chatCancelReply => 'Batal balas';

  @override
  String get chatChooseFile => 'Pilih file';

  @override
  String get chatChooseMembers => 'Pilih anggota';

  @override
  String get chatChoosePerson => 'Pilih seseorang';

  @override
  String get chatChoosePhoto => 'Pilih foto';

  @override
  String get chatClose => 'Tandai selesai';

  @override
  String get chatCloseText =>
      'Percakapan keluar dari daftar terbuka. Pesan baru dari orang ini akan memulai percakapan baru.';

  @override
  String chatCloseTitle(String title) {
    return 'Tandai $title selesai?';
  }

  @override
  String get chatClosedDone => 'Percakapan ditandai selesai.';

  @override
  String get chatClosedNotice => 'Percakapan ini sudah ditandai selesai. Buka lagi untuk membalas.';

  @override
  String get chatContactOptedOut => 'Tidak ingin menerima pesan (STOP)';

  @override
  String get chatConversationActions => 'Tindakan percakapan';

  @override
  String get chatConversations => 'Percakapan';

  @override
  String get chatCopied => 'Disalin ke papan klip';

  @override
  String get chatCopy => 'Salin';

  @override
  String get chatDayToday => 'Hari ini';

  @override
  String get chatDayYesterday => 'Kemarin';

  @override
  String get chatDecline => 'Tolak';

  @override
  String get chatDelete => 'Hapus';

  @override
  String get chatDeleteMessage => 'Hapus pesan';

  @override
  String get chatDeleteMessageText => 'Semua peserta melihat bahwa pesan telah dihapus. Teks dan filenya hilang.';

  @override
  String get chatDeleteMessageTitle => 'Hapus pesan ini?';

  @override
  String get chatDeleteText => 'Semua pesan dan file dalam percakapan ini dihapus untuk semua orang.';

  @override
  String chatDeleteTitle(String title) {
    return 'Hapus $title?';
  }

  @override
  String get chatDeliveryDelivered => 'Diterima';

  @override
  String get chatDeliveryFailed => 'Tidak diterima';

  @override
  String get chatDeliveryQueued => 'Menunggu dikirim';

  @override
  String get chatDeliverySent => 'Terkirim';

  @override
  String get chatDepartment => 'Departemen';

  @override
  String get chatDepartmentConversation => 'Semua orang di departemen';

  @override
  String chatDraftPrefix(String text) {
    return 'Draf: $text';
  }

  @override
  String get chatEdit => 'Ubah';

  @override
  String get chatEdited => 'diubah';

  @override
  String get chatEditing => 'Mengubah pesan Anda';

  @override
  String get chatEmptyText => 'Obrolan dengan rekan dan pesan dari luar muncul di sini.';

  @override
  String get chatEmptyTitle => 'Belum ada percakapan';

  @override
  String get chatExtension => 'Ekstensi';

  @override
  String get chatFileOpenFailed => 'File tidak dapat dibuka.';

  @override
  String chatFileTooLarge(String max) {
    return 'Ukuran file lebih besar dari $max.';
  }

  @override
  String get chatFileTypeNotAllowed => 'Jenis file ini tidak diizinkan.';

  @override
  String chatFilesCount(String count) {
    return 'File: $count';
  }

  @override
  String chatFilesLimit(String max) {
    return 'Maksimal $max file per pesan.';
  }

  @override
  String get chatForbidden => 'Anda tidak memiliki izin untuk ini.';

  @override
  String get chatGroupTitle => 'Nama grup';

  @override
  String get chatLeave => 'Keluar';

  @override
  String get chatLeaveText => 'Anda tidak lagi melihat grup ini beserta pesannya.';

  @override
  String chatLeaveTitle(String title) {
    return 'Keluar dari $title?';
  }

  @override
  String get chatLinkOpenFailed => 'Tautan tidak dapat dibuka.';

  @override
  String get chatLoadFailed => 'Obrolan tidak dapat dimuat.';

  @override
  String get chatLoadOlder => 'Muat pesan lama';

  @override
  String get chatLoadingConversations => 'Memuat percakapan.';

  @override
  String get chatLoadingMembers => 'Memuat anggota.';

  @override
  String get chatLoadingMessages => 'Memuat pesan.';

  @override
  String get chatLoadingPeople => 'Memuat daftar orang.';

  @override
  String chatLost(String title) {
    return 'Anda tidak lagi melihat percakapan $title.';
  }

  @override
  String get chatMakeAdmin => 'Jadikan admin';

  @override
  String get chatMakeMember => 'Jadikan anggota';

  @override
  String get chatMakeOwner => 'Serahkan grup';

  @override
  String chatMemberActions(String name) {
    return 'Tindakan untuk $name';
  }

  @override
  String get chatMembers => 'Anggota';

  @override
  String chatMembersCount(String count) {
    return 'Anggota: $count';
  }

  @override
  String get chatMembersFailed => 'Anggota tidak dapat dimuat.';

  @override
  String chatMembersTitle(String title) {
    return 'Anggota $title';
  }

  @override
  String get chatMessageActions => 'Tindakan pesan';

  @override
  String get chatMessageDeleted => 'Pesan ini telah dihapus.';

  @override
  String chatMessageTo(String title) {
    return 'Pesan ke $title';
  }

  @override
  String chatMessagesLabel(String title) {
    return 'Pesan dengan $title';
  }

  @override
  String get chatMessagesMatching => 'Pesan';

  @override
  String get chatMute => 'Bisukan';

  @override
  String get chatMuted => 'Dibisukan. Anda hanya mendapat notifikasi jika pesan menyebut Anda.';

  @override
  String get chatNew => 'Percakapan baru';

  @override
  String get chatNewDirect => 'Satu orang';

  @override
  String get chatNewGroup => 'Grup';

  @override
  String get chatNewKind => 'Percakapan dengan';

  @override
  String get chatNewMessage => 'Pesan baru';

  @override
  String chatNewMessageFrom(String name) {
    return 'Pesan baru dari $name';
  }

  @override
  String get chatNewSms => 'SMS';

  @override
  String get chatNewTitle => 'Percakapan baru';

  @override
  String get chatNoConversation => 'Tidak ada percakapan terbuka';

  @override
  String get chatNoConversationsFiltered => 'Tidak ada percakapan yang cocok.';

  @override
  String get chatNoMembers => 'Belum ada anggota.';

  @override
  String get chatNoMessages => 'Belum ada pesan. Tulis pesan pertama.';

  @override
  String get chatNoPeople => 'Belum ada orang yang dapat diajak mengobrol.';

  @override
  String get chatNoPeopleFound => 'Tidak ada yang cocok.';

  @override
  String get chatNoPermission => 'Anda tidak punya izin untuk melakukan ini. Minta bantuan administrator.';

  @override
  String get chatNoSmsNumbers => 'Belum ada nomor Anda yang menerima SMS.';

  @override
  String get chatNotificationChannel => 'Pesan obrolan';

  @override
  String get chatNotificationMarkRead => 'Tandai sudah dibaca';

  @override
  String get chatNotificationReply => 'Balas';

  @override
  String get chatNotificationReplyHint => 'Tulis balasan';

  @override
  String get chatNumbersFailed => 'Nomor SMS tidak dapat dimuat.';

  @override
  String chatOfferedTo(String name) {
    return 'ditawarkan ke $name';
  }

  @override
  String get chatOfferedToYou => 'ditawarkan kepada Anda';

  @override
  String get chatOffline => 'Luring';

  @override
  String get chatOfflineQueued => 'Menunggu koneksi';

  @override
  String get chatOnline => 'Daring';

  @override
  String get chatOpen => 'Buka';

  @override
  String get chatOpenFile => 'Buka file';

  @override
  String get chatPeopleFailed => 'Daftar orang tidak dapat dimuat.';

  @override
  String chatPersonInfo(String name) {
    return 'Detail untuk $name';
  }

  @override
  String chatPhotoUnsupported(String chooseFile) {
    return 'Data lokasi tidak dapat dihapus dari foto ini. Simpan sebagai JPEG atau PNG, atau gunakan $chooseFile.';
  }

  @override
  String get chatPick => 'Pilih percakapan dari daftar.';

  @override
  String chatPreviewBy(String name, String text) {
    return '$name: $text';
  }

  @override
  String get chatQuickReplies => 'Balasan cepat';

  @override
  String get chatReadOnlyNotice => 'Ambil percakapan ini untuk membalas.';

  @override
  String chatRemoveFile(String name) {
    return 'Hapus $name';
  }

  @override
  String get chatRemoveMember => 'Keluarkan';

  @override
  String get chatRemoveMemberText => 'Mereka tidak lagi melihat grup ini beserta pesannya.';

  @override
  String chatRemoveMemberTitle(String name) {
    return 'Keluarkan $name?';
  }

  @override
  String get chatRename => 'Ganti nama';

  @override
  String get chatRenameTitle => 'Ganti nama grup';

  @override
  String get chatReopen => 'Buka lagi';

  @override
  String get chatReply => 'Balas';

  @override
  String chatReplyingTo(String name) {
    return 'Membalas $name';
  }

  @override
  String get chatRetry => 'Coba lagi';

  @override
  String get chatRoleAdmin => 'Admin';

  @override
  String get chatRoleMember => 'Anggota';

  @override
  String get chatRoleOwner => 'Pemilik';

  @override
  String get chatSaveEdit => 'Simpan';

  @override
  String get chatSaveFile => 'Simpan file';

  @override
  String get chatSearchConversations => 'Cari percakapan';

  @override
  String get chatSearchPeople => 'Cari orang';

  @override
  String get chatSeen => 'Dilihat';

  @override
  String get chatSend => 'Kirim';

  @override
  String get chatSendFailed => 'Pesan tidak dapat dikirim.';

  @override
  String get chatSending => 'Mengirim';

  @override
  String get chatShowAll => 'Semua';

  @override
  String get chatShowClosed => 'Selesai';

  @override
  String get chatShowExternal => 'Pelanggan';

  @override
  String get chatShowLabel => 'Tampilkan';

  @override
  String get chatShowMine => 'Milik saya';

  @override
  String get chatShowTeam => 'Tim';

  @override
  String get chatShowWaiting => 'Menunggu';

  @override
  String get chatSignedOut => 'Masuk lagi untuk membaca dan mengirim pesan.';

  @override
  String get chatSmsFirstMessage => 'Pesan pertama';

  @override
  String get chatSmsFrom => 'Kirim dari';

  @override
  String get chatSmsTo => 'Ke nomor';

  @override
  String get chatSmsToHint => 'Seperti saat Anda memanggilnya, misalnya 030 23125821.';

  @override
  String chatSmsVia(String number) {
    return 'SMS ke $number';
  }

  @override
  String get chatSomeone => 'Seseorang';

  @override
  String get chatStart => 'Mulai';

  @override
  String get chatStartFailed => 'Percakapan tidak dapat dimulai.';

  @override
  String get chatStateActive => 'Diambil';

  @override
  String get chatStateClosed => 'Selesai';

  @override
  String get chatStateWaiting => 'Menunggu';

  @override
  String chatSystemClosed(String name) {
    return '$name menandai percakapan selesai.';
  }

  @override
  String chatSystemClosedIdle(String days) {
    return 'Ditutup setelah $days hari tanpa pesan.';
  }

  @override
  String chatSystemContactOptedIn(String name) {
    return '$name ingin menerima pesan lagi.';
  }

  @override
  String chatSystemContactOptedOut(String name) {
    return '$name meminta tidak dikirimi pesan lagi.';
  }

  @override
  String chatSystemGroupCreated(String name, String title) {
    return '$name memulai grup $title.';
  }

  @override
  String chatSystemGroupRenamed(String name, String title) {
    return '$name mengganti nama grup menjadi $title.';
  }

  @override
  String chatSystemMemberAdded(String member, String name) {
    return '$name menambahkan $member.';
  }

  @override
  String chatSystemMemberLeft(String name) {
    return '$name keluar dari grup.';
  }

  @override
  String chatSystemMemberRemoved(String member, String name) {
    return '$name mengeluarkan $member.';
  }

  @override
  String chatSystemMemberRoleAdmin(String member, String name) {
    return '$name menjadikan $member admin.';
  }

  @override
  String chatSystemMemberRoleMember(String member, String name) {
    return '$name menjadikan $member anggota.';
  }

  @override
  String chatSystemMemberRoleOwner(String member, String name) {
    return '$name menyerahkan grup kepada $member.';
  }

  @override
  String chatSystemReopened(String name) {
    return '$name membuka percakapan kembali.';
  }

  @override
  String chatSystemTaken(String name) {
    return '$name mengambil percakapan.';
  }

  @override
  String chatSystemTransferredToDestination(String name, String to) {
    return '$name mengembalikan percakapan ke $to.';
  }

  @override
  String chatSystemTransferredToPerson(String name, String to) {
    return '$name menyerahkan percakapan kepada $to.';
  }

  @override
  String get chatSystemVisitorEnded => 'Seorang agen mengakhiri obrolan pengunjung.';

  @override
  String get chatSystemVisitorLeft => 'Pengunjung meninggalkan obrolan.';

  @override
  String get chatSystemVisitorMissed => 'Tidak ada yang menjawab tepat waktu. Pengunjung diminta meninggalkan pesan.';

  @override
  String get chatSystemVisitorOfflineMessage => 'Pengunjung meninggalkan pesan saat tidak ada yang tersedia.';

  @override
  String chatTabUnread(String count, String label) {
    return '$label ($count)';
  }

  @override
  String get chatTake => 'Ambil';

  @override
  String get chatTakePhoto => 'Ambil foto';

  @override
  String chatTakenBy(String name) {
    return 'dengan $name';
  }

  @override
  String get chatTeamArchived => 'Diarsipkan ke target cadangan';

  @override
  String chatTooLong(String max) {
    return 'Pesan lebih panjang dari $max karakter.';
  }

  @override
  String get chatTranscriptHint => 'Biarkan kosong untuk tidak mengirim email.';

  @override
  String get chatTranscriptTo => 'Kirim transkrip lewat email ke';

  @override
  String get chatTransfer => 'Serahkan';

  @override
  String chatTransferBack(String name) {
    return 'Kembali ke $name, diambil oleh orang pertama yang menjawab';
  }

  @override
  String get chatTransferFailed => 'Percakapan tidak dapat diserahkan.';

  @override
  String chatTransferTitle(String title) {
    return 'Serahkan $title';
  }

  @override
  String chatTypingMany(String count) {
    return 'Sedang mengetik: $count';
  }

  @override
  String chatTypingOne(String name) {
    return '$name sedang mengetik.';
  }

  @override
  String get chatUnmute => 'Bunyikan';

  @override
  String get chatUploadFailed => 'File tidak dapat diunggah.';

  @override
  String chatUploading(String percent) {
    return 'Mengunggah, $percent%';
  }

  @override
  String get chatWriteMessage => 'Tulis pesan';

  @override
  String get chatYou => 'Anda';

  @override
  String chatYouNamed(String name) {
    return '$name (Anda)';
  }

  @override
  String get close => 'Tutup';

  @override
  String get commonBack => 'Kembali';

  @override
  String get commonContinue => 'Lanjutkan';

  @override
  String get commonCopied => 'Disalin ke papan klip';

  @override
  String get commonDone => 'Selesai';

  @override
  String get commonLoading => 'Memuat...';

  @override
  String get commonNobodyMatches => 'Tidak ada yang cocok.';

  @override
  String get commonNone => 'Tidak ada';

  @override
  String get commonOff => 'Nonaktif';

  @override
  String get commonOn => 'Aktif';

  @override
  String get commonReadOnlyPage => 'Anda dapat melihat halaman ini, tetapi tidak dapat mengubahnya.';

  @override
  String get commonRefresh => 'Muat ulang';

  @override
  String get commonRetry => 'Coba lagi';

  @override
  String get commonToday => 'Hari ini';

  @override
  String get commonYesterday => 'Kemarin';

  @override
  String get contactKindFax => 'Faks';

  @override
  String get contactKindHome => 'Rumah';

  @override
  String get contactKindMobile => 'Ponsel';

  @override
  String get contactKindOther => 'Lainnya';

  @override
  String get contactKindWork => 'Kantor';

  @override
  String get contactsCompany => 'Perusahaan';

  @override
  String get contactsEmail => 'Email';

  @override
  String get contactsEmptyText => 'Kontak dari buku telepon sistem telepon Anda muncul di sini.';

  @override
  String get contactsEmptyTitle => 'Belum ada kontak';

  @override
  String get contactsLoadFailed => 'Buku telepon tidak dapat dimuat.';

  @override
  String contactsMoreThanShown(String count) {
    return 'Menampilkan $count pertama. Cari untuk menemukan yang lain.';
  }

  @override
  String get contactsNoMatch => 'Tidak ada yang cocok dengan pencarian.';

  @override
  String get contactsNotFound => 'Kontak tidak ditemukan';

  @override
  String get contactsOnPhone => 'Di ponsel ini';

  @override
  String get contactsPermissionAllow => 'Izinkan kontak';

  @override
  String get contactsPermissionDeniedText =>
      'Akses kontak dimatikan di pengaturan ponsel. Kontak tetap berada di perangkat ini dan tidak pernah diunggah.';

  @override
  String get contactsPermissionText =>
      'NeoPBX membaca kontak ponsel hanya di perangkat ini dan tidak pernah mengunggahnya.';

  @override
  String get contactsPermissionTitle => 'Kontak di ponsel ini';

  @override
  String get contactsPersonal => 'Pribadi';

  @override
  String get contactsPhoneEmptyText => 'Kontak dengan nomor telepon di buku alamat ponsel muncul di sini.';

  @override
  String get contactsPhoneEmptyTitle => 'Tidak ada kontak di ponsel ini';

  @override
  String get contactsPhonebook => 'Buku telepon';

  @override
  String get contactsSearch => 'Cari kontak';

  @override
  String get contactsSourceCompany => 'Buku telepon perusahaan';

  @override
  String get contactsSourcePersonal => 'Buku telepon pribadi';

  @override
  String get dayFriday => 'Jumat';

  @override
  String get dayMonday => 'Senin';

  @override
  String get daySaturday => 'Sabtu';

  @override
  String get daySunday => 'Minggu';

  @override
  String get dayThursday => 'Kamis';

  @override
  String get dayTuesday => 'Selasa';

  @override
  String get dayWednesday => 'Rabu';

  @override
  String get decline => 'Tolak';

  @override
  String get deleteLabel => 'Hapus';

  @override
  String get desktopAppLockHint =>
      'Mengunci pembukaan aplikasi dengan Windows Hello, Touch ID, atau kata sandi komputer. Panggilan masuk dan notifikasi tetap muncul.';

  @override
  String get desktopAppLockUnavailable => 'Siapkan Windows Hello atau Touch ID di komputer ini terlebih dahulu.';

  @override
  String get desktopCallPageAnswered => 'Saat saya menjawab';

  @override
  String desktopCallPageHint(String number) {
    return 'Alamat web dengan $number di tempat nomor penelepon, misalnya pencarian di sistem pelanggan Anda. Biarkan kosong agar tidak membuka apa pun.';
  }

  @override
  String desktopCallPageInvalid(String number) {
    return 'Ketik alamat web yang diawali https:// dan berisi $number satu kali.';
  }

  @override
  String get desktopCallPageRinging => 'Saat berdering';

  @override
  String get desktopCallPageTitle => 'Halaman untuk panggilan masuk';

  @override
  String get desktopClearSearch => 'Hapus pencarian';

  @override
  String get desktopCloseToTray => 'Tetap berjalan saat ditutup';

  @override
  String get desktopDock => 'Tambatkan';

  @override
  String get desktopDockMainScreen => 'Layar utama';

  @override
  String desktopDockScreen(String number) {
    return 'Layar $number';
  }

  @override
  String get desktopDockToEdge => 'Tambatkan ke tepi layar';

  @override
  String get desktopDockWhere => 'Di mana NeoPBX ditambatkan?';

  @override
  String get desktopDockWhereText => 'Monitor lain dimulai di kedua sisi layar ini. Pilih layar dan tepi.';

  @override
  String get desktopEnrolAccountNote =>
      'Pastikan Anda memercayai sistem telepon ini sebelum melanjutkan. Komputer ini akan masuk ke akun yang membuat kode tersebut.';

  @override
  String desktopEnrolReplaceNote(String account) {
    return 'Komputer ini sudah masuk sebagai $account di sistem telepon ini. Melanjutkan akan menggantikan sesi masuk tersebut.';
  }

  @override
  String get desktopFaxBackgroundOff => 'Hasil cetak menunggu di antrean cetak sampai Anda membuka NeoPBX.';

  @override
  String get desktopFaxBackgroundSwitch => 'Buka NeoPBX saat sesuatu dicetak';

  @override
  String get desktopFaxNotSaved => 'Pengaturan printer tidak dapat disimpan. Siapkan ulang printer.';

  @override
  String get desktopFaxPopupAdd => 'Tambahkan halaman';

  @override
  String get desktopFaxPopupAnother => 'Ada hasil cetak baru';

  @override
  String get desktopFaxPopupCancelled => 'Pencetakan dibatalkan.';

  @override
  String get desktopFaxPopupMore => 'Opsi lainnya';

  @override
  String get desktopFaxPopupNotAllowed => 'Akun ini tidak boleh mengirim faks. Tidak ada yang dikirim.';

  @override
  String get desktopFaxPopupPrintout => 'Hasil cetak';

  @override
  String get desktopFaxPopupReceiving => 'Menerima hasil cetak';

  @override
  String get desktopFaxPopupWaitingServer => 'Menunggu sistem telepon.';

  @override
  String get desktopFaxPreviewReadyOff => 'Hasil cetak muncul sekitar satu detik lebih lambat.';

  @override
  String get desktopFaxPreviewReadySwitch => 'Siapkan pratinjau faks';

  @override
  String get desktopFaxPrintoutsLostOne => '1 cetakan hilang saat NeoPBX ditutup. Cetak lagi.';

  @override
  String desktopFaxPrintoutsLostOther(String count) {
    return '$count cetakan hilang saat NeoPBX ditutup. Cetak lagi.';
  }

  @override
  String get desktopFaxPrintoutsWaitingOne => '1 cetakan menunggu';

  @override
  String desktopFaxPrintoutsWaitingOther(String count) {
    return '$count cetakan menunggu';
  }

  @override
  String get desktopFaxQuitBack => 'Kembali';

  @override
  String get desktopFaxQuitDiscard => 'Keluar dan buang';

  @override
  String get desktopFaxQuitUnknown =>
      'Mungkin ada cetakan yang menunggu. Kembali untuk memeriksa printer atau keluar dan buang cetakan tersebut.';

  @override
  String get desktopFaxQuitWaitingOne => '1 cetakan menunggu dan akan dibuang.';

  @override
  String desktopFaxQuitWaitingOther(String count) {
    return '$count cetakan menunggu dan akan dibuang.';
  }

  @override
  String get desktopFaxRefusedForeign =>
      'Cetakan dari akun lain telah dihapus. NeoPBX Fax hanya menerima cetakan dari akun Anda.';

  @override
  String get desktopFaxRefusedFull =>
      'Cetakan tidak diterima: terlalu banyak halaman menunggu. Kirim atau batalkan dulu.';

  @override
  String get desktopFaxRemove => 'Hapus printer';

  @override
  String get desktopFaxSettingsTitle => 'Printer faks';

  @override
  String get desktopFaxSetup => 'Siapkan printer';

  @override
  String get desktopFaxStateBackgroundElevated =>
      'Untuk mencetak di latar belakang, mulai ulang NeoPBX tanpa hak administrator.';

  @override
  String desktopFaxStateBackgroundReady(String name) {
    return '$name siap.';
  }

  @override
  String get desktopFaxStateBusy => 'Menyiapkan printer';

  @override
  String desktopFaxStateElsewhere(String host) {
    return 'Printer faks sedang digunakan di $host.';
  }

  @override
  String desktopFaxStateMove(String name) {
    return '$name berfungsi seperti sebelumnya. Administrator menyiapkannya sekali lagi untuk menyelesaikan pembaruan.';
  }

  @override
  String get desktopFaxStateNameTaken =>
      'Printer lain di komputer ini sudah memakai nama printer faks. Administrator mengganti namanya atau menghapusnya, lalu menyiapkan printer faks.';

  @override
  String get desktopFaxStateNeedsAdmin =>
      'Akun Anda tidak boleh menambahkan printer. Administrator dapat mengizinkannya sekali.';

  @override
  String get desktopFaxStateNoSpooler =>
      'Komputer ini tidak punya sistem cetak. Pasang CUPS untuk memakai printer faks.';

  @override
  String get desktopFaxStatePolicyOff => 'Administrator Anda mematikan printer faks.';

  @override
  String get desktopFaxStatePortTaken =>
      'Program lain memakai port printer faks. Siapkan printer untuk memindahkannya ke port yang kosong.';

  @override
  String get desktopFaxStateProfileMismatch =>
      'Printer faks tidak dapat menggunakan folder tempat NeoPBX menyimpan datanya. Hubungi administrator Anda.';

  @override
  String desktopFaxStateReady(String name) {
    return '$name siap. Cetakan menunggu di antrean cetak selama NeoPBX ditutup.';
  }

  @override
  String get desktopFaxStateSetUpAgain => 'Printer faks perlu disiapkan ulang oleh administrator.';

  @override
  String get desktopFaxStateSignedOut =>
      'Printer muncul setelah Anda masuk ke sistem telepon tempat Anda boleh mengirim faks.';

  @override
  String desktopFaxStateStuck(String name) {
    return 'Akunmu tidak dapat menghapus $name. Minta administrator menghapusnya di pengaturan printer komputer ini.';
  }

  @override
  String get desktopFaxStorage => 'Printer faks tidak dapat mengakses penyimpanan kunci. Buka kuncinya dan coba lagi.';

  @override
  String get desktopFaxUnavailable => 'Printer faks tidak tersedia. Periksa printer komputer ini dan coba lagi.';

  @override
  String get desktopFaxUnreadable => 'Cetakan tidak dapat dibaca. Cetak lagi.';

  @override
  String get desktopIncomingTitle => 'Panggilan masuk';

  @override
  String get desktopKeepInTray => 'Tetap berjalan di baki sistem saat jendela ditutup';

  @override
  String get desktopKeyAlt => 'Alt';

  @override
  String get desktopKeyCtrl => 'Ctrl';

  @override
  String get desktopKeyShift => 'Shift';

  @override
  String get desktopKeySpace => 'Spasi';

  @override
  String get desktopLinkEmergency => 'Ini nomor darurat. Periksa sebelum menelepon.';

  @override
  String desktopLinkFrom(String scheme) {
    return 'Dari tautan $scheme';
  }

  @override
  String get desktopLinkNoSystem => 'Tambahkan sistem telepon terlebih dahulu, lalu buka tautannya lagi.';

  @override
  String get desktopLinkPrefill => 'Masukkan ke papan tombol';

  @override
  String get desktopLinkTitle => 'Telepon dari tautan telepon';

  @override
  String get desktopLogNotPrivate =>
      'NeoPBX tidak menulis log karena tidak dapat menjadikan folder ini pribadi. Hapus folder tersebut, lalu mulai ulang NeoPBX.';

  @override
  String get desktopLogNotWritten =>
      'NeoPBX tidak menulis log karena tidak dapat menulis ke folder ini. Periksa ruang disk yang kosong, lalu mulai ulang NeoPBX.';

  @override
  String get desktopMicText =>
      'NeoPBX memerlukan mikrofon untuk melakukan dan menerima panggilan. Izinkan mikrofon untuk NeoPBX di pengaturan komputer, lalu kembali.';

  @override
  String get desktopMoveBack => 'Pindahkan kembali ke komputer ini';

  @override
  String get desktopNameOnComputer => 'Nama di komputer ini';

  @override
  String get desktopNotifyPermissionOff => 'Notifikasi dimatikan di pengaturan komputer.';

  @override
  String get desktopOfflineTitle => 'Server tidak dapat dijangkau';

  @override
  String get desktopOpenLinks => 'Buka tautan telepon (tel:, callto:, dan sip:) dengan NeoPBX';

  @override
  String get desktopOpenLogFolder => 'Buka folder log';

  @override
  String get desktopOpenSystemSettings => 'Buka pengaturan sistem';

  @override
  String get desktopPaperFailed => 'Printer komputer ini tidak dapat dibaca.';

  @override
  String desktopPaperRefused(String printers) {
    return 'Administrator menghapus $printers. Matikan lalu nyalakan opsi ini untuk menawarkannya lagi.';
  }

  @override
  String get desktopPaperSwitch => 'Cetak faks yang diterima di printer komputer ini';

  @override
  String get desktopPasskeyNone => 'Tidak ada kunci sandi untuk sistem telepon ini di komputer ini.';

  @override
  String get desktopPhoneLinks => 'Buka tautan telepon dengan NeoPBX';

  @override
  String desktopPolicyClosed(String reason) {
    return 'Kebijakan di komputer ini tidak dapat dibaca: $reason. Printer faks dan mulai saat masuk tetap nonaktif sampai kebijakan dapat dibaca.';
  }

  @override
  String desktopPolicyLastKnown(String reason) {
    return 'Kebijakan di komputer ini tidak dapat dibaca: $reason. Pengaturan yang ditetapkannya terakhir kali tetap berlaku.';
  }

  @override
  String get desktopPolicyNote => 'Administrator Anda mengatur sebagian pengaturan ini untuk komputer ini.';

  @override
  String get desktopPolicyReasonJson => 'file bukan JSON yang valid';

  @override
  String get desktopPolicyReasonLink => 'file tersebut adalah tautan';

  @override
  String get desktopPolicyReasonOther => 'file tidak dapat diperiksa';

  @override
  String get desktopPolicyReasonOwner => 'pemiliknya bukan administrator';

  @override
  String get desktopPolicyReasonSize => 'file terlalu besar';

  @override
  String get desktopPolicyReasonUnchecked => 'file tidak dapat diperiksa di komputer ini';

  @override
  String get desktopPolicyReasonWritable => 'akun lain dapat mengubah file atau foldernya';

  @override
  String desktopPolicyRefused(String reason) {
    return 'File kebijakan ditemukan, tetapi tidak dipakai: $reason.';
  }

  @override
  String get desktopPolicySet => 'Diatur oleh administrator Anda';

  @override
  String desktopPopupOn(String line) {
    return 'Di $line';
  }

  @override
  String get desktopQuitHangupWaiting =>
      'Penutupan panggilan belum sampai ke server, jadi pihak lain mungkin masih tersambung. Jika NeoPBX tetap berjalan, penutupan dikirim begitu server kembali.';

  @override
  String get desktopRecoveryText =>
      'Setiap kode memasukkan Anda sekali jika Anda tidak bisa lagi memakai komputer ini. Simpan di tempat yang aman. Anda hanya melihatnya sekarang.';

  @override
  String get desktopRemoveFromComputer => 'Hapus dari komputer ini';

  @override
  String get desktopRingDevice => 'Berdering di';

  @override
  String get desktopRingDeviceGone => 'Tidak terhubung: berdering di keluaran komputer';

  @override
  String get desktopRingNeedsMicrophone => 'Untuk berdering di headset, NeoPBX memerlukan izin mikrofon.';

  @override
  String get desktopRingToneSystem => 'Bawaan';

  @override
  String get desktopSameAsComputer => 'Sama seperti komputer';

  @override
  String get desktopSearchAccount => 'akun server alamat';

  @override
  String get desktopSearchBrowser => 'URL CRM situs peramban penelepon';

  @override
  String get desktopSearchChat => 'obrolan pratinjau privasi notifikasi';

  @override
  String get desktopSearchClipboard => 'papan klip tempel nomor';

  @override
  String get desktopSearchDock => 'layar monitor sematkan posisi';

  @override
  String get desktopSearchLogout => 'keluar logout putuskan';

  @override
  String get desktopSearchPrinter => 'printer cetak faks antrean';

  @override
  String get desktopSearchShortcut => 'pintasan kombinasi tombol';

  @override
  String get desktopSearchSound => 'dering nada pengeras suara headset keluaran perangkat audio';

  @override
  String get desktopSearchStartup => 'startup mulai otomatis masuk login';

  @override
  String get desktopSearchStatus => 'kehadiran ketersediaan jangan ganggu';

  @override
  String get desktopSearchSupport => 'dukungan bantuan masalah log';

  @override
  String get desktopSearchTheme => 'tema warna tampilan mode malam';

  @override
  String get desktopSearchTray => 'baki latar belakang tutup jendela';

  @override
  String get desktopSessionsEndThisComputer =>
      'Ini mengeluarkan komputer ini dari sistem telepon ini. Anda dapat masuk lagi nanti.';

  @override
  String get desktopSessionsThisComputer => 'Komputer ini';

  @override
  String get desktopSettingsKeyboard => 'Pintasan keyboard';

  @override
  String get desktopSettingsNoMatch => 'Tidak ada pengaturan yang cocok dengan pencarian.';

  @override
  String get desktopSettingsSearch => 'Cari pengaturan';

  @override
  String get desktopSettingsSound => 'Suara';

  @override
  String get desktopSetupPasskey => 'Gunakan kunci sandi di komputer ini';

  @override
  String get desktopShortcutCallSelection => 'Telepon nomor yang dipilih';

  @override
  String get desktopShortcutCopy => 'Salin nomor di program apa pun lalu tekan pintasannya.';

  @override
  String get desktopShortcutInvalid =>
      'Pintasan ini tidak berfungsi. Pakai tombol pengubah seperti Ctrl, Alt, atau Shift dengan satu tombol, misalnya Ctrl+Shift+D.';

  @override
  String get desktopShortcutNone => 'Tidak ada';

  @override
  String get desktopShortcutPress => 'Tekan tombolnya, atau Backspace untuk tidak ada';

  @override
  String get desktopShortcutSelect => 'Pilih nomor di program apa pun lalu tekan pintasannya.';

  @override
  String get desktopShortcutTaken => 'Program lain memakai pintasan ini. Pilih yang lain.';

  @override
  String get desktopShortcutWayland => 'Desktop ini tidak memberi aplikasi pintasan saat program lain berada di depan.';

  @override
  String get desktopShortcutsTitle => 'Keyboard';

  @override
  String get desktopSignOutComputer => 'Keluar dari komputer ini';

  @override
  String desktopSignOutComputerConfirm(String name) {
    return 'Anda tidak akan menerima panggilan dari $name di komputer ini sampai masuk lagi.';
  }

  @override
  String get desktopSignOutSystem => 'Keluar dari sistem telepon ini';

  @override
  String get desktopStartAtSignIn => 'Jalankan NeoPBX saat Anda masuk ke komputer ini';

  @override
  String get desktopStartTitle => 'Mulai dan tautan telepon';

  @override
  String get desktopStartup => 'Mulai saat masuk';

  @override
  String get desktopStripAskBeforeCall => 'Tanya sebelum menelepon dari bilah';

  @override
  String desktopStripCallPerson(String name) {
    return 'Telepon $name?';
  }

  @override
  String get desktopStripEdge => 'Tepi layar';

  @override
  String get desktopStripEdgeLeft => 'Kiri';

  @override
  String get desktopStripEdgeRight => 'Kanan';

  @override
  String get desktopStripFold => 'Lipat';

  @override
  String get desktopStripMacCovers =>
      'macOS tidak mengosongkan tepi layar untuk aplikasi, jadi jendela lain bisa berada di bawah NeoPBX.';

  @override
  String get desktopStripNoDock =>
      'Desktop ini tidak membiarkan aplikasi menempati tepi layar, jadi NeoPBX terbuka sebagai jendela biasa.';

  @override
  String get desktopStripOpen => 'Buka';

  @override
  String get desktopStripSearch => 'Nama atau nomor';

  @override
  String desktopTrayCall(String name) {
    return 'Telepon $name';
  }

  @override
  String desktopTrayCallFrom(String system) {
    return 'Telepon dari $system';
  }

  @override
  String get desktopTrayInCall => 'Dalam panggilan';

  @override
  String get desktopTrayKeepRunning => 'Tetap berjalan';

  @override
  String get desktopTrayQuit => 'Keluar';

  @override
  String get desktopTrayReady => 'Siap menelepon';

  @override
  String get desktopTrayRinging => 'Ada panggilan berdering';

  @override
  String get desktopTraySettings => 'Pengaturan…';

  @override
  String get desktopTrayShow => 'Tampilkan NeoPBX';

  @override
  String get desktopUpdateBadSignature =>
      'Sebuah pembaruan tidak lolos pemeriksaan: tanda tangannya bukan milik NeoPBX. Tidak ada yang dipasang.';

  @override
  String desktopUpdateByAdmin(String version) {
    return 'Versi $version sudah tersedia. Administrator Anda yang memasangnya di komputer ini.';
  }

  @override
  String get desktopUpdateByItself => 'Pasang pembaruan saat NeoPBX tidak digunakan';

  @override
  String get desktopUpdateCheckFailed => 'NeoPBX tidak dapat mencari pembaruan. NeoPBX akan mencoba lagi nanti.';

  @override
  String desktopUpdateFailed(String version) {
    return 'Versi $version tidak dapat dipasang. NeoPBX tetap berjalan seperti biasa.';
  }

  @override
  String get desktopUpdateFailedShort => 'Pembaruan gagal';

  @override
  String desktopUpdateInstall(String version) {
    return 'Pasang versi $version';
  }

  @override
  String get desktopUpdateInterrupted =>
      'Pemasangan perangkat lunak sebelumnya di komputer ini terputus. Administrator harus menjalankan “sudo dpkg --configure -a” sebelum pembaruan dapat dipasang.';

  @override
  String get desktopUpdateLocked => 'Program lain sedang memasang perangkat lunak. Coba lagi pembaruannya nanti.';

  @override
  String get desktopUpdateNoSpace => 'Ruang kosong di komputer ini tidak cukup untuk pembaruan.';

  @override
  String get desktopUpdateNotWritable =>
      'NeoPBX tidak dapat mengganti dirinya di foldernya. Untuk mendapat pembaruan, pindahkan AppImage ke folder yang dapat Anda ubah.';

  @override
  String get desktopUpdateOthersOpen =>
      'Orang lain di komputer ini sedang membuka NeoPBX. Pasang pembaruan setelah mereka menutupnya.';

  @override
  String desktopUpdateReady(String version) {
    return 'Versi $version siap. NeoPBX dimulai ulang untuk memakainya.';
  }

  @override
  String get desktopUpdateRestart => 'Mulai ulang';

  @override
  String get desktopUpdateWaiting =>
      'Pembaruan NeoPBX sudah berjalan di komputer ini. Pembaruan dipasang setelah NeoPBX ditutup di sana.';

  @override
  String get desktopUpdateWaitsFax => 'Faks masih dikirim ke sistem telepon. Mulai ulang setelah sampai.';

  @override
  String get desktopVoicemailMicDenied =>
      'NeoPBX memerlukan mikrofon untuk merekam salam. Izinkan mikrofon untuk NeoPBX di pengaturan komputer, lalu coba lagi.';

  @override
  String get desktopWindowMaximize => 'Besarkan';

  @override
  String get desktopWindowMinimize => 'Kecilkan';

  @override
  String get desktopWindowRestore => 'Pulihkan';

  @override
  String dialCallAgain(String name, String number) {
    return 'Panggil $name lagi, $number';
  }

  @override
  String dialCallTarget(String name) {
    return 'Panggil $name';
  }

  @override
  String get dialErase => 'Hapus karakter terakhir';

  @override
  String dialExtension(String number) {
    return 'Ekstensi $number';
  }

  @override
  String dialFillsIn(String name) {
    return 'Panggil, mengisi $name';
  }

  @override
  String get dialHash => 'Pagar';

  @override
  String get dialNothingTyped => 'Belum ada yang diketik';

  @override
  String get dialPad => 'Papan panggil';

  @override
  String get dialPaste => 'Tempel';

  @override
  String get dialPasteNotANumber => 'Teks tersebut tidak berisi nomor telepon.';

  @override
  String get dialPlaceholder => 'Ketik nama atau nomor';

  @override
  String get dialPlus => 'Tambahkan tanda plus';

  @override
  String get dialSmartPasteCallCopied => 'Panggil nomor yang disalin';

  @override
  String get dialSmartPasteLabel => 'Nomor dari papan klip';

  @override
  String get dialStar => 'Bintang';

  @override
  String get errorAddressBlocked => 'Permintaan dari alamat Anda diblokir.';

  @override
  String get errorCertificateAuthority =>
      'Perangkat ini tidak memercayai otoritas yang menerbitkan sertifikat alamat ini, jadi aplikasi tidak terhubung.';

  @override
  String get errorCertificateExpired =>
      'Sertifikat alamat ini sudah kedaluwarsa atau belum berlaku, jadi aplikasi tidak terhubung.';

  @override
  String get errorCertificateManaged =>
      'Jika organisasi Anda punya otoritas sendiri, administratornya memasukkannya untuk NeoPBX di manajemen perangkat.';

  @override
  String get errorCertificateName => 'Sertifikat di alamat ini milik server lain, jadi aplikasi tidak terhubung.';

  @override
  String get errorNetwork => 'Tidak dapat menjangkau server. Periksa koneksi Anda dan coba lagi.';

  @override
  String get errorNoPermission => 'Anda tidak punya izin untuk melakukan ini. Minta bantuan administrator.';

  @override
  String get errorRateLimited => 'Terlalu banyak permintaan. Tunggu sebentar lalu coba lagi.';

  @override
  String get errorServer => 'Terjadi kesalahan pada server. Coba lagi.';

  @override
  String get errorTryAgain => 'Coba lagi';

  @override
  String get faxActionFailed => 'Itu tidak berhasil. Coba lagi.';

  @override
  String get faxAllBoxes => 'Semua';

  @override
  String get faxAnswer => 'Balas lewat faks';

  @override
  String get faxApiNoExtension => 'Kamu memerlukan ekstensi untuk mengirim faks.';

  @override
  String get faxApiNumberNotAllowed =>
      'Ekstensimu tidak boleh menelepon nomor ini, jadi nomor ini juga tidak bisa menerima faks darimu. Tanyakan ke administrator.';

  @override
  String get faxApiNumberUnreachable =>
      'Tidak ada jalur yang menjangkau nomor ini. Periksa nomornya atau tanyakan ke administrator.';

  @override
  String get faxApiPagesBusy => 'Server sedang menggambar banyak halaman faks. Coba lagi dalam beberapa detik.';

  @override
  String get faxApiRecipientEmergency => 'Faks tidak pernah dikirim ke nomor darurat. Telepon nomor itu saja.';

  @override
  String get faxApiRecipientHelpLine => 'Faks tidak pernah dikirim ke saluran bantuan. Telepon nomor itu saja.';

  @override
  String get faxApiRecipientInternal => 'Nomor internal ini bukan kotak faks. Masukkan nomor faks.';

  @override
  String get faxApiRecipientOwnBox => 'Ini nomor kotak itu sendiri. Masukkan nomor faks penerima.';

  @override
  String get faxBack => 'Kembali ke faks';

  @override
  String get faxCall => 'Telepon';

  @override
  String faxCancelMessage(String name) {
    return 'Faks ke $name tidak dikirim. Halaman yang sudah terkirim tetap pada penerima.';
  }

  @override
  String get faxCancelTitle => 'Hentikan faks ini?';

  @override
  String get faxCancelled => 'Faks dihentikan.';

  @override
  String get faxCover => 'Halaman sampul';

  @override
  String get faxDelete => 'Hapus';

  @override
  String get faxDeleteAsk => 'Hapus…';

  @override
  String get faxDeleteMessage => 'Faks dihapus bagi semua yang membaca kotak ini.';

  @override
  String faxDeleteTitle(String name) {
    return 'Hapus faks dengan $name?';
  }

  @override
  String get faxDeleted => 'Faks dihapus.';

  @override
  String get faxDocuments => 'Dokumen';

  @override
  String get faxDownloadPdf => 'Unduh sebagai PDF';

  @override
  String get faxErrorBarred => 'Ekstensi ini tidak boleh menelepon nomor tersebut.';

  @override
  String get faxErrorBlocked => 'Nomor diblokir.';

  @override
  String get faxErrorBusy => 'Saluran sedang sibuk.';

  @override
  String get faxErrorCallLimit => 'Batas panggilan ekstensi pengirim tercapai.';

  @override
  String get faxErrorCancelled => 'Faks dibatalkan.';

  @override
  String get faxErrorDocumentError => 'Dokumen faks tidak dapat dibaca.';

  @override
  String get faxErrorFailed => 'Faks gagal.';

  @override
  String get faxErrorFaxFailed => 'Mesin faks tidak dapat menyelesaikan faks.';

  @override
  String get faxErrorHungUp => 'Pihak lain menutup telepon selama faks.';

  @override
  String get faxErrorIncomplete => 'Tidak semua halaman sampai.';

  @override
  String get faxErrorInterrupted => 'Server dimulai ulang saat faks berjalan.';

  @override
  String faxErrorLineDropped(String page) {
    return 'Sambungan terputus di halaman $page.';
  }

  @override
  String get faxErrorMaybeSent =>
      'Server dimulai ulang saat faks ini, jadi faks mungkin sudah sampai ke penerima. Tanyakan kepada mereka sebelum Anda mengirimnya lagi.';

  @override
  String get faxErrorNegotiationFailed => 'Mesin faks tidak sepakat cara mengirim.';

  @override
  String get faxErrorNoAnswer => 'Tidak ada yang menjawab.';

  @override
  String get faxErrorNoExtension => 'Pengirim tidak memiliki ekstensi.';

  @override
  String get faxErrorNoPages => 'Tidak ada halaman yang sampai.';

  @override
  String get faxErrorNoRoute => 'Tidak ada aturan keluar yang mencakup nomor ini.';

  @override
  String get faxErrorNotAFax => 'Nomor itu tidak menjawab sebagai mesin faks.';

  @override
  String get faxErrorRecipientInvalid => 'Faks tidak dapat dikirim ke nomor ini.';

  @override
  String get faxErrorRefused => 'Panggilan ke nomor ini ditolak.';

  @override
  String get faxErrorSenderLeft => 'Pengirim tidak boleh lagi mengirim dari kotak ini.';

  @override
  String get faxErrorTimeout => 'Faks memakan waktu terlalu lama.';

  @override
  String get faxErrorTooLarge => 'Faks terlalu besar untuk disimpan.';

  @override
  String get faxErrorTransmissionFailed => 'Halaman tidak terkirim dengan baik.';

  @override
  String get faxErrorTrunksFailed => 'Tidak ada trunk yang bisa menerima panggilan.';

  @override
  String get faxErrorUnavailable => 'Nomor tidak dapat dihubungi.';

  @override
  String get faxErrorUnknownNumber => 'Nomor tidak ada.';

  @override
  String faxFileDown(String name) {
    return 'Pindahkan $name ke bawah';
  }

  @override
  String faxFileRemove(String name) {
    return 'Hapus $name';
  }

  @override
  String faxFileUp(String name) {
    return 'Naikkan $name';
  }

  @override
  String get faxFiles => 'File';

  @override
  String get faxForward => 'Teruskan lewat email…';

  @override
  String faxForwardDomains(String domains) {
    return 'Hanya alamat di $domains.';
  }

  @override
  String get faxForwardPlaceholder => 'nama@example.com';

  @override
  String get faxForwardSend => 'Teruskan';

  @override
  String get faxForwardTitle => 'Teruskan lewat email';

  @override
  String get faxForwardTo => 'Kepada';

  @override
  String get faxForwardedOne => 'Faks dikirim lewat email.';

  @override
  String get faxFrom => 'Dari';

  @override
  String get faxLeftMinute => 'sisa sekitar 1 menit';

  @override
  String faxLeftMinutes(String count) {
    return 'sisa sekitar $count menit';
  }

  @override
  String get faxLeftSeconds => 'sisa beberapa detik';

  @override
  String get faxLeftUnderMinute => 'sisa kurang dari semenit';

  @override
  String get faxLoadFailed => 'Faks tidak dapat dimuat.';

  @override
  String get faxMarkUnread => 'Tandai belum dibaca';

  @override
  String faxMore(String name) {
    return 'Lainnya untuk faks dengan $name';
  }

  @override
  String get faxMyBox => 'Pribadi';

  @override
  String get faxNew => 'Faks baru';

  @override
  String get faxNewTo => 'Faks baru ke nomor ini';

  @override
  String get faxNoBoxText => 'Minta kotak faks ke administrator.';

  @override
  String get faxNoBoxTitle => 'Tidak ada kotak faks';

  @override
  String get faxNoCamera => 'Perangkat ini tidak punya kamera untuk memindai.';

  @override
  String get faxNoPictures => 'Server ini tidak bisa menampilkan halaman. Unduh PDF untuk membaca faks.';

  @override
  String get faxNone => 'Belum ada faks.';

  @override
  String get faxNoneFound => 'Tidak ada faks yang cocok.';

  @override
  String get faxNote => 'Catatan di halaman sampul';

  @override
  String get faxNotePlaceholder => 'Catatan untuk penerima';

  @override
  String faxNotifyFailed(String name, String reason) {
    return 'Faks ke $name tidak terkirim. $reason';
  }

  @override
  String faxNotifySent(String name) {
    return 'Faks ke $name sudah terkirim.';
  }

  @override
  String faxPage(String page) {
    return 'Halaman $page';
  }

  @override
  String faxPageOf(String page, String pages) {
    return 'Halaman $page dari $pages';
  }

  @override
  String faxPagesOne(String count) {
    return '$count halaman';
  }

  @override
  String faxPagesOther(String count) {
    return '$count halaman';
  }

  @override
  String get faxPagesStrip => 'Halaman';

  @override
  String get faxPhotos => 'Foto';

  @override
  String get faxPreview => 'Halaman seperti yang diterima penerima';

  @override
  String get faxPreviewEmpty => 'Tambahkan dokumen atau halaman sampul untuk melihat halamannya.';

  @override
  String get faxPreviewLoading => 'Menyiapkan halaman';

  @override
  String get faxPreviewTo => 'Ketik nomor faks atau nama untuk mulai.';

  @override
  String get faxPrint => 'Cetak';

  @override
  String get faxPrintAgain => 'Cetak lagi';

  @override
  String faxPrintCancelled(String printer) {
    return 'Tidak dicetak: $printer dihapus.';
  }

  @override
  String get faxPrintElsewhere => 'Cetak di printer lain';

  @override
  String get faxPrintElsewhereNone => 'Tidak ada printer lain yang siap.';

  @override
  String faxPrintFailed(String printer) {
    return 'Tidak dicetak di $printer.';
  }

  @override
  String faxPrintPrinted(String printer) {
    return 'Dicetak di $printer.';
  }

  @override
  String faxPrintPrinting(String printer) {
    return 'Sedang dicetak di $printer.';
  }

  @override
  String faxPrintUnsure(String printer) {
    return 'Mungkin sudah dicetak di $printer. Periksa di sana sebelum mencetak lagi.';
  }

  @override
  String faxPrintWaiting(String printer) {
    return 'Menunggu $printer.';
  }

  @override
  String get faxPrintoutsDiscard => 'Buang';

  @override
  String get faxPrintoutsDiscardMessage => 'Cetakan dihapus dari komputer ini. Cetak lagi untuk mengirimnya.';

  @override
  String get faxPrintoutsDiscardTitleOne => 'Buang cetakan yang menunggu?';

  @override
  String faxPrintoutsDiscardTitleOther(String count) {
    return 'Buang $count cetakan yang menunggu?';
  }

  @override
  String get faxPrintoutsJoin => 'Tambahkan halamannya ke faks ini';

  @override
  String faxPrintoutsMoreOne(String count) {
    return '$count cetakan lagi menunggu';
  }

  @override
  String faxPrintoutsMoreOther(String count) {
    return '$count cetakan lagi menunggu';
  }

  @override
  String get faxPrintoutsOpen => 'Buka';

  @override
  String faxPrintoutsWaitingOne(String count, String time) {
    return '$count cetakan menunggu sejak $time';
  }

  @override
  String faxPrintoutsWaitingOther(String count, String time) {
    return '$count cetakan menunggu sejak $time';
  }

  @override
  String get faxProgressConnected => 'Terhubung';

  @override
  String get faxProgressDialling => 'Memanggil';

  @override
  String faxProgressFailed(String reason) {
    return 'Tidak terkirim. $reason';
  }

  @override
  String faxProgressNotReceived(String reason) {
    return 'Tidak diterima. $reason';
  }

  @override
  String faxProgressReceiving(String page, String speed) {
    return 'Menerima halaman $page, $speed kbit/s';
  }

  @override
  String faxProgressRetry(String attempt, String attempts, String reason, String time) {
    return '$reason, coba lagi pukul $time ($attempt dari $attempts)';
  }

  @override
  String faxProgressSendingOf(String page, String pages, String speed) {
    return 'Mengirim halaman $page dari $pages, $speed kbit/s';
  }

  @override
  String faxProgressSendingPage(String page, String pages) {
    return 'Mengirim halaman $page dari $pages';
  }

  @override
  String get faxProgressWaiting => 'Menunggu dikirim';

  @override
  String get faxReasonBusy => 'Sibuk';

  @override
  String get faxReasonCallLimit => 'Batas panggilan tercapai';

  @override
  String get faxReasonFailed => 'Gagal';

  @override
  String get faxReasonFaxFailed => 'Mesin faks tidak saling memahami';

  @override
  String get faxReasonHungUp => 'Pihak lain menutup telepon';

  @override
  String get faxReasonNoAnswer => 'Tidak dijawab';

  @override
  String get faxReasonTimeout => 'Terlalu lama';

  @override
  String get faxReasonTrunksFailed => 'Tidak ada saluran kosong';

  @override
  String get faxReasonUnavailable => 'Tidak terjangkau';

  @override
  String get faxReceived => 'diterima';

  @override
  String get faxRefuseCorrupt =>
      'Sebuah berkas tidak bisa dibaca. Buka, simpan ulang sebagai PDF, lalu tambahkan lagi.';

  @override
  String get faxRefuseFailed => 'Faks tidak bisa disiapkan. Coba lagi sebentar lagi.';

  @override
  String get faxRefuseNoExtension => 'Kamu butuh ekstensi untuk mengirim faks. Minta ke administrator.';

  @override
  String get faxRefuseNumber => 'Ini bukan nomor faks. Periksa dan ketik lagi.';

  @override
  String get faxRefusePdf =>
      'Server ini tidak bisa membaca PDF. Tambahkan halaman sebagai gambar atau minta administrator memasang poppler-utils.';

  @override
  String faxRefuseTooLarge(String size) {
    return 'Berkas lebih besar dari $size. Hilangkan sebagian atau pindai dengan resolusi lebih rendah.';
  }

  @override
  String faxRefuseTooManyPages(String pages) {
    return 'Faks berisi paling banyak $pages halaman. Hilangkan halaman atau kirim dua faks.';
  }

  @override
  String get faxRefuseUnsupported => 'Berkas ini bukan PDF atau gambar. Simpan sebagai PDF lalu tambahkan lagi.';

  @override
  String get faxRetried => 'Faks dikirim lagi.';

  @override
  String get faxScan => 'Pindai';

  @override
  String get faxScanAgain => 'Ambil ulang';

  @override
  String get faxScanCrop => 'Seret sudut ke tepi halaman.';

  @override
  String faxScanName(String page) {
    return 'Pindaian $page';
  }

  @override
  String get faxScanUse => 'Pakai halaman';

  @override
  String get faxSearch => 'Cari faks';

  @override
  String get faxSearchPlaceholder => 'Nama, nomor, atau subjek';

  @override
  String get faxSend => 'Kirim faks';

  @override
  String get faxSendAgain => 'Kirim lagi';

  @override
  String get faxSendNow => 'Kirim';

  @override
  String faxSendPagesOne(String count) {
    return 'Kirim $count halaman';
  }

  @override
  String faxSendPagesOther(String count) {
    return 'Kirim $count halaman';
  }

  @override
  String get faxSent => 'terkirim';

  @override
  String get faxShare => 'Bagikan PDF';

  @override
  String get faxStageDone => 'Selesai';

  @override
  String get faxStatusCancelled => 'Dibatalkan';

  @override
  String get faxStop => 'Hentikan faks';

  @override
  String get faxSwitch => 'Pesan suara atau faks';

  @override
  String faxTabNew(String count) {
    return 'Pesan suara dan faks, $count baru';
  }

  @override
  String get faxTo => 'Kepada';

  @override
  String get faxToChange => 'Pilih penerima lain';

  @override
  String get faxToPlaceholder => 'Nomor faks atau nama';

  @override
  String get faxUnknownNumber => 'Nomor tidak dikenal';

  @override
  String get faxUnread => 'belum dibaca';

  @override
  String forwardActiveAll(String number) {
    return 'Semua panggilan ke $number';
  }

  @override
  String forwardActiveBusy(String number) {
    return 'Panggilan saat sibuk ke $number';
  }

  @override
  String forwardActiveNoAnswer(String number) {
    return 'Panggilan tak terjawab ke $number';
  }

  @override
  String get forwardTurnOff => 'Matikan';

  @override
  String forwardingAllCallers(String when) {
    return '$when: semua penelepon';
  }

  @override
  String get forwardingAllCallersShort => 'Semua penelepon';

  @override
  String get forwardingBoxUnknown => 'Kotak pesan suara yang tidak dapat kamu lihat';

  @override
  String get forwardingBusyNow => 'Sibuk';

  @override
  String get forwardingCallerPattern => 'Penelepon';

  @override
  String get forwardingCallerPatternHint =>
      'Nomor, ekstensi, anonymous, atau angka dengan * di awal atau akhir. Kosongkan untuk semua penelepon.';

  @override
  String forwardingCallersLine(String pattern) {
    return 'Penelepon: $pattern';
  }

  @override
  String get forwardingChangedMeanwhile =>
      'Penerusan telah diubah sementara itu. Kini ditampilkan keadaan terbaru; lakukan perubahan Anda lagi.';

  @override
  String get forwardingChooseBox => 'Pilih kotak pesan suara';

  @override
  String get forwardingChooseExtension => 'Pilih ekstensi';

  @override
  String get forwardingColDays => 'Hari';

  @override
  String get forwardingDaysEvery => 'Setiap hari';

  @override
  String forwardingDaysHours(String days, String from, String to) {
    return '$days, $from sampai $to';
  }

  @override
  String get forwardingDaysWeekdays => 'Senin sampai Jumat';

  @override
  String get forwardingDaysWeekend => 'Akhir pekan';

  @override
  String get forwardingDid => 'Nomor yang dipanggil';

  @override
  String get forwardingDidHint => 'Hanya panggilan ke nomor ini. Kosongkan untuk semua panggilan.';

  @override
  String forwardingDidLine(String number) {
    return 'Ke $number';
  }

  @override
  String get forwardingDndNote =>
      'Jangan ganggu tidak membuat perangkat mana pun berdering. Panggilan diteruskan sesuai aturan di bawah, atau berakhir. Selama satu jam setelah panggilan darurat, panggilan dari luar tetap berdering karena layanan darurat mungkin menelepon balik.';

  @override
  String get forwardingDuration => 'Berapa lama';

  @override
  String get forwardingDurationHint => 'Setelah itu status kembali ke yang sebelumnya.';

  @override
  String get forwardingDurationNone => 'Sampai saya mengubahnya';

  @override
  String get forwardingExceptionAdd => 'Tambah pengecualian';

  @override
  String get forwardingExceptionAddTitle => 'Tambah pengecualian';

  @override
  String get forwardingExceptionDelete => 'Hapus';

  @override
  String forwardingExceptionDeleteConfirm(String name) {
    return 'Hapus pengecualian $name? Panggilannya kembali mengikuti aturan status.';
  }

  @override
  String get forwardingExceptionDeleteTitle => 'Hapus pengecualian';

  @override
  String get forwardingExceptionDeleted => 'Pengecualian dihapus.';

  @override
  String get forwardingExceptionDestination => 'Ke mana panggilan diteruskan';

  @override
  String get forwardingExceptionEdit => 'Edit';

  @override
  String get forwardingExceptionEditTitle => 'Edit pengecualian';

  @override
  String get forwardingExceptionName => 'Nama';

  @override
  String get forwardingExceptionNameHint => 'Agar mudah ditemukan lagi, misalnya Kantor Hamburg.';

  @override
  String get forwardingExceptionSave => 'Simpan pengecualian';

  @override
  String get forwardingExceptionSaved => 'Pengecualian disimpan.';

  @override
  String get forwardingExceptionUnnamed => 'Tanpa nama';

  @override
  String get forwardingExceptionsEmpty => 'Tidak ada pengecualian. Setiap panggilan mengikuti aturan status.';

  @override
  String get forwardingExceptionsNote =>
      'Pengecualian berlaku sebelum aturan status, dengan urutan ini. Yang pertama cocok dengan penelepon, nomor, dan waktu mengambil panggilan.';

  @override
  String get forwardingExceptionsTitle => 'Pengecualian';

  @override
  String forwardingExtensionOption(String name, String number) {
    return '$number $name';
  }

  @override
  String forwardingExternalCallers(String when) {
    return '$when: penelepon dari luar';
  }

  @override
  String get forwardingFollowHours => 'Ubah status mengikuti jam kerja';

  @override
  String get forwardingFollowHoursHint => 'Status yang diatur sendiri berlaku sampai jam kerja berganti berikutnya.';

  @override
  String get forwardingFrom => 'Dari';

  @override
  String get forwardingHoursInvalid => 'Isi kedua waktu, atau tidak sama sekali, dan dua waktu yang berbeda.';

  @override
  String get forwardingHoursNote =>
      'Tanpa hari berarti setiap hari. Tanpa waktu berarti sepanjang hari. Waktu mengikuti zona waktu departemen.';

  @override
  String get forwardingHoursTitle => 'Hari dan jam';

  @override
  String get forwardingIgnoreRingGroups => 'Jangan sertakan saya dalam panggilan grup dering';

  @override
  String forwardingInternalCallers(String when) {
    return '$when: penelepon dari sistem telepon ini';
  }

  @override
  String get forwardingLoadFailed => 'Tidak dapat dimuat.';

  @override
  String get forwardingMessage => 'Pesan';

  @override
  String get forwardingMessageHint => 'Orang lain melihatnya di samping status Anda, misalnya Kembali pukul 14.00.';

  @override
  String get forwardingMobileConfirm => 'Terima panggilan di ponsel dengan tombol 1';

  @override
  String get forwardingMobileConfirmHint =>
      'Ponsel mendengar nada dan menerima panggilan dengan 1. Jika kotak suara ponsel yang menjawab, panggilan dihitung tidak dijawab.';

  @override
  String get forwardingMobileNumber => 'Nomor ponsel';

  @override
  String get forwardingMobileNumberHint =>
      'Nomor yang dihubungi Ponsel saya. Panggilan keluar seperti panggilan yang Anda buat, dengan pembatasan panggilan Anda.';

  @override
  String get forwardingMobileTitle => 'Ponsel saya';

  @override
  String get forwardingMultipleCalls => 'Terima panggilan lain saat sedang menelepon';

  @override
  String get forwardingMultipleCallsHint => 'Mati: selama Anda menelepon, panggilan baru mengikuti aturan sibuk.';

  @override
  String get forwardingNameCustom1 => 'Nama status sendiri yang pertama';

  @override
  String get forwardingNameCustom2 => 'Nama status sendiri yang kedua';

  @override
  String get forwardingNamesNote => 'Nama Anda untuk dua status sendiri. Kosong memakai nama dari sistem telepon.';

  @override
  String get forwardingNamesTitle => 'Nama status';

  @override
  String get forwardingNoExtension =>
      'Akun Anda tidak punya ekstensi, jadi tidak punya status atau penerusan. Minta satu kepada administrator.';

  @override
  String get forwardingOfficeHoursTitle => 'Jam kerja';

  @override
  String get forwardingPickPlace => 'Pilih tujuan';

  @override
  String get forwardingPush => 'Beri tahu aplikasi tentang panggilan masuk';

  @override
  String get forwardingQueues => 'Antrean';

  @override
  String get forwardingQueuesHint =>
      'Apa yang dilakukan status ini pada login antreanmu. Keluar mengeluarkanmu dari antrean dan memasukkanmu lagi saat kamu memilih status yang tidak mengeluarkan.';

  @override
  String get forwardingQueuesKeep => 'Biarkan seperti apa adanya';

  @override
  String get forwardingQueuesLogIn => 'Masuk ke antrean saya';

  @override
  String get forwardingQueuesLogOut => 'Keluar dari antrean saya';

  @override
  String get forwardingRebound => 'Deringkan lagi di sini jika tidak ada yang menjawab di sana';

  @override
  String get forwardingRingDevices => 'Bunyikan perangkat saya';

  @override
  String get forwardingRingDevicesHint => 'Jika mati, setiap panggilan langsung ke aturan tidak dijawab.';

  @override
  String get forwardingRingMobile => 'Bunyikan ponsel saya pada saat yang sama';

  @override
  String get forwardingRingMobileHint => 'Perlu nomor ponsel di bawah.';

  @override
  String get forwardingRingSeconds => 'Waktu dering dalam detik';

  @override
  String get forwardingRingSecondsHint =>
      'Berapa lama perangkat berdering sebelum panggilan dihitung tidak dijawab. 0 memakai waktu dering ekstensi.';

  @override
  String get forwardingRingSecondsInvalid => 'Waktu dering adalah 0 atau 5 sampai 600 detik.';

  @override
  String get forwardingRulesNote =>
      'Pilih status, lalu tentukan ke mana panggilannya diteruskan. Penelepon dari sistem telepon ini dan dari luar bisa diteruskan ke tempat berbeda.';

  @override
  String get forwardingRulesTitle => 'Penerusan menurut status';

  @override
  String get forwardingSameForAll => 'Sama untuk semua penelepon';

  @override
  String get forwardingSave => 'Simpan penerusan';

  @override
  String get forwardingSaveFailed => 'Penerusan tidak dapat disimpan.';

  @override
  String get forwardingSaved => 'Penerusan disimpan.';

  @override
  String get forwardingSendTo => 'Kirim panggilan ke';

  @override
  String get forwardingSkipHolidays => 'Tidak pada hari libur';

  @override
  String get forwardingStatusCustom1 => 'Makan siang';

  @override
  String get forwardingStatusCustom2 => 'Perjalanan dinas';

  @override
  String get forwardingTargetBusy => 'Nada sibuk';

  @override
  String get forwardingTargetCallFlow => 'Alur panggilan';

  @override
  String get forwardingTargetExtension => 'Ekstensi lain';

  @override
  String get forwardingTargetExternal => 'Nomor luar';

  @override
  String get forwardingTargetFax => 'Kotak faks';

  @override
  String forwardingTargetIncomplete(String status) {
    return 'Salah satu aturan $status belum punya ekstensi atau nomor.';
  }

  @override
  String get forwardingTargetMenu => 'Menu';

  @override
  String get forwardingTargetMissing => 'Pilih ekstensi atau isi nomor.';

  @override
  String get forwardingTargetMyMobile => 'Ponsel saya';

  @override
  String get forwardingTargetNone => 'Tidak ke mana pun, akhiri panggilan';

  @override
  String get forwardingTargetQueue => 'Antrean';

  @override
  String get forwardingTargetRingGroup => 'Grup dering';

  @override
  String get forwardingTargetUnknown => 'Tujuan yang tidak dapat Anda lihat';

  @override
  String get forwardingTargetVoicemail => 'Pesan suara';

  @override
  String get forwardingTo => 'Sampai';

  @override
  String forwardingUntilLine(String at, String status) {
    return 'Sampai $at, lalu $status';
  }

  @override
  String get forwardingWhenBreak => 'Selama istirahat';

  @override
  String get forwardingWhenBusy => 'Saat sibuk';

  @override
  String get forwardingWhenBusyHint => 'Saat Anda tidak menerima panggilan lagi atau menolak satu panggilan.';

  @override
  String get forwardingWhenClosed => 'Di luar jam kerja';

  @override
  String get forwardingWhenHoliday => 'Pada hari libur';

  @override
  String get forwardingWhenNoAnswer => 'Saat tidak ada yang menjawab';

  @override
  String get forwardingWhenNoAnswerHint =>
      'Setelah waktu dering, atau langsung jika tidak ada perangkat yang berdering.';

  @override
  String get forwardingWhenOpen => 'Selama jam kerja';

  @override
  String get forwardingWhenTimes => 'Pada hari dan jam tertentu';

  @override
  String get forwardingWhenUnregistered => 'Saat tidak ada perangkat yang online';

  @override
  String get forwardingWhenUnregisteredHint => 'Saat tidak ada telepon, aplikasi, atau telepon web Anda yang masuk.';

  @override
  String get hold => 'Tahan';

  @override
  String get keypad => 'Papan tombol';

  @override
  String get knockAdmit => 'Izinkan masuk';

  @override
  String knockCount(String count) {
    return 'Menunggu: $count';
  }

  @override
  String get knockDeny => 'Tolak';

  @override
  String get knockFailed => 'Itu tidak berhasil. Coba lagi.';

  @override
  String get knockJoin => 'Bergabung';

  @override
  String knockMore(String count) {
    return '$count lagi menunggu';
  }

  @override
  String get knockNone => 'Tidak ada yang menunggu sekarang';

  @override
  String get knockNotice => 'Seseorang menunggu rapat Anda';

  @override
  String get knockPersonal => 'Ruang pribadi';

  @override
  String get knockTitle => 'Orang yang menunggu rapat Anda';

  @override
  String get microphone => 'Mikrofon';

  @override
  String get mute => 'Bisukan';

  @override
  String get password => 'Kata sandi';

  @override
  String get phoneDeviceDisabled => 'Perangkat ini dimatikan untuk panggilan. Minta administrator untuk menyalakannya.';

  @override
  String get phoneDeviceRemoved =>
      'Perangkat ini telah dihapus. Hubungkan kembali untuk melakukan dan menerima panggilan di sini.';

  @override
  String get phoneNoCalls => 'Saat ini tidak ada panggilan di perangkat ini.';

  @override
  String get phoneReplaced => 'Telepon dibuka di salinan lain aplikasi ini.';

  @override
  String get phoneServerRefused => 'Server tidak menerima perangkat ini.';

  @override
  String get phoneSetupCopy => 'Salin tautan';

  @override
  String get phoneSetupExpired => 'Tautan penyiapan telah kedaluwarsa.';

  @override
  String get phoneSetupHide => 'Sembunyikan';

  @override
  String get phoneSetupLink => 'Tautan penyiapan aplikasi ponsel';

  @override
  String get phoneSetupQr => 'Kode QR penyiapan aplikasi ponsel';

  @override
  String get phoneSetupReplace => 'Ganti';

  @override
  String get phoneSetupScan =>
      'Pindai kode ini di aplikasi NeoPBX. Tautan berlaku sekali dan kedaluwarsa dalam lima menit.';

  @override
  String get phoneSetupShow => 'Tampilkan kode QR';

  @override
  String get phoneSetupTitle => 'Siapkan aplikasi di ponsel';

  @override
  String get phoneSignInUnreadable =>
      'Aplikasi tidak dapat membaca info masuk yang tersimpan. Buka kunci keyring atau masuk lagi.';

  @override
  String get pushCheckBattery =>
      'Penghemat baterai dapat menghalangi panggilan berdering saat NeoPBX berjalan di latar belakang.';

  @override
  String get pushCheckDoNotDisturb =>
      'Jangan Ganggu menahan panggilan. Izinkan panggilan dari siapa saja agar terdengar berdering.';

  @override
  String get pushCheckFullScreen => 'Panggilan tidak bisa tampil layar penuh saat ponsel terkunci.';

  @override
  String get pushCheckMicrophone => 'Mikrofon nonaktif untuk NeoPBX. Lawan bicara tidak dapat mendengar Anda.';

  @override
  String get pushCheckNotifications =>
      'Notifikasi nonaktif untuk NeoPBX. Panggilan mungkin tidak muncul saat aplikasi ditutup.';

  @override
  String get pushChecksOk => 'Tidak ada di ponsel ini yang menghalangi panggilan berdering.';

  @override
  String get pushChecksText => 'Pastikan panggilan sampai ke ponsel ini saat NeoPBX ditutup.';

  @override
  String get pushChecksTitle => 'Panggilan saat aplikasi ditutup';

  @override
  String get pushEndedOffline => 'Panggilan berakhir saat ponsel ini sedang offline.';

  @override
  String get pushNewFax => 'Faks baru';

  @override
  String get pushNewVoicemail => 'Pesan suara baru';

  @override
  String get pushOnlyWhileOpen =>
      'Versi ini tidak memiliki layanan push, jadi panggilan hanya masuk saat NeoPBX terbuka.';

  @override
  String get pushProvisionalCaller => 'Panggilan NeoPBX';

  @override
  String get pushTestButton => 'Kirim panggilan uji ke ponsel ini';

  @override
  String get pushTestCallName => 'Panggilan uji NeoPBX';

  @override
  String get pushTestLost =>
      'Panggilan uji sudah keluar dari sistem telepon tetapi tidak sampai ke ponsel ini. Periksa poin di atas.';

  @override
  String get pushTestRang => 'Panggilan uji berdering di ponsel ini.';

  @override
  String get pushTestRefused => 'Layanan push menolak panggilan uji. Minta administrator memeriksa relay push.';

  @override
  String get pushTestSent => 'Tutup aplikasi atau kunci ponsel sekarang. Panggilan uji berdering dalam 10 detik.';

  @override
  String get pushTestUnknown => 'Sistem telepon tidak dapat memberi tahu apa yang terjadi pada panggilan uji.';

  @override
  String get pushTestWaiting => 'Panggilan uji sedang dikirim.';

  @override
  String get queuesActionFailed => 'Itu tidak berhasil. Coba lagi.';

  @override
  String get queuesEndBreak => 'Akhiri istirahat';

  @override
  String get queuesLogInAll => 'Masuk ke semua';

  @override
  String get queuesLogOutAll => 'Keluar dari semua';

  @override
  String get queuesLoggedIn => 'Masuk';

  @override
  String queuesLoggedInTo(String name) {
    return 'Masuk ke $name';
  }

  @override
  String get queuesMineFailed => 'Antrean Anda tidak dapat dimuat.';

  @override
  String get queuesOnBreakSince => 'Istirahat sejak';

  @override
  String get queuesStateAvailable => 'Bebas';

  @override
  String get queuesStateBusy => 'Dalam panggilan';

  @override
  String get queuesStateLoggedOut => 'Keluar';

  @override
  String get queuesStateOnBreak => 'Istirahat';

  @override
  String get queuesStateRinging => 'Berdering';

  @override
  String get queuesStateWrapUp => 'Pekerjaan pasca panggilan';

  @override
  String get queuesTakeBreak => 'Istirahat';

  @override
  String get queuesTitle => 'Antrean saya';

  @override
  String get readOnlyPage => 'Anda dapat melihat halaman ini, tetapi tidak dapat mengubahnya.';

  @override
  String get recentAddContact => 'Tambahkan ke kontak';

  @override
  String get recentAll => 'Semua';

  @override
  String get recentCallBack => 'Telepon balik';

  @override
  String get recentContactsDenied => 'Izinkan kontak di pengaturan ponsel untuk menyimpan nomor ini.';

  @override
  String get recentCopyNumber => 'Salin nomor';

  @override
  String get recentDetailFailed => 'Detail panggilan tidak dapat dimuat.';

  @override
  String get recentEarpiece => 'Lubang suara';

  @override
  String get recentElsewhere => 'Dijawab orang lain';

  @override
  String get recentEmptyIncoming => 'Tidak ada panggilan masuk.';

  @override
  String get recentEmptyMissed => 'Tidak ada panggilan tak terjawab.';

  @override
  String get recentEmptyOutgoing => 'Tidak ada panggilan keluar.';

  @override
  String get recentEmptyText => 'Panggilan yang Anda lakukan dan terima di perangkat mana pun muncul di sini.';

  @override
  String get recentEmptyTitle => 'Belum ada panggilan';

  @override
  String get recentFactCall => 'Panggilan';

  @override
  String get recentFactDevice => 'Perangkat';

  @override
  String get recentFactLength => 'Durasi';

  @override
  String get recentFactLine => 'Saluran';

  @override
  String get recentFactQuality => 'Kualitas';

  @override
  String get recentFactQueue => 'Antrean';

  @override
  String get recentFactWhen => 'Kapan';

  @override
  String get recentHelpLine => 'Saluran bantuan';

  @override
  String get recentHiddenNumber => 'Nomor tersembunyi';

  @override
  String get recentIncoming => 'Masuk';

  @override
  String get recentLoadFailed => 'Panggilan tidak dapat dimuat.';

  @override
  String get recentLoadMore => 'Muat lainnya';

  @override
  String get recentMissed => 'Tak terjawab';

  @override
  String get recentMissedAsFax => 'Panggilan tak terjawab, terdengar seperti mesin faks';

  @override
  String get recentNoExtension => 'Akun Anda belum memiliki ekstensi.';

  @override
  String get recentOpenDialPad => 'Buka papan tombol';

  @override
  String get recentOutgoing => 'Keluar';

  @override
  String get recentPause => 'Jeda';

  @override
  String get recentPlay => 'Putar';

  @override
  String get recentPlayerFailed => 'Audio tidak bisa diputar.';

  @override
  String get recentPosition => 'Posisi';

  @override
  String get recentRecordingForbidden => 'Anda tidak dapat mendengarkan rekaman di server ini.';

  @override
  String get recentRecordingProcessing => 'Rekaman sedang disiapkan.';

  @override
  String get recentRecordingTitle => 'Rekaman';

  @override
  String get recentSavedContact => 'Disimpan ke kontak';

  @override
  String recentSpeakerChannel(String channel) {
    return 'Pembicara $channel';
  }

  @override
  String get recentSummaryTitle => 'Ringkasan';

  @override
  String get recentTranscribe => 'Transkripsikan';

  @override
  String get recentTranscriptLoadFailed => 'Transkrip tidak dapat dimuat.';

  @override
  String get recentTranscriptNone => 'Tidak ada transkrip.';

  @override
  String get recentTranscriptPending => 'Transkrip sedang dibuat.';

  @override
  String get recentTranscriptSilent => 'Tidak ada yang berbicara di dalamnya.';

  @override
  String get recentTranscriptTitle => 'Transkrip';

  @override
  String get record => 'Rekam';

  @override
  String get recordingsActionFailed => 'Itu tidak berhasil. Coba lagi.';

  @override
  String recordingsBetween(String from, String to) {
    return '$from ke $to';
  }

  @override
  String get recordingsDelete => 'Hapus';

  @override
  String get recordingsDeleteConfirm => 'Rekaman dihapus di server dan di arsip. Ini tidak bisa dibatalkan.';

  @override
  String get recordingsDeleteTitle => 'Hapus rekaman ini?';

  @override
  String get recordingsEmpty => 'Belum ada panggilan yang direkam.';

  @override
  String get recordingsLoadFailed => 'Rekaman tidak bisa dimuat.';

  @override
  String recordingsMissingAll(String party) {
    return '$party: tidak direkam';
  }

  @override
  String recordingsMissingFrom(String from, String party) {
    return '$party: tidak direkam mulai $from';
  }

  @override
  String recordingsMissingRange(String from, String party, String to) {
    return '$party: tidak direkam dari $from sampai $to';
  }

  @override
  String recordingsMissingUntil(String party, String to) {
    return '$party: tidak direkam sampai $to';
  }

  @override
  String get recordingsNotPlayable => 'Rekaman ini tidak punya berkas untuk diputar.';

  @override
  String get recordingsTitle => 'Rekaman';

  @override
  String get recoveryCode => 'Kode pemulihan';

  @override
  String get refresh => 'Muat ulang';

  @override
  String get retry => 'Coba lagi';

  @override
  String get save => 'Simpan';

  @override
  String get sessionsAppHeading => 'Sesi aplikasi';

  @override
  String get sessionsBrowserHeading => 'Sesi browser';

  @override
  String get sessionsBrowserWebOnly => 'Sesi browser hanya dapat dilihat dan diakhiri di konsol web.';

  @override
  String get sessionsEmpty => 'Tidak ada sesi.';

  @override
  String get sessionsEnd => 'Akhiri';

  @override
  String get sessionsEndFailed => 'Sesi tidak dapat diakhiri.';

  @override
  String get sessionsEndThisPhone =>
      'Ini akan mengeluarkan ponsel ini dari sistem telepon ini. Anda dapat masuk lagi nanti.';

  @override
  String sessionsLastSeen(String time) {
    return 'Terakhir aktif: $time';
  }

  @override
  String get sessionsLoadFailed => 'Sesi tidak dapat dimuat.';

  @override
  String get sessionsOwnNote => 'Tempat akun kamu sedang masuk sekarang.';

  @override
  String get sessionsSignOutEverywhere => 'Keluar di mana saja…';

  @override
  String get sessionsSignOutEverywhereConfirm =>
      'Setiap sesi akun kamu berakhir, termasuk yang ini. Setelah itu kamu masuk lagi.';

  @override
  String sessionsStartedAt(String date) {
    return 'Masuk $date';
  }

  @override
  String sessionsStartedFrom(String date, String ip) {
    return 'Masuk $date dari $ip';
  }

  @override
  String get sessionsTitle => 'Sesi';

  @override
  String get sessionsUnknownDevice => 'Browser tidak dikenal';

  @override
  String get settingsAbout => 'Tentang';

  @override
  String get settingsAllowNotifications => 'Izinkan notifikasi';

  @override
  String get settingsAppLock => 'Kunci aplikasi';

  @override
  String get settingsAppLock15m => '15 menit';

  @override
  String get settingsAppLock1m => '1 menit';

  @override
  String get settingsAppLock30m => '30 menit';

  @override
  String get settingsAppLock5m => '5 menit';

  @override
  String get settingsAppLockAfter => 'Kunci setelah';

  @override
  String get settingsAppLockHint =>
      'Mengunci pembukaan aplikasi dengan sidik jari, pengenalan wajah, atau kunci layar ponsel dan menyembunyikan konten di pengalih aplikasi. Panggilan masuk dan notifikasi tetap muncul.';

  @override
  String get settingsAppLockImmediately => 'Segera';

  @override
  String get settingsAppLockUnavailable =>
      'Atur sidik jari, pengenalan wajah, atau kunci layar di pengaturan ponsel terlebih dahulu.';

  @override
  String get settingsAppLockedReason => 'Buka kunci NeoPBX';

  @override
  String get settingsAppLockedTitle => 'NeoPBX terkunci';

  @override
  String get settingsAppUnlock => 'Buka kunci';

  @override
  String get settingsAppearance => 'Tampilan';

  @override
  String get settingsCallWaiting => 'Panggilan tunggu';

  @override
  String get settingsCalls => 'Panggilan';

  @override
  String get settingsClose => 'Tutup pengaturan';

  @override
  String get settingsDefaultRoute => 'Rute audio default';

  @override
  String get settingsDeviceOffline => 'Offline';

  @override
  String get settingsDeviceOnline => 'Online';

  @override
  String get settingsDevicesEmpty => 'Tidak ada perangkat terdaftar.';

  @override
  String get settingsDevicesHeading => 'Perangkat terdaftar';

  @override
  String get settingsDevicesNoPermission =>
      'Hanya administrator yang dapat melihat daftar perangkat di sistem telepon ini.';

  @override
  String get settingsDiagnostics => 'Simpan diagnostik';

  @override
  String get settingsDiagnosticsFailed => 'Tidak dapat menyimpan file diagnostik.';

  @override
  String get settingsDiagnosticsHint => 'Menulis file tanpa token, nomor telepon, atau nama.';

  @override
  String settingsDiagnosticsSaved(String path) {
    return 'Diagnostik disimpan ke $path.';
  }

  @override
  String get settingsDiagnosticsSend =>
      'Jika panggilan bermasalah, simpan ini segera setelahnya dan kirim berkasnya ke orang yang mengelola sistem telepon Anda.';

  @override
  String get settingsForwarding => 'Penerusan';

  @override
  String get settingsForwardingTitle => 'Status dan penerusan';

  @override
  String get settingsGallery => 'Galeri komponen';

  @override
  String get settingsInputLevel => 'Level masukan';

  @override
  String get settingsLanguage => 'Bahasa';

  @override
  String get settingsLicences => 'Lisensi';

  @override
  String get settingsLicencesNotices => 'Pemberitahuan pihak ketiga';

  @override
  String get settingsLicencesPackages => 'Paket';

  @override
  String get settingsMoveDown => 'Pindah ke bawah';

  @override
  String get settingsMoveUp => 'Pindah ke atas';

  @override
  String get settingsNoiseDefault => 'Peredam bising secara default';

  @override
  String get settingsNotifications => 'Notifikasi';

  @override
  String get settingsNotifyCalls => 'Panggilan masuk';

  @override
  String get settingsNotifyFax => 'Faks';

  @override
  String get settingsNotifyHidePreview => 'Sembunyikan pengirim dan teks pesan';

  @override
  String get settingsNotifyHidePreviewHint => 'Hanya menampilkan NeoPBX dan Pesan baru, tanpa balas cepat.';

  @override
  String get settingsNotifyMeetings => 'Rapat';

  @override
  String get settingsNotifyMessages => 'Pesan';

  @override
  String get settingsNotifyMissed => 'Panggilan tak terjawab';

  @override
  String get settingsNotifyOngoing => 'Panggilan berlangsung';

  @override
  String get settingsNotifyPermissionOff => 'Notifikasi dimatikan di pengaturan ponsel.';

  @override
  String get settingsNotifyVoicemail => 'Pesan suara';

  @override
  String get settingsOpenPhoneSettings => 'Buka pengaturan ponsel';

  @override
  String get settingsPermissionDefault => 'Belum diminta';

  @override
  String get settingsPermissionDenied => 'Diblokir';

  @override
  String get settingsPermissionGranted => 'Diizinkan';

  @override
  String get settingsPhoneCallList => 'Tampilkan panggilan di daftar panggilan ponsel';

  @override
  String get settingsPhoneSystemActive => 'Papan tombol menelepon dari sini';

  @override
  String get settingsPhoneSystemName => 'Nama di ponsel ini';

  @override
  String get settingsPhoneSystemRename => 'Ubah nama';

  @override
  String get settingsPhoneSystemRenameTitle => 'Ubah nama sistem telepon';

  @override
  String get settingsPlayTone => 'Putar nada dering';

  @override
  String get settingsRemove => 'Hapus dari telepon ini';

  @override
  String get settingsRemoveEmergency => 'Panggilan darurat sedang berlangsung. Tutup telepon dulu.';

  @override
  String get settingsRemoveText =>
      'Aplikasi keluar dan melupakan sistem telepon ini. Anda dapat menambahkannya lagi nanti.';

  @override
  String settingsRemoveTitle(String name) {
    return 'Hapus $name?';
  }

  @override
  String get settingsRingTone => 'Nada dering';

  @override
  String get settingsRingToneSystem => 'Default ponsel';

  @override
  String get settingsRouteBluetooth => 'Bluetooth atau headset';

  @override
  String get settingsRouteEarpiece => 'Ponsel';

  @override
  String get settingsRouteSpeaker => 'Speaker';

  @override
  String get settingsRunSetup => 'Jalankan penyiapan lagi';

  @override
  String get settingsSameAsPhone => 'Sama seperti telepon';

  @override
  String get settingsSecurity => 'Keamanan';

  @override
  String settingsServerVersion(String name, String version) {
    return '$name: server $version';
  }

  @override
  String settingsServerVersionUnknown(String name) {
    return '$name: versi tidak tersedia';
  }

  @override
  String get settingsSessionsAndDevices => 'Sesi dan perangkat';

  @override
  String get settingsSessionsThisPhone => 'Ponsel ini';

  @override
  String get settingsSignInAgain => 'Masuk lagi';

  @override
  String get settingsSignOutAfterCall => 'Keluar setelah panggilan berakhir.';

  @override
  String get settingsSignOutNotDeleted =>
      'Sudah keluar. Info masuk yang tersimpan belum bisa dihapus dari perangkat ini. NeoPBX akan mencoba lagi.';

  @override
  String get settingsSignOutPhone => 'Keluar dari ponsel ini';

  @override
  String settingsSignOutPhoneConfirm(String name) {
    return 'Anda tidak akan menerima panggilan dari $name di ponsel ini hingga masuk kembali.';
  }

  @override
  String get settingsSmartPaste => 'Tempel cerdas';

  @override
  String get settingsSmartPasteHint => 'Tawarkan untuk memanggil atau menempel saat papan klip berisi nomor telepon.';

  @override
  String get settingsStaySignedIn => 'Tetap masuk';

  @override
  String get settingsStopTest => 'Berhenti';

  @override
  String get settingsTestMic => 'Uji mikrofon';

  @override
  String get settingsTestSpeaker => 'Putar nada uji';

  @override
  String get settingsTitle => 'Pengaturan';

  @override
  String get settingsToneBright => 'Cerah';

  @override
  String get settingsToneChord => 'Akor';

  @override
  String get settingsToneClassic => 'Klasik';

  @override
  String get settingsToneSoft => 'Lembut';

  @override
  String settingsVersion(String version) {
    return 'Versi $version';
  }

  @override
  String get settingsVibration => 'Getar';

  @override
  String get setupAudioText => 'Ucapkan sesuatu. Batang bergerak saat mikrofon mendengar Anda.';

  @override
  String get setupAudioTitle => 'Uji audio Anda';

  @override
  String get setupMicAllow => 'Izinkan mikrofon';

  @override
  String get setupMicAllowed => 'Mikrofon diizinkan.';

  @override
  String get setupMicText =>
      'NeoPBX memerlukan mikrofon untuk melakukan dan menerima panggilan. Audio hanya dikirim saat panggilan berlangsung.';

  @override
  String get setupNotificationsAllowed => 'Notifikasi diizinkan.';

  @override
  String get setupNotificationsText =>
      'NeoPBX menggunakan notifikasi untuk memberi tahu panggilan masuk, pesan, dan pesan suara.';

  @override
  String get setupPlayTestSound => 'Putar suara uji';

  @override
  String get setupSkip => 'Lewati';

  @override
  String get setupStart => 'Mulai';

  @override
  String setupStep(String current, String total) {
    return 'Langkah $current dari $total';
  }

  @override
  String get setupSystemText =>
      'Panggilan dari papan tombol melalui sistem telepon ini. Anda dapat menambahkan yang lain nanti di Pengaturan.';

  @override
  String get setupSystemTitle => 'Pilih sistem telepon Anda';

  @override
  String get signIn => 'Masuk';

  @override
  String get signInAddressNotAllowed => 'Sistem telepon ini tidak dapat dijangkau dari alamat Anda.';

  @override
  String get signInCode => 'Kode';

  @override
  String get signInCodeText =>
      'Buka aplikasi autentikator dan masukkan enam angka yang ditampilkannya untuk sistem telepon ini.';

  @override
  String get signInCodeTitle => 'Masukkan kode';

  @override
  String get signInEnrolAccountNote =>
      'Pastikan Anda memercayai sistem telepon ini sebelum melanjutkan. Ponsel ini akan masuk ke akun yang membuat kode tersebut.';

  @override
  String get signInEnrolCameraDenied =>
      'Izinkan akses kamera di pengaturan ponsel untuk memindai kode QR, atau impor file pengaturan sebagai gantinya.';

  @override
  String get signInEnrolCameraUnavailable =>
      'Tidak ada kamera di perangkat ini. Impor file pengaturan sebagai gantinya.';

  @override
  String get signInEnrolConfirm => 'Masuk ke sistem telepon ini';

  @override
  String get signInEnrolExpired =>
      'Kode pengaturan ini telah kedaluwarsa atau sudah digunakan. Buat yang baru di konsol web lalu coba lagi.';

  @override
  String get signInEnrolInvalid => 'Kode atau file pengaturan tersebut tidak valid.';

  @override
  String signInEnrolReplaceNote(String account) {
    return 'Ponsel ini sudah memiliki $account pada sistem telepon ini. Melanjutkan akan menggantikan sesi masuk itu.';
  }

  @override
  String signInEnrolServer(String host) {
    return 'Sistem telepon: $host';
  }

  @override
  String get signInEnrolTitle => 'Konfirmasi pengaturan';

  @override
  String get signInErrorUnknown => 'Terjadi kesalahan. Coba lagi.';

  @override
  String get signInImportFile => 'Impor file pengaturan';

  @override
  String signInInviteAccount(String name, String username) {
    return 'Akun: $name ($username)';
  }

  @override
  String get signInInviteInvalid => 'Kode ini tidak berfungsi. Minta kode baru kepada orang yang memberikannya.';

  @override
  String get signInInviteNeedsBrowser =>
      'Sistem telepon ini memerlukan faktor kedua yang tidak dapat disiapkan aplikasi ini. Buka tautan di browser untuk memilih kata sandi, lalu masuk di sini.';

  @override
  String get signInInviteNote =>
      'Lanjutkan hanya jika ini Anda dan Anda memercayai sistem telepon ini. Berikutnya Anda memilih cara masuk.';

  @override
  String get signInInviteTitle => 'Undangan Anda';

  @override
  String get signInMustEnrol =>
      'Sistem telepon Anda meminta faktor kedua lebih dulu. Siapkan di konsol web, lalu masuk di sini.';

  @override
  String get signInNoKeyring =>
      'Komputer ini tidak punya keyring untuk menyimpan proses masuk Anda dengan aman. Siapkan GNOME Keyring atau KWallet, lalu coba lagi.';

  @override
  String get signInNoMethods => 'Sistem telepon ini tidak menyediakan cara masuk untuk aplikasi ini.';

  @override
  String get signInOtherAddress => 'Gunakan alamat lain';

  @override
  String get signInPasskey => 'Masuk dengan kunci sandi';

  @override
  String get signInPasskeyFailed => 'Masuk dengan kunci sandi tidak berhasil.';

  @override
  String get signInPasskeyNone => 'Tidak ada kunci sandi untuk sistem telepon ini di ponsel ini.';

  @override
  String signInPresetServer(String host) {
    return 'Administrator Anda menetapkan server ini: $host';
  }

  @override
  String signInProvider(String name) {
    return 'Masuk dengan $name';
  }

  @override
  String signInProviderFailed(String name) {
    return 'Proses masuk melalui $name tidak selesai.';
  }

  @override
  String signInProviderUnsupported(String name) {
    return 'Sistem telepon ini belum dapat memasukkan aplikasi melalui $name. Masuk dengan kata sandi Anda, atau tanyakan administrator.';
  }

  @override
  String get signInRecoverySaved => 'Sudah saya simpan';

  @override
  String get signInRecoveryText =>
      'Setiap kode membuat Anda masuk sekali jika ponsel ini hilang. Simpan di tempat aman. Anda hanya melihatnya sekarang.';

  @override
  String get signInRecoveryTitle => 'Simpan kode pemulihan Anda';

  @override
  String get signInScanQr => 'Pindai kode QR';

  @override
  String get signInSessionAfterCall => 'Sesi Anda berakhir. Masuk lagi setelah panggilan ini.';

  @override
  String get signInSessionEnded => 'Sesi Anda berakhir di server, sehingga Anda perlu masuk lagi.';

  @override
  String get signInSessionMigrated => 'Aplikasi ini memperbarui cara masuk, sehingga Anda perlu masuk lagi.';

  @override
  String get signInSessionNotSaved =>
      'Masuk yang baru tidak dapat disimpan di perangkat ini. Buka kunci perangkat atau gantungan kuncinya, periksa penyimpanannya, lalu masuk lagi.';

  @override
  String get signInSessionReused =>
      'Salinan lama dari masuk ini digunakan, jadi masuk ini diakhiri demi keamanan. Masuk lagi, lalu periksa Sesi untuk perangkat yang tidak Anda kenal.';

  @override
  String get signInSessionUnknown => 'Sistem telepon ini tidak lagi mengenali masuk ini. Masuk lagi.';

  @override
  String get signInSetupNewPassword => 'Kata sandi baru';

  @override
  String get signInSetupPasskey => 'Gunakan passkey di ponsel ini';

  @override
  String get signInSetupPasswordMismatch => 'Kedua kata sandi berbeda.';

  @override
  String get signInSetupRepeatPassword => 'Ulangi kata sandi';

  @override
  String get signInSetupSavePassword => 'Simpan kata sandi';

  @override
  String get signInSetupText =>
      'Mulai sekarang Anda masuk dengan ini. Tidak ada orang lain yang mengetahuinya, administrator Anda juga tidak.';

  @override
  String get signInSetupTitle => 'Pilih cara Anda masuk';

  @override
  String signInTitle(String name) {
    return 'Masuk ke $name';
  }

  @override
  String get signInUseAppCode => 'Gunakan kode dari aplikasi';

  @override
  String get signInUseRecovery => 'Gunakan kode pemulihan';

  @override
  String get signOut => 'Keluar';

  @override
  String get speaker => 'Speaker';

  @override
  String get speechMakeTranscript => 'Transkripsikan';

  @override
  String get speechMakeTranscriptAgain => 'Transkripsikan lagi';

  @override
  String get speechSummaryPending => 'Ringkasan sedang ditulis.';

  @override
  String get speechSummaryTitle => 'Ringkasan';

  @override
  String speechTranscriptFailed(String reason) {
    return 'Tidak ada transkrip: $reason';
  }

  @override
  String get speechTranscriptPending => 'Transkrip sedang dibuat.';

  @override
  String get speechTranscriptSilent => 'Tidak ada yang berbicara di dalamnya.';

  @override
  String get speechTranscriptTitle => 'Transkrip';

  @override
  String get statusActive => 'Aktif';

  @override
  String get statusAvailable => 'Tersedia';

  @override
  String get statusAvailableDetail => 'Panggilan berdering di semua perangkat Anda';

  @override
  String get statusAway => 'Tidak di tempat';

  @override
  String get statusAwayDetail => 'Panggilan tetap berdering, tim melihat Anda sedang pergi';

  @override
  String statusChange(String status) {
    return 'Status Anda: $status. Ubah status';
  }

  @override
  String get statusClear => 'Hapus status';

  @override
  String get statusCustomTime => 'Pilih waktu';

  @override
  String get statusDnd => 'Jangan ganggu';

  @override
  String get statusDndDetail => 'Panggilan masuk ke pesan suara';

  @override
  String get statusDuration1h => '1 jam';

  @override
  String get statusDuration2h => '2 jam';

  @override
  String get statusDuration30m => '30 menit';

  @override
  String get statusDuration4h => '4 jam';

  @override
  String get statusDuration8h => '8 jam';

  @override
  String get statusNoRingDetail => 'Panggilan tidak berdering di perangkat Anda';

  @override
  String get statusRevertTo => 'Lalu kembali ke';

  @override
  String get statusSave => 'Simpan';

  @override
  String get statusTitle => 'Status Anda';

  @override
  String statusUntilShort(String time) {
    return 'hingga $time';
  }

  @override
  String get stayChannel => 'Koneksi';

  @override
  String get stayConnecting => 'Menghubungkan';

  @override
  String stayMissed(String time) {
    return 'NeoPBX dihentikan. Panggilan tidak berdering sejak $time.';
  }

  @override
  String get stayOffline => 'Panggilan tidak berdering sekarang';

  @override
  String get stayOpenAgain => 'Buka NeoPBX untuk terhubung lagi.';

  @override
  String get stayReady => 'Siap menerima panggilan';

  @override
  String get staySetting => 'Tetap terhubung untuk panggilan';

  @override
  String get staySettingText =>
      'Aplikasi ini tidak punya layanan push, jadi tetap terhubung agar berdering saat ditutup. Ini memakai baterai.';

  @override
  String staySystemsAway(String names) {
    return 'Tidak terhubung ke $names';
  }

  @override
  String get stepUpCode => 'Kode dari aplikasi kamu';

  @override
  String get stepUpCodeHint => 'Atau salah satu kode pemulihan kamu.';

  @override
  String get stepUpCodeRequired => 'Masukkan kode.';

  @override
  String get stepUpConfirm => 'Konfirmasi';

  @override
  String get stepUpFailed => 'Kata sandi atau kode salah.';

  @override
  String get stepUpMessage => 'Perubahan ini memerlukan kata sandi kamu lagi.';

  @override
  String get stepUpPasskey => 'Pakai kunci sandi';

  @override
  String get stepUpPasskeyFailed => 'Tidak berhasil. Kunci keamanan tanpa PIN juga memerlukan kata sandi Anda.';

  @override
  String get stepUpPassword => 'Kata sandi kamu';

  @override
  String get stepUpPasswordRequired => 'Masukkan kata sandi kamu.';

  @override
  String stepUpProvider(String name) {
    return 'Konfirmasikan di $name bahwa ini kamu. Ini terbuka di browsermu, lalu kamu kembali ke aplikasi.';
  }

  @override
  String get stepUpProviderContinue => 'Lanjutkan';

  @override
  String stepUpProviderNoBrowser(String name) {
    return 'Tidak ada browser di perangkat ini yang dapat membuka $name. Pasang atau aktifkan browser, lalu coba lagi.';
  }

  @override
  String stepUpProviderNoSignInTime(String name) {
    return '$name mengonfirmasi bahwa ini kamu, tetapi tidak menyebutkan kapan kamu masuk, jadi NeoPBX tidak bisa menerimanya. Administrator harus membuat $name mengirim waktu masuk.';
  }

  @override
  String stepUpProviderNotAgain(String name) {
    return '$name tidak memintamu masuk lagi, jadi tidak bisa memastikan bahwa ini kamu. Keluar dari $name, masuk lagi di sana, lalu coba sekali lagi.';
  }

  @override
  String stepUpProviderOtherPerson(String name) {
    return 'Kamu masuk ke $name sebagai orang lain. Masuk di sana dengan akunmu sendiri, lalu coba lagi.';
  }

  @override
  String stepUpProviderRefused(String name) {
    return '$name tidak mengonfirmasi bahwa ini kamu. Proses masuk di sana dibatalkan atau ditolak.';
  }

  @override
  String get stepUpProviderSignedOut =>
      'Kamu keluar dari akun sementara itu. Masuk lagi dan lakukan perubahannya sekali lagi.';

  @override
  String get stepUpProviderTooLate => 'Konfirmasi terlalu lama. Coba lagi.';

  @override
  String stepUpProviderUnavailable(String name) {
    return '$name tidak dapat dihubungi saat ini. Coba lagi sebentar lagi.';
  }

  @override
  String get stepUpTitle => 'Pastikan ini kamu';

  @override
  String get stop => 'Berhenti';

  @override
  String get systemsAdd => 'Tambahkan sistem telepon';

  @override
  String systemsDetail(String name, String number) {
    return '$name, ekstensi $number';
  }

  @override
  String get systemsHeading => 'Sistem telepon';

  @override
  String get systemsSignedOut => 'Sudah keluar';

  @override
  String get systemsTitle => 'Sistem telepon';

  @override
  String get tabsChat => 'Obrolan';

  @override
  String get tabsContacts => 'Kontak';

  @override
  String get tabsFax => 'Faks';

  @override
  String get tabsRecent => 'Terbaru';

  @override
  String tabsRecentCount(String count) {
    return 'Terbaru ($count)';
  }

  @override
  String tabsRecentMissedLabel(String count) {
    return 'Terbaru, $count tak terjawab';
  }

  @override
  String get tabsTeam => 'Tim';

  @override
  String get tabsVoicemail => 'Pesan suara';

  @override
  String get teamAllDepartments => 'Semua departemen';

  @override
  String get teamChatAction => 'Obrolan';

  @override
  String get teamDepartment => 'Departemen';

  @override
  String get teamEmptyText => 'Rekan Anda dan status mereka muncul di sini.';

  @override
  String get teamEmptyTitle => 'Tidak ada rekan untuk ditampilkan';

  @override
  String get teamEveryone => 'Semua orang';

  @override
  String teamExtensionLine(String number) {
    return 'Ekstensi $number';
  }

  @override
  String get teamFavourite => 'Favorit';

  @override
  String get teamFavouriteFailed => 'Tidak dapat menyimpan favorit. Coba lagi.';

  @override
  String get teamFavourites => 'Favorit';

  @override
  String get teamFavouritesOnly => 'Tampilkan favorit saja';

  @override
  String get teamLoadFailed => 'Rekan kerja tidak dapat dimuat.';

  @override
  String get teamNobodyMatches => 'Tidak ada anggota tim yang cocok.';

  @override
  String get teamNumbers => 'Nomor';

  @override
  String get teamPresenceOffline => 'Luring';

  @override
  String get teamPresenceOnCall => 'Sedang menelepon';

  @override
  String get teamPresenceOnHold => 'Ditahan';

  @override
  String get teamPresenceRinging => 'Berdering';

  @override
  String get teamQueueBreak => 'Sedang istirahat';

  @override
  String teamQueueNoneWaiting(String state) {
    return '$state, tidak ada yang menunggu';
  }

  @override
  String teamQueueWaiting(String count, String state) {
    return '$state, $count menunggu';
  }

  @override
  String get teamSearch => 'Cari tim';

  @override
  String get teamStatusCustom1 => 'Makan siang';

  @override
  String get teamStatusCustom2 => 'Perjalanan dinas';

  @override
  String get teamStatusNote => 'Status';

  @override
  String get themeDark => 'Gelap';

  @override
  String get themeLight => 'Terang';

  @override
  String get today => 'Hari ini';

  @override
  String get undo => 'Urungkan';

  @override
  String get updateAllow => 'Android bertanya sekali apakah NeoPBX boleh memasang pembaruannya sendiri.';

  @override
  String get updateAllowButton => 'Izinkan';

  @override
  String get updateBlocked => 'Ponsel ini tidak mengizinkan pembaruan. Tanyakan administratormu.';

  @override
  String get updateBusy => 'Tidak saat ada panggilan atau faks sedang dikirim. Coba lagi setelahnya.';

  @override
  String get updateByAdmin => 'Administratormu memperbarui aplikasi ini.';

  @override
  String updateDeveloper(String version) {
    return 'Android tidak menerima versi $version: Google belum mengenal pengembangnya. Opsi developer di ponsel dapat mengizinkan aplikasi seperti ini.';
  }

  @override
  String get updateInstall => 'Perbarui';

  @override
  String get updateInstallText =>
      'NeoPBX tertutup sebentar. Panggilan berdering lagi segera setelahnya, juga sebelum kamu membukanya.';

  @override
  String get updateLook => 'Cari pembaruan';

  @override
  String get updateLooking => 'Mencari pembaruan…';

  @override
  String get updateNetwork => 'Android tidak dapat memeriksa pembaruan. Hubungkan ponsel ke internet dan coba lagi.';

  @override
  String get updateNoPackage => 'Versi baru tidak memiliki paket untuk perangkat ini.';

  @override
  String get updateNoSpace => 'Ruang di ponsel ini tidak cukup untuk pembaruan.';

  @override
  String get updateOtherApp => 'Aplikasi yang memasang NeoPBX juga memperbaruinya.';

  @override
  String get updateOwnBuild => 'Salinan ini bukan buatan NeoPBX, jadi tidak menerima pembaruan darinya.';

  @override
  String updateReady(String version) {
    return 'Versi $version siap.';
  }

  @override
  String get updateTitle => 'Pembaruan';

  @override
  String get updateUpToDate => 'NeoPBX sudah terbaru.';

  @override
  String updateWaitsWifi(String version) {
    return 'Versi $version sudah keluar. Versi ini diunduh begitu ponsel memakai Wi-Fi.';
  }

  @override
  String get updateWifiOnly => 'Unduh hanya lewat Wi-Fi';

  @override
  String get username => 'Nama pengguna';

  @override
  String get voicemailAccessDenied => 'Anda tidak memiliki izin untuk melihat atau mengubah kotak pesan ini.';

  @override
  String get voicemailActionFailed => 'Itu tidak berhasil. Coba lagi.';

  @override
  String get voicemailActiveGreeting => 'Salam aktif';

  @override
  String get voicemailAudioFailed => 'Rekaman tidak dapat diputar. Coba lagi.';

  @override
  String get voicemailAudioOutput => 'Keluaran audio';

  @override
  String voicemailAudioOutputCurrent(String output) {
    return 'Keluaran audio: $output';
  }

  @override
  String get voicemailBluetooth => 'Bluetooth';

  @override
  String get voicemailBoxOff => 'Mati: penelepon tidak dapat meninggalkan pesan';

  @override
  String get voicemailBoxPicker => 'Kotak pesan suara';

  @override
  String get voicemailCallBack => 'Telepon balik';

  @override
  String get voicemailChatUnavailable => 'Tidak dapat membuka obrolan dengan rekan kerja ini.';

  @override
  String get voicemailColCaller => 'Penelepon';

  @override
  String get voicemailColLength => 'Durasi';

  @override
  String get voicemailColReceived => 'Diterima';

  @override
  String get voicemailDelete => 'Hapus pesan';

  @override
  String get voicemailDeletedDone => 'Pesan telah dihapus.';

  @override
  String get voicemailDeliveryAttach => 'Email dengan rekaman';

  @override
  String get voicemailDeliveryAttachDelete => 'Email dengan rekaman, lalu hapus rekamannya';

  @override
  String get voicemailDeliveryNone => 'Tanpa email';

  @override
  String get voicemailDeliveryNotify => 'Email dengan tautan';

  @override
  String get voicemailEarpiece => 'Lubang suara';

  @override
  String get voicemailEmptyFiltered => 'Tidak ada pesan yang cocok dengan filter.';

  @override
  String get voicemailEmptyText => 'Pesan untuk Anda dan kotak suara yang boleh Anda dengar muncul di sini.';

  @override
  String get voicemailEmptyTitle => 'Tidak ada pesan';

  @override
  String get voicemailFilterAll => 'Semua';

  @override
  String get voicemailFilterHeard => 'Sudah didengar';

  @override
  String get voicemailFilterNew => 'Baru';

  @override
  String get voicemailForward => 'Teruskan';

  @override
  String get voicemailForwardHint => 'Kotak tujuan mendapat salinan; kotak ini tetap menyimpan pesan.';

  @override
  String get voicemailForwardPick => 'Pilih kotak pesan suara';

  @override
  String get voicemailForwardTitle => 'Teruskan pesan';

  @override
  String voicemailForwardedDone(String box) {
    return 'Salinan telah dikirim ke $box.';
  }

  @override
  String get voicemailGreetingBusy => 'Sedang menelepon';

  @override
  String get voicemailGreetingBusyHint => 'Diputar saat kamu sedang dalam panggilan lain.';

  @override
  String get voicemailGreetingByPhone => 'Direkam lewat telepon';

  @override
  String get voicemailGreetingDefault => 'Pengumuman default';

  @override
  String get voicemailGreetingDelete => 'Hapus salam';

  @override
  String voicemailGreetingDeleteConfirm(String greeting) {
    return 'Hapus salam $greeting? Pengumuman default akan diputar lagi.';
  }

  @override
  String get voicemailGreetingDeleteTitle => 'Hapus salam ini?';

  @override
  String voicemailGreetingDeleted(String greeting) {
    return 'Salam $greeting telah dihapus.';
  }

  @override
  String get voicemailGreetingName => 'Namamu';

  @override
  String get voicemailGreetingNameHint => 'Diucapkan dalam pengumuman default sebagai ganti nomor.';

  @override
  String get voicemailGreetingRecordedState => 'Direkam';

  @override
  String get voicemailGreetingTemporary => 'Sementara';

  @override
  String get voicemailGreetingTemporaryHint =>
      'Diputar sebagai ganti yang lain selama dinyalakan, misalnya saat liburan.';

  @override
  String get voicemailGreetingUnavailable => 'Tidak tersedia';

  @override
  String get voicemailGreetingUnavailableHint =>
      'Diputar saat tidak ada yang mengangkat atau tidak ada telepon yang online.';

  @override
  String voicemailGreetingUploaded(String greeting) {
    return 'Salam $greeting telah disimpan.';
  }

  @override
  String get voicemailGreetingUploadedState => 'Diunggah';

  @override
  String get voicemailGreetingsFailed => 'Salam tidak dapat dimuat.';

  @override
  String get voicemailGroupAdmin => 'Kotak pesan suara';

  @override
  String get voicemailGroupMenu => 'Menu akses';

  @override
  String get voicemailGroupMenuDesc =>
      'Tekan *97 di telepon, atau telepon dari luar lalu masukkan kotak pesan suara dan PIN-nya.';

  @override
  String get voicemailGroupTemporary => 'Salam sementara';

  @override
  String get voicemailHeadphones => 'Headphone';

  @override
  String get voicemailLanguageDe => 'Jerman';

  @override
  String get voicemailLanguageDefault => 'Seperti departemen';

  @override
  String get voicemailLanguageEn => 'Inggris';

  @override
  String get voicemailListFailed => 'Pesan tidak dapat dimuat.';

  @override
  String get voicemailListen => 'Dengarkan';

  @override
  String get voicemailLoadFailed => 'Kotak pesan suaramu tidak dapat dimuat.';

  @override
  String get voicemailLoadMore => 'Tampilkan lebih banyak';

  @override
  String get voicemailLockedUntil => 'Terkunci karena PIN salah hingga';

  @override
  String get voicemailMailAddressInvalid => 'Masukkan alamat email yang valid atau biarkan kosong.';

  @override
  String get voicemailMarkHeard => 'Tandai sudah didengar';

  @override
  String get voicemailMarkNew => 'Tandai sebagai baru';

  @override
  String get voicemailMicDeniedText =>
      'NeoPBX memerlukan mikrofon untuk merekam salam. Aktifkan Mikrofon untuk NeoPBX di pengaturan ponsel, lalu coba lagi.';

  @override
  String voicemailNewCount(String count) {
    return '$count baru';
  }

  @override
  String get voicemailNoBox => 'Akunmu tidak punya ekstensi, jadi tidak punya kotak pesan suara.';

  @override
  String get voicemailNoForwardTargets => 'Tidak ada kotak pesan lain yang tersedia untuk meneruskan.';

  @override
  String get voicemailPause => 'Jeda';

  @override
  String get voicemailPinAgain => 'PIN yang sama sekali lagi';

  @override
  String get voicemailPinChange => 'Ubah PIN…';

  @override
  String get voicemailPinChoose => 'Pilih PIN…';

  @override
  String get voicemailPinInvalid => 'Masukkan 4 hingga 12 digit.';

  @override
  String get voicemailPinMismatch => 'Kedua PIN tidak sama.';

  @override
  String get voicemailPinNew => 'PIN baru';

  @override
  String get voicemailPinRules =>
      'Hanya angka, minimal empat. Angka berulang, urutan seperti 1234, dan nomor ekstensi ditolak.';

  @override
  String get voicemailPinSave => 'Simpan PIN';

  @override
  String get voicemailPinSaved => 'PIN telah disimpan.';

  @override
  String get voicemailPinSetHelp => 'Kotak pesan suara ini punya PIN.';

  @override
  String get voicemailPinUnsetHelp => 'Tanpa PIN, kotak pesan suara hanya terbuka dari teleponnya sendiri.';

  @override
  String get voicemailPlay => 'Putar';

  @override
  String voicemailPlaybackSpeed(String speed) {
    return 'Kecepatan pemutaran: $speed';
  }

  @override
  String get voicemailRecordAgain => 'Rekam lagi';

  @override
  String voicemailRecordGreeting(String greeting) {
    return 'Rekam $greeting';
  }

  @override
  String get voicemailRecording => 'Merekam';

  @override
  String get voicemailScrubPosition => 'Posisi dalam pesan';

  @override
  String get voicemailSelectMessage => 'Pilih pesan untuk mendengarkan dan membaca transkripnya.';

  @override
  String get voicemailSetDelivery => 'Email tentang pesan baru';

  @override
  String get voicemailSetDeliveryHelp => 'Dikirim ke alamat di bawah, atau ke alamat akun.';

  @override
  String get voicemailSetEnabled => 'Penelepon dapat meninggalkan pesan';

  @override
  String get voicemailSetEnabledHelp => 'Mati: tidak ada yang mencapai kotak pesan suara dan lampu pesan tetap padam.';

  @override
  String get voicemailSetLanguage => 'Bahasa pengumuman';

  @override
  String get voicemailSetLanguageHelp => 'Yang didengar penelepon dan menu akses.';

  @override
  String get voicemailSetLocked => 'Penguncian';

  @override
  String get voicemailSetMailAddress => 'Alamat email';

  @override
  String get voicemailSetMailAddressHelp => 'Kosong: alamat akunmu.';

  @override
  String get voicemailSetPin => 'PIN';

  @override
  String get voicemailSetPlayCallerId => 'Sebutkan siapa yang menelepon sebelum pesan';

  @override
  String get voicemailSetPlayReceivedAt => 'Sebutkan kapan pesan masuk';

  @override
  String get voicemailSetSkipPin => 'Tanpa PIN dari teleponku sendiri';

  @override
  String get voicemailSetSkipPinHelp => '*97 di salah satu perangkatmu langsung membuka kotak pesan suara.';

  @override
  String get voicemailSetTakeUnanswered => 'Terima panggilan yang tidak dijawab';

  @override
  String get voicemailSetTakeUnansweredHelp =>
      'Jika tidak ada aturan penerusan yang mengambil panggilan yang tidak dijawab, sibuk, atau tidak menemukan telepon, panggilan berakhir di sini.';

  @override
  String get voicemailSetTemporary => 'Putar salam sementara';

  @override
  String get voicemailSetTemporaryHelp => 'Penelepon mendengarnya sebagai ganti salam lain.';

  @override
  String get voicemailSetTemporaryMissing => 'Rekam atau unggah salam sementara terlebih dahulu.';

  @override
  String get voicemailSettingsChangedMeanwhile =>
      'Pengaturan kotak pesan telah diubah sementara itu. Kini ditampilkan keadaan terbaru; lakukan perubahan Anda lagi.';

  @override
  String get voicemailSettingsSaved => 'Pengaturan kotak pesan disimpan.';

  @override
  String get voicemailStateHeard => 'Sudah didengar';

  @override
  String get voicemailStateNew => 'Baru';

  @override
  String get voicemailTabGreetings => 'Salam';

  @override
  String voicemailTabNewLabel(String count) {
    return 'Pesan suara, $count baru';
  }

  @override
  String get voicemailTabSettings => 'Pengaturan';

  @override
  String get voicemailUnknownCaller => 'Penelepon tidak dikenal';

  @override
  String get voicemailUnlock => 'Akhiri penguncian';

  @override
  String get voicemailUnlocked => 'Penguncian telah berakhir.';

  @override
  String get yesterday => 'Kemarin';
}
