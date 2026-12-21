/**
 * "Loading the console" in every language the console ships: the screen
 * reader hears it while the console starts, before its strings have
 * loaded (#635). The language is the one saved in this browser, else the
 * browser's own. tests/unit/i18n-loading.test.ts keeps the texts equal to
 * shell.loading_console in the language files.
 */
export const LOADING_CONSOLE: Readonly<Record<string, string>> = {
	ar: 'جارٍ تحميل وحدة التحكم',
	cs: 'Načítání konzole',
	da: 'Indlæser konsollen',
	de: 'Die Konsole wird geladen',
	en: 'Loading the console',
	es: 'Cargando la consola',
	fi: 'Ladataan konsolia',
	fr: 'Chargement de la console',
	hi: 'कंसोल लोड हो रहा है',
	hu: 'A konzol betöltése',
	id: 'Memuat konsol',
	it: 'Caricamento della console',
	ja: 'コンソールを読み込んでいます',
	ko: '콘솔을 불러오는 중',
	nb: 'Laster inn konsollen',
	nl: 'De console wordt geladen',
	pl: 'Wczytywanie konsoli',
	pt: 'A carregar a consola',
	ro: 'Se încarcă consola',
	sv: 'Läser in konsolen',
	th: 'กำลังโหลดคอนโซล',
	tr: 'Konsol yükleniyor',
	uk: 'Завантаження консолі',
	vi: 'Đang tải bảng điều khiển',
	'zh-TW': '正在載入主控台',
	zh: '正在加载控制台'
};

/**
 * shell.rate_limited in every language: the server refused the start for
 * its rate limit (429), and its strings may be refused too (#802). The
 * same test keeps these equal to the language files.
 */
export const RATE_LIMITED: Readonly<Record<string, string>> = {
	ar: 'يرفض الخادم الطلبات لحظة: وصل منه عدد كبير جدًا من حسابك. المحاولة التالية بعد {seconds} ث.',
	cs: 'Server na chvíli odmítá požadavky: z tvého účtu jich přišlo příliš mnoho. Další pokus za {seconds} s.',
	da: 'Serveren afviser forespørgsler et øjeblik: der kom for mange fra din konto. Næste forsøg om {seconds} s.',
	de: 'Der Server lehnt Anfragen kurz ab: Von deinem Konto kamen zu viele. Nächster Versuch in {seconds} s.',
	en: 'The server refuses requests for a moment: too many came from your account. Next try in {seconds} s.',
	es: 'El servidor rechaza solicitudes por un momento: llegaron demasiadas desde tu cuenta. Próximo intento en {seconds} s.',
	fi: 'Palvelin hylkää pyyntöjä hetken: tililtäsi tuli liian monta. Seuraava yritys {seconds} s kuluttua.',
	fr: 'Le serveur refuse les requêtes un moment : trop sont venues de votre compte. Prochain essai dans {seconds} s.',
	hi: 'सर्वर कुछ देर के लिए अनुरोध अस्वीकार कर रहा है: आपके खाते से बहुत अधिक आए। अगला प्रयास {seconds} से. में।',
	hu: 'A szerver egy ideig elutasítja a kéréseket: túl sok érkezett a fiókodból. Következő próba {seconds} mp múlva.',
	id: 'Server menolak permintaan sebentar: terlalu banyak datang dari akun Anda. Coba lagi dalam {seconds} dtk.',
	it: 'Il server rifiuta le richieste per un momento: dal tuo account ne sono arrivate troppe. Prossimo tentativo tra {seconds} s.',
	ja: 'サーバーがしばらくリクエストを拒否しています。あなたのアカウントからのリクエストが多すぎました。{seconds} 秒後にもう一度試します。',
	ko: '서버가 잠시 요청을 거부하고 있습니다. 계정에서 요청이 너무 많이 왔습니다. {seconds}초 후 다시 시도합니다.',
	nb: 'Serveren avviser forespørsler en liten stund: det kom for mange fra kontoen din. Neste forsøk om {seconds} s.',
	nl: 'De server weigert even verzoeken: er kwamen er te veel van je account. Volgende poging over {seconds} s.',
	pl: 'Serwer chwilowo odrzuca żądania: z twojego konta przyszło ich za dużo. Kolejna próba za {seconds} s.',
	pt: 'O servidor recusa pedidos por um momento: chegaram demasiados da sua conta. Nova tentativa dentro de {seconds} s.',
	ro: 'Serverul refuză cererile pentru moment: au venit prea multe din contul tău. Următoarea încercare în {seconds} s.',
	sv: 'Servern avvisar förfrågningar en stund: det kom för många från ditt konto. Nästa försök om {seconds} s.',
	th: 'เซิร์ฟเวอร์ปฏิเสธคำขอชั่วครู่ เนื่องจากบัญชีของคุณส่งคำขอมากเกินไป จะลองอีกครั้งใน {seconds} วินาที',
	tr: 'Sunucu istekleri kısa bir süre reddediyor: hesabınızdan çok fazla istek geldi. Sonraki deneme {seconds} sn sonra.',
	uk: 'Сервер на хвилину відхиляє запити: з вашого облікового запису їх надійшло забагато. Наступна спроба через {seconds} с.',
	vi: 'Máy chủ tạm thời từ chối yêu cầu: có quá nhiều yêu cầu từ tài khoản của bạn. Thử lại sau {seconds} giây.',
	'zh-TW': '伺服器暫時拒絕要求：來自你帳戶的要求過多。{seconds} 秒後再次嘗試。',
	zh: '服务器暂时拒绝请求：来自你账户的请求过多。{seconds} 秒后再次尝试。'
};

/**
 * shell.rate_limited_address in every language: the same, for a refusal
 * that counted the requests of the network address (limited_by: address),
 * which other people may share (#893).
 */
export const RATE_LIMITED_ADDRESS: Readonly<Record<string, string>> = {
	ar: 'يرفض الخادم الطلبات لحظة: وصل عدد كبير جدًا من عنوان شبكتك الذي قد يشاركه آخرون. المحاولة التالية بعد {seconds} ث.',
	cs: 'Server na chvíli odmítá požadavky: z tvé síťové adresy, kterou mohou sdílet i jiní, jich přišlo příliš mnoho. Další pokus za {seconds} s.',
	da: 'Serveren afviser forespørgsler et øjeblik: der kom for mange fra din netværksadresse, som andre måske deler. Næste forsøg om {seconds} s.',
	de: 'Der Server lehnt Anfragen kurz ab: Von deiner Netzwerkadresse, die sich andere teilen können, kamen zu viele. Nächster Versuch in {seconds} s.',
	en: 'The server refuses requests for a moment: too many came from your network address, which other people may share. Next try in {seconds} s.',
	es: 'El servidor rechaza solicitudes por un momento: llegaron demasiadas desde tu dirección de red, que otras personas pueden compartir. Próximo intento en {seconds} s.',
	fi: 'Palvelin hylkää pyyntöjä hetken: verkko-osoitteestasi, jota muutkin voivat käyttää, tuli liian monta. Seuraava yritys {seconds} s kuluttua.',
	fr: "Le serveur refuse les requêtes un moment : trop sont venues de votre adresse réseau, que d'autres peuvent partager. Prochain essai dans {seconds} s.",
	hi: 'सर्वर कुछ देर के लिए अनुरोध अस्वीकार कर रहा है: आपके नेटवर्क पते से बहुत अधिक आए, जिसे और लोग भी साझा कर सकते हैं। अगला प्रयास {seconds} से. में।',
	hu: 'A szerver egy ideig elutasítja a kéréseket: túl sok érkezett a hálózati címedről, amelyet mások is használhatnak. Következő próba {seconds} mp múlva.',
	id: 'Server menolak permintaan sebentar: terlalu banyak datang dari alamat jaringan Anda, yang mungkin dipakai bersama orang lain. Coba lagi dalam {seconds} dtk.',
	it: 'Il server rifiuta le richieste per un momento: dal tuo indirizzo di rete, che altri possono condividere, ne sono arrivate troppe. Prossimo tentativo tra {seconds} s.',
	ja: 'サーバーがしばらくリクエストを拒否しています。ほかの人と共有している可能性があるあなたのネットワークアドレスからのリクエストが多すぎました。{seconds} 秒後にもう一度試します。',
	ko: '서버가 잠시 요청을 거부하고 있습니다. 다른 사람과 함께 쓸 수 있는 네트워크 주소에서 요청이 너무 많이 왔습니다. {seconds}초 후 다시 시도합니다.',
	nb: 'Serveren avviser forespørsler en liten stund: det kom for mange fra nettverksadressen din, som andre kan dele. Neste forsøk om {seconds} s.',
	nl: 'De server weigert even verzoeken: er kwamen er te veel van je netwerkadres, dat anderen kunnen delen. Volgende poging over {seconds} s.',
	pl: 'Serwer chwilowo odrzuca żądania: z twojego adresu sieciowego, który mogą współdzielić inni, przyszło ich za dużo. Kolejna próba za {seconds} s.',
	pt: 'O servidor recusa pedidos por um momento: chegaram demasiados do seu endereço de rede, que outros podem partilhar. Nova tentativa dentro de {seconds} s.',
	ro: 'Serverul refuză cererile pentru moment: au venit prea multe de la adresa ta de rețea, pe care o pot folosi și alții. Următoarea încercare în {seconds} s.',
	sv: 'Servern avvisar förfrågningar en stund: det kom för många från din nätverksadress, som andra kan dela. Nästa försök om {seconds} s.',
	th: 'เซิร์ฟเวอร์ปฏิเสธคำขอชั่วครู่ เนื่องจากที่อยู่เครือข่ายของคุณ ซึ่งคนอื่นอาจใช้ร่วมกัน ส่งคำขอมากเกินไป จะลองอีกครั้งใน {seconds} วินาที',
	tr: 'Sunucu istekleri kısa bir süre reddediyor: başkalarının da paylaşabileceği ağ adresinizden çok fazla istek geldi. Sonraki deneme {seconds} sn sonra.',
	uk: 'Сервер на хвилину відхиляє запити: з вашої мережевої адреси, яку можуть ділити й інші, їх надійшло забагато. Наступна спроба через {seconds} с.',
	vi: 'Máy chủ tạm thời từ chối yêu cầu: có quá nhiều yêu cầu từ địa chỉ mạng của bạn, mà người khác có thể dùng chung. Thử lại sau {seconds} giây.',
	'zh-TW': '伺服器暫時拒絕要求：來自你網路位址（其他人也可能共用）的要求過多。{seconds} 秒後再次嘗試。',
	zh: '服务器暂时拒绝请求：来自你网络地址（其他人也可能共用）的请求过多。{seconds} 秒后再次尝试。'
};

/**
 * shell.unreachable in every language: the start got no answer from the
 * server (or a proxy said it is down), so its strings are missing too (#974).
 * The same test keeps these equal to the language files.
 */
export const UNREACHABLE: Readonly<Record<string, string>> = {
	ar: 'تعذّر الوصول إلى الخادم. المحاولة التالية بعد {seconds} ث.',
	cs: 'Server není dostupný. Další pokus za {seconds} s.',
	da: 'Serveren kunne ikke nås. Næste forsøg om {seconds} s.',
	de: 'Der Server ist nicht erreichbar. Nächster Versuch in {seconds} s.',
	en: 'The server cannot be reached. Next try in {seconds} s.',
	es: 'No se pudo conectar con el servidor. Próximo intento en {seconds} s.',
	fi: 'Palvelimeen ei saatu yhteyttä. Seuraava yritys {seconds} s kuluttua.',
	fr: 'Impossible de joindre le serveur. Prochain essai dans {seconds} s.',
	hi: 'सर्वर तक नहीं पहुँच सके। अगला प्रयास {seconds} से. में।',
	hu: 'A szerver nem érhető el. Következő próba {seconds} mp múlva.',
	id: 'Tidak dapat menjangkau server. Coba lagi dalam {seconds} dtk.',
	it: 'Impossibile raggiungere il server. Prossimo tentativo tra {seconds} s.',
	ja: 'サーバーに接続できませんでした。{seconds} 秒後にもう一度試します。',
	ko: '서버에 연결할 수 없습니다. {seconds}초 후 다시 시도합니다.',
	nb: 'Får ikke kontakt med serveren. Neste forsøk om {seconds} s.',
	nl: 'De server is niet bereikbaar. Volgende poging over {seconds} s.',
	pl: 'Nie można połączyć się z serwerem. Kolejna próba za {seconds} s.',
	pt: 'Não foi possível contactar o servidor. Nova tentativa dentro de {seconds} s.',
	ro: 'Serverul nu poate fi accesat. Următoarea încercare în {seconds} s.',
	sv: 'Det gick inte att nå servern. Nästa försök om {seconds} s.',
	th: 'เชื่อมต่อเซิร์ฟเวอร์ไม่ได้ จะลองอีกครั้งใน {seconds} วินาที',
	tr: 'Sunucuya ulaşılamadı. Sonraki deneme {seconds} sn sonra.',
	uk: "Не вдалося зв'язатися із сервером. Наступна спроба через {seconds} с.",
	vi: 'Không kết nối được máy chủ. Thử lại sau {seconds} giây.',
	'zh-TW': '無法連線到伺服器。{seconds} 秒後再次嘗試。',
	zh: '无法连接到服务器。{seconds} 秒后再次尝试。'
};

/** The text in the saved language, else the first of the browser's languages the console has, else English */
export function loadingConsoleText(saved: string | null, browser: readonly string[]): string {
	return pick(LOADING_CONSOLE, saved, browser) ?? 'Loading the console';
}

/**
 * The server refuses the start for a moment, with the seconds to wait, in
 * the language loadingConsoleText picks. byAddress is true when the limit
 * counted a network address, not the person's account.
 */
export function rateLimitedText(
	saved: string | null,
	browser: readonly string[],
	seconds: number,
	byAddress = false
): string {
	return (pick(byAddress ? RATE_LIMITED_ADDRESS : RATE_LIMITED, saved, browser) ?? '').replace(
		'{seconds}',
		String(seconds)
	);
}

/** The server cannot be reached, with the seconds to the next try, in the language loadingConsoleText picks */
export function unreachableText(saved: string | null, browser: readonly string[], seconds: number): string {
	return (pick(UNREACHABLE, saved, browser) ?? '').replace('{seconds}', String(seconds));
}

function pick(
	table: Readonly<Record<string, string>>,
	saved: string | null,
	browser: readonly string[]
): string | null {
	for (const tag of [saved ?? '', ...browser]) {
		const text = textFor(table, tag);
		if (text) return text;
	}
	return table.en ?? null;
}

/** The text of a language tag: zh-TW for traditional Chinese, else the tag or its first part */
function textFor(table: Readonly<Record<string, string>>, tag: string): string | null {
	const t = tag.trim().toLowerCase().replace('_', '-');
	if (!t) return null;
	const codes = /^zh-(tw|hk|mo|hant)/.test(t) ? ['zh-TW'] : [t, t.split('-')[0] ?? t];
	for (const code of codes) if (Object.hasOwn(table, code)) return table[code] ?? null;
	return null;
}
