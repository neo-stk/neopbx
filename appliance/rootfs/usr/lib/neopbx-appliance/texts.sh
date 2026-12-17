# shellcheck shell=bash
# The texts of the appliance's console screen and of the messages it shows
# (docs/vm-image.md), sourced by neopbx-console and neopbx-appliance. They
# come from the language files (appliance.console) in the default language
# the owner chose, through the server's texts command. Each call of t names
# its English text too: before the server can answer, the screen speaks
# English.

# The languages the console font (Uni2, set by provision.sh) can draw; the
# others show the English texts on this screen
CONSOLE_LANGUAGES=cs,da,de,en,es,fi,fr,hu,id,it,nb,nl,pl,pt,ro,sv,tr,uk
# Tests point it at a stub
TEXTS_CLI=${NEOPBX_APPLIANCE_CLI:-/usr/local/bin/neopbx}

declare -gA TEXTS=()

# load_texts: the texts again, so a language the owner changed shows at
# the next refresh
load_texts() {
	local key text
	TEXTS=()
	while IFS=$'\t' read -r key text; do
		[ -n "$key" ] && TEXTS[$key]=$text
	done < <("$TEXTS_CLI" local texts --within "$CONSOLE_LANGUAGES" appliance.console 2>/dev/null)
}

# t KEY ENGLISH [NAME=VALUE...]: the text of KEY, else ENGLISH, with each
# {NAME} replaced by VALUE
t() {
	local text=${TEXTS[$1]:-$2} kv
	shift 2
	for kv in "$@"; do
		text=${text//"{${kv%%=*}}"/"${kv#*=}"}
	done
	printf '%s' "$text"
}
