#!/bin/bash
# First installation on the existing Ubuntu Demo host. Default: read-only checks.
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
umask 022
cd "$(dirname "$0")"
base=/opt/MyMusicWebsite-demo
home=/var/lib/mmw-demo-deploy
site=$home/site
lib=/usr/local/lib/mmw-demo
unit=mmw-demo.service
drop=/etc/systemd/system/$unit.d/90-demo-cd.conf
gate=/usr/local/sbin/mmw-demo-gate
restart=/usr/local/sbin/mmw-demo-restart
rule=/etc/sudoers.d/mmw-demo-restart
die() { echo "ERROR: $*" >&2; exit 1; }
[[ $EUID == 0 && $# -le 1 && ${1:-check} =~ ^(check|apply)$ ]] || die "sudo bash install.sh [check|apply]"
[[ $(uname -m) == x86_64 ]] || die 'Expected x86_64'
for cmd in python3 runuser visudo sudo systemctl useradd; do command -v "$cmd" >/dev/null || die "Missing $cmd"; done
[[ -f $home/.mmw-managed && $(getent passwd mmw-deploy | cut -d: -f6-7) == "$home:$gate" ]] || die 'Run the SSH setup first'
[[ $(id -Gn mmw-deploy) == mmw-deploy ]] || die 'Unexpected deployment groups'
systemctl is-active --quiet "$unit" || die 'Start the original service before setup'
[[ $(systemctl show -p User --value "$unit") == root && $(systemctl show -p WorkingDirectory --value "$unit") == "$base" ]] || die 'Unexpected unit configuration'
for path in "$drop" "$site" "$lib" "$rule" "$restart" /etc/mmw-demo-{url,paths.env}; do
  [[ ! -e $path && ! -L $path ]] || die "Already present: $path (first installation only)"
done
if getent passwd mmw-demo >/dev/null || getent group mmw-demo >/dev/null; then die 'mmw-demo already exists'; fi
for path in "$home" "$base" "$base/data" "$base/.env" "$gate"; do
  [[ -e $path && ! -L $path ]] || die "Expected real path: $path"
  if runuser -u mmw-deploy -- test -w "$path"; then die "Unexpected deploy write access: $path"; fi
done
[[ -x $base/MyMusicWebsite && -f $base/.env && -d $base/data ]] || die 'Missing executable, data or .env'
[[ ! -L $base/data && -z $(find "$base/data" -xdev \( -type l -o -type f -links +1 \) -print -quit) ]] || die 'Review links under data before migration'
for file in gate.sh restart.sh override.conf paths.env verify.py deploy.py; do test -s "$file"; done
sh -n gate.sh
sh -n restart.sh
visudo -c >/dev/null
pid=$(systemctl show -p MainPID --value "$unit")
url=$(python3 -I - "$pid" "$base" <<'PY'
import os, sys
from pathlib import Path
pid, root = sys.argv[1], Path(sys.argv[2])
if sys.version_info < (3, 8): sys.exit("Python 3.8+ required")
if not os.path.samefile('/proc/'+pid+'/exe', root/'MyMusicWebsite'):
    sys.exit('Running executable does not match the installed link')
env = dict(pair.split('=',1) for pair in Path('/proc/'+pid+'/environ').read_text().split(chr(0)) if '=' in pair)
for key, default in [('DB_PATH','data/app.db'), ('MEDIA_ROOT','data/media')]:
    path = (root/(env.get(key) or default)).resolve()
    if root/'data' not in path.parents or not path.exists():
        sys.exit(key+' missing or outside data; review paths first')
    print(key, path, file=sys.stderr)
port = int((env.get('ADDR') or ':8080').rsplit(':',1)[-1])
if not 1024 <= port <= 65535:
    sys.exit('Expected an unprivileged HTTP port')
print('http://127.0.0.1:'+str(port))
PY
)
echo "Checking $url"
python3 -I verify.py "$url" --dist "$base" --attempts 1
echo 'Preflight passed. Back up data and .env before applying.'
[[ ${1:-check} == apply ]] || exit 0

useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin mmw-demo
install -d -o root -g root -m 0755 "$lib" "$(dirname "$drop")"
install -m 0644 deploy.py verify.py "$lib/"
install -m 0644 paths.env /etc/mmw-demo-paths.env
printf '%s\n' "$url" >/etc/mmw-demo-url
install -m 0755 restart.sh "$restart"
install -m 0755 "$gate" "$lib/gate.before"
install -d -o mmw-deploy -g mmw-deploy -m 0755 "$site"
runuser -u mmw-deploy -- ln -s "$base" "$site/current"
runuser -u mmw-demo -- test -x "$site/current/MyMusicWebsite"
for page in Web Admin; do runuser -u mmw-demo -- test -r "$base/$page/dist/index.html"; done
printf 'mmw-deploy ALL=(root) NOPASSWD: %s ""\n' "$restart" >"$lib/sudoers"
visudo -cf "$lib/sudoers"
echo 'Stopping service and changing data ownership. Do not interrupt.'
# The active unit must no longer depend on writable legacy program paths after setup.
if runuser -u mmw-demo -- test -w "$base"; then die "Runtime must not own $base"; fi
systemctl stop "$unit"
trap 'echo "Setup interrupted. Inspect systemctl status mmw-demo and the recovery notes before retrying." >&2' ERR
chown root:root "$base/.env"
chmod 0600 "$base/.env"
find "$base/data" -xdev -exec chown -h mmw-demo:mmw-demo {} +
chmod 0700 "$base/data"
install -m 0644 override.conf "$drop"
systemctl daemon-reload
[[ $(systemctl show -p User --value "$unit") == mmw-demo ]] || die 'Drop-in not applied'
systemctl start "$unit"
systemctl is-active --quiet "$unit"
runuser -u mmw-deploy -- python3 -I "$lib/verify.py" "$url" --dist "$base"
install -m 0440 "$lib/sudoers" "$rule"
visudo -c >/dev/null
install -m 0755 gate.sh "$gate"
runuser -u mmw-deploy -- env SSH_ORIGINAL_COMMAND=check "$gate" -c mmw-demo
echo 'Ready. Verify SSH from a separate terminal.'
