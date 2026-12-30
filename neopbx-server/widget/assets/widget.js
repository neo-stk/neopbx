/*! NeoPBX live chat widget. AGPL-3.0. docs/live-chat.md */
(function () {
	'use strict';

	// The widget a page embeds with one tag:
	//   <script src="https://pbx.example.com/widget/v1/widget.js" data-neopbx-widget="KEY" async></script>
	// It draws itself in a closed shadow root, so the page's styles cannot
	// reach it and its own cannot reach the page. It sets no cookie; the
	// visitor's token lives in sessionStorage of this tab only. Everything
	// people write is shown with textContent, never as markup.

	var LANGS = ['ar', 'cs', 'da', 'de', 'en', 'es', 'fi', 'fr', 'hi', 'hu', 'id', 'it', 'ja', 'ko', 'nb', 'nl', 'pl', 'pt', 'ro', 'sv', 'th', 'tr', 'uk', 'vi', 'zh', 'zh-TW'];
	var RTL = { ar: true };

	// pickLanguage maps the browser's languages to one of LANGS.
	function pickLanguage(list) {
		for (var i = 0; i < list.length; i++) {
			var tag = String(list[i] || '').toLowerCase();
			if (/^zh-(tw|hk|mo|hant)/.test(tag)) return 'zh-TW';
			var base = tag.split('-')[0];
			if (base === 'no' || base === 'nn') base = 'nb';
			if (LANGS.indexOf(base) >= 0) return base;
		}
		return 'en';
	}

	// SHA-256 of a text, as 8 words; small and synchronous, for the proof
	// of work (crypto.subtle is asynchronous and slow per call).
	var K = [];
	(function () {
		var n = 2, found = 0;
		function frac(x) { return ((x - Math.floor(x)) * 4294967296) | 0; }
		while (found < 64) {
			var prime = true;
			for (var d = 2; d * d <= n; d++) if (n % d === 0) { prime = false; break; }
			if (prime) K[found++] = frac(Math.pow(n, 1 / 3));
			n++;
		}
	})();
	function utf8(s) {
		return unescape(encodeURIComponent(s));
	}
	function sha256(text) {
		var s = utf8(text), l = s.length, words = [], i;
		for (i = 0; i < l; i++) words[i >> 2] |= s.charCodeAt(i) << (24 - (i % 4) * 8);
		words[l >> 2] |= 0x80 << (24 - (l % 4) * 8);
		var total = (((l + 8) >> 6) + 1) * 16;
		for (i = (l >> 2) + 1; i < total; i++) words[i] = words[i] | 0;
		words[total - 1] = l * 8;
		var h = [0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19];
		var w = new Array(64);
		for (var j = 0; j < total; j += 16) {
			var a = h[0], b = h[1], c = h[2], d = h[3], e = h[4], f = h[5], g = h[6], hh = h[7];
			for (i = 0; i < 64; i++) {
				if (i < 16) w[i] = words[j + i] | 0;
				else {
					var x = w[i - 15], y = w[i - 2];
					w[i] = (((x >>> 7) | (x << 25)) ^ ((x >>> 18) | (x << 14)) ^ (x >>> 3)) + w[i - 7] +
						(((y >>> 17) | (y << 15)) ^ ((y >>> 19) | (y << 13)) ^ (y >>> 10)) + w[i - 16] | 0;
				}
				var t1 = hh + (((e >>> 6) | (e << 26)) ^ ((e >>> 11) | (e << 21)) ^ ((e >>> 25) | (e << 7))) + ((e & f) ^ (~e & g)) + K[i] + w[i] | 0;
				var t2 = (((a >>> 2) | (a << 30)) ^ ((a >>> 13) | (a << 19)) ^ ((a >>> 22) | (a << 10))) + ((a & b) ^ (a & c) ^ (b & c)) | 0;
				hh = g; g = f; f = e; e = d + t1 | 0; d = c; c = b; b = a; a = t1 + t2 | 0;
			}
			h[0] = h[0] + a | 0; h[1] = h[1] + b | 0; h[2] = h[2] + c | 0; h[3] = h[3] + d | 0;
			h[4] = h[4] + e | 0; h[5] = h[5] + f | 0; h[6] = h[6] + g | 0; h[7] = h[7] + hh | 0;
		}
		return h;
	}
	function zeroBits(h, bits) {
		if (bits > 32) return h[0] === 0 && (h[1] >>> (64 - bits)) === 0;
		return bits <= 0 || (h[0] >>> (32 - bits)) === 0;
	}
	// solve finds the answer to a proof of work in slices, so the page
	// stays responsive.
	function solve(token, bits, done) {
		var n = 0;
		function slice() {
			var end = n + 20000;
			for (; n < end; n++) {
				if (zeroBits(sha256(token + ':' + n), bits)) return done(String(n));
			}
			setTimeout(slice, 0);
		}
		slice();
	}

	var CSS = [
		':host{all:initial}',
		'*{box-sizing:border-box}',
		'.w{--c:#1f5fbf;--bg:#fff;--fg:#1d2433;--mu:#5b6475;--bd:#d5d9e0;--in:#f3f5f8;position:fixed;inset-block-end:16px;inset-inline-end:16px;z-index:2147483000;',
		'font:15px/1.4 var(--f,system-ui),-apple-system,"Segoe UI",Roboto,sans-serif;color:var(--fg)}',
		'.w.start{inset-inline-end:auto;inset-inline-start:16px}',
		'.w.dark{--bg:#1b2230;--fg:#e8ebf1;--mu:#a9b1c1;--bd:#3a4458;--in:#252e3f}',
		'@media (prefers-color-scheme:dark){.w.auto{--bg:#1b2230;--fg:#e8ebf1;--mu:#a9b1c1;--bd:#3a4458;--in:#252e3f}}',
		'@media (max-width:480px){.w.nomobile{display:none}}',
		'button{font:inherit;cursor:pointer;min-height:44px;border-radius:4px}',
		'button:focus-visible,textarea:focus-visible,input:focus-visible{outline:2px solid var(--c);outline-offset:2px}',
		'.l{background:var(--c);color:#fff;border:0;padding:0 18px;border-radius:24px;min-width:56px;height:56px;display:flex;align-items:center;gap:8px;box-shadow:0 2px 6px rgba(0,0,0,.25)}',
		'.l svg{width:24px;height:24px;fill:currentColor}',
		'.l img{width:36px;height:36px;margin:0 -8px;border-radius:50%}',
		'.l img+span{margin-inline-start:8px}',
		'.p{position:absolute;inset-block-end:68px;inset-inline-end:0;width:min(380px,calc(100vw - 32px));height:min(560px,calc(100vh - 100px));',
		'background:var(--bg);border:1px solid var(--bd);border-radius:4px;display:flex;flex-direction:column;overflow:hidden;box-shadow:0 4px 16px rgba(0,0,0,.2)}',
		'.start .p{inset-inline-end:auto;inset-inline-start:0}',
		'.h{display:flex;align-items:center;gap:8px;padding:8px 8px 8px 16px;background:var(--c);color:#fff}',
		'.h h2{flex:1;margin:0;font-size:16px;font-weight:600}',
		'.x{background:transparent;border:0;color:#fff;width:44px;font-size:22px}',
		'.b{flex:1;overflow-y:auto;padding:12px 16px;display:flex;flex-direction:column;gap:8px}',
		'.n{color:var(--mu);font-size:13px}',
		'.m{max-width:85%;padding:8px 12px;border-radius:4px;white-space:pre-wrap;overflow-wrap:anywhere;background:var(--in)}',
		'.m.in{align-self:flex-end;background:var(--c);color:#fff}',
		'.m .a{display:block;font-size:12px;color:var(--mu);margin-block-end:2px}',
		'.m.in .a{color:#e8eefb}',
		'.a img{width:24px;height:24px;margin-inline-end:6px;border-radius:50%;background:var(--bd);vertical-align:middle}',
		'.s{align-self:center;color:var(--mu);font-size:13px;text-align:center}',
		'form{display:flex;flex-direction:column;gap:8px}',
		'label{display:flex;flex-direction:column;gap:4px;font-size:13px;color:var(--mu)}',
		'input,textarea{font:inherit;color:var(--fg);background:var(--bg);border:1px solid var(--bd);border-radius:4px;padding:8px;min-height:44px}',
		'textarea{resize:none}',
		'.f{border-top:1px solid var(--bd);padding:8px;display:flex;flex-direction:row;gap:8px;align-items:flex-end}',
		'.f textarea{flex:1;height:44px;max-height:120px}',
		'.pr{background:var(--c);color:#fff;border:0;padding:0 16px}',
		'.se{background:transparent;color:var(--fg);border:1px solid var(--bd);padding:0 12px}',
		'.row{display:flex;gap:8px;flex-wrap:wrap}',
		'.at{background:transparent;border:0;color:var(--mu);width:44px;padding:0;display:flex;align-items:center;justify-content:center}',
		'.at svg{width:22px;height:22px;fill:currentColor}',
		'.fl{list-style:none;margin:0;padding:4px 8px 0 16px;border-top:1px solid var(--bd)}',
		'.fl:not([hidden])+.f{border-top:0}',
		'.fl li{display:flex;align-items:center;gap:8px;min-height:44px;font-size:13px}',
		'.fn{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}',
		'.fs{color:var(--mu);font-size:13px;white-space:nowrap}',
		'.fl .x{color:var(--mu);font-size:20px}',
		'.mf{display:block;font-size:13px}',
		'.mf svg{width:14px;height:14px;fill:currentColor;vertical-align:-2px;margin-inline-end:4px}',
		'.m.in .fs{color:#e8eefb}',
		'.e{color:#b3261e;font-size:13px}',
		'.dark .e,.auto .e{color:#f2b8b5}',
		'@media (prefers-color-scheme:light){.auto .e{color:#b3261e}}',
		'.cb{display:flex;align-items:center;gap:8px;padding:8px 16px;border-top:1px solid var(--bd)}',
		'.cb .st{flex:1}',
		'.o{margin:0;color:var(--mu);font-size:13px}',
		'@media (prefers-reduced-motion:no-preference){.fade .p{animation:f .15s}.slide .p{animation:s .2s}}',
		'@keyframes f{from{opacity:0}}@keyframes s{from{opacity:0;transform:translateY(24px)}}',
		'[hidden]{display:none!important}',
		'.vh{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}'
	].join('');

	var BUBBLE = 'M4 4h16a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H8l-4 4V6a2 2 0 0 1 2-2z';
	var CLIP = 'M16.5 6v11.5a4 4 0 0 1-8 0V5a2.5 2.5 0 0 1 5 0v10.5a1 1 0 0 1-2 0V6H10v9.5a2.5 2.5 0 0 0 5 0V5a4 4 0 0 0-8 0v12.5a5.5 5.5 0 0 0 11 0V6h-1.5z';

	// The texts of the server's refusals of a visitor's file.
	var FILE_ERRORS = {
		widget_files_too_many: 'file_too_many', widget_files_rate_limited: 'file_rate', widget_files_day_full: 'file_day',
		widget_files_off: 'file_off', widget_files_disk_full: 'file_later', widget_files_too_slow: 'file_later',
		chat_scan_failed: 'file_later', widget_body_too_large: 'file_too_large', chat_file_too_large: 'file_too_large',
		chat_file_type_refused: 'file_type', chat_file_infected: 'file_harmful', chat_file_not_found: 'file_gone'
	};

	// svg draws an icon of one path, without markup from a string.
	function svg(d) {
		var ns = 'http://www.w3.org/2000/svg', s = document.createElementNS(ns, 'svg'), p = document.createElementNS(ns, 'path');
		s.setAttribute('viewBox', '0 0 24 24');
		s.setAttribute('aria-hidden', 'true');
		p.setAttribute('d', d);
		s.appendChild(p);
		return s;
	}

	function el(tag, cls, text) {
		var e = document.createElement(tag);
		if (cls) e.className = cls;
		if (text != null) e.textContent = text;
		return e;
	}

	function store(key, value) {
		try {
			if (value === undefined) return window.sessionStorage.getItem(key);
			if (value === null) window.sessionStorage.removeItem(key);
			else window.sessionStorage.setItem(key, value);
		} catch (e) {
			return null;
		}
	}

	// Widget runs one widget.
	function Widget(base, key, mount) {
		this.base = base;
		this.key = key;
		this.mount = mount;
		this.api = base + '/widget/v1/w/' + encodeURIComponent(key) + '/';
		this.tokenKey = 'neopbx-widget:' + key;
		this.token = store(this.tokenKey) || '';
		this.after = '';
		this.pow = null;
		this.polling = false;
		this.answered = false;
		this.ended = false;
	}

	Widget.prototype.t = function (k) {
		return (this.texts && this.texts[k]) || k;
	};

	// tf is t with the file limits filled in: {size}, {n}, {name}.
	Widget.prototype.tf = function (k, name) {
		var f = this.cfg.files || {}, v = { size: this.size(f.max_bytes || 0), n: f.max_per_message, name: name };
		return this.t(k).replace(/\{(\w+)\}/g, function (m, x) { return v[x] != null ? v[x] : m; });
	};

	// size says a number of bytes in B, KB or MB.
	Widget.prototype.size = function (n) {
		var u = n < 1024 ? ['B', 1] : n < 1048576 ? ['KB', 1024] : ['MB', 1048576];
		return (n / u[1]).toLocaleString(this.cfg.language, { maximumFractionDigits: n < 10 * u[1] && u[1] > 1 ? 1 : 0 }) + ' ' + u[0];
	};

	// send makes a "simple" request without a cookie, so the browser
	// sends no preflight, and reads the answer.
	Widget.prototype.send = function (path, init) {
		init.method = 'POST';
		init.mode = 'cors';
		init.credentials = 'omit';
		init.cache = 'no-store';
		return fetch(this.api + path, init).then(function (r) {
			return r.json().catch(function () { return {}; }).then(function (j) {
				if (!r.ok || !j.success) {
					var err = new Error(j.code || 'http_' + r.status);
					err.code = j.code || '';
					err.status = r.status;
					throw err;
				}
				return j.data;
			});
		});
	};

	// post sends JSON as text/plain.
	Widget.prototype.post = function (path, body) {
		return this.send(path, { headers: { 'Content-Type': 'text/plain;charset=UTF-8' }, body: JSON.stringify(body || {}) });
	};

	Widget.prototype.start = function () {
		var self = this;
		var lang = pickLanguage(navigator.languages || [navigator.language]);
		return fetch(this.api + 'config?lang=' + encodeURIComponent(lang), { credentials: 'omit', mode: 'cors' })
			.then(function (r) { return r.json(); })
			.then(function (j) {
				if (!j.success) throw new Error(j.code);
				self.cfg = j.data;
				return fetch(self.base + '/widget/v1/lang/' + self.cfg.language + '.json', { credentials: 'omit', mode: 'cors' });
			})
			.then(function (r) { return r.json(); })
			.then(function (texts) {
				self.texts = texts;
				self.draw();
			});
	};

	// challenge gets and solves a challenge ahead of time.
	Widget.prototype.challenge = function () {
		var self = this;
		if (this.pow) return this.pow;
		this.pow = this.post('challenge').then(function (c) {
			if (c.kind !== 'proof_of_work') return { challenge: c.token, answer: '' };
			return new Promise(function (resolve) {
				solve(c.token, c.bits, function (answer) { resolve({ challenge: c.token, answer: answer }); });
			});
		});
		this.pow.catch(function () { self.pow = null; });
		return this.pow;
	};

	Widget.prototype.draw = function () {
		var self = this, cfg = this.cfg, look = cfg.look;
		var root = this.mount.attachShadow ? this.mount.attachShadow({ mode: 'closed' }) : this.mount;
		if (root.adoptedStyleSheets !== undefined && typeof CSSStyleSheet === 'function') {
			try {
				var sheet = new CSSStyleSheet();
				sheet.replaceSync(CSS);
				root.adoptedStyleSheets = [sheet];
			} catch (e) {
				root.appendChild(el('style', '', CSS));
			}
		} else root.appendChild(el('style', '', CSS));
		var w = el('div', 'w ' + look.theme + (look.position === 'start' ? ' start' : '') + (look.show_on_mobile ? '' : ' nomobile') + ' ' + look.animation);
		w.style.setProperty('--c', look.color);
		// The page has loaded its own font: the widget asks nobody for it
		if (look.font === 'website') w.style.setProperty('--f', getComputedStyle(document.body).fontFamily);
		if (look.font === 'serif') w.style.setProperty('--f', 'ui-serif,Georgia,Cambria,serif');
		if (look.font === 'ibm_plex_sans') {
			// The page gets the font under a name of the widget's own: a
			// shadow root cannot bring one along.
			var css = el('link');
			css.rel = 'stylesheet';
			css.href = this.base + '/widget/v1/font.css';
			document.head.appendChild(css);
			w.style.setProperty('--f', 'NeoPBXWidget');
		}
		w.setAttribute('dir', RTL[cfg.language] ? 'rtl' : 'ltr');
		w.setAttribute('lang', cfg.language);
		var title = cfg.texts.title || this.t('title');
		var launcher = el('button', 'l');
		launcher.type = 'button';
		launcher.setAttribute('aria-expanded', 'false');
		launcher.setAttribute('aria-label', this.t('open'));
		if (cfg.icon) {
			var icon = el('img');
			icon.alt = '';
			icon.crossOrigin = 'anonymous';
			icon.onerror = function () { icon.replaceWith(svg(BUBBLE)); };
			icon.src = this.iconURL(cfg.icon);
			launcher.appendChild(icon);
		} else launcher.appendChild(svg(BUBBLE));
		if (look.style === 'bar') launcher.appendChild(el('span', '', title));
		var panel = el('div', 'p');
		panel.hidden = true;
		panel.setAttribute('role', 'dialog');
		panel.setAttribute('aria-label', title);
		var head = el('div', 'h');
		head.appendChild(el('h2', '', title));
		var close = el('button', 'x', '×');
		close.type = 'button';
		close.setAttribute('aria-label', this.t('close'));
		head.appendChild(close);
		this.body = el('div', 'b');
		this.log = el('div', 'b');
		this.log.setAttribute('role', 'log');
		this.log.setAttribute('aria-live', 'polite');
		this.log.setAttribute('aria-label', this.t('messages'));
		this.log.style.padding = '0';
		this.log.style.overflow = 'visible';
		this.callBar = el('div', 'cb');
		this.callBar.hidden = true;
		this.foot = el('div', '');
		panel.appendChild(head);
		panel.appendChild(this.body);
		panel.appendChild(this.callBar);
		panel.appendChild(this.foot);
		w.appendChild(panel);
		w.appendChild(launcher);
		root.appendChild(w);
		this.panel = panel;
		this.launcher = launcher;
		function toggle(open) {
			panel.hidden = !open;
			launcher.setAttribute('aria-expanded', String(open));
			if (open) {
				self.open();
				var f = panel.querySelector('textarea,input,button.pr');
				if (f) f.focus();
			} else launcher.focus();
		}
		launcher.addEventListener('click', function () { toggle(panel.hidden); });
		close.addEventListener('click', function () { toggle(false); });
		panel.addEventListener('keydown', function (e) {
			if (e.key === 'Escape') toggle(false);
		});
		if (this.token) toggle(true);
		// A call goes on in the page that is loaded next.
		var key = this.tokenKey + ':call', kept = JSON.parse(store(key) || '{}');
		store(key, null);
		window.addEventListener('pagehide', function () {
			var c = self.saveCall && self.saveCall();
			if (c) store(key, JSON.stringify({ at: Date.now(), call: c }));
		});
		if (this.token && Date.now() - kept.at < 10000) this.call(kept.call);
	};

	Widget.prototype.iconURL = function (version) { return this.api + 'icon?v=' + version; };

	// picture is the address of an agent's picture, asked for once: the
	// server answers it to this chat only, so it comes as a blob.
	Widget.prototype.picture = function (id) {
		var known = this.pictures || (this.pictures = {});
		return known[id] || (known[id] = fetch(this.api + 'picture', {
			method: 'POST', mode: 'cors', credentials: 'omit', headers: { 'Content-Type': 'text/plain;charset=UTF-8' },
			body: JSON.stringify({ token: this.token, picture: id })
		}).then(function (r) {
			if (!r.ok) throw new Error('picture');
			return r.blob();
		}).then(function (b) { return URL.createObjectURL(b); }));
	};

	// face puts an agent's picture before their name; without it the name
	// stands alone.
	Widget.prototype.face = function (name, id) {
		var img = el('img');
		function gone() { img.remove(); }
		img.alt = '';
		img.onerror = gone;
		name.insertBefore(img, name.firstChild);
		this.picture(id).then(function (url) { img.src = url; }, gone);
	};

	// faceless takes an agent's picture off their earlier answers: they do not
	// want it shown any more.
	Widget.prototype.faceless = function (author) {
		this.log.querySelectorAll('.a img').forEach(function (img) {
			if (img.parentNode.textContent === author) img.remove();
		});
	};

	// open shows what fits: the running chat, the pre-chat form, or the
	// offline form.
	Widget.prototype.open = function () {
		if (this.opened) return;
		this.opened = true;
		var cfg = this.cfg;
		this.body.textContent = '';
		if (cfg.texts.privacy_notice) this.body.appendChild(el('p', 'n', cfg.texts.privacy_notice));
		if (this.token) {
			this.body.appendChild(this.log);
			this.composer();
			this.poll();
			return;
		}
		if (cfg.busy) {
			// As many visitors wait as the widget holds: no new chat, but a
			// message of the offline form, which has room of its own.
			this.body.appendChild(el('p', '', this.t('busy')));
			if (cfg.offline_form) this.offlineForm();
			return;
		}
		if (!cfg.online) {
			this.body.appendChild(el('p', '', cfg.texts.greeting_offline || this.t('greeting_offline')));
			if (cfg.offline_form) this.offlineForm();
			return;
		}
		this.body.appendChild(el('p', '', cfg.texts.greeting_online || this.t('greeting_online')));
		this.body.appendChild(this.log);
		this.challenge();
		this.prechat();
	};

	Widget.prototype.field = function (form, name, state, type) {
		if (state === 'off') return null;
		var label = el('label', '', this.t(name) + (state === 'required' ? '' : ' (' + this.t('optional') + ')'));
		var input = el(type === 'textarea' ? 'textarea' : 'input');
		if (type !== 'textarea') input.type = type;
		input.name = name;
		if (state === 'required') input.required = true;
		input.autocomplete = name === 'phone' ? 'tel' : name;
		label.appendChild(input);
		form.appendChild(label);
		return input;
	};

	Widget.prototype.reason = function (err) {
		var code = (err && err.code) || '';
		return FILE_ERRORS[code] || (code === 'widget_rate_limited' ? 'error_rate' : code === 'widget_busy' ? 'busy' :
			code === 'widget_offline' ? 'error_offline' : code === 'widget_session_not_found' ? 'error_ended' : 'error_generic');
	};

	Widget.prototype.error = function (where, err) {
		if (err && err.code === 'widget_session_not_found' && !this.ended) return this.lost();
		var p = where.querySelector('.e') || el('p', 'e');
		p.setAttribute('role', 'alert');
		p.textContent = this.tf(this.reason(err));
		where.appendChild(p);
	};

	Widget.prototype.page = function () {
		return { page_url: location.href.slice(0, 1000), page_title: document.title.slice(0, 200) };
	};

	// prechat asks the fields the widget wants with the first message.
	Widget.prototype.prechat = function () {
		var self = this, p = this.cfg.prechat;
		var form = el('form');
		form.noValidate = false;
		var name = this.field(form, 'name', p.name, 'text');
		var email = this.field(form, 'email', p.email, 'email');
		var phone = this.field(form, 'phone', p.phone, 'tel');
		var msg = this.field(form, 'message', 'required', 'textarea');
		msg.maxLength = this.cfg.max_message_runes;
		msg.value = this.draft || '';
		this.draft = '';
		var send = el('button', 'pr', this.t('start'));
		send.type = 'submit';
		form.appendChild(send);
		this.foot.textContent = '';
		this.foot.appendChild(form);
		form.style.padding = '8px 16px';
		form.addEventListener('submit', function (e) {
			e.preventDefault();
			send.disabled = true;
			send.textContent = self.t('checking');
			self.challenge().then(function (c) {
				var body = self.page();
				body.challenge = c.challenge;
				body.answer = c.answer;
				body.referrer = document.referrer.slice(0, 1000);
				body.language = self.cfg.language;
				body.text = msg.value;
				if (name) body.name = name.value;
				if (email) body.email = email.value;
				if (phone) body.phone = phone.value;
				self.pow = null;
				return self.post('sessions', body);
			}).then(function (s) {
				self.token = s.token;
				store(self.tokenKey, s.token);
				self.composer();
				self.poll();
			}).catch(function (err) {
				self.pow = null;
				if (err && err.code === 'widget_offline' && self.cfg.offline_form) {
					// Nobody takes the chat now (or the day's chats are
					// used up): the message goes through the offline form.
					self.foot.textContent = '';
					self.body.appendChild(el('p', '', self.t('error_offline')));
					self.offlineForm(msg.value);
					return;
				}
				send.disabled = false;
				send.textContent = self.t('start');
				self.error(form, err);
				self.challenge();
			});
		});
	};

	// composer is the box for the next message, with its files and the
	// call and end buttons.
	Widget.prototype.composer = function () {
		var self = this, files = this.cfg.files || {};
		this.foot.textContent = '';
		this.uploads = [];
		var actions = el('div', 'row');
		actions.style.padding = '0 8px';
		if (this.cfg.call_online) {
			// While the offer of a call shows, this is the primary button.
			var call = el('button', this.offerLine ? 'pr' : 'se', this.t('call'));
			call.type = 'button';
			call.addEventListener('click', function () { self.call(); });
			actions.appendChild(call);
			this.callButton = call;
		}
		var end = el('button', 'se', this.t('end_chat'));
		end.type = 'button';
		end.addEventListener('click', function () {
			self.post('end', { token: self.token }).then(function () { self.finish(); }, function (err) { self.error(self.foot, err); });
		});
		actions.appendChild(end);
		var form = el('form', 'f');
		var box = el('textarea');
		box.rows = 1;
		box.maxLength = this.cfg.max_message_runes;
		box.placeholder = this.t('message_placeholder');
		box.setAttribute('aria-label', this.t('message'));
		var send = el('button', 'pr', this.t('send'));
		send.type = 'submit';
		this.box = box;
		this.sendButton = send;
		this.fileList = el('ul', 'fl');
		this.fileList.hidden = true;
		this.fileList.setAttribute('aria-label', this.t('file_list'));
		if (files.enabled) {
			var attach = el('button', 'at');
			attach.type = 'button';
			attach.setAttribute('aria-label', this.t('file_attach'));
			attach.appendChild(svg(CLIP));
			form.appendChild(attach);
		}
		form.appendChild(box);
		form.appendChild(send);
		if (files.enabled) {
			// After the box, so opening the panel focuses the box.
			var pick = el('input');
			pick.type = 'file';
			pick.multiple = true;
			pick.hidden = true;
			pick.tabIndex = -1;
			pick.accept = files.types.join(',');
			form.appendChild(pick);
			attach.addEventListener('click', function () { pick.click(); });
			pick.addEventListener('change', function () {
				self.attach(pick.files);
				pick.value = '';
			});
		}
		box.addEventListener('keydown', function (e) {
			if (e.key === 'Enter' && !e.shiftKey) {
				e.preventDefault();
				form.requestSubmit ? form.requestSubmit() : send.click();
			}
		});
		form.addEventListener('submit', function (e) {
			e.preventDefault();
			var text = box.value.trim(), ids = [];
			self.uploads.forEach(function (u) { if (u.state === 'ok') ids.push(u.id); });
			if ((!text && !ids.length) || self.sending || self.busy()) return;
			var body = { token: self.token, text: text };
			if (ids.length) body.files = ids;
			self.sending = true;
			self.sync();
			self.post('messages', body).then(function (m) {
				box.value = '';
				self.sending = false;
				self.uploads.forEach(function (u) { u.li.remove(); });
				self.uploads = [];
				self.sync();
				var p = self.foot.querySelector('.e');
				if (p) p.remove();
				self.show([m]);
				box.focus();
			}, function (err) {
				self.sending = false;
				self.sync();
				self.error(self.foot, err);
			});
		});
		this.foot.appendChild(actions);
		this.foot.appendChild(this.fileList);
		this.foot.appendChild(form);
		if (this.body.lastChild !== this.log && !this.log.parentNode) this.body.appendChild(this.log);
	};

	// busy reports a file that is still uploading.
	Widget.prototype.busy = function () {
		return this.uploads.some(function (u) { return u.state === 'up'; });
	};

	Widget.prototype.sync = function () {
		this.sendButton.disabled = !!this.sending || this.busy();
		this.fileList.hidden = !this.uploads.length;
	};

	// attach checks the files the visitor chose and uploads those the
	// chat takes; each shows as a line with its state until it is sent or
	// removed. Refused ones say why.
	Widget.prototype.attach = function (list) {
		var f = this.cfg.files;
		this.uploads = this.uploads.filter(function (u) {
			if (u.state !== 'bad') return true;
			u.li.remove();
			return false;
		});
		for (var i = 0; i < list.length; i++) {
			var file = list[i], dot = file.name.lastIndexOf('.'), ext = dot > 0 ? file.name.slice(dot).toLowerCase() : '';
			var taken = this.uploads.filter(function (x) { return x.state !== 'bad'; }).length, u = this.line(file);
			if (f.types.indexOf(ext) < 0) this.fail(u, 'file_type');
			else if (file.size > f.max_bytes) this.fail(u, 'file_too_large');
			else if (taken >= f.max_per_message) this.fail(u, 'file_max');
			else this.upload(u, file);
		}
		this.sync();
	};

	// line shows a file the visitor chose, with a button that removes it.
	Widget.prototype.line = function (file) {
		var self = this, u = { name: file.name, state: 'up', li: el('li') };
		u.st = el('span', 'fs', this.t('file_uploading'));
		var rm = el('button', 'x', '×');
		rm.type = 'button';
		rm.setAttribute('aria-label', this.tf('file_remove', file.name));
		rm.addEventListener('click', function () {
			if (u.ctl) u.ctl.abort();
			u.li.remove();
			self.uploads.splice(self.uploads.indexOf(u), 1);
			self.sync();
			self.box.focus();
		});
		u.li.appendChild(el('span', 'fn', file.name));
		u.li.appendChild(u.st);
		u.li.appendChild(rm);
		this.uploads.push(u);
		this.fileList.appendChild(u.li);
		return u;
	};

	Widget.prototype.fail = function (u, key) {
		u.state = 'bad';
		u.li.removeAttribute('aria-busy');
		u.st.className = 'e';
		u.st.setAttribute('role', 'alert');
		u.st.textContent = this.tf(key);
	};

	// upload queues a file: the server reads one upload of an address at
	// a time.
	Widget.prototype.upload = function (u, file) {
		u.file = file;
		u.li.setAttribute('aria-busy', 'true');
		this.next();
	};

	// next sends the next queued file: the token first, then the file, as
	// a form the browser sends without a preflight.
	Widget.prototype.next = function () {
		var self = this, u = null;
		for (var i = 0; i < this.uploads.length; i++) {
			if (this.uploads[i].run) return;
			if (!u && this.uploads[i].state === 'up') u = this.uploads[i];
		}
		if (!u) return;
		var form = new FormData();
		form.append('token', this.token);
		form.append('file', u.file, u.file.name);
		u.run = true;
		u.ctl = typeof AbortController === 'function' ? new AbortController() : null;
		this.send('files', { body: form, signal: u.ctl && u.ctl.signal }).then(function (d) {
			u.state = 'ok';
			u.id = d.id;
			u.li.removeAttribute('aria-busy');
			u.st.textContent = self.size(d.size_bytes);
		}, function (err) {
			if (u.ctl && u.ctl.signal.aborted) return;
			self.fail(u, self.reason(err));
			if (err.code === 'widget_session_not_found') self.lost();
		}).then(function () {
			u.run = false;
			u.file = null;
			self.sync();
			self.next();
		});
	};

	// show adds messages to the log, as text.
	Widget.prototype.show = function (list) {
		for (var i = 0; i < list.length; i++) {
			var m = list[i];
			if (this.seen && this.seen[m.id]) continue;
			(this.seen = this.seen || {})[m.id] = true;
			if (+m.id > +(this.after || 0)) this.after = m.id;
			if (m.direction === 'system') {
				if (m.code === 'missed') this.missed = true;
				this.log.appendChild(el('p', 's', this.t(m.code)));
				continue;
			}
			if (m.direction === 'out') {
				this.answered = true;
				this.unoffer();
			}
			var b = el('div', 'm ' + m.direction);
			var who = el('span', 'a', m.direction === 'in' ? this.t('you') : m.author || this.t('agent'));
			if (m.picture) this.face(who, m.picture);
			else if (m.direction === 'out') this.faceless(m.author);
			b.appendChild(who);
			if (m.text) b.appendChild(document.createTextNode(m.text));
			// The visitor's own files, by name: nothing opens them here.
			for (var j = 0; m.files && j < m.files.length; j++) {
				var line = el('span', 'mf');
				line.appendChild(svg(CLIP));
				line.appendChild(document.createTextNode(m.files[j].name + ' '));
				line.appendChild(el('span', 'fs', this.size(m.files[j].size_bytes)));
				b.appendChild(line);
			}
			this.log.appendChild(b);
		}
		this.body.scrollTop = this.body.scrollHeight;
	};

	Widget.prototype.poll = function () {
		var self = this;
		if (this.polling || !this.token) return;
		this.polling = true;
		var delay = 1000;
		function next() {
			if (!self.token) {
				self.polling = false;
				return;
			}
			var body = self.page(), token = self.token;
			body.token = token;
			body.after_id = self.after;
			self.post('poll', body).then(function (p) {
				delay = 1000;
				self.show(p.messages);
				self.offer(p.messages, p.waiting);
				if (p.ended) {
					self.polling = false;
					self.finish();
					return;
				}
				next();
			}, function (err) {
				if (err.code === 'widget_session_not_found') {
					if (self.token !== token) return next();
					self.polling = false;
					self.lost();
					return;
				}
				delay = Math.min(delay * 2, 30000);
				setTimeout(next, delay);
			});
		}
		next();
	};

	// The offer of a call (#516) keeps, per chat and in this tab like the
	// token, when the visitor's first message was sent, in this browser's
	// clock, or that the offer was shown: "<token> <ms>" or "<token> shown".
	Widget.prototype.offerMark = function (value) {
		var k = this.tokenKey + ':offer';
		if (value !== undefined) return store(k, value === null ? null : this.token + ' ' + value);
		var v = (store(k) || '').split(' ');
		return v[0] === this.token ? v[1] || '' : '';
	};

	// offer shows, offer_call_after_seconds after the visitor's first
	// message and while no agent wrote, one line of text and the call
	// button as the primary one, once per chat. The first message's server time becomes a time of this
	// browser through the newest server time at hand (the newest message
	// stands for now), so a browser clock that is off does not count; a
	// reload reads the time back.
	Widget.prototype.offer = function (list, waiting) {
		var self = this, secs = this.cfg.offer_call_after_seconds || 0, mark = this.offerMark();
		if (!mark) {
			var first = 0, newest = 0;
			for (var i = 0; i < list.length; i++) {
				var t = Date.parse(list[i].created_at) || 0;
				if (!first && list[i].direction === 'in') first = t;
				if (t > newest) newest = t;
			}
			if (first) this.offerMark(mark = String(Date.now() - (newest - first)));
		}
		if (!secs || !this.cfg.call_online || !waiting || this.answered || this.ended || this.offerTimer || !+mark) return;
		this.offerTimer = setTimeout(function () {
			self.offerTimer = null;
			if (self.answered || self.ended) return;
			self.offerMark('shown');
			// The offer is a line of text; the composer's call button turns
			// into the primary one while it shows.
			var line = el('p', 'o', self.t('offer_call'));
			self.offerLine = line;
			self.log.appendChild(line);
			if (self.callButton) self.callButton.className = 'pr';
			self.body.scrollTop = self.body.scrollHeight;
		}, Math.max(0, +mark + secs * 1000 - Date.now()));
	};

	// unoffer takes the offer back: an agent wrote, the chat ended or the
	// visitor called.
	Widget.prototype.unoffer = function () {
		clearTimeout(this.offerTimer);
		this.offerTimer = null;
		if (this.offerLine) this.offerLine.remove();
		this.offerLine = null;
		if (this.callButton) this.callButton.className = 'se';
	};

	Widget.prototype.reset = function () {
		this.offerMark(null);
		this.token = '';
		store(this.tokenKey, null);
	};

	// lost says that the server does not know the chat any more. What the
	// visitor was writing goes into the next chat; a call goes on.
	Widget.prototype.lost = function () {
		if (this.ended) return;
		this.ended = true;
		this.unoffer();
		this.draft = this.box ? this.box.value : '';
		this.uploads = [];
		this.reset();
		this.foot.textContent = '';
		var p = el('p', 'e', this.t('error_ended'));
		p.setAttribute('role', 'alert');
		p.style.margin = '8px 16px';
		this.foot.appendChild(p);
		this.again();
	};

	// finish shows the end: rating and transcript.
	Widget.prototype.finish = function () {
		var self = this;
		if (this.ended) return;
		this.ended = true;
		this.unoffer();
		var token = this.token;
		this.reset();
		if (this.hangup) this.hangup();
		this.foot.textContent = '';
		if (this.missed && this.cfg.offline_form) {
			// Nobody answered in time: a message instead.
			this.missed = false;
			this.offlineForm();
			return;
		}
		var box = el('form');
		box.style.padding = '8px 16px';
		if (this.cfg.ratings_enabled && this.answered) {
			var q = el('p', '', this.t('rate_question'));
			q.id = 'rq';
			box.appendChild(q);
			var row = el('div', 'row');
			row.setAttribute('role', 'group');
			row.setAttribute('aria-labelledby', 'rq');
			['good', 'bad'].forEach(function (r) {
				var b = el('button', 'se', self.t('rate_' + r));
				b.type = 'button';
				b.setAttribute('aria-pressed', 'false');
				b.addEventListener('click', function () {
					self.rating = r;
					row.querySelectorAll('button').forEach(function (x) { x.setAttribute('aria-pressed', String(x === b)); });
				});
				row.appendChild(b);
			});
			box.appendChild(row);
			var comment = this.field(box, 'comment', 'optional', 'textarea');
			var send = el('button', 'pr', this.t('rate_send'));
			send.type = 'submit';
			box.appendChild(send);
			box.addEventListener('submit', function (e) {
				e.preventDefault();
				if (!self.rating) return;
				self.post('rating', { token: token, rating: self.rating, comment: comment.value }).then(function () {
					box.textContent = '';
					box.appendChild(el('p', 's', self.t('rate_thanks')));
				}, function (err) { self.error(box, err); });
			});
		}
		this.foot.appendChild(box);
		if (this.cfg.transcript_enabled && this.answered) {
			var tf = el('form');
			tf.style.padding = '0 16px 8px';
			var mail = this.field(tf, 'transcript_email', 'required', 'email');
			var go = el('button', 'se', this.t('transcript'));
			go.type = 'submit';
			tf.appendChild(go);
			tf.addEventListener('submit', function (e) {
				e.preventDefault();
				self.post('transcript', { token: token, email: mail.value, language: self.cfg.language }).then(function () {
					tf.textContent = '';
					tf.appendChild(el('p', 's', self.t('transcript_sent')));
				}, function (err) { self.error(tf, err); });
			});
			this.foot.appendChild(tf);
		}
		this.again();
	};

	// again offers a new chat.
	Widget.prototype.again = function () {
		var self = this;
		var again = el('button', 'se', this.t('new_chat'));
		again.type = 'button';
		again.style.margin = '0 16px 8px';
		again.addEventListener('click', function () {
			self.ended = false;
			self.opened = false;
			self.after = '';
			self.seen = {};
			self.answered = false;
			self.rating = '';
			self.log.textContent = '';
			self.open();
		});
		this.foot.appendChild(again);
	};

	// offlineForm asks for a message instead of a chat; text is what the
	// visitor wrote already.
	Widget.prototype.offlineForm = function (text) {
		var self = this, p = this.cfg.prechat;
		var form = el('form');
		var name = this.field(form, 'name', 'required', 'text');
		var email = this.field(form, 'email', 'required', 'email');
		var phone = this.field(form, 'phone', p.phone === 'off' ? 'off' : 'optional', 'tel');
		var msg = this.field(form, 'message', 'required', 'textarea');
		msg.maxLength = this.cfg.max_message_runes;
		msg.rows = 4;
		if (text) msg.value = text;
		var send = el('button', 'pr', this.t('offline_send'));
		send.type = 'submit';
		form.appendChild(send);
		this.body.appendChild(form);
		this.challenge();
		form.addEventListener('submit', function (e) {
			e.preventDefault();
			send.disabled = true;
			self.challenge().then(function (c) {
				var body = self.page();
				body.challenge = c.challenge;
				body.answer = c.answer;
				body.name = name.value;
				body.email = email.value;
				if (phone) body.phone = phone.value;
				body.text = msg.value;
				body.language = self.cfg.language;
				self.pow = null;
				return self.post('offline', body);
			}).then(function () {
				form.textContent = '';
				var done = el('p', '', self.t('offline_sent'));
				done.setAttribute('role', 'status');
				form.appendChild(done);
			}, function (err) {
				self.pow = null;
				send.disabled = false;
				self.error(form, err);
				self.challenge();
			});
		});
	};

	// call loads the call script and calls the widget's destination, or goes
	// on with the call of the page before (saved).
	Widget.prototype.call = function (saved) {
		var self = this;
		if (this.inCall) return;
		this.inCall = true;
		// A visitor who called needs no offer of a call any more.
		this.unoffer();
		this.offerMark('shown');
		if (this.callButton) this.callButton.disabled = true;
		var bar = this.callBar;
		bar.textContent = '';
		bar.hidden = false;
		var state = el('span', 'st', saved ? this.t('reconnecting') : this.t('calling'));
		state.setAttribute('role', 'status');
		var mute = el('button', 'se', this.t('mute'));
		mute.type = 'button';
		mute.setAttribute('aria-pressed', 'false');
		var hang = el('button', 'pr', this.t('hang_up'));
		hang.type = 'button';
		hang.style.background = '#b3261e';
		bar.appendChild(state);
		bar.appendChild(mute);
		bar.appendChild(hang);
		// Until the call script runs there is nothing to hang up or mute:
		// both are remembered here.
		var ctl = null, over = false, muted = !!(saved && saved.muted);
		if (muted) press(true);
		function done(key) {
			if (over) return;
			over = true;
			state.textContent = self.t(key);
			self.inCall = false;
			self.hangup = null;
			self.saveCall = null;
			mute.remove();
			hang.remove();
			if (self.callButton) self.callButton.disabled = false;
		}
		function back() { return self.post('call', { token: self.token, back: true }); }
		function press(on) {
			mute.setAttribute('aria-pressed', String(on));
			mute.textContent = on ? self.t('unmute') : self.t('mute');
		}
		this.hangup = function () { if (ctl) ctl.hangup(); else done('call_ended'); };
		this.saveCall = function () { return ctl ? ctl.save() : saved; };
		hang.addEventListener('click', function () { self.hangup(); });
		mute.addEventListener('click', function () {
			var on = mute.getAttribute('aria-pressed') !== 'true';
			press(on);
			muted = on;
			if (ctl) ctl.mute(on);
		});
		this.loadCall().then(function (lib) {
			if (over) return;
			return (saved ? Promise.resolve(null) : self.post('call', { token: self.token })).then(function (g) {
				if (over) return;
				ctl = lib.start({
					base: self.base, grant: g, saved: saved, back: back,
					onstate: function (s) {
						var say = { ringing: self.t('call_ringing'), connected: self.t('call_connected'), reconnecting: self.t('reconnecting') }[s];
						if (say) state.textContent = say;
						else if (s === 'ended') done('call_ended');
						else if (s === 'mic_denied') done('mic_denied');
						else if (s === 'failed') done('call_failed');
					}
				});
				ctl.mute(muted);
			});
		}).catch(function (err) {
			done(err && err.code === 'widget_busy' ? 'error_busy' : 'call_failed');
		});
	};

	Widget.prototype.loadCall = function () {
		var base = this.base;
		if (window.NeoPBXWidgetCall) return Promise.resolve(window.NeoPBXWidgetCall);
		return new Promise(function (resolve, reject) {
			var s = document.createElement('script');
			s.src = base + '/widget/v1/call.js';
			s.async = true;
			s.onload = function () { window.NeoPBXWidgetCall ? resolve(window.NeoPBXWidgetCall) : reject(new Error('call')); };
			s.onerror = function () { reject(new Error('call')); };
			document.head.appendChild(s);
		});
	};

	function boot() {
		var scripts = document.querySelectorAll('script[data-neopbx-widget]');
		var started = window.__neopbxWidgets || (window.__neopbxWidgets = {});
		for (var i = 0; i < scripts.length; i++) {
			var s = scripts[i], key = s.getAttribute('data-neopbx-widget');
			if (!key || started[key] || !s.src) continue;
			started[key] = true;
			var mount = document.createElement('div');
			mount.setAttribute('data-neopbx-widget-host', '');
			document.body.appendChild(mount);
			new Widget(new URL(s.src, location.href).origin, key, mount).start().catch(function () {
				mount.remove();
			});
		}
	}

	window.NeoPBXWidget = { pickLanguage: pickLanguage, sha256: sha256, zeroBits: zeroBits, solve: solve, Widget: Widget, boot: boot };
	if (!window.__neopbxWidgetNoBoot) {
		if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', boot);
		else boot();
	}
})();
