#!/usr/bin/env bash
# Makes a throwaway certificate authority and a server certificate it
# issued for 127.0.0.1, for the self-test's trust variant:
#
#   test/trust-ca.sh <dir>
#
# <dir>/ca.pem is the authority to add to the system's store (only for the
# test, on a machine that is thrown away after), <dir>/server.pem the
# server's certificate and key for `sipcore-cli --selftest trust`, and
# <dir>/wrong-name.pem one of the same authority for 127.0.0.2 and
# <dir>/expired.pem one for 127.0.0.1 that ran out in 2020: the engine must
# refuse both when it calls 127.0.0.1.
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
# issue <name> <address> [start end]: <name>.pem with certificate and key,
# valid for two days from now or between the two dates (YYYYMMDDHHMMSSZ).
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
	if [ $# = 4 ]; then
		# Only `openssl ca` takes dates in every version.
		: > index.txt
		openssl ca -batch -notext -md sha256 -config issue.cnf -name issue \
			-startdate "$3" -enddate "$4" -extfile "$1.cnf" \
			-in "$1.csr" -out "$1.crt" 2> /dev/null
	else
		openssl x509 -req -sha256 -days 2 -in "$1.csr" -CA ca.pem -CAkey ca.key \
			-set_serial "0x$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')" \
			-extfile "$1.cnf" -out "$1.crt" 2> /dev/null
	fi
	cat "$1.crt" "$1.key" > "$1.pem"
	rm -f "$1.cnf" "$1.key" "$1.csr" "$1.crt"
}
mkdir -p issued
cat > issue.cnf <<CNF
[issue]
database = index.txt
new_certs_dir = issued
certificate = ca.pem
private_key = ca.key
rand_serial = yes
policy = any
[any]
commonName = supplied
CNF
issue server 127.0.0.1
issue wrong-name 127.0.0.2
issue expired 127.0.0.1 20200101000000Z 20200102000000Z
rm -rf ca.key ca.cnf issue.cnf index.txt* issued
echo "trust-ca: $dir/ca.pem ($name), $dir/server.pem, $dir/wrong-name.pem, $dir/expired.pem"
