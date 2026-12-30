/**
 * Finds phone numbers in the text of a web page, conservatively: a link
 * that calls a price, a date or an order number is worse than a number
 * left as text. The country data comes from the server's number plans
 * (neopbx-server/numbering/countries), built into the extension.
 *
 * A run of digits with the characters people write numbers with counts
 * only in one of these forms:
 *
 * - international with a plus: "+49 30 23125000", 8 to 15 digits (E.164);
 * - international with the plan's prefix and at least one separator:
 *   "0049 30 23125000";
 * - national with the plan's national prefix and at least one separator
 *   other than a dot: "030 23125000", "(030) 2312-5000", "030/23125000",
 *   with as many digits after the prefix as the plan allows;
 * - national in a country without a national prefix (Italy, Luxembourg),
 *   with a separator other than a dot and as many digits as the plan
 *   allows: a number that starts with a 0 the plan counts to it or with
 *   one of its mobile ranges ("06 1234 5678", "333 123 4567"), any other
 *   only right after a phone word ("Tél. 4796 1234"). An emergency number
 *   or a help line stays text.
 *
 * It is refused when it holds an emergency number beside another number
 * ("112 / 118"), looks like a date, stands next to a currency, is
 * part of a decimal number or a longer word, holds a range (" - "), or
 * follows a word that names an id (order, invoice, IBAN, customer, ...)
 * without a word that names a phone.
 */

/** What the detection needs of a country's number plan. */
export interface Plan {
	country: string;
	country_code: string;
	international_prefix: string;
	national_prefix: string;
	national_number_min_digits: number;
	national_number_max_digits: number;
	/** Codes that hide the caller's number for one call ("3651" in France) */
	anonymous_prefixes?: readonly string[];
	/** Starts of national numbers that are mobile phones ("3" in Italy) */
	mobile_prefixes?: readonly string[];
	/** Starts no public number has ("0" in Luxembourg) */
	not_public_prefixes?: readonly string[];
	/** The emergency numbers and help lines */
	emergency_and_help?: readonly string[];
}

/** A number found in a text: where it is and what to dial. */
export interface Found {
	start: number;
	end: number;
	/** The text as the page writes it */
	text: string;
	/** What to dial: digits with a + in front for an international number */
	dial: string;
}

// A run: an optional + and digits with separators, starting and ending
// with a digit (or an opening parenthesis before the first digit).
const RUN = /\+?\(?\d[\d  ()./-]*\d/g;
const DATE = /^\(?\d{1,4}[./-]\d{1,2}[./-]\d{1,4}\)?$/;
const CURRENCY_BEFORE = /(?:[€$£¥₹]|\b(?:eur|usd|chf|gbp|jpy|sek|nok|dkk|pln|czk|huf))\s*$/i;
const CURRENCY_AFTER =
	/^\s*(?:[€$£¥₹%‰]|(?:eur|usd|chf|gbp|jpy|sek|nok|dkk|pln|czk|huf|kg|km|cm|mm|ms|mb|gb|kb)\b)/i;
const ID_WORD =
	/\b(?:iban|bic|swift|ust|vat|steuer|tax|order|bestell|auftrag|invoice|rechnung|kunden|customer|iva|codice|fattura|ordine|facture|commande|ticket|ref|referenz|isbn|issn|ean|gtin|plz|zip|id|nr|no|art|sku|serial|seriennummer)\w*[\s.:#-]*$/i;
const PHONE_WORD = /\b(?:tel|phone|fon|mobil|handy|call|anruf|ruf|hotline|zentrale|durchwahl|telefon)/i;

// A phone word with nothing but "no." and punctuation after it: the run
// that follows is a phone number, whatever it looks like.
const PHONE_LABEL =
	/(?:^|[^\p{L}])(?:tel|tél|telefon|telefono|teléfono|telefoon|telephone|téléphone|tlf|phone|fon|fax|mobile|mobil|móvil|mobiel|handy|gsm|natel|cell|cellulare|cel|hotline|centralino|numero verde)\.?(?:[\s-]*n(?:r|o|°|º)\.?)?[\s.:()–-]*$/iu;
// "12 345 678" may be an amount, "06 12 2026" a date.
const THOUSANDS = /^\d{1,3}(?:\s\d{3})+$/;
const SPACED_DATE = /^\d{1,2}\s\d{1,2}\s\d{2}(?:\d{2})?$/;

/**
 * The plan whose national form counts on a page: the country of the paired
 * server, which reads the numbers this extension dials, else that of the
 * browser's language ("de-AT" is Austria), else Germany, else the first.
 */
export function homeOf(languages: readonly string[], server: string | null, plans: readonly Plan[]): Plan {
	const own = plans.find((x) => x.country === server);
	if (own) return own;
	for (const l of languages) {
		const region = l.split('-')[1]?.toUpperCase();
		const p = region && plans.find((x) => x.country === region);
		if (p) return p;
	}
	return plans.find((x) => x.country === 'DE') ?? plans[0]!;
}

const digitsOf = (s: string) => s.replace(/\D/g, '');

/** The plan whose country code starts an international number, longest code first. */
function planOfInternational(digits: string, plans: readonly Plan[]): Plan | null {
	let best: Plan | null = null;
	for (const p of plans)
		if (digits.startsWith(p.country_code) && (!best || p.country_code.length > best.country_code.length))
			best = p;
	return best;
}

/**
 * An international number without the national prefix in parentheses, which is
 * not dialled: "+49 (0)30 ...". Only landlines in Italy begin with the zero
 * ("+39 (0)6 ..."), neither mobiles there ("+39 (0)333 123 4567") nor
 * emergency numbers.
 */
function withoutTrunkPrefix(text: string, plans: readonly Plan[]): string {
	const p = text.startsWith('+') ? planOfInternational(digitsOf(text), plans) : null;
	if (!p) return text;
	const [before, after] = text.split(`(${p.national_prefix || '0'})`, 2);
	if (after === undefined || digitsOf(before!) !== p.country_code) return text;
	const rest = digitsOf(after);
	const keep = p.country === 'IT' && !/^3[2-9]\d{8}$/.test(rest) && !p.emergency_and_help?.includes(rest);
	return keep ? text : before! + after;
}

/** Whether the digits of an international number fit E.164, and its plan when the country is known. */
function internationalOk(digits: string, plans: readonly Plan[]): boolean {
	if (digits.length < 8 || digits.length > 15 || digits.startsWith('0')) return false;
	const p = planOfInternational(digits, plans);
	if (!p) return true;
	let national = digits.slice(p.country_code.length);
	// "+49 (0)30 ...": the national prefix in parentheses is not dialled
	if (p.national_prefix && national.startsWith(p.national_prefix))
		national = national.slice(p.national_prefix.length);
	return national.length >= p.national_number_min_digits && national.length <= p.national_number_max_digits;
}

/**
 * Checks one run of text, with the text before and after it, against
 * the plans; home is the plan whose national form counts. Returns what
 * to dial, or null.
 */
export function classify(
	run: string,
	before: string,
	after: string,
	home: Plan,
	plans: readonly Plan[]
): string | null {
	const text = run.trim();
	if (text.length > 26 || DATE.test(text) || /\s-\s/.test(text)) return null;
	if (CURRENCY_BEFORE.test(before) || CURRENCY_AFTER.test(after)) return null;
	// Part of a longer number or word: "1.234", "12,50", "A-123", "#123"
	if (/[\p{L}\d_#@/+&=]$/u.test(before) || /[\p{L}\d][-.]$/u.test(before) || /^[\p{L}\d_@]/u.test(after))
		return null;
	if (/^[.,]\d/.test(after) || /\d[.,]$/.test(before)) return null;
	const context = before.slice(-28);
	if (ID_WORD.test(context) && !PHONE_WORD.test(context)) return null;
	const separated = /[\s ()/-]/.test(text);
	const digits = digitsOf(text);
	// "112 / 118", "030 23125 / 112": two numbers, not one to dial
	const parts = text.split('/').map(digitsOf);
	if (parts.length > 1 && parts.some((p) => home.emergency_and_help?.includes(p))) return null;
	if (text.startsWith('+')) {
		const d = digitsOf(withoutTrunkPrefix(text, plans));
		return internationalOk(d, plans) ? `+${d}` : null;
	}
	const ip = home.international_prefix;
	if (ip && digits.startsWith(ip)) {
		if (!separated) return null;
		const rest = digits.slice(ip.length);
		return internationalOk(rest, plans) ? `+${rest}` : null;
	}
	const np = home.national_prefix;
	if (!np) return separated && !text.includes('.') ? openNational(text, digits, context, home) : null;
	if (digits.startsWith(np)) {
		if (!separated || text.includes('.')) return null;
		const national = digits.slice(np.length);
		if (
			national.length < home.national_number_min_digits ||
			national.length > home.national_number_max_digits
		)
			return null;
		// At least five digits after the prefix: shorter runs are years,
		// counts and postal codes far more often than phone numbers
		if (national.length < 5) return null;
		return digits;
	}
	return null;
}

/** A national number of a country without a national prefix, or null. */
function openNational(text: string, digits: string, context: string, home: Plan): string | null {
	if (digits.length < Math.max(home.national_number_min_digits, 5)) return null;
	if (digits.length > home.national_number_max_digits) return null;
	if (home.not_public_prefixes?.some((p) => digits.startsWith(p))) return null;
	// Also "112 118 115": no number here starts with an emergency number
	const first = /\d+/.exec(text)![0];
	if (home.emergency_and_help?.some((n) => n === digits || n === first)) return null;
	if (PHONE_LABEL.test(context)) return digits;
	if (THOUSANDS.test(text) || SPACED_DATE.test(text)) return null;
	const mobile = digits.length >= 9 && home.mobile_prefixes?.some((p) => digits.startsWith(p));
	return mobile || (digits.length >= 8 && digits.startsWith('0')) ? digits : null;
}

/** Every number in a text, left to right, without overlaps. */
export function findNumbers(text: string, home: Plan, plans: readonly Plan[]): Found[] {
	const out: Found[] = [];
	for (const m of text.matchAll(RUN)) {
		let start = m.index;
		let run = m[0];
		// A run that opens a parenthesis it never closes: leave the parenthesis out
		if (run.startsWith('(') && !run.includes(')')) {
			run = run.slice(1);
			start += 1;
		}
		// Trailing separators belong to the sentence, not the number
		const trimmed = run.replace(/[\s .(/-]+$/, '');
		const end = start + trimmed.length;
		const dial = classify(
			trimmed,
			text.slice(Math.max(0, start - 40), start),
			text.slice(end, end + 12),
			home,
			plans
		);
		if (dial) out.push({ start, end, text: trimmed, dial });
	}
	return out;
}

/**
 * The number in a text someone selected, or null: the same rules, but
 * the selection may be the number alone without separators, since the
 * person chose it ("03023125000", "202" for an extension).
 */
export function numberInSelection(text: string, home: Plan, plans: readonly Plan[]): string | null {
	let t = text.trim();
	// A link may write its spaces, plus and # percent-encoded ("tel:%2331%23112")
	if (/^tel:/i.test(t)) {
		try {
			t = decodeURIComponent(t.slice(4)).trim();
		} catch {
			return null;
		}
	}
	if (!t || t.length > 40 || isFraction(t) || holdsSeparateHelpNumber(t, home)) return null;
	const found = findNumbers(t, home, plans);
	if (found.length === 1 && found[0]!.start === 0 && found[0]!.end === t.length) return found[0]!.dial;
	// Two numbers are none: on two lines, longer than any number is, or a help number and a whole one after it
	if (t.includes('\n') || t.replace(/\D/g, '').length > 18 || beginsWithHelpNumber(t, home)) return null;
	const cleaned = withoutTrunkPrefix(t, plans).replace(/[\s ()./-]/g, '');
	return isDialable(cleaned, plans) ? cleaned : null;
}

/** "911 (212) 555-0142" is two numbers */
function beginsWithHelpNumber(text: string, home: Plan): boolean {
	const m = /^(\d{2,6})\s+(?=[+(\d])(.*)$/.exec(text);
	if (!m || !home.emergency_and_help?.includes(m[1]!)) return false;
	return m[2]!.replace(/\D/g, '').length >= 7 && (m[1]!.length > 2 || /^\(?[+0]/.test(m[2]!));
}

/**
 * A few digits with a slash and no area code before it, such as "1/12", "24/7"
 * or "9/11": a date, a fraction, nobody's number.
 */
function isFraction(text: string): boolean {
	return /^\s*[1-9][\d\s]*(?:\/[\d\s]+)+$/.test(text) && text.replace(/\D/g, '').length <= 6;
}

/**
 * Whether a selected text holds an emergency number or help line beside
 * another number: "030 23125 417 / 112" is not one number to dial. What only
 * goes before a number is none, so "0711/112", "0049/112" and "#31#/112" stay
 * one, and so does "030 23125 - 112": that is how an extension is written.
 */
function holdsSeparateHelpNumber(text: string, home: Plan): boolean {
	const parts = text
		.split('/')
		.map((p) => p.trim())
		.filter((p) => /\d/.test(p));
	const help = (p: string) => !!home.emergency_and_help?.includes(p.replace(/\s/g, ''));
	if (parts.length < 2 || !parts.some(help)) return false;
	// A code that hides or shows the caller's number, the 9 for an outside
	// line, a country or area code
	const before = parts
		.slice(0, -1)
		.join('')
		.replace(/[\s()]/g, '');
	const prefix = /^(?:[*#]\d{2}#?|3651|141|067)?9?(?:\+\d{0,6}|00\d{0,6}|0\d{0,5}|\d)?$/.test(before);
	if (!help(parts[0]!) && help(parts.at(-1)!) && prefix) return false;
	if (parts.length === 2) return true;
	// Of several groups some look like one: "06 / 39 / 98 / 17 / 78",
	// "0800 / 100 / 2030"
	return /\s\/|\/\s/.test(text) && [parts[0]!, parts.at(-1)!].some((p) => help(p) && p.length > 2);
}

/** Whether a number is one numberInSelection gives: what a page may ask the extension to call. */
export function isDialable(number: string, plans: readonly Plan[]): boolean {
	return dialable(plans).test(number);
}

/**
 * Digits, * and #, with a plus in front or right after a code that hides
 * or shows the caller's number: #31#, *31# and the plans' anonymous
 * prefixes ("#31#+49112", France's "3651+3317"), which the server takes
 * for an emergency number too (Go numbering.PlusPrefixes).
 */
function dialable(plans: readonly Plan[]): RegExp {
	const prefixes = new Set(['#31#', '*31#', ...plans.flatMap((p) => p.anonymous_prefixes ?? [])]);
	const alt = ['\\+', ...[...prefixes].map((p) => p.replace(/[*#+]/g, '\\$&') + '\\+')];
	return new RegExp(`^(?:${alt.join('|')})?[0-9*#]{2,32}$`);
}
