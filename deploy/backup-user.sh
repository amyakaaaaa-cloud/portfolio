#!/usr/bin/env bash
# Runs once on the server as root: backup-user.sh "<public key>"
# The key opens only SFTP, only for reading and only inside the backups folder.
set -Eeuo pipefail
key="${1:?usage: backup-user.sh \"<public key>\"}"
user=portfolio-backup
dir=/opt/portfolio/backups
conf=/etc/ssh/sshd_config.d/20-portfolio-backup.conf

id "$user" >/dev/null 2>&1 || useradd --system --user-group --create-home --home-dir "/var/lib/$user" --shell /usr/sbin/nologin "$user"
install -d -o root -g "$user" -m 750 "/var/lib/$user/.ssh"
printf '%s\n' "$key" >"/var/lib/$user/.ssh/authorized_keys"
chown "root:$user" "/var/lib/$user" "/var/lib/$user/.ssh/authorized_keys"
chmod 750 "/var/lib/$user"
chmod 640 "/var/lib/$user/.ssh/authorized_keys"

# setgid: new dumps of the backup container belong to the group too.
mkdir -p "$dir/images"
chgrp -R "$user" "$dir"
chmod 2750 "$dir" "$dir/images"

cat >"$conf" <<CONF
Match User $user
    ChrootDirectory $dir
    ForceCommand internal-sftp -R
    AuthenticationMethods publickey
    DisableForwarding yes
    PermitTTY no
CONF
sshd -t || { rm "$conf"; exit 1; }
systemctl reload ssh
echo "BACKUP_USER_OK"
