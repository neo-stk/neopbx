/**
 * Which layout the caller draws, from the width of the window:
 *
 *   phone    below 720 px: one page at a time, the menu as a bar at the bottom
 *   narrow   720 to 1099 px: the menu at the left as icons with their names
 *   wide     from 1100 px: the whole menu
 *
 * From 900 px a list and what is picked from it stand side by side; below,
 * they take turns. The desktop app's window and a browser tab follow the
 * same widths.
 */

export type CallerLayout = 'phone' | 'narrow' | 'wide';

export const NARROW_FROM_PX = 720;
export const PANES_FROM_PX = 900;
export const WIDE_FROM_PX = 1100;

export function layoutFor(width: number): CallerLayout {
	if (width >= WIDE_FROM_PX) return 'wide';
	if (width >= NARROW_FROM_PX) return 'narrow';
	return 'phone';
}

class Viewport {
	layout = $state<CallerLayout>('phone');
	/** A list and what is picked from it stand side by side */
	panes = $state(false);
	private stop: (() => void) | null = null;

	/** Follows the window's width until the returned function is called */
	watch(): () => void {
		if (typeof window === 'undefined') return () => undefined;
		const read = () => {
			this.layout = layoutFor(window.innerWidth);
			this.panes = window.innerWidth >= PANES_FROM_PX;
		};
		read();
		const steps = [NARROW_FROM_PX, PANES_FROM_PX, WIDE_FROM_PX].map((px) =>
			window.matchMedia(`(min-width: ${px}px)`)
		);
		for (const step of steps) step.addEventListener('change', read);
		this.stop = () => {
			for (const step of steps) step.removeEventListener('change', read);
		};
		return () => {
			this.stop?.();
			this.stop = null;
		};
	}

	/** Sheets rise from the bottom on a phone and open beside their control elsewhere */
	get sheetMode(): 'bottom' | 'popover' {
		return this.layout === 'phone' ? 'bottom' : 'popover';
	}
}

export const viewport = new Viewport();
