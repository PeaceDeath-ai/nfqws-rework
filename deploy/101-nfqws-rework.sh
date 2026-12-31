#!/bin/sh
# NDM netfilter hook: после пересборки таблиц Keenetic восстанавливаем наши цепочки,
# только если запущен именно rework. Оригинал обслуживает 100-nfqws2.sh.

PATH=/opt/sbin:/opt/bin:/opt/usr/sbin:/opt/usr/bin:/usr/sbin:/usr/bin:/sbin:/bin

PIDFILE="/opt/var/run/nfqws-rework.pid"
INIT="/opt/etc/init.d/S60nfqws-rework"

if [ "$table" != "mangle" ] && [ "$table" != "nat" ]; then
  exit 0
fi
[ -f "$PIDFILE" ] || exit 0
PID=$(cat "$PIDFILE" 2>/dev/null)
case "$PID" in
  ''|*[!0-9]*) exit 0 ;;
esac
ARGV0=$(tr '\0' '\n' 2>/dev/null < "/proc/$PID/cmdline" | head -n 1)
case "$ARGV0" in
  */nfqws2) ;;
  *) exit 0 ;;
esac

/bin/sh "$INIT" firewall_"$type" "$PID"
