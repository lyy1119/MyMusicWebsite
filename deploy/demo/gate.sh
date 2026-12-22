#!/bin/sh
set -eu
PATH=/usr/bin:/bin
export PATH
umask 077
# Only sshd's forced command or the local administrator's self-test.
[ "$#" = 2 ] && [ "$1" = -c ] && [ "$2" = mmw-demo ] || exit 126
cd /var/lib/mmw-demo-deploy/incoming
case "${SSH_ORIGINAL_COMMAND:-}" in
  check)
    test -w . && test -x . || exit 1
    printf 'OK user=%s arch=%s staging=ready cd=enabled\n' "$(id -un)" "$(uname -m)"
    ;;
  upload)
    # Raw stdin, no remote paths, no extraction. At most one 256 MiB bundle.
    exec 8>.upload.lock
    flock -n 8 || exit 75
    part=$(mktemp .part.XXXXXXXX)
    trap 'rm -f -- "$part"' EXIT
    head -c 268435457 > "$part"
    bytes=$(wc -c < "$part")
    [ "$bytes" -gt 0 ] && [ "$bytes" -le 268435456 ] || { echo 'Invalid size' >&2; exit 1; }
    mv -fT -- "$part" release.bundle
    sha256sum release.bundle
    ;;
  deploy\ *) exec /usr/bin/python3 -I /usr/local/lib/mmw-demo/deploy.py ;;
  *) echo 'Unsupported command' >&2; exit 126 ;;
esac
