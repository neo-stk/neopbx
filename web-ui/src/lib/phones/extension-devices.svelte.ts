/**
 * The devices of an extension that a desk phone or a handset may use, read
 * again whenever another extension is picked. While they load, and after
 * they could not be read, no device counts as the extension's: the one
 * picked for the extension before never goes out with this one.
 */
import { listDevices, type Device } from '#lib/api/phones.ts';

const USABLE = ['desk_phone', 'adapter', 'sip'];

export class ExtensionDevices {
	list = $state.raw<Device[]>([]);
	/** They could not be read; retry() asks again */
	failed = $state(false);
	/** The extension the list belongs to, '' while there is none */
	#of = $state('');
	#again = $state(0);

	/** `picked` runs when another extension is picked, `loaded` once its devices are there */
	constructor(extension: () => string, on: { picked: () => void; loaded: (list: Device[]) => void }) {
		$effect(() => {
			const ext = extension();
			void this.#again;
			this.list = [];
			this.#of = '';
			this.failed = false;
			on.picked();
			if (!ext) return;
			const ctrl = new AbortController();
			listDevices(ext, ctrl.signal).then(
				(all) => {
					if (ctrl.signal.aborted) return;
					this.list = all.filter((d) => USABLE.includes(d.kind));
					this.#of = ext;
					on.loaded(this.list);
				},
				() => {
					if (!ctrl.signal.aborted) this.failed = true;
				}
			);
			return () => ctrl.abort();
		});
	}

	/** Whether the device is one of the extension's */
	has(extension: string, device: string): boolean {
		return this.#of === extension && this.list.some((d) => d.id === device);
	}

	retry(): void {
		this.#again++;
	}
}
