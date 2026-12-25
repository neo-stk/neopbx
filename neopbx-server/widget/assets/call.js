/*! NeoPBX live chat widget, the call. AGPL-3.0. docs/live-chat.md */
(function () {
	'use strict';

	// One audio call from the browser to the widget's destination, over the
	// guest socket with a one-time grant. A small SIP client: it sends one
	// INVITE to "call", answers what Asterisk asks inside the call (BYE,
	// OPTIONS, a refresh), and ends with BYE or CANCEL. No registration, no
	// credentials: the grant opened the socket, and the server lets
	// nothing else through.

	function rand(n) {
		var a = new Uint8Array(n), s = '', abc = 'abcdefghijklmnopqrstuvwxyz0123456789';
		crypto.getRandomValues(a);
		for (var i = 0; i < n; i++) s += abc[a[i] % abc.length];
		return s;
	}

	function bytes(s) {
		return new TextEncoder().encode(s).length;
	}

	// parse reads a SIP message into its first line, headers (lower case
	// names, the compact forms expanded) and body.
	var COMPACT = { f: 'from', t: 'to', i: 'call-id', v: 'via', m: 'contact', l: 'content-length', c: 'content-type' };
	function parse(text) {
		var cut = text.indexOf('\r\n\r\n');
		var head = cut < 0 ? text : text.slice(0, cut);
		var body = cut < 0 ? '' : text.slice(cut + 4);
		var lines = head.split('\r\n');
		var msg = { first: lines[0], headers: {}, body: body };
		for (var i = 1; i < lines.length; i++) {
			var at = lines[i].indexOf(':');
			if (at < 0) continue;
			var name = lines[i].slice(0, at).trim().toLowerCase();
			name = COMPACT[name] || name;
			(msg.headers[name] = msg.headers[name] || []).push(lines[i].slice(at + 1).trim());
		}
		var m = /^SIP\/2\.0 (\d{3})/.exec(msg.first);
		if (m) msg.status = +m[1];
		else msg.method = msg.first.split(' ')[0];
		return msg;
	}

	function h(msg, name) {
		var v = msg.headers[name];
		return v ? v[0] : '';
	}

	function uriOf(contact) {
		var m = /<([^>]+)>/.exec(contact);
		return m ? m[1] : contact.split(';')[0];
	}

	function start(o) {
		var g = o.grant, host = new URL(o.base).hostname, user = g.user;
		var callID = rand(20), tag = rand(10), branch = 'z9hG4bK' + rand(12), via = rand(10) + '.invalid';
		var from = '<sip:' + user + '@' + host + '>;tag=' + tag;
		var target = 'sip:' + g.target + '@' + host;
		var toHeader = '<' + target + '>';
		var remote = target, cseq = 1, state = 'new', ws = null, pc = null, mic = null, audio = null, done = false, muted = false, answered = false;

		function emit(s) {
			if (state === s) return;
			state = s;
			try { o.onstate(s); } catch (e) { /* the page's handler */ }
		}

		function send(text) {
			if (ws && ws.readyState === 1) ws.send(text);
		}

		function request(method, uri, num, extra, sdp, br) {
			var lines = [method + ' ' + uri + ' SIP/2.0', 'Via: SIP/2.0/WSS ' + via + ';branch=' + (br || 'z9hG4bK' + rand(12)),
				'Max-Forwards: 70', 'From: ' + from, 'To: ' + toHeader, 'Call-ID: ' + callID, 'CSeq: ' + num + ' ' + method];
			lines = lines.concat(extra || []);
			if (sdp) lines.push('Content-Type: application/sdp');
			lines.push('Content-Length: ' + (sdp ? bytes(sdp) : 0));
			send(lines.join('\r\n') + '\r\n\r\n' + (sdp || ''));
		}

		function reply(req, code, reason, sdp) {
			var lines = ['SIP/2.0 ' + code + ' ' + reason];
			(req.headers.via || []).forEach(function (v) { lines.push('Via: ' + v); });
			lines.push('From: ' + h(req, 'from'), 'To: ' + h(req, 'to'), 'Call-ID: ' + h(req, 'call-id'), 'CSeq: ' + h(req, 'cseq'));
			if (sdp) lines.push('Contact: <sip:' + user + '@' + via + ';transport=ws>', 'Content-Type: application/sdp');
			lines.push('Content-Length: ' + (sdp ? bytes(sdp) : 0));
			send(lines.join('\r\n') + '\r\n\r\n' + (sdp || ''));
		}

		function finish(s) {
			if (done) return;
			done = true;
			if (mic) mic.getTracks().forEach(function (t) { t.stop(); });
			if (pc) pc.close();
			if (audio) audio.srcObject = null;
			setTimeout(function () { if (ws) ws.close(); }, 500);
			emit(s);
		}

		function hush() {
			if (mic) mic.getAudioTracks().forEach(function (t) { t.enabled = !muted; });
		}

		function gathered() {
			return new Promise(function (resolve) {
				if (pc.iceGatheringState === 'complete') return resolve();
				var t = setTimeout(resolve, 2000);
				pc.addEventListener('icegatheringstatechange', function () {
					if (pc.iceGatheringState === 'complete') { clearTimeout(t); resolve(); }
				});
			});
		}

		function answerSDP(sdp) {
			if (!sdp || pc.signalingState !== 'have-local-offer') return Promise.resolve();
			return pc.setRemoteDescription({ type: 'answer', sdp: sdp });
		}

		function onMessage(text) {
			if (typeof text !== 'string' || !text.trim()) return;
			var msg = parse(text);
			if (msg.status) {
				var method = h(msg, 'cseq').split(' ')[1];
				if (method !== 'INVITE') return;
				if (msg.status < 200) {
					if (msg.status === 180 || msg.status === 183) emit('ringing');
					answerSDP(msg.body);
					return;
				}
				toHeader = h(msg, 'to');
				if (msg.status < 300) {
					answered = true;
					if (h(msg, 'contact')) remote = uriOf(h(msg, 'contact'));
					request('ACK', remote, 1);
					if (done) {
						request('BYE', remote, ++cseq);
						return;
					}
					answerSDP(msg.body).then(function () { emit('connected'); }, function () {
						request('BYE', remote, ++cseq);
						finish('failed');
					});
					return;
				}
				request('ACK', target, 1, null, null, branch);
				finish(msg.status === 487 ? 'ended' : 'failed');
				return;
			}
			if (msg.method === 'BYE') {
				reply(msg, 200, 'OK');
				finish('ended');
			} else if (msg.method === 'OPTIONS' || msg.method === 'UPDATE') {
				reply(msg, 200, 'OK');
			} else if (msg.method === 'INVITE') {
				// A refresh inside the call, with or without a new offer.
				var p = msg.body ? pc.setRemoteDescription({ type: 'offer', sdp: msg.body }).then(function () {
					return pc.createAnswer();
				}).then(function (a) { return pc.setLocalDescription(a); }) : Promise.resolve();
				p.then(function () { reply(msg, 200, 'OK', pc.localDescription.sdp); }, function () { reply(msg, 488, 'Not Acceptable Here'); });
			} else if (msg.method === 'CANCEL' || msg.method === 'ACK') {
				return;
			} else if (msg.method) {
				reply(msg, 405, 'Method Not Allowed');
			}
		}

		navigator.mediaDevices.getUserMedia({ audio: true, video: false }).then(function (stream) {
			if (done) {
				stream.getTracks().forEach(function (t) { t.stop(); });
				return;
			}
			mic = stream;
			hush();
			pc = new RTCPeerConnection({ bundlePolicy: 'max-bundle', rtcpMuxPolicy: 'require' });
			stream.getTracks().forEach(function (t) { pc.addTrack(t, stream); });
			audio = new Audio();
			audio.autoplay = true;
			pc.addEventListener('track', function (e) {
				audio.srcObject = e.streams[0] || new MediaStream([e.track]);
				var played = audio.play();
				if (played && played.catch) played.catch(function () { /* autoplay held back until the next click */ });
			});
			if (o.onpeer) o.onpeer(pc, audio);
			return pc.createOffer({ offerToReceiveAudio: true }).then(function (offer) {
				return pc.setLocalDescription(offer);
			}).then(gathered).then(function () {
				if (done) return;
				var url = o.base.replace(/^http/, 'ws') + g.socket_path + '?grant=' + encodeURIComponent(g.token);
				ws = new WebSocket(url, 'sip');
				ws.onmessage = function (e) { onMessage(e.data); };
				ws.onclose = function () { finish(state === 'connected' ? 'ended' : 'failed'); };
				ws.onopen = function () {
					if (done) return ws.close();
					emit('calling');
					request('INVITE', target, 1, ['Contact: <sip:' + user + '@' + via + ';transport=ws>', 'Allow: INVITE, ACK, CANCEL, BYE, OPTIONS, UPDATE'],
						pc.localDescription.sdp, branch);
				};
			});
		}, function () {
			finish('mic_denied');
		}).catch(function () {
			finish('failed');
		});

		return {
			hangup: function () {
				if (done) return;
				if (answered) request('BYE', remote, ++cseq);
				else if (ws && ws.readyState === 1) request('CANCEL', target, 1, null, null, branch);
				finish('ended');
			},
			mute: function (on) {
				muted = on;
				hush();
			},
			state: function () { return state; }
		};
	}

	window.NeoPBXWidgetCall = { start: start, parse: parse };
})();
