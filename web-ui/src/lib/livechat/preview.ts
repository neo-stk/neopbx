/**
 * The live chat widget in the console, drawn by the script a website loads
 * (/widget/v1/widget.js), so the preview and the website cannot drift
 * apart. Nothing leaves the browser from here: the widget's requests are
 * held back, and the messages it shows are samples. docs/live-chat.md
 * describes the script.
 */

import type { Look, Texts } from '#lib/api/livechat.ts';

/** What the preview shows: the widget as the sheet has it now */
export interface Sample {
	look: Look;
	texts: Texts;
	/** The widget's language, one of the console's */
	language: string;
	/** The address of the icon; '' for the speech bubble */
	icon: string;
	calls: boolean;
	question: string;
	answer: string;
	/** The agent of the answer, as the look names them */
	agent: string;
	/** The address of their picture; '' for none */
	picture: string;
}

interface ScriptWidget {
	cfg: unknown;
	texts: unknown;
	token: string;
	panel: HTMLElement;
	launcher: HTMLElement;
	draw(): void;
	open(): void;
	show(messages: unknown[]): void;
	send(): Promise<unknown>;
	call(): void;
	iconURL(): string;
	picture(): Promise<string>;
}

interface Script {
	Widget: new (base: string, key: string, mount: HTMLElement) => ScriptWidget;
}

declare global {
	interface Window {
		NeoPBXWidget?: Script;
		__neopbxWidgetNoBoot?: boolean;
	}
}

const PREFIX = '/widget/v1';
let script: Promise<Script> | null = null;

/** Loads the widget's script once, without letting it start by itself */
export function loadScript(): Promise<Script> {
	script ??= new Promise<Script>((resolve, reject) => {
		window.__neopbxWidgetNoBoot = true;
		const s = document.createElement('script');
		s.src = `${PREFIX}/widget.js`;
		s.onload = () => (window.NeoPBXWidget ? resolve(window.NeoPBXWidget) : reject(new Error('widget')));
		s.onerror = () => reject(new Error('widget'));
		document.head.append(s);
	}).catch((err: unknown) => {
		script = null;
		throw err;
	});
	return script;
}

const texts = new Map<string, Promise<unknown>>();

/** The widget's own texts in a language */
export function loadTexts(language: string): Promise<unknown> {
	let known = texts.get(language);
	if (!known) {
		known = fetch(`${PREFIX}/lang/${encodeURIComponent(language)}.json`).then((r) => {
			if (!r.ok) throw new Error('texts');
			return r.json() as Promise<unknown>;
		});
		known.catch(() => texts.delete(language));
		texts.set(language, known);
	}
	return known;
}

/** The public configuration (LiveChatConfig in openapi.json) of a widget that looks like the sample */
export function configOf(s: Sample): Record<string, unknown> {
	return {
		language: s.language,
		online: true,
		busy: false,
		call_online: s.calls,
		texts: s.texts,
		// Always there: "not on phones" would hide it in a narrow window
		look: { ...s.look, show_on_mobile: true },
		icon: s.icon ? 'preview' : '',
		prechat: { name: 'off', email: 'off', phone: 'off' },
		offline_form: false,
		ratings_enabled: false,
		transcript_enabled: false,
		max_message_runes: 2000,
		files: { enabled: false },
		offer_call_after_seconds: 0
	};
}

/** Draws the sample into the element, open with its two messages, in place of what it showed */
export function draw(lib: Script, own: unknown, into: HTMLElement, s: Sample): void {
	const mount = document.createElement('div');
	into.replaceChildren(mount);
	document.querySelectorAll('link[data-widget-preview]').forEach((x) => x.remove());
	const w = new lib.Widget(location.origin, 'preview', mount);
	w.cfg = configOf(s);
	w.texts = own;
	w.token = '';
	w.send = () => new Promise(() => undefined);
	w.call = () => undefined;
	w.iconURL = () => s.icon;
	w.picture = () => Promise.resolve(s.picture);
	w.draw();
	document.head
		.querySelectorAll(`link[href$="${PREFIX}/font.css"]`)
		.forEach((x) => x.setAttribute('data-widget-preview', ''));
	w.panel.hidden = false;
	w.launcher.setAttribute('aria-expanded', 'true');
	w.token = 'preview';
	w.open();
	const message = { code: '', files: [], picture: '', created_at: '' };
	w.show([
		{ ...message, id: '1', direction: 'in', author: '', text: s.question },
		{
			...message,
			id: '2',
			direction: 'out',
			author: s.agent,
			text: s.answer,
			picture: s.picture ? 'agent' : ''
		}
	]);
}
