#!/bin/sh
# Root-owned. Never run a caller-supplied program or unit.
set -eu
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
[ "$#" -eq 0 ]
[ "$(systemctl show -p User --value mmw-demo.service)" = mmw-demo ]
[ "$(systemctl show -p Group --value mmw-demo.service)" = mmw-demo ]
exec systemctl restart mmw-demo.service
