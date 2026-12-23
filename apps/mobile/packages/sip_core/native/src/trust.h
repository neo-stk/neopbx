/* Which certificates the engine takes (trust.c). */
#include <stdbool.h>

struct tls;

/* own_file: tls has the authorities of the app's CA file, and only they
 * count; else the system's. */
int trust_setup(struct tls *tls, bool own_file);

/* Why the last certificate from host was refused (enum
 * sipcore_certificate_problem), 0 when it was not. */
int trust_problem(const char *host);
void trust_forget(const char *host);

/* For tests: a new certificate of 127.0.0.1 for tls to show and to trust. */
int trust_test_selfsigned(struct tls *tls);
