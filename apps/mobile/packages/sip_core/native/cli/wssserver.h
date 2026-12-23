/* The self-test's SIP server behind a secure WebSocket (wssserver.c), on
 * 127.0.0.1 with the certificate and key of pem. */
int wssserver_start(int port, const char *pem);
