// @vitest-environment node
/**
 * The help under "New numbers take faxes" names the three costs of a number
 * that listens for fax machines (decision P104) in every language (#1585):
 * the caller pays from the first second, a forward on no answer or a mailbox
 * at the provider never starts, and a freephone number costs every call. A
 * phrase of each cost per language; a text that drops one fails.
 */
import fs from 'node:fs';
import path from 'node:path';
import { expect, test } from 'vitest';

const langDir = path.resolve(import.meta.dirname, '../../../../neopbx-server/console/static/files/lang');

const COSTS: Record<string, [string, string, string]> = {
	ar: ['الثانية الأولى', 'البريد الصوتي لدى مزوّد الخدمة', 'الرقم المجاني'],
	cs: ['první sekundy', 'hlasová schránka u tvého operátora', 'bezplatné číslo'],
	da: ['første sekund', 'telefonsvarer hos din udbyder', 'gratisnummer'],
	de: ['ersten Sekunde', 'Mailbox bei deinem Anbieter', 'kostenlose Rufnummer'],
	en: ['first second', 'mailbox at your provider', 'freephone'],
	es: ['primer segundo', 'buzón de voz de tu operador', 'número gratuito'],
	fi: ['ensimmäisestä sekunnista', 'operaattorisi tälle numerolle', 'maksuton numero'],
	fr: ['première seconde', 'messagerie chez votre opérateur', 'numéro gratuit'],
	hi: ['पहले सेकंड', 'आपके प्रदाता पर इस नंबर', 'टोल-फ़्री नंबर'],
	hu: ['első másodperctől', 'szolgáltatódnál erre a számra', 'ingyenes szám'],
	id: ['detik pertama', 'kotak suara di penyedia Anda', 'nomor bebas pulsa'],
	it: ['primo secondo', 'segreteria del tuo operatore', 'numero verde'],
	ja: ['最初の1秒', '通信事業者でこの番号に設定した', 'フリーダイヤル'],
	ko: ['첫 초부터', '통신사에서 이 번호에 설정한', '수신자 부담 번호'],
	nb: ['første sekund', 'talepostkasse hos leverandøren din', 'gratisnummer'],
	nl: ['eerste seconde', 'voicemail bij je provider', 'gratis nummer'],
	pl: ['pierwszej sekundy', 'poczta głosowa u twojego operatora', 'numer bezpłatny'],
	pt: ['primeiro segundo', 'caixa de correio do seu operador', 'número gratuito'],
	ro: ['prima secundă', 'căsuță vocală la operatorul tău', 'număr gratuit'],
	sv: ['första sekunden', 'röstbrevlåda hos din operatör', 'gratisnummer'],
	th: ['วินาทีแรก', 'ผู้ให้บริการของคุณสำหรับหมายเลขนี้', 'หมายเลขโทรฟรี'],
	tr: ['ilk saniyeden', 'operatörünüzde bu numara için', 'ücretsiz bir numara'],
	uk: ['першої секунди', 'голосова пошта у вашого оператора', 'безкоштовний номер'],
	vi: ['giây đầu tiên', 'hộp thư thoại tại nhà cung cấp của bạn', 'số miễn phí'],
	zh: ['第一秒', '你在运营商处为此号码设置的', '免费电话号码'],
	'zh-TW': ['第一秒', '你在電信業者為此號碼設定的', '免付費號碼']
};

test('every language names the three costs', () => {
	const files = fs.readdirSync(langDir).filter((f) => f.endsWith('.json'));
	expect(files.map((f) => f.replace('.json', '')).sort()).toEqual(Object.keys(COSTS).sort());
	const en = JSON.parse(fs.readFileSync(path.join(langDir, 'en.json'), 'utf8')).settings.fax
		.detect_new_numbers_help;
	for (const f of files) {
		const lang = f.replace('.json', '');
		const text: string = JSON.parse(fs.readFileSync(path.join(langDir, f), 'utf8')).settings.fax
			.detect_new_numbers_help;
		if (lang !== 'en') expect(text, lang).not.toBe(en);
		for (const phrase of COSTS[lang]!) expect(text, `${lang}: ${phrase}`).toContain(phrase);
	}
});
