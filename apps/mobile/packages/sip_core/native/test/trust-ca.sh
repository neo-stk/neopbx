#!/usr/bin/env bash
# Makes a throwaway certificate authority and a server certificate it
# issued for 127.0.0.1, for the self-test's trust variant:
#
#   test/trust-ca.sh <dir>
#
# <dir>/ca.pem is the authority to add to the system's store (only for the
# test, on a machine that is thrown away after), <dir>/server.pem the
# server's certificate and key for `sipcore-cli --selftest trust`, and
# <dir>/wrong-name.pem one of the same authority for 127.0.0.2, which the
# engine must refuse when it calls 127.0.0.1.
set -euo pipefail
dir=$1
mkdir -p "$dir"
cd "$dir"
# Git for Windows' bash would turn "/CN=..." into a path.
export MSYS2_ARG_CONV_EXCL='*'
name="sipcore test authority $(date +%s)-$RANDOM"
cat > ca.cnf <<CNF
[req]
distinguished_name = dn
prompt = no
x509_extensions = ca
[dn]
CN = $name
[ca]
basicConstraints = critical, CA:TRUE
keyUsage = critical, keyCertSign, cRLSign
subjectKeyIdentifier = hash
CNF
openssl req -x509 -newkey rsa:2048 -sha256 -nodes -days 2 -config ca.cnf \
	-keyout ca.key -out ca.pem 2> /dev/null
# issue <name> <address>: <name>.pem with certificate and key.
issue() {
	cat > "$1.cnf" <<CNF
basicConstraints = critical, CA:FALSE
keyUsage = critical, digitalSignature, keyEncipherment
extendedKeyUsage = serverAuth
subjectAltName = IP:$2
authorityKeyIdentifier = keyid
CNF
	openssl req -new -newkey rsa:2048 -sha256 -nodes -subj "/CN=$2" \
		-keyout "$1.key" -out "$1.csr" 2> /dev/null
	openssl x509 -req -sha256 -days 2 -in "$1.csr" -CA ca.pem -CAkey ca.key \
		-set_serial "0x$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')" \
		-extfile "$1.cnf" -out "$1.crt" 2> /dev/null
	cat "$1.crt" "$1.key" > "$1.pem"
	rm -f "$1.cnf" "$1.key" "$1.csr" "$1.crt"
}
issue server 127.0.0.1
issue wrong-name 127.0.0.2
rm -f ca.key ca.cnf
echo "trust-ca: $dir/ca.pem ($name), $dir/server.pem, $dir/wrong-name.pem"
