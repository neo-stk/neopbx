/*
 * sipcore: the native SIP engine of the NeoPBX apps, a C interface over
 * baresip and libre that Dart reaches through FFI.
 *
 * One engine runs per process, on its own thread. Every function here may
 * be called from any thread: it runs on the engine thread and returns when
 * it is done there. They return 0 or an errno value.
 *
 * What happens later (a call rings, a registration fails, a lamp changes)
 * comes back as events in a queue. The notify callback says that the
 * queue holds events; sipcore_next_event takes them out, oldest first. The
 * callback runs on the engine thread and must not call back in; Dart's
 * NativeCallable.listener fits.
 *
 * A call is named by its handle "<account id>:<SIP Call-ID>", at most
 * SIPCORE_HANDLE bytes with the terminating zero.
 */
#ifndef SIPCORE_H
#define SIPCORE_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

#if defined(_WIN32) && defined(SIPCORE_BUILD)
#define SIPCORE_API __declspec(dllexport)
#elif defined(_WIN32)
#define SIPCORE_API __declspec(dllimport)
#else
#define SIPCORE_API __attribute__((visibility("default")))
#endif

#define SIPCORE_HANDLE 192

/* Engine */

typedef struct sipcore_config {
	const char *user_agent;   /* NULL: "NeoPBX" */
	const char *ca_file;      /* PEM file of trusted authorities; NULL:
				     the system's (trust.c) */
	const char *listen;       /* "address:port" to bind; NULL: any */
	int32_t loopback;         /* 1: SIP on 127.0.0.1 too (tests) */
	const char *extra;        /* more baresip configuration lines */
} sipcore_config;

SIPCORE_API int sipcore_start(const sipcore_config *config);
SIPCORE_API void sipcore_stop(void);
/* "sipcore <version> baresip <version> libre <version>" */
SIPCORE_API const char *sipcore_version(void);

/* Events */

enum sipcore_event_type {
	SIPCORE_EVENT_REGISTERING = 1,
	SIPCORE_EVENT_REGISTERED = 2,       /* status 200 */
	SIPCORE_EVENT_REGISTER_FAILED = 3,  /* status: the SIP code or 0,
					       text: why, value: enum
					       sipcore_certificate_problem */
	SIPCORE_EVENT_UNREGISTERED = 4,

	SIPCORE_EVENT_CALL_INCOMING = 10,   /* rings until answered */
	SIPCORE_EVENT_CALL_OUTGOING = 11,
	SIPCORE_EVENT_CALL_RINGING = 12,    /* 180 */
	SIPCORE_EVENT_CALL_EARLY_MEDIA = 13,
	SIPCORE_EVENT_CALL_ANSWERED = 14,
	SIPCORE_EVENT_CALL_ESTABLISHED = 15,
	SIPCORE_EVENT_CALL_CLOSED = 16,     /* status: the SIP code that
					       ended it, text: why, value:
					       enum
					       sipcore_certificate_problem */
	SIPCORE_EVENT_CALL_HELD_REMOTE = 17,
	SIPCORE_EVENT_CALL_RESUMED_REMOTE = 18,
	SIPCORE_EVENT_CALL_DTMF = 19,       /* value: the key */
	SIPCORE_EVENT_CALL_SECURE = 20,     /* text: the media encryption */
	SIPCORE_EVENT_CALL_TRANSFERRING = 21, /* the far side transferred
						 this call; text: target */
	SIPCORE_EVENT_CALL_TRANSFER_FAILED = 22,
	SIPCORE_EVENT_CALL_MEDIA_UPDATED = 23, /* text: "offer" or
						  "answer" applied */
	SIPCORE_EVENT_DTMF_SENT = 24,       /* text: the keys */

	SIPCORE_EVENT_MESSAGE_WAITING = 30, /* value: new, value2: old
					       messages, text: the body */
	SIPCORE_EVENT_DIALOG = 31,          /* busy lamp: peer_uri, text:
					       the dialog-info body */
	SIPCORE_EVENT_SUBSCRIPTION_ENDED = 32, /* peer_uri, status */

	SIPCORE_EVENT_AUDIO_ERROR = 40,
	SIPCORE_EVENT_OVERFLOW = 50,        /* value: events dropped */
};

/* Why the server's certificate was refused (TLS and WSS). Every server's
 * certificate is checked; nothing turns that off. */
enum sipcore_certificate_problem {
	SIPCORE_CERTIFICATE_OK = 0,
	SIPCORE_CERTIFICATE_NAME = 1,       /* it is another server's */
	SIPCORE_CERTIFICATE_EXPIRED = 2,    /* or not valid yet */
	SIPCORE_CERTIFICATE_AUTHORITY = 3,  /* of an unknown authority */
	SIPCORE_CERTIFICATE_OTHER = 4,
};

typedef struct sipcore_event {
	int32_t type;
	int32_t status;
	int32_t direction;                  /* 1 incoming, 2 outgoing */
	int32_t value;
	int32_t value2;
	char account[64];
	char call[SIPCORE_HANDLE];
	char peer_uri[256];
	char peer_name[128];
	char text[4096];
} sipcore_event;

/* pending: how many events the queue holds now. */
typedef void (*sipcore_notify_cb)(int32_t pending);
SIPCORE_API void sipcore_set_notify(sipcore_notify_cb cb);
/* Dart: NativeApi.initializeApiDLData once per process, then the native
 * port (ReceivePort.sendPort.nativePort) that gets the pending count as an
 * integer after each event; 0 stops it. A port whose isolate has ended
 * drops what is posted, so the engine runs on until another isolate takes
 * it over with its own port. */
SIPCORE_API int sipcore_dart_init(void *api_dl_data);
SIPCORE_API void sipcore_set_notify_port(int64_t port);
/* 1 while the engine runs, whichever isolate or thread started it. */
SIPCORE_API int sipcore_running(void);
/* 1 and the oldest event in out, or 0 when the queue is empty. */
SIPCORE_API int sipcore_next_event(sipcore_event *out);
/* The same, waiting up to timeout_ms for one (C callers and tests). */
SIPCORE_API int sipcore_wait_event(sipcore_event *out, int32_t timeout_ms);

/* Accounts */

enum sipcore_transport {
	SIPCORE_UDP = 0, SIPCORE_TCP = 1, SIPCORE_TLS = 2,
	SIPCORE_WS = 3, SIPCORE_WSS = 4,
};
enum sipcore_media_encryption {
	SIPCORE_MEDIA_PLAIN = 0,         /* RTP */
	SIPCORE_MEDIA_SDES_OPTIONAL = 1, /* SRTP offered, RTP taken */
	SIPCORE_MEDIA_SDES = 2,          /* SRTP (RTP/SAVP, a=crypto) only */
	SIPCORE_MEDIA_DTLS = 3,          /* DTLS-SRTP */
};
enum sipcore_media_nat {
	SIPCORE_NAT_NONE = 0, SIPCORE_NAT_STUN = 1, SIPCORE_NAT_TURN = 2,
	SIPCORE_NAT_ICE = 3,
};

typedef struct sipcore_account {
	const char *aor;              /* "sip:user@domain[:port]" */
	const char *display_name;
	const char *auth_user;        /* NULL: the user of aor */
	const char *password;
	const char *outbound;         /* "sip:proxy[:port]"; NULL: domain */
	int32_t transport;
	int32_t media_encryption;
	int32_t media_nat;
	const char *stun_server;      /* "stun:host:port", "turn:..." */
	const char *stun_user;
	const char *stun_password;
	const char *codecs;           /* "opus,G722,PCMU,PCMA"; NULL: all */
	int32_t register_seconds;     /* 0: no registration */
	int32_t message_waiting;      /* 1: subscribe to the message lamp */
	int32_t keepalive;            /* 1: RFC 5626 keep-alives */
	const char *audio_source;     /* "driver,device"; NULL: selected */
	const char *audio_player;
} sipcore_account;

/* id: the caller's name for it, at most 63 bytes, no ':'. */
SIPCORE_API int sipcore_account_add(const char *id,
				    const sipcore_account *account);
SIPCORE_API int sipcore_account_remove(const char *id);
SIPCORE_API int sipcore_account_register(const char *id, int32_t on);

/* Calls */

SIPCORE_API int sipcore_call_dial(const char *account, const char *uri,
				  char *call, size_t call_size);
SIPCORE_API int sipcore_call_answer(const char *call);
/* status 0: end the call (CANCEL or BYE); 486 busy, 603 decline */
SIPCORE_API int sipcore_call_hangup(const char *call, int32_t status);
SIPCORE_API int sipcore_call_hold(const char *call, int32_t hold);
SIPCORE_API int sipcore_call_mute(const char *call, int32_t mute);
/* Each key held 100 ms, 60 ms apart; DTMF_SENT when all went out. */
SIPCORE_API int sipcore_call_dtmf(const char *call, const char *keys);
SIPCORE_API int sipcore_call_transfer(const char *call, const char *uri);
/* REFER with Replaces: call's far side takes consult's place. */
SIPCORE_API int sipcore_call_attended(const char *call, const char *consult);
/* Every call in one local mix (on), or back to one call each (off). */
SIPCORE_API int sipcore_conference(int32_t on);

enum sipcore_call_state {
	SIPCORE_CALL_INCOMING = 1, SIPCORE_CALL_OUTGOING = 2,
	SIPCORE_CALL_RINGING = 3, SIPCORE_CALL_EARLY = 4,
	SIPCORE_CALL_ESTABLISHED = 5, SIPCORE_CALL_TERMINATED = 6,
};

typedef struct sipcore_call_info {
	char call[SIPCORE_HANDLE];
	char account[64];
	char peer_uri[256];
	char peer_name[128];
	char codec[32];
	int32_t state;
	int32_t direction;
	int32_t on_hold;
	int32_t muted;
	int32_t secure;               /* SRTP keys agreed */
	int32_t srate;
	int32_t duration_s;
} sipcore_call_info;

SIPCORE_API int sipcore_call_info_get(const char *call,
				      sipcore_call_info *out);
/* How many calls there are; up to max of them in out. */
SIPCORE_API int sipcore_calls(sipcore_call_info *out, int32_t max);

/* Busy lamps: dialog-info subscriptions to another extension. */
SIPCORE_API int sipcore_subscribe_dialog(const char *account,
					 const char *uri);
SIPCORE_API int sipcore_unsubscribe_dialog(const char *account,
					   const char *uri);

/* Audio */

typedef struct sipcore_audio_device {
	char driver[32];
	char name[192];
	int32_t is_default;
} sipcore_audio_device;

enum sipcore_audio_role {
	SIPCORE_AUDIO_INPUT = 0, SIPCORE_AUDIO_OUTPUT = 1,
	SIPCORE_AUDIO_RINGER = 2,
};

/* The drivers compiled in and the devices they list (some list none and
 * take "default"). Returns how many there are; up to max in out. */
SIPCORE_API int sipcore_audio_devices(int32_t role,
				      sipcore_audio_device *out, int32_t max);
/* For new calls, and for the calls running now (input and output). */
SIPCORE_API int sipcore_audio_select(int32_t role, const char *driver,
				     const char *device);
/* Echo cancellation and noise suppression (speexdsp) for the system's
 * drivers on the desktops; the phones' drivers use the system's own
 * voice processing. Takes effect for new calls and running ones. */
SIPCORE_API int sipcore_audio_processing(int32_t echo_cancel,
					 int32_t noise_suppress);

/* For tests: the test audio driver "sctest" (testaudio.c), a throwaway TLS
 * certificate of 127.0.0.1 for the listener, which this engine then trusts
 * (its key never leaves the process), or one from a PEM file (certificate
 * and key), the SIP trace on standard error. */
SIPCORE_API int sipcore_test_tone(int32_t hz);
SIPCORE_API int sipcore_test_hears(char *json, size_t size);
SIPCORE_API int sipcore_test_selfsigned(void);
SIPCORE_API int sipcore_test_certificate(const char *pem_file);

/* Holds the engine's thread for ms, as a stuck engine would. */
SIPCORE_API int sipcore_test_stall(int32_t ms);
SIPCORE_API int sipcore_test_trace(int32_t on);

#ifdef __cplusplus
}
#endif

#endif
