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
 *   with as many digits after the prefix as the plan allows.
 *
 * It is refused when it looks like a date, stands next to a currency, is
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
	/\b(?:iban|bic|swift|ust|vat|steuer|tax|order|bestell|auftrag|invoice|rechnung|kunden|customer|ticket|ref|referenz|isbn|issn|ean|gtin|plz|zip|id|nr|no|art|sku|serial|seriennummer)\w*[\s.:#-]*$/i;
const PHONE_WORD = /\b(?:tel|phone|fon|mobil|handy|call|anruf|ruf|hotline|zentrale|durchwahl|telefon)/i;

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
	if (text.startsWith('+')) {
		let d = digits;
		// "+49 (0)30 ...": drop the national prefix in parentheses
		const p = planOfInternational(d, plans);
		if (p && p.national_prefix && text.includes(`(${p.national_prefix})`))
			d = p.country_code + d.slice(p.country_code.length + p.national_prefix.length);
		return internationalOk(d, plans) ? `+${d}` : null;
	}
	const ip = home.international_prefix;
	if (ip && digits.startsWith(ip)) {
		if (!separated) return null;
		const rest = digits.slice(ip.length);
		return internationalOk(rest, plans) ? `+${rest}` : null;
	}
	const np = home.national_prefix;
	if (np && digits.startsWith(np)) {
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
	const t = text.trim().replace(/^tel:/i, '');
	if (!t || t.length > 40) return null;
	const found = findNumbers(t, home, plans);
	if (found.length === 1 && found[0]!.start === 0 && found[0]!.end === t.length) return found[0]!.dial;
	const cleaned = t.replace(/[\s ()./-]/g, '');
	if (dialable(plans).test(cleaned)) return cleaned;
	return null;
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
