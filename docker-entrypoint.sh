#!/bin/sh
set -eu
umask 022
exec /app/cob-short-link "$@"
