#!/bin/sh
# Prints a bcrypt hash of a password for GATE_PASSWORD_HASH.
# The password is read from the terminal without echoing, or from stdin.
set -eu

if ! command -v htpasswd >/dev/null 2>&1; then
	echo "htpasswd not found (macOS has it; on Debian/Ubuntu: apt install apache2-utils)" >&2
	exit 1
fi

if [ -t 0 ]; then
	printf 'Password: ' >&2
	stty -echo
	trap 'stty echo' EXIT
	read -r pw
	stty echo
	printf '\n' >&2
else
	read -r pw
fi

if [ -z "$pw" ]; then
	echo "empty password" >&2
	exit 1
fi

printf '%s' "$pw" | htpasswd -niBC 12 "" | tr -d ':\n'
echo
