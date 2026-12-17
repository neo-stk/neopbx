/**
 * The mini window: the call's small window that stays on top of other
 * windows (320 by 120). In a browser with Document Picture-in-Picture
 * (Chromium) it is that window; in the desktop app it is a window the app
 * keeps on top at a corner of the screen (apps/desktop, frame name
 * "neopbx-mini"). In a desktop browser without it (Firefox, Safari) it is
 * a normal pop-up window. All are documents of this page's origin, so the
 * page draws the same component into them and the one softphone of this
 * tab serves them: no second registration. A phone's browser has none.
 *
 * Opened as the pop-out phone (#402) it is taller and shows a small dial
 * pad while no call is up; it stays open until the person closes it.
 */

/** The frame name the desktop app lets through as its mini window */
export const MINI_FRAME = 'neopbx-mini';
export const MINI_WIDTH = 320;
export const MINI_HEIGHT = 120;
/** The pop-out phone: the dial pad, or the call */
export const DIALER_HEIGHT = 440;
/** The pop-up's window name: a second Pop out finds the one already open */
export const POPUP_FRAME = 'neopbx-popout';

export type MiniKind = 'pip' | 'desktop' | 'popup' | null;

interface PipApi {
	requestWindow(o: { width: number; height: number }): Promise<Window>;
	window: Window | null;
}

/**
 * Which mini window this page can open: the desktop app's, Document
 * Picture-in-Picture, a pop-up where the pointer is a mouse (a desktop
 * browser), else none.
 */
export function miniKind(w: unknown = globalThis, inDesktopApp = false, finePointer = false): MiniKind {
	if (inDesktopApp) return 'desktop';
	const pip = (w as { documentPictureInPicture?: Partial<PipApi> }).documentPictureInPicture;
	if (pip && typeof pip.requestWindow === 'function') return 'pip';
	return finePointer && typeof (w as { open?: unknown }).open === 'function' ? 'popup' : null;
}

/** Copies the page's styles, theme, language and direction into the mini window's document */
export function dressDocument(from: Document, to: Document): void {
	const html = to.documentElement;
	for (const a of ['data-theme', 'data-theme-mode', 'lang', 'dir']) {
		const v = from.documentElement.getAttribute(a);
		if (v !== null) html.setAttribute(a, v);
	}
	for (const node of Array.from(from.querySelectorAll('link[rel="stylesheet"], style'))) {
		to.head.appendChild(to.importNode(node, true));
	}
	const title = to.createElement('title');
	title.textContent = from.title;
	to.head.appendChild(title);
	to.body.style.margin = '0';
	to.body.style.background = 'var(--np-bg)';
}

/**
 * Opens the mini window and draws into it with `draw`, which gets the
 * element to mount into and answers the function that removes it. Answers
 * a function that closes the window, or null when none could open. The
 * window closing (by the person or the system) calls `onclosed`.
 */
export async function openMini(
	kind: MiniKind,
	draw: (target: HTMLElement, win: Window) => () => void,
	onclosed: () => void,
	height = MINI_HEIGHT
): Promise<(() => void) | null> {
	let win: Window | null = null;
	if (kind === 'pip') {
		const pip = (window as unknown as { documentPictureInPicture: PipApi }).documentPictureInPicture;
		win = await pip.requestWindow({ width: MINI_WIDTH, height });
	} else if (kind === 'desktop') {
		win = window.open('', MINI_FRAME, `popup,width=${MINI_WIDTH},height=${height}`);
	} else if (kind === 'popup') {
		win = window.open('', POPUP_FRAME, `popup,width=${MINI_WIDTH},height=${height}`);
	}
	if (!win) return null;
	dressDocument(document, win.document);
	const target = win.document.createElement('div');
	target.className = 'np-mini-root';
	target.style.height = '100vh';
	win.document.body.replaceChildren(target);
	const undraw = draw(target, win);
	let done = false;
	const finish = () => {
		if (done) return;
		done = true;
		undraw();
		onclosed();
	};
	win.addEventListener('pagehide', finish);
	win.addEventListener('unload', finish);
	const opened = win;
	return () => {
		finish();
		opened.close();
	};
}
