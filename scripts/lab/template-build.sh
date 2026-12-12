#!/bin/sh
# Runs inside the builder: makes the lab's Alpine template from the official
# one, which it downloads from Proxmox and holds to the checksum Proxmox
# publishes for it. The only difference is an SSH server, started at boot.
#
#   template-build.sh <official file name> <lab file name>
set -eu
official=$1
name=$2
mirror=https://download.proxmox.com/images
work=/tmp/lab-template

command -v xz >/dev/null 2>&1 || {
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -qq
  apt-get install -y -qq --no-install-recommends xz-utils >/dev/null
}

rm -rf "$work"
mkdir -p "$work/root"
curl -fsSL -o "$work/$official" "$mirror/system/$official"

# Proxmox's index of templates names each file with its SHA-512.
want=$(curl -fsSL "$mirror/aplinfo-pve-9.dat" |
  awk -v file="system/$official" '
    $1 == "Location:" { found = ($2 == file) }
    $1 == "sha512sum:" && found { print $2; exit }')
[ -n "$want" ] || {
  echo "template: Proxmox's index does not list $official" >&2
  exit 1
}
echo "$want  $work/$official" | sha512sum -c - >/dev/null

# Device nodes cannot be made in an unprivileged container, and a container
# gets its own from the host anyway.
tar -xJf "$work/$official" -C "$work/root" --numeric-owner --exclude='./dev/*'

# The template's own package manager installs the server from the release
# the template is.
cp /etc/resolv.conf "$work/root/etc/resolv.conf"
chroot "$work/root" /sbin/apk add --no-cache openssh-server >/dev/null
chroot "$work/root" /sbin/rc-update add sshd default >/dev/null
rm -f "$work/root/etc/resolv.conf"

tar -cJf "/tmp/$name" -C "$work/root" --numeric-owner .
rm -rf "$work"
echo "template: made /tmp/$name" >&2
