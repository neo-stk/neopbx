import type { IncomingAlertItem } from './pages/app-api.ts';
import type { DesktopTheme } from './theme.ts';

export interface RingingHostLike {
	offline: boolean;
	theme: DesktopTheme | null;
	state: {
		in_call: boolean;
		ringing: ReadonlyArray<{
			call_id: string;
			number: string;
			name: string;
			picture?: string;
		}>;
	} | null;
}

export interface IncomingAlertSystemLike {
	id: string;
	name: string;
}

/**
 * Collects active incoming call alert payloads across configured phone systems,
 * attaching each originating system's own theme so multi-system alerts never
 * inherit the currently focused system's colours.
 */
export function collectRingingAlertsFrom<H extends RingingHostLike>(
	systems: readonly IncomingAlertSystemLike[],
	hosts: ReadonlyMap<string, H>,
	resolvePicture: (host: H, sysId: string, raw?: string) => { picture?: string; picture_pending?: string }
): IncomingAlertItem[] {
	const multi = systems.length > 1;
	const anyInCall = [...hosts.values()].some((h) => !h.offline && h.state?.in_call);
	const items: IncomingAlertItem[] = [];
	for (const sys of systems) {
		const h = hosts.get(sys.id);
		if (!h || h.offline || !h.state) continue;
		for (const r of h.state.ringing) {
			items.push({
				system_id: sys.id,
				system_name: sys.name,
				call_id: r.call_id,
				number: r.number,
				name: r.name,
				multi_system: multi,
				other_call_active: anyInCall,
				theme: h.theme,
				...resolvePicture(h, sys.id, r.picture)
			});
		}
	}
	return items;
}
