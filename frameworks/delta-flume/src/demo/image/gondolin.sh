# Runs in the agent image, as root: makes a Gondolin disk of the image itself plus the parts Gondolin needs.
# usage: make.sh < parts.tgz > disk.tar  (the disk is built in memory, so it takes no space on the host)
set -e
exec 3>&1 >&2
mkdir -p /run/b /mnt/all && tar xz -C /run/b --no-same-owner
p=/run/b; mkdir -p /data /usr/lib/modules
cp -a $p/init /init; cp -a $p/usr/bin/* /usr/bin/; cp -a $p/lib/modules/. /usr/lib/modules/; cp -a $p/lib/ld-musl* /usr/lib/; cp $p/bin/busybox /usr/bin/busybox
for n in modprobe udhcpc insmod ifconfig route; do [ -e /usr/sbin/$n ] || ln -s /usr/bin/busybox /usr/sbin/$n; done
mount -t tmpfs -o size=2600m tmpfs /run
mount --bind / /mnt/all
mke2fs -q -t ext4 -L gondolin-root -d /mnt/all -m 0 /run/rootfs.ext4 2000M
du -m /run/rootfs.ext4; sha256sum /run/rootfs.ext4
tar -C /run --sparse -cf - rootfs.ext4 >&3
