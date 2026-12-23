/*
 * The self-test's SIP server behind a secure WebSocket: it shows the
 * certificate of a PEM file and answers every REGISTER with 200, so an
 * account that registers there has checked the certificate and spoken SIP
 * over it. It has a libre of its own (the engine keeps its symbols to
 * itself) and runs in a thread of its own until the program ends.
 */
#include <string.h>
#include <re.h>
#include "wssserver.h"

static struct {
	thrd_t thread;
	mtx_t lock;
	cnd_t cond;
	bool ready;
	int err;
	int port;
	const char *pem;
	struct websock *ws;
	struct websock_conn *conn;
} s;


/* The request's own Via, From, To, Call-ID, CSeq and Contact. */
static void copy_headers(struct mbuf *mb, const struct sip_msg *msg)
{
	struct le *le;

	for (le = list_head(&msg->hdrl); le; le = le->next) {
		const struct sip_hdr *hdr = le->data;

		switch (hdr->id) {
		case SIP_HDR_VIA:
		case SIP_HDR_FROM:
		case SIP_HDR_CALL_ID:
		case SIP_HDR_CSEQ:
		case SIP_HDR_CONTACT:
			(void)mbuf_printf(mb, "%r: %r\r\n", &hdr->name,
					  &hdr->val);
			break;
		case SIP_HDR_TO:
			(void)mbuf_printf(mb, "%r: %r;tag=wssserver\r\n",
					  &hdr->name, &hdr->val);
			break;
		default:
			break;
		}
	}
}


static void recv_handler(const struct websock_hdr *hdr, struct mbuf *mb,
			 void *arg)
{
	struct sip_msg *msg = NULL;
	struct mbuf *reply;
	(void)hdr;
	(void)arg;

	if (sip_msg_decode(&msg, mb))
		return;
	reply = mbuf_alloc(1024);
	if (reply && msg->req && 0 == pl_strcasecmp(&msg->met, "REGISTER")) {
		(void)mbuf_printf(reply, "SIP/2.0 200 OK\r\n");
		copy_headers(reply, msg);
		(void)mbuf_printf(reply, "Content-Length: 0\r\n\r\n");
		(void)websock_send(s.conn, WEBSOCK_BIN, "%b", reply->buf,
				   reply->end);
	}
	mem_deref(reply);
	mem_deref(msg);
}


static void close_handler(int err, void *arg)
{
	(void)err;
	(void)arg;
	s.conn = mem_deref(s.conn);
}


static void request_handler(struct http_conn *conn, const struct http_msg *msg,
			    void *arg)
{
	(void)arg;

	s.conn = mem_deref(s.conn);
	if (websock_accept_proto(&s.conn, "sip", s.ws, conn, msg, 0,
				 recv_handler, close_handler, NULL))
		(void)http_ereply(conn, 400, "Bad Request");
}


static int server_thread(void *arg)
{
	struct http_sock *sock = NULL;
	struct sa laddr;
	int err;
	(void)arg;

	err = libre_init();
	if (!err)
		err = sa_set_str(&laddr, "127.0.0.1", (uint16_t)s.port);
	if (!err)
		err = websock_alloc(&s.ws, NULL, NULL);
	if (!err)
		err = https_listen(&sock, &laddr, s.pem, request_handler, NULL);
	mtx_lock(&s.lock);
	s.err = err;
	s.ready = true;
	cnd_signal(&s.cond);
	mtx_unlock(&s.lock);
	if (!err)
		(void)re_main(NULL);
	return 0;
}


int wssserver_start(int port, const char *pem)
{
	s.port = port;
	s.pem = pem;
	mtx_init(&s.lock, mtx_plain);
	cnd_init(&s.cond);
	if (thrd_create(&s.thread, server_thread, NULL) != thrd_success)
		return -1;
	mtx_lock(&s.lock);
	while (!s.ready)
		cnd_wait(&s.cond, &s.lock);
	mtx_unlock(&s.lock);
	return s.err;
}
