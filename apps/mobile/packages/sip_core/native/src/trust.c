/*
 * Which certificates the engine takes, for SIP over TLS and over a secure
 * WebSocket alike: those of the system's certificate authorities, or, when
 * the app names a CA file, of the authorities in it. There is no way to take
 * any other certificate. A refused one is remembered with its reason, so
 * the failed registration or call can say it.
 *
 * - Linux: OpenSSL's default paths of the system's own OpenSSL
 *   (/etc/ssl/certs, or SSL_CERT_FILE and SSL_CERT_DIR).
 * - Android: every authority in the system's folders (the updatable
 *   Conscrypt module's and /system's). Their file names use OpenSSL's old
 *   hash, so OpenSSL's own folder lookup would miss them.
 * - Windows, macOS and iOS: the system decides (CertGetCertificateChain,
 *   SecTrustEvaluateWithError), so its own roots, the ones it fetches on
 *   demand and the ones an administrator or profile added all count.
 *   OpenSSL checks the chain first and always checks the name.
 */
#include <string.h>
#if defined(_WIN32)
/* Before OpenSSL, which undefines wincrypt's X509_NAME and the like. */
#include <winsock2.h>
#include <windows.h>
#include <wincrypt.h>
#endif
#include <re.h>
#include <baresip.h>
#include <openssl/ssl.h>
#include <openssl/x509.h>
#include <openssl/x509v3.h>
#include <openssl/pem.h>
#include <openssl/err.h>
#include "sipcore.h"
#include "trust.h"

/* libre's, declared in its src/tls/openssl/tls.h, not in its public headers. */
SSL_CTX *tls_ssl_ctx(const struct tls *tls);

#if defined(__APPLE__)
#include <CoreFoundation/CoreFoundation.h>
#include <Security/Security.h>
#define PLATFORM_VERIFY 1
#elif defined(_WIN32)
#define PLATFORM_VERIFY 1
#ifndef SECURITY_FLAG_IGNORE_CERT_CN_INVALID
#define SECURITY_FLAG_IGNORE_CERT_CN_INVALID 0x00001000   /* wininet.h */
#endif
#elif defined(__ANDROID__)
#include <dirent.h>
#endif


/* The last refused certificate of each server, by the name or address the
 * connection was opened for. Only the engine's thread uses it. */
static struct refusal {
	char host[256];
	int problem;
} refused[16];
static unsigned refused_next;


static void remember(const char *host, int problem)
{
	size_t i;

	if (!host || !*host)
		return;
	for (i = 0; i < RE_ARRAY_SIZE(refused); i++) {
		if (0 == str_casecmp(refused[i].host, host)) {
			refused[i].problem = problem;
			return;
		}
	}
	if (!problem)
		return;
	i = refused_next++ % RE_ARRAY_SIZE(refused);
	str_ncpy(refused[i].host, host, sizeof(refused[i].host));
	refused[i].problem = problem;
}


int trust_problem(const char *host)
{
	size_t i;

	for (i = 0; host && *host && i < RE_ARRAY_SIZE(refused); i++) {
		if (0 == str_casecmp(refused[i].host, host))
			return refused[i].problem;
	}
	return 0;
}


void trust_forget(const char *host)
{
	remember(host, SIPCORE_CERTIFICATE_OK);
}


#ifdef PLATFORM_VERIFY

/* The peer's chain with its own certificate first. */
static STACK_OF(X509) *peer_chain(X509_STORE_CTX *ctx)
{
	STACK_OF(X509) *chain = sk_X509_new_null();
	STACK_OF(X509) *sent = X509_STORE_CTX_get0_untrusted(ctx);
	X509 *leaf = X509_STORE_CTX_get0_cert(ctx);
	int i;

	if (!chain || !leaf)
		goto fail;
	if (!sk_X509_push(chain, leaf))
		goto fail;
	for (i = 0; sent && i < sk_X509_num(sent); i++) {
		X509 *c = sk_X509_value(sent, i);
		if (X509_cmp(c, leaf) && !sk_X509_push(chain, c))
			goto fail;
	}
	return chain;
 fail:
	sk_X509_free(chain);
	return NULL;
}

#endif /* PLATFORM_VERIFY */


/* The host or address the connection was opened for, as libre set it. */
static bool name_matches(X509_STORE_CTX *ctx, X509 *leaf)
{
	X509_VERIFY_PARAM *param = X509_STORE_CTX_get0_param(ctx);
	const char *host = X509_VERIFY_PARAM_get0_host(param, 0);
	char *ip = X509_VERIFY_PARAM_get1_ip_asc(param);
	bool ok;

	if (host)
		ok = 1 == X509_check_host(leaf, host, 0,
					  X509_CHECK_FLAG_NO_PARTIAL_WILDCARDS,
					  NULL);
	else if (ip)
		ok = 1 == X509_check_ip_asc(leaf, ip, 0);
	else
		ok = false;     /* libre always names one */
	OPENSSL_free(ip);
	return ok;
}


/* Why a certificate was refused, the same way on every system: one that
 * is not valid today, one of another server, one of an authority nobody
 * here knows, in this order when several apply. */
static int problem_of(X509_STORE_CTX *ctx, X509 *leaf, int err)
{
	STACK_OF(X509) *chain = X509_STORE_CTX_get0_chain(ctx);
	int i;

	if (err == X509_V_ERR_CERT_HAS_EXPIRED ||
	    err == X509_V_ERR_CERT_NOT_YET_VALID)
		return SIPCORE_CERTIFICATE_EXPIRED;
	for (i = 0; chain && i < sk_X509_num(chain); i++) {
		X509 *c = sk_X509_value(chain, i);
		if (X509_cmp_current_time(X509_get0_notAfter(c)) < 0 ||
		    X509_cmp_current_time(X509_get0_notBefore(c)) > 0)
			return SIPCORE_CERTIFICATE_EXPIRED;
	}
	if (leaf && !name_matches(ctx, leaf))
		return SIPCORE_CERTIFICATE_NAME;
	switch (err) {
	case X509_V_ERR_UNABLE_TO_GET_ISSUER_CERT_LOCALLY:
	case X509_V_ERR_UNABLE_TO_GET_ISSUER_CERT:
	case X509_V_ERR_DEPTH_ZERO_SELF_SIGNED_CERT:
	case X509_V_ERR_SELF_SIGNED_CERT_IN_CHAIN:
	case X509_V_ERR_UNABLE_TO_VERIFY_LEAF_SIGNATURE:
		return SIPCORE_CERTIFICATE_AUTHORITY;
	default:
		return SIPCORE_CERTIFICATE_OTHER;
	}
}

#if defined(__APPLE__)

static bool system_trusts(STACK_OF(X509) *chain)
{
	CFMutableArrayRef certs;
	SecPolicyRef policy = NULL;
	SecTrustRef trust = NULL;
	bool ok = false;
	int i;

	certs = CFArrayCreateMutable(NULL, 0, &kCFTypeArrayCallBacks);
	if (!certs)
		return false;
	for (i = 0; i < sk_X509_num(chain); i++) {
		unsigned char *der = NULL;
		int n = i2d_X509(sk_X509_value(chain, i), &der);
		CFDataRef data;
		SecCertificateRef cert;

		if (n <= 0)
			goto out;
		data = CFDataCreate(NULL, der, n);
		OPENSSL_free(der);
		if (!data)
			goto out;
		cert = SecCertificateCreateWithData(NULL, data);
		CFRelease(data);
		if (!cert)
			goto out;
		CFArrayAppendValue(certs, cert);
		CFRelease(cert);
	}
	/* The name is OpenSSL's to check; the system checks the chain, the
	 * server purpose and its own rules for server certificates. */
	policy = SecPolicyCreateSSL(true, NULL);
	if (!policy)
		goto out;
	if (SecTrustCreateWithCertificates(certs, policy, &trust) != errSecSuccess)
		goto out;
	ok = SecTrustEvaluateWithError(trust, NULL);
 out:
	if (trust)
		CFRelease(trust);
	if (policy)
		CFRelease(policy);
	CFRelease(certs);
	return ok;
}

#elif defined(_WIN32)

static bool system_trusts(STACK_OF(X509) *chain)
{
	HCERTSTORE extra;
	PCCERT_CONTEXT leaf = NULL;
	PCCERT_CHAIN_CONTEXT ch = NULL;
	CERT_CHAIN_PARA para;
	CERT_CHAIN_POLICY_PARA pp;
	CERT_CHAIN_POLICY_STATUS st;
	SSL_EXTRA_CERT_CHAIN_POLICY_PARA ssl;
	LPSTR usage[] = {(LPSTR)szOID_PKIX_KP_SERVER_AUTH};
	bool ok = false;
	int i;

	extra = CertOpenStore(CERT_STORE_PROV_MEMORY, 0, 0, 0, NULL);
	if (!extra)
		return false;
	for (i = 0; i < sk_X509_num(chain); i++) {
		unsigned char *der = NULL;
		int n = i2d_X509(sk_X509_value(chain, i), &der);
		BOOL added;

		if (n <= 0)
			goto out;
		if (i == 0) {
			leaf = CertCreateCertificateContext(X509_ASN_ENCODING,
							    der, (DWORD)n);
			added = leaf != NULL;
		}
		else {
			added = CertAddEncodedCertificateToStore(extra,
				X509_ASN_ENCODING, der, (DWORD)n,
				CERT_STORE_ADD_ALWAYS, NULL);
		}
		OPENSSL_free(der);
		if (!added)
			goto out;
	}
	memset(&para, 0, sizeof(para));
	para.cbSize = sizeof(para);
	para.RequestedUsage.dwType = USAGE_MATCH_TYPE_AND;
	para.RequestedUsage.Usage.cUsageIdentifier = 1;
	para.RequestedUsage.Usage.rgpszUsageIdentifier = usage;
	if (!CertGetCertificateChain(NULL, leaf, NULL, extra, &para, 0, NULL,
				     &ch))
		goto out;
	/* The name is OpenSSL's to check; Windows checks the chain and the
	 * server purpose. */
	memset(&ssl, 0, sizeof(ssl));
	ssl.cbSize = sizeof(ssl);
	ssl.dwAuthType = AUTHTYPE_SERVER;
	ssl.fdwChecks = SECURITY_FLAG_IGNORE_CERT_CN_INVALID;
	memset(&pp, 0, sizeof(pp));
	pp.cbSize = sizeof(pp);
	pp.pvExtraPolicyPara = &ssl;
	memset(&st, 0, sizeof(st));
	st.cbSize = sizeof(st);
	if (CertVerifyCertificateChainPolicy(CERT_CHAIN_POLICY_SSL, ch, &pp,
					     &st))
		ok = st.dwError == 0;
 out:
	if (ch)
		CertFreeCertificateChain(ch);
	if (leaf)
		CertFreeCertificateContext(leaf);
	CertCloseStore(extra, 0);
	return ok;
}

#endif


#ifdef PLATFORM_VERIFY

/* Only an authority OpenSSL does not know is the system's to judge; a wrong
 * name, an expired certificate or a bad signature stays refused. */
static bool system_accepts(X509_STORE_CTX *ctx, X509 *leaf, int err)
{
	STACK_OF(X509) *chain;
	bool ok;

	if (err != X509_V_ERR_UNABLE_TO_GET_ISSUER_CERT_LOCALLY &&
	    err != X509_V_ERR_UNABLE_TO_GET_ISSUER_CERT &&
	    err != X509_V_ERR_DEPTH_ZERO_SELF_SIGNED_CERT &&
	    err != X509_V_ERR_SELF_SIGNED_CERT_IN_CHAIN &&
	    err != X509_V_ERR_UNABLE_TO_VERIFY_LEAF_SIGNATURE)
		return false;
	chain = peer_chain(ctx);
	if (!leaf || !chain) {
		sk_X509_free(chain);
		return false;
	}
	ok = name_matches(ctx, leaf) && system_trusts(chain);
	sk_X509_free(chain);
	return ok;
}

#endif


/* arg: not NULL when the app's CA file replaces the system's authorities. */
static int verify(X509_STORE_CTX *ctx, void *arg)
{
	X509_VERIFY_PARAM *param = X509_STORE_CTX_get0_param(ctx);
	const char *host = X509_VERIFY_PARAM_get0_host(param, 0);
	char *ip = X509_VERIFY_PARAM_get1_ip_asc(param);
	X509 *leaf = X509_STORE_CTX_get0_cert(ctx);
	bool ok = 1 == X509_verify_cert(ctx);
	int err = X509_STORE_CTX_get_error(ctx);

	(void)arg;
#ifdef PLATFORM_VERIFY
	if (!ok && !arg && system_accepts(ctx, leaf, err)) {
		X509_STORE_CTX_set_error(ctx, X509_V_OK);
		ERR_clear_error();
		ok = true;
	}
#endif
	remember(host ? host : ip, ok ? 0 : problem_of(ctx, leaf, err));
	OPENSSL_free(ip);
	return ok ? 1 : 0;
}


#if defined(__ANDROID__)

static int load_folder(X509_STORE *store, const char *path)
{
	char file[512];
	struct dirent *e;
	DIR *d = opendir(path);
	int n = 0;

	if (!d)
		return 0;
	while ((e = readdir(d))) {
		BIO *bio;
		X509 *x;

		if (e->d_name[0] == '.')
			continue;
		if (re_snprintf(file, sizeof(file), "%s/%s", path,
				e->d_name) < 0)
			continue;
		bio = BIO_new_file(file, "r");
		if (!bio)
			continue;
		/* A text dump precedes the PEM block in these files. */
		while ((x = PEM_read_bio_X509(bio, NULL, NULL, NULL))) {
			if (X509_STORE_add_cert(store, x))
				n++;
			X509_free(x);
		}
		BIO_free(bio);
	}
	closedir(d);
	ERR_clear_error();
	return n;
}

#endif


int trust_setup(struct tls *tls, bool own_file)
{
	static int file;
	SSL_CTX *ctx = tls ? tls_ssl_ctx(tls) : NULL;

	if (!ctx)
		return EINVAL;
	SSL_CTX_set_cert_verify_callback(ctx, verify, own_file ? &file : NULL);
	if (own_file)
		return 0;
#if defined(PLATFORM_VERIFY)
	return 0;
#elif defined(__ANDROID__)
	{
		X509_STORE *store = SSL_CTX_get_cert_store(ctx);
		int n = load_folder(store, "/apex/com.android.conscrypt/cacerts");

		n += load_folder(store, "/system/etc/security/cacerts");
		info("sipcore: %d authorities of the system\n", n);
		return n > 0 ? 0 : ENOENT;
	}
#else
	if (1 != SSL_CTX_set_default_verify_paths(ctx)) {
		ERR_clear_error();
		return ENOENT;
	}
	return 0;
#endif
}


int trust_test_selfsigned(struct tls *tls)
{
	SSL_CTX *ctx = tls ? tls_ssl_ctx(tls) : NULL;
	EVP_PKEY *key = NULL;
	X509 *cert = NULL;
	X509_NAME *name;
	X509_EXTENSION *ext = NULL;
	int err = EPROTO;

	if (!ctx)
		return EINVAL;
	key = EVP_EC_gen("P-256");
	cert = X509_new();
	if (!key || !cert)
		goto out;
	name = X509_get_subject_name(cert);
	ext = X509V3_EXT_conf_nid(NULL, NULL, NID_subject_alt_name,
				  "IP:127.0.0.1");
	if (!ext || !X509_set_version(cert, 2) ||
	    !ASN1_INTEGER_set(X509_get_serialNumber(cert), rand_u32() >> 1) ||
	    !X509_gmtime_adj(X509_getm_notBefore(cert), -3600) ||
	    !X509_gmtime_adj(X509_getm_notAfter(cert), 86400) ||
	    !X509_NAME_add_entry_by_txt(name, "CN", MBSTRING_ASC,
			(const unsigned char *)"sipcore self-test", -1, -1, 0) ||
	    !X509_set_issuer_name(cert, name) || !X509_set_pubkey(cert, key) ||
	    !X509_add_ext(cert, ext, -1) || !X509_sign(cert, key, EVP_sha256()))
		goto out;
	if (1 == SSL_CTX_use_certificate(ctx, cert) &&
	    1 == SSL_CTX_use_PrivateKey(ctx, key) &&
	    1 == X509_STORE_add_cert(SSL_CTX_get_cert_store(ctx), cert))
		err = 0;
 out:
	if (err)
		ERR_clear_error();
	X509_EXTENSION_free(ext);
	X509_free(cert);
	EVP_PKEY_free(key);
	return err;
}
