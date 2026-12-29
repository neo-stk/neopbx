/**
 * The looks the console's "Flat" rules rule out (design/console/README.md),
 * found in a rendered page. `findFlatViolations` runs inside the page
 * (page.evaluate), so it is one self-contained function without imports.
 *
 * - bar: a coloured bar at an element's start or end edge: a side border
 *   thicker than a hairline, an inset shadow along one side, a thin
 *   ::before or ::after strip, or a thin child at the edge.
 * - box: a container that is not a floating layer and has its own
 *   background or a frame (borders on three or four sides, a ring or a
 *   shadow) around other content: a heading, text, a list, a table or a
 *   control. A field's own outline is not a box.
 * - outlined: a button or a link drawn as an outlined box without a fill;
 *   the one primary action is filled, the rest are text buttons.
 *
 * Floating layers keep their surface: dialogs, sheets, menus, popovers,
 * toasts and everything fixed or sticky (the save bar, the top bar).
 */

export type FlatViolation = {
	kind: 'bar' | 'box' | 'outlined';
	/** A short path to the element, such as "main > section.home-section > div.attention-item" */
	path: string;
	/** What gives it away, such as "border-inline-start 3px rgb(154, 91, 0)" */
	why: string;
	/** The start of its text, to find it on the page */
	text: string;
};

export type FlatAllow = { selector: string; kinds: FlatViolation['kind'][]; reason: string };

/**
 * The allow list, or the allow list and a selector: then only what is inside
 * the elements it matches is looked at (an open dialog, sheet or menu).
 */
export type FlatScope = FlatAllow[] | { allow: FlatAllow[]; within: string };

/** The exceptions to the rules, each with its reason. Keep it short. */
export const ALLOW: FlatAllow[] = [
	{
		selector: '.rail',
		kinds: ['box'],
		reason: 'the rail is the frame of the console, not content on a page; it keeps its own tone'
	},
	{
		selector: '.code-block, pre',
		kinds: ['box'],
		reason: 'a block of code reads as one piece, and is copied as one, only on its own surface'
	},
	{
		selector: '.chart',
		kinds: ['box'],
		reason: "a chart's plot area is drawn, not a container"
	},
	{
		selector: '.search-trigger',
		kinds: ['outlined'],
		reason:
			"the top bar's search opens the search dialog; it is drawn as the search field it stands for, outlined like every field"
	},
	{
		selector: '.np-row-place.picked',
		kinds: ['box'],
		reason: 'the fill of the row that is open beside its list is a state, as on a hovered row'
	}
];

export function findFlatViolations(scope: FlatScope): FlatViolation[] {
	const allow = Array.isArray(scope) ? scope : scope.allow;
	const roots = Array.isArray(scope) ? [document.body] : [...document.querySelectorAll(scope.within)];
	const canvas = document.createElement('canvas');
	canvas.width = canvas.height = 1;
	const ctx = canvas.getContext('2d', { willReadFrequently: true })!;
	const colourCache = new Map<string, [number, number, number, number]>();

	/** Any CSS colour as [r, g, b, a] with a from 0 to 1 */
	function rgba(css: string): [number, number, number, number] {
		const hit = colourCache.get(css);
		if (hit) return hit;
		let v: [number, number, number, number] = [0, 0, 0, 0];
		if (css && css !== 'transparent') {
			ctx.clearRect(0, 0, 1, 1);
			ctx.fillStyle = '#000';
			ctx.fillStyle = css;
			ctx.fillRect(0, 0, 1, 1);
			const d = ctx.getImageData(0, 0, 1, 1).data;
			const a = d[3]! / 255;
			v = a === 0 ? [0, 0, 0, 0] : [d[0]! / a, d[1]! / a, d[2]! / a, a];
		}
		colourCache.set(css, v);
		return v;
	}
	const visible = (css: string) => rgba(css)[3] > 0.04;
	const same = (a: string, b: string) => {
		const x = rgba(a);
		const y = rgba(b);
		return (
			Math.abs(x[0] - y[0]) + Math.abs(x[1] - y[1]) + Math.abs(x[2] - y[2]) < 6 &&
			Math.abs(x[3] - y[3]) < 0.05
		);
	};
	const px = (s: string) => parseFloat(s) || 0;

	const FLOAT_ROLES = new Set(['dialog', 'alertdialog', 'menu', 'listbox', 'tooltip']);
	/** A layer that floats over the page: it may have a surface */
	function floats(el: Element, s: CSSStyleDeclaration): boolean {
		if (el.tagName === 'DIALOG' || el.hasAttribute('popover')) return true;
		if (FLOAT_ROLES.has(el.getAttribute('role') ?? '')) return true;
		if (s.position === 'fixed' || s.position === 'sticky') return true;
		return s.position === 'absolute' && s.zIndex !== 'auto' && Number(s.zIndex) > 0;
	}

	const CONTROL_TAGS = new Set(['INPUT', 'SELECT', 'TEXTAREA', 'BUTTON', 'A', 'SUMMARY', 'LABEL', 'OPTION']);
	const CONTROL_ROLES = new Set([
		'button',
		'link',
		'tab',
		'option',
		'menuitem',
		'menuitemradio',
		'menuitemcheckbox',
		'switch',
		'checkbox',
		'radio',
		'slider',
		'progressbar',
		'meter',
		'textbox',
		'combobox',
		'searchbox',
		'img'
	]);
	const MEDIA_TAGS = new Set(['IMG', 'SVG', 'CANVAS', 'VIDEO', 'IFRAME', 'PRE', 'CODE', 'KBD']);
	const CONTENT =
		'h1,h2,h3,h4,h5,h6,p,ul,ol,dl,table,a,button,input,select,textarea,fieldset,figure,blockquote';

	function hidden(el: Element): boolean {
		return !!el.closest('[aria-hidden="true"], [hidden], .sr-only');
	}

	/** Whether it holds other content: a heading, text, a list, a table or a control that shows */
	function holdsContent(el: Element): boolean {
		for (const c of el.querySelectorAll(CONTENT)) {
			if (hidden(c)) continue;
			const r = c.getBoundingClientRect();
			if (r.width > 0 && r.height > 0) return true;
		}
		return false;
	}

	/** A field's own outline: a frame around one text field, select or text area and its buttons */
	function fieldOutline(el: Element, r: DOMRect): boolean {
		if (el.tagName === 'FIELDSET') return false;
		const fields = el.querySelectorAll('input:not([type="checkbox"]):not([type="radio"]), select, textarea');
		if (fields.length !== 1) return false;
		if (el.querySelector('h1,h2,h3,h4,h5,h6,p,ul,ol,dl,table')) return false;
		return r.height <= 3 * 48;
	}

	/** The background an element is painted on: its nearest ancestor's that has one */
	function behind(el: Element): string {
		for (let p = el.parentElement; p; p = p.parentElement) {
			const bg = getComputedStyle(p).backgroundColor;
			if (visible(bg)) return bg;
		}
		return getComputedStyle(document.body).backgroundColor;
	}

	function path(el: Element): string {
		const parts: string[] = [];
		for (let e: Element | null = el; e && e !== document.body && parts.length < 4; e = e.parentElement) {
			const cls = [...e.classList]
				.filter((c) => !c.startsWith('s-') && !c.startsWith('svelte-'))
				.slice(0, 2)
				.map((c) => '.' + c)
				.join('');
			parts.unshift(e.tagName.toLowerCase() + cls);
		}
		return parts.join(' > ');
	}

	function allowed(el: Element, kind: FlatViolation['kind']): boolean {
		return allow.some((a) => a.kinds.includes(kind) && (el.matches(a.selector) || !!el.closest(a.selector)));
	}

	const out: FlatViolation[] = [];
	const report = (el: Element, kind: FlatViolation['kind'], why: string) => {
		if (allowed(el, kind)) return;
		const text = ((el as HTMLElement).innerText ?? el.textContent ?? '')
			.replace(/\s+/g, ' ')
			.trim()
			.slice(0, 60);
		out.push({ kind, path: path(el), why, text });
	};

	/** A thin strip along a side: wide 2 to 6 px, at least 12 px and three times as high */
	const strip = (w: number, h: number) => w >= 1.5 && w <= 6 && h >= 12 && h >= 3 * w;

	const elements = new Set<Element>();
	for (const root of roots) for (const el of root.querySelectorAll('*')) elements.add(el);
	for (const el of elements) {
		if (hidden(el)) continue;
		const r = el.getBoundingClientRect();
		if (r.width === 0 || r.height === 0) continue;
		const s = getComputedStyle(el);
		if (s.visibility === 'hidden' || s.display === 'contents' || px(s.opacity) === 0) continue;

		// Bars: a side border thicker than a hairline and thicker than the top and bottom
		for (const side of ['left', 'right'] as const) {
			const w = px(s.getPropertyValue(`border-${side}-width`));
			const style = s.getPropertyValue(`border-${side}-style`);
			const colour = s.getPropertyValue(`border-${side}-color`);
			if (w > 1.5 && style !== 'none' && style !== 'hidden' && visible(colour)) {
				if (w > px(s.borderTopWidth) && w > px(s.borderBottomWidth)) {
					report(el, 'bar', `border-${side} ${w}px ${colour}`);
				}
			}
		}
		// Bars: an inset shadow along one side ("inset 3px 0 0 0 colour")
		if (s.boxShadow && s.boxShadow !== 'none') {
			for (const part of s.boxShadow.split(/,(?![^(]*\))/)) {
				if (!/inset/.test(part)) continue;
				const nums = part
					.replace(/rgba?\([^)]*\)|color\([^)]*\)|#[0-9a-f]+/gi, '')
					.match(/-?[\d.]+px/g)
					?.map(px);
				if (!nums || nums.length < 2) continue;
				const [x, y, blur = 0, spread = 0] = nums;
				if (Math.abs(x!) >= 1.5 && y === 0 && blur === 0 && spread === 0) {
					report(el, 'bar', `inset shadow ${part.trim()}`);
				}
			}
		}
		// Bars: a thin ::before or ::after strip
		for (const pseudo of ['::before', '::after'] as const) {
			const ps = getComputedStyle(el, pseudo);
			if (ps.content === 'none' || ps.content === 'normal' || ps.display === 'none') continue;
			if (!visible(ps.backgroundColor)) continue;
			if (strip(px(ps.width), px(ps.height)) && ps.position !== 'static') {
				report(el, 'bar', `${pseudo} strip ${ps.width} x ${ps.height} ${ps.backgroundColor}`);
			}
		}
		// Bars: a thin child at its parent's start or end edge
		const parent = el.parentElement;
		if (parent && strip(r.width, r.height) && visible(s.backgroundColor) && !el.children.length) {
			const pr = parent.getBoundingClientRect();
			const atEdge = Math.abs(r.left - pr.left) <= 2 || Math.abs(r.right - pr.right) <= 2;
			if (atEdge && r.height >= pr.height * 0.6 && holdsContent(parent)) {
				report(el, 'bar', `edge strip ${Math.round(r.width)} x ${Math.round(r.height)} ${s.backgroundColor}`);
			}
		}

		// Outlined buttons: a frame on all four sides and no fill of its own
		const role = el.getAttribute('role') ?? '';
		const isButton =
			el.tagName === 'BUTTON' || role === 'button' || (el.tagName === 'A' && el.classList.contains('btn'));
		if (isButton && el.getAttribute('aria-haspopup') !== 'listbox') {
			const sides = ['top', 'right', 'bottom', 'left'].filter(
				(side) =>
					px(s.getPropertyValue(`border-${side}-width`)) >= 0.5 &&
					s.getPropertyValue(`border-${side}-style`) !== 'none' &&
					visible(s.getPropertyValue(`border-${side}-color`))
			).length;
			const ring = /inset\s+0px\s+0px\s+0px\s+[\d.]+px|0px\s+0px\s+0px\s+[\d.]+px\s+[^,]*inset/.test(
				s.boxShadow
			);
			const filled = visible(s.backgroundColor) && !same(s.backgroundColor, behind(el));
			if ((sides === 4 || ring) && !filled && (el.textContent ?? '').trim()) {
				report(el, 'outlined', `outlined ${sides === 4 ? s.borderTopColor : 'ring'}`);
			} else if (
				sides < 4 &&
				!ring &&
				!filled &&
				(el.getAttribute('aria-label') || (el.textContent ?? '').trim())
			) {
				// A round key draws its shape on a face inside the button: a framed face without a fill,
				// holding an icon and no words of its own, is an outline too. Avatars (initials) and
				// switch tracks (a knob) are not faces.
				const ICON = 'svg, .material-icons, .np-glyph';
				for (const face of Array.from(el.children)) {
					const fs = getComputedStyle(face);
					const fr = face.getBoundingClientRect();
					if (fr.width < 24 || fr.height < 24) continue;
					if (!face.querySelector(ICON)) continue;
					const clone = face.cloneNode(true) as Element;
					for (const icon of Array.from(clone.querySelectorAll(ICON))) icon.remove();
					if ((clone.textContent ?? '').trim()) continue;
					const faceSides = ['top', 'right', 'bottom', 'left'].filter(
						(side) =>
							px(fs.getPropertyValue(`border-${side}-width`)) >= 0.5 &&
							fs.getPropertyValue(`border-${side}-style`) !== 'none' &&
							visible(fs.getPropertyValue(`border-${side}-color`))
					).length;
					const faceFilled = visible(fs.backgroundColor) && !same(fs.backgroundColor, behind(face));
					if (faceSides === 4 && !faceFilled) {
						report(el, 'outlined', `outlined face ${fs.borderTopColor}`);
						break;
					}
				}
			}
		}

		// Boxes: a non-floating container with its own background or frame around other content
		if (CONTROL_TAGS.has(el.tagName) || MEDIA_TAGS.has(el.tagName) || CONTROL_ROLES.has(role)) continue;
		if (el.closest('svg')) continue;
		if (floats(el, s)) continue;
		const ownBg = visible(s.backgroundColor) && !same(s.backgroundColor, behind(el));
		const frameSides = ['top', 'right', 'bottom', 'left'].filter(
			(side) =>
				px(s.getPropertyValue(`border-${side}-width`)) >= 0.5 &&
				s.getPropertyValue(`border-${side}-style`) !== 'none' &&
				visible(s.getPropertyValue(`border-${side}-color`))
		).length;
		const shadow = s.boxShadow && s.boxShadow !== 'none';
		if (!ownBg && frameSides < 3 && !shadow) continue;
		if (!holdsContent(el)) continue;
		if (fieldOutline(el, r)) continue;
		const why = ownBg
			? `background ${s.backgroundColor}`
			: frameSides >= 3
				? `frame on ${frameSides} sides`
				: `shadow ${s.boxShadow}`;
		report(el, 'box', why);
	}
	return out;
}
