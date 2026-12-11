#!/bin/sh
# Runs inside the end-to-end run's second container, which plays the place
# an admin sends backups to: an SSH account that takes a key, and an SMB
# share that insists on SMB 3 with encryption.
#
#   e2e-target.sh PASSWORD     the SMB account's password
set -eu
password=$1

apk add --quiet openssh-sftp-server samba

# The account has no password for SSH, only the key the kiosk shows. A
# locked account takes no sign-in at all, so its password is set to one that
# nothing matches.
adduser -D -s /bin/sh backup
echo 'backup:*' | chpasswd -e 2>/dev/null
mkdir -p /home/backup/.ssh /home/backup/backups /srv/share/from-kiosk
chown -R backup:backup /home/backup /srv/share
chmod 700 /home/backup/.ssh

cat >/etc/samba/smb.conf <<'EOF'
[global]
  server role = standalone server
  server min protocol = SMB3
  server smb encrypt = required
  map to guest = never
  disable netbios = yes
  smb ports = 445
[kiosk]
  path = /srv/share
  valid users = backup
  read only = no
EOF
printf '%s\n%s\n' "$password" "$password" | smbpasswd -s -a backup >/dev/null
rc-service --quiet samba restart
