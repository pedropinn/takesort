#!/bin/sh
set -eu

usage() {
    echo "Usage: takesort [-mode web|no-web]"
    echo "Default: web. Both modes read /media/temp and organize into /media."
}
mode=web
while [ "$#" -gt 0 ]; do
    case "$1" in
        -mode|--mode)
            [ "$#" -ge 2 ] || { usage >&2; exit 2; }
            mode=$2
            shift 2
            ;;
        -mode=*|--mode=*) mode=${1#*=}; shift ;;
        -h|--help) usage; exit 0 ;;
        *) echo "Unknown argument: $1" >&2; usage >&2; exit 2 ;;
    esac
done
case "$mode" in
    web) exec /usr/local/bin/takesort-web ;;
    no-web) exec /usr/local/bin/takesort ;;
    *) echo "Unknown mode: $mode" >&2; usage >&2; exit 2 ;;
esac
